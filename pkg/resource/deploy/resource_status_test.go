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

package deploy

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/deploytest"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

func TestResourceStatusServerRequiresRunToken(t *testing.T) {
	t.Setenv("PULUMI_GRPC_AUTH", "require")

	plugctx, err := plugin.NewContext(t.Context(),
		&deploytest.NoopSink{}, &deploytest.NoopSink{},
		deploytest.NewPluginHostF(nil, nil, nil, nil, nil)(),
		nil, "", nil, false, nil, nil)
	require.NoError(t, err)
	rs, err := newResourceStatusServer(&Deployment{ctx: plugctx})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, rs.Close()) })

	call := func(dialOpts ...grpc.DialOption) error {
		conn, err := grpc.NewClient(rs.Address(),
			append(dialOpts, grpc.WithTransportCredentials(insecure.NewCredentials()))...)
		require.NoError(t, err)
		defer func() { require.NoError(t, conn.Close()) }()
		_, err = pulumirpc.NewResourceStatusClient(conn).PublishViewSteps(t.Context(),
			&pulumirpc.PublishViewStepsRequest{Token: "unknown"})
		return err
	}

	require.Equal(t, codes.Unauthenticated, status.Code(call()))
	require.ErrorContains(t, call(rpcutil.AuthDialOptions(plugctx.RunToken())...), "token unknown not found")
}
