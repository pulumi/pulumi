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

package httpstate

import (
	"context"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/golang-jwt/jwt/v5"
	opentracing "github.com/opentracing/opentracing-go"
	fxs "github.com/pgavlin/fx/v2/slices"
	"github.com/pkg/browser"
	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"

	"github.com/pulumi/pulumi/pkg/v3/auth/credentialhelper"
	"github.com/pulumi/pulumi/pkg/v3/backend"
	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	"github.com/pulumi/pulumi/pkg/v3/backend/diy"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/journal"
	esc_client "github.com/pulumi/pulumi/pkg/v3/cmd/esc/cli/client"
	sdkDisplay "github.com/pulumi/pulumi/pkg/v3/display"
	"github.com/pulumi/pulumi/pkg/v3/engine"
	pkgLogging "github.com/pulumi/pulumi/pkg/v3/logging"
	"github.com/pulumi/pulumi/pkg/v3/registry"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/stack/snapshot"
	"github.com/pulumi/pulumi/pkg/v3/secrets"
	"github.com/pulumi/pulumi/pkg/v3/util/nosleep"
	"github.com/pulumi/pulumi/pkg/v3/util/terminalstatus"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/promise"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/agentdetect"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/result"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/retry"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/property"

	"go.opentelemetry.io/otel"
	oteltrace "go.opentelemetry.io/otel/trace"
)

var ErrUnauthorized = errors.New("Unauthorized: No credentials provided or are invalid.")

type agentCredentialUseContextKey struct{}

type agentCredentialUse struct {
	sync.Mutex
	cloudURLs map[string]bool
}

// ContextWithAgentCredentialUse returns a context that tracks shared temporary
// agent credential use for one CLI command.
func ContextWithAgentCredentialUse(ctx context.Context) context.Context {
	return context.WithValue(ctx, agentCredentialUseContextKey{}, &agentCredentialUse{
		cloudURLs: map[string]bool{},
	})
}

func agentCredentialUseFromContext(ctx context.Context) *agentCredentialUse {
	use, _ := ctx.Value(agentCredentialUseContextKey{}).(*agentCredentialUse)
	return use
}

type skipAgentSignupContextKey struct{}

// ContextWithoutAgentSignup returns a context in which agent mode neither reuses shared agent credentials
// nor creates a new agent account, for use by `pulumi login`.
func ContextWithoutAgentSignup(ctx context.Context) context.Context {
	return context.WithValue(ctx, skipAgentSignupContextKey{}, true)
}

func skipAgentSignup(ctx context.Context) bool {
	skip, _ := ctx.Value(skipAgentSignupContextKey{}).(bool)
	return skip
}

type commandNameContextKey struct{}

// ContextWithCommandName returns a context carrying the full invoked CLI command path
// (e.g. "pulumi new"), for use in login/signup analytics.
func ContextWithCommandName(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, commandNameContextKey{}, name)
}

func commandNameFromContext(ctx context.Context) (string, bool) {
	name, ok := ctx.Value(commandNameContextKey{}).(string)
	return name, ok
}

// MarkAgentCredentialsUsed records that this CLI command selected shared
// temporary agent credentials for the given cloud URL.
func MarkAgentCredentialsUsed(ctx context.Context, cloudURL string) {
	use := agentCredentialUseFromContext(ctx)
	if use == nil {
		return
	}
	use.Lock()
	defer use.Unlock()
	use.cloudURLs[cloudURL] = true
}

// AgentCredentialsUsed reports whether this CLI command selected shared
// temporary agent credentials for the given cloud URL.
func AgentCredentialsUsed(ctx context.Context, cloudURL string) bool {
	use := agentCredentialUseFromContext(ctx)
	if use == nil {
		return false
	}
	use.Lock()
	defer use.Unlock()
	return use.cloudURLs[cloudURL]
}

// Name validation rules enforced by the Pulumi Service.
var stackOwnerRegexp = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9-_]{1,38}[a-zA-Z0-9]$")

// DefaultURL returns the default cloud URL.  This may be overridden using the PULUMI_API environment
// variable.  If no override is found, and we are authenticated with a cloud, choose that.  Otherwise,
// we will default to the https://api.pulumi.com/ endpoint.
func DefaultURL(ws pkgWorkspace.Context) string {
	return ValueOrDefaultURL(ws, "")
}

// ValueOrDefaultURL returns the value if specified, or the default cloud URL otherwise.
func ValueOrDefaultURL(ws pkgWorkspace.Context, cloudURL string) string {
	// If we have a cloud URL, just return it.
	if cloudURL != "" {
		return strings.TrimSuffix(cloudURL, "/")
	}

	// Otherwise, respect the PULUMI_API override.

	if cloudURL := env.APIURL.Value(); cloudURL != "" {
		return cloudURL
	}

	// If that didn't work, see if we have a current cloud, and use that. Note we need to be careful
	// to ignore the diy cloud.
	if creds, err := ws.GetStoredCredentials(); err == nil {
		if creds.Current != "" && !diy.IsDIYBackendURL(creds.Current) {
			return creds.Current
		}
	}

	// If none of those led to a cloud URL, simply return the default.
	return client.PulumiCloudURL
}

// Backend extends the base backend interface with specific information about cloud backends.
type Backend interface {
	backend.Backend

	CloudURL() string

	StackConsoleURL(stackRef backend.StackReference) (string, error)
	Client() *client.Client
	// ESCClient returns a client for the Pulumi ESC API, which also has the change request routes that approvals use.
	ESCClient() esc_client.Client

	RunDeployment(ctx context.Context, stackRef backend.StackReference, req apitype.CreateDeploymentRequest,
		opts display.Options, deploymentInitiator string, streamDeploymentLogs bool) error

	// Queries the backend for resources based on the given query parameters.
	Search(
		ctx context.Context, orgName string, queryParams *apitype.PulumiQueryRequest,
	) (*apitype.ResourceSearchResponse, error)
	NaturalLanguageSearch(
		ctx context.Context, orgName string, query string,
	) (*apitype.ResourceSearchResponse, error)
	// Capabilities returns the capabilities of the backend indicating what features are available.
	Capabilities(ctx context.Context) apitype.Capabilities

	// GetLatestStackPreview returns the stack's most recent preview operation, or nil if the
	// stack has no previews. Previews are tracked separately from update history (GetHistory).
	GetLatestStackPreview(ctx context.Context, stackRef backend.StackReference) (*apitype.StackPreview, error)
}

// userInfo holds the user account details fetched from the backend.
type userInfo struct {
	username      string
	organizations []string
	tokenInfo     *workspace.TokenInformation
}

// cachedUpdateData holds deployment and stack metadata fetched from BeginUpdate.
type cachedUpdateData struct {
	deployment *apitype.UntypedDeployment
	stackTags  map[apitype.StackTagName]string
	stackRef   backend.StackReference
}

type cloudBackend struct {
	helper       *credentialhelper.Result
	d            diag.Sink
	url          string
	client       *client.Client
	escClient    esc_client.Client
	capabilities *promise.Promise[apitype.Capabilities]
	userInfo     *promise.Promise[userInfo]
	defaultOrg   *promise.Promise[string]

	// The current project, if any.
	currentProject              *workspace.Project
	neoEnabledForCurrentProject *bool

	// Cached data from BeginUpdate to avoid extra HTTP calls.
	cachedUpdateData *cachedUpdateData

	readingUpdateID atomic.Pointer[string]

	stackOutputsWaitLimit time.Duration

	refreshable bool
}

// Assert we implement the backend.Backend and backend.SpecificDeploymentExporter interfaces.
var _ backend.SpecificDeploymentExporter = &cloudBackend{}

// New creates a Pulumi backend using the command's shared client source.
func New(ctx context.Context, d diag.Sink,
	cloudURL string, project *workspace.Project, insecure bool, clients *ClientSource,
) (Backend, error) {
	contract.Requiref(d != nil, "d", "expected a non-nil diag.Sink")
	contract.Requiref(clients != nil, "clients", "expected a backend client source")
	cloudURL = ValueOrDefaultURL(pkgWorkspace.Instance, cloudURL)
	resolved, err := clients.resolve(ctx, cloudURL, insecure)
	if err != nil {
		return nil, err
	}
	account, helper, apiClient := resolved.account, resolved.helper, resolved.client
	apiToken := account.AccessToken
	escClient := esc_client.NewWithCredentials(client.UserAgent(), cloudURL, apiToken, insecure, helper)

	org := env.DefaultOrg.Value()
	if org == "" {
		config, err := workspace.GetPulumiConfig()
		if err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("get Pulumi config: %w", err)
		}
		if beConfig, ok := config.BackendConfig[cloudURL]; ok {
			if beConfig.DefaultOrg != "" {
				org = beConfig.DefaultOrg
			}
		}
	}

	var defaultOrg *promise.Promise[string]
	if org == "" {
		defaultOrg = promise.Run(func() (string, error) {
			resp, err := apiClient.GetDefaultOrg(ctx)
			if err != nil {
				logging.V(1).Infof("failed to get default org: %v", err)
				return "", err
			}
			return resp.GitHubLogin, nil
		})
	} else {
		cts := &promise.CompletionSource[string]{}
		cts.MustFulfill(org)
		defaultOrg = cts.Promise()
	}

	return &cloudBackend{
		helper:         helper,
		d:              d,
		url:            cloudURL,
		client:         apiClient,
		escClient:      escClient,
		capabilities:   detectCapabilities(ctx, d, apiClient),
		userInfo:       detectUserInfo(ctx, d, apiClient, account),
		defaultOrg:     defaultOrg,
		currentProject: project,
		refreshable:    account.RefreshToken != "",
	}, nil
}

// getBackendAccount returns account credentials for a backend, falling back to
// the shared agent cache when an agent cannot read the default credentials.
func getBackendAccount(ctx context.Context, cloudURL string) (workspace.Account, bool, error) {
	account, fromAgent, err := workspace.GetAccountWithAgentFallback(cloudURL)
	if err != nil {
		return workspace.Account{}, false, err
	}
	if fromAgent {
		logging.V(7).Infof("Using backend account for %q from shared agent credentials", cloudURL)
		MarkAgentCredentialsUsed(ctx, cloudURL)
	} else if account.HasCredential() {
		logging.V(7).Infof("Using backend account for %q from default credentials", cloudURL)
	} else {
		logging.V(7).Infof("No backend account for %q found", cloudURL)
	}
	return account, fromAgent, nil
}

// storeUserAccount stores credentials from a user-controlled source. In agent
// mode, if the default path is not writable, it skips persistence rather than
// copying user credentials into the shared agent cache.
func storeUserAccount(cloudURL string, account workspace.Account, setCurrent bool) error {
	err := workspace.StoreAccount(cloudURL, account, setCurrent)
	if err == nil {
		logging.V(7).Infof("Stored credentials for %q in default credentials", cloudURL)
		return nil
	}

	if !workspace.AgentCredentialsFallbackEnabled() {
		return err
	}

	logging.V(7).Infof(
		"Could not store credentials for %q in default credentials in agent mode (%s); "+
			"continuing without persisting user credentials: %v",
		cloudURL, agentdetect.Detect(os.Getenv), err)
	return nil
}

// loginWithBrowser uses a web-browser to log into the cloud and returns the cloud backend for it.
func loginWithBrowser(
	ctx context.Context,
	cloudURL string,
	insecure bool,
	command string,
	welcome func(display.Options),
	current bool,
	opts display.Options,
) (*workspace.Account, error) {
	// Locally, we generate a nonce and spin up a web server listening on a random port on localhost. We then open a
	// browser to a special endpoint on the Pulumi.com console, passing the generated nonce as well as the port of the
	// webserver we launched. This endpoint does the OAuth flow and when it completes, redirects to localhost passing
	// the nonce and either the pulumi access token we created as part of the OAuth flow, or an authorization code
	// that we redeem, together with the PKCE verifier, for an access token and a refresh token. If the nonces match,
	// we set the access token that was passed to us and the redirect to a special welcome page on Pulumi.com

	loginURL := client.CloudConsoleURL(cloudURL, "cli-login")
	finalWelcomeURL := client.CloudConsoleURL(cloudURL, "welcome", "cli")

	if loginURL == "" || finalWelcomeURL == "" {
		return nil, errors.New("could not determine login url")
	}

	// Listen on localhost, have the kernel pick a random port for us
	c := make(chan browserLoginResult, 1)
	l, err := net.Listen("tcp", "127.0.0.1:")
	if err != nil {
		return nil, fmt.Errorf("could not start listener: %w", err)
	}

	// Extract the port
	_, port, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		return nil, fmt.Errorf("could not determine port: %w", err)
	}

	// Generate a nonce we'll send with the request.
	nonceBytes := make([]byte, 32)
	_, err = cryptorand.Read(nonceBytes)
	contract.AssertNoErrorf(err, "could not get random bytes")
	nonce := hex.EncodeToString(nonceBytes)
	verifier := newPKCEVerifier()

	u, err := url.Parse(loginURL)
	contract.AssertNoErrorf(err, "error parsing login url: %s", loginURL)

	// Generate a description to associate with the access token we'll generate, for display on the Account Settings
	// page.
	var tokenDescription string
	if host, hostErr := os.Hostname(); hostErr == nil {
		tokenDescription = fmt.Sprintf("Generated by %s login on %s at %s", command, host, time.Now().Format(time.RFC822))
	} else {
		tokenDescription = fmt.Sprintf("Generated by %s login at %s", command, time.Now().Format(time.RFC822))
	}

	// Pass our state around as query parameters on the URL we'll open the user's preferred browser to
	q := u.Query()
	q.Add("cliSessionPort", port)
	q.Add("cliSessionNonce", nonce)
	q.Add("cliSessionDescription", tokenDescription)
	addCodeFlowParams(q, verifier)
	// The invoked command path (e.g. "pulumi new"), independent of the "pulumi" literal
	// above, so the login/signup destination can attribute the visit to the command
	// that triggered it.
	if name, ok := commandNameFromContext(ctx); ok && name != "" && name != "pulumi" {
		q.Add("cliCommand", name)
	}
	u.RawQuery = q.Encode()

	// Start the webserver to listen to handle the response
	go serveBrowserLoginServer(l, browserLoginHandler(
		nonce, finalWelcomeURL, redeemAuthorizationCode(ctx, cloudURL, insecure, verifier), c))

	// Launch the web browser and navigate to the login URL.
	if openErr := browser.OpenURL(u.String()); openErr != nil {
		fmt.Printf("We couldn't launch your web browser for some reason. Please visit:\n\n%s\n\n"+
			"to finish the login process.", u)
	} else {
		fmt.Println("We've launched your web browser to complete the login process.")
	}

	fmt.Println("\nWaiting for login to complete...")

	result := <-c
	if result.err != nil {
		return nil, fmt.Errorf("completing login: %w", result.err)
	}
	account, err := storeTokenResponse(ctx, cloudURL, insecure, current, result.token)
	if err != nil {
		return nil, err
	}

	// Welcome the user since this was an interactive login.
	if welcome != nil {
		welcome(opts)
	}

	return account, nil
}

// revokeTimeout bounds best-effort refresh token revocation so it cannot hold up login or logout.
const revokeTimeout = 2 * time.Second

// RevokeRefreshToken revokes the refresh token of a stored account, if it has one. It is best effort: failures are
// logged, not returned. Plain access tokens are never revoked, since they may be personal access tokens that are
// also used elsewhere.
func RevokeRefreshToken(ctx context.Context, cloudURL string, account workspace.Account) {
	if account.RefreshToken == "" ||
		(!strings.HasPrefix(cloudURL, "https://") && !strings.HasPrefix(cloudURL, "http://")) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, revokeTimeout)
	defer cancel()
	err := client.NewClient(cloudURL, "", account.Insecure, cmdutil.Diag()).RevokeRefreshToken(ctx, account.RefreshToken)
	if err != nil {
		slog.Info("Could not revoke the refresh token", "cloudURL", cloudURL, "err", err)
		return
	}
	slog.Info("Revoked the refresh token", "cloudURL", cloudURL)
}

