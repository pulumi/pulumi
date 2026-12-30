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

package ints

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/blang/semver"
	"github.com/charmbracelet/x/ansi"
	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/pkg/v3/engine"
	"github.com/pulumi/pulumi/pkg/v3/secrets/cloud"
	"github.com/pulumi/pulumi/pkg/v3/secrets/passphrase"
	"github.com/pulumi/pulumi/pkg/v3/testing/integration"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/fsutil"
	"github.com/pulumi/pulumi/tests/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/websocket"
)

// TestPrintfNodeJS tests that we capture stdout and stderr streams properly, even when the last line lacks an \n.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestPrintfNodeJS(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:                    filepath.Join("printf", "nodejs"),
		Dependencies:           []string{"@pulumi/pulumi"},
		Quick:                  true,
		ExtraRuntimeValidation: printfTestValidation,
	})
}

// TestYarnNodeJS exercises ProgramTest's yarn path
func TestYarnNodeJS(t *testing.T) {
	t.Setenv("PULUMI_TEST_USE_NPM", "false")
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("empty", "nodejs"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		NoParallel:   true,
	})
}

// TestNpmNodeJS exercises ProgramTest's npm path
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestNpmNodeJS(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("empty", "nodejs"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		UseNpm:       true,
	})
}

// Tests emitting many engine events doesn't result in a performance problem.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestEngineEventPerf(t *testing.T) {
	t.Skip() // TODO[pulumi/pulumi#7883]

	// Prior to pulumi/pulumi#2303, a preview or update would take ~40s.
	// Since then, it should now be down to ~4s, with additional padding,
	// since some Travis machines (especially the macOS ones) seem quite slow
	// to begin with.
	benchmarkEnforcer := &integration.AssertPerfBenchmark{
		T:                  t,
		MaxPreviewDuration: 8 * time.Second,
		MaxUpdateDuration:  8 * time.Second,
	}

	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          "ee_perf",
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		ReportStats:  benchmarkEnforcer,
	})
}

// TestEngineEvents ensures that the test framework properly records and reads engine events.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestEngineEvents(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          "single_resource",
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			// Ensure that we have a non-empty list of events.
			assert.NotEmpty(t, stackInfo.Events)

			// Ensure that we have three "ResourcePre" events: one for the stack and one for our resource
			// and one for the provider
			preEventResourceTypes := []string{}
			for _, e := range stackInfo.Events {
				if e.ResourcePreEvent != nil {
					fmt.Println(e.ResourcePreEvent.Metadata.Type)
					preEventResourceTypes = append(preEventResourceTypes, e.ResourcePreEvent.Metadata.Type)
				}
			}

			require.Len(t, preEventResourceTypes, 3)
			assert.Contains(t, preEventResourceTypes, "pulumi:pulumi:Stack")
			assert.Contains(t, preEventResourceTypes, "pulumi-nodejs:dynamic:Resource")
			assert.Contains(t, preEventResourceTypes, "pulumi:providers:pulumi-nodejs")
		},
	})
}

// TestProjectMainNodejs tests out the ability to override the main entrypoint.
func TestProjectMainNodejs(t *testing.T) {
	test := integration.ProgramTestOptions{
		Dir:          "project_main/nodejs",
		Dependencies: []string{"@pulumi/pulumi"},
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			// Simple runtime validation that just ensures the checkpoint was written and read.
			require.NotNil(t, stackInfo.Deployment)
		},
	}
	integration.ProgramTest(t, &test)

	t.Run("AbsolutePath", func(t *testing.T) {
		t.Parallel()

		e := ptesting.NewEnvironment(t)
		defer e.DeleteIfNotFailed()
		e.ImportDirectory("project_main_abs")

		// write a new Pulumi.yaml using the absolute path of the environment as "main"
		yamlPath := filepath.Join(e.RootPath, "Pulumi.yaml")
		absYamlContents := fmt.Sprintf(
			"name: project_main_abs\ndescription: A program with an absolute entry point\nruntime: nodejs\nmain: %s\n",
			e.RootPath,
		)
		t.Logf("writing new Pulumi.yaml: \npath: %s\ncontents:%s", yamlPath, absYamlContents)
		if err := os.WriteFile(yamlPath, []byte(absYamlContents), 0o600); err != nil {
			t.Error(err)
			return
		}

		e.InstallDependencies()
		e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
		e.RunCommand("pulumi", "stack", "init", "main-abs")
		e.RunCommand("pulumi", "preview")
		e.RunCommand("pulumi", "stack", "rm", "--yes")
	})

	t.Run("ParentFolder", func(t *testing.T) {
		t.Parallel()

		e := ptesting.NewEnvironment(t)
		defer e.DeleteIfNotFailed()
		e.ImportDirectory("project_main_parent")

		// The program and its package.json live in foo/; the Pulumi.yaml is nested in foo/bar with
		// `main: ../../foo`. Install the SDK into the program directory so it resolves locally.
		ptesting.InstallDependencies(t, filepath.Join(e.RootPath, "foo"))
		// then virtually change directory to the location of the nested Pulumi.yaml
		e.CWD = filepath.Join(e.RootPath, "foo", "bar")

		e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
		e.RunCommand("pulumi", "stack", "init", "main-parent")
		e.RunCommand("pulumi", "preview")
		e.RunCommand("pulumi", "stack", "rm", "--yes")
	})
}

// TestStackProjectName ensures we can read the Pulumi stack and project name from within the program.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestStackProjectName(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		RequireService: true,

		Dir:          "stack_project_name",
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
	})
}

func TestRemoveWithResourcesBlocked(t *testing.T) {
	t.Parallel()

	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()
	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())

	stackName, err := resource.NewUniqueHex("rm-test-", 8, -1)
	contract.AssertNoErrorf(err, "resource.NewUniqueHex should not fail with no maximum length is set")

	e.ImportDirectory("single_resource")
	e.RunCommand("pulumi", "stack", "init", stackName)
	e.InstallDependencies()
	e.RunCommand("pulumi", "up", "--non-interactive", "--yes", "--skip-preview")
	_, stderr := e.RunCommandExpectError("pulumi", "stack", "rm", "--yes")
	assert.Contains(t, stderr, "--force")
	e.RunCommand("pulumi", "destroy", "--skip-preview", "--non-interactive", "--yes")
	e.RunCommand("pulumi", "stack", "rm", "--yes")
}

// TestStackOutputs ensures we can export variables from a stack and have them get recorded as outputs.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestStackOutputsNodeJS(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("stack_outputs", "nodejs"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			// Ensure the checkpoint contains a single resource, the Stack, with two outputs.
			fmt.Printf("Deployment: %v", stackInfo.Deployment)
			require.NotNil(t, stackInfo.Deployment)
			require.Len(t, stackInfo.Deployment.Resources, 1)
			stackRes := stackInfo.Deployment.Resources[0]
			require.NotNil(t, stackRes)
			assert.Equal(t, resource.RootStackType, stackRes.URN.Type())
			assert.Empty(t, stackRes.Inputs)
			require.Len(t, stackRes.Outputs, 2)
			assert.Equal(t, "ABC", stackRes.Outputs["xyz"])
			assert.Equal(t, float64(42), stackRes.Outputs["foo"])
		},
	})
}

// TestStackOutputsProgramErrorNodeJS tests that when a program error occurs, we update any
// updated stack outputs, but otherwise leave others untouched.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestStackOutputsProgramErrorNodeJS(t *testing.T) {
	d := filepath.Join("stack_outputs_program_error", "nodejs")

	validateOutputs := func(
		expected map[string]any,
	) func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
		return func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			assert.Equal(t, expected, stackInfo.RootResource.Outputs)
		}
	}

	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join(d, "step1"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		ExtraRuntimeValidation: validateOutputs(map[string]any{
			"xyz": "ABC",
			"foo": float64(42),
		}),
		EditDirs: []integration.EditDir{
			{
				Dir:           filepath.Join(d, "step2"),
				Additive:      true,
				ExpectFailure: true,
				// A program error in TypeScript means we won't get any new stack outputs from the module exports,
				// so we expect the values to remain the same.
				ExtraRuntimeValidation: validateOutputs(map[string]any{
					"xyz": "ABC",
					"foo": float64(42),
				}),
			},
		},
	})
}

// TestStackOutputsResourceErrorNodeJS ensures that prior stack outputs aren't overwritten when a
// resource operation error occurs during an update.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestStackOutputsResourceErrorNodeJS(t *testing.T) {
	d := filepath.Join("stack_outputs_resource_error", "nodejs")

	validateOutputs := func(
		expected map[string]any,
	) func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
		return func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			assert.Equal(t, expected, stackInfo.RootResource.Outputs)
		}
	}

	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join(d, "step1"),
		Dependencies: []string{"@pulumi/pulumi"},
		LocalProviders: []integration.LocalDependency{
			{Package: "testprovider", Path: testutil.TestProviderDir(t)},
		},
		Quick: true,
		ExtraRuntimeValidation: validateOutputs(map[string]any{
			"xyz": "ABC",
			"foo": float64(42),
		}),
		EditDirs: []integration.EditDir{
			{
				Dir:           filepath.Join(d, "step2"),
				Additive:      true,
				ExpectFailure: true,
				// Expect the values to remain the same because the deployment ends before RegisterResourceOutputs is
				// called for the stack.
				ExtraRuntimeValidation: validateOutputs(map[string]any{
					"xyz": "ABC",
					"foo": float64(42),
				}),
			},
			{
				Dir:           filepath.Join(d, "step3"),
				Additive:      true,
				ExpectFailure: true,
				// Expect the values to be updated.
				ExtraRuntimeValidation: validateOutputs(map[string]any{
					"xyz": "DEF",
					"foo": float64(1),
				}),
			},
		},
	})
}

// TestStackOutputsJSON ensures the CLI properly formats stack outputs as JSON when requested.
func TestStackOutputsJSON(t *testing.T) {
	t.Parallel()
	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()
	e.ImportDirectory(filepath.Join("stack_outputs", "nodejs"))
	e.InstallDependencies()
	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
	e.RunCommand("pulumi", "stack", "init", "stack-outs")
	e.RunCommand("pulumi", "up", "--non-interactive", "--yes", "--skip-preview")
	stdout, _ := e.RunCommand("pulumi", "stack", "output", "--json")
	assert.Equal(t, `{
  "foo": 42,
  "xyz": "ABC"
}
`, stdout)
}

func TestStrictFlag(t *testing.T) {
	t.Parallel()

	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()

	integration.CreateBasicPulumiRepo(e)
	e.ImportDirectory("iterative-constraints")
	e.SetBackend(e.LocalURL())
	e.RunCommand("pulumi", "plugin", "install", "resource", "random", "4.18.3")
	e.RunCommand("pulumi", "install")
	e.RunCommand("pulumi", "stack", "init", "strict-flag")

	_, stderr := e.RunCommandExpectError("pulumi", "up", "--skip-preview", "--strict")
	assert.Equal(t,
		"error: --strict cannot be used with --skip-preview; strict requires a preview",
		strings.Trim(stderr, "\r\n"))

	logs, _ := e.RunCommandExpectError("pulumi", "up", "--strict", "--yes")
	assert.Contains(t, logs,
		"error: create is not allowed by the plan: no steps were expected for this resource")

	logs, _ = e.RunCommand("pulumi", "up", "--skip-preview", "--yes")
	assert.Contains(t, logs, " created\n") // Some number of resources will be created.

	// Clean up.
	e.RunCommand("pulumi", "destroy", "--skip-preview", "--yes")
	e.RunCommand("pulumi", "stack", "rm", "strict-flag", "--yes")
}

// TestStackOutputsDisplayed ensures that outputs are printed at the end of an update
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestStackOutputsDisplayed(t *testing.T) {
	stdout := &bytes.Buffer{}
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("stack_outputs", "nodejs"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        false,
		Verbose:      true,
		Stdout:       stdout,
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			output := stdout.String()

			// ensure we get the outputs info both for the normal update, and for the no-change update.
			assert.Contains(t, output, "Outputs:\n    foo: 42\n    xyz: \"ABC\"\n\nResources:\n    + 1 created")
			assert.Contains(t, output, "Outputs:\n    foo: 42\n    xyz: \"ABC\"\n\nResources:\n    1 unchanged")
		},
	})
}

// TestStackOutputsSuppressed ensures that outputs whose values are intentionally suppresses don't show.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestStackOutputsSuppressed(t *testing.T) {
	stdout := &bytes.Buffer{}
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:                    filepath.Join("stack_outputs", "nodejs"),
		Dependencies:           []string{"@pulumi/pulumi"},
		Quick:                  false,
		Verbose:                true,
		Stdout:                 stdout,
		UpdateCommandlineFlags: []string{"--suppress-outputs"},
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			output := stdout.String()
			assert.NotContains(t, output, "Outputs:\n    foo: 42\n    xyz: \"ABC\"\n")
			assert.NotContains(t, output, "Outputs:\n    foo: 42\n    xyz: \"ABC\"\n")
		},
	})
}

// TestStackParenting tests out that stacks and components are parented correctly.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestStackParenting(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          "stack_parenting",
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			// Ensure the checkpoint contains resources parented correctly.  This should look like this:
			//
			//     A      F
			//    / \      \
			//   B   C      G
			//      / \
			//     D   E
			//
			// with the caveat, of course, that A and F will share a common parent, the implicit stack.

			require.NotNil(t, stackInfo.Deployment)
			require.Len(t, stackInfo.Deployment.Resources, 9)
			stackRes := stackInfo.Deployment.Resources[0]
			require.NotNil(t, stackRes)
			assert.Equal(t, resource.RootStackType, stackRes.Type)
			assert.Equal(t, "", string(stackRes.Parent))

			urns := make(map[string]resource.URN)
			for _, res := range stackInfo.Deployment.Resources[1:] {
				require.NotNil(t, res)

				urns[res.URN.Name()] = res.URN
				switch res.URN.Name() {
				case "a", "f":
					assert.NotEqual(t, "", res.Parent)
					assert.Equal(t, stackRes.URN, res.Parent)
				case "b", "c":
					assert.Equal(t, urns["a"], res.Parent)
				case "d", "e":
					assert.Equal(t, urns["c"], res.Parent)
				case "g":
					assert.Equal(t, urns["f"], res.Parent)
				case "default":
					// Default providers should have the stack as a parent, but auto-parenting has been
					// disabled so they won't have a parent for now.
					assert.Equal(t, resource.URN(""), res.Parent)
				default:
					require.FailNowf(t, "unexpected resource", "unexpected name %s", res.URN.Name())
				}
			}
		},
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestStackBadParenting(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:           "stack_bad_parenting",
		Dependencies:  []string{"@pulumi/pulumi"},
		Quick:         true,
		ExpectFailure: true,
	})
}

// TestStackDependencyGraph tests that the dependency graph of a stack is saved
// in the checkpoint file.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestStackDependencyGraph(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          "stack_dependencies",
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			require.NotNil(t, stackInfo.Deployment)
			latest := stackInfo.Deployment
			assert.True(t, len(latest.Resources) >= 2)
			sawFirst := false
			sawSecond := false
			for _, res := range latest.Resources {
				urn := string(res.URN)
				if strings.Contains(urn, "dynamic:Resource::first") {
					// The first resource doesn't depend on anything.
					assert.Empty(t, res.Dependencies)
					sawFirst = true
				} else if strings.Contains(urn, "dynamic:Resource::second") {
					// The second resource uses an Output property of the first resource, so it
					// depends directly on first.
					require.Len(t, res.Dependencies, 1)
					assert.True(t, strings.Contains(string(res.Dependencies[0]), "dynamic:Resource::first"))
					sawSecond = true
				}
			}

			assert.True(t, sawFirst && sawSecond)
		},
	})
}

