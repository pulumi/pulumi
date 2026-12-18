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
	"maps"
	"slices"
	"strings"

	mapset "github.com/deckarep/golang-set/v2"

	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/pulumi/pulumi/pkg/v3/codegen"
	"github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/model"
	"github.com/pulumi/pulumi/pkg/v3/codegen/hcl2/syntax"
	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/convert"
)

func baseResourceSyntax(node BaseResource) *hclsyntax.Block {
	switch node := node.(type) {
	case *Resource:
		return node.syntax
	case *ReadResource:
		return node.syntax
	default:
		contract.Failf("unexpected base resource type %T", node)
		return nil
	}
}

func (b *binder) bindResource(ctx context.Context, node *Resource) hcl.Diagnostics {
	typeDiags := b.bindResourceTypes(ctx, node)

	bodyDiags := b.bindResourceBody(node)

	diagnostics := slices.Concat(typeDiags, bodyDiags)

	return diagnostics
}

func (b *binder) resolveSchemaResourceForBind(
	ctx context.Context,
	token string,
	tokenRange hcl.Range,
	allowProviderToken bool,
	allowComponent bool,
	makeResourceDynamic func(),
) (*schema.Resource, string, hcl.Diagnostics) {
	pkg, module, name, diagnostics := DecomposeToken(token, tokenRange)
	if diagnostics.HasErrors() {
		return nil, token, diagnostics
	}

	isProvider := false
	if pkg == "pulumi" && module == "providers" {
		if !allowProviderToken {
			return nil, token, hcl.Diagnostics{errorf(tokenRange, "provider resources cannot be read: '%s'", token)}
		}
		pkg, isProvider = name, true
	}

	var pkgSchema *packageSchema
	var err error
	// It is important that we call `loadPackageSchema`/`loadPackageSchemaFromDescriptor`
	// instead of `getPackageSchema` here  because the version may be wrong. When the version should not be empty,
	// `loadPackageSchema` will load the default version while `getPackageSchema` will
	// simply fail. We can't give a populated version field since we have not processed
	// the body, and thus the version yet.
	if packageDescriptor, ok := b.packageDescriptors[pkg]; ok {
		pkgSchema, err = b.options.packageCache.loadPackageSchemaFromDescriptor(ctx, b.options.loader, packageDescriptor)
	} else {
		pkgSchema, err = b.options.packageCache.loadPackageSchema(ctx, b.options.loader, pkg, "", "")
	}
	if err != nil {
		e := unknownPackage(pkg, tokenRange)
		e.Detail = err.Error()

		if b.options.skipResourceTypecheck {
			makeResourceDynamic()
			return nil, token, hcl.Diagnostics{asWarningDiagnostic(e)}
		}

		return nil, token, hcl.Diagnostics{e}
	}

	var res *schema.Resource
	if isProvider {
		r, err := pkgSchema.schema.Provider()
		if err != nil {
			if b.options.skipResourceTypecheck {
				makeResourceDynamic()
				return nil, token, diagnostics
			}
			return nil, token, hcl.Diagnostics{resourceLoadError(token, err, tokenRange)}
		}
		res = r
	} else {
		r, tk, ok, err := pkgSchema.LookupResource(token)
		if err != nil {
			if b.options.skipResourceTypecheck {
				makeResourceDynamic()
				return nil, token, diagnostics
			}

			return nil, token, hcl.Diagnostics{resourceLoadError(token, err, tokenRange)}
		} else if !ok {
			if b.options.skipResourceTypecheck {
				makeResourceDynamic()
				return nil, token, diagnostics
			}

			return nil, token, hcl.Diagnostics{unknownResourceType(token, tokenRange)}
		}
		res = r
		// For pulumi built-in resources (e.g. pulumi:pulumi:StackReference), canonicalizeToken
		// strips the module to produce "pulumi::StackReference" because TokenToModule returns ""
		// for the pulumi:pulumi module. Reconstruct the full token from the decomposed parts.
		if pkg == pulumiPackage {
			token = fmt.Sprintf("%s:%s:%s", pkg, module, name)
		} else {
			token = tk
		}
	}

	if !allowComponent && res.IsComponent {
		return nil, token, hcl.Diagnostics{componentResourceCannotBeRead(token, tokenRange)}
	}

	return res, token, diagnostics
}

