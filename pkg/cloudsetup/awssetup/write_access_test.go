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

package awssetup

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/iam/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cloudsetup "github.com/pulumi/pulumi/pkg/v3/cloudsetup/common"
)

// fakeIamClient embeds a nil interface, so a call it does not stub panics.
type fakeIamClient struct {
	IamClient

	roleExists bool
	// attachedPages holds the policy names on each page of ListAttachedRolePolicies.
	attachedPages [][]string
	listErr       error
	listCalls     int
}

func (f *fakeIamClient) CreateOpenIDConnectProvider(
	context.Context, *iam.CreateOpenIDConnectProviderInput, ...func(*iam.Options),
) (*iam.CreateOpenIDConnectProviderOutput, error) {
	return &iam.CreateOpenIDConnectProviderOutput{}, nil
}

func (f *fakeIamClient) CreateRole(
	context.Context, *iam.CreateRoleInput, ...func(*iam.Options),
) (*iam.CreateRoleOutput, error) {
	if f.roleExists {
		return nil, &types.EntityAlreadyExistsException{}
	}
	return &iam.CreateRoleOutput{}, nil
}

func (f *fakeIamClient) UpdateAssumeRolePolicy(
	context.Context, *iam.UpdateAssumeRolePolicyInput, ...func(*iam.Options),
) (*iam.UpdateAssumeRolePolicyOutput, error) {
	return &iam.UpdateAssumeRolePolicyOutput{}, nil
}

func (f *fakeIamClient) AttachRolePolicy(
	context.Context, *iam.AttachRolePolicyInput, ...func(*iam.Options),
) (*iam.AttachRolePolicyOutput, error) {
	return &iam.AttachRolePolicyOutput{}, nil
}

func (f *fakeIamClient) ListAttachedRolePolicies(
	context.Context, *iam.ListAttachedRolePoliciesInput, ...func(*iam.Options),
) (*iam.ListAttachedRolePoliciesOutput, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := &iam.ListAttachedRolePoliciesOutput{}
	for _, name := range f.attachedPages[f.listCalls] {
		out.AttachedPolicies = append(out.AttachedPolicies, types.AttachedPolicy{
			PolicyName: aws.String(name),
			PolicyArn:  aws.String("arn:aws:iam::aws:policy/" + name),
		})
	}
	f.listCalls++
	if f.listCalls < len(f.attachedPages) {
		out.IsTruncated = true
		out.Marker = aws.String("next")
	}
	return out, nil
}

type fakeStsClient struct{}

func (fakeStsClient) GetCallerIdentity(
	context.Context, *sts.GetCallerIdentityInput, ...func(*sts.Options),
) (*sts.GetCallerIdentityOutput, error) {
	return &sts.GetCallerIdentityOutput{
		Account: aws.String("123456789012"),
		Arn:     aws.String("arn:aws:sts::123456789012:assumed-role/admin/me"),
	}, nil
}

type fakeThumbprintProvider struct{}

func (fakeThumbprintProvider) GetCertThumbprint(string) (string, error) { return "thumbprint", nil }

func TestSetupReportsExistingWriteAccess(t *testing.T) {
	t.Parallel()

	const readOnly = "arn:aws:iam::aws:policy/ReadOnlyAccess"
	setup := func(t *testing.T, fake *fakeIamClient, policyArn string) *cloudsetup.CloudSetupResult {
		t.Helper()
		c := &client{
			iamClient:          fake,
			stsClient:          fakeStsClient{},
			oidcIssuer:         "https://api.pulumi.com/oidc",
			thumbprintProvider: fakeThumbprintProvider{},
		}
		result, err := c.SetupOIDCInfrastructure(t.Context(), "test-org", "test-role", policyArn, "discover/env")
		require.NoError(t, err)
		require.True(t, result.Success)
		return result
	}

	t.Run("reports AdministratorAccess on a reused role", func(t *testing.T) {
		t.Parallel()
		fake := &fakeIamClient{
			roleExists:    true,
			attachedPages: [][]string{{"ReadOnlyAccess"}, {"AdministratorAccess"}},
		}

		result := setup(t, fake, readOnly)
		assert.Equal(t, cloudsetup.CloudSetupResource{
			Type:       ResourceTypeAWSRolePolicyAttachment,
			ID:         "arn:aws:iam::123456789012:role/test-role/arn:aws:iam::aws:policy/AdministratorAccess",
			Name:       "AdministratorAccess",
			Status:     cloudsetup.ResourceStatusExisting,
			Properties: map[string]string{cloudsetup.ResourcePropertyWriteAccess: "true"},
		}, result.Resources[len(result.Resources)-1])
		assert.Contains(t, result.Message, "IAM role test-role already existed and still has write access")
	})

	t.Run("is silent when the reused role has only read-only access", func(t *testing.T) {
		t.Parallel()
		result := setup(t, &fakeIamClient{roleExists: true, attachedPages: [][]string{{"ReadOnlyAccess"}}}, readOnly)
		require.Len(t, result.Resources, 3)
		assert.Empty(t, result.Message)
	})

	t.Run("does not check a new role", func(t *testing.T) {
		t.Parallel()
		fake := &fakeIamClient{listErr: errors.New("unexpected call")}
		assert.Empty(t, setup(t, fake, readOnly).Message)
	})

	t.Run("does not check when full access was requested", func(t *testing.T) {
		t.Parallel()
		fake := &fakeIamClient{roleExists: true, listErr: errors.New("unexpected call")}
		assert.Empty(t, setup(t, fake, "arn:aws:iam::aws:policy/AdministratorAccess").Message)
	})

	t.Run("a denied check does not fail setup", func(t *testing.T) {
		t.Parallel()
		result := setup(t, &fakeIamClient{roleExists: true, listErr: errors.New("access denied")}, readOnly)
		require.Len(t, result.Resources, 3)
		assert.Contains(t, result.Message, "checking it for write access failed")
		assert.Contains(t, result.Message, "access denied")
	})
}
