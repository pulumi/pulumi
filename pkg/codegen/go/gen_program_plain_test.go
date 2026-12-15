// Copyright 2026, Pulumi Corporation.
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
	"context"
	"strings"
	"testing"

	"github.com/blang/semver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/syntax"
	"github.com/pulumi/pulumi/pkg/v3/codegen/pcl"
	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
)

type plainObjectLoader struct{ pkg *schema.Package }

func (l plainObjectLoader) LoadPackage(string, *semver.Version) (*schema.Package, error) {
	return l.pkg, nil
}

func (l plainObjectLoader) LoadPackageV2(context.Context, *schema.PackageDescriptor) (*schema.Package, error) {
	return l.pkg, nil
}

// The Go SDK types optional plain objects as pointers, and required, list and map element ones as values. Lenient
// binding makes every property optional, so it must not affect which form is emitted.
func TestPlainObjectLiterals(t *testing.T) {
	t.Parallel()

	ref := func(name string) schema.TypeSpec {
		return schema.TypeSpec{Ref: "#/types/repro:index:" + name, Plain: true}
	}
	prop := func(t schema.TypeSpec) schema.PropertySpec { return schema.PropertySpec{TypeSpec: t} }
	obj, inner := ref("Obj"), ref("Inner")
	inputs := map[string]schema.PropertySpec{
		"input": prop(schema.TypeSpec{Ref: obj.Ref}),
		"opt":   prop(obj),
		"req":   prop(obj),
		"list":  prop(schema.TypeSpec{Type: "array", Items: &obj, Plain: true}),
		"map":   prop(schema.TypeSpec{Type: "object", AdditionalProperties: &obj, Plain: true}),
	}

	pkg, diags, err := schema.BindSpec(schema.PackageSpec{
		Name:     "repro",
		Version:  "1.0.0",
		Language: map[string]schema.RawMessage{"go": schema.RawMessage(`{"importBasePath":"example.com/repro"}`)},
		Types: map[string]schema.ComplexTypeSpec{
			"repro:index:Inner": {ObjectTypeSpec: schema.ObjectTypeSpec{Type: "object"}},
			"repro:index:Obj": {ObjectTypeSpec: schema.ObjectTypeSpec{
				Type:       "object",
				Properties: map[string]schema.PropertySpec{"opt": prop(inner), "req": prop(inner)},
				Required:   []string{"req"},
			}},
		},
		Resources: map[string]schema.ResourceSpec{
			"repro:index:Res": {InputProperties: inputs, RequiredInputs: []string{"req"}},
		},
		Functions: map[string]schema.FunctionSpec{
			"repro:index:fn": {
				Inputs: &schema.ObjectTypeSpec{Type: "object", Properties: inputs, Required: []string{"req"}},
			},
		},
	}, plainObjectLoader{}, schema.ValidationOptions{})
	require.NoError(t, err)
	require.False(t, diags.HasErrors(), diags)

	args := `{
	input = { opt = {}, req = {} }
	opt = { opt = {}, req = {} }
	req = { opt = {}, req = {} }
	list = [{ opt = {}, req = {} }]
	map = { k = { opt = {}, req = {} } }
}`
	source := `resource res "repro:index:Res" ` + args + `
r = invoke("repro:index:fn", ` + args + `)`

	expected := `package main

import (
	"example.com/repro"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		_, err := repro.NewRes(ctx, "res", &repro.ResArgs{
			Input: &repro.ObjArgs{
				Opt: &repro.InnerArgs{},
				Req: repro.InnerArgs{},
			},
			Opt: &repro.ObjArgs{
				Opt: &repro.InnerArgs{},
				Req: repro.InnerArgs{},
			},
			Req: repro.ObjArgs{
				Opt: &repro.InnerArgs{},
				Req: repro.InnerArgs{},
			},
			List: []repro.ObjArgs{
				{
					Opt: &repro.InnerArgs{},
					Req: repro.InnerArgs{},
				},
			},
			Map: map[string]repro.ObjArgs{
				"k": repro.ObjArgs{
					Opt: &repro.InnerArgs{},
					Req: repro.InnerArgs{},
				},
			},
		})
		if err != nil {
			return err
		}
		_, err = repro.Fn(ctx, &repro.FnArgs{
			Input: &repro.Obj{
				Opt: &repro.Inner{},
				Req: repro.Inner{},
			},
			Opt: &repro.Obj{
				Opt: &repro.Inner{},
				Req: repro.Inner{},
			},
			Req: repro.Obj{
				Opt: &repro.Inner{},
				Req: repro.Inner{},
			},
			List: []repro.Obj{
				{
					Opt: &repro.Inner{},
					Req: repro.Inner{},
				},
			},
			Map: map[string]repro.Obj{
				"k": repro.Obj{
					Opt: &repro.Inner{},
					Req: repro.Inner{},
				},
			},
		}, nil)
		if err != nil {
			return err
		}
		return nil
	})
}
`

	for name, opts := range map[string][]pcl.BindOption{"strict": nil, "non-strict": pcl.NonStrictBindOptions()} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			parser := syntax.NewParser()
			require.NoError(t, parser.ParseFile(strings.NewReader(source), "main.pp"))
			require.False(t, parser.Diagnostics.HasErrors(), parser.Diagnostics)
			program, diags, err := pcl.BindProgram(parser.Files, plainObjectLoader{pkg}, opts...)
			require.NoError(t, err)
			require.False(t, diags.HasErrors(), diags)
			files, diags, err := GenerateProgram(program)
			require.NoError(t, err)
			require.False(t, diags.HasErrors(), diags)
			assert.Equal(t, expected, string(files["main.go"]))
		})
	}
}
