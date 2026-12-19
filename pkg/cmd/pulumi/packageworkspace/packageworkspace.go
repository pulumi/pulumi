// Copyright 2025, Pulumi Corporation.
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

package packageworkspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/opentracing/opentracing-go"
	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/pkg/v3/pluginstorage"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/pkg/v3/util"
	"github.com/pulumi/pulumi/pkg/v3/util/cmdutil"
	"github.com/pulumi/pulumi/pkg/v3/util/progress"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	diagutils "github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/fsutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	codegenrpc "github.com/pulumi/pulumi/sdk/v3/proto/go/codegen"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
)

type Options struct {
	UseLanguageVersionTools bool
}

// New creates a new workspace.
//
// The returned workspace must be closed after use.
func New(
	packageresolution pluginstorage.Context,
	pkgworkspace pkgWorkspace.Context,
	pctx *plugin.Context, stdout, stderr io.Writer,
	parentSpan opentracing.Span, options Options,
) Workspace {
	return Workspace{
		packageresolution,
		pkgworkspace,
		pctx, stdout, stderr,
		options, parentSpan,
		progress.NewGroup(stderr),
		new(sync.Mutex),
		map[string][]schema.PackageReference{},
	}
}

type (
	pluginStorageContext = pluginstorage.Context
	pkgWorkspaceContext  = pkgWorkspace.Context
)

type Workspace struct {
	pluginStorageContext
	pkgWorkspaceContext
	pctx           *plugin.Context
	stdout, stderr io.Writer
	options        Options
	parentSpan     opentracing.Span
	bars           *progress.Group

	unlinkedProjectsM *sync.Mutex
	unlinkedProjects  map[string][]schema.PackageReference
}

func (Workspace) GetPluginPath(ctx context.Context, spec workspace.PluginDescriptor) (string, error) {
	path, err := spec.DirPath()
	if err != nil {
		return "", err
	}
	// This should be runnable, so we need to include the subdir if any.
	return filepath.Join(path, spec.SubDir()), nil
}

func (Workspace) MarkPluginUsed(ctx context.Context, spec workspace.PluginDescriptor) {
	workspace.MarkPluginUsed(spec)
}

// Install an already downloaded plugin at a specific path.
//
// InstallPlugin should assume that all dependencies of the plugin are already
// installed.
func (w Workspace) InstallPluginAt(ctx context.Context, dirPath string, project *workspace.PluginProject) error {
	lang, err := w.pctx.Host.LanguageRuntime(w.pctx, project.Runtime.Name())
	if err != nil {
		return err
	}

	if !filepath.IsAbs(dirPath) {
		dirPath, err = filepath.Abs(dirPath)
		if err != nil {
			return err
		}
	}

	info := plugin.NewProgramInfo(dirPath, dirPath, ".", project.Runtime.Options())
	return cmdutil.InstallDependencies(ctx, lang, plugin.InstallDependenciesRequest{
		Info:                    info,
		UseLanguageVersionTools: w.options.UseLanguageVersionTools,
		IsPlugin:                true,
	}, w.stdout, w.stderr)
}

// Get a list of packages required by the source based plugin at dirPath.
func (w Workspace) GetRequiredPackages(
	ctx context.Context, dirPath string, project *workspace.PluginProject,
) ([]workspace.PackageDescriptor, []workspace.PackageSpec, error) {
	lang, err := w.pctx.Host.LanguageRuntime(w.pctx, project.Runtime.Name())
	if err != nil {
		return nil, nil, err
	}

	if !filepath.IsAbs(dirPath) {
		dirPath, err = filepath.Abs(dirPath)
		if err != nil {
			return nil, nil, err
		}
	}
	return lang.GetRequiredPackages(ctx, plugin.NewProgramInfo(dirPath, dirPath, ".", project.Runtime.Options()))
}

// IsExecutable returns if the file at binaryPath can be executed.
//
// If no file is found at binaryPath, then (false, os.ErrNotExist) should be
// returned.
func (Workspace) IsExecutable(ctx context.Context, binaryPath string) (bool, error) {
	info, err := os.Stat(binaryPath)
	if err != nil {
		return false, err
	}
	// Windows doesn't have executable bits to check
	if runtime.GOOS == "windows" {
		return !info.IsDir(), nil
	}
	return info.Mode()&0o111 != 0 && !info.IsDir(), nil
}

