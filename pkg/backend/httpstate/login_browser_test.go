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
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/pkg/browser"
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
	oldOpener, oldTimeout, oldGrace := openBrowser, agentBrowserLoginTimeout, browserOpenGrace
	oldInteractive, oldRead := isInteractive, readConsoleNoEcho
	openBrowser, agentBrowserLoginTimeout = opener, timeout
	isInteractive = func() bool { return interactive }
	readConsoleNoEcho = func(string) (string, error) { return "", nil }
	t.Cleanup(func() {
		openBrowser, agentBrowserLoginTimeout, browserOpenGrace = oldOpener, oldTimeout, oldGrace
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
	retryWithTimeout = "If they can open a link on this machine, run this login again with `--timeout 5m`. It " +
		"prints a URL straight away and keeps waiting, so run it in the background and give them the URL."
	retryAfterTimeout = "The person may still be signing in or signing up in the browser. Check with them before " +
		"running this login again: a new login starts over, and the earlier link will not finish it. " +
		"Pass a longer `--timeout` to wait longer."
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
		"https://app.example.com/user/settings/tokens", retryWithTimeout)
}

func TestLoginNonInteractiveAgentTokensURLUsesConsoleDomain(t *testing.T) {
	setupBrowserLoginTest(t, false, func(string) error { return errors.New("no browser") }, time.Hour)
	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv(client.ConsoleDomainEnvVar, "console.pulumi.internal.example")

	res := awaitLogin(t, startLogin(t.Context(), "https://pulumi.internal.example"))

	requireBrowserLoginIncomplete(t, res.err, "could not open a web browser to log in",
		"https://console.pulumi.internal.example/user/settings/tokens", retryWithTimeout)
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

func TestLoginNonInteractiveAgentWithTimeoutKeepsWaitingWhenBrowserCannotOpen(t *testing.T) {
	setupBrowserLoginTest(t, false, func(string) error { return errors.New("no browser") }, time.Hour)
	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv(client.ConsoleDomainEnvVar, "")

	ctx := ContextWithBrowserLoginTimeout(t.Context(), 300*time.Millisecond)
	start := time.Now()
	var res browserLoginResult
	out := captureStdout(t, func() { res = awaitLogin(t, startLogin(ctx, testCloudURL)) })

	assert.Contains(t, out, "We couldn't launch your web browser for some reason. Please visit:\n\n"+
		"https://app.example.com/cli-login?")
	assert.GreaterOrEqual(t, time.Since(start), 300*time.Millisecond, "the login should wait, not fail at once")
	requireBrowserLoginIncomplete(t, res.err, "login in the browser did not complete within 300ms",
		"https://app.example.com/user/settings/tokens", retryAfterTimeout)
}

func TestLoginNonInteractiveAgentTimeoutReplacesTheDefault(t *testing.T) {
	setupBrowserLoginTest(t, false, func(string) error { return nil }, time.Hour)
	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv(client.ConsoleDomainEnvVar, "")

	res := awaitLogin(t, startLogin(ContextWithBrowserLoginTimeout(t.Context(), 50*time.Millisecond), testCloudURL))

	requireBrowserLoginIncomplete(t, res.err, "login in the browser did not complete within 50ms",
		"https://app.example.com/user/settings/tokens", retryAfterTimeout)
}

func assertLoginWaitsUntilCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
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

func TestLoginInteractiveHonorsTimeout(t *testing.T) {
	setupBrowserLoginTest(t, true, func(string) error { return nil }, time.Hour)
	t.Setenv(client.ConsoleDomainEnvVar, "")

	res := awaitLogin(t, startLogin(ContextWithBrowserLoginTimeout(t.Context(), 50*time.Millisecond), testCloudURL))

	require.EqualError(t, res.err, "login in the browser did not complete within 50ms; "+
		"run the login again, with a longer `--timeout` if you need more time")
	assert.True(t, backenderr.IsAuthError(res.err), "want an auth error (exit code 3)")
}

// captureStdout returns what run prints to stdout.
func captureStdout(t *testing.T, run func()) string {
	r, w, err := os.Pipe()
	require.NoError(t, err)
	old := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = old }()
	run()
	require.NoError(t, w.Close())
	out, err := io.ReadAll(r)
	require.NoError(t, err)
	return string(out)
}

func TestLoginNonInteractiveAgentPrintsLinkWhenBrowserOpens(t *testing.T) {
	var loginURL string
	setupBrowserLoginTest(t, false, func(u string) error { loginURL = u; return nil }, 200*time.Millisecond)
	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv(client.ConsoleDomainEnvVar, "")

	var res browserLoginResult
	out := captureStdout(t, func() { res = awaitLogin(t, startLogin(t.Context(), testCloudURL)) })

	require.ErrorContains(t, res.err, "login in the browser did not complete within 200ms")
	require.Contains(t, loginURL, "cliSessionNonce=")
	assert.Contains(t, out, "We've launched your web browser")
	assert.Contains(t, out, loginURL)
	assert.Contains(t, out, "Waiting up to 200ms for login to complete.")
}

func TestLoginInteractiveDoesNotPrintLinkWhenBrowserOpens(t *testing.T) {
	setupBrowserLoginTest(t, true, func(string) error { return nil }, time.Hour)
	t.Setenv(client.ConsoleDomainEnvVar, "")

	out := captureStdout(t, func() { assertLoginWaitsUntilCancelled(t) })

	assert.Contains(t, out, "We've launched your web browser to complete the login process.\n\n"+
		"Waiting for login to complete...\n")
	assert.NotContains(t, out, "cliSessionNonce")
}