// Tests basic configuration from the perspective of a Pulumi program.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestConfigBasicNodeJS(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("config_basic", "nodejs"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		Config: map[string]string{
			"aConfigValue": "this value is a value",
		},
		Secrets: map[string]string{
			"bEncryptedSecret": "this super secret is encrypted",
		},
		OrderedConfig: []integration.ConfigValue{
			{Key: "outer.inner", Value: "value", Path: true},
			{Key: "names[0]", Value: "a", Path: true},
			{Key: "names[1]", Value: "b", Path: true},
			{Key: "names[2]", Value: "c", Path: true},
			{Key: "names[3]", Value: "super secret name", Path: true, Secret: true},
			{Key: "servers[0].port", Value: "80", Path: true},
			{Key: "servers[0].host", Value: "example", Path: true},
			{Key: "a.b[0].c", Value: "true", Path: true},
			{Key: "a.b[1].c", Value: "false", Path: true},
			{Key: "tokens[0]", Value: "shh", Path: true, Secret: true},
			{Key: "foo.bar", Value: "don't tell", Path: true, Secret: true},
		},
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestConfigCaptureNodeJS(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("config_capture_e2e", "nodejs"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		Config: map[string]string{
			"value": "it works",
		},
	})
}

// Tests that accessing config secrets using non-secret APIs results in warnings being logged.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestConfigSecretsWarnNodeJS(t *testing.T) {
	// TODO[pulumi/pulumi#7127]: Re-enabled the warning.
	t.Skip("Temporarily skipping test until we've re-enabled the warning - pulumi/pulumi#7127")
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("config_secrets_warn", "nodejs"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		Config: map[string]string{
			"plainstr1":  "1",
			"plainstr2":  "2",
			"plainstr3":  "3",
			"plainstr4":  "4",
			"plainbool1": "true",
			"plainbool2": "true",
			"plainbool3": "true",
			"plainbool4": "true",
			"plainnum1":  "1",
			"plainnum2":  "2",
			"plainnum3":  "3",
			"plainnum4":  "4",
			"plainobj1":  "{}",
			"plainobj2":  "{}",
			"plainobj3":  "{}",
			"plainobj4":  "{}",
		},
		Secrets: map[string]string{
			"str1":  "1",
			"str2":  "2",
			"str3":  "3",
			"str4":  "4",
			"bool1": "true",
			"bool2": "true",
			"bool3": "true",
			"bool4": "true",
			"num1":  "1",
			"num2":  "2",
			"num3":  "3",
			"num4":  "4",
			"obj1":  "{}",
			"obj2":  "{}",
			"obj3":  "{}",
			"obj4":  "{}",
		},
		OrderedConfig: []integration.ConfigValue{
			{Key: "parent1.foo", Value: "plain1", Path: true},
			{Key: "parent1.bar", Value: "secret1", Path: true, Secret: true},
			{Key: "parent2.foo", Value: "plain2", Path: true},
			{Key: "parent2.bar", Value: "secret2", Path: true, Secret: true},
			{Key: "names1[0]", Value: "plain1", Path: true},
			{Key: "names1[1]", Value: "secret1", Path: true, Secret: true},
			{Key: "names2[0]", Value: "plain2", Path: true},
			{Key: "names2[1]", Value: "secret2", Path: true, Secret: true},
		},
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			assert.NotEmpty(t, stackInfo.Events)
			//nolint:lll
			expectedWarnings := []string{
				"Configuration 'config_secrets_node:str1' value is a secret; use `getSecret` instead of `get`",
				"Configuration 'config_secrets_node:str2' value is a secret; use `requireSecret` instead of `require`",
				"Configuration 'config_secrets_node:bool1' value is a secret; use `getSecretBoolean` instead of `getBoolean`",
				"Configuration 'config_secrets_node:bool2' value is a secret; use `requireSecretBoolean` instead of `requireBoolean`",
				"Configuration 'config_secrets_node:num1' value is a secret; use `getSecretNumber` instead of `getNumber`",
				"Configuration 'config_secrets_node:num2' value is a secret; use `requireSecretNumber` instead of `requireNumber`",
				"Configuration 'config_secrets_node:obj1' value is a secret; use `getSecretObject` instead of `getObject`",
				"Configuration 'config_secrets_node:obj2' value is a secret; use `requireSecretObject` instead of `requireObject`",
				"Configuration 'config_secrets_node:parent1' value is a secret; use `getSecretObject` instead of `getObject`",
				"Configuration 'config_secrets_node:parent2' value is a secret; use `requireSecretObject` instead of `requireObject`",
				"Configuration 'config_secrets_node:names1' value is a secret; use `getSecretObject` instead of `getObject`",
				"Configuration 'config_secrets_node:names2' value is a secret; use `requireSecretObject` instead of `requireObject`",
			}
			for _, warning := range expectedWarnings {
				var found bool
				for _, event := range stackInfo.Events {
					if event.DiagnosticEvent != nil && event.DiagnosticEvent.Severity == "warning" &&
						strings.Contains(event.DiagnosticEvent.Message, warning) {
						found = true
						break
					}
				}
				assert.True(t, found, "expected warning %q", warning)
			}

			// These keys should not be in any warning messages.
			unexpectedWarnings := []string{
				"plainstr1",
				"plainstr2",
				"plainstr3",
				"plainstr4",
				"plainbool1",
				"plainbool2",
				"plainbool3",
				"plainbool4",
				"plainnum1",
				"plainnum2",
				"plainnum3",
				"plainnum4",
				"plainobj1",
				"plainobj2",
				"plainobj3",
				"plainobj4",
				"str3",
				"str4",
				"bool3",
				"bool4",
				"num3",
				"num4",
				"obj3",
				"obj4",
			}
			for _, warning := range unexpectedWarnings {
				for _, event := range stackInfo.Events {
					if event.DiagnosticEvent != nil {
						assert.NotContains(t, event.DiagnosticEvent.Message, warning)
					}
				}
			}
		},
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestInvalidVersionInPackageJson(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("invalid_package_json"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		Config:       map[string]string{},
	})
}

// Tests an explicit provider instance.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestExplicitProvider(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          "explicit_provider",
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			require.NotNil(t, stackInfo.Deployment)
			latest := stackInfo.Deployment

			// Expect one stack resource, two provider resources, and two custom resources.
			assert.True(t, len(latest.Resources) == 5)

			var defaultProvider *apitype.ResourceV3
			var explicitProvider *apitype.ResourceV3
			for _, res := range latest.Resources {
				urn := res.URN
				switch urn.Name() {
				case "default":
					assert.True(t, providers.IsProviderType(res.Type))
					assert.Nil(t, defaultProvider)
					prov := res
					defaultProvider = &prov

				case "p":
					assert.True(t, providers.IsProviderType(res.Type))
					assert.Nil(t, explicitProvider)
					prov := res
					explicitProvider = &prov

				case "a":
					prov, err := providers.ParseReference(res.Provider)
					require.NoError(t, err)
					require.NotNil(t, defaultProvider)
					defaultRef, err := providers.NewReference(defaultProvider.URN, defaultProvider.ID)
					require.NoError(t, err)
					assert.Equal(t, defaultRef.String(), prov.String())

				case "b":
					prov, err := providers.ParseReference(res.Provider)
					require.NoError(t, err)
					require.NotNil(t, explicitProvider)
					explicitRef, err := providers.NewReference(explicitProvider.URN, explicitProvider.ID)
					require.NoError(t, err)
					assert.Equal(t, explicitRef.String(), prov.String())
				}
			}

			require.NotNil(t, defaultProvider)
			require.NotNil(t, explicitProvider)
		},
	})
}

// Tests that reads of unknown IDs do not fail.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestGetCreated(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          "get_created",
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
	})
}

// TestProviderSecretConfig that a first class provider can be created when it has secrets as part of its config.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestProviderSecretConfig(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          "provider_secret_config",
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestResourceWithSecretSerializationNodejs(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("secret_outputs", "nodejs"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			// The program exports three resources:
			//   1. One named `withSecret` who's prefix property should be secret, specified via `pulumi.secret()`.
			//   2. One named `withSecretAdditional` who's prefix property should be a secret, specified via
			//      additionalSecretOutputs.
			//   3. One named `withoutSecret` which should not be a secret.
			// We serialize both of the these as POJO objects, so they appear as maps in the output.
			withSecretProps, ok := stackInfo.Outputs["withSecret"].(map[string]any)
			assert.Truef(t, ok, "POJO output was not serialized as a map")

			withSecretAdditionalProps, ok := stackInfo.Outputs["withSecretAdditional"].(map[string]any)
			assert.Truef(t, ok, "POJO output was not serialized as a map")

			withoutSecretProps, ok := stackInfo.Outputs["withoutSecret"].(map[string]any)
			assert.Truef(t, ok, "POJO output was not serialized as a map")

			// The secret prop should have been serialized as a secret
			secretPropValue, ok := withSecretProps["prefix"].(map[string]any)
			assert.Truef(t, ok, "secret output was not serialized as a secret")
			assert.Equal(t, resource.SecretSig, secretPropValue[resource.SigKey].(string))

			// The other secret prop should have been serialized as a secret
			secretAdditionalPropValue, ok := withSecretAdditionalProps["prefix"].(map[string]any)
			assert.Truef(t, ok, "secret output was not serialized as a secret")
			assert.Equal(t, resource.SecretSig, secretAdditionalPropValue[resource.SigKey].(string))

			// And here, the prop was not set, it should just be a string value
			_, isString := withoutSecretProps["prefix"].(string)
			assert.Truef(t, isString, "non-secret output was not a string")
		},
	})
}

//nolint:paralleltest // mutates environment variables
func TestPasswordlessPassphraseSecretsProvider(t *testing.T) {
	testOptions := integration.ProgramTestOptions{
		Dir:             "cloud_secrets_provider",
		Dependencies:    []string{"@pulumi/pulumi"},
		SecretsProvider: "passphrase",
		Env:             []string{"PULUMI_CONFIG_PASSPHRASE=\"\""},
		Secrets: map[string]string{
			"mysecret": "THISISASECRET",
		},
		CloudURL:   integration.MakeTempBackend(t),
		NoParallel: true, // mutates environment variables
	}

	workingTestOptions := testOptions.With(integration.ProgramTestOptions{
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			t.Setenv("PULUMI_CONFIG_PASSPHRASE", "password")
			secretsProvider := stackInfo.Deployment.SecretsProviders
			require.NotNil(t, secretsProvider)
			assert.Equal(t, secretsProvider.Type, "passphrase")

			_, err := passphrase.NewPromptingPassphraseSecretsManagerFromState(t.Context(), secretsProvider.State)
			require.NoError(t, err)

			out, ok := stackInfo.Outputs["out"].(map[string]any)
			assert.True(t, ok)

			_, ok = out["ciphertext"]
			assert.True(t, ok)
		},
	})

	brokenTestOptions := testOptions.With(integration.ProgramTestOptions{
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			secretsProvider := stackInfo.Deployment.SecretsProviders
			require.NotNil(t, secretsProvider)
			assert.Equal(t, secretsProvider.Type, "passphrase")

			_, err := passphrase.NewPromptingPassphraseSecretsManagerFromState(t.Context(), secretsProvider.State)
			assert.Error(t, err) //nolint:forbidigo // pre-existing
		},
	})

	t.Run("works-when-passphrase-set", func(t *testing.T) {
		integration.ProgramTest(t, &workingTestOptions)
	})

	t.Run("error-when-passphrase-not-set", func(t *testing.T) {
		integration.ProgramTest(t, &brokenTestOptions)
	})
}

func TestCloudSecretProvider(t *testing.T) {
	t.Parallel()

	awsKmsKeyAlias := os.Getenv("PULUMI_TEST_KMS_KEY_ALIAS")
	if awsKmsKeyAlias == "" {
		t.Skipf("Skipping: PULUMI_TEST_KMS_KEY_ALIAS is not set")
	}

	azureKeyVault := os.Getenv("PULUMI_TEST_AZURE_KEY")
	if azureKeyVault == "" {
		t.Skipf("Skipping: PULUMI_TEST_AZURE_KEY is not set")
	}

	gcpKmsKey := os.Getenv("PULUMI_TEST_GCP_KEY")
	if gcpKmsKey == "" {
		t.Skipf("Skipping: PULUMI_TEST_GCP_KEY is not set")
	}

	// Generic test options for all providers
	testOptions := integration.ProgramTestOptions{
		Dir:             "cloud_secrets_provider",
		Dependencies:    []string{"@pulumi/pulumi"},
		SecretsProvider: "awskms://alias/" + awsKmsKeyAlias,
		Secrets: map[string]string{
			"mysecret": "THISISASECRET",
		},
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			secretsProvider := stackInfo.Deployment.SecretsProviders
			require.NotNil(t, secretsProvider)
			assert.Equal(t, secretsProvider.Type, "cloud")

			_, err := cloud.NewCloudSecretsManagerFromState(secretsProvider.State)
			require.NoError(t, err)

			out, ok := stackInfo.Outputs["out"].(map[string]any)
			assert.True(t, ok)

			_, ok = out["ciphertext"]
			assert.True(t, ok)
		},
	}

	localTestOptions := testOptions.With(integration.ProgramTestOptions{
		CloudURL: integration.MakeTempBackend(t),
	})

	azureTestOptions := testOptions.With(integration.ProgramTestOptions{
		SecretsProvider: "azurekeyvault://" + azureKeyVault,
	})

	gcpTestOptions := testOptions.With(integration.ProgramTestOptions{
		SecretsProvider: "gcpkms://projects/" + gcpKmsKey,
	})

	// Run with default Pulumi service backend
	//
	//nolint:paralleltest // ProgramTest calls t.Parallel()
	t.Run("service", func(t *testing.T) { integration.ProgramTest(t, &testOptions) })

	// Check Azure secrets provider
	//
	//nolint:paralleltest // ProgramTest calls t.Parallel()
	t.Run("azure", func(t *testing.T) { integration.ProgramTest(t, &azureTestOptions) })

	// Check gcloud secrets provider
	//
	//nolint:paralleltest // ProgramTest calls t.Parallel()
	t.Run("gcp", func(t *testing.T) { integration.ProgramTest(t, &gcpTestOptions) })

	// Also run with local diy backend
	//
	//nolint:paralleltest // ProgramTest calls t.Parallel()
	t.Run("local", func(t *testing.T) { integration.ProgramTest(t, &localTestOptions) })
}

// Tests enum outputs
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestEnumOutputNode(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("enums", "nodejs"),
		Dependencies: []string{"@pulumi/pulumi"},
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			require.NotNil(t, stack.Outputs)
			assert.Equal(t, "Burgundy", stack.Outputs["myTreeType"])
			assert.Equal(t, "Pulumi Planters Inc.foo", stack.Outputs["myTreeFarmChanged"])
			assert.Equal(t, "My Burgundy Rubber tree is from Pulumi Planters Inc.", stack.Outputs["mySentence"])
		},
	})
}

// Test remote component construction with a child resource that takes a long time to be created, ensuring it's created.
func TestConstructSlowNode(t *testing.T) {
	t.Parallel()

	localProvider := testComponentSlowLocalProvider(t)

	var opts *integration.ProgramTestOptions

	testDir := "construct_component_slow"
	integration.RunComponentSetup(t, testDir)

	opts = &integration.ProgramTestOptions{
		Dir:            filepath.Join(testDir, "nodejs"),
		Dependencies:   []string{"@pulumi/pulumi"},
		LocalProviders: []integration.LocalDependency{localProvider},
		Quick:          true,
		NoParallel:     true,
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			require.NotNil(t, stackInfo.Deployment)
			require.Len(t, stackInfo.Deployment.Resources, 5)
			stackRes := stackInfo.Deployment.Resources[0]
			require.NotNil(t, stackRes)
			assert.Equal(t, resource.RootStackType, stackRes.Type)
			assert.Equal(t, "", string(stackRes.Parent))
		},
	}
	integration.ProgramTest(t, opts)
}

