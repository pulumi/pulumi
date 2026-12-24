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

package policy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
)

// policyIssueListClient is the narrow subset of cloud-API operations the list
// command needs. Defined here so tests can stub a thin interface instead of
// the full HTTP client surface.
type policyIssueListClient interface {
	ListPolicyIssues(
		ctx context.Context, orgName string, opts client.ListPolicyIssuesOptions,
	) (apitype.ListPolicyIssuesResponse, error)
}

// policyIssueListClientFactory resolves a cloud client and the organization
// to list issues for. orgFlag carries the raw value of `--org` (empty means
// "use the default org").
type policyIssueListClientFactory func(
	ctx context.Context, orgFlag string,
) (policyIssueListClient, string, error)

// policyIssueListArgs collects the flag values for the list command, in one
// struct so Run can be driven directly from tests.
type policyIssueListArgs struct {
	org          string
	count        int64
	all          bool
	closed       bool
	filters      policyIssueFilters
	outputFormat outputflag.OutputFlag[policyIssueListRenderFunc]
}

// defaultPolicyIssueListOutputFormat wires the OutputFlag to the per-format
// renderers so `--output` selects between them.
func defaultPolicyIssueListOutputFormat() outputflag.OutputFlag[policyIssueListRenderFunc] {
	return outputflag.OutputFlag[policyIssueListRenderFunc]{
		RenderForTerminal: renderPolicyIssueListTable,
		RenderJSON:        renderPolicyIssueListJSON,
	}
}

// newPolicyIssueListCmd builds `pulumi policy issue list` with the production
// client factory. The factory is overridable via newPolicyIssueListCmdWith for
// tests.
func newPolicyIssueListCmd() *cobra.Command {
	return newPolicyIssueListCmdWith(defaultPolicyIssueListClientFactory)
}

func newPolicyIssueListCmdWith(factory policyIssueListClientFactory) *cobra.Command {
	contract.Assertf(factory != nil, "policyIssueListClientFactory must not be nil")
	var args policyIssueListArgs
	args.outputFormat = defaultPolicyIssueListOutputFormat()

	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "[EXPERIMENTAL] List policy issues for an organization",
		Long: "[EXPERIMENTAL] List policy issues for an organization.\n" +
			"\n" +
			"Lists the active policy issues for the organization, or the closed\n" +
			"issues when --closed is passed. Each issue represents a violation\n" +
			"detected by a Policy Pack during a stack update or a continuous-compliance\n" +
			"scan, and includes the violating resource, policy details, status, and\n" +
			"enforcement level.\n" +
			"\n" +
			"Default output is a human-readable table; pass --output=json for the\n" +
			"full response as a JSON envelope.",
		Example: "  # List active policy issues\n" +
			"  pulumi policy issue ls\n\n" +
			"  # List all closed policy issues as JSON\n" +
			"  pulumi policy issue ls --closed --all --output json\n\n" +
			"  # List open high and critical severity issues\n" +
			"  pulumi policy issue ls --severity high --severity critical --status open\n\n" +
			"  # List issues for a stack, newest first, as JSON\n" +
			"  pulumi policy issue ls --stack web/prod --sort observedAt:desc --output json",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runPolicyIssueList(cmd.Context(), cmd.OutOrStdout(), factory, args)
		},
	}

	constrictor.AttachArguments(cmd, constrictor.NoArgs)

	cmd.Flags().StringVar(&args.org, "org", "", "The organization to list policy issues for")
	cmd.Flags().Int64Var(&args.count, "count", 0,
		"Maximum number of issues to return (default 100)")
	cmd.Flags().BoolVar(&args.all, "all", false, "Return all matching issues; mutually exclusive with --count")
	cmd.Flags().BoolVar(&args.closed, "closed", false, "List closed issues instead of active ones")
	addPolicyIssueFilterFlags(cmd.Flags(), &args.filters)
	cmd.MarkFlagsMutuallyExclusive("count", "all")
	outputflag.VarP(cmd.Flags(), &args.outputFormat)

	return cmd
}

// defaultPolicyIssueListClientFactory is the production wiring: resolve the
// cloud backend, pick the effective organization, and hand back the
// underlying *client.Client.
func defaultPolicyIssueListClientFactory(
	ctx context.Context, orgFlag string,
) (policyIssueListClient, string, error) {
	c, org, err := resolvePolicyIssueCloudClient(
		ctx, pkgWorkspace.Instance, cmdBackend.DefaultLoginManager, orgFlag, "listing policy issues")
	if err != nil {
		return nil, "", err
	}
	return c, org, nil
}

// resolvePolicyIssueCloudClient resolves the Pulumi Cloud client and the effective
// organization. action completes the sentence
// "<action> requires the Pulumi Cloud backend" when the backend isn't cloud.
func resolvePolicyIssueCloudClient(
	ctx context.Context, ws pkgWorkspace.Context, lm cmdBackend.LoginManager, orgFlag, action string,
) (*client.Client, string, error) {
	opts := display.Options{Color: cmdutil.GetGlobalColorization()}

	be, err := cmdBackend.CurrentBackend(ctx, ws, lm, nil, opts)
	if err != nil {
		return nil, "", err
	}
	cloudBackend, ok := be.(httpstate.Backend)
	if !ok {
		return nil, "", fmt.Errorf("%s requires the Pulumi Cloud backend; run `pulumi login`", action)
	}

	userName, orgs, _, err := cloudBackend.CurrentUser()
	if err != nil {
		return nil, "", err
	}

	org := orgFlag
	if org == "" {
		defaultOrg, err := cloudBackend.GetDefaultOrg(ctx)
		if err != nil {
			return nil, "", err
		}
		org = defaultOrg
	}
	if org == "" {
		org = userName
	}

	if !slices.Contains(orgs, org) && org != userName {
		return nil, "", fmt.Errorf("user %s is not a member of organization %s", userName, org)
	}

	return cloudBackend.Client(), org, nil
}

