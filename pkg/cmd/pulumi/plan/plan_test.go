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

package plan

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/stretchr/testify/require"
)

func TestWrite(t *testing.T) {
	t.Parallel()

	plan := &deploy.Plan{ResourcePlans: map[resource.URN]*deploy.ResourcePlan{
		"urn:pulumi:stk::proj::pkg:index:Res::res": {
			Outputs: property.NewMap(map[string]property.Value{
				"password": property.New("hunter2").WithSecret(true),
			}),
		},
	}}

	for name, showSecrets := range map[string]bool{"encrypted": false, "plaintext": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "plan.json")
			require.NoError(t, Write(path, plan, config.Base64Crypter, showSecrets))

			contents, err := os.ReadFile(path)
			require.NoError(t, err)
			require.True(t, json.Valid(contents))
			if showSecrets {
				require.Contains(t, string(contents), "hunter2")
			} else {
				require.NotContains(t, string(contents), "hunter2")
			}

			if runtime.GOOS != "windows" {
				info, err := os.Stat(path)
				require.NoError(t, err)
				require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
			}

			// A longer file is overwritten.
			require.NoError(t, os.WriteFile(path, bytes.Repeat([]byte("x"), 10_000), 0o600))
			require.NoError(t, Write(path, plan, config.Base64Crypter, showSecrets))
			overwritten, err := os.ReadFile(path)
			require.NoError(t, err)
			require.True(t, json.Valid(overwritten))
		})
	}
}
