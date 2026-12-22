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

package convert

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pkghost "github.com/pulumi/pulumi/pkg/v3/host"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/testing/diagtest"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	codegenrpc "github.com/pulumi/pulumi/sdk/v3/proto/go/codegen"
)

// TestMapperServerFromHost_RealProvider verifies the full mapper handshake loop against a real provider binary:
//
//  1. The host boots the test provider and sends it a mapper target as part of the handshake.
//  2. An invoke on the provider dials that target and asks the engine's mapper for the "sometf" mapping.
//  3. The engine's mapper enumerates installed plugins, boots a second instance of the same provider, and retrieves
//     the mapping it advertises via GetMappings/GetMapping.
//
// Uses t.Setenv, so it cannot be parallel.
func TestMapperServerFromHost_RealProvider(t *testing.T) {
	// Build the test provider into the plugin layout of a fake PULUMI_HOME, where both the host's plugin loader and
	// the mapper's plugin enumeration will find it.
	home := t.TempDir()
	binName := "pulumi-resource-mapptest"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	pluginDir := filepath.Join(home, "plugins", "resource-mapptest-v1.0.0")
	require.NoError(t, os.MkdirAll(pluginDir, 0o755))

	build := exec.Command("go", "build", "-o", filepath.Join(pluginDir, binName), "./testdata/mapper-provider")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	out, err := build.CombinedOutput()
	require.NoError(t, err, "building test provider: %s", out)

	t.Setenv("PULUMI_HOME", home)

	sink := diagtest.LogSink(t)
	pluginHost, err := pkghost.New(context.WithoutCancel(t.Context()), sink, sink, nil, nil,
		nil, NewMapperServerFromContext, nil)
	require.NoError(t, err)
	defer func() { require.NoError(t, pluginHost.Close()) }()
	pctx, err := plugin.NewContext(t.Context(), sink, sink, pluginHost, nil, t.TempDir(), nil, false, nil, nil)
	require.NoError(t, err)
	defer pctx.Close()

	p, err := pctx.Host.Provider(pctx, workspace.PluginDescriptor{
		Name: "mapptest",
		Kind: apitype.ResourcePlugin,
	}, env.Global())
	require.NoError(t, err)

	typ := tokens.Type("pulumi:providers:mapptest")
	_, err = p.Configure(t.Context(), plugin.ConfigureRequest{Type: &typ})
	require.NoError(t, err)

	res, err := p.Invoke(t.Context(), plugin.InvokeRequest{
		Tok:  "mapptest:index:getMapping",
		Args: property.Map{},
	})
	require.NoError(t, err)
	require.Empty(t, res.Failures)
	assert.Equal(t, property.NewMap(map[string]property.Value{
		"mapping": property.New(`{"hello":"world"}`),
	}), res.Properties)
}

func TestMapperClientSendsRunToken(t *testing.T) {
	cancel := make(chan bool)
	handle, err := rpcutil.ServeWithOptions(rpcutil.ServeOptions{
		Cancel: cancel,
		Init: func(srv *grpc.Server) error {
			codegenrpc.RegisterMapperServer(srv, codegenrpc.UnimplementedMapperServer{})
			return nil
		},
		Options: rpcutil.AuthServerInterceptors("run-token", rpcutil.AuthModeRequire),
	})
	require.NoError(t, err)
	t.Cleanup(func() { close(cancel); <-handle.Done })
	addr := fmt.Sprintf("127.0.0.1:%d", handle.Port)

	call := func() error {
		mapper, err := NewMapperClient(addr)
		require.NoError(t, err)
		client := mapper.(*mapperClient)
		defer func() { require.NoError(t, client.Close()) }()
		_, err = client.clientRaw.GetMapping(t.Context(), &codegenrpc.GetMappingRequest{})
		return err
	}

	t.Setenv("PULUMI_RPC_TOKEN", "run-token")
	require.Equal(t, codes.Unimplemented, status.Code(call()))
	t.Setenv("PULUMI_RPC_TOKEN", "")
	require.Equal(t, codes.Unauthenticated, status.Code(call()))
}
