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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
)

// NewSkillCmd creates the `pulumi skill` command group.
func NewSkillCmd() *cobra.Command {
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

	cmd.AddCommand(newListCmd())
	cmd.AddCommand(newGetCmd())
	return cmd
}

func newListCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "list",
		Short:   "List the agent skills Pulumi offers",
		Long:    "List the agent skills Pulumi offers, from the latest release of https://github.com/" + repository + ".",
		Example: "  pulumi skill list\n  pulumi skill list --output json",
		RunE: func(cmd *cobra.Command, args []string) error {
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
}

func printListJSON(w io.Writer, rel release) error {
	listed := struct {
		// Version is the tag of the pulumi/agent-skills release the skills come from.
		Version string `json:"version"`
		// Skills holds the release's skills.
		Skills []listedSkill `json:"skills"`
	}{Version: rel.Version.String(), Skills: []listedSkill{}}
	for _, s := range rel.Skills {
		listed.Skills = append(listed.Skills, listedSkill{Name: s.Name, Group: s.Group, Description: s.Description})
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(listed)
}

func printList(w io.Writer, rel release, truncateDescriptions bool) error {
	table := cmdutil.Table{Headers: []string{"NAME", "GROUP", "DESCRIPTION"}}
	for _, s := range rel.Skills {
		description := s.Description
		if truncateDescriptions {
			description = truncate(description, 100)
		}
		table.Rows = append(table.Rows, cmdutil.TableRow{Columns: []string{s.Name, s.Group, description}})
	}
	if err := cmdutil.FprintTable(w, table); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "\nSkills from %s v%s. Print one with `pulumi skill get <name>`.\n", repository, rel.Version)
	return err
}

func newGetCmd() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "get",
		Short: "Print an agent skill",
		Long: "Print an agent skill.\n" +
			"\n" +
			"Prints the skill's SKILL.md, so a coding agent can use the skill without installing it. " +
			"Skills can link to other files, such as references/cli-contract.md; print those with --file.",
		Example: "  pulumi skill get pulumi-overview\n" +
			"  pulumi skill get pulumi-create-agent --file references/cli-contract.md",
		RunE: func(cmd *cobra.Command, args []string) error {
			rel, err := fetchRelease(cmd.Context())
			if err != nil {
				return err
			}
			return printSkill(cmd.OutOrStdout(), cmd.ErrOrStderr(), rel, args[0], file)
		},
	}
	constrictor.AttachArguments(cmd, &constrictor.Arguments{
		Arguments: []constrictor.Argument{{Name: "skill"}},
		Required:  1,
	})
	cmd.Flags().StringVar(&file, "file", "SKILL.md", "The file in the skill to print, relative to the skill's directory")
	return cmd
}

func printSkill(stdout, stderr io.Writer, rel release, name, file string) error {
	i := slices.IndexFunc(rel.Skills, func(s skill) bool { return s.Name == name })
	if i < 0 {
		return fmt.Errorf("unknown skill %q; run `pulumi skill list` to see the available skills", name)
	}
	root, err := os.OpenRoot(rel.Skills[i].Dir)
	if err != nil {
		return err
	}
	defer contract.IgnoreClose(root)

	var files []string
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		return err
	}

	data, err := root.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("skill %s has no file %q; its files are: %s", name, file, strings.Join(files, ", "))
	} else if err != nil {
		return err
	}
	if _, err := stdout.Write(data); err != nil {
		return err
	}

	others := slices.DeleteFunc(files, func(f string) bool { return f == "SKILL.md" })
	if path.Clean(file) != "SKILL.md" || len(others) == 0 {
		return nil
	}
	_, err = fmt.Fprintf(stderr, "\nThe %s skill has these other files; print one with "+
		"`pulumi skill get %s --file <file>`:\n  %s\n", name, name, strings.Join(others, "\n  "))
	return err
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.TrimSpace(s[:n-3]) + "..."
}
