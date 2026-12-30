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
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/promise"

	"github.com/blang/semver"
	uuid "github.com/gofrs/uuid"

	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/pkg/v3/display"
	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"
	resourceanalyzer "github.com/pulumi/pulumi/pkg/v3/resource/analyzer"
	"github.com/pulumi/pulumi/pkg/v3/resource/autonaming"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/providers"
	"github.com/pulumi/pulumi/pkg/v3/resource/graph"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	sdkproviders "github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi-internal/gsync"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

// BackendClient is used to retrieve information about stacks from a backend.
type BackendClient interface {
	// GetStackOutputs returns the outputs (if any) for the named stack, returning an error if the stack cannot be found
	// or loaded. If the stack contains secrets that cannot be decrypted, the onDecryptError callback will be called
	// with the error. The callback should return a new error to be returned to the caller, or nil to ignore the error.
	GetStackOutputs(
		ctx context.Context,
		name string,
		onDecryptError func(error) error,
	) (property.Map, error)

	// GetStackResourceOutputs returns the resource outputs for a stack, or an error if the stack
	// cannot be found. Resources are retrieved from the latest stack snapshot, which may include
	// ongoing updates. They are returned in a `property.Map` mapping resource URN to another
	// `property.Map` with members `type` (containing the Pulumi type ID for the resource) and
	// `outputs` (containing the resource outputs themselves).
	GetStackResourceOutputs(ctx context.Context, stackName string) (property.Map, error)
}

// Options controls the deployment process.
type Options struct {
	// true if the step generator should run checks and diffs in parallel via CheckSteps and DiffSteps.
	ParallelDiff bool
	// true if the process is a dry run (that is, won't make any changes), such as
	// during a preview action or when previewing another action like refresh or
	// destroy.
	DryRun bool
	// the degree of parallelism for resource operations (<=1 for serial).
	Parallel int32
	// whether or not to refresh before executing the deployment.
	Refresh bool
	// whether or not to exit after refreshing (i.e. this is specifically a
	// refresh operation).
	RefreshOnly bool
	// true if the plan should run the program as part of refresh.
	RefreshProgram bool
	// true if the plan should run the program as part of destroy.
	DestroyProgram bool
	// if specified, only operate on the specified resources.
	Targets UrnTargets
	// if specified, only operate on resources registered by the listed snippet UUIDs. This is
	// applied in addition to (i.e. logically OR'd with) Targets.
	TargetSnippets []string
	// if specified, mark the specified resources for replacement.
	ReplaceTargets UrnTargets
	// true if target dependents should be computed automatically.
	TargetDependents bool
	// if specified, ignore the specified resources
	Excludes UrnTargets
	// true if target dependents should be excluded automatically.
	ExcludeDependents bool
	// whether or not to use legacy diffing behavior.
	UseLegacyDiff bool
	// true if the deployment should use legacy refresh diffing behavior and
	// report only output changes, as opposed to computing diffs against desired
	// state.
	UseLegacyRefreshDiff bool
	// true to disable resource reference support.
	DisableResourceReferences bool
	// true to disable output value support.
	DisableOutputValues bool
	// true to enable plan generation.
	GeneratePlan bool
	// true if we should continue with the deployment even if a resource operation fails.
	ContinueOnError bool
	// true if the deployment should ignore the protect option on resources, allowing protected
	// resources to be deleted or replaced. The protect option in the state is left unchanged.
	IgnoreProtect bool
	// Autonamer can resolve user's preference for custom autonaming options for a given resource.
	Autonamer autonaming.Autonamer
	// true if the engine should display secrets in diagnostic messages.
	ShowSecrets bool
	// Analyzers is the list of policy analyzers to run during this deployment.
	Analyzers []plugin.Analyzer
	// PolicyExceptions are the policy exceptions to apply to each analyzer's violations.
	PolicyExceptions map[plugin.Analyzer]resourceanalyzer.PolicyExceptions
	// StateMigrationSerializer converts resource states to and from the checkpoint representation used by state
	// migration callbacks. The engine injects it because the serialization logic lives in pkg/resource/stack, which
	// already imports this package and therefore cannot be imported here.
	StateMigrationSerializer StateMigrationResourceSerializer
}

// DegreeOfParallelism returns the degree of parallelism that should be used during the
// deployment process.
func (o Options) DegreeOfParallelism() int32 {
	if o.Parallel <= 1 {
		return 1
	}
	return o.Parallel
}

// InfiniteParallelism returns whether or not the requested level of parallelism is unbounded.
func (o Options) InfiniteParallelism() bool {
	return o.Parallel == math.MaxInt32
}

