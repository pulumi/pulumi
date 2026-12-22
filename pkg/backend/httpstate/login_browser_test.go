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
	"net"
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
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
)

const testCloudURL = "https://api.example.com"

var noRedirectClient = &http.Client{
	Timeout: 5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

type browserLoginResult struct {
	accessToken string
	err         error
}

// setupBrowserLoginTest isolates credentials and replaces the browser, the prompt and the agent timeout. An
// interactive session answers the login prompt with <ENTER>, choosing the browser.
func setupBrowserLoginTest(t *testing.T, interactive bool, opener func(string) error, timeout time.Duration) {
	ptesting.IsolateCredentials(t)
	oldOpener, oldTimeout := openBrowser, agentBrowserLoginTimeout
	oldInteractive, oldRead := isInteractive, readConsoleNoEcho
	openBrowser, agentBrowserLoginTimeout = opener, timeout
	isInteractive = func() bool { return interactive }
	readConsoleNoEcho = func(string) (string, error) { return "", nil }
	t.Cleanup(func() {
		openBrowser, agentBrowserLoginTimeout = oldOpener, oldTimeout
		isInteractive, readConsoleNoEcho = oldInteractive, oldRead
	})
}

func startLogin(ctx context.Context, cloudURL string) <-chan browserLoginResult {
	done := make(chan browserLoginResult, 1)
	go func() {
		account, err := NewLoginManager().Login(ContextWithoutAgentSignup(ctx), cloudURL, false, "pulumi",
			"Pulumi Cloud", nil, true, display.Options{Color: colors.Never})
		var tok string
		if account != nil {
			tok = account.AccessToken
		}
		done <- browserLoginResult{tok, err}
	}()
	return done
}

func awaitLogin(t *testing.T, done <-chan browserLoginResult) browserLoginResult {
	select {
	case res := <-done:
		return res
	case <-time.After(10 * time.Second):
		require.FailNow(t, "Login did not return")
		return browserLoginResult{}
	}
}

const (
	retryWithWait = "If they can open a link on this machine, run this login again with `--wait 3m`. It prints " +
		"a URL straight away and keeps waiting, so run it in the background and give them the URL."
	checkBeforeRetry = "The person may still be signing in or signing up in the browser. Check with them before " +
		"running this login again: a new login starts over, and the earlier link will not finish it. "
	retryAfterTimeout       = checkBeforeRetry + "Add `--wait 5m` to wait longer."
	retryAfterRequestedWait = checkBeforeRetry + "Pass a longer `--wait` to wait longer."
)

func requireBrowserLoginIncomplete(t *testing.T, err error, reason, tokensURL, retry string) {
	incomplete, ok := errors.AsType[backenderr.BrowserLoginIncompleteError](err)
	require.True(t, ok, "want a BrowserLoginIncompleteError, got %v", err)
	assert.True(t, backenderr.IsAuthError(err), "want an auth error (exit code 3)")
	assert.NotErrorIs(t, err, backenderr.LoginRequiredError{})
	assert.Equal(t, reason+".\n\n"+
		"Ask the person you are working with to run `pulumi login` in their own terminal, "+
		"or to set PULUMI_ACCESS_TOKEN in this environment to an access token created at:\n\n"+
		"    "+tokensURL+"\n\n"+retry, incomplete.Message)
}

func TestLoginNonInteractiveAgentFailsFastWhenBrowserCannotOpen(t *testing.T) {
	setupBrowserLoginTest(t, false, func(string) error { return errors.New("no browser") }, time.Hour)
	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv(client.ConsoleDomainEnvVar, "")

	res := awaitLogin(t, startLogin(t.Context(), testCloudURL))

	requireBrowserLoginIncomplete(t, res.err, "could not open a web browser to log in",
		"https://app.example.com/user/settings/tokens", retryWithWait)
}

func TestLoginNonInteractiveAgentTokensURLUsesConsoleDomain(t *testing.T) {
	setupBrowserLoginTest(t, false, func(string) error { return errors.New("no browser") }, time.Hour)
	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv(client.ConsoleDomainEnvVar, "console.pulumi.internal.example")

	res := awaitLogin(t, startLogin(t.Context(), "https://pulumi.internal.example"))

	requireBrowserLoginIncomplete(t, res.err, "could not open a web browser to log in",
		"https://console.pulumi.internal.example/user/settings/tokens", retryWithWait)
}

func TestLoginNonInteractiveAgentTimesOutAndClosesListener(t *testing.T) {
	ports := make(chan string, 1)
	opener := func(loginURL string) error {
		u, err := url.Parse(loginURL)
		if err != nil {
			return err
		}
		ports <- u.Query().Get("cliSessionPort")
		return nil
	}
	setupBrowserLoginTest(t, false, opener, 50*time.Millisecond)
	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv(client.ConsoleDomainEnvVar, "")

	res := awaitLogin(t, startLogin(t.Context(), testCloudURL))

	requireBrowserLoginIncomplete(t, res.err, "login in the browser did not complete within 50ms",
		"https://app.example.com/user/settings/tokens", retryAfterTimeout)
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+<-ports, time.Second)
	if err == nil {
		contract.IgnoreClose(conn)
	}
	var opErr *net.OpError
	require.ErrorAs(t, err, &opErr, "the callback port should be closed after the login gives up")
}

