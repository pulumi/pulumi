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

package operations

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/blang/semver"
	"github.com/pulumi/pulumi/pkg/v3/importer"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	resourcestack "github.com/pulumi/pulumi/pkg/v3/resource/stack"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	sdkconfig "github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseImportFile_errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		desc     string
		give     importFile
		wantErrs []string
	}{
		{
			desc: "missing everything",
			give: importFile{Resources: []importSpec{{}}},
			wantErrs: []string{
				"resource 0 has no type",
				"resource 0 has no name",
				"resource 0 has no ID",
			},
		},
		{
			desc: "missing name and type",
			give: importFile{
				Resources: []importSpec{
					{ID: "thing"},
				},
			},
			wantErrs: []string{
				"resource 'thing' has no type",
				"resource 'thing' has no name",
			},
		},
		{
			desc: "missing ID and type",
			give: importFile{
				Resources: []importSpec{
					{Name: "foo"},
				},
			},
			wantErrs: []string{
				"resource 'foo' has no type",
				"resource 'foo' has no ID",
			},
		},
		{
			desc: "missing type",
			give: importFile{
				Resources: []importSpec{
					{
						Name: "foo",
						ID:   "bar",
					},
				},
			},
			wantErrs: []string{
				"resource 'foo' has no type",
			},
		},
		{
			desc: "missing name",
			give: importFile{
				Resources: []importSpec{
					{
						ID:   "bar",
						Type: "foo:bar:baz",
					},
				},
			},
			wantErrs: []string{
				"resource 'bar' of type 'foo:bar:baz' has no name",
			},
		},
		{
			desc: "missing id",
			give: importFile{
				Resources: []importSpec{
					{
						Name: "foo",
						Type: "foo:bar:baz",
					},
				},
			},
			wantErrs: []string{
				"resource 'foo' of type 'foo:bar:baz' has no ID",
			},
		},
		{
			desc: "missing parent",
			give: importFile{
				Resources: []importSpec{
					{
						Name:   "thing",
						ID:     "thing",
						Parent: "unknown",
						Type:   "foo:bar:baz",
					},
				},
			},
			wantErrs: []string{
				"the parent 'unknown' for resource 'thing' of type 'foo:bar:baz' has no entry in 'nameTable'",
			},
		},
		{
			desc: "missing provider",
			give: importFile{
				Resources: []importSpec{
					{
						Name:     "thing",
						ID:       "thing",
						Provider: "unknown",
						Type:     "foo:bar:baz",
					},
				},
			},
			wantErrs: []string{
				"the provider 'unknown' for resource 'thing' of type 'foo:bar:baz' has no entry in 'nameTable' or 'resources'",
			},
		},
		{
			desc: "provider with an ID",
			give: importFile{
				Resources: []importSpec{
					{
						Name: "prov",
						ID:   "some-id",
						Type: "pulumi:providers:aws",
					},
				},
			},
			wantErrs: []string{
				"resource 'prov' of type 'pulumi:providers:aws' has an ID, but is a provider, which is created rather than read",
			},
		},
		{
			desc: "provider reference to a non-provider resource",
			give: importFile{
				Resources: []importSpec{
					{
						Name: "bucket",
						ID:   "bucket-id",
						Type: "aws:s3/bucket:Bucket",
					},
					{
						Name:     "thing",
						ID:       "thing-id",
						Type:     "aws:s3/bucket:Bucket",
						Provider: "bucket",
					},
				},
			},
			wantErrs: []string{
				"the provider 'bucket' for resource 'thing' of type 'aws:s3/bucket:Bucket' is not a provider",
			},
		},
		{
			desc: "bad version",
			give: importFile{
				Resources: []importSpec{
					{
						Name:    "thing",
						ID:      "thing",
						Type:    "foo:bar:baz",
						Version: "not-a-semver",
					},
				},
			},
			wantErrs: []string{
				"could not parse version 'not-a-semver' for resource 'thing' of type 'foo:bar:baz'",
			},
		},
		{
			desc: "bad parameterization version",
			give: importFile{
				Resources: []importSpec{
					{
						Name: "thing",
						ID:   "thing",
						Type: "foo:bar:baz",
						Parameterization: &importParameterization{
							PluginName:    "base",
							PluginVersion: "not-a-semver",
						},
					},
				},
			},
			wantErrs: []string{
				"could not parse parameterization version 'not-a-semver' for resource 'thing' of type 'foo:bar:baz'",
			},
		},
		{
			desc: "parameterization and extension together",
			give: importFile{
				Resources: []importSpec{
					{
						Name: "thing",
						ID:   "thing",
						Type: "foo:bar:baz",
						Parameterization: &importParameterization{
							PluginName:    "base",
							PluginVersion: "1.0.0",
						},
						Extension: &importExtension{
							Name:    "ext",
							Version: "1.0.0",
						},
					},
				},
			},
			wantErrs: []string{
				"resource 'thing' of type 'foo:bar:baz' has both a parameterization and an extension",
			},
		},
		{
			desc: "ambiguous parent",
			give: importFile{
				Resources: []importSpec{
					{
						Name:    "res",
						ID:      "res",
						Type:    "foo:bar:bar",
						Version: "0.0.0",
					},
					{
						Name:    "res",
						ID:      "res",
						Type:    "foo:bar:baz",
						Version: "0.0.0",
					},
					{
						Name:    "res-2",
						ID:      "res-2",
						Type:    "foo:bar:a",
						Parent:  "res",
						Version: "0.0.0",
					},
				},
			},
			wantErrs: []string{
				"resource 'res-2' of type 'foo:bar:a' has an ambiguous parent",
			},
		},
		{
			desc: "ambiguous provider",
			give: importFile{
				NameTable: map[string]resource.URN{
					"res": "whatever",
				},
				Resources: []importSpec{
					{
						Name:    "res",
						ID:      "res",
						Type:    "foo:bar:bar",
						Version: "0.0.0",
					},
					{
						Name:    "res",
						ID:      "res",
						Type:    "foo:bar:baz",
						Version: "0.0.0",
					},
					{
						Name:     "res-2",
						ID:       "res-2",
						Type:     "foo:bar:a",
						Provider: "res",
						Version:  "0.0.0",
					},
				},
			},
			wantErrs: []string{
				"resource 'res-2' of type 'foo:bar:a' has an ambiguous provider",
			},
		},
		{
			desc: "provider with outputs",
			give: importFile{Resources: []importSpec{{
				Name:    "prov",
				Type:    "pulumi:providers:aws",
				Outputs: map[string]any{"foo": "bar"},
			}}},
			wantErrs: []string{
				"resource 'prov' of type 'pulumi:providers:aws' is a provider and may not have outputs",
			},
		},
		{
			desc: "component with ID",
			give: importFile{Resources: []importSpec{{
				Name:      "comp",
				ID:        "some-id",
				Type:      "foo:bar:baz",
				Component: true,
			}}},
			wantErrs: []string{
				"resource 'comp' of type 'foo:bar:baz' has an ID, but is marked as a component",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			t.Parallel()

			require.NotEmpty(t, tt.wantErrs, "invalid test: wantErrs must not be empty")

			_, _, err := parseImportFile(tt.give, tokens.MustParseStackName("stack"), "proj", false, sdkconfig.NopDecrypter)
			require.Error(t, err) //nolint:forbidigo // pre-existing
			for _, wantErr := range tt.wantErrs {
				assert.ErrorContains(t, err, wantErr)
			}
		})
	}
}

