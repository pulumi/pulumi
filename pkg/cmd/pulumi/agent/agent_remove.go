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

package agent

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
)

// removedAgent is the JSON output of `pulumi agent remove`.
type removedAgent struct {
	OrganizationName string `json:"organizationName"`
	ID               string `json:"id"`
	Name             string `json:"name"`
}

// agentRemoveRenderFunc writes the result to stdout, and status messages to stderr.
type agentRemoveRenderFunc func(stdout, stderr io.Writer, removed removedAgent) error

type agentRemoveArgs struct {
	org          string
	yes          bool
	outputFormat outputflag.OutputFlag[agentRemoveRenderFunc]
}

func newAgentRemoveCmd(factory agentClientFactory) *cobra.Command {
	args := agentRemoveArgs{
		outputFormat: outputflag.OutputFlag[agentRemoveRenderFunc]{
			RenderForTerminal: func(_, stderr io.Writer, removed removedAgent) error {
				fmt.Fprintf(stderr, "Removed agent %s from organization %s\n", removed.Name, removed.OrganizationName)
				return nil
			},
			RenderJSON: func(stdout, _ io.Writer, removed removedAgent) error {
				return ui.FprintJSON(stdout, removed)
			},
		},
	}
	cmd := &cobra.Command{
		Use:     "remove",
		Aliases: []string{"rm", "delete"},
		Short:   "[EXPERIMENTAL] Delete an agent",
		Long: "[EXPERIMENTAL] Delete an agent.\n" +
			"\n" +
			"Permanently deletes an agent. The tasks it already ran are kept. You will be prompted to\n" +
			"confirm unless --yes is passed.\n" +
			"\n" +
			"Pulumi Cloud blocks the removal of an agent that automations use. Assign those automations\n" +
			"to another agent with `pulumi agent automation edit`, or delete them with\n" +
			"`pulumi agent automation remove`, then try again.",
		Example: "  pulumi agent remove drift-fixer\n" +
			"  pulumi agent remove drift-fixer --yes --output json",
		RunE: func(cmd *cobra.Command, posArgs []string) error {
			args.yes = args.yes || env.SkipConfirmations.Value()
			return runAgentRemove(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), factory, posArgs[0], args)
		},
	}

	constrictor.AttachArguments(cmd, agentNameArgument)
	addOrgFlag(cmd, &args.org)
	cmd.Flags().BoolVarP(&args.yes, "yes", "y", false, "Skip the confirmation prompt")
	outputflag.VarP(cmd.Flags(), &args.outputFormat)
	return cmd
}

func runAgentRemove(
	ctx context.Context, stdout, stderr io.Writer, factory agentClientFactory, name string, args agentRemoveArgs,
) error {
	c, org, err := factory(ctx, args.org)
	if err != nil {
		return err
	}
	a, err := findAgent(ctx, c, org, name)
	if err != nil {
		return err
	}

	opts := display.Options{Color: cmdutil.GetGlobalColorization()}
	prompt := fmt.Sprintf("This will permanently delete agent %s from organization %s!", a.Name, org)
	if err := ui.ConfirmDeletion(args.yes, cmdutil.Interactive(), prompt, a.Name, stderr, opts); err != nil {
		return err
	}

	if err := c.DeleteAgentDefinition(ctx, org, a.ID); err != nil {
		return err
	}
	return args.outputFormat.Get()(stdout, stderr, removedAgent{OrganizationName: org, ID: a.ID, Name: a.Name})
}
