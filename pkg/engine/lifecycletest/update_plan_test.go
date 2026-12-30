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

package lifecycletest

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/blang/semver"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/display"
	. "github.com/pulumi/pulumi/pkg/v3/engine"
	lt "github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/framework"
	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/deploytest"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
)

func TestPlannedUpdate(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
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

	var ins property.Map
	expectError := false
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Inputs: ins,
		})
		if expectError {
			return nil
		} else {
			require.NoError(t, err)
		}
		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// Generate a plan.
	computed := property.New(property.Computed)
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
		"baz": property.New(map[string]property.Value{
			"a": property.New(42.0),
			"b": computed,
		}),
		"qux": property.New([]property.Value{
			computed,
			property.New(24.0),
		}),
		"zed": computed,
	})
	plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil)
	require.NoError(t, err)

	// Attempt to run an update using the plan.
	expectError = true
	ins = property.NewMap(map[string]property.Value{
		"qux": property.New([]property.Value{
			property.New("alpha"),
			property.New(24.0),
		}),
	})
	p.Options.Plan = plan.Clone()
	validate := ExpectDiagMessage(t, regexp.QuoteMeta(
		"<{%reset%}>resource urn:pulumi:test::test::pkgA:m:typA::resA violates plan: "+
			`properties changed: +-baz[{"a": 42, "b": <unknown>}], +-foo["bar"]<{%reset%}>`+"\n"))
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, validate, "0")
	require.NoError(t, err)

	// Check the resource's state.
	require.Len(t, snap.Resources, 1)

	// Change the provider's planned operation to a same step.
	// Remove the provider from the plan.
	plan.ResourcePlans["urn:pulumi:test::test::pulumi:providers:pkgA::default"].Ops = []display.StepOp{deploy.OpSame}

	// Attempt to run an update using the plan.
	expectError = false
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
		"baz": property.New(map[string]property.Value{
			"a": property.New(42.0),
			"b": property.New("alpha"),
		}),
		"qux": property.New([]property.Value{
			property.New("beta"),
			property.New(24.0),
		}),
		"zed": property.New("grr"),
	})
	p.Options.Plan = plan.Clone()
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.NoError(t, err)

	// Check the resource's state.
	require.Len(t, snap.Resources, 2)

	expected := resource.NewPropertyMapFromMap(map[string]any{
		"foo": "bar",
		"baz": map[string]any{
			"a": 42,
			"b": "alpha",
		},
		"qux": []any{
			"beta",
			24,
		},
		"zed": "grr",
	})
	assert.Equal(t, expected, snap.Resources[1].Outputs)
}

func TestPlanViolationSecrets(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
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

	violate := func(t *testing.T, showSecrets bool, expected string) {
		ins := property.NewMap(map[string]property.Value{
			"password": property.New("planned-secret").WithSecret(true),
		})
		expectError := false
		programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
			_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
				Inputs: ins,
			})
			if expectError {
				return nil
			} else {
				require.NoError(t, err)
			}
			return nil
		})
		hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

		p := &lt.TestPlan{
			Options: lt.TestUpdateOptions{
				T:     t,
				HostF: hostF,
				UpdateOptions: UpdateOptions{
					GeneratePlan: true,
					Experimental: true,
					ShowSecrets:  showSecrets,
				},
				SkipDisplayTests: true,
			},
		}
		project := p.GetProject()

		plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil)
		require.NoError(t, err)

		expectError = true
		ins = property.NewMap(map[string]property.Value{
			"password": property.New("actual-secret").WithSecret(true),
		})
		p.Options.Plan = plan.Clone()
		validate := ExpectDiagMessage(t, regexp.QuoteMeta(expected))
		_, err = lt.TestOp(Update).RunStep(
			project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, validate, "0")
		require.NoError(t, err)
	}

	t.Run("redacted by default", func(t *testing.T) {
		t.Parallel()
		violate(t, false, "<{%reset%}>resource urn:pulumi:test::test::pkgA:m:typA::resA violates plan: "+
			"properties changed: ++password[<secret>!=<secret>]<{%reset%}>\n")
	})

	t.Run("shown with --show-secrets", func(t *testing.T) {
		t.Parallel()
		violate(t, true, "<{%reset%}>resource urn:pulumi:test::test::pkgA:m:typA::resA violates plan: "+
			`properties changed: ++password["planned-secret"!="actual-secret"]<{%reset%}>`+"\n")
	})
}

func TestUnplannedCreate(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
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

	ins := property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
	})
	createResource := false
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		if createResource {
			_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
				Inputs: ins,
			})
			assert.ErrorContains(t, err, "context canceled")
		}
		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// Create a plan to do nothing
	plan, err := lt.TestOp(Update).PlanStep(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil, "0")
	require.NoError(t, err)

	// Now set the flag for the language runtime to create a resource, and run update with the plan
	createResource = true
	p.Options.Plan = plan.Clone()
	validate := ExpectDiagMessage(t, regexp.QuoteMeta(
		"<{%reset%}>create is not allowed by the plan: no steps were expected for this resource<{%reset%}>\n"))
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, validate, "1")
	require.NoError(t, err)

	// Check nothing was was created
	require.NotNil(t, snap)
	require.Len(t, snap.Resources, 0)
}

func TestUnplannedDelete(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{
						ID:         resource.ID("created-id-" + req.URN.Name()),
						Properties: req.Properties,
						Status:     resource.StatusOK,
					}, nil
				},
				DeleteF: func(context.Context, plugin.DeleteRequest) (plugin.DeleteResponse, error) {
					return plugin.DeleteResponse{}, nil
				},
			}, nil
		}),
	}

	ins := property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
	})
	createAllResources := true
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Inputs: ins,
		})
		require.NoError(t, err)

		if createAllResources {
			_, err = monitor.RegisterResource("pkgA:m:typA", "resB", true, deploytest.ResourceOptions{
				Inputs: ins,
			})
			require.NoError(t, err)
		}

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// Create an initial snapshot that resA and resB exist
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)

	// Create a plan that resA and resB won't change
	plan, err := lt.TestOp(Update).PlanStep(project, p.GetTarget(t, snap), p.Options, p.BackendClient, nil, "2")
	require.NoError(t, err)

	// Now set the flag for the language runtime to not create resB and run an update with
	// the no-op plan, this should block the delete
	createAllResources = false
	p.Options.Plan = plan.Clone()
	validate := ExpectDiagMessage(t, regexp.QuoteMeta(
		"<{%reset%}>delete is not allowed by the plan: this resource is constrained to same<{%reset%}>\n"))
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, validate, "1")
	require.NotNil(t, snap)
	require.NoError(t, err)

	// Check both resources and the provider are still listed in the snapshot
	require.Len(t, snap.Resources, 3)
}

