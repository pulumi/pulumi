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

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/dustin/go-humanize"
	"github.com/spf13/cobra"

	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
	"github.com/pulumi/pulumi/pkg/v3/cmd/esc/cli/client"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
)

type changeRequestCommand struct {
	env *envCommand
	org string
}

func newEnvChangeRequestCmd(env *envCommand) *cobra.Command {
	cr := &changeRequestCommand{env: env}

	cmd := &cobra.Command{
		Use:   "approval",
		Short: "[EXPERIMENTAL] Manage approval requests",
		Long: "[EXPERIMENTAL] Manage approval requests\n" +
			"\n" +
			"When an environment is protected by approval rules, changes to it go through a change request\n" +
			"that must be approved before it is applied. Change requests are created by commands that accept\n" +
			"--draft, such as `env edit` and `env set`. Use `env open --draft=<id>`\n" +
			"to open the draft version of an environment. Requests to open an environment are created by\n" +
			"`env open-request`.\n" +
			"\n" +
			"Subcommands exist for listing, viewing, diffing, approving, applying, closing, commenting on,\n" +
			"rebasing, and showing the events of change requests.",
		Example: fmt.Sprintf("  # Propose a change, then review and apply it\n"+
			"  %[1]s env set my-project/prod app.replicas 3 --draft\n"+
			"  %[1]s env approval list --env my-project/prod\n"+
			"  %[1]s env approval get <change-request-id>\n"+
			"  %[1]s env approval approve <change-request-id> -m \"Looks good\"\n"+
			"  %[1]s env approval apply <change-request-id>", env.esc.command),
		Args: cobra.NoArgs,
	}

	cmd.PersistentFlags().StringVarP(&cr.org, "organization", "o", "",
		"the organization that owns the change request (defaults to your default organization)")

	cmd.AddCommand(newEnvChangeRequestLsCmd(cr))
	cmd.AddCommand(newEnvChangeRequestGetCmd(cr))
	cmd.AddCommand(newEnvChangeRequestApproveCmd(cr))
	cmd.AddCommand(newEnvChangeRequestUnapproveCmd(cr))
	cmd.AddCommand(newEnvChangeRequestApplyCmd(cr))
	cmd.AddCommand(newEnvChangeRequestCloseCmd(cr))
	cmd.AddCommand(newEnvChangeRequestCommentCmd(cr))
	cmd.AddCommand(newEnvChangeRequestDiffCmd(cr))
	cmd.AddCommand(newEnvChangeRequestLogCmd(cr))
	cmd.AddCommand(newEnvChangeRequestRebaseCmd(cr))

	return cmd
}

func (cr *changeRequestCommand) orgName(ctx context.Context) (string, error) {
	if err := cr.env.esc.getCachedClient(ctx); err != nil {
		return "", err
	}
	if cr.org != "" {
		return cr.org, nil
	}
	return cr.env.esc.account.DefaultOrg, nil
}

// warnNoop prints a warning when an action does nothing
func (cr *changeRequestCommand) warnNoop(msg, comment string) {
	if comment != "" {
		msg += " The comment was not posted."
	}
	fmt.Fprint(cr.env.esc.stderr,
		cr.env.esc.colors.Colorize(fmt.Sprintf("%swarning: %v%s\n", colors.SpecWarning, msg, colors.Reset)))
}

// confirm shows the change a change request proposes and asks the user whether to proceed.
// It returns false if the caller should stop, either because of --dry-run or because the user declined.
func (cr *changeRequestCommand) confirm(
	ctx context.Context, w io.Writer, orgName string, c *client.ChangeRequest, verb string, yes, dryRun bool,
) (bool, error) {
	if c.Status == "applied" || c.Status == "closed" {
		return false, fmt.Errorf("change request %v is %v", c.ID, c.Status)
	}

	ref := environmentRef{orgName: orgName, projectName: c.Entity.Project, envName: c.Entity.Name}
	switch c.Action {
	case "open":
		o, err := cr.env.esc.client.GetEnvironmentOpenRequest(ctx, orgName, ref.projectName, ref.envName, c.ID)
		if err != nil {
			return false, fmt.Errorf("getting open request: %w", err)
		}
		fmt.Fprintf(w, "Change request %v will allow %v to open environment %v.\n\n",
			c.ID, ui.SanitizeTerminalText(c.CreatedBy.GithubLogin), ref.String())
		printOpenRequest(w, o)
		if c.Description != "" {
			fmt.Fprintf(w, "Description:\n  %v\n", indentText(c.Description, "  "))
		}
	case "update":
		fmt.Fprintf(w, "Change request %v will update environment %v.\n\n", c.ID, ref.String())
		if err := cr.printDraftDiff(ctx, w, ref, c.ID, ""); err != nil {
			return false, err
		}
	default:
		return false, fmt.Errorf("change request %v has unsupported action %q", c.ID, c.Action)
	}
	fmt.Fprintln(w)

	if dryRun {
		return false, nil
	}
	if yes || cmdutil.IsTruthy(os.Getenv(PulumiSkipConfirmationsEnvVar)) {
		return true, nil
	}
	if !cmdutil.Interactive() {
		return false, backenderr.ErrNonInteractiveRequiresYes
	}
	response, err := ui.PromptUserErr(
		fmt.Sprintf("Do you want to %v this change request?", verb),
		[]string{"yes", "no"},
		"no",
		cr.env.esc.colors,
		ui.SurveyStdio(cr.env.esc.stdin, w)...,
	)
	if err != nil {
		return false, fmt.Errorf("confirmation cancelled: %w", err)
	}
	if response != "yes" {
		return false, errors.New("confirmation declined")
	}
	return true, nil
}