// An immutable set of urns to target with an operation.
//
// The zero value of UrnTargets is the set of all URNs.
type UrnTargets struct {
	// UrnTargets is internally made up of two components: literals, which are fully
	// specified URNs and globs, which are partially specified URNs.

	literals []resource.URN
	globs    map[string]*regexp.Regexp
}

// Create a new set of targets.
//
// Each element is considered a glob if it contains any '*' and an URN otherwise. No other
// URN validation is performed.
//
// If len(urnOrGlobs) == 0, an unconstrained set will be created.
func NewUrnTargets(urnOrGlobs []string) UrnTargets {
	literals, globs := []resource.URN{}, map[string]*regexp.Regexp{}
	for _, urn := range urnOrGlobs {
		if strings.ContainsRune(urn, '*') {
			globs[urn] = nil
		} else {
			literals = append(literals, resource.URN(urn))
		}
	}
	return UrnTargets{literals, globs}
}

// Create a new set of targets from fully resolved URNs.
func NewUrnTargetsFromUrns(urns []resource.URN) UrnTargets {
	return UrnTargets{urns, nil}
}

// Return a copy of the UrnTargets
func (t UrnTargets) Clone() UrnTargets {
	newLiterals := append(make([]resource.URN, 0, len(t.literals)), t.literals...)
	newGlobs := make(map[string]*regexp.Regexp, len(t.globs))
	maps.Copy(newGlobs, t.globs)
	return UrnTargets{
		literals: newLiterals,
		globs:    newGlobs,
	}
}

// Return if the target set constrains the set of acceptable URNs.
func (t UrnTargets) IsConstrained() bool {
	return len(t.literals) > 0 || len(t.globs) > 0
}

// Get a regexp that can match on the glob. This function caches regexp generation.
func (t UrnTargets) getMatcher(glob string) *regexp.Regexp {
	if r := t.globs[glob]; r != nil {
		return r
	}
	segmentGlob := strings.Split(glob, "**")
	for i, v := range segmentGlob {
		part := strings.Split(v, "*")
		for i, v := range part {
			part[i] = regexp.QuoteMeta(v)
		}
		segmentGlob[i] = strings.Join(part, "[^:]*")
	}

	// Because we have quoted all input, this is safe to compile.
	r := regexp.MustCompile("^" + strings.Join(segmentGlob, ".*") + "$")

	// We cache and return the matcher
	t.globs[glob] = r
	return r
}

// Check if Targets contains the URN.
//
// If method receiver is not initialized, `true` is always returned.
func (t UrnTargets) Contains(urn resource.URN) bool {
	if !t.IsConstrained() {
		return true
	}
	if slices.Contains(t.literals, urn) {
		return true
	}
	for glob := range t.globs {
		if t.getMatcher(glob).MatchString(string(urn)) {
			return true
		}
	}
	return false
}

// URN literals specified as targets.
//
// It doesn't make sense to iterate over all targets, since the list of targets may be
// infinite.
func (t UrnTargets) Literals() []resource.URN {
	return t.literals
}

// Adds a literal iff t is already initialized.
func (t *UrnTargets) addLiteral(urn resource.URN) {
	if t.IsConstrained() {
		t.literals = append(t.literals, urn)
	}
}

// StepExecutorEvents is an interface that can be used to hook resource lifecycle events.
type StepExecutorEvents interface {
	OnSnapshotWrite(base *Snapshot) error
	OnRebuiltBaseState() error
	OnResourceStepPre(step Step) (any, error)
	OnResourceStepPost(ctx any, step Step, status resource.Status, err error) error
	OnResourceOutputs(step Step) error
}

// StateMigrationEvents is implemented by event handlers that can persist state migrations.
type StateMigrationEvents interface {
	OnStateMigration(transaction *StateMigrationTransaction) error
}

// PolicyEvents is an interface that can be used to hook policy events.
type PolicyEvents interface {
	OnPolicyViolation(resource.URN, plugin.AnalyzeDiagnostic, []apitype.PolicyEventException)
	OnPolicyRemediation(resource.URN, plugin.Remediation, property.Map, property.Map)
	OnPolicyAnalyzeSummary(plugin.PolicySummary)
	OnPolicyRemediateSummary(plugin.PolicySummary)
	OnPolicyAnalyzeStackSummary(plugin.PolicySummary)
}

// Events is an interface that can be used to hook interesting engine events.
type Events interface {
	StepExecutorEvents
	PolicyEvents
	StateMigrationEvents
}

type resourcePlans struct {
	m     sync.RWMutex
	plans Plan
	// Same steps may be generated before a later delete creates a plan for the same URN.
	deferredSames map[resource.URN][]display.StepOp
}

