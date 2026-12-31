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

package plugin

import (
	"context"
	"fmt"

	"github.com/blang/semver"
	"github.com/grpc-ecosystem/grpc-opentracing/go/otgrpc"
	"github.com/hashicorp/hcl/v2"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/propertyrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil/rpcerror"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

// converter reflects a converter plugin, loaded dynamically from another process over gRPC.
type converter struct {
	name      string
	plug      *Plugin                   // the actual plugin process wrapper.
	clientRaw pulumirpc.ConverterClient // the raw provider client; usually unsafe to use directly.
}

func NewConverter(ctx *Context, name string, version *semver.Version) (Converter, error) {
	prefix := fmt.Sprintf("%v (converter)", name)

	// Load the plugin's path by using the standard workspace logic.
	path, err := workspace.GetPluginPath(
		ctx.baseContext, ctx.Diag,
		workspace.PluginDescriptor{Name: name, Version: version, Kind: apitype.ConverterPlugin},
		ctx.ProjectPlugins())
	if err != nil {
		return nil, err
	}

	contract.Assertf(path != "", "unexpected empty path for plugin %s", name)

	plug, _, err := newPlugin(ctx, ctx.Pwd, path, prefix,
		apitype.ConverterPlugin, []string{}, env.Global(),
		testConnection, converterPluginDialOptions(ctx, name, ""),
		ctx.Host.AttachDebugger(DebugSpec{Type: DebugTypePlugin, Name: name}))
	if err != nil {
		return nil, err
	}

	contract.Assertf(plug != nil, "unexpected nil converter plugin for %s", name)

	c := &converter{
		name:      name,
		plug:      plug,
		clientRaw: pulumirpc.NewConverterClient(plug.Conn),
	}

	return c, nil
}

func converterPluginDialOptions(ctx *Context, name string, path string) []grpc.DialOption {
	dialOpts := append(
		rpcutil.TracingInterceptorDialOptions(otgrpc.SpanDecorator(decorateProviderSpans)),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		rpcutil.GrpcChannelOptions(),
	)
	dialOpts = append(dialOpts, rpcutil.AuthDialOptions(ctx.RunToken())...)

	if ctx.DialOptions != nil {
		metadata := map[string]any{
			"mode": "client",
			"kind": "converter",
		}
		if name != "" {
			metadata["name"] = name
		}
		if path != "" {
			metadata["path"] = path
		}
		dialOpts = append(dialOpts, ctx.DialOptions(metadata)...)
	}

	return dialOpts
}

// label returns a base label for tracing functions.
func (c *converter) label() string {
	return fmt.Sprintf("Converter[%s, %p]", c.name, c)
}

func (c *converter) Close() error {
	if c.plug == nil {
		return nil
	}
	return c.plug.Close()
}

func (c *converter) ConvertState(ctx context.Context, req *ConvertStateRequest) (*ConvertStateResponse, error) {
	label := c.label() + ".ConvertState"
	logging.V(7).Infof("%s executing", label)

	resp, err := c.clientRaw.ConvertState(ctx, &pulumirpc.ConvertStateRequest{
		MapperTarget:   req.MapperTarget,
		Args:           req.Args,
		LoaderTarget:   req.LoaderTarget,
		ResolverTarget: req.ResolverTarget,
	})
	if err != nil {
		rpcError := rpcerror.Convert(err)
		logging.V(8).Infof("%s converter received rpc error `%s`: `%s`", label, rpcError.Code(), rpcError.Message())
		return nil, err
	}

	resources := make([]ResourceImport, len(resp.Resources))
	for i, res := range resp.Resources {
		resources[i] = ResourceImport{
			Type:              res.Type,
			Name:              res.Name,
			ID:                res.Id,
			Version:           res.Version,
			PluginDownloadURL: res.PluginDownloadURL,
			LogicalName:       res.LogicalName,
			IsRemote:          res.IsRemote,
			IsComponent:       res.IsComponent,
			Parent:            res.Parent,
			Properties:        res.Properties,
			Provider:          res.Provider,
		}
		if p := res.Parameterization; p != nil {
			resources[i].Parameterization = &ResourceParameterization{
				PluginName:    p.PluginName,
				PluginVersion: p.PluginVersion,
				Value:         p.Value,
			}
		}
		if e := res.Extension; e != nil {
			resources[i].Extension = &ResourceExtension{
				Name:    e.Name,
				Version: e.Version,
				Value:   e.Value,
			}
		}
		if res.Inputs != nil {
			raw, err := propertyrpc.Unmarshal(res.Inputs)
			if err != nil {
				return nil, fmt.Errorf("unmarshaling inputs for resource %q: %w", res.Name, err)
			}
			inputs, err := FilterProperties(raw, FilterOptions{KeepSecrets: true})
			if err != nil {
				return nil, fmt.Errorf("filtering inputs for resource %q: %w", res.Name, err)
			}
			resources[i].Inputs = &inputs
		}
		if res.Outputs != nil {
			raw, err := propertyrpc.Unmarshal(res.Outputs)
			if err != nil {
				return nil, fmt.Errorf("unmarshaling outputs for resource %q: %w", res.Name, err)
			}
			outputs, err := FilterProperties(raw, FilterOptions{KeepSecrets: true})
			if err != nil {
				return nil, fmt.Errorf("filtering outputs for resource %q: %w", res.Name, err)
			}
			resources[i].Outputs = &outputs
		}
	}

	// Translate the rpc diagnostics into hcl.Diagnostics.
	var diags hcl.Diagnostics
	for _, rpcDiag := range resp.Diagnostics {
		diags = append(diags, RPCDiagnosticToHclDiagnostic(rpcDiag))
	}

	logging.V(7).Infof("%s success", label)
	return &ConvertStateResponse{
		Resources:   resources,
		Diagnostics: diags,
	}, nil
}

func (c *converter) ConvertProgram(ctx context.Context, req *ConvertProgramRequest) (*ConvertProgramResponse, error) {
	label := c.label() + ".ConvertProgram"
	logging.V(7).Infof("%s executing", label)

	resp, err := c.clientRaw.ConvertProgram(ctx, &pulumirpc.ConvertProgramRequest{
		SourceDirectory:           req.SourceDirectory,
		TargetDirectory:           req.TargetDirectory,
		MapperTarget:              req.MapperTarget,
		LoaderTarget:              req.LoaderTarget,
		Args:                      req.Args,
		GeneratedProjectDirectory: req.GeneratedProjectDirectory,
	})
	if err != nil {
		rpcError := rpcerror.Convert(err)
		logging.V(8).Infof("%s converter received rpc error `%s`: `%s`", label, rpcError.Code(), rpcError.Message())
		return nil, err
	}

	// Translate the rpc diagnostics into hcl.Diagnostics.
	var diags hcl.Diagnostics
	for _, rpcDiag := range resp.Diagnostics {
		diags = append(diags, RPCDiagnosticToHclDiagnostic(rpcDiag))
	}

	logging.V(7).Infof("%s success", label)
	return &ConvertProgramResponse{
		Diagnostics: diags,
	}, nil
}

func (c *converter) ConvertSnippet(
	ctx context.Context, req *ConvertSnippetRequest,
) (*ConvertSnippetResponse, error) {
	label := c.label() + ".ConvertSnippet"
	logging.V(7).Infof("%s executing", label)

	resp, err := c.clientRaw.ConvertSnippet(ctx, &pulumirpc.ConvertSnippetRequest{
		Filename:     req.Filename,
		Source:       req.Source,
		TargetLoader: req.TargetLoader,
		Package:      req.Package,
		Token:        req.Token,
		Attributes:   req.Attributes,
		Resources:    convertSnippetResourceReferencesToRPC(req.Resources),
	})
	if err != nil {
		rpcError := rpcerror.Convert(err)
		logging.V(8).Infof("%s converter received rpc error `%s`: `%s`", label, rpcError.Code(), rpcError.Message())
		return nil, err
	}

	var diags hcl.Diagnostics
	for _, rpcDiag := range resp.Diagnostics {
		diags = append(diags, RPCDiagnosticToHclDiagnostic(rpcDiag))
	}

	logging.V(7).Infof("%s success", label)
	return &ConvertSnippetResponse{
		Diagnostics:   diags,
		Filename:      resp.Filename,
		Source:        resp.Source,
		Attributes:    resp.Attributes,
		ResourceNames: resp.ResourceNames,
	}, nil
}

func convertSnippetResourceReferencesToRPC(
	resources map[string]ConvertSnippetResourceReference,
) map[string]*pulumirpc.ConvertSnippetRequest_ResourceReference {
	if len(resources) == 0 {
		return nil
	}
	result := make(map[string]*pulumirpc.ConvertSnippetRequest_ResourceReference, len(resources))
	for name, res := range resources {
		result[name] = &pulumirpc.ConvertSnippetRequest_ResourceReference{
			Token:   res.Token,
			Package: res.Package,
		}
	}
	return result
}
