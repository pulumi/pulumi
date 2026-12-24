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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/providerspec/refprovider"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/asset"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/sig"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

// Verifies plain null, secret-wrapped null, and secret string values are preserved
// verbatim on the wire across Check and Create when accept_secrets is negotiated.
func TestWireNullAndSecretRoundtrip(t *testing.T) {
	t.Parallel()

	rec := &recordingServer{ResourceProviderServer: refprovider.New(refprovider.NewStore())}
	snap, _, err := runKVItem(t, nil, false,
		func() pulumirpc.ResourceProviderServer { return rec },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{
				"value":   property.New("top-secret").WithSecret(true),
				"tag":     property.Value{}.WithSecret(true),
				"content": {},
			}),
		},
	)
	require.NoError(t, err)

	wantSecretVal := map[string]any{sig.Key: sig.Secret, "value": "top-secret"}
	wantSecretNull := map[string]any{sig.Key: sig.Secret, "value": nil}

	checkReqs := rec.getCheckReqs()
	require.Len(t, checkReqs, 1)
	checkNews := checkReqs[0].GetNews().AsMap()
	assert.Equal(t, wantSecretVal, checkNews["value"])
	assert.Equal(t, wantSecretNull, checkNews["tag"])
	val, hasPlainNull := checkNews["content"]
	assert.True(t, hasPlainNull)
	assert.Nil(t, val)

	createReqs := rec.getCreateReqs()
	require.Len(t, createReqs, 1)
	createProps := createReqs[0].GetProperties().AsMap()
	assert.Equal(t, wantSecretVal, createProps["value"])
	assert.Equal(t, wantSecretNull, createProps["tag"])
	createNullVal, hasCreatePlainNull := createProps["content"]
	assert.True(t, hasCreatePlainNull)
	assert.Nil(t, createNullVal)

	item := findItemState(t, snap)
	assert.True(t, item.Outputs["value"].IsSecret())
	assert.True(t, item.Outputs["tag"].IsSecret())
	assert.True(t, item.Outputs["tag"].SecretValue().Element.IsNull())
	plainOut, hasPlainOut := item.Outputs["content"]
	require.True(t, hasPlainOut)
	assert.False(t, plainOut.IsSecret())
	assert.True(t, plainOut.IsNull())
}

// Verifies Unknown values pass through Check and Create(preview=true), and that
// refprovider returns Unknown for server-computed outputs during preview.
func TestWirePreviewUnknowns(t *testing.T) {
	t.Parallel()

	var previewOutputs property.Map
	rec := &recordingServer{ResourceProviderServer: refprovider.New(refprovider.NewStore())}
	_, _, err := runKVItem(t, nil, true,
		func() pulumirpc.ResourceProviderServer { return rec },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{
				"value": property.New(property.Computed),
			}),
			onOutputs: func(outs property.Map) { previewOutputs = outs },
		},
	)
	require.NoError(t, err)

	assert.Equal(t, []string{"Handshake", "CheckConfig2", "Configure", "Check", "Create"}, rec.rpcNames())
	checkReqs := rec.getCheckReqs()
	require.Len(t, checkReqs, 1)
	assert.Equal(t, sig.UnknownStringValue, checkReqs[0].GetNews().AsMap()["value"])
	createReqs := rec.getCreateReqs()
	require.Len(t, createReqs, 1)
	assert.True(t, createReqs[0].GetPreview())
	assert.Equal(t, sig.UnknownStringValue, createReqs[0].GetProperties().AsMap()["value"])

	etag, hasETag := previewOutputs.GetOk("etag")
	require.True(t, hasETag, "preview response must include etag")
	assert.True(t, etag.IsComputed(), "server-computed etag must be Unknown during preview")
}

// Verifies asset contents are elided to hash-only envelopes on Diff and Update.olds/oldInputs
// while Update.news carries full contents, and hash comparison detects unchanged vs. changed assets.
func TestWireAssetElisionOnDiffAndUpdate(t *testing.T) {
	t.Parallel()

	store := refprovider.NewStore()
	a1, err := asset.FromText("hello-v1")
	require.NoError(t, err)
	a2, err := asset.FromText("hello-v2")
	require.NoError(t, err)

	// Initial create with asset a1.
	snap1, _, err := runKVItem(t, nil, false,
		func() pulumirpc.ResourceProviderServer { return refprovider.New(store) },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{
				"value":   property.New("v1"),
				"content": property.New(a1),
			}),
		},
	)
	require.NoError(t, err)

	// Second update with identical asset a1: Diff receives elided asset (hash only, no text) and returns DIFF_NONE.
	recSame := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	_, _, err = runKVItem(t, snap1, false,
		func() pulumirpc.ResourceProviderServer { return recSame },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{
				"value":   property.New("v1"),
				"content": property.New(a1),
			}),
		},
	)
	require.NoError(t, err)
	assert.Equal(t, []string{"Handshake", "CheckConfig2", "DiffConfig", "Configure", "Check", "Diff"}, recSame.rpcNames())
	diffReqs := recSame.getDiffReqs()
	require.Len(t, diffReqs, 1)
	for name, fields := range map[string]map[string]any{
		"Diff.olds":       diffReqs[0].GetOlds().AsMap(),
		"Diff.old_inputs": diffReqs[0].GetOldInputs().AsMap(),
		"Diff.news":       diffReqs[0].GetNews().AsMap(),
	} {
		diffContent, ok := fields["content"].(map[string]any)
		require.True(t, ok, "%s must contain asset envelope", name)
		assert.Equal(t, a1.Hash, diffContent["hash"], "%s must carry asset hash", name)
		assert.NotContains(t, diffContent, "text", "%s must elide literal asset text", name)
	}

	// Third update with changed asset a2: Update.olds/old_inputs are elided, Update.news carries literal text.
	recUpd := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	_, _, err = runKVItem(t, snap1, false,
		func() pulumirpc.ResourceProviderServer { return recUpd },
		defaultKVConfig(),
		itemOpts{
			inputs: property.NewMap(map[string]property.Value{
				"value":   property.New("v1"),
				"content": property.New(a2),
			}),
		},
	)
	require.NoError(t, err)
	updateReqs := recUpd.getUpdateReqs()
	require.Len(t, updateReqs, 1)
	for name, fields := range map[string]map[string]any{
		"Update.olds":       updateReqs[0].GetOlds().AsMap(),
		"Update.old_inputs": updateReqs[0].GetOldInputs().AsMap(),
	} {
		updOldContent, ok := fields["content"].(map[string]any)
		require.True(t, ok, "%s must contain asset envelope", name)
		assert.Equal(t, a1.Hash, updOldContent["hash"], "%s must carry asset hash", name)
		assert.NotContains(t, updOldContent, "text", "%s must elide literal asset text", name)
	}
	updNewContent, ok := updateReqs[0].GetNews().AsMap()["content"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "hello-v2", updNewContent["text"], "Update.news must include full asset text")
}
