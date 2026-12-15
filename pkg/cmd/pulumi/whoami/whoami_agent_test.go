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

package whoami

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/agentauth"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

const claimURL = "https://app.example.com/claim/abc123"

// agentWhoAmIServer fakes the service for whoami with shared agent credentials. Its signup endpoint
// counts calls and fails, so a test that signs up an account sees both.
type agentWhoAmIServer struct {
	*httptest.Server
	signupCalls int
}

func newAgentWhoAmIServer(t *testing.T) *agentWhoAmIServer {
	t.Helper()
	s := &agentWhoAmIServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/agents/signup":
			s.signupCalls++
			rw.WriteHeader(http.StatusInternalServerError)
		case "/api/user":
			var login string
			switch req.Header.Get("Authorization") {
			case "token agent-token":
				login = "agent-0123"
			case "token user-token":
				login = "real-user"
			default:
				rw.WriteHeader(http.StatusUnauthorized)
				return
			}
			err := json.NewEncoder(rw).Encode(map[string]any{
				"githubLogin":   login,
				"organizations": []map[string]string{{"githubLogin": login}},
			})
			require.NoError(t, err)
		default:
			rw.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// setupAgentWhoAmI isolates credentials and runs as a detected coding agent. Callers enable automatic
// signup themselves.
func setupAgentWhoAmI(t *testing.T) *agentWhoAmIServer {
	t.Helper()
	ptesting.IsolateCredentials(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	t.Setenv("CODEX_SANDBOX", "1")
	server := newAgentWhoAmIServer(t)
	t.Setenv("PULUMI_BACKEND_URL", server.URL)
	return server
}

func storeAgentAccount(t *testing.T, cloudURL string) {
	t.Helper()
	expiresAt := time.Now().Add(3 * 24 * time.Hour)
	err := workspace.StoreAgentAccount(cloudURL, workspace.Account{
		AccessToken:     "agent-token",
		Username:        "agent-0123",
		LastValidatedAt: time.Now(),
		TokenInformation: &workspace.TokenInformation{
			ExpiresAt: &expiresAt,
		},
	}, true)
	require.NoError(t, err)
}

type whoAmIResult struct {
	stdout, stderr string
	err            error
	// claimBlock is what the root command would print after whoami for its use of agent credentials.
	claimBlock string
}

func runAgentWhoAmI(t *testing.T, args ...string) whoAmIResult {
	t.Helper()
	sink := diag.DefaultSink(io.Discard, io.Discard, diag.FormatOptions{Color: colors.Never})
	lm := cmdBackend.NewLoginManager(sink, nil)

	ctx := httpstate.ContextWithAgentCredentialUse(t.Context())
	var stdout, stderr bytes.Buffer
	cmd := NewWhoAmICmd(&pkgWorkspace.MockContext{}, lm)
	cmd.SetArgs(args)
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	err := cmd.ExecuteContext(ctx)

	var claimBlock bytes.Buffer
	agentauth.MaybePrintClaimWarning(ctx, &claimBlock)
	return whoAmIResult{stdout: stdout.String(), stderr: stderr.String(), err: err, claimBlock: claimBlock.String()}
}

func TestWhoAmICmd_agentTemporaryAccount(t *testing.T) {
	server := setupAgentWhoAmI(t)
	t.Setenv("PULUMI_ENABLE_AUTOMATIC_AGENT_SIGNUP", "true")
	storeAgentAccount(t, server.URL)
	validUntil := time.Now().Add(6*24*time.Hour + time.Hour)
	require.NoError(t, workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:   claimURL,
		ValidUntil: validUntil,
		CloudURL:   server.URL,
	}))

	res := runAgentWhoAmI(t)
	require.NoError(t, res.err)
	assert.Equal(t, "agent-0123\n", res.stdout)
	assert.Equal(t,
		"Temporary account, not yet claimed. Share this link with the person you're working with "+
			"so they can keep its stacks: "+claimURL+" (expires in 6 days)\n",
		res.stderr)
	assert.Empty(t, res.claimBlock)
	assert.Equal(t, 0, server.signupCalls)

	res = runAgentWhoAmI(t, "--verbose")
	require.NoError(t, res.err)
	assert.Contains(t, res.stdout, "User: agent-0123\n")
	assert.Contains(t, res.stdout, "Access token source: shared agent credentials\n")
	assert.Contains(t, res.stdout, "Temporary account, not yet claimed.")
	assert.Contains(t, res.stdout, claimURL+" (expires in 6 days)\n")
	assert.Empty(t, res.stderr)
	assert.Empty(t, res.claimBlock)

	res = runAgentWhoAmI(t, "--json")
	require.NoError(t, res.err)
	assert.Empty(t, res.stderr)
	assert.Empty(t, res.claimBlock)
	var out map[string]any
	require.NoError(t, json.Unmarshal([]byte(res.stdout), &out))
	assert.Equal(t, "agent-0123", out["user"])
	assert.Equal(t, true, out["temporary"])
	assert.Equal(t, claimURL, out["claimUrl"])
	assert.Equal(t, validUntil.Format(time.RFC3339Nano), out["claimExpiresAt"])
	assert.Equal(t, 0, server.signupCalls)
}

