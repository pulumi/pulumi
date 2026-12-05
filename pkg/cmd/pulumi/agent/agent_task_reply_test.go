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
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
)

func TestAgentTaskReply(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{}
	stdout, stderr, err := runAgentCmd(t, newAgentTaskReplyCmd, c, nil, "task-1", "-m", "Yes, merge it")
	require.NoError(t, err)
	assert.Equal(t, []any{apitype.AgentUserEventUserMessage{Type: "user_message", Content: "Yes, merge it"}}, c.gotEvents)
	assert.Equal(t, []string{"task-1"}, c.gotTaskIDs)
	assert.Empty(t, stdout)
	assert.Equal(t, "Sent the reply to task task-1\n", stderr)

	stdout, stderr, err = runAgentCmd(t, newAgentTaskReplyCmd, c, nil, "task-1", "-m", "x", "--output", "json")
	require.NoError(t, err)
	assert.JSONEq(t, `{"organizationName": "acme", "taskId": "task-1"}`, stdout)
	assert.Empty(t, stderr)
}

func TestAgentTaskReply_Errors(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{}
	_, _, err := runAgentCmd(t, newAgentTaskReplyCmd, c, nil, "task-1")
	assert.Equal(t, cmdCmd.ConfigurationError{Message: "a message is required: pass --message <text>"}, err)
	assert.Empty(t, c.gotEvents)

	_, _, err = runAgentCmd(t, newAgentTaskReplyCmd, &mockAgentClient{err: notFound()}, nil, "task-9", "-m", "x")
	assert.EqualError(t, err,
		"task task-9 not found in organization acme; list tasks with `pulumi agent task list`")

	c = &mockAgentClient{err: &apitype.ErrorResponse{Code: http.StatusConflict, Message: "request ongoing"}}
	_, _, err = runAgentCmd(t, newAgentTaskReplyCmd, c, nil, "task-1", "-m", "x")
	assert.EqualError(t, err, "task task-1 is still running; wait for it to become idle, or stop it with "+
		"`pulumi agent task cancel task-1`")
}
