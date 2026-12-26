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

package deploy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/blang/semver"
	"github.com/google/uuid"
	"github.com/grpc-ecosystem/grpc-opentracing/go/otgrpc"
	opentracing "github.com/opentracing/opentracing-go"
	slicesfx "github.com/pgavlin/fx/v2/slices"
	"go.opentelemetry.io/otel"
	oteltrace "go.opentelemetry.io/otel/trace"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/structpb"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"

	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/providers"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/resourcetracker"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/promise"
	sdkproviders "github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/fsutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/result"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil/rpcerror"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/pulumi/pulumi/sdk/v3/go/propertyprint"
	"github.com/pulumi/pulumi/sdk/v3/go/propertyrpc"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi-internal/gsync"
	interceptors "github.com/pulumi/pulumi/sdk/v3/go/pulumi-internal/rpcdebug"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"

	mapset "github.com/deckarep/golang-set/v2"
)

// EvalRunInfo provides information required to execute and deploy resources within a package.
type EvalRunInfo struct {
	// the package metadata.
	Proj *workspace.Project `json:"proj" yaml:"proj"`
	// the package's working directory.
	Pwd string `json:"pwd" yaml:"pwd"`
	// the path to the program.
	Program string `json:"program" yaml:"program"`
	// the path to the project's directory.
	ProjectRoot string `json:"projectRoot,omitempty" yaml:"projectRoot,omitempty"`
	// any arguments to pass to the package.
	Args []string `json:"args,omitempty" yaml:"args,omitempty"`
	// the target being deployed into.
	Target *Target `json:"target,omitempty" yaml:"target,omitempty"`
}

// EvalRunInfoOptions provides options for configuring an evaluation source.
type EvalSourceOptions struct {
	// true if the evaluation is producing resources for a dry-run/preview.
	DryRun bool
	// the degree of parallelism for resource operations (<=1 for serial).
	Parallel int32
	// true to disable resource reference support.
	DisableResourceReferences bool
	// true to disable output value support.
	DisableOutputValues bool
	// true to not advertise INVOKE_OUTPUT_VALUES on the monitor. Legacy SDKs / test knob for the fallback path.
	DisableInvokeOutputValues bool
	// true to not advertise CALL_OUTPUT_VALUES on the monitor. Legacy SDKs / test knob for the fallback path.
	DisableCallOutputValues bool
	// true to not advertise REGISTER_RESOURCE_OUTPUT_VALUES on the monitor. Legacy SDKs / test knob for the fallback path.
	DisableRegisterResourceOutputValues bool
	// true if this deployment can safely execute and persist state migrations.
	SupportsStateMigrations bool
	// true if the engine should display secrets in diagnostic messages.
	ShowSecrets bool
	// AttachDebugger is the list of things to debug.  This can be "program", "all", "plugins", or "plugin:<plugin-name>".
	AttachDebugger []string
}

// NewEvalSource returns a planning source that fetches resources by evaluating a package with a set of args and
// a confgiuration map.  This evaluation is performed using the given plugin context and may optionally use the
// given plugin host (or the default, if this is nil).  Note that closing the eval source also closes the host.
//
// observer is the per-update registration observer the resource monitor will use to publish RegisterResource
// outputs. It may be nil for callers that don't need cross-source URN coordination; in that case the monitor
// simply does not publish.
func NewEvalSource(
	plugctx *plugin.Context,
	runinfo *EvalRunInfo,
	defaultProviderInfo map[tokens.Package]workspace.PackageDescriptor,
	resourceHooks *ResourceHooks,
	opts EvalSourceOptions,
	panicErrs chan<- error,
	observer *RegistrationObserver,
	runner func(string) *promise.Promise[struct{}],
) Source {
	return &evalSource{
		plugctx:             plugctx,
		runinfo:             runinfo,
		defaultProviderInfo: defaultProviderInfo,
		resourceHooks:       resourceHooks,
		opts:                opts,
		panicErrs:           panicErrs,
		observer:            observer,
		runner:              runner,
	}
}

type evalSource struct {
	plugctx             *plugin.Context                                // the plugin context.
	runinfo             *EvalRunInfo                                   // the directives to use when running the program.
	defaultProviderInfo map[tokens.Package]workspace.PackageDescriptor // the default provider versions for this source.
	resourceHooks       *ResourceHooks                                 // the resource hook registry.
	opts                EvalSourceOptions                              // options for the evaluation source.
	// channel for reporting panics from goroutines
	panicErrs chan<- error

	// observer is the per-update registration observer the resource monitor publishes RegisterResource outputs
	// to. Nil when cross-source URN coordination is not in use.
	observer *RegistrationObserver

	// the function to run the evaluation with.
	runner func(resourceMonitorTarget string) *promise.Promise[struct{}]

	// the span covering the currently-running program evaluation, if any. The resource monitor uses it as the
	// fallback parent for incoming calls that carry no trace context of their own.
	runSpan atomic.Pointer[oteltrace.Span]
}

func (src *evalSource) Close() error {
	return nil
}

// Project is the name of the project being run by this evaluation source.
func (src *evalSource) Project() tokens.PackageName {
	return src.runinfo.Proj.Name
}

// Stack is the name of the stack being targeted by this evaluation source.
func (src *evalSource) Stack() tokens.StackName {
	return src.runinfo.Target.Name
}

// Iterate will spawn an evaluator coroutine and prepare to interact with it on subsequent calls to Next.
func (src *evalSource) Iterate(ctx context.Context, providers ProviderSource) (SourceIterator, error) {
	tracingSpan := opentracing.SpanFromContext(ctx)

	// Decrypt the configuration.
	config, err := src.runinfo.Target.Config.Decrypt(src.runinfo.Target.Decrypter)
	if err != nil {
		return nil, fmt.Errorf("failed to decrypt config: %w", err)
	}

	// Keep track of any config keys that have secure values.
	configSecretKeys := src.runinfo.Target.Config.SecureKeys()

	// First, fire up a resource monitor that will watch for and record resource creation.
	regChan := make(chan *registerResourceEvent)
	regOutChan := make(chan *registerResourceOutputsEvent)
	regReadChan := make(chan *readResourceEvent)
	finChan := make(chan error)
	var finOnce sync.Once
	signalFin := func(err error) {
		finOnce.Do(func() { finChan <- err })
	}
	programComplete := &promise.CompletionSource[struct{}]{}

	mon, err := newResourceMonitor(
		src,
		providers,
		regChan,
		regOutChan,
		regReadChan,
		signalFin,
		programComplete.Promise(),
		config,
		configSecretKeys,
		tracingSpan,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to start resource monitor: %w", err)
	}

	// Create a new iterator with appropriate channels, and gear up to go!
	iter := &evalSourceIterator{
		mon:             mon,
		src:             src,
		regChan:         regChan,
		regOutChan:      regOutChan,
		regReadChan:     regReadChan,
		finChan:         finChan,
		signalFin:       signalFin,
		programComplete: programComplete,
		panicErrs:       src.panicErrs,
	}

	// Now invoke Run in a goroutine.  All subsequent resource creation events will come in over the gRPC channel,
	// and we will pump them through the channel.  If the Run call ultimately fails, we need to propagate the error.
	iter.forkRun(config, configSecretKeys)

	// Finally, return the fresh iterator that the caller can use to take things from here.
	return iter, nil
}

type evalSourceIterator struct {
	mon         *resmon                            // the resource monitor, per iterator.
	src         *evalSource                        // the owning eval source object.
	regChan     chan *registerResourceEvent        // the channel that contains resource registrations.
	regOutChan  chan *registerResourceOutputsEvent // the channel that contains resource completions.
	regReadChan chan *readResourceEvent            // the channel that contains read resource requests.
	// the channel that communicates that no more events will be sent from the program.
	finChan         chan error
	signalFin       func(error)
	programComplete *promise.CompletionSource[struct{}] // the completion source to record program completion.
	done            bool                                // set to true when the evaluation is done.
	aborted         bool                                // set to true when the iterator is aborted.
	panicErrs       chan<- error                        // the channel to send panics to.
}

func (iter *evalSourceIterator) Cancel(ctx context.Context) error {
	// Cancel the monitor and reclaim any associated resources.
	return iter.mon.Cancel(ctx)
}

func (iter *evalSourceIterator) Next() (SourceEvent, error) {
	// if the iterator is aborted, return an error.
	if iter.aborted {
		return nil, result.BailErrorf("EvalSourceIterator aborted")
	}
	// If we are done, quit.
	if iter.done {
		return nil, nil
	}

	// Await the program to compute some more state and then inspect what it has to say.
	select {
	case <-iter.mon.AbortChan():
		iter.aborted = true
		return nil, result.BailErrorf("EvalSourceIterator aborted")
	case reg := <-iter.regChan:
		contract.Assertf(reg != nil, "received a nil registerResourceEvent")
		goal := reg.Goal()
		logging.V(5).Infof("EvalSourceIterator produced a registration: t=%v,name=%v,#props=%v",
			goal.Type, goal.Name, goal.Properties.Len())
		return reg, nil
	case regOut := <-iter.regOutChan:
		contract.Assertf(regOut != nil, "received a nil registerResourceOutputsEvent")
		logging.V(5).Infof("EvalSourceIterator produced a completion: urn=%v,#outs=%v",
			regOut.URN(), regOut.Outputs().Len())
		return regOut, nil
	case read := <-iter.regReadChan:
		contract.Assertf(read != nil, "received a nil readResourceEvent")
		logging.V(5).Infoln("EvalSourceIterator produced a read")
		return read, nil
	case err := <-iter.finChan:
		// If we are finished, we can safely exit.  The contract with the language provider is that this implies
		// that the language runtime has exited and so calling Close on the plugin is fine.
		iter.done = true
		if err != nil {
			if result.IsBail(err) {
				logging.V(5).Infof("EvalSourceIterator ended with bail.")
			} else {
				logging.V(5).Infof("EvalSourceIterator ended with an error: %v", err)
			}
		}
		return nil, err
	}
}

// forkRun performs the evaluation from a distinct goroutine. This function blocks until it's our turn to go.
func (iter *evalSourceIterator) forkRun(
	config map[config.Key]string,
	configSecretKeys []config.Key,
) {
	// Fire up the goroutine to make the RPC invocation against the language runtime.  As this executes, calls
	// to queue things up in the resource channel will occur, and we will serve them concurrently.
	go PanicRecovery(iter.panicErrs, func() {
		_, runSpan := cmdutil.StartSpan(iter.src.plugctx.Base(), otel.Tracer("pulumi-cli"), "run-program")
		iter.src.runSpan.Store(&runSpan)

		// Next, launch the language plugin.
		run := iter.src.runner(iter.mon.Address())

		// Communicate the error, if it exists, or nil if the program exited cleanly.
		_, err := run.Result(context.TODO())

		iter.src.runSpan.Store(nil)
		runSpan.End()

		if err != nil {
			logging.V(5).Infof("Program exited with error: %s", err)
		} else {
			logging.V(5).Infof("Program exited with no error")
		}

		// Signal that the program as exited.
		if err != nil {
			iter.programComplete.Reject(err)
		} else {
			iter.programComplete.Fulfill(struct{}{})
		}
		// Signal that the program will not be generating further events. New
		// SDKs will already have signalled to `iter.finChan` via
		// `SignalAndWaitForShutdown`, but old SDKs signal completion here when
		// they exit.
		iter.signalFin(err)
	})
}

// A transformation function that can be applied to a resource.
type TransformFunction func(
	ctx context.Context,
	name, typ string, custom bool, parent resource.URN,
	props property.Map,
	opts *pulumirpc.ResourceOptions,
) (property.Map, *pulumirpc.ResourceOptions, error)

// A transformation function that can be applied to an invoke.
type TransformInvokeFunction func(
	ctx context.Context, token string, args property.Map,
	opts *pulumirpc.TransformInvokeOptions,
) (property.Map, *pulumirpc.TransformInvokeOptions, error)

// A state migration function that can be applied to the prior state of a resource and the prior state of all
// resources transitively parented to it. oldState is a JSON-encoded array of apitype.ResourceV3 values. The
// returned newState is the transformed array, or nil if the prior state is unchanged. successors maps each URN
// removed from oldState to the URN in newState that assumes its role.
type StateMigrationFunction func(
	ctx context.Context, urn resource.URN, oldState []byte,
) (newState []byte, successors map[resource.URN]resource.URN, err error)

type CallbacksClient struct {
	pulumirpc.CallbacksClient

	conn *grpc.ClientConn
}

func (c *CallbacksClient) Close() error {
	return c.conn.Close()
}

func NewCallbacksClient(conn *grpc.ClientConn) *CallbacksClient {
	return &CallbacksClient{
		CallbacksClient: pulumirpc.NewCallbacksClient(conn),
		conn:            conn,
	}
}

// DialOptions returns dial options to be used for the gRPC client.
type DialOptions func(metadata any) []grpc.DialOption

// The tuple of ProviderRequest and Extension that we save for an extension package in
// `resmon.extensionRefMap`.
type extensionRef struct {
	provider  providers.ProviderRequest
	extension apitype.Extension
}

type pendingStateMigration struct {
	functions []StateMigrationFunction
	aliases   []*pulumirpc.Alias
}

// resmon implements the pulumirpc.ResourceMonitor interface and acts as the gateway between a language runtime's
// evaluation of a program and the internal resource planning and deployment logic.
type resmon struct {
	pulumirpc.UnsafeResourceMonitorServer

	pendingTransforms     map[string][]TransformFunction // pending transformation functions for a constructed resource
	pendingTransformsLock sync.Mutex

	// pending state migrations for a constructed resource
	pendingStateMigrations     map[string]pendingStateMigration
	pendingStateMigrationsLock sync.Mutex

	parents     map[resource.URN]resource.URN // map of child URNs to their parent URNs
	parentsLock sync.Mutex

	registrations resourcetracker.Tracker

	resGoals               map[resource.URN]pkgresource.Goal  // map of seen URNs and their goals.
	resGoalsLock           sync.Mutex                         // locks the resGoals map.
	diagnostics            diag.Sink                          // logger for user-facing messages
	providers              ProviderSource                     // the provider source itself.
	componentProviders     map[resource.URN]map[string]string // which providers component resources used
	componentProvidersLock sync.Mutex                         // which locks the componentProviders map
	defaultProviders       *defaultProviders                  // the default provider manager.
	sourcePositions        *sourcePositions                   // source position manager.
	constructInfo          plugin.ConstructInfo               // information for construct and call calls.
	regChan                chan *registerResourceEvent        // the channel to send resource registrations to.
	regOutChan             chan *registerResourceOutputsEvent // the channel to send resource output registrations to.
	regReadChan            chan *readResourceEvent            // the channel to send resource reads to.
	abortChan              chan bool                          // a channel that can abort iteration of resources.
	cancel                 chan bool                          // a channel that can cancel the server.
	done                   <-chan error                       // a channel that resolves when the server completes.
	// signals that no more events will be sent from the program.
	signalFin           func(error)
	programComplete     *promise.Promise[struct{}] // a promise that resolves when the program has exited.
	waitForShutdownChan chan struct{}              // a channel on which the runtime can wait before shutting down.
	hasWaiter           atomic.Bool                // indicates whether something is waiting on `waitForShutdownChan`.
	opts                EvalSourceOptions          // options for the resource monitor.

	// the working directory for the resources sent to this monitor.
	workingDirectory string

	stackTransformsLock       sync.Mutex
	stackTransforms           []TransformFunction // stack transformation functions
	stackInvokeTransformsLock sync.Mutex
	stackInvokeTransforms     []TransformInvokeFunction // invoke transformation functions
	resourceTransformsLock    sync.Mutex
	resourceTransforms        map[resource.URN][]TransformFunction // option transformation functions per resource
	resourceHooks             *ResourceHooks
	callbacksLock             sync.Mutex
	callbacks                 map[string]*CallbacksClient // callbacks clients per target address
	grpcDialOptions           DialOptions

	packageRefLock sync.RWMutex
	// A map of UUIDs to the description of a provider package they correspond to
	packageRefMap map[string]providers.ProviderRequest

	extensionRefLock sync.RWMutex
	// A map of UUIDs to the provider extension they respond to
	extensionRefMap map[string]extensionRef

	// the organization name for the deployment.
	organization string

	// observer, if non-nil, is the per-update registration observer the monitor publishes RegisterResource
	// outputs to so concurrent sources (e.g. snippet sources) can wait for resources registered by other sources.
	observer *RegistrationObserver
	// componentAliases stashes the alias URNs declared at RegisterResource time for each component
	// resource (custom resources publish to the observer immediately on register, but components defer
	// until RegisterResourceOutputs, by which time the request no longer carries aliases). Read and
	// cleared by the RegisterResourceOutputs publish step. Only populated when observer is non-nil.
	componentAliases     map[resource.URN][]resource.URN
	componentAliasesLock sync.Mutex
}

