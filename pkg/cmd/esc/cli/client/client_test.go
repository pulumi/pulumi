// Copyright 2023, Pulumi Corporation.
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
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/esc"
	"github.com/pulumi/pulumi/sdk/v3/go/common/esc/schema"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestClient(t *testing.T, method, path string, handler func(w http.ResponseWriter, r *http.Request)) *client {
	mux, client := newTestServer(t)
	mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, method, r.Method)
		handler(w, r)
	})
	return client
}

func newTestServer(t *testing.T) (*http.ServeMux, *client) {
	const userAgent = "test-user-agent"
	const token = "test-token"

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		assert.FailNow(t, "unexpected %v %v", r.Method, r.URL)
	})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, userAgent, r.Header.Get("User-Agent"))
		require.Equal(t, "token "+token, r.Header.Get("Authorization"))
		require.Equal(t, "application/vnd.pulumi+8", r.Header.Get("Accept"))

		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)

	client := newClient(userAgent, server.URL, token, server.Client())
	return mux, client
}

func TestGetPulumiAccountDetails(t *testing.T) {
	t.Parallel()
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		expected := cloudapitype.User{
			GitHubLogin: "test-user",
			Organizations: []cloudapitype.OrganizationSummaryWithRole{{
				OrganizationSummary: cloudapitype.OrganizationSummary{
					Name:        "Test Org",
					GitHubLogin: "test-org",
				},
			}},
			TokenInfo: &cloudapitype.TokenInfo{
				Name:             "my-token",
				Organization:     new("Test Org"),
				ServicePrincipal: new("CI Bot"),
			},
		}

		client := newTestClient(t, http.MethodGet, "/api/user", func(w http.ResponseWriter, r *http.Request) {
			err := json.NewEncoder(w).Encode(expected)
			require.NoError(t, err)
		})

		user, orgs, info, err := client.GetPulumiAccountDetails(t.Context())
		require.NoError(t, err)

		assert.Equal(t, expected.GitHubLogin, user)
		assert.Equal(t, []string{"test-org"}, orgs)
		assert.Equal(t, &workspace.TokenInformation{
			Name:             "my-token",
			Organization:     "Test Org",
			ServicePrincipal: "CI Bot",
		}, info)
	})

	t.Run("Unauthorized", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(t, http.MethodGet, "/api/user", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)

			err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
				Code:    401,
				Message: "unauthorized",
			})
			require.NoError(t, err)
		})

		_, _, _, err := client.GetPulumiAccountDetails(t.Context())
		assert.ErrorContains(t, err, "unauthorized")
	})
}

func TestListEnvironments(t *testing.T) {
	t.Parallel()
	t.Run("defaults", func(t *testing.T) {
		t.Parallel()
		expected := []OrgEnvironment{
			{Organization: "org-1", Name: "env-1"},
			{Organization: "org-1", Name: "env-2"},
			{Organization: "org-2", Name: "env-1"},
		}

		expectedToken := "next-token"

		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments",
			func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "", r.URL.Query().Get("continuationToken"))
				assert.Equal(t, "", r.URL.Query().Get("organization"))

				err := json.NewEncoder(w).Encode(ListEnvironmentsResponse{
					Environments: expected,
					NextToken:    expectedToken,
				})
				require.NoError(t, err)
			},
		)

		actual, token, err := client.ListEnvironments(t.Context(), "")
		require.NoError(t, err)
		assert.Equal(t, expected, actual)
		assert.Equal(t, expectedToken, token)
	})

	t.Run("org filter", func(t *testing.T) {
		t.Parallel()
		org := "org-1"
		expected := []OrgEnvironment{
			{Organization: org, Name: "env-1"},
			{Organization: org, Name: "env-2"},
		}

		expectedToken := "next-token"

		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments/org-1",
			func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "", r.URL.Query().Get("continuationToken"))

				err := json.NewEncoder(w).Encode(ListEnvironmentsResponse{
					Environments: expected,
					NextToken:    expectedToken,
				})
				require.NoError(t, err)
			},
		)

		actual, token, err := client.ListOrganizationEnvironments(t.Context(), org, "")
		require.NoError(t, err)
		assert.Equal(t, expected, actual)
		assert.Equal(t, expectedToken, token)
	})

	t.Run("token", func(t *testing.T) {
		t.Parallel()
		token := "next-token"

		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments",
			func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, token, r.URL.Query().Get("continuationToken"))
				assert.Equal(t, "", r.URL.Query().Get("organization"))

				err := json.NewEncoder(w).Encode(ListEnvironmentsResponse{})
				require.NoError(t, err)
			},
		)

		actual, token, err := client.ListEnvironments(t.Context(), token)
		require.NoError(t, err)
		assert.Nil(t, actual)
		assert.Equal(t, "", token)
	})
}

func TestCreateEnvironment(t *testing.T) {
	t.Parallel()
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			},
		)
		err := client.CreateEnvironment(t.Context(), "test-org", "test-project", "test-env")
		require.NoError(t, err)
	})

	t.Run("Conflict", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusConflict)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    409,
					Message: "conflict",
				})
				require.NoError(t, err)
			},
		)
		err := client.CreateEnvironment(t.Context(), "test-org", "test-project", "test-env")
		assert.ErrorContains(t, err, "conflict")
	})
}

