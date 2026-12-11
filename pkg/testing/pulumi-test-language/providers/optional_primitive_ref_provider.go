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
)

// A small provider with a single resource "Resource" whose object properties have optional primitive fields.
// The resource has both a required "data" property and an optional "optionalData" property so the language
// tests can exercise traversals through both regular and pointer object outputs.
type OptionalPrimitiveRefProvider struct {
	plugin.UnimplementedProvider
}

var _ plugin.Provider = (*OptionalPrimitiveRefProvider)(nil)

func (p *OptionalPrimitiveRefProvider) Close() error {
	return nil
}

func (p *OptionalPrimitiveRefProvider) Configure(
	context.Context, plugin.ConfigureRequest,
) (plugin.ConfigureResponse, error) {
	return plugin.ConfigureResponse{}, nil
}

func (p *OptionalPrimitiveRefProvider) GetPluginInfo(context.Context) (plugin.PluginInfo, error) {
	ver := semver.MustParse("40.0.0")
	return plugin.PluginInfo{
		Version: &ver,
	}, nil
}

func (p *OptionalPrimitiveRefProvider) GetSchema(
	context.Context, plugin.GetSchemaRequest,
) (plugin.GetSchemaResponse, error) {
	makePrimitive := func(t string) schema.PropertySpec {
		return schema.PropertySpec{
			TypeSpec: schema.TypeSpec{
				Type: t,
			},
		}
	}
	typeProperties := map[string]schema.PropertySpec{
		"boolean": makePrimitive("boolean"),
		"float":   makePrimitive("number"),
		"integer": makePrimitive("integer"),
		"string":  makePrimitive("string"),
		"numberArray": {
			TypeSpec: schema.TypeSpec{
				Type:  "array",
				Items: &schema.TypeSpec{Type: "number"},
			},
		},
		"booleanMap": {
			TypeSpec: schema.TypeSpec{
				Type:                 "object",
				AdditionalProperties: &schema.TypeSpec{Type: "boolean"},
			},
		},
	}
	// No "required" array: all inner fields are optional.

	dataProperty := schema.PropertySpec{
		TypeSpec: schema.TypeSpec{
			Type: "ref",
			Ref:  "#/types/optional-primitive-ref:index:Data",
		},
	}
	resourceProperties := map[string]schema.PropertySpec{
		"data":         dataProperty,
		"optionalData": dataProperty,
		"dataList": {
			TypeSpec: schema.TypeSpec{
				Type:  "array",
				Items: &dataProperty.TypeSpec,
			},
		},
	}
	resourceRequired := []string{"data"}

	pkg := schema.PackageSpec{
		Name:    "optional-primitive-ref",
		Version: "40.0.0",
		Types: map[string]schema.ComplexTypeSpec{
			"optional-primitive-ref:index:Data": {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type:       "object",
					Properties: typeProperties,
				},
			},
		},
		Resources: map[string]schema.ResourceSpec{
			"optional-primitive-ref:index:Resource": {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type:       "object",
					Properties: resourceProperties,
					Required:   resourceRequired,
				},
				InputProperties: resourceProperties,
				RequiredInputs:  resourceRequired,
			},
		},
	}

	jsonBytes, err := json.Marshal(pkg)
	return plugin.GetSchemaResponse{Schema: jsonBytes}, err
}

func (p *OptionalPrimitiveRefProvider) CheckConfig(
	_ context.Context, req plugin.CheckConfigRequest,
) (plugin.CheckConfigResponse, error) {
	version, ok := req.News.GetOk("version")
	if !ok {
		return plugin.CheckConfigResponse{
			Failures: makeCheckConfigFailure("version", "missing version"),
		}, nil
	}
	if !version.IsString() {
		return plugin.CheckConfigResponse{
			Failures: makeCheckConfigFailure("version", "version is not a string"),
		}, nil
	}
	if version.AsString() != "40.0.0" {
		return plugin.CheckConfigResponse{
			Failures: makeCheckConfigFailure("version", "version is not 40.0.0"),
		}, nil
	}

	if req.News.Len() != 1 {
		return plugin.CheckConfigResponse{
			Failures: makeCheckConfigFailure("", fmt.Sprintf("too many properties: %v", req.News)),
		}, nil
	}

	return plugin.CheckConfigResponse{Properties: req.News}, nil
}

