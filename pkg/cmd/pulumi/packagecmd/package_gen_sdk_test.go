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
	"io"
	"testing"

	"github.com/blang/semver"
	"github.com/stretchr/testify/assert"

	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
)

func TestGenSdkUnpinnedGitVersionWarning(t *testing.T) {
	t.Parallel()

	const gitURL = "git://example.com/org/repo"
	const warning = "warning: package version 0.0.0 with download URL " + gitURL + " installs " +
		"the latest commit on the default branch; pass --version to pin a tag or commit\n"
	zero := semver.MustParse("0.0.0")
	tests := []struct {
		name        string
		version     *semver.Version
		downloadURL string
		local       bool
		want        string
	}{
		{name: "unpinned git version", version: &zero, downloadURL: gitURL, want: warning},
		{name: "tagged version", version: new(semver.MustParse("0.0.1")), downloadURL: gitURL},
		{name: "commit version", version: new(semver.MustParse("0.0.0-x")), downloadURL: gitURL},
		{name: "https URL", version: &zero, downloadURL: "https://example.com/org/repo"},
		{name: "empty URL", version: &zero},
		{name: "missing version", downloadURL: gitURL},
		{name: "local SDK", version: &zero, downloadURL: gitURL, local: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var stderr bytes.Buffer
			sink := diag.DefaultSink(io.Discard, &stderr, diag.FormatOptions{Color: colors.Never})
			pkg := &schema.Package{Version: tt.version, PluginDownloadURL: tt.downloadURL}
			warnGenSdkUnpinnedGitVersion(sink, pkg, tt.local)

			assert.Equal(t, tt.want, stderr.String())
		})
	}
}
