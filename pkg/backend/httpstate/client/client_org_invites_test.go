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
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
)

func TestOrgInvites(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /api/orgs/acme/invites/link":
			assert.JSONEq(t, `{"email":"alice@example.com","role":"admin"}`, string(body))
			_, _ = w.Write([]byte(`{"id":"inv-1","acceptInviteUrl":"https://app.example/accept"}`))
		case "POST /api/orgs/acme/invites/send":
			assert.JSONEq(t, `{"inviteIds":["inv-1"]}`, string(body))
			_, _ = w.Write([]byte(`{"status":"confirmation_required",` +
				`"confirmationUrl":"https://app.example/confirm","freeInvitesRemaining":0,` +
				`"invites":[{"id":"inv-1","email":"alice@example.com"}]}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	c := newMockClient(server)

	link, err := c.CreateOrgInviteLink(t.Context(), "acme", "alice@example.com", cloudapitype.OrganizationInviteRoleAdmin)
	require.NoError(t, err)
	assert.Equal(t,
		cloudapitype.CreateOrganizationInviteResponse{ID: "inv-1", AcceptInviteURL: "https://app.example/accept"}, link)

	sendResp, err := c.SendOrgInvites(t.Context(), "acme", []string{"inv-1"})
	require.NoError(t, err)
	assert.Equal(t, SendOrgInvitesResponse{
		Status:               OrgInviteSendStatusConfirmationRequired,
		ConfirmationURL:      "https://app.example/confirm",
		FreeInvitesRemaining: new(0),
	}, sendResp)
}
