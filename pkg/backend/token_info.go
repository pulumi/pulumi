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

package backend

import "github.com/pulumi/pulumi/sdk/v3/go/common/workspace"

// TokenTypeDescription describes the kind of access token for display, such as "personal" or "team: <name>". A nil
// tokenInfo is a personal token.
func TokenTypeDescription(tokenInfo *workspace.TokenInformation) string {
	switch {
	case tokenInfo == nil:
		return "personal"
	case tokenInfo.ServicePrincipal != "":
		if tokenInfo.Organization != "" {
			return "service principal: " + tokenInfo.ServicePrincipal + " (organization: " + tokenInfo.Organization + ")"
		}
		return "service principal: " + tokenInfo.ServicePrincipal
	case tokenInfo.Team != "":
		return "team: " + tokenInfo.Team
	case tokenInfo.Organization != "":
		return "organization: " + tokenInfo.Organization
	default:
		return "unknown"
	}
}
