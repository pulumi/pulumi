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

package packagecmd

import (
	"bytes"
	"encoding/json"
	"testing"

	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/packages"
	"github.com/pulumi/pulumi/pkg/v3/codegen/nodejs"
	"github.com/pulumi/pulumi/pkg/v3/codegen/python"
	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestSink() (diag.Sink, *bytes.Buffer, *bytes.Buffer) {
	var stdout, stderr bytes.Buffer
	sink := diag.DefaultSink(&stdout, &stderr, diag.FormatOptions{Color: colors.Never})
	return sink, &stdout, &stderr
}

func TestApplyGenSDKVersionOverride_SupportPackWithoutSchemaVersion(t *testing.T) {
	t.Parallel()

	spec := &schema.PackageSpec{
		Name:              "example",
		PluginDownloadURL: "https://example.com/plugins",
		Meta:              &schema.MetadataSpec{SupportPack: true},
	}

	// Without applying --version first, binding a supportPack schema with no version fails.
	_, err := packages.BindSpec(*spec, schema.NewNullLoader())
	require.ErrorContains(t, err, "version must be provided when package supports packing")

	sink, stdout, stderr := newTestSink()
	require.NoError(t, applyGenSDKVersionOverride(spec, "1.2.3", sink))
	assert.Empty(t, stdout.String())
	assert.Empty(t, stderr.String())

	pkg, err := packages.BindSpec(*spec, schema.NewNullLoader())
	require.NoError(t, err)
	require.NotNil(t, pkg.Version)
	assert.Equal(t, "1.2.3", pkg.Version.String())
	assert.True(t, pkg.SupportPack)

	warnIfVersionIgnored(pkg, allGenSDKLanguages, sink)
	assert.Empty(t, stderr.String())

	// Verify Node.js and Python codegen both emit the overridden version.
	nodeFiles, err := nodejs.GeneratePackage("test", pkg, nil, nil, false, nil)
	require.NoError(t, err)
	var pkgJSON map[string]any
	require.NoError(t, json.Unmarshal(nodeFiles["package.json"], &pkgJSON))
	assert.Equal(t, "1.2.3", pkgJSON["version"])
	pulumiBlock, ok := pkgJSON["pulumi"].(map[string]any)
	require.True(t, ok, "expected pulumi metadata block in package.json")
	assert.Equal(t, "1.2.3", pulumiBlock["version"])

	pyFiles, err := python.GeneratePackage("test", pkg, nil, nil)
	require.NoError(t, err)
	var pluginJSON map[string]any
	require.NoError(t, json.Unmarshal(pyFiles["pulumi_example/pulumi-plugin.json"], &pluginJSON))
	assert.Equal(t, "1.2.3", pluginJSON["version"])
	assert.Contains(t, string(pyFiles["setup.py"]), `VERSION = "1.2.3"`)
}

func TestApplyGenSDKVersionOverride_OverridesExistingVersion(t *testing.T) {
	t.Parallel()

	for _, initial := range []string{"0.1.0", "v0.1.0"} {
		t.Run(initial, func(t *testing.T) {
			t.Parallel()

			spec := &schema.PackageSpec{
				Name:    "example",
				Version: initial,
				Meta:    &schema.MetadataSpec{SupportPack: true},
			}
			sink, stdout, stderr := newTestSink()
			require.NoError(t, applyGenSDKVersionOverride(spec, "1.2.3", sink))
			assert.Contains(t, stdout.String(), "overriding package version 0.1.0 with 1.2.3")
			assert.Empty(t, stderr.String())

			pkg, err := packages.BindSpec(*spec, schema.NewNullLoader())
			require.NoError(t, err)
			require.NotNil(t, pkg.Version)
			assert.Equal(t, "1.2.3", pkg.Version.String())
		})
	}
}

func TestApplyGenSDKVersionOverride_InvalidAndEmpty(t *testing.T) {
	t.Parallel()

	t.Run("invalid version", func(t *testing.T) {
		t.Parallel()

		spec := &schema.PackageSpec{Name: "example"}
		sink, _, _ := newTestSink()
		err := applyGenSDKVersionOverride(spec, "not-a-semver", sink)
		require.ErrorContains(t, err, `invalid version "not-a-semver"`)
		assert.Empty(t, spec.Version)
	})

	t.Run("empty version is no-op", func(t *testing.T) {
		t.Parallel()

		spec := &schema.PackageSpec{Name: "example", Version: "0.2.0"}
		sink, stdout, stderr := newTestSink()
		require.NoError(t, applyGenSDKVersionOverride(spec, "", sink))
		assert.Equal(t, "0.2.0", spec.Version)
		assert.Empty(t, stdout.String())
		assert.Empty(t, stderr.String())
	})
}

func TestWarnIfVersionIgnored(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		spec         schema.PackageSpec
		language     string
		wantWarning  bool
		wantContains []string
		wantAbsent   []string
	}{
		{
			name: "supportPack enabled suppresses warning for all languages",
			spec: schema.PackageSpec{
				Name:    "example",
				Version: "1.2.3",
				Meta:    &schema.MetadataSpec{SupportPack: true},
			},
			language:    "all",
			wantWarning: false,
		},
		{
			name: "parameterized package implicitly supports pack",
			spec: schema.PackageSpec{
				Name:    "example",
				Version: "1.2.3",
				Parameterization: &schema.ParameterizationSpec{
					BaseProvider: schema.BaseProviderSpec{
						Name:    "base",
						Version: "1.0.0",
					},
					Parameter: []byte("param"),
				},
			},
			language:    "nodejs",
			wantWarning: false,
		},
		{
			name: "nodejs respectSchemaVersion avoids false positive",
			spec: schema.PackageSpec{
				Name:    "example",
				Version: "1.2.3",
				Language: map[string]schema.RawMessage{
					"nodejs": schema.RawMessage(`{"respectSchemaVersion": true}`),
				},
			},
			language:    "typescript",
			wantWarning: false,
		},
		{
			name: "python respectSchemaVersion avoids false positive",
			spec: schema.PackageSpec{
				Name:    "example",
				Version: "1.2.3",
				Language: map[string]schema.RawMessage{
					"python": schema.RawMessage(`{"respectSchemaVersion": true}`),
				},
			},
			language:    "python",
			wantWarning: false,
		},
		{
			name: "go respectSchemaVersion avoids false positive",
			spec: schema.PackageSpec{
				Name:    "example",
				Version: "1.2.3",
				Language: map[string]schema.RawMessage{
					"go": schema.RawMessage(`{"respectSchemaVersion": true}`),
				},
			},
			language:    "go",
			wantWarning: false,
		},
		{
			name: "csharp respectSchemaVersion avoids false positive for dotnet",
			spec: schema.PackageSpec{
				Name:    "example",
				Version: "1.2.3",
				Language: map[string]schema.RawMessage{
					"csharp": schema.RawMessage(`{"respectSchemaVersion": true}`),
				},
			},
			language:    "csharp",
			wantWarning: false,
		},
		{
			name: "java always respects pkg.Version without supportPack",
			spec: schema.PackageSpec{
				Name:    "example",
				Version: "1.2.3",
			},
			language:    "java",
			wantWarning: false,
		},
		{
			name: "warns for nodejs when neither supportPack nor respectSchemaVersion is set",
			spec: schema.PackageSpec{
				Name:    "example",
				Version: "1.2.3",
			},
			language:     "nodejs",
			wantWarning:  true,
			wantContains: []string{"--version will be ignored", "nodejs SDK", `"supportPack": true`},
		},
		{
			name: "warns when respectSchemaVersion is explicitly false",
			spec: schema.PackageSpec{
				Name:    "example",
				Version: "1.2.3",
				Language: map[string]schema.RawMessage{
					"python": schema.RawMessage(`{"respectSchemaVersion": false}`),
				},
			},
			language:     "python",
			wantWarning:  true,
			wantContains: []string{"--version will be ignored", "python SDK", `"supportPack": true`},
		},
		{
			name: "respectSchemaVersion on nodejs does not silence warning for python",
			spec: schema.PackageSpec{
				Name:    "example",
				Version: "1.2.3",
				Language: map[string]schema.RawMessage{
					"nodejs": schema.RawMessage(`{"respectSchemaVersion": true}`),
				},
			},
			language:     "python",
			wantWarning:  true,
			wantContains: []string{"python SDK", `"supportPack": true`},
		},
		{
			name: "language all warns only for languages that ignore version",
			spec: schema.PackageSpec{
				Name:    "example",
				Version: "1.2.3",
			},
			language:     "all",
			wantWarning:  true,
			wantContains: []string{"dotnet, go, nodejs, python SDKs", `"supportPack": true`},
			wantAbsent:   []string{"java"},
		},
		{
			name: "language all skips languages with respectSchemaVersion set",
			spec: schema.PackageSpec{
				Name:    "example",
				Version: "1.2.3",
				Language: map[string]schema.RawMessage{
					"nodejs": schema.RawMessage(`{"respectSchemaVersion": true}`),
					"python": schema.RawMessage(`{"respectSchemaVersion": true}`),
				},
			},
			language:     "all",
			wantWarning:  true,
			wantContains: []string{"dotnet, go SDKs", `"supportPack": true`},
			wantAbsent:   []string{"nodejs", "python", "java"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pkg, err := packages.BindSpec(tt.spec, schema.NewNullLoader())
			require.NoError(t, err)

			lang := cmdCmd.NormalizeRuntimeName(tt.language)
			langs := []string{lang}
			if lang == "all" {
				langs = allGenSDKLanguages
			}

			sink, _, stderr := newTestSink()
			warnIfVersionIgnored(pkg, langs, sink)

			if !tt.wantWarning {
				assert.Empty(t, stderr.String())
				return
			}
			for _, sub := range tt.wantContains {
				assert.Contains(t, stderr.String(), sub)
			}
			for _, sub := range tt.wantAbsent {
				assert.NotContains(t, stderr.String(), sub)
			}
		})
	}
}
