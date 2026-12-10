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

package operations

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"

	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"

	mapset "github.com/deckarep/golang-set/v2"

	"github.com/spf13/cobra"

	"github.com/pulumi/pulumi/pkg/v3/backend"
	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
	"github.com/pulumi/pulumi/pkg/v3/backend/display"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/config"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/deployment"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/hints"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/metadata"
	cmdStack "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/stack"
	"github.com/pulumi/pulumi/pkg/v3/engine"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/graph"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/version"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

func NewDestroyCmd(hm *hints.Manager) *cobra.Command {
	var runProgram bool
	var skipConfigValidation bool
	var debug bool
	var remove bool
	var stackName string

	var message string
	var coherenceWindow string
	var execKind string
	var execAgent string
	var configArray []string
	var configFile string
	var envOverrides []string
	var path bool
	var client string

	// Flags for remote operations.
	remoteArgs := deployment.RemoteArgs{}

	// Flags for engine.UpdateOptions.
	var jsonDisplay bool
	var output string
	var diffDisplay bool
	var eventLogPath string
	var parallel int32
	var previewOnly bool
	var refresh string
	var showConfig bool
	var showReplacementSteps bool
	var showSames bool
	var showURNs bool
	var skipPreview bool
	var showFullOutput bool
	var suppressOutputs bool
	var suppressProgress bool
	var suppressPermalink string
	var yes bool
	var targets *[]string
	var excludes *[]string
	var targetDependents bool
	var excludeDependents bool
	var excludeProtected bool
	var ignoreProtect bool
	var continueOnError bool
	var skipPluginPreInstall bool

	// Flags for Neo.
	var neoEnabled bool

	cmd := &cobra.Command{
		Use:        "destroy",
		Aliases:    []string{"down", "dn"},
		SuggestFor: []string{"delete", "kill", "remove", "rm", "stop"},
		Short:      "Destroy all existing resources in the stack",
		Long: "Destroy all existing resources in the stack, but not the stack itself\n" +
			"\n" +
			"Deletes all the resources in the selected stack.  The current state is\n" +
			"loaded from the associated state file in the workspace.  After running to completion,\n" +
			"all of this stack's resources and associated state are deleted.\n" +
			"\n" +
			"The stack itself is not deleted. Use `pulumi stack rm` or the \n" +
			"`--remove` flag to delete the stack and its config file.\n" +
			"\n" +
			"Warning: this command is generally irreversible and should be used with great care.",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			// Destroy is always permitted to fall back to looking for secrets providers in state, since we explicitly
			// want to support use cases where a user is trying to destroy a stack they no longer have configuration for.
			ssml := cmdStack.SecretsManagerLoader{FallbackToState: true}

			ws := pkgWorkspace.Instance

			// Remote implies we're skipping previews.
			if remoteArgs.Remote {
				skipPreview = true
			}

			yes = yes || skipPreview || env.SkipConfirmations.Value()
			interactive := cmdutil.Interactive()
			if !interactive && !yes && !previewOnly {
				return backenderr.NoConfirmationInNonInteractiveError{}
			}

			// Validate --output up front. We keep the existing --json flag (which
			// emits a JSONL stream of engine events) backwards compatible, and
			// only emit the structured operation summary when --output=json.
			switch output {
			case "default", "json":
				// No-op.
			default:
				return fmt.Errorf("invalid --output value %q (expected %q or %q)", output, "default", "json")
			}

			opts, err := updateFlagsToOptions(interactive, skipPreview, yes, previewOnly)
			if err != nil {
				return err
			}

			displayType := display.DisplayProgress
			if diffDisplay {
				displayType = display.DisplayDiff
			}

			opts.Display = display.Options{
				Color:                cmdutil.GetGlobalColorization(),
				ShowConfig:           showConfig,
				ShowReplacementSteps: showReplacementSteps,
				ShowSameResources:    showSames,
				ShowURNs:             showURNs,
				SuppressOutputs:      suppressOutputs,
				SuppressProgress:     suppressProgress,
				TruncateOutput:       !showFullOutput,
				IsInteractive:        interactive,
				Type:                 displayType,
				EventLogPath:         eventLogPath,
				Debug:                debug,
				JSONDisplay:          jsonDisplay,
				SummaryJSON:          output == "json",
			}

			// we only suppress permalinks if the user passes true. the default is an empty string
			// which we pass as 'false'
			if suppressPermalink == "true" {
				opts.Display.SuppressPermalink = true
			} else {
				opts.Display.SuppressPermalink = false
			}

			if remoteArgs.Remote {
				err = deployment.ValidateUnsupportedRemoteFlags(false, nil, false, client, jsonDisplay, nil,
					nil, refresh, showConfig, false, false, showReplacementSteps, showSames, false,
					suppressOutputs, "default", targets, nil, nil, nil,
					targetDependents, "", configFile, runProgram, coherenceWindow)
				if err != nil {
					return err
				}

				var url string
				if len(args) > 0 {
					url = args[0]
				}

				if errResult := deployment.ValidateRemoteDeploymentFlags(url, remoteArgs); errResult != nil {
					return errResult
				}

				return deployment.RunDeployment(ctx, ws, cmd, opts.Display, apitype.Destroy, stackName, url, remoteArgs)
			}

			isDIYBackend, err := cmdBackend.IsDIYBackend(ctx, cmdBackend.DefaultLoginManager, ws, opts.Display)
			if err != nil {
				return err
			}

			// by default, we are going to suppress the permalink when using DIY backends
			// this can be re-enabled by explicitly passing "false" to the `suppress-permalink` flag
			if suppressPermalink != "false" && isDIYBackend {
				opts.Display.SuppressPermalink = true
			}

			configureNeoOptions(neoEnabled, cmd, &opts.Display, isDIYBackend)

			s, err := cmdStack.RequireStack(
				ctx,
				cmdutil.Diag(),
				ws,
				cmdBackend.DefaultLoginManager,
				stackName,
				cmdStack.LoadOnly,
				opts.Display,
				configFile,
			)
			if err != nil {
				return err
			}
			if err := cmdStack.RejectConfigFlagsOnManagedStack(s, configArray, configFile); err != nil {
				return err
			}

			if err := parseAndSaveConfigArray(ctx, cmdutil.Diag(), ws, s, configArray, path, configFile); err != nil {
				return err
			}

			proj, root, err := readProjectForUpdate(ws, client)
			if err != nil && errors.Is(err, workspace.ErrProjectNotFound) {
				slog.WarnContext(ctx, "failed to find current Pulumi project, continuing with an empty project "+
					"using stack from backend", "stack", s.Ref().Name(), "backend", s.Backend().Name())
				projectName, has := s.Ref().Project()
				if !has {
					// If the stack doesn't have a project name (legacy diy) then leave this blank, as
					// we used to.
					projectName = ""
				}
				proj = &workspace.Project{
					Name: tokens.PackageName(projectName),
				}
				root = ""
			} else if err != nil {
				return err
			}

			if err := plugin.ValidatePulumiVersionRange(proj.RequiredPulumiVersion, version.Version); err != nil {
				return err
			}

			getConfig := config.GetStackConfiguration
			if stackName != "" {
				// `pulumi destroy --stack <stack>` can be run outside of the project directory.
				// The config may be missing, fallback on the latest configuration in the backend.
				getConfig = config.GetStackConfigurationOrLatest
			}
			cfg, sm, err := getConfig(ctx, cmdutil.Diag(), ssml, s, proj, configFile, envOverrides)
			if err != nil {
				return fmt.Errorf("getting stack configuration: %w", err)
			}

			m, err := metadata.GetUpdateMetadata(message, root, execKind, execAgent, false, cfg, cmd.Flags())
			if err != nil {
				return fmt.Errorf("gathering environment metadata: %w", err)
			}
			cmdutil.SetStringSpanAttributes(ctx, m.Environment)

			decrypter := sm.Decrypter()
			encrypter := sm.Encrypter()

			stackName := s.Ref().Name().String()
			// Skip config validation when the program is not being run (the default for destroy),
			// or when explicitly requested via --skip-config-validation. This allows stacks with
			// missing or invalid config to be destroyed in scenarios such as ephemeral PR environments
			// where config may diverge between branches.
			if runProgram && !skipConfigValidation {
				// Running the program: validate the stack config (and apply project defaults).
				configError := pkgWorkspace.ValidateStackConfigAndApplyProjectConfig(
					ctx,
					stackName,
					proj,
					cfg.Environment,
					cfg.Config,
					encrypter,
					decrypter)
				if configError != nil {
					return fmt.Errorf("validating stack config: %w", configError)
				}
			} else {
				// The program isn't run, or validation was explicitly skipped: still apply
				// project config defaults onto the stack config, but skip validation.
				if configError := pkgWorkspace.ApplyProjectConfig(
					ctx, stackName, proj, cfg.Environment, cfg.Config, encrypter, decrypter); configError != nil {
					return fmt.Errorf("applying stack config: %w", configError)
				}
			}

			refreshOption, err := GetRefreshOption(proj, refresh)
			if err != nil {
				return err
			}

			if len(*targets) > 0 && excludeProtected {
				return errors.New("you cannot specify --target and --exclude-protected")
			}

			targetUrns := *targets
			excludeUrns := *excludes
			protectedCount := 0
			if excludeProtected {
				snapshot, err := s.Snapshot(ctx, cmdBackend.SecretsProvider(cmdBackend.DefaultLoginManager))
				if err != nil {
					return err
				} else if snapshot == nil {
					return backenderr.StackStateNotFoundError{StackName: s.Ref().Name().String()}
				}

				protected, err := getProtectedExcludes(snapshot.Resources)
				protectedCount = len(protected)
				excludeUrns = append(excludeUrns, protected...)

				if err != nil {
					return err
				} else if protectedCount == len(snapshot.Resources) {
					if !jsonDisplay && output != "json" {
						fmt.Fprintf(cmd.OutOrStdout(),
							"There were no unprotected resources to destroy. There are still %d"+
								" protected resources associated with this stack.\n", protectedCount)
					}
					// We need to return now. Otherwise the update will conclude we tried to destroy
					// everything and error for trying to destroy a protected resource. _Unless_ there are no
					// resources in which case we can do a no-op destroy and remove the stack (if requested).
					if protectedCount != 0 {
						return nil
					}
				}
			}

			cloudCredentialEnv, err := cmdBackend.PluginCloudCredentialEnv(ctx, ws, cmdBackend.DefaultLoginManager, proj)
			if err != nil {
				return err
			}
			opts.Engine = engine.UpdateOptions{
				CloudCredentialEnv:        cloudCredentialEnv,
				HintRecorder:              hm.RecordProviderHint,
				ParallelDiff:              env.ParallelDiff.Value(),
				Parallel:                  parallel,
				Debug:                     debug,
				Refresh:                   refreshOption,
				Targets:                   deploy.NewUrnTargets(targetUrns),
				Excludes:                  deploy.NewUrnTargets(excludeUrns),
				TargetDependents:          targetDependents,
				ExcludeDependents:         excludeDependents,
				UseLegacyDiff:             env.EnableLegacyDiff.Value(),
				UseLegacyRefreshDiff:      env.EnableLegacyRefreshDiff.Value(),
				DisableProviderPreview:    env.DisableProviderPreview.Value(),
				DisableResourceReferences: env.DisableResourceReferences.Value(),
				DisableOutputValues:       env.DisableOutputValues.Value(),
				Experimental:              env.Experimental.Value(),
				ContinueOnError:           continueOnError,
				IgnoreProtect:             ignoreProtect,
				DestroyProgram:            runProgram,
				SkipPluginPreInstall:      skipPluginPreInstall,
			}

			if remove && len(targetUrns) == 0 && protectedCount == 0 {
				if warning := cmdStack.ManagedEnvironmentRemovalWarning(s, len(excludeUrns) > 0); warning != "" {
					cmdutil.Diag().Warningf(diag.RawMessage("", warning))
				}
			}

			_, destroyErr := backend.DestroyStack(ctx, s, backend.UpdateOperation{
				Proj:               proj,
				Root:               root,
				M:                  m,
				Opts:               opts,
				StackConfiguration: cfg,
				SecretsManager:     sm,
				SecretsProvider:    cmdBackend.SecretsProvider(cmdBackend.DefaultLoginManager),
				Scopes:             backend.CancellationScopes,
				CoherenceWindow:    coherenceWindow,
			})

			out := cmd.OutOrStdout()
			if destroyErr == nil && protectedCount > 0 && !jsonDisplay && output != "json" {
				fmt.Fprintf(out, "All unprotected resources were destroyed. There are still %d protected resources"+
					" associated with this stack.\n", protectedCount)
			} else if destroyErr == nil && len(*targets) == 0 {
				if !jsonDisplay && output != "json" && !remove && !previewOnly {
					fmt.Fprintf(out, "The resources in the stack have been deleted, but the history and configuration "+
						"associated with the stack are still maintained. \nIf you want to remove the stack "+
						"completely, run `%s`.\n", stackRemoveHint(s.Ref().String(), rootCwdFlag(cmd)))
				} else if remove {
					_, err = backend.RemoveStack(ctx, s, false /*force*/, false /*removeBackups*/)
					if err != nil {
						return err
					}
					// Remove also the stack config file.
					if _, path, detectErr := workspace.DetectProjectStackPath(s.Ref().Name().Q()); detectErr == nil {
						if detectErr = os.Remove(path); detectErr != nil && !os.IsNotExist(detectErr) {
							return detectErr
						} else if !jsonDisplay && output != "json" {
							fmt.Fprintf(out, "The resources in the stack have been deleted, and the history and "+
								"configuration removed.%s\n", cmdStack.ManagedEnvironmentDeletionNotice(s))
						}
					}
				}
			} else if destroyErr == context.Canceled {
				return backenderr.CancelledError{Operation: "destroy"}
			}
			return destroyErr
		},
	}

	if deployment.RemoteSupported() {
		constrictor.AttachArguments(cmd, &constrictor.Arguments{
			Arguments: []constrictor.Argument{{Name: "url"}},
			Required:  0,
		})
	} else {
		constrictor.AttachArguments(cmd, constrictor.NoArgs)
	}

	cmd.PersistentFlags().BoolVar(
		&runProgram, "run-program", env.RunProgram.Value(),
		"Run the program to determine up-to-date state for providers to destroy resources")
	cmd.PersistentFlags().BoolVar(
		&skipConfigValidation, "skip-config-validation", false,
		"Skip validation of stack config values against the project config schema. "+
			"Config validation is skipped automatically when --run-program is not set.")

	cmd.PersistentFlags().BoolVarP(
		&debug, "debug", "d", false,
		"Print detailed debugging output during resource operations")
	cmd.PersistentFlags().BoolVar(
		&remove, "remove", false,
		"Remove the stack and its config file after all resources in the stack have been deleted")
	cmd.PersistentFlags().StringVarP(
		&stackName, "stack", "s", "",
		"The name of the stack to operate on. Defaults to the current stack")
	cmd.PersistentFlags().StringVar(
		&configFile, "config-file", "",
		"Use the configuration values in the specified file rather than detecting the file name")
	config.OverrideEnvFlag(cmd, &envOverrides)
	cmd.PersistentFlags().StringArrayVarP(
		&configArray, "config", "c", []string{},
		"Config to use during the destroy and save to the stack config file")
	cmd.PersistentFlags().BoolVar(
		&path, "config-path", false,
		"Config keys contain a path to a property in a map or list to set")
	cmd.PersistentFlags().StringVarP(
		&message, "message", "m", "",
		"Optional message to associate with the destroy operation")

	targets = cmd.PersistentFlags().StringArrayP(
		"target", "t", []string{},
		"Specify a single resource URN to destroy. All resources necessary to destroy this target will also be destroyed."+
			" Multiple resources can be specified using: --target urn1 --target urn2."+
			" Wildcards (*, **) are also supported")
	excludes = cmd.PersistentFlags().StringArrayP(
		"exclude", "x", []string{},
		"Specify a resource URN to ignore. These resources will not be updated."+
			" Multiple resources can be specified using --exclude urn1 --exclude urn2."+
			" Wildcards (*, **) are also supported")
	cmd.PersistentFlags().BoolVar(
		&targetDependents, "target-dependents", false,
		"Allows destroying of dependent targets discovered but not specified in --target list")
	cmd.PersistentFlags().BoolVar(&excludeProtected, "exclude-protected", false, "Do not destroy protected resources."+
		" Destroy all other resources.")
	cmd.PersistentFlags().BoolVar(
		&ignoreProtect, "ignore-protect", false,
		"Ignore the protect resource option for this operation, allowing protected resources to be "+
			"destroyed. Use with caution: deleted resources cannot be recovered")
	cmd.MarkFlagsMutuallyExclusive("exclude-protected", "ignore-protect")

	// Currently, we can't mix `--target` and `--exclude`.
	cmd.MarkFlagsMutuallyExclusive("target", "exclude")

	// Flags for engine.UpdateOptions.
	cmd.PersistentFlags().BoolVar(
		&diffDisplay, "diff", false,
		"Display operation as a rich diff showing the overall change")
	cmd.Flags().BoolVarP(
		&jsonDisplay, "json", "j", false,
		"Serialize the destroy diffs, operations, and overall output as JSON")
	cmd.Flags().StringVar(
		&output, "output", "default",
		"Output format. Supported values are: default, json")
	// Hidden until --output is wired up across all operations (preview, refresh, ...).
	_ = cmd.Flags().MarkHidden("output")
	cmd.MarkFlagsMutuallyExclusive("json", "output")
	cmd.PersistentFlags().Int32VarP(
		&parallel, "parallel", "p", defaultParallel(),
		"Allow P resource operations to run in parallel at once (1 for no parallelism).")
	cmd.PersistentFlags().BoolVar(
		&previewOnly, "preview-only", false,
		"Only show a preview of the destroy, but don't perform the destroy itself")
	cmd.PersistentFlags().StringVarP(
		&refresh, "refresh", "r", "",
		"Refresh the state of the stack's resources before this update")
	cmd.PersistentFlags().Lookup("refresh").NoOptDefVal = "true"
	cmd.PersistentFlags().BoolVar(
		&showConfig, "show-config", false,
		"Show configuration keys and variables")
	cmd.PersistentFlags().BoolVar(
		&showReplacementSteps, "show-replacement-steps", false,
		"Show detailed resource replacement creates and deletes instead of a single step")
	cmd.PersistentFlags().BoolVar(
		&showSames, "show-sames", false,
		"Show resources that don't need to be updated because they haven't changed, alongside those that do")
	cmd.PersistentFlags().BoolVar(
		&showURNs, "urns", false,
		"Display full URNs instead of short resource names")
	cmd.PersistentFlags().BoolVarP(
		&skipPreview, "skip-preview", "f", false,
		"Do not calculate a preview before performing the destroy")
	cmd.PersistentFlags().BoolVar(
		&suppressOutputs, "suppress-outputs", false,
		"Suppress display of stack outputs (in case they contain sensitive values)")
	cmd.PersistentFlags().BoolVar(
		&showFullOutput, "show-full-output", false,
		"Display full length of inputs & outputs")
	cmd.PersistentFlags().BoolVar(
		&suppressProgress, "suppress-progress", false,
		"Suppress display of periodic progress dots")
	cmd.PersistentFlags().StringVar(
		&suppressPermalink, "suppress-permalink", "",
		"Suppress display of the state permalink")
	cmd.Flag("suppress-permalink").NoOptDefVal = "false"
	cmd.PersistentFlags().BoolVar(
		&continueOnError, "continue-on-error", env.ContinueOnError.Value(),
		"Continue to perform the destroy operation despite the occurrence of errors "+
			"(can also be set with PULUMI_CONTINUE_ON_ERROR env var)")

	cmd.PersistentFlags().BoolVarP(
		&yes, "yes", "y", false,
		"Automatically approve and perform the destroy after previewing it")

	cmd.PersistentFlags().BoolVar(
		&skipPluginPreInstall, "skip-plugin-pre-install", false,
		"Skip the up-front provider plugin install step; missing plugins are installed lazily by the engine")

	cmd.PersistentFlags().BoolVar(
		&neoEnabled, "neo", false,
		"Enable Pulumi Neo's assistance for improved CLI experience and insights "+
			"(can also be set with PULUMI_NEO environment variable)")

	// Keep --copilot flag for backwards compatibility, but hide it
	cmd.PersistentFlags().BoolVar(
		&neoEnabled, "copilot", false,
		"[DEPRECATED] Use --neo instead. Enable Pulumi Neo's assistance for improved CLI experience and insights "+
			"(can also be set with PULUMI_COPILOT environment variable)")
	_ = cmd.PersistentFlags().MarkDeprecated("copilot", "please use --neo instead")

	// Remote flags
	remoteArgs.ApplyFlags(cmd)

	if env.DebugCommands.Value() {
		cmd.PersistentFlags().StringVar(
			&eventLogPath, "event-log", "",
			"Log events to a file at this path")
	}

	// internal flags
	cmd.PersistentFlags().StringVar(&coherenceWindow, "coherence-window", "", "")
	_ = cmd.PersistentFlags().MarkHidden("coherence-window")
	cmd.PersistentFlags().StringVar(&execKind, "exec-kind", "", "")
	// ignore err, only happens if flag does not exist
	_ = cmd.PersistentFlags().MarkHidden("exec-kind")
	cmd.PersistentFlags().StringVar(&execAgent, "exec-agent", "", "")
	// ignore err, only happens if flag does not exist
	_ = cmd.PersistentFlags().MarkHidden("exec-agent")

	cmd.PersistentFlags().StringVar(
		&client, "client", "", "The address of an existing language runtime host to connect to")
	_ = cmd.PersistentFlags().MarkHidden("client")

	return cmd
}