func TestGetEnvironment(t *testing.T) {
	t.Parallel()
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		expectedYAML := []byte("arbitrary content")
		expectedTag := "new-tag"

		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments/test-org/test-project/test-env",
			func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("ETag", expectedTag)
				w.Header().Set(revisionHeader, "1")
				_, err := w.Write(expectedYAML)
				require.NoError(t, err)
			},
		)

		actualYAML, actualTag, revision, err := client.GetEnvironment(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			"",
			false,
		)
		require.NoError(t, err)
		assert.Equal(t, string(expectedYAML), string(actualYAML))
		assert.Equal(t, expectedTag, actualTag)
		assert.Equal(t, 1, revision)
	})

	t.Run("Revision", func(t *testing.T) {
		t.Parallel()
		expectedYAML := []byte("arbitrary content")
		expectedTag := "new-tag"

		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments/test-org/test-project/test-env/versions/42",
			func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("ETag", expectedTag)
				w.Header().Set(revisionHeader, "1")
				_, err := w.Write(expectedYAML)
				require.NoError(t, err)
			},
		)

		actualYAML, actualTag, revision, err := client.GetEnvironment(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			"42",
			false,
		)
		require.NoError(t, err)
		assert.Equal(t, string(expectedYAML), string(actualYAML))
		assert.Equal(t, expectedTag, actualTag)
		assert.Equal(t, 1, revision)
	})

	t.Run("Tag", func(t *testing.T) {
		t.Parallel()
		expectedYAML := []byte("arbitrary content")
		expectedTag := "new-tag"

		mux, client := newTestServer(t)

		mux.HandleFunc(
			"/api/esc/environments/test-org/test-project/test-env/versions/stable",
			func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("ETag", expectedTag)
				w.Header().Set(revisionHeader, "1")
				_, err := w.Write(expectedYAML)
				require.NoError(t, err)
			},
		)

		actualYAML, actualTag, revision, err := client.GetEnvironment(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			"stable",
			false,
		)
		require.NoError(t, err)
		assert.Equal(t, string(expectedYAML), string(actualYAML))
		assert.Equal(t, expectedTag, actualTag)
		assert.Equal(t, 1, revision)
	})

	t.Run("Decrypt", func(t *testing.T) {
		t.Parallel()
		expectedYAML := []byte("arbitrary content")
		expectedTag := "new-tag"

		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments/test-org/test-project/test-env/decrypt",
			func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("ETag", expectedTag)
				w.Header().Set(revisionHeader, "1")
				_, err := w.Write(expectedYAML)
				require.NoError(t, err)
			},
		)

		actualYAML, actualTag, revision, err := client.GetEnvironment(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			"",
			true,
		)
		require.NoError(t, err)
		assert.Equal(t, string(expectedYAML), string(actualYAML))
		assert.Equal(t, expectedTag, actualTag)
		assert.Equal(t, 1, revision)
	})

	t.Run("Not found", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments/test-org/test-project/test-env",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    404,
					Message: "not found",
				})
				require.NoError(t, err)
			},
		)

		_, _, _, err := client.GetEnvironment(t.Context(), "test-org", "test-project", "test-env", "", false)
		assert.ErrorContains(t, err, "not found")
	})
}

func TestUpdateEnvironment(t *testing.T) {
	t.Parallel()
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		yaml := []byte("new definition")
		tag := "old tag"

		client := newTestClient(
			t,
			http.MethodPatch,
			"/api/esc/environments/test-org/test-project/test-env",
			func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, tag, r.Header.Get("If-Match"))

				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				assert.Equal(t, yaml, body)

				w.Header().Set(revisionHeader, "1")
				w.WriteHeader(http.StatusOK)
			},
		)

		diags, revision, err := client.UpdateEnvironment(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			yaml,
			tag,
		)
		require.NoError(t, err)
		assert.Equal(t, 1, revision)
		require.Len(t, diags, 0)
	})

	t.Run("Diags", func(t *testing.T) {
		t.Parallel()
		expected := []EnvironmentDiagnostic{
			{
				Range: &cloudapitype.EscRange{
					Environment: "test-env",
					Begin:       cloudapitype.EscPos{Line: 42, Column: 1},
					End:         cloudapitype.EscPos{Line: 42, Column: 42},
				},
				Summary: "diag 1",
			},
			{
				Range: &cloudapitype.EscRange{
					Environment: "import-env",
					Begin:       cloudapitype.EscPos{Line: 1, Column: 2},
					End:         cloudapitype.EscPos{Line: 3, Column: 4},
				},
				Summary: "diag 2",
			},
		}

		client := newTestClient(
			t,
			http.MethodPatch,
			"/api/esc/environments/test-org/test-project/test-env",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadRequest)

				err := json.NewEncoder(w).Encode(EnvironmentErrorResponse{
					Code:        400,
					Message:     "bad request",
					Diagnostics: expected,
				})
				require.NoError(t, err)
			},
		)

		diags, revision, err := client.UpdateEnvironment(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			nil,
			"",
		)
		require.Equal(t, 0, revision)
		require.NoError(t, err)
		assert.Equal(t, expected, diags)
	})

	t.Run("Diags only", func(t *testing.T) {
		t.Parallel()
		expected := []EnvironmentDiagnostic{
			{
				Range: &cloudapitype.EscRange{
					Environment: "test-env",
					Begin:       cloudapitype.EscPos{Line: 42, Column: 1},
					End:         cloudapitype.EscPos{Line: 42, Column: 42},
				},
				Summary: "diag 1",
			},
			{
				Range: &cloudapitype.EscRange{
					Environment: "import-env",
					Begin:       cloudapitype.EscPos{Line: 1, Column: 2},
					End:         cloudapitype.EscPos{Line: 3, Column: 4},
				},
				Summary: "diag 2",
			},
		}

		client := newTestClient(
			t,
			http.MethodPatch,
			"/api/esc/environments/test-org/test-project/test-env",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadRequest)

				err := json.NewEncoder(w).Encode(EnvironmentErrorResponse{Diagnostics: expected})
				require.NoError(t, err)
			},
		)

		diags, revision, err := client.UpdateEnvironment(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			nil,
			"",
		)
		require.Equal(t, 0, revision)
		require.NoError(t, err)
		assert.Equal(t, expected, diags)
	})

	t.Run("Conflict", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodPatch,
			"/api/esc/environments/test-org/test-project/test-env",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusConflict)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    409,
					Message: "conflict",
				})
				require.NoError(t, err)
			},
		)
		_, revision, err := client.UpdateEnvironment(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			nil,
			"",
		)
		require.Equal(t, 0, revision)
		assert.ErrorContains(t, err, "conflict")
	})
}