func TestWhoAmICmd_agentTemporaryAccountWithoutClaim(t *testing.T) {
	cases := []struct {
		name  string
		claim func(cloudURL string) *workspace.AgentClaim
	}{
		{"missing", func(string) *workspace.AgentClaim { return nil }},
		{"expired", func(cloudURL string) *workspace.AgentClaim {
			return &workspace.AgentClaim{ClaimURL: claimURL, ValidUntil: time.Now().Add(-time.Hour), CloudURL: cloudURL}
		}},
		{"unavailable", func(cloudURL string) *workspace.AgentClaim {
			unavailableAt := time.Now().Add(-time.Hour)
			return &workspace.AgentClaim{
				ClaimURL: claimURL, ValidUntil: time.Now().Add(time.Hour), CloudURL: cloudURL,
				ClaimUnavailableAt: &unavailableAt,
			}
		}},
		{"other backend", func(string) *workspace.AgentClaim {
			return &workspace.AgentClaim{
				ClaimURL: claimURL, ValidUntil: time.Now().Add(time.Hour), CloudURL: "https://api.other.example.com",
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			server := setupAgentWhoAmI(t)
			t.Setenv("PULUMI_ENABLE_AUTOMATIC_AGENT_SIGNUP", "true")
			storeAgentAccount(t, server.URL)
			if claim := c.claim(server.URL); claim != nil {
				require.NoError(t, workspace.StoreAgentClaim(*claim))
			}

			res := runAgentWhoAmI(t)
			require.NoError(t, res.err)
			assert.Equal(t, "agent-0123\n", res.stdout)
			assert.Equal(t, "Temporary account. No claim link is available for it.\n", res.stderr)

			res = runAgentWhoAmI(t, "--json")
			require.NoError(t, res.err)
			var out map[string]any
			require.NoError(t, json.Unmarshal([]byte(res.stdout), &out))
			assert.Equal(t, true, out["temporary"])
			assert.NotContains(t, out, "claimUrl")
			assert.NotContains(t, out, "claimExpiresAt")
		})
	}
}

func TestWhoAmICmd_agentNotLoggedInDoesNotSignUp(t *testing.T) {
	server := setupAgentWhoAmI(t)
	t.Setenv("PULUMI_ENABLE_AUTOMATIC_AGENT_SIGNUP", "true")

	res := runAgentWhoAmI(t)
	require.ErrorIs(t, res.err, backenderr.LoginRequiredError{})
	assert.Empty(t, res.stdout)
	assert.Equal(t, 0, server.signupCalls)

	agentAccount, err := workspace.GetAgentAccount(server.URL)
	require.NoError(t, err)
	assert.False(t, agentAccount.HasCredential())
}

func TestWhoAmICmd_userLoginWinsOverAgentCredentials(t *testing.T) {
	server := setupAgentWhoAmI(t)
	t.Setenv("PULUMI_ENABLE_AUTOMATIC_AGENT_SIGNUP", "true")
	storeAgentAccount(t, server.URL)
	require.NoError(t, workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL: claimURL, ValidUntil: time.Now().Add(time.Hour), CloudURL: server.URL,
	}))
	require.NoError(t, workspace.StoreAccount(server.URL, workspace.Account{
		AccessToken: "user-token", Username: "real-user", LastValidatedAt: time.Now(),
	}, true))

	res := runAgentWhoAmI(t)
	require.NoError(t, res.err)
	assert.Equal(t, "real-user\n", res.stdout)
	assert.Empty(t, res.stderr)

	res = runAgentWhoAmI(t, "--json")
	require.NoError(t, res.err)
	assert.NotContains(t, res.stdout, "temporary")
	assert.NotContains(t, res.stdout, "claim")
}

func TestWhoAmICmd_agentCredentialsIgnoredWithoutAgent(t *testing.T) {
	server := setupAgentWhoAmI(t)
	t.Setenv("PULUMI_ENABLE_AUTOMATIC_AGENT_SIGNUP", "true")
	t.Setenv("CODEX_SANDBOX", "")
	storeAgentAccount(t, server.URL)
	require.NoError(t, workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL: claimURL, ValidUntil: time.Now().Add(time.Hour), CloudURL: server.URL,
	}))

	res := runAgentWhoAmI(t)
	require.ErrorIs(t, res.err, backenderr.LoginRequiredError{})
	assert.Empty(t, res.stdout)
	assert.Empty(t, res.stderr)
	assert.Equal(t, 0, server.signupCalls)
}
