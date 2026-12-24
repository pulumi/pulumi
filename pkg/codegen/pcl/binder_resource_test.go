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

package pcl

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/blang/semver"
	"github.com/hashicorp/hcl/v2"
	"github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/model"
	"github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/syntax"
	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/stretchr/testify/require"
	"github.com/zclconf/go-cty/cty"
)

func TestBindResourceOptions(t *testing.T) {
	t.Parallel()

	fooPkg := schema.Package{
		Name: "foo",
		Provider: &schema.Resource{
			Token: "foo:index:Foo",
			InputProperties: []*schema.Property{
				{Name: "property", Type: schema.StringType},
				{Name: "inputOnly", Type: &schema.OptionalType{ElementType: schema.StringType}},
				{Name: "shared", Type: &schema.OptionalType{ElementType: schema.StringType}},
			},
			Properties: []*schema.Property{
				{Name: "property", Type: schema.StringType},
				{Name: "outputOnly", Type: schema.StringType},
				{Name: "shared", Type: &schema.MapType{ElementType: schema.StringType}},
			},
		},
		Resources: []*schema.Resource{
			{
				Token: "foo:index:Foo",
				InputProperties: []*schema.Property{
					{Name: "property", Type: schema.StringType},
					{Name: "inputOnly", Type: &schema.OptionalType{ElementType: schema.StringType}},
					{Name: "shared", Type: &schema.OptionalType{ElementType: schema.StringType}},
				},
				Properties: []*schema.Property{
					{Name: "property", Type: schema.StringType},
					{Name: "outputOnly", Type: schema.StringType},
					{Name: "shared", Type: &schema.MapType{ElementType: schema.StringType}},
				},
			},
		},
	}

	tests := []struct {
		name string // ResourceOptions field name
		src  string // line in options block
		want cty.Value
	}{
		{
			name: "Range",
			src:  "range = 42",
			want: cty.NumberIntVal(42),
		},
		{
			name: "Protect",
			src:  "protect = true",
			want: cty.True,
		},
		{
			name: "RetainOnDelete",
			src:  "retainOnDelete = true",
			want: cty.True,
		},
		{
			name: "Version",
			src:  `version = "1.2.3"`,
			want: cty.StringVal("1.2.3"),
		},
		{
			name: "PluginDownloadURL",
			src:  `pluginDownloadURL = "https://example.com/whatever"`,
			want: cty.StringVal("https://example.com/whatever"),
		},
		{
			name: "ImportID",
			src:  `import = "abc123"`,
			want: cty.StringVal("abc123"),
		},
		{
			name: "IgnoreChanges",
			src:  `ignoreChanges = [property]`,
			want: cty.TupleVal([]cty.Value{cty.StringVal("property")}),
		},
		{
			name: "HideDiffs",
			src:  `hideDiffs = [property, inputOnly, outputOnly, shared.key]`,
			want: cty.TupleVal([]cty.Value{
				cty.StringVal("property"),
				cty.StringVal("inputOnly"),
				cty.StringVal("outputOnly"),
				cty.StringVal("shared.key"),
			}),
		},
		{
			name: "DeletedWith",
			src:  `deletedWith = "abc123"`,
			want: cty.StringVal("abc123"),
		},
		{
			name: "AdditionalSecretOutputs",
			src:  `additionalSecretOutputs = [property]`,
			want: cty.TupleVal([]cty.Value{cty.StringVal("property")}),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var sb strings.Builder
			fmt.Fprintln(&sb, `resource foo "foo:index:Foo" {`)
			fmt.Fprintln(&sb, "	property = \"42\"")
			fmt.Fprintln(&sb, "	options {")
			fmt.Fprintln(&sb, "		"+tt.src)
			fmt.Fprintln(&sb, "	}")
			fmt.Fprintln(&sb, `}`)
			src := sb.String()
			defer func() {
				// If the test fails, print the source code
				// for easier debugging.
				if t.Failed() {
					t.Logf("source:\n%s", src)
				}
			}()

			parser := syntax.NewParser()
			require.NoError(t,
				parser.ParseFile(strings.NewReader(src), "test.pcl"),
				"parse failed")

			prog, diag, err := BindProgram(parser.Files, &stubSchemaLoader{
				Package: &fooPkg,
			})
			require.NoError(t, err, "bind failed")
			require.Empty(t, diag, "bind failed")

			require.Len(t, prog.Nodes, 1, "expected one node")
			require.IsType(t, &Resource{}, prog.Nodes[0], "expected a resource")
			res := prog.Nodes[0].(*Resource)

			expr := reflect.ValueOf(res.Options).Elem().
				FieldByName(tt.name).Interface().(model.Expression)

			v, diag := expr.Evaluate(&hcl.EvalContext{})
			require.Empty(t, diag, "evaluation failed")

			// We can't use assert.Equal here.
			// cty.Value internals can differ, but still be equal.
			if !v.RawEquals(tt.want) {
				t.Errorf("unexpected value: %#v != %#v", tt.want, v)
			}
		})
	}
}

