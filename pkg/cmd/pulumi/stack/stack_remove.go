// Copyright 2016, Pulumi Corporation.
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

package stack

import (
	"errors"
	"fmt"
	"os"

	"github.com/pulumi/pulumi/pkg/v3/backend"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"

	"github.com/spf13/cobra"

	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	"github.com/pulumi/pulumi/pkg/v3/backend/state"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

func newStackRemoveCmd() *cobra.Command {
	var stack string
	var yes bool
	var force bool
	var preserveConfig bool
	var removeBackups bool
	cmd := &cobra.Command{
		Use:     "remove",
		Aliases: []string{"rm", "delete"},
		Short:   "Remove a stack and its configuration",
		Long: "Remove a stack and its configuration\n" +
			"\n" +
			"This command removes a stack and its configuration state.  Please refer to the\n" +
			"`pulumi destroy` command for removing resources, as this is a distinct operation.\n" +
			"\n" +
			"After this command completes, the stack will no longer be available for updates.",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			ws := pkgWorkspace.Instance
			yes = yes || env.SkipConfirmations.Value()
			// Use the stack provided or, if missing, default to the current one.
			if len(args) > 0 {
				if stack != "" {
					return errors.New("only one of --stack or argument stack name may be specified, not both")
				}
				stack = args[0]
			}

			opts := display.Options{
				Color: cmdutil.GetGlobalColorization(),
			}

			s, err := RequireStack(
				ctx,
				cmdutil.Diag(),
				ws,
				cmdBackend.DefaultLoginManager,
				stack,
				LoadOnly,
				opts,
				"",
			)
			if err != nil {
				return err
			}

			// Ensure the user really wants to do this.
			if err := ui.ConfirmDeletion(
				yes, cmdutil.Interactive(), removeStackPrompt(s), s.Ref().String(), cmd.OutOrStdout(), opts,
			); err != nil {
				return err
			}

			hasResources, err := backend.RemoveStack(ctx, s, force, removeBackups)
			if err != nil {
				if hasResources {
					stackName := s.Ref().FullyQualifiedName()
					removeCommand := fmt.Sprintf("pulumi stack rm --stack %s", stackName)
					if preserveConfig {
						removeCommand += " --preserve-config"
					}
					if removeBackups {
						removeCommand += " --remove-backups"
					}
					return fmt.Errorf(
						"'%s' still has resources; removal rejected. Possible actions:\n"+
							"- Make sure that '%[1]s' is the stack that you want to destroy\n"+
							"- Run `pulumi destroy --stack %[2]s` to delete the resources, then run `%[3]s`\n"+
							"- Run `%[3]s --force` to override this error", s.Ref(), stackName, removeCommand)
				}
				return err
			}

			proj, stackFile, inProject := stackFileInCurrentProject(s)
			if !preserveConfig && inProject {
				// Blow away stack specific settings if they exist. If we get an ENOENT error, ignore it.
				if err = os.Remove(stackFile); err != nil && !os.IsNotExist(err) {
					return err
				}
			}

			msg := fmt.Sprintf("%sStack '%s' has been removed!%s%s",
				colors.SpecAttention, s.Ref(), colors.Reset, ManagedEnvironmentDeletionNotice(s))
			if preserveConfig && inProject && managedEnvironmentName(s) != "" &&
				holdsManagedDefinition(proj, stackFile) {
				msg += fmt.Sprintf(" %s still holds the environment's definition.", stackFile)
			}
			fmt.Fprintln(cmd.OutOrStdout(), opts.Color.Colorize(msg))

			contract.IgnoreError(state.SetCurrentStack(ws, state.BackendURLKey(s.Backend()), ""))
			return nil
		},
	}

	constrictor.AttachArguments(cmd, &constrictor.Arguments{
		Arguments: []constrictor.Argument{
			{Name: "stack-name"},
		},
		Required: 0,
	})

	cmd.PersistentFlags().BoolVarP(
		&force, "force", "f", false,
		"Forces deletion of the stack, leaving behind any resources managed by the stack")
	cmd.PersistentFlags().BoolVarP(
		&yes, "yes", "y", false,
		"Skip confirmation prompts, and proceed with removal anyway")
	cmd.PersistentFlags().StringVarP(
		&stack, "stack", "s", "",
		"The name of the stack to operate on. Defaults to the current stack")
	cmd.PersistentFlags().BoolVar(
		&preserveConfig, "preserve-config", false,
		"Do not delete the corresponding Pulumi.<stack-name>.yaml configuration file for the stack")
	cmd.PersistentFlags().BoolVar(
		&removeBackups, "remove-backups", false,
		"Additionally remove backups of the stack, if using the DIY backend")

	return cmd
}

func stackFileInCurrentProject(s backend.Stack) (*workspace.Project, string, bool) {
	proj, path, err := workspace.DetectProjectStackPath(s.Ref().Name().Q())
	if err != nil {
		return nil, "", false
	}
	// Users can run `rm --stack <name>` from a different project's directory.
	if stackProject, has := s.Ref().Project(); !has || stackProject != tokens.Name(proj.Name) {
		return nil, "", false
	}
	return proj, path, true
}

func holdsManagedDefinition(proj *workspace.Project, stackFile string) bool {
	ps, err := workspace.LoadProjectStack(cmdutil.Diag(), proj, stackFile)
	if err != nil {
		return false
	}
	_, err = ps.Environment.DefinitionNode()
	return err == nil
}

func removeStackPrompt(s backend.Stack) string {
	if managedEnv := managedEnvironmentName(s); managedEnv != "" {
		return fmt.Sprintf("This will permanently remove the '%s' stack and its ESC environment '%s'!",
			s.Ref(), managedEnv)
	}
	return fmt.Sprintf("This will permanently remove the '%s' stack!", s.Ref())
}

// ManagedEnvironmentDeletionNotice returns a sentence, with a leading space, naming the ESC environment that Pulumi
// Cloud deletes along with s, or "" when s has no managed environment.
func ManagedEnvironmentDeletionNotice(s backend.Stack) string {
	managedEnv := managedEnvironmentName(s)
	if managedEnv == "" {
		return ""
	}
	return fmt.Sprintf(" Pulumi Cloud deletes the stack's ESC environment '%s'.", managedEnv)
}

// ManagedEnvironmentRemovalWarning returns what `destroy --remove` warns before it starts, or "" for an unmanaged
// stack. An exclude that matches nothing keeps no resources, so whether excludes stop the removal is only known after
// the destroy.
func ManagedEnvironmentRemovalWarning(s backend.Stack, hasExcludes bool) string {
	managedEnv := managedEnvironmentName(s)
	if managedEnv == "" {
		return ""
	}
	if hasExcludes {
		return fmt.Sprintf("--remove removes this stack, and Pulumi Cloud deletes its ESC environment '%s', "+
			"if the destroy leaves no resources.", managedEnv)
	}
	return "--remove removes this stack after the destroy." + ManagedEnvironmentDeletionNotice(s)
}

func managedEnvironmentName(s backend.Stack) string {
	managedEnv := s.ConfigLocation().ManagedEnvironment
	orgNamer, ok := s.(interface{ OrgName() string })
	if managedEnv == "" || !ok {
		return ""
	}
	return orgNamer.OrgName() + "/" + managedEnv
}
