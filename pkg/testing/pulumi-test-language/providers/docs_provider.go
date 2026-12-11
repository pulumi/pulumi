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
	"github.com/pulumi/pulumi/sdk/v3/go/property"
)

// A small provider that uses documentation references for various properties. The correctness of documentation can't
// really be conformance tested, but having snapshots of the SDK generated for each language will help catch
// documentation rendering regressions.
type DocsProvider struct {
	plugin.UnimplementedProvider
}

var _ plugin.Provider = (*DocsProvider)(nil)

func (p *DocsProvider) Close() error {
	return nil
}

func (p *DocsProvider) Configure(
	context.Context, plugin.ConfigureRequest,
) (plugin.ConfigureResponse, error) {
	return plugin.ConfigureResponse{}, nil
}

func (p *DocsProvider) Pkg() tokens.Package {
	return "docs"
}

func (p *DocsProvider) GetSchema(
	context.Context, plugin.GetSchemaRequest,
) (plugin.GetSchemaResponse, error) {
	enumProvider := &EnumProvider{}
	enumVersion := enumProvider.version()
	enumVersionString := enumVersion.String()

	pkg := schema.PackageSpec{
		Name:    "docs",
		Version: "28.0.0",
		Dependencies: []schema.PackageDescriptor{
			{Name: "enum", Version: &enumVersion},
		},
		Provider: &schema.ResourceSpec{
			ObjectTypeSpec: schema.ObjectTypeSpec{
				Type: "object",
				Description: "{{% ref #/provider %}} is the provider for docs, configured via " +
					"{{% ref #/provider/properties/someConfig %}}.",
				Properties: map[string]schema.PropertySpec{
					"someConfig": {
						TypeSpec: schema.TypeSpec{
							Type: "string",
						},
						Description: "A configuration value for {{% ref #/provider %}}.",
					},
				},
			},
			InputProperties: map[string]schema.PropertySpec{
				"someConfig": {
					TypeSpec: schema.TypeSpec{
						Type: "string",
					},
					Description: "A configuration value for {{% ref #/provider %}}.",
				},
			},
		},
		Resources: map[string]schema.ResourceSpec{
			"docs:index:Resource": {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type: "object",
					Description: "{{% ref #/resources/docs:index:Resource %}} is a basic resource" +
						" configured by {{% ref #/provider %}} using {{% ref " +
						"#/provider/properties/someConfig %}}." +
						" See also the external {{% ref /enum/v" + enumVersionString + "/schema.json#/provider %}}." +
						" Use {{% ref #/functions/docs:index:fun %}} to set {{% ref " +
						"#/resources/docs:index:Resource/inputProperties/in %}} using {{% ref " +
						"#/functions/docs:index:fun/outputs/properties/out %}}." +
						" Pass {{% ref #/functions/docs:index:multiWord/inputs/properties/in %}} to {{% ref " +
						"#/functions/docs:index:multiWord %}} to read {{% ref " +
						"#/functions/docs:index:multiWord/outputs/properties/out %}}.",
					Properties: map[string]schema.PropertySpec{
						"in": {
							TypeSpec: schema.TypeSpec{
								Type: "boolean",
							},
							Description: "Will be set to the same as {{% ref #/resources/docs:index:Resource/inputProperties/in %}}.",
						},
						"out": {
							TypeSpec: schema.TypeSpec{
								Type: "boolean",
							},
							Description: "Will be set to the opposite of {{% ref " +
								"#/resources/docs:index:Resource/inputProperties/in %}}.",
						},
						"data": {
							TypeSpec: schema.TypeSpec{
								Ref: "#/types/docs:index:ResourceData",
							},
							Description: "{{% ref #/types/docs:index:ResourceData/properties/state %}} will have internal " +
								"data about this resource.",
						},
						"externalEnum": {
							TypeSpec: schema.TypeSpec{
								Ref: fmt.Sprintf("/enum/v%s/schema.json#/types/enum:index:StringEnum", enumVersionString),
							},
							Description: "The {{% ref /enum/v" + enumVersionString + "/schema.json#/types/enum:index:StringEnum %}} " +
								"value passed to {{% ref #/resources/docs:index:Resource/inputProperties/externalEnum %}}.",
						},
					},
					Required: []string{"out", "data", "externalEnum"},
				},
				InputProperties: map[string]schema.PropertySpec{
					"in": {
						TypeSpec: schema.TypeSpec{
							Type: "boolean",
						},
						Description: "Will be used to set {{% ref #/resources/docs:index:Resource/inputProperties/in %}} and " +
							"{{% ref #/resources/docs:index:Resource/properties/out %}}.",
					},
					"externalEnum": {
						TypeSpec: schema.TypeSpec{
							Ref: fmt.Sprintf("/enum/v%s/schema.json#/types/enum:index:StringEnum", enumVersionString),
						},
						Description: "External enum value from {{% ref /enum/v" + enumVersionString +
							"/schema.json#/types/enum:index:StringEnum %}}.",
					},
				},
				RequiredInputs: []string{"in", "externalEnum"},
			},
		},
		Functions: map[string]schema.FunctionSpec{
			"docs:index:fun": {
				Description: "{{% ref #/functions/docs:index:fun %}} is a basic function for setting {{% ref " +
					"#/resources/docs:index:Resource/inputProperties/in %}} on {{% ref #/resources/docs:index:Resource %}}.",
				Inputs: &schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"in": {
							TypeSpec: schema.TypeSpec{
								Type: "boolean",
							},
							Description: "Will be used to set {{% ref #/functions/docs:index:fun/outputs/properties/out %}}.",
						},
					},
					Required: []string{"in"},
				},
				Outputs: &schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"out": {
							TypeSpec: schema.TypeSpec{
								Type: "boolean",
							},
							Description: "Will be the opposite of {{% " +
								"ref #/functions/docs:index:fun/inputs/properties/in %}} can be used to set {{% ref " +
								"#/resources/docs:index:Resource/inputProperties/in %}}.",
						},
					},
					Required: []string{"out"},
				},
			},
			"docs:index:multiWord": {
				Description: "{{% ref #/functions/docs:index:multiWord %}} has a name with more than one word.",
				Inputs: &schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"in": {
							TypeSpec: schema.TypeSpec{
								Type: "boolean",
							},
							Description: "Will be used to set {{% ref #/functions/docs:index:multiWord/outputs/properties/out %}}.",
						},
					},
					Required: []string{"in"},
				},
				Outputs: &schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"out": {
							TypeSpec: schema.TypeSpec{
								Type: "boolean",
							},
							Description: "Will be the opposite of {{% ref #/functions/docs:index:multiWord/inputs/properties/in %}}.",
						},
					},
					Required: []string{"out"},
				},
			},
		},
		Types: map[string]schema.ComplexTypeSpec{
			"docs:index:ResourceData": {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Description: "{{% ref #/types/docs:index:ResourceData %}} is a basic type used in {{% ref " +
						"#/resources/docs:index:Resource %}}.",
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"state": {
							TypeSpec: schema.TypeSpec{
								Type: "string",
							},
							Description: "A property of {{% ref #/types/docs:index:ResourceData %}}.",
						},
					},
					Required: []string{"state"},
				},
			},
		},
	}

	jsonBytes, err := json.Marshal(pkg)
	return plugin.GetSchemaResponse{Schema: jsonBytes}, err
}

