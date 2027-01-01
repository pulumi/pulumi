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

//go:generate go run generate/main.go

package pulumi

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/promise"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil/rpcerror"
	"github.com/pulumi/pulumi/sdk/v3/go/internal"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi-internal/gsync"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/structpb"
)

var disableResourceReferences = cmdutil.IsTruthy(os.Getenv("PULUMI_DISABLE_RESOURCE_REFERENCES"))

type workGroup = internal.WorkGroup

type contextState struct {
	parentStackTraceHandle string
	info                   RunInfo
	stack                  Resource
	exports                map[string]Input
	monitor                pulumirpc.ResourceMonitorClient
	monitorConn            *grpc.ClientConn
	engine                 pulumirpc.EngineClient
	engineConn             *grpc.ClientConn
	callbacksLock          sync.Mutex
	callbacks              *callbackServer

	keepResources            bool         // true if resources should be marshaled as strongly-typed references.
	keepOutputValues         bool         // true if outputs should be marshaled as strongly-type output values.
	keepByteString           bool         // true if strings containing non-UTF8 bytes may be sent to the monitor.
	supportsDeletedWith      bool         // true if deletedWith supported by pulumi
	supportsReplaceWith      bool         // true if replaceWith supported by pulumi
	supportsAliasSpecs       bool         // true if full alias specification is supported by pulumi
	supportsTransforms       bool         // true if remote transforms are supported by pulumi
	supportsInvokeTransforms bool         // true if remote invoke transforms are supported by pulumi
	supportsParameterization bool         // true if package references and parameterized providers are supported by pulumi
	supportsResourceHooks    bool         // true if resource hooks are supported by pulumi
	supportsErrorHooks       bool         // true if error hooks are supported by pulumi
	supportsInvokeDependsOn  bool         // true if the monitor gates invokes on their declared dependencies.
	supportsStateMigrations  bool         // true if state migrations are supported by pulumi
	rpcs                     int          // the number of outstanding RPC requests.
	rpcsDone                 *sync.Cond   // an event signaling completion of RPCs.
	rpcsLock                 sync.Mutex   // a lock protecting the RPC count and event.
	rpcError                 error        // the first error (if any) encountered during an RPC.
	registeredOutputsLock    sync.Mutex   // a lock protecting the registeredOutputs map
	registeredOutputs        map[URN]bool // tracks which resources have had outputs registered

	join workGroup // the waitgroup for non-RPC async work associated with this context

	packageRefs   gsync.Map[packageName, *packageRefEntry] // per-context cache of parameterized provider package refs
	packagesByRef gsync.Map[packageRef, packageName]
}

type (
	packageRef  = string
	packageName = string
)

// Context handles registration of resources and exposes metadata about the current deployment context.
type Context struct {
	state *contextState
	ctx   context.Context
	Log   Log // the logging interface for the Pulumi log stream.
}

// NewContext creates a fresh run context out of the given metadata.
func NewContext(ctx context.Context, info RunInfo) (*Context, error) {
	// Connect to the gRPC endpoints if we have addresses for them.
	var monitorConn *grpc.ClientConn
	var monitor pulumirpc.ResourceMonitorClient
	if addr := info.MonitorAddr; addr != "" {
		dialOpts := append(
			rpcutil.TracingInterceptorDialOptions(),
			grpc.WithTransportCredentials(insecure.NewCredentials()),
			grpc.WithChainUnaryInterceptor(func(ctx context.Context, method string, req, reply any,
				cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption,
			) error {
				var trailers metadata.MD
				err := invoker(ctx, method, req, reply, cc, append(opts, grpc.Trailer(&trailers))...)
				if err != nil && slices.Contains(trailers.Get("pulumi-error-already-reported"), "true") {
					return &errorAlreadyReported{err}
				}
				return err
			}),
			rpcutil.GrpcChannelOptions(),
		)
		dialOpts = append(dialOpts, rpcutil.AuthDialOptions(env.RPCToken.Value())...)
		conn, err := grpc.NewClient(info.MonitorAddr, dialOpts...)
		if err != nil {
			return nil, fmt.Errorf("connecting to resource monitor over RPC: %w", err)
		}
		monitorConn = conn
		monitor = pulumirpc.NewResourceMonitorClient(monitorConn)
	}

	var engineConn *grpc.ClientConn
	var engine pulumirpc.EngineClient
	if info.engineConn != nil {
		engineConn = info.engineConn
		engine = pulumirpc.NewEngineClient(engineConn)
	} else if addr := info.EngineAddr; addr != "" {
		dialOpts := append(
			rpcutil.TracingInterceptorDialOptions(),
			grpc.WithTransportCredentials(insecure.NewCredentials()),
			rpcutil.GrpcChannelOptions(),
		)
		dialOpts = append(dialOpts, rpcutil.AuthDialOptions(env.RPCToken.Value())...)
		conn, err := grpc.NewClient(info.EngineAddr, dialOpts...)
		if err != nil {
			return nil, fmt.Errorf("connecting to engine over RPC: %w", err)
		}
		engineConn = conn
		engine = pulumirpc.NewEngineClient(engineConn)
	}

	if info.Mocks != nil {
		monitor = &mockMonitor{project: info.Project, stack: info.Stack, mocks: info.Mocks}
		engine = &mockEngine{}
	}

	if wrap := info.wrapResourceMonitorClient; wrap != nil {
		monitor = wrap(monitor)
	}

	var monitorFeatures []pulumirpc.ResourceMonitorFeature
	if monitor != nil {
		deploymentInfo, err := monitor.GetDeploymentInfo(ctx, &emptypb.Empty{})
		if err == nil {
			monitorFeatures = deploymentInfo.GetSupportedFeatures()
		} else if status.Code(err) == codes.Unimplemented {
			for _, k := range slices.Sorted(maps.Keys(legacyFeatureMapping)) {
				r, err := monitor.SupportsFeature(ctx, &pulumirpc.SupportsFeatureRequest{Id: k})
				if err != nil {
					return nil, fmt.Errorf("checking monitor feature %q: %w", k, err)
				}
				if r.GetHasSupport() {
					monitorFeatures = append(monitorFeatures, legacyFeatureMapping[k])
				}
			}
		} else {
			return nil, fmt.Errorf("checking monitor features: %w", err)
		}
	}

	has := func(feature pulumirpc.ResourceMonitorFeature) bool { return slices.Contains(monitorFeatures, feature) }

	contextState := &contextState{
		info:                     info,
		exports:                  make(map[string]Input),
		monitorConn:              monitorConn,
		monitor:                  monitor,
		engineConn:               engineConn,
		engine:                   engine,
		keepResources:            has(pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_RESOURCE_REFERENCES),
		keepOutputValues:         has(pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_OUTPUT_VALUES),
		keepByteString:           has(pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_BYTE_STRING),
		supportsDeletedWith:      has(pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_DELETED_WITH),
		supportsReplaceWith:      has(pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_REPLACE_WITH),
		supportsAliasSpecs:       has(pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_ALIAS_SPECS),
		supportsTransforms:       has(pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_TRANSFORMS),
		supportsInvokeTransforms: has(pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_INVOKE_TRANSFORMS),
		supportsParameterization: has(pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_PARAMETERIZATION),
		supportsResourceHooks:    has(pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_RESOURCE_HOOKS),
		supportsErrorHooks:       has(pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_ERROR_HOOKS),
		supportsInvokeDependsOn:  has(pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_INVOKE_DEPENDS_ON),
		supportsStateMigrations:  has(pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_STATE_MIGRATIONS),
		registeredOutputs:        make(map[URN]bool),
	}
	contextState.rpcsDone = sync.NewCond(&contextState.rpcsLock)
	context := &Context{
		state: contextState,
		ctx:   ctx,
	}
	context.Log = &logState{
		engine: engine,
		ctx:    ctx,
		join:   &contextState.join,
	}

	return context, nil
}

// A frozen map of old feature IDs to the new resource monitor features.
//
// This map should never be updated.
var legacyFeatureMapping = map[string]pulumirpc.ResourceMonitorFeature{
	"resourceReferences": pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_RESOURCE_REFERENCES,
	"outputValues":       pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_OUTPUT_VALUES,
	"deletedWith":        pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_DELETED_WITH,
	"replaceWith":        pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_REPLACE_WITH,
	"aliasSpecs":         pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_ALIAS_SPECS,
	"transforms":         pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_TRANSFORMS,
	"invokeTransforms":   pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_INVOKE_TRANSFORMS,
	"parameterization":   pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_PARAMETERIZATION,
	"resourceHooks":      pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_RESOURCE_HOOKS,
	"errorHooks":         pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_ERROR_HOOKS,
}

// Context returns the base context used to instantiate the current context.
func (ctx *Context) Context() context.Context {
	return ctx.ctx
}

// WithValue returns a copy of base context in which the value associated with key is val.
func (ctx *Context) WithValue(key, val any) *Context {
	newCtx := &Context{
		ctx:   ctx.ctx,
		state: ctx.state,
		Log:   ctx.Log,
	}
	newCtx.ctx = context.WithValue(newCtx.ctx, key, val)
	return newCtx
}

// Value returns the value associated with key from base context
func (ctx *Context) Value(key any) any {
	return ctx.ctx.Value(key)
}

// Close implements io.Closer and relinquishes any outstanding resources held by the context.
func (ctx *Context) Close() error {
	if ctx.state.engineConn != nil {
		if err := ctx.state.engineConn.Close(); err != nil {
			return err
		}
	}
	if ctx.state.monitorConn != nil {
		if err := ctx.state.monitorConn.Close(); err != nil {
			return err
		}
	}
	ctx.state.callbacksLock.Lock()
	defer ctx.state.callbacksLock.Unlock()
	if ctx.state.callbacks != nil {
		if err := ctx.state.callbacks.Close(); err != nil {
			return err
		}
		ctx.state.callbacks = nil
	}
	return nil
}

// wait waits for all asynchronous work associated with this context to drain. RPCs may not be queued once wait
// returns.
func (ctx *Context) wait() error {
	// Wait for async work to flush.
	ctx.state.join.Wait()

	// Ensure all outstanding RPCs have completed before proceeding. Also, prevent any new RPCs from happening.
	ctx.state.rpcsLock.Lock()
	defer ctx.state.rpcsLock.Unlock()

	// Wait until the RPC count hits zero.
	for ctx.state.rpcs > 0 {
		ctx.state.rpcsDone.Wait()
	}

	// Mark the RPCs flag so that no more RPCs are permitted.
	ctx.state.rpcs = noMoreRPCs

	if ctx.state.rpcError != nil {
		return fmt.Errorf("waiting for RPCs: %w", ctx.state.rpcError)
	}

	return nil
}

// Organization returns the current organization name.
func (ctx *Context) Organization() string {
	org := ctx.state.info.Organization
	if org == "" {
		org = "organization"
	}
	return org
}

// Project returns the current project name.
func (ctx *Context) Project() string { return ctx.state.info.Project }

// RootDirectory returns the root of the current project, the location of the Pulumi.yaml.
func (ctx *Context) RootDirectory() string { return ctx.state.info.RootDirectory }

// Stack returns the current stack name being deployed into.
func (ctx *Context) Stack() string { return ctx.state.info.Stack }

// Parallel returns the degree of parallelism currently being used by the engine (1 being entirely serial).
func (ctx *Context) Parallel() int32 { return ctx.state.info.Parallel }

// DryRun is true when evaluating a program for purposes of planning, instead of performing a true deployment.
func (ctx *Context) DryRun() bool { return ctx.state.info.DryRun }

// RunningWithMocks is true if the program is running using a Mock monitor instead of a real Pulumi engine.
func (ctx *Context) RunningWithMocks() bool {
	_, isMockMonitor := ctx.state.monitor.(*mockMonitor)
	return isMockMonitor
}

// GetConfig returns the config value, as a string, and a bool indicating whether it exists or not.
func (ctx *Context) GetConfig(key string) (string, bool) {
	v, ok := ctx.state.info.Config[key]
	return v, ok
}

// IsConfigSecret returns true if the config value is a secret.
func (ctx *Context) IsConfigSecret(key string) bool {
	return slices.Contains(ctx.state.info.ConfigSecretKeys, key)
}

