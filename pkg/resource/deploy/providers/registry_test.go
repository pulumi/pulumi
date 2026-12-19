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

package providers

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"testing"

	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"

	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/property"

	"github.com/blang/semver"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

// testLogF routes a host's log lines to the test's log, matching the behavior the registry tests
// relied on before they used plugin.MockHost.
func testLogF(t *testing.T) func(sev diag.Severity, urn resource.URN, msg string, streamID int32) {
	return func(sev diag.Severity, urn resource.URN, msg string, streamID int32) {
		t.Logf("[%v] %v@%v: %v", sev, urn, streamID, msg)
	}
}

type testProvider struct {
	plugin.UnimplementedProvider

	pkg         tokens.Package
	version     semver.Version
	configured  bool
	checkConfig func(resource.URN, property.Map,
		property.Map, bool) (property.Map, []plugin.CheckConfigFailure, error)
	diffConfig func(resource.URN, property.Map, property.Map, bool, []string) (plugin.DiffResult, error)
	config     func(property.Map) error
}

func (prov *testProvider) GetSchema(
	context.Context, plugin.GetSchemaRequest,
) (plugin.GetSchemaResponse, error) {
	return plugin.GetSchemaResponse{Schema: []byte("{}")}, nil
}

func (prov *testProvider) CheckConfig(
	_ context.Context, req plugin.CheckConfigRequest,
) (plugin.CheckConfigResponse, error) {
	props, failures, err := prov.checkConfig(req.URN, req.Olds, req.News, req.AllowUnknowns)
	return plugin.CheckConfigResponse{Properties: props, Failures: failures}, err
}

func (prov *testProvider) DiffConfig(
	_ context.Context, req plugin.DiffConfigRequest,
) (plugin.DiffConfigResponse, error) {
	return prov.diffConfig(
		req.URN,
		req.OldOutputs,
		req.NewInputs,
		req.AllowUnknowns,
		req.IgnoreChanges,
	)
}

func (prov *testProvider) Configure(
	_ context.Context, req plugin.ConfigureRequest,
) (plugin.ConfigureResponse, error) {
	if err := prov.config(req.Inputs); err != nil {
		return plugin.ConfigureResponse{}, err
	}
	prov.configured = true
	return plugin.ConfigureResponse{}, nil
}

func (prov *testProvider) GetPluginInfo(context.Context) (plugin.PluginInfo, error) {
	return plugin.PluginInfo{
		Version: &prov.version,
	}, nil
}

func (prov *testProvider) GetMapping(
	context.Context, plugin.GetMappingRequest,
) (plugin.GetMappingResponse, error) {
	return plugin.GetMappingResponse{}, nil
}

func (prov *testProvider) GetMappings(
	context.Context, plugin.GetMappingsRequest,
) (plugin.GetMappingsResponse, error) {
	return plugin.GetMappingsResponse{}, nil
}

type providerLoader struct {
	pkg     tokens.Package
	version semver.Version
	load    func() (plugin.Provider, error)
}

// newTestContext wraps a test host in a plugin context for constructing a Registry.
func newTestContext(host plugin.Host) *plugin.Context {
	return &plugin.Context{Host: host}
}

func newPluginHost(t *testing.T, loaders []*providerLoader) plugin.Host {
	return &plugin.MockHost{
		LogF:       testLogF(t),
		LogStatusF: testLogF(t),
		ProviderF: func(_ *plugin.Context, descriptor workspace.PluginDescriptor, _ env.Env) (plugin.Provider, error) {
			var best *providerLoader
			for _, l := range loaders {
				if string(l.pkg) != descriptor.Name {
					continue
				}

				if descriptor.Version != nil && l.version.LT(*descriptor.Version) {
					continue
				}
				if best == nil || l.version.GT(best.version) {
					best = l
				}
			}
			if best == nil {
				return nil, nil
			}
			return best.load()
		},
	}
}

func newLoader(t *testing.T, pkg, version string,
	load func(tokens.Package, semver.Version) (plugin.Provider, error),
) *providerLoader {
	var ver semver.Version
	if version != "" {
		v, err := semver.ParseTolerant(version)
		require.NoError(t, err)
		ver = v
	}
	return &providerLoader{
		pkg:     tokens.Package(pkg),
		version: ver,
		load: func() (plugin.Provider, error) {
			return load(tokens.Package(pkg), ver)
		},
	}
}

func newSimpleLoader(t *testing.T, pkg, version string, config func(property.Map) error) *providerLoader {
	if config == nil {
		config = func(property.Map) error {
			return nil
		}
	}
	return newLoader(t, pkg, version, func(pkg tokens.Package, ver semver.Version) (plugin.Provider, error) {
		return &testProvider{
			pkg:     pkg,
			version: ver,
			checkConfig: func(urn resource.URN, olds,
				news property.Map, allowUnknowns bool,
			) (property.Map, []plugin.CheckConfigFailure, error) {
				return news, nil, nil
			},
			diffConfig: func(urn resource.URN, olds, news property.Map,
				allowUnknowns bool, ignoreChanges []string,
			) (plugin.DiffResult, error) {
				return plugin.DiffResult{}, nil
			},
			config: config,
		}, nil
	})
}

func newProviderState(pkg, name, id string, del bool, inputs property.Map) *pkgresource.State {
	typ := providers.MakeProviderType(tokens.Package(pkg))
	urn := resource.NewURN("test", "test", "", typ, name)
	return &pkgresource.State{
		Type:   typ,
		URN:    urn,
		Custom: true,
		Delete: del,
		ID:     resource.ID(id),
		Inputs: resource.ToResourcePropertyMap(inputs),
	}
}

func TestNewRegistryNoOldState(t *testing.T) {
	t.Parallel()

	r := NewRegistry(newTestContext(&plugin.MockHost{}), "", false, nil)
	require.NotNil(t, r)

	r = NewRegistry(newTestContext(&plugin.MockHost{}), "", true, nil)
	require.NotNil(t, r)
}

