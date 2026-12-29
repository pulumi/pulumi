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

package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/opentracing/opentracing-go"
	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/packageinstallation"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/packageworkspace"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/policy"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/project/newcmd"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/pkg/v3/util"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"

	"github.com/spf13/cobra"

	"github.com/pulumi/pulumi/pkg/v3/codegen/convert"
	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/pkg/v3/engine"
	pkghost "github.com/pulumi/pulumi/pkg/v3/host"
	pkgCmdUtil "github.com/pulumi/pulumi/pkg/v3/util/cmdutil"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/pkg/v3/workspace/lockfile"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
)

func NewInstallCmd(ws pkgWorkspace.Context) *cobra.Command {
	var reinstall bool
	var noPlugins, noDependencies bool
	var writeLockfile bool
	var useLanguageVersionTools bool
	var parallel int

	cmd := &cobra.Command{
		Use:   "install",
		Short: "Install packages and plugins for the current program or policy pack.",
		Long: "Install packages and plugins for the current program or policy pack.\n" +
			"\n" +
			"This command is used to manually install packages and plugins required by your program or policy pack.\n" +
			"If your Pulumi.yaml file contains a 'packages' section, this command will automatically install\n" +
			"SDKs for all packages declared in that section, similar to the 'pulumi package add' command.",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			if writeLockfile && noPlugins {
				return errors.New("--write-lockfile cannot be used with --no-plugins")
			}

			installPolicyPackDeps, err := shouldInstallPolicyPackDependencies()
			if err != nil {
				return err
			}
			if installPolicyPackDeps {
				// No project found, check if we are in a policy pack project and install the policy
				// pack dependencies if so.
				cwd, err := os.Getwd()
				if err != nil {
					return fmt.Errorf("getting the working directory: %w", err)
				}
				policyPackPath, err := workspace.DetectPolicyPackPathFrom(cwd)
				if err == nil && policyPackPath != "" {
					if writeLockfile {
						return errors.New("--write-lockfile requires a Pulumi program project")
					}
					proj, _, root, err := policy.ReadPolicyProject(policyPackPath)
					if err != nil {
						return err
					}
					return policy.InstallPluginDependencies(ctx, cmd.OutOrStdout(), cmd.ErrOrStderr(), root, proj.Runtime)
				}
			}

			installPluginDeps, err := shouldInstallPluginDependencies()
			if err != nil {
				return err
			}
			if installPluginDeps {
				// No project found, check if we are in a plugin project and install the plugin dependencies if so.
				cwd, err := os.Getwd()
				if err != nil {
					return fmt.Errorf("getting the working directory: %w", err)
				}
				pluginPath, err := workspace.DetectPluginPathFrom(cwd)
				if err == nil {
					if writeLockfile {
						return errors.New("--write-lockfile requires a Pulumi program project")
					}
					// We're in a plugin. First install the packages specified
					// in the plugin project file, and then install the plugin's
					// dependencies.

					proj, err := workspace.LoadPluginProject(pluginPath)
					if err != nil {
						return err
					}

					// Cloud registry is linked to a backend, but we don't have one available in a
					// plugin. Use the global default registry.
					reg := cmdCmd.NewDefaultRegistry(
						ctx, cmdBackend.DefaultLoginManager, pkgWorkspace.Instance, nil, cmdutil.Diag(), env.Global())
					cloudCredentialEnv, err := cmdBackend.PluginCloudCredentialEnv(ctx, ws, cmdBackend.DefaultLoginManager, nil)
					if err != nil {
						return err
					}
					if _, err := newcmd.InstallPackagesFromProject(cmd.Context(), proj, cwd, reg, parallel,
						useLanguageVersionTools, cmd.OutOrStdout(), cmd.ErrOrStderr(), env.Global(),
						cloudCredentialEnv, nil, nil); err != nil {
						return fmt.Errorf("installing `packages` from PulumiPlugin.yaml: %w", err)
					}

					return policy.InstallPluginDependencies(
						ctx, cmd.OutOrStdout(), cmd.ErrOrStderr(), filepath.Dir(pluginPath), proj.Runtime)
				}
			}

			// Load the project
			proj, root, err := ws.ReadProject("")
			if err != nil {
				return err
			}
			var providerLock *lockfile.Lock
			if !writeLockfile {
				providerLock, err = lockfile.Load(root)
				if err != nil {
					return err
				}
			}

			span := opentracing.SpanFromContext(ctx)
			projinfo := &engine.Projinfo{Proj: proj, Root: root}
			reg := cmdCmd.NewDefaultRegistry(
				cmd.Context(), cmdBackend.DefaultLoginManager, pkgWorkspace.Instance, proj, cmdutil.Diag(), env.Global())
			pluginHost, err := pkghost.New(
				context.WithoutCancel(ctx), cmdutil.Diag(), cmdutil.Diag(), nil, pkgWorkspace.EnsureLanguageInstalled,
				schema.NewLoaderServerFromContext, convert.NewMapperServerFromContext,
				packageworkspace.NewResolverServer(reg))
			if err != nil {
				return err
			}
			defer contract.IgnoreClose(pluginHost) // host is owned here, closed after the context
			cloudCredentialEnv, err := cmdBackend.PluginCloudCredentialEnv(ctx, ws, cmdBackend.DefaultLoginManager, proj)
			if err != nil {
				return err
			}
			pwd, main, pctx, err := engine.ProjectInfoContext(
				ctx,
				projinfo,
				pluginHost,
				cmdutil.Diag(),
				cmdutil.Diag(),
				false,
				span,
				nil,
				cloudCredentialEnv,
			)
			if err != nil {
				return err
			}

			defer pctx.Close()
			pctx.ProviderLock = providerLock
			var resolveChecksums packageinstallation.ResolveChecksums
			if writeLockfile {
				resolveChecksums = func(ctx context.Context, spec workspace.PluginDescriptor) (workspace.PluginDescriptor, error) {
					return resolveLockfileChecksums(ctx, pctx.Diag, spec)
				}
			}

			// Process packages section from Pulumi.yaml. Do so before installing language-specific dependencies,
			// so that the SDKs folder is present and references to it from package.json etc are valid.
			registry := cmdCmd.NewDefaultRegistry(
				cmd.Context(), cmdBackend.DefaultLoginManager, pkgWorkspace.Instance, proj, pctx.Diag, env.Global())
			continuation, err := newcmd.InstallPackagesFromProject(cmd.Context(), proj, root,
				registry, parallel, useLanguageVersionTools, cmd.OutOrStdout(), cmd.ErrOrStderr(), env.Global(),
				pctx.CloudCredentialEnv,
				providerLock, resolveChecksums,
			)
			if err != nil {
				return fmt.Errorf("installing `packages` from Pulumi.yaml: %w", err)
			}

			if proj.Runtime.Name() == "" {
				return nil
			}

			// First make sure the language plugin is present.  We need this to load the required resource plugins.
			// TODO: we need to think about how best to version this.  For now, it always picks the latest.
			runtime := proj.Runtime
			lang, err := pctx.Host.LanguageRuntime(pctx, runtime.Name())
			if err != nil {
				return fmt.Errorf("load language plugin %s: %w", runtime.Name(), err)
			}

			programInfo := plugin.NewProgramInfo(pctx.Root, pwd, main, runtime.Options())

			if !noDependencies {
				err = pkgCmdUtil.InstallDependencies(ctx, lang, plugin.InstallDependenciesRequest{
					Info:                    programInfo,
					UseLanguageVersionTools: useLanguageVersionTools,
					IsPlugin:                false,
				}, cmd.OutOrStdout(), cmd.ErrOrStderr())
				if err != nil {
					return fmt.Errorf("installing dependencies: %w", err)
				}
			}

			if !noPlugins {
				// Pass the continuation from InstallPackagesFromProject so the packages it
				// already installed and linked are not reinstalled or regenerated here.
				_, continuation, err = newcmd.InstallRequiredPackages(ctx, pctx, proj, root, main,
					continuation, parallel, useLanguageVersionTools, registry,
					cmd.OutOrStderr(), cmd.ErrOrStderr(), resolveChecksums)
				if err != nil {
					return err
				}
			}

			if writeLockfile {
				return lockfile.Write(root, continuation.PluginDescriptors())
			}
			return nil
		},
	}
	constrictor.AttachArguments(cmd, constrictor.NoArgs)

	cmd.Flags().IntVar(&parallel,
		"parallel", 4, "The max number of concurrent installs to perform. "+
			"Parallelism of less than 1 implies unbounded parallelism")
	cmd.PersistentFlags().BoolVar(&reinstall,
		"reinstall", false, "Reinstall a plugin even if it already exists")
	cmd.PersistentFlags().BoolVar(&noPlugins,
		"no-plugins", false, "Skip installing plugins")
	cmd.PersistentFlags().BoolVar(&noDependencies,
		"no-dependencies", false, "Skip installing dependencies")
	cmd.Flags().BoolVar(&writeLockfile,
		"write-lockfile", false, "[EXPERIMENTAL] Write pulumi.lock with resolved providers and known archive checksums")
	cmd.PersistentFlags().BoolVar(&useLanguageVersionTools,
		"use-language-version-tools", false, "Use language version tools to set up and install the language runtime")

	return cmd
}

