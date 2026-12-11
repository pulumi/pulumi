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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/blang/semver"

	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
)

// LargeParameterizedProviderSize is the size, in bytes, of the parameterization value that
// LargeParameterizedProvider produces when its string seed is expanded. This is deliberately large so that it exercises
// language-level limits on constant/literal sizes in generated SDKs.
const LargeParameterizedProviderSize = 1 * 1024 * 1024

// ExpandLargeParameterizedSeed deterministically expands a short seed into a LargeParameterizedProviderSize-byte blob.
// The expansion is SHA-256 in counter mode: chunk[i] = SHA256(seed || uint32be(i)). Every byte of the output depends
// on every byte of the seed, so the hash of the expanded blob is sensitive to seed corruption as well as truncation
// or reordering of the expanded bytes themselves.
func ExpandLargeParameterizedSeed(seed []byte) []byte {
	out := make([]byte, LargeParameterizedProviderSize)
	var counter [4]byte
	for i := 0; i*sha256.Size < len(out); i++ {
		counter[0] = byte(i >> 24)
		counter[1] = byte(i >> 16)
		counter[2] = byte(i >> 8)
		counter[3] = byte(i)
		h := sha256.New()
		h.Write(seed)
		h.Write(counter[:])
		sum := h.Sum(nil)
		copy(out[i*sha256.Size:], sum)
	}
	return out
}

// LargeParameterizedProvider models a parameterized provider whose parameterization value is very large. The provider
// receives a short seed, expands it deterministically, and advertises the expanded blob as its parameterization value.
// Generated SDKs embed the expanded blob as a constant and feed it back when they call Parameterize at runtime; the
// provider then hashes whatever bytes arrive and surfaces the digest as a resource output. The test driver computes the
// expected digest independently from the known seed and asserts equality, which fails if any byte of the embedded blob
// was dropped, truncated, or corrupted on the round trip through the generated SDK.
type LargeParameterizedProvider struct {
	plugin.UnimplementedProvider
	parameterValue []byte
}

var _ plugin.Provider = (*LargeParameterizedProvider)(nil)

const (
	largeParameterizedPackage     = "largeparam"
	largeParameterizedVersion     = "1.0.0"
	largeParameterizedBaseVersion = "66.0.0"
	largeParameterizedToken       = largeParameterizedPackage + ":index:Resource"
)

func (p *LargeParameterizedProvider) Close() error { return nil }

func (p *LargeParameterizedProvider) Configure(
	context.Context, plugin.ConfigureRequest,
) (plugin.ConfigureResponse, error) {
	return plugin.ConfigureResponse{}, nil
}

func (p *LargeParameterizedProvider) GetSchema(
	_ context.Context, _ plugin.GetSchemaRequest,
) (plugin.GetSchemaResponse, error) {
	if p.parameterValue == nil {
		return plugin.GetSchemaResponse{Schema: []byte(
			`{ "name": "parameterizedbase", "version": "` + largeParameterizedBaseVersion + `" }`,
		)}, nil
	}

	pkg := schema.PackageSpec{
		Name:    largeParameterizedPackage,
		Version: largeParameterizedVersion,
		Resources: map[string]schema.ResourceSpec{
			largeParameterizedToken: {
				InputProperties: map[string]schema.PropertySpec{
					"value": {TypeSpec: schema.TypeSpec{Type: "string"}},
				},
				ObjectTypeSpec: schema.ObjectTypeSpec{
					Type: "object",
					Properties: map[string]schema.PropertySpec{
						"value": {TypeSpec: schema.TypeSpec{Type: "string"}},
						"hash":  {TypeSpec: schema.TypeSpec{Type: "string"}},
					},
					Required: []string{"value", "hash"},
				},
			},
		},
		Parameterization: &schema.ParameterizationSpec{
			BaseProvider: schema.BaseProviderSpec{
				Name:    "parameterizedbase",
				Version: largeParameterizedBaseVersion,
			},
			Parameter: p.parameterValue,
		},
	}

	jsonBytes, err := json.Marshal(pkg)
	return plugin.GetSchemaResponse{Schema: jsonBytes}, err
}

