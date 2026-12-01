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
)

func TestAgentAutomationGet(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		automation string
		want       string
	}{
		{scheduledAutomation, "" +
			"ID:                auto-1\n" +
			"Name:              Weekly drift check\n" +
			"Status:            active\n" +
			"Agent:             drift-fixer\n" +
			"Schedule:          0 9 * * 1 (UTC)\n" +
			"Next run:          2026-12-07T09:00:00Z\n" +
			"Last run:          succeeded 2026-11-30T09:00:00Z\n" +
			"\n" +
			"Prompt:\n" +
			"Check for drift\n"},
		{webhookAutomation, "" +
			"ID:                auto-2\n" +
			"Name:              Investigate incidents\n" +
			"Status:            paused\n" +
			"Agent:             cost-reviewer\n" +
			"Trigger:           webhook (pagerduty)\n" +
			"Webhook URL:       https://api.pulumi.com/hook\n" +
			"Last delivery:     2026-10-16T15:47:35Z (accepted)\n" +
			"Quiet period:      60s\n" +
			"\n" +
			"Prompt:\n" +
			"Investigate this incident\n"},
		{stackOperationAutomation, "" +
			"ID:                auto-3\n" +
			"Name:              Explain failed updates\n" +
			"Status:            active\n" +
			"Agent:             deleted-agent\n" +
			"Trigger:           stack operation\n" +
			"Stacks:            web/prod\n" +
			"Operations:        update, refresh\n" +
			"Results:           failed\n" +
			"Quiet period:      30s\n" +
			"\n" +
			"Prompt:\n" +
			"Explain why the update failed\n"},
	} {
		c := &mockAgentClient{agents: sampleAgents(), automation: sampleAutomation(t, tc.automation)}
		stdout, _, err := runAgentCmd(t, newAgentAutomationGetCmd, c, nil, "auto")
		require.NoError(t, err)
		assert.Equal(t, tc.want, stdout)
	}
}

func TestAgentAutomationGetJSON(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents(), automation: sampleAutomation(t, webhookAutomation)}
	stdout, _, err := runAgentCmd(t, newAgentAutomationGetCmd, c, nil, "auto-2", "--output", "json")
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(stdout), &got))
	assert.Equal(t, "auto-2", got["id"])
	assert.Equal(t, "cost-reviewer", got["agentName"])
	assert.Equal(t, "pagerduty", got["trigger"].(map[string]any)["webhookPreset"])
	assert.Equal(t, "Investigate this incident", got["task"].(map[string]any)["message"].(map[string]any)["content"])
}

func TestAgentAutomationGetNotFound(t *testing.T) {
	t.Parallel()

	_, _, err := runAgentCmd(t, newAgentAutomationGetCmd, &mockAgentClient{err: notFound()}, nil, "auto-9")
	assert.EqualError(t, err, "automation auto-9 not found in organization acme; "+
		"list automations with `pulumi agent automation list`")
}
