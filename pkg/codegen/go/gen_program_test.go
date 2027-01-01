// Copyright 2020, Pulumi Corporation.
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

package gen

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mapset "github.com/deckarep/golang-set/v2"

	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"

	"github.com/hashicorp/hcl/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/model"
	"github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/model/format"
	"github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/syntax"
	"github.com/pulumi/pulumi/pkg/v3/codegen/pcl"
	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/pkg/v3/codegen/testing/utils"
	"github.com/zclconf/go-cty/cty"
)

var testdataPath = filepath.Join("..", "testing", "test", "testdata")

func TestCollectImports(t *testing.T) {
	t.Parallel()

	g := newTestGenerator(t, filepath.Join("transpiled_examples", "random-pp", "random.pp"))
	g.collectImports(g.program)

	groups := g.importer.ImportGroups()
	totalImports := 0
	for _, group := range groups {
		totalImports += len(group)
	}
	allImports := slice.Prealloc[string](totalImports)
	for _, group := range groups {
		allImports = append(allImports, group...)
	}

	assert.Equal(t, []string{
		`"github.com/pulumi/pulumi-random/sdk/v4/go/random"`,
	}, allImports)
}

func TestFileImporter(t *testing.T) {
	t.Parallel()

	// importCall is a single call to fileImporter.Import.
	type importCall struct {
		// Import path to import.
		importPath string

		// Name of the package at the import path.
		name string

		// Expected name used to refer to the imported package.
		want string
	}

	tests := []struct {
		desc string

		// List of Import method invocations made in-order.
		imports []importCall

		// List of import groups generated from the collective effect
		// of all import calls in this test case.
		wantGroups [][]string
	}{
		{desc: "no imports"},
		{
			desc: "single import/std",
			imports: []importCall{
				{importPath: "fmt", name: "fmt", want: "fmt"},
			},
			wantGroups: [][]string{
				{`"fmt"`},
			},
		},
		{
			desc: "single import/pulumi",
			imports: []importCall{
				{importPath: "github.com/pulumi/pulumi/sdk/v3/go/pulumi", name: "pulumi", want: "pulumi"},
			},
			wantGroups: [][]string{
				{`"github.com/pulumi/pulumi/sdk/v3/go/pulumi"`},
			},
		},
		{
			desc: "std and pulumi/no conflict",
			imports: []importCall{
				{importPath: "fmt", name: "fmt", want: "fmt"},
				{importPath: "github.com/pulumi/pulumi/sdk/v3/go/pulumi", name: "pulumi", want: "pulumi"},
			},
			wantGroups: [][]string{
				{`"fmt"`},
				{`"github.com/pulumi/pulumi/sdk/v3/go/pulumi"`},
			},
		},
		{
			desc: "std and pulumi many imports, no conflict",
			imports: []importCall{
				{importPath: "fmt", name: "fmt", want: "fmt"},
				{importPath: "github.com/pulumi/pulumi/sdk/v3/go/pulumi", name: "pulumi", want: "pulumi"},
				{importPath: "github.com/pulumi/pulumi/sdk/v3/go/pulumi/config", name: "config", want: "config"},
				{importPath: "encoding/json", name: "json", want: "json"},
				{importPath: "github.com/pulumi/pulumi-aws/sdk/v5/go/aws/s3", name: "s3", want: "s3"},
				{importPath: "io", name: "io", want: "io"},
				{importPath: "github.com/pulumi/pulumi-awsx/sdk/v5/go/awsx", name: "awsx", want: "awsx"},
			},
			wantGroups: [][]string{
				{
					`"encoding/json"`,
					`"fmt"`,
					`"io"`,
				},
				{
					`"github.com/pulumi/pulumi-aws/sdk/v5/go/aws/s3"`,
					`"github.com/pulumi/pulumi-awsx/sdk/v5/go/awsx"`,
					`"github.com/pulumi/pulumi/sdk/v3/go/pulumi"`,
					`"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"`,
				},
			},
		},
		{
			desc: "std and pulumi/conflict",
			imports: []importCall{
				{importPath: "encoding/json", name: "json", want: "json"},
				{
					// This doesn't actually exist yet,
					// but it's conceivable that it might.
					importPath: "github.com/pulumi/pulumi-std/sdk/go/std/encoding/json",
					name:       "json",
					want:       "encodingjson",
				},
			},
			wantGroups: [][]string{
				{`"encoding/json"`},
				{`encodingjson "github.com/pulumi/pulumi-std/sdk/go/std/encoding/json"`},
			},
		},
		{
			desc: "std and pulumi/conflict repeated",
			imports: []importCall{
				{importPath: "encoding/json", name: "json", want: "json"},
				{
					importPath: "github.com/pulumi/pulumi-std/sdk/go/std/encoding/json",
					name:       "json",
					want:       "encodingjson",
				},
				{importPath: "encoding/json/v2", name: "json", want: "jsonv2"},
				{
					importPath: "github.com/pulumi/pulumi-std/sdk/v2/go/std/encoding/json",
					name:       "json",
					want:       "json2",
				},
			},
			wantGroups: [][]string{
				{
					`"encoding/json"`,
					`jsonv2 "encoding/json/v2"`,
				},
				{
					`encodingjson "github.com/pulumi/pulumi-std/sdk/go/std/encoding/json"`,
					`json2 "github.com/pulumi/pulumi-std/sdk/v2/go/std/encoding/json"`,
				},
			},
		},
		{
			desc: "std and pulumi/conflict reverse",
			imports: []importCall{
				{
					// This doesn't actually exist yet,
					// but it's conceivable that it might.
					importPath: "github.com/pulumi/pulumi-std/sdk/go/std/encoding/json",
					name:       "json",
					want:       "json",
				},
				{importPath: "encoding/json", name: "json", want: "json2"},
			},
			wantGroups: [][]string{
				{`json2 "encoding/json"`},
				{`"github.com/pulumi/pulumi-std/sdk/go/std/encoding/json"`},
			},
		},
		{
			desc: "pulumi aws awsx conflict",
			imports: []importCall{
				{importPath: "github.com/pulumi/pulumi-aws/sdk/v5/go/aws/ecs", name: "ecs", want: "ecs"},
				{importPath: "github.com/pulumi/pulumi-awsx/sdk/go/awsx/ecs", name: "ecs", want: "awsxecs"},
			},
			wantGroups: [][]string{
				{
					`"github.com/pulumi/pulumi-aws/sdk/v5/go/aws/ecs"`,
					`awsxecs "github.com/pulumi/pulumi-awsx/sdk/go/awsx/ecs"`,
				},
			},
		},
		{
			desc: "basename mismatch/std",
			imports: []importCall{
				{importPath: "math/rand/v2", name: "rand", want: "rand"},
			},
			wantGroups: [][]string{
				{`rand "math/rand/v2"`},
			},
		},
		{
			desc: "basename mismatch/pulumi",
			imports: []importCall{
				{importPath: "github.com/pulumi/pulumi-kubernetes/sdk/v3/go/kubernetes/core/v1", name: "corev1", want: "corev1"},
			},
			wantGroups: [][]string{
				{`corev1 "github.com/pulumi/pulumi-kubernetes/sdk/v3/go/kubernetes/core/v1"`},
			},
		},
		{
			desc: "basename mismatch/third party",
			imports: []importCall{
				{importPath: "gopkg.in/yaml.v3", name: "yaml", want: "yaml"},
			},
			wantGroups: [][]string{
				{`yaml "gopkg.in/yaml.v3"`},
			},
		},
		{
			desc: "already imported",
			imports: []importCall{
				{importPath: "example.com/foo/bar", name: "bar", want: "bar"},
				{importPath: "example.com/baz/bar", name: "bar", want: "bazbar"},

				// Reimport should get existing resolved names.
				{importPath: "example.com/foo/bar", name: "bar", want: "bar"},
				{importPath: "example.com/baz/bar", name: "bar", want: "bazbar"},
			},
			wantGroups: [][]string{
				{
					// Note:
					// Imports are sorted by import path,
					// not the order they were imported.
					`bazbar "example.com/baz/bar"`,
					`"example.com/foo/bar"`,
				},
			},
		},
		{
			desc: "many conflicts",
			imports: []importCall{
				{importPath: "example.com/foo/bar", name: "bar", want: "bar"},
				{importPath: "example.com/baz/bar", name: "bar", want: "bazbar"},
				{importPath: "example.com/qux/bar", name: "bar", want: "quxbar"},
				{importPath: "example.com/quux/bar", name: "bar", want: "quuxbar"},
			},
			wantGroups: [][]string{
				{
					// Note:
					// Imports are sorted by import path,
					// not the order they were imported.
					`bazbar "example.com/baz/bar"`,
					`"example.com/foo/bar"`,
					`quuxbar "example.com/quux/bar"`,
					`quxbar "example.com/qux/bar"`,
				},
			},
		},
		{
			desc: "conflict with special characters",
			imports: []importCall{
				{importPath: "example.com/foo/bar-go", name: "bar", want: "bar"},
				{importPath: "example.com/foo/bar.go", name: "bar", want: "foobargo"},
				{importPath: "example.com/bar", name: "bar", want: "bar2"}, // nothing to join with
				{importPath: "example.com/f-o-o/bar", name: "bar", want: "foobar"},
			},
			wantGroups: [][]string{
				{
					`bar2 "example.com/bar"`,
					`foobar "example.com/f-o-o/bar"`,
					`bar "example.com/foo/bar-go"`,
					`foobargo "example.com/foo/bar.go"`,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			t.Parallel()

			fimp := newFileImporter()
			for _, imp := range tt.imports {
				gotName := fimp.Import(imp.importPath, imp.name)
				assert.Equal(t, imp.want, gotName, "Import(%q, %q)", imp.importPath, imp.name)
			}

			assert.Equal(t, tt.wantGroups, fimp.ImportGroups())
		})
	}
}

func TestFileImporter_Reset(t *testing.T) {
	t.Parallel()

	fimp := newFileImporter()
	assert.Empty(t, fimp.ImportGroups())

	// Add imports.
	assert.Equal(t, "bar", fimp.Import("example.com/foo/bar", "bar"))
	assert.Equal(t, "bazbar", fimp.Import("example.com/baz/bar", "bar"))
	assert.NotEmpty(t, fimp.ImportGroups()) // sanity check

	// Reset and check that imports are gone.
	fimp.Reset()
	assert.Empty(t, fimp.ImportGroups())

	// Import again in reverse order.
	// Prior state shouldn't affect result.
	assert.Equal(t, "bar", fimp.Import("example.com/baz/bar", "bar"),
		"should not get alias after reset")
	assert.Equal(t, "foobar", fimp.Import("example.com/foo/bar", "bar"))
}

func TestToIdentifier(t *testing.T) {
	t.Parallel()

	tests := []struct {
		give string
		want string
		ok   bool
	}{
		{"foo", "foo", true},
		{"foo-bar", "foobar", true},
		{"foo_bar", "foo_bar", true},
		{"foo.bar", "foobar", true},
		{"foo/123", "foo123", true},
		{"foo.123/bar", "foo123bar", true},
		{"123", "", false},
		{"1/foo", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.give, func(t *testing.T) {
			t.Parallel()

			got, ok := toIdentifier(tt.give)
			require.Equal(t, tt.ok, ok)
			if ok {
				assert.Equal(t, tt.want, got)
			}
		})
	}
}

func TestSecondLastIndex(t *testing.T) {
	t.Parallel()

	tests := []struct {
		desc     string
		haystack string
		needle   string
		want     int
	}{
		{
			desc:     "empty",
			haystack: "",
			needle:   "foo",
			want:     -1,
		},
		{
			desc:     "no match",
			haystack: "foo",
			needle:   "bar",
			want:     -1,
		},
		{
			desc:     "one match",
			haystack: "a/b",
			needle:   "/",
			want:     -1,
		},
		{
			desc:     "two matches",
			haystack: "a/b/c",
			needle:   "/",
			want:     1,
		},
		{
			desc:     "three matches",
			haystack: "a/b/c/d",
			needle:   "/",
			want:     3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			t.Parallel()

			got := secondLastIndex(tt.haystack, tt.needle)
			assert.Equal(t, tt.want, got)
		})
	}
}

