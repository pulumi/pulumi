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

func newAgentGetCmd(factory agentClientFactory) *cobra.Command {
	var org string
	outputFormat := agentOutputFormat()
	cmd := &cobra.Command{
		Use:   "get",
		Short: "[EXPERIMENTAL] Show an agent's instructions, role, and integrations",
		Long: "[EXPERIMENTAL] Show an agent's instructions, role, and integrations.\n" +
			"\n" +
			"Shows how an agent is configured: its instructions, the role its tasks assume, the\n" +
			"integrations it can use, and whether it's paused.",
		Example: "  pulumi agent get drift-fixer\n" +
			"  pulumi agent get drift-fixer --output json",
		RunE: func(cmd *cobra.Command, posArgs []string) error {
			c, org, err := factory(cmd.Context(), org)
			if err != nil {
				return err
			}
			a, err := findAgent(cmd.Context(), c, org, posArgs[0])
			if err != nil {
				return err
			}
			return outputFormat.Get()(cmd.OutOrStdout(), describeAgent(cmd.Context(), c, org, a))
		},
	}

	constrictor.AttachArguments(cmd, agentNameArgument)
	addOrgFlag(cmd, &org)
	outputflag.VarP(cmd.Flags(), &outputFormat)
	return cmd
}
