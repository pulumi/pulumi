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

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/pulumi/pulumi/pkg/v3/testing/pulumi-test-language/runner"
	"github.com/pulumi/pulumi/pkg/v3/testing/pulumi-test-language/tests"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
	testingrpc "github.com/pulumi/pulumi/sdk/v3/proto/go/testing"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

// languageProviderHost accepts everything that is needed to set up a language provider, and does nothing.
type languageProviderHost struct {
	pulumirpc.UnimplementedLanguageRuntimeServer
}

func (languageProviderHost) Pack(context.Context, *pulumirpc.PackRequest) (*pulumirpc.PackResponse, error) {
	return &pulumirpc.PackResponse{}, nil
}

func (languageProviderHost) Link(context.Context, *pulumirpc.LinkRequest) (*pulumirpc.LinkResponse, error) {
	return &pulumirpc.LinkResponse{}, nil
}

func (languageProviderHost) InstallDependencies(
	*pulumirpc.InstallDependenciesRequest, pulumirpc.LanguageRuntime_InstallDependenciesServer,
) error {
	return nil
}

// Test that language tests can set up their language providers at the same time. Run with -race.
func TestConcurrentLanguageProviders(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	providersDir := t.TempDir()
	var names []string
	for name, test := range tests.LanguageTests {
		for _, provider := range test.LanguageProviders {
			require.NoError(t, os.MkdirAll(filepath.Join(providersDir, provider), 0o700))
		}
		if len(test.LanguageProviders) > 0 {
			names = append(names, name)
		}
	}

	handle, err := rpcutil.ServeWithOptions(rpcutil.ServeOptions{
		Init: func(srv *grpc.Server) error {
			pulumirpc.RegisterLanguageRuntimeServer(srv, languageProviderHost{})
			return nil
		},
	})
	require.NoError(t, err)

	// One round does not always hit the race.
	for range 10 {
		// Without test data, every test stops right after it has set up its providers.
		engine := runner.NewLanguageTestServer(fstest.MapFS{}, tests.LanguageTests)
		prepare, err := engine.PrepareLanguageTests(ctx, &testingrpc.PrepareLanguageTestsRequest{
			LanguagePluginName:   "mock",
			LanguagePluginTarget: fmt.Sprintf("127.0.0.1:%d", handle.Port),
			TemporaryDirectory:   t.TempDir(),
			SnapshotDirectory:    t.TempDir(),
			ProvidersDirectory:   providersDir,
		})
		require.NoError(t, err)

		var wg sync.WaitGroup
		for _, name := range names {
			wg.Go(func() {
				_, err := engine.RunLanguageTest(ctx, &testingrpc.RunLanguageTestRequest{Token: prepare.Token, Test: name})
				assert.ErrorContains(t, err, "copy source test data", name)
			})
		}
		wg.Wait()
	}
}
