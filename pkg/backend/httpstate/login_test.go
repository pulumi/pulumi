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
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/securestore"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

//nolint:paralleltest // IsolateCredentials changes process-wide environment variables.
func TestMissingPulumiAccessToken(t *testing.T) {
	ptesting.IsolateCredentials(t)

	{ // Disable interactive mode
		disableInteractive := cmdutil.DisableInteractive
		cmdutil.DisableInteractive = true
		t.Cleanup(func() {
			cmdutil.DisableInteractive = disableInteractive
		})
	}

	ctx := t.Context()

	_, err := NewLoginManager().Login(ctx, "https://api.example.com", false, "", "", nil, true, display.Options{})
	var expectedErr backenderr.MissingEnvVarForNonInteractiveError
	if assert.ErrorAs(t, err, &expectedErr) {
		assert.Equal(t, env.AccessToken.Var(), expectedErr.Var)
	}
}

func TestGetBackendAccountDoesNotFallbackToAgentCredentialsWithExplicitPath(t *testing.T) {
	ptesting.IsolateCredentials(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")

	badCredentialsDir := t.TempDir()
	badCredentialsPath := badCredentialsDir + "/not-a-directory"
	require.NoError(t, os.WriteFile(badCredentialsPath, []byte("not a directory"), 0o600))
	t.Setenv(workspace.PulumiCredentialsPathEnvVar, badCredentialsPath)
	t.Setenv("CODEX_SANDBOX", "1")

	err := workspace.StoreAgentAccount("https://api.example.com", workspace.Account{AccessToken: "agent-token"}, true)
	require.NoError(t, err)

	account, _, err := getBackendAccount(t.Context(), "https://api.example.com")
	require.Error(t, err) //nolint:forbidigo // pre-existing
	assert.Empty(t, account.AccessToken)
}

func TestCurrentEnvTokenFailsWithInaccessibleExplicitPath(t *testing.T) {
	ptesting.IsolateCredentials(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")

	badCredentialsDir := t.TempDir()
	badCredentialsPath := badCredentialsDir + "/not-a-directory"
	require.NoError(t, os.WriteFile(badCredentialsPath, []byte("not a directory"), 0o600))
	t.Setenv(workspace.PulumiCredentialsPathEnvVar, badCredentialsPath)
	t.Setenv("CODEX_SANDBOX", "1")
	t.Setenv("PULUMI_ACCESS_TOKEN", "env-token")

	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		require.Equal(t, "/api/user", req.URL.Path)
		err := json.NewEncoder(rw).Encode(map[string]any{
			"githubLogin":   "agent-user",
			"organizations": []map[string]string{},
		})
		require.NoError(t, err)
	}))
	t.Cleanup(server.Close)

	account, err := NewLoginManager().Current(t.Context(), server.URL, false, true)
	require.Error(t, err) //nolint:forbidigo // pre-existing
	assert.Nil(t, account)

	agentAccount, err := workspace.GetAgentAccount(server.URL)
	require.NoError(t, err)
	assert.Empty(t, agentAccount.AccessToken)
}

func TestCurrentEnvTokenStoresInDefaultPathWhenWritable(t *testing.T) {
	ptesting.IsolateCredentials(t)
	t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")

	t.Setenv("CODEX_SANDBOX", "1")
	t.Setenv("PULUMI_ACCESS_TOKEN", "env-token")

	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		require.Equal(t, "/api/user", req.URL.Path)
		err := json.NewEncoder(rw).Encode(map[string]any{
			"githubLogin":   "agent-user",
			"organizations": []map[string]string{},
		})
		require.NoError(t, err)
	}))
	t.Cleanup(server.Close)

	account, err := NewLoginManager().Current(t.Context(), server.URL, false, true)
	require.NoError(t, err)
	require.NotNil(t, account)
	assert.Equal(t, "env-token", account.AccessToken)

	defaultAccount, err := workspace.GetAccount(server.URL)
	require.NoError(t, err)
	assert.Equal(t, "env-token", defaultAccount.AccessToken)
	agentAccount, err := workspace.GetAgentAccount(server.URL)
	require.NoError(t, err)
	assert.Empty(t, agentAccount.AccessToken)
}