func TestExpectedDelete(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{
						ID:         resource.ID("created-id-" + req.URN.Name()),
						Properties: req.Properties,
						Status:     resource.StatusOK,
					}, nil
				},
				DeleteF: func(context.Context, plugin.DeleteRequest) (plugin.DeleteResponse, error) {
					return plugin.DeleteResponse{}, nil
				},
			}, nil
		}),
	}

	ins := property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
	})
	createAllResources := true
	expectError := false
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Inputs: ins,
		})
		require.NoError(t, err)

		if createAllResources {
			_, err := monitor.RegisterResource("pkgA:m:typA", "resB", true, deploytest.ResourceOptions{
				Inputs: ins,
			})
			if expectError {
				return nil
			} else {
				require.NoError(t, err)
			}
		}

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// Create an initial snapshot that resA and resB exist
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NotNil(t, snap)
	require.NoError(t, err)

	// Create a plan that resA is same and resB is deleted
	createAllResources = false
	plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, snap), p.Options, p.BackendClient, nil)
	require.NotNil(t, plan)
	require.NoError(t, err)

	// Now run but set the runtime to return resA and resB, given we expected resB to be deleted
	// this should be an error
	createAllResources = true
	expectError = true
	p.Options.Plan = plan.Clone()
	validate := ExpectDiagMessage(t, regexp.QuoteMeta(
		"<{%reset%}>resource urn:pulumi:test::test::pkgA:m:typA::resB violates plan: "+
			"resource unexpectedly not deleted<{%reset%}>\n"))
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, validate, "1")
	require.NotNil(t, snap)
	require.NoError(t, err)

	// Check both resources and the provider are still listed in the snapshot
	require.Len(t, snap.Resources, 3)
}

func TestExpectedCreate(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{
						ID:         resource.ID("created-id-" + req.URN.Name()),
						Properties: req.Properties,
						Status:     resource.StatusOK,
					}, nil
				},
			}, nil
		}),
	}

	ins := property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
	})
	createAllResources := false
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Inputs: ins,
		})
		require.NoError(t, err)

		if createAllResources {
			_, err = monitor.RegisterResource("pkgA:m:typA", "resB", true, deploytest.ResourceOptions{
				Inputs: ins,
			})
			require.NoError(t, err)
		}

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// Create an initial snapshot that resA exists
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NotNil(t, snap)
	require.NoError(t, err)

	// Create a plan that resA is same and resB is created
	createAllResources = true
	plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, snap), p.Options, p.BackendClient, nil)
	require.NotNil(t, plan)
	require.NoError(t, err)

	// Now run but set the runtime to return resA, given we expected resB to be created
	// this should be an error
	createAllResources = false
	p.Options.Plan = plan.Clone()
	validate := ExpectDiagMessage(t, regexp.QuoteMeta(
		"<{%reset%}>expected resource operations for "+
			"urn:pulumi:test::test::pkgA:m:typA::resB but none were seen<{%reset%}>\n"))
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, validate, "1")
	require.NotNil(t, snap)
	require.NoError(t, err)

	// Check resA and the provider are still listed in the snapshot
	require.Len(t, snap.Resources, 2)
}

func TestPropertySetChange(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{
						ID:         resource.ID("created-id-" + req.URN.Name()),
						Properties: req.Properties,
						Status:     resource.StatusOK,
					}, nil
				},
			}, nil
		}),
	}

	ins := property.NewMap(map[string]property.Value{
		"foo":  property.New("bar"),
		"frob": property.New("baz"),
	})
	expectError := false
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Inputs: ins,
		})
		if expectError {
			return nil
		} else {
			require.NoError(t, err)
		}

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// Create an initial plan to create resA
	plan, err := lt.TestOp(Update).PlanStep(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil, "0")
	require.NotNil(t, plan)
	require.NoError(t, err)

	// Now change the runtime to not return property "frob", this should error
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
	})
	expectError = true
	p.Options.Plan = plan.Clone()
	validate := ExpectDiagMessage(t, regexp.QuoteMeta(
		"<{%reset%}>resource urn:pulumi:test::test::pkgA:m:typA::resA violates plan: "+
			`properties changed: +-frob["baz"]<{%reset%}>`+"\n"))
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, validate, "1")
	require.NotNil(t, snap)
	require.NoError(t, err)
}

func TestExpectedUnneededCreate(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{
						ID:         resource.ID("created-id-" + req.URN.Name()),
						Properties: req.Properties,
						Status:     resource.StatusOK,
					}, nil
				},
			}, nil
		}),
	}

	ins := property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
	})
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Inputs: ins,
		})
		require.NoError(t, err)

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// Create a plan that resA needs creating
	plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil)
	require.NotNil(t, plan)
	require.NoError(t, err)

	// Create an a snapshot that resA exists
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NotNil(t, snap)
	require.NoError(t, err)

	// Now run again with the plan set but the snapshot that resA already exists
	p.Options.Plan = plan.Clone()
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.NotNil(t, snap)
	require.NoError(t, err)

	// Check resA and the provider are still listed in the snapshot
	require.Len(t, snap.Resources, 2)
}

func TestExpectedUnneededDelete(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{
						ID:         resource.ID("created-id-" + req.URN.Name()),
						Properties: req.Properties,
						Status:     resource.StatusOK,
					}, nil
				},
				DeleteF: func(context.Context, plugin.DeleteRequest) (plugin.DeleteResponse, error) {
					return plugin.DeleteResponse{}, nil
				},
			}, nil
		}),
	}

	ins := property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
	})
	createResource := true
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		if createResource {
			_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
				Inputs: ins,
			})
			require.NoError(t, err)
		}

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// Create an initial snapshot that resA exists
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)

	// Create a plan that resA is deleted
	createResource = false
	plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, snap), p.Options, p.BackendClient, nil)
	require.NoError(t, err)

	// Now run to delete resA
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.NotNil(t, snap)
	require.NoError(t, err)

	// Now run again with the plan set but the snapshot that resA is already deleted
	p.Options.Plan = plan.Clone()
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "2")
	require.NotNil(t, snap)
	require.NoError(t, err)

	// Check the resources are still gone
	require.Len(t, snap.Resources, 0)
}