func printOpenRequest(w io.Writer, o *client.EnvironmentOpenRequest) {
	fmt.Fprintf(w, "Access duration: %v\n", time.Duration(o.AccessDurationSeconds)*time.Second)
	fmt.Fprintf(w, "Grant expiration: %v\n", time.Duration(o.GrantExpirationSeconds)*time.Second)
}

// indentText returns s without terminal control sequences, with every line after the first indented.
func indentText(s, indent string) string {
	return strings.ReplaceAll(ui.SanitizeTerminalText(s), "\n", "\n"+indent)
}

// sanitizeDefinition returns environment definition text that is safe to print to a terminal. Escape characters
// and every character that YAML reads as a line break, other than a newline, are shown as escapes like `\r`.
func sanitizeDefinition(s string) string {
	s = strings.NewReplacer(
		"\r\n", "\n",
		"\r", `\r`,
		"\u0085", `\u0085`,
		"\u2028", `\u2028`,
		"\u2029", `\u2029`,
		"\x1b", `\x1b`,
	).Replace(s)
	return ui.SanitizeTerminalText(s)
}

// printDraftDiff prints the difference between the given version of an environment and a change request's draft.
func (cr *changeRequestCommand) printDraftDiff(
	ctx context.Context, w io.Writer, ref environmentRef, changeRequestID, version string,
) error {
	old, _, _, err := cr.env.esc.client.GetEnvironment(ctx, ref.orgName, ref.projectName, ref.envName, version, false)
	if err != nil {
		return fmt.Errorf("getting environment definition: %w", err)
	}
	draft, _, err := cr.env.esc.client.GetEnvironmentDraft(
		ctx, ref.orgName, ref.projectName, ref.envName, changeRequestID)
	if err != nil {
		return fmt.Errorf("getting draft definition: %w", err)
	}
	oldName := ref.String()
	if version != "" {
		oldName += "@" + version
	}
	if d := diff(oldName, string(old), "draft "+changeRequestID, string(draft)); d != "" {
		fmt.Fprint(w, sanitizeDefinition(d))
	} else {
		fmt.Fprintln(w, "The draft does not change the environment definition.")
	}
	return nil
}