func TestBindResourceProgram(t *testing.T) {
	t.Parallel()

	fooPkg := schema.Package{
		Name: "foo",
		Provider: &schema.Resource{
			Token: "foo:index:Foo",
			InputProperties: []*schema.Property{
				{Name: "property", Type: schema.StringType},
			},
			Properties: []*schema.Property{
				{Name: "property", Type: schema.StringType},
			},
		},
		Resources: []*schema.Resource{
			{
				Token: "foo:index:Foo",
				InputProperties: []*schema.Property{
					{Name: "property", Type: schema.StringType},
				},
				Properties: []*schema.Property{
					{Name: "property", Type: schema.StringType},
				},
			},
		},
	}

	parser := syntax.NewParser()
	require.NoError(t, parser.ParseFile(strings.NewReader(`
property = external.value
options {
	range = 2
	protect = true
}
`), "snippet.pcl"))
	require.False(t, parser.Diagnostics.HasErrors())

	program, diags, err := BindResourceProgram(
		t.Context(),
		parser.Files[0],
		"example",
		"foo:index:Foo",
		&stubSchemaLoader{Package: &fooPkg},
		ExtraScopeVariables(map[string]*model.Variable{
			"external": {Name: "external", VariableType: model.DynamicType},
		}),
	)
	require.NoError(t, err)
	require.False(t, diags.HasErrors())
	require.Len(t, program.Nodes, 1)

	res, ok := program.Nodes[0].(*Resource)
	require.True(t, ok)
	require.Equal(t, "example", res.Name())
	token, _ := res.GetToken()
	require.Equal(t, "foo::Foo", token)
	require.Len(t, res.Inputs, 1)
	require.NotNil(t, res.Options)

	rangeValue, rangeDiags := res.Options.Range.Evaluate(&hcl.EvalContext{})
	require.False(t, rangeDiags.HasErrors())
	require.True(t, rangeValue.RawEquals(cty.NumberIntVal(2)))

	protectValue, protectDiags := res.Options.Protect.Evaluate(&hcl.EvalContext{})
	require.False(t, protectDiags.HasErrors())
	require.True(t, protectValue.RawEquals(cty.True))
}

