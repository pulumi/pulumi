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

package lifecycletest

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"

	"github.com/blang/semver"
	mapset "github.com/deckarep/golang-set/v2"
	. "github.com/pulumi/pulumi/pkg/v3/engine"
	lt "github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/framework"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/deploytest"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/urn"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/pulumi/pulumi/sdk/v3/go/propertyrpc"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDestroyContinueOnError(t *testing.T) {
	t.Parallel()
	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				DeleteF: func(context.Context, plugin.DeleteRequest) (plugin.DeleteResponse, error) {
					return plugin.DeleteResponse{}, errors.New("intentionally failed delete")
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	createResource := true

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		if createResource {
			resp, err := monitor.RegisterResource("pkgA:m:typA", "unrelated1", true, deploytest.ResourceOptions{})
			require.NoError(t, err)
			_, err = monitor.RegisterResource("pkgA:m:typA", "unrelated2", true, deploytest.ResourceOptions{
				Dependencies: []resource.URN{resp.URN},
			})
			require.NoError(t, err)

			resp, err = monitor.RegisterResource("pkgA:m:typA", "dependency", true, deploytest.ResourceOptions{})
			require.NoError(t, err)

			_, err = monitor.RegisterResource("pkgB:m:typB", "failing", true, deploytest.ResourceOptions{
				Dependencies: []resource.URN{resp.URN},
			})
			require.NoError(t, err)

			_, err = monitor.RegisterResource("pkgA:m:typA", "anotherUnrelatedRes", true, deploytest.ResourceOptions{})
			require.NoError(t, err)
		}

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t,
			// Skip display tests because different ordering makes the colouring different.
			SkipDisplayTests: true,
			UpdateOptions: UpdateOptions{
				ContinueOnError: true,
			},
			HostF: hostF,
		},
	}

	project := p.GetProject()

	// Run an update to create the resource
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.NotNil(t, snap)
	require.Len(t, snap.Resources, 7) // We expect 5 resources + 2 providers

	createResource = false
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	assert.ErrorContains(t, err, "intentionally failed delete")
	require.NotNil(t, snap)
	require.Len(t, snap.Resources, 4) // We expect 2 resources + 2 providers
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pulumi:providers:pkgA::default"), snap.Resources[0].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pkgA:m:typA::dependency"), snap.Resources[1].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pulumi:providers:pkgB::default"), snap.Resources[2].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pkgB:m:typB::failing"), snap.Resources[3].URN)
}

func TestUpContinueOnErrorCreate(t *testing.T) {
	t.Parallel()

	// createFGenerator generates a create function that returns a different parameters on each call.
	// This generator supports creating up to 3 resources and allows us to test all the different code paths within
	// the create step's Apply method, which was overlooked and caused https://github.com/pulumi/pulumi/issues/16373.
	createFGenerator := func() func(context.Context, plugin.CreateRequest) (plugin.CreateResponse, error) {
		counter := 0
		return func(context.Context, plugin.CreateRequest) (plugin.CreateResponse, error) {
			counter++

			switch counter {
			case 1:
				// Return a non-StatusPartialFailure status.
				return plugin.CreateResponse{}, errors.New("intentionally failed create")
			case 2:
				// Return a StatusPartialFailure status with an empty ID.
				return plugin.CreateResponse{Status: resource.StatusPartialFailure}, errors.New("intentionally failed create")
			default:
				// Return a StatusPartialFailure status with a non-empty ID.
				return plugin.CreateResponse{
					ID:     "fakeid",
					Status: resource.StatusPartialFailure,
				}, errors.New("intentionally failed create")
			}
		}
	}
	createF := createFGenerator()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: createF,
			}, nil
		}, deploytest.WithoutGrpc),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		failingResp, err := monitor.RegisterResource("pkgB:m:typB", "failing", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_FAIL, failingResp.Result)

		failingResp2, err := monitor.RegisterResource("pkgB:m:typB", "failing2", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_FAIL, failingResp2.Result)

		failingResp3, err := monitor.RegisterResource("pkgB:m:typB", "failing3", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_FAIL, failingResp3.Result)

		respIndependent1, err := monitor.RegisterResource(
			"pkgA:m:typA", "independent1", true, deploytest.ResourceOptions{SupportsResultReporting: true})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_SUCCESS, respIndependent1.Result)

		respIndependent2, err := monitor.RegisterResource(
			"pkgA:m:typA", "independent2", true, deploytest.ResourceOptions{
				SupportsResultReporting: true,
				Dependencies:            []resource.URN{respIndependent1.URN},
			})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_SUCCESS, respIndependent2.Result)

		respIndependent3, err := monitor.RegisterResource("pkgA:m:typA", "independent3", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Dependencies:            []resource.URN{respIndependent2.URN},
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_SUCCESS, respIndependent3.Result)

		respDepOnFailing, err := monitor.RegisterResource(
			"pkgA:m:typA", "dependentOnFailing", true, deploytest.ResourceOptions{
				SupportsResultReporting: true,
				Dependencies:            []resource.URN{failingResp.URN},
			})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_SUCCESS, respDepOnFailing.Result)

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t,
			UpdateOptions: UpdateOptions{
				ContinueOnError: true,
			},
			HostF: hostF,
		},
	}

	project := p.GetProject()

	// Run an update to create the resource
	snap, err := lt.TestOp(Update).Run(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil)
	require.ErrorContains(t, err, "intentionally failed create")
	require.NotNil(t, snap)

	expectedURNs := []string{
		"urn:pulumi:test::test::pulumi:providers:pkgB::default",
		"urn:pulumi:test::test::pulumi:providers:pkgA::default",
		"urn:pulumi:test::test::pkgA:m:typA::independent1",
		"urn:pulumi:test::test::pkgA:m:typA::independent2",
		"urn:pulumi:test::test::pkgA:m:typA::independent3",
		"urn:pulumi:test::test::pkgB:m:typB::failing3",
	}

	// failing2 was created with a partial failure and no ID, so it is not committed to the snapshot.
	// It stays a pending create operation for `pulumi refresh` to resolve.
	assert.Equal(t, len(expectedURNs), len(snap.Resources))
	require.Len(t, snap.PendingOperations, 1)
	assert.Equal(t, "urn:pulumi:test::test::pkgB:m:typB::failing2", string(snap.PendingOperations[0].Resource.URN))
	assert.Equal(t, pkgresource.OperationTypeCreating, snap.PendingOperations[0].Type)

	for _, urn := range expectedURNs {
		// Ensure that the expected URN is present in the snapshot.
		found := slices.ContainsFunc(snap.Resources, func(rs *pkgresource.State) bool {
			return rs.URN == resource.URN(urn)
		})
		assert.True(t, found, "Expected URN %s not found in snapshot", urn)
	}
}

