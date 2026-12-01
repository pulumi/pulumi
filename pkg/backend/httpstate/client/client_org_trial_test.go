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
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
)

func TestStartOrgTrial(t *testing.T) {
	t.Parallel()

	t.Run("returns parsed response", func(t *testing.T) {
		t.Parallel()

		var method, uri string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			method, uri = r.Method, r.URL.RequestURI()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(
				`{"product":"business-enterprise","status":"trialing","trialEnd":1800000000,"interval":"year"}`))
		}))
		defer server.Close()

		got, err := newMockClient(server).StartOrgTrial(t.Context(), "acme")
		require.NoError(t, err)
		assert.Equal(t, apitype.OrgSubscription{
			Product:  "business-enterprise",
			Status:   "trialing",
			TrialEnd: 1800000000,
		}, got)
		assert.Equal(t, http.MethodPost, method)
		assert.Equal(t, "/api/orgs/acme/billing/subscription/trial", uri)
	})

	t.Run("surfaces server errors", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"code":409,"message":"Conflict: The organization is already on a trial."}`))
		}))
		defer server.Close()

		_, err := newMockClient(server).StartOrgTrial(t.Context(), "acme")
		var apiErr *apitype.ErrorResponse
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, http.StatusConflict, apiErr.Code)
		assert.Contains(t, apiErr.Message, "already on a trial")
	})
}
