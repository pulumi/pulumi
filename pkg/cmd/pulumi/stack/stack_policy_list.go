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

package stack

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"

	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	resourceanalyzer "github.com/pulumi/pulumi/pkg/v3/resource/analyzer"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
)

type stackPolicyListClient interface {
	GetStackPolicyGroups(
		ctx context.Context, stackID client.StackIdentifier,
	) (apitype.ListPolicyGroupsResponse, error)
	GetStackPolicyPacks(
		ctx context.Context, stackID client.StackIdentifier, mode apitype.PolicyGroupMode,
	) (apitype.GetStackPolicyPacksResponse, error)
	GetPolicyPack(
		ctx context.Context, orgName, policyPackName, versionTag string,
	) (apitype.GetPolicyPackResponse, error)
}

type stackPolicyListRender func(w io.Writer, result stackPolicyListResult) error

// stackPolicyListResult is the --output json shape of `pulumi stack policy ls`.
type stackPolicyListResult struct {
	Stack        string                                        `json:"stack"`
	PolicyGroups []apitype.PolicyGroupSummary                  `json:"policyGroups"`
	PolicyPacks  map[apitype.PolicyGroupMode][]stackPolicyPack `json:"policyPacks"`
}

type stackPolicyPack struct {
	apitype.RequiredPolicy
	// EnforcementLevels counts the pack's policies at each level. It's nil if they couldn't be read.
	EnforcementLevels *resourceanalyzer.EnforcementLevelCounts `json:"enforcementLevels,omitempty"`
}

// stackPolicyModes are the modes whose packs are listed, in display order.
var stackPolicyModes = []apitype.PolicyGroupMode{
	apitype.PolicyGroupModePreventative,
	apitype.PolicyGroupModeAudit,
}

type stackPolicyListArgs struct {
	stack  string
	output outputflag.OutputFlag[stackPolicyListRender]
}

func newStackPolicyListCmd(ws pkgWorkspace.Context, lm cmdBackend.LoginManager) *cobra.Command {
	args := stackPolicyListArgs{output: defaultStackPolicyListOutput()}

	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "[EXPERIMENTAL] List the Policy Groups and Policy Packs that apply to a stack",
		Long: "[EXPERIMENTAL] List the Policy Groups and Policy Packs that apply to a stack.\n" +
			"\n" +
			"Lists the Policy Groups the stack is a member of and the Policy Packs\n" +
			"those groups enable for it. Each pack is listed with the mode of the\n" +
			"groups that enable it: preventative packs run during\n" +
			"`pulumi preview` and `pulumi up`; audit packs report policy issues\n" +
			"without blocking deployments.\n" +
			"\n" +
			"Each pack is also listed with the number of its policies at each\n" +
			"enforcement level, after its configuration is applied. Only mandatory\n" +
			"and remediate policies can block a deployment.\n" +
			"\n" +
			"Requires the Pulumi Cloud backend.",
		Example: "  # List the policies that apply to the current stack\n" +
			"  pulumi stack policy ls\n\n" +
			"  # List the policies that apply to another stack as JSON\n" +
			"  pulumi stack policy ls --stack acme/web/prod --output json",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			c, stackID, err := RequireCloudStack(ctx, cmdutil.Diag(), ws, lm, args.stack)
			if err != nil {
				return err
			}
			return runStackPolicyList(ctx, cmd.OutOrStdout(), cmd.ErrOrStderr(), c, stackID, args)
		},
	}

	constrictor.AttachArguments(cmd, constrictor.NoArgs)

	cmd.Flags().StringVarP(&args.stack, "stack", "s", "",
		"The name of the stack to operate on. Defaults to the current stack")
	outputflag.Var(cmd.Flags(), &args.output)

	return cmd
}

func defaultStackPolicyListOutput() outputflag.OutputFlag[stackPolicyListRender] {
	return outputflag.OutputFlag[stackPolicyListRender]{
		RenderForTerminal: renderStackPolicyListTable,
		RenderJSON:        renderStackPolicyListJSON,
	}
}