func TestUpContinueOnErrorUpdate(t *testing.T) {
	t.Parallel()

	// statusGenerator generates a status that is OK on the first call and PartialFailure
	// on the second call. This is so we can test when UpdateF returns different statuses,
	// while using the same provider. This allows us to test all the different code paths
	// the step's Apply method, which was overlooked
	// and caused https://github.com/pulumi/pulumi/issues/16373.
	statusGenerator := func() func() resource.Status {
		counter := 0
		return func() resource.Status {
			counter++
			if counter == 1 {
				return resource.StatusOK
			}
			return resource.StatusPartialFailure
		}
	}
	status := statusGenerator()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				UpdateF: func(context.Context, plugin.UpdateRequest) (plugin.UpdateResponse, error) {
					return plugin.UpdateResponse{Status: status()}, errors.New("intentionally failed update")
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	ins := property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
	})

	// update as opposed to create for the failing resource
	update := false

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		resp, err := monitor.RegisterResource("pkgB:m:typB", "failing", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Inputs:                  ins,
		})
		require.NoError(t, err)
		if update {
			assert.Equal(t, pulumirpc.Result_FAIL, resp.Result)
		} else {
			// On creation we expect to succeed
			assert.Equal(t, pulumirpc.Result_SUCCESS, resp.Result)
		}

		resp2, err := monitor.RegisterResource("pkgB:m:typB", "failing2", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Inputs:                  ins,
		})
		require.NoError(t, err)
		if update {
			assert.Equal(t, pulumirpc.Result_FAIL, resp2.Result)
		} else {
			// On creation we expect to succeed
			assert.Equal(t, pulumirpc.Result_SUCCESS, resp2.Result)
		}

		if update {
			respIndependent1, err := monitor.RegisterResource(
				"pkgA:m:typA", "independent1", true, deploytest.ResourceOptions{
					SupportsResultReporting: true,
				})
			require.NoError(t, err)
			assert.Equal(t, pulumirpc.Result_SUCCESS, respIndependent1.Result)

			respIndependent2, err := monitor.RegisterResource(
				"pkgA:m:typA", "independent2", true, deploytest.ResourceOptions{
					SupportsResultReporting: true,
					Dependencies:            []resource.URN{respIndependent1.URN},
				})
			require.NoError(t, err)
			assert.Equal(t, pulumirpc.Result_SUCCESS, respIndependent2.Result)

			respIndependent3, err := monitor.RegisterResource("pkgA:m:typA", "independent3", true, deploytest.ResourceOptions{
				SupportsResultReporting: true,
				Dependencies:            []resource.URN{respIndependent2.URN},
			})
			require.NoError(t, err)
			assert.Equal(t, pulumirpc.Result_SUCCESS, respIndependent3.Result)
		}

		return nil
	})

	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t,
			UpdateOptions: UpdateOptions{
				ContinueOnError: true,
			},
			HostF: hostF,
		},
	}

	project := p.GetProject()

	// Run an update to create the resource
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.NotNil(t, snap)
	require.Len(t, snap.Resources, 3) // 2 resources + 1 provider

	update = true
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("baz"),
	})
	// Run an update to create the resource
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.ErrorContains(t, err, "intentionally failed update")
	require.NotNil(t, snap)
	expectedURNs := []string{
		"urn:pulumi:test::test::pulumi:providers:pkgB::default",
		"urn:pulumi:test::test::pulumi:providers:pkgA::default",
		"urn:pulumi:test::test::pkgA:m:typA::independent1",
		"urn:pulumi:test::test::pkgA:m:typA::independent2",
		"urn:pulumi:test::test::pkgA:m:typA::independent3",
		"urn:pulumi:test::test::pkgB:m:typB::failing",
		"urn:pulumi:test::test::pkgB:m:typB::failing2",
	}
	assert.Equal(t, len(expectedURNs), len(snap.Resources)) // 4 resources + 2 providers

	for _, urn := range expectedURNs {
		// Ensure that the expected URN is present in the snapshot.
		idx := slices.IndexFunc(snap.Resources, func(rs *pkgresource.State) bool {
			return rs.URN == resource.URN(urn)
		})
		assert.NotEqual(t, -1, idx, "Expected URN %s not found in snapshot", urn)

		switch urn {
		case "urn:pulumi:test::test::pkgB:m:typB::failing", "urn:pulumi:test::test::pkgB:m:typB::failing2":
			assert.Equal(t, resource.NewProperty("bar"), snap.Resources[idx].Inputs["foo"])
		}
	}
}

func TestUpContinueOnErrorUpdateWithRefresh(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				UpdateF: func(context.Context, plugin.UpdateRequest) (plugin.UpdateResponse, error) {
					return plugin.UpdateResponse{Status: resource.StatusOK}, errors.New("intentionally failed update")
				},
				ReadF: func(_ context.Context, req plugin.ReadRequest) (plugin.ReadResponse, error) {
					return plugin.ReadResponse{
						ReadResult: plugin.ReadResult{
							ID:      req.ID,
							Inputs:  new(property.Map{}),
							Outputs: new(property.Map{}),
						},
						Status: resource.StatusOK,
					}, nil
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	ins := property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
	})

	// update as opposed to create for the failing resource
	update := false

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		resp, err := monitor.RegisterResource("pkgB:m:typB", "failing", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Inputs:                  ins,
		})
		require.NoError(t, err)
		if update {
			assert.Equal(t, pulumirpc.Result_FAIL, resp.Result)
		} else {
			// On creation we expect to succeed
			assert.Equal(t, pulumirpc.Result_SUCCESS, resp.Result)
		}

		if update {
			respIndependent1, err := monitor.RegisterResource(
				"pkgA:m:typA", "independent1", true, deploytest.ResourceOptions{
					SupportsResultReporting: true,
				})
			require.NoError(t, err)
			assert.Equal(t, pulumirpc.Result_SUCCESS, respIndependent1.Result)

			respIndependent2, err := monitor.RegisterResource(
				"pkgA:m:typA", "independent2", true, deploytest.ResourceOptions{
					SupportsResultReporting: true,
					Dependencies:            []resource.URN{respIndependent1.URN},
				})
			require.NoError(t, err)
			assert.Equal(t, pulumirpc.Result_SUCCESS, respIndependent2.Result)

			respIndependent3, err := monitor.RegisterResource("pkgA:m:typA", "independent3", true, deploytest.ResourceOptions{
				SupportsResultReporting: true,
				Dependencies:            []resource.URN{respIndependent2.URN},
			})
			require.NoError(t, err)
			assert.Equal(t, pulumirpc.Result_SUCCESS, respIndependent3.Result)
		}

		return nil
	})

	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t,
			UpdateOptions: UpdateOptions{
				ContinueOnError: true,
				Refresh:         true,
			},
			HostF: hostF,
		},
	}

	project := p.GetProject()

	// Run an update to create the resource
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.NotNil(t, snap)
	require.Len(t, snap.Resources, 2) // 1 resource + 1 provider

	update = true
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("baz"),
	})
	// Run an update to create the resource
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.ErrorContains(t, err, "intentionally failed update")
	require.NotNil(t, snap)
	require.Len(t, snap.Resources, 6) // 4 resources + 2 providers
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pulumi:providers:pkgB::default"), snap.Resources[0].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pulumi:providers:pkgA::default"), snap.Resources[1].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pkgA:m:typA::independent1"), snap.Resources[2].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pkgA:m:typA::independent2"), snap.Resources[3].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pkgA:m:typA::independent3"), snap.Resources[4].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pkgB:m:typB::failing"), snap.Resources[5].URN)
	// Refresh didn't return the input so we expect it to be empty
	assert.Equal(t, resource.PropertyValue{}, snap.Resources[5].Inputs["foo"])
}

