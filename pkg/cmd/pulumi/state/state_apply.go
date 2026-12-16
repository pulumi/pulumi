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

package state

import (
	"context"
	"fmt"

	"github.com/pulumi/pulumi/pkg/v3/backend"
	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	backend_secrets "github.com/pulumi/pulumi/pkg/v3/backend/secrets"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	cmdStack "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/stack"
	"github.com/pulumi/pulumi/pkg/v3/secrets"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/urn"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/spf13/cobra"
)

func newStateApplyCommand() *cobra.Command {
	var yes bool
	stateApply := &stateMoveCmd{
		Colorizer: cmdutil.GetGlobalColorization(),
	}
	cmd := &cobra.Command{
		Use:   "apply",
		Short: "Apply staged state operations",
		Long: `Apply staged state operations

This command performs all state operations staged in the given file at once. Operations are
staged using the --stage flag of ` + "`pulumi state move`" + `, without modifying any stacks.

The file contains the arguments of each operation rather than the resulting state, so the
operations are performed against the current state of each stack. All operations are shown
and confirmed together, and each stack is only written once.
`,
		Example: "pulumi state move --source dev --dest prod --stage moves.yaml " +
			"'urn:pulumi:dev::demo::pkg:index:Type::res-a'\n" +
			"pulumi state apply moves.yaml",
		RunE: func(cmd *cobra.Command, args []string) error {
			stateApply.Yes = yes
			if stateApply.Stdout == nil {
				stateApply.Stdout = cmd.OutOrStdout()
			}
			return stateApply.runApply(
				cmd.Context(), cmdutil.Diag(), pkgWorkspace.Instance, cmdBackend.DefaultLoginManager, args[0])
		},
	}

	constrictor.AttachArguments(cmd, &constrictor.Arguments{
		Arguments: []constrictor.Argument{
			{Name: "file"},
		},
		Required: 1,
	})

	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Automatically approve and perform the operations")

	return cmd
}

func (cmd *stateMoveCmd) runApply(
	ctx context.Context, sink diag.Sink, ws pkgWorkspace.Context, lm cmdBackend.LoginManager, path string,
) error {
	staged, err := readStagedOperations(path)
	if err != nil {
		return err
	}
	if len(staged.Operations) == 0 {
		return fmt.Errorf("no operations staged in %s", path)
	}

	stacks := make(map[string]backend.Stack)
	secretsProviders := make(map[string]secrets.Provider)
	resolve := func(name string) (backend.Stack, secrets.Provider, error) {
		if s, ok := stacks[name]; ok {
			return s, secretsProviders[name], nil
		}
		s, err := cmdStack.RequireStack(ctx, sink, ws, lm, name, cmdStack.LoadOnly, display.Options{
			Color:         cmdutil.GetGlobalColorization(),
			IsInteractive: true,
		}, "")
		if err != nil {
			return nil, nil, err
		}
		sp := backend_secrets.NewNamedStackProvider(
			s.Ref().FullyQualifiedName().String(), lm.ClientSource().ClientForURL)
		stacks[name] = s
		secretsProviders[name] = sp
		return s, sp, nil
	}

	moves := make([]stackMove, 0, len(staged.Operations))
	for i, op := range staged.Operations {
		m := op.Move
		if m == nil {
			return fmt.Errorf("operation %d in %s is empty", i+1, path)
		}
		if m.Source == "" || m.Dest == "" {
			return fmt.Errorf("operation %d in %s: move must specify both source and dest", i+1, path)
		}
		if len(m.Resources) == 0 {
			return fmt.Errorf("operation %d in %s: move has no resources", i+1, path)
		}
		if m.IncludeParents && m.Parent != "" {
			return fmt.Errorf("operation %d in %s: move cannot set both includeParents and parent", i+1, path)
		}
		if m.Parent != "" && !urn.URN(m.Parent).IsValid() {
			return fmt.Errorf("operation %d in %s: move parent is not a valid URN: %q", i+1, path, m.Parent)
		}
		source, sourceSecrets, err := resolve(m.Source)
		if err != nil {
			return err
		}
		dest, destSecrets, err := resolve(m.Dest)
		if err != nil {
			return err
		}
		moves = append(moves, stackMove{
			Source:        source,
			Dest:          dest,
			SourceSecrets: sourceSecrets,
			DestSecrets:   destSecrets,
			Resources:     m.Resources,
			Options: moveOptions{
				IncludeParents: m.IncludeParents,
				Force:          m.Force,
				NewParent:      urn.URN(m.Parent),
				Excludes:       m.Exclude,
			},
		})
	}

	return cmd.ApplyMoves(ctx, moves)
}