// LoginManager provides a slim wrapper around functions related to backend logins.
type LoginManager interface {
	// Current returns the current cloud backend if one is already logged in.
	Current(ctx context.Context, cloudURL string, insecure, setCurrent bool) (*workspace.Account, error)

	// Login logs into the target cloud URL and returns the cloud backend for it.
	Login(
		ctx context.Context,
		cloudURL string,
		insecure bool,
		command string,
		message string,
		welcome func(display.Options),
		setCurrent bool,
		opts display.Options,
	) (*workspace.Account, error)

	// LoginWithOIDCToken logs into the target cloud URL using OIDC token exchange.
	// It exchanges the provided OIDC token for a cloud backend access token and stores the credentials.
	// The oidcTokenSource parameter can be a raw OIDC token or a file path prefixed with "file://".
	LoginWithOIDCToken(
		ctx context.Context,
		sink diag.Sink,
		cloudURL string,
		insecure bool,
		oidcTokenSource string,
		organization string,
		scope string,
		expiration time.Duration,
		setCurrent bool,
	) (*workspace.Account, error)
}

// NewLoginManager returns a LoginManager for handling backend logins.
func NewLoginManager() LoginManager {
	return newLoginManager()
}

// newLoginManager creates a new LoginManager for handling logins. It is a variable instead of a regular
// function so it can be set to a different implementation at runtime, if necessary.
var newLoginManager = func() LoginManager {
	return defaultLoginManager{}
}

type defaultLoginManager struct{ helper *credentialhelper.Result }

// NewLoginManagerWithCredentials uses the supplied helper credentials instead of stored tokens.
func NewLoginManagerWithCredentials(helper *credentialhelper.Result) LoginManager {
	if !helper.HasHTTP() {
		return NewLoginManager()
	}
	return defaultLoginManager{helper: helper}
}

// validateStoredAccount checks whether a stored account can still authenticate, refreshing cached
// user and token metadata when needed. An account that carries a refresh token but a stale (or
// missing) access token is renewed transparently via getAccountDetails's wrapper-equipped client —
// the local account is updated to reflect any rotation, and the caller persists the result.
func validateStoredAccount(
	ctx context.Context,
	cloudURL string,
	insecure bool,
	account workspace.Account,
) (workspace.Account, bool, error) {
	if !account.HasCredential() {
		return account, false, nil
	}

	valid := true
	username := account.Username
	organizations := account.Organizations
	tokenInfo := account.TokenInformation
	now := time.Now()
	expired := tokenInfo != nil && tokenInfo.ExpiresAt != nil && tokenInfo.ExpiresAt.Before(now)
	if expired && account.RefreshToken == "" {
		// TODO(https://github.com/pulumi/pulumi/issues/20986): Return expiresIn within TokenInformation.
		valid = false
	} else if username == "" || account.LastValidatedAt.Add(1*time.Hour).Before(now) || expired {
		// If the username has not yet been populated, fetch it now.
		// Also, we do not store the expiration time of the backend access token if oidc token exchange is not used.
		// So we need to check periodically if it is still valid.
		// We do this every hour by fetching the account details again using the backend access token.
		fetchedUser, fetchedOrgs, fetchedTokenInfo, err := getAccountDetails(
			ctx, cloudURL, insecure, account.AccessToken, account.RefreshToken,
			func(at string, expiresAt time.Time, rt string) error {
				account.SetCredentials(at, expiresAt, rt)
				return nil
			},
		)
		if errors.Is(err, ErrUnauthorized) {
			valid = false
		} else if err != nil {
			return workspace.Account{}, false, err
		} else {
			username, organizations = fetchedUser, fetchedOrgs
			// /api/user reports Name/Organization/Team/ServicePrincipal only; preserve the locally
			// cached ExpiresAt set by grant responses.
			if fetchedTokenInfo != nil {
				if account.TokenInformation == nil {
					account.TokenInformation = &workspace.TokenInformation{}
				}
				account.TokenInformation.Name = fetchedTokenInfo.Name
				account.TokenInformation.Organization = fetchedTokenInfo.Organization
				account.TokenInformation.Team = fetchedTokenInfo.Team
				account.TokenInformation.ServicePrincipal = fetchedTokenInfo.ServicePrincipal
			}
			tokenInfo = account.TokenInformation
		}
		account.LastValidatedAt = now
	}

	if valid {
		account.Username = username
		account.Organizations = organizations
		account.TokenInformation = tokenInfo
		account.Insecure = insecure
	}

	return account, valid, nil
}

// RefreshAccount returns the account with a newly refreshed access token, if it has a refresh token. The refreshed
// account is saved back to the credentials file it was loaded from, if any.
func RefreshAccount(ctx context.Context, cloudURL string, account workspace.Account) (workspace.Account, error) {
	if account.RefreshToken == "" {
		return account, nil
	}
	token, err := client.NewClient(cloudURL, "", account.Insecure, cmdutil.Diag()).
		RefreshAccessToken(ctx, account.RefreshToken)
	if err != nil {
		return account, err
	}
	var expiresAt time.Time
	if token.ExpiresIn > 0 {
		expiresAt = time.Now().Add(time.Duration(token.ExpiresIn) * time.Second)
	}
	account.SetCredentials(token.AccessToken, expiresAt, token.RefreshToken)
	if err := account.Save(cloudURL, false); err != nil {
		slog.InfoContext(ctx, "Could not store the refreshed access token", "cloudURL", cloudURL, "err", err)
	}
	return account, nil
}

// Current returns the current cloud backend if one is already logged in.
func (m defaultLoginManager) Current(
	ctx context.Context,
	cloudURL string,
	insecure bool,
	setCurrent bool,
) (*workspace.Account, error) {
	cloudURL = ValueOrDefaultURL(pkgWorkspace.Instance, cloudURL)
	if helper := m.helper; helper != nil && helper.HasHTTP() {
		c := client.NewClientWithCredentials(helper, insecure, cmdutil.Diag())
		username, orgs, info, err := c.GetPulumiAccountDetails(ctx)
		if err != nil {
			return nil, err
		}
		return &workspace.Account{
			AccessToken: helper.Token(), Username: username, Organizations: orgs, TokenInformation: info, Insecure: insecure,
		}, nil
	}

	// We intentionally don't accept command-line args for the user's access token. Having it in
	// .bash_history is not great, and specifying it via flag isn't of much use.
	accessToken := env.AccessToken.Value()

	// If we have a saved access token, and it is valid, and it
	// either matches PULUMI_ACCESS_TOKEN or PULUMI_ACCESS_TOKEN
	// is not set use it.  If PULUMI_ACCESS_TOKEN does not match,
	// we prefer that.
	existingAccount, err := workspace.GetAccount(cloudURL)
	if err == nil && existingAccount.HasCredential() {
		logging.V(7).Infof("Found stored credentials for %q in default credentials", cloudURL)
	} else if err != nil {
		// Even with PULUMI_ACCESS_TOKEN set: the token is persisted to this
		// same file, so proceeding would end in a write over the envelope.
		if workspace.IsUndecryptableCredentials(err) {
			return nil, err
		}
		logging.V(7).Infof("Could not read default credentials for %q: %v", cloudURL, err)
	}
	if err == nil && existingAccount.HasCredential() &&
		(accessToken == "" || existingAccount.AccessToken == accessToken) {
		var valid bool
		logging.V(7).Infof("Validating stored credentials for %q", cloudURL)
		existingAccount, valid, err = validateStoredAccount(ctx, cloudURL, insecure, existingAccount)
		if err != nil {
			return nil, err
		}

		if valid {
			// Save the token. While it hasn't changed this will update the current cloud we are logged into, as well.
			logging.V(7).Infof("Using valid stored credentials for %q", cloudURL)
			if err = storeUserAccount(cloudURL, existingAccount, setCurrent); err != nil {
				return nil, err
			}

			return &existingAccount, nil
		}
	}

	// We either have no token saved, or PULUMI_ACCESS_TOKEN
	// doesn't match what we have saved.  Prefer the new
	// PULUMI_ACCESS_TOKEN.
	if accessToken == "" {
		agent := agentdetect.Detect(os.Getenv)
		if agent != "" {
			if err != nil && !workspace.AgentCredentialsFallbackEnabled() {
				return nil, err
			}
			logging.V(7).Infof("Detected agent mode (%s); checking shared agent credentials", agent)
			return m.currentOrSignupAgentAccount(ctx, cloudURL, insecure, setCurrent, agent, err)
		}
		// No access token available, this isn't an error per-se but we don't have a backend.
		logging.V(7).Infof("No access token or agent mode detected for %q", cloudURL)
		return nil, nil
	}

	// If there's already a token from the environment, use it.
	logging.V(7).Infof("Using access token from %s for %q", env.AccessToken.Var().Name(), cloudURL)
	_, err = fmt.Fprintf(os.Stderr, "Logging in using access token from %s\n", env.AccessToken.Var().Name())
	contract.IgnoreError(err)

	username, organizations, tokenInfo, err := getAccountDetails(ctx, cloudURL, insecure, accessToken, "", nil)
	if err != nil {
		return nil, err
	}

	account := workspace.Account{
		AccessToken:      accessToken,
		Username:         username,
		Organizations:    organizations,
		TokenInformation: tokenInfo,
		LastValidatedAt:  time.Now(),
		Insecure:         insecure,
	}
	if err = storeUserAccount(cloudURL, account, setCurrent); err != nil {
		return nil, err
	}

	return &account, nil
}

// currentOrSignupAgentAccount returns valid credentials from the shared agent
// cache, reports active claim state when cached credentials cannot
// authenticate, or, when automatic agent signup is enabled, creates a new
// agent account when no usable state remains.
func (m defaultLoginManager) currentOrSignupAgentAccount(
	ctx context.Context,
	cloudURL string,
	insecure bool,
	setCurrent bool,
	agentName string,
	defaultCredsErr error,
) (*workspace.Account, error) {
	now := time.Now()
	if deleted, err := workspace.DeleteExpiredAgentCredentials(now); err != nil {
		return nil, err
	} else if deleted {
		logging.V(7).Infof("Deleted expired shared agent credentials")
	}

	// `pulumi login` logs the user in as themselves, so it neither reuses nor creates agent credentials.
	// An existing agent account stays reachable through its claim URL.
	if skipAgentSignup(ctx) {
		if workspace.IsUndecryptableCredentials(defaultCredsErr) {
			return nil, defaultCredsErr
		}
		logging.V(7).Infof("Agent signup disabled for this command; ignoring shared agent credentials for %q", cloudURL)
		return nil, nil
	}

	agentAccount, err := workspace.GetAgentAccount(cloudURL)
	if err != nil {
		return nil, err
	}
	if agentAccount.HasCredential() {
		var valid bool
		logging.V(7).Infof("Found shared agent credentials for %q; validating", cloudURL)
		agentAccount, valid, err = validateStoredAccount(ctx, cloudURL, insecure, agentAccount)
		if err != nil {
			return nil, err
		}
		if valid {
			logging.V(7).Infof("Using valid shared agent credentials for %q", cloudURL)
			if err = agentAccount.Save(cloudURL, setCurrent); err != nil {
				return nil, err
			}
			MarkAgentCredentialsUsed(ctx, cloudURL)
			return &agentAccount, nil
		}
		if expiresAt, tokenValid := workspace.AgentAccessTokenExpiresAt(agentAccount, now); tokenValid {
			logging.V(7).Infof(
				"Shared agent credentials for %q were rejected by the service but are locally valid until %s; "+
					"not creating a new agent account",
				cloudURL, *expiresAt)
			return nil, fmt.Errorf(
				"shared agent credentials for %q can no longer authenticate; ask the user to run `pulumi login`: %w",
				cloudURL, errors.Join(ErrUnauthorized, backenderr.LoginRequiredError{}))
		}
		claim, err := workspace.GetAgentClaim()
		if err != nil {
			return nil, err
		}
		if claim.ClaimURL != "" && (claim.ValidUntil.IsZero() || claim.ValidUntil.After(now)) {
			logging.V(7).Infof(
				"Shared agent credentials for %q are not valid, but claim metadata is still active; "+
					"not creating a new agent account",
				cloudURL)
			return nil, fmt.Errorf(
				"shared agent credentials for %q are no longer valid; claim the account to regain access: %w",
				cloudURL, ErrUnauthorized)
		}
		logging.V(7).Infof("Shared agent credentials for %q are not valid", cloudURL)
	} else {
		logging.V(7).Infof("No shared agent credentials found for %q", cloudURL)
	}

	// An undecryptable credentials file must surface its actionable error,
	// not be papered over with a fresh ephemeral agent identity.
	if workspace.IsUndecryptableCredentials(defaultCredsErr) {
		return nil, defaultCredsErr
	}

	if !env.EnableAutomaticAgentSignup.Value() {
		logging.V(7).Infof("Automatic agent signup is disabled; not creating an agent account for %q", cloudURL)
		return nil, nil
	}

	logging.V(7).Infof("Calling agent signup endpoint for %q", cloudURL)
	signup, err := client.NewClient(cloudURL, "", insecure, cmdutil.Diag()).SignupAgent(
		ctx,
		agentdetect.Metadata{
			Name:  agentName,
			Model: agentdetect.DetectModel(agentName, os.Getenv),
		})
	if err != nil {
		return nil, fmt.Errorf("creating agent Pulumi account: %w", err)
	}
	claimURL := client.AgentClaimURL(cloudURL, signup.ClaimToken)
	if claimURL == "" {
		return nil, fmt.Errorf("creating agent Pulumi account: could not construct claim URL for cloud URL %q", cloudURL)
	}

	username, organizations, tokenInfo, err := getAccountDetails(ctx, cloudURL, insecure, signup.AccessToken, "", nil)
	if err != nil {
		return nil, err
	}
	account := workspace.Account{
		Username:         username,
		Organizations:    organizations,
		TokenInformation: tokenInfo,
		LastValidatedAt:  time.Now(),
		Insecure:         insecure,
	}
	account.SetCredentials(signup.AccessToken, signup.AccessTokenValidUntil, signup.RefreshToken)
	if err = workspace.StoreAgentAccount(cloudURL, account, setCurrent); err != nil {
		return nil, err
	}
	MarkAgentCredentialsUsed(ctx, cloudURL)
	logging.V(7).Infof("Stored shared agent credentials for %q", cloudURL)
	claim := workspace.AgentClaim{
		ClaimURL:   claimURL,
		ClaimToken: signup.ClaimToken,
		CloudURL:   cloudURL,
		ValidUntil: signup.ClaimTokenValidUntil,
	}
	if err = workspace.StoreAgentClaim(claim); err != nil {
		return nil, err
	}
	logging.V(7).Infof("Stored shared agent claim metadata for %q; valid until %s", cloudURL, claim.ValidUntil)

	return &account, nil
}