func TestUpContinueOnErrorNoSDKSupport(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{}, errors.New("intentionally failed create")
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		failingResp, err := monitor.RegisterResource("pkgB:m:typB", "failing", true, deploytest.ResourceOptions{
			SupportsResultReporting: false,
		})
		assert.ErrorContains(t, err, "resource registration failed")
		assert.Nil(t, failingResp)

		respIndependent1, err := monitor.RegisterResource(
			"pkgA:m:typA", "independent1", true, deploytest.ResourceOptions{SupportsResultReporting: false})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_SUCCESS, respIndependent1.Result)

		respIndependent2, err := monitor.RegisterResource(
			"pkgA:m:typA", "independent2", true, deploytest.ResourceOptions{
				SupportsResultReporting: false,
				Dependencies:            []resource.URN{respIndependent1.URN},
			})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_SUCCESS, respIndependent2.Result)

		respIndependent3, err := monitor.RegisterResource("pkgA:m:typA", "independent3", true, deploytest.ResourceOptions{
			SupportsResultReporting: false,
			Dependencies:            []resource.URN{respIndependent2.URN},
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_SUCCESS, respIndependent3.Result)

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t,
			UpdateOptions: UpdateOptions{
				ContinueOnError: true,
			},
			HostF: hostF,
		},
	}

	project := p.GetProject()

	// Run an update to create the resource
	snap, err := lt.TestOp(Update).Run(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil)
	require.ErrorContains(t, err, "intentionally failed create")
	require.NotNil(t, snap)
	require.Len(t, snap.Resources, 5) // 3 resources + 2 providers
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pulumi:providers:pkgB::default"), snap.Resources[0].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pulumi:providers:pkgA::default"), snap.Resources[1].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pkgA:m:typA::independent1"), snap.Resources[2].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pkgA:m:typA::independent2"), snap.Resources[3].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pkgA:m:typA::independent3"), snap.Resources[4].URN)
}

func TestUpContinueOnErrorUpdateNoSDKSupport(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				UpdateF: func(context.Context, plugin.UpdateRequest) (plugin.UpdateResponse, error) {
					return plugin.UpdateResponse{Status: resource.StatusOK}, errors.New("intentionally failed update")
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	ins := property.NewMap(map[string]property.Value{
		"foo": property.New("bar"),
	})

	// update as opposed to create for the failing resource
	update := false

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		resp, err := monitor.RegisterResource("pkgB:m:typB", "failing", true, deploytest.ResourceOptions{
			SupportsResultReporting: false,
			Inputs:                  ins,
		})
		if update {
			assert.ErrorContains(t, err, "resource registration failed")
			assert.Nil(t, resp)
		} else {
			require.NoError(t, err)
		}

		if update {
			respIndependent1, err := monitor.RegisterResource(
				"pkgA:m:typA", "independent1", true, deploytest.ResourceOptions{
					SupportsResultReporting: false,
				})
			require.NoError(t, err)

			respIndependent2, err := monitor.RegisterResource(
				"pkgA:m:typA", "independent2", true, deploytest.ResourceOptions{
					SupportsResultReporting: false,
					Dependencies:            []resource.URN{respIndependent1.URN},
				})
			require.NoError(t, err)

			_, err = monitor.RegisterResource("pkgA:m:typA", "independent3", true, deploytest.ResourceOptions{
				SupportsResultReporting: false,
				Dependencies:            []resource.URN{respIndependent2.URN},
			})
			require.NoError(t, err)
		}

		return nil
	})

	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t,
			UpdateOptions: UpdateOptions{
				ContinueOnError: true,
			},
			HostF: hostF,
		},
	}

	project := p.GetProject()

	// Run an update to create the resource
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.NotNil(t, snap)
	require.Len(t, snap.Resources, 2) // 1 resource + 1 provider

	update = true
	ins = property.NewMap(map[string]property.Value{
		"foo": property.New("baz"),
	})
	// Run an update to create the resource
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.ErrorContains(t, err, "intentionally failed update")
	require.NotNil(t, snap)
	require.Len(t, snap.Resources, 6) // 4 resources + 2 providers
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pulumi:providers:pkgB::default"), snap.Resources[0].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pulumi:providers:pkgA::default"), snap.Resources[1].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pkgA:m:typA::independent1"), snap.Resources[2].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pkgA:m:typA::independent2"), snap.Resources[3].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pkgA:m:typA::independent3"), snap.Resources[4].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pkgB:m:typB::failing"), snap.Resources[5].URN)
	assert.Equal(t, resource.NewProperty("bar"), snap.Resources[5].Inputs["foo"])
}

func TestDestroyContinueOnErrorDeleteAfterFailedUp(t *testing.T) {
	t.Parallel()
	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{}, errors.New("intentionally failed create")
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	update := false
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		if update {
			_, err := monitor.RegisterResource("pkgB:m:typB", "failedUp", true, deploytest.ResourceOptions{
				SupportsResultReporting: true,
			})
			require.NoError(t, err)
		}

		if !update {
			_, err := monitor.RegisterResource("pkgA:m:typA", "willBeDeleted", true, deploytest.ResourceOptions{})
			require.NoError(t, err)
		}

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t,
			// Skip display tests because different ordering makes the colouring different.
			SkipDisplayTests: true,
			UpdateOptions: UpdateOptions{
				ContinueOnError: true,
			},
			HostF: hostF,
		},
	}

	project := p.GetProject()

	// Run an update to create the resource
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.NotNil(t, snap)
	require.Len(t, snap.Resources, 2) // We expect 1 resource + 1 provider
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pulumi:providers:pkgA::default"), snap.Resources[0].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pkgA:m:typA::willBeDeleted"), snap.Resources[1].URN)

	update = true
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	assert.ErrorContains(t, err, "intentionally failed create")
	require.NotNil(t, snap)
	require.Len(t, snap.Resources, 1) // We expect 1 provider
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pulumi:providers:pkgB::default"), snap.Resources[0].URN)
}

func TestContinueOnErrorImport(t *testing.T) {
	t.Parallel()
	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				ReadF: func(_ context.Context, req plugin.ReadRequest) (plugin.ReadResponse, error) {
					return plugin.ReadResponse{}, errors.New("intentionally failed read")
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

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Inputs:   property.Map{},
			ImportID: resource.ID("id"),
		})
		assert.ErrorContains(t, err, "resource registration failed")

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t,
			UpdateOptions: UpdateOptions{
				ContinueOnError: true,
			},
			HostF: hostF,
		},
	}

	project := p.GetProject()

	// Run an update to create the resource
	snap, err := lt.TestOp(Update).Run(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil)
	require.ErrorContains(t, err, "intentionally failed read")
	require.NotNil(t, snap)
	require.Len(t, snap.Resources, 1) // 1 provider
}