func TestCreateEnvironmentDraft(t *testing.T) {
	t.Parallel()
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		yaml := []byte("new definition")
		tag := "old tag"

		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/test-project/test-env/drafts",
			func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, tag, r.Header.Get("ETag"))

				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				assert.Equal(t, yaml, body)

				err = json.NewEncoder(w).Encode(CreateEnvironmentDraftResponse{
					ChangeRequestID:      "EXAMPLE",
					LatestRevisionNumber: 32423432,
				})
				require.NoError(t, err)
				w.WriteHeader(http.StatusOK)
			},
		)

		changeRequestID, diags, err := client.CreateEnvironmentDraft(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			yaml,
			tag,
		)
		require.NoError(t, err)
		assert.Equal(t, "EXAMPLE", changeRequestID)
		require.Len(t, diags, 0)
	})

	t.Run("Diags", func(t *testing.T) {
		t.Parallel()
		expected := []EnvironmentDiagnostic{
			{
				Range: &cloudapitype.EscRange{
					Environment: "test-env",
					Begin:       cloudapitype.EscPos{Line: 42, Column: 1},
					End:         cloudapitype.EscPos{Line: 42, Column: 42},
				},
				Summary: "diag 1",
			},
			{
				Range: &cloudapitype.EscRange{
					Environment: "import-env",
					Begin:       cloudapitype.EscPos{Line: 1, Column: 2},
					End:         cloudapitype.EscPos{Line: 3, Column: 4},
				},
				Summary: "diag 2",
			},
		}

		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/test-project/test-env/drafts",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadRequest)

				err := json.NewEncoder(w).Encode(EnvironmentErrorResponse{
					Code:        400,
					Message:     "bad request",
					Diagnostics: expected,
				})
				require.NoError(t, err)
			},
		)

		changeRequestID, diags, err := client.CreateEnvironmentDraft(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			nil,
			"",
		)
		require.Equal(t, "", changeRequestID)
		assert.Equal(t, expected, diags)
		require.NoError(t, err)
	})

	t.Run("Diags only", func(t *testing.T) {
		t.Parallel()
		expected := []EnvironmentDiagnostic{
			{
				Range: &cloudapitype.EscRange{
					Environment: "test-env",
					Begin:       cloudapitype.EscPos{Line: 42, Column: 1},
					End:         cloudapitype.EscPos{Line: 42, Column: 42},
				},
				Summary: "diag 1",
			},
			{
				Range: &cloudapitype.EscRange{
					Environment: "import-env",
					Begin:       cloudapitype.EscPos{Line: 1, Column: 2},
					End:         cloudapitype.EscPos{Line: 3, Column: 4},
				},
				Summary: "diag 2",
			},
		}

		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/test-project/test-env/drafts",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadRequest)

				err := json.NewEncoder(w).Encode(EnvironmentErrorResponse{Diagnostics: expected})
				require.NoError(t, err)
			},
		)

		changeRequestID, diags, err := client.CreateEnvironmentDraft(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			nil,
			"",
		)
		require.Equal(t, "", changeRequestID)
		assert.Equal(t, expected, diags)
		require.NoError(t, err)
	})

	t.Run("Conflict", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/test-project/test-env/drafts",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusConflict)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    409,
					Message: "conflict",
				})
				require.NoError(t, err)
			},
		)
		changeRequestID, _, err := client.CreateEnvironmentDraft(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			nil,
			"",
		)
		require.Equal(t, "", changeRequestID)
		assert.ErrorContains(t, err, "conflict")
	})
}

func TestListChangeRequests(t *testing.T) {
	t.Parallel()
	path := "/api/change-requests/test-org"
	client := newTestClient(t, http.MethodGet, path, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "environment", r.URL.Query().Get("entityType"))
		assert.Equal(t, "token", r.URL.Query().Get("continuationToken"))
		err := json.NewEncoder(w).Encode(ListChangeRequestsResponse{
			ChangeRequests: []ChangeRequest{{ID: "EXAMPLE"}},
		})
		require.NoError(t, err)
	})

	crs, next, err := client.ListChangeRequests(t.Context(), "test-org", "token")
	require.NoError(t, err)
	assert.Equal(t, []ChangeRequest{{ID: "EXAMPLE"}}, crs)
	assert.Equal(t, "", next)
}

func TestListChangeRequestsForEntity(t *testing.T) {
	t.Parallel()
	path := "/api/change-requests/test-org"
	client := newTestClient(t, http.MethodGet, path, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "policy_exceptions", r.URL.Query().Get("entityType"))
		assert.False(t, r.URL.Query().Has("continuationToken"))
		err := json.NewEncoder(w).Encode(ListChangeRequestsResponse{
			ChangeRequests:    []ChangeRequest{{ID: "EXAMPLE"}},
			ContinuationToken: "next",
		})
		require.NoError(t, err)
	})

	crs, next, err := client.ListChangeRequestsForEntity(t.Context(), "test-org", "policy_exceptions", "")
	require.NoError(t, err)
	assert.Equal(t, []ChangeRequest{{ID: "EXAMPLE"}}, crs)
	assert.Equal(t, "next", next)
}

func TestSubmitChangeRequest(t *testing.T) {
	t.Parallel()
	t.Run("OK - nil description", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodPost,
			"/api/change-requests/test-org/EXAMPLE/submit",
			func(w http.ResponseWriter, r *http.Request) {
				expectedBody := SubmitChangeRequestRequest{}
				expectedBodyJSON, err := json.Marshal(expectedBody)
				require.NoError(t, err)
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				assert.Equal(t, expectedBodyJSON, body)

				w.WriteHeader(http.StatusOK)
			},
		)

		err := client.SubmitChangeRequest(t.Context(), "test-org", "EXAMPLE", nil)
		require.NoError(t, err)
	})

	t.Run("OK - empty description", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodPost,
			"/api/change-requests/test-org/EXAMPLE/submit",
			func(w http.ResponseWriter, r *http.Request) {
				expectedBody := SubmitChangeRequestRequest{}
				expectedBodyJSON, err := json.Marshal(expectedBody)
				require.NoError(t, err)
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				assert.Equal(t, expectedBodyJSON, body)

				w.WriteHeader(http.StatusOK)
			},
		)

		err := client.SubmitChangeRequest(t.Context(), "test-org", "EXAMPLE", nil)
		require.NoError(t, err)
	})

	t.Run("OK - description provided", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodPost,
			"/api/change-requests/test-org/EXAMPLE/submit",
			func(w http.ResponseWriter, r *http.Request) {
				description := "test description"
				expectedBody := SubmitChangeRequestRequest{Description: &description}
				expectedBodyJSON, err := json.Marshal(expectedBody)
				require.NoError(t, err)
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				assert.Equal(t, expectedBodyJSON, body)

				w.WriteHeader(http.StatusOK)
			},
		)

		description := "test description"
		err := client.SubmitChangeRequest(t.Context(), "test-org", "EXAMPLE", &description)
		require.NoError(t, err)
	})

	t.Run("Already submitted", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodPost,
			"/api/change-requests/test-org/EXAMPLE/submit",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadRequest)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    400,
					Message: "Bad Request: change request must be in draft status to submit (current status: ready): invalid request",
				})
				require.NoError(t, err)
			},
		)

		err := client.SubmitChangeRequest(t.Context(), "test-org", "EXAMPLE", nil)
		assert.ErrorContains(t, err, "change request must be in draft status to submit ")
	})
}

func TestDeleteEnvironment(t *testing.T) {
	t.Parallel()
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodDelete,
			"/api/esc/environments/test-org/test-project/test-env",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			},
		)
		err := client.DeleteEnvironment(t.Context(), "test-org", "test-project", "test-env")
		require.NoError(t, err)
	})
}

