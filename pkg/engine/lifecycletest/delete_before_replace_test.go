// Copyright 2020, Pulumi Corporation.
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
	"errors"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"

	"github.com/blang/semver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/engine"
	. "github.com/pulumi/pulumi/pkg/v3/engine"
	lt "github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/framework"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/deploytest"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/promise"
	"github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
)

type propertyDependencies map[resource.PropertyKey][]resource.URN

var complexTestDependencyGraphNames = []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K", "L"}

func generateComplexTestDependencyGraph(
	t *testing.T, p *lt.TestPlan,
) ([]resource.URN, *deploy.Snapshot, deploytest.LanguageRuntimeFactory) {
	resType := tokens.Type("pkgA:m:typA")

	names := complexTestDependencyGraphNames

	urnA := p.NewProviderURN("pkgA", names[0], "")
	urnB := p.NewURN(resType, names[1], "")
	urnC := p.NewProviderURN("pkgA", names[2], "")
	urnD := p.NewProviderURN("pkgA", names[3], "")
	urnE := p.NewURN(resType, names[4], "")
	urnF := p.NewURN(resType, names[5], "")
	urnG := p.NewURN(resType, names[6], "")
	urnH := p.NewURN(resType, names[7], "")
	urnI := p.NewURN(resType, names[8], "")
	urnJ := p.NewURN(resType, names[9], "")
	urnK := p.NewURN(resType, names[10], "")
	urnL := p.NewURN(resType, names[11], "")

	urns := []resource.URN{
		urnA, urnB, urnC, urnD, urnE, urnF,
		urnG, urnH, urnI, urnJ, urnK, urnL,
	}

	newResource := func(urn resource.URN, id resource.ID, provider string, dependencies []resource.URN,
		propertyDeps propertyDependencies, outputs resource.PropertyMap,
	) *pkgresource.State {
		return newResource(urn, "", id, provider, dependencies, propertyDeps, outputs, true)
	}

	old := &deploy.Snapshot{
		Resources: []*pkgresource.State{
			newResource(urnA, "0", "", nil, nil, resource.PropertyMap{"A": resource.NewProperty("foo")}),
			newResource(urnB, "1", string(urnA)+"::0", nil, nil, nil),
			newResource(urnC, "2", "",
				[]resource.URN{urnA},
				propertyDependencies{"A": []resource.URN{urnA}},
				resource.PropertyMap{"A": resource.NewProperty("bar")}),
			newResource(urnD, "3", "",
				[]resource.URN{urnA},
				propertyDependencies{"B": []resource.URN{urnA}}, nil),
			newResource(urnE, "4", string(urnC)+"::2", nil, nil, nil),
			newResource(urnF, "5", "",
				[]resource.URN{urnC},
				propertyDependencies{"A": []resource.URN{urnC}}, nil),
			newResource(urnG, "6", "",
				[]resource.URN{urnC},
				propertyDependencies{"B": []resource.URN{urnC}}, nil),
			newResource(urnH, "4", string(urnD)+"::3", nil, nil, nil),
			newResource(urnI, "5", "",
				[]resource.URN{urnD},
				propertyDependencies{"A": []resource.URN{urnD}}, nil),
			newResource(urnJ, "6", "",
				[]resource.URN{urnD},
				propertyDependencies{"B": []resource.URN{urnD}}, nil),
			newResource(urnK, "7", "",
				[]resource.URN{urnF, urnG},
				propertyDependencies{"A": []resource.URN{urnF, urnG}}, nil),
			newResource(urnL, "8", "",
				[]resource.URN{urnF, urnG},
				propertyDependencies{"B": []resource.URN{urnF, urnG}}, nil),
		},
	}
	require.NoError(t, old.VerifyIntegrity())

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		register := func(urn resource.URN, provider string, inputs property.Map) resource.ID {
			resp, err := monitor.RegisterResource(urn.Type(), urn.Name(), true, deploytest.ResourceOptions{
				Provider: provider,
				Inputs:   inputs,
			})
			require.NoError(t, err)
			return resp.ID
		}

		idA := register(urnA, "", property.NewMap(map[string]property.Value{"A": property.New("bar")}))
		register(urnB, string(urnA)+"::"+string(idA), property.Map{})
		idC := register(urnC, "", property.Map{})
		idD := register(urnD, "", property.Map{})
		register(urnE, string(urnC)+"::"+string(idC), property.Map{})
		register(urnF, "", property.Map{})
		register(urnG, "", property.Map{})
		register(urnH, string(urnD)+"::"+string(idD), property.Map{})
		register(urnI, "", property.Map{})
		register(urnJ, "", property.Map{})
		register(urnK, "", property.Map{})
		register(urnL, "", property.Map{})

		return nil
	})

	return urns, old, programF
}