func (b *binder) computeBaseResourceInputOutputTypes(
	node BaseResource,
	inputProperties []*schema.Property,
	properties []*schema.Property,
) (model.Type, model.Type, []*schema.Property) {
	// Create input and output types for the schema.
	// first reduce property types which are unions of objects into just an object when possible
	reducedInputProperties := b.resolveBaseResourceInputUnionTypes(node, inputProperties)
	inputObjectType := &schema.ObjectType{Properties: reducedInputProperties}
	inputType := b.schemaTypeToType(inputObjectType)

	outputProperties := map[string]model.Type{
		"id":  model.NewOutputType(model.IDType),
		"urn": model.NewOutputType(model.StringType),
	}
	for _, prop := range properties {
		outputProperties[prop.Name] = model.NewOutputType(b.schemaTypeToType(prop.Type))
	}
	outputType := model.NewObjectType(
		outputProperties,
		&ResourceAnnotation{node},
		&schema.ObjectType{Properties: properties},
	)

	findTransitivePackageReferences := func(schemaType schema.Type) {
		if objectType, ok := schemaType.(*schema.ObjectType); ok && objectType.PackageReference != nil {
			ref := objectType.PackageReference
			if _, found := b.referencedPackages[ref.Name()]; !found {
				b.referencedPackages[ref.Name()] = ref
			}
		}
	}
	codegen.VisitTypeClosure(reducedInputProperties, findTransitivePackageReferences)
	codegen.VisitTypeClosure(properties, findTransitivePackageReferences)

	return inputType, outputType, reducedInputProperties
}

func annotateAttributeValue(expr model.Expression, attributeType schema.Type) model.Expression {
	if optionalType, ok := attributeType.(*schema.OptionalType); ok {
		return annotateAttributeValue(expr, optionalType.ElementType)
	}

	switch attrValue := expr.(type) {
	case *model.ObjectConsExpression:
		if schemaObjectType, ok := attributeType.(*schema.ObjectType); ok {
			schemaProperties := make(map[string]schema.Type)
			for _, schemaProperty := range schemaObjectType.Properties {
				schemaProperties[schemaProperty.Name] = schemaProperty.Type
			}

			for _, item := range attrValue.Items {
				// annotate the nested object properties
				// here when the key is a literal such as { key = <inner value> }
				keyLiteral, isLit := item.Key.(*model.LiteralValueExpression)
				if isLit {
					correspondingSchemaType, ok := schemaProperties[keyLiteral.Value.AsString()]
					if ok {
						item.Value = annotateAttributeValue(item.Value, correspondingSchemaType)
					}
				}

				// here when the key is a quoted literal such as { "key" = <inner value> }
				if templateExpression, ok := item.Key.(*model.TemplateExpression); ok && len(templateExpression.Parts) == 1 {
					if literalValue, ok := templateExpression.Parts[0].(*model.LiteralValueExpression); ok {
						if correspondingSchemaType, ok := schemaProperties[literalValue.Value.AsString()]; ok {
							item.Value = annotateAttributeValue(item.Value, correspondingSchemaType)
						}
					}
				}
			}
			return attrValue.WithType(func(attrValueType model.Type) *model.ObjectConsExpression {
				annotateObjectProperties(attrValueType, attributeType)
				return attrValue
			})
		}

		return attrValue

	case *model.TupleConsExpression:
		if schemaArrayType, ok := attributeType.(*schema.ArrayType); ok {
			elementType := schemaArrayType.ElementType
			for _, arrayExpr := range attrValue.Expressions {
				annotateAttributeValue(arrayExpr, elementType)
			}
		}

		return attrValue
	case *model.FunctionCallExpression:
		if attrValue.Name == IntrinsicConvert {
			converterArg := attrValue.Args[0]
			annotateAttributeValue(converterArg, attributeType)
		}

		return attrValue
	default:
		return expr
	}
}

func AnnotateAttributeValue(expr model.Expression, attributeType schema.Type) model.Expression {
	return annotateAttributeValue(expr, attributeType)
}

func AnnotateResourceInputs(node *Resource) {
	if node.Schema == nil {
		// skip annotations for resource which don't have a schema
		return
	}
	resourceProperties := make(map[string]*schema.Property)
	for _, property := range node.Schema.Properties {
		resourceProperties[property.Name] = property
	}

	// add type annotations to the attributes
	// and their nested objects
	for index := range node.Inputs {
		attr := node.Inputs[index]
		if property, ok := resourceProperties[attr.Name]; ok {
			node.Inputs[index] = &model.Attribute{
				Tokens: attr.Tokens,
				Name:   attr.Name,
				Syntax: attr.Syntax,
				Value:  AnnotateAttributeValue(attr.Value, property.Type),
			}
		}
	}
}

// resolveUnionOfObjects takes an object expression and its corresponding schema union type,
// then tries to find out which type from the union is the one that matches the object expression.
// We do this based on the discriminator field in the object expression.
func resolveUnionOfObjects(objectExpr *model.ObjectConsExpression, union *schema.UnionType) schema.Type {
	if objectType, ok := discriminatedObjectType(objectExpr, union); ok {
		return objectType
	}
	return union
}

