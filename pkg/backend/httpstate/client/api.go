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

package client

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/go-querystring/query"
	"github.com/opentracing/opentracing-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/pulumi/pulumi/pkg/v3/auth/credentialhelper"
	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
	"github.com/pulumi/pulumi/pkg/v3/util/tracing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/httputil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
	"github.com/pulumi/pulumi/sdk/v3/go/common/version"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

const (
	apiRequestLogLevel       = 10 // log level for logging API requests and responses
	apiRequestDetailLogLevel = 11 // log level for logging extra details about API requests and responses
)

// Pulumi service Accept header version history.
//
// The CLI advertises its API capabilities to the service by setting the
// `Accept: application/vnd.pulumi+N` header on every request. Each increment
// reflects a CLI capability the service can rely on, gating response shape or
// behavior accordingly. Keep this table in sync with the matching version block
// in pulumi-service `cmd/service/api/rest/request.go` — the integers are a
// shared contract across both repos.
//
// To add a new capability: bump `currentAPIVersion` and append a row to the
// table below.
//
// CLI Ver. API Ver. Description
// -------- -------- -----------
//
//	pre-1.0     0    Initial API version.
//	  v15.3     1    New /user/stacks response type.
//	 v16.07     2    CLI sends "rich update events" during an update.
//	v0.16.2     3    /user/stacks returns project name; /stacks routes accept project name.
//	 v1.1.1     4    Policy as Code support.
//	 v1.5.0     5    renew_lease takes the update token instead of the user access token.
//	v1.13.1     6    PAC config support.
//	 v3.3.2     7    CLI sets required headers when uploading policy packs via pre-signed URL.
//	 v3.9.0     8    CLI handles paginated /user/stacks responses.
//	 v3.233     9    SecretValue tolerance: CLI decodes the explicit
//	                 {"isSecret": bool, "value": "..."} object form in addition
//	                 to the legacy heterogeneous form (bare string when not
//	                 secret, {"secret": "..."} when secret). Tolerant decoder
//	                 added in https://github.com/pulumi/pulumi/pull/22699.
const currentAPIVersion = 9

// acceptAPIVersionHeader is the rendered `Accept` header value sent on every
// request to the Pulumi service. See `currentAPIVersion`.
var acceptAPIVersionHeader = fmt.Sprintf("application/vnd.pulumi+%d", currentAPIVersion)

// AcceptAPIVersion returns the API version value added to the `Accept` header of every request.
func AcceptAPIVersion() string {
	return acceptAPIVersionHeader
}

// userAgentCommand and userAgentAIAgent are written once in the cobra root's
// PersistentPreRunE before any HTTP-issuing goroutine is spawned, then read
// from any goroutine making an API request. The single-writer-before-readers
// pattern means no synchronization is needed.
var (
	userAgentCommand string
	userAgentAIAgent string
)

// SetUserAgentCommand sets the running CLI command appended to UserAgent as `cmd=...`.
func SetUserAgentCommand(command string) {
	userAgentCommand = sanitizeUserAgentToken(command)
}

// SetUserAgentAIAgent sets the detected AI agent appended to UserAgent as `agent=...`.
func SetUserAgentAIAgent(agent string) {
	userAgentAIAgent = sanitizeUserAgentToken(agent)
}

func sanitizeUserAgentToken(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == ' ' || r == '\t':
			return '-'
		case r == '(' || r == ')' || r == ';':
			return -1
		case r < '!' || r > '~':
			return -1
		}
		return r
	}, strings.TrimSpace(s))
}

func UserAgent() string {
	var extras strings.Builder
	if userAgentCommand != "" {
		extras.WriteString("; cmd=")
		extras.WriteString(userAgentCommand)
	}
	if userAgentAIAgent != "" {
		extras.WriteString("; agent=")
		extras.WriteString(userAgentAIAgent)
	}
	return fmt.Sprintf("pulumi-cli/1 (%s; %s%s)", version.Version, runtime.GOOS, extras.String())
}

// StackIdentifier is the set of data needed to identify a Pulumi Cloud stack.
type StackIdentifier struct {
	Owner   string
	Project string
	Stack   tokens.StackName
}

