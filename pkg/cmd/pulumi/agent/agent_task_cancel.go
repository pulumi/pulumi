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

	"github.com/spf13/cobra"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/util/outputflag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
)

// cancelledTask is the JSON output of `pulumi agent task cancel`.
type cancelledTask struct {
	taskResult
	// CancelRequested is false when the task wasn't running, so there was nothing to stop.
	CancelRequested bool `json:"cancelRequested"`
}

func newAgentTaskCancelCmd(factory agentClientFactory) *cobra.Command {
	var org string
	outputFormat := taskResultOutputFormat[cancelledTask]()
	cmd := &cobra.Command{
		Use:   "cancel",
		Short: "[EXPERIMENTAL] Stop an in-progress task",
		Long: "[EXPERIMENTAL] Stop an in-progress task.\n" +
			"\n" +
			"Asks the agent to stop its current turn. The task keeps its history, and you can give it\n" +
			"more work with `pulumi agent task reply`. Cancelling a task that isn't running does\n" +
			"nothing.",
		Example: "  pulumi agent task cancel <task-id>",
		RunE: func(cmd *cobra.Command, posArgs []string) error {
			c, org, err := factory(cmd.Context(), org)
			if err != nil {
				return err
			}
			taskID := posArgs[0]
			task, err := c.GetAgentTask(cmd.Context(), org, taskID)
			if err != nil {
				return taskError(err, org, taskID)
			}
			result := cancelledTask{taskResult: taskResult{OrganizationName: org, TaskID: taskID}}
			if task.Status == cloudapitype.AgentTaskStatusRunning {
				event := apitype.AgentUserEventCancel{Type: "user_cancel"}
				err := c.PostNeoTaskUserEvent(cmd.Context(), org, taskID, event)
				// Pulumi Cloud answers 409 when the task stopped running after it was read.
				if err != nil && !hasStatus(err, http.StatusConflict) {
					return fmt.Errorf("cancelling task %s: %w", taskID, err)
				}
				result.CancelRequested = err == nil
			}
			status := fmt.Sprintf("Task %s isn't running", taskID)
			if result.CancelRequested {
				status = fmt.Sprintf("Asked task %s to stop", taskID)
			}
			return outputFormat.Get()(cmd.OutOrStdout(), cmd.ErrOrStderr(), result, status)
		},
	}

	constrictor.AttachArguments(cmd, taskIDArgument)
	addTaskOrgFlag(cmd, &org)
	outputflag.VarP(cmd.Flags(), &outputFormat)
	return cmd
}
