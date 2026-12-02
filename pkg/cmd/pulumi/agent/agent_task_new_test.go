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

	"github.com/pulumi/pulumi/pkg/v3/backend"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
)

func prodStack(org string) backend.StackReference {
	return &backend.MockStackReference{
		NameV:               tokens.MustParseStackName("prod"),
		ProjectV:            "web",
		OrganizationV:       org,
		FullyQualifiedNameV: tokens.QName(org + "/web/prod"),
	}
}

func TestAgentTaskNew(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents(), stack: prodStack("acme")}
	stdout, stderr, err := runAgentCmd(t, newAgentTaskNewCmd, c, nil,
		"--agent", "drift-fixer", "--stack", "prod", "--prompt", "Fix the drift")
	require.NoError(t, err)
	assert.Equal(t, "acme", c.gotOrg)
	assert.Equal(t, []startedTaskRequest{{
		prompt:  "Fix the drift",
		stack:   "prod",
		project: "web",
		opts:    client.CreateNeoTaskOptions{AgentDefinitionID: "agent-1"},
	}}, c.gotTasks)
	assert.Equal(t, "Started task task-new in organization acme\n", stderr)
	assert.Equal(t, ""+
		"ID:  task-new\n"+
		"URL: https://app.pulumi.com/acme/neo/tasks/task-new\n", stdout)
}

func TestAgentTaskNew_PromptOnly(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{}
	stdout, _, err := runAgentCmd(t, newAgentTaskNewCmd, c, nil, "--prompt", "Why did it fail?", "--output", "json")
	require.NoError(t, err)
	assert.Equal(t, []startedTaskRequest{{prompt: "Why did it fail?"}}, c.gotTasks)
	assert.JSONEq(t, `{"taskId": "task-new", "url": "https://app.pulumi.com/acme/neo/tasks/task-new"}`, stdout)
}

// A stack name without an organization belongs to --org, not to the default organization.
func TestAgentTaskNew_StackInOrg(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{stack: prodStack("other")}
	_, _, err := runAgentCmd(t, newAgentTaskNewCmd, c, nil, "--prompt", "x", "--org", "other", "--stack", "prod")
	require.NoError(t, err)
	assert.Equal(t, "other/prod", c.gotStackRef)
	assert.Equal(t, []startedTaskRequest{{prompt: "x", stack: "prod", project: "web"}}, c.gotTasks)
}

func TestAgentTaskNew_Invalid(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents(), stack: prodStack("other")}

	_, _, err := runAgentCmd(t, newAgentTaskNewCmd, c, nil, "--prompt", " ")
	assert.Equal(t, cmdCmd.ConfigurationError{Message: "a prompt is required: pass --prompt <text>"}, err)

	_, _, err = runAgentCmd(t, newAgentTaskNewCmd, c, nil, "--prompt", "x", "--stack", "other/web/prod")
	assert.Equal(t, cmdCmd.ConfigurationError{
		Message: "stack other/web/prod belongs to organization other, not acme; pass --org other",
	}, err)

	_, _, err = runAgentCmd(t, newAgentTaskNewCmd, c, nil, "--prompt", "x", "--agent", "nope")
	assert.ErrorContains(t, err, `agent "nope" not found in organization acme`)

	assert.Empty(t, c.gotTasks)
}

func TestAgentTaskNew_Errors(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{writeErr: &apitype.ErrorResponse{Code: http.StatusBadRequest, Message: "invalid entities"}}
	_, _, err := runAgentCmd(t, newAgentTaskNewCmd, c, nil, "--prompt", "x")
	assert.Equal(t, cmdCmd.ConfigurationError{Message: "[400] invalid entities"}, err)
}
