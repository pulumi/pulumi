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

//nolint:lll
package stack

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"

	"github.com/blang/semver"
	combinations "github.com/mxschmitt/golang-combinations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	resource_testing "github.com/pulumi/pulumi/pkg/v3/resource/testing"
	"github.com/pulumi/pulumi/pkg/v3/secrets"
	"github.com/pulumi/pulumi/pkg/v3/secrets/b64"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	rasset "github.com/pulumi/pulumi/sdk/v3/go/common/resource/asset"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
)

// TestDeploymentSerialization creates a basic snapshot of a given resource state.
func TestDeploymentSerialization(t *testing.T) {
	t.Parallel()
	res := pkgresource.NewState{
		Type: tokens.Type("Test"),
		URN: resource.NewURN(
			tokens.QName("test"),
			tokens.PackageName("resource/test"),
			tokens.Type(""),
			tokens.Type("Test"),
			"resource-x",
		),
		Custom: true,
		Delete: false,
		ID:     resource.ID("test-resource-x"),
		Inputs: resource.FromResourcePropertyMap(resource.NewPropertyMapFromMap(map[string]any{
			"in-nil":         nil,
			"in-bool":        true,
			"in-float64":     float64(1.5),
			"in-string":      "lumilumilo",
			"in-array":       []any{"a", true, float64(32)},
			"in-empty-array": []any{},
			"in-map": map[string]any{
				"a": true,
				"b": float64(88),
				"c": "c-see-saw",
				"d": "d-dee-daw",
			},
			"in-empty-map":                            map[string]any{},
			"in-component-resource-reference":         resource.MakeComponentResourceReference("urn", "1.2.3").V,
			"in-custom-resource-reference":            resource.MakeCustomResourceReference("urn2", "id", "2.3.4").V,
			"in-custom-resource-reference-unknown-id": resource.MakeCustomResourceReference("urn3", "", "3.4.5").V,
		})),
		Outputs: resource.FromResourcePropertyMap(resource.NewPropertyMapFromMap(map[string]any{
			"out-nil":         nil,
			"out-bool":        false,
			"out-float64":     float64(76),
			"out-string":      "loyolumiloom",
			"out-array":       []any{false, "zzxx"},
			"out-empty-array": []any{},
			"out-map": map[string]any{
				"x": false,
				"y": "z-zee-zaw",
				"z": float64(999.9),
			},
			"out-empty-map": map[string]any{},
		})),
		Parent:   "",
		Protect:  false,
		Taint:    false,
		External: false,
		Dependencies: []resource.URN{
			resource.URN("foo:bar:baz"),
			resource.URN("foo:bar:boo"),
		},
		InitErrors:              []string{},
		Provider:                "",
		PropertyDependencies:    nil,
		PendingReplacement:      false,
		AdditionalSecretOutputs: nil,
		Aliases:                 nil,
		CustomTimeouts:          nil,
		ImportID:                "",
		RetainOnDelete:          false,
		DeletedWith:             "",
		ReplaceWith:             nil,
		Created:                 nil,
		Modified:                nil,
		SourcePosition:          "",
		HideDiff:                nil,
		StackTrace:              nil,
		IgnoreChanges:           nil,
		ReplaceOnChanges:        nil,
		ReplacementTrigger:      property.Value{},
		RefreshBeforeUpdate:     false,
		ViewOf:                  "",
		ResourceHooks: map[resource.HookType][]string{
			resource.BeforeCreate: {"hook1"},
			resource.AfterDelete:  {"hook2"},
		},
		SnippetID: "",
	}.Make()
	dep, _, err := SerializeResource(t.Context(), res, config.NopEncrypter, false /* showSecrets */)
	require.NoError(t, err)

	// assert some things about the deployment record:
	require.NotNil(t, dep)
	require.NotNil(t, dep.ID)
	assert.Equal(t, resource.ID("test-resource-x"), dep.ID)
	assert.Equal(t, tokens.Type("Test"), dep.Type)
	require.Len(t, dep.Dependencies, 2)
	assert.Equal(t, resource.URN("foo:bar:baz"), dep.Dependencies[0])
	assert.Equal(t, resource.URN("foo:bar:boo"), dep.Dependencies[1])
	assert.Equal(t, map[resource.HookType][]string{
		"BeforeCreate": {"hook1"},
		"AfterDelete":  {"hook2"},
	}, dep.ResourceHooks)

	// assert some things about the inputs:
	require.NotNil(t, dep.Inputs)
	assert.Nil(t, dep.Inputs["in-nil"])
	require.NotNil(t, dep.Inputs["in-bool"])
	assert.True(t, dep.Inputs["in-bool"].(bool))
	require.NotNil(t, dep.Inputs["in-float64"])
	assert.Equal(t, float64(1.5), dep.Inputs["in-float64"].(float64))
	require.NotNil(t, dep.Inputs["in-string"])
	assert.Equal(t, "lumilumilo", dep.Inputs["in-string"].(string))
	require.NotNil(t, dep.Inputs["in-array"])
	require.Len(t, dep.Inputs["in-array"].([]any), 3)
	assert.Equal(t, "a", dep.Inputs["in-array"].([]any)[0])
	assert.Equal(t, true, dep.Inputs["in-array"].([]any)[1])
	assert.Equal(t, float64(32), dep.Inputs["in-array"].([]any)[2])
	require.NotNil(t, dep.Inputs["in-empty-array"])
	assert.Empty(t, dep.Inputs["in-empty-array"].([]any))
	require.NotNil(t, dep.Inputs["in-map"])
	inmap := dep.Inputs["in-map"].(map[string]any)
	require.Len(t, inmap, 4)
	require.NotNil(t, inmap["a"])
	assert.Equal(t, true, inmap["a"].(bool))
	require.NotNil(t, inmap["b"])
	assert.Equal(t, float64(88), inmap["b"].(float64))
	require.NotNil(t, inmap["c"])
	assert.Equal(t, "c-see-saw", inmap["c"].(string))
	require.NotNil(t, inmap["d"])
	assert.Equal(t, "d-dee-daw", inmap["d"].(string))
	require.NotNil(t, dep.Inputs["in-empty-map"])
	assert.Empty(t, dep.Inputs["in-empty-map"].(map[string]any))
	assert.Equal(t, map[string]any{
		resource.SigKey:  resource.ResourceReferenceSig,
		"urn":            "urn",
		"packageVersion": "1.2.3",
	}, dep.Inputs["in-component-resource-reference"])
	assert.Equal(t, map[string]any{
		resource.SigKey:  resource.ResourceReferenceSig,
		"urn":            "urn2",
		"id":             "id",
		"packageVersion": "2.3.4",
	}, dep.Inputs["in-custom-resource-reference"])
	assert.Equal(t, map[string]any{
		resource.SigKey:  resource.ResourceReferenceSig,
		"urn":            "urn3",
		"id":             "",
		"packageVersion": "3.4.5",
	}, dep.Inputs["in-custom-resource-reference-unknown-id"])

	// assert some things about the outputs:
	require.NotNil(t, dep.Outputs)
	assert.Nil(t, dep.Outputs["out-nil"])
	require.NotNil(t, dep.Outputs["out-bool"])
	assert.False(t, dep.Outputs["out-bool"].(bool))
	require.NotNil(t, dep.Outputs["out-float64"])
	assert.Equal(t, float64(76), dep.Outputs["out-float64"].(float64))
	require.NotNil(t, dep.Outputs["out-string"])
	assert.Equal(t, "loyolumiloom", dep.Outputs["out-string"].(string))
	require.NotNil(t, dep.Outputs["out-array"])
	require.Len(t, dep.Outputs["out-array"].([]any), 2)
	assert.Equal(t, false, dep.Outputs["out-array"].([]any)[0])
	assert.Equal(t, "zzxx", dep.Outputs["out-array"].([]any)[1])
	require.NotNil(t, dep.Outputs["out-empty-array"])
	assert.Empty(t, dep.Outputs["out-empty-array"].([]any))
	require.NotNil(t, dep.Outputs["out-map"])
	outmap := dep.Outputs["out-map"].(map[string]any)
	require.Len(t, outmap, 3)
	require.NotNil(t, outmap["x"])
	assert.Equal(t, false, outmap["x"].(bool))
	require.NotNil(t, outmap["y"])
	assert.Equal(t, "z-zee-zaw", outmap["y"].(string))
	require.NotNil(t, outmap["z"])
	assert.Equal(t, float64(999.9), outmap["z"].(float64))
	require.NotNil(t, dep.Outputs["out-empty-map"])
	assert.Empty(t, dep.Outputs["out-empty-map"].(map[string]any))
}

