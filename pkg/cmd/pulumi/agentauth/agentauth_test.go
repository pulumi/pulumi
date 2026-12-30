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

package agentauth

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/agentdetect"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

//nolint:paralleltest // mutates env vars
func TestMaybePrintClaimWarningSkipsOutsideAgentMode(t *testing.T) {
	clearAgentEnv(t)

	var output bytes.Buffer
	MaybePrintClaimWarning(t.Context(), &output)
	assert.Empty(t, output.String())
}

//nolint:paralleltest // mutates env vars
func TestAuthRequiredMessageSkipsOutsideAgentMode(t *testing.T) {
	clearAgentEnv(t)

	assert.Empty(t, AuthRequiredMessage(t.Context(), time.Now()))
}

func TestMaybePrintClaimWarningSkipsMissingClaim(t *testing.T) {
	t.Setenv("CODEX_SANDBOX", "1")
	t.Setenv("PULUMI_TEST_AGENT_PULUMI_DIR", t.TempDir())

	var output bytes.Buffer
	MaybePrintClaimWarning(t.Context(), &output)
	assert.Empty(t, output.String())
}

func TestAuthRequiredMessageSkipsMissingClaim(t *testing.T) {
	t.Setenv("CODEX_SANDBOX", "1")
	t.Setenv("PULUMI_TEST_AGENT_PULUMI_DIR", t.TempDir())

	assert.Empty(t, AuthRequiredMessage(t.Context(), time.Now()))
}

func TestMaybePrintClaimWarningSkipsDeletedExpiredAgentCredentials(t *testing.T) {
	t.Setenv("CODEX_SANDBOX", "1")
	t.Setenv("PULUMI_TEST_AGENT_PULUMI_DIR", t.TempDir())
	now := time.Now()
	expiredAt := now.Add(-time.Minute)
	cloudURL := "https://api.expired-agent-warning.example.com"
	err := workspace.StoreAgentAccount(cloudURL, workspace.Account{
		AccessToken: "agent-token",
		TokenInformation: &workspace.TokenInformation{
			ExpiresAt: &expiredAt,
		},
	}, true)
	require.NoError(t, err)
	err = workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:   "https://app.pulumi.com/claim/expired-agent-warning",
		ClaimToken: "expired-agent-warning",
		CloudURL:   cloudURL,
		ValidUntil: expiredAt,
	})
	require.NoError(t, err)
	ctx := httpstate.ContextWithAgentCredentialUse(t.Context())
	httpstate.MarkAgentCredentialsUsed(ctx, cloudURL)

	var output bytes.Buffer
	MaybePrintClaimWarning(ctx, &output)
	assert.Empty(t, output.String())
}

func TestMaybePrintClaimWarningSkipsUnreadableAgentAccount(t *testing.T) {
	t.Setenv("CODEX_SANDBOX", "1")
	agentDir := t.TempDir()
	t.Setenv("PULUMI_TEST_AGENT_PULUMI_DIR", agentDir)
	cloudURL := "https://api.unreadable-agent-warning.example.com"
	err := workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:   "https://app.pulumi.com/claim/unreadable-agent-warning",
		ClaimToken: "unreadable-agent-warning",
		CloudURL:   cloudURL,
		ValidUntil: time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	ctx := httpstate.ContextWithAgentCredentialUse(t.Context())
	httpstate.MarkAgentCredentialsUsed(ctx, cloudURL)
	require.NoError(t, os.WriteFile(filepath.Join(agentDir, "credentials.json"), []byte("{"), 0o600))

	var output bytes.Buffer
	MaybePrintClaimWarning(ctx, &output)
	assert.Empty(t, output.String())
}

