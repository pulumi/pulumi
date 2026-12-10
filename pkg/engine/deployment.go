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

package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/opentracing/opentracing-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/pulumi/pulumi/pkg/v3/display"
	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"
	resourceanalyzer "github.com/pulumi/pulumi/pkg/v3/resource/analyzer"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/pkg/v3/resource/stack"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

const clientRuntimeName = "client"

// ProjectInfoContext returns information about the current project, including its pwd, main, and plugin context.
//
// host must not be nil and is owned by the caller: it is not closed with the returned context,
// so the caller must close it after closing the context.
func ProjectInfoContext(ctx context.Context, projinfo *Projinfo, host plugin.Host,
	diag, statusDiag diag.Sink, disableProviderPreview bool,
	tracingSpan opentracing.Span, config map[config.Key]string,
	cloudCredentialEnv map[string]string,
) (string, string, *plugin.Context, error) {
	contract.Requiref(projinfo != nil, "projinfo", "must not be nil")
	contract.Requiref(host != nil, "host", "must not be nil")

	// If the package contains an override for the main entrypoint, use it.
	pwd, main, err := projinfo.GetPwdMain()
	if err != nil {
		return "", "", nil, err
	}

	// Create a new context with the OTel span from ctx for trace propagation to plugins.
	// Note that we can't simply pass `ctx` here, because the cancellation for plugins
	// requires that it isn't canceled when the main context is canceled.  See also
	// https://github.com/pulumi/pulumi/pull/20561.
	pluginCtx := context.WithoutCancel(ctx)

	pctx, err := plugin.NewContextWithRoot(pluginCtx, diag, statusDiag, host, pwd, projinfo.Root,
		projinfo.Proj.Runtime.Options(), disableProviderPreview, tracingSpan, projinfo.Proj.Plugins,
		projinfo.Proj.GetPackageSpecs(), config, cloudCredentialEnv)
	if err != nil {
		return "", "", nil, err
	}

	// If the project wants to connect to an existing language runtime, do so now.
	if projinfo.Proj.Runtime.Name() == clientRuntimeName {
		addressValue, ok := projinfo.Proj.Runtime.Options()["address"]
		if !ok {
			return "", "", nil, errors.New("missing address of language runtime service")
		}
		address, ok := addressValue.(string)
		if !ok {
			return "", "", nil, errors.New("address of language runtime service must be a string")
		}
		host, err := connectToLanguageRuntime(pctx, address)
		if err != nil {
			return "", "", nil, err
		}
		pctx.Host = host
	}

	return pwd, main, pctx, nil
}

// newDeploymentContext creates a context for a subsequent deployment. Callers must call Close on the context after the
// associated deployment completes.
func newDeploymentContext(
	ctx context.Context,
	u UpdateInfo,
	opName string,
	parentSpan opentracing.SpanContext,
) (*deploymentContext, error) {
	// Create a root span for the operation
	opts := []opentracing.StartSpanOption{}
	if opName != "" {
		opts = append(opts, opentracing.Tag{Key: "operation", Value: opName})
	}
	if parentSpan != nil {
		opts = append(opts, opentracing.ChildOf(parentSpan))
	}
	tracingSpan := opentracing.StartSpan("pulumi-plan", opts...)

	tracer := otel.Tracer("pulumi-cli")
	var otelOpts []trace.SpanStartOption
	if opName != "" {
		otelOpts = append(otelOpts, trace.WithAttributes(attribute.String("operation", opName)))
	}
	_, otelSpan := cmdutil.StartSpan(ctx, tracer, "pulumi-plan", otelOpts...)

	return &deploymentContext{
		Update:      u,
		TracingSpan: tracingSpan,
		otelSpan:    otelSpan,
	}, nil
}

type deploymentContext struct {
	Update      UpdateInfo       // The update being processed.
	TracingSpan opentracing.Span // An OpenTracing span to parent deployment operations within.
	otelSpan    trace.Span
}

func (ctx *deploymentContext) Close() {
	ctx.TracingSpan.Finish()
	if ctx.otelSpan != nil {
		ctx.otelSpan.End()
	}
}