// Login logs into the target cloud URL and returns the cloud backend for it.
func (m defaultLoginManager) Login(
	ctx context.Context,
	cloudURL string,
	insecure bool,
	command string,
	message string,
	welcome func(display.Options),
	setCurrent bool,
	opts display.Options,
) (*workspace.Account, error) {
	current, err := m.Current(ctx, cloudURL, insecure, setCurrent)
	if err != nil {
		return nil, err
	}
	if current != nil {
		return current, nil
	}

	cloudURL = ValueOrDefaultURL(pkgWorkspace.Instance, cloudURL)
	var accessToken string
	accountLink := client.CloudConsoleURL(cloudURL, "user", "settings", "tokens")

	// Agents have no terminal to prompt in, but the browser flow needs no console input.
	if !cmdutil.Interactive() && skipAgentSignup(ctx) && accountLink != "" && agentdetect.Detect(os.Getenv) != "" {
		return loginWithBrowser(ctx, cloudURL, insecure, command, welcome, setCurrent, opts)
	}

	// Point agents at `pulumi login`, which they can ask the user to run, rather than at an access token.
	if !cmdutil.Interactive() && agentdetect.Detect(os.Getenv) != "" {
		return nil, backenderr.LoginRequiredError{}
	}

	if !cmdutil.Interactive() {
		// If interactive mode isn't enabled, the only way to specify a token is through the environment variable.
		// Fail the attempt to login.
		return nil, backenderr.MissingEnvVarForNonInteractiveError{Var: env.AccessToken.Var()}
	}

	// If no access token is available from the environment, and we are interactive, prompt and offer to
	// open a browser to make it easy to generate and use a fresh token.
	//
	// TODO: The `message` parameter is no longer used now that the prompt is the same regardless of
	// caller. It used to differentiate between "Pulumi stacks" and "Pulumi ESC environments". Once the
	// ESC CLI is merged into the Pulumi CLI, drop the parameter from the LoginManager.Login signature.
	line1 := "Connect to Pulumi Cloud for state storage, config management, team collaboration, and more."
	line1 = colors.Highlight(line1, "Pulumi Cloud", colors.SpecHeadline)
	fmt.Println(opts.Color.Colorize(line1))
	fmt.Println()

	// Dim the help line so it reads as a secondary aside next to the headline and prompt.
	line2 := fmt.Sprintf("Run `%s login --help` for alternative login options.", command)
	line2 = colors.BrightBlack + line2 + colors.Reset
	fmt.Println(opts.Color.Colorize(line2))
	fmt.Println()

	// In the case where we could not construct a link to the pulumi console based on the API server's hostname,
	// don't offer magic log-in or text about where to find your access token.
	if accountLink == "" {
		for {
			if accessToken, err = cmdutil.ReadConsoleNoEcho("Enter your access token"); err != nil {
				return nil, err
			}
			if accessToken != "" {
				break
			}
		}
	} else {
		browserLine := "Press <ENTER> to log in with your browser, or"
		browserLine = colors.Highlight(browserLine, "<ENTER>", colors.SpecPrompt)
		fmt.Println(opts.Color.Colorize(browserLine))

		prompt := colors.Highlight("paste an access token from ", "access token", colors.SpecPrompt)
		prompt = opts.Color.Colorize(prompt) + opts.Color.Hyperlink(accountLink, accountLink)

		if accessToken, err = cmdutil.ReadConsoleNoEcho(prompt); err != nil {
			return nil, err
		}

		if accessToken == "" {
			return loginWithBrowser(ctx, cloudURL, insecure, command, welcome, setCurrent, opts)
		}

		// Welcome the user since this was an interactive login.
		if welcome != nil {
			welcome(opts)
		}
	}

	username, organizations, tokenInfo, err := getAccountDetails(ctx, cloudURL, insecure, accessToken, "", nil)
	if err != nil {
		return nil, err
	}

	account := workspace.Account{
		AccessToken:      accessToken,
		Username:         username,
		Organizations:    organizations,
		TokenInformation: tokenInfo,
		LastValidatedAt:  time.Now(),
		Insecure:         insecure,
	}
	if err = storeUserAccount(cloudURL, account, setCurrent); err != nil {
		return nil, err
	}

	return &account, nil
}

func (m defaultLoginManager) LoginWithOIDCToken(
	ctx context.Context,
	sink diag.Sink,
	cloudURL string,
	insecure bool,
	oidcTokenSource string,
	organization string,
	scope string,
	expiration time.Duration,
	setCurrent bool,
) (*workspace.Account, error) {
	cloudURL = ValueOrDefaultURL(pkgWorkspace.Instance, cloudURL)
	accessToken, expiresAt, err := exchangeOidcToken(
		ctx, sink, cloudURL, insecure, oidcTokenSource, organization, scope, expiration)
	if err != nil {
		return nil, err
	}

	username, organizations, tokenInfo, err := getAccountDetails(ctx, cloudURL, insecure, accessToken, "", nil)
	if err != nil {
		return nil, err
	}

	account := workspace.Account{
		Username:         username,
		Organizations:    organizations,
		TokenInformation: tokenInfo,
		LastValidatedAt:  time.Now(),
		Insecure:         insecure,
	}
	account.SetCredentials(accessToken, expiresAt, "")
	if err = storeUserAccount(cloudURL, account, setCurrent); err != nil {
		return nil, err
	}

	return &account, nil
}

// WelcomeUser prints a Welcome to Pulumi message. consoleURL may be empty, in which case the
// console line is omitted. The suggestion to run `pulumi new` is printed only when newProjectHint is set.
func WelcomeUser(opts display.Options, consoleURL string, newProjectHint bool) {
	welcomeUser(os.Stdout, opts, consoleURL, newProjectHint)
}

func welcomeUser(w io.Writer, opts display.Options, consoleURL string, newProjectHint bool) {
	fmt.Fprintf(w, "\n\n  %s\n\n", opts.Color.Colorize(colors.SpecHeadline+"Welcome to Pulumi!"+colors.Reset))
	if consoleURL != "" {
		fmt.Fprintf(w, "  Your stacks, state, and deployment history live at %s\n\n",
			opts.Color.Colorize(colors.BrightBlue+colors.Underline+consoleURL+colors.Reset))
	}
	fmt.Fprintf(w, "  See what's new: %s\n\n",
		opts.Color.Colorize(colors.BrightBlue+colors.Underline+"https://www.pulumi.com/releases/changelog/"+colors.Reset))
	if newProjectHint {
		fmt.Fprintf(w, "  %s Create your first project with `pulumi new`.\n\n",
			opts.Color.Colorize(colors.SpecSubHeadline+"New to Pulumi?"+colors.Reset))
	}
	fmt.Fprintln(w)
}

func (b *cloudBackend) StackConsoleURL(stackRef backend.StackReference) (string, error) {
	stackID, err := b.getCloudStackIdentifier(stackRef)
	if err != nil {
		return "", err
	}

	path := b.cloudConsoleStackPath(stackID)

	url := b.CloudConsoleURL(path)
	if url == "" {
		return "", errors.New("could not determine cloud console URL")
	}
	return url, nil
}

func (b *cloudBackend) Name() string {
	if b.url == client.PulumiCloudURL {
		return "pulumi.com"
	}

	return b.url
}

// URL returns the root of the Pulumi Cloud console, which opens the user's default organization.
func (b *cloudBackend) URL() string {
	return client.CloudConsoleURL(b.url)
}

func (b *cloudBackend) SetCurrentProject(project *workspace.Project) {
	b.currentProject = project
	b.neoEnabledForCurrentProject = nil
}

func (b *cloudBackend) CurrentUser() (string, []string, *workspace.TokenInformation, error) {
	return b.currentUser(context.Background())
}

func (b *cloudBackend) currentUser(ctx context.Context) (string, []string, *workspace.TokenInformation, error) {
	info, err := b.userInfo.Result(ctx)
	if err != nil {
		return "", nil, nil, err
	}
	return info.username, info.organizations, info.tokenInfo, nil
}

func (b *cloudBackend) CloudURL() string { return b.url }

func (b *cloudBackend) parsePolicyPackReference(
	ctx context.Context,
	s string,
) (backend.PolicyPackReference, error) {
	split := strings.Split(s, "/")
	var orgName string
	var policyPackName string

	switch len(split) {
	case 2:
		orgName = split[0]
		policyPackName = split[1]
	default:
		return nil, fmt.Errorf("could not parse policy pack name '%s'; must be of the form "+
			"<org-name>/<policy-pack-name>", s)
	}

	if orgName == "" {
		currentUserOrg, userErr := b.GetCurrentUserOrg(ctx)
		if userErr != nil {
			return nil, userErr
		}
		orgName = currentUserOrg
	}

	return newCloudBackendPolicyPackReference(b.CloudConsoleURL(), orgName, tokens.QName(policyPackName)), nil
}

func (b *cloudBackend) GetPolicyPack(ctx context.Context, policyPack string,
	d diag.Sink,
) (backend.PolicyPack, error) {
	policyPackRef, err := b.parsePolicyPackReference(ctx, policyPack)
	if err != nil {
		return nil, err
	}

	return &cloudPolicyPack{
		ref: newCloudBackendPolicyPackReference(b.CloudConsoleURL(),
			policyPackRef.OrgName(), policyPackRef.Name()),
		b:  b,
		cl: b.client,
	}, nil
}

func (b *cloudBackend) ListPolicyGroups(ctx context.Context, orgName string, inContToken backend.ContinuationToken) (
	apitype.ListPolicyGroupsResponse, backend.ContinuationToken, error,
) {
	return b.client.ListPolicyGroups(ctx, orgName, inContToken)
}

func (b *cloudBackend) ListPolicyPacks(ctx context.Context, orgName string, inContToken backend.ContinuationToken) (
	apitype.ListPolicyPacksResponse, backend.ContinuationToken, error,
) {
	return b.client.ListPolicyPacks(ctx, orgName, inContToken)
}

// GetStackPolicyPacks gets the required policy packs currently applicable to the stack.
func (b *cloudBackend) GetStackPolicyPacks(
	ctx context.Context, stackRef backend.StackReference,
) ([]engine.RequiredPolicy, error) {
	if !b.Capabilities(ctx).StackPolicyPacks {
		return nil, errors.New("getting stack policies is not supported by the backend")
	}

	stackID, err := b.getCloudStackIdentifier(stackRef)
	if err != nil {
		return nil, err
	}

	resp, err := b.client.GetStackPolicyPacks(ctx, stackID, "")
	if err != nil {
		return nil, err
	}

	return slices.Collect(fxs.Map(resp.RequiredPolicies, func(policy apitype.RequiredPolicy) engine.RequiredPolicy {
		return newCloudRequiredPolicy(b.client, b, policy, stackID.Owner)
	})), nil
}

func (b *cloudBackend) ListTemplates(ctx context.Context, orgName string) (apitype.ListOrgTemplatesResponse, error) {
	return b.client.ListOrgTemplates(ctx, orgName)
}

func (b *cloudBackend) DownloadTemplate(
	ctx context.Context, orgName, sourceURL string,
) (backend.TarReaderCloser, error) {
	t, err := b.client.DownloadOrgTemplate(ctx, orgName, sourceURL)
	if err != nil {
		return nil, err
	}
	return t, nil
}

func (b *cloudBackend) SupportsOrganizations() bool {
	return true
}

func (b *cloudBackend) SupportsProgress() bool {
	return true
}

func (b *cloudBackend) SupportsDeployments() bool {
	return true
}

func (b *cloudBackend) SupportsTemplates() bool {
	return true
}

func (b *cloudBackend) Capabilities(ctx context.Context) apitype.Capabilities {
	capabilities, err := b.capabilities.Result(ctx)
	if err != nil {
		return apitype.Capabilities{}
	}
	return capabilities
}

// qualifiedStackReference describes a qualified stack on the Pulumi Service. The Owner or Project
// may be "" if unspecified, e.g. "pulumi/production" specifies the Owner and Name, but not the
// Project. We infer the missing data and try to make things work as best we can in ParseStackReference.
type qualifiedStackReference struct {
	Owner   string
	Project string
	Name    string
}

// parseStackName parses the stack name into a potentially qualifiedStackReference. Any omitted
// portions will be left as "". For example:
//
// "alpha"            - will just set the Name, but ignore Owner and Project.
// "alpha/beta"       - will set the Owner and Name, but not Project.
// "alpha/beta/gamma" - will set Owner, Name, and Project.
func (b *cloudBackend) parseStackName(s string) (qualifiedStackReference, error) {
	var q qualifiedStackReference

	split := strings.Split(s, "/")
	switch len(split) {
	case 1:
		q.Name = split[0]
	case 2:
		q.Owner = split[0]
		q.Name = split[1]
	case 3:
		q.Owner = split[0]
		q.Project = split[1]
		q.Name = split[2]
	default:
		return qualifiedStackReference{}, fmt.Errorf("could not parse stack name '%s'", s)
	}

	return q, nil
}

func (b *cloudBackend) ParseStackReference(s string) (backend.StackReference, error) {
	// Parse the input as a qualified stack name.
	qualifiedName, err := b.parseStackName(s)
	if err != nil {
		return nil, err
	}

	defaultOrg, err := b.defaultOrg.Result(context.TODO())
	if err != nil {
		return nil, err
	}

	// If the provided stack name didn't include the Owner or Project, infer them from the
	// local environment.
	if qualifiedName.Owner == "" {
		// if the qualifiedName doesn't include an owner then let's check to see if there is a default org which *will*
		// be the stack owner. If there is no defaultOrg, then we revert to checking the CurrentUser
		if defaultOrg != "" {
			qualifiedName.Owner = defaultOrg
		} else {
			currentUser, _, _, userErr := b.CurrentUser()
			if userErr != nil {
				return nil, userErr
			}
			qualifiedName.Owner = currentUser
		}
	}

	if qualifiedName.Project == "" {
		if b.currentProject == nil {
			return nil, errors.New("no Pulumi.yaml project file found; " +
				"either run this command from a directory containing a Pulumi project, " +
				"or pass the fully qualified stack name (org/project/stack)")
		}

		qualifiedName.Project = b.currentProject.Name.String()
	}

	parsedName, err := tokens.ParseStackName(qualifiedName.Name)
	if err != nil {
		return nil, err
	}

	return cloudBackendReference{
		owner:      qualifiedName.Owner,
		defaultOrg: defaultOrg,
		project:    tokens.Name(qualifiedName.Project),
		name:       parsedName,
		b:          b,
	}, nil
}

func (b *cloudBackend) ValidateStackName(s string) error {
	qualifiedName, err := b.parseStackName(s)
	if err != nil {
		return err
	}

	// The Pulumi Service enforces specific naming restrictions for organizations,
	// projects, and stacks. Though ignore any values that need to be inferred later.
	if qualifiedName.Owner != "" {
		if err := validateOwnerName(qualifiedName.Owner); err != nil {
			return err
		}
	}

	if qualifiedName.Project != "" {
		if err := validateProjectName(qualifiedName.Project); err != nil {
			return err
		}
	}

	_, err = tokens.ParseStackName(qualifiedName.Name)
	return err
}

// validateOwnerName checks if a stack owner name is valid. An "owner" is simply the namespace
// a stack may exist within, which for the Pulumi Service is the user account or organization.
func validateOwnerName(s string) error {
	if !stackOwnerRegexp.MatchString(s) {
		return errors.New("invalid stack owner")
	}
	return nil
}

// validateProjectName checks if a project name is valid, returning a user-suitable error if needed.
//
// NOTE: Be careful when requiring a project name be valid. The Pulumi.yaml file may contain
// an invalid project name like "r@bid^W0MBAT!!", but we try to err on the side of flexibility by
// implicitly "cleaning" the project name before we send it to the Pulumi Service. So when we go
// to make HTTP requests, we use a more palitable name like "r_bid_W0MBAT__".
//
// The projects canonical name will be the sanitized "r_bid_W0MBAT__" form, but we do not require the
// Pulumi.yaml file be updated.
//
// So we should only call validateProject name when creating _new_ stacks or creating _new_ projects.
// We should not require that project names be valid when reading what is in the current workspace.
func validateProjectName(s string) error {
	return tokens.ValidateProjectName(s)
}

// CloudConsoleURL returns a link to the cloud console with the given path elements.  If a console link cannot be
// created, we return the empty string instead (this can happen if the endpoint isn't a recognized pattern).
func (b *cloudBackend) CloudConsoleURL(paths ...string) string {
	return client.CloudConsoleURL(b.CloudURL(), paths...)
}

// serveBrowserLoginServer hosts the server that completes the browser based login flow.
func serveBrowserLoginServer(l net.Listener, handler http.HandlerFunc) {
	mux := &http.ServeMux{}
	mux.HandleFunc("/", handler)
	contract.IgnoreError(http.Serve(l, mux)) //nolint:gosec
}

// cliOAuthClientID is the OAuth client ID the CLI identifies itself with in the browser login flow.
const cliOAuthClientID = "pulumi-cli"

// newPKCEVerifier returns a PKCE code verifier: 32 random bytes, base64url-encoded without padding (RFC 7636 §4.1).
func newPKCEVerifier() string {
	b := make([]byte, 32)
	_, err := cryptorand.Read(b)
	contract.AssertNoErrorf(err, "could not get random bytes")
	return base64.RawURLEncoding.EncodeToString(b)
}

// pkceS256Challenge returns the S256 code challenge for a code verifier (RFC 7636 §4.2).
func pkceS256Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// addCodeFlowParams adds the parameters that ask /cli-login for an authorization code instead of an access token.
func addCodeFlowParams(q url.Values, verifier string) {
	q.Add("codeChallenge", pkceS256Challenge(verifier))
	q.Add("codeChallengeMethod", "S256")
	q.Add("clientId", cliOAuthClientID)
}

