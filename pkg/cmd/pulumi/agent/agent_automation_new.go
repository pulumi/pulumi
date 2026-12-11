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
	"strings"

	"github.com/spf13/cobra"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
)

const defaultQuietPeriod = 30

func newAgentAutomationNewCmd(factory agentClientFactory) *cobra.Command {
	var org string
	var stackOperation bool
	var config automationConfigArgs
	outputFormat := automationOutputFormat()
	cmd := &cobra.Command{
		Use:     "new",
		Aliases: []string{"create", "setup"},
		Short:   "[EXPERIMENTAL] Create a scheduled or triggered automation",
		Long: "[EXPERIMENTAL] Create a scheduled or triggered automation.\n" +
			"\n" +
			"Creates an automation that starts a task for an agent, with the given prompt. Pass one of\n" +
			"--schedule, --webhook, or --stack-operation to choose what starts the tasks. That choice\n" +
			"can't change after the automation is created.\n" +
			"\n" +
			"A webhook automation prints the URL to send events to, and a secret that authenticates\n" +
			"them. The secret is shown only once.",
		Example: "  # Start a task every Monday at 09:00 UTC\n" +
			"  pulumi agent automation new --name \"Weekly drift check\" --agent drift-fixer \\\n" +
			"      --prompt \"Check the production stacks for drift\" --schedule \"0 9 * * 1\"\n\n" +
			"  # Start a task when an update of a stack fails\n" +
			"  pulumi agent automation new --name \"Explain failed updates\" --agent troubleshooter \\\n" +
			"      --prompt \"Explain why the update failed\" --stack-operation \\\n" +
			"      --stack acme/web/prod --operation update --result failed\n\n" +
			"  # Start a task when Datadog sends an alert\n" +
			"  pulumi agent automation new --name \"Investigate alerts\" --agent on-call \\\n" +
			"      --prompt \"Investigate this alert\" --webhook datadog",
		RunE: func(cmd *cobra.Command, _ []string) error {
			for _, required := range []struct{ flag, value string }{
				{"name", config.name}, {"agent", config.agent}, {"prompt", config.prompt},
			} {
				if strings.TrimSpace(required.value) == "" {
					return cmdCmd.ConfigurationError{Message: fmt.Sprintf("--%s is required", required.flag)}
				}
			}
			if err := config.validate(cmd); err != nil {
				return err
			}
			scheduled, webhook := cmd.Flags().Changed("schedule"), cmd.Flags().Changed("webhook")
			switch {
			case !scheduled && !webhook && !stackOperation:
				return cmdCmd.ConfigurationError{
					Message: "pass one of --schedule, --webhook, or --stack-operation to choose what starts the tasks",
				}
			case !stackOperation && firstChanged(cmd, "stack", "operation", "result") != "":
				return cmdCmd.ConfigurationError{Message: fmt.Sprintf(
					"--%s needs --stack-operation", firstChanged(cmd, "stack", "operation", "result"))}
			case scheduled && cmd.Flags().Changed("quiet-period"):
				return cmdCmd.ConfigurationError{Message: "--quiet-period doesn't apply to --schedule"}
			}
			if stackOperation {
				for _, flag := range []string{"stack", "operation", "result"} {
					if !cmd.Flags().Changed(flag) {
						return cmdCmd.ConfigurationError{Message: "--stack-operation needs at least one --" + flag}
					}
				}
			}

			c, org, err := factory(cmd.Context(), org)
			if err != nil {
				return err
			}
			agentNames, err := listAgentNames(cmd.Context(), c, org)
			if err != nil {
				return err
			}
			agentID, err := agentIDByName(agentNames, config.agent, org)
			if err != nil {
				return err
			}

			base := cloudapitype.CreateAgentAutomationV2RequestBuilder{
				Name: config.name,
				Task: automationTask(config.prompt, agentID),
			}
			trigger := cloudapitype.CreateAgentAutomationTriggerBuilder{QuietPeriodSeconds: config.quietPeriod}
			var req cloudapitype.CreateAgentAutomationV2Request
			switch {
			case scheduled:
				req = cloudapitype.CreateScheduledAgentAutomationV2RequestBuilder{
					CreateAgentAutomationV2RequestBuilder: base,
					ScheduleCron:                          config.schedule,
				}.Build()
			case webhook:
				preset, err := config.webhookPreset()
				if err != nil {
					return err
				}
				req = cloudapitype.CreateTriggeredAgentAutomationV2RequestBuilder{
					CreateAgentAutomationV2RequestBuilder: base,
					Trigger: cloudapitype.CreateAgentAutomationWebhookTriggerBuilder{
						CreateAgentAutomationTriggerBuilder: trigger,
						WebhookPreset:                       preset,
					}.Build(),
				}.Build()
			default:
				operations, err := parseEnum[cloudapitype.StackOperation]("operation", config.operations)
				if err != nil {
					return err
				}
				results, err := parseEnum[cloudapitype.AppOperationResult]("result", config.results)
				if err != nil {
					return err
				}
				stacks, err := config.triggerStacks(c, org)
				if err != nil {
					return err
				}
				req = cloudapitype.CreateTriggeredAgentAutomationV2RequestBuilder{
					CreateAgentAutomationV2RequestBuilder: base,
					Trigger: cloudapitype.CreateAgentAutomationStackOperationTriggerBuilder{
						CreateAgentAutomationTriggerBuilder: trigger,
						Operations:                          operations,
						Results:                             results,
						Stacks:                              stacks,
					}.Build(),
				}.Build()
			}

			created, err := c.CreateAgentAutomation(cmd.Context(), org, req)
			if err != nil {
				return invalidRequestError(err)
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "Created automation %s (%s) in organization %s\n", created.Name, created.ID, org)
			return outputFormat.Get()(cmd.OutOrStdout(), describeAutomation(created, agentNames))
		},
	}

	constrictor.AttachArguments(cmd, constrictor.NoArgs)
	addAutomationOrgFlag(cmd, &org)
	addAutomationConfigFlags(cmd, &config, defaultQuietPeriod)
	cmd.Flags().BoolVar(&stackOperation, "stack-operation", false,
		"Start a task when an operation on a stack finishes; choose which with --stack, --operation, and --result")
	cmd.MarkFlagsMutuallyExclusive("schedule", "webhook", "stack-operation")
	outputflag.VarP(cmd.Flags(), &outputFormat)
	return cmd
}
