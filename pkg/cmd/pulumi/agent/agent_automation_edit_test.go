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
	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
)

// An edit sends the whole automation back, with only what the flags change.
func TestAgentAutomationEdit(t *testing.T) {
	t.Parallel()

	const (
		scheduledTask = `{"message": {"type": "user_message", "timestamp": "0001-01-01T00:00:00Z",
			"entity_diff": {"add": [{"type": "stack", "name": "prod", "project": "web"}]},
			"content": "Check for drift"}, "approvalMode": "auto", "agentDefinitionId": "agent-1"}`
		webhookTask = `{"message": {"type": "user_message", "timestamp": "0001-01-01T00:00:00Z", "entity_diff": {},
			"content": "Investigate this incident"}, "agentDefinitionId": "agent-2"}`
		stackOperationTask = `{"message": {"type": "user_message", "timestamp": "0001-01-01T00:00:00Z",
			"entity_diff": {}, "content": "Explain why the update failed"}, "agentDefinitionId": "deleted-agent"}`
	)

	for _, tc := range []struct {
		name       string
		automation string
		args       []string
		want       string
	}{
		{
			"schedule", scheduledAutomation,
			[]string{"--schedule", "0 9 * * *", "--name", "Daily drift check"},
			`{"kind": "scheduled", "name": "Daily drift check", "task": ` + scheduledTask + `,
				"scheduleCron": "0 9 * * *"}`,
		},
		{
			"agent and prompt", scheduledAutomation,
			[]string{"--agent", "cost-reviewer", "--prompt", "Review costs"},
			`{"kind": "scheduled", "name": "Weekly drift check", "scheduleCron": "0 9 * * 1",
				"task": {"message": {"type": "user_message", "timestamp": "0001-01-01T00:00:00Z",
					"entity_diff": {"add": [{"type": "stack", "name": "prod", "project": "web"}]},
					"content": "Review costs"}, "approvalMode": "auto", "agentDefinitionId": "agent-2"}}`,
		},
		{
			"webhook quiet period", webhookAutomation,
			[]string{"--quiet-period", "300"},
			`{"kind": "triggered", "name": "Investigate incidents", "task": ` + webhookTask + `,
				"notificationTargets": [{"type": "slack", "channelID": "C123"}],
				"trigger": {"type": "webhook", "quietPeriodSeconds": 300, "webhookPreset": "pagerduty",
					"webhookSignatureScheme": "pagerduty_v3", "verifyWebhookSignature": true}}`,
		},
		{
			// The service chooses how to verify the events of the new kind of sender.
			"webhook sender", webhookAutomation,
			[]string{"--webhook", "datadog"},
			`{"kind": "triggered", "name": "Investigate incidents", "task": ` + webhookTask + `,
				"notificationTargets": [{"type": "slack", "channelID": "C123"}],
				"trigger": {"type": "webhook", "quietPeriodSeconds": 60, "webhookPreset": "datadog"}}`,
		},
		{
			"stack operation", stackOperationAutomation,
			[]string{"--operation", "destroy", "--result", "failed", "--result", "canceled"},
			`{"kind": "triggered", "name": "Explain failed updates", "task": ` + stackOperationTask + `,
				"trigger": {"type": "stack_operation", "quietPeriodSeconds": 30, "operations": ["destroy"],
					"results": ["failed", "canceled"], "stacks": [{"name": "prod", "routingProject": "web"}]}}`,
		},
		{
			"stacks and quiet period", stackOperationAutomation,
			[]string{"--stack", "acme/api/staging", "--quiet-period", "90"},
			`{"kind": "triggered", "name": "Explain failed updates", "task": ` + stackOperationTask + `,
				"trigger": {"type": "stack_operation", "quietPeriodSeconds": 90, "operations": ["update", "refresh"],
					"results": ["failed"], "stacks": [{"name": "staging", "routingProject": "api"}]}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			stagingStack := &backend.MockStackReference{
				NameV: tokens.MustParseStackName("staging"), ProjectV: "api", OrganizationV: "acme",
			}
			c := &mockAgentClient{
				agents: sampleAgents(), stack: stagingStack, automation: sampleAutomation(t, tc.automation),
			}
			_, stderr, err := runAgentCmd(t, newAgentAutomationEditCmd, c, nil, append([]string{"auto"}, tc.args...)...)
			require.NoError(t, err)
			assert.Equal(t, []string{"auto", c.automation.ID}, c.gotAutomationIDs)
			require.Len(t, c.gotAutomations, 1)
			assert.JSONEq(t, tc.want, c.gotAutomations[0])
			assert.Contains(t, stderr, "Updated automation ")
		})
	}
}

func TestAgentAutomationEditInvalid(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		automation string
		args       []string
		want       string
	}{
		{scheduledAutomation, []string{"--output", "json"}, "nothing to update: pass at least one flag to change"},
		{
			scheduledAutomation,
			[]string{"--webhook", "generic"},
			"--webhook doesn't apply to automation auto-1, which a schedule starts; " +
				"what starts an automation can't change kind",
		},
		{
			scheduledAutomation,
			[]string{"--quiet-period", "60"},
			"--quiet-period doesn't apply to automation auto-1, which a schedule starts",
		},
		{
			webhookAutomation,
			[]string{"--operation", "update"},
			"--operation doesn't apply to automation auto-2, which a webhook starts",
		},
		{
			stackOperationAutomation,
			[]string{"--schedule", "0 9 * * 1"},
			"--schedule doesn't apply to automation auto-3, which stack operations start",
		},
		{webhookAutomation, []string{"--webhook", "fax"}, `invalid --webhook "fax": expected one of generic`},
		{stackOperationAutomation, []string{"--result", "ok"}, `invalid --result "ok": expected one of succeeded`},
		{scheduledAutomation, []string{"--agent", "nope"}, `agent "nope" not found in organization acme`},
		{scheduledAutomation, []string{"--name", " "}, "--name can't be empty"},
		{scheduledAutomation, []string{"--schedule", ""}, "--schedule can't be empty"},
		{webhookAutomation, []string{"--quiet-period", "0"}, "invalid --quiet-period 0: expected 1 to 3600"},
	} {
		c := &mockAgentClient{agents: sampleAgents(), automation: sampleAutomation(t, tc.automation)}
		_, _, err := runAgentCmd(t, newAgentAutomationEditCmd, c, nil, append([]string{"auto"}, tc.args...)...)
		assert.ErrorContains(t, err, tc.want)
		assert.Empty(t, c.gotAutomations)
	}

	c := &mockAgentClient{err: notFound()}
	_, _, err := runAgentCmd(t, newAgentAutomationEditCmd, c, nil, "auto-9", "--name", "x")
	assert.ErrorContains(t, err, "automation auto-9 not found in organization acme")

	c = &mockAgentClient{
		automation: sampleAutomation(t, scheduledAutomation),
		writeErr:   &apitype.ErrorResponse{Code: http.StatusBadRequest, Message: "invalid cron expression"},
	}
	_, _, err = runAgentCmd(t, newAgentAutomationEditCmd, c, nil, "auto-1", "--schedule", "soon")
	assert.Equal(t, cmdCmd.ConfigurationError{Message: "[400] invalid cron expression"}, err)

	c = &mockAgentClient{automation: sampleAutomation(t, scheduledAutomation)}
	_, _, err = runAgentCmd(t, newAgentAutomationEditCmd, c, nil, "auto-1")
	assert.Equal(t, cmdCmd.ConfigurationError{Message: "nothing to update: pass at least one flag to change"}, err)
}