// TestSerializeDeploymentWithMetadata tests that the appropriate version and features are used when
// serializing a deployment.
func TestSerializeDeploymentWithMetadata(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	tests := []struct {
		name             string
		resources        []*pkgresource.State
		snippets         []resource.Snippet
		expectedVersion  int
		expectedFeatures []string
	}{
		{
			name: "v3 deployment with no features",
			resources: []*pkgresource.State{
				{
					URN: "urn1",
				},
			},
			expectedVersion:  3,
			expectedFeatures: nil,
		},
		{
			name: "v4 deployment with snippets",
			resources: []*pkgresource.State{
				{
					URN: "urn1",
				},
			},
			snippets: []resource.Snippet{
				{
					UUID: "f32e0379-9985-5781-b5cb-9c053a8bb890",
					Name: "r", Type: "pkgA:index:res",
					Descriptor: resource.PackageDescriptor{Name: "pkgA"},
					Code:       `propA = true`,
				},
			},
			expectedVersion:  4,
			expectedFeatures: []string{snippetsFeature},
		},
		{
			name: "v4 deployment with refreshBeforeUpdate",
			resources: []*pkgresource.State{
				{
					URN:                 "urn1",
					RefreshBeforeUpdate: true,
				},
			},
			expectedVersion:  4,
			expectedFeatures: []string{"refreshBeforeUpdate"},
		},
		{
			name: "v4 deployment with views",
			resources: []*pkgresource.State{
				{
					URN: "urn1",
				},
				{
					URN:    "urn2",
					Parent: "urn1",
					ViewOf: "urn1",
				},
			},
			expectedVersion:  4,
			expectedFeatures: []string{"views"},
		},
		{
			name: "v4 deployment with hooks",
			resources: []*pkgresource.State{
				{
					URN: "urn1",
					ResourceHooks: map[resource.HookType][]string{
						resource.AfterCreate: {"hook1"},
					},
				},
			},
			expectedVersion:  4,
			expectedFeatures: []string{"hooks"},
		},
		{
			name: "v4 deployment with taint",
			resources: []*pkgresource.State{
				{
					URN:   "urn1",
					Taint: true,
				},
			},
			expectedVersion:  4,
			expectedFeatures: []string{"taint"},
		},
		{
			name: "v4 deployment with extension parameterization",
			resources: []*pkgresource.State{
				{
					URN:          "urn1",
					ExtensionRef: "ref-1",
				},
			},
			expectedVersion:  4,
			expectedFeatures: []string{"extensionParameterization"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			snap := &deploy.Snapshot{
				Resources: tt.resources,
				Snippets:  tt.snippets,
			}
			deployment, version, features, err := SerializeDeploymentWithMetadata(ctx, snap, false)
			require.NoError(t, err)
			require.NotNil(t, deployment)
			assert.Equal(t, tt.expectedVersion, version)
			assert.Equal(t, tt.expectedFeatures, features)

			deployment2, err := SerializeDeployment(ctx, snap, false)
			require.NoError(t, err)
			require.NotNil(t, deployment2)
			assert.Equal(t, deployment, deployment2)

			untypedDeployment, err := SerializeUntypedDeployment(ctx, snap, nil /*opts*/)
			require.NoError(t, err)
			require.NotNil(t, untypedDeployment)
			assert.Equal(t, tt.expectedVersion, untypedDeployment.Version)
			assert.Equal(t, tt.expectedFeatures, untypedDeployment.Features)

			deploymentJSON, err := json.Marshal(deployment)
			require.NoError(t, err)
			require.NotNil(t, deploymentJSON)
			assert.Equal(t, json.RawMessage(deploymentJSON), untypedDeployment.Deployment)
		})
	}
}

func TestLoadTooNewDeployment(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	untypedDeployment := &apitype.UntypedDeployment{
		Version: DeploymentSchemaVersionLatest + 1,
	}

	deployment, err := DeserializeUntypedDeployment(ctx, untypedDeployment, b64.Base64SecretsProvider)
	assert.Nil(t, deployment)
	assert.Error(t, err) //nolint:forbidigo // pre-existing
	assert.Equal(t, ErrDeploymentSchemaVersionTooNew, err)
}

func TestLoadTooOldDeployment(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	untypedDeployment := &apitype.UntypedDeployment{
		Version: DeploymentSchemaVersionOldestSupported - 1,
	}

	deployment, err := DeserializeUntypedDeployment(ctx, untypedDeployment, b64.Base64SecretsProvider)
	assert.Nil(t, deployment)
	assert.Error(t, err) //nolint:forbidigo // pre-existing
	assert.Equal(t, ErrDeploymentSchemaVersionTooOld, err)
}

// TestUnsupportedFeature tests that an unsupported feature in the deployment errors as expected.
func TestUnsupportedFeature(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	untypedDeployment := &apitype.UntypedDeployment{
		Version: DeploymentSchemaVersionLatest,
		Features: []string{
			"unsupported-feature",
		},
	}

	deployment, err := DeserializeUntypedDeployment(ctx, untypedDeployment, b64.Base64SecretsProvider)
	require.Nil(t, deployment)
	var expectedErr *ErrDeploymentUnsupportedFeatures
	require.ErrorAs(t, err, &expectedErr)
	require.Equal(t, []string{"unsupported-feature"}, expectedErr.Features)
}

// TestSnippetRoundTrip verifies that snippets attached to a snapshot survive an untyped-deployment
// round trip and that the resulting deployment is gated by the "snippets" feature.
func TestSnippetRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	version := semver.MustParse("1.2.3")
	snap := &deploy.Snapshot{
		Snippets: []resource.Snippet{
			{
				UUID: "89ed2ff3-1139-54c2-b53b-c3d9fb860da6",
				Name: "r1", Type: "pkgA:index:res",
				Descriptor: resource.PackageDescriptor{Name: "pkgA"},
				Code:       `propA = true`,
			},
			{
				UUID: "02c76a6b-a0d6-52bd-888e-ebdc7e44ce99",
				Name: "r2", Type: "pkgB:index:res",
				Descriptor: resource.PackageDescriptor{
					Name:        "pkgB",
					Version:     &version,
					DownloadURL: "https://example/pkgB",
					Parameterization: &resource.ParameterizationDescriptor{
						Name:    "child",
						Version: version,
						Value:   []byte("hello"),
					},
				},
				Code: `propB = "x"`,
				References: map[string]string{
					"comp": "urn:pulumi:dev::proj::pkgA:index:Comp::comp",
				},
			},
		},
	}

	untyped, err := SerializeUntypedDeployment(ctx, snap, nil)
	require.NoError(t, err)
	require.Equal(t, DeploymentSchemaVersionLatest, untyped.Version)
	require.Equal(t, []string{snippetsFeature}, untyped.Features)
	require.NoError(t, ValidateUntypedDeployment(untyped))

	roundTripped, err := DeserializeUntypedDeployment(ctx, untyped, b64.Base64SecretsProvider)
	require.NoError(t, err)
	require.Equal(t, snap.Snippets, roundTripped.Snippets)
}