// discriminatedObjectType returns the member of the union that the discriminator in the object expression selects.
//
// The discriminator property may have any primitive type, but the keys of the union's mapping are always strings.
// Values are therefore compared by their string form. If the mapping does not name the value, the member whose
// discriminator property is constant with that value is selected.
func discriminatedObjectType(
	objectExpr *model.ObjectConsExpression, union *schema.UnionType,
) (*schema.ObjectType, bool) {
	if union.Discriminator == "" {
		return nil, false
	}

	value, ok := discriminatorValue(objectExpr, union.Discriminator)
	if !ok {
		return nil, false
	}

	var members []*schema.ObjectType
	for _, t := range union.ElementTypes {
		if t, ok := codegen.UnwrapType(t).(*schema.ObjectType); ok {
			members = append(members, t)
		}
	}

	if ref, ok := union.Mapping[value]; ok {
		return mappedObjectType(members, strings.TrimPrefix(ref, "#/types/"))
	}

	for _, member := range members {
		property, ok := member.Property(union.Discriminator)
		if !ok || property.ConstValue == nil {
			continue
		}
		constant, err := convert.Convert(constCtyValue(property.ConstValue), cty.String)
		if err == nil && constant.AsString() == value {
			return member, true
		}
	}

	return nil, false
}

// mappedObjectType finds the object type that a discriminator mapping refers to. An exact token match is preferred to a
// match on only the name of the type.
func mappedObjectType(members []*schema.ObjectType, ref string) (*schema.ObjectType, bool) {
	for _, member := range members {
		if member.Token == ref {
			return member, true
		}
	}

	refToken, err := tokens.ParseTypeToken(ref)
	if err != nil {
		return nil, false
	}
	for _, member := range members {
		memberToken, err := tokens.ParseTypeToken(member.Token)
		if err == nil && memberToken.Name() == refToken.Name() {
			return member, true
		}
	}
	return nil, false
}

// discriminatorValue returns the string form of the literal assigned to the discriminator property, if there is one.
func discriminatorValue(objectExpr *model.ObjectConsExpression, discriminator string) (string, bool) {
	for _, item := range objectExpr.Items {
		key, ok := literalExprValue(item.Key)
		if !ok || !key.RawEquals(cty.StringVal(discriminator)) {
			continue
		}

		value := item.Value
		if call, ok := value.(*model.FunctionCallExpression); ok && call.Name == IntrinsicConvert {
			value = call.Args[0]
		}
		if literal, ok := literalExprValue(value); ok {
			value = &model.LiteralValueExpression{Value: literal}
		}
		return convertLiteralToString(value)
	}
	return "", false
}

// resolveInputUnions will take input expressions and their corresponding schema type,
// if the schema type is a union of objects and the input is an object, we use the
// the discriminator field to determine which object type to use and reduce the union into
// just an object type. This way program generators can easily work with the object type
// directly instead of working out which object type they should be using based on the union
func (b *binder) resolveInputUnions(
	inputs map[string]model.Expression,
	inputProperties []*schema.Property,
) []*schema.Property {
	resolvedProperties := make([]*schema.Property, len(inputProperties))
	for i, property := range inputProperties {
		resolvedType := property.Type
		if value, ok := inputs[property.Name]; ok {
			switch schemaType := codegen.UnwrapType(property.Type).(type) {
			case *schema.UnionType:
				if objectExpr, ok := value.(*model.ObjectConsExpression); ok {
					resolvedType = resolveUnionOfObjects(objectExpr, schemaType)
					switch resolvedType := resolvedType.(type) {
					case *schema.ObjectType:
						// found the corresponding object type for this PCL expression, resolve nested unions if any
						nestedInputs := map[string]model.Expression{}
						for _, item := range objectExpr.Items {
							if key, ok := literalExprValue(item.Key); ok && key.Type().Equals(cty.String) {
								nestedInputs[key.AsString()] = item.Value
							}
						}

						b.resolveInputUnions(nestedInputs, resolvedType.Properties)
					}
				}
			}
		}

		resolvedProperties[i] = &schema.Property{
			Type:                 resolvedType,
			Name:                 property.Name,
			DeprecationMessage:   property.DeprecationMessage,
			ConstValue:           property.ConstValue,
			Secret:               property.Secret,
			Plain:                property.Plain,
			Language:             property.Language,
			Comment:              property.Comment,
			DefaultValue:         property.DefaultValue,
			ReplaceOnChanges:     property.ReplaceOnChanges,
			WillReplaceOnChanges: property.WillReplaceOnChanges,
		}
	}

	return resolvedProperties
}

