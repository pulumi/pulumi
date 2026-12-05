// Copyright 2016, Pulumi Corporation.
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

package httputil

import (
	"context"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func http2ServerAndClient(handler http.Handler) (*httptest.Server, *http.Client) {
	server := httptest.NewUnstartedServer(handler)
	server.EnableHTTP2 = true
	server.StartTLS()

	return server, server.Client()
}

// Test that DoWithRetry rewinds and resends the request body when retrying POSTs over HTTP/2.
func TestRetryPostHTTP2(t *testing.T) {
	t.Parallel()

	tries := 0
	handler := func(w http.ResponseWriter, r *http.Request) {
		tries++
		t.Logf("try %d", tries)

		assert.Equal(t, "HTTP/2.0", r.Proto)

		// Check that the body's content length matches the sent data.
		defer r.Body.Close()
		content, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		assert.Equal(t, strconv.Itoa(len(content)), r.Header.Get("Content-Length"))

		// Check the message matches.
		assert.Equal(t, string(content), "hello, server")

		// Fail the first try with 500, which will prompt a retry.
		switch tries {
		case 1:
			w.WriteHeader(500)
		default:
			w.WriteHeader(200)
		}
	}

	server, client := http2ServerAndClient(http.HandlerFunc(handler))

	req, err := http.NewRequest("POST", server.URL, strings.NewReader("hello, server"))
	require.NoError(t, err)

	res, err := DoWithRetry(req, client)
	require.NoError(t, err)
	defer res.Body.Close()

	// Check that the request succeeded on the second try.
	assert.Equal(t, 2, tries)
	assert.Equal(t, 200, res.StatusCode)
}

func TestRetry429NotRetriedUnderHandshakeTimeoutsOnly(t *testing.T) {
	t.Parallel()

	tries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	req, err := http.NewRequest("POST", server.URL, strings.NewReader("hello, server"))
	require.NoError(t, err)

	delay := time.Millisecond
	res, err := DoWithRetryOpts(req, server.Client(), RetryOpts{
		Delay:                 &delay,
		HandshakeTimeoutsOnly: true,
	})
	require.NoError(t, err)
	defer res.Body.Close()

	assert.Equal(t, 1, tries)
	assert.Equal(t, http.StatusTooManyRequests, res.StatusCode)
}

func TestRetry429Exhausted(t *testing.T) {
	t.Parallel()

	tries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	req, err := http.NewRequest("POST", server.URL, strings.NewReader("hello, server"))
	require.NoError(t, err)

	delay := time.Millisecond
	maxRetryCount := 3
	res, err := DoWithRetryOpts(req, server.Client(), RetryOpts{
		Delay:         &delay,
		MaxRetryCount: &maxRetryCount,
	})
	require.NoError(t, err)
	defer res.Body.Close()

	assert.Equal(t, 3, tries)
	assert.Equal(t, http.StatusTooManyRequests, res.StatusCode)
}

func TestRetry429HonorsRetryAfter(t *testing.T) {
	t.Parallel()

	tries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		if tries == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req, err := http.NewRequest("POST", server.URL, strings.NewReader("hello, server"))
	require.NoError(t, err)

	delay := time.Millisecond
	start := time.Now()
	res, err := DoWithRetryOpts(req, server.Client(), RetryOpts{Delay: &delay})
	require.NoError(t, err)
	defer res.Body.Close()

	assert.Equal(t, 2, tries)
	assert.Equal(t, http.StatusOK, res.StatusCode)
	assert.GreaterOrEqual(t, time.Since(start), time.Second)
}

func TestRetry429ContextCanceledDuringWait(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "20")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", server.URL, strings.NewReader("hello, server"))
	require.NoError(t, err)

	delay := time.Millisecond
	start := time.Now()
	_, err = DoWithRetryOpts(req, server.Client(), RetryOpts{Delay: &delay}) //nolint:bodyclose // no response on error
	require.Error(t, err)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 5*time.Second)
}

func TestRetryContextCanceledDuringBackoff(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", server.URL, strings.NewReader("hello, server"))
	require.NoError(t, err)

	delay := 10 * time.Second
	start := time.Now()
	_, err = DoWithRetryOpts(req, server.Client(), RetryOpts{Delay: &delay}) //nolint:bodyclose // no response on error
	require.Error(t, err)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 5*time.Second, "the backoff must not outlive the request context")
}

