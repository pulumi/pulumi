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
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	cmdStack "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/stack"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
)

// latestRun is the value of --update and --preview when they're passed without one.
const latestRun = "latest"

// policyEventType is the engine event type code of policy violations.
const policyEventType = "9"

// The statuses of a change request: one being written, one that's approved but not applied, and one whose change was
// made.
const (
	changeRequestDraft   = "draft"
	changeRequestReady   = "ready"
	changeRequestApplied = "applied"
)

// allLevels is the --level value that reads violations of every enforcement level.
const allLevels = "all"

type policyExceptionNewArgs struct {
	policyPack   string
	stacks       []string
	update       string
	preview      string
	policies     []string
	targets      []string
	levels       []string
	file         string
	reason       string
	expiresIn    string
	dryRun       bool
	draft        bool
	yes          bool
	outputFormat outputflag.OutputFlag[policyExceptionNewRenderFunc]
}

// policyExceptionStackResolver resolves a stack name, or the current stack when the name is empty.
type policyExceptionStackResolver func(ctx context.Context, name string) (client.StackIdentifier, error)

// policyExceptionRun is the run of a stack whose violations the command read.
type policyExceptionRun struct {
	Stack string `json:"stack"`
	Kind  string `json:"kind"`
	ID    string `json:"id"`
}

// policyExceptionViolation is a policy violation of a run.
type policyExceptionViolation struct {
	Stack      string `json:"stack"`
	PolicyPack string `json:"policyPack"`
	Policy     string `json:"policy"`
	Level      string `json:"level"`
	Severity   string `json:"severity,omitempty"`
	URN        string `json:"urn"`
	// Exceptions are the exceptions that exempted the violation in the run.
	Exceptions []string `json:"exceptions,omitempty"`
}

// policyExceptionNewResult is what the command outputs. A dry run fills in everything but the ID.
type policyExceptionNewResult struct {
	OrganizationName string                     `json:"organizationName"`
	Runs             []policyExceptionRun       `json:"runs"`
	Violations       []policyExceptionViolation `json:"violations"`
	// Exception is the exception to create. It's empty when there was nothing to exempt.
	Exception cloudapitype.CreatePolicyExceptionRequest `json:"exception,omitzero"`
	// ID is the created exception's ID. It's empty for a dry run, when there was nothing to exempt, or when the
	// exception was requested in a change request.
	ID string `json:"id,omitempty"`
	// ChangeRequestID is the change request that requested the exception, when the organization requires approval.
	ChangeRequestID string `json:"changeRequestId,omitempty"`
	// ChangeRequestStatus is the change request's status after it was submitted; `applied` once the exception exists.
	ChangeRequestStatus string `json:"changeRequestStatus,omitempty"`
	// Updated is set when an active exception or an open change request already covers the request.
	Updated bool `json:"updated,omitempty"`
	// ExpiresAt is when the created exception expires. It's nil when it never expires, or it's still requested.
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	// URL is the console page of the exception, or of the change request that requested it.
	URL    string `json:"url,omitempty"`
	DryRun bool   `json:"dryRun,omitempty"`

	// pack is the Policy Pack that was asked for, to say so when it had no violations.
	pack string
}

// policyExceptionNewRenderFunc writes the result to stdout, and status messages to stderr.
type policyExceptionNewRenderFunc func(stdout, stderr io.Writer, result policyExceptionNewResult) error

func defaultPolicyExceptionNewOutputFormat() outputflag.OutputFlag[policyExceptionNewRenderFunc] {
	return outputflag.OutputFlag[policyExceptionNewRenderFunc]{
		RenderForTerminal: renderPolicyExceptionNewText,
		RenderJSON: func(stdout, _ io.Writer, result policyExceptionNewResult) error {
			return ui.FprintJSON(stdout, result)
		},
	}
}

