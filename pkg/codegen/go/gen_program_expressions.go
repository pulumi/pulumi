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
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/pulumi/pulumi/pkg/v3/codegen"
	"github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/model"
	"github.com/pulumi/pulumi/pkg/v3/codegen/pcl"
	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/zclconf/go-cty/cty"
)

const keywordRange = "range"

func (g *generator) GetPrecedence(expr model.Expression) int {
	// TODO: Current values copied from Node, update based on
	// https://golang.org/ref/spec
	switch expr := expr.(type) {
	case *model.ConditionalExpression:
		return 4
	case *model.BinaryOpExpression:
		switch expr.Operation {
		case hclsyntax.OpLogicalOr:
			return 5
		case hclsyntax.OpLogicalAnd:
			return 6
		case hclsyntax.OpEqual, hclsyntax.OpNotEqual:
			return 11
		case hclsyntax.OpGreaterThan, hclsyntax.OpGreaterThanOrEqual, hclsyntax.OpLessThan,
			hclsyntax.OpLessThanOrEqual:
			return 12
		case hclsyntax.OpAdd, hclsyntax.OpSubtract:
			return 14
		case hclsyntax.OpMultiply, hclsyntax.OpDivide, hclsyntax.OpModulo:
			return 15
		default:
			contract.Failf("unexpected binary expression %v", expr)
		}
	case *model.UnaryOpExpression:
		return 17
	case *model.FunctionCallExpression:
		switch expr.Name {
		default:
			return 20
		}
	case *model.ForExpression, *model.IndexExpression, *model.RelativeTraversalExpression, *model.SplatExpression,
		*model.TemplateJoinExpression:
		return 20
	case *model.AnonymousFunctionExpression, *model.LiteralValueExpression, *model.ObjectConsExpression,
		*model.ScopeTraversalExpression, *model.TemplateExpression, *model.TupleConsExpression:
		return 22
	default:
		contract.Failf("unexpected expression %v of type %T", expr, expr)
	}
	return 0
}

// GenAnonymousFunctionExpression generates code for an AnonymousFunctionExpression.
func (g *generator) GenAnonymousFunctionExpression(w io.Writer, expr *model.AnonymousFunctionExpression) {
	g.genAnonymousFunctionExpression(w, expr, nil, false)
}

func (g *generator) genAnonymousFunctionExpression(
	w io.Writer,
	expr *model.AnonymousFunctionExpression,
	bodyPreamble []string,
	inApply bool,
) {
	g.Fgenf(w, "func(")
	leadingSep := ""
	for _, param := range expr.Signature.Parameters {
		isInput := isInputty(param.Type)
		g.Fgenf(w, "%s%s %s", leadingSep, makeValidIdentifier(param.Name), g.argumentTypeName(param.Type, isInput))
		leadingSep = ", "
	}

	retType := expr.Signature.ReturnType
	if inApply {
		retType = model.ResolveOutputs(retType)
	}

	retTypeName := g.argumentTypeName(retType, false)
	g.Fgenf(w, ") (%s, error) {\n", retTypeName)

	for _, decl := range bodyPreamble {
		g.Fgenf(w, "%s\n", decl)
	}

	body, temps := g.lowerExpression(expr.Body, retType)
	g.genTempsMultiReturn(w, temps, retTypeName)

	// g.Fgenf(w, "return %v, nil", body)

	// fromBase64 special case
	if b, ok := body.(*model.FunctionCallExpression); ok && b.Name == fromBase64Fn {
		g.Fgenf(w, "value, _ := %v\n", b)
		g.Fgenf(w, "return pulumi.String(value), nil")
	} else if strings.HasPrefix(retTypeName, "pulumi") {
		g.Fgenf(w, "return %s(%v), nil", retTypeName, body)
	} else if strings.HasPrefix(retTypeName, "*") {
		// If body lands on an optional field of a schema-backed object type, the Go field is
		// already a pointer (e.g. `data.Boolean` is `*bool`). Returning `&body` would produce
		// `**T`. Just return body in that case.
		if g.bodyEndsInOptionalObjectField(body) {
			g.Fgenf(w, "return %v, nil", body)
		} else if g.exprIsAddressable(body) {
			g.Fgenf(w, "return &%v, nil", body)
		} else {
			g.Fgenf(w, "val := %v\nreturn &val, nil", body)
		}
	} else {
		g.Fgenf(w, "return %v, nil", body)
	}
	g.Fgenf(w, "\n}")
}

// bodyEndsInOptionalObjectField reports whether expr is a traversal whose last step
// is an attribute access on a schema-backed object type, where that attribute is
// declared optional. In the generated Go code such a field is already represented
// as a pointer (the Go SDK declares optional fields as *T), so wrapping with `&`
// would produce `**T`. Note: this is stricter than checking PCL optionality of the
// whole expression, because operations like array indexing on an output also lift
// types to optional in PCL while the generated Go expression remains a value, not
// a pointer.
func (g *generator) bodyEndsInOptionalObjectField(expr model.Expression) bool {
	st, ok := expr.(*model.ScopeTraversalExpression)
	if !ok {
		return false
	}
	rel := st.Traversal.SimpleSplit().Rel
	if len(rel) == 0 {
		return false
	}
	lastAttr, ok := rel[len(rel)-1].(hcl.TraverseAttr)
	if !ok {
		return false
	}
	// st.Parts is aligned with rel: st.Parts[i] is the type/traversable BEFORE rel[i].
	// The source of the last step is therefore st.Parts[len(rel)-1].
	if len(st.Parts) < len(rel) {
		return false
	}
	source := st.Parts[len(rel)-1]
	if g.isMapAccessTraversal(source) {
		// Map / inline-object access goes through map[string]interface{}; the value
		// isn't a struct field at all.
		return false
	}
	sourceType := model.GetTraversableType(source)
	sourceType = model.ResolveOutputs(sourceType)
	sourceType = pcl.UnwrapOption(sourceType)
	objType, ok := sourceType.(*model.ObjectType)
	if !ok {
		return false
	}
	// Only consider schema-backed objects: inline anonymous objects have no
	// generated struct and no notion of optional fields in Go.
	if _, hasSchema := pcl.GetSchemaForType(objType); !hasSchema {
		return false
	}
	propType, ok := objType.Properties[lastAttr.Name]
	if !ok {
		return false
	}
	return model.IsOptionalType(propType)
}

// exprIsAddressable reports whether the Go code generated for expr will
// produce an addressable value (i.e. one where &expr is valid Go).
// Scope traversals through struct fields are addressable; map index
// results, function calls, and most other expressions are not.
func (g *generator) exprIsAddressable(expr model.Expression) bool {
	st, ok := expr.(*model.ScopeTraversalExpression)
	if !ok {
		return false
	}
	for i, part := range st.Traversal.SimpleSplit().Rel {
		switch part.(type) {
		case hcl.TraverseAttr:
			if g.isMapAccessTraversal(st.Parts[i]) {
				return false
			}
		case hcl.TraverseIndex:
			// Array/slice index is addressable, map index is not.
			sourceType := model.GetTraversableType(st.Parts[i])
			sourceType = model.ResolveOutputs(sourceType)
			if _, isMap := sourceType.(*model.MapType); isMap {
				return false
			}
		}
	}
	return true
}

func (g *generator) GenBinaryOpExpression(w io.Writer, expr *model.BinaryOpExpression) {
	var opstr string
	precedence := g.GetPrecedence(expr)
	switch expr.Operation {
	case hclsyntax.OpAdd:
		opstr = "+"
	case hclsyntax.OpDivide:
		opstr = "/"
	case hclsyntax.OpEqual:
		opstr = "=="
	case hclsyntax.OpGreaterThan:
		opstr = ">"
	case hclsyntax.OpGreaterThanOrEqual:
		opstr = ">="
	case hclsyntax.OpLessThan:
		opstr = "<"
	case hclsyntax.OpLessThanOrEqual:
		opstr = "<="
	case hclsyntax.OpLogicalAnd:
		opstr = "&&"
	case hclsyntax.OpLogicalOr:
		opstr = "||"
	case hclsyntax.OpModulo:
		opstr = "%"
	case hclsyntax.OpMultiply:
		opstr = "*"
	case hclsyntax.OpNotEqual:
		opstr = "!="
	case hclsyntax.OpSubtract:
		opstr = "-"
	default:
		opstr, precedence = ",", 1
	}

	g.Fgenf(w, "%.[1]*[2]v %[3]v %.[1]*[4]o", precedence, expr.LeftOperand, opstr, expr.RightOperand)
}

func (g *generator) GenConditionalExpression(w io.Writer, expr *model.ConditionalExpression) {
	// Ternary expressions are not supported in go so we need to allocate temp variables in the parent scope.
	// This is handled by lower expression and rewriteTernaries
	contract.Failf("unlowered conditional expression @ %v", expr.SyntaxNode().Range())
}

// GenForExpression generates code for a ForExpression.
func (g *generator) GenForExpression(w io.Writer, expr *model.ForExpression) {
	g.genNYI(w, "For expression")
}

func (g *generator) genSafeEnum(w io.Writer, to *model.EnumType, dest model.Type) func(member *schema.Enum) {
	return func(member *schema.Enum) {
		// We know the enum value at the call site, so we can directly stamp in a
		// valid enum instance. We don't need to convert.
		enumName := tokenToName(to.Token)
		memberTag := member.Name
		if memberTag == "" {
			memberTag = member.Value.(string)
		}
		memberTag, err := makeSafeEnumName(memberTag, enumName)
		contract.AssertNoErrorf(err, "Enum is invalid")
		pkg, mod, _, _ := pcl.DecomposeToken(to.Token, to.SyntaxNode().Range())
		mod = g.getModOrAlias(pkg, mod, mod)

		if union, isUnion := dest.(*model.UnionType); isUnion && len(union.Annotations) > 0 {
			if input, ok := union.Annotations[0].(schema.Type); ok {
				if _, ok := codegen.ResolvedType(input).(*schema.UnionType); ok {
					g.Fgenf(w, "pulumi.String(%s.%s)", mod, memberTag)
					return
				}
			}
		}
		g.Fgenf(w, "%s.%s", mod, memberTag)
	}
}