func TestRetry503MaintenanceRetriesBeyondMaxRetryCount(t *testing.T) {
	t.Parallel()

	tries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		if tries <= 6 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req, err := http.NewRequest("POST", server.URL, strings.NewReader("hello, server"))
	require.NoError(t, err)

	delay := time.Millisecond
	maxRetryCount := 3
	res, err := DoWithRetryOpts(req, server.Client(), RetryOpts{
		PulumiServiceSignals: true,
		Delay:                &delay,
		MaxRetryCount:        &maxRetryCount,
	})
	require.NoError(t, err)
	defer res.Body.Close()

	// 503s carrying Retry-After don't count against the retry budget.
	assert.Equal(t, 7, tries)
	assert.Equal(t, http.StatusOK, res.StatusCode)
}

func TestRetry503MaintenanceRoundsPreserveRetryBudget(t *testing.T) {
	t.Parallel()

	tries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		switch {
		case tries <= 5:
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusServiceUnavailable)
		case tries <= 7:
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer server.Close()

	req, err := http.NewRequest("POST", server.URL, strings.NewReader("hello, server"))
	require.NoError(t, err)

	delay := time.Millisecond
	maxRetryCount := 3
	res, err := DoWithRetryOpts(req, server.Client(), RetryOpts{
		PulumiServiceSignals: true,
		Delay:                &delay,
		MaxRetryCount:        &maxRetryCount,
	})
	require.NoError(t, err)
	defer res.Body.Close()

	// The full 5xx budget is still available after the maintenance rounds.
	assert.Equal(t, 8, tries)
	assert.Equal(t, http.StatusOK, res.StatusCode)
}

func TestRetry503HonorsRetryAfter(t *testing.T) {
	t.Parallel()

	tries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		if tries == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req, err := http.NewRequest("POST", server.URL, strings.NewReader("hello, server"))
	require.NoError(t, err)

	delay := 500 * time.Millisecond
	start := time.Now()
	res, err := DoWithRetryOpts(req, server.Client(), RetryOpts{Delay: &delay, PulumiServiceSignals: true})
	require.NoError(t, err)
	defer res.Body.Close()

	assert.Equal(t, 2, tries)
	assert.Equal(t, http.StatusOK, res.StatusCode)
	// The Retry-After delay replaces the 500ms client backoff rather than adding to it.
	elapsed := time.Since(start)
	assert.GreaterOrEqual(t, elapsed, time.Second)
	assert.Less(t, elapsed, time.Second+delay)
}

func TestRetry503NotRetriedUnderHandshakeTimeoutsOnly(t *testing.T) {
	t.Parallel()

	tries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	req, err := http.NewRequest("POST", server.URL, strings.NewReader("hello, server"))
	require.NoError(t, err)

	delay := time.Millisecond
	res, err := DoWithRetryOpts(req, server.Client(), RetryOpts{
		PulumiServiceSignals:  true,
		Delay:                 &delay,
		HandshakeTimeoutsOnly: true,
	})
	require.NoError(t, err)
	defer res.Body.Close()

	assert.Equal(t, 1, tries)
	assert.Equal(t, http.StatusServiceUnavailable, res.StatusCode)
}

func TestRetry503WithoutRetryAfterUsesBudget(t *testing.T) {
	t.Parallel()

	tries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	req, err := http.NewRequest("POST", server.URL, strings.NewReader("hello, server"))
	require.NoError(t, err)

	delay := time.Millisecond
	maxRetryCount := 3
	res, err := DoWithRetryOpts(req, server.Client(), RetryOpts{
		PulumiServiceSignals: true,
		Delay:                &delay,
		MaxRetryCount:        &maxRetryCount,
	})
	require.NoError(t, err)
	defer res.Body.Close()

	assert.Equal(t, 3, tries)
	assert.Equal(t, http.StatusServiceUnavailable, res.StatusCode)
}

