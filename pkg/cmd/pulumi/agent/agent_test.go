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
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	"github.com/pulumi/pulumi/pkg/v3/backend"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	esc_client "github.com/pulumi/pulumi/pkg/v3/cmd/esc/cli/client"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

// mockAgentClient serves its fields, has only the role role-1, and records what it's asked for.
type mockAgentClient struct {
	agents    []cloudapitype.AgentDefinition
	taskPages []cloudapitype.ListAgentTasksResponse
	task      cloudapitype.AgentTask
	events    []apitype.AgentConsoleEvent
	stack     backend.StackReference
	// err fails every call. writeErr fails only the calls that change something, and agentsErr only the listing of
	// agents.
	err       error
	writeErr  error
	agentsErr error

	automationPages []cloudapitype.ListAgentAutomationsV2Response
	automation      cloudapitype.AgentAutomationV2

	gotOrg       string
	gotCreated   []cloudapitype.CreateAgentDefinitionRequest
	gotUpdated   map[string]cloudapitype.CreateAgentDefinitionRequest
	gotDeleted   []string
	gotTasks     []startedTaskRequest
	gotTaskLists []client.ListAgentTasksOptions
	gotEvents    []any
	gotTaskIDs   []string
	gotStackRef  string
	// gotAutomations are the requests that created or updated an automation, as JSON.
	gotAutomations        []string
	gotAutomationLists    []string
	gotAutomationsDeleted []string
	// gotAutomationIDs are the IDs of the automations that were read or updated.
	gotAutomationIDs []string
}

type startedTaskRequest struct {
	prompt, stack, project string
	opts                   client.CreateNeoTaskOptions
}

func (m *mockAgentClient) ListAgentDefinitions(
	_ context.Context, org string,
) (cloudapitype.ListAgentDefinitionsResponse, error) {
	m.gotOrg = org
	return cloudapitype.ListAgentDefinitionsResponse{Definitions: m.agents}, cmp.Or(m.agentsErr, m.err)
}

func (m *mockAgentClient) CreateAgentDefinition(
	_ context.Context, org string, req cloudapitype.CreateAgentDefinitionRequest,
) (cloudapitype.AgentDefinition, error) {
	m.gotOrg = org
	m.gotCreated = append(m.gotCreated, req)
	return cloudapitype.AgentDefinition{ID: "agent-new", Name: req.Name}, cmp.Or(m.writeErr, m.err)
}

func (m *mockAgentClient) UpdateAgentDefinition(
	_ context.Context, org, id string, req cloudapitype.CreateAgentDefinitionRequest,
) (cloudapitype.AgentDefinition, error) {
	m.gotOrg = org
	m.gotUpdated = map[string]cloudapitype.CreateAgentDefinitionRequest{id: req}
	return cloudapitype.AgentDefinition{ID: id, Name: req.Name}, cmp.Or(m.writeErr, m.err)
}

func (m *mockAgentClient) DeleteAgentDefinition(_ context.Context, org, id string) error {
	m.gotOrg = org
	m.gotDeleted = append(m.gotDeleted, id)
	return cmp.Or(m.writeErr, m.err)
}

func (m *mockAgentClient) GetOrgRole(_ context.Context, org, id string) (apitype.Role, error) {
	m.gotOrg = org
	if id != "role-1" {
		return apitype.Role{}, notFound()
	}
	return apitype.Role{ID: id, Name: "Reader"}, m.err
}

func (m *mockAgentClient) ListAgentAutomations(
	_ context.Context, org, token string,
) (cloudapitype.ListAgentAutomationsV2Response, error) {
	m.gotOrg = org
	m.gotAutomationLists = append(m.gotAutomationLists, token)
	if m.err != nil || len(m.automationPages) < len(m.gotAutomationLists) {
		return cloudapitype.ListAgentAutomationsV2Response{}, m.err
	}
	return m.automationPages[len(m.gotAutomationLists)-1], nil
}

func (m *mockAgentClient) GetAgentAutomation(
	_ context.Context, org, id string,
) (cloudapitype.AgentAutomationV2, error) {
	m.gotOrg = org
	m.gotAutomationIDs = append(m.gotAutomationIDs, id)
	return m.automation, m.err
}

// saveAutomation records a request, and answers with the automation that the mock serves.
func (m *mockAgentClient) saveAutomation(
	org string, req cloudapitype.CreateAgentAutomationV2Request,
) (cloudapitype.AgentAutomationV2, error) {
	m.gotOrg = org
	body, err := json.Marshal(req)
	if err != nil {
		return cloudapitype.AgentAutomationV2{}, err
	}
	m.gotAutomations = append(m.gotAutomations, string(body))
	return m.automation, cmp.Or(m.writeErr, m.err)
}

func (m *mockAgentClient) CreateAgentAutomation(
	_ context.Context, org string, req cloudapitype.CreateAgentAutomationV2Request,
) (cloudapitype.AgentAutomationV2, error) {
	return m.saveAutomation(org, req)
}