func (g *generator) GenFunctionCallExpression(w io.Writer, expr *model.FunctionCallExpression) {
	switch expr.Name {
	case pcl.IntrinsicConvert:
		from := expr.Args[0]
		to := pcl.LowerConversion(from, expr.Signature.ReturnType)

		originalTo := to
		isOutput, _ := model.ContainsEventuals(to)
		to = model.ResolveOutputs(to)
		if cns, ok := to.(*model.ConstType); ok {
			to = cns.Type
		}
		fromType := from.Type()
		// An optional source converts as its element does: LowerConversion picked the member of the
		// destination for the element, so the none member must not force a cast, as in the other
		// generators.
		if model.IsOptionalType(fromType) {
			fromType = pcl.UnwrapOption(fromType)
		}
		isFromOutput, _ := model.ContainsEventuals(fromType)
		// A resource reference is a plain value whose properties are outputs. It must not be cast
		// as if the reference itself were an output.
		if isResourceReference(fromType) {
			isFromOutput = false
		}

		switch to := to.(type) {
		case *model.EnumType:
			var underlyingType string
			switch {
			case to.Type.Equals(model.StringType):
				underlyingType = "string"
			case to.Type.Equals(model.IntType):
				underlyingType = "int"
			default:
				underlyingType = "float64"
			}
			pkg, mod, typ, _ := pcl.DecomposeToken(to.Token, to.SyntaxNode().Range())
			mod = g.getModOrAlias(pkg, mod, mod)
			enumTag := fmt.Sprintf("%s.%s", mod, typ)
			if isOutput {
				// If the source is already typed as the same enum, emit it as-is rather than
				// generating an Apply that coerces from the underlying primitive type.
				fromInner := model.ResolveOutputs(fromType)
				if fromEnum, ok := fromInner.(*model.EnumType); ok && fromEnum.Token == to.Token {
					g.Fgenf(w, "%.v", from)
					return
				}
				g.Fgenf(w,
					"%.v.ApplyT(func(x *%[3]s) %[2]s { return %[2]s(*x) }).(%[2]sOutput)",
					from, enumTag, underlyingType)
				return
			}
			diag := pcl.GenEnum(to, from, g.genSafeEnum(w, to, expr.Signature.ReturnType), func(from model.Expression) {
				g.Fgenf(w, "%s(%v)", enumTag, from)
			})
			if diag != nil {
				g.diagnostics = append(g.diagnostics, diag)
			}
			return
		}
		// PCL treats ID as a string-like type that can be coerced to any
		// primitive scalar. In Go every IDInput is a StringInput, so string
		// destinations accept the value as is, but bool and numeric
		// destinations need an ApplyT that parses the ID string.
		if isFromOutput {
			fromInner := model.ResolveOutputs(fromType)
			if cns, ok := fromInner.(*model.ConstType); ok {
				fromInner = cns.Type
			}
			if fromInner.Equals(model.IDType) && !to.Equals(model.IDType) {
				if g.genIDConversion(w, from, to) {
					return
				}
			}
		}
		switch arg := from.(type) {
		case *model.TupleConsExpression:
			g.genTupleConsExpression(w, arg, expr.Type())
		case *model.ObjectConsExpression:
			isInput := false
			g.genObjectConsExpression(w, arg, expr.Type(), isInput)
		case *model.LiteralValueExpression:
			g.genLiteralValueExpression(w, arg, expr.Type())
		case *model.TemplateExpression:
			g.genTemplateExpression(w, arg, expr.Type())
		case *model.ScopeTraversalExpression:
			// When converting a plain traversal to Output<T>, emit an explicit Pulumi input cast
			// (e.g. pulumi.String(x), pulumi.ToMap(x)) so calls like ctx.Export compile.
			if isOutput && !isFromOutput {
				scalarType := to
				if cns, ok := scalarType.(*model.ConstType); ok {
					scalarType = cns.Type
				}
				// Schema-backed destinations are cast by genScopeTraversalExpression;
				// casting here too would double-wrap values like pulumi.String(pulumi.String(x)).
				if _, hasSchema := pcl.GetSchemaForType(expr.Type()); !hasSchema {
					switch scalarType {
					case model.StringType, model.IntType, model.NumberType, model.BoolType, model.DynamicType, model.IDType:
						if typeName := g.argumentTypeName(to, isOutput); typeName != "" {
							g.Fgenf(w, "%s(", typeName)
							g.genScopeTraversalExpression(w, arg, expr.Type())
							g.Fgenf(w, ")")
							return
						}
					default:
						// For collection types (maps, objects, lists), wrap with pulumi.ToMap/ToArray.
						// If the source has a typed Go representation (e.g. map[string]string,
						// []int), use the matching typed converter (ToStringMap, ToIntArray)
						// since pulumi.ToMap/ToArray only accept map[string]any / []any.
						argGoType := g.argumentTypeName(arg.Type(), false)
						switch scalarType.(type) {
						case *model.ObjectType, *model.MapType:
							fn := "pulumi.ToMap"
							if elm, ok := strings.CutPrefix(argGoType, "map[string]"); ok &&
								elm != "interface{}" {
								if title, ok := pulumiConverterSuffix(elm); ok {
									fn = "pulumi.To" + title + "Map"
								}
							}
							g.Fgenf(w, "%s(", fn)
							g.genScopeTraversalExpression(w, arg, expr.Type())
							g.Fgenf(w, ")")
							return
						case *model.ListType, *model.TupleType:
							fn := "pulumi.ToArray"
							if elm, ok := strings.CutPrefix(argGoType, "[]"); ok &&
								elm != "interface{}" {
								if title, ok := pulumiConverterSuffix(elm); ok {
									fn = "pulumi.To" + title + "Array"
								}
							}
							g.Fgenf(w, "%s(", fn)
							g.genScopeTraversalExpression(w, arg, expr.Type())
							g.Fgenf(w, ")")
							return
						}
					}
				}
			}
			g.genScopeTraversalExpression(w, arg, expr.Type())
		default:
			// Add a cast to the type we expect if needed
			if originalTo.AssignableFrom(fromType) && (isOutput == isFromOutput) {
				g.Fgenf(w, "%.v", from)
			} else {
				typeName := g.argumentTypeName(to, isOutput)
				// IDOutput has a special case where it can be converted to a string
				isID := model.ResolveOutputs(fromType).Equals(model.IDType)

				if typeName == "" {
					g.Fgenf(w, "%.v", from)
				} else if typeName == "pulumi.String" && isID {
					g.Fgenf(w, "%.v", from)
				} else if typeName == "pulumi.Asset" ||
					typeName == "pulumi.Archive" ||
					typeName == "pulumi.AssetOrArchive" {
					// Asset/Archive are interface types in the SDK; the values
					// returned by NewFileAsset/etc. already implement the
					// corresponding *Input interface. Wrapping with the
					// interface type strips those methods and breaks use in
					// pulumi.AssetOrArchiveArray, etc.
					g.Fgenf(w, "%.v", from)
				} else if isFromOutput &&
					model.IsOptionalType(model.ResolveOutputs(fromType)) &&
					pcl.UnwrapOption(model.ResolveOutputs(fromType)).Equals(to) {
					// Optional scalar outputs are represented by pointer outputs in Go. When the
					// destination is the corresponding optional input, the output already implements
					// that input interface. Wrapping it in the value constructor would not compile.
					g.Fgenf(w, "%.v", from)
				} else if !isFromOutput && model.ResolveOutputs(fromType).Equals(model.DynamicType) {
					if isOutput && to.Equals(model.DynamicType) {
						typeName = "pulumi.AnyOutput"
					}
					// A Dynamic PCL source may emit as either an interface value (e.g. a function
					// returning `any`) or a concrete value (e.g. a resource reference whose static
					// Go type is a struct pointer). Go's `.(T)` type assertion requires an
					// interface LHS, and Go's `T(x)` conversion only works when `T` is an
					// interface or `x` is already assignable to `T`. Pick the form by looking at
					// the target: for interface-typed Pulumi SDK targets, `T(x)` is a plain
					// interface conversion that works regardless of whether `x` is already an
					// interface. For plain scalar targets, `.(T)` is the only form that works
					// when `x` is an interface.
					if isPulumiInterfaceType(typeName) {
						g.Fgenf(w, "%s(%.v)", typeName, from)
					} else {
						g.Fgenf(w, "%.v.(%s)", from, typeName)
					}
				} else if conv, ok := plainCollectionConverter(g, fromType, typeName); ok && !isFromOutput {
					// `pulumi.StringArray` is `[]pulumi.String`, not `[]string`, so a plain
					// `[]string` value (e.g. from `strings.Split`) can't be wrapped with the
					// input type directly. Use the SDK's `pulumi.ToStringArray` helper
					// (and similarly for other scalar array/map types).
					g.Fgenf(w, "%s(%.v)", conv, from)
				} else if isFromOutput {
					if goElem, outCast, ok := optionalPrimitiveListToPlain(model.ResolveOutputs(fromType), to); ok {
						// A list of optional primitives is []interface{}/ArrayOutput so nulls
						// are kept. Narrow to []T / TArrayOutput when the destination is a
						// plain list, matching the Node and Python generators.
						g.Fgenf(w, "%.v.ApplyT(func(v []interface{}) ([]%s, error) {\n", from, goElem)
						g.Fgenf(w, "out := make([]%s, len(v))\n", goElem)
						g.Fgenf(w, "for i, item := range v {\n")
						g.Fgenf(w, "out[i] = *item.(*%s)\n", goElem)
						g.Fgenf(w, "}\n")
						g.Fgenf(w, "return out, nil\n")
						g.Fgenf(w, "}).(%s)", outCast)
					} else {
						g.Fgenf(w, "%s(%.v)", typeName, from)
					}
				} else {
					g.Fgenf(w, "%s(%.v)", typeName, from)
				}
			}
		}
	case pcl.IntrinsicApply:
		g.genApply(w, expr)
	case "fileArchive":
		g.Fgenf(w, "pulumi.NewFileArchive(%.v)", expr.Args[0])
	case "remoteArchive":
		g.Fgenf(w, "pulumi.NewRemoteArchive(%.v)", expr.Args[0])
	case "assetArchive":
		g.Fgenf(w, "pulumi.NewAssetArchive(%.v)", expr.Args[0])
	case "fileAsset":
		g.Fgenf(w, "pulumi.NewFileAsset(%.v)", expr.Args[0])
	case "stringAsset":
		g.Fgenf(w, "pulumi.NewStringAsset(%.v)", expr.Args[0])
	case "remoteAsset":
		g.Fgenf(w, "pulumi.NewRemoteAsset(%.v)", expr.Args[0])
	case "filebase64":
		// Assuming the existence of the following helper method
		g.Fgenf(w, "filebase64OrPanic(%v)", expr.Args[0])
	case "filebase64sha256":
		// Assuming the existence of the following helper method
		g.Fgenf(w, "filebase64sha256OrPanic(%v)", expr.Args[0])
	case "notImplemented":
		g.Fgenf(w, "notImplemented(%v)", expr.Args[0])
	case "singleOrNone":
		g.Fgenf(w, "singleOrNone(%v)", expr.Args[0])
	case "element":
		g.Fgenf(w, "%v[%v]", expr.Args[0], expr.Args[1])
	case "castDeferredOutput":
		outputType := expr.Args[0].Type()
		typeParameter := deferredOutputCastTypeParameter(outputType)
		g.Fgenf(w, "pulumix.Cast[%s](%v)", typeParameter, expr.Args[0])
	case pcl.Invoke:
		pkg, module, fn, diags := g.functionName(expr.Args[0])
		contract.Assertf(len(diags) == 0, "We don't allow problems getting the function name")
		if module == "" || module == "index" {
			module = pkg
		}
		isOut, outArgs, outArgsType := pcl.RecognizeOutputVersionedInvoke(expr)
		if expr.Signature.MultiArgumentInputs {
			name := fn
			if pcl.IsOutputVersionInvokeCall(expr) {
				name += "Output"
			}
			g.Fgenf(w, "%s.%s(ctx", module, name)

			var invokeArgs *model.ObjectConsExpression
			if len(expr.Args) >= 2 {
				// extract invoke args in case we have the form invoke("token", __convert(args))
				if converted, objectArgs, _ := pcl.RecognizeTypedObjectCons(expr.Args[1]); converted {
					invokeArgs = objectArgs
				} else {
					// otherwise, we have the form invoke("token", args)
					invokeArgs = expr.Args[1].(*model.ObjectConsExpression)
				}
			}

			arguments := map[string]model.Expression{}
			if invokeArgs != nil {
				for _, item := range invokeArgs.Items {
					arguments[pcl.LiteralValueString(item.Key)] = item.Value
				}
			}

			// Unlike other languages, Go cannot leave out trailing optional parameters, so
			// every parameter is emitted, passing nil for absent optional ones.
			savedPlainInvokeArgs := g.inPlainInvokeArgs
			g.inPlainInvokeArgs = !pcl.IsOutputVersionInvokeCall(expr)
			for _, param := range pcl.SortedFunctionParameters(expr) {
				g.Fgen(w, ", ")
				if value, ok := arguments[param.Name]; ok {
					g.Fgenf(w, "%.v", value)
				} else {
					g.Fgen(w, "nil")
				}
			}
			g.inPlainInvokeArgs = savedPlainInvokeArgs
		} else if isOut {
			outTypeName, err := outputVersionFunctionArgTypeName(outArgsType, g.externalCache)
			if err != nil {
				// We create a diag instead of panicking since panics are caught in go
				// format expressions.
				g.diagnostics = append(g.diagnostics, &hcl.Diagnostic{
					Severity:    hcl.DiagError,
					Summary:     "Error when generating an output-versioned Invoke",
					Detail:      fmt.Sprintf("underlying error: %v", err),
					Subject:     &hcl.Range{},
					Context:     &hcl.Range{},
					Expression:  nil,
					EvalContext: &hcl.EvalContext{},
				})
				g.Fgenf(w, "%q", "failed") // Write a value to avoid syntax errors
				return
			}
			g.Fgenf(w, "%s.%sOutput(ctx, ", module, fn)
			g.genObjectConsExpressionWithTypeName(w, outArgs, outArgsType, outTypeName)
		} else {
			g.Fgenf(w, "%s.%s(ctx, ", module, fn)
			savedPlainInvokeArgs := g.inPlainInvokeArgs
			g.inPlainInvokeArgs = true
			g.Fgenf(w, "%.v", expr.Args[1])
			g.inPlainInvokeArgs = savedPlainInvokeArgs
		}

		var options []string
		if g.isComponent && !pcl.InvokeOptionSet(expr, "parent") {
			options = append(options, "pulumi.Parent(&componentResource)")
		}
		if invokeOptions, ok := pcl.InvokeOptions(expr); ok {
			for _, item := range invokeOptions.Items {
				var buf bytes.Buffer
				switch pcl.LiteralValueString(item.Key) {
				case "provider":
					g.Fgenf(&buf, "pulumi.Provider(%v)", item.Value)
				case "parent":
					g.Fgenf(&buf, "pulumi.Parent(%v)", item.Value)
				case "version":
					g.Fgenf(&buf, "pulumi.Version(%v)", item.Value)
				case "pluginDownloadUrl":
					g.Fgenf(&buf, "pulumi.PluginDownloadURL(%v)", item.Value)
				case "dependsOn":
					destType := model.NewListType(resourceType)
					value, temps := g.lowerExpression(item.Value, destType)
					contract.Assertf(len(temps) == 0, "can not have temporary variables when converting dependsOn option: %v", temps)
					if isInputty(value.Type()) {
						g.Fgenf(&buf, "pulumi.DependsOnInputs(%v)", value)
					} else {
						g.Fgenf(&buf, "pulumi.DependsOn(%v)", value)
					}
				default:
					continue
				}
				options = append(options, buf.String())
			}
		}
		if len(options) > 0 {
			g.Fgenf(w, ", %s", strings.Join(options, ", "))
		} else if !expr.Signature.MultiArgumentInputs {
			// A multi-argument invoke passes its inputs positionally and takes invokeOptions as a
			// trailing variadic parameter, so when there are no options nothing is emitted. Other
			// invokes pass a single options argument positionally, defaulting to nil.
			g.Fgen(w, ", nil")
		}
		g.Fgen(w, ")")
	case "max":
		g.Fgen(w, "max(")
		for i, arg := range expr.Args {
			if i > 0 {
				g.Fgen(w, ", ")
			}
			g.Fgenf(w, "%v", arg)
		}
		g.Fgen(w, ")")
	case "min":
		g.Fgen(w, "min(")
		for i, arg := range expr.Args {
			if i > 0 {
				g.Fgen(w, ", ")
			}
			g.Fgenf(w, "%v", arg)
		}
		g.Fgen(w, ")")
	case "split":
		g.Fgenf(w, "strings.Split(%v, %v)", expr.Args[1], expr.Args[0])
	case "join":
		g.Fgenf(w, "strings.Join(%v, %v)", expr.Args[1], expr.Args[0])
	case "length":
		// PCL's `length` on a string returns the Unicode grapheme cluster
		// count (so "🕹️" is 1), not the byte or rune length, so use
		// uniseg.GraphemeClusterCount for strings.
		argType := model.ResolveOutputs(expr.Args[0].Type())
		if argType.Equals(model.StringType) {
			g.Fgenf(w, "uniseg.GraphemeClusterCount(%.20v)", expr.Args[0])
		} else {
			g.Fgenf(w, "len(%.20v)", expr.Args[0])
		}
	case "readFile":
		// Assuming the existence of the following helper method located earlier in the preamble
		g.Fgenf(w, "readFileOrPanic(%v)", expr.Args[0])
	case "secret":
		outputTypeName := g.secretOutputTypeName(expr)
		argType := model.ResolveOutputs(expr.Args[0].Type())
		if argType == model.DynamicType {
			// Dynamic arguments must be wrapped in pulumi.Any to ensure
			// ToSecret produces AnyOutput regardless of the runtime type.
			g.Fgenf(w, "pulumi.ToSecret(pulumi.Any(%v)).(%sOutput)", expr.Args[0], outputTypeName)
		} else {
			g.Fgenf(w, "pulumi.ToSecret(%v).(%sOutput)", expr.Args[0], outputTypeName)
		}
	case "unsecret":
		outputTypeName := g.secretOutputTypeName(expr)
		g.Fgenf(w, "pulumi.Unsecret(%v).(%sOutput)", expr.Args[0], outputTypeName)
	case "resourceExists":
		g.Fgenf(w, "ctx.ExistsResource(%v, %v, ", expr.Args[0], expr.Args[1])
		if len(expr.Args) < 3 {
			g.Fgenf(w, "nil")
		} else if state, ok := expr.Args[2].(*model.ObjectConsExpression); ok {
			g.Fgenf(w, "pulumi.Map{\n")
			for _, item := range state.Items {
				g.Fgenf(w, "%.v: ", item.Key)
				g.genInputValue(w, item.Value, model.DynamicType)
				g.Fgenf(w, ",\n")
			}
			g.Fgenf(w, "}")
		} else {
			g.genInputValue(w, expr.Args[2], model.DynamicType)
		}
		g.Fgenf(w, ", \"\")")
	case "toBase64":
		g.Fgenf(w, "base64.StdEncoding.EncodeToString([]byte(%v))", expr.Args[0])
	case fromBase64Fn:
		g.Fgenf(w, "base64.StdEncoding.DecodeString(%v)", expr.Args[0])
	case "sha1":
		g.Fgenf(w, "sha1Hash(%v)", expr.Args[0])
	case "goOptionalFloat64":
		g.Fgenf(w, "pulumi.Float64Ref(%.v)", expr.Args[0])
	case "goOptionalBool":
		g.Fgenf(w, "pulumi.BoolRef(%.v)", expr.Args[0])
	case "goOptionalInt":
		g.Fgenf(w, "pulumi.IntRef(%.v)", expr.Args[0])
	case "goOptionalString":
		g.Fgenf(w, "pulumi.StringRef(%.v)", expr.Args[0])
	case "stack":
		g.Fgen(w, "ctx.Stack()")
	case "project":
		g.Fgen(w, "ctx.Project()")
	case "organization":
		g.Fgen(w, "ctx.Organization()")
	case "cwd":
		g.Fgen(w, "func(cwd string, err error) string { if err != nil { panic(err) }; return cwd }(os.Getwd())")
	case "getOutput":
		g.Fgenf(w, "%v.GetOutput(pulumi.String(%v))", expr.Args[0], expr.Args[1])
	case "rootDirectory":
		g.genRootDirectory(w)
	case "pulumiResourceName":
		g.Fgenf(w, "%v.PulumiResourceName()", expr.Args[0])
	case "pulumiResourceType":
		g.Fgenf(w, "%v.PulumiResourceType()", expr.Args[0])
	case pcl.Call:
		g.genMethodCall(w, expr)
	default:
		// toJSON is reduced away, shouldn't see it here
		contract.Assertf(expr.Name != "toJSON", "unlowered function %s", expr.Name)
		// TODO: implement "element", "entries", "lookup", "split" and "range"
		g.genNYI(w, "call %v", expr.Name)
	}
}

