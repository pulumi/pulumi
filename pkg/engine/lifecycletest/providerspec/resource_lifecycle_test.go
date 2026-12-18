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
	"encoding/hex"
	"strings"
	"sync"
	"testing"

	"github.com/blang/semver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/engine"
	lt "github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/framework"
	"github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/providerspec/refprovider"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/deploytest"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/asset"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

type itemOpts struct {
	inputs        property.Map
	ignoreChanges []string
	importID      resource.ID
	onOutputs     func(property.Map)
}

func defaultKVConfig() property.Map {
	return property.NewMap(map[string]property.Value{
		"namespace": property.New("default"),
		"apiToken":  property.New("tok-1").WithSecret(true),
	})
}

func runKVItem(
	t *testing.T,
	snap *deploy.Snapshot,
	dryRun bool,
	newServer func() pulumirpc.ResourceProviderServer,
	provInputs property.Map,
	opts itemOpts,
) (*deploy.Snapshot, []string, error) {
	t.Helper()

	v := semver.MustParse("1.0.0")
	loader := deploytest.NewProviderLoader("kv", v, func() (plugin.Provider, error) {
		return serveRefProvider(t, newServer())
	}, deploytest.WithHandshake, deploytest.WithoutGrpc)

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		provResp, err := monitor.RegisterResource(
			providers.MakeProviderType("kv"),
			"kv-prov",
			true,
			deploytest.ResourceOptions{
				Inputs:  provInputs,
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
		resp, err := monitor.RegisterResource("kv:index:Item", "itemA", true, deploytest.ResourceOptions{
			Inputs:        opts.inputs,
			IgnoreChanges: opts.ignoreChanges,
			ImportID:      opts.importID,
			Provider:      provRef.String(),
		})
		if err == nil && opts.onOutputs != nil {
			opts.onOutputs(resp.Outputs)
		}
		return err
	})

	return runKVOp(t, lt.TestOp(engine.Update), snap, dryRun, programF, loader)
}

func runKVOp(
	t *testing.T,
	op lt.TestOp,
	snap *deploy.Snapshot,
	dryRun bool,
	programF deploytest.LanguageRuntimeFactory,
	loader *deploytest.ProviderLoader,
) (*deploy.Snapshot, []string, error) {
	t.Helper()

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:                t,
			SkipDisplayTests: true,
			HostF:            deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loader),
		},
	}

	var (
		diagMu     sync.Mutex
		diagErrors []string
	)
	validate := func(
		_ workspace.Project,
		_ deploy.Target,
		_ engine.JournalEntries,
		events []engine.Event,
		err error,
	) error {
		diagMu.Lock()
		defer diagMu.Unlock()
		for _, evt := range events {
			if evt.Type == engine.DiagEvent {
				payload := evt.Payload().(engine.DiagEventPayload)
				if payload.Severity == diag.Error {
					diagErrors = append(diagErrors, payload.Message)
				}
			}
		}
		return err
	}

	nextSnap, err := op.RunStep(p.GetProject(), p.GetTarget(t, snap), p.Options, dryRun, nil, validate, t.Name())
	return nextSnap, diagErrors, err
}

// Verifies initial Create sends empty olds/oldOutputs to Check, receives a deterministic
// randomSeed-derived default key, and persists ID, checked inputs, and outputs.
func TestResourceLifecycleCreateAndDeterministicCheck(t *testing.T) {
	t.Parallel()

	rec := &recordingServer{ResourceProviderServer: refprovider.New(refprovider.NewStore())}
	snap, _, err := runKVItem(t, nil, false,
		func() pulumirpc.ResourceProviderServer { return rec },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{"value": property.New("hello")}),
		},
	)
	require.NoError(t, err)

	assert.Equal(t, []string{"Handshake", "CheckConfig2", "Configure", "Check", "Create"}, rec.rpcNames())
	checkReqs := rec.getCheckReqs()
	require.Len(t, checkReqs, 1)
	require.NotNil(t, checkReqs[0].GetOlds(), "initial Check must send an empty Struct{}, not nil")
	assert.Empty(t, checkReqs[0].GetOlds().AsMap())
	// Ideal contract omits old_outputs (nil) on create; current engine sends empty Struct{} (KD-13).
	assert.Empty(t, checkReqs[0].GetOldOutputs().AsMap())
	seed := checkReqs[0].GetRandomSeed()
	require.Len(t, seed, 32)

	item := findItemState(t, snap)
	assert.Equal(t, "default/item-1", string(item.ID))
	assert.Equal(t, "itemA-"+hex.EncodeToString(seed)[:8], item.Inputs["key"].StringValue())
	assert.Equal(t, resource.NewProperty("etag-1"), item.Outputs["etag"])
}

