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
	"slices"
	"time"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
)

// agentTaskListRenderFunc writes the tasks to stdout, and status messages to stderr. agentNames maps the ID of each
// of the organization's agents to its name.
type agentTaskListRenderFunc func(
	stdout, stderr io.Writer, tasks []cloudapitype.AgentTask, agentNames map[string]string,
) error

type agentTaskListArgs struct {
	org          string
	agent        string
	outputFormat outputflag.OutputFlag[agentTaskListRenderFunc]
}

func newAgentTaskListCmd(factory agentClientFactory) *cobra.Command {
	args := agentTaskListArgs{
		outputFormat: outputflag.OutputFlag[agentTaskListRenderFunc]{
			RenderForTerminal: renderAgentTaskListTable,
			RenderJSON: func(stdout, _ io.Writer, tasks []cloudapitype.AgentTask, _ map[string]string) error {
				return ui.FprintJSON(stdout, cloudapitype.ListAgentTasksResponse{Tasks: tasks})
			},
		},
	}
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List tasks",
		Long: "List tasks.\n" +
			"\n" +
			"Lists the tasks that you can view in the organization, most recently active first. Pass\n" +
			"--agent to list only the tasks that ran as one agent.",
		Example: "  pulumi agent task list\n" +
			"  pulumi agent task list --agent drift-fixer --output json",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runAgentTaskList(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), factory, args)
		},
	}

	constrictor.AttachArguments(cmd, constrictor.NoArgs)
	cmd.Flags().StringVar(&args.org, "org", "", "The organization to list tasks for. Defaults to the default organization")
	cmd.Flags().StringVar(&args.agent, "agent", "", "Only list the tasks that ran as the agent with this name")
	outputflag.VarP(cmd.Flags(), &args.outputFormat)
	return cmd
}

func runAgentTaskList(
	ctx context.Context, stdout, stderr io.Writer, factory agentClientFactory, args agentTaskListArgs,
) error {
	c, org, err := factory(ctx, args.org)
	if err != nil {
		return err
	}
	var agentNames map[string]string
	var opts client.ListAgentTasksOptions
	if args.agent != "" {
		if agentNames, err = listAgentNames(ctx, c, org); err != nil {
			return err
		}
		if opts.AgentDefinitionID, err = agentIDByName(agentNames, args.agent, org); err != nil {
			return err
		}
	}

	tasks := []cloudapitype.AgentTask{}
	for {
		resp, err := c.ListAgentTasks(ctx, org, opts)
		if err != nil {
			return err
		}
		tasks = append(tasks, resp.Tasks...)
		if resp.ContinuationToken == nil || *resp.ContinuationToken == "" {
			break
		}
		opts.ContinuationToken = *resp.ContinuationToken
	}
	// An organization without agents can still have tasks, and doesn't let its agents be listed.
	ranAsAgent := func(task cloudapitype.AgentTask) bool { return task.AgentDefinitionID != nil }
	if agentNames == nil && slices.ContainsFunc(tasks, ranAsAgent) {
		if agentNames, err = listAgentNames(ctx, c, org); err != nil {
			return err
		}
	}
	return args.outputFormat.Get()(stdout, stderr, tasks, agentNames)
}

func renderAgentTaskListTable(
	stdout, stderr io.Writer, tasks []cloudapitype.AgentTask, agentNames map[string]string,
) error {
	if len(tasks) == 0 {
		fmt.Fprintln(stderr, "No tasks found.")
		return nil
	}

	t := table.NewWriter()
	t.SetOutputMirror(stdout)
	t.SetStyle(table.StyleLight)
	t.AppendHeader(table.Row{"ID", "NAME", "AGENT", "STATUS", "STARTED", "STARTED BY"})
	for _, task := range tasks {
		agent := agentLabel(task.AgentDefinitionID, agentNames)
		t.AppendRow(table.Row{
			task.ID,
			truncate(task.Name, taskNameColumnMax),
			agent,
			task.Status,
			task.CreatedAt.UTC().Format(time.RFC3339),
			taskStarter(task, agent),
		})
	}
	t.Render()
	return nil
}

// taskStarter names who started a task that ran as agent. Pulumi Cloud starts an agent's tasks from the agent's own
// account, with the login agent-account:<agent ID>, so the agent's name stands in for that login.
func taskStarter(task cloudapitype.AgentTask, agent string) string {
	if id := task.AgentDefinitionID; id != nil && task.CreatedBy.GitHubLogin == "agent-account:"+*id {
		return agent
	}
	return task.CreatedBy.GitHubLogin
}
