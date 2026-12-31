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

package auth

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"github.com/spf13/cobra"

	survey "github.com/AlecAivazis/survey/v2"
	surveycore "github.com/AlecAivazis/survey/v2/core"
	pkgauth "github.com/pulumi/pulumi/pkg/v3/auth"
	"github.com/pulumi/pulumi/pkg/v3/auth/credentialhelper"
	pkgBackend "github.com/pulumi/pulumi/pkg/v3/backend"
	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	"github.com/pulumi/pulumi/pkg/v3/backend/diy"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

func NewLoginCmd(ws pkgWorkspace.Context, lm backend.LoginManager, store env.Env) *cobra.Command {
	return (&loginCmd{}).newCommand(ws, lm, store)
}

type loginCmd struct {
	interactive   bool
	chooseAccount func(map[string]workspace.Account, display.Options) (string, error)
}

func (c *loginCmd) newCommand(ws pkgWorkspace.Context, lm backend.LoginManager, store env.Env) *cobra.Command {
	var helperPath string
	var helperArgs []string
	var cloudURL string
	var defaultOrg string
	var localMode bool
	var insecure bool
	var interactive bool
	var ephemeral bool

	var oidcToken string
	var oidcOrg string
	var oidcTeam string
	var oidcUser string
	var oidcExpiration string

	cmd := &cobra.Command{
		Use:   "login",
		Short: "Log in to a Pulumi state backend",
		Long: "Log in to a Pulumi state backend.\n" +
			"\n" +
			"With no arguments, this command logs in to Pulumi Cloud:\n" +
			"\n" +
			"    $ pulumi login\n" +
			"\n" +
			"If `PULUMI_ACCESS_TOKEN` is set, that token is used. Otherwise, the command prompts for an\n" +
			"access token and offers to open a browser where you can create one.\n" +
			"\n" +
			"A coding agent whose user has no account can log in to a temporary one instead. The command prints\n" +
			"a link that the user can open to claim the account and keep its stacks and environments:\n" +
			"\n" +
			"    $ pulumi login --ephemeral\n" +
			"\n" +
			"To log in to a self-hosted Pulumi Cloud, pass its API URL:\n" +
			"\n" +
			"    $ pulumi login https://api.pulumi.acmecorp.com\n" +
			"\n" +
			"For either, `--default-org` sets the organization to use when a command doesn't name one, and\n" +
			"`--interactive` lists the accounts you're already logged in to so you can choose among them.\n" +
			"\n" +
			"To manage state yourself, pass the URL of a supported storage backend instead. Pulumi stores\n" +
			"state under a `.pulumi` directory at that location, and backing it up and coordinating access\n" +
			"across a team is then up to you:\n" +
			"\n" +
			"    $ pulumi login file://~                                    # local filesystem\n" +
			"    $ pulumi login s3://my-pulumi-state-bucket                 # AWS S3\n" +
			"    $ pulumi login gs://my-pulumi-state-bucket                 # Google Cloud Storage\n" +
			"    $ pulumi login azblob://my-pulumi-state-bucket             # Azure Blob Storage\n" +
			"    $ pulumi login postgres://user:password@host:5432/database # PostgreSQL\n" +
			"\n" +
			"`--local` is a shortcut for `file://~`, which stores state under `~/.pulumi`.\n" +
			"\n" +
			"[EXPERIMENTAL] A credentials helper can select a backend and supply HTTP authentication\n" +
			"and cloud credentials. Helper credentials are kept in memory. Pulumi selects a helper\n" +
			"in the following order:\n" +
			"\n" +
			"    1. The --credential-helper flag, with repeatable --credential-helper-arg arguments.\n" +
			"    2. PULUMI_CREDENTIAL_HELPER, with PULUMI_CREDENTIAL_HELPER_ARGS as a JSON array.\n" +
			"    3. Saved helper configuration in credentials.json.\n" +
			"    4. pulumi-credential-helper beside the pulumi executable, after resolving symlinks.\n" +
			"    5. pulumi-credential-helper on PATH.\n" +
			"\n" +
			"On Windows, the discovered executable is named pulumi-credential-helper.exe.\n" +
			"A successful login with --credential-helper saves the helper path and arguments for\n" +
			"subsequent commands. Environment configuration applies only to the current process.\n" +
			"Set PULUMI_CREDENTIAL_HELPER=none to disable saved and automatically discovered helpers.\n",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			isInteractive, choose := c.interactive, c.chooseAccount
			if choose == nil {
				isInteractive, choose = cmdutil.Interactive(), chooseAccount
			}
			session := lm.CredentialHelperSession()

			if cmd.Flags().Changed("credential-helper-arg") && helperPath == "" {
				return errors.New("--credential-helper-arg requires --credential-helper")
			}
			if helperPath != "" {
				if err := session.Configure(helperPath, helperArgs); err != nil {
					return err
				}
			}
			if oidcToken != "" {
				configured, _, err := session.Configuration()
				if err != nil {
					return err
				}
				if configured != nil {
					return errors.New("--oidc-token cannot be used with a credentials helper; " +
						"set PULUMI_CREDENTIAL_HELPER=none to disable it")
				}
			}
			displayOptions := display.Options{
				Color: cmdutil.GetGlobalColorization(),
			}

			// Login performs the plaintext-to-encrypted migration itself, so
			// the "will encrypt on the next login" warning would be stale by
			// the time this command exits.
			workspace.SuppressPlaintextPendingWarning()

			// Clearly fixable conditions (a locked or momentarily unavailable
			// store) surface as ordinary errors that leave the file alone and
			// never reach this path. What does reach it may still be
			// recoverable — e.g. by switching back to the OS credential store
			// provider that holds the key — so ask before destroying it.
			// Automation cannot answer and needs login to succeed, so
			// non-interactive runs replace the file as before.
			//
			// A temporary account is stored elsewhere, so it is no reason to replace the file.
			if _, err := workspace.GetStoredCredentials(); workspace.IsUndecryptableCredentials(err) && !ephemeral {
				fmt.Fprintf(cmd.ErrOrStderr(),
					"warning: existing stored credentials can no longer be decrypted: %v\n", err)
				if cmdutil.Interactive() {
					replace := false
					if err := ui.AskOne(&survey.Confirm{
						Message: "Replace the stored credentials with the ones from this login?",
						Default: false,
					}, &replace, ui.SurveyIcons(displayOptions.Color)); err != nil || !replace {
						return errors.New("login cancelled: restore the OS credential store protecting the " +
							"existing credentials, or run `pulumi logout --all` to discard them")
					}
				}
				if err := workspace.ResetStoredCredentials(); err != nil {
					return fmt.Errorf("removing undecryptable credentials: %w", err)
				}
			}

			// If a <cloud> was specified as an argument, use it.
			if len(args) > 0 {
				if cloudURL != "" {
					return errors.New("only one of --cloud-url or argument URL may be specified, not both")
				}
				cloudURL = args[0]
			}

			// Track whether the user explicitly provided a URL, so we can warn below if it conflicts
			// with PULUMI_BACKEND_URL.
			userProvidedURL := cloudURL != "" || localMode

			// For local mode, store state by default in the user's home directory.
			if localMode {
				if cloudURL != "" {
					return errors.New("a URL may not be specified when --local mode is enabled")
				}
				cloudURL = diy.FilePathPrefix + "~"
			}

			// If we're on Windows, and this is a local login path, then allow the user to provide
			// backslashes as path separators.  We will normalize them here to forward slashes as that's
			// what the gocloud blob system requires.
			if strings.HasPrefix(cloudURL, diy.FilePathPrefix) && os.PathSeparator != '/' {
				cloudURL = filepath.ToSlash(cloudURL)
			}

			cwd, err := os.Getwd()
			if err != nil {
				return fmt.Errorf("getting current working directory: %w", err)
			}

			// Try to read the current project
			project, _, err := ws.ReadProject(cwd)
			if err != nil && !errors.Is(err, workspace.ErrProjectNotFound) {
				return err
			}

			// Where the backend URL came from, so that a failure below can tell the user how
			// to correct it. Stays "none" when the user named the backend themselves.
			var urlSource pkgWorkspace.CloudURLSource

			if cloudURL == "" && isInteractive && interactive {
				creds, err := pkgWorkspace.Instance.GetStoredCredentials()
				if err != nil {
					return err
				}
				// If there are no accounts, skip this step and continue on with the default behavior below.
				if len(creds.Accounts) > 0 {
					act, err := choose(creds.Accounts, displayOptions)
					if err != nil {
						return err
					}
					cloudURL = act
				}
			}
			if cloudURL == "" {
				if u := store.GetString(env.BackendURL); u != "" {
					cloudURL = u
					urlSource = pkgWorkspace.CloudURLSourceEnv
				} else if project != nil && project.Backend != nil && project.Backend.URL != "" {
					cloudURL = project.Backend.URL
					urlSource = pkgWorkspace.CloudURLSourceProject
				}
			}
			var helperResult *credentialhelper.Result
			if oidcToken == "" {
				var helperErr error
				helperResult, helperErr = session.Resolve(ctx, cloudURL)
				if helperErr != nil {
					return helperErr
				}
				cloudURL = helperResult.BackendURL()
			}
			if cloudURL == "" {
				var err error
				cloudURL, urlSource, err = pkgWorkspace.GetCurrentCloudURLWithSource(ws, store, project)
				// checkEphemeralBackend decides whether a temporary account works without the user's credentials.
				if err != nil && !ephemeral {
					return fmt.Errorf("could not determine current cloud: %w", err)
				}
				// If still no URL and using OIDC token, default to Pulumi Cloud
				if cloudURL == "" && oidcToken != "" {
					cloudURL = "https://api.pulumi.com"
				}
			} else if url := strings.TrimPrefix(strings.TrimPrefix(
				cloudURL, "https://",
			), "http://"); strings.HasPrefix(url, "app.pulumi.com/") ||
				strings.HasPrefix(url, "pulumi.com") {
				return fmt.Errorf("%s is not a valid self-hosted backend, "+
					"use `pulumi login` without arguments to log into the Pulumi Cloud backend", cloudURL)
			} else {
				// Ensure we have the correct cloudurl type before logging in
				if err := validateCloudBackendType(cloudURL); err != nil {
					return err
				}
			}

			if ephemeral {
				if err := checkEphemeralBackend(ws, store, project, cloudURL); err != nil {
					return err
				}
			}

			if helperResult != nil && helperResult.Helper != nil {
				if cloudURL == "" {
					cloudURL = httpstate.ValueOrDefaultURL(ws, "")
				}
				if err := session.SelectBackend(helperResult, cloudURL); err != nil {
					return err
				}
			}

			if userProvidedURL {
				if envURL := store.GetString(env.BackendURL); envURL != "" && envURL != cloudURL {
					fmt.Fprintf(cmd.ErrOrStderr(),
						"Warning: The PULUMI_BACKEND_URL environment variable is set to '%s', "+
							"which conflicts with the login URL '%s'.\n", envURL, cloudURL)
				}
			}

			if diy.IsDIYBackendURL(cloudURL) {
				if oidcToken != "" || oidcOrg != "" || oidcTeam != "" || oidcUser != "" || oidcExpiration != "" {
					return errors.New("oidc-token, oidc-org, oidc-team, oidc-user, " +
						"and oidc-expiration flags are not supported for this type of backend")
				}
			}

			var be pkgBackend.Backend
			if oidcToken != "" {
				// Extract defaults from JWT token before creating auth context
				resolvedOrg, resolvedTeam, resolvedUser, innerErr := extractOIDCDefaults(
					oidcOrg, oidcTeam, oidcUser, oidcToken,
				)
				if innerErr != nil {
					return fmt.Errorf("problem logging in: %w", innerErr)
				}

				authContext, innerErr := pkgauth.NewAuthContextForTokenExchange(
					resolvedOrg, resolvedTeam, resolvedUser, oidcToken, oidcExpiration, store.GetString(env.AccessToken),
				)
				if innerErr != nil {
					return fmt.Errorf("problem logging in: %w", innerErr)
				}
				be, err = lm.LoginFromAuthContext(
					ctx, cmdutil.Diag(), cloudURL, project, true /* setCurrent */, insecure, authContext,
				)
			} else {
				loginCtx := httpstate.ContextWithoutAgentSignup(ctx)
				if ephemeral {
					loginCtx = httpstate.ContextWithEphemeralAccount(ctx)
				}
				be, err = lm.Login(
					loginCtx, ws, cmdutil.Diag(), cloudURL, project,
					true /* setCurrent */, insecure, displayOptions.Color,
				)
			}

			if err != nil {
				return loginError(cloudURL, urlSource, cwd, err)
			}

			if userProvidedURL {
				if absURL, wasRelative := resolveRelativeFileURL(cloudURL); wasRelative {
					fmt.Fprintf(cmd.ErrOrStderr(),
						"Warning: '%s' is a relative path, so every command will look for state relative to "+
							"the directory it runs in. To always use this location, run `pulumi login %s` instead.\n",
						cloudURL, absURL)
				}
			}

			if diy.IsDIYBackendURL(cloudURL) {
				if defaultOrg != "" {
					return errors.New("unable to set default org for this type of backend")
				}
			} else {
				// if the user has specified a default org to associate with the backend
				if defaultOrg != "" {
					if err := workspace.SetBackendConfigDefaultOrg(be.URL(), defaultOrg); err != nil {
						return err
					}
				}
			}

			if helperPath != "" {
				if err := session.SaveConfiguration(); err != nil {
					return err
				}
			}
			if helperResult != nil && helperResult.Helper != nil && helperResult.Contributed() {
				fmt.Fprintf(cmd.OutOrStdout(), "Credentials helper: %s\n", helperResult.Helper.Path)
			}

			if currentUser, _, _, err := be.CurrentUser(); err == nil {
				// TODO should we print the token information here? (via team MyTeam token MyToken)
				fmt.Fprintf(cmd.OutOrStdout(), "Logged in to %s as %s (%s)\n", be.Name(), currentUser, be.URL())
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "Logged in to %s (%s)\n", be.Name(), be.URL())
			}
			if ephemeral && !httpstate.AgentCredentialsUsed(ctx, httpstate.ValueOrDefaultURL(ws, cloudURL)) {
				fmt.Fprintln(cmd.ErrOrStderr(), "This is your user's own account, so no temporary account was created.")
			}

			return nil
		},
	}

	constrictor.AttachArguments(cmd, &constrictor.Arguments{
		Arguments: []constrictor.Argument{
			{Name: "url"},
		},
		Required: 0,
	})

	cmd.PersistentFlags().StringVar(&helperPath, "credential-helper", "",
		"[EXPERIMENTAL] Command to supply backend credentials")
	cmd.PersistentFlags().StringArrayVar(&helperArgs, "credential-helper-arg", nil,
		"[EXPERIMENTAL] Literal argument to pass to the credentials helper (repeatable)")
	cmd.PersistentFlags().StringVarP(&cloudURL, "cloud-url", "c", "",
		"The URL of the Pulumi Cloud API to log in with (e.g., 'https://api.pulumi.com')")
	cmd.PersistentFlags().StringVar(&defaultOrg, "default-org", "", "A default org to associate with the login. "+
		"Please note, currently, only the managed and self-hosted backends support organizations")
	cmd.PersistentFlags().BoolVarP(&localMode, "local", "l", false, "Use Pulumi in local-only mode")
	cmd.PersistentFlags().BoolVar(&insecure, "insecure", false, "Allow insecure server connections when using SSL")
	cmd.PersistentFlags().BoolVar(&interactive, "interactive", false,
		"Show interactive login options based on known accounts")
	cmd.PersistentFlags().StringVar(&oidcToken, "oidc-token", "",
		"An OIDC token to exchange for a cloud backend access token. Can be either a raw token or a file path "+
			"prefixed with 'file://'.")
	cmd.PersistentFlags().StringVar(&oidcOrg, "oidc-org", "", "The organization to use for OIDC token exchange audience")
	cmd.PersistentFlags().StringVar(&oidcTeam, "oidc-team", "", "The team when exchanging for a team token")
	cmd.PersistentFlags().StringVar(&oidcUser, "oidc-user", "", "The user when exchanging for a personal token")
	cmd.PersistentFlags().StringVar(
		&oidcExpiration, "oidc-expiration", "",
		"The expiration for the cloud backend access token in duration format (e.g. '15m', '24h')",
	)

	cmd.PersistentFlags().BoolVar(&ephemeral, "ephemeral", false,
		"For coding agents: if not logged in, use a temporary Pulumi Cloud account, "+
			"which the user can claim to keep its stacks and environments")

	cmd.MarkFlagsMutuallyExclusive("oidc-token", "credential-helper")
	for _, other := range []string{"local", "interactive", "oidc-token", "credential-helper"} {
		cmd.MarkFlagsMutuallyExclusive("ephemeral", other)
	}
	return cmd
}