// browserLoginResult is the outcome of the browser login callback.
type browserLoginResult struct {
	// token holds the access token, either passed directly or obtained, together with a refresh token, by
	// redeeming a code.
	token *apitype.TokenExchangeGrantResponse
	// err is set if redeeming the code failed.
	err error
}

// redeemFunc exchanges an authorization code from the browser login callback for tokens.
type redeemFunc func(code string) (*apitype.TokenExchangeGrantResponse, error)

// browserLoginHandler handles the redirect back to the CLI at the end of the browser login flow. The service
// passes either an authorization code, which is redeemed with redeem, or, in the legacy flow, the access token
// itself. Only the first callback with a matching nonce is handled, because presenting a code twice makes the
// service revoke the tokens issued for it. The browser is sent to destinationURL once the tokens are in hand.
func browserLoginHandler(
	expectedNonce, destinationURL string, redeem redeemFunc, c chan<- browserLoginResult,
) http.HandlerFunc {
	var once sync.Once
	return func(res http.ResponseWriter, req *http.Request) {
		query := req.URL.Query()
		tok, code := query.Get("accessToken"), query.Get("code")
		if (tok == "" && code == "") || query.Get("nonce") != expectedNonce {
			res.WriteHeader(http.StatusBadRequest)
			return
		}

		handled := false
		once.Do(func() {
			handled = true
			result := browserLoginResult{token: &apitype.TokenExchangeGrantResponse{AccessToken: tok}}
			if code != "" {
				result.token, result.err = redeem(code)
			}
			if result.err != nil {
				http.Error(res, "Pulumi login failed. Return to your terminal for details.", http.StatusInternalServerError)
			} else {
				http.Redirect(res, req, destinationURL, http.StatusTemporaryRedirect)
			}
			c <- result
		})
		if !handled {
			http.Redirect(res, req, destinationURL, http.StatusTemporaryRedirect)
		}
	}
}

// redeemAuthorizationCode exchanges an authorization code and its PKCE verifier for tokens.
func redeemAuthorizationCode(ctx context.Context, cloudURL string, insecure bool, verifier string) redeemFunc {
	return func(code string) (*apitype.TokenExchangeGrantResponse, error) {
		return client.NewClient(cloudURL, "", insecure, cmdutil.Diag()).
			RedeemAuthorizationCode(ctx, code, verifier, cliOAuthClientID)
	}
}

// tokenExpiresAt returns when the access token of a token response expires, or zero if the response does not say.
func tokenExpiresAt(token *apitype.TokenExchangeGrantResponse) time.Time {
	if token.ExpiresIn <= 0 {
		return time.Time{}
	}
	return time.Now().Add(time.Duration(token.ExpiresIn) * time.Second)
}

// storeTokenResponse logs into cloudURL with a token endpoint response: it stores the access token, its expiry and
// the refresh token, if any.
func storeTokenResponse(
	ctx context.Context, cloudURL string, insecure, current bool, token *apitype.TokenExchangeGrantResponse,
) (*workspace.Account, error) {
	expiresAt := tokenExpiresAt(token)
	username, organizations, tokenInfo, err := getAccountDetails(ctx, cloudURL, insecure, token.AccessToken, "", nil)
	if err != nil {
		return nil, err
	}

	account := workspace.Account{
		Username:         username,
		Organizations:    organizations,
		LastValidatedAt:  time.Now(),
		Insecure:         insecure,
		TokenInformation: tokenInfo,
	}
	account.SetCredentials(token.AccessToken, expiresAt, token.RefreshToken)
	if err = workspace.StoreAccount(cloudURL, account, current); err != nil {
		return nil, err
	}
	return &account, nil
}

// CloudConsoleStackPath returns the stack path components for getting to a stack in the cloud console.  This path
// must, of course, be combined with the actual console base URL by way of the CloudConsoleURL function above.
func (b *cloudBackend) cloudConsoleStackPath(stackID client.StackIdentifier) string {
	return path.Join(stackID.Owner, stackID.Project, stackID.Stack.String())
}

func inferOrg(ctx context.Context,
	getDefaultOrg func() (string, error),
	getUserOrg func() (string, error),
) (string, error) {
	orgName, err := getDefaultOrg()
	if err != nil || orgName == "" {
		// Fallback to using the current user.
		orgName, err = getUserOrg()
		if err != nil || orgName == "" {
			return "", errors.New("could not determine organization name")
		}
	}
	return orgName, nil
}

// DoesProjectExist returns true if a project with the given name exists in this backend, or false otherwise.
func (b *cloudBackend) DoesProjectExist(ctx context.Context, orgName string, projectName string) (bool, error) {
	if orgName != "" {
		return b.client.DoesProjectExist(ctx, orgName, projectName)
	}

	getDefaultOrg := func() (string, error) {
		return b.defaultOrg.Result(ctx)
	}
	getUserOrg := func() (string, error) {
		orgName, _, _, err := b.currentUser(ctx)
		return orgName, err
	}
	orgName, err := inferOrg(ctx, getDefaultOrg, getUserOrg)
	if err != nil {
		return false, err
	}

	exists, err := b.client.DoesProjectExist(ctx, orgName, projectName)
	if err != nil {
		return false, b.enrichDefaultOrgError(ctx, orgName, err)
	}
	return exists, nil
}

// enrichDefaultOrgError wraps forbidden and not-found errors for operations on the
// organization that the default organization setting resolved to, so that users whose
// default organization is misspelled or inaccessible learn how to correct it.
func (b *cloudBackend) enrichDefaultOrgError(ctx context.Context, orgName string, err error) error {
	errResp, isErrResp := errors.AsType[*apitype.ErrorResponse](err)
	notFound := isErrResp && errResp.Code == http.StatusNotFound
	if !notFound && !errors.Is(err, backenderr.ErrForbidden) {
		return err
	}
	if defaultOrg, defaultOrgErr := b.defaultOrg.Result(ctx); defaultOrgErr != nil || defaultOrg != orgName {
		return err
	}
	return backenderr.DefaultOrgError{Org: orgName, Err: err}
}

func (b *cloudBackend) GetStack(ctx context.Context, stackRef backend.StackReference) (backend.Stack, error) {
	stackID, err := b.getCloudStackIdentifier(stackRef)
	if err != nil {
		return nil, err
	}

	stack, err := b.client.GetStack(ctx, stackID)
	if err != nil {
		// If this was a 404, return nil, nil as per this method's contract.
		if errResp, ok := err.(*apitype.ErrorResponse); ok && errResp.Code == http.StatusNotFound {
			return nil, nil
		}
		return nil, err
	}

	return newStack(ctx, stack, b)
}

func (b *cloudBackend) CreateStack(
	ctx context.Context,
	stackRef backend.StackReference,
	root string,
	initialState *apitype.UntypedDeployment,
	opts *backend.CreateStackOptions,
) (
	backend.Stack, error,
) {
	if opts == nil {
		opts = &backend.CreateStackOptions{}
	}

	err := backend.CurrentProjectContradictsWorkspace(b.currentProject, stackRef)
	if err != nil {
		return nil, err
	}

	stackID, err := b.getCloudStackIdentifier(stackRef)
	if err != nil {
		return nil, err
	}

	// TODO: This should load project config and pass it as the last parameter to GetEnvironmentTagsForCurrentStack.
	tags, err := backend.GetEnvironmentTagsForCurrentStack(root, b.currentProject, nil)
	if err != nil {
		return nil, fmt.Errorf("getting stack tags: %w", err)
	}

	b.downgradeUntypedDeploymentVersionIfNeeded(ctx, initialState)

	apistack, details, err := b.client.CreateStack(
		ctx, stackID, tags, opts.Teams, initialState, opts.Config, opts.ManagedEnvironment)
	if err != nil {
		// Wire through well-known error types.
		if errResp, ok := err.(*apitype.ErrorResponse); ok && errResp.Code == http.StatusConflict {
			// A 409 error response is returned when per-stack organizations are over their limit,
			// so we need to look at the message to differentiate.
			if strings.Contains(errResp.Message, "already exists") {
				return nil, &backenderr.StackAlreadyExistsError{StackName: stackID.String()}
			}
			if strings.Contains(errResp.Message, "you are using") {
				return nil, &backenderr.OverStackLimitError{Message: errResp.Message}
			}
		}
		return nil, b.enrichDefaultOrgError(ctx, stackID.Owner, err)
	}

	// Display messages from the backend if present.
	displayBackendMessages(details.Messages)

	stack, err := newStack(ctx, apistack, b)
	if err != nil {
		return nil, err
	}
	return stack, nil
}

func (b *cloudBackend) ListStacks(
	ctx context.Context, filter backend.ListStacksFilter, inContToken backend.ContinuationToken) (
	[]backend.StackSummary, backend.ContinuationToken, error,
) {
	// Sanitize the project name as needed, so when communicating with the Pulumi Service we
	// always use the name the service expects. (So that a similar, but not technically valid
	// name may be put in Pulumi.yaml without causing problems.)
	if filter.Project != nil {
		cleanedProj := cleanProjectName(*filter.Project)
		filter.Project = &cleanedProj
	}

	// Duplicate type to avoid circular dependency.
	clientFilter := client.ListStacksFilter{
		Organization: filter.Organization,
		Project:      filter.Project,
		TagName:      filter.TagName,
		TagValue:     filter.TagValue,
	}

	apiSummaries, outContToken, err := b.client.ListStacks(ctx, clientFilter, inContToken)
	if err != nil {
		return nil, nil, err
	}

	// Look up the default organization and persist it across each stack summary, in order to reduce
	// the number of lookups each stack summary would otherwise have to make to determine whether to
	// elide the organization name.
	// Since ListStacks is also a potentially long-running operation for power users with many stacks,
	// this has the added benefit of ensuring that the default org is consistent for the duration of the
	// operation, even if the user changes their default org mid-process.
	defaultOrg, err := b.defaultOrg.Result(ctx)
	if err != nil {
		return nil, nil, err
	}
	if defaultOrg == "" {
		defaultOrg, _, _, err = b.CurrentUser()
		if err != nil {
			return nil, nil, err
		}
	}

	// Convert []apitype.StackSummary into []backend.StackSummary.
	backendSummaries := slice.Prealloc[backend.StackSummary](len(apiSummaries))
	for _, apiSummary := range apiSummaries {
		backendSummary := cloudStackSummary{
			summary:    apiSummary,
			b:          b,
			defaultOrg: defaultOrg,
		}
		backendSummaries = append(backendSummaries, backendSummary)
	}

	return backendSummaries, outContToken, nil
}

func (b *cloudBackend) ListStackNames(
	ctx context.Context, filter backend.ListStackNamesFilter, inContToken backend.ContinuationToken) (
	[]backend.StackReference, backend.ContinuationToken, error,
) {
	// Convert ListStackNamesFilter to ListStacksFilter (without tag fields)
	stacksFilter := backend.ListStacksFilter{
		Organization: filter.Organization,
		Project:      filter.Project,
	}

	// For the cloud backend, we can reuse ListStacks since the API already returns data efficiently.
	// We just extract the stack references from the summaries.
	summaries, outContToken, err := b.ListStacks(ctx, stacksFilter, inContToken)
	if err != nil {
		return nil, nil, err
	}

	stackRefs := slice.Prealloc[backend.StackReference](len(summaries))
	for _, summary := range summaries {
		stackRefs = append(stackRefs, summary.Name())
	}

	return stackRefs, outContToken, nil
}

func (b *cloudBackend) RemoveStack(ctx context.Context, stack backend.Stack, force, removeBackups bool) (bool, error) {
	stackID, err := b.getCloudStackIdentifier(stack.Ref())
	if err != nil {
		return false, err
	}

	// Note: removeBackups is currently unused in the cloud backend.

	return b.client.DeleteStack(ctx, stackID, force)
}

func (b *cloudBackend) RenameStack(ctx context.Context, stack backend.Stack,
	newName tokens.QName,
) (backend.StackReference, error) {
	stackID, err := b.getCloudStackIdentifier(stack.Ref())
	if err != nil {
		return nil, err
	}

	// Support a qualified stack name, which would also rename the stack's project too.
	// e.g. if you want to change the project name on the Pulumi Console to reflect a
	// new value in Pulumi.yaml.
	newRef, err := b.ParseStackReference(string(newName))
	if err != nil {
		return nil, err
	}
	newIdentity, err := b.getCloudStackIdentifier(newRef)
	if err != nil {
		return nil, err
	}

	if stackID.Owner != newIdentity.Owner {
		errMsg := fmt.Sprintf(
			"New stack owner, %s, does not match existing owner, %s.\n\n",
			stackID.Owner, newIdentity.Owner)

		// Re-parse the name using the parseStackName function to avoid the logic in ParseStackReference
		// that auto-populates the owner property with the currently logged in account. We actually want to
		// give a different error message if the raw stack name itself didn't include an owner part.
		parsedName, err := b.parseStackName(string(newName))
		contract.IgnoreError(err)
		if parsedName.Owner == "" {
			errMsg += fmt.Sprintf(
				"       Did you forget to include the owner name? If yes, rerun the command as follows:\n\n"+
					"           $ pulumi stack rename %s/%s\n\n",
				stackID.Owner, newName)
		}

		errMsgSuffix := "."
		if consoleURL, err := b.StackConsoleURL(stack.Ref()); err == nil {
			errMsgSuffix = ":\n\n           " + consoleURL + "/settings/options"
		}
		errMsg += "       You cannot transfer stack ownership via a rename. If you wish to transfer ownership\n" +
			"       of a stack to another organization, you can do so in the Pulumi Console by going to the\n" +
			"       \"Settings\" page of the stack and then clicking the \"Transfer Stack\" button"

		return nil, errors.New(errMsg + errMsgSuffix)
	}

	if err = b.client.RenameStack(ctx, stackID, newIdentity); err != nil {
		return nil, err
	}
	return newRef, nil
}

func (b *cloudBackend) Preview(ctx context.Context, stack backend.Stack,
	op backend.UpdateOperation, events chan<- engine.Event,
) (*deploy.Plan, sdkDisplay.ResourceChanges, error) {
	return backend.Preview(ctx, stack, op, b.apply, events)
}

func (b *cloudBackend) Update(ctx context.Context, stack backend.Stack,
	op backend.UpdateOperation, events chan<- engine.Event,
) (sdkDisplay.ResourceChanges, error) {
	return backend.PreviewThenPromptThenExecute(ctx, apitype.UpdateUpdate, stack, op, b.apply, b, events)
}

// IsExplainPreviewEnabled implements the "explainer" interface.
// Checks that the backend supports the NeoExplainPreview capability and that Neo is enabled
// for the organization.
func (b *cloudBackend) IsExplainPreviewEnabled(ctx context.Context, opts display.Options) bool {
	if b.neoEnabledForCurrentProject == nil || !*b.neoEnabledForCurrentProject {
		return false
	}

	if !b.Capabilities(ctx).CopilotExplainPreviewV1 {
		logging.V(7).Infof("CopilotExplainPreviewV1 is not supported by the backend")
		return false
	}

	return true
}

func (b *cloudBackend) isNeoFeaturesEnabled(opts display.Options) bool {
	// Have Neo features been requested by specifying the --neo flag to the cli
	if !opts.ShowNeoFeatures && !opts.StartNeoTaskOnError {
		return false
	}

	// Is Neo enabled for this project in Pulumi Cloud
	if b.neoEnabledForCurrentProject == nil {
		logging.V(3).Info(
			"error: neoEnabledForCurrentProject has not been set. only available after an update has been started.")
		return false
	}

	return *b.neoEnabledForCurrentProject
}

