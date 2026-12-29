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

package lifecycletest

import (
	"context"
	"testing"

	"github.com/blang/semver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	. "github.com/pulumi/pulumi/pkg/v3/engine"
	lt "github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/framework"
	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/deploytest"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
)

// The tests in this file cover the "OutputValues in Check" feature, mirroring the Invoke/Call tests in
// output_invoke_test.go. The axes are:
//
//  1. Whether the SDK sends OutputValues in `RegisterResourceRequest.object` (i.e. the resource inputs).
//  2. Whether the provider advertised `accepts_outputs_in_check=true` on its Handshake response.
//
// The engine should:
//  (a) forward OutputValues in `CheckRequest.news` to providers that negotiated support, else downgrade them,
//  (b) downgrade any OutputValues returned in `CheckResponse.inputs` into the resource's per-property
//      dependency map (and strip the OutputValue wrappers) before the response flows into the rest of the
//      engine.

// checkOutputValuesTestInputs builds an input map with a single OutputValue whose dependency is `dep`.
func checkOutputValuesTestInputs(dep resource.URN) property.Map {
	return property.NewMap(map[string]property.Value{
		"in": property.New("v").WithDependencies([]resource.URN{dep}),
	})
}

// TestCheckArgsOutputValuesForwardedToAcceptingProvider verifies that when the provider advertises
// `AcceptsOutputsInCheck` on handshake, an OutputValue the SDK supplied in the resource inputs reaches the
// provider's Check intact (preserving per-value dependencies).
func TestCheckArgsOutputValuesForwardedToAcceptingProvider(t *testing.T) {
	t.Parallel()

	var seenDeps []resource.URN
	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				HandshakeF: func(
					_ context.Context, req plugin.ProviderHandshakeRequest,
				) (*plugin.ProviderHandshakeResponse, error) {
					assert.True(t, req.AcceptsOutputsInCheck,
						"engine should advertise AcceptsOutputsInCheck on handshake")
					return &plugin.ProviderHandshakeResponse{AcceptsOutputsInCheck: true}, nil
				},
				CheckF: func(_ context.Context, req plugin.CheckRequest) (plugin.CheckResponse, error) {
					if v, ok := req.NewInputs.GetOk("in"); ok {
						seenDeps = v.Dependencies()
					}
					return plugin.CheckResponse{Properties: req.NewInputs}, nil
				},
			}, nil
		}, deploytest.WithGrpc, deploytest.WithHandshake),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		respA, err := monitor.RegisterResource("pkgA:m:A", "a", true, deploytest.ResourceOptions{})
		require.NoError(t, err)

		_, err = monitor.RegisterResource("pkgA:m:B", "b", true, deploytest.ResourceOptions{
			Inputs:           checkOutputValuesTestInputs(respA.URN),
			KeepOutputValues: true,
		})
		return err
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{Options: lt.TestUpdateOptions{T: t, HostF: hostF}}
	snap, err := lt.TestOp(Update).RunStep(
		p.GetProject(), p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)

	require.Len(t, seenDeps, 1, "accepting provider should see the OutputValue's dependency on Check inputs")

	// Re-run against the existing snapshot to exercise the update (else) branch of Check, where
	// NewInputs are derived from `new.Inputs` round-tripped through resource.PropertyMap +
	// processIgnoreChanges rather than straight from goal.Properties.
	seenDeps = nil
	_, err = lt.TestOp(Update).RunStep(
		p.GetProject(), p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.NoError(t, err)
	require.Len(t, seenDeps, 1, "accepting provider should see OutputValue deps on the update-path Check too")
}

