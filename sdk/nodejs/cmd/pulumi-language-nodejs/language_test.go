// Copyright 2016, Pulumi Corporation.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/pulumi/pulumi/pkg/v3/testing/pulumi-test-language/testmain"
	"github.com/pulumi/pulumi/sdk/v3"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
	testingrpc "github.com/pulumi/pulumi/sdk/v3/proto/go/testing"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func TestMain(m *testing.M) {
	testmain.Register(m, &languageTests{})
}

// runTestingHost keeps the engine outside the host test binary's race and coverage
// instrumentation. A non-nil cleanup must be called even when startup fails.
func runTestingHost(rootDir string) (string, testingrpc.LanguageTestClient, func() error, error) {
	if err := os.MkdirAll(rootDir, 0o700); err != nil {
		return "", nil, nil, err
	}
	binary := filepath.Join(rootDir, "pulumi-test-language")
	cmd := exec.Command("go", "build", "-C", "../../../../pkg", "-o", binary, "./testing/pulumi-test-language")
	if output, err := cmd.CombinedOutput(); err != nil {
		return "", nil, nil, fmt.Errorf("build language test server: %w\n%s", err, output)
	}

	cmd = exec.Command(binary)
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return "", nil, nil, err
	}
	closeProcess := func() error {
		killErr := cmd.Process.Kill()
		waitErr := cmd.Wait()
		if killErr == nil {
			if _, ok := errors.AsType[*exec.ExitError](waitErr); ok {
				waitErr = nil
			}
		}
		return errors.Join(killErr, waitErr)
	}
	output, err := io.ReadAll(stdout)
	if err != nil {
		return "", nil, closeProcess, err
	}
	address := string(output)
	if address == "" {
		return "", nil, closeProcess, errors.New("language test server exited without an address")
	}
	conn, err := grpc.NewClient(
		address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithUnaryInterceptor(rpcutil.OpenTracingClientInterceptor()),
		grpc.WithStreamInterceptor(rpcutil.OpenTracingStreamClientInterceptor()),
		rpcutil.GrpcChannelOptions(),
	)
	if err != nil {
		return "", nil, closeProcess, err
	}
	return address, testingrpc.NewLanguageTestClient(conn), func() error {
		return errors.Join(conn.Close(), closeProcess())
	}, nil
}

// Add test names here that are expected to fail and the reason why they are failing
var expectedFailures = map[string]string{
	"l2-quoted-names":                    "program generation does not support property names that are not identifiers",
	"l3-deferred-outputs":                "Cannot find name '_arg0_'.",
	"l3-component-primitive-conversions": "primitive conversions accepted by PCL bind, but not lowered correctly by SDK generators", //nolint:lll
	"l2-resource-schema-secret":          "does not preserve schema-secret unknown outputs",
	"l3-range-invoke-output-traversal":   "pulumi#12507: range loop variable captured by reference; indexed output resolves with the wrong index",                  //nolint:lll
	"l2-raw-string-bytes":                "the Node.js SDK does not set accepts_byte_string: strings containing non-UTF8 bytes cannot be received from the engine", //nolint:lll
	"l2-invoke-per-value-deps":           "output aware invokes not yet implemented",
	"l2-call-per-value-deps":             "output aware calls not yet implemented",
	"policy-info":                        "@pulumi/policy does not yet support policy IDs",

	"l2-component-output-value-input-deps": "SDK does not yet set uses_output_values on RegisterResource",
}

type languageTestConfig struct {
	name          string
	runtime       string
	forceTsc      bool
	engine        testingrpc.LanguageTestClient
	engineAddress string
	closeEngine   func() error
	cancel        chan bool
	handle        rpcutil.ServeHandle
	token         string
}

type languageTests struct {
	rootDir       string
	configs       []languageTestConfig
	cancelContext context.CancelFunc
	restorePath   func() error
}