func TestDeleteBeforeReplace(t *testing.T) {
	t.Parallel()

	//             A
	//    _________|_________
	//    B        C        D
	//          ___|___  ___|___
	//          E  F  G  H  I  J
	//             |__|
	//             K  L
	//
	// For a given resource R in (A, C, D):
	// - R will be the provider for its first dependent
	// - A change to R will require that its second dependent be replaced
	// - A change to R will not require that its third dependent be replaced
	//
	// In addition, K will have a requires-replacement property that depends on both F and G, and
	// L will have a normal property that depends on both F and G.
	//
	// With that in mind, the following resources should require replacement: A, B, C, E, F, and K

	p := &lt.TestPlan{}

	urns, old, programF := generateComplexTestDependencyGraph(t, p)
	names := complexTestDependencyGraphNames

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				DiffConfigF: func(
					_ context.Context,
					req plugin.DiffConfigRequest,
				) (plugin.DiffResult, error) {
					if !req.OldOutputs.Get("A").Equals(req.NewInputs.Get("A")) {
						return plugin.DiffResult{
							ReplaceKeys:         []resource.PropertyKey{"A"},
							DeleteBeforeReplace: true,
						}, nil
					}
					return plugin.DiffResult{}, nil
				},
				DiffF: func(_ context.Context, req plugin.DiffRequest) (plugin.DiffResult, error) {
					if !req.OldOutputs.Get("A").Equals(req.NewInputs.Get("A")) {
						return plugin.DiffResult{ReplaceKeys: []resource.PropertyKey{"A"}}, nil
					}
					return plugin.DiffResult{}, nil
				},
			}, nil
		}),
	}

	p.Options.HostF = deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)
	p.Options.T = t
	p.Steps = []lt.TestStep{{
		Op:            Update,
		ExpectFailure: false,
		SkipPreview:   true,
		Validate: func(project workspace.Project, target deploy.Target, entries JournalEntries,
			evts []Event, err error,
		) error {
			require.NoError(t, err)

			replaced := make(map[resource.URN]bool)
			for _, entry := range entries {
				if entry.Step.Op() == deploy.OpReplace {
					replaced[entry.Step.URN()] = true
				}
			}

			assert.Equal(t, map[resource.URN]bool{
				pickURN(t, urns, names, "A"): true,
				pickURN(t, urns, names, "B"): true,
				pickURN(t, urns, names, "C"): true,
				pickURN(t, urns, names, "E"): true,
				pickURN(t, urns, names, "F"): true,
				pickURN(t, urns, names, "K"): true,
			}, replaced)

			return err
		},
	}}

	p.Run(t, old)
}

func TestPropertyDependenciesAdapter(t *testing.T) {
	t.Parallel()
	// Ensure that the eval source properly shims in property dependencies if none were reported (and does not if
	// any were reported).

	type propertyDependencies map[resource.PropertyKey][]resource.URN

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}),
	}

	const resType = "pkgA:m:typA"
	var urnA, urnB, urnC, urnD resource.URN
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		register := func(name string, inputs property.Map, inputDeps propertyDependencies,
			dependencies []resource.URN,
		) resource.URN {
			resp, err := monitor.RegisterResource(resType, name, true, deploytest.ResourceOptions{
				Inputs:       inputs,
				Dependencies: dependencies,
				PropertyDeps: inputDeps,
			})
			require.NoError(t, err)

			return resp.URN
		}

		urnA = register("A", property.Map{}, nil, nil)
		urnB = register("B", property.Map{}, nil, nil)
		urnC = register("C", property.NewMap(map[string]property.Value{
			"A": property.New("foo"),
			"B": property.New("bar"),
		}), nil, []resource.URN{urnA, urnB})
		urnD = register("D", property.NewMap(map[string]property.Value{
			"A": property.New("foo"),
			"B": property.New("bar"),
		}), propertyDependencies{
			"A": []resource.URN{urnB},
			"B": []resource.URN{urnA, urnC},
		}, []resource.URN{urnA, urnB, urnC})

		return nil
	})

	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)
	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{T: t, HostF: hostF},
		Steps:   []lt.TestStep{{Op: Update}},
	}
	snap := p.Run(t, nil)
	for _, res := range snap.Resources {
		switch res.URN {
		case urnA, urnB:
			assert.Empty(t, res.Dependencies)
			assert.Empty(t, res.PropertyDependencies)
		case urnC:
			assert.ElementsMatch(t, []resource.URN{urnA, urnB}, res.Dependencies)
			assert.ElementsMatch(t, []resource.PropertyKey{"A", "B"}, slices.Collect(maps.Keys(res.PropertyDependencies)))
			assert.ElementsMatch(t, res.Dependencies, res.PropertyDependencies["A"])
			assert.ElementsMatch(t, res.Dependencies, res.PropertyDependencies["B"])
		case urnD:
			assert.ElementsMatch(t, []resource.URN{urnA, urnB, urnC}, res.Dependencies)
			assert.ElementsMatch(t, []resource.PropertyKey{"A", "B"}, slices.Collect(maps.Keys(res.PropertyDependencies)))
			assert.ElementsMatch(t, []resource.URN{urnB}, res.PropertyDependencies["A"])
			assert.ElementsMatch(t, []resource.URN{urnA, urnC}, res.PropertyDependencies["B"])
		}
	}
}