// Verifies ignoreChanges resets ignored paths before Check, forwards ignoreChanges to Diff,
// and triggers DIFF_NONE with no Update RPC.
func TestResourceLifecycleUpdateIgnoreChanges(t *testing.T) {
	t.Parallel()

	store := refprovider.NewStore()
	snap1, _, err := runKVItem(t, nil, false,
		func() pulumirpc.ResourceProviderServer { return refprovider.New(store) },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{
				"key":   property.New("k1"),
				"value": property.New("v1"),
				"tag":   property.New("old-tag"),
			}),
		},
	)
	require.NoError(t, err)

	rec := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	snap2, _, err := runKVItem(t, snap1, false,
		func() pulumirpc.ResourceProviderServer { return rec },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{
				"key":   property.New("k1"),
				"value": property.New("v1"),
				"tag":   property.New("changed-in-program"),
			}),
			ignoreChanges: []string{"tag"},
		},
	)
	require.NoError(t, err)

	assert.Equal(t, []string{"Handshake", "CheckConfig2", "DiffConfig", "Configure", "Check", "Diff"}, rec.rpcNames())
	checkReqs := rec.getCheckReqs()
	require.Len(t, checkReqs, 1)
	assert.Equal(t, "old-tag", checkReqs[0].GetNews().AsMap()["tag"], "engine must reset ignoreChanges before Check")
	oldOutputs := checkReqs[0].GetOldOutputs().AsMap()
	assert.Equal(t, "etag-1", oldOutputs["etag"],
		"update Check must populate old_outputs when sends_old_outputs_to_check is advertised")
	assert.Equal(t, "default", oldOutputs["namespace"])
	assert.Equal(t, "old-tag", oldOutputs["tag"])
	diffReqs := rec.getDiffReqs()
	require.Len(t, diffReqs, 1)
	assert.Equal(t, []string{"tag"}, diffReqs[0].GetIgnoreChanges())

	assert.Equal(t, resource.NewProperty("old-tag"), findItemState(t, snap2).Outputs["tag"])
}

// Verifies non-targeted create-before-delete replacement invokes Check twice:
// first with olds + ignoreChanges-reset news, and second with empty olds + raw news.
func TestResourceLifecycleReplaceDoubleCheck(t *testing.T) {
	t.Parallel()

	store := refprovider.NewStore()
	snap1, _, err := runKVItem(t, nil, false,
		func() pulumirpc.ResourceProviderServer { return refprovider.New(store) },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{
				"key":   property.New("k-old"),
				"value": property.New("v1"),
				"tag":   property.New("t1"),
			}),
		},
	)
	require.NoError(t, err)
	oldID := findItemState(t, snap1).ID

	rec := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	snap2, _, err := runKVItem(t, snap1, false,
		func() pulumirpc.ResourceProviderServer { return rec },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{
				"key":   property.New("k-new"),
				"value": property.New("v1"),
				"tag":   property.New("t2"),
			}),
			ignoreChanges: []string{"tag"},
		},
	)
	require.NoError(t, err)

	assert.Equal(t, []string{
		"Handshake", "CheckConfig2", "DiffConfig", "Configure",
		"Check", "Diff", "Check", "Create", "Delete",
	}, rec.rpcNames())

	checkReqs := rec.getCheckReqs()
	require.Len(t, checkReqs, 2)
	assert.Equal(t, "t1", checkReqs[0].GetNews().AsMap()["tag"])
	require.NotNil(t, checkReqs[1].GetOlds(), "replacement re-Check must send an empty Struct{}, not nil")
	assert.Empty(t, checkReqs[1].GetOlds().AsMap())
	// Ideal contract omits old_outputs (nil) on replace; current engine sends empty Struct{} (KD-13).
	assert.Empty(t, checkReqs[1].GetOldOutputs().AsMap())
	assert.Equal(t, "t2", checkReqs[1].GetNews().AsMap()["tag"], "replacement re-Check must receive raw inputs")

	deleteReqs := rec.getDeleteReqs()
	require.Len(t, deleteReqs, 1)
	assert.Equal(t, string(oldID), deleteReqs[0].GetId())

	item2 := findItemState(t, snap2)
	assert.NotEqual(t, oldID, item2.ID)
	assert.Equal(t, resource.NewProperty("k-new"), item2.Outputs["key"])
	assert.Equal(t, resource.NewProperty("t2"), item2.Outputs["tag"])
}

