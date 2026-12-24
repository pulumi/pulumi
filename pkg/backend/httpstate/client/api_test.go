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

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/opentracing/opentracing-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

func TestRetryPolicy_String(t *testing.T) {
	t.Parallel()

	tests := []struct {
		give retryPolicy
		want string
	}{
		{give: retryNone, want: "none"},
		{give: retryGetMethod, want: "get"},
		{give: retryAllMethods, want: "all"},
		{give: retryPolicy(42), want: "retryPolicy(42)"}, // unknown
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()

			got := tt.give.String()
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestRetryPolicy_shouldRetry(t *testing.T) {
	t.Parallel()

	tests := []struct {
		desc   string
		policy retryPolicy
		method string // HTTP method
		want   bool
	}{
		{
			desc:   "none/GET",
			policy: retryNone,
			method: http.MethodGet,
			want:   false,
		},
		{
			desc:   "none/POST",
			policy: retryNone,
			method: http.MethodPost,
			want:   false,
		},
		{
			desc:   "get/GET",
			policy: retryGetMethod,
			method: http.MethodGet,
			want:   true,
		},
		{
			desc:   "get/POST",
			policy: retryGetMethod,
			method: http.MethodPost,
			want:   false,
		},
		{
			desc:   "all/GET",
			policy: retryAllMethods,
			method: http.MethodGet,
			want:   true,
		},
		{
			desc:   "all/POST",
			policy: retryAllMethods,
			method: http.MethodPost,
			want:   true,
		},

		// Sanity check: default is get
		{
			desc: "default/GET",
			// Don't set policy field;
			// zero value should be retryGetMethod.
			method: http.MethodGet,
			want:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			t.Parallel()

			got := tt.policy.shouldRetry(&http.Request{
				Method: tt.method,
			})
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestHTTPClientUserAgent(t *testing.T) {
	t.Parallel()

	var inReq *http.Request
	client := &defaultHTTPClient{
		client: &http.Client{
			Transport: &errorTransport{
				roundTripFunc: func(req *http.Request) (*http.Response, error) {
					inReq = req

					// Return a response with a failing body reader
					return &http.Response{
						StatusCode: 200,
						Status:     "200 OK",
						Body:       io.NopCloser(bytes.NewReader(nil)),
					}, nil
				},
			},
		},
	}

	req, err := http.NewRequest("GET", "/some/url", nil)
	require.NoError(t, err)

	_, err = client.Do(req, retryAllMethods)
	require.NoError(t, err)

	assert.Equal(t, UserAgent(), inReq.Header.Get("User-Agent"))
}

//nolint:paralleltest // mutates the package-level state observed by UserAgent()
func TestUserAgentExtras(t *testing.T) {
	t.Cleanup(func() {
		SetUserAgentCommand("")
		SetUserAgentAIAgent("")
	})

	SetUserAgentCommand("")
	SetUserAgentAIAgent("")
	base := UserAgent()
	assert.Regexp(t, `^pulumi-cli/1 \([^()]*\)$`, base)
	assert.NotContains(t, base, "cmd=")
	assert.NotContains(t, base, "agent=")

	SetUserAgentCommand("stack ls")
	withCmd := UserAgent()
	assert.Contains(t, withCmd, "; cmd=stack-ls)")
	assert.NotContains(t, withCmd, "agent=")

	SetUserAgentAIAgent("claude")
	withBoth := UserAgent()
	assert.Contains(t, withBoth, "; cmd=stack-ls;")
	assert.Contains(t, withBoth, "; agent=claude)")

	SetUserAgentCommand("")
	withAgentOnly := UserAgent()
	assert.NotContains(t, withAgentOnly, "cmd=")
	assert.Contains(t, withAgentOnly, "; agent=claude)")

	SetUserAgentCommand("weird (cmd; with) bits")
	assert.Contains(t, UserAgent(), "; cmd=weird-cmd-with-bits;")

	SetUserAgentAIAgent("a\r\nX-Evil: 1\x00caf\u00e9")
	assert.Contains(t, UserAgent(), "; agent=aX-Evil:-1caf)")
}

func TestPulumiAPICall_401_LoginRequired(t *testing.T) {
	t.Parallel()

	t.Run("401_Generic", func(t *testing.T) {
		t.Parallel()

		respBody, _ := json.Marshal(apitype.ErrorResponse{
			Code:    401,
			Message: "Unauthorized",
		})
		httpClient := &defaultHTTPClient{
			client: &http.Client{
				Transport: &errorTransport{
					roundTripFunc: func(req *http.Request) (*http.Response, error) {
						return &http.Response{
							StatusCode: 401,
							Status:     "401 Unauthorized",
							Header:     http.Header{},
							Body:       io.NopCloser(bytes.NewReader(respBody)),
						}, nil
					},
				},
			},
		}

		_, _, err := pulumiAPICall(
			t.Context(), opentracing.NoopTracer{}.StartSpan("test"),
			diag.DefaultSink(io.Discard, io.Discard, diag.FormatOptions{Color: colors.Never}),
			httpClient, "https://api.pulumi.com", "GET", "/api/test", nil,
			apiAccessToken("some-token"), httpCallOptions{},
		)

		var loginErr backenderr.LoginRequiredError
		require.ErrorAs(t, err, &loginErr)
		assert.Empty(t, loginErr.ReauthURL, "A 401 with no SAML error should return a generic LoginRequiredError")
	})

	for _, errorType := range []apitype.ErrorType{"saml_reauth_required", "saml_login_required"} {
		t.Run("401_SAML_"+string(errorType), func(t *testing.T) {
			t.Parallel()

			// A 401 with a SAML error type should include the reauth URL.
			orgName := "myorg"
			respBody, _ := json.Marshal(apitype.ErrorResponse{
				Code:    401,
				Message: "SAML SSO authentication is required.",
				Errors: []apitype.RequestError{
					{
						Resource:  "organization",
						Attribute: &orgName,
						ErrorType: errorType,
					},
				},
			})
			httpClient := &defaultHTTPClient{
				client: &http.Client{
					Transport: &errorTransport{
						roundTripFunc: func(req *http.Request) (*http.Response, error) {
							return &http.Response{
								StatusCode: 401,
								Status:     "401 Unauthorized",
								Header:     http.Header{},
								Body:       io.NopCloser(bytes.NewReader(respBody)),
							}, nil
						},
					},
				},
			}

			_, _, err := pulumiAPICall(
				t.Context(), opentracing.NoopTracer{}.StartSpan("test"),
				diag.DefaultSink(io.Discard, io.Discard, diag.FormatOptions{Color: colors.Never}),
				httpClient, "https://api.pulumi.com", "GET", "/api/test", nil,
				apiAccessToken("some-token"), httpCallOptions{},
			)

			var loginErr backenderr.LoginRequiredError
			require.ErrorAs(t, err, &loginErr)
			assert.Equal(t, "https://app.pulumi.com/signin/sso/myorg/reauth", loginErr.ReauthURL,
				"the error includes the url")
		})
	}

	t.Run("401_EmptyCredentials", func(t *testing.T) {
		t.Parallel()

		httpClient := &defaultHTTPClient{
			client: &http.Client{
				Transport: &errorTransport{
					roundTripFunc: func(req *http.Request) (*http.Response, error) {
						return &http.Response{
							StatusCode: 401,
							Status:     "401 Unauthorized",
							Header:     http.Header{},
							Body:       io.NopCloser(bytes.NewReader(nil)),
						}, nil
					},
				},
			},
		}

		_, _, err := pulumiAPICall(
			t.Context(), opentracing.NoopTracer{}.StartSpan("test"),
			diag.DefaultSink(io.Discard, io.Discard, diag.FormatOptions{Color: colors.Never}),
			httpClient, "https://api.pulumi.com", "GET", "/api/test", nil,
			apiAccessToken(""), httpCallOptions{},
		)

		assert.True(t, errors.Is(err, backenderr.LoginRequiredError{}))
	})
}

// lockedTransport answers every request with the 401 Pulumi Cloud sends for a locked account.
func lockedTransport(t *testing.T, calls *atomic.Int32) *defaultHTTPClient {
	body, err := json.Marshal(apitype.ErrorResponse{
		Code:    401,
		Message: "Your account is locked. Please contact support.",
		Errors:  []apitype.RequestError{{Resource: "user", ErrorType: "account_locked"}},
	})
	require.NoError(t, err)
	return &defaultHTTPClient{
		client: &http.Client{Transport: &errorTransport{
			roundTripFunc: func(req *http.Request) (*http.Response, error) {
				calls.Add(1)
				return &http.Response{
					StatusCode: 401, Status: "401 Unauthorized",
					Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body)),
				}, nil
			},
		}},
	}
}

//nolint:paralleltest // IsolateCredentials changes process-wide environment variables.
func TestCall_AccountLocked(t *testing.T) {
	sink := diag.DefaultSink(io.Discard, io.Discard, diag.FormatOptions{Color: colors.Never})
	const lockedURL = "https://api.example.com"
	const otherURL = "https://api.other.example.com"

	storeAccounts := func(t *testing.T, lockedToken string) {
		ptesting.IsolateCredentials(t)
		require.NoError(t, workspace.StoreAccount(lockedURL, workspace.Account{
			AccessToken: lockedToken, Username: "locked-user",
		}, true))
		require.NoError(t, workspace.StoreAccount(otherURL, workspace.Account{
			AccessToken: "other-token", Username: "other-user",
		}, false))
	}

	t.Run("surfaces the server's message instead of a login prompt", func(t *testing.T) {
		storeAccounts(t, "locked-token")

		var calls atomic.Int32
		_, _, err := pulumiAPICall(
			t.Context(), opentracing.NoopTracer{}.StartSpan("test"), sink,
			lockedTransport(t, &calls), lockedURL, "GET", "/api/user", nil,
			apiAccessToken("locked-token"), httpCallOptions{},
		)

		var lockedErr backenderr.AccountLockedError
		require.ErrorAs(t, err, &lockedErr)
		assert.Equal(t, "Your account is locked. Please contact support.", err.Error())
		assert.NotErrorIs(t, err, backenderr.LoginRequiredError{})
		assert.True(t, backenderr.IsAuthError(err))
	})

	t.Run("removes the stored credentials that hold the rejected token", func(t *testing.T) {
		storeAccounts(t, "locked-token")

		var calls, refreshCalls atomic.Int32
		rest := &defaultRESTClient{client: lockedTransport(t, &calls)}
		tok := &refreshableAPIAccessToken{
			accessToken:  "locked-token",
			refreshToken: "rt",
			refresh: func(context.Context, string) (string, time.Time, string, error) {
				refreshCalls.Add(1)
				return "fresh", time.Time{}, "rt", nil
			},
			writeback: func(string, time.Time, string) error { return nil },
		}

		err := rest.Call(t.Context(), sink, lockedURL, "GET", "/api/user", nil, nil, nil, tok, httpCallOptions{})

		var lockedErr backenderr.AccountLockedError
		require.ErrorAs(t, err, &lockedErr)
		assert.Equal(t, int32(1), calls.Load(), "a locked account is not retried")
		assert.Equal(t, int32(0), refreshCalls.Load(), "a locked account does not spend a refresh grant")

		creds, err := workspace.GetStoredCredentials()
		require.NoError(t, err)
		assert.NotContains(t, creds.Accounts, lockedURL)
		assert.Empty(t, creds.Current)
		assert.Contains(t, creds.Accounts, otherURL, "other backends stay logged in")
	})

	t.Run("a refresh grant refused for a locked account removes the stored credentials", func(t *testing.T) {
		ptesting.IsolateCredentials(t)

		var apiCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
			switch req.URL.Path {
			case "/api/oauth/token":
				rw.WriteHeader(http.StatusUnauthorized)
				_, _ = rw.Write([]byte(lockedOAuthErrorBody))
			case "/api/user":
				apiCalls.Add(1)
				rw.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(rw).Encode(apitype.ErrorResponse{Code: 401, Message: "Unauthorized"})
			default:
				rw.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		require.NoError(t, workspace.StoreAccount(srv.URL, workspace.Account{
			AccessToken: "expired-token", RefreshToken: "rt", Username: "locked-user",
		}, true))
		require.NoError(t, workspace.StoreAccount(otherURL, workspace.Account{
			AccessToken: "other-token", Username: "other-user",
		}, false))

		var writebacks atomic.Int32
		pc := NewClient(srv.URL, "expired-token", true, nil)
		pc.WithRefresh("rt", func(string, time.Time, string) error {
			writebacks.Add(1)
			return nil
		})

		_, _, _, err := pc.GetPulumiAccountDetails(t.Context())

		var lockedErr backenderr.AccountLockedError
		require.ErrorAs(t, err, &lockedErr)
		assert.Equal(t, "Your account is locked. Please contact support.", err.Error())
		assert.Equal(t, int32(1), apiCalls.Load(), "the request is not retried")
		assert.Equal(t, int32(0), writebacks.Load())

		creds, err := workspace.GetStoredCredentials()
		require.NoError(t, err)
		assert.NotContains(t, creds.Accounts, srv.URL)
		assert.Empty(t, creds.Current)
		assert.Contains(t, creds.Accounts, otherURL, "other backends stay logged in")
	})

	retryWritebacks := map[string]func(at string, _ time.Time, rt string) error{
		"the stored refreshed credentials": func(at string, _ time.Time, rt string) error {
			return workspace.StoreAccount(lockedURL, workspace.Account{
				AccessToken: at, RefreshToken: rt, Username: "locked-user",
			}, true)
		},
		"stored credentials refreshed only in memory": func(string, time.Time, string) error { return nil },
	}
	for name, writeback := range retryWritebacks {
		t.Run("a retry rejected as locked after a refresh removes "+name, func(t *testing.T) {
			storeAccounts(t, "stale-token")

			unauthorized, err := json.Marshal(apitype.ErrorResponse{Code: 401, Message: "Unauthorized"})
			require.NoError(t, err)
			var calls, lockedCalls atomic.Int32
			locked := lockedTransport(t, &lockedCalls)
			rest := &defaultRESTClient{client: &defaultHTTPClient{
				client: &http.Client{Transport: &errorTransport{
					roundTripFunc: func(req *http.Request) (*http.Response, error) {
						if calls.Add(1) == 1 {
							return &http.Response{
								StatusCode: 401, Status: "401 Unauthorized",
								Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(unauthorized)),
							}, nil
						}
						return locked.client.Transport.RoundTrip(req)
					},
				}},
			}}

			var refreshCalls atomic.Int32
			tok := &refreshableAPIAccessToken{
				accessToken:  "stale-token",
				refreshToken: "rt",
				refresh: func(context.Context, string) (string, time.Time, string, error) {
					refreshCalls.Add(1)
					return "fresh-token", time.Time{}, "rt", nil
				},
				writeback: writeback,
			}

			err = rest.Call(t.Context(), sink, lockedURL, "GET", "/api/user", nil, nil, nil, tok, httpCallOptions{})

			var lockedErr backenderr.AccountLockedError
			require.ErrorAs(t, err, &lockedErr)
			assert.Equal(t, int32(2), calls.Load())
			assert.Equal(t, int32(1), refreshCalls.Load())

			creds, err := workspace.GetStoredCredentials()
			require.NoError(t, err)
			assert.NotContains(t, creds.Accounts, lockedURL)
			assert.Empty(t, creds.Current)
			assert.Contains(t, creds.Accounts, otherURL, "other backends stay logged in")
		})
	}

	t.Run("removes shared agent credentials that hold the rejected token", func(t *testing.T) {
		ptesting.IsolateCredentials(t)
		t.Setenv("PULUMI_TEST_ALLOW_AGENT_FALLBACK", "true")
		t.Setenv("CODEX_SANDBOX", "1")
		require.NoError(t, workspace.StoreAgentAccount(lockedURL, workspace.Account{
			AccessToken: "agent-token", Username: "locked-agent",
		}, true))

		var calls atomic.Int32
		rest := &defaultRESTClient{client: lockedTransport(t, &calls)}
		err := rest.Call(t.Context(), sink, lockedURL, "GET", "/api/user", nil, nil, nil,
			apiAccessToken("agent-token"), httpCallOptions{})

		var lockedErr backenderr.AccountLockedError
		require.ErrorAs(t, err, &lockedErr)

		account, err := workspace.GetAgentAccount(lockedURL)
		require.NoError(t, err)
		assert.False(t, account.HasCredential())
	})

	t.Run("keeps stored credentials that hold a different token", func(t *testing.T) {
		storeAccounts(t, "stored-token")

		var calls atomic.Int32
		rest := &defaultRESTClient{client: lockedTransport(t, &calls)}
		err := rest.Call(t.Context(), sink, lockedURL, "GET", "/api/user", nil, nil, nil,
			apiAccessToken("env-token"), httpCallOptions{})

		var lockedErr backenderr.AccountLockedError
		require.ErrorAs(t, err, &lockedErr)

		account, err := workspace.GetAccount(lockedURL)
		require.NoError(t, err)
		assert.Equal(t, "stored-token", account.AccessToken)
	})

	t.Run("keeps stored credentials on a 401 without the account_locked marker", func(t *testing.T) {
		storeAccounts(t, "locked-token")

		body, err := json.Marshal(apitype.ErrorResponse{Code: 401, Message: "Unauthorized"})
		require.NoError(t, err)
		rest := &defaultRESTClient{client: &defaultHTTPClient{
			client: &http.Client{Transport: &errorTransport{
				roundTripFunc: func(req *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: 401, Status: "401 Unauthorized",
						Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body)),
					}, nil
				},
			}},
		}}
		err = rest.Call(t.Context(), sink, lockedURL, "GET", "/api/user", nil, nil, nil,
			apiAccessToken("locked-token"), httpCallOptions{})

		require.ErrorIs(t, err, backenderr.LoginRequiredError{})
		account, err := workspace.GetAccount(lockedURL)
		require.NoError(t, err)
		assert.Equal(t, "locked-token", account.AccessToken)
	})

	t.Run("keeps stored credentials when an update token is rejected as locked", func(t *testing.T) {
		storeAccounts(t, "locked-token")

		var calls atomic.Int32
		rest := &defaultRESTClient{client: lockedTransport(t, &calls)}
		err := rest.Call(t.Context(), sink, lockedURL, "POST", "/api/stacks/o/p/s/update/u/events", nil, nil, nil,
			updateAccessToken(updateTokenStaticSource("locked-token")), httpCallOptions{})

		var lockedErr backenderr.AccountLockedError
		require.ErrorAs(t, err, &lockedErr)
		account, err := workspace.GetAccount(lockedURL)
		require.NoError(t, err)
		assert.Equal(t, "locked-token", account.AccessToken)
	})
}