func TestOpenEnvironment(t *testing.T) {
	t.Parallel()
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		const expectedID = "open-id"
		duration := 2 * time.Hour

		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/test-project/test-env/open",
			func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, duration.String(), r.URL.Query().Get("duration"))

				err := json.NewEncoder(w).Encode(map[string]any{"id": expectedID})
				require.NoError(t, err)
			},
		)

		id, diags, err := client.OpenEnvironment(t.Context(), "test-org", "test-project", "test-env", "", duration)
		require.NoError(t, err)
		assert.Equal(t, expectedID, id)
		assert.Empty(t, diags)
	})

	t.Run("Revision", func(t *testing.T) {
		t.Parallel()
		const expectedID = "open-id"
		duration := 2 * time.Hour

		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/test-project/test-env/versions/42/open",
			func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, duration.String(), r.URL.Query().Get("duration"))

				err := json.NewEncoder(w).Encode(map[string]any{"id": expectedID})
				require.NoError(t, err)
			},
		)

		id, diags, err := client.OpenEnvironment(t.Context(), "test-org", "test-project", "test-env", "42", duration)
		require.NoError(t, err)
		assert.Equal(t, expectedID, id)
		assert.Empty(t, diags)
	})

	t.Run("Tag", func(t *testing.T) {
		t.Parallel()
		const expectedID = "open-id"
		duration := 2 * time.Hour

		mux, client := newTestServer(t)

		mux.HandleFunc(
			"/api/esc/environments/test-org/test-project/test-env/versions/stable/open",
			func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, duration.String(), r.URL.Query().Get("duration"))

				err := json.NewEncoder(w).Encode(map[string]any{"id": expectedID})
				require.NoError(t, err)
			},
		)

		id, diags, err := client.OpenEnvironment(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			"stable",
			duration,
		)
		require.NoError(t, err)
		assert.Equal(t, expectedID, id)
		assert.Empty(t, diags)
	})

	t.Run("Diags", func(t *testing.T) {
		t.Parallel()
		expected := []EnvironmentDiagnostic{
			{
				Range: &cloudapitype.EscRange{
					Environment: "test-env",
					Begin:       cloudapitype.EscPos{Line: 42, Column: 1},
					End:         cloudapitype.EscPos{Line: 42, Column: 42},
				},
				Summary: "diag 1",
			},
			{
				Range: &cloudapitype.EscRange{
					Environment: "import-env",
					Begin:       cloudapitype.EscPos{Line: 1, Column: 2},
					End:         cloudapitype.EscPos{Line: 3, Column: 4},
				},
				Summary: "diag 2",
			},
		}

		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/test-project/test-env/open",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadRequest)

				err := json.NewEncoder(w).Encode(EnvironmentErrorResponse{
					Code:        400,
					Message:     "bad request",
					Diagnostics: expected,
				})
				require.NoError(t, err)
			},
		)

		_, diags, err := client.OpenEnvironment(t.Context(), "test-org", "test-project", "test-env", "", 2*time.Hour)
		require.NoError(t, err)
		assert.Equal(t, expected, diags)
	})

	t.Run("Diags only", func(t *testing.T) {
		t.Parallel()
		expected := []EnvironmentDiagnostic{{Summary: `unknown property "bar"`}}

		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/test-project/test-env/open",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadRequest)

				err := json.NewEncoder(w).Encode(EnvironmentErrorResponse{Diagnostics: expected})
				require.NoError(t, err)
			},
		)

		_, diags, err := client.OpenEnvironment(t.Context(), "test-org", "test-project", "test-env", "", 2*time.Hour)
		require.NoError(t, err)
		assert.Equal(t, expected, diags)
	})

	t.Run("Not found", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/test-project/test-env/open",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    404,
					Message: "not found",
				})
				require.NoError(t, err)
			},
		)

		_, _, err := client.OpenEnvironment(t.Context(), "test-org", "test-project", "test-env", "", 2*time.Hour)
		assert.ErrorContains(t, err, "not found")
	})
}

func TestRotateEnvironment(t *testing.T) {
	t.Parallel()
	rotationPaths := []string{"a.b", "c"}
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		expectedBody := "{\"Paths\":[\"a.b\",\"c\"]}"

		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/test-project/test-env/rotate",
			func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				assert.Equal(t, expectedBody, string(body))

				err = json.NewEncoder(w).Encode(map[string]any{})
				require.NoError(t, err)
			},
		)

		_, diags, err := client.RotateEnvironment(t.Context(), "test-org", "test-project", "test-env", rotationPaths)
		require.NoError(t, err)
		assert.Empty(t, diags)
	})

	t.Run("Diags", func(t *testing.T) {
		t.Parallel()
		expected := []EnvironmentDiagnostic{
			{
				Range: &cloudapitype.EscRange{
					Environment: "test-env",
					Begin:       cloudapitype.EscPos{Line: 42, Column: 1},
					End:         cloudapitype.EscPos{Line: 42, Column: 42},
				},
				Summary: "diag 1",
			},
			{
				Range: &cloudapitype.EscRange{
					Environment: "import-env",
					Begin:       cloudapitype.EscPos{Line: 1, Column: 2},
					End:         cloudapitype.EscPos{Line: 3, Column: 4},
				},
				Summary: "diag 2",
			},
		}

		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/test-project/test-env/rotate",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadRequest)

				err := json.NewEncoder(w).Encode(EnvironmentErrorResponse{
					Code:        400,
					Message:     "bad request",
					Diagnostics: expected,
				})
				require.NoError(t, err)
			},
		)

		_, diags, err := client.RotateEnvironment(t.Context(), "test-org", "test-project", "test-env", rotationPaths)
		require.NoError(t, err)
		assert.Equal(t, expected, diags)
	})

	t.Run("Not found", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/test-project/test-env/rotate",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    404,
					Message: "not found",
				})
				require.NoError(t, err)
			},
		)

		_, _, err := client.RotateEnvironment(t.Context(), "test-org", "test-project", "test-env", rotationPaths)
		assert.ErrorContains(t, err, "not found")
	})
}

