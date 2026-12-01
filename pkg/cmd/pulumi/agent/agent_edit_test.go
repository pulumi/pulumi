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
	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
)

// driftFixerRequest is the request that leaves the drift-fixer sample agent as it is.
func driftFixerRequest() cloudapitype.CreateAgentDefinitionRequest {
	a := sampleAgents()[0]
	return cloudapitype.CreateAgentDefinitionRequest{
		Name:                a.Name,
		DisplayName:         a.DisplayName,
		Purpose:             a.Purpose,
		CustomInstructions:  a.CustomInstructions,
		EnabledIntegrations: a.EnabledIntegrations,
		ApprovalMode:        a.ApprovalMode,
	}
}

func TestAgentEdit(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		args []string
		edit func(*cloudapitype.CreateAgentDefinitionRequest)
	}{
		{
			"one setting",
			[]string{"--purpose", "Fixes drift in production"},
			func(r *cloudapitype.CreateAgentDefinitionRequest) { r.Purpose = "Fixes drift in production" },
		},
		{
			"rename",
			[]string{"--name", "drift-reviewer"},
			func(r *cloudapitype.CreateAgentDefinitionRequest) { r.Name = "drift-reviewer" },
		},
		{
			"clear settings",
			[]string{"--purpose", "", "--instructions", ""},
			func(r *cloudapitype.CreateAgentDefinitionRequest) { r.Purpose, r.CustomInstructions = "", "" },
		},
		{
			"another role",
			[]string{"--role", "role-2"},
			func(r *cloudapitype.CreateAgentDefinitionRequest) { r.RoleID = new("role-2") },
		},
		{
			"all integrations",
			[]string{"--all-integrations"},
			func(r *cloudapitype.CreateAgentDefinitionRequest) { r.EnabledIntegrations = nil },
		},
		{
			"no integrations",
			[]string{"--no-integrations"},
			func(r *cloudapitype.CreateAgentDefinitionRequest) {
				r.EnabledIntegrations = []cloudapitype.AgentTaskIntegrationRef{}
			},
		},
		{
			"other integrations",
			[]string{"--integration", "sentry", "--approval-mode", "auto"},
			func(r *cloudapitype.CreateAgentDefinitionRequest) {
				r.EnabledIntegrations = []cloudapitype.AgentTaskIntegrationRef{{ID: "sentry"}}
				r.ApprovalMode = cloudapitype.NeoApprovalModeAuto
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			c := &mockAgentClient{agents: sampleAgents()}
			_, stderr, err := runAgentCmd(t, newAgentEditCmd, c, nil, append([]string{"drift-fixer"}, tc.args...)...)
			require.NoError(t, err)
			want := driftFixerRequest()
			tc.edit(&want)
			assert.Equal(t, map[string]cloudapitype.CreateAgentDefinitionRequest{"agent-1": want}, c.gotUpdated)
			assert.Equal(t, "Updated agent "+want.Name+" in organization acme\n", stderr)
		})
	}
}

// A request without a role keeps the agent's role, so the default role needs an empty one in the request body.
func TestAgentEditDefaultRole(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents()}
	_, _, err := runAgentCmd(t, newAgentEditCmd, c, nil, "drift-fixer", "--role", "")
	require.NoError(t, err)
	body, err := json.Marshal(c.gotUpdated["agent-1"])
	require.NoError(t, err)
	assert.Contains(t, string(body), `"roleId":""`)
}

// An agent without a display name is displayed by its name, so a rename has to change what's displayed too.
func TestAgentEditRenameWithoutDisplayName(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents()}
	_, _, err := runAgentCmd(t, newAgentEditCmd, c, nil, "cost-reviewer", "--name", "cost-auditor")
	require.NoError(t, err)
	assert.Equal(t, map[string]cloudapitype.CreateAgentDefinitionRequest{
		"agent-2": {Name: "cost-auditor"},
	}, c.gotUpdated)
}

func TestAgentEditInvalid(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents()}

	_, _, err := runAgentCmd(t, newAgentEditCmd, c, nil, "drift-fixer", "--output", "json")
	assert.Equal(t, cmdCmd.ConfigurationError{Message: "nothing to update: pass at least one flag to change"}, err)

	_, _, err = runAgentCmd(t, newAgentEditCmd, c, nil, "drift-fixer", "--all-integrations", "--integration", "a")
	assert.ErrorContains(t, err, "none of the others can be")

	_, _, err = runAgentCmd(t, newAgentEditCmd, c, nil, "nope", "--purpose", "x")
	assert.ErrorContains(t, err, `agent "nope" not found in organization acme`)

	assert.Empty(t, c.gotUpdated)
}
