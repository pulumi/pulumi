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
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
)

func newAgentTaskCmd(factory agentClientFactory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "task",
		Short: "[EXPERIMENTAL] Start and follow the tasks that agents run",
		Long: "[EXPERIMENTAL] Start and follow the tasks that agents run.\n" +
			"\n" +
			"A task is one piece of work that an agent runs in Pulumi Cloud. It keeps running after\n" +
			"the command that started it returns: check on it with `get`, and answer its questions\n" +
			"with `reply`.",
		Example: "  pulumi agent task new --agent drift-fixer --prompt \"Fix the drift in web/prod\"\n" +
			"  pulumi agent task list --agent drift-fixer\n" +
			"  pulumi agent task get <task-id>\n" +
			"  pulumi agent task reply <task-id> -m \"Yes, open the pull request\"",
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}

	constrictor.AttachArguments(cmd, constrictor.NoArgs)

	cmd.AddCommand(newAgentTaskNewCmd(factory))
	cmd.AddCommand(newAgentTaskListCmd(factory))
	cmd.AddCommand(newAgentTaskGetCmd(factory))
	cmd.AddCommand(newAgentTaskReplyCmd(factory))
	cmd.AddCommand(newAgentTaskCancelCmd(factory))
	return cmd
}

var taskIDArgument = &constrictor.Arguments{
	Arguments: []constrictor.Argument{{Name: "task-id"}},
	Required:  1,
}

func addTaskOrgFlag(cmd *cobra.Command, org *string) {
	cmd.Flags().StringVar(org, "org", "", "The organization that owns the task. Defaults to the default organization")
}

// taskResult is the JSON output of the commands that act on a task without returning anything from it.
type taskResult struct {
	OrganizationName string `json:"organizationName"`
	TaskID           string `json:"taskId"`
}

// taskResultRenderFunc writes the result to stdout, and the status message to stderr.
type taskResultRenderFunc[R any] func(stdout, stderr io.Writer, result R, status string) error

func taskResultOutputFormat[R any]() outputflag.OutputFlag[taskResultRenderFunc[R]] {
	return outputflag.OutputFlag[taskResultRenderFunc[R]]{
		RenderForTerminal: func(_, stderr io.Writer, _ R, status string) error {
			fmt.Fprintln(stderr, status)
			return nil
		},
		RenderJSON: func(stdout, _ io.Writer, result R, _ string) error {
			return ui.FprintJSON(stdout, result)
		},
	}
}

// taskURL is the link to a task in the Pulumi Cloud console, or "" if the console's address isn't known.
func taskURL(c agentClient, org, taskID string) string {
	return client.CloudConsoleURL(c.URL(), org, "neo", "tasks", taskID)
}

// taskError explains the 404 that Pulumi Cloud returns for a task that doesn't exist. A malformed task ID gets a 400.
func taskError(err error, org, taskID string) error {
	if isNotFound(err) {
		return fmt.Errorf("task %s not found in organization %s; list tasks with `pulumi agent task list`", taskID, org)
	}
	return invalidRequestError(err)
}