func (s StackIdentifier) String() string {
	return fmt.Sprintf("%s/%s/%s", s.Owner, s.Project, s.Stack)
}

// UpdateIdentifier is the set of data needed to identify an update to a Pulumi Cloud stack.
type UpdateIdentifier struct {
	StackIdentifier

	UpdateKind apitype.UpdateKind
	UpdateID   string
}

// accessTokenKind is enumerates the various types of access token used with the Pulumi API. These kinds correspond
// directly to the "method" piece of an HTTP `Authorization` header.
type accessTokenKind string

const (
	// accessTokenKindAPIToken denotes a standard Pulumi API token.
	accessTokenKindAPIToken accessTokenKind = "token"
	// accessTokenKindUpdateToken denotes an update lease token.
	accessTokenKindUpdateToken accessTokenKind = "update-token"
)

// accessToken is an abstraction over the two different kinds of access tokens used by the Pulumi API.
type accessToken interface {
	Kind() accessTokenKind
	Get(ctx context.Context) (string, error)
}

// refreshable is the opt-in interface for access tokens that can renew themselves when the server
// rejects the current value with 401. defaultRESTClient.Call type-asserts on this after a 401 and,
// if the assertion succeeds, calls Refresh once and retries the request before surfacing
// LoginRequiredError. prevAccessToken is the access token the caller sent on the failed request;
// if it no longer matches the wrapper's current token, another caller has already refreshed and
// Refresh returns nil without contacting the server.
type refreshable interface {
	Refresh(ctx context.Context, prevAccessToken string) error
}

type httpCallOptions struct {
	// RetryPolicy defines the policy for retrying requests by httpClient.Do.
	//
	// By default, only GET requests are retried.
	RetryPolicy retryPolicy

	// GzipCompress compresses the request using gzip before sending it.
	GzipCompress bool

	// Header is any additional headers to add to the request.
	Header http.Header

	// ErrorResponse is an optional response body for errors.
	ErrorResponse any

	// SkipDecodeErrors, when true, makes pulumiAPICall skip the 401/429/4xx/5xx
	// typed-error classification.
	// The caller is responsible for inspecting status, reading the body, and
	// closing it. The body read/decode/close is still handled by passing
	// **http.Response to Call's respObj — this only controls error decoding.
	SkipDecodeErrors bool
}

// apiAccessToken is an implementation of accessToken for Pulumi API tokens (i.e. tokens of kind
// accessTokenKindAPIToken)
type apiAccessToken string

func (apiAccessToken) Kind() accessTokenKind {
	return accessTokenKindAPIToken
}

func (t apiAccessToken) Get(_ context.Context) (string, error) {
	return string(t), nil
}

// refreshableAPIAccessToken is an apiAccessToken that can renew itself via the OAuth refresh-token
// grant (RFC 6749 §6) when the current access token expires. defaultRESTClient.Call type-asserts
// on the refreshable interface after a 401 and calls Refresh once before falling through to
// LoginRequiredError.
//
// The refresh and writeback callbacks are decoupled so the type stays free of dependencies on the
// Pulumi service client and credential storage: callers wire the wrapper into client.NewClient by
// closing over Client.RefreshAccessToken and workspace.StoreAccount respectively.
type refreshableAPIAccessToken struct {
	mu sync.Mutex
	// accessToken is the current short-lived bearer; sent on every request.
	accessToken string
	// refreshToken is the long-lived credential exchanged at /api/oauth/token for a fresh
	// access token. Held off the request path and only ever passed to the refresh callback.
	refreshToken string
	// refresh exchanges refreshToken for a new access token. Empty newRefreshToken /
	// zero accessTokenExpiresAt means the server did not supply that field; the
	// wrapper keeps the existing value.
	refresh func(ctx context.Context, refreshToken string) (
		accessToken string, accessTokenExpiresAt time.Time, newRefreshToken string, err error)
	// writeback persists the refreshed credentials. Called with the wrapper's lock held
	// so the in-memory and on-disk views can't diverge under concurrent refreshes.
	writeback func(accessToken string, accessTokenExpiresAt time.Time, refreshToken string) error
}