func TestPlanWithUnneededReplacement(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name                string
		deleteBeforeReplace bool
		changeOutput        bool
		skipConsumer        bool
	}{
		{name: "create-before-delete"},
		{name: "delete-before-create", deleteBeforeReplace: true},
		{name: "replacement-still-required", changeOutput: true},
		{name: "delete-before-create-still-required", deleteBeforeReplace: true, changeOutput: true},
		{name: "create-before-delete-not-targeted", changeOutput: true, skipConsumer: true},
		{name: "delete-before-create-not-targeted", deleteBeforeReplace: true, changeOutput: true, skipConsumer: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			generation := "1"
			loader := deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
				return &deploytest.Provider{
					CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
						outputs := req.Properties
						id := resource.ID(req.Name + "-" + generation)
						if req.Name == "producer" {
							value := property.New("stable")
							if req.Preview {
								value = property.New(property.Computed)
							} else if tt.changeOutput && generation == "2" {
								value = property.New("changed")
							}
							outputs = outputs.Set("value", value)
						}
						if req.Preview {
							id = ""
						}
						return plugin.CreateResponse{ID: id, Properties: outputs, Status: resource.StatusOK}, nil
					},
				}, nil
			})
			programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
				producer, err := monitor.RegisterResource("pkgA:m:typA", "producer", true, deploytest.ResourceOptions{
					Inputs:           property.NewMap(map[string]property.Value{"generation": property.New(generation)}),
					ReplaceOnChanges: []string{"generation"},
				})
				if err != nil {
					return err
				}
				_, err = monitor.RegisterResource("pkgA:m:typA", "consumer", true, deploytest.ResourceOptions{
					Inputs:              property.NewMap(map[string]property.Value{"value": producer.Outputs.Get("value")}),
					PropertyDeps:        map[resource.PropertyKey][]resource.URN{"value": {producer.URN}},
					ReplaceOnChanges:    []string{"value"},
					DeleteBeforeReplace: &tt.deleteBeforeReplace,
				})
				return err
			})
			p := &lt.TestPlan{
				Options: lt.TestUpdateOptions{
					T:                t,
					HostF:            deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loader),
					UpdateOptions:    UpdateOptions{GeneratePlan: true, Experimental: true},
					SkipDisplayTests: true,
				},
			}
			op := lt.TestOp(Update)
			project := p.GetProject()
			snap, err := op.Run(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil)
			require.NoError(t, err)

			generation = "2"
			plan, err := op.Plan(project, p.GetTarget(t, snap), p.Options, p.BackendClient, nil)
			require.NoError(t, err)
			consumerURN := p.NewURN("pkgA:m:typA", "consumer", "")
			require.Contains(t, plan.ResourcePlans, consumerURN)
			assert.Contains(t, plan.ResourcePlans[consumerURN].Ops, deploy.OpReplace)

			p.Options.Plan = plan.Clone()
			if tt.skipConsumer {
				producerURN := p.NewURN("pkgA:m:typA", "producer", "")
				p.Options.Targets = deploy.NewUrnTargetsFromUrns([]resource.URN{producerURN})
			}
			snap, err = op.Run(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil)
			if tt.skipConsumer {
				require.ErrorContains(t, err, "expected resource operations for "+string(consumerURN)+" but none were seen")
				return
			}
			require.NoError(t, err)
			require.NoError(t, snap.VerifyIntegrity())
			require.Len(t, snap.Resources, 3)
			assert.Equal(t, resource.ID("producer-2"), snap.Resources[1].ID)

			wantConsumerID := resource.ID("consumer-1")
			if tt.changeOutput {
				wantConsumerID = "consumer-2"
			}
			assert.Equal(t, consumerURN, snap.Resources[2].URN)
			assert.Equal(t, wantConsumerID, snap.Resources[2].ID)
		})
	}
}

func TestResoucesWithSames(t *testing.T) {
	t.Parallel()

	// This test checks that if between generating a constraint and running the update that if new resources have been
	// added to the stack that the update doesn't change those resources in any way that they don't cause constraint
	// errors.

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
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

	var ins property.Map
	createA := false
	createB := false
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		if createA {
			_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
				Inputs: ins,
			})
			require.NoError(t, err)
		}

		if createB {
			_, err := monitor.RegisterResource("pkgA:m:typA", "resB", true, deploytest.ResourceOptions{
				Inputs: property.NewMap(map[string]property.Value{
					"X": property.New("Y"),
				}),
			})
			require.NoError(t, err)
		}
		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// Generate a plan to create A
	createA = true
	createB = false
	computed := property.New(property.Computed)
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
		"zed": computed,
	})
	plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil)
	require.NoError(t, err)

	// Run an update that creates B
	createA = false
	createB = true
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)

	// Check the resource's state.
	require.Len(t, snap.Resources, 2)

	expected := resource.NewPropertyMapFromMap(map[string]any{
		"X": "Y",
	})
	assert.Equal(t, expected, snap.Resources[1].Outputs)

	// Attempt to run an update with the plan on the stack that creates A and sames B
	createA = true
	createB = true
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
		"zed": property.New(24.0),
	})
	p.Options.Plan = plan.Clone()
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.NoError(t, err)

	// Check the resource's state.
	require.Len(t, snap.Resources, 3)

	expected = resource.NewPropertyMapFromMap(map[string]any{
		"X": "Y",
	})
	assert.Equal(t, expected, snap.Resources[2].Outputs)

	expected = resource.NewPropertyMapFromMap(map[string]any{
		"foo": "bar",
		"zed": 24,
	})
	assert.Equal(t, expected, snap.Resources[1].Outputs)
}

func TestPlannedPreviews(t *testing.T) {
	t.Parallel()

	// This checks that plans work in previews, this is very similar to TestPlannedUpdate except we only do previews

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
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

	var ins property.Map
	expectError := false
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Inputs: ins,
		})
		if expectError {
			return nil
		} else {
			require.NoError(t, err)
		}
		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// Generate a plan.
	computed := property.New(property.Computed)
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
		"baz": property.New(map[string]property.Value{
			"a": property.New(42.0),
			"b": computed,
		}),
		"qux": property.New([]property.Value{
			computed,
			property.New(24.0),
		}),
		"zed": computed,
	})
	plan, err := lt.TestOp(Update).PlanStep(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil, "0")
	require.NoError(t, err)

	// Attempt to run a new preview using the plan, given we've changed the property set this should fail
	expectError = true
	ins = property.NewMap(map[string]property.Value{
		"qux": property.New([]property.Value{
			property.New("alpha"),
			property.New(24.0),
		}),
	})
	p.Options.Plan = plan.Clone()
	validate := ExpectDiagMessage(t, regexp.QuoteMeta(
		"<{%reset%}>resource urn:pulumi:test::test::pkgA:m:typA::resA violates plan: properties changed: "+
			`+-baz[{"a": 42, "b": <unknown>}], +-foo["bar"]<{%reset%}>`+"\n"))
	_, err = lt.TestOp(Update).Plan(project, p.GetTarget(t, nil), p.Options, p.BackendClient, validate)
	require.NoError(t, err)

	// Attempt to run an preview using the plan, such that the property set is now valid
	expectError = false
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
		"baz": property.New(map[string]property.Value{
			"a": property.New(42.0),
			"b": computed,
		}),
		"qux": property.New([]property.Value{
			property.New("beta"),
			property.New(24.0),
		}),
		"zed": property.New("grr"),
	})
	p.Options.Plan = plan.Clone()
	_, err = lt.TestOp(Update).PlanStep(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil, "1")
	require.NoError(t, err)
}

