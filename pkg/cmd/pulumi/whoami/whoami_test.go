// Copyright 2023, Pulumi Corporation.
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

package whoami

import (
	"bytes"
	"context"
	"testing"

	"github.com/pulumi/pulumi/pkg/v3/backend"
	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWhoAmICmd_default(t *testing.T) {
	t.Parallel()

	ws := &pkgWorkspace.MockContext{}
	be := &backend.MockBackend{
		CurrentUserF: func() (string, []string, *workspace.TokenInformation, error) {
			return "user1", []string{"org1", "org2"}, nil, nil
		},
	}
	lm := &cmdBackend.MockLoginManager{
		CurrentF: func(
			context.Context, pkgWorkspace.Context, diag.Sink, string, *workspace.Project, bool,
		) (backend.Backend, error) {
			return be, nil
		},
	}

	var buff bytes.Buffer
	cmd := NewWhoAmICmd(ws, lm)
	cmd.SetOut(&buff)
	err := cmd.Execute()
	require.NoError(t, err)

	assert.Equal(t, "user1\n", buff.String())
}

func TestWhoAmICmd_verbose(t *testing.T) {
	t.Parallel()

	ws := &pkgWorkspace.MockContext{}
	be := &backend.MockBackend{
		CurrentUserF: func() (string, []string, *workspace.TokenInformation, error) {
			return "user2", []string{"org1", "org2"}, nil, nil
		},
		URLF: func() string {
			return "https://pulumi.example.com"
		},
	}
	lm := &cmdBackend.MockLoginManager{
		CurrentF: func(
			context.Context, pkgWorkspace.Context, diag.Sink, string, *workspace.Project, bool,
		) (backend.Backend, error) {
			return be, nil
		},
	}

	var buff bytes.Buffer
	cmd := NewWhoAmICmd(ws, lm)
	cmd.SetArgs([]string{"--verbose"})
	cmd.SetOut(&buff)
	err := cmd.Execute()
	require.NoError(t, err)

	stdout := buff.String()
	assert.Contains(t, stdout, "User: user2")
	assert.Contains(t, stdout, "Organizations: org1, org2")
	assert.Contains(t, stdout, "Backend URL: https://pulumi.example.com")
	assert.Contains(t, stdout, "Token type: personal")
}

func TestWhoAmICmd_json(t *testing.T) {
	t.Parallel()

	ws := &pkgWorkspace.MockContext{}
	be := &backend.MockBackend{
		CurrentUserF: func() (string, []string, *workspace.TokenInformation, error) {
			return "user3", []string{"org1", "org2"}, nil, nil
		},
		URLF: func() string {
			return "https://pulumi.example.com"
		},
	}
	lm := &cmdBackend.MockLoginManager{
		CurrentF: func(
			context.Context, pkgWorkspace.Context, diag.Sink, string, *workspace.Project, bool,
		) (backend.Backend, error) {
			return be, nil
		},
	}

	var buff bytes.Buffer
	cmd := NewWhoAmICmd(ws, lm)
	cmd.SetArgs([]string{"--json"})
	cmd.SetOut(&buff)
	err := cmd.Execute()
	require.NoError(t, err)

	assert.JSONEq(t, `{
		"user": "user3",
		"organizations": ["org1", "org2"],
		"url": "https://pulumi.example.com"
	}`, buff.String())
}

func TestWhoAmICmd_verbose_teamToken(t *testing.T) {
	t.Parallel()

	ws := &pkgWorkspace.MockContext{}
	be := &backend.MockBackend{
		CurrentUserF: func() (string, []string, *workspace.TokenInformation, error) {
			return "user2", []string{"org1", "org2"}, &workspace.TokenInformation{
				Name: "team-token",
				Team: "myTeam",
			}, nil
		},
		URLF: func() string {
			return "https://pulumi.example.com"
		},
	}
	lm := &cmdBackend.MockLoginManager{
		CurrentF: func(
			context.Context, pkgWorkspace.Context, diag.Sink, string, *workspace.Project, bool,
		) (backend.Backend, error) {
			return be, nil
		},
	}

	var buff bytes.Buffer
	cmd := NewWhoAmICmd(ws, lm)
	cmd.SetArgs([]string{"--verbose"})
	cmd.SetOut(&buff)
	err := cmd.Execute()
	require.NoError(t, err)

	stdout := buff.String()
	assert.Contains(t, stdout, "User: user2")
	assert.Contains(t, stdout, "Organizations: org1, org2")
	assert.Contains(t, stdout, "Backend URL: https://pulumi.example.com")
	assert.Contains(t, stdout, "Token type: team: myTeam")
	assert.Contains(t, stdout, "Token name: team-token")
}

func TestWhoAmICmd_verbose_teamTokenWithOrganization(t *testing.T) {
	t.Parallel()

	ws := &pkgWorkspace.MockContext{}
	be := &backend.MockBackend{
		CurrentUserF: func() (string, []string, *workspace.TokenInformation, error) {
			return "team-account:abc123", []string{"org1"}, &workspace.TokenInformation{
				Name:         "team-token",
				Organization: "My Org",
				Team:         "My Team",
			}, nil
		},
		URLF: func() string {
			return "https://pulumi.example.com"
		},
	}
	lm := &cmdBackend.MockLoginManager{
		CurrentF: func(
			context.Context, pkgWorkspace.Context, diag.Sink, string, *workspace.Project, bool,
		) (backend.Backend, error) {
			return be, nil
		},
	}

	var buff bytes.Buffer
	cmd := NewWhoAmICmd(ws, lm)
	cmd.SetArgs([]string{"--verbose"})
	cmd.SetOut(&buff)
	err := cmd.Execute()
	require.NoError(t, err)

	stdout := buff.String()
	assert.Contains(t, stdout, "Token type: team: My Team\n")
	assert.Contains(t, stdout, "Token name: team-token")
}

func TestWhoAmICmd_json_teamToken(t *testing.T) {
	t.Parallel()

	ws := &pkgWorkspace.MockContext{}
	be := &backend.MockBackend{
		CurrentUserF: func() (string, []string, *workspace.TokenInformation, error) {
			return "user3", []string{"org1", "org2"}, &workspace.TokenInformation{
				Name: "team-token",
				Team: "myTeam",
			}, nil
		},
		URLF: func() string {
			return "https://pulumi.example.com"
		},
	}
	lm := &cmdBackend.MockLoginManager{
		CurrentF: func(
			context.Context, pkgWorkspace.Context, diag.Sink, string, *workspace.Project, bool,
		) (backend.Backend, error) {
			return be, nil
		},
	}

	var buff bytes.Buffer
	cmd := NewWhoAmICmd(ws, lm)
	cmd.SetArgs([]string{"--json"})
	cmd.SetOut(&buff)
	err := cmd.Execute()
	require.NoError(t, err)

	assert.JSONEq(t, `{
		"user": "user3",
		"organizations": ["org1", "org2"],
		"tokenInformation": {"name": "team-token", "team": "myTeam"},
		"url": "https://pulumi.example.com"
	}`, buff.String())
}

func TestWhoAmICmd_verbose_servicePrincipalToken(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		organization string
		expected     string
	}{
		{"with organization", "org1", "Token type: service principal: ci-bot (organization: org1)\n"},
		{"without organization", "", "Token type: service principal: ci-bot\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			ws := &pkgWorkspace.MockContext{}
			be := &backend.MockBackend{
				CurrentUserF: func() (string, []string, *workspace.TokenInformation, error) {
					return "service-principal:abc123", []string{"org1"}, &workspace.TokenInformation{
						Name:             "sp-token",
						Organization:     c.organization,
						ServicePrincipal: "ci-bot",
					}, nil
				},
				URLF: func() string {
					return "https://pulumi.example.com"
				},
			}
			lm := &cmdBackend.MockLoginManager{
				CurrentF: func(
					context.Context, pkgWorkspace.Context, diag.Sink, string, *workspace.Project, bool,
				) (backend.Backend, error) {
					return be, nil
				},
			}

			var buff bytes.Buffer
			cmd := NewWhoAmICmd(ws, lm)
			cmd.SetArgs([]string{"--verbose"})
			cmd.SetOut(&buff)
			err := cmd.Execute()
			require.NoError(t, err)

			stdout := buff.String()
			assert.Contains(t, stdout, "User: service-principal:abc123")
			assert.Contains(t, stdout, c.expected)
			assert.Contains(t, stdout, "Token name: sp-token")
		})
	}
}