func TestUpContinueOnErrorFailedDependencies(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{}, errors.New("intentionally failed create")
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		parent, err := monitor.RegisterResource("pkgB:m:typB", "parent", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_FAIL, parent.Result)

		child, err := monitor.RegisterResource("pkgA:m:typA", "child", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Parent:                  parent.URN,
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_SUCCESS, child.Result)

		deletedWith, err := monitor.RegisterResource("pkgB:m:typB", "deletedWith", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_FAIL, deletedWith.Result)

		deletedWithDep, err := monitor.RegisterResource("pkgA:m:typA", "deletedWithDep", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			DeletedWith:             deletedWith.URN,
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_SUCCESS, deletedWithDep.Result)

		propDep, err := monitor.RegisterResource("pkgB:m:typB", "propDep", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_FAIL, propDep.Result)

		propDepChild, err := monitor.RegisterResource("pkgA:m:typA", "propDepChild", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			PropertyDeps:            map[resource.PropertyKey][]urn.URN{resource.PropertyKey("foo"): {propDep.URN}},
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_SUCCESS, propDepChild.Result)

		independent, err := monitor.RegisterResource("pkgA:m:typA", "independent", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_SUCCESS, independent.Result)

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t,
			UpdateOptions: UpdateOptions{
				ContinueOnError: true,
			},
			HostF: hostF,
		},
	}

	project := p.GetProject()

	// Run an update to create the resource
	snap, err := lt.TestOp(Update).Run(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil)
	require.ErrorContains(t, err, "intentionally failed create")
	require.NotNil(t, snap)

	expectedURNs := []string{
		"urn:pulumi:test::test::pulumi:providers:pkgB::default",
		"urn:pulumi:test::test::pulumi:providers:pkgA::default",
		"urn:pulumi:test::test::pkgA:m:typA::independent",
	}

	assert.Equal(t, len(expectedURNs), len(snap.Resources))

	for _, urn := range expectedURNs {
		// Ensure that the expected URN is present in the snapshot.
		found := slices.ContainsFunc(snap.Resources, func(rs *pkgresource.State) bool {
			return rs.URN == resource.URN(urn)
		})
		assert.True(t, found, "Expected URN %s not found in snapshot", urn)
	}
}

func TestContinueOnErrorWithChangingProviderOnCreate(t *testing.T) {
	t.Parallel()

	p := &lt.TestPlan{}
	project := p.GetProject()

	upLoaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("0.1.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		resp, err := monitor.RegisterResource(providers.MakeProviderType("pkgA"), "provA", true)
		require.NoError(t, err)

		provRef, err := providers.NewReference(resp.URN, resp.ID)
		require.NoError(t, err)

		_, err = monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Provider: provRef.String(),
		})
		require.NoError(t, err)

		return nil
	})

	upHostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, upLoaders...)
	upOptions := lt.TestUpdateOptions{
		T: t, HostF: upHostF, UpdateOptions: UpdateOptions{
			ContinueOnError: true,
		},
	}

	snap, err := lt.TestOp(Update).
		RunStep(project, p.GetTarget(t, nil), upOptions, false, p.BackendClient, nil, "0")
	require.NoError(t, err)

	require.Len(t, snap.Resources, 2)

	assert.Equal(t, "provA", snap.Resources[0].URN.Name())
	assert.Equal(t, "resA", snap.Resources[1].URN.Name())

	replaceLoaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("2.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{}, errors.New("interrupt replace")
				},
				DiffConfigF: func(_ context.Context, _ plugin.DiffConfigRequest) (plugin.DiffConfigResponse, error) {
					// Always report a replace diff to trigger a replacement
					return plugin.DiffConfigResponse{Changes: plugin.DiffSome, ReplaceKeys: []resource.PropertyKey{"version"}}, nil
				},
			}, nil
		}),
	}

	programF = deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		resp, err := monitor.RegisterResource(providers.MakeProviderType("pkgA"), "provB", true, deploytest.ResourceOptions{
			Version: "2.0.0",
		})
		require.NoError(t, err)

		provRef, err := providers.NewReference(resp.URN, resp.ID)
		require.NoError(t, err)

		_, err = monitor.RegisterResource("pkgA:m:typA", "resA", true, deploytest.ResourceOptions{
			Provider: provRef.String(),
			Version:  "2.0.0",
		})
		assert.ErrorContains(t, err, "resource registration failed")

		return nil
	})
	replaceHostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, replaceLoaders...)
	replaceOptions := lt.TestUpdateOptions{
		T: t, HostF: replaceHostF,
		UpdateOptions: UpdateOptions{
			ContinueOnError: true,
		},
	}

	snap, err = lt.TestOp(Update).
		RunStep(project, p.GetTarget(t, snap), replaceOptions, false, p.BackendClient, nil, "1")
	assert.ErrorContains(t, err, "interrupt replace")

	require.Len(t, snap.Resources, 3)
	assert.Equal(t, snap.Resources[0].URN.Name(), "provB")
	assert.Equal(t, snap.Resources[1].URN.Name(), "provA")
	assert.Equal(t, snap.Resources[2].URN.Name(), "resA")
}

// TestUpContinueOnErrorSkippedNoSDKSupport verifies that a resource which is skipped because
// one of its dependencies failed is reported to the SDK as an RPC error when the SDK has not
// advertised support for result reporting. Otherwise older SDKs would silently receive unknown
// output values from a non-preview update.
func TestUpContinueOnErrorSkippedNoSDKSupport(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{}, errors.New("intentionally failed create")
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		// The failing resource opts into result reporting so we get a FAIL back rather than an error.
		failingResp, err := monitor.RegisterResource("pkgB:m:typB", "failing", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_FAIL, failingResp.Result)

		// This resource depends on the failing one, so it will be skipped by the engine. It has
		// NOT advertised result reporting support, so we expect the RPC to error rather than to
		// receive a bogus success response with unknown outputs.
		skippedResp, err := monitor.RegisterResource(
			"pkgA:m:typA", "skipped", true, deploytest.ResourceOptions{
				SupportsResultReporting: false,
				Dependencies:            []resource.URN{failingResp.URN},
			})
		assert.ErrorContains(t, err, "resource registration failed")
		assert.Nil(t, skippedResp)

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t,
			UpdateOptions: UpdateOptions{
				ContinueOnError: true,
			},
			HostF: hostF,
		},
	}

	project := p.GetProject()
	snap, err := lt.TestOp(Update).Run(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil)
	require.ErrorContains(t, err, "intentionally failed create")
	require.NotNil(t, snap)
	// Only the two providers should be persisted - neither user resource was created.
	require.Len(t, snap.Resources, 2)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pulumi:providers:pkgB::default"), snap.Resources[0].URN)
	assert.Equal(t, resource.URN("urn:pulumi:test::test::pulumi:providers:pkgA::default"), snap.Resources[1].URN)
}

