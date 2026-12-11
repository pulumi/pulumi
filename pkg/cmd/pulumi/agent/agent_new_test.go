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
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
)

func TestAgentNew(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{}
	stdout, stderr, err := runAgentCmd(t, newAgentNewCmd, c, nil, "drift-fixer",
		"--name", "Drift Fixer", "--purpose", "Fixes drift", "--instructions", "Open a pull request",
		"--role", "role-1", "--integration", "honeycomb", "--integration", "datadog", "--approval-mode", "balanced")
	require.NoError(t, err)
	assert.Equal(t, "acme", c.gotOrg)
	assert.Equal(t, []cloudapitype.CreateAgentDefinitionRequest{{
		Name:                "drift-fixer",
		DisplayName:         "Drift Fixer",
		Purpose:             "Fixes drift",
		CustomInstructions:  "Open a pull request",
		RoleID:              new("role-1"),
		EnabledIntegrations: []cloudapitype.AgentTaskIntegrationRef{{ID: "honeycomb"}, {ID: "datadog"}},
		ApprovalMode:        cloudapitype.NeoApprovalModeBalanced,
	}}, c.gotCreated)
	assert.Equal(t, "Created agent drift-fixer in organization acme\n", stderr)
	assert.True(t, strings.HasPrefix(stdout, ""+
		"Name:           drift-fixer\n"+
		"Handle:         drift-fixer\n"+
		"ID:             agent-new\n"), stdout)
}

// Only a name is required. Pulumi Cloud then chooses the agent's role and gives it every integration.
func TestAgentNew_Defaults(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{}
	_, _, err := runAgentCmd(t, newAgentNewCmd, c, nil, "drift-fixer")
	require.NoError(t, err)
	assert.Equal(t, []cloudapitype.CreateAgentDefinitionRequest{{Name: "drift-fixer"}}, c.gotCreated)
}

func TestAgentNew_InstructionsFromStdin(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{}
	stdout, _, err := runAgentCmd(t, newAgentNewCmd, c, strings.NewReader("From stdin\n"), "drift-fixer",
		"--instructions-file", "-", "--no-integrations", "--output", "json")
	require.NoError(t, err)
	assert.Equal(t, []cloudapitype.CreateAgentDefinitionRequest{{
		Name:                "drift-fixer",
		CustomInstructions:  "From stdin\n",
		EnabledIntegrations: []cloudapitype.AgentTaskIntegrationRef{},
	}}, c.gotCreated)
	assert.Contains(t, stdout, `"id": "agent-new"`)
}

func TestAgentNew_Invalid(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--approval-mode", "never"}, `invalid --approval-mode "never": expected manual, balanced, or auto`},
		{[]string{"--instructions-file", "does-not-exist.md"}, "reading the agent's instructions: "},
		{[]string{"--instructions", "a", "--instructions-file", "b"}, "none of the others can be"},
		{[]string{"--integration", "a", "--no-integrations"}, "none of the others can be"},
	} {
		c := &mockAgentClient{}
		_, _, err := runAgentCmd(t, newAgentNewCmd, c, nil, append([]string{"drift-fixer"}, tc.args...)...)
		assert.ErrorContains(t, err, tc.want)
		assert.Empty(t, c.gotCreated)
	}
}

// Pulumi Cloud validates the request, so its 400 is an invalid invocation.
func TestAgentNew_Errors(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{writeErr: &apitype.ErrorResponse{Code: http.StatusBadRequest, Message: "invalid name"}}
	_, _, err := runAgentCmd(t, newAgentNewCmd, c, nil, "Drift Fixer")
	assert.Equal(t, cmdCmd.ConfigurationError{Message: "[400] invalid name"}, err)

	// Other errors pass through unchanged.
	c = &mockAgentClient{writeErr: &apitype.ErrorResponse{Code: http.StatusForbidden, Message: "forbidden"}}
	_, _, err = runAgentCmd(t, newAgentNewCmd, c, nil, "drift-fixer")
	assert.Equal(t, c.writeErr, err)
}