func TestBindReadResourceOptions(t *testing.T) {
	t.Parallel()

	fooPkg := schema.Package{
		Name: "foo",
		Provider: &schema.Resource{
			Token: "foo:index:Foo",
			InputProperties: []*schema.Property{
				{Name: "property", Type: schema.StringType},
			},
			Properties: []*schema.Property{
				{Name: "property", Type: schema.StringType},
			},
		},
		Resources: []*schema.Resource{
			{
				Token: "foo:index:Foo",
				InputProperties: []*schema.Property{
					{Name: "property", Type: schema.StringType},
				},
				Properties: []*schema.Property{
					{Name: "property", Type: schema.StringType},
				},
			},
		},
	}

	tests := []struct {
		name string // ResourceOptions field name
		src  string // line in options block
		want cty.Value
	}{
		{
			name: "Protect",
			src:  "protect = true",
			want: cty.True,
		},
		{
			name: "RetainOnDelete",
			src:  "retainOnDelete = true",
			want: cty.True,
		},
		{
			name: "ImportID",
			src:  `import = "abc123"`,
			want: cty.StringVal("abc123"),
		},
		{
			name: "CustomTimeouts",
			src:  `customTimeouts = { create = "5m" }`,
			want: cty.ObjectVal(map[string]cty.Value{
				"create": cty.StringVal("5m"),
			}),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var sb strings.Builder
			fmt.Fprintln(&sb, `read foo "foo:index:Foo" {`)
			fmt.Fprintln(&sb, `	id = "42"`)
			fmt.Fprintln(&sb, "	options {")
			fmt.Fprintln(&sb, "		"+tt.src)
			fmt.Fprintln(&sb, "	}")
			fmt.Fprintln(&sb, `}`)
			src := sb.String()
			defer func() {
				if t.Failed() {
					t.Logf("source:\n%s", src)
				}
			}()

			parser := syntax.NewParser()
			require.NoError(t,
				parser.ParseFile(strings.NewReader(src), "test.pcl"),
				"parse failed")

			prog, diag, err := BindProgram(parser.Files, &stubSchemaLoader{
				Package: &fooPkg,
			})
			require.NoError(t, err, "bind failed")
			require.Empty(t, diag, "bind failed")

			require.Len(t, prog.Nodes, 1, "expected one node")
			require.IsType(t, &ReadResource{}, prog.Nodes[0], "expected a read resource")
			res := prog.Nodes[0].(*ReadResource)

			expr := reflect.ValueOf(res.Options).Elem().
				FieldByName(tt.name).Interface().(model.Expression)

			v, diag := expr.Evaluate(&hcl.EvalContext{})
			require.Empty(t, diag, "evaluation failed")

			if !v.RawEquals(tt.want) {
				t.Errorf("unexpected value: %#v != %#v", tt.want, v)
			}
		})
	}
}

func TestBindReadComponentResourceFails(t *testing.T) {
	t.Parallel()

	fooPkgSpec := schema.PackageSpec{
		Name:    "foo",
		Version: "1.0.0",
		Provider: &schema.ResourceSpec{
			ObjectTypeSpec: schema.ObjectTypeSpec{
				Type: "object",
			},
		},
		Resources: map[string]schema.ResourceSpec{
			"foo:index:Component": {
				IsComponent: true,
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"id": {TypeSpec: schema.TypeSpec{Type: "string"}},
					},
				},
				StateInputs: &schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"lookup": {TypeSpec: schema.TypeSpec{Type: "string"}},
					},
				},
			},
		},
	}
	fooPkg, diags, err := schema.BindSpec(fooPkgSpec, schema.NewNullLoader(), schema.ValidationOptions{})
	require.NoError(t, err)
	require.False(t, diags.HasErrors())

	src := `read comp "foo:index:Component" {
	id = "existing-id"
	lookup = "existing-key"
}`

	parser := syntax.NewParser()
	require.NoError(t,
		parser.ParseFile(strings.NewReader(src), "test.pcl"),
		"parse failed")

	prog, diags, err := BindProgram(parser.Files, &stubSchemaLoader{
		Package: fooPkg,
	})
	require.Error(t, err, "bind should fail") //nolint:forbidigo // pre-existing
	require.True(t, diags.HasErrors(), "expected bind diagnostics")
	require.Nil(t, prog)
	require.Contains(t, diags.Error(), "component resources cannot be read")
	require.Contains(t, diags.Error(), "Component")
}