// genMethodCall generates Go code for a `call(self, method, args)` PCL expression.
// In Go, resource methods have the signature:
//
//	func (r *Resource) Method(ctx *pulumi.Context, args *ResourceMethodArgs) (ResourceMethodResultOutput, error)
//
// The generated code is: self.Method(ctx, &mod.ResourceMethodArgs{Field: value, ...})
func (g *generator) genMethodCall(w io.Writer, expr *model.FunctionCallExpression) {
	self := expr.Args[0]
	method := expr.Args[1].(*model.TemplateExpression).Parts[0].(*model.LiteralValueExpression).Value.AsString()
	methodName := Title(method)

	// Get the resource schema from the receiver's type annotation.
	objectType := self.Type().(*model.ObjectType)
	annotation, _ := model.GetObjectTypeAnnotation[*pcl.ResourceAnnotation](objectType)
	res := annotation.Node

	// Get the disambiguated resource name and module alias.
	token, tokenRange := res.GetToken()
	pkg, _, _, _ := pcl.DecomposeToken(token, tokenRange)
	mod := g.resolveModule(token)
	originalMod := mod
	if mod == "" || strings.HasPrefix(mod, "/") || mod == IndexToken {
		originalMod = mod
		mod = pkg
	}
	var resourceName string
	if res.GetSchema() != nil {
		if pkgCtx := g.contexts[pkg][mod]; pkgCtx != nil {
			resourceName = disambiguatedResourceName(res.GetSchema(), pkgCtx)
		} else {
			resourceName = rawResourceName(res.GetSchema())
		}
	} else {
		resourceName = tokenToName(token)
	}
	modOrAlias := g.getModOrAlias(pkg, mod, originalMod)

	// Extract the args object and its schema-bound type.
	var args *model.ObjectConsExpression
	var argsDestType model.Type
	if converted, objectArgs, objType := pcl.RecognizeTypedObjectCons(expr.Args[2]); converted {
		args = objectArgs
		argsDestType = objType
	} else {
		args = expr.Args[2].(*model.ObjectConsExpression)
		argsDestType = expr.Args[2].Type()
	}

	// Build a map from property name to its destination type for proper value wrapping.
	// The args type may be wrapped in a union type (from model.InputType), so unwrap it.
	propTypes := map[string]model.Type{}
	switch t := argsDestType.(type) {
	case *model.ObjectType:
		maps.Copy(propTypes, t.Properties)
	case *model.UnionType:
		for _, elemType := range t.ElementTypes {
			if objType, ok := elemType.(*model.ObjectType); ok {
				maps.Copy(propTypes, objType.Properties)
				break
			}
		}
	}

	// Check whether the method's schema signature accepts an args parameter.
	// Methods with no inputs (other than __self__) don't take an args parameter at all.
	methodHasArgs := methodSchemaHasArgs(res.GetSchema(), method)

	// Generate: self.Method(ctx, &mod.ResourceMethodArgs{...})
	// or:       self.Method(ctx) when the method has no args parameter.
	if methodHasArgs {
		g.Fgenf(w, "%v.%s(ctx, ", self, methodName)
		if len(args.Items) > 0 {
			argsTypeName := fmt.Sprintf("%s.%s%sArgs", modOrAlias, resourceName, methodName)
			g.Fgenf(w, "&%s{\n", argsTypeName)
			for _, item := range args.Items {
				key := item.Key.(*model.LiteralValueExpression).Value.AsString()
				if destType, ok := propTypes[key]; ok {
					g.Fgenf(w, "%s: ", structFieldName(key))
					g.genInputValue(w, item.Value, destType)
					g.Fgenf(w, ",\n")
				} else {
					g.Fgenf(w, "%s: %.v,\n", structFieldName(key), item.Value)
				}
			}
			g.Fprint(w, "}")
		} else {
			g.Fprint(w, "nil")
		}
		g.Fprint(w, ")")
	} else {
		g.Fgenf(w, "%v.%s(ctx)", self, methodName)
	}
}

// methodSchemaHasArgs returns true if the named method on the resource schema accepts
// an args parameter (i.e. has inputs other than __self__). When no schema is available,
// it conservatively returns true.
func methodSchemaHasArgs(res *schema.Resource, methodName string) bool {
	if res == nil {
		return true
	}
	for _, m := range res.Methods {
		if m.Name != methodName {
			continue
		}
		if m.Function.Inputs == nil {
			return false
		}
		for _, p := range m.Function.Inputs.Properties {
			if p.Name != "__self__" {
				return true
			}
		}
		return false
	}
	return true
}

// extractCollectionType finds the first *model.MapType (or *model.ListType) reachable
// through option/union wrappers on t. Method-call arg types are typically shaped like
// union(map(union(output(string), string)), output(map(string))), so a direct type
// assertion misses the underlying collection.
func extractCollectionType[T model.Type](t model.Type) (T, bool) {
	var zero T
	switch t := pcl.UnwrapOption(t).(type) {
	case T:
		return t, true
	case *model.UnionType:
		for _, ut := range t.ElementTypes {
			if got, ok := extractCollectionType[T](ut); ok {
				return got, true
			}
		}
	case *model.OutputType:
		return extractCollectionType[T](t.ElementType)
	case *model.PromiseType:
		return extractCollectionType[T](t.ElementType)
	}
	return zero, false
}