func (p *OptionalPrimitiveRefProvider) Check(
	_ context.Context, req plugin.CheckRequest,
) (plugin.CheckResponse, error) {
	news := resource.ToResourcePropertyMap(req.NewInputs)
	if req.URN.Type() != "optional-primitive-ref:index:Resource" {
		return plugin.CheckResponse{
			Failures: makeCheckFailure("", fmt.Sprintf("invalid URN type: %s", req.URN.Type())),
		}, nil
	}

	data, ok := news["data"]
	if !ok {
		return plugin.CheckResponse{
			Failures: makeCheckFailure("data", "missing value"),
		}, nil
	}
	for key := range news {
		switch key {
		case "data", "optionalData", "dataList":
		default:
			return plugin.CheckResponse{
				Failures: makeCheckFailure("", fmt.Sprintf("unexpected properties: %v", news)),
			}, nil
		}
	}

	checkData := func(name resource.PropertyKey, value resource.PropertyValue) []plugin.CheckFailure {
		if !value.IsObject() {
			return makeCheckFailure(name, "value is not an object")
		}

		for key, v := range value.ObjectValue() {
			property := resource.PropertyKey(string(name) + "." + string(key))
			switch key {
			case "boolean":
				if !v.IsBool() {
					return makeCheckFailure(property, "value is not a boolean")
				}
			case "float":
				if !v.IsNumber() {
					return makeCheckFailure(property, "value is not a number")
				}
			case "integer":
				if !v.IsNumber() {
					return makeCheckFailure(property, "value is not a number")
				}
			case "string":
				if !v.IsString() {
					return makeCheckFailure(property, "value is not a string")
				}
			case "numberArray":
				if !v.IsArray() {
					return makeCheckFailure(property, "value is not an array")
				}
				for _, e := range v.ArrayValue() {
					if !e.IsNumber() {
						return makeCheckFailure(property, "array element is not a number")
					}
				}
			case "booleanMap":
				if !v.IsObject() {
					return makeCheckFailure(property, "value is not a map")
				}
				for _, e := range v.ObjectValue() {
					if !e.IsBool() {
						return makeCheckFailure(property, "map value is not a boolean")
					}
				}
			default:
				return makeCheckFailure(property, fmt.Sprintf("unexpected property: %s", key))
			}
		}
		return nil
	}

	if failures := checkData("data", data); len(failures) != 0 {
		return plugin.CheckResponse{Failures: failures}, nil
	}
	if optionalData, ok := news["optionalData"]; ok {
		if failures := checkData("optionalData", optionalData); len(failures) != 0 {
			return plugin.CheckResponse{Failures: failures}, nil
		}
	}
	if dataList, ok := news["dataList"]; ok {
		if !dataList.IsArray() {
			return plugin.CheckResponse{Failures: makeCheckFailure("dataList", "value is not an array")}, nil
		}
		for i, e := range dataList.ArrayValue() {
			if failures := checkData(resource.PropertyKey(fmt.Sprintf("dataList[%d]", i)), e); len(failures) != 0 {
				return plugin.CheckResponse{Failures: failures}, nil
			}
		}
	}

	return plugin.CheckResponse{Properties: resource.FromResourcePropertyMap(news)}, nil
}

func (p *OptionalPrimitiveRefProvider) Create(
	_ context.Context, req plugin.CreateRequest,
) (plugin.CreateResponse, error) {
	properties := resource.ToResourcePropertyMap(req.Properties)
	if req.URN.Type() != "optional-primitive-ref:index:Resource" {
		return plugin.CreateResponse{
			Status: resource.StatusUnknown,
		}, fmt.Errorf("invalid URN type: %s", req.URN.Type())
	}

	id := "id"
	if req.Preview {
		id = ""
	}

	return plugin.CreateResponse{
		ID:         resource.ID(id),
		Properties: resource.FromResourcePropertyMap(properties),
		Status:     resource.StatusOK,
	}, nil
}

func (p *OptionalPrimitiveRefProvider) SignalCancellation(context.Context) error {
	return nil
}

func (p *OptionalPrimitiveRefProvider) GetMapping(
	context.Context, plugin.GetMappingRequest,
) (plugin.GetMappingResponse, error) {
	return plugin.GetMappingResponse{}, nil
}

func (p *OptionalPrimitiveRefProvider) GetMappings(
	context.Context, plugin.GetMappingsRequest,
) (plugin.GetMappingsResponse, error) {
	return plugin.GetMappingsResponse{}, nil
}

func (p *OptionalPrimitiveRefProvider) DiffConfig(
	context.Context, plugin.DiffConfigRequest,
) (plugin.DiffConfigResponse, error) {
	return plugin.DiffResult{}, nil
}

func (p *OptionalPrimitiveRefProvider) Diff(
	context.Context, plugin.DiffRequest,
) (plugin.DiffResponse, error) {
	return plugin.DiffResult{}, nil
}

func (p *OptionalPrimitiveRefProvider) Delete(
	context.Context, plugin.DeleteRequest,
) (plugin.DeleteResponse, error) {
	return plugin.DeleteResponse{}, nil
}
