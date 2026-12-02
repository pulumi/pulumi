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
	"fmt"

	"github.com/spf13/cobra"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
)

func newAgentAutomationEditCmd(factory agentClientFactory) *cobra.Command {
	var org string
	var config automationConfigArgs
	outputFormat := automationOutputFormat()
	cmd := &cobra.Command{
		Use:     "edit",
		Aliases: []string{"update", "modify"},
		Short:   "Update a scheduled or triggered automation",
		Long: "Update a scheduled or triggered automation.\n" +
			"\n" +
			"Changes the settings whose flags are passed, and leaves the others as they are. --stack,\n" +
			"--operation, and --result each replace the whole list.\n" +
			"\n" +
			"What starts an automation can't change kind: a schedule stays a schedule. The tasks that\n" +
			"the automation already started don't change.",
		Example: "  # Assign an automation to another agent\n" +
			"  pulumi agent automation edit <automation-id> --agent drift-reviewer\n\n" +
			"  # Change a schedule\n" +
			"  pulumi agent automation edit <automation-id> --schedule \"0 9 * * *\"\n\n" +
			"  # Change which operations start a task\n" +
			"  pulumi agent automation edit <automation-id> --operation update --operation refresh",
		RunE: func(cmd *cobra.Command, posArgs []string) error {
			if firstChanged(cmd, "name", "agent", "prompt", "schedule", "webhook",
				"stack", "operation", "result", "quiet-period") == "" {
				return cmdCmd.ConfigurationError{Message: "nothing to update: pass at least one flag to change"}
			}
			if err := config.validate(cmd); err != nil {
				return err
			}
			c, org, err := factory(cmd.Context(), org)
			if err != nil {
				return err
			}
			current, err := c.GetAgentAutomation(cmd.Context(), org, posArgs[0])
			if err != nil {
				return automationError(err, org, posArgs[0])
			}
			agentNames, err := listAgentNames(cmd.Context(), c, org)
			if err != nil {
				return err
			}

			base := cloudapitype.CreateAgentAutomationV2RequestBuilder{
				Name:                current.Name,
				Task:                current.Task,
				NotificationTargets: current.NotificationTargets,
			}
			if cmd.Flags().Changed("name") {
				base.Name = config.name
			}
			if cmd.Flags().Changed("agent") {
				agentID, err := agentIDByName(agentNames, config.agent, org)
				if err != nil {
					return err
				}
				base.Task.AgentDefinitionID = &agentID
			}
			if cmd.Flags().Changed("prompt") {
				if base.Task.Message == nil {
					base.Task.Message = cloudapitype.AgentUserEventMessageBuilder{}.Build()
				}
				if err := base.Task.Message.SetContent(config.prompt); err != nil {
					return err
				}
			}

			// doesNotApply rejects the flags of the other kinds of automation.
			doesNotApply := func(startedBy string, flags ...string) error {
				if flag := firstChanged(cmd, flags...); flag != "" {
					return cmdCmd.ConfigurationError{Message: fmt.Sprintf(
						"--%s doesn't apply to automation %s, which %s; what starts an automation can't change kind",
						flag, current.ID, startedBy)}
				}
				return nil
			}
			quietPeriod := func(trigger cloudapitype.AgentAutomationTrigger) cloudapitype.CreateAgentAutomationTriggerBuilder {
				b := cloudapitype.CreateAgentAutomationTriggerBuilder{QuietPeriodSeconds: trigger.QuietPeriodSeconds()}
				if cmd.Flags().Changed("quiet-period") {
					b.QuietPeriodSeconds = config.quietPeriod
				}
				return b
			}

			var req cloudapitype.CreateAgentAutomationV2Request
			switch trigger := current.Trigger.(type) {
			case cloudapitype.AgentAutomationWebhookTrigger:
				err := doesNotApply("a webhook starts", "schedule", "stack", "operation", "result")
				if err != nil {
					return err
				}
				// The service chooses how to verify the events of a new kind of sender. It keeps the credential that
				// verifies them when the request has none.
				webhook := cloudapitype.CreateAgentAutomationWebhookTriggerBuilder{
					CreateAgentAutomationTriggerBuilder: quietPeriod(trigger),
					WebhookPreset:                       trigger.WebhookPreset(),
				}
				if cmd.Flags().Changed("webhook") {
					if webhook.WebhookPreset, err = config.webhookPreset(); err != nil {
						return err
					}
				}
				if webhook.WebhookPreset == trigger.WebhookPreset() {
					webhook.VerifyWebhookSignature = new(trigger.VerifyWebhookSignature())
					if scheme := trigger.WebhookSignatureScheme(); scheme != nil {
						webhook.WebhookSignatureScheme = *scheme
					}
				}
				req = cloudapitype.CreateTriggeredAgentAutomationV2RequestBuilder{
					CreateAgentAutomationV2RequestBuilder: base,
					Trigger:                               webhook.Build(),
				}.Build()
			case cloudapitype.AgentAutomationStackOperationTrigger:
				if err := doesNotApply("stack operations start", "schedule", "webhook"); err != nil {
					return err
				}
				operation := cloudapitype.CreateAgentAutomationStackOperationTriggerBuilder{
					CreateAgentAutomationTriggerBuilder: quietPeriod(trigger),
					Operations:                          trigger.Operations(),
					Results:                             trigger.Results(),
					Stacks:                              trigger.Stacks(),
				}
				if cmd.Flags().Changed("operation") {
					operation.Operations, err = parseEnum[cloudapitype.StackOperation]("operation", config.operations)
					if err != nil {
						return err
					}
				}
				if cmd.Flags().Changed("result") {
					operation.Results, err = parseEnum[cloudapitype.AppOperationResult]("result", config.results)
					if err != nil {
						return err
					}
				}
				if cmd.Flags().Changed("stack") {
					if operation.Stacks, err = config.triggerStacks(c, org); err != nil {
						return err
					}
				}
				req = cloudapitype.CreateTriggeredAgentAutomationV2RequestBuilder{
					CreateAgentAutomationV2RequestBuilder: base,
					Trigger:                               operation.Build(),
				}.Build()
			default:
				err := doesNotApply("a schedule starts", "webhook", "stack", "operation", "result", "quiet-period")
				if err != nil {
					return err
				}
				schedule := cloudapitype.CreateScheduledAgentAutomationV2RequestBuilder{
					CreateAgentAutomationV2RequestBuilder: base,
					ScheduleCron:                          current.ScheduleCron,
				}
				if cmd.Flags().Changed("schedule") {
					schedule.ScheduleCron = config.schedule
				}
				req = schedule.Build()
			}

			updated, err := c.UpdateAgentAutomation(cmd.Context(), org, current.ID, req)
			if err != nil {
				return automationError(err, org, posArgs[0])
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "Updated automation %s (%s) in organization %s\n", updated.Name, updated.ID, org)
			return outputFormat.Get()(cmd.OutOrStdout(), describeAutomation(updated, agentNames))
		},
	}

	constrictor.AttachArguments(cmd, automationIDArgument)
	addAutomationOrgFlag(cmd, &org)
	addAutomationConfigFlags(cmd, &config, 0)
	outputflag.VarP(cmd.Flags(), &outputFormat)
	return cmd
}