// registerTransform starts up a callback server if not already running and registers the given transform.
func (ctx *Context) registerTransform(t ResourceTransform) (*pulumirpc.Callback, error) {
	if !ctx.state.supportsTransforms {
		return nil, errors.New("the Pulumi CLI does not support transforms. Please update the Pulumi CLI")
	}

	// Wrap the transform in a callback function.
	callback := func(innerCtx context.Context, req []byte) (proto.Message, error) {
		var rpcReq pulumirpc.TransformRequest
		if err := proto.Unmarshal(req, &rpcReq); err != nil {
			return nil, fmt.Errorf("unmarshaling request: %w", err)
		}

		unmarshalOptions := plugin.MarshalOptions{
			KeepUnknowns:     true,
			KeepSecrets:      true,
			KeepResources:    true,
			KeepOutputValues: true,
		}

		// Unmarshal the resource inputs.
		properties, err := plugin.UnmarshalProperties(rpcReq.Properties, unmarshalOptions)
		if err != nil {
			return nil, fmt.Errorf("unmarshaling transform protobuf properties: %w", err)
		}

		props, err := unmarshalPropertyMap(ctx, properties)
		if err != nil {
			return nil, fmt.Errorf("unmarshaling transform properties: %w", err)
		}

		// Unmarshal the resource options. Prefer `options.parent` (set by newer engines) and
		// fall back to the top-level `parent` field for older engines.
		parentURN := rpcReq.Parent
		if rpcReq.Options != nil && rpcReq.Options.Parent != "" {
			parentURN = rpcReq.Options.Parent
		}
		var parent Resource
		if parentURN != "" {
			parent = ctx.newDependencyResource(URN(parentURN))
		}

		var opts ResourceOptions
		if rpcReq.Options != nil {
			opts.AdditionalSecretOutputs = rpcReq.Options.AdditionalSecretOutputs
			opts.Aliases = slice.Map(rpcReq.Options.Aliases, func(a *pulumirpc.Alias) Alias {
				switch v := a.GetAlias().(type) {
				case *pulumirpc.Alias_Urn:
					return Alias{URN: URN(v.Urn)}
				case *pulumirpc.Alias_Spec_:
					alias := Alias{
						Name:    String(v.Spec.Name),
						Type:    String(v.Spec.Type),
						Stack:   String(v.Spec.Stack),
						Project: String(v.Spec.Project),
					}

					switch p := v.Spec.Parent.(type) {
					case *pulumirpc.Alias_Spec_NoParent:
						alias.NoParent = Bool(p.NoParent)
					case *pulumirpc.Alias_Spec_ParentUrn:
						alias.ParentURN = URN(p.ParentUrn)
					}
					return alias
				}
				return Alias{}
			})
			if rpcReq.Options.CustomTimeouts != nil {
				opts.CustomTimeouts = &CustomTimeouts{
					Create: rpcReq.Options.CustomTimeouts.Create,
					Update: rpcReq.Options.CustomTimeouts.Update,
					Delete: rpcReq.Options.CustomTimeouts.Delete,
					Read:   rpcReq.Options.CustomTimeouts.Read,
				}
			}
			if rpcReq.Options.DeleteBeforeReplace != nil {
				opts.DeleteBeforeReplace = *rpcReq.Options.DeleteBeforeReplace
			}
			if rpcReq.Options.DeletedWith != "" {
				opts.DeletedWith = ctx.newDependencyResource(URN(rpcReq.Options.DeletedWith))
			}
			opts.DependsOn = slice.Map(rpcReq.Options.DependsOn, func(d string) Resource {
				return ctx.newDependencyResource(URN(d))
			})
			opts.IgnoreChanges = rpcReq.Options.IgnoreChanges
			opts.HideDiffs = rpcReq.Options.HideDiff
			opts.Parent = parent
			opts.PluginDownloadURL = rpcReq.Options.PluginDownloadUrl
			if rpcReq.Options.Import != "" {
				opts.Import = ID(rpcReq.Options.Import)
			}

			// TODO(https://github.com/pulumi/pulumi/issues/18935): The Go public API can't express the
			// optionality that the wire protocol can
			flatten := func(s *bool) bool {
				if s == nil {
					return false
				}
				return *s
			}

			opts.Protect = flatten(rpcReq.Options.Protect)
			if rpcReq.Options.Provider != "" {
				opts.Provider = ctx.newDependencyProviderResourceFromRef(rpcReq.Options.Provider)
			}
			if rpcReq.Options.Providers != nil {
				opts.Providers = make([]ProviderResource, 0, len(rpcReq.Options.Providers))
				for _, p := range rpcReq.Options.Providers {
					opts.Providers = append(opts.Providers, ctx.newDependencyProviderResourceFromRef(p))
				}
			}
			opts.ReplaceOnChanges = rpcReq.Options.ReplaceOnChanges
			opts.ReplaceWith = slice.Map(rpcReq.Options.ReplaceWith, func(r string) Resource {
				return ctx.newDependencyResource(URN(r))
			})
			if rpcReq.Options.ReplacementTrigger != nil {
				trigger, err := plugin.UnmarshalPropertyValue(
					"replacementTrigger", rpcReq.Options.ReplacementTrigger, unmarshalOptions)
				if err != nil {
					return nil, fmt.Errorf("unmarshaling replacementTrigger: %w", err)
				}
				opts.ReplacementTrigger, err = unmarshalPropertyInput(ctx, *trigger)
				if err != nil {
					return nil, fmt.Errorf("unmarshaling replacementTrigger: %w", err)
				}
			}
			opts.RetainOnDelete = flatten(rpcReq.Options.RetainOnDelete)
			opts.Version = rpcReq.Options.Version

			if rpcReq.Options.Hooks != nil {
				opts.Hooks = &ResourceHookBinding{}
				opts.Hooks.BeforeCreate = makeStubHooks(rpcReq.Options.Hooks.GetBeforeCreate())
				opts.Hooks.AfterCreate = makeStubHooks(rpcReq.Options.Hooks.GetAfterCreate())
				opts.Hooks.BeforeUpdate = makeStubHooks(rpcReq.Options.Hooks.GetBeforeUpdate())
				opts.Hooks.AfterUpdate = makeStubHooks(rpcReq.Options.Hooks.GetAfterUpdate())
				opts.Hooks.BeforeDelete = makeStubHooks(rpcReq.Options.Hooks.GetBeforeDelete())
				opts.Hooks.AfterDelete = makeStubHooks(rpcReq.Options.Hooks.GetAfterDelete())
				opts.Hooks.OnError = makeStubErrorHooks(rpcReq.Options.Hooks.GetOnError())
			}
		}

		args := &ResourceTransformArgs{
			Custom: rpcReq.Custom,
			Type:   rpcReq.Type,
			Name:   rpcReq.Name,
			Props:  props,
			Opts:   opts,
		}

		res := t(innerCtx, args)
		rpcRes := &pulumirpc.TransformResponse{
			Properties: nil,
			Options:    nil,
		}

		if res != nil {
			opts := res.Opts

			umProperties := res.Props
			if umProperties == nil {
				umProperties = Map{}
			}
			mProperties, _, err := marshalInput(umProperties, anyType)
			if err != nil {
				return nil, fmt.Errorf("marshaling properties: %w", err)
			}

			properties = resource.PropertyMap{}
			if mProperties.IsObject() {
				properties = mProperties.ObjectValue()
			}

			rpcRes.Properties, err = plugin.MarshalProperties(
				properties,
				plugin.MarshalOptions{
					KeepUnknowns:     true,
					KeepSecrets:      true,
					KeepResources:    ctx.state.keepResources,
					KeepByteString:   ctx.state.keepByteString,
					KeepOutputValues: ctx.state.keepOutputValues,
				},
			)
			if err != nil {
				return nil, fmt.Errorf("marshaling properties: %w", err)
			}

			// Marshal the resource options
			alias, err := ctx.mapAliases(opts.Aliases, rpcReq.Type, rpcReq.Name, parent)
			if err != nil {
				return nil, fmt.Errorf("marshaling aliases: %w", err)
			}

			// Marshal the parent back onto the response options. The engine will warn and ignore
			// any attempt to change it; we pass it through symmetrically rather than erroring here
			// so the diagnostic surfaces in a single consistent place.
			var parentURN string
			if opts.Parent != nil {
				urn, _, _, perr := opts.Parent.URN().awaitURN(ctx.ctx)
				if perr != nil {
					return nil, fmt.Errorf("marshaling parent: %w", perr)
				}
				parentURN = string(urn)
			}

			rpcRes.Options = &pulumirpc.ResourceOptions{
				AdditionalSecretOutputs: opts.AdditionalSecretOutputs,
				Aliases:                 alias,
				Parent:                  parentURN,
			}

			if opts.CustomTimeouts != nil {
				rpcRes.Options.CustomTimeouts = &pulumirpc.RegisterResourceRequest_CustomTimeouts{
					Create: opts.CustomTimeouts.Create,
					Update: opts.CustomTimeouts.Update,
					Delete: opts.CustomTimeouts.Delete,
					Read:   opts.CustomTimeouts.Read,
				}
			}

			if opts.DeleteBeforeReplace {
				v := true
				rpcRes.Options.DeleteBeforeReplace = &v
			}

			marshalToUrn := func(resource Resource) (string, error) {
				urn, _, _, err := resource.URN().awaitURN(ctx.ctx)
				if err != nil {
					return "", err
				}
				return string(urn), nil
			}

			if opts.DeletedWith != nil {
				rpcRes.Options.DeletedWith, err = marshalToUrn(opts.DeletedWith)
				if err != nil {
					return nil, fmt.Errorf("marshaling deletedWith: %w", err)
				}
			}

			rpcRes.Options.DependsOn, err = slice.MapError(opts.DependsOn, marshalToUrn)
			if err != nil {
				return nil, fmt.Errorf("marshaling dependsOn: %w", err)
			}
			rpcRes.Options.IgnoreChanges = opts.IgnoreChanges
			rpcRes.Options.HideDiff = opts.HideDiffs
			rpcRes.Options.PluginDownloadUrl = opts.PluginDownloadURL
			rpcRes.Options.Protect = &opts.Protect

			if opts.Provider != nil {
				rpcRes.Options.Provider, err = ctx.resolveProviderReference(opts.Provider)
				if err != nil {
					return nil, fmt.Errorf("marshaling provider: %w", err)
				}
			}

			if opts.Providers != nil {
				rpcRes.Options.Providers = make(map[string]string)
				for _, p := range opts.Providers {
					ref, err := ctx.resolveProviderReference(p)
					if err != nil {
						return nil, fmt.Errorf("marshaling providers: %w", err)
					}

					rpcRes.Options.Providers[p.getPackage()] = ref
				}
			}
			rpcRes.Options.ReplaceOnChanges = opts.ReplaceOnChanges
			rpcRes.Options.ReplaceWith, err = slice.MapError(opts.ReplaceWith, marshalToUrn)
			if err != nil {
				return nil, fmt.Errorf("marshaling replaceWith: %w", err)
			}
			rpcRes.Options.ReplacementTrigger, _, err = ctx.marshalReplacementTrigger(
				opts.ReplacementTrigger, ctx.state.keepOutputValues)
			if err != nil {
				return nil, err
			}
			rpcRes.Options.RetainOnDelete = &opts.RetainOnDelete
			rpcRes.Options.Version = opts.Version

			if opts.Import != nil {
				id, _, _, err := opts.Import.ToIDOutput().awaitID(ctx.ctx)
				if err != nil {
					return nil, fmt.Errorf("marshaling import ID: %w", err)
				}
				rpcRes.Options.Import = string(id)
			}

			if opts.Hooks != nil {
				mHooks, err := marshalResourceHooks(ctx.ctx, opts.Hooks)
				if err != nil {
					return nil, fmt.Errorf("marshaling hooks: %w", err)
				}
				rpcRes.Options.Hooks = mHooks
			}
		}

		return rpcRes, nil
	}

	err := func() error {
		ctx.state.callbacksLock.Lock()
		defer ctx.state.callbacksLock.Unlock()
		if ctx.state.callbacks == nil {
			c, err := newCallbackServer()
			if err != nil {
				return fmt.Errorf("creating callback server: %w", err)
			}
			ctx.state.callbacks = c
		}
		return nil
	}()
	if err != nil {
		return nil, err
	}

	cb, err := ctx.state.callbacks.RegisterCallback(callback)
	if err != nil {
		return nil, fmt.Errorf("registering callback: %w", err)
	}

	if mm, ok := ctx.state.monitor.(*mockMonitor); ok {
		mm.recordTransform(cb.Token, t)
	}

	return cb, nil
}

// registerInvokeTransform starts up a callback server if not already running and registers the given invoke transform.
func (ctx *Context) registerInvokeTransform(t InvokeTransform) (*pulumirpc.Callback, error) {
	if !ctx.state.supportsInvokeTransforms {
		return nil, errors.New("the Pulumi CLI does not support invoke transforms. Please update the Pulumi CLI")
	}

	// Wrap the transform in a callback function.
	callback := func(innerCtx context.Context, req []byte) (proto.Message, error) {
		var rpcReq pulumirpc.TransformInvokeRequest
		if err := proto.Unmarshal(req, &rpcReq); err != nil {
			return nil, fmt.Errorf("unmarshaling request: %w", err)
		}

		// Unmarshal the resource inputs.
		args, err := plugin.UnmarshalProperties(rpcReq.Args, plugin.MarshalOptions{
			KeepUnknowns:     true,
			KeepSecrets:      true,
			KeepResources:    true,
			KeepOutputValues: true,
		})
		if err != nil {
			return nil, fmt.Errorf("unmarshaling transform protobuf properties: %w", err)
		}

		unmarshalledArgs, err := unmarshalPropertyMap(ctx, args)
		if err != nil {
			return nil, fmt.Errorf("unmarshaling transform properties: %w", err)
		}

		var opts InvokeOptions
		if rpcReq.Options != nil {
			if rpcReq.Options.Provider != "" {
				opts.Provider = ctx.newDependencyProviderResourceFromRef(rpcReq.Options.Provider)
			}
			opts.Version = rpcReq.Options.Version
			opts.PluginDownloadURL = rpcReq.Options.PluginDownloadUrl
		}

		transformArgs := &InvokeTransformArgs{
			Token: rpcReq.Token,
			Args:  unmarshalledArgs,
			Opts:  opts,
		}

		res := t(innerCtx, transformArgs)
		rpcRes := &pulumirpc.TransformInvokeResponse{
			Args:    nil,
			Options: nil,
		}

		if res != nil {
			opts := res.Opts

			umArgs := res.Args
			if umArgs == nil {
				umArgs = Map{}
			}
			mArgs, _, err := marshalInput(umArgs, anyType)
			if err != nil {
				return nil, fmt.Errorf("marshaling properties: %w", err)
			}

			args = resource.PropertyMap{}
			if mArgs.IsObject() {
				args = mArgs.ObjectValue()
			}

			rpcRes.Args, err = plugin.MarshalProperties(
				args,
				plugin.MarshalOptions{
					KeepUnknowns:   true,
					KeepSecrets:    true,
					KeepResources:  ctx.state.keepResources,
					KeepByteString: ctx.state.keepByteString,
				},
			)
			if err != nil {
				return nil, fmt.Errorf("marshaling properties: %w", err)
			}

			rpcRes.Options = &pulumirpc.TransformInvokeOptions{}
			rpcRes.Options.PluginDownloadUrl = opts.PluginDownloadURL

			if opts.Provider != nil {
				rpcRes.Options.Provider, err = ctx.resolveProviderReference(opts.Provider)
				if err != nil {
					return nil, fmt.Errorf("marshaling provider: %w", err)
				}
			}
			rpcRes.Options.Version = opts.Version
		}

		return rpcRes, nil
	}

	err := func() error {
		ctx.state.callbacksLock.Lock()
		defer ctx.state.callbacksLock.Unlock()
		if ctx.state.callbacks == nil {
			c, err := newCallbackServer()
			if err != nil {
				return fmt.Errorf("creating callback server: %w", err)
			}
			ctx.state.callbacks = c
		}
		return nil
	}()
	if err != nil {
		return nil, err
	}

	cb, err := ctx.state.callbacks.RegisterCallback(callback)
	if err != nil {
		return nil, fmt.Errorf("registering callback: %w", err)
	}

	if mm, ok := ctx.state.monitor.(*mockMonitor); ok {
		mm.recordInvokeTransform(cb.Token, t)
	}

	return cb, nil
}

// Invoke will invoke a provider's function, identified by its token tok. This function call is synchronous.
//
// args and result must be pointers to struct values fields and appropriately tagged and typed for use with Pulumi.
func (ctx *Context) Invoke(tok string, args any, result any, opts ...InvokeOption) (err error) {
	return ctx.InvokePackage(tok, args, result, "" /* packageRef */, opts...)
}