func TestBindResourceIgnoreChangesNameCollision(t *testing.T) {
	t.Parallel()

	pkgSpec := schema.PackageSpec{
		Name:    "foo",
		Version: "1.0.0",
		Provider: &schema.ResourceSpec{
			ObjectTypeSpec: schema.ObjectTypeSpec{Type: "object"},
		},
		Resources: map[string]schema.ResourceSpec{
			"foo:index:Foo": {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"property": {TypeSpec: schema.TypeSpec{Type: "string"}},
					},
					Required: []string{"property"},
				},
				InputProperties: map[string]schema.PropertySpec{
					"property": {TypeSpec: schema.TypeSpec{Type: "string"}},
				},
				RequiredInputs: []string{"property"},
			},
			// Input named "ignoreChanges" so the user-attribute subtest can
			// exercise the top-level case where the name collides.
			"foo:index:Bar": {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"ignoreChanges": {TypeSpec: schema.TypeSpec{Type: "string"}},
					},
					Required: []string{"ignoreChanges"},
				},
				InputProperties: map[string]schema.PropertySpec{
					"ignoreChanges": {TypeSpec: schema.TypeSpec{Type: "string"}},
				},
				RequiredInputs: []string{"ignoreChanges"},
			},
		},
	}
	pkg, diags, err := schema.BindSpec(pkgSpec, schema.NewNullLoader(), schema.ValidationOptions{})
	require.NoError(t, err, "BindSpec failed")
	require.False(t, diags.HasErrors(), "BindSpec diagnostics: %v", diags.Error())

	tests := []struct {
		name     string
		src      string
		subject  string
		wantDeps []string
	}{
		{
			name: "ignoreChanges entry shadows the resource's own name",
			src: `
resource property "foo:index:Foo" {
	property = "p"
	options {
		ignoreChanges = [property]
	}
}`,
			subject: "property",
		},
		{
			name: "ignoreChanges entry shadows a sibling resource's name",
			src: `
resource property "foo:index:Foo" {
	property = "s"
}
resource other "foo:index:Foo" {
	property = "p"
	options {
		ignoreChanges = [property]
	}
}`,
			subject: "other",
		},
		{
			name: "all four shadowing attributes are suppressed",
			src: `
resource property "foo:index:Foo" {
	property = "p"
	options {
		ignoreChanges           = [property]
		hideDiffs               = [property]
		replaceOnChanges        = [property]
		additionalSecretOutputs = [property]
	}
}`,
			subject: "property",
		},
		{
			// Top-level "ignoreChanges" is a user property, not the options
			// attribute, so its references must still resolve at root scope.
			name: "user attribute named ignoreChanges still tracks deps",
			src: `
target = "t"
resource bar "foo:index:Bar" {
	ignoreChanges = target
}`,
			subject:  "bar",
			wantDeps: []string{"target"},
		},
		{
			// Guards against an over-broad fix that would suppress every
			// options-block lookup; dependsOn is not a property-name attribute.
			name: "options.dependsOn still registers root references",
			src: `
resource target "foo:index:Foo" {
	property = "t"
}
resource property "foo:index:Foo" {
	property = "p"
	options {
		dependsOn     = [target]
		ignoreChanges = [property]
	}
}`,
			subject:  "property",
			wantDeps: []string{"target"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			defer func() {
				if t.Failed() {
					t.Logf("source:\n%s", tt.src)
				}
			}()

			parser := syntax.NewParser()
			require.NoError(t,
				parser.ParseFile(strings.NewReader(tt.src), "test.pp"),
				"parse failed")

			prog, bindDiags, err := BindProgram(parser.Files, &stubSchemaLoader{
				Package: pkg,
			})
			require.NoError(t, err, "bind returned error")
			require.Falsef(t, bindDiags.HasErrors(), "bind diagnostics: %v", bindDiags.Error())
			require.NotNil(t, prog)

			var subject Node
			for _, n := range prog.Nodes {
				if n.Name() == tt.subject {
					subject = n
					break
				}
			}
			require.NotNilf(t, subject, "no node named %q in program", tt.subject)

			deps := subject.GetDependencies()
			gotDeps := make([]string, 0, len(deps))
			for _, d := range deps {
				gotDeps = append(gotDeps, d.Name())
			}
			require.ElementsMatch(t, tt.wantDeps, gotDeps,
				"unexpected dependency set for %q", subject.Name())
		})
	}
}

