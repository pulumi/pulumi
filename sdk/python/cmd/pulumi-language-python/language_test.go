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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	codegen "github.com/pulumi/pulumi/pkg/v3/codegen/python"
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
	"l1-builtin-try":                     "Temporarily disabled until pr #18915 is submitted",
	"l1-builtin-can":                     "Temporarily disabled until pr #18916 is submitted",
	"l3-deferred-outputs":                "does not type-check",
	"l3-component-primitive-conversions": "primitive conversions accepted by PCL bind, but not lowered correctly by SDK generators", //nolint:lll
	"l2-resource-schema-secret":          "does not preserve schema-secret unknown outputs",
	"l2-raw-string-bytes":                "the Python SDK does not set accepts_byte_string: strings containing non-UTF8 bytes cannot be received from the engine", //nolint:lll
	"l2-invoke-per-value-deps":           "output aware invokes not yet implemented",
	"l2-call-per-value-deps":             "output aware calls not yet implemented",
	"policy-info":                        "pulumi-policy does not yet support policy IDs",

	"l2-component-output-value-input-deps": "SDK does not yet set uses_output_values on RegisterResource",
}

type languageTestConfig struct {
	name          string
	snapshotDir   string
	useTOML       bool
	inputTypes    string
	typechecker   string
	toolchain     string
	engine        testingrpc.LanguageTestClient
	engineAddress string
	closeEngine   func() error
	modes         []languageTestMode
}

type languageTestMode struct {
	local  bool
	cancel chan bool
	handle rpcutil.ServeHandle
	token  string
}

type languageTests struct {
	rootDir    string
	configs    []languageTestConfig
	restoreEnv []func() error
}

//nolint:forbidigo // Suite-wide environment changes outlive any testing.T and are restored by Close.
func (s *languageTests) setenv(name, value string) error {
	old, present := os.LookupEnv(name)
	if err := os.Setenv(name, value); err != nil {
		return err
	}
	s.restoreEnv = append(s.restoreEnv, func() error {
		if !present {
			return os.Unsetenv(name)
		}
		return os.Setenv(name, old)
	})
	return nil
}