func newEnvChangeRequestLsCmd(cr *changeRequestCommand) *cobra.Command {
	var status string
	var output string

	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "[EXPERIMENTAL] List change requests.",
		Long: "[EXPERIMENTAL] List change requests\n" +
			"\n" +
			"This command lists the open change requests in an organization, optionally filtered to a single environment.\n" +
			"Use --status to list change requests with a different status.\n",
		Example: fmt.Sprintf("  # List open change requests in your default organization\n"+
			"  %[1]s env approval list\n\n"+
			"  # List open change requests for one environment\n"+
			"  %[1]s env approval list --env my-project/prod\n\n"+
			"  # List change requests with any status in another organization, as JSON\n"+
			"  %[1]s env approval list --organization my-org --status all --output json", cr.env.esc.command),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()

			format, err := parseOutputFormat(output)
			if err != nil {
				return err
			}

			orgName, err := cr.orgName(ctx)
			if err != nil {
				return err
			}

			refStr := cr.env.envNameFlag
			var ref *environmentRef
			if refStr != "" {
				if cr.org != "" && strings.Count(refStr, "/") < 2 {
					if !strings.Contains(refStr, "/") {
						refStr = client.DefaultProject + "/" + refStr
					}
					refStr = cr.org + "/" + refStr
				}
				r, err := cr.env.getExistingEnvRefWithRelative(ctx, refStr, nil)
				if err != nil {
					return err
				}
				if r.version != "" {
					return errors.New("the list command does not accept versions")
				}
				if cr.org != "" && !strings.EqualFold(r.orgName, cr.org) {
					return fmt.Errorf("environment %v is not in organization %v", r.String(), cr.org)
				}
				ref, orgName = &r, r.orgName
			}

			changeRequests := []client.ChangeRequest{}
			token := ""
			for {
				page, next, err := cr.env.esc.client.ListChangeRequests(ctx, orgName, token)
				if err != nil {
					return fmt.Errorf("listing change requests: %w", err)
				}
				for _, c := range page {
					if !matchesStatusFilter(c, status) {
						continue
					}
					matchesEnvFilter := ref == nil ||
						(strings.EqualFold(c.Entity.Project, ref.projectName) && strings.EqualFold(c.Entity.Name, ref.envName))
					if !matchesEnvFilter {
						continue
					}
					changeRequests = append(changeRequests, c)
				}
				if next == "" || next == token {
					break
				}
				token = next
			}

			if format == outputJSON {
				return writeJSON(cr.env.esc.stdout, struct {
					ChangeRequests []client.ChangeRequest `json:"changeRequests"`
				}{changeRequests})
			}

			if len(changeRequests) == 0 {
				fmt.Fprintln(cr.env.esc.stderr, "No change requests found.")
				return nil
			}

			header := []any{"ID"}
			if ref == nil {
				header = append(header, "Environment")
			}
			header = append(header, "Action")
			if status != "open" {
				header = append(header, "Status")
			}
			t := newTable(cr.env.esc.stdout)
			t.AppendHeader(append(header, "Author"))
			for _, c := range changeRequests {
				row := []any{c.ID}
				if ref == nil {
					row = append(row, c.Entity.Project+"/"+c.Entity.Name)
				}
				row = append(row, c.Action)
				if status != "open" {
					row = append(row, c.Status)
				}
				t.AppendRow(append(row, ui.SanitizeTerminalText(c.CreatedBy.GithubLogin)))
			}
			t.Render()
			return nil
		},
	}

	cmd.Flags().StringVar(&status, "status", "open",
		"only list change requests with this status: open (draft, pending, or ready), applied, closed, or all")
	addOutputFlag(cmd, &output)

	return cmd
}

func matchesStatusFilter(c client.ChangeRequest, filter string) bool {
	switch filter {
	case "all":
		return true
	case "open":
		return c.Status == "draft" || c.Status == "pending" || c.Status == "ready"
	default:
		return strings.EqualFold(c.Status, filter)
	}
}

func newEnvChangeRequestGetCmd(cr *changeRequestCommand) *cobra.Command {
	var output string

	cmd := &cobra.Command{
		Use:   "get <change-request-id>",
		Short: "[EXPERIMENTAL] Show a change request.",
		Long: "[EXPERIMENTAL] Show a change request\n" +
			"\n" +
			"This command shows a change request's status, description, and approvals.\n" +
			"\n" +
			"For an update request, it also shows the environment revision the draft is based on. If the\n" +
			"environment has changed since then, use `env approval rebase` to bring the draft up to date.\n" +
			"For an open request, it also shows the access duration and grant expiration.\n",
		Example: fmt.Sprintf("  # Show a change request\n"+
			"  %[1]s env approval get <change-request-id>\n\n"+
			"  # Show a change request as JSON\n"+
			"  %[1]s env approval get <change-request-id> --output json", cr.env.esc.command),
		Args: cmdutil.SpecificArgs([]string{"change-request-id"}),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			format, err := parseOutputFormat(output)
			if err != nil {
				return err
			}

			orgName, err := cr.orgName(ctx)
			if err != nil {
				return err
			}

			c, err := cr.env.esc.client.GetChangeRequest(ctx, orgName, args[0])
			if err != nil {
				return fmt.Errorf("getting change request: %w", err)
			}
			if c.Entity.EntityType != "environment" {
				return fmt.Errorf("change request %v is not an environment change request", c.ID)
			}
			ref := environmentRef{orgName: orgName, projectName: c.Entity.Project, envName: c.Entity.Name}

			var draftStatus *client.EnvironmentDraftStatus
			var openRequest *client.EnvironmentOpenRequest
			var url string
			switch c.Action {
			case "open":
				openRequest, err = cr.env.esc.client.GetEnvironmentOpenRequest(
					ctx, orgName, ref.projectName, ref.envName, c.ID)
				if err != nil {
					return fmt.Errorf("getting open request: %w", err)
				}
				url = cr.env.esc.openRequestURL(ref, c.ID)
			case "update":
				draftStatus, err = cr.env.esc.client.GetEnvironmentDraftStatus(
					ctx, orgName, ref.projectName, ref.envName, c.ID)
				if err != nil {
					return fmt.Errorf("getting draft status: %w", err)
				}
				url = cr.env.esc.changeRequestURL(ref, c.ID)
			default:
				return fmt.Errorf("change request %v has unsupported action %q", c.ID, c.Action)
			}

			if format == outputJSON {
				return writeJSON(cr.env.esc.stdout, struct {
					*client.GetChangeRequestResponse
					DraftStatus *client.EnvironmentDraftStatus `json:"draftStatus,omitempty"`
					OpenRequest *client.EnvironmentOpenRequest `json:"openRequest,omitempty"`
					URL         string                         `json:"url,omitempty"`
				}{c, draftStatus, openRequest, url})
			}

			printChangeRequest(cr.env.esc.stdout, ref, c, draftStatus, openRequest, cr.env.esc.colors.Hyperlink(url, url))
			return nil
		},
	}

	addOutputFlag(cmd, &output)

	return cmd
}

