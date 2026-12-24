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

package auth

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

func TestDeleteAccountFallsBackToAgentCredentials(t *testing.T) {
	ptesting.IsolateCredentials(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	t.Setenv("CODEX_SANDBOX", "1")

	cloudURL := "https://api.logout-agent.example.com"
	err := workspace.StoreAgentAccount(cloudURL, workspace.Account{AccessToken: "agent-token"}, true)
	require.NoError(t, err)
	err = workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:   "https://app.pulumi.com/claim/logout-agent",
		ClaimToken: "logout-agent",
		CloudURL:   cloudURL,
		ValidUntil: time.Now().Add(time.Hour),
	})
	require.NoError(t, err)

	err = deleteAccount(t.Context(), cloudURL)
	require.NoError(t, err)

	account, err := workspace.GetAgentAccount(cloudURL)
	require.NoError(t, err)
	assert.Empty(t, account.AccessToken)
	claim, err := workspace.GetAgentClaim()
	require.NoError(t, err)
	assert.Empty(t, claim.ClaimURL)
}

func TestCredentialsContainAccountIncludesTokenlessCurrentBackend(t *testing.T) {
	t.Parallel()

	cloudURL := "file://~"
	creds := workspace.Credentials{
		Current: cloudURL,
		Accounts: map[string]workspace.Account{
			cloudURL: {},
		},
	}

	assert.True(t, credentialsContainAccount(creds, cloudURL))
}

func TestDeleteAccountSkipsAgentFallbackWhenExplicitPathSet(t *testing.T) {
	ptesting.IsolateCredentials(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	credsDir := t.TempDir()
	t.Setenv("CODEX_SANDBOX", "1")
	t.Setenv(workspace.PulumiCredentialsPathEnvVar, credsDir)

	const cloudURL = "https://api.logout-explicit.example.com"
	require.NoError(t, workspace.StoreAgentAccount(cloudURL, workspace.Account{AccessToken: "agent-token"}, true))
	err := workspace.StoreCredentials(workspace.Credentials{
		Accounts: map[string]workspace.Account{
			cloudURL: {AccessToken: "default-token"},
		},
	})
	require.NoError(t, err)

	err = deleteAccount(t.Context(), cloudURL)
	require.NoError(t, err)

	creds, err := workspace.GetStoredCredentials()
	require.NoError(t, err)
	assert.NotContains(t, creds.Accounts, cloudURL)

	// Logging out again must leave the agent account alone
	require.NoError(t, deleteAccount(t.Context(), cloudURL))
	agentAccount, err := workspace.GetAgentAccount(cloudURL)
	require.NoError(t, err)
	assert.Equal(t, "agent-token", agentAccount.AccessToken)
}

func TestDeleteAllAccountsSkipsAgentFallbackOutsideAgentMode(t *testing.T) {
	credsDir := ptesting.IsolateCredentials(t).Home
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	credsPath := filepath.Join(credsDir, "credentials.json")

	const agentURL = "https://api.agent.example.com"
	require.NoError(t, workspace.StoreAgentAccount(agentURL, workspace.Account{AccessToken: "agent-token"}, true))

	err := workspace.StoreCredentials(workspace.Credentials{
		Accounts: map[string]workspace.Account{
			"https://api.logout-all.example.com": {AccessToken: "default-token"},
		},
	})
	require.NoError(t, err)

	err = deleteAllAccounts(t.Context(), false)
	require.NoError(t, err)

	_, err = os.Stat(credsPath)
	assert.True(t, os.IsNotExist(err))
	agentAccount, err := workspace.GetAgentAccount(agentURL)
	require.NoError(t, err)
	assert.Equal(t, "agent-token", agentAccount.AccessToken)
}

//nolint:paralleltest // IsolateCredentials changes process-wide environment variables.
func TestLogoutCommandAll(t *testing.T) {
	ptesting.IsolateCredentials(t)
	require.NoError(t, workspace.StoreCredentials(workspace.Credentials{
		Accounts: map[string]workspace.Account{
			"https://api.logout-command-all.example.com": {AccessToken: "default-token"},
			"https://api.other.example.com":              {AccessToken: "other-token"},
		},
	}))

	cmd := NewLogoutCmd(&pkgWorkspace.MockContext{})
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"--all"})

	err := cmd.Execute()
	require.NoError(t, err)
	assert.Contains(t, output.String(), "Logged out of everything")
	creds, err := workspace.GetStoredCredentials()
	require.NoError(t, err)
	assert.Empty(t, creds.Current)
	assert.Empty(t, creds.Accounts)
}

func TestLogoutCommandDeleteCredentialsKeyRequiresAll(t *testing.T) {
	t.Parallel()

	cmd := NewLogoutCmd(&pkgWorkspace.MockContext{})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"--delete-credentials-key"})

	err := cmd.Execute()
	assert.ErrorContains(t, err, "--delete-credentials-key requires --all")
}

//nolint:paralleltest // IsolateCredentials changes process-wide environment variables.
func TestLogoutCommandCloudURL(t *testing.T) {
	ptesting.IsolateCredentials(t)
	cloudURL := "https://api.logout-command.example.com"
	require.NoError(t, workspace.StoreCredentials(workspace.Credentials{
		Accounts: map[string]workspace.Account{
			cloudURL:                        {AccessToken: "default-token"},
			"https://api.other.example.com": {AccessToken: "other-token"},
		},
	}))

	cmd := NewLogoutCmd(&pkgWorkspace.MockContext{})
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"--cloud-url", cloudURL})

	err := cmd.Execute()
	require.NoError(t, err)
	assert.Contains(t, output.String(), "Logged out of "+cloudURL)
	creds, err := workspace.GetStoredCredentials()
	require.NoError(t, err)
	assert.NotContains(t, creds.Accounts, cloudURL)
	assert.Equal(t, "other-token", creds.Accounts["https://api.other.example.com"].AccessToken)
}