// Test remote component construction with prompt inputs.
func TestConstructPlainNode(t *testing.T) {
	t.Parallel()

	testDir := "construct_component_plain"
	integration.RunComponentSetup(t, testDir)

	tests := []struct {
		componentDir          string
		expectedResourceCount int
	}{
		{
			componentDir:          "testcomponent",
			expectedResourceCount: 9,
		},
		{
			componentDir:          "testcomponent-python",
			expectedResourceCount: 9,
		},
		{
			componentDir:          "testcomponent-go",
			expectedResourceCount: 8, // One less because no dynamic provider.
		},
	}

	//nolint:paralleltest // ProgramTest calls t.Parallel()
	for _, test := range tests {
		t.Run(test.componentDir, func(t *testing.T) {
			localProviders := []integration.LocalDependency{
				{Package: "testcomponent", Path: filepath.Join(testDir, test.componentDir)},
			}
			integration.ProgramTest(t,
				optsForConstructPlainNode(t, test.expectedResourceCount, localProviders))
		})
	}
}

func optsForConstructPlainNode(
	t *testing.T, expectedResourceCount int, localProviders []integration.LocalDependency,
) *integration.ProgramTestOptions {
	return &integration.ProgramTestOptions{
		Dir:            filepath.Join("construct_component_plain", "nodejs"),
		Dependencies:   []string{"@pulumi/pulumi"},
		LocalProviders: localProviders,
		Quick:          true,
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			require.NotNil(t, stackInfo.Deployment)
			assert.Equal(t, expectedResourceCount, len(stackInfo.Deployment.Resources))
		},
	}
}

// Test remote component inputs properly handle unknowns.
func TestConstructUnknownNode(t *testing.T) {
	t.Parallel()
	testConstructUnknown(t, "nodejs", "@pulumi/pulumi")
}

// Test methods on remote components.
func TestConstructMethodsNode(t *testing.T) {
	t.Parallel()

	testDir := "construct_component_methods"
	integration.RunComponentSetup(t, testDir)

	tests := []struct {
		componentDir string
	}{
		{
			componentDir: "testcomponent",
		},
		{
			componentDir: "testcomponent-python",
		},
		{
			componentDir: "testcomponent-go",
		},
	}

	//nolint:paralleltest // ProgramTest calls t.Parallel()
	for _, test := range tests {
		t.Run(test.componentDir, func(t *testing.T) {
			localProvider := integration.LocalDependency{
				Package: "testcomponent", Path: filepath.Join(testDir, test.componentDir),
			}
			integration.ProgramTest(t, &integration.ProgramTestOptions{
				Dir:            filepath.Join(testDir, "nodejs"),
				Dependencies:   []string{"@pulumi/pulumi"},
				LocalProviders: []integration.LocalDependency{localProvider},
				Quick:          true,
				ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
					assert.Equal(t, "Hello World, Alice!", stackInfo.Outputs["message"])
				},
			})
		})
	}
}

func TestConstructMethodsUnknownNode(t *testing.T) {
	t.Parallel()
	testConstructMethodsUnknown(t, "nodejs", "@pulumi/pulumi")
}

func TestConstructMethodsResourcesNode(t *testing.T) {
	t.Parallel()
	testConstructMethodsResources(t, "nodejs", "@pulumi/pulumi")
}

func TestConstructMethodsErrorsNode(t *testing.T) {
	t.Parallel()
	testConstructMethodsErrors(t, "nodejs", "@pulumi/pulumi")
}

func TestConstructMethodsProviderNode(t *testing.T) {
	t.Parallel()
	testConstructMethodsProvider(t, "nodejs", "@pulumi/pulumi")
}

func TestConstructProviderNode(t *testing.T) {
	t.Parallel()

	const testDir = "construct_component_provider"
	integration.RunComponentSetup(t, testDir)

	tests := []struct {
		componentDir string
	}{
		{
			componentDir: "testcomponent",
		},
		{
			componentDir: "testcomponent-python",
		},
		{
			componentDir: "testcomponent-go",
		},
	}

	//nolint:paralleltest // ProgramTest calls t.Parallel()
	for _, test := range tests {
		t.Run(test.componentDir, func(t *testing.T) {
			localProvider := integration.LocalDependency{
				Package: "testcomponent", Path: filepath.Join(testDir, test.componentDir),
			}
			integration.ProgramTest(t, &integration.ProgramTestOptions{
				Dir:            filepath.Join(testDir, "nodejs"),
				Dependencies:   []string{"@pulumi/pulumi"},
				LocalProviders: []integration.LocalDependency{localProvider},
				Quick:          true,
				ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
					assert.Equal(t, "hello world", stackInfo.Outputs["message"])
				},
			})
		})
	}
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestGetResourceNode(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:                      filepath.Join("get_resource", "nodejs"),
		Dependencies:             []string{"@pulumi/pulumi"},
		AllowEmptyPreviewChanges: true,
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			require.NotNil(t, stack.Outputs)
			assert.Equal(t, "foo", stack.Outputs["foo"])

			out, ok := stack.Outputs["secret"].(map[string]any)
			assert.True(t, ok)

			_, ok = out["ciphertext"]
			assert.True(t, ok)
		},
	})
}

func TestComponentProviderSchemaNode(t *testing.T) {
	t.Parallel()
	path := filepath.Join("component_provider_schema", "testcomponent", "pulumi-resource-testcomponent")
	if runtime.GOOS == WindowsOS {
		path += ".cmd"
	}
	testComponentProviderSchema(t, path)
}

// Test throwing an error within an apply in a remote component written in nodejs.
// The provider should return the error and shutdown gracefully rather than hanging.
func TestConstructNodeErrorApply(t *testing.T) {
	t.Parallel()

	dir := "construct_component_error_apply"
	componentDir := "testcomponent"

	integration.RunComponentSetup(t, dir)

	stderr := &bytes.Buffer{}
	expectedError := "intentional error from within an apply"

	opts := &integration.ProgramTestOptions{
		Dir:          filepath.Join(dir, "nodejs"),
		Dependencies: []string{"@pulumi/pulumi"},
		LocalProviders: []integration.LocalDependency{
			{Package: "testcomponent", Path: filepath.Join(dir, componentDir)},
		},
		Quick:         true,
		Stderr:        stderr,
		ExpectFailure: true,
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			output := stderr.String()
			assert.Contains(t, output, expectedError)
		},
	}

	t.Run(componentDir, func(t *testing.T) {
		integration.ProgramTest(t, opts)
	})
}

// Test to ensure that internal stacks are hidden
func TestNodejsStackTruncate(t *testing.T) {
	t.Parallel()

	cases := []string{
		"syntax-error",
		"ts-error",
	}

	//nolint:paralleltest // ProgramTest calls t.Parallel()
	for _, name := range cases {
		// Test the program.
		t.Run(name, func(t *testing.T) {
			integration.ProgramTest(t, &integration.ProgramTestOptions{
				Dir:          filepath.Join("nodejs", "omit-stacktrace", name),
				Dependencies: []string{"@pulumi/pulumi"},
				Quick:        true,
				// This test should fail because it raises an exception
				ExpectFailure: true,
				// We need to validate that the failure has a truncated stack trace
				ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
					// Ensure that we have a non-empty list of events.
					assert.NotEmpty(t, stackInfo.Events)

					const stacktraceLinePrefix = "    at "

					// get last DiagnosticEvent containing python stack trace
					stackTraceMessage := ""
					for _, e := range stackInfo.Events {
						if e.DiagnosticEvent == nil {
							continue
						}
						msg := e.DiagnosticEvent.Message
						if !strings.Contains(msg, stacktraceLinePrefix) {
							continue
						}
						stackTraceMessage = msg
					}
					assert.Equal(t, "", stackTraceMessage)
				},
			})
		})
	}
}

// Test targeting `es2016` in `tsconfig.json` works.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestCompilerOptionsNode(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "compiler_options"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestESMJS(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "esm-js"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestESMJSMain(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "esm-js-main"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestESMTS(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "esm-ts"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
	})
}

func TestESMTSX(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("nodejs", "esm-tsx")
	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()
	e.ImportDirectory(dir)
	stackName := ptesting.RandomStackName()
	e.InstallDependencies()
	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
	e.RunCommand("pulumi", "stack", "init", stackName)
	e.RunCommand("pulumi", "stack", "select", stackName)
	e.RunCommand("pulumi", "up", "--yes")
	// Validate the stack outputs
	stdout, _ := e.RunCommand("pulumi", "stack", "export")
	var stackExport map[string]any
	err := json.Unmarshal([]byte(stdout), &stackExport)
	require.NoError(t, err)
	resources, ok := stackExport["deployment"].(map[string]any)["resources"].([]any)
	require.True(t, ok)
	require.Greater(t, len(resources), 0)
	stack := resources[0].(map[string]any)
	outputs, ok := stack["outputs"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, 42.0, outputs["otherx"])
	require.Contains(t,
		outputs["res"],
		"Use ECMAScript modules for a TS program using TSX to handle loading of TS files.",
	)
	e.RunCommand("pulumi", "destroy", "--skip-preview")
}

func TestESMTSAuto(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("nodejs", "esm-ts-auto")
	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()
	e.ImportDirectory(dir)
	stackName := ptesting.RandomStackName()
	e.InstallDependencies()
	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
	e.RunCommand("pulumi", "stack", "init", stackName)
	e.RunCommand("pulumi", "stack", "select", stackName)
	e.RunCommand("pulumi", "up", "--yes")
	// Validate the stack outputs
	stdout, _ := e.RunCommand("pulumi", "stack", "export")
	var stackExport map[string]any
	err := json.Unmarshal([]byte(stdout), &stackExport)
	require.NoError(t, err)
	resources, ok := stackExport["deployment"].(map[string]any)["resources"].([]any)
	require.True(t, ok)
	require.Greater(t, len(resources), 0)
	stack := resources[0].(map[string]any)
	outputs, ok := stack["outputs"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, 42.0, outputs["otherx"])
	require.Contains(t,
		outputs["res"],
		"Use ECMAScript modules for a TS program, without explicitly setting ts-node/esm as a --loader option",
	)
	e.RunCommand("pulumi", "destroy", "--skip-preview")
}

func TestESMTSAutoTypeCheck(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("nodejs", "esm-ts-auto-typecheck")
	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()
	e.ImportDirectory(dir)
	stackName := ptesting.RandomStackName()
	e.InstallDependencies()
	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
	e.RunCommand("pulumi", "stack", "init", stackName)
	e.RunCommand("pulumi", "stack", "select", stackName)
	stdout, _ := e.RunCommandExpectError("pulumi", "up", "--yes")
	require.Contains(t, stdout, "index.ts(3,14): error TS2322: Type 'number' is not assignable to type 'string'.")
	// Type errors are not always easily stringified. If we simply call
	// toString() on them, either directly or just try to print them, we can get
	// an `Cannot convert object to primitive value` error.
	require.NotContains(t, stdout, "Cannot convert object to primitive value")
	e.RunCommand("pulumi", "destroy", "--skip-preview", "--refresh=true")
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestTSWithPackageExports(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "ts-with-package-exports"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestESMWithPackageExports(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "esm-with-package-exports"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
	})
}

