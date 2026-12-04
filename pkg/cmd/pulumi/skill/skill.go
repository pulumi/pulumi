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

package skill

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/hints"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

// NewSkillCmd creates the `pulumi skill` command group.
func NewSkillCmd(hm *hints.Manager) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skill",
		Short: "Work with Pulumi's agent skills for AI coding agents",
		Long: "Work with Pulumi's agent skills for AI coding agents.\n" +
			"\n" +
			"Agent skills teach coding agents such as Claude Code, Codex, Cursor, Gemini CLI, GitHub Copilot and " +
			"OpenCode how to write, deploy and debug Pulumi programs. They come from " +
			"https://github.com/" + repository + ".",
	}
	constrictor.AttachArguments(cmd, constrictor.NoArgs)

	cmd.AddCommand(newListCmd(hm))
	cmd.AddCommand(newGetCmd(hm))
	cmd.AddCommand(newInstallCmd(hm))
	return cmd
}

func newListCmd(hm *hints.Manager) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "list",
		Short:   "List the agent skills Pulumi offers",
		Long:    "List the agent skills Pulumi offers, from the latest release of https://github.com/" + repository + ".",
		Example: "  pulumi skill list\n  pulumi skill list --output json",
		RunE: func(cmd *cobra.Command, args []string) error {
			hm.Suppress()
			if output != "default" && output != "json" {
				return fmt.Errorf("invalid --output %q: must be default or json", output)
			}
			rel, err := fetchRelease(cmd.Context())
			if err != nil {
				return err
			}
			if output == "json" {
				return printListJSON(cmd.OutOrStdout(), rel)
			}
			return printList(cmd.OutOrStdout(), rel, cmdutil.Interactive())
		},
	}
	cmd.Aliases = []string{"ls"}
	constrictor.AttachArguments(cmd, constrictor.NoArgs)
	cmd.Flags().StringVarP(&output, "output", "o", "default", "The output format: default or json")
	return cmd
}

type listedSkill struct {
	// Name is the skill's name, which is also its directory name.
	Name string `json:"name"`
	// Group is the group of skills in pulumi/agent-skills the skill belongs to, such as "pulumi" or "migration".
	Group string `json:"group"`
	// Description is the description from the skill's SKILL.md, which tells agents when to use it.
	Description string `json:"description"`
	// Default is true for skills `pulumi skill install` installs when no skill is named.
	Default bool `json:"default"`
}

func printListJSON(w io.Writer, rel release) error {
	listed := struct {
		// Version is the tag of the pulumi/agent-skills release the skills come from.
		Version string `json:"version"`
		// Skills holds the release's skills.
		Skills []listedSkill `json:"skills"`
	}{Version: rel.Version.String(), Skills: []listedSkill{}}
	for _, s := range rel.Skills {
		listed.Skills = append(listed.Skills, listedSkill{
			Name: s.Name, Group: s.Group, Description: s.Description, Default: slices.Contains(defaultGroups, s.Group),
		})
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(listed)
}

func printList(w io.Writer, rel release, truncateDescriptions bool) error {
	table := cmdutil.Table{Headers: []string{"NAME", "GROUP", "DEFAULT", "DESCRIPTION"}}
	for _, s := range rel.Skills {
		isDefault := ""
		if slices.Contains(defaultGroups, s.Group) {
			isDefault = "yes"
		}
		description := s.Description
		if truncateDescriptions {
			description = truncate(description, 100)
		}
		table.Rows = append(table.Rows, cmdutil.TableRow{Columns: []string{s.Name, s.Group, isDefault, description}})
	}
	if err := cmdutil.FprintTable(w, table); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "\nSkills from %s v%s. Print one with `pulumi skill get <name>`, or install them "+
		"for your coding agents with `pulumi skill install [<skill>...]`.\n", repository, rel.Version)
	return err
}

func newGetCmd(hm *hints.Manager) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get",
		Short: "Print an agent skill",
		Long: "Print an agent skill.\n" +
			"\n" +
			"Prints the skill's SKILL.md, so a coding agent can use the skill without installing it, followed by " +
			"the skill's base directory. Paths in SKILL.md, such as references/ and scripts/, are relative to that " +
			"directory.",
		Example: "  pulumi skill get pulumi-overview",
		RunE: func(cmd *cobra.Command, args []string) error {
			hm.Suppress()
			rel, err := fetchRelease(cmd.Context())
			if err != nil {
				return err
			}
			return printSkill(cmd.OutOrStdout(), cmd.ErrOrStderr(), rel, args[0])
		},
	}
	constrictor.AttachArguments(cmd, &constrictor.Arguments{
		Arguments: []constrictor.Argument{{Name: "skill"}},
		Required:  1,
	})
	return cmd
}

