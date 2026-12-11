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
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
)

type agentClient interface {
	ListAgentDefinitions(ctx context.Context, orgName string) (cloudapitype.ListAgentDefinitionsResponse, error)
	CreateAgentDefinition(
		ctx context.Context, orgName string, req cloudapitype.CreateAgentDefinitionRequest,
	) (cloudapitype.AgentDefinition, error)
	UpdateAgentDefinition(
		ctx context.Context, orgName, definitionID string, req cloudapitype.CreateAgentDefinitionRequest,
	) (cloudapitype.AgentDefinition, error)
	DeleteAgentDefinition(ctx context.Context, orgName, definitionID string) error
	GetOrgRole(ctx context.Context, orgName, roleID string) (apitype.Role, error)
}

// agentClientFactory returns the client and the organization to use: orgFlag, else the default organization, else the
// user's own.
type agentClientFactory func(ctx context.Context, orgFlag string) (agentClient, string, error)

// NewAgentCmd creates the `pulumi agent` command.
func NewAgentCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "[EXPERIMENTAL] Manage agents in Pulumi Cloud",
		Long: "[EXPERIMENTAL] Manage agents in Pulumi Cloud.\n" +
			"\n" +
			"An agent is a saved configuration that tasks run as: its instructions, the role that sets\n" +
			"what it can access, and the integrations it can use.\n" +
			"\n" +
			"To work with Neo interactively in your terminal, see `pulumi neo`.",
		Example: "  pulumi agent list\n" +
			"  pulumi agent new drift-fixer --instructions-file ./instructions.md\n" +
			"  pulumi agent get drift-fixer",
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}

	constrictor.AttachArguments(cmd, constrictor.NoArgs)

	factory := newAgentClientFactory(pkgWorkspace.Instance, cmdBackend.DefaultLoginManager)
	cmd.AddCommand(newAgentListCmd(factory))
	cmd.AddCommand(newAgentGetCmd(factory))
	cmd.AddCommand(newAgentNewCmd(factory))
	cmd.AddCommand(newAgentEditCmd(factory))
	cmd.AddCommand(newAgentRemoveCmd(factory))
	return cmd
}

func newAgentClientFactory(ws pkgWorkspace.Context, lm cmdBackend.LoginManager) agentClientFactory {
	return func(ctx context.Context, orgFlag string) (agentClient, string, error) {
		opts := display.Options{Color: cmdutil.GetGlobalColorization()}
		be, err := cmdBackend.CurrentBackend(ctx, ws, lm, nil, opts)
		if err != nil {
			return nil, "", err
		}
		cloudBackend, ok := be.(httpstate.Backend)
		if !ok {
			return nil, "", errors.New("agents require the Pulumi Cloud backend; run `pulumi login`")
		}
		userName, orgs, _, err := cloudBackend.CurrentUser()
		if err != nil {
			return nil, "", err
		}
		org := orgFlag
		if org == "" {
			defaultOrg, err := cloudBackend.GetDefaultOrg(ctx)
			if err != nil {
				return nil, "", err
			}
			org = defaultOrg
		}
		if org == "" {
			org = userName
		}
		if !slices.Contains(orgs, org) && org != userName {
			return nil, "", fmt.Errorf("user %s is not a member of organization %s", userName, org)
		}
		return cloudBackend.Client(), org, nil
	}
}

func addOrgFlag(cmd *cobra.Command, org *string) {
	cmd.Flags().StringVar(org, "org", "", "The organization that owns the agents. Defaults to the default organization")
}

var agentNameArgument = &constrictor.Arguments{
	Arguments: []constrictor.Argument{{Name: "name"}},
	Required:  1,
}

// findAgent returns the agent with the given name. The API addresses agents by ID, so an ID is accepted too.
func findAgent(ctx context.Context, c agentClient, org, name string) (cloudapitype.AgentDefinition, error) {
	resp, err := c.ListAgentDefinitions(ctx, org)
	if err != nil {
		return cloudapitype.AgentDefinition{}, err
	}
	for _, match := range []func(cloudapitype.AgentDefinition) bool{
		func(a cloudapitype.AgentDefinition) bool { return a.Name == name },
		func(a cloudapitype.AgentDefinition) bool { return a.ID == name },
	} {
		if i := slices.IndexFunc(resp.Definitions, match); i >= 0 {
			return resp.Definitions[i], nil
		}
	}
	return cloudapitype.AgentDefinition{}, agentNotFoundError(name, org)
}

func agentNotFoundError(name, org string) error {
	return fmt.Errorf("agent %q not found in organization %s; list agents with `pulumi agent list`", name, org)
}