// explain takes engine events, renders them out to a buffer as something similar to what the user sees
// in the CLI, and then explains the output with Neo.
func (b *cloudBackend) Explain(
	ctx context.Context,
	stackRef backend.StackReference,
	kind apitype.UpdateKind,
	op backend.UpdateOperation,
	events []engine.Event,
) (string, error) {
	renderer := display.NewCaptureProgressEvents(
		stackRef.Name(),
		op.Proj.Name,
		display.Options{
			ShowResourceChanges: true,
		},
		true, /* isPreview */
		kind,
	)
	renderer.ProcessEventSlice(events)
	output := renderer.Output()

	if output == "" {
		return "", errors.New("no output from preview")
	}

	stackID, err := b.getCloudStackIdentifier(stackRef)
	if err != nil {
		return "", err
	}

	displayOpts := op.Opts.Display
	display.RenderNeoThinking(displayOpts)
	orgID := stackID.Owner
	summary, err := b.client.ExplainPreviewWithNeo(ctx, orgID, string(kind), output)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			// Format a better error message for the user
			return "", fmt.Errorf("request to %s timed out after %s", b.client.URL(), client.NeoRequestTimeout.String())
		}
		return "", err
	}

	if summary == "" {
		summary = "No summary available"
	}

	formattedSummary := display.FormatNeoSummary(summary, displayOpts)

	return formattedSummary, nil
}

func (b *cloudBackend) Import(ctx context.Context, stack backend.Stack,
	op backend.UpdateOperation, imports []deploy.Import,
) (sdkDisplay.ResourceChanges, *deploy.Snapshot, error) {
	op.Imports = imports

	if op.Opts.PreviewOnly {
		// We can skip PreviewThenPromptThenExecute, and just go straight to Execute.
		opts := backend.ApplierOptions{
			DryRun:   true,
			ShowLink: true,
		}

		op.Opts.Engine.GeneratePlan = false
		_, changes, snap, err := b.apply(
			ctx, apitype.ResourceImportUpdate, stack, op, opts, nil /*events*/)
		return changes, snap, err
	}

	return backend.PreviewThenPromptThenExecuteImport(ctx, stack, op, b.apply, b)
}

func (b *cloudBackend) Refresh(ctx context.Context, stack backend.Stack,
	op backend.UpdateOperation,
) (sdkDisplay.ResourceChanges, error) {
	if op.Opts.PreviewOnly {
		// We can skip PreviewThenPromptThenExecute, and just go straight to Execute.
		opts := backend.ApplierOptions{
			DryRun:   true,
			ShowLink: true,
		}

		op.Opts.Engine.GeneratePlan = false
		_, changes, _, err := b.apply(
			ctx, apitype.RefreshUpdate, stack, op, opts, nil /*events*/)
		return changes, err
	}
	return backend.PreviewThenPromptThenExecute(ctx, apitype.RefreshUpdate, stack, op, b.apply, b, nil)
}

func (b *cloudBackend) Destroy(ctx context.Context, stack backend.Stack,
	op backend.UpdateOperation,
) (sdkDisplay.ResourceChanges, error) {
	if op.Opts.PreviewOnly {
		// We can skip PreviewThenPromptThenExecute, and just go straight to Execute.
		opts := backend.ApplierOptions{
			DryRun:   true,
			ShowLink: true,
		}

		op.Opts.Engine.GeneratePlan = false
		_, changes, _, err := b.apply(
			ctx, apitype.DestroyUpdate, stack, op, opts, nil /*events*/)
		return changes, err
	}
	return backend.PreviewThenPromptThenExecute(ctx, apitype.DestroyUpdate, stack, op, b.apply, b, nil)
}

func (b *cloudBackend) Search(
	ctx context.Context, orgName string, queryParams *apitype.PulumiQueryRequest,
) (*apitype.ResourceSearchResponse, error) {
	results, err := b.Client().GetSearchQueryResults(ctx, orgName, queryParams, b.CloudConsoleURL())
	if err != nil {
		return nil, err
	}
	results.Query = queryParams.Query
	return results, nil
}

func (b *cloudBackend) NaturalLanguageSearch(
	ctx context.Context, orgName string, queryString string,
) (*apitype.ResourceSearchResponse, error) {
	parsedResults, err := b.Client().GetNaturalLanguageQueryResults(ctx, orgName, queryString)
	if err != nil {
		return nil, err
	}
	requestBody := apitype.PulumiQueryRequest{Query: parsedResults.Query}
	results, err := b.Client().GetSearchQueryResults(ctx, orgName, &requestBody, b.CloudConsoleURL())
	results.Query = parsedResults.Query
	if err != nil {
		return nil, err
	}
	return results, err
}

func (b *cloudBackend) renderAndSummarizeOutput(
	ctx context.Context, kind apitype.UpdateKind, stack backend.Stack, op backend.UpdateOperation,
	events []engine.Event, update client.UpdateIdentifier, updateMeta updateMetadata, dryRun bool,
) {
	renderer := display.NewCaptureProgressEvents(
		stack.Ref().Name(),
		op.Proj.Name,
		display.Options{
			ShowResourceChanges: true,
		},
		dryRun,
		kind,
	)
	renderer.ProcessEventSlice(events)

	if renderer.OutputIncludesFailure() {
		if op.Opts.Display.StartNeoTaskOnError {
			taskResp, taskErr := b.createNeoTaskOnError(ctx, renderer.Output(), stack.Ref(), op.Opts.Display)
			stackID, err := b.getCloudStackIdentifier(stack.Ref())
			if err != nil {
				return
			}
			display.RenderNeoTaskCreated(taskResp, taskErr, b.CloudConsoleURL(), stackID.Owner, op.Opts.Display)
		}

		if op.Opts.Display.ShowNeoFeatures {
			permalink := b.getPermalink(update, updateMeta.version, dryRun)
			summary, err := b.summarizeErrorWithNeo(ctx, renderer.Output(), stack.Ref(), op.Opts.Display)
			// Pass the error into the renderer to ensure it's displayed. We don't want to fail the update/preview
			// if we can't generate a summary.
			display.RenderNeoErrorSummary(summary, err, op.Opts.Display, permalink, dryRun)
		}
	}
}

func (b *cloudBackend) summarizeErrorWithNeo(
	ctx context.Context, pulumiOutput string, stackRef backend.StackReference, opts display.Options,
) (*display.NeoErrorSummaryMetadata, error) {
	if len(pulumiOutput) == 0 {
		return nil, nil
	}

	stackID, err := b.getCloudStackIdentifier(stackRef)
	if err != nil {
		return nil, err
	}
	orgName := stackID.Owner

	model := opts.NeoSummaryModel
	maxSummaryLen := opts.NeoSummaryMaxLen

	summary, err := b.client.SummarizeErrorWithNeo(ctx, orgName, pulumiOutput, model, maxSummaryLen)
	if err != nil {
		return nil, err
	}

	if summary == "" {
		// Summarization did not return output, this is not an error.
		return nil, nil
	}

	return &display.NeoErrorSummaryMetadata{
		Summary: summary,
	}, nil
}

// offersNeoLink reports whether an update may offer a link to debug its diagnostics with Neo: the org must have Neo,
// the user mustn't have suppressed the link or the permalink, and Neo's summary mustn't already show the link.
func offersNeoLink(isNeoEnabled bool, opts display.Options) bool {
	return isNeoEnabled && !env.SuppressNeoLink.Value() && !opts.SuppressPermalink && !opts.ShowNeoFeatures
}

// createNeoTaskOnError creates a Neo agent task to help debug errors that occurred during an operation.
func (b *cloudBackend) createNeoTaskOnError(
	ctx context.Context, pulumiOutput string, stackRef backend.StackReference, opts display.Options,
) (*client.NeoTaskResponse, error) {
	if len(pulumiOutput) == 0 {
		return nil, nil
	}

	stackID, err := b.getCloudStackIdentifier(stackRef)
	if err != nil {
		return nil, err
	}

	content := fmt.Sprintf(
		"Help me debug the following Pulumi error for project %s and stack %s:\n\n%s",
		stackID.Project, stackID.Stack.String(), pulumiOutput)

	return b.client.CreateNeoTask(
		ctx, stackID.Owner, content, stackID.Stack.String(), stackID.Project, client.CreateNeoTaskOptions{})
}

type updateMetadata struct {
	version        int
	leaseToken     string
	messages       []apitype.Message
	journalVersion int64
}

func (b *cloudBackend) createAndStartUpdate(
	ctx context.Context, action apitype.UpdateKind, stack backend.Stack,
	op *backend.UpdateOperation, dryRun bool,
) (client.UpdateIdentifier, updateMetadata, error) {
	stackRef := stack.Ref()

	stackID, err := b.getCloudStackIdentifier(stackRef)
	if err != nil {
		return client.UpdateIdentifier{}, updateMetadata{}, err
	}

	metadata := apitype.UpdateMetadata{
		Message:     op.M.Message,
		Environment: op.M.Environment,
	}
	if op.CoherenceWindow != "" {
		if err := checkCoherenceWindowSupport(b.Capabilities(ctx)); err != nil {
			return client.UpdateIdentifier{}, updateMetadata{}, err
		}
		if dryRun && action != apitype.PreviewUpdate && !op.Opts.PreviewOnly {
			return client.UpdateIdentifier{}, updateMetadata{}, errors.New(
				"an update in a coherence window runs without its preview: pass --skip-preview, " +
					"and preview it in its own operation")
		}
	}

	tags, err := backend.GetMergedStackTags(ctx, stack, op.Root, op.Proj, op.StackConfiguration.Config)
	if err != nil {
		return client.UpdateIdentifier{}, updateMetadata{}, fmt.Errorf("getting stack tags: %w", err)
	}

	reqOpts := client.UpdateRequestOptions{Environment: op.StackConfiguration.ManagedEnvironment}

	var update client.UpdateIdentifier
	var version int
	var token string
	var journalVersion int64
	var requiredPolicies []apitype.RequiredPolicy
	var messages []apitype.Message
	var isNeoIntegrationEnabled bool

	if b.Capabilities(ctx).BeginUpdate && os.Getenv("PULUMI_DISABLE_BEGIN_UPDATE") != "true" {
		logging.V(7).Infof("Using combined begin-update endpoint for %s", stackRef)
		resp, err := b.client.BeginUpdate(
			ctx, action, stackID, op.Proj, op.StackConfiguration.Config,
			metadata, op.Opts.Engine, tags, dryRun, op.CoherenceWindow, reqOpts)
		if err != nil {
			if err, ok := err.(*apitype.ErrorResponse); ok && err.Code == 409 {
				conflict := backenderr.ConflictingUpdateError{Err: err}
				return client.UpdateIdentifier{}, updateMetadata{}, conflict
			}
			return client.UpdateIdentifier{}, updateMetadata{}, err
		}

		update = client.UpdateIdentifier{
			StackIdentifier: stackID,
			UpdateKind:      action,
			UpdateID:        resp.UpdateID,
		}
		version = resp.Version
		token = resp.Token
		journalVersion = resp.JournalVersion
		requiredPolicies = resp.RequiredPolicies
		messages = resp.Messages
		isNeoIntegrationEnabled = resp.AISettings.CopilotIsEnabled

		// Cache the deployment, stack tags, and stack for later use.
		b.cachedUpdateData = &cachedUpdateData{
			deployment: resp.Deployment,
			stackTags:  resp.Stack.Tags,
			stackRef:   stackRef,
		}
	} else {
		logging.V(7).Infof("Using legacy create+start update endpoints for %s", stackRef)
		var updateDetails client.CreateUpdateDetails
		update, updateDetails, err = b.client.CreateUpdate(
			ctx, action, stackID, op.Proj, op.StackConfiguration.Config, metadata, op.Opts.Engine, dryRun,
			op.CoherenceWindow, reqOpts)
		if err != nil {
			return client.UpdateIdentifier{}, updateMetadata{}, err
		}

		requiredPolicies = updateDetails.RequiredPolicies
		messages = updateDetails.Messages
		isNeoIntegrationEnabled = updateDetails.IsNeoIntegrationEnabled

		version, token, journalVersion, err = b.client.StartUpdate(ctx, update, tags)
		if err != nil {
			if err, ok := err.(*apitype.ErrorResponse); ok && err.Code == 409 {
				conflict := backenderr.ConflictingUpdateError{Err: err}
				return client.UpdateIdentifier{}, updateMetadata{}, conflict
			}
			return client.UpdateIdentifier{}, updateMetadata{}, err
		}
	}

	//
	// TODO[pulumi-service#3745]: Move this to the plugin-gathering routine when we have a dedicated
	// service API when for getting a list of the required policies to run.
	//
	// For now, this list is given to us when we start an update; yet, the list of analyzers to boot
	// is given to us by CLI flag, and passed to the step generator (which lazily instantiates the
	// plugins) via `op.Opts.Engine.Analyzers`. Since the "start update" API request is sent well
	// after this field is populated, we instead populate the `RequiredPlugins` field here.
	//
	// Once this API is implemented, we can safely move these lines to the plugin-gathering code,
	// which is much closer to being the "correct" place for this stuff.
	//
	for _, policy := range requiredPolicies {
		op.Opts.Engine.RequiredPolicies = append(
			op.Opts.Engine.RequiredPolicies, newCloudRequiredPolicy(b.client, b, policy, update.Owner))
	}

	// Provide ESC environment resolver for local policy packs.
	op.Opts.Engine.PolicyEnvResolver = NewLocalPolicyEnvironmentResolver(b, update.Owner)

	// Any non-preview update will be considered part of the stack's update history.
	if action != apitype.PreviewUpdate {
		logging.V(7).Infof("Stack %s being updated to version %d", stackRef, version)
	}

	userName, _, _, err := b.CurrentUser()
	if err != nil {
		userName = "unknown"
	}
	// Check if the user's org (stack's owner) has Neo enabled. If not, we don't show Neo features.
	isNeoEnabled := isNeoIntegrationEnabled
	b.neoEnabledForCurrentProject = &isNeoEnabled
	neoEnabledValueString := "is"
	if !isNeoEnabled {
		op.Opts.Display.ShowNeoFeatures = false
		neoEnabledValueString = "is not"
	}
	if !offersNeoLink(isNeoEnabled, op.Opts.Display) {
		op.Opts.Display.OfferNeoLink = nil
	}
	logging.V(7).Infof("Neo in org '%s' %s enabled for user '%s'",
		stackID.Owner, neoEnabledValueString, userName)

	return update, updateMetadata{
		version:        version,
		leaseToken:     token,
		messages:       messages,
		journalVersion: journalVersion,
	}, nil
}

func cloudPersistenceUsesJournal(journalVersion int64, journalingDisabled bool) bool {
	// Note that we intentionally only accept versions 1 and 2 of the journal here. If we ever want to evolve the API,
	// we can send a newer version than 2, and switch out the API completely on the server side, while the client will
	// continue working with the non-journaling snapshotter. This will be slower but won't be a breaking change for
	// older clients.
	return !journalingDisabled && (journalVersion == 1 || journalVersion == 2)
}

// cloudPersistenceSupportsStateMigrations reports whether the persistence mode selected for an update can store a state
// migration. Journal v1 cannot, while legacy snapshot persistence and journal v2 can.
func cloudPersistenceSupportsStateMigrations(journalVersion int64, journalingDisabled bool) bool {
	if !cloudPersistenceUsesJournal(journalVersion, journalingDisabled) {
		return true // Snapshot persistence supports migrations.
	}
	return journalVersion == 2
}