func newTestGenerator(t *testing.T, testFile string) *generator {
	path := filepath.Join(testdataPath, testFile)
	contents, err := os.ReadFile(path)
	require.NoErrorf(t, err, "could not read %v: %v", path, err)

	parser := syntax.NewParser()
	err = parser.ParseFile(bytes.NewReader(contents), filepath.Base(path))
	require.NoError(t, err, "could not read %v", path)
	require.False(t, parser.Diagnostics.HasErrors(), "failed to parse files: %v", parser.Diagnostics)

	program, diags, err := pcl.BindProgram(parser.Files, schema.NewPluginLoader(utils.NewContext(testdataPath)))
	require.NoError(t, err)
	require.False(t, diags.HasErrors(), "failed to bind program: %v", diags)

	g := &generator{
		program:             program,
		jsonTempSpiller:     &jsonSpiller{},
		ternaryTempSpiller:  &tempSpiller{},
		splatSpiller:        &splatSpiller{},
		forSpiller:          &forSpiller{},
		optionalSpiller:     &optionalSpiller{},
		inlineInvokeSpiller: &inlineInvokeSpiller{},
		callSpiller:         &callSpiller{},
		scopeTraversalRoots: mapset.NewSet[string](),
		arrayHelpers:        make(map[string]*promptToInputArrayHelper),
		importer:            newFileImporter(),
	}
	g.Formatter = format.NewFormatter(g)
	return g
}