func TestRetry503ContextCanceledDuringWait(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "20")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", server.URL, strings.NewReader("hello, server"))
	require.NoError(t, err)

	delay := time.Millisecond
	start := time.Now()
	opts := RetryOpts{Delay: &delay, PulumiServiceSignals: true}
	_, err = DoWithRetryOpts(req, server.Client(), opts) //nolint:bodyclose // no response on error
	require.Error(t, err)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 5*time.Second)
}

func TestRetryHeaderTrueMakesRetryableUnderHandshakeTimeoutsOnly(t *testing.T) {
	t.Parallel()

	tries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		if tries == 1 {
			w.Header().Set("X-Pulumi-Should-Retry", "true")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req, err := http.NewRequest("POST", server.URL, strings.NewReader("hello, server"))
	require.NoError(t, err)

	delay := time.Millisecond
	res, err := DoWithRetryOpts(req, server.Client(), RetryOpts{
		PulumiServiceSignals:  true,
		Delay:                 &delay,
		HandshakeTimeoutsOnly: true,
	})
	require.NoError(t, err)
	defer res.Body.Close()

	assert.Equal(t, 2, tries)
	assert.Equal(t, http.StatusOK, res.StatusCode)
}

func TestRetryHeaderFalseSuppresses5xxRetry(t *testing.T) {
	t.Parallel()

	tries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		w.Header().Set("X-Pulumi-Should-Retry", "false")
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	req, err := http.NewRequest("POST", server.URL, strings.NewReader("hello, server"))
	require.NoError(t, err)

	delay := time.Millisecond
	res, err := DoWithRetryOpts(req, server.Client(), RetryOpts{Delay: &delay, PulumiServiceSignals: true})
	require.NoError(t, err)
	defer res.Body.Close()

	assert.Equal(t, 1, tries)
	assert.Equal(t, http.StatusInternalServerError, res.StatusCode)
}

func TestRetryHeaderFalseSuppresses429Retry(t *testing.T) {
	t.Parallel()

	tries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		w.Header().Set("X-Pulumi-Should-Retry", "false")
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	req, err := http.NewRequest("POST", server.URL, strings.NewReader("hello, server"))
	require.NoError(t, err)

	delay := time.Millisecond
	res, err := DoWithRetryOpts(req, server.Client(), RetryOpts{Delay: &delay, PulumiServiceSignals: true})
	require.NoError(t, err)
	defer res.Body.Close()

	assert.Equal(t, 1, tries)
	assert.Equal(t, http.StatusTooManyRequests, res.StatusCode)
}

func TestRetryHeaderTrueOnNonServerErrorStillBudgeted(t *testing.T) {
	t.Parallel()

	tries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		w.Header().Set("X-Pulumi-Should-Retry", "true")
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()

	req, err := http.NewRequest("POST", server.URL, strings.NewReader("hello, server"))
	require.NoError(t, err)

	delay := time.Millisecond
	maxRetryCount := 3
	res, err := DoWithRetryOpts(req, server.Client(), RetryOpts{
		PulumiServiceSignals: true,
		Delay:                &delay,
		MaxRetryCount:        &maxRetryCount,
	})
	require.NoError(t, err)
	defer res.Body.Close()

	// A confused server sending should-retry on a non-5xx can't loop us forever.
	assert.Equal(t, 3, tries)
	assert.Equal(t, http.StatusBadRequest, res.StatusCode)
}

func TestRetryHeaderIgnoredOnSuccess(t *testing.T) {
	t.Parallel()

	tries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		w.Header().Set("X-Pulumi-Should-Retry", "true")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req, err := http.NewRequest("POST", server.URL, strings.NewReader("hello, server"))
	require.NoError(t, err)

	delay := time.Millisecond
	res, err := DoWithRetryOpts(req, server.Client(), RetryOpts{Delay: &delay, PulumiServiceSignals: true})
	require.NoError(t, err)
	defer res.Body.Close()

	assert.Equal(t, 1, tries)
	assert.Equal(t, http.StatusOK, res.StatusCode)
}

func TestRetryAfterDelay(t *testing.T) {
	t.Parallel()

	now := time.Now()
	mk := func(value string) *http.Response {
		res := &http.Response{Header: http.Header{}}
		if value != "" {
			res.Header.Set("Retry-After", value)
		}
		return res
	}

	assert.Equal(t, time.Duration(0), retryAfterDelay(mk(""), now))
	assert.Equal(t, 2*time.Second, retryAfterDelay(mk("2"), now))
	assert.Equal(t, time.Duration(0), retryAfterDelay(mk("0"), now))
	assert.Equal(t, time.Duration(0), retryAfterDelay(mk("-3"), now))
	assert.Equal(t, time.Duration(0), retryAfterDelay(mk("garbage"), now))
	assert.Equal(t, maxRetryAfterDelay, retryAfterDelay(mk("3000"), now))

	// HTTP-date form. The date has second precision, so allow rounding slack.
	future := mk(now.Add(5 * time.Second).UTC().Format(http.TimeFormat))
	assert.InDelta(t, 5, retryAfterDelay(future, now).Seconds(), 1.1)
	past := mk(now.Add(-5 * time.Second).UTC().Format(http.TimeFormat))
	assert.Equal(t, time.Duration(0), retryAfterDelay(past, now))
}

func TestRetryAfterHeaderDelay(t *testing.T) {
	t.Parallel()

	now := time.Now()
	mk := func(value string) *http.Response {
		res := &http.Response{Header: http.Header{}}
		if value != "" {
			res.Header.Set("Retry-After", value)
		}
		return res
	}

	check := func(value string, wantDelay time.Duration, wantOK bool) {
		delay, ok := retryAfterHeaderDelay(mk(value), now)
		assert.Equal(t, wantOK, ok, "value %q", value)
		assert.Equal(t, wantDelay, delay, "value %q", value)
	}

	check("", 0, false)
	check("garbage", 0, false)
	check("-3", 0, false)
	check("0", 0, true)
	check("2", 2*time.Second, true)
	// The uncapped form is what 503 maintenance waits use.
	check("3000", 3000*time.Second, true)
	// More seconds than a Duration holds saturates rather than wrapping.
	check("9223372036", 9223372036*time.Second, true)
	check("9223372037", time.Duration(math.MaxInt64), true)
	check("99999999999999999999", time.Duration(math.MaxInt64), true)

	// HTTP-date form, second precision.
	future := mk(now.Add(5 * time.Second).UTC().Format(http.TimeFormat))
	delay, ok := retryAfterHeaderDelay(future, now)
	assert.True(t, ok)
	assert.InDelta(t, 5, delay.Seconds(), 1.1)
	// A date in the past is valid per RFC 9110 and means "retry now".
	past := mk(now.Add(-5 * time.Second).UTC().Format(http.TimeFormat))
	delay, ok = retryAfterHeaderDelay(past, now)
	assert.True(t, ok)
	assert.Equal(t, time.Duration(0), delay)
}

func TestRetryOnRetryWaitCalledForServerDirectedWaits(t *testing.T) {
	t.Parallel()

	for _, status := range []int{http.StatusServiceUnavailable, http.StatusTooManyRequests} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			t.Parallel()

			tries := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				tries++
				if tries == 1 {
					w.Header().Set("Retry-After", "1")
					w.WriteHeader(status)
					return
				}
				w.WriteHeader(http.StatusOK)
			}))
			defer server.Close()

			req, err := http.NewRequest("POST", server.URL, strings.NewReader("hello, server"))
			require.NoError(t, err)

			type waitCall struct {
				wait   time.Duration
				status int
			}
			var calls []waitCall
			delay := time.Millisecond
			res, err := DoWithRetryOpts(req, server.Client(), RetryOpts{
				PulumiServiceSignals: true,
				Delay:                &delay,
				OnRetryWait: func(wait time.Duration, res *http.Response) {
					calls = append(calls, waitCall{wait: wait, status: res.StatusCode})
				},
			})
			require.NoError(t, err)
			defer res.Body.Close()

			assert.Equal(t, http.StatusOK, res.StatusCode)
			require.Len(t, calls, 1)
			// A maintenance wait replaces the client backoff; a rate-limit wait is followed by it.
			want := time.Second
			if status == http.StatusTooManyRequests {
				want += delay
			}
			assert.Equal(t, want, calls[0].wait)
			assert.Equal(t, status, calls[0].status)
		})
	}
}

