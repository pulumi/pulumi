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

package python

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/pkg/v3/codegen/testing/test"
	"github.com/pulumi/pulumi/sdk/v3/go/common/testing/iotest"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/python/toolchain"
)

const venvRelDir = "venv"

var pathTests = []struct {
	input    string
	expected string
}{
	{".", "."},
	{"", "."},
	{"../", ".."},
	{"../..", "..."},
	{"../../..", "...."},
	{"something", ".something"},
	{"../parent", "..parent"},
	{"../../module", "...module"},
}

func TestRelPathToRelImport(t *testing.T) {
	t.Parallel()

	for _, tt := range pathTests {
		t.Run(tt.input, func(t *testing.T) {
			t.Parallel()

			result := relPathToRelImport(tt.input)
			if result != tt.expected {
				t.Errorf("expected \"%s\"; got \"%s\"", tt.expected, result)
			}
		})
	}
}

func TestGeneratePackage(t *testing.T) {
	t.Parallel()

	var virtualEnvLock sync.Mutex
	// If we are running without checks, we mark the env as already built so we don't
	// build it again.
	virtualEnvBuilt := test.NoSDKCodegenChecks()

	// To speed up these tests, we will generate one common virtual environment for all of
	// them to run in, rather than having one per test. We want to make sure that we only
	// build the virtual env if we are going to run one of the tests. We thus build the
	// environment lazily
	needsEnv := func(testFn test.CodegenCheck) test.CodegenCheck {
		return func(t *testing.T, codedir string) {
			func() {
				virtualEnvLock.Lock()
				defer virtualEnvLock.Unlock()
				if !virtualEnvBuilt {
					err := buildVirtualEnv(t.Context())
					if err != nil {
						t.Error(err)
						t.FailNow()
					}
					virtualEnvBuilt = true
				}
			}()
			testFn(t, codedir)
		}
	}

	test.TestSDKCodegen(t, &test.SDKCodegenOptions{
		Language:   "python",
		GenPackage: GeneratePackage,
		Checks: map[string]test.CodegenCheck{
			"python/py_compile": needsEnv(test.CompilePython),
			"python/test":       needsEnv(pyTestCheck),
		},
		TestCases: test.PulumiPulumiSDKTests,
	})
}