// Download a plugin onto disk, returning the path the plugin was downloaded to.
func (w Workspace) DownloadPlugin(
	ctx context.Context, pluginSpec workspace.PluginDescriptor,
) (string, func(done bool) error, error) {
	tracer := otel.Tracer("pulumi-cli")
	ctx, span := diagutils.StartSpan(ctx, tracer, "download-plugin",
		trace.WithAttributes(attribute.String("plugin", pluginSpec.Name)))
	defer span.End()

	util.SetKnownPluginDownloadURL(&pluginSpec)
	if pluginSpec.Version == nil {
		var err error
		pluginSpec.Version, err = pluginstorage.Instance.GetLatestVersion(ctx, pluginSpec)
		if err != nil {
			return "", nil, fmt.Errorf("could not find latest version for provider %s: %w", pluginSpec.Name, err)
		}
	}

	wrapper := func(stream io.ReadCloser, size int64) io.ReadCloser {
		// Renders a progress bar to stderr in interactive terminals and prints a plain message otherwise.
		return w.bars.Wrap(
			stream, size, "Downloading provider "+pluginSpec.Name, diagutils.GetGlobalColorization())
	}

	retry := func(err error, attempt int, limit int, delay time.Duration) {
		fmt.Fprintf(w.stderr, "error downloading provider: %s\n"+
			"Will retry in %v [%d/%d]", err, delay, attempt, limit)
	}

	slog.InfoContext(ctx, "downloading provider", "provider", pluginSpec.Name)
	downloadedFile, err := workspace.DownloadToFile(ctx, pluginSpec, wrapper, retry)
	if err != nil {
		return "", nil, err
	}

	slog.InfoContext(ctx, "unpacking provider", "provider", pluginSpec.Name)
	// Wrap the downloaded tarball with a progress bar sized by the downloaded tarball, so extraction shows progress
	// during unpacking. [pluginstorage.UnpackContents] closes the content (and thus this stream) when it returns, which
	// is what finishes the bar.
	var unpackStream io.ReadCloser = downloadedFile
	if fi, statErr := downloadedFile.Stat(); statErr == nil {
		unpackStream = w.bars.Wrap(
			downloadedFile, fi.Size(),
			"Unpacking provider "+pluginSpec.Name, diagutils.GetGlobalColorization())
	}
	cleanup, err := pluginstorage.UnpackContents(
		ctx, pluginSpec, pluginstorage.TarPlugin(unpackStream), false, /* reinstall */
	)
	if err != nil {
		return "", nil, err
	}
	outDir, err := pluginSpec.DirPath()
	if err != nil {
		contract.IgnoreError(cleanup(false))
		return "", nil, err
	}
	return filepath.Join(outDir, pluginSpec.SubDir()), cleanup, nil
}