// deploymentOptions includes a full suite of options for performing a deployment.
type deploymentOptions struct {
	UpdateOptions

	// host is the plugin host for this deployment, built from UpdateOptions.HostFactory by
	// ensureHost. The engine owns it and closes it when the deployment context terminates.
	host plugin.Host

	// SourceFunc is a factory that returns an EvalSource to use during deployment.  This is the thing that
	// creates resources to compare against the current checkpoint state (e.g., by evaluating a program, etc).
	SourceFunc deploymentSourceFunc

	// pluginManager manages plugin installations.
	pluginManager PluginManager

	// true if we should print the DOT file for this deployment.
	DOT bool
	// the channel to write events from the engine to.
	Events eventEmitter
	// the sink to use for diag'ing.
	Diag diag.Sink
	// the sink to use for diag'ing status messages.
	StatusDiag diag.Sink

	// True if this is an import operation.
	isImport bool
	// Resources to import, if this is an import.
	imports []deploy.Import

	// the snippet list persisted before the deployment runs, and the tracker deciding which
	// held-back snippet deletions may be persisted afterwards (see Update)
	snippetsPrePersist []resource.Snippet
	snippetDeletions   *snippetDeletionTracker

	// true if this deployment is (only) a refresh operation. This should not be
	// confused with UpdateOptions.Refresh, which will be true whenever a refresh
	// is happening as part of an operation (e.g. `up --refresh`).
	isRefresh bool

	// true if this deployment is a dry run, such as a preview action or a preview
	// operation preceding e.g. a refresh or destroy.
	DryRun bool

	// true if the resource monitor may accept state migration callbacks for this deployment.
	supportsStateMigrations bool

	// LoadedAnalyzers is populated by loadPolicyPlugins after policy packs are loaded
	// and configured. This is the list that the step generator will run for policy checks.
	LoadedAnalyzers []plugin.Analyzer

	// PolicyExceptions is populated by loadPolicyPlugins with each loaded analyzer's policy exceptions.
	PolicyExceptions map[plugin.Analyzer]resourceanalyzer.PolicyExceptions
}

// deploymentSourceFunc is a callback that will be used to prepare for, and evaluate, the "new" state for a stack.
type deploymentSourceFunc func(
	ctx context.Context,
	client deploy.BackendClient, opts *deploymentOptions, proj *workspace.Project, pwd, main, projectRoot string,
	target *deploy.Target, plugctx *plugin.Context, resourceHooks *deploy.ResourceHooks, panicErrs chan<- error,
) (deploy.Source, error)

// ensureHost builds the deployment's plugin host from opts.HostFactory and stores it on opts.
// The factory is given the engine's event-routed diag sinks and debug context so that plugin
// logs reach the UI; this is why the engine supplies those rather than receiving a fully-built
// host. The lifetime context strips cancellation so a cancelled operation still gets the
// graceful shutdown budget. The engine owns the resulting host and closes it (see newDeployment).
func ensureHost(ctx context.Context, opts *deploymentOptions, span opentracing.Span) error {
	contract.Assertf(opts.HostFactory != nil, "a plugin host factory must be provided")
	debugging := newDebugContext(opts.Events, opts.AttachDebugger)
	h, err := opts.HostFactory(
		opentracing.ContextWithSpan(context.WithoutCancel(ctx), span),
		opts.Diag, opts.StatusDiag, debugging)
	if err != nil {
		return err
	}
	opts.host = h
	return nil
}

type stateMigrationResourceSerializer struct{}

func (stateMigrationResourceSerializer) Serialize(
	ctx context.Context, state *pkgresource.State,
) (apitype.ResourceV3, error) {
	serialized, _, err := stack.SerializeResource(ctx, state, config.NopEncrypter, true /* showSecrets */)
	return serialized, err
}

func (stateMigrationResourceSerializer) Deserialize(state apitype.ResourceV3) (*pkgresource.State, error) {
	return stack.DeserializeResource(state, config.NopDecrypter)
}

