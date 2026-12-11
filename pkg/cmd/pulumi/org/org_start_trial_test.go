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
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
)

type mockStartTrialClient struct {
	resp cloudapitype.StartOrganizationTrialResponse
	err  error
	org  string
}

func (m *mockStartTrialClient) StartOrgTrial(
	_ context.Context, org string,
) (cloudapitype.StartOrganizationTrialResponse, error) {
	m.org = org
	return m.resp, m.err
}

func stubStartTrialFactory(c orgStartTrialClient, resolvedOrg string) orgStartTrialClientFactory {
	return func(_ context.Context, orgOverride string) (orgStartTrialClient, string, error) {
		if orgOverride != "" {
			return c, orgOverride, nil
		}
		return c, resolvedOrg, nil
	}
}

func trialingSubscription() cloudapitype.StartOrganizationTrialResponse {
	return cloudapitype.StartOrganizationTrialResponse{
		Product:  "business-enterprise",
		TrialEnd: time.Date(2027, 1, 15, 8, 0, 0, 0, time.UTC),
	}
}

func TestOrgStartTrial_TextOutput(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	c := &mockStartTrialClient{resp: trialingSubscription()}
	err := runOrgStartTrial(t.Context(), &buf, stubStartTrialFactory(c, "acme"), "", renderStartTrialText)
	require.NoError(t, err)

	assert.Equal(t, "acme", c.org)
	assert.Equal(t,
		"Started a trial for organization \"acme\".\nThe trial ends on 2027-01-15.\n",
		buf.String())
}

func TestOrgStartTrial_OrgOverride(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	c := &mockStartTrialClient{resp: trialingSubscription()}
	err := runOrgStartTrial(t.Context(), &buf, stubStartTrialFactory(c, "acme"), "other", renderStartTrialText)
	require.NoError(t, err)
	assert.Equal(t, "other", c.org)
}

func TestOrgStartTrial_JSONOutput(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	c := &mockStartTrialClient{resp: trialingSubscription()}
	err := runOrgStartTrial(t.Context(), &buf, stubStartTrialFactory(c, "acme"), "", renderStartTrialJSON)
	require.NoError(t, err)
	assert.JSONEq(t,
		`{"product":"business-enterprise","trialEnd":"2027-01-15T08:00:00Z"}`, buf.String())
}

func TestOrgStartTrial_ClientError(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	c := &mockStartTrialClient{err: errors.New("[409] Conflict: The organization is already on a trial.")}
	err := runOrgStartTrial(t.Context(), &buf, stubStartTrialFactory(c, "acme"), "", renderStartTrialText)
	require.ErrorContains(t, err, `starting trial for organization "acme"`)
	require.ErrorContains(t, err, "already on a trial")
	assert.Empty(t, buf.String())
}