func (w Workspace) GenerateLocalSDK(
	ctx context.Context,
	runtimeInfo *workspace.ProjectRuntimeInfo, projectDir string,
	provider plugin.Provider,
) (workspace.LinkablePackageDescriptor, error) {
	if runtimeInfo.Name() == "" {
		return workspace.LinkablePackageDescriptor{}, errors.New(
			"cannot generate an SDK for a project without a runtime")
	}

	tracer := otel.Tracer("pulumi-cli")

	ctx, schemaSpan := diagutils.StartSpan(ctx, tracer, "get-schema")
	schemaResponse, err := provider.GetSchema(ctx, plugin.GetSchemaRequest{})
	schemaSpan.End()
	if err != nil {
		return workspace.LinkablePackageDescriptor{}, err
	}

	var schemaSpec schema.PackageSpec
	if err := json.Unmarshal(schemaResponse.Schema, &schemaSpec); err != nil {
		return workspace.LinkablePackageDescriptor{}, err
	}

	// Mirror the plugin-version fallback in [schema.pluginLoader.LoadPackageReferenceV2]: if the provider
	// didn't embed a version in its schema, use the resolved plugin version so SupportPack binding has
	// something to validate against. Parameterized schemas have their own decoupled version.
	if schemaSpec.Version == "" && schemaSpec.Parameterization == nil {
		info, err := provider.GetPluginInfo(ctx)
		if err != nil {
			return workspace.LinkablePackageDescriptor{}, err
		}
		if info.Version != nil {
			schemaSpec.Version = info.Version.String()
		}
	}

	boundSchema, err := bindSpec(schemaSpec, schema.NewPluginLoader(w.pctx))
	if err != nil {
		return workspace.LinkablePackageDescriptor{}, fmt.Errorf("failed to bind schema: %w", err)
	}

	// We _always_ want SupportPack turned on for `package add`, this is an option on schemas because it can change
	// things like module paths for Go and we don't want every user using gen-sdk to be affected by that. But for
	// `package add` we know that this is just a local package and it's ok for module paths and similar to be different.
	boundSchema.SupportPack = true

	tmpDir, err := w.genSDK(ctx, runtimeInfo.Name(), boundSchema)
	if err != nil {
		return workspace.LinkablePackageDescriptor{}, fmt.Errorf("failed to generate SDK: %w", err)
	}

	// Enter our bound schema into the list of bound schemas for linking
	w.unlinkedProjectsM.Lock()
	w.unlinkedProjects[projectDir] = append(w.unlinkedProjects[projectDir], boundSchema.Reference())
	w.unlinkedProjectsM.Unlock()

	pkgName := boundSchema.Name
	if boundSchema.Namespace != "" {
		pkgName = boundSchema.Namespace + "-" + pkgName
	}

	sdkDir := filepath.Join(projectDir, "sdks")
	out := filepath.Join(sdkDir, pkgName)

	// Make sure the out directory doesn't exist anymore.
	//
	// [os.RemoveAll] handles the case  where out doesn't exist.
	if err := os.RemoveAll(out); err != nil {
		return workspace.LinkablePackageDescriptor{}, err
	}

	// Now move the temp directory to it's final home.
	if err := os.Mkdir(sdkDir, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return workspace.LinkablePackageDescriptor{}, fmt.Errorf("unable to create %q for generated SDKs: %w", sdkDir, err)
	}

	// We copy instead of renaming to be robust to multiple FS partitions or drives.
	//
	// For example https://github.com/pulumi/pulumi/issues/21547.
	if err := fsutil.CopyFile(out, tmpDir, nil); err != nil {
		// If this failed, we still need to clean up tmpDir.
		return workspace.LinkablePackageDescriptor{}, errors.Join(err, os.RemoveAll(tmpDir))
	}

	// We have now generated a SDK, the only thing left to do is link it into the existing project.

	sdkPath, err := filepath.Rel(projectDir, out)
	if err != nil {
		return workspace.LinkablePackageDescriptor{}, err
	}
	desc, err := boundSchema.Descriptor(ctx)
	if err != nil {
		return workspace.LinkablePackageDescriptor{}, err
	}

	return workspace.LinkablePackageDescriptor{
		Path:       sdkPath,
		Descriptor: desc,
	}, nil
}

// Link a package into a project.
func (w Workspace) LinkIntoProject(
	ctx context.Context,
	runtimeInfo *workspace.ProjectRuntimeInfo, projectDir string,
	packageDescriptors []workspace.LinkablePackageDescriptor,
) error {
	if runtimeInfo.Name() == "" {
		return errors.New("cannot link packages into a project without a runtime")
	}

	w.unlinkedProjectsM.Lock()
	refs := w.unlinkedProjects[projectDir]
	delete(w.unlinkedProjects, projectDir)
	w.unlinkedProjectsM.Unlock()

	if !filepath.IsAbs(projectDir) {
		var err error
		projectDir, err = filepath.Abs(projectDir)
		if err != nil {
			return err
		}
	}

	servers, err := w.servers(ctx, runtimeInfo.Name(), projectDir, refs...)
	if err != nil {
		return fmt.Errorf("running servers for linking: %w", err)
	}

	instructions, err := servers.lang.Link(
		ctx,
		plugin.NewProgramInfo(projectDir, projectDir, ".", runtimeInfo.Options()),
		packageDescriptors,
		servers.pctx.LoaderAddr(),
	)
	if err != nil {
		return errors.Join(fmt.Errorf("linking package: %w", err), servers.Close())
	}
	fmt.Fprintln(w.stderr, instructions)
	return servers.Close()
}

type servers struct {
	pctx *plugin.Context
	lang plugin.LanguageRuntime
}

func (s servers) Close() error {
	// We do not call s.lang.Close() since that closes the original host,
	// and thus effectively closes the Workspace. The context's loader service dies with the
	// context.
	return s.pctx.Close()
}

