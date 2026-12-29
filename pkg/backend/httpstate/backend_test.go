// Copyright 2016, Pulumi Corporation.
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
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/auth/credentialhelper"
	"github.com/pulumi/pulumi/pkg/v3/backend"
	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	"github.com/pulumi/pulumi/pkg/v3/engine"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/stack"
	"github.com/pulumi/pulumi/pkg/v3/secrets"
	"github.com/pulumi/pulumi/pkg/v3/secrets/b64"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/promise"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/sig"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/testing/diagtest"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
)

func TestCommandNameContext(t *testing.T) {
	t.Parallel()

	_, ok := commandNameFromContext(t.Context())
	assert.False(t, ok)

	ctx := ContextWithCommandName(t.Context(), "pulumi new")
	name, ok := commandNameFromContext(ctx)
	assert.True(t, ok)
	assert.Equal(t, "pulumi new", name)
}

func TestWelcomeUserNewProjectHint(t *testing.T) {
	t.Parallel()

	for _, newProjectHint := range []bool{true, false} {
		t.Run(fmt.Sprintf("newProjectHint=%v", newProjectHint), func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			welcomeUser(&buf, display.Options{Color: colors.Never}, "https://app.pulumi.com", newProjectHint)
			assert.Contains(t, buf.String(), "Welcome to Pulumi!")
			assert.Equal(t, newProjectHint, strings.Contains(buf.String(), "New to Pulumi?"))
		})
	}
}

//nolint:paralleltest // mutates global configuration
func TestEnabledFullyQualifiedStackNames(t *testing.T) {
	// Arrange
	ptesting.RequireSecret(t, "PULUMI_ACCESS_TOKEN")

	ctx := t.Context()

	_, err := NewLoginManager().Login(ctx, client.PulumiCloudURL, false, "", "", nil, true, display.Options{})
	require.NoError(t, err)

	b, err := New(ctx, diagtest.LogSink(t), client.PulumiCloudURL, &workspace.Project{Name: "testproj"}, false,
		NewClientSource(credentialhelper.NewSession(io.Discard), diagtest.LogSink(t)),
	)
	require.NoError(t, err)

	stackName := ptesting.RandomStackName()
	ref, err := b.ParseStackReference(stackName)
	require.NoError(t, err)

	s, err := b.CreateStack(ctx, ref, "", nil, nil)
	require.NoError(t, err)
	defer func() {
		_, err := b.RemoveStack(ctx, s, true /*force*/, false /*removeBackups*/)
		require.NoError(t, err)
	}()

	previous := cmdutil.FullyQualifyStackNames
	expected := s.Ref().FullyQualifiedName().String()

	// Act
	cmdutil.FullyQualifyStackNames = true
	defer func() { cmdutil.FullyQualifyStackNames = previous }()

	actual := s.Ref().String()

	// Assert
	assert.Equal(t, expected, actual)
}

//nolint:paralleltest // mutates global configuration
func TestDisabledFullyQualifiedStackNames(t *testing.T) {
	// Arrange
	ptesting.RequireSecret(t, "PULUMI_ACCESS_TOKEN")

	ctx := t.Context()

	_, err := NewLoginManager().Login(ctx, client.PulumiCloudURL, false, "", "", nil, true, display.Options{})
	require.NoError(t, err)

	b, err := New(ctx, diagtest.LogSink(t), client.PulumiCloudURL, &workspace.Project{Name: "testproj"}, false,
		NewClientSource(credentialhelper.NewSession(io.Discard), diagtest.LogSink(t)),
	)
	require.NoError(t, err)

	stackName := ptesting.RandomStackName()
	ref, err := b.ParseStackReference(stackName)
	require.NoError(t, err)

	s, err := b.CreateStack(ctx, ref, "", nil, nil)
	require.NoError(t, err)
	defer func() {
		_, err := b.RemoveStack(ctx, s, true /*force*/, false /*removeBackups*/)
		require.NoError(t, err)
	}()

	previous := cmdutil.FullyQualifyStackNames
	expected := s.Ref().Name().String()

	// Act
	cmdutil.FullyQualifyStackNames = false
	defer func() { cmdutil.FullyQualifyStackNames = previous }()

	actual := s.Ref().String()

	// Assert
	assert.Equal(t, expected, actual)
}

func TestCloudBackendGetCurrentUserOrg(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		tokenInfo  *workspace.TokenInformation
		defaultOrg string
		defaultErr error
		expected   string
	}{
		{
			name:     "personal token returns the login",
			expected: "login",
		},
		{
			name:       "personal token ignores the default org",
			defaultOrg: "default-org",
			expected:   "login",
		},
		{
			name:       "organization token returns the login",
			tokenInfo:  &workspace.TokenInformation{Name: "t", Organization: "Default Org"},
			defaultOrg: "default-org",
			expected:   "login",
		},
		{
			name:       "service principal token returns the default org, not the organization display name",
			tokenInfo:  &workspace.TokenInformation{Name: "t", Organization: "Default Org", ServicePrincipal: "ci-bot"},
			defaultOrg: "default-org",
			expected:   "default-org",
		},
		{
			name:      "service principal token without a default org returns the login",
			tokenInfo: &workspace.TokenInformation{Name: "t", Organization: "Default Org", ServicePrincipal: "ci-bot"},
			expected:  "login",
		},
		{
			name:       "team token returns the default org, not the organization display name",
			tokenInfo:  &workspace.TokenInformation{Name: "t", Organization: "Default Org", Team: "my-team"},
			defaultOrg: "default-org",
			expected:   "default-org",
		},
		{
			name:      "team token without a default org returns the login",
			tokenInfo: &workspace.TokenInformation{Name: "t", Team: "my-team"},
			expected:  "login",
		},
		{
			name:       "team token returns the login when the default org lookup fails",
			tokenInfo:  &workspace.TokenInformation{Name: "t", Organization: "Default Org", Team: "my-team"},
			defaultErr: errors.New("lookup failed"),
			expected:   "login",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			user := &promise.CompletionSource[userInfo]{}
			user.MustFulfill(userInfo{username: "login", tokenInfo: c.tokenInfo})
			defaultOrg := &promise.CompletionSource[string]{}
			if c.defaultErr != nil {
				defaultOrg.MustReject(c.defaultErr)
			} else {
				defaultOrg.MustFulfill(c.defaultOrg)
			}
			b := &cloudBackend{userInfo: user.Promise(), defaultOrg: defaultOrg.Promise()}

			org, err := b.GetCurrentUserOrg(t.Context())
			require.NoError(t, err)
			assert.Equal(t, c.expected, org)
		})
	}
}

func TestURLIsConsoleRoot(t *testing.T) {
	t.Parallel()

	// A new user's orgs aren't named after their login, so a URL ending in the login would 404.
	user := &promise.CompletionSource[userInfo]{}
	user.MustFulfill(userInfo{username: "jane", organizations: []string{"jane-org"}})
	b := &cloudBackend{url: "https://api.pulumi.com", userInfo: user.Promise()}

	assert.Equal(t, "https://app.pulumi.com", b.URL())
}

func TestValueOrDefaultURL(t *testing.T) {
	t.Run("TestValueOrDefault", func(t *testing.T) {
		current := ""
		mock := &pkgWorkspace.MockContext{
			GetStoredCredentialsF: func() (workspace.Credentials, error) {
				return workspace.Credentials{
					Current: current,
				}, nil
			},
		}

		// Validate trailing slash gets cut
		assert.Equal(t, "https://api-test1.pulumi.com", ValueOrDefaultURL(mock, "https://api-test1.pulumi.com/"))

		// Validate no-op case
		assert.Equal(t, "https://api-test2.pulumi.com", ValueOrDefaultURL(mock, "https://api-test2.pulumi.com"))

		// Validate trailing slash in pre-set env var is unchanged
		t.Setenv("PULUMI_API", "https://api-test3.pulumi.com/")
		assert.Equal(t, "https://api-test3.pulumi.com/", ValueOrDefaultURL(mock, ""))
		t.Setenv("PULUMI_API", "")

		// Validate current credentials URL is used
		current = "https://api-test4.pulumi.com"
		assert.Equal(t, "https://api-test4.pulumi.com", ValueOrDefaultURL(mock, ""))

		// Unless the current credentials URL is a filestate url
		current = "s3://test"
		assert.Equal(t, "https://api.pulumi.com", ValueOrDefaultURL(mock, ""))
	})
}

// TestDefaultOrganizationPriority tests the priority of the default organization.
// The priority is:
// 1. The default organization.
// 2. The user's organization.
func TestDefaultOrganizationPriority(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		getDefaultOrg func() (string, error)
		getUserOrg    func() (string, error)
		wantOrg       string
		wantErr       bool
	}{
		{
			name: "default org set",
			getDefaultOrg: func() (string, error) {
				return "default-org", nil
			},
			getUserOrg: func() (string, error) {
				return "", nil
			},
			wantOrg: "default-org",
		},
		{
			name: "user org set",
			getDefaultOrg: func() (string, error) {
				return "", nil
			},
			getUserOrg: func() (string, error) {
				return "user-org", nil
			},
			wantOrg: "user-org",
		},
		{
			name: "no org set",
			getDefaultOrg: func() (string, error) {
				return "", nil
			},
			getUserOrg: func() (string, error) {
				return "", nil
			},
			wantErr: true,
		},
		{
			name: "both orgs set",
			getDefaultOrg: func() (string, error) {
				return "default-org", nil
			},
			getUserOrg: func() (string, error) {
				return "user-org", nil
			},
			wantOrg: "default-org",
		},
		{
			name: "default org set, user org error",
			getDefaultOrg: func() (string, error) {
				return "default-org", nil
			},
			getUserOrg: func() (string, error) {
				return "", errors.New("user org error")
			},
			wantOrg: "default-org",
		},
		{
			name: "user org set, default org error",
			getDefaultOrg: func() (string, error) {
				return "", errors.New("default org error")
			},
			getUserOrg: func() (string, error) {
				return "user-org", nil
			},
			wantOrg: "user-org",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			org, err := inferOrg(t.Context(), tt.getDefaultOrg, tt.getUserOrg)
			if tt.wantErr {
				assert.Error(t, err) //nolint:forbidigo // pre-existing
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.wantOrg, org)
		})
	}
}

func TestDoesProjectExistForbiddenDefaultOrg(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		rw.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(server.Close)

	defaultOrg := &promise.CompletionSource[string]{}
	defaultOrg.MustFulfill("some-org")
	b := &cloudBackend{
		client:     client.NewClient(server.URL, "test-token", false, diagtest.LogSink(t)),
		d:          diagtest.LogSink(t),
		defaultOrg: defaultOrg.Promise(),
	}

	_, err := b.DoesProjectExist(t.Context(), "", "proj")
	require.ErrorContains(t, err, `the organization "some-org" set as the default organization`)
	require.ErrorContains(t, err, "`pulumi org set-default`")
	require.ErrorIs(t, err, backenderr.ErrForbidden)

	_, err = b.DoesProjectExist(t.Context(), "explicit-org", "proj")
	require.ErrorIs(t, err, backenderr.ErrForbidden)
	require.NotContains(t, err.Error(), "set-default")
}