func newResourcePlan(config config.Map) *resourcePlans {
	return &resourcePlans{
		plans:         NewPlan(config),
		deferredSames: map[resource.URN][]display.StepOp{},
	}
}

func (m *resourcePlans) set(urn resource.URN, plan *ResourcePlan) {
	m.m.Lock()
	defer m.m.Unlock()

	if _, ok := m.plans.ResourcePlans[urn]; ok {
		panic(fmt.Sprintf("tried to set resource plan for %s but it's already been set", urn))
	}

	m.plans.ResourcePlans[urn] = plan
}

func (m *resourcePlans) get(urn resource.URN) (*ResourcePlan, bool) {
	m.m.RLock()
	defer m.m.RUnlock()

	p, ok := m.plans.ResourcePlans[urn]
	return p, ok
}

func (m *resourcePlans) deferSame(urn resource.URN) {
	m.m.Lock()
	defer m.m.Unlock()

	m.deferredSames[urn] = append(m.deferredSames[urn], OpSame)
}

func (m *resourcePlans) plan() *Plan {
	m.m.Lock()
	defer m.m.Unlock()

	for urn, ops := range m.deferredSames {
		if plan, ok := m.plans.ResourcePlans[urn]; ok {
			plan.Ops = append(ops, plan.Ops...)
		}
	}
	clear(m.deferredSames)

	return &m.plans
}

// inFlightExtension tracks an extension applied (or being applied) to a provider.
// The done promise resolves once the provider's Parameterize call for this
// extension finishes (successfully or not).
type inFlightExtension struct {
	ref  apitype.ExtensionRef
	done *promise.CompletionSource[struct{}]
}

// A Deployment manages the iterative computation and execution of a deployment based on a stream of goal states.
// A running deployment emits events that indicate its progress. These events must be used to record the new state
// of the deployment target.
type Deployment struct {
	// the plugin context (for provider operations).
	ctx *plugin.Context
	// options for this deployment.
	opts *Options
	// event handlers for this deployment.
	events Events
	// Channel to collect panic errors from goroutines
	panicErrs chan error
	// writeSnapshot indicates whether or not the deployment should write a new snapshot at the beginning
	// of the deployment. This is true if the previous snapshot was migrated to add providers
	writeSnapshot bool
	// the deployment target.
	target *Target
	// the old resource snapshot for comparison.
	prev *Snapshot
	// true if prev has resources that require a refresh before update.
	hasRefreshBeforeUpdateResources bool
	// a map of all old non-deleted resources.
	olds map[resource.URN]*pkgresource.State
	// a map of all old resources
	allOlds map[resource.URN][]*pkgresource.State
	// a map of all old resource views, keyed by the owning resource's URN.
	oldViews map[resource.URN][]*pkgresource.State
	// a map of all planned resource changes, if any.
	plan *Plan
	// resources to import, if this is an import deployment.
	imports []Import
	// true if this is an import deployment.
	isImport bool
	// the schema cache for this deployment, if any.
	schemaLoader schema.Loader
	// the source of new resources.
	source Source
	// the policy analyzers to run during this deployment.
	analyzers []plugin.Analyzer
	// the policy exceptions to apply to each analyzer's violations.
	policyExceptions map[plugin.Analyzer]resourceanalyzer.PolicyExceptions
	// the dependency graph of the old snapshot.
	depGraph *graph.DependencyGraph
	// the provider registry for this deployment.
	providers *providers.Registry
	// the set of resource goals generated by the deployment.
	goals *gsync.Map[resource.URN, *pkgresource.Goal]
	// the set of new resources generated by the deployment.
	news *gsync.Map[resource.URN, *pkgresource.State]
	// the set of new resource plans.
	newPlans *resourcePlans
	// the set of resources read as part of the deployment
	reads *gsync.Map[resource.URN, *pkgresource.State]
	// the resource status server.
	resourceStatus *resourceStatusServer
	// the resource hook registry for this deployment
	resourceHooks *ResourceHooks

	// stateMigrationRewrites contains reference rewrites from migrations committed during this deployment. They are
	// used to normalize references retained by the program across a migration.
	stateMigrationRewritesM sync.RWMutex
	stateMigrationRewrites  []*stateMigrationRewrite

	// postStepErrors collects errors reported by phases that run after a step's primary cloud operation has succeeded
	// (e.g. an after-hook callback). The step itself is still treated as successful and its state is committed to the
	// snapshot, but the deployment as a whole will be cancelled.
	postStepErrors []error
	// postStepErrorsLock guards postStepErrors.
	postStepErrorsLock sync.Mutex

	// the in-flight extension parameterizations, by reference
	extensions  map[sdkproviders.Reference][]inFlightExtension
	extensionsM sync.Mutex
}