func resolveLockfileChecksums(
	ctx context.Context, d diag.Sink, spec workspace.PluginDescriptor,
) (workspace.PluginDescriptor, error) {
	if spec.Kind != apitype.ResourcePlugin || spec.Version == nil || spec.Name == "pulumi" ||
		workspace.IsPluginBundled(spec.Kind, spec.Name) {
		return spec, nil
	}
	util.SetKnownPluginDownloadURL(&spec)
	if len(spec.Checksums) == 0 {
		checksums, err := spec.GetReleaseChecksums(ctx)
		if err != nil {
			return workspace.PluginDescriptor{}, fmt.Errorf("looking up release checksums for %s@%s: %w",
				spec.Name, spec.Version, err)
		}
		spec.Checksums = checksums
		if len(checksums) > 0 {
			d.Infof(diag.Message("", "Using GitHub release checksums for %s@%s (%d platforms)."),
				spec.Name, spec.Version, len(checksums))
		}
	}
	platform := runtime.GOOS + "-" + runtime.GOARCH
	if _, ok := spec.Checksums[platform]; !ok {
		d.Warningf(diag.Message("", "No archive checksum for %s@%s on %s. "+
			"A fresh install on this platform will require a checksum in pulumi.lock."),
			spec.Name, spec.Version, platform)
	}
	return spec, nil
}