func TestMaybePrintClaimWarningRequiresAgentCredentialsUsed(t *testing.T) {
	oldAgentCreds, err := workspace.GetAgentStoredCredentials()
	require.NoError(t, err)
	oldAgentClaim, err := workspace.GetAgentClaim()
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, workspace.DeleteAgentCredentials())
		require.NoError(t, workspace.StoreAgentCredentials(oldAgentCreds))
		if oldAgentClaim.ClaimURL != "" {
			require.NoError(t, workspace.StoreAgentClaim(oldAgentClaim))
		}
	})

	t.Setenv("CODEX_SANDBOX", "1")
	cloudURL := "https://api.unused-agent-creds.example.com"
	expiresAt := time.Now().Add(time.Hour)
	err = workspace.StoreAgentAccount(cloudURL, workspace.Account{
		AccessToken: "agent-token",
		TokenInformation: &workspace.TokenInformation{
			ExpiresAt: &expiresAt,
		},
	}, true)
	require.NoError(t, err)
	err = workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:   "https://app.pulumi.com/claim/unused",
		CloudURL:   cloudURL,
		ValidUntil: time.Now().Add(24 * time.Hour),
	})
	require.NoError(t, err)

	var output bytes.Buffer
	MaybePrintClaimWarning(t.Context(), &output)
	assert.Empty(t, output.String())
}

func TestMaybePrintClaimWarningPrintsForUsedAgentCredentials(t *testing.T) {
	oldAgentCreds, err := workspace.GetAgentStoredCredentials()
	require.NoError(t, err)
	oldAgentClaim, err := workspace.GetAgentClaim()
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, workspace.DeleteAgentCredentials())
		require.NoError(t, workspace.StoreAgentCredentials(oldAgentCreds))
		if oldAgentClaim.ClaimURL != "" {
			require.NoError(t, workspace.StoreAgentClaim(oldAgentClaim))
		}
	})

	t.Setenv("CODEX_SANDBOX", "1")
	cloudURL := "https://api.used-agent-creds.example.com"
	expiresAt := time.Now().Add(time.Hour)
	err = workspace.StoreAgentAccount(cloudURL, workspace.Account{
		AccessToken: "agent-token",
		TokenInformation: &workspace.TokenInformation{
			ExpiresAt: &expiresAt,
		},
	}, true)
	require.NoError(t, err)
	err = workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:   "https://app.pulumi.com/claim/used",
		CloudURL:   cloudURL,
		ValidUntil: time.Now().Add(24 * time.Hour),
	})
	require.NoError(t, err)
	ctx := httpstate.ContextWithAgentCredentialUse(t.Context())
	httpstate.MarkAgentCredentialsUsed(ctx, cloudURL)

	var output bytes.Buffer
	MaybePrintClaimWarning(ctx, &output)
	assert.Contains(t, output.String(), "PULUMI_EPHEMERAL_AGENT_ACCOUNT")
	assert.Contains(t, output.String(), "CLAIM_URL=https://app.pulumi.com/claim/used")
}

func TestAuthRequiredMessagePrintsClaimInstructionWhenTokenExpiredButClaimValid(t *testing.T) {
	oldAgentCreds, err := workspace.GetAgentStoredCredentials()
	require.NoError(t, err)
	oldAgentClaim, err := workspace.GetAgentClaim()
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, workspace.DeleteAgentCredentials())
		require.NoError(t, workspace.StoreAgentCredentials(oldAgentCreds))
		if oldAgentClaim.ClaimURL != "" {
			require.NoError(t, workspace.StoreAgentClaim(oldAgentClaim))
		}
	})

	t.Setenv("CODEX_SANDBOX", "1")
	now := time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC)
	expiresAt := now.Add(-time.Minute)
	cloudURL := "https://api.expired-token-valid-claim.example.com"
	err = workspace.StoreAgentAccount(cloudURL, workspace.Account{
		AccessToken: "expired-agent-token",
		TokenInformation: &workspace.TokenInformation{
			ExpiresAt: &expiresAt,
		},
	}, true)
	require.NoError(t, err)
	err = workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:   "https://app.pulumi.com/claim/expired-token-valid-claim",
		ClaimToken: "expired-token-valid-claim",
		CloudURL:   cloudURL,
		ValidUntil: now.Add(time.Hour),
	})
	require.NoError(t, err)

	setValidateAgentClaim(t, func(ctx context.Context, cloudURL, claimToken string) (bool, error) {
		assert.Equal(t, "https://api.expired-token-valid-claim.example.com", cloudURL)
		assert.Equal(t, "expired-token-valid-claim", claimToken)
		return true, nil
	})

	message := AuthRequiredMessage(t.Context(), now)
	assert.Contains(t, message, "PULUMI_EPHEMERAL_AGENT_ACCOUNT")
	assert.Contains(t, message, "CLAIM_URL=https://app.pulumi.com/claim/expired-token-valid-claim")
	assert.Contains(t, message, "CLAIM_URL_VALID_FOR=1h")
	assert.NotContains(t, message, "ACTION_REQUIRED=Tell the user to run pulumi login.")
}

