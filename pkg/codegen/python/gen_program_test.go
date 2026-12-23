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

package python

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/hashicorp/hcl/v2"

	"github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/model"
	"github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/model/format"
	"github.com/pulumi/pulumi/pkg/v3/codegen/pcl"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLengthOfOutput(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		argType  model.Type
		expected string
	}{
		{
			name:     "output",
			argType:  model.NewOutputType(model.NewListType(model.StringType)),
			expected: "values.apply(lambda value: len(value))",
		},
		{
			name:     "list of outputs",
			argType:  model.NewListType(model.NewOutputType(model.StringType)),
			expected: "pulumi.Output.from_input(values).apply(lambda value: len(value))",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			values := model.VariableReference(&model.Variable{
				Name:         "values",
				VariableType: tt.argType,
			})
			expr := &model.FunctionCallExpression{
				Name: "length",
				Signature: model.StaticFunctionSignature{
					Parameters: []model.Parameter{{Name: "value", Type: values.Type()}},
					ReturnType: model.NewOutputType(model.IntType),
				},
				Args: []model.Expression{values},
			}

			g := &generator{}
			g.Formatter = format.NewFormatter(g)
			var result bytes.Buffer
			g.GenFunctionCallExpression(&result, expr)

			assert.Equal(t, tt.expected, result.String())
		})
	}
}

func TestRewriteApplyLambdaBody(t *testing.T) {
	t.Parallel()

	for _, multiple := range []bool{false, true} {
		for _, property := range []bool{false, true} {
			t.Run(fmt.Sprintf("multiple=%v/property=%v", multiple, property), func(t *testing.T) {
				t.Parallel()
				parameter := &model.Variable{Name: "value", VariableType: model.DynamicType}
				body := model.VariableReference(parameter)
				if property {
					body.Traversal = append(body.Traversal, hcl.TraverseAttr{Name: "results"})
					require.Empty(t, body.Typecheck(false))
				}
				lambda := &model.AnonymousFunctionExpression{
					Parameters: []*model.Variable{parameter},
					Body:       body,
				}
				if multiple {
					lambda.Parameters = append(lambda.Parameters, &model.Variable{Name: "other", VariableType: model.DynamicType})
				}
				g := &generator{}
				g.Formatter = format.NewFormatter(g)
				var result bytes.Buffer
				g.Fgenf(&result, "%.v", rewriteApplyLambdaBody(lambda, "resolved_outputs"))
				expected := "resolved_outputs"
				if multiple {
					expected += "['value']"
				}
				if property {
					expected += ".results"
				}
				assert.Equal(t, expected, result.String())

				// A different binding with the same name must remain untouched.
				other := model.VariableReference(&model.Variable{Name: "value", VariableType: model.DynamicType})
				lambda.Body = other
				assert.Same(t, other, rewriteApplyLambdaBody(lambda, "resolved_outputs"))
			})
		}
	}
}

func TestApplyLambdaCapturesRangeValue(t *testing.T) {
	t.Parallel()

	rangeVariable := &model.Variable{Name: "range", VariableType: model.DynamicType}
	valueParameter := &model.Variable{Name: "value", VariableType: model.DynamicType}
	expr := &model.AnonymousFunctionExpression{
		Signature: model.StaticFunctionSignature{
			Parameters: []model.Parameter{{Name: "value", Type: model.DynamicType}},
			ReturnType: model.DynamicType,
		},
		Parameters: []*model.Variable{valueParameter},
		Body:       model.VariableReference(rangeVariable),
	}

	g := &generator{rangeVariable: "routes_range"}
	g.Formatter = format.NewFormatter(g)
	var result bytes.Buffer
	g.GenAnonymousFunctionExpression(&result, expr)

	assert.Equal(t, "lambda value, _routes_range=routes_range: _routes_range", result.String())
	assert.Equal(t, "routes_range", g.rangeVariable)
}

func TestComponentInputElementTypeUsesQualifiedBuiltins(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "_builtins.float", componentInputElementType(model.NumberType))
	assert.Equal(t, "list[_builtins.float]", componentInputElementType(&model.ListType{ElementType: model.NumberType}))
}

func TestFunctionInvokeBindsArgumentObjectType(t *testing.T) {
	t.Parallel()

	const source = `zones = invoke("infra:index:getZones", {})`

	program, diags := parseAndBindProgram(t, source, "bind_func_invoke_args.pp")
	contract.Ignore(diags)

	g, err := newGenerator(program)
	require.NoError(t, err)

	for _, n := range g.program.Nodes {
		if zones, ok := n.(*pcl.LocalVariable); ok && zones.Name() == "zones" {
			value := zones.Definition.Value
			funcCall, ok := value.(*model.FunctionCallExpression)
			assert.True(t, ok, "value of local variable is a function call")
			assert.Equal(t, "invoke", funcCall.Name)
			argsObject, ok := funcCall.Args[1].(*model.ObjectConsExpression)
			assert.True(t, ok, "second argument is an object expression")
			argsObjectType, ok := argsObject.Type().(*model.ObjectType)
			assert.True(t, ok, "args object has an object type")
			assert.NotEmptyf(t, argsObjectType.Annotations, "Object type should be annotated with a schema type")
			break
		}
	}
}

func TestInvokeLiftsListArgumentsWithOutputs(t *testing.T) {
	t.Parallel()

	const source = `resource vpc "infra:index:Vpc" {}

ami = invoke("infra:index:getAmi", {
	"filters" = [{ name = "vpc", values = [vpc.id] }]
	owners = ["self"]
})`

	program, diags := parseAndBindProgram(t, source, "invoke_list_outputs.pp")
	require.Empty(t, diags)

	files, diags, err := GenerateProgram(program)
	require.NoError(t, err)
	require.Empty(t, diags)

	assert.Equal(t, `import pulumi
import pulumi_infra as infra

vpc = infra.Vpc("vpc")
ami = infra.get_ami_output(filters=vpc.id.apply(lambda id: [infra.GetAmiFilter(
        name="vpc",
        values=[id],
    )]),
    owners=["self"])
`, string(files["__main__.py"]))
}
