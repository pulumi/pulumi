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

package agent

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"strings"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
)

const (
	purposeColumnMax  = 60
	taskNameColumnMax = 60
)

// truncate shortens s to at most max runes, ending it with "..." when it's cut.
func truncate(s string, max int) string {
	const ellipsis = "..."
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max-len(ellipsis)]) + ellipsis
}

func agentStatus(a cloudapitype.AgentDefinition) string {
	if a.PausedAt == nil {
		return "active"
	}
	return "paused"
}

// agentDetails is an agent with the name of the role that its tasks assume.
type agentDetails struct {
	cloudapitype.AgentDefinition
	RoleName string `json:"roleName,omitempty"`
}

// describeAgent adds the name of an agent's role to the agent. The name is left out when the role can't be read, for
// example because it no longer exists or the user can't view roles, so that the agent is still shown.
func describeAgent(ctx context.Context, c agentClient, org string, a cloudapitype.AgentDefinition) agentDetails {
	details := agentDetails{AgentDefinition: a}
	if a.RoleID != nil {
		if role, err := c.GetOrgRole(ctx, org, *a.RoleID); err == nil {
			details.RoleName = role.Name
		}
	}
	return details
}

type agentRenderFunc func(w io.Writer, a agentDetails) error

func agentOutputFormat() outputflag.OutputFlag[agentRenderFunc] {
	return outputflag.OutputFlag[agentRenderFunc]{
		RenderForTerminal: renderAgentText,
		RenderJSON: func(w io.Writer, a agentDetails) error {
			return ui.FprintJSON(w, a)
		},
	}
}

func renderAgentText(w io.Writer, a agentDetails) error {
	row := func(label, value string) { fmt.Fprintf(w, "%-15s %s\n", label, value) }

	row("Name:", a.Name)
	if a.DisplayName != "" && a.DisplayName != a.Name {
		row("Display name:", a.DisplayName)
	}
	row("ID:", a.ID)
	if a.Purpose != "" {
		row("Purpose:", a.Purpose)
	}
	status := agentStatus(a.AgentDefinition)
	if a.PausedReason != nil && *a.PausedReason != "" {
		status += ": " + *a.PausedReason
	}
	row("Status:", status)
	switch {
	case a.RoleID == nil:
		row("Role:", "none")
	case a.RoleName == "":
		row("Role:", *a.RoleID)
	default:
		row("Role:", fmt.Sprintf("%s (%s)", a.RoleName, *a.RoleID))
	}
	// The service approves an agent's tool calls automatically unless the agent sets another mode.
	row("Approval mode:", cmp.Or(string(a.ApprovalMode), string(cloudapitype.NeoApprovalModeAuto)))
	row("Integrations:", agentIntegrations(a.EnabledIntegrations))
	row("Tasks:", fmt.Sprintf("%d running, %d total", a.TaskCounts.Running, a.TaskCounts.Total))

	if a.CustomInstructions != "" {
		fmt.Fprintf(w, "\nInstructions:\n%s\n", strings.TrimRight(a.CustomInstructions, "\n"))
	}
	return nil
}

// agentIntegrations describes an agent's integrations. A nil list inherits the organization's integrations, and an
// empty one enables none.
func agentIntegrations(refs []cloudapitype.AgentTaskIntegrationRef) string {
	switch {
	case refs == nil:
		return "all of the organization's integrations"
	case len(refs) == 0:
		return "none"
	}
	ids := make([]string, len(refs))
	for i, r := range refs {
		ids[i] = r.ID
	}
	return strings.Join(ids, ", ")
}