// bindRawBaseResourceInputs returns the raw inputs for a resource-like block. This is useful when we need to resolve
// unions of objects and reduce them to just an object when possible. The inputs contain the discriminator field whose
// value is used to determine which object type to use and thus reduce unions into objects.
func (b *binder) bindRawBaseResourceInputs(node BaseResource) map[string]model.Expression {
	inputs := map[string]model.Expression{}
	scopes := newResourceScopes(b.root, node, nil, nil)
	block, _ := model.BindBlock(baseResourceSyntax(node), scopes, b.tokens, b.options.modelOptions()...)
	for _, item := range block.Body.Items {
		switch item := item.(type) {
		case *model.Attribute:
			inputs[item.Name] = item.Value
		}
	}

	return inputs
}

// resolveBaseResourceInputUnionTypes reduces input types that are unions of objects into just an object when possible.
// We use the actual input expressions to determine which object type we should use based on discriminator fields.
func (b *binder) resolveBaseResourceInputUnionTypes(
	node BaseResource, inputProperties []*schema.Property,
) []*schema.Property {
	inputs := b.bindRawBaseResourceInputs(node)
	return b.resolveInputUnions(inputs, inputProperties)
}

func (b *binder) computeBaseResourceVariableTypeFromRange(
	node BaseResource, variableType model.Type,
) (model.Type, model.Type, model.Type, hcl.Diagnostics) {
	var diagnostics hcl.Diagnostics

	var rangeKey, rangeValue model.Type
	for _, block := range baseResourceSyntax(node).Body.Blocks {
		if block.Type != "options" {
			continue
		}
		rng, hasRange := block.Body.Attributes["range"]
		if !hasRange {
			continue
		}

		expr, _ := model.BindExpression(rng.Expr, b.root, b.tokens, b.options.modelOptions()...)
		typ := model.ResolveOutputs(expr.Type())
		if model.IsOptionalType(typ) {
			// if the range expression type is wrapped as an optional type
			// due to the range expression being a conditional.
			// unwrap it to get the actual type
			typ = unwrapOptionalType(typ)
		}

		resourceVar := &model.Variable{
			Name:         "r",
			VariableType: variableType,
		}

		switch {
		case model.InputType(model.BoolType).ConversionFrom(typ) == model.SafeConversion:
			condExpr := &model.ConditionalExpression{
				Condition:  expr,
				TrueResult: model.VariableReference(resourceVar),
				FalseResult: model.ConstantReference(&model.Constant{
					Name:          "null",
					ConstantValue: cty.NullVal(cty.DynamicPseudoType),
				}),
			}
			diags := condExpr.Typecheck(false)
			checkDiagnostics := len(diags) == 0
			if b.options.skipResourceTypecheck {
				checkDiagnostics = !diags.HasErrors()
			}
			contract.Assertf(checkDiagnostics, "failed to typecheck conditional expression: %v", diags)

			variableType = condExpr.Type()
		case model.InputType(model.NumberType).ConversionFrom(typ) == model.SafeConversion:
			functions := pulumiBuiltins(b.options)
			rangeArgs := []model.Expression{expr}
			rangeSig, _ := functions["range"].GetSignature(rangeArgs)

			rangeExpr := &model.ForExpression{
				ValueVariable: &model.Variable{
					Name:         "_",
					VariableType: model.NumberType,
				},
				Collection: &model.FunctionCallExpression{
					Name:      "range",
					Signature: rangeSig,
					Args:      rangeArgs,
				},
				Value: model.VariableReference(resourceVar),
			}
			diags := rangeExpr.Typecheck(false)
			checkDiagnostics := len(diags) == 0
			if b.options.skipResourceTypecheck {
				checkDiagnostics = !diags.HasErrors()
			}
			contract.Assertf(checkDiagnostics, "failed to typecheck range expression: %v", diags)

			rangeValue = model.IntType
			variableType = rangeExpr.Type()
		default:
			strictCollectionType := !b.options.skipRangeTypecheck
			rk, rv, diags := model.GetCollectionTypes(typ, rng.Range(), strictCollectionType)
			rangeKey, rangeValue, diagnostics = rk, rv, append(diagnostics, diags...)
			keyVariable := &model.Variable{
				Name:         "__key",
				VariableType: rangeKey,
			}
			iterationExpr := &model.ForExpression{
				KeyVariable: keyVariable,
				ValueVariable: &model.Variable{
					Name:         "_",
					VariableType: rangeValue,
				},
				Collection:                   expr,
				Value:                        model.VariableReference(resourceVar),
				StrictCollectionTypechecking: strictCollectionType,
			}
			// When iterating over a map or object, preserve the key so the
			// resulting collection is a map indexed by string rather than a
			// list indexed by number.
			if rangeKey == model.StringType {
				iterationExpr.Key = model.VariableReference(keyVariable)
			}
			diags = iterationExpr.Typecheck(false)
			contract.Ignore(diags) // Any relevant diagnostics were reported by GetCollectionTypes.

			variableType = iterationExpr.Type()
		}
	}

	return variableType, rangeKey, rangeValue, diagnostics
}