func TestGenerateDoubleUnderscoreProperties(t *testing.T) {
	t.Parallel()

	pkg, err := schema.ImportSpec(schema.PackageSpec{
		Name:    "dunder",
		Version: "1.0.0",
		Types: map[string]schema.ComplexTypeSpec{
			"dunder:index:Tagged": {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"__type": {
							TypeSpec: schema.TypeSpec{Type: "string"},
							Const:    "tagged",
						},
						"__value": {TypeSpec: schema.TypeSpec{Type: "string"}},
						"kind": {
							TypeSpec: schema.TypeSpec{Type: "string"},
							Const:    "ordinary",
						},
					},
					Required: []string{"__type", "__value"},
				},
			},
		},
		Resources: map[string]schema.ResourceSpec{
			"dunder:index:Resource": {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"tagged": {TypeSpec: schema.TypeSpec{Ref: "#/types/dunder:index:Tagged"}},
					},
				},
				InputProperties: map[string]schema.PropertySpec{
					"tagged": {TypeSpec: schema.TypeSpec{Ref: "#/types/dunder:index:Tagged"}},
				},
			},
		},
		Language: map[string]schema.RawMessage{
			"python": []byte(`{"inputTypes":"classes-and-dicts"}`),
		},
	}, nil, schema.NewNullLoader(), schema.ValidationOptions{})
	require.NoError(t, err)

	files, err := GeneratePackage("test", pkg, nil, nil)
	require.NoError(t, err)
	inputs := string(files["pulumi_dunder/_inputs.py"])
	outputs := string(files["pulumi_dunder/outputs.py"])

	assert.NotContains(t, inputs, "def __init__(__self__, *, __type:")
	assert.Contains(t, inputs, "_value: pulumi.Input[_builtins.str]")
	assert.Contains(t, inputs, "kind: pulumi.Input[Optional[Literal['ordinary']]] = None")
	assert.Contains(t, inputs, `@pulumi.getter(name="__value")`)
	assert.Contains(t, inputs, `def _value(self)`)
	assert.Contains(t, inputs, `pulumi.set(__self__, "__type", 'tagged')`)
	assert.Contains(t, inputs, `pulumi.set(__self__, "__value", _value)`)
	assert.Contains(t, inputs, `return pulumi.get(self, "__value")`)
	assert.Contains(t, outputs, `pulumi.set(__self__, "__value", _value)`)
	assert.Contains(t, outputs, `return pulumi.get(self, "__value")`)
	assert.Contains(t, inputs, `TaggedArgsDict = TypedDict("TaggedArgsDict", {`)
	assert.Contains(t, inputs, `"__type": pulumi.Input[Literal['tagged']]`)
	assert.Contains(t, inputs, `"__value": pulumi.Input[_builtins.str]`)

	tempDir := t.TempDir()
	inputsPath := filepath.Join(tempDir, "inputs.py")
	outputsPath := filepath.Join(tempDir, "outputs.py")
	require.NoError(t, os.WriteFile(inputsPath, files["pulumi_dunder/_inputs.py"], 0o600))
	require.NoError(t, os.WriteFile(outputsPath, files["pulumi_dunder/outputs.py"], 0o600))
	probe := `
import pathlib
import sys
import types
import typing

pulumi = types.ModuleType("pulumi")
pulumi.runtime = types.ModuleType("pulumi.runtime")
sys.modules["pulumi"] = pulumi
sys.modules["pulumi.runtime"] = pulumi.runtime

class Input:
    def __class_getitem__(cls, item):
        return typing.Any

pulumi.Input = Input
pulumi.input_type = lambda cls: cls
pulumi.output_type = lambda cls: cls
pulumi.getter = lambda fn=None, **kwargs: (lambda f: f) if fn is None else fn
pulumi.log = types.SimpleNamespace(warn=lambda message: None)

def get(obj, name):
    if isinstance(obj, dict):
        return dict.get(obj, name)
    return obj.__dict__.get(name)

def set_(obj, name, value):
    if isinstance(obj, dict):
        obj[name] = value
    else:
        obj.__dict__[name] = value

pulumi.get = get
pulumi.set = set_

def load(path):
    source = pathlib.Path(path).read_text()
    source = source.replace("from . import _utilities\n", "")
    namespace = {"__name__": "generated"}
    exec(compile(source, path, "exec"), namespace)
    return namespace

inputs = load(sys.argv[1])
arg = inputs["TaggedArgs"](_value="input", kind="ignored")
assert arg.__dict__ == {"__type": "tagged", "__value": "input", "kind": "ordinary"}, arg.__dict__
assert arg._value == "input"

outputs = load(sys.argv[2])
result = outputs["Tagged"](_type="ignored", _value="output")
assert dict(result) == {"__type": "tagged", "__value": "output"}, result
assert result._value == "output"
`
	cmd := exec.Command("python3", "-c", probe, inputsPath, outputsPath)
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))
}

func absTestsPath() (string, error) {
	hereDir, err := filepath.Abs(".")
	if err != nil {
		return "", err
	}
	return hereDir, nil
}

func virtualEnvPath() (string, error) {
	hereDir, err := absTestsPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(hereDir, venvRelDir), nil
}

// To serialize shared `venv` operations; without the lock running
// tests with `-parallel` causes sproadic failure.
var venvMutex = &sync.Mutex{}

func buildVirtualEnv(ctx context.Context) error {
	hereDir, err := absTestsPath()
	if err != nil {
		return err
	}
	venvDir, err := virtualEnvPath()
	if err != nil {
		return err
	}

	gotVenv, err := test.PathExists(venvDir)
	if err != nil {
		return err
	}

	if gotVenv {
		err := os.RemoveAll(venvDir)
		if err != nil {
			return err
		}
	}

	tc, err := toolchain.ResolveToolchain(toolchain.PythonOptions{
		Toolchain:  toolchain.Pip,
		Root:       hereDir,
		Virtualenv: venvRelDir,
	})
	if err != nil {
		return err
	}

	err = tc.InstallDependencies(ctx, hereDir, false, /*useLanguageVersionTools */
		false /*showOutput*/, os.Stdout, os.Stderr)
	if err != nil {
		return err
	}

	sdkDir, err := filepath.Abs(filepath.Join("..", "..", "..", "sdk", "python"))
	if err != nil {
		return err
	}

	gotSdk, err := test.PathExists(sdkDir)
	if err != nil {
		return err
	}

	if !gotSdk {
		return errors.New("This test requires Python SDK to be built; please `cd sdk/python && make ensure build install`")
	}

	// install Pulumi Python SDK from the current source tree, -e means no-copy, ref directly
	pyCmd, err := tc.ModuleCommand(ctx, "pip", "install", "-e", sdkDir)
	if err != nil {
		contract.Failf("failed to create pip install command: %v", err)
	}
	pyCmd.Dir = hereDir
	output, err := pyCmd.CombinedOutput()
	if err != nil {
		contract.Failf("failed to link venv against in-source pulumi: %v\nstdout/stderr:\n%s",
			err, output)
	}

	return nil
}