func printSkill(stdout, stderr io.Writer, rel release, name string) error {
	i := slices.IndexFunc(rel.Skills, func(s skill) bool { return s.Name == name })
	if i < 0 {
		return fmt.Errorf("unknown skill %q; run `pulumi skill list` to see the available skills", name)
	}
	dir := rel.Skills[i].Dir
	data, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return err
	}
	if _, err := stdout.Write(data); err != nil {
		return err
	}
	_, err = fmt.Fprintf(stderr, "\nBase directory for this skill: %s\n"+
		"Paths in SKILL.md, such as references/ and scripts/, are relative to it.\n", dir)
	return err
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.TrimSpace(s[:n-3]) + "..."
}

func newInstallCmd(hm *hints.Manager) *cobra.Command {
	var scope string
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Install Pulumi's agent skills for AI coding agents",
		Long: "Install Pulumi's agent skills for AI coding agents.\n" +
			"\n" +
			"Without arguments, this installs Pulumi's default skills; name skills to install only those. " +
			"The skills go into .agents/skills, which most coding agents read, and into Claude Code's " +
			".claude/skills. Running it again updates the skills to the latest release. Skills that were " +
			"changed since they were installed, or that Pulumi didn't install, are left alone.\n" +
			"\n" +
			"With --scope global (the default), the skills are installed in your home directory, and for " +
			"Claude Code only if it is installed. With --scope project, they are installed into the current " +
			"Pulumi project, so they can be committed with it.\n" +
			"\n" +
			"Agents load skills when a session starts, so start a new agent session to use them.",
		Example: "  pulumi skill install\n" +
			"  pulumi skill install pulumi-overview pulumi-esc\n" +
			"  pulumi skill install --scope project",
		RunE: func(cmd *cobra.Command, args []string) error {
			hm.Suppress()
			return runInstall(cmd, args, scope)
		},
	}
	constrictor.AttachArguments(cmd, &constrictor.Arguments{
		Arguments: []constrictor.Argument{{Name: "skill"}},
		Variadic:  true,
	})
	cmd.Flags().StringVar(&scope, "scope", "global",
		"Where to install the skills: global (for your user) or project (in the current Pulumi project)")
	return cmd
}

func runInstall(cmd *cobra.Command, names []string, scope string) error {
	var targets []target
	switch scope {
	case "global":
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("finding your home directory: %w", err)
		}
		targets = []target{{dir: filepath.Join(home, ".agents", "skills"), label: "most coding agents"}}
		claudeDir := cmp.Or(os.Getenv("CLAUDE_CONFIG_DIR"), filepath.Join(home, ".claude"))
		if _, err := os.Stat(claudeDir); err == nil {
			targets = append(targets, target{dir: filepath.Join(claudeDir, "skills"), label: "Claude Code"})
		}
	case "project":
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		project, err := workspace.DetectProjectPathFrom(cwd)
		if err != nil || project == "" {
			return fmt.Errorf("no Pulumi project found in %s or its parents; run this inside a Pulumi project, "+
				"or use --scope global", cwd)
		}
		root := filepath.Dir(project)
		targets = []target{
			{dir: filepath.Join(root, ".agents", "skills"), label: "most coding agents"},
			{dir: filepath.Join(root, ".claude", "skills"), label: "Claude Code"},
		}
	default:
		return fmt.Errorf("invalid --scope %q: must be global or project", scope)
	}

	rel, err := fetchRelease(cmd.Context())
	if err != nil {
		return err
	}
	skills, err := rel.find(names)
	if err != nil {
		return err
	}
	hashes := make(map[string]string, len(skills))
	for _, s := range skills {
		if hashes[s.Name], err = hashDir(s.Dir); err != nil {
			return err
		}
	}

	out := cmd.ErrOrStderr()
	fmt.Fprintf(out, "Installing %d Pulumi agent skills from %s v%s.\n", len(skills), repository, rel.Version)
	for _, t := range targets {
		fmt.Fprintf(out, "%s (%s):\n", t.dir, t.label)
		installed, err := install(out, t.dir, rel, skills, hashes)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "  %d of %d installed\n", installed, len(skills))
	}
	fmt.Fprintln(out, "Agents load skills when a session starts, so start a new agent session to use them.")
	return nil
}