func (b *binder) bindAndCollectBaseResourceBlock(
	node BaseResource, rangeKey, rangeValue model.Type,
) (*model.Block, []*model.Attribute, *model.Block, string, hcl.Diagnostics) {
	var diagnostics hcl.Diagnostics

	scopes := newResourceScopes(b.root, node, rangeKey, rangeValue)
	block, blockDiags := model.BindBlock(baseResourceSyntax(node), scopes, b.tokens, b.options.modelOptions()...)
	for _, diag := range blockDiags {
		if b.options.skipResourceTypecheck && diag.Severity == hcl.DiagError {
			// If we are skipping resource type-checking, convert errors to warnings.
			diag.Severity = hcl.DiagWarning
		}
	}
	diagnostics = append(diagnostics, blockDiags...)

	var logicalName string
	var options *model.Block
	inputs := slice.Prealloc[*model.Attribute](len(block.Body.Items))
	for _, item := range block.Body.Items {
		switch item := item.(type) {
		case *model.Attribute:
			if item.Name == LogicalNamePropertyKey {
				name, lDiags := getStringAttrValue(item)
				if lDiags != nil {
					diagnostics = diagnostics.Append(lDiags)
				} else {
					logicalName = name
				}
				continue
			}
			inputs = append(inputs, item)
		case *model.Block:
			switch item.Type {
			case "options":
				if options != nil {
					diagnostics = append(diagnostics, duplicateBlock(item.Type, item.Syntax.TypeRange))
				} else {
					options = item
				}
			default:
				diagnostics = append(diagnostics, unsupportedBlock(item.Type, item.Syntax.TypeRange))
			}
		}
	}

	inputs, expandDiags := expandQuotedProperties(inputs)
	diagnostics = append(diagnostics, expandDiags...)

	return block, inputs, options, logicalName, diagnostics
}

// expandQuotedProperties replaces the QuotedPropertiesKey attribute in attrs with one attribute for each of its
// items, named by the item's key. A name set both directly and under QuotedPropertiesKey is an error.
func expandQuotedProperties(attrs []*model.Attribute) ([]*model.Attribute, hcl.Diagnostics) {
	var diagnostics hcl.Diagnostics
	expanded := slice.Prealloc[*model.Attribute](len(attrs))
	seen := map[string]bool{}
	add := func(attr *model.Attribute) {
		if seen[attr.Name] {
			diagnostics = append(diagnostics, duplicateAttribute(attr.Name, attr.Syntax.NameRange))
			return
		}
		seen[attr.Name] = true
		expanded = append(expanded, attr)
	}

	var quoted []*model.Attribute
	for _, attr := range attrs {
		if attr.Name == QuotedPropertiesKey {
			quoted = append(quoted, attr)
			continue
		}
		add(attr)
	}

	for _, attr := range quoted {
		object, ok := attr.Value.(*model.ObjectConsExpression)
		if !ok {
			diagnostics = append(diagnostics, errorf(attr.Value.SyntaxNode().Range(),
				"attribute '%v' must be an object literal", QuotedPropertiesKey))
			continue
		}
		for _, item := range object.Items {
			keyRange := item.Key.SyntaxNode().Range()
			name := LiteralValueString(item.Key)
			if name == "" {
				diagnostics = append(diagnostics, errorf(keyRange,
					"the keys of attribute '%v' must be non-empty string literals", QuotedPropertiesKey))
				continue
			}
			value, _ := item.Value.SyntaxNode().(hclsyntax.Expression)
			add(&model.Attribute{
				Syntax: &hclsyntax.Attribute{
					Name:      name,
					Expr:      value,
					SrcRange:  hcl.RangeBetween(keyRange, item.Value.SyntaxNode().Range()),
					NameRange: keyRange,
				},
				Name:  name,
				Value: item.Value,
			})
		}
	}

	return expanded, diagnostics
}

// propertyValueHint names the values a property admits when its schema restricts them to a
// constant or to the members of an enum.
func propertyValueHint(property *schema.Property) string {
	if property.ConstValue != nil {
		return fmt.Sprintf("; the attribute must be the constant %#v", property.ConstValue)
	}
	if enum, ok := codegen.UnwrapType(property.Type).(*schema.EnumType); ok {
		values := make([]string, len(enum.Elements))
		for i, element := range enum.Elements {
			values[i] = fmt.Sprintf("%#v", element.Value)
		}
		return "; the attribute must be one of " + strings.Join(values, ", ")
	}
	return ""
}