func TestParseImportFileJustLogicalName(t *testing.T) {
	t.Parallel()
	f := importFile{
		Resources: []importSpec{
			{
				LogicalName: "thing",
				ID:          "thing",
				Type:        "foo:bar:bar",
			},
		},
	}
	imports, names, err := parseImportFile(f, tokens.MustParseStackName("stack"), "proj", false, sdkconfig.NopDecrypter)
	require.NoError(t, err)
	assert.Equal(t, []deploy.Import{
		{
			Type: "foo:bar:bar",
			Name: "thing",
			ID:   "thing",
		},
	}, imports)
	assert.Equal(t, importer.NameTable{
		"urn:pulumi:stack::proj::foo:bar:bar::thing": "thing",
	}, names)
}

func TestParseImportFileLogicalName(t *testing.T) {
	t.Parallel()
	f := importFile{
		Resources: []importSpec{
			{
				Name:        "thing",
				LogicalName: "different logical name",
				ID:          "thing",
				Type:        "foo:bar:bar",
				Version:     "0.0.0",
			},
		},
	}
	imports, names, err := parseImportFile(f, tokens.MustParseStackName("stack"), "proj", false, sdkconfig.NopDecrypter)
	require.NoError(t, err)
	v := semver.MustParse("0.0.0")
	assert.Equal(t, []deploy.Import{
		{
			Type:    "foo:bar:bar",
			Name:    "different logical name",
			ID:      "thing",
			Version: &v,
		},
	}, imports)
	assert.Equal(t, importer.NameTable{
		"urn:pulumi:stack::proj::foo:bar:bar::different logical name": "thing",
	}, names)
}