func parseAndBindProgram(t *testing.T,
	text string,
	name string,
	options ...pcl.BindOption,
) (*pcl.Program, hcl.Diagnostics, error) {
	parser := syntax.NewParser()
	err := parser.ParseFile(strings.NewReader(text), name)
	require.NoError(t, err, "could not read %v", name)
	require.False(t, parser.Diagnostics.HasErrors(), "failed to parse files: %v", parser.Diagnostics)

	return pcl.BindProgram(parser.Files, schema.NewPluginLoader(utils.NewContext(testdataPath)), options...)
}

func TestPlainInvokeUsesPlainArgTypes(t *testing.T) {
	t.Parallel()

	source := `
policy = invoke("infra:index:getPolicyDocument", {
	statements = [{
		sid = "1"
	}]
})`

	program, diags, err := parseAndBindProgram(t, source, "plain_invoke.pp")
	require.NoError(t, err)
	require.False(t, diags.HasErrors())

	files, diags, err := GenerateProgram(program)
	require.NoError(t, err)
	require.False(t, diags.HasErrors())

	assert.Equal(t, `package main

import (
	"example.com/pulumi-infra/sdk/go/infra"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		_, err := infra.GetPolicyDocument(ctx, &infra.GetPolicyDocumentArgs{
			Statements: []infra.GetPolicyDocumentStatement{
				{
					Sid: pulumi.StringRef("1"),
				},
			},
		}, nil)
		if err != nil {
			return err
		}
		return nil
	})
}
`, string(files["main.go"]))
}