// invokePackageRaw synchronously invokes the provider function tok with args marshaled per
// marshalOpts, returning the response properties, the invoke's direct dependencies (the
// resources its arguments depend on plus the DependsOn options), whether the result is known,
// and whether an argument was secret. Secret arguments are sent to the provider as raw values.
//
// If checkDependencies is set, the invoke is skipped with known=false while any argument
// is unknown or any dependency is pending creation. Plain invokes pass false: their
// arguments cannot contain outputs, and their resource-reference arguments are not
// existence-gated.
func (ctx *Context) invokePackageRaw(
	tok string, args any, marshalOpts *marshalOptions, checkDependencies bool, packageRef string,
	options invokeOptions, stackTrace *pulumirpc.StackTrace,
) (outProps resource.PropertyMap, deps []Resource, known, secret bool, err error) {
	if tok == "" {
		return nil, nil, false, false, errors.New("invoke token must not be empty")
	}

	if args == nil {
		args = struct{}{}
	}
	resolvedArgs, deps, err := marshalInputOptions(args, anyType, marshalOpts)
	if err != nil {
		return nil, nil, false, false, fmt.Errorf("marshaling arguments: %w", err)
	}
	secret = resolvedArgs.ContainsSecrets()

	var invokeDependsOn []string
	if checkDependencies {
		// The expanded set of dependencies, including children of components.
		depSet := map[URN]Resource{}
		if err := resourceDependencySet(deps).addDeps(ctx.ctx, depSet, nil); err != nil {
			return nil, nil, false, false, err
		}
		for _, d := range options.DependsOn {
			if err := d.addDeps(ctx.ctx, depSet, nil); err != nil {
				return nil, nil, false, false, err
			}
			switch d := d.(type) {
			case resourceDependencySet:
				deps = append(deps, d...)
			case *resourceArrayInputDependencySet:
				out := d.input.ToResourceArrayOutput()
				value, k, _, _, err := internal.AwaitOutput(ctx.Context(), out)
				if err != nil {
					return nil, nil, false, false, err
				}
				if !k {
					// We don't know what the dependencies are, so the result is unknown.
					return nil, deps, false, secret, nil
				}
				resources, ok := value.([]Resource)
				if !ok {
					return nil, nil, false, false, fmt.Errorf(
						"expected DependsOnInputs to resolve to []Resource, got %T", value)
				}
				deps = append(deps, resources...)
			default:
				// Unreachable.
				// We control all implementations of dependencySet.
				contract.Failf("Unknown dependencySet %T", d)
			}
		}

		if resolvedArgs.ContainsUnknowns() {
			return nil, deps, false, secret, nil
		}

		if ctx.state.supportsInvokeDependsOn {
			invokeDependsOn = make([]string, 0, len(depSet))
			for urn := range depSet {
				invokeDependsOn = append(invokeDependsOn, string(urn))
			}
		} else {
			// Older engines need the language to manage the await.
			//
			// DependsOn for resources is an ordering constraint for register
			// resource calls. If a resource R1 depends on a resource R2, the
			// register resource call for R2 will happen after R1. This is ensured
			// by awaiting the URN for each resource dependency before calling
			// register resource.
			//
			// For invokes, this causes a problem when running under preview. During
			// preview, register resource immediately returns with the URN, however
			// this does not tell us if the resource "exists".
			//
			// Instead of waiting for the dependency's URN, we wait for the ID. This
			// tells us that wether a physical resource exists (if the state does
			// not require a refresh), and we can avoid calling the invoke when it
			// is unknown.
			for _, d := range depSet {
				if r, ok := d.(CustomResource); ok {
					_, k, _, _, err := internal.AwaitOutput(ctx.Context(), r.ID())
					if err != nil {
						contract.Failf("Awaiting ID: %s", err)
					}
					if !k {
						return nil, deps, false, secret, nil
					}
				}
			}
		}
	}

	resolvedArgsMap := resource.PropertyMap{}
	if resolvedArgs.IsObject() {
		resolvedArgsMap = resolvedArgs.ObjectValue()
	}

	// Note that we're about to make an outstanding RPC request, so that we can rendezvous during shutdown.
	if err = ctx.beginRPC(); err != nil {
		return nil, nil, false, false, err
	}
	defer ctx.endRPC(err)

	var providerRef string
	providers, err := ctx.mergeProviders(tok, options.Parent, options.Provider, nil)
	if err != nil {
		return nil, nil, false, false, err
	}
	if provider := providers[getPackage(tok)]; provider != nil {
		pr, err := ctx.resolveProviderReference(provider)
		if err != nil {
			return nil, nil, false, false, err
		}
		providerRef = pr
	}

	rpcArgs, err := plugin.MarshalProperties(
		resolvedArgsMap,
		plugin.MarshalOptions{
			KeepUnknowns:   true,
			KeepSecrets:    false,
			KeepResources:  ctx.state.keepResources,
			KeepByteString: ctx.state.keepByteString,
		},
	)
	if err != nil {
		return nil, nil, false, false, fmt.Errorf("marshaling arguments: %w", err)
	}

	invokeSourcePosition := ctx.getInvokeSourcePosition(stackTrace)

	// Now, invoke the RPC to the provider synchronously.
	logging.V(9).Infof("Invoke(%s, #args=%d): RPC call being made synchronously", tok, len(resolvedArgsMap))
	resp, err := ctx.state.monitor.Invoke(ctx.ctx, &pulumirpc.ResourceInvokeRequest{
		Tok:                    tok,
		Args:                   rpcArgs,
		Provider:               providerRef,
		Version:                options.Version,
		PluginDownloadURL:      options.PluginDownloadURL,
		AcceptResources:        !disableResourceReferences,
		AcceptsByteString:      true,
		PackageRef:             packageRef,
		DependsOn:              invokeDependsOn,
		SourcePosition:         invokeSourcePosition,
		StackTrace:             stackTrace,
		ParentStackTraceHandle: ctx.state.parentStackTraceHandle,
	})
	if err != nil {
		logging.V(9).Infof("Invoke(%s, ...): error: %v", tok, err)
		return nil, nil, false, false, err
	}

	// If there were any failures from the provider, return them.
	if len(resp.Failures) > 0 {
		logging.V(9).Infof("Invoke(%s, ...): success: w/ %d failures", tok, len(resp.Failures))
		errs := make([]error, 0, len(resp.Failures))
		for _, failure := range resp.Failures {
			errs = append(errs, fmt.Errorf("%s invoke failed: %s (%s)", tok, failure.Reason, failure.Property))
		}
		return nil, nil, false, false, errors.Join(errs...)
	}

	// The engine declined to service the invoke because dependencies are pending creation.
	if resp.Unknown {
		return nil, deps, false, secret, nil
	}

	// Otherwise, simply unmarshal the output properties and return the result.
	outProps, err = plugin.UnmarshalProperties(
		resp.Return,
		plugin.MarshalOptions{
			KeepUnknowns:  true,
			KeepSecrets:   true,
			KeepResources: true,
		})
	if err != nil {
		return nil, nil, false, false, err
	}
	return outProps, deps, true, secret, nil
}

func validInvokeResult(resultV reflect.Value) bool {
	isPointer := resultV.Kind() == reflect.Pointer
	isMap := resultV.Elem().Kind() == reflect.Map && resultV.Elem().Type().Key().Kind() == reflect.String
	structOrMap := resultV.Elem().Kind() == reflect.Struct || isMap
	return isPointer && structOrMap
}

// InvokePackage will invoke a provider's function, identified by its token tok. This function call is synchronous.
//
// args and result must be pointers to struct values fields and appropriately tagged and typed for use with Pulumi.
func (ctx *Context) InvokePackage(
	tok string, args any, result any, packageRef string, opts ...InvokeOption,
) error {
	resultV := reflect.ValueOf(result)
	if !validInvokeResult(resultV) {
		return errors.New("result must be a pointer to a struct or map value")
	}

	invokeOpts := mergeInvokeOptions(opts...)
	invokeOpts.DependsOn = nil // Ignore the DependsOn option for direct invokes.

	outProps, _, _, _, err := ctx.invokePackageRaw(tok, args, &marshalOptions{ErrorOnOutput: true},
		false /* checkDependencies */, packageRef, *invokeOpts, ctx.getStackTrace(0))
	if err != nil {
		return err
	}
	hasSecret, err := unmarshalOutput(ctx, resource.NewProperty(outProps), resultV.Elem())

	if hasSecret {
		return errors.New("unexpected secret result returned to invoke call, " +
			"consider using the output-versioned variant of the invoke")
	}
	logging.V(9).Infof("Invoke(%s, ...): success: w/ %d outs (err=%v)", tok, len(outProps), err)
	return nil
}

// InvokePackageRaw is similar to InvokePackage except that it doesn't error out if the result has secrets.
// Instead, it returns a boolean indicating if the result has secrets.
func (ctx *Context) InvokePackageRaw(
	tok string, args any, result any, packageRef string, opts ...InvokeOption,
) (isSecret bool, err error) {
	resultV := reflect.ValueOf(result)
	if !validInvokeResult(resultV) {
		return false, errors.New("result must be a pointer to a struct or map value")
	}

	options := mergeInvokeOptions(opts...)
	outProps, _, _, _, err := ctx.invokePackageRaw(tok, args, &marshalOptions{ErrorOnOutput: true},
		false /* checkDependencies */, packageRef, *options, ctx.getStackTrace(0))
	if err != nil {
		return false, err
	}
	hasSecret, err := unmarshalOutput(ctx, resource.NewProperty(outProps), resultV.Elem())
	if err != nil {
		return false, err
	}
	logging.V(9).Infof("InvokePackageRaw(%s, ...): success: w/ %d outs (err=%v)", tok, len(outProps), err)
	return hasSecret, nil
}

// InvokeOutputOptions are the options that control the behavior of an InvokeOutput call.
type InvokeOutputOptions struct {
	// The package reference for parameterized providers.
	//
	// Deprecated: use PackageRefF instead.
	PackageRef string
	// PackageRefF lazily resolves the package reference for parameterized providers.
	//
	// When set, it takes precedence over PackageRef.
	PackageRefF func(*Context) (string, error)
	// The options provided by the user for the invoke call, such as `Provider`,
	// `Version, `DependsOn`, etc.
	InvokeOptions []InvokeOption
}

// InvokeOutput will invoke a provider's function, identified by its token tok. This function is
// used by generated SDK code for Output form invokes.
// `output` is used to determine the output type to return.
//
// Unlike Invoke, args may contain Inputs/Outputs. The invoke's resource dependencies are inferred
// from the arguments (in addition to any explicit DependsOn options), and if any argument is
// unknown the invoke is not performed and the result is unknown.
func (ctx *Context) InvokeOutput(
	tok string, args any, output Output, options InvokeOutputOptions,
) Output {
	stackTrace := ctx.getStackTrace(0)
	output = ctx.newOutput(reflect.TypeOf(output))

	go func() {
		packageRef := options.PackageRef
		if options.PackageRefF != nil {
			ref, err := options.PackageRefF(ctx)
			if err != nil {
				internal.RejectOutput(output, err)
				return
			}
			packageRef = ref
		}

		invokeOpts := mergeInvokeOptions(options.InvokeOptions...)
		outProps, deps, known, secret, err := ctx.invokePackageRaw(tok, args, nil, /* marshalOpts */
			true /* checkDependencies */, packageRef, *invokeOpts, stackTrace)
		if err != nil {
			internal.RejectOutput(output, err)
			return
		}

		dest := reflect.New(output.ElementType()).Elem()
		if !known {
			internal.ResolveOutput(output, dest.Interface(), false, secret, resourcesToInternal(deps))
			return
		}

		known = !outProps.ContainsUnknowns()
		respSecret, err := unmarshalOutput(ctx, resource.NewProperty(outProps), dest)
		if err != nil {
			internal.RejectOutput(output, err)
			return
		}
		internal.ResolveOutput(output, dest.Interface(), known, secret || respSecret, resourcesToInternal(deps))
	}()

	return output
}

// Call will invoke a provider call function, identified by its token tok.
//
// output is used to determine the output type to return; self is optional for methods.
func (ctx *Context) Call(tok string, args Input, output Output, self Resource, opts ...InvokeOption) (Output, error) {
	return ctx.CallPackage(tok, args, output, self, "" /* packageRef */, opts...)
}

// CallPackage will invoke a provider call function, identified by its token tok.
//
// output is used to determine the output type to return; self is optional for methods.
func (ctx *Context) CallPackage(
	tok string, args Input, output Output, self Resource, packageRef string, opts ...InvokeOption,
) (Output, error) {
	if tok == "" {
		return nil, errors.New("call token must not be empty")
	}

	output = ctx.newOutput(reflect.TypeOf(output))

	options, err := NewInvokeOptions(opts...)
	if err != nil {
		return nil, err
	}

	// Note that we're about to make an outstanding RPC request, so that we can rendezvous during shutdown.
	if err := ctx.beginRPC(); err != nil {
		return nil, err
	}

	prepareCallRequest := func() (*pulumirpc.ResourceCallRequest, error) {
		// Determine the provider, version and url to use.
		var provider ProviderResource
		var version string
		var pluginURL string
		if self != nil {
			provider = self.getProvider()
			version = self.getVersion()
			pluginURL = self.getPluginDownloadURL()
		} else {
			providers, err := ctx.mergeProviders(tok, options.Parent, options.Provider, nil)
			if err != nil {
				return nil, err
			}
			provider = providers[getPackage(tok)]
			version = options.Version
			pluginURL = options.PluginDownloadURL
		}
		var providerRef string
		if provider != nil {
			pr, err := ctx.resolveProviderReference(provider)
			if err != nil {
				return nil, err
			}
			providerRef = pr
		}

		// Serialize all args, first by awaiting them, and then marshaling them to the requisite gRPC values.
		resolvedArgs, argDeps, _, err := marshalInputsOptions(args, &marshalOptions{
			// Exclude resource references from `argDependencies` when serializing inputs for call.
			// This way, providers creating output instances based on `argDependencies` won't create
			// outputs for properties that only contain resource references.
			ExcludeResourceRefsFromDeps: ctx.state.keepResources,
		})
		if err != nil {
			return nil, fmt.Errorf("marshaling args: %w", err)
		}

		// If we have a value for self, add it to the arguments.
		if self != nil {
			var deps []URN
			resolvedSelf, selfDeps, err := marshalInputOptions(self, reflect.TypeOf(self), &marshalOptions{
				// Exclude resource references from `argDependencies` when serializing inputs for call.
				// This way, providers creating output instances based on `argDependencies` won't create
				// outputs for properties that only contain resource references.
				ExcludeResourceRefsFromDeps: ctx.state.keepResources,
			})
			if err != nil {
				return nil, fmt.Errorf("marshaling __self__: %w", err)
			}
			for _, dep := range selfDeps {
				depURN, _, _, err := dep.URN().awaitURN(context.TODO())
				if err != nil {
					return nil, err
				}
				deps = append(deps, depURN)
			}
			resolvedArgs["__self__"] = resolvedSelf
			argDeps["__self__"] = deps
		}

		// Marshal all properties for the RPC call.
		rpcArgs, err := plugin.MarshalProperties(
			resolvedArgs,
			plugin.MarshalOptions{
				KeepUnknowns:     true,
				KeepSecrets:      true,
				KeepResources:    ctx.state.keepResources,
				KeepByteString:   ctx.state.keepByteString,
				KeepOutputValues: ctx.state.keepOutputValues,
			})
		if err != nil {
			return nil, fmt.Errorf("marshaling args: %w", err)
		}

		// Convert the arg dependencies map for RPC and remove duplicates.
		rpcArgDeps := make(map[string]*pulumirpc.ResourceCallRequest_ArgumentDependencies)
		for k, deps := range argDeps {
			slices.Sort(deps)

			urns := slice.Prealloc[string](len(deps))
			for i, d := range deps {
				if i > 0 && urns[i-1] == string(d) {
					continue
				}
				urns = append(urns, string(d))
			}

			rpcArgDeps[k] = &pulumirpc.ResourceCallRequest_ArgumentDependencies{
				Urns: urns,
			}
		}

		return &pulumirpc.ResourceCallRequest{
			Tok:               tok,
			Args:              rpcArgs,
			ArgDependencies:   rpcArgDeps,
			Provider:          providerRef,
			Version:           version,
			PluginDownloadURL: pluginURL,
			PackageRef:        packageRef,
			AcceptsByteString: true,
		}, nil
	}

	// Kick off the call.
	go func() {
		var ret *structpb.Struct
		var deps []Resource
		var err error
		defer func() {
			defer ctx.endRPC(err)

			var outprops resource.PropertyMap
			if err == nil {
				outprops, err = plugin.UnmarshalProperties(ret, plugin.MarshalOptions{
					KeepUnknowns:  true,
					KeepSecrets:   true,
					KeepResources: true,
				})
			}
			if err != nil {
				logging.V(9).Infof("Call(%s, ...): success: w/ unmarshal error: %v", tok, err)
				internal.RejectOutput(output, err)
				return
			}

			// Allocate storage for the unmarshalled output.
			var secret bool
			dest := reflect.New(output.ElementType()).Elem()
			known := !outprops.ContainsUnknowns()
			secret, err = unmarshalOutput(ctx, resource.NewProperty(outprops), dest)
			if err != nil {
				internal.RejectOutput(output, err)
			} else {
				internal.ResolveOutput(output, dest.Interface(), known, secret, resourcesToInternal(deps))
			}

			logging.V(9).Infof("Call(%s, ...): success: w/ %d outs (err=%v)", tok, len(outprops), err)
		}()

		// Prepare the RPC request.
		var req *pulumirpc.ResourceCallRequest
		req, err = prepareCallRequest()
		if err != nil {
			return
		}

		// Now, call the RPC.
		var resp *pulumirpc.CallResponse
		logging.V(9).Infof("Call(%s): Goroutine spawned, RPC call being made", tok)
		resp, err = ctx.state.monitor.Call(ctx.ctx, req)
		if err != nil {
			logging.V(9).Infof("Call(%s, ...): error: %v", tok, err)
		} else if len(resp.Failures) > 0 {
			logging.V(9).Infof("Call(%s, ...): success: w/ %d failures", tok, len(resp.Failures))
			errs := make([]error, 0, len(resp.Failures))
			for _, failure := range resp.Failures {
				errs = append(errs, fmt.Errorf("%s call failed: %s (%s)", tok, failure.Reason, failure.Property))
			}
			err = errors.Join(errs...)
		}

		if resp != nil {
			ret = resp.Return

			// Combine the individual dependencies into a single set of dependency resources.
			urns := make(map[string]struct{})
			for _, returnDependencies := range resp.GetReturnDependencies() {
				for _, urn := range returnDependencies.GetUrns() {
					urns[urn] = struct{}{}
				}
			}
			for urn := range urns {
				deps = append(deps, ctx.newDependencyResource(URN(urn)))
			}
		}
	}()

	return output, nil
}

