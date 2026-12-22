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
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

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
	cmd := exec.Command("go", "build", "-C", "../../../../pkg", "-o", binary, "./testing/pulumi-test-language")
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
	"l3-deferred-outputs":                "Cannot find name '_arg0_'.",
	"l3-component-primitive-conversions": "primitive conversions accepted by PCL bind, but not lowered correctly by SDK generators", //nolint:lll
	"l2-resource-schema-secret":          "does not preserve schema-secret unknown outputs",
	"l3-range-invoke-output-traversal":   "pulumi#12507: range loop variable captured by reference; indexed output resolves with the wrong index",                  //nolint:lll
	"l2-raw-string-bytes":                "the Node.js SDK does not set accepts_byte_string: strings containing non-UTF8 bytes cannot be received from the engine", //nolint:lll
	"l2-invoke-per-value-deps":           "output aware invokes not yet implemented",
	"l2-call-per-value-deps":             "output aware calls not yet implemented",

	"l2-component-output-value-input-deps": "SDK does not yet set uses_output_values on RegisterResource",
}

// testLanguage runs the language conformance tests for the given runtime ("nodejs" or "bun").
// forceTsc controls whether to pre-compile TypeScript before running.
func testLanguage(t *testing.T, runtime string, forceTsc bool) {
	if testing.Short() {
		t.Skip("skipping language conformance tests in short mode")
	}

	// Set PATH to include the local dist directory so policy can run.
	dist, err := filepath.Abs(filepath.Join("..", "..", "dist"))
	require.NoError(t, err)
	t.Setenv("PATH", fmt.Sprintf("%s%c%s", dist, os.PathListSeparator, os.Getenv("PATH")))

	engineAddress, engine := runTestingHost(t)

	tests, err := engine.GetLanguageTests(t.Context(), &testingrpc.GetLanguageTestsRequest{})
	require.NoError(t, err)

	for _, local := range []bool{false, true} {
		t.Run(fmt.Sprintf("local=%v", local), func(t *testing.T) {
			t.Parallel()

			if local {
				// Local doesn't currently work:
				//
				// npm error   stdout: "error TS2688: Cannot find type definition file for 'node'.\n" +
				// npm error     '  The file is in the program because:\n' +
				// npm error     "    Entry point of type library 'node' specified in compilerOptions\n",
				t.Skip("node doesn't currently work with local SDKs")
			}

			cancel := make(chan bool)

			// Share installed node_modules trees between test projects with
			// identical dependency manifests; see installcache.go.
			installCacheDir := t.TempDir()

			// Run the language plugin
			handle, err := rpcutil.ServeWithOptions(rpcutil.ServeOptions{
				Init: func(srv *grpc.Server) error {
					host := newLanguageHost(t.Context(), engineAddress, runtime, "", "", forceTsc, installCacheDir)
					pulumirpc.RegisterLanguageRuntimeServer(srv, host)
					return nil
				},
				Cancel:  cancel,
				Options: rpcutil.AuthServerInterceptors(rpcutil.ProcessRunToken(), rpcutil.AuthModeRequire),
			})
			require.NoError(t, err)

			// Create a temp project dir for the test to run in
			rootDir, err := filepath.Abs(t.TempDir())
			require.NoError(t, err)

			providersDir := "testdata/providers"
			policyPackDir := "testdata/policies"
			snapshotDir := "./testdata"
			if local {
				snapshotDir += "/local"
			} else {
				snapshotDir += "/published"
			}
			switch runtime {
			case "bun":
				snapshotDir += "/bun"
				providersDir = "testdata/providers-bun"
				policyPackDir = "testdata/policies-bun"
			case "nodejs":
				if forceTsc {
					snapshotDir += "/tsc"
				} else {
					snapshotDir += "/tsnode"
				}
			}

			// Prepare to run the tests
			prepare, err := engine.PrepareLanguageTests(t.Context(), &testingrpc.PrepareLanguageTestsRequest{
				LanguagePluginName:   runtime,
				LanguagePluginTarget: fmt.Sprintf("127.0.0.1:%d", handle.Port),
				TemporaryDirectory:   rootDir,
				SnapshotDirectory:    snapshotDir,
				CoreSdkDirectory:     "../..",
				CoreSdkVersion:       sdk.Version.String(),
				PolicyPackDirectory:  policyPackDir,
				Local:                local,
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
			require.NoError(t, err)

			for _, tt := range tests.Tests {
				t.Run(tt, func(t *testing.T) {
					t.Parallel()

					// We can skip the l1- local tests without any SDK there's nothing new being tested here.
					if local && strings.HasPrefix(tt, "l1-") {
						t.Skip("Skipping l1- tests in local mode")
					}

					if runtime == "bun" {
						if tt == "l2-external-enum" || tt == "l2-namespaced-provider" ||
							tt == "provider-replacement-trigger-component" || tt == "l2-docs" {
							t.Skip(
								"On linux bun has trouble resolving indirect dependencies that point to a local file" +
									"https://github.com/pulumi/pulumi/issues/22100")
						}
					}

					if expected, ok := expectedFailures[tt]; ok {
						t.Skipf("Skipping known failure: %s", expected)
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
		})
	}
}

//nolint:paralleltest // testLanguage uses t.Setenv
func TestLanguageTSC(t *testing.T) {
	testLanguage(t, "nodejs", true)
}

//nolint:paralleltest // testLanguage uses t.Setenv
func TestLanguageTSNode(t *testing.T) {
	testLanguage(t, "nodejs", false)
}

//nolint:paralleltest // testLanguage uses t.Setenv
func TestLanguageBun(t *testing.T) {
	testLanguage(t, "bun", false)
}