// List and map config values are read with GetObject/RequireObject, which decode the value into a variable
// of the config's type, as object config values already were. With a default, GetObject leaves the default in
// place when the key is not set.
func TestListAndMapConfig(t *testing.T) {
	t.Parallel()

	source := `
config "subnets" "list(string)" {
	default = ["a", "b"]
}
config "tags" "map(string)" {
	default = { team = "core" }
}
config "zones" "list(string)" {
}
config "limits" "map(int)" {
}
output "firstSubnet" {
	value = subnets[0]
}
output "tags" {
	value = tags
}
output "zones" {
	value = zones
}
output "limits" {
	value = limits
}`

	program, diags, err := parseAndBindProgram(t, source, "config.pp")
	require.NoError(t, err)
	require.False(t, diags.HasErrors(), "%v", diags)

	files, diags, err := GenerateProgram(program)
	require.NoError(t, err)
	require.False(t, diags.HasErrors(), "%v", diags)

	assert.Equal(t, `package main

import (
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		cfg := config.New(ctx, "")
		subnets := []string{
			"a",
			"b",
		}
		if err := cfg.GetObject("subnets", &subnets); err != nil {
			return err
		}
		tags := map[string]string{
			"team": "core",
		}
		if err := cfg.GetObject("tags", &tags); err != nil {
			return err
		}
		var zones []string
		cfg.RequireObject("zones", &zones)
		var limits map[string]int
		cfg.RequireObject("limits", &limits)
		ctx.Export("firstSubnet", pulumi.String(subnets[0]))
		ctx.Export("tags", pulumi.ToStringMap(tags))
		ctx.Export("zones", pulumi.ToStringArray(zones))
		ctx.Export("limits", pulumi.ToIntMap(limits))
		return nil
	})
}
`, string(files["main.go"]))
}