func (*refreshableAPIAccessToken) Kind() accessTokenKind {
	return accessTokenKindAPIToken
}

func (t *refreshableAPIAccessToken) Get(_ context.Context) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.accessToken, nil
}

func (t *refreshableAPIAccessToken) Refresh(ctx context.Context, prevAccessToken string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	// If another caller already refreshed while we were queued for the lock, the in-memory
	// access token has advanced past the one we sent — bail without burning another grant.
	if t.accessToken != prevAccessToken {
		return nil
	}
	newAT, expiresAt, newRT, err := t.refresh(ctx, t.refreshToken)
	if err != nil {
		return err
	}
	t.accessToken = newAT
	if newRT != "" {
		t.refreshToken = newRT
	}
	return t.writeback(t.accessToken, expiresAt, t.refreshToken)
}

// UpdateTokenSource allows the API client to request tokens for an in-progress update as near as possible to the
// actual API call (e.g. after marshaling, etc.).
type UpdateTokenSource interface {
	GetToken(ctx context.Context) (string, error)
}

type updateTokenStaticSource string

func (t updateTokenStaticSource) GetToken(_ context.Context) (string, error) {
	return string(t), nil
}

// updateToken is an implementation of accessToken for update lease tokens (i.e. tokens of kind
// accessTokenKindUpdateToken)
type updateToken struct {
	source UpdateTokenSource
}

func updateAccessToken(source UpdateTokenSource) updateToken {
	return updateToken{source: source}
}

func (updateToken) Kind() accessTokenKind {
	return accessTokenKindUpdateToken
}

func (t updateToken) Get(ctx context.Context) (string, error) {
	return t.source.GetToken(ctx)
}

// retryPolicy defines the policy for retrying requests by httpClient.Do.
type retryPolicy int

const (
	// retryNone indicates that no retry should be attempted.
	retryNone retryPolicy = iota - 1

	// retryGetMethod indicates that only GET requests should be retried.
	//
	// This is the default retry policy.
	retryGetMethod // == 0

	// retryAllMethods indicates that all requests should be retried.
	retryAllMethods
)

func (p retryPolicy) String() string {
	switch p {
	case retryNone:
		return "none"
	case retryGetMethod:
		return "get"
	case retryAllMethods:
		return "all"
	default:
		return fmt.Sprintf("retryPolicy(%d)", p)
	}
}

func (p retryPolicy) shouldRetry(req *http.Request) bool {
	switch p {
	case retryNone:
		return false
	case retryGetMethod:
		return req.Method == http.MethodGet
	case retryAllMethods:
		return true
	default:
		contract.Failf("unknown retry policy: %v", p)
		return false // unreachable
	}
}

// httpClient is an HTTP client abstraction, used by defaultRESTClient.
type httpClient interface {
	Do(req *http.Request, policy retryPolicy) (*http.Response, error)
}

// tracingTransport wraps an http.RoundTripper to create a span for each individual HTTP attempt,
// making retries visible in traces. Requests to apiHost carry the context of the attempt span.
type tracingTransport struct {
	base    http.RoundTripper
	apiHost string
	attempt int
}

func (t *tracingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.attempt++
	ctx := req.Context()
	tracer := otel.Tracer("pulumi-cli")
	ctx, span := cmdutil.StartSpan(ctx, tracer, "HTTP attempt",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.Int("http.attempt", t.attempt),
			attribute.String("http.method", req.Method),
			attribute.String("http.url", req.URL.String()),
		))
	defer span.End()

	// A RoundTripper must not modify the caller's request, so clone it before the headers change.
	req = req.Clone(ctx)
	if req.URL.Host == t.apiHost {
		otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(req.Header))
	}
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
		span.RecordError(err)
	} else {
		span.SetAttributes(attribute.Int("http.status_code", resp.StatusCode))
		if resp.StatusCode >= 400 {
			span.SetStatus(codes.Error, resp.Status)
		} else {
			span.SetStatus(codes.Ok, "")
		}
	}
	return resp, err
}

