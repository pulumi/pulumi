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

package packagecmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/blang/semver"
	"github.com/spf13/cobra"

	cmdBackend "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/backend"
	cmdCmd "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/cmd"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/constrictor"
	cmdDiag "github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/diag"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/packages"
	"github.com/pulumi/pulumi/pkg/v3/cmd/pulumi/packageworkspace"
	"github.com/pulumi/pulumi/pkg/v3/codegen/convert"
	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	pkghost "github.com/pulumi/pulumi/pkg/v3/host"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/agentdetect"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
)

func newGenSdkCommand() *cobra.Command {
	var overlays string
	var language string
	var out string
	var version string
	var local bool
	var parameterArgs []string
	var asExtension bool
	var serverURL string
	cmd := &cobra.Command{
		Use:   "gen-sdk",
		Short: "Generate SDK(s) from a package or schema",
		Long: `Generate SDK(s) from a package or schema.

<schema_source> can be a package name or the path to a plugin binary or folder.
If a folder either the plugin binary must match the folder name (e.g. 'aws' and 'pulumi-resource-aws')` +
			` or it must have a PulumiPlugin.yaml file specifying the runtime to use.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			source := args[0]
			agent := agentdetect.Detect(os.Getenv)

			wd, err := os.Getwd()
			if err != nil {
				return err
			}
			sink := cmdutil.Diag()
			registry := cmdCmd.NewDefaultRegistry(
				cmd.Context(), cmdBackend.DefaultLoginManager, pkgWorkspace.Instance, nil, sink, env.Global())
			pluginHost, err := pkghost.New(context.WithoutCancel(cmd.Context()), sink, sink, nil,
				pkgWorkspace.EnsureLanguageInstalled, schema.NewLoaderServerFromContext, convert.NewMapperServerFromContext,
				packageworkspace.NewResolverServer(registry))
			if err != nil {
				return err
			}
			// host is owned here, closed after the context
			defer contract.IgnoreClose(pluginHost)
			cloudCredentialEnv, err := cmdBackend.PluginCloudCredentialEnv(
				cmd.Context(), pkgWorkspace.Instance, cmdBackend.DefaultLoginManager, nil)
			if err != nil {
				return err
			}
			pctx, err := plugin.NewContext(cmd.Context(), sink, sink, pluginHost, nil, wd, nil, false,
				nil, cloudCredentialEnv)
			if err != nil {
				return err
			}
			defer contract.IgnoreClose(pctx)

			parameters := &plugin.ParameterizeArgs{Args: parameterArgs}
			spec, _, err := packages.SchemaFromSchemaSource(pkgWorkspace.Instance, pctx, source, parameters,
				registry, env.Global(), 0 /* unbounded concurrency */, asExtension, serverURL)
			if err != nil {
				return err
			}
			if err := applyGenSDKVersionOverride(spec, version, sink); err != nil {
				return err
			}
			pkg, err := packages.BindSpec(*spec, schema.NewPluginLoader(pctx))
			if err != nil {
				return err
			}

			language = cmdCmd.NormalizeRuntimeName(language)
			targetLanguages := []string{language}
			if language == "all" {
				targetLanguages = allGenSDKLanguages
			}
			if version != "" {
				warnIfVersionIgnored(pkg, targetLanguages, sink)
			}

			if language == "all" {
				for _, lang := range allGenSDKLanguages {
					diags, err := packages.GenSDK(cmd.Context(), registry, lang, out, pkg, overlays, local)
					cmdDiag.PrintDiagnostics(pctx.Diag, diags)
					if err != nil {
						return err
					}
				}
				fmt.Fprintf(cmd.ErrOrStderr(), "SDKs have been written to %s\n", out)
				printRegistryDocsHint(cmd.ErrOrStderr(), agent, cmd.Context(), registry, pkg)
				return nil
			}
			diags, err := packages.GenSDK(cmd.Context(), registry, language, out, pkg, overlays, local)
			cmdDiag.PrintDiagnostics(pctx.Diag, diags)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "SDK has been written to %s\n", filepath.Join(out, language))
			printRegistryDocsHint(cmd.ErrOrStderr(), agent, cmd.Context(), registry, pkg)
			return nil
		},
	}

	constrictor.AttachArguments(cmd, &constrictor.Arguments{
		Arguments: []constrictor.Argument{
			{Name: "schema-source"},
			{Name: "provider-parameter"},
		},
		Required: 1,
		Variadic: true,
	})

	// It's worth mentioning the `--`, as it means that Cobra will stop parsing flags.
	// In other words, a provider parameter can be `--foo` as long as it's after `--`.
	cmd.Use = "gen-sdk <schema-source> [flags] [--] [provider-parameter]..."

	cmd.Flags().StringVarP(&language, "language", "", "all",
		"The SDK language to generate: [nodejs|python|go|dotnet|java|all]")
	cmd.Flags().StringVarP(&out, "out", "o", "./sdk",
		"The directory to write the SDK to")
	cmd.Flags().StringVar(&overlays, "overlays", "", "A folder of extra overlay files to copy to the generated SDK")
	cmd.Flags().StringVar(&version, "version", "", "The provider plugin version to generate the SDK for")
	cmd.Flags().BoolVar(&local, "local", false, "Generate an SDK appropriate for local usage")
	cmd.Flags().StringVar(&serverURL, "server", "",
		"A URL to download the plugin from. When set, the provider argument is used as the plugin name "+
			"directly and no package resolution is performed.")
	packages.AddExtensionFlag(cmd, &parameterArgs, &asExtension)
	contract.AssertNoErrorf(cmd.Flags().MarkHidden("overlays"), `Could not mark "overlay" as hidden`)
	return cmd
}

var allGenSDKLanguages = []string{"dotnet", "go", "java", "nodejs", "python"}

// applyGenSDKVersionOverride validates and applies --version to spec before binding
// so schemas with meta.supportPack: true and no embedded version bind cleanly.
func applyGenSDKVersionOverride(spec *schema.PackageSpec, version string, sink diag.Sink) error {
	if version == "" {
		return nil
	}
	pkgVersion, err := semver.Parse(version)
	if err != nil {
		return fmt.Errorf("invalid version %q: %w", version, err)
	}
	if spec.Version != "" {
		prevVersion := spec.Version
		if parsed, parseErr := semver.ParseTolerant(spec.Version); parseErr == nil {
			prevVersion = parsed.String()
		}
		sink.Infof(diag.Message("", "overriding package version %s with %s"), prevVersion, pkgVersion)
	}
	spec.Version = pkgVersion.String()
	return nil
}

// warnIfVersionIgnored warns when --version is passed for language(s) whose codegen
// will ignore pkg.Version because neither meta.supportPack nor that language's
// respectSchemaVersion is enabled.
func warnIfVersionIgnored(pkg *schema.Package, languages []string, sink diag.Sink) {
	if pkg.SupportPack {
		return
	}
	var ignored []string
	for _, lang := range languages {
		if !languageRespectsSchemaVersion(pkg, lang) {
			ignored = append(ignored, lang)
		}
	}
	if len(ignored) == 0 {
		return
	}
	if len(ignored) == 1 {
		sink.Warningf(diag.Message("",
			"--version will be ignored when generating the %s SDK because the schema does not set "+
				`"meta.supportPack": true; add "meta": {"supportPack": true} to the schema `+
				"so the generated SDK uses the version"),
			ignored[0])
		return
	}
	sink.Warningf(diag.Message("",
		"--version will be ignored when generating the %s SDKs because the schema does not set "+
			`"meta.supportPack": true; add "meta": {"supportPack": true} to the schema `+
			"so the generated SDKs use the version"),
		strings.Join(ignored, ", "))
}

func languageRespectsSchemaVersion(pkg *schema.Package, lang string) bool {
	schemaKey, needsFlag := schemaLanguageKeyForRespectVersion(lang)
	if !needsFlag {
		return true
	}
	raw, ok := pkg.Language[schemaKey]
	if !ok {
		return false
	}
	var data []byte
	switch v := raw.(type) {
	case json.RawMessage:
		data = v
	case schema.RawMessage:
		data = v
	default:
		return false
	}
	var opts struct {
		RespectSchemaVersion bool `json:"respectSchemaVersion"`
	}
	if err := json.Unmarshal(data, &opts); err != nil {
		return false
	}
	return opts.RespectSchemaVersion
}

func schemaLanguageKeyForRespectVersion(lang string) (string, bool) {
	switch lang {
	case "dotnet":
		return "csharp", true
	case "go", "nodejs", "python":
		return lang, true
	default:
		return "", false
	}
}