// CallPackageSingle is like CallPackage, but extracts a single entry from a map for scalar return
// values from providers.
func (ctx *Context) CallPackageSingle(
	tok string, args Input, output Output, self Resource, packageRef string, opts ...InvokeOption,
) (Output, error) {
	intermediary, err := ctx.CallPackage(tok, args, AnyOutput{}, self, packageRef, opts...)
	if err != nil {
		return nil, err
	}

	intermediary = intermediary.ApplyT(func(r any) (any, error) {
		zeroType := reflect.Zero(reflect.TypeOf(output.ElementType())).Interface()

		// if the result is an object return the first element
		v := reflect.ValueOf(r)

		if v.Kind() == reflect.Pointer {
			// Check if the pointer is nil
			if v.IsNil() {
				return zeroType, errors.New("input cannot be a nil pointer")
			}
			// Get the element the pointer points to
			v = v.Elem()
		}

		if v.Kind() != reflect.Map {
			return zeroType, errors.New("result must be a map, but was a " + v.Kind().String())
		}

		asMap := v.Interface().(map[string]any)
		if len(asMap) != 1 {
			return zeroType, errors.New("result must have exactly one element")
		}

		result := slices.Collect(maps.Values(asMap))[0]
		if resultType := reflect.TypeOf(result); resultType != output.ElementType() {
			return zeroType, fmt.Errorf("result field type %s does not match expected type %s", resultType, output.ElementType())
		}

		return result, nil
	})

	outputState := internal.GetOutputState(intermediary.(AnyOutput))
	if outputState == nil {
		return nil, errors.New("intermediary output state is nil")
	}

	resValue := reflect.New(reflect.TypeOf(output)).Elem()
	internal.SetOutputState(resValue, outputState)
	res := resValue.Interface().(Output)

	return res, nil
}

// ReadResource reads an existing custom resource's state from the resource monitor. t is the fully qualified type
// token and name is the "name" part to use in creating a stable and globally unique URN for the object. id is the ID
// of the resource to read, and props contains any state necessary to perform the read (typically props will be nil).
// opts contains optional settings that govern the way the resource is managed.
//
// The value passed to resource must be a pointer to a struct. The fields of this struct that correspond to output
// properties of the resource must have types that are assignable from Output, and must have a `pulumi` tag that
// records the name of the corresponding output property. The struct must embed the CustomResourceState type.
//
// For example, given a custom resource with an int-typed output "foo" and a string-typed output "bar", one would
// define the following CustomResource type:
//
//	type MyResource struct {
//	    pulumi.CustomResourceState
//
//	    Foo pulumi.IntOutput    `pulumi:"foo"`
//	    Bar pulumi.StringOutput `pulumi:"bar"`
//	}
//
// And invoke ReadResource like so:
//
//	var resource MyResource
//	err := ctx.ReadResource(tok, name, id, nil, &resource, opts...)
func (ctx *Context) ReadResource(
	t, name string, id IDInput, props Input, resource CustomResource, opts ...ResourceOption,
) error {
	return ctx.readPackageResource(t, name, id, props, resource, "" /* packageRef */, opts...)
}

// ReadPackageResource reads an existing custom resource's state from the resource monitor. t is the fully qualified
// type token and name is the "name" part to use in creating a stable and globally unique URN for the object. id is the
// ID of the resource to read, and props contains any state necessary to perform the read (typically props will be nil).
// opts contains optional settings that govern the way the resource is managed.
//
// The value passed to resource must be a pointer to a struct. The fields of this struct that correspond to output
// properties of the resource must have types that are assignable from Output, and must have a `pulumi` tag that records
// the name of the corresponding output property. The struct must embed the CustomResourceState type.
//
// For example, given a custom resource with an int-typed output "foo" and a string-typed output "bar", one would define
// the following CustomResource type:
//
//	type MyResource struct {
//	    pulumi.CustomResourceState
//
//	    Foo pulumi.IntOutput    `pulumi:"foo"`
//	    Bar pulumi.StringOutput `pulumi:"bar"`
//	}
//
// And invoke ReadPackageResource like so:
//
//	var resource MyResource
//	err := ctx.ReadPackageResource(tok, name, id, nil, &resource, opts...)
func (ctx *Context) ReadPackageResource(
	t, name string, id IDInput, props Input, resource CustomResource, packageRef string, opts ...ResourceOption,
) error {
	return ctx.readPackageResource(t, name, id, props, resource, packageRef, opts...)
}

func (ctx *Context) readPackageResource(
	t, name string, id IDInput, props Input, resource CustomResource, packageRef string, opts ...ResourceOption,
) error {
	if t == "" {
		return errors.New("resource type argument cannot be empty")
	} else if name == "" {
		return errors.New("resource name argument (for URN creation) cannot be empty")
	} else if id == nil {
		return errors.New("resource ID is required for lookup and cannot be empty")
	}

	if props != nil {
		propsType := reflect.TypeOf(props)
		if propsType.Kind() == reflect.Pointer {
			propsType = propsType.Elem()
		}
		//nolint:staticcheck // Not applying de-morgens law right now
		if !(propsType.Kind() == reflect.Struct ||
			(propsType.Kind() == reflect.Map && propsType.Key().Kind() == reflect.String)) {
			return errors.New("props must be a struct or map or a pointer to a struct or map")
		}
	}

	options := merge(opts...)
	parent := options.Parent
	if options.Parent == nil {
		options.Parent = ctx.state.stack
	}

	// Before anything else, if there are transformations registered, give them a chance to run to modify the
	// user-provided properties and options assigned to this resource.
	var transformations []ResourceTransformation
	var err error
	props, options, transformations, err = applyTransformations(t, name, props, resource, opts, options)
	if err != nil {
		return err
	}

	// Collapse aliases to URNs.
	var aliasURNs []URNOutput
	if options.Aliases != nil {
		aliasURNs = make([]URNOutput, len(options.Aliases))
		project, stack := ctx.Project(), ctx.Stack()
		for i, alias := range options.Aliases {
			aliasURN, err := alias.collapseToURN(name, t, parent, project, stack)
			if err != nil {
				return fmt.Errorf("failed to collapse alias to URN: %w", err)
			}
			aliasURNs[i] = aliasURN
		}
	}

	if options.DeletedWith != nil && !ctx.state.supportsDeletedWith {
		return errors.New("the Pulumi CLI does not support the DeletedWith option. Please update the Pulumi CLI")
	}

	if options.ReplaceWith != nil && !ctx.state.supportsReplaceWith {
		return errors.New("the Pulumi CLI does not support the ReplaceWith option. Please update the Pulumi CLI")
	}

	// Note that we're about to make an outstanding RPC request, so that we can rendezvous during shutdown.
	if err := ctx.beginRPC(); err != nil {
		return err
	}

	// Merge providers.
	providers, err := ctx.mergeProviders(t, options.Parent, options.Provider, options.Providers)
	if err != nil {
		return err
	}

	// Get the provider for the resource.
	provider := ctx.getProvider(t, packageRef, options.Provider, providers)
	protect := options.Protect
	if parent != nil && protect == nil {
		protect = parent.getProtect()
	}

	// Create resolvers for the resource's outputs.
	res := ctx.makeResourceState(t, name, resource, providers, provider, protect,
		options.Version, options.PluginDownloadURL, aliasURNs, transformations)

	stackTrace := ctx.getStackTrace(0)
	// The source position assumes two intermediate frames between this function and user code.
	// These are the public entry point and the generated getter.
	sourcePosition := ctx.getSourcePosition(3)

	// Kick off the resource read operation.  This will happen asynchronously and resolve the above properties.
	go func() {
		// No matter the outcome, make sure all promises are resolved and that we've signaled completion of this RPC.
		var urn, resID string
		var inputs *resourceInputs
		var state *structpb.Struct
		var keepUnknowns bool
		var err error
		defer func() {
			res.resolve(ctx, err, inputs, urn, resID, state, nil, keepUnknowns)
			ctx.endRPC(err)
		}()

		idToRead, known, _, err := id.ToIDOutput().awaitID(context.TODO())
		if !known || err != nil {
			return
		}

		// Prepare the inputs for an impending operation.
		inputs, err = ctx.prepareResourceInputs(resource, props, t, options, res, false /* remote */, true /* custom */)
		if err != nil {
			return
		}

		logging.V(9).Infof("ReadResource(%s, %s): Goroutine spawned, RPC call being made", t, name)
		resp, err := ctx.state.monitor.ReadResource(ctx.ctx, &pulumirpc.ReadResourceRequest{
			Type:                    t,
			Name:                    name,
			Parent:                  inputs.parent,
			Properties:              inputs.rpcProps,
			Provider:                inputs.provider,
			Dependencies:            inputs.deps,
			Id:                      string(idToRead),
			AcceptSecrets:           true,
			AcceptResources:         !disableResourceReferences,
			AcceptsByteString:       true,
			AdditionalSecretOutputs: inputs.additionalSecretOutputs,
			SourcePosition:          sourcePosition,
			StackTrace:              stackTrace,
			ParentStackTraceHandle:  ctx.state.parentStackTraceHandle,
			PackageRef:              packageRef,
		})
		if err != nil {
			logging.V(9).Infof("ReadResource(%s, %s): error: %v", t, name, err)
		} else {
			logging.V(9).Infof("ReadResource(%s, %s): success: %s %s ...", t, name, resp.Urn, id)
		}
		if resp != nil {
			urn = resp.Urn
			state = resp.Properties
			// A skipped read reports Unknown=true and a failed read reports a non-success result;
			// resolve outputs as unknown in both cases so dependents propagate unknowns instead of
			// seeing empty values as real.
			if resp.Result != pulumirpc.Result_SUCCESS {
				state = nil
			}
			keepUnknowns = resp.Result != pulumirpc.Result_SUCCESS || resp.Unknown
			// Prefer the id returned by the provider's Read, which may differ from the id
			// supplied on the request. An empty response id during preview means "unknown"
			// (resolve() will mark the output as computed); during update it indicates an
			// older engine that did not populate the field, so fall back to the request id.
			switch {
			case resp.Id != "":
				resID = resp.Id
			case ctx.DryRun():
				resID = ""
			default:
				resID = string(idToRead)
			}
		}
	}()

	return nil
}

// ExistsResource checks whether a resource with the given type and ID exists, using the specified package
// reference, which may be empty. The ID is the provider ID used to look the resource up, as for an import. It
// returns a BoolOutput that resolves to true if the resource exists, false otherwise.
func (ctx *Context) ExistsResource(
	t string, id StringInput, props Input, packageRef string, opts ...ResourceOption,
) BoolOutput {
	output := ctx.newOutput(reflect.TypeFor[BoolOutput]())

	go func() {
		options := merge(opts...)
		if options.Parent == nil {
			options.Parent = ctx.state.stack
		}

		// Merge providers.
		providers, err := ctx.mergeProviders(t, options.Parent, options.Provider, options.Providers)
		if err != nil {
			internal.RejectOutput(output, err)
			return
		}

		// Get the provider for the resource.
		provider := ctx.getProvider(t, packageRef, options.Provider, providers)

		// Resolve the provider reference.
		var providerRef string
		if provider != nil {
			pr, err := ctx.resolveProviderReference(provider)
			if err != nil {
				internal.RejectOutput(output, err)
				return
			}
			providerRef = pr
		}

		// Resolve the parent URN.
		var parentURN string
		if options.Parent != nil {
			urn, _, _, err := options.Parent.URN().awaitURN(context.TODO())
			if err != nil {
				internal.RejectOutput(output, err)
				return
			}
			parentURN = string(urn)
		}

		// Await the ID.
		idToCheck, known, _, _, err := internal.AwaitOutput(context.TODO(), id.ToStringOutput())
		if err != nil {
			internal.RejectOutput(output, err)
			return
		}
		if !known {
			internal.ResolveOutput(output, false, false /* known */, false /* secret */, nil)
			return
		}

		// Serialize properties if provided.
		var rpcProps *structpb.Struct
		if props != nil {
			resolvedProps, _, _, err := marshalInputs(props)
			if err != nil {
				internal.RejectOutput(output, err)
				return
			}
			rpcProps, err = plugin.MarshalProperties(
				resolvedProps,
				plugin.MarshalOptions{
					KeepUnknowns:  true,
					KeepSecrets:   true,
					KeepResources: ctx.state.keepResources,
				})
			if err != nil {
				internal.RejectOutput(output, err)
				return
			}
		}

		logging.V(9).Infof("ExistsResource(%s): RPC call being made", t)
		resp, err := ctx.state.monitor.ExistsResource(ctx.ctx, &pulumirpc.ExistsResourceRequest{
			Type:              t,
			Id:                idToCheck.(string),
			Parent:            parentURN,
			Properties:        rpcProps,
			Provider:          providerRef,
			Version:           options.Version,
			PluginDownloadURL: options.PluginDownloadURL,
			PackageRef:        packageRef,
		})
		if err != nil {
			logging.V(9).Infof("ExistsResource(%s): error: %v", t, err)
			internal.RejectOutput(output, err)
			return
		}

		logging.V(9).Infof("ExistsResource(%s): success: exists=%v unknown=%v", t, resp.Exists, resp.Unknown)
		internal.ResolveOutput(output, resp.Exists, !resp.Unknown, false /* secret */, nil)
	}()

	return output.(BoolOutput)
}