// TestCheckArgsOutputValuesDowngradedForLegacyProvider verifies that when the provider does NOT advertise
// `AcceptsOutputsInCheck`, the engine downgrades any OutputValues in resource inputs to plain
// values (or Computed/Secret) before invoking Check -- legacy providers must never see OutputValues.
func TestCheckArgsOutputValuesDowngradedForLegacyProvider(t *testing.T) {
	t.Parallel()

	var seenDeps []resource.URN
	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				// No HandshakeF: defaults to AcceptsOutputsInCheck=false.
				CheckF: func(_ context.Context, req plugin.CheckRequest) (plugin.CheckResponse, error) {
					if v, ok := req.NewInputs.GetOk("in"); ok {
						seenDeps = v.Dependencies()
					}
					return plugin.CheckResponse{Properties: req.NewInputs}, nil
				},
			}, nil
		}, deploytest.WithGrpc, deploytest.WithHandshake),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		respA, err := monitor.RegisterResource("pkgA:m:A", "a", true, deploytest.ResourceOptions{})
		require.NoError(t, err)

		_, err = monitor.RegisterResource("pkgA:m:B", "b", true, deploytest.ResourceOptions{
			Inputs:           checkOutputValuesTestInputs(respA.URN),
			KeepOutputValues: true,
		})
		return err
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{Options: lt.TestUpdateOptions{T: t, HostF: hostF}}
	_, err := lt.TestOp(Update).RunStep(
		p.GetProject(), p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)

	assert.Empty(t, seenDeps, "legacy provider should not see per-value dependencies on Check inputs")
}

// TestCheckRebuildsPropertyDependenciesFromResponse verifies that when a Check-accepting provider moves,
// renames, or synthesizes keys in its response, the resource's `PropertyDependencies` map on state is
// rebuilt from the OutputValues on `CheckResponse.inputs` -- not carried over from the goal.
func TestCheckRebuildsPropertyDependenciesFromResponse(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				HandshakeF: func(
					context.Context, plugin.ProviderHandshakeRequest,
				) (*plugin.ProviderHandshakeResponse, error) {
					return &plugin.ProviderHandshakeResponse{AcceptsOutputsInCheck: true}, nil
				},
				CheckF: func(_ context.Context, req plugin.CheckRequest) (plugin.CheckResponse, error) {
					// Move the value under `in` to a new key `renamed`, carrying its deps along.
					v, _ := req.NewInputs.GetOk("in")
					return plugin.CheckResponse{
						Properties: property.NewMap(map[string]property.Value{"renamed": v}),
					}, nil
				},
			}, nil
		}, deploytest.WithGrpc, deploytest.WithHandshake),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		respA, err := monitor.RegisterResource("pkgA:m:A", "a", true, deploytest.ResourceOptions{})
		require.NoError(t, err)

		_, err = monitor.RegisterResource("pkgA:m:B", "b", true, deploytest.ResourceOptions{
			Inputs:           checkOutputValuesTestInputs(respA.URN),
			KeepOutputValues: true,
		})
		return err
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{Options: lt.TestUpdateOptions{T: t, HostF: hostF}}
	snap, err := lt.TestOp(Update).RunStep(
		p.GetProject(), p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.NotNil(t, snap)

	var b *pkgresource.State
	for _, r := range snap.Resources {
		if r.URN.Name() == "b" {
			b = r
			break
		}
	}
	require.NotNil(t, b, "resource b should be in the snapshot")

	// After Check, `in` should be gone and `renamed` should carry the dependency the provider returned.
	assert.NotContains(t, b.PropertyDependencies, resource.PropertyKey("in"),
		"the pre-Check key should not persist in PropertyDependencies")
	deps := b.PropertyDependencies[resource.PropertyKey("renamed")]
	require.Len(t, deps, 1, "the renamed key should carry the dependency from the response's OutputValue")
}