func TestPlannedUpdateChangedStack(t *testing.T) {
	t.Parallel()

	// This tests the case that we run a planned update against a stack that has changed between preview and update

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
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

	var ins property.Map
	expectError := false
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Inputs: ins,
		})
		if expectError {
			return nil
		} else {
			require.NoError(t, err)
		}
		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// Set initial data for foo and zed
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
		"zed": property.New(float64(24)),
	})
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)

	// Generate a plan that we want to change foo
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("baz"),
		"zed": property.New(float64(24)),
	})
	plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, snap), p.Options, p.BackendClient, nil)
	require.NoError(t, err)

	// Change zed in the stack
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
		"zed": property.New(float64(26)),
	})
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.NoError(t, err)

	// Attempt to run an update using the plan but where we haven't updated our program for the change of zed
	expectError = true
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("baz"),
		"zed": property.New(float64(24)),
	})
	p.Options.Plan = plan.Clone()
	validate := ExpectDiagMessage(t, regexp.QuoteMeta(
		"<{%reset%}>resource urn:pulumi:test::test::pkgA:m:typA::resA violates plan: "+
			"properties changed: =~zed[24]<{%reset%}>\n"))
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, validate, "2")
	require.NoError(t, err)

	// Check the resource's state we shouldn't of changed anything because the update failed
	require.Len(t, snap.Resources, 2)

	expected := resource.NewPropertyMapFromMap(map[string]any{
		"foo": "bar",
		"zed": 26,
	})
	assert.Equal(t, expected, snap.Resources[1].Outputs)
}

func TestPlannedOutputChanges(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{
						ID:         resource.ID("created-id-" + req.URN.Name()),
						Properties: req.Properties,
						Status:     resource.StatusOK,
					}, nil
				},
			}, nil
		}),
	}

	outs := property.NewMap(map[string]property.Value{
		"foo":  property.New("bar"),
		"frob": property.New("baz"),
	})
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		resp, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{})
		require.NoError(t, err)

		_ = monitor.RegisterResourceOutputs(resp.URN, outs)

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// Create an initial plan to create resA and the outputs
	plan, err := lt.TestOp(Update).PlanStep(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil, "0")
	require.NotNil(t, plan)
	require.NoError(t, err)

	// Now change the runtime to not return property "frob", this should error
	outs = property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
	})
	p.Options.Plan = plan.Clone()
	validate := ExpectDiagMessage(t, regexp.QuoteMeta(
		"<{%reset%}>resource violates plan: properties changed: "+`+-frob["baz"]<{%reset%}>`+"\n"))
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, validate, "1")
	require.NotNil(t, snap)
	require.NoError(t, err)
}

func TestPlannedInputOutputDifferences(t *testing.T) {
	t.Parallel()

	// This tests that plans are working on the program inputs, not the provider outputs

	createOutputs := property.NewMap(map[string]property.Value{
		"foo":  property.New("bar"),
		"frob": property.New("baz"),
		"baz":  property.New(float64(24)),
	})
	updateOutputs := property.NewMap(map[string]property.Value{
		"foo":  property.New("bar"),
		"frob": property.New("newBazzer"),
		"baz":  property.New(float64(24)),
	})

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{
						ID:         resource.ID("created-id-" + req.URN.Name()),
						Properties: createOutputs,
						Status:     resource.StatusOK,
					}, nil
				},
				UpdateF: func(_ context.Context, req plugin.UpdateRequest) (plugin.UpdateResponse, error) {
					return plugin.UpdateResponse{
						Properties: updateOutputs,
						Status:     resource.StatusOK,
					}, nil
				},
			}, nil
		}),
	}

	inputs := property.NewMap(map[string]property.Value{
		"foo":  property.New("bar"),
		"frob": property.New("baz"),
	})
	expectError := false
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Inputs: inputs,
		})
		if expectError {
			return nil
		} else {
			require.NoError(t, err)
		}

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// Create an initial plan to create resA
	plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil)
	require.NotNil(t, plan)
	require.NoError(t, err)

	// Check we can create resA even though its outputs are different to the planned inputs
	p.Options.Plan = plan.Clone()
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NotNil(t, snap)
	require.NoError(t, err)

	// Make a plan to change resA
	inputs = property.NewMap(map[string]property.Value{
		"foo":  property.New("bar"),
		"frob": property.New("newBazzer"),
	})
	p.Options.Plan = nil
	plan, err = lt.TestOp(Update).Plan(project, p.GetTarget(t, snap), p.Options, p.BackendClient, nil)
	require.NotNil(t, plan)
	require.NoError(t, err)

	// Test the plan fails if we don't pass newBazzer
	expectError = true
	inputs = property.NewMap(map[string]property.Value{
		"foo":  property.New("bar"),
		"frob": property.New("differentBazzer"),
	})
	p.Options.Plan = plan.Clone()
	validate := ExpectDiagMessage(t, regexp.QuoteMeta(
		"<{%reset%}>resource urn:pulumi:test::test::pkgA:m:typA::resA violates plan: "+
			`properties changed: ~~frob["newBazzer"!="differentBazzer"]<{%reset%}>`+"\n"))
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, validate, "1")
	require.NotNil(t, snap)
	require.NoError(t, err)

	// Check the plan succeeds if we do pass newBazzer
	expectError = false
	inputs = property.NewMap(map[string]property.Value{
		"foo":  property.New("bar"),
		"frob": property.New("newBazzer"),
	})
	p.Options.Plan = plan.Clone()
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "2")
	require.NotNil(t, snap)
	require.NoError(t, err)
}

func TestAliasWithPlans(t *testing.T) {
	t.Parallel()

	// This tests that if a resource has an alias the plan for it is still used

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{
						ID:         resource.ID("created-id-" + req.URN.Name()),
						Properties: req.Properties,
						Status:     resource.StatusOK,
					}, nil
				},
			}, nil
		}),
	}

	resourceName := "resA"
	var aliases []resource.URN
	ins := property.NewMap(map[string]property.Value{
		"foo":  property.New("bar"),
		"frob": property.New("baz"),
	})
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:m:typA", resourceName, true, deploytest.ResourceOptions{
			Inputs:    ins,
			AliasURNs: aliases,
		})
		require.NoError(t, err)

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// Create an initial ResA
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NotNil(t, snap)
	require.NoError(t, err)

	// Update the name and alias and make a plan for resA
	resourceName = "newResA"
	aliases = make([]resource.URN, 1)
	aliases[0] = resource.URN("urn:pulumi:test::test::pkgA:m:typA::resA")
	plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil)
	require.NotNil(t, plan)
	require.NoError(t, err)

	// Now try and run with the plan
	p.Options.Plan = plan.Clone()
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.NotNil(t, snap)
	require.NoError(t, err)
}