func (w Workspace) servers(
	ctx context.Context, language string, dir string,
	packageRefs ...schema.PackageReference,
) (servers, error) {
	tracer := otel.Tracer("pulumi-cli")
	_, langSpan := diagutils.StartSpan(ctx, tracer, "load-language-host",
		trace.WithAttributes(attribute.String("language", language)))
	languageRuntime, err := w.pctx.Host.LanguageRuntime(w.pctx, language)
	langSpan.End()
	if err != nil {
		return servers{}, err
	}

	d := diag.DefaultSink(w.stdout, w.stderr, diag.FormatOptions{
		Color: diagutils.GetGlobalColorization(),
	})

	refs := make(map[string]schema.PackageReference, len(packageRefs))
	for _, v := range packageRefs {
		refs[v.Identity()] = v
	}

	host := cachedLoaderHost{Host: w.pctx.Host, refs: refs}
	pctx, err := plugin.NewContextWithHost(ctx, d, d, host, dir, dir, w.parentSpan, w.pctx.CloudCredentialEnv)
	if err != nil {
		return servers{}, err
	}
	return servers{
		pctx: pctx,
		lang: languageRuntime,
	}, nil
}

// cachedLoaderHost overrides Loader to serve a schema loader pre-seeded with the given package
// references, delegating every other host method to the embedded host. The seeded references let
// SDK generation resolve packages that are not yet installed.
type cachedLoaderHost struct {
	plugin.Host
	refs map[string]schema.PackageReference
}

func (h cachedLoaderHost) Loader(pctx *plugin.Context) (*plugin.GrpcServer, error) {
	return plugin.NewServer(pctx, func(srv *grpc.Server) {
		codegenrpc.RegisterLoaderServer(srv,
			schema.NewLoaderServer(schema.NewCachedLoaderWithEntries(schema.NewPluginLoader(pctx), h.refs)))
	})
}

func (w Workspace) genSDK(ctx context.Context, language string, pkg *schema.Package) (string, error) {
	tracer := otel.Tracer("pulumi-cli")
	ctx, span := diagutils.StartSpan(ctx, tracer, "generate-sdk",
		trace.WithAttributes(
			attribute.String("language", language),
			attribute.String("package", pkg.Name),
		))
	defer span.End()

	jsonBytes, err := pkg.MarshalJSON()
	if err != nil {
		return "", err
	}
	tmpDir, err := os.MkdirTemp("", "pulumi-package-")
	if err != nil {
		return "", fmt.Errorf("unable to make temp dir: %w", err)
	}
	s, err := w.servers(ctx, language, tmpDir, pkg.Reference())
	if err != nil {
		return "", errors.Join(err, os.RemoveAll(tmpDir))
	}

	diags, err := s.lang.GeneratePackage(
		ctx, tmpDir, string(jsonBytes), nil, s.pctx.LoaderAddr(), nil, true /* local */, nil,
	)
	if err != nil {
		return "", errors.Join(err, s.Close(), os.RemoveAll(tmpDir))
	}

	if diags.HasErrors() {
		return "", errors.Join(fmt.Errorf("generation failed: %w", diags),
			s.Close(), os.RemoveAll(tmpDir))
	}

	return tmpDir, s.Close()
}

// Run a package from a directory, parameterized by params.
func (w Workspace) RunPackage(
	ctx context.Context, rootDir, pluginPath string, params plugin.ParameterizeParameters,
	originalSpec workspace.PackageSpec,
) (plugin.Provider, error) {
	tracer := otel.Tracer("pulumi-cli")
	ctx, span := diagutils.StartSpan(ctx, tracer, "run-plugin",
		trace.WithAttributes(
			attribute.String("path", pluginPath),
		))
	defer span.End()

	d := diag.DefaultSink(w.stdout, w.stderr, diag.FormatOptions{
		Color: diagutils.GetGlobalColorization(),
	})

	// The host owns the provider and stops it when the host closes, so the provider must not be tied to ctx. Callers
	// such as `pulumi install` cancel ctx once the install walk finishes, which would otherwise kill a provider run by
	// a language host before the host can shut it down, and the host would report it as having exited prematurely.
	pctx, err := plugin.NewContextWithHost(
		context.WithoutCancel(ctx), d, d, w.pctx.Host, rootDir, rootDir, w.parentSpan, w.pctx.CloudCredentialEnv)
	if err != nil {
		return nil, fmt.Errorf("could not start context for plugin at %q: %w", pluginPath, err)
	}
	pctx.DialOptions = w.pctx.DialOptions
	pctx.DebugTraceMutex = w.pctx.DebugTraceMutex
	p, err := w.pctx.Host.ProviderFromPath(pctx, pluginPath, env.Global())
	if err != nil {
		return nil, fmt.Errorf("could not run plugin at %q: %w", pluginPath, err)
	}
	var pluginResp *plugin.ParameterizeResponse
	if params != nil && !params.Empty() {
		resp, err := p.Parameterize(ctx, plugin.ParameterizeRequest{
			Parameters: params,
		})
		if err != nil {
			return nil, err
		}
		pluginResp = &resp
	}
	return pluginProvider{p, originalSpec, pluginResp}, nil
}