// TestCheckClearsPropertyDependenciesWhenResponseLacksDeps verifies that when a Check-accepting provider
// returns plain values (no OutputValues) in its response, the engine trusts that view and clears the
// corresponding PropertyDependencies -- the provider's response is the authoritative post-Check shape.
func TestCheckClearsPropertyDependenciesWhenResponseLacksDeps(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				HandshakeF: func(
					context.Context, plugin.ProviderHandshakeRequest,
				) (*plugin.ProviderHandshakeResponse, error) {
					return &plugin.ProviderHandshakeResponse{AcceptsOutputsInCheck: true}, nil
				},
				CheckF: func(_ context.Context, req plugin.CheckRequest) (plugin.CheckResponse, error) {
					// Strip dependency information off the response so the engine has to
					// fall back to the goal's PropertyDependencies.
					result := map[string]property.Value{}
					for k, v := range req.NewInputs.All() {
						result[k] = v.WithDependencies(nil)
					}
					return plugin.CheckResponse{Properties: property.NewMap(result)}, nil
				},
			}, nil
		}, deploytest.WithGrpc, deploytest.WithHandshake),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		respA, err := monitor.RegisterResource("pkgA:m:A", "a", true, deploytest.ResourceOptions{})
		require.NoError(t, err)

		_, err = monitor.RegisterResource("pkgA:m:B", "b", true, deploytest.ResourceOptions{
			Inputs:           checkOutputValuesTestInputs(respA.URN),
			KeepOutputValues: true,
		})
		return err
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{Options: lt.TestUpdateOptions{T: t, HostF: hostF}}
	snap, err := lt.TestOp(Update).RunStep(
		p.GetProject(), p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.NotNil(t, snap)

	var b *pkgresource.State
	for _, r := range snap.Resources {
		if r.URN.Name() == "b" {
			b = r
			break
		}
	}
	require.NotNil(t, b, "resource b should be in the snapshot")

	assert.Empty(t, b.PropertyDependencies[resource.PropertyKey("in")],
		"when the provider returns plain values the engine should trust it and leave no deps")
}

// findResourceByName returns the first resource in rs whose URN name matches name, or nil.
func findResourceByName(rs []*pkgresource.State, name string) *pkgresource.State {
	for _, r := range rs {
		if r.URN.Name() == name {
			return r
		}
	}
	return nil
}

// TestComponentPopulatesPropertyDependenciesFromOutputValues verifies that component resources -- which
// never call provider Check -- still get their `PropertyDependencies` populated from OutputValue deps
// on their inputs. The step generator is responsible for deriving this map on the non-Check path.
func TestComponentPopulatesPropertyDependenciesFromOutputValues(t *testing.T) {
	t.Parallel()

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		respA, err := monitor.RegisterResource("pkgA:m:A", "a", false, deploytest.ResourceOptions{})
		require.NoError(t, err)

		_, err = monitor.RegisterResource("pkgA:m:Comp", "c", false, deploytest.ResourceOptions{
			Inputs:           checkOutputValuesTestInputs(respA.URN),
			KeepOutputValues: true,
		})
		return err
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil)

	p := &lt.TestPlan{Options: lt.TestUpdateOptions{T: t, HostF: hostF}}
	snap, err := lt.TestOp(Update).RunStep(
		p.GetProject(), p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.NotNil(t, snap)

	a := findResourceByName(snap.Resources, "a")
	require.NotNil(t, a, "component a should be in the snapshot")
	c := findResourceByName(snap.Resources, "c")
	require.NotNil(t, c, "component c should be in the snapshot")

	deps := c.PropertyDependencies[resource.PropertyKey("in")]
	require.Len(t, deps, 1, "component should have per-property dependency derived from OutputValue")
	assert.Equal(t, a.URN, deps[0])

	// State inputs must be downgraded to plain values; no OutputValue wrappers should persist.
	assert.False(t, c.Inputs[resource.PropertyKey("in")].IsOutput(),
		"component input value must be downgraded to plain in state")
}

// TestProviderPopulatesPropertyDependenciesFromOutputValues verifies that provider resources (which go
// through the provider registry's Check, not a plugin's Check) still get their PropertyDependencies
// populated when an input carries an OutputValue dependency.
func TestProviderPopulatesPropertyDependenciesFromOutputValues(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}, deploytest.WithGrpc, deploytest.WithHandshake),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		respA, err := monitor.RegisterResource("pkgA:m:A", "a", false, deploytest.ResourceOptions{})
		require.NoError(t, err)

		// Register an explicit provider with an input whose value depends on respA.URN.
		_, err = monitor.RegisterResource("pulumi:providers:pkgA", "prov", true, deploytest.ResourceOptions{
			Inputs:           checkOutputValuesTestInputs(respA.URN),
			KeepOutputValues: true,
		})
		return err
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{Options: lt.TestUpdateOptions{T: t, HostF: hostF}}
	snap, err := lt.TestOp(Update).RunStep(
		p.GetProject(), p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.NotNil(t, snap)

	a := findResourceByName(snap.Resources, "a")
	require.NotNil(t, a, "component a should be in the snapshot")
	prov := findResourceByName(snap.Resources, "prov")
	require.NotNil(t, prov, "provider resource should be in the snapshot")

	deps := prov.PropertyDependencies[resource.PropertyKey("in")]
	require.Len(t, deps, 1, "provider should have per-property dependency derived from OutputValue")
	assert.Equal(t, a.URN, deps[0])
}