func TestAuthRequiredMessageChecksClaimWhenTokenLocallyValidButRejected(t *testing.T) {
	oldAgentCreds, err := workspace.GetAgentStoredCredentials()
	require.NoError(t, err)
	oldAgentClaim, err := workspace.GetAgentClaim()
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, workspace.DeleteAgentCredentials())
		require.NoError(t, workspace.StoreAgentCredentials(oldAgentCreds))
		if oldAgentClaim.ClaimURL != "" {
			require.NoError(t, workspace.StoreAgentClaim(oldAgentClaim))
		}
	})

	t.Setenv("CODEX_SANDBOX", "1")
	now := time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC)
	expiresAt := now.Add(time.Hour)
	cloudURL := "https://api.locally-valid-token.example.com"
	err = workspace.StoreAgentAccount(cloudURL, workspace.Account{
		AccessToken: "locally-valid-agent-token",
		TokenInformation: &workspace.TokenInformation{
			ExpiresAt: &expiresAt,
		},
	}, true)
	require.NoError(t, err)
	err = workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:   "https://app.pulumi.com/claim/locally-valid-token",
		ClaimToken: "locally-valid-token",
		CloudURL:   cloudURL,
		ValidUntil: now.Add(time.Hour),
	})
	require.NoError(t, err)
	setValidateAgentClaim(t, func(ctx context.Context, gotCloudURL, claimToken string) (bool, error) {
		assert.Equal(t, cloudURL, gotCloudURL)
		assert.Equal(t, "locally-valid-token", claimToken)
		return true, nil
	})

	message := AuthRequiredMessage(t.Context(), now)
	assert.Contains(t, message, "PULUMI_EPHEMERAL_AGENT_ACCOUNT")
	assert.Contains(t, message, "CLAIM_URL=https://app.pulumi.com/claim/locally-valid-token")
	assert.Contains(t, message, "EPHEMERAL_ACCOUNT_ACCESS_EXPIRES_IN=1h")
	assert.NotContains(t, message, "ACTION_REQUIRED=Tell the user to run pulumi login.")
}

func TestAuthRequiredMessageSkipsWhenUserLoginFailed(t *testing.T) {
	ptesting.IsolateCredentials(t)
	t.Setenv("CODEX_SANDBOX", "1")
	const cloudURL = "https://api.example.com"
	require.NoError(t, workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL: "https://app.example.com/claim/abc123", CloudURL: cloudURL, ValidUntil: time.Now().Add(time.Hour),
	}))
	require.NotEmpty(t, AuthRequiredMessage(t.Context(), time.Now()))

	require.NoError(t, workspace.StoreAccount(cloudURL, workspace.Account{AccessToken: "revoked-token"}, true))
	assert.Empty(t, AuthRequiredMessage(t.Context(), time.Now()))
}