func TestNewRegistryOldState(t *testing.T) {
	t.Parallel()

	olds := []*pkgresource.State{
		// Two providers from package A, each with a unique name and ID
		newProviderState("pkgA", "a", "id1", false, property.Map{}),
		newProviderState("pkgA", "b", "id2", false, property.Map{}),
		// Two providers from package B, each with a unique name and ID
		newProviderState("pkgB", "a", "id1", false, property.Map{}),
		newProviderState("pkgB", "b", "id2", false, property.Map{}),
		// Two providers from package C, both with the same name but with unique IDs and one marked for deletion
		newProviderState("pkgC", "a", "id1", false, property.Map{}),
		newProviderState("pkgC", "a", "id2", true, property.Map{}),
		// One provider from package D with a version
		newProviderState("pkgD", "a", "id1", false, property.NewMap(map[string]property.Value{
			"version": property.New("1.0.0"),
		})),
	}
	loaders := []*providerLoader{
		newSimpleLoader(t, "pkgA", "", nil),
		newSimpleLoader(t, "pkgB", "", nil),
		newSimpleLoader(t, "pkgC", "", nil),
		newSimpleLoader(t, "pkgD", "1.0.0", nil),
	}
	host := newPluginHost(t, loaders)

	r := NewRegistry(newTestContext(host), "", false, nil)
	require.NotNil(t, r)

	for _, old := range olds {
		ref, err := providers.NewReference(old.URN, old.ID)
		require.NoError(t, err)

		p, ok := r.GetProvider(ref)
		assert.False(t, ok)
		assert.Nil(t, p)

		// "Same" the provider to add it to registry
		err = r.Same(t.Context(), old, false)
		require.NoError(t, err)

		// Now we should be able to get it
		p, ok = r.GetProvider(ref)
		assert.True(t, ok)
		require.NotNil(t, p)

		assert.True(t, p.(*testProvider).configured)

		assert.Equal(t, providers.GetProviderPackage(old.Type), p.(*testProvider).pkg)

		ver, err := GetProviderVersion(resource.FromResourcePropertyMap(old.Inputs))
		require.NoError(t, err)
		if ver != nil {
			info, err := p.GetPluginInfo(t.Context())
			require.NoError(t, err)
			assert.True(t, info.Version.GTE(*ver))
		}
	}
}

func TestCRUD(t *testing.T) {
	t.Parallel()

	olds := []*pkgresource.State{
		newProviderState("pkgA", "a", "id1", false, property.Map{}),
		newProviderState("pkgB", "a", "id1", false, property.Map{}),
		newProviderState("pkgC", "a", "id1", false, property.Map{}),
	}
	loaders := []*providerLoader{
		newSimpleLoader(t, "pkgA", "", nil),
		newSimpleLoader(t, "pkgB", "", nil),
		newSimpleLoader(t, "pkgC", "", nil),
	}
	host := newPluginHost(t, loaders)

	r := NewRegistry(newTestContext(host), "", false, nil)
	require.NotNil(t, r)

	for _, old := range olds {
		ref, err := providers.NewReference(old.URN, old.ID)
		require.NoError(t, err)

		p, ok := r.GetProvider(ref)
		assert.False(t, ok)
		assert.Nil(t, p)

		// "Same" the provider to add it to registry
		err = r.Same(t.Context(), old, false)
		require.NoError(t, err)

		// Now we should be able to get it
		p, ok = r.GetProvider(ref)
		assert.True(t, ok)
		require.NotNil(t, p)

		assert.Equal(t, providers.GetProviderPackage(old.Type), p.(*testProvider).pkg)
	}

	// Create a new provider for each package.
	for _, l := range loaders {
		typ := providers.MakeProviderType(l.pkg)
		urn := resource.NewURN("test", "test", "", typ, "b")
		olds, news := property.Map{}, property.Map{}
		timeout := float64(120)

		// Check
		check, err := r.Check(t.Context(), plugin.CheckRequest{
			URN:       urn,
			OldInputs: olds,
			NewInputs: news,
		})
		require.NoError(t, err)
		assert.Equal(t, news, check.Properties)
		assert.Empty(t, check.Failures)

		// Since this is not a preview, the provider should not yet be configured.
		p, ok := r.GetProvider(mustNewReference(urn, UnconfiguredID))
		assert.True(t, ok)
		assert.False(t, p.(*testProvider).configured)

		// Create
		create, err := r.Create(t.Context(), plugin.CreateRequest{
			URN:        urn,
			Name:       urn.Name(),
			Type:       urn.Type(),
			Properties: check.Properties,
			Timeout:    timeout,
		})
		require.NoError(t, err)
		assert.NotEqual(t, "", create.ID)
		assert.NotEqual(t, UnconfiguredID, create.ID)
		assert.NotEqual(t, UnknownID, create.ID)
		assert.Equal(t, property.Map{}, create.Properties)
		assert.Equal(t, resource.StatusOK, create.Status)

		p2, ok := r.GetProvider(mustNewReference(urn, create.ID))
		assert.True(t, ok)
		assert.Equal(t, p, p2)
		assert.True(t, p2.(*testProvider).configured)
	}

	// Update the existing provider for the first entry in olds.
	{
		urn, id := olds[0].URN, olds[0].ID
		olds, news := resource.FromResourcePropertyMap(olds[0].Inputs), resource.FromResourcePropertyMap(olds[0].Inputs)
		timeout := float64(120)

		// Fetch the old provider instance.
		old, ok := r.GetProvider(mustNewReference(urn, id))
		assert.True(t, ok)

		// Check
		check, err := r.Check(t.Context(), plugin.CheckRequest{
			URN:       urn,
			OldInputs: olds,
			NewInputs: news,
		})
		require.NoError(t, err)
		assert.Equal(t, news, check.Properties)
		assert.Empty(t, check.Failures)

		// Since this is not a preview, the provider should not yet be configured.
		p, ok := r.GetProvider(mustNewReference(urn, UnconfiguredID))
		assert.True(t, ok)
		assert.False(t, p == old)
		assert.False(t, p.(*testProvider).configured)

		// Diff
		diff, err := r.Diff(t.Context(), plugin.DiffRequest{
			URN:        urn,
			ID:         id,
			OldOutputs: olds,
			NewInputs:  news,
		})
		require.NoError(t, err)
		assert.Equal(t, plugin.DiffResult{Changes: plugin.DiffNone}, diff)

		// The old provider should still be registered.
		p2, ok := r.GetProvider(mustNewReference(urn, id))
		assert.True(t, ok)
		assert.Equal(t, old, p2)

		// Update
		update, err := r.Update(t.Context(), plugin.UpdateRequest{
			URN:        urn,
			ID:         id,
			OldOutputs: olds,
			NewInputs:  check.Properties,
			Timeout:    timeout,
		})
		require.NoError(t, err)
		assert.Equal(t, property.Map{}, update.Properties)
		assert.Equal(t, resource.StatusOK, update.Status)

		p3, ok := r.GetProvider(mustNewReference(urn, id))
		assert.True(t, ok)
		assert.True(t, p3 == p)
		assert.True(t, p3.(*testProvider).configured)
	}

	// Delete the existing provider for the last entry in olds.
	{
		urn, id := olds[len(olds)-1].URN, olds[len(olds)-1].ID
		timeout := float64(120)

		// Fetch the old provider instance.
		_, ok := r.GetProvider(mustNewReference(urn, id))
		assert.True(t, ok)

		// Delete
		resp, err := r.Delete(t.Context(), plugin.DeleteRequest{
			URN:     urn,
			ID:      id,
			Inputs:  property.Map{},
			Outputs: property.Map{},
			Timeout: timeout,
		})
		require.NoError(t, err)
		assert.Equal(t, resource.StatusOK, resp.Status)

		_, ok = r.GetProvider(mustNewReference(urn, id))
		assert.False(t, ok)
	}
}