// RecordPostStepError records an error that occurred after a step's cloud operation completed successfully. The step's
// snapshot commit is allowed to proceed normally so state matches cloud reality, but the overall deployment is reported
// as failed.
func (d *Deployment) RecordPostStepError(err error) {
	d.postStepErrorsLock.Lock()
	defer d.postStepErrorsLock.Unlock()
	d.postStepErrors = append(d.postStepErrors, err)
}

// PostStepError returns the joined post-step errors collected during the deployment, or nil if none were recorded.
func (d *Deployment) PostStepError() error {
	d.postStepErrorsLock.Lock()
	defer d.postStepErrorsLock.Unlock()
	if len(d.postStepErrors) == 0 {
		return nil
	}
	return errors.Join(d.postStepErrors...)
}

// LookupOrRegisterExtension is the atomic dedup point for extension parameterization.
// If the (provider, ref) pair is already in flight or done, returns the existing Promise
// (caller should wait on it) and a nil CompletionSource.
// If the pair is not yet registered, atomically records a new in-flight entry and returns
// the CompletionSource. The caller MUST eventually call Fulfill or Reject on it — the
// caller is now responsible for performing the parameterize work and signaling completion.
// Exactly one of the returned values is non-nil.
func (d *Deployment) LookupOrRegisterExtension(
	provider sdkproviders.Reference, ref apitype.ExtensionRef,
) (existing *promise.Promise[struct{}], created *promise.CompletionSource[struct{}]) {
	d.extensionsM.Lock()
	defer d.extensionsM.Unlock()
	for _, e := range d.extensions[provider] {
		if e.ref == ref {
			return e.done.Promise(), nil
		}
	}
	completionSource := &promise.CompletionSource[struct{}]{}
	d.extensions[provider] = append(d.extensions[provider], inFlightExtension{
		ref:  ref,
		done: completionSource,
	})
	return nil, completionSource
}

// ParameterizeExtension parameterizes the provider behind providerRef with ext. It calls the provider's Parameterize
// once per (providerRef, ref) pair for the whole deployment, whichever of a resource, a remote component, an invoke or
// a call needs the extension first. Concurrent callers for the same pair wait for that one call to finish.
func (d *Deployment) ParameterizeExtension(
	ctx context.Context, providerRef sdkproviders.Reference, ref apitype.ExtensionRef, ext apitype.Extension,
) (err error) {
	existing, created := d.LookupOrRegisterExtension(providerRef, ref)
	if created == nil {
		_, err := existing.Result(ctx)
		return err
	}
	defer func() {
		if err != nil {
			created.MustReject(err)
		} else {
			created.MustFulfill(struct{}{})
		}
	}()
	provider, ok := d.providers.GetProvider(providerRef)
	if !ok {
		return fmt.Errorf("provider %s not registered", providerRef)
	}
	version, err := semver.Parse(ext.Version)
	if err != nil {
		return fmt.Errorf("parse extension version %q: %w", ext.Version, err)
	}
	// Other callers share the result, so the cancellation of this caller must not fail the call for them.
	resp, err := provider.Parameterize(context.WithoutCancel(ctx), plugin.ParameterizeRequest{
		Parameters: &plugin.ParameterizeValue{
			Name:    ext.Name,
			Version: version,
			Value:   ext.Value,
		},
	})
	if err != nil {
		return fmt.Errorf("parameterize provider for extension %q: %w", ext.Name, err)
	}
	if resp.Name != ext.Name {
		return fmt.Errorf("parameterize response name %q does not match expected package %q", resp.Name, ext.Name)
	}
	return nil
}