func TestCall_RefreshOn401(t *testing.T) {
	t.Parallel()

	// errBody401 is the on-wire shape the service returns for an expired access token.
	errBody401, err := json.Marshal(apitype.ErrorResponse{Code: 401, Message: "Unauthorized"})
	require.NoError(t, err)

	// newRESTClient builds a defaultRESTClient whose underlying HTTP transport is the given func.
	newRESTClient := func(rt func(req *http.Request) (*http.Response, error)) *defaultRESTClient {
		return &defaultRESTClient{
			client: &defaultHTTPClient{
				client: &http.Client{Transport: &errorTransport{roundTripFunc: rt}},
			},
		}
	}

	sink := diag.DefaultSink(io.Discard, io.Discard, diag.FormatOptions{Color: colors.Never})

	t.Run("refreshes once and retries the request when the access token is rejected", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		var auths []string
		authsMu := make(chan struct{}, 1)
		authsMu <- struct{}{}

		rest := newRESTClient(func(req *http.Request) (*http.Response, error) {
			<-authsMu
			auths = append(auths, req.Header.Get("Authorization"))
			authsMu <- struct{}{}
			n := calls.Add(1)
			if n == 1 {
				return &http.Response{
					StatusCode: 401, Status: "401 Unauthorized",
					Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(errBody401)),
				}, nil
			}
			return &http.Response{
				StatusCode: 200, Status: "200 OK",
				Header: http.Header{}, Body: io.NopCloser(bytes.NewReader([]byte(`{}`))),
			}, nil
		})

		var refreshCalls atomic.Int32
		tok := &refreshableAPIAccessToken{
			accessToken:  "stale",
			refreshToken: "rt",
			refresh: func(_ context.Context, rt string) (string, time.Time, string, error) {
				refreshCalls.Add(1)
				assert.Equal(t, "rt", rt, "the wrapper sends the current refresh token")
				return "fresh", time.Time{}, "rt", nil
			},
			writeback: func(at string, _ time.Time, rt string) error { return nil },
		}

		err := rest.Call(t.Context(), sink,
			"https://api.example.com", "GET", "/api/test", nil, nil, nil, tok, httpCallOptions{})
		require.NoError(t, err)
		assert.Equal(t, int32(2), calls.Load(), "the request should be tried twice")
		assert.Equal(t, int32(1), refreshCalls.Load(), "refresh should fire exactly once")
		require.Len(t, auths, 2)
		assert.Equal(t, "token stale", auths[0], "first attempt uses the stale token")
		assert.Equal(t, "token fresh", auths[1], "retry uses the refreshed token")
	})

	t.Run("surfaces LoginRequiredError when the refresh itself fails", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		rest := newRESTClient(func(req *http.Request) (*http.Response, error) {
			calls.Add(1)
			return &http.Response{
				StatusCode: 401, Status: "401 Unauthorized",
				Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(errBody401)),
			}, nil
		})

		tok := &refreshableAPIAccessToken{
			accessToken:  "stale",
			refreshToken: "rt-revoked",
			refresh: func(_ context.Context, _ string) (string, time.Time, string, error) {
				return "", time.Time{}, "", errors.New("invalid_grant")
			},
			writeback: func(at string, _ time.Time, rt string) error { return nil },
		}

		err := rest.Call(t.Context(), sink,
			"https://api.example.com", "GET", "/api/test", nil, nil, nil, tok, httpCallOptions{})
		require.Error(t, err) //nolint:forbidigo // pre-existing
		var loginErr backenderr.LoginRequiredError
		assert.ErrorAs(t, err, &loginErr)
		assert.Equal(t, int32(1), calls.Load(), "no retry when the refresh attempt fails")
	})

	t.Run("plain (non-refreshable) tokens fall through to LoginRequiredError unchanged", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		rest := newRESTClient(func(req *http.Request) (*http.Response, error) {
			calls.Add(1)
			return &http.Response{
				StatusCode: 401, Status: "401 Unauthorized",
				Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(errBody401)),
			}, nil
		})

		err := rest.Call(t.Context(), sink,
			"https://api.example.com", "GET", "/api/test", nil, nil, nil,
			apiAccessToken("plain"), httpCallOptions{})
		require.Error(t, err) //nolint:forbidigo // pre-existing
		var loginErr backenderr.LoginRequiredError
		assert.ErrorAs(t, err, &loginErr)
		assert.Equal(t, int32(1), calls.Load())
	})

	t.Run("retries at most once even if the refreshed token is also rejected", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		rest := newRESTClient(func(req *http.Request) (*http.Response, error) {
			calls.Add(1)
			return &http.Response{
				StatusCode: 401, Status: "401 Unauthorized",
				Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(errBody401)),
			}, nil
		})

		var refreshCalls atomic.Int32
		tok := &refreshableAPIAccessToken{
			accessToken:  "stale",
			refreshToken: "rt",
			refresh: func(_ context.Context, _ string) (string, time.Time, string, error) {
				refreshCalls.Add(1)
				return "still-stale", time.Time{}, "rt", nil
			},
			writeback: func(at string, _ time.Time, rt string) error { return nil },
		}

		err := rest.Call(t.Context(), sink,
			"https://api.example.com", "GET", "/api/test", nil, nil, nil, tok, httpCallOptions{})
		require.Error(t, err) //nolint:forbidigo // pre-existing
		var loginErr backenderr.LoginRequiredError
		assert.ErrorAs(t, err, &loginErr)
		assert.Equal(t, int32(2), calls.Load(), "retry once, then surface")
		assert.Equal(t, int32(1), refreshCalls.Load(), "refresh fires only once even if retry still 401s")
	})

	t.Run("concurrent 401s dedupe to a single refresh-grant exchange", func(t *testing.T) {
		t.Parallel()

		// A Pulumi operation can fan out parallel API calls, so an expired access token may
		// come back as N concurrent 401s. The wrapper must dedupe into a single refresh
		// exchange rather than N.
		const N = 5

		rest := newRESTClient(func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("Authorization") == "token fresh" {
				return &http.Response{
					StatusCode: 200, Status: "200 OK",
					Header: http.Header{}, Body: io.NopCloser(bytes.NewReader([]byte(`{}`))),
				}, nil
			}
			return &http.Response{
				StatusCode: 401, Status: "401 Unauthorized",
				Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(errBody401)),
			}, nil
		})

		var refreshCalls atomic.Int32
		firstRefresh := make(chan struct{})
		releaseRefresh := make(chan struct{})

		tok := &refreshableAPIAccessToken{
			accessToken:  "stale",
			refreshToken: "rt",
			refresh: func(_ context.Context, _ string) (string, time.Time, string, error) {
				if refreshCalls.Add(1) == 1 {
					close(firstRefresh)
					<-releaseRefresh
				}
				return "fresh", time.Time{}, "rt", nil
			},
			writeback: func(_ string, _ time.Time, _ string) error { return nil },
		}

		results := make(chan error, N)
		for range N {
			go func() {
				results <- rest.Call(t.Context(), sink,
					"https://api.example.com", "GET", "/api/test", nil, nil, nil, tok, httpCallOptions{})
			}()
		}

		// Once the first goroutine is in refresh, give the rest a moment to queue on the wrapper's
		// mutex — no Go primitive surfaces "goroutine blocked on Mutex."
		<-firstRefresh
		time.Sleep(100 * time.Millisecond)
		close(releaseRefresh)

		for range N {
			require.NoError(t, <-results,
				"all concurrent callers should authenticate after the deduped refresh")
		}
		assert.Equal(t, int32(1), refreshCalls.Load(),
			"concurrent 401s must dedupe to a single /api/oauth/token call")
	})
}