func (p *DocsProvider) CheckConfig(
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
	if version.AsString() != "28.0.0" {
		return plugin.CheckConfigResponse{
			Failures: makeCheckConfigFailure("version", "version is not 28.0.0"),
		}, nil
	}

	if req.News.Len() != 1 {
		return plugin.CheckConfigResponse{
			Failures: makeCheckConfigFailure("", fmt.Sprintf("too many properties: %v", req.News)),
		}, nil
	}

	return plugin.CheckConfigResponse{Properties: req.News}, nil
}

func (p *DocsProvider) Check(
	_ context.Context, req plugin.CheckRequest,
) (plugin.CheckResponse, error) {
	news := resource.ToResourcePropertyMap(req.NewInputs)
	// URN should be of the form "docs:index:Resource"
	if req.URN.Type() != "docs:index:Resource" {
		return plugin.CheckResponse{
			Failures: makeCheckFailure("", fmt.Sprintf("invalid URN type: %s", req.URN.Type())),
		}, nil
	}

	assertField := func(key resource.PropertyKey, typ string,
		assertType func(resource.PropertyValue) bool,
	) *plugin.CheckResponse {
		v, ok := news[key]
		if !ok {
			return &plugin.CheckResponse{
				Failures: makeCheckFailure(key, "missing value"),
			}
		}
		if !assertType(v) {
			return &plugin.CheckResponse{
				Failures: makeCheckFailure(key, "value is not a "+typ),
			}
		}

		return nil
	}

	// Expect all required properties
	check := assertField("in", "boolean", resource.PropertyValue.IsBool)
	if check != nil {
		return *check, nil
	}

	if v, ok := news["externalEnum"]; ok && !v.IsString() {
		return plugin.CheckResponse{
			Failures: makeCheckFailure("externalEnum", "value is not a string"),
		}, nil
	}

	if len(news) != 1 && len(news) != 2 {
		return plugin.CheckResponse{
			Failures: makeCheckFailure("", fmt.Sprintf("too many properties: %v", news)),
		}, nil
	}

	return plugin.CheckResponse{Properties: resource.FromResourcePropertyMap(news)}, nil
}

