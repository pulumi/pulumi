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
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/backend"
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

const (
	claimURL   = "https://app.example.com/claim/abc123"
	claimToken = "claim-token"
)

// agentWhoAmIServer fakes the service for whoami with shared agent credentials. Its signup endpoint
// counts calls and fails, so a test that signs up an account sees both.
type agentWhoAmIServer struct {
	*httptest.Server
	signupCalls atomic.Int32
	// claimStatus is the status the claim check answers with.
	claimStatus atomic.Int32
	// agentRejected makes the service reject the agent token.
	agentRejected atomic.Bool
}

func newAgentWhoAmIServer(t *testing.T) *agentWhoAmIServer {
	t.Helper()
	s := &agentWhoAmIServer{}
	s.claimStatus.Store(http.StatusNotFound)
	s.Server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		switch {
		case req.URL.Path == "/api/agents/signup":
			s.signupCalls.Add(1)
			rw.WriteHeader(http.StatusInternalServerError)
		case strings.HasPrefix(req.URL.Path, "/api/agents/signup/validate/"):
			rw.WriteHeader(int(s.claimStatus.Load()))
		case req.URL.Path == "/api/user":
			var login string
			switch req.Header.Get("Authorization") {
			case "token agent-token":
				if s.agentRejected.Load() {
					rw.WriteHeader(http.StatusUnauthorized)
					return
				}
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

// setupAgentWhoAmI isolates credentials and runs as a detected coding agent. Callers enable the agent
// fallback and automatic signup themselves.
func setupAgentWhoAmI(t *testing.T) *agentWhoAmIServer {
	t.Helper()
	ptesting.IsolateCredentials(t)
	t.Setenv("CODEX_SANDBOX", "1")
	server := newAgentWhoAmIServer(t)
	t.Setenv("PULUMI_BACKEND_URL", server.URL)
	return server
}

type agentAccountOption func(*workspace.Account)

func storeAgentAccount(t *testing.T, cloudURL string, opts ...agentAccountOption) {
	t.Helper()
	expiresAt := time.Now().Add(3 * 24 * time.Hour)
	account := workspace.Account{
		AccessToken:     "agent-token",
		Username:        "agent-0123",
		LastValidatedAt: time.Now(),
		TokenInformation: &workspace.TokenInformation{
			ExpiresAt: &expiresAt,
		},
	}
	for _, opt := range opts {
		opt(&account)
	}
	require.NoError(t, workspace.StoreAgentAccount(cloudURL, account, true))
}

func storeActiveClaim(t *testing.T, cloudURL string, validUntil time.Time) {
	t.Helper()
	require.NoError(t, workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:   claimURL,
		ValidUntil: validUntil,
		CloudURL:   cloudURL,
	}))
}

type whoAmIResult struct {
	stdout, stderr, diagnostics string
	err                         error
	// claimBlock is what the root command would print after whoami for its use of agent credentials.
	claimBlock string
}

func runWhoAmI(t *testing.T, lm cmdBackend.LoginManager, args ...string) whoAmIResult {
	t.Helper()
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

func runAgentWhoAmI(t *testing.T, args ...string) whoAmIResult {
	t.Helper()
	var diagnostics bytes.Buffer
	sink := diag.DefaultSink(&diagnostics, &diagnostics, diag.FormatOptions{Color: colors.Never})
	res := runWhoAmI(t, cmdBackend.NewLoginManager(sink, nil), args...)
	res.diagnostics = diagnostics.String()
	return res
}

func agentCredentialsFile(t *testing.T) (string, []byte, time.Time) {
	t.Helper()
	path := filepath.Join(os.Getenv("PULUMI_TEST_AGENT_PULUMI_DIR"), "credentials.json")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	info, err := os.Stat(path)
	require.NoError(t, err)
	return path, data, info.ModTime()
}

func TestWhoAmICmd_agentTemporaryAccount(t *testing.T) {
	server := setupAgentWhoAmI(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	t.Setenv("PULUMI_ENABLE_AUTOMATIC_AGENT_SIGNUP", "true")
	storeAgentAccount(t, server.URL)
	validUntil := time.Now().Add(6 * 24 * time.Hour)
	storeActiveClaim(t, server.URL, validUntil)

	res := runAgentWhoAmI(t)
	require.NoError(t, res.err)
	assert.Equal(t, "agent-0123\n", res.stdout)
	assert.Equal(t,
		"This is a temporary account. To keep its stacks, claim it within 2d23h59m, before its access expires: "+
			claimURL+"\n",
		res.stderr)
	assert.Empty(t, res.claimBlock)
	assert.Empty(t, res.diagnostics)

	res = runAgentWhoAmI(t, "--verbose")
	require.NoError(t, res.err)
	assert.Contains(t, res.stdout, "User: agent-0123\n")
	assert.Contains(t, res.stdout, "Access token source: shared agent credentials\n")
	assert.Contains(t, res.stdout, "Temporary account: yes, not yet claimed\n"+
		"Claim URL: "+claimURL+"\n"+
		"Access expires: in 2d23h59m\n"+
		"Claim URL expires: in 5d23h59m\n"+
		"Claiming locks the account's organization while its stacks move, so finish running work first.\n")
	assert.Empty(t, res.stderr)
	assert.Empty(t, res.claimBlock)

	for _, args := range [][]string{{"--json"}, {"--json", "--verbose"}} {
		res = runAgentWhoAmI(t, args...)
		require.NoError(t, res.err)
		assert.Empty(t, res.stderr)
		assert.Empty(t, res.claimBlock)
		var out map[string]any
		require.NoError(t, json.Unmarshal([]byte(res.stdout), &out), "stdout must be only JSON for %v", args)
		assert.Equal(t, "agent-0123", out["user"])
		assert.Equal(t, true, out["temporary"])
		assert.Equal(t, claimURL, out["claimUrl"])
		assert.Equal(t, validUntil.Format(time.RFC3339Nano), out["claimExpiresAt"])
	}
	assert.Equal(t, int32(0), server.signupCalls.Load())
}

func TestWhoAmICmd_agentTemporaryAccountClaimExpiresFirst(t *testing.T) {
	server := setupAgentWhoAmI(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	storeAgentAccount(t, server.URL)
	storeActiveClaim(t, server.URL, time.Now().Add(47*time.Hour))

	res := runAgentWhoAmI(t)
	require.NoError(t, res.err)
	assert.Equal(t,
		"This is a temporary account. To keep its stacks, claim it within 1d22h59m, before the link expires: "+
			claimURL+"\n",
		res.stderr)
}

func TestWhoAmICmd_agentTemporaryAccountWithoutClaim(t *testing.T) {
	unavailableAt := time.Now().Add(-time.Hour)
	cases := []struct {
		name        string
		claimStatus int
		claim       func(cloudURL string) *workspace.AgentClaim
	}{
		{"missing", 0, func(string) *workspace.AgentClaim { return nil }},
		{"expired", 0, func(cloudURL string) *workspace.AgentClaim {
			return &workspace.AgentClaim{ClaimURL: claimURL, ValidUntil: time.Now().Add(-time.Hour), CloudURL: cloudURL}
		}},
		{"unavailable", 0, func(cloudURL string) *workspace.AgentClaim {
			return &workspace.AgentClaim{
				ClaimURL: claimURL, ValidUntil: time.Now().Add(time.Hour), CloudURL: cloudURL,
				ClaimUnavailableAt: &unavailableAt,
			}
		}},
		{"unavailable, service agrees", http.StatusNotFound, func(cloudURL string) *workspace.AgentClaim {
			return &workspace.AgentClaim{
				ClaimURL: claimURL, ClaimToken: claimToken, ValidUntil: time.Now().Add(time.Hour), CloudURL: cloudURL,
				ClaimUnavailableAt: &unavailableAt,
			}
		}},
		{"unavailable, service check fails", http.StatusBadRequest, func(cloudURL string) *workspace.AgentClaim {
			return &workspace.AgentClaim{
				ClaimURL: claimURL, ClaimToken: claimToken, ValidUntil: time.Now().Add(time.Hour), CloudURL: cloudURL,
				ClaimUnavailableAt: &unavailableAt,
			}
		}},
		{"other backend", 0, func(string) *workspace.AgentClaim {
			return &workspace.AgentClaim{
				ClaimURL: claimURL, ValidUntil: time.Now().Add(time.Hour), CloudURL: "https://api.other.example.com",
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			server := setupAgentWhoAmI(t)
			t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
			if c.claimStatus != 0 {
				server.claimStatus.Store(int32(c.claimStatus))
			}
			storeAgentAccount(t, server.URL)
			if claim := c.claim(server.URL); claim != nil {
				require.NoError(t, workspace.StoreAgentClaim(*claim))
			}

			res := runAgentWhoAmI(t)
			require.NoError(t, res.err)
			assert.Equal(t, "agent-0123\n", res.stdout)
			assert.Equal(t, "This is a temporary account, and no claim link is available for it. "+
				"To use your own account, run `pulumi login`.\n", res.stderr)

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

func TestWhoAmICmd_agentClaimAvailableAgain(t *testing.T) {
	server := setupAgentWhoAmI(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	server.claimStatus.Store(http.StatusOK)
	storeAgentAccount(t, server.URL)
	unavailableAt := time.Now().Add(-time.Hour)
	require.NoError(t, workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL: claimURL, ClaimToken: claimToken, ValidUntil: time.Now().Add(time.Hour), CloudURL: server.URL,
		ClaimUnavailableAt: &unavailableAt,
	}))

	res := runAgentWhoAmI(t)
	require.NoError(t, res.err)
	assert.Contains(t, res.stderr, claimURL)

	claim, err := workspace.GetAgentClaim()
	require.NoError(t, err)
	assert.Nil(t, claim.ClaimUnavailableAt)
}

// The stored login is trusted for an hour, so without its own check whoami would go on offering a used link.
func TestWhoAmICmd_agentAccountClaimedSinceLastCommand(t *testing.T) {
	server := setupAgentWhoAmI(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	storeAgentAccount(t, server.URL)
	require.NoError(t, workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL: claimURL, ClaimToken: claimToken, ValidUntil: time.Now().Add(time.Hour), CloudURL: server.URL,
	}))

	server.claimStatus.Store(http.StatusBadRequest)
	res := runAgentWhoAmI(t)
	require.NoError(t, res.err)
	assert.Contains(t, res.stderr, claimURL, "a failed check says nothing about the claim")

	server.claimStatus.Store(http.StatusNotFound)
	res = runAgentWhoAmI(t)
	require.NoError(t, res.err)
	assert.NotContains(t, res.stderr, claimURL)
	assert.Contains(t, res.stderr, "To use your own account, run `pulumi login`.")
}

func TestWhoAmICmd_agentDoesNotRewriteUnchangedCredentials(t *testing.T) {
	server := setupAgentWhoAmI(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	storeAgentAccount(t, server.URL)
	storeActiveClaim(t, server.URL, time.Now().Add(time.Hour))
	path, before, modTime := agentCredentialsFile(t)
	old := modTime.Add(-time.Hour)
	require.NoError(t, os.Chtimes(path, old, old))

	res := runAgentWhoAmI(t)
	require.NoError(t, res.err)
	assert.Equal(t, "agent-0123\n", res.stdout)

	_, after, modTime := agentCredentialsFile(t)
	assert.Equal(t, string(before), string(after))
	assert.True(t, modTime.Equal(old), "credentials file was rewritten")
}

func TestWhoAmICmd_agentNotLoggedInDoesNotSignUp(t *testing.T) {
	server := setupAgentWhoAmI(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	t.Setenv("PULUMI_ENABLE_AUTOMATIC_AGENT_SIGNUP", "true")

	res := runAgentWhoAmI(t)
	require.ErrorIs(t, res.err, backenderr.LoginRequiredError{})
	assert.Empty(t, res.stdout)
	assert.Equal(t, int32(0), server.signupCalls.Load())

	agentAccount, err := workspace.GetAgentAccount(server.URL)
	require.NoError(t, err)
	assert.False(t, agentAccount.HasCredential())
}

func TestWhoAmICmd_agentTokenRejected(t *testing.T) {
	server := setupAgentWhoAmI(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	t.Setenv("PULUMI_ENABLE_AUTOMATIC_AGENT_SIGNUP", "true")
	server.agentRejected.Store(true)
	storeAgentAccount(t, server.URL, func(a *workspace.Account) {
		a.LastValidatedAt = time.Now().Add(-2 * time.Hour)
	})
	storeActiveClaim(t, server.URL, time.Now().Add(time.Hour))

	res := runAgentWhoAmI(t)
	require.ErrorIs(t, res.err, backenderr.LoginRequiredError{})
	require.ErrorIs(t, res.err, httpstate.ErrUnauthorized)
	assert.ErrorContains(t, res.err, "can no longer authenticate")
	assert.Empty(t, res.stdout)
	assert.Equal(t, int32(0), server.signupCalls.Load())
}

func TestWhoAmICmd_agentTokenExpiredWithActiveClaim(t *testing.T) {
	server := setupAgentWhoAmI(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	t.Setenv("PULUMI_ENABLE_AUTOMATIC_AGENT_SIGNUP", "true")
	storeAgentAccount(t, server.URL, func(a *workspace.Account) {
		expiredAt := time.Now().Add(-time.Hour)
		a.TokenInformation.ExpiresAt = &expiredAt
	})
	storeActiveClaim(t, server.URL, time.Now().Add(time.Hour))

	res := runAgentWhoAmI(t)
	require.ErrorIs(t, res.err, httpstate.ErrUnauthorized)
	assert.ErrorContains(t, res.err, "claim the account to regain access")
	assert.Empty(t, res.stdout)
	assert.Equal(t, int32(0), server.signupCalls.Load())
}

func TestWhoAmICmd_rejectedUserLoginIsNotReportedAsTemporary(t *testing.T) {
	server := setupAgentWhoAmI(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	storeAgentAccount(t, server.URL)
	storeActiveClaim(t, server.URL, time.Now().Add(time.Hour))
	require.NoError(t, workspace.StoreAccount(server.URL, workspace.Account{
		AccessToken: "revoked-user-token", Username: "real-user", LastValidatedAt: time.Now().Add(-2 * time.Hour),
	}, true))

	for _, args := range [][]string{nil, {"--verbose"}, {"--json"}} {
		res := runAgentWhoAmI(t, args...)
		require.ErrorIs(t, res.err, backenderr.LoginRequiredError{}, "args %v", args)
		assert.Empty(t, res.stdout)
		assert.Empty(t, res.stderr)
	}
}

func TestWhoAmICmd_userLoginWinsOverAgentCredentials(t *testing.T) {
	server := setupAgentWhoAmI(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	storeAgentAccount(t, server.URL)
	storeActiveClaim(t, server.URL, time.Now().Add(time.Hour))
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
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	t.Setenv("CODEX_SANDBOX", "")
	storeAgentAccount(t, server.URL)
	storeActiveClaim(t, server.URL, time.Now().Add(time.Hour))

	res := runAgentWhoAmI(t)
	require.ErrorIs(t, res.err, backenderr.LoginRequiredError{})
	assert.Empty(t, res.stdout)
	assert.Empty(t, res.stderr)
}

func TestWhoAmICmd_agentCredentialsIgnoredWithoutFallback(t *testing.T) {
	// PULUMI_HOME is set and the agent fallback is not re-enabled.
	server := setupAgentWhoAmI(t)
	t.Setenv("PULUMI_ENABLE_AUTOMATIC_AGENT_SIGNUP", "true")
	storeAgentAccount(t, server.URL)
	storeActiveClaim(t, server.URL, time.Now().Add(time.Hour))

	res := runAgentWhoAmI(t)
	require.ErrorIs(t, res.err, backenderr.LoginRequiredError{})
	assert.Empty(t, res.stdout)
	assert.Empty(t, res.stderr)
	assert.Empty(t, res.diagnostics)
	assert.Equal(t, int32(0), server.signupCalls.Load())
}

func TestWhoAmICmd_agentFailureLeavesClaimBlock(t *testing.T) {
	ptesting.IsolateCredentials(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	t.Setenv("CODEX_SANDBOX", "1")
	const cloudURL = "https://api.example.com"
	storeAgentAccount(t, cloudURL)
	storeActiveClaim(t, cloudURL, time.Now().Add(time.Hour))

	be := &httpstate.MockHTTPBackend{
		MockBackend: backend.MockBackend{
			CurrentUserF: func() (string, []string, *workspace.TokenInformation, error) {
				return "", nil, nil, errors.New("service unavailable")
			},
		},
		FCloudURL: func() string { return cloudURL },
	}
	lm := &cmdBackend.MockLoginManager{
		CurrentF: func(
			ctx context.Context, _ pkgWorkspace.Context, _ diag.Sink, _ string, _ *workspace.Project, _ bool,
		) (backend.Backend, error) {
			httpstate.MarkAgentCredentialsUsed(ctx, cloudURL)
			return be, nil
		},
	}

	res := runWhoAmI(t, lm)
	require.ErrorContains(t, res.err, "service unavailable")
	assert.Contains(t, res.claimBlock, "CLAIM_URL="+claimURL)
}