func TestValidateStoredAccountSkipsNetworkWhenNoCredential(t *testing.T) {
	t.Parallel()
	// An account with neither an access nor a refresh token can't authenticate and must short-
	// circuit before any network attempt — the cloudURL here intentionally points nowhere.
	account, valid, err := validateStoredAccount(t.Context(), "http://127.0.0.1:0", false, workspace.Account{})
	require.NoError(t, err)
	assert.False(t, valid)
	assert.Empty(t, account.AccessToken)
}

func TestGetAccountDetails(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		accessToken  string
		setupServer  func() *httptest.Server
		wantErr      bool
		wantUsername string
		wantOrgs     []string
		checkErr     func(*testing.T, error)
	}{
		{
			name:        "successful account details fetch",
			accessToken: "pul-valid-token",
			setupServer: func() *httptest.Server {
				return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/api/user" {
						// Create a response matching the serviceUser structure
						resp := map[string]any{
							"githubLogin": "testuser",
							"organizations": []map[string]any{
								{"githubLogin": "org1"},
								{"githubLogin": "org2"},
							},
						}
						w.WriteHeader(http.StatusOK)
						_ = json.NewEncoder(w).Encode(resp)
					}
				}))
			},
			wantErr:      false,
			wantUsername: "testuser",
			wantOrgs:     []string{"org1", "org2"},
		},
		{
			name:        "unauthorized access",
			accessToken: "pul-invalid-token",
			setupServer: func() *httptest.Server {
				return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/api/user" {
						w.WriteHeader(http.StatusUnauthorized)
						_ = json.NewEncoder(w).Encode(apitype.ErrorResponse{
							Code:    401,
							Message: "Unauthorized",
						})
					}
				}))
			},
			wantErr: true,
			checkErr: func(t *testing.T, err error) {
				assert.True(t, errors.Is(err, ErrUnauthorized))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cloudURL := ""
			if tt.setupServer != nil {
				server := tt.setupServer()
				defer server.Close()
				cloudURL = server.URL
			}

			username, orgs, tokenInfo, err := getAccountDetails(
				t.Context(), cloudURL, false, tt.accessToken, "", nil,
			)

			if tt.wantErr {
				assert.Error(t, err) //nolint:forbidigo // pre-existing
				if tt.checkErr != nil {
					tt.checkErr(t, err)
				}
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.wantUsername, username)
				assert.Equal(t, tt.wantOrgs, orgs)
				// tokenInfo might be nil for old services
				_ = tokenInfo
			}
		})
	}
}

//nolint:paralleltest // IsolateCredentials changes process-wide environment variables.
func TestCurrentWithLockedAccount(t *testing.T) {
	ptesting.IsolateCredentials(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(apitype.ErrorResponse{
			Code:    401,
			Message: "Your account is locked. Please contact support.",
			Errors:  []apitype.RequestError{{Resource: "user", ErrorType: "account_locked"}},
		})
	}))
	defer server.Close()

	require.NoError(t, workspace.StoreAccount(server.URL, workspace.Account{
		AccessToken: "locked-token", Username: "locked-user",
	}, true))

	_, err := NewLoginManager().Current(t.Context(), server.URL, false, true)

	var lockedErr backenderr.AccountLockedError
	require.ErrorAs(t, err, &lockedErr)
	assert.Equal(t, "Your account is locked. Please contact support.", err.Error())
	assert.NotErrorIs(t, err, ErrUnauthorized)

	account, err := workspace.GetAccount(server.URL)
	require.NoError(t, err)
	assert.False(t, account.HasCredential(), "the locked account's credentials are removed")
}

