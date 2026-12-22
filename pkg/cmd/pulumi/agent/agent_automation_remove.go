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

// removedAutomation is the JSON output of `pulumi agent automation remove`.
type removedAutomation struct {
	OrganizationName string `json:"organizationName"`
	ID               string `json:"id"`
	Name             string `json:"name"`
}

// agentAutomationRemoveRenderFunc writes the result to stdout, and status messages to stderr.
type agentAutomationRemoveRenderFunc func(stdout, stderr io.Writer, removed removedAutomation) error

type agentAutomationRemoveArgs struct {
	org          string
	yes          bool
	outputFormat outputflag.OutputFlag[agentAutomationRemoveRenderFunc]
}

func newAgentAutomationRemoveCmd(factory agentClientFactory) *cobra.Command {
	args := agentAutomationRemoveArgs{
		outputFormat: outputflag.OutputFlag[agentAutomationRemoveRenderFunc]{
			RenderForTerminal: func(_, stderr io.Writer, removed removedAutomation) error {
				fmt.Fprintf(stderr, "Removed automation %s (%s) from organization %s\n",
					removed.Name, removed.ID, removed.OrganizationName)
				return nil
			},
			RenderJSON: func(stdout, _ io.Writer, removed removedAutomation) error {
				return ui.FprintJSON(stdout, removed)
			},
		},
	}
	cmd := &cobra.Command{
		Use:     "remove",
		Aliases: []string{"rm", "delete"},
		Short:   "[EXPERIMENTAL] Delete a scheduled or triggered automation",
		Long: "[EXPERIMENTAL] Delete a scheduled or triggered automation.\n" +
			"\n" +
			"Permanently deletes an automation, so it starts no more tasks. The tasks it already\n" +
			"started are kept. You will be prompted to confirm unless --yes is passed.",
		Example: "  pulumi agent automation remove <automation-id>\n" +
			"  pulumi agent automation remove <automation-id> --yes --output json",
		RunE: func(cmd *cobra.Command, posArgs []string) error {
			args.yes = args.yes || env.SkipConfirmations.Value()
			return runAgentAutomationRemove(
				cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), factory, posArgs[0], args)
		},
	}

	constrictor.AttachArguments(cmd, automationIDArgument)
	addAutomationOrgFlag(cmd, &args.org)
	cmd.Flags().BoolVarP(&args.yes, "yes", "y", false, "Skip the confirmation prompt")
	outputflag.VarP(cmd.Flags(), &args.outputFormat)
	return cmd
}

func runAgentAutomationRemove(
	ctx context.Context, stdout, stderr io.Writer,
	factory agentClientFactory, automationID string, args agentAutomationRemoveArgs,
) error {
	c, org, err := factory(ctx, args.org)
	if err != nil {
		return err
	}
	a, err := c.GetAgentAutomation(ctx, org, automationID)
	if err != nil {
		return automationError(err, org, automationID)
	}

	opts := display.Options{Color: cmdutil.GetGlobalColorization()}
	prompt := fmt.Sprintf("This will permanently delete automation %s (%s) from organization %s!", a.Name, a.ID, org)
	if err := ui.ConfirmDeletion(args.yes, cmdutil.Interactive(), prompt, "remove", stderr, opts); err != nil {
		return err
	}

	if err := c.DeleteAgentAutomation(ctx, org, a.ID); err != nil {
		return automationError(err, org, automationID)
	}
	return args.outputFormat.Get()(stdout, stderr, removedAutomation{OrganizationName: org, ID: a.ID, Name: a.Name})
}