func TestCreateStackInaccessibleDefaultOrg(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		rw.WriteHeader(http.StatusNotFound)
		_, err := rw.Write([]byte(`{"code": 404, "message": "Not Found: Organization 'some-org' not found"}`))
		require.NoError(t, err)
	}))
	t.Cleanup(server.Close)

	defaultOrg := &promise.CompletionSource[string]{}
	defaultOrg.MustFulfill("some-org")
	b := &cloudBackend{
		client:     client.NewClient(server.URL, "test-token", false, diagtest.LogSink(t)),
		d:          diagtest.LogSink(t),
		defaultOrg: defaultOrg.Promise(),
	}

	_, err := b.CreateStack(t.Context(), cloudBackendReference{
		owner:   "some-org",
		project: "proj",
		name:    tokens.MustParseStackName("dev"),
	}, t.TempDir(), nil, nil)
	require.ErrorContains(t, err, `the organization "some-org" set as the default organization`)
	require.ErrorContains(t, err, "`pulumi org set-default`")

	_, err = b.CreateStack(t.Context(), cloudBackendReference{
		owner:   "other-org",
		project: "proj",
		name:    tokens.MustParseStackName("dev"),
	}, t.TempDir(), nil, nil)
	require.Error(t, err) //nolint:forbidigo // pre-existing
	require.NotContains(t, err.Error(), "set-default")
}

func TestNewDefaultOrgResolution(t *testing.T) {
	ctx := t.Context()

	tests := []struct {
		name                 string
		envOrg               string
		configuredOrg        string
		serviceOrg           string
		expectedOrg          string
		expectedDefaultCalls int
	}{
		{
			name:                 "prefers env var default org",
			envOrg:               "env-org",
			configuredOrg:        "configured-org",
			serviceOrg:           "service-org",
			expectedOrg:          "env-org",
			expectedDefaultCalls: 0,
		},
		{
			name:                 "prefers configured default org",
			configuredOrg:        "configured-org",
			serviceOrg:           "service-org",
			expectedOrg:          "configured-org",
			expectedDefaultCalls: 0,
		},
		{
			name:                 "falls back to service default org",
			serviceOrg:           "service-org",
			expectedOrg:          "service-org",
			expectedDefaultCalls: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("PULUMI_HOME", t.TempDir())
			t.Setenv("PULUMI_DEFAULT_ORGANIZATION", tt.envOrg)

			defaultOrgCalls := 0
			server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
				switch req.URL.Path {
				case "/api/capabilities":
					err := json.NewEncoder(rw).Encode(apitype.CapabilitiesResponse{})
					require.NoError(t, err)
				case "/api/user":
					err := json.NewEncoder(rw).Encode(map[string]any{
						"githubLogin":   "test-user",
						"organizations": []map[string]string{},
					})
					require.NoError(t, err)
				case "/api/user/organizations/default":
					defaultOrgCalls++
					err := json.NewEncoder(rw).Encode(apitype.GetDefaultOrganizationResponse{
						GitHubLogin: tt.serviceOrg,
					})
					require.NoError(t, err)
				default:
					panic(fmt.Sprintf("Path not supported: %v", req.URL.Path))
				}
			}))
			t.Cleanup(server.Close)

			err := workspace.StoreAccount(server.URL, workspace.Account{
				AccessToken: testJWT,
			}, true)
			require.NoError(t, err)

			if tt.configuredOrg != "" {
				err = workspace.SetBackendConfigDefaultOrg(server.URL, tt.configuredOrg)
				require.NoError(t, err)
			}

			b, err := New(ctx, diagtest.LogSink(t), server.URL, nil, false,
				NewClientSource(credentialhelper.NewSession(io.Discard), diagtest.LogSink(t)),
			)
			require.NoError(t, err)

			// New spawns goroutines that may log to the test's diag sink;
			// wait for them before the test finishes.
			cb := b.(*cloudBackend)
			_, _ = cb.capabilities.Result(ctx)
			_, _ = cb.userInfo.Result(ctx)

			org, err := b.GetDefaultOrg(ctx)
			require.NoError(t, err)
			assert.Equal(t, tt.expectedOrg, org)
			assert.Equal(t, tt.expectedDefaultCalls, defaultOrgCalls)
		})
	}
}

func TestParseStackReferenceExplicitOrgBeatsEnvVar(t *testing.T) {
	ctx := t.Context()

	t.Setenv("PULUMI_HOME", t.TempDir())
	t.Setenv("PULUMI_DEFAULT_ORGANIZATION", "env-org")

	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/capabilities":
			err := json.NewEncoder(rw).Encode(apitype.CapabilitiesResponse{})
			require.NoError(t, err)
		case "/api/user":
			err := json.NewEncoder(rw).Encode(map[string]any{
				"githubLogin":   "test-user",
				"organizations": []map[string]string{},
			})
			require.NoError(t, err)
		default:
			panic(fmt.Sprintf("Path not supported: %v", req.URL.Path))
		}
	}))
	t.Cleanup(server.Close)

	err := workspace.StoreAccount(server.URL, workspace.Account{
		AccessToken: testJWT,
	}, true)
	require.NoError(t, err)

	b, err := New(ctx, diagtest.LogSink(t), server.URL, &workspace.Project{Name: "proj"}, false,
		NewClientSource(credentialhelper.NewSession(io.Discard), diagtest.LogSink(t)),
	)
	require.NoError(t, err)

	// New spawns goroutines that may log to the test's diag sink;
	// wait for them before the test finishes.
	cb := b.(*cloudBackend)
	_, _ = cb.capabilities.Result(ctx)
	_, _ = cb.userInfo.Result(ctx)

	ref, err := b.ParseStackReference("explicit-org/proj/stack")
	require.NoError(t, err)
	assert.Equal(t, "explicit-org", ref.(cloudBackendReference).owner)

	ref, err = b.ParseStackReference("stack")
	require.NoError(t, err)
	assert.Equal(t, "env-org", ref.(cloudBackendReference).owner)
}

//nolint:paralleltest // mutates global state
func TestDisableIntegrityChecking(t *testing.T) {
	ptesting.RequireSecret(t, "PULUMI_ACCESS_TOKEN")

	ctx := t.Context()

	_, err := NewLoginManager().Login(ctx, client.PulumiCloudURL, false, "", "", nil, true, display.Options{})
	require.NoError(t, err)

	b, err := New(ctx, diagtest.LogSink(t), client.PulumiCloudURL, &workspace.Project{Name: "testproj"}, false,
		NewClientSource(credentialhelper.NewSession(io.Discard), diagtest.LogSink(t)),
	)
	require.NoError(t, err)

	stackName := ptesting.RandomStackName()
	ref, err := b.ParseStackReference(stackName)
	require.NoError(t, err)

	s, err := b.CreateStack(ctx, ref, "", nil, nil)
	require.NoError(t, err)
	defer func() {
		_, err := b.RemoveStack(ctx, s, true /*force*/, false /*removeBackups*/)
		require.NoError(t, err)
	}()

	// make up a bad stack
	deployment := apitype.UntypedDeployment{
		Version: 3,
		Deployment: json.RawMessage(`{
			"resources": [
				{
					"urn": "urn:pulumi:stack::proj::type::name1",
					"type": "type",
					"parent": "urn:pulumi:stack::proj::type::name2"
				},
				{
					"urn": "urn:pulumi:stack::proj::type::name2",
					"type": "type"
				}
			]
		}`),
	}

	// Import deployment doesn't verify the deployment
	err = b.ImportDeployment(ctx, s, &deployment)
	require.NoError(t, err)

	backend.DisableIntegrityChecking = false
	snap, err := s.Snapshot(ctx, b64.Base64SecretsProvider)
	require.ErrorContains(t, err,
		"child resource urn:pulumi:stack::proj::type::name1's parent urn:pulumi:stack::proj::type::name2 comes after it")
	assert.Nil(t, snap)

	backend.DisableIntegrityChecking = true
	snap, err = s.Snapshot(ctx, b64.Base64SecretsProvider)
	require.NoError(t, err)
	require.NotNil(t, snap)
}

func TestCloudBackend_GetCloudRegistry(t *testing.T) {
	t.Parallel()
	mockClient := &client.Client{}
	b := &cloudBackend{
		client: mockClient,
		d:      diag.DefaultSink(io.Discard, io.Discard, diag.FormatOptions{Color: colors.Never}),
	}

	registry, err := b.GetCloudRegistry()
	require.NoError(t, err)
	require.NotNil(t, registry)

	_, ok := registry.(*cloudRegistry)
	assert.True(t, ok, "expected registry to be a cloudRegistry")
}

// Bit of an integration test.
// That we can render engine events, send them to the backend, and get a summary back.
func TestCopilotExplainer(t *testing.T) {
	t.Parallel()

	copilotResponse, err := json.Marshal(apitype.CopilotResponse{
		ThreadMessages: []apitype.CopilotThreadMessage{
			{
				Role:    "assistant",
				Kind:    "response",
				Content: json.RawMessage(`"Test summary of changes"`),
			},
		},
	})
	require.NoError(t, err)

	// Create a mock transport that
	// 1. captures the request to assert on
	// 2. returns our test response
	var requestBody []byte
	mockTransport := &mockTransport{
		roundTrip: func(req *http.Request) (*http.Response, error) {
			var err error
			requestBody, err = io.ReadAll(req.Body)
			if err != nil {
				return nil, err
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewReader(copilotResponse)),
				Header:     make(http.Header),
			}, nil
		},
	}

	// Create a backend and API client using our mock transport
	apiClient := client.NewClient(client.PulumiCloudURL, "test-token", false, diagtest.LogSink(t))
	apiClient.WithHTTPClient(&http.Client{Transport: mockTransport})
	b := &cloudBackend{
		client: apiClient,
		d:      diagtest.LogSink(t),
	}

	// Call explainer
	stackRef := cloudBackendReference{
		name:    tokens.MustParseStackName("foo"),
		owner:   "test-owner",
		project: "test-project",
	}
	op := backend.UpdateOperation{
		Proj: &workspace.Project{Name: "test-project"},
		Opts: backend.UpdateOptions{
			Display: display.Options{
				Color: colors.Never,
			},
		},
	}
	events := []engine.Event{
		engine.NewEvent(engine.StdoutEventPayload{
			Message: "Hello, world!",
			Color:   colors.Never,
		}),
	}
	summary, err := b.Explain(t.Context(), stackRef, apitype.UpdateUpdate, op, events)

	// Verify results
	require.NoError(t, err)
	assert.Contains(t, summary, "Test summary of changes")
	assert.Contains(t, string(requestBody), "Hello, world!")
}