// TestPropertyDependenciesBackfillDoesNotLeakAcrossProperties exercises the engine's per-property dependency
// backfill when a resource is registered with no explicit propertyDependencies but its inputs carry Output
// property values with dependencies of their own. Each input's dependencies must stay isolated to that input;
// a shared underlying set would cause one property's Output dependencies to bleed into every other property.
func TestPropertyDependenciesBackfillDoesNotLeakAcrossProperties(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}),
	}

	const resType = "pkgA:m:typA"
	var urnA, urnB, urnC resource.URN
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		respA, err := monitor.RegisterResource(resType, "A", true, deploytest.ResourceOptions{})
		require.NoError(t, err)
		urnA = respA.URN

		respB, err := monitor.RegisterResource(resType, "B", true, deploytest.ResourceOptions{})
		require.NoError(t, err)
		urnB = respB.URN

		// Register C with two inputs, each of which is an Output value pointing at a *different* upstream
		// resource. No flat Dependencies or PropertyDeps are sent, so the engine backfills per-property
		// dependencies and then merges the Output-value dependencies in. propA should depend only on A and
		// propB only on B.
		respC, err := monitor.RegisterResource(resType, "C", true, deploytest.ResourceOptions{
			Inputs: property.NewMap(map[string]property.Value{
				"propA": property.New("a").WithDependencies([]resource.URN{urnA}),
				"propB": property.New("b").WithDependencies([]resource.URN{urnB}),
			}),
			KeepOutputValues: true,
		})
		require.NoError(t, err)
		urnC = respC.URN

		return nil
	})

	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)
	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{T: t, HostF: hostF, SkipDisplayTests: true},
		Steps:   []lt.TestStep{{Op: Update}},
	}
	snap := p.Run(t, nil)
	for _, res := range snap.Resources {
		if res.URN != urnC {
			continue
		}
		assert.ElementsMatch(t, []resource.URN{urnA}, res.PropertyDependencies["propA"],
			"propA should only depend on A, not on B")
		assert.ElementsMatch(t, []resource.URN{urnB}, res.PropertyDependencies["propB"],
			"propB should only depend on B, not on A")
	}
}