func pyTestCheck(t *testing.T, codeDir string) {
	extraDir := filepath.Join(filepath.Dir(codeDir), "python-extras")
	if _, err := os.Stat(extraDir); os.IsNotExist(err) {
		// We won't run any tests since no extra tests were included.
		return
	}
	hereDir, err := absTestsPath()
	if err != nil {
		t.Error(err)
		return
	}

	moduleCmd := func(module string, args ...string) error {
		t.Logf("cd %s && %s", codeDir, strings.Join(append([]string{module}, args...), " "))
		tc, err := toolchain.ResolveToolchain(toolchain.PythonOptions{
			Toolchain:  toolchain.Pip,
			Root:       hereDir,
			Virtualenv: venvRelDir,
		})
		if err != nil {
			return err
		}

		cmd, err := tc.ModuleCommand(t.Context(), module, args...)
		if err != nil {
			return err
		}
		cmd.Dir = codeDir

		outw := iotest.LogWriter(t)
		cmd.Stderr = outw
		cmd.Stdout = outw
		return cmd.Run()
	}

	installPackage := func() error {
		venvMutex.Lock()
		defer venvMutex.Unlock()
		return moduleCmd("pip", "install", "-e", ".")
	}

	if err = installPackage(); err != nil {
		t.Error(err)
		return
	}

	if err = moduleCmd("pytest", "."); err != nil {
		exitError, isExitError := err.(*exec.ExitError)
		if isExitError && exitError.ExitCode() == 5 {
			t.Logf("Could not find any pytest tests in %s", codeDir)
		} else {
			t.Error(err)
		}
		return
	}
}

func TestGenerateTypeNames(t *testing.T) {
	t.Parallel()

	test.TestTypeNameCodegen(t, "python", func(pkg *schema.Package) test.TypeNameGeneratorFunc {
		// Decode python-specific info
		err := pkg.ImportLanguages(map[string]schema.Language{"python": Importer})
		require.NoError(t, err)

		info, _ := pkg.Language["python"].(PackageInfo)

		modules, err := generateModuleContextMap("test", pkg, info, nil)
		require.NoError(t, err)

		root, ok := modules[""]
		require.True(t, ok)

		return func(t schema.Type) string {
			return root.typeString(t, typeStringOpts{})
		}
	}, filepath.FromSlash("../testing/test/testdata/"))
}

func TestEscapeDocString(t *testing.T) {
	t.Parallel()
	lines := []string{
		`Active directory email address. Example: xyz@contoso.com or Contoso\xyz`,
		`Triple quotes """ are all escaped`,
		`But just quotes " are not`,
		`This \N should be escaped`,
		`Here \\N slashes should be escaped but not N`,
	}
	source := strings.Join(lines, "\n")
	expected := `"""
Active directory email address. Example: xyz@contoso.com or Contoso\\xyz
Triple quotes \"\"\" are all escaped
But just quotes " are not
This \\N should be escaped
Here \\\\N slashes should be escaped but not N
"""
`
	w := &bytes.Buffer{}
	printComment(w, source, "")
	assert.Equal(t, expected, w.String())
}

// This test evaluates the calculateDeps function, which takes a list of
// dependencies, and generates a slice of order pairs, where the first
// item is the name of the dep and the second item is the version constraint.
func TestCalculateDeps(t *testing.T) {
	t.Parallel()
	type TestCase struct {
		// This is the input to the calculate deps function, a list of
		// deps provided in the schema.
		inputDeps map[string]string
		// This is the set of ordered pairs.
		expected [][2]string
		// calculateDeps can error if the Pulumi version provided is
		// invalid. This field is used to check that condition.
		expectedErr error
	}
	cases := []TestCase{{
		// Test 1: Give no explicit deps.
		inputDeps: map[string]string{},
		expected: [][2]string{
			// We expect three alphabetized deps,
			// with packaging and semver formatted differently from Pulumi.
			// Pulumi should not have a version.
			{"packaging>=24.0", ""},
			{"pulumi", ">=3.269.0,<4.0.0"},
			{"semver>=2.8.1"},
		},
	}, {
		// Test 2: If you only one dep, we expect Pulumi to have a narrower
		//         constraint than if you had provided no deps.
		inputDeps: map[string]string{
			"foobar": "7.10.8",
		},
		expected: [][2]string{
			{"foobar", "7.10.8"},
			{"packaging>=24.0", ""},
			{"pulumi", ">=3.269.0,<4.0.0"},
			{"semver>=2.8.1"},
		},
	}, {
		// Test 3: If you provide pulumi, we expect the constraint to
		// be respected.
		inputDeps: map[string]string{
			"pulumi": ">=3.0.0,<3.50.0",
		},
		expected: [][2]string{
			// We expect three alphabetized deps,
			// with packaging and semver formatted differently from Pulumi.
			{"packaging>=24.0", ""},
			{"pulumi", ">=3.0.0,<3.50.0"},
			{"semver>=2.8.1"},
		},
	}}

	for i, tc := range cases {
		name := fmt.Sprintf("CalculateDeps #%d", i+1)
		t.Run(name, func(tt *testing.T) {
			tt.Parallel()
			observedDeps, err := calculateDeps(false, tc.inputDeps)
			assert.Equal(tt, tc.expectedErr, err)
			for index := range observedDeps {
				observedDep := observedDeps[index]
				expectedDep := tc.expected[index]
				assert.ElementsMatch(tt, expectedDep, observedDep)
			}
		})
	}
}