// Shows that a resource's parameterization is carried through to the engine import, so resources can be
// imported under a parameterized (e.g. dynamically bridged) provider.
func TestParseImportFileParameterization(t *testing.T) {
	t.Parallel()
	f := importFile{
		Resources: []importSpec{
			{
				Name:    "thing",
				ID:      "thing",
				Type:    "aws:s3/bucket:Bucket",
				Version: "6.0.0",
				Parameterization: &importParameterization{
					PluginName:    "terraform-provider",
					PluginVersion: "0.1.0",
					Value:         []byte("params"),
				},
			},
		},
	}
	imports, _, err := parseImportFile(f, tokens.MustParseStackName("stack"), "proj", false, sdkconfig.NopDecrypter)
	require.NoError(t, err)
	require.Len(t, imports, 1)
	v := semver.MustParse("6.0.0")
	pv := semver.MustParse("0.1.0")
	assert.Equal(t, &v, imports[0].Version)
	assert.Equal(t, &deploy.Parameterization{
		PluginName:    "terraform-provider",
		PluginVersion: pv,
		Value:         []byte("params"),
	}, imports[0].Parameterization)
}

// Shows that a resource's extension parameterization is carried through to the engine import, so
// resources can be imported under an extension-parameterized (base) provider.
func TestParseImportFileExtension(t *testing.T) {
	t.Parallel()
	f := importFile{
		Resources: []importSpec{
			{
				Name:    "thing",
				ID:      "thing",
				Type:    "k8s:apiextensions.k8s.io/v1:CustomResource",
				Version: "4.0.0",
				Extension: &importExtension{
					Name:    "gateway-api",
					Version: "1.0.0",
					Value:   []byte("blob"),
				},
			},
		},
	}
	imports, _, err := parseImportFile(f, tokens.MustParseStackName("stack"), "proj", false, sdkconfig.NopDecrypter)
	require.NoError(t, err)
	require.Len(t, imports, 1)
	assert.Equal(t, &apitype.Extension{
		Name:    "gateway-api",
		Version: "1.0.0",
		Value:   []byte("blob"),
	}, imports[0].Extension)
}

func TestParseImportFileSameName(t *testing.T) {
	t.Parallel()
	f := importFile{
		Resources: []importSpec{
			{
				Name:    "thing",
				ID:      "thing",
				Type:    "foo:bar:bar",
				Version: "0.0.0",
			},
			{
				Name:    "thing",
				ID:      "thing",
				Type:    "foo:bar:bar",
				Version: "0.0.0",
			},
		},
	}
	_, _, err := parseImportFile(f, tokens.MustParseStackName("stack"), "proj", false, sdkconfig.NopDecrypter)
	assert.ErrorContains(t, err,
		"resource 'thing' of type 'foo:bar:bar' has an ambiguous URN, set name (or logical name) to be unique")
}

// shows that we disambiguate duplicate resource names by their resource type
func TestParseImportFileSameNameDifferentType(t *testing.T) {
	t.Parallel()
	f := importFile{
		Resources: []importSpec{
			{
				Name: "thing",
				ID:   "thing",
				Type: "foo:bar:bar",
			},
			{
				Name: "thing",
				ID:   "thing",
				Type: "foo:bar:baz",
			},
			{
				Name: "thing",
				ID:   "thing",
				Type: "foo:moo:baz",
			},
		},
	}
	imports, names, err := parseImportFile(f, tokens.MustParseStackName("stack"), "proj", false, sdkconfig.NopDecrypter)
	require.NoError(t, err)
	assert.Equal(t, []deploy.Import{
		{
			Type: "foo:bar:bar",
			Name: "thing",
			ID:   "thing",
		},
		{
			Type: "foo:bar:baz",
			Name: "thing",
			ID:   "thing",
		},
		{
			Type: "foo:moo:baz",
			Name: "thing",
			ID:   "thing",
		},
	}, imports)
	assert.Equal(t, importer.NameTable{
		"urn:pulumi:stack::proj::foo:bar:bar::thing": "thing",
		"urn:pulumi:stack::proj::foo:bar:baz::thing": "thingBaz",
		"urn:pulumi:stack::proj::foo:moo:baz::thing": "thingBaz2",
	}, names)
}

