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

	"github.com/blang/semver"

	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
)

// PlainObjectProvider has a resource whose inputs are optional, required, list element and map element plain objects,
// which themselves contain optional and required plain objects.
type PlainObjectProvider struct {
	plugin.UnimplementedProvider
}

var _ plugin.Provider = (*PlainObjectProvider)(nil)

func (p *PlainObjectProvider) Close() error {
	return nil
}

func (p *PlainObjectProvider) version() semver.Version {
	return semver.Version{Major: 66}
}

func (p *PlainObjectProvider) Configure(
	context.Context, plugin.ConfigureRequest,
) (plugin.ConfigureResponse, error) {
	return plugin.ConfigureResponse{}, nil
}

func (p *PlainObjectProvider) GetSchema(
	context.Context, plugin.GetSchemaRequest,
) (plugin.GetSchemaResponse, error) {
	plain := func(name string) schema.TypeSpec {
		return schema.TypeSpec{Ref: "#/types/plainobject:index:" + name, Plain: true}
	}
	data, inner := plain("Data"), plain("Inner")

	properties := map[string]schema.PropertySpec{
		"nonPlainData": {TypeSpec: schema.TypeSpec{Ref: data.Ref}},
		"optionalData": {TypeSpec: data},
		"requiredData": {TypeSpec: data},
		"dataList":     {TypeSpec: schema.TypeSpec{Type: "array", Items: &data, Plain: true}},
		"dataMap":      {TypeSpec: schema.TypeSpec{Type: "object", AdditionalProperties: &data, Plain: true}},
	}
	required := []string{"requiredData"}

	pkg := schema.PackageSpec{
		Name:    "plainobject",
		Version: p.version().String(),
		Types: map[string]schema.ComplexTypeSpec{
			"plainobject:index:Inner": {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type:       "object",
					Properties: map[string]schema.PropertySpec{"value": {TypeSpec: schema.TypeSpec{Type: "string"}}},
					Required:   []string{"value"},
				},
			},
			"plainobject:index:Data": {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"optional": {TypeSpec: inner},
						"required": {TypeSpec: inner},
					},
					Required: []string{"required"},
				},
			},
		},
		Resources: map[string]schema.ResourceSpec{
			"plainobject:index:Resource": {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type:       "object",
					Properties: properties,
					Required:   required,
				},
				InputProperties: properties,
				RequiredInputs:  required,
			},
		},
	}

	jsonBytes, err := json.Marshal(pkg)
	return plugin.GetSchemaResponse{Schema: jsonBytes}, err
}

func (p *PlainObjectProvider) CheckConfig(
	_ context.Context, req plugin.CheckConfigRequest,
) (plugin.CheckConfigResponse, error) {
	return plugin.CheckConfigResponse{Properties: req.News}, nil
}

func (p *PlainObjectProvider) Check(
	_ context.Context, req plugin.CheckRequest,
) (plugin.CheckResponse, error) {
	return plugin.CheckResponse{Properties: req.NewInputs}, nil
}

func (p *PlainObjectProvider) Create(
	_ context.Context, req plugin.CreateRequest,
) (plugin.CreateResponse, error) {
	id := "id"
	if req.Preview {
		id = ""
	}

	return plugin.CreateResponse{
		ID:         resource.ID(id),
		Properties: req.Properties,
		Status:     resource.StatusOK,
	}, nil
}

func (p *PlainObjectProvider) Update(
	_ context.Context, req plugin.UpdateRequest,
) (plugin.UpdateResponse, error) {
	return plugin.UpdateResponse{
		Properties: req.NewInputs,
		Status:     resource.StatusOK,
	}, nil
}

func (p *PlainObjectProvider) GetPluginInfo(context.Context) (plugin.PluginInfo, error) {
	return plugin.PluginInfo{
		Version: new(p.version()),
	}, nil
}

func (p *PlainObjectProvider) SignalCancellation(context.Context) error {
	return nil
}

func (p *PlainObjectProvider) GetMapping(
	context.Context, plugin.GetMappingRequest,
) (plugin.GetMappingResponse, error) {
	return plugin.GetMappingResponse{}, nil
}

func (p *PlainObjectProvider) GetMappings(
	context.Context, plugin.GetMappingsRequest,
) (plugin.GetMappingsResponse, error) {
	return plugin.GetMappingsResponse{}, nil
}

func (p *PlainObjectProvider) DiffConfig(
	context.Context, plugin.DiffConfigRequest,
) (plugin.DiffConfigResponse, error) {
	return plugin.DiffResult{}, nil
}

func (p *PlainObjectProvider) Diff(
	context.Context, plugin.DiffRequest,
) (plugin.DiffResponse, error) {
	return plugin.DiffResult{}, nil
}

func (p *PlainObjectProvider) Delete(
	context.Context, plugin.DeleteRequest,
) (plugin.DeleteResponse, error) {
	return plugin.DeleteResponse{}, nil
}

func (p *PlainObjectProvider) Read(_ context.Context, req plugin.ReadRequest) (plugin.ReadResponse, error) {
	return plugin.ReadResponse{
		ReadResult: plugin.ReadResult{
			ID:      req.ID,
			Inputs:  &req.Inputs,
			Outputs: &req.State,
		},
		Status: resource.StatusOK,
	}, nil
}