// defaultHTTPClient is an implementation of httpClient that provides a basic implementation of Do
// using the specified *http.Client, with retry support.
type defaultHTTPClient struct {
	client *http.Client
	// apiHost is the host of the Pulumi Cloud API. Only requests to this host carry the trace context and
	// honor the service's retry signals.
	apiHost string
	warner  *retryWaitWarner
	// retryDelay overrides the initial retry delay (1s) when non-zero.
	retryDelay time.Duration
}

const (
	maxRetryDelay = 30 * time.Second
	// serverWaitWarningThreshold equals the backoff cap, so a maintenance 503 with Retry-After: 0, whose waits
	// are the client backoff, still warns once the backoff reaches the cap.
	serverWaitWarningThreshold = maxRetryDelay
	serverWaitRewarnInterval   = time.Minute
)

// retryWaitWarner tells the user when the service makes the client wait at least serverWaitWarningThreshold
// to retry, during maintenance or rate limiting, at most once per serverWaitRewarnInterval across a client's
// requests.
type retryWaitWarner struct {
	diag diag.Sink
	// threshold overrides serverWaitWarningThreshold when non-zero.
	threshold time.Duration
	// now overrides time.Now when non-nil.
	now func() time.Time

	mu       sync.Mutex
	lastWarn time.Time
}

func (w *retryWaitWarner) onRetryWait(wait time.Duration, res *http.Response) {
	if w == nil || w.diag == nil {
		return
	}
	threshold := w.threshold
	if threshold == 0 {
		threshold = serverWaitWarningThreshold
	}
	if wait < threshold {
		return
	}
	now := time.Now
	if w.now != nil {
		now = w.now
	}
	t := now()
	w.mu.Lock()
	if !w.lastWarn.IsZero() && t.Sub(w.lastWarn) < serverWaitRewarnInterval {
		w.mu.Unlock()
		return
	}
	w.lastWarn = t
	w.mu.Unlock()

	cause := "the service is temporarily unavailable"
	if res.StatusCode != http.StatusServiceUnavailable {
		cause = "the request was rate-limited"
	}
	w.diag.Warningf(diag.Message("" /*urn*/, fmt.Sprintf("%s; retrying in %v... ^C to stop", cause, wait)))
}

func (c *defaultHTTPClient) Do(req *http.Request, policy retryPolicy) (*http.Response, error) {
	ctx := credentialhelper.WithOperation(req.Context())
	requestSpan, ctx := opentracing.StartSpanFromContext(
		ctx,
		"HTTP request",
		opentracing.Tag{Key: "method", Value: req.Method},
		opentracing.Tag{Key: "url", Value: req.URL},
		opentracing.Tag{Key: "retry", Value: policy.String()},
	)
	defer requestSpan.Finish()

	tracer := otel.Tracer("pulumi-cli")
	ctx, otelSpan := cmdutil.StartSpan(ctx, tracer, "HTTP request",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("http.method", req.Method),
			attribute.String("http.url", req.URL.String()),
			attribute.String("http.retry", policy.String()),
		))
	defer otelSpan.End()

	req = req.WithContext(ctx)

	// Add a User-Agent header to distinguish the pulumi CLI from other clients.
	req.Header.Set("User-Agent", UserAgent())

	// Wrap the transport to get per-attempt spans.
	transport := c.client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	tracingClient := *c.client
	tracingClient.Transport = &tracingTransport{base: transport, apiHost: c.apiHost}

	// Wait 1s before retrying on failure. Then increase by 2x until the
	// maximum delay is reached. Stop after maxRetryCount requests have
	// been made, except that the Pulumi Cloud API's maintenance 503s are
	// waited out for up to two hours (for non-retryable requests, only
	// when it also sends X-Pulumi-Should-Retry: true).
	delay := time.Second
	if c.retryDelay != 0 {
		delay = c.retryDelay
	}
	opts := httputil.RetryOpts{
		Delay:    &delay,
		Backoff:  new(2.0),
		MaxDelay: new(maxRetryDelay),

		MaxRetryCount:         new(4),
		HandshakeTimeoutsOnly: !policy.shouldRetry(req),
		// Only the Pulumi Cloud API speaks this contract; presigned S3 URLs and other hosts sent
		// through this client keep the bounded retry.
		PulumiServiceSignals: c.apiHost != "" && req.URL.Host == c.apiHost,
		OnRetryWait:          c.warner.onRetryWait,
	}
	return httputil.DoWithRetryOpts(req, &tracingClient, opts)
}