// A local object literal whose values are outputs must use the SDK's named map, which holds
// outputs and is itself an Input, the same way list literals use the named array.
func TestObjectLiteralOfOutputsUsesNamedMap(t *testing.T) {
	t.Parallel()

	source := `
resource "src" "random:index/randomString:RandomString" {
	length = 2
}
strMap = {
	a = src.result
}
strList = [src.result]
output "strs" {
	value = strMap
}
output "strl" {
	value = strList
}`

	program, diags, err := parseAndBindProgram(t, source, "object_literal_of_outputs.pp")
	require.NoError(t, err)
	require.False(t, diags.HasErrors())

	files, diags, err := GenerateProgram(program)
	require.NoError(t, err)
	require.False(t, diags.HasErrors())

	assert.Equal(t, `package main

import (
	"github.com/pulumi/pulumi-random/sdk/v4/go/random"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		src, err := random.NewRandomString(ctx, "src", &random.RandomStringArgs{
			Length: pulumi.Int(2),
		})
		if err != nil {
			return err
		}
		strMap := pulumi.StringMap{
			"a": src.Result,
		}
		strList := pulumi.StringArray{
			src.Result,
		}
		ctx.Export("strs", strMap)
		ctx.Export("strl", strList)
		return nil
	})
}
`, string(files["main.go"]))
}

func TestGenerateProjectDoesNotPanicWhenMissingVersion(t *testing.T) {
	t.Parallel()

	source := `
resource main "auto-deploy:index:AutoDeployer" {
    project = "example"
}`

	program, diags, err := parseAndBindProgram(t, source, "main.pp")

	require.NoError(t, err)
	require.False(t, diags.HasErrors())

	files, diags, err := GenerateProjectFiles(workspace.Project{}, program, nil)
	require.NotNil(t, files, "Files were generated")
	require.NoError(t, err)
	require.False(t, diags.HasErrors())
}

func TestDeferredOutputTypeParameter(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "string", deferredOutputTypeParameter(model.StringType))
	assert.Equal(t, "bool", deferredOutputTypeParameter(model.BoolType))
	assert.Equal(t, "int", deferredOutputTypeParameter(model.IntType))
	assert.Equal(t, "float64", deferredOutputTypeParameter(model.NumberType))
	assert.Equal(t, "[]string", deferredOutputTypeParameter(model.NewListType(model.StringType)))
	assert.Equal(t, "[]int", deferredOutputTypeParameter(model.NewListType(model.IntType)))
	assert.Equal(t, "[]bool", deferredOutputTypeParameter(model.NewListType(model.BoolType)))
	assert.Equal(t, "[]float64", deferredOutputTypeParameter(model.NewListType(model.NumberType)))
	assert.Equal(t, "map[string]string", deferredOutputTypeParameter(model.NewMapType(model.StringType)))
	assert.Equal(t, "map[string]int", deferredOutputTypeParameter(model.NewMapType(model.IntType)))
	assert.Equal(t, "map[string]bool", deferredOutputTypeParameter(model.NewMapType(model.BoolType)))
	assert.Equal(t, "map[string]float64", deferredOutputTypeParameter(model.NewMapType(model.NumberType)))
	assert.Equal(t, "map[string][]string", deferredOutputTypeParameter(
		model.NewMapType(model.NewListType(model.StringType))))
	assert.Equal(t, "interface{}", deferredOutputTypeParameter(model.DynamicType))
}

func TestDeferredOutputCastTypeParameter(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "pulumi.AnyOutput", deferredOutputCastTypeParameter(model.DynamicType))
	assert.Equal(t, "pulumi.StringOutput", deferredOutputCastTypeParameter(model.StringType))
	assert.Equal(t, "pulumi.BoolOutput", deferredOutputCastTypeParameter(model.BoolType))
	assert.Equal(t, "pulumi.IntOutput", deferredOutputCastTypeParameter(model.IntType))
	assert.Equal(t, "pulumi.Float64Output", deferredOutputCastTypeParameter(model.NumberType))
	assert.Equal(t, "pulumi.StringArrayOutput", deferredOutputCastTypeParameter(model.NewListType(model.StringType)))
	assert.Equal(t, "pulumi.IntArrayOutput", deferredOutputCastTypeParameter(model.NewListType(model.IntType)))
	assert.Equal(t, "pulumi.BoolArrayOutput", deferredOutputCastTypeParameter(model.NewListType(model.BoolType)))
	assert.Equal(t, "pulumi.Float64ArrayOutput", deferredOutputCastTypeParameter(model.NewListType(model.NumberType)))
	assert.Equal(t, "pulumi.ArrayOutput", deferredOutputCastTypeParameter(model.NewListType(model.DynamicType)))
	assert.Equal(t, "pulumi.StringMapOutput", deferredOutputCastTypeParameter(model.NewMapType(model.StringType)))
	assert.Equal(t, "pulumi.IntMapOutput", deferredOutputCastTypeParameter(model.NewMapType(model.IntType)))
	assert.Equal(t, "pulumi.BoolMapOutput", deferredOutputCastTypeParameter(model.NewMapType(model.BoolType)))
	assert.Equal(t, "pulumi.Float64MapOutput", deferredOutputCastTypeParameter(model.NewMapType(model.NumberType)))
	assert.Equal(t, "pulumi.MapOutput", deferredOutputCastTypeParameter(model.NewMapType(model.DynamicType)))
}