// TestResourceSnippetIDRoundTrip verifies that a resource carrying a SnippetID round-trips through
// an untyped deployment, passes schema validation, and triggers the "snippets" feature flag even
// when the snapshot has no Snippets attached (the resource is orphaned from a deleted snippet).
func TestResourceSnippetIDRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	const snippetID = "89ed2ff3-1139-54c2-b53b-c3d9fb860da6"
	res := &pkgresource.State{
		Type:   tokens.Type("pkgA:index:res"),
		URN:    resource.NewURN("dev", "proj", "", tokens.Type("pkgA:index:res"), "r1"),
		Custom: true,
		Inputs: property.NewMap(map[string]property.Value{
			"propA": property.New(true),
		}),

		Outputs:   property.Map{},
		SnippetID: snippetID,
	}

	snap := &deploy.Snapshot{Resources: []*pkgresource.State{res}}

	untyped, err := SerializeUntypedDeployment(ctx, snap, nil)
	require.NoError(t, err)
	require.Equal(t, DeploymentSchemaVersionLatest, untyped.Version,
		"presence of SnippetID on a resource should trigger the latest schema version")
	require.Equal(t, []string{snippetsFeature}, untyped.Features,
		"presence of SnippetID on a resource should advertise the snippets feature")
	require.NoError(t, ValidateUntypedDeployment(untyped),
		"resource carrying snippetID must pass schema validation")

	// Make sure the serialized JSON actually contains the field — guards against silent omission.
	require.Contains(t, string(untyped.Deployment), `"snippetID":"`+snippetID+`"`)

	roundTripped, err := DeserializeUntypedDeployment(ctx, untyped, b64.Base64SecretsProvider)
	require.NoError(t, err)
	require.Len(t, roundTripped.Resources, 1)
	require.Equal(t, snippetID, roundTripped.Resources[0].SnippetID)
}

// TestDeserializeUntypedDeploymentFeatures tests that the deserializer does not error for features that are supported.
func TestDeserializeUntypedDeploymentFeatures(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	for _, features := range combinations.All([]string{
		"refreshBeforeUpdate",
		"views",
		"hooks",
		"taint",
	}) {
		t.Run(strings.Join(features, ","), func(t *testing.T) {
			t.Parallel()

			untypedDeployment := &apitype.UntypedDeployment{
				Version:    DeploymentSchemaVersionLatest,
				Features:   features,
				Deployment: json.RawMessage("{}"),
			}
			deployment, err := DeserializeUntypedDeployment(ctx, untypedDeployment, b64.Base64SecretsProvider)
			require.NoError(t, err)
			require.NotNil(t, deployment)
		})
	}
}

func TestManualEditMetadataRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	manualEdit := &deploy.SnapshotManualEditMetadata{
		Command: "pulumi state delete",
		Flags:   []string{"--force", "--stack"},
	}
	snap := deploy.NewSnapshot(deploy.Manifest{}, b64.NewBase64SecretsManager(), nil, nil,
		deploy.SnapshotMetadata{ManualEditMetadata: manualEdit}, nil, nil)

	untyped, err := SerializeUntypedDeployment(ctx, snap, nil)
	require.NoError(t, err)
	require.Contains(t, string(untyped.Deployment),
		`"manual_edit":{"command":"pulumi state delete","flags":["--force","--stack"]}`)

	roundTripped, err := DeserializeUntypedDeployment(ctx, untyped, b64.Base64SecretsProvider)
	require.NoError(t, err)
	require.Equal(t, manualEdit, roundTripped.Metadata.ManualEditMetadata)
}

func TestUnsupportedSecret(t *testing.T) {
	t.Parallel()

	rawProp := map[string]any{
		resource.SigKey: resource.SecretSig,
	}
	_, err := DeserializePropertyValue(rawProp, config.NewPanicCrypter())
	assert.Error(t, err) //nolint:forbidigo // pre-existing
}

func TestUnknownSig(t *testing.T) {
	t.Parallel()

	rawProp := map[string]any{
		resource.SigKey: "foobar",
	}
	_, err := DeserializePropertyValue(rawProp, config.NewPanicCrypter())
	assert.Error(t, err) //nolint:forbidigo // pre-existing
}

// TestDeserializeResourceReferencePropertyValueID tests the ability of the deserializer to handle resource references
// that were serialized without unwrapping their ID PropertyValue due to a bug in the serializer. Such resource
// references were produced by Pulumi v2.18.0.
func TestDeserializeResourceReferencePropertyValueID(t *testing.T) {
	t.Parallel()

	// Serialize replicates Pulumi 2.18.0's buggy resource reference serializer. We round-trip the value through JSON
	// in order to convert the ID property value into a plain map[string]any.
	serialize := func(v resource.PropertyValue) any {
		ref := v.ResourceReferenceValue()
		bytes, err := json.Marshal(map[string]any{
			resource.SigKey:  resource.ResourceReferenceSig,
			"urn":            ref.URN,
			"id":             ref.ID,
			"packageVersion": ref.PackageVersion,
		})
		contract.IgnoreError(err)
		var sv any
		err = json.Unmarshal(bytes, &sv)
		contract.IgnoreError(err)
		return sv
	}

	serialized := map[string]any{
		"component-resource":         serialize(resource.MakeComponentResourceReference("urn", "1.2.3")),
		"custom-resource":            serialize(resource.MakeCustomResourceReference("urn2", "id", "2.3.4")),
		"custom-resource-unknown-id": serialize(resource.MakeCustomResourceReference("urn3", "", "3.4.5")),
	}

	deserialized, err := DeserializePropertyValue(serialized, config.NewPanicCrypter())
	require.NoError(t, err)

	assert.Equal(t, property.New(property.NewMap(map[string]property.Value{
		"component-resource":         property.New(property.ResourceReference{URN: "urn", PackageVersion: "1.2.3"}),
		"custom-resource":            property.New(property.ResourceReference{URN: "urn2", ID: property.New("id"), PackageVersion: "2.3.4"}),
		"custom-resource-unknown-id": property.New(property.ResourceReference{URN: "urn3", ID: property.New(property.Computed), PackageVersion: "3.4.5"}),
	})), deserialized)
}