func TestTSTypeStripping(t *testing.T) {
	t.Parallel()
	// Skip this test if Node.js version is too old for automatic type stripping
	nodeVersionOutput, err := exec.Command("node", "--version").Output()
	require.NoError(t, err, "unable to determine Node.js version: %v", nodeVersionOutput)
	nodeVersionStr := strings.TrimSpace(string(nodeVersionOutput))
	nodeVersionStr = strings.TrimPrefix(nodeVersionStr, "v")
	var major, minor int
	_, err = fmt.Sscanf(nodeVersionStr, "%d.%d", &major, &minor)
	require.NoError(t, err, "unable to parse Node.js version %s", nodeVersionStr)
	if major < 23 || (major == 23 && minor < 6) {
		t.Skipf("Skipping: Node.js version %d.%d is less than 23.6", major, minor)
	}
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		NoParallel:   true,
		Dir:          filepath.Join("nodejs", "ts-type-stripping"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestTSWithPackageJsonInParentDir(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:             filepath.Join("nodejs", "ts-with-package-json-in-parent-dir"),
		RelativeWorkDir: filepath.Join("myprogram"),
		Dependencies:    []string{"@pulumi/pulumi"},
		Quick:           true,
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestESMWithPackageJsonInParentDir(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:             filepath.Join("nodejs", "esm-with-package-json-in-parent-dir"),
		RelativeWorkDir: filepath.Join("myprogram"),
		Dependencies:    []string{"@pulumi/pulumi"},
		Quick:           true,
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestESMWithoutPackageJsonInParentDir(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:             filepath.Join("nodejs", "esm-package-json-in-parent-dir-without-main"),
		RelativeWorkDir: filepath.Join("myprogram"),
		Dependencies:    []string{"@pulumi/pulumi"},
		Quick:           true,
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestPackageJsonInParentDirWithoutMain(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:             filepath.Join("nodejs", "package-json-in-parent-dir-without-main"),
		RelativeWorkDir: filepath.Join("myprogram"),
		Dependencies:    []string{"@pulumi/pulumi"},
		Quick:           true,
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestESMTSNestedSrc(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "esm-ts-nested-src"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		Config: map[string]string{
			"test": "hello world",
		},
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			require.Len(t, stack.Outputs, 1)
			test, ok := stack.Outputs["test"]
			assert.True(t, ok)
			assert.Equal(t, "hello world", test)
		},
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestESMTSDefaultExport(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "esm-ts-default-export"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			require.Len(t, stack.Outputs, 1)
			helloWorld, ok := stack.Outputs["helloWorld"]
			assert.True(t, ok)
			assert.Equal(t, helloWorld, 123.0)
		},
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestESMTSSpecifierResolutionNode(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "esm-ts-specifier-resolution-node"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestESMTSCompiled(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "esm-ts-compiled"),
		Dependencies: []string{"@pulumi/pulumi"},
		RunBuild:     true,
		Quick:        true,
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestMainOverridesPackageJSON(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "main-overrides-package-json"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			require.NotNil(t, stack.Outputs)
			assert.Equal(t, "This is the entrypoint from Pulumi.yaml", stack.Outputs["text"])
		},
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestNpmWorkspace(t *testing.T) {
	preparePropject := func(projinfo *engine.Projinfo) error {
		// The default nodejs prepare uses yarn to link dependencies.
		// For this test we don't want to test the current SDK, instead we
		// want to test `pulumi install` and ensure that it works with npm
		// workspaces.
		return nil
	}
	pt := integration.ProgramTestManualLifeCycle(t, &integration.ProgramTestOptions{
		Dir:             filepath.Join("nodejs", "npm-and-yarn-workspaces"),
		Quick:           true,
		RelativeWorkDir: "infra",
		PrepareProject:  preparePropject,
	})

	t.Cleanup(func() {
		pt.TestFinished = true
		pt.TestCleanUp()
	})

	require.NoError(t, pt.TestLifeCyclePrepare(), "prepare")
	require.NoError(t, pt.RunPulumiCommand("install"), "install")
	require.NoError(t, pt.TestLifeCycleInitialize(), "initialize")
	require.NoError(t, pt.TestPreviewUpdateAndEdits(), "update")
	require.NoError(t, pt.TestLifeCycleDestroy(), "destroy")
}

func TestYarnWorkspace(t *testing.T) {
	t.Setenv("PULUMI_PREFER_YARN", "true")
	preparePropject := func(projinfo *engine.Projinfo) error {
		// The default nodejs prepare uses yarn to link dependencies.
		// For this test we don't want to test the current SDK, instead we
		// want to test `pulumi install` and ensure that it works with yarn
		// workspaces.
		return nil
	}
	pt := integration.ProgramTestManualLifeCycle(t, &integration.ProgramTestOptions{
		Dir:             filepath.Join("nodejs", "npm-and-yarn-workspaces"),
		Quick:           true,
		RelativeWorkDir: "infra",
		PrepareProject:  preparePropject,
		NoParallel:      true, // mutates environment variables
	})

	t.Cleanup(func() {
		pt.TestFinished = true
		pt.TestCleanUp()
	})

	require.NoError(t, pt.TestLifeCyclePrepare(), "prepare")
	require.NoError(t, pt.RunPulumiCommand("install"), "install")
	require.NoError(t, pt.TestLifeCycleInitialize(), "initialize")
	require.NoError(t, pt.TestPreviewUpdateAndEdits(), "update")
	require.NoError(t, pt.TestLifeCycleDestroy(), "destroy")
}

func TestYarnWorkspaceNoHoist(t *testing.T) {
	t.Setenv("PULUMI_PREFER_YARN", "true")
	preparePropject := func(projinfo *engine.Projinfo) error {
		// The default nodejs prepare uses yarn to link dependencies.
		// For this test we don't want to test the current SDK, instead we
		// want to test `pulumi install` and ensure that it works with yarn
		// workspaces.
		return nil
	}
	pt := integration.ProgramTestManualLifeCycle(t, &integration.ProgramTestOptions{
		Dir:             filepath.Join("nodejs", "yarn-workspaces-nohoist"),
		Quick:           true,
		RelativeWorkDir: "infra",
		PrepareProject:  preparePropject,
		NoParallel:      true, // mutates environment variables
	})

	t.Cleanup(func() {
		pt.TestFinished = true
		pt.TestCleanUp()
	})

	require.NoError(t, pt.TestLifeCyclePrepare(), "prepare")
	require.NoError(t, pt.RunPulumiCommand("install"), "install")
	require.NoError(t, pt.TestLifeCycleInitialize(), "initialize")
	require.NoError(t, pt.TestPreviewUpdateAndEdits(), "update")
	require.NoError(t, pt.TestLifeCycleDestroy(), "destroy")
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestNestedPackageJSON(t *testing.T) {
	preparePropject := func(projinfo *engine.Projinfo) error {
		// The default nodejs prepare uses yarn to link dependencies.
		// For this test we don't want to test the current SDK, instead we
		// want to test `pulumi install` and ensure that it works with npm
		// workspaces.
		return nil
	}
	dir := filepath.Join("nodejs", "npm-and-yarn-not-a-workspace")
	pt := integration.ProgramTestManualLifeCycle(t, &integration.ProgramTestOptions{
		Dir:             dir,
		Quick:           true,
		RelativeWorkDir: "infra",
		PrepareProject:  preparePropject,
	})

	t.Cleanup(func() {
		pt.TestFinished = true
		pt.TestCleanUp()
	})

	require.NoError(t, pt.TestLifeCyclePrepare(), "prepare")
	require.NoError(t, pt.RunPulumiCommand("install"), "install")
	require.NoError(t, pt.TestLifeCycleInitialize(), "initialize")
	require.NoError(t, pt.TestPreviewUpdateAndEdits(), "update")

	// There is no node_modules directory in the test directory (parent of program dir)
	_, err := os.Stat(filepath.Join(pt.GetTmpDir(), "node_modules"))
	require.True(t, os.IsNotExist(err))

	// node_modules was created inside the program directory
	_, err = os.Stat(filepath.Join(pt.GetTmpDir(), "infra", "node_modules"))
	require.NoError(t, err)

	require.NoError(t, pt.TestLifeCycleDestroy(), "destroy")
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestBunNotAWorkspace(t *testing.T) {
	prepareProject := func(projinfo *engine.Projinfo) error {
		// The default nodejs prepare uses yarn to link dependencies.
		// For this test we don't want to test the current SDK, instead we
		// want to test `pulumi install` and ensure that it works with bun
		// workspaces.
		return nil
	}
	pt := integration.ProgramTestManualLifeCycle(t, &integration.ProgramTestOptions{
		Dir:             filepath.Join("nodejs", "bun-not-a-workspace"),
		Quick:           true,
		RelativeWorkDir: "infra",
		PrepareProject:  prepareProject,
	})

	t.Cleanup(func() {
		pt.TestFinished = true
		pt.TestCleanUp()
	})

	require.NoError(t, pt.TestLifeCyclePrepare(), "prepare")
	require.NoError(t, pt.RunPulumiCommand("install"), "install")

	_, err := os.Stat(filepath.Join(pt.GetTmpDir(), "infra", "bun.lock"))
	require.NoError(t, err)

	require.NoError(t, pt.TestLifeCycleInitialize(), "initialize")
	require.NoError(t, pt.TestPreviewUpdateAndEdits(), "update")
	require.NoError(t, pt.TestLifeCycleDestroy(), "destroy")
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestBunWorkspace(t *testing.T) {
	prepareProject := func(projinfo *engine.Projinfo) error {
		// The default nodejs prepare uses yarn to link dependencies.
		// For this test we don't want to test the current SDK, instead we
		// want to test `pulumi install` and ensure that it works with bun
		// workspaces.
		return nil
	}
	pt := integration.ProgramTestManualLifeCycle(t, &integration.ProgramTestOptions{
		Dir:             filepath.Join("nodejs", "bun-workspaces"),
		Quick:           true,
		RelativeWorkDir: "infra",
		PrepareProject:  prepareProject,
	})

	t.Cleanup(func() {
		pt.TestFinished = true
		pt.TestCleanUp()
	})

	require.NoError(t, pt.TestLifeCyclePrepare(), "prepare")
	require.NoError(t, pt.RunPulumiCommand("install"), "install")

	_, err := os.Stat(filepath.Join(pt.GetTmpDir(), "bun.lock"))
	require.NoError(t, err)

	require.NoError(t, pt.TestLifeCycleInitialize(), "initialize")
	require.NoError(t, pt.TestPreviewUpdateAndEdits(), "update")
	require.NoError(t, pt.TestLifeCycleDestroy(), "destroy")
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestPnpmWorkspace(t *testing.T) {
	preparePropject := func(projinfo *engine.Projinfo) error {
		// The default nodejs prepare uses yarn to link dependencies.
		// For this test we don't want to test the current SDK, instead we
		// want to test `pulumi install` and ensure that it works with pnpm
		// workspaces.
		return nil
	}
	pt := integration.ProgramTestManualLifeCycle(t, &integration.ProgramTestOptions{
		Dir:             filepath.Join("nodejs", "pnpm-workspace"),
		Quick:           true,
		RelativeWorkDir: "infra",
		PrepareProject:  preparePropject,
	})

	t.Cleanup(func() {
		pt.TestFinished = true
		pt.TestCleanUp()
	})

	require.NoError(t, pt.TestLifeCyclePrepare(), "prepare")
	require.NoError(t, pt.RunPulumiCommand("install"), "install")

	_, err := os.Stat(filepath.Join(pt.GetTmpDir(), "node_modules", ".pnpm"))
	require.NoError(t, err)

	require.NoError(t, pt.TestLifeCycleInitialize(), "initialize")
	require.NoError(t, pt.TestPreviewUpdateAndEdits(), "update")
	require.NoError(t, pt.TestLifeCycleDestroy(), "destroy")
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestInstallWithMain(t *testing.T) {
	preparePropject := func(projinfo *engine.Projinfo) error {
		// The default nodejs prepare uses yarn to link dependencies.
		// For this test we don't want to test the current SDK, instead we
		// want to test `pulumi install` and ensure that it works for projects
		// with a `main` property.
		return nil
	}
	pt := integration.ProgramTestManualLifeCycle(t, &integration.ProgramTestOptions{
		Dir:            filepath.Join("nodejs", "pulumi-main"),
		Quick:          true,
		PrepareProject: preparePropject,
	})

	t.Cleanup(func() {
		pt.TestFinished = true
		pt.TestCleanUp()
	})

	require.NoError(t, pt.TestLifeCyclePrepare(), "prepare")
	require.NoError(t, pt.RunPulumiCommand("install"), "install")

	_, err := os.Stat(filepath.Join(pt.GetTmpDir(), "node_modules"))
	require.NoError(t, err)

	require.NoError(t, pt.TestLifeCycleInitialize(), "initialize")
	require.NoError(t, pt.TestPreviewUpdateAndEdits(), "update")
	require.NoError(t, pt.TestLifeCycleDestroy(), "destroy")
}

func TestTranspileOnly(t *testing.T) {
	t.Parallel()

	for _, test := range []string{"tsconfig-no-check", "swc"} {
		t.Run(test, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join("nodejs", test)
			e := ptesting.NewEnvironment(t)
			defer e.DeleteIfNotFailed()
			e.ImportDirectory(dir)

			stackName := ptesting.RandomStackName()

			e.InstallDependencies()
			e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
			e.RunCommand("pulumi", "stack", "init", stackName)
			e.RunCommand("pulumi", "stack", "select", stackName)
			e.RunCommand("pulumi", "up", "--yes")
			_, _ = e.RunCommand("pulumi", "destroy", "--skip-preview", "--refresh=true")
		})
	}
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestCodePaths(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "codepaths"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestCodePathsTSC(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "codepaths-tsc"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		RunBuild:     true,
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestCodePathsNested(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:             filepath.Join("nodejs", "codepaths-nested"),
		Dependencies:    []string{"@pulumi/pulumi"},
		RelativeWorkDir: "nested",
		Quick:           true,
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestCodePathsWorkspace(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:             filepath.Join("nodejs", "codepaths-workspaces"),
		Dependencies:    []string{"@pulumi/pulumi"},
		RelativeWorkDir: "infra",
		Quick:           true,
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestCodePathsWorkspaceTSC(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:             filepath.Join("nodejs", "codepaths-workspaces-tsc"),
		Dependencies:    []string{"@pulumi/pulumi"},
		Quick:           true,
		RunBuild:        true,
		RelativeWorkDir: "infra",
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestCodePathsNoDependencies(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "codepaths-no-dependencies"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
	})
}

// Test that the resource stopwatch doesn't contain a negative time.
func TestNoNegativeTimingsOnRefresh(t *testing.T) {
	t.Parallel()

	dir := filepath.Join("empty", "nodejs")
	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()
	e.ImportDirectory(dir)

	e.InstallDependencies()
	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
	e.RunCommand("pulumi", "stack", "init", "negative-timings")
	e.RunCommand("pulumi", "stack", "select", "negative-timings")
	e.RunCommand("pulumi", "up", "--yes")
	stdout, _ := e.RunCommand("pulumi", "destroy", "--skip-preview", "--refresh=true")
	// Assert there are no negative times in the output.
	assert.NotContainsf(t, stdout, " (-",
		"`pulumi destroy --skip-preview --refresh=true` contains a negative time")
}

// Test that the about command works as expected. Because about parses the
// results of each runtime independently, we have an integration test in each
// language.
func TestAboutNodeJS(t *testing.T) {
	t.Parallel()

	dir := filepath.Join("about", "nodejs")
	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()
	e.ImportDirectory(dir)

	e.InstallDependencies()
	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
	e.RunCommand("pulumi", "stack", "init", "about-nodejs")
	e.RunCommand("pulumi", "stack", "select", "about-nodejs")
	stdout, stderr := e.RunCommand("pulumi", "about")
	e.RunCommand("pulumi", "stack", "rm", "--yes")
	// Assert we parsed the dependencies
	assert.Containsf(t, stdout, "@types/node",
		"Did not contain expected output. stderr: \n%q", stderr)
	// Assert we parsed the language plugin, we don't assert against the minor version number
	assert.Regexp(t, regexp.MustCompile(`language\W+nodejs\W+3\.`), stdout)
	assert.Contains(t, stdout, "packagemanager='npm'")
	assert.Regexp(t, regexp.MustCompile(`packagemanagerVersion='\d+\.\d+.\d+'`), stdout)
}

func TestAboutBun(t *testing.T) {
	t.Parallel()

	dir := filepath.Join("about", "bun")
	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()
	e.ImportDirectory(dir)

	e.RunCommandWithRetry("bun", "link", "@pulumi/pulumi")
	e.RunCommandWithRetry("bun", "install")
	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
	e.RunCommand("pulumi", "stack", "init", "about-bun")
	e.RunCommand("pulumi", "stack", "select", "about-bun")
	stdout, stderr := e.RunCommand("pulumi", "about")
	e.RunCommand("pulumi", "stack", "rm", "--yes")
	// Assert we parsed the language plugin and bun version
	assert.Regexp(t, regexp.MustCompile(`language\W+bun\W+\d+\.\d+`), stdout,
		"Did not contain expected output. stderr: \n%q", stderr)
	assert.Contains(t, stdout, "packagemanager='bun'")
	assert.Regexp(t, regexp.MustCompile(`packagemanagerVersion='\d+\.\d+\.\d+'`), stdout)
}

func TestConstructOutputValuesNode(t *testing.T) {
	t.Parallel()
	testConstructOutputValues(t, "nodejs", "@pulumi/pulumi")
}

func TestTSConfigOption(t *testing.T) {
	t.Parallel()

	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()
	e.ImportDirectory("tsconfig")

	e.InstallDependencies()
	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
	e.RunCommand("pulumi", "stack", "select", "tsconfg", "--create")
	e.RunCommand("pulumi", "preview")
}

// This tests that despite an exception, that the snapshot is still written.
func TestUnsafeSnapshotManagerRetainsResourcesOnError(t *testing.T) {
	t.Parallel()

	//nolint:paralleltest // ProgramTest calls t.Parallel()
	t.Run("Check with experimental flag", func(t *testing.T) {
		integration.ProgramTest(t, &integration.ProgramTestOptions{
			Dir:          filepath.Join("unsafe_snapshot_tests", "bad_resource"),
			Dependencies: []string{"@pulumi/pulumi"},
			Env: []string{
				"PULUMI_EXPERIMENTAL=1",
				"PULUMI_SKIP_CHECKPOINTS=1",
			},
			Quick: true,
			// The program throws an exception and 1 resource fails to be created.
			ExpectFailure: true,
			ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
				// Ensure the checkpoint contains the 1003 other resources that were created
				// - stack
				// - provider
				// - `base` resource
				// - 1000 resources(via a for loop)
				// - NOT a resource that failed to be created dependent on the `base` resource output
				require.NotNil(t, stackInfo.Deployment)
				require.Len(t, stackInfo.Deployment.Resources, 3+1000)
			},
		})
	})

	//nolint:paralleltest // ProgramTest calls t.Parallel()
	t.Run("Check without experimental flag", func(t *testing.T) {
		integration.ProgramTest(t, &integration.ProgramTestOptions{
			Dir:          filepath.Join("unsafe_snapshot_tests", "bad_resource"),
			Dependencies: []string{"@pulumi/pulumi"},
			Env: []string{
				"PULUMI_EXPERIMENTAL=0",
				"PULUMI_SKIP_CHECKPOINTS=1",
			},
			Quick: true,
			// The program throws an exception and 1 resource fails to be created.
			ExpectFailure: true,
			ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
				// Ensure the checkpoint contains the 1003 other resources that were created
				// - stack
				// - provider
				// - `base` resource
				// - 1000 resources(via a for loop)
				// - NOT a resource that failed to be created dependent on the `base` resource output
				require.NotNil(t, stackInfo.Deployment)
				require.Len(t, stackInfo.Deployment.Resources, 3+1000)
			},
		})
	})
}

// TestResourceRefsGetResourceNode tests that invoking the built-in 'pulumi:pulumi:getResource' function
// returns resource references for any resource reference in a resource's state.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestResourceRefsGetResourceNode(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("resource_refs_get_resource", "nodejs"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
	})
}

// TestDeletedWithNode tests the DeletedWith resource option.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestDeletedWithNode(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("deleted_with", "nodejs"),
		Dependencies: []string{"@pulumi/pulumi"},
		LocalProviders: []integration.LocalDependency{
			{Package: "testprovider", Path: testutil.TestProviderDir(t)},
		},
		Quick: true,
	})
}

// Tests custom resource type name of dynamic provider.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestCustomResourceTypeNameDynamicNode(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("dynamic", "nodejs-resource-type-name"),
		Dependencies: []string{"@pulumi/pulumi"},
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			urnOut := stack.Outputs["urn"].(string)
			urn := resource.URN(urnOut)
			typ := urn.Type().String()
			assert.Equal(t, "pulumi-nodejs:dynamic/custom-provider:CustomResource", typ)
		},
	})
}

// Tests errors in dynamic provider methods
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestErrorCreateDynamicNode(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:           filepath.Join("dynamic", "nodejs-error-create"),
		Dependencies:  []string{"@pulumi/pulumi"},
		ExpectFailure: true,
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			foundError := false
			for _, event := range stack.Events {
				if event.ResOpFailedEvent != nil {
					foundError = true
					assert.Equal(t, apitype.OpType("create"), event.ResOpFailedEvent.Metadata.Op)
				}
			}
			assert.True(t, foundError, "Did not see create error")
		},
	})
}

