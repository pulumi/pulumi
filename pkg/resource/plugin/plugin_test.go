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
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	"google.golang.org/grpc/health/grpc_health_v1"
)

func TestLogFlowArgumentPropagation(t *testing.T) {
	t.Parallel()

	engine := "127.0.0.1:12345"

	assert.Equal(t, buildPluginArguments(pluginArgumentOptions{
		pluginArgs: []string{engine},
	}), []string{engine})

	assert.Equal(t, buildPluginArguments(pluginArgumentOptions{
		pluginArgs: []string{engine},
		logFlow:    true,
		verbose:    9,
	}), []string{"-v=9", engine})

	assert.Equal(t, buildPluginArguments(pluginArgumentOptions{
		pluginArgs:  []string{engine},
		logFlow:     true,
		logToStderr: true,
		verbose:     9,
	}), []string{"--logtostderr", "-v=9", engine})

	assert.Equal(t, buildPluginArguments(pluginArgumentOptions{
		pluginArgs:      []string{engine},
		tracingEndpoint: "127.0.0.1:6007",
	}), []string{"--tracing", "127.0.0.1:6007", engine})

	assert.Equal(t, buildPluginArguments(pluginArgumentOptions{
		pluginArgs:      []string{engine},
		logFlow:         true,
		logToStderr:     true,
		verbose:         9,
		tracingEndpoint: "127.0.0.1:6007",
	}), []string{"--logtostderr", "-v=9", "--tracing", "127.0.0.1:6007", "127.0.0.1:12345"})
}

func TestParsePort(t *testing.T) {
	t.Parallel()

	for _, port := range []string{
		"1234",
		" 1234",
		"     1234",
		"1234 ",
		"1234     ",
		"1234\r\n",
		"1234\n",
		"\x1b]9;4;3;\x1b\\\x1b]9;4;0;\x1b\\1234",
		"\x1b]9;4;3;\x1b\\\x1b]9;4;0;\x1b\\ 1234",
		"\x1b]9;4;3;\x1b\\\x1b]9;4;0;\x1b\\ 1234 ",
		"\x1b]9;4;3;\x1b\\\x1b]9;4;0;\x1b\\1234\n",
	} {
		parsedPort, err := parsePort(port)
		require.NoError(t, err)
		require.Equal(t, 1234, parsedPort)
	}

	for _, port := range []string{
		"",
		"banana",
		"0",
		"-1234",
		"100000",
	} {
		_, err := parsePort(port)
		require.Error(t, err) //nolint:forbidigo // pre-existing
	}
}

func TestPrematureExit(t *testing.T) {
	t.Parallel()

	// Start a gRPC server to simulate a provider plugin.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := grpc.NewServer()
	pulumirpc.RegisterResourceProviderServer(server, &pulumirpc.UnimplementedResourceProviderServer{})

	ready := make(chan struct{})
	go func() {
		close(ready)
		server.Serve(listener) //nolint:errcheck
	}()
	<-ready

	port := listener.Addr().(*net.TCPAddr).Port
	conn, err := grpc.NewClient(
		fmt.Sprintf("127.0.0.1:%d", port),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)

	sink := &diag.MockSink{}

	plug := &Plugin{
		Bin:  "test-plugin",
		Conn: conn,
		Kill: func() error { return nil },
		unstructuredOutput: &unstructuredOutput{
			diag: sink,
		},
	}
	plug.unstructuredOutput.output.WriteString("some plugin output\n")

	prov := &provider{
		plug:      plug,
		clientRaw: pulumirpc.NewResourceProviderClient(conn),
	}

	// Simulate a crash: stop the server before calling Close.
	server.Stop()

	err = prov.Close()
	require.NoError(t, err)

	// Verify the "exited prematurely" error was reported.
	require.Len(t, sink.Messages[diag.Error], 1)
	msg := sink.Messages[diag.Error][0].Diag.Message
	require.Contains(t, msg, "exited prematurely")
	require.Contains(t, msg, "some plugin output")
}

// Regression test for https://github.com/pulumi/pulumi/issues/23665. A provider can exit because of the environment, so
// the error must not claim that this is always a bug in the provider.
func TestProviderExitDoesNotBlameProvider(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the provider")
	}

	// run launches a provider that runs script and returns it with the error of newPlugin.
	run := func(t *testing.T, script string) (*Plugin, *diag.MockSink, error) {
		bin := filepath.Join(t.TempDir(), "pulumi-resource-test")
		err := os.WriteFile(bin, []byte("#!/bin/sh\n"+script), 0o700) //nolint:gosec
		require.NoError(t, err)

		sink := &diag.MockSink{}
		ctx, err := NewContextWithHost(t.Context(), sink, sink, &MockHost{}, "", "", nil, nil)
		require.NoError(t, err)

		plug, _, err := newPlugin(ctx, "", bin, "test", apitype.ResourcePlugin, nil, env.Global(), testConnection,
			[]grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}, false)
		return plug, sink, err
	}

	requireMessage := func(t *testing.T, sink *diag.MockSink, what string) {
		require.Len(t, sink.Messages[diag.Error], 1)
		msg := sink.Messages[diag.Error][0].Diag.Message
		require.Contains(t, msg, what)
		require.Contains(t, msg, "a problem with your environment")
		require.Contains(t, msg, "npm error code E401")
		require.NotContains(t, msg, "*always* a bug in the provider")
	}

	t.Run("before the connection", func(t *testing.T) {
		t.Parallel()

		_, sink, err := run(t, "echo 'npm error code E401' >&2\nexit 1\n")
		require.ErrorContains(t, err, "exit status 1")
		requireMessage(t, sink, "failed to start")
	})

	t.Run("after the connection", func(t *testing.T) {
		t.Parallel()

		// The script prints the port of this server, so the connection succeeds although the provider exits.
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		server := grpc.NewServer()
		go server.Serve(listener) //nolint:errcheck
		t.Cleanup(server.Stop)

		plug, sink, err := run(t, fmt.Sprintf("echo %d\necho 'npm error code E401' >&2\nexit 1\n",
			listener.Addr().(*net.TCPAddr).Port))
		require.NoError(t, err)
		require.NoError(t, plug.Close())
		requireMessage(t, sink, "exited prematurely")
	})
}

