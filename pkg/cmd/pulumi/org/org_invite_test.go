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

package org

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/pkg/browser"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"

	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
)

type mockOrgInviteClient struct {
	createdEmails []string
	createdRoles  []string
	sentIDs       []string
	sendResp      client.SendOrgInvitesResponse
	sendCalls     int
	createErr     error
	// createErrFor fails the create for one address, after earlier ones succeeded.
	createErrFor map[string]error
	sendErr      error
}

func (m *mockOrgInviteClient) CreateOrgInviteLink(
	_ context.Context, _, email string, role cloudapitype.OrganizationInviteRole,
) (cloudapitype.CreateOrganizationInviteResponse, error) {
	if err := m.createErrFor[email]; err != nil {
		return cloudapitype.CreateOrganizationInviteResponse{}, fmt.Errorf("creating invitation for %s: %w", email, err)
	}
	if m.createErr != nil {
		return cloudapitype.CreateOrganizationInviteResponse{}, fmt.Errorf(
			"creating invitation for %s: %w", email, m.createErr)
	}
	m.createdEmails = append(m.createdEmails, email)
	m.createdRoles = append(m.createdRoles, string(role))
	id := "inv-" + email[:1]
	return cloudapitype.CreateOrganizationInviteResponse{
		ID: id, AcceptInviteURL: "https://app.pulumi.com/accept/" + id,
	}, nil
}

func (m *mockOrgInviteClient) SendOrgInvites(
	_ context.Context, _ string, ids []string,
) (client.SendOrgInvitesResponse, error) {
	m.sendCalls++
	m.sentIDs = ids
	if m.sendErr != nil {
		return client.SendOrgInvitesResponse{}, fmt.Errorf("sending invitations: %w", m.sendErr)
	}
	return m.sendResp, nil
}

func stubOrgInviteFactory(c orgInviteClient) orgInviteClientFactory {
	return func(context.Context, string) (orgInviteTarget, error) {
		return orgInviteTarget{client: c, org: "acme", membersURL: "https://app.pulumi.com/acme/members"}, nil
	}
}

func testOrgInviteEnv(progress io.Writer, opened *[]string) orgInviteEnv {
	return orgInviteEnv{
		progress:       progress,
		canOpenBrowser: func() bool { return true },
		openBrowser: func(url string) error {
			*opened = append(*opened, url)
			return nil
		},
	}
}

func TestOrgInvite_Sent(t *testing.T) {
	t.Parallel()

	c := &mockOrgInviteClient{sendResp: client.SendOrgInvitesResponse{
		Status: client.OrgInviteSendStatusSent, FreeInvitesRemaining: new(17),
	}}
	var buf bytes.Buffer
	var opened []string
	err := runOrgInvite(t.Context(), &buf, testOrgInviteEnv(&buf, &opened), stubOrgInviteFactory(c),
		[]string{"alice@example.com", "bob@example.com", "Alice@Example.com"},
		orgInviteArgs{role: "member", outputFormat: defaultOrgInviteOutputFormat()})
	require.NoError(t, err)

	assert.Equal(t, []string{"alice@example.com", "bob@example.com"}, c.createdEmails)
	assert.Equal(t, []string{"inv-a", "inv-b"}, c.sentIDs)
	assert.Empty(t, opened)
	assert.Equal(t,
		"Emailed invitations to alice@example.com and bob@example.com.\n"+
			"You can email 17 more invitations from the CLI before needing browser confirmation.\n",
		buf.String())
}

func TestOrgInvite_ConfirmationRequired(t *testing.T) {
	t.Parallel()

	confirmURL := "https://app.pulumi.com/acme/settings/access-management/members?invite=send&inviteIds=inv-a%2Cinv-b"
	c := &mockOrgInviteClient{sendResp: client.SendOrgInvitesResponse{
		Status:               client.OrgInviteSendStatusConfirmationRequired,
		ConfirmationURL:      confirmURL,
		FreeInvitesRemaining: new(0),
	}}
	var buf bytes.Buffer
	var opened []string
	err := runOrgInvite(t.Context(), &buf, testOrgInviteEnv(&buf, &opened), stubOrgInviteFactory(c),
		[]string{"alice@example.com", "bob@example.com"},
		orgInviteArgs{role: "admin", outputFormat: defaultOrgInviteOutputFormat()})
	require.NoError(t, err)

	assert.Equal(t, []string{"admin", "admin"}, c.createdRoles)
	assert.Equal(t, 1, c.sendCalls)
	assert.Equal(t, []string{confirmURL}, opened)
	assert.Equal(t,
		"Created 2 invitations for acme. To email them, confirm in your browser:\n"+
			"  "+confirmURL+"\n"+
			"Opened your browser.\n",
		buf.String())
}

