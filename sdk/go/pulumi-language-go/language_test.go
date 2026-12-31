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
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	gocodegen "github.com/pulumi/pulumi/pkg/v3/codegen/go"
	"github.com/pulumi/pulumi/sdk/v3"

	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
	testingrpc "github.com/pulumi/pulumi/sdk/v3/proto/go/testing"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// TestMain runs the language conformance tests with gRPC authentication enforced. The token reaches the
// pulumi-test-language process and the programs started by the language host through the environment.
func TestMain(m *testing.M) {
	//nolint:forbidigo // the conformance tests run in parallel, so they cannot use t.Setenv
	contract.IgnoreError(os.Setenv("PULUMI_GRPC_AUTH", "require"))
	rpcutil.ProcessRunToken()
	os.Exit(m.Run())
}

func runTestingHost(t *testing.T) (string, testingrpc.LanguageTestClient) {
	// We can't just go run the pulumi-test-language package because of
	// https://github.com/golang/go/issues/39172, so we build it to a temp file then run that.
	binary := t.TempDir() + "/pulumi-test-language"
	cmd := exec.Command("go", "build", "-C", "../../../pkg", "-o", binary, "./testing/pulumi-test-language")
	output, err := cmd.CombinedOutput()
	t.Logf("build output: %s", output)
	require.NoError(t, err)

	cmd = exec.Command(binary)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	stderr, err := cmd.StderrPipe()
	require.NoError(t, err)
	stderrReader := bufio.NewReader(stderr)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		for {
			text, err := stderrReader.ReadString('\n')
			if err != nil {
				wg.Done()
				return
			}
			t.Log(text)
		}
	}()

	err = cmd.Start()
	require.NoError(t, err)

	stdoutBytes, err := io.ReadAll(stdout)
	require.NoError(t, err)

	address := string(stdoutBytes)

	conn, err := grpc.NewClient(
		address,
		append(rpcutil.AuthDialOptions(rpcutil.ProcessRunToken()),
			grpc.WithTransportCredentials(insecure.NewCredentials()),
			grpc.WithUnaryInterceptor(rpcutil.OpenTracingClientInterceptor()),
			grpc.WithStreamInterceptor(rpcutil.OpenTracingStreamClientInterceptor()),
			rpcutil.GrpcChannelOptions(),
		)...,
	)
	require.NoError(t, err)

	client := testingrpc.NewLanguageTestClient(conn)

	t.Cleanup(func() {
		require.NoError(t, cmd.Process.Kill())
		wg.Wait()
		// We expect this to error because we just killed it.
		contract.IgnoreError(cmd.Wait())
	})

	return address, client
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

// The conformance suite runs in three configurations, one top-level test
// function per configuration: CI partitions this package's tests across jobs
// by top-level test name (see scripts/get-job-matrix.py), so keeping each
// configuration top level lets them run on separate runners.

func TestLanguagePublished(t *testing.T) {
	t.Parallel()
	testLanguage(t, languageTestConfig{name: "published"})
}

func TestLanguageLocal(t *testing.T) {
	t.Parallel()
	testLanguage(t, languageTestConfig{name: "local", local: true})
}

func TestLanguageExtraTypes(t *testing.T) {
	t.Parallel()
	testLanguage(t, languageTestConfig{
		name: "extra-types",
		// We don't expect extra-types to interact with "local", so we
		// don't believe it is worth it to test independently.
		languageInfo: &gocodegen.GoPackageInfo{
			GenerateResourceContainerTypes: true,
		},
	})
}

type languageTestConfig struct {
	name         string
	local        bool
	languageInfo *gocodegen.GoPackageInfo
}

func testLanguage(t *testing.T, config languageTestConfig) {
	if testing.Short() {
		t.Skip("skipping language conformance tests in short mode")
	}

	engineAddress, engine := runTestingHost(t)

	tests, err := engine.GetLanguageTests(t.Context(), &testingrpc.GetLanguageTestsRequest{})
	require.NoError(t, err)

	cancel := make(chan bool)
	// Run the language plugin
	handle, err := rpcutil.ServeWithOptions(rpcutil.ServeOptions{
		Init: func(srv *grpc.Server) error {
			host := newLanguageHost(engineAddress, "", "", "")
			pulumirpc.RegisterLanguageRuntimeServer(srv, host)
			return nil
		},
		Cancel:  cancel,
		Options: rpcutil.AuthServerInterceptors(rpcutil.ProcessRunToken(), rpcutil.AuthModeRequire),
	})
	require.NoError(t, err)

	// Create a temp project dir for the test to run in
	rootDir := t.TempDir()

	snapshotDir := filepath.Join("./testdata", config.name)

	// Prepare to run the tests
	prepare, err := engine.PrepareLanguageTests(t.Context(), &testingrpc.PrepareLanguageTestsRequest{
		LanguagePluginName:   "go",
		LanguagePluginTarget: fmt.Sprintf("127.0.0.1:%d", handle.Port),
		TemporaryDirectory:   rootDir,
		SnapshotDirectory:    snapshotDir,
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
		LanguageInfo: func() string {
			if config.languageInfo == nil {
				return ""
			}
			b, err := json.Marshal(*config.languageInfo)
			require.NoError(t, err)
			return string(b)
		}(),
	})
	require.NoError(t, err)

	for _, tt := range tests.Tests {
		t.Run(tt, func(t *testing.T) {
			t.Parallel()

			// We can skip the l1- local tests without any SDK there's nothing new being tested here.
			if config.local && strings.HasPrefix(tt, "l1-") {
				t.Skip("Skipping l1- tests in local mode")
			}

			// TODO[https://github.com/pulumi/pulumi/issues/21292]: Skip provider tests for now, we test these
			// with NodeJS and Python only.
			if strings.HasPrefix(tt, "provider-") {
				t.Skip("Skipping provider tests")
			}

			if expected, ok := expectedFailures[tt]; ok {
				t.Skipf("Skipping known failure: %s", expected)
			}

			if tt == "l2-resource-self-reference" &&
				(config.languageInfo == nil || !config.languageInfo.GenerateResourceContainerTypes) {
				t.Skip("Resource array and map inputs require generateResourceContainerTypes; tested in extra-types mode")
			}

			if _, has := programOverrides[tt]; config.local && has {
				t.Skip("Skipping override tests in local mode")
			}

			result, err := engine.RunLanguageTest(t.Context(), &testingrpc.RunLanguageTestRequest{
				Token: prepare.Token,
				Test:  tt,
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

	t.Cleanup(func() {
		close(cancel)
		require.NoError(t, <-handle.Done)
	})
}
