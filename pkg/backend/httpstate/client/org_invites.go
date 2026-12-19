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
	"context"
	"fmt"
	"net/http"
	"net/url"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
)

// The send types below are hand-written until a pulumi-cloud-sdk release includes the
// SendOrganizationInvites endpoint; replace them with cloudapitype then.

// Values of SendOrgInvitesResponse.Status.
const (
	OrgInviteSendStatusSent                 = "sent"
	OrgInviteSendStatusConfirmationRequired = "confirmation_required"
)

// SendOrgInvitesResponse says whether invitations were emailed, or need a person to
// confirm the send in the browser first.
type SendOrgInvitesResponse struct {
	Status          string `json:"status"`
	ConfirmationURL string `json:"confirmationUrl,omitempty"`
	// FreeInvitesRemaining is how many more invitations the organization can email
	// without a captcha. It is absent when the service has no captcha.
	FreeInvitesRemaining *int `json:"freeInvitesRemaining,omitempty"`
}

// CreateOrgInviteLink creates a pending invitation for email with the given built-in
// role, without emailing it (POST /api/orgs/{orgName}/invites/link).
func (pc *Client) CreateOrgInviteLink(
	ctx context.Context, orgName, email string, role cloudapitype.OrganizationInviteRole,
) (cloudapitype.CreateOrganizationInviteResponse, error) {
	req := cloudapitype.CreateOrganizationInviteRequest{Email: email, Role: role}

	var resp cloudapitype.CreateOrganizationInviteResponse
	path := fmt.Sprintf("/api/orgs/%s/invites/link", url.PathEscape(orgName))
	if err := pc.restCall(ctx, http.MethodPost, path, nil, req, &resp); err != nil {
		return resp, fmt.Errorf("creating invitation for %s: %w", email, err)
	}
	return resp, nil
}

// SendOrgInvites asks the service to email pending invitations
// (POST /api/orgs/{orgName}/invites/send).
func (pc *Client) SendOrgInvites(
	ctx context.Context, orgName string, inviteIDs []string,
) (SendOrgInvitesResponse, error) {
	req := struct {
		InviteIDs []string `json:"inviteIds"`
	}{InviteIDs: inviteIDs}

	var resp SendOrgInvitesResponse
	path := fmt.Sprintf("/api/orgs/%s/invites/send", url.PathEscape(orgName))
	if err := pc.restCall(ctx, http.MethodPost, path, nil, req, &resp); err != nil {
		return resp, fmt.Errorf("sending invitations: %w", err)
	}
	return resp, nil
}
