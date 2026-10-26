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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/blang/semver"

	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
)

// LargeParameterSize is the length of the parameter this provider derives. The
// base64 of it exceeds 65535 bytes, which is the most a Java class file holds in
// one string constant.
const LargeParameterSize = 50000

// largeParameter returns the derived parameter. A real provider derives a
// parameter from a small input, so this one does the same rather than echo the
// value it was given.
func largeParameter() []byte {
	return bytes.Repeat([]byte("pulumi"), LargeParameterSize/6+1)[:LargeParameterSize]
}

type LargeParameterProvider struct {
	plugin.UnimplementedProvider
	parameterValue   []byte
	parameterVersion string
	parameterPackage string
}

var _ plugin.Provider = (*LargeParameterProvider)(nil)

func (p *LargeParameterProvider) Close() error {
	return nil
}

func (p *LargeParameterProvider) Configure(
	context.Context, plugin.ConfigureRequest,
) (plugin.ConfigureResponse, error) {
	return plugin.ConfigureResponse{}, nil
}

func (p *LargeParameterProvider) GetSchema(
	_ context.Context, req plugin.GetSchemaRequest,
) (plugin.GetSchemaResponse, error) {
	if p.parameterPackage == "" {
		return plugin.GetSchemaResponse{Schema: []byte(
			`{ "name": "large-parameter", "version": "58.0.0" }`,
		)}, nil
	}

	if p.parameterVersion == "" {
		return plugin.GetSchemaResponse{}, errors.New("expected a parameter version for a parameterized provider")
	}

	pkg := schema.PackageSpec{
		Name:    p.parameterPackage,
		Version: p.parameterVersion,
		Resources: map[string]schema.ResourceSpec{
			fmt.Sprintf("%s:index:Large", p.parameterPackage): {
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"parameterSize": {
							TypeSpec: schema.TypeSpec{Type: "integer"},
						},
					},
					Required: []string{"parameterSize"},
				},
			},
		},
		Parameterization: &schema.ParameterizationSpec{
			BaseProvider: schema.BaseProviderSpec{
				Name:    "large-parameter",
				Version: "58.0.0",
			},
			Parameter: largeParameter(),
		},
	}

	jsonBytes, err := json.Marshal(pkg)
	return plugin.GetSchemaResponse{Schema: jsonBytes}, err
}

func (p *LargeParameterProvider) Parameterize(
	_ context.Context, req plugin.ParameterizeRequest,
) (plugin.ParameterizeResponse, error) {
	param, ok := req.Parameters.(*plugin.ParameterizeValue)
	if !ok {
		err := fmt.Errorf("expected a ParameterizeValue when parameterizing, instead got %T", req.Parameters)
		return plugin.ParameterizeResponse{}, err
	}

	if param.Name == "" {
		return plugin.ParameterizeResponse{}, errors.New("expected a non-empty name when parameterizing")
	}

	p.parameterPackage = param.Name
	p.parameterVersion = param.Version.String()
	p.parameterValue = param.Value

	return plugin.ParameterizeResponse{
		Name:    param.Name,
		Version: param.Version,
	}, nil
}

func (p *LargeParameterProvider) CheckConfig(
	_ context.Context, req plugin.CheckConfigRequest,
) (plugin.CheckConfigResponse, error) {
	return plugin.CheckConfigResponse{Properties: req.News}, nil
}

func (p *LargeParameterProvider) Check(
	_ context.Context, req plugin.CheckRequest,
) (plugin.CheckResponse, error) {
	news := resource.ToResourcePropertyMap(req.NewInputs)
	return plugin.CheckResponse{Properties: resource.FromResourcePropertyMap(news)}, nil
}

func (p *LargeParameterProvider) Create(
	_ context.Context, req plugin.CreateRequest,
) (plugin.CreateResponse, error) {
	id := "id"
	if req.Preview {
		id = ""
	}

	// The SDK sends the parameter back over the wire. A language that splits the
	// parameter to fit its own constant limit must rejoin every piece, so the
	// length proves the round trip.
	outputs := resource.NewPropertyMapFromMap(map[string]any{
		"parameterSize": float64(len(p.parameterValue)),
	})

	return plugin.CreateResponse{
		ID:         resource.ID(id),
		Properties: resource.FromResourcePropertyMap(outputs),
		Status:     resource.StatusOK,
	}, nil
}

func (p *LargeParameterProvider) GetPluginInfo(context.Context) (plugin.PluginInfo, error) {
	ver := semver.MustParse("58.0.0")
	return plugin.PluginInfo{
		Version: &ver,
	}, nil
}

func (p *LargeParameterProvider) SignalCancellation(context.Context) error {
	return nil
}

func (p *LargeParameterProvider) DiffConfig(
	context.Context, plugin.DiffConfigRequest,
) (plugin.DiffConfigResponse, error) {
	return plugin.DiffResult{}, nil
}

func (p *LargeParameterProvider) Diff(
	context.Context, plugin.DiffRequest,
) (plugin.DiffResponse, error) {
	return plugin.DiffResult{}, nil
}

func (p *LargeParameterProvider) Delete(
	context.Context, plugin.DeleteRequest,
) (plugin.DeleteResponse, error) {
	return plugin.DeleteResponse{}, nil
}
