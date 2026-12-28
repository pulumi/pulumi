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

package auto

import (
	"context"
	"net"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

type fakeMonitor struct {
	pulumirpc.UnimplementedResourceMonitorServer

	signalErr   error
	signalCalls atomic.Int32
}

func (m *fakeMonitor) GetDeploymentInfo(
	_ context.Context, _ *emptypb.Empty,
) (*pulumirpc.DeploymentInfo, error) {
	return &pulumirpc.DeploymentInfo{}, nil
}

func (m *fakeMonitor) RegisterResource(
	_ context.Context, _ *pulumirpc.RegisterResourceRequest,
) (*pulumirpc.RegisterResourceResponse, error) {
	return &pulumirpc.RegisterResourceResponse{
		Urn: "urn:pulumi:dev::test::pulumi:pulumi:Stack::test-dev",
	}, nil
}

func (m *fakeMonitor) RegisterResourceOutputs(
	_ context.Context, _ *pulumirpc.RegisterResourceOutputsRequest,
) (*emptypb.Empty, error) {
	return &emptypb.Empty{}, nil
}

func (m *fakeMonitor) SignalAndWaitForShutdown(
	_ context.Context, _ *emptypb.Empty,
) (*emptypb.Empty, error) {
	m.signalCalls.Add(1)
	if m.signalErr != nil {
		return nil, m.signalErr
	}
	return &emptypb.Empty{}, nil
}

func TestLanguageRuntimeRunSignalsShutdown(t *testing.T) {
	t.Setenv("PULUMI_GRPC_AUTH", "disable")

	tests := []struct {
		name       string
		signalErr  error
		wantError  string
		wantErrSub string
	}{
		{name: "success"},
		{
			name:       "unknown error is reported",
			signalErr:  status.Error(codes.Unknown, "shutdown blew up"),
			wantErrSub: "error waiting for shutdown",
		},
		{
			name:      "unimplemented is ignored",
			signalErr: status.Error(codes.Unimplemented, "not implemented"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeMonitor{signalErr: tt.signalErr}

			lis, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)

			grpcServer := grpc.NewServer()
			pulumirpc.RegisterResourceMonitorServer(grpcServer, fake)
			pulumirpc.RegisterEngineServer(grpcServer, pulumirpc.UnimplementedEngineServer{})
			go func() { _ = grpcServer.Serve(lis) }()
			t.Cleanup(grpcServer.Stop)

			server, err := startLanguageRuntimeServer(func(*pulumi.Context) error { return nil })
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, server.Close()) })

			addr := lis.Addr().String()
			resp, err := server.Run(t.Context(), &pulumirpc.RunRequest{
				MonitorAddress: addr,
				Args:           []string{addr},
				Project:        "test",
				Stack:          "dev",
			})
			require.NoError(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, int32(1), fake.signalCalls.Load())
			if tt.wantErrSub != "" {
				assert.Contains(t, resp.Error, tt.wantErrSub)
			} else {
				assert.Empty(t, resp.Error)
			}
		})
	}
}