// Regression test: an undecryptable credentials file must surface its
// actionable error from Current instead of degrading into "not logged in".
// Mirrors the report: PULUMI_BACKEND_URL set (so no earlier read fails),
// explicit credentials path, no env token, no agent environment.
//
//nolint:paralleltest // IsolateCredentials changes process-wide environment variables.
func TestCurrentSurfacesUndecryptableCredentials(t *testing.T) {
	credsDir := ptesting.IsolateCredentials(t).Home

	// An envelope recording a backend that exists on no platform is
	// undecryptable everywhere, which is what a lost key looks like.
	unreachable := securestore.Backend("not-a-real-backend")
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	cloudURL := "https://api.undecryptable-current.example.com"
	payload, err := json.Marshal(workspace.Credentials{
		Current:  cloudURL,
		Accounts: map[string]workspace.Account{cloudURL: {AccessToken: "pul-lost"}},
	})
	require.NoError(t, err)
	envelope, err := securestore.Seal(key, unreachable, payload)
	require.NoError(t, err)
	credsFile := filepath.Join(credsDir, "credentials.json")
	require.NoError(t, os.WriteFile(credsFile, envelope, 0o600))

	_, err = defaultLoginManager{}.Current(t.Context(), cloudURL, false, false)
	require.Error(t, err, "Current must not treat an undecryptable file as logged-out") //nolint:forbidigo // pre-existing
	assert.True(t, workspace.IsUndecryptableCredentials(err))
	assert.Contains(t, err.Error(), "pulumi login")
}

func TestCurrentEnvTokenDoesNotBypassUndecryptableCredentials(t *testing.T) {
	credsDir := ptesting.IsolateCredentials(t).Home
	// While PULUMI_ACCESS_TOKEN is persisted into the credentials file,
	// proceeding despite an undecryptable file would end in a write over an
	// envelope that may only be temporarily unreadable. Surface the
	// actionable error instead; revisit once the env token is no longer
	// written to disk.
	t.Setenv("PULUMI_ACCESS_TOKEN", "env-token")

	key := make([]byte, 32)
	envelope, err := securestore.Seal(key, securestore.Backend("test-unsupported"), []byte(`{}`))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(credsDir, "credentials.json"), envelope, 0o600))

	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		err := json.NewEncoder(rw).Encode(map[string]any{
			"githubLogin":   "env-user",
			"organizations": []map[string]string{},
		})
		require.NoError(t, err)
	}))
	t.Cleanup(server.Close)

	account, err := NewLoginManager().Current(t.Context(), server.URL, false, true)
	require.Error(t, err) //nolint:forbidigo // pre-existing
	assert.Nil(t, account)
	assert.True(t, workspace.IsUndecryptableCredentials(err),
		"the typed error must surface so callers can point at recovery, got: %v", err)

	raw, err := os.ReadFile(filepath.Join(credsDir, "credentials.json"))
	require.NoError(t, err)
	assert.Equal(t, envelope, raw, "the unreadable file must be left untouched")
}

func TestPKCES256ChallengeRFC7636AppendixB(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM",
		pkceS256Challenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"))
}

func TestNewPKCEVerifier(t *testing.T) {
	t.Parallel()

	verifier := newPKCEVerifier()
	require.Len(t, verifier, 43, "32 bytes base64url-encoded without padding")
	decoded, err := base64.RawURLEncoding.DecodeString(verifier)
	require.NoError(t, err)
	require.Len(t, decoded, 32)
	assert.NotEqual(t, verifier, newPKCEVerifier(), "each login uses a new verifier")
}

func TestAddCodeFlowParams(t *testing.T) {
	t.Parallel()

	q := url.Values{"cliSessionPort": {"4321"}}
	addCodeFlowParams(q, "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
	assert.Equal(t, url.Values{
		"cliSessionPort":      {"4321"},
		"codeChallenge":       {"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"},
		"codeChallengeMethod": {"S256"},
		"clientId":            {"pulumi-cli"},
	}, q)
}

func TestBrowserLoginServerOnLoopbackAddress(t *testing.T) {
	t.Parallel()

	l, err := net.Listen("tcp", "127.0.0.1:")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, l.Close()) })
	_, port, err := net.SplitHostPort(l.Addr().String())
	require.NoError(t, err)

	c := make(chan browserLoginResult, 1)
	go serveBrowserLoginServer(l, browserLoginHandler("the-nonce", welcomeURL,
		func(code string) (*apitype.TokenExchangeGrantResponse, error) {
			return &apitype.TokenExchangeGrantResponse{AccessToken: "access-for-" + code}, nil
		}, c))

	httpClient := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
		"http://127.0.0.1:"+port+"/?nonce=the-nonce&code=the-code", nil)
	require.NoError(t, err)
	resp, err := httpClient.Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	assert.Equal(t, http.StatusTemporaryRedirect, resp.StatusCode)
	assert.Equal(t, welcomeURL, resp.Header.Get("Location"))
	result := <-c
	require.NoError(t, result.err)
	assert.Equal(t, "access-for-the-code", result.token.AccessToken)
}