// addDefaultProviders adds any necessary default provider definitions and references to the given snapshot. Version
// information for these providers is sourced from the snapshot's manifest; inputs parameters are sourced from the
// stack's configuration.
//
// Returns true if the snapshot was modified, false otherwise, and an error if one occurred.
func addDefaultProviders(target *Target, source Source, prev *Snapshot) (bool, error) {
	if prev == nil {
		return false, nil
	}

	// Pull the versions we'll use for default providers from the snapshot's manifest.
	defaultProviderInfo := make(map[tokens.Package]workspace.PluginDescriptor)
	for _, p := range prev.Manifest.Plugins {
		defaultProviderInfo[tokens.Package(p.Name)] = p.Spec()
	}

	// Determine the necessary set of default providers and inject references to default providers as appropriate.
	//
	// We do this by scraping the snapshot for custom resources that does not reference a provider and adding
	// default providers for these resources' packages. Each of these resources is rewritten to reference the default
	// provider for its package.
	//
	// The configuration for each default provider is pulled from the stack's configuration information.
	var defaultProviders []*pkgresource.State
	defaultProviderRefs := make(map[tokens.Package]sdkproviders.Reference)
	for _, res := range prev.Resources {
		if sdkproviders.IsProviderType(res.URN.Type()) || !res.Custom || res.Provider != "" {
			continue
		}

		pkg := res.URN.Type().Package()
		ref, ok := defaultProviderRefs[pkg]
		if !ok {
			inputs, err := target.GetPackageConfig(pkg)
			if err != nil {
				return false, fmt.Errorf("could not fetch configuration for default provider '%v'", pkg)
			}
			if pkgInfo, ok := defaultProviderInfo[pkg]; ok {
				inputs = providers.SetProviderVersion(inputs, pkgInfo.Version)
				inputs = providers.SetProviderURL(inputs, pkgInfo.PluginDownloadURL)
				inputs = providers.SetProviderChecksums(inputs, pkgInfo.Checksums)
			}

			uuid, err := uuid.NewV4()
			if err != nil {
				return false, err
			}

			urn, id := defaultProviderURN(target, source, pkg), resource.ID(uuid.String())
			ref, err = sdkproviders.NewReference(urn, id)
			contract.Assertf(err == nil,
				"could not create provider reference with URN %v and ID %v", urn, id)

			minputs := resource.ToResourcePropertyMap(inputs)
			provider := &pkgresource.State{
				Type:    urn.Type(),
				URN:     urn,
				Custom:  true,
				ID:      id,
				Inputs:  minputs,
				Outputs: minputs,
			}
			defaultProviders = append(defaultProviders, provider)
			defaultProviderRefs[pkg] = ref
		}
		res.Provider = ref.String()
	}

	changed := false
	// If any default providers are necessary, prepend their definitions to the snapshot's resources. This trivially
	// guarantees that all default provider references name providers that precede the referent in the snapshot.
	if len(defaultProviders) != 0 {
		changed = true
		prev.Resources = append(defaultProviders, prev.Resources...)
	}

	return changed, nil
}

// migrateProviders is responsible for adding default providers to old snapshots and filling in output properties for
// providers that do not have them.
//
// Returns true if the snapshot was modified, false otherwise, and an error if one occurred.
func migrateProviders(target *Target, prev *Snapshot, source Source) (bool, error) {
	// Add any necessary default provider references to the previous snapshot in order to accommodate stacks that were
	// created prior to the changes that added first-class providers. We do this here rather than in the migration
	// package s.t. the inputs to any default providers (which we fetch from the stacks's configuration) are as
	// accurate as possible.
	changed, err := addDefaultProviders(target, source, prev)
	if err != nil {
		return changed, err
	}

	// Migrate provider resources from the old, output-less format to the new format where all inputs are reflected as
	// outputs.
	if prev != nil {
		for _, res := range prev.Resources {
			// If we have no old outputs for a provider, use its old inputs as its old outputs. This handles the
			// scenario where the CLI is being upgraded from a version that did not reflect provider inputs to
			// provider outputs, and a provider is being upgraded from a version that did not implement DiffConfig to
			// a version that does.
			if sdkproviders.IsProviderType(res.URN.Type()) && len(res.Inputs) != 0 && len(res.Outputs) == 0 {
				changed = true
				// Importantly DO NOT copy the __internal key to the outputs. This key is only expected on inputs.
				res.Outputs = make(resource.PropertyMap)
				for k, v := range res.Inputs {
					if k == "__internal" {
						continue
					}
					res.Outputs[k] = v
				}
			}
		}
	}

	return changed, nil
}

// buildResourceMaps produces maps of old resources and views from the previous snapshot for fast access. It returns the
// old resources, whether the previous snapshot contained any resources that require a refresh before update, a map of
// old resources keyed by URN, and a map of old resource views keyed by URN of the resource they are a view of. It
// returns an error if there are duplicate resources in the previous snapshot.
func buildResourceMaps(prev *Snapshot) (
	[]*pkgresource.State,
	bool,
	map[resource.URN]*pkgresource.State,
	map[resource.URN][]*pkgresource.State,
	map[resource.URN][]*pkgresource.State,
	error,
) {
	var hasRefreshBeforeUpdateResources bool
	olds := make(map[resource.URN]*pkgresource.State)
	oldViews := make(map[resource.URN][]*pkgresource.State)
	allOlds := make(map[resource.URN][]*pkgresource.State)
	if prev == nil {
		return nil, hasRefreshBeforeUpdateResources, olds, allOlds, oldViews, nil
	}

	for _, oldres := range prev.Resources {
		allOlds[oldres.URN] = append(allOlds[oldres.URN], oldres)
		// Ignore resources that are pending deletion; these should not be recorded in the LUT.
		if oldres.Delete {
			continue
		}

		hasRefreshBeforeUpdateResources = hasRefreshBeforeUpdateResources || oldres.RefreshBeforeUpdate

		urn := oldres.URN
		if oldres.Custom && oldres.ID == "" {
			return nil, false, nil, nil, nil, fmt.Errorf(
				"resource '%s' is marked as custom but has no ID; "+
					"remove it with `pulumi state remove --disable-integrity-checking '%s'` before retrying", urn, urn)
		}
		if olds[urn] != nil {
			if oldres.Delete {
				continue
			}
			if !olds[urn].Delete {
				return nil, false, nil, nil, nil, fmt.Errorf("unexpected duplicate resource '%s'", urn)
			}
		}
		olds[urn] = oldres

		// If this resource is a view of another resource, add it to the list of views for that resource.
		if oldres.ViewOf != "" {
			oldViews[oldres.ViewOf] = append(oldViews[oldres.ViewOf], oldres)
		}
	}

	return prev.Resources, hasRefreshBeforeUpdateResources, olds, allOlds, oldViews, nil
}