func (b *binder) typecheckBaseResourceAttributes(
	inputType model.Type,
	inputs []*model.Attribute,
	resourceProperties map[string]*schema.Property,
	token string,
	block *model.Block,
) hcl.Diagnostics {
	var diagnostics hcl.Diagnostics

	objectType, ok := inputType.(*model.ObjectType)
	if !ok {
		return diagnostics
	}

	diag := func(d *hcl.Diagnostic) {
		if b.options.skipResourceTypecheck && d.Severity == hcl.DiagError {
			d.Severity = hcl.DiagWarning
		}
		diagnostics = append(diagnostics, d)
	}
	attrNames := mapset.NewSet[string]()
	for _, attr := range inputs {
		attrNames.Add(attr.Name)

		if typ, ok := objectType.Properties[attr.Name]; ok {
			conversion := typ.ConversionFrom(attr.Value.Type())
			if !conversion.Exists() {
				if property, ok := resourceProperties[attr.Name]; ok {
					attributeRange := attr.Value.SyntaxNode().Range()
					diag(&hcl.Diagnostic{
						Severity: hcl.DiagError,
						Subject:  &attributeRange,
						Detail: fmt.Sprintf("Cannot assign value %s to attribute of type %q for resource %q%s",
							attr.Value.Type().Pretty().String(),
							property.Type.String(),
							token,
							propertyValueHint(property)),
					})
				}
			}
		} else {
			diag(unsupportedAttribute(attr.Name, attr.Syntax.NameRange))
		}
	}

	for _, k := range slices.Sorted(maps.Keys(objectType.Properties)) {
		typ := objectType.Properties[k]
		if model.IsOptionalType(typ) || attrNames.Contains(k) {
			// The type is present or optional. No error.
			continue
		}
		if model.IsConstType(objectType.Properties[k]) {
			// The type is const, so the value is implied. No error.
			continue
		}
		diag(missingRequiredAttribute(k, block.Body.Syntax.MissingItemRange()))
	}

	return diagnostics
}

// bindResourceTypes binds the input and output types for a resource.
func (b *binder) bindResourceTypes(ctx context.Context, node *Resource) hcl.Diagnostics {
	// Set the input and output types to dynamic by default.
	node.InputType, node.OutputType = model.DynamicType, model.DynamicType

	token, tokenRange := node.GetToken()

	makeResourceDynamic := func() {
		// make the inputs and outputs of the resource dynamic
		node.token = token
		node.OutputType = model.DynamicType
		inferredInputProperties := map[string]model.Type{}
		for _, attr := range node.Inputs {
			inferredInputProperties[attr.Name] = attr.Type()
		}
		node.InputType = model.NewObjectType(inferredInputProperties)
	}

	res, resolvedToken, diagnostics := b.resolveSchemaResourceForBind(
		ctx, token, tokenRange, true, true, makeResourceDynamic)
	if diagnostics.HasErrors() || res == nil {
		return diagnostics
	}

	node.Schema = res
	node.token = resolvedToken
	node.InputType, node.OutputType, _ = b.computeBaseResourceInputOutputTypes(node, res.InputProperties, res.Properties)

	return diagnostics
}

// ResourceAnnotation is a type that can be used to annotate ObjectTypes that represent resources with their
// corresponding Resource node. We define a wrapper type that does not implement any interfaces so as to reduce the
// chance of the annotation being plucked out by an interface-type query by accident.
type ResourceAnnotation struct {
	Node BaseResource
}

type resourceScopes struct {
	root      *model.Scope
	withRange *model.Scope
	resource  BaseResource
}

func newResourceScopes(root *model.Scope, resource BaseResource, rangeKey, rangeValue model.Type) model.Scopes {
	scopes := &resourceScopes{
		root:      root,
		withRange: root,
		resource:  resource,
	}
	if rangeValue != nil {
		properties := map[string]model.Type{
			"value": rangeValue,
		}
		if rangeKey != nil {
			properties["key"] = rangeKey
		}

		scopes.withRange = root.Push(syntax.None)
		scopes.withRange.Define("range", &model.Variable{
			Name:         "range",
			VariableType: model.NewObjectType(properties),
		})
	}
	return scopes
}

func (s *resourceScopes) GetScopesForBlock(block *hclsyntax.Block) (model.Scopes, hcl.Diagnostics) {
	if block.Type == "options" {
		return &optionsScopes{
			root:     s.root,
			resource: s.resource,
		}, nil
	}
	return model.StaticScope(s.withRange), nil
}

func (s *resourceScopes) GetScopeForAttribute(attr *hclsyntax.Attribute) (*model.Scope, hcl.Diagnostics) {
	return s.withRange, nil
}

type optionsScopes struct {
	root     *model.Scope
	resource BaseResource
}

