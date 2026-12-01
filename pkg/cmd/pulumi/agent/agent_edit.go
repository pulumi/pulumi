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
	"slices"

	"github.com/spf13/cobra"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
)

var agentEditFlags = []string{
	"name", "display-name", "purpose", "instructions", "instructions-file", "role",
	"integration", "no-integrations", "all-integrations", "approval-mode",
}

func newAgentEditCmd(factory agentClientFactory) *cobra.Command {
	var org, name string
	var allIntegrations bool
	var config agentConfigArgs
	outputFormat := agentOutputFormat()
	cmd := &cobra.Command{
		Use:     "edit",
		Aliases: []string{"update", "modify"},
		Short:   "Update an agent's configuration",
		Long: "Update an agent's configuration.\n" +
			"\n" +
			"Changes the settings whose flags are passed, and leaves the others as they are. Pass an\n" +
			"empty value to clear --display-name, --purpose, or --instructions. Pass --role \"\" to return\n" +
			"the agent to the organization's default role.\n" +
			"\n" +
			"Tasks that are already running use new instructions and a new approval mode from their\n" +
			"next turn. Other changes apply to the tasks that start after them.",
		Example: "  # Replace an agent's instructions\n" +
			"  pulumi agent edit drift-fixer --instructions-file ./instructions.md\n\n" +
			"  # Rename an agent\n" +
			"  pulumi agent edit drift-fixer --name drift-reviewer\n\n" +
			"  # Return an agent to the organization's default role\n" +
			"  pulumi agent edit drift-fixer --role \"\"",
		RunE: func(cmd *cobra.Command, posArgs []string) error {
			if !slices.ContainsFunc(agentEditFlags, cmd.Flags().Changed) {
				return cmdCmd.ConfigurationError{Message: "nothing to update: pass at least one flag to change"}
			}
			c, org, err := factory(cmd.Context(), org)
			if err != nil {
				return err
			}
			current, err := findAgent(cmd.Context(), c, org, posArgs[0])
			if err != nil {
				return err
			}

			req := cloudapitype.CreateAgentDefinitionRequest{
				Name:                current.Name,
				PermissionMode:      current.PermissionMode,
				CustomInstructions:  current.CustomInstructions,
				EnabledIntegrations: current.EnabledIntegrations,
				Purpose:             current.Purpose,
				Avatar:              current.Avatar,
				ApprovalMode:        current.ApprovalMode,
			}
			// An agent without a display name reports its name as one. Sending that back would keep the old name on
			// display after a rename.
			if current.DisplayName != current.Name {
				req.DisplayName = current.DisplayName
			}
			if cmd.Flags().Changed("name") {
				req.Name = name
			}
			if allIntegrations {
				req.EnabledIntegrations = nil
			}
			if err := config.apply(cmd.Flags(), cmd.InOrStdin(), &req); err != nil {
				return err
			}

			updated, err := c.UpdateAgentDefinition(cmd.Context(), org, current.ID, req)
			if err != nil {
				return invalidRequestError(err)
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "Updated agent %s in organization %s\n", updated.Name, org)
			return outputFormat.Get()(cmd.OutOrStdout(), describeAgent(cmd.Context(), c, org, updated))
		},
	}

	constrictor.AttachArguments(cmd, agentNameArgument)
	addOrgFlag(cmd, &org)
	cmd.Flags().StringVar(&name, "name", "", "Rename the agent")
	addAgentConfigFlags(cmd, &config)
	cmd.Flags().BoolVar(&allIntegrations, "all-integrations", false,
		"Let the agent use all of the organization's integrations")
	cmd.MarkFlagsMutuallyExclusive("integration", "no-integrations", "all-integrations")
	outputflag.VarP(cmd.Flags(), &outputFormat)
	return cmd
}