func shouldInstallPolicyPackDependencies() (bool, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return false, fmt.Errorf("getting the working directory: %w", err)
	}
	policyPackPath, err := workspace.DetectPolicyPackPathFrom(cwd)
	if err != nil {
		return false, fmt.Errorf("detecting policy pack path: %w", err)
	}
	if policyPackPath != "" {
		// There's a PulumiPolicy.yaml in cwd or a parent folder. The policy pack might be nested
		// within a project, or vice-vera, so we need to check if there's a Pulumi.yaml in a parent
		// folder.
		projectPath, err := workspace.DetectProjectPathFrom(cwd)
		if err != nil {
			if errors.Is(err, workspace.ErrProjectNotFound) {
				// No project found, we should install the dependencies for the policy pack.
				return true, nil
			}
			return false, fmt.Errorf("detecting project path: %w", err)
		}
		// We have both a project and a policy pack. If the project path is a parent of the policy
		// pack path, we should install dependencies for the policy pack, otherwise we should
		// install dependencies for the project.
		baseProjectPath := filepath.Dir(projectPath)
		basePolicyPackPath := filepath.Dir(policyPackPath)
		return strings.Contains(basePolicyPackPath, baseProjectPath), nil
	}
	return false, nil
}

func shouldInstallPluginDependencies() (bool, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return false, fmt.Errorf("getting the working directory: %w", err)
	}
	pluginPath, err := workspace.DetectPluginPathFrom(cwd)
	pluginNotFound := errors.Is(err, workspace.ErrPluginNotFound)
	if err != nil && !pluginNotFound {
		return false, fmt.Errorf("detecting plugin path: %w", err)
	}
	if pluginNotFound {
		return false, nil
	}

	// There's a PulumiPlugin.yaml in cwd or a parent folder. The plugin might be nested
	// within a project, or vice-vera, so we need to check if there's a Pulumi.yaml in a parent
	// folder.
	projectPath, err := workspace.DetectProjectPathFrom(cwd)
	if err != nil {
		if errors.Is(err, workspace.ErrProjectNotFound) {
			// No project found, we should install the dependencies for the plugin.
			return true, nil
		}
		return false, fmt.Errorf("detecting project path: %w", err)
	}
	// We have both a project and a plugin. If the project path is a parent of the plugin
	// path, we should install dependencies for the plugin, otherwise we should
	// install dependencies for the project.
	baseProjectPath := filepath.Dir(projectPath)
	basePluginPath := filepath.Dir(pluginPath)
	return strings.Contains(basePluginPath, baseProjectPath), nil
}
