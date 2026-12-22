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

package providers

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/blang/semver"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

// ModuleFormatProvider is a provider that implements a resource and invoke that are in a non-index module,
// where the type tokens need to be parsed with the module format in order to be understood.
type ModuleFormatProvider struct {
	plugin.UnimplementedProvider
}

var _ plugin.Provider = (*ModuleFormatProvider)(nil)

const (
	moduleFormatColorType        = "module-format:mod_Color:Color"
	moduleFormatEnumResourceType = "module-format:mod_EnumResource:EnumResource"
)

func (p *ModuleFormatProvider) Close() error {
	return nil
}

func (p *ModuleFormatProvider) Configure(
	context.Context, plugin.ConfigureRequest,
) (plugin.ConfigureResponse, error) {
	return plugin.ConfigureResponse{}, nil
}

func (p *ModuleFormatProvider) version() string {
	return "29.0.0"
}

func (p *ModuleFormatProvider) GetPluginInfo(context.Context) (plugin.PluginInfo, error) {
	ver := semver.MustParse(p.version())
	return plugin.PluginInfo{
		Version: &ver,
	}, nil
}

func (p *ModuleFormatProvider) GetSchema(
	context.Context, plugin.GetSchemaRequest,
) (plugin.GetSchemaResponse, error) {
	resourceProperties := map[string]schema.PropertySpec{
		"text": {
			TypeSpec: schema.TypeSpec{
				Type: "string",
			},
		},
	}
	resourceRequired := []string{"text"}

	enumResourceProperties := map[string]schema.PropertySpec{
		"color": {TypeSpec: schema.TypeSpec{Ref: "#/types/" + moduleFormatColorType}},
	}

	pkg := schema.PackageSpec{
		Name:    "module-format",
		Version: p.version(),
		Meta: &schema.MetadataSpec{
			// We purposefully pick a module format thats different from what TFBridge uses to ensure codegen actually
			// uses this regex, and isn't just hardcoding the TFBridge module format to split off a trailing /xyz.
			ModuleFormat: "(.*)(?:_[^_]*)",
		},
		Types: map[string]schema.ComplexTypeSpec{
			// An enum whose module also has to be resolved with the module format.
			moduleFormatColorType: {
				ObjectTypeSpec: schema.ObjectTypeSpec{Type: "string"},
				Enum: []schema.EnumValueSpec{
					{Name: "Red", Value: "red"},
					{Name: "Blue", Value: "blue"},
				},
			},
		},
		Resources: map[string]schema.ResourceSpec{
			// A resource whose property is the enum above. It's in the enum's module: Go can't yet reference an enum
			// in another module of a dashed package (https://github.com/pulumi/pulumi/issues/25876).
			moduleFormatEnumResourceType: {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type:       "object",
					Properties: enumResourceProperties,
				},
				InputProperties: enumResourceProperties,
			},
			// A small resource that just has a single string property.
			"module-format:mod_Resource:Resource": {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type:       "object",
					Properties: resourceProperties,
					Required:   resourceRequired,
				},
				InputProperties: resourceProperties,
				RequiredInputs:  resourceRequired,
				Methods: map[string]string{
					"call": "module-format:mod_Resource:Resource/call",
				},
			},
			"module-format:mod/nested_Resource:Resource": {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type:       "object",
					Properties: resourceProperties,
					Required:   resourceRequired,
				},
				InputProperties: resourceProperties,
				RequiredInputs:  resourceRequired,
				Methods: map[string]string{
					"call": "module-format:mod/nested_Resource:Resource/call",
				},
			},
			"module-format:index_Resource:Resource": {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type:       "object",
					Properties: resourceProperties,
					Required:   resourceRequired,
				},
				InputProperties: resourceProperties,
				RequiredInputs:  resourceRequired,
				Methods: map[string]string{
					"call": "module-format:index_Resource:Resource/call",
				},
			},
		},
		Functions: map[string]schema.FunctionSpec{
			"module-format:mod_concatWorld:concatWorld": {
				Inputs: &schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"value": {
							TypeSpec: schema.TypeSpec{
								Type: "string",
							},
						},
					},
					Required: []string{"value"},
				},
				ReturnType: &schema.ReturnTypeSpec{
					ObjectTypeSpec: &schema.ObjectTypeSpec{
						Type: "object",
						Properties: map[string]schema.PropertySpec{
							"result": {
								TypeSpec: schema.TypeSpec{
									Type: "string",
								},
							},
						},
						Required: []string{"result"},
					},
				},
			},
			"module-format:mod/nested_concatWorld:concatWorld": {
				Inputs: &schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"value": {
							TypeSpec: schema.TypeSpec{
								Type: "string",
							},
						},
					},
					Required: []string{"value"},
				},
				ReturnType: &schema.ReturnTypeSpec{
					ObjectTypeSpec: &schema.ObjectTypeSpec{
						Type: "object",
						Properties: map[string]schema.PropertySpec{
							"result": {
								TypeSpec: schema.TypeSpec{
									Type: "string",
								},
							},
						},
						Required: []string{"result"},
					},
				},
			},
			"module-format:index_concatWorld:concatWorld": {
				Inputs: &schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"value": {
							TypeSpec: schema.TypeSpec{
								Type: "string",
							},
						},
					},
					Required: []string{"value"},
				},
				ReturnType: &schema.ReturnTypeSpec{
					ObjectTypeSpec: &schema.ObjectTypeSpec{
						Type: "object",
						Properties: map[string]schema.PropertySpec{
							"result": {
								TypeSpec: schema.TypeSpec{
									Type: "string",
								},
							},
						},
						Required: []string{"result"},
					},
				},
			},
			"module-format:mod_Resource:Resource/call": {
				Inputs: &schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"__self__": {
							TypeSpec: schema.TypeSpec{
								Type: "ref",
								Ref:  "#/resources/module-format:mod_Resource:Resource",
							},
						},
						"input": {
							TypeSpec: schema.TypeSpec{
								Type: "string",
							},
						},
					},
					Required: []string{"__self__", "input"},
				},
				ReturnType: &schema.ReturnTypeSpec{
					ObjectTypeSpec: &schema.ObjectTypeSpec{
						Type: "object",
						Properties: map[string]schema.PropertySpec{
							"output": {
								TypeSpec: schema.TypeSpec{
									Type: "number",
								},
							},
						},
						Required: []string{"output"},
					},
				},
			},
			"module-format:mod/nested_Resource:Resource/call": {
				Inputs: &schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"__self__": {
							TypeSpec: schema.TypeSpec{
								Type: "ref",
								Ref:  "#/resources/module-format:mod_Resource:Resource",
							},
						},
						"input": {
							TypeSpec: schema.TypeSpec{
								Type: "string",
							},
						},
					},
					Required: []string{"__self__", "input"},
				},
				ReturnType: &schema.ReturnTypeSpec{
					ObjectTypeSpec: &schema.ObjectTypeSpec{
						Type: "object",
						Properties: map[string]schema.PropertySpec{
							"output": {
								TypeSpec: schema.TypeSpec{
									Type: "number",
								},
							},
						},
						Required: []string{"output"},
					},
				},
			},
			"module-format:index_Resource:Resource/call": {
				Inputs: &schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"__self__": {
							TypeSpec: schema.TypeSpec{
								Type: "ref",
								Ref:  "#/resources/module-format:mod_Resource:Resource",
							},
						},
						"input": {
							TypeSpec: schema.TypeSpec{
								Type: "string",
							},
						},
					},
					Required: []string{"__self__", "input"},
				},
				ReturnType: &schema.ReturnTypeSpec{
					ObjectTypeSpec: &schema.ObjectTypeSpec{
						Type: "object",
						Properties: map[string]schema.PropertySpec{
							"output": {
								TypeSpec: schema.TypeSpec{
									Type: "number",
								},
							},
						},
						Required: []string{"output"},
					},
				},
			},
		},
	}

	jsonBytes, err := json.Marshal(pkg)
	return plugin.GetSchemaResponse{Schema: jsonBytes}, err
}

