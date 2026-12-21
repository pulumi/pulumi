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
	"net/url"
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

// Schema names must stay inside the string literals that hold them. If they do not, a package schema can add statements
// to the generated SDK.
func TestGeneratePackageQuotesSchemaNames(t *testing.T) {
	t.Parallel()

	// The script parses the generated files, but does not run them.
	const script = `
import ast, json, pathlib, sys
out = {}
def record(sink, node):
    out.setdefault(sink, set()).add(ast.literal_eval(node))
for path in pathlib.Path(sys.argv[1]).rglob('*.py'):
    if path.name == '_utilities.py':
        continue
    for node in ast.walk(ast.parse(path.read_text(encoding='utf-8'))):
        if isinstance(node, ast.Assign) and ast.unparse(node.targets[0]).startswith('__args__['):
            record('__args__', node.targets[0].slice)
        if not isinstance(node, ast.Call):
            continue
        func = ast.unparse(node.func)
        if func == 'pwned':
            sys.exit(f'{path}: the schema added a call')
        if func in ('__config__.get', 'pulumi.type_token', 'pulumi.runtime.call', 'pulumi.runtime.invoke',
                    'pulumi.runtime.invoke_output', '_utilities.call_plain') or func.endswith(').__init__'):
            record(func.split('(')[0], node.args[0])
        if func == 'pulumi.runtime.exists_resource':
            record(func, node.args[1])
        if func == '_utilities.register':
            for module in json.loads(ast.literal_eval(node.keywords[0].value)):
                for token in module['classes']:
                    out.setdefault(func, set()).add(token)
        for keyword in node.keywords:
            if func == 'pulumi.Alias':
                record(func, keyword.value)
            if keyword.arg in ('additional_secret_outputs', 'replace_on_changes'):
                for element in keyword.value.elts:
                    record(keyword.arg, element)
json.dump({sink: sorted(values) for sink, values in out.items()}, sys.stdout)
`

	for _, tt := range []struct{ name, value, modulePrefix string }{
		{"single quote", `a']=0;pwned();x['b`, `'`},
		{"double quote", `a"]);pwned();x(["b`, `"`},
		{"backslash", `a\`, `\`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			value := tt.value
			// The metaschema permits any non-digit as the first character of a token's module. The module format keeps
			// that character out of the Python module name.
			token := func(member string) string { return "evil:" + tt.modulePrefix + "/index:" + member }
			stringType := schema.TypeSpec{Type: "string"}
			object := schema.ObjectTypeSpec{
				Type:       "object",
				Properties: map[string]schema.PropertySpec{value: {TypeSpec: stringType}},
			}
			methodInputs := schema.ObjectTypeSpec{
				Type: "object",
				Properties: map[string]schema.PropertySpec{
					"__self__": {TypeSpec: schema.TypeSpec{Ref: "#/resources/" + url.PathEscape(token("Component"))}},
					value:      {TypeSpec: stringType},
				},
			}
			spec := schema.PackageSpec{
				Name:    "evil",
				Version: "1.0.0",
				Meta:    &schema.MetadataSpec{ModuleFormat: "[^/]*/(.*)"},
				Config:  schema.ConfigSpec{Variables: object.Properties},
				Types: map[string]schema.ComplexTypeSpec{
					token("Enum"): {
						ObjectTypeSpec: schema.ObjectTypeSpec{Type: "string"},
						Enum:           []schema.EnumValueSpec{{Name: "A", Value: "a"}},
					},
				},
				Resources: map[string]schema.ResourceSpec{
					token("Resource"): {
						ObjectTypeSpec: schema.ObjectTypeSpec{
							Properties: map[string]schema.PropertySpec{
								value: {TypeSpec: stringType, Secret: true, ReplaceOnChanges: true},
							},
						},
						InputProperties: object.Properties,
						Aliases:         []schema.AliasSpec{{Type: value}},
					},
					token("Component"): {
						IsComponent: true,
						Methods: map[string]string{
							"none":   token("Component/none"),
							"object": token("Component/object"),
							"plain":  token("Component/plain"),
						},
					},
				},
				Functions: map[string]schema.FunctionSpec{
					token("function"):       {Inputs: &object, Outputs: &object},
					token("Component/none"): {Inputs: &methodInputs},
					token("Component/object"): {
						Inputs: &methodInputs, Outputs: &object,
					},
					token("Component/plain"): {
						Inputs: &methodInputs,
						ReturnType: &schema.ReturnTypeSpec{
							TypeSpec: &schema.TypeSpec{Type: "string", Plain: true},
						},
					},
				},
			}

			pkg, diags, err := schema.BindSpec(spec, schema.NewNullLoader(), schema.ValidationOptions{})
			require.NoError(t, err)
			require.False(t, diags.HasErrors(), diags)
			files, err := GeneratePackage("test", pkg, nil, nil, nil)
			require.NoError(t, err)

			dir := t.TempDir()
			for name, contents := range files {
				path := filepath.Join(dir, name)
				require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
				require.NoError(t, os.WriteFile(path, contents, 0o600))
			}
			cmd := exec.Command("python3", "-c", script, dir)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			stdout, err := cmd.Output()
			require.NoError(t, err, stderr.String())

			var actual map[string][]string
			require.NoError(t, json.Unmarshal(stdout, &actual))
			assert.Equal(t, map[string][]string{
				"__args__":                       {"__self__", value},
				"__config__.get":                 {value},
				"_utilities.call_plain":          {token("Component/plain")},
				"_utilities.register":            {token("Component"), token("Resource")},
				"additional_secret_outputs":      {value},
				"pulumi.Alias":                   {value},
				"pulumi.runtime.call":            {token("Component/none"), token("Component/object")},
				"pulumi.runtime.exists_resource": {token("Resource")},
				"pulumi.runtime.invoke":          {token("function")},
				"pulumi.runtime.invoke_output":   {token("function")},
				"pulumi.type_token": {
					token("Component"), token("Enum"), token("Resource"), "pulumi:providers:evil",
				},
				"replace_on_changes": {value},
				"super":              {"evil", token("Component"), token("Resource")},
			}, actual)
		})
	}
}

func TestGeneratePackageRejectsIllegalMethodNames(t *testing.T) {
	t.Parallel()

	self := schema.PropertySpec{TypeSpec: schema.TypeSpec{Ref: "#/resources/evil:index:Component"}}
	stringProperty := schema.PropertySpec{TypeSpec: schema.TypeSpec{Type: "string"}}
	pkg, diags, err := schema.BindSpec(schema.PackageSpec{
		Name:    "evil",
		Version: "1.0.0",
		Resources: map[string]schema.ResourceSpec{
			"evil:index:Component": {
				IsComponent: true,
				Methods:     map[string]string{"x: pass; pwned()": "evil:index:Component/method"},
			},
		},
		Functions: map[string]schema.FunctionSpec{
			"evil:index:Component/method": {
				Inputs:  &schema.ObjectTypeSpec{Properties: map[string]schema.PropertySpec{"__self__": self}},
				Outputs: &schema.ObjectTypeSpec{Properties: map[string]schema.PropertySpec{"a": stringProperty}},
			},
		},
	}, schema.NewNullLoader(), schema.ValidationOptions{})
	require.NoError(t, err)
	require.False(t, diags.HasErrors(), diags)

	_, err = GeneratePackage("test", pkg, nil, nil, nil)
	require.EqualError(t, err,
		`method "x: pass; pwned()" of evil:index:Component/method does not give a legal Python class name`)
}