// apply actually performs the provided type of update on a stack hosted in the Pulumi Cloud.
func (b *cloudBackend) apply(
	ctx context.Context, kind apitype.UpdateKind, stack backend.Stack,
	op backend.UpdateOperation, opts backend.ApplierOptions,
	events chan<- engine.Event,
) (*deploy.Plan, sdkDisplay.ResourceChanges, *deploy.Snapshot, error) {
	resetKeepRunning := nosleep.KeepRunning()
	defer resetKeepRunning()

	err := backend.CurrentProjectContradictsWorkspace(b.currentProject, stack.Ref())
	if err != nil {
		return nil, nil, nil, err
	}

	actionLabel := backend.ActionLabel(kind, opts.DryRun)
	if op.Opts.Display.IsInteractive && !op.Opts.Display.JSONDisplay && !op.Opts.Display.SummaryJSON {
		clearStatus := terminalstatus.Working(op.Opts.Display.Stderr, actionLabel)
		defer clearStatus()
	}

	if !op.Opts.Display.JSONDisplay && !op.Opts.Display.SummaryJSON {
		// We're about to print the first line of output, record the time it took to get here. This is more of a metric
		// than a logical span, but this is a convenient way to record this information.
		if startTime, ok := cmdutil.ProcessStartTimeFromContext(ctx); ok && cmdutil.IsOTelEnabled() {
			tracer := otel.Tracer("pulumi-cli")
			_, span := tracer.Start(ctx, "time-to-first-print", oteltrace.WithTimestamp(startTime))
			span.End()
		}
		// Print a banner so it's clear this is going to the cloud.
		fmt.Printf(op.Opts.Display.Color.Colorize(
			colors.SpecHeadline+"%s (%s)"+colors.Reset+"\n\n"), actionLabel, stack.Ref())
	}

	// Create an update object to persist results.
	update, updateMeta, err := b.createAndStartUpdate(ctx, kind, stack, &op, opts.DryRun)
	if err != nil {
		return nil, nil, nil, err
	}
	// BeginUpdate cached the pre-update deployment/tags for the engine's initial reads; it is
	// stale once this update mutates state, so drop it when apply returns. Otherwise a later
	// version==nil ExportDeployment in the same process (e.g. `pulumi import --generate-code`
	// reading post-import state) would get the empty pre-import snapshot back.
	defer func() { b.cachedUpdateData = nil }()

	if b.isNeoFeaturesEnabled(op.Opts.Display) {
		if !b.Capabilities(ctx).CopilotSummarizeErrorV1 {
			logging.V(7).Infof("CopilotSummarizeErrorV1 is not supported by the backend")
		} else {
			originalEvents := events
			// New var as we need a bidirectional channel type to be able to read from it.
			eventsChannel := make(chan engine.Event)
			events = eventsChannel

			var renderEvents []engine.Event
			done := make(chan bool)
			go func() {
				for e := range eventsChannel {
					// Forward all events from the engine to the original channel.
					// (e.g. PreviewThenPrompt also saves events to be able to generate a diff on request).
					if originalEvents != nil {
						originalEvents <- e
					}
					// Do not send internal events to the neo summary as they are not displayed to the user either.
					// We can skip Ephemeral events as well as we want to display the "final" output.
					if e.Internal() || e.Ephemeral() {
						continue
					}
					renderEvents = append(renderEvents, e)
				}
				done <- true
			}()
			defer func() {
				close(eventsChannel)
				<-done
				b.renderAndSummarizeOutput(ctx, kind, stack, op, renderEvents, update, updateMeta, opts.DryRun)
			}()
		}
	}

	// Display messages from the backend if present.
	displayBackendMessages(updateMeta.messages)

	// realPermalink is the actual console permalink; the event carries this rather than the
	// display permalink below, which may be swapped for an agent-account claim URL.
	realPermalink := b.getPermalink(update, updateMeta.version, opts.DryRun)
	permalink, permalinkLabel := permalinkForDisplay(ctx, b.url, realPermalink)
	op.Opts.Display.PermalinkLabel = permalinkLabel
	updateStartedEvent := engine.NewEvent(engine.UpdateStartedEventPayload{
		UpdateID:  update.UpdateID,
		Version:   updateMeta.version,
		Permalink: realPermalink,
	})
	return b.runEngineAction(
		ctx, kind, stack.Ref(), op, update, updateMeta.leaseToken,
		permalink, updateStartedEvent, events, opts.DryRun, updateMeta.journalVersion)
}

// getPermalink returns a link to the update in the Pulumi Console.
func (b *cloudBackend) getPermalink(update client.UpdateIdentifier, version int, preview bool) string {
	base := b.cloudConsoleStackPath(update.StackIdentifier)
	if !preview {
		return b.CloudConsoleURL(base, "updates", strconv.Itoa(version))
	}
	return b.CloudConsoleURL(base, "previews", update.UpdateID)
}

// agentClaimPermalinkLabel replaces the default permalink label when the
// permalink is swapped for the agent account's claim URL.
const agentClaimPermalinkLabel = "Claim this account to view in Pulumi Cloud"

// permalinkForDisplay returns the permalink to display for an update together
// with an optional label override.
func permalinkForDisplay(ctx context.Context, cloudURL, permalink string) (string, string) {
	if !AgentCredentialsUsed(ctx, cloudURL) {
		return permalink, ""
	}
	if claim, err := workspace.GetAgentClaim(); err == nil &&
		claim.CloudURL == cloudURL && claim.Active(time.Now()) {
		return claim.ClaimURL, agentClaimPermalinkLabel
	}
	return "", ""
}

func checkCoherenceWindowSupport(caps apitype.Capabilities) error {
	if !caps.StackOutputs {
		return errors.New("the Pulumi Cloud backend does not support coherence windows")
	}
	return checkCapabilityVersion("coherence windows", caps.CoherenceWindowsVersion)
}

func checkCapabilityVersion(feature string, version int) error {
	switch version {
	case 0:
		return fmt.Errorf("the Pulumi Cloud backend does not support %s", feature)
	case 1:
		return nil
	default:
		return fmt.Errorf("this version of the Pulumi CLI is too old for the %s of this Pulumi Cloud backend; "+
			"see https://www.pulumi.com/docs/install/ to upgrade", feature)
	}
}

// pluginCloudCredentialEnv returns the Pulumi Cloud credentials passed to the plugins of a started update: the
// credential helper's, or, for a stored login with a refresh token, a token the service binds to the update.
// Otherwise, or if the service cannot issue such a token, it returns fallback.
func (b *cloudBackend) pluginCloudCredentialEnv(
	ctx context.Context, update client.UpdateIdentifier, fallback map[string]string,
) map[string]string {
	if b.helper != nil && b.helper.HasHTTP() {
		return b.helper.PluginEnv()
	}
	if !b.refreshable || env.AccessToken.Value() != "" {
		return fallback
	}
	token, err := b.client.CreateUpdatePluginToken(ctx, update)
	if err != nil {
		logging.V(7).Infof("Could not get a plugin token for update %s, using the default credentials: %v",
			update.UpdateID, err)
		return fallback
	}
	return map[string]string{
		env.APIURL.Var().Name():      b.url,
		env.AccessToken.Var().Name(): token,
	}
}

func (b *cloudBackend) runEngineAction(
	ctx context.Context, kind apitype.UpdateKind, stackRef backend.StackReference,
	op backend.UpdateOperation, update client.UpdateIdentifier, token, permalink string,
	updateStartedEvent engine.Event,
	callerEventsOpt chan<- engine.Event, dryRun bool, journalVersion int64,
) (*deploy.Plan, sdkDisplay.ResourceChanges, *deploy.Snapshot, error) {
	contract.Assertf(token != "", "persisted actions require a token")
	op.Opts.Engine.CloudCredentialEnv = b.pluginCloudCredentialEnv(ctx, update, op.Opts.Engine.CloudCredentialEnv)

	// Send synchronously before anything can fail, so the caller always gets it and the send
	// can't outlive the caller's channel. Not sent to the display: it would land in the event log.
	if callerEventsOpt != nil {
		callerEventsOpt <- updateStartedEvent
	}

	u, tokenSource, err := b.newUpdate(ctx, stackRef, op, update, token)
	if err != nil {
		return nil, nil, nil, err
	}

	var outputsRecorder *stackOutputsRecorder
	if op.CoherenceWindow != "" {
		b.readingUpdateID.Store(&update.UpdateID)
		defer b.readingUpdateID.Store(nil)
		if dryRun {
			outputsRecorder = newStackOutputsRecorder(u.Target.Snapshot)
		}
	}

	// displayEvents renders the event to the console and Pulumi service. The processor for the
	// will signal all events have been proceed when a value is written to the displayDone channel.
	displayEvents := make(chan engine.Event)
	displayDone := make(chan bool)

	go b.recordAndDisplayEvents(
		ctx, tokenSource, update,
		backend.ActionLabel(kind, dryRun), kind, stackRef, op, permalink,
		displayEvents, displayDone, op.Opts.Display, dryRun)

	if err := pkgLogging.RenameCurrentLogger(string(stackRef.FullyQualifiedName()), update.UpdateID); err != nil {
		logging.V(3).Infof("encrypted log failed to rename: %v", err)
	}

	// The engineEvents channel receives all events from the engine, which we then forward onto other
	// channels for actual processing. (displayEvents and callerEventsOpt.)
	engineEvents := make(chan engine.Event)
	eventsDone := make(chan bool)
	go func() {
		for e := range engineEvents {
			outputsRecorder.record(e)
			displayEvents <- e
			if callerEventsOpt != nil {
				callerEventsOpt <- e
			}
		}

		close(eventsDone)
	}()

	// We only need a snapshot manager if we're doing an update.
	var combinedManager *engine.CombinedManager
	var snapshotManager *backend.SnapshotManager
	var snapshotJournaler *backend.SnapshotJournaler
	var validationErrs []error
	journalPersister := &backend.ValidatingPersister{
		ErrorFunc: func(err error) {
			if err != nil {
				validationErrs = append(validationErrs,
					fmt.Errorf("journal snapshot validation error: %w", err))
			}
		},
	}
	journalingDisabled := env.DisableJournaling.Value()
	if kind != apitype.PreviewUpdate && !dryRun {
		if cloudPersistenceUsesJournal(journalVersion, journalingDisabled) {
			snapshotJournaler := journal.NewJournaler(ctx, b.client, update, tokenSource, op.SecretsManager)
			journalManager, err := engine.NewJournalSnapshotManagerWithVersion(
				snapshotJournaler, u.Target.Snapshot, op.SecretsManager, journalVersion)
			if err != nil {
				return nil, nil, nil, err
			}
			// Attach a sidecar legacy SnapshotManager with a DiscardPersister so we can return the
			// final in-memory snapshot to callers (e.g. `pulumi import` for codegen). All real
			// persistence happens via the journaler; the sidecar only tracks state in memory.
			snapshotManager = backend.NewSnapshotManager(
				backend.DiscardPersister{}, op.SecretsManager, u.Target.Snapshot, nil)
			combinedManager = &engine.CombinedManager{
				Managers:          []engine.SnapshotManager{journalManager, snapshotManager},
				CollectErrorsOnly: []bool{false, true},
			}
		} else {
			persister := b.newSnapshotPersister(ctx, update, tokenSource)
			snapshotJournaler, err = backend.NewSnapshotJournaler(
				ctx, journalPersister, op.SecretsManager, op.SecretsProvider, u.Target.Snapshot)
			if err != nil {
				return nil, nil, nil, err
			}
			// The shadow journal is local-only (it validates snapshots against the legacy snapshot manager),
			// so it always supports the latest journal version.
			journalManager, err := engine.NewJournalSnapshotManagerWithVersion(
				snapshotJournaler, u.Target.Snapshot, op.SecretsManager, apitype.LatestJournalVersion)
			if err != nil {
				return nil, nil, nil, err
			}
			snapshotManager = backend.NewSnapshotManager(persister, op.SecretsManager, u.Target.Snapshot, engineEvents)
			combinedManager = &engine.CombinedManager{
				Managers:          []engine.SnapshotManager{snapshotManager, journalManager},
				CollectErrorsOnly: []bool{false, true},
			}
		}
	} else {
		// For preview and dry-run (preview-only) operations we still want the engine to build an
		// in-memory snapshot so callers (e.g. `pulumi import --preview-only`) can consume it. Wire
		// up a plain SnapshotManager with a discarding persister: resources are mutated in memory
		// as the engine executes steps, but nothing is persisted to the service or the shadow
		// journal.
		snapshotManager = backend.NewSnapshotManager(
			backend.DiscardPersister{}, op.SecretsManager, u.Target.Snapshot, engineEvents)
		combinedManager = &engine.CombinedManager{
			Managers: []engine.SnapshotManager{snapshotManager},
		}
	}

	// Depending on the action, kick off the relevant engine activity.  Note that we don't immediately check and
	// return error conditions, because we will do so below after waiting for the display channels to close.
	cancellationScope := op.Scopes.NewScope(ctx, engineEvents, dryRun)
	snapshotManagerClosed := false
	engineCtx := &engine.Context{
		Cancel:        cancellationScope.Context(),
		Events:        engineEvents,
		BackendClient: httpstateBackendClient{backend: backend.NewBackendClient(b, op.SecretsProvider)},
		SnapshotManagerCapabilities: engine.SnapshotManagerCapabilities{
			StateMigrations: cloudPersistenceSupportsStateMigrations(journalVersion, journalingDisabled),
		},
		FinalizeUpdateFunc: func() {
			if snapshotManager == nil || snapshotJournaler == nil {
				return
			}
			err := errors.Join(validationErrs...)
			err = errors.Join(err, combinedManager.Close())
			err = errors.Join(err, errors.Join(combinedManager.Errors()...))
			snapshotManagerClosed = true
			deployment, snapErr := snapshotManager.Deployment()
			if snapErr != nil {
				err = errors.Join(err, fmt.Errorf("retrieving deployment for final snapshot: %w", snapErr))
			}
			err = errors.Join(err, snapshot.AssertEqual(deployment.Deployment, journalPersister.Snap))
			if snapshotJournaler != nil {
				for _, e := range snapshotJournaler.Errors() {
					err = errors.Join(err, e)
				}
			}
			if err != nil {
				engineEvents <- engine.NewEvent(engine.ErrorEventPayload{
					Error: fmt.Sprintf("snapshot mismatch: %s", err),
				})
			}
		},
	}
	if combinedManager != nil {
		engineCtx.SnapshotManager = combinedManager
	}
	if parentSpan := opentracing.SpanFromContext(ctx); parentSpan != nil {
		engineCtx.ParentSpan = parentSpan.Context()
	}

	if op.Opts.Engine.HostFactory == nil {
		op.Opts.Engine.HostFactory = backend.DefaultHostFactory(b.GetReadOnlyCloudRegistry())
	}

	if notice := op.StackConfiguration.ManagedEnvironmentNotice; notice != "" {
		engineEvents <- engine.NewEvent(engine.StdoutEventPayload{
			Message: logging.FilterString(notice),
			Color:   op.Opts.Display.Color,
		})
	}

	var plan *deploy.Plan
	var changes sdkDisplay.ResourceChanges
	var updateErr error
	switch kind {
	case apitype.PreviewUpdate:
		plan, changes, updateErr = engine.Update(u, engineCtx, op.Opts.Engine, true)
	case apitype.UpdateUpdate:
		plan, changes, updateErr = engine.Update(u, engineCtx, op.Opts.Engine, dryRun)
	case apitype.ResourceImportUpdate:
		_, changes, updateErr = engine.Import(u, engineCtx, op.Opts.Engine, op.Imports, dryRun)
	case apitype.RefreshUpdate:
		if op.Opts.Engine.RefreshProgram {
			_, changes, updateErr = engine.RefreshV2(u, engineCtx, op.Opts.Engine, dryRun)
		} else {
			_, changes, updateErr = engine.Refresh(u, engineCtx, op.Opts.Engine, dryRun)
		}
	case apitype.DestroyUpdate:
		if op.Opts.Engine.DestroyProgram {
			_, changes, updateErr = engine.DestroyV2(u, engineCtx, op.Opts.Engine, dryRun)
		} else {
			_, changes, updateErr = engine.Destroy(u, engineCtx, op.Opts.Engine, dryRun)
		}
	case apitype.StackImportUpdate, apitype.RenameUpdate:
		contract.Failf("unexpected %s event", kind)
	default:
		contract.Failf("Unrecognized update kind: %s", kind)
	}

	// Wait for dependent channels to finish processing engineEvents before closing.
	<-displayDone
	cancellationScope.Close() // Don't take any cancellations anymore, we're shutting down.
	close(engineEvents)
	// Capture the final in-memory snapshot before closing the manager; Snap() is safe to call now
	// that the engine has returned.
	var snap *deploy.Snapshot
	if snapshotManager != nil {
		snap = snapshotManager.Snap()
	}
	if combinedManager != nil && !snapshotManagerClosed {
		err = combinedManager.Close()
		// If the snapshot manager failed to close, we should return that error.
		// Even though all the parts of the operation have potentially succeeded, a
		// snapshotting failure is likely to rear its head on the next
		// operation/invocation (e.g. an invalid snapshot that fails integrity
		// checks, or a failure to write that means the snapshot is incomplete).
		// Reporting now should make debugging and reporting easier.
		if err != nil {
			return plan, changes, snap, fmt.Errorf("writing snapshot: %w", err)
		}
	}

	// Make sure that the goroutine writing to displayEvents and callerEventsOpt
	// has exited before proceeding
	<-eventsDone
	close(displayEvents)

	// Mark the update as complete.
	status := cloudapitype.AppUpdateStatusSucceeded
	if updateErr != nil {
		status = cloudapitype.AppUpdateStatusFailed
	}
	var outputs *apitype.StackOutputsResponse
	if status == cloudapitype.AppUpdateStatusSucceeded {
		var err error
		if outputs, err = outputsRecorder.response(ctx, op.SecretsManager); err != nil {
			// Fail rather than let the coherence window read this preview as having no outputs.
			status = cloudapitype.AppUpdateStatusFailed
			updateErr = result.MergeBails(updateErr, fmt.Errorf("recording stack outputs: %w", err))
		}
	}
	completeErr := b.completeUpdate(ctx, tokenSource, update, status, outputs)
	if completeErr != nil {
		updateErr = result.MergeBails(updateErr, fmt.Errorf("failed to complete update: %w", completeErr))
	}

	return plan, changes, snap, updateErr
}

