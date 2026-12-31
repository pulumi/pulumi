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
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
)

// taskDetails is a task with the name of its agent, the agent's latest message, and the task's console URL.
type taskDetails struct {
	cloudapitype.AgentTask
	// AgentName is the name of the agent that the task ran as. A deleted agent has none.
	AgentName     string `json:"agentName,omitempty"`
	LatestMessage string `json:"latestMessage,omitempty"`
	URL           string `json:"url,omitempty"`
}

type agentTaskGetRenderFunc func(w io.Writer, task taskDetails) error

type agentTaskGetArgs struct {
	org          string
	outputFormat outputflag.OutputFlag[agentTaskGetRenderFunc]
}

func newAgentTaskGetCmd(factory agentClientFactory) *cobra.Command {
	args := agentTaskGetArgs{
		outputFormat: outputflag.OutputFlag[agentTaskGetRenderFunc]{
			RenderForTerminal: renderTaskText,
			RenderJSON: func(w io.Writer, task taskDetails) error {
				return ui.FprintJSON(w, task)
			},
		},
	}
	cmd := &cobra.Command{
		Use:   "get",
		Short: "[EXPERIMENTAL] Show a task's status, findings, and links",
		Long: "[EXPERIMENTAL] Show a task's status, findings, and links.\n" +
			"\n" +
			"Shows whether a task is running or idle, the stacks and pull requests it works on, its\n" +
			"link in Pulumi Cloud, and the last message that the agent wrote. An idle task has finished\n" +
			"its work or is waiting for you: read its last message, and answer it with\n" +
			"`pulumi agent task reply`.",
		Example: "  pulumi agent task get <task-id>\n" +
			"  pulumi agent task get <task-id> --output json",
		RunE: func(cmd *cobra.Command, posArgs []string) error {
			return runAgentTaskGet(cmd.Context(), cmd.OutOrStdout(), factory, posArgs[0], args)
		},
	}

	constrictor.AttachArguments(cmd, taskIDArgument)
	addTaskOrgFlag(cmd, &args.org)
	outputflag.VarP(cmd.Flags(), &args.outputFormat)
	return cmd
}

func runAgentTaskGet(
	ctx context.Context, w io.Writer, factory agentClientFactory, taskID string, args agentTaskGetArgs,
) error {
	c, org, err := factory(ctx, args.org)
	if err != nil {
		return err
	}
	task, err := c.GetAgentTask(ctx, org, taskID)
	if err != nil {
		return taskError(err, org, taskID)
	}
	details := taskDetails{AgentTask: task, URL: taskURL(c, org, task.ID)}

	if task.AgentDefinitionID != nil {
		agentNames, err := listAgentNames(ctx, c, org)
		if err != nil {
			return err
		}
		details.AgentName = agentNames[*task.AgentDefinitionID]
	}

	events, _, err := c.GetNeoTaskEvents(ctx, org, taskID)
	if err != nil {
		return err
	}
	details.LatestMessage = latestAgentMessage(events)

	return args.outputFormat.Get()(w, details)
}

// latestAgentMessage returns the text of the last message that the agent wrote, or "" if it hasn't written one.
func latestAgentMessage(events []apitype.AgentConsoleEvent) string {
	for i := len(events) - 1; i >= 0; i-- {
		var message apitype.AgentBackendEventAssistantMessage
		if events[i].Type != "agentResponse" || json.Unmarshal(events[i].EventBody, &message) != nil {
			continue
		}
		if content := strings.TrimSpace(message.Content); message.Type == "assistant_message" && content != "" {
			return content
		}
	}
	return ""
}

func renderTaskText(w io.Writer, task taskDetails) error {
	row := func(label, value string) { fmt.Fprintf(w, "%-15s %s\n", label, value) }

	row("ID:", task.ID)
	row("Name:", task.Name)
	row("Status:", string(task.Status))
	var agent string
	if task.AgentDefinitionID != nil {
		agent = cmp.Or(task.AgentName, *task.AgentDefinitionID)
		row("Agent:", agent)
	}
	started := task.CreatedAt.UTC().Format(time.RFC3339)
	if starter := taskStarter(task.AgentTask, agent); starter != "" {
		started += " by " + starter
	}
	row("Started:", started)

	var stacks, pullRequests []string
	for _, entity := range task.Entities {
		switch entity := entity.(type) {
		case cloudapitype.AgentEntityStack:
			stacks = append(stacks, entity.Project()+"/"+entity.Name())
		case cloudapitype.AgentEntityPR:
			repo := entity.Repo()
			pullRequests = append(pullRequests, fmt.Sprintf("%s/%s#%d", repo.Org(), repo.Name(), entity.Number()))
		}
	}
	if len(stacks) > 0 {
		row("Stacks:", strings.Join(stacks, ", "))
	}
	if len(pullRequests) > 0 {
		row("Pull requests:", strings.Join(pullRequests, ", "))
	}
	if task.URL != "" {
		row("URL:", task.URL)
	}

	if task.LatestMessage != "" {
		fmt.Fprintf(w, "\nLatest message:\n%s\n", task.LatestMessage)
	}
	return nil
}
