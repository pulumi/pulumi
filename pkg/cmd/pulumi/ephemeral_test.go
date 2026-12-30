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

package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

// A command that fails must still show the claim link, or an account created by that command would be lost.
func TestFailedCommandShowsClaimLink(t *testing.T) {
	ptesting.IsolateCredentials(t)
	t.Setenv("PULUMI_SKIP_UPDATE_CHECK", "true")
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
	t.Setenv("CODEX_SANDBOX", "1")
	t.Chdir(t.TempDir())

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)
	t.Setenv("PULUMI_BACKEND_URL", server.URL)

	expiresAt := time.Now().Add(time.Hour)
	require.NoError(t, workspace.StoreAgentAccount(server.URL, workspace.Account{
		AccessToken:      "agent-token",
		Username:         "agent-user",
		LastValidatedAt:  time.Now(),
		TokenInformation: &workspace.TokenInformation{ExpiresAt: &expiresAt},
	}, true))
	const claimURL = "https://app.example.com/claim/abc123"
	require.NoError(t, workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL: claimURL, CloudURL: server.URL, ValidUntil: expiresAt,
	}))

	pulumiCmd, cleanup := NewPulumiCmd(nil)
	defer cleanup()
	var stdout, stderr bytes.Buffer
	pulumiCmd.SetOut(&stdout)
	pulumiCmd.SetErr(&stderr)
	pulumiCmd.SetArgs([]string{"stack", "output", "--stack", "agent-user/proj/missing"})

	err := pulumiCmd.Execute()
	require.ErrorContains(t, err, "no stack named")
	cmd.DisplayErrorMessage(pulumiCmd.Context(), err, &stderr)
	assert.Contains(t, stderr.String(), "CLAIM_URL="+claimURL)
}

// Cobra only runs the nearest PersistentPreRun, so a command with its own would silently ignore --ephemeral and the
// other global flags.
func TestOnlyRootCommandHasPersistentPreRun(t *testing.T) {
	t.Parallel()
	pulumiCmd, cleanup := NewPulumiCmd(nil)
	defer cleanup()

	var check func(*cobra.Command)
	check = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			assert.Nil(t, sub.PersistentPreRun, sub.CommandPath())
			assert.Nil(t, sub.PersistentPreRunE, sub.CommandPath())
			check(sub)
		}
	}
	check(pulumiCmd)
}