func TestRetryOnRetryWaitCalledForZeroRetryAfter(t *testing.T) {
	t.Parallel()

	tries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		if tries <= 3 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req, err := http.NewRequest("GET", server.URL, nil)
	require.NoError(t, err)

	var waits []time.Duration
	delay := time.Millisecond
	res, err := DoWithRetryOpts(req, server.Client(), RetryOpts{
		PulumiServiceSignals: true,
		Delay:                &delay,
		OnRetryWait: func(wait time.Duration, _ *http.Response) {
			waits = append(waits, wait)
		},
	})
	require.NoError(t, err)
	defer res.Body.Close()

	// A zero Retry-After still waits out the client backoff, the caller hears about every round, and the reported
	// wait tracks the backoff as it grows (default 1.5x).
	assert.Equal(t, []time.Duration{time.Millisecond, 1500 * time.Microsecond, 2250 * time.Microsecond}, waits)
}

func TestRetry503RetryAfterBoundedWithoutPulumiServiceSignals(t *testing.T) {
	t.Parallel()

	tries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", server.URL, nil)
	require.NoError(t, err)

	res, err := DoWithRetry(req, server.Client())
	require.NoError(t, err)
	defer res.Body.Close()

	assert.Equal(t, 5, tries)
	assert.Equal(t, http.StatusServiceUnavailable, res.StatusCode)
}