func TestTargetedPlanWithReparentedResource(t *testing.T) {
	t.Parallel()

	for _, targetChild := range []bool{false, true} {
		t.Run(map[bool]string{false: "untargeted", true: "targeted"}[targetChild], func(t *testing.T) {
			t.Parallel()

			p := &lt.TestPlan{}
			childURN := p.NewURN("pkgA:m:typA", "build", "")
			parentURN := p.NewURN("pkgA:m:typA", "prepare", "")
			newChildURN := p.NewURN("pkgA:m:typA", "build", parentURN)
			reparent := false
			programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
				parent, err := monitor.RegisterResource("pkgA:m:typA", "prepare", true)
				if err != nil {
					return err
				}
				opts := deploytest.ResourceOptions{Dependencies: []resource.URN{parent.URN}}
				if reparent {
					opts.Parent = parent.URN
					opts.AliasURNs = []resource.URN{childURN}
				}
				child, err := monitor.RegisterResource("pkgA:m:typA", "build", true, opts)
				if err != nil {
					return err
				}
				_, err = monitor.RegisterResource("pkgA:m:typA", "publish", true, deploytest.ResourceOptions{
					Dependencies: []resource.URN{child.URN},
				})
				return err
			})
			loader := deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
				return &deploytest.Provider{
					CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
						return plugin.CreateResponse{
							ID:         resource.ID(req.URN.Name()),
							Properties: req.Properties,
							Status:     resource.StatusOK,
						}, nil
					},
				}, nil
			})
			p.Options = lt.TestUpdateOptions{
				T:                t,
				HostF:            deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loader),
				UpdateOptions:    UpdateOptions{GeneratePlan: true, Experimental: true},
				SkipDisplayTests: true,
			}
			project := p.GetProject()
			op := lt.TestOp(Update)
			snap, err := op.Run(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil)
			require.NoError(t, err)

			reparent = true
			targets := []resource.URN{p.NewURN("pkgA:m:typA", "publish", "")}
			if targetChild {
				targets = append(targets, newChildURN)
			}
			p.Options.Targets = deploy.NewUrnTargetsFromUrns(targets)
			plan, err := op.Plan(project, p.GetTarget(t, snap), p.Options, p.BackendClient, nil)
			require.NoError(t, err)
			require.NotNil(t, plan)
			require.Contains(t, plan.ResourcePlans, newChildURN)
			assert.Equal(t, []display.StepOp{deploy.OpSame}, plan.ResourcePlans[newChildURN].Ops)

			p.Options.Plan = plan.Clone()
			updated, err := op.Run(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil)
			require.NoError(t, err)
			require.NoError(t, updated.VerifyIntegrity())
			require.Len(t, updated.Resources, len(snap.Resources))
			for _, res := range updated.Resources {
				if res.URN.Name() == "build" {
					if targetChild {
						assert.Equal(t, newChildURN, res.URN)
						assert.Equal(t, parentURN, res.Parent)
					} else {
						assert.Equal(t, childURN, res.URN)
						assert.Empty(t, res.Parent)
					}
				}
			}
		})
	}
}

func TestTargetedPlanWithPendingReplacement(t *testing.T) {
	t.Parallel()

	p := &lt.TestPlan{}
	parentURN := p.NewURN("pkgA:m:typA", "parent", "")
	childURN := p.NewURN("pkgA:m:typB", "child", parentURN)

	parent := &pkgresource.State{
		Type:               "pkgA:m:typA",
		URN:                parentURN,
		PendingReplacement: true,
	}
	child := &pkgresource.State{
		Type:   "pkgA:m:typB",
		URN:    childURN,
		Parent: parentURN,
	}
	deletedParent := parent.Copy()
	deletedParent.PendingReplacement = false
	deletedParent.Delete = true
	snap := &deploy.Snapshot{Resources: []*pkgresource.State{parent, child, deletedParent}}
	require.NoError(t, snap.VerifyIntegrity())

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		outer, err := monitor.RegisterResource("pkgA:m:typA", "outer", false)
		if err != nil {
			return err
		}
		_, err = monitor.RegisterResource("pkgA:m:typA", "parent", false, deploytest.ResourceOptions{
			Parent: outer.URN,
		})
		if err != nil {
			return err
		}
		_, err = monitor.RegisterResource("pkgA:m:typB", "child", false, deploytest.ResourceOptions{
			AliasURNs: []resource.URN{childURN},
		})
		return err
	})
	p.Options = lt.TestUpdateOptions{
		T:     t,
		HostF: deploytest.NewPluginHostF(nil, nil, programF, nil, nil),
		UpdateOptions: UpdateOptions{
			GeneratePlan: true,
			Experimental: true,
			Targets:      deploy.NewUrnTargetsFromUrns([]resource.URN{parentURN, childURN}),
		},
		SkipDisplayTests: true,
	}

	project := p.GetProject()
	op := lt.TestOp(Update)
	plan, err := op.Plan(project, p.GetTarget(t, snap), p.Options, p.BackendClient, nil)
	require.NoError(t, err)
	require.NotNil(t, plan)
	require.Contains(t, plan.ResourcePlans, parentURN)
	assert.Equal(t, []display.StepOp{deploy.OpSame, deploy.OpDeleteReplaced}, plan.ResourcePlans[parentURN].Ops)

	p.Options.Plan = plan.Clone()
	updated, err := op.Run(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil)
	require.NoError(t, err)
	require.NoError(t, updated.VerifyIntegrity())
}