// Test that if we're using the name for another resource in the import file for a parent that we don't need
// to add it to the nameTable and just auto fill in the URN.
func TestParseImportFileAutoURN(t *testing.T) {
	t.Parallel()
	f := importFile{
		Resources: []importSpec{
			// Out of order to test that parseImportFile doesn't require the parent to be defined first.
			{
				Name:   "lastThing",
				ID:     "lastThing",
				Type:   "foo:bar:a",
				Parent: "otherThing",
			},
			{
				Name:      "thing",
				Component: true,
				Type:      "foo:bar:a",
			},
			{
				Name:   "otherThing",
				ID:     "otherThing",
				Type:   "foo:bar:a",
				Parent: "thing",
			},
		},
	}
	imports, nt, err := parseImportFile(f, tokens.MustParseStackName("stack"), "proj", false, sdkconfig.NopDecrypter)
	require.NoError(t, err)

	// Check the parent URN was auto filled in.
	assert.Equal(t, resource.URN("urn:pulumi:stack::proj::foo:bar:a$foo:bar:a::otherThing"), imports[0].Parent)
	assert.Equal(t, resource.URN(""), imports[1].Parent)
	assert.Equal(t, resource.URN("urn:pulumi:stack::proj::foo:bar:a::thing"), imports[2].Parent)

	// Check the nameTable was filled in.
	assert.Equal(t, "otherThing", nt[imports[0].Parent])
	assert.Equal(t, "thing", nt[imports[2].Parent])
}

func TestParseImportFileProviderInputs(t *testing.T) {
	t.Parallel()

	providerURN := resource.URN("urn:pulumi:stack::proj::pulumi:providers:aws::my-prov")
	f := importFile{
		NameTable: map[string]resource.URN{
			"my-prov": providerURN,
		},
		Resources: []importSpec{
			{
				Name:     "thing",
				ID:       "thing-id",
				Type:     "aws:s3:Bucket",
				Provider: "my-prov",
			},
		},
		ProviderInputs: map[string]map[string]any{
			"my-prov": {
				"region":  "eu-west-1",
				"version": "6.0.0",
			},
		},
	}
	imports, _, err := parseImportFile(f, tokens.MustParseStackName("stack"), "proj", false, sdkconfig.NopDecrypter)
	require.NoError(t, err)
	require.Len(t, imports, 1)

	// Verify the provider inputs were deserialized and attached to the import.
	assert.Equal(t, providerURN, imports[0].Provider)
	require.NotZero(t, imports[0].ProviderInputs)
	assert.Equal(t, property.New("eu-west-1"), imports[0].ProviderInputs.Get("region"))
	assert.Equal(t, property.New("6.0.0"), imports[0].ProviderInputs.Get("version"))
}

func TestParseImportFileUnknownValues(t *testing.T) {
	t.Parallel()

	// The marker the stack serialisation uses to stand in for an unknown value.
	unknown, err := resourcestack.SerializePropertyValue(
		t.Context(), resource.MakeComputed(resource.NewProperty("")), sdkconfig.NopEncrypter, false)
	require.NoError(t, err)

	providerURN := resource.URN("urn:pulumi:stack::proj::pulumi:providers:aws::my-prov")
	spec := importSpec{
		Name:     "thing",
		ID:       "thing-id",
		Type:     "aws:s3:Bucket",
		Provider: "my-prov",
	}

	tests := []struct {
		field string
		give  func(importSpec) importFile
	}{
		{
			field: "providerInputs",
			give: func(spec importSpec) importFile {
				return importFile{
					Resources: []importSpec{spec},
					ProviderInputs: map[string]map[string]any{
						"my-prov": {"region": unknown, "version": "6.0.0"},
					},
				}
			},
		},
		{
			field: "inputs",
			give: func(spec importSpec) importFile {
				spec.Inputs = map[string]any{"bucket": unknown}
				return importFile{Resources: []importSpec{spec}}
			},
		},
		{
			field: "outputs",
			give: func(spec importSpec) importFile {
				spec.Outputs = map[string]any{"arn": []any{unknown}}
				return importFile{Resources: []importSpec{spec}}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			t.Parallel()

			f := tt.give(spec)
			f.NameTable = map[string]resource.URN{"my-prov": providerURN}

			_, _, err := parseImportFile(f, tokens.MustParseStackName("stack"), "proj", false, sdkconfig.NopDecrypter)
			assert.ErrorContains(t, err,
				"the "+tt.field+" for resource 'thing' of type 'aws:s3:Bucket' contain unknown values")
		})
	}
}