func TestWhoAmICmd_json_servicePrincipalToken(t *testing.T) {
	t.Parallel()

	ws := &pkgWorkspace.MockContext{}
	be := &backend.MockBackend{
		CurrentUserF: func() (string, []string, *workspace.TokenInformation, error) {
			return "service-principal:abc123", []string{"org1"}, &workspace.TokenInformation{
				Name:             "sp-token",
				Organization:     "org1",
				ServicePrincipal: "ci-bot",
			}, nil
		},
		URLF: func() string {
			return "https://pulumi.example.com"
		},
	}
	lm := &cmdBackend.MockLoginManager{
		CurrentF: func(
			context.Context, pkgWorkspace.Context, diag.Sink, string, *workspace.Project, bool,
		) (backend.Backend, error) {
			return be, nil
		},
	}

	var buff bytes.Buffer
	cmd := NewWhoAmICmd(ws, lm)
	cmd.SetArgs([]string{"--json"})
	cmd.SetOut(&buff)
	err := cmd.Execute()
	require.NoError(t, err)

	assert.JSONEq(t, `{
		"user": "service-principal:abc123",
		"organizations": ["org1"],
		"tokenInformation": {"name": "sp-token", "organization": "org1", "servicePrincipal": "ci-bot"},
		"url": "https://pulumi.example.com"
	}`, buff.String())
}