func TestCheckVersionRange(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name               string
		cliVersion         string
		pulumiVersionRange string
		expectedError      string
	}{
		{
			name:               "exact match",
			cliVersion:         "3.0.0",
			pulumiVersionRange: "3.0.0",
		},
		{
			name:               "greater than",
			cliVersion:         "3.1.0",
			pulumiVersionRange: ">=3.0.0",
		},
		{
			name:               "within range",
			cliVersion:         "3.5.0",
			pulumiVersionRange: ">=3.0.0 <4.0.0",
		},
		{
			name:               "too old",
			cliVersion:         "2.9.0",
			pulumiVersionRange: ">=3.0.0",
			expectedError:      "CLI version 2.9.0 does not satisfy the version range \">=3.0.0\"",
		},
		{
			name:               "too new",
			cliVersion:         "4.0.0",
			pulumiVersionRange: "<4.0.0",
			expectedError:      "CLI version 4.0.0 does not satisfy the version range \"<4.0.0\"",
		},
		{
			name:               "exclude",
			cliVersion:         "3.1.0",
			pulumiVersionRange: ">=3.0.0 !3.1.0",
			expectedError:      "CLI version 3.1.0 does not satisfy the version range \">=3.0.0 !3.1.0\"",
		},
		{
			name:               "exclude 2",
			cliVersion:         "3.1.1",
			pulumiVersionRange: ">=3.0.0 !3.1.0",
		},
		{
			name:               "exclude 3",
			cliVersion:         "3.0.1",
			pulumiVersionRange: ">=3.0.0 !3.1.0",
		},
		{
			name:               "no range",
			cliVersion:         "1.0.0",
			pulumiVersionRange: "",
		},
		{
			name:               "no cli version",
			cliVersion:         "",
			pulumiVersionRange: "1.2.3",
		},
		{
			name:               "cli dev version ok",
			cliVersion:         "3.215.0-alpha.x75fc436",
			pulumiVersionRange: ">=3.214.0",
		},
		{
			name:               "cli dev version bad",
			cliVersion:         "3.215.0-alpha.x75fc436",
			pulumiVersionRange: ">=3.215.0",
			expectedError:      "CLI version 3.215.0-alpha.x75fc436 does not satisfy the version range \">=3.215.0\"",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := ValidatePulumiVersionRange(tt.pulumiVersionRange, tt.cliVersion)

			if tt.expectedError != "" {
				require.ErrorContains(t, err, tt.expectedError)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestCloudCredentialEnvVars(t *testing.T) {
	t.Parallel()

	ctx := &Context{CloudCredentialEnv: map[string]string{"PULUMI_ACCESS_TOKEN": "secret"}}

	t.Run("env is injected", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"PULUMI_ACCESS_TOKEN=secret"}, cloudCredentialEnvVars(ctx))
	})

	t.Run("nil context is safe", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, cloudCredentialEnvVars(nil))
	})
}

func TestExecPluginPassesRunToken(t *testing.T) {
	t.Parallel()

	ctx := &Context{runToken: "run-token", baseContext: t.Context()}
	plug, err := ExecPlugin(ctx, os.Args[0], "test", apitype.ResourcePlugin, []string{"-test.run=^$"}, "", nil, false)
	require.NoError(t, err)
	go func() { _, _ = io.Copy(io.Discard, plug.Stdout) }()
	go func() { _, _ = io.Copy(io.Discard, plug.Stderr) }()
	_, err = plug.Wait(t.Context())
	require.NoError(t, err)

	require.Equal(t, "PULUMI_RPC_TOKEN=run-token", plug.Env[len(plug.Env)-1])
}

func TestPluginDialOptionsSendRunToken(t *testing.T) {
	t.Parallel()

	ctx := &Context{runToken: "run-token"}
	for name, dialOpts := range map[string][]grpc.DialOption{
		"provider":  providerPluginDialOptions(ctx, "", ""),
		"analyzer":  analyzerPluginDialOptions(ctx, ""),
		"converter": converterPluginDialOptions(ctx, "", ""),
		"language":  langRuntimePluginDialOptions(ctx, ""),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			lis, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			server := grpc.NewServer(rpcutil.AuthServerInterceptors("run-token", rpcutil.AuthModeRequire)...)
			grpc_health_v1.RegisterHealthServer(server, health.NewServer())
			go func() { _ = server.Serve(lis) }()
			t.Cleanup(server.Stop)

			conn, err := grpc.NewClient(lis.Addr().String(), dialOpts...)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, conn.Close()) })

			_, err = grpc_health_v1.NewHealthClient(conn).Check(t.Context(), &grpc_health_v1.HealthCheckRequest{})
			require.NoError(t, err)
		})
	}
}