func bindSpec(spec schema.PackageSpec, loader schema.Loader) (*schema.Package, error) {
	pkg, diags, err := schema.BindSpec(spec, loader, schema.ValidationOptions{
		AllowDanglingReferences: true,
	})
	if err != nil {
		return nil, err
	}
	if diags.HasErrors() {
		return nil, errors.Join(diags.Errs()...)
	}
	return pkg, nil
}

type pluginProvider struct {
	plugin.Provider

	originalSpec workspace.PackageSpec

	// The response to the parameterization *if* the parameterization was handled within the RunPlugin call that we
	// originally had.
	paramResp *plugin.ParameterizeResponse
}

func (p pluginProvider) GetSchema(
	ctx context.Context, req plugin.GetSchemaRequest,
) (plugin.GetSchemaResponse, error) {
	if p.paramResp != nil {
		if req.SubpackageName != "" {
			return plugin.GetSchemaResponse{}, plugin.ErrDoubleParameterized
		}
		req.SubpackageName = p.paramResp.Name
		req.SubpackageVersion = &p.paramResp.Version
	}
	resp, err := p.Provider.GetSchema(ctx, req)
	if err != nil {
		return plugin.GetSchemaResponse{}, err
	}

	// Git based plugins and plugins with an explicit pluginDownloadURL are allowed to
	// not be self-referential: know their version and pluginDownloadURL. That requires
	// the launching infrastructure to inject that information into the returned
	// schema, mirroring what [packages.SchemaFromSchemaSource] does for `package add`.
	//
	// TODO[https://github.com/pulumi/pulumi/issues/21258]: Download lock files would
	// allow us to push this deeper through the plugin loading process.
	source := p.originalSpec.Source
	if p.originalSpec.Version != "" {
		source += "@" + p.originalSpec.Version
	}
	pd, err := workspace.NewPluginDescriptor(ctx, source, apitype.ResourcePlugin, nil,
		p.originalSpec.PluginDownloadURL, nil)
	if err != nil || pd.PluginDownloadURL == "" {
		return resp, nil
	}

	tracer := otel.Tracer("pulumi-cli")
	ctx, span := tracer.Start(ctx, "packageworkspace.injectSchemaMetadata")
	defer span.End()

	var pkgSpec schema.PartialPackageSpec
	_, unmarshalSpan := tracer.Start(ctx, "packageworkspace.unmarshalSchema")
	unmarshalErr := json.Unmarshal(resp.Schema, &pkgSpec)
	unmarshalSpan.End()
	if unmarshalErr != nil {
		// If we can't un-marshal, give up.
		return resp, nil
	}

	pkgSpec.PluginDownloadURL = pd.PluginDownloadURL
	// Git based plugins don't know their own version, so inject it. Other plugins
	// self-report their version in their schema, which we leave alone.
	if pd.IsGitPlugin() && pd.Version != nil {
		pkgSpec.Version = pd.Version.String()
	}
	if pkgSpec.Namespace == "" {
		namespaceRegex := regexp.MustCompile(`git://[^/]+/([^/]+)/`)
		matches := namespaceRegex.FindStringSubmatch(pd.PluginDownloadURL)
		if len(matches) == 2 {
			pkgSpec.Namespace = strings.ToLower(matches[1])
		}
	}

	_, marshalSpan := tracer.Start(ctx, "packageworkspace.marshalSchema")
	bytes, err := json.Marshal(pkgSpec)
	marshalSpan.End()
	contract.AssertNoErrorf(err, "schema.PartialPackageSpec is safe to marshal")
	return plugin.GetSchemaResponse{Schema: bytes}, nil
}

func (p pluginProvider) Parameterize(
	ctx context.Context, req plugin.ParameterizeRequest,
) (plugin.ParameterizeResponse, error) {
	if p.paramResp != nil {
		return plugin.ParameterizeResponse{}, plugin.ErrDoubleParameterized
	}
	return p.Provider.Parameterize(ctx, req)
}
