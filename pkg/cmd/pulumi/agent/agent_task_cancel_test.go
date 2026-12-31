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
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
)

func TestAgentTaskCancel(t *testing.T) {
	t.Parallel()

	task := sampleTask("task-1", "Fix drift", nil)
	task.Status = cloudapitype.AgentTaskStatusRunning
	c := &mockAgentClient{task: task}
	stdout, stderr, err := runAgentCmd(t, newAgentTaskCancelCmd, c, nil, "task-1")
	require.NoError(t, err)
	assert.Equal(t, []any{apitype.AgentUserEventCancel{Type: "user_cancel"}}, c.gotEvents)
	assert.Equal(t, []string{"task-1", "task-1"}, c.gotTaskIDs)
	assert.Empty(t, stdout)
	assert.Equal(t, "Asked task task-1 to stop\n", stderr)

	stdout, _, err = runAgentCmd(t, newAgentTaskCancelCmd, c, nil, "task-1", "--output", "json")
	require.NoError(t, err)
	assert.JSONEq(t, `{"organizationName": "acme", "taskId": "task-1", "cancelRequested": true}`, stdout)
}

// Cancelling a task that isn't running does nothing, and says so.
func TestAgentTaskCancel_Idle(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{task: sampleTask("task-1", "Fix drift", nil)}
	_, stderr, err := runAgentCmd(t, newAgentTaskCancelCmd, c, nil, "task-1")
	require.NoError(t, err)
	assert.Empty(t, c.gotEvents)
	assert.Equal(t, "Task task-1 isn't running\n", stderr)

	stdout, stderr, err := runAgentCmd(t, newAgentTaskCancelCmd, c, nil, "task-1", "--output", "json")
	require.NoError(t, err)
	assert.JSONEq(t, `{"organizationName": "acme", "taskId": "task-1", "cancelRequested": false}`, stdout)
	assert.Empty(t, stderr)
}

// A task can stop running between the read and the cancel, which Pulumi Cloud reports as a conflict.
func TestAgentTaskCancel_StoppedMeanwhile(t *testing.T) {
	t.Parallel()

	task := sampleTask("task-1", "Fix drift", nil)
	task.Status = cloudapitype.AgentTaskStatusRunning
	c := &mockAgentClient{task: task, writeErr: &apitype.ErrorResponse{Code: http.StatusConflict}}
	_, stderr, err := runAgentCmd(t, newAgentTaskCancelCmd, c, nil, "task-1")
	require.NoError(t, err)
	assert.Equal(t, "Task task-1 isn't running\n", stderr)
}

func TestAgentTaskCancel_Errors(t *testing.T) {
	t.Parallel()

	_, _, err := runAgentCmd(t, newAgentTaskCancelCmd, &mockAgentClient{err: notFound()}, nil, "task-9")
	assert.EqualError(t, err,
		"task task-9 not found in organization acme; list tasks with `pulumi agent task list`")

	task := sampleTask("task-1", "Fix drift", nil)
	task.Status = cloudapitype.AgentTaskStatusRunning
	c := &mockAgentClient{task: task, writeErr: errors.New("boom")}
	_, _, err = runAgentCmd(t, newAgentTaskCancelCmd, c, nil, "task-1")
	assert.EqualError(t, err, "cancelling task task-1: boom")
}