//nolint:paralleltest //  subtests mutate the global otel tracer provider.
func TestDoCreatesPerAttemptSpans(t *testing.T) {
	t.Run("single successful request", func(t *testing.T) {
		recorder := tracetest.NewSpanRecorder()
		tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
		prev := otel.GetTracerProvider()
		otel.SetTracerProvider(tp)
		t.Cleanup(func() {
			otel.SetTracerProvider(prev)
		})

		client := &defaultHTTPClient{
			client: &http.Client{
				Transport: &errorTransport{
					roundTripFunc: func(req *http.Request) (*http.Response, error) {
						return &http.Response{
							StatusCode: 200,
							Status:     "200 OK",
							Body:       io.NopCloser(bytes.NewReader(nil)),
						}, nil
					},
				},
			},
		}

		req, err := http.NewRequest("GET", "https://api.example.com/test", nil)
		require.NoError(t, err)

		resp, err := client.Do(req, retryAllMethods)
		require.NoError(t, err)
		assert.Equal(t, 200, resp.StatusCode)

		tp.ForceFlush(t.Context())
		spans := recorder.Ended()

		// Should have an "HTTP attempt" span nested under an "HTTP request" span.
		attemptSpans := filterSpansByName(spans, "HTTP attempt")
		require.Len(t, attemptSpans, 1)
		assertSpanAttribute(t, attemptSpans[0], "http.attempt", int64(1))
		assertSpanAttribute(t, attemptSpans[0], "http.status_code", int64(200))
	})

	t.Run("retries on 500", func(t *testing.T) {
		recorder := tracetest.NewSpanRecorder()
		tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
		prev := otel.GetTracerProvider()
		otel.SetTracerProvider(tp)
		t.Cleanup(func() {
			otel.SetTracerProvider(prev)
		})

		var callCount atomic.Int32
		client := &defaultHTTPClient{
			client: &http.Client{
				Transport: &errorTransport{
					roundTripFunc: func(req *http.Request) (*http.Response, error) {
						n := callCount.Add(1)
						if n <= 2 {
							return &http.Response{
								StatusCode: 500,
								Status:     "500 Internal Server Error",
								Body:       io.NopCloser(bytes.NewReader(nil)),
							}, nil
						}
						return &http.Response{
							StatusCode: 200,
							Status:     "200 OK",
							Body:       io.NopCloser(bytes.NewReader(nil)),
						}, nil
					},
				},
			},
		}

		req, err := http.NewRequest("GET", "https://api.example.com/test", nil)
		require.NoError(t, err)

		resp, err := client.Do(req, retryAllMethods)
		require.NoError(t, err)
		assert.Equal(t, 200, resp.StatusCode)

		tp.ForceFlush(t.Context())
		spans := recorder.Ended()

		attemptSpans := filterSpansByName(spans, "HTTP attempt")
		require.Len(t, attemptSpans, 3, "expected 2 failed + 1 successful attempt")

		// Verify attempt numbers are sequential.
		for i, span := range attemptSpans {
			assertSpanAttribute(t, span, "http.attempt", int64(i+1))
		}
		// First two should have 500 status, last should have 200.
		assertSpanAttribute(t, attemptSpans[0], "http.status_code", int64(500))
		assertSpanAttribute(t, attemptSpans[1], "http.status_code", int64(500))
		assertSpanAttribute(t, attemptSpans[2], "http.status_code", int64(200))
	})

	t.Run("propagates each attempt span to the API", func(t *testing.T) {
		recorder := tracetest.NewSpanRecorder()
		tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
		prevProvider := otel.GetTracerProvider()
		prevPropagator := otel.GetTextMapPropagator()
		otel.SetTracerProvider(tp)
		otel.SetTextMapPropagator(propagation.TraceContext{})
		t.Cleanup(func() {
			otel.SetTracerProvider(prevProvider)
			otel.SetTextMapPropagator(prevPropagator)
		})

		var mu sync.Mutex
		var traceparents []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			traceparents = append(traceparents, r.Header.Get("traceparent"))
			if len(traceparents) == 1 {
				w.WriteHeader(http.StatusInternalServerError)
			}
		}))
		t.Cleanup(server.Close)

		pc := NewClient(server.URL, "", false, nil)
		require.NoError(t, pc.restCall(t.Context(), "GET", "/api/test", nil, nil, nil))

		require.NoError(t, tp.ForceFlush(t.Context()))
		attemptSpans := filterSpansByName(recorder.Ended(), "HTTP attempt")
		require.Len(t, attemptSpans, 2)
		expected := make([]string, 0, len(attemptSpans))
		for _, span := range attemptSpans {
			sc := span.SpanContext()
			expected = append(expected, fmt.Sprintf("00-%s-%s-01", sc.TraceID(), sc.SpanID()))
		}
		mu.Lock()
		defer mu.Unlock()
		assert.Equal(t, expected, traceparents)
	})

	t.Run("does not propagate to other hosts", func(t *testing.T) {
		prevProvider := otel.GetTracerProvider()
		prevPropagator := otel.GetTextMapPropagator()
		otel.SetTracerProvider(sdktrace.NewTracerProvider())
		otel.SetTextMapPropagator(propagation.TraceContext{})
		t.Cleanup(func() {
			otel.SetTracerProvider(prevProvider)
			otel.SetTextMapPropagator(prevPropagator)
		})

		var header http.Header
		other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			header = r.Header.Clone()
		}))
		t.Cleanup(other.Close)

		pc := NewClient("https://api.example.com", "", false, nil)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, other.URL, nil)
		require.NoError(t, err)
		resp, err := pc.restClient.HTTPClient().Do(req, retryNone)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())

		assert.Empty(t, header.Get("traceparent"))
	})
}