func (p *DocsProvider) Create(
	_ context.Context, req plugin.CreateRequest,
) (plugin.CreateResponse, error) {
	inputs := resource.ToResourcePropertyMap(req.Properties)
	// URN should be of the form "docs:index:Resource"
	if req.URN.Type() != "docs:index:Resource" {
		return plugin.CreateResponse{
			Status: resource.StatusUnknown,
		}, fmt.Errorf("invalid URN type: %s", req.URN.Type())
	}

	id := "id"
	if req.Preview {
		id = ""
	}

	properties := resource.NewPropertyMapFromMap(map[string]any{
		"in":  inputs["in"],
		"out": !inputs["in"].BoolValue(),
		"data": map[string]any{
			"state": "internal data",
		},
	})
	if externalEnum, ok := inputs["externalEnum"]; ok {
		properties["externalEnum"] = externalEnum
	}

	return plugin.CreateResponse{
		ID:         resource.ID(id),
		Properties: resource.FromResourcePropertyMap(properties),
		Status:     resource.StatusOK,
	}, nil
}

func (p *DocsProvider) Invoke(
	_ context.Context, req plugin.InvokeRequest,
) (plugin.InvokeResponse, error) {
	// Function should be of the form "docs:index:fun"
	if req.Tok != "docs:index:fun" {
		return plugin.InvokeResponse{}, fmt.Errorf("invalid function token: %s", req.Tok)
	}

	in := req.Args.Get("in")
	if !in.IsBool() {
		return plugin.InvokeResponse{
			Failures: makeCheckFailure("in", fmt.Sprintf("invalid argument 'in': %v", in)),
		}, nil
	}

	out := !in.AsBool()

	return plugin.InvokeResponse{
		Properties: property.NewMap(map[string]property.Value{
			"out": property.New(out),
		}),
	}, nil
}

func (p *DocsProvider) GetPluginInfo(context.Context) (plugin.PluginInfo, error) {
	ver := semver.MustParse("28.0.0")
	return plugin.PluginInfo{
		Version: &ver,
	}, nil
}

func (p *DocsProvider) SignalCancellation(context.Context) error {
	return nil
}

func (p *DocsProvider) GetMapping(
	context.Context, plugin.GetMappingRequest,
) (plugin.GetMappingResponse, error) {
	return plugin.GetMappingResponse{}, nil
}

func (p *DocsProvider) GetMappings(
	context.Context, plugin.GetMappingsRequest,
) (plugin.GetMappingsResponse, error) {
	return plugin.GetMappingsResponse{}, nil
}

func (p *DocsProvider) DiffConfig(
	context.Context, plugin.DiffConfigRequest,
) (plugin.DiffConfigResponse, error) {
	return plugin.DiffResult{}, nil
}

func (p *DocsProvider) Diff(
	context.Context, plugin.DiffRequest,
) (plugin.DiffResponse, error) {
	return plugin.DiffResult{}, nil
}

func (p *DocsProvider) Delete(
	context.Context, plugin.DeleteRequest,
) (plugin.DeleteResponse, error) {
	return plugin.DeleteResponse{}, nil
}
