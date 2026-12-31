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

package lifecycletest

import (
	"context"
	"crypto/sha256"
	"testing"

	"github.com/blang/semver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	. "github.com/pulumi/pulumi/pkg/v3/engine"
	lt "github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/framework"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/deploytest"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

type checksumPluginManager struct {
	lt.NopPluginManager
	plugins []workspace.PluginDescriptor
}

func (m *checksumPluginManager) GetPluginPath(
	_ context.Context, _ diag.Sink, spec workspace.PluginDescriptor, _ []workspace.ProjectPlugin,
) (string, error) {
	m.plugins = append(m.plugins, spec)
	return "installed", nil
}

func TestSnapshotPluginChecksumBackfill(t *testing.T) {
	t.Parallel()

	const downloadURL = "https://example.com/plugins"
	version := semver.MustParse("1.0.0")
	discoveredDigest := sha256.Sum256([]byte("discovered archive"))
	savedDigest := sha256.Sum256([]byte("saved archive"))
	discovered := map[string][]byte{"linux-amd64": discoveredDigest[:]}
	saved := map[string][]byte{"linux-amd64": savedDigest[:]}

	for _, tt := range []struct {
		name        string
		snapshotURL string
		saved       map[string][]byte
		want        map[string][]byte
	}{
		{name: "backfill missing checksums", snapshotURL: downloadURL, want: discovered},
		{name: "preserve saved checksums", snapshotURL: downloadURL, saved: saved, want: saved},
		{name: "different download URL", snapshotURL: "https://example.com/other"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			loader := deploytest.NewProviderLoader("pkgA", version, func() (plugin.Provider, error) {
				return &deploytest.Provider{}, nil
			}, deploytest.WithoutGrpc)
			setup := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
				_, err := monitor.RegisterResource("pkgA:m:typA", "res", true, deploytest.ResourceOptions{
					Version:           version.String(),
					PluginDownloadURL: tt.snapshotURL,
					PluginChecksums:   tt.saved,
				})
				return err
			})
			p := &lt.TestPlan{
				Options: lt.TestUpdateOptions{
					T:                t,
					HostF:            deploytest.NewPluginHostF(nil, nil, setup, nil, nil, loader),
					SkipDisplayTests: true,
				},
			}
			project := p.GetProject()
			snap, err := lt.TestOp(Update).Run(project, p.GetTarget(t, nil), p.Options, false, p.BackendClient, nil)
			require.NoError(t, err)

			rt := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, _ *deploytest.ResourceMonitor) error {
				return nil
			}, workspace.PackageDescriptor{PluginDescriptor: workspace.PluginDescriptor{
				Name:              "pkgA",
				Kind:              apitype.ResourcePlugin,
				Version:           &version,
				PluginDownloadURL: downloadURL,
				Checksums:         discovered,
			}})
			pm := &checksumPluginManager{}
			p.Options.HostF = deploytest.NewPluginHostF(nil, nil, rt, nil, nil, loader)
			p.Options.PluginManager = pm
			_, err = lt.TestOp(Update).Run(project, p.GetTarget(t, snap), p.Options, false, p.BackendClient, nil)
			require.NoError(t, err)
			require.Len(t, pm.plugins, 1)
			assert.Equal(t, "pkgA", pm.plugins[0].Name)
			assert.Equal(t, tt.snapshotURL, pm.plugins[0].PluginDownloadURL)
			assert.Equal(t, tt.want, pm.plugins[0].Checksums)
		})
	}
}