// oauthServer is a fake Pulumi Cloud OAuth endpoint that records the forms it receives.
type oauthServer struct {
	*httptest.Server

	mu     sync.Mutex
	tokens []url.Values

	tokenStatus int
	tokenResp   apitype.TokenExchangeGrantResponse
}

func newOAuthServer(t *testing.T) *oauthServer {
	s := &oauthServer{tokenStatus: http.StatusOK}
	s.Server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		require.NoError(t, req.ParseForm())
		s.mu.Lock()
		defer s.mu.Unlock()
		switch req.URL.Path {
		case "/api/oauth/token":
			s.tokens = append(s.tokens, req.PostForm)
			rw.WriteHeader(s.tokenStatus)
			if s.tokenStatus != http.StatusOK {
				_, err := rw.Write([]byte(`{"error":"invalid_grant"}`))
				require.NoError(t, err)
				return
			}
			require.NoError(t, json.NewEncoder(rw).Encode(s.tokenResp))
		case "/api/user":
			require.NoError(t, json.NewEncoder(rw).Encode(map[string]any{
				"githubLogin":   "alice",
				"organizations": []map[string]string{},
			}))
		default:
			rw.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *oauthServer) tokenRequests() []url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]url.Values(nil), s.tokens...)
}

func callbackRequest(t *testing.T, handler http.HandlerFunc, query string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/?"+query, nil))
	return rec
}

const welcomeURL = "https://app.example.com/welcome/cli"

func TestBrowserLoginHandlerRedeemsCode(t *testing.T) {
	t.Parallel()

	var redeemed []string
	c := make(chan browserLoginResult, 1)
	handler := browserLoginHandler("the-nonce", welcomeURL,
		func(code string) (*apitype.TokenExchangeGrantResponse, error) {
			redeemed = append(redeemed, code)
			return &apitype.TokenExchangeGrantResponse{AccessToken: "access", ExpiresIn: 3600, RefreshToken: "refresh"}, nil
		}, c)

	rec := callbackRequest(t, handler, "nonce=the-nonce&code=the-code")
	assert.Equal(t, http.StatusTemporaryRedirect, rec.Code)
	assert.Equal(t, welcomeURL, rec.Header().Get("Location"))
	result := <-c
	require.NoError(t, result.err)
	assert.Equal(t, &apitype.TokenExchangeGrantResponse{AccessToken: "access", ExpiresIn: 3600, RefreshToken: "refresh"},
		result.token)

	rec = callbackRequest(t, handler, "nonce=the-nonce&code=the-code")
	assert.Equal(t, http.StatusTemporaryRedirect, rec.Code, "a repeated callback still reaches the welcome page")
	assert.Equal(t, []string{"the-code"}, redeemed, "a code must never be redeemed twice")
	assert.Empty(t, c)
}

func TestBrowserLoginHandlerAcceptsLegacyAccessToken(t *testing.T) {
	t.Parallel()

	c := make(chan browserLoginResult, 1)
	handler := browserLoginHandler("the-nonce", welcomeURL, func(string) (*apitype.TokenExchangeGrantResponse, error) {
		require.FailNow(t, "the legacy flow must not redeem a code")
		return nil, nil
	}, c)

	rec := callbackRequest(t, handler, "nonce=the-nonce&accessToken=pul-legacy")
	assert.Equal(t, http.StatusTemporaryRedirect, rec.Code)
	assert.Equal(t, welcomeURL, rec.Header().Get("Location"))
	result := <-c
	require.NoError(t, result.err)
	assert.Equal(t, &apitype.TokenExchangeGrantResponse{AccessToken: "pul-legacy"}, result.token)
}

func TestBrowserLoginHandlerRejectsBadCallbacks(t *testing.T) {
	t.Parallel()

	for _, query := range []string{
		"nonce=wrong&code=the-code",
		"nonce=wrong&accessToken=pul-legacy",
		"code=the-code",
		"nonce=the-nonce",
	} {
		t.Run(query, func(t *testing.T) {
			t.Parallel()

			c := make(chan browserLoginResult, 1)
			handler := browserLoginHandler("the-nonce", welcomeURL,
				func(string) (*apitype.TokenExchangeGrantResponse, error) {
					require.FailNow(t, "a bad callback must not redeem a code")
					return nil, nil
				}, c)
			rec := callbackRequest(t, handler, query)
			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Empty(t, c)
		})
	}
}

