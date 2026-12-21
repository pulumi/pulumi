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

package tests

import (
	"crypto/sha256"

	"github.com/blang/semver"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/pkg/v3/testing/pulumi-test-language/providers"
)

func init() {
	version := semver.Version{Major: 67}
	linux := sha256.Sum256([]byte("simple-" + version.String() + "-linux-amd64"))
	darwin := sha256.Sum256([]byte("simple-" + version.String() + "-darwin-arm64"))
	windows := sha256.Sum256([]byte("simple-" + version.String() + "-windows-amd64"))
	expected := map[string][]byte{
		"linux-amd64":   linux[:],
		"darwin-arm64":  darwin[:],
		"windows-amd64": windows[:],
	}
	LanguageTests["l2-provider-plugin-checksums"] = LanguageTest{
		Providers: []func() plugin.Provider{
			func() plugin.Provider { return &providers.SimpleProvider{Version: &version} },
		},
		SDKPluginChecksums: map[string]map[string][]byte{
			"simple": expected,
		},
		Runs: []TestRun{
			{Assert: func(l *L, res AssertArgs) {
				RequireStackResource(l, res.Err, res.Changes)
				RequireSingleResource(l, res.Snap.Resources, "simple:index:Resource")
			}},
		},
	}
}