type mockTransport struct {
	roundTrip func(*http.Request) (*http.Response, error)
}

func (t *mockTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.roundTrip(req)
}

//nolint:paralleltest // mutates global configuration
func TestListStackNames(t *testing.T) {
	// Arrange
	ptesting.RequireSecret(t, "PULUMI_ACCESS_TOKEN")

	ctx := t.Context()

	_, err := NewLoginManager().Login(ctx, client.PulumiCloudURL, false, "", "", nil, true, display.Options{})
	require.NoError(t, err)

	b, err := New(ctx, diagtest.LogSink(t), client.PulumiCloudURL, &workspace.Project{Name: "testproj-list-stacks"}, false,
		NewClientSource(credentialhelper.NewSession(io.Discard), diagtest.LogSink(t)),
	)
	require.NoError(t, err)

	// Create test stacks
	numStacks := 3
	stackNames := make([]string, numStacks)
	stacks := make([]backend.Stack, numStacks)

	for i := range numStacks {
		stackName := ptesting.RandomStackName()
		stackNames[i] = stackName
		ref, err := b.ParseStackReference(stackName)
		require.NoError(t, err)

		s, err := b.CreateStack(ctx, ref, "", nil, nil)
		require.NoError(t, err)
		stacks[i] = s
	}

	// Cleanup stacks
	defer func() {
		for _, s := range stacks {
			_, err := b.RemoveStack(ctx, s, true /*force*/, false /*removeBackups*/)
			require.NoError(t, err)
		}
	}()

	// Add a small delay to allow for eventual consistency
	time.Sleep(1 * time.Second)

	// Test ListStackNames with limited pagination to avoid excessive stack accumulation
	projectName := "testproj-list-stacks"
	filter := backend.ListStackNamesFilter{
		Project: &projectName, // Filter to just our test project to reduce scope
	}
	var allStackRefs []backend.StackReference
	var token backend.ContinuationToken
	maxPages := 10 // Increase from 5 to 10 to give more chances to find stacks

	// Fetch limited pages to test pagination functionality
	foundAllTestStacks := false
	for range maxPages {
		stackRefs, nextToken, err := b.ListStackNames(ctx, filter, token)
		require.NoError(t, err)

		allStackRefs = append(allStackRefs, stackRefs...)

		// Check if we found all our test stacks - compare against both simple and fully qualified names
		foundStacks := make(map[string]bool)
		for _, stackRef := range allStackRefs {
			// Add both the simple name and the fully qualified name
			foundStacks[stackRef.Name().String()] = true
			foundStacks[stackRef.FullyQualifiedName().String()] = true
		}

		foundCount := 0
		for _, expectedName := range stackNames {
			// Check if we can find the stack by either simple name or fully qualified name
			if foundStacks[expectedName] {
				foundCount++
			} else {
				// Also check if the stack reference's simple name matches
				for _, stackRef := range allStackRefs {
					if stackRef.Name().String() == expectedName {
						foundCount++
						break
					}
				}
			}
		}

		if foundCount == numStacks {
			foundAllTestStacks = true
			break
		}

		if nextToken == nil {
			break
		}
		token = nextToken
	}

	// Verify we found at least our test stacks within the limited pages
	assert.True(t, foundAllTestStacks, "Should find all test stacks within first few pages")

	// Add debug information if test fails
	if !foundAllTestStacks {
		t.Logf("Created stacks: %v", stackNames)
		t.Logf("Found %d stacks in total", len(allStackRefs))
		foundStackNames := make([]string, 0, len(allStackRefs))
		for _, stackRef := range allStackRefs {
			foundStackNames = append(foundStackNames, stackRef.Name().String())
		}
		t.Logf("Found stack names: %v", foundStackNames)
	}

	// Verify that ListStackNames returns StackReference objects (not StackSummary)
	assert.IsType(t, []backend.StackReference{}, allStackRefs)

	// Verify basic pagination works (should have at least one page of results)
	assert.Greater(t, len(allStackRefs), 0, "Should return at least some stack references")
}

//nolint:paralleltest // mutates global configuration
func TestListStackNamesVsListStacks(t *testing.T) {
	// Arrange
	ptesting.RequireSecret(t, "PULUMI_ACCESS_TOKEN")

	ctx := t.Context()

	_, err := NewLoginManager().Login(ctx, client.PulumiCloudURL, false, "", "", nil, true, display.Options{})
	require.NoError(t, err)

	b, err := New(ctx, diagtest.LogSink(t), client.PulumiCloudURL, &workspace.Project{Name: "testproj-list-stacks"}, false,
		NewClientSource(credentialhelper.NewSession(io.Discard), diagtest.LogSink(t)),
	)
	require.NoError(t, err)

	// Create a test stack
	stackName := ptesting.RandomStackName()
	ref, err := b.ParseStackReference(stackName)
	require.NoError(t, err)

	s, err := b.CreateStack(ctx, ref, "", nil, nil)
	require.NoError(t, err)
	defer func() {
		_, err := b.RemoveStack(ctx, s, true /*force*/, false /*removeBackups*/)
		require.NoError(t, err)
	}()

	// Add a small delay to allow for eventual consistency
	time.Sleep(1 * time.Second)

	// Test both methods with limited pagination to avoid excessive stack accumulation
	projectName := "testproj-list-stacks"
	filter := backend.ListStacksFilter{
		Project: &projectName, // Filter to just our test project to reduce scope
	}
	maxPages := 10

	// Test ListStacks with limited pagination
	var allSummaries []backend.StackSummary
	var token1 backend.ContinuationToken
	foundTestStackInSummaries := false

	for range maxPages {
		summaries, nextToken, err := b.ListStacks(ctx, filter, token1)
		require.NoError(t, err)

		allSummaries = append(allSummaries, summaries...)

		// Check if we found our test stack - compare against both simple and fully qualified names
		for _, summary := range summaries {
			if summary.Name().Name().String() == stackName ||
				summary.Name().FullyQualifiedName().String() == stackName ||
				summary.Name().String() == stackName {
				foundTestStackInSummaries = true
				break
			}
		}

		if foundTestStackInSummaries || nextToken == nil {
			break
		}
		token1 = nextToken
	}

	// Test ListStackNames with limited pagination
	var allStackRefs []backend.StackReference
	var token2 backend.ContinuationToken
	foundTestStackInRefs := false

	// Convert to ListStackNamesFilter for the ListStackNames call
	namesFilter := backend.ListStackNamesFilter{
		Project:      filter.Project,
		Organization: filter.Organization,
	}

	for range maxPages {
		stackRefs, nextToken, err := b.ListStackNames(ctx, namesFilter, token2)
		require.NoError(t, err)

		allStackRefs = append(allStackRefs, stackRefs...)

		// Check if we found our test stack - compare against both simple and fully qualified names
		for _, stackRef := range stackRefs {
			if stackRef.Name().String() == stackName ||
				stackRef.FullyQualifiedName().String() == stackName ||
				stackRef.String() == stackName {
				foundTestStackInRefs = true
				break
			}
		}

		if foundTestStackInRefs || nextToken == nil {
			break
		}
		token2 = nextToken
	}

	// Verify both methods found our test stack
	assert.True(t, foundTestStackInSummaries, "Test stack should be found in ListStacks results")
	assert.True(t, foundTestStackInRefs, "Test stack should be found in ListStackNames results")

	// Add debug information if tests fail
	if !foundTestStackInSummaries || !foundTestStackInRefs {
		t.Logf("Created stack: %s", stackName)
		t.Logf("Found %d summaries, %d stack refs", len(allSummaries), len(allStackRefs))

		if !foundTestStackInSummaries && len(allSummaries) > 0 {
			summaryNames := make([]string, 0, len(allSummaries))
			for _, summary := range allSummaries {
				summaryNames = append(summaryNames, summary.Name().Name().String())
			}
			t.Logf("Summary names: %v", summaryNames)
		}

		if !foundTestStackInRefs && len(allStackRefs) > 0 {
			refNames := make([]string, 0, len(allStackRefs))
			for _, stackRef := range allStackRefs {
				refNames = append(refNames, stackRef.Name().String())
			}
			t.Logf("Stack ref names: %v", refNames)
		}
	}

	// Verify both methods return some results
	assert.Greater(t, len(allSummaries), 0, "ListStacks should return at least some results")
	assert.Greater(t, len(allStackRefs), 0, "ListStackNames should return at least some results")

	// Verify that both methods are consistent in their pagination behavior
	// (both should either have more pages or both should be done)
	assert.IsType(t, []backend.StackSummary{}, allSummaries)
	assert.IsType(t, []backend.StackReference{}, allStackRefs)
}

func TestCreateStackDeploymentSchemaVersion(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	var lastRequest *http.Request

	var lastUntypedDeployment *apitype.UntypedDeployment

	handleLastRequest := func() {
		var req apitype.CreateStackRequest
		err := json.NewDecoder(lastRequest.Body).Decode(&req)
		assert.Equal(t, "/api/stacks/owner/project", lastRequest.URL.Path)
		require.NoError(t, err)
		require.NotNil(t, req.State)
		lastUntypedDeployment = req.State
	}

	var v4 bool

	capabilities := func() []apitype.APICapabilityConfig {
		if v4 {
			return []apitype.APICapabilityConfig{{
				Capability:    cloudapitype.AppAPICapabilityDeploymentSchemaVersion,
				Version:       1,
				Configuration: json.RawMessage(`{"version":4}`),
			}}
		}
		return nil
	}

	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/capabilities":
			resp := apitype.CapabilitiesResponse{Capabilities: capabilities()}
			err := json.NewEncoder(rw).Encode(resp)
			require.NoError(t, err)
		case "/api/user":
			resp := map[string]any{
				"githubLogin":   "test-user",
				"organizations": []map[string]string{},
			}
			err := json.NewEncoder(rw).Encode(resp)
			require.NoError(t, err)
		case "/api/user/organizations/default":
			resp := apitype.GetDefaultOrganizationResponse{
				GitHubLogin: "owner",
			}
			err := json.NewEncoder(rw).Encode(resp)
			require.NoError(t, err)
		case "/api/stacks/owner/project":
			lastRequest = req
			rw.WriteHeader(200)
			message := `{}`
			rbytes, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			_, err = rw.Write([]byte(message))
			require.NoError(t, err)
			req.Body = io.NopCloser(bytes.NewBuffer(rbytes))
		default:
			panic(fmt.Sprintf("Path not supported: %v", req.URL.Path))
		}
	}))
	defer server.Client()

	sink := diag.DefaultSink(io.Discard, io.Discard, diag.FormatOptions{Color: colors.Never})
	b, err := New(ctx, sink, server.URL, nil, false, NewClientSource(credentialhelper.NewSession(io.Discard), sink))
	require.NoError(t, err)

	ref, err := b.ParseStackReference("owner/project/stack")
	require.NoError(t, err)

	// Test 1: v4 not supported: send v3 expect v3.

	_, err = b.CreateStack(ctx, ref, "", &apitype.UntypedDeployment{
		Version:    3,
		Deployment: json.RawMessage("{}"),
	}, nil)
	require.NoError(t, err)

	handleLastRequest()
	assert.Equal(t, 3, lastUntypedDeployment.Version)
	assert.Empty(t, lastUntypedDeployment.Features)

	// Test 2: v4 not supported: send v4 expect v3.

	_, err = b.CreateStack(ctx, ref, "", &apitype.UntypedDeployment{
		Version:    4,
		Features:   []string{"refreshBeforeUpdate"},
		Deployment: json.RawMessage("{}"),
	}, nil)
	require.NoError(t, err)

	handleLastRequest()
	assert.Equal(t, 3, lastUntypedDeployment.Version)
	assert.Empty(t, lastUntypedDeployment.Features)

	// Test 3: v4 supported: send v3 expect v3.

	v4 = true
	b, err = New(ctx, sink, server.URL, nil, false, NewClientSource(credentialhelper.NewSession(io.Discard), sink))
	require.NoError(t, err)

	_, err = b.CreateStack(ctx, ref, "", &apitype.UntypedDeployment{
		Version:    3,
		Deployment: json.RawMessage("{}"),
	}, nil)
	require.NoError(t, err)

	handleLastRequest()
	assert.Equal(t, 3, lastUntypedDeployment.Version)
	assert.Empty(t, lastUntypedDeployment.Features)

	// Test 4: v4 supported: send v4 expect v4.

	_, err = b.CreateStack(ctx, ref, "", &apitype.UntypedDeployment{
		Version:    4,
		Features:   []string{"refreshBeforeUpdate"},
		Deployment: json.RawMessage("{}"),
	}, nil)
	require.NoError(t, err)

	handleLastRequest()
	assert.Equal(t, 4, lastUntypedDeployment.Version)
	assert.Equal(t, []string{"refreshBeforeUpdate"}, lastUntypedDeployment.Features)
}