// Tests configuration for dynamic providers
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestNodejsDynamicProviderConfig(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("dynamic", "nodejs-config"),
		Dependencies: []string{"@pulumi/pulumi"},
		Secrets: map[string]string{
			"password":      "s3cret",
			"colors:banana": "yellow",
		},
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			// Ensure the resulting output had the expected value
			code, ok := stackInfo.Outputs["authenticated"].(string)
			assert.True(t, ok)
			assert.Equal(t, "200", code)

			color, ok := stackInfo.Outputs["color"].(string)
			assert.True(t, ok)
			assert.Equal(t, "yellow", color)
		},
	})
}

// Tests that dynamic providers can return inputs from read() for accurate diffs after refresh.
// Regression test for https://github.com/pulumi/pulumi/issues/13839
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestNodejsDynamicProviderReadInputs(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("dynamic", "nodejs-read-inputs"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
			// Verify the resource was created
			require.NotNil(t, stackInfo.Outputs["resourceId"])

			// Find the dynamic resource and verify it has inputs
			for _, res := range stackInfo.Deployment.Resources {
				if res.Type == "pulumi-nodejs:dynamic:Resource" {
					// After refresh, the inputs should include "value" from read()
					require.NotNil(t, res.Inputs, "resource should have inputs")
					// The __provider key should always be present
					assert.Contains(t, res.Inputs, "__provider")
				}
			}
		},
	})
}

// Regression test for https://github.com/pulumi/pulumi/issues/12301
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestRegression12301Node(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "regression-12301"),
		Dependencies: []string{"@pulumi/pulumi"},
		PostPrepareProject: func(project *engine.Projinfo) error {
			// Move the bad JSON file up one directory
			jsonPath := filepath.Join(project.Root, "regression-12301.json")
			dirName := filepath.Base(project.Root)
			newPath := filepath.Join(project.Root, "..", dirName+".json")
			return os.Rename(jsonPath, newPath) //nolint:forbidigo // os.Rename is OK for tests
		},
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			require.Len(t, stack.Outputs, 1)
			assert.Contains(t, stack.Outputs, "bar")
			assert.Equal(t, 3.0, stack.Outputs["bar"].(float64))
		},
	})
}

// Tests provider config is passed through to provider processes.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestPulumiConfig(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("dynamic", "nodejs-pulumi-config"),
		Dependencies: []string{"@pulumi/pulumi"},
		Config: map[string]string{
			"pulumi-nodejs:id": "testing123",
		},
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			require.Len(t, stack.Outputs, 1)
			assert.Contains(t, stack.Outputs, "rid")
			assert.Equal(t, "testing123", stack.Outputs["rid"].(string))
		},
	})
}

func TestConstructProviderPropagationNode(t *testing.T) {
	t.Parallel()

	testConstructProviderPropagation(t, "nodejs", []string{"@pulumi/pulumi"})
}

func TestConstructProviderExplicitNode(t *testing.T) {
	t.Parallel()

	testConstructProviderExplicit(t, "nodejs", []string{"@pulumi/pulumi"})
}

// Regression test for https://github.com/pulumi/pulumi/issues/7376
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestUndefinedStackOutputNode(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "undefined-stack-output"),
		Dependencies: []string{"@pulumi/pulumi"},
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			assert.Equal(t, nil, stack.Outputs["nil"])
			assert.Equal(t, []any{0.0, nil, nil}, stack.Outputs["list"])
			assert.Equal(t, map[string]any{
				"nil2":    nil,
				"number2": 0.0,
			}, stack.Outputs["map"])

			var found bool
			for _, event := range stack.Events {
				if event.DiagnosticEvent != nil {
					if event.DiagnosticEvent.Severity == "warning" &&
						strings.Contains(event.DiagnosticEvent.Message, "will not show as a stack output") {
						assert.Equal(t,
							"Undefined value (undef) will not show as a stack output.\n",
							event.DiagnosticEvent.Message)
						found = true
					}
				}
			}
			assert.True(t, found, "Did not see undef warning")
		},
	})
}

// Tests basic environments from the perspective of a Pulumi program.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestEnvironmentsBasicNodeJS(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:            filepath.Join("environments_basic"),
		Dependencies:   []string{"@pulumi/pulumi"},
		Quick:          true,
		RequireService: true,
		CreateEnvironments: []integration.Environment{{
			Name: "basic",
			Definition: map[string]any{
				"values": map[string]any{
					"pulumiConfig": map[string]any{
						"aConfigValue": "this value is a value",
						"bEncryptedSecret": map[string]any{
							"fn::secret": "this super secret is encrypted",
						},
						"outer": map[string]any{
							"inner": "value",
						},
						"names": []any{"a", "b", "c", map[string]any{"fn::secret": "super secret name"}},
						"servers": []any{
							map[string]any{
								"port": 80,
								"host": "example",
							},
						},
						"a": map[string]any{
							"b": []any{
								map[string]any{"c": true},
								map[string]any{"c": false},
							},
						},
						"tokens": []any{
							map[string]any{
								"fn::secret": "shh",
							},
						},
						"foo": map[string]any{
							"bar": map[string]any{
								"fn::secret": "don't tell",
							},
						},
					},
				},
			},
		}},
		Environments: []string{"basic"},
	})
}

// Tests merged environments from the perspective of a Pulumi program.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestEnvironmentsMergeNodeJS(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:            filepath.Join("environments_merge"),
		Dependencies:   []string{"@pulumi/pulumi"},
		Quick:          true,
		RequireService: true,
		CreateEnvironments: []integration.Environment{
			{
				Name: "merge-0",
				Definition: map[string]any{
					"values": map[string]any{
						"pulumiConfig": map[string]any{
							"outer": map[string]any{
								"inner": "not-a-value",
							},
							"names": []any{"a", "b", "c", map[string]any{"fn::secret": "super secret name"}},
							"servers": []any{
								map[string]any{
									"port": 80,
									"host": "example",
								},
							},
						},
					},
				},
			},
			{
				Name: "merge-1",
				Definition: map[string]any{
					"values": map[string]any{
						"pulumiConfig": map[string]any{
							"a": map[string]any{
								"b": []any{
									map[string]any{"c": true},
									map[string]any{"c": false},
								},
							},
							"tokens": []any{
								map[string]any{
									"fn::secret": "shh",
								},
							},
							"foo": map[string]any{
								"bar": "not so secret",
							},
						},
					},
				},
			},
		},
		Environments: []string{"merge-0", "merge-1"},
		Config: map[string]string{
			"aConfigValue": "this value is a value",
		},
		Secrets: map[string]string{
			"bEncryptedSecret": "this super secret is encrypted",
		},
		OrderedConfig: []integration.ConfigValue{
			{Key: "outer.inner", Value: "value", Path: true},
			{Key: "foo.bar", Value: "don't tell", Path: true, Secret: true},
		},
	})
}

// Tests errors that would occur when generating code that shadows reserved
// identifiers (e.g. "const exports = ...").
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestNodeJSReservedIdentifierShadowing(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:           filepath.Join("dynamic", "nodejs-reserved-identifier-shadowing"),
		Dependencies:  []string{"@pulumi/pulumi"},
		ExpectFailure: false,
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			noError := true
			for _, event := range stack.Events {
				if event.ResOpFailedEvent != nil {
					noError = false
					assert.Equal(t, apitype.OpType("create"), event.ResOpFailedEvent.Metadata.Op)
				}
			}

			assert.True(t, noError, "An error occurred when testing shadowing of reserved identifiers")
		},
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestNodeOOM(t *testing.T) {
	stderr := &bytes.Buffer{}

	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:           filepath.Join("nodejs", "oom"),
		Dependencies:  []string{"@pulumi/pulumi"},
		ExpectFailure: true,
		Stderr:        stderr,
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			t.Logf("stdout: %s", stderr.String())
			assert.Contains(t, stderr.String(), "Detected a possible out of memory error")
		},
	})
}

func newNodeJSTestProviderEnvironment(t *testing.T) *ptesting.Environment {
	t.Helper()
	coreSDK, err := filepath.Abs(filepath.Join("..", "..", "sdk", "nodejs", "bin"))
	require.NoError(t, err)

	e := ptesting.NewEnvironment(t)
	t.Cleanup(e.DeleteIfNotFailed)
	e.SetBackend(e.LocalURL())
	e.SetEnvVars(
		"PULUMI_IGNORE_AMBIENT_PLUGINS=true",
		"PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=false",
		"PULUMI_LANGUAGE_NODEJS_RUN_PATH="+filepath.ToSlash(filepath.Join(coreSDK, "cmd", "run")),
	)
	e.WriteTestFile("Pulumi.yaml", "name: plugin-checksums\nruntime: nodejs\n")
	e.WriteTestFile("package.json", `{"private":true}`)
	e.WriteTestFile("index.js", fmt.Sprintf(`
const pulumi = require(%q);
new pulumi.CustomResource("testprovider:index:Random", "example", { length: 5 });
`, filepath.ToSlash(coreSDK)))
	return e
}

func TestNodeJSProviderPluginChecksums(t *testing.T) {
	t.Parallel()

	binaryPath := testutil.TestProvider(t)
	binary, err := os.ReadFile(binaryPath)
	require.NoError(t, err)
	var archive bytes.Buffer
	compressed := gzip.NewWriter(&archive)
	tarball := tar.NewWriter(compressed)
	require.NoError(t, tarball.WriteHeader(&tar.Header{
		Name: filepath.Base(binaryPath),
		Mode: 0o755,
		Size: int64(len(binary)),
	}))
	_, err = tarball.Write(binary)
	require.NoError(t, err)
	require.NoError(t, tarball.Close())
	require.NoError(t, compressed.Close())

	const version = "0.0.1"
	platform := runtime.GOOS + "-" + runtime.GOARCH
	asset := "/pulumi-resource-testprovider-v" + version + "-" + platform + ".tar.gz"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != asset {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, asset, time.Time{}, bytes.NewReader(archive.Bytes()))
	}))
	t.Cleanup(server.Close)

	goodDigest := sha256.Sum256(archive.Bytes())
	badDigest := sha256.Sum256([]byte("different archive"))
	for _, tt := range []struct {
		name     string
		digest   [sha256.Size]byte
		wantFail bool
	}{
		{name: "matching archive", digest: goodDigest},
		{name: "mismatched archive", digest: badDigest, wantFail: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newNodeJSTestProviderEnvironment(t)
			schemaJSON, err := json.Marshal(schema.PackageSpec{
				Name: "testprovider", Version: version, PluginDownloadURL: server.URL,
			})
			require.NoError(t, err)
			e.WriteTestFile("schema.json", string(schemaJSON))
			e.WriteTestFile("checksums.json", fmt.Sprintf(
				`{%q:"sha256:%x"}`, platform, tt.digest))
			_, _ = e.RunCommand("pulumi", "package", "gen-sdk", "schema.json", "--language", "nodejs",
				"--plugin-checksums", "checksums.json")
			metadata, err := os.ReadFile(filepath.Join(e.CWD, "sdk", "nodejs", "package.json"))
			require.NoError(t, err)
			const sdkManifest = "node_modules/@pulumi/testprovider/package.json"
			// Simulate an installed SDK so the language host discovers its plugin metadata.
			e.WriteTestFile(sdkManifest, string(metadata))

			executable := filepath.Join(e.HomePath, "plugins", "resource-testprovider-v"+version, filepath.Base(binaryPath))
			lockPath := filepath.Join(e.CWD, "pulumi.lock")
			if tt.wantFail {
				_, stderr := e.RunCommandExpectError("pulumi", "install", "--no-dependencies", "--write-lockfile")
				assert.Contains(t, stderr, "invalid checksum, expected")
				require.NoFileExists(t, lockPath)

				_, _ = e.RunCommand("pulumi", "stack", "init", "dev")
				stdout, stderr := e.RunCommandExpectError("pulumi", "preview", "--skip-plugin-pre-install")
				assert.Contains(t, stdout+stderr, "invalid checksum, expected")
				require.NoFileExists(t, executable)
				return
			}
			_, _ = e.RunCommand("pulumi", "install", "--no-dependencies", "--write-lockfile")
			require.FileExists(t, executable)
			lock, err := os.ReadFile(lockPath)
			require.NoError(t, err)
			assert.Contains(t, string(lock), `name = "testprovider"`)
			assert.Contains(t, string(lock), fmt.Sprintf("version = %q", version))
			assert.Contains(t, string(lock), fmt.Sprintf("sha256:%x", tt.digest))

			// Keep the provider identity and source so only the lockfile supplies a digest.
			e.WriteTestFile(sdkManifest, fmt.Sprintf(
				`{"name":"@pulumi/testprovider","version":%q,"pulumi":{"resource":true,"server":%q}}`,
				version, server.URL))

			badLock := strings.Replace(string(lock), fmt.Sprintf("sha256:%x", tt.digest),
				fmt.Sprintf("sha256:%x", badDigest), 1)
			e.WriteTestFile("pulumi.lock", badLock)
			// A matching release is already installed. No download is needed.
			_, _ = e.RunCommand("pulumi", "install", "--no-dependencies")

			originalHome := e.HomePath
			e.HomePath = t.TempDir()
			t.Cleanup(func() { e.HomePath = originalHome })
			_, _ = e.RunCommand("pulumi", "stack", "init", "dev")

			_, stderr := e.RunCommandExpectError("pulumi", "install", "--no-dependencies")
			require.Contains(t, stderr, "invalid checksum")
			stdout, stderr := e.RunCommandExpectError("pulumi", "preview", "--skip-plugin-pre-install")
			require.Contains(t, stdout+stderr, "invalid checksum")
			after, err := os.ReadFile(lockPath)
			require.NoError(t, err)
			assert.Equal(t, badLock, string(after))

			e.WriteTestFile("pulumi.lock", string(lock))
			_, _ = e.RunCommand("pulumi", "preview", "--skip-plugin-pre-install")
			require.FileExists(t,
				filepath.Join(e.HomePath, "plugins", "resource-testprovider-v"+version, filepath.Base(binaryPath)))
		})
	}
}