// newResourceMonitor creates a new resource monitor RPC server.
func newResourceMonitor(
	src *evalSource,
	provs ProviderSource,
	regChan chan *registerResourceEvent,
	regOutChan chan *registerResourceOutputsEvent,
	regReadChan chan *readResourceEvent,
	signalFin func(error),
	programComplete *promise.Promise[struct{}],
	config map[config.Key]string,
	configSecretKeys []config.Key,
	tracingSpan opentracing.Span,
) (*resmon, error) {
	abortChan := make(chan bool)

	// Create our cancellation channel.
	cancel := make(chan bool)

	// Create a new default provider manager.
	d := &defaultProviders{
		defaultProviderInfo: src.defaultProviderInfo,
		providers:           make(map[string]sdkproviders.Reference),
		config:              src.runinfo.Target,
		requests:            make(chan defaultProviderRequest),
		providerRegChan:     regChan,
		cancel:              cancel,
	}

	// New up an engine RPC server.
	resmon := &resmon{
		diagnostics:            src.plugctx.Diag,
		providers:              provs,
		defaultProviders:       d,
		workingDirectory:       src.runinfo.Pwd,
		sourcePositions:        newSourcePositions(src.runinfo.ProjectRoot),
		pendingTransforms:      map[string][]TransformFunction{},
		pendingStateMigrations: map[string]pendingStateMigration{},
		parents:                map[resource.URN]resource.URN{},
		resGoals:               map[resource.URN]pkgresource.Goal{},
		componentProviders:     map[resource.URN]map[string]string{},
		regChan:                regChan,
		regOutChan:             regOutChan,
		regReadChan:            regReadChan,
		abortChan:              abortChan,
		cancel:                 cancel,
		signalFin:              signalFin,
		programComplete:        programComplete,
		waitForShutdownChan:    make(chan struct{}, 1),
		opts:                   src.opts,
		callbacks:              map[string]*CallbacksClient{},
		resourceHooks:          src.resourceHooks,
		resourceTransforms:     map[resource.URN][]TransformFunction{},
		packageRefMap:          map[string]providers.ProviderRequest{},
		extensionRefMap:        map[string]extensionRef{},
		grpcDialOptions:        src.plugctx.DialOptions,
		observer:               src.observer,
		componentAliases:       map[resource.URN][]resource.URN{},
	}

	otelParent := func() oteltrace.Span {
		if s := src.runSpan.Load(); s != nil {
			return *s
		}
		return oteltrace.SpanFromContext(src.plugctx.Base())
	}

	authOpts, err := src.plugctx.AuthServerOptions()
	if err != nil {
		return nil, err
	}

	// Fire up a gRPC server and start listening for incomings.
	handle, err := rpcutil.ServeWithOptions(rpcutil.ServeOptions{
		Cancel: resmon.cancel,
		Init: func(srv *grpc.Server) error {
			pulumirpc.RegisterResourceMonitorServer(srv, resmon)
			return nil
		},
		Options: append(sourceEvalServeOptions(src.plugctx, tracingSpan, otelParent, env.DebugGRPC.Value()), authOpts...),
	})
	if err != nil {
		return nil, err
	}

	resmon.constructInfo = plugin.ConstructInfo{
		Project:          string(src.runinfo.Proj.Name),
		Stack:            src.runinfo.Target.Name.String(),
		Organization:     string(src.runinfo.Target.Organization),
		Config:           config,
		ConfigSecretKeys: configSecretKeys,
		DryRun:           src.opts.DryRun,
		Parallel:         src.opts.Parallel,
		MonitorAddress:   fmt.Sprintf("127.0.0.1:%d", handle.Port),
	}
	resmon.organization = string(src.runinfo.Target.Organization)
	resmon.done = handle.Done

	go d.serve()

	return resmon, nil
}

func (rm *resmon) AbortChan() <-chan bool {
	return rm.abortChan
}

// Get or allocate a new grpc client for the given callback address.
func (rm *resmon) GetCallbacksClient(target string) (*CallbacksClient, error) {
	rm.callbacksLock.Lock()
	defer rm.callbacksLock.Unlock()

	if client, has := rm.callbacks[target]; has {
		return client, nil
	}

	dialOpts := append(
		rpcutil.TracingInterceptorDialOptions(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		rpcutil.GrpcChannelOptions(),
	)
	dialOpts = append(dialOpts, rpcutil.AuthDialOptions(plugin.RunToken())...)
	if rm.grpcDialOptions != nil {
		opts := rm.grpcDialOptions(map[string]any{
			"mode": "client",
			"kind": "callbacks",
		})
		dialOpts = append(dialOpts, opts...)
	}

	conn, err := grpc.NewClient(target, dialOpts...)
	if err != nil {
		return nil, err
	}

	client := NewCallbacksClient(conn)
	rm.callbacks[target] = client
	return client, nil
}

func markErrorAlreadyReported(ctx context.Context, err error) error {
	contract.IgnoreError(grpc.SetTrailer(ctx, metadata.Pairs(plugin.ErrorAlreadyReportedTrailer, "true")))
	return err
}

func monitorShutdownError(ctx context.Context, code codes.Code, message string) error {
	return markErrorAlreadyReported(ctx, rpcerror.New(code, message))
}

// Address returns the address at which the monitor's RPC server may be reached.
func (rm *resmon) Address() string {
	return rm.constructInfo.MonitorAddress
}

// Cancel signals that the engine should be terminated, awaits its termination, and returns any errors that result.
func (rm *resmon) Cancel(ctx context.Context) error {
	// By closing `rm.cancel` we cancel all in flight steps and initiate the
	// graceful shutdown of the server. We won't accept any new connections, but
	// pending connections will be allowed to complete.
	//
	// We need to do this before receiving from `rm.programCompleteChan`,
	// otherwise we may deadlock: For example a `RegisterResource` call will not
	// return to the program until we cancel, and we will never write to
	// `rm.programCompleteChan` unless the program exits.
	close(rm.cancel)
	close(rm.waitForShutdownChan)                   // Signal to the program that we are ready to shutdown ...
	_, programErr := rm.programComplete.Result(ctx) // ... and wait for the program to complete.
	errs := slice.Prealloc[error](2 + len(rm.callbacks))
	errs = append(errs, <-rm.done, programErr)
	for _, client := range rm.callbacks {
		errs = append(errs, client.Close())
	}
	return errors.Join(errs...)
}

func sourceEvalServeOptions(
	ctx *plugin.Context, tracingSpan opentracing.Span, otelParent func() oteltrace.Span, logFile string,
) []grpc.ServerOption {
	serveOpts := rpcutil.TracingServerInterceptorOptionsWithOTelParent(
		tracingSpan,
		otelParent,
		otgrpc.SpanDecorator(decorateResourceSpans),
	)
	if logFile != "" {
		di, err := interceptors.NewDebugInterceptor(interceptors.DebugInterceptorOptions{
			LogFile: logFile,
			Mutex:   ctx.DebugTraceMutex,
		})
		if err != nil {
			// ignoring
			return nil
		}
		metadata := map[string]any{
			"mode": "server",
		}
		serveOpts = append(serveOpts, di.ServerOptions(interceptors.LogOptions{
			Metadata: metadata,
		})...)
	}
	return serveOpts
}

// getProviderReference fetches the provider reference for a resource, read, or invoke from the given package with the
// given unparsed provider reference. If the unparsed provider reference is empty, this function returns a reference
// to the default provider for the indicated package.
func (rm *resmon) getProviderReference(
	ctx context.Context, defaultProviders *defaultProviders, req providers.ProviderRequest, rawProviderRef string,
) (sdkproviders.Reference, error) {
	if rawProviderRef != "" {
		ref, err := sdkproviders.ParseReference(rawProviderRef)
		if err != nil {
			return sdkproviders.Reference{}, fmt.Errorf("could not parse provider reference: %w", err)
		}
		return ref, nil
	}

	ref, err := defaultProviders.getDefaultProviderRef(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			// A provider failure can shut down the monitor while this lookup is still waiting.
			// If the manager's cancel channel is closed, the engine has already reported the failure.
			select {
			case <-defaultProviders.cancel:
				return sdkproviders.Reference{}, markErrorAlreadyReported(ctx, err)
			default:
			}
		}
		return sdkproviders.Reference{}, err
	}
	return ref, nil
}

// getProviderFromSource fetches the provider plugin for a resource, read, or invoke from the given
// package with the given unparsed provider reference. If the unparsed provider reference is empty,
// this function returns the plugin for the indicated package's default provider. If packageRef refers
// to an extension, the returned provider is parameterized with that extension.
func (rm *resmon) getProviderFromSource(
	ctx context.Context, providerSource ProviderSource, defaultProviders *defaultProviders,
	req providers.ProviderRequest, rawProviderRef string, packageRef string,
	token tokens.ModuleMember,
) (plugin.Provider, error) {
	providerRef, err := rm.getProviderReference(ctx, defaultProviders, req, rawProviderRef)
	if err != nil {
		return nil, fmt.Errorf("getProviderFromSource: %w", err)
	} else if sdkproviders.IsDenyDefaultsProvider(providerRef) {
		msg := diag.GetDefaultProviderDenied("Invoke").Message
		return nil, fmt.Errorf(msg, req.Package(), token)
	}

	provider, ok := providerSource.GetProvider(providerRef)
	if !ok {
		return nil, fmt.Errorf("unknown provider '%v' -> '%v'", rawProviderRef, providerRef)
	}
	if err := rm.ensureExtensionParameterized(ctx, providerRef, packageRef); err != nil {
		return nil, err
	}
	return provider, nil
}

func parseProviderRequest(
	pkg tokens.Package, version,
	pluginDownloadURL string, pluginChecksums map[string][]byte,
	parameterization *workspace.Parameterization,
) (providers.ProviderRequest, error) {
	if version == "" {
		logging.V(5).Infof("parseProviderRequest(%s): semver version is the empty string", pkg)
		return providers.NewProviderRequest(pkg, nil, pluginDownloadURL, pluginChecksums, parameterization), nil
	}

	parsedVersion, err := semver.Parse(version)
	if err != nil {
		logging.V(5).Infof("parseProviderRequest(%s, %s): semver version string is invalid: %v", pkg, version, err)
		return providers.ProviderRequest{}, err
	}

	url := strings.TrimSuffix(pluginDownloadURL, "/")

	return providers.NewProviderRequest(pkg, &parsedVersion, url, pluginChecksums, parameterization), nil
}

func (rm *resmon) RegisterPackage(ctx context.Context,
	req *pulumirpc.RegisterPackageRequest,
) (*pulumirpc.RegisterPackageResponse, error) {
	logging.V(5).Infof("ResourceMonitor.RegisterPackage(%v)", req)

	name := tokens.Package(req.Name)
	if name == "" {
		return nil, errors.New("package name is empty")
	}

	// First parse the request into a ProviderRequest
	var version *semver.Version
	if req.Version != "" {
		v, err := semver.Parse(req.Version)
		if err != nil {
			return nil, fmt.Errorf("parse package version %s: %w", req.Version, err)
		}
		version = &v
	}
	// Parse the parameterization
	var parameterization *workspace.Parameterization
	if req.Parameterization != nil {
		parameterizationVersion, err := semver.Parse(req.Parameterization.Version)
		if err != nil {
			return nil, fmt.Errorf("parse parameter version %s: %w", req.Parameterization.Version, err)
		}

		// RegisterPackageRequest keeps all the plugin information in the root fields "name", "version" etc, while the
		// information about the parameterized package is in the "parameterization" field. Internally in the engine, and
		// for resource state we need to flip that around a bit.
		parameterization = &workspace.Parameterization{
			Name:    req.Parameterization.Name,
			Version: parameterizationVersion,
			Value:   req.Parameterization.Value,
		}
	}

	pi := providers.NewProviderRequest(
		tokens.Package(req.Name), version, req.DownloadUrl, req.Checksums,
		parameterization,
	)

	rm.packageRefLock.Lock()
	defer rm.packageRefLock.Unlock()

	// Dedup the ref: extensions key on their (base, extension) content, replacement
	// and plain calls on ProviderRequest.
	if req.Extension != nil {
		extension := apitype.Extension{
			Name:    req.Extension.Name,
			Version: req.Extension.Version,
			Value:   req.Extension.Value,
		}
		ref := hashExtension(extension)

		rm.extensionRefLock.Lock()
		defer rm.extensionRefLock.Unlock()
		if _, already := rm.extensionRefMap[ref]; already {
			logging.V(5).Infof("ResourceMonitor.RegisterPackage(%v) matched %s", req, ref)
			return &pulumirpc.RegisterPackageResponse{Ref: ref}, nil
		}
		rm.extensionRefMap[ref] = extensionRef{pi, extension}

		logging.V(5).Infof("ResourceMonitor.RegisterPackage(%v) created %s", req, ref)
		return &pulumirpc.RegisterPackageResponse{Ref: ref}, nil
	}

	for uuid, candidate := range rm.packageRefMap {
		if reflect.DeepEqual(candidate, pi) {
			logging.V(5).Infof("ResourceMonitor.RegisterPackage(%v) matched %s", req, uuid)
			return &pulumirpc.RegisterPackageResponse{Ref: uuid}, nil
		}
	}
	ref := uuid.New().String()
	rm.packageRefMap[ref] = pi
	logging.V(5).Infof("ResourceMonitor.RegisterPackage(%v) created %s", req, ref)
	return &pulumirpc.RegisterPackageResponse{Ref: ref}, nil
}

// hashExtension produces a stable content-based reference for an extension blob.
// The hash includes Name, Version, and Value so semantically distinct extensions
// never collide.
func hashExtension(ext apitype.Extension) string {
	h := sha256.New()
	h.Write([]byte(ext.Name))
	h.Write([]byte{0})
	h.Write([]byte(ext.Version))
	h.Write([]byte{0})
	h.Write(ext.Value)
	return hex.EncodeToString(h.Sum(nil))
}

// lookupPackageRef returns the provider request for the given package ref,
// holding the read lock for thread safety.
func (rm *resmon) lookupPackageRef(ref string) (providers.ProviderRequest, bool) {
	// First check the package refs
	rm.packageRefLock.RLock()
	req, has := rm.packageRefMap[ref]
	rm.packageRefLock.RUnlock()
	if !has {
		// Try the extension refs
		rm.extensionRefLock.RLock()
		extRef, has := rm.extensionRefMap[ref]
		rm.extensionRefLock.RUnlock()
		return extRef.provider, has
	}
	return req, has
}

// ensureExtensionParameterized parameterizes provider with the extension behind
// packageRef, if packageRef refers to an extension. Regular resources are
// parameterized via the step generator, but remote-component Construct, Invoke
// and Call bypass it — so for those, this is where it happens.
func (rm *resmon) ensureExtensionParameterized(
	ctx context.Context, providerRef sdkproviders.Reference, packageRef string,
) error {
	if packageRef == "" {
		return nil
	}
	rm.extensionRefLock.RLock()
	extRef, isExtension := rm.extensionRefMap[packageRef]
	rm.extensionRefLock.RUnlock()
	if !isExtension {
		return nil
	}
	return rm.providers.ParameterizeExtension(ctx, providerRef, apitype.ExtensionRef(packageRef), extRef.extension)
}

func (rm *resmon) SupportsFeature(ctx context.Context,
	req *pulumirpc.SupportsFeatureRequest,
) (*pulumirpc.SupportsFeatureResponse, error) {
	hasSupport := rm.supportsFeatureID(req.Id)

	logging.V(5).Infof("ResourceMonitor.SupportsFeature(id: %s) = %t", req.Id, hasSupport)

	return &pulumirpc.SupportsFeatureResponse{
		HasSupport: hasSupport,
	}, nil
}

func (rm *resmon) supportsFeatureID(id string) bool {
	// NOTE: DO NOT ADD ANY MORE FEATURES TO THIS LIST
	//
	// Context: https://github.com/pulumi/pulumi-dotnet/pull/88#pullrequestreview-1265714090
	//
	// We shouldn't add any more features to this list, copying strings around codebases is prone to bugs.
	// Rather than adding a new feature here, setup a new SupportsFeatureV2 method, that takes a grpc enum
	// instead. That can then be safely code generated out to each language with no risk of typos.
	//
	// These old features have to stay as is because old engines DO support them, but wouldn't support the new
	// SupportsFeatureV2 method.
	switch id {
	case "secrets":
		return true
	case "resourceReferences":
		return !rm.opts.DisableResourceReferences
	case "outputValues":
		return !rm.opts.DisableOutputValues
	case "registerResourceOutputValues":
		return !rm.opts.DisableRegisterResourceOutputValues
	case "aliasSpecs":
		return true
	case "replacementTrigger":
		return true
	case "deletedWith":
		return true
	case "replaceWith":
		return true
	case "transforms":
		return true
	case "invokeTransforms":
		return true
	case "parameterization":
		// N.B This serves a dual purpose of also indicating that package references are supported.
		return true
	case "resourceHooks":
		return true
	case "errorHooks":
		return true
	case "sendsOptionsToHooks":
		return true
	}
	return false
}

