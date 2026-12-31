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

package rpcutil

import (
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func newAuthTestClient(
	t *testing.T, serverOpts []grpc.ServerOption, dialOpts []grpc.DialOption,
) grpc_health_v1.HealthClient {
	t.Helper()

	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer(serverOpts...)
	grpc_health_v1.RegisterHealthServer(server, health.NewServer())
	go func() {
		_ = server.Serve(listener)
	}()
	t.Cleanup(server.Stop)

	conn, err := grpc.NewClient("passthrough:///bufnet", append([]grpc.DialOption{
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	}, dialOpts...)...)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	return grpc_health_v1.NewHealthClient(conn)
}

func callUnaryAndStream(ctx context.Context, client grpc_health_v1.HealthClient) (error, error) {
	_, unaryErr := client.Check(ctx, &grpc_health_v1.HealthCheckRequest{})

	stream, err := client.Watch(ctx, &grpc_health_v1.HealthCheckRequest{})
	if err != nil {
		return unaryErr, err
	}
	_, streamErr := stream.Recv()
	return unaryErr, streamErr
}

func TestAuthInterceptors(t *testing.T) {
	t.Parallel()

	const token = "expected-token"

	clients := []struct {
		name          string
		dialOpts      []grpc.DialOption
		metadata      metadata.MD
		authenticated bool
	}{
		{name: "valid token", dialOpts: AuthDialOptions(token), authenticated: true},
		{name: "no token"},
		{name: "wrong token", dialOpts: AuthDialOptions("other-token")},
		{name: "empty token", dialOpts: AuthDialOptions("")},
		{name: "missing bearer prefix", metadata: metadata.Pairs("authorization", token)},
		{
			name:     "duplicate authorization",
			dialOpts: AuthDialOptions(token),
			metadata: metadata.Pairs("authorization", "Bearer "+token),
		},
	}

	for _, mode := range []AuthMode{AuthModeDisable, AuthModeWarn, AuthModeRequire} {
		for _, c := range clients {
			t.Run(mode.String()+"/"+c.name, func(t *testing.T) {
				t.Parallel()

				client := newAuthTestClient(t, AuthServerInterceptors(token, mode), c.dialOpts)
				ctx := t.Context()
				if c.metadata != nil {
					ctx = metadata.NewOutgoingContext(ctx, c.metadata)
				}

				unaryErr, streamErr := callUnaryAndStream(ctx, client)
				if c.authenticated || mode != AuthModeRequire {
					require.NoError(t, unaryErr)
					require.NoError(t, streamErr)
				} else {
					require.Equal(t, codes.Unauthenticated, status.Code(unaryErr))
					require.Equal(t, codes.Unauthenticated, status.Code(streamErr))
				}
			})
		}
	}
}

func TestAuthServerInterceptorsWithoutExpectedToken(t *testing.T) {
	t.Parallel()

	for mode, code := range map[AuthMode]codes.Code{AuthModeRequire: codes.Unauthenticated, AuthModeWarn: codes.OK} {
		client := newAuthTestClient(t, AuthServerInterceptors("", mode), AuthDialOptions(""))
		for _, md := range []metadata.MD{nil, metadata.Pairs("authorization", "Bearer ")} {
			ctx := t.Context()
			if md != nil {
				ctx = metadata.NewOutgoingContext(ctx, md)
			}
			unaryErr, streamErr := callUnaryAndStream(ctx, client)
			require.Equal(t, code, status.Code(unaryErr), "mode %v, metadata %v", mode, md)
			require.Equal(t, code, status.Code(streamErr), "mode %v, metadata %v", mode, md)
		}
	}
}

func TestParseAuthMode(t *testing.T) {
	t.Parallel()

	for _, mode := range []AuthMode{AuthModeDisable, AuthModeWarn, AuthModeRequire} {
		parsed, err := ParseAuthMode(mode.String())
		require.NoError(t, err)
		require.Equal(t, mode, parsed)
	}

	_, err := ParseAuthMode("required")
	require.ErrorContains(t, err, `invalid gRPC auth mode "required"`)
}

func TestAuthModeFromEnv(t *testing.T) {
	t.Setenv("PULUMI_GRPC_AUTH", "")
	mode, err := AuthModeFromEnv()
	require.NoError(t, err)
	require.Equal(t, AuthModeDisable, mode)

	t.Setenv("PULUMI_GRPC_AUTH", "require")
	mode, err = AuthModeFromEnv()
	require.NoError(t, err)
	require.Equal(t, AuthModeRequire, mode)

	t.Setenv("PULUMI_GRPC_AUTH", "bogus")
	_, err = AuthModeFromEnv()
	require.ErrorContains(t, err, `invalid gRPC auth mode "bogus"`)
}

func TestAuthServerInterceptorsFromEnv(t *testing.T) {
	t.Setenv("PULUMI_RPC_TOKEN", "expected-token")
	t.Setenv("PULUMI_GRPC_AUTH", "require")

	opts, err := AuthServerInterceptorsFromEnv()
	require.NoError(t, err)
	client := newAuthTestClient(t, opts, nil)
	_, err = client.Check(t.Context(), &grpc_health_v1.HealthCheckRequest{})
	require.Equal(t, codes.Unauthenticated, status.Code(err))

	t.Setenv("PULUMI_GRPC_AUTH", "bogus")
	_, err = AuthServerInterceptorsFromEnv()
	require.ErrorContains(t, err, `invalid gRPC auth mode "bogus"`)
}

func TestNewRunToken(t *testing.T) {
	t.Parallel()

	a := NewRunToken()
	b := NewRunToken()
	require.NotEqual(t, a, b)

	raw, err := base64.RawURLEncoding.DecodeString(a)
	require.NoError(t, err)
	require.Len(t, raw, 32)
}

func TestHealthcheckSendsRunToken(t *testing.T) {
	cancel := make(chan bool)
	handle, err := ServeWithOptions(ServeOptions{
		Cancel:  cancel,
		Options: AuthServerInterceptors("run-token", AuthModeRequire),
	})
	require.NoError(t, err)
	t.Cleanup(func() { close(cancel); <-handle.Done })
	addr := fmt.Sprintf("127.0.0.1:%d", handle.Port)

	healthcheck := func() <-chan struct{} {
		ctx, stop := context.WithCancel(t.Context())
		t.Cleanup(stop)
		unhealthy := make(chan struct{})
		require.NoError(t, Healthcheck(ctx, addr, 10*time.Millisecond, func() { close(unhealthy) }))
		return unhealthy
	}

	t.Setenv("PULUMI_RPC_TOKEN", "run-token")
	select {
	case <-healthcheck():
		require.FailNow(t, "healthcheck with the run token reported the server as unhealthy")
	case <-time.After(200 * time.Millisecond):
	}

	t.Setenv("PULUMI_RPC_TOKEN", "")
	select {
	case <-healthcheck():
	case <-time.After(5 * time.Second):
		require.FailNow(t, "healthcheck without the run token did not report the server as unhealthy")
	}
}

func TestInheritedOrNewRunToken(t *testing.T) {
	t.Setenv("PULUMI_RPC_TOKEN", "")
	minted := inheritedOrNewRunToken()
	require.NotEmpty(t, minted)
	require.Equal(t, minted, os.Getenv("PULUMI_RPC_TOKEN"))

	t.Setenv("PULUMI_RPC_TOKEN", "inherited-token")
	require.Equal(t, "inherited-token", inheritedOrNewRunToken())
}
