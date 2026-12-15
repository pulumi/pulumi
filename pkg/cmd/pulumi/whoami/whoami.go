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

		RunE: func(cmd *cobra.Command, args []string) error {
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
				return backenderr.LoginRequiredError{}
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

			now := time.Now()
			temporary := currentTemporaryAccount(backendCtx, b, now)
			if err := output.Get()(stdout, b, name, orgs, tokenInfo, temporary); err != nil {
				return err
			}
			if temporary != nil && !verbose && output.String() == "default" {
				fmt.Fprintln(cmd.ErrOrStderr(), temporary.message(now))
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
	ClaimURL       string
	ClaimExpiresAt *time.Time
}

// currentTemporaryAccount returns the temporary agent account that b was opened with, if any.
func currentTemporaryAccount(ctx context.Context, b backend.Backend, now time.Time) *temporaryAccount {
	cloud, ok := b.(interface{ CloudURL() string })
	if !ok || !httpstate.AgentCredentialsUsed(ctx, cloud.CloudURL()) {
		return nil
	}
	claim, active := agentauth.ActiveClaim(ctx, cloud.CloudURL(), now)
	if !active {
		return &temporaryAccount{}
	}
	temporary := &temporaryAccount{ClaimURL: claim.ClaimURL}
	if !claim.ValidUntil.IsZero() {
		temporary.ClaimExpiresAt = &claim.ValidUntil
	}
	return temporary
}

func (t *temporaryAccount) message(now time.Time) string {
	if t.ClaimURL == "" {
		return "Temporary account. No claim link is available for it."
	}
	msg := "Temporary account, not yet claimed. Share this link with the person you're working with " +
		"so they can keep its stacks: " + t.ClaimURL
	if t.ClaimExpiresAt != nil {
		msg += fmt.Sprintf(" (expires in %s)", approximateDuration(t.ClaimExpiresAt.Sub(now)))
	}
	return msg
}

func approximateDuration(d time.Duration) string {
	plural := func(n int, unit string) string {
		if n == 1 {
			return "1 " + unit
		}
		return fmt.Sprintf("%d %ss", n, unit)
	}
	switch {
	case d >= 24*time.Hour:
		return plural(int(d/(24*time.Hour)), "day")
	case d >= time.Hour:
		return plural(int(d/time.Hour), "hour")
	case d >= time.Minute:
		return plural(int(d/time.Minute), "minute")
	default:
		return "less than a minute"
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
		fmt.Fprintln(w, temporary.message(time.Now()))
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