func TestOrgInvite_ConfirmationRequiredJSON(t *testing.T) {
	t.Parallel()

	c := &mockOrgInviteClient{sendResp: client.SendOrgInvitesResponse{
		Status:          client.OrgInviteSendStatusConfirmationRequired,
		ConfirmationURL: "https://app.pulumi.com/acme/settings/access-management/members?invite=send&inviteIds=inv-a",
	}}
	var stdout, progress bytes.Buffer
	var opened []string
	args := orgInviteArgs{role: "member", noBrowser: true, outputFormat: defaultOrgInviteOutputFormat()}
	require.NoError(t, args.outputFormat.Set("json"))
	err := runOrgInvite(t.Context(), &stdout, testOrgInviteEnv(&progress, &opened), stubOrgInviteFactory(c),
		[]string{"alice@example.com"}, args)
	require.NoError(t, err)

	assert.Empty(t, opened)
	assert.Empty(t, progress.String())
	assert.JSONEq(t, `{
		"organization": "acme",
		"status": "confirmation_required",
		"invites": [{"id": "inv-a", "email": "alice@example.com"}],
		"confirmationUrl": "https://app.pulumi.com/acme/settings/access-management/members?invite=send&inviteIds=inv-a"
	}`, stdout.String())
}

func TestOrgInvite_Link(t *testing.T) {
	t.Parallel()

	c := &mockOrgInviteClient{}
	var buf bytes.Buffer
	var opened []string
	err := runOrgInvite(t.Context(), &buf, testOrgInviteEnv(&buf, &opened), stubOrgInviteFactory(c),
		[]string{"alice@example.com", "bob@example.com"},
		orgInviteArgs{role: "member", link: true, outputFormat: defaultOrgInviteOutputFormat()})
	require.NoError(t, err)

	assert.Equal(t, 0, c.sendCalls)
	assert.Equal(t,
		"Created 2 invitation links for acme. No email was sent.\n\n"+
			"alice@example.com\n"+
			"  https://app.pulumi.com/accept/inv-a\n"+
			"bob@example.com\n"+
			"  https://app.pulumi.com/accept/inv-b\n"+
			"\nShare each link with its recipient. It can only be accepted by an account using that email address.\n",
		buf.String())
}

func TestOrgInvite_JSON(t *testing.T) {
	t.Parallel()

	c := &mockOrgInviteClient{sendResp: client.SendOrgInvitesResponse{
		Status: client.OrgInviteSendStatusSent, FreeInvitesRemaining: new(19),
	}}
	var stdout, progress bytes.Buffer
	var opened []string
	args := orgInviteArgs{role: "member", outputFormat: defaultOrgInviteOutputFormat()}
	require.NoError(t, args.outputFormat.Set("json"))
	err := runOrgInvite(t.Context(), &stdout, testOrgInviteEnv(&progress, &opened), stubOrgInviteFactory(c),
		[]string{"alice@example.com"}, args)
	require.NoError(t, err)

	assert.JSONEq(t, `{
		"organization": "acme",
		"status": "sent",
		"invites": [{"id": "inv-a", "email": "alice@example.com"}],
		"freeInvitesRemaining": 19
	}`, stdout.String())
}

func TestOrgInvite_Validation(t *testing.T) {
	t.Parallel()

	_, err := normalizeInviteEmails([]string{"not-an-email"})
	require.ErrorContains(t, err, `"not-an-email" doesn't look like an email address`)

	emails, err := normalizeInviteEmails([]string{" Alice <alice@example.com> ", "ALICE@example.com", "bob@example.com"})
	require.NoError(t, err)
	assert.Equal(t, []string{"alice@example.com", "bob@example.com"}, emails)

	c := &mockOrgInviteClient{}
	err = runOrgInvite(t.Context(), io.Discard, orgInviteEnv{}, stubOrgInviteFactory(c),
		[]string{"alice@example.com"}, orgInviteArgs{role: "owner", outputFormat: defaultOrgInviteOutputFormat()})
	require.ErrorContains(t, err, `invalid --role "owner"`)
}

func TestOrgInvite_FreePlanSuggestsStartTrial(t *testing.T) {
	t.Parallel()

	c := &mockOrgInviteClient{createErr: &apitype.ErrorResponse{
		Code: 402,
		Message: "acme is on the Free plan, which has one member. " +
			"To invite teammates, you can start a free trial or upgrade.",
		Errors: []apitype.RequestError{{Resource: "organization", ErrorType: freePlanInvitesUnavailable}},
	}}
	var buf bytes.Buffer
	var opened []string
	err := runOrgInvite(t.Context(), &buf, testOrgInviteEnv(&buf, &opened), stubOrgInviteFactory(c),
		[]string{"alice@example.com"}, orgInviteArgs{role: "member", outputFormat: defaultOrgInviteOutputFormat()})

	require.EqualError(t, err, "creating invitation for alice@example.com: [402] acme is on the Free plan, "+
		"which has one member. To invite teammates, you can start a free trial or upgrade. "+
		"You can start a trial with `pulumi org start-trial --org acme`.")
	assert.Equal(t, 0, c.sendCalls)
}