// TestCreateStackDisplaysBackendMessages verifies that backend-vended messages on the
// CreateStackResponse (e.g. an expired trial warning) flow through the client into the
// cloudBackend without breaking stack creation, and that displayBackendMessages renders
// them via the diag sink.
func TestCreateStackDisplaysBackendMessages(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	const trialWarning = "Your organization's trial has expired. " +
		"Please contact sales@pulumi.com to upgrade."

	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/capabilities":
			err := json.NewEncoder(rw).Encode(apitype.CapabilitiesResponse{})
			require.NoError(t, err)
		case "/api/user":
			err := json.NewEncoder(rw).Encode(map[string]any{
				"githubLogin":   "test-user",
				"organizations": []map[string]string{},
			})
			require.NoError(t, err)
		case "/api/user/organizations/default":
			err := json.NewEncoder(rw).Encode(apitype.GetDefaultOrganizationResponse{
				GitHubLogin: "owner",
			})
			require.NoError(t, err)
		case "/api/stacks/owner/project":
			rw.WriteHeader(http.StatusOK)
			err := json.NewEncoder(rw).Encode(apitype.CreateStackResponse{
				Messages: []apitype.Message{{
					Severity: apitype.MessageSeverityWarning,
					Message:  trialWarning,
				}},
			})
			require.NoError(t, err)
		default:
			panic(fmt.Sprintf("Path not supported: %v", req.URL.Path))
		}
	}))
	t.Cleanup(server.Close)

	sink := diag.DefaultSink(io.Discard, io.Discard, diag.FormatOptions{Color: colors.Never})
	b, err := New(ctx, sink, server.URL, nil, false, NewClientSource(credentialhelper.NewSession(io.Discard), sink))
	require.NoError(t, err)

	ref, err := b.ParseStackReference("owner/project/stack")
	require.NoError(t, err)

	// CreateStack should succeed and the warning message should not interfere with
	// stack creation; it is rendered via cmdutil.Diag() as a side effect.
	s, err := b.CreateStack(ctx, ref, "", nil, nil)
	require.NoError(t, err)
	require.NotNil(t, s)

	// Exercise displayBackendMessages directly with each severity, including an
	// unknown one, so the helper's switch arms are all covered. The expired-trial
	// warning is the primary case driving this test.
	displayBackendMessages([]apitype.Message{
		{Severity: apitype.MessageSeverityWarning, Message: trialWarning},
		{Severity: apitype.MessageSeverityError, Message: "test error"},
		{Severity: apitype.MessageSeverityInfo, Message: "test info"},
		{Severity: "mystery", Message: "unknown severity"},
	})

	// Empty input is a no-op and must not panic.
	displayBackendMessages(nil)
}

func TestImportDeploymentSchemaVersion(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	var lastRequest *http.Request

	var lastUntypedDeployment *apitype.UntypedDeployment

	handleLastRequest := func() {
		var req apitype.UntypedDeployment
		err := json.NewDecoder(lastRequest.Body).Decode(&req)
		assert.Equal(t, "/api/stacks/owner/project/stack/import", lastRequest.URL.Path)
		require.NoError(t, err)
		lastUntypedDeployment = &req
	}

	var v4 bool

	capabilities := func() []apitype.APICapabilityConfig {
		if v4 {
			return []apitype.APICapabilityConfig{{
				Capability:    cloudapitype.AppAPICapabilityDeploymentSchemaVersion,
				Version:       1,
				Configuration: json.RawMessage(`{"version":4}`),
			}}
		}
		return nil
	}

	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/capabilities":
			resp := apitype.CapabilitiesResponse{Capabilities: capabilities()}
			err := json.NewEncoder(rw).Encode(resp)
			require.NoError(t, err)
		case "/api/user":
			resp := map[string]any{
				"githubLogin":   "test-user",
				"organizations": []map[string]string{},
			}
			err := json.NewEncoder(rw).Encode(resp)
			require.NoError(t, err)
		case "/api/user/organizations/default":
			resp := apitype.GetDefaultOrganizationResponse{
				GitHubLogin: "owner",
			}
			err := json.NewEncoder(rw).Encode(resp)
			require.NoError(t, err)
		case "/api/stacks/owner/project":
			rw.WriteHeader(200)
			_, err := rw.Write([]byte("{}"))
			require.NoError(t, err)
		case "/api/stacks/owner/project/stack/import":
			lastRequest = req
			rw.WriteHeader(200)
			message := `{}`
			reader, err := gzip.NewReader(req.Body)
			require.NoError(t, err)
			defer reader.Close()
			rbytes, err := io.ReadAll(reader)
			require.NoError(t, err)
			_, err = rw.Write([]byte(message))
			require.NoError(t, err)
			req.Body = io.NopCloser(bytes.NewBuffer(rbytes))
		case "/api/stacks/owner/project/stack/update":
			resp := apitype.UpdateResults{
				Status: cloudapitype.AppUpdateStatusSucceeded,
			}
			err := json.NewEncoder(rw).Encode(resp)
			require.NoError(t, err)
		default:
			panic(fmt.Sprintf("Path not supported: %v", req.URL.Path))
		}
	}))
	defer server.Client()

	sink := diag.DefaultSink(io.Discard, io.Discard, diag.FormatOptions{Color: colors.Never})
	b, err := New(ctx, sink, server.URL, nil, false, NewClientSource(credentialhelper.NewSession(io.Discard), sink))
	require.NoError(t, err)

	ref, err := b.ParseStackReference("owner/project/stack")
	require.NoError(t, err)

	s, err := b.CreateStack(ctx, ref, "", nil, nil)
	require.NoError(t, err)

	// Test 1: v4 not supported: send v3 expect v3.

	err = b.ImportDeployment(ctx, s, &apitype.UntypedDeployment{
		Version:    3,
		Deployment: json.RawMessage("{}"),
	})
	require.NoError(t, err)

	handleLastRequest()
	assert.Equal(t, 3, lastUntypedDeployment.Version)
	assert.Empty(t, lastUntypedDeployment.Features)

	// Test 2: v4 not supported: send v4 expect v3.

	err = b.ImportDeployment(ctx, s, &apitype.UntypedDeployment{
		Version:    4,
		Features:   []string{"refreshBeforeUpdate"},
		Deployment: json.RawMessage("{}"),
	})
	require.NoError(t, err)

	handleLastRequest()
	assert.Equal(t, 3, lastUntypedDeployment.Version)
	assert.Empty(t, lastUntypedDeployment.Features)

	// Test 3: v4 supported: send v3 expect v3.

	v4 = true
	b, err = New(ctx, sink, server.URL, nil, false, NewClientSource(credentialhelper.NewSession(io.Discard), sink))
	require.NoError(t, err)

	err = b.ImportDeployment(ctx, s, &apitype.UntypedDeployment{
		Version:    3,
		Deployment: json.RawMessage("{}"),
	})
	require.NoError(t, err)

	handleLastRequest()
	assert.Equal(t, 3, lastUntypedDeployment.Version)
	assert.Empty(t, lastUntypedDeployment.Features)

	// Test 4: v4 supported: send v4 expect v4.

	err = b.ImportDeployment(ctx, s, &apitype.UntypedDeployment{
		Version:    4,
		Features:   []string{"refreshBeforeUpdate"},
		Deployment: json.RawMessage("{}"),
	})
	require.NoError(t, err)

	handleLastRequest()
	assert.Equal(t, 4, lastUntypedDeployment.Version)
	assert.Equal(t, []string{"refreshBeforeUpdate"}, lastUntypedDeployment.Features)
}

func TestIsExplainPreviewEnabled(t *testing.T) {
	t.Parallel()

	enabled := true
	b := &cloudBackend{
		neoEnabledForCurrentProject: &enabled,
		capabilities: promise.Run(func() (apitype.Capabilities, error) {
			return apitype.Capabilities{CopilotExplainPreviewV1: true}, nil
		}),
		d: diag.DefaultSink(io.Discard, io.Discard, diag.FormatOptions{Color: colors.Never}),
	}

	result := b.IsExplainPreviewEnabled(t.Context(), display.Options{})
	assert.True(t, result)
}

