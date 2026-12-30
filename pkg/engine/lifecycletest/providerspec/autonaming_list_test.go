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

package providerspec

import (
	"fmt"
	"io"
	"testing"

	"github.com/blang/semver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"github.com/pulumi/pulumi/pkg/v3/engine"
	lt "github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/framework"
	"github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/providerspec/refprovider"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/deploytest"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/urn"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/pulumi/pulumi/sdk/v3/go/propertyrpc"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

type fixedAutonamer struct {
	opts *plugin.AutonamingOptions
	dbr  bool
}

func (a *fixedAutonamer) AutonamingForResource(urn.URN, []byte) (*plugin.AutonamingOptions, bool) {
	return a.opts, a.dbr
}

// Verifies CheckRequest.autonaming capability gating and PROPOSE / ENFORCE / DISABLE modes
// both through the deployment engine (Autonamer) and directly over loopback gRPC.
func TestResourceAutonamingModes(t *testing.T) {
	t.Parallel()

	v := semver.MustParse("1.0.0")

	// End-to-end deployment engine check with AutonamingModeEnforce.
	runWithAutonamer := func(
		autonamer *fixedAutonamer,
		inputs property.Map,
	) (*deploy.Snapshot, *recordingServer, error) {
		skipLifecycleTestOnWindows(t)
		rec := &recordingServer{ResourceProviderServer: refprovider.New(refprovider.NewStore())}
		loader := deploytest.NewProviderLoader("kv", v, func() (plugin.Provider, error) {
			return serveRefProvider(t, rec)
		}, deploytest.WithHandshake, deploytest.WithoutGrpc)

		programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
			provResp, err := monitor.RegisterResource(
				providers.MakeProviderType("kv"),
				"kv-prov",
				true,
				deploytest.ResourceOptions{
					Inputs:  defaultKVConfig(),
					Version: v.String(),
				},
			)
			if err != nil {
				return err
			}
			provRef, err := providers.NewReference(provResp.URN, provResp.ID)
			if err != nil {
				return err
			}
			_, err = monitor.RegisterResource("kv:index:Item", "itemA", true, deploytest.ResourceOptions{
				Inputs:   inputs,
				Provider: provRef.String(),
			})
			return err
		})

		p := &lt.TestPlan{
			Options: lt.TestUpdateOptions{
				T:                t,
				SkipDisplayTests: true,
				HostF:            deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loader),
				UpdateOptions: engine.UpdateOptions{
					Autonamer: autonamer,
				},
			},
		}
		snap, err := lt.TestOp(engine.Update).RunStep(
			p.GetProject(), p.GetTarget(t, nil), p.Options, false, nil, nil, t.Name(),
		)
		return snap, rec, err
	}

	// ENFORCE mode passes proposed_name through Handshake-gated Check and uses it verbatim.
	snapEnforce, recEnforce, err := runWithAutonamer(
		&fixedAutonamer{
			opts: &plugin.AutonamingOptions{
				ProposedName: "enforced-item-key",
				Mode:         plugin.AutonamingModeEnforce,
			},
			dbr: true,
		},
		property.NewMap(map[string]property.Value{"value": property.New("v1")}),
	)
	require.NoError(t, err)
	checkReqs := recEnforce.getCheckReqs()
	require.Len(t, checkReqs, 1)
	require.NotNil(t, checkReqs[0].GetAutonaming())
	assert.Equal(t, pulumirpc.CheckRequest_AutonamingOptions_ENFORCE, checkReqs[0].GetAutonaming().GetMode())
	assert.Equal(t, "enforced-item-key", checkReqs[0].GetAutonaming().GetProposedName())
	assert.Equal(t, resource.NewProperty("enforced-item-key"), findItemState(t, snapEnforce).Inputs["key"])

	// DISABLE mode fails Check when physical "key" is required and omitted.
	_, recDisable, err := runWithAutonamer(
		&fixedAutonamer{
			opts: &plugin.AutonamingOptions{
				Mode: plugin.AutonamingModeDisabled,
			},
			dbr: true,
		},
		property.NewMap(map[string]property.Value{"value": property.New("v1")}),
	)
	require.ErrorContains(t, err, "BAIL")
	assert.Equal(t, []string{"Handshake", "CheckConfig2", "Configure", "Check"}, recDisable.rpcNames())

	// Direct loopback client checks for PROPOSE, empty ENFORCE, explicit key under DISABLE, and update preservation.
	client, err := serveRefProvider(t, refprovider.New(refprovider.NewStore()))
	require.NoError(t, err)
	_, err = client.Handshake(t.Context(), plugin.ProviderHandshakeRequest{})
	require.NoError(t, err)
	provType := providers.MakeProviderType("kv")
	provURN := resource.NewURN("s", "p", "", provType, "default")
	provName := "default"
	_, err = client.Configure(t.Context(), plugin.ConfigureRequest{
		URN:    &provURN,
		Name:   &provName,
		Type:   &provType,
		Inputs: defaultKVConfig(),
	})
	require.NoError(t, err)

	itemURN := resource.NewURN("s", "p", "", "kv:index:Item", "itemA")

	proposeResp, err := client.Check(t.Context(), plugin.CheckRequest{
		URN:       itemURN,
		NewInputs: property.NewMap(map[string]property.Value{"value": property.New("v1")}),
		Autonaming: &plugin.AutonamingOptions{
			ProposedName: "proposed-key",
			Mode:         plugin.AutonamingModePropose,
		},
	})
	require.NoError(t, err)
	require.Empty(t, proposeResp.Failures)
	assert.Equal(t, property.New("proposed-key"), proposeResp.Properties.Get("key"))

	emptyEnforceResp, err := client.Check(t.Context(), plugin.CheckRequest{
		URN:       itemURN,
		NewInputs: property.NewMap(map[string]property.Value{"value": property.New("v1")}),
		Autonaming: &plugin.AutonamingOptions{
			ProposedName: "",
			Mode:         plugin.AutonamingModeEnforce,
		},
	})
	require.NoError(t, err)
	require.Len(t, emptyEnforceResp.Failures, 1)
	assert.Equal(t, resource.PropertyKey("key"), emptyEnforceResp.Failures[0].Property)

	disableExplicitResp, err := client.Check(t.Context(), plugin.CheckRequest{
		URN: itemURN,
		NewInputs: property.NewMap(map[string]property.Value{
			"key":   property.New("explicit-key"),
			"value": property.New("v1"),
		}),
		Autonaming: &plugin.AutonamingOptions{Mode: plugin.AutonamingModeDisabled},
	})
	require.NoError(t, err)
	require.Empty(t, disableExplicitResp.Failures)
	assert.Equal(t, property.New("explicit-key"), disableExplicitResp.Properties.Get("key"))

	// On an update where prior key exists in olds, DISABLE preserves the prior checked key.
	disableUpdateResp, err := client.Check(t.Context(), plugin.CheckRequest{
		URN:       itemURN,
		OldInputs: property.NewMap(map[string]property.Value{"key": property.New("prior-key"), "value": property.New("v1")}),
		NewInputs: property.NewMap(map[string]property.Value{"value": property.New("v2")}),
		Autonaming: &plugin.AutonamingOptions{
			Mode: plugin.AutonamingModeDisabled,
		},
	})
	require.NoError(t, err)
	require.Empty(t, disableUpdateResp.Failures)
	assert.Equal(t, property.New("prior-key"), disableUpdateResp.Properties.Get("key"))
}