// TestBindResourceQuotedPropertyKeys ensures that nested object literals written with quoted keys
// are annotated with their schema types, just as they are with bare keys (pulumi/pulumi#15001).
func TestBindResourceQuotedPropertyKeys(t *testing.T) {
	t.Parallel()

	pkgSpec := schema.PackageSpec{
		Name:    "foo",
		Version: "1.0.0",
		Provider: &schema.ResourceSpec{
			ObjectTypeSpec: schema.ObjectTypeSpec{Type: "object"},
		},
		Types: map[string]schema.ComplexTypeSpec{
			"foo:index:Spec": {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"template": {TypeSpec: schema.TypeSpec{Type: "ref", Ref: "#/types/foo:index:Template"}},
					},
				},
			},
			"foo:index:Template": {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"name": {TypeSpec: schema.TypeSpec{Type: "string"}},
					},
				},
			},
		},
		Resources: map[string]schema.ResourceSpec{
			"foo:index:Foo": {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"spec": {TypeSpec: schema.TypeSpec{Type: "ref", Ref: "#/types/foo:index:Spec"}},
					},
				},
				InputProperties: map[string]schema.PropertySpec{
					"spec": {TypeSpec: schema.TypeSpec{Type: "ref", Ref: "#/types/foo:index:Spec"}},
				},
			},
		},
	}
	pkg, diags, err := schema.BindSpec(pkgSpec, schema.NewNullLoader(), schema.ValidationOptions{})
	require.NoError(t, err, "BindSpec failed")
	require.False(t, diags.HasErrors(), "BindSpec diagnostics: %v", diags.Error())

	src := `resource foo "foo:index:Foo" {
	spec = {
		"template" = {
			name = "first"
		}
	}
}`

	parser := syntax.NewParser()
	require.NoError(t,
		parser.ParseFile(strings.NewReader(src), "test.pp"),
		"parse failed")

	prog, bindDiags, err := BindProgram(parser.Files, &stubSchemaLoader{
		Package: pkg,
	})
	require.NoError(t, err, "bind returned error")
	require.Falsef(t, bindDiags.HasErrors(), "bind diagnostics: %v", bindDiags.Error())
	require.Len(t, prog.Nodes, 1, "expected one node")
	res := prog.Nodes[0].(*Resource)
	AnnotateResourceInputs(res)

	var spec *model.Attribute
	for _, attr := range res.Inputs {
		if attr.Name == "spec" {
			spec = attr
		}
	}
	require.NotNil(t, spec, "no spec attribute on the bound resource")

	requireAnnotatedWith := func(expr model.Expression, token string) {
		obj, ok := expr.(*model.ObjectConsExpression)
		require.Truef(t, ok, "expected an object literal, got %T", expr)
		schemaType, ok := GetSchemaForType(obj.Type())
		require.Truef(t, ok, "object literal has no schema type annotation")
		objType, ok := schemaType.(*schema.ObjectType)
		require.Truef(t, ok, "expected an object type annotation, got %T", schemaType)
		require.Equal(t, token, objType.Token)
	}

	requireAnnotatedWith(spec.Value, "foo:index:Spec")

	outer := spec.Value.(*model.ObjectConsExpression)
	require.Len(t, outer.Items, 1)
	requireAnnotatedWith(outer.Items[0].Value, "foo:index:Template")
}

type stubSchemaLoader struct {
	Package *schema.Package
}