func TestReplacementTriggerInputConversion(t *testing.T) {
	t.Parallel()

	g := &generator{
		jsonTempSpiller:     &jsonSpiller{},
		ternaryTempSpiller:  &tempSpiller{},
		splatSpiller:        &splatSpiller{},
		forSpiller:          &forSpiller{},
		optionalSpiller:     &optionalSpiller{},
		inlineInvokeSpiller: &inlineInvokeSpiller{},
		callSpiller:         &callSpiller{},
		scopeTraversalRoots: mapset.NewSet[string](),
		arrayHelpers:        make(map[string]*promptToInputArrayHelper),
		importer:            newFileImporter(),
	}
	g.Formatter = format.NewFormatter(g)

	tests := []struct {
		name           string
		expr           model.Expression
		expectedOutput string
		description    string
	}{
		{
			name: "Input types",
			expr: &model.RelativeTraversalExpression{
				Source: &model.ScopeTraversalExpression{
					RootName:  "other",
					Traversal: hcl.Traversal{hcl.TraverseRoot{Name: "other"}},
					Parts:     []model.Traversable{&pcl.Resource{}},
				},
				Traversal: hcl.Traversal{hcl.TraverseAttr{Name: "value"}},
				Parts:     []model.Traversable{&model.OutputType{ElementType: model.StringType}},
			},
			expectedOutput: "pulumi.ReplacementTrigger(other.Value)",
			description:    "output values should not be wrapped",
		},
		{
			name: "Known types",
			expr: &model.LiteralValueExpression{
				Value: cty.StringVal("test"),
			},
			expectedOutput: "pulumi.ReplacementTrigger(pulumi.String(\"test\"))",
			description:    "string literals should be wrapped with pulumi.String",
		},
		{
			name: "Integer literals",
			expr: &model.LiteralValueExpression{
				Value: cty.NumberIntVal(42),
			},
			expectedOutput: "pulumi.ReplacementTrigger(pulumi.Int(42))",
			description:    "integer literals should be wrapped with pulumi.Int",
		},
		{
			name: "Number literals",
			expr: &model.LiteralValueExpression{
				Value: cty.NumberFloatVal(42.5),
			},
			expectedOutput: "pulumi.ReplacementTrigger(pulumi.Float64(42.5))",
			description:    "number literals should be wrapped with pulumi.Float64",
		},
		{
			name: "Bool literals",
			expr: &model.LiteralValueExpression{
				Value: cty.BoolVal(true),
			},
			expectedOutput: "pulumi.ReplacementTrigger(pulumi.Bool(true))",
			description:    "bool literals should be wrapped with pulumi.Bool",
		},
		{
			name: "Unknown argument type",
			expr: &model.ScopeTraversalExpression{
				RootName:  "dynamicVar",
				Traversal: hcl.Traversal{hcl.TraverseRoot{Name: "dynamicVar"}},
				Parts:     []model.Traversable{&model.Variable{Name: "dynamicVar", VariableType: model.DynamicType}},
			},
			expectedOutput: "pulumi.ReplacementTrigger(pulumi.Any(",
			description:    "dynamic types should be wrapped with pulumi.Any",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			block := &model.Block{
				Type: "options",
				Body: &model.Body{
					Items: []model.BodyItem{
						&model.Attribute{
							Name:  "ReplacementTrigger",
							Value: tt.expr,
						},
					},
				},
			}

			var buf bytes.Buffer

			g.genResourceOptions(&buf, block)
			assert.Contains(t, buf.String(), tt.expectedOutput)
		})
	}
}