func (p *ModuleFormatProvider) CheckConfig(
	_ context.Context, req plugin.CheckConfigRequest,
) (plugin.CheckConfigResponse, error) {
	// Expect just the version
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
	if version.AsString() != p.version() {
		return plugin.CheckConfigResponse{
			Failures: makeCheckConfigFailure("version", "version is not "+p.version()),
		}, nil
	}

	if req.News.Len() != 1 {
		return plugin.CheckConfigResponse{
			Failures: makeCheckConfigFailure("", fmt.Sprintf("too many properties: %v", req.News)),
		}, nil
	}

	return plugin.CheckConfigResponse{Properties: req.News}, nil
}

func (p *ModuleFormatProvider) Invoke(
	_ context.Context, req plugin.InvokeRequest,
) (plugin.InvokeResponse, error) {
	switch req.Tok {
	case "module-format:index_concatWorld:concatWorld", "module-format:mod_concatWorld:concatWorld", "module-format:mod/nested_concatWorld:concatWorld": //nolint:lll
		value, ok := req.Args.GetOk("value")
		if !ok {
			return plugin.InvokeResponse{
				Failures: makeCheckFailure("value", "missing value"),
			}, nil
		}

		if value.IsComputed() {
			return plugin.InvokeResponse{
				// providers should not get computed values (during preview)
				// since we bail out early in the core SDKs or generated provider SDKs
				// when we encounter unknowns
				Failures: makeCheckFailure("value", "value is unknown when calling function"),
			}, nil
		}

		if !value.IsString() {
			return plugin.InvokeResponse{
				Failures: makeCheckFailure("value", "is not a string"),
			}, nil
		}

		return plugin.InvokeResponse{
			Properties: property.NewMap(map[string]property.Value{
				"result": property.New(value.AsString() + " world"),
			}),
		}, nil
	}
	return plugin.InvokeResponse{}, fmt.Errorf("unknown function %v", req.Tok)
}