// TestNoTraceparentWithoutOTel checks that the CLI sends no trace context when OTel is not set up.
// A call to otel.SetTextMapPropagator changes the default global propagator for the rest of the
// process, so the check runs in a new test process.
func TestNoTraceparentWithoutOTel(t *testing.T) {
	t.Parallel()

	if os.Getenv("PULUMI_TEST_NO_OTEL") == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestNoTraceparentWithoutOTel$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), "PULUMI_TEST_NO_OTEL=1")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
		require.Contains(t, string(out), "--- PASS: TestNoTraceparentWithoutOTel")
		return
	}

	var header http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header = r.Header.Clone()
	}))
	t.Cleanup(server.Close)

	// A valid parent span context shows that the propagator, not a missing span, suppresses the header.
	ctx := trace.ContextWithRemoteSpanContext(t.Context(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    trace.TraceID{1},
		SpanID:     trace.SpanID{1},
		TraceFlags: trace.FlagsSampled,
	}))
	pc := NewClient(server.URL, "", false, nil)
	require.NoError(t, pc.restCall(ctx, "GET", "/api/test", nil, nil, nil))

	assert.Empty(t, header.Get("traceparent"))
}

func filterSpansByName(spans []sdktrace.ReadOnlySpan, name string) []sdktrace.ReadOnlySpan {
	var result []sdktrace.ReadOnlySpan
	for _, s := range spans {
		if s.Name() == name {
			result = append(result, s)
		}
	}
	return result
}