func TestCRUDPreview(t *testing.T) {
	t.Parallel()

	olds := []*pkgresource.State{
		newProviderState("pkgA", "a", "id1", false, property.Map{}),
		newProviderState("pkgB", "a", "id1", false, property.Map{}),
		newProviderState("pkgC", "a", "id1", false, property.Map{}),
		newProviderState("pkgD", "a", "id1", false, property.Map{}),
	}
	loaders := []*providerLoader{
		newSimpleLoader(t, "pkgA", "", nil),
		newSimpleLoader(t, "pkgB", "", nil),
		newSimpleLoader(t, "pkgC", "", nil),
		newLoader(t, "pkgD", "", func(pkg tokens.Package, ver semver.Version) (plugin.Provider, error) {
			return &testProvider{
				pkg:     pkg,
				version: ver,
				checkConfig: func(urn resource.URN, olds,
					news property.Map, allowUnknowns bool,
				) (property.Map, []plugin.CheckConfigFailure, error) {
					return news, nil, nil
				},
				diffConfig: func(urn resource.URN, olds, news property.Map,
					allowUnknowns bool, ignoreChanges []string,
				) (plugin.DiffResult, error) {
					// Always reuquire replacement.
					return plugin.DiffResult{ReplaceKeys: []resource.PropertyKey{"id"}}, nil
				},
				config: func(inputs property.Map) error {
					return nil
				},
			}, nil
		}),
	}
	host := newPluginHost(t, loaders)

	r := NewRegistry(newTestContext(host), "", true, nil)
	require.NotNil(t, r)

	for _, old := range olds {
		ref, err := providers.NewReference(old.URN, old.ID)
		require.NoError(t, err)

		p, ok := r.GetProvider(ref)
		assert.False(t, ok)
		assert.Nil(t, p)

		// "Same" the provider to add it to registry
		err = r.Same(t.Context(), old, false)
		require.NoError(t, err)

		// Now we should be able to get it
		p, ok = r.GetProvider(ref)
		assert.True(t, ok)
		require.NotNil(t, p)

		assert.Equal(t, providers.GetProviderPackage(old.Type), p.(*testProvider).pkg)
	}

	// Create a new provider for each package.
	for _, l := range loaders {
		typ := providers.MakeProviderType(l.pkg)
		urn := resource.NewURN("test", "test", "", typ, "b")
		olds, news := property.Map{}, property.Map{}

		// Check
		check, err := r.Check(t.Context(), plugin.CheckRequest{
			URN:       urn,
			OldInputs: olds,
			NewInputs: news,
		})
		require.NoError(t, err)
		assert.Equal(t, news, check.Properties)
		assert.Empty(t, check.Failures)

		// The provider should not be configured: configuration will occur during the previewed Create.
		p, ok := r.GetProvider(mustNewReference(urn, UnconfiguredID))
		assert.True(t, ok)
		assert.False(t, p.(*testProvider).configured)
	}

	// Update the existing provider for the first entry in olds.
	{
		urn, id := olds[0].URN, olds[0].ID
		olds, news := resource.FromResourcePropertyMap(olds[0].Inputs), resource.FromResourcePropertyMap(olds[0].Inputs)

		// Fetch the old provider instance.
		old, ok := r.GetProvider(mustNewReference(urn, id))
		assert.True(t, ok)

		// Check
		check, err := r.Check(t.Context(), plugin.CheckRequest{
			URN:       urn,
			OldInputs: olds,
			NewInputs: news,
		})
		require.NoError(t, err)
		assert.Equal(t, news, check.Properties)
		assert.Empty(t, check.Failures)

		// The provider should remain unconfigured.
		p, ok := r.GetProvider(mustNewReference(urn, UnconfiguredID))
		assert.True(t, ok)
		assert.False(t, p == old)
		assert.False(t, p.(*testProvider).configured)

		// Diff
		diff, err := r.Diff(t.Context(), plugin.DiffRequest{
			URN:        urn,
			ID:         id,
			OldOutputs: olds,
			NewInputs:  news,
		})
		require.NoError(t, err)
		assert.Equal(t, plugin.DiffResult{Changes: plugin.DiffNone}, diff)

		// The original provider should be used because the config did not change.
		p2, ok := r.GetProvider(mustNewReference(urn, id))
		assert.True(t, ok)
		assert.True(t, p2 == old)
		assert.False(t, p2 == p)
	}

	// Replace the existing provider for the last entry in olds.
	{
		urn, id := olds[len(olds)-1].URN, olds[len(olds)-1].ID
		olds := resource.FromResourcePropertyMap(olds[len(olds)-1].Inputs)
		news := olds

		// Fetch the old provider instance.
		old, ok := r.GetProvider(mustNewReference(urn, id))
		assert.True(t, ok)

		// Check
		check, err := r.Check(t.Context(), plugin.CheckRequest{
			URN:       urn,
			OldInputs: olds,
			NewInputs: news,
		})
		require.NoError(t, err)
		assert.Equal(t, news, check.Properties)
		assert.Empty(t, check.Failures)

		// The provider should remain unconfigured.
		p, ok := r.GetProvider(mustNewReference(urn, UnconfiguredID))
		assert.True(t, ok)
		assert.False(t, p == old)
		assert.False(t, p.(*testProvider).configured)

		// Diff
		diff, err := r.Diff(t.Context(), plugin.DiffRequest{
			URN:        urn,
			ID:         id,
			OldOutputs: olds,
			NewInputs:  news,
		})
		require.NoError(t, err)
		assert.True(t, diff.Replace())

		// The new provider should be not be registered; the registered provider should still be the original.
		p2, ok := r.GetProvider(mustNewReference(urn, id))
		assert.True(t, ok)
		assert.True(t, p2 == old)
		assert.False(t, p2 == p)
	}
}