func (rm *resmon) supportedMonitorFeatures() []pulumirpc.ResourceMonitorFeature {
	features := make([]pulumirpc.ResourceMonitorFeature, 0, 11)
	if rm.supportsFeatureID("secrets") {
		features = append(features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_SECRETS)
	}
	if rm.supportsFeatureID("resourceReferences") {
		features = append(features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_RESOURCE_REFERENCES)
	}
	if rm.supportsFeatureID("outputValues") {
		features = append(features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_OUTPUT_VALUES)
	}
	if rm.supportsFeatureID("aliasSpecs") {
		features = append(features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_ALIAS_SPECS)
	}
	if rm.supportsFeatureID("replacementTrigger") {
		features = append(features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_REPLACEMENT_TRIGGER)
	}
	if rm.supportsFeatureID("deletedWith") {
		features = append(features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_DELETED_WITH)
	}
	if rm.supportsFeatureID("replaceWith") {
		features = append(features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_REPLACE_WITH)
	}
	if rm.supportsFeatureID("transforms") {
		features = append(features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_TRANSFORMS)
	}
	if rm.supportsFeatureID("invokeTransforms") {
		features = append(features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_INVOKE_TRANSFORMS)
	}
	if rm.supportsFeatureID("parameterization") {
		features = append(features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_PARAMETERIZATION)
	}
	if rm.supportsFeatureID("resourceHooks") {
		features = append(features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_RESOURCE_HOOKS)
	}
	if rm.supportsFeatureID("errorHooks") {
		features = append(features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_ERROR_HOOKS)
	}
	if rm.supportsFeatureID("sendsOptionsToHooks") {
		features = append(features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_SENDS_OPTIONS_TO_HOOKS)
	}
	if rm.opts.SupportsStateMigrations {
		features = append(features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_STATE_MIGRATIONS)
	}
	features = append(features,
		pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_BYTE_STRING,
		pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_INVOKE_DEPENDS_ON,
		pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_INVOKE_PARENT,
	)
	if !rm.opts.DisableInvokeOutputValues {
		features = append(features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_INVOKE_OUTPUT_VALUES)
	}
	if !rm.opts.DisableCallOutputValues {
		features = append(features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_CALL_OUTPUT_VALUES)
	}
	if !rm.opts.DisableRegisterResourceOutputValues {
		features = append(features,
			pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_REGISTER_RESOURCE_OUTPUT_VALUES)
	}
	return features
}

func (rm *resmon) GetDeploymentInfo(_ context.Context,
	_ *emptypb.Empty,
) (*pulumirpc.DeploymentInfo, error) {
	config := make(map[string]string, len(rm.constructInfo.Config))
	for k, v := range rm.constructInfo.Config {
		config[k.String()] = v
	}

	configSecretKeys := make([]string, len(rm.constructInfo.ConfigSecretKeys))
	for i, k := range rm.constructInfo.ConfigSecretKeys {
		configSecretKeys[i] = k.String()
	}

	return &pulumirpc.DeploymentInfo{
		Project:           rm.constructInfo.Project,
		Stack:             rm.constructInfo.Stack,
		Organization:      rm.organization,
		Config:            config,
		ConfigSecretKeys:  configSecretKeys,
		DryRun:            rm.constructInfo.DryRun,
		Parallel:          rm.constructInfo.Parallel,
		SupportedFeatures: rm.supportedMonitorFeatures(),
	}, nil
}

// Invoke performs an invocation of a member located in a resource provider.
func (rm *resmon) Invoke(
	ctx context.Context, req *pulumirpc.ResourceInvokeRequest,
) (*pulumirpc.ResourceInvokeResponse, error) {
	// Fetch the token.
	tok := tokens.ModuleMember(req.GetTok())

	rawArgs, err := propertyrpc.Unmarshal(req.GetArgs())
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshal %v args: %w", tok, err)
	}
	args, err := plugin.FilterProperties(rawArgs, plugin.FilterOptions{
		KeepUnknowns:     true,
		KeepSecrets:      true,
		KeepResources:    true,
		KeepDependencies: true,
		WorkingDirectory: rm.workingDirectory,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshal %v args: %w", tok, err)
	}

	parent, err := resource.ParseOptionalURN(req.GetParent())
	if err != nil {
		return nil, rpcerror.New(codes.InvalidArgument, fmt.Sprintf("invalid parent URN: %s", err))
	}

	// SDKs resolve the parent's provider themselves. The engine resolves it for a program that sends only the
	// parent, as it does for a resource in RegisterResource.
	provider := req.GetProvider()
	if provider == "" && parent != "" {
		provider = rm.parentProvider(parent, tok.Package())
	}

	opts := &pulumirpc.TransformInvokeOptions{
		Provider:          rm.resolveProvider(provider, nil, parent, tok.Package()),
		Version:           req.GetVersion(),
		PluginDownloadUrl: req.GetPluginDownloadURL(),
		PluginChecksums:   req.GetPluginChecksums(),
	}

	// Lock the invoke transforms and run all of those before loading the provider.
	err = func() error {
		// Function exists to scope the lock
		rm.stackInvokeTransformsLock.Lock()
		defer rm.stackInvokeTransformsLock.Unlock()

		for _, transform := range rm.stackInvokeTransforms {
			newArgs, newOpts, err := transform(ctx, string(tok), args, opts)
			if err != nil {
				return err
			}

			args = newArgs
			opts = newOpts
		}
		return nil
	}()
	if err != nil {
		return nil, err
	}

	// Load up the resource provider if necessary.
	providerReq, err := parseProviderRequest(
		tok.Package(), opts.Version, opts.PluginDownloadUrl, opts.PluginChecksums, nil,
	)
	if err != nil {
		return nil, err
	}

	packageRef := req.GetPackageRef()
	if packageRef != "" {
		var has bool
		providerReq, has = rm.lookupPackageRef(packageRef)
		if !has {
			return nil, fmt.Errorf("unknown provider package '%v'", packageRef)
		}
	}

	prov, err := rm.getProviderFromSource(
		ctx, rm.providers, rm.defaultProviders, providerReq, opts.Provider, packageRef, tok)
	if err != nil {
		return nil, fmt.Errorf("Invoke: %w", err)
	}

	// The invoke must observe the resources it depends on. Dependencies come from two places: an explicit
	// `dependsOn` list on the request (legacy SDKs, and any dependency the SDK deliberately declared), and any
	// OutputValues nested in `args` (new-world SDKs that opt into `INVOKE_OUTPUT_VALUES`). We union both.
	rootSet := mapset.NewThreadUnsafeSet[resource.URN]()
	for _, dep := range req.GetDependsOn() {
		urn, err := resource.ParseURN(dep)
		if err != nil {
			return nil, fmt.Errorf("invalid dependsOn URN %q: %w", dep, err)
		}
		rootSet.Add(urn)
	}
	for _, v := range args.All() {
		addOutputDependencies(rootSet, v)
	}

	if rootSet.Cardinality() > 0 && rm.registrations.HasUnresolved(rootSet) {
		logging.V(5).Infof("ResourceMonitor.Invoke: tok=%v has pending dependencies, returning unknown", tok)
		return &pulumirpc.ResourceInvokeResponse{Unknown: true}, nil
	}

	// Do the invoke and then return the arguments.
	logging.V(5).Infof("ResourceMonitor.Invoke received: tok=%v #args=%v", tok, args.Len())
	resp, err := prov.Invoke(ctx, plugin.InvokeRequest{
		Tok:     tok,
		Args:    args,
		Preview: rm.opts.DryRun,
	})
	if err != nil {
		return nil, fmt.Errorf("invocation of %v returned an error: %w", tok, err)
	}

	// Respect `AcceptResources` unless `tok` is for the built-in `pulumi:pulumi:getResource` function,
	// in which case always keep resources to maintain the original behavior for older SDKs that are not
	// setting the `AccceptResources` flag.
	keepResources := req.GetAcceptResources()
	if tok == "pulumi:pulumi:getResource" {
		keepResources = true
	}

	filteredRet, err := plugin.FilterProperties(resp.Properties, plugin.FilterOptions{
		KeepUnknowns:         true,
		KeepSecrets:          true,
		KeepResources:        keepResources,
		RejectNonUTF8Strings: !req.GetAcceptsByteString(),
		KeepDependencies:     req.GetAcceptOutputValues(),
		WorkingDirectory:     rm.workingDirectory,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal %v return: %w", tok, err)
	}
	mret := propertyrpc.Marshal(filteredRet)
	chkfails := slice.Prealloc[*pulumirpc.CheckFailure](len(resp.Failures))
	for _, failure := range resp.Failures {
		chkfails = append(chkfails, &pulumirpc.CheckFailure{
			Property: string(failure.Property),
			Reason:   failure.Reason,
		})
	}
	return &pulumirpc.ResourceInvokeResponse{Return: mret, Failures: chkfails}, nil
}

// trackSettledResource records the resource a completed registration or read produced, along with its parent so that
// transforms declared on ancestors can be found even when the chain passes through a resource read.
//
// parent and custom are the caller's, not the state's: Construct hands back a state carrying only a URN and outputs, so
// a remote component's own state has neither, and filing it under the empty parent would hide it and everything beneath
// it from a dependency declared on an ancestor. The step generator does not rewrite a goal's parent, so on the paths
// where the state does carry one it is this same value.
//
// The step has finished, but the snapshot manager may still be reading the state, so take its lock to read the id.
func (rm *resmon) trackSettledResource(state *pkgresource.State, parent resource.URN, custom bool) {
	state.Lock.Lock()
	urn, id := state.URN, state.ID
	state.Lock.Unlock()

	rm.parentsLock.Lock()
	rm.parents[urn] = parent
	rm.parentsLock.Unlock()

	rm.registrations.Track(urn, parent, custom, id != "")
}

func configLogValue(cfg map[config.Key]string, secretKeys []config.Key) property.Map {
	secret := make(map[config.Key]struct{}, len(secretKeys))
	for _, k := range secretKeys {
		secret[k] = struct{}{}
	}
	m := make(map[string]property.Value, len(cfg))
	for k, v := range cfg {
		pv := property.New(v)
		_, ok := secret[k]
		pv = pv.WithSecret(ok)
		m[k.String()] = pv
	}
	return property.NewMap(m)
}

// Call dynamically executes a method in the provider associated with a component resource.
func (rm *resmon) Call(ctx context.Context, req *pulumirpc.ResourceCallRequest) (*pulumirpc.CallResponse, error) {
	// Fetch the token and load up the resource provider if necessary.
	tok := tokens.ModuleMember(req.GetTok())

	// In order to allow method calls on *provider resources themselves*, we'll check if the token references a provider
	// type (e.g. pulumi:providers:<package>/<method>). If it does, we need to use that provider resource *both* as the
	// receiver of the method *and* the provider instance that handles the `Call` implementation itself. That is, we
	// *don't* want to e.g. boot up a default provider instance and then call `Call` on it with a `__self__` referencing
	// some explicit provider -- `__self__` and the handling instance must be the same. To this end, if we see a provider
	// token type, we'll build a provider request and reference from the token and `__self__` arguments. If it doesn't,
	// we'll proceed as normal, using the request's provider information to boot an instance.
	var providerReq providers.ProviderRequest
	var rawProviderRef string
	var err error
	if sdkproviders.IsProviderType(tokens.Type(tok)) {
		parts := strings.Split(tok.Name().String(), "/")
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid provider method token %v", tok)
		}

		packageName := tokens.Package(parts[0])
		providerReq, err = parseProviderRequest(
			packageName, req.GetVersion(),
			req.GetPluginDownloadURL(), req.GetPluginChecksums(), nil,
		)

		self, ok := req.GetArgs().Fields["__self__"]
		if !ok {
			return nil, errors.New("missing __self__ argument for provider method call")
		}

		selfFields := self.GetStructValue().Fields
		if selfFields == nil {
			return nil, errors.New("missing __self__ argument properties for provider method call")
		}

		provURN, hasProvURN := self.GetStructValue().Fields["urn"]
		if !hasProvURN {
			return nil, errors.New("missing __self__.urn for provider method call")
		}

		provID, hasProvID := self.GetStructValue().Fields["id"]
		if !hasProvID {
			return nil, errors.New("missing __self__.id for provider method call")
		}

		rawProviderRef = fmt.Sprintf("%s::%s", provURN.GetStringValue(), provID.GetStringValue())
	} else if req.Provider != "" {
		rawProviderRef = req.GetProvider()
	} else {
		// Use the provider information from __self__
		args := req.GetArgs()
		if args == nil {
			args = &structpb.Struct{}
		}

		self, ok := args.Fields["__self__"]
		if ok {
			selfFields := self.GetStructValue().Fields
			if selfFields == nil {
				return nil, errors.New("missing __self__ argument properties for method call")
			}

			urn, has := self.GetStructValue().Fields["urn"]
			if !has {
				return nil, errors.New("missing __self__.urn for method call")
			}

			goal, has := func() (pkgresource.Goal, bool) {
				rm.resGoalsLock.Lock()
				defer rm.resGoalsLock.Unlock()
				g, ok := rm.resGoals[resource.URN(urn.GetStringValue())]
				return g, ok
			}()
			if !has {
				return nil, fmt.Errorf("unknown resource %v", urn.GetStringValue())
			}

			rawProviderRef = goal.Provider
		}

		if rawProviderRef == "" {
			providerReq, err = parseProviderRequest(
				tok.Package(), req.GetVersion(),
				req.GetPluginDownloadURL(), req.GetPluginChecksums(), nil,
			)
		}
	}
	if err != nil {
		return nil, err
	}

	// If we've got a package reference, this takes precedence over any provider request we'd compute.
	packageRef := req.GetPackageRef()
	if packageRef != "" {
		var has bool
		providerReq, has = rm.lookupPackageRef(packageRef)
		if !has {
			return nil, fmt.Errorf("unknown provider package '%v'", packageRef)
		}
	}

	prov, err := rm.getProviderFromSource(
		ctx, rm.providers, rm.defaultProviders, providerReq, rawProviderRef, packageRef, tok)
	if err != nil {
		return nil, err
	}

	rawArgs, err := propertyrpc.Unmarshal(req.GetArgs())
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshal %v args: %w", tok, err)
	}
	args, err := plugin.FilterProperties(rawArgs, plugin.FilterOptions{
		KeepUnknowns:     true,
		KeepSecrets:      true,
		KeepResources:    true,
		KeepDependencies: true,
		WorkingDirectory: rm.workingDirectory,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshal %v args: %w", tok, err)
	}

	argDependencies := map[resource.PropertyKey][]resource.URN{}
	for name, deps := range req.GetArgDependencies() {
		urns := make([]resource.URN, len(deps.Urns))
		for i, urn := range deps.Urns {
			urn, err := resource.ParseURN(urn)
			if err != nil {
				return nil, rpcerror.New(codes.InvalidArgument, fmt.Sprintf("invalid dependency on argument %d URN: %s", i, err))
			}
			urns[i] = urn
		}
		argDependencies[resource.PropertyKey(name)] = urns
	}

	stackTraceHandle := rm.sourcePositions.recordParentRequest(req, &apitype.StackTraceBoundaryV1{
		Kind: apitype.StackTraceBoundaryKindCall,
	})
	defer stackTraceHandle.Release()

	// If we have output values we can add the dependencies from them to the args dependencies map we send to the provider.
	for key, output := range args.All() {
		pk := resource.PropertyKey(key)
		argDependencies[pk] = extendOutputDependencies(argDependencies[pk], output)
	}

	info := plugin.CallInfo{
		Project:          rm.constructInfo.Project,
		Stack:            rm.constructInfo.Stack,
		Config:           rm.constructInfo.Config,
		DryRun:           rm.constructInfo.DryRun,
		Parallel:         rm.constructInfo.Parallel,
		MonitorAddress:   rm.constructInfo.MonitorAddress,
		StackTraceHandle: stackTraceHandle.value,
	}
	options := plugin.CallOptions{
		ArgDependencies: argDependencies,
	}

	// Do the all and then return the arguments.
	loggedInfo := info
	loggedInfo.Config = nil
	logging.V(5).Infof(
		"ResourceMonitor.Call received: tok=%v #args=%v #info=%v config=%v #options=%v",
		tok, args.Len(), loggedInfo, configLogValue(info.Config, rm.constructInfo.ConfigSecretKeys), options,
	)
	ret, err := prov.Call(ctx, plugin.CallRequest{
		Tok:     tok,
		Args:    args,
		Info:    info,
		Options: options,
	})
	if err != nil {
		var rpcError error
		rpcError, ok := rpcerror.FromError(err)
		if !ok {
			rpcError = err
		}

		message := errorToMessage(rpcError, args, rm.opts.ShowSecrets)
		rm.diagnostics.Errorf(diag.GetCallFailedError(), tok, message)

		rm.abortChan <- true
		<-rm.cancel
		return nil, fmt.Errorf("call of %v returned an error: %w", tok, err)
	}

	if ret.ReturnDependencies == nil {
		ret.ReturnDependencies = map[resource.PropertyKey][]resource.URN{}
	}
	for k, v := range ret.Return.All() {
		pk := resource.PropertyKey(k)
		ret.ReturnDependencies[pk] = extendOutputDependencies(ret.ReturnDependencies[pk], v)
	}

	returnDependencies := map[string]*pulumirpc.CallResponse_ReturnDependencies{}
	for name, deps := range ret.ReturnDependencies {
		urns := slice.Cast[string](deps)
		returnDependencies[string(name)] = &pulumirpc.CallResponse_ReturnDependencies{Urns: urns}
	}

	filteredRet, err := plugin.FilterProperties(ret.Return, plugin.FilterOptions{
		KeepUnknowns:         true,
		KeepSecrets:          true,
		KeepResources:        true,
		RejectNonUTF8Strings: !req.GetAcceptsByteString(),
		KeepDependencies:     req.GetAcceptOutputValues(),
		WorkingDirectory:     rm.workingDirectory,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal %v return: %w", tok, err)
	}
	mret := propertyrpc.Marshal(filteredRet)

	chkfails := slice.Prealloc[*pulumirpc.CheckFailure](len(ret.Failures))
	for _, failure := range ret.Failures {
		chkfails = append(chkfails, &pulumirpc.CheckFailure{
			Property: string(failure.Property),
			Reason:   failure.Reason,
		})
	}
	return &pulumirpc.CallResponse{Return: mret, ReturnDependencies: returnDependencies, Failures: chkfails}, nil
}

// ReadResource reads the current state associated with a resource from its provider plugin.
func (rm *resmon) ReadResource(ctx context.Context,
	req *pulumirpc.ReadResourceRequest,
) (*pulumirpc.ReadResourceResponse, error) {
	// Read the basic inputs necessary to identify the plugin.
	t, err := tokens.ParseTypeToken(req.GetType())
	if err != nil {
		return nil, rpcerror.New(codes.InvalidArgument, err.Error())
	}

	name := req.GetName()
	parent, err := resource.ParseOptionalURN(req.GetParent())
	if err != nil {
		return nil, rpcerror.New(codes.InvalidArgument, fmt.Sprintf("invalid parent URN: %s", err))
	}

	provider := req.GetProvider()
	if !sdkproviders.IsProviderType(t) && provider == "" {
		providerReq, err := parseProviderRequest(
			t.Package(), req.GetVersion(),
			req.GetPluginDownloadURL(), req.GetPluginChecksums(), nil,
		)
		if err != nil {
			return nil, err
		}

		packageRef := req.GetPackageRef()
		if packageRef != "" {
			var has bool
			providerReq, has = rm.lookupPackageRef(packageRef)
			if !has {
				return nil, fmt.Errorf("unknown provider package '%v'", packageRef)
			}
		}

		ref, provErr := rm.getProviderReference(ctx, rm.defaultProviders, providerReq, "")
		if provErr != nil {
			return nil, provErr
		} else if sdkproviders.IsDenyDefaultsProvider(ref) {
			msg := diag.GetDefaultProviderDenied("Read").Message
			return nil, fmt.Errorf(msg, req.GetType(), t)
		}
		provider = ref.String()
	}

	id := resource.ID(req.GetId())
	deps := slice.Prealloc[resource.URN](len(req.GetDependencies()))
	for _, depURN := range req.GetDependencies() {
		urn, err := resource.ParseURN(depURN)
		if err != nil {
			return nil, rpcerror.New(codes.InvalidArgument, fmt.Sprintf("invalid dependency: %s", err))
		}
		deps = append(deps, urn)
	}

	rawProps, err := propertyrpc.Unmarshal(req.GetProperties())
	if err != nil {
		return nil, err
	}
	props, err := plugin.FilterProperties(rawProps, plugin.FilterOptions{
		KeepUnknowns:     true,
		KeepSecrets:      true,
		KeepResources:    true,
		WorkingDirectory: rm.workingDirectory,
	})
	if err != nil {
		return nil, err
	}

	additionalSecretOutputs := slice.Cast[resource.PropertyKey](req.GetAdditionalSecretOutputs())

	sourcePosition, stackTrace := rm.sourcePositions.getFromRequest(req)

	event := &readResourceEvent{
		id:                      id,
		name:                    name,
		baseType:                t,
		provider:                provider,
		parent:                  parent,
		props:                   props,
		dependencies:            deps,
		additionalSecretOutputs: additionalSecretOutputs,
		sourcePosition:          sourcePosition,
		stackTrace:              stackTrace,
		done:                    make(chan *ReadResult),
	}
	select {
	case rm.regReadChan <- event:
	case <-rm.cancel:
		logging.V(5).Infof("ResourceMonitor.ReadResource operation canceled, name=%s", name)
		return nil, monitorShutdownError(ctx, codes.Unavailable,
			"resource monitor shut down while sending resource registration")
	}

	// Now block waiting for the operation to finish.
	var result *ReadResult
	select {
	case result = <-event.done:
	case <-rm.cancel:
		logging.V(5).Infof("ResourceMonitor.ReadResource operation canceled, name=%s", name)
		return nil, monitorShutdownError(ctx, codes.Unavailable,
			"resource monitor shut down while waiting on step's done channel")
	}

	contract.Assertf(result != nil, "ReadResource operation returned a nil result")
	// A read always produces an id, so it is never pending, but it can still be an invoke's declared dependency.
	rm.trackSettledResource(result.State, parent, true)

	filteredOutputs, err := plugin.FilterProperties(
		resource.FromResourcePropertyMap(result.State.Outputs),
		plugin.FilterOptions{
			KeepUnknowns:         true,
			KeepSecrets:          req.GetAcceptSecrets(),
			KeepResources:        req.GetAcceptResources(),
			RejectNonUTF8Strings: !req.GetAcceptsByteString(),
			WorkingDirectory:     rm.workingDirectory,
		})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal %s return state: %w", result.State.URN, err)
	}
	marshaled := propertyrpc.Marshal(filteredOutputs)

	reason := pulumirpc.Result_SUCCESS
	if result.Result == ResultStateFailed {
		reason = pulumirpc.Result_FAIL
	}
	return &pulumirpc.ReadResourceResponse{
		Urn:        string(result.State.URN),
		Properties: marshaled,
		Result:     reason,
		Unknown:    result.Unknown,
		Id:         string(result.State.ID),
	}, nil
}