// checkEphemeralBackend returns an error if later commands would not use a temporary account on cloudURL. Its
// credentials are stored apart from the user's, so logging in to it doesn't change which backend is current.
func checkEphemeralBackend(ws pkgWorkspace.Context, store env.Env, project *workspace.Project, cloudURL string) error {
	current, source, err := pkgWorkspace.GetCurrentCloudURLWithSource(ws, store, project)
	if workspace.IsUndecryptableCredentials(err) {
		return err
	} else if err != nil {
		// Agents that can't read the user's credentials use the backend of the temporary account.
		current = cloudURL
	}
	if source == pkgWorkspace.CloudURLSourceCredentials && diy.IsDIYBackendURL(current) {
		return fmt.Errorf("temporary accounts are only for Pulumi Cloud, but the current backend is %s; "+
			"if your user agrees, run `pulumi logout` and try again", current)
	}
	if diy.IsDIYBackendURL(cloudURL) {
		return fmt.Errorf("temporary accounts are only for Pulumi Cloud, not for the backend %s", cloudURL)
	}
	current, cloudURL = httpstate.ValueOrDefaultURL(ws, current), httpstate.ValueOrDefaultURL(ws, cloudURL)
	if current != cloudURL {
		return fmt.Errorf("later commands would use %s, not a temporary account on %s; "+
			"to use one there, set %s=%s for this command and later ones",
			current, cloudURL, env.BackendURL.Var().Name(), cloudURL)
	}
	return nil
}

