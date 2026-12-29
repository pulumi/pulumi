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

package whoami

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/pulumi/pulumi/pkg/v3/backend"
	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/agentauth"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/spf13/cobra"
)

func NewWhoAmICmd(ws pkgWorkspace.Context, lm cmdBackend.LoginManager) *cobra.Command {
	var verbose bool

	output := outputflag.OutputFlag[whoAmIRenderFunc]{
		RenderForTerminal: func(
			w io.Writer, b backend.Backend, name string, orgs []string, tokenInfo *workspace.TokenInformation,
			temporary *temporaryAccount,
		) error {
			return renderWhoAmIText(w, b, name, orgs, tokenInfo, temporary, verbose)
		},
		RenderJSON: func(
			w io.Writer, b backend.Backend, name string, orgs []string, tokenInfo *workspace.TokenInformation,
			temporary *temporaryAccount,
		) error {
			out := whoAmIJSON{
				User:             name,
				Organizations:    orgs,
				URL:              b.URL(),
				TokenInformation: tokenInfo,
			}
			if temporary != nil {
				out.Temporary = true
				out.ClaimURL = temporary.ClaimURL
				out.ClaimExpiresAt = temporary.ClaimExpiresAt
			}
			return ui.FprintJSON(w, out)
		},
	}

	cmd := &cobra.Command{
		Use:   "whoami",
		Short: "Display the current logged-in user",
		Long: "Display the current logged-in user\n" +
			"\n" +
			"Displays the username of the currently logged in user.\n" +
			"\n" +
			"When the current token is a Pulumi Cloud organization token, " +
			"the command returns the name of the organization with which the token is associated. " +
			"When it is a team token, the command returns the login of the team's service principal, " +
			"in the form team-account:<team-id>. " +
			"When it is a service principal token, the command returns the login of the service principal, " +
			"in the form service-principal:<id>. Use --verbose to show the token type and its organization.\n" +
			"\n" +
			"When a coding agent is using a temporary agent account, the command says so " +
			"and shows the link to claim the account.",

		RunE: func(cmd *cobra.Command, args []string) (err error) {
			ctx := cmd.Context()
			stdout := cmd.OutOrStdout()

			cwd, err := os.Getwd()
			if err != nil {
				return fmt.Errorf("getting current working directory: %w", err)
			}

			// Try to read the current project
			project, _, err := ws.ReadProject(cwd)
			if err != nil && !errors.Is(err, workspace.ErrProjectNotFound) {
				return err
			}

			// whoami reports the claim link itself, so its use of shared agent credentials is tracked apart
			// from the command's, which would otherwise print the claim block as well.
			backendCtx := httpstate.ContextWithAgentCredentialUse(httpstate.ContextWithoutNewAgentAccount(ctx))
			b, err := cmdBackend.NonInteractiveCurrentBackend(backendCtx, ws, lm, project)
			if err != nil {
				return err
			}
			if b == nil {
				url, err := pkgWorkspace.GetCurrentCloudURLWithAgentFallback(ws, env.Global(), project)
				if err != nil {
					return err
				}
				return httpstate.LoginRequired(httpstate.ValueOrDefaultURL(ws, url))
			}
			cloudURL := ""
			if cloud, ok := b.(interface{ CloudURL() string }); ok {
				cloudURL = cloud.CloudURL()
			}
			if httpstate.AgentCredentialsUsed(backendCtx, cloudURL) {
				// When whoami fails, it can't show the claim link, so leave that to the command's claim block.
				defer func() {
					if err != nil {
						httpstate.MarkAgentCredentialsUsed(ctx, cloudURL)
					}
				}()
			}
			temporary, err := currentTemporaryAccount(backendCtx, cloudURL, time.Now())
			if err != nil {
				return err
			}

			name, orgs, tokenInfo, err := b.CurrentUser()
			if err != nil {
				return err
			}

			if verbose && output.String() == "default" {
				source := "none"
				if cloud, ok := b.(interface{ CloudURL() string }); ok {
					if env.AccessToken.Value() != "" {
						source = "PULUMI_ACCESS_TOKEN"
					} else {
						account, fromAgent, err := workspace.GetAccountWithAgentFallback(cloud.CloudURL())
						if err == nil && account.HasCredential() {
							source = "stored account"
							if fromAgent {
								source = "shared agent credentials"
							}
						}
					}
				}
				if r := lm.CredentialHelperSession().Current(); r != nil && r.Helper != nil {
					fmt.Fprintf(stdout, "Credentials helper: %s\n", r.Helper.Path)
					if r.HasHTTP() {
						source = "credentials helper"
						if r.Token() == "" {
							source = "none"
						}
					}
				}
				fmt.Fprintf(stdout, "Access token source: %s\n", source)
			}

			if err := output.Get()(stdout, b, name, orgs, tokenInfo, temporary); err != nil {
				return err
			}
			if temporary != nil && !verbose && output.String() == "default" {
				fmt.Fprintln(cmd.ErrOrStderr(), temporary.notice())
			}
			return nil
		},
	}

	constrictor.AttachArguments(cmd, constrictor.NoArgs)

	outputflag.VarWithJSONAlias(cmd, cmd.PersistentFlags(), &output)

	cmd.PersistentFlags().BoolVarP(
		&verbose, "verbose", "v", false,
		"Print detailed whoami information",
	)

	return cmd
}

type whoAmIRenderFunc func(
	w io.Writer, b backend.Backend, name string, orgs []string, tokenInfo *workspace.TokenInformation,
	temporary *temporaryAccount,
) error