const existsURNPrefix = "__exists__"

var existsURNCounter atomic.Int64

// IsExistsURN reports whether urn is one of the synthetic URNs that ExistsResource passes to a provider's Read.
func IsExistsURN(urn resource.URN) bool {
	return urn.IsValid() && strings.HasPrefix(urn.Name(), existsURNPrefix)
}

func (rm *resmon) ExistsResource(ctx context.Context,
	req *pulumirpc.ExistsResourceRequest,
) (*pulumirpc.ExistsResourceResponse, error) {
	t, err := tokens.ParseTypeToken(req.GetType())
	if err != nil {
		return nil, rpcerror.New(codes.InvalidArgument, err.Error())
	}

	provider := req.GetProvider()
	if !sdkproviders.IsProviderType(t) && provider == "" {
		providerReq, err := parseProviderRequest(
			t.Package(), req.GetVersion(),
			req.GetPluginDownloadURL(), req.GetPluginChecksums(), nil)
		if err != nil {
			return nil, err
		}

		packageRef := req.GetPackageRef()
		if packageRef != "" {
			var has bool
			providerReq, has = rm.lookupPackageRef(packageRef)
			if !has {
				return nil, fmt.Errorf("unknown provider package '%v'", packageRef)
			}
		}

		ref, provErr := rm.getProviderReference(ctx, rm.defaultProviders, providerReq, "")
		if provErr != nil {
			return nil, provErr
		} else if sdkproviders.IsDenyDefaultsProvider(ref) {
			msg := diag.GetDefaultProviderDenied("ExistsResource").Message
			return nil, fmt.Errorf(msg, req.GetType(), t)
		}
		provider = ref.String()
	}

	id := resource.ID(req.GetId())

	rawProps, err := propertyrpc.Unmarshal(req.GetProperties())
	if err != nil {
		return nil, err
	}
	props, err := plugin.FilterProperties(rawProps, plugin.FilterOptions{
		KeepUnknowns:     true,
		KeepSecrets:      true,
		KeepResources:    true,
		WorkingDirectory: rm.workingDirectory,
	})
	if err != nil {
		return nil, err
	}

	// If the ID is unknown (during preview), we can't check existence.
	if id == plugin.UnknownStringValue {
		return &pulumirpc.ExistsResourceResponse{
			Unknown: true,
		}, nil
	}

	// Resolve the provider.
	providerRef, err := sdkproviders.ParseReference(provider)
	if err != nil {
		return nil, fmt.Errorf("invalid provider reference '%v': %w", provider, err)
	}
	prov, ok := rm.providers.GetProvider(providerRef)
	if !ok {
		return nil, fmt.Errorf("unknown provider '%v'", provider)
	}

	// The resource being checked has no logical identity, but the provider protocol's Read requires a URN and name, so
	// we make them up. Providers use the URN's type to pick the resource and the URN itself to attribute log messages;
	// the name is unused. Ideally Read would make the name optional and replace the URN with a "logging context" that
	// says only where diagnostics should go.
	parent, err := resource.ParseOptionalURN(req.GetParent())
	if err != nil {
		return nil, rpcerror.New(codes.InvalidArgument, fmt.Sprintf("invalid parent URN: %s", err))
	}
	parentType := tokens.Type("")
	if parent != "" && parent.QualifiedType() != resource.RootStackType {
		parentType = parent.QualifiedType()
	}
	urn := resource.NewURN(
		tokens.QName(rm.constructInfo.Stack),
		tokens.PackageName(rm.constructInfo.Project),
		parentType, t, fmt.Sprintf("%s%d", existsURNPrefix, existsURNCounter.Add(1)))

	// Call the provider's Read method to check if the resource exists.
	readResult, err := prov.Read(ctx, plugin.ReadRequest{
		URN:    urn,
		Name:   urn.Name(),
		Type:   urn.Type(),
		ID:     id,
		Inputs: props,
	})
	if err != nil {
		return nil, fmt.Errorf("reading resource '%s': %w", id, err)
	}

	// This is a bit of an odd condition, and is intended to handle the case where the provider is configured with
	// unknowns. In that case, the provider will return non-nil but empty outputs.
	if readResult.Outputs != nil && readResult.Outputs.Len() == 0 {
		return &pulumirpc.ExistsResourceResponse{
			Unknown: true,
		}, nil
	}
	return &pulumirpc.ExistsResourceResponse{
		Exists: readResult.Outputs != nil,
	}, nil
}

// Wrap the transform callback so the engine can call the callback server, which will then execute the function.  The
// wrapper takes care of all the necessary marshalling and unmarshalling.
func (rm *resmon) wrapTransformCallback(cb *pulumirpc.Callback) (TransformFunction, error) {
	client, err := rm.GetCallbacksClient(cb.Target)
	if err != nil {
		return nil, err
	}

	token := cb.Token
	return func(
		ctx context.Context, name, typ string, custom bool, parent resource.URN,
		props property.Map, opts *pulumirpc.ResourceOptions,
	) (property.Map, *pulumirpc.ResourceOptions, error) {
		logging.V(5).Infof("Transform: name=%v type=%v custom=%v parent=%v props=%v opts=%v",
			name, typ, custom, parent, props, opts)

		filterOpts := plugin.FilterOptions{
			KeepUnknowns:         true,
			KeepSecrets:          true,
			KeepResources:        true,
			KeepDependencies:     true,
			RejectNonUTF8Strings: !cb.AcceptsByteString,
			WorkingDirectory:     rm.workingDirectory,
		}

		filteredProps, err := plugin.FilterProperties(props, filterOpts)
		if err != nil {
			return property.Map{}, nil, fmt.Errorf("marshaling transform properties: %w", err)
		}
		mprops := propertyrpc.MarshalWithOptions(filteredProps, propertyrpc.MarshalOptions{
			PreferOutputValues: true,
		})

		// Mirror the parent onto options.parent so newer SDKs can read all options (including parent)
		// uniformly from the options message. Older SDKs still read the top-level `parent` field.
		reqOpts := opts
		if reqOpts == nil {
			reqOpts = &pulumirpc.ResourceOptions{}
		}
		if reqOpts.Parent == "" {
			optsCopy := &pulumirpc.ResourceOptions{}
			proto.Merge(optsCopy, reqOpts)
			optsCopy.Parent = string(parent)
			reqOpts = optsCopy
		}

		request, err := proto.Marshal(&pulumirpc.TransformRequest{
			Name:       name,
			Type:       typ,
			Parent:     string(parent),
			Custom:     custom,
			Properties: mprops,
			Options:    reqOpts,
		})
		if err != nil {
			return property.Map{}, nil, fmt.Errorf("marshaling transform request: %w", err)
		}

		resp, err := client.Invoke(ctx, &pulumirpc.CallbackInvokeRequest{
			Token:   token,
			Request: request,
		})
		if err != nil {
			logging.V(5).Infof("transform callback error: %v", err)
			return property.Map{}, nil, err
		}

		var response pulumirpc.TransformResponse
		err = proto.Unmarshal(resp.Response, &response)
		if err != nil {
			return property.Map{}, nil, fmt.Errorf("unmarshaling transform response: %w", err)
		}

		newOpts := opts
		if response.Options != nil {
			newOpts = response.Options
			// Transforms cannot change the parent of a resource — doing so is unsafe because the
			// order transforms run in is determined by the resource's parent chain. An empty
			// options.parent means "unchanged" (for back-compat with SDKs that don't populate it);
			// a non-empty value that differs from the incoming parent is a user mistake. Warn and
			// restore the original parent so the engine proceeds as if the transform hadn't touched it.
			if newOpts.Parent != "" && newOpts.Parent != string(parent) {
				rm.diagnostics.Warningf(diag.Message(parent,
					"transform attempted to change the parent of resource '%s' from '%s' to '%s'; "+
						"transforms cannot change a resource's parent. Use aliases to re-parent a resource instead."),
					name, parent, newOpts.Parent)
				newOpts.Parent = string(parent)
			}
		}

		newProps := props
		if response.Properties != nil {
			rawNew, err := propertyrpc.Unmarshal(response.Properties)
			if err != nil {
				return property.Map{}, nil, fmt.Errorf("unmarshalling transform properties: %w", err)
			}
			newProps, err = plugin.FilterProperties(rawNew, filterOpts)
			if err != nil {
				return property.Map{}, nil, fmt.Errorf("unmarshalling transform properties: %w", err)
			}
		}

		logging.V(5).Infof("Transform: props=%v opts=%v", newProps, newOpts)

		return newProps, newOpts, nil
	}, nil
}

// Wrap the state migration callback so the engine can call the callback server, which will then execute the
// function.  The wrapper takes care of all the necessary marshalling and unmarshalling.
func (rm *resmon) wrapStateMigrationCallback(cb *pulumirpc.Callback) (StateMigrationFunction, error) {
	client, err := rm.GetCallbacksClient(cb.Target)
	if err != nil {
		return nil, err
	}

	token := cb.Token
	return func(ctx context.Context, urn resource.URN, oldState []byte) ([]byte, map[resource.URN]resource.URN, error) {
		logging.V(5).Infof("StateMigration: urn=%v", urn)

		request, err := proto.Marshal(&pulumirpc.StateMigrationRequest{
			Urn:      string(urn),
			OldState: oldState,
		})
		if err != nil {
			return nil, nil, fmt.Errorf("marshaling state migration request: %w", err)
		}

		resp, err := client.Invoke(ctx, &pulumirpc.CallbackInvokeRequest{
			Token:   token,
			Request: request,
		})
		if err != nil {
			logging.V(5).Infof("state migration callback error: %v", err)
			return nil, nil, err
		}

		var response pulumirpc.StateMigrationResponse
		if err := proto.Unmarshal(resp.Response, &response); err != nil {
			return nil, nil, fmt.Errorf("unmarshaling state migration response: %w", err)
		}

		successors := make(map[resource.URN]resource.URN, len(response.Successors))
		for oldURN, newURN := range response.Successors {
			successors[resource.URN(oldURN)] = resource.URN(newURN)
		}
		return response.NewState, successors, nil
	}, nil
}

// Wrap the transform callback so the engine can call the callback server, which will then execute the function.  The
// wrapper takes care of all the necessary marshalling and unmarshalling.
func (rm *resmon) wrapInvokeTransformCallback(cb *pulumirpc.Callback) (TransformInvokeFunction, error) {
	client, err := rm.GetCallbacksClient(cb.Target)
	if err != nil {
		return nil, err
	}

	token := cb.Token
	return func(
		ctx context.Context, invokeToken string,
		args property.Map, opts *pulumirpc.TransformInvokeOptions,
	) (property.Map, *pulumirpc.TransformInvokeOptions, error) {
		logging.V(5).Infof("Invoke transform: token=%v props=%v opts=%v",
			invokeToken, args, opts)

		filterOpts := plugin.FilterOptions{
			KeepUnknowns:         true,
			KeepSecrets:          true,
			KeepResources:        true,
			KeepDependencies:     true,
			RejectNonUTF8Strings: !cb.AcceptsByteString,
			WorkingDirectory:     rm.workingDirectory,
		}

		filteredArgs, err := plugin.FilterProperties(args, filterOpts)
		if err != nil {
			return property.Map{}, nil, err
		}
		mprops := propertyrpc.Marshal(filteredArgs)

		var request []byte
		request, err = proto.Marshal(&pulumirpc.TransformInvokeRequest{
			Token:   invokeToken,
			Args:    mprops,
			Options: opts,
		})
		if err != nil {
			return property.Map{}, nil, fmt.Errorf("marshaling request: %w", err)
		}

		resp, err := client.Invoke(ctx, &pulumirpc.CallbackInvokeRequest{
			Token:   token,
			Request: request,
		})
		if err != nil {
			logging.V(5).Infof("Invoke transform callback error: %v", err)
			return property.Map{}, nil, err
		}

		newOpts := opts
		var newProps property.Map
		var response pulumirpc.TransformInvokeResponse
		err = proto.Unmarshal(resp.Response, &response)
		if err != nil {
			return property.Map{}, nil, fmt.Errorf("unmarshaling response: %w", err)
		}

		if response.Options != nil {
			newOpts = response.Options
		}
		newProps = args
		if response.Args != nil {
			rawNew, err := propertyrpc.Unmarshal(response.Args)
			if err != nil {
				return property.Map{}, nil, err
			}
			newProps, err = plugin.FilterProperties(rawNew, filterOpts)
			if err != nil {
				return property.Map{}, nil, err
			}
		}

		logging.V(5).Infof("Invoke transform: props=%v opts=%v", newProps, newOpts)

		return newProps, newOpts, nil
	}, nil
}

func (rm *resmon) RegisterStackTransform(ctx context.Context, cb *pulumirpc.Callback) (*emptypb.Empty, error) {
	rm.stackTransformsLock.Lock()
	defer rm.stackTransformsLock.Unlock()

	if cb.Target == "" {
		return nil, errors.New("target must be specified")
	}

	wrapped, err := rm.wrapTransformCallback(cb)
	if err != nil {
		return nil, err
	}

	rm.stackTransforms = append(rm.stackTransforms, wrapped)
	return &emptypb.Empty{}, nil
}

