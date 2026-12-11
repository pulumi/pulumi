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

// agentListRenderFunc writes the agents to stdout, and status messages to stderr.
type agentListRenderFunc func(stdout, stderr io.Writer, agents []cloudapitype.AgentDefinition) error

type agentListArgs struct {
	org          string
	outputFormat outputflag.OutputFlag[agentListRenderFunc]
}

func newAgentListCmd(factory agentClientFactory) *cobra.Command {
	args := agentListArgs{
		outputFormat: outputflag.OutputFlag[agentListRenderFunc]{
			RenderForTerminal: renderAgentListTable,
			RenderJSON: func(stdout, _ io.Writer, agents []cloudapitype.AgentDefinition) error {
				return ui.FprintJSON(stdout, cloudapitype.ListAgentDefinitionsResponse{Definitions: agents})
			},
		},
	}
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "[EXPERIMENTAL] List agents",
		Long: "[EXPERIMENTAL] List agents.\n" +
			"\n" +
			"Lists the organization's agents, with what each one is for and how many tasks it has run.",
		Example: "  pulumi agent list\n" +
			"  pulumi agent list --org acme --output json",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runAgentList(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), factory, args)
		},
	}

	constrictor.AttachArguments(cmd, constrictor.NoArgs)
	addOrgFlag(cmd, &args.org)
	outputflag.VarP(cmd.Flags(), &args.outputFormat)
	return cmd
}

func runAgentList(
	ctx context.Context, stdout, stderr io.Writer, factory agentClientFactory, args agentListArgs,
) error {
	c, org, err := factory(ctx, args.org)
	if err != nil {
		return err
	}
	resp, err := c.ListAgentDefinitions(ctx, org)
	if err != nil {
		return err
	}
	agents := resp.Definitions
	if agents == nil {
		agents = []cloudapitype.AgentDefinition{}
	}
	return args.outputFormat.Get()(stdout, stderr, agents)
}

func renderAgentListTable(stdout, stderr io.Writer, agents []cloudapitype.AgentDefinition) error {
	if len(agents) == 0 {
		fmt.Fprintln(stderr, "No agents found. Create one with `pulumi agent new`.")
		return nil
	}

	t := table.NewWriter()
	t.SetOutputMirror(stdout)
	t.SetStyle(table.StyleLight)
	t.AppendHeader(table.Row{"HANDLE", "PURPOSE", "STATUS", "RUNNING TASKS", "TOTAL TASKS"})
	for _, a := range agents {
		t.AppendRow(table.Row{
			a.Name,
			truncate(a.Purpose, purposeColumnMax),
			agentStatus(a),
			a.TaskCounts.Running,
			a.TaskCounts.Total,
		})
	}
	t.Render()
	return nil
}
