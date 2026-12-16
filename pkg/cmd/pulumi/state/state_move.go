// Copyright 2024, Pulumi Corporation.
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
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"

	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"

	mapset "github.com/deckarep/golang-set/v2"
	"github.com/pulumi/pulumi/pkg/v3/backend"
	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	backend_secrets "github.com/pulumi/pulumi/pkg/v3/backend/secrets"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	cmdStack "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/stack"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/ui"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/graph"
	"github.com/pulumi/pulumi/pkg/v3/resource/stack"
	"github.com/pulumi/pulumi/pkg/v3/secrets"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/urn"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

const providerPrefix = "pulumi:providers:"

type stateMoveCmd struct {
	Stdin          io.Reader
	Stdout         io.Writer
	Colorizer      colors.Colorization
	Yes            bool
	IncludeParents bool
	Force          bool
	// NewParent, when non-empty, is the URN of a resource already present in
	// the destination stack to use as the parent of any moved resources whose
	// source parent is not also being moved. If empty, such resources are
	// reparented to the destination's root stack (the historical behaviour).
	NewParent urn.URN
	Excludes  []string

	ws pkgWorkspace.Context
}

type moveOptions struct {
	IncludeParents bool
	Force          bool
	NewParent      urn.URN
	Excludes       []string
}

// stackMove is a single move of resources from one stack to another.
type stackMove struct {
	// Source is the stack to move resources from.
	Source backend.Stack
	// Dest is the stack to move resources to.
	Dest backend.Stack
	// SourceSecrets is the secrets provider used to load the source stack's snapshot.
	SourceSecrets secrets.Provider
	// DestSecrets is the secrets provider used to load the destination stack's snapshot.
	DestSecrets secrets.Provider
	// Resources are the URNs of the resources to move, which may contain wildcards.
	Resources []string
	// Options are the options for this move.
	Options moveOptions
}

// stagedOperations is the file format written by --stage and read by `pulumi state apply`.
type stagedOperations struct {
	// Operations are the staged operations, in the order they will be applied.
	Operations []stagedOperation `yaml:"operations"`
}

// stagedOperation is a single staged operation. Exactly one of its fields is set.
type stagedOperation struct {
	// Move is a staged `pulumi state move`.
	Move *stagedMove `yaml:"move,omitempty"`
}

// stagedMove holds the arguments of a staged `pulumi state move`.
type stagedMove struct {
	// Source is the fully qualified name of the stack to move resources from.
	Source string `yaml:"source"`
	// Dest is the fully qualified name of the stack to move resources to.
	Dest string `yaml:"dest"`
	// Resources are the URNs of the resources to move, which may contain wildcards.
	Resources []string `yaml:"resources"`
	// Exclude are the URNs of resources to leave in the source stack, which may contain wildcards.
	Exclude []string `yaml:"exclude,omitempty"`
	// IncludeParents moves the parents of the moved resources as well.
	IncludeParents bool `yaml:"includeParents,omitempty"`
	// Parent is the URN of a resource in the destination stack to parent moved resources under.
	Parent string `yaml:"parent,omitempty"`
	// Force uses existing providers in the destination stack, even if their inputs differ.
	Force bool `yaml:"force"`
}