// newDeployment creates a new deployment with the given context and options.
func newDeployment(
	ctx *Context,
	info *deploymentContext,
	actions runActions,
	opts *deploymentOptions,
) (*deployment, error) {
	contract.Assertf(info != nil, "a deployment context must be provided")
	contract.Assertf(opts.SourceFunc != nil, "a source factory must be provided")

	// First, load the package metadata and the deployment target in preparation for executing the package's program
	// and creating resources.  This includes fetching its pwd and main overrides.
	proj, target := info.Update.Project, info.Update.Target
	contract.Assertf(proj != nil, "update project cannot be nil")
	contract.Assertf(target != nil, "update target cannot be nil")
	projinfo := &Projinfo{Proj: proj, Root: info.Update.Root}

	// Decrypt the configuration.
	decryptedConfig, err := target.Config.Decrypt(target.Decrypter)
	if err != nil {
		return nil, fmt.Errorf("failed to decrypt config: %w", err)
	}

	panicErrsChannel := make(chan error)

	// Create a context for plugins.
	baseCtx := trace.ContextWithSpan(ctx.Cancel.Base(), info.otelSpan)
	pwd, main, plugctx, err := ProjectInfoContext(baseCtx, projinfo, opts.host,
		opts.Diag, opts.StatusDiag, opts.DisableProviderPreview, info.TracingSpan, decryptedConfig, opts.CloudCredentialEnv)
	if err != nil {
		return nil, err
	}
	plugctx.HintRecorder = opts.HintRecorder

	// Keep the plugin context open until the context is terminated, to allow for graceful provider cancellation.
	go func() {
		<-ctx.Cancel.Terminated()
		contract.IgnoreClose(plugctx)
		contract.IgnoreClose(opts.host)
	}()

	// Set up a goroutine that will signal cancellation to the source if the caller context
	// is cancelled.
	cancelCtx, cancelFunc := context.WithCancel(context.WithoutCancel(baseCtx))
	go deploy.PanicRecovery(panicErrsChannel, func() {
		<-ctx.Cancel.Canceled()
		logging.V(7).Infof("engine.newDeployment(...): received cancellation signal")
		cancelFunc()
	})

	resourceHooks := deploy.NewResourceHooks(plugctx.DialOptions)

	opts.supportsStateMigrations = ctx.SnapshotManagerCapabilities.StateMigrations

	// Now create the state source.  This may issue an error if it can't create the source.  This entails,
	// for example, loading any plugins which will be required to execute a program, among other things.
	source, err := opts.SourceFunc(
		cancelCtx, ctx.BackendClient, opts, proj, pwd, main, projinfo.Root, target, plugctx, resourceHooks, panicErrsChannel)
	if err != nil {
		contract.IgnoreClose(plugctx)
		return nil, err
	}
	if len(opts.Snippets) > 0 && !opts.DryRun {
		if err := persistValidatedSnippets(
			baseCtx, ctx.SnapshotManager, target.Snapshot.Snippets, opts.snippetsPrePersist, plugctx,
		); err != nil {
			contract.IgnoreClose(plugctx)
			return nil, err
		}
	}

	deplOpts := &deploy.Options{
		ParallelDiff:              opts.ParallelDiff,
		DryRun:                    opts.DryRun,
		Parallel:                  opts.Parallel,
		Refresh:                   opts.Refresh,
		RefreshOnly:               opts.isRefresh,
		RefreshProgram:            opts.RefreshProgram,
		DestroyProgram:            opts.DestroyProgram,
		ReplaceTargets:            opts.ReplaceTargets,
		Targets:                   opts.Targets,
		TargetSnippets:            opts.TargetSnippets,
		Excludes:                  opts.Excludes,
		TargetDependents:          opts.TargetDependents,
		ExcludeDependents:         opts.ExcludeDependents,
		UseLegacyDiff:             opts.UseLegacyDiff,
		UseLegacyRefreshDiff:      opts.UseLegacyRefreshDiff,
		DisableResourceReferences: opts.DisableResourceReferences,
		DisableOutputValues:       opts.DisableOutputValues,
		GeneratePlan:              opts.GeneratePlan,
		ContinueOnError:           opts.ContinueOnError,
		IgnoreProtect:             opts.IgnoreProtect,
		Autonamer:                 opts.Autonamer,
		ShowSecrets:               opts.ShowSecrets,
		Analyzers:                 opts.LoadedAnalyzers,
		PolicyExceptions:          opts.PolicyExceptions,
		StateMigrationSerializer:  stateMigrationResourceSerializer{},
	}

	var depl *deploy.Deployment
	if !opts.isImport {
		depl, err = deploy.NewDeployment(
			plugctx, deplOpts, actions, target, target.Snapshot, opts.Plan, source,
			ctx.BackendClient, resourceHooks)
	} else {
		_, defaultProviderInfo, pluginErr := installPlugins(
			cancelCtx,
			proj,
			pwd,
			main,
			target,
			opts,
			plugctx,
			false, /*returnInstallErrors*/
			nil,   /*installTasks*/
		)
		if pluginErr != nil {
			return nil, pluginErr
		}
		for i := range opts.imports {
			imp := &opts.imports[i]
			if imp.Component {
				if imp.ID != "" {
					return nil, fmt.Errorf("import %s cannot specify an ID as it's a component", imp.Name)
				}
			}

			if !imp.Component || imp.Remote {
				_, err := tokens.ParseTypeToken(imp.Type.String())
				if err != nil {
					return nil, fmt.Errorf("import type %q is not a valid resource type token. "+
						"Type tokens must be of the format <package>:<module>:<type> - "+
						"refer to the import section of the provider resource documentation.", imp.Type.String())
				}
			}

			if imp.Provider == "" && (!imp.Component || imp.Remote) {
				if err := completeImportFromDefaultProvider(imp, defaultProviderInfo[imp.Type.Package()]); err != nil {
					return nil, err
				}
			}
		}

		depl, err = deploy.NewImportDeployment(
			plugctx, deplOpts, actions, target, proj.Name, opts.imports)
	}

	if err != nil {
		contract.IgnoreClose(plugctx)
		return nil, err
	}
	return &deployment{
		Ctx:        info,
		Plugctx:    plugctx,
		Deployment: depl,
		Actions:    actions,
		Options:    opts,
		panicErrs:  panicErrsChannel,
	}, nil
}