func TestExplicitDeleteBeforeReplace(t *testing.T) {
	t.Parallel()

	p := &lt.TestPlan{}

	dbrDiff := false
	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				DiffF: func(_ context.Context, req plugin.DiffRequest) (plugin.DiffResult, error) {
					if !req.OldOutputs.Get("A").Equals(req.NewInputs.Get("A")) {
						return plugin.DiffResult{
							ReplaceKeys:         []resource.PropertyKey{"A"},
							DeleteBeforeReplace: dbrDiff,
						}, nil
					}
					return plugin.DiffResult{}, nil
				},
			}, nil
		}),
	}

	const resType = "pkgA:index:typ"

	inputsA := property.NewMap(map[string]property.Value{"A": property.New("foo")})
	dbrValue, dbrA := true, (*bool)(nil)
	inputsB := property.NewMap(map[string]property.Value{"A": property.New("foo")})

	var provURN, urnA, urnB resource.URN
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		resp, err := monitor.RegisterResource(providers.MakeProviderType("pkgA"), "provA", true)
		require.NoError(t, err)
		provURN = resp.URN

		provRef, err := providers.NewReference(provURN, resp.ID)
		require.NoError(t, err)
		provA := provRef.String()

		respA, err := monitor.RegisterResource(resType, "resA", true, deploytest.ResourceOptions{
			Provider:            provA,
			Inputs:              inputsA,
			DeleteBeforeReplace: dbrA,
		})
		require.NoError(t, err)
		urnA = respA.URN

		inputDepsB := map[resource.PropertyKey][]resource.URN{"A": {urnA}}
		respB, err := monitor.RegisterResource(resType, "resB", true, deploytest.ResourceOptions{
			Provider:     provA,
			Inputs:       inputsB,
			Dependencies: []resource.URN{urnA},
			PropertyDeps: inputDepsB,
		})
		require.NoError(t, err)
		urnB = respB.URN

		return nil
	})

	p.Options.HostF = deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)
	p.Options.T = t
	p.Steps = []lt.TestStep{{Op: Update}}
	snap := p.Run(t, nil)

	// Change the value of resA.A. Only resA should be replaced, and the replacement should be create-before-delete.
	inputsA = inputsA.Set("A", property.New("bar"))
	p.Steps = []lt.TestStep{{
		Op: Update,

		Validate: func(project workspace.Project, target deploy.Target, entries JournalEntries,
			evts []Event, err error,
		) error {
			require.NoError(t, err)

			AssertSameStepsUnordered(t, []StepSummary{
				{Op: deploy.OpSame, URN: provURN},
				{Op: deploy.OpCreateReplacement, URN: urnA},
				{Op: deploy.OpReplace, URN: urnA},
				{Op: deploy.OpSame, URN: urnB},
				{Op: deploy.OpDeleteReplaced, URN: urnA},
			}, SuccessfulSteps(entries))

			return err
		},
	}}
	snap = p.Run(t, snap)

	// Change the registration of resA such that it requires delete-before-replace and change the value of resA.A. Both
	// resA and resB should be replaced, and the replacements should be delete-before-replace.
	dbrA, inputsA = &dbrValue, inputsA.Set("A", property.New("baz"))
	p.Steps = []lt.TestStep{{
		Op: Update,

		Validate: func(project workspace.Project, target deploy.Target, entries JournalEntries,
			evts []Event, err error,
		) error {
			require.NoError(t, err)

			AssertSameSteps(t, []StepSummary{
				{Op: deploy.OpSame, URN: provURN},
				{Op: deploy.OpDeleteReplaced, URN: urnB},
				{Op: deploy.OpDeleteReplaced, URN: urnA},
				{Op: deploy.OpReplace, URN: urnA},
				{Op: deploy.OpCreateReplacement, URN: urnA},
				{Op: deploy.OpReplace, URN: urnB},
				{Op: deploy.OpCreateReplacement, URN: urnB},
			}, SuccessfulSteps(entries))

			return err
		},
	}}
	snap = p.Run(t, snap)

	// Change the value of resB.A. Only resB should be replaced, and the replacement should be create-before-delete.
	inputsB = inputsB.Set("A", property.New("qux"))
	p.Steps = []lt.TestStep{{
		Op: Update,

		Validate: func(project workspace.Project, target deploy.Target, entries JournalEntries,
			evts []Event, err error,
		) error {
			require.NoError(t, err)

			AssertSameSteps(t, []StepSummary{
				{Op: deploy.OpSame, URN: provURN},
				{Op: deploy.OpSame, URN: urnA},
				{Op: deploy.OpCreateReplacement, URN: urnB},
				{Op: deploy.OpReplace, URN: urnB},
				{Op: deploy.OpDeleteReplaced, URN: urnB},
			}, SuccessfulSteps(entries))

			return err
		},
	}}
	snap = p.Run(t, snap)

	// Change the registration of resA such that it no longer requires delete-before-replace and change the value of
	// resA.A. Only resA should be replaced, and the replacement should be create-before-delete.
	dbrA, inputsA = nil, inputsA.Set("A", property.New("zam"))
	p.Steps = []lt.TestStep{{
		Op: Update,

		Validate: func(project workspace.Project, target deploy.Target, entries JournalEntries,
			evts []Event, err error,
		) error {
			require.NoError(t, err)

			AssertSameStepsUnordered(t, []StepSummary{
				{Op: deploy.OpSame, URN: provURN},
				{Op: deploy.OpCreateReplacement, URN: urnA},
				{Op: deploy.OpReplace, URN: urnA},
				{Op: deploy.OpSame, URN: urnB},
				{Op: deploy.OpDeleteReplaced, URN: urnA},
			}, SuccessfulSteps(entries))

			return err
		},
	}}
	snap = p.Run(t, snap)

	// Change the diff of resA such that it requires delete-before-replace and change the value of resA.A. Both
	// resA and resB should be replaced, and the replacements should be delete-before-replace.
	dbrDiff, inputsA = true, inputsA.Set("A", property.New("foo"))
	p.Steps = []lt.TestStep{{
		Op: Update,

		Validate: func(project workspace.Project, target deploy.Target, entries JournalEntries,
			evts []Event, err error,
		) error {
			require.NoError(t, err)

			AssertSameSteps(t, []StepSummary{
				{Op: deploy.OpSame, URN: provURN},
				{Op: deploy.OpDeleteReplaced, URN: urnB},
				{Op: deploy.OpDeleteReplaced, URN: urnA},
				{Op: deploy.OpReplace, URN: urnA},
				{Op: deploy.OpCreateReplacement, URN: urnA},
				{Op: deploy.OpReplace, URN: urnB},
				{Op: deploy.OpCreateReplacement, URN: urnB},
			}, SuccessfulSteps(entries))

			return err
		},
	}}
	snap = p.Run(t, snap)

	// Change the registration of resA such that it disables delete-before-replace and change the value of
	// resA.A. Only resA should be replaced, and the replacement should be create-before-delete.
	dbrA, dbrValue, inputsA = &dbrValue, false, inputsA.Set("A", property.New("bar"))
	p.Steps = []lt.TestStep{{
		Op: Update,

		Validate: func(project workspace.Project, target deploy.Target, entries JournalEntries,
			evts []Event, err error,
		) error {
			require.NoError(t, err)

			AssertSameStepsUnordered(t, []StepSummary{
				{Op: deploy.OpSame, URN: provURN},
				{Op: deploy.OpCreateReplacement, URN: urnA},
				{Op: deploy.OpReplace, URN: urnA},
				{Op: deploy.OpSame, URN: urnB},
				{Op: deploy.OpDeleteReplaced, URN: urnA},
			}, SuccessfulSteps(entries))

			return err
		},
	}}
	p.Run(t, snap)
}