// genInputValue generates a value expression with the appropriate input type wrapper
// (e.g. pulumi.String("x")) based on the destination type. This is used for method
// call args where the binder doesn't individually wrap each field value with __convert.
func (g *generator) genInputValue(w io.Writer, value model.Expression, destType model.Type) {
	// Composite values need to be built as composite literals whose element values are
	// individually wrapped in the appropriate pulumi input type, e.g.
	//   pulumi.StringMap{"k": pulumi.String("v")}
	// rather than
	//   pulumi.StringMap(map[string]string{"k": "v"})
	// which is not a valid Go type conversion.
	switch v := value.(type) {
	case *model.ObjectConsExpression:
		if mapType, ok := extractCollectionType[*model.MapType](destType); ok {
			typeName := g.argumentTypeName(destType, true)
			g.Fgenf(w, "%s{\n", typeName)
			for _, item := range v.Items {
				g.Fgenf(w, "%.v: ", item.Key)
				g.genInputValue(w, item.Value, mapType.ElementType)
				g.Fgenf(w, ",\n")
			}
			g.Fgenf(w, "}")
			return
		}
		g.genObjectConsExpression(w, v, destType, true /*isInput*/)
		return
	case *model.TupleConsExpression:
		if listType, ok := extractCollectionType[*model.ListType](destType); ok {
			typeName := g.argumentTypeName(destType, true)
			g.Fgenf(w, "%s{\n", typeName)
			for _, elem := range v.Expressions {
				g.genInputValue(w, elem, listType.ElementType)
				g.Fgenf(w, ",\n")
			}
			g.Fgenf(w, "}")
			return
		}
		g.genTupleConsExpression(w, v, destType)
		return
	}

	typeName := g.argumentTypeName(destType, true)
	if typeName != "" && strings.HasPrefix(typeName, "pulumi.") {
		g.Fgenf(w, "%s(%.v)", typeName, value)
	} else {
		g.Fgenf(w, "%.v", value)
	}
}

// Currently args type for output-versioned invokes are named
// `FOutputArgs`, but this is not yet understood by `tokenToType`. Use
// this function to compensate.
func outputVersionFunctionArgTypeName(t model.Type, cache *Cache) (string, error) {
	schemaType, ok := pcl.GetSchemaForType(t)
	if !ok {
		return "", errors.New("No schema.Type type found for the given model.Type")
	}

	objType, ok := schemaType.(*schema.ObjectType)
	if !ok {
		return "", fmt.Errorf("Expected a schema.ObjectType, got %s", schemaType.String())
	}

	pkg := &pkgContext{
		pkg:              (&schema.Package{Name: "main"}).Reference(),
		externalPackages: cache,
	}

	var ty string
	if pkg.isExternalReference(objType) {
		extPkg, _ := pkg.contextForExternalReference(objType)
		ty = extPkg.tokenToType(objType.Token)
	} else {
		ty = pkg.tokenToType(objType.Token)
	}

	return strings.TrimSuffix(ty, "Args") + "OutputArgs", nil
}

func (g *generator) genRootDirectory(w io.Writer) {
	g.Fgenf(w, "ctx.RootDirectory()")
}

func (g *generator) GenIndexExpression(w io.Writer, expr *model.IndexExpression) {
	g.Fgenf(w, "%.20v[%.v]", expr.Collection, expr.Key)
}

func (g *generator) GenLiteralValueExpression(w io.Writer, expr *model.LiteralValueExpression) {
	g.genLiteralValueExpression(w, expr, expr.Type())
}

func (g *generator) genLiteralValueExpression(w io.Writer, expr *model.LiteralValueExpression, destType model.Type) {
	exprType := expr.Type()
	if cns, ok := exprType.(*model.ConstType); ok {
		exprType = cns.Type
	}

	if exprType == model.NoneType {
		g.Fgen(w, "nil")
		return
	}

	argTypeName := g.argumentTypeName(destType, false)
	isPulumiType := strings.HasPrefix(argTypeName, "pulumi.")

	switch exprType {
	case model.BoolType:
		if isPulumiType {
			g.Fgenf(w, "%s(%v)", argTypeName, expr.Value.True())
		} else {
			g.Fgenf(w, "%v", expr.Value.True())
		}
	case model.NumberType, model.IntType:
		bf := expr.Value.AsBigFloat()
		if i, acc := bf.Int64(); acc == big.Exact {
			if isPulumiType {
				g.Fgenf(w, "%s(%d)", argTypeName, i)
			} else {
				g.Fgenf(w, "%d", i)
			}
		} else {
			f, _ := bf.Float64()
			if isPulumiType {
				g.Fgenf(w, "%s(%g)", argTypeName, f)
			} else {
				g.Fgenf(w, "%g", f)
			}
		}
	case model.StringType:
		strVal := expr.Value.AsString()
		if isPulumiType {
			g.Fgenf(w, "%s(", argTypeName)
			g.genStringLiteral(w, strVal, true /* allow raw */)
			g.Fgenf(w, ")")
		} else {
			g.genStringLiteral(w, strVal, true /* allow raw */)
		}
	default:
		contract.Failf("unexpected opaque type in GenLiteralValueExpression: %v (%v)", destType,
			expr.SyntaxNode().Range())
	}
}

func (g *generator) GenObjectConsExpression(w io.Writer, expr *model.ObjectConsExpression) {
	isInput := false
	g.genObjectConsExpression(w, expr, expr.Type(), isInput)
}

func (g *generator) genObjectConsExpression(
	w io.Writer,
	expr *model.ObjectConsExpression,
	destType model.Type,
	isInput bool,
) {
	if objectType, ok := model.ResolveOutputs(destType).(*model.ObjectType); ok {
		if configMetadata, ok := model.GetObjectTypeAnnotation[*ObjectTypeFromConfigMetadata](objectType); ok {
			g.genObjectConsExpressionWithTypeName(w, expr, destType, configMetadata.TypeName)
			return
		}
	}

	isInput = isInput || isInputty(destType)
	// If the destination is a schema-typed object whose input shape exists
	// (i.e. the SDK generates a paired ...Args type), we're populating that
	// input shape. isInputty only detects a wrapping OutputType; for union
	// members inside a resource input the model type is a bare ObjectType,
	// so detect the InputShape directly to route to the ...Args form.
	// Plain invokes are exempt: they take the plain argument structs, and
	// their anonymous inputs object is tokened "<fn>Args", so routing it to
	// the input shape would name a nonexistent "...ArgsArgs" type.
	if !isInput && !g.inPlainInvokeArgs {
		if schemaType, ok := pcl.GetSchemaForType(destType); ok {
			if obj, ok := codegen.UnwrapType(schemaType).(*schema.ObjectType); ok && obj.InputShape != nil {
				isInput = true
			}
		}
	}

	// Track plain object context for nested rendering. If we enter a
	// non-plain (input) context, clear the flag so nested objects get &.
	// However, if inPlainObjectField was already set (by the caller
	// detecting a plain schema property), preserve it — plain properties
	// use value semantics even when the model type contains OutputType.
	savedPlain := g.inPlainObjectField
	if g.inPlainObjectField {
		// Plain properties use Go native types, not Pulumi input types.
		isInput = false
	} else if isInput {
		g.inPlainObjectField = false
	}
	defer func() { g.inPlainObjectField = savedPlain }()

	typeName := g.argumentTypeName(destType, isInput)
	if schemaType, ok := pcl.GetSchemaForType(destType); ok {
		if obj, ok := codegen.UnwrapType(schemaType).(*schema.ObjectType); ok {
			if g.useLookupInvokeForm(obj.Token) {
				typeName = strings.Replace(typeName, ".Get", ".Lookup", 1)
			}
		}
	}

	if schemaType, ok := g.toSchemaType(destType); ok {
		if codegen.ResolvedType(schemaType) == schema.AnyType {
			g.Fgenf(w, "pulumi.Any(")
			g.genObjectConsExpressionWithTypeName(w, expr, destType, "map[string]interface{}")
			g.Fgenf(w, ")")
			return
		}
	}

	g.genObjectConsExpressionWithTypeName(w, expr, destType, typeName)
}

func (g *generator) toSchemaType(destType model.Type) (schema.Type, bool) {
	schemaType, ok := pcl.GetSchemaForType(destType)
	if !ok {
		return nil, false
	}
	return codegen.UnwrapType(schemaType), true
}

func (g *generator) genObjectConsExpressionWithTypeName(
	w io.Writer,
	expr *model.ObjectConsExpression,
	destType model.Type,
	typeName string,
) {
	isMap := strings.HasPrefix(typeName, "map[")

	// TODO: retrieve schema and propagate optionals to emit bool ptr, etc.

	if g.inGenTupleConExprListArgs {
		if g.isPtrArg {
			g.Fgenf(w, "&%s", typeName)
		}
	} else if isMap || !strings.HasSuffix(typeName, "Args") || strings.HasSuffix(typeName, "OutputArgs") {
		g.Fgenf(w, "%s", typeName)
	} else if g.inPlainObjectField {
		g.Fgenf(w, "%s", typeName)
	} else {
		g.Fgenf(w, "&%s", typeName)
	}
	g.Fgenf(w, "{\n")

	for _, item := range expr.Items {
		if lit, ok := g.literalKey(item.Key); ok {
			if isMap || strings.HasSuffix(typeName, "Map") {
				g.Fgenf(w, "%s", strconv.Quote(lit))
			} else {
				g.Fgenf(w, "%s", structFieldName(lit))
			}
		} else {
			g.Fgenf(w, "%.v", item.Key)
		}

		// Check if this property is marked as plain in the schema.
		// Plain properties use value types in the Go SDK (no pointer,
		// concrete map/array types) regardless of whether the parent
		// object is plain or not.
		savedPlain := g.inPlainObjectField
		if !isMap {
			if lit, ok := g.literalKey(item.Key); ok {
				if isSchemaPropertyPlain(destType, lit) {
					g.inPlainObjectField = true
				}
			}
		}

		// When rendering a plain struct field, collection-typed properties
		// (maps, arrays) need explicit type info from the parent struct's
		// model type. Without this, ObjectConsExpression renders as
		// map[string]interface{} instead of map[string]string, and empty
		// TupleConsExpression renders as []interface{} instead of []bool.
		if g.inPlainObjectField && !isMap {
			if lit, ok := g.literalKey(item.Key); ok {
				if propType := g.plainPropertyType(destType, lit); propType != nil {
					// Unwrap the value from any __convert intrinsic to
					// get at the underlying expression type.
					innerValue := item.Value
					if fce, ok := innerValue.(*model.FunctionCallExpression); ok && fce.Name == pcl.IntrinsicConvert {
						innerValue = fce.Args[0]
					}
					switch v := innerValue.(type) {
					case *model.ObjectConsExpression:
						if _, ok := propType.(*model.MapType); ok {
							g.Fgenf(w, ": ")
							g.genObjectConsExpression(w, v, propType, false)
							g.Fgenf(w, ",\n")
							g.inPlainObjectField = savedPlain
							continue
						}
					case *model.TupleConsExpression:
						if _, ok := propType.(*model.ListType); ok {
							g.Fgenf(w, ": ")
							g.genTupleConsExpression(w, v, propType)
							g.Fgenf(w, ",\n")
							g.inPlainObjectField = savedPlain
							continue
						}
					}
				}
			}
		}

		if obj, ok := item.Value.(*model.ObjectConsExpression); ok && isMap {
			if mapType, ok := model.ResolveOutputs(destType).(*model.MapType); ok {
				g.Fgenf(w, ": ")
				g.genObjectConsExpression(w, obj, mapType.ElementType, false)
				g.Fgenf(w, ",\n")
				g.inPlainObjectField = savedPlain
				continue
			}
		}

		g.Fgenf(w, ": %.v,\n", item.Value)
		g.inPlainObjectField = savedPlain
	}

	g.Fgenf(w, "}")
}

// plainPropertyType returns the model type for a property of a plain struct.
// It looks up the property by name in the model ObjectType's properties map.
// When destType is a union (as created by InputType), it searches each element
// for an ObjectType with the named property.
func (g *generator) plainPropertyType(destType model.Type, key string) model.Type {
	switch dt := destType.(type) {
	case *model.ObjectType:
		return dt.Properties[key]
	case *model.UnionType:
		for _, et := range dt.ElementTypes {
			if obj, ok := et.(*model.ObjectType); ok {
				if pt, ok := obj.Properties[key]; ok {
					return pt
				}
			}
		}
	}
	return nil
}