// TestUpContinueOnErrorSkippedReadReturnsOldState verifies that when a Read is skipped because
// one of its dependencies failed, and the resource has prior state in the snapshot, the last-known
// outputs are returned to the SDK rather than an empty map. Reads for URNs that have no prior state
// still return empty.
func TestUpContinueOnErrorSkippedReadReturnsOldState(t *testing.T) {
	t.Parallel()

	readOutputs := property.NewMap(map[string]property.Value{"foo": property.New("bar")})

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				ReadF: func(_ context.Context, req plugin.ReadRequest) (plugin.ReadResponse, error) {
					return plugin.ReadResponse{
						ReadResult: plugin.ReadResult{
							ID:      req.ID,
							Inputs:  new(property.Map{}),
							Outputs: &readOutputs,
						},
						Status: resource.StatusOK,
					}, nil
				},
			}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				UpdateF: func(context.Context, plugin.UpdateRequest) (plugin.UpdateResponse, error) {
					return plugin.UpdateResponse{Status: resource.StatusOK}, errors.New("intentionally failed update")
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	ins := property.NewMap(map[string]property.Value{"foo": property.New("bar")})

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		// A resource whose update fails on the second run.
		failingResp, err := monitor.RegisterResource("pkgB:m:typB", "failing", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Inputs:                  ins,
		})
		require.NoError(t, err)

		// A read that depends on the failing resource, submitted through the raw client so we can
		// set the dependencies field.
		readReq := &pulumirpc.ReadResourceRequest{
			Type:         "pkgA:m:typA",
			Name:         "readWithDep",
			Id:           "some-id",
			Provider:     "",
			Dependencies: []string{string(failingResp.URN)},
		}
		readResp, err := monitor.Client().ReadResource(t.Context(), readReq)
		require.NoError(t, err)

		outs, err := propertyrpc.Unmarshal(readResp.Properties)
		require.NoError(t, err)

		// First run: the read executes for real. After the failing update, the read is skipped. Because the URN has
		// prior state, the engine should return the previously-read outputs. Which is the same as the first run.
		assert.Equal(t, property.New("bar"), outs.Get("foo"))

		return nil
	})

	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t,
			UpdateOptions: UpdateOptions{
				ContinueOnError: true,
			},
			HostF: hostF,
		},
	}

	project := p.GetProject()

	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.NotNil(t, snap)

	ins = property.NewMap(map[string]property.Value{"foo": property.New("baz")})
	_, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.ErrorContains(t, err, "intentionally failed update")
}

// TestUpContinueOnErrorSkippedReadReturnsUnknown verifies that a Read skipped because one of its
// dependencies failed reports Unknown=true on the response so SDKs can propagate unknowns to
// dependents rather than treating empty outputs as real.
func TestUpContinueOnErrorSkippedReadReturnsUnknown(t *testing.T) {
	t.Parallel()

	readOutputs := property.NewMap(map[string]property.Value{"foo": property.New("bar")})
	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				ReadF: func(_ context.Context, req plugin.ReadRequest) (plugin.ReadResponse, error) {
					return plugin.ReadResponse{
						ReadResult: plugin.ReadResult{
							ID:      req.ID,
							Inputs:  new(property.Map{}),
							Outputs: &readOutputs,
						},
						Status: resource.StatusOK,
					}, nil
				},
			}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{}, errors.New("intentionally failed create")
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		failingResp, err := monitor.RegisterResource("pkgB:m:typB", "failing", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
		})
		require.NoError(t, err)

		readReq := &pulumirpc.ReadResourceRequest{
			Type:         "pkgA:m:typA",
			Name:         "readWithDep",
			Id:           "some-id",
			Dependencies: []string{string(failingResp.URN)},
		}
		readResp, err := monitor.Client().ReadResource(t.Context(), readReq)
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_SUCCESS, readResp.Result)
		assert.True(t, readResp.Unknown)

		return nil
	})

	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t,
			UpdateOptions: UpdateOptions{
				ContinueOnError: true,
			},
			HostF: hostF,
		},
	}

	project := p.GetProject()
	_, err := lt.TestOp(Update).Run(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil)
	require.ErrorContains(t, err, "intentionally failed create")
}

// TestUpContinueOnErrorSkippedImportReturnsUnknown verifies that an ImportStep skipped because one of
// its dependencies failed reports SUCCESS + Unknown=true so SDKs propagate unknowns to dependents.
func TestUpContinueOnErrorSkippedImportReturnsUnknown(t *testing.T) {
	t.Parallel()

	readOutputs := property.NewMap(map[string]property.Value{"foo": property.New("bar")})
	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				ReadF: func(_ context.Context, req plugin.ReadRequest) (plugin.ReadResponse, error) {
					return plugin.ReadResponse{
						ReadResult: plugin.ReadResult{
							ID:      req.ID,
							Inputs:  new(property.Map{}),
							Outputs: &readOutputs,
						},
						Status: resource.StatusOK,
					}, nil
				},
			}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{}, errors.New("intentionally failed create")
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		failingResp, err := monitor.RegisterResource("pkgB:m:typB", "failing", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_FAIL, failingResp.Result)

		// An import that depends on the failing resource; the ImportStep should be skipped and
		// report Unknown=true on the response. The Result field's mapping of Skipped is a
		// separate concern (still FAIL at this commit) that will be updated alongside the
		// Create/Update Skip work.
		importResp, err := monitor.RegisterResource("pkgA:m:typA", "imported", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			ImportID:                resource.ID("existing-id"),
			Dependencies:            []resource.URN{failingResp.URN},
		})
		require.NoError(t, err)
		assert.True(t, importResp.Unknown, "expected skipped import to report Unknown=true")

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t,
			UpdateOptions: UpdateOptions{
				ContinueOnError: true,
			},
			HostF: hostF,
		},
	}

	project := p.GetProject()
	snap, err := lt.TestOp(Update).Run(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil)
	require.ErrorContains(t, err, "intentionally failed create")
	require.NotNil(t, snap)
	// The skipped import should not have been persisted.
	for _, r := range snap.Resources {
		assert.NotEqual(t, "imported", r.URN.Name(), "expected skipped import to be absent from snapshot")
	}
}

// A resource whose input comes from a failed resource has that input stripped during an update, since
// it's unknown, so the provider's Check would reject it. It's going to be skipped anyway, so it should
// never reach the provider, and it shouldn't stop later resources from being created.
func TestUpContinueOnErrorSkipsCheckForFailedDependency(t *testing.T) {
	t.Parallel()

	checked := mapset.NewSet[string]()
	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CheckF: func(_ context.Context, req plugin.CheckRequest) (plugin.CheckResponse, error) {
					checked.Add(req.URN.Name())
					if _, ok := req.NewInputs.GetOk("value"); !ok {
						return plugin.CheckResponse{
							Failures: []plugin.CheckFailure{{Property: "value", Reason: "missing value"}},
						}, nil
					}
					return plugin.CheckResponse{Properties: req.NewInputs}, nil
				},
			}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(context.Context, plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{}, errors.New("intentionally failed create")
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		failing, err := monitor.RegisterResource("pkgB:m:typB", "failing", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_FAIL, failing.Result)

		dependent, err := monitor.RegisterResource("pkgA:m:typA", "dependent", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Inputs:                  property.NewMap(map[string]property.Value{"value": property.New(property.Computed)}),
			PropertyDeps:            map[resource.PropertyKey][]resource.URN{"value": {failing.URN}},
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_SUCCESS, dependent.Result)

		independent, err := monitor.RegisterResource("pkgA:m:typA", "independent", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Inputs:                  property.NewMap(map[string]property.Value{"value": property.New("hello")}),
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_SUCCESS, independent.Result)

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			UpdateOptions: UpdateOptions{ContinueOnError: true},
			HostF:         hostF,
		},
	}

	snap, err := lt.TestOp(Update).Run(p.GetProject(), p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil)
	require.ErrorContains(t, err, "intentionally failed create")
	require.NotNil(t, snap)

	assert.True(t, slices.ContainsFunc(snap.Resources, func(rs *pkgresource.State) bool {
		return rs.URN.Name() == "independent"
	}), "expected independent to be created")
	assert.False(t, checked.Contains("dependent"), "expected dependent never to be checked")
}