// pulumiAPICall makes an HTTP request to the Pulumi API.
func pulumiAPICall(ctx context.Context,
	requestSpan opentracing.Span,
	d diag.Sink, client httpClient, cloudAPI, method, path string, body []byte,
	tok accessToken, opts httpCallOptions,
) (string, *http.Response, error) {
	// Normalize URL components
	cloudAPI = strings.TrimSuffix(cloudAPI, "/")
	path = cleanPath(path)

	url := fmt.Sprintf("%s%s", cloudAPI, path)
	var bodyReader io.Reader
	if opts.GzipCompress {
		// If we're being asked to compress the payload, go ahead and do it here to an intermediate buffer.
		//
		// If this becomes a performance bottleneck, we may want to consider marshaling json directly to this
		// gzip.Writer instead of marshaling to a byte array and compressing it to another buffer.
		logging.V(apiRequestDetailLogLevel).Infoln("compressing payload using gzip")
		var buf bytes.Buffer
		writer := gzip.NewWriter(&buf)
		defer contract.IgnoreClose(writer)
		if _, err := writer.Write(body); err != nil {
			return "", nil, fmt.Errorf("compressing payload: %w", err)
		}

		// gzip.Writer will not actually write anything unless it is flushed,
		//  and it will not actually write the GZip footer unless it is closed. (Close also flushes)
		// Without this, the compressed bytes do not decompress properly e.g. in python.
		if err := writer.Close(); err != nil {
			return "", nil, fmt.Errorf("closing compressed payload: %w", err)
		}

		logging.V(apiRequestDetailLogLevel).Infof("gzip compression ratio: %f, original size: %d bytes",
			float64(len(body))/float64(len(buf.Bytes())), len(body))
		bodyReader = &buf
	} else {
		bodyReader = bytes.NewReader(body)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return "", nil, fmt.Errorf("creating new HTTP request: %w", err)
	}

	// Set the content type: all of our input here is JSON.
	req.Header.Set("Content-Type", "application/json")

	// Set headers from the incoming options.
	maps.Copy(req.Header, opts.Header)

	// Advertise the API capabilities this CLI supports. See the version-history
	// table above `currentAPIVersion`.
	req.Header.Add("Accept", acceptAPIVersionHeader)

	// Apply credentials if provided.
	creds, err := tok.Get(ctx)
	if err != nil {
		return "", nil, fmt.Errorf("fetching credentials: %w", err)
	}
	if creds != "" {
		req.Header.Set("Authorization", fmt.Sprintf("%s %s", tok.Kind(), creds))
	}

	tracingOptions := tracing.OptionsFromContext(ctx)
	if tracingOptions.PropagateSpans {
		carrier := opentracing.HTTPHeadersCarrier(req.Header)
		if err = requestSpan.Tracer().Inject(requestSpan.Context(), opentracing.HTTPHeaders, carrier); err != nil {
			logging.Errorf("injecting tracing headers: %v", err)
		}
	}
	if tracingOptions.TracingHeader != "" {
		req.Header.Set("X-Pulumi-Tracing", tracingOptions.TracingHeader)
	}

	// Opt-in to accepting gzip-encoded responses from the service.
	req.Header.Add("Accept-Encoding", "gzip")
	if opts.GzipCompress {
		// If we're sending something that's gzipped, set that header too.
		req.Header.Set("Content-Encoding", "gzip")
	}

	logging.V(apiRequestLogLevel).Infof("Making Pulumi API call: %s", url)
	if logging.V(apiRequestDetailLogLevel).Enabled() {
		logging.V(apiRequestDetailLogLevel).Infof(
			"Pulumi API call details (%s): headers=%v; body=%v", url, req.Header, string(body))
	}

	resp, err := client.Do(req, opts.RetryPolicy)
	if err != nil {
		// Don't wrap *apitype.ErrorResponse.
		if _, ok := err.(*apitype.ErrorResponse); ok {
			return "", nil, err
		}
		return "", nil, fmt.Errorf("performing HTTP request: %w", err)
	}
	logging.V(apiRequestLogLevel).Infof("Pulumi API call response code (%s): %v", url, resp.Status)

	requestSpan.SetTag("responseCode", resp.Status)

	if opts.SkipDecodeErrors {
		return url, resp, nil
	}

	if warningHeader, ok := resp.Header["X-Pulumi-Warning"]; ok {
		for _, warning := range warningHeader {
			d.Warningf(diag.RawMessage("", warning))
		}
	}

	// Provide a better error if using an authenticated call without having logged in first.
	if resp.StatusCode == 401 && tok.Kind() == accessTokenKindAPIToken && creds == "" {
		return "", nil, backenderr.ErrLoginRequired
	}

	// Provide a better error if rate-limit is exceeded(429: Too Many Requests)
	if resp.StatusCode == 429 {
		return "", nil, errors.New("pulumi service: request rate-limit exceeded")
	}

	// For 4xx and 5xx failures, attempt to provide better diagnostics about what may have gone wrong.
	if resp.StatusCode >= 400 && resp.StatusCode <= 599 {
		// 4xx and 5xx responses should be of type ErrorResponse. See if we can unmarshal as that
		// type, and if not just return the raw response text.
		respBody, err := readBody(resp)
		if err != nil {
			return "", nil, fmt.Errorf("API call failed (%s), could not read response: %w", resp.Status, err)
		}
		reqID := ""
		if resp.StatusCode >= 500 {
			reqID = resp.Header.Get("X-Pulumi-Request-ID")
		}
		err = decodeError(respBody, resp.StatusCode, opts, reqID)
		if resp.StatusCode == 403 {
			err = backenderr.ForbiddenError{Err: err}
		}

		if resp.StatusCode == 401 {
			loginErr := backenderr.LoginRequiredError{}
			if errResp, ok := errors.AsType[*apitype.ErrorResponse](err); ok {
				for _, e := range errResp.Errors {
					if e.ErrorType == errorTypeAccountLocked {
						return "", nil, backenderr.AccountLockedError{Message: errResp.Message}
					}
				}
				for _, e := range errResp.Errors {
					if (e.ErrorType == "saml_reauth_required" || e.ErrorType == "saml_login_required") && e.Attribute != nil {
						if u := CloudConsoleURL(cloudAPI, "signin", "sso", *e.Attribute, "reauth"); u != "" {
							loginErr.ReauthURL = u
						}
						break
					}
				}
			}
			return "", nil, loginErr
		}

		return "", nil, err
	}

	return url, resp, nil
}

