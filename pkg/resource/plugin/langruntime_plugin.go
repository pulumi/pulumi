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

package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/blang/semver"
	"github.com/hashicorp/hcl/v2"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/promise"
	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil/rpcerror"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

// langhost reflects a language host plugin, loaded dynamically for a single language/runtime pair.
type langhost struct {
	runtime string
	plug    *Plugin
	client  pulumirpc.LanguageRuntimeClient
}

// NewLanguageRuntime binds to a language's runtime plugin and then creates a gRPC connection to it.  If the
// plugin could not be found, or an error occurs while creating the child process, an error is returned.
func NewLanguageRuntime(host Host, ctx *Context, runtime, workingDirectory string,
) (LanguageRuntime, error) {
	attachPort, err := GetLanguageAttachPort(runtime)
	if err != nil {
		return nil, err
	}

	var plug *Plugin
	var client pulumirpc.LanguageRuntimeClient
	if attachPort != nil {
		port := *attachPort

		handshake := func(
			ctx context.Context, bin string, prefix string, conn *grpc.ClientConn,
		) (*pulumirpc.LanguageHandshakeResponse, error) {
			req := &pulumirpc.LanguageHandshakeRequest{
				EngineAddress: host.ServerAddr(),
				// If we're attaching then we don't know the root or program directory.
				RootDirectory:    nil,
				ProgramDirectory: nil,
			}
			return languageHandshake(ctx, bin, prefix, conn, req)
		}

		conn, handshakeResponse, err := dialPlugin(
			ctx.Base(),
			port,
			"pulumi-language-"+runtime,
			runtime+" (Language Plugin)",
			handshake,
			langRuntimePluginDialOptions(ctx, runtime),
		)
		if err != nil {
			return nil, err
		}
		if handshakeResponse == nil {
			return nil, errors.New("language did not return handshake response, attaching via " +
				"an attach port is not yet supported for this language",
			)
		}

		plug = &Plugin{
			Conn: conn,
			// Nothing to kill.
			Kill: func() error {
				return nil
			},
		}

		client = pulumirpc.NewLanguageRuntimeClient(plug.Conn)
	} else {
		path, err := workspace.GetPluginPath(
			ctx.baseContext, ctx.Diag,
			workspace.PluginDescriptor{
				Name: strings.ReplaceAll(runtime, tokens.QNameDelimiter, "_"),
				Kind: apitype.LanguagePlugin,
			},
			ctx.ProjectPlugins(),
		)
		if err != nil {
			return nil, err
		}

		contract.Assertf(path != "", "unexpected empty path for language plugin %s", runtime)

		args, err := buildArgsForNewPlugin(host)
		if err != nil {
			return nil, err
		}

		plug, _, err = newPlugin(
			ctx,
			workingDirectory,
			path,
			runtime,
			apitype.LanguagePlugin,
			args,
			nil, /*env*/
			testConnection,
			langRuntimePluginDialOptions(ctx, runtime),
			host.AttachDebugger(DebugSpec{Type: DebugTypePlugin, Name: runtime}),
		)
		if err != nil {
			return nil, err
		}

		client = pulumirpc.NewLanguageRuntimeClient(plug.Conn)
	}

	contract.Assertf(plug != nil, "unexpected nil language plugin for %s", runtime)

	return &langhost{
		runtime: runtime,
		plug:    plug,
		client:  client,
	}, nil
}

// Checks PULUMI_DEBUG_LANGUAGES environment variable for any overrides for the
// language identified by name. If the user has requested to attach to a live
// language plugin, returns the port number from the env var.
//
// For example, `PULUMI_DEBUG_LANGUAGES=go:12345,dotnet:678` will result in 12345 for go and 678 for dotnet.
func GetLanguageAttachPort(runtime string) (*int, error) {
	var optAttach string

	if languagesEnvVar, has := os.LookupEnv("PULUMI_DEBUG_LANGUAGES"); has {
		for provider := range strings.SplitSeq(languagesEnvVar, ",") {
			parts := strings.SplitN(provider, ":", 2)

			if parts[0] == runtime {
				optAttach = parts[1]
				break
			}
		}
	}

	if optAttach == "" {
		return nil, nil
	}

	port, err := strconv.Atoi(optAttach)
	if err != nil {
		return nil, fmt.Errorf("Expected a numeric port, got %s in PULUMI_DEBUG_LANGUAGES: %w",
			optAttach, err)
	}
	return &port, nil
}