func (rm *resmon) RegisterStackInvokeTransform(ctx context.Context, cb *pulumirpc.Callback) (*emptypb.Empty, error) {
	rm.stackInvokeTransformsLock.Lock()
	defer rm.stackInvokeTransformsLock.Unlock()

	if cb.Target == "" {
		return nil, errors.New("target must be specified")
	}

	wrapped, err := rm.wrapInvokeTransformCallback(cb)
	if err != nil {
		return nil, err
	}

	rm.stackInvokeTransforms = append(rm.stackInvokeTransforms, wrapped)
	return &emptypb.Empty{}, nil
}

// SignalAndWaitForShutdown lets the resource monitor know that no more events
// will be generated. This call blocks until the resource monitor is finished,
// which will happen once all the steps have executed. This allows the language
// runtime to stay running and handle callback requests, even after the user
// program has completed. Runtime SDKs should call this after executing the
// user's program. This can only be called once.
func (rm *resmon) SignalAndWaitForShutdown(ctx context.Context, req *emptypb.Empty) (*emptypb.Empty, error) {
	logging.V(6).Infof("SignalAndWaitForShutdown waiting ...")
	if rm.hasWaiter.CompareAndSwap(false, true) {
		rm.signalFin(nil)        // Let the source iterator know there will be no more events ...
		<-rm.waitForShutdownChan // and then wait for the resource monitor to tell us it's done.
	} else {
		return &emptypb.Empty{}, errors.New("Already waiting for shutdown")
	}
	logging.V(6).Infof("SignalAndWaitForShutdown completed")
	return &emptypb.Empty{}, nil
}

// Wrap the resource hook callback so the engine can call the callback server in
// the language runtime, which will then execute the hook. The wrapper takes
// care of all the necessary marshalling and unmarshalling.
func (rm *resmon) wrapResourceHookCallback(name string, cb *pulumirpc.Callback) (ResourceHookFunction, error) {
	client, err := rm.GetCallbacksClient(cb.Target)
	if err != nil {
		return nil, err
	}

	return func(ctx context.Context, urn resource.URN, id resource.ID,
		name string, typ tokens.Type, oldOptions, newOptions *pulumirpc.ResourceOptions,
		newInputs, oldInputs, newOutputs, oldOutputs *property.Map,
	) error {
		logging.V(6).Infof("ResourceHook calling hook %q for urn %s", name, urn)
		var mNewInputs, mOldInputs, mNewOutputs, mOldOutputs *structpb.Struct
		filterOpts := plugin.FilterOptions{
			KeepUnknowns:         true,
			KeepSecrets:          true,
			KeepResources:        true,
			KeepDependencies:     true,
			RejectNonUTF8Strings: !cb.AcceptsByteString,
		}
		if newInputs != nil {
			filtered, err := plugin.FilterProperties(*newInputs, filterOpts)
			if err != nil {
				return fmt.Errorf("marshaling new inputs for resource hook %q: %w", name, err)
			}
			mNewInputs = propertyrpc.Marshal(filtered)
		}
		if oldInputs != nil {
			filtered, err := plugin.FilterProperties(*oldInputs, filterOpts)
			if err != nil {
				return fmt.Errorf("marshaling old inputs for resource hook %q: %w", name, err)
			}
			mOldInputs = propertyrpc.Marshal(filtered)
		}
		if newOutputs != nil {
			filtered, err := plugin.FilterProperties(*newOutputs, filterOpts)
			if err != nil {
				return fmt.Errorf("marshaling new outputs for resource hook %q: %w", name, err)
			}
			mNewOutputs = propertyrpc.Marshal(filtered)
		}
		if oldOutputs != nil {
			filtered, err := plugin.FilterProperties(*oldOutputs, filterOpts)
			if err != nil {
				return fmt.Errorf("marshaling old outputs for resource hook %q: %w", name, err)
			}
			mOldOutputs = propertyrpc.Marshal(filtered)
		}

		reqBytes, err := proto.Marshal(&pulumirpc.ResourceHookRequest{
			Urn:        string(urn),
			Id:         string(id),
			Name:       name,
			Type:       string(typ),
			NewInputs:  mNewInputs,
			OldInputs:  mOldInputs,
			NewOutputs: mNewOutputs,
			OldOutputs: mOldOutputs,
			OldOptions: oldOptions,
			NewOptions: newOptions,
		})
		if err != nil {
			return fmt.Errorf("marshaling resource hook request for %q: %w", name, err)
		}
		resp, err := client.Invoke(ctx, &pulumirpc.CallbackInvokeRequest{
			Token:   cb.Token,
			Request: reqBytes,
		})
		if err != nil {
			logging.V(6).Infof("ResourceHook %q call error: %v", name, err)
			return err
		}
		var response pulumirpc.ResourceHookResponse
		err = proto.Unmarshal(resp.Response, &response)
		if err != nil {
			return fmt.Errorf("unmarshaling resource hook response for %q: %w", name, err)
		}
		logging.V(6).Infof("ResourceHook %s returned %q", name, response.Error)
		if response.Error != "" {
			return errors.New(response.Error)
		}
		return nil
	}, nil
}

func (rm *resmon) RegisterResourceHook(ctx context.Context, req *pulumirpc.RegisterResourceHookRequest) (
	*emptypb.Empty, error,
) {
	logging.V(6).Infof("RegisterResourceHook %q", req.Name)
	wrapped, err := rm.wrapResourceHookCallback(req.Name, req.Callback)
	if err != nil {
		return nil, err
	}
	hook := ResourceHook{
		Name:         req.Name,
		Callback:     wrapped,
		OnDryRun:     req.OnDryRun,
		IgnoreErrors: req.IgnoreErrors,
	}
	err = rm.resourceHooks.RegisterResourceHook(hook)
	return nil, err
}

func (rm *resmon) wrapErrorHookCallback(
	name string, cb *pulumirpc.Callback,
) (ErrorHookFunction, error) {
	client, err := rm.GetCallbacksClient(cb.Target)
	if err != nil {
		return nil, err
	}

	return func(ctx context.Context, urn resource.URN, id resource.ID,
		name string, typ tokens.Type, oldOptions, newOptions *pulumirpc.ResourceOptions,
		newInputs, oldInputs, oldOutputs *property.Map,
		failedOperation string, errorMessages []string,
	) (bool, error) {
		logging.V(6).Infof("ErrorHook calling hook %q for urn %s", name, urn)
		var mNewInputs, mOldInputs, mOldOutputs *structpb.Struct
		filterOpts := plugin.FilterOptions{
			KeepUnknowns:         true,
			KeepSecrets:          true,
			KeepResources:        true,
			KeepDependencies:     true,
			RejectNonUTF8Strings: !cb.AcceptsByteString,
		}
		if newInputs != nil {
			filtered, err := plugin.FilterProperties(*newInputs, filterOpts)
			if err != nil {
				return false, fmt.Errorf("marshaling new inputs for resource error hook %q: %w", name, err)
			}
			mNewInputs = propertyrpc.Marshal(filtered)
		}
		if oldInputs != nil {
			filtered, err := plugin.FilterProperties(*oldInputs, filterOpts)
			if err != nil {
				return false, fmt.Errorf("marshaling old inputs for resource error hook %q: %w", name, err)
			}
			mOldInputs = propertyrpc.Marshal(filtered)
		}
		if oldOutputs != nil {
			filtered, err := plugin.FilterProperties(*oldOutputs, filterOpts)
			if err != nil {
				return false, fmt.Errorf("marshaling old outputs for resource error hook %q: %w", name, err)
			}
			mOldOutputs = propertyrpc.Marshal(filtered)
		}
		reqBytes, err := proto.Marshal(&pulumirpc.ErrorHookRequest{
			Urn:             string(urn),
			Id:              string(id),
			Name:            name,
			Type:            string(typ),
			NewInputs:       mNewInputs,
			OldInputs:       mOldInputs,
			OldOutputs:      mOldOutputs,
			FailedOperation: failedOperation,
			Errors:          errorMessages,
			OldOptions:      oldOptions,
			NewOptions:      newOptions,
		})
		if err != nil {
			return false, fmt.Errorf("marshaling error hook request for %q: %w", name, err)
		}
		resp, err := client.Invoke(ctx, &pulumirpc.CallbackInvokeRequest{
			Token:   cb.Token,
			Request: reqBytes,
		})
		if err != nil {
			logging.V(6).Infof("ErrorHook %q call error: %v", name, err)
			return false, err
		}
		var response pulumirpc.ErrorHookResponse
		err = proto.Unmarshal(resp.Response, &response)
		if err != nil {
			return false, fmt.Errorf("unmarshaling error hook response for %q: %w", name, err)
		}
		logging.V(6).Infof("ErrorHook %s returned %q, retry=%v", name, response.Error, response.Retry)
		if response.Error != "" {
			return false, errors.New(response.Error)
		}
		return response.Retry, nil
	}, nil
}

func (rm *resmon) RegisterErrorHook(
	ctx context.Context, req *pulumirpc.RegisterErrorHookRequest,
) (*emptypb.Empty, error) {
	logging.V(6).Infof("RegisterErrorHook %q", req.Name)
	wrapped, err := rm.wrapErrorHookCallback(req.Name, req.Callback)
	if err != nil {
		return nil, err
	}
	hook := ErrorHook{
		Name:     req.Name,
		Callback: wrapped,
	}
	err = rm.resourceHooks.RegisterErrorHook(hook)
	return nil, err
}

// inheritFromParent returns a new goal that inherits from the given parent goal.
// Currently only inherits DeletedWith, Protect, RetainOnDelete, and Provider from parent.
func inheritFromParent(child *pulumirpc.RegisterResourceRequest, parent pkgresource.Goal) {
	if child.DeletedWith == "" {
		child.DeletedWith = string(parent.DeletedWith)
	}
	if child.Protect == nil {
		child.Protect = parent.Protect
	}
	if child.RetainOnDelete == nil {
		child.RetainOnDelete = parent.RetainOnDelete
	}
	if child.Provider == "" {
		// We only inherit the provider if it matches our package, or we're a non-remote component resource.
		ref, err := sdkproviders.ParseReference(parent.Provider)
		if (!child.Remote && !child.Custom) ||
			(err == nil && ref.URN().Type().Name() == tokens.TypeName(tokens.Type(child.Type).Package())) {
			child.Provider = parent.Provider
		}
	}
}

type stackTrace = []pkgresource.StackFrame

type parentStackTrace struct {
	frames   stackTrace
	boundary *apitype.StackTraceBoundaryV1
}

type sourcePositions struct {
	projectRoot string
	// projectRoot can contain symlinks. Cache the resolved root so we can
	// recognize SDK source paths that already use the resolved directory.
	resolvedProjectRoot string

	stackTraces gsync.Map[string, parentStackTrace]
}

func newSourcePositions(projectRoot string) *sourcePositions {
	if projectRoot == "" {
		projectRoot = "/"
	} else {
		contract.Assertf(filepath.IsAbs(projectRoot), "projectRoot is not an absolute path")
		projectRoot = filepath.Clean(projectRoot)
	}
	positions := &sourcePositions{projectRoot: projectRoot}
	if resolved, err := filepath.EvalSymlinks(projectRoot); err == nil && resolved != projectRoot {
		positions.resolvedProjectRoot = resolved
	}
	return positions
}

func (s *sourcePositions) parseSourcePosition(raw *pulumirpc.SourcePosition) (string, error) {
	if raw == nil {
		return "", nil
	}

	if raw.Line < 0 {
		return "", fmt.Errorf("invalid line number %v", raw.Line)
	}

	col := ""
	if raw.Column != 0 {
		if raw.Column < 0 {
			return "", fmt.Errorf("invalid column number %v", raw.Column)
		}
		col = "," + strconv.FormatInt(int64(raw.Column), 10)
	}

	posURL, err := url.Parse(raw.Uri)
	if err != nil {
		return "", err
	}
	if posURL.Scheme != "file" {
		return "", fmt.Errorf("unrecognized scheme %q", posURL.Scheme)
	}

	sourcePath := posURL.Path
	if posURL.Host == "" {
		sourcePath = fsutil.NormalizeFileURLPath(sourcePath)
	}
	file := filepath.FromSlash(sourcePath)
	if !filepath.IsAbs(file) {
		return "", errors.New("source positions must include absolute paths")
	}
	rel, err := filepath.Rel(s.projectRoot, file)
	if s.resolvedProjectRoot != "" && (err != nil || !filepath.IsLocal(rel)) {
		if resolvedRel, resolvedErr := filepath.Rel(s.resolvedProjectRoot, file); resolvedErr == nil &&
			filepath.IsLocal(resolvedRel) {
			rel, err = resolvedRel, nil
		}
	}
	if err != nil {
		return "", fmt.Errorf("making relative path: %w", err)
	}

	posURL.Scheme = "project"
	posURL.Path = "/" + filepath.ToSlash(rel)
	posURL.Fragment = fmt.Sprintf("%v%s", raw.Line, col)

	return posURL.String(), nil
}

func (s *sourcePositions) newStackTrace(raw *pulumirpc.StackTrace) stackTrace {
	if raw == nil {
		return nil
	}

	return slice.Map(raw.Frames, func(f *pulumirpc.StackFrame) pkgresource.StackFrame {
		pc, err := s.parseSourcePosition(f.GetPc())
		if err != nil {
			logging.V(5).Infof("failed to parse frame source position %#v: %v", f.GetPc(), err)
			pc = ""
		}
		return pkgresource.StackFrame{
			SourcePosition: pc, Module: f.GetModule(), Origin: apitype.StackFrameOrigin(f.GetOrigin()),
		}
	})
}

// Allow getFromRequest to accept any gRPC request that has a source position (ReadResourceRequest,
// RegisterResourceRequest, ResourceInvokeRequest, and CallRequest).
type hasSourcePosition interface {
	GetSourcePosition() *pulumirpc.SourcePosition
	GetStackTrace() *pulumirpc.StackTrace
}

type hasParentStackTraceHandle interface {
	GetParentStackTraceHandle() string
}

type stackHandle struct {
	sourcePositions *sourcePositions
	value           string
}

func (s stackHandle) Release() {
	if s.sourcePositions != nil {
		s.sourcePositions.stackTraces.Delete(s.value)
	}
}

// recordParentRequest fetches position information from an incoming request. If the request contains a stack trace
// or a source position, the resulting stack trace is associated with a handle to be passed along to other requests.
func (s *sourcePositions) recordParentRequest(
	req hasSourcePosition, boundary *apitype.StackTraceBoundaryV1,
) stackHandle {
	pos, stack := s.getFromRequest(req)
	if len(stack) == 0 {
		if pos == "" {
			return stackHandle{}
		}
		stack = stackTrace{{
			SourcePosition: pos,
			Boundary: &apitype.StackTraceBoundaryV1{
				Kind: apitype.StackTraceBoundaryKindProgram, CallSite: pos,
			},
		}}
	}

	value := uuid.New().String()
	if _, exists := s.stackTraces.LoadOrStore(value, parentStackTrace{frames: stack, boundary: boundary}); exists {
		logging.V(5).Infof("stack cookie collision for key %v", value)
		return stackHandle{}
	}

	return stackHandle{sourcePositions: s, value: value}
}

// getFromRequest returns any source position information from an incoming request.
func (s *sourcePositions) getFromRequest(req hasSourcePosition) (string, stackTrace) {
	pos, err := s.parseSourcePosition(req.GetSourcePosition())
	if err != nil {
		logging.V(5).Infof("parsing source position %#v: %v", req.GetSourcePosition(), err)
		return "", nil
	}
	stack := s.newStackTrace(req.GetStackTrace())
	if req, ok := req.(hasParentStackTraceHandle); ok {
		if handle := req.GetParentStackTraceHandle(); handle != "" {
			if parent, ok := s.stackTraces.Load(handle); ok {
				if len(stack) == 0 {
					stack = stackTrace{{SourcePosition: pos}}
				}
				boundary := *parent.boundary
				boundary.CallSite = pos
				stack[0].Boundary = &boundary
				newStack := make(stackTrace, 0, len(parent.frames)+len(stack))
				newStack = append(newStack, stack...)
				newStack = append(newStack, parent.frames...)
				stack = newStack
			}
		}
	}
	if len(stack) > 0 && stack[0].Boundary == nil {
		stack[0].Boundary = &apitype.StackTraceBoundaryV1{Kind: apitype.StackTraceBoundaryKindProgram, CallSite: pos}
	}
	return pos, stack
}

// requestFromNodeJS returns true if the request is coming from a Node.js language runtime
// or SDK. This is determined by checking if the request has a "pulumi-runtime" metadata
// header with a value of "nodejs". If no "pulumi-runtime" header is present, then it
// checks if the request has a "user-agent" metadata header that has a value that starts
// with "grpc-node-js/".
func requestFromNodeJS(ctx context.Context) bool {
	if md, hasMetadata := metadata.FromIncomingContext(ctx); hasMetadata {
		// Check for the "pulumi-runtime" header first.
		// We'll always respect this header value when present.
		if runtime, ok := md["pulumi-runtime"]; ok {
			return len(runtime) == 1 && runtime[0] == "nodejs"
		}
		// Otherwise, check the "user-agent" header.
		if ua, ok := md["user-agent"]; ok {
			return len(ua) == 1 && strings.HasPrefix(ua[0], "grpc-node-js/")
		}
	}
	return false
}