func TestCustomSerialization(t *testing.T) {
	t.Parallel()

	textAsset, err := rasset.FromText("alpha beta gamma")
	require.NoError(t, err)

	strProp := resource.NewProperty("strProp")

	computed := resource.Computed{Element: strProp}
	secret := &resource.Secret{Element: strProp}

	propMap := resource.NewPropertyMapFromMap(map[string]any{
		// Primitive types
		"nil":     nil,
		"bool":    true,
		"int32":   int64(41),
		"int64":   int64(42),
		"float32": float32(2.5),
		"float64": float64(1.5),
		"string":  "string literal",

		// Data structures
		"array":       []any{"a", true, float64(32)},
		"array-empty": []any{},

		"map": map[string]any{
			"a": true,
			"b": float64(88),
			"c": "c-see-saw",
			"d": "d-dee-daw",
		},
		"map-empty": map[string]any{},

		// Specialized resource types
		"asset-text": textAsset,

		"computed":     computed,
		"output":       resource.Output{Element: strProp},
		"knownOutput":  resource.Output{Element: strProp, Known: true},
		"secretOutput": resource.Output{Element: strProp, Known: true, Secret: true},
		"secret":       secret,
	})

	assert.True(t, propMap.ContainsSecrets())
	assert.True(t, propMap.ContainsUnknowns())

	// Confirm the expected shape of serializing a ResourceProperty and PropertyMap using the
	// reflection-based default JSON encoder. This should NOT be used when serializing resources,
	// but we confirm the expected shape here while we migrate older code that relied on the
	// specific format.
	t.Run("SerializeToJSON", func(t *testing.T) {
		t.Parallel()

		b, err := json.Marshal(propMap)
		require.NoError(t, err)
		json := string(b)

		// Look for the specific JSON serialization of the properties.
		tests := []string{
			// Primitives
			`"nil":{"V":null}`,
			`"bool":{"V":true}`,
			`"string":{"V":"string literal"}}`,
			`"float32":{"V":2.5}`,
			`"float64":{"V":1.5}`,
			`"int32":{"V":41}`,
			`"int64":{"V":42}`,

			// Data structures
			`array":{"V":[{"V":"a"},{"V":true},{"V":32}]}`,
			`"array-empty":{"V":[]}`,
			`"map":{"V":{"a":{"V":true},"b":{"V":88},"c":{"V":"c-see-saw"},"d":{"V":"d-dee-daw"}}}`,
			`"map-empty":{"V":{}}`,

			// Specialized resource types
			//nolint:lll
			`"asset-text":{"V":{"4dabf18193072939515e22adb298388d":"c44067f5952c0a294b673a41bacd8c17","hash":"64989ccbf3efa9c84e2afe7cee9bc5828bf0fcb91e44f8c1e591638a2c2e90e3","text":"alpha beta gamma"}}`,

			`"computed":{"V":{"Element":{"V":"strProp"}}}`,
			`"output":{"V":{"Element":{"V":"strProp"}}}`,
			`"knownOutput":{"V":{"Element":{"V":"strProp"}}}`,
			`"secretOutput":{"V":{"Element":{"V":"strProp"}}}`,
			`"secret":{"V":{"Element":{"V":"strProp"}}}`,
		}

		for _, want := range tests {
			if !strings.Contains(json, want) {
				t.Errorf("Did not find expected snippet: %v", want)
			}
		}

		if t.Failed() {
			t.Logf("Full JSON encoding:\n%v", json)
		}
	})

	// Using stack.SerializeProperties will get the correct behavior and should be used
	// whenever persisting resources into some durable form.
	t.Run("SerializeProperties", func(t *testing.T) {
		t.Parallel()

		serializedPropMap, err := SerializeProperties(t.Context(), resource.FromResourcePropertyMap(propMap), config.BlindingCrypter, false /* showSecrets */)
		require.NoError(t, err)

		// Now JSON encode the results?
		b, err := json.Marshal(serializedPropMap)
		require.NoError(t, err)
		json := string(b)

		// Look for the specific JSON serialization of the properties.
		tests := []string{
			// Primitives
			`"bool":true`,
			`"string":"string literal"`,
			`"float32":2.5`,
			`"float64":1.5`,
			`"int32":41`,
			`"int64":42`,
			`"nil":null`,

			// Data structures
			`"array":["a",true,32]`,
			`"array-empty":[]`,
			`"map":{"a":true,"b":88,"c":"c-see-saw","d":"d-dee-daw"}`,
			`"map-empty":{}`,

			// Specialized resource types
			//nolint:lll
			`"asset-text":{"4dabf18193072939515e22adb298388d":"c44067f5952c0a294b673a41bacd8c17","hash":"64989ccbf3efa9c84e2afe7cee9bc5828bf0fcb91e44f8c1e591638a2c2e90e3","text":"alpha beta gamma"}`,

			// Computed values are replaced with a magic constant.
			`"computed":"04da6b54-80e4-46f7-96ec-b56ff0331ba9"`,
			`"output":"04da6b54-80e4-46f7-96ec-b56ff0331ba9"`,
			`"knownOutput":"strProp"`,
			`"secretOutput":{"4dabf18193072939515e22adb298388d":"1b47061264138c4ac30d75fd1eb44270","ciphertext":"[secret]"}`,

			// Secrets are serialized with the special sig key, and their underlying cipher text.
			// Since we passed in a config.BlindingCrypter the cipher text isn't super-useful.
			`"secret":{"4dabf18193072939515e22adb298388d":"1b47061264138c4ac30d75fd1eb44270","ciphertext":"[secret]"}`,
		}
		for _, want := range tests {
			if !strings.Contains(json, want) {
				t.Errorf("Did not find expected snippet: %v", want)
			}
		}

		if t.Failed() {
			t.Logf("Full JSON encoding:\n%v", json)
		}
	})
}

func TestDeserializeDeploymentSecretCache(t *testing.T) {
	t.Parallel()

	urn := "urn:pulumi:prod::acme::acme:erp:Backend$aws:ebs/volume:Volume::PlatformBackendDb"
	ctx := t.Context()
	_, err := DeserializeDeploymentV3(ctx, apitype.DeploymentV3{
		SecretsProviders: &apitype.SecretsProvidersV1{Type: b64.Type},
		Resources: []apitype.ResourceV3{
			{
				URN:    resource.URN(urn),
				Type:   "aws:ebs/volume:Volume",
				Custom: true,
				ID:     "vol-044ba5ad2bd959bc1",
			},
		},
	}, b64.Base64SecretsProvider)
	require.NoError(t, err)
}

func TestDeserializeInvalidResourceErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	deployment, err := DeserializeDeploymentV3(ctx, apitype.DeploymentV3{
		Resources: []apitype.ResourceV3{
			{},
		},
	}, b64.Base64SecretsProvider)
	assert.Nil(t, deployment)
	assert.EqualError(t, err, "resource missing required 'urn' field")

	urn := "urn:pulumi:prod::acme::acme:erp:Backend$aws:ebs/volume:Volume::PlatformBackendDb"

	deployment, err = DeserializeDeploymentV3(ctx, apitype.DeploymentV3{
		Resources: []apitype.ResourceV3{
			{
				URN: resource.URN(urn),
			},
		},
	}, b64.Base64SecretsProvider)
	assert.Nil(t, deployment)
	assert.EqualError(t, err, fmt.Sprintf("resource '%s' missing required 'type' field", urn))

	deployment, err = DeserializeDeploymentV3(ctx, apitype.DeploymentV3{
		Resources: []apitype.ResourceV3{
			{
				URN:    resource.URN(urn),
				Type:   "aws:ebs/volume:Volume",
				Custom: false,
				ID:     "vol-044ba5ad2bd959bc1",
			},
		},
	}, b64.Base64SecretsProvider)
	assert.Nil(t, deployment)
	assert.EqualError(t, err, fmt.Sprintf("resource '%s' has 'custom' false but non-empty ID", urn))
}

func TestDeserializeMissingSecretsManager(t *testing.T) {
	t.Parallel()

	urn := "urn:pulumi:urn:pulumi:test_stack::test_project::pkg:index:type::name"
	ctx := t.Context()
	deployment, err := DeserializeDeploymentV3(ctx, apitype.DeploymentV3{
		Resources: []apitype.ResourceV3{
			{
				URN:  resource.URN(urn),
				Type: "pkg:index:type",
				Outputs: map[string]any{
					"secret": map[string]any{
						"4dabf18193072939515e22adb298388d": "1b47061264138c4ac30d75fd1eb44270",
						"ciphertext":                       "v1:xRi3+sQJSJHR8sha:RM8BfzSAJI84QMl+zLGjzPvwSqV6zOSdd/I/V34h",
					},
				},
			},
		},
	}, b64.Base64SecretsProvider)
	assert.Nil(t, deployment)
	assert.EqualError(t, err, "decrypting secret value: failed to decrypt: snapshot contains encrypted secrets but no secrets manager could be found")

	deployment, err = DeserializeDeploymentV3(ctx, apitype.DeploymentV3{
		Resources: []apitype.ResourceV3{
			{
				URN:  resource.URN(urn),
				Type: "pkg:index:type",
			},
		},
	}, b64.Base64SecretsProvider)
	require.NoError(t, err)
	assert.Equal(t, deployment, &deploy.Snapshot{
		Manifest: deploy.Manifest{
			Time:    time.Time{},
			Version: "",
			Plugins: nil,
		},
		SecretsManager: nil,
		Resources: []*pkgresource.State{
			{
				Type:         "pkg:index:type",
				URN:          resource.URN(urn),
				Custom:       false,
				Delete:       false,
				ID:           "",
				Inputs:       property.Map{},
				Outputs:      property.Map{},
				Parent:       "",
				Protect:      false,
				Dependencies: nil,
			},
		},
		PendingOperations: nil,
	})
}

func TestSerializePropertyValue(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	rapid.Check(t, func(t *rapid.T) {
		v := resource_testing.PropertyValueGenerator(6).Draw(t, "property value")
		_, err := SerializePropertyValue(ctx, resource.FromResourcePropertyValue(v), config.NopEncrypter, false)
		require.NoError(t, err)
	})
}

// Test that if ShowSecrets is set the encrypter is not called into at all.
func TestSerializePropertyValue_ShowSecrets(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	crypter := config.NewPanicCrypter()

	secret := property.New("secret").WithSecret(true)
	_, err := SerializePropertyValue(ctx, secret, crypter, true)
	require.NoError(t, err)

	secret = property.New([]property.Value{
		property.New("secret").WithSecret(true),
	}).WithSecret(true)
	_, err = SerializePropertyValue(ctx, secret, crypter, true)
	require.NoError(t, err)
}

func TestDeserializePropertyValue(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		v := ObjectValueGenerator(6).Draw(t, "property value")
		_, err := DeserializePropertyValue(v, config.NopDecrypter)
		require.NoError(t, err)
	})
}