func TestCRUDNoProviders(t *testing.T) {
	t.Parallel()

	host := newPluginHost(t, []*providerLoader{})

	r := NewRegistry(newTestContext(host), "", false, nil)
	require.NotNil(t, r)

	typ := providers.MakeProviderType("pkgA")
	urn := resource.NewURN("test", "test", "", typ, "b")
	olds, news := property.Map{}, property.Map{}

	// Check
	check, err := r.Check(t.Context(), plugin.CheckRequest{
		URN:       urn,
		OldInputs: olds,
		NewInputs: news,
	})
	assert.Error(t, err) //nolint:forbidigo // pre-existing
	assert.Empty(t, check.Failures)
	assert.Equal(t, property.Map{}, check.Properties)
}

func TestCRUDWrongPackage(t *testing.T) {
	t.Parallel()

	loaders := []*providerLoader{
		newSimpleLoader(t, "pkgB", "", nil),
	}
	host := newPluginHost(t, loaders)

	r := NewRegistry(newTestContext(host), "", false, nil)
	require.NotNil(t, r)

	typ := providers.MakeProviderType("pkgA")
	urn := resource.NewURN("test", "test", "", typ, "b")
	olds, news := property.Map{}, property.Map{}

	// Check
	check, err := r.Check(t.Context(), plugin.CheckRequest{
		URN:       urn,
		OldInputs: olds,
		NewInputs: news,
	})
	assert.Error(t, err) //nolint:forbidigo // pre-existing
	assert.Empty(t, check.Failures)
	assert.Equal(t, property.Map{}, check.Properties)
}

func TestCRUDWrongVersion(t *testing.T) {
	t.Parallel()

	loaders := []*providerLoader{
		newSimpleLoader(t, "pkgA", "0.5.0", nil),
	}
	host := newPluginHost(t, loaders)

	r := NewRegistry(newTestContext(host), "", false, nil)
	require.NotNil(t, r)

	typ := providers.MakeProviderType("pkgA")
	urn := resource.NewURN("test", "test", "", typ, "b")
	olds, news := property.Map{}, property.NewMap(map[string]property.Value{"version": property.New("1.0.0")})

	// Check
	check, err := r.Check(t.Context(), plugin.CheckRequest{
		URN:       urn,
		OldInputs: olds,
		NewInputs: news,
	})
	assert.Error(t, err) //nolint:forbidigo // pre-existing
	assert.Empty(t, check.Failures)
	assert.Equal(t, property.Map{}, check.Properties)
}

func TestCRUDBadVersionNotString(t *testing.T) {
	t.Parallel()

	loaders := []*providerLoader{
		newSimpleLoader(t, "pkgA", "1.0.0", nil),
	}
	host := newPluginHost(t, loaders)

	r := NewRegistry(newTestContext(host), "", false, nil)
	require.NotNil(t, r)

	typ := providers.MakeProviderType("pkgA")
	urn := resource.NewURN("test", "test", "", typ, "b")
	olds, news := property.Map{}, property.NewMap(map[string]property.Value{"version": property.New(true)})

	// Check
	check, err := r.Check(t.Context(), plugin.CheckRequest{
		URN:       urn,
		OldInputs: olds,
		NewInputs: news,
	})
	require.NoError(t, err)
	require.Len(t, check.Failures, 1)
	assert.Equal(t, "version", string(check.Failures[0].Property))
	assert.Equal(t, property.Map{}, check.Properties)
}

func TestCRUDBadVersion(t *testing.T) {
	t.Parallel()

	loaders := []*providerLoader{
		newSimpleLoader(t, "pkgA", "1.0.0", nil),
	}
	host := newPluginHost(t, loaders)

	r := NewRegistry(newTestContext(host), "", false, nil)
	require.NotNil(t, r)

	typ := providers.MakeProviderType("pkgA")
	urn := resource.NewURN("test", "test", "", typ, "b")
	olds, news := property.Map{}, property.NewMap(map[string]property.Value{"version": property.New("foo")})

	// Check
	check, err := r.Check(t.Context(), plugin.CheckRequest{
		URN:       urn,
		OldInputs: olds,
		NewInputs: news,
	})
	require.NoError(t, err)
	require.Len(t, check.Failures, 1)
	assert.Equal(t, "version", string(check.Failures[0].Property))
	assert.Equal(t, property.Map{}, check.Properties)
}

func TestLoadProvider_missingError(t *testing.T) {
	var count int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	version := semver.MustParse("1.2.3")
	loader := newLoader(t, "myplugin", "1.2.3",
		func(p tokens.Package, v semver.Version) (plugin.Provider, error) {
			return nil, workspace.NewMissingError(
				workspace.PluginDescriptor{
					Kind:    apitype.ResourcePlugin,
					Name:    "myplugin",
					Version: &version,
				}, false /* ambient */)
		})
	host := newPluginHost(t, []*providerLoader{loader})

	t.Run("PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=true", func(t *testing.T) {
		t.Setenv("PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION", "true")

		_, err := loadProvider(
			t.Context(),
			"myplugin", &version, srv.URL,
			nil, newTestContext(host), nil /* builtins */, nil)
		assert.ErrorContains(t, err,
			"no resource plugin 'pulumi-resource-myplugin' found in the workspace at version v1.2.3")
		assert.Equal(t, 0, count)
	})

	t.Run("PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION=false", func(t *testing.T) {
		t.Setenv("PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION", "false")

		_, err := loadProvider(
			t.Context(),
			"myplugin", &version, srv.URL,
			nil, newTestContext(host), nil /* builtins */, nil)
		assert.ErrorContains(t, err,
			"Could not automatically download and install resource plugin 'pulumi-resource-myplugin' at version v1.2.3")
		assert.ErrorContains(t, err,
			fmt.Sprintf("install the plugin using `pulumi plugin install resource myplugin v1.2.3 --server %s`", srv.URL))
		assert.Equal(t, 5, count)
	})
}