// temporaryAccount describes a temporary agent account that this command is using.
type temporaryAccount struct {
	// ClaimURL is empty when the account can no longer be claimed or its claim is unknown.
	ClaimURL        string
	ClaimExpiresAt  *time.Time
	AccessExpiresAt *time.Time
	now             time.Time
}

// currentTemporaryAccount returns the temporary agent account that the backend for cloudURL was opened
// with, if any.
func currentTemporaryAccount(ctx context.Context, cloudURL string, now time.Time) (*temporaryAccount, error) {
	if !httpstate.AgentCredentialsUsed(ctx, cloudURL) {
		return nil, nil
	}
	// The lookup fell back to agent credentials, but the backend opens with the stored account when there
	// is one, even one the service rejected. Report that as not logged in, not as the temporary account.
	account, fromAgent, err := workspace.GetAccountWithAgentFallback(cloudURL)
	if err != nil {
		return nil, err
	}
	if !fromAgent {
		return nil, backenderr.LoginRequiredError{}
	}
	temporary := &temporaryAccount{now: now}
	if info := account.TokenInformation; info != nil && info.ExpiresAt != nil && info.ExpiresAt.After(now) {
		temporary.AccessExpiresAt = info.ExpiresAt
	}
	if claim, active := agentauth.ActiveClaim(ctx, cloudURL, now); active {
		temporary.ClaimURL = claim.ClaimURL
		if !claim.ValidUntil.IsZero() {
			temporary.ClaimExpiresAt = &claim.ValidUntil
		}
	}
	return temporary, nil
}

const noClaimLinkNotice = "This is a temporary account, and no claim link is available for it. " +
	"To use your own account, run `pulumi login`."

// notice returns the short note that whoami prints about a temporary account.
func (t *temporaryAccount) notice() string {
	if t.ClaimURL == "" {
		return noClaimLinkNotice
	}
	msg := "This is a temporary account. To keep its stacks, claim it"
	switch {
	case t.AccessExpiresAt != nil && (t.ClaimExpiresAt == nil || t.AccessExpiresAt.Before(*t.ClaimExpiresAt)):
		msg += fmt.Sprintf(" within %s, before its access expires", approximateDuration(t.AccessExpiresAt.Sub(t.now)))
	case t.ClaimExpiresAt != nil:
		msg += fmt.Sprintf(" within %s, before the link expires", approximateDuration(t.ClaimExpiresAt.Sub(t.now)))
	}
	return msg + ": " + t.ClaimURL
}

func (t *temporaryAccount) renderVerbose(w io.Writer) {
	if t.ClaimURL == "" {
		fmt.Fprintln(w, "Temporary account: yes, no claim link available")
		fmt.Fprintln(w, noClaimLinkNotice)
		return
	}
	fmt.Fprintln(w, "Temporary account: yes, not yet claimed")
	fmt.Fprintf(w, "Claim URL: %s\n", t.ClaimURL)
	if t.AccessExpiresAt != nil {
		fmt.Fprintf(w, "Access expires: in %s\n", approximateDuration(t.AccessExpiresAt.Sub(t.now)))
	}
	if t.ClaimExpiresAt != nil {
		fmt.Fprintf(w, "Claim URL expires: in %s\n", approximateDuration(t.ClaimExpiresAt.Sub(t.now)))
	}
	fmt.Fprintln(w, "Claiming locks the account's organization while its stacks move, so finish running work first.")
}

// approximateDuration rounds d to days or hours, or down to minutes under two hours.
func approximateDuration(d time.Duration) string {
	plural := func(n time.Duration, unit string) string {
		if n == 1 {
			return "1 " + unit
		}
		return fmt.Sprintf("%d %ss", n, unit)
	}
	switch {
	case d >= 48*time.Hour:
		return plural(d.Round(24*time.Hour)/(24*time.Hour), "day")
	case d >= 2*time.Hour:
		return plural(d.Round(time.Hour)/time.Hour, "hour")
	case d >= time.Minute:
		return plural(d/time.Minute, "minute")
	case d > 0:
		return "less than a minute"
	default:
		return "no time"
	}
}

func renderWhoAmIText(
	w io.Writer, b backend.Backend, name string, orgs []string,
	tokenInfo *workspace.TokenInformation, temporary *temporaryAccount, verbose bool,
) error {
	if !verbose {
		fmt.Fprintf(w, "%s\n", name)
		return nil
	}

	fmt.Fprintf(w, "User: %s\n", name)
	fmt.Fprintf(w, "Organizations: %s\n", strings.Join(orgs, ", "))
	fmt.Fprintf(w, "Backend URL: %s\n", b.URL())
	fmt.Fprintf(w, "Token type: %s\n", tokenInfo.TypeDescription())
	if tokenInfo != nil {
		fmt.Fprintf(w, "Token name: %s\n", tokenInfo.Name)
	}
	if temporary != nil {
		temporary.renderVerbose(w)
	}
	return nil
}

// whoAmIJSON is the shape of the --json output of this command.
type whoAmIJSON struct {
	User             string                      `json:"user"`
	Organizations    []string                    `json:"organizations,omitempty"`
	URL              string                      `json:"url"`
	TokenInformation *workspace.TokenInformation `json:"tokenInformation,omitempty"`
	Temporary        bool                        `json:"temporary,omitempty"`
	ClaimURL         string                      `json:"claimUrl,omitempty"`
	ClaimExpiresAt   *time.Time                  `json:"claimExpiresAt,omitempty"`
}