func TestMakeImportFileFromResourceListInputsOutputs(t *testing.T) {
	t.Parallel()

	f, err := makeImportFileFromResourceList(t.Context(), []plugin.ResourceImport{
		{
			Type: "aws:s3/bucket:Bucket",
			Name: "thing",
			ID:   "thing-id",
			Inputs: new(property.NewMap(map[string]property.Value{
				"password": property.New("shh").WithSecret(true),
			})),

			Outputs: new(property.NewMap(map[string]property.Value{
				"arn": property.New("some:arn"),
			})),
		},
	})
	require.NoError(t, err)

	imports, _, err := parseImportFile(f, tokens.MustParseStackName("stack"), "proj", false, sdkconfig.NopDecrypter)
	require.NoError(t, err)
	require.Len(t, imports, 1)

	// Secret values survive the round trip through the import file's serialized form.
	assert.Equal(t, property.New("shh").WithSecret(true), imports[0].Inputs.Get("password"))
	assert.Equal(t, property.New("some:arn"), imports[0].Outputs.Get("arn"))
}

func TestParseImportFileInputsOutputs(t *testing.T) {
	t.Parallel()

	f := importFile{
		Resources: []importSpec{
			{
				Name: "my-prov",
				Type: "pulumi:providers:aws",
				Inputs: map[string]any{
					"region": "eu-west-1",
				},
			},
			{
				Name:     "thing",
				ID:       "thing-id",
				Type:     "aws:s3:Bucket",
				Provider: "my-prov",
				Inputs: map[string]any{
					"bucket": "my-bucket",
				},
				Outputs: map[string]any{
					"bucket": "my-bucket",
					"arn":    "arn:aws:s3:::my-bucket",
				},
			},
		},
	}
	imports, _, err := parseImportFile(f, tokens.MustParseStackName("stack"), "proj", false, sdkconfig.NopDecrypter)
	require.NoError(t, err)
	require.Len(t, imports, 2)

	// A provider spec's inputs become its configuration.
	assert.Equal(t, property.New("eu-west-1"), imports[0].Inputs.Get("region"))
	require.Zero(t, imports[0].ProviderInputs.Len())

	assert.Equal(t, property.New("my-bucket"), imports[1].Inputs.Get("bucket"))
	assert.Equal(t, property.New("arn:aws:s3:::my-bucket"), imports[1].Outputs.Get("arn"))
}

func TestParseImportFileDeclaredProvider(t *testing.T) {
	t.Parallel()

	f := importFile{
		Resources: []importSpec{
			{
				Name: "my-prov",
				Type: "pulumi:providers:aws",
			},
			{
				Name:     "thing",
				ID:       "thing-id",
				Type:     "aws:s3:Bucket",
				Provider: "my-prov",
			},
		},
		ProviderInputs: map[string]map[string]any{
			"my-prov": {
				"region": "eu-west-1",
			},
		},
	}
	imports, _, err := parseImportFile(f, tokens.MustParseStackName("stack"), "proj", false, sdkconfig.NopDecrypter)
	require.NoError(t, err)
	require.Len(t, imports, 2)

	providerURN := resource.URN("urn:pulumi:stack::proj::pulumi:providers:aws::my-prov")
	require.NotZero(t, imports[0].Inputs.Len())
	assert.Equal(t, property.New("eu-west-1"), imports[0].Inputs.Get("region"))
	assert.Equal(t, providerURN, imports[1].Provider)
}