// This function tests that setPythonRequires correctly sets the minimum
// Python version when generating pyproject metadata.
func TestPythonRequiresSuccessful(t *testing.T) {
	t.Parallel()
	expected := "3.1"
	pkg := schema.Package{
		Language: map[string]any{
			"python": PackageInfo{
				PythonRequires: expected,
			},
		},
	}
	schema := new(PyprojectSchema)
	schema.Project = new(Project)

	setPythonRequires(schema, &pkg)
	observed := *schema.Project.RequiresPython
	assert.Equal(t, expected, observed, "Expected version %s but observed version %s", expected, observed)
}

// This function tests that setPythonRequires correctly selects the default
// Python version when generating pyproject metadata.
func TestPythonRequiresNotProvided(t *testing.T) {
	t.Parallel()
	expected := defaultMinPythonVersion
	pkg := schema.Package{
		Language: map[string]any{
			"python": PackageInfo{
				// Don't set PythonRequires
			},
		},
	}
	schema := new(PyprojectSchema)
	schema.Project = new(Project)

	setPythonRequires(schema, &pkg)
	observed := *schema.Project.RequiresPython
	assert.Equal(t, expected, observed, "Expected version %s but observed version %s", expected, observed)
}

func TestSetupPyQuotesSchemaMetadata(t *testing.T) {
	t.Parallel()

	const script = `
import ast, json, sys
tree = ast.parse(open(sys.argv[1], encoding='utf-8').read())
setup = next(n.value for n in tree.body if isinstance(n, ast.Expr) and n.value.func.id == 'setup')
skip = ('version', 'long_description', 'packages')
out = {k.arg: ast.literal_eval(k.value) for k in setup.keywords if k.arg not in skip}
readme = next(n for n in tree.body if isinstance(n, ast.FunctionDef))
out['readme'] = ast.literal_eval(readme.body[0].handlers[0].body[0].value)
json.dump(out, sys.stdout)
`

	for _, value := range []string{
		`single'quote`,
		`double"quote`,
		`back\slash\'`,
		"new\nline\r'",
	} {
		t.Run(value, func(t *testing.T) {
			t.Parallel()

			pkg := &schema.Package{
				Name:        value,
				Description: value,
				Keywords:    []string{value, "kw"},
				Homepage:    value,
				Repository:  value,
				License:     value,
				Language: map[string]any{
					"python": PackageInfo{PythonRequires: value},
				},
			}
			setup, err := genPackageMetadata("test", pkg, value, map[string]string{value: value})
			require.NoError(t, err)

			path := filepath.Join(t.TempDir(), "setup.py")
			require.NoError(t, os.WriteFile(path, []byte(setup), 0o600))
			stdout, err := exec.Command("python3", "-c", script, path).Output()
			require.NoError(t, err, setup)

			var actual map[string]any
			require.NoError(t, json.Unmarshal(stdout, &actual))
			deps := actual["install_requires"].([]any)
			assert.Contains(t, deps, value+value)
			delete(actual, "install_requires")
			assert.Equal(t, map[string]any{
				"name":                          value,
				"python_requires":               value,
				"description":                   sanitizePackageDescription(value),
				"long_description_content_type": "text/markdown",
				"keywords":                      value + " kw",
				"url":                           value,
				"project_urls":                  map[string]any{"Repository": value},
				"license":                       value,
				"package_data":                  map[string]any{value: []any{"py.typed", "pulumi-plugin.json"}},
				"zip_safe":                      false,
				"readme":                        value + " Pulumi Package - Development Version",
			}, actual)
		})
	}
}