func TestComputedCanBeDropped(t *testing.T) {
	t.Parallel()

	// This tests that values that show as <computed> in the plan can be dropped in the update (because they may of
	// resolved to undefined). We're testing both RegisterResource and RegisterResourceOutputs here.

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{
						ID:         resource.ID("created-id-" + req.URN.Name()),
						Properties: req.Properties,
						Status:     resource.StatusOK,
					}, nil
				},
			}, nil
		}),
	}

	var resourceInputs property.Map
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		resp, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{})
		require.NoError(t, err)

		_, err = monitor.RegisterResource("pkgA:m:typA", "resB", true, deploytest.ResourceOptions{
			Inputs: resourceInputs,
		})
		require.NoError(t, err)

		// We're using the same property set on purpose, this is not a test bug
		err = monitor.RegisterResourceOutputs(resp.URN, resourceInputs)
		require.NoError(t, err)

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// The three property sets we'll use in this test
	computed := property.New(property.Computed)
	computedPropertySet := property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
		"baz": property.New(map[string]property.Value{
			"a": property.New(42.0),
			"b": computed,
		}),
		"qux": property.New([]property.Value{
			computed,
			property.New(24.0),
		}),
		"zed": computed,
	})
	fullPropertySet := property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
		"baz": property.New(map[string]property.Value{
			"a": property.New(42.0),
			"b": property.New("alpha"),
		}),
		"qux": property.New([]property.Value{
			property.New("beta"),
			property.New(24.0),
		}),
		"zed": property.New("grr"),
	})
	partialPropertySet := property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
		"baz": property.New(map[string]property.Value{
			"a": property.New(42.0),
		}),
		"qux": property.New([]property.Value{
			// Computed values that resolve to undef don't get dropped from arrays, they just become null.
			property.New(property.Null),
			property.New(24.0),
		}),
	})

	// Generate a plan.
	resourceInputs = computedPropertySet
	plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil)
	require.NoError(t, err)

	// Attempt to run an update using the plan with all computed values removed
	resourceInputs = partialPropertySet
	p.Options.Plan = plan.Clone()
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)

	// Check the resource's state.
	require.Len(t, snap.Resources, 3)

	assert.Equal(t, partialPropertySet, resource.FromResourcePropertyMap(snap.Resources[1].Outputs))
	assert.Equal(t, partialPropertySet, resource.FromResourcePropertyMap(snap.Resources[2].Outputs))

	// Now run an update to set the values of the computed properties...
	resourceInputs = fullPropertySet
	p.Options.Plan = nil
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.NoError(t, err)

	// Check the resource's state.
	require.Len(t, snap.Resources, 3)

	assert.Equal(t, fullPropertySet, resource.FromResourcePropertyMap(snap.Resources[1].Outputs))
	assert.Equal(t, fullPropertySet, resource.FromResourcePropertyMap(snap.Resources[2].Outputs))

	// ...and then build a new plan where they're computed updates (vs above where its computed creates)
	resourceInputs = computedPropertySet
	plan, err = lt.TestOp(Update).Plan(project, p.GetTarget(t, snap), p.Options, p.BackendClient, nil)
	require.NoError(t, err)

	// Now run the an update with the plan and check the update is allowed to remove these properties
	resourceInputs = partialPropertySet
	p.Options.Plan = plan.Clone()
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "2")
	require.NoError(t, err)

	// Check the resource's state.
	require.Len(t, snap.Resources, 3)

	assert.Equal(t, partialPropertySet, resource.FromResourcePropertyMap(snap.Resources[1].Outputs))
	assert.Equal(t, partialPropertySet, resource.FromResourcePropertyMap(snap.Resources[2].Outputs))
}

func TestPlannedUpdateWithNondeterministicCheck(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{
						ID:         resource.ID("created-id-" + req.URN.Name()),
						Properties: req.Properties,
						Status:     resource.StatusOK,
					}, nil
				},
				CheckF: func(
					_ context.Context,
					req plugin.CheckRequest,
				) (plugin.CheckResponse, error) {
					// If we have name use it, else use olds name, else make one up
					if _, has := req.NewInputs.GetOk("name"); has {
						return plugin.CheckResponse{Properties: req.NewInputs}, nil
					}
					if name, has := req.OldInputs.GetOk("name"); has {
						return plugin.CheckResponse{Properties: req.NewInputs.Set("name", name)}, nil
					}

					name, err := resource.NewUniqueHex(req.URN.Name(), 8, 512)
					require.NoError(t, err)

					return plugin.CheckResponse{Properties: req.NewInputs.Set("name", property.New(name))}, nil
				},
			}, nil
		}),
	}

	var ins property.Map
	expectError := false
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		resp, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Inputs: ins,
		})

		if err == nil {
			_, err := monitor.RegisterResource("pkgA:m:typA", "resB", true, deploytest.ResourceOptions{
				Inputs: property.NewMap(map[string]property.Value{
					"other": property.New(resp.Outputs.Get("name").AsString()),
				}),
			})
			if expectError {
				return nil
			} else {
				require.NoError(t, err)
			}
		}

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// Generate a plan.
	computed := property.New(property.Computed)
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
		"zed": computed,
	})
	plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil)
	require.NoError(t, err)

	// Attempt to run an update using the plan.
	// This should fail because of the non-determinism
	expectError = true
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
		"zed": property.New("baz"),
	})
	p.Options.Plan = plan.Clone()

	validate := ExpectDiagMessage(t,
		"<{%reset%}>resource urn:pulumi:test::test::pkgA:m:typA::resA violates plan: "+
			"properties changed: \\+\\+name\\[\"res[\\d\\w]{9}\"!=\"res[\\d\\w]{9}\"\\]<{%reset%}>\\n")
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, validate, "4")
	require.NoError(t, err)

	// Check the resource's state.
	require.Len(t, snap.Resources, 1)
}

func TestPlannedUpdateWithCheckFailure(t *testing.T) {
	// Regression test for https://github.com/pulumi/pulumi/issues/9247

	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{
						ID:         "created-id",
						Properties: req.Properties,
						Status:     resource.StatusOK,
					}, nil
				},
				CheckF: func(
					_ context.Context,
					req plugin.CheckRequest,
				) (plugin.CheckResponse, error) {
					if req.NewInputs.Get("foo").AsString() == "bad" {
						return plugin.CheckResponse{
							Failures: []plugin.CheckFailure{{
								Property: resource.PropertyKey("foo"),
								Reason:   "Bad foo",
							}},
						}, nil
					}
					return plugin.CheckResponse{Properties: req.NewInputs}, nil
				},
			}, nil
		}),
	}

	var ins property.Map
	expectError := false
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Inputs: ins,
		})
		if expectError {
			return nil
		} else {
			require.NoError(t, err)
		}
		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// Generate a plan with bad inputs
	expectError = true
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("bad"),
	})
	validate := ExpectDiagMessage(t, regexp.QuoteMeta(
		"<{%reset%}>pkgA:m:typA resource 'resA': property foo value {bad} has a problem: Bad foo<{%reset%}>\n"))
	plan, err := lt.TestOp(Update).PlanStep(project, p.GetTarget(t, nil), p.Options, p.BackendClient, validate, "0")
	assert.Nil(t, plan)
	require.NoError(t, err)

	// Generate a plan with good inputs
	expectError = false
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("good"),
	})
	plan, err = lt.TestOp(Update).PlanStep(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil, "1")
	require.NotNil(t, plan)
	assert.Contains(t, plan.ResourcePlans, resource.URN("urn:pulumi:test::test::pkgA:m:typA::resA"))
	require.NoError(t, err)

	// Try and run against the plan with inputs that will fail Check
	expectError = true
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("bad"),
	})
	p.Options.Plan = plan.Clone()
	validate = ExpectDiagMessage(t, regexp.QuoteMeta(
		"<{%reset%}>pkgA:m:typA resource 'resA': property foo value {bad} has a problem: Bad foo<{%reset%}>\n"))
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, validate, "2")
	require.NoError(t, err)
	require.NotNil(t, snap)

	// Check the resource's state.
	require.Len(t, snap.Resources, 1)
}

