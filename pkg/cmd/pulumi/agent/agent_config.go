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
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
)

// agentConfigArgs are the flags that set an agent's configuration, which `new` and `edit` share.
type agentConfigArgs struct {
	displayName      string
	purpose          string
	instructions     string
	instructionsFile string
	role             string
	integrations     []string
	noIntegrations   bool
	approvalMode     string
}

func addAgentConfigFlags(cmd *cobra.Command, args *agentConfigArgs) {
	flags := cmd.Flags()
	flags.StringVar(&args.displayName, "display-name", "", "The label shown for the agent in Pulumi Cloud")
	flags.StringVar(&args.purpose, "purpose", "", "A one-line description of what the agent is for")
	flags.StringVar(&args.instructions, "instructions", "", "Instructions that shape how the agent works")
	flags.StringVar(&args.instructionsFile, "instructions-file", "",
		"Read the agent's instructions from this file (use - for stdin)")
	flags.StringVar(&args.role, "role", "",
		"The ID of the role that the agent's tasks assume; see the IDs with pulumi org role list. Without "+
			"a role, Pulumi Cloud gives the agent the organization's default role")
	flags.StringArrayVar(&args.integrations, "integration", nil,
		"The ID of an integration that the agent can use; may be repeated. By default the agent can use "+
			"all of the organization's integrations")
	flags.BoolVar(&args.noIntegrations, "no-integrations", false, "Don't let the agent use any integration")
	flags.StringVar(&args.approvalMode, "approval-mode", "",
		"Which of the agent's actions wait for approval: manual, balanced, or auto")
	cmd.MarkFlagsMutuallyExclusive("instructions", "instructions-file")
	cmd.MarkFlagsMutuallyExclusive("integration", "no-integrations")
}

// apply sets the fields of req whose flags were passed, and leaves the others as they are.
func (a agentConfigArgs) apply(
	flags *pflag.FlagSet, stdin io.Reader, req *cloudapitype.CreateAgentDefinitionRequest,
) error {
	if flags.Changed("display-name") {
		req.DisplayName = a.displayName
	}
	if flags.Changed("purpose") {
		req.Purpose = a.purpose
	}
	if flags.Changed("instructions") {
		req.CustomInstructions = a.instructions
	}
	if flags.Changed("instructions-file") {
		instructions, err := readInstructions(stdin, a.instructionsFile)
		if err != nil {
			return err
		}
		req.CustomInstructions = instructions
	}
	if flags.Changed("role") {
		// An empty role selects the organization's default. On an update, a request without a role keeps the current one.
		req.RoleID = &a.role
	}
	if flags.Changed("integration") {
		req.EnabledIntegrations = make([]cloudapitype.AgentTaskIntegrationRef, len(a.integrations))
		for i, id := range a.integrations {
			req.EnabledIntegrations[i] = cloudapitype.AgentTaskIntegrationRef{ID: id}
		}
	}
	if a.noIntegrations {
		req.EnabledIntegrations = []cloudapitype.AgentTaskIntegrationRef{}
	}
	if flags.Changed("approval-mode") {
		mode := cloudapitype.NeoApprovalMode(a.approvalMode)
		modes := []cloudapitype.NeoApprovalMode{
			cloudapitype.NeoApprovalModeManual, cloudapitype.NeoApprovalModeBalanced, cloudapitype.NeoApprovalModeAuto,
		}
		if !slices.Contains(modes, mode) {
			return cmdCmd.ConfigurationError{Message: fmt.Sprintf(
				"invalid --approval-mode %q: expected manual, balanced, or auto", a.approvalMode)}
		}
		req.ApprovalMode = mode
	}
	return nil
}

func readInstructions(stdin io.Reader, file string) (string, error) {
	var data []byte
	var err error
	if file == "-" {
		data, err = io.ReadAll(stdin)
	} else {
		data, err = os.ReadFile(file)
	}
	if err != nil {
		return "", fmt.Errorf("reading the agent's instructions: %w", err)
	}
	return string(data), nil
}

// invalidRequestError turns the 400 that Pulumi Cloud returns for an invalid request into a ConfigurationError.
func invalidRequestError(err error) error {
	if apiErr, ok := errors.AsType[*apitype.ErrorResponse](err); ok && apiErr.Code == http.StatusBadRequest {
		return cmdCmd.ConfigurationError{Message: err.Error()}
	}
	return err
}