func TestAuthRequiredMessageUsesDefaultClaimValidator(t *testing.T) {
	t.Setenv("CODEX_SANDBOX", "1")
	t.Setenv("PULUMI_TEST_AGENT_PULUMI_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		assert.Equal(t, http.MethodGet, req.Method)
		assert.Equal(t, "/api/agents/signup/validate/default-validator-token", req.URL.Path)
		rw.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)

	now := time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC)
	expiresAt := now.Add(time.Hour)
	err := workspace.StoreAgentAccount(server.URL, workspace.Account{
		AccessToken: "agent-token",
		TokenInformation: &workspace.TokenInformation{
			ExpiresAt: &expiresAt,
		},
	}, true)
	require.NoError(t, err)
	err = workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:   "https://app.pulumi.com/claim/default-validator-token",
		ClaimToken: "default-validator-token",
		CloudURL:   server.URL,
		ValidUntil: now.Add(time.Hour),
	})
	require.NoError(t, err)

	message := AuthRequiredMessage(t.Context(), now)
	assert.Contains(t, message, "ACTION_REQUIRED=Tell the user to run pulumi login.")
	assert.NotContains(t, message, "CLAIM_URL=")
}

func TestAuthRequiredMessageWithoutClaimTokenUsesLocalTokenState(t *testing.T) {
	t.Setenv("CODEX_SANDBOX", "1")
	t.Setenv("PULUMI_TEST_AGENT_PULUMI_DIR", t.TempDir())
	now := time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC)
	expiresAt := now.Add(time.Hour)
	cloudURL := "https://api.no-claim-token.example.com"
	err := workspace.StoreAgentAccount(cloudURL, workspace.Account{
		AccessToken: "agent-token",
		TokenInformation: &workspace.TokenInformation{
			ExpiresAt: &expiresAt,
		},
	}, true)
	require.NoError(t, err)
	err = workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:   "https://app.pulumi.com/claim/no-claim-token",
		CloudURL:   cloudURL,
		ValidUntil: now.Add(time.Hour),
	})
	require.NoError(t, err)

	message := AuthRequiredMessage(t.Context(), now)
	assert.Contains(t, message, "ACTION_REQUIRED=Tell the user to run pulumi login.")
	assert.NotContains(t, message, "CLAIM_URL=")
}

func TestAuthRequiredMessageOmitsClaimURLWhenClaimIsNotClaimable(t *testing.T) {
	oldAgentCreds, err := workspace.GetAgentStoredCredentials()
	require.NoError(t, err)
	oldAgentClaim, err := workspace.GetAgentClaim()
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, workspace.DeleteAgentCredentials())
		require.NoError(t, workspace.StoreAgentCredentials(oldAgentCreds))
		if oldAgentClaim.ClaimURL != "" {
			require.NoError(t, workspace.StoreAgentClaim(oldAgentClaim))
		}
	})

	t.Setenv("CODEX_SANDBOX", "1")
	now := time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC)
	expiresAt := now.Add(-time.Minute)
	cloudURL := "https://api.claimed-token.example.com"
	err = workspace.StoreAgentAccount(cloudURL, workspace.Account{
		AccessToken: "claimed-agent-token",
		TokenInformation: &workspace.TokenInformation{
			ExpiresAt: &expiresAt,
		},
	}, true)
	require.NoError(t, err)
	err = workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:   "https://app.pulumi.com/claim/claimed-token",
		ClaimToken: "claimed-token",
		CloudURL:   cloudURL,
		ValidUntil: now.Add(time.Hour),
	})
	require.NoError(t, err)
	setValidateAgentClaim(t, func(ctx context.Context, gotCloudURL, claimToken string) (bool, error) {
		assert.Equal(t, cloudURL, gotCloudURL)
		assert.Equal(t, "claimed-token", claimToken)
		return false, nil
	})

	message := AuthRequiredMessage(t.Context(), now)
	assert.Contains(t, message, "PULUMI_EPHEMERAL_AGENT_ACCOUNT")
	assert.Contains(t, message, "ACTION_REQUIRED=Tell the user to run pulumi login.")
	assert.NotContains(t, message, "CLAIM_URL=")
	assert.Contains(t, message, "claim URL is no longer claimable")
	claim, err := workspace.GetAgentClaim()
	require.NoError(t, err)
	require.NotNil(t, claim.ClaimUnavailableAt)
	assert.True(t, claim.ClaimUnavailableAt.Equal(now))
}