// As above, but for an update: a resource whose input comes from a resource that failed to update
// should be skipped without asking its provider for a diff.
func TestUpContinueOnErrorSkipsDiffForFailedDependency(t *testing.T) {
	t.Parallel()

	failUpdate := false
	diffed := mapset.NewSet[string]()
	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				DiffF: func(_ context.Context, req plugin.DiffRequest) (plugin.DiffResponse, error) {
					diffed.Add(req.URN.Name())
					if _, ok := req.NewInputs.GetOk("value"); !ok {
						return plugin.DiffResponse{}, errors.New("missing value")
					}
					return plugin.DiffResponse{Changes: plugin.DiffSome}, nil
				},
			}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				DiffF: func(context.Context, plugin.DiffRequest) (plugin.DiffResponse, error) {
					return plugin.DiffResponse{Changes: plugin.DiffSome}, nil
				},
				UpdateF: func(context.Context, plugin.UpdateRequest) (plugin.UpdateResponse, error) {
					if failUpdate {
						return plugin.UpdateResponse{}, errors.New("intentionally failed update")
					}
					return plugin.UpdateResponse{Status: resource.StatusOK}, nil
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	run := 0
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		run++
		failing, err := monitor.RegisterResource("pkgB:m:typB", "failing", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Inputs:                  property.NewMap(map[string]property.Value{"run": property.New(float64(run))}),
		})
		require.NoError(t, err)

		value := property.New("hello")
		if failing.Result != pulumirpc.Result_SUCCESS {
			value = property.New(property.Computed)
		}
		_, err = monitor.RegisterResource("pkgA:m:typA", "dependent", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Inputs: property.NewMap(map[string]property.Value{
				"value": value,
			}),
			PropertyDeps: map[resource.PropertyKey][]resource.URN{"value": {failing.URN}},
		})
		require.NoError(t, err)

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			UpdateOptions: UpdateOptions{ContinueOnError: true},
			HostF:         hostF,
		},
	}
	project := p.GetProject()

	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)

	failUpdate = true
	diffed.Clear()
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.ErrorContains(t, err, "intentionally failed update")
	require.NotNil(t, snap)

	i := slices.IndexFunc(snap.Resources, func(rs *pkgresource.State) bool {
		return rs.URN.Name() == "dependent"
	})
	require.NotEqual(t, -1, i, "expected dependent's old state to be kept")
	assert.Equal(t, resource.NewProperty("hello"), snap.Resources[i].Inputs["value"],
		"expected dependent's old inputs to be kept")
	assert.False(t, diffed.Contains("dependent"), "expected dependent never to be diffed")
}

// TestUpContinueOnErrorExplicitProviderCreateFails verifies the behavior when an explicit
// provider resource fails its own Configure during Create under ContinueOnError. The provider
// registration itself returns Result_FAIL to a result-reporting SDK. Downstream resources that
// reference the failed provider are skipped and returned as SUCCESS + Unknown=true so SDKs can
// propagate unknowns to dependents. Unrelated resources using a different (working) provider
// continue to be created normally.
func TestUpContinueOnErrorExplicitProviderCreateFails(t *testing.T) {
	t.Parallel()

	// ConfigureF errors only when that config is present, so the default provider (with no config) still succeeds.
	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				ConfigureF: func(_ context.Context, req plugin.ConfigureRequest) (plugin.ConfigureResponse, error) {
					if req.URN != nil && req.URN.Name() == "explicitProv" {
						return plugin.ConfigureResponse{}, errors.New("intentionally failed provider configure")
					}
					return plugin.ConfigureResponse{}, nil
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		// The explicit provider's Configure fails. The engine reports FAIL back to the SDK
		// (which opted into result reporting).
		provResp, err := monitor.RegisterResource(
			providers.MakeProviderType("pkgA"), "explicitProv", true, deploytest.ResourceOptions{
				SupportsResultReporting: true,
			})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_FAIL, provResp.Result)

		provRef, err := providers.NewReference(provResp.URN, provResp.ID)
		require.NoError(t, err)

		// A resource using the failed explicit provider is skipped: SUCCESS + Unknown so
		// the SDK can propagate the unknown to its own dependents.
		depResp, err := monitor.RegisterResource("pkgA:m:typA", "usesExplicit", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Provider:                provRef.String(),
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_SUCCESS, depResp.Result)
		assert.True(t, depResp.Unknown)

		// An unrelated resource using the default pkgA provider is unaffected and succeeds.
		independentResp, err := monitor.RegisterResource(
			"pkgA:m:typA", "independent", true, deploytest.ResourceOptions{
				SupportsResultReporting: true,
			})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_SUCCESS, independentResp.Result)
		assert.False(t, independentResp.Unknown)

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:                t,
			SkipDisplayTests: true,
			UpdateOptions: UpdateOptions{
				ContinueOnError: true,
			},
			HostF: hostF,
		},
	}

	project := p.GetProject()
	snap, err := lt.TestOp(Update).Run(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil)
	require.ErrorContains(t, err, "intentionally failed provider configure")
	require.NotNil(t, snap)

	// The failed explicit provider and its skipped dependent are not persisted. The default
	// pkgA provider and the independent resource that uses it are.
	expectedURNs := []string{
		"urn:pulumi:test::test::pulumi:providers:pkgA::default",
		"urn:pulumi:test::test::pkgA:m:typA::independent",
	}
	assert.Equal(t, len(expectedURNs), len(snap.Resources))
	for _, u := range expectedURNs {
		found := slices.ContainsFunc(snap.Resources, func(rs *pkgresource.State) bool {
			return rs.URN == resource.URN(u)
		})
		assert.True(t, found, "Expected URN %s not found in snapshot", u)
	}
}

// A resource that's going to be skipped isn't checked by its provider, so its inputs lack anything
// that Check would have added. It shouldn't be checked against an update plan either.
func TestUpContinueOnErrorSkipsPlanCheckForFailedDependency(t *testing.T) {
	t.Parallel()

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CheckF: func(_ context.Context, req plugin.CheckRequest) (plugin.CheckResponse, error) {
					return plugin.CheckResponse{Properties: req.NewInputs.Set("name", property.New("auto"))}, nil
				},
			}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					if req.Preview {
						return plugin.CreateResponse{Properties: req.Properties}, nil
					}
					return plugin.CreateResponse{}, errors.New("intentionally failed create")
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		failing, err := monitor.RegisterResource("pkgB:m:typB", "failing", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
		})
		require.NoError(t, err)

		_, err = monitor.RegisterResource("pkgA:m:typA", "dependent", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Inputs:                  property.NewMap(map[string]property.Value{"value": property.New(property.Computed)}),
			PropertyDeps:            map[resource.PropertyKey][]resource.URN{"value": {failing.URN}},
		})
		require.NoError(t, err)

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:             t,
			UpdateOptions: UpdateOptions{ContinueOnError: true, GeneratePlan: true, Experimental: true},
			HostF:         hostF,
		},
	}
	project := p.GetProject()

	plan, err := lt.TestOp(Update).PlanStep(project, p.GetTarget(t, nil), p.Options, p.BackendClient, nil, "0")
	require.NoError(t, err)

	p.Options.Plan = plan.Clone()
	_, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "1")
	require.ErrorContains(t, err, "intentionally failed create")
	assert.NotContains(t, err.Error(), "violates plan")
}

