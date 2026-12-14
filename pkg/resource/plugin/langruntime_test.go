// Copyright 2024, Pulumi Corporation.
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
	"errors"
	"io"
	"testing"

	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"google.golang.org/protobuf/types/known/emptypb"

	grpc "google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestMakeExecutablePromptChoices(t *testing.T) {
	t.Parallel()

	// Not found executables come after the found ones, and have a [not found] suffix.
	choices := MakeExecutablePromptChoices("executable_that_does_not_exist_in_path", "ls")
	require.Len(t, choices, 2)
	require.Equal(t, choices[0].StringValue, "ls")
	require.Equal(t, choices[0].DisplayName, "ls")
	require.Equal(t, choices[1].StringValue, "executable_that_does_not_exist_in_path")
	require.Equal(t, choices[1].DisplayName, "executable_that_does_not_exist_in_path [not found]")

	// Executables are not reordered within their group.
	choices = MakeExecutablePromptChoices("ls", "cat", "zzz_does_not_exist", "aaa_does_not_exist")
	require.Equal(t, choices[0].StringValue, "ls")
	require.Equal(t, choices[0].DisplayName, "ls")
	require.Equal(t, choices[1].StringValue, "cat")
	require.Equal(t, choices[1].DisplayName, "cat")
	require.Equal(t, choices[2].StringValue, "zzz_does_not_exist")
	require.Equal(t, choices[2].DisplayName, "zzz_does_not_exist [not found]")
	require.Equal(t, choices[3].StringValue, "aaa_does_not_exist")
	require.Equal(t, choices[3].DisplayName, "aaa_does_not_exist [not found]")
}

type MockLanguageRuntimeClient struct {
	InstallDependenciesF func(context.Context, *pulumirpc.InstallDependenciesRequest) (
		pulumirpc.LanguageRuntime_InstallDependenciesClient, error,
	)
	RunPluginF (func(ctx context.Context, info *pulumirpc.RunPluginRequest,
	) (pulumirpc.LanguageRuntime_RunPluginClient, error))
}

func (m *MockLanguageRuntimeClient) RunPlugin(
	ctx context.Context, info *pulumirpc.RunPluginRequest, _ ...grpc.CallOption,
) (pulumirpc.LanguageRuntime_RunPluginClient, error) {
	return m.RunPluginF(ctx, info)
}

func (m *MockLanguageRuntimeClient) GetRequiredPackages(
	ctx context.Context, in *pulumirpc.GetRequiredPackagesRequest, opts ...grpc.CallOption,
) (*pulumirpc.GetRequiredPackagesResponse, error) {
	panic("not implemented")
}

func (m *MockLanguageRuntimeClient) GetRequiredPlugins(
	ctx context.Context, in *pulumirpc.GetRequiredPluginsRequest, opts ...grpc.CallOption,
) (*pulumirpc.GetRequiredPluginsResponse, error) {
	panic("not implemented")
}

func (m *MockLanguageRuntimeClient) Run(
	ctx context.Context, in *pulumirpc.RunRequest, opts ...grpc.CallOption,
) (*pulumirpc.RunResponse, error) {
	panic("not implemented")
}

func (m *MockLanguageRuntimeClient) GetPluginInfo(
	ctx context.Context, in *emptypb.Empty, opts ...grpc.CallOption,
) (*pulumirpc.PluginInfo, error) {
	panic("not implemented")
}

func (m *MockLanguageRuntimeClient) InstallDependencies(
	ctx context.Context, in *pulumirpc.InstallDependenciesRequest, opts ...grpc.CallOption,
) (pulumirpc.LanguageRuntime_InstallDependenciesClient, error) {
	return m.InstallDependenciesF(ctx, in)
}

func (m *MockLanguageRuntimeClient) RuntimeOptionsPrompts(
	ctx context.Context, in *pulumirpc.RuntimeOptionsRequest, opts ...grpc.CallOption,
) (*pulumirpc.RuntimeOptionsResponse, error) {
	panic("not implemented")
}

func (m *MockLanguageRuntimeClient) Template(
	ctx context.Context, in *pulumirpc.TemplateRequest, opts ...grpc.CallOption,
) (*pulumirpc.TemplateResponse, error) {
	panic("not implemented")
}

func (m *MockLanguageRuntimeClient) About(
	ctx context.Context, in *pulumirpc.AboutRequest, opts ...grpc.CallOption,
) (*pulumirpc.AboutResponse, error) {
	panic("not implemented")
}

func (m *MockLanguageRuntimeClient) GetProgramDependencies(
	ctx context.Context, in *pulumirpc.GetProgramDependenciesRequest, opts ...grpc.CallOption,
) (*pulumirpc.GetProgramDependenciesResponse, error) {
	panic("not implemented")
}

func (m *MockLanguageRuntimeClient) GenerateProgram(
	ctx context.Context, in *pulumirpc.GenerateProgramRequest, opts ...grpc.CallOption,
) (*pulumirpc.GenerateProgramResponse, error) {
	panic("not implemented")
}

