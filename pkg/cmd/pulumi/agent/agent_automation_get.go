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
	"github.com/spf13/cobra"

	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
)

func newAgentAutomationGetCmd(factory agentClientFactory) *cobra.Command {
	var org string
	outputFormat := automationOutputFormat()
	cmd := &cobra.Command{
		Use:   "get",
		Short: "[EXPERIMENTAL] Show a scheduled or triggered automation",
		Long: "[EXPERIMENTAL] Show a scheduled or triggered automation.\n" +
			"\n" +
			"Shows what starts an automation's tasks, the agent that runs them, and the prompt that\n" +
			"each task starts with.",
		Example: "  pulumi agent automation get <automation-id>\n" +
			"  pulumi agent automation get <automation-id> --output json",
		RunE: func(cmd *cobra.Command, posArgs []string) error {
			c, org, err := factory(cmd.Context(), org)
			if err != nil {
				return err
			}
			a, err := c.GetAgentAutomation(cmd.Context(), org, posArgs[0])
			if err != nil {
				return automationError(err, org, posArgs[0])
			}
			agentNames, err := listAgentNames(cmd.Context(), c, org)
			if err != nil {
				return err
			}
			return outputFormat.Get()(cmd.OutOrStdout(), describeAutomation(a, agentNames))
		},
	}

	constrictor.AttachArguments(cmd, automationIDArgument)
	addAutomationOrgFlag(cmd, &org)
	outputflag.VarP(cmd.Flags(), &outputFormat)
	return cmd
}