func langRuntimePluginDialOptions(ctx *Context, runtime string) []grpc.DialOption {
	dialOpts := append(
		rpcutil.TracingInterceptorDialOptions(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		rpcutil.GrpcChannelOptions(),
	)
	dialOpts = append(dialOpts, rpcutil.AuthDialOptions(ctx.RunToken())...)

	if ctx.DialOptions != nil {
		metadata := map[string]any{
			"mode": "client",
			"kind": "language",
		}
		if runtime != "" {
			metadata["runtime"] = runtime
		}
		dialOpts = append(dialOpts, ctx.DialOptions(metadata)...)
	}

	return dialOpts
}

func buildArgsForNewPlugin(host Host) ([]string, error) {
	// NOTE: positional argument for the server address must come last
	args := []string{host.ServerAddr()}
	return args, nil
}

func NewLanguageRuntimeClient(runtime string, client pulumirpc.LanguageRuntimeClient) LanguageRuntime {
	return &langhost{
		runtime: runtime,
		client:  client,
	}
}

// GetRequiredPackages computes the complete set of anticipated plugins required by a program.
func (h *langhost) GetRequiredPackages(
	ctx context.Context, info ProgramInfo,
) ([]workspace.PackageDescriptor, []workspace.PackageSpec, error) {
	logging.V(7).Infof("langhost[%v].GetRequiredPackages(%s) executing",
		h.runtime, info)

	minfo, err := info.Marshal()
	if err != nil {
		return nil, nil, err
	}

	resp, err := h.client.GetRequiredPackages(ctx, &pulumirpc.GetRequiredPackagesRequest{
		Info: minfo,
	})
	if err != nil {
		rpcError := rpcerror.Convert(err)
		logging.V(7).Infof("langhost[%v].GetRequiredPackages(%s) failed: err=%v",
			h.runtime, info, rpcError)

		// It's possible this is just an older language host, prior to the emergence of the GetRequiredPackages
		// method.  In such cases, fallback to using GetRequiredPlugins and don't report any parameterized packages.
		if rpcError.Code() == codes.Unimplemented {
			plugins, err := h.getRequiredPlugins(ctx, info)
			if err != nil {
				return nil, nil, err
			}
			packages := make([]workspace.PackageDescriptor, len(plugins))
			for i, plugin := range plugins {
				packages[i] = workspace.PackageDescriptor{
					PluginDescriptor: plugin,
				}
			}
			return packages, nil, nil
		}

		return nil, nil, rpcError
	}

	packageDescriptors := slice.Prealloc[workspace.PackageDescriptor](len(resp.Packages))
	packageSpecs := slice.Prealloc[workspace.PackageSpec](len(resp.Specs))
	for _, info := range resp.Packages {
		var version *semver.Version
		if v := info.GetVersion(); v != "" {
			sv, err := semver.ParseTolerant(v)
			if err != nil {
				return nil, nil, fmt.Errorf("illegal semver returned by language host: %s@%s: %w", info.GetName(), v, err)
			}
			version = &sv
		}
		if !apitype.IsPluginKind(info.Kind) {
			return nil, nil, fmt.Errorf("unrecognized plugin kind: %s", info.Kind)
		}
		unmarshal := func(p *pulumirpc.PackageParameterization) (*workspace.Parameterization, error) {
			if p == nil {
				return nil, nil
			}
			sv, err := semver.ParseTolerant(p.Version)
			if err != nil {
				return nil, fmt.Errorf(
					"illegal semver returned by language host: %s@%s: %w",
					info.GetName(), p.Version, err)
			}
			return &workspace.Parameterization{
				Name:    p.Name,
				Version: sv,
				Value:   p.Value,
			}, nil
		}

		parameterization, err := unmarshal(info.Parameterization)
		if err != nil {
			return nil, nil, err
		}
		extensionParameterization, err := unmarshal(info.Extension)
		if err != nil {
			return nil, nil, err
		}

		packageDescriptors = append(packageDescriptors, workspace.PackageDescriptor{
			PluginDescriptor: workspace.PluginDescriptor{
				Name:              info.Name,
				Kind:              apitype.PluginKind(info.Kind),
				Version:           version,
				PluginDownloadURL: info.Server,
				Checksums:         info.Checksums,
			},
			Parameterization:          parameterization,
			ExtensionParameterization: extensionParameterization,
		})
	}

	for _, spec := range resp.Specs {
		packageSpecs = append(packageSpecs, workspace.PackageSpec{
			Source:            spec.GetSource(),
			Version:           spec.GetVersion(),
			Parameters:        spec.GetParameters(),
			Checksums:         spec.GetChecksums(),
			PluginDownloadURL: spec.GetServer(),
		})
	}

	logging.V(7).Infof("langhost[%v].GetRequiredPackages(%s) success: #versions=%d",
		h.runtime, info, len(packageDescriptors))
	return packageDescriptors, packageSpecs, nil
}

// getRequiredPlugins computes the complete set of anticipated plugins required by a program.
func (h *langhost) getRequiredPlugins(ctx context.Context, info ProgramInfo) ([]workspace.PluginDescriptor, error) {
	logging.V(7).Infof("langhost[%v].GetRequiredPlugins(%s) executing",
		h.runtime, info)

	minfo, err := info.Marshal()
	if err != nil {
		return nil, err
	}

	// this is deprecated and will be removed in a future release, but we use it for backcompat for now until
	// all language hosts are update to GetRequiredPackages.
	resp, err := h.client.GetRequiredPlugins(ctx, &pulumirpc.GetRequiredPluginsRequest{ //nolint:staticcheck
		Project: "deprecated",            //nolint:staticcheck
		Pwd:     info.ProgramDirectory(), //nolint:staticcheck
		Program: info.EntryPoint(),       //nolint:staticcheck
		Info:    minfo,
	})
	if err != nil {
		rpcError := rpcerror.Convert(err)
		logging.V(7).Infof("langhost[%v].GetRequiredPlugins(%s) failed: err=%v",
			h.runtime, info, rpcError)

		// It's possible this is just an older language host, prior to the emergence of the GetRequiredPlugins
		// method.  In such cases, we will silently error (with the above log left behind).
		if rpcError.Code() == codes.Unimplemented {
			return nil, nil
		}

		return nil, rpcError
	}

	results := slice.Prealloc[workspace.PluginDescriptor](len(resp.GetPlugins()))
	for _, info := range resp.GetPlugins() {
		var version *semver.Version
		if v := info.GetVersion(); v != "" {
			sv, err := semver.ParseTolerant(v)
			if err != nil {
				return nil, fmt.Errorf("illegal semver returned by language host: %s@%s: %w", info.GetName(), v, err)
			}
			version = &sv
		}
		if !apitype.IsPluginKind(info.Kind) {
			return nil, fmt.Errorf("unrecognized plugin kind: %s", info.Kind)
		}
		results = append(results, workspace.PluginDescriptor{
			Name:              info.Name,
			Kind:              apitype.PluginKind(info.Kind),
			Version:           version,
			PluginDownloadURL: info.Server,
			Checksums:         info.Checksums,
		})
	}

	logging.V(7).Infof("langhost[%v].GetRequiredPlugins(%s) success: #versions=%d",
		h.runtime, info, len(results))
	return results, nil
}

// Run executes a program in the language runtime for planning or deployment purposes.  If
// info.DryRun is true, the code must not assume that side-effects or final values resulting from
// resource deployments are actually available.  If it is false, on the other hand, a real
// deployment is occurring and it may safely depend on these.
func (h *langhost) Run(ctx context.Context, info RunInfo) (string, bool, error) {
	logging.V(7).Infof("langhost[%v].Run(pwd=%v,%s,#args=%v,proj=%s,stack=%v,#config=%v,dryrun=%v) executing",
		h.runtime, info.Pwd, info.Info, len(info.Args), info.Project, info.Stack, len(info.Config), info.DryRun)
	config := make(map[string]string, len(info.Config))
	for k, v := range info.Config {
		config[k.String()] = v
	}
	configSecretKeys := make([]string, len(info.ConfigSecretKeys))
	for i, k := range info.ConfigSecretKeys {
		configSecretKeys[i] = k.String()
	}

	minfo, err := info.Info.Marshal()
	if err != nil {
		return "", false, err
	}

	resp, err := h.client.Run(ctx, &pulumirpc.RunRequest{
		MonitorAddress:   info.MonitorAddress,
		Pwd:              info.Pwd,
		Program:          info.Info.EntryPoint(), //nolint:staticcheck
		Args:             info.Args,
		Project:          info.Project,
		Stack:            info.Stack,
		Config:           config,
		ConfigSecretKeys: configSecretKeys,
		DryRun:           info.DryRun,
		QueryMode:        info.QueryMode, //nolint:staticcheck
		Parallel:         info.Parallel,
		Organization:     info.Organization,
		Info:             minfo,
		LoaderTarget:     info.LoaderAddress,
		MapperTarget:     info.MapperAddress,
		AttachDebugger:   info.AttachDebugger,
	})
	if err != nil {
		rpcError := rpcerror.Convert(err)
		logging.V(7).Infof("langhost[%v].Run(pwd=%v,%s,...,dryrun=%v) failed: err=%v",
			h.runtime, info.Pwd, info.Info, info.DryRun, rpcError)
		return "", false, rpcError
	}

	progerr := resp.GetError()
	bail := resp.GetBail()
	logging.V(7).Infof("langhost[%v].Run(pwd=%v,%s,...,dryrun=%v) success: progerr=%v, bail=%v",
		h.runtime, info.Pwd, info.Info, info.DryRun, progerr, bail)
	return progerr, bail, nil
}

// GetPluginInfo returns this plugin's information.
func (h *langhost) GetPluginInfo(ctx context.Context) (PluginInfo, error) {
	logging.V(7).Infof("langhost[%v].GetPluginInfo() executing", h.runtime)

	resp, err := h.client.GetPluginInfo(ctx, &emptypb.Empty{})
	if err != nil {
		rpcError := rpcerror.Convert(err)
		logging.V(7).Infof("langhost[%v].GetPluginInfo() failed: err=%v", h.runtime, rpcError)
		return PluginInfo{}, rpcError
	}
	vers := resp.Version

	plugInfo := PluginInfo{}

	if vers != "" {
		sv, err := semver.ParseTolerant(vers)
		if err != nil {
			return PluginInfo{}, err
		}
		plugInfo.Version = &sv
	}

	return plugInfo, nil
}

// Close tears down the underlying plugin RPC connection and process.
func (h *langhost) Close() error {
	if h.plug != nil {
		return h.plug.Close()
	}
	return nil
}

func (h *langhost) InstallDependencies(ctx context.Context, request InstallDependenciesRequest) (
	io.Reader,
	io.Reader,
	<-chan error,
	error,
) {
	logging.V(7).Infof("langhost[%v].InstallDependencies(%s) executing",
		h.runtime, request)

	minfo, err := request.Info.Marshal()
	if err != nil {
		return nil, nil, nil, err
	}

	resp, err := h.client.InstallDependencies(ctx, &pulumirpc.InstallDependenciesRequest{
		Directory:               request.Info.ProgramDirectory(), //nolint:staticcheck
		IsTerminal:              cmdutil.GetGlobalColorization() != colors.Never,
		Info:                    minfo,
		UseLanguageVersionTools: request.UseLanguageVersionTools,
		IsPlugin:                request.IsPlugin,
	})
	if err != nil {
		rpcError := rpcerror.Convert(err)
		logging.V(7).Infof("langhost[%v].InstallDependencies(%s) failed: err=%v",
			h.runtime, request, rpcError)

		// It's possible this is just an older language host, prior to the emergence of the InstallDependencies
		// method.  In such cases, we will silently error (with the above log left behind).
		if rpcError.Code() == codes.Unimplemented {
			return nil, nil, nil, nil
		}

		return nil, nil, nil, rpcError
	}

	outr, outw := io.Pipe()
	errr, errw := io.Pipe()
	done := make(chan error, 1)

	go func() {
		defer close(done)

		for {
			logging.V(10).Infof(
				"langhost[%v].InstallDependencies(%s) waiting for dependency installation messages",
				h.runtime, request,
			)

			msg, err := resp.Recv()
			if err != nil {
				if err == io.EOF {
					contract.IgnoreClose(outw)
					contract.IgnoreClose(errw)

					done <- nil
					break
				}

				rpcError := rpcerror.Convert(err)
				logging.V(7).Infof("langhost[%v].InstallDependencies(%s) failed: %v",
					h.runtime, request, rpcError,
				)

				contract.IgnoreClose(outw)
				contract.IgnoreClose(errw)

				done <- rpcError
				break
			}

			logging.V(10).Infof(
				"langhost[%v].InstallDependencies(%s) got dependency installation response: %v",
				h.runtime, request, msg,
			)

			stdoutLen := len(msg.Stdout)
			if stdoutLen > 0 {
				n, err := outw.Write(msg.Stdout)
				contract.AssertNoErrorf(err, "failed to write to stdout pipe: %v", err)
				contract.Assertf(n == stdoutLen, "wrote fewer bytes (%d) than expected (%d)", n, stdoutLen)
			}

			stderrLen := len(msg.Stderr)
			if stderrLen > 0 {
				n, err := errw.Write(msg.Stderr)
				contract.AssertNoErrorf(err, "failed to write to stderr pipe: %v", err)
				contract.Assertf(n == stderrLen, "wrote fewer bytes (%d) than expected (%d)", n, stderrLen)
			}
		}
	}()

	logging.V(7).Infof("langhost[%v].InstallDependencies(%s) success", h.runtime, request)
	return outr, errr, done, nil
}

func (h *langhost) RuntimeOptionsPrompts(ctx context.Context, info ProgramInfo) ([]RuntimeOptionPrompt, error) {
	logging.V(7).Infof("langhost[%v].RuntimeOptionsPrompts() executing", h.runtime)

	minfo, err := info.Marshal()
	if err != nil {
		return []RuntimeOptionPrompt{}, err
	}

	resp, err := h.client.RuntimeOptionsPrompts(ctx, &pulumirpc.RuntimeOptionsRequest{
		Info: minfo,
	})
	if err != nil {
		if status.Code(err) == codes.Unimplemented {
			logging.V(7).Infof("langhost[%v].RuntimeOptionsPrompts() not implemented, returning no prompts", h.runtime)
			return []RuntimeOptionPrompt{}, nil
		}
		rpcError := rpcerror.Convert(err)
		logging.V(7).Infof("langhost[%v].RuntimeOptionsPrompts() failed: err=%v", h.runtime, rpcError)
		return []RuntimeOptionPrompt{}, rpcError
	}

	prompts := []RuntimeOptionPrompt{}
	for _, prompt := range resp.Prompts {
		newPrompt, err := UnmarshallRuntimeOptionPrompt(prompt)
		if err != nil {
			return []RuntimeOptionPrompt{}, err
		}
		prompts = append(prompts, newPrompt)
	}

	logging.V(7).Infof("langhost[%v].RuntimeOptionsPrompts() success", h.runtime)
	return prompts, nil
}

func (h *langhost) Template(ctx context.Context, info ProgramInfo, projectName tokens.PackageName) error {
	logging.V(7).Infof("langhost[%v].Template() executing", h.runtime)

	minfo, err := info.Marshal()
	if err != nil {
		return err
	}

	_, err = h.client.Template(ctx, &pulumirpc.TemplateRequest{
		Info:        minfo,
		ProjectName: string(projectName),
	})
	if err != nil {
		if status.Code(err) == codes.Unimplemented {
			logging.V(7).Infof("langhost[%v].Template() not implemented", h.runtime)
			return nil
		}
		rpcError := rpcerror.Convert(err)
		logging.V(7).Infof("langhost[%v].Template() failed: err=%v", h.runtime, rpcError)
		return rpcError
	}

	logging.V(7).Infof("langhost[%v].Template() success", h.runtime)
	return nil
}

func (h *langhost) About(ctx context.Context, info ProgramInfo) (AboutInfo, error) {
	logging.V(7).Infof("langhost[%v].About() executing", h.runtime)
	minfo, err := info.Marshal()
	if err != nil {
		return AboutInfo{}, err
	}
	resp, err := h.client.About(ctx, &pulumirpc.AboutRequest{
		Info: minfo,
	})
	if err != nil {
		rpcError := rpcerror.Convert(err)
		logging.V(7).Infof("langhost[%v].About() failed: err=%v", h.runtime, rpcError)

		return AboutInfo{}, rpcError
	}

	result := AboutInfo{
		Executable: resp.Executable,
		Version:    resp.Version,
		Metadata:   resp.Metadata,
	}

	logging.V(7).Infof("langhost[%v].About() success", h.runtime)
	return result, nil
}

func (h *langhost) GetProgramDependencies(
	ctx context.Context, info ProgramInfo, transitiveDependencies bool,
) ([]DependencyInfo, error) {
	prefix := fmt.Sprintf("langhost[%v].GetProgramDependencies(%s)", h.runtime, info.String())
	minfo, err := info.Marshal()
	if err != nil {
		return nil, err
	}

	logging.V(7).Infof("%s executing", prefix)
	resp, err := h.client.GetProgramDependencies(ctx, &pulumirpc.GetProgramDependenciesRequest{
		TransitiveDependencies: transitiveDependencies,
		Info:                   minfo,
	})
	if err != nil {
		rpcError := rpcerror.Convert(err)
		logging.V(7).Infof("%s failed: err=%v", prefix, rpcError)

		return nil, rpcError
	}

	results := slice.Prealloc[DependencyInfo](len(resp.GetDependencies()))
	for _, dep := range resp.GetDependencies() {
		results = append(results, DependencyInfo{
			Name:    dep.Name,
			Version: dep.Version,
		})
	}

	logging.V(7).Infof("%s success: #versions=%d", prefix, len(results))
	return results, nil
}

func (h *langhost) RunPlugin(ctx context.Context, info RunPluginInfo) (
	io.Reader, io.Reader, *promise.Promise[int32], error,
) {
	logging.V(7).Infof("langhost[%v].RunPlugin(%s) executing",
		h.runtime, info.Info.String())

	minfo, err := info.Info.Marshal()
	if err != nil {
		return nil, nil, nil, err
	}

	rctx, kill := context.WithCancel(ctx)

	resp, err := h.client.RunPlugin(rctx, &pulumirpc.RunPluginRequest{
		Pwd:            info.WorkingDirectory,
		Args:           info.Args,
		Env:            info.Env,
		Info:           minfo,
		Kind:           info.Kind,
		AttachDebugger: info.AttachDebugger,
		LoaderTarget:   info.LoaderAddress,
	})
	if err != nil {
		// If there was an error starting the plugin kill the context for this request to ensure any lingering
		// connection terminates.
		kill()
		return nil, nil, nil, err
	}

	outr, outw := io.Pipe()
	errr, errw := io.Pipe()

	cts := &promise.CompletionSource[int32]{}

	go func() {
		for {
			logging.V(10).Infoln("Waiting for plugin message")
			msg, err := resp.Recv()
			if err != nil {
				// If there was an error receiving then signal that the plugin has exited.
				// If err is just EOF then the plugin has exited normally, and we can exitcode 0
				err1 := outw.Close()
				err2 := errw.Close()
				if errors.Is(err, io.EOF) {
					cts.Fulfill(0)
				} else {
					// We need this condition because although `Join` will ignore nil errors it won't return the
					// original error if it's the only one. That is `Join(err, nil, nil) != err`. Because of that our
					// later "is this a grpc error" check doesn't work because it sees a `joinError` instead of a
					// `grpcError`.
					if err1 != nil || err2 != nil {
						err = errors.Join(err, err1, err2)
					}
					cts.Reject(err)
				}
				kill()
				break
			}

			logging.V(10).Infoln("Got plugin response: ", msg)

			if value, ok := msg.Output.(*pulumirpc.RunPluginResponse_Stdout); ok {
				n, err := outw.Write(value.Stdout)
				contract.AssertNoErrorf(err, "failed to write to stdout pipe: %v", err)
				contract.Assertf(n == len(value.Stdout), "wrote fewer bytes (%d) than expected (%d)", n, len(value.Stdout))
			} else if value, ok := msg.Output.(*pulumirpc.RunPluginResponse_Stderr); ok {
				n, err := errw.Write(value.Stderr)
				contract.AssertNoErrorf(err, "failed to write to stderr pipe: %v", err)
				contract.Assertf(n == len(value.Stderr), "wrote fewer bytes (%d) than expected (%d)", n, len(value.Stderr))
			} else if code, ok := msg.Output.(*pulumirpc.RunPluginResponse_Exitcode); ok {
				// If stdout and stderr are empty we've flushed and are returning the exit code
				err1 := outw.Close()
				err2 := errw.Close()
				err = errors.Join(err1, err2)
				if err != nil {
					cts.Reject(err)
				} else {
					cts.Fulfill(code.Exitcode)
				}
				kill()
				break
			}
		}
	}()

	return outr, errr, cts.Promise(), nil
}

func (h *langhost) GenerateProject(
	ctx context.Context, sourceDirectory, targetDirectory, project string, strict bool,
	loaderTarget, mapperTarget string, localDependencies map[string]string,
) (hcl.Diagnostics, error) {
	logging.V(7).Infof("langhost[%v].GenerateProject() executing", h.runtime)
	resp, err := h.client.GenerateProject(ctx, &pulumirpc.GenerateProjectRequest{
		SourceDirectory:   sourceDirectory,
		TargetDirectory:   targetDirectory,
		Project:           project,
		Strict:            strict,
		LoaderTarget:      loaderTarget,
		MapperTarget:      mapperTarget,
		LocalDependencies: localDependencies,
	})
	if err != nil {
		rpcError := rpcerror.Convert(err)
		logging.V(7).Infof("langhost[%v].GenerateProject() failed: err=%v", h.runtime, rpcError)
		return nil, rpcError
	}

	// Translate the rpc diagnostics into hcl.Diagnostics.
	var diags hcl.Diagnostics
	for _, rpcDiag := range resp.Diagnostics {
		diags = append(diags, RPCDiagnosticToHclDiagnostic(rpcDiag))
	}

	logging.V(7).Infof("langhost[%v].GenerateProject() success", h.runtime)
	return diags, nil
}

func (h *langhost) GeneratePackage(
	ctx context.Context,
	directory string, schema string, extraFiles map[string][]byte,
	loaderTarget string, localDependencies map[string]string,
	local bool, pluginChecksums map[string][]byte,
) (hcl.Diagnostics, error) {
	logging.V(7).Infof("langhost[%v].GeneratePackage() executing", h.runtime)
	resp, err := h.client.GeneratePackage(ctx, &pulumirpc.GeneratePackageRequest{
		Directory:         directory,
		Schema:            schema,
		ExtraFiles:        extraFiles,
		LoaderTarget:      loaderTarget,
		LocalDependencies: localDependencies,
		Local:             local,
		PluginChecksums:   pluginChecksums,
	})
	if err != nil {
		rpcError := rpcerror.Convert(err)
		logging.V(7).Infof("langhost[%v].GeneratePackage() failed: err=%v", h.runtime, rpcError)
		return nil, rpcError
	}

	logging.V(7).Infof("langhost[%v].GeneratePackage() success", h.runtime)

	// Translate the rpc diagnostics into hcl.Diagnostics.
	var diags hcl.Diagnostics
	for _, rpcDiag := range resp.Diagnostics {
		diags = append(diags, RPCDiagnosticToHclDiagnostic(rpcDiag))
	}

	return diags, nil
}

func (h *langhost) GenerateProgram(ctx context.Context, program map[string]string, loaderTarget, mapperTarget string,
	strict bool,
) (map[string][]byte, hcl.Diagnostics, error) {
	logging.V(7).Infof("langhost[%v].GenerateProgram() executing", h.runtime)
	resp, err := h.client.GenerateProgram(ctx, &pulumirpc.GenerateProgramRequest{
		Source:       program,
		LoaderTarget: loaderTarget,
		MapperTarget: mapperTarget,
		Strict:       strict,
	})
	if err != nil {
		rpcError := rpcerror.Convert(err)
		logging.V(7).Infof("langhost[%v].GenerateProgram() failed: err=%v", h.runtime, rpcError)
		return nil, nil, rpcError
	}

	// Translate the rpc diagnostics into hcl.Diagnostics.
	var diags hcl.Diagnostics
	for _, rpcDiag := range resp.Diagnostics {
		diags = append(diags, RPCDiagnosticToHclDiagnostic(rpcDiag))
	}

	logging.V(7).Infof("langhost[%v].GenerateProgram() success", h.runtime)
	return resp.Source, diags, nil
}

func (h *langhost) Pack(
	ctx context.Context,
	packageDirectory string, destinationDirectory string,
) (string, error) {
	label := fmt.Sprintf("langhost[%v].Pack(%s, %s)", h.runtime, packageDirectory, destinationDirectory)
	logging.V(7).Infof("%s executing", label)

	// Always send absolute paths to the plugin, as it may be running in a different working directory.
	packageDirectory, err := filepath.Abs(packageDirectory)
	if err != nil {
		return "", err
	}
	destinationDirectory, err = filepath.Abs(destinationDirectory)
	if err != nil {
		return "", err
	}

	req, err := h.client.Pack(ctx, &pulumirpc.PackRequest{
		PackageDirectory:     packageDirectory,
		DestinationDirectory: destinationDirectory,
	})
	if err != nil {
		rpcError := rpcerror.Convert(err)
		logging.V(7).Infof("%s failed: err=%v", label, rpcError)
		return "", rpcError
	}

	logging.V(7).Infof("%s success: artifactPath=%s", label, req.ArtifactPath)
	return req.ArtifactPath, nil
}

func languageHandshake(
	ctx context.Context,
	bin string,
	prefix string,
	conn *grpc.ClientConn,
	req *pulumirpc.LanguageHandshakeRequest,
) (*pulumirpc.LanguageHandshakeResponse, error) {
	client := pulumirpc.NewLanguageRuntimeClient(conn)
	_, err := client.Handshake(ctx, &pulumirpc.LanguageHandshakeRequest{
		EngineAddress:    req.EngineAddress,
		RootDirectory:    req.RootDirectory,
		ProgramDirectory: req.ProgramDirectory,
	})
	if err != nil {
		status, ok := status.FromError(err)
		if ok && status.Code() == codes.Unimplemented {
			// If the language host doesn't implement Handshake, that's fine -- we'll
			// fall back to existing behaviour.
			logging.V(7).Infof("Handshake: not supported by '%v'", bin)
			return nil, nil
		}
		return nil, fmt.Errorf("failed to handshake with '%v': %w", bin, err)
	}

	logging.V(7).Infof("Handshake: success [%v]", bin)
	return &pulumirpc.LanguageHandshakeResponse{}, nil
}

func (h *langhost) Link(
	ctx context.Context, info ProgramInfo, deps []workspace.LinkablePackageDescriptor, loaderTarget string,
) (string, error) {
	label := fmt.Sprintf("langhost[%v].Link(%v, %v)", h.runtime, info, deps)
	logging.V(7).Infof("%s executing", label)

	minfo, err := info.Marshal()
	if err != nil {
		return "", err
	}

	packages := []*pulumirpc.LinkRequest_LinkDependency{}
	for _, dep := range deps {
		version := ""
		if dep.Descriptor.Version != nil {
			version = dep.Descriptor.Version.String()
		}

		var parameterization *pulumirpc.PackageParameterization
		if dep.Descriptor.Parameterization != nil {
			parameterization = &pulumirpc.PackageParameterization{
				Name:    dep.Descriptor.Parameterization.Name,
				Version: dep.Descriptor.Parameterization.Version.String(),
				Value:   dep.Descriptor.Parameterization.Value,
			}
		}

		packages = append(packages, &pulumirpc.LinkRequest_LinkDependency{
			Path: dep.Path,
			Package: &pulumirpc.PackageDependency{
				Name:             dep.Descriptor.Name,
				Version:          version,
				Server:           dep.Descriptor.PluginDownloadURL,
				Kind:             string(dep.Descriptor.Kind),
				Parameterization: parameterization,
			},
		})
	}

	res, err := h.client.Link(ctx, &pulumirpc.LinkRequest{
		Info:         minfo,
		Packages:     packages,
		LoaderTarget: loaderTarget,
	})
	if err != nil {
		rpcError := rpcerror.Convert(err)
		logging.V(7).Infof("%s failed: err=%v", label, rpcError)
		return "", rpcError
	}

	logging.V(7).Infof("%s success", label)
	return res.ImportInstructions, nil
}

func (h *langhost) Cancel(ctx context.Context) error {
	label := fmt.Sprintf("langhost[%v].Cancel()", h.runtime)
	logging.V(7).Infof("%s executing", label)

	_, err := h.client.Cancel(ctx, &emptypb.Empty{})
	if err != nil {
		status, ok := status.FromError(err)
		if ok && status.Code() == codes.Unimplemented {
			if h.plug != nil {
				h.plug.shutdownAcknowledged.Store(true)
			}
			logging.V(7).Infof("%s not implemented by language runtime, skipping", label)
			return nil
		}

		return fmt.Errorf("failed to cancel language runtime: %w", err)
	}

	if h.plug != nil {
		h.plug.shutdownAcknowledged.Store(true)
	}
	logging.V(7).Infof("%s success", label)
	return nil
}
