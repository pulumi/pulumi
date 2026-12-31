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

package httpstate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

// ephemeralServer fakes signup and /api/user, which accepts "agent-token" and "user-token". It counts signup calls,
// and refuses them with refuseStatus if that isn't 0.
func ephemeralServer(t *testing.T, refuseStatus int) (string, *atomic.Int32) {
	t.Helper()
	var signupCalls atomic.Int32
	validUntil := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		var body any
		switch req.URL.Path {
		case "/api/agents/signup":
			signupCalls.Add(1)
			switch {
			case refuseStatus != 0:
				rw.WriteHeader(refuseStatus)
				body = apitype.ErrorResponse{Code: refuseStatus, Message: "unavailable"}
			case req.Method == http.MethodGet:
				body = client.AgentSignupChallenge{ChallengeID: "challenge-1", ChallengeData: "v1:abcdef:8"}
			default:
				body = client.AgentSignupResponse{
					AccessToken: "agent-token", AccessTokenValidUntil: validUntil,
					ClaimToken: "claim-token", ClaimTokenValidUntil: validUntil,
				}
			}
		case "/api/user":
			switch req.Header.Get("Authorization") {
			case "token agent-token":
				body = map[string]any{"githubLogin": "agent-user"}
			case "token user-token":
				body = map[string]any{"githubLogin": "real-user"}
			default:
				rw.WriteHeader(http.StatusUnauthorized)
				return
			}
		default:
			rw.WriteHeader(http.StatusNotFound)
			return
		}
		require.NoError(t, json.NewEncoder(rw).Encode(body))
	}))
	t.Cleanup(server.Close)
	return server.URL, &signupCalls
}

// setupEphemeral runs the test as a non-interactive coding agent that may use shared agent credentials.
func setupEphemeral(t *testing.T) {
	t.Helper()
	ptesting.IsolateCredentials(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	t.Setenv("CODEX_SANDBOX", "1")
	t.Setenv(client.ConsoleDomainEnvVar, "app.example.com")
	disableInteractive := cmdutil.DisableInteractive
	cmdutil.DisableInteractive = true
	t.Cleanup(func() { cmdutil.DisableInteractive = disableInteractive })
}

func loginForCommand(ctx context.Context, cloudURL string) (*workspace.Account, error) {
	return NewLoginManager().Login(ctx, cloudURL, false, "pulumi", "Pulumi stacks", nil, true, display.Options{})
}

//nolint:paralleltest // isolates credentials with t.Setenv
func TestEphemeralCreatesAccountOnceAndLaterCommandsReuseIt(t *testing.T) {
	setupEphemeral(t)
	cloudURL, signupCalls := ephemeralServer(t, 0)

	account, err := loginForCommand(ContextWithEphemeralAccount(t.Context()), cloudURL)
	require.NoError(t, err)
	assert.Equal(t, "agent-user", account.Username)
	assert.EqualValues(t, 2, signupCalls.Load(), "one challenge and one signup")

	claim, err := workspace.GetAgentClaim()
	require.NoError(t, err)
	assert.Equal(t, "http://app.example.com/claim/claim-token", claim.ClaimURL)

	for _, ctx := range []context.Context{t.Context(), ContextWithEphemeralAccount(t.Context())} {
		account, err = loginForCommand(ctx, cloudURL)
		require.NoError(t, err)
		assert.Equal(t, "agent-user", account.Username)
	}
	assert.EqualValues(t, 2, signupCalls.Load())
}

//nolint:paralleltest // isolates credentials with t.Setenv
func TestEphemeralParallelCommandsShareOneAccount(t *testing.T) {
	setupEphemeral(t)
	cloudURL, signupCalls := ephemeralServer(t, 0)
	ctx := ContextWithEphemeralAccount(t.Context())

	var commands sync.WaitGroup
	var errs [5]error
	for i := range errs {
		commands.Go(func() {
			_, errs[i] = loginForCommand(ctx, cloudURL)
		})
	}
	commands.Wait()
	require.NoError(t, errors.Join(errs[:]...))
	assert.EqualValues(t, 2, signupCalls.Load(), "one challenge and one signup")
}

//nolint:paralleltest // isolates credentials with t.Setenv
func TestEphemeralRefusedByService(t *testing.T) {
	// Self-hosted versions from before temporary accounts existed answer 404.
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound} {
		setupEphemeral(t)
		cloudURL, _ := ephemeralServer(t, status)

		_, err := loginForCommand(ContextWithEphemeralAccount(t.Context()), cloudURL)
		assert.Equal(t, backenderr.EphemeralAccountUnavailableError{CloudURL: cloudURL}, err)
		assert.True(t, backenderr.IsAuthError(err))

		account, err := workspace.GetAgentAccount(cloudURL)
		require.NoError(t, err)
		assert.False(t, account.HasCredential())
	}
}

func TestEphemeralNeedsCodingAgentAndDefaultCredentialsPath(t *testing.T) {
	for name, tc := range map[string]struct{ envVar, wantErr string }{
		"no agent":        {"CODEX_SANDBOX", "--ephemeral only works when a coding agent runs the command"},
		"PULUMI_HOME set": {"PULUMI_TEST_ALLOW_AGENT_FALLBACK", "--ephemeral can't be used when PULUMI_HOME"},
	} {
		t.Run(name, func(t *testing.T) {
			setupEphemeral(t)
			t.Setenv(tc.envVar, "")
			cloudURL, signupCalls := ephemeralServer(t, 0)

			_, err := loginForCommand(ContextWithEphemeralAccount(t.Context()), cloudURL)
			assert.ErrorContains(t, err, tc.wantErr)
			assert.Zero(t, signupCalls.Load())
		})
	}
}

//nolint:paralleltest // isolates credentials with t.Setenv
func TestEphemeralWithStoredUserLogin(t *testing.T) {
	setupEphemeral(t)
	cloudURL, signupCalls := ephemeralServer(t, 0)
	ctx := ContextWithEphemeralAccount(t.Context())

	require.NoError(t, workspace.StoreAccount(cloudURL, workspace.Account{AccessToken: "user-token"}, true))
	account, err := loginForCommand(ctx, cloudURL)
	require.NoError(t, err)
	assert.Equal(t, "real-user", account.Username)

	require.NoError(t, workspace.StoreAccount(cloudURL, workspace.Account{AccessToken: "revoked-token"}, true))
	_, err = loginForCommand(ctx, cloudURL)
	assert.ErrorIs(t, err, backenderr.LoginRequiredError{})
	assert.ErrorContains(t, err, "expired or been revoked")

	assert.Zero(t, signupCalls.Load())
}

func TestLoginRequiredSuggestsEphemeralOnlyWhenUsable(t *testing.T) {
	setupEphemeral(t)
	const cloudURL = "https://api.example.com"
	assert.ErrorContains(t, LoginRequired(cloudURL), "--ephemeral")

	require.NoError(t, workspace.StoreAccount(cloudURL, workspace.Account{AccessToken: "revoked-token"}, true))
	assert.NotContains(t, LoginRequired(cloudURL).Error(), "--ephemeral")
	require.NoError(t, workspace.DeleteAccount(cloudURL))

	t.Setenv("CODEX_SANDBOX", "")
	assert.NotContains(t, LoginRequired(cloudURL).Error(), "--ephemeral")
}