// Logical names are arbitrary strings, so they must not be able to add code to the generated program.
func TestLogicalNamesAreEscaped(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	componentDir := filepath.Join(dir, "comp")
	require.NoError(t, os.Mkdir(componentDir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(componentDir, "main.pp"), []byte(`
config "in" "string" {
  __logicalName = "in\"; x {}"
  default = "d"
}
resource "single" "random:index/randomPet:RandomPet" {
  __logicalName = "s\"%d"
  prefix = in
}
resource "ranged" "random:index/randomPet:RandomPet" {
  __logicalName = "\"%d"
  options { range = 2 }
}
output "out" {
  __logicalName = "out\": evil(), \""
  value = "v"
}
`), 0o600))

	source := `
config "required" "string" {
  __logicalName = "a\"); panic(\"injected\"); _ = (\""
}
config "optional" "string" {
  __logicalName = "b\nc;\""
  default = "x"
}
component "c" "./comp" {
  __logicalName = "c\", evil(), \""
}
resource "ranged" "random:index/randomPet:RandomPet" {
  __logicalName = "r\", evil(), \"%d"
  options { range = 2 }
}
output "required" {
  __logicalName = "o\"x"
  value = required
}
output "optional" {
  value = optional
}
`

	program, diags, err := parseAndBindProgram(t, source, "main.pp",
		pcl.DirPath(dir), pcl.ComponentBinder(pcl.ComponentProgramBinderFromFileSystem()))
	require.NoError(t, err)
	require.False(t, diags.HasErrors(), "failed to bind program: %v", diags)

	files, diags, err := GenerateProgram(program)
	require.NoError(t, err)
	require.Empty(t, diags)

	assert.Equal(t, `package main

import (
	"fmt"

	"github.com/pulumi/pulumi-random/sdk/v4/go/random"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		cfg := config.New(ctx, "")
		required := cfg.Require("a\"); panic(\"injected\"); _ = (\"")
		optional := "x"
		if param := cfg.Get("b\nc;\""); param != "" {
			optional = param
		}
		_, err := NewComp(ctx, "c\", evil(), \"", nil)
		if err != nil {
			return err
		}
		var ranged []*random.RandomPet
		for index := 0; index < 2; index++ {
			key0 := index
			__res, err := random.NewRandomPet(ctx, fmt.Sprintf("r\", evil(), \"%%d-%v", key0), nil)
			if err != nil {
				return err
			}
			ranged = append(ranged, __res)
		}
		ctx.Export("o\"x", pulumi.String(required))
		ctx.Export("optional", pulumi.String(optional))
		return nil
	})
}
`, string(files["main.go"]))
	assert.Equal(t, `package main

import (
	"fmt"

	"github.com/pulumi/pulumi-random/sdk/v4/go/random"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type CompArgs struct {
	In___x___ pulumi.StringInput
}

type Comp struct {
	pulumi.ResourceState
	Out___evil_____ pulumi.AnyOutput
}

func NewComp(
	ctx *pulumi.Context,
	name string,
	args *CompArgs,
	opts ...pulumi.ResourceOption,
) (*Comp, error) {
	var componentResource Comp
	err := ctx.RegisterComponentResource("components:index:Comp", name, &componentResource, opts...)
	if err != nil {
		return nil, err
	}
	_, err = random.NewRandomPet(ctx, fmt.Sprintf("%s-s\"%%d", name), &random.RandomPetArgs{
		Prefix: args.In___x___,
	}, pulumi.Parent(&componentResource))
	if err != nil {
		return nil, err
	}
	var ranged []*random.RandomPet
	for index := 0; index < 2; index++ {
		key0 := index
		__res, err := random.NewRandomPet(ctx, fmt.Sprintf("%s-\"%%d-%v", name, key0), nil, pulumi.Parent(&componentResource))
		if err != nil {
			return nil, err
		}
		ranged = append(ranged, __res)
	}
	err = ctx.RegisterResourceOutputs(&componentResource, pulumi.Map{
		"out\": evil(), \"": pulumi.String("v"),
	})
	if err != nil {
		return nil, err
	}
	componentResource.Out___evil_____ = pulumi.Any(pulumi.String("v"))
	return &componentResource, nil
}
`, string(files["comp.go"]))
}