func TestEncryptSecrets(t *testing.T) {
	t.Parallel()
	const path = "/api/esc/environments/test-org/test-project/test-env/encrypt-secrets"

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(t, http.MethodPost, path, func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Plaintexts []string `json:"plaintexts"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Equal(t, []string{
				base64.StdEncoding.EncodeToString([]byte("first")),
				base64.StdEncoding.EncodeToString([]byte{0x00, 0xff, 0x10}),
			}, body.Plaintexts)

			require.NoError(t, json.NewEncoder(w).Encode(map[string]any{
				"ciphertexts": []string{"ct-first", "ct-second"},
			}))
		})

		ciphertexts, err := client.EncryptSecrets(
			t.Context(), "test-org", "test-project", "test-env", [][]byte{[]byte("first"), {0x00, 0xff, 0x10}})
		require.NoError(t, err)
		assert.Equal(t, []string{"ct-first", "ct-second"}, ciphertexts)
	})

	t.Run("Count mismatch", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(t, http.MethodPost, path, func(w http.ResponseWriter, r *http.Request) {
			require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"ciphertexts": []string{"ct"}}))
		})

		_, err := client.EncryptSecrets(
			t.Context(), "test-org", "test-project", "test-env", [][]byte{[]byte("a"), []byte("b")})
		assert.ErrorContains(t, err, "expected 2 ciphertexts, got 1")
	})

	t.Run("Too large", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(t, http.MethodPost, path, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			require.NoError(t, json.NewEncoder(w).Encode(apitype.ErrorResponse{
				Code:    http.StatusRequestEntityTooLarge,
				Message: "request too large",
			}))
		})

		_, err := client.EncryptSecrets(t.Context(), "test-org", "test-project", "test-env", [][]byte{[]byte("a")})
		assert.ErrorContains(t, err, "request too large")
	})
}

func TestCheckYAMLEnvironment(t *testing.T) {
	t.Parallel()
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		yaml := []byte(`{"values":{"foo":"bar"}}`)

		expected := &esc.Environment{
			Exprs:      map[string]esc.Expr{"foo": {Literal: "bar"}},
			Properties: map[string]esc.Value{"foo": esc.NewValue("bar")},
			Schema:     schema.Record(schema.BuilderMap{"foo": schema.String().Const("bar")}).Schema(),
		}

		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/yaml/check",
			func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				assert.Equal(t, yaml, body)

				err = json.NewEncoder(w).Encode(expected)
				require.NoError(t, err)
			},
		)

		env, diags, err := client.CheckYAMLEnvironment(t.Context(), "test-org", yaml)
		require.NoError(t, err)
		assert.Equal(t, expected, env)
		assert.Empty(t, diags)
	})

	t.Run("Diags", func(t *testing.T) {
		t.Parallel()
		yaml := []byte(`arbitrary`)

		expected := []EnvironmentDiagnostic{
			{
				Range: &cloudapitype.EscRange{
					Environment: "test-env",
					Begin:       cloudapitype.EscPos{Line: 42, Column: 1},
					End:         cloudapitype.EscPos{Line: 42, Column: 42},
				},
				Summary: "diag 1",
			},
			{
				Range: &cloudapitype.EscRange{
					Environment: "import-env",
					Begin:       cloudapitype.EscPos{Line: 1, Column: 2},
					End:         cloudapitype.EscPos{Line: 3, Column: 4},
				},
				Summary: "diag 2",
			},
		}

		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/yaml/check",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadRequest)

				err := json.NewEncoder(w).Encode(EnvironmentErrorResponse{
					Code:        400,
					Message:     "bad request",
					Diagnostics: expected,
				})
				require.NoError(t, err)
			},
		)

		_, diags, err := client.CheckYAMLEnvironment(t.Context(), "test-org", yaml)
		require.NoError(t, err)
		assert.Equal(t, expected, diags)
	})
}

func TestOpenYAMLEnvironment(t *testing.T) {
	t.Parallel()
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		yaml := []byte(`{"values":{"foo":"bar"}}`)

		const expectedID = "open-id"
		duration := 2 * time.Hour

		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/yaml/open",
			func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, duration.String(), r.URL.Query().Get("duration"))

				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				assert.Equal(t, yaml, body)

				err = json.NewEncoder(w).Encode(map[string]any{"id": expectedID})
				require.NoError(t, err)
			},
		)

		id, diags, err := client.OpenYAMLEnvironment(t.Context(), "test-org", yaml, duration)
		require.NoError(t, err)
		assert.Equal(t, expectedID, id)
		assert.Empty(t, diags)
	})

	t.Run("EnvironmentOverrides", func(t *testing.T) {
		t.Parallel()
		yaml := []byte(`{"values":{"foo":"bar"}}`)

		const expectedID = "open-id"
		duration := 2 * time.Hour
		overrides := map[string]string{"default/env@6": "team/replacement"}

		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/yaml/open",
			func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, duration.String(), r.URL.Query().Get("duration"))

				decoded, err := base64.RawURLEncoding.DecodeString(r.URL.Query().Get("environmentOverrides"))
				require.NoError(t, err)
				var got map[string]string
				require.NoError(t, json.Unmarshal(decoded, &got))
				assert.Equal(t, overrides, got)

				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				assert.Equal(t, yaml, body)

				err = json.NewEncoder(w).Encode(map[string]any{"id": expectedID})
				require.NoError(t, err)
			},
		)

		id, diags, err := client.OpenYAMLEnvironment(t.Context(), "test-org", yaml, duration,
			OpenYAMLOption{EnvironmentOverrides: overrides})
		require.NoError(t, err)
		assert.Equal(t, expectedID, id)
		assert.Empty(t, diags)
	})

	t.Run("NoEnvironmentOverrides", func(t *testing.T) {
		t.Parallel()
		yaml := []byte(`{"values":{"foo":"bar"}}`)

		const expectedID = "open-id"
		duration := 2 * time.Hour

		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/yaml/open",
			func(w http.ResponseWriter, r *http.Request) {
				// The query parameter must be omitted entirely when there are no overrides.
				assert.False(t, r.URL.Query().Has("environmentOverrides"))

				err := json.NewEncoder(w).Encode(map[string]any{"id": expectedID})
				require.NoError(t, err)
			},
		)

		id, _, err := client.OpenYAMLEnvironment(t.Context(), "test-org", yaml, duration)
		require.NoError(t, err)
		assert.Equal(t, expectedID, id)
	})

	t.Run("Diags", func(t *testing.T) {
		t.Parallel()
		yaml := []byte(`arbitrary`)

		expected := []EnvironmentDiagnostic{
			{
				Range: &cloudapitype.EscRange{
					Environment: "test-env",
					Begin:       cloudapitype.EscPos{Line: 42, Column: 1},
					End:         cloudapitype.EscPos{Line: 42, Column: 42},
				},
				Summary: "diag 1",
			},
			{
				Range: &cloudapitype.EscRange{
					Environment: "import-env",
					Begin:       cloudapitype.EscPos{Line: 1, Column: 2},
					End:         cloudapitype.EscPos{Line: 3, Column: 4},
				},
				Summary: "diag 2",
			},
		}

		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/yaml/open",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadRequest)

				err := json.NewEncoder(w).Encode(EnvironmentErrorResponse{
					Code:        400,
					Message:     "bad request",
					Diagnostics: expected,
				})
				require.NoError(t, err)
			},
		)

		_, diags, err := client.OpenYAMLEnvironment(t.Context(), "test-org", yaml, 2*time.Hour)
		require.NoError(t, err)
		assert.Equal(t, expected, diags)
	})
}

func TestGetOpenEnvironment(t *testing.T) {
	t.Parallel()
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		expected := &esc.Environment{
			Exprs:      map[string]esc.Expr{"foo": {Literal: "bar"}},
			Properties: map[string]esc.Value{"foo": esc.NewValue("bar")},
			Schema:     schema.Record(schema.BuilderMap{"foo": schema.String().Const("bar")}).Schema(),
		}

		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments/test-org/test-project/test-env/open/session",
			func(w http.ResponseWriter, r *http.Request) {
				err := json.NewEncoder(w).Encode(expected)
				require.NoError(t, err)
			},
		)

		env, err := client.GetOpenEnvironment(t.Context(), "test-org", "test-project", "test-env", "session")
		require.NoError(t, err)
		assert.Equal(t, expected, env)
	})

	t.Run("Not found", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments/test-org/test-project/test-env/open/session",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    404,
					Message: "not found",
				})
				require.NoError(t, err)
			},
		)

		_, err := client.GetOpenEnvironment(t.Context(), "test-org", "test-project", "test-env", "session")
		assert.ErrorContains(t, err, "not found")
	})
}

func TestGetAnonymousOpenEnvironment(t *testing.T) {
	t.Parallel()
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		expected := &esc.Environment{
			Exprs:      map[string]esc.Expr{"foo": {Literal: "bar"}},
			Properties: map[string]esc.Value{"foo": esc.NewValue("bar")},
			Schema:     schema.Record(schema.BuilderMap{"foo": schema.String().Const("bar")}).Schema(),
		}

		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments/test-org/yaml/open/session",
			func(w http.ResponseWriter, r *http.Request) {
				err := json.NewEncoder(w).Encode(expected)
				require.NoError(t, err)
			},
		)

		env, err := client.GetAnonymousOpenEnvironment(t.Context(), "test-org", "session")
		require.NoError(t, err)
		assert.Equal(t, expected, env)
	})

	t.Run("Not found", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments/test-org/yaml/open/session",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    404,
					Message: "not found",
				})
				require.NoError(t, err)
			},
		)

		_, err := client.GetAnonymousOpenEnvironment(t.Context(), "test-org", "session")
		assert.ErrorContains(t, err, "not found")
	})
}

func TestGetOpenProperty(t *testing.T) {
	t.Parallel()
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		property := `foo[0].baz["qux"]`
		expected := esc.NewValue("bar")

		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments/test-org/test-project/test-env/open/session",
			func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, property, r.URL.Query().Get("property"))

				err := json.NewEncoder(w).Encode(expected)
				require.NoError(t, err)
			},
		)

		val, err := client.GetOpenProperty(t.Context(), "test-org", "test-project", "test-env", "session", property)
		require.NoError(t, err)
		assert.Equal(t, &expected, val)
	})

	t.Run("Not found", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments/test-org/test-project/test-env/open/session",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    404,
					Message: "not found",
				})
				require.NoError(t, err)
			},
		)

		_, err := client.GetOpenProperty(t.Context(), "test-org", "test-project", "test-env", "session", "foo")
		assert.ErrorContains(t, err, "not found")
	})
}

func TestGetAnonymousOpenProperty(t *testing.T) {
	t.Parallel()
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		property := `foo[0].baz["qux"]`
		expected := esc.NewValue("bar")

		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments/test-org/yaml/open/session",
			func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, property, r.URL.Query().Get("property"))

				err := json.NewEncoder(w).Encode(expected)
				require.NoError(t, err)
			},
		)

		val, err := client.GetAnonymousOpenProperty(t.Context(), "test-org", "session", property)
		require.NoError(t, err)
		assert.Equal(t, &expected, val)
	})

	t.Run("Not found", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments/test-org/yaml/open/session",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    404,
					Message: "not found",
				})
				require.NoError(t, err)
			},
		)

		_, err := client.GetAnonymousOpenProperty(t.Context(), "test-org", "session", "foo")
		assert.ErrorContains(t, err, "not found")
	})
}

func TestGetEnvironmentTag(t *testing.T) {
	t.Parallel()
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		ts := time.Now()

		expectedTag := &EnvironmentTag{
			ID:          "1234",
			Name:        "owner",
			Value:       "pulumi",
			Created:     ts,
			Modified:    ts,
			EditorLogin: "pulumipus",
			EditorName:  "pulumipus",
		}

		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments/test-org/test-project/test-env/tags/owner",
			func(w http.ResponseWriter, r *http.Request) {
				err := json.NewEncoder(w).Encode(expectedTag)
				require.NoError(t, err)
			},
		)

		tag, err := client.GetEnvironmentTag(t.Context(), "test-org", "test-project", "test-env", "owner")

		require.NoError(t, err)
		assert.Equal(t, expectedTag.ID, tag.ID)
		assert.Equal(t, expectedTag.Created.UTC(), tag.Created.UTC())
		assert.Equal(t, expectedTag.Modified.UTC(), tag.Modified.UTC())
		assert.Equal(t, expectedTag.Name, tag.Name)
		assert.Equal(t, expectedTag.Value, tag.Value)
		assert.Equal(t, expectedTag.EditorLogin, tag.EditorLogin)
		assert.Equal(t, expectedTag.EditorName, tag.EditorName)
	})

	t.Run("Not found", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments/test-org/test-project/test-env/tags/owner",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    http.StatusNotFound,
					Message: http.StatusText(http.StatusNotFound),
				})
				require.NoError(t, err)
			},
		)

		_, err := client.GetEnvironmentTag(t.Context(), "test-org", "test-project", "test-env", "owner")
		assert.ErrorContains(t, err, http.StatusText(http.StatusNotFound))
	})
}

func TestListEnvironmentTags(t *testing.T) {
	t.Parallel()
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		after := "10"
		count := 5

		ts := time.Now()

		expectedTag := &EnvironmentTag{
			ID:          "1234",
			Name:        "owner",
			Value:       "pulumi",
			Created:     ts,
			Modified:    ts,
			EditorLogin: "pulumipus",
			EditorName:  "pulumipus",
		}
		expected := ListEnvironmentTagsResponse{
			Tags: map[string]*EnvironmentTag{
				"owner": expectedTag,
			},
			NextToken: "16",
		}

		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments/test-org/test-project/test-env/tags",
			func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, after, r.URL.Query().Get("after"))
				assert.Equal(t, strconv.Itoa(count), r.URL.Query().Get("count"))

				err := json.NewEncoder(w).Encode(expected)
				require.NoError(t, err)
			},
		)

		val, next, err := client.ListEnvironmentTags(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			ListEnvironmentTagsOptions{
				After: after,
				Count: &count,
			},
		)
		tag := val[0]

		require.NoError(t, err)
		require.Len(t, expected.Tags, 1)
		assert.Equal(t, expectedTag.ID, tag.ID)
		assert.Equal(t, expectedTag.Created.UTC(), tag.Created.UTC())
		assert.Equal(t, expectedTag.Modified.UTC(), tag.Modified.UTC())
		assert.Equal(t, expectedTag.Name, tag.Name)
		assert.Equal(t, expectedTag.Value, tag.Value)
		assert.Equal(t, expectedTag.EditorLogin, tag.EditorLogin)
		assert.Equal(t, expectedTag.EditorName, tag.EditorName)
		assert.Equal(t, expected.NextToken, next)
	})

	t.Run("Not found", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments/test-org/test-project/test-env/tags",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    http.StatusNotFound,
					Message: http.StatusText(http.StatusNotFound),
				})
				require.NoError(t, err)
			},
		)

		_, _, err := client.ListEnvironmentTags(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			ListEnvironmentTagsOptions{},
		)
		assert.ErrorContains(t, err, http.StatusText(http.StatusNotFound))
	})
}

func TestCreateEnvironmentTags(t *testing.T) {
	t.Parallel()
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		ts := time.Now()

		expectedTag := &EnvironmentTag{
			ID:          "1234",
			Name:        "owner",
			Value:       "pulumi",
			Created:     ts,
			Modified:    ts,
			EditorLogin: "pulumipus",
			EditorName:  "pulumipus",
		}

		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/test-project/test-env/tags",
			func(w http.ResponseWriter, r *http.Request) {
				err := json.NewEncoder(w).Encode(expectedTag)
				require.NoError(t, err)
			},
		)

		val, err := client.CreateEnvironmentTag(t.Context(), "test-org", "test-project", "test-env", "owner", "pulumi")
		require.NoError(t, err)
		assert.Equal(t, expectedTag.ID, val.ID)
		assert.Equal(t, expectedTag.Created.UTC(), val.Created.UTC())
		assert.Equal(t, expectedTag.Modified.UTC(), val.Modified.UTC())
		assert.Equal(t, expectedTag.Name, val.Name)
		assert.Equal(t, expectedTag.Value, val.Value)
		assert.Equal(t, expectedTag.EditorLogin, val.EditorLogin)
		assert.Equal(t, expectedTag.EditorName, val.EditorName)
	})

	t.Run("Bad request", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodPost,
			"/api/esc/environments/test-org/test-project/test-env/tags",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    http.StatusBadRequest,
					Message: http.StatusText(http.StatusBadRequest),
				})
				require.NoError(t, err)
			},
		)

		_, err := client.CreateEnvironmentTag(t.Context(), "test-org", "test-project", "test-env", "owner", "pulumi")
		assert.ErrorContains(t, err, http.StatusText(http.StatusBadRequest))
	})
}

func TestUpdateEnvironmentTags(t *testing.T) {
	t.Parallel()
	t.Run("OK - value only", func(t *testing.T) {
		t.Parallel()
		ts := time.Now()

		expectedBody := UpdateEnvironmentTagRequest{
			CurrentTag: TagRequest{
				Value: "pulumi",
			},
			NewTag: TagRequest{
				Value: "pulumipus",
			},
		}

		expectedTag := &EnvironmentTag{
			ID:          "1234",
			Name:        "owner",
			Value:       "pulumipus",
			Created:     ts,
			Modified:    ts,
			EditorLogin: "pulumipus",
			EditorName:  "pulumipus",
		}

		client := newTestClient(
			t,
			http.MethodPatch,
			"/api/esc/environments/test-org/test-project/test-env/tags/owner",
			func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				expectedBodyJSON, err := json.Marshal(expectedBody)
				require.NoError(t, err)
				assert.Equal(t, expectedBodyJSON, body)

				err = json.NewEncoder(w).Encode(expectedTag)
				require.NoError(t, err)
			},
		)

		val, err := client.UpdateEnvironmentTag(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			"owner",
			"pulumi",
			"",
			"pulumipus",
		)
		require.NoError(t, err)
		assert.Equal(t, expectedTag.ID, val.ID)
		assert.Equal(t, expectedTag.Created.UTC(), val.Created.UTC())
		assert.Equal(t, expectedTag.Modified.UTC(), val.Modified.UTC())
		assert.Equal(t, expectedTag.Name, val.Name)
		assert.Equal(t, expectedTag.Value, val.Value)
		assert.Equal(t, expectedTag.EditorLogin, val.EditorLogin)
		assert.Equal(t, expectedTag.EditorName, val.EditorName)
	})

	t.Run("OK - key only", func(t *testing.T) {
		t.Parallel()
		ts := time.Now()

		expectedBody := UpdateEnvironmentTagRequest{
			CurrentTag: TagRequest{
				Value: "pulumi",
			},
			NewTag: TagRequest{
				Name: "team",
			},
		}

		expectedTag := &EnvironmentTag{
			ID:          "1234",
			Name:        "team",
			Value:       "pulumi",
			Created:     ts,
			Modified:    ts,
			EditorLogin: "pulumipus",
			EditorName:  "pulumipus",
		}

		client := newTestClient(
			t,
			http.MethodPatch,
			"/api/esc/environments/test-org/test-project/test-env/tags/owner",
			func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				expectedBodyJSON, err := json.Marshal(expectedBody)
				require.NoError(t, err)
				assert.Equal(t, expectedBodyJSON, body)

				err = json.NewEncoder(w).Encode(expectedTag)
				require.NoError(t, err)
			},
		)

		val, err := client.UpdateEnvironmentTag(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			"owner",
			"pulumi",
			"team",
			"",
		)
		require.NoError(t, err)
		assert.Equal(t, expectedTag.ID, val.ID)
		assert.Equal(t, expectedTag.Created.UTC(), val.Created.UTC())
		assert.Equal(t, expectedTag.Modified.UTC(), val.Modified.UTC())
		assert.Equal(t, expectedTag.Name, val.Name)
		assert.Equal(t, expectedTag.Value, val.Value)
		assert.Equal(t, expectedTag.EditorLogin, val.EditorLogin)
		assert.Equal(t, expectedTag.EditorName, val.EditorName)
	})

	t.Run("Not found", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodPatch,
			"/api/esc/environments/test-org/test-project/test-env/tags/owner",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    http.StatusNotFound,
					Message: http.StatusText(http.StatusNotFound),
				})
				require.NoError(t, err)
			},
		)

		_, err := client.UpdateEnvironmentTag(
			t.Context(),
			"test-org",
			"test-project",
			"test-env",
			"owner",
			"pulumi",
			"team",
			"",
		)
		assert.ErrorContains(t, err, http.StatusText(http.StatusNotFound))
	})
}

func TestDeleteEnvironmentTags(t *testing.T) {
	t.Parallel()
	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodDelete,
			"/api/esc/environments/test-org/test-project/test-env/tags/tagName",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			},
		)

		err := client.DeleteEnvironmentTag(t.Context(), "test-org", "test-project", "test-env", "tagName")
		require.NoError(t, err)
	})

	t.Run("Not found", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodDelete,
			"/api/esc/environments/test-org/test-project/test-env/tags/tagName",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    http.StatusNotFound,
					Message: http.StatusText(http.StatusNotFound),
				})
				require.NoError(t, err)
			},
		)

		err := client.DeleteEnvironmentTag(t.Context(), "test-org", "test-project", "test-env", "tagName")
		assert.ErrorContains(t, err, http.StatusText(http.StatusNotFound))
	})
}

func TestServerErrorRequestID(t *testing.T) {
	t.Parallel()
	t.Run("500 with request ID", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments",
			func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Pulumi-Request-ID", "test-req-id-123")
				w.WriteHeader(http.StatusInternalServerError)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    500,
					Message: "internal server error",
				})
				require.NoError(t, err)
			},
		)

		_, _, err := client.ListEnvironments(t.Context(), "")
		assert.ErrorContains(t, err, "internal server error")
		assert.ErrorContains(t, err, "(Request ID: test-req-id-123)")
	})

	t.Run("500 without request ID", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    500,
					Message: "internal server error",
				})
				require.NoError(t, err)
			},
		)

		_, _, err := client.ListEnvironments(t.Context(), "")
		assert.ErrorContains(t, err, "internal server error")
		assert.NotContains(t, err.Error(), "Request ID")
	})

	t.Run("4xx does not include request ID", func(t *testing.T) {
		t.Parallel()
		client := newTestClient(
			t,
			http.MethodGet,
			"/api/esc/environments",
			func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Pulumi-Request-ID", "test-req-id-456")
				w.WriteHeader(http.StatusBadRequest)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    400,
					Message: "bad request",
				})
				require.NoError(t, err)
			},
		)

		_, _, err := client.ListEnvironments(t.Context(), "")
		assert.ErrorContains(t, err, "bad request")
		assert.NotContains(t, err.Error(), "Request ID")
	})
}

func TestGetDefaultOrg(t *testing.T) {
	t.Parallel()
	t.Run("Not Found", func(t *testing.T) {
		t.Parallel()
		// GIVEN
		client := newTestClient(
			t,
			http.MethodGet,
			"/api/user/organizations/default",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)

				err := json.NewEncoder(w).Encode(apitype.ErrorResponse{
					Code:    http.StatusNotFound,
					Message: http.StatusText(http.StatusNotFound),
				})
				require.NoError(t, err)
			},
		)

		// WHEN
		orgName, err := client.GetDefaultOrg(t.Context())

		// THEN
		// We should gracefully swallow the 404.
		require.NoError(t, err)
		assert.Empty(t, orgName)
	})
}

func TestOpenEnvironmentDraftRevision(t *testing.T) {
	t.Parallel()

	zero := 0
	cases := []struct {
		name     string
		revision *int
		query    string
	}{
		{"nil sends no revision", nil, "duration=1h0m0s"},
		{"zero is sent", &zero, "duration=1h0m0s&revision=0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			client := newTestClient(
				t,
				http.MethodPost,
				"/api/esc/environments/test-org/test-project/test-env/drafts/cr-1/open",
				func(w http.ResponseWriter, r *http.Request) {
					assert.Equal(t, tc.query, r.URL.RawQuery)
					require.NoError(t, json.NewEncoder(w).Encode(map[string]string{"id": "open-1"}))
				},
			)

			id, diags, err := client.OpenEnvironmentDraft(
				t.Context(), "test-org", "test-project", "test-env", "cr-1", tc.revision, time.Hour)
			require.NoError(t, err)
			require.Empty(t, diags)
			assert.Equal(t, "open-1", id)
		})
	}
}

func TestListEnvironmentChangeRequests(t *testing.T) {
	t.Parallel()

	path := "/api/change-requests/test-org"
	client := newTestClient(t, http.MethodGet, path, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "environment", r.URL.Query().Get("entityType"))
		assert.Equal(t, "env-id", r.URL.Query().Get("entityId"))
		var body string
		switch token := r.URL.Query().Get("continuationToken"); token {
		case "":
			body = `{"changeRequests":[{"id":"cr-1","status":"draft","action":"update",` +
				`"createdBy":{"githubLogin":"alice"}}],"continuationToken":"page-2"}`
		case "page-2":
			body = `{"changeRequests":[{"id":"cr-2","status":"pending","action":"update",` +
				`"createdBy":{"githubLogin":"bob"}}],"continuationToken":null}`
		default:
			assert.Failf(t, "unexpected continuation token", "%q", token)
		}
		_, err := w.Write([]byte(body))
		require.NoError(t, err)
	})

	crs, err := client.ListEnvironmentChangeRequests(t.Context(), "test-org", "env-id")
	require.NoError(t, err)
	require.Len(t, crs, 2)
	assert.Equal(t, "cr-1", crs[0].ID)
	assert.Equal(t, "draft", crs[0].Status)
	assert.Equal(t, "update", crs[0].Action)
	assert.Equal(t, "alice", crs[0].CreatedBy.GithubLogin)
	assert.Equal(t, "cr-2", crs[1].ID)
	assert.Equal(t, "bob", crs[1].CreatedBy.GithubLogin)
}