// NewDeployment creates a new deployment from a resource snapshot plus a package to evaluate.
//
// From the old and new states, it understands how to orchestrate an evaluation and analyze the resulting resources.
// The deployment may be used to simply inspect a series of operations, or actually perform them; these operations are
// generated based on analysis of the old and new states.  If a resource exists in new, but not old, for example, it
// results in a create; if it exists in both, but is different, it results in an update; and so on and so forth.
//
// Note that a deployment uses internal concurrency and parallelism in various ways, so it must be closed if for some
// reason it isn't carried out to its final conclusion. This will result in cancellation and reclamation of resources.
func NewDeployment(
	ctx *plugin.Context,
	opts *Options,
	events Events,
	target *Target,
	prev *Snapshot,
	plan *Plan,
	source Source,
	backendClient BackendClient,
	resourceHooks *ResourceHooks,
) (*Deployment, error) {
	contract.Requiref(ctx != nil, "ctx", "must not be nil")
	contract.Requiref(target != nil, "target", "must not be nil")
	contract.Requiref(source != nil, "source", "must not be nil")

	needsWrite, err := migrateProviders(target, prev, source)
	if err != nil {
		return nil, err
	}

	// Produce a map of all old resources for fast access.
	//
	// NOTE: we can and do mutate prev.Resources, olds, and depGraph during execution after performing a refresh. See
	// deploymentExecutor.refresh for details.
	oldResources, hasRefreshBeforeUpdateResources, olds, allOlds, oldViews, err := buildResourceMaps(prev)
	if err != nil {
		return nil, err
	}

	// Build the dependency graph for the old resources.
	depGraph := graph.NewDependencyGraph(oldResources)

	// Create a goal map for the deployment.
	newGoals := &gsync.Map[resource.URN, *pkgresource.Goal]{}

	// Create a resource map for the deployment.
	newResources := &gsync.Map[resource.URN, *pkgresource.State]{}

	reads := &gsync.Map[resource.URN, *pkgresource.State]{}

	// Create a new builtin provider. This provider implements features such as `getStack`.
	builtins := newBuiltinProvider(backendClient, newResources, reads, ctx.Diag)

	// Create a new provider registry. Although we really only need to pass in any providers that were present in the
	// old resource list, the registry itself will filter out other sorts of resources when processing the prior state,
	// so we just pass all of the old resources.
	reg := providers.NewRegistry(ctx, target.QualifiedStackName.String(), opts.DryRun, builtins)

	deployment := &Deployment{
		ctx:                             ctx,
		opts:                            opts,
		events:                          events,
		writeSnapshot:                   needsWrite,
		target:                          target,
		prev:                            prev,
		plan:                            plan,
		hasRefreshBeforeUpdateResources: hasRefreshBeforeUpdateResources,
		olds:                            olds,
		allOlds:                         allOlds,
		oldViews:                        oldViews,
		source:                          source,
		analyzers:                       opts.Analyzers,
		policyExceptions:                opts.PolicyExceptions,
		depGraph:                        depGraph,
		providers:                       reg,
		goals:                           newGoals,
		news:                            newResources,
		newPlans:                        newResourcePlan(target.Config),
		reads:                           reads,
		resourceHooks:                   resourceHooks,
		extensions:                      map[sdkproviders.Reference][]inFlightExtension{},
	}

	// Create a new resource status server for this deployment.
	deployment.resourceStatus, err = newResourceStatusServer(deployment)
	if err != nil {
		return nil, err
	}

	return deployment, nil
}

