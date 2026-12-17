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
	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
)

// taskListPageSize is the number of tasks in a request, and the number that `list` returns by default.
const taskListPageSize = 100

// taskList is the JSON output of `pulumi agent task list`. HasMore reports whether more tasks exist than it returns.
type taskList struct {
	Tasks   []cloudapitype.AgentTask `json:"tasks"`
	HasMore bool                     `json:"hasMore"`
}

// agentTaskListRenderFunc writes the tasks to stdout, and status messages to stderr.
type agentTaskListRenderFunc func(stdout, stderr io.Writer, tasks taskList, agentNames map[string]string) error

type agentTaskListArgs struct {
	org          string
	agent        string
	count        int64
	all          bool
	outputFormat outputflag.OutputFlag[agentTaskListRenderFunc]
}

func newAgentTaskListCmd(factory agentClientFactory) *cobra.Command {
	args := agentTaskListArgs{
		outputFormat: outputflag.OutputFlag[agentTaskListRenderFunc]{
			RenderForTerminal: renderAgentTaskListTable,
			RenderJSON: func(stdout, _ io.Writer, tasks taskList, _ map[string]string) error {
				return ui.FprintJSON(stdout, tasks)
			},
		},
	}
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "[EXPERIMENTAL] List tasks",
		Long: "[EXPERIMENTAL] List tasks.\n" +
			"\n" +
			"Lists the tasks that you can view in the organization, most recently active first. Pass\n" +
			"--agent to list only the tasks that ran as one agent.\n" +
			"\n" +
			"The first 100 tasks are listed by default; use --count or --all to list more. With\n" +
			"--output json, hasMore reports whether tasks were left out.",
		Example: "  pulumi agent task list\n" +
			"  pulumi agent task list --agent drift-fixer --output json\n" +
			"  pulumi agent task list --all",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("count") && args.count < 1 {
				return cmdCmd.ConfigurationError{Message: fmt.Sprintf(
					"invalid --count %d: expected a number of at least 1", args.count)}
			}
			return runAgentTaskList(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), factory, args)
		},
	}

	constrictor.AttachArguments(cmd, constrictor.NoArgs)
	cmd.Flags().StringVar(&args.org, "org", "", "The organization to list tasks for. Defaults to the default organization")
	cmd.Flags().StringVar(&args.agent, "agent", "", "Only list the tasks that ran as the agent with this name")
	cmd.Flags().Int64Var(&args.count, "count", 0, "Maximum number of tasks to return (default 100)")
	cmd.Flags().BoolVar(&args.all, "all", false, "Return all tasks; mutually exclusive with --count")
	cmd.MarkFlagsMutuallyExclusive("count", "all")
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

	want := int64(taskListPageSize)
	if args.count > 0 {
		want = args.count
	}
	list := taskList{Tasks: []cloudapitype.AgentTask{}}
	for {
		opts.PageSize = taskListPageSize
		if left := want - int64(len(list.Tasks)); !args.all && left < taskListPageSize {
			opts.PageSize = int(left)
		}
		resp, err := c.ListAgentTasks(ctx, org, opts)
		if err != nil {
			return err
		}
		list.Tasks = append(list.Tasks, resp.Tasks...)
		more := resp.ContinuationToken != nil && *resp.ContinuationToken != ""
		if !args.all && int64(len(list.Tasks)) >= want {
			list.HasMore = more || int64(len(list.Tasks)) > want
			list.Tasks = list.Tasks[:want]
			break
		}
		if !more || len(resp.Tasks) == 0 {
			break
		}
		opts.ContinuationToken = *resp.ContinuationToken
	}
	// List the agents only when a task ran as one: an organization without agents can have tasks, but can't list agents.
	ranAsAgent := func(task cloudapitype.AgentTask) bool { return task.AgentDefinitionID != nil }
	if agentNames == nil && slices.ContainsFunc(list.Tasks, ranAsAgent) {
		if agentNames, err = listAgentNames(ctx, c, org); err != nil {
			return err
		}
	}
	return args.outputFormat.Get()(stdout, stderr, list, agentNames)
}

func renderAgentTaskListTable(stdout, stderr io.Writer, list taskList, agentNames map[string]string) error {
	tasks := list.Tasks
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
	if list.HasMore {
		fmt.Fprintf(stderr, "Showing the first %d tasks; use --count or --all to list more.\n", len(tasks))
	}
	return nil
}

// taskStarter returns the login of who started a task. The agent's own account has the login agent-account:<agent ID>,
// so the agent's label stands in for that login.
func taskStarter(task cloudapitype.AgentTask, agent string) string {
	if id := task.AgentDefinitionID; id != nil && task.CreatedBy.GitHubLogin == "agent-account:"+*id {
		return agent
	}
	return task.CreatedBy.GitHubLogin
}