// transformAliasForNodeJSCompat transforms the alias from the legacy Node.js values to properly specified values.
func transformAliasForNodeJSCompat(alias *pulumirpc.Alias) *pulumirpc.Alias {
	switch a := alias.Alias.(type) {
	case *pulumirpc.Alias_Spec_:
		// The original implementation in the Node.js SDK did not specify aliases correctly:
		//
		// - It did not set NoParent when it should have, but instead set Parent to empty.
		// - It set NoParent to true and left Parent empty when both the alias and resource had no Parent specified.
		//
		// To maintain compatibility with such versions of the Node.js SDK, we transform these incorrectly
		// specified aliases into properly specified ones that work with this implementation of the engine:
		//
		// - { Parent: "", NoParent: false } -> { Parent: "", NoParent: true }
		// - { Parent: "", NoParent: true }  -> { Parent: "", NoParent: false }
		spec := &pulumirpc.Alias_Spec{
			Name:    a.Spec.Name,
			Type:    a.Spec.Type,
			Stack:   a.Spec.Stack,
			Project: a.Spec.Project,
		}

		switch p := a.Spec.Parent.(type) {
		case *pulumirpc.Alias_Spec_ParentUrn:
			if p.ParentUrn == "" {
				spec.Parent = &pulumirpc.Alias_Spec_NoParent{NoParent: true}
			} else {
				spec.Parent = p
			}
		case *pulumirpc.Alias_Spec_NoParent:
			if p.NoParent {
				spec.Parent = nil
			} else {
				spec.Parent = p
			}
		default:
			spec.Parent = &pulumirpc.Alias_Spec_NoParent{NoParent: true}
		}

		return &pulumirpc.Alias{
			Alias: &pulumirpc.Alias_Spec_{
				Spec: spec,
			},
		}
	}

	return alias
}

// parentProvider returns the explicit provider of a custom parent when that provider serves pkg. It
// ignores a default provider, because the invoke's own version selects its default provider.
func (rm *resmon) parentProvider(parent resource.URN, pkg tokens.Package) string {
	rm.resGoalsLock.Lock()
	goal, ok := rm.resGoals[parent]
	rm.resGoalsLock.Unlock()
	if !ok {
		return ""
	}
	ref, err := sdkproviders.ParseReference(goal.Provider)
	if err != nil || sdkproviders.IsDefaultProvider(ref.URN()) ||
		ref.URN().Type().Name() != tokens.TypeName(pkg) {
		return ""
	}
	return goal.Provider
}

func (rm *resmon) resolveProvider(
	provider string, providers map[string]string, parent resource.URN, pkg tokens.Package,
) string {
	if provider != "" {
		return provider
	}
	if prov, ok := providers[string(pkg)]; ok {
		return prov
	}
	if parent != "" {
		rm.componentProvidersLock.Lock()
		defer rm.componentProvidersLock.Unlock()
		if parentsProvider, ok := rm.componentProviders[parent]; ok {
			if prov, ok := parentsProvider[string(pkg)]; ok {
				return prov
			}
		}
	}
	return ""
}

// Turn the GRPC status into a message, which can later be logged.  Currently we only support a subset
// of the possible details types, which can be expanded later.  If the details type is not recognized, we
// still return the message, but will leave out the details.  This will allow us to be forward compatible
// when new details types are added.  Secret input values are redacted unless showSecrets is set.
func errorToMessage(err error, inputs property.Map, showSecrets bool) string {
	switch e := err.(type) {
	case *rpcerror.Error:
		message := e.Message()
		if e.Cause() != nil {
			message = fmt.Sprintf("%v: %v", message, e.Cause().Message())
		}
		if len(e.InputPropertiesErrors()) > 0 {
			props := property.New(inputs)
			for _, propertyError := range e.InputPropertiesErrors() {
				var propertyPath property.Path
				e := propertyPath.UnmarshalText([]byte(propertyError.PropertyPath))
				if e == nil {
					value, err := propertyPath.Get(props)
					if err == nil {
						var render strings.Builder
						err = propertyprint.Value(&render, value, showSecrets)
						if err == nil {
							message = fmt.Sprintf("%v\n\t\t- property %v with value %v has a problem: %v",
								message, propertyError.PropertyPath, render.String(), propertyError.Reason)
							continue
						}
					}
				}
				message = fmt.Sprintf("%v\n\t\t- property %v has a problem: %v",
					message, propertyError.PropertyPath, propertyError.Reason)
			}
		}
		return message
	default:
		return err.Error()
	}
}

