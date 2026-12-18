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

package providers

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/blang/semver"

	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
)

type DiscriminatedUnionProvider struct {
	plugin.UnimplementedProvider
}

var _ plugin.Provider = (*DiscriminatedUnionProvider)(nil)

func (DiscriminatedUnionProvider) version() semver.Version {
	return semver.Version{Major: 31}
}

func (p *DiscriminatedUnionProvider) pkg() tokens.Package {
	return "discriminated-union"
}

func (p *DiscriminatedUnionProvider) GetSchema(
	context.Context, plugin.GetSchemaRequest,
) (plugin.GetSchemaResponse, error) {
	variantOneType := schema.ObjectTypeSpec{
		Type: "object",
		Properties: map[string]schema.PropertySpec{
			"discriminantKind": {
				TypeSpec: schema.TypeSpec{Type: "string"},
				Const:    "variant1",
			},
			"field1": {
				TypeSpec: schema.TypeSpec{Type: "string"},
			},
		},
		Required: []string{"discriminantKind"},
	}

	variantTwoType := schema.ObjectTypeSpec{
		Type: "object",
		Properties: map[string]schema.PropertySpec{
			"discriminantKind": {
				TypeSpec: schema.TypeSpec{Type: "string"},
				Const:    "variant2",
			},
			"field2": {
				TypeSpec: schema.TypeSpec{Type: "string"},
			},
		},
		Required: []string{"discriminantKind"},
	}

	union := schema.TypeSpec{
		OneOf: []schema.TypeSpec{
			{Ref: fmt.Sprintf("#/types/%s:index:VariantOne", p.pkg())},
			{Ref: fmt.Sprintf("#/types/%s:index:VariantTwo", p.pkg())},
		},
		Discriminator: &schema.DiscriminatorSpec{
			PropertyName: "discriminantKind",
			Mapping: map[string]string{
				"variant1": fmt.Sprintf("#/types/%s:index:VariantOne", p.pkg()),
				"variant2": fmt.Sprintf("#/types/%s:index:VariantTwo", p.pkg()),
			},
		},
	}

	arrayOfUnion := schema.TypeSpec{
		Type:  "array",
		Items: &union,
	}

	// variant builds an object type that is selected by the constant value of its "kind" property.
	variant := func(kind schema.TypeSpec, value any, field string) schema.ComplexTypeSpec {
		return schema.ComplexTypeSpec{ObjectTypeSpec: schema.ObjectTypeSpec{
			Type: "object",
			Properties: map[string]schema.PropertySpec{
				"kind": {TypeSpec: kind, Const: value},
				field:  {TypeSpec: schema.TypeSpec{Type: "string"}},
			},
			Required: []string{"kind"},
		}}
	}

	typeRef := func(name string) string { return fmt.Sprintf("#/types/%s:index:%s", p.pkg(), name) }

	// Mapping keys are always strings, so a discriminator of another type is matched by its string form.
	boolUnion := schema.TypeSpec{
		OneOf: []schema.TypeSpec{{Ref: typeRef("BoolVariantOne")}, {Ref: typeRef("BoolVariantTwo")}},
		Discriminator: &schema.DiscriminatorSpec{
			PropertyName: "kind",
			Mapping: map[string]string{
				"true":  typeRef("BoolVariantOne"),
				"false": typeRef("BoolVariantTwo"),
			},
		},
	}

	intUnion := schema.TypeSpec{
		OneOf: []schema.TypeSpec{{Ref: typeRef("IntVariantOne")}, {Ref: typeRef("IntVariantTwo")}},
		Discriminator: &schema.DiscriminatorSpec{
			PropertyName: "kind",
			Mapping: map[string]string{
				"1": typeRef("IntVariantOne"),
				"2": typeRef("IntVariantTwo"),
			},
		},
	}

	// The mapping is optional. Without it, only the constant values tell the variants apart.
	unmappedUnion := schema.TypeSpec{
		OneOf:         []schema.TypeSpec{{Ref: typeRef("UnmappedVariantOne")}, {Ref: typeRef("UnmappedVariantTwo")}},
		Discriminator: &schema.DiscriminatorSpec{PropertyName: "kind"},
	}

	resourceProperties := map[string]schema.PropertySpec{
		"unionOf": {
			TypeSpec: union,
		},
		"arrayOfUnionOf": {
			TypeSpec: arrayOfUnion,
		},
		"boolUnionOf": {
			TypeSpec: boolUnion,
		},
		"intUnionOf": {
			TypeSpec: intUnion,
		},
		"unmappedUnionOf": {
			TypeSpec: unmappedUnion,
		},
	}

	pkg := schema.PackageSpec{
		Name:    string(p.pkg()),
		Version: p.version().String(),
		Types: map[string]schema.ComplexTypeSpec{
			fmt.Sprintf("%s:index:VariantOne", p.pkg()): {ObjectTypeSpec: variantOneType},
			fmt.Sprintf("%s:index:VariantTwo", p.pkg()): {ObjectTypeSpec: variantTwoType},
			fmt.Sprintf("%s:index:BoolVariantOne", p.pkg()): variant(
				schema.TypeSpec{Type: "boolean"}, true, "field1"),
			fmt.Sprintf("%s:index:BoolVariantTwo", p.pkg()): variant(
				schema.TypeSpec{Type: "boolean"}, false, "field2"),
			fmt.Sprintf("%s:index:IntVariantOne", p.pkg()): variant(
				schema.TypeSpec{Type: "integer"}, 1, "field1"),
			fmt.Sprintf("%s:index:IntVariantTwo", p.pkg()): variant(
				schema.TypeSpec{Type: "integer"}, 2, "field2"),
			fmt.Sprintf("%s:index:UnmappedVariantOne", p.pkg()): variant(
				schema.TypeSpec{Type: "string"}, "variant1", "field1"),
			fmt.Sprintf("%s:index:UnmappedVariantTwo", p.pkg()): variant(
				schema.TypeSpec{Type: "string"}, "variant2", "field2"),
		},
		Resources: map[string]schema.ResourceSpec{
			fmt.Sprintf("%s:index:Example", p.pkg()): {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type:       "object",
					Properties: resourceProperties,
				},
				InputProperties: resourceProperties,
			},
		},
	}

	jsonBytes, err := json.Marshal(pkg)
	return plugin.GetSchemaResponse{Schema: jsonBytes}, err
}