func TestAuthRequiredMessageKeepsUnavailableWhenStillNotClaimable(t *testing.T) {
	oldAgentCreds, err := workspace.GetAgentStoredCredentials()
	require.NoError(t, err)
	oldAgentClaim, err := workspace.GetAgentClaim()
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, workspace.DeleteAgentCredentials())
		require.NoError(t, workspace.StoreAgentCredentials(oldAgentCreds))
		if oldAgentClaim.ClaimURL != "" {
			require.NoError(t, workspace.StoreAgentClaim(oldAgentClaim))
		}
	})

	t.Setenv("CODEX_SANDBOX", "1")
	now := time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC)
	unavailableAt := now.Add(-time.Minute)
	expiresAt := now.Add(time.Hour)
	cloudURL := "https://api.cached-unavailable-claim.example.com"
	err = workspace.StoreAgentAccount(cloudURL, workspace.Account{
		AccessToken: "agent-token",
		TokenInformation: &workspace.TokenInformation{
			ExpiresAt: &expiresAt,
		},
	}, true)
	require.NoError(t, err)
	err = workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:           "https://app.pulumi.com/claim/cached-unavailable-claim",
		ClaimToken:         "cached-unavailable-claim",
		CloudURL:           cloudURL,
		ValidUntil:         now.Add(time.Hour),
		ClaimUnavailableAt: &unavailableAt,
	})
	require.NoError(t, err)
	setValidateAgentClaim(t, func(ctx context.Context, gotCloudURL, claimToken string) (bool, error) {
		assert.Equal(t, cloudURL, gotCloudURL)
		assert.Equal(t, "cached-unavailable-claim", claimToken)
		return false, nil
	})

	message := AuthRequiredMessage(t.Context(), now)
	assert.Contains(t, message, "PULUMI_EPHEMERAL_AGENT_ACCOUNT")
	assert.NotContains(t, message, "CLAIM_URL=")
	assert.Contains(t, message, "claim URL is no longer claimable")
	claim, err := workspace.GetAgentClaim()
	require.NoError(t, err)
	require.NotNil(t, claim.ClaimUnavailableAt, "a still-unclaimable claim keeps its marker")
}

func TestAuthRequiredMessageClearsUnavailableWhenClaimableAgain(t *testing.T) {
	t.Setenv("PULUMI_TEST_AGENT_PULUMI_DIR", t.TempDir())
	t.Setenv("CODEX_SANDBOX", "1")

	now := time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC)
	unavailableAt := now.Add(-time.Minute)
	expiresAt := now.Add(time.Hour)
	cloudURL := "https://api.recovered-claim.example.com"
	err := workspace.StoreAgentAccount(cloudURL, workspace.Account{
		AccessToken: "agent-token",
		TokenInformation: &workspace.TokenInformation{
			ExpiresAt: &expiresAt,
		},
	}, true)
	require.NoError(t, err)
	err = workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:           "https://app.pulumi.com/claim/recovered-claim",
		ClaimToken:         "recovered-claim",
		CloudURL:           cloudURL,
		ValidUntil:         now.Add(time.Hour),
		ClaimUnavailableAt: &unavailableAt,
	})
	require.NoError(t, err)
	setValidateAgentClaim(t, func(ctx context.Context, gotCloudURL, claimToken string) (bool, error) {
		assert.Equal(t, cloudURL, gotCloudURL)
		assert.Equal(t, "recovered-claim", claimToken)
		return true, nil
	})

	message := AuthRequiredMessage(t.Context(), now)
	assert.Contains(t, message, "CLAIM_URL=https://app.pulumi.com/claim/recovered-claim")
	assert.NotContains(t, message, "no longer claimable")
	claim, err := workspace.GetAgentClaim()
	require.NoError(t, err)
	assert.Nil(t, claim.ClaimUnavailableAt, "a claimable claim clears its stale marker")
}