func assertSpanAttribute(t *testing.T, span sdktrace.ReadOnlySpan, key string, want int64) {
	t.Helper()
	for _, attr := range span.Attributes() {
		if string(attr.Key) == key {
			require.Equal(t, want, attr.Value.AsInt64(), "attribute %s", key)
			return
		}
	}
	require.Failf(t, "attribute not found", "attribute %q not found on span %q", key, span.Name())
}

func TestRetryWaitWarner(t *testing.T) {
	t.Parallel()

	mkRes := func(status int) *http.Response {
		return &http.Response{StatusCode: status, Header: http.Header{}}
	}

	t.Run("warns on long maintenance waits", func(t *testing.T) {
		t.Parallel()
		sink := &diag.MockSink{}
		w := &retryWaitWarner{diag: sink}
		w.onRetryWait(45*time.Second, mkRes(http.StatusServiceUnavailable))
		require.Len(t, sink.Messages[diag.Warning], 1)
		assert.Contains(t, sink.Messages[diag.Warning][0].Diag.Message, "unavailable")
		assert.Contains(t, sink.Messages[diag.Warning][0].Diag.Message, "retrying in 45s")
	})

	t.Run("warns on long rate-limit waits", func(t *testing.T) {
		t.Parallel()
		sink := &diag.MockSink{}
		w := &retryWaitWarner{diag: sink}
		w.onRetryWait(45*time.Second, mkRes(http.StatusTooManyRequests))
		require.Len(t, sink.Messages[diag.Warning], 1)
		assert.Contains(t, sink.Messages[diag.Warning][0].Diag.Message, "rate-limited")
	})

	t.Run("silent on short waits", func(t *testing.T) {
		t.Parallel()
		sink := &diag.MockSink{}
		w := &retryWaitWarner{diag: sink}
		w.onRetryWait(serverWaitWarningThreshold-time.Second, mkRes(http.StatusServiceUnavailable))
		assert.Empty(t, sink.Messages)
	})

	t.Run("warns once Retry-After: 0 waits reach the backoff cap", func(t *testing.T) {
		t.Parallel()
		sink := &diag.MockSink{}
		w := &retryWaitWarner{diag: sink}
		// With Retry-After: 0 the wait is the client backoff, which grows to maxRetryDelay and stays there.
		w.onRetryWait(maxRetryDelay, mkRes(http.StatusServiceUnavailable))
		require.Len(t, sink.Messages[diag.Warning], 1)
	})

	t.Run("repeat warnings are paced", func(t *testing.T) {
		t.Parallel()
		sink := &diag.MockSink{}
		clock := time.Unix(0, 0)
		w := &retryWaitWarner{diag: sink, now: func() time.Time { return clock }}
		for range 5 {
			w.onRetryWait(45*time.Second, mkRes(http.StatusServiceUnavailable))
		}
		require.Len(t, sink.Messages[diag.Warning], 1)

		clock = clock.Add(serverWaitRewarnInterval)
		w.onRetryWait(45*time.Second, mkRes(http.StatusServiceUnavailable))
		require.Len(t, sink.Messages[diag.Warning], 2)
	})

	t.Run("nil warner and nil sink are safe", func(t *testing.T) {
		t.Parallel()
		var w *retryWaitWarner
		w.onRetryWait(45*time.Second, mkRes(http.StatusServiceUnavailable))
		w = &retryWaitWarner{}
		w.onRetryWait(45*time.Second, mkRes(http.StatusServiceUnavailable))
	})
}