func TestWhoAmICmd_verbose_unknownToken(t *testing.T) {
	t.Parallel()

	ws := &pkgWorkspace.MockContext{}
	be := &backend.MockBackend{
		CurrentUserF: func() (string, []string, *workspace.TokenInformation, error) {
			return "user2", []string{"org1", "org2"}, &workspace.TokenInformation{
				Name: "bad-token",
			}, nil
		},
		URLF: func() string {
			return "https://pulumi.example.com"
		},
	}
	lm := &cmdBackend.MockLoginManager{
		CurrentF: func(
			context.Context, pkgWorkspace.Context, diag.Sink, string, *workspace.Project, bool,
		) (backend.Backend, error) {
			return be, nil
		},
	}

	var buff bytes.Buffer
	cmd := NewWhoAmICmd(ws, lm)
	cmd.SetArgs([]string{"--verbose"})
	cmd.SetOut(&buff)
	err := cmd.Execute()
	require.NoError(t, err)

	stdout := buff.String()
	assert.Contains(t, stdout, "User: user2")
	assert.Contains(t, stdout, "Organizations: org1, org2")
	assert.Contains(t, stdout, "Backend URL: https://pulumi.example.com")
	assert.Contains(t, stdout, "Token type: unknown")
	assert.Contains(t, stdout, "Token name: bad-token")
}

func TestWhoAmICmd_notLoggedIn(t *testing.T) {
	t.Parallel()

	ws := &pkgWorkspace.MockContext{}
	lm := &cmdBackend.MockLoginManager{
		CurrentF: func(
			context.Context, pkgWorkspace.Context, diag.Sink, string, *workspace.Project, bool,
		) (backend.Backend, error) {
			return nil, nil
		},
	}

	cmd := NewWhoAmICmd(ws, lm)
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	err := cmd.Execute()
	assert.ErrorIs(t, err, backenderr.LoginRequiredError{})
	var loginErr backenderr.LoginRequiredError
	if assert.ErrorAs(t, err, &loginErr) {
		assert.Equal(t, backenderr.LoginHelp{
			TokensURL:   "https://app.pulumi.com/user/settings/tokens",
			PulumiCloud: true,
		}, loginErr.LoginHelp)
	}
}