func (m *MockLanguageRuntimeClient) GenerateProject(
	ctx context.Context, in *pulumirpc.GenerateProjectRequest, opts ...grpc.CallOption,
) (*pulumirpc.GenerateProjectResponse, error) {
	panic("not implemented")
}

func (m *MockLanguageRuntimeClient) GeneratePackage(
	ctx context.Context, in *pulumirpc.GeneratePackageRequest, opts ...grpc.CallOption,
) (*pulumirpc.GeneratePackageResponse, error) {
	panic("not implemented")
}

func (m *MockLanguageRuntimeClient) Pack(
	ctx context.Context, in *pulumirpc.PackRequest, opts ...grpc.CallOption,
) (*pulumirpc.PackResponse, error) {
	panic("not implemented")
}

func (m *MockLanguageRuntimeClient) Link(
	ctx context.Context, in *pulumirpc.LinkRequest, opts ...grpc.CallOption,
) (*pulumirpc.LinkResponse, error) {
	panic("not implemented")
}

func (m *MockLanguageRuntimeClient) Handshake(
	ctx context.Context, req *pulumirpc.LanguageHandshakeRequest, opts ...grpc.CallOption,
) (*pulumirpc.LanguageHandshakeResponse, error) {
	panic("not implemented")
}

func (m *MockLanguageRuntimeClient) Cancel(
	ctx context.Context, req *emptypb.Empty, opts ...grpc.CallOption,
) (*emptypb.Empty, error) {
	panic("not implemented")
}

func TestRunPluginPassesCorrectPwd(t *testing.T) {
	t.Parallel()

	returnErr := errors.New("erroring so we don't need to implement the whole thing")
	mockLanguageRuntime := &MockLanguageRuntimeClient{
		RunPluginF: func(
			ctx context.Context, info *pulumirpc.RunPluginRequest,
		) (pulumirpc.LanguageRuntime_RunPluginClient, error) {
			require.Equal(t, "/tmp", info.Pwd)
			return nil, returnErr
		},
	}

	host := &langhost{
		runtime: "go",
		plug:    nil,
		client:  mockLanguageRuntime,
	}

	// Test that the plugin is run with the correct working directory.
	_, _, _, err := host.RunPlugin(t.Context(), RunPluginInfo{
		WorkingDirectory: "/tmp",
	})
	require.Equal(t, returnErr, err)
}

func TestRunPluginPassesLoaderAddress(t *testing.T) {
	t.Parallel()

	const expectedLoaderAddr = "127.0.0.1:12345"

	mockLanguageRuntime := &MockLanguageRuntimeClient{
		RunPluginF: func(
			ctx context.Context, info *pulumirpc.RunPluginRequest,
		) (pulumirpc.LanguageRuntime_RunPluginClient, error) {
			require.Equal(t, expectedLoaderAddr, info.LoaderTarget)
			return nil, assert.AnError
		},
	}

	host := &langhost{
		runtime: "test",
		plug:    nil,
		client:  mockLanguageRuntime,
	}

	_, _, _, err := host.RunPlugin(t.Context(), RunPluginInfo{
		WorkingDirectory: "/tmp",
		LoaderAddress:    expectedLoaderAddr,
	})
	require.ErrorIs(t, err, assert.AnError)
}

type installDependenciesStream struct {
	grpc.ClientStream
	response *pulumirpc.InstallDependenciesResponse
	err      error
}

func (s *installDependenciesStream) Recv() (*pulumirpc.InstallDependenciesResponse, error) {
	if s.response != nil {
		response := s.response
		s.response = nil
		return response, nil
	}
	return nil, s.err
}

func TestInstallDependenciesStreamCompletion(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		err  error
	}{
		{name: "success", err: io.EOF},
		{name: "missing toolchain", err: status.Error(codes.Unknown, "Could not find uv executable")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			host := &langhost{client: &MockLanguageRuntimeClient{
				InstallDependenciesF: func(context.Context, *pulumirpc.InstallDependenciesRequest) (
					pulumirpc.LanguageRuntime_InstallDependenciesClient, error,
				) {
					return &installDependenciesStream{
						response: &pulumirpc.InstallDependenciesResponse{
							Stdout: []byte("Installing dependencies...\n"),
							Stderr: []byte("installer details\n"),
						},
						err: tt.err,
					}, nil
				},
			}}
			stdout, stderr, done, err := host.InstallDependencies(t.Context(), InstallDependenciesRequest{})
			require.NoError(t, err)

			stdoutDone := make(chan struct{})
			var stdoutOutput []byte
			var stdoutErr error
			go func() {
				defer close(stdoutDone)
				stdoutOutput, stdoutErr = io.ReadAll(stdout)
			}()
			output, err := io.ReadAll(stderr)
			require.NoError(t, err)
			assert.Equal(t, "installer details\n", string(output))
			<-stdoutDone
			require.NoError(t, stdoutErr)
			assert.Equal(t, "Installing dependencies...\n", string(stdoutOutput))

			err = <-done
			if tt.err == io.EOF {
				require.NoError(t, err)
			} else {
				require.EqualError(t, err, status.Convert(tt.err).Message())
			}
		})
	}
}