func TestCreateNeoTaskOnError(t *testing.T) {
	t.Parallel()

	t.Run("empty output returns nil", func(t *testing.T) {
		t.Parallel()

		b := &cloudBackend{
			client: &client.Client{},
			d:      diagtest.LogSink(t),
		}
		stackRef := cloudBackendReference{
			name:    tokens.MustParseStackName("my-stack"),
			owner:   "my-org",
			project: "my-project",
		}

		resp, err := b.createNeoTaskOnError(t.Context(), "", stackRef, display.Options{})
		require.NoError(t, err)
		assert.Nil(t, resp)
	})

	t.Run("bad stack reference returns error", func(t *testing.T) {
		t.Parallel()

		b := &cloudBackend{
			client: &client.Client{},
			d:      diagtest.LogSink(t),
		}
		resp, err := b.createNeoTaskOnError(t.Context(), "some error", nil, display.Options{})
		require.Error(t, err) //nolint:forbidigo // pre-existing
		assert.Nil(t, resp)
	})

	t.Run("success", func(t *testing.T) {
		t.Parallel()

		neoResponse, err := json.Marshal(client.NeoTaskResponse{TaskID: "task_abc123"})
		require.NoError(t, err)

		var capturedBody []byte
		mockTransport := &mockTransport{
			roundTrip: func(req *http.Request) (*http.Response, error) {
				capturedBody, err = io.ReadAll(req.Body)
				if err != nil {
					return nil, err
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader(neoResponse)),
					Header:     make(http.Header),
				}, nil
			},
		}

		apiClient := client.NewClient(client.PulumiCloudURL, "test-token", false, diagtest.LogSink(t))
		apiClient.WithHTTPClient(&http.Client{Transport: mockTransport})
		b := &cloudBackend{
			client: apiClient,
			d:      diagtest.LogSink(t),
		}

		stackRef := cloudBackendReference{
			name:    tokens.MustParseStackName("my-stack"),
			owner:   "my-org",
			project: "my-project",
		}

		resp, err := b.createNeoTaskOnError(t.Context(), "resource failed to create", stackRef, display.Options{})
		require.NoError(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, "task_abc123", resp.TaskID)

		assert.Contains(
			t, string(capturedBody),
			"Help me debug the following Pulumi error for project my-project and stack my-stack",
		)
		assert.Contains(t, string(capturedBody), "resource failed to create")
	})

	t.Run("API error is propagated", func(t *testing.T) {
		t.Parallel()

		mockTransport := &mockTransport{
			roundTrip: func(req *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusInternalServerError,
					Body:       io.NopCloser(bytes.NewReader([]byte(`{"code":500,"message":"server error"}`))),
					Header:     make(http.Header),
				}, nil
			},
		}

		apiClient := client.NewClient(client.PulumiCloudURL, "test-token", false, diagtest.LogSink(t))
		apiClient.WithHTTPClient(&http.Client{Transport: mockTransport})
		b := &cloudBackend{
			client: apiClient,
			d:      diagtest.LogSink(t),
		}

		stackRef := cloudBackendReference{
			name:    tokens.MustParseStackName("my-stack"),
			owner:   "my-org",
			project: "my-project",
		}

		resp, err := b.createNeoTaskOnError(t.Context(), "something broke", stackRef, display.Options{})
		require.Error(t, err) //nolint:forbidigo // pre-existing
		assert.Nil(t, resp)
	})
}

func TestRunEngineActionPropagatesSnapshotJournalerError(t *testing.T) {
	t.Parallel()

	stackName, err := tokens.ParseStackName("stack")
	require.NoError(t, err)
	mgr := failingSecretsManager{err: errors.New("encrypt boom")}
	snap := &deploy.Snapshot{
		Resources: []*pkgresource.State{{
			Type: tokens.Type("test:index:Resource"),
			URN: resource.NewURN(
				stackName.Q(), tokens.PackageName("project"), "",
				tokens.Type("test:index:Resource"), "resource"),
			Outputs: resource.PropertyMap{
				"secret": resource.MakeSecret(resource.NewProperty("value")),
			},
		}},
	}
	fx := newRunEngineActionFixture(t, snap, nil, mgr)

	updateStartedEvent := engine.NewEvent(engine.UpdateStartedEventPayload{
		UpdateID:  "update-id",
		Version:   3,
		Permalink: "https://app.pulumi.com/org/proj/stack/updates/3",
	})
	callerEvents := make(chan engine.Event, 10)

	var runErr error
	require.NotPanics(t, func() {
		_, _, _, runErr = fx.backend.runEngineAction(
			t.Context(), apitype.UpdateUpdate, fx.stackRef, fx.op, fx.update,
			"lease-token", "", updateStartedEvent, callerEvents, false, 0,
		)
	})
	require.Error(t, runErr) //nolint:forbidigo // pre-existing
	require.ErrorContains(t, runErr, "encrypt boom")

	// The event reaches the caller synchronously as the first thing runEngineAction does, so
	// it must be there, and only it, even though this journal-init failure returns early
	// without ever closing engineEvents.
	require.Len(t, callerEvents, 1)
	got := <-callerEvents
	assert.Equal(t, engine.UpdateStartedEvent, got.Type)
	assert.Equal(t, updateStartedEvent.Payload(), got.Payload())
}

func TestRunEngineActionDeliversUpdateStartedEventWhenNewUpdateFails(t *testing.T) {
	t.Parallel()

	mgr := failingSecretsManager{err: errors.New("unused")}
	fx := newRunEngineActionFixture(t, &deploy.Snapshot{}, nil, mgr)
	// Point the stack reference at a project the fixture's server doesn't recognize, so
	// getTarget's export call 404s and newUpdate fails before any snapshot/journal code runs.
	fx.stackRef.project = tokens.Name("other-project")

	updateStartedEvent := engine.NewEvent(engine.UpdateStartedEventPayload{UpdateID: "update-id"})
	callerEvents := make(chan engine.Event, 10)

	var runErr error
	require.NotPanics(t, func() {
		_, _, _, runErr = fx.backend.runEngineAction(
			t.Context(), apitype.UpdateUpdate, fx.stackRef, fx.op, fx.update,
			"lease-token", "", updateStartedEvent, callerEvents, false, 0,
		)
	})
	require.Error(t, runErr) //nolint:forbidigo // pre-existing

	// newUpdate fails before the display goroutine ever starts; the caller is the only
	// path left that still hears about the operation having started.
	require.Len(t, callerEvents, 1)
	got := <-callerEvents
	assert.Equal(t, engine.UpdateStartedEvent, got.Type)
	assert.Equal(t, updateStartedEvent.Payload(), got.Payload())
}

type failingSecretsManager struct{ err error }

func (m failingSecretsManager) Type() string                { return "failing" }
func (m failingSecretsManager) State() json.RawMessage      { return nil }
func (m failingSecretsManager) Encrypter() config.Encrypter { return m }
func (m failingSecretsManager) Decrypter() config.Decrypter { return config.NopDecrypter }

func (m failingSecretsManager) EncryptValue(context.Context, string) (string, error) {
	return "", m.err
}

func (m failingSecretsManager) BatchEncrypt(context.Context, []string) ([]string, error) {
	return nil, m.err
}

func TestRunEngineActionPropagatesJournalManagerError(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name           string
		journalVersion int64
		snap           *deploy.Snapshot
		provider       secrets.Provider
		wantWrap       string
	}{
		{
			name:           "journalVersion=1",
			journalVersion: 1,
			snap:           &deploy.Snapshot{},
			provider:       nil,
			// Wrap from cloudJournaler.AddJournalEntry.
			wantWrap: "serializing journal entry",
		},
		{
			name:           "journalVersion=0",
			journalVersion: 0,
			snap:           &deploy.Snapshot{SecretsManager: b64.NewBase64SecretsManager()},
			provider: (&secrets.MockProvider{}).Add(b64.Type, func(json.RawMessage) (secrets.Manager, error) {
				return b64.NewBase64SecretsManager(), nil
			}),
			wantWrap: "failed to serialize journal entry",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mgr := failingBatchingSecretsManager{err: errors.New("batch boom")}
			fx := newRunEngineActionFixture(t, tc.snap, tc.provider, mgr)

			var runErr error
			require.NotPanics(t, func() {
				_, _, _, runErr = fx.backend.runEngineAction(
					t.Context(), apitype.UpdateUpdate, fx.stackRef, fx.op, fx.update,
					"lease-token", "", engine.NewEvent(engine.UpdateStartedEventPayload{}), nil, false, tc.journalVersion,
				)
			})
			require.Error(t, runErr) //nolint:forbidigo // pre-existing
			require.ErrorContains(t, runErr, "batch boom")
			require.ErrorContains(t, runErr, tc.wantWrap)
		})
	}
}

func TestCloudPersistenceSupportsStateMigrations(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                            string
		journalVersion                  int64
		journalingDisabled              bool
		expectedUsesJournal             bool
		expectedSupportsStateMigrations bool
	}{
		{
			name: "legacy snapshot", journalVersion: 0, journalingDisabled: false,
			expectedUsesJournal: false, expectedSupportsStateMigrations: true,
		},
		{
			name: "journal v1", journalVersion: 1, journalingDisabled: false,
			expectedUsesJournal: true, expectedSupportsStateMigrations: false,
		},
		{
			name: "journal v2", journalVersion: 2, journalingDisabled: false,
			expectedUsesJournal: true, expectedSupportsStateMigrations: true,
		},
		{
			name: "unknown journal version", journalVersion: 3, journalingDisabled: false,
			expectedUsesJournal: false, expectedSupportsStateMigrations: true,
		},
		{
			name: "journal v1 disabled", journalVersion: 1, journalingDisabled: true,
			expectedUsesJournal: false, expectedSupportsStateMigrations: true,
		},
		{
			name: "journal v2 disabled", journalVersion: 2, journalingDisabled: true,
			expectedUsesJournal: false, expectedSupportsStateMigrations: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.expectedUsesJournal,
				cloudPersistenceUsesJournal(tt.journalVersion, tt.journalingDisabled))
			assert.Equal(t, tt.expectedSupportsStateMigrations,
				cloudPersistenceSupportsStateMigrations(tt.journalVersion, tt.journalingDisabled))
		})
	}
}

func TestRunEngineActionCoherenceWindow(t *testing.T) {
	t.Parallel()

	stackURN := resource.NewURN("stack", "project", "", resource.RootStackType, "project-stack")
	provider := (&secrets.MockProvider{}).Add(b64.Type, func(json.RawMessage) (secrets.Manager, error) {
		return b64.NewBase64SecretsManager(), nil
	})

	cases := []struct {
		name            string
		window          string
		wantReadingID   string
		wantSentOutputs bool
	}{
		{
			name:            "in a window",
			window:          "d333a711-4aa0-402f-be6d-72af9665fc37",
			wantReadingID:   "update-id",
			wantSentOutputs: true,
		},
		{
			name: "outside a window",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			snap := &deploy.Snapshot{
				SecretsManager: b64.NewBase64SecretsManager(),
				Resources: []*pkgresource.State{{
					Type:    resource.RootStackType,
					URN:     stackURN,
					Outputs: resource.PropertyMap{"foo": resource.NewProperty("bar")},
				}},
			}
			fx := newRunEngineActionFixture(t, snap, provider, b64.NewBase64SecretsManager())
			fx.op.CoherenceWindow = tc.window
			fx.op.Scopes = backend.CancellationScopes
			fx.update.UpdateKind = apitype.DestroyUpdate

			events := make(chan engine.Event)
			readingIDs := make(chan string, 1)
			go func() {
				defer close(readingIDs)
				var seen string
				for e := range events {
					if id := fx.backend.readingUpdateID.Load(); id != nil && e.Type == engine.ResourceOutputsEvent {
						seen = *id
					}
				}
				readingIDs <- seen
			}()

			_, _, _, err := fx.backend.runEngineAction(
				t.Context(), apitype.DestroyUpdate, fx.stackRef, fx.op, fx.update,
				"lease-token", "", engine.NewEvent(engine.UpdateStartedEventPayload{UpdateID: "update-id"}),
				events, true /* dryRun */, 0,
			)
			close(events)
			require.NoError(t, err)
			assert.Equal(t, tc.wantReadingID, <-readingIDs)
			assert.Nil(t, fx.backend.readingUpdateID.Load())

			completions := fx.completions()
			require.Len(t, completions, 1)
			assert.Equal(t, cloudapitype.AppUpdateStatusSucceeded, completions[0].Status)
			if tc.wantSentOutputs {
				assert.Empty(t, completions[0].Outputs)
				require.NotNil(t, completions[0].SecretsProviders)
				assert.Equal(t, b64.Type, completions[0].SecretsProviders.Type)
			} else {
				assert.Nil(t, completions[0].Outputs)
				assert.Nil(t, completions[0].SecretsProviders)
			}
		})
	}
}