func newStateMoveCommand() *cobra.Command {
	var sourceStackName string
	var destStackName string
	var yes bool
	var includeParents bool
	var newParent string
	var force bool
	var excludes []string
	var stageFile string
	stateMove := &stateMoveCmd{
		Colorizer: cmdutil.GetGlobalColorization(),
	}
	cmd := &cobra.Command{
		Use:     "move",
		Aliases: []string{"mv"},
		Short:   "Move resources from one stack to another",
		Long: `Move resources from one stack to another

This command can be used to move resources from one stack to another. This can be useful when
splitting a stack into multiple stacks or when merging multiple stacks into one.

URNs may contain wildcards (*, **), and --exclude can be used to leave matching
resources in the source stack.

Moves can be staged in a local file using --stage, without modifying any stacks. All staged
operations can then be performed at once using ` + "`pulumi state apply`" + `.
`,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			sink := cmdutil.Diag()
			ws := pkgWorkspace.Instance

			if sourceStackName == "" && destStackName == "" {
				return errors.New("at least one of --source or --dest must be provided")
			}
			sourceStack, err := cmdStack.RequireStack(
				ctx,
				sink,
				ws,
				cmdBackend.DefaultLoginManager,
				sourceStackName,
				cmdStack.LoadOnly,
				display.Options{
					Color:         cmdutil.GetGlobalColorization(),
					IsInteractive: true,
				},
				"",
			)
			if err != nil {
				return err
			}
			destStack, err := cmdStack.RequireStack(
				ctx,
				sink,
				ws,
				cmdBackend.DefaultLoginManager,
				destStackName,
				cmdStack.LoadOnly,
				display.Options{
					Color:         cmdutil.GetGlobalColorization(),
					IsInteractive: true,
				},
				"",
			)
			if err != nil {
				return err
			}

			stateMove.Yes = yes
			stateMove.IncludeParents = includeParents
			stateMove.Force = force
			stateMove.NewParent = urn.URN(newParent)
			stateMove.Excludes = excludes

			if includeParents && newParent != "" {
				return errors.New("--include-parents and --parent cannot be used together")
			}
			if newParent != "" && !urn.URN(newParent).IsValid() {
				return fmt.Errorf("--parent is not a valid URN: %q", newParent)
			}

			sourceSecretsProvider := backend_secrets.NewNamedStackProvider(
				sourceStack.Ref().FullyQualifiedName().String(), cmdBackend.DefaultLoginManager.ClientSource().ClientForURL)
			destSecretsProvider := backend_secrets.NewNamedStackProvider(
				destStack.Ref().FullyQualifiedName().String(), cmdBackend.DefaultLoginManager.ClientSource().ClientForURL)

			if stateMove.Stdout == nil {
				stateMove.Stdout = cmd.OutOrStdout()
			}
			if stageFile != "" {
				return stateMove.Stage(stageFile, sourceStack, destStack, args)
			}
			return stateMove.Run(ctx, sourceStack, destStack, args, sourceSecretsProvider, destSecretsProvider)
		},
	}

	constrictor.AttachArguments(cmd, &constrictor.Arguments{
		Arguments: []constrictor.Argument{
			{Name: "urn"},
		},
		Required: 1,
		Variadic: true,
	})

	cmd.Flags().StringVarP(&sourceStackName, "source", "", "", "The name of the stack to move resources from")
	cmd.Flags().StringVarP(&destStackName, "dest", "", "", "The name of the stack to move resources to")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Automatically approve and perform the move")
	cmd.Flags().BoolVarP(&includeParents, "include-parents", "", false,
		"Include all the parents of the moved resources as well")
	cmd.Flags().StringVarP(&newParent, "parent", "", "",
		"URN of a resource in the destination stack to parent moved resources under. "+
			"Mutually exclusive with --include-parents")
	cmd.Flags().BoolVar(&force, "force", false,
		"Use the existing provider in the destination stack for moved resources, "+
			"even if its inputs differ from the provider in the source stack")
	cmd.Flags().StringArrayVarP(&excludes, "exclude", "x", nil,
		"Specify a resource URN to leave in the source stack."+
			" Multiple resources can be specified using --exclude urn1 --exclude urn2."+
			" Wildcards (*, **) are also supported")
	cmd.Flags().StringVar(&stageFile, "stage", "",
		"Append the move to the given `file` instead of performing it. "+
			"Use 'pulumi state apply' to perform all staged operations")

	return cmd
}

func readStagedOperations(path string) (stagedOperations, error) {
	var staged stagedOperations
	contents, err := os.ReadFile(path)
	if err != nil {
		return staged, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(contents))
	decoder.KnownFields(true)
	if err := decoder.Decode(&staged); err != nil && !errors.Is(err, io.EOF) {
		return staged, fmt.Errorf("parsing staged operations in %s: %w", path, err)
	}
	return staged, nil
}