// isSchemaPropertyPlain checks whether the named property is marked as Plain
// in the schema ObjectType backing destType. This is used to detect plain
// properties nested inside non-plain parents, where the Go SDK still expects
// value types (no pointer, concrete map/array types).
func isSchemaPropertyPlain(destType model.Type, propName string) bool {
	schemaType, ok := pcl.GetSchemaForType(destType)
	if !ok {
		return false
	}
	objType, ok := codegen.UnwrapType(schemaType).(*schema.ObjectType)
	if !ok {
		return false
	}
	for _, prop := range objType.Properties {
		if prop.Name == propName {
			// A property is plain when its type is NOT wrapped in
			// schema.InputType, meaning it uses value semantics in
			// the Go SDK.
			_, isInput := prop.Type.(*schema.InputType)
			if optType, isOpt := prop.Type.(*schema.OptionalType); isOpt {
				_, isInput = optType.ElementType.(*schema.InputType)
			}
			return !isInput
		}
	}
	return false
}

func (g *generator) GenRelativeTraversalExpression(w io.Writer, expr *model.RelativeTraversalExpression) {
	g.Fgenf(w, "%.20v", expr.Source)
	isRootResource := false
	typedStructRoot := false
	if ie, ok := expr.Source.(*model.IndexExpression); ok {
		if se, ok := ie.Collection.(*model.ScopeTraversalExpression); ok {
			switch se.Parts[0].(type) {
			case *pcl.Resource, *pcl.ReadResource:
				isRootResource = true
			}
			typedStructRoot = g.isTypedStructRoot(se.Parts[0])
		}
	}
	g.genRelativeTraversal(w, expr.Traversal, expr.Parts, isRootResource, typedStructRoot)
}

func (g *generator) GenScopeTraversalExpression(w io.Writer, expr *model.ScopeTraversalExpression) {
	g.genScopeTraversalExpression(w, expr, expr.Type())
}

func (g *generator) genScopeTraversalExpression(
	w io.Writer, expr *model.ScopeTraversalExpression, destType model.Type,
) {
	rootName := expr.RootName

	if _, ok := expr.Parts[0].(*model.SplatVariable); ok {
		rootName = "val0"
	}

	genIDCall := false
	genURNCall := false

	isInput := false
	if schemaType, ok := pcl.GetSchemaForType(destType); ok {
		_, isInput = schemaType.(*schema.InputType)
	}

	var sourceIsPlain bool
	switch root := expr.Parts[0].(type) {
	case *pcl.Resource:
		isInput = false
		if _, ok := pcl.GetSchemaForType(root.InputType); ok {
			// convert .id into .ID() and .urn into .URN()
			last := expr.Traversal[len(expr.Traversal)-1]
			if attr, ok := last.(hcl.TraverseAttr); ok {
				switch attr.Name {
				case "id":
					genIDCall = true
					expr.Traversal = expr.Traversal[:len(expr.Traversal)-1]
				case "urn":
					genURNCall = true
					expr.Traversal = expr.Traversal[:len(expr.Traversal)-1]
				}
			}
		}
	case *pcl.ReadResource:
		isInput = false
		if _, ok := pcl.GetSchemaForType(root.InputType); ok {
			last := expr.Traversal[len(expr.Traversal)-1]
			if attr, ok := last.(hcl.TraverseAttr); ok {
				switch attr.Name {
				case "id":
					genIDCall = true
					expr.Traversal = expr.Traversal[:len(expr.Traversal)-1]
				case "urn":
					genURNCall = true
					expr.Traversal = expr.Traversal[:len(expr.Traversal)-1]
				}
			}
		}
	case *pcl.LocalVariable:
		if root, ok := root.Definition.Value.(*model.FunctionCallExpression); ok && !pcl.IsOutputVersionInvokeCall(root) {
			sourceIsPlain = true
		}
	case *pcl.ConfigVariable:
		if g.isComponent {
			// config variables of components are always of type Input<T>
			// these shouldn't be wrapped in a pulumi.String(...), pulumi.Int(...) etc. functions
			g.Fgenf(w, "args.%s", Title(rootName))
			isRootResource := false
			g.genRelativeTraversal(w, expr.Traversal.SimpleSplit().Rel, expr.Parts, isRootResource, false)
			return
		}
	}

	// TODO if it's an array type, we need a lowering step to turn []string -> pulumi.StringArray
	// If the expression type is already an OutputType, it already satisfies the corresponding
	// Input interface in Go (e.g. BoolOutput implements BoolInput), so no wrapping is needed.
	if _, exprIsOutput := expr.Type().(*model.OutputType); exprIsOutput {
		isInput = false
	}
	if isInput {
		argTypeName := g.argumentTypeName(expr.Type(), isInput)
		if strings.HasSuffix(argTypeName, "Array") {
			destTypeName := g.argumentTypeName(destType, isInput)
			// `argTypeName` == `destTypeName` and `argTypeName` ends with `Array`, we
			// know that `destType` is an outputty type. If the source is plain (and thus
			// not outputty), then the types can never line up and we will need a
			// conversion helper method.
			if argTypeName != destTypeName || sourceIsPlain {
				// use a helper to transform prompt arrays into inputty arrays
				var helper *promptToInputArrayHelper
				if h, ok := g.arrayHelpers[argTypeName]; ok {
					helper = h
				} else {
					// helpers are emitted at the end in the postamble step
					helper = &promptToInputArrayHelper{
						destType: argTypeName,
					}
					g.arrayHelpers[argTypeName] = helper
				}
				// Wrap the emitted expression in a call to the generated helper function.
				g.Fgenf(w, "%s(", helper.getFnName())
				defer g.Fgenf(w, ")")
			}
		} else {
			// skip wrapping ID in pulumi.String
			to := model.ResolveOutputs(destType)
			from := model.ResolveOutputs(expr.Type())
			if !to.Equals(model.IDType) || !from.Equals(model.StringType) {
				// Wrap the emitted expression in a type conversion.
				g.Fgenf(w, "%s(", g.argumentTypeName(expr.Type(), isInput))
				defer g.Fgenf(w, ")")
			}
		}
	}

	// Hook command expressions may reference `args.X` to access resource data at call time.
	if isHookArgsTraversal(expr) && len(expr.Traversal) >= 2 {
		if attr, ok := expr.Traversal[1].(hcl.TraverseAttr); ok {
			switch attr.Name {
			case "name":
				g.Fgenf(w, "args.Name")
				return
			case "urn":
				g.Fgenf(w, "string(args.URN)")
				return
			case "id":
				g.Fgenf(w, "string(args.ID)")
				return
			case "type":
				g.Fgenf(w, "string(args.Type)")
				return
			}
			mapFields := map[string]string{
				"newInputs":  "NewInputs",
				"oldInputs":  "OldInputs",
				"newOutputs": "NewOutputs",
				"oldOutputs": "OldOutputs",
			}
			if goField, ok := mapFields[attr.Name]; ok && len(expr.Traversal) >= 3 {
				if subAttr, ok := expr.Traversal[2].(hcl.TraverseAttr); ok {
					g.Fgenf(w, `fmt.Sprintf("%%v", args.%s["%s"].V)`, goField, subAttr.Name)
					return
				}
			}
		}
	}

	// TODO: this isn't exhaustively correct as "range" could be a legit var name
	// instead we should probably use a fn call expression here for entries/range
	// similar to other languages
	if rootName == keywordRange {
		part := expr.Traversal[1].(hcl.TraverseAttr).Name
		switch part {
		case "value":
			g.Fgenf(w, "val0")
		case "key":
			g.Fgenf(w, "key0")
		default:
			contract.Failf("unexpected traversal on range expression: %s", part)
		}
	} else {
		g.Fgen(w, g.nodeName(rootName))
		isRootResource := false
		g.genRelativeTraversal(w, expr.Traversal.SimpleSplit().Rel, expr.Parts, isRootResource, false)
	}

	if genIDCall {
		g.Fgenf(w, ".ID()")
	}
	if genURNCall {
		g.Fgenf(w, ".URN()")
	}
}

func isHookArgsTraversal(expr *model.ScopeTraversalExpression) bool {
	if expr.RootName != "args" || len(expr.Parts) == 0 {
		return false
	}
	rootVar, ok := expr.Parts[0].(*model.Variable)
	if !ok {
		return false
	}
	objType, ok := model.ResolveOutputs(rootVar.VariableType).(*model.ObjectType)
	if !ok {
		return false
	}
	for _, prop := range []string{
		"urn", "id", "name", "type",
		"newInputs", "oldInputs", "newOutputs", "oldOutputs",
	} {
		if _, ok := objType.Properties[prop]; !ok {
			return false
		}
	}
	return true
}

// GenSplatExpression generates code for a SplatExpression.
func (g *generator) GenSplatExpression(w io.Writer, expr *model.SplatExpression) {
	contract.Failf("unlowered splat expression @ %v", expr.SyntaxNode().Range())
}

// GenTemplateExpression generates code for a TemplateExpression.
func (g *generator) GenTemplateExpression(w io.Writer, expr *model.TemplateExpression) {
	g.genTemplateExpression(w, expr, expr.Type())
}

func (g *generator) genTemplateExpression(w io.Writer, expr *model.TemplateExpression, destType model.Type) {
	if len(expr.Parts) == 1 {
		if lit, ok := expr.Parts[0].(*model.LiteralValueExpression); ok && model.StringType.AssignableFrom(lit.Type()) {
			g.genLiteralValueExpression(w, lit, destType)
		}

		// If we have a template expression that doesn't start with a string, it indicates
		// an invalid *pcl.Program. Instead of crashing, we continue.
		return
	}
	argTypeName := g.argumentTypeName(destType, false)
	isPulumiType := strings.HasPrefix(argTypeName, "pulumi.")
	isPulumiStr := argTypeName == "pulumi.String"
	if isPulumiType && !isPulumiStr {
		g.Fgenf(w, "%s(", argTypeName)
		defer g.Fgenf(w, ")")
	}

	var fmtStr strings.Builder
	args := new(bytes.Buffer)
	canBeRaw := true
	for _, v := range expr.Parts {
		if lit, ok := v.(*model.LiteralValueExpression); ok && lit.Value.Type().Equals(cty.String) {
			str := lit.Value.AsString()
			// We don't want to accidentally embed a formatting directive in our
			// formatting string.
			if !strings.ContainsRune(str, '%') {
				if canBeRaw && strings.ContainsRune(str, '`') {
					canBeRaw = false
				}
				// Build the formatting string
				fmtStr.WriteString(str)
				continue
			}
		}
		// v cannot be directly inserted into the formatting string, so put it in the
		// argument list.
		fmtStr.WriteString("%v")
		g.Fgenf(args, ", %.v", v)
	}
	if isPulumiStr {
		g.Fgenf(w, "pulumi.Sprintf(")
	} else {
		g.importer.Import("fmt", "fmt")
		g.Fgenf(w, "fmt.Sprintf(")
	}
	g.genStringLiteral(w, fmtStr.String(), canBeRaw)
	_, err := args.WriteTo(w)
	contract.AssertNoErrorf(err, "Failed to write arguments")
	g.Fgenf(w, ")")
}

// GenTemplateJoinExpression generates code for a TemplateJoinExpression.
func (g *generator) GenTemplateJoinExpression(w io.Writer, expr *model.TemplateJoinExpression) { /*TODO*/
}

func (g *generator) GenTupleConsExpression(w io.Writer, expr *model.TupleConsExpression) {
	g.genTupleConsExpression(w, expr, expr.Type())
}