func (s *optionsScopes) GetScopesForBlock(block *hclsyntax.Block) (model.Scopes, hcl.Diagnostics) {
	return model.StaticScope(s.root), nil
}

func (s *optionsScopes) GetScopeForAttribute(attr *hclsyntax.Attribute) (*model.Scope, hcl.Diagnostics) {
	switch attr.Name {
	case "ignoreChanges", "hideDiffs", "replaceOnChanges", "additionalSecretOutputs":
		if s.resource == nil {
			return s.root, nil
		}
		propertyTypes := []model.Type{s.resource.GetInputType()}
		if attr.Name == "hideDiffs" {
			// Diffs can be reported against inputs or outputs. Define outputs first so that they take precedence:
			// Define does not overwrite an existing definition.
			propertyTypes = []model.Type{s.resource.GetOutputType(), s.resource.GetInputType()}
		}
		scope := model.NewRootScope(syntax.None)
		quoted := map[string]model.Type{}
		for _, propertyType := range propertyTypes {
			obj, ok := model.ResolveOutputs(propertyType).(*model.ObjectType)
			if !ok {
				return nil, nil
			}
			for k, t := range obj.Properties {
				scope.Define(k, &ResourceProperty{
					Path:         hcl.Traversal{hcl.TraverseRoot{Name: k}},
					PropertyType: t,
				})
				if _, ok := quoted[k]; !ok {
					quoted[k] = t
				}
			}
		}
		scope.Define(QuotedPropertiesKey, &quotedResourceProperties{properties: model.NewObjectType(quoted)})
		return scope, nil
	default:
		return s.root, nil
	}
}

func bindResourceOptions(options *model.Block) (*ResourceOptions, hcl.Diagnostics) {
	resourceOptions := &ResourceOptions{}
	var diagnostics hcl.Diagnostics
	for _, item := range options.Body.Items {
		switch item := item.(type) {
		case *model.Attribute:
			var t model.Type
			switch item.Name {
			case "aliases":
				t = model.NewListType(AliasType)
				resourceOptions.Aliases = item.Value
			case "range":
				t = model.NewUnionType(model.BoolType, model.NumberType, model.NewListType(model.DynamicType),
					model.NewMapType(model.DynamicType))
				resourceOptions.Range = item.Value
			case "parent":
				t = model.DynamicType
				resourceOptions.Parent = item.Value
			case "provider":
				t = model.DynamicType
				resourceOptions.Provider = item.Value
			case "providers":
				t = model.NewUnionType(model.NewMapType(model.DynamicType), model.NewListType(model.DynamicType))
				resourceOptions.Providers = item.Value
			case "dependsOn":
				t = model.NewListType(model.DynamicType)
				resourceOptions.DependsOn = item.Value
			case "protect":
				t = model.BoolType
				resourceOptions.Protect = item.Value
			case "retainOnDelete":
				t = model.BoolType
				resourceOptions.RetainOnDelete = item.Value
			case "ignoreChanges":
				t = model.NewListType(ResourcePropertyType)
				resourceOptions.IgnoreChanges = item.Value
			case "hideDiffs":
				t = model.NewListType(ResourcePropertyType)
				resourceOptions.HideDiffs = item.Value
			case "replaceOnChanges":
				t = model.NewListType(ResourcePropertyType)
				resourceOptions.ReplaceOnChanges = item.Value
			case "deleteBeforeReplace":
				t = model.BoolType
				resourceOptions.DeleteBeforeReplace = item.Value
			case "additionalSecretOutputs":
				t = model.NewListType(ResourcePropertyType)
				resourceOptions.AdditionalSecretOutputs = item.Value
			case "version":
				t = model.StringType
				resourceOptions.Version = item.Value
			case "customTimeouts":
				t = CustomTimeoutsType
				resourceOptions.CustomTimeouts = item.Value
			case "pluginDownloadURL":
				t = model.StringType
				resourceOptions.PluginDownloadURL = item.Value
			case "deletedWith":
				t = model.DynamicType
				resourceOptions.DeletedWith = item.Value
			case "replaceWith":
				t = model.NewListType(model.DynamicType)
				resourceOptions.ReplaceWith = item.Value
			case "import":
				t = model.StringType
				resourceOptions.ImportID = item.Value
			case "replacementTrigger":
				t = model.DynamicType
				resourceOptions.ReplacementTrigger = NewConvertCall(item.Value, t)
			case "envVarMappings":
				t = model.NewMapType(model.StringType)
				resourceOptions.EnvVarMappings = item.Value
			case "hooks":
				// hooks is an object mapping hook type names to lists of named hook references.
				resourceOptions.Hooks = item.Value
				const invalidHooksMsg = "hooks option must be an object mapping hook names to lists of hook references"
				validHookTypes := []string{
					"beforeCreate", "afterCreate",
					"beforeUpdate", "afterUpdate",
					"beforeDelete", "afterDelete",
					"onError",
				}
				obj, isObj := item.Value.(*model.ObjectConsExpression)
				if !isObj {
					diagnostics = append(diagnostics, &hcl.Diagnostic{
						Severity: hcl.DiagError,
						Summary:  invalidHooksMsg,
						Subject:  item.Value.SyntaxNode().Range().Ptr(),
					})
					continue
				}
				for _, kv := range obj.Items {
					key, keyDiags := kv.Key.Evaluate(&hcl.EvalContext{})
					if keyDiags.HasErrors() || key.Type() != cty.String {
						continue
					}
					hookType := key.AsString()
					if !slices.Contains(validHookTypes, hookType) {
						diagnostics = append(diagnostics, &hcl.Diagnostic{
							Severity: hcl.DiagError,
							Summary:  fmt.Sprintf("unknown hook name '%s'", hookType),
							Subject:  kv.Key.SyntaxNode().Range().Ptr(),
						})
					}
					list, isList := kv.Value.(*model.TupleConsExpression)
					if !isList {
						diagnostics = append(diagnostics, &hcl.Diagnostic{
							Severity: hcl.DiagError,
							Summary:  invalidHooksMsg,
							Subject:  kv.Value.SyntaxNode().Range().Ptr(),
						})
						continue
					}
					// The kind of each referenced hook must match the binding: `onError` takes
					// error hooks, the lifecycle bindings take resource hooks.
					for _, expr := range list.Expressions {
						trav, isTrav := expr.(*model.ScopeTraversalExpression)
						if !isTrav || len(trav.Parts) == 0 {
							continue
						}
						hook, isHook := trav.Parts[0].(*Hook)
						if !isHook {
							continue
						}
						wantKind := HookKindResource
						if hookType == "onError" {
							wantKind = HookKindError
						}
						if hook.Kind != wantKind {
							diagnostics = append(diagnostics, &hcl.Diagnostic{
								Severity: hcl.DiagError,
								Summary: fmt.Sprintf("cannot bind %s hook '%s' to '%s'",
									hook.Kind, hook.Name(), hookType),
								Subject: expr.SyntaxNode().Range().Ptr(),
							})
						}
					}
				}
				continue // skip generic type check; structural validation is done above
			default:
				diagnostics = append(diagnostics, unsupportedAttribute(item.Name, item.Syntax.NameRange))
				continue
			}
			if model.InputType(t).ConversionFrom(item.Value.Type()) == model.NoConversion {
				diagnostics = append(diagnostics, model.ExprNotConvertible(model.InputType(t), item.Value))
			}
		case *model.Block:
			diagnostics = append(diagnostics, unsupportedBlock(item.Type, item.Syntax.TypeRange))
		}
	}
	return resourceOptions, diagnostics
}