func (cmd *stateMoveCmd) Stage(path string, source backend.Stack, dest backend.Stack, args []string) error {
	staged, err := readStagedOperations(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	staged.Operations = append(staged.Operations, stagedOperation{Move: &stagedMove{
		Source:         source.Ref().FullyQualifiedName().String(),
		Dest:           dest.Ref().FullyQualifiedName().String(),
		Resources:      args,
		Exclude:        cmd.Excludes,
		IncludeParents: cmd.IncludeParents,
		Parent:         string(cmd.NewParent),
		Force:          cmd.Force,
	}})
	contents, err := yaml.Marshal(staged)
	if err != nil {
		return fmt.Errorf("marshaling staged operations: %w", err)
	}
	if err := os.WriteFile(path, contents, 0o600); err != nil {
		return fmt.Errorf("writing staged operations to %s: %w", path, err)
	}

	fmt.Fprintf(cmd.Stdout, "Staged moving the following resources from %s to %s in %s:\n\n",
		source.Ref().FullyQualifiedName(), dest.Ref().FullyQualifiedName(), path)
	for _, arg := range args {
		fmt.Fprintf(cmd.Stdout, "  - %s\n", arg)
	}
	if len(cmd.Excludes) > 0 {
		fmt.Fprintf(cmd.Stdout, "\nExcluding:\n\n")
		for _, exclude := range cmd.Excludes {
			fmt.Fprintf(cmd.Stdout, "  - %s\n", exclude)
		}
	}
	fmt.Fprintf(cmd.Stdout, "\nRun `pulumi state apply %s` to perform all staged operations\n", path)
	return nil
}

func (cmd *stateMoveCmd) Run(
	ctx context.Context, source backend.Stack, dest backend.Stack, args []string,
	sourceSecretsProvider secrets.Provider, destSecretsProvider secrets.Provider,
) error {
	return cmd.ApplyMoves(ctx, []stackMove{{
		Source:        source,
		Dest:          dest,
		SourceSecrets: sourceSecretsProvider,
		DestSecrets:   destSecretsProvider,
		Resources:     args,
		Options: moveOptions{
			IncludeParents: cmd.IncludeParents,
			Force:          cmd.Force,
			NewParent:      cmd.NewParent,
			Excludes:       cmd.Excludes,
		},
	}})
}

// moveStackState tracks a stack touched by one or more moves while they are applied.
type moveStackState struct {
	// name is the fully qualified name of the stack.
	name string
	// stack is the stack the snapshot is saved to.
	stack backend.Stack
	// snapshot is the stack's snapshot, modified in memory by each move.
	snapshot *deploy.Snapshot
	// original is the stack's deployment before any moves, used to restore it if saving fails.
	original *apitype.UntypedDeployment
	// receives is true if the stack is the destination of at least one move. Receiving stacks are
	// saved first, so that if a save fails, moved resources are still tracked in some stack.
	receives bool
}

func (cmd *stateMoveCmd) ApplyMoves(ctx context.Context, moves []stackMove) error {
	if cmd.Stdin == nil {
		cmd.Stdin = os.Stdin
	}
	if cmd.Stdout == nil {
		cmd.Stdout = io.Discard
	}
	if cmd.ws == nil {
		cmd.ws = pkgWorkspace.Instance
	}

	var stacks []*moveStackState
	stacksByName := make(map[string]*moveStackState)
	load := func(s backend.Stack, sp secrets.Provider, role string) (*moveStackState, error) {
		name := s.Ref().FullyQualifiedName().String()
		if st, ok := stacksByName[name]; ok {
			return st, nil
		}
		snap, err := s.Snapshot(ctx, sp)
		if err != nil {
			return nil, err
		}
		if err := snap.VerifyIntegrity(); err != nil {
			return nil, fmt.Errorf("failed to verify integrity of %s snapshot: %w", role, err)
		}
		original := snap
		if original == nil {
			original = &deploy.Snapshot{}
		}
		dep, err := stack.SerializeUntypedDeployment(ctx, original, nil /*opts*/)
		if err != nil {
			return nil, fmt.Errorf("serializing snapshot of %s: %w", name, err)
		}
		st := &moveStackState{name: name, stack: s, snapshot: snap, original: dep}
		stacks = append(stacks, st)
		stacksByName[name] = st
		return st, nil
	}

	for _, m := range moves {
		source, err := load(m.Source, m.SourceSecrets, "source")
		if err != nil {
			return err
		}
		if source.snapshot == nil {
			return errors.New("source stack has no resources")
		}
		dest, err := load(m.Dest, m.DestSecrets, "destination")
		if err != nil {
			return err
		}

		if dest.snapshot == nil {
			dest.snapshot = &deploy.Snapshot{}
		}
		if dest.snapshot.SecretsManager == nil {
			sm, err := cmd.createDestSecretsManager(ctx, m.Dest)
			if err != nil {
				return err
			}
			dest.snapshot.SecretsManager = sm
		}
		dest.receives = true

		_, err = cmd.planMove(m.Source, m.Dest, source.snapshot, dest.snapshot, m.Resources, m.Options)
		if err != nil {
			return err
		}
	}

	if !cmd.Yes {
		yes := "yes"
		no := "no"
		msg := "Do you want to perform this move?"
		if len(moves) > 1 {
			msg = "Do you want to perform these moves?"
		}
		options := []string{
			yes,
			no,
		}

		switch response := ui.PromptUser(msg, options, no, cmdutil.GetGlobalColorization()); response {
		case yes:
		// continue
		case no:
			fmt.Fprintln(cmd.Stdout, "Confirmation denied, not proceeding with the state move")
			return nil
		}
	}

	for _, st := range stacks {
		if err := st.snapshot.VerifyIntegrity(); err != nil {
			return fmt.Errorf(`failed to verify integrity of snapshot for %s: %w

This is a bug! We would appreciate a report: https://github.com/pulumi/pulumi/issues/`, st.name, err)
		}
	}

	// Stacks receiving resources are saved first, so that if saving a snapshot fails the
	// resources will always still be tracked.
	writeOrder := make([]*moveStackState, 0, len(stacks))
	for _, st := range stacks {
		if st.receives {
			writeOrder = append(writeOrder, st)
		}
	}
	for _, st := range stacks {
		if !st.receives {
			writeOrder = append(writeOrder, st)
		}
	}
	for i, st := range writeOrder {
		if err := cmdStack.SaveSnapshot(ctx, st.stack, st.snapshot, false); err != nil {
			return restoreAfterFailedSave(ctx, err, writeOrder[:i], st.name)
		}
	}

	for _, m := range moves {
		fmt.Fprintf(cmd.Stdout, cmd.Colorizer.Colorize(
			colors.SpecHeadline+"Successfully moved resources from %s to %s\n"+colors.Reset),
			m.Source.Ref().FullyQualifiedName(), m.Dest.Ref().FullyQualifiedName())
	}

	return nil
}

func restoreAfterFailedSave(
	ctx context.Context, saveErr error, written []*moveStackState, failed string,
) error {
	if len(written) == 0 {
		return fmt.Errorf(`failed to save snapshot for %s: %w

None of the resources have been moved, it is safe to try again`, failed, saveErr)
	}

	var unrestored []string
	for _, st := range written {
		if err := backend.ImportStackDeployment(ctx, st.stack, st.original); err != nil {
			unrestored = append(unrestored, st.name)
		}
	}
	if len(unrestored) == 0 {
		return fmt.Errorf(`failed to save snapshot for %s: %w

None of the resources have been moved.  Please fix the error and try again`, failed, saveErr)
	}

	return fmt.Errorf(`failed to save snapshot for %s: %w

The following stacks have already been updated and could not be restored to their original state: %s`,
		failed, saveErr, strings.Join(unrestored, ", "))
}

func (cmd *stateMoveCmd) createDestSecretsManager(ctx context.Context, dest backend.Stack) (secrets.Manager, error) {
	// If the destination stack has no secret manager, we
	// need to create one.  This only works if the user is
	// currently in the destination project directory.  If
	// we fail here this indicates that they are not, and
	// we return an projectError explaining that.
	//nolint:lll
	projectError := errors.New("destination stack has no secret manager. To move resources either initialize the stack with a secret manager, or run the pulumi state move command from the destination project directory")
	path, err := workspace.DetectProjectPath()
	if err != nil {
		return nil, projectError
	}
	if path == "" {
		return nil, projectError
	}
	project, err := workspace.LoadProject(path)
	if err != nil {
		return nil, projectError
	}
	if string(project.Name) != string(dest.Ref().FullyQualifiedName().Namespace().Name()) {
		return nil, projectError
	}

	// The user is in the right directory.  If we fail below we will return the error of that failure.
	err = cmdStack.CreateSecretsManagerForExistingStack(ctx, cmdutil.Diag(), cmd.ws, dest, "", false, true)
	if err != nil {
		return nil, err
	}
	ps, err := cmdStack.LoadProjectStack(ctx, cmdutil.Diag(), project, dest, "")
	if err != nil {
		return nil, err
	}

	return dest.DefaultSecretManager(ctx, ps)
}

func (cmd *stateMoveCmd) planMove(
	source backend.Stack, dest backend.Stack, sourceSnapshot *deploy.Snapshot, destSnapshot *deploy.Snapshot,
	args []string, opts moveOptions,
) (map[urn.URN]urn.URN, error) {
	resourcesToMove := make(map[string]*pkgresource.State)
	unmatchedArgs := mapset.NewSet(args...)
	rootStackURN := ""
	argTargets := make(map[string]deploy.UrnTargets, len(args))
	for _, arg := range args {
		argTargets[arg] = deploy.NewUrnTargets([]string{arg})
	}
	for _, res := range sourceSnapshot.Resources {
		matchedArgs := resourceMatches(res, argTargets)
		if len(matchedArgs) == 0 {
			continue
		}
		if strings.HasPrefix(string(res.Type), providerPrefix) {
			if slices.ContainsFunc(matchedArgs, func(arg string) bool { return !isURNGlob(arg) }) {
				//nolint:lll
				return nil, errors.New("cannot move providers. Only resources can be moved, and providers will be included automatically")
			}
			continue
		}
		if res.Type == resource.RootStackType && res.Parent == "" {
			rootStackURN = string(res.URN)
		}
		resourcesToMove[string(res.URN)] = res
		unmatchedArgs.RemoveAll(matchedArgs...)
	}

	for _, arg := range unmatchedArgs.ToSlice() {
		fmt.Fprintf(cmd.Stdout, cmd.Colorizer.Colorize(colors.SpecWarning+"warning:"+
			colors.Reset+" Resource %s not found in source stack\n"), arg)
	}

	if len(resourcesToMove) == 0 {
		return nil, fmt.Errorf("no resources found to move\n%s",
			listURNsHint(string(source.Ref().FullyQualifiedName())))
	}

	sourceDepGraph := graph.NewDependencyGraph(sourceSnapshot.Resources)

	if opts.IncludeParents {
		for _, res := range resourcesToMove {
			for _, parent := range sourceDepGraph.ParentsOf(res) {
				if (parent.Type == resource.RootStackType && parent.Parent == "") ||
					strings.HasPrefix(string(parent.Type), providerPrefix) {
					// We don't move the root stack or providers explicitly, the code below
					// will take care of dealing with that correctly.
					continue
				}
				resourcesToMove[string(parent.URN)] = parent
			}
		}
	}

	// include all children in the list of resources to move
	for _, res := range resourcesToMove {
		for _, dep := range sourceDepGraph.ChildrenOf(res) {
			if strings.HasPrefix(string(dep.Type), providerPrefix) {
				continue
			}
			resourcesToMove[string(dep.URN)] = dep
		}
	}

	// We don't want to include the root stack in the list of resources to move.  The root stack
	// either already exists in the destination stack or will be created when we move the resources.
	delete(resourcesToMove, rootStackURN)

	excludeTargets := deploy.NewUrnTargets(opts.Excludes)
	if excludeTargets.IsConstrained() {
		var excluded []*pkgresource.State
		for u, res := range resourcesToMove {
			if excludeTargets.Contains(res.URN) {
				delete(resourcesToMove, u)
				excluded = append(excluded, res)
			}
		}
		for _, res := range excluded {
			if _, ok := resourcesToMove[string(res.Parent)]; ok {
				return nil, fmt.Errorf("cannot exclude %s because its parent %s is being moved", res.URN, res.Parent)
			}
		}
		if len(resourcesToMove) == 0 {
			return nil, errors.New("no resources left to move after applying --exclude")
		}
	}

	providersToCopy := make(map[string]bool)
	for _, res := range resourcesToMove {
		providersToCopy[res.Provider] = true
	}

	// We want to move the resources in the order they appear in the source snapshot,
	// so that resources with relationships are in the right order.  Also check which
	// resources are remaining in the source stack, now that we know all resources
	// that are going to be moved.
	remainingResources := make(map[string]*pkgresource.State)
	var resourcesToMoveOrdered []*pkgresource.State
	// destOrder holds all the resources to move plus the providers to copy, in source order, so that
	// each provider comes after its parent and its dependencies in the destination.
	var destOrder []*pkgresource.State
	for _, res := range sourceSnapshot.Resources {
		if _, ok := resourcesToMove[string(res.URN)]; ok {
			resourcesToMoveOrdered = append(resourcesToMoveOrdered, res)
			destOrder = append(destOrder, res)
		} else {
			remainingResources[string(res.URN)] = res
			if providersToCopy[string(res.URN)+"::"+string(res.ID)] {
				destOrder = append(destOrder, res)
			}
		}
	}

	// run through the source snapshot, remove all the resources that
	// need to be removed, and break the dependencies that are no
	// longer valid.
	sourceRootStack, err := stack.GetRootStackResource(sourceSnapshot)
	if err != nil {
		return nil, err
	}
	var orphanedProviders []urn.URN
	var brokenSourceDependencies []brokenDependency
	i := 0
	for _, res := range sourceSnapshot.Resources {
		if _, ok := resourcesToMove[string(res.URN)]; ok {
			continue
		}
		// A provider stays in the source stack even when its parent is moved, so it needs a parent there.
		if _, ok := resourcesToMove[string(res.Parent)]; ok && strings.HasPrefix(string(res.Type), providerPrefix) {
			res = res.Copy()
			res.Parent = ""
			if sourceRootStack != nil {
				res.Parent = sourceRootStack.URN
			}
			orphanedProviders = append(orphanedProviders, res.URN)
		}

		sourceSnapshot.Resources[i] = res
		i++
		brokenSourceDependencies = append(brokenSourceDependencies, breakDependencies(res, resourcesToMove)...)
	}
	sourceSnapshot.Resources = sourceSnapshot.Resources[:i]

	// The URN encodes the parent, so rename the reparented providers and the references to them.
	for _, old := range orphanedProviders {
		newURN := urn.New(old.Stack(), old.Project(), "", old.Type(), old.Name())
		if err := stateReurnOperation(old, newURN, display.Options{}, sourceSnapshot); err != nil {
			return nil, fmt.Errorf("failed to rename provider %s remaining in the source stack: %w", old, err)
		}
	}

	// Create a root stack if there is none
	rootStack, err := stack.GetRootStackResource(destSnapshot)
	if err != nil {
		return nil, err
	}
	if rootStack == nil {
		projectName, ok := dest.Ref().Project()
		if !ok {
			return nil, errors.New("failed to get project name of source stack")
		}
		rootStack = stack.CreateRootStackResource(
			dest.Ref().Name().Q(), tokens.PackageName(projectName))
		destSnapshot.Resources = append([]*pkgresource.State{rootStack}, destSnapshot.Resources...)
	}

	destResMap := make(map[urn.URN]*pkgresource.State)
	for _, res := range destSnapshot.Resources {
		destResMap[res.URN] = res
	}

	// Resolve the parent to use for moved resources whose source parent is not
	// also being moved. Defaults to the destination's root stack; --parent lets
	// the user pick a specific resource in the destination.
	newParentURN := rootStack.URN
	if opts.NewParent != "" {
		newParentURN = opts.NewParent
		_, ok := destResMap[newParentURN]
		if !ok {
			return nil, fmt.Errorf("--parent %s not found in destination stack %s",
				newParentURN, dest.Ref().FullyQualifiedName())
		}
	}

	var brokenDestDependencies []brokenDependency
	var forcedProviders []string
	rewriteMap := make(map[string]string)
	copyProvider := func(res *pkgresource.State) error {
		// Providers stay in the source stack, so we need a copy of the provider to be able to
		// rewrite the URNs of the resource.
		originalProviderRef := fmt.Sprintf("%s::%s", res.URN, res.ID)
		r := res.Copy()
		// Copied providers must not depend on resources that remain in the source stack,
		// otherwise destination snapshot integrity verification fails.
		brokenDestDependencies = append(brokenDestDependencies, breakDependencies(r, remainingResources)...)
		if _, ok := resourcesToMove[string(r.Parent)]; !ok {
			r.Parent = rootStack.URN
		}
		err := rewriteURNs(r, dest, rewriteMap)
		if err != nil {
			return err
		}

		if destRes, ok := destResMap[r.URN]; ok {
			// If the provider ID matches, we can assume that the provider has previously been copied and we can just copy it.
			if destRes.ID == r.ID {
				rewriteMap[originalProviderRef] = fmt.Sprintf("%s::%s", destRes.URN, destRes.ID)
				return nil
			}
			// If all the inputs of the provider in the destination stack are the same as the provider in the source stack,
			// we can assume that the provider is equal for the purpose of resources depending on it.  We don't need to copy
			// it, but we need to set the provider for all resources to the provider in the destination stack.
			if destRes.Inputs.DeepEquals(r.Inputs) {
				rewriteMap[originalProviderRef] = fmt.Sprintf("%s::%s", destRes.URN, destRes.ID)
				return nil
			}
			var differingKeys string
			if keys := destRes.Inputs.Diff(r.Inputs).ChangedKeys(); len(keys) > 0 {
				names := make([]string, len(keys))
				for i, k := range keys {
					names[i] = string(k)
				}
				differingKeys = " (" + strings.Join(names, ", ") + ")"
			}
			if !opts.Force {
				return fmt.Errorf("provider %s already exists in destination stack with different inputs%s. "+
					"Use --force to use the destination stack's provider for the moved resources anyway",
					r.URN, differingKeys)
			}
			forcedProviders = append(forcedProviders, fmt.Sprintf("%s%s", r.URN, differingKeys))
			rewriteMap[originalProviderRef] = fmt.Sprintf("%s::%s", destRes.URN, destRes.ID)
			return nil
		}

		rewriteMap[originalProviderRef] = fmt.Sprintf("%s::%s", r.URN, r.ID)
		destSnapshot.Resources = append(destSnapshot.Resources, r)
		return nil
	}

	fmt.Fprintf(cmd.Stdout, cmd.Colorizer.Colorize(
		colors.SpecHeadline+"Planning to move the following resources from %s to %s:\n"+colors.Reset),
		source.Ref().FullyQualifiedName(), dest.Ref().FullyQualifiedName())

	fmt.Fprintf(cmd.Stdout, "\n")
	for _, res := range resourcesToMoveOrdered {
		fmt.Fprintf(cmd.Stdout, "  - %s\n", res.URN)
	}
	fmt.Fprintf(cmd.Stdout, "\n")

	moved := make(map[urn.URN]urn.URN, len(resourcesToMoveOrdered))
	for _, res := range destOrder {
		if _, ok := resourcesToMove[string(res.URN)]; !ok {
			if err := copyProvider(res); err != nil {
				return nil, err
			}
			continue
		}
		// We need the original resources URNs later in case of errors, so make a copy here before modifying them.
		r := res.Copy()
		if _, ok := resourcesToMove[string(r.Parent)]; !ok {
			r.Parent = newParentURN
		}

		brokenDestDependencies = append(brokenDestDependencies, breakDependencies(r, remainingResources)...)
		err = rewriteURNs(r, dest, rewriteMap)
		if err != nil {
			return nil, err
		}
		rewriteMap[string(res.URN)] = string(r.URN)
		moved[res.URN] = r.URN

		if _, ok := destResMap[r.URN]; ok {
			return nil, fmt.Errorf("resource %s already exists in destination stack", r.URN)
		}

		destSnapshot.Resources = append(destSnapshot.Resources, r)
	}

	if len(forcedProviders) > 0 {
		fmt.Fprint(cmd.Stdout, cmd.Colorizer.Colorize(
			colors.SpecWarning+"The following providers already exist in the destination stack with different inputs. "+
				"Moved resources will use the destination stack's provider:\n\n"+colors.Reset))
		for _, p := range forcedProviders {
			fmt.Fprintf(cmd.Stdout, "  - %s\n", p)
		}
		fmt.Fprintf(cmd.Stdout, "\n")
	}

	if len(brokenSourceDependencies) > 0 {
		fmt.Fprintf(cmd.Stdout, cmd.Colorizer.Colorize(
			colors.SpecWarning+"The following resources remaining in %s have dependencies on resources moved to %s:\n\n"+
				colors.Reset), source.Ref().FullyQualifiedName(), dest.Ref().FullyQualifiedName())
	}

	cmd.printBrokenDependencyRelationships(brokenSourceDependencies)

	if len(brokenDestDependencies) > 0 {
		if len(brokenSourceDependencies) > 0 {
			fmt.Fprintln(cmd.Stdout)
		}
		fmt.Fprintf(cmd.Stdout, cmd.Colorizer.Colorize(
			colors.SpecWarning+"The following resources being moved to %s have dependencies on resources in %s:\n\n"+
				colors.Reset), dest.Ref().FullyQualifiedName(), source.Ref().FullyQualifiedName())
	}

	cmd.printBrokenDependencyRelationships(brokenDestDependencies)

	if len(brokenSourceDependencies) > 0 || len(brokenDestDependencies) > 0 {
		fmt.Fprint(cmd.Stdout, cmd.Colorizer.Colorize(
			colors.SpecInfo+"\nIf you go ahead with moving these dependencies, it will be necessary to create the "+
				"appropriate inputs and outputs in the program for the stack the resources are moved to.\n\n"+
				colors.Reset))
	}

	// Carry extension blobs across the move so any moved resource's ExtensionRef
	// still resolves on the destination. Drop blobs the source no longer references.
	destExts, missing := deploy.MapExtensions(destSnapshot.Resources, destSnapshot.Extensions, sourceSnapshot)
	if len(missing) > 0 {
		return nil, fmt.Errorf("source snapshot is missing extension blob(s) %v referenced by moved resources", missing)
	}
	destSnapshot.Extensions = destExts
	sourceSnapshot.Extensions, _ = deploy.MapExtensions(sourceSnapshot.Resources, sourceSnapshot.Extensions, nil)

	return moved, nil
}

func resourceMatches(res *pkgresource.State, argTargets map[string]deploy.UrnTargets) []string {
	var matched []string
	for arg, targets := range argTargets {
		if targets.Contains(res.URN) {
			matched = append(matched, arg)
		}
	}
	return matched
}

func isURNGlob(arg string) bool {
	return strings.ContainsRune(arg, '*')
}

type dependencyType int

const (
	dependency dependencyType = iota
	propertyDependency
	deletedWith
	replaceWith
)

type brokenDependency struct {
	dependencyURN  urn.URN
	dependencyType dependencyType
	propdepKey     resource.PropertyKey
	resourceURN    urn.URN
}

func breakDependencies(res *pkgresource.State, resourcesToMove map[string]*pkgresource.State) []brokenDependency {
	var brokenDeps []brokenDependency

	var preservedDeps []urn.URN
	preservedPropDeps := map[resource.PropertyKey][]urn.URN{}
	preservedDeletedWith := urn.URN("")
	preservedReplaceWith := []urn.URN{}

	// Providers are always moved, so we don't need to break the dependency and can ignore them here.
	_, allDeps := res.GetAllDependencies()
	for _, dep := range allDeps {
		switch dep.Type {
		case pkgresource.ResourceParent:
			// Resources are reparented appropriately later on, so we ignore parent dependencies here.
			continue
		case pkgresource.ResourceDependency:
			if _, ok := resourcesToMove[string(dep.URN)]; ok {
				brokenDeps = append(brokenDeps, brokenDependency{
					dependencyURN:  dep.URN,
					dependencyType: dependency,
					resourceURN:    res.URN,
				})
			} else {
				preservedDeps = append(preservedDeps, dep.URN)
			}
		case pkgresource.ResourcePropertyDependency:
			if _, ok := resourcesToMove[string(dep.URN)]; ok {
				brokenDeps = append(brokenDeps, brokenDependency{
					dependencyURN:  dep.URN,
					dependencyType: propertyDependency,
					propdepKey:     dep.Key,
					resourceURN:    res.URN,
				})
			} else {
				preservedPropDeps[dep.Key] = append(preservedPropDeps[dep.Key], dep.URN)
			}
		case pkgresource.ResourceDeletedWith:
			if _, ok := resourcesToMove[string(dep.URN)]; ok {
				brokenDeps = append(brokenDeps, brokenDependency{
					dependencyURN:  dep.URN,
					dependencyType: deletedWith,
					resourceURN:    res.URN,
				})
			} else {
				preservedDeletedWith = dep.URN
			}
		case pkgresource.ResourceReplaceWith:
			if _, ok := resourcesToMove[string(dep.URN)]; ok {
				brokenDeps = append(brokenDeps, brokenDependency{
					dependencyURN:  dep.URN,
					dependencyType: replaceWith,
					resourceURN:    res.URN,
				})
			} else {
				preservedReplaceWith = append(preservedReplaceWith, dep.URN)
			}
		}
	}

	res.Dependencies = preservedDeps
	res.PropertyDependencies = preservedPropDeps
	res.DeletedWith = preservedDeletedWith
	res.ReplaceWith = preservedReplaceWith

	return brokenDeps
}

func renameStackAndProject(urn urn.URN, stack backend.Stack) (urn.URN, error) {
	newURN := urn.RenameStack(stack.Ref().Name())
	if project, ok := stack.Ref().Project(); ok {
		newURN = newURN.RenameProject(tokens.PackageName(project))
	} else {
		return "", errors.New("cannot get project name. " +
			"Please upgrade your project with `pulumi state upgrade` to solve this.")
	}
	return newURN, nil
}

func rewriteURNs(res *pkgresource.State, dest backend.Stack, rewriteMap map[string]string) error {
	var err error
	res.URN, err = renameStackAndProject(res.URN, dest)
	if err != nil {
		return err
	}

	provider, allDeps := res.GetAllDependencies()
	if provider != "" {
		if newProviderURN, ok := rewriteMap[provider]; ok {
			res.Provider = newProviderURN
		} else {
			providerURN, err := renameStackAndProject(urn.URN(provider), dest)
			if err != nil {
				return err
			}
			res.Provider = string(providerURN)
		}
	}

	var rewrittenDeps []urn.URN
	rewrittenPropDeps := map[resource.PropertyKey][]urn.URN{}

	for _, dep := range allDeps {
		var rewrittenURN resource.URN
		if newURN, ok := rewriteMap[string(dep.URN)]; ok {
			rewrittenURN = urn.URN(newURN)
		} else {
			var err error
			rewrittenURN, err = renameStackAndProject(dep.URN, dest)
			if err != nil {
				return err
			}
		}

		switch dep.Type {
		case pkgresource.ResourceParent:
			res.Parent = rewrittenURN
		case pkgresource.ResourceDependency:
			rewrittenDeps = append(rewrittenDeps, rewrittenURN)
		case pkgresource.ResourcePropertyDependency:
			rewrittenPropDeps[dep.Key] = append(rewrittenPropDeps[dep.Key], rewrittenURN)
		case pkgresource.ResourceDeletedWith:
			res.DeletedWith = rewrittenURN
		case pkgresource.ResourceReplaceWith:
			res.ReplaceWith = append(res.ReplaceWith, rewrittenURN)
		}
	}

	// Update the URN to point to our new parent.
	parentType := tokens.Type("")
	if res.Parent != "" {
		parentType = res.Parent.QualifiedType()
	}
	res.URN = urn.New(res.URN.Stack(), res.URN.Project(), parentType, res.URN.Type(), res.URN.Name())

	res.Dependencies = rewrittenDeps
	res.PropertyDependencies = rewrittenPropDeps

	return nil
}

func (cmd *stateMoveCmd) printBrokenDependencyRelationships(brokenDeps []brokenDependency) {
	for _, res := range brokenDeps {
		switch res.dependencyType {
		case dependency:
			fmt.Fprintf(cmd.Stdout, "  - %s has a dependency on %s\n", res.resourceURN, res.dependencyURN)
		case propertyDependency:
			fmt.Fprintf(cmd.Stdout, "  - %s (%s) has a property dependency on %s\n",
				res.resourceURN, res.propdepKey, res.dependencyURN)
		case deletedWith:
			fmt.Fprintf(cmd.Stdout, "  - %s is marked as deleted with %s\n", res.resourceURN, res.dependencyURN)
		case replaceWith:
			fmt.Fprintf(cmd.Stdout, "  - %s is marked as replace with %s\n", res.resourceURN, res.dependencyURN)
		}
	}
}