func TestAuthRequiredMessageKeepsUnavailableWhenRevalidationFails(t *testing.T) {
	t.Setenv("PULUMI_TEST_AGENT_PULUMI_DIR", t.TempDir())
	t.Setenv("CODEX_SANDBOX", "1")

	now := time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC)
	unavailableAt := now.Add(-time.Minute)
	expiresAt := now.Add(time.Hour)
	cloudURL := "https://api.revalidation-error.example.com"
	err := workspace.StoreAgentAccount(cloudURL, workspace.Account{
		AccessToken: "agent-token",
		TokenInformation: &workspace.TokenInformation{
			ExpiresAt: &expiresAt,
		},
	}, true)
	require.NoError(t, err)
	err = workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:           "https://app.pulumi.com/claim/revalidation-error",
		ClaimToken:         "revalidation-error",
		CloudURL:           cloudURL,
		ValidUntil:         now.Add(time.Hour),
		ClaimUnavailableAt: &unavailableAt,
	})
	require.NoError(t, err)
	setValidateAgentClaim(t, func(ctx context.Context, gotCloudURL, claimToken string) (bool, error) {
		return false, errors.New("temporary validation failure")
	})

	message := AuthRequiredMessage(t.Context(), now)
	assert.Contains(t, message, "claim URL is no longer claimable")
	assert.NotContains(t, message, "CLAIM_URL=")
	claim, err := workspace.GetAgentClaim()
	require.NoError(t, err)
	require.NotNil(t, claim.ClaimUnavailableAt, "an unreachable service keeps the last-known marker")
}

func TestMaybePrintClaimWarningSkipsStillUnclaimableClaim(t *testing.T) {
	t.Setenv("PULUMI_TEST_AGENT_PULUMI_DIR", t.TempDir())
	t.Setenv("CODEX_SANDBOX", "1")

	unavailableAt := time.Now().Add(-time.Minute)
	expiresAt := time.Now().Add(time.Hour)
	cloudURL := "https://api.unclaimable-warning.example.com"
	err := workspace.StoreAgentAccount(cloudURL, workspace.Account{
		AccessToken: "agent-token",
		TokenInformation: &workspace.TokenInformation{
			ExpiresAt: &expiresAt,
		},
	}, true)
	require.NoError(t, err)
	err = workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:           "https://app.pulumi.com/claim/unclaimable-warning",
		ClaimToken:         "unclaimable-warning",
		CloudURL:           cloudURL,
		ValidUntil:         time.Now().Add(time.Hour),
		ClaimUnavailableAt: &unavailableAt,
	})
	require.NoError(t, err)
	setValidateAgentClaim(t, func(ctx context.Context, gotCloudURL, claimToken string) (bool, error) {
		return false, nil
	})

	ctx := httpstate.ContextWithAgentCredentialUse(t.Context())
	httpstate.MarkAgentCredentialsUsed(ctx, cloudURL)

	var output bytes.Buffer
	MaybePrintClaimWarning(ctx, &output)
	assert.Empty(t, output.String(), "no claim block for a claim the service refuses")
}

func TestMaybePrintClaimWarningClearsRecoveredClaim(t *testing.T) {
	t.Setenv("PULUMI_TEST_AGENT_PULUMI_DIR", t.TempDir())
	t.Setenv("CODEX_SANDBOX", "1")

	unavailableAt := time.Now().Add(-time.Minute)
	expiresAt := time.Now().Add(time.Hour)
	cloudURL := "https://api.recovered-warning.example.com"
	err := workspace.StoreAgentAccount(cloudURL, workspace.Account{
		AccessToken: "agent-token",
		TokenInformation: &workspace.TokenInformation{
			ExpiresAt: &expiresAt,
		},
	}, true)
	require.NoError(t, err)
	err = workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:           "https://app.pulumi.com/claim/recovered-warning",
		ClaimToken:         "recovered-warning",
		CloudURL:           cloudURL,
		ValidUntil:         time.Now().Add(time.Hour),
		ClaimUnavailableAt: &unavailableAt,
	})
	require.NoError(t, err)
	setValidateAgentClaim(t, func(ctx context.Context, gotCloudURL, claimToken string) (bool, error) {
		return true, nil
	})

	ctx := httpstate.ContextWithAgentCredentialUse(t.Context())
	httpstate.MarkAgentCredentialsUsed(ctx, cloudURL)

	var output bytes.Buffer
	MaybePrintClaimWarning(ctx, &output)
	assert.Contains(t, output.String(), "CLAIM_URL=https://app.pulumi.com/claim/recovered-warning")
	claim, err := workspace.GetAgentClaim()
	require.NoError(t, err)
	assert.Nil(t, claim.ClaimUnavailableAt, "a claimable claim clears its stale marker")
}

