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

// newTask is the task of an automation that `new` creates for the drift-fixer sample agent.
const newTask = `{"message": {"type": "user_message", "timestamp": "0001-01-01T00:00:00Z", "entity_diff": {},
	"content": "Check for drift"}, "agentDefinitionId": "agent-1"}`

var newAutomationArgs = []string{"--name", "Drift check", "--agent", "drift-fixer", "--prompt", "Check for drift"}

func TestAgentAutomationNewSchedule(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents(), automation: sampleAutomation(t, scheduledAutomation)}
	stdout, stderr, err := runAgentCmd(t, newAgentAutomationNewCmd, c, nil,
		append(newAutomationArgs, "--schedule", "0 9 * * 1")...)
	require.NoError(t, err)
	assert.Equal(t, "acme", c.gotOrg)
	require.Len(t, c.gotAutomations, 1)
	assert.JSONEq(t, `{"kind": "scheduled", "name": "Drift check", "task": `+newTask+`, "scheduleCron": "0 9 * * 1"}`,
		c.gotAutomations[0])
	assert.Equal(t, "Created automation Weekly drift check (auto-1) in organization acme\n", stderr)
	assert.Contains(t, stdout, "Schedule:          0 9 * * 1 (UTC)\n")
}

func TestAgentAutomationNewWebhook(t *testing.T) {
	t.Parallel()

	created := `{"kind": "triggered", "id": "auto-4", "name": "Drift check", "task": ` + newTask + `,
		"trigger": {"type": "webhook", "quietPeriodSeconds": 30, "webhookURL": "https://api.pulumi.com/hook",
			"webhookPreset": "datadog", "webhookSecret": "s3cret"}}`
	c := &mockAgentClient{agents: sampleAgents(), automation: sampleAutomation(t, created)}
	stdout, _, err := runAgentCmd(t, newAgentAutomationNewCmd, c, nil,
		append(newAutomationArgs, "--webhook", "datadog")...)
	require.NoError(t, err)
	require.Len(t, c.gotAutomations, 1)
	assert.JSONEq(t, `{"kind": "triggered", "name": "Drift check", "task": `+newTask+`,
		"trigger": {"type": "webhook", "quietPeriodSeconds": 30, "webhookPreset": "datadog"}}`, c.gotAutomations[0])
	assert.Contains(t, stdout, "Webhook URL:       https://api.pulumi.com/hook\n")
	assert.Contains(t, stdout, "Webhook secret:    s3cret (shown only once)\n")
}

func TestAgentAutomationNewStackOperation(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{
		agents: sampleAgents(), stack: prodStack("acme"), automation: sampleAutomation(t, stackOperationAutomation),
	}
	_, _, err := runAgentCmd(t, newAgentAutomationNewCmd, c, nil, append(newAutomationArgs, "--stack-operation",
		"--stack", "prod", "--operation", "update", "--operation", "refresh", "--result", "failed",
		"--quiet-period", "120")...)
	require.NoError(t, err)
	require.Len(t, c.gotAutomations, 1)
	assert.JSONEq(t, `{"kind": "triggered", "name": "Drift check", "task": `+newTask+`,
		"trigger": {"type": "stack_operation", "quietPeriodSeconds": 120, "operations": ["update", "refresh"],
			"results": ["failed"], "stacks": [{"name": "prod", "routingProject": "web"}]}}`, c.gotAutomations[0])
}

func TestAgentAutomationNewInvalid(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--agent", "drift-fixer", "--prompt", "x", "--schedule", "0 9 * * 1"}, "--name is required"},
		{[]string{"--name", "x", "--prompt", "x", "--schedule", "0 9 * * 1"}, "--agent is required"},
		{[]string{"--name", "x", "--agent", "drift-fixer", "--schedule", "0 9 * * 1"}, "--prompt is required"},
		{newAutomationArgs, "pass one of --schedule, --webhook, or --stack-operation to choose what starts the tasks"},
		{append(newAutomationArgs, "--schedule", "0 9 * * 1", "--webhook", "generic"), "none of the others can be"},
		{append(newAutomationArgs, "--schedule", "0 9 * * 1", "--stack", "prod"), "--stack needs --stack-operation"},
		{append(newAutomationArgs, "--webhook", "generic", "--result", "failed"), "--result needs --stack-operation"},
		{
			append(newAutomationArgs, "--schedule", "0 9 * * 1", "--quiet-period", "60"),
			"--quiet-period doesn't apply to --schedule",
		},
		{
			append(newAutomationArgs, "--webhook", "carrier-pigeon"),
			`invalid --webhook "carrier-pigeon": expected one of generic, pagerduty, datadog, honeycomb, sentry`,
		},
		{
			append(newAutomationArgs, "--stack-operation", "--stack", "prod", "--result", "failed",
				"--operation", "deploy"),
			`invalid --operation "deploy": expected one of update, preview, refresh, destroy, import, rename, ` +
				`detect-drift, remediate-drift`,
		},
		{
			append(newAutomationArgs, "--stack-operation", "--stack", "prod", "--operation", "update", "--result", "ok"),
			`invalid --result "ok": expected one of succeeded, failed, canceled`,
		},
		{
			append(newAutomationArgs, "--stack-operation", "--stack", "other/web/prod", "--operation", "update",
				"--result", "failed"),
			"stack other/web/prod belongs to organization other, not acme; pass --org other",
		},
		{
			append(newAutomationArgs, "--stack-operation", "--stack", "prod", "--operation", "update"),
			"--stack-operation needs at least one --result",
		},
		{append(newAutomationArgs, "--schedule", " "), "--schedule can't be empty"},
		{
			append(newAutomationArgs, "--webhook", "generic", "--quiet-period", "3601"),
			"invalid --quiet-period 3601: expected 1 to 3600",
		},
		{
			[]string{"--name", "x", "--agent", "nope", "--prompt", "x", "--schedule", "0 9 * * 1"},
			`agent "nope" not found in organization acme`,
		},
	} {
		c := &mockAgentClient{agents: sampleAgents(), stack: prodStack("other")}
		_, _, err := runAgentCmd(t, newAgentAutomationNewCmd, c, nil, tc.args...)
		assert.ErrorContains(t, err, tc.want)
		assert.Empty(t, c.gotAutomations)
	}
}

// The service validates the schedule and the trigger, so its 400 is an invalid invocation.
func TestAgentAutomationNewRejected(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{
		agents:   sampleAgents(),
		writeErr: &apitype.ErrorResponse{Code: http.StatusBadRequest, Message: "invalid cron expression"},
	}
	_, _, err := runAgentCmd(t, newAgentAutomationNewCmd, c, nil, append(newAutomationArgs, "--schedule", "soon")...)
	assert.Equal(t, cmdCmd.ConfigurationError{Message: "[400] invalid cron expression"}, err)
}