func newPolicyExceptionNewCmd(ws pkgWorkspace.Context, lm cmdBackend.LoginManager) *cobra.Command {
	var args policyExceptionNewArgs
	args.outputFormat = defaultPolicyExceptionNewOutputFormat()

	cmd := &cobra.Command{
		Use:     "new",
		Aliases: []string{"create"},
		Short:   "[EXPERIMENTAL] Create a policy exception from a run's violations",
		Long: "[EXPERIMENTAL] Create a policy exception from a run's violations.\n" +
			"\n" +
			"Reads the policy violations of the stack's latest run, update or preview, so you don't have to\n" +
			"re-run it or copy URNs. In a terminal, you pick the violations to exempt and enter a reason.\n" +
			"--policy, --target and --level narrow the violations to pick from, and --file reads a whole\n" +
			"exception instead. Only mandatory violations are read unless --level says otherwise.\n" +
			"\n" +
			"The exception belongs to the Policy Pack named as <policy-pack> or <org>/<policy-pack>; the\n" +
			"organization defaults to the stack's. It gets one entry per resource, listing the resource's\n" +
			"selected policies. An active exception that already covers the violations is returned instead\n" +
			"of a new one, and so is an identical open request by the same author.\n" +
			"\n" +
			"When the organization requires approval for policy exceptions, or --draft is passed, the\n" +
			"command creates a change request for the exception instead and submits it, with the reason as\n" +
			"its description. The exception is created once the change request is approved and applied.\n" +
			"With --expires-in, the exception is removed once it expires.\n" +
			"\n" +
			"The command prints a link to the exception, or to its change request. --output json prints the\n" +
			"result, with the exception's ID, to stdout. --dry-run --output json prints the run's violations,\n" +
			"with their URNs, and the exception the command would create, without creating it.\n" +
			"\n" +
			"For scripts and agents, pass --yes (or run without a terminal) to skip the picker: every\n" +
			"violation the run didn't already exempt is included. --reason is then required unless --file\n" +
			"has one, and so is the Policy Pack when the violations are from several. Check first with\n" +
			"--dry-run --output json, edit the JSON if needed, and create it with --file -.",
		Example: "  # Pick from the violations of the current stack's latest run\n" +
			"  pulumi policy exception new aws-security\n\n" +
			"  # Exempt one policy on every resource that violated it, without prompting\n" +
			"  pulumi policy exception new aws-security --policy required-tags --reason \"Shared buckets (LOG-31)\" --yes\n\n" +
			"  # Include advisory violations, from update 12 instead of the latest run\n" +
			"  pulumi policy exception new aws-security --update=12 --level mandatory --level advisory --dry-run\n\n" +
			"  # Preview the exception as JSON, then create it from the edited output\n" +
			"  pulumi policy exception new aws-security -s web/prod --dry-run --output json > exc.json\n" +
			"  pulumi policy exception new aws-security --file exc.json --yes\n\n" +
			"  # Expire it after 30 days; with an approval gate this opens a change request instead\n" +
			"  pulumi policy exception new aws-security -s web/prod --policy s3-no-public-read \\\n" +
			"      --reason \"LOG-31\" --expires-in 30d --yes --output json\n\n" +
			"  # Request the exception in a change request, even if no approval is required\n" +
			"  pulumi policy exception new aws-security --policy required-tags --reason \"LOG-31\" --draft\n\n" +
			"  # See where a run's violations are recorded\n" +
			"  pulumi stack history events latest --event-type 9 --output json",
		RunE: func(cmd *cobra.Command, posArgs []string) error {
			if len(posArgs) > 0 {
				args.policyPack = posArgs[0]
			}
			if args.file != "" && cmd.Flags().Changed("level") {
				return cmdCmd.ConfigurationError{Message: "--file can't be used with --level"}
			}
			args.yes = args.yes || env.SkipConfirmations.Value()
			return runPolicyExceptionNew(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), cmd.InOrStdin(),
				newPolicyExceptionClientFactory(ws, lm), newPolicyExceptionStackResolver(ws, lm), cmdutil.Interactive(), args)
		},
	}

	constrictor.AttachArguments(cmd, &constrictor.Arguments{
		Arguments: []constrictor.Argument{
			{Name: "policy-pack"},
		},
	})
	// --update and --preview can be passed without a value, so the value of `--update 2` is read as an argument.
	validateArgs := cmd.Args
	cmd.Args = func(cmd *cobra.Command, posArgs []string) error {
		for _, a := range posArgs {
			if _, err := strconv.Atoi(a); err == nil && args.update == latestRun {
				return cmdCmd.ConfigurationError{Message: fmt.Sprintf("unexpected argument %q: use --update=%s", a, a)}
			}
			if _, err := uuid.Parse(a); err == nil && args.preview == latestRun {
				return cmdCmd.ConfigurationError{Message: fmt.Sprintf("unexpected argument %q: use --preview=%s", a, a)}
			}
		}
		return validateArgs(cmd, posArgs)
	}

	flags := cmd.Flags()
	flags.StringArrayVarP(&args.stacks, "stack", "s", nil,
		"The stack whose violations to read; may be repeated. Defaults to the current stack")
	flags.StringVar(&args.update, "update", "",
		"Read the violations of an update, as --update=<version> (default: the latest)")
	flags.Lookup("update").NoOptDefVal = latestRun
	flags.StringVar(&args.preview, "preview", "",
		"Read the violations of a preview, as --preview=<id> (default: the latest)")
	flags.Lookup("preview").NoOptDefVal = latestRun
	flags.StringArrayVar(&args.policies, "policy", nil, "Only exempt violations of this policy; may be repeated")
	flags.StringArrayVar(&args.targets, "target", nil, "Only exempt violations on this resource URN; may be repeated")
	flags.StringArrayVar(&args.levels, "level", []string{string(apitype.Mandatory)},
		"Only exempt violations of this enforcement level (mandatory, advisory, remediate or all); may be repeated")
	flags.StringVar(&args.file, "file", "",
		"Read the exception from this JSON or YAML file, or from stdin with -; its policyPack is the default")
	flags.StringVar(&args.reason, "reason", "", "Why it's safe to exempt the violations")
	flags.StringVar(&args.expiresIn, "expires-in", "",
		"Expire the exception this long after it's created, in days (7d) or hours (12h); by default it never expires")
	flags.BoolVar(&args.dryRun, "dry-run", false, "Show the violations and the exception, without creating it")
	flags.BoolVar(&args.draft, "draft", false,
		"Request the exception in a change request, even if the organization doesn't require approval")
	flags.BoolVarP(&args.yes, "yes", "y", false, "Skip prompts and confirmation")
	outputflag.VarP(flags, &args.outputFormat)

	return cmd
}

