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

package workspace

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTokenInformationTypeDescription(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		tokenInfo *TokenInformation
		expected  string
	}{
		{"personal", nil, "personal"},
		{"organization", &TokenInformation{Name: "t", Organization: "My Org"}, "organization: My Org"},
		{"team", &TokenInformation{Name: "t", Team: "My Team"}, "team: My Team"},
		{
			"team with organization",
			&TokenInformation{Name: "t", Organization: "My Org", Team: "My Team"},
			"team: My Team",
		},
		{
			"service principal",
			&TokenInformation{Name: "t", Organization: "My Org", ServicePrincipal: "CI Bot"},
			"service principal: CI Bot (organization: My Org)",
		},
		{
			"service principal without organization",
			&TokenInformation{Name: "t", ServicePrincipal: "CI Bot"},
			"service principal: CI Bot",
		},
		{"unknown", &TokenInformation{Name: "t"}, "unknown"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.expected, c.tokenInfo.TypeDescription())
		})
	}
}
