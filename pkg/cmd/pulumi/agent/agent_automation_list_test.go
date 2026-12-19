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

func sampleAutomationPages(t *testing.T) []cloudapitype.ListAgentAutomationsV2Response {
	return []cloudapitype.ListAgentAutomationsV2Response{
		{
			Automations:       []cloudapitype.AgentAutomationV2{sampleAutomation(t, scheduledAutomation)},
			ContinuationToken: new("next"),
		},
		{Automations: []cloudapitype.AgentAutomationV2{
			sampleAutomation(t, webhookAutomation), sampleAutomation(t, stackOperationAutomation),
		}},
	}
}

// automationListTable starts with a line break, which the output doesn't have.
const automationListTable = `
┌────────┬────────────────────────┬───────────────┬─────────────────────┬────────┬────────────────────────────────┐
│ ID     │ NAME                   │ AGENT         │ TRIGGER             │ STATUS │ LAST RUN                       │
├────────┼────────────────────────┼───────────────┼─────────────────────┼────────┼────────────────────────────────┤
│ auto-1 │ Weekly drift check     │ drift-fixer   │ schedule 0 9 * * 1  │ active │ succeeded 2026-11-30T09:00:00Z │
│ auto-2 │ Investigate incidents  │ cost-reviewer │ webhook (pagerduty) │ paused │                                │
│ auto-3 │ Explain failed updates │ deleted-agent │ stack operation     │ active │                                │
└────────┴────────────────────────┴───────────────┴─────────────────────┴────────┴────────────────────────────────┘
`

func TestAgentAutomationList(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents(), automationPages: sampleAutomationPages(t)}
	stdout, stderr, err := runAgentCmd(t, newAgentAutomationListCmd, c, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"", "next"}, c.gotAutomationLists)
	assert.Empty(t, stderr)
	assert.Equal(t, automationListTable[1:], stdout)
}

func TestAgentAutomationList_ForAgent(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents(), automationPages: sampleAutomationPages(t)}
	stdout, _, err := runAgentCmd(t, newAgentAutomationListCmd, c, nil, "--agent", "cost-reviewer", "--output", "json")
	require.NoError(t, err)
	var got cloudapitype.ListAgentAutomationsV2Response
	require.NoError(t, json.Unmarshal([]byte(stdout), &got))
	require.Len(t, got.Automations, 1)
	assert.Equal(t, "auto-2", got.Automations[0].ID)

	c = &mockAgentClient{agents: sampleAgents()}
	_, _, err = runAgentCmd(t, newAgentAutomationListCmd, c, nil, "--agent", "nope")
	assert.ErrorContains(t, err, `agent "nope" not found in organization acme`)
	assert.Empty(t, c.gotAutomationLists)
}

func TestAgentAutomationList_Empty(t *testing.T) {
	t.Parallel()

	stdout, stderr, err := runAgentCmd(t, newAgentAutomationListCmd, &mockAgentClient{}, nil)
	require.NoError(t, err)
	assert.Empty(t, stdout)
	assert.Equal(t, "No automations found. Create one with `pulumi agent automation new`.\n", stderr)

	stdout, _, err = runAgentCmd(t, newAgentAutomationListCmd, &mockAgentClient{}, nil, "--output", "json")
	require.NoError(t, err)
	assert.JSONEq(t, `{"automations": []}`, stdout)
}