//nolint:forbidigo // Suite-wide environment changes outlive any testing.T and are restored by Close.
func (s *languageTests) Setup() error {
	if testing.Short() {
		return nil
	}
	var err error
	s.rootDir, err = os.MkdirTemp("", "pulumi-nodejs-conformance-*")
	if err != nil {
		return err
	}
	// Policy programs need the local language executor on PATH.
	dist, err := filepath.Abs(filepath.Join("..", "..", "dist"))
	if err != nil {
		return err
	}
	oldPath, hadPath := os.LookupEnv("PATH")
	if err := os.Setenv("PATH", fmt.Sprintf("%s%c%s", dist, os.PathListSeparator, oldPath)); err != nil {
		return err
	}
	s.restorePath = func() error {
		if !hadPath {
			return os.Unsetenv("PATH")
		}
		return os.Setenv("PATH", oldPath)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancelContext = cancel
	s.configs = []languageTestConfig{
		{name: "tsc", runtime: "nodejs", forceTsc: true},
		{name: "tsnode", runtime: "nodejs"},
		{name: "bun", runtime: "bun"},
	}
	for i := range s.configs {
		config := &s.configs[i]
		config.engineAddress, config.engine, config.closeEngine, err = runTestingHost(filepath.Join(s.rootDir, config.name))
		if err != nil {
			return err
		}
		config.cancel = make(chan bool)
		installCacheDir := filepath.Join(s.rootDir, config.name, "install-cache")
		if err := os.MkdirAll(installCacheDir, 0o700); err != nil {
			return err
		}
		config.handle, err = rpcutil.ServeWithOptions(rpcutil.ServeOptions{
			Init: func(srv *grpc.Server) error {
				host := newLanguageHost(ctx, config.engineAddress, config.runtime, "", "", config.forceTsc, installCacheDir)
				pulumirpc.RegisterLanguageRuntimeServer(srv, host)
				return nil
			},
			Cancel: config.cancel,
		})
		if err != nil {
			return err
		}
		rootDir := filepath.Join(s.rootDir, config.name, "projects")
		providersDir := "testdata/providers"
		policyPackDir := "testdata/policies"
		if config.runtime == "bun" {
			providersDir = "testdata/providers-bun"
			policyPackDir = "testdata/policies-bun"
		}
		prepare, err := config.engine.PrepareLanguageTests(ctx, &testingrpc.PrepareLanguageTestsRequest{
			LanguagePluginName:   config.runtime,
			LanguagePluginTarget: fmt.Sprintf("127.0.0.1:%d", config.handle.Port),
			TemporaryDirectory:   rootDir,
			SnapshotDirectory:    filepath.Join("testdata", "published", config.name),
			CoreSdkDirectory:     "../..",
			CoreSdkVersion:       sdk.Version.String(),
			PolicyPackDirectory:  policyPackDir,
			SnapshotEdits: []*testingrpc.PrepareLanguageTestsRequest_Replacement{
				{
					Path:        "package\\.json",
					Pattern:     fmt.Sprintf("pulumi-pulumi-%s\\.tgz", sdk.Version.String()),
					Replacement: "pulumi-pulumi-CORE.VERSION.tgz",
				},
				{
					Path:        "package\\.json",
					Pattern:     rootDir + "/artifacts",
					Replacement: "ROOT/artifacts",
				},
			},
			ProvidersDirectory: providersDir,
		})
		if err != nil {
			return fmt.Errorf("prepare %s: %w", config.name, err)
		}
		config.token = prepare.Token
	}
	return nil
}

func (s *languageTests) Close() error {
	var err error
	if s.cancelContext != nil {
		s.cancelContext()
	}
	for _, config := range s.configs {
		if config.handle.Done != nil {
			close(config.cancel)
			err = errors.Join(err, <-config.handle.Done)
		}
		if config.closeEngine != nil {
			err = errors.Join(err, config.closeEngine())
		}
	}
	if s.rootDir != "" {
		err = errors.Join(err, os.RemoveAll(s.rootDir))
	}
	if s.restorePath != nil {
		err = errors.Join(err, s.restorePath())
	}
	return err
}

func (s *languageTests) Run(t *testing.T, name string) {
	if testing.Short() {
		t.Skip("skipping language conformance tests in short mode")
	}
	t.Parallel()
	// Synchronous variants contribute their elapsed time to the top-level case used by CI partitioning.
	for _, config := range s.configs {
		t.Run(config.name, func(t *testing.T) {
			for _, local := range []bool{false, true} {
				t.Run(fmt.Sprintf("local=%v", local), func(t *testing.T) {
					// Local SDKs still fail to resolve the Node type definitions.
					if local {
						t.Skip("node doesn't currently work with local SDKs")
					}
					if config.runtime == "bun" {
						if name == "l2-external-enum" || name == "l2-namespaced-provider" ||
							name == "provider-replacement-trigger-component" || name == "l2-docs" {
							t.Skip(
								"On linux bun has trouble resolving indirect dependencies that point to a local file" +
									"https://github.com/pulumi/pulumi/issues/22100")
						}
					}
					if expected, ok := expectedFailures[name]; ok {
						t.Skipf("Skipping known failure: %s", expected)
					}
					result, err := config.engine.RunLanguageTest(t.Context(), &testingrpc.RunLanguageTestRequest{
						Token: config.token,
						Test:  name,
					})
					require.NoError(t, err)
					for _, msg := range result.Messages {
						t.Log(msg)
					}
					ptesting.LogIfVerbose(t, "stdout", result.Stdout)
					ptesting.LogIfVerbose(t, "stderr", result.Stderr)
					assert.True(t, result.Success)
				})
			}
		})
	}
}
