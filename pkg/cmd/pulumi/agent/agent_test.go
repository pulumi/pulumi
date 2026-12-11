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

// mockAgentClient serves agents, the role role-1, pages of tasks in order, one task and its events, and records what
// it's asked for.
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

	gotOrg       string
	gotCreated   []cloudapitype.CreateAgentDefinitionRequest
	gotUpdated   map[string]cloudapitype.CreateAgentDefinitionRequest
	gotDeleted   []string
	gotTasks     []startedTaskRequest
	gotTaskLists []client.ListAgentTasksOptions
	gotEvents    []any
	gotTaskIDs   []string
	gotStackRef  string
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