func TestPluginsAreDownloaded(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}),
	}

	semver10 := semver.MustParse("1.0.0")

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{})
		require.NoError(t, err)
		return nil
	},
		workspace.PackageDescriptor{PluginDescriptor: workspace.PluginDescriptor{Name: "pkgA"}},
		workspace.PackageDescriptor{PluginDescriptor: workspace.PluginDescriptor{Name: "pkgB", Version: &semver10}})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil)
	require.NotNil(t, plan)
	assert.Contains(t, plan.ResourcePlans, resource.URN("urn:pulumi:test::test::pkgA:m:typA::resA"))
	require.NoError(t, err)
}

func TestProviderDeterministicPreview(t *testing.T) {
	t.Parallel()

	var generatedName property.Value

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CheckF: func(
					_ context.Context,
					req plugin.CheckRequest,
				) (plugin.CheckResponse, error) {
					// make a deterministic autoname
					if _, has := req.NewInputs.GetOk("name"); !has {
						var nameValue property.Value
						if name, has := req.OldInputs.GetOk("name"); has {
							nameValue = name
						} else {
							name, err := resource.NewUniqueName(req.RandomSeed, req.URN.Name(), -1, -1, nil)
							require.NoError(t, err)
							generatedName = property.New(name)
							nameValue = generatedName
						}
						return plugin.CheckResponse{Properties: req.NewInputs.Set("name", nameValue)}, nil
					}

					return plugin.CheckResponse{Properties: req.NewInputs}, nil
				},
				DiffF: func(_ context.Context, req plugin.DiffRequest) (plugin.DiffResult, error) {
					if !req.OldOutputs.Get("foo").Equals(req.NewInputs.Get("foo")) {
						// If foo changes do a replace, we use this to check we get a new name
						return plugin.DiffResult{
							Changes:     plugin.DiffSome,
							ReplaceKeys: []resource.PropertyKey{"foo"},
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
		}, deploytest.WithoutGrpc),
	}

	ins := property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
	})

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Inputs: ins,
		})
		require.NoError(t, err)
		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}

	project := p.GetProject()

	// Run a preview, this should want to create resA with a given name
	plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil)
	require.NoError(t, err)
	assert.True(t, generatedName.IsString())
	assert.NotEqual(t, "", generatedName.AsString())
	expectedName := resource.ToResourcePropertyValue(generatedName)

	// Run an update, we should get the same name as we saw in preview
	p.Options.Plan = plan
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.NotNil(t, snap)
	require.Len(t, snap.Resources, 2)
	assert.Equal(t, expectedName, snap.Resources[1].Inputs["name"])
	assert.Equal(t, expectedName, snap.Resources[1].Outputs["name"])

	// Run a new update which will cause a replace and check we get a new name
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("baz"),
	})
	p.Options.Plan = nil
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.NoError(t, err)
	require.NotNil(t, snap)
	require.Len(t, snap.Resources, 2)
	assert.NotEqual(t, expectedName, snap.Resources[1].Inputs["name"])
	assert.NotEqual(t, expectedName, snap.Resources[1].Outputs["name"])
}

func TestPlannedUpdateWithDependentDelete(t *testing.T) {
	t.Parallel()

	var diffResult *plugin.DiffResult

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{
						ID:         resource.ID("created-id-" + req.URN.Name()),
						Properties: req.Properties,
						Status:     resource.StatusOK,
					}, nil
				},
				CheckF: func(
					_ context.Context,
					req plugin.CheckRequest,
				) (plugin.CheckResponse, error) {
					return plugin.CheckResponse{Properties: req.NewInputs}, nil
				},
				DiffF: func(_ context.Context, req plugin.DiffRequest) (plugin.DiffResult, error) {
					if strings.Contains(string(req.URN), "resA") || strings.Contains(string(req.URN), "resB") {
						require.NotNil(t, diffResult, "Diff was called but diffResult wasn't set")
						return *diffResult, nil
					}
					return plugin.DiffResult{}, nil
				},
			}, nil
		}),
	}

	var ins property.Map
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		respA, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Inputs: ins,
		})
		require.NoError(t, err)

		_, err = monitor.RegisterResource("pkgA:m:typB", "resB", true, deploytest.ResourceOptions{
			Inputs:       respA.Outputs,
			Dependencies: []resource.URN{respA.URN},
		})
		require.NoError(t, err)

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{T: t, HostF: hostF, UpdateOptions: UpdateOptions{GeneratePlan: true}},
	}

	project := p.GetProject()

	// Create an initial ResA and resB
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
		"zed": property.New("baz"),
	})
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NotNil(t, snap)
	require.NoError(t, err)

	// Update the input and mark it as a replace, check that both A and B are marked as replacements
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("frob"),
		"zed": property.New("baz"),
	})
	diffResult = &plugin.DiffResult{
		Changes:     plugin.DiffSome,
		ReplaceKeys: []resource.PropertyKey{"foo"},
		StableKeys:  []resource.PropertyKey{"zed"},
		DetailedDiff: map[string]plugin.PropertyDiff{
			"foo": {
				Kind:      plugin.DiffUpdateReplace,
				InputDiff: true,
			},
		},
		DeleteBeforeReplace: true,
	}
	plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, snap), p.Options, p.BackendClient, nil)
	require.NotNil(t, plan)
	require.NoError(t, err)

	require.Len(t, plan.ResourcePlans["urn:pulumi:test::test::pkgA:m:typA::resA"].Ops, 3)
	require.Len(t, plan.ResourcePlans["urn:pulumi:test::test::pkgA:m:typB::resB"].Ops, 3)

	// Now try and run with the plan
	p.Options.Plan = plan.Clone()
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.NotNil(t, snap)
	require.NoError(t, err)
}