func printChangeRequest(
	w io.Writer,
	ref environmentRef,
	c *client.GetChangeRequestResponse,
	draftStatus *client.EnvironmentDraftStatus,
	openRequest *client.EnvironmentOpenRequest,
	url string,
) {
	fmt.Fprintf(w, "ID: %v\n", c.ID)
	fmt.Fprintf(w, "Environment: %v\n", ref.String())
	fmt.Fprintf(w, "Action: %v\n", c.Action)
	fmt.Fprintf(w, "Status: %v\n", c.Status)
	fmt.Fprintf(w, "Author: %v <%v>\n",
		ui.SanitizeTerminalText(c.CreatedBy.Name), ui.SanitizeTerminalText(c.CreatedBy.GithubLogin))
	fmt.Fprintf(w, "Created: %v\n", humanize.Time(c.CreatedAt))
	fmt.Fprintf(w, "Revision: %v\n", c.LatestRevisionNumber)
	if draftStatus != nil {
		fmt.Fprintf(w, "Base environment revision: %v\n", draftStatus.BaseRevision)
		fmt.Fprintf(w, "Current environment revision: %v\n", draftStatus.EnvironmentRevision)
	}
	if openRequest != nil {
		printOpenRequest(w, openRequest)
	}
	if c.Description != "" {
		fmt.Fprintf(w, "Description:\n  %v\n", indentText(c.Description, "  "))
	}

	gates := c.GateEvaluation
	fmt.Fprintf(w, "Approved: %v\n", gates.Satisfied)
	for _, g := range gates.ApplicableGates {
		state := "satisfied"
		if !g.Satisfied {
			state = "not satisfied"
		}
		fmt.Fprintf(w, "  %v (%v)", ui.SanitizeTerminalText(g.Name), state)
		if g.RuleDetails.RuleType == "approval_required" {
			approvers := make([]string, len(g.RuleDetails.Approvers))
			for i, a := range g.RuleDetails.Approvers {
				approvers[i] = ui.SanitizeTerminalText(a.GithubLogin)
			}
			fmt.Fprintf(w, ": %v of %v approvals", len(approvers), g.RuleDetails.RequiredApprovals)
			if len(approvers) != 0 {
				fmt.Fprintf(w, " (%v)", strings.Join(approvers, ", "))
			}
		}
		fmt.Fprintln(w)
	}

	if url != "" {
		fmt.Fprintf(w, "URL: %v\n", url)
	}
}

