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

package hints

import "time"

// AgentSkills suggests Pulumi's agent skills to users who create a new project and don't have them yet.
var AgentSkills = Hint{
	ID:       "agent-skills",
	Cooldown: 30 * 24 * time.Hour,
	Message: "Pulumi agent skills help AI agents write and operate Pulumi programs. " +
		"Install them with `npx skills add pulumi/agent-skills/pulumi --skill '*'`, or in Claude Code with " +
		"`/plugin marketplace add pulumi/agent-skills` and `/plugin install pulumi@pulumi-agent-skills`.\n" +
		"Learn more: https://github.com/pulumi/agent-skills?utm_source=cli",
}

// AgentSkillsForAgents points AI coding agents that don't have Pulumi's agent skills at `pulumi skill list`. It has
// a shorter cooldown than AgentSkills, because agents start each session without remembering earlier hints.
var AgentSkillsForAgents = Hint{
	ID:        "agent-skills-agent",
	Cooldown:  24 * time.Hour,
	ForAgents: true,
	Message: "Pulumi agent skills teach coding agents how to write, deploy and debug Pulumi programs. " +
		"Before you work with Pulumi, run: `pulumi skill list`",
}

// DriftDetection suggests Pulumi Cloud's scheduled drift detection after a refresh finds drift.
var DriftDetection = Hint{
	ID:       "drift-detection",
	Cooldown: 7 * 24 * time.Hour,
	Message: "This refresh found drift. Pulumi Deployments can detect drift on a schedule and alert you, " +
		"or fix it automatically.\nLearn more: https://www.pulumi.com/docs/deployments/concepts/drift/?utm_source=cli",
	CloudOnly: true,
}

// ESCCredentials suggests Pulumi ESC after a provider says that dynamic credentials may help with a failure. The
// provider writes the message, because it knows its cloud and how to set up ESC for it.
func ESCCredentials(message string) Hint {
	return Hint{
		ID:               "esc-credentials",
		Cooldown:         7 * 24 * time.Hour,
		Message:          message,
		CloudOnly:        true,
		HideFromNewUsers: true,
	}
}

// NeoDebug suggests debugging a preview's or update's diagnostics with Pulumi Neo, at link or by running debugCommand.
func NeoDebug(link, debugCommand string) Hint {
	return Hint{
		ID:       "neo-debug",
		Cooldown: 7 * 24 * time.Hour,
		Message: "Pulumi Neo can help with these diagnostics: " + link + "\n" +
			"Or run `" + debugCommand + "` for an interactive agent in your terminal.",
		CloudOnly: true,
	}
}

// OfferNeoDebug offers the NeoDebug hint. Commands set it as the display's OfferNeoLink.
func (m *Manager) OfferNeoDebug(link, debugCommand string) { m.Offer(NeoDebug(link, debugCommand)) }