func TestLoginNonInteractiveAgentWithWaitKeepsWaitingWhenBrowserCannotOpen(t *testing.T) {
	setupBrowserLoginTest(t, false, func(string) error { return errors.New("no browser") }, time.Hour)
	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv(client.ConsoleDomainEnvVar, "")

	ctx := ContextWithBrowserLoginWait(t.Context(), 300*time.Millisecond)
	start := time.Now()
	res := awaitLogin(t, startLogin(ctx, testCloudURL))

	assert.GreaterOrEqual(t, time.Since(start), 300*time.Millisecond, "the login should wait, not fail at once")
	requireBrowserLoginIncomplete(t, res.err, "login in the browser did not complete within 300ms",
		"https://app.example.com/user/settings/tokens", retryAfterRequestedWait)
}

func TestLoginNonInteractiveAgentWithWaitReplacesTheDefaultTimeout(t *testing.T) {
	setupBrowserLoginTest(t, false, func(string) error { return nil }, time.Hour)
	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv(client.ConsoleDomainEnvVar, "")

	res := awaitLogin(t, startLogin(ContextWithBrowserLoginWait(t.Context(), 50*time.Millisecond), testCloudURL))

	requireBrowserLoginIncomplete(t, res.err, "login in the browser did not complete within 50ms",
		"https://app.example.com/user/settings/tokens", retryAfterRequestedWait)
}

func assertLoginWaitsUntilCancelled(t *testing.T) {
	assertLoginWithContextWaitsUntilCancelled(t, t.Context())
}

func assertLoginWithContextWaitsUntilCancelled(t *testing.T, parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	done := startLogin(ctx, testCloudURL)

	select {
	case res := <-done:
		require.FailNow(t, "Login returned while a person was at the prompt", "err: %v", res.err)
	case <-time.After(500 * time.Millisecond):
	}

	cancel()
	res := awaitLogin(t, done)
	require.ErrorIs(t, res.err, context.Canceled)
}

func TestLoginInteractiveWithAgentEnvWaitsWhenBrowserOpens(t *testing.T) {
	setupBrowserLoginTest(t, true, func(string) error { return nil }, 10*time.Millisecond)
	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv(client.ConsoleDomainEnvVar, "")

	assertLoginWaitsUntilCancelled(t)
}

func TestLoginInteractiveWithAgentEnvWaitsWhenBrowserCannotOpen(t *testing.T) {
	setupBrowserLoginTest(t, true, func(string) error { return errors.New("no browser") }, 10*time.Millisecond)
	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv(client.ConsoleDomainEnvVar, "")

	assertLoginWaitsUntilCancelled(t)
}

func TestLoginInteractiveIgnoresRequestedWait(t *testing.T) {
	setupBrowserLoginTest(t, true, func(string) error { return nil }, 10*time.Millisecond)
	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv(client.ConsoleDomainEnvVar, "")

	assertLoginWithContextWaitsUntilCancelled(t, ContextWithBrowserLoginWait(t.Context(), 50*time.Millisecond))
}

func TestLoginNonInteractiveAgentCompletesOnCallback(t *testing.T) {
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
			resp, err := noRedirectClient.Get(cb.String())
			if err != nil {
				callbackStatus <- 0
				return
			}
			callbackStatus <- resp.StatusCode
			contract.IgnoreClose(resp.Body)
		}()
		return nil
	}
	setupBrowserLoginTest(t, false, callback, 5*time.Second)
	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv(client.ConsoleDomainEnvVar, "app.example.com")

	res := awaitLogin(t, startLogin(t.Context(), server.URL))

	require.NoError(t, res.err)
	assert.Equal(t, "callback-token", res.accessToken)
	assert.Equal(t, http.StatusTemporaryRedirect, <-callbackStatus)
}

func TestServeBrowserLoginServerAnswersCallbacksNobodyReceives(t *testing.T) {
	t.Parallel()

	l, err := net.Listen("tcp", "127.0.0.1:")
	require.NoError(t, err)
	t.Cleanup(func() { contract.IgnoreClose(l) })
	c := make(chan string, 1)
	go serveBrowserLoginServer(l, "nonce", "https://app.example.com/welcome/cli", c)

	for range 2 {
		resp, err := noRedirectClient.Get("http://" + l.Addr().String() + "/?accessToken=tok&nonce=nonce")
		require.NoError(t, err)
		contract.IgnoreClose(resp.Body)
		assert.Equal(t, http.StatusTemporaryRedirect, resp.StatusCode)
	}
}
