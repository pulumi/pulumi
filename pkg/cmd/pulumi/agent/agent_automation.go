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
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
)

func newAgentAutomationCmd(factory agentClientFactory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "automation",
		Short: "[EXPERIMENTAL] Manage scheduled and triggered automations",
		Long: "[EXPERIMENTAL] Manage scheduled and triggered automations.\n" +
			"\n" +
			"An automation starts a task for an agent without you: on a schedule, when a webhook\n" +
			"receives an event, or when an operation on a stack finishes. Each run starts a new task\n" +
			"with the automation's prompt. See those tasks with `pulumi agent task list`.",
		Example: "  pulumi agent automation list\n" +
			"  pulumi agent automation new --name \"Weekly drift check\" --agent drift-fixer \\\n" +
			"      --prompt \"Check the production stacks for drift\" --schedule \"0 9 * * 1\"\n" +
			"  pulumi agent automation get <automation-id>",
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}

	constrictor.AttachArguments(cmd, constrictor.NoArgs)

	cmd.AddCommand(newAgentAutomationListCmd(factory))
	cmd.AddCommand(newAgentAutomationGetCmd(factory))
	cmd.AddCommand(newAgentAutomationNewCmd(factory))
	cmd.AddCommand(newAgentAutomationEditCmd(factory))
	cmd.AddCommand(newAgentAutomationRemoveCmd(factory))
	return cmd
}

var automationIDArgument = &constrictor.Arguments{
	Arguments: []constrictor.Argument{{Name: "automation-id"}},
	Required:  1,
}

func addAutomationOrgFlag(cmd *cobra.Command, org *string) {
	cmd.Flags().StringVar(org, "org", "",
		"The organization that owns the automation. Defaults to the default organization")
}

// automationError explains the 404 that Pulumi Cloud returns for an automation that doesn't exist. A malformed
// automation ID gets a 400.
func automationError(err error, org, automationID string) error {
	if isNotFound(err) {
		return fmt.Errorf("automation %s not found in organization %s; "+
			"list automations with `pulumi agent automation list`", automationID, org)
	}
	return invalidRequestError(err)
}

// automationDetails is an automation with the name of the agent that runs its tasks. A deleted agent has none.
type automationDetails struct {
	cloudapitype.AgentAutomationV2
	AgentName string `json:"agentName,omitempty"`
}

func describeAutomation(a cloudapitype.AgentAutomationV2, agentNames map[string]string) automationDetails {
	details := automationDetails{AgentAutomationV2: a}
	if id := a.Task.AgentDefinitionID; id != nil {
		details.AgentName = agentNames[*id]
	}
	return details
}

type automationRenderFunc func(w io.Writer, a automationDetails) error

func automationOutputFormat() outputflag.OutputFlag[automationRenderFunc] {
	return outputflag.OutputFlag[automationRenderFunc]{
		RenderForTerminal: renderAutomationText,
		RenderJSON: func(w io.Writer, a automationDetails) error {
			return ui.FprintJSON(w, a)
		},
	}
}

func automationStatus(a cloudapitype.AgentAutomationV2) string {
	if a.Paused {
		return "paused"
	}
	return "active"
}

// automationTrigger says in a few words what starts an automation's tasks.
func automationTrigger(a cloudapitype.AgentAutomationV2) string {
	switch trigger := a.Trigger.(type) {
	case cloudapitype.AgentAutomationWebhookTrigger:
		return fmt.Sprintf("webhook (%s)", trigger.WebhookPreset())
	case cloudapitype.AgentAutomationStackOperationTrigger:
		return "stack operation"
	}
	return "schedule " + a.ScheduleCron
}

// automationLastRun is the result and the time of an automation's last run, as far as Pulumi Cloud reports them.
func automationLastRun(a cloudapitype.AgentAutomationV2) string {
	var lastRun []string
	if a.LastRunStatus != nil {
		lastRun = append(lastRun, *a.LastRunStatus)
	}
	if a.LastExecuted != nil {
		lastRun = append(lastRun, a.LastExecuted.UTC().Format(time.RFC3339))
	}
	return strings.Join(lastRun, " ")
}

func renderAutomationText(w io.Writer, a automationDetails) error {
	row := func(label, value string) { fmt.Fprintf(w, "%-18s %s\n", label, value) }

	row("ID:", a.ID)
	row("Name:", a.Name)
	row("Status:", automationStatus(a.AgentAutomationV2))
	if id := a.Task.AgentDefinitionID; id != nil {
		row("Agent:", cmp.Or(a.AgentName, *id))
	}

	switch trigger := a.Trigger.(type) {
	case cloudapitype.AgentAutomationWebhookTrigger:
		row("Trigger:", automationTrigger(a.AgentAutomationV2))
		row("Webhook URL:", trigger.WebhookURL())
		if secret := trigger.WebhookSecret(); secret != nil {
			row("Webhook secret:", *secret+" (shown only once)")
		}
		if at := trigger.LastWebhookDeliveryAt(); at != nil {
			delivery := at.UTC().Format(time.RFC3339)
			if status := trigger.LastWebhookDeliveryStatus(); status != nil {
				delivery += " (" + string(*status) + ")"
			}
			row("Last delivery:", delivery)
		}
		row("Quiet period:", fmt.Sprintf("%ds", trigger.QuietPeriodSeconds()))
	case cloudapitype.AgentAutomationStackOperationTrigger:
		row("Trigger:", automationTrigger(a.AgentAutomationV2))
		stacks := make([]string, len(trigger.Stacks()))
		for i, s := range trigger.Stacks() {
			stacks[i] = s.RoutingProject + "/" + s.Name
		}
		row("Stacks:", strings.Join(stacks, ", "))
		row("Operations:", joinStrings(trigger.Operations()))
		row("Results:", joinStrings(trigger.Results()))
		row("Quiet period:", fmt.Sprintf("%ds", trigger.QuietPeriodSeconds()))
	default:
		row("Schedule:", a.ScheduleCron+" (UTC)")
		if a.NextExecution != "" {
			row("Next run:", a.NextExecution)
		}
	}

	if lastRun := automationLastRun(a.AgentAutomationV2); lastRun != "" {
		row("Last run:", lastRun)
	}

	if a.Task.Message != nil {
		fmt.Fprintf(w, "\nPrompt:\n%s\n", strings.TrimRight(a.Task.Message.Content(), "\n"))
	}
	return nil
}

func joinStrings[T ~string](values []T) string {
	strs := make([]string, len(values))
	for i, v := range values {
		strs[i] = string(v)
	}
	return strings.Join(strs, ", ")
}