func TestNodeJSProviderLockfileDebugAttachment(t *testing.T) {
	t.Parallel()

	e := newNodeJSTestProviderEnvironment(t)
	e.WriteTestFile("node_modules/@pulumi/testprovider/package.json",
		`{"name":"@pulumi/testprovider","version":"0.0.1","pulumi":{"resource":true}}`)
	_, _ = e.RunCommand("pulumi", "stack", "init", "dev")

	// A developer can attach to a running provider even if the lock has no entry for it.
	provider := exec.CommandContext(t.Context(), testutil.TestProvider(t))
	portOutput, err := provider.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, provider.Start())
	t.Cleanup(func() {
		_ = provider.Process.Kill()
		_ = provider.Wait()
	})
	var port int
	_, err = fmt.Fscan(bufio.NewReader(portOutput), &port)
	require.NoError(t, err)
	e.SetEnvVars(fmt.Sprintf("PULUMI_DEBUG_PROVIDERS=testprovider:%d", port))
	const emptyLock = "version = 0\n"
	e.WriteTestFile("pulumi.lock", emptyLock)
	const override = `PULUMI_DEBUG_PROVIDERS overrides pulumi.lock for provider "testprovider"`
	stdout, stderr := e.RunCommand("pulumi", "preview")
	assert.Contains(t, stdout+stderr, override)
	stdout, stderr = e.RunCommand("pulumi", "preview", "--skip-plugin-pre-install")
	assert.Contains(t, stdout+stderr, override)

	// The same run still requires a lock entry for every other provider.
	program, err := os.ReadFile(filepath.Join(e.CWD, "index.js"))
	require.NoError(t, err)
	e.WriteTestFile("index.js", string(program)+`
new pulumi.CustomResource("other:index:Thing", "other", {}, { version: "1.0.0" });
`)
	stdout, stderr = e.RunCommandExpectError("pulumi", "preview", "--skip-plugin-pre-install")
	assert.Contains(t, stdout+stderr, "provider other@1.0.0 is missing from pulumi.lock")
	after, err := os.ReadFile(filepath.Join(e.CWD, "pulumi.lock"))
	require.NoError(t, err)
	assert.Equal(t, emptyLock, string(after))
}

// Test a parameterized provider with nodejs.
func TestParameterizedNode(t *testing.T) {
	e := ptesting.NewEnvironment(t)

	// Enable MultiArgumentInputs in the testprovider/echo schema
	t.Setenv("PULUMI_TEST_MULTI_ARGUMENT_INPUTS", "true")

	// We can't use ImportDirectory here because we need to run this in the right directory such that the relative paths
	// work.
	var err error
	e.CWD, err = filepath.Abs("nodejs/parameterized")
	require.NoError(t, err)

	err = os.RemoveAll(filepath.Join("nodejs", "parameterized", "sdk"))
	require.NoError(t, err)

	_, _ = e.RunCommand("pulumi", "package", "gen-sdk", "../../../testprovider", "pkg", "--language", "nodejs", "--local")

	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Verbose:       true,
		DebugLogLevel: 10,
		Dir:           filepath.Join("nodejs", "parameterized"),
		Dependencies:  []string{"@pulumi/pulumi"},
		LocalProviders: []integration.LocalDependency{
			{Package: "testprovider", Path: testutil.TestProviderDir(t)},
		},
		NoParallel: true,
		PrePrepareProject: func(project *engine.Projinfo) error {
			// Patch up the local SDK's package.json so its pulumi dependency points to the local core SDK
			coreSDK, err := filepath.Abs(filepath.Join("..", "..", "sdk", "nodejs", "bin"))
			if err != nil {
				return err
			}
			packageJSON := filepath.Join(project.Root, "sdk", "nodejs", "package.json")

			data, err := os.ReadFile(packageJSON)
			if err != nil {
				return err
			}
			var pkgJSON map[string]any
			err = json.Unmarshal(data, &pkgJSON)
			if err != nil {
				return err
			}
			deps := pkgJSON["dependencies"].(map[string]any)
			deps["@pulumi/pulumi"] = "file:" + coreSDK
			data, err = json.MarshalIndent(pkgJSON, "", "  ")
			if err != nil {
				return err
			}
			err = os.WriteFile(packageJSON, data, 0o600)
			if err != nil {
				return err
			}

			return nil
		},
		PostPrepareProject: func(project *engine.Projinfo) error {
			// Run the mocha tests
			cmd := exec.Command("npx", "mocha", "--require", "ts-node/register", "*.spec.ts")
			cmd.Dir = project.Root
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, "failed to run mocha tests: %s", string(out))

			return nil
		},
	})
}

// Regression test for https://github.com/pulumi/pulumi/issues/21950: when an inline program runs more than once in the
// same Node.js process, each run must register the parameterized package against its own engine.
func TestStaleParameterizedPackageRefNode(t *testing.T) {
	t.Parallel()

	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()
	e.ImportDirectory(filepath.Join("nodejs", "stale-parameterized-packageref"))

	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
	e.RunCommand("pulumi", "plugin", "install", "resource", "terraform-provider", "1.1.1")
	e.RunCommand("pulumi", "package", "add", "terraform-provider", "hashicorp/random", "3.8.1")

	localPulumi, err := filepath.Abs(filepath.Join("..", "..", "sdk", "nodejs", "bin"))
	require.NoError(t, err)
	rewritePulumiDep(t, filepath.Join(e.CWD, "package.json"), localPulumi)
	rewritePulumiDep(t, filepath.Join(e.CWD, "sdks", "random", "package.json"), localPulumi)

	e.RunCommand("npm", "install")

	stdout, _ := e.RunCommand("node", "index.js")
	assert.Contains(t, stdout, "First preview succeeded")
	assert.Contains(t, stdout, "Second preview succeeded")
}

func rewritePulumiDep(t *testing.T, packageJSONPath, localPulumi string) {
	t.Helper()
	data, err := os.ReadFile(packageJSONPath)
	require.NoError(t, err)
	var pkg map[string]any
	require.NoError(t, json.Unmarshal(data, &pkg))
	deps, _ := pkg["dependencies"].(map[string]any)
	if deps == nil {
		deps = map[string]any{}
		pkg["dependencies"] = deps
	}
	deps["@pulumi/pulumi"] = "file:" + localPulumi
	out, err := json.MarshalIndent(pkg, "", "    ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(packageJSONPath, out, 0o600))
}

func TestPackageAddNode(t *testing.T) {
	t.Parallel()

	for _, packageManager := range []string{"npm", "yarn", "pnpm", "bun"} {
		t.Run(packageManager, func(t *testing.T) {
			t.Parallel()
			e := ptesting.NewEnvironment(t)

			var err error
			templatePath, err := filepath.Abs("nodejs/packageadd_" + packageManager)
			require.NoError(t, err)
			err = fsutil.CopyFile(e.CWD, templatePath, nil)
			require.NoError(t, err)

			_, _ = e.RunCommand("pulumi", "plugin", "install", "resource", "random", "4.16.7")
			_, _ = e.RunCommand("pulumi", "package", "add", "random")
			assert.True(t, e.PathExists(filepath.Join("sdks", "random")))

			packagesJSONBytes, err := os.ReadFile(filepath.Join(e.CWD, "package.json"))
			require.NoError(t, err)
			packagesJSON := make(map[string]any)
			err = json.Unmarshal(packagesJSONBytes, &packagesJSON)
			require.NoError(t, err)

			dependencies, ok := packagesJSON["dependencies"].(map[string]any)
			require.True(t, ok)
			cf, ok := dependencies["@pulumi/random"]
			require.True(t, ok)
			cf, ok = cf.(string)
			require.True(t, ok)

			require.Equal(t, "file:sdks/random", filepath.ToSlash(cf.(string)))

			// The local SDK has a postinstall script that compiles it from TypeScript. Each package manager requires
			// the package to be allowlisted so the script runs (npm 12 and pnpm/bun skip install scripts by default).
			switch packageManager {
			case "npm":
				allowScripts, ok := packagesJSON["allowScripts"].(map[string]any)
				require.True(t, ok, "expected allowScripts in package.json")
				normalized := make(map[string]any, len(allowScripts))
				for k, v := range allowScripts {
					normalized[filepath.ToSlash(k)] = v
				}
				assert.Equal(t, true, normalized["file:sdks/random"])
			case "bun":
				trusted, ok := packagesJSON["trustedDependencies"].([]any)
				require.True(t, ok, "expected trustedDependencies in package.json")
				assert.Contains(t, trusted, "@pulumi/random")
			case "pnpm":
				b, err := os.ReadFile(filepath.Join(e.CWD, "pnpm-workspace.yaml"))
				require.NoError(t, err, "expected pnpm-workspace.yaml")
				assert.Contains(t, string(b), "@pulumi/random")
			}

			require.FileExists(t, filepath.Join(e.CWD, "sdks", "random", ".gitignore"))
			b, err := os.ReadFile(filepath.Join(e.CWD, "sdks", "random", ".gitignore"))
			require.NoError(t, err)
			require.Equal(t, "node_modules/\nbin/\n", string(b))

			stackName := ptesting.RandomStackName()
			e.RunCommand("pulumi", "login", "--local")
			e.RunCommand("pulumi", "stack", "init", stackName)
			e.RunCommand("pulumi", "stack", "select", stackName)
			e.RunCommand("pulumi", "up", "--skip-preview")
			e.RunCommand("pulumi", "destroy", "--skip-preview")
		})
	}
}

func TestConvertTerraformProviderNode(t *testing.T) {
	t.Parallel()

	e := ptesting.NewEnvironment(t)

	var err error
	templatePath, err := filepath.Abs("convertfromterraform")
	require.NoError(t, err)
	err = fsutil.CopyFile(e.CWD, templatePath, nil)
	require.NoError(t, err)

	_, _ = e.RunCommand("pulumi", "plugin", "install", "converter", "terraform", "v1.2.4")
	_, _ = e.RunCommand("pulumi", "plugin", "install", "resource", "terraform-provider", "0.8.0")
	_, _ = e.RunCommand("pulumi", "convert", "--from", "terraform", "--language", "typescript", "--out", "nodedir")

	packagesJSONBytes, err := os.ReadFile(filepath.Join(e.CWD, "nodedir", "package.json"))
	require.NoError(t, err)
	packagesJSON := make(map[string]any)
	err = json.Unmarshal(packagesJSONBytes, &packagesJSON)
	require.NoError(t, err)

	dependencies, ok := packagesJSON["dependencies"].(map[string]any)
	assert.True(t, ok)
	cf, ok := dependencies["@pulumi/supabase"]
	assert.True(t, ok)
	cf, ok = cf.(string)
	assert.True(t, ok)

	assert.Equal(t, "file:sdks/supabase", filepath.ToSlash(cf.(string)))

	// Assert that we have a node_modules directory as a result of a successful install (since we didn't pass
	// `--generate-only`).
	nodeModulesPath := filepath.Join(e.CWD, "nodedir", "node_modules")
	_, err = os.Stat(nodeModulesPath)
	require.NoError(t, err, "node_modules directory should exist after pulumi convert")
}

func TestConvertTerraformProviderNodeGenerateOnly(t *testing.T) {
	t.Parallel()

	e := ptesting.NewEnvironment(t)

	var err error
	templatePath, err := filepath.Abs("convertfromterraform")
	require.NoError(t, err)
	err = fsutil.CopyFile(e.CWD, templatePath, nil)
	require.NoError(t, err)

	_, _ = e.RunCommand("pulumi", "plugin", "install", "converter", "terraform", "v1.2.4")
	_, _ = e.RunCommand("pulumi", "plugin", "install", "resource", "terraform-provider", "0.8.0")
	_, _ = e.RunCommand(
		"pulumi", "convert",
		"--from", "terraform",
		"--language", "typescript",
		"--out", "nodedir",
		"--generate-only",
	)

	packagesJSONBytes, err := os.ReadFile(filepath.Join(e.CWD, "nodedir", "package.json"))
	require.NoError(t, err)
	packagesJSON := make(map[string]any)
	err = json.Unmarshal(packagesJSONBytes, &packagesJSON)
	require.NoError(t, err)

	dependencies, ok := packagesJSON["dependencies"].(map[string]any)
	assert.True(t, ok)
	cf, ok := dependencies["@pulumi/supabase"]
	assert.True(t, ok)
	cf, ok = cf.(string)
	assert.True(t, ok)

	assert.Equal(t, "file:sdks/supabase", filepath.ToSlash(cf.(string)))

	// Assert that we don't have a node_modules directory, since we passed `--generate-only`.
	nodeModulesPath := filepath.Join(e.CWD, "nodedir", "node_modules")
	_, err = os.Stat(nodeModulesPath)
	// It must be a patherror
	var pathErr *os.PathError
	assert.ErrorAs(t, err, &pathErr, "node_modules directory should not exist after pulumi convert --generate-only")
}

func TestConstructFailuresNode(t *testing.T) {
	t.Parallel()
	testConstructFailures(t, "nodejs", "@pulumi/pulumi")
}

func TestCallFailuresNode(t *testing.T) {
	t.Parallel()
	testCallFailures(t, "nodejs", "@pulumi/pulumi")
}

// TestLogDebugNode tests that the amount of debug logs is reasonable.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestLogDebugNode(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("log_debug", "nodejs"),
		Dependencies: []string{"@pulumi/pulumi"},
		Quick:        true,
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			var count int
			for _, ev := range stack.Events {
				if de := ev.DiagnosticEvent; de != nil && de.Severity == "debug" {
					count++
				}
			}
			t.Logf("Found %v debug log events", count)

			// Ensure at least 1 debug log events are emitted, confirming debug logs are working as expected.
			assert.Greaterf(t, count, 0, "%v is not enough debug log events", count)

			// More than 25 debug log events on such a simple program is very likely unintended.
			assert.LessOrEqual(t, count, 25, "%v is too many debug log events", count)
		},
	})
}

// Test custom autonaming configurations.
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestAutonaming(t *testing.T) {
	testCases := []struct {
		name     string
		autoName string
		config   map[string]string
	}{
		{
			name:     "no autonaming configured",
			autoName: "default-name",
		},
		{
			name: "autonaming configured globally to verbatim",
			config: map[string]string{
				"pulumi:autonaming.mode": "verbatim",
			},
			autoName: "test1",
		},
		{
			name: "autonaming configured on provider to a pattern",
			config: map[string]string{
				"pulumi:autonaming.providers.testprovider.pattern": "${config.foo}-${name}",
				"foo": "bar",
			},
			autoName: "bar-test1",
		},
	}

	for _, tc := range testCases {
		orderedConfig := slice.Prealloc[integration.ConfigValue](len(tc.config))
		for k, v := range tc.config {
			orderedConfig = append(orderedConfig, integration.ConfigValue{Key: k, Value: v, Path: true})
		}
		env := []string{}
		t.Run(tc.name, func(t *testing.T) {
			integration.ProgramTest(t, &integration.ProgramTestOptions{
				Dir:           "autonaming",
				Dependencies:  []string{"@pulumi/pulumi"},
				Env:           env,
				OrderedConfig: orderedConfig,
				LocalProviders: []integration.LocalDependency{
					{Package: "testprovider", Path: testutil.TestProviderDir(t)},
				},
				Quick: true,
				ExtraRuntimeValidation: func(t *testing.T, stackInfo integration.RuntimeValidationStackInfo) {
					assert.Equal(t, "explicit-name", stackInfo.RootResource.Outputs["explicitName"])
					assert.Equal(t, tc.autoName, stackInfo.RootResource.Outputs["autoName"])
					assert.True(t, strings.HasSuffix(stackInfo.RootResource.Outputs["componentUrn"].(string), "::test3"),
						"Expected componentUrn to end with '::test3', got %v", stackInfo.RootResource.Outputs["componentUrn"])
				},
			})
		})
	}
}