func (b *cloudBackend) CancelCurrentUpdate(ctx context.Context, stackRef backend.StackReference) error {
	stackID, err := b.getCloudStackIdentifier(stackRef)
	if err != nil {
		return err
	}
	stack, err := b.client.GetStack(ctx, stackID)
	if err != nil {
		return err
	}

	if stack.ActiveUpdate == "" {
		return fmt.Errorf("stack %v has never been updated", stackRef)
	}

	// Compute the update identifier and attempt to cancel the update.
	//
	// NOTE: the update kind is not relevant; the same endpoint will work for updates of all kinds.
	updateID := client.UpdateIdentifier{
		StackIdentifier: stackID,
		UpdateKind:      apitype.UpdateUpdate,
		UpdateID:        stack.ActiveUpdate,
	}
	return b.client.CancelUpdate(ctx, updateID)
}

func (b *cloudBackend) GetHistory(
	ctx context.Context,
	stackRef backend.StackReference,
	pageSize int,
	page int,
) ([]backend.UpdateInfo, error) {
	stack, err := b.getCloudStackIdentifier(stackRef)
	if err != nil {
		return nil, err
	}

	updates, err := b.client.GetStackUpdates(ctx, stack, pageSize, page)
	if err != nil {
		return nil, fmt.Errorf("failed to get stack updates: %w", err)
	}

	// Convert apitype.UpdateInfo objects to the backend type.
	beUpdates := slice.Prealloc[backend.UpdateInfo](len(updates))
	for _, update := range updates {
		// Convert types from the apitype package into their internal counterparts.
		cfg, err := convertConfig(update.Config)
		if err != nil {
			return nil, fmt.Errorf("converting configuration: %w", err)
		}

		beUpdates = append(beUpdates, backend.UpdateInfo{
			Version:         update.Version,
			Kind:            update.Kind,
			Message:         update.Message,
			Environment:     update.Environment,
			Config:          cfg,
			Result:          backend.UpdateResult(update.Result),
			StartTime:       update.StartTime,
			EndTime:         update.EndTime,
			ResourceChanges: convertResourceChanges(update.ResourceChanges),
		})
	}

	return beUpdates, nil
}

// GetLatestStackPreview returns the stack's most recent preview operation, or nil if it has none.
func (b *cloudBackend) GetLatestStackPreview(
	ctx context.Context,
	stackRef backend.StackReference,
) (*apitype.StackPreview, error) {
	stack, err := b.getCloudStackIdentifier(stackRef)
	if err != nil {
		return nil, err
	}

	previews, err := b.client.GetLatestStackPreviews(ctx, stack)
	if err != nil {
		return nil, fmt.Errorf("failed to get stack previews: %w", err)
	}
	if len(previews) == 0 {
		return nil, nil
	}
	return &previews[0], nil
}

func (b *cloudBackend) GetLatestConfiguration(ctx context.Context,
	stack backend.Stack,
) (backend.LatestConfiguration, error) {
	stackID, err := b.getCloudStackIdentifier(stack.Ref())
	if err != nil {
		return backend.LatestConfiguration{}, err
	}

	cfg, err := b.client.GetLatestConfiguration(ctx, stackID)
	switch {
	case err == client.ErrNoPreviousDeployment:
		return backend.LatestConfiguration{}, backenderr.ErrNoPreviousDeployment
	case err != nil:
		return backend.LatestConfiguration{}, err
	default:
		return backend.LatestConfiguration(cfg), nil
	}
}

// convertResourceChanges converts the apitype version of sdkDisplay.ResourceChanges into the internal version.
func convertResourceChanges(changes map[apitype.OpType]int) sdkDisplay.ResourceChanges {
	b := make(sdkDisplay.ResourceChanges)
	for k, v := range changes {
		b[sdkDisplay.StepOp(k)] = v
	}
	return b
}

// convertConfig converts the apitype version of config.Map into the internal version.
func convertConfig(apiConfig map[string]apitype.ConfigValue) (config.Map, error) {
	c := make(config.Map)
	for rawK, rawV := range apiConfig {
		k, err := config.ParseKey(rawK)
		if err != nil {
			return nil, err
		}
		if rawV.Object {
			if rawV.Secret {
				c[k] = config.NewSecureObjectValue(rawV.String)
			} else {
				c[k] = config.NewObjectValue(rawV.String)
			}
		} else {
			if rawV.Secret {
				c[k] = config.NewSecureValue(rawV.String)
			} else {
				c[k] = config.NewValue(rawV.String)
			}
		}
	}
	return c, nil
}

// ExportDeployment exports a deployment _from_ the backend service.
// This will return the stack state that was being stored on the backend service.
func (b *cloudBackend) ExportDeployment(ctx context.Context,
	stack backend.Stack,
) (*apitype.UntypedDeployment, error) {
	return b.exportDeployment(ctx, stack.Ref(), nil /* latest */)
}

func (b *cloudBackend) ExportDeploymentForVersion(
	ctx context.Context, stack backend.Stack, version string,
) (*apitype.UntypedDeployment, error) {
	// The Pulumi Console defines versions as a positive integer. Parse the provided version string and
	// ensure it is valid.
	//
	// The first stack update version is 1, and monotonically increasing from there.
	versionNumber, err := strconv.Atoi(version)
	if err != nil || versionNumber <= 0 {
		return nil, fmt.Errorf(
			"%q is not a valid stack version. It should be a positive integer",
			version)
	}

	return b.exportDeployment(ctx, stack.Ref(), &versionNumber)
}

// exportDeployment exports the checkpoint file for a stack, optionally getting a previous version.
func (b *cloudBackend) exportDeployment(
	ctx context.Context, stackRef backend.StackReference, version *int,
) (*apitype.UntypedDeployment, error) {
	if version == nil && b.cachedUpdateData != nil && b.cachedUpdateData.deployment != nil &&
		b.cachedUpdateData.stackRef.String() == stackRef.String() {
		logging.V(7).Infof("Using cached deployment from begin-update for %s", stackRef)
		return b.cachedUpdateData.deployment, nil
	}

	stack, err := b.getCloudStackIdentifier(stackRef)
	if err != nil {
		return nil, err
	}

	deployment, err := b.client.ExportStackDeployment(ctx, stack, version)
	if err != nil {
		return nil, err
	}

	return &deployment, nil
}

// ImportDeployment imports a deployment _into_ the backend. At the end of this operation,
// the deployment provided will be the current state stored on the backend service.
func (b *cloudBackend) ImportDeployment(ctx context.Context, stack backend.Stack,
	deployment *apitype.UntypedDeployment,
) error {
	stackID, err := b.getCloudStackIdentifier(stack.Ref())
	if err != nil {
		return err
	}

	b.downgradeUntypedDeploymentVersionIfNeeded(ctx, deployment)

	update, err := b.client.ImportStackDeployment(ctx, stackID, deployment)
	if err != nil {
		return err
	}

	// Wait for the import to complete, which also polls and renders event output to STDOUT.
	status, err := b.waitForUpdate(
		ctx, backend.ActionLabel(apitype.StackImportUpdate, false /*dryRun*/), update,
		display.Options{Color: colors.Always})
	if err != nil {
		return fmt.Errorf("waiting for import: %w", err)
	} else if status != cloudapitype.AppUpdateStatusSucceeded {
		return fmt.Errorf("import unsuccessful: status %v", status)
	}
	return nil
}

var projectNameCleanRegexp = regexp.MustCompile("[^a-zA-Z0-9-_.]")

// cleanProjectName replaces undesirable characters in project names with hyphens. At some point, these restrictions
// will be further enforced by the service, but for now we need to ensure that if we are making a rest call, we
// do this cleaning on our end.
func cleanProjectName(projectName string) string {
	return projectNameCleanRegexp.ReplaceAllString(projectName, "-")
}

// getCloudStackIdentifier converts a backend.StackReference to a client.StackIdentifier for the same logical stack
func (b *cloudBackend) getCloudStackIdentifier(stackRef backend.StackReference) (client.StackIdentifier, error) {
	cloudBackendStackRef, ok := stackRef.(cloudBackendReference)
	if !ok {
		return client.StackIdentifier{}, errors.New("bad stack reference type")
	}

	return client.StackIdentifier{
		Owner:   cloudBackendStackRef.owner,
		Project: cleanProjectName(string(cloudBackendStackRef.project)),
		Stack:   cloudBackendStackRef.name,
	}, nil
}

// Client returns a client object that may be used to interact with this backend.
func (b *cloudBackend) Client() *client.Client {
	return b.client
}

func (b *cloudBackend) ESCClient() esc_client.Client {
	return b.escClient
}

type DisplayEventType string

const (
	UpdateEvent   DisplayEventType = "UpdateEvent"
	ShutdownEvent DisplayEventType = "Shutdown"
)

type displayEvent struct {
	Kind    DisplayEventType
	Payload any
}

// waitForUpdate waits for the current update of a Pulumi program to reach a terminal state. Returns the
// final state. "path" is the URL endpoint to poll for updates.
func (b *cloudBackend) waitForUpdate(ctx context.Context, actionLabel string, update client.UpdateIdentifier,
	displayOpts display.Options,
) (apitype.UpdateStatus, error) {
	events, done := make(chan displayEvent), make(chan bool)
	defer func() {
		events <- displayEvent{Kind: ShutdownEvent, Payload: nil}
		<-done
		close(events)
		close(done)
	}()
	go displayEvents(strings.ToLower(actionLabel), events, done, displayOpts)

	// The UpdateEvents API returns a continuation token to only get events after the previous call.
	var continuationToken *string
	for {
		// Query for the latest update results, including log entries so we can provide active status updates.
		_, results, err := retry.Until(context.Background(), retry.Acceptor{
			Accept: func(try int, nextRetryTime time.Duration) (bool, any, error) {
				return b.tryNextUpdate(ctx, update, continuationToken, try, nextRetryTime)
			},
		})
		if err != nil {
			return cloudapitype.AppUpdateStatusFailed, err
		}

		// We got a result, print it out.
		updateResults := results.(apitype.UpdateResults)
		for _, event := range updateResults.Events {
			events <- displayEvent{Kind: UpdateEvent, Payload: event}
		}

		continuationToken = updateResults.ContinuationToken
		// A nil continuation token means there are no more events to read and the update has finished.
		if continuationToken == nil {
			return updateResults.Status, nil
		}
	}
}

func displayEvents(action string, events <-chan displayEvent, done chan<- bool, opts display.Options) {
	prefix := fmt.Sprintf("%s%s...", cmdutil.EmojiOr("✨ ", "@ "), action)
	spinner, ticker := cmdutil.NewSpinnerAndTicker(prefix, nil, opts.Color, 8 /*timesPerSecond*/, opts.SuppressProgress)

	defer func() {
		spinner.Reset()
		ticker.Stop()
		done <- true
	}()

	for {
		select {
		case <-ticker.C:
			spinner.Tick()
		case event := <-events:
			if event.Kind == ShutdownEvent {
				return
			}

			// Pluck out the string.
			payload := event.Payload.(apitype.UpdateEvent)
			if raw, ok := payload.Fields["text"]; ok && raw != nil {
				if text, ok := raw.(string); ok {
					text = opts.Color.Colorize(text)

					// Choose the stream to write to (by default stdout).
					var stream io.Writer
					if payload.Kind == apitype.StderrEvent {
						stream = os.Stderr
					} else {
						stream = os.Stdout
					}

					if text != "" {
						spinner.Reset()
						fmt.Fprint(stream, text)
					}
				}
			}
		}
	}
}

// tryNextUpdate tries to get the next update for a Pulumi program.  This may time or error out, which results in a
// false returned in the first return value.  If a non-nil error is returned, this operation should fail.
func (b *cloudBackend) tryNextUpdate(ctx context.Context, update client.UpdateIdentifier, continuationToken *string,
	try int, nextRetryTime time.Duration,
) (bool, any, error) {
	// If there is no error, we're done.
	results, err := b.client.GetUpdateEvents(ctx, update, continuationToken)
	if err == nil {
		return true, results, nil
	}

	// There are three kinds of errors we might see:
	//     1) Expected HTTP errors (like timeouts); silently retry.
	//     2) Unexpected HTTP errors (like Unauthorized, etc); exit with an error.
	//     3) Anything else; this could be any number of things, including transient errors (flaky network).
	//        In this case, we warn the user and keep retrying; they can ^C if it's not transient.
	warn := true
	if errResp, ok := err.(*apitype.ErrorResponse); ok {
		if errResp.Code == 504 {
			// If our request to the Pulumi Service returned a 504 (Gateway Timeout), ignore it and keep
			// continuing.  The sole exception is if we've done this 10 times.  At that point, we will have
			// been waiting for many seconds, and want to let the user know something might be wrong.
			if try < 10 {
				warn = false
			}
			logging.V(3).Infof("Expected %s HTTP %d error after %d retries (retrying): %v",
				b.CloudURL(), errResp.Code, try, err)
		} else {
			// Otherwise, we will issue an error.
			logging.V(3).Infof("Unexpected %s HTTP %d error after %d retries (erroring): %v",
				b.CloudURL(), errResp.Code, try, err)
			return false, nil, err
		}
	} else {
		logging.V(3).Infof("Unexpected %s error after %d retries (retrying): %v", b.CloudURL(), try, err)
	}

	// Issue a warning if appropriate.
	if warn {
		b.d.Warningf(diag.Message("" /*urn*/, "error querying update status: %v"), err)
		b.d.Warningf(diag.Message("" /*urn*/, "retrying in %vs... ^C to stop (this will not cancel the update)"),
			nextRetryTime.Seconds())
	}

	return false, nil, nil
}

func exchangeOidcToken(
	ctx context.Context,
	sink diag.Sink,
	cloudURL string,
	insecure bool,
	oidcTokenSource string,
	organization string,
	scope string,
	expiration time.Duration,
) (string, time.Time, error) {
	if oidcTokenSource == "" {
		return "", time.Time{}, ErrUnauthorized
	}
	tokenValue, err := getTokenValue(oidcTokenSource)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("OIDC token exchange failed: Failed to read OIDC token: %w", err)
	}
	now := time.Now()
	resp, err := client.NewClient(cloudURL, "", insecure, sink).
		ExchangeOidcToken(ctx, tokenValue, organization, scope, expiration)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("OIDC token exchange failed: %w", err)
	}
	// TODO(https://github.com/pulumi/pulumi/issues/20986): Return expiresIn within TokenInformation.
	expiresAt := now.Add(time.Duration(resp.ExpiresIn) * time.Second)
	return resp.AccessToken, expiresAt, nil
}

