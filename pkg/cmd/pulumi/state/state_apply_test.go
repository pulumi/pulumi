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

package state

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/pulumi/pulumi/pkg/v3/backend"
	"github.com/pulumi/pulumi/pkg/v3/backend/diy"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	"github.com/pulumi/pulumi/pkg/v3/secrets"
	"github.com/pulumi/pulumi/pkg/v3/secrets/passphrase"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/urn"
	"github.com/pulumi/pulumi/sdk/v3/go/common/testing/diagtest"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/stretchr/testify/require"
)

func TestApplyStagedMoves(t *testing.T) {
	ctx := t.Context()
	tmpDir := t.TempDir()
	t.Setenv("PULUMI_CONFIG_PASSPHRASE", "test")

	b, err := diy.New(ctx, diagtest.LogSink(t), "file://"+filepath.ToSlash(tmpDir), nil)
	require.NoError(t, err)

	_, sm, err := passphrase.NewPassphraseSecretsManager(ctx, "test")
	require.NoError(t, err)

	source := createStackWithSecretsManager(
		t, b, "organization/test/sourceStack", sm, applyTestResources("sourceStack", "one", "two", "three"))
	destB := createStackWithSecretsManager(t, b, "organization/test/destB", sm, nil)
	destC := createStackWithSecretsManager(t, b, "organization/test/destC", sm, nil)

	path := filepath.Join(tmpDir, "moves.yaml")
	err = os.WriteFile(path, []byte(`operations:
  - move:
      source: organization/test/sourceStack
      dest: organization/test/destB
      resources:
        - urn:pulumi:sourceStack::test::a:b:c::*
      exclude:
        - urn:pulumi:sourceStack::test::a:b:c::three
      force: false
  - move:
      source: organization/test/destB
      dest: organization/test/destC
      resources:
        - urn:pulumi:destB::test::a:b:c::two
      force: false
`), 0o600)
	require.NoError(t, err)

	ws := &pkgWorkspace.MockContext{
		ReadProjectF: func(string) (*workspace.Project, string, error) {
			return nil, "", workspace.ErrProjectNotFound
		},
	}
	lm := &cmdBackend.MockLoginManager{
		LoginF: func(
			context.Context, pkgWorkspace.Context, diag.Sink, string, *workspace.Project, bool, bool,
			colors.Colorization, ...cmdBackend.LoginOption,
		) (backend.Backend, error) {
			return b, nil
		},
	}

	var stdout bytes.Buffer
	cmd := stateMoveCmd{Yes: true, Stdout: &stdout, Colorizer: colors.Never}
	require.NoError(t, cmd.runApply(ctx, diagtest.LogSink(t), ws, lm, path))

	//nolint:lll
	expectedStdout := `Planning to move the following resources from organization/test/sourceStack to organization/test/destB:

  - urn:pulumi:sourceStack::test::a:b:c::one
  - urn:pulumi:sourceStack::test::a:b:c::two

Planning to move the following resources from organization/test/destB to organization/test/destC:

  - urn:pulumi:destB::test::a:b:c::two

Successfully moved resources from organization/test/sourceStack to organization/test/destB
Successfully moved resources from organization/test/destB to organization/test/destC
`
	require.Equal(t, expectedStdout, stdout.String())

	sp := (&secrets.MockProvider{}).Add("passphrase", func(state json.RawMessage) (secrets.Manager, error) {
		return passphrase.NewPromptingPassphraseSecretsManagerFromState(ctx, state)
	})
	require.Equal(t, []urn.URN{
		"urn:pulumi:sourceStack::test::pulumi:pulumi:Stack::test-sourceStack",
		"urn:pulumi:sourceStack::test::pulumi:providers:a::default_1_0_0",
		"urn:pulumi:sourceStack::test::a:b:c::three",
	}, stackURNs(t, ctx, b, source, sp))
	require.Equal(t, []urn.URN{
		"urn:pulumi:destB::test::pulumi:pulumi:Stack::test-destB",
		"urn:pulumi:destB::test::pulumi:providers:a::default_1_0_0",
		"urn:pulumi:destB::test::a:b:c::one",
	}, stackURNs(t, ctx, b, destB, sp))
	require.Equal(t, []urn.URN{
		"urn:pulumi:destC::test::pulumi:pulumi:Stack::test-destC",
		"urn:pulumi:destC::test::pulumi:providers:a::default_1_0_0",
		"urn:pulumi:destC::test::a:b:c::two",
	}, stackURNs(t, ctx, b, destC, sp))
}

func TestApplyInvalidStagedOperations(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		contents string
		err      string
	}{
		{"no operations", "operations: []\n", "no operations staged in"},
		{"empty operation", "operations:\n  - {}\n", "operation 1 in"},
		{"unknown operation", "operations:\n  - delete: {}\n", "field delete not found"},
		{
			"unknown move field",
			"operations:\n  - move:\n      source: a\n      destination: b\n",
			"field destination not found",
		},
		{
			"move without dest",
			"operations:\n  - move:\n      source: a\n      resources: [u]\n",
			"must specify both source and dest",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "operations.yaml")
			require.NoError(t, os.WriteFile(path, []byte(c.contents), 0o600))

			cmd := stateMoveCmd{Colorizer: colors.Never}
			err := cmd.runApply(
				t.Context(), diagtest.LogSink(t), &pkgWorkspace.MockContext{}, &cmdBackend.MockLoginManager{}, path)
			require.ErrorContains(t, err, c.err)
		})
	}
}