type deployment struct {
	// deployment context information.
	Ctx *deploymentContext
	// the context containing plugins and their state.
	Plugctx *plugin.Context
	// the deployment created by this command.
	Deployment *deploy.Deployment
	// the actions to run during the deployment.
	Actions runActions
	// the options used while deploying.
	Options *deploymentOptions
	// Channel to collect panic errors from goroutines
	panicErrs chan error
}

// runActions represents a set of actions to run as part of a deployment,
// including callbacks that will be used to emit events at various points in the
// deployment process.
type runActions interface {
	deploy.Events

	Changes() display.ResourceChanges
	MaybeCorrupt() bool
}

// run executes the deployment. It is primarily responsible for handling cancellation.
func (deployment *deployment) run(cancelCtx *Context) (*deploy.Plan, display.ResourceChanges, error) {
	// Create a new context for cancellation and tracing.
	ctx, cancelFunc := context.WithCancel(context.Background())

	// Inject our opentracing span into the context.
	if deployment.Ctx.TracingSpan != nil {
		ctx = opentracing.ContextWithSpan(ctx, deployment.Ctx.TracingSpan)
	}
	if deployment.Ctx.otelSpan != nil {
		ctx = trace.ContextWithSpan(ctx, deployment.Ctx.otelSpan)
	}

	// Emit an appropriate prelude event.
	deployment.Options.Events.preludeEvent(
		deployment.Options.DryRun, deployment.Ctx.Update.Target.Config)

	// Execute the deployment.
	start := time.Now()

	done := make(chan bool)
	var newPlan *deploy.Plan
	var walkError error
	go deploy.PanicRecovery(deployment.panicErrs, func() {
		newPlan, walkError = deployment.Deployment.Execute(ctx)
		close(done)
	})

	// Asynchronously listen for cancellation, and deliver that signal to the deployment.
	go deploy.PanicRecovery(deployment.panicErrs, func() {
		select {
		case <-cancelCtx.Cancel.Canceled():
			// Cancel the deployment's execution context, so it begins to shut down.
			cancelFunc()
		case <-done:
			return
		}
	})

	var err error
	// Wait for the deployment to finish executing or for the user to terminate the run.
	select {
	case err = <-deployment.panicErrs:
		panic(err)
	case <-cancelCtx.Cancel.Terminated():
		err = cancelCtx.Cancel.TerminateErr()

	case <-done:
		err = walkError
	}

	duration := time.Since(start)
	changes := deployment.Actions.Changes()

	// Refresh and Import do not execute Policy Packs.
	policies := map[string]string{}
	if !deployment.Options.isRefresh && !deployment.Options.isImport {
		for _, p := range deployment.Options.RequiredPolicies {
			policies[p.Name()] = p.Version()
		}
		for _, pack := range deployment.Options.LocalPolicyPacks {
			packName := pack.NameForEvents()
			policies[packName] = pack.Version
		}
	}

	// Emit a summary event.
	deployment.Options.Events.summaryEvent(
		deployment.Options.DryRun, deployment.Actions.MaybeCorrupt(), duration, changes, policies,
		apitype.OperationResultFromError(err))

	close(deployment.panicErrs)

	return newPlan, changes, err
}