func (s *languageTests) Setup() error {
	if testing.Short() {
		return nil
	}
	var err error
	s.rootDir, err = os.MkdirTemp("", "pulumi-python-conformance-*")
	if err != nil {
		return err
	}
	// Policy programs need the local language executor on PATH.
	dist, err := filepath.Abs(filepath.Join("..", "..", "dist"))
	if err != nil {
		return err
	}
	if err := s.setenv("PATH", fmt.Sprintf("%s%c%s", dist, os.PathListSeparator, os.Getenv("PATH"))); err != nil {
		return err
	}
	if err := s.setenv("MYPY_CACHE_DIR", filepath.Join(s.rootDir, "mypy-cache")); err != nil {
		return err
	}
	cmd := exec.Command("uv", "run", "--no-project", "--with", "mypy", "--", "python", "-m", "mypy", "-c", "pass")
	cmd.Dir = s.rootDir
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("warming mypy cache: %w\n%s", err, output)
	}
	pythonExec, err := filepath.Abs("../pulumi-language-python-exec")
	if err != nil {
		return err
	}
	// Cover project formats, input types, and typecheckers without taking the
	// full cross-product: each typechecker still runs in one variant.
	s.configs = []languageTestConfig{
		{name: "default", snapshotDir: "setuppy", typechecker: "mypy", toolchain: "uv"},
		{
			name: "toml", snapshotDir: "toml", useTOML: true, inputTypes: "classes-and-dicts",
			typechecker: "pyright", toolchain: "uv",
		},
		{
			name: "classes", snapshotDir: "classes", inputTypes: "classes",
			typechecker: "pyrefly", toolchain: "uv",
		},
	}
	ctx := context.Background()
	for i := range s.configs {
		config := &s.configs[i]
		config.engineAddress, config.engine, config.closeEngine, err = runTestingHost(filepath.Join(s.rootDir, config.name))
		if err != nil {
			return err
		}
		var languageInfo string
		if config.useTOML || config.inputTypes != "" {
			var info codegen.PackageInfo
			info.PyProject.Enabled = config.useTOML
			info.InputTypes = config.inputTypes
			b, err := json.Marshal(info)
			if err != nil {
				return err
			}
			languageInfo = string(b)
		}
		config.modes = []languageTestMode{{local: false}, {local: true}}
		for j := range config.modes {
			mode := &config.modes[j]
			mode.cancel = make(chan bool)
			mode.handle, err = rpcutil.ServeWithOptions(rpcutil.ServeOptions{
				Init: func(srv *grpc.Server) error {
					host := newLanguageHost(pythonExec, config.engineAddress, "", "", config.typechecker, config.toolchain)
					pulumirpc.RegisterLanguageRuntimeServer(srv, host)
					return nil
				},
				Cancel: mode.cancel,
			})
			if err != nil {
				return err
			}
			modeName := "published"
			if mode.local {
				modeName = "local"
			}
			rootDir := filepath.Join(s.rootDir, config.name, modeName)
			prepare, err := config.engine.PrepareLanguageTests(ctx, &testingrpc.PrepareLanguageTestsRequest{
				LanguagePluginName:   "python",
				LanguagePluginTarget: fmt.Sprintf("127.0.0.1:%d", mode.handle.Port),
				TemporaryDirectory:   rootDir,
				SnapshotDirectory:    filepath.Join("testdata", config.snapshotDir, modeName),
				CoreSdkDirectory:     "../..",
				CoreSdkVersion:       sdk.Version.String(),
				PolicyPackDirectory:  "testdata/policies",
				SnapshotEdits: []*testingrpc.PrepareLanguageTestsRequest_Replacement{
					{
						Path:        "requirements\\.txt",
						Pattern:     fmt.Sprintf("pulumi-%s-py3-none-any.whl", sdk.Version.String()),
						Replacement: "pulumi-CORE.VERSION-py3-none-any.whl",
					},
					{
						Path:        "requirements\\.txt",
						Pattern:     rootDir + "/artifacts",
						Replacement: "ROOT/artifacts",
					},
				},
				LanguageInfo:       languageInfo,
				ProvidersDirectory: "testdata/providers",
			})
			if err != nil {
				return fmt.Errorf("prepare %s/%s: %w", config.name, modeName, err)
			}
			mode.token = prepare.Token
			if config.typechecker == "pyrefly" {
				// Generated projects inherit these checks and can import their own generated modules.
				configPath := filepath.Join(rootDir, "pyrefly.toml")
				pyreflyConfig := "preset = \"default\"\nenable-fallback-search-path = true\n"
				if err := os.WriteFile(configPath, []byte(pyreflyConfig), 0o600); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (s *languageTests) Close() error {
	var err error
	for _, config := range s.configs {
		for _, mode := range config.modes {
			if mode.handle.Done != nil {
				close(mode.cancel)
				err = errors.Join(err, <-mode.handle.Done)
			}
		}
		if config.closeEngine != nil {
			err = errors.Join(err, config.closeEngine())
		}
	}
	if s.rootDir != "" {
		err = errors.Join(err, os.RemoveAll(s.rootDir))
	}
	for i := len(s.restoreEnv) - 1; i >= 0; i-- {
		err = errors.Join(err, s.restoreEnv[i]())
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
			for _, mode := range config.modes {
				t.Run(fmt.Sprintf("local=%v", mode.local), func(t *testing.T) {
					// Without a generated SDK, local l1- tests cover nothing new.
					if mode.local && strings.HasPrefix(name, "l1-") {
						t.Skip("Skipping l1- tests in local mode")
					}
					if strings.HasPrefix(name, "provider-") && config.name != "default" {
						t.Skip("Skipping non-default provider tests")
					}
					if expected, ok := expectedFailures[name]; ok {
						t.Skipf("Skipping known failure: %s", expected)
					}
					result, err := config.engine.RunLanguageTest(t.Context(), &testingrpc.RunLanguageTestRequest{
						Token: mode.token,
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