var _ schema.Loader = (*stubSchemaLoader)(nil)

func (l *stubSchemaLoader) LoadPackage(pkg string, ver *semver.Version) (*schema.Package, error) {
	return l.Package, nil
}

func (l *stubSchemaLoader) LoadPackageV2(
	ctx context.Context, descriptor *schema.PackageDescriptor,
) (*schema.Package, error) {
	return l.Package, nil
}

func TestBindResourceIDAttribute(t *testing.T) {
	t.Parallel()

	pkgSpec := schema.PackageSpec{
		Name:    "foo",
		Version: "1.0.0",
		Provider: &schema.ResourceSpec{
			ObjectTypeSpec: schema.ObjectTypeSpec{Type: "object"},
		},
		Resources: map[string]schema.ResourceSpec{
			"foo:index:Custom": {
				ObjectTypeSpec: schema.ObjectTypeSpec{Type: "object"},
			},
			"foo:index:Component": {
				IsComponent:    true,
				ObjectTypeSpec: schema.ObjectTypeSpec{Type: "object"},
			},
			"foo:index:ComponentWithID": {
				IsComponent: true,
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"id": {TypeSpec: schema.TypeSpec{Type: "string"}},
					},
					Required: []string{"id"},
				},
			},
		},
	}
	pkg, diags, err := schema.BindSpec(pkgSpec, schema.NewNullLoader(), schema.ValidationOptions{})
	require.NoError(t, err)
	require.False(t, diags.HasErrors())

	bind := func(t *testing.T, token string) (*Program, hcl.Diagnostics, error) {
		src := fmt.Sprintf(`resource r %q {}
output out {
	value = r.id
}`, token)
		parser := syntax.NewParser()
		require.NoError(t, parser.ParseFile(strings.NewReader(src), "test.pcl"), "parse failed")
		return BindProgram(parser.Files, &stubSchemaLoader{Package: pkg})
	}

	t.Run("custom resource has an implicit id", func(t *testing.T) {
		t.Parallel()
		_, diags, err := bind(t, "foo:index:Custom")
		require.NoError(t, err)
		require.False(t, diags.HasErrors(), "unexpected diagnostics: %v", diags)
	})

	t.Run("component that declares an id output has id", func(t *testing.T) {
		t.Parallel()
		_, diags, err := bind(t, "foo:index:ComponentWithID")
		require.NoError(t, err)
		require.False(t, diags.HasErrors(), "unexpected diagnostics: %v", diags)
	})

	t.Run("component without an id output has no id", func(t *testing.T) {
		t.Parallel()
		_, diags, err := bind(t, "foo:index:Component")
		require.ErrorContains(t, err, "unknown property 'id' among [urn]")
		require.True(t, diags.HasErrors(), "expected bind diagnostics")
	})
}

func TestResolveUnionOfObjectsNonStringDiscriminator(t *testing.T) {
	t.Parallel()

	cat := &schema.ObjectType{Token: "pkg:index:Cat"}
	dog := &schema.ObjectType{Token: "pkg:index:Dog"}
	union := &schema.UnionType{
		ElementTypes:  []schema.Type{cat, dog},
		Discriminator: "kind",
		Mapping: map[string]string{
			"cat": "pkg:index:Cat",
			"dog": "pkg:index:Dog",
		},
	}

	object := func(key, value cty.Value) *model.ObjectConsExpression {
		return &model.ObjectConsExpression{
			Items: []model.ObjectConsItem{{
				Key:   &model.LiteralValueExpression{Value: key},
				Value: &model.LiteralValueExpression{Value: value},
			}},
		}
	}

	// A string discriminator still picks the matching object type.
	require.Equal(t, schema.Type(dog), resolveUnionOfObjects(object(cty.StringVal("kind"), cty.StringVal("dog")), union))

	// Values that are not strings can't select a type, so the union is left as is
	// instead of panicking with "not a string".
	for _, value := range []cty.Value{cty.False, cty.NumberIntVal(1), cty.NullVal(cty.String)} {
		require.Equal(t, schema.Type(union), resolveUnionOfObjects(object(cty.StringVal("kind"), value), union))
	}

	// A non-string key is skipped too.
	require.Equal(t, schema.Type(union), resolveUnionOfObjects(object(cty.NumberIntVal(1), cty.StringVal("dog")), union))
}

