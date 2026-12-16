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

	gocodegen "github.com/pulumi/pulumi/pkg/v3/codegen/go"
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
	cmd := exec.Command("go", "build", "-C", "../../../pkg", "-o", binary, "./testing/pulumi-test-language")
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
	"l2-resource-any":                    "a list inside an any-typed input generates pulumi.Any{...}, but pulumi.Any is a func not a type; does not compile",                    //nolint:lll
	"l2-resource-array-or-any-primitive": "oneOf[array, Any] inputs generate pulumi.Any{...} on the Any arm, but pulumi.Any is a func not a type; does not compile (see #17181)", //nolint:lll
	"l2-resource-array-or-any-object":    "oneOf[array, Any] inputs generate pulumi.Any{...} on the Any arm, but pulumi.Any is a func not a type; does not compile (see #17181)", //nolint:lll
	"l2-config-default-from-invoke":      "config variable defaulting to an invoke result is never declared; generated code does not compile",                                    //nolint:lll
	"l1-config-types-object":             "fails to compile",
	"l1-operator-precedence":             "exporting a conditional expression of type string passes a string, not a pulumi.Input; does not compile", //nolint:lll
	"l1-config-types-optional":           "fails to compile: cfg.GetObject signature mismatch (same as l1-config-types-object)",                     //nolint:lll
	"l1-builtin-try":                     "pulumi#18506 Support try in Go program generation",
	"l1-expand-final":                    "Go program generation does not support `...` argument expansion",
	"l1-builtin-can":                     "pulumi#18570 Support can in Go program generation",
	"l1-builtin-list":                    "list(string) config decoded as string; element/split emit TODO stubs",
	"l1-builtin-object":                  "entries/lookup emit TODO stubs",
	"l1-builtin-range":                   "range emits a TODO stub",
	"l2-builtin-object":                  "entries/lookup emit TODO stubs",
	"l1-builtin-to-json":                 "Go doesn't support output based toJSON",
	"l2-resource-config-objects":         "cannot convert plainBooleanMap (variable of type string) to type pulumi.BoolMap", //nolint:lll
	"l2-resource-schema-secret":          "does not preserve schema-secret unknown outputs",

	"l2-plain": "map literals nested in plain list elements render without a type; generated code does not compile",

	// pulumi/pulumi#18345
	"l2-component-program-resource-ref":   "pulumi#18140: cannot use ref.Value (variable of type pulumi.StringOutput) as string value in return statement",               //nolint:lll
	"l2-component-component-resource-ref": "pulumi#18140: cannot use ref.Value (variable of type pulumi.StringOutput) as string value in return statement",               //nolint:lll
	"l3-range":                            "list(string) and map(string) config values decoded as raw JSON strings by cfg.Require; cannot range over string as list/map", //nolint:lll
	"l3-range-resource-output-traversal":  "pulumi#21678: cannot range over an ArrayOutput",
	"l3-range-invoke-output-traversal":    "pulumi#21678: len() of an invoke's ArrayOutput does not compile",
	"l3-for":                              "syntax errors",
	"l3-for-resource":                     "syntax errors",
	"l3-component-nested":                 "./main.go:10:11: cannot use true (constant of type bool) as pulumi.BoolInput",
	"l3-resource-keyword-overlap":         "same component-input/output type bugs as l3-component-nested; does not compile", //nolint:lll
	"l3-deferred-outputs":                 "does not compile && for expressions are not supported",

	"l3-rewrite-conversions": "does not compile; missing necessary casts for pulumi inputs",

	"l3-component-config-primitives":     "does not compile; missing necessary casts for pulumi inputs",
	"l3-component-config-objects":        "does not compile; missing necessary casts for pulumi inputs",
	"l3-map-keys":                        "does not compile; missing necessary casts for pulumi inputs",
	"l3-component-provider":              "does not compile; missing necessary casts for pulumi inputs and untyped component outputs", //nolint:lll
	"l2-resource-primitive-conversions":  "primitive conversions accepted by PCL bind, but not lowered correctly by SDK generators",   //nolint:lll
	"l3-component-primitive-conversions": "primitive conversions accepted by PCL bind, but not lowered correctly by SDK generators",   //nolint:lll

	"l3-range-list-ref": "fails with syntax errors: undefined: err",
	"l3-range-map-ref":  "fails with syntax errors: mapResource.K1 undefined (type []*nestedobject.Target has no field or method K1)", //nolint:lll
	"l3-range-bool-ref": "fails with syntax errors: index < createBool (mismatched types int and bool)",

	"l2-recover-invoke": "Go SDK output recovery is not implemented",

	"l2-invoke-per-value-deps": "output aware invokes not yet implemented",
	"l2-call-per-value-deps":   "output aware calls not yet implemented",

	"l2-component-output-value-input-deps": "SDK does not yet set uses_output_values on RegisterResource",
}