func wireValue(ctx context.Context, v resource.PropertyValue) (any, error) {
	object, err := SerializePropertyValue(ctx, resource.FromResourcePropertyValue(v), config.NopEncrypter, false)
	if err != nil {
		return nil, err
	}

	wire, err := json.Marshal(object)
	if err != nil {
		return nil, err
	}

	var wireObject any
	err = json.Unmarshal(wire, &wireObject)
	if err != nil {
		return nil, err
	}
	return wireObject, nil
}

func TestPropertyValueSchema(t *testing.T) {
	t.Parallel()

	//nolint:paralleltest // uses rapid.T not golang testing.T
	t.Run("serialized", rapid.MakeCheck(func(t *rapid.T) {
		wireObject, err := wireValue(t.Context(), resource_testing.PropertyValueGenerator(6).Draw(t, "property value"))
		require.NoError(t, err)

		err = propertyValueSchema.Validate(wireObject)
		require.NoError(t, err)
	}))

	//nolint:paralleltest // uses rapid.T not golang testing.T
	t.Run("synthetic", rapid.MakeCheck(func(t *rapid.T) {
		wireObject := ObjectValueGenerator(6).Draw(t, "wire object")
		err := propertyValueSchema.Validate(wireObject)
		require.NoError(t, err)
	}))
}

func replaceOutputsWithInner(v resource.PropertyValue) resource.PropertyValue {
	switch {
	case v.IsArray():
		a := v.ArrayValue()
		for i, v := range a {
			a[i] = replaceOutputsWithInner(v)
		}
	case v.IsObject():
		o := v.ObjectValue()
		for k, v := range o {
			o[k] = replaceOutputsWithInner(v)
		}
	case v.IsOutput():
		o := v.OutputValue()
		inner := resource.NewProperty(resource.Computed{Element: resource.NewProperty("")})
		if o.Known {
			inner = replaceOutputsWithInner(o.Element)
		}
		if o.Secret {
			inner = resource.MakeSecret(inner)
		}
		return inner
	case v.IsSecret():
		v.SecretValue().Element = replaceOutputsWithInner(v.SecretValue().Element)
	}
	return v
}

func TestRoundTripPropertyValue(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		original := resource_testing.PropertyValueGenerator(6).Draw(t, "property value")
		wireObject, err := wireValue(t.Context(), original)
		require.NoError(t, err)

		deserialized, err := DeserializePropertyValue(wireObject, config.NopDecrypter)
		require.NoError(t, err)

		// Normalize the expected tree through the property.Value model: that model collapses nested
		// secrets and drops output metadata, so the round-trip is only expected to agree up to that
		// normalization.
		expected := resource.ToResourcePropertyValue(
			resource.FromResourcePropertyValue(replaceOutputsWithInner(original)))
		resource_testing.AssertEqualPropertyValues(t, expected, resource.ToResourcePropertyValue(deserialized))
	})
}

// UnknownObjectGenerator generates the unknown object value.
func UnknownObjectGenerator() *rapid.Generator[any] {
	return rapid.Custom(func(t *rapid.T) any {
		return rapid.Just(computedValuePlaceholder).Draw(t, "unknowns")
	})
}

// BoolObjectGenerator generates boolean object values.
func BoolObjectGenerator() *rapid.Generator[bool] {
	return rapid.Custom(func(t *rapid.T) bool {
		return rapid.Bool().Draw(t, "booleans")
	})
}

// NumberObjectGenerator generates numeric object values.
func NumberObjectGenerator() *rapid.Generator[float64] {
	return rapid.Custom(func(t *rapid.T) float64 {
		return rapid.Float64().Draw(t, "numbers")
	})
}

// StringObjectGenerator generates string object values.
func StringObjectGenerator() *rapid.Generator[string] {
	return rapid.Custom(func(t *rapid.T) string {
		return rapid.String().Draw(t, "strings")
	})
}

// TextAssetObjectGenerator generates textual asset object values.
func TextAssetObjectGenerator() *rapid.Generator[map[string]any] {
	return rapid.Custom(func(t *rapid.T) map[string]any {
		return map[string]any{
			resource.SigKey:            resource.AssetSig,
			resource.AssetTextProperty: rapid.String().Draw(t, "text asset contents"),
		}
	})
}

// AssetObjectGenerator generates asset object values.
func AssetObjectGenerator() *rapid.Generator[map[string]any] {
	return TextAssetObjectGenerator()
}

// LiteralArchiveObjectGenerator generates archive object values with literal archive contents.
func LiteralArchiveObjectGenerator(maxDepth int) *rapid.Generator[map[string]any] {
	return rapid.Custom(func(t *rapid.T) map[string]any {
		var contentsGenerator *rapid.Generator[map[string]any]
		if maxDepth > 0 {
			contentsGenerator = rapid.MapOfN(
				rapid.StringMatching(`^(/[^[:cntrl:]/]+)*/?[^[:cntrl:]/]+$`),
				rapid.OneOf(
					AssetObjectGenerator().AsAny(),
					ArchiveObjectGenerator(maxDepth-1).AsAny(),
				), 0, 16,
			)
		} else {
			contentsGenerator = rapid.Just(map[string]any{})
		}

		return map[string]any{
			resource.SigKey:                resource.ArchiveSig,
			resource.ArchiveAssetsProperty: contentsGenerator.Draw(t, "literal archive contents"),
		}
	})
}

// ArchiveObjectGenerator generates archive object values.
func ArchiveObjectGenerator(maxDepth int) *rapid.Generator[map[string]any] {
	return LiteralArchiveObjectGenerator(maxDepth)
}

// FloatObjectGenerator generates float object values representing NaN and Inf, matching the
// wire format used by SerializePropertyValue.
func FloatObjectGenerator() *rapid.Generator[map[string]any] {
	return rapid.Custom(func(t *rapid.T) map[string]any {
		hex := rapid.SampledFrom([]string{
			"7ff8000000000001", // NaN
			"7ff0000000000000", // +Inf
			"fff0000000000000", // -Inf
		}).Draw(t, "float hex")
		return map[string]any{
			resource.SigKey: floatSignature,
			"value":         hex,
		}
	})
}

// ResourceReferenceObjectGenerator generates resource reference object values.
func ResourceReferenceObjectGenerator() *rapid.Generator[any] {
	return rapid.Custom(func(t *rapid.T) any {
		fields := map[string]any{
			resource.SigKey:  resource.ResourceReferenceSig,
			"urn":            string(resource_testing.URNGenerator().Draw(t, "referenced URN")),
			"packageVersion": resource_testing.SemverStringGenerator().Draw(t, "package version"),
		}

		id := rapid.OneOf(
			UnknownObjectGenerator(),
			StringObjectGenerator().AsAny(),
		).Draw(t, "referenced ID")
		if idstr := id.(string); idstr != "" && idstr != computedValuePlaceholder {
			fields["id"] = id
		}

		return fields
	})
}

// ArrayObjectGenerator generates array object values. The maxDepth parameter controls the maximum
// depth of the elements of the array.
func ArrayObjectGenerator(maxDepth int) *rapid.Generator[[]any] {
	return rapid.Custom(func(t *rapid.T) []any {
		return rapid.SliceOfN(ObjectValueGenerator(maxDepth-1), 0, 32).Draw(t, "array elements")
	})
}

// MapObjectGenerator generates map object values. The maxDepth parameter controls the maximum
// depth of the elements of the map.
func MapObjectGenerator(maxDepth int) *rapid.Generator[map[string]any] {
	return rapid.Custom(func(t *rapid.T) map[string]any {
		return rapid.MapOfN(rapid.String(), ObjectValueGenerator(maxDepth-1), 0, 32).Draw(t, "map elements")
	})
}

// SecretObjectGenerator generates secret object values. The maxDepth parameter controls the maximum
// depth of the plaintext value of the secret, if any.
func SecretObjectGenerator(maxDepth int) *rapid.Generator[map[string]any] {
	return rapid.Custom(func(t *rapid.T) map[string]any {
		value := ObjectValueGenerator(maxDepth-1).Draw(t, "secret element")
		bytes, err := json.Marshal(value)
		require.NoError(t, err)

		return map[string]any{
			resource.SigKey: resource.SecretSig,
			"plaintext":     string(bytes),
		}
	})
}