func (deployment *deployment) Close() error {
	return deployment.Plugctx.Close()
}

func assertSeen(seen map[resource.URN]deploy.Step, step deploy.Step) {
	_, has := seen[step.URN()]
	contract.Assertf(has, "URN '%v' had not been marked as seen", step.URN())
}

func isDefaultProviderStep(step deploy.Step) bool {
	return providers.IsDefaultProvider(step.URN())
}

func checkTargets(targetUrns deploy.UrnTargets, excludeUrns deploy.UrnTargets, snap *deploy.Snapshot) error {
	if !targetUrns.IsConstrained() && !excludeUrns.IsConstrained() {
		return nil
	}
	if snap == nil {
		return errors.New("targets specified, but snapshot was nil")
	}
	urns := map[resource.URN]struct{}{}
	for _, res := range snap.Resources {
		urns[res.URN] = struct{}{}
	}
	for _, target := range targetUrns.Literals() {
		if _, ok := urns[target]; !ok {
			return fmt.Errorf("no resource named '%s' found", target)
		}
	}
	for _, target := range excludeUrns.Literals() {
		if _, ok := urns[target]; !ok {
			return fmt.Errorf("no resource named '%s' found", target)
		}
	}
	return nil
}

// completeImportFromDefaultProvider fills the plugin fields an import without an explicit provider leaves unset from
// the default provider info dpi of its package.
func completeImportFromDefaultProvider(imp *deploy.Import, dpi workspace.PackageDescriptor) error {
	// A plain plugin and a parameterized package can share a name, and dpi then describes the plain plugin, so it
	// must not complete an import of the parameterized package.
	if imp.Parameterization != nil &&
		(dpi.Parameterization == nil || dpi.Name != string(imp.Parameterization.PluginName)) {
		return nil
	}
	if imp.Version == nil {
		imp.Version = dpi.Version
		if dpi.Parameterization != nil {
			imp.Version = &dpi.Parameterization.Version
		}
	}
	if imp.PluginDownloadURL == "" {
		imp.PluginDownloadURL = dpi.PluginDownloadURL
	}
	if imp.PluginChecksums == nil {
		imp.PluginChecksums = dpi.Checksums
	}
	if imp.Parameterization == nil && dpi.Parameterization != nil {
		if dpi.Version == nil {
			return fmt.Errorf("no version specified for provider %q", dpi.Name)
		}
		imp.Parameterization = &deploy.Parameterization{
			PluginName:    tokens.Package(dpi.Name),
			PluginVersion: *dpi.Version,
			Value:         dpi.Parameterization.Value,
		}
	}
	return nil
}