func TestRegistryRejectsInvalidPluginChecksum(t *testing.T) {
	t.Setenv("PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION", "false")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("plugin archive"))
	}))
	t.Cleanup(srv.Close)

	const name = "checksum-plugin"
	version := semver.MustParse("1.2.3")
	host := &plugin.MockHost{
		LogF: testLogF(t),
		ProviderF: func(_ *plugin.Context, descriptor workspace.PluginDescriptor, _ env.Env) (plugin.Provider, error) {
			return nil, workspace.NewMissingError(descriptor, false)
		},
	}
	registry := NewRegistry(newTestContext(host), "", false, nil)
	inputs := SetProviderVersion(property.Map{}, &version)
	inputs = SetProviderURL(inputs, srv.URL)
	// Use an all-zero SHA-256 digest so it differs from the response body's digest.
	inputs = SetProviderChecksums(inputs, map[string][]byte{
		runtime.GOOS + "-" + runtime.GOARCH: make([]byte, sha256.Size),
	})
	state := newProviderState(name, "provider", "id", false, inputs)

	t.Run("Check", func(t *testing.T) {
		t.Parallel()
		_, err := registry.Check(t.Context(), plugin.CheckRequest{URN: state.URN, NewInputs: inputs})
		require.ErrorContains(t, err, "invalid checksum")
	})
	t.Run("Same", func(t *testing.T) {
		t.Parallel()
		err := registry.Same(t.Context(), state, false)
		require.ErrorContains(t, err, "invalid checksum")
	})
	t.Run("Create", func(t *testing.T) {
		t.Parallel()
		_, err := registry.Create(t.Context(), plugin.CreateRequest{URN: state.URN, Properties: inputs})
		require.ErrorContains(t, err, "invalid checksum")
	})
}

func TestConcurrentRegistryUsage(t *testing.T) {
	// Regression test for https://github.com/pulumi/pulumi/issues/13491, make sure we can use registry in
	// parallel.

	t.Parallel()

	loaders := []*providerLoader{
		newSimpleLoader(t, "pkgA", "1.0.0", nil),
	}
	host := newPluginHost(t, loaders)

	r := NewRegistry(newTestContext(host), "", false, nil)
	require.NotNil(t, r)

	// We're going to create a few thousand providers in parallel, registering a load of aliases for each of
	// them.
	var wg sync.WaitGroup
	for i := range 1000 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()

			typ := providers.MakeProviderType("pkgA")
			providerURN := resource.NewURN("test", "test", "", typ, fmt.Sprintf("p%d", i))

			for j := range 1000 {
				aliasURN := resource.NewURN("test", "test", "", typ, fmt.Sprintf("p%d_%d", i, j))
				r.RegisterAlias(providerURN, aliasURN)
			}

			// Now check that we can get the provider back.
			olds, news := property.Map{}, property.NewMap(map[string]property.Value{"version": property.New(true)})

			// Check
			check, err := r.Check(t.Context(), plugin.CheckRequest{
				URN:       providerURN,
				OldInputs: olds,
				NewInputs: news,
			})
			require.NoError(t, err)
			require.Len(t, check.Failures, 1)
			assert.Equal(t, "version", string(check.Failures[0].Property))
			assert.Equal(t, property.Map{}, check.Properties)
		}(i)
	}
}

func TestRegistry(t *testing.T) {
	t.Parallel()
	t.Run("Close", func(t *testing.T) {
		t.Parallel()
		r := &Registry{}
		assert.Nil(t, r.Close())
		// Ensure idempotent.
		assert.Nil(t, r.Close())
	})
	t.Run("GetSchema", func(t *testing.T) {
		t.Parallel()
		r := &Registry{}
		assert.Panics(t, func() {
			_, _ = r.GetSchema(t.Context(), plugin.GetSchemaRequest{})
		})
	})
	t.Run("GetMapping", func(t *testing.T) {
		t.Parallel()
		r := &Registry{}
		assert.Panics(t, func() {
			_, _ = r.GetMapping(t.Context(), plugin.GetMappingRequest{})
		})
	})
	t.Run("GetMappings", func(t *testing.T) {
		t.Parallel()
		r := &Registry{}
		assert.Panics(t, func() {
			_, _ = r.GetMappings(t.Context(), plugin.GetMappingsRequest{})
		})
	})
	t.Run("CheckConfig", func(t *testing.T) {
		t.Parallel()
		r := &Registry{}
		assert.Panics(t, func() {
			_, _ = r.CheckConfig(t.Context(), plugin.CheckConfigRequest{AllowUnknowns: true})
		})
	})
	t.Run("DiffConfig", func(t *testing.T) {
		t.Parallel()
		r := &Registry{}
		assert.Panics(t, func() {
			_, _ = r.DiffConfig(t.Context(), plugin.DiffConfigRequest{AllowUnknowns: true})
		})
	})
	t.Run("Configure", func(t *testing.T) {
		t.Parallel()
		r := &Registry{}
		assert.Panics(t, func() {
			_, _ = r.Configure(t.Context(), plugin.ConfigureRequest{})
		})
	})
	t.Run("Read", func(t *testing.T) {
		t.Parallel()
		r := &Registry{}
		_, err := r.Read(t.Context(), plugin.ReadRequest{})
		assert.ErrorContains(t, err, "provider resources may not be read")
	})
	t.Run("Construct", func(t *testing.T) {
		t.Parallel()
		r := &Registry{}
		_, err := r.Construct(t.Context(), plugin.ConstructRequest{})
		assert.ErrorContains(t, err, "provider resources may not be constructed")
	})
	t.Run("Invoke", func(t *testing.T) {
		t.Parallel()
		r := &Registry{}
		assert.Panics(t, func() {
			_, _ = r.Invoke(t.Context(), plugin.InvokeRequest{})
		})
	})
	t.Run("Call", func(t *testing.T) {
		t.Parallel()
		r := &Registry{}
		assert.Panics(t, func() {
			_, _ = r.Call(t.Context(), plugin.CallRequest{})
		})
	})
	t.Run("GetPluginInfo", func(t *testing.T) {
		t.Parallel()
		r := &Registry{}
		_, err := r.GetPluginInfo(t.Context())
		assert.ErrorContains(t, err, "the provider registry does not report plugin info")
	})
	t.Run("SignalCancellation", func(t *testing.T) {
		t.Parallel()
		r := &Registry{}
		assert.Nil(t, r.SignalCancellation(t.Context()))
	})
}