// loginError describes a failed login attempt: what we tried to log in to, why it
// failed, and — when the backend was resolved from configuration rather than named on
// the command line — where that backend came from and how to change it.
func loginError(cloudURL string, source pkgWorkspace.CloudURLSource, cwd string, err error) error {
	err = unwrapBucketOpenError(err, cloudURL)

	// An empty URL means nothing is configured at all, in which case we fell back to
	// the Pulumi Cloud rather than to a URL we could name.
	if cloudURL == "" {
		return fmt.Errorf("could not log in to the Pulumi Cloud: %w", err)
	}

	if hint := backendSourceHint(source, cwd); hint != "" {
		return fmt.Errorf("could not log in to the state backend %q: %w\n\n%s", cloudURL, err, hint)
	}
	return fmt.Errorf("could not log in to the state backend %q: %w", cloudURL, err)
}

// backendSourceHint explains how to change the backend, which depends on where it was
// configured. A URL from the environment or from the project file takes precedence over
// stored credentials, so for those two neither `pulumi login` nor `pulumi logout` helps.
// Returns the empty string when the user named the backend themselves.
func backendSourceHint(source pkgWorkspace.CloudURLSource, cwd string) string {
	switch source {
	case pkgWorkspace.CloudURLSourceEnv:
		return fmt.Sprintf("This backend comes from the %s environment variable, which takes precedence "+
			"over `pulumi login`. Unset it to log in to a different backend.",
			env.BackendURL.Var().Name())
	case pkgWorkspace.CloudURLSourceProject:
		// ws.ReadProject reports the project's directory, so find the file itself to name it.
		where := "your project file"
		if path, err := workspace.DetectProjectPathFrom(cwd); err == nil && path != "" {
			where = path
		}
		return fmt.Sprintf("This backend comes from the `backend` setting in %s, which takes precedence "+
			"over your stored credentials. Edit or remove that setting to log in to a different backend.",
			where)
	case pkgWorkspace.CloudURLSourceCredentials:
		return "This is the backend recorded in your stored Pulumi credentials. To log in to a different " +
			"one, run `pulumi login <url>` — for example, `pulumi login https://api.pulumi.com`."
	case pkgWorkspace.CloudURLSourceNone:
		return ""
	}
	return ""
}