func TestDependencyChangeDBR(t *testing.T) {
	t.Parallel()

	p := &lt.TestPlan{}

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				DiffF: func(_ context.Context, req plugin.DiffRequest) (plugin.DiffResult, error) {
					if !req.OldOutputs.Get("A").Equals(req.NewInputs.Get("A")) {
						return plugin.DiffResult{
							ReplaceKeys:         []resource.PropertyKey{"A"},
							DeleteBeforeReplace: true,
						}, nil
					}
					if !req.OldOutputs.Get("B").Equals(req.NewInputs.Get("B")) {
						return plugin.DiffResult{
							Changes: plugin.DiffSome,
						}, nil
					}
					return plugin.DiffResult{}, nil
				},
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{
						ID:         "created-id",
						Properties: req.Properties,
						Status:     resource.StatusOK,
					}, nil
				},
			}, nil
		}),
	}

	const resType = "pkgA:index:typ"

	inputsA := property.NewMap(map[string]property.Value{"A": property.New("foo")})
	inputsB := property.NewMap(map[string]property.Value{"A": property.New("foo")})

	var urnA, urnB resource.URN
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		resp, err := monitor.RegisterResource(resType, "resA", true, deploytest.ResourceOptions{
			Inputs: inputsA,
		})
		require.NoError(t, err)
		urnA = resp.URN

		inputDepsB := map[resource.PropertyKey][]resource.URN{"A": {urnA}}
		resp, err = monitor.RegisterResource(resType, "resB", true, deploytest.ResourceOptions{
			Inputs:       inputsB,
			Dependencies: []resource.URN{urnA},
			PropertyDeps: inputDepsB,
		})
		require.NoError(t, err)
		urnB = resp.URN

		return nil
	})

	p.Options.HostF = deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)
	p.Options.T = t
	p.Steps = []lt.TestStep{{Op: Update}}
	snap := p.Run(t, nil)

	inputsA = inputsA.Set("A", property.New("bar"))
	programF = deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		resp, err := monitor.RegisterResource(resType, "resB", true, deploytest.ResourceOptions{
			Inputs: inputsB,
		})
		require.NoError(t, err)
		urnB = resp.URN

		resp, err = monitor.RegisterResource(resType, "resA", true, deploytest.ResourceOptions{
			Inputs: inputsA,
		})
		require.NoError(t, err)
		urnA = resp.URN

		return nil
	})

	p.Options.HostF = deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)
	p.Steps = []lt.TestStep{
		{
			Op: Update,
			Validate: func(project workspace.Project, target deploy.Target, entries JournalEntries,
				evts []Event, err error,
			) error {
				require.NoError(t, err)
				assert.True(t, len(entries) > 0)

				resBDeleted, resBSame := false, false
				for _, entry := range entries {
					if entry.Step.URN() == urnB {
						switch entry.Step.Op() {
						case deploy.OpDelete, deploy.OpDeleteReplaced:
							resBDeleted = true
						case deploy.OpSame:
							resBSame = true
						}
					}
				}
				assert.True(t, resBSame)
				assert.False(t, resBDeleted)

				return err
			},
		},
	}
	p.Run(t, snap)
}

// Regression test for https://github.com/pulumi/pulumi/issues/15763. Check that if a resource gets implicated in a
// replacement chain that it fails if the resource is protected.
func TestDBRProtect(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				DiffF: func(_ context.Context, req plugin.DiffRequest) (plugin.DiffResult, error) {
					if !req.OldOutputs.Get("A").Equals(req.NewInputs.Get("A")) {
						return plugin.DiffResult{
							ReplaceKeys:         []resource.PropertyKey{"A"},
							DeleteBeforeReplace: true,
						}, nil
					}
					if !req.OldOutputs.Get("B").Equals(req.NewInputs.Get("B")) {
						return plugin.DiffResult{
							Changes: plugin.DiffSome,
						}, nil
					}
					return plugin.DiffResult{}, nil
				},
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{
						ID:         "created-id",
						Properties: req.Properties,
						Status:     resource.StatusOK,
					}, nil
				},
			}, nil
		}),
	}

	const resType = "pkgA:index:typ"

	inputsA := property.NewMap(map[string]property.Value{"A": property.New("foo")})
	inputsB := property.NewMap(map[string]property.Value{"A": property.New("foo")})

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		respA, err := monitor.RegisterResource(resType, "resA", true, deploytest.ResourceOptions{
			Inputs: inputsA,
		})

		if err == nil {
			inputDepsB := map[resource.PropertyKey][]resource.URN{"A": {respA.URN}}
			protect := true
			_, err := monitor.RegisterResource(resType, "resB", true, deploytest.ResourceOptions{
				Inputs:       inputsB,
				Dependencies: []resource.URN{respA.URN},
				PropertyDeps: inputDepsB,
				Protect:      &protect,
			})
			require.NoError(t, err)
		} else {
			return nil
		}

		return nil
	})

	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)
	options := lt.TestUpdateOptions{T: t, HostF: hostF}
	p := &lt.TestPlan{}

	project := p.GetProject()

	// First update just create the two resources.
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.Len(t, snap.Resources, 3)

	// Update A to trigger a replace this should error because of the protect flag on B.
	inputsA = inputsA.Set("A", property.New("bar"))
	_, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), options, false, p.BackendClient, nil, "1")
	assert.ErrorContains(t, err, "unable to replace resource \"urn:pulumi:test::test::pkgA:index:typ::resB\""+
		" as part of replacing \"urn:pulumi:test::test::pkgA:index:typ::resA\" as it is currently marked for protection.")

	// Remove the protect flag and try again
	assert.Equal(t, snap.Resources[2].Protect, true)
	snap.Resources[2].Protect = false
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), options, false, p.BackendClient, nil, "2")
	require.NoError(t, err)
	require.Len(t, snap.Resources, 3)
}

