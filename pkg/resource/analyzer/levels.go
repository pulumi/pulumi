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

package analyzer

import (
	"encoding/json"
	"fmt"

	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
)

// EffectiveEnforcementLevels returns the enforcement level of each policy in a published pack once config is applied.
// A pack that sets levels in its own code at startup doesn't publish them, so they aren't included.
func EffectiveEnforcementLevels(
	policies []apitype.Policy, config map[string]*json.RawMessage,
) (map[string]apitype.EnforcementLevel, error) {
	parsed, err := ParsePolicyPackConfigFromAPI(config)
	if err != nil {
		return nil, err
	}
	// Without config schemas, reconciling only applies the config and doesn't validate it.
	infos := make([]plugin.AnalyzerPolicyInfo, len(policies))
	for i, p := range policies {
		infos[i] = plugin.AnalyzerPolicyInfo{Name: p.Name, EnforcementLevel: p.EnforcementLevel}
	}
	reconciled, _, err := ReconcilePolicyPackConfig(infos, nil, parsed)
	if err != nil {
		return nil, err
	}
	// The reconciled config also has entries for "all" and for policies that aren't in the pack.
	levels := make(map[string]apitype.EnforcementLevel, len(policies))
	for _, p := range policies {
		levels[p.Name] = reconciled[p.Name].EnforcementLevel
	}
	return levels, nil
}

// EnforcementLevelCounts is the number of policies at each enforcement level.
type EnforcementLevelCounts struct {
	Advisory  int `json:"advisory"`
	Mandatory int `json:"mandatory"`
	Remediate int `json:"remediate"`
	Disabled  int `json:"disabled"`
}

// CountEnforcementLevels counts the policies at each enforcement level.
func CountEnforcementLevels(levels map[string]apitype.EnforcementLevel) EnforcementLevelCounts {
	var c EnforcementLevelCounts
	for _, level := range levels {
		switch level {
		case apitype.Advisory:
			c.Advisory++
		case apitype.Mandatory:
			c.Mandatory++
		case apitype.Remediate:
			c.Remediate++
		case apitype.Disabled:
			c.Disabled++
		}
	}
	return c
}

func (c EnforcementLevelCounts) String() string {
	remediate := ""
	if c.Remediate > 0 {
		remediate = fmt.Sprintf(" %d remediate,", c.Remediate)
	}
	return fmt.Sprintf("%d advisory, %d mandatory,%s %d disabled", c.Advisory, c.Mandatory, remediate, c.Disabled)
}
