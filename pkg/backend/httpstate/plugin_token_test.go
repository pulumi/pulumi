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

package httpstate

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/auth/credentialhelper"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	"github.com/pulumi/pulumi/pkg/v3/engine"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
)

const pluginTokenPath = "/api/stacks/owner/project/stack/update/update-id/plugin_token"

// pluginTokenServer is a fake Pulumi Cloud whose plugin token endpoint answers with status and, on success, token.
type pluginTokenServer struct {
	*httptest.Server

	mu       sync.Mutex
	requests []*http.Request
	bodies   []string
}

func newPluginTokenServer(t *testing.T, status int, token string) *pluginTokenServer {
	s := &pluginTokenServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		body, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		s.mu.Lock()
		s.requests = append(s.requests, req)
		s.bodies = append(s.bodies, string(body))
		s.mu.Unlock()
		if req.URL.Path != pluginTokenPath {
			rw.WriteHeader(http.StatusNotFound)
			return
		}
		if status != http.StatusOK {
			rw.WriteHeader(status)
			return
		}
		require.NoError(t, json.NewEncoder(rw).Encode(map[string]any{"accessToken": token, "expiresAt": 1893456000}))
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *pluginTokenServer) pluginTokenRequests() []*http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	var requests []*http.Request
	for _, req := range s.requests {
		if req.URL.Path == pluginTokenPath {
			requests = append(requests, req)
		}
	}
	return requests
}

func pluginTokenBackend(url string, refreshable bool) *cloudBackend {
	sink := diag.DefaultSink(io.Discard, io.Discard, diag.FormatOptions{Color: colors.Never})
	return &cloudBackend{
		d:           sink,
		url:         url,
		client:      client.NewClient(url, "user-token", false, sink),
		refreshable: refreshable,
	}
}

var pluginTokenUpdate = client.UpdateIdentifier{
	StackIdentifier: client.StackIdentifier{Owner: "owner", Project: "project", Stack: tokens.MustParseStackName("stack")},
	UpdateID:        "update-id",
}

var fallbackPluginEnv = map[string]string{"PULUMI_API": "https://fallback", "PULUMI_ACCESS_TOKEN": "refreshed-token"}

func TestPluginCloudCredentialEnvUsesUpdatePluginToken(t *testing.T) {
	t.Setenv("PULUMI_ACCESS_TOKEN", "")
	server := newPluginTokenServer(t, http.StatusOK, "plugin-token")

	got := pluginTokenBackend(server.URL, true).pluginCloudCredentialEnv(t.Context(), pluginTokenUpdate, fallbackPluginEnv)

	assert.Equal(t, map[string]string{"PULUMI_API": server.URL, "PULUMI_ACCESS_TOKEN": "plugin-token"}, got)
	requests := server.pluginTokenRequests()
	require.Len(t, requests, 1)
	assert.Equal(t, http.MethodPost, requests[0].Method)
	assert.Equal(t, "token user-token", requests[0].Header.Get("Authorization"))
	assert.JSONEq(t, `{}`, server.bodies[0])
}

//nolint:paralleltest // t.Setenv changes process-wide environment variables.
func TestPluginCloudCredentialEnvFallsBackWhenUnsupported(t *testing.T) {
	t.Setenv("PULUMI_ACCESS_TOKEN", "")
	for _, status := range []int{http.StatusNotFound, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := newPluginTokenServer(t, status, "")

			got := pluginTokenBackend(server.URL, true).pluginCloudCredentialEnv(
				t.Context(), pluginTokenUpdate, fallbackPluginEnv)

			assert.Equal(t, fallbackPluginEnv, got)
			require.Len(t, server.pluginTokenRequests(), 1, "the plugin token request is never retried")
		})
	}
}

func TestPluginCloudCredentialEnvSkipsPluginToken(t *testing.T) {
	t.Run("no refresh token", func(t *testing.T) {
		t.Setenv("PULUMI_ACCESS_TOKEN", "")
		server := newPluginTokenServer(t, http.StatusOK, "plugin-token")
		got := pluginTokenBackend(server.URL, false).pluginCloudCredentialEnv(
			t.Context(), pluginTokenUpdate, fallbackPluginEnv)
		assert.Equal(t, fallbackPluginEnv, got)
		assert.Empty(t, server.pluginTokenRequests())
	})

	t.Run("PULUMI_ACCESS_TOKEN", func(t *testing.T) {
		t.Setenv("PULUMI_ACCESS_TOKEN", "env-token")
		server := newPluginTokenServer(t, http.StatusOK, "plugin-token")
		got := pluginTokenBackend(server.URL, true).pluginCloudCredentialEnv(
			t.Context(), pluginTokenUpdate, fallbackPluginEnv)
		assert.Equal(t, fallbackPluginEnv, got)
		assert.Empty(t, server.pluginTokenRequests())
	})

	t.Run("credential helper", func(t *testing.T) {
		t.Setenv("PULUMI_ACCESS_TOKEN", "")
		server := newPluginTokenServer(t, http.StatusOK, "plugin-token")
		helperPath := filepath.Join(t.TempDir(), "helper")
		//nolint:gosec // The credential helper must be executable.
		require.NoError(t, os.WriteFile(helperPath, []byte(
			"#!/bin/sh\ncat >/dev/null\necho '{\"version\":1,\"accessToken\":\"helper-token\"}'\n"), 0o700))
		session := credentialhelper.NewSession(io.Discard)
		require.NoError(t, session.Configure(helperPath, nil))
		helper, err := session.Resolve(t.Context(), server.URL)
		require.NoError(t, err)
		require.True(t, helper.HasHTTP())

		b := pluginTokenBackend(server.URL, true)
		b.helper = helper
		got := b.pluginCloudCredentialEnv(t.Context(), pluginTokenUpdate, fallbackPluginEnv)
		assert.Equal(t, map[string]string{"PULUMI_API": server.URL, "PULUMI_ACCESS_TOKEN": "helper-token"}, got)
		assert.Empty(t, server.pluginTokenRequests())
	})
}

func TestRunEngineActionRequestsUpdatePluginToken(t *testing.T) {
	t.Setenv("PULUMI_ACCESS_TOKEN", "")
	fx := newRunEngineActionFixture(t, &deploy.Snapshot{}, nil, failingSecretsManager{})
	server := newPluginTokenServer(t, http.StatusOK, "plugin-token")
	sink := diag.DefaultSink(io.Discard, io.Discard, diag.FormatOptions{Color: colors.Never})
	fx.backend.client = client.NewClient(server.URL, "user-token", false, sink)
	fx.backend.url = server.URL
	fx.backend.refreshable = true

	updateStartedEvent := engine.NewEvent(engine.UpdateStartedEventPayload{UpdateID: "update-id"})
	_, _, _, err := fx.backend.runEngineAction(
		t.Context(), apitype.UpdateUpdate, fx.stackRef, fx.op, fx.update,
		"lease-token", "", updateStartedEvent, make(chan engine.Event, 10), false, 0,
	)
	require.ErrorContains(t, err, "404", "the fake service has no stack to update")

	requests := server.pluginTokenRequests()
	require.Len(t, requests, 1)
	assert.Equal(t, "token user-token", requests[0].Header.Get("Authorization"),
		"the plugin token is requested with the user's token, not the update lease")
}