// TestResourcesTargeted checks that a plan created with targets specified captures only those targets and
// default providers. It checks that trying to construct a new resource that was not targeted in the plan
// fails and that the update with the same --targets specified is compatible with the plan (roundtripped).
func TestResourcesTargeted(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}),
	}

	expectError := false
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Inputs: property.NewMap(map[string]property.Value{
				"foo": property.New("bar"),
			}),
		})
		if expectError {
			return nil
		} else {
			require.NoError(t, err)
		}

		_, _ = monitor.RegisterResource("pkgA:m:typA", "resB", true, deploytest.ResourceOptions{
			Inputs: property.NewMap(map[string]property.Value{
				"foo": property.New("bar"),
			}),
		})

		return nil
	})

	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{}

	project := p.GetProject()

	// Create the update plan with only targeted resources.
	plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, nil), lt.TestUpdateOptions{
		T:     t,
		HostF: hostF,
		UpdateOptions: UpdateOptions{
			Experimental: true,
			GeneratePlan: true,
			Targets: deploy.NewUrnTargets([]string{
				"urn:pulumi:test::test::pkgA:m:typA::resB",
			}),
		},
	}, p.BackendClient, nil)
	require.NoError(t, err)
	require.NotNil(t, plan)

	// Check that running an update with everything targeted fails due to our plan being constrained
	// to the resource.
	expectError = true
	_, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), lt.TestUpdateOptions{
		T:     t,
		HostF: hostF,
		UpdateOptions: UpdateOptions{
			// Clone the plan as the plan will be mutated by the engine and useless in future runs.
			Plan:         plan.Clone(),
			Experimental: true,
		},
	}, false, p.BackendClient, nil, "0")
	assert.Error(t, err) //nolint:forbidigo // pre-existing

	// Check that running an update with the same Targets as the Plan succeeds.
	expectError = false
	_, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), lt.TestUpdateOptions{
		T:     t,
		HostF: hostF,
		UpdateOptions: UpdateOptions{
			// Clone the plan as the plan will be mutated by the engine and useless in future runs.
			Plan:         plan.Clone(),
			Experimental: true,
			Targets: deploy.NewUrnTargets([]string{
				"urn:pulumi:test::test::pkgA:m:typA::resB",
			}),
		},
	}, false, p.BackendClient, nil, "1")
	require.NoError(t, err)
}

// This test checks that registering resource outputs does not fail for the root stack resource when it
// is not specified by the update targets.
func TestStackOutputsWithTargetedPlan(t *testing.T) {
	t.Parallel()

	p := &lt.TestPlan{}

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		resp, err := monitor.RegisterResource("pulumi:pulumi:Stack", "test-test", false)
		require.NoError(t, err)

		_, err = monitor.RegisterResource("pkgA:m:typA", "resA", true)

		require.NoError(t, err)

		err = monitor.RegisterResourceOutputs(resp.URN, property.NewMap(map[string]property.Value{
			"foo": property.New("bar"),
		}))

		require.NoError(t, err)

		return nil
	})

	p.Options.HostF = deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	project := p.GetProject()

	// Create the update plan without targeting the root stack.
	plan, err := lt.TestOp(Update).PlanStep(project, p.GetTarget(t, nil), lt.TestUpdateOptions{
		T:     t,
		HostF: p.Options.HostF,
		UpdateOptions: UpdateOptions{
			Experimental: true,
			GeneratePlan: true,
			Targets: deploy.NewUrnTargetsFromUrns([]resource.URN{
				resource.URN("urn:pulumi:test::test::pkgA:m:typA::resA"),
			}),
		},
	}, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.NotNil(t, plan)

	// Check that update succeeds despite the root stack not being targeted.
	_, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), lt.TestUpdateOptions{
		T:     t,
		HostF: p.Options.HostF,
		UpdateOptions: UpdateOptions{
			GeneratePlan: true,
			Experimental: true,
			Targets: deploy.NewUrnTargetsFromUrns([]resource.URN{
				resource.URN("urn:pulumi:test::test::pkgA:m:typA::resA"),
			}),
		},
	}, false, p.BackendClient, nil, "1")
	require.NoError(t, err)
}

// TestPlannedUpdateStackOutputViolationIsReported checks that a plan violation found while finalizing the stack
// outputs is reported as an error diagnostic rather than failing the update silently.
func TestPlannedUpdateStackOutputViolationIsReported(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}),
	}

	outputValue := "foo"
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		stack, err := monitor.RegisterResource("pulumi:pulumi:Stack", "test-test", false)
		require.NoError(t, err)

		_, err = monitor.RegisterResource("pkgA:m:typA", "resA", true)
		require.NoError(t, err)

		err = monitor.RegisterResourceOutputs(stack.URN, property.NewMap(map[string]property.Value{
			"out": property.New(outputValue),
		}))
		require.NoError(t, err)
		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}
	project := p.GetProject()

	plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil)
	require.NoError(t, err)

	// Change the stack output so that it no longer matches the plan.
	outputValue = "bar"
	p.Options.Plan = plan.Clone()
	validate := func(
		project workspace.Project, target deploy.Target, entries JournalEntries, events []Event, err error,
	) error {
		sawViolation := false
		for _, e := range events {
			if e.Type == DiagEvent {
				payload := e.Payload().(DiagEventPayload)
				if payload.Severity == "error" && strings.Contains(payload.Message, "resource violates plan") {
					sawViolation = true
				}
			}
		}
		assert.True(t, sawViolation, "expected the stack output plan violation to be reported")
		return err
	}
	_, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, validate, "0")
	require.ErrorContains(t, err, `resource violates plan: properties changed: ++out["foo"!="bar"]`)
}

// TestPlannedUpdateWithInternalKeys ensures that internal property keys (those starting with "__", such as "__defaults"
// that providers inject during Check) are not treated as plan constraints. Differences in these internal keys between
// preview and update must not raise plan violations.
func TestPlannedUpdateWithInternalKeys(t *testing.T) {
	t.Parallel()

	var defaultsValue property.Value
	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CheckF: func(_ context.Context, req plugin.CheckRequest) (plugin.CheckResponse, error) {
					return plugin.CheckResponse{Properties: req.NewInputs.Set("__defaults", defaultsValue)}, nil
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

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Inputs: property.NewMap(map[string]property.Value{"foo": property.New("bar")}),
		})
		require.NoError(t, err)
		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			HostF:         hostF,
			UpdateOptions: UpdateOptions{GeneratePlan: true, Experimental: true},
		},
	}
	project := p.GetProject()

	// Generate a plan with one shape of __defaults.
	defaultsValue = property.New([]property.Value{property.New("a")})
	plan, err := lt.TestOp(Update).Plan(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil)
	require.NoError(t, err)

	// The __defaults key must not appear anywhere in the resource plan's InputDiff.
	resURN := resource.URN("urn:pulumi:test::test::pkgA:m:typA::resA")
	resPlan, ok := plan.ResourcePlans[resURN]
	require.True(t, ok, "expected a plan entry for %s", resURN)
	_, hasAdd := resPlan.Goal.InputDiff.Adds.GetOk("__defaults")
	require.False(t, hasAdd)
	_, hasUpdate := resPlan.Goal.InputDiff.Updates.GetOk("__defaults")
	require.False(t, hasUpdate)
	require.NotContains(t, resPlan.Goal.InputDiff.Deletes, "__defaults")

	// Run the update with a different __defaults value. This must not be considered a plan
	// violation because internal ("__"-prefixed) keys should be ignored by plan checks.
	defaultsValue = property.New([]property.Value{property.New("b")})
	p.Options.Plan = plan.Clone()
	snap, err := lt.TestOp(Update).RunStep(
		project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.Len(t, snap.Resources, 2)
}