func TestLoginInteractiveSlowBrowserPrintsNothingExtra(t *testing.T) {
	setupBrowserLoginTest(t, true, func(string) error { time.Sleep(200 * time.Millisecond); return nil }, time.Hour)
	browserOpenGrace = 10 * time.Millisecond
	t.Setenv(client.ConsoleDomainEnvVar, "")

	out := captureStdout(t, func() { assertLoginWaitsUntilCancelled(t) })

	assert.NotContains(t, out, "taking a while")
	assert.Contains(t, out, "We've launched your web browser to complete the login process.\n\n"+
		"Waiting for login to complete...\n")
}

func TestLoginNonInteractiveAgentTimesOutWhileBrowserOpenerHangs(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	setupBrowserLoginTest(t, false, func(string) error { <-release; return nil }, 300*time.Millisecond)
	browserOpenGrace = 10 * time.Millisecond
	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv(client.ConsoleDomainEnvVar, "")

	var res browserLoginResult
	out := captureStdout(t, func() { res = awaitLogin(t, startLogin(t.Context(), testCloudURL)) })

	requireBrowserLoginIncomplete(t, res.err, "login in the browser did not complete within 300ms",
		"https://app.example.com/user/settings/tokens", retryAfterTimeout)
	assert.Contains(t, out, "give them this link to open on this machine:\n\nhttps://app.example.com/cli-login?",
		"a slow opener should not hide the link")
}

func TestLoginNonInteractiveAgentKeepsWaitingWhenSlowOpenerFails(t *testing.T) {
	setupBrowserLoginTest(t, false, func(string) error {
		time.Sleep(100 * time.Millisecond)
		return errors.New("no browser")
	}, 400*time.Millisecond)
	browserOpenGrace = 10 * time.Millisecond
	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv(client.ConsoleDomainEnvVar, "")

	var res browserLoginResult
	out := captureStdout(t, func() { res = awaitLogin(t, startLogin(t.Context(), testCloudURL)) })

	requireBrowserLoginIncomplete(t, res.err, "login in the browser did not complete within 400ms",
		"https://app.example.com/user/settings/tokens", retryAfterTimeout)
	assert.Contains(t, out, "The web browser command failed. If the person can't see the login page, "+
		"give them the link above.")
}

func TestLoginNonInteractiveAgentBrowserDoesNotInheritOutput(t *testing.T) {
	oldOut, oldErr := browser.Stdout, browser.Stderr
	t.Cleanup(func() { browser.Stdout, browser.Stderr = oldOut, oldErr })
	var stdout, stderr io.Writer
	setupBrowserLoginTest(t, false, func(string) error {
		stdout, stderr = browser.Stdout, browser.Stderr
		return nil
	}, 200*time.Millisecond)
	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv(client.ConsoleDomainEnvVar, "")

	res := awaitLogin(t, startLogin(t.Context(), testCloudURL))

	require.ErrorContains(t, res.err, "login in the browser did not complete within 200ms")
	assert.Nil(t, stdout)
	assert.Nil(t, stderr)
}

func TestFormatTimeout(t *testing.T) {
	t.Parallel()

	for d, want := range map[time.Duration]string{
		5 * time.Minute:         "5m",
		90 * time.Second:        "1m30s",
		10 * time.Second:        "10s",
		time.Hour:               "1h",
		90 * time.Minute:        "1h30m",
		time.Hour + time.Second: "1h0m1s",
	} {
		assert.Equal(t, want, formatTimeout(d))
	}
}

// finishLoginInBrowser returns an opener that completes the login as the console does, by calling the CLI back with a
// token, and sends the status of that callback to status.
func finishLoginInBrowser(status chan<- int) func(string) error {
	return func(loginURL string) error {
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
				status <- 0
				return
			}
			status <- resp.StatusCode
			contract.IgnoreClose(resp.Body)
		}()
		return nil
	}
}

func TestLoginTimeoutCoversAccountLookup(t *testing.T) {
	for _, interactive := range []bool{false, true} {
		t.Run(fmt.Sprintf("interactive=%t", interactive), func(t *testing.T) {
			release := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
				select {
				case <-release:
				case <-req.Context().Done():
				}
			}))
			t.Cleanup(server.Close)
			t.Cleanup(func() { close(release) })
			setupBrowserLoginTest(t, interactive, finishLoginInBrowser(make(chan int, 1)), time.Hour)
			if !interactive {
				t.Setenv("AI_AGENT", "claude-code")
			}
			t.Setenv(client.ConsoleDomainEnvVar, "app.example.com")

			ctx := ContextWithBrowserLoginTimeout(t.Context(), 500*time.Millisecond)
			res := awaitLogin(t, startLogin(ctx, server.URL))

			require.EqualError(t, res.err, "the browser login finished, but the account details did not load before "+
				"the 500ms timeout; run the login again")
			assert.True(t, backenderr.IsAuthError(res.err), "want an auth error (exit code 3)")
		})
	}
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
	setupBrowserLoginTest(t, false, finishLoginInBrowser(callbackStatus), 5*time.Second)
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