// A resource that already exists and whose explicit provider fails to update is skipped, and keeps its
// old state rather than being deleted.
func TestUpContinueOnErrorExplicitProviderUpdateFailsKeepsDependent(t *testing.T) {
	t.Parallel()

	failConfigure := false
	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				ConfigureF: func(_ context.Context, req plugin.ConfigureRequest) (plugin.ConfigureResponse, error) {
					if failConfigure && req.URN != nil && req.URN.Name() == "explicitProv" {
						return plugin.ConfigureResponse{}, errors.New("intentionally failed provider configure")
					}
					return plugin.ConfigureResponse{}, nil
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	run := 0
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		run++
		provResp, err := monitor.RegisterResource(
			providers.MakeProviderType("pkgA"), "explicitProv", true, deploytest.ResourceOptions{
				SupportsResultReporting: true,
				Inputs:                  property.NewMap(map[string]property.Value{"run": property.New(float64(run))}),
			})
		require.NoError(t, err)

		provRef, err := providers.NewReference(provResp.URN, provResp.ID)
		require.NoError(t, err)

		_, err = monitor.RegisterResource("pkgA:m:typA", "usesExplicit", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Provider:                provRef.String(),
			Inputs:                  property.NewMap(map[string]property.Value{"value": property.New("hello")}),
		})
		require.NoError(t, err)

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:                t,
			SkipDisplayTests: true,
			UpdateOptions:    UpdateOptions{ContinueOnError: true},
			HostF:            hostF,
		},
	}
	project := p.GetProject()

	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)

	failConfigure = true
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.ErrorContains(t, err, "intentionally failed provider configure")
	require.NotNil(t, snap)

	i := slices.IndexFunc(snap.Resources, func(rs *pkgresource.State) bool {
		return rs.URN.Name() == "usesExplicit"
	})
	require.NotEqual(t, -1, i, "expected usesExplicit to be kept")
	assert.Equal(t, resource.NewProperty("hello"), snap.Resources[i].Inputs["value"])
}

// A component that depends on a failed resource is skipped, but the program still registers its outputs. That
// shouldn't stop the update, and an existing component should keep its old state.
func TestUpContinueOnErrorSkippedComponentRegistersOutputs(t *testing.T) {
	t.Parallel()

	failCreate, failUpdate := true, false
	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					if failCreate {
						return plugin.CreateResponse{}, errors.New("intentionally failed create")
					}
					return plugin.CreateResponse{ID: "id", Properties: req.Properties, Status: resource.StatusOK}, nil
				},
				DiffF: func(context.Context, plugin.DiffRequest) (plugin.DiffResponse, error) {
					return plugin.DiffResponse{Changes: plugin.DiffSome}, nil
				},
				UpdateF: func(_ context.Context, req plugin.UpdateRequest) (plugin.UpdateResponse, error) {
					if failUpdate {
						return plugin.UpdateResponse{}, errors.New("intentionally failed update")
					}
					return plugin.UpdateResponse{Properties: req.NewInputs, Status: resource.StatusOK}, nil
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	run := 0
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		run++
		failing, err := monitor.RegisterResource("pkgB:m:typB", "failing", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Inputs:                  property.NewMap(map[string]property.Value{"run": property.New(float64(run))}),
		})
		require.NoError(t, err)

		comp, err := monitor.RegisterResource("my:comp:Comp", "comp", false, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Dependencies:            []resource.URN{failing.URN},
		})
		require.NoError(t, err)

		out := property.New("known")
		if failing.Result != pulumirpc.Result_SUCCESS {
			out = property.New(property.Computed)
		}
		err = monitor.RegisterResourceOutputs(comp.URN, property.NewMap(map[string]property.Value{
			"out": out,
		}))
		require.NoError(t, err)

		_, err = monitor.RegisterResource("pkgA:m:typA", "independent", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
		})
		require.NoError(t, err)

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:                t,
			SkipDisplayTests: true,
			UpdateOptions:    UpdateOptions{ContinueOnError: true},
			HostF:            hostF,
		},
	}
	project := p.GetProject()
	find := func(snap *deploy.Snapshot, name string) *pkgresource.State {
		i := slices.IndexFunc(snap.Resources, func(rs *pkgresource.State) bool { return rs.URN.Name() == name })
		if i == -1 {
			return nil
		}
		return snap.Resources[i]
	}

	// A new component is skipped and not persisted, and later resources are still created.
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.ErrorContains(t, err, "intentionally failed create")
	assert.NotContains(t, err.Error(), "isn't pending")
	assert.Nil(t, find(snap, "comp"))
	require.NotNil(t, find(snap, "independent"))

	failCreate = false
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.NoError(t, err)
	require.NotNil(t, find(snap, "comp"))

	// An existing component is skipped and keeps its old outputs.
	failUpdate = true
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "2")
	require.ErrorContains(t, err, "intentionally failed update")
	assert.NotContains(t, err.Error(), "isn't pending")
	comp := find(snap, "comp")
	require.NotNil(t, comp, "expected the existing component to be kept")
	assert.Equal(t, resource.NewProperty("known"), comp.Outputs["out"])
}