// GenTupleConsExpression generates code for a TupleConsExpression.
func (g *generator) genTupleConsExpression(w io.Writer, expr *model.TupleConsExpression, destType model.Type) {
	isInput := isInputty(destType)
	argType := g.argumentTypeName(destType, isInput)
	// don't need to generate type for list args if not a pointer, i.e. []ec2.SubnetSpecArgs{ {Type: ...} }
	// unless it contains an interface, i.e. []map[string]interface{ map[string]interface{"key": "val"} }
	if strings.HasPrefix(argType, "[]") && !strings.Contains(argType, "interface{}") {
		defer func(b bool) { g.inGenTupleConExprListArgs = b }(g.inGenTupleConExprListArgs)
		g.inGenTupleConExprListArgs = true
		if strings.HasPrefix(argType, "[]*") {
			defer func(b bool) { g.isPtrArg = b }(g.isPtrArg)
			g.isPtrArg = true
		}
	}
	g.Fgenf(w, "%s{\n", argType)
	for i, v := range expr.Expressions {
		if obj, ok := v.(*model.ObjectConsExpression); ok {
			if elementType := tupleElementType(destType, i); elementType != nil {
				g.genObjectConsExpression(w, obj, elementType, isInput)
				g.Fgenf(w, ",\n")
				continue
			}
		}
		g.Fgenf(w, "%v,\n", v)
	}
	g.Fgenf(w, "}")
}

// constantsToValueTypes replaces each constant in a type, at any tuple depth, with the type of its value, so
// that the elements of a literal such as [[1, 2], [3, 4]] share one Go array type.
func constantsToValueTypes(t model.Type) model.Type {
	switch t := t.(type) {
	case *model.ConstType:
		return t.Type
	case *model.TupleType:
		elementTypes := make([]model.Type, len(t.ElementTypes))
		for i, elementType := range t.ElementTypes {
			elementTypes[i] = constantsToValueTypes(elementType)
		}
		return model.NewTupleType(elementTypes...)
	}
	return t
}

// tupleElementType returns the type a tuple literal's destination declares for its i-th element, if any.
func tupleElementType(destType model.Type, i int) model.Type {
	switch destType := model.ResolveOutputs(destType).(type) {
	case *model.ListType:
		return destType.ElementType
	case *model.TupleType:
		if i < len(destType.ElementTypes) {
			return destType.ElementTypes[i]
		}
	}
	return nil
}

func (g *generator) GenUnaryOpExpression(w io.Writer, expr *model.UnaryOpExpression) {
	var opstr string
	precedence := g.GetPrecedence(expr)
	switch expr.Operation {
	case hclsyntax.OpLogicalNot:
		opstr = "!"
	case hclsyntax.OpNegate:
		opstr = "-"
	}
	g.Fgenf(w, "%[2]v%.[1]*[3]v", precedence, opstr, expr.Operand)
}

// isPulumiInterfaceType reports whether a Pulumi SDK Go type name denotes a non-generic interface
// (as opposed to a plain scalar wrapper like `pulumi.String`). Used by `__convert` emission to
// decide between the `T(x)` interface-conversion form (works for both concrete and interface
// sources) and the `x.(T)` type-assertion form (needed when the target is a plain scalar).
func isPulumiInterfaceType(typeName string) bool {
	switch typeName {
	case "pulumi.Resource", "pulumi.ProviderResource",
		"pulumi.Asset", "pulumi.Archive", "pulumi.AssetOrArchive":
		return true
	}
	return false
}

// optionalPrimitive reports whether t is an optional string, number, int, or bool.
// Those are the primitives whose Go optional output is a pointer output.
func optionalPrimitive(t model.Type) bool {
	if !model.IsOptionalType(t) {
		return false
	}
	switch pcl.UnwrapOption(t) {
	case model.StringType, model.NumberType, model.IntType, model.BoolType:
		return true
	default:
		return false
	}
}

// argumentTypeName computes the go type for the given model type.
func (g *generator) argumentTypeName(destType model.Type, isInput bool) (result string) {
	if cns, ok := destType.(*model.ConstType); ok {
		destType = cns.Type
	}

	// This can happen with null literals.
	if destType == model.NoneType {
		return ""
	}

	if schemaType, ok := pcl.GetSchemaForType(destType); ok {
		// When the model type is a union (e.g. from schema.InputType) and
		// GetSchemaForType synthesizes a schema.UnionType from the element
		// types, argsType returns "interface{}" because it doesn't handle
		// schema unions. Skip the schema path in that case and let the union
		// handler below resolve element types individually.
		if _, isSchemaUnion := schemaType.(*schema.UnionType); !isSchemaUnion {
			// PCL binding attaches the plain-shape ObjectType even in input
			// positions (e.g. members of a discriminated union used as a
			// resource input). When we're rendering as input, swap in the
			// paired InputShape so argsType returns the ...Args form.
			if isInput {
				if obj, ok := codegen.UnwrapType(schemaType).(*schema.ObjectType); ok && obj.InputShape != nil {
					schemaType = obj.InputShape
				}
			}
			// GetSchemaForType drops the `none` member of an optional union. A plain optional
			// object or enum is a pointer in Go (the element type of a `FooPtrOutput` is `*Foo`).
			if _, isUnion := destType.(*model.UnionType); isUnion && !isInput && model.IsOptionalType(destType) {
				switch schemaType.(type) {
				case *schema.ObjectType, *schema.EnumType:
					schemaType = &schema.OptionalType{ElementType: schemaType}
				}
			}
			return (&pkgContext{
				pkg:              (&schema.Package{Name: "main"}).Reference(),
				externalPackages: g.externalCache,
			}).argsType(schemaType)
		}
	}

	switch destType {
	case pcl.AssetType:
		return "pulumi.AssetOrArchive"
	case pcl.ArchiveType:
		return "pulumi.Archive"
	}

	switch destType := destType.(type) {
	case *model.OpaqueType:
		switch *destType {
		case *model.IntType:
			if isInput {
				return "pulumi.Int"
			}
			return "int"
		case *model.NumberType:
			if isInput {
				return "pulumi.Float64"
			}
			return "float64"
		case *model.StringType:
			if isInput {
				return "pulumi.String"
			}
			return "string"
		case *model.IDType:
			return "pulumi.ID"
		case *model.BoolType:
			if isInput {
				return "pulumi.Bool"
			}
			return "bool"
		case *model.DynamicType:
			if isInput {
				return "pulumi.Any"
			}
			return "interface{}"
		default:
			return string(*destType)
		}
	case *model.ObjectType:
		// If this ObjectType was synthesized from a component's config
		// variable, we know the generated Go struct name — use it (as a
		// pointer, matching how values are rendered) rather than falling
		// back to map[string]interface{}.
		if !isInput {
			if md, ok := model.GetObjectTypeAnnotation[*ObjectTypeFromConfigMetadata](destType); ok {
				return "*" + md.TypeName
			}
		}
		// check for element type uniformity and return appropriate type if so
		allSameType := true
		anyOptional := false
		var elmType string
		for _, v := range destType.Properties {
			if model.IsOptionalType(v) {
				anyOptional = true
			}
			valType := g.argumentTypeName(v, isInput)
			// A null property (NoneType) yields an empty type name. It can't
			// be represented by any typed map, and treating it as compatible
			// with the first non-empty type produces order-dependent output
			// because Properties is a map with randomized iteration. Break
			// uniformity so we fall back to map[string]interface{}.
			if valType == "" {
				allSameType = false
				break
			}
			if elmType != "" && elmType != valType {
				allSameType = false
				break
			}
			elmType = valType
		}
		if isInput {
			if allSameType && elmType != "" {
				return elmType + "Map"
			}
			return "pulumi.Map"
		}
		// Optional properties resolve to `*T`, but the Go SDK doesn't expose
		// typed `*T` map/array/output containers (no `StringPtrMapOutput`).
		// Fall back to map[string]interface{} so downstream ToSecret/ApplyT
		// casts continue to work.
		if allSameType && elmType != "" && !anyOptional {
			// Nested ObjectType values whose schema resolves to a `...Args`
			// struct are rendered as `&FooArgs{...}` (see
			// genObjectConsExpressionWithTypeName), so the map value type
			// must be the pointer form.
			if strings.HasSuffix(elmType, "Args") && !strings.HasSuffix(elmType, "OutputArgs") &&
				!strings.HasPrefix(elmType, "*") && !strings.HasPrefix(elmType, "map[") &&
				!strings.HasPrefix(elmType, "[]") && !strings.HasPrefix(elmType, "pulumi.") {
				elmType = "*" + elmType
			}
			// Output-typed values render as Pulumi input types. A raw Go map can neither hold
			// them nor act as an Input, so use the SDK's named map, as lists use `XArray`.
			isResourceTypeName := elmType == "pulumi.Resource" || elmType == "pulumi.ProviderResource"
			if strings.HasPrefix(elmType, "pulumi.") && !isResourceTypeName {
				if elmType == "pulumi.Any" {
					return "pulumi.Map"
				}
				return elmType + "Map"
			}
			return "map[string]" + elmType
		}
		return "map[string]interface{}"
	case *model.MapType:
		valType := g.argumentTypeName(destType.ElementType, isInput)
		if isInput {
			trimmedType := strings.TrimPrefix(valType, "pulumi.")
			return fmt.Sprintf("pulumi.%sMap", Title(trimmedType))
		}
		return "map[string]" + valType
	case *model.ListType:
		// The Go SDK has no typed array or array output for optional primitives, such as StringPtrArrayOutput. A list
		// of optional primitives is an untyped array, which keeps its null elements.
		if optionalPrimitive(model.ResolveOutputs(destType.ElementType)) {
			if isInput {
				return "pulumi.Array"
			}
			return "[]interface{}"
		}
		argTypeName := g.argumentTypeName(destType.ElementType, isInput)
		isResourceTypeName := argTypeName == "pulumi.Resource" || argTypeName == "pulumi.ProviderResource"
		if strings.HasPrefix(argTypeName, "pulumi.") && !isResourceTypeName {
			if argTypeName == "pulumi.Any" {
				return "pulumi.Array"
			}
			return argTypeName + "Array"
		}
		return "[]" + argTypeName
	case *model.TupleType:
		// attempt to collapse tuple types. intentionally does not use model.UnifyTypes
		// correct go code requires all types to match, or use of interface{}
		var elmType model.Type
		for i, t := range destType.ElementTypes {
			if i == 0 {
				elmType = constantsToValueTypes(t)
				continue
			}

			if !elmType.AssignableFrom(t) {
				elmType = nil
				break
			}
		}

		if elmType != nil && elmType != model.NoneType {
			argTypeName := g.argumentTypeName(elmType, isInput)
			isResourceTypeName := argTypeName == "pulumi.Resource" || argTypeName == "pulumi.ProviderResource"
			if strings.HasPrefix(argTypeName, "pulumi.") && !isResourceTypeName {
				if argTypeName == "pulumi.Any" {
					return "pulumi.Array"
				}
				// Optional string, number, int, and bool outputs are pointer outputs
				// (StringPtrOutput and the other Ptr outputs). They do not implement
				// the non-pointer input interface, and the SDK has no pointer-element
				// array type such as StringPtrArray. Optional lists, maps, and objects
				// are not pointer outputs, so they keep a typed array name.
				if optionalPrimitive(model.ResolveOutputs(elmType)) {
					return "pulumi.Array"
				}
				return argTypeName + "Array"
			}
			return "[]" + argTypeName
		}

		if isInput {
			return "pulumi.Array"
		}
		return "[]interface{}"
	case *model.OutputType:
		isInput = true
		return g.argumentTypeName(destType.ElementType, isInput)
	case *model.UnionType:
		for _, ut := range destType.ElementTypes {
			isOptional := false
			// check if the union contains none, which indicates this is an optional value
			for _, ut := range destType.ElementTypes {
				if ut.Equals(model.NoneType) {
					isOptional = true
				}
			}
			switch ut := ut.(type) {
			case *model.OpaqueType:
				if isOptional {
					res := g.argumentTypeName(ut, isInput)
					if !strings.HasPrefix(res, "pulumi.") {
						return "*" + res
					}
					return res
				}
				return g.argumentTypeName(ut, isInput)
			case *model.ConstType:
				return g.argumentTypeName(ut.Type, isInput)
			case *model.TupleType:
				return g.argumentTypeName(ut, isInput)
			case *model.MapType:
				return g.argumentTypeName(ut, isInput)
			case *model.ListType:
				return g.argumentTypeName(ut, isInput)
			case *model.ObjectType:
				return g.argumentTypeName(ut, isInput)
			case *model.OutputType:
				return g.argumentTypeName(ut, isInput)
			}
		}
		return "interface{}"
	case *model.PromiseType:
		return g.argumentTypeName(destType.ElementType, isInput)
	default:
		contract.Failf("unexpected destType type %T", destType)
	}
	return ""
}