// ObjectValueGenerator generates arbitrary object values. The maxDepth parameter controls the maximum
// number of times the generator may recur.
func ObjectValueGenerator(maxDepth int) *rapid.Generator[any] {
	choices := []*rapid.Generator[any]{
		UnknownObjectGenerator(),
		BoolObjectGenerator().AsAny(),
		NumberObjectGenerator().AsAny(),
		StringObjectGenerator().AsAny(),
		AssetObjectGenerator().AsAny(),
		FloatObjectGenerator().AsAny(),
		ResourceReferenceObjectGenerator(),
	}
	if maxDepth > 0 {
		choices = append(choices,
			ArchiveObjectGenerator(maxDepth).AsAny(),
			ArrayObjectGenerator(maxDepth).AsAny(),
			MapObjectGenerator(maxDepth).AsAny(),
			SecretObjectGenerator(maxDepth).AsAny())
	}
	return rapid.OneOf(choices...)
}

func TestSecretInputRoundTrip(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	res := &pkgresource.State{
		URN:  "urn:pulumi:stack::project::pkg:index:type::name",
		Type: "pkg:index:type",
		Inputs: resource.FromResourcePropertyMap(resource.NewPropertyMapFromMap(map[string]any{
			"normal": "hello",
			"secret": resource.MakeSecret(resource.NewProperty("there")),
		})),
	}

	sm := b64.NewBase64SecretsManager()

	serialized, _, err := SerializeResource(ctx, res, sm.Encrypter(), false /* showSecrets */)
	require.NoError(t, err)

	deserialized, err := DeserializeResource(serialized, sm.Decrypter())
	require.NoError(t, err)
	require.Equal(t, resource.FromResourcePropertyMap(resource.NewPropertyMapFromMap(map[string]any{
		"normal": "hello",
		"secret": resource.MakeSecret(resource.NewProperty("there")),
	})), deserialized.Inputs)
}

// Tests that when a deployment has no root stack resource, DeserializeStackOutputs returns nil outputs.
func TestDeserializeStackOutputs_NoRootStackResource_ReturnsNil(t *testing.T) {
	t.Parallel()

	deployment := apitype.DeploymentV3{}

	outputs, err := DeserializeStackOutputs(t.Context(), deployment, b64.Base64SecretsProvider)
	require.NoError(t, err)
	require.Zero(t, outputs.Len())
}

// Tests that when there are secrets in the deployment, but not in the stack outputs, no decrypt calls are made
// when calling DeserializeStackOutputs.
func TestDeserializeStackOutputs_SecretsInSnapshotButNotInStackOutputs_NoDecryptCalls(t *testing.T) {
	t.Parallel()

	urn := "urn:pulumi:urn:pulumi:test_stack::test_project::pkg:index:type::name"
	deployment := apitype.DeploymentV3{
		Resources: []apitype.ResourceV3{
			{
				URN:  resource.URN(urn),
				Type: "pkg:index:type",
				Outputs: map[string]any{
					"secret": map[string]any{
						"4dabf18193072939515e22adb298388d": "1b47061264138c4ac30d75fd1eb44270",
						"ciphertext":                       "v1:xRi3+sQJSJHR8sha:RM8BfzSAJI84QMl+zLGjzPvwSqV6zOSdd/I/V34h",
					},
				},
			},
			{
				URN:  resource.DefaultRootStackURN("test_stack", "test_project"),
				Type: resource.RootStackType,
				Outputs: map[string]any{
					"foo":   42.0,
					"hello": "world",
				},
			},
		},
	}

	provider := (&secrets.MockProvider{}).Add(
		"mock", func(_ json.RawMessage) (secrets.Manager, error) {
			return &secrets.MockSecretsManager{
				TypeF: func() string { return "mock" },
				DecrypterF: func() config.Decrypter {
					return &secrets.MockDecrypter{
						DecryptValueF: func(_ string) string {
							panic("should not be called")
						},
						BatchDecryptF: func(_ []string) []string {
							panic("should not be called")
						},
					}
				},
			}, nil
		},
	)

	outputs, err := DeserializeStackOutputs(t.Context(), deployment, provider)
	require.NoError(t, err)
	assert.Equal(t, property.NewMap(map[string]property.Value{
		"foo":   property.New(42.0),
		"hello": property.New("world"),
	}), outputs)
}

// Test that DeserializeStackOutputs correctly decrypts secrets found in the stack outputs.
func TestDeserializeStackOutputs_SecretsInStackOutputs_Decrypted(t *testing.T) {
	t.Parallel()

	manager, err := b64.Base64SecretsProvider.OfType(t.Context(), "b64", nil)
	require.NoError(t, err)
	ciphertext, err := manager.Encrypter().EncryptValue(t.Context(), "\"super secret\"")
	require.NoError(t, err)

	deployment := apitype.DeploymentV3{
		Resources: []apitype.ResourceV3{
			{
				URN:  resource.DefaultRootStackURN("test_stack", "test_project"),
				Type: resource.RootStackType,
				Outputs: map[string]any{
					"foo":   42.0,
					"hello": "world",
					"secret": map[string]any{
						"4dabf18193072939515e22adb298388d": "1b47061264138c4ac30d75fd1eb44270",
						"ciphertext":                       ciphertext,
					},
				},
			},
		},
		SecretsProviders: &apitype.SecretsProvidersV1{
			Type: "b64",
		},
	}

	outputs, err := DeserializeStackOutputs(t.Context(), deployment, b64.Base64SecretsProvider)
	require.NoError(t, err)
	assert.Equal(t, property.NewMap(map[string]property.Value{
		"foo":    property.New(42.0),
		"hello":  property.New("world"),
		"secret": property.New("super secret").WithSecret(true),
	}), outputs)
}

// Test that DecryptStackOutputs resolves a plaintext-form secret without a decrypt call.
func TestDecryptStackOutputs_PlaintextSecret_Resolved(t *testing.T) {
	t.Parallel()

	outputs := map[string]any{
		"hello": "world",
		"secret": map[string]any{
			"4dabf18193072939515e22adb298388d": "1b47061264138c4ac30d75fd1eb44270",
			"plaintext":                        "\"super secret\"",
		},
	}

	provider := (&secrets.MockProvider{}).Add(
		"mock", func(_ json.RawMessage) (secrets.Manager, error) {
			return &secrets.MockSecretsManager{
				TypeF: func() string { return "mock" },
				DecrypterF: func() config.Decrypter {
					return &secrets.MockDecrypter{
						DecryptValueF: func(_ string) string {
							panic("should not be called")
						},
						BatchDecryptF: func(_ []string) []string {
							panic("should not be called")
						},
					}
				},
			}, nil
		},
	)

	got, err := DecryptStackOutputs(t.Context(), outputs, &apitype.SecretsProvidersV1{Type: "mock"}, provider)
	require.NoError(t, err)
	assert.Equal(t, property.NewMap(map[string]property.Value{
		"hello":  property.New("world"),
		"secret": property.New("super secret").WithSecret(true),
	}), got)
}

func TestSerializeByteString(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	const raw = "\x00hello \x80\xfe\xff world\xf0\x28"

	serialized, err := SerializePropertyValue(ctx, property.New(raw), config.NopEncrypter, false)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		resource.SigKey: resource.ByteStringSig,
		"value":         "AGhlbGxvIID+/yB3b3JsZPAo",
	}, serialized)

	// The serialized form must survive a JSON round trip, which plain strings containing invalid
	// UTF-8 do not (encoding/json replaces invalid bytes with U+FFFD).
	wire, err := wireValue(ctx, resource.NewProperty(raw))
	require.NoError(t, err)
	require.NoError(t, propertyValueSchema.Validate(wire))

	deserialized, err := DeserializePropertyValue(wire, config.NopDecrypter)
	require.NoError(t, err)
	assert.Equal(t, property.New(raw), deserialized)
}