// getProtectedExcludes returns a list of protected resources. This allows us
// to safely destroy all resources in the unprotected list without invalidating
// any resource in the protected list. Parents of protected resources will be
// transitively protected.
//
// A
// B: Parent = A
// C: Parent = A, Protect = True
// D: Parent = C
//
// -->
//
// Unprotected: B, D
// Protected: A, C
//
// We rely on the fact that `resources` is topologically sorted with respect to
// its dependencies.  This function understands that providers live outside
// this topological sort.
func getProtectedExcludes(resources []*pkgresource.State) ([]string, error) {
	dg := graph.NewDependencyGraph(resources)
	protected := mapset.NewSet[*pkgresource.State]()

	for _, resource := range resources {
		if resource.Protect {
			dependencies := dg.TransitiveDependenciesOf(resource)
			dependencies.Add(resource)
			protected = protected.Union(dependencies)
		}
	}

	urns := make([]string, 0, protected.Cardinality())
	for _, resource := range protected.ToSlice() {
		urns = append(urns, string(resource.URN))
	}

	return urns, nil
}

func rootCwdFlag(cmd *cobra.Command) string {
	flag := cmd.Root().PersistentFlags().Lookup("cwd")
	if flag == nil {
		return ""
	}
	return flag.Value.String()
}

func stackRemoveHint(stackRef, cwd string) string {
	if cwd == "" {
		return "pulumi stack rm " + stackRef
	}
	return fmt.Sprintf("pulumi -C %s stack rm %s", shellArg(cwd), stackRef)
}

func shellArg(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n\"'\\$`&|;<>()*?[]#~=%") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