func (g *generator) genRelativeTraversal(w io.Writer,
	traversal hcl.Traversal, parts []model.Traversable, isRootResource bool,
	typedStructRoot bool,
) {
	// When the root is a resource, invoke result, or component config
	// variable, the entire traversal chain corresponds to typed Go structs.
	// PCL may assign DynamicType to intermediate properties (e.g. with
	// SkipResourceTypechecking), but the Go SDK still generates concrete
	// types, so all property accesses must use dot notation.
	alwaysDotNotation := typedStructRoot || g.isTypedStructRoot(parts[0])

	for i, part := range traversal {
		var key cty.Value
		switch part := part.(type) {
		case hcl.TraverseAttr:
			key = cty.StringVal(part.Name)
		case hcl.TraverseIndex:
			key = part.Key
		default:
			contract.Failf("unexpected traversal part of type %T (%v)", part, part.SourceRange())
		}

		// TODO handle optionals in go
		// if model.IsOptionalType(model.GetTraversableType(parts[i])) {
		// 	g.Fgen(w, "?")
		// }

		switch key.Type() {
		case cty.String:
			if !alwaysDotNotation && g.isMapAccessTraversal(parts[i]) {
				g.genMapKeyAccess(w, parts[i], key.AsString())
			} else {
				shouldConvert := isRootResource
				// Check the traversal result (parts[i+1]) for OutputType to
				// determine if .id should become .ID().
				if i+1 < len(parts) {
					if _, ok := parts[i+1].(*model.OutputType); ok {
						shouldConvert = true
					}
				}
				if key.AsString() == "id" && shouldConvert {
					g.Fgenf(w, ".ID()")
				} else {
					g.Fgenf(w, ".%s", structFieldName(key.AsString()))
				}
			}
		case cty.Number:
			idx, _ := key.AsBigFloat().Int64()
			g.Fgenf(w, "[%d]", idx)
		default:
			contract.Failf("unexpected traversal key of type %T (%v)", key, key.AsString())
		}
	}
}

// secretOutputTypeName returns the Go output type name to use for the type
// assertion after pulumi.ToSecret or pulumi.Unsecret. It accounts for the fact
// that map[string]interface{} values produce pulumi.MapOutput at runtime, not a
// more specific typed output like pulumi.BoolMapOutput.
func (g *generator) secretOutputTypeName(expr *model.FunctionCallExpression) string {
	if model.ResolveOutputs(expr.Type()) == model.DynamicType {
		return "pulumi.Any"
	}
	// Check the Go representation of the argument. If it's map[string]interface{},
	// ToSecret returns MapOutput regardless of the PCL element type.
	argType := model.ResolveOutputs(expr.Args[0].Type())
	argGoType := g.argumentTypeName(argType, false)
	if argGoType == "map[string]interface{}" {
		return "pulumi.Map"
	}
	// If the argument has a typed Go representation (e.g. map[string]*string,
	// []int), the runtime output type follows the same shape (StringPtrMap,
	// IntArray) — infer directly rather than relying on argumentTypeName of
	// the expression's OutputType, which can lose pointer-ness.
	if suffix, ok := pulumiConverterSuffix(argGoType); ok {
		return "pulumi." + suffix
	}
	return g.argumentTypeName(expr.Type(), false)
}

// genIDConversion emits an ApplyT that parses an ID-typed output expression
// into the bool or numeric scalar `to`. It goes through ToStringOutput, which
// both IDOutput and the IDInput interface provide. Returns false for every
// other `to`, including string, where the value is assignable as is.
func (g *generator) genIDConversion(w io.Writer, from model.Expression, to model.Type) bool {
	var applier, output string
	switch to {
	case model.BoolType:
		applier, output = "strconv.ParseBool", "pulumi.BoolOutput"
	case model.IntType:
		applier, output = "strconv.Atoi", "pulumi.IntOutput"
	case model.NumberType:
		// ParseFloat takes a bit size, so it does not fit ApplyT's one-argument applier shape.
		applier = "func(id string) (float64, error) { return strconv.ParseFloat(id, 64) }"
		output = "pulumi.Float64Output"
	default:
		return false
	}
	g.importer.Import("strconv", "strconv")
	g.Fgenf(w, "%.v.ToStringOutput().ApplyT(%s).(%s)", from, applier, output)
	return true
}

// pulumiConverterSuffix maps a Go type name (e.g. "string", "*bool",
// "map[string]int", "[]string") to the corresponding suffix used in Pulumi's
// generated typed constructors and outputs (e.g. "String", "BoolPtr",
// "IntMap", "StringArray"). Returns false if the Go type has no matching
// typed converter — for example named struct types, unknown opaques, or
// pointer element types nested inside a Map/Array (no `StringPtrMapOutput`
// exists in the SDK).
func pulumiConverterSuffix(goType string) (string, bool) {
	if elm, ok := strings.CutPrefix(goType, "map[string]"); ok {
		inner, ok := pulumiScalarSuffix(elm)
		if !ok {
			return "", false
		}
		return inner + "Map", true
	}
	if elm, ok := strings.CutPrefix(goType, "[]"); ok {
		inner, ok := pulumiScalarSuffix(elm)
		if !ok {
			return "", false
		}
		return inner + "Array", true
	}
	if elm, ok := strings.CutPrefix(goType, "*"); ok {
		inner, ok := pulumiScalarSuffix(elm)
		if !ok {
			return "", false
		}
		return inner + "Ptr", true
	}
	return pulumiScalarSuffix(goType)
}

// plainCollectionConverter returns the `pulumi.To<Suffix>` helper that
// converts a plain Go slice/map value (e.g. `[]string`) into the matching
// Pulumi input type (e.g. `pulumi.StringArray`). Returns ok=false if the
// source isn't a convertible slice/map or the destination doesn't name the
// corresponding input container type.
// optionalPrimitiveListToPlain reports whether from is a list of optional
// primitives and to is a list of that same primitive. When so, it returns the
// plain Go element type and the typed array output cast to narrow into.
func optionalPrimitiveListToPlain(from, to model.Type) (goElem string, outCast string, ok bool) {
	fromList, isList := from.(*model.ListType)
	if !isList || !optionalPrimitive(model.ResolveOutputs(fromList.ElementType)) {
		return "", "", false
	}
	elem := pcl.UnwrapOption(model.ResolveOutputs(fromList.ElementType))
	toList, isList := to.(*model.ListType)
	if !isList || !toList.ElementType.Equals(elem) {
		return "", "", false
	}
	switch elem {
	case model.StringType:
		return "string", "pulumi.StringArrayOutput", true
	case model.BoolType:
		return "bool", "pulumi.BoolArrayOutput", true
	case model.IntType:
		return "int", "pulumi.IntArrayOutput", true
	case model.NumberType:
		return "float64", "pulumi.Float64ArrayOutput", true
	default:
		return "", "", false
	}
}

func plainCollectionConverter(g *generator, fromType model.Type, destTypeName string) (string, bool) {
	argGoType := g.argumentTypeName(fromType, false)
	suffix, ok := pulumiConverterSuffix(argGoType)
	if !ok {
		return "", false
	}
	if destTypeName != "pulumi."+suffix {
		return "", false
	}
	if !strings.HasSuffix(suffix, "Array") && !strings.HasSuffix(suffix, "Map") {
		return "", false
	}
	return "pulumi.To" + suffix, true
}

// pulumiScalarSuffix returns the Pulumi suffix for a scalar Go type. Only
// primitive scalars have generated Ptr/Map/Array containers in the SDK, so
// callers use this to gate composition of the compound suffixes above.
func pulumiScalarSuffix(goType string) (string, bool) {
	switch goType {
	case "string":
		return "String", true
	case "bool":
		return "Bool", true
	case "int":
		return "Int", true
	case "float64":
		return "Float64", true
	}
	return "", false
}

// isTypedStructRoot reports whether the traversable represents a root whose
// entire traversal chain corresponds to typed Go structs, even when PCL types
// some intermediate properties as DynamicType (e.g. with SkipResourceTypechecking
// or SkipInvokeTypechecking).
func (g *generator) isTypedStructRoot(t model.Traversable) bool {
	switch t := t.(type) {
	case *pcl.Resource:
		return true
	case *pcl.ReadResource:
		return true
	case *pcl.Component:
		return true
	case *pcl.ConfigVariable:
		return true
	case *pcl.LocalVariable:
		if call, ok := t.Definition.Value.(*model.FunctionCallExpression); ok && call.Name == pcl.Invoke {
			return true
		}
	}
	return false
}

// isMapAccessTraversal reports whether the given traversable represents a Go
// map type (as opposed to a struct), meaning property access must use ["key"]
// bracket notation rather than .Key dot notation.
func (g *generator) isMapAccessTraversal(t model.Traversable) bool {
	sourceType := model.GetTraversableType(t)
	sourceType = model.ResolveOutputs(sourceType)

	switch sourceType.(type) {
	case *model.MapType:
		return true
	case *model.ObjectType:
		// Schema-backed object types have corresponding Go structs with real
		// fields, so they use dot notation. Anonymous/inline object types are
		// represented as map[string]interface{} in Go and need bracket access.
		_, hasSchema := pcl.GetSchemaForType(sourceType)
		return !hasSchema
	}
	if sourceType == model.DynamicType {
		// When the traversable itself is a Type (from an intermediate traversal
		// step or missing variable reference), use dot notation as the safe
		// default. When it's a concrete value holder (e.g. a lambda parameter),
		// DynamicType means interface{} in Go, requiring bracket access.
		_, isType := t.(model.Type)
		return !isType
	}
	return false
}

// genMapKeyAccess generates Go code for accessing a key on a map, object, or
// dynamic value. It emits bracket notation and any necessary type assertions.
func (g *generator) genMapKeyAccess(w io.Writer, source model.Traversable, key string) {
	sourceType := model.GetTraversableType(source)
	sourceType = model.ResolveOutputs(sourceType)

	if sourceType == model.DynamicType {
		g.Fgenf(w, ".(map[string]interface{})[%q]", key)
		return
	}

	g.Fgenf(w, "[%q]", key)

	// Non-schema ObjectTypes are represented as map[string]interface{} in Go,
	// so map access returns interface{} and needs a type assertion.
	// MapTypes (and ObjectTypes that unify to a typed map) use typed Go maps
	// (e.g., map[string]string or pulumi.StringMap), so no assertion is needed
	// since the access already returns the correct type.
	if objType, ok := sourceType.(*model.ObjectType); ok {
		sourceGoType := g.argumentTypeName(sourceType, false)
		isTypedGoMap := strings.HasPrefix(sourceGoType, "map[string]") && sourceGoType != "map[string]interface{}"
		isNamedSDKMap := strings.HasPrefix(sourceGoType, "pulumi.") && strings.HasSuffix(sourceGoType, "Map")
		if isTypedGoMap || isNamedSDKMap {
			return
		}
		if propType, hasProp := objType.Properties[key]; hasProp {
			propType = model.ResolveOutputs(propType)
			propType = pcl.UnwrapOption(propType)
			goType := g.argumentTypeName(propType, false)
			if goType != "interface{}" {
				g.Fgenf(w, ".(%s)", goType)
			}
		}
	}
}

type nameInfo int

func (nameInfo) Format(name string) string {
	// TODO
	return name
}