func (m *mockAgentClient) UpdateAgentAutomation(
	_ context.Context, org, id string, req cloudapitype.CreateAgentAutomationV2Request,
) (cloudapitype.AgentAutomationV2, error) {
	m.gotAutomationIDs = append(m.gotAutomationIDs, id)
	return m.saveAutomation(org, req)
}

func (m *mockAgentClient) DeleteAgentAutomation(_ context.Context, org, id string) error {
	m.gotOrg = org
	m.gotAutomationsDeleted = append(m.gotAutomationsDeleted, id)
	return cmp.Or(m.writeErr, m.err)
}

func (m *mockAgentClient) CreateNeoTask(
	_ context.Context, org, prompt, stack, project string, opts client.CreateNeoTaskOptions,
) (*client.NeoTaskResponse, error) {
	m.gotOrg = org
	m.gotTasks = append(m.gotTasks, startedTaskRequest{prompt, stack, project, opts})
	return &client.NeoTaskResponse{TaskID: "task-new"}, cmp.Or(m.writeErr, m.err)
}

func (m *mockAgentClient) ListAgentTasks(
	_ context.Context, org string, opts client.ListAgentTasksOptions,
) (cloudapitype.ListAgentTasksResponse, error) {
	m.gotOrg = org
	m.gotTaskLists = append(m.gotTaskLists, opts)
	if m.err != nil || len(m.taskPages) < len(m.gotTaskLists) {
		return cloudapitype.ListAgentTasksResponse{}, m.err
	}
	return m.taskPages[len(m.gotTaskLists)-1], nil
}

func (m *mockAgentClient) GetAgentTask(_ context.Context, org, id string) (cloudapitype.AgentTask, error) {
	m.gotOrg = org
	m.gotTaskIDs = append(m.gotTaskIDs, id)
	return m.task, m.err
}

func (m *mockAgentClient) GetNeoTaskEvents(
	_ context.Context, org, id string,
) ([]apitype.AgentConsoleEvent, string, error) {
	m.gotOrg = org
	m.gotTaskIDs = append(m.gotTaskIDs, id)
	return m.events, "", m.err
}

func (m *mockAgentClient) PostNeoTaskUserEvent(_ context.Context, org, id string, body any) error {
	m.gotOrg = org
	m.gotTaskIDs = append(m.gotTaskIDs, id)
	m.gotEvents = append(m.gotEvents, body)
	return cmp.Or(m.writeErr, m.err)
}

func (m *mockAgentClient) URL() string { return "https://api.pulumi.com" }

func (m *mockAgentClient) ParseStackReference(s string) (backend.StackReference, error) {
	m.gotStackRef = s
	return m.stack, nil
}

// The sample automations are the three kinds, as Pulumi Cloud returns them. An edit sends each one's task back.
const (
	scheduledTask = `{"message": {"type": "user_message", "timestamp": "0001-01-01T00:00:00Z",
		"entity_diff": {"add": [{"type": "stack", "name": "prod", "project": "web"}]},
		"content": "Check for drift"}, "approvalMode": "auto", "agentDefinitionId": "agent-1"}`
	webhookTask = `{"message": {"type": "user_message", "timestamp": "0001-01-01T00:00:00Z", "entity_diff": {},
		"content": "Investigate this incident"}, "agentDefinitionId": "agent-2"}`
	stackOperationTask = `{"message": {"type": "user_message", "timestamp": "0001-01-01T00:00:00Z",
		"entity_diff": {}, "content": "Explain why the update failed"}, "agentDefinitionId": "deleted-agent"}`

	scheduledAutomation = `{"kind": "scheduled", "id": "auto-1", "name": "Weekly drift check",
		"asyncTriggerType": "scheduled", "paused": false, "notificationTargets": [],
		"task": ` + scheduledTask + `,
		"scheduleCron": "0 9 * * 1", "nextExecution": "2026-12-07T09:00:00Z", "lastRunStatus": "succeeded",
		"lastExecuted": "2026-11-30T09:00:00Z"}`
	webhookAutomation = `{"kind": "triggered", "id": "auto-2", "name": "Investigate incidents",
		"asyncTriggerType": "external_signal", "paused": true,
		"notificationTargets": [{"type": "slack", "channelID": "C123"}],
		"task": ` + webhookTask + `,
		"trigger": {"type": "webhook", "quietPeriodSeconds": 60, "webhookURL": "https://api.pulumi.com/hook",
			"webhookPreset": "pagerduty", "webhookSignatureScheme": "pagerduty_v3", "verifyWebhookSignature": true,
			"webhookSignatureConfigured": true, "lastWebhookDeliveryStatus": "accepted",
			"lastWebhookDeliveryAt": "2026-10-16T15:47:35Z"}}`
	stackOperationAutomation = `{"kind": "triggered", "id": "auto-3", "name": "Explain failed updates",
		"asyncTriggerType": "external_signal", "paused": false, "notificationTargets": [],
		"task": ` + stackOperationTask + `,
		"trigger": {"type": "stack_operation", "quietPeriodSeconds": 30, "operations": ["update", "refresh"],
			"results": ["failed"], "stacks": [{"name": "prod", "routingProject": "web"}]}}`
)

