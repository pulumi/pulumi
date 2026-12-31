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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/securestore"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

// setupEphemeralLogin runs the test as a coding agent, with a fake Pulumi Cloud as the default one. It returns the
// cloud's URL and the number of signup calls it got.
func setupEphemeralLogin(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	ptesting.IsolateCredentials(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	t.Setenv("CODEX_SANDBOX", "1")
	t.Setenv(client.ConsoleDomainEnvVar, "app.example.com")
	t.Chdir(t.TempDir())

	var signupCalls atomic.Int32
	validUntil := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		var body any
		switch {
		case req.URL.Path == "/api/agents/signup" && req.Method == http.MethodGet:
			signupCalls.Add(1)
			body = client.AgentSignupChallenge{ChallengeID: "challenge-1", ChallengeData: "v1:abcdef:8"}
		case req.URL.Path == "/api/agents/signup":
			signupCalls.Add(1)
			body = client.AgentSignupResponse{
				AccessToken: "agent-token", AccessTokenValidUntil: validUntil,
				ClaimToken: "claim-token", ClaimTokenValidUntil: validUntil,
			}
		case req.URL.Path == "/api/user" && req.Header.Get("Authorization") == "token agent-token":
			body = map[string]any{"githubLogin": "agent-user"}
		case req.URL.Path == "/api/user" && req.Header.Get("Authorization") == "token user-token":
			body = map[string]any{"githubLogin": "real-user"}
		default:
			rw.WriteHeader(http.StatusNotFound)
			return
		}
		require.NoError(t, json.NewEncoder(rw).Encode(body))
	}))
	t.Cleanup(server.Close)
	t.Setenv("PULUMI_API", server.URL)
	return server.URL, &signupCalls
}

func runLogin(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	cmd := NewLoginCmd(pkgWorkspace.Instance, backend.NewLoginManager(cmdutil.Diag(), nil), env.Global())
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(httpstate.ContextWithAgentCredentialUse(t.Context()))
	return stdout.String(), stderr.String(), err
}

//nolint:paralleltest // isolates credentials with t.Setenv
func TestLoginEphemeral(t *testing.T) {
	cloudURL, _ := setupEphemeralLogin(t)

	stdout, stderr, err := runLogin(t, "--ephemeral")
	require.NoError(t, err)
	assert.Contains(t, stdout, "as agent-user")
	assert.NotContains(t, stderr, "no temporary account was created")

	account, err := workspace.GetAgentAccount(cloudURL)
	require.NoError(t, err)
	assert.Equal(t, "agent-token", account.AccessToken)
	userCreds, err := workspace.GetStoredCredentials()
	require.NoError(t, err)
	assert.Empty(t, userCreds.Accounts)
}

//nolint:paralleltest // isolates credentials with t.Setenv
func TestLoginEphemeralWhenUserIsLoggedIn(t *testing.T) {
	cloudURL, signupCalls := setupEphemeralLogin(t)
	require.NoError(t, workspace.StoreAccount(cloudURL, workspace.Account{AccessToken: "user-token"}, true))

	stdout, stderr, err := runLogin(t, "--ephemeral")
	require.NoError(t, err)
	assert.Contains(t, stdout, "as real-user")
	assert.Contains(t, stderr, "no temporary account was created")
	assert.Zero(t, signupCalls.Load())
}

// Later commands must use the backend that the account was created on, or its work would never go there.
func TestLoginEphemeralRefusesBackendLaterCommandsWouldNotUse(t *testing.T) {
	for name, tc := range map[string]struct {
		current, envURL, projectURL string
		args                        []string
		wantErr                     string
	}{
		"current is local": {current: "file://~", wantErr: "the current backend is file://~; if your user agrees"},
		"current is bucket": {
			current: "s3://b", args: []string{"https://c.example.com"}, wantErr: "the current backend is s3://b",
		},
		"env is local":      {envURL: "file://~", wantErr: "not for the backend file://~"},
		"argument is local": {args: []string{"file://~"}, wantErr: "not for the backend file://~"},
		"argument is not the default": {
			args: []string{"https://c.example.com"}, wantErr: "set PULUMI_BACKEND_URL=https://c.example.com",
		},
		"project uses another": {
			projectURL: "https://p.example.com", args: []string{"https://c.example.com"},
			wantErr: "later commands would use https://p.example.com",
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, signupCalls := setupEphemeralLogin(t)
			t.Setenv("PULUMI_BACKEND_URL", tc.envURL)
			if tc.current != "" {
				require.NoError(t, workspace.StoreAccount(tc.current, workspace.Account{}, true))
			}
			if tc.projectURL != "" {
				project := "name: p\nruntime: yaml\nbackend:\n  url: " + tc.projectURL + "\n"
				require.NoError(t, os.WriteFile("Pulumi.yaml", []byte(project), 0o600))
			}

			_, _, err := runLogin(t, append(tc.args, "--ephemeral")...)
			assert.ErrorContains(t, err, tc.wantErr)
			assert.Zero(t, signupCalls.Load())
		})
	}
}

//nolint:paralleltest // isolates credentials with t.Setenv
func TestLoginEphemeralWithoutReadableUserCredentials(t *testing.T) {
	cloudURL, _ := setupEphemeralLogin(t)
	// A directory in place of the file fails to read on every platform.
	require.NoError(t, os.MkdirAll(filepath.Join(os.Getenv("PULUMI_HOME"), "credentials.json"), 0o700))

	_, _, err := runLogin(t, "--ephemeral")
	require.NoError(t, err)
	account, err := workspace.GetAgentAccount(cloudURL)
	require.NoError(t, err)
	assert.True(t, account.HasCredential())
}

// Plain `pulumi login` replaces credentials it can't decrypt. A temporary account must not cost the user theirs.
//
//nolint:paralleltest // isolates credentials with t.Setenv
func TestLoginEphemeralKeepsUndecryptableUserCredentials(t *testing.T) {
	_, signupCalls := setupEphemeralLogin(t)
	envelope, err := securestore.Seal(make([]byte, 32), securestore.Backend("not-a-real-backend"), []byte("{}"))
	require.NoError(t, err)
	path := filepath.Join(os.Getenv("PULUMI_HOME"), "credentials.json")
	require.NoError(t, os.WriteFile(path, envelope, 0o600))

	_, _, err = runLogin(t, "--ephemeral")
	assert.True(t, workspace.IsUndecryptableCredentials(err))
	assert.Zero(t, signupCalls.Load())
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, envelope, after)
}