func TestCreateAndStartUpdateInACoherenceWindowSkipsThePreview(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		action      apitype.UpdateKind
		dryRun      bool
		previewOnly bool
		refused     bool
	}{
		{"the preview of an update", apitype.UpdateUpdate, true, false, true},
		{"the preview of a refresh", apitype.RefreshUpdate, true, false, true},
		{"the update itself", apitype.UpdateUpdate, false, false, false},
		{"a preview on its own", apitype.PreviewUpdate, true, false, false},
		{"a preview-only refresh", apitype.RefreshUpdate, true, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fx := newRunEngineActionFixture(t, &deploy.Snapshot{}, nil, b64.NewBase64SecretsManager())
			fx.backend.capabilities = promise.Run(func() (apitype.Capabilities, error) {
				return apitype.Capabilities{CoherenceWindowsVersion: 1, StackOutputs: true}, nil
			})
			fx.op.CoherenceWindow = "d333a711-4aa0-402f-be6d-72af9665fc37"
			fx.op.Opts.PreviewOnly = tc.previewOnly
			fx.op.M = &backend.UpdateMetadata{}

			stk := &cloudStack{ref: fx.stackRef, b: fx.backend}
			_, _, err := fx.backend.createAndStartUpdate(t.Context(), tc.action, stk, &fx.op, tc.dryRun)
			if tc.refused {
				require.ErrorContains(t, err, "pass --skip-preview")
			} else if err != nil {
				assert.NotContains(t, err.Error(), "pass --skip-preview")
			}
		})
	}
}

func TestCreateAndStartUpdateRequiresCoherenceWindowCapability(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		caps apitype.Capabilities
		want string
	}{
		{apitype.Capabilities{}, "does not support coherence windows"},
		{apitype.Capabilities{StackOutputs: true}, "does not support coherence windows"},
		{apitype.Capabilities{CoherenceWindowsVersion: 1}, "does not support coherence windows"},
		{apitype.Capabilities{CoherenceWindowsVersion: 2, StackOutputs: true}, "too old for the coherence windows"},
	} {
		fx := newRunEngineActionFixture(t, &deploy.Snapshot{}, nil, b64.NewBase64SecretsManager())
		fx.backend.capabilities = promise.Run(func() (apitype.Capabilities, error) { return tc.caps, nil })
		fx.op.CoherenceWindow = "d333a711-4aa0-402f-be6d-72af9665fc37"
		fx.op.M = &backend.UpdateMetadata{}

		stk := &cloudStack{ref: fx.stackRef, b: fx.backend}
		_, _, err := fx.backend.createAndStartUpdate(t.Context(), apitype.PreviewUpdate, stk, &fx.op, true)
		assert.ErrorContains(t, err, tc.want)
	}
}

func TestCreateAndStartUpdateSendsManagedEnvironment(t *testing.T) {
	t.Parallel()

	managed := &apitype.UpdateProgramEnvironment{BaseRevision: 7, ChangeRequestID: "cr-1"}
	for _, tc := range []struct {
		name        string
		beginUpdate bool
		path        string
	}{
		{"legacy create", false, "/api/stacks/owner/project/stack/preview"},
		{"begin-update", true, "/api/stacks/owner/project/stack/begin-update"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fx := newRunEngineActionFixture(t, &deploy.Snapshot{}, nil, b64.NewBase64SecretsManager())

			var mu sync.Mutex
			var body []byte
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == tc.path {
					raw, err := io.ReadAll(r.Body)
					require.NoError(t, err)
					mu.Lock()
					body = raw
					mu.Unlock()
				}
				http.Error(w, "stop", http.StatusInternalServerError)
			}))
			t.Cleanup(server.Close)

			sink := diag.DefaultSink(io.Discard, io.Discard, diag.FormatOptions{Color: colors.Never})
			fx.backend.client = client.NewClient(server.URL, "token", false, sink).WithHTTPClient(server.Client())
			fx.backend.capabilities = promise.Run(func() (apitype.Capabilities, error) {
				return apitype.Capabilities{BeginUpdate: tc.beginUpdate}, nil
			})
			fx.op.M = &backend.UpdateMetadata{}
			fx.op.StackConfiguration.ManagedEnvironment = managed

			stk := &cloudStack{ref: fx.stackRef, b: fx.backend}
			_, _, err := fx.backend.createAndStartUpdate(t.Context(), apitype.PreviewUpdate, stk, &fx.op, true)
			require.Error(t, err) //nolint:forbidigo // pre-existing

			mu.Lock()
			defer mu.Unlock()
			require.NotEmpty(t, body)
			var sent struct {
				Environment *apitype.UpdateProgramEnvironment `json:"environment"`
				Program     struct {
					Environment *apitype.UpdateProgramEnvironment `json:"environment"`
				} `json:"program"`
			}
			require.NoError(t, json.Unmarshal(body, &sent))
			if tc.beginUpdate {
				assert.Equal(t, managed, sent.Program.Environment)
			} else {
				assert.Equal(t, managed, sent.Environment)
			}
		})
	}
}

type runEngineActionFixture struct {
	backend     *cloudBackend
	stackRef    cloudBackendReference
	op          backend.UpdateOperation
	update      client.UpdateIdentifier
	completions func() []apitype.CompleteUpdateRequest
}

func newRunEngineActionFixture(
	t *testing.T,
	snap *deploy.Snapshot,
	secretsProvider secrets.Provider,
	opSecretsManager secrets.Manager,
) runEngineActionFixture {
	t.Helper()

	stackName, err := tokens.ParseStackName("stack")
	require.NoError(t, err)

	deployment, err := stack.SerializeUntypedDeployment(t.Context(), snap, &stack.SerializeOptions{ShowSecrets: true})
	require.NoError(t, err)

	var completionsMu sync.Mutex
	var completions []apitype.CompleteUpdateRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/update-id/complete") {
			var req apitype.CompleteUpdateRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			completionsMu.Lock()
			defer completionsMu.Unlock()
			completions = append(completions, req)
			return
		}
		switch r.URL.Path {
		case "/api/stacks/owner/project/stack/export":
			require.NoError(t, json.NewEncoder(w).Encode(apitype.ExportStackResponse(*deployment)))
		case "/api/stacks/owner/project/stack":
			require.NoError(t, json.NewEncoder(w).Encode(apitype.Stack{
				OrgName: "owner", ProjectName: "project", StackName: stackName.Q(),
			}))
		default:
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	sink := diag.DefaultSink(io.Discard, io.Discard, diag.FormatOptions{Color: colors.Never})
	apiClient := client.NewClient(server.URL, "token", false, sink).WithHTTPClient(server.Client())
	b := &cloudBackend{
		d:      sink,
		url:    server.URL,
		client: apiClient,
		capabilities: promise.Run(func() (apitype.Capabilities, error) {
			return apitype.Capabilities{}, nil
		}),
	}
	stackRef := cloudBackendReference{
		name:    stackName,
		project: tokens.Name("project"),
		owner:   "owner",
		b:       b,
	}

	op := backend.UpdateOperation{
		Proj: &workspace.Project{
			Name:    tokens.PackageName("project"),
			Runtime: workspace.NewProjectRuntimeInfo("go", nil),
		},
		Opts: backend.UpdateOptions{Display: display.Options{
			Color:            colors.Never,
			Stdout:           io.Discard,
			Stderr:           io.Discard,
			SuppressProgress: true,
		}},
		SecretsManager:  opSecretsManager,
		SecretsProvider: secretsProvider,
		StackConfiguration: backend.StackConfiguration{
			Config:    config.Map{},
			Decrypter: opSecretsManager.Decrypter(),
		},
	}
	update := client.UpdateIdentifier{
		StackIdentifier: client.StackIdentifier{Owner: "owner", Project: "project", Stack: stackName},
		UpdateID:        "update-id",
	}

	return runEngineActionFixture{
		backend:  b,
		stackRef: stackRef,
		op:       op,
		update:   update,
		completions: func() []apitype.CompleteUpdateRequest {
			completionsMu.Lock()
			defer completionsMu.Unlock()
			return slices.Clone(completions)
		},
	}
}

type failingBatchingSecretsManager struct{ err error }

func (m failingBatchingSecretsManager) Type() string                { return "failing-batch" }
func (m failingBatchingSecretsManager) State() json.RawMessage      { return nil }
func (m failingBatchingSecretsManager) Encrypter() config.Encrypter { return config.NopEncrypter }
func (m failingBatchingSecretsManager) Decrypter() config.Decrypter { return config.NopDecrypter }

func (m failingBatchingSecretsManager) BeginBatchEncryption() (stack.BatchEncrypter, stack.CompleteCrypterBatch) {
	return nopBatchEncrypter{}, func(context.Context) error { return m.err }
}

func (m failingBatchingSecretsManager) BeginBatchDecryption() (stack.BatchDecrypter, stack.CompleteCrypterBatch) {
	return nopBatchDecrypter{}, func(context.Context) error { return nil }
}

type nopBatchEncrypter struct{}

func (nopBatchEncrypter) EncryptValue(context.Context, string) (string, error) {
	return "", nil
}

func (nopBatchEncrypter) BatchEncrypt(context.Context, []string) ([]string, error) {
	return nil, nil
}

func (nopBatchEncrypter) Enqueue(context.Context, stack.SecretID, string, *apitype.SecretV1) error {
	return nil
}

type nopBatchDecrypter struct{}

func (nopBatchDecrypter) DecryptValue(context.Context, string) (string, error) {
	return "", nil
}

func (nopBatchDecrypter) BatchDecrypt(context.Context, []string) ([]string, error) {
	return nil, nil
}

func (nopBatchDecrypter) Enqueue(context.Context, string) error { return nil }