// TestNonStringKeysAndDiscriminators ensures that object keys and discriminator values that are not strings do
// not panic when a program is bound, annotated, and rewritten.
func TestNonStringKeysAndDiscriminators(t *testing.T) {
	t.Parallel()

	variant := func(kind string) schema.ComplexTypeSpec {
		return schema.ComplexTypeSpec{ObjectTypeSpec: schema.ObjectTypeSpec{
			Type: "object",
			Properties: map[string]schema.PropertySpec{
				"kind": {TypeSpec: schema.TypeSpec{Type: "string"}, Const: kind},
			},
			Required: []string{"kind"},
		}}
	}
	properties := map[string]schema.PropertySpec{
		"object": {TypeSpec: schema.TypeSpec{Ref: "#/types/foo:index:Cat"}},
		"union": {TypeSpec: schema.TypeSpec{
			OneOf: []schema.TypeSpec{
				{Ref: "#/types/foo:index:Cat"},
				{Ref: "#/types/foo:index:Dog"},
			},
			Discriminator: &schema.DiscriminatorSpec{
				PropertyName: "kind",
				Mapping: map[string]string{
					"cat": "#/types/foo:index:Cat",
					"dog": "#/types/foo:index:Dog",
				},
			},
		}},
	}
	pkg, diags, err := schema.BindSpec(schema.PackageSpec{
		Name:    "foo",
		Version: "1.0.0",
		Types: map[string]schema.ComplexTypeSpec{
			"foo:index:Cat": variant("cat"),
			"foo:index:Dog": variant("dog"),
		},
		Resources: map[string]schema.ResourceSpec{
			"foo:index:Foo": {
				ObjectTypeSpec:  schema.ObjectTypeSpec{Properties: properties},
				InputProperties: properties,
			},
		},
	}, schema.NewNullLoader(), schema.ValidationOptions{})
	require.NoError(t, err)
	require.False(t, diags.HasErrors(), "BindSpec diagnostics: %v", diags.Error())

	for _, property := range []string{"object", "union"} {
		for _, value := range []string{
			`{ 1 = "x" }`,
			`{ (true) = "x" }`,
			`{ "${1}" = "x" }`,
			`{ kind = 1 }`,
			`{ kind = "${1}" }`,
			`{ kind = null }`,
		} {
			t.Run(property+" "+value, func(t *testing.T) {
				t.Parallel()

				parser := syntax.NewParser()
				src := fmt.Sprintf("resource foo \"foo:index:Foo\" {\n\t%s = %s\n}", property, value)
				require.NoError(t, parser.ParseFile(strings.NewReader(src), "test.pp"))
				require.False(t, parser.Diagnostics.HasErrors(), "parse diagnostics: %v", parser.Diagnostics)

				prog, _, err := BindProgram(parser.Files, &stubSchemaLoader{Package: pkg}, NonStrictBindOptions()...)
				require.NoError(t, err)

				require.Len(t, prog.Nodes, 1)
				res := prog.Nodes[0].(*Resource)
				require.Len(t, res.Inputs, 1)
				require.NotPanics(t, func() { AnnotateResourceInputs(res) })

				inputType, diags := res.InputType.Traverse(hcl.TraverseAttr{Name: property})
				require.False(t, diags.HasErrors(), "traverse diagnostics: %v", diags)
				require.NotPanics(t, func() {
					_, _ = RewriteConversions(res.Inputs[0].Value, inputType.(model.Type))
				})
			})
		}
	}
}
