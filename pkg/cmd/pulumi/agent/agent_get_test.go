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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
)

func TestAgentGet(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents()}
	stdout, _, err := runAgentCmd(t, newAgentGetCmd, c, nil, "drift-fixer")
	require.NoError(t, err)
	assert.Equal(t, ""+
		"Name:           drift-fixer\n"+
		"Display name:   Drift Fixer\n"+
		"ID:             agent-1\n"+
		"Purpose:        Fixes drift\n"+
		"Status:         active\n"+
		"Role:           Reader (role-1)\n"+
		"Approval mode:  manual\n"+
		"Integrations:   honeycomb, datadog\n"+
		"Tasks:          3 running, 12 total\n"+
		"\n"+
		"Instructions:\n"+
		"Open a pull request for each fix.\n", stdout)

	// An agent without a role, integrations, or an approval mode gets what the service does by default.
	stdout, _, err = runAgentCmd(t, newAgentGetCmd, c, nil, "cost-reviewer")
	require.NoError(t, err)
	assert.Equal(t, ""+
		"Name:           cost-reviewer\n"+
		"ID:             agent-2\n"+
		"Status:         paused: Too noisy\n"+
		"Role:           none\n"+
		"Approval mode:  auto\n"+
		"Integrations:   all of the organization's integrations\n"+
		"Tasks:          0 running, 0 total\n", stdout)
}

func TestAgentGetJSON(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents()}
	stdout, _, err := runAgentCmd(t, newAgentGetCmd, c, nil, "drift-fixer", "--output", "json")
	require.NoError(t, err)
	var got agentDetails
	require.NoError(t, json.Unmarshal([]byte(stdout), &got))
	assert.Equal(t, agentDetails{AgentDefinition: c.agents[0], RoleName: "Reader"}, got)
}

// An agent keeps the ID of a role that was deleted.
func TestAgentGetDeletedRole(t *testing.T) {
	t.Parallel()

	agents := sampleAgents()
	agents[0].RoleID = new("role-9")
	stdout, _, err := runAgentCmd(t, newAgentGetCmd, &mockAgentClient{agents: agents}, nil, "drift-fixer")
	require.NoError(t, err)
	assert.Contains(t, stdout, "Role:           role-9\n")
}

func TestAgentGetNotFound(t *testing.T) {
	t.Parallel()

	_, _, err := runAgentCmd(t, newAgentGetCmd, &mockAgentClient{agents: sampleAgents()}, nil, "nope")
	assert.ErrorContains(t, err, `agent "nope" not found in organization acme`)
}

func TestAgentIntegrations(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "none", agentIntegrations([]cloudapitype.AgentTaskIntegrationRef{}))
}