func newEnvChangeRequestApproveCmd(cr *changeRequestCommand) *cobra.Command {
	var comment string
	var yes, dryRun bool

	cmd := &cobra.Command{
		Use:   "approve <change-request-id>",
		Short: "[EXPERIMENTAL] Approve a change request.",
		Long: "[EXPERIMENTAL] Approve a change request\n" +
			"\n" +
			"This command shows what the change request proposes and asks for confirmation, then approves\n" +
			"its latest revision. For an update request, it shows the draft's diff. For an open request,\n" +
			"it shows who is asking to open the environment and for how long. Use `env approval get` to\n" +
			"see how many approvals are still required.\n",
		Example: fmt.Sprintf("  # Approve a change request\n"+
			"  %[1]s env approval approve <change-request-id>\n\n"+
			"  # Approve with a comment\n"+
			"  %[1]s env approval approve <change-request-id> -m \"Looks good\"\n\n"+
			"  # Show the proposed change without approving it\n"+
			"  %[1]s env approval approve <change-request-id> --dry-run", cr.env.esc.command),
		Args: cmdutil.SpecificArgs([]string{"change-request-id"}),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			orgName, err := cr.orgName(ctx)
			if err != nil {
				return err
			}

			c, err := cr.env.esc.client.GetChangeRequest(ctx, orgName, args[0])
			if err != nil {
				return fmt.Errorf("getting change request: %w", err)
			}
			if ok, err := cr.confirm(ctx, cr.env.esc.stdout, orgName, &c.ChangeRequest, "approve", yes, dryRun); !ok {
				return err
			}

			err = cr.env.esc.client.ApproveChangeRequest(ctx, orgName, c.ID, c.LatestRevisionNumber, comment)
			if err != nil {
				return fmt.Errorf("approving change request: %w", err)
			}

			fmt.Fprintf(cr.env.esc.stderr, "Approved change request %v\n", c.ID)
			return nil
		},
	}

	cmd.Flags().StringVarP(&comment, "message", "m", "", "a comment to add with the approval")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "skip the confirmation prompt")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show the proposed change without approving it")

	return cmd
}

func newEnvChangeRequestUnapproveCmd(cr *changeRequestCommand) *cobra.Command {
	return &cobra.Command{
		Use:   "unapprove <change-request-id>",
		Short: "[EXPERIMENTAL] Remove your approval from a change request.",
		Long: "[EXPERIMENTAL] Remove your approval from a change request\n" +
			"\n" +
			"This command withdraws an approval you gave earlier, for example if you approved by mistake.\n" +
			"To reject a change request outright, use `env approval close`.\n",
		Example: fmt.Sprintf("  %[1]s env approval unapprove <change-request-id>", cr.env.esc.command),
		Args:    cmdutil.SpecificArgs([]string{"change-request-id"}),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			orgName, err := cr.orgName(ctx)
			if err != nil {
				return err
			}

			if err := cr.env.esc.client.UnapproveChangeRequest(ctx, orgName, args[0]); err != nil {
				return fmt.Errorf("removing approval: %w", err)
			}

			fmt.Fprintf(cr.env.esc.stderr, "Removed approval from change request %v\n", args[0])
			return nil
		},
	}
}

func newEnvChangeRequestApplyCmd(cr *changeRequestCommand) *cobra.Command {
	var output string
	var yes, dryRun bool

	cmd := &cobra.Command{
		Use:   "apply <change-request-id>",
		Short: "[EXPERIMENTAL] Apply a change request.",
		Long: "[EXPERIMENTAL] Apply a change request\n" +
			"\n" +
			"This command shows what the change request proposes and asks for confirmation, then applies\n" +
			"it. Applying an update request updates the environment. Applying an open request lets the\n" +
			"requester open the environment. The change request must have all required approvals.\n",
		Example: fmt.Sprintf("  # Apply a change request\n"+
			"  %[1]s env approval apply <change-request-id>\n\n"+
			"  # Apply without a confirmation prompt\n"+
			"  %[1]s env approval apply <change-request-id> --yes\n\n"+
			"  # Show the proposed change without applying it\n"+
			"  %[1]s env approval apply <change-request-id> --dry-run", cr.env.esc.command),
		Args: cmdutil.SpecificArgs([]string{"change-request-id"}),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			format, err := parseOutputFormat(output)
			if err != nil {
				return err
			}

			orgName, err := cr.orgName(ctx)
			if err != nil {
				return err
			}

			c, err := cr.env.esc.client.GetChangeRequest(ctx, orgName, args[0])
			if err != nil {
				return fmt.Errorf("getting change request: %w", err)
			}
			if c.Status == "applied" {
				cr.warnNoop(fmt.Sprintf("Change request %v is already applied.", c.ID), "")
				if format == outputJSON {
					return writeJSON(cr.env.esc.stdout, &client.ChangeRequestApplyResult{})
				}
				return nil
			}
			w := cr.env.esc.stdout
			if format == outputJSON {
				w = cr.env.esc.stderr
			}
			if ok, err := cr.confirm(ctx, w, orgName, &c.ChangeRequest, "apply", yes, dryRun); !ok {
				return err
			}

			result, err := cr.env.esc.client.ApplyChangeRequest(ctx, orgName, c.ID)
			if err != nil {
				return fmt.Errorf("applying change request: %w", err)
			}

			if format == outputJSON {
				return writeJSON(cr.env.esc.stdout, result)
			}

			fmt.Fprintf(cr.env.esc.stderr, "Applied change request %v\n", c.ID)
			if result.Message != "" {
				fmt.Fprintln(cr.env.esc.stderr, result.Message)
			}
			if c.Action == "open" {
				fmt.Fprintln(cr.env.esc.stderr, "Open request approved. The requester can now open the environment.")
			}
			return nil
		},
	}

	addOutputFlag(cmd, &output)
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "skip the confirmation prompt")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show the proposed change without applying it")

	return cmd
}