func TestShowDeploymentEventsResult(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		summaryResult apitype.OperationResult
		wantErr       string
		wantCancelled bool
	}{
		{name: "succeeded", summaryResult: apitype.OperationResultSucceeded},
		{name: "no result", summaryResult: ""},
		{name: "failed", summaryResult: apitype.OperationResultFailed, wantErr: "deployment failed"},
		{name: "canceled", summaryResult: apitype.OperationResultCanceled, wantCancelled: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
				var err error
				switch req.URL.Path {
				case "/api/stacks/org/proj/stack/deployments/deployment-id":
					err = json.NewEncoder(rw).Encode(apitype.GetDeploymentResponse{ID: "deployment-id", Status: "running"})
				case "/api/stacks/org/proj/stack/deployments/deployment-id/updates":
					err = json.NewEncoder(rw).Encode([]apitype.GetDeploymentUpdatesUpdateInfo{
						{UpdateID: "update-id", Version: 1},
					})
				case "/api/stacks/org/proj/stack/update/update-id/events":
					err = json.NewEncoder(rw).Encode(apitype.GetUpdateEventsResponse{
						Events: []apitype.EngineEvent{
							{Sequence: 1, SummaryEvent: &apitype.SummaryEvent{Result: tt.summaryResult}},
						},
					})
				default:
					require.Failf(t, "unexpected request", "path %v", req.URL.Path)
				}
				require.NoError(t, err)
			}))
			t.Cleanup(server.Close)

			b := &cloudBackend{client: client.NewClient(server.URL, "fake-token", true, nil)}
			stackID := client.StackIdentifier{
				Owner:   "org",
				Project: "proj",
				Stack:   tokens.MustParseStackName("stack"),
			}
			opts := display.Options{Color: colors.Never, Stdout: io.Discard, Stderr: io.Discard}

			err := b.showDeploymentEvents(t.Context(), stackID, apitype.UpdateUpdate, "deployment-id", opts)
			switch {
			case tt.wantCancelled:
				require.ErrorAs(t, err, &backenderr.CancelledError{})
			case tt.wantErr != "":
				require.ErrorContains(t, err, tt.wantErr)
			default:
				require.NoError(t, err)
			}
		})
	}
}

func TestShowDeploymentEventsWaitsForUpdate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		finalStatus string
		updateAfter int
		wantErr     string
	}{
		{name: "update appears late", finalStatus: "running", updateAfter: 12},
		{name: "deployment failed", finalStatus: "failed", updateAfter: -1, wantErr: "deployment failed"},
		{
			name: "deployment succeeded", finalStatus: "succeeded", updateAfter: -1,
			wantErr: "could not find update associated with deployment deployment-id",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var polls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
				var err error
				switch req.URL.Path {
				case "/api/stacks/org/proj/stack/deployments/deployment-id":
					status := "running"
					if polls.Load() >= 2 {
						status = tt.finalStatus
					}
					err = json.NewEncoder(rw).Encode(apitype.GetDeploymentResponse{ID: "deployment-id", Status: status})
				case "/api/stacks/org/proj/stack/deployments/deployment-id/updates":
					n := polls.Add(1)
					updates := []apitype.GetDeploymentUpdatesUpdateInfo{}
					if tt.updateAfter >= 0 && int(n) > tt.updateAfter {
						updates = append(updates, apitype.GetDeploymentUpdatesUpdateInfo{UpdateID: "update-id", Version: 1})
					}
					err = json.NewEncoder(rw).Encode(updates)
				case "/api/stacks/org/proj/stack/update/update-id/events":
					err = json.NewEncoder(rw).Encode(apitype.GetUpdateEventsResponse{
						Events: []apitype.EngineEvent{
							{Sequence: 1, SummaryEvent: &apitype.SummaryEvent{Result: apitype.OperationResultSucceeded}},
						},
					})
				default:
					require.Failf(t, "unexpected request", "path %v", req.URL.Path)
				}
				require.NoError(t, err)
			}))
			t.Cleanup(server.Close)

			b := &cloudBackend{client: client.NewClient(server.URL, "fake-token", true, nil)}
			stackID := client.StackIdentifier{
				Owner:   "org",
				Project: "proj",
				Stack:   tokens.MustParseStackName("stack"),
			}
			opts := display.Options{Color: colors.Never, Stdout: io.Discard, Stderr: io.Discard}

			err := b.showDeploymentEvents(t.Context(), stackID, apitype.UpdateUpdate, "deployment-id", opts)
			if tt.wantErr == "" {
				require.NoError(t, err)
				require.Greater(t, polls.Load(), int32(10))
			} else {
				require.EqualError(t, err, tt.wantErr)
			}
		})
	}
}

func TestRunDeploymentResult(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		status  string
		wantErr string
	}{
		{name: "succeeded", status: "succeeded"},
		{name: "skipped", status: "skipped"},
		{name: "running", status: "running"},
		{name: "failed", status: "failed", wantErr: "deployment failed"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
				var err error
				switch {
				case req.Method == http.MethodPost && req.URL.Path == "/api/stacks/org/proj/stack/deployments":
					err = json.NewEncoder(rw).Encode(apitype.CreateDeploymentResponse{ID: "deployment-id"})
				case req.URL.Path == "/api/stacks/org/proj/stack/deployments/deployment-id/logs":
					err = json.NewEncoder(rw).Encode(apitype.DeploymentLogs{
						Lines: []apitype.DeploymentLogLine{
							{Header: "Get source"},
							{Line: "fetching source\n"},
						},
					})
				case req.URL.Path == "/api/stacks/org/proj/stack/deployments/deployment-id":
					err = json.NewEncoder(rw).Encode(apitype.GetDeploymentResponse{
						ID:     "deployment-id",
						Status: tt.status,
					})
				default:
					require.Failf(t, "unexpected request", "%v %v", req.Method, req.URL.Path)
				}
				require.NoError(t, err)
			}))
			t.Cleanup(server.Close)

			b := &cloudBackend{client: client.NewClient(server.URL, "fake-token", true, nil)}
			stackRef := cloudBackendReference{
				owner:   "org",
				project: "proj",
				name:    tokens.MustParseStackName("stack"),
				b:       b,
			}
			opts := display.Options{Color: colors.Never, Stdout: io.Discard, Stderr: io.Discard}

			err := b.RunDeployment(t.Context(), stackRef, apitype.CreateDeploymentRequest{
				Op: apitype.Update,
			}, opts, "", false)
			if tt.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.wantErr)
			}
		})
	}
}

const (
	testPermalinkCloudURL = "https://api.pulumi.com"
	testClaimURL          = "https://app.pulumi.com/claim/claim-token"
	testViewLiveLink      = "https://app.pulumi.com/org/proj/stack/updates/1"
)

//nolint:paralleltest // IsolateCredentials changes process-wide environment variables.
func TestPermalinkForDisplayWithoutAgentCredentials(t *testing.T) {
	ptesting.IsolateCredentials(t)

	// A leftover claim in the shared agent store must not affect commands
	// that ran on user credentials.
	require.NoError(t, workspace.StoreAgentClaim(workspace.AgentClaim{
		ClaimURL:   testClaimURL,
		CloudURL:   testPermalinkCloudURL,
		ValidUntil: time.Now().Add(24 * time.Hour),
	}))

	ctx := ContextWithAgentCredentialUse(t.Context())
	permalink, label := permalinkForDisplay(ctx, testPermalinkCloudURL, testViewLiveLink)
	assert.Equal(t, testViewLiveLink, permalink)
	assert.Empty(t, label)
}

//nolint:paralleltest // IsolateCredentials changes process-wide environment variables.
func TestPermalinkForDisplayWithAgentCredentials(t *testing.T) {
	past := time.Now().Add(-time.Hour)
	future := time.Now().Add(24 * time.Hour)

	tests := []struct {
		name  string
		claim *workspace.AgentClaim
		want  string
	}{
		{
			name: "active claim",
			claim: &workspace.AgentClaim{
				ClaimURL:   testClaimURL,
				CloudURL:   testPermalinkCloudURL,
				ValidUntil: future,
			},
			want: testClaimURL,
		},
		{
			name: "no expiry recorded",
			claim: &workspace.AgentClaim{
				ClaimURL: testClaimURL,
				CloudURL: testPermalinkCloudURL,
			},
			want: testClaimURL,
		},
		{
			name:  "no claim stored",
			claim: nil,
			want:  "",
		},
		{
			name: "different backend",
			claim: &workspace.AgentClaim{
				ClaimURL:   testClaimURL,
				CloudURL:   "https://api.other.example.com",
				ValidUntil: future,
			},
			want: "",
		},
		{
			name: "expired claim",
			claim: &workspace.AgentClaim{
				ClaimURL:   testClaimURL,
				CloudURL:   testPermalinkCloudURL,
				ValidUntil: past,
			},
			want: "",
		},
		{
			name: "claim marked unavailable",
			claim: &workspace.AgentClaim{
				ClaimURL:           testClaimURL,
				CloudURL:           testPermalinkCloudURL,
				ValidUntil:         future,
				ClaimUnavailableAt: &past,
			},
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ptesting.IsolateCredentials(t)
			if tt.claim != nil {
				require.NoError(t, workspace.StoreAgentClaim(*tt.claim))
			}

			ctx := ContextWithAgentCredentialUse(t.Context())
			MarkAgentCredentialsUsed(ctx, testPermalinkCloudURL)

			permalink, label := permalinkForDisplay(ctx, testPermalinkCloudURL, testViewLiveLink)
			assert.Equal(t, tt.want, permalink)
			if tt.want != "" {
				assert.Equal(t, agentClaimPermalinkLabel, label)
			} else {
				assert.Empty(t, label)
			}
		})
	}
}

