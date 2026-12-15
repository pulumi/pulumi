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
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
)

const testCloudURL = "https://api.example.com"

type browserLoginResult struct {
	accessToken string
	err         error
}

func setupBrowserLoginTest(t *testing.T, opener func(string) error, timeout time.Duration) {
	ptesting.IsolateCredentials(t)
	t.Setenv(client.ConsoleDomainEnvVar, "")
	oldOpener, oldTimeout := openBrowser, agentBrowserLoginTimeout
	openBrowser, agentBrowserLoginTimeout = opener, timeout
	t.Cleanup(func() { openBrowser, agentBrowserLoginTimeout = oldOpener, oldTimeout })
}

func startBrowserLogin(ctx context.Context, cloudURL string) <-chan browserLoginResult {
	done := make(chan browserLoginResult, 1)
	go func() {
		account, err := loginWithBrowser(ctx, cloudURL, false, "pulumi", nil, true, display.Options{})
		var tok string
		if account != nil {
			tok = account.AccessToken
		}
		done <- browserLoginResult{tok, err}
	}()
	return done
}

func awaitBrowserLogin(t *testing.T, done <-chan browserLoginResult) browserLoginResult {
	select {
	case res := <-done:
		return res
	case <-time.After(10 * time.Second):
		require.FailNow(t, "loginWithBrowser did not return")
		return browserLoginResult{}
	}
}

func TestLoginWithBrowserAgentFailsFastWhenBrowserCannotOpen(t *testing.T) {
	setupBrowserLoginTest(t, func(string) error { return errors.New("no browser") }, time.Hour)
	t.Setenv("AI_AGENT", "claude-code")

	res := awaitBrowserLogin(t, startBrowserLogin(t.Context(), testCloudURL))

	require.ErrorIs(t, res.err, backenderr.LoginRequiredError{})
	assert.True(t, backenderr.IsAuthError(res.err), "want an auth error (exit code 3), got %v", res.err)
	assert.Contains(t, res.err.Error(), "could not open a web browser")
	assert.Contains(t, res.err.Error(), "PULUMI_ACCESS_TOKEN")
	assert.Contains(t, res.err.Error(), "https://app.example.com/user/settings/tokens")
}

func TestLoginWithBrowserAgentTimesOut(t *testing.T) {
	setupBrowserLoginTest(t, func(string) error { return nil }, 50*time.Millisecond)
	t.Setenv("AI_AGENT", "claude-code")

	res := awaitBrowserLogin(t, startBrowserLogin(t.Context(), testCloudURL))

	require.ErrorIs(t, res.err, backenderr.LoginRequiredError{})
	assert.True(t, backenderr.IsAuthError(res.err), "want an auth error (exit code 3), got %v", res.err)
	assert.Contains(t, res.err.Error(), "did not complete")
	assert.Contains(t, res.err.Error(), "PULUMI_ACCESS_TOKEN")
	assert.Contains(t, res.err.Error(), "https://app.example.com/user/settings/tokens")
}

func assertBrowserLoginWaitsUntilCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := startBrowserLogin(ctx, testCloudURL)

	select {
	case res := <-done:
		require.FailNow(t, "loginWithBrowser returned without an agent", "err: %v", res.err)
	case <-time.After(500 * time.Millisecond):
	}

	cancel()
	res := awaitBrowserLogin(t, done)
	require.ErrorIs(t, res.err, context.Canceled)
}

func TestLoginWithBrowserWithoutAgentWaitsWhenBrowserOpens(t *testing.T) {
	t.Setenv("AI_AGENT", "")
	setupBrowserLoginTest(t, func(string) error { return nil }, 10*time.Millisecond)
	assertBrowserLoginWaitsUntilCancelled(t)
}

func TestLoginWithBrowserWithoutAgentWaitsWhenBrowserCannotOpen(t *testing.T) {
	t.Setenv("AI_AGENT", "")
	setupBrowserLoginTest(t, func(string) error { return errors.New("no browser") }, 10*time.Millisecond)
	assertBrowserLoginWaitsUntilCancelled(t)
}

func TestLoginWithBrowserAgentCompletesOnCallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/api/user" {
			rw.WriteHeader(http.StatusNotFound)
			return
		}
		if req.Header.Get("Authorization") != "token callback-token" {
			rw.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = rw.Write([]byte(`{"githubLogin":"user","organizations":[]}`))
	}))
	t.Cleanup(server.Close)

	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	callbackStatus := make(chan int, 1)
	callback := func(loginURL string) error {
		u, err := url.Parse(loginURL)
		if err != nil {
			return err
		}
		q := u.Query()
		cb := url.URL{
			Scheme:   "http",
			Host:     "127.0.0.1:" + q.Get("cliSessionPort"),
			RawQuery: url.Values{"accessToken": {"callback-token"}, "nonce": {q.Get("cliSessionNonce")}}.Encode(),
		}
		go func() {
			resp, err := noRedirect.Get(cb.String())
			if err != nil {
				callbackStatus <- 0
				return
			}
			callbackStatus <- resp.StatusCode
			contract.IgnoreClose(resp.Body)
		}()
		return nil
	}
	setupBrowserLoginTest(t, callback, 5*time.Second)
	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv(client.ConsoleDomainEnvVar, "app.example.com")

	res := awaitBrowserLogin(t, startBrowserLogin(t.Context(), server.URL))

	require.NoError(t, res.err)
	assert.Equal(t, "callback-token", res.accessToken)
	assert.Equal(t, http.StatusTemporaryRedirect, <-callbackStatus)
}
