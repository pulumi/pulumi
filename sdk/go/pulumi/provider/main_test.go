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

package provider

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestMainContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	err := MainContext(ctx, "short-lived-test-provider",
		func(_ *HostClient) (pulumirpc.ResourceProviderServer, error) {
			return pulumirpc.UnimplementedResourceProviderServer{}, nil
		},
	)

	// The provider should have respected our context's timeout.
	require.NoError(t, err)
}

func TestNewHostClientSendsRunToken(t *testing.T) {
	cancel := make(chan bool)
	handle, err := rpcutil.ServeWithOptions(rpcutil.ServeOptions{
		Cancel: cancel,
		Init: func(srv *grpc.Server) error {
			pulumirpc.RegisterEngineServer(srv, pulumirpc.UnimplementedEngineServer{})
			return nil
		},
		Options: rpcutil.AuthServerInterceptors("run-token", rpcutil.AuthModeRequire),
	})
	require.NoError(t, err)
	t.Cleanup(func() { close(cancel); <-handle.Done })
	addr := fmt.Sprintf("127.0.0.1:%d", handle.Port)

	call := func() error {
		host, err := NewHostClient(addr)
		require.NoError(t, err)
		defer func() { require.NoError(t, host.Close()) }()
		_, err = host.client.GetRootResource(t.Context(), &pulumirpc.GetRootResourceRequest{})
		return err
	}

	t.Setenv("PULUMI_RPC_TOKEN", "run-token")
	require.Equal(t, codes.Unimplemented, status.Code(call()))
	t.Setenv("PULUMI_RPC_TOKEN", "")
	require.Equal(t, codes.Unauthenticated, status.Code(call()))
}