func TestLogoutCommandFallsBackToAgentCurrentCloud(t *testing.T) {
	agentDir := ptesting.IsolateCredentials(t).AgentDir
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	t.Setenv("CODEX_SANDBOX", "1")

	cloudURL := "https://api.logout-agent-current.example.com"
	err := workspace.StoreAgentAccount(cloudURL, workspace.Account{AccessToken: "agent-token"}, true)
	require.NoError(t, err)

	cmd := NewLogoutCmd(&pkgWorkspace.MockContext{
		GetStoredCredentialsF: func() (workspace.Credentials, error) {
			return workspace.Credentials{}, assert.AnError
		},
	})
	var output bytes.Buffer
	cmd.SetOut(&output)

	err = cmd.Execute()
	require.NoError(t, err)
	assert.Contains(t, output.String(), "Logged out of "+cloudURL)

	account, err := workspace.GetAgentAccount(cloudURL)
	require.NoError(t, err)
	assert.Empty(t, account.AccessToken)

	agentCredsFile := filepath.Join(agentDir, "credentials.json")
	contents, err := os.ReadFile(agentCredsFile)
	if !os.IsNotExist(err) {
		require.NoError(t, err)
		assert.NotContains(t, string(contents), cloudURL)
		assert.NotContains(t, string(contents), "agent-token")
	}
}

// revokeServer records the refresh tokens revoked through /api/oauth/revoke.
func revokeServer(t *testing.T) (*httptest.Server, func() []string) {
	var mu sync.Mutex
	var revoked []string
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		require.Equal(t, "/api/oauth/revoke", req.URL.Path)
		require.NoError(t, req.ParseForm())
		assert.Equal(t, "refresh_token", req.PostForm.Get("token_type_hint"))
		mu.Lock()
		defer mu.Unlock()
		revoked = append(revoked, req.PostForm.Get("token"))
	}))
	t.Cleanup(server.Close)
	return server, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), revoked...)
	}
}

//nolint:paralleltest // IsolateCredentials changes process-wide environment variables.
func TestLogoutCommandRevokesRefreshToken(t *testing.T) {
	ptesting.IsolateCredentials(t)
	server, revoked := revokeServer(t)
	require.NoError(t, workspace.StoreAccount(server.URL, workspace.Account{
		AccessToken: "access", RefreshToken: "refresh",
	}, true))

	cmd := NewLogoutCmd(&pkgWorkspace.MockContext{})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetArgs([]string{server.URL})
	require.NoError(t, cmd.Execute())

	assert.Equal(t, []string{"refresh"}, revoked())
	account, err := workspace.GetAccount(server.URL)
	require.NoError(t, err)
	assert.False(t, account.HasCredential())
}

//nolint:paralleltest // IsolateCredentials changes process-wide environment variables.
func TestLogoutCommandNeverRevokesAccessToken(t *testing.T) {
	ptesting.IsolateCredentials(t)
	server, revoked := revokeServer(t)
	require.NoError(t, workspace.StoreAccount(server.URL, workspace.Account{AccessToken: "pul-personal"}, true))

	cmd := NewLogoutCmd(&pkgWorkspace.MockContext{})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetArgs([]string{server.URL})
	require.NoError(t, cmd.Execute())

	assert.Empty(t, revoked())
}

//nolint:paralleltest // IsolateCredentials changes process-wide environment variables.
func TestLogoutCommandStillLogsOutWhenRevokeFails(t *testing.T) {
	ptesting.IsolateCredentials(t)
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	require.NoError(t, workspace.StoreAccount(server.URL, workspace.Account{RefreshToken: "refresh"}, true))

	cmd := NewLogoutCmd(&pkgWorkspace.MockContext{})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetArgs([]string{server.URL})
	require.NoError(t, cmd.Execute())

	account, err := workspace.GetAccount(server.URL)
	require.NoError(t, err)
	assert.False(t, account.HasCredential())
}

//nolint:paralleltest // IsolateCredentials changes process-wide environment variables.
func TestLogoutCommandAllRevokesRefreshTokens(t *testing.T) {
	ptesting.IsolateCredentials(t)
	server, revoked := revokeServer(t)
	other, otherRevoked := revokeServer(t)
	require.NoError(t, workspace.StoreCredentials(workspace.Credentials{
		Accounts: map[string]workspace.Account{
			server.URL: {AccessToken: "access", RefreshToken: "refresh"},
			other.URL:  {AccessToken: "pul-personal"},
			"file://~": {},
		},
	}))

	cmd := NewLogoutCmd(&pkgWorkspace.MockContext{})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetArgs([]string{"--all"})
	require.NoError(t, cmd.Execute())

	assert.Equal(t, []string{"refresh"}, revoked())
	assert.Empty(t, otherRevoked())
}

func TestDeleteAccountRevokesAgentRefreshToken(t *testing.T) {
	ptesting.IsolateCredentials(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	t.Setenv("CODEX_SANDBOX", "1")
	server, revoked := revokeServer(t)
	require.NoError(t, workspace.StoreAgentAccount(server.URL, workspace.Account{
		AccessToken: "agent-access", RefreshToken: "agent-refresh",
	}, true))

	require.NoError(t, deleteAccount(t.Context(), server.URL))

	assert.Equal(t, []string{"agent-refresh"}, revoked())
}