func TestDefaultHTTPClientServiceSignalsOnlyForAPIHost(t *testing.T) {
	t.Parallel()

	newServer := func(maintenanceRounds int) (*httptest.Server, *atomic.Int32) {
		var tries atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if int(tries.Add(1)) <= maintenanceRounds {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		t.Cleanup(server.Close)
		return server, &tries
	}

	t.Run("Pulumi Cloud API waits out maintenance past the retry budget", func(t *testing.T) {
		t.Parallel()

		server, tries := newServer(6)
		c := newDefaultHTTPClient(server.Client(), server.URL, nil)
		c.retryDelay = time.Millisecond
		req, err := http.NewRequest("GET", server.URL+"/api/user", nil)
		require.NoError(t, err)

		res, err := c.Do(req, retryAllMethods)
		require.NoError(t, err)
		defer res.Body.Close()

		assert.Equal(t, http.StatusOK, res.StatusCode)
		assert.Equal(t, int32(7), tries.Load())
	})

	t.Run("other hosts keep the bounded retry", func(t *testing.T) {
		t.Parallel()

		server, tries := newServer(10)
		c := newDefaultHTTPClient(server.Client(), "https://api.pulumi.example", nil)
		c.retryDelay = time.Millisecond
		req, err := http.NewRequest("GET", server.URL+"/template.tar.gz", nil)
		require.NoError(t, err)

		res, err := c.Do(req, retryAllMethods)
		require.NoError(t, err)
		defer res.Body.Close()

		assert.Equal(t, http.StatusServiceUnavailable, res.StatusCode)
		assert.Equal(t, int32(4), tries.Load())
	})
}

func TestForThirdPartyHostDropsAPIHost(t *testing.T) {
	t.Parallel()

	pc := NewClient("https://github.example/owner/repo/archive.tar.gz", "", false, nil).forThirdPartyHost()
	hc := pc.restClient.(*defaultRESTClient).client.(*defaultHTTPClient)
	assert.Empty(t, hc.apiHost, "a template host must not get the Pulumi Cloud retry signals or trace context")
}

func TestDefaultHTTPClientWarnsWhileWaitingOutMaintenance(t *testing.T) {
	t.Parallel()

	tries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		if tries == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	sink := &diag.MockSink{}
	client := newDefaultHTTPClient(server.Client(), server.URL, sink)
	client.warner.threshold = time.Millisecond
	req, err := http.NewRequest("GET", server.URL, nil)
	require.NoError(t, err)

	res, err := client.Do(req, retryGetMethod)
	require.NoError(t, err)
	defer res.Body.Close()

	assert.Equal(t, http.StatusOK, res.StatusCode)
	require.Len(t, sink.Messages[diag.Warning], 1)
	assert.Contains(t, sink.Messages[diag.Warning][0].Diag.Message, "unavailable")
	assert.Contains(t, sink.Messages[diag.Warning][0].Diag.Message, "retrying in 1s")
}
