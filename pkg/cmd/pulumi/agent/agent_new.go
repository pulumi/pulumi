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
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
)

func newAgentNewCmd(factory agentClientFactory) *cobra.Command {
	var org string
	var config agentConfigArgs
	outputFormat := agentOutputFormat()
	cmd := &cobra.Command{
		Use:     "new",
		Aliases: []string{"create", "setup"},
		Short:   "[EXPERIMENTAL] Create an agent",
		Long: "[EXPERIMENTAL] Create an agent.\n" +
			"\n" +
			"Creates an agent that tasks and automations can run as. The <agent-name> argument is the handle\n" +
			"you use for the agent in other commands: lower-case letters, digits, and hyphens, unique\n" +
			"within the organization. Pass --name to set the name that Pulumi Cloud shows for the agent.\n" +
			"\n" +
			"Start a task as the agent with `pulumi agent task new --agent <name>`, or have a schedule\n" +
			"or an event start its tasks with `pulumi agent automation new`.",
		Example: "  # Create an agent with instructions from a file\n" +
			"  pulumi agent new drift-fixer --purpose \"Fixes drift\" --instructions-file ./instructions.md\n\n" +
			"  # Create an agent that assumes a role and can use one integration\n" +
			"  pulumi agent new cost-reviewer --instructions \"Review stacks for cost savings\" \\\n" +
			"      --role <role-id> --integration honeycomb",
		RunE: func(cmd *cobra.Command, posArgs []string) error {
			req := cloudapitype.CreateAgentDefinitionRequest{Name: posArgs[0]}
			if err := config.apply(cmd.Flags(), cmd.InOrStdin(), &req); err != nil {
				return err
			}
			c, org, err := factory(cmd.Context(), org)
			if err != nil {
				return err
			}
			created, err := c.CreateAgentDefinition(cmd.Context(), org, req)
			if err != nil {
				return invalidRequestError(err)
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "Created agent %s in organization %s\n", created.Name, org)
			return outputFormat.Get()(cmd.OutOrStdout(), describeAgent(cmd.Context(), c, org, created))
		},
	}

	constrictor.AttachArguments(cmd, agentNameArgument)
	addOrgFlag(cmd, &org)
	addAgentConfigFlags(cmd, &config)
	outputflag.VarP(cmd.Flags(), &outputFormat)
	return cmd
}
