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

package org

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/pkg/browser"
	"github.com/spf13/cobra"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"

	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/agentdetect"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
)

const maxOrgInvitesPerRun = 20

// orgInviteClient is the subset of cloud-API operations `pulumi org invite` needs.
type orgInviteClient interface {
	CreateOrgInviteLink(
		ctx context.Context, orgName, email string, role cloudapitype.OrganizationInviteRole,
	) (cloudapitype.CreateOrganizationInviteResponse, error)
	SendOrgInvites(ctx context.Context, orgName string, inviteIDs []string) (client.SendOrgInvitesResponse, error)
}

// orgInviteTarget is what the factory resolves: a client, the effective
// organization, and the console members page used in recovery messages.
type orgInviteTarget struct {
	client     orgInviteClient
	org        string
	membersURL string
}

type orgInviteClientFactory func(ctx context.Context, orgFlag string) (orgInviteTarget, error)

type orgInviteArgs struct {
	org          string
	role         string
	link         bool
	noBrowser    bool
	outputFormat outputflag.OutputFlag[orgInviteRenderFunc]
}

// orgInviteEnv holds the side effects of opening the confirmation link so tests can replace them.
type orgInviteEnv struct {
	// progress receives human-readable lines. It is stdout for text output and
	// stderr for JSON output, so the JSON document on stdout stays parseable.
	progress       io.Writer
	canOpenBrowser func() bool
	openBrowser    func(url string) error
}

func defaultOrgInviteEnv(stdout, stderr io.Writer, jsonOutput bool) orgInviteEnv {
	progress := stdout
	if jsonOutput {
		progress = stderr
	}
	// The browser package sends the opener's own output (xdg-open can print to stdout) to
	// browser.Stdout, which would land after the JSON document.
	browser.Stdout = progress
	return orgInviteEnv{
		progress: progress,
		// Open a browser for a person at an interactive terminal, or for a coding agent.
		canOpenBrowser: func() bool {
			return cmdutil.Interactive() || agentdetect.Detect(os.Getenv) != ""
		},
		openBrowser: browser.OpenURL,
	}
}

func defaultOrgInviteOutputFormat() outputflag.OutputFlag[orgInviteRenderFunc] {
	return outputflag.OutputFlag[orgInviteRenderFunc]{
		RenderForTerminal: renderOrgInviteText,
		RenderJSON:        renderOrgInviteJSON,
	}
}

// newOrgInviteCmd builds `pulumi org invite`. Pass a nil factory to use the production one.
func newOrgInviteCmd(factory orgInviteClientFactory) *cobra.Command {
	if factory == nil {
		factory = defaultOrgInviteClientFactory
	}
	var args orgInviteArgs
	args.outputFormat = defaultOrgInviteOutputFormat()

	cmd := &cobra.Command{
		Use:   "invite",
		Short: "[EXPERIMENTAL] Invite people to an organization by email",
		Long: "[EXPERIMENTAL] Invite people to an organization by email.\n" +
			"\n" +
			"Each organization can email a limited number of invitations directly from\n" +
			"the CLI. Past that allowance, the invitations are created but not emailed:\n" +
			"the CLI prints a link, and opens your browser if it can, where you confirm\n" +
			"the send. The command doesn't wait for that.\n" +
			"\n" +
			"With --link, no email is sent: the CLI prints an invitation link for each\n" +
			"address for you to share yourself. It can only be accepted by an account\n" +
			"using that email address.",
		Example: "  # Invite two people as members of your default organization\n" +
			"  pulumi org invite alice@example.com bob@example.com\n\n" +
			"  # Invite an admin to a specific organization\n" +
			"  pulumi org invite carol@example.com --org acme --role admin\n\n" +
			"  # Print invitation links to share yourself, without sending email\n" +
			"  pulumi org invite dave@example.com --link",
		RunE: func(cmd *cobra.Command, posArgs []string) error {
			env := defaultOrgInviteEnv(cmd.OutOrStdout(), cmd.ErrOrStderr(), args.outputFormat.String() == "json")
			return runOrgInvite(cmd.Context(), cmd.OutOrStdout(), env, factory, posArgs, args)
		},
	}

	constrictor.AttachArguments(cmd, &constrictor.Arguments{
		Arguments: []constrictor.Argument{
			{Name: "email"},
		},
		Required: 1,
		Variadic: true,
	})

	cmd.Flags().StringVar(&args.org, "org", "",
		"The organization to invite people to (defaults to the current default org)")
	cmd.Flags().StringVar(&args.role, "role", "member",
		"The role to give invited people: member, admin or billing-manager, "+
			"or reader, builder or maintainer in an organization with a default role")
	cmd.Flags().BoolVar(&args.link, "link", false,
		"Print an invitation link for each address instead of sending email")
	cmd.Flags().BoolVar(&args.noBrowser, "no-browser", false,
		"Don't open a browser when the send needs confirmation; print the link only")
	outputflag.VarP(cmd.Flags(), &args.outputFormat)

	return cmd
}