// getTokenValue retrieves the token value from the provided source.
// The source can be a raw token or a file path prefixed with "file://".
// Note that token values are expected to be in a specific format (e.g. JWT).
// Token values are not verified for authenticity here as we are running on client side only.
// Authenticity is verified by the server when the token is used.
func getTokenValue(source string) (string, error) {
	if isExpectedTokenFormat(source) {
		return source, nil
	} else if after, ok := strings.CutPrefix(source, "file://"); ok {
		filePath := after
		data, err := os.ReadFile(filePath)
		if err != nil {
			return "", fmt.Errorf("reading token from file '%s': %w", filePath, err)
		}
		fileToken := strings.TrimSpace(string(data))
		if fileToken == "" {
			return "", fmt.Errorf("file '%s' is empty", filePath)
		}
		if !isExpectedTokenFormat(fileToken) {
			return "", fmt.Errorf("unexpected token format in file '%s'", filePath)
		}
		return fileToken, nil
	}
	return "", fmt.Errorf("must be JWT or 'file://filepath'. Got '%s'", source)
}

// isExpectedTokenFormat checks whether the provided token is in an expected format (e.g. JWT).
func isExpectedTokenFormat(token string) bool {
	if _, _, err := jwt.NewParser().ParseUnverified(token, jwt.MapClaims{}); err == nil {
		return true
	}
	return false
}

// getAccountDetails makes a request to get the authenticated user. If it returns a successful response,
// we know the access token is valid and a managed or self-hosted cloud backend is used.
//
// When refreshToken is non-empty, the request goes through a wrapper-equipped client that
// transparently exchanges it for a new access token on 401 and retries once. onRefresh, if set,
// receives the refreshed (access, refresh) pair so the caller can persist them.
func getAccountDetails(
	ctx context.Context,
	cloudURL string,
	insecure bool,
	accessToken, refreshToken string,
	onRefresh func(accessToken string, accessTokenExpiresAt time.Time, refreshToken string) error,
) (string, []string, *workspace.TokenInformation, error) {
	apiClient := client.NewClient(cloudURL, accessToken, insecure, cmdutil.Diag()).
		WithRefresh(refreshToken, onRefresh)
	username, organizations, tokenInfo, err := apiClient.GetPulumiAccountDetails(ctx)
	if errors.Is(err, backenderr.LoginRequiredError{}) {
		return "", nil, nil, ErrUnauthorized
	}
	return username, organizations, tokenInfo, err
}

// UpdateStackTags updates the stacks's tags, replacing all existing tags.
func (b *cloudBackend) UpdateStackTags(ctx context.Context,
	stack backend.Stack, tags map[apitype.StackTagName]string,
) error {
	stackID, err := b.getCloudStackIdentifier(stack.Ref())
	if err != nil {
		return err
	}

	return b.client.UpdateStackTags(ctx, stackID, tags)
}

func (b *cloudBackend) DestroyStackDeploymentSettings(ctx context.Context, stack backend.Stack) error {
	stackID, err := b.getCloudStackIdentifier(stack.Ref())
	if err != nil {
		return err
	}

	return b.client.DestroyStackDeploymentSettings(ctx, stackID)
}

func (b *cloudBackend) GetGHAppIntegration(
	ctx context.Context, stack backend.Stack,
) (*apitype.GitHubAppIntegration, error) {
	stackID, err := b.getCloudStackIdentifier(stack.Ref())
	if err != nil {
		return nil, err
	}

	return b.client.GetGHAppIntegration(ctx, stackID)
}

func (b *cloudBackend) GetStackDeploymentSettings(ctx context.Context,
	stack backend.Stack,
) (*apitype.DeploymentSettings, error) {
	stackID, err := b.getCloudStackIdentifier(stack.Ref())
	if err != nil {
		return nil, err
	}

	return b.client.GetStackDeploymentSettings(ctx, stackID)
}

func (b *cloudBackend) RunDeployment(ctx context.Context, stackRef backend.StackReference,
	req apitype.CreateDeploymentRequest, opts display.Options, deploymentInitiator string,
	suppressStreamLogs bool,
) error {
	stackID, err := b.getCloudStackIdentifier(stackRef)
	if err != nil {
		return err
	}

	resp, err := b.client.CreateDeployment(ctx, stackID, req, deploymentInitiator)
	if err != nil {
		return err
	}
	id := resp.ID

	fmt.Print(opts.Color.Colorize(colors.SpecHeadline + "Preparing deployment..." + colors.Reset + "\n\n"))

	if !opts.SuppressPermalink && !opts.JSONDisplay && resp.ConsoleURL != "" {
		fmt.Printf(opts.Color.Colorize(
			colors.SpecHeadline+"View Live: "+
				colors.Underline+colors.BrightBlue+"%s"+colors.Reset+"\n"), resp.ConsoleURL)
	}

	if suppressStreamLogs {
		return nil
	}

	token := ""
	for {
		logs, err := b.client.GetDeploymentLogs(ctx, stackID, id, client.GetDeploymentLogsOptions{
			ContinuationToken: token,
		})
		if err != nil {
			return err
		}

		for _, l := range logs.Lines {
			if l.Header != "" {
				fmt.Print(opts.Color.Colorize(
					"\n" + colors.SpecHeadline + l.Header + ":" + colors.Reset + "\n"))

				// If we see it's a Pulumi operation, rather than outputting the deployment logs,
				// find the associated update and show the normal rendering of the operation's events.
				if l.Header == fmt.Sprintf("pulumi %v", req.Op) {
					fmt.Println()
					return b.showDeploymentEvents(ctx, stackID, apitype.UpdateKind(req.Op), id, opts)
				}
			} else {
				fmt.Print(l.Line)
			}
		}

		// If there are no more logs for the deployment and the deployment has finished or we're not following,
		// then we're done.
		if logs.NextToken == "" {
			break
		}

		// Otherwise, update the token, sleep, and loop around.
		if logs.NextToken == token {
			time.Sleep(500 * time.Millisecond)
		}
		token = logs.NextToken
	}

	deployment, err := b.client.GetDeployment(ctx, stackID, id)
	if err != nil {
		return err
	}
	if deployment.Status == "failed" {
		return errors.New("deployment failed")
	}
	return nil
}

func (b *cloudBackend) showDeploymentEvents(ctx context.Context, stackID client.StackIdentifier,
	kind apitype.UpdateKind, deploymentID string, opts display.Options,
) error {
	getUpdateID := func() (string, int, error) {
		for {
			deployment, err := b.client.GetDeployment(ctx, stackID, deploymentID)
			if err != nil {
				return "", 0, err
			}
			updates, err := b.client.GetDeploymentUpdates(ctx, stackID, deploymentID)
			if err != nil {
				return "", 0, err
			}
			if len(updates) > 0 {
				return updates[0].UpdateID, updates[0].Version, nil
			}

			// Check the deployment status after, so finished deployments with updates can still be returned,
			// but failed deployments without updates will error out. We call GetDeployment before GetDeploymentUpdates
			// to avoid a race condition where the deployment is finished after trying to get the updates, but the
			// updates were not yet created.
			switch deployment.Status {
			case "not-started", "accepted", "running":
			case "failed":
				return "", 0, errors.New("deployment failed")
			default:
				return "", 0, fmt.Errorf("could not find update associated with deployment %s", deploymentID)
			}

			select {
			case <-ctx.Done():
				return "", 0, ctx.Err()
			case <-time.After(500 * time.Millisecond):
			}
		}
	}

	updateID, version, err := getUpdateID()
	if err != nil {
		return err
	}

	dryRun := kind == apitype.PreviewUpdate
	update := client.UpdateIdentifier{
		StackIdentifier: stackID,
		UpdateKind:      kind,
		UpdateID:        updateID,
	}

	events := make(chan engine.Event) // Note: unbuffered, but we assume it won't matter in practice.
	done := make(chan bool)
	stopHelperDiagnostics := b.routeHelperDiagnostics(events, done, opts)
	defer stopHelperDiagnostics()

	// Timings do not display correctly when rendering remote events, so suppress showing them.
	opts.SuppressTimings = true

	permalink := b.getPermalink(update, version, dryRun)
	go display.ShowEvents(
		backend.ActionLabel(kind, dryRun), kind, stackID.Stack, tokens.PackageName(stackID.Project),
		permalink, events, done, opts, dryRun)

	// The UpdateEvents API returns a continuation token to only get events after the previous call.
	var continuationToken *string
	var lastEvent engine.Event
	var opResult apitype.OperationResult
	for {
		resp, err := b.client.GetUpdateEngineEvents(ctx, update, client.GetUpdateEngineEventsOptions{
			ContinuationToken: continuationToken,
		})
		if err != nil {
			return err
		}
		for _, jsonEvent := range resp.Events {
			if jsonEvent.SummaryEvent != nil {
				opResult = jsonEvent.SummaryEvent.Result
			}
			event, err := display.ConvertJSONEvent(jsonEvent)
			if err != nil {
				return err
			}
			lastEvent = event
			events <- event
		}

		continuationToken = resp.ContinuationToken
		// A nil continuation token means there are no more events to read and the update has finished.
		if continuationToken == nil {
			// If the event stream does not terminate with a cancel event, synthesize one here.
			if lastEvent.Type != engine.CancelEvent {
				events <- engine.NewCancelEvent()
			}

			stopHelperDiagnostics()
			close(events)
			<-done
			switch opResult {
			case apitype.OperationResultFailed:
				return errors.New("deployment failed")
			case apitype.OperationResultCanceled:
				return backenderr.CancelledError{Operation: string(kind)}
			case apitype.OperationResultSucceeded:
			}
			return nil
		}

		time.Sleep(500 * time.Millisecond)
	}
}

func (b *cloudBackend) GetDefaultOrg(ctx context.Context) (string, error) {
	org, err := b.defaultOrg.Result(ctx)
	if err != nil {
		return "", err
	}
	return org, nil
}

func (b *cloudBackend) GetCurrentUserOrg(ctx context.Context) (string, error) {
	user, _, tokenInfo, err := b.currentUser(ctx)
	if err != nil {
		return "", err
	}
	if tokenInfo == nil || (tokenInfo.Team == "" && tokenInfo.ServicePrincipal == "") {
		return user, nil
	}
	// tokenInfo.Organization is the organization's display name, not its login, so it cannot be used here.
	if org, err := b.GetDefaultOrg(ctx); err == nil && org != "" {
		return org, nil
	}
	return user, nil
}

type httpstateBackendClient struct {
	backend deploy.BackendClient
}

func (c httpstateBackendClient) GetStackOutputs(
	ctx context.Context,
	name string,
	onDecryptError func(error) error,
) (property.Map, error) {
	// When using the cloud backend, require that stack references are fully qualified so they
	// look like "<org>/<project>/<stack>"
	if strings.Count(name, "/") != 2 {
		return property.Map{}, errors.New(
			"a stack reference's name should be of the form '<organization>/<project>/<stack>'. " +
				"See https://www.pulumi.com/docs/using-pulumi/stack-outputs-and-references/#using-stack-references " +
				"for more information.")
	}

	return c.backend.GetStackOutputs(ctx, name, onDecryptError)
}

func (c httpstateBackendClient) GetStackResourceOutputs(
	ctx context.Context, name string,
) (property.Map, error) {
	return c.backend.GetStackResourceOutputs(ctx, name)
}

// Builds a lazy wrapper around doDetectCapabilities.
func detectCapabilities(
	ctx context.Context,
	d diag.Sink,
	client *client.Client,
) *promise.Promise[apitype.Capabilities] {
	return promise.Run(func() (apitype.Capabilities, error) {
		return doDetectCapabilities(ctx, d, client), nil
	})
}

func doDetectCapabilities(ctx context.Context, d diag.Sink, client *client.Client) apitype.Capabilities {
	resp, err := client.GetCapabilities(ctx)
	if err != nil {
		d.Warningf(diag.Message("" /*urn*/, "failed to get capabilities: %v"), err)
		return apitype.Capabilities{}
	}
	caps, err := resp.Parse()
	if err != nil {
		d.Warningf(diag.Message("" /*urn*/, "failed to decode capabilities: %v"), err)
		return apitype.Capabilities{}
	}

	// Allow users to opt out of deltaCheckpointUpdates even if the backend indicates it should be used. This
	// remains necessary while PULUMI_OPTIMIZED_CHECKPOINT_PATCH has higher memory requirements on the client and
	// may cause out-of-memory issues in constrained environments.
	switch strings.ToLower(os.Getenv("PULUMI_OPTIMIZED_CHECKPOINT_PATCH")) {
	case "0", "false":
		caps.DeltaCheckpointUpdates = nil
	}

	return caps
}

// Builds a lazy wrapper around fetching user info.
func detectUserInfo(
	ctx context.Context,
	d diag.Sink,
	client *client.Client,
	account workspace.Account,
) *promise.Promise[userInfo] {
	return promise.Run(func() (userInfo, error) {
		if account.Username != "" {
			logging.V(1).Infof("found cached username for access token")
			return userInfo{
				username:      account.Username,
				organizations: account.Organizations,
				tokenInfo:     account.TokenInformation,
			}, nil
		}

		logging.V(1).Infof("no username for access token")
		username, orgs, tokenInfo, err := client.GetPulumiAccountDetails(ctx)
		if err != nil {
			d.Warningf(diag.Message("" /*urn*/, "failed to get user account details: %v"), err)
			return userInfo{}, err
		}
		return userInfo{
			username:      username,
			organizations: orgs,
			tokenInfo:     tokenInfo,
		}, nil
	})
}

func (b *cloudBackend) DefaultSecretManager(_ context.Context, _ *workspace.ProjectStack) (secrets.Manager, error) {
	// The default secrets manager for a cloud-backed stack is a cloud secrets manager, which is inherently
	// stack-specific. Thus at the backend level we return nil, deferring to Stack.DefaultSecretManager when the stack has
	// been created.
	return nil, nil
}

func (b *cloudBackend) GetCloudRegistry() (backend.CloudRegistry, error) {
	return newCloudRegistry(b.client), nil
}

func (b *cloudBackend) GetReadOnlyCloudRegistry() registry.Registry {
	return newCloudRegistry(b.client)
}

// downgradeDeploymentVersionIfNeeded downgrades the deployment schema version to 3 if the service does not
// support a higher version. This is necessary to ensure compatibility with versions of the service, such as
// the self-hosted service, that do not support the latest deployment schema version.
func (b *cloudBackend) downgradeDeploymentVersionIfNeeded(
	ctx context.Context, version int, features []string,
) (int, []string) {
	// Downgrade to v3 if the version is greater than 3 and the service does not support it.
	// Version 3 is supported by the service even if the version from capabilities isn't set.
	if version > 3 && b.Capabilities(ctx).DeploymentSchemaVersion <= 3 {
		logging.V(7).Infof("Downgrading deployment schema version %d to 3 for compatibility with backend", version)
		return 3, nil
	}
	return version, features
}

// downgradeUntypedDeploymentVersionIfNeeded downgrades the deployment schema version to 3 if the service does not
// support a higher version. This is necessary to ensure compatibility with versions of the service, such as
// the self-hosted service, that do not support the latest deployment schema version.
func (b *cloudBackend) downgradeUntypedDeploymentVersionIfNeeded(
	ctx context.Context, deployment *apitype.UntypedDeployment,
) {
	if deployment != nil {
		deployment.Version, deployment.Features = b.downgradeDeploymentVersionIfNeeded(
			ctx, deployment.Version, deployment.Features)
	}
}

// displayBackendMessages renders backend-vended messages to the user via the default
// diagnostic sink, mapping each message's severity to the appropriate log level. A trailing
// blank line is printed when any messages are displayed, to separate them from subsequent
// output. If messages is empty, this is a no-op.
func displayBackendMessages(messages []apitype.Message) {
	if len(messages) == 0 {
		return
	}
	for _, msg := range messages {
		m := diag.RawMessage("", msg.Message)
		switch msg.Severity {
		case apitype.MessageSeverityError:
			cmdutil.Diag().Errorf(m)
		case apitype.MessageSeverityWarning:
			cmdutil.Diag().Warningf(m)
		case apitype.MessageSeverityInfo:
			cmdutil.Diag().Infof(m)
		default:
			// Fallback on Info if we don't recognize the severity.
			cmdutil.Diag().Infof(m)
			logging.V(7).Infof("Unknown message severity: %s", msg.Severity)
		}
	}
	fmt.Print("\n")
}