// errorTypeAccountLocked is the ErrorType Pulumi Cloud sends with a 401 for a user whose account is locked.
const errorTypeAccountLocked apitype.ErrorType = "account_locked"

// forgetLockedAccount removes the stored credentials for cloudURL, as `pulumi logout` does, if they hold one of
// accessTokens: the token Pulumi Cloud just rejected because its user's account is locked, or the token it was
// refreshed from.
func forgetLockedAccount(cloudURL string, accessTokens ...string) {
	holds := func(account workspace.Account, err error) bool {
		return err == nil && account.AccessToken != "" && slices.Contains(accessTokens, account.AccessToken)
	}
	var err error
	switch {
	case holds(workspace.GetAccount(cloudURL)):
		err = workspace.DeleteAccount(cloudURL)
	case workspace.AgentCredentialsFallbackEnabled() && holds(workspace.GetAgentAccount(cloudURL)):
		err = workspace.DeleteAgentAccount(cloudURL)
	default:
		return
	}
	if err != nil {
		slog.Info("removing credentials for locked account", "cloudURL", cloudURL, "err", err)
		return
	}
	slog.Info("removed credentials for locked account", "cloudURL", cloudURL)
}

func decodeError(respBody []byte, statusCode int, opts httpCallOptions, reqID string) error {
	if opts.ErrorResponse != nil {
		if err := json.Unmarshal(respBody, opts.ErrorResponse); err == nil {
			return opts.ErrorResponse.(error)
		}
	}

	var errResp apitype.ErrorResponse
	if err := json.Unmarshal(respBody, &errResp); err != nil {
		errResp.Code = statusCode
		errResp.Message = strings.TrimSpace(string(respBody))
	}
	if reqID != "" {
		errResp.Message = fmt.Sprintf("%s (Request ID: %s)", errResp.Message, reqID)
	}
	return &errResp
}