// Regression test for https://github.com/pulumi/pulumi/issues/19056. If a resource has "replaceOnChanges" set and a
// DBR changes that property we should trigger a replace.
func TestDBRReplaceOnChanges(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				DiffF: func(_ context.Context, req plugin.DiffRequest) (plugin.DiffResult, error) {
					if req.Name == "resA" {
						return plugin.DiffResult{
							ReplaceKeys:         []resource.PropertyKey{"value"},
							DeleteBeforeReplace: true,
						}, nil
					}

					return plugin.DiffResult{}, nil
				},
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{
						ID:         "created-id",
						Properties: req.Properties,
						Status:     resource.StatusOK,
					}, nil
				},
			}, nil
		}),
	}

	inputsA := property.NewMap(map[string]property.Value{
		"value": property.New("foo"),
	})
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		respA, err := monitor.RegisterResource("pkgA:index:typA", "resA", true, deploytest.ResourceOptions{
			Inputs: inputsA,
		})
		require.NoError(t, err)

		inputDepsB := map[resource.PropertyKey][]resource.URN{"value": {respA.URN}}
		_, err = monitor.RegisterResource("pkgA:index:typA", "resB", true, deploytest.ResourceOptions{
			Inputs: property.NewMap(map[string]property.Value{
				"value": respA.Outputs.Get("value"),
			}),
			Dependencies:     []resource.URN{respA.URN},
			PropertyDeps:     inputDepsB,
			ReplaceOnChanges: []string{"value"},
		})
		require.NoError(t, err)

		return nil
	})

	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)
	options := lt.TestUpdateOptions{T: t, HostF: hostF}
	p := &lt.TestPlan{}

	project := p.GetProject()

	// First update just create the two resources.
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.Len(t, snap.Resources, 3)

	// Update value to trigger a replace this should also replace resB because of the replaceOnChanges.
	inputsA = inputsA.Set("value", property.New("bar"))
	validate := func(
		project workspace.Project, target deploy.Target, entries engine.JournalEntries,
		events []engine.Event, err error,
	) error {
		// resB should have replaced before resA was created. The ReplaceOnChanges kicks in (even before the
		// fixes for #19056) so we will see a replace op, the
		resADeleted := false
		resBDeleted := false
		for _, entry := range entries {
			if entry.Kind == engine.TestJournalEntrySuccess && entry.Step.URN().Name() == "resA" {
				switch entry.Step.Op() {
				case deploy.OpDeleteReplaced:
					resADeleted = true
				}
			}

			if entry.Kind == engine.TestJournalEntrySuccess && entry.Step.URN().Name() == "resB" {
				switch entry.Step.Op() {
				case deploy.OpDeleteReplaced:
					assert.False(t, resADeleted, "resA should not have been deleted yet")
					resBDeleted = true
				}
			}
		}
		assert.True(t, resADeleted, "resA should have been deleted")
		assert.True(t, resBDeleted, "resB should have been deleted")

		return err
	}
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), options, false, p.BackendClient, validate, "1")
	require.NoError(t, err)
	require.Len(t, snap.Resources, 3)
}

// Regression test for a DBR issue with parallel diff. Given two resources A and B where B depends on A, if we
// re-register them such that they no longer depend on each other but A is deleteBeforeReplace, we need to
// guarantee that delete(B) happens before delete(A).
func TestDBRParallel(t *testing.T) {
	t.Parallel()

	// We're going to run this test twice, first time we'll ensure diff(A) returns first, second time we'll ensure
	// diff(B) returns first.
	for _, first := range []string{"resA", "resB"} {
		t.Run(first, func(t *testing.T) {
			t.Parallel()

			// We're going to assert that we always delete B before A
			var diffCalled atomic.Bool
			var waitForDiff sync.WaitGroup
			waitForDiff.Add(1)
			var waitForDelete sync.WaitGroup
			waitForDelete.Add(1)

			loaders := []*deploytest.ProviderLoader{
				deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
					return &deploytest.Provider{
						DeleteF: func(_ context.Context, req plugin.DeleteRequest) (plugin.DeleteResponse, error) {
							if req.URN.Name() == "resB" {
								waitForDelete.Done()
							}
							if req.URN.Name() == "resA" {
								waitForDelete.Wait()
							}
							return plugin.DeleteResponse{
								Status: resource.StatusOK,
							}, nil
						},
						CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
							// If we're re-creating B ensure it was deleted first
							if diffCalled.Load() && req.URN.Name() == "resB" {
								waitForDelete.Wait()
							}
							return plugin.CreateResponse{
								ID:         "created-id",
								Properties: req.Properties,
								Status:     resource.StatusOK,
							}, nil
						},
						DiffF: func(_ context.Context, req plugin.DiffRequest) (plugin.DiffResult, error) {
							diffCalled.Store(true)
							// Make sure we always return diff for the first resource first
							defer func() {
								if req.URN.Name() == first {
									waitForDiff.Done()
								} else {
									// Wait for the other diff to be done then wait a second more to ensure
									// it triggers the event first.
									waitForDiff.Wait()
									time.Sleep(time.Second)
								}
							}()

							if !req.OldInputs.Get("A").Equals(req.NewInputs.Get("A")) {
								return plugin.DiffResult{
									ReplaceKeys:         []resource.PropertyKey{"A"},
									DeleteBeforeReplace: true,
								}, nil
							}
							return plugin.DiffResult{}, nil
						},
					}, nil
				}),
			}

			var program func(monitor *deploytest.ResourceMonitor) error
			programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
				return program(monitor)
			})

			hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)
			options := lt.TestUpdateOptions{
				UpdateOptions: UpdateOptions{
					ParallelDiff: true,
					Parallel:     2,
				},
				T:                t,
				HostF:            hostF,
				SkipDisplayTests: true,
			}
			p := &lt.TestPlan{}

			project := p.GetProject()

			// First update just create the two resources.
			program = func(monitor *deploytest.ResourceMonitor) error {
				respA, err := monitor.RegisterResource("pkgA:index:typ", "resA", true, deploytest.ResourceOptions{
					Inputs: property.NewMap(map[string]property.Value{"A": property.New("foo")}),
				})
				require.NoError(t, err)

				_, err = monitor.RegisterResource("pkgA:index:typ", "resB", true, deploytest.ResourceOptions{
					Inputs:       property.NewMap(map[string]property.Value{"A": property.New("foo")}),
					Dependencies: []resource.URN{respA.URN},
					PropertyDeps: map[resource.PropertyKey][]resource.URN{"A": {respA.URN}},
				})
				require.NoError(t, err)

				return nil
			}
			snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), options, false, p.BackendClient, nil, "0")
			require.NoError(t, err)
			require.Len(t, snap.Resources, 3)

			// Update A to trigger a replace with deleteBeforeReplace set, register B in parallel with no dependencies on A.
			program = func(monitor *deploytest.ResourceMonitor) error {
				var wg sync.WaitGroup
				wg.Add(2)

				go func() {
					_, err := monitor.RegisterResource("pkgA:index:typ", "resA", true, deploytest.ResourceOptions{
						Inputs: property.NewMap(map[string]property.Value{"A": property.New("bar")}),
					})
					require.NoError(t, err)
					wg.Done()
				}()

				go func() {
					_, err = monitor.RegisterResource("pkgA:index:typ", "resB", true, deploytest.ResourceOptions{
						Inputs: property.NewMap(map[string]property.Value{"A": property.New("bar")}),
					})
					require.NoError(t, err)
					wg.Done()
				}()

				wg.Wait()
				return nil
			}

			snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), options, false, p.BackendClient, nil, "1")
			require.NoError(t, err)
			require.Len(t, snap.Resources, 3)
		})
	}
}