func sampleAutomation(t *testing.T, automation string) cloudapitype.AgentAutomationV2 {
	t.Helper()
	var a cloudapitype.AgentAutomationV2
	require.NoError(t, json.Unmarshal([]byte(automation), &a))
	return a
}

// runAgentCmd runs an agent subcommand against the mock, in the organization acme unless --org is passed.
func runAgentCmd(
	t *testing.T, newCmd func(agentClientFactory) *cobra.Command, c *mockAgentClient, stdin io.Reader, args ...string,
) (string, string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := newCmd(func(_ context.Context, orgFlag string) (agentClients, string, error) {
		return agentClients{c, c}, cmp.Or(orgFlag, "acme"), nil
	})
	cmd.SetArgs(args)
	cmd.SetIn(stdin)
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	err := cmd.ExecuteContext(t.Context())
	return stdout.String(), stderr.String(), err
}

func sampleAgents() []cloudapitype.AgentDefinition {
	return []cloudapitype.AgentDefinition{
		{
			ID:                  "agent-1",
			Name:                "drift-fixer",
			DisplayName:         "Drift Fixer",
			Purpose:             "Fixes drift",
			PermissionMode:      cloudapitype.NeoPermissionModeReadOnly,
			Avatar:              new("wrench"),
			RoleID:              new("role-1"),
			CustomInstructions:  "Open a pull request for each fix.\n",
			EnabledIntegrations: []cloudapitype.AgentTaskIntegrationRef{{ID: "honeycomb"}, {ID: "datadog"}},
			ApprovalMode:        cloudapitype.NeoApprovalModeManual,
			TaskCounts:          cloudapitype.AgentDefinitionTaskCounts{Total: 12, Running: 3},
		},
		{
			ID:           "agent-2",
			Name:         "cost-reviewer",
			DisplayName:  "cost-reviewer",
			PausedAt:     new("2026-11-20T09:00:00Z"),
			PausedReason: new("Too noisy"),
		},
	}
}

func notFound() error {
	return &apitype.ErrorResponse{Code: http.StatusNotFound, Message: "not found"}
}

func TestFindAgent(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents()}

	byName, err := findAgent(t.Context(), c, "acme", "cost-reviewer")
	require.NoError(t, err)
	assert.Equal(t, "agent-2", byName.ID)

	byID, err := findAgent(t.Context(), c, "acme", "agent-1")
	require.NoError(t, err)
	assert.Equal(t, "drift-fixer", byID.Name)

	_, err = findAgent(t.Context(), c, "acme", "nope")
	assert.EqualError(t, err,
		`agent "nope" not found in organization acme; list agents with `+"`pulumi agent list`")
}

func TestAgentClientFactory(t *testing.T) {
	t.Parallel()

	factory := func(be backend.Backend) agentClientFactory {
		return newAgentClientFactory(&pkgWorkspace.MockContext{}, &cmdBackend.MockLoginManager{
			LoginF: func(
				context.Context, pkgWorkspace.Context, diag.Sink,
				string, *workspace.Project, bool, bool, colors.Colorization, ...cmdBackend.LoginOption,
			) (backend.Backend, error) {
				return be, nil
			},
		})
	}
	cloud := func(defaultOrg string) backend.Backend {
		return &httpstate.MockHTTPBackend{
			MockBackend: backend.MockBackend{
				GetDefaultOrgF: func(context.Context) (string, error) { return defaultOrg, nil },
				CurrentUserF: func() (string, []string, *workspace.TokenInformation, error) {
					return "alice", []string{"acme", "other-org"}, nil, nil
				},
			},
			FClient:    func() *client.Client { return client.NewClient("https://api.pulumi.com", "", false, nil) },
			FESCClient: func() esc_client.Client { return nil },
		}
	}

	for _, tc := range []struct {
		be         backend.Backend
		orgFlag    string
		want, fail string
	}{
		{be: cloud("acme"), want: "acme"},
		{be: cloud("acme"), orgFlag: "other-org", want: "other-org"},
		{be: cloud(""), want: "alice"},
		{be: cloud("acme"), orgFlag: "stranger", fail: "user alice is not a member of organization stranger"},
		{be: &backend.MockBackend{}, fail: "agents require the Pulumi Cloud backend; run `pulumi login`"},
	} {
		_, org, err := factory(tc.be)(t.Context(), tc.orgFlag)
		if tc.fail != "" {
			assert.EqualError(t, err, tc.fail)
			continue
		}
		require.NoError(t, err)
		assert.Equal(t, tc.want, org)
	}
}