func TestNodejsSourcemapTest(t *testing.T) {
	t.Parallel()
	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()
	e.ImportDirectory("nodejs/sourcemap-in-test")
	ptesting.InstallDependencies(t, e.CWD)

	// TODO(https://github.com/jestjs/jest/issues/15888): Remove the need to specify --localstorage-file when jest works
	// around the Node.js v25.2.0 breaking change that requires it to be set when localStorage is accessed.
	output, _ := e.RunCommand("node", "--version")
	nodeVersion, err := semver.ParseTolerant(output)
	require.NoError(t, err)
	if nodeVersion.GTE(semver.MustParse("25.2.0")) {
		e.SetEnvVars("NODE_OPTIONS=--localstorage-file=./jest-storage")
	}

	_, stderr := e.RunCommandExpectError("npm", "test")

	expectedTrace := `a failing test so we can inspect the stacktrace reported by jest

    this is a test error

      1 | export function willThrow() {
      2 |     if (true) {
    > 3 |         throw new Error("this is a test error");
        |               ^
      4 |     }
      5 | }
      6 |

      at willThrow (index.ts:3:15)
`
	require.Contains(t, ansi.Strip(stderr), expectedTrace)
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestNodejsSourcemapProgramTypescript(t *testing.T) {
	stderr := &bytes.Buffer{}
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:           filepath.Join("nodejs", "sourcemap-in-program"),
		Dependencies:  []string{"@pulumi/pulumi"},
		ExpectFailure: true,
		Stderr:        stderr,
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			require.Regexp(t, "Error: this is a test error\n.*at willThrow.*index.ts:6:15", stderr.String())
		},
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestNodejsSourcemapProgramJavascript(t *testing.T) {
	stderr := &bytes.Buffer{}
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:           filepath.Join("nodejs", "sourcemap-in-program-precompiled"),
		Dependencies:  []string{"@pulumi/pulumi"},
		ExpectFailure: true,
		Stderr:        stderr,
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			require.Regexp(t, "Error: this is a test error\n.*at willThrow.*index.ts:6:15", stderr.String())
		},
	})
}

func TestPackageAddProviderFromRemoteSource(t *testing.T) {
	t.Parallel()

	// TODO[pulumi/pulumi#18437]: Run this test on windows
	if runtime.GOOS == "windows" {
		t.Skip("Skipping on windows")
	}

	e := ptesting.NewEnvironment(t)

	e.ImportDirectory("packageadd-remote")
	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
	e.Env = append(e.Env, "PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=false")
	e.RunCommand("pulumi", "stack", "select", "organization/packageadd-remote", "--create")

	// The broken provider doesn't succeed in generating the SDK.  We still want to see it installed,
	// and want to make sure we can still install a different provider from a different subdirectory,
	// from the same repository and the same revision.
	e.RunCommandExpectError("pulumi", "package", "add",
		"github.com/pulumi/component-test-providers/broken-test-provider@d47cf0910e0450400775594609ee82566d1fb355")
	stdout, _ := e.RunCommand("pulumi", "plugin", "ls")
	require.Contains(t, stdout, "github.com_pulumi_component-test-providers")
	require.Contains(t, stdout, "0.0.0-xd47cf0910e0450400775594609ee82566d1fb355")

	e.RunCommand("pulumi", "package", "add",
		"github.com/pulumi/component-test-providers/test-provider@d47cf0910e0450400775594609ee82566d1fb355")

	e.Env = []string{"PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=true"}
	// Ensure the plugin our package needs is installed manually.  We want to turn off automatic
	// plugin acquisition here to show that the pulumi-tls-self-signed-cert from the package add
	// above is used.
	e.RunCommand("pulumi", "plugin", "install", "resource", "tls", "v4.11.4")
	stdout, _ = e.RunCommand("pulumi", "plugin", "ls")
	require.Contains(t, stdout, "github.com_pulumi_component-test-providers")
	require.Contains(t, stdout, "0.0.0-xd47cf0910e0450400775594609ee82566d1fb355")
	e.RunCommand("pulumi", "up", "--non-interactive", "--skip-preview")

	// Verify that the Pulumi.yaml file contains the tls-self-signed-cert package with the correct GitHub URL
	yamlContent, err := os.ReadFile(filepath.Join(e.CWD, "Pulumi.yaml"))
	require.NoError(t, err)
	yamlString := string(yamlContent)
	require.Contains(t, yamlString, "packages:")
	require.Contains(t, yamlString, "tls-self-signed-cert: "+
		"github.com/pulumi/component-test-providers/test-provider@d47cf0910e0450400775594609ee82566d1fb355")
}

func TestPackagesInstall(t *testing.T) {
	t.Parallel()
	// TODO[pulumi/pulumi#18437]: Run this test on windows
	if runtime.GOOS == "windows" {
		t.Skip("Skipping on windows")
	}

	e := ptesting.NewEnvironment(t)

	e.ImportDirectory("packages-install")
	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
	e.Env = append(e.Env, "PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=false")
	e.RunCommand("pulumi", "stack", "select", "organization/packages-install", "--create")

	// This command should install the referenced package from the remote source.
	e.RunCommand("pulumi", "install")

	e.Env = []string{"PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=true"}
	// Ensure the plugin our package needs is installed manually.  We want to turn off automatic
	// plugin acquisition here to show that the pulumi-tls-self-signed-cert from the package add
	// above is used.
	e.RunCommand("pulumi", "plugin", "install", "resource", "tls", "v4.11.4")
	stdout, _ := e.RunCommand("pulumi", "plugin", "ls")
	require.Contains(t, stdout, "github.com_pulumi_component-test-providers")
	require.Contains(t, stdout, "0.0.0-xd47cf0910e0450400775594609ee82566d1fb355")
	e.RunCommand("pulumi", "up", "--non-interactive", "--skip-preview")
}

func TestInstallLocalPlugin(t *testing.T) {
	t.Parallel()
	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()

	e.ImportDirectory("packages-install-local")
	ptesting.InstallDependencies(t, filepath.Join(e.RootPath, "provider"))
	e.CWD = filepath.Join(e.RootPath, "example")

	// This command should generate the SDK for the local plugin
	e.RunCommand("pulumi", "install")

	require.True(t, e.PathExists(filepath.Join("sdks/provider/package.json")))
	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
	e.RunCommand("pulumi", "stack", "select", "organization/install-local-plugin", "--create")
	e.RunCommand("pulumi", "up", "--non-interactive", "--skip-preview")
}

func TestInstallLocalPluginRecursive(t *testing.T) {
	t.Parallel()
	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()
	e.SetEnvVars("PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=false")

	e.ImportDirectory("packages-install-recursive")
	e.CWD = filepath.Join(e.RootPath, "example")

	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())

	// TODO[https://github.com/pulumi/pulumi/issues/20963]: `pulumi install` should
	// install plugins used by components to the degree possible.
	e.RunCommand("pulumi", "plugin", "install", "resource", "random", "4.18.4")

	// `pulumi install` must build and then generate SDKs for 3 component
	// providers. Dependencies are as follows:
	//
	//	example         : python-provider typescript-b
	//	python-provider : typescript-a
	//
	// Both the Python and TypeScript providers need to have their dependencies
	// installed before they can be used.
	e.RunCommand("pulumi", "install")

	// Run pulumi up to verify the entire chain works
	e.RunCommand("pulumi", "stack", "select", "organization/install-recursive", "--create")
	e.RunCommand("pulumi", "up", "--non-interactive", "--skip-preview")
}

func TestInstallLocalPluginCycle(t *testing.T) {
	t.Parallel()
	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()
	e.SetEnvVars("PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=false")

	e.ImportDirectory("packages-install-cycle")
	e.CWD = filepath.Join(e.RootPath, "example")

	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())

	// Plugin dependencies form a cycle:
	//
	//	example      : typescript-a
	//	typescript-a : typescript-b
	//	typescript-b : typescript-a
	//
	// This creates a cycle: typescript-a -> typescript-b -> typescript-a.
	// The install command should detect and report this cycle.
	stdout, stderr := e.RunCommandExpectError("pulumi", "install")
	require.Containsf(t, stderr,
		"installing `packages` from Pulumi.yaml: cycle found: "+filepath.Join("..", "ts-provider-a")+" -> "+
			filepath.Join("..", "ts-provider-b")+" -> "+filepath.Join("..", "ts-provider-a")+"\n",
		"Stdout is %q", stdout)
}

func TestInstallMultiComponentGitRepo(t *testing.T) {
	t.Parallel()
	// TODO[pulumi/pulumi#21154]: This test doesn't work on windows due to exceeding
	// the 255 character limit when installing the plugin.
	if runtime.GOOS == "windows" {
		t.Skip("Skipping on windows")
	}

	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()

	e.ImportDirectory("packages-install-multi-git")
	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
	e.Env = append(e.Env, "PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=false")
	e.RunCommand("pulumi", "stack", "select", "organization/multi-git-test", "--create")

	e.RunCommand("pulumi", "install")

	e.Env = []string{"PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=true"}
	e.RunCommand("pulumi", "up", "--non-interactive", "--skip-preview")

	// Verify outputs exist from both components, confirming both resources were created
	stdout, _ := e.RunCommand("pulumi", "stack", "output", "cert1Pem")
	require.NotEmpty(t, stdout)

	stdout, _ = e.RunCommand("pulumi", "stack", "output", "cert2Pem")
	require.NotEmpty(t, stdout)
}

func TestPackageAddProviderFromRemoteSourceNoVersion(t *testing.T) {
	t.Parallel()

	// TODO[pulumi/pulumi#18437]: Run this test on windows
	if runtime.GOOS == "windows" {
		t.Skip("Skipping on windows")
	}

	e := ptesting.NewEnvironment(t)

	e.ImportDirectory("packageadd-remote")
	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
	e.Env = append(e.Env, "PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=false")
	e.RunCommand("pulumi", "stack", "select", "organization/packageadd-remote", "--create")

	// The broken provider doesn't succeed in generating the SDK.  We still want to see it installed,
	// and want to make sure we can still install a different provider from a different subdirectory,
	// from the same repository and the same revision.
	e.RunCommandExpectError("pulumi", "package", "add",
		"github.com/pulumi/component-test-providers/broken-test-provider")
	stdout, _ := e.RunCommand("pulumi", "plugin", "ls")
	require.Contains(t, stdout, "github.com_pulumi_component-test-providers")
	require.Contains(t, stdout, "0.0.0-x52a8a71555d964542b308da197755c64dbe63352")

	e.RunCommand("pulumi", "package", "add",
		"github.com/pulumi/component-test-providers/test-provider")

	// Verify that the Pulumi.yaml file contains the random package with correct settings
	yamlContent, err := os.ReadFile(filepath.Join(e.CWD, "Pulumi.yaml"))
	require.NoError(t, err)
	yamlString := string(yamlContent)
	require.Contains(t, yamlString, "packages:")
	require.Contains(t, yamlString,
		"tls-self-signed-cert: github.com/pulumi/component-test-providers/test-provider@"+
			"52a8a71555d964542b308da197755c64dbe63352")

	e.Env = []string{"PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=true"}
	// Ensure the plugin our package needs is installed manually.  We want to turn off automatic
	// plugin acquisition here to show that the pulumi-tls-self-signed-cert from the package add
	// above is used.
	e.RunCommand("pulumi", "plugin", "install", "resource", "tls", "v4.11.4")
	stdout, _ = e.RunCommand("pulumi", "plugin", "ls")
	require.Contains(t, stdout, "github.com_pulumi_component-test-providers")
	require.Contains(t, stdout, "0.0.0-x52a8a71555d964542b308da197755c64dbe63352")
	e.RunCommand("pulumi", "up", "--non-interactive", "--skip-preview")
}

// Tests that we can get the schema for a Node.js component provider using component_provider_host.
func TestNodejsComponentProviderGetSchema(t *testing.T) {
	t.Parallel()

	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()
	e.ImportDirectory(filepath.Join("component_provider", "nodejs", "component-provider-host", "provider"))
	ptesting.InstallDependencies(t, e.RootPath)

	// Install the random plugin so we can use it in the component provider.
	e.RunCommand("pulumi", "plugin", "install", "resource", "random", "v4.18.0")

	// Run the command from a different, sibling, directory. This ensures that
	// get-package does not rely on the current working directory.
	e.CWD = t.TempDir()
	stdout, _ := e.RunCommand("pulumi", "package", "get-schema", e.RootPath)
	var schema map[string]any
	require.NoError(t, json.Unmarshal([]byte(stdout), &schema))
	require.Equal(t, "nodejs-component-provider", schema["name"].(string))
	require.Equal(t, "1.0.0", schema["version"].(string))
	require.Equal(t, "Node.js Sample Components", schema["description"].(string))

	// Check the dependencies
	dependencies := schema["dependencies"].([]any)
	dep := dependencies[0].(map[string]any)
	require.Equal(t, "random", dep["name"].(string))
	require.Equal(t, "4.18.0", dep["version"].(string))

	// Check the component schema
	expectedJSON := `{
		"isComponent": true,
		"type": "object",

		"inputProperties": {
			"aNumber": {
				"type": "number",
				"plain": true
			},
			"anOptionalString": {
				"type": "string",
				"plain": true
			},
			"aBooleanInput": {
				"type": "boolean"
			},
			"aComplexTypeInput": {
				"$ref": "#/types/nodejs-component-provider:index:Complex"
			},
			"enumInput": {
				"$ref": "#/types/nodejs-component-provider:index:MyEnum"
			}
		},
		"requiredInputs": ["aBooleanInput", "aComplexTypeInput", "aNumber", "enumInput"],
		"properties": {
			"aNumberOutput": {
				"type": "number"
			},
			"anOptionalStringOutput": {
				"type": "string"
			},
			"aBooleanOutput": {
				"type": "boolean"
			},
			"aComplexTypeOutput": {
				"$ref": "#/types/nodejs-component-provider:index:Complex"
			},
			"aResourceOutput": {
				"$ref": "/random/v4.18.0/schema.json#/resources/random:index%2FrandomPet:RandomPet"
			},
			"aString": {
				"type": "string"
			},
			"enumOutput": {
				"$ref": "#/types/nodejs-component-provider:index:MyConstEnum"
			}
		},
		"required": [
			"aBooleanOutput", "aComplexTypeOutput", "aNumberOutput", "aResourceOutput", "aString", "enumOutput"
		]
	}
	`
	expected := make(map[string]any)
	resources := schema["resources"].(map[string]any)
	component := resources["nodejs-component-provider:index:MyComponent"].(map[string]any)
	require.NoError(t, json.Unmarshal([]byte(expectedJSON), &expected))
	require.Equal(t, expected, component)

	expectedTypesJSON := `{
		"nodejs-component-provider:index:Complex": {
			"properties": {
				"aNumber": {
					"type": "number",
					"plain": true
				},
				"nestedComplexType": {
					"$ref": "#/types/nodejs-component-provider:index:Nested",
					"plain": true
				}
			},
			"type": "object",
			"required": ["aNumber", "nestedComplexType"]
		},
		"nodejs-component-provider:index:Nested": {
			"properties": {
				"aNumber": {
					"type": "number",
					"plain": true
				}
			},
			"type": "object",
			"required": ["aNumber"]
		},
		"nodejs-component-provider:index:MyEnum": {
			"type": "string",
			"enum": [
				{ "name": "A", "value": "a" },
				{ "name": "B", "value": "b" }
			]
		},
		"nodejs-component-provider:index:MyConstEnum": {
			"type": "string",
			"enum": [
				{ "name": "C", "value": "c" },
				{ "name": "D", "value": "d" }
			]
		}
	}`
	expectedTypes := make(map[string]any)
	types := schema["types"].(map[string]any)
	require.NoError(t, json.Unmarshal([]byte(expectedTypesJSON), &expectedTypes))
	require.Equal(t, expectedTypes, types)
}

// Tests that NodeJS correctly generates imports for components sourced from other GitHub orgs.
func TestNodejsComponentInjectNamespace(t *testing.T) {
	t.Parallel()

	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()
	e.SetEnvVars("PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=false")
	e.ImportDirectory(filepath.Join("github_component", "nodejs"))
	ptesting.InstallDependencies(t, e.RootPath)

	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
	e.RunCommand("pulumi", "stack", "select", "github_component", "--create")
	_, stderr := e.RunCommand("pulumi", "install")
	assert.Contains(t, stderr, `import * as testComponent from "@moolumi/test-component";`)
	e.RunCommand("pulumi", "up", "--yes")
	stdout, _ := e.RunCommand("pulumi", "stack", "output", "output")
	assert.Equal(t, "the-output", strings.TrimSpace(stdout))
}

