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
	"strings"

	"github.com/spf13/cobra"

	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
)

// startedTask is the JSON output of `pulumi agent task new`.
type startedTask struct {
	TaskID string `json:"taskId"`
	URL    string `json:"url,omitempty"`
}

type agentTaskNewRenderFunc func(w io.Writer, task startedTask) error

type agentTaskNewArgs struct {
	org          string
	agent        string
	prompt       string
	stack        string
	outputFormat outputflag.OutputFlag[agentTaskNewRenderFunc]
}

func newAgentTaskNewCmd(factory agentClientFactory) *cobra.Command {
	args := agentTaskNewArgs{
		outputFormat: outputflag.OutputFlag[agentTaskNewRenderFunc]{
			RenderForTerminal: renderStartedTaskText,
			RenderJSON: func(w io.Writer, task startedTask) error {
				return ui.FprintJSON(w, task)
			},
		},
	}
	cmd := &cobra.Command{
		Use:     "new",
		Aliases: []string{"create", "setup"},
		Short:   "[EXPERIMENTAL] Start a task in Pulumi Cloud",
		Long: "[EXPERIMENTAL] Start a task in Pulumi Cloud.\n" +
			"\n" +
			"Starts a task with the given prompt and returns once the task is created. The task runs in\n" +
			"Pulumi Cloud: check on it with `pulumi agent task get`.\n" +
			"\n" +
			"Pass --agent to run the task as an agent, with that agent's instructions, role, and\n" +
			"integrations. Without --agent, Neo runs the task with your permissions.",
		Example: "  # Start a task as an agent\n" +
			"  pulumi agent task new --agent drift-fixer --prompt \"Fix the drift in production\"\n\n" +
			"  # Give the task a stack to work on\n" +
			"  pulumi agent task new --agent drift-fixer --stack acme/web/prod --prompt \"Fix the drift\"\n\n" +
			"  # Use the task's ID in a script\n" +
			"  pulumi agent task new --prompt \"Why did the last update fail?\" --output json | jq -r .taskId",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runAgentTaskNew(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), factory, args)
		},
	}

	constrictor.AttachArguments(cmd, constrictor.NoArgs)
	addTaskOrgFlag(cmd, &args.org)
	cmd.Flags().StringVar(&args.agent, "agent", "", "The name of the agent to run the task as")
	cmd.Flags().StringVar(&args.prompt, "prompt", "", "What the task should do")
	cmd.Flags().StringVarP(&args.stack, "stack", "s", "", "The name of a stack to give the task as context")
	outputflag.VarP(cmd.Flags(), &args.outputFormat)
	return cmd
}

func runAgentTaskNew(
	ctx context.Context, stdout, stderr io.Writer, factory agentClientFactory, args agentTaskNewArgs,
) error {
	if strings.TrimSpace(args.prompt) == "" {
		return cmdCmd.ConfigurationError{Message: "a prompt is required: pass --prompt <text>"}
	}
	c, org, err := factory(ctx, args.org)
	if err != nil {
		return err
	}

	var stackName, projectName string
	if args.stack != "" {
		if projectName, stackName, err = c.resolveStack(args.stack, org); err != nil {
			return err
		}
	}

	var opts client.CreateNeoTaskOptions
	if args.agent != "" {
		a, err := findAgent(ctx, c, org, args.agent)
		if err != nil {
			return err
		}
		opts.AgentDefinitionID = a.ID
	}

	resp, err := c.CreateNeoTask(ctx, org, args.prompt, stackName, projectName, opts)
	if err != nil {
		return invalidRequestError(err)
	}
	fmt.Fprintf(stderr, "Started task %s in organization %s\n", resp.TaskID, org)
	return args.outputFormat.Get()(stdout, startedTask{TaskID: resp.TaskID, URL: taskURL(c, org, resp.TaskID)})
}

func renderStartedTaskText(w io.Writer, task startedTask) error {
	fmt.Fprintf(w, "%-4s %s\n", "ID:", task.TaskID)
	if task.URL != "" {
		fmt.Fprintf(w, "%-4s %s\n", "URL:", task.URL)
	}
	return nil
}