// TestByteStringDeploymentRoundTrip verifies that a resource with a property containing non-UTF8
// bytes round-trips through an untyped deployment and that the deployment is gated by the
// "byteString" feature.
func TestByteStringDeploymentRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	const raw = "\x00hello \x80\xfe\xff world\xf0\x28"
	res := &pkgresource.State{
		Type:   tokens.Type("pkgA:index:res"),
		URN:    resource.NewURN("dev", "proj", "", tokens.Type("pkgA:index:res"), "r1"),
		Custom: true,
		Inputs: property.NewMap(map[string]property.Value{
			"propA": property.New(raw),
		}),

		Outputs: property.NewMap(map[string]property.Value{
			"propA": property.New(raw).WithSecret(true),
		}),
	}

	snap := &deploy.Snapshot{
		Resources:      []*pkgresource.State{res},
		SecretsManager: b64.NewBase64SecretsManager(),
	}

	untyped, err := SerializeUntypedDeployment(ctx, snap, nil)
	require.NoError(t, err)
	require.Equal(t, DeploymentSchemaVersionLatest, untyped.Version,
		"presence of a non-UTF8 string should trigger the latest schema version")
	require.Equal(t, []string{byteStringFeature}, untyped.Features,
		"presence of a non-UTF8 string should advertise the byteString feature")
	require.NoError(t, ValidateUntypedDeployment(untyped))

	roundTripped, err := DeserializeUntypedDeployment(ctx, untyped, b64.Base64SecretsProvider)
	require.NoError(t, err)
	require.Len(t, roundTripped.Resources, 1)
	assert.Equal(t, res.Inputs, roundTripped.Resources[0].Inputs)
	assert.Equal(t, res.Outputs, roundTripped.Resources[0].Outputs)
}

// propertyValuesNaNEqual mirrors PropertyValue.DeepEquals, except NaN == NaN. Round-trip tests
// through FloatObjectGenerator may generate NaN floats, which the standard DeepEquals rejects.
func propertyValuesNaNEqual(a, b resource.PropertyValue) bool {
	switch {
	case a.IsNumber() && b.IsNumber():
		av, bv := a.NumberValue(), b.NumberValue()
		if math.IsNaN(av) && math.IsNaN(bv) {
			return true
		}
		return av == bv
	case a.IsArray() && b.IsArray():
		av, bv := a.ArrayValue(), b.ArrayValue()
		if len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !propertyValuesNaNEqual(av[i], bv[i]) {
				return false
			}
		}
		return true
	case a.IsObject() && b.IsObject():
		return propertyMapsNaNEqual(a.ObjectValue(), b.ObjectValue())
	case a.IsSecret() && b.IsSecret():
		return propertyValuesNaNEqual(a.SecretValue().Element, b.SecretValue().Element)
	}
	return a.DeepEquals(b)
}

func propertyMapsNaNEqual(a, b resource.PropertyMap) bool {
	if len(a) != len(b) {
		return false
	}
	for k, av := range a {
		bv, ok := b[k]
		if !ok || !propertyValuesNaNEqual(av, bv) {
			return false
		}
	}
	return true
}

// nonSecretObjectValueGenerator generates object values that never contain nested secrets.
// Mirrors ObjectValueGenerator but omits SecretObjectGenerator; used to populate the element of
// a top-level secret, since round-tripping nested encrypted secrets is lossy (the outer decrypt
// yields a plaintext containing another ciphertext that NopDecrypter cannot decode).
func nonSecretObjectValueGenerator(maxDepth int) *rapid.Generator[any] {
	choices := []*rapid.Generator[any]{
		UnknownObjectGenerator(),
		BoolObjectGenerator().AsAny(),
		NumberObjectGenerator().AsAny(),
		StringObjectGenerator().AsAny(),
		AssetObjectGenerator().AsAny(),
		FloatObjectGenerator().AsAny(),
		ResourceReferenceObjectGenerator(),
	}
	if maxDepth > 0 {
		choices = append(choices,
			ArchiveObjectGenerator(maxDepth).AsAny(),
			rapid.Custom(func(t *rapid.T) []any {
				return rapid.SliceOfN(nonSecretObjectValueGenerator(maxDepth-1), 0, 8).Draw(t, "array elements")
			}).AsAny(),
			rapid.Custom(func(t *rapid.T) map[string]any {
				return rapid.MapOfN(rapid.String(), nonSecretObjectValueGenerator(maxDepth-1), 0, 8).Draw(t, "map elements")
			}).AsAny(),
		)
	}
	return rapid.OneOf(choices...)
}

// safeSecretObjectGenerator generates a secret value whose element is guaranteed not to be
// itself a secret, keeping serialize/decrypt round-trips lossless.
func safeSecretObjectGenerator(maxDepth int) *rapid.Generator[map[string]any] {
	return rapid.Custom(func(t *rapid.T) map[string]any {
		value := nonSecretObjectValueGenerator(maxDepth-1).Draw(t, "secret element")
		bytes, err := json.Marshal(value)
		require.NoError(t, err)
		return map[string]any{
			resource.SigKey: resource.SecretSig,
			"plaintext":     string(bytes),
		}
	})
}

// safeObjectValueGenerator mirrors ObjectValueGenerator but uses safeSecretObjectGenerator so no
// secret ever contains another secret.
func safeObjectValueGenerator(maxDepth int) *rapid.Generator[any] {
	choices := []*rapid.Generator[any]{
		nonSecretObjectValueGenerator(maxDepth),
	}
	if maxDepth > 0 {
		choices = append(choices, safeSecretObjectGenerator(maxDepth).AsAny())
	}
	return rapid.OneOf(choices...)
}

func safeMapObjectGenerator(maxDepth int) *rapid.Generator[map[string]any] {
	return rapid.Custom(func(t *rapid.T) map[string]any {
		return rapid.MapOfN(rapid.String(), safeObjectValueGenerator(maxDepth-1), 0, 8).Draw(t, "map elements")
	})
}

// ResourceV3Generator generates arbitrary ResourceV3 shapes whose Inputs, Outputs, and
// ReplacementTrigger carry randomly scattered (non-nested) plaintext secrets.
func ResourceV3Generator(maxDepth int) *rapid.Generator[apitype.ResourceV3] {
	return rapid.Custom(func(t *rapid.T) apitype.ResourceV3 {
		return apitype.ResourceV3{
			URN:                resource.URN("urn:pulumi:test::proj::pkg:index:type::" + rapid.StringMatching(`[a-z]{1,8}`).Draw(t, "name")),
			Type:               tokens.Type("pkg:index:type"),
			Custom:             true,
			Inputs:             safeMapObjectGenerator(maxDepth).Draw(t, "inputs"),
			Outputs:            safeMapObjectGenerator(maxDepth).Draw(t, "outputs"),
			ReplacementTrigger: rapid.OneOf(rapid.Just[any](nil), safeObjectValueGenerator(maxDepth)).Draw(t, "replacement trigger"),
		}
	})
}

// DeploymentV3Generator generates an arbitrary DeploymentV3 with 0-5 random resources.
func DeploymentV3Generator(maxDepth int) *rapid.Generator[apitype.DeploymentV3] {
	return rapid.Custom(func(t *rapid.T) apitype.DeploymentV3 {
		resources := rapid.SliceOfN(ResourceV3Generator(maxDepth), 0, 5).Draw(t, "resources")
		return apitype.DeploymentV3{
			SecretsProviders: &apitype.SecretsProvidersV1{Type: "counting"},
			Resources:        resources,
		}
	})
}

// countingSecretsManager wraps an inner secrets.Manager and counts BatchDecrypt / DecryptValue
// calls that reach the underlying decrypter. When combined with NewBatchingCachingSecretsManager
// the counts measure the deserializer's traffic to the real crypter: a correctly batched flow
// collapses every encrypted secret into a single BatchDecrypt and 0 DecryptValue calls.
type countingSecretsManager struct {
	inner             secrets.Manager
	batchDecryptCalls atomic.Int64
	decryptValueCalls atomic.Int64
}

func (c *countingSecretsManager) Type() string                { return c.inner.Type() }
func (c *countingSecretsManager) State() json.RawMessage      { return c.inner.State() }
func (c *countingSecretsManager) Encrypter() config.Encrypter { return c.inner.Encrypter() }
func (c *countingSecretsManager) Decrypter() config.Decrypter {
	return &countingDecrypter{inner: c.inner.Decrypter(), m: c}
}