func (p *LargeParameterizedProvider) Parameterize(
	_ context.Context, req plugin.ParameterizeRequest,
) (plugin.ParameterizeResponse, error) {
	switch params := req.Parameters.(type) {
	case *plugin.ParameterizeArgs:
		// Initial parameterization from the CLI: expand the seed into the large blob.
		if len(params.Args) != 1 {
			return plugin.ParameterizeResponse{},
				fmt.Errorf("expected exactly one arg (the seed), got %d", len(params.Args))
		}
		p.parameterValue = ExpandLargeParameterizedSeed([]byte(params.Args[0]))
		return plugin.ParameterizeResponse{
			Name:    largeParameterizedPackage,
			Version: semver.MustParse(largeParameterizedVersion),
		}, nil
	case *plugin.ParameterizeValue:
		// Subsequent parameterization from a generated SDK: the value is the full blob.
		if len(params.Value) == 0 {
			return plugin.ParameterizeResponse{}, errors.New("expected a non-empty value when parameterizing")
		}
		p.parameterValue = params.Value
		return plugin.ParameterizeResponse{
			Name:    params.Name,
			Version: params.Version,
		}, nil
	default:
		return plugin.ParameterizeResponse{},
			fmt.Errorf("unexpected parameterize parameters type %T", req.Parameters)
	}
}

func (p *LargeParameterizedProvider) CheckConfig(
	_ context.Context, req plugin.CheckConfigRequest,
) (plugin.CheckConfigResponse, error) {
	return plugin.CheckConfigResponse{Properties: req.News}, nil
}

func (p *LargeParameterizedProvider) Check(
	_ context.Context, req plugin.CheckRequest,
) (plugin.CheckResponse, error) {
	return plugin.CheckResponse{Properties: req.NewInputs}, nil
}

func (p *LargeParameterizedProvider) Create(
	_ context.Context, req plugin.CreateRequest,
) (plugin.CreateResponse, error) {
	if string(req.URN.Type()) != largeParameterizedToken {
		return plugin.CreateResponse{Status: resource.StatusUnknown},
			fmt.Errorf("invalid URN type: %s. Expected %s", req.URN.Type(), largeParameterizedToken)
	}

	value, ok := req.Properties.GetOk("value")
	if !ok || !value.IsString() {
		return plugin.CreateResponse{Status: resource.StatusUnknown},
			errors.New("expected a string 'value' input")
	}

	h := sha256.New()
	h.Write(p.parameterValue)
	h.Write([]byte(value.AsString()))
	sum := h.Sum(nil)

	id := "id"
	if req.Preview {
		id = ""
	}
	outputs := resource.NewPropertyMapFromMap(map[string]any{
		"value": value.AsString(),
		"hash":  hex.EncodeToString(sum),
	})
	return plugin.CreateResponse{
		ID:         resource.ID(id),
		Properties: resource.FromResourcePropertyMap(outputs),
		Status:     resource.StatusOK,
	}, nil
}

func (p *LargeParameterizedProvider) GetPluginInfo(context.Context) (plugin.PluginInfo, error) {
	ver := semver.MustParse(largeParameterizedBaseVersion)
	return plugin.PluginInfo{Version: &ver}, nil
}

func (p *LargeParameterizedProvider) SignalCancellation(context.Context) error { return nil }

func (p *LargeParameterizedProvider) GetMapping(
	context.Context, plugin.GetMappingRequest,
) (plugin.GetMappingResponse, error) {
	return plugin.GetMappingResponse{}, nil
}

func (p *LargeParameterizedProvider) GetMappings(
	context.Context, plugin.GetMappingsRequest,
) (plugin.GetMappingsResponse, error) {
	return plugin.GetMappingsResponse{}, nil
}

func (p *LargeParameterizedProvider) DiffConfig(
	context.Context, plugin.DiffConfigRequest,
) (plugin.DiffConfigResponse, error) {
	return plugin.DiffResult{}, nil
}

func (p *LargeParameterizedProvider) Diff(
	context.Context, plugin.DiffRequest,
) (plugin.DiffResponse, error) {
	return plugin.DiffResult{}, nil
}

func (p *LargeParameterizedProvider) Delete(
	context.Context, plugin.DeleteRequest,
) (plugin.DeleteResponse, error) {
	return plugin.DeleteResponse{}, nil
}