func TestEnvironmentVariableMappings(t *testing.T) {
	t.Parallel()

	t.Run("SetAndGet", func(t *testing.T) {
		t.Parallel()

		inputs := property.Map{}
		mappings := map[string]string{
			"MY_SPECIAL_VAR": "PROVIDER_VAR",
			"ANOTHER_VAR":    "OTHER_VAR",
		}

		inputs = SetEnvironmentVariableMappings(inputs, mappings)

		retrieved, err := GetEnvironmentVariableMappings(inputs)
		require.NoError(t, err)
		assert.Equal(t, mappings, retrieved)
	})

	t.Run("GetEmpty", func(t *testing.T) {
		t.Parallel()

		inputs := property.Map{}
		retrieved, err := GetEnvironmentVariableMappings(inputs)
		require.NoError(t, err)
		assert.Nil(t, retrieved)
	})

	t.Run("GetWithNoInternal", func(t *testing.T) {
		t.Parallel()

		// Old state without __internal key should return nil
		inputs := property.NewMap(map[string]property.Value{
			"version": property.New("1.0.0"),
		})
		retrieved, err := GetEnvironmentVariableMappings(inputs)
		require.NoError(t, err)
		assert.Nil(t, retrieved)
	})

	t.Run("ErrorWhenInternalNotObject", func(t *testing.T) {
		t.Parallel()

		// __internal is not an object (it's a string)
		inputs := property.NewMap(map[string]property.Value{
			"__internal": property.New("not-an-object"),
		})
		retrieved, err := GetEnvironmentVariableMappings(inputs)
		assert.ErrorContains(t, err, "'__internal' must be an object")
		assert.Nil(t, retrieved)
	})

	t.Run("ErrorWhenEnvVarMappingsNotObject", func(t *testing.T) {
		t.Parallel()

		// envVarMappings is not an object (it's a string)
		inputs := property.NewMap(map[string]property.Value{
			"__internal": property.New(map[string]property.Value{
				"envVarMappings": property.New("not-an-object"),
			}),
		})
		retrieved, err := GetEnvironmentVariableMappings(inputs)
		assert.ErrorContains(t, err, "'envVarMappings' must be an object")
		assert.Nil(t, retrieved)
	})

	t.Run("ErrorWhenMappingValueNotString", func(t *testing.T) {
		t.Parallel()

		// A value in envVarMappings is not a string (it's a number)
		inputs := property.NewMap(map[string]property.Value{
			"__internal": property.New(map[string]property.Value{
				"envVarMappings": property.New(map[string]property.Value{
					"VALID_KEY":   property.New("valid-value"),
					"INVALID_KEY": property.New(123.0),
				}),
			}),
		})
		retrieved, err := GetEnvironmentVariableMappings(inputs)
		assert.ErrorContains(t, err, "'envVarMappings[INVALID_KEY]' must be a string")
		assert.Nil(t, retrieved)
	})

	t.Run("ProviderWithEnvMappings", func(t *testing.T) {
		t.Parallel()

		// Create provider inputs with env mappings
		inputs := property.Map{}
		mappings := map[string]string{"SOURCE_VAR": "TARGET_VAR"}
		inputs = SetEnvironmentVariableMappings(inputs, mappings)

		// Create provider state
		old := newProviderState("pkgA", "test-provider", "id1", false, inputs)

		loaders := []*providerLoader{
			newSimpleLoader(t, "pkgA", "", nil),
		}
		host := newPluginHost(t, loaders)

		r := NewRegistry(newTestContext(host), "", false, nil)
		require.NotNil(t, r)

		// Same the provider
		err := r.Same(t.Context(), old, true)
		require.NoError(t, err)

		// Verify provider is registered
		ref, err := providers.NewReference(old.URN, old.ID)
		require.NoError(t, err)

		p, ok := r.GetProvider(ref)
		assert.True(t, ok)
		require.NotNil(t, p)

		// Verify the mappings can be retrieved from the original inputs
		retrieved, err := GetEnvironmentVariableMappings(resource.FromResourcePropertyMap(old.Inputs))
		require.NoError(t, err)
		assert.Equal(t, mappings, retrieved)
	})

	t.Run("CheckWithEnvMappings", func(t *testing.T) {
		t.Parallel()

		loaders := []*providerLoader{
			newSimpleLoader(t, "testPackage", "", nil),
		}
		host := newPluginHost(t, loaders)

		r := NewRegistry(newTestContext(host), "", false, nil)
		require.NotNil(t, r)

		typ := providers.MakeProviderType(tokens.Package("testPackage"))
		urn := resource.NewURN("test", "test", "", typ, "test-provider")

		// Create news with env mappings
		news := property.Map{}
		mappings := map[string]string{"MY_VAR": "PROVIDER_VAR"}
		news = SetEnvironmentVariableMappings(news, mappings)

		// Check should succeed and preserve the mappings
		check, err := r.Check(t.Context(), plugin.CheckRequest{
			URN:       urn,
			OldInputs: property.Map{},
			NewInputs: news,
		})
		require.NoError(t, err)
		assert.Empty(t, check.Failures)

		// The returned properties should contain the mappings
		retrieved, err := GetEnvironmentVariableMappings(check.Properties)
		require.NoError(t, err)
		assert.Equal(t, mappings, retrieved)
	})

	t.Run("CreateWithEnvMappings", func(t *testing.T) {
		t.Parallel()

		loaders := []*providerLoader{
			newSimpleLoader(t, "testPackage", "", nil),
		}
		host := newPluginHost(t, loaders)

		r := NewRegistry(newTestContext(host), "", false, nil)
		require.NotNil(t, r)

		typ := providers.MakeProviderType(tokens.Package("testPackage"))
		urn := resource.NewURN("test", "test", "", typ, "test-provider")

		// Create inputs with env mappings
		inputs := property.Map{}
		mappings := map[string]string{"MY_VAR": "PROVIDER_VAR"}
		inputs = SetEnvironmentVariableMappings(inputs, mappings)

		// Call Check first
		check, err := r.Check(t.Context(), plugin.CheckRequest{
			URN:       urn,
			OldInputs: property.Map{},
			NewInputs: inputs,
		})
		require.NoError(t, err)

		create, err := r.Create(t.Context(), plugin.CreateRequest{
			URN:        urn,
			Name:       urn.Name(),
			Type:       urn.Type(),
			Properties: check.Properties,
			Timeout:    120,
		})
		require.NoError(t, err)
		assert.NotEqual(t, "", create.ID)
		assert.Equal(t, resource.StatusOK, create.Status)

		// Verify provider is registered and configured
		p, ok := r.GetProvider(mustNewReference(urn, create.ID))
		assert.True(t, ok)
		assert.True(t, p.(*testProvider).configured)
	})
}