// Tests that we can run a Node.js component provider using component_provider_host
func TestNodejsComponentProviderRun(t *testing.T) {
	t.Parallel()

	//nolint:paralleltest // t.Parallel is called by integration.ProgramTest
	for _, runtime := range []string{"yaml", "python", "nodejs-pnpm", "nodejs-npm"} {
		t.Run(runtime, func(t *testing.T) {
			integration.ProgramTest(t, &integration.ProgramTestOptions{
				PrepareProject: func(info *engine.Projinfo) error {
					providerPath, err := filepath.Abs(filepath.Join(info.Root, "..", "provider"))
					if err != nil {
						return err
					}
					ptesting.InstallDependencies(t, providerPath)

					cmd := exec.Command("pulumi", "package", "add", providerPath)
					cmd.Dir = info.Root
					cmd.Env = append(os.Environ(), "PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=false")
					out, err := cmd.CombinedOutput()
					require.NoError(t, err, "%s failed with: %s", cmd.String(), string(out))

					cmd = exec.Command("pulumi", "install")
					cmd.Dir = info.Root
					cmd.Env = append(os.Environ(), "PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=false")
					out, err = cmd.CombinedOutput()
					require.NoError(t, err, "%s failed with: %s", cmd.String(), string(out))

					if runtime == "python" {
						// Layer the locally-built core SDK on top of the venv so the
						// host program exercises local SDK changes.
						ptesting.InstallDependencies(t, info.Root)
					}

					return nil
				},
				Dir:             filepath.Join("component_provider", "nodejs", "component-provider-host"),
				RelativeWorkDir: runtime,
				Env:             []string{"PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=false"},
				ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
					t.Logf("Outputs: %v", stack.Outputs)
					urn, err := resource.ParseURN(stack.Outputs["urn"].(string))
					require.NoError(t, err)
					expectedType := tokens.Type("nodejs-component-provider:index:MyComponent")
					expectedQualifiedType := "ParentComponent$" + expectedType
					if runtime == "yaml" {
						// yaml doesn't have components
						expectedQualifiedType = expectedType
					}
					require.Equal(t, expectedQualifiedType, urn.QualifiedType())
					require.Equal(t, expectedType, urn.Type())
					require.Equal(t, "comp", urn.Name())
					t.Logf("stack.Outputs = %+v", stack.Outputs)
					require.Equal(t, float64(246), stack.Outputs["aNumberOutput"].(float64))
					require.Equal(t, "Hello, Bonnie!", stack.Outputs["anOptionalStringOutput"].(string))
					require.Equal(t, false, stack.Outputs["aBooleanOutput"].(bool))
					aComplexTypeOutput := stack.Outputs["aComplexTypeOutput"].(map[string]any)
					require.Contains(t, stack.Outputs["aResourceOutputUrn"], "RandomPet::comp-pet")
					require.Equal(t, "hello", stack.Outputs["aString"].(string))
					require.Equal(t, "d", stack.Outputs["enumOutput"].(string))
					require.Equal(t, float64(14), aComplexTypeOutput["aNumber"].(float64))
					nestedComplexType := aComplexTypeOutput["nestedComplexType"].(map[string]any)
					require.Equal(t, float64(18), nestedComplexType["aNumber"].(float64))
				},
			})
		})
	}
}

func TestNodeComponentNamespaceInference(t *testing.T) {
	t.Parallel()

	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()

	e.ImportDirectory("namespaced_component")
	e.InstallDependencies()
	stdout, _ := e.RunCommand("pulumi", "package", "get-schema", ".")
	var packageSpec schema.PackageSpec
	require.NoError(t, json.Unmarshal([]byte(stdout), &packageSpec))
	require.Equal(t, "namespaced-component", packageSpec.Name)
	require.Equal(t, "my-namespace", packageSpec.Namespace)

	res, ok := packageSpec.Resources["namespaced-component:index:MyComponent"]
	require.True(t, ok, fmt.Sprintf("missing expected resource in %v", packageSpec.Resources))

	input, ok := res.InputProperties["anInput"]
	require.True(t, ok, fmt.Sprintf("missing expected input property in %v", res.InputProperties))
	require.Equal(t, "#/types/namespaced-component:index:Nested", input.Ref)
}

func TestNodeInvalidComponentName(t *testing.T) {
	t.Parallel()

	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()

	e.ImportDirectory("namespaced_component_invalid_name")
	e.InstallDependencies()
	_, stderr := e.RunCommandExpectError("pulumi", "package", "get-schema", ".")
	require.Contains(t, stderr,
		"Error: Invalid provider name '-namespaced-component' in package.json. Provider names must start with a letter")
}

func TestNodeCanConstructNamespacedComponent(t *testing.T) {
	t.Parallel()

	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()

	e.ImportDirectory("namespaced_component")
	e.InstallDependencies()
	e.CWD = filepath.Join(e.CWD, "example")
	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
	e.Env = append(e.Env, "PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=false")
	e.RunCommand("pulumi", "stack", "select", "organization/namespaced_component", "--create")
	e.RunCommand("pulumi", "install")
	e.RunCommand("pulumi", "up", "--non-interactive", "--skip-preview")
}

// Test that we use the `tsc` version from the provider's dependencies when compiling the provider.
func TestNodePackageAddTSC(t *testing.T) {
	t.Parallel()
	for _, pm := range []string{"npm", "pnpm", "yarn", "bun"} {
		t.Run(pm, func(t *testing.T) {
			t.Parallel()
			e := ptesting.NewEnvironment(t)
			defer e.DeleteIfNotFailed()
			e.ImportDirectory("packageadd-tsc")
			provider := filepath.Join(e.RootPath, "provider")
			program := filepath.Join(e.RootPath, "program-"+pm)
			bin := filepath.Join(e.RootPath, "bin")
			e.CWD = provider
			ptesting.InstallDependencies(t, provider)
			e.CWD = program
			// `bin` has a fake `tsc` executable that exits with an error code. If we
			// execute this instead of the tsc that ships with the package, the
			// installation will fail.
			path := os.Getenv("PATH")
			e.SetEnvVars(fmt.Sprintf("PATH=%s:%s", bin, path))

			e.RunCommand("pulumi", "package", "add", provider)
			e.RunCommand("pulumi", "install")

			stackName := ptesting.RandomStackName()
			e.RunCommand("pulumi", "login", "--local")
			e.RunCommand("pulumi", "stack", "init", stackName)
			e.RunCommand("pulumi", "stack", "select", stackName)
			e.RunCommand("pulumi", "up", "--skip-preview")
			e.RunCommand("pulumi", "destroy", "--skip-preview")
		})
	}
}

// Test that `tsc` does not pick up the project's @types packages when compiling the local SDK
func TestNodePackageAddTypes(t *testing.T) {
	t.Parallel()
	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()
	e.ImportDirectory("packageadd-types")
	provider := filepath.Join(e.RootPath, "provider")
	program := filepath.Join(e.RootPath, "program")
	e.CWD = provider
	ptesting.InstallDependencies(t, provider)
	e.CWD = program
	e.RunCommand("pulumi", "install")
	e.RunCommand("pulumi", "package", "add", provider)
}

// Regression test for https://github.com/pulumi/pulumi/issues/20068
//
//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestNodejsOnBeforeExit(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "before-exit"),
		Dependencies: []string{"@pulumi/pulumi"},
		LocalProviders: []integration.LocalDependency{
			{Package: "testprovider", Path: testutil.TestProviderDir(t)},
		},
		Quick: true,
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			require.Len(t, stack.Deployment.Resources, 3)
			require.Equal(t, tokens.Type("pulumi:pulumi:Stack"), stack.Deployment.Resources[0].Type)
			require.Equal(t, tokens.Type("pulumi:providers:testprovider"), stack.Deployment.Resources[1].Type)
			require.Equal(t, tokens.Type("testprovider:index:Named"), stack.Deployment.Resources[2].Type)
			require.Equal(t, "beforeExit", stack.Deployment.Resources[2].URN.Name())
		},
	})
}

// Test that we show a message about leaked promises and exit with an error
// status if the program exits otherwise normally.
//
// //nolint:paralleltest // ProgramTest calls t.Parallel()
func TestNodejsPromiseMessage(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "promise-message"),
		Dependencies: []string{"@pulumi/pulumi"},
		LocalProviders: []integration.LocalDependency{
			{Package: "testprovider", Path: testutil.TestProviderDir(t)},
		},
		Quick:         true,
		ExpectFailure: true,
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			foundError := false
			for _, event := range stack.Events {
				if event.DiagnosticEvent != nil {
					if strings.Contains(event.DiagnosticEvent.Message, "PULUMI_DEBUG_PROMISE_LEAKS") {
						foundError = true
					}
				}
			}
			events, err := json.Marshal(stack.Events)
			require.NoError(t, err)
			assert.True(t, foundError, "Did not see the expected message error, got %s", events)
		},
	})
}

// Test that we do not show a message about leaked promises when we exit with a
// non-zero exit code.
//
// //nolint:paralleltest // ProgramTest calls t.Parallel()
func TestNodejsExitError(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "exit-error"),
		Dependencies: []string{"@pulumi/pulumi"},
		LocalProviders: []integration.LocalDependency{
			{Package: "testprovider", Path: testutil.TestProviderDir(t)},
		},
		Quick:         true,
		ExpectFailure: true,
		ExtraRuntimeValidation: func(t *testing.T, stack integration.RuntimeValidationStackInfo) {
			foundError := false
			foundPromiseMessage := false
			for _, event := range stack.Events {
				if event.DiagnosticEvent != nil {
					if strings.Contains(event.DiagnosticEvent.Message, "Program exited with non-zero exit code: 123") {
						foundError = true
					} else if strings.Contains(event.DiagnosticEvent.Message, "PULUMI_DEBUG_PROMISE_LEAKS") {
						foundPromiseMessage = true
					}
				}
			}
			events, err := json.Marshal(stack.Events)
			require.NoError(t, err)
			assert.True(t, foundError, "Did not see the expected message error, got %s", events)
			assert.False(t, foundPromiseMessage, "Should not have found the promise message, got %s", events)
		},
	})
}

//nolint:paralleltest // ProgramTest calls t.Parallel()
func TestTsExecute(t *testing.T) {
	integration.ProgramTest(t, &integration.ProgramTestOptions{
		Dir:          filepath.Join("nodejs", "ts-execute"),
		Dependencies: []string{"@pulumi/pulumi"},
		LocalProviders: []integration.LocalDependency{
			{Package: "testprovider", Path: testutil.TestProviderDir(t)},
		},
		PrePrepareProject: func(project *engine.Projinfo) error {
			// Do NOT provide "-- provider" arguments on purpose.
			// This will make the provider require that Pulumi runtime is supporting parameterization.
			// And I haven't yet figured out how to do so in these tests.
			// package add takes the plugin binary itself and infers the
			// package name from its filename.
			cmd := exec.Command("pulumi", "package", "add", testutil.TestProvider(t))
			cmd.Dir = project.Root
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, "output: %s", out)
			// Remove the bin folder generated by "pulumi package add" command on purpose.
			// This will ensure that the TS code will be loaded, instead of JS code.
			// Otherwise, test won't fail when it should.
			err = os.RemoveAll(filepath.Join(project.Root, "sdks", "testprovider", "bin"))
			require.NoError(t, err, "Failed to delete folder with JS files")
			return err
		},
		Quick:         true,
		ExpectFailure: false,
		// We run actual test via build command
		RunBuild: true,
		// Skip all Pulumi things - the yarn-linked Pulumi SDK will always end up using bundled ts-node and TS versions.
		// That causes errors since they don't support target "ES2022", which is minimum target for this test.
		// And we must use yarn-linked Pulumi SDK, as we are testing the result of its codegeneration.
		// This test ONLY verifies generated TypeScript functionality, so skipping these is okay.
		SkipRefresh: true,
		SkipPreview: true,
		SkipUpdate:  true,
	})
}

// getNodeInspectorWSURL polls the Node.js inspector HTTP endpoint until a webSocketDebuggerUrl is available, or fails
// after ~3 seconds.
func getNodeInspectorWSURL(t *testing.T, port int) string {
	t.Helper()
	url := fmt.Sprintf("http://127.0.0.1:%d/json", port)
	for range 30 {
		resp, err := http.Get(url) //nolint:gosec
		if err == nil {
			var targets []struct {
				WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
			}
			if json.NewDecoder(resp.Body).Decode(&targets) == nil && len(targets) > 0 &&
				targets[0].WebSocketDebuggerURL != "" {
				resp.Body.Close()
				return targets[0].WebSocketDebuggerURL
			}
			resp.Body.Close()
		}
		time.Sleep(100 * time.Millisecond)
	}
	require.Fail(t, "timed out waiting for Node.js inspector WebSocket URL")
	return ""
}

// Test that we can run a program, attach a debugger to it, and send debugging commands using Chrome DevTools Protocol
// and finally that the program terminates successfully after the debugger is detached.
func TestDebuggerAttachNodejs(t *testing.T) {
	t.Parallel()

	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()
	e.ImportDirectory(filepath.Join("nodejs", "debugger"))

	e.RunCommand("pulumi", "login", "--cloud-url", e.LocalURL())
	e.RunCommand("pulumi", "install")

	e.Env = append(e.Env, "PULUMI_DEBUG_COMMANDS=true")
	e.RunCommand("pulumi", "stack", "init", "debugger-test")
	e.RunCommand("pulumi", "stack", "select", "debugger-test")

	eventLog := filepath.Join(e.RootPath, "debugger.log")
	var previewStdout, previewStderr string
	var previewErr error
	previewDone := make(chan struct{})
	go func() {
		defer close(previewDone)
		previewStdout, previewStderr, previewErr = e.GetCommandResults("pulumi", "preview", "--attach-debugger",
			"--event-log", eventLog)
	}()

	// Wait for the debugging event
	deadline := time.Now().Add(2 * time.Minute)
	wait := 20 * time.Millisecond
	var debugEvent *apitype.StartDebuggingEvent
	exited := false
outer:
	for {
		events, err := readUpdateEventLog(eventLog)
		require.NoError(t, err)
		for _, event := range events {
			if event.StartDebuggingEvent != nil {
				debugEvent = event.StartDebuggingEvent
				break outer
			}
		}
		if exited || time.Now().After(deadline) {
			break
		}
		select {
		case <-previewDone:
			exited = true
		case <-time.After(wait):
			if wait < 500*time.Millisecond {
				wait *= 2
			}
		}
	}
	if debugEvent == nil {
		detail := "pulumi preview is still running"
		select {
		case <-previewDone:
			detail = fmt.Sprintf("pulumi preview exited early: %v\nstdout:\n%s\nstderr:\n%s",
				previewErr, previewStdout, previewStderr)
		default:
		}
		require.NotNilf(t, debugEvent, "no StartDebuggingEvent appeared in the event log; %s", detail)
	}

	// Port defaults to 9229, but if it's already in use the config will specify a different port.
	port := 9229
	if p, ok := debugEvent.Config["port"]; ok {
		port = int(p.(float64))
	}

	wsURL := getNodeInspectorWSURL(t, port)

	// Use the Chrome DevTools Protocol to resume the paused program.
	ws, err := websocket.Dial(wsURL, "", "http://localhost")
	require.NoError(t, err)
	require.NoError(t, websocket.Message.Send(ws, `{"id":1,"method":"Runtime.runIfWaitingForDebugger"}`))
	require.NoError(t, ws.Close())

	// Verify the program completed successfully.
	select {
	case <-previewDone:
		require.NoError(t, previewErr, "pulumi preview failed:\nstdout:\n%s\nstderr:\n%s",
			previewStdout, previewStderr)
	case <-time.After(60 * time.Second):
		require.FailNow(t, "timed out waiting for program to complete")
	}
}