func TestParseImportFileProviderWithParent(t *testing.T) {
	t.Parallel()

	f := importFile{
		Resources: []importSpec{
			{
				Name:      "comp",
				Type:      "my:index:Comp",
				Component: true,
			},
			{
				Name:   "my-prov",
				Type:   "pulumi:providers:aws",
				Parent: "comp",
				Inputs: map[string]any{"region": "eu-west-1"},
			},
			{
				Name:     "thing",
				ID:       "thing-id",
				Type:     "aws:s3:Bucket",
				Provider: "my-prov",
			},
		},
	}
	imports, _, err := parseImportFile(f, tokens.MustParseStackName("stack"), "proj", false, sdkconfig.NopDecrypter)
	require.NoError(t, err)
	require.Len(t, imports, 3)

	assert.Equal(t, resource.URN("urn:pulumi:stack::proj::my:index:Comp::comp"), imports[1].Parent)
	assert.Equal(t, property.New("eu-west-1"), imports[1].Inputs.Get("region"))
	assert.Equal(t,
		resource.URN("urn:pulumi:stack::proj::my:index:Comp$pulumi:providers:aws::my-prov"),
		imports[2].Provider)
}

func TestParseImportFileProviderInputsWithoutEntry(t *testing.T) {
	t.Parallel()

	// When no providerInputs entry exists for a provider, ProviderInputs should be nil.
	providerURN := resource.URN("urn:pulumi:stack::proj::pulumi:providers:aws::my-prov")
	f := importFile{
		NameTable: map[string]resource.URN{
			"my-prov": providerURN,
		},
		Resources: []importSpec{
			{
				Name:     "thing",
				ID:       "thing-id",
				Type:     "aws:s3:Bucket",
				Provider: "my-prov",
			},
		},
	}
	imports, _, err := parseImportFile(f, tokens.MustParseStackName("stack"), "proj", false, sdkconfig.NopDecrypter)
	require.NoError(t, err)
	require.Len(t, imports, 1)

	assert.Equal(t, providerURN, imports[0].Provider)
	assert.Zero(t, imports[0].ProviderInputs)
}

// Small test to ensure that importFile is marshalled to JSON sensibly, mostly checking that optional fields
// don't show up.
func TestImportFileMarshal(t *testing.T) {
	t.Parallel()

	t.Run("initial", func(t *testing.T) {
		t.Parallel()

		importFile := importFile{
			NameTable: map[string]resource.URN{
				"foo": "urn:pulumi:stack::proj::foo:bar:a::arb",
			},
			Resources: []importSpec{
				{
					Name: "bar",
					Type: "foo:bar:b",
					ID:   "123",
				},
				{
					Name:      "comp",
					Type:      "some/comp",
					Component: true,
				},
				{
					Name:              "thirdParty",
					Type:              "some:third:party",
					ID:                "abc123",
					Parent:            "bar",
					Version:           "1.2.3",
					PluginDownloadURL: "https://example.com",
				},
			},
		}

		expected := `{
  "nameTable": {
    "foo": "urn:pulumi:stack::proj::foo:bar:a::arb"
  },
  "resources": [
    {
      "type": "foo:bar:b",
      "name": "bar",
      "id": "123"
    },
    {
      "type": "some/comp",
      "name": "comp",
      "component": true
    },
    {
      "type": "some:third:party",
      "name": "thirdParty",
      "id": "abc123",
      "parent": "bar",
      "version": "1.2.3",
      "pluginDownloadUrl": "https://example.com"
    }
  ]
}
`
		var buffer bytes.Buffer
		enc := json.NewEncoder(&buffer)
		enc.SetIndent("", "  ")
		err := enc.Encode(importFile)
		require.NoError(t, err)
		assert.Equal(t, expected, buffer.String())
	})

	t.Run("omit empty resources list", func(t *testing.T) {
		t.Parallel()

		importFile := importFile{}

		var buffer bytes.Buffer
		enc := json.NewEncoder(&buffer)
		err := enc.Encode(importFile)
		require.NoError(t, err)
		assert.NotContains(t, buffer.String(), "resources")
	})

	t.Run("with providerInputs", func(t *testing.T) {
		t.Parallel()

		importFile := importFile{
			NameTable: map[string]resource.URN{
				"my-prov": "urn:pulumi:stack::proj::pulumi:providers:aws::my-prov",
			},
			Resources: []importSpec{
				{
					Name:     "bucket",
					Type:     "aws:s3:Bucket",
					ID:       "my-bucket",
					Provider: "my-prov",
				},
			},
			ProviderInputs: map[string]map[string]any{
				"my-prov": {
					"region": "eu-west-1",
				},
			},
		}

		var buffer bytes.Buffer
		err := writeImportFile(importFile, &buffer)
		require.NoError(t, err)
		assert.Contains(t, buffer.String(), `"providerInputs"`)
		assert.Contains(t, buffer.String(), `"eu-west-1"`)
	})

	t.Run("omit providerInputs when empty", func(t *testing.T) {
		t.Parallel()

		importFile := importFile{
			Resources: []importSpec{
				{
					Name: "foo",
					Type: "pkg:mod:Foo",
					ID:   "abc",
				},
			},
		}

		var buffer bytes.Buffer
		err := writeImportFile(importFile, &buffer)
		require.NoError(t, err)
		assert.NotContains(t, buffer.String(), "providerInputs")
	})
}

