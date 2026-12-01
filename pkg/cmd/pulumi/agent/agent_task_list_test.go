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
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
)

func sampleTask(id, name string, agentID *string) cloudapitype.AgentTask {
	return cloudapitype.AgentTask{
		ID:                id,
		Name:              name,
		Status:            cloudapitype.AgentTaskStatusIdle,
		CreatedAt:         time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC),
		CreatedBy:         cloudapitype.UserInfo{GitHubLogin: "alice"},
		AgentDefinitionID: agentID,
	}
}

func TestAgentTaskList(t *testing.T) {
	t.Parallel()

	running := sampleTask("task-2", "Review costs", nil)
	running.Status = cloudapitype.AgentTaskStatusRunning
	// The agent's own account started this task, as a schedule does.
	scheduled := sampleTask("task-1", "Fix drift", new("agent-1"))
	scheduled.CreatedBy.GitHubLogin = "agent-account:agent-1"
	c := &mockAgentClient{
		agents: sampleAgents(),
		taskPages: []cloudapitype.ListAgentTasksResponse{
			{Tasks: []cloudapitype.AgentTask{scheduled}, ContinuationToken: new("next")},
			{Tasks: []cloudapitype.AgentTask{running, sampleTask("task-3", "Old", new("deleted-agent"))}},
		},
	}
	stdout, stderr, err := runAgentCmd(t, newAgentTaskListCmd, c, nil)
	require.NoError(t, err)
	assert.Equal(t, []client.ListAgentTasksOptions{{}, {ContinuationToken: "next"}}, c.gotTaskLists)
	assert.Empty(t, stderr)
	assert.Equal(t, ""+
		"┌────────┬──────────────┬───────────────┬─────────┬──────────────────────┬─────────────┐\n"+
		"│ ID     │ NAME         │ AGENT         │ STATUS  │ STARTED              │ STARTED BY  │\n"+
		"├────────┼──────────────┼───────────────┼─────────┼──────────────────────┼─────────────┤\n"+
		"│ task-1 │ Fix drift    │ drift-fixer   │ idle    │ 2026-11-18T09:00:00Z │ drift-fixer │\n"+
		"│ task-2 │ Review costs │               │ running │ 2026-11-18T09:00:00Z │ alice       │\n"+
		"│ task-3 │ Old          │ deleted-agent │ idle    │ 2026-11-18T09:00:00Z │ alice       │\n"+
		"└────────┴──────────────┴───────────────┴─────────┴──────────────────────┴─────────────┘\n", stdout)
}

func TestAgentTaskListForAgent(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents()}
	stdout, stderr, err := runAgentCmd(t, newAgentTaskListCmd, c, nil, "--agent", "cost-reviewer")
	require.NoError(t, err)
	assert.Equal(t, []client.ListAgentTasksOptions{{AgentDefinitionID: "agent-2"}}, c.gotTaskLists)
	assert.Empty(t, stdout)
	assert.Equal(t, "No tasks found.\n", stderr)

	stdout, _, err = runAgentCmd(t, newAgentTaskListCmd, c, nil, "--agent", "cost-reviewer", "--output", "json")
	require.NoError(t, err)
	assert.JSONEq(t, `{"tasks": []}`, stdout)

	c = &mockAgentClient{agents: sampleAgents()}
	_, _, err = runAgentCmd(t, newAgentTaskListCmd, c, nil, "--agent", "agent-1")
	require.NoError(t, err)
	assert.Equal(t, []client.ListAgentTasksOptions{{AgentDefinitionID: "agent-1"}}, c.gotTaskLists)

	c = &mockAgentClient{agents: sampleAgents()}
	_, _, err = runAgentCmd(t, newAgentTaskListCmd, c, nil, "--agent", "nope")
	assert.ErrorContains(t, err, `agent "nope" not found in organization acme`)
	assert.Empty(t, c.gotTaskLists)
}

// An organization that can't list agents still lists the tasks that no agent ran.
func TestAgentTaskListWithoutAgents(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{
		agentsErr: errors.New("agents aren't available"),
		taskPages: []cloudapitype.ListAgentTasksResponse{
			{Tasks: []cloudapitype.AgentTask{sampleTask("task-1", "Fix drift", nil)}},
		},
	}
	stdout, _, err := runAgentCmd(t, newAgentTaskListCmd, c, nil)
	require.NoError(t, err)
	assert.Contains(t, stdout, "task-1")
}
