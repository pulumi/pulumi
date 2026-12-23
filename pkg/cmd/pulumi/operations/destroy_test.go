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

package operations

import (
	"context"
	"errors"
	"testing"

	"github.com/pulumi/pulumi/pkg/v3/backend"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/hints"
	sdkDisplay "github.com/pulumi/pulumi/pkg/v3/display"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/secrets"
	"github.com/pulumi/pulumi/pkg/v3/secrets/b64"
	"github.com/pulumi/pulumi/pkg/v3/util/testutil"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The DIY backend ignores the operation's project name, so a local integration test can't catch a wrong one.
//
//nolint:paralleltest // changes directory for process, mocks login manager
func TestDestroyOutsideProjectUsesStackProject(t *testing.T) {
	t.Chdir(t.TempDir())

	errDestroy := errors.New("reached destroy")
	stack := &backend.MockStack{
		RefF: func() backend.StackReference {
			return &backend.MockStackReference{
				StringV: "org/project/stack", ProjectV: "project", NameV: tokens.MustParseStackName("stack"),
				FullyQualifiedNameV: "org/project/stack",
			}
		},
		DefaultSecretManagerF: func(context.Context, *workspace.ProjectStack) (secrets.Manager, error) {
			return b64.NewBase64SecretsManager(), nil
		},
		OrgNameF:  func() string { return "org" },
		SnapshotF: func(context.Context, secrets.Provider) (*deploy.Snapshot, error) { return nil, nil },
	}
	be := &backend.MockBackend{
		NameF: func() string { return "mock" },
		URLF:  func() string { return "https://api.example.com" },
		ParseStackReferenceF: func(string) (backend.StackReference, error) {
			return stack.Ref(), nil
		},
		GetStackF: func(context.Context, backend.StackReference) (backend.Stack, error) { return stack, nil },
		GetLatestConfigurationF: func(context.Context, backend.Stack) (backend.LatestConfiguration, error) {
			return backend.LatestConfiguration{Config: config.Map{}}, nil
		},
		DestroyF: func(
			_ context.Context, _ backend.Stack, op backend.UpdateOperation,
		) (sdkDisplay.ResourceChanges, error) {
			assert.Equal(t, tokens.PackageName("project"), op.Proj.Name)
			return nil, errDestroy
		},
	}
	stack.BackendF = func() backend.Backend { return be }
	testutil.MockLoginManager(t, &cmdBackend.MockLoginManager{
		CurrentF: func(context.Context, pkgWorkspace.Context, diag.Sink, string, *workspace.Project, bool,
		) (backend.Backend, error) {
			return be, nil
		},
		LoginF: func(context.Context, pkgWorkspace.Context, diag.Sink, string, *workspace.Project, bool, bool,
			colors.Colorization, ...cmdBackend.LoginOption,
		) (backend.Backend, error) {
			return be, nil
		},
	})

	cmd := NewDestroyCmd(hints.New())
	cmd.SetArgs([]string{"--yes", "--skip-preview", "--stack", "org/project/stack"})
	require.ErrorIs(t, cmd.ExecuteContext(t.Context()), errDestroy)
}