// RegisterResource is invoked by a language process when a new resource has been allocated.
func (rm *resmon) RegisterResource(ctx context.Context,
	req *pulumirpc.RegisterResourceRequest,
) (*pulumirpc.RegisterResourceResponse, error) {
	if len(req.GetStateMigrations()) > 0 && !rm.opts.SupportsStateMigrations {
		return nil, rpcerror.New(codes.FailedPrecondition,
			"state migrations are not supported by this deployment")
	}

	// Communicate the type, name, and object information to the iterator that is awaiting us.
	name := req.GetName()
	custom := req.GetCustom()
	remote := req.GetRemote()
	parent, err := resource.ParseOptionalURN(req.GetParent())
	if err != nil {
		return nil, rpcerror.New(codes.InvalidArgument, fmt.Sprintf("invalid parent URN: %s", err))
	}

	defer rm.registrations.MarkInFlight(parent)()

	if parent != "" {
		rm.resGoalsLock.Lock()
		parentGoal, ok := rm.resGoals[parent]
		if ok {
			inheritFromParent(req, parentGoal)
		}
		rm.resGoalsLock.Unlock()
	}

	// Custom resources must have a three-part type so that we can 1) identify if they are providers and 2) retrieve the
	// provider responsible for managing a particular resource (based on the type's Package).
	var t tokens.Type
	if custom || remote {
		t, err = tokens.ParseTypeToken(req.GetType())
		if err != nil {
			return nil, rpcerror.New(codes.InvalidArgument, err.Error())
		}
	} else {
		// Component resources may have any format type.
		t = tokens.Type(req.GetType())
	}

	label := fmt.Sprintf("ResourceMonitor.RegisterResource(%s,%s)", t, name)

	// Validate that envVarMappings is only used on provider resources.
	if len(req.GetEnvVarMappings()) > 0 && !sdkproviders.IsProviderType(t) {
		return nil, rpcerror.New(codes.InvalidArgument,
			"envVarMappings can only be used with provider resources")
	}

	// We need to build the full alias spec list here, so we can pass it to transforms.
	aliases := []*pulumirpc.Alias{}
	for _, aliasURN := range req.GetAliasURNs() {
		aliases = append(aliases, &pulumirpc.Alias{Alias: &pulumirpc.Alias_Urn{Urn: aliasURN}})
	}

	// We assume aliases are properly specified. However, if a request hasn't explicitly
	// indicated that it is using properly specified aliases and the request is coming
	// from Node.js, transform the aliases from the incorrect Node.js values to properly
	// specified values, to maintain backward compatibility for users of older Node.js
	// SDKs that aren't sending properly specified aliases.
	transformAliases := !req.GetAliasSpecs() && requestFromNodeJS(ctx)

	for _, aliasObject := range req.GetAliases() {
		if transformAliases {
			aliasObject = transformAliasForNodeJSCompat(aliasObject)
		}
		aliases = append(aliases, aliasObject)
	}

	var deleteBeforeReplace *bool
	// Technically DeleteBeforeReplaceDefined should be used to decided if DeleteBeforeReplace should be looked at or
	// not. However the Go sdk doesn't set Defined so we have a fallback here of respecting this field if either Defined
	// is set or DeleteBeforeReplace is true.
	if req.GetDeleteBeforeReplaceDefined() || req.GetDeleteBeforeReplace() {
		deleteBeforeReplace = &req.DeleteBeforeReplace
	}

	rawProps, err := propertyrpc.Unmarshal(req.GetObject())
	if err != nil {
		return nil, fmt.Errorf("unmarshal properties: %w", err)
	}
	props, err := plugin.FilterProperties(rawProps, plugin.FilterOptions{
		KeepUnknowns:     true,
		KeepSecrets:      true,
		KeepResources:    true,
		KeepDependencies: true,
		WorkingDirectory: rm.workingDirectory,
	})
	if err != nil {
		return nil, fmt.Errorf("unmarshal properties: %w", err)
	}

	// Before we pass the props to the transform function we need to ensure that they correctly carry any dependency
	// information.
	dependencies := mapset.NewSet[resource.URN]()
	for _, dependingURN := range req.GetDependencies() {
		urn, err := resource.ParseURN(dependingURN)
		if err != nil {
			return nil, rpcerror.New(codes.InvalidArgument, fmt.Sprintf("invalid dependency URN: %s", err))
		}
		dependencies.Add(urn)
	}

	usesOutputValues := req.GetUsesOutputValues()
	if usesOutputValues && len(req.GetPropertyDependencies()) != 0 {
		return nil, rpcerror.New(codes.InvalidArgument,
			"uses_output_values is set but propertyDependencies is non-empty; "+
				"carry per-leaf dependency information inline on inputs as OutputValues instead")
	}

	propertyDependencies := make(map[resource.PropertyKey]mapset.Set[resource.URN])
	if len(req.GetPropertyDependencies()) == 0 && !remote && !usesOutputValues {
		// If this request did not specify property dependencies, treat each property as depending on every resource
		// in the request's dependency list. We don't need to do this when remote is true, because all clients that
		// support remote already support passing property dependencies, so there's no need to backfill here.
		// uses_output_values takes a different path: SDKs that set that flag are expected to carry per-leaf
		// dependency information inline on inputs as OutputValues, so a plain leaf means "no dependency"
		// and must not inherit the top-level set.
		// Clone so that downstream code merging a property's Output-value dependencies into its set does not
		// leak those dependencies into every other property via a shared underlying set instance.
		for k := range props.All() {
			propertyDependencies[resource.PropertyKey(k)] = dependencies.Clone()
		}
	} else {
		// Otherwise, unmarshal the per-property dependency information.
		for pk, pd := range req.GetPropertyDependencies() {
			deps := mapset.NewSet[resource.URN]()
			for _, d := range pd.Urns {
				urn, err := resource.ParseURN(d)
				if err != nil {
					return nil, rpcerror.New(codes.InvalidArgument, fmt.Sprintf("invalid dependency on property %s URN: %s", pk, err))
				}
				deps.Add(urn)
			}
			propertyDependencies[resource.PropertyKey(pk)] = deps
		}
	}

	// We want to update all property values to Outputs to track dependencies. Skip when uses_output_values is set — the
	// SDK has already placed per-leaf dependency information on inputs as OutputValues, which carries richer
	// attribution than the flat propertyDependencies map upgradeOutputValues would stamp onto top-level values.
	if !usesOutputValues {
		props = upgradeOutputValues(props, propertyDependencies)
	}

	provider := req.GetProvider()
	if custom || remote {
		provider = rm.resolveProvider(req.GetProvider(), req.GetProviders(), parent, t.Package())
	}

	opts := &pulumirpc.ResourceOptions{
		Import:                  req.ImportId,
		DependsOn:               req.GetDependencies(),
		Protect:                 req.Protect,
		IgnoreChanges:           req.GetIgnoreChanges(),
		ReplaceOnChanges:        req.GetReplaceOnChanges(),
		ReplacementTrigger:      req.GetReplacementTrigger(),
		Version:                 req.GetVersion(),
		Aliases:                 aliases,
		Provider:                provider,
		Providers:               req.GetProviders(),
		HideDiff:                req.GetHideDiffs(),
		CustomTimeouts:          req.GetCustomTimeouts(),
		PluginDownloadUrl:       req.GetPluginDownloadURL(),
		RetainOnDelete:          req.RetainOnDelete,
		DeletedWith:             req.GetDeletedWith(),
		ReplaceWith:             req.GetReplaceWith(),
		DeleteBeforeReplace:     deleteBeforeReplace,
		AdditionalSecretOutputs: req.GetAdditionalSecretOutputs(),
		PluginChecksums:         req.GetPluginChecksums(),
		Hooks:                   req.GetHooks(),
	}

	// This might be a resource registation for a resource that another process requested to be constructed.
	// If so we'll have saved the pending transforms for this and we should use those rather than what is on
	// the request. ourTransforms is the list of transforms declared on _this_ resource, we save it later to
	// the resourceTransforms map. transforms is a collected list of _all_ transforms that need to run on this
	// resource, including those from parents and the stack.
	var ourTransforms []TransformFunction
	var transforms []TransformFunction
	pendingKey := fmt.Sprintf("%s::%s::%s", parent, t, name)
	err = func() error {
		rm.pendingTransformsLock.Lock()
		defer rm.pendingTransformsLock.Unlock()

		if pending, ok := rm.pendingTransforms[pendingKey]; ok {
			delete(rm.pendingTransforms, pendingKey) // Remove the pending transforms, we don't need them again.
			ourTransforms = pending
		} else {
			ourTransforms, err = slice.MapError(req.Transforms, rm.wrapTransformCallback)
			if err != nil {
				return err
			}
			// We only need to save this for remote calls
			if remote && len(ourTransforms) > 0 {
				// Make a copy of the slice here, otherwise later appends will modify what we save here.
				rm.pendingTransforms[pendingKey] = ourTransforms
			}
		}
		// Copy our transforms into the transforms slice, so we can run them later.
		transforms = append(transforms, ourTransforms...)
		return nil
	}()
	if err != nil {
		return nil, fmt.Errorf("collect resource transforms: %w", err)
	}
	// Lookup our parents transformations and add those to the list of transforms to run.
	err = func() error {
		// Function exists to scope the lock
		rm.resourceTransformsLock.Lock()
		defer rm.resourceTransformsLock.Unlock()
		rm.parentsLock.Lock()
		defer rm.parentsLock.Unlock()

		current := parent
		for current != "" {
			if parentTransforms, ok := rm.resourceTransforms[current]; ok {
				transforms = append(transforms, parentTransforms...)
			}
			current = rm.parents[current]
		}
		return nil
	}()
	if err != nil {
		return nil, fmt.Errorf("collect parent transforms: %w", err)
	}
	// Then lock the stack transformations and collect all of those
	func() {
		// Function exists to scope the lock
		rm.stackTransformsLock.Lock()
		defer rm.stackTransformsLock.Unlock()

		transforms = append(transforms, rm.stackTransforms...)
	}()

	// Before we calculate anything else run the transformations. First run the transforms for this resource,
	// then it's parents, then the stack
	for _, transform := range transforms {
		newProps, newOpts, err := transform(
			ctx, name, string(t), custom, parent, props, opts)
		if err != nil {
			return nil, fmt.Errorf("invoke transform: %w", err)
		}
		props = newProps
		opts = newOpts
	}

	// Collect the state migrations registered for this resource. For constructed resources, we run the provider's
	// migrations before the caller's so caller migrations see the provider's upgraded state.
	var stateMigrations []StateMigrationFunction
	err = func() error {
		rm.pendingStateMigrationsLock.Lock()
		defer rm.pendingStateMigrationsLock.Unlock()

		stateMigrations, err = slice.MapError(req.StateMigrations, rm.wrapStateMigrationCallback)
		if err != nil {
			return err
		}
		if pending, ok := rm.pendingStateMigrations[pendingKey]; ok {
			delete(rm.pendingStateMigrations, pendingKey)
			stateMigrations = append(stateMigrations, pending.functions...)
			// The constructed registration may omit aliases from the original remote registration. Keep them so the
			// migration can find the prior state.
			opts.Aliases = append(slices.Clone(pending.aliases), opts.Aliases...)
		} else {
			// We only need to save this for remote calls
			if remote && len(stateMigrations) > 0 {
				rm.pendingStateMigrations[pendingKey] = pendingStateMigration{
					functions: stateMigrations,
					aliases:   slices.Clone(opts.Aliases),
				}
			}
		}
		return nil
	}()
	if err != nil {
		return nil, fmt.Errorf("collect state migrations: %w", err)
	}

	// We handle updating the providers map to include the providers field of the parent if
	// both the current resource and its parent is a component resource.
	func() {
		// Function exists to scope the lock
		rm.componentProvidersLock.Lock()
		defer rm.componentProvidersLock.Unlock()
		if parentsProviders, parentIsComponent := rm.componentProviders[parent]; !custom &&
			parent != "" && parentIsComponent {
			for k, v := range parentsProviders {
				if opts.Providers == nil {
					opts.Providers = map[string]string{}
				}
				if _, ok := opts.Providers[k]; !ok {
					opts.Providers[k] = v
				}
			}
		}
	}()

	var providerRef sdkproviders.Reference
	var providerRefs map[string]string

	if custom && !sdkproviders.IsProviderType(t) || remote {
		providerReq, err := parseProviderRequest(
			t.Package(), opts.GetVersion(),
			opts.GetPluginDownloadUrl(), opts.GetPluginChecksums(), nil,
		)
		if err != nil {
			return nil, fmt.Errorf("parse provider request: %w", err)
		}

		packageRef := req.GetPackageRef()
		if packageRef != "" {
			var has bool
			providerReq, has = rm.lookupPackageRef(packageRef)
			if !has {
				return nil, fmt.Errorf("unknown provider package '%v'", packageRef)
			}
		}

		providerRef, err = rm.getProviderReference(ctx, rm.defaultProviders, providerReq, opts.GetProvider())
		if err != nil {
			return nil, err
		}

		providerRefs = make(map[string]string, len(opts.GetProviders()))
		for name, provider := range opts.GetProviders() {
			ref, err := rm.getProviderReference(ctx, rm.defaultProviders, providerReq, provider)
			if err != nil {
				return nil, err
			}
			providerRefs[name] = ref.String()
		}
	}

	parsedAliases := []resource.Alias{}
	for _, aliasObject := range opts.Aliases {
		aliasSpec := aliasObject.GetSpec()
		var alias resource.Alias
		if aliasSpec != nil {
			alias = resource.Alias{
				Name:    aliasSpec.Name,
				Type:    aliasSpec.Type,
				Stack:   aliasSpec.Stack,
				Project: aliasSpec.Project,
			}
			switch parent := aliasSpec.GetParent().(type) {
			case *pulumirpc.Alias_Spec_ParentUrn:
				// Technically an SDK shouldn't set `parent` at all to specify the default parent, but both NodeJS and
				// Python have buggy SDKs that set parent to an empty URN to specify the default parent. We handle this
				// case here to maintain backward compatibility with older SDKs but it would be good to fix this to be
				// strict in V4.
				parentURN, err := resource.ParseOptionalURN(parent.ParentUrn)
				if err != nil {
					return nil, rpcerror.New(codes.InvalidArgument, fmt.Sprintf("invalid parent alias URN: %s", err))
				}
				alias.Parent = parentURN
			case *pulumirpc.Alias_Spec_NoParent:
				alias.NoParent = parent.NoParent
			}
		} else {
			urn, err := resource.ParseURN(aliasObject.GetUrn())
			if err != nil {
				return nil, rpcerror.New(codes.InvalidArgument, fmt.Sprintf("invalid alias URN: %s", err))
			}
			alias = resource.Alias{URN: urn}
		}
		parsedAliases = append(parsedAliases, alias)
	}

	// Reparse the dependency information from any transformation results
	if len(req.Transforms) > 0 {
		dependencies = mapset.NewSet[resource.URN]()
		for _, dependingURN := range opts.DependsOn {
			urn, err := resource.ParseURN(dependingURN)
			if err != nil {
				return nil, rpcerror.New(codes.InvalidArgument, fmt.Sprintf("invalid dependency URN: %s", err))
			}
			dependencies.Add(urn)
		}
		// Now we've run the transforms we can rebuild the property dependency maps. If we have output values we can add the
		// dependencies from them to the dependencies map we send to the provider and save to state.
		propertyDependencies = make(map[resource.PropertyKey]mapset.Set[resource.URN])
		for key, output := range props.All() {
			pk := resource.PropertyKey(key)
			deps := mapset.NewSet[resource.URN]()
			addOutputDependencies(deps, output)
			propertyDependencies[pk] = deps
		}
	} else {
		// If we ran transforms we would have merged all the dependencies togther already, but if we didn't we want to
		// ensure any output values add their dependencies to the dependencies map we send to the provider.
		for key, output := range props.All() {
			pk := resource.PropertyKey(key)
			if propertyDependencies[pk] == nil {
				propertyDependencies[pk] = mapset.NewSet[resource.URN]()
			}
			addOutputDependencies(propertyDependencies[pk], output)
		}
	}

	rawDependencies := dependencies.ToSlice()
	rawPropertyDependencies := make(map[resource.PropertyKey][]resource.URN)
	for key, deps := range propertyDependencies {
		rawPropertyDependencies[key] = deps.ToSlice()
	}

	if sdkproviders.IsProviderType(t) {
		if opts.GetVersion() != "" {
			version, err := semver.Parse(opts.GetVersion())
			if err != nil {
				return nil, fmt.Errorf("%s: passed invalid version: %w", label, err)
			}
			props = providers.SetProviderVersion(props, &version)
		}
		if opts.GetPluginDownloadUrl() != "" {
			props = providers.SetProviderURL(props, opts.GetPluginDownloadUrl())
		}
		if len(req.GetEnvVarMappings()) > 0 {
			props = providers.SetEnvironmentVariableMappings(props, req.GetEnvVarMappings())
		}
		if req.GetPackageRef() != "" {
			// If the provider resource has a package ref then we need to set all it's input fields as in
			// newRegisterDefaultProviderEvent.
			packageRef := req.GetPackageRef()
			providerReq, has := rm.lookupPackageRef(packageRef)
			if !has {
				return nil, fmt.Errorf("unknown provider package '%v'", packageRef)
			}

			if providerReq.Version() != nil {
				props = providers.SetProviderVersion(props, providerReq.Version())
			}
			if providerReq.PluginDownloadURL() != "" {
				props = providers.SetProviderURL(props, providerReq.PluginDownloadURL())
			}
			if providerReq.PluginChecksums() != nil {
				props = providers.SetProviderChecksums(props, providerReq.PluginChecksums())
			}
			if providerReq.Parameterization() != nil {
				props = providers.SetProviderName(props, providerReq.Name())
				props = providers.SetProviderParameterization(props, providerReq.Parameterization())
			}
		}

		// Make sure that an explicit provider which doesn't specify its plugin gets the
		// same plugin as the default provider for the package.
		defaultProvider, ok := rm.defaultProviders.defaultProviderInfo[sdkproviders.GetProviderPackage(t)]
		if ok && opts.GetVersion() == "" && opts.GetPluginDownloadUrl() == "" {
			if defaultProvider.Version != nil {
				props = providers.SetProviderVersion(props, defaultProvider.Version)
			}
			if defaultProvider.PluginDownloadURL != "" {
				props = providers.SetProviderURL(props, defaultProvider.PluginDownloadURL)
			}
		}
	}

	protect := opts.Protect
	ignoreChanges := opts.IgnoreChanges
	hiddenDiffs := slice.Prealloc[resource.PropertyPath](len(opts.GetHideDiff()))
	for i, v := range opts.GetHideDiff() {
		path, err := resource.ParsePropertyPath(v)
		if err != nil {
			return nil, fmt.Errorf("%d: %w", i, err)
		}
		hiddenDiffs = append(hiddenDiffs, path)
	}
	replaceOnChanges := opts.ReplaceOnChanges

	var replacementTrigger property.Value
	replacementTriggerValue := opts.GetReplacementTrigger()
	if replacementTriggerValue != nil {
		rawVal, err := propertyrpc.UnmarshalValue(replacementTriggerValue)
		if err != nil {
			return nil, fmt.Errorf("unmarshaling replacement trigger: %w", err)
		}
		filteredVal, _, err := plugin.FilterPropertyValue(rawVal, plugin.FilterOptions{
			KeepUnknowns:     true,
			KeepSecrets:      true,
			KeepResources:    true,
			KeepDependencies: true,
		})
		if err != nil {
			return nil, fmt.Errorf("unmarshaling replacement trigger: %w", err)
		}
		replacementTrigger = filteredVal
	}

	retainOnDelete := opts.RetainOnDelete
	replaceWith := []resource.URN{}
	for _, v := range opts.GetReplaceWith() {
		replaceWith = append(replaceWith, resource.URN(v))
	}
	deletedWith, err := resource.ParseOptionalURN(opts.GetDeletedWith())
	if err != nil {
		return nil, rpcerror.New(codes.InvalidArgument, fmt.Sprintf("invalid DeletedWith URN: %s", err))
	}
	customTimeouts := opts.CustomTimeouts
	id := resource.ID(opts.Import)

	additionalSecretOutputs := opts.GetAdditionalSecretOutputs()

	// Grab the names for all of the hooks of a given type.
	getHookNames := func(hookType resource.HookType) []string {
		names := []string{}
		hooks := opts.GetHooks()
		if hooks == nil {
			return names
		}
		hooksValue := reflect.ValueOf(hooks)
		if hooksValue.IsValid() {
			hooks := reflect.Indirect(hooksValue).FieldByName(string(hookType))
			if hooks.IsValid() {
				hooks := hooks.Interface().([]string)
				names = append(names, hooks...)
			}
		}
		return names
	}

	var resourceHooks map[resource.HookType][]string
	for _, hookType := range []resource.HookType{
		resource.BeforeCreate,
		resource.AfterCreate,
		resource.BeforeUpdate,
		resource.AfterUpdate,
		resource.BeforeDelete,
		resource.AfterDelete,
		resource.OnError,
	} {
		names := getHookNames(hookType)
		if len(names) > 0 {
			if resourceHooks == nil {
				resourceHooks = make(map[resource.HookType][]string)
			}
			resourceHooks[hookType] = append(resourceHooks[hookType], names...)
		}
	}

	logging.V(5).Infof(
		"ResourceMonitor.RegisterResource received: t=%v, name=%v, custom=%v, #props=%v, parent=%v, protect=%v, "+
			"provider=%v, deps=%v, deleteBeforeReplace=%v, ignoreChanges=%v, aliases=%v, customTimeouts=%v, "+
			"providers=%v, replaceOnChanges=%v, replaceWith=%v, replacementTrigger=%v, retainOnDelete=%v, deletedWith=%v, "+
			"resourceHooks=%v, hideDiffs=%v",
		t, name, custom, props.Len(), parent, protect, providerRef, rawDependencies, opts.DeleteBeforeReplace, ignoreChanges,
		parsedAliases, customTimeouts, providerRefs, replaceOnChanges, replaceWith, replacementTrigger, retainOnDelete,
		deletedWith, resourceHooks, hiddenDiffs,
	)

	// If this is a remote component, fetch its provider and issue the construct call. Otherwise, register the resource.
	var result *RegisterResult

	var outputDeps map[string]*pulumirpc.RegisterResourceResponse_PropertyDependencies
	if remote {
		provider, ok := rm.providers.GetProvider(providerRef)
		if sdkproviders.IsDenyDefaultsProvider(providerRef) {
			msg := diag.GetDefaultProviderDenied("").Message
			return nil, fmt.Errorf(msg, t.Package().String(), t.String())
		}
		if !ok {
			return nil, fmt.Errorf("unknown provider '%v'", providerRef)
		}

		// Remote components don't go through the step generator, so the
		// custom-resource path's lazy parameterize doesn't fire. Ensure the
		// provider has been parameterized for any extension this packageRef
		// represents before invoking Construct.
		if err := rm.ensureExtensionParameterized(ctx, providerRef, req.GetPackageRef()); err != nil {
			return nil, err
		}

		// Invoke the provider's Construct RPC method.
		options := plugin.ConstructOptions{
			Aliases:                 parsedAliases,
			Dependencies:            rawDependencies,
			Protect:                 protect,
			PropertyDependencies:    rawPropertyDependencies,
			Providers:               providerRefs,
			AdditionalSecretOutputs: additionalSecretOutputs,
			DeletedWith:             deletedWith,
			ReplaceWith:             replaceWith,
			IgnoreChanges:           ignoreChanges,
			ReplaceOnChanges:        replaceOnChanges,
			ReplacementTrigger:      replacementTrigger,
			RetainOnDelete:          retainOnDelete,
			ResourceHooks:           resourceHooks,
		}
		if customTimeouts != nil {
			options.CustomTimeouts = &plugin.CustomTimeouts{
				Create: customTimeouts.Create,
				Update: customTimeouts.Update,
				Delete: customTimeouts.Delete,
				Read:   customTimeouts.Read,
			}
		}
		options.DeleteBeforeReplace = opts.DeleteBeforeReplace

		stackTraceHandle := rm.sourcePositions.recordParentRequest(req, &apitype.StackTraceBoundaryV1{
			Kind: apitype.StackTraceBoundaryKindConstruct, ResourceType: string(t), ResourceName: name,
		})
		defer stackTraceHandle.Release()

		info := rm.constructInfo
		info.StackTraceHandle = stackTraceHandle.value

		// Run construct in a go routine so we can react to a cancellation on rm.cancel.
		var constructResult plugin.ConstructResult
		constructDone := make(chan error)
		go func() {
			constructResult, err = provider.Construct(ctx, plugin.ConstructRequest{
				Info:    info,
				Type:    t,
				Name:    name,
				Parent:  parent,
				Inputs:  props,
				Options: options,
			})
			if err != nil {
				if reported, ok := errors.AsType[*plugin.ErrorAlreadyReported](err); ok {
					// Forward the already-reported error. If rm.cancel closes first, let this goroutine exit too.
					select {
					case constructDone <- reported:
					case <-rm.cancel:
					}
					return
				}
				select {
				case <-rm.cancel:
					return
				default:
				}
				var rpcError error
				rpcError, ok := rpcerror.FromError(err)
				if !ok {
					rpcError = err
				}
				message := errorToMessage(rpcError, props, rm.opts.ShowSecrets)
				diagnostic := diag.GetResourceInvalidError(constructResult.URN)
				if rm.sourcePositions != nil {
					sourcePosition, stackTrace := rm.sourcePositions.getFromRequest(req)
					diagnostic.SourceContext = renderSourceContext(
						rm.sourcePositions.projectRoot, sourcePosition, stackTrace)
				}
				rm.diagnostics.Errorf(diagnostic, t, name, message)

				rm.abortChan <- true
				constructDone <- monitorShutdownError(ctx, codes.Unknown, "resource monitor shut down")
			}
			close(constructDone)
		}()

		select {
		case err := <-constructDone:
			if err != nil {
				if reported, ok := errors.AsType[*plugin.ErrorAlreadyReported](err); ok {
					return nil, markErrorAlreadyReported(ctx, reported.Err)
				}
				logging.V(5).Infof("ResourceMonitor.RegisterResource construct returned an error, name=%s err=%s",
					name, err)
				return nil, err
			}
		case <-rm.cancel:
			logging.V(5).Infof("ResourceMonitor.RegisterResource construct canceled, name=%s", name)
			return nil, monitorShutdownError(ctx, codes.Unavailable,
				"resource monitor shut down while waiting for construct to complete")
		}

		result = &RegisterResult{
			State: &pkgresource.State{
				URN:     constructResult.URN,
				Outputs: resource.ToResourcePropertyMap(constructResult.Outputs),
			},
		}

		// The provider may have returned OutputValues in "Outputs". Harvest their dependencies into the
		// outputDeps map; the OutputValues themselves are downgraded to Computed/Secret later by
		// MarshalProperties (called without KeepOutputValues) before being sent back to the SDK.
		if constructResult.OutputDependencies == nil {
			constructResult.OutputDependencies = map[resource.PropertyKey][]resource.URN{}
		}
		for k, v := range result.State.Outputs {
			pv := resource.FromResourcePropertyValue(v)
			constructResult.OutputDependencies[k] = extendOutputDependencies(constructResult.OutputDependencies[k], pv)
		}

		outputDeps = map[string]*pulumirpc.RegisterResourceResponse_PropertyDependencies{}
		for k, deps := range constructResult.OutputDependencies {
			urns := slice.Cast[string](deps)
			outputDeps[string(k)] = &pulumirpc.RegisterResourceResponse_PropertyDependencies{Urns: urns}
		}
	} else {
		additionalSecretKeys := slice.Cast[resource.PropertyKey](additionalSecretOutputs)

		var timeouts resource.CustomTimeouts
		if customTimeouts != nil {
			if customTimeouts.Create != "" {
				seconds, err := generateTimeoutInSeconds(customTimeouts.Create)
				if err != nil {
					return nil, err
				}
				timeouts.Create = seconds
			}
			if customTimeouts.Delete != "" {
				seconds, err := generateTimeoutInSeconds(customTimeouts.Delete)
				if err != nil {
					return nil, err
				}
				timeouts.Delete = seconds
			}
			if customTimeouts.Update != "" {
				seconds, err := generateTimeoutInSeconds(customTimeouts.Update)
				if err != nil {
					return nil, err
				}
				timeouts.Update = seconds
			}
			if customTimeouts.Read != "" {
				seconds, err := generateTimeoutInSeconds(customTimeouts.Read)
				if err != nil {
					return nil, err
				}
				timeouts.Read = seconds
			}
		}

		sourcePosition, stackTrace := rm.sourcePositions.getFromRequest(req)
		goal := pkgresource.NewGoal{
			Type:                    t,
			Name:                    name,
			Custom:                  custom,
			Properties:              props,
			Parent:                  parent,
			Protect:                 protect,
			Dependencies:            rawDependencies,
			Provider:                providerRef.String(),
			InitErrors:              nil,
			DeleteBeforeReplace:     opts.DeleteBeforeReplace,
			IgnoreChanges:           ignoreChanges,
			AdditionalSecretOutputs: additionalSecretKeys,
			Aliases:                 parsedAliases,
			ID:                      id,
			CustomTimeouts:          &timeouts,
			ReplaceOnChanges:        replaceOnChanges,
			ReplacementTrigger:      replacementTrigger,
			RetainOnDelete:          retainOnDelete,
			DeletedWith:             deletedWith,
			ReplaceWith:             replaceWith,
			HideDiff:                slices.Collect(slicesfx.Map(hiddenDiffs, resource.FromResourcePropertyPath)),
			SourcePosition:          sourcePosition,
			StackTrace:              stackTrace,
			ResourceHooks:           resourceHooks,
			SnippetID:               req.GetSnippetId(),
		}.Make()

		var ext *apitype.Extension
		var extRef apitype.ExtensionRef
		if packageRef := req.GetPackageRef(); packageRef != "" {
			rm.extensionRefLock.RLock()
			if e, has := rm.extensionRefMap[packageRef]; has {
				ext = &e.extension
				// Only carry the ref onto the event when there's an actual
				// extension blob — replacement-param packageRefs don't belong
				// in ResourceV3.ExtensionRef.
				extRef = apitype.ExtensionRef(packageRef)
			}
			rm.extensionRefLock.RUnlock()
		}
		// Send the goal state to the engine.
		step := &registerResourceEvent{
			goal:            goal,
			done:            make(chan *RegisterResult),
			extension:       ext,
			extensionRef:    extRef,
			stateMigrations: stateMigrations,
		}

		select {
		case rm.regChan <- step:
		case <-rm.cancel:
			logging.V(5).Infof("ResourceMonitor.RegisterResource operation canceled, name=%s", name)
			return nil, monitorShutdownError(ctx, codes.Unavailable,
				"resource monitor shut down while sending resource registration")
		}

		// Now block waiting for the operation to finish.
		select {
		case result = <-step.done:
		case <-rm.cancel:
			logging.V(5).Infof("ResourceMonitor.RegisterResource operation canceled, name=%s", name)
			return nil, monitorShutdownError(ctx, codes.Unavailable,
				"resource monitor shut down while waiting on step's done channel")
		}
		if result != nil && result.Result != ResultStateSuccess && !req.GetSupportsResultReporting() {
			return nil, rpcerror.New(codes.Internal, "resource registration failed")
		}
		if result != nil && result.State != nil && result.State.URN != "" {
			rm.resGoalsLock.Lock()
			rm.resGoals[result.State.URN] = *goal
			rm.resGoalsLock.Unlock()
		}
	}

	if result != nil && result.State != nil && result.State.URN != "" {
		// We've got a safe URN now, save the transformations
		func() {
			rm.resourceTransformsLock.Lock()
			defer rm.resourceTransformsLock.Unlock()
			rm.resourceTransforms[result.State.URN] = ourTransforms
		}()
		if !custom {
			func() {
				rm.componentProvidersLock.Lock()
				defer rm.componentProvidersLock.Unlock()
				rm.componentProviders[result.State.URN] = opts.GetProviders()
			}()
		}
		rm.trackSettledResource(result.State, parent, custom)
	}

	// Filter out partially-known values if the requestor does not support them.
	outputs := resource.FromResourcePropertyMap(result.State.Outputs)

	// Local ComponentResources may contain unresolved resource refs, so ignore those outputs.
	if !req.GetCustom() && !remote {
		// In the case of a SameStep, the old resource outputs are returned to the language host after the step is
		// executed. The outputs of a ComponentResource may depend on resources that have not been registered at the
		// time the ComponentResource is itself registered, as the outputs are set by a later call to
		// RegisterResourceOutputs. Therefore, when the SameStep returns the old resource outputs for a
		// ComponentResource, it may return references to resources that have not yet been registered, which will cause
		// the SDK's calls to getResource to fail when it attempts to resolve those references.
		//
		// Work on a more targeted fix is tracked in https://github.com/pulumi/pulumi/issues/5978
		outputs = property.Map{}
	}

	// Publish the registered outputs on the registration observer so other concurrent sources waiting on this URN
	// can wake up.
	// Customs publish here because their outputs (and ID) are final once Create returns. Components — local OR
	// remote — defer publication to RegisterResourceOutputs, since that's when their outputs are final; in that
	// case we stash the alias URNs here so they can be republished alongside the canonical URN at outputs time.
	// Aliases let consumers blocked on a pre-rename URN find the resource via its new canonical URN; the
	// snippet's References map is rewritten to the canonical URN at snapshot-write time by NormalizeURNReferences.
	if rm.observer != nil && result.Result == ResultStateSuccess && result.State.URN != "" {
		if custom {
			rm.observer.Resolve(result.State.URN, result.State.ID, outputs)
			// Publish under each alias too. We use parsedAliases (the request's aliases) rather than
			// result.State.Aliases because the Construct path only fills in URN+Outputs on the result, leaving
			// Aliases empty.
			for _, alias := range parsedAliases {
				if aliasURN := alias.GetURN(); aliasURN != "" && aliasURN != result.State.URN {
					rm.observer.Resolve(aliasURN, result.State.ID, outputs)
				}
			}
		} else if !remote {
			// Component: stash the alias URNs so RegisterResourceOutputs can publish them once the outputs
			// arrive. Skipped if there are no aliases — the canonical URN alone is published unconditionally
			// from RegisterResourceOutputs.
			var aliasURNs []resource.URN
			for _, alias := range parsedAliases {
				if aliasURN := alias.GetURN(); aliasURN != "" && aliasURN != result.State.URN {
					aliasURNs = append(aliasURNs, aliasURN)
				}
			}
			if len(aliasURNs) > 0 {
				rm.componentAliasesLock.Lock()
				rm.componentAliases[result.State.URN] = aliasURNs
				rm.componentAliasesLock.Unlock()
			}
		}
	}

	if !req.GetSupportsPartialValues() {
		logging.V(5).Infof("stripping unknowns from RegisterResource response for urn %v", result.State.URN)
		filtered := make(map[string]property.Value)
		for k, v := range outputs.All() {
			if !v.HasComputed() {
				filtered[k] = v
			}
		}
		outputs = property.NewMap(filtered)
	}

	// TODO(@platform):
	// Currently component resources ignore these options:
	// • ignoreChanges
	// • customTimeouts
	// • additionalSecretOutputs
	// • replaceOnChanges
	// • retainOnDelete
	// • deletedWith
	// • replaceWith
	// Revisit these semantics in Pulumi v4.0
	// See this issue for more: https://github.com/pulumi/pulumi/issues/9704
	if !custom {
		rm.checkComponentOption(result.State.URN, "ignoreChanges", func() bool {
			return len(ignoreChanges) > 0
		})
		rm.checkComponentOption(result.State.URN, "customTimeouts", func() bool {
			if customTimeouts == nil {
				return false
			}
			hasUpdateTimeout := customTimeouts.Update != ""
			hasCreateTimeout := customTimeouts.Create != ""
			hasDeleteTimeout := customTimeouts.Delete != ""
			return hasCreateTimeout || hasUpdateTimeout || hasDeleteTimeout
		})
		rm.checkComponentOption(result.State.URN, "additionalSecretOutputs", func() bool {
			return len(additionalSecretOutputs) > 0
		})
		rm.checkComponentOption(result.State.URN, "replaceOnChanges", func() bool {
			return len(replaceOnChanges) > 0
		})
		rm.checkComponentOption(result.State.URN, "retainOnDelete", func() bool {
			return retainOnDelete != nil
		})
		rm.checkComponentOption(result.State.URN, "deletedWith", func() bool {
			return deletedWith != ""
		})
		rm.checkComponentOption(result.State.URN, "replaceWith", func() bool {
			return len(result.State.ReplaceWith) > 0
		})
	}

	logging.V(5).Infof(
		"ResourceMonitor.RegisterResource operation finished: t=%v, urn=%v, #outs=%v",
		result.State.Type, result.State.URN, outputs.Len(),
	)

	// Finally, unpack the response into properties that we can return to the language runtime.  This mostly includes
	// an ID, URN, and defaults and output properties that will all be blitted back onto the runtime object.
	filteredObj, err := plugin.FilterProperties(outputs, plugin.FilterOptions{
		KeepUnknowns:         true,
		KeepSecrets:          req.GetAcceptSecrets(),
		KeepResources:        req.GetAcceptResources(),
		RejectNonUTF8Strings: !req.GetAcceptsByteString(),
		WorkingDirectory:     rm.workingDirectory,
	})
	if err != nil {
		return nil, err
	}
	obj := propertyrpc.Marshal(filteredObj)

	// Assert that we never leak the unconfigured provider ID to the language host.
	contract.Assertf(
		!sdkproviders.IsProviderType(result.State.Type) || result.State.ID != providers.UnconfiguredID,
		"provider resource %s has unconfigured ID", result.State.URN,
	)

	reason := pulumirpc.Result_SUCCESS
	// Only outright failures surface to the SDK as Result_FAIL. Skipped registrations return
	// SUCCESS with Unknown=true so dependents propagate unknowns instead of aborting; the
	// engine keeps the Skipped/Failed distinction internally for continue-on-error cascade
	// tracking.
	if result.Result == ResultStateFailed {
		reason = pulumirpc.Result_FAIL
	}
	return &pulumirpc.RegisterResourceResponse{
		Urn:                  string(result.State.URN),
		Id:                   string(result.State.ID),
		Object:               obj,
		PropertyDependencies: outputDeps,
		Result:               reason,
		Unknown:              result.Unknown,
	}, nil
}