// Verifies Create partial failure (ErrorResourceInitFailed) persists ID, partial outputs,
// and InitErrors into state, and a subsequent update recovers via Update.
func TestResourceLifecycleCreatePartialFailureAndRecovery(t *testing.T) {
	t.Parallel()

	store := refprovider.NewStore()
	snap1, diags, err := runKVItem(t, nil, false,
		func() pulumirpc.ResourceProviderServer { return refprovider.New(store) },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{
				"key":   property.New("k1"),
				"value": property.New("fail-init"),
			}),
		},
	)
	require.ErrorContains(t, err, "BAIL")
	assert.Contains(t, strings.Join(diags, "\n"), "item did not become ready after creation")

	partial := findItemState(t, snap1)
	assert.Equal(t, "default/item-1", string(partial.ID))
	assert.Equal(t, []string{"item did not become ready after creation"}, partial.InitErrors)
	assert.Equal(t, resource.NewProperty("fail-init"), partial.Outputs["value"])
	assert.Equal(t, resource.NewProperty("default"), partial.Outputs["namespace"])
	assert.Equal(t, resource.NewProperty("etag-1"), partial.Outputs["etag"])

	// Next update with identical inputs (DIFF_NONE) still invokes Update because InitErrors is persisted,
	// and clears InitErrors once Update succeeds.
	rec := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	snap2, _, err := runKVItem(t, snap1, false,
		func() pulumirpc.ResourceProviderServer { return rec },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{
				"key":   property.New("k1"),
				"value": property.New("fail-init"),
			}),
		},
	)
	require.NoError(t, err)
	assert.Equal(t, []string{
		"Handshake", "CheckConfig2", "DiffConfig", "Configure", "Check", "Diff", "Update",
	}, rec.rpcNames())

	recovered := findItemState(t, snap2)
	assert.Equal(t, partial.ID, recovered.ID)
	assert.Empty(t, recovered.InitErrors)
	assert.Equal(t, resource.NewProperty("fail-init"), recovered.Outputs["value"])
}

// Verifies Refresh calls Read followed by inverted Diff on out-of-band drift,
// and removes the resource from state when Read returns empty ID.
func TestResourceLifecycleRefreshDriftAndDeletion(t *testing.T) {
	t.Parallel()

	store := refprovider.NewStore()
	snap1, _, err := runKVItem(t, nil, false,
		func() pulumirpc.ResourceProviderServer { return refprovider.New(store) },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{
				"key":   property.New("k1"),
				"value": property.New("v1"),
			}),
		},
	)
	require.NoError(t, err)
	id := string(findItemState(t, snap1).ID)

	// Simulate out-of-band drift in the backend store.
	rec, ok := store.GetItem("default", id)
	require.True(t, ok)
	rec.Value = "drifted"
	store.PutItem("default", id, rec)

	v := semver.MustParse("1.0.0")
	recDrift := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	loaderDrift := deploytest.NewProviderLoader("kv", v, func() (plugin.Provider, error) {
		return serveRefProvider(t, recDrift)
	}, deploytest.WithHandshake, deploytest.WithoutGrpc)

	snap2, _, err := runKVOp(t, lt.TestOp(engine.Refresh), snap1, false, nil, loaderDrift)
	require.NoError(t, err)

	assert.Equal(t, []string{"Handshake", "Configure", "Read", "Diff"}, recDrift.rpcNames())
	diffReqs := recDrift.getDiffReqs()
	require.Len(t, diffReqs, 1)
	// Inverted polarity: refreshed state ("drifted") is olds/oldInputs; pre-refresh ("v1") is news.
	assert.Equal(t, "drifted", diffReqs[0].GetOlds().AsMap()["value"])
	assert.Equal(t, "drifted", diffReqs[0].GetOldInputs().AsMap()["value"])
	assert.Equal(t, "v1", diffReqs[0].GetNews().AsMap()["value"])
	assert.Equal(t, resource.NewProperty("drifted"), findItemState(t, snap2).Outputs["value"])

	// Simulate out-of-band deletion: Read returns empty ID and engine deletes resource without Diff/Delete.
	store.DeleteItem("default", id)
	recDel := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	loaderDel := deploytest.NewProviderLoader("kv", v, func() (plugin.Provider, error) {
		return serveRefProvider(t, recDel)
	}, deploytest.WithHandshake, deploytest.WithoutGrpc)

	snap3, _, err := runKVOp(t, lt.TestOp(engine.Refresh), snap2, false, nil, loaderDel)
	require.NoError(t, err)
	assert.Equal(t, []string{"Handshake", "Configure", "Read"}, recDel.rpcNames())
	for _, r := range snap3.Resources {
		assert.NotEqual(t, "kv:index:Item", string(r.Type), "deleted item should be removed from state")
	}
}