func (p *ModuleFormatProvider) Call(
	ctx context.Context,
	req plugin.CallRequest,
) (plugin.CallResponse, error) {
	conn, err := grpc.NewClient(
		req.Info.MonitorAddress,
		append(rpcutil.AuthDialOptions(rpcutil.ProcessRunToken()),
			grpc.WithTransportCredentials(insecure.NewCredentials()),
			rpcutil.GrpcChannelOptions(),
		)...,
	)
	if err != nil {
		return plugin.CallResponse{}, fmt.Errorf("connect to resource monitor: %w", err)
	}
	defer conn.Close()

	monitor := pulumirpc.NewResourceMonitorClient(conn)
	switch req.Tok {
	case "module-format:index_Resource:Resource/call", "module-format:mod_Resource:Resource/call", "module-format:mod/nested_Resource:Resource/call": //nolint:lll
		value, ok := req.Args.GetOk("input")
		if !ok {
			return plugin.CallResponse{
				Failures: makeCheckFailure("input", "missing input"),
			}, nil
		}

		if value.IsComputed() {
			return plugin.CallResponse{
				// providers should not get computed values (during preview)
				// since we bail out early in the core SDKs or generated provider SDKs
				// when we encounter unknowns
				Failures: makeCheckFailure("input", "input is unknown when calling function"),
			}, nil
		}

		if !value.IsString() {
			return plugin.CallResponse{
				Failures: makeCheckFailure("input", "is not a string"),
			}, nil
		}

		selfRef := req.Args.Get("__self__").AsResourceReference()

		selfRes, err := monitor.Invoke(ctx, &pulumirpc.ResourceInvokeRequest{
			Tok: "pulumi:pulumi:getResource",
			Args: &structpb.Struct{
				Fields: map[string]*structpb.Value{
					"urn": structpb.NewStringValue(string(selfRef.URN)),
				},
			},
			AcceptResources: true,
		})
		if err != nil {
			return plugin.CallResponse{}, fmt.Errorf("hydrating __self__ resource reference: %w", err)
		}

		text := selfRes.Return.Fields["state"].GetStructValue().Fields["text"]

		return plugin.CallResponse{
			Return: property.NewMap(map[string]property.Value{
				"output": property.New(float64(len(value.AsString()) + len(text.GetStringValue()))),
			}),
		}, nil
	}

	return plugin.CallResponse{}, fmt.Errorf("unknown function %v", req.Tok)
}

func (p *ModuleFormatProvider) Check(
	_ context.Context, req plugin.CheckRequest,
) (plugin.CheckResponse, error) {
	news := resource.ToResourcePropertyMap(req.NewInputs)
	switch req.URN.Type().String() {
	case moduleFormatEnumResourceType:
		return plugin.CheckResponse{Properties: req.NewInputs}, nil
	case "module-format:index_Resource:Resource", "module-format:mod_Resource:Resource", "module-format:mod/nested_Resource:Resource": //nolint:lll
	default:
		return plugin.CheckResponse{
			Failures: makeCheckFailure("", fmt.Sprintf("invalid URN type: %s", req.URN.Type())),
		}, nil
	}

	if len(news) != 1 {
		return plugin.CheckResponse{
			Failures: makeCheckFailure("", fmt.Sprintf("expected exactly one property: %v", news)),
		}, nil
	}

	text, ok := news["text"]
	if !ok {
		return plugin.CheckResponse{
			Failures: makeCheckFailure("text", "missing required property 'text'"),
		}, nil
	}

	if !text.IsString() && !text.IsComputed() {
		return plugin.CheckResponse{
			Failures: makeCheckFailure("text", "text is not a string"),
		}, nil
	}

	return plugin.CheckResponse{Properties: resource.FromResourcePropertyMap(news)}, nil
}

func (p *ModuleFormatProvider) Create(
	_ context.Context, req plugin.CreateRequest,
) (plugin.CreateResponse, error) {
	properties := resource.ToResourcePropertyMap(req.Properties)
	id := "id"
	if req.Preview {
		id = ""
	}

	switch req.URN.Type().String() {
	case moduleFormatEnumResourceType:
		return plugin.CreateResponse{
			ID:         resource.ID(id),
			Properties: req.Properties,
			Status:     resource.StatusOK,
		}, nil
	case "module-format:index_Resource:Resource", "module-format:mod_Resource:Resource", "module-format:mod/nested_Resource:Resource": //nolint:lll
	default:
		return plugin.CreateResponse{
			Status: resource.StatusUnknown,
		}, fmt.Errorf("invalid URN type: %s", req.URN.Type())
	}

	return plugin.CreateResponse{
		ID: resource.ID(id),
		Properties: property.NewMap(map[string]property.Value{
			"text": resource.FromResourcePropertyValue(properties["text"]),
		}),
		Status: resource.StatusOK,
	}, nil
}
