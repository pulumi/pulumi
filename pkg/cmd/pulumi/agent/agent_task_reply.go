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
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
)

func newAgentTaskReplyCmd(factory agentClientFactory) *cobra.Command {
	var org, message string
	outputFormat := taskResultOutputFormat[taskResult]()
	cmd := &cobra.Command{
		Use:   "reply",
		Short: "[EXPERIMENTAL] Add context or answer a question",
		Long: "[EXPERIMENTAL] Add context or answer a question.\n" +
			"\n" +
			"Sends a message to a task, which starts the agent's next turn. Use it to answer a question\n" +
			"that the agent asked, or to give an idle task more work. A task that is still running\n" +
			"doesn't accept a reply: wait for it to become idle, or stop it with\n" +
			"`pulumi agent task cancel`.",
		Example: "  pulumi agent task reply <task-id> --message \"Yes, open the pull request\"",
		RunE: func(cmd *cobra.Command, posArgs []string) error {
			if strings.TrimSpace(message) == "" {
				return cmdCmd.ConfigurationError{Message: "a message is required: pass --message <text>"}
			}
			c, org, err := factory(cmd.Context(), org)
			if err != nil {
				return err
			}
			taskID := posArgs[0]
			event := apitype.AgentUserEventUserMessage{Type: "user_message", Content: message}
			err = c.PostNeoTaskUserEvent(cmd.Context(), org, taskID, event)
			if hasStatus(err, http.StatusConflict) {
				return fmt.Errorf("task %s is still running; wait for it to become idle, or stop it with "+
					"`pulumi agent task cancel %s`", taskID, taskID)
			}
			if err != nil {
				return taskError(fmt.Errorf("replying to task %s: %w", taskID, err), org, taskID)
			}
			return outputFormat.Get()(cmd.OutOrStdout(), cmd.ErrOrStderr(),
				taskResult{OrganizationName: org, TaskID: taskID}, "Sent the reply to task "+taskID)
		},
	}

	constrictor.AttachArguments(cmd, taskIDArgument)
	addTaskOrgFlag(cmd, &org)
	cmd.Flags().StringVarP(&message, "message", "m", "", "The reply")
	outputflag.VarP(cmd.Flags(), &outputFormat)
	return cmd
}