func TestBrowserLoginHandlerReportsRedemptionFailure(t *testing.T) {
	t.Parallel()

	c := make(chan browserLoginResult, 1)
	handler := browserLoginHandler("the-nonce", welcomeURL, func(string) (*apitype.TokenExchangeGrantResponse, error) {
		return nil, errors.New("invalid_grant")
	}, c)

	rec := callbackRequest(t, handler, "nonce=the-nonce&code=the-code")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Empty(t, rec.Header().Get("Location"), "a failed login must not show the welcome page")
	assert.Contains(t, rec.Body.String(), "Return to your terminal")
	result := <-c
	require.ErrorContains(t, result.err, "invalid_grant")
}

func TestRedeemAuthorizationCode(t *testing.T) {
	t.Parallel()

	server := newOAuthServer(t)
	server.tokenResp = apitype.TokenExchangeGrantResponse{
		AccessToken: "access", ExpiresIn: 3600, RefreshToken: "refresh", TokenType: "Bearer",
	}

	token, err := redeemAuthorizationCode(t.Context(), server.URL, false, "the-verifier")("the-code")
	require.NoError(t, err)
	assert.Equal(t, "access", token.AccessToken)
	assert.Equal(t, "refresh", token.RefreshToken)
	assert.Equal(t, int64(3600), token.ExpiresIn)

	requests := server.tokenRequests()
	require.Len(t, requests, 1)
	assert.Equal(t, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {"the-code"},
		"code_verifier": {"the-verifier"},
		"client_id":     {"pulumi-cli"},
	}, requests[0])
}

func TestRedeemAuthorizationCodeFailureIsNotRetried(t *testing.T) {
	t.Parallel()

	for _, status := range []int{http.StatusBadRequest, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			t.Parallel()

			server := newOAuthServer(t)
			server.tokenStatus = status

			_, err := redeemAuthorizationCode(t.Context(), server.URL, false, "the-verifier")("the-code")
			require.ErrorContains(t, err, "authorization_code grant failed")
			require.ErrorContains(t, err, "invalid_grant")
			require.Len(t, server.tokenRequests(), 1, "redeeming a code twice revokes its tokens, so never retry")
		})
	}
}

//nolint:paralleltest // IsolateCredentials changes process-wide environment variables.
func TestStoreTokenResponseLegacyAccessToken(t *testing.T) {
	ptesting.IsolateCredentials(t)
	server := newOAuthServer(t)

	_, err := storeTokenResponse(t.Context(), server.URL, false, true,
		&apitype.TokenExchangeGrantResponse{AccessToken: "pul-legacy"})
	require.NoError(t, err)

	stored, err := workspace.GetAccount(server.URL)
	require.NoError(t, err)
	assert.Equal(t, "pul-legacy", stored.AccessToken)
	assert.Empty(t, stored.RefreshToken)
	assert.Nil(t, stored.TokenInformation)
}

//nolint:paralleltest // IsolateCredentials changes process-wide environment variables.
func TestStoreTokenResponseStoresCodeTokens(t *testing.T) {
	ptesting.IsolateCredentials(t)
	server := newOAuthServer(t)
	require.NoError(t, workspace.StoreAccount(server.URL, workspace.Account{
		AccessToken: "old-access", RefreshToken: "old-refresh",
	}, true))

	account, err := storeTokenResponse(t.Context(), server.URL, false, true, &apitype.TokenExchangeGrantResponse{
		AccessToken: "new-access", ExpiresIn: 3600, RefreshToken: "new-refresh",
	})
	require.NoError(t, err)
	assert.Equal(t, "alice", account.Username)

	stored, err := workspace.GetAccount(server.URL)
	require.NoError(t, err)
	assert.Equal(t, "new-access", stored.AccessToken)
	assert.Equal(t, "new-refresh", stored.RefreshToken)
	require.NotNil(t, stored.TokenInformation)
	require.NotNil(t, stored.TokenInformation.ExpiresAt)
	assert.WithinDuration(t, time.Now().Add(time.Hour), *stored.TokenInformation.ExpiresAt, time.Minute)
}