func defaultOrgInviteClientFactory(ctx context.Context, orgFlag string) (orgInviteTarget, error) {
	ws := pkgWorkspace.Instance
	opts := display.Options{Color: cmdutil.GetGlobalColorization()}

	be, err := cmdBackend.CurrentBackend(ctx, ws, cmdBackend.DefaultLoginManager, nil, opts)
	if err != nil {
		return orgInviteTarget{}, err
	}
	cloudBackend, ok := be.(httpstate.Backend)
	if !ok {
		return orgInviteTarget{}, errors.New(
			"inviting organization members requires the Pulumi Cloud backend; run `pulumi login`")
	}

	userName, orgs, _, err := cloudBackend.CurrentUser()
	if err != nil {
		return orgInviteTarget{}, err
	}

	defaultOrg := ""
	if orgFlag == "" {
		if defaultOrg, err = cloudBackend.GetDefaultOrg(ctx); err != nil {
			return orgInviteTarget{}, err
		}
	}
	org, err := resolveOrgInviteOrg(orgFlag, defaultOrg, userName, orgs)
	if err != nil {
		return orgInviteTarget{}, err
	}

	membersURL := client.CloudConsoleURL(cloudBackend.CloudURL(), org, "members")
	if membersURL == "" {
		membersURL = "the organization's Members page in Pulumi Cloud"
	}
	return orgInviteTarget{client: cloudBackend.Client(), org: org, membersURL: membersURL}, nil
}

// resolveOrgInviteOrg picks the organization to invite people to. A personal account is a Free organization, so
// naming it with --org is allowed and Pulumi Cloud explains the plan limit; only falling back to it by default is
// refused, since that's rarely the organization the user meant.
func resolveOrgInviteOrg(orgFlag, defaultOrg, userName string, orgs []string) (string, error) {
	org := orgFlag
	if org == "" {
		if defaultOrg == "" || defaultOrg == userName {
			return "", errors.New("pass --org, or set a default organization with `pulumi org set-default`")
		}
		org = defaultOrg
	}
	if !slices.Contains(orgs, org) {
		return "", fmt.Errorf("user %s is not a member of organization %s", userName, org)
	}
	return org, nil
}

// orgInviteStatusPending is the status of a run that failed after creating some invitations:
// they exist but weren't emailed.
const orgInviteStatusPending = "pending"

// orgInviteResult is the final state of a run, rendered as text or JSON.
type orgInviteResult struct {
	Organization string `json:"organization"`
	// Status is "sent" (emails went out), "confirmation_required" (nothing emailed
	// until someone confirms at ConfirmationURL), "link" (links printed, nothing emailed),
	// or "pending" (the run failed after creating these invitations; none were emailed).
	Status               string                  `json:"status"`
	Invites              []orgInviteResultInvite `json:"invites"`
	ConfirmationURL      string                  `json:"confirmationUrl,omitempty"`
	FreeInvitesRemaining *int                    `json:"freeInvitesRemaining,omitempty"`
}