func newPolicyExceptionStackResolver(ws pkgWorkspace.Context, lm cmdBackend.LoginManager) policyExceptionStackResolver {
	return func(ctx context.Context, name string) (client.StackIdentifier, error) {
		_, id, err := cmdStack.RequireCloudStack(ctx, cmdutil.Diag(), ws, lm, name)
		return id, err
	}
}

func runPolicyExceptionNew(
	ctx context.Context, stdout, stderr io.Writer, stdin io.Reader,
	factory policyExceptionClientFactory, resolveStack policyExceptionStackResolver,
	interactive bool, args policyExceptionNewArgs,
) error {
	interactive = interactive && !args.yes && !args.dryRun
	opts := display.Options{Color: cmdutil.GetGlobalColorization()}
	org, pack, err := parsePolicyPackArg(args.policyPack)
	if err != nil {
		return err
	}
	if args.update != "" && args.preview != "" {
		return cmdCmd.ConfigurationError{Message: "--update and --preview can't be used together"}
	}
	for i, l := range args.levels {
		args.levels[i] = strings.ToLower(l)
		if !slices.Contains([]string{"mandatory", "advisory", "remediate", allLevels}, args.levels[i]) {
			return cmdCmd.ConfigurationError{Message: fmt.Sprintf(
				"invalid --level %q: expected mandatory, advisory, remediate or all", l)}
		}
	}
	if slices.Contains(args.levels, allLevels) {
		args.levels = nil
	}
	expiresIn, err := parsePolicyExceptionExpiresIn(args.expiresIn)
	if err != nil {
		return err
	}
	render := func(result policyExceptionNewResult) error {
		return args.outputFormat.Get()(stdout, stderr, result)
	}

	result := policyExceptionNewResult{Runs: []policyExceptionRun{}, Violations: []policyExceptionViolation{}}
	var c policyExceptionClients
	if args.file != "" {
		if len(args.stacks) > 0 || args.update != "" || args.preview != "" ||
			len(args.policies) > 0 || len(args.targets) > 0 {
			return cmdCmd.ConfigurationError{
				Message: "--file can't be used with --stack, --update, --preview, --policy or --target",
			}
		}
		if result.Exception, err = readPolicyExceptionFile(stdin, args.file); err != nil {
			return err
		}
		filePack := result.Exception.PolicyPack
		if pack != "" && filePack != "" && pack != filePack {
			return cmdCmd.ConfigurationError{
				Message: fmt.Sprintf("the file's exception is for Policy Pack %q, not %q", filePack, pack),
			}
		}
		if pack = cmp.Or(pack, filePack); pack == "" {
			return cmdCmd.ConfigurationError{Message: "a Policy Pack is required with --file"}
		}
		if c, org, err = factory(ctx, org); err != nil {
			return err
		}
	} else {
		names := args.stacks
		if len(names) == 0 {
			names = []string{""}
		}
		var stacks []client.StackIdentifier
		for _, name := range names {
			stack, err := resolveStack(ctx, name)
			if err != nil {
				return err
			}
			stacks = append(stacks, stack)
		}
		if c, org, err = factory(ctx, cmp.Or(org, stacks[0].Owner)); err != nil {
			return err
		}
		for _, stack := range stacks {
			if stack.Owner != org {
				return cmdCmd.ConfigurationError{
					Message: fmt.Sprintf("stack %s isn't in organization %s, where the exception is created", stack, org),
				}
			}
		}
		// Fail before reading the run and prompting when the organization can't have exceptions.
		if _, err := c.ListPolicyExceptions(ctx, org, client.ListPolicyExceptionsOptions{}); err != nil {
			return policyExceptionsError(err, org)
		}
		unmatched, err := readPolicyExceptionViolations(ctx, c, stacks, pack, args, &result)
		if err != nil {
			return err
		}
		if len(result.Violations) == 0 && len(unmatched) > 0 {
			return cmdCmd.ConfigurationError{
				Message: "no violations match the Policy Pack, --policy or --target; the run has violations of " +
					ui.SanitizeLine(strings.Join(unmatched, ", ")),
			}
		}
		if len(result.Violations) == 0 {
			result.OrganizationName, result.pack = org, pack
			return render(result)
		}
		if pack, err = choosePolicyExceptionPack(pack, result.Violations, interactive, args.dryRun, opts); err != nil {
			return err
		}
		if pack != "" {
			result.Violations = slices.DeleteFunc(result.Violations, func(v policyExceptionViolation) bool {
				return v.PolicyPack != pack
			})
		}
		if interactive {
			result.Violations, err = pickPolicyExceptionViolations(
				result.Violations, len(stacks) > 1, cmdCmd.WriterWidth(stdout), opts)
			if err != nil {
				return err
			}
		}
		if pack != "" {
			exempt := result.Violations
			if !interactive {
				// Without the picker, take what it would select: violations that an exception doesn't exempt already.
				exempt = slices.DeleteFunc(slices.Clone(exempt), func(v policyExceptionViolation) bool {
					return len(v.Exceptions) > 0
				})
			}
			result.Exception.Match = groupPolicyExceptionMatch(exempt)
		}
		if pack != "" && len(result.Exception.Match) == 0 && !args.dryRun {
			result.OrganizationName = org
			return render(result)
		}
	}
	result.OrganizationName = org
	result.Exception.PolicyPack = pack
	result.Exception.Reason = cmp.Or(args.reason, result.Exception.Reason)
	if expiresIn > 0 {
		result.Exception.ExpiresInSeconds = new(int64(expiresIn / time.Second))
	}

	if args.dryRun {
		result.DryRun = true
		return render(result)
	}

	if result.Exception.Reason == "" {
		if !interactive {
			return cmdCmd.ConfigurationError{Message: "--reason is required when not running interactively"}
		}
		reason, err := ui.PromptForValue(false, "Reason for the exception", "", false, func(v string) error {
			if v == "" {
				return errors.New("a reason is required")
			}
			return nil
		}, opts)
		if err != nil {
			return backenderr.CancelledError{Operation: "creating the policy exception"}
		}
		result.Exception.Reason = reason
	}

	if interactive {
		fmt.Fprintln(stderr, "\nPolicy Pack exceptions configuration:")
		if err := fprintPolicyExceptionConfig(stderr, policyExceptionConfig(result.Exception)); err != nil {
			return err
		}
		fprintPolicyExceptionExpiry(stderr, result)
		answer, err := ui.PromptUserErr("Create this policy exception?", []string{"yes", "no"}, "yes", opts.Color)
		if err != nil || answer != "yes" {
			return backenderr.CancelledError{Operation: "creating the policy exception"}
		}
	}

	if err := createPolicyException(ctx, c, org, args.draft, &result); err != nil {
		return policyExceptionsError(err, org)
	}
	return render(result)
}

