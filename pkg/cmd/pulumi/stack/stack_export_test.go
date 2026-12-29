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

package stack

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/pulumi/pulumi/pkg/v3/backend"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	"github.com/pulumi/pulumi/pkg/v3/secrets/b64"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/stretchr/testify/require"
)

func TestStackExport_File(t *testing.T) {
	t.Parallel()

	// The ciphertext is the base64 encoding of "hunter2" as a JSON string.
	deployment := &apitype.UntypedDeployment{Version: 3, Deployment: json.RawMessage(`{
		"secrets_providers": {"type": "b64"},
		"resources": [{
			"urn": "urn:pulumi:stk::proj::pulumi:pulumi:Stack::proj-stk",
			"type": "pulumi:pulumi:Stack",
			"outputs": {"password": {
				"4dabf18193072939515e22adb298388d": "1b47061264138c4ac30d75fd1eb44270",
				"ciphertext": "Imh1bnRlcjIi"
			}}
		}]
	}`)}
	be := &backend.MockBackend{
		ExportDeploymentF: func(context.Context, backend.Stack) (*apitype.UntypedDeployment, error) {
			return deployment, nil
		},
	}
	be.GetStackF = func(context.Context, backend.StackReference) (backend.Stack, error) {
		return &backend.MockStack{BackendF: func() backend.Backend { return be }}, nil
	}
	lm := &cmdBackend.MockLoginManager{
		LoginF: func(context.Context, pkgWorkspace.Context, diag.Sink, string, *workspace.Project, bool, bool,
			colors.Colorization, ...cmdBackend.LoginOption,
		) (backend.Backend, error) {
			return be, nil
		},
	}

	for name, showSecrets := range map[string]bool{"encrypted": false, "plaintext": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "export.json")
			args := []string{"--stack", "stk", "--file", path}
			if showSecrets {
				args = append(args, "--show-secrets")
			}
			cmd := newStackExportCmd(&pkgWorkspace.MockContext{}, lm, b64.Base64SecretsProvider)
			cmd.SetArgs(args)
			require.NoError(t, cmd.ExecuteContext(t.Context()))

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
			require.NoError(t, cmd.ExecuteContext(t.Context()))
			overwritten, err := os.ReadFile(path)
			require.NoError(t, err)
			require.True(t, json.Valid(overwritten))
		})
	}
}