func TestEnvMappingsPassedToHost(t *testing.T) {
	// Set SOURCE_VAR in the environment so the mapping can be tested
	t.Setenv("CUSTOM_VAR", "use-this-value")

	// Create a host that captures the environment passed to Provider()
	var capturedEnv env.Env
	customHost := &plugin.MockHost{
		LogF:       testLogF(t),
		LogStatusF: testLogF(t),
		//nolint:lll
		ProviderF: func(_ *plugin.Context, descriptor workspace.PluginDescriptor, e env.Env) (plugin.Provider, error) {
			capturedEnv = e
			return &testProvider{
				pkg:     tokens.Package(descriptor.Name),
				version: semver.MustParse("1.0.0"),
				//nolint:lll
				checkConfig: func(urn resource.URN, olds, news property.Map, allowUnknowns bool) (property.Map, []plugin.CheckConfigFailure, error) {
					return news, nil, nil
				},
				//nolint:lll
				diffConfig: func(urn resource.URN, olds, news property.Map, allowUnknowns bool, ignoreChanges []string) (plugin.DiffResult, error) {
					return plugin.DiffResult{}, nil
				},
				config: func(inputs property.Map) error {
					return nil
				},
			}, nil
		},
	}

	r := NewRegistry(newTestContext(customHost), "", false, nil)
	require.NotNil(t, r)

	typ := providers.MakeProviderType(tokens.Package("testPackage"))
	urn := resource.NewURN("test", "test", "", typ, "test-provider")
	inputs := property.Map{}
	mappings := map[string]string{"CUSTOM_VAR": "PROVIDER_VAR"}
	inputs = SetEnvironmentVariableMappings(inputs, mappings)

	// Load the provider and pass env to host
	_, err := r.Check(t.Context(), plugin.CheckRequest{
		URN:       urn,
		OldInputs: property.Map{},
		NewInputs: inputs,
	})
	require.NoError(t, err)

	// Verify that an env was passed to the host
	require.NotNil(t, capturedEnv, "Environment should be passed to host.Provider()")

	store := capturedEnv.GetStore()
	require.NotNil(t, store, "Environment should have a store")

	targetValue, ok := store.Raw("PROVIDER_VAR")
	assert.True(t, ok, "PROVIDER_VAR should exist in the environment")
	customValue, ok := store.Raw("CUSTOM_VAR")
	assert.True(t, ok, "CUSTOM_VAR should also still exist in the environment")
	assert.Equal(t, targetValue, customValue, "PROVIDER_VAR should have CUSTOM_VAR's value")
}

// closableTestProvider is a testProvider that tracks when Close is called.
type closableTestProvider struct {
	testProvider
	closed   bool
	closedMu sync.Mutex
}

func (p *closableTestProvider) Close() error {
	p.closedMu.Lock()
	defer p.closedMu.Unlock()
	p.closed = true
	return nil
}

func (p *closableTestProvider) IsClosed() bool {
	p.closedMu.Lock()
	defer p.closedMu.Unlock()
	return p.closed
}

// TestSameUpdateRace_UpdateFirst tests that when Update finishes before Same,
// Same sees the provider already exists and returns early without creating a new instance.
func TestSameUpdateRace_UpdateFirst(t *testing.T) {
	t.Parallel()

	// Create a loader that returns closable providers so we can track closes.
	var createdProviders []*closableTestProvider
	var providersMu sync.Mutex
	loader := &providerLoader{
		pkg:     "pkgA",
		version: semver.MustParse("1.0.0"),
		load: func() (plugin.Provider, error) {
			p := &closableTestProvider{
				testProvider: testProvider{
					pkg:     "pkgA",
					version: semver.MustParse("1.0.0"),
					checkConfig: func(
						urn resource.URN, olds, news property.Map, allowUnknowns bool,
					) (property.Map, []plugin.CheckConfigFailure, error) {
						return news, nil, nil
					},
					diffConfig: func(
						urn resource.URN, olds, news property.Map, allowUnknowns bool, ignoreChanges []string,
					) (plugin.DiffResult, error) {
						return plugin.DiffResult{Changes: plugin.DiffSome}, nil
					},
					config: func(property.Map) error { return nil },
				},
			}
			providersMu.Lock()
			createdProviders = append(createdProviders, p)
			providersMu.Unlock()
			return p, nil
		},
	}
	host := newPluginHost(t, []*providerLoader{loader})

	r := NewRegistry(newTestContext(host), "", false, nil)

	urn := resource.NewURN("test", "test", "", providers.MakeProviderType("pkgA"), "default")
	id := resource.ID("id1")
	oldInputs := property.NewMap(map[string]property.Value{"version": property.New("1.0.0")})
	newInputs := property.NewMap(map[string]property.Value{"version": property.New("1.0.0"), "foo": property.New("bar")})

	// First, do the Check/Diff/Update flow to register the provider with new config.
	check, err := r.Check(t.Context(), plugin.CheckRequest{
		URN:       urn,
		OldInputs: oldInputs,
		NewInputs: newInputs,
	})
	require.NoError(t, err)

	_, err = r.Diff(t.Context(), plugin.DiffRequest{
		URN:        urn,
		ID:         id,
		OldOutputs: oldInputs,
		NewInputs:  newInputs,
	})
	require.NoError(t, err)

	_, err = r.Update(t.Context(), plugin.UpdateRequest{
		URN:        urn,
		ID:         id,
		OldOutputs: oldInputs,
		NewInputs:  check.Properties,
	})
	require.NoError(t, err)

	// Only one provider should have been created (from Check).
	providersMu.Lock()
	require.Len(t, createdProviders, 1, "Only one provider should be created from Check/Update flow")
	providersMu.Unlock()

	// Now call Same (as EnsureProvider would) with old state.
	// Since the provider is already registered, Same should return early.
	oldState := newProviderState("pkgA", "default", "id1", false, oldInputs)
	err = r.Same(t.Context(), oldState, false)
	require.NoError(t, err)

	// Still only one provider should exist - Same should NOT have created a new one.
	providersMu.Lock()
	require.Len(t, createdProviders, 1, "Same should not create a new provider when one already exists")
	providersMu.Unlock()

	// The existing provider should not be closed.
	assert.False(t, createdProviders[0].IsClosed(), "Existing provider should not be closed")
}