// alreadyExceptedPattern finds the exception named by the 409 that creating or requesting a covered exception returns.
var alreadyExceptedPattern = regexp.MustCompile(`already excepted by (EXC-[0-9]+)`)

// coveredBy returns the active exception that err says covers the request, if it's that 409.
func coveredBy(err error) (string, bool) {
	apiErr, ok := errors.AsType[*apitype.ErrorResponse](err)
	if !ok || apiErr.Code != http.StatusConflict {
		return "", false
	}
	m := alreadyExceptedPattern.FindStringSubmatch(apiErr.Message)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// createPolicyException creates the result's exception, or requests it in a change request with --draft or when the
// organization requires approval.
func createPolicyException(
	ctx context.Context, c policyExceptionClients, org string, draft bool, result *policyExceptionNewResult,
) error {
	covered := func(id string) error {
		result.ID, result.Updated = id, true
		result.URL = policyExceptionConsoleURL(c.URL(), org, result.Exception.Match, id)
		return nil
	}
	if !draft {
		created, err := c.CreatePolicyException(ctx, org, result.Exception)
		if err == nil {
			result.ID, result.ExpiresAt = created.ID, created.ExpiresAt
			result.URL = policyExceptionConsoleURL(c.URL(), org, result.Exception.Match, created.ID)
			return nil
		}
		if id, ok := coveredBy(err); ok {
			return covered(id)
		}
		// An organization without the feature also returns a 409, which the message tells apart.
		apiErr, ok := errors.AsType[*apitype.ErrorResponse](err)
		if !ok || apiErr.Code != http.StatusConflict || !strings.Contains(apiErr.Message, "requires approval") {
			return err
		}
	}

	created, err := c.CreatePolicyExceptionDraft(ctx, org, result.Exception)
	if id, ok := coveredBy(err); ok {
		return covered(id)
	}
	if err != nil {
		return err
	}
	id := created.ChangeRequestID
	result.ChangeRequestID = id
	result.URL = policyExceptionConsoleURL(c.URL(), org, result.Exception.Match, id)
	// The same request from the same author returns their open change request, which may be submitted already.
	cr, err := c.changeRequests.GetChangeRequest(ctx, org, id)
	if err != nil {
		return fmt.Errorf("getting change request %s: %w", id, err)
	}
	if cr.Status != changeRequestDraft {
		result.ChangeRequestStatus, result.Updated = cr.Status, true
		return nil
	}
	// A change request's description is limited to 1000 characters, half of a reason's.
	reason := []rune(result.Exception.Reason)
	description := string(reason[:min(len(reason), 1000)])
	if err := c.changeRequests.SubmitChangeRequest(ctx, org, id, &description); err != nil {
		return fmt.Errorf("submitting change request %s: %w", id, err)
	}
	if cr, err = c.changeRequests.GetChangeRequest(ctx, org, id); err != nil {
		return fmt.Errorf("getting change request %s: %w", id, err)
	}
	result.ChangeRequestStatus = cr.Status
	return nil
}

// policyExceptionConsoleURL links to an exception or the change request that requested it, by its ID, on the page of
// its first target's stack.
func policyExceptionConsoleURL(cloudURL, org string, match []apitype.PolicyExceptionMatch, id string) string {
	if len(match) == 0 || len(match[0].Targets) == 0 {
		return ""
	}
	urn := resource.URN(match[0].Targets[0])
	u := client.CloudConsoleURL(cloudURL, org, urn.Project().String(), urn.Stack().String())
	if u == "" {
		return ""
	}
	return u + "?exception=" + url.QueryEscape(id)
}

// parsePolicyPackArg splits `[<org>/]<policy-pack>`. The org is empty when the argument doesn't name one.
func parsePolicyPackArg(s string) (string, string, error) {
	org, pack, found := strings.Cut(s, "/")
	if !found {
		return "", s, nil
	}
	if org == "" || pack == "" || strings.Contains(pack, "/") {
		return "", "", cmdCmd.ConfigurationError{
			Message: fmt.Sprintf("invalid Policy Pack %q: expected [<org>/]<policy-pack>", s),
		}
	}
	return org, pack, nil
}

// readPolicyExceptionFile reads `{reason, match}`, or a version 2 config file with one exception, as JSON or YAML.
// The policyPack and expiresInSeconds of a create request, or of `--dry-run --output json`, are read too.
func readPolicyExceptionFile(stdin io.Reader, file string) (cloudapitype.CreatePolicyExceptionRequest, error) {
	var data []byte
	var err error
	if file == "-" {
		data, err = io.ReadAll(stdin)
	} else {
		data, err = os.ReadFile(file)
	}
	if err != nil {
		return cloudapitype.CreatePolicyExceptionRequest{}, fmt.Errorf("reading the exception: %w", err)
	}

	var doc struct {
		apitype.PolicyException `yaml:",inline"`
		PolicyPack              string                             `yaml:"policyPack"`
		ExpiresInSeconds        *int64                             `yaml:"expiresInSeconds"`
		Exceptions              map[string]apitype.PolicyException `yaml:"exceptions"`
		// Exception is where `--dry-run --output json` puts it.
		Exception struct {
			apitype.PolicyException `yaml:",inline"`
			PolicyPack              string `yaml:"policyPack"`
			ExpiresInSeconds        *int64 `yaml:"expiresInSeconds"`
		} `yaml:"exception"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return cloudapitype.CreatePolicyExceptionRequest{}, cmdCmd.ConfigurationError{
			Message: fmt.Sprintf("invalid exception: %v", err),
		}
	}
	if len(doc.Exceptions) > 1 {
		return cloudapitype.CreatePolicyExceptionRequest{}, cmdCmd.ConfigurationError{
			Message: "the file has more than one exception",
		}
	}
	e, pack, expiresIn := doc.PolicyException, doc.PolicyPack, doc.ExpiresInSeconds
	if len(doc.Exception.Match) > 0 {
		e, pack, expiresIn = doc.Exception.PolicyException, doc.Exception.PolicyPack, doc.Exception.ExpiresInSeconds
	}
	for _, v := range doc.Exceptions {
		e = v
	}
	if len(e.Match) == 0 {
		return cloudapitype.CreatePolicyExceptionRequest{}, cmdCmd.ConfigurationError{
			Message: "the exception has no match entries",
		}
	}
	for i, m := range e.Match {
		if len(m.Policies) == 0 || len(m.Targets) == 0 || slices.Contains(m.Policies, "") {
			return cloudapitype.CreatePolicyExceptionRequest{}, cmdCmd.ConfigurationError{
				Message: fmt.Sprintf("match entry %d needs at least one policy and one target", i+1),
			}
		}
		for _, t := range m.Targets {
			if _, err := resource.ParseURN(t); err != nil {
				return cloudapitype.CreatePolicyExceptionRequest{}, cmdCmd.ConfigurationError{
					Message: fmt.Sprintf("match entry %d: invalid target %q: %v", i+1, t, err),
				}
			}
		}
	}
	return cloudapitype.CreatePolicyExceptionRequest{
		PolicyPack: pack, Match: e.Match, Reason: e.Reason, ExpiresInSeconds: expiresIn,
	}, nil
}

// policyExceptionRunOf picks the run whose violations to read: the one --update or --preview names, or the stack's
// latest. The latest previews are those since the latest update, so a preview, if there is one, is the newer run.
func policyExceptionRunOf(
	ctx context.Context, c policyExceptionClient, stack client.StackIdentifier, args policyExceptionNewArgs,
) (client.UpdateIdentifier, error) {
	run := client.UpdateIdentifier{StackIdentifier: stack, UpdateKind: apitype.UpdateUpdate}
	switch {
	case args.preview != "" && args.preview != latestRun:
		run.UpdateKind, run.UpdateID = apitype.PreviewUpdate, args.preview
		return run, nil
	case args.update != "" && args.update != latestRun:
		run.UpdateID = args.update
		return run, nil
	}

	if args.update == "" {
		previews, err := c.GetLatestStackPreviews(ctx, stack)
		if err != nil {
			return run, fmt.Errorf("getting the latest preview of %s: %w", stack, err)
		}
		if len(previews) > 0 {
			run.UpdateKind, run.UpdateID = apitype.PreviewUpdate, previews[0].UpdateID
			return run, nil
		}
		if args.preview != "" {
			return run, fmt.Errorf("%s has no previews since its latest update", stack)
		}
	}
	updates, err := c.GetStackUpdates(ctx, stack, 1, 1)
	if err != nil {
		return run, fmt.Errorf("getting the latest update of %s: %w", stack, err)
	}
	if len(updates) == 0 {
		return run, fmt.Errorf("%s has no updates or previews; run `pulumi preview` first", stack)
	}
	run.UpdateID = strconv.Itoa(updates[0].Version)
	return run, nil
}

// readPolicyExceptionViolations reads the violations of each stack's run that pass the Policy Pack, --policy, --target
// and --level filters. Mandatory violations come first. It also returns the `<pack>/<policy>` of the violations that
// only the Policy Pack, --policy or --target filtered out, to tell a typo from a run without violations.
func readPolicyExceptionViolations(
	ctx context.Context, c policyExceptionClient, stacks []client.StackIdentifier,
	pack string, args policyExceptionNewArgs, result *policyExceptionNewResult,
) ([]string, error) {
	var unmatched []string
	seen := map[[4]string]bool{}
	for _, stack := range stacks {
		run, err := policyExceptionRunOf(ctx, c, stack, args)
		if err != nil {
			return nil, err
		}
		result.Runs = append(result.Runs, policyExceptionRun{
			Stack: stack.String(), Kind: string(run.UpdateKind), ID: run.UpdateID,
		})

		eventOpts := client.GetUpdateEngineEventsOptions{EventTypes: []string{policyEventType}}
		for {
			resp, err := c.GetUpdateEngineEvents(ctx, run, eventOpts)
			if err != nil {
				return nil, fmt.Errorf("reading the policy events of %s %s %s: %w", stack, run.UpdateKind, run.UpdateID, err)
			}
			for _, ev := range resp.Events {
				p := ev.PolicyEvent
				if p == nil || p.ResourceURN == "" ||
					(len(args.levels) > 0 && !slices.Contains(args.levels, p.EnforcementLevel)) {
					continue
				}
				if (pack != "" && p.PolicyPackName != pack) ||
					(len(args.policies) > 0 && !slices.Contains(args.policies, p.PolicyName)) ||
					(len(args.targets) > 0 && !slices.Contains(args.targets, p.ResourceURN)) {
					if name := p.PolicyPackName + "/" + p.PolicyName; !slices.Contains(unmatched, name) {
						unmatched = append(unmatched, name)
					}
					continue
				}
				v := policyExceptionViolation{
					Stack:      stack.String(),
					PolicyPack: p.PolicyPackName,
					Policy:     p.PolicyName,
					Level:      p.EnforcementLevel,
					Severity:   p.Severity,
					URN:        p.ResourceURN,
				}
				for _, e := range p.Exceptions {
					v.Exceptions = append(v.Exceptions, e.ID)
				}
				if key := [4]string{v.Stack, v.PolicyPack, v.Policy, v.URN}; !seen[key] {
					seen[key] = true
					result.Violations = append(result.Violations, v)
				}
			}
			if resp.ContinuationToken == nil || len(resp.Events) == 0 {
				break
			}
			eventOpts.ContinuationToken = resp.ContinuationToken
		}
	}

	rank := func(v policyExceptionViolation) int {
		if v.Level == string(apitype.Mandatory) {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(result.Violations, func(a, b policyExceptionViolation) int {
		return cmp.Compare(rank(a), rank(b))
	})
	return unmatched, nil
}

// groupPolicyExceptionMatch makes one match entry per resource, listing its policies in the order they were seen.
func groupPolicyExceptionMatch(violations []policyExceptionViolation) []apitype.PolicyExceptionMatch {
	var match []apitype.PolicyExceptionMatch
	index := map[string]int{}
	for _, v := range violations {
		i, ok := index[v.URN]
		if !ok {
			i = len(match)
			index[v.URN] = i
			match = append(match, apitype.PolicyExceptionMatch{Targets: []string{v.URN}})
		}
		if !slices.Contains(match[i].Policies, v.Policy) {
			match[i].Policies = append(match[i].Policies, v.Policy)
		}
	}
	return match
}

// policyExceptionViolationTags tags a violation the way the engine's display does: `[mandatory] [severity: high]`,
// and `[exempted: EXC-1]` when an exception exempted it in the run.
func policyExceptionViolationTags(v policyExceptionViolation, color colors.Colorization) string {
	c, tag := colors.SpecWarning, "["+ui.SanitizeLine(v.Level)+"]"
	if v.Level == string(apitype.Mandatory) {
		c = colors.SpecError
	}
	if len(v.Exceptions) > 0 {
		c, tag = colors.BrightBlack, "[exempted: "+ui.SanitizeLine(strings.Join(v.Exceptions, ", "))+"] "+tag
	}
	if v.Severity != "" {
		tag += " [severity: " + ui.SanitizeLine(v.Severity) + "]"
	}
	return color.Colorize(c + tag + colors.Reset)
}

// pickPolicyExceptionViolations lets the user select the violations to exempt, with the unexempted mandatory ones
// selected.
func pickPolicyExceptionViolations(
	violations []policyExceptionViolation, withStack bool, width int, opts display.Options,
) ([]policyExceptionViolation, error) {
	labels := policyExceptionPickerLabels(violations, withStack, width, opts.Color)
	var preselected []string
	byLabel := map[string]policyExceptionViolation{}
	for i, v := range violations {
		byLabel[labels[i]] = v
		if v.Level == string(apitype.Mandatory) && len(v.Exceptions) == 0 {
			preselected = append(preselected, labels[i])
		}
	}
	picked := ui.PromptUserMulti("Violations to exempt", labels, preselected, opts.Color)
	if len(picked) == 0 {
		return nil, backenderr.CancelledError{Operation: "creating the policy exception"}
	}
	var selected []policyExceptionViolation
	for _, l := range picked {
		selected = append(selected, byLabel[l])
	}
	return selected, nil
}

// policyExceptionPickerLabels makes a picker row for each violation: its tags, policy and resource, cut to the
// terminal's width. Rows that would be the same are numbered, since the picker tells them apart by their text.
func policyExceptionPickerLabels(
	violations []policyExceptionViolation, withStack bool, width int, color colors.Colorization,
) []string {
	labels := make([]string, len(violations))
	seen := map[string]bool{}
	for i, v := range violations {
		resourceText := v.URN
		if urn := resource.URN(v.URN); urn.IsValid() {
			resourceText = urn.Type().DisplayName() + ": " + urn.Name()
		}
		text := ui.SanitizeLine(fmt.Sprintf("%s  (%s)", v.Policy, resourceText))
		if withStack {
			text = ui.SanitizeLine(v.Stack) + ": " + text
		}
		// Rows that wrap break survey's redraw. Leave room for the tags, survey's "> [x]  " and a gap.
		room := width - cmdutil.MeasureText(policyExceptionViolationTags(v, colors.Never)) - 10
		for n := 1; ; n++ {
			suffix := ""
			if n > 1 {
				suffix = fmt.Sprintf(" (%d)", n)
			}
			label := text
			if r, fit := []rune(text), room-len(suffix); room > 0 && len(r) > fit {
				label = string(r[:max(fit-1, 0)]) + "…"
			}
			label = policyExceptionViolationTags(v, color) + "  " + label + suffix
			if !seen[label] {
				seen[label], labels[i] = true, label
				break
			}
		}
	}
	return labels
}

// choosePolicyExceptionPack returns the named Policy Pack, the violations' only one, or one the user picks.
func choosePolicyExceptionPack(
	pack string, violations []policyExceptionViolation, interactive, dryRun bool, opts display.Options,
) (string, error) {
	if pack != "" {
		return pack, nil
	}
	var packs []string
	for _, v := range violations {
		if !slices.Contains(packs, v.PolicyPack) {
			packs = append(packs, v.PolicyPack)
		}
	}
	switch {
	case len(packs) == 1:
		return packs[0], nil
	case dryRun:
		return "", nil
	case !interactive:
		return "", cmdCmd.ConfigurationError{Message: fmt.Sprintf(
			"the violations are from several Policy Packs (%s); name one as the first argument",
			ui.SanitizeLine(strings.Join(packs, ", ")))}
	}
	labels := make([]string, len(packs))
	for i, p := range packs {
		labels[i] = ui.SanitizeLine(p)
	}
	label, err := ui.PromptUserErr("An exception belongs to one Policy Pack. Which one?", labels, labels[0], opts.Color)
	if err != nil {
		return "", backenderr.CancelledError{Operation: "creating the policy exception"}
	}
	return packs[slices.Index(labels, label)], nil
}

func renderPolicyExceptionNewText(stdout, stderr io.Writer, r policyExceptionNewResult) error {
	if len(r.Exception.Match) == 0 && (len(r.Violations) == 0 || !r.DryRun) {
		if r.pack != "" {
			fmt.Fprintf(stderr, "No violations of Policy Pack %q to exempt.\n", r.pack)
		} else {
			fmt.Fprintln(stderr, "No violations to exempt.")
		}
		return nil
	}
	if !r.DryRun {
		link := ""
		if r.URL != "" {
			link = ": " + ui.SanitizeLine(r.URL)
		}
		switch {
		case r.ID != "" && r.Updated:
			fmt.Fprintf(stderr, "Policy exception %s already covers these violations%s\n", ui.SanitizeLine(r.ID), link)
		case r.ID != "":
			fmt.Fprintf(stderr, "Created policy exception %s%s\n", ui.SanitizeLine(r.ID), link)
		case r.Updated:
			fmt.Fprintf(stderr, "Policy exception request %s already covers these violations%s\n",
				ui.SanitizeLine(r.ChangeRequestID), link)
		default:
			fmt.Fprintf(stderr, "Requested policy exception%s\n", link)
		}
		switch {
		case r.ID != "":
		case r.ChangeRequestStatus == changeRequestApplied:
			fmt.Fprintln(stderr, "Policy exception created.")
		case r.ChangeRequestStatus == changeRequestReady:
			fmt.Fprintln(stderr, "The request is approved and pending to be applied.")
		default:
			fmt.Fprintln(stderr, "Exception will be applied after the request is approved.")
		}
		// A covered exception has its own expiry, which may differ from the one requested.
		if r.ID == "" || !r.Updated {
			fprintPolicyExceptionExpiry(stderr, r)
		}
		return nil
	}

	for _, run := range r.Runs {
		fmt.Fprintf(stdout, "%s: %s %s\n", ui.SanitizeLine(run.Stack), ui.SanitizeLine(run.Kind), ui.SanitizeLine(run.ID))
	}
	if len(r.Violations) > 0 {
		fmt.Fprintln(stdout, "\nViolations to exempt:")
		color := cmdutil.GetGlobalColorization()
		t := table.NewWriter()
		t.SetOutputMirror(stdout)
		t.SetStyle(table.StyleLight)
		header := table.Row{"LEVEL", "POLICY PACK", "POLICY", "URN"}
		if len(r.Runs) > 1 {
			header = append(table.Row{"STACK"}, header...)
		}
		t.AppendHeader(header)
		for _, v := range r.Violations {
			row := table.Row{
				policyExceptionViolationTags(v, color), ui.SanitizeLine(v.PolicyPack), ui.SanitizeLine(v.Policy),
				ui.SanitizeLine(v.URN),
			}
			if len(r.Runs) > 1 {
				row = append(table.Row{ui.SanitizeLine(v.Stack)}, row...)
			}
			t.AppendRow(row)
		}
		t.Render()
	}
	if r.Exception.PolicyPack == "" {
		fmt.Fprintln(stdout, "\nThe violations are from several Policy Packs; name one to see its exception.")
		return nil
	}
	if len(r.Exception.Match) == 0 {
		fmt.Fprintln(stdout, "\nThe violations are exempted already.")
		return nil
	}
	fmt.Fprintln(stdout, "\nPolicy Pack exceptions configuration:")
	if err := fprintPolicyExceptionConfig(stdout, policyExceptionConfig(r.Exception)); err != nil {
		return err
	}
	fprintPolicyExceptionExpiry(stdout, r)
	return nil
}

// policyExceptionConfig is the exception as it's written in a Policy Pack's configuration.
func policyExceptionConfig(r cloudapitype.CreatePolicyExceptionRequest) apitype.PolicyException {
	return apitype.PolicyException{Reason: r.Reason, Match: r.Match}
}

// fprintPolicyExceptionExpiry prints when a created exception expires, or how long after it's created it will.
func fprintPolicyExceptionExpiry(w io.Writer, r policyExceptionNewResult) {
	if r.ExpiresAt != nil {
		fmt.Fprintf(w, "Expires: %s\n", r.ExpiresAt.UTC().Format(time.RFC3339))
		return
	}
	if r.Exception.ExpiresInSeconds == nil {
		return
	}
	fmt.Fprintf(w, "Expires: %s after it's created\n", policyExceptionExpiresIn(*r.Exception.ExpiresInSeconds))
}

// policyExceptionExpiresIn says how long after it's created an exception expires, in the largest unit that's exact:
// days, hours, minutes or seconds. The CLI only requests days or hours, but other clients may request any number of
// seconds.
func policyExceptionExpiresIn(seconds int64) string {
	n, unit := seconds, "second"
	for _, u := range []struct {
		seconds int64
		name    string
	}{{24 * 3600, "day"}, {3600, "hour"}, {60, "minute"}} {
		if seconds%u.seconds == 0 {
			n, unit = seconds/u.seconds, u.name
			break
		}
	}
	if n != 1 {
		unit += "s"
	}
	return fmt.Sprintf("%d %s", n, unit)
}

// policyExceptionMaxExpiry is the longest expiry that Pulumi Cloud accepts.
const policyExceptionMaxExpiry = 3650 * 24 * time.Hour

// parsePolicyExceptionExpiresIn reads days, like 7d, or hours, like 12h. Pulumi Cloud takes whole hours only.
func parsePolicyExceptionExpiresIn(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	unit := map[string]time.Duration{"d": 24 * time.Hour, "h": time.Hour}[strings.ToLower(s[len(s)-1:])]
	n, err := strconv.Atoi(s[:len(s)-1])
	switch {
	case unit == 0 || err != nil:
		return 0, cmdCmd.ConfigurationError{
			Message: fmt.Sprintf("invalid --expires-in %q: use days, like 7d, or hours, like 12h", s),
		}
	case n <= 0:
		return 0, cmdCmd.ConfigurationError{Message: "--expires-in must be at least 1h"}
	// Compare before multiplying: a large n overflows the duration.
	case n > int(policyExceptionMaxExpiry/unit):
		return 0, cmdCmd.ConfigurationError{Message: fmt.Sprintf(
			"--expires-in %s is too long; the maximum is %dd", s, policyExceptionMaxExpiry/(24*time.Hour))}
	}
	return time.Duration(n) * unit, nil
}