// restClient is an abstraction for calling the Pulumi REST API.
type restClient interface {
	HTTPClient() httpClient

	Call(ctx context.Context, diag diag.Sink, cloudAPI, method, path string, queryObj, reqObj,
		respObj any, tok accessToken, opts httpCallOptions) error
}

// defaultRESTClient is the default implementation for calling the Pulumi REST API.
type defaultRESTClient struct {
	client httpClient
}

// HTTPClient returns the HTTP client for this REST client.
func (c *defaultRESTClient) HTTPClient() httpClient {
	return c.client
}

// Call calls the Pulumi REST API marshalling reqObj to JSON and using that as
// the request body (use nil for GETs), and if successful, marshalling the responseObj
// as JSON and storing it in respObj (use nil for NoContent). The error return type might
// be an instance of apitype.ErrorResponse, in which case will have the response code.
func (c *defaultRESTClient) Call(ctx context.Context, diag diag.Sink, cloudAPI, method, path string, queryObj, reqObj,
	respObj any, tok accessToken, opts httpCallOptions,
) error {
	requestSpan, ctx := opentracing.StartSpanFromContext(ctx, getEndpointName(method, path),
		opentracing.Tag{Key: "method", Value: method},
		opentracing.Tag{Key: "path", Value: path},
		opentracing.Tag{Key: "api", Value: cloudAPI},
		opentracing.Tag{Key: "retry", Value: opts.RetryPolicy.String()})
	defer requestSpan.Finish()

	tracer := otel.Tracer("pulumi-cli")
	ctx, otelSpan := cmdutil.StartSpan(ctx, tracer, getEndpointName(method, path),
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("http.method", method),
			attribute.String("http.url", cloudAPI+path),
			attribute.String("http.retry", opts.RetryPolicy.String()),
		))
	defer otelSpan.End()

	// Compute query string from query object
	querystring := ""
	if queryObj != nil {
		queryValues, err := query.Values(queryObj)
		if err != nil {
			return fmt.Errorf("marshalling query object as JSON: %w", err)
		}
		query := queryValues.Encode()
		if len(query) > 0 {
			querystring = "?" + query
		}
	}

	// Compute request body from request object
	var reqBody []byte
	var err error
	if reqObj != nil {
		// Send verbatim if already marshalled. This is
		// important when sending indented JSON is needed.
		if raw, ok := reqObj.(json.RawMessage); ok {
			reqBody = []byte(raw)
		} else {
			reqBody, err = json.Marshal(reqObj)
			if err != nil {
				return fmt.Errorf("marshalling request object as JSON: %w", err)
			}
		}
	}

	// Make API call. If the access token can refresh itself and the server rejects it with
	// LoginRequiredError, refresh once and retry — this lets agent CLIs survive routine access-token
	// expiry without bouncing back through a human-driven login. Snapshot the access token before
	// the send so we can tell Refresh which one we used; concurrent 401s thereby dedupe to one
	// refresh instead of N.
	sentAccessToken, _ := tok.Get(ctx)
	initialAccessToken := sentAccessToken
	url, resp, err := pulumiAPICall(
		ctx, requestSpan, diag, c.client, cloudAPI, method, path+querystring, reqBody, tok, opts)
	if err != nil && errors.Is(err, backenderr.LoginRequiredError{}) {
		if r, ok := tok.(refreshable); ok {
			refreshErr := r.Refresh(ctx, sentAccessToken)
			if refreshErr == nil {
				sentAccessToken, _ = tok.Get(ctx)
				url, resp, err = pulumiAPICall(
					ctx, requestSpan, diag, c.client, cloudAPI, method, path+querystring, reqBody, tok, opts)
			} else if _, locked := errors.AsType[backenderr.AccountLockedError](refreshErr); locked {
				err = refreshErr
			}
		}
	}
	if _, ok := errors.AsType[backenderr.AccountLockedError](err); ok && tok.Kind() == accessTokenKindAPIToken {
		forgetLockedAccount(cloudAPI, initialAccessToken, sentAccessToken)
	}
	if err != nil {
		otelSpan.RecordError(err)
		otelSpan.SetStatus(codes.Error, err.Error())
		return err
	}

	otelSpan.SetAttributes(attribute.Int("http.status_code", resp.StatusCode))
	if resp.StatusCode >= 400 {
		otelSpan.SetStatus(codes.Error, resp.Status)
	} else {
		otelSpan.SetStatus(codes.Ok, "")
	}

	switch respObj := respObj.(type) {
	case **http.Response:
		*respObj = resp
		return nil
	case *io.ReadCloser:
		*respObj, err = bodyIntoReader(resp)
		return err
	}

	// Read API response
	respBody, err := readBody(resp)
	if err != nil {
		return fmt.Errorf("reading response from API: %w", err)
	}
	if logging.V(apiRequestDetailLogLevel).Enabled() {
		logging.V(apiRequestDetailLogLevel).Infof("Pulumi API call response body (%s): %v", url, string(respBody))
	}

	if respObj != nil {
		switch respObj := respObj.(type) {
		case *[]byte:
			// Return the raw bytes of the response body.
			*respObj = respBody
		case []byte:
			return errors.New("Can't unmarshal response body to []byte. Try *[]byte")
		default:
			// Else, unmarshal as JSON.
			if err = json.Unmarshal(respBody, respObj); err != nil {
				return fmt.Errorf("unmarshalling response object: %w", err)
			}
		}
	}

	return nil
}

