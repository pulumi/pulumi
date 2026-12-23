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

package packageinstallation

import (
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/stretchr/testify/require"
)

func TestHashPluginSpecChecksumOrder(t *testing.T) {
	t.Parallel()

	spec := workspace.PluginDescriptor{
		Name: "example",
		Kind: apitype.ResourcePlugin,
		Checksums: map[string][]byte{
			"darwin-arm64":  {1},
			"linux-amd64":   {2},
			"windows-amd64": {3},
		},
	}

	expected := hashPluginSpec(spec)
	// Go can choose a different iteration order each time a map is traversed.
	for range 128 {
		require.Equal(t, expected, hashPluginSpec(spec))
	}
}