// TestUpContinueOnErrorSkippedCreatePreviewPropagatesMixedOutputs verifies that when a new
// resource is skipped because its dependency failed, the engine invokes the provider's
// Create with Preview=true and forwards the returned per-property mix of known and unknown
// values back to the SDK, rather than returning an everything-unknown map.
func TestUpContinueOnErrorSkippedCreatePreviewPropagatesMixedOutputs(t *testing.T) {
	t.Parallel()

	var previewCalled atomic.Bool
	previewInputs := property.NewMap(map[string]property.Value{"foo": property.New("bar")})

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					// Only the dependent skipped resource should call us with Preview=true, from
					// CreateStep.Skip. A real (non-preview) Create isn't expected in this test.
					require.True(t, req.Preview, "expected only preview Create for pkgA")
					require.True(t, previewInputs.Equals(req.Properties), "expected inputs to be forwarded")
					previewCalled.Store(true)
					return plugin.CreateResponse{
						Properties: property.NewMap(map[string]property.Value{
							"knownOut":   property.New("hello"),
							"unknownOut": property.New(property.Computed),
						}),
					}, nil
				},
			}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				CreateF: func(_ context.Context, req plugin.CreateRequest) (plugin.CreateResponse, error) {
					return plugin.CreateResponse{}, errors.New("intentionally failed create")
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		failingResp, err := monitor.RegisterResource("pkgB:m:typB", "failing", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
		})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_FAIL, failingResp.Result)

		depResp, err := monitor.RegisterResource(
			"pkgA:m:typA", "dependentOnFailing", true, deploytest.ResourceOptions{
				SupportsResultReporting: true,
				Dependencies:            []resource.URN{failingResp.URN},
				Inputs:                  previewInputs,
			})
		require.NoError(t, err)
		assert.Equal(t, pulumirpc.Result_SUCCESS, depResp.Result)
		assert.True(t, depResp.Unknown, "expected Unknown=true on skipped dependent")

		// The known output should come through as a concrete value; the unknown one should be
		// preserved as computed so the SDK can propagate it.
		knownOut, ok := depResp.Outputs.GetOk("knownOut")
		require.True(t, ok)
		assert.Equal(t, "hello", knownOut.AsString())
		unknownOut, ok := depResp.Outputs.GetOk("unknownOut")
		require.True(t, ok)
		assert.True(t, unknownOut.IsComputed(),
			"expected unknownOut to be computed, got %v", unknownOut)

		return nil
	})

	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t,
			UpdateOptions: UpdateOptions{
				ContinueOnError: true,
			},
			HostF: hostF,
		},
	}

	project := p.GetProject()
	_, err := lt.TestOp(Update).Run(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil)
	require.ErrorContains(t, err, "intentionally failed create")
	assert.True(t, previewCalled.Load(), "expected CreateStep.Skip to have called provider Create in preview mode")
}

// TestUpContinueOnErrorSkippedUpdatePreviewPropagatesMixedOutputs is the Update analogue: on
// the second run, the pkgB resource's update fails, the pkgA dependent's update is skipped, and
// the engine should call the provider's Update with Preview=true to populate mixed
// known/unknown outputs in the response.
func TestUpContinueOnErrorSkippedUpdatePreviewPropagatesMixedOutputs(t *testing.T) {
	t.Parallel()

	var previewCalled atomic.Bool
	firstIns := property.NewMap(map[string]property.Value{"foo": property.New("bar")})
	secondIns := property.NewMap(map[string]property.Value{"foo": property.New("baz")})

	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				DiffF: func(_ context.Context, req plugin.DiffRequest) (plugin.DiffResponse, error) {
					// Force an update to be scheduled by claiming a diff.
					return plugin.DiffResponse{Changes: plugin.DiffSome}, nil
				},
				UpdateF: func(_ context.Context, req plugin.UpdateRequest) (plugin.UpdateResponse, error) {
					require.True(t, req.Preview, "expected only preview Update for pkgA")
					require.True(t, secondIns.Equals(req.NewInputs), "expected new inputs to be forwarded")
					previewCalled.Store(true)
					return plugin.UpdateResponse{
						Properties: property.NewMap(map[string]property.Value{
							"knownOut":   property.New("hello"),
							"unknownOut": property.New(property.Computed),
						}),
					}, nil
				},
			}, nil
		}, deploytest.WithoutGrpc),
		deploytest.NewProviderLoader("pkgB", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				UpdateF: func(context.Context, plugin.UpdateRequest) (plugin.UpdateResponse, error) {
					return plugin.UpdateResponse{Status: resource.StatusOK}, errors.New("intentionally failed update")
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	ins := firstIns
	update := false
	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		failingResp, err := monitor.RegisterResource("pkgB:m:typB", "failing", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Inputs:                  ins,
		})
		require.NoError(t, err)
		if update {
			assert.Equal(t, pulumirpc.Result_FAIL, failingResp.Result)
		}

		depResp, err := monitor.RegisterResource(
			"pkgA:m:typA", "dependentOnFailing", true, deploytest.ResourceOptions{
				SupportsResultReporting: true,
				Dependencies:            []resource.URN{failingResp.URN},
				Inputs:                  ins,
			})
		require.NoError(t, err)
		if update {
			assert.Equal(t, pulumirpc.Result_SUCCESS, depResp.Result)
			assert.True(t, depResp.Unknown, "expected Unknown=true on skipped dependent update")
			knownOut, ok := depResp.Outputs.GetOk("knownOut")
			require.True(t, ok)
			assert.Equal(t, "hello", knownOut.AsString())
			unknownOut, ok := depResp.Outputs.GetOk("unknownOut")
			require.True(t, ok)
			assert.True(t, unknownOut.IsComputed())
		}
		return nil
	})

	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t,
			UpdateOptions: UpdateOptions{
				ContinueOnError: true,
			},
			HostF: hostF,
		},
	}

	project := p.GetProject()

	// First run: create both resources successfully so state exists to update on the next run.
	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.NotNil(t, snap)

	// Second run: pkgB fails updating, pkgA update is skipped and hits UpdateStep.Skip.
	update = true
	ins = secondIns
	_, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.ErrorContains(t, err, "intentionally failed update")
	assert.True(t, previewCalled.Load(), "expected UpdateStep.Skip to have called provider Update in preview mode")
}

func TestUpContinueOnErrorRefreshRunProgramSkipsDependents(t *testing.T) {
	t.Parallel()

	failUpdate := false
	loaders := []*deploytest.ProviderLoader{
		deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
			return &deploytest.Provider{
				DiffF: func(_ context.Context, req plugin.DiffRequest) (plugin.DiffResponse, error) {
					if req.URN.Name() == "failing" && failUpdate {
						return plugin.DiffResponse{Changes: plugin.DiffSome}, nil
					}
					return plugin.DiffResponse{}, nil
				},
				UpdateF: func(_ context.Context, req plugin.UpdateRequest) (plugin.UpdateResponse, error) {
					return plugin.UpdateResponse{Status: resource.StatusOK}, errors.New("intentionally failed update")
				},
			}, nil
		}, deploytest.WithoutGrpc),
	}

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		failing, err := monitor.RegisterResource("pkgA:m:typA", "failing", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
		})
		require.NoError(t, err)

		_, err = monitor.RegisterResource("pkgA:m:typA", "dependent", true, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Dependencies:            []resource.URN{failing.URN},
		})
		require.NoError(t, err)

		_, err = monitor.RegisterResource("my:component", "component", false, deploytest.ResourceOptions{
			SupportsResultReporting: true,
			Dependencies:            []resource.URN{failing.URN},
		})
		require.NoError(t, err)

		return nil
	})
	hostF := deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loaders...)

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:                t,
			SkipDisplayTests: true,
			UpdateOptions: UpdateOptions{
				ContinueOnError: true,
				Refresh:         true,
				RefreshProgram:  true,
			},
			HostF: hostF,
		},
	}
	project := p.GetProject()

	snap, err := lt.TestOp(Update).RunStep(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil, "0")
	require.NoError(t, err)
	require.Len(t, snap.Resources, 4)

	failUpdate = true
	snap, err = lt.TestOp(Update).RunStep(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil, "1")
	require.ErrorContains(t, err, "intentionally failed update")
	require.NotNil(t, snap)

	names := make([]string, len(snap.Resources))
	for i, res := range snap.Resources {
		names[i] = res.URN.Name()
	}
	require.ElementsMatch(t, []string{"default", "failing", "dependent", "component"}, names)
}