// readBody reads the contents of an http.Response into a byte array, returning an error if one occurred while in the
// process of doing so. readBody uses the Content-Encoding of the response to pick the correct reader to use.
func readBody(resp *http.Response) ([]byte, error) {
	reader, err := bodyIntoReader(resp)
	defer contract.IgnoreClose(resp.Body)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(reader)
}

func bodyIntoReader(resp *http.Response) (io.ReadCloser, error) {
	contentEncoding, ok := resp.Header["Content-Encoding"]
	if !ok {
		// No header implies that there's no additional encoding on this response.
		return resp.Body, nil
	}

	if len(contentEncoding) > 1 {
		// We only know how to deal with gzip. We can't handle additional encodings layered on top of it.
		return nil, fmt.Errorf("can't handle content encodings %v", contentEncoding)
	}

	switch contentEncoding[0] {
	case "x-gzip":
		// The HTTP/1.1 spec recommends we treat x-gzip as an alias of gzip.
		fallthrough
	case "gzip":
		logging.V(apiRequestDetailLogLevel).Infoln("decompressing gzipped response from service")
		reader, err := gzip.NewReader(resp.Body)
		if reader != nil {
			defer contract.IgnoreClose(reader)
		}
		if err != nil {
			return nil, fmt.Errorf("reading gzip-compressed body: %w", err)
		}

		return reader, nil
	default:
		return nil, fmt.Errorf("unrecognized encoding %s", contentEncoding[0])
	}
}

// gzipReadCloser wraps a gzip.Reader so closing the wrapper closes both the
// gzip stream and the underlying response body. Used by Call when the caller
// passes a **http.Response — the body needs to outlive Call's stack frame, so
// bodyIntoReader's defer-close pattern doesn't apply.
type gzipReadCloser struct {
	gzip *gzip.Reader
	body io.ReadCloser
}

func (g *gzipReadCloser) Read(p []byte) (int, error) {
	return g.gzip.Read(p)
}

func (g *gzipReadCloser) Close() error {
	gzipErr := g.gzip.Close()
	bodyErr := g.body.Close()
	if gzipErr != nil {
		return gzipErr
	}
	return bodyErr
}