// Verifies List pagination (fixed limit across continuations, page_size, empty pages,
// negative-limit rejection, direct Read import round-trips, unknown query -> Computed,
// and unknown provider config short-circuiting).
func TestResourceListPaginationAndImportRoundtrip(t *testing.T) {
	t.Parallel()

	store := refprovider.NewStore()
	store.PutItem("default", "default/item-1", refprovider.ItemRecord{
		Key: "k1", Value: "v1", HasTag: true, Tag: "prod", ETag: "etag-1",
	})
	store.PutItem("default", "default/item-2", refprovider.ItemRecord{
		Key: "k2", Value: "v2", HasTag: true, Tag: "prod", ETag: "etag-2",
	})
	store.PutItem("default", "default/item-3", refprovider.ItemRecord{
		Key: "k3", Value: "v3", HasTag: true, Tag: "prod", ETag: "etag-3",
	})
	store.PutItem("default", "default/item-4", refprovider.ItemRecord{
		Key: "k4", Value: "v4", HasTag: true, Tag: "dev", ETag: "etag-4",
	})

	client, err := serveRefProvider(t, refprovider.New(store))
	require.NoError(t, err)
	_, err = client.Handshake(t.Context(), plugin.ProviderHandshakeRequest{})
	require.NoError(t, err)
	provType := providers.MakeProviderType("kv")
	provURN := resource.NewURN("s", "p", "", provType, "default")
	provName := "default"
	_, err = client.Configure(t.Context(), plugin.ConfigureRequest{
		URN:    &provURN,
		Name:   &provName,
		Type:   &provType,
		Inputs: defaultKVConfig(),
	})
	require.NoError(t, err)

	drain := func(stream *plugin.ListStream) ([]plugin.ListResult, error) {
		var results []plugin.ListResult
		for res, err := range stream.Items {
			if err != nil {
				return results, err
			}
			results = append(results, res)
		}
		return results, nil
	}

	prodQuery := property.NewMap(map[string]property.Value{"tag": property.New("prod")})

	// Page 1: limit=2, page_size=1 yields 1 Result + continuation token.
	page1Stream, err := client.List(t.Context(), plugin.ListRequest{
		Token:    "kv:index:Item",
		Query:    prodQuery,
		Limit:    2,
		PageSize: 1,
	})
	require.NoError(t, err)
	page1, err := drain(page1Stream)
	require.NoError(t, err)
	assert.False(t, page1Stream.Computed)
	require.Len(t, page1, 1)
	assert.Equal(t, resource.ID("default/item-1"), page1[0].ID)
	assert.Equal(t, "k1", page1[0].Name)
	require.NotEmpty(t, page1Stream.ContinuationToken)

	// Changing limit on a continuation page must be rejected with InvalidArgument.
	badLimitStream, err := client.List(t.Context(), plugin.ListRequest{
		Token:             "kv:index:Item",
		Query:             prodQuery,
		Limit:             1,
		PageSize:          1,
		ContinuationToken: page1Stream.ContinuationToken,
	})
	require.NoError(t, err)
	_, err = drain(badLimitStream)
	require.ErrorContains(t, err, "does not match initial limit")

	// Page 2: repeating original (token, query, limit=2) returns the 2nd item and ends enumeration.
	page2Stream, err := client.List(t.Context(), plugin.ListRequest{
		Token:             "kv:index:Item",
		Query:             prodQuery,
		Limit:             2,
		PageSize:          1,
		ContinuationToken: page1Stream.ContinuationToken,
	})
	require.NoError(t, err)
	page2, err := drain(page2Stream)
	require.NoError(t, err)
	assert.False(t, page2Stream.Computed)
	require.Len(t, page2, 1)
	assert.Equal(t, resource.ID("default/item-2"), page2[0].ID)
	assert.Empty(t, page2Stream.ContinuationToken, "total limit=2 reached so enumeration must terminate")

	// Every listed Result.ID must round-trip cleanly through an import-style Read (empty state, nil inputs).
	for _, res := range append(page1, page2...) {
		readResp, readErr := client.Read(t.Context(), plugin.ReadRequest{
			URN: resource.NewURN("s", "p", "", "kv:index:Item", "imported"),
			ID:  res.ID,
		})
		require.NoError(t, readErr)
		assert.Equal(t, res.ID, readResp.ID)
		require.NotNil(t, readResp.Outputs)
		require.NotNil(t, readResp.Inputs)
		assert.Equal(t, property.New(res.Name), readResp.Inputs.Get("key"))
	}

	// Empty page: matching zero resources yields empty stream without error or continuation.
	emptyStream, err := client.List(t.Context(), plugin.ListRequest{
		Token: "kv:index:Item",
		Query: property.NewMap(map[string]property.Value{"tag": property.New("nonexistent")}),
	})
	require.NoError(t, err)
	emptyRes, err := drain(emptyStream)
	require.NoError(t, err)
	assert.Empty(t, emptyRes)
	assert.False(t, emptyStream.Computed)
	assert.Empty(t, emptyStream.ContinuationToken)

	// Negative limit is rejected with InvalidArgument.
	negStream, err := client.List(t.Context(), plugin.ListRequest{
		Token: "kv:index:Item",
		Limit: -1,
	})
	require.NoError(t, err)
	_, err = drain(negStream)
	require.ErrorContains(t, err, "non-negative")

	// Unknown query field sent directly on the wire returns a single Computed message alone
	// (tested via raw gRPC client because provider_plugin.go currently omits KeepUnknowns per KD-26).
	rawSrv := refprovider.New(store)
	stop := make(chan bool)
	handle, err := rpcutil.ServeWithOptions(rpcutil.ServeOptions{
		Cancel: stop,
		Init: func(g *grpc.Server) error {
			pulumirpc.RegisterResourceProviderServer(g, rawSrv)
			return nil
		},
	})
	require.NoError(t, err)
	conn, err := grpc.NewClient(
		fmt.Sprintf("127.0.0.1:%d", handle.Port),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = conn.Close()
		close(stop)
		<-handle.Done
	})
	rawClient := pulumirpc.NewResourceProviderClient(conn)
	_, err = rawClient.Configure(t.Context(), &pulumirpc.ConfigureRequest{
		Args: propertyrpc.Marshal(defaultKVConfig()),
	})
	require.NoError(t, err)

	rpcStream, err := rawClient.List(t.Context(), &pulumirpc.ListRequest{
		Token: "kv:index:Item",
		Query: propertyrpc.Marshal(property.NewMap(map[string]property.Value{
			"tag": property.New(property.Computed),
		})),
	})
	require.NoError(t, err)
	firstMsg, err := rpcStream.Recv()
	require.NoError(t, err)
	_, isComputed := firstMsg.GetResponse().(*pulumirpc.ListResponse_Computed_)
	assert.True(t, isComputed, "unknown query filter must return ListResponse.Computed")
	_, err = rpcStream.Recv()
	assert.ErrorIs(t, err, io.EOF, "Computed must be the sole message on the stream")

	// Unknown provider config short-circuits List locally to Computed without calling the provider.
	unknownCfgRec := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	unknownCfgClient, err := serveRefProvider(t, unknownCfgRec)
	require.NoError(t, err)
	_, err = unknownCfgClient.Handshake(t.Context(), plugin.ProviderHandshakeRequest{})
	require.NoError(t, err)
	_, err = unknownCfgClient.Configure(t.Context(), plugin.ConfigureRequest{
		URN:  &provURN,
		Name: &provName,
		Type: &provType,
		Inputs: property.NewMap(map[string]property.Value{
			"namespace": property.New(property.Computed),
			"apiToken":  property.New("tok-1").WithSecret(true),
		}),
	})
	require.NoError(t, err)
	shortCircuitStream, err := unknownCfgClient.List(t.Context(), plugin.ListRequest{
		Token: "kv:index:Item",
	})
	require.NoError(t, err)
	scRes, err := drain(shortCircuitStream)
	require.NoError(t, err)
	assert.Empty(t, scRes)
	assert.True(t, shortCircuitStream.Computed)
	assert.Equal(t, []string{"Handshake"}, unknownCfgRec.rpcNames(),
		"unknown provider config must skip Configure and short-circuit List locally")

	// Verify status code check for unsupported token on raw gRPC.
	badTokStream, err := rawClient.List(t.Context(), &pulumirpc.ListRequest{Token: "kv:index:Unknown"})
	require.NoError(t, err)
	_, err = badTokStream.Recv()
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
}
