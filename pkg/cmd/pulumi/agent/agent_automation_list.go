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

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
)

// agentAutomationListRenderFunc writes the automations to stdout, and status messages to stderr. agentNames maps the
// ID of each of the organization's agents to its name.
type agentAutomationListRenderFunc func(
	stdout, stderr io.Writer, automations []cloudapitype.AgentAutomationV2, agentNames map[string]string,
) error

type agentAutomationListArgs struct {
	org          string
	agent        string
	outputFormat outputflag.OutputFlag[agentAutomationListRenderFunc]
}

func newAgentAutomationListCmd(factory agentClientFactory) *cobra.Command {
	args := agentAutomationListArgs{
		outputFormat: outputflag.OutputFlag[agentAutomationListRenderFunc]{
			RenderForTerminal: renderAgentAutomationListTable,
			RenderJSON: func(
				stdout, _ io.Writer, automations []cloudapitype.AgentAutomationV2, _ map[string]string,
			) error {
				return ui.FprintJSON(stdout, cloudapitype.ListAgentAutomationsV2Response{Automations: automations})
			},
		},
	}
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List scheduled and triggered automations",
		Long: "List scheduled and triggered automations.\n" +
			"\n" +
			"Lists the organization's automations, with what starts each one and the agent that runs\n" +
			"its tasks. Pass --agent to list only one agent's automations.",
		Example: "  pulumi agent automation list\n" +
			"  pulumi agent automation list --agent drift-fixer --output json",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runAgentAutomationList(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), factory, args)
		},
	}

	constrictor.AttachArguments(cmd, constrictor.NoArgs)
	cmd.Flags().StringVar(&args.org, "org", "",
		"The organization to list automations for. Defaults to the default organization")
	cmd.Flags().StringVar(&args.agent, "agent", "", "Only list the automations of the agent with this name")
	outputflag.VarP(cmd.Flags(), &args.outputFormat)
	return cmd
}

func runAgentAutomationList(
	ctx context.Context, stdout, stderr io.Writer, factory agentClientFactory, args agentAutomationListArgs,
) error {
	c, org, err := factory(ctx, args.org)
	if err != nil {
		return err
	}
	agentNames, err := listAgentNames(ctx, c, org)
	if err != nil {
		return err
	}
	var agentID string
	if args.agent != "" {
		if agentID, err = agentIDByName(agentNames, args.agent, org); err != nil {
			return err
		}
	}

	automations := []cloudapitype.AgentAutomationV2{}
	token := ""
	for {
		resp, err := c.ListAgentAutomations(ctx, org, token)
		if err != nil {
			return err
		}
		for _, a := range resp.Automations {
			if id := a.Task.AgentDefinitionID; agentID == "" || id != nil && *id == agentID {
				automations = append(automations, a)
			}
		}
		if resp.ContinuationToken == nil || *resp.ContinuationToken == "" {
			break
		}
		token = *resp.ContinuationToken
	}
	return args.outputFormat.Get()(stdout, stderr, automations, agentNames)
}

func renderAgentAutomationListTable(
	stdout, stderr io.Writer, automations []cloudapitype.AgentAutomationV2, agentNames map[string]string,
) error {
	if len(automations) == 0 {
		fmt.Fprintln(stderr, "No automations found. Create one with `pulumi agent automation new`.")
		return nil
	}

	t := table.NewWriter()
	t.SetOutputMirror(stdout)
	t.SetStyle(table.StyleLight)
	t.AppendHeader(table.Row{"ID", "NAME", "AGENT", "TRIGGER", "STATUS", "LAST RUN"})
	for _, a := range automations {
		t.AppendRow(table.Row{
			a.ID,
			truncate(a.Name, taskNameColumnMax),
			agentLabel(a.Task.AgentDefinitionID, agentNames),
			automationTrigger(a),
			automationStatus(a),
			automationLastRun(a),
		})
	}
	t.Render()
	return nil
}
