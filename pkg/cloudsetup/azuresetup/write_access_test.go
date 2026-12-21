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

package azuresetup

import (
	"context"
	"errors"
	"testing"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/runtime"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/authorization/armauthorization/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cloudsetup "github.com/pulumi/pulumi/pkg/v3/cloudsetup/common"
)

const (
	testContributorRoleID = "b24988ac-6180-42a0-ab88-20f7382dd24c"
	testPrincipalID       = "principal-id"
)

// fakeGraphClient embeds a nil interface, so a call it does not stub panics.
type fakeGraphClient struct {
	GraphClient
	principalExists bool
}

func (f *fakeGraphClient) GetAppRegistrationByObjectID(context.Context, string) (string, string, error) {
	return "app-client-id", "test-app", nil
}

func (f *fakeGraphClient) FindFederatedCredential(
	context.Context, string, string, string, string,
) (string, string, bool, error) {
	return "credential-id", "credential", true, nil
}

func (f *fakeGraphClient) FindServicePrincipalByAppID(context.Context, string) (string, bool, error) {
	return testPrincipalID, f.principalExists, nil
}

func (f *fakeGraphClient) CreateServicePrincipal(context.Context, string) (string, string, error) {
	return testPrincipalID, "test-app", nil
}

type fakeRoleAssignmentsClient struct {
	subscriptionID string
	// existingRoleIDs are the role definition IDs the principal already holds, listed one per page.
	existingRoleIDs []string
	listErr         error
	filter          string
}

func (f *fakeRoleAssignmentsClient) Create(
	context.Context, string, string, armauthorization.RoleAssignmentCreateParameters,
	*armauthorization.RoleAssignmentsClientCreateOptions,
) (armauthorization.RoleAssignmentsClientCreateResponse, error) {
	return armauthorization.RoleAssignmentsClientCreateResponse{
		RoleAssignment: armauthorization.RoleAssignment{ID: new("new-id"), Name: new("new-name")},
	}, nil
}

func (f *fakeRoleAssignmentsClient) NewListForSubscriptionPager(
	options *armauthorization.RoleAssignmentsClientListForSubscriptionOptions,
) *runtime.Pager[armauthorization.RoleAssignmentsClientListForSubscriptionResponse] {
	type response = armauthorization.RoleAssignmentsClientListForSubscriptionResponse
	f.filter = *options.Filter
	next := 0
	return runtime.NewPager(runtime.PagingHandler[response]{
		More: func(response) bool { return next < len(f.existingRoleIDs) },
		Fetcher: func(context.Context, *response) (response, error) {
			if f.listErr != nil {
				return response{}, f.listErr
			}
			var page response
			if next < len(f.existingRoleIDs) {
				roleID := f.existingRoleIDs[next]
				next++
				page.Value = []*armauthorization.RoleAssignment{{
					ID: new(f.subscriptionID + "-" + roleID),
					Properties: &armauthorization.RoleAssignmentProperties{
						RoleDefinitionID: new("/subscriptions/" + f.subscriptionID +
							"/providers/Microsoft.Authorization/roleDefinitions/" + roleID),
					},
				}}
			}
			return page, nil
		},
	})
}

func TestSetupReportsExistingWriteAccess(t *testing.T) {
	t.Parallel()

	setup := func(
		t *testing.T, principalExists bool, roleID string, fakes ...*fakeRoleAssignmentsClient,
	) *cloudsetup.CloudSetupResult {
		t.Helper()
		c := &client{
			appDisplayName:         "test-app",
			graphClient:            &fakeGraphClient{principalExists: principalExists},
			roleAssignmentsClients: map[string]RoleAssignmentsClient{},
			maxRetryAttempts:       1,
		}
		envInfos := make([]cloudsetup.AzureEnvironmentInfo, 0, len(fakes))
		for _, fake := range fakes {
			c.roleAssignmentsClients[fake.subscriptionID] = fake
			envInfos = append(envInfos, cloudsetup.AzureEnvironmentInfo{
				SubscriptionID: fake.subscriptionID, RoleID: roleID, ProjectName: "discover", EnvironmentName: "env",
			})
		}
		result, err := c.SetupOIDCInfrastructure(t.Context(), "test-org", envInfos, "app-object-id", "")
		require.NoError(t, err)
		require.True(t, result.Success)
		return result
	}

	t.Run("reports write roles only for the subscription that has them", func(t *testing.T) {
		t.Parallel()
		withWrite := &fakeRoleAssignmentsClient{
			subscriptionID: "sub-1", existingRoleIDs: []string{readerRoleID, testContributorRoleID},
		}
		readOnly := &fakeRoleAssignmentsClient{subscriptionID: "sub-2", existingRoleIDs: []string{readerRoleID}}

		result := setup(t, true, readerRoleID, withWrite, readOnly)
		var reported []cloudsetup.CloudSetupResource
		for _, resource := range result.Resources {
			if resource.Properties[cloudsetup.ResourcePropertyWriteAccess] == "true" {
				reported = append(reported, resource)
			}
		}
		assert.Equal(t, []cloudsetup.CloudSetupResource{{
			Type:   ResourceTypeAzureRoleAssignment,
			ID:     "sub-1-" + testContributorRoleID,
			Name:   "Contributor",
			Status: cloudsetup.ResourceStatusExisting,
			Properties: map[string]string{
				"subscriptionID":                       "sub-1",
				cloudsetup.ResourcePropertyWriteAccess: "true",
			},
		}}, reported)
		assert.Contains(t, result.Message, "in subscription sub-1 already existed and still has write access")
		assert.NotContains(t, result.Message, "sub-2")
		assert.Equal(t, "principalId eq 'principal-id'", withWrite.filter)
	})

	t.Run("does not check a new service principal", func(t *testing.T) {
		t.Parallel()
		fake := &fakeRoleAssignmentsClient{subscriptionID: "sub-1", listErr: errors.New("unexpected call")}
		assert.Empty(t, setup(t, false, readerRoleID, fake).Message)
	})

	t.Run("does not check when a write role was requested", func(t *testing.T) {
		t.Parallel()
		fake := &fakeRoleAssignmentsClient{subscriptionID: "sub-1", listErr: errors.New("unexpected call")}
		assert.Empty(t, setup(t, true, testContributorRoleID, fake).Message)
	})

	t.Run("a denied check does not fail setup", func(t *testing.T) {
		t.Parallel()
		fake := &fakeRoleAssignmentsClient{subscriptionID: "sub-1", listErr: errors.New("access denied")}
		assert.Contains(t, setup(t, true, readerRoleID, fake).Message, "checking it for write access failed")
	})
}
