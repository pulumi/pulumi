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

package policyx

import (
	"testing"

	"github.com/blang/semver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetAnalyzerInfoIncludesPolicyIDs(t *testing.T) {
	t.Parallel()

	policyPack, err := NewPolicyPack("ids", semver.MustParse("1.0.0"), EnforcementLevelAdvisory, []Policy{
		NewResourceValidationPolicy("validate", ResourceValidationPolicyArgs{ID: "validate-id"}),
		NewResourceRemediationPolicy("remediate", ResourceRemediationPolicyArgs{ID: "remediate-id"}),
		NewStackValidationPolicy("stack", StackValidationPolicyArgs{ID: "stack-id"}),
		NewResourceValidationPolicy("no-id", ResourceValidationPolicyArgs{}),
	})
	require.NoError(t, err)
	srv := &analyzerServer{policyPack: policyPack}

	info, err := srv.GetAnalyzerInfo(t.Context(), nil)
	require.NoError(t, err)

	ids := map[string]string{}
	for _, p := range info.GetPolicies() {
		ids[p.GetName()] = p.GetId()
	}
	assert.Equal(t, map[string]string{
		"validate":  "validate-id",
		"remediate": "remediate-id",
		"stack":     "stack-id",
		"no-id":     "",
	}, ids)
}