func (ctx *Context) getResource(urn string) (*pulumirpc.RegisterResourceResponse, error) {
	// This is a resource that already exists. Read its state from the engine.
	resolvedArgsMap := resource.NewPropertyMapFromMap(map[string]any{
		"urn": urn,
	})

	rpcArgs, err := plugin.MarshalProperties(
		resolvedArgsMap,
		plugin.MarshalOptions{
			KeepUnknowns:   true,
			KeepSecrets:    true,
			KeepResources:  ctx.state.keepResources,
			KeepByteString: ctx.state.keepByteString,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("marshaling arguments: %w", err)
	}

	tok := "pulumi:pulumi:getResource"
	logging.V(9).Infof("Invoke(%s, #args=%d): RPC call being made synchronously", tok, len(resolvedArgsMap))
	resp, err := ctx.state.monitor.Invoke(ctx.ctx, &pulumirpc.ResourceInvokeRequest{
		Tok:               "pulumi:pulumi:getResource",
		Args:              rpcArgs,
		AcceptResources:   !disableResourceReferences,
		AcceptsByteString: true,
	})
	if err != nil {
		return nil, fmt.Errorf("invoke(%s, ...): error: %w", tok, err)
	}

	// If there were any failures from the provider, return them.
	if len(resp.Failures) > 0 {
		logging.V(9).Infof("Invoke(%s, ...): success: w/ %d failures", tok, len(resp.Failures))
		errs := make([]error, 0, len(resp.Failures))
		for _, failure := range resp.Failures {
			errs = append(errs, fmt.Errorf("%s invoke failed: %s (%s)", tok, failure.Reason, failure.Property))
		}
		return nil, errors.Join(errs...)
	}

	return &pulumirpc.RegisterResourceResponse{
		Urn:    resp.Return.Fields["urn"].GetStringValue(),
		Id:     resp.Return.Fields["id"].GetStringValue(),
		Object: resp.Return.Fields["state"].GetStructValue(),
	}, nil
}

// registerResourceHook starts up a callback server if not already running and registers the given hook function.
func (ctx *Context) registerResourceHook(f ResourceHookFunction) (*pulumirpc.Callback, error) {
	if !ctx.state.supportsResourceHooks {
		return nil, errors.New("the Pulumi CLI does not support resource hooks. Please update the Pulumi CLI")
	}

	// Wrap the transform in a callback function.
	callback := func(innerCtx context.Context, request []byte) (proto.Message, error) {
		var req pulumirpc.ResourceHookRequest
		err := proto.Unmarshal(request, &req)
		if err != nil {
			return nil, fmt.Errorf("unmarshaling request: %w", err)
		}
		var newInputs, oldInputs, newOutputs, oldOutputs resource.PropertyMap
		mOpts := plugin.MarshalOptions{
			KeepUnknowns:     true,
			KeepSecrets:      true,
			KeepResources:    true,
			KeepOutputValues: true,
		}
		if req.NewInputs != nil {
			newInputs, err = plugin.UnmarshalProperties(req.NewInputs, mOpts)
			if err != nil {
				return nil, fmt.Errorf("unmarshaling new inputs: %w", err)
			}
		}
		if req.OldInputs != nil {
			oldInputs, err = plugin.UnmarshalProperties(req.OldInputs, mOpts)
			if err != nil {
				return nil, fmt.Errorf("unmarshaling old inputs: %w", err)
			}
		}
		if req.NewOutputs != nil {
			newOutputs, err = plugin.UnmarshalProperties(req.NewOutputs, mOpts)
			if err != nil {
				return nil, fmt.Errorf("unmarshaling new outputs: %w", err)
			}
		}
		if req.OldOutputs != nil {
			oldOutputs, err = plugin.UnmarshalProperties(req.OldOutputs, mOpts)
			if err != nil {
				return nil, fmt.Errorf("unmarshaling old outputs: %w", err)
			}
		}
		args := &ResourceHookArgs{
			URN:        URN(req.Urn),
			ID:         ID(req.Id),
			Name:       req.Name,
			Type:       tokens.Type(req.Type),
			NewInputs:  newInputs,
			OldInputs:  oldInputs,
			NewOutputs: newOutputs,
			OldOutputs: oldOutputs,
		}
		if err := f(args); err != nil {
			return &pulumirpc.ResourceHookResponse{
				Error: err.Error(),
			}, nil
		}
		return &pulumirpc.ResourceHookResponse{}, nil
	}

	err := func() error {
		ctx.state.callbacksLock.Lock()
		defer ctx.state.callbacksLock.Unlock()
		if ctx.state.callbacks == nil {
			c, err := newCallbackServer()
			if err != nil {
				return fmt.Errorf("creating callback server: %w", err)
			}
			ctx.state.callbacks = c
		}
		return nil
	}()
	if err != nil {
		return nil, err
	}

	cb, err := ctx.state.callbacks.RegisterCallback(callback)
	if err != nil {
		return nil, fmt.Errorf("registering callback: %w", err)
	}

	return cb, nil
}

// registerErrorHook starts up a callback server if not already running and registers the given hook function.
func (ctx *Context) registerErrorHook(f ErrorHookFunction) (*pulumirpc.Callback, error) {
	if !ctx.state.supportsErrorHooks {
		return nil, errors.New("the Pulumi CLI does not support error hooks. Please update the Pulumi CLI")
	}

	// Wrap the transform in a callback function.
	callback := func(innerCtx context.Context, request []byte) (proto.Message, error) {
		var req pulumirpc.ErrorHookRequest
		err := proto.Unmarshal(request, &req)
		if err != nil {
			return nil, fmt.Errorf("unmarshaling request: %w", err)
		}
		var newInputs, oldInputs, oldOutputs resource.PropertyMap
		mOpts := plugin.MarshalOptions{
			KeepUnknowns:     true,
			KeepSecrets:      true,
			KeepResources:    true,
			KeepOutputValues: true,
		}
		if req.NewInputs != nil {
			newInputs, err = plugin.UnmarshalProperties(req.NewInputs, mOpts)
			if err != nil {
				return nil, fmt.Errorf("unmarshaling new inputs: %w", err)
			}
		}
		if req.OldInputs != nil {
			oldInputs, err = plugin.UnmarshalProperties(req.OldInputs, mOpts)
			if err != nil {
				return nil, fmt.Errorf("unmarshaling old inputs: %w", err)
			}
		}
		if req.OldOutputs != nil {
			oldOutputs, err = plugin.UnmarshalProperties(req.OldOutputs, mOpts)
			if err != nil {
				return nil, fmt.Errorf("unmarshaling old outputs: %w", err)
			}
		}
		args := &ErrorHookArgs{
			URN:             URN(req.Urn),
			ID:              ID(req.Id),
			Name:            req.Name,
			Type:            tokens.Type(req.Type),
			NewInputs:       newInputs,
			OldInputs:       oldInputs,
			OldOutputs:      oldOutputs,
			FailedOperation: req.FailedOperation,
			Errors:          req.Errors,
		}
		retry, err := f(args)
		if err != nil {
			return &pulumirpc.ErrorHookResponse{
				Error: err.Error(),
			}, nil
		}
		return &pulumirpc.ErrorHookResponse{
			Retry: retry,
		}, nil
	}

	err := func() error {
		ctx.state.callbacksLock.Lock()
		defer ctx.state.callbacksLock.Unlock()
		if ctx.state.callbacks == nil {
			c, err := newCallbackServer()
			if err != nil {
				return fmt.Errorf("creating callback server: %w", err)
			}
			ctx.state.callbacks = c
		}
		return nil
	}()
	if err != nil {
		return nil, err
	}

	cb, err := ctx.state.callbacks.RegisterCallback(callback)
	if err != nil {
		return nil, fmt.Errorf("registering callback: %w", err)
	}

	return cb, nil
}

func (ctx *Context) registerResource(
	t, name string, props Input, resource Resource, remote bool, packageRef string, opts ...ResourceOption,
) error {
	if t == "" {
		return errors.New("resource type argument cannot be empty")
	} else if name == "" {
		return errors.New("resource name argument (for URN creation) cannot be empty")
	}

	if _, isProvider := resource.(ProviderResource); isProvider && !strings.HasPrefix(t, "pulumi:providers:") {
		return errors.New("provider resource type must begin with \"pulumi:providers:\"")
	}

	if props != nil {
		propsType := reflect.TypeOf(props)
		if propsType.Kind() == reflect.Pointer {
			propsType = propsType.Elem()
		}
		//nolint:staticcheck // Not applying de-morgens law right now
		if !(propsType.Kind() == reflect.Struct ||
			(propsType.Kind() == reflect.Map && propsType.Key().Kind() == reflect.String)) {
			return errors.New("props must be a struct or map or a pointer to a struct or map")
		}
	}

	options := merge(opts...)

	if parent := options.Parent; parent != nil && internal.GetOutputState(parent.URN()) == nil {
		// Guard against uninitialized parent resources to prevent
		// panics from invalid state further down the line.
		// Uninitialized parent resources won't have a URN.

		resourceType := "resource"
		registerMethod := "RegisterResource"
		if _, parentIsCustom := parent.(CustomResource); !parentIsCustom {
			resourceType = "component resource"
			registerMethod = "RegisterComponentResource"
		}
		err := ctx.Log.Warn(fmt.Sprintf(
			"Ignoring %v %T (parent of %v :: %v) because it was not registered with %v",
			resourceType, parent, name, t, registerMethod), nil /* args */)
		contract.IgnoreError(err)

		options.Parent = nil
	}

	_, custom := resource.(CustomResource)
	isRemoteComponentOrRehydratedComponent := !custom && (remote || options.URN != "")
	if isRemoteComponentOrRehydratedComponent {
		resource.setKeepDependency()
	}

	parent := options.Parent
	if options.Parent == nil {
		options.Parent = ctx.state.stack
	}

	// Before anything else, if there are transformations registered, give them a chance to run to modify the
	// user-provided properties and options assigned to this resource.
	props, options, transformations, err := applyTransformations(t, name, props, resource, opts, options)
	if err != nil {
		return err
	}

	// Collapse aliases to URNs.
	var aliasURNs []URNOutput
	if options.Aliases != nil {
		aliasURNs = make([]URNOutput, len(options.Aliases))
		project, stack := ctx.Project(), ctx.Stack()
		for i, alias := range options.Aliases {
			aliasURN, err := alias.collapseToURN(name, t, parent, project, stack)
			if err != nil {
				return fmt.Errorf("failed to collapse alias to URN: %w", err)
			}
			aliasURNs[i] = aliasURN
		}
	}

	// Note that we're about to make an outstanding RPC request, so that we can rendezvous during shutdown.
	if err := ctx.beginRPC(); err != nil {
		return err
	}

	// Merge providers.
	providers, err := ctx.mergeProviders(t, options.Parent, options.Provider, options.Providers)
	if err != nil {
		return err
	}

	// Get the provider for the resource.
	provider := ctx.getProvider(t, packageRef, options.Provider, providers)
	protect := options.Protect
	if parent != nil && protect == nil {
		protect = parent.getProtect()
	}

	// Create resolvers for the resource's outputs.
	resState := ctx.makeResourceState(t, name, resource, providers, provider, protect,
		options.Version, options.PluginDownloadURL, aliasURNs, transformations)

	stackTrace := ctx.getStackTrace(0)
	// The source position assumes two intermediate frames between this function and user code.
	// These are the public entry point and the generated constructor.
	sourcePosition := ctx.getSourcePosition(3)

	// Kick off the resource registration.  If we are actually performing a deployment, the resulting properties
	// will be resolved asynchronously as the RPC operation completes.  If we're just planning, values won't resolve.
	go func() {
		// No matter the outcome, make sure all promises are resolved and that we've signaled completion of this RPC.
		var urn, resID string
		var inputs *resourceInputs
		var state *structpb.Struct
		deps := make(map[string][]Resource)
		var err error
		keepUnknowns := false
		defer func() {
			resState.resolve(ctx, err, inputs, urn, resID, state, deps, keepUnknowns)
			ctx.endRPC(err)
		}()

		// Register the transform functions
		transforms := make([]*pulumirpc.Callback, 0, len(options.Transforms))
		for _, t := range options.Transforms {
			var cb *pulumirpc.Callback
			cb, err = ctx.registerTransform(t)
			if err != nil {
				return
			}
			transforms = append(transforms, cb)
		}

		// Register the state migration functions.
		stateMigrations := make([]*pulumirpc.Callback, 0, len(options.StateMigrations))
		for _, migration := range options.StateMigrations {
			var cb *pulumirpc.Callback
			cb, err = ctx.registerStateMigration(migration)
			if err != nil {
				return
			}
			stateMigrations = append(stateMigrations, cb)
		}

		// Collect all the hooks, waiting for their registrations.
		var hooks *pulumirpc.RegisterResourceRequest_ResourceHooksBinding
		if options.Hooks != nil {
			mHooks, hooksErr := marshalResourceHooks(ctx.ctx, options.Hooks)
			if hooksErr != nil {
				logging.V(9).Infof("marshalResourceHooks(%s, %s): error: %v", t, name, err)
				return
			}
			hooks = mHooks
		}

		// Prepare the inputs for an impending operation.
		inputs, err = ctx.prepareResourceInputs(resource, props, t, options, resState, remote, custom)
		if err != nil {
			return
		}

		// initialize both aliases and aliasURNs slices as nil
		// depending on supportsAliasSpecs flag, one of them will be populated
		// and sent off to the engine for registring the resource
		var (
			aliasURNs []string
			aliases   []*pulumirpc.Alias
		)

		if !ctx.state.supportsAliasSpecs {
			aliasURNs = make([]string, len(inputs.aliases))
			for i, alias := range inputs.aliases {
				aliasURNs[i] = alias.GetUrn()
			}
		} else {
			aliases = inputs.aliases
		}

		var resp *pulumirpc.RegisterResourceResponse
		if options.URN != "" {
			resp, err = ctx.getResource(options.URN)
			if err != nil {
				logging.V(9).Infof("getResource(%s, %s): error: %v", t, name, err)
			} else {
				logging.V(9).Infof("getResource(%s, %s): success: %s %s ...", t, name, resp.Urn, resp.Id)
			}
		} else {
			logging.V(9).Infof("RegisterResource(%s, %s): Goroutine spawned, RPC call being made", t, name)

			var deleteBeforeReplace bool
			if options.DeleteBeforeReplace != nil {
				deleteBeforeReplace = *options.DeleteBeforeReplace
			}

			resp, err = ctx.state.monitor.RegisterResource(ctx.ctx, &pulumirpc.RegisterResourceRequest{
				Type:                       t,
				Name:                       name,
				Parent:                     inputs.parent,
				Object:                     inputs.rpcProps,
				Custom:                     custom,
				Protect:                    inputs.protect,
				Dependencies:               inputs.deps,
				Provider:                   inputs.provider,
				Providers:                  inputs.providers,
				PropertyDependencies:       inputs.rpcPropertyDeps,
				DeleteBeforeReplace:        deleteBeforeReplace,
				DeleteBeforeReplaceDefined: inputs.deleteBeforeReplace != nil,
				ImportId:                   inputs.importID,
				CustomTimeouts:             inputs.customTimeouts,
				IgnoreChanges:              inputs.ignoreChanges,
				AliasURNs:                  aliasURNs,
				Aliases:                    aliases,
				AcceptSecrets:              true,
				AcceptResources:            !disableResourceReferences,
				AcceptsByteString:          true,
				AdditionalSecretOutputs:    inputs.additionalSecretOutputs,
				Version:                    inputs.version,
				PluginDownloadURL:          inputs.pluginDownloadURL,
				Remote:                     remote,
				ReplaceOnChanges:           inputs.replaceOnChanges,
				ReplacementTrigger:         inputs.replacementTrigger,
				RetainOnDelete:             inputs.retainOnDelete,
				DeletedWith:                inputs.deletedWith,
				ReplaceWith:                inputs.replaceWith,
				HideDiffs:                  inputs.hideDiffs,
				SourcePosition:             sourcePosition,
				StackTrace:                 stackTrace,
				ParentStackTraceHandle:     ctx.state.parentStackTraceHandle,
				Transforms:                 transforms,
				StateMigrations:            stateMigrations,
				SupportsResultReporting:    true,
				SupportsPartialValues:      true,
				PackageRef:                 packageRef,
				Hooks:                      hooks,
				EnvVarMappings:             inputs.envVarMappings,
			})
			if err != nil {
				logging.V(9).Infof("RegisterResource(%s, %s): error: %v", t, name, err)
			} else {
				logging.V(9).Infof("RegisterResource(%s, %s): success: %s %s ...", t, name, resp.Urn, resp.Id)
			}
		}

		if resp != nil {
			urn, resID = resp.Urn, resp.Id
			state = resp.Object
			for key, propertyDependencies := range resp.GetPropertyDependencies() {
				var resources []Resource
				for _, urn := range propertyDependencies.GetUrns() {
					resources = append(resources, ctx.newDependencyResource(URN(urn)))
				}
				deps[key] = resources
			}
			// If the engine reported that the resource failed, resolve all of its outputs as
			// unknown so the rest of the program can continue.
			if resp.Result != pulumirpc.Result_SUCCESS {
				state = nil
				keepUnknowns = true
			} else if custom && resp.Unknown {
				keepUnknowns = true
			}
		}
	}()

	return nil
}

// RegisterResource creates and registers a new resource object. t is the fully qualified type token and name is
// the "name" part to use in creating a stable and globally unique URN for the object. props contains the goal state
// for the resource object and opts contains optional settings that govern the way the resource is created.
//
// The value passed to resource must be a pointer to a struct. The fields of this struct that correspond to output
// properties of the resource must have types that are assignable from Output, and must have a `pulumi` tag that
// records the name of the corresponding output property. The struct must embed either the ResourceState or the
// CustomResourceState type.
//
// For example, given a custom resource with an int-typed output "foo" and a string-typed output "bar", one would
// define the following CustomResource type:
//
//	type MyResource struct {
//	    pulumi.CustomResourceState
//
//	    Foo pulumi.IntOutput    `pulumi:"foo"`
//	    Bar pulumi.StringOutput `pulumi:"bar"`
//	}
//
// And invoke RegisterResource like so:
//
//	var resource MyResource
//	err := ctx.RegisterResource(tok, name, props, &resource, opts...)
func (ctx *Context) RegisterResource(
	t, name string, props Input, resource Resource, opts ...ResourceOption,
) error {
	return ctx.registerResource(t, name, props, resource, false /*remote*/, "" /* packageRef */, opts...)
}

// It is recommended to use RegisterComponentResourceV2 instead which records component inputs to state.
func (ctx *Context) RegisterComponentResource(
	t, name string, resource ComponentResource, opts ...ResourceOption,
) error {
	return ctx.registerResource(t, name, nil /*props*/, resource, false /*remote*/, "" /* packageRef */, opts...)
}

func (ctx *Context) RegisterComponentResourceV2(
	t, name string, props Input, resource ComponentResource, opts ...ResourceOption,
) error {
	return ctx.registerResource(t, name, props, resource, false /*remote*/, "" /* packageRef */, opts...)
}

func (ctx *Context) RegisterRemoteComponentResource(
	t, name string, props Input, resource ComponentResource, opts ...ResourceOption,
) error {
	return ctx.registerResource(t, name, props, resource, true /*remote*/, "" /* packageRef */, opts...)
}

func (ctx *Context) RegisterPackageResource(
	t, name string, props Input, resource Resource, packageRef string, opts ...ResourceOption,
) error {
	return ctx.registerResource(t, name, props, resource, false /*remote*/, packageRef, opts...)
}

func (ctx *Context) RegisterPackageRemoteComponentResource(
	t, name string, props Input, resource ComponentResource, packageRef string, opts ...ResourceOption,
) error {
	return ctx.registerResource(t, name, props, resource, true /*remote*/, packageRef, opts...)
}

func (ctx *Context) RegisterPackage(
	in *pulumirpc.RegisterPackageRequest,
) (*pulumirpc.RegisterPackageResponse, error) {
	if !ctx.state.supportsParameterization {
		return nil, errors.New("the Pulumi CLI does not support parameterization. Please update the Pulumi CLI")
	}
	resp, err := ctx.state.monitor.RegisterPackage(ctx.ctx, in)
	if err != nil {
		return nil, err
	}
	if ext := in.GetExtension(); ext != nil && in.GetName() != "" {
		ctx.state.packagesByRef.Store(resp.Ref, in.GetName())
	}
	return resp, nil
}

// packageRefEntry holds a cached package reference for a parameterized provider.
// The sync.Once ensures exactly one RegisterPackage RPC per key per context.
type packageRefEntry struct {
	once sync.Once
	ref  string
	err  error
}

// GetOrRegisterPackageRef returns a cached package reference for the given key,
// or registers the package and caches the result. The key should uniquely
// identify the parameterized package (e.g., "name:version"). This method is
// safe for concurrent use and ensures each Context registers its own package
// reference, which is required because package references are scoped to the
// engine/monitor connection and cannot be shared across contexts.
func (ctx *Context) GetOrRegisterPackageRef(
	key string,
	req func() (*pulumirpc.RegisterPackageRequest, error),
) (string, error) {
	entry, _ := ctx.state.packageRefs.LoadOrStore(key, &packageRefEntry{})
	entry.once.Do(func() {
		r, err := req()
		if err != nil {
			entry.err = err
			return
		}
		resp, err := ctx.RegisterPackage(r)
		if err != nil {
			entry.err = err
			return
		}
		entry.ref = resp.Ref
	})
	return entry.ref, entry.err
}

// resourceState contains the results of a resource registration operation.
type resourceState struct {
	rawOutputs        Output
	outputs           map[string]Output
	providers         map[string]ProviderResource
	provider          ProviderResource
	protect           *bool
	version           string
	pluginDownloadURL string
	name              string
	transformations   []ResourceTransformation
}

var errTransformationsCannotChangeParent = errors.New(
	"transformations cannot currently be used to change the `parent` of a resource")

// Apply transformations and return the transformations themselves, as well as the transformed props and opts.
func applyTransformations(t, name string, props Input, resource Resource, opts []ResourceOption,
	options *resourceOptions,
) (Input, *resourceOptions, []ResourceTransformation, error) {
	transformations := options.Transformations
	if options.Parent != nil {
		transformations = append(transformations, options.Parent.getTransformations()...)
	}

	for _, transformation := range transformations {
		args := &ResourceTransformationArgs{
			Resource: resource,
			Type:     t,
			Name:     name,
			Props:    props,
			Opts:     opts,
		}

		res := transformation(args)
		if res != nil {
			resOptions := merge(res.Opts...)

			if resOptions.Parent != nil && resOptions.Parent.URN() != options.Parent.URN() {
				return nil, nil, nil, errTransformationsCannotChangeParent
			}
			resOptions.Parent = options.Parent // Callers *must* re-apply the parent option, so we do it for them
			props = res.Props
			options = resOptions
		}
	}

	return props, options, transformations, nil
}

// checks all possible sources of providers and merges them with preference given to the most specific
func (ctx *Context) mergeProviders(t string, parent Resource, provider ProviderResource,
	providerMap map[string]ProviderResource,
) (map[string]ProviderResource, error) {
	// copy parent providers
	result := make(map[string]ProviderResource)
	if parent != nil {
		maps.Copy(result, parent.getProviders())
	}

	// copy provider map
	maps.Copy(result, providerMap)

	// copy specific provider, if any
	if provider != nil {
		pkg := provider.getPackage()
		// We want to warn users if there's a conflicting
		// provider entry in the map.
		// However, since we merge the Provider into the Providers map
		// when combining the functional options,
		// there will always be a conflicting entry in the map.
		// So we need to also check that it's a different provider.
		if other, alreadyExists := providerMap[pkg]; alreadyExists && other != provider {
			err := ctx.Log.Warn(fmt.Sprintf("Provider for %s conflicts with providers map. %s %s", pkg,
				"This will become an error in a future version.",
				"See https://github.com/pulumi/pulumi/issues/8799 for more details.",
			), nil)
			if err != nil {
				return nil, err
			}
		} else {
			result[pkg] = provider
		}
	}

	return result, nil
}

// getProvider gets the provider for the resource.
func (ctx *Context) getProvider(
	t string, packageRef packageRef, provider ProviderResource, providers map[string]ProviderResource,
) ProviderResource {
	pkg := getPackage(t)
	if packageRef != "" {
		if p, ok := ctx.state.packagesByRef.Load(packageRef); ok {
			pkg = p
		}
	}
	if provider == nil || provider.getPackage() != pkg {
		provider = providers[pkg]
	}
	return provider
}

// getPackage takes in a type and returns the pkg
func getPackage(t string) string {
	components := strings.Split(t, ":")
	if len(components) != 3 {
		return ""
	}
	return components[0]
}

// collapseAliases collapses a list of Aliases into a list of URNs. Parent aliases
// are also included. If there are N child aliases, and M parent aliases, there will
// be (M+1)*(N+1)-1 total aliases, or, as calculated in the logic below, N+(M*(1+N)).
func (ctx *Context) collapseAliases(aliases []Alias, t, name string, parent Resource) ([]URNOutput, error) {
	project, stack := ctx.Project(), ctx.Stack()

	aliasURNs := slice.Prealloc[URNOutput](len(aliases))

	for _, alias := range aliases {
		urn, err := alias.collapseToURN(name, t, parent, project, stack)
		if err != nil {
			return nil, fmt.Errorf("error collapsing alias to URN: %w", err)
		}
		aliasURNs = append(aliasURNs, urn)
	}

	if parent != nil {
		parentAliases := parent.getAliases()
		for i := range parentAliases {
			parentAlias := parentAliases[i]
			urn := inheritedChildAlias(name, parent.PulumiResourceName(), t, project, stack, parentAlias)
			aliasURNs = append(aliasURNs, urn)
			for j := range aliases {
				childAlias := aliases[j]
				urn, err := childAlias.collapseToURN(name, t, parent, project, stack)
				if err != nil {
					return nil, fmt.Errorf("error collapsing alias to URN: %w", err)
				}
				inheritedAlias := urn.ApplyT(func(urn URN) URNOutput {
					aliasedChildName := resource.URN(urn).Name()
					aliasedChildType := string(resource.URN(urn).Type())
					return inheritedChildAlias(
						aliasedChildName, parent.PulumiResourceName(), aliasedChildType, project, stack, parentAlias)
				}).ApplyT(func(urn any) URN {
					return urn.(URN)
				}).(URNOutput)
				aliasURNs = append(aliasURNs, inheritedAlias)
			}
		}
	}

	return aliasURNs, nil
}

var mapOutputType = reflect.TypeFor[MapOutput]()

// makeResourceState creates a set of resolvers that we'll use to finalize state, for URNs, IDs, and output
// properties.
func (ctx *Context) makeResourceState(t, name string, resourceV Resource, providers map[string]ProviderResource,
	provider ProviderResource, protect *bool, version, pluginDownloadURL string, aliases []URNOutput,
	transformations []ResourceTransformation,
) *resourceState {
	// Ensure that the input res is a pointer to a struct. Note that we don't fail if it is not, and we probably
	// ought to.
	res := reflect.ValueOf(resourceV)
	typ := res.Type()
	if typ.Kind() != reflect.Pointer || typ.Elem().Kind() != reflect.Struct {
		return &resourceState{}
	}
	res, typ = res.Elem(), typ.Elem()

	var rs *ResourceState
	var crs *CustomResourceState
	var prs *ProviderResourceState

	// Check to see if a value of exactly `*ResourceState`, `*CustomResourceState`, or `*ProviderResourceState` was
	// provided.
	switch r := resourceV.(type) {
	case *ResourceState:
		rs = r
	case *CustomResourceState:
		crs = r
	case *ProviderResourceState:
		prs = r
	}

	// Find the particular Resource implementation and the settable, `pulumi`-tagged fields in the input type. The
	// former is used for any URN or ID fields; the latter are used to determine the expected outputs of the resource
	// after its RegisterResource call completes. For each of those fields, create an appropriately-typed Output and
	// map the Output to its property name so we can resolve it later.
	state := &resourceState{outputs: map[string]Output{}}
	for i := 0; i < typ.NumField(); i++ {
		fieldV := res.Field(i)
		if !fieldV.CanSet() {
			continue
		}

		field := typ.Field(i)
		switch {
		case field.Anonymous && field.Type == resourceStateType:
			rs = fieldV.Addr().Interface().(*ResourceState)
		case field.Anonymous && field.Type == customResourceStateType:
			crs = fieldV.Addr().Interface().(*CustomResourceState)
		case field.Anonymous && field.Type == providerResourceStateType:
			prs = fieldV.Addr().Interface().(*ProviderResourceState)
		case field.Type.Implements(outputType):
			tag, has := typ.Field(i).Tag.Lookup("pulumi")
			if !has {
				continue
			}

			output := ctx.newOutput(field.Type, resourceV)
			fieldV.Set(reflect.ValueOf(output))

			if tag == "" && field.Type != mapOutputType {
				internal.RejectOutput(output,
					fmt.Errorf("the field %v must be a MapOutput or its tag must be non-empty", field.Name))
			}

			state.outputs[tag] = output
		}
	}

	// Create provider- and custom resource-specific state/resolvers.
	if prs != nil {
		crs = &prs.CustomResourceState
		prs.pkg = t[len("pulumi:providers:"):]
	}
	if crs != nil {
		rs = &crs.ResourceState
		crs.id = IDOutput{ctx.newOutputState(idType, resourceV)}
		state.outputs["id"] = crs.id
	}

	rawOutputState := ctx.newOutputState(anyType, resourceV)
	rawOutputs := AnyOutput{rawOutputState}

	// Populate ResourceState resolvers. (Pulled into function to keep the nil-ness linter check happy).
	populateResourceStateResolvers := func() {
		contract.Assertf(rs != nil, "ResourceState must not be nil")
		if rs.urn.OutputState != nil {
			err := ctx.Log.Error(
				fmt.Sprintf("The resource named %v (type: %v) was initialized multiple times.", name, t),
				nil)
			contract.IgnoreError(err)
		}
		state.providers = providers
		rs.providers = providers
		state.provider = provider
		rs.provider = provider
		state.protect = protect
		rs.protect = protect
		state.version = version
		rs.version = version
		state.rawOutputs = rawOutputs
		rs.rawOutputs = rawOutputs
		state.pluginDownloadURL = pluginDownloadURL
		rs.pluginDownloadURL = pluginDownloadURL
		rs.urn = URNOutput{ctx.newOutputState(urnType, resourceV)}
		state.outputs["urn"] = rs.urn
		state.name = name
		rs.name = name
		rs.typ = t
		rs.aliases = aliases
		state.transformations = transformations
		rs.transformations = transformations
	}
	populateResourceStateResolvers()

	return state
}

// resolve resolves the resource outputs using the given error and/or values.
func (state *resourceState) resolve(ctx *Context, err error, inputs *resourceInputs, urn, id string,
	result *structpb.Struct, deps map[string][]Resource, keepUnknowns bool,
) {
	keepUnknowns = keepUnknowns || ctx.DryRun()

	var inprops resource.PropertyMap
	if inputs != nil {
		inprops = inputs.resolvedProps
	}

	var outprops resource.PropertyMap
	if err == nil {
		outprops, err = plugin.UnmarshalProperties(
			result,
			plugin.MarshalOptions{
				KeepUnknowns:  true,
				KeepSecrets:   true,
				KeepResources: true,
			},
		)
	}
	if err != nil {
		// If there was an error, we must reject everything.
		for _, output := range state.outputs {
			internal.RejectOutput(output, err)
		}
		internal.RejectOutput(state.rawOutputs, err)
		return
	}

	outprops["urn"] = resource.NewProperty(urn)
	if id != "" || !keepUnknowns {
		outprops["id"] = resource.NewProperty(id)
	} else {
		outprops["id"] = resource.MakeComputed(resource.PropertyValue{})
	}

	if _, hasRemainingOutput := state.outputs[""]; hasRemainingOutput {
		remaining, known := resource.PropertyMap{}, true
		for k, v := range outprops {
			if v.IsNull() || v.IsComputed() || v.IsOutput() {
				known = !keepUnknowns
			}
			if _, ok := state.outputs[string(k)]; !ok {
				remaining[k] = v
			}
		}
		if !known {
			outprops[""] = resource.MakeComputed(resource.NewProperty(""))
		} else {
			outprops[""] = resource.NewProperty(remaining)
		}
	}

	// We need to wait until after we finish mutating outprops to resolve. Resolving
	// unlocks multithreaded access to the resolved value, making mutation a data race.
	internal.ResolveOutput(state.rawOutputs, outprops, true, false, resourcesToInternal(nil))

	for k, output := range state.outputs {
		// If this is an unknown or missing value during a dry run or for a skipped
		// create, do nothing.
		v, ok := outprops[resource.PropertyKey(k)]
		if !ok && !keepUnknowns {
			v = inprops[resource.PropertyKey(k)]
		}

		known := true
		if v.ContainsUnknowns() {
			known = false
		} else if v.IsNull() || v.IsOutput() {
			known = !keepUnknowns
		}

		// Allocate storage for the unmarshalled output.
		dest := reflect.New(output.ElementType()).Elem()
		secret, err := unmarshalOutput(ctx, v, dest)
		if err != nil {
			internal.RejectOutput(output, err)
		} else {
			internal.ResolveOutput(output, dest.Interface(), known, secret, resourcesToInternal(deps[k]))
		}
	}
}

// resourceInputs reflects all of the inputs necessary to perform core resource RPC operations.
type resourceInputs struct {
	parent                  string
	deps                    []string
	protect                 *bool
	provider                string
	providers               map[string]string
	resolvedProps           resource.PropertyMap
	rpcProps                *structpb.Struct
	rpcPropertyDeps         map[string]*pulumirpc.RegisterResourceRequest_PropertyDependencies
	deleteBeforeReplace     *bool
	importID                string
	customTimeouts          *pulumirpc.RegisterResourceRequest_CustomTimeouts
	ignoreChanges           []string
	aliases                 []*pulumirpc.Alias
	additionalSecretOutputs []string
	version                 string
	pluginDownloadURL       string
	replaceOnChanges        []string
	retainOnDelete          *bool
	deletedWith             string
	hideDiffs               []string
	replaceWith             []string
	replacementTrigger      *structpb.Value
	envVarMappings          map[string]string
}

func (ctx *Context) resolveAliasParent(alias Alias, spec *pulumirpc.Alias_Spec) error {
	var parentURN URNOutput
	if alias.ParentURN != nil {
		parentURN = alias.ParentURN.ToURNOutput()
	} else if alias.Parent != nil {
		parentURN = alias.Parent.URN()
	} else {
		// alias has no original parent set
		// either use the default parent when alias.NoParent == true
		// or explicitly set the parent to NoParent when alias.NoParent == false
		// in either case, pass the NoParent flag to the engine as is.
		if alias.NoParent == nil {
			spec.Parent = &pulumirpc.Alias_Spec_NoParent{
				NoParent: false,
			}
			return nil
		}

		noParent, _, _, _, err := internal.AwaitOutput(ctx.Context(), alias.NoParent.ToBoolOutput())
		if err != nil {
			return fmt.Errorf("alias NoParent field could not be resolved: %w", err)
		}
		spec.Parent = &pulumirpc.Alias_Spec_NoParent{
			NoParent: noParent.(bool),
		}
		// We're done here.
		return nil
	}

	resolvedParentURN, known, secret, err := parentURN.awaitURN(ctx.Context())
	if err != nil {
		return fmt.Errorf("alias parent could not be resolved: %w", err)
	}

	if !known {
		return errors.New("alias parent urn must be known")
	}

	if secret {
		return errors.New("alias parent urn must not be secret")
	}

	spec.Parent = &pulumirpc.Alias_Spec_ParentUrn{
		ParentUrn: string(resolvedParentURN),
	}

	return nil
}

// mapAliases maps a list of aliases coming from resource options
// to their RPC representation which the engine understands.
func (ctx *Context) mapAliases(aliases []Alias,
	resourceType string,
	name string,
	parent Resource,
) ([]*pulumirpc.Alias, error) {
	aliasSpecs := slice.Prealloc[*pulumirpc.Alias](len(aliases))
	await := func(input StringInput) (string, error) {
		if input == nil {
			return "", nil
		}
		content, known, secret, _, err := internal.AwaitOutput(ctx.Context(), input.ToStringOutput())
		if err != nil {
			return "", err
		}

		if !known {
			return "", errors.New("must be known")
		}

		if secret {
			return "", errors.New("must not be secret")
		}

		if content == nil {
			// it is fine if the value is nil, we just return an empty string
			// the engine can fill this in
			return "", nil
		}

		value, ok := content.(string)
		if !ok {
			return "", errors.New("must be a string")
		}
		return value, nil
	}

	if ctx.state.supportsAliasSpecs {
		for _, alias := range aliases {
			if alias.URN != nil {
				// fully specified URN, map it as is
				aliasUrn, _, _, err := alias.URN.ToURNOutput().awaitURN(ctx.Context())
				if err != nil {
					return nil, fmt.Errorf("alias urn could not be resolved: %w", err)
				}
				newAliasSpec := &pulumirpc.Alias{
					Alias: &pulumirpc.Alias_Urn{
						Urn: string(aliasUrn),
					},
				}

				aliasSpecs = append(aliasSpecs, newAliasSpec)
				continue
			}

			aliasName, err := await(alias.Name)
			if err != nil {
				return nil, fmt.Errorf("alias name could not be resolved: %w", err)
			}

			aliasType, err := await(alias.Type)
			if err != nil {
				return nil, fmt.Errorf("alias type could not be resolved: %w", err)
			}

			aliasProject, err := await(alias.Project)
			if err != nil {
				return nil, fmt.Errorf("alias project could not be resolved: %w", err)
			}

			aliasStack, err := await(alias.Stack)
			if err != nil {
				return nil, fmt.Errorf("alias stack could not be resolved: %w", err)
			}

			spec := &pulumirpc.Alias_Spec{
				Name:    aliasName,
				Type:    aliasType,
				Project: aliasProject,
				Stack:   aliasStack,
			}

			if err := ctx.resolveAliasParent(alias, spec); err != nil {
				return nil, fmt.Errorf("alias parent could not be resolved: %w", err)
			}

			newAliasSpec := &pulumirpc.Alias{
				Alias: &pulumirpc.Alias_Spec_{
					Spec: spec,
				},
			}

			aliasSpecs = append(aliasSpecs, newAliasSpec)
		}
	} else {
		// If the engine does not support full alias specs, we will use the URN format
		// Collapse top level aliases into urns
		// this populates the aliasURNs of the resourceInputs
		// which is then used in RegisterResourceRequest
		aliasURNs, err := ctx.collapseAliases(aliases, resourceType, name, parent)
		if err != nil {
			return nil, fmt.Errorf("failed to collapse alias combinations: %w", err)
		}

		for _, aliasURN := range aliasURNs {
			urn, _, _, err := aliasURN.awaitURN(ctx.Context())
			if err != nil {
				return nil, fmt.Errorf("error waiting for alias URN to resolve: %w", err)
			}

			newAliasSpec := &pulumirpc.Alias{
				Alias: &pulumirpc.Alias_Urn{
					Urn: string(urn),
				},
			}

			aliasSpecs = append(aliasSpecs, newAliasSpec)
		}
	}

	return aliasSpecs, nil
}

// prepareResourceInputs prepares the inputs for a resource operation, shared between read and register.
func (ctx *Context) prepareResourceInputs(res Resource, props Input, t string, opts *resourceOptions,
	state *resourceState, remote, custom bool,
) (*resourceInputs, error) {
	// Get the parent and dependency URNs from the options.  If there wasn't an explicit parent, and a root stack resource
	// exists, we will automatically parent to that.
	resOpts, err := ctx.getOpts(res, state.provider, opts, remote, custom)
	if err != nil {
		return nil, fmt.Errorf("resolving options: %w", err)
	}

	// Serialize all properties, first by awaiting them, and then marshaling them to the requisite gRPC values.
	resolvedProps, propertyDeps, rpcDeps, err := marshalInputsOptions(props, &marshalOptions{
		// When remote is true (and the monitor supports resource references),
		// exclude resource references from `propertyDependencies`. This way,
		// component providers creating outputs for component inputs based on
		// `propertyDependencies` won't create outputs for properties that only
		// contain resource references.
		ExcludeResourceRefsFromDeps: remote && ctx.state.keepResources,
	})
	if err != nil {
		return nil, fmt.Errorf("marshaling properties: %w", err)
	}

	// Marshal all properties for the RPC call.
	rpcProps, err := plugin.MarshalProperties(
		resolvedProps,
		plugin.MarshalOptions{
			KeepUnknowns:   true,
			KeepSecrets:    true,
			KeepResources:  ctx.state.keepResources,
			KeepByteString: ctx.state.keepByteString,
			// To initially scope the use of this new feature, we only keep output values when
			// remote is true (for multi-lang components).
			KeepOutputValues: remote && ctx.state.keepOutputValues,
		})
	if err != nil {
		return nil, fmt.Errorf("marshaling properties: %w", err)
	}

	// Convert the property dependencies map for RPC and remove duplicates.
	rpcPropertyDeps := make(map[string]*pulumirpc.RegisterResourceRequest_PropertyDependencies)
	for k, deps := range propertyDeps {
		urns := slice.Cast[string](deps)
		sort.Strings(urns)

		rpcPropertyDeps[k] = &pulumirpc.RegisterResourceRequest_PropertyDependencies{
			Urns: urns,
		}
	}

	replacementTriggerValue, replacementTriggerDeps, err := ctx.marshalReplacementTrigger(
		opts.ReplacementTrigger, remote && ctx.state.keepOutputValues)
	if err != nil {
		return nil, err
	}

	// Merge all dependencies with what we got earlier from property marshaling, and remove duplicates.
	deps := make([]string, 0, len(resOpts.depURNs)+len(rpcDeps)+len(replacementTriggerDeps))
	for _, dep := range resOpts.depURNs {
		deps = append(deps, string(dep))
	}
	for _, dep := range rpcDeps {
		deps = append(deps, string(dep))
	}
	for _, dep := range replacementTriggerDeps {
		deps = append(deps, string(dep))
	}
	slices.Sort(deps)
	deps = slices.Compact(deps)

	aliases, err := ctx.mapAliases(opts.Aliases, t, state.name, opts.Parent)
	if err != nil {
		return nil, fmt.Errorf("mapping aliases: %w", err)
	}

	var replaceWithURNs []string
	if opts.ReplaceWith != nil {
		for _, r := range opts.ReplaceWith {
			urn, _, _, err := r.URN().awaitURN(context.Background())
			if err != nil {
				return nil, fmt.Errorf("error waiting for ReplaceWith URN to resolve: %w", err)
			}
			replaceWithURNs = append(replaceWithURNs, string(urn))
		}
	}

	var deletedWithURN URN
	if opts.DeletedWith != nil {
		urn, _, _, err := opts.DeletedWith.URN().awaitURN(context.Background())
		if err != nil {
			return nil, fmt.Errorf("error waiting for DeletedWith URN to resolve: %w", err)
		}
		deletedWithURN = urn
	}

	return &resourceInputs{
		parent:                  string(resOpts.parentURN),
		deps:                    deps,
		protect:                 res.getProtect(),
		provider:                resOpts.providerRef,
		providers:               resOpts.providerRefs,
		resolvedProps:           resolvedProps,
		rpcProps:                rpcProps,
		rpcPropertyDeps:         rpcPropertyDeps,
		deleteBeforeReplace:     resOpts.deleteBeforeReplace,
		importID:                string(resOpts.importID),
		customTimeouts:          getTimeouts(opts.CustomTimeouts),
		ignoreChanges:           resOpts.ignoreChanges,
		hideDiffs:               resOpts.hideDiffs,
		aliases:                 aliases,
		additionalSecretOutputs: resOpts.additionalSecretOutputs,
		version:                 state.version,
		pluginDownloadURL:       state.pluginDownloadURL,
		replaceOnChanges:        resOpts.replaceOnChanges,
		retainOnDelete:          opts.RetainOnDelete,
		deletedWith:             string(deletedWithURN),
		replaceWith:             replaceWithURNs,
		replacementTrigger:      replacementTriggerValue,
		envVarMappings:          opts.EnvVarMappings,
	}, nil
}

// marshalReplacementTrigger marshals the ReplacementTrigger resource option, and returns the URNs of the resources
// that the trigger depends on.
func (ctx *Context) marshalReplacementTrigger(
	trigger Input, keepOutputValues bool,
) (*structpb.Value, []URN, error) {
	if trigger == nil {
		return nil, nil, nil
	}

	value, depResources, err := marshalInput(trigger, anyType)
	if err != nil {
		return nil, nil, fmt.Errorf("marshaling replacementTrigger option: %w", err)
	}

	var deps []URN
	if len(depResources) > 0 {
		depMap, err := expandDependencies(ctx.Context(), depResources)
		if err != nil {
			return nil, nil, fmt.Errorf("expanding replacementTrigger dependencies: %w", err)
		}
		deps = slices.Collect(maps.Keys(depMap))
	}

	if value.IsNull() {
		return nil, deps, nil
	}
	marshaled, err := plugin.MarshalPropertyValue(
		resource.PropertyKey("replacementTrigger"),
		value,
		plugin.MarshalOptions{
			KeepUnknowns:     true,
			KeepSecrets:      true,
			KeepResources:    ctx.state.keepResources,
			KeepByteString:   ctx.state.keepByteString,
			KeepOutputValues: keepOutputValues,
		},
	)
	if err != nil {
		return nil, nil, fmt.Errorf("marshaling replacementTrigger option: %w", err)
	}
	return marshaled, deps, nil
}

func getTimeouts(custom *CustomTimeouts) *pulumirpc.RegisterResourceRequest_CustomTimeouts {
	var timeouts pulumirpc.RegisterResourceRequest_CustomTimeouts
	if custom != nil {
		timeouts.Update = custom.Update
		timeouts.Create = custom.Create
		timeouts.Delete = custom.Delete
		timeouts.Read = custom.Read
	}
	return &timeouts
}

// Helper struct for the return type of `getOpts`.
type resourceOpts struct {
	parentURN               URN
	depURNs                 []URN
	providerRef             string
	providerRefs            map[string]string
	deleteBeforeReplace     *bool
	importID                ID
	ignoreChanges           []string
	hideDiffs               []string
	additionalSecretOutputs []string
	replaceOnChanges        []string
}

// getOpts returns a set of resource options from an array of them. This includes the parent URN, any dependency URNs,
// a boolean indicating whether the resource is to be protected, and the URN and ID of the resource's provider, if any.
func (ctx *Context) getOpts(
	res Resource, provider ProviderResource, opts *resourceOptions, remote, custom bool,
) (resourceOpts, error) {
	var importID ID
	if opts.Import != nil {
		id, _, _, err := opts.Import.ToIDOutput().awaitID(context.TODO())
		if err != nil {
			return resourceOpts{}, err
		}
		importID = id
	}

	var parentURN URN
	if opts.Parent != nil {
		opts.Parent.addChild(res)

		urn, _, _, err := opts.Parent.URN().awaitURN(context.TODO())
		if err != nil {
			return resourceOpts{}, err
		}
		parentURN = urn
	}

	var depURNs []URN
	if opts.DependsOn != nil {
		depSet := map[URN]Resource{}
		for _, ds := range opts.DependsOn {
			if err := ds.addDeps(ctx.ctx, depSet, res); err != nil {
				return resourceOpts{}, err
			}
		}
		depURNs = slices.Collect(maps.Keys(depSet))
	}

	var providerRef string
	if provider != nil {
		pr, err := ctx.resolveProviderReference(provider)
		if err != nil {
			return resourceOpts{}, err
		}
		providerRef = pr
	}

	var providerRefs map[string]string
	if remote || !custom {
		if opts.Providers != nil {
			providerRefs = make(map[string]string, len(opts.Providers))
			for name, provider := range opts.Providers {
				pr, err := ctx.resolveProviderReference(provider)
				if err != nil {
					return resourceOpts{}, err
				}
				providerRefs[name] = pr
			}
		}
	}

	return resourceOpts{
		parentURN:               parentURN,
		depURNs:                 depURNs,
		providerRef:             providerRef,
		providerRefs:            providerRefs,
		deleteBeforeReplace:     opts.DeleteBeforeReplace,
		importID:                importID,
		ignoreChanges:           opts.IgnoreChanges,
		hideDiffs:               opts.HideDiffs,
		additionalSecretOutputs: opts.AdditionalSecretOutputs,
		replaceOnChanges:        opts.ReplaceOnChanges,
	}, nil
}

func (ctx *Context) resolveProviderReference(provider ProviderResource) (string, error) {
	urn, _, _, err := provider.URN().awaitURN(context.TODO())
	if err != nil {
		return "", err
	}
	id, known, _, err := provider.ID().awaitID(context.TODO())
	if err != nil {
		return "", err
	}
	if !known {
		id = rpcTokenUnknownValue
	}
	return string(urn) + "::" + string(id), nil
}

// noMoreRPCs is a sentinel value used to stop subsequent RPCs from occurring.
const noMoreRPCs = -1

// beginRPC attempts to start a new RPC request, returning a non-nil error if no more RPCs are permitted
// (usually because the program is shutting down).
func (ctx *Context) beginRPC() error {
	ctx.state.rpcsLock.Lock()
	defer ctx.state.rpcsLock.Unlock()

	// If we're done with RPCs, return an error.
	if ctx.state.rpcs == noMoreRPCs {
		return errors.New("attempted illegal RPC after program completion")
	}

	ctx.state.rpcs++
	return nil
}

// endRPC signals the completion of an RPC and notifies any potential awaiters when outstanding RPCs hit zero.
func (ctx *Context) endRPC(err error) {
	ctx.state.rpcsLock.Lock()
	defer ctx.state.rpcsLock.Unlock()

	if err != nil && ctx.state.rpcError == nil {
		ctx.state.rpcError = err
	}

	ctx.state.rpcs--
	if ctx.state.rpcs == 0 {
		ctx.state.rpcsDone.Broadcast()
	}
}

// RegisterResourceOutputs completes the resource registration, attaching an optional set of computed outputs.
// If called multiple times for the same resource, subsequent calls will be treated as no-ops.
func (ctx *Context) RegisterResourceOutputs(resource Resource, outs Map) error {
	// Check if the resource already has outputs registered
	urn, _, _, err := resource.URN().awaitURN(context.TODO())
	if err != nil {
		return err
	}

	// Check if outputs were already registered for this resource
	ctx.state.registeredOutputsLock.Lock()
	if ctx.state.registeredOutputs[urn] {
		// Outputs were already registered, make this a no-op
		logging.V(9).Infof("RegisterResourceOutputs(%s): outputs already registered, skipping", urn)
		ctx.state.registeredOutputsLock.Unlock()
		return nil
	}
	// Mark this resource as having outputs registered
	ctx.state.registeredOutputs[urn] = true
	ctx.state.registeredOutputsLock.Unlock()

	// Note that we're about to make an outstanding RPC request, so that we can rendezvous during shutdown.
	if err := ctx.beginRPC(); err != nil {
		return err
	}

	go func() {
		// No matter the outcome, make sure all promises are resolved and that we've signaled completion of this RPC.
		var err error
		defer func() {
			// Signal the completion of this RPC and notify any potential awaiters.
			ctx.endRPC(err)
		}()

		outsResolved, _, err := marshalInput(outs, anyType)
		if err != nil {
			return
		}

		outsMarshalled, err := plugin.MarshalProperties(
			outsResolved.ObjectValue(),
			plugin.MarshalOptions{
				KeepUnknowns:   true,
				KeepSecrets:    true,
				KeepResources:  ctx.state.keepResources,
				KeepByteString: ctx.state.keepByteString,
			})
		if err != nil {
			return
		}

		// Register the outputs
		logging.V(9).Infof("RegisterResourceOutputs(%s): RPC call being made", urn)
		_, err = ctx.state.monitor.RegisterResourceOutputs(ctx.ctx, &pulumirpc.RegisterResourceOutputsRequest{
			Urn:     string(urn),
			Outputs: outsMarshalled,
		})

		logging.V(9).Infof("RegisterResourceOutputs(%s): %v", urn, err)
	}()

	return nil
}

// Export registers a key and value pair with the current context's stack.
func (ctx *Context) Export(name string, value Input) {
	ctx.state.exports[name] = value
}

// Get a copy of the current export map. Primarily useful for testing.
func (ctx *Context) GetCurrentExportMap() map[string]Input {
	return maps.Clone(ctx.state.exports)
}

// RegisterStackTransformation adds a transformation to all future resources constructed in this Pulumi stack.
func (ctx *Context) RegisterStackTransformation(t ResourceTransformation) error {
	ctx.state.stack.addTransformation(t)
	return nil
}

// RegisterResourceTransform adds a transform to all future resources constructed in this Pulumi stack.
func (ctx *Context) RegisterResourceTransform(t ResourceTransform) error {
	cb, err := ctx.registerTransform(t)
	if err != nil {
		return err
	}

	_, err = ctx.state.monitor.RegisterStackTransform(ctx.ctx, cb)
	return err
}

// RegisterStackTransform adds a transform to all future resources constructed in this Pulumi stack.
//
// Deprecated: Use RegisterResourceTransform instead.
func (ctx *Context) RegisterStackTransform(t ResourceTransform) error {
	return ctx.RegisterResourceTransform(t)
}

// RegisterInvokeTransform adds a transform to all future invokes in this Pulumi stack.
func (ctx *Context) RegisterInvokeTransform(t InvokeTransform) error {
	cb, err := ctx.registerInvokeTransform(t)
	if err != nil {
		return err
	}

	_, err = ctx.state.monitor.RegisterStackInvokeTransform(ctx.ctx, cb)
	return err
}

func (ctx *Context) RegisterResourceHook(
	name string, callback ResourceHookFunction, opts *ResourceHookOptions,
) (*ResourceHook, error) {
	registered := &promise.CompletionSource[struct{}]{}
	go func() {
		cb, err := ctx.registerResourceHook(callback)
		if err != nil {
			registered.Reject(err)
			return
		}
		onDryRun := false
		ignoreErrors := false
		if opts != nil {
			onDryRun = opts.OnDryRun
			ignoreErrors = opts.IgnoreErrors
		}
		req := &pulumirpc.RegisterResourceHookRequest{
			Name:         name,
			Callback:     cb,
			OnDryRun:     onDryRun,
			IgnoreErrors: ignoreErrors,
		}
		_, err = ctx.state.monitor.RegisterResourceHook(ctx.ctx, req)
		if err != nil {
			registered.Reject(err)
		} else {
			registered.Fulfill(struct{}{})
		}
	}()
	hook := &ResourceHook{
		Name:       name,
		Callback:   callback,
		registered: registered.Promise(),
	}
	return hook, nil
}

func (ctx *Context) RegisterErrorHook(
	name string, callback ErrorHookFunction,
) (*ErrorHook, error) {
	registered := &promise.CompletionSource[struct{}]{}
	go func() {
		cb, err := ctx.registerErrorHook(callback)
		if err != nil {
			registered.Reject(err)
			return
		}
		req := &pulumirpc.RegisterErrorHookRequest{
			Name:     name,
			Callback: cb,
		}
		_, err = ctx.state.monitor.RegisterErrorHook(ctx.ctx, req)
		if err != nil {
			registered.Reject(err)
		} else {
			registered.Fulfill(struct{}{})
		}
	}()
	hook := &ErrorHook{
		Name:       name,
		Callback:   callback,
		registered: registered.Promise(),
	}
	return hook, nil
}

func (ctx *Context) newOutputState(elementType reflect.Type, deps ...Resource) *OutputState {
	return internal.NewOutputState(&ctx.state.join, elementType, resourcesToInternal(deps)...)
}

func (ctx *Context) newOutput(typ reflect.Type, deps ...Resource) Output {
	return internal.NewOutput(&ctx.state.join, typ, resourcesToInternal(deps)...)
}

// NewOutput creates a new output associated with this context.
func (ctx *Context) NewOutput() (Output, func(any), func(error)) {
	return newAnyOutput(&ctx.state.join)
}

// getSourcePositionForFrame converts a runtime.Frame to an RPC source position. Returns nil if the frame is not valid.
func (ctx *Context) getSourcePositionForFrame(frame runtime.Frame) *pulumirpc.SourcePosition {
	if frame.File == "" || frame.Line == 0 {
		return nil
	}

	line := int32(-1)
	if frame.Line <= math.MaxInt32 {
		line = int32(frame.Line)
	}
	filename := frame.File
	if !filepath.IsAbs(filename) {
		filename = stackTraceMainModule().sourceFile(filename)
	}
	return &pulumirpc.SourcePosition{
		Uri:  "file:///" + path.Join(slice.Map(strings.Split(filepath.ToSlash(filename), "/"), url.PathEscape)...),
		Line: line,
	}
}

func (ctx *Context) getInvokeSourcePosition(stack *pulumirpc.StackTrace) *pulumirpc.SourcePosition {
	if len(stack.GetFrames()) == 0 {
		return nil
	}
	// Generated SDK functions call the runtime's Invoke helpers. Walk past our internal frames (the ones in this file),
	// then skip the SDK wrapper to select its caller in the user's program. The stack is captured in context.go, so its
	// first frame identifies this file. If the core Invoke implementation spans multiple files, we need to update this
	// boundary detection.
	invokeURI := stack.Frames[0].GetPc().GetUri()
	for index, frame := range stack.Frames {
		if frame.GetPc().GetUri() == invokeURI {
			continue
		}
		callerIndex := index + 1 // skip the wrapper in the SDK
		if callerIndex < len(stack.Frames) && stack.Frames[callerIndex].GetPc() != nil {
			return stack.Frames[callerIndex].GetPc()
		}
		return frame.GetPc()
	}
	return nil
}

// getSourcePosition returns its caller's source position, omitting skip additional caller frames.
// runtime.Callers and getSourcePosition itself are always omitted.
func (ctx *Context) getSourcePosition(skip int) *pulumirpc.SourcePosition {
	var pcs [1]uintptr
	if callers := runtime.Callers(skip+2, pcs[:]); callers != 1 {
		return nil
	}
	frames := runtime.CallersFrames(pcs[:])
	frame, _ := frames.Next()
	return ctx.getSourcePositionForFrame(frame)
}

// RequirePulumiVersion validates that the engine we are connected to is compatible with the passed in version range. If
// the version is not compatible with the specified range, an error is returned.
//
// The supported syntax for the range is that of https://pkg.go.dev/github.com/blang/semver#ParseRange. For example
// ">=3.0.0", or "!3.1.2". Ranges can be AND-ed together by concatenating with spaces ">=3.5.0 !3.7.7", meaning
// greater-or-equal to 3.5.0 and not exactly 3.7.7. Ranges can be OR-ed with the `||` operator: "<3.4.0 || >3.8.0",
// meaning less-than 3.4.0 or greater-than 3.8.0.
func (ctx *Context) RequirePulumiVersion(rg string) error {
	_, err := ctx.state.engine.RequirePulumiVersion(ctx.Context(), &pulumirpc.RequirePulumiVersionRequest{
		PulumiVersionRange: rg,
	})
	if err != nil {
		if rpcError, ok := rpcerror.FromError(err); ok {
			if rpcError.Code() == codes.Unimplemented {
				return errors.New("The installed version of the CLI does not support the `RequirePulumiVersion` RPC. " +
					"Please upgrade the Pulumi CLI.")
			}
			return rpcError
		}
		return err
	}
	return nil
}
