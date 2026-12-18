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

package gcpsetup

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cloudresourcemanager "google.golang.org/api/cloudresourcemanager/v3"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/iam/v1"

	cloudsetup "github.com/pulumi/pulumi/pkg/v3/cloudsetup/common"
)

// setupIAMClient embeds a nil interface, so a call it does not stub panics.
type setupIAMClient struct {
	iamClient
	accountExists bool
}

func (f *setupIAMClient) CreateWorkloadIdentityPool(
	context.Context, string, string, *iam.WorkloadIdentityPool,
) error {
	return nil
}

func (f *setupIAMClient) CreateWorkloadIdentityProvider(
	context.Context, string, string, string, *iam.WorkloadIdentityPoolProvider,
) error {
	return nil
}

func (f *setupIAMClient) CreateServiceAccount(
	context.Context, string, *iam.CreateServiceAccountRequest,
) (*iam.ServiceAccount, error) {
	if f.accountExists {
		return nil, &googleapi.Error{Code: http.StatusConflict}
	}
	return &iam.ServiceAccount{}, nil
}

func (f *setupIAMClient) GetServiceAccount(context.Context, string) (*iam.ServiceAccount, error) {
	return &iam.ServiceAccount{DisplayName: oidcServiceAccountDisplayName("test-org")}, nil
}

func (f *setupIAMClient) GetServiceAccountPolicy(context.Context, string) (*iam.Policy, error) {
	return &iam.Policy{}, nil
}

func (f *setupIAMClient) SetServiceAccountPolicy(
	_ context.Context, _ string, policy *iam.Policy,
) (*iam.Policy, error) {
	return policy, nil
}

type fakeServiceUsageClient struct{}

func (fakeServiceUsageClient) EnableService(context.Context, string, string) error { return nil }

type fakeCRMClient struct {
	crmClient
	bindings []*cloudresourcemanager.Binding
	// failReadsAfter makes policy reads past that count fail, when positive.
	failReadsAfter int
	reads          int
}

func (f *fakeCRMClient) GetProject(context.Context, string) (*cloudresourcemanager.Project, error) {
	return &cloudresourcemanager.Project{Name: "projects/42", ProjectId: "test-project"}, nil
}

func (f *fakeCRMClient) GetProjectPolicy(context.Context, string) (*cloudresourcemanager.Policy, error) {
	f.reads++
	if f.failReadsAfter > 0 && f.reads > f.failReadsAfter {
		return nil, errors.New("access denied")
	}
	return &cloudresourcemanager.Policy{Bindings: f.bindings}, nil
}

func (f *fakeCRMClient) SetProjectPolicy(
	_ context.Context, _ string, policy *cloudresourcemanager.Policy,
) (*cloudresourcemanager.Policy, error) {
	f.bindings = policy.Bindings
	return policy, nil
}

func TestSetupReportsExistingWriteAccess(t *testing.T) {
	t.Parallel()

	const saEmail = "pulumi-oidc-test@test-project.iam.gserviceaccount.com"
	binding := func(role, email string) *cloudresourcemanager.Binding {
		return &cloudresourcemanager.Binding{Role: role, Members: []string{"serviceAccount:" + email}}
	}
	setup := func(
		t *testing.T, accountExists bool, crm *fakeCRMClient, role string,
	) *cloudsetup.CloudSetupResult {
		t.Helper()
		c := &client{
			crmClient:          crm,
			iamClient:          &setupIAMClient{accountExists: accountExists},
			serviceUsageClient: fakeServiceUsageClient{},
			oidcIssuer:         "https://api.pulumi.com/oidc",
			maxRetryAttempts:   1,
		}
		result, err := c.SetupOIDCInfrastructure(t.Context(),
			"test-org", "12345678-org-id", "test-project", "pulumi-oidc-test", role, "discover/env")
		require.NoError(t, err)
		require.True(t, result.Success)
		return result
	}

	for _, role := range writeRoles {
		t.Run("reports "+role+" on a reused service account", func(t *testing.T) {
			t.Parallel()
			crm := &fakeCRMClient{bindings: []*cloudresourcemanager.Binding{binding(role, saEmail)}}

			result := setup(t, true, crm, viewerRole)
			assert.Equal(t, cloudsetup.CloudSetupResource{
				Type:       ResourceTypeGCPIAMBinding,
				ID:         saEmail + "/" + role,
				Name:       role,
				Status:     cloudsetup.ResourceStatusExisting,
				Properties: map[string]string{cloudsetup.ResourcePropertyWriteAccess: "true"},
			}, result.Resources[len(result.Resources)-1])
			assert.Contains(t, result.Message, "still has write access ("+role+")")
			assert.True(t, projectBindingExists(crm.bindings, role, "serviceAccount:"+saEmail))
		})
	}

	t.Run("ignores write roles held by other members", func(t *testing.T) {
		t.Parallel()
		crm := &fakeCRMClient{bindings: []*cloudresourcemanager.Binding{
			binding("roles/editor", "other@test-project.iam.gserviceaccount.com"),
		}}
		assert.Empty(t, setup(t, true, crm, viewerRole).Message)
	})

	t.Run("does not check a new service account", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, setup(t, false, &fakeCRMClient{failReadsAfter: 1}, viewerRole).Message)
	})

	t.Run("does not check when a write role was requested", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, setup(t, true, &fakeCRMClient{failReadsAfter: 1}, "roles/editor").Message)
	})

	t.Run("a denied check does not fail setup", func(t *testing.T) {
		t.Parallel()
		result := setup(t, true, &fakeCRMClient{failReadsAfter: 1}, viewerRole)
		assert.Contains(t, result.Message, "checking it for write access failed")
	})
}