type countingDecrypter struct {
	inner config.Decrypter
	m     *countingSecretsManager
}

func (d *countingDecrypter) DecryptValue(ctx context.Context, ciphertext string) (string, error) {
	d.m.decryptValueCalls.Add(1)
	return d.inner.DecryptValue(ctx, ciphertext)
}

func (d *countingDecrypter) BatchDecrypt(ctx context.Context, ciphertexts []string) ([]string, error) {
	d.m.batchDecryptCalls.Add(1)
	return d.inner.BatchDecrypt(ctx, ciphertexts)
}

// countingSecretsProvider returns the same wrapped BatchingSecretsManager for any secrets type,
// so a DeploymentV3 pointing at any provider will route through our counting manager.
type countingSecretsProvider struct {
	manager BatchingSecretsManager
}

func (p *countingSecretsProvider) OfType(_ context.Context, _ string, _ json.RawMessage) (secrets.Manager, error) {
	return p.manager, nil
}

// TestDeserializeDeploymentV3_BatchesSecrets exercises the batching invariant of
// DeserializeDeploymentV3: no matter how secrets are scattered across a deployment, the pre-pass
// walker must enqueue every ciphertext so that the subsequent deserialize is served entirely from
// the batch's local cache. The property-based test draws random deployment shapes containing
// nested secrets, serialises them through the counting secrets manager, deserialises them back,
// and asserts (a) at most one BatchDecrypt call reaches the underlying crypter, (b) zero
// DecryptValue calls do, and (c) the round-tripped property values deep-equal the originals. If
// enqueueCiphertexts ever drifts out of sync with the deserializer's secret recognition, (b) will
// fail; if a resource shape is forgotten entirely, (a) and (b) will both fail.
func TestDeserializeDeploymentV3_BatchesSecrets(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		ctx := t.Context()
		counting := &countingSecretsManager{inner: b64.NewBase64SecretsManager()}
		sm := NewBatchingCachingSecretsManager(counting)

		// Draw a random plaintext deployment, then re-encode its Inputs/Outputs/ReplacementTrigger
		// through the batch encrypter so every secret becomes a real ciphertext. The round-trip
		// correctness check later compares against the deserialized form of the plaintext tree.
		plain := DeploymentV3Generator(3).Draw(t, "deployment")

		encrypt := func(v map[string]any) map[string]any {
			if v == nil {
				return nil
			}
			pm, err := DeserializeProperties(v, config.NopDecrypter)
			require.NoError(t, err)
			enc, done := sm.BeginBatchEncryption()
			out, err := SerializeProperties(ctx, pm, enc, false /* showSecrets */)
			require.NoError(t, err)
			require.NoError(t, done(ctx))
			return out
		}
		encryptValue := func(v any) any {
			if v == nil {
				return nil
			}
			pv, err := DeserializePropertyValue(v, config.NopDecrypter)
			require.NoError(t, err)
			enc, done := sm.BeginBatchEncryption()
			out, err := SerializePropertyValue(ctx, pv, enc, false /* showSecrets */)
			require.NoError(t, err)
			require.NoError(t, done(ctx))
			return out
		}

		expected := make([]property.Map, len(plain.Resources)*2)
		expectedTriggers := make([]property.Value, len(plain.Resources))
		for i := range plain.Resources {
			res := &plain.Resources[i]
			// Capture the plaintext-decoded form for the round-trip assertion before we encrypt.
			inpPM, err := DeserializeProperties(res.Inputs, config.NopDecrypter)
			require.NoError(t, err)
			outPM, err := DeserializeProperties(res.Outputs, config.NopDecrypter)
			require.NoError(t, err)
			expected[i*2] = inpPM
			expected[i*2+1] = outPM
			if res.ReplacementTrigger != nil {
				trig, err := DeserializePropertyValue(res.ReplacementTrigger, config.NopDecrypter)
				require.NoError(t, err)
				expectedTriggers[i] = trig
			}

			res.Inputs = encrypt(res.Inputs)
			res.Outputs = encrypt(res.Outputs)
			res.ReplacementTrigger = encryptValue(res.ReplacementTrigger)
		}

		// Reset counters: only the decrypt pass matters for the batching invariant.
		counting.batchDecryptCalls.Store(0)
		counting.decryptValueCalls.Store(0)

		provider := &countingSecretsProvider{manager: sm}
		snap, err := DeserializeDeploymentV3(ctx, plain, provider)
		require.NoError(t, err)
		require.Len(t, snap.Resources, len(plain.Resources))

		// The whole point: exactly one BatchDecrypt call (or zero if the deployment had no
		// encrypted secrets), and zero per-secret DecryptValue fallthroughs.
		require.LessOrEqual(t, counting.batchDecryptCalls.Load(), int64(1),
			"deserialize should fold every ciphertext into a single BatchDecrypt round-trip")
		require.Zero(t, counting.decryptValueCalls.Load(),
			"deserialize should never fall through to DecryptValue: enqueueCiphertexts missed a shape")

		// Round-trip equality: the deserialized tree must match the original plaintext tree.
		// DeepEquals treats NaN as equal to NaN, which generated float values can produce.
		for i, res := range snap.Resources {
			require.True(t, propertyMapsNaNEqual(
				resource.ToResourcePropertyMap(expected[i*2]),
				resource.ToResourcePropertyMap(res.Inputs)), "resource %d inputs", i)
			require.True(t, propertyMapsNaNEqual(
				resource.ToResourcePropertyMap(expected[i*2+1]),
				resource.ToResourcePropertyMap(res.Outputs)), "resource %d outputs", i)
			if !expectedTriggers[i].IsNull() {
				require.True(t, propertyValuesNaNEqual(
					resource.ToResourcePropertyValue(expectedTriggers[i]),
					resource.ToResourcePropertyValue(res.ReplacementTrigger)),
					"resource %d replacement trigger", i)
			}
		}
	})
}

func TestSerializeResourceReportsByteString(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	const raw = "\x00hello \x80\xfe\xff world\xf0\x28"

	makeState := func(outputs resource.PropertyMap) *pkgresource.State {
		return &pkgresource.State{
			Type:    tokens.Type("pkgA:index:res"),
			URN:     resource.NewURN("dev", "proj", "", tokens.Type("pkgA:index:res"), "r1"),
			Custom:  true,
			Inputs:  property.Map{},
			Outputs: resource.FromResourcePropertyMap(outputs),
		}
	}

	// A raw byte string hidden inside a secret must still be reported: once serialized the secret is
	// encrypted and the encoding is invisible to callers.
	_, encoded, err := SerializeResource(ctx,
		makeState(resource.PropertyMap{"out": resource.MakeSecret(resource.NewProperty(raw))}),
		b64.NewBase64SecretsManager().Encrypter(), false)
	require.NoError(t, err)
	assert.True(t, encoded)

	_, encoded, err = SerializeResource(ctx,
		makeState(resource.PropertyMap{"out": resource.NewProperty("plain")}),
		config.NopEncrypter, false)
	require.NoError(t, err)
	assert.False(t, encoded)
}

func TestStackFrameMetadataRoundTrip(t *testing.T) {
	t.Parallel()
	original := &pkgresource.State{
		Type: "test:index:Resource", URN: "urn:pulumi:dev::test::test:index:Resource::example",
		StackTrace: []pkgresource.StackFrame{
			{
				Module: "pulumi.runtime.resource", Origin: apitype.StackFrameOriginPulumi,
				Boundary: &apitype.StackTraceBoundaryV1{
					Kind: apitype.StackTraceBoundaryKindConstruct, ResourceName: "outer", ResourceType: "test:index:Outer",
				},
			},
			{SourcePosition: "project:///main.py#2", Module: "__main__"},
		},
	}
	serialized, _, err := SerializeResource(t.Context(), original, config.NopEncrypter, false)
	require.NoError(t, err)
	bytes, err := json.Marshal(serialized)
	require.NoError(t, err)
	var decoded apitype.ResourceV3
	require.NoError(t, json.Unmarshal(bytes, &decoded))
	restored, err := DeserializeResource(decoded, config.NopDecrypter)
	require.NoError(t, err)
	assert.Equal(t, original.StackTrace, restored.StackTrace)
}