// Regression test for a DBR issue with parallel check. If B's Check is still in flight when A's delete-before-replace
// deletes B, B must be recreated even when the diff that follows its Check is synchronous.
func TestDBRParallelCheck(t *testing.T) {
	t.Parallel()

	var updating atomic.Bool
	var createdB atomic.Bool
	deletedB := make(chan struct{})

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CheckF: func(_ context.Context, req plugin.CheckRequest) (plugin.CheckResponse, error) {
					if updating.Load() && req.URN.Name() == "resB" {
						select {
						case <-deletedB:
						case <-time.After(10 * time.Second):
							return plugin.CheckResponse{}, errors.New("timed out waiting for resB to be deleted")
						}
					}
					return plugin.CheckResponse{Properties: req.NewInputs}, nil
				},
				DiffF: func(_ context.Context, req plugin.DiffRequest) (plugin.DiffResult, error) {
					if !req.OldInputs.Get("A").Equals(req.NewInputs.Get("A")) {
						return plugin.DiffResult{
							ReplaceKeys:         []resource.PropertyKey{"A"},
							DeleteBeforeReplace: true,
						}, nil
					}
					return plugin.DiffResult{}, nil
				},
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					if updating.Load() && req.URN.Name() == "resB" {
						createdB.Store(true)
					}
					return plugin.CreateResponse{
						ID:         "created-id",
						Properties: req.Properties,
						Status:     resource.StatusOK,
					}, nil
				},
				DeleteF: func(_ context.Context, req plugin.DeleteRequest) (plugin.DeleteResponse, error) {
					if req.URN.Name() == "resB" {
						close(deletedB)
					}
					return plugin.DeleteResponse{Status: resource.StatusOK}, nil
				},
			}, nil
		}),
	}

	var program func(monitor *deploytest.ResourceMonitor) error
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		return program(monitor)
	})

	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)
	options := lt.TestUpdateOptions{
		UpdateOptions: UpdateOptions{
			ParallelDiff: true,
			// Legacy diff makes the unchanged resB's diff synchronous.
			UseLegacyDiff: true,
			Parallel:      4,
		},
		T:                t,
		HostF:            hostF,
		SkipDisplayTests: true,
	}
	p := &lt.TestPlan{}
	project := p.GetProject()

	program = func(monitor *deploytest.ResourceMonitor) error {
		respA, err := monitor.RegisterResource("pkgA:index:typ", "resA", true, deploytest.ResourceOptions{
			Inputs: property.NewMap(map[string]property.Value{"A": property.New("foo")}),
		})
		require.NoError(t, err)

		_, err = monitor.RegisterResource("pkgA:index:typ", "resB", true, deploytest.ResourceOptions{
			Inputs:       property.NewMap(map[string]property.Value{"A": property.New("foo")}),
			Dependencies: []resource.URN{respA.URN},
			PropertyDeps: map[resource.PropertyKey][]resource.URN{"A": {respA.URN}},
		})
		require.NoError(t, err)
		return nil
	}
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.Len(t, snap.Resources, 3)

	updating.Store(true)
	program = func(monitor *deploytest.ResourceMonitor) error {
		var wg sync.WaitGroup
		wg.Add(2)

		go func() {
			defer wg.Done()
			_, err := monitor.RegisterResource("pkgA:index:typ", "resA", true, deploytest.ResourceOptions{
				Inputs: property.NewMap(map[string]property.Value{"A": property.New("bar")}),
			})
			require.NoError(t, err)
		}()

		go func() {
			defer wg.Done()
			_, err := monitor.RegisterResource("pkgA:index:typ", "resB", true, deploytest.ResourceOptions{
				Inputs: property.NewMap(map[string]property.Value{"A": property.New("foo")}),
			})
			require.NoError(t, err)
		}()

		wg.Wait()
		return nil
	}
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), options, false, p.BackendClient, nil, "1")
	require.NoError(t, err)
	require.Len(t, snap.Resources, 3)
	assert.True(t, createdB.Load(), "resB should have been recreated")
}

