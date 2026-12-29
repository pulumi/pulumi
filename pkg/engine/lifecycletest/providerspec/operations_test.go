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
	"testing"

	"github.com/blang/semver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/engine"
	lt "github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/framework"
	"github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/providerspec/refprovider"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/deploytest"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/sig"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

// Verifies external Read (Resource.get) duplicates inputs into ReadRequest.properties and inputs,
// skips Read during preview when ID is Unknown, relinquishes a managed resource with matching ID
// without deleting it, and drops external resources without calling Delete.
func TestOperationsExternalReadSkipAndRelinquish(t *testing.T) {
	t.Parallel()

	store := refprovider.NewStore()
	v := semver.MustParse("1.0.0")

	// Step 1: Create a normal managed item.
	snap1, _, err := runKVItem(t, nil, false,
		func() pulumirpc.ResourceProviderServer { return refprovider.New(store) },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{
				"key":   property.New("k-ext"),
				"value": property.New("v1"),
			}),
		},
	)
	require.NoError(t, err)
	managedID := findItemState(t, snap1).ID
	require.NotEmpty(t, managedID)

	// Step 2: Preview external Read with Unknown ID must skip the Read RPC completely.
	recSkip := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	loaderSkip := deploytest.NewProviderLoader("kv", v, func() (plugin.Provider, error) {
		return serveRefProvider(t, recSkip)
	}, deploytest.WithHandshake, deploytest.WithoutGrpc)

	var previewReadOuts property.Map
	progUnknownRead := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		provResp, err := monitor.RegisterResource(
			providers.MakeProviderType("kv"), "kv-prov", true,
			deploytest.ResourceOptions{Inputs: defaultKVConfig(), Version: v.String()},
		)
		if err != nil {
			return err
		}
		provRef, err := providers.NewReference(provResp.URN, provResp.ID)
		if err != nil {
			return err
		}
		_, outs, err := monitor.ReadResource(
			"kv:index:Item", "extItem", resource.ID(sig.UnknownStringValue), "",
			property.NewMap(map[string]property.Value{"tag": property.New("hint")}),
			provRef.String(), v.String(), "", nil, "", "",
		)
		previewReadOuts = outs
		return err
	})
	_, _, err = runKVOp(t, lt.TestOp(engine.Update), nil, true, progUnknownRead, loaderSkip)
	require.NoError(t, err)
	assert.Empty(t, recSkip.getReadReqs(), "ReadStep with Unknown ID must skip provider Read RPC")
	assert.Equal(t, 0, previewReadOuts.Len())

	// Step 3: Relinquish managed itemA into an external resource (same URN and same ID) without deleting it.
	recRelinquish := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	loaderRelinquish := deploytest.NewProviderLoader("kv", v, func() (plugin.Provider, error) {
		return serveRefProvider(t, recRelinquish)
	}, deploytest.WithHandshake, deploytest.WithoutGrpc)

	progRelinquish := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		provResp, err := monitor.RegisterResource(
			providers.MakeProviderType("kv"), "kv-prov", true,
			deploytest.ResourceOptions{Inputs: defaultKVConfig(), Version: v.String()},
		)
		if err != nil {
			return err
		}
		provRef, err := providers.NewReference(provResp.URN, provResp.ID)
		if err != nil {
			return err
		}
		_, _, err = monitor.ReadResource(
			"kv:index:Item", "itemA", managedID, "",
			property.NewMap(map[string]property.Value{"tag": property.New("hint")}),
			provRef.String(), v.String(), "", nil, "", "",
		)
		return err
	})
	snap2, _, err := runKVOp(t, lt.TestOp(engine.Update), snap1, false, progRelinquish, loaderRelinquish)
	require.NoError(t, err)
	assert.Empty(t, recRelinquish.getDeleteReqs(), "relinquish with matching ID must not delete the physical resource")

	readReqs := recRelinquish.getReadReqs()
	require.Len(t, readReqs, 1)
	assert.Equal(t, "hint", readReqs[0].GetInputs().AsMap()["tag"], "ReadStep must pass caller inputs")
	assert.Equal(t, "hint", readReqs[0].GetProperties().AsMap()["tag"],
		"ReadStep duplicates caller inputs into ReadRequest.properties for v1 compatibility")

	extState := findItemState(t, snap2)
	assert.True(t, extState.External, "relinquished resource must be marked External in state")
	assert.Equal(t, managedID, extState.ID)
	_, stillInStore := store.GetItem("default", string(managedID))
	assert.True(t, stillInStore, "physical item must still exist after relinquish")

	// Step 4: Destroying the stack with an external resource must NOT call Delete on the provider.
	recDestroy := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	loaderDestroy := deploytest.NewProviderLoader("kv", v, func() (plugin.Provider, error) {
		return serveRefProvider(t, recDestroy)
	}, deploytest.WithHandshake, deploytest.WithoutGrpc)
	_, _, err = runKVOp(t, lt.TestOp(engine.Destroy), snap2, false, nil, loaderDestroy)
	require.NoError(t, err)
	assert.Empty(t, recDestroy.getDeleteReqs(), "destroying an external resource must never call Delete")
	_, stillInStore = store.GetItem("default", string(managedID))
	assert.True(t, stillInStore, "physical item must survive destroy when External")
}