func (p *DiscriminatedUnionProvider) Close() error {
	return nil
}

func (p *DiscriminatedUnionProvider) Configure(
	context.Context, plugin.ConfigureRequest,
) (plugin.ConfigureResponse, error) {
	return plugin.ConfigureResponse{}, nil
}

func (p *DiscriminatedUnionProvider) CheckConfig(
	_ context.Context, req plugin.CheckConfigRequest,
) (plugin.CheckConfigResponse, error) {
	return plugin.CheckConfigResponse{Properties: req.News}, nil
}

func (p *DiscriminatedUnionProvider) GetPluginInfo(context.Context) (plugin.PluginInfo, error) {
	return plugin.PluginInfo{
		Version: new(p.version()),
	}, nil
}

func (p *DiscriminatedUnionProvider) SignalCancellation(context.Context) error {
	return nil
}

func (p *DiscriminatedUnionProvider) GetMapping(
	context.Context, plugin.GetMappingRequest,
) (plugin.GetMappingResponse, error) {
	return plugin.GetMappingResponse{}, nil
}

func (p *DiscriminatedUnionProvider) GetMappings(
	context.Context, plugin.GetMappingsRequest,
) (plugin.GetMappingsResponse, error) {
	return plugin.GetMappingsResponse{}, nil
}

func (p *DiscriminatedUnionProvider) DiffConfig(
	context.Context, plugin.DiffConfigRequest,
) (plugin.DiffConfigResponse, error) {
	return plugin.DiffResult{}, nil
}

func (p *DiscriminatedUnionProvider) Check(
	_ context.Context, req plugin.CheckRequest,
) (plugin.CheckResponse, error) {
	news := resource.ToResourcePropertyMap(req.NewInputs)
	if string(req.URN.Type()) != fmt.Sprintf("%s:index:Example", p.pkg()) {
		return plugin.CheckResponse{
			Failures: makeCheckFailure("", fmt.Sprintf("invalid URN type: %s", req.URN.Type())),
		}, nil
	}

	return plugin.CheckResponse{Properties: resource.FromResourcePropertyMap(news)}, nil
}

func (p *DiscriminatedUnionProvider) Create(
	_ context.Context, req plugin.CreateRequest,
) (plugin.CreateResponse, error) {
	properties := resource.ToResourcePropertyMap(req.Properties)
	if string(req.URN.Type()) == fmt.Sprintf("%s:index:Example", p.pkg()) {
		return plugin.CreateResponse{
			ID:         resource.ID("new-resource-id"),
			Properties: resource.FromResourcePropertyMap(properties),
			Status:     resource.StatusOK,
		}, nil
	}
	return plugin.CreateResponse{Status: resource.StatusUnknown},
		fmt.Errorf("invalid URN type: %s", req.URN.Type())
}