// TestDBRProviderUpgrade tests a race condition that can occur when a provider is being updated
// at the same time as a resource with delete-before-replace is being replaced.
// The issue is that calculateDependentReplacements may try to load the old provider from state
// via EnsureProvider->Same, while the provider update flow (Check->Diff->Update) is in progress.
// Both flows race for the UnconfiguredID provider entry in the registry.
// See https://github.com/pulumi/pulumi/issues/20529
func TestDBRProviderUpgrade(t *testing.T) {
	t.Parallel()

	// Helper to create a new pkgA provider instance.
	// Each call returns a fresh instance to avoid "already configured" assertions
	// when multiple provider instances are loaded concurrently.
	newPkgAProvider := func() *deploytest.Provider {
		return &deploytest.Provider{
			DiffConfigF: func(_ context.Context, req plugin.DiffConfigRequest) (plugin.DiffConfigResponse, error) {
				if !req.OldInputs.Get("version").Equals(req.NewInputs.Get("version")) {
					return plugin.DiffResult{
						Changes:     plugin.DiffSome,
						ChangedKeys: []resource.PropertyKey{"version"},
					}, nil
				}
				return plugin.DiffResult{}, nil
			},
			DiffF: func(_ context.Context, req plugin.DiffRequest) (plugin.DiffResult, error) {
				if !req.OldInputs.Get("foo").Equals(req.NewInputs.Get("foo")) {
					return plugin.DiffResult{
						Changes:     plugin.DiffSome,
						ChangedKeys: []resource.PropertyKey{"foo"},
					}, nil
				}
				return plugin.DiffResult{}, nil
			},
			DeleteF: func(_ context.Context, req plugin.DeleteRequest) (plugin.DeleteResponse, error) {
				return plugin.DeleteResponse{
					Status: resource.StatusOK,
				}, nil
			},
		}
	}

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.1.1"), func() (plugin.Provider, error) {
			return newPkgAProvider(), nil
		}),
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.2.1"), func() (plugin.Provider, error) {
			return newPkgAProvider(), nil
		}),
		// Provider B has a resource where changing "length" triggers replace
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				DiffF: func(_ context.Context, req plugin.DiffRequest) (plugin.DiffResult, error) {
					if !req.OldInputs.Get("length").Equals(req.NewInputs.Get("length")) {
						return plugin.DiffResult{
							Changes:     plugin.DiffSome,
							ChangedKeys: []resource.PropertyKey{"length"},
							ReplaceKeys: []resource.PropertyKey{"length"},
						}, nil
					}
					return plugin.DiffResult{}, nil
				},
			}, nil
		}),
	}

	var step int
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		length, provAVersion := 16.0, "1.1.1"
		if step == 1 {
			// In step 1, we change both the provider version and the resource property that triggers DBR
			length, provAVersion = 17.0, "1.2.1"
		}

		// Register provA, resB, and resA in parallel.
		// provA is being updated (version change).
		// resB has a property change that triggers delete-before-replace.
		// resA depends on both provA (its provider) and resB (property dependency).
		// This creates a race where calculateDependentReplacements for resB needs to diff resA,
		// which requires loading provA from state, while provA's update is in progress.

		provAPromise := promise.Run(func() (*deploytest.RegisterResourceResponse, error) {
			return monitor.RegisterResource(providers.MakeProviderType("pkgA"), "provA", true,
				deploytest.ResourceOptions{
					Version: provAVersion,
				})
		})

		resBPromise := promise.Run(func() (*deploytest.RegisterResourceResponse, error) {
			dbr := true
			return monitor.RegisterResource("pkgB:m:typB", "resB", true, deploytest.ResourceOptions{
				Inputs:              property.NewMap(map[string]property.Value{"length": property.New(length)}),
				DeleteBeforeReplace: &dbr,
			})
		})

		resAPromise := promise.Run(func() (*deploytest.RegisterResourceResponse, error) {
			provA, err := provAPromise.Result(t.Context())
			if err != nil {
				return nil, err
			}

			provRef, err := providers.NewReference(provA.URN, provA.ID)
			if err != nil {
				return nil, err
			}

			resB, err := resBPromise.Result(t.Context())
			if err != nil {
				return nil, err
			}

			return monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
				Provider:     provRef.String(),
				Inputs:       property.NewMap(map[string]property.Value{"foo": property.New("foo")}),
				PropertyDeps: map[resource.PropertyKey][]resource.URN{"foo": {resB.URN}},
			})
		})

		_, err := resAPromise.Result(t.Context())
		return err
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			UpdateOptions: UpdateOptions{
				Parallel: 2,
			},
			T:                t,
			HostF:            hostF,
			SkipDisplayTests: true,
		},
	}
	project := p.GetProject()

	// Step 0: Initial deployment - creates provA v1.1.1, resB with length=16, resA
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.NotNil(t, snap)

	// Step 1: Update - changes provA to v1.2.1 (triggers update) and resB length=17 (triggers DBR)
	// This should trigger the race condition without the fix.
	step = 1
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.NoError(t, err)
	require.NotNil(t, snap)
}
