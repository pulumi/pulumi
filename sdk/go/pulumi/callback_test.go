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

package pulumi

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

func TestCallbackServerRequiresRunToken(t *testing.T) {
	t.Setenv("PULUMI_RPC_TOKEN", "run-token")
	t.Setenv("PULUMI_GRPC_AUTH", "require")

	server, err := newCallbackServer()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, server.Close()) })

	call := func(dialOpts ...grpc.DialOption) error {
		conn, err := grpc.NewClient("127.0.0.1:"+strconv.Itoa(server.handle.Port),
			append(dialOpts, grpc.WithTransportCredentials(insecure.NewCredentials()))...)
		require.NoError(t, err)
		defer func() { require.NoError(t, conn.Close()) }()
		_, err = pulumirpc.NewCallbacksClient(conn).Invoke(t.Context(), &pulumirpc.CallbackInvokeRequest{Token: "unknown"})
		return err
	}

	require.Equal(t, codes.Unauthenticated, status.Code(call()))
	require.ErrorContains(t, call(rpcutil.AuthDialOptions("run-token")...), "callback function not found")
}