func newEnvChangeRequestCloseCmd(cr *changeRequestCommand) *cobra.Command {
	var comment string

	cmd := &cobra.Command{
		Use:   "close <change-request-id>",
		Short: "[EXPERIMENTAL] Close a change request.",
		Long: "[EXPERIMENTAL] Close a change request\n" +
			"\n" +
			"This command closes a change request without applying it. A closed change request cannot be\n" +
			"reopened.\n",
		Example: fmt.Sprintf("  # Close a change request\n"+
			"  %[1]s env approval close <change-request-id>\n\n"+
			"  # Close with a comment explaining why\n"+
			"  %[1]s env approval close <change-request-id> -m \"Superseded by another change\"",
			cr.env.esc.command),
		Args: cmdutil.SpecificArgs([]string{"change-request-id"}),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			orgName, err := cr.orgName(ctx)
			if err != nil {
				return err
			}

			c, err := cr.env.esc.client.GetChangeRequest(ctx, orgName, args[0])
			if err != nil {
				return fmt.Errorf("getting change request: %w", err)
			}
			if c.Status == "closed" {
				cr.warnNoop(fmt.Sprintf("Change request %v is already closed.", c.ID), comment)
				return nil
			}

			if err := cr.env.esc.client.CloseChangeRequest(ctx, orgName, c.ID, comment); err != nil {
				return fmt.Errorf("closing change request: %w", err)
			}

			fmt.Fprintf(cr.env.esc.stderr, "Closed change request %v\n", c.ID)
			return nil
		},
	}

	cmd.Flags().StringVarP(&comment, "message", "m", "", "a comment explaining why the change request was closed")

	return cmd
}

func newEnvChangeRequestCommentCmd(cr *changeRequestCommand) *cobra.Command {
	var comment string

	cmd := &cobra.Command{
		Use:   "comment <change-request-id>",
		Short: "[EXPERIMENTAL] Comment on a change request.",
		Long: "[EXPERIMENTAL] Comment on a change request\n" +
			"\n" +
			"This command adds a comment to a change request. To comment while approving or closing,\n" +
			"use -m on `env approval approve` or `env approval close`.\n",
		Example: fmt.Sprintf("  %[1]s env approval comment <change-request-id> -m \"Can we lower the TTL?\"",
			cr.env.esc.command),
		Args: cmdutil.SpecificArgs([]string{"change-request-id"}),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			orgName, err := cr.orgName(ctx)
			if err != nil {
				return err
			}

			if err := cr.env.esc.client.AddChangeRequestComment(ctx, orgName, args[0], comment); err != nil {
				return fmt.Errorf("adding comment: %w", err)
			}

			fmt.Fprintf(cr.env.esc.stderr, "Added comment to change request %v\n", args[0])
			return nil
		},
	}

	cmd.Flags().StringVarP(&comment, "message", "m", "", "the comment")
	_ = cmd.MarkFlagRequired("message")

	return cmd
}

func newEnvChangeRequestDiffCmd(cr *changeRequestCommand) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "diff <change-request-id>",
		Short: "[EXPERIMENTAL] Show the change a change request proposes.",
		Long: "[EXPERIMENTAL] Show the change a change request proposes\n" +
			"\n" +
			"This command shows the difference between the environment revision the draft is based on and\n" +
			"the draft.\n",
		Example: fmt.Sprintf("  %[1]s env approval diff <change-request-id>", cr.env.esc.command),
		Args:    cmdutil.SpecificArgs([]string{"change-request-id"}),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			orgName, err := cr.orgName(ctx)
			if err != nil {
				return err
			}

			c, err := cr.env.esc.client.GetChangeRequest(ctx, orgName, args[0])
			if err != nil {
				return fmt.Errorf("getting change request: %w", err)
			}
			if c.Entity.EntityType != "environment" || c.Action != "update" {
				return errors.New("diff is only supported for environment drafts")
			}
			ref := environmentRef{orgName: orgName, projectName: c.Entity.Project, envName: c.Entity.Name}

			status, err := cr.env.esc.client.GetEnvironmentDraftStatus(ctx, orgName, ref.projectName, ref.envName, c.ID)
			if err != nil {
				return fmt.Errorf("getting draft status: %w", err)
			}
			return cr.printDraftDiff(ctx, cr.env.esc.stdout, ref, c.ID, strconv.Itoa(status.BaseRevision))
		},
	}

	return cmd
}