func runStackPolicyList(
	ctx context.Context, w, errW io.Writer,
	c stackPolicyListClient, stackID client.StackIdentifier, args stackPolicyListArgs,
) error {
	var groups apitype.ListPolicyGroupsResponse
	packs := make([]apitype.GetStackPolicyPacksResponse, len(stackPolicyModes))

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		var err error
		groups, err = c.GetStackPolicyGroups(gctx, stackID)
		return err
	})
	for i, mode := range stackPolicyModes {
		g.Go(func() error {
			var err error
			packs[i], err = c.GetStackPolicyPacks(gctx, stackID, mode)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}

	result := stackPolicyListResult{
		Stack:        stackID.String(),
		PolicyGroups: groups.PolicyGroups,
		PolicyPacks:  map[apitype.PolicyGroupMode][]stackPolicyPack{},
	}
	if result.PolicyGroups == nil {
		result.PolicyGroups = []apitype.PolicyGroupSummary{}
	}

	for i, mode := range stackPolicyModes {
		result.PolicyPacks[mode] = withEnforcementLevels(ctx, errW, c, stackID.Owner, packs[i].RequiredPolicies)
	}

	return args.output.Get()(w, result)
}

// withEnforcementLevels adds each pack's enforcement levels. If they can't be read it warns, since the rest of the list
// is still worth showing.
func withEnforcementLevels(
	ctx context.Context, errW io.Writer, c stackPolicyListClient, org string, packs []apitype.RequiredPolicy,
) []stackPolicyPack {
	result := make([]stackPolicyPack, len(packs))
	errs := make([]error, len(packs))
	var g errgroup.Group
	g.SetLimit(8)
	for i, pack := range packs {
		result[i].RequiredPolicy = pack
		g.Go(func() error {
			version := pack.VersionTag
			if version == "" {
				version = strconv.Itoa(pack.Version)
			}
			details, err := c.GetPolicyPack(ctx, org, pack.Name, version)
			if err != nil {
				errs[i] = err
				return nil
			}
			levels, err := resourceanalyzer.EffectiveEnforcementLevels(details.Policies, pack.Config)
			if err != nil {
				errs[i] = err
				return nil
			}
			result[i].EnforcementLevels = new(resourceanalyzer.CountEnforcementLevels(levels))
			return nil
		})
	}
	contract.IgnoreError(g.Wait())
	for i, err := range errs {
		if err != nil {
			fmt.Fprintf(errW, "warning: couldn't read the enforcement levels of Policy Pack %s: %v\n",
				ui.SanitizeLine(packs[i].Name), err)
		}
	}
	return result
}

func renderStackPolicyListJSON(w io.Writer, result stackPolicyListResult) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(result)
}

func renderStackPolicyListTable(w io.Writer, result stackPolicyListResult) error {
	if len(result.PolicyGroups) == 0 {
		fmt.Fprintf(w, "No Policy Groups apply to stack %s.\n", result.Stack)
	} else {
		rows := make([]cmdutil.TableRow, 0, len(result.PolicyGroups))
		for _, g := range result.PolicyGroups {
			isDefault := "N"
			if g.IsOrgDefault {
				isDefault = "Y"
			}
			rows = append(rows, cmdutil.TableRow{Columns: []string{g.Name, string(g.Mode), isDefault}})
		}
		ui.FprintTable(w, cmdutil.Table{
			Headers: []string{"POLICY GROUP", "MODE", "DEFAULT"},
			Rows:    rows,
		}, nil)
	}

	fmt.Fprintln(w)

	var rows []cmdutil.TableRow
	for _, mode := range stackPolicyModes {
		for _, p := range result.PolicyPacks[mode] {
			version := p.VersionTag
			if version == "" {
				version = fmt.Sprintf("v%d", p.Version)
			}
			levels := "-"
			if p.EnforcementLevels != nil {
				levels = p.EnforcementLevels.String()
			}
			rows = append(rows, cmdutil.TableRow{Columns: []string{p.Name, version, string(mode), levels}})
		}
	}
	if len(rows) == 0 {
		fmt.Fprintf(w, "No Policy Packs apply to stack %s.\n", result.Stack)
		return nil
	}
	ui.FprintTable(w, cmdutil.Table{
		Headers: []string{"POLICY PACK", "VERSION", "MODE", "ENFORCEMENT LEVELS"},
		Rows:    rows,
	}, nil)
	return nil
}
