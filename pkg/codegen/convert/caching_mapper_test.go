// Copyright 2025, Pulumi Corporation.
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
	"strconv"
	"sync"
	"testing"

	"github.com/blang/semver"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests that a plugin mapper wrapped with a caching layer only attempts to install a plugin once.
//
// Regression test for https://github.com/pulumi/pulumi/issues/13105
func TestCachingPluginMapper_OnlyInstallsOnce(t *testing.T) {
	t.Parallel()

	// Arrange.
	ws := &testWorkspace{}

	providerFactory := func(descriptor workspace.PackageDescriptor) (plugin.Provider, error) {
		require.FailNow(t, "should not be called")
		return nil, nil
	}

	installCalled := 0
	installPlugin := func(pluginName string) *semver.Version {
		assert.Equal(t, "gcp", pluginName)
		installCalled++

		return nil
	}

	baseMapper, err := NewBasePluginMapper(
		ws,
		"key", /*conversionKey*/
		providerFactory,
		installPlugin,
		nil, /*mappings*/
	)
	mapper := NewCachingMapper(baseMapper)
	require.NoError(t, err)
	require.NotNil(t, mapper)

	// Act.
	//
	// After the first time, we should have attempted an installation.
	data, err := mapper.GetMapping(t.Context(), "gcp", nil /*hint*/, "" /*ecosystem*/)

	// Assert.
	require.NoError(t, err)
	assert.Equal(t, []byte{}, data)
	assert.Equal(t, 1, installCalled, "install should be called the first time when a caching mapper is used")

	// Act.
	//
	// After the second time, we should still have only attempted an installation once.
	data, err = mapper.GetMapping(t.Context(), "gcp", nil /*hint*/, "" /*ecosystem*/)

	// Assert.
	require.NoError(t, err)
	assert.Equal(t, []byte{}, data)
	assert.Equal(t, 1, installCalled, "install should only be called once when a caching mapper is used")
}

// TestCachingPluginMapper_ConcurrentAccess tests that the caching mapper correctly
// handles concurrent access from multiple goroutines.
func TestCachingPluginMapper_ConcurrentAccess(t *testing.T) {
	t.Parallel()

	// Arrange.
	ws := &testWorkspace{}

	providerFactory := func(descriptor workspace.PackageDescriptor) (plugin.Provider, error) {
		assert.Fail(t, "should not be called")
		return nil, nil
	}

	installPlugin := func(pluginName string) *semver.Version {
		return nil
	}

	baseMapper, err := NewBasePluginMapper(
		ws,
		"key", /*conversionKey*/
		providerFactory,
		installPlugin,
		nil, /*mappings*/
	)
	mapper := NewCachingMapper(baseMapper)
	require.NoError(t, err)
	require.NotNil(t, mapper)

	// Act.
	// Run multiple goroutines concurrently that all try to get mappings
	// for different providers to maximize map writes
	const numGoroutines = 100

	// Used to wait for all goroutines to complete
	var wg sync.WaitGroup
	wg.Add(numGoroutines)

	// Create multiple goroutines that will all try to access the map at the same time
	for i := range numGoroutines {
		// Use two different provider names to enforce multiple map writes
		provider := "gcp"
		if i%2 == 0 {
			provider = "aws"
		}

		go func(p string) {
			defer wg.Done()

			// Get the mapping - this will cause concurrent map writes without proper locking
			_, err := mapper.GetMapping(t.Context(), p, nil /*hint*/, "" /*ecosystem*/)
			require.NoError(t, err)
		}(provider)
	}

	// Wait for all goroutines to complete
	wg.Wait()

	// Assert.
	// This test will fail with "concurrent map writes" without proper locking
	// If it reaches here, the test passes
}

// hintEchoMapper returns the name of the hint's parameterization as the mapping, and counts its calls.
type hintEchoMapper struct {
	calls int
}

func (m *hintEchoMapper) GetMapping(
	_ context.Context, _ string, hint *MapperPackageHint, _ string,
) ([]byte, error) {
	m.calls++
	return []byte(hint.Parameterization.Name), nil
}

// Tests that the caching mapper keeps the mappings of two parameterizations of one plugin apart when both map the
// same source provider.
func TestCachingPluginMapper_KeysByHint(t *testing.T) {
	t.Parallel()

	inner := &hintEchoMapper{}
	mapper := NewCachingMapper(inner)

	hint := func(name string) *MapperPackageHint {
		return &MapperPackageHint{
			PluginName: "plugin",
			Parameterization: &workspace.Parameterization{
				Name:    name,
				Version: semver.MustParse("1.0.0"),
				Value:   []byte(name),
			},
		}
	}

	names := []string{"pkg", "pkg-beta", "pkg", "pkg-beta"}
	got := make([]string, 0, len(names))
	for _, name := range names {
		data, err := mapper.GetMapping(t.Context(), "prov", hint(name), "terraform")
		require.NoError(t, err)
		got = append(got, string(data))
	}

	assert.Equal(t, names, got)
	assert.Equal(t, 2, inner.calls, "each hint should reach the inner mapper once")
}

// callIndexMapper returns the index of the call as the mapping, so that a cached result shows the call it came from.
type callIndexMapper struct {
	calls int
}

func (m *callIndexMapper) GetMapping(context.Context, string, *MapperPackageHint, string) ([]byte, error) {
	m.calls++
	return []byte(strconv.Itoa(m.calls)), nil
}

// Tests that the caching mapper keeps a nil hint and a nil parameterization apart from their empty values.
func TestCachingPluginMapper_KeysByHintPresence(t *testing.T) {
	t.Parallel()

	mapper := NewCachingMapper(&callIndexMapper{})

	hints := []*MapperPackageHint{
		nil,
		{},
		{Parameterization: &workspace.Parameterization{}},
	}
	got := make([]string, 0, 2*len(hints))
	for range 2 {
		for _, hint := range hints {
			data, err := mapper.GetMapping(t.Context(), "prov", hint, "terraform")
			require.NoError(t, err)
			got = append(got, string(data))
		}
	}

	assert.Equal(t, []string{"1", "2", "3", "1", "2", "3"}, got)
}