func TestAuthRequiredMessageFallsBackToLocalClaimWhenValidationFails(t *testing.T) {
	oldAgentCreds, err := workspace.GetAgentStoredCredentials()
	require.NoError(t, err)
	oldAgentClaim, err := workspace.GetAgentClaim()
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, workspace.DeleteAgentCredentials())
		require.NoError(t, workspace.StoreAgentCredentials(oldAgentCreds))
		if oldAgentClaim.ClaimURL != "" {
			require.NoError(t, workspace.StoreAgentClaim(oldAgentClaim))
		}
	})

	t.Setenv("CODEX_SANDBOX", "1")
	now := time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC)
	expiresAt := now.Add(-time.Minute)
	cloudURL := "https://api.validation-error.example.com"
	err = workspace.StoreAgentAccount(cloudURL, workspace.Account{
		AccessToken: "agent-token",
		TokenInformation: &workspace.TokenInformation{
			ExpiresAt: &expiresAt,
		},
	}, true)
	require.NoError(t, err)
	err = workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:   "https://app.pulumi.com/claim/validation-error",
		ClaimToken: "validation-error",
		CloudURL:   cloudURL,
		ValidUntil: now.Add(time.Hour),
	})
	require.NoError(t, err)
	setValidateAgentClaim(t, func(ctx context.Context, gotCloudURL, claimToken string) (bool, error) {
		assert.Equal(t, cloudURL, gotCloudURL)
		assert.Equal(t, "validation-error", claimToken)
		return false, errors.New("temporary validation failure")
	})

	message := AuthRequiredMessage(t.Context(), now)
	assert.Contains(t, message, "PULUMI_EPHEMERAL_AGENT_ACCOUNT")
	assert.Contains(t, message, "CLAIM_URL=https://app.pulumi.com/claim/validation-error")
	assert.Contains(t, message, "CLAIM_URL_VALID_FOR=1h")
}

func setValidateAgentClaim(
	t *testing.T,
	f func(context.Context, string, string) (bool, error),
) {
	t.Helper()
	old := validateAgentClaim
	validateAgentClaim = f
	t.Cleanup(func() {
		validateAgentClaim = old
	})
}

func clearAgentEnv(t *testing.T) {
	t.Helper()
	for _, name := range agentdetect.DetectionEnvVars() {
		t.Setenv(name, "")
	}
}

func TestActiveClaimGivesUpOnSlowRecheck(t *testing.T) {
	t.Setenv("PULUMI_TEST_AGENT_PULUMI_DIR", t.TempDir())
	cloudURL := "https://api.slow-claim-check.example.com"
	unavailableAt := time.Now().Add(-time.Hour)
	require.NoError(t, workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:           "https://app.example.com/claim/abc123",
		ClaimToken:         "claim-token",
		ValidUntil:         time.Now().Add(time.Hour),
		CloudURL:           cloudURL,
		ClaimUnavailableAt: &unavailableAt,
	}))

	oldValidate, oldTimeout := validateAgentClaim, claimRecheckTimeout
	t.Cleanup(func() { validateAgentClaim, claimRecheckTimeout = oldValidate, oldTimeout })
	claimRecheckTimeout = 10 * time.Millisecond
	validateAgentClaim = func(ctx context.Context, _, _ string) (bool, error) {
		<-ctx.Done()
		return false, ctx.Err()
	}

	start := time.Now()
	_, active := ActiveClaim(t.Context(), cloudURL, time.Now())
	assert.False(t, active)
	assert.Less(t, time.Since(start), 5*time.Second)

	claim, err := workspace.GetAgentClaim()
	require.NoError(t, err)
	require.NotNil(t, claim.ClaimUnavailableAt)
}