func TestOrgInvite_OtherPaymentRequiredHasNoTrialHint(t *testing.T) {
	t.Parallel()

	c := &mockOrgInviteClient{createErr: &apitype.ErrorResponse{
		Code:    402,
		Message: "payment required",
		Errors:  []apitype.RequestError{{Resource: "organization", ErrorType: "workflow_minutes_cap_exhausted"}},
	}}
	var buf bytes.Buffer
	var opened []string
	err := runOrgInvite(t.Context(), &buf, testOrgInviteEnv(&buf, &opened), stubOrgInviteFactory(c),
		[]string{"alice@example.com"}, orgInviteArgs{role: "member", outputFormat: defaultOrgInviteOutputFormat()})

	require.EqualError(t, err, "creating invitation for alice@example.com: [402] payment required")
}

func TestResolveOrgInviteOrg(t *testing.T) {
	t.Parallel()

	orgs := []string{"alice", "acme"}
	cases := []struct {
		name, orgFlag, defaultOrg string
		want, wantErr             string
	}{
		{name: "flag", orgFlag: "acme", want: "acme"},
		{name: "personal account by flag", orgFlag: "alice", want: "alice"},
		{name: "default", defaultOrg: "acme", want: "acme"},
		{
			name: "personal account by default", defaultOrg: "alice",
			wantErr: "pass --org, or set a default organization with `pulumi org set-default`",
		},
		{name: "no default", wantErr: "pass --org, or set a default organization with `pulumi org set-default`"},
		{name: "not a member", orgFlag: "other", wantErr: "user alice is not a member of organization other"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := resolveOrgInviteOrg(tc.orgFlag, tc.defaultOrg, "alice", orgs)
			if tc.wantErr != "" {
				require.EqualError(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestOrgInvite_Roles(t *testing.T) {
	t.Parallel()

	c := &mockOrgInviteClient{sendResp: client.SendOrgInvitesResponse{Status: client.OrgInviteSendStatusSent}}
	err := runOrgInvite(t.Context(), io.Discard, orgInviteEnv{}, stubOrgInviteFactory(c),
		[]string{"alice@example.com"}, orgInviteArgs{role: " Billing-Manager ", outputFormat: defaultOrgInviteOutputFormat()})
	require.NoError(t, err)
	assert.Equal(t, []string{"billing-manager"}, c.createdRoles)
}

func TestOrgInvite_PartialCreateFailure(t *testing.T) {
	t.Parallel()

	c := &mockOrgInviteClient{createErrFor: map[string]error{"carol@example.com": errors.New("[429] Too Many Requests")}}
	var buf bytes.Buffer
	err := runOrgInvite(t.Context(), &buf, orgInviteEnv{progress: &buf}, stubOrgInviteFactory(c),
		[]string{"alice@example.com", "bob@example.com", "carol@example.com"},
		orgInviteArgs{role: "member", outputFormat: defaultOrgInviteOutputFormat()})
	require.EqualError(t, err, "creating invitation for carol@example.com: [429] Too Many Requests "+
		"(invitations already created for alice@example.com and bob@example.com are pending; "+
		"send them from https://app.pulumi.com/acme/members, or rerun the command)")
	assert.Equal(t, 0, c.sendCalls)
	assert.Empty(t, buf.String())
}

func TestOrgInvite_PartialCreateFailureJSON(t *testing.T) {
	t.Parallel()

	c := &mockOrgInviteClient{createErrFor: map[string]error{"bob@example.com": errors.New("[429] Too Many Requests")}}
	var stdout bytes.Buffer
	args := orgInviteArgs{role: "member", outputFormat: defaultOrgInviteOutputFormat()}
	require.NoError(t, args.outputFormat.Set("json"))
	err := runOrgInvite(t.Context(), &stdout, orgInviteEnv{progress: io.Discard}, stubOrgInviteFactory(c),
		[]string{"alice@example.com", "bob@example.com"}, args)
	require.ErrorContains(t, err, "creating invitation for bob@example.com")
	assert.JSONEq(t, `{
		"organization": "acme",
		"status": "pending",
		"invites": [{"id": "inv-a", "email": "alice@example.com"}]
	}`, stdout.String())
}

func TestOrgInvite_SendFailureJSON(t *testing.T) {
	t.Parallel()

	c := &mockOrgInviteClient{sendErr: errors.New("[503] Service Unavailable")}
	var stdout bytes.Buffer
	args := orgInviteArgs{role: "member", outputFormat: defaultOrgInviteOutputFormat()}
	require.NoError(t, args.outputFormat.Set("json"))
	err := runOrgInvite(t.Context(), &stdout, orgInviteEnv{progress: io.Discard}, stubOrgInviteFactory(c),
		[]string{"alice@example.com"}, args)
	require.EqualError(t, err, "sending invitations: [503] Service Unavailable "+
		"(the invitations are pending; send them from https://app.pulumi.com/acme/members, or rerun the command)")
	assert.JSONEq(t, `{
		"organization": "acme",
		"status": "pending",
		"invites": [{"id": "inv-a", "email": "alice@example.com"}]
	}`, stdout.String())
}

func TestOrgInvite_SendFailureText(t *testing.T) {
	t.Parallel()

	c := &mockOrgInviteClient{sendErr: errors.New("[503] Service Unavailable")}
	var buf bytes.Buffer
	err := runOrgInvite(t.Context(), &buf, orgInviteEnv{progress: &buf}, stubOrgInviteFactory(c),
		[]string{"alice@example.com"}, orgInviteArgs{role: "member", outputFormat: defaultOrgInviteOutputFormat()})
	require.ErrorContains(t, err, "the invitations are pending")
	assert.Empty(t, buf.String())
}

func TestOrgInvite_UnexpectedSendStatus(t *testing.T) {
	t.Parallel()

	c := &mockOrgInviteClient{sendResp: client.SendOrgInvitesResponse{Status: "queued"}}
	var stdout bytes.Buffer
	args := orgInviteArgs{role: "member", outputFormat: defaultOrgInviteOutputFormat()}
	require.NoError(t, args.outputFormat.Set("json"))
	err := runOrgInvite(t.Context(), &stdout, orgInviteEnv{progress: io.Discard}, stubOrgInviteFactory(c),
		[]string{"alice@example.com"}, args)
	require.EqualError(t, err, `unexpected send status "queued" from Pulumi Cloud; check `+
		"https://app.pulumi.com/acme/members to see whether the invitations were emailed")
	assert.JSONEq(t, `{
		"organization": "acme",
		"status": "queued",
		"invites": [{"id": "inv-a", "email": "alice@example.com"}]
	}`, stdout.String())
}

func TestOrgInvite_BrowserOpenFails(t *testing.T) {
	t.Parallel()

	c := &mockOrgInviteClient{sendResp: client.SendOrgInvitesResponse{
		Status: client.OrgInviteSendStatusConfirmationRequired, ConfirmationURL: "https://app.pulumi.com/confirm",
	}}
	var stdout, progress bytes.Buffer
	env := orgInviteEnv{
		progress:       &progress,
		canOpenBrowser: func() bool { return true },
		openBrowser:    func(string) error { return errors.New("no display") },
	}
	err := runOrgInvite(t.Context(), &stdout, env, stubOrgInviteFactory(c),
		[]string{"alice@example.com"}, orgInviteArgs{role: "member", outputFormat: defaultOrgInviteOutputFormat()})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "  https://app.pulumi.com/confirm\n")
	assert.Equal(t, "Couldn't open a browser; open the link above yourself.\n", progress.String())
}

func TestOrgInvite_NoBrowserAvailable(t *testing.T) {
	t.Parallel()

	c := &mockOrgInviteClient{sendResp: client.SendOrgInvitesResponse{
		Status: client.OrgInviteSendStatusConfirmationRequired, ConfirmationURL: "https://app.pulumi.com/confirm",
	}}
	var progress bytes.Buffer
	opened := false
	env := orgInviteEnv{
		progress:       &progress,
		canOpenBrowser: func() bool { return false },
		openBrowser:    func(string) error { opened = true; return nil },
	}
	err := runOrgInvite(t.Context(), io.Discard, env, stubOrgInviteFactory(c),
		[]string{"alice@example.com"}, orgInviteArgs{role: "member", outputFormat: defaultOrgInviteOutputFormat()})
	require.NoError(t, err)
	assert.False(t, opened)
	assert.Empty(t, progress.String())
}

//nolint:paralleltest // sets the browser package's global Stdout
func TestDefaultOrgInviteEnv_JSONKeepsStdoutClean(t *testing.T) {
	prev := browser.Stdout
	t.Cleanup(func() { browser.Stdout = prev })

	var stdout, stderr bytes.Buffer
	env := defaultOrgInviteEnv(&stdout, &stderr, true)
	assert.Same(t, &stderr, env.progress)
	assert.Same(t, &stderr, browser.Stdout)

	env = defaultOrgInviteEnv(&stdout, &stderr, false)
	assert.Same(t, &stdout, env.progress)
	assert.Same(t, &stdout, browser.Stdout)
}
