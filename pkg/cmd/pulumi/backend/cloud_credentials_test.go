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

package backend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPluginCloudCredentialEnv(t *testing.T) {
	const cloudURL = "https://api.example.com"
	for _, test := range []struct {
		name, backendURL, envToken, storedToken, wantToken string
		agent                                              bool
	}{
		{
			name:        "environment precedes stored",
			backendURL:  cloudURL,
			envToken:    "env-token",
			storedToken: "stored-token",
			wantToken:   "env-token",
		},
		{name: "stored", backendURL: cloudURL, storedToken: "stored-token", wantToken: "stored-token"},
		{name: "agent", backendURL: cloudURL, storedToken: "agent-token", wantToken: "agent-token", agent: true},
		{name: "DIY", backendURL: "file:///tmp/state", envToken: "env-token"},
		{name: "logged out", backendURL: cloudURL},
	} {
		t.Run(test.name, func(t *testing.T) {
			ptesting.IsolateCredentials(t)
			t.Setenv("PULUMI_ACCESS_TOKEN", test.envToken)
			if test.storedToken != "" {
				account := workspace.Account{AccessToken: test.storedToken}
				if test.agent {
					t.Setenv("CODEX_SANDBOX", "1")
					t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
					require.NoError(t, workspace.StoreAgentAccount(test.backendURL, account, true))
				} else {
					require.NoError(t, workspace.StoreAccount(test.backendURL, account, false))
				}
			}
			project := &workspace.Project{Backend: &workspace.ProjectBackend{URL: test.backendURL}}
			if test.agent {
				project = nil // Select the backend from agent credentials as well as its token.
			}
			lm := &MockLoginManager{}
			credentials, err := PluginCloudCredentialEnv(t.Context(), &pkgWorkspace.MockContext{}, lm, project)
			require.NoError(t, err)
			if test.wantToken == "" {
				assert.Nil(t, credentials)
			} else {
				assert.Equal(t, map[string]string{
					"PULUMI_API": test.backendURL, "PULUMI_ACCESS_TOKEN": test.wantToken,
				}, credentials)
			}
		})
	}
}

//nolint:paralleltest // IsolateCredentials changes process-wide environment variables.
func TestPluginCloudCredentialEnvRefreshesToken(t *testing.T) {
	ptesting.IsolateCredentials(t)
	var grants atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		require.Equal(t, "/api/oauth/token", req.URL.Path)
		grants.Add(1)
		require.NoError(t, req.ParseForm())
		assert.Equal(t, "stored-refresh", req.PostForm.Get("refresh_token"))
		require.NoError(t, json.NewEncoder(rw).Encode(apitype.TokenExchangeGrantResponse{
			AccessToken: fmt.Sprintf("fresh-access-%d", grants.Load()), ExpiresIn: 3600,
		}))
	}))
	t.Cleanup(server.Close)

	later := time.Now().Add(50 * time.Minute)
	require.NoError(t, workspace.StoreAccount(server.URL, workspace.Account{
		AccessToken:      "valid-access",
		RefreshToken:     "stored-refresh",
		TokenInformation: &workspace.TokenInformation{ExpiresAt: &later},
	}, true))

	credentials := pulumiCloudCredentialEnv(t.Context(), env.NewEnv(env.MapStore{}), server.URL)
	assert.Equal(t, map[string]string{
		"PULUMI_API": server.URL, "PULUMI_ACCESS_TOKEN": "fresh-access-1",
	}, credentials)
	assert.Equal(t, int32(1), grants.Load())

	stored, err := workspace.GetAccount(server.URL)
	require.NoError(t, err)
	assert.Equal(t, "fresh-access-1", stored.AccessToken, "the refreshed token is persisted")

	credentials = pulumiCloudCredentialEnv(t.Context(), env.NewEnv(env.MapStore{}), server.URL)
	assert.Equal(t, "fresh-access-2", credentials["PULUMI_ACCESS_TOKEN"], "plugins always get a newly refreshed token")
	assert.Equal(t, int32(2), grants.Load())
}
