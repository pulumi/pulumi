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
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
)

func agentEvent(t *testing.T, eventType string, body any) apitype.AgentConsoleEvent {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	return apitype.AgentConsoleEvent{Type: eventType, EventBody: raw}
}

func TestAgentTaskGet(t *testing.T) {
	t.Parallel()

	task := sampleTask("task-1", "Fix drift", new("agent-1"))
	task.Entities = []cloudapitype.AgentEntity{
		cloudapitype.AgentEntityStackBuilder{Name: "prod", Project: "web"}.Build(),
		cloudapitype.AgentEntityPRBuilder{
			Repo:   cloudapitype.AgentEntityRepositoryBuilder{Org: "acme", Name: "infra"}.Build(),
			Number: 42,
		}.Build(),
	}
	c := &mockAgentClient{
		agents: sampleAgents(),
		task:   task,
		events: []apitype.AgentConsoleEvent{
			agentEvent(t, "agentResponse", apitype.AgentBackendEventAssistantMessage{
				Type: "assistant_message", Content: "Looking at the stack.",
			}),
			agentEvent(t, "agentResponse", apitype.AgentBackendEventAssistantMessage{
				Type: "assistant_message", Content: "I opened a pull request. Should I merge it?\n",
			}),
			// Neither a message without text nor what the user wrote is the agent's latest message.
			agentEvent(t, "agentResponse", apitype.AgentBackendEventAssistantMessage{Type: "assistant_message"}),
			agentEvent(t, "agentResponse", map[string]string{"type": "set_task_name", "content": "Fix drift"}),
			agentEvent(t, "userInput", apitype.AgentUserEventUserMessage{Type: "user_message", Content: "Thanks"}),
		},
	}
	stdout, _, err := runAgentCmd(t, newAgentTaskGetCmd, c, nil, "task-1")
	assert.Equal(t, []string{"task-1", "task-1"}, c.gotTaskIDs)
	require.NoError(t, err)
	assert.Equal(t, ""+
		"ID:             task-1\n"+
		"Name:           Fix drift\n"+
		"Status:         idle\n"+
		"Agent:          drift-fixer\n"+
		"Started:        2026-11-18T09:00:00Z by alice\n"+
		"Stacks:         web/prod\n"+
		"Pull requests:  acme/infra#42\n"+
		"URL:            https://app.pulumi.com/acme/neo/tasks/task-1\n"+
		"\n"+
		"Latest message:\n"+
		"I opened a pull request. Should I merge it?\n", stdout)

	stdout, _, err = runAgentCmd(t, newAgentTaskGetCmd, c, nil, "task-1", "--output", "json")
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(stdout), &got))
	assert.Equal(t, "task-1", got["id"])
	assert.Equal(t, "drift-fixer", got["agentName"])
	assert.Equal(t, "I opened a pull request. Should I merge it?", got["latestMessage"])
	assert.Equal(t, "https://app.pulumi.com/acme/neo/tasks/task-1", got["url"])
	require.Len(t, got["entities"], 2)
}

// A task that didn't run as an agent, or whose agent is deleted, has no agent name.
func TestAgentTaskGetWithoutAgentName(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents(), task: sampleTask("task-1", "Fix drift", nil)}
	stdout, _, err := runAgentCmd(t, newAgentTaskGetCmd, c, nil, "task-1")
	require.NoError(t, err)
	assert.NotContains(t, stdout, "Agent:")
	assert.NotContains(t, stdout, "Latest message:")

	c.task = sampleTask("task-1", "Fix drift", new("deleted-agent"))
	stdout, _, err = runAgentCmd(t, newAgentTaskGetCmd, c, nil, "task-1")
	require.NoError(t, err)
	assert.Contains(t, stdout, "Agent:          deleted-agent\n")
}

func TestAgentTaskGetNotFound(t *testing.T) {
	t.Parallel()

	_, _, err := runAgentCmd(t, newAgentTaskGetCmd, &mockAgentClient{err: notFound()}, nil, "task-9")
	assert.EqualError(t, err,
		"task task-9 not found in organization acme; list tasks with `pulumi agent task list`")

	c := &mockAgentClient{err: &apitype.ErrorResponse{Code: http.StatusBadRequest, Message: "error parsing 'taskID'"}}
	_, _, err = runAgentCmd(t, newAgentTaskGetCmd, c, nil, "nope")
	assert.Equal(t, cmdCmd.ConfigurationError{Message: "[400] error parsing 'taskID'"}, err)
}