func newEnvChangeRequestLogCmd(cr *changeRequestCommand) *cobra.Command {
	var output string

	cmd := &cobra.Command{
		Use:   "log <change-request-id>",
		Short: "[EXPERIMENTAL] Show a change request's events.",
		Long: "[EXPERIMENTAL] Show a change request's events\n" +
			"\n" +
			"This command shows a change request's events, such as new revisions, approvals, comments, and\n" +
			"status changes.\n",
		Example: fmt.Sprintf("  # Show a change request's events\n"+
			"  %[1]s env approval log <change-request-id>\n\n"+
			"  # Show a change request's events as JSON\n"+
			"  %[1]s env approval log <change-request-id> --output json", cr.env.esc.command),
		Args: cmdutil.SpecificArgs([]string{"change-request-id"}),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			format, err := parseOutputFormat(output)
			if err != nil {
				return err
			}

			orgName, err := cr.orgName(ctx)
			if err != nil {
				return err
			}

			events := []client.ChangeRequestEvent{}
			token := ""
			for {
				page, next, err := cr.env.esc.client.ListChangeRequestEvents(ctx, orgName, args[0], token)
				if err != nil {
					return fmt.Errorf("listing change request events: %w", err)
				}
				for _, e := range page {
					if e.ReplacedBy == "" {
						events = append(events, e)
					}
				}
				if next == "" || next == token {
					break
				}
				token = next
			}

			if format == outputJSON {
				return writeJSON(cr.env.esc.stdout, struct {
					Events []client.ChangeRequestEvent `json:"events"`
				}{events})
			}

			for _, e := range events {
				printChangeRequestEvent(cr.env.esc.stdout, e)
			}
			return nil
		},
	}

	addOutputFlag(cmd, &output)

	return cmd
}

func printChangeRequestEvent(w io.Writer, e client.ChangeRequestEvent) {
	var what, body string
	switch e.EventType {
	case "approved_by_user":
		what = fmt.Sprintf("approved revision %v", e.RevisionNumber)
	case "unapproved_by_user":
		what = "removed their approval"
	case "commented":
		what = "commented"
	case "description_updated":
		what, body = "updated the description", e.NewDescription
	case "revision_added":
		what = fmt.Sprintf("added revision %v", e.RevisionNumber)
	case "status_changed":
		// Initial draft state represents the change request was created
		if e.PreviousStatus == "" && e.NewStatus == "draft" {
			what = "created the change request"
			break
		}
		switch {
		case e.Reason == "submitted_for_approval":
			what = "submitted the change request for approval"
		case e.Reason == "manually_closed":
			what = "closed the change request"
		case e.Reason == "applied successfully":
			what = "applied the change request"
		case e.Reason == "gate_evaluation" && e.NewStatus == "ready":
			what = "changed the status from pending to ready (approval rules met)"
		case e.Reason == "gate_evaluation" && e.NewStatus == "pending":
			what = "changed the status from ready to pending (approval rules no longer met)"
		default:
			what = fmt.Sprintf("changed the status from %v to %v", e.PreviousStatus, e.NewStatus)
			if e.Reason != "" {
				what += " (" + e.Reason + ")"
			}
		}
	default:
		what = e.EventType
	}
	fmt.Fprintf(w, "%v  %v %v\n", humanize.Time(e.CreatedAt),
		ui.SanitizeTerminalText(e.CreatedBy.GithubLogin), ui.SanitizeTerminalText(what))
	for _, text := range []string{e.Comment, body} {
		if text != "" {
			fmt.Fprintf(w, "    %v\n", indentText(text, "    "))
		}
	}
}