func (d *Deployment) Ctx() *plugin.Context                      { return d.ctx }
func (d *Deployment) Target() *Target                           { return d.target }
func (d *Deployment) Diag() diag.Sink                           { return d.ctx.Diag }
func (d *Deployment) Prev() *Snapshot                           { return d.prev }
func (d *Deployment) Olds() map[resource.URN]*pkgresource.State { return d.olds }
func (d *Deployment) Source() Source                            { return d.source }

// IgnoresProtect returns true if the step's deployment has been configured to ignore the protect
// resource option (i.e. --ignore-protect was set), allowing protected resources to be deleted.
func IgnoresProtect(step Step) bool {
	d := step.Deployment()
	return d != nil && d.opts != nil && d.opts.IgnoreProtect
}

// SameProvider configures a provider from state without changes.
// If fromCheck is true, the provider was loaded during Check/Diff and we can reuse it.
// If fromCheck is false (e.g., from EnsureProvider), we load fresh and don't touch UnconfiguredID.
func (d *Deployment) SameProvider(res *pkgresource.State, fromCheck bool) error {
	var ctx context.Context
	if d.ctx == nil {
		ctx = context.Background()
	} else {
		ctx = d.ctx.Base()
	}
	return d.providers.Same(ctx, res, fromCheck)
}

// EnsureProvider ensures that the provider for the given resource is available in the registry. It assumes
// the provider is available in the previous snapshot.
func (d *Deployment) EnsureProvider(provider string) error {
	if provider == "" {
		return nil
	}

	providerRef, err := sdkproviders.ParseReference(provider)
	if err != nil {
		return fmt.Errorf("invalid provider reference %v: %w", provider, err)
	}
	_, has := d.GetProvider(providerRef)
	if !has {
		// We need to create the provider in the registry, find its old state and just "Same" it.
		var providerResource *pkgresource.State
		for _, r := range d.prev.Resources {
			if r.URN == providerRef.URN() && r.ID == providerRef.ID() {
				providerResource = r
				break
			}
		}
		if providerResource == nil {
			return fmt.Errorf("could not find provider %v", providerRef)
		}

		// fromCheck=false because we're loading from state for dependency diffing,
		// not from a Check/Diff flow. We must not touch the UnconfiguredID entry.
		err := d.SameProvider(providerResource, false)
		if err != nil {
			return fmt.Errorf("could not create provider %v: %w", providerRef, err)
		}
	}

	return nil
}

// ensureProviderExtension parameterizes a resource's provider with the extension the resource references, if any.
func (d *Deployment) ensureProviderExtension(res *pkgresource.State) error {
	if res.ExtensionRef == "" || d.prev == nil {
		return nil
	}
	providerRef, err := sdkproviders.ParseReference(res.Provider)
	if err != nil {
		return fmt.Errorf("invalid provider reference %v: %w", res.Provider, err)
	}
	if _, ok := d.providers.GetProvider(providerRef); !ok {
		return nil
	}
	ref := res.ExtensionRef
	blob, ok := d.prev.Extensions[ref]
	if !ok {
		return fmt.Errorf("extension blob for %s (resource %s) not found in snapshot", res.ExtensionRef, res.URN)
	}
	return d.ParameterizeExtension(context.TODO(), providerRef, ref, blob)
}

func (d *Deployment) GetProvider(ref sdkproviders.Reference) (plugin.Provider, bool) {
	return d.providers.GetProvider(ref)
}

// GetOldViews returns the old views for the given URN.
func (d *Deployment) GetOldViews(urn resource.URN) []plugin.View {
	return slice.Map(d.oldViews[urn], func(res *pkgresource.State) plugin.View {
		view := plugin.View{
			Type:    res.URN.Type(),
			Name:    res.URN.Name(),
			Inputs:  resource.FromResourcePropertyMap(res.Inputs),
			Outputs: resource.FromResourcePropertyMap(res.Outputs),
		}
		if res.Parent != "" && res.Parent != res.ViewOf {
			view.ParentType = res.Parent.Type()
			view.ParentName = res.Parent.Name()
		}
		return view
	})
}

// generateURN generates a resource's URN from its parent, type, and name under the scope of the deployment's stack and
// project.
func (d *Deployment) generateURN(parent resource.URN, ty tokens.Type, name string) resource.URN {
	// Use the resource goal state name to produce a globally unique URN.
	parentType := tokens.Type("")
	if parent != "" && parent.QualifiedType() != resource.RootStackType {
		// Skip empty parents and don't use the root stack type; otherwise, use the full qualified type.
		parentType = parent.QualifiedType()
	}

	return resource.NewURN(d.Target().Name.Q(), d.source.Project(), parentType, ty, name)
}