// Verifies program-level import (Read -> Check -> Diff) and Destroy (Configure -> Delete).
func TestResourceLifecycleProgramImportAndDestroy(t *testing.T) {
	t.Parallel()

	store := refprovider.NewStore()
	store.PutItem("default", "default/existing-99", refprovider.ItemRecord{
		Key:   "k-existing",
		Value: "pre-existing",
		ETag:  "etag-99",
	})

	recImp := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	snap1, _, err := runKVItem(t, nil, false,
		func() pulumirpc.ResourceProviderServer { return recImp },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{
				"key":   property.New("k-existing"),
				"value": property.New("pre-existing"),
			}),
			importID: "default/existing-99",
		},
	)
	require.NoError(t, err)

	// Program-level import with matching inputs calls Read -> Check -> Diff and no Create/Update.
	assert.Equal(t, []string{"Handshake", "CheckConfig2", "Configure", "Read", "Check", "Diff"}, recImp.rpcNames())
	readReqs := recImp.getReadReqs()
	require.Len(t, readReqs, 1)
	assert.Equal(t, "default/existing-99", readReqs[0].GetId())
	assert.Empty(t, readReqs[0].GetProperties().AsMap())
	assert.Nil(t, readReqs[0].GetInputs())

	imported := findItemState(t, snap1)
	assert.Equal(t, "default/existing-99", string(imported.ID))

	// Destroy configures the provider from state (skipping CheckConfig2/DiffConfig) and calls Delete.
	v := semver.MustParse("1.0.0")
	recDst := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	loaderDst := deploytest.NewProviderLoader("kv", v, func() (plugin.Provider, error) {
		return serveRefProvider(t, recDst)
	}, deploytest.WithHandshake, deploytest.WithoutGrpc)

	_, _, err = runKVOp(t, lt.TestOp(engine.Destroy), snap1, false, nil, loaderDst)
	require.NoError(t, err)
	assert.Equal(t, []string{"Handshake", "Configure", "Delete"}, recDst.rpcNames())
	_, stillExists := store.GetItem("default", "default/existing-99")
	assert.False(t, stillExists)
}