type orgInviteResultInvite struct {
	ID              string `json:"id"`
	Email           string `json:"email"`
	AcceptInviteURL string `json:"acceptInviteUrl,omitempty"`
}

func runOrgInvite(
	ctx context.Context, w io.Writer, env orgInviteEnv,
	factory orgInviteClientFactory, rawEmails []string, args orgInviteArgs,
) error {
	emails, err := normalizeInviteEmails(rawEmails)
	if err != nil {
		return err
	}
	role := cloudapitype.OrganizationInviteRole(strings.ToLower(strings.TrimSpace(args.role)))
	if !role.IsValid() {
		return fmt.Errorf("invalid --role %q: use member, admin, billing-manager, reader, builder or maintainer",
			args.role)
	}
	jsonOutput := args.outputFormat.String() == "json"

	target, err := factory(ctx, args.org)
	if err != nil {
		return err
	}

	result := orgInviteResult{Organization: target.org}
	for _, email := range emails {
		link, err := target.client.CreateOrgInviteLink(ctx, target.org, email, role)
		if err != nil {
			if isFreePlanInvitesError(err) {
				return fmt.Errorf("%w You can start a trial with `pulumi org start-trial --org %s`.",
					err, target.org)
			}
			if len(result.Invites) > 0 {
				err = fmt.Errorf("%w (invitations already created for %s are pending; "+
					"send them from %s)", err, joinEnglish(inviteEmails(result.Invites)), target.membersURL)
				return renderPendingOrgInvites(w, jsonOutput, args, result, err)
			}
			return err
		}
		result.Invites = append(result.Invites, orgInviteResultInvite{
			ID: link.ID, Email: email, AcceptInviteURL: link.AcceptInviteURL,
		})
	}

	if args.link {
		result.Status = "link"
		return args.outputFormat.Get()(w, result)
	}

	ids := make([]string, len(result.Invites))
	for i, inv := range result.Invites {
		ids[i] = inv.ID
		result.Invites[i].AcceptInviteURL = ""
	}

	sendResp, err := target.client.SendOrgInvites(ctx, target.org, ids)
	if err != nil {
		err = fmt.Errorf("%w (the invitations are pending; send them from %s)", err, target.membersURL)
		return renderPendingOrgInvites(w, jsonOutput, args, result, err)
	}

	result.FreeInvitesRemaining = sendResp.FreeInvitesRemaining
	switch sendResp.Status {
	case client.OrgInviteSendStatusSent:
		result.Status = client.OrgInviteSendStatusSent
		return args.outputFormat.Get()(w, result)
	case client.OrgInviteSendStatusConfirmationRequired:
		result.Status = client.OrgInviteSendStatusConfirmationRequired
		result.ConfirmationURL = sendResp.ConfirmationURL
		if err := args.outputFormat.Get()(w, result); err != nil {
			return err
		}
		if !args.noBrowser && env.canOpenBrowser() {
			if err := env.openBrowser(sendResp.ConfirmationURL); err != nil {
				fmt.Fprintln(env.progress, "Couldn't open a browser; open the link above yourself.")
			} else {
				fmt.Fprintln(env.progress, "Opened your browser.")
			}
		}
		return nil
	default:
		err := fmt.Errorf("unexpected send status %q from Pulumi Cloud; check %s to see whether the "+
			"invitations were emailed", sendResp.Status, target.membersURL)
		if jsonOutput {
			result.Status = sendResp.Status
			if renderErr := args.outputFormat.Get()(w, result); renderErr != nil {
				return errors.Join(err, renderErr)
			}
		}
		return err
	}
}

// renderPendingOrgInvites writes the invitations a failed run created as JSON, so a script
// learns their IDs instead of creating them again, and returns err. Text output already
// names them in err.
func renderPendingOrgInvites(
	w io.Writer, jsonOutput bool, args orgInviteArgs, result orgInviteResult, err error,
) error {
	if !jsonOutput {
		return err
	}
	result.Status = orgInviteStatusPending
	if !args.link {
		for i := range result.Invites {
			result.Invites[i].AcceptInviteURL = ""
		}
	}
	if renderErr := args.outputFormat.Get()(w, result); renderErr != nil {
		return errors.Join(err, renderErr)
	}
	return err
}