// checkComponentOption generates a warning message on the resource
// 'urn' if 'check' returns true.
// This function is intended to validate options passed to component resources,
// so urn is expected to refer to a component.
func (rm *resmon) checkComponentOption(urn resource.URN, optName string, check func() bool) {
	if check() {
		logging.V(10).Infof("The option '%s' has no automatic effect on component resource '%s', "+
			"ensure it is handled correctly in the component code.", optName, urn)
	}
}

// RegisterResourceOutputs records some new output properties for a resource that have arrived after its initial
// provisioning.  These will make their way into the eventual checkpoint state file for that resource.
func (rm *resmon) RegisterResourceOutputs(ctx context.Context,
	req *pulumirpc.RegisterResourceOutputsRequest,
) (*emptypb.Empty, error) {
	// Obtain and validate the message's inputs (a URN plus the output property map).
	urn, err := resource.ParseURN(req.Urn)
	if err != nil {
		return nil, fmt.Errorf("invalid resource URN: %w", err)
	}

	rawOuts, err := propertyrpc.Unmarshal(req.GetOutputs())
	if err != nil {
		return nil, fmt.Errorf("cannot unmarshal output properties: %w", err)
	}
	outs, err := plugin.FilterProperties(rawOuts, plugin.FilterOptions{
		KeepUnknowns:     true,
		KeepSecrets:      true,
		KeepResources:    true,
		WorkingDirectory: rm.workingDirectory,
	})
	if err != nil {
		return nil, fmt.Errorf("cannot unmarshal output properties: %w", err)
	}
	logging.V(5).Infof("ResourceMonitor.RegisterResourceOutputs received: urn=%v, #outs=%v", urn, outs.Len())

	// Now send the step over to the engine to perform.
	step := &registerResourceOutputsEvent{
		urn:     urn,
		outputs: outs,
		done:    make(chan bool),
	}

	select {
	case rm.regOutChan <- step:
	case <-rm.cancel:
		logging.V(5).Infof("ResourceMonitor.RegisterResourceOutputs operation canceled, urn=%s", urn)
		return nil, monitorShutdownError(ctx, codes.Unavailable,
			"resource monitor shut down while sending resource outputs")
	}

	// Now block waiting for the operation to finish.
	select {
	case <-step.done:
	case <-rm.cancel:
		logging.V(5).Infof("ResourceMonitor.RegisterResourceOutputs operation canceled, urn=%s", urn)
		return nil, monitorShutdownError(ctx, codes.Unavailable,
			"resource monitor shut down while waiting on output step's done channel")
	}

	// Publish the component's outputs on the registration observer now that they're final. Custom resources
	// publish at RegisterResource time and never reach this path; only components (local or remote)
	// land here. ID is empty for components by construction. Aliases were stashed at register time
	// and are republished here so consumers blocked on a pre-rename URN find the resource.
	if rm.observer != nil {
		rm.observer.Resolve(urn, "", outs)
		rm.componentAliasesLock.Lock()
		aliasURNs := rm.componentAliases[urn]
		delete(rm.componentAliases, urn)
		rm.componentAliasesLock.Unlock()
		for _, aliasURN := range aliasURNs {
			rm.observer.Resolve(aliasURN, "", outs)
		}
	}

	logging.V(5).Infof(
		"ResourceMonitor.RegisterResourceOutputs operation finished: urn=%v, #outs=%v", urn, outs.Len(),
	)
	return &emptypb.Empty{}, nil
}

type registerResourceEvent struct {
	goal            *pkgresource.Goal        // the resource goal state produced by the iterator.
	done            chan *RegisterResult     // the channel to communicate with after the resource state is available.
	extension       *apitype.Extension       // optional extension data if this came from an extension package
	extensionRef    apitype.ExtensionRef     // extension reference
	stateMigrations []StateMigrationFunction // state migrations to apply to the prior state before diffing.
}

var _ RegisterResourceEvent = (*registerResourceEvent)(nil)

func (g *registerResourceEvent) event() {}

func (g *registerResourceEvent) Goal() *pkgresource.Goal {
	return g.goal
}

func (g *registerResourceEvent) Extension() *apitype.Extension {
	return g.extension
}

func (g *registerResourceEvent) ExtensionRef() apitype.ExtensionRef {
	return g.extensionRef
}

func (g *registerResourceEvent) StateMigrations() []StateMigrationFunction {
	return g.stateMigrations
}

func (g *registerResourceEvent) Done(result *RegisterResult) {
	// Communicate the resulting state back to the RPC thread, which is parked awaiting our reply.
	g.done <- result
}

type registerResourceOutputsEvent struct {
	urn     resource.URN // the URN to which this completion applies.
	outputs property.Map // an optional property bag for output properties.
	done    chan bool    // the channel to communicate with after the operation completes.
}

var _ RegisterResourceOutputsEvent = (*registerResourceOutputsEvent)(nil)

func (g *registerResourceOutputsEvent) event() {}

func (g *registerResourceOutputsEvent) URN() resource.URN {
	return g.urn
}

func (g *registerResourceOutputsEvent) Outputs() property.Map {
	return g.outputs
}

func (g *registerResourceOutputsEvent) Done() {
	// Communicate the resulting state back to the RPC thread, which is parked awaiting our reply.
	g.done <- true
}

type readResourceEvent struct {
	id                      resource.ID
	name                    string
	baseType                tokens.Type
	provider                string
	parent                  resource.URN
	props                   property.Map
	dependencies            []resource.URN
	additionalSecretOutputs []resource.PropertyKey
	sourcePosition          string
	stackTrace              []pkgresource.StackFrame
	done                    chan *ReadResult
}

var _ ReadResourceEvent = (*readResourceEvent)(nil)

func (g *readResourceEvent) event() {}

func (g *readResourceEvent) ID() resource.ID              { return g.id }
func (g *readResourceEvent) Name() string                 { return g.name }
func (g *readResourceEvent) Type() tokens.Type            { return g.baseType }
func (g *readResourceEvent) Provider() string             { return g.provider }
func (g *readResourceEvent) Parent() resource.URN         { return g.parent }
func (g *readResourceEvent) Properties() property.Map     { return g.props }
func (g *readResourceEvent) Dependencies() []resource.URN { return g.dependencies }
func (g *readResourceEvent) AdditionalSecretOutputs() []resource.PropertyKey {
	return g.additionalSecretOutputs
}
func (g *readResourceEvent) SourcePosition() string               { return g.sourcePosition }
func (g *readResourceEvent) StackTrace() []pkgresource.StackFrame { return g.stackTrace }

func (g *readResourceEvent) Done(result *ReadResult) {
	g.done <- result
}

func generateTimeoutInSeconds(timeout string) (float64, error) {
	duration, err := time.ParseDuration(timeout)
	if err != nil {
		return 0, fmt.Errorf("unable to parse customTimeout Value %s", timeout)
	}

	return duration.Seconds(), nil
}

func decorateResourceSpans(span opentracing.Span, method string, req, resp any, grpcError error) {
	if req == nil {
		return
	}

	switch method {
	case "/pulumirpc.ResourceMonitor/Invoke":
		span.SetTag("pulumi-decorator", req.(*pulumirpc.ResourceInvokeRequest).Tok)
	case "/pulumirpc.ResourceMonitor/ReadResource":
		span.SetTag("pulumi-decorator", req.(*pulumirpc.ReadResourceRequest).Type)
	case "/pulumirpc.ResourceMonitor/RegisterResource":
		span.SetTag("pulumi-decorator", req.(*pulumirpc.RegisterResourceRequest).Type)
	}
}

// upgradeOutputValues ensures each value in m carries at least the dependencies recorded
// for its key in propertyDependencies. Dependency entries whose key is not present in m
// are materialized as a null-valued OutputValue so downstream consumers that derive the
// per-property dependency map from the values alone do not lose them.
func upgradeOutputValues(
	m property.Map, propertyDependencies map[resource.PropertyKey]mapset.Set[resource.URN],
) property.Map {
	result := map[string]property.Value{}
	for k, v := range m.All() {
		if deps, has := propertyDependencies[resource.PropertyKey(k)]; has {
			current := mapset.NewSet[resource.URN]()
			addOutputDependencies(current, v)
			if !current.IsSuperset(deps) {
				outer := mapset.NewSet(v.Dependencies()...)
				v = v.WithDependencies(outer.Union(deps).ToSlice())
			}
		}
		result[k] = v
	}
	for k, deps := range propertyDependencies {
		if _, has := result[string(k)]; has || deps.IsEmpty() {
			continue
		}
		result[string(k)] = property.New(property.Null).WithDependencies(deps.ToSlice())
	}
	return property.NewMap(result)
}

func extendOutputDependencies(deps []resource.URN, v property.Value) []resource.URN {
	set := mapset.NewSet(deps...)
	addOutputDependencies(set, v)
	return set.ToSlice()
}

func addOutputDependencies(deps mapset.Set[resource.URN], v property.Value) {
	deps.Append(v.Dependencies()...)

	if v.IsResourceReference() {
		ref := v.AsResourceReference()
		addOutputDependencies(deps, ref.ID)
	}
	if v.IsMap() {
		for _, elem := range v.AsMap().All() {
			addOutputDependencies(deps, elem)
		}
	}
	if v.IsArray() {
		for _, elem := range v.AsArray().All() {
			addOutputDependencies(deps, elem)
		}
	}
}