func newEnvChangeRequestRebaseCmd(cr *changeRequestCommand) *cobra.Command {
	var output string

	cmd := &cobra.Command{
		Use:   "rebase <change-request-id>",
		Short: "[EXPERIMENTAL] Rebase a draft onto the environment's current revision.",
		Long: "[EXPERIMENTAL] Rebase a draft onto the environment's current revision\n" +
			"\n" +
			"This command replays a draft's changes onto the environment's current revision.\n" +
			"If the draft conflicts with the current revision, the draft is left unchanged and\n" +
			"each conflict is shown in the revision the draft is based on, the draft, and the current\n" +
			"revision.\n",
		Example: fmt.Sprintf("  %[1]s env approval rebase <change-request-id>", cr.env.esc.command),
		Args:    cmdutil.SpecificArgs([]string{"change-request-id"}),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			format, err := parseOutputFormat(output)
			if err != nil {
				return err
			}

			orgName, err := cr.orgName(ctx)
			if err != nil {
				return err
			}

			c, err := cr.env.esc.client.GetChangeRequest(ctx, orgName, args[0])
			if err != nil {
				return fmt.Errorf("getting change request: %w", err)
			}
			if c.Entity.EntityType != "environment" || c.Action != "update" {
				return errors.New("rebase is only supported for environment drafts")
			}
			if c.Status == "applied" || c.Status == "closed" {
				return fmt.Errorf("change request %v is %v", c.ID, c.Status)
			}
			ref := environmentRef{orgName: orgName, projectName: c.Entity.Project, envName: c.Entity.Name}

			status, err := cr.env.esc.client.GetEnvironmentDraftStatus(ctx, orgName, ref.projectName, ref.envName, c.ID)
			if err != nil {
				return fmt.Errorf("getting draft status: %w", err)
			}
			if status.BaseRevision == status.EnvironmentRevision {
				cr.warnNoop(fmt.Sprintf("Change request %v is already based on the current environment revision.", c.ID), "")
				if format == outputJSON {
					return writeJSON(cr.env.esc.stdout, &client.EnvironmentDraftRebaseResponse{
						ChangeRequestID:     c.ID,
						DraftRevisionNumber: status.DraftRevisionNumber,
						Conflicts:           []client.EnvironmentDraftConflict{},
					})
				}
				return nil
			}

			resp, err := cr.env.esc.client.RebaseEnvironmentDraft(ctx, orgName, ref.projectName, ref.envName, c.ID)
			if err != nil {
				return fmt.Errorf("rebasing draft: %w", err)
			}

			if format == outputJSON {
				if err := writeJSON(cr.env.esc.stdout, resp); err != nil {
					return err
				}
			} else if len(resp.Conflicts) == 0 {
				fmt.Fprintf(cr.env.esc.stderr, "Rebased change request %v (revision %v)\n", c.ID, resp.DraftRevisionNumber)
			} else {
				base, _, _, err := cr.env.esc.client.GetEnvironment(
					ctx, orgName, ref.projectName, ref.envName, strconv.Itoa(status.BaseRevision), false)
				if err != nil {
					return fmt.Errorf("getting base definition: %w", err)
				}
				current, _, _, err := cr.env.esc.client.GetEnvironment(
					ctx, orgName, ref.projectName, ref.envName, "", false)
				if err != nil {
					return fmt.Errorf("getting environment definition: %w", err)
				}
				draft, _, err := cr.env.esc.client.GetEnvironmentDraft(ctx, orgName, ref.projectName, ref.envName, c.ID)
				if err != nil {
					return fmt.Errorf("getting draft definition: %w", err)
				}
				printRebaseConflicts(cr.env.esc.stdout, resp.Conflicts, status, string(base), string(current),
					string(draft))
			}

			if len(resp.Conflicts) != 0 {
				return fmt.Errorf("rebase of change request %v has %v conflict(s); the draft was not changed",
					c.ID, len(resp.Conflicts))
			}
			return nil
		},
	}

	addOutputFlag(cmd, &output)

	return cmd
}

// printRebaseConflicts shows the lines of each conflict in the base revision, the draft, and the
// current revision.
func printRebaseConflicts(
	w io.Writer,
	conflicts []client.EnvironmentDraftConflict,
	status *client.EnvironmentDraftStatus,
	base, current, draft string,
) {
	printSection := func(label, src string, start, end int, empty string) {
		fmt.Fprintf(w, "  %v:\n", label)

		// Print empty message when range is empty (represented by range end == start)
		if end <= start {
			fmt.Fprintf(w, "    %v\n", empty)
			return
		}

		lines := strings.Split(strings.TrimSuffix(sanitizeDefinition(src), "\n"), "\n")
		for i := max(start, 1); i < end && i <= len(lines); i++ {
			fmt.Fprintf(w, "    %v\n", lines[i-1])
		}
	}

	for i, c := range conflicts {
		if i > 0 {
			fmt.Fprintln(w)
		}
		fmt.Fprintf(w, "Conflict %v:\n", i+1)
		printSection(fmt.Sprintf("Base (revision %v)", status.BaseRevision), base, c.StartLine, c.EndLine, "(no lines)")
		printSection("Your draft", draft, c.DraftStartLine, c.DraftEndLine, "(deleted)")
		printSection(fmt.Sprintf("Current (revision %v)", status.EnvironmentRevision), current,
			c.HeadStartLine, c.HeadEndLine, "(deleted)")
	}
}