// unwrapBucketOpenError strips the DIY backend's open wrapper (see the "unable to open"
// errors in pkg/backend/diy/backend.go), which repeats a URL we already name ourselves.
// The noun varies with the backend scheme — bucket, state directory, state database — so
// only the part common to all of them is matched.
func unwrapBucketOpenError(err error, cloudURL string) error {
	if !strings.HasPrefix(err.Error(), "unable to open ") {
		return err
	}
	cause := errors.Unwrap(err)
	if cause == nil {
		return err
	}
	// A file:// failure is a path error naming a location we have usually shown already, in
	// which case only the reason is worth keeping. When the path differs from the configured
	// URL — a `~` or relative path that got resolved — it is new information, so keep it.
	if pathErr, ok := errors.AsType[*fs.PathError](cause); ok && strings.Contains(cloudURL, pathErr.Path) {
		return pathErr.Err
	}
	return cause
}

func resolveRelativeFileURL(cloudURL string) (string, bool) {
	if !strings.HasPrefix(cloudURL, diy.FilePathPrefix) {
		return "", false
	}
	path, query, hasQuery := strings.Cut(strings.TrimPrefix(cloudURL, diy.FilePathPrefix), "?")
	if strings.HasPrefix(path, "~") || strings.HasPrefix(path, "/") || filepath.IsAbs(path) {
		return "", false
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	absURL := diy.FilePathPrefix + filepath.ToSlash(abs)
	if hasQuery {
		absURL += "?" + query
	}
	return absURL, true
}

func validateCloudBackendType(typ string) error {
	kind, _, _ := strings.Cut(typ, ":")
	supportedKinds := []string{"azblob", "gs", "s3", "file", "https", "http", "postgres"}
	if slices.Contains(supportedKinds, kind) {
		return nil
	}
	return fmt.Errorf("unknown backend cloudUrl format '%s' (supported Url formats are: "+
		"azblob://, gs://, s3://, file://, https://, http:// and postgres://)",
		kind)
}

// chooseAccount will prompt the user to choose amongst the available accounts.
func chooseAccount(accounts map[string]workspace.Account, opts display.Options) (string, error) {
	// Customize the prompt a little bit (and disable color since it doesn't match our scheme).
	surveycore.DisableColor = true

	acts := make([]string, 0, len(accounts))
	for url := range accounts {
		acts = append(acts, url)
	}

	sort.Strings(acts)

	nopts := len(acts)
	pageSize := cmd.OptimalPageSize(cmd.OptimalPageSizeOpts{Nopts: nopts})
	message := fmt.Sprintf("\rPlease choose an account (%d total):\n", nopts)
	message = opts.Color.Colorize(colors.SpecPrompt + message + colors.Reset)

	var option string
	if err := ui.AskOne(&survey.Select{
		Message:  message,
		Options:  acts,
		PageSize: pageSize,
	}, &option, ui.SurveyIcons(opts.Color)); err != nil {
		return "", errors.New("no account selected; please use `pulumi login --interactive` to choose one")
	}

	return option, nil
}

// extractOIDCDefaults extracts organization, team, and user defaults from a JWT token.
// Returns the resolved org, team, user values after applying JWT defaults to CLI flags.
// Security Note: ParseUnverified is safe here because:
// 1. We only extract metadata (org/team/user) to validate against explicit flags
// 2. The full JWT is sent to Pulumi Cloud for proper signature verification
// 3. We never use these claims for authentication - only for validation and user convenience
func extractOIDCDefaults(organization, team, user, token string) (string, string, string, error) {
	if token == "" {
		return organization, team, user, nil
	}

	// Parse JWT claims to extract organization and scope
	var jwtOrg, jwtTeam, jwtUser string
	parser := jwt.NewParser()
	claims := jwt.MapClaims{}
	_, _, err := parser.ParseUnverified(token, claims)
	if err != nil {
		return organization, team, user, nil
	}

	// Extract organization from aud claim
	// Format: urn:pulumi:org:<org-name>
	if aud, ok := claims["aud"].(string); ok {
		if strings.HasPrefix(aud, "urn:pulumi:org:") {
			parts := strings.Split(aud, ":")
			if len(parts) == 4 {
				jwtOrg = parts[3]
			}
		}
	}

	// Extract team, user, or runner from scope claim
	// Scope can be a string or array of strings
	// Formats: "team:<team-name>", "user:<user-login>", "runner:<runner-name>"
	if scopeClaim, ok := claims["scope"]; ok {
		var scopes []string
		switch v := scopeClaim.(type) {
		case string:
			// Single scope as string, may be space-separated
			scopes = strings.Fields(v)
		case []any:
			// Array of scopes
			for _, s := range v {
				if str, ok := s.(string); ok {
					scopes = append(scopes, str)
				}
			}
		}
		for _, scope := range scopes {
			if after, ok0 := strings.CutPrefix(scope, "team:"); ok0 {
				jwtTeam = after
			} else if after, ok0 := strings.CutPrefix(scope, "user:"); ok0 {
				jwtUser = after
			}
			// Note: runner scope not yet implemented in CLI
		}
	}

	// Validate that JWT doesn't contain both team and user in scope
	// This is not supported by the backend - team and user are mutually exclusive
	if jwtTeam != "" && jwtUser != "" {
		return "", "", "", fmt.Errorf(
			"JWT scope contains both team '%s' and user '%s'. "+
				"Only one of team or user may be specified for token exchange",
			jwtTeam, jwtUser,
		)
	}

	// Validate that explicit flags don't conflict with JWT claims
	if organization != "" && jwtOrg != "" && organization != jwtOrg {
		return "", "", "", fmt.Errorf(
			"--oidc-org '%s' conflicts with JWT aud claim organization '%s'. "+
				"The JWT aud claim takes precedence during token exchange. "+
				"Either omit --oidc-org to use the JWT value, or ensure they match",
			organization, jwtOrg,
		)
	}
	if team != "" && jwtTeam != "" && team != jwtTeam {
		return "", "", "", fmt.Errorf(
			"--oidc-team '%s' conflicts with JWT scope team '%s'. "+
				"The JWT scope takes precedence during token exchange. "+
				"Either omit --oidc-team to use the JWT value, or ensure they match",
			team, jwtTeam,
		)
	}
	if user != "" && jwtUser != "" && user != jwtUser {
		return "", "", "", fmt.Errorf(
			"--oidc-user '%s' conflicts with JWT scope user '%s'. "+
				"The JWT scope takes precedence during token exchange. "+
				"Either omit --oidc-user to use the JWT value, or ensure they match",
			user, jwtUser,
		)
	}

	// Use JWT values if explicit flags not provided
	if organization == "" && jwtOrg != "" {
		organization = jwtOrg
	}
	if team == "" && jwtTeam != "" {
		team = jwtTeam
	}
	if user == "" && jwtUser != "" {
		user = jwtUser
	}

	return organization, team, user, nil
}