// defaultProviderURN generates the URN for the global provider given a package.
func defaultProviderURN(target *Target, source Source, pkg tokens.Package) resource.URN {
	return resource.NewURN(target.Name.Q(), source.Project(), "", sdkproviders.MakeProviderType(pkg), "default")
}

// generateEventURN generates a URN for the resource associated with the given event.
func (d *Deployment) generateEventURN(event SourceEvent) resource.URN {
	contract.Requiref(event != nil, "event", "must not be nil")

	switch e := event.(type) {
	case RegisterResourceEvent:
		goal := e.Goal()
		return d.generateURN(goal.Parent, goal.Type, goal.Name)
	case ReadResourceEvent:
		return d.generateURN(e.Parent(), e.Type(), e.Name())
	case RegisterResourceOutputsEvent:
		return e.URN()
	default:
		return ""
	}
}

// Execute executes a deployment to completion, using the given cancellation context and running a preview or update.
func (d *Deployment) Execute(ctx context.Context) (*Plan, error) {
	deploymentExec := newDeploymentExecutor(d)
	return deploymentExec.Execute(ctx)
}

// Close cleans up any resources associated with the deployment, such as the resource status server.
func (d *Deployment) Close() error {
	if d.resourceStatus != nil {
		if err := d.resourceStatus.Close(); err != nil {
			return err
		}
		d.resourceStatus = nil
	}

	return nil
}

// toPropertyMapPtr converts a resource.PropertyMap to a *property.Map, preserving the
// nil-vs-empty distinction (nil input yields a nil pointer).
func toPropertyMapPtr(m resource.PropertyMap) *property.Map {
	if m == nil {
		return nil
	}
	return new(resource.FromResourcePropertyMap(m))
}

// RunHooks runs all the before/after hooks on the given state. A hook that returns an error will cause an error return,
// unless the hook has IgnoreErrors set, in which case the error is logged as a warning.
func (d *Deployment) RunHooks(
	hooks []string, hookType resource.HookType, id resource.ID, urn resource.URN,
	name string, typ tokens.Type, oldOptions, newOptions *pulumirpc.ResourceOptions,
	newInputs, oldInputs, newOutputs, oldOutputs resource.PropertyMap,
) error {
	for _, hookName := range hooks {
		hook, err := d.resourceHooks.GetResourceHook(hookName)
		if err != nil {
			return fmt.Errorf("hook %q was not registered", hookName)
		}
		if d.opts != nil && d.opts.DryRun && !hook.OnDryRun {
			continue
		}
		logging.V(9).Infof("calling hook %q for urn %s", hookName, urn)
		err = hook.Callback(
			d.Ctx().Base(),
			urn, id, name, typ,
			oldOptions,
			newOptions,
			toPropertyMapPtr(newInputs),
			toPropertyMapPtr(oldInputs),
			toPropertyMapPtr(newOutputs),
			toPropertyMapPtr(oldOutputs),
		)
		if err != nil {
			if hook.IgnoreErrors {
				d.Diag().Warningf(&diag.Diag{
					URN:     urn,
					Message: fmt.Sprintf("%s hook %q failed: %s", hookType, hookName, err),
				})
				continue
			}
			switch {
			case resource.IsBeforeHook(hookType):
				return fmt.Errorf("before hook %q failed: %w", hookName, err)
			case resource.IsAfterHook(hookType):
				return fmt.Errorf("after hook %q failed: %w", hookName, err)
			default:
				return fmt.Errorf("unknown hook type %q: %w", hookType, err)
			}
		}
	}
	return nil
}

// RunErrorHooks runs all error hooks on the given state. A hook that returns an error will cause an error return.
func (d *Deployment) RunErrorHooks(
	hooks []string, id resource.ID, urn resource.URN,
	name string, typ tokens.Type, oldOptions, newOptions *pulumirpc.ResourceOptions,
	newInputs, oldInputs, oldOutputs resource.PropertyMap,
	failedOperation string, errors []string,
) (bool, error) {
	shouldRetry := false

	for _, hookName := range hooks {
		hook, err := d.resourceHooks.GetErrorHook(hookName)
		if err != nil {
			return false, fmt.Errorf("error hook %q was not registered", hookName)
		}
		logging.V(9).Infof("calling error hook %q for urn %s", hookName, urn)
		retry, err := hook.Callback(
			d.Ctx().Base(),
			urn, id, name, typ,
			oldOptions,
			newOptions,
			toPropertyMapPtr(newInputs),
			toPropertyMapPtr(oldInputs),
			toPropertyMapPtr(oldOutputs),
			failedOperation,
			errors,
		)
		if err != nil {
			return false, fmt.Errorf("error hook %q failed: %w", hookName, err)
		}
		shouldRetry = shouldRetry || retry
	}
	return shouldRetry, nil
}
