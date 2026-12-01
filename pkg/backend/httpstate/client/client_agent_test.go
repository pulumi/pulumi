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

package client

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
)

// recordedRequest is what a test server saw of the one request it served.
type recordedRequest struct {
	method, path, query, body string
}

// newRecordingServer serves response to every request, and records the last one.
func newRecordingServer(t *testing.T, response string) (*httptest.Server, *recordedRequest) {
	t.Helper()
	got := &recordedRequest{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		*got = recordedRequest{r.Method, r.URL.EscapedPath(), r.URL.RawQuery, string(body)}
		w.Header().Set("Content-Type", "application/json")
		_, err = w.Write([]byte(response))
		require.NoError(t, err)
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

func TestAgentDefinitions(t *testing.T) {
	t.Parallel()

	const definition = `{"id": "agent-1", "name": "drift-fixer", "displayName": "drift-fixer", "roleId": "role-1",
		"enabledIntegrations": [], "taskCounts": {"total": 12, "running": 3}}`
	want := cloudapitype.AgentDefinition{
		ID:                  "agent-1",
		Name:                "drift-fixer",
		DisplayName:         "drift-fixer",
		RoleID:              new("role-1"),
		EnabledIntegrations: []cloudapitype.AgentTaskIntegrationRef{},
		TaskCounts:          cloudapitype.AgentDefinitionTaskCounts{Total: 12, Running: 3},
	}
	req := cloudapitype.CreateAgentDefinitionRequest{
		Name:                "drift-fixer",
		EnabledIntegrations: []cloudapitype.AgentTaskIntegrationRef{},
	}

	t.Run("list", func(t *testing.T) {
		t.Parallel()

		srv, got := newRecordingServer(t, `{"definitions": [`+definition+`]}`)
		resp, err := newMockClient(srv).ListAgentDefinitions(t.Context(), "my org")
		require.NoError(t, err)
		assert.Equal(t, recordedRequest{method: http.MethodGet, path: "/api/preview/agents/my%20org/definitions"}, *got)
		assert.Equal(t, []cloudapitype.AgentDefinition{want}, resp.Definitions)
	})

	// A request sends an empty list of integrations, which enables none, but not a missing one, which enables all.
	t.Run("create", func(t *testing.T) {
		t.Parallel()

		srv, got := newRecordingServer(t, definition)
		created, err := newMockClient(srv).CreateAgentDefinition(t.Context(), "acme", req)
		require.NoError(t, err)
		assert.Equal(t, http.MethodPost, got.method)
		assert.Equal(t, "/api/preview/agents/acme/definitions", got.path)
		assert.JSONEq(t, `{"name": "drift-fixer", "enabledIntegrations": []}`, got.body)
		assert.Equal(t, want, created)
	})

	t.Run("update", func(t *testing.T) {
		t.Parallel()

		srv, got := newRecordingServer(t, definition)
		updated, err := newMockClient(srv).UpdateAgentDefinition(t.Context(), "acme", "agent-1",
			cloudapitype.CreateAgentDefinitionRequest{Name: "drift-fixer"})
		require.NoError(t, err)
		assert.Equal(t, http.MethodPut, got.method)
		assert.Equal(t, "/api/preview/agents/acme/definitions/agent-1", got.path)
		assert.JSONEq(t, `{"name": "drift-fixer"}`, got.body)
		assert.Equal(t, want, updated)
	})

	t.Run("delete", func(t *testing.T) {
		t.Parallel()

		srv, got := newRecordingServer(t, "")
		require.NoError(t, newMockClient(srv).DeleteAgentDefinition(t.Context(), "acme", "agent-1"))
		assert.Equal(t, recordedRequest{
			method: http.MethodDelete, path: "/api/preview/agents/acme/definitions/agent-1",
		}, *got)
	})

	t.Run("errors", func(t *testing.T) {
		t.Parallel()

		srv := newMockServer(http.StatusForbidden, `{"code": 403, "message": "forbidden"}`)
		defer srv.Close()
		c := newMockClient(srv)

		_, err := c.ListAgentDefinitions(t.Context(), "acme")
		assert.EqualError(t, err, "listing agents: [403] forbidden")
		_, err = c.CreateAgentDefinition(t.Context(), "acme", req)
		assert.EqualError(t, err, "creating agent: [403] forbidden")
		_, err = c.UpdateAgentDefinition(t.Context(), "acme", "agent-1", req)
		assert.EqualError(t, err, "updating agent: [403] forbidden")
		err = c.DeleteAgentDefinition(t.Context(), "acme", "agent-1")
		assert.EqualError(t, err, "removing agent: [403] forbidden")
	})
}

func TestAgentTasks(t *testing.T) {
	t.Parallel()

	const task = `{"id": "task-1", "name": "Fix drift", "status": "idle", "agentDefinitionId": "agent-1",
		"createdAt": "2026-11-18T09:00:00Z", "createdBy": {"githubLogin": "alice"},
		"entities": [{"type": "stack", "name": "prod", "project": "web"}]}`
	assertTask := func(t *testing.T, got cloudapitype.AgentTask) {
		t.Helper()
		assert.Equal(t, "task-1", got.ID)
		assert.Equal(t, cloudapitype.AgentTaskStatusIdle, got.Status)
		assert.Equal(t, new("agent-1"), got.AgentDefinitionID)
		require.Len(t, got.Entities, 1)
		stack, ok := got.Entities[0].(cloudapitype.AgentEntityStack)
		require.True(t, ok)
		assert.Equal(t, "web/prod", stack.Project()+"/"+stack.Name())
	}

	t.Run("list", func(t *testing.T) {
		t.Parallel()

		srv, got := newRecordingServer(t, `{"tasks": [`+task+`], "continuationToken": "next"}`)
		resp, err := newMockClient(srv).ListAgentTasks(t.Context(), "acme", ListAgentTasksOptions{})
		require.NoError(t, err)
		assert.Equal(t, recordedRequest{method: http.MethodGet, path: "/api/preview/agents/acme/tasks"}, *got)
		assert.Equal(t, new("next"), resp.ContinuationToken)
		require.Len(t, resp.Tasks, 1)
		assertTask(t, resp.Tasks[0])
	})

	t.Run("list for an agent", func(t *testing.T) {
		t.Parallel()

		srv, got := newRecordingServer(t, `{"tasks": []}`)
		resp, err := newMockClient(srv).ListAgentTasks(t.Context(), "acme",
			ListAgentTasksOptions{AgentDefinitionID: "agent-1", ContinuationToken: "next"})
		require.NoError(t, err)
		assert.Equal(t, "agentDefinitionId=agent-1&continuationToken=next", got.query)
		assert.Empty(t, resp.Tasks)
		assert.Nil(t, resp.ContinuationToken)
	})

	t.Run("get", func(t *testing.T) {
		t.Parallel()

		srv, got := newRecordingServer(t, task)
		resp, err := newMockClient(srv).GetAgentTask(t.Context(), "acme", "task-1")
		require.NoError(t, err)
		assert.Equal(t, recordedRequest{method: http.MethodGet, path: "/api/preview/agents/acme/tasks/task-1"}, *got)
		assertTask(t, resp)
	})

	t.Run("errors", func(t *testing.T) {
		t.Parallel()

		srv := newMockServer(http.StatusNotFound, `{"code": 404, "message": "task not found"}`)
		defer srv.Close()
		c := newMockClient(srv)

		_, err := c.ListAgentTasks(t.Context(), "acme", ListAgentTasksOptions{})
		assert.EqualError(t, err, "listing agent tasks: [404] task not found")
		_, err = c.GetAgentTask(t.Context(), "acme", "task-1")
		assert.EqualError(t, err, "getting agent task: [404] task not found")
	})
}

// A task runs as an agent when it's created with that agent's ID, and as Neo without one.
func TestCreateNeoTaskAsAgent(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		agentID string
		want    any
	}{
		{"agent-1", "agent-1"},
		{"", nil},
	} {
		srv, got := newRecordingServer(t, `{"taskId": "task-1"}`)
		resp, err := newMockClient(srv).CreateNeoTask(t.Context(), "acme", "Fix the drift", "prod", "web",
			CreateNeoTaskOptions{AgentDefinitionID: tc.agentID})
		require.NoError(t, err)
		assert.Equal(t, "task-1", resp.TaskID)

		var body map[string]any
		require.NoError(t, json.Unmarshal([]byte(got.body), &body))
		assert.Equal(t, tc.want, body["agentDefinitionId"])
	}
}

func TestAgentAutomations(t *testing.T) {
	t.Parallel()

	const automation = `{"kind": "triggered", "id": "auto-1", "name": "Investigate alerts", "paused": true,
		"asyncTriggerType": "external_signal", "notificationTargets": [{"type": "slack", "channelID": "C123"}],
		"task": {"message": {"type": "user_message", "content": "Investigate this alert"},
			"agentDefinitionId": "agent-1"},
		"trigger": {"type": "webhook", "quietPeriodSeconds": 60, "webhookURL": "https://api.pulumi.com/hook",
			"webhookPreset": "datadog", "webhookSecret": "s3cret"}}`
	assertAutomation := func(t *testing.T, got cloudapitype.AgentAutomationV2) {
		t.Helper()
		assert.Equal(t, "auto-1", got.ID)
		assert.True(t, got.Paused)
		assert.Equal(t, new("agent-1"), got.Task.AgentDefinitionID)
		assert.Equal(t, "Investigate this alert", got.Task.Message.Content())
		require.Len(t, got.NotificationTargets, 1)
		webhook, ok := got.Trigger.(cloudapitype.AgentAutomationWebhookTrigger)
		require.True(t, ok)
		assert.Equal(t, cloudapitype.AgentWebhookPresetDatadog, webhook.WebhookPreset())
		assert.Equal(t, new("s3cret"), webhook.WebhookSecret())
	}
	req := cloudapitype.CreateScheduledAgentAutomationV2RequestBuilder{
		CreateAgentAutomationV2RequestBuilder: cloudapitype.CreateAgentAutomationV2RequestBuilder{
			Name: "Weekly drift check",
			Task: cloudapitype.CreateAgentTaskRequest{AgentDefinitionID: new("agent-1")},
		},
		ScheduleCron: "0 9 * * 1",
	}.Build()
	const reqBody = `{"kind": "scheduled", "name": "Weekly drift check", "task": {"agentDefinitionId": "agent-1"},
		"scheduleCron": "0 9 * * 1"}`

	t.Run("list", func(t *testing.T) {
		t.Parallel()

		srv, got := newRecordingServer(t, `{"automations": [`+automation+`], "continuationToken": "next"}`)
		resp, err := newMockClient(srv).ListAgentAutomations(t.Context(), "acme", "")
		require.NoError(t, err)
		assert.Equal(t, recordedRequest{method: http.MethodGet, path: "/api/v2/agents/acme/automations"}, *got)
		assert.Equal(t, new("next"), resp.ContinuationToken)
		require.Len(t, resp.Automations, 1)
		assertAutomation(t, resp.Automations[0])

		_, err = newMockClient(srv).ListAgentAutomations(t.Context(), "acme", "next")
		require.NoError(t, err)
		assert.Equal(t, "continuationToken=next", got.query)
	})

	t.Run("get", func(t *testing.T) {
		t.Parallel()

		srv, got := newRecordingServer(t, automation)
		resp, err := newMockClient(srv).GetAgentAutomation(t.Context(), "acme", "auto-1")
		require.NoError(t, err)
		assert.Equal(t, recordedRequest{method: http.MethodGet, path: "/api/v2/agents/acme/automations/auto-1"}, *got)
		assertAutomation(t, resp)
	})

	t.Run("create", func(t *testing.T) {
		t.Parallel()

		srv, got := newRecordingServer(t, automation)
		resp, err := newMockClient(srv).CreateAgentAutomation(t.Context(), "acme", req)
		require.NoError(t, err)
		assert.Equal(t, http.MethodPost, got.method)
		assert.Equal(t, "/api/v2/agents/acme/automations", got.path)
		assert.JSONEq(t, reqBody, got.body)
		assertAutomation(t, resp)
	})

	t.Run("update", func(t *testing.T) {
		t.Parallel()

		srv, got := newRecordingServer(t, automation)
		resp, err := newMockClient(srv).UpdateAgentAutomation(t.Context(), "acme", "auto-1", req)
		require.NoError(t, err)
		assert.Equal(t, http.MethodPatch, got.method)
		assert.Equal(t, "/api/v2/agents/acme/automations/auto-1", got.path)
		assert.JSONEq(t, reqBody, got.body)
		assertAutomation(t, resp)
	})

	t.Run("delete", func(t *testing.T) {
		t.Parallel()

		srv, got := newRecordingServer(t, "")
		require.NoError(t, newMockClient(srv).DeleteAgentAutomation(t.Context(), "acme", "auto-1"))
		assert.Equal(t, recordedRequest{method: http.MethodDelete, path: "/api/v2/agents/acme/automations/auto-1"}, *got)
	})

	t.Run("errors", func(t *testing.T) {
		t.Parallel()

		srv := newMockServer(http.StatusNotFound, `{"code": 404, "message": "automation not found"}`)
		defer srv.Close()
		c := newMockClient(srv)

		_, err := c.ListAgentAutomations(t.Context(), "acme", "")
		assert.EqualError(t, err, "listing agent automations: [404] automation not found")
		_, err = c.GetAgentAutomation(t.Context(), "acme", "auto-1")
		assert.EqualError(t, err, "getting agent automation: [404] automation not found")
		_, err = c.CreateAgentAutomation(t.Context(), "acme", req)
		assert.EqualError(t, err, "creating agent automation: [404] automation not found")
		_, err = c.UpdateAgentAutomation(t.Context(), "acme", "auto-1", req)
		assert.EqualError(t, err, "updating agent automation: [404] automation not found")
		err = c.DeleteAgentAutomation(t.Context(), "acme", "auto-1")
		assert.EqualError(t, err, "deleting agent automation: [404] automation not found")
	})
}