// Add program overrides here for programs that can't yet be generated correctly due to programgen bugs.
var programOverrides = map[string]*testingrpc.PrepareLanguageTestsRequest_ProgramOverride{
	// config.Require panics. We override the test with one that has a defer to capture the panic and return it
	// as an error so we can assert on it.
	"l1-config-missing": {
		Paths: []string{
			filepath.Join("testdata", "overrides", "l1-config-missing"),
			filepath.Join("testdata", "overrides", "l1-config-missing"),
		},
	},
	// TODO[pulumi/pulumi#18202]: Delete this override when the programgen issue is addressed.
	"l2-component-property-deps": {
		Paths: []string{
			filepath.Join("testdata", "overrides", "l2-component-property-deps"),
		},
	},

	// TODO[pulumi/pulumi#18202]: Delete this override when the programgen issue is addressed.
	"l2-provider-call": {
		Paths: []string{
			filepath.Join("testdata", "overrides", "l2-provider-call"),
		},
	},

	// Doesn't add necessary casts for pulumi inputs
	"l3-component-simple": {
		Paths: []string{
			filepath.Join("testdata", "overrides", "l3-component-simple"),
		},
	},

	// TODO[pulumi/pulumi#18202]: Delete this override when the programgen issue is addressed.
	"l2-provider-call-explicit": {
		Paths: []string{
			filepath.Join("testdata", "overrides", "l2-provider-call-explicit"),
		},
	},

	// TODO: Programgen tries to access map attributes as if they were properties, .X, instead of ["x"]
	"l2-resource-elide-unknowns": {
		Paths: []string{
			filepath.Join("testdata", "overrides", "l2-resource-elide-unknowns"),
		},
	},

	// Programgen wraps the id expression in pulumi.ID(...) which doesn't compile when the id is an output.
	"l2-resource-read-unknown": {
		Paths: []string{
			filepath.Join("testdata", "overrides", "l2-resource-read-unknown"),
		},
	},
}

type languageTestConfig struct {
	name          string
	local         bool
	languageInfo  *gocodegen.GoPackageInfo
	engine        testingrpc.LanguageTestClient
	engineAddress string
	closeEngine   func() error
	cancel        chan bool
	handle        rpcutil.ServeHandle
	token         string
}

type languageTests struct {
	rootDir string
	configs []languageTestConfig
}

func (s *languageTests) Setup() error {
	if testing.Short() {
		return nil
	}
	var err error
	s.rootDir, err = os.MkdirTemp("", "pulumi-go-conformance-*")
	if err != nil {
		return err
	}
	ctx := context.Background()
	s.configs = []languageTestConfig{
		{name: "published"},
		{name: "local", local: true},
		{
			name: "extra-types",
			// Extra types are independent of local SDK generation.
			languageInfo: &gocodegen.GoPackageInfo{GenerateResourceContainerTypes: true},
		},
	}
	for i := range s.configs {
		config := &s.configs[i]
		config.engineAddress, config.engine, config.closeEngine, err = runTestingHost(filepath.Join(s.rootDir, config.name))
		if err != nil {
			return err
		}
		config.cancel = make(chan bool)
		config.handle, err = rpcutil.ServeWithOptions(rpcutil.ServeOptions{
			Init: func(srv *grpc.Server) error {
				host := newLanguageHost(config.engineAddress, "", "", "")
				pulumirpc.RegisterLanguageRuntimeServer(srv, host)
				return nil
			},
			Cancel: config.cancel,
		})
		if err != nil {
			return err
		}
		rootDir := filepath.Join(s.rootDir, config.name)
		var languageInfo string
		if config.languageInfo != nil {
			b, err := json.Marshal(config.languageInfo)
			if err != nil {
				return err
			}
			languageInfo = string(b)
		}
		prepare, err := config.engine.PrepareLanguageTests(ctx, &testingrpc.PrepareLanguageTestsRequest{
			LanguagePluginName:   "go",
			LanguagePluginTarget: fmt.Sprintf("127.0.0.1:%d", config.handle.Port),
			TemporaryDirectory:   rootDir,
			SnapshotDirectory:    filepath.Join("testdata", config.name),
			CoreSdkDirectory:     "../..",
			CoreSdkVersion:       sdk.Version.String(),
			PolicyPackDirectory:  "./testdata/policies",
			Local:                config.local,
			SnapshotEdits: []*testingrpc.PrepareLanguageTestsRequest_Replacement{
				{
					Path:        "(.+/)?go\\.mod",
					Pattern:     rootDir + "/",
					Replacement: "/ROOT/",
				},
			},
			ProgramOverrides: programOverrides,
			LanguageInfo:     languageInfo,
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
			// We can skip the l1- local tests without any SDK there's nothing new being tested here.
			if config.local && strings.HasPrefix(name, "l1-") {
				t.Skip("Skipping l1- tests in local mode")
			}
			// TODO[https://github.com/pulumi/pulumi/issues/21292]: Provider tests run with NodeJS and Python only.
			if strings.HasPrefix(name, "provider-") {
				t.Skip("Skipping provider tests")
			}
			if expected, ok := expectedFailures[name]; ok {
				t.Skipf("Skipping known failure: %s", expected)
			}
			if name == "l2-resource-self-reference" &&
				(config.languageInfo == nil || !config.languageInfo.GenerateResourceContainerTypes) {
				t.Skip("Resource array and map inputs require generateResourceContainerTypes; tested in extra-types mode")
			}
			if _, has := programOverrides[name]; config.local && has {
				t.Skip("Skipping override tests in local mode")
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
}