// TestSameUpdateRace_SameFirst tests that when Same finishes before Update,
// Update properly closes Same's provider to avoid leaks.
func TestSameUpdateRace_SameFirst(t *testing.T) {
	t.Parallel()

	// Create a loader that returns closable providers so we can track closes.
	var createdProviders []*closableTestProvider
	var providersMu sync.Mutex
	loader := &providerLoader{
		pkg:     "pkgA",
		version: semver.MustParse("1.0.0"),
		load: func() (plugin.Provider, error) {
			p := &closableTestProvider{
				testProvider: testProvider{
					pkg:     "pkgA",
					version: semver.MustParse("1.0.0"),
					checkConfig: func(
						urn resource.URN, olds, news property.Map, allowUnknowns bool,
					) (property.Map, []plugin.CheckConfigFailure, error) {
						return news, nil, nil
					},
					diffConfig: func(
						urn resource.URN, olds, news property.Map, allowUnknowns bool, ignoreChanges []string,
					) (plugin.DiffResult, error) {
						return plugin.DiffResult{Changes: plugin.DiffSome}, nil
					},
					config: func(property.Map) error { return nil },
				},
			}
			providersMu.Lock()
			createdProviders = append(createdProviders, p)
			providersMu.Unlock()
			return p, nil
		},
	}
	host := newPluginHost(t, []*providerLoader{loader})

	r := NewRegistry(newTestContext(host), "", false, nil)

	urn := resource.NewURN("test", "test", "", providers.MakeProviderType("pkgA"), "default")
	id := resource.ID("id1")
	oldInputs := property.NewMap(map[string]property.Value{"version": property.New("1.0.0")})
	newInputs := property.NewMap(map[string]property.Value{"version": property.New("1.0.0"), "foo": property.New("bar")})

	// First, call Same (as EnsureProvider would) with old state.
	// This simulates EnsureProvider running before the Update completes.
	oldState := newProviderState("pkgA", "default", "id1", false, oldInputs)
	err := r.Same(t.Context(), oldState, false)
	require.NoError(t, err)

	// One provider should be created from Same.
	providersMu.Lock()
	require.Len(t, createdProviders, 1, "Same should create one provider")
	sameProvider := createdProviders[0]
	providersMu.Unlock()

	// Now do the Check/Diff/Update flow.
	check, err := r.Check(t.Context(), plugin.CheckRequest{
		URN:       urn,
		OldInputs: oldInputs,
		NewInputs: newInputs,
	})
	require.NoError(t, err)

	_, err = r.Diff(t.Context(), plugin.DiffRequest{
		URN:        urn,
		ID:         id,
		OldOutputs: oldInputs,
		NewInputs:  newInputs,
	})
	require.NoError(t, err)

	// Two providers now: one from Same, one from Check.
	providersMu.Lock()
	require.Len(t, createdProviders, 2, "Check should create another provider")
	providersMu.Unlock()

	// Update should close Same's provider because it's overwriting it.
	_, err = r.Update(t.Context(), plugin.UpdateRequest{
		URN:        urn,
		ID:         id,
		OldOutputs: oldInputs,
		NewInputs:  check.Properties,
	})
	require.NoError(t, err)

	// The provider from Same should now be closed.
	assert.True(t, sameProvider.IsClosed(), "Same's provider should be closed by Update")

	// The provider from Check/Update should NOT be closed.
	providersMu.Lock()
	updateProvider := createdProviders[1]
	providersMu.Unlock()
	assert.False(t, updateProvider.IsClosed(), "Update's provider should not be closed")
}

// TestSameUpdateRace_Concurrent tests the concurrent race between Same and Update.
// It verifies that regardless of timing, no providers are leaked.
func TestSameUpdateRace_Concurrent(t *testing.T) {
	t.Parallel()

	// Run the test multiple times to increase chance of hitting race conditions.
	for i := range 100 {
		func() {
			// Create a loader that returns closable providers so we can track closes.
			var createdProviders []*closableTestProvider
			var providersMu sync.Mutex
			loader := &providerLoader{
				pkg:     "pkgA",
				version: semver.MustParse("1.0.0"),
				load: func() (plugin.Provider, error) {
					p := &closableTestProvider{
						testProvider: testProvider{
							pkg:     "pkgA",
							version: semver.MustParse("1.0.0"),
							checkConfig: func(
								urn resource.URN, olds, news property.Map, allowUnknowns bool,
							) (property.Map, []plugin.CheckConfigFailure, error) {
								return news, nil, nil
							},
							diffConfig: func(
								urn resource.URN, olds, news property.Map, allowUnknowns bool, ignoreChanges []string,
							) (plugin.DiffResult, error) {
								return plugin.DiffResult{Changes: plugin.DiffSome}, nil
							},
							config: func(property.Map) error { return nil },
						},
					}
					providersMu.Lock()
					createdProviders = append(createdProviders, p)
					providersMu.Unlock()
					return p, nil
				},
			}
			host := newPluginHost(t, []*providerLoader{loader})

			r := NewRegistry(newTestContext(host), "", false, nil)

			urn := resource.NewURN("test", "test", "", providers.MakeProviderType("pkgA"), "default")
			id := resource.ID("id1")
			oldInputs := property.NewMap(map[string]property.Value{"version": property.New("1.0.0")})
			newInputs := property.NewMap(map[string]property.Value{"version": property.New("1.0.0"), "foo": property.New("bar")})

			// Do Check first (outside of goroutines) since Update depends on it.
			check, err := r.Check(t.Context(), plugin.CheckRequest{
				URN:       urn,
				OldInputs: oldInputs,
				NewInputs: newInputs,
			})
			require.NoError(t, err)

			_, err = r.Diff(t.Context(), plugin.DiffRequest{
				URN:        urn,
				ID:         id,
				OldOutputs: oldInputs,
				NewInputs:  newInputs,
			})
			require.NoError(t, err)

			// Now race Same and Update.
			var wg sync.WaitGroup
			wg.Add(2)

			go func() {
				defer wg.Done()
				oldState := newProviderState("pkgA", "default", "id1", false, oldInputs)
				_ = r.Same(t.Context(), oldState, false)
			}()

			go func() {
				defer wg.Done()
				_, _ = r.Update(t.Context(), plugin.UpdateRequest{
					URN:        urn,
					ID:         id,
					OldOutputs: oldInputs,
					NewInputs:  check.Properties,
				})
			}()

			wg.Wait()

			// Count how many providers are closed vs open.
			providersMu.Lock()
			numProviders := len(createdProviders)
			var numClosed, numOpen int
			for _, p := range createdProviders {
				if p.IsClosed() {
					numClosed++
				} else {
					numOpen++
				}
			}
			providersMu.Unlock()

			// We should have exactly one provider that is NOT closed (the winner).
			// All other providers should be closed.
			assert.Equal(t, 1, numOpen,
				"Exactly one provider should remain open (iteration %d, total=%d, closed=%d)", i, numProviders, numClosed)
			assert.Equal(t, numProviders-1, numClosed,
				"All other providers should be closed (iteration %d)", i)
		}()
	}
}
