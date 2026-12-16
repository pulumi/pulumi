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
	"net/http"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	"github.com/pulumi/pulumi/pkg/v3/backend"
	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate"
	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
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

	ListAgentAutomations(
		ctx context.Context, orgName, continuationToken string,
	) (cloudapitype.ListAgentAutomationsV2Response, error)
	GetAgentAutomation(ctx context.Context, orgName, automationID string) (cloudapitype.AgentAutomationV2, error)
	CreateAgentAutomation(
		ctx context.Context, orgName string, req cloudapitype.CreateAgentAutomationV2Request,
	) (cloudapitype.AgentAutomationV2, error)
	UpdateAgentAutomation(
		ctx context.Context, orgName, automationID string, req cloudapitype.CreateAgentAutomationV2Request,
	) (cloudapitype.AgentAutomationV2, error)
	DeleteAgentAutomation(ctx context.Context, orgName, automationID string) error

	CreateNeoTask(
		ctx context.Context, orgName, content, stackName, projectName string, opts client.CreateNeoTaskOptions,
	) (*client.NeoTaskResponse, error)
	ListAgentTasks(
		ctx context.Context, orgName string, opts client.ListAgentTasksOptions,
	) (cloudapitype.ListAgentTasksResponse, error)
	GetAgentTask(ctx context.Context, orgName, taskID string) (cloudapitype.AgentTask, error)
	GetNeoTaskEvents(ctx context.Context, orgName, taskID string) ([]apitype.AgentConsoleEvent, string, error)
	PostNeoTaskUserEvent(ctx context.Context, orgName, taskID string, body any) error

	// URL is the Pulumi Cloud API URL, which console links are derived from.
	URL() string
}

// stackParser resolves a --stack value against the current project and the default organization.
type stackParser interface {
	ParseStackReference(s string) (backend.StackReference, error)
}

type agentClients struct {
	agentClient
	stacks stackParser
}

// resolveStack returns the project and name of the stack that a --stack value names. The stack has to belong to org.
func (c agentClients) resolveStack(stack, org string) (string, string, error) {
	// A stack name without an organization would get the default organization, which --org can differ from.
	if !strings.Contains(stack, "/") {
		stack = org + "/" + stack
	}
	ref, err := c.stacks.ParseStackReference(stack)
	if err != nil {
		return "", "", err
	}
	if owned, ok := ref.(interface{ Organization() (string, bool) }); ok {
		if owner, ok := owned.Organization(); ok && owner != org {
			return "", "", cmdCmd.ConfigurationError{Message: fmt.Sprintf(
				"stack %s belongs to organization %s, not %s; pass --org %s",
				ref.FullyQualifiedName(), owner, org, owner)}
		}
	}
	project, _ := ref.Project()
	return project.String(), ref.Name().String(), nil
}

// agentClientFactory returns the clients and the organization to use: orgFlag, else the default organization, else the
// user's own.
type agentClientFactory func(ctx context.Context, orgFlag string) (agentClients, string, error)

// NewAgentCmd creates the `pulumi agent` command.
func NewAgentCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "[EXPERIMENTAL] Manage agents, their tasks, and their automations in Pulumi Cloud",
		Long: "[EXPERIMENTAL] Manage agents, their tasks, and their automations in Pulumi Cloud.\n" +
			"\n" +
			"An agent is a saved configuration that tasks run as: its instructions, the role that sets\n" +
			"what it can access, and the integrations it can use. A task is one piece of work that runs\n" +
			"in Pulumi Cloud, where you can follow it and reply to it. An automation starts tasks for\n" +
			"an agent on a schedule or when an event happens.\n" +
			"\n" +
			"To work with Neo interactively in your terminal, see `pulumi neo`.",
		Example: "  pulumi agent list\n" +
			"  pulumi agent new drift-fixer --instructions-file ./instructions.md\n" +
			"  pulumi agent task new --agent drift-fixer --prompt \"Fix the drift in web/prod\"\n" +
			"  pulumi agent task get <task-id>\n" +
			"  pulumi agent automation list --agent drift-fixer",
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
	cmd.AddCommand(newAgentTaskCmd(factory))
	cmd.AddCommand(newAgentAutomationCmd(factory))
	return cmd
}

func newAgentClientFactory(ws pkgWorkspace.Context, lm cmdBackend.LoginManager) agentClientFactory {
	return func(ctx context.Context, orgFlag string) (agentClients, string, error) {
		project, _, err := ws.ReadProject("")
		if err != nil && !errors.Is(err, workspace.ErrProjectNotFound) {
			return agentClients{}, "", err
		}
		opts := display.Options{Color: cmdutil.GetGlobalColorization()}
		be, err := cmdBackend.CurrentBackend(ctx, ws, lm, project, opts)
		if err != nil {
			return agentClients{}, "", err
		}
		cloudBackend, ok := be.(httpstate.Backend)
		if !ok {
			return agentClients{}, "", errors.New("agents require the Pulumi Cloud backend; run `pulumi login`")
		}
		userName, orgs, _, err := cloudBackend.CurrentUser()
		if err != nil {
			return agentClients{}, "", err
		}
		org := orgFlag
		if org == "" {
			defaultOrg, err := cloudBackend.GetDefaultOrg(ctx)
			if err != nil {
				return agentClients{}, "", err
			}
			org = defaultOrg
		}
		if org == "" {
			org = userName
		}
		if !slices.Contains(orgs, org) && org != userName {
			return agentClients{}, "", fmt.Errorf("user %s is not a member of organization %s", userName, org)
		}
		return agentClients{cloudBackend.Client(), cloudBackend}, org, nil
	}
}

func addOrgFlag(cmd *cobra.Command, org *string) {
	cmd.Flags().StringVar(org, "org", "", "The organization that owns the agents. Defaults to the default organization")
}

var agentNameArgument = &constrictor.Arguments{
	Arguments: []constrictor.Argument{{Name: "agent-name"}},
	Required:  1,
}

func hasStatus(err error, code int) bool {
	apiErr, ok := errors.AsType[*apitype.ErrorResponse](err)
	return ok && apiErr.Code == code
}

func isNotFound(err error) bool { return hasStatus(err, http.StatusNotFound) }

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

// listAgentNames maps the ID of each of the organization's agents to its name.
func listAgentNames(ctx context.Context, c agentClient, org string) (map[string]string, error) {
	resp, err := c.ListAgentDefinitions(ctx, org)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(resp.Definitions))
	for _, a := range resp.Definitions {
		names[a.ID] = a.Name
	}
	return names, nil
}

// agentIDByName returns the ID of the agent with the given name. As in findAgent, an ID is accepted too.
func agentIDByName(agentNames map[string]string, name, org string) (string, error) {
	for id, n := range agentNames {
		if n == name {
			return id, nil
		}
	}
	if _, ok := agentNames[name]; ok {
		return name, nil
	}
	return "", agentNotFoundError(name, org)
}

// agentLabel returns the name of the agent with the given ID, or "" for a nil ID. A deleted agent has no name, so its
// ID stands in.
func agentLabel(agentID *string, agentNames map[string]string) string {
	if agentID == nil {
		return ""
	}
	if name, ok := agentNames[*agentID]; ok {
		return name
	}
	return *agentID
}

func agentNotFoundError(name, org string) error {
	return fmt.Errorf("agent %q not found in organization %s; list agents with `pulumi agent list`", name, org)
}