// freePlanInvitesUnavailable is the error type Pulumi Cloud gives the 402 it returns
// when an organization on the Free plan tries to invite someone.
const freePlanInvitesUnavailable apitype.ErrorType = "free_plan_invites_unavailable"

func isFreePlanInvitesError(err error) bool {
	errResp, ok := errors.AsType[*apitype.ErrorResponse](err)
	if !ok {
		return false
	}
	return slices.ContainsFunc(errResp.Errors, func(e apitype.RequestError) bool {
		return e.ErrorType == freePlanInvitesUnavailable
	})
}

type orgInviteRenderFunc func(w io.Writer, result orgInviteResult) error

func renderOrgInviteText(w io.Writer, result orgInviteResult) error {
	if result.Status == "link" {
		linkWord := "links"
		if len(result.Invites) == 1 {
			linkWord = "link"
		}
		fmt.Fprintf(w, "Created %d invitation %s for %s. No email was sent.\n\n",
			len(result.Invites), linkWord, result.Organization)
		for _, inv := range result.Invites {
			fmt.Fprintln(w, inv.Email)
			fmt.Fprintf(w, "  %s\n", inv.AcceptInviteURL)
		}
		fmt.Fprintln(w, "\nShare each link with its recipient. It can only be accepted by an account "+
			"using that email address.")
		return nil
	}

	if result.Status == client.OrgInviteSendStatusConfirmationRequired {
		fmt.Fprintf(w, "Created %s for %s. To email %s, confirm in your browser:\n",
			pluralInvitations(len(result.Invites)), result.Organization, themOrIt(len(result.Invites)))
		fmt.Fprintf(w, "  %s\n", result.ConfirmationURL)
		return nil
	}

	fmt.Fprintf(w, "Emailed invitations to %s.\n", joinEnglish(inviteEmails(result.Invites)))
	if result.FreeInvitesRemaining != nil {
		fmt.Fprintf(w, "You can email %d more %s from the CLI before needing browser confirmation.\n",
			*result.FreeInvitesRemaining, pluralWord(*result.FreeInvitesRemaining))
	}
	return nil
}

func renderOrgInviteJSON(w io.Writer, result orgInviteResult) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(result)
}

// normalizeInviteEmails trims, loosely validates, and case-insensitively dedupes
// the addresses, keeping the first spelling of each.
func normalizeInviteEmails(raw []string) ([]string, error) {
	seen := map[string]bool{}
	var emails []string
	for _, r := range raw {
		email := strings.TrimSpace(r)
		local, domain, ok := strings.Cut(email, "@")
		if !ok || local == "" || !strings.Contains(domain, ".") || strings.ContainsAny(domain, "@") ||
			strings.ContainsAny(email, " \t<>,;") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
			return nil, fmt.Errorf("%q doesn't look like an email address", r)
		}
		key := strings.ToLower(email)
		if seen[key] {
			continue
		}
		seen[key] = true
		emails = append(emails, email)
	}
	if len(emails) > maxOrgInvitesPerRun {
		return nil, fmt.Errorf("you can invite at most %d people at a time; got %d", maxOrgInvitesPerRun, len(emails))
	}
	return emails, nil
}

func inviteEmails(invites []orgInviteResultInvite) []string {
	emails := make([]string, len(invites))
	for i, inv := range invites {
		emails[i] = inv.Email
	}
	return emails
}

func joinEnglish(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	case 2:
		return items[0] + " and " + items[1]
	default:
		return strings.Join(items[:len(items)-1], ", ") + ", and " + items[len(items)-1]
	}
}

func pluralWord(n int) string {
	if n == 1 {
		return "invitation"
	}
	return "invitations"
}

func themOrIt(n int) string {
	if n == 1 {
		return "it"
	}
	return "them"
}

func pluralInvitations(n int) string {
	return fmt.Sprintf("%d %s", n, pluralWord(n))
}