// lowerExpression amends the expression with intrinsics for Go generation.
func (g *generator) lowerExpression(expr model.Expression, typ model.Type) (
	model.Expression, []any,
) {
	expr = pcl.RewritePropertyReferences(expr)
	expr, diags := pcl.RewriteApplies(expr, nameInfo(0), false /*TODO*/)
	expr, sTemps, splatDiags := g.rewriteSplat(expr, g.splatSpiller)
	expr, fTemps, forDiags := g.rewriteForExpressions(expr, g.forSpiller)

	expr, convertDiags := pcl.RewriteConversions(expr, typ)
	expr, tTemps, ternDiags := g.rewriteTernaries(expr, g.ternaryTempSpiller)
	expr, jTemps, jsonDiags := g.rewriteToJSON(expr)
	expr, oTemps, optDiags := g.rewriteOptionals(expr, g.optionalSpiller)
	expr, cTemps := g.rewriteInlineCalls(expr)

	bufferSize := len(tTemps) + len(jTemps) + len(sTemps) + len(fTemps) + len(oTemps) + len(cTemps)
	temps := slice.Prealloc[any](bufferSize)
	for _, t := range tTemps {
		temps = append(temps, t)
	}
	for _, t := range fTemps {
		temps = append(temps, t)
	}
	for _, t := range jTemps {
		temps = append(temps, t)
	}
	for _, t := range sTemps {
		temps = append(temps, t)
	}
	for _, t := range oTemps {
		temps = append(temps, t)
	}
	for _, t := range cTemps {
		temps = append(temps, t)
	}
	diags = append(diags, convertDiags...)
	diags = append(diags, ternDiags...)
	diags = append(diags, jsonDiags...)
	diags = append(diags, splatDiags...)
	diags = append(diags, forDiags...)
	diags = append(diags, optDiags...)
	g.diagnostics = g.diagnostics.Extend(diags)
	return expr, temps
}

func (g *generator) genNYI(w io.Writer, reason string, vs ...any) {
	message := "not yet implemented: " + fmt.Sprintf(reason, vs...)
	g.diagnostics = append(g.diagnostics, &hcl.Diagnostic{
		Severity: hcl.DiagWarning,
		Summary:  message,
		Detail:   message,
	})
	g.Fgenf(w, "\"TODO: %s\"", fmt.Sprintf(reason, vs...))
}

func (g *generator) genApply(w io.Writer, expr *model.FunctionCallExpression) {
	// Extract the list of outputs and the continuation expression from the `__apply` arguments.
	applyArgs, then := pcl.ParseApplyCall(expr)
	if source, accessor, ok := g.outputPropertyProjection(applyArgs, then); ok {
		g.Fgenf(w, "%.v.%s()", source, accessor)
		return
	}
	isInput := false
	retType := g.argumentTypeName(then.Signature.ReturnType, isInput)
	// TODO account for outputs in other namespaces like aws
	// TODO[pulumi/pulumi#8453] incomplete pattern code below.
	var typeAssertion string
	switch retType {
	case "interface{}":
		typeAssertion = ".(pulumi.AnyOutput)"
	case "[]string":
		typeAssertion = ".(pulumi.StringArrayOutput)"
	default:
		// For map and list types the string form (e.g. "map[string]bool", "[]float64") cannot
		// be turned into a valid pulumi output type via simple string manipulation, so use
		// deferredOutputCastTypeParameter which already knows the correct names.
		unwrappedRet := pcl.UnwrapOption(then.Signature.ReturnType)
		_, isMap := unwrappedRet.(*model.MapType)
		_, isList := unwrappedRet.(*model.ListType)
		if isMap || isList {
			typeAssertion = ".(" + deferredOutputCastTypeParameter(then.Signature.ReturnType) + ")"
		} else {
			if after, ok := strings.CutPrefix(retType, "*"); ok {
				retType = Title(after) + "Ptr"
			}
			typeAssertion = fmt.Sprintf(".(%sOutput)", retType)
			if !strings.Contains(retType, ".") {
				typeAssertion = fmt.Sprintf(".(pulumi.%sOutput)", Title(retType))
			}
		}
	}

	if len(applyArgs) == 1 {
		// If we only have a single output, just generate a normal `.Apply`
		g.Fgenf(w, "%.v.ApplyT(%.v)%s", applyArgs[0], then, typeAssertion)
	} else {
		g.Fgenf(w, "pulumi.All(%.v", applyArgs[0])
		applyArgs = applyArgs[1:]
		for _, a := range applyArgs {
			g.Fgenf(w, ",%.v", a)
		}
		allApplyThen, typeConvDecls := g.rewriteThenForAllApply(then)
		g.Fgenf(w, ").ApplyT(")
		g.genAnonymousFunctionExpression(w, allApplyThen, typeConvDecls, true)
		g.Fgenf(w, ")%s", typeAssertion)
	}
}

// outputPropertyProjection recognizes applies that only project a single property from an object output and returns the
// generated Go SDK accessor for that property, if one exists. For example, it replaces
//
//	output.ApplyT(func(v T) (U, error) { return v.Property, nil }).(UOutput)
//
// with output.Property().
func (g *generator) outputPropertyProjection(
	applyArgs []model.Expression,
	then *model.AnonymousFunctionExpression,
) (model.Expression, string, bool) {
	if len(applyArgs) != 1 || len(then.Parameters) != 1 {
		return nil, "", false
	}
	if _, ok := applyArgs[0].Type().(*model.OutputType); !ok {
		return nil, "", false
	}

	var rel hcl.Traversal
	switch body := then.Body.(type) {
	case *model.ScopeTraversalExpression:
		if len(body.Parts) != 2 || body.Parts[0] != then.Parameters[0] {
			return nil, "", false
		}
		rel = body.Traversal.SimpleSplit().Rel
	case *model.RelativeTraversalExpression:
		// Output-producing invokes use the callback parameter as the source of a relative traversal.
		source, ok := body.Source.(*model.ScopeTraversalExpression)
		if !ok || len(source.Parts) != 1 || source.Parts[0] != then.Parameters[0] || len(body.Parts) != 2 {
			return nil, "", false
		}
		rel = body.Traversal
	default:
		return nil, "", false
	}
	if len(rel) != 1 {
		return nil, "", false
	}
	attr, ok := rel[0].(hcl.TraverseAttr)
	if !ok {
		return nil, "", false
	}

	argType := model.ResolveOutputs(applyArgs[0].Type())
	optionalObjectOutput := model.IsOptionalType(argType)
	argType = pcl.UnwrapOption(argType)
	objectType, ok := argType.(*model.ObjectType)
	if !ok {
		return nil, "", false
	}
	schemaType, ok := pcl.GetSchemaForType(objectType)
	if !ok {
		return nil, "", false
	}
	schemaObject, ok := schemaType.(*schema.ObjectType)
	if !ok {
		return nil, "", false
	}
	if _, ok := schemaObject.Property(attr.Name); !ok {
		return nil, "", false
	}

	owner := schemaObject.PackageReference
	if owner == nil {
		return nil, "", false
	}
	goInfo := goPackageInfo(owner)
	mod := tokenToPackage(owner, goInfo.ModuleToPackage, schemaObject.Token)
	pkg, ok := g.contexts[owner.Name()][mod]
	if !ok {
		return nil, "", false
	}
	receiver := regularOutputReceiver
	if optionalObjectOutput {
		receiver = pointerOutputReceiver
	}
	if !pkg.supportsOutputPropertyAccessors(schemaObject, receiver) {
		return nil, "", false
	}
	return applyArgs[0], outputPropertyAccessorName(attr.Name, receiver), true
}

// rewriteThenForAllApply rewrites an apply func after a .All replacing params with []interface{}
// other languages like javascript take advantage of destructuring to simplify All.Apply
// by generating something like [a1, a2, a3]
// Go doesn't support this syntax so we create a set of var decls with type assertions
// to prepend to the body: a1 := _args[0].(string) ... etc.
func (g *generator) rewriteThenForAllApply(
	then *model.AnonymousFunctionExpression,
) (*model.AnonymousFunctionExpression, []string) {
	typeConvDecls := slice.Prealloc[string](len(then.Parameters))
	for i, v := range then.Parameters {
		typ := g.argumentTypeName(v.VariableType, false)
		decl := fmt.Sprintf("%s := _args[%d].(%s)", v.Name, i, typ)
		typeConvDecls = append(typeConvDecls, decl)
	}

	// dummy type that will produce []interface{} for argumentTypeName
	interfaceArrayType := model.NewTupleType(model.BoolType, model.StringType, model.IntType)

	then.Parameters = []*model.Variable{{
		Name:         "_args",
		VariableType: interfaceArrayType,
	}}
	then.Signature.Parameters = []model.Parameter{{
		Name: "_args",
		Type: interfaceArrayType,
	}}

	return then, typeConvDecls
}

// Writes a Go string literal.
// The literal will be a raw string literal if allowRaw is true
// and the string is long enough to benefit from it.
func (g *generator) genStringLiteral(w io.Writer, v string, allowRaw bool) {
	// If the string is longer than 50 characters,
	// contains at least 5 newlines,
	// and does not contain a backtick,
	// use a backtick string literal for readability.
	canBeRaw := len(v) > 50 &&
		strings.Count(v, "\n") >= 5 &&
		!strings.Contains(v, "`")
	if allowRaw && canBeRaw {
		fmt.Fprintf(w, "`%s`", v)
		return
	}

	g.Fgen(w, strconv.Quote(v))
}

//nolint:lll
func isInputty(destType model.Type) bool {
	// TODO this needs to be more robust, likely the inverse of:
	// https://github.com/pulumi/pulumi/blob/5330c97684cad78bcc60d8867f1b28704bd8a555/pkg/codegen/hcl2/model/type_eventuals.go#L244
	switch destType := destType.(type) {
	case *model.UnionType:
		for _, t := range destType.ElementTypes {
			if _, ok := t.(*model.OutputType); ok {
				return true
			}
		}
	case *model.OutputType:
		return true
	}
	return false
}

func (g *generator) literalKey(x model.Expression) (string, bool) {
	var strKey string
	switch x := x.(type) {
	case *model.LiteralValueExpression:
		if model.StringType.AssignableFrom(x.Type()) {
			strKey = x.Value.AsString()
			break
		}
		var buf bytes.Buffer
		g.GenLiteralValueExpression(&buf, x)
		return buf.String(), true
	case *model.TemplateExpression:
		if len(x.Parts) == 1 {
			if lit, ok := x.Parts[0].(*model.LiteralValueExpression); ok && model.StringType.AssignableFrom(lit.Type()) {
				strKey = lit.Value.AsString()
				break
			}
		}
		return "", false
	default:
		return "", false
	}

	return strKey, true
}

// functionName computes the go package, module, and name for the given function token.
func (g *generator) functionName(tokenArg model.Expression) (string, string, string, hcl.Diagnostics) {
	token := tokenArg.(*model.TemplateExpression).Parts[0].(*model.LiteralValueExpression).Value.AsString()
	tokenRange := tokenArg.SyntaxNode().Range()

	// Compute the resource type from the Pulumi type token.
	pkg, _, member, diagnostics := pcl.DecomposeToken(token, tokenRange)
	module := g.resolveModule(token)
	if strings.HasPrefix(member, "get") {
		if g.useLookupInvokeForm(token) {
			member = strings.Replace(member, "get", "lookup", 1)
		}
	}
	modOrAlias := g.getModOrAlias(pkg, module, module)
	mod := strings.ReplaceAll(modOrAlias, "/", ".")
	return goPackage(pkg), mod, Title(member), diagnostics
}

var functionPackages = map[string][]string{
	"join":             {"strings"},
	"readFile":         {"os"},
	"filebase64":       {"encoding/base64", "os"},
	"toBase64":         {"encoding/base64"},
	"fromBase64":       {"encoding/base64"},
	"toJSON":           {"encoding/json"},
	"sha1":             {"crypto/sha1", "encoding/hex"},
	"filebase64sha256": {"crypto/sha256", "os"},
	"cwd":              {"os"},
	"singleOrNone":     {"fmt"},
}

func (g *generator) genFunctionPackages(x *model.FunctionCallExpression) []string {
	if x.Name == "length" && len(x.Args) == 1 {
		if model.ResolveOutputs(x.Args[0].Type()).Equals(model.StringType) {
			return []string{"github.com/rivo/uniseg"}
		}
	}
	return functionPackages[x.Name]
}

// isResourceReference reports whether t is the type of a resource or of a schema property that
// references a resource type.
func isResourceReference(t model.Type) bool {
	obj, ok := model.ResolveOutputs(t).(*model.ObjectType)
	if !ok {
		return false
	}
	if _, ok := model.GetObjectTypeAnnotation[*schema.ResourceType](obj); ok {
		return true
	}
	_, ok = model.GetObjectTypeAnnotation[*pcl.ResourceAnnotation](obj)
	return ok
}