// unwrapOptionalType returns T from an optional type that is modelled as Union[T, None] or Union[None, T]
// if the input type is not optional, it returns the input type as is.
func unwrapOptionalType(t model.Type) model.Type {
	if union, ok := t.(*model.UnionType); ok && len(union.ElementTypes) == 2 {
		if union.ElementTypes[0] == model.NoneType {
			return union.ElementTypes[1]
		} else if union.ElementTypes[1] == model.NoneType {
			return union.ElementTypes[0]
		}
	}
	return t
}

// bindResourceBody binds the body of a resource.
func (b *binder) bindResourceBody(node *Resource) hcl.Diagnostics {
	var diagnostics hcl.Diagnostics

	// Allow for lenient traversal when we choose to skip resource type-checking.
	node.LenientTraversal = b.options.skipResourceTypecheck
	var rangeKey, rangeValue model.Type
	node.VariableType, rangeKey, rangeValue, diagnostics = b.computeBaseResourceVariableTypeFromRange(
		node, node.OutputType,
	)

	block, inputs, options, logicalName, bindDiags := b.bindAndCollectBaseResourceBlock(node, rangeKey, rangeValue)
	diagnostics = append(diagnostics, bindDiags...)
	node.Inputs = inputs
	if logicalName != "" {
		node.logicalName = logicalName
	}

	resourceProperties := make(map[string]*schema.Property)
	if node.Schema != nil {
		for _, property := range node.Schema.InputProperties {
			resourceProperties[property.Name] = property
		}
	}

	diagnostics = append(diagnostics,
		b.typecheckBaseResourceAttributes(node.InputType, node.Inputs, resourceProperties, node.token, block)...)

	// Typecheck the options block.
	if options != nil {
		resourceOptions, optionsDiags := bindResourceOptions(options)
		diagnostics = append(diagnostics, optionsDiags...)
		node.Options = resourceOptions
	}

	node.Definition = block
	return diagnostics
}