func TestWriteImportFileToPermissions(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("Skipped on Windows: file modes do not map to POSIX permissions")
	}

	path, err := writeImportFileTo(importFile{}, filepath.Join(t.TempDir(), "import.json"))
	require.NoError(t, err)

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

// TestImportCmd_OutputFlagRegistered verifies that `pulumi import` exposes
// the `--output` flag with the expected default and hidden state. The
// display-layer behaviour is covered by TestUp_OutputJSONSummary; here we
// just check the flag is plumbed.
func TestImportCmd_OutputFlagRegistered(t *testing.T) {
	t.Parallel()
	cmd := NewImportCmd(nil)
	flag := cmd.Flags().Lookup("output")
	require.NotNil(t, flag, "expected --output flag on `pulumi import`")
	assert.Equal(t, "default", flag.DefValue, "--output default value")
	assert.True(t, flag.Hidden, "--output should be hidden until parity is reached")
}

// TestImportCmd_OutputAndJSONMutuallyExclusive verifies that passing both
// --json and --output is rejected by cobra's flag-group validation before
// RunE is invoked, so the command never starts a real import.
func TestImportCmd_OutputAndJSONMutuallyExclusive(t *testing.T) {
	t.Parallel()
	cmd := NewImportCmd(nil)
	cmd.SetArgs([]string{"--json", "--output", "json"})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)

	err := cmd.Execute()
	require.Error(t, err) //nolint:forbidigo // pre-existing
	assert.Contains(t, err.Error(), "none of the others can be",
		"expected cobra's mutually-exclusive error, got: %v", err)
}

// TestImportCmd_TerraformConverterRejectedInHclProject verifies that
// `pulumi import --from terraform` is rejected in a Pulumi HCL project. The
// Terraform converter writes statically bridged providers into state, but
// pulumi-hcl runs resources through the dynamic Terraform bridge, so the next
// preview would show a delete and create for every resource.
//
//nolint:paralleltest // changes process working directory
func TestImportCmd_TerraformConverterRejectedInHclProject(t *testing.T) {
	dir := t.TempDir()
	err := os.WriteFile(filepath.Join(dir, "Pulumi.yaml"), []byte("name: test\nruntime: hcl\n"), 0o600)
	require.NoError(t, err)
	t.Chdir(dir)

	cmd := NewImportCmd(nil)
	cmd.SetArgs([]string{"--from", "terraform", "--yes"})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)

	err = cmd.Execute()
	require.Error(t, err) //nolint:forbidigo // pre-existing
	assert.Contains(t, err.Error(), "pulumi import --from hcl")
}

func TestWriteGeneratedProgram(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		files map[string][]byte
		want  string
	}{
		{"single file", map[string][]byte{"index.ts": []byte("code\n")}, "code\n"},
		{
			"skips local SDK metadata",
			map[string][]byte{"main.tf": []byte("code\n"), "sdks/random/hcl.sdk.json": []byte("{}")},
			"code\n",
		},
		{
			"keeps a nested program file",
			map[string][]byte{"src/main/java/myproject/App.java": []byte("code\n")},
			"code\n",
		},
		{
			"joins files in a stable order",
			map[string][]byte{"b.tf": []byte("b\n"), "a.tf": []byte("a\n")},
			"a\nb\n",
		},
		{
			"ends each file with a newline",
			map[string][]byte{"b.tf": []byte("b"), "a.tf": []byte("a")},
			"a\nb\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, writeGeneratedProgram(&buf, tt.files))
			assert.Equal(t, tt.want, buf.String())
		})
	}
}