func TestRetryHeaderIgnoredWithoutPulumiServiceSignals(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name                  string
		status                int
		retryAfter            string
		handshakeTimeoutsOnly bool
	}{
		{name: "true on a 400", status: http.StatusBadRequest},
		{name: "true on a non-idempotent 503", status: http.StatusServiceUnavailable, handshakeTimeoutsOnly: true},
		{
			name: "true on a non-idempotent 503 with Retry-After", status: http.StatusServiceUnavailable,
			retryAfter: "0", handshakeTimeoutsOnly: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			tries := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				tries++
				w.Header().Set("X-Pulumi-Should-Retry", "true")
				if c.retryAfter != "" {
					w.Header().Set("Retry-After", c.retryAfter)
				}
				w.WriteHeader(c.status)
			}))
			defer server.Close()

			req, err := http.NewRequest("POST", server.URL, strings.NewReader("hello, server"))
			require.NoError(t, err)

			delay := time.Millisecond
			res, err := DoWithRetryOpts(req, server.Client(), RetryOpts{
				Delay:                 &delay,
				HandshakeTimeoutsOnly: c.handshakeTimeoutsOnly,
			})
			require.NoError(t, err)
			defer res.Body.Close()

			assert.Equal(t, 1, tries)
			assert.Equal(t, c.status, res.StatusCode)
		})
	}
}

func TestRetry503MaintenanceGivesUpPastWaitBudget(t *testing.T) {
	t.Parallel()

	newServer := func(retryAfter string) (*httptest.Server, *int) {
		tries := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tries++
			if tries > 100 {
				w.WriteHeader(http.StatusOK)
				return
			}
			w.Header().Set("Retry-After", retryAfter)
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		t.Cleanup(server.Close)
		return server, &tries
	}

	run := func(server *httptest.Server) (*http.Response, error) {
		req, err := http.NewRequest("GET", server.URL, nil)
		require.NoError(t, err)
		delay := time.Millisecond
		return DoWithRetryOpts(req, server.Client(), RetryOpts{
			PulumiServiceSignals: true,
			Delay:                &delay,
			Backoff:              new(1.0),
			maxMaintenanceWait:   5 * time.Millisecond,
		})
	}

	t.Run("cumulative waits", func(t *testing.T) {
		t.Parallel()
		server, tries := newServer("0")
		res, err := run(server)
		assert.Nil(t, res)
		assert.ErrorIs(t, err, errMaintenanceTooLong)
		assert.ErrorContains(t, err, "longer than the CLI will wait")
		assert.Equal(t, 6, *tries)
	})

	t.Run("a single wait past the budget", func(t *testing.T) {
		t.Parallel()
		server, tries := newServer("1")
		start := time.Now()
		res, err := run(server)
		assert.Nil(t, res)
		assert.ErrorIs(t, err, errMaintenanceTooLong)
		assert.Equal(t, 1, *tries)
		assert.Less(t, time.Since(start), time.Second, "gives up without waiting")
	})
}
