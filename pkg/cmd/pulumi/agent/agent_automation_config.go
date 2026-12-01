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
	"strings"

	"github.com/spf13/cobra"

	cloudapitype "github.com/pulumi/pulumi-cloud-sdk/go/apitype"
	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
)

// automationConfigArgs are the flags that set an automation's configuration, which `new` and `edit` share.
type automationConfigArgs struct {
	name        string
	agent       string
	prompt      string
	schedule    string
	webhook     string
	stacks      []string
	operations  []string
	results     []string
	quietPeriod int
}

const (
	minQuietPeriod = 1
	maxQuietPeriod = 3600
)

// addAutomationConfigFlags adds the flags that `new` and `edit` share. A defaultQuietPeriod of 0 is no default, for
// `edit`, which keeps the automation's quiet period.
func addAutomationConfigFlags(cmd *cobra.Command, args *automationConfigArgs, defaultQuietPeriod int) {
	flags := cmd.Flags()
	flags.StringVar(&args.name, "name", "", "A name for the automation")
	flags.StringVar(&args.agent, "agent", "", "The name of the agent that runs the automation's tasks")
	flags.StringVar(&args.prompt, "prompt", "", "What each task that the automation starts should do")
	flags.StringVar(&args.schedule, "schedule", "",
		"Start a task on a schedule, given as a five-field cron expression in UTC")
	flags.StringVar(&args.webhook, "webhook", "",
		"Start a task when a webhook receives an event from this kind of sender: "+
			joinStrings(cloudapitype.AgentWebhookPreset("").AllValues()))
	flags.StringArrayVar(&args.stacks, "stack", nil,
		"The name of a stack whose operations start a task; may be repeated")
	flags.StringArrayVar(&args.operations, "operation", nil,
		"A stack operation that starts a task when it finishes; may be repeated. One of: "+
			joinStrings(cloudapitype.StackOperation("").AllValues()))
	flags.StringArrayVar(&args.results, "result", nil,
		"A result of the stack operation that starts a task; may be repeated. One of: "+
			joinStrings(cloudapitype.AppOperationResult("").AllValues()))
	flags.IntVar(&args.quietPeriod, "quiet-period", defaultQuietPeriod, fmt.Sprintf(
		"For a webhook or stack operations, the seconds without a new event after which the next event "+
			"starts a new task, from %d to %d", minQuietPeriod, maxQuietPeriod))
}

// validate rejects the values that Pulumi Cloud doesn't accept, and names the flag that set them.
func (a automationConfigArgs) validate(cmd *cobra.Command) error {
	for _, text := range []struct{ flag, value string }{
		{"name", a.name}, {"agent", a.agent}, {"prompt", a.prompt}, {"schedule", a.schedule},
	} {
		if cmd.Flags().Changed(text.flag) && strings.TrimSpace(text.value) == "" {
			return cmdCmd.ConfigurationError{Message: fmt.Sprintf("--%s can't be empty", text.flag)}
		}
	}
	if cmd.Flags().Changed("quiet-period") && (a.quietPeriod < minQuietPeriod || a.quietPeriod > maxQuietPeriod) {
		return cmdCmd.ConfigurationError{Message: fmt.Sprintf(
			"invalid --quiet-period %d: expected %d to %d", a.quietPeriod, minQuietPeriod, maxQuietPeriod)}
	}
	return nil
}

// parseEnum converts the values of a flag to an enum of the Pulumi Cloud API, and rejects the ones it doesn't have.
func parseEnum[T interface {
	~string
	IsValid() bool
	AllValues() []T
}](flag string, values []string) ([]T, error) {
	parsed := make([]T, len(values))
	for i, v := range values {
		parsed[i] = T(v)
		if !parsed[i].IsValid() {
			return nil, cmdCmd.ConfigurationError{Message: fmt.Sprintf(
				"invalid --%s %q: expected one of %s", flag, v, joinStrings(parsed[i].AllValues()))}
		}
	}
	return parsed, nil
}

func (a automationConfigArgs) webhookPreset() (cloudapitype.AgentWebhookPreset, error) {
	presets, err := parseEnum[cloudapitype.AgentWebhookPreset]("webhook", []string{a.webhook})
	if err != nil {
		return "", err
	}
	return presets[0], nil
}

// triggerStacks resolves the --stack values to the stacks of a stack operation trigger.
func (a automationConfigArgs) triggerStacks(
	c agentClients, org string,
) ([]cloudapitype.AppPulumiStackReference, error) {
	stacks := make([]cloudapitype.AppPulumiStackReference, len(a.stacks))
	for i, s := range a.stacks {
		project, name, err := c.resolveStack(s, org)
		if err != nil {
			return nil, err
		}
		stacks[i] = cloudapitype.AppPulumiStackReference{Name: name, RoutingProject: project}
	}
	return stacks, nil
}

// firstChanged returns the first of the named flags that was passed, or "".
func firstChanged(cmd *cobra.Command, names ...string) string {
	if i := slices.IndexFunc(names, cmd.Flags().Changed); i >= 0 {
		return names[i]
	}
	return ""
}

// automationTask is the task that each run of an automation starts.
func automationTask(prompt, agentID string) cloudapitype.CreateAgentTaskRequest {
	return cloudapitype.CreateAgentTaskRequest{
		Message:           cloudapitype.AgentUserEventMessageBuilder{Content: prompt}.Build(),
		AgentDefinitionID: &agentID,
	}
}