func TestGetSnapshotStackOutputs(t *testing.T) {
	t.Parallel()

	secretsProvider := (&secrets.MockProvider{}).Add(b64.Type, func(json.RawMessage) (secrets.Manager, error) {
		return b64.NewBase64SecretsManager(), nil
	})
	serializedOutputs := map[string]any{
		"plain": "value",
		"secret": map[string]any{
			sig.Key:      sig.Secret,
			"ciphertext": base64.StdEncoding.EncodeToString([]byte(`"hunter2"`)),
		},
	}
	wantOutputs := property.NewMap(map[string]property.Value{
		"plain":  property.New("value"),
		"secret": property.New("hunter2").WithSecret(true),
	})

	newBackend := func(
		t *testing.T, caps apitype.Capabilities, handler http.HandlerFunc,
	) (*cloudBackend, backend.StackReference) {
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		sink := diag.DefaultSink(io.Discard, io.Discard, diag.FormatOptions{Color: colors.Never})
		b := &cloudBackend{
			d:      sink,
			url:    server.URL,
			client: client.NewClient(server.URL, "token", false, sink).WithHTTPClient(server.Client()),
			capabilities: promise.Run(func() (apitype.Capabilities, error) {
				return caps, nil
			}),
		}
		return b, cloudBackendReference{
			name:    tokens.MustParseStackName("stack"),
			project: "project",
			owner:   "owner",
			b:       b,
		}
	}

	t.Run("capability present", func(t *testing.T) {
		t.Parallel()
		b, ref := newBackend(t, apitype.Capabilities{StackOutputs: true}, func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, "/api/stacks/owner/project/stack/outputs", r.URL.Path)
			require.NoError(t, json.NewEncoder(w).Encode(apitype.StackOutputsResponse{
				Outputs:          serializedOutputs,
				SecretsProviders: &apitype.SecretsProvidersV1{Type: b64.Type},
			}))
		})

		outputs, err := b.getSnapshotStackOutputs(t.Context(), secretsProvider, ref)
		require.NoError(t, err)
		assert.Equal(t, wantOutputs, outputs)
	})

	t.Run("unknown outputs keep their names and secrecy only", func(t *testing.T) {
		t.Parallel()
		b, ref := newBackend(t, apitype.Capabilities{StackOutputs: true}, func(w http.ResponseWriter, r *http.Request) {
			require.NoError(t, json.NewEncoder(w).Encode(apitype.StackOutputsResponse{
				Outputs:          serializedOutputs,
				SecretsProviders: &apitype.SecretsProvidersV1{Type: b64.Type},
				Unknown:          true,
			}))
		})

		outputs, err := b.getSnapshotStackOutputs(t.Context(), secretsProvider, ref)
		require.NoError(t, err)
		assert.Equal(t, property.NewMap(map[string]property.Value{
			"plain":  property.New(property.Computed),
			"secret": property.New(property.Computed).WithSecret(true),
		}), outputs)
	})

	t.Run("capability absent falls back to export", func(t *testing.T) {
		t.Parallel()
		deployment, err := json.Marshal(apitype.DeploymentV3{
			SecretsProviders: &apitype.SecretsProvidersV1{Type: b64.Type},
			Resources: []apitype.ResourceV3{{
				URN:     "urn:pulumi:stack::project::pulumi:pulumi:Stack::project-stack",
				Type:    resource.RootStackType,
				Outputs: serializedOutputs,
			}},
		})
		require.NoError(t, err)
		b, ref := newBackend(t, apitype.Capabilities{}, func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, "/api/stacks/owner/project/stack/export", r.URL.Path)
			require.NoError(t, json.NewEncoder(w).Encode(apitype.ExportStackResponse{
				Version:    3,
				Deployment: deployment,
			}))
		})

		outputs, err := b.getSnapshotStackOutputs(t.Context(), secretsProvider, ref)
		require.NoError(t, err)
		assert.Equal(t, wantOutputs, outputs)
	})

	t.Run("waits while a coherence window subgroup may still update the stack", func(t *testing.T) {
		t.Parallel()
		var reads atomic.Int32
		b, ref := newBackend(t, apitype.Capabilities{StackOutputs: true}, func(w http.ResponseWriter, r *http.Request) {
			resp := apitype.StackOutputsResponse{State: apitype.StackOutputsPending}
			if reads.Add(1) > 2 {
				resp = apitype.StackOutputsResponse{
					Outputs:          serializedOutputs,
					SecretsProviders: &apitype.SecretsProvidersV1{Type: b64.Type},
					State:            apitype.StackOutputsCompleted,
				}
			}
			require.NoError(t, json.NewEncoder(w).Encode(resp))
		})

		outputs, err := b.getSnapshotStackOutputs(t.Context(), secretsProvider, ref)
		require.NoError(t, err)
		assert.Equal(t, wantOutputs, outputs)
		assert.Equal(t, int32(3), reads.Load())
	})

	t.Run("a read gives up after the wait limit", func(t *testing.T) {
		t.Parallel()
		b, ref := newBackend(t, apitype.Capabilities{StackOutputs: true}, func(w http.ResponseWriter, r *http.Request) {
			require.NoError(t, json.NewEncoder(w).Encode(apitype.StackOutputsResponse{
				State: apitype.StackOutputsPending,
			}))
		})
		b.stackOutputsWaitLimit = 50 * time.Millisecond

		_, err := b.getSnapshotStackOutputs(t.Context(), secretsProvider, ref)
		require.ErrorContains(t, err, "gave up waiting for owner/project/stack to join the coherence window")
	})

	t.Run("a cancelled read stops waiting", func(t *testing.T) {
		t.Parallel()
		b, ref := newBackend(t, apitype.Capabilities{StackOutputs: true}, func(w http.ResponseWriter, r *http.Request) {
			require.NoError(t, json.NewEncoder(w).Encode(apitype.StackOutputsResponse{
				State: apitype.StackOutputsPending,
			}))
		})

		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			time.Sleep(100 * time.Millisecond)
			cancel()
		}()
		_, err := b.getSnapshotStackOutputs(ctx, secretsProvider, ref)
		assert.ErrorIs(t, err, context.Canceled)
	})

	t.Run("reads during an update name the reading update", func(t *testing.T) {
		t.Parallel()
		var gotQuery string
		b, ref := newBackend(t, apitype.Capabilities{StackOutputs: true}, func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.URL.RawQuery
			require.NoError(t, json.NewEncoder(w).Encode(apitype.StackOutputsResponse{
				Outputs:          serializedOutputs,
				SecretsProviders: &apitype.SecretsProvidersV1{Type: b64.Type},
			}))
		})
		updateID := "d333a711-4aa0-402f-be6d-72af9665fc37"
		b.readingUpdateID.Store(&updateID)

		outputs, err := b.getSnapshotStackOutputs(t.Context(), secretsProvider, ref)
		require.NoError(t, err)
		assert.Equal(t, wantOutputs, outputs)
		assert.Equal(t, "readingUpdateID="+updateID, gotQuery)
	})
}

func TestOffersNeoLink(t *testing.T) {
	tests := []struct {
		name         string
		isNeoEnabled bool
		opts         display.Options
		suppress     string
		want         bool
	}{
		{name: "Neo enabled", isNeoEnabled: true, want: true},
		{name: "Neo not enabled"},
		{name: "suppressed by env", isNeoEnabled: true, suppress: "true"},
		{name: "no permalink", isNeoEnabled: true, opts: display.Options{SuppressPermalink: true}},
		{name: "Neo summary shows the link", isNeoEnabled: true, opts: display.Options{ShowNeoFeatures: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("PULUMI_SUPPRESS_NEO_LINK", tt.suppress)
			assert.Equal(t, tt.want, offersNeoLink(tt.isNeoEnabled, tt.opts))
		})
	}
}

// newRefreshGrantServer returns a fake Pulumi Cloud whose refresh grant returns token, and a function that
// returns the refresh tokens it was called with.
func newRefreshGrantServer(t *testing.T, token apitype.TokenExchangeGrantResponse) (*httptest.Server, func() []string) {
	var mu sync.Mutex
	var refreshTokens []string
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		require.Equal(t, "/api/oauth/token", req.URL.Path)
		require.NoError(t, req.ParseForm())
		require.Equal(t, "refresh_token", req.PostForm.Get("grant_type"))
		mu.Lock()
		refreshTokens = append(refreshTokens, req.PostForm.Get("refresh_token"))
		mu.Unlock()
		require.NoError(t, json.NewEncoder(rw).Encode(token))
	}))
	t.Cleanup(server.Close)
	return server, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), refreshTokens...)
	}
}

//nolint:paralleltest // IsolateCredentials changes process-wide environment variables.
func TestRefreshAccountPersistsRefreshedToken(t *testing.T) {
	ptesting.IsolateCredentials(t)
	server, refreshTokens := newRefreshGrantServer(t,
		apitype.TokenExchangeGrantResponse{AccessToken: "fresh", ExpiresIn: 3600})
	require.NoError(t, workspace.StoreAccount(server.URL,
		workspace.Account{AccessToken: "stale", RefreshToken: "refresh", Username: "alice"}, true))
	account, err := workspace.GetAccount(server.URL)
	require.NoError(t, err)

	account, err = RefreshAccount(t.Context(), server.URL, account)
	require.NoError(t, err)
	assert.Equal(t, "fresh", account.AccessToken)
	assert.Equal(t, "refresh", account.RefreshToken)
	require.NotNil(t, account.TokenInformation)
	require.NotNil(t, account.TokenInformation.ExpiresAt)
	assert.WithinDuration(t, time.Now().Add(time.Hour), *account.TokenInformation.ExpiresAt, time.Minute)
	assert.Equal(t, []string{"refresh"}, refreshTokens())

	persisted, err := workspace.GetAccount(server.URL)
	require.NoError(t, err)
	assert.Equal(t, "fresh", persisted.AccessToken)
	assert.Equal(t, "alice", persisted.Username)
}

func TestRefreshAccountInMemoryAccount(t *testing.T) {
	t.Parallel()

	server, _ := newRefreshGrantServer(t, apitype.TokenExchangeGrantResponse{AccessToken: "fresh", ExpiresIn: 3600})
	account, err := RefreshAccount(t.Context(), server.URL, workspace.Account{AccessToken: "stale", RefreshToken: "rt"})
	require.NoError(t, err)
	assert.Equal(t, "fresh", account.AccessToken, "an account without a credentials file is refreshed in memory")
}

//nolint:paralleltest // IsolateCredentials changes process-wide environment variables.
func TestRefreshAccountRefreshesValidToken(t *testing.T) {
	ptesting.IsolateCredentials(t)
	server, refreshTokens := newRefreshGrantServer(t, apitype.TokenExchangeGrantResponse{AccessToken: "fresh"})
	later := time.Now().Add(time.Hour)
	account := workspace.Account{
		AccessToken: "valid", RefreshToken: "refresh", TokenInformation: &workspace.TokenInformation{ExpiresAt: &later},
	}

	refreshed, err := RefreshAccount(t.Context(), server.URL, account)
	require.NoError(t, err)
	assert.Equal(t, "fresh", refreshed.AccessToken)
	assert.Equal(t, []string{"refresh"}, refreshTokens())

	plain, err := RefreshAccount(t.Context(), server.URL, workspace.Account{AccessToken: "pul-personal"})
	require.NoError(t, err)
	assert.Equal(t, "pul-personal", plain.AccessToken)
	assert.Equal(t, []string{"refresh"}, refreshTokens(), "an account without a refresh token is not refreshed")
}

func TestRefreshAccountRefreshFailure(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.WriteHeader(http.StatusBadRequest)
		_, err := rw.Write([]byte(`{"error":"invalid_grant"}`))
		require.NoError(t, err)
	}))
	t.Cleanup(server.Close)

	account, err := RefreshAccount(t.Context(), server.URL, workspace.Account{AccessToken: "stale", RefreshToken: "rt"})
	require.ErrorContains(t, err, "invalid_grant")
	assert.Equal(t, "stale", account.AccessToken)
}