// Verifies Read preserves secret metadata on key and returns hash-only Asset envelopes that
// the engine restores by hash, so Refresh followed by an unchanged Update produces DIFF_NONE.
func TestResourceLifecycleRefreshPreservesSecretKeyAndAsset(t *testing.T) {
	t.Parallel()

	store := refprovider.NewStore()
	a1, err := asset.FromText("secret-asset-body")
	require.NoError(t, err)

	inputs := property.NewMap(map[string]property.Value{
		"key":     property.New("secret-key").WithSecret(true),
		"value":   property.New("v1"),
		"content": property.New(a1),
	})

	snap1, _, err := runKVItem(t, nil, false,
		func() pulumirpc.ResourceProviderServer { return refprovider.New(store) },
		defaultKVConfig(),
		itemOpts{inputs: inputs},
	)
	require.NoError(t, err)

	v := semver.MustParse("1.0.0")
	recRef := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	loaderRef := deploytest.NewProviderLoader("kv", v, func() (plugin.Provider, error) {
		return serveRefProvider(t, recRef)
	}, deploytest.WithHandshake, deploytest.WithoutGrpc)

	snap2, _, err := runKVOp(t, lt.TestOp(engine.Refresh), snap1, false, nil, loaderRef)
	require.NoError(t, err)
	assert.Equal(t, []string{"Handshake", "Configure", "Read", "Diff"}, recRef.rpcNames())

	readReqs := recRef.getReadReqs()
	require.Len(t, readReqs, 1)
	for name, fields := range map[string]map[string]any{
		"Read.properties": readReqs[0].GetProperties().AsMap(),
		"Read.inputs":     readReqs[0].GetInputs().AsMap(),
	} {
		readContent, ok := fields["content"].(map[string]any)
		require.True(t, ok, "%s must contain asset envelope", name)
		assert.Equal(t, a1.Hash, readContent["hash"], "%s must carry asset hash", name)
		assert.NotContains(t, readContent, "text", "%s must elide literal asset text", name)
	}

	refreshed := findItemState(t, snap2)
	assert.True(t, refreshed.Inputs["key"].IsSecret(), "refresh must preserve key secretness")
	assert.True(t, refreshed.Outputs["key"].IsSecret(), "refresh must preserve output key secretness")
	require.True(t, refreshed.Outputs["content"].IsAsset())
	assert.Equal(t, "secret-asset-body", refreshed.Outputs["content"].AssetValue().Text,
		"engine must restore elided asset contents from prior state by hash")

	// Unchanged update after refresh must produce DIFF_NONE with no Update or Replace.
	recUp := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	_, _, err = runKVItem(t, snap2, false,
		func() pulumirpc.ResourceProviderServer { return recUp },
		defaultKVConfig(),
		itemOpts{inputs: inputs},
	)
	require.NoError(t, err)
	assert.Equal(t, []string{"Handshake", "CheckConfig2", "DiffConfig", "Configure", "Check", "Diff"}, recUp.rpcNames())
}

// Verifies toggling secrecy on an unchanged immutable key updates in place rather than replacing,
// and that invalid optional input types (tag, content) are rejected by Check.
func TestResourceLifecycleSecretKeyToggleAndOptionalValidation(t *testing.T) {
	t.Parallel()

	store := refprovider.NewStore()
	snap1, _, err := runKVItem(t, nil, false,
		func() pulumirpc.ResourceProviderServer { return refprovider.New(store) },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{
				"key":   property.New("k1"),
				"value": property.New("v1"),
			}),
		},
	)
	require.NoError(t, err)
	id1 := findItemState(t, snap1).ID

	// Wrapping the same physical key in a secret updates in place without replacing the item.
	rec := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	snap2, _, err := runKVItem(t, snap1, false,
		func() pulumirpc.ResourceProviderServer { return rec },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{
				"key":   property.New("k1").WithSecret(true),
				"value": property.New("v1"),
			}),
		},
	)
	require.NoError(t, err)
	assert.Equal(t, []string{
		"Handshake", "CheckConfig2", "DiffConfig", "Configure", "Check", "Diff", "Update",
	}, rec.rpcNames())
	item2 := findItemState(t, snap2)
	assert.Equal(t, id1, item2.ID, "secret-annotation toggle on unchanged key must not replace resource")
	assert.True(t, item2.Outputs["key"].IsSecret())

	// Invalid optional tag and content types must fail Check before Create.
	recBad := &recordingServer{ResourceProviderServer: refprovider.New(refprovider.NewStore())}
	_, diags, err := runKVItem(t, nil, false,
		func() pulumirpc.ResourceProviderServer { return recBad },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{
				"value":   property.New("v1"),
				"tag":     property.New(42.0),
				"content": property.New("not-an-asset"),
			}),
		},
	)
	require.ErrorContains(t, err, "BAIL")
	joined := strings.Join(diags, "\n")
	assert.Contains(t, joined, `"tag" must be a string`)
	assert.Contains(t, joined, `"content" must be an Asset`)
	assert.Equal(t, []string{"Handshake", "CheckConfig2", "Configure", "Check"}, recBad.rpcNames())
}