// defaultPageSize is the number of items fetched per API call.
const policyIssueDefaultPageSize = 100

// runPolicyIssueList is the cobra-decoupled command body so tests can drive
// it directly without spinning up the flag parser.
func runPolicyIssueList(
	ctx context.Context, w io.Writer,
	factory policyIssueListClientFactory, args policyIssueListArgs,
) error {
	if err := validatePolicyIssueFilters(args.filters); err != nil {
		return err
	}

	c, org, err := factory(ctx, args.org)
	if err != nil {
		return err
	}

	filterModel, sortModel, err := buildPolicyIssueGrid(args.filters)
	if err != nil {
		return err
	}

	// Determine how many results to fetch.
	want := int64(policyIssueDefaultPageSize) // default: one page
	if args.count > 0 {
		want = args.count
	} else if args.all {
		want = -1 // sentinel: fetch everything
	}

	var allIssues []apitype.PolicyIssue
	var rowCount *int
	startRow := 0

	for {
		pageSize := policyIssueDefaultPageSize
		if want > 0 && int64(pageSize) > want-int64(len(allIssues)) {
			pageSize = int(want - int64(len(allIssues)))
		}

		resp, err := c.ListPolicyIssues(ctx, org, client.ListPolicyIssuesOptions{
			StartRow:    startRow,
			EndRow:      startRow + pageSize,
			Closed:      args.closed,
			FilterModel: filterModel,
			SortModel:   sortModel,
		})
		if err != nil {
			return err
		}
		rowCount = resp.RowCount
		allIssues = append(allIssues, resp.PolicyIssues...)

		// Stop if we've collected enough, or there are no more results.
		if want > 0 && int64(len(allIssues)) >= want {
			allIssues = allIssues[:want]
			break
		}
		if rowCount == nil || len(allIssues) >= *rowCount || len(resp.PolicyIssues) == 0 {
			break
		}
		startRow += len(resp.PolicyIssues)
	}

	return args.outputFormat.Get()(w, apitype.ListPolicyIssuesResponse{
		PolicyIssues: allIssues,
		RowCount:     rowCount,
	}, args.closed)
}

type policyIssueListRenderFunc func(
	w io.Writer, resp apitype.ListPolicyIssuesResponse, closed bool,
) error

// policyIssueMessageMax is the maximum width of the message column in the
// human-readable table. Longer messages are truncated with an ellipsis so the
// table stays readable in narrow terminals.
const policyIssueMessageMax = 60

// truncateMessage shortens s to at most max runes, appending "..." when the
// input would otherwise exceed the limit. max must be greater than the length
// of the ellipsis or the function returns s unchanged.
func truncateMessage(s string, max int) string {
	const ellipsis = "..."
	if max <= len(ellipsis) {
		return s
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max-len(ellipsis)]) + ellipsis
}

func renderPolicyIssueListTable(
	w io.Writer, resp apitype.ListPolicyIssuesResponse, closed bool,
) error {
	if len(resp.PolicyIssues) == 0 {
		if closed {
			fmt.Fprintln(w, "No closed policy issues found for this organization.")
			return nil
		}
		fmt.Fprintln(w, "No policy issues found for this organization.")
		return nil
	}

	t := table.NewWriter()
	t.SetOutputMirror(w)
	t.SetStyle(table.StyleLight)
	t.AppendHeader(table.Row{"ID", "STATUS", "POLICY PACK", "POLICY", "ENFORCEMENT", "STACK", "MESSAGE"})

	for _, issue := range resp.PolicyIssues {
		pack := issue.PolicyPack
		if issue.PolicyPackTag != "" {
			pack = fmt.Sprintf("%s@%s", issue.PolicyPack, issue.PolicyPackTag)
		}
		stack := issue.EntityID
		if issue.EntityProject != "" && issue.EntityID != "" {
			stack = fmt.Sprintf("%s/%s", issue.EntityProject, issue.EntityID)
		}
		enforcement := issue.Level
		if enforcement == "" {
			enforcement = "-"
		}
		if stack == "" {
			stack = "-"
		}
		status := string(issue.Status)
		if status == "" {
			status = "-"
		}
		t.AppendRow(table.Row{
			ui.SanitizeLine(issue.ID),
			ui.SanitizeLine(status),
			ui.SanitizeLine(pack),
			ui.SanitizeLine(issue.PolicyName),
			ui.SanitizeLine(enforcement),
			ui.SanitizeLine(stack),
			truncateMessage(ui.SanitizeLine(issue.Message), policyIssueMessageMax),
		})
	}
	t.Render()

	fmt.Fprintf(w, "\nShowing %d of %d policy issue(s)\n", len(resp.PolicyIssues), policyIssueTotal(resp))
	return nil
}

func renderPolicyIssueListJSON(
	w io.Writer, resp apitype.ListPolicyIssuesResponse, _ bool,
) error {
	if resp.PolicyIssues == nil {
		resp.PolicyIssues = []apitype.PolicyIssue{}
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(resp)
}

// policyIssueTotal falls back to the number of returned issues when the server omits rowCount.
func policyIssueTotal(resp apitype.ListPolicyIssuesResponse) int64 {
	if resp.RowCount == nil {
		return int64(len(resp.PolicyIssues))
	}
	return int64(*resp.RowCount)
}