// TestImportCustomPreservesPropertyDependenciesFromOutputValues verifies that a custom resource being
// imported (via ImportID) routes its OutputValue-dep inputs into PropertyDependencies the same way a
// regular Create does. Also exercises the component sibling path: both the imported custom and a
// component with OutputValue-dep inputs must end up with correct PropertyDependencies in the snapshot.
func TestImportCustomPreservesPropertyDependenciesFromOutputValues(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				HandshakeF: func(
					context.Context, plugin.ProviderHandshakeRequest,
				) (*plugin.ProviderHandshakeResponse, error) {
					return &plugin.ProviderHandshakeResponse{AcceptsOutputsInCheck: true}, nil
				},
				DiffF: func(_ context.Context, req plugin.DiffRequest) (plugin.DiffResult, error) {
					return plugin.DiffResult{Changes: plugin.DiffNone}, nil
				},
				CheckF: func(_ context.Context, req plugin.CheckRequest) (plugin.CheckResponse, error) {
					return plugin.CheckResponse{Properties: req.NewInputs}, nil
				},
				ReadF: func(_ context.Context, req plugin.ReadRequest) (plugin.ReadResponse, error) {
					return plugin.ReadResponse{
						ReadResult: plugin.ReadResult{
							Inputs:  &req.Inputs,
							Outputs: &req.Inputs,
							ID:      "imported-id",
						},
						Status: resource.StatusOK,
					}, nil
				},
			}, nil
		}, deploytest.WithGrpc, deploytest.WithHandshake),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		respA, err := monitor.RegisterResource("pkgA:m:A", "a", true, deploytest.ResourceOptions{})
		require.NoError(t, err)

		// Component sibling with an input that depends on `a`.
		_, err = monitor.RegisterResource("pkgA:m:Comp", "c", false, deploytest.ResourceOptions{
			Inputs:           checkOutputValuesTestInputs(respA.URN),
			KeepOutputValues: true,
		})
		require.NoError(t, err)

		// Custom resource imported via ImportID, with an input that depends on `a`.
		_, err = monitor.RegisterResource("pkgA:m:B", "b", true, deploytest.ResourceOptions{
			Inputs:           checkOutputValuesTestInputs(respA.URN),
			KeepOutputValues: true,
			UsesOutputValues: true,
			ImportID:         "existing-id",
		})
		return err
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{Options: lt.TestUpdateOptions{T: t, HostF: hostF}}
	snap, err := lt.TestOp(Update).RunStep(
		p.GetProject(), p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.NotNil(t, snap)

	a := findResourceByName(snap.Resources, "a")
	require.NotNil(t, a)
	c := findResourceByName(snap.Resources, "c")
	require.NotNil(t, c, "component c should be in the snapshot")
	b := findResourceByName(snap.Resources, "b")
	require.NotNil(t, b, "imported custom b should be in the snapshot")

	// Component (non-Check path) and imported custom (Check path) must both carry the dep.
	compDeps := c.PropertyDependencies[resource.PropertyKey("in")]
	require.Len(t, compDeps, 1, "component should have per-property dependency derived from OutputValue")
	assert.Equal(t, a.URN, compDeps[0])

	impDeps := b.PropertyDependencies[resource.PropertyKey("in")]
	require.Len(t, impDeps, 1, "imported custom should have per-property dependency derived from OutputValue")
	assert.Equal(t, a.URN, impDeps[0])
}
