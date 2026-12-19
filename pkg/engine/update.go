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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/gofrs/uuid"
	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/pkg/v3/display"
	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"
	resourceanalyzer "github.com/pulumi/pulumi/pkg/v3/resource/analyzer"
	"github.com/pulumi/pulumi/pkg/v3/resource/autonaming"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/promise"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
)

// ResolvedPolicyEnvironment holds resolved ESC environment data for a policy pack.
type ResolvedPolicyEnvironment struct {
	// Config to merge into the policy pack's config (from ESC policyConfig).
	Config map[string]*json.RawMessage
	// EnvironmentVariables to inject into the analyzer process.
	EnvironmentVariables map[string]string
	// Secrets are secret values from the environment that should be filtered from logs.
	Secrets []string
}

// PolicyEnvironmentResolver resolves ESC environment references for local
// policy packs. Backends that support ESC provide an implementation; when nil,
// environment references in local pack config are an error.
type PolicyEnvironmentResolver interface {
	ResolveEnvironments(ctx context.Context, environments []string) (*ResolvedPolicyEnvironment, error)
}

// parsePolicyConfigKey splits a policyConfig key into an optional pack name
// prefix and the policy name. Keys may be "policyName" or "packName:policyName".
// This mirrors pulumiConfig's optional namespace pattern (e.g., "aws:region").
func parsePolicyConfigKey(key string) (packName, policyName string) {
	if before, after, ok := strings.Cut(key, ":"); ok {
		return before, after
	}
	return "", key
}

// mergePolicyConfig merges ESC-resolved policy config into the base API config
// using JSON merge patch semantics (RFC 7386), matching the stack config merge
// behavior. API config (set by admins via the service) wins on conflict, but
// ESC properties that don't conflict are preserved. Namespaced keys
// ("packName:policyName") are only applied when packName matches the given pack
// name. Returns a new map; neither input is mutated.
func mergePolicyConfig(
	base map[string]*json.RawMessage,
	escConfig map[string]*json.RawMessage,
	packName string,
) map[string]*json.RawMessage {
	if len(escConfig) == 0 {
		return base
	}
	merged := make(map[string]*json.RawMessage, len(base)+len(escConfig))
	maps.Copy(merged, base)
	for rawKey, v := range escConfig {
		packPrefix, policyName := parsePolicyConfigKey(rawKey)
		if packPrefix != "" && packPrefix != packName {
			continue
		}
		existing, exists := merged[policyName]
		if !exists {
			merged[policyName] = v
		} else {
			// Deep merge: ESC provides defaults, API config wins on conflict.
			if deepMerged, err := deepMergePolicyJSON(existing, v); err == nil {
				merged[policyName] = deepMerged
			}
			// On error, keep the API config value as-is.
		}
	}
	return merged
}

// deepMergePolicyJSON recursively merges two JSON policy config blobs.
// Properties in base (API config) take precedence over override (ESC config).
// Override-only properties are preserved. When both sides have an object at the
// same key, the merge recurses. This matches the stack config merge behavior
// (object.Merge in sdk/go/common/resource/config/object.go).
// If either value is not a JSON object, base wins entirely.
func deepMergePolicyJSON(base, override *json.RawMessage) (*json.RawMessage, error) {
	var baseMap, overrideMap map[string]any
	if err := json.Unmarshal(*base, &baseMap); err != nil {
		return base, nil
	}
	if err := json.Unmarshal(*override, &overrideMap); err != nil {
		return base, nil
	}
	deepMergeMap(overrideMap, baseMap)
	result, err := json.Marshal(overrideMap)
	if err != nil {
		return nil, err
	}
	raw := json.RawMessage(result)
	return &raw, nil
}

// deepMergeMap recursively merges src into dst. Values in src take precedence.
// When both src and dst have a map[string]any at the same key, the merge recurses.
func deepMergeMap(dst, src map[string]any) {
	for k, sv := range src {
		dv, exists := dst[k]
		if !exists {
			dst[k] = sv
			continue
		}
		srcMap, srcOk := sv.(map[string]any)
		dstMap, dstOk := dv.(map[string]any)
		if srcOk && dstOk {
			deepMergeMap(dstMap, srcMap)
		} else {
			dst[k] = sv
		}
	}
}

// mergeAnalyzerConfig merges two AnalyzerPolicyConfig maps. When both base and
// overlay define the same policy key, the struct fields are deep-merged:
// overlay's EnforcementLevel wins if set, and Properties maps are recursively
// merged via deepMergeMap (overlay wins on conflict). This matches the deep
// merge behavior of the cloud path's mergePolicyConfig/deepMergePolicyJSON.
func mergeAnalyzerConfig(
	base, overlay map[string]plugin.AnalyzerPolicyConfig,
) map[string]plugin.AnalyzerPolicyConfig {
	if len(overlay) == 0 {
		return base
	}
	result := make(map[string]plugin.AnalyzerPolicyConfig, len(base)+len(overlay))
	maps.Copy(result, base)
	for k, ov := range overlay {
		bv, exists := result[k]
		if !exists {
			result[k] = ov
			continue
		}
		// Overlay enforcement level wins if set.
		if ov.EnforcementLevel != "" {
			bv.EnforcementLevel = ov.EnforcementLevel
		}
		// Deep merge properties: overlay wins on conflict.
		// Clone base properties first to avoid mutating the original map.
		if len(ov.Properties) > 0 {
			merged := make(map[string]any, len(bv.Properties)+len(ov.Properties))
			maps.Copy(merged, bv.Properties)
			deepMergeMap(merged, ov.Properties)
			bv.Properties = merged
		}
		result[k] = bv
	}
	return result
}

// RequiredPolicy represents a set of policies to apply during an update.
type RequiredPolicy interface {
	// Name provides the user-specified name of the PolicyPack.
	Name() string
	// Version of the PolicyPack.
	Version() string
	// LocalPath returns the local path of the PolicyPack.
	LocalPath() (string, error)
	// Ensure that the policy is downloaded & installed on disk.
	EnsureInstalled(
		ctx *plugin.Context,
		downloadWrapper func(stream io.ReadCloser, size int64) io.ReadCloser,
		installWriter io.Writer,
	) error
	// Config returns the PolicyPack's configuration.
	Config() map[string]*json.RawMessage
	// ResolveEnvironments opens any referenced ESC environments and returns
	// resolved config and environment variables. Returns nil, nil if no environments are referenced.
	ResolveEnvironments(ctx context.Context) (*ResolvedPolicyEnvironment, error)
	// Exceptions returns the PolicyPack's active policy exceptions, keyed by exception ID.
	// Each value should be an apitype.PolicyException.
	Exceptions() map[string]json.RawMessage
}

// LocalPolicyPack represents a set of local Policy Packs to apply during an update.
type LocalPolicyPack struct {
	// Name provides the user-specified name of the Policy Pack.
	Name string
	// Version of the local Policy Pack.
	Version string
	// Path of the local Policy Pack.
	Path string
	// Path of the local Policy Pack's JSON config file.
	Config string
}

// NameForEvents encodes a local policy pack's information in a single string which can
// be used for engine events. It is done this way so we don't lose path information.
func (pack LocalPolicyPack) NameForEvents() string {
	path := abbreviateFilePath(pack.Path)
	return fmt.Sprintf("%s|local|%s", pack.Name, path)
}

// GetLocalPolicyPackInfoFromEventName round trips the NameForEvents back into a name/path pair.
func GetLocalPolicyPackInfoFromEventName(name string) (string, string) {
	parts := strings.Split(name, "|")
	if len(parts) != 3 {
		return "", ""
	}
	return parts[0], parts[2]
}

// MakeLocalPolicyPacks is a helper function for converting the list of local Policy
// Pack paths to list of LocalPolicyPack. The name of the Local Policy Pack is not set
// since we must load up the Policy Pack plugin to determine its name.
func MakeLocalPolicyPacks(localPaths []string, configPaths []string) []LocalPolicyPack {
	// If we have any configPaths, we should have already validated that the length of
	// the localPaths and configPaths are the same.
	contract.Assertf(len(configPaths) == 0 || len(configPaths) == len(localPaths),
		"configPaths must be empty or match localPaths count (%d), got %d", len(localPaths), len(configPaths))

	r := make([]LocalPolicyPack, len(localPaths))
	for i, p := range localPaths {
		var config string
		if len(configPaths) > 0 {
			config = configPaths[i]
		}
		r[i] = LocalPolicyPack{
			Path:   p,
			Config: config,
		}
	}
	return r
}

// ConvertLocalPolicyPacksToPaths is a helper function for converting the list of LocalPolicyPacks
// to a list of paths.
func ConvertLocalPolicyPacksToPaths(localPolicyPack []LocalPolicyPack) []string {
	r := make([]string, len(localPolicyPack))
	for i, p := range localPolicyPack {
		r[i] = p.Name
	}
	return r
}

// LoadLocalPolicyPackAnalyzers loads local policy pack analyzers from the given paths,
// configures them with any supplied config files, and returns them ready for use.
func LoadLocalPolicyPackAnalyzers(
	ctx context.Context,
	plugctx *plugin.Context,
	packs []LocalPolicyPack,
	analyzerOpts *plugin.PolicyAnalyzerOptions,
) ([]plugin.Analyzer, error) {
	var analyzers []plugin.Analyzer
	for _, pack := range packs {
		abs, err := filepath.Abs(pack.Path)
		if err != nil {
			return nil, err
		}
		analyzer, err := loadPolicyAnalyzer(ctx, plugctx, tokens.QName(abs), pack.Path, analyzerOpts)
		if err != nil {
			return nil, err
		}
		info, err := analyzer.GetAnalyzerInfo(plugctx.Request())
		if err != nil {
			return nil, err
		}
		var configFromFile map[string]plugin.AnalyzerPolicyConfig
		if pack.Config != "" {
			file, err := resourceanalyzer.LoadPolicyPackConfigFile(pack.Config)
			if err != nil {
				return nil, err
			}
			configFromFile = file.Config
		}
		// Exceptions apply to every pack, but other config needs the pack's support.
		if !info.SupportsConfig {
			if len(configFromFile) > 0 {
				return nil, fmt.Errorf("policy pack %q at %q does not support config", info.Name, pack.Path)
			}
		} else {
			config, validationErrors, err := resourceanalyzer.ReconcilePolicyPackConfig(
				info.Policies, info.InitialConfig, configFromFile)
			if err != nil {
				return nil, fmt.Errorf("reconciling policy config for %q: %w", info.Name, err)
			}
			if len(validationErrors) > 0 {
				sort.Strings(validationErrors)
				return nil, fmt.Errorf("validating policy config for %q: %s",
					info.Name, strings.Join(validationErrors, "; "))
			}
			if err = analyzer.Configure(plugctx.Request(), config); err != nil {
				return nil, fmt.Errorf("configuring policy pack %q: %w", info.Name, err)
			}
		}
		analyzers = append(analyzers, analyzer)
	}
	return analyzers, nil
}

// LocalPolicyPackExceptions reads the policy exceptions from the local policy packs' config files, keyed by their
// analyzers, and warns about exceptions that name policies the pack doesn't have. analyzers[i] must be the analyzer of
// packs[i], as LoadLocalPolicyPackAnalyzers returns them.
func LocalPolicyPackExceptions(
	ctx context.Context,
	sink diag.Sink,
	packs []LocalPolicyPack,
	analyzers []plugin.Analyzer,
) (map[plugin.Analyzer]resourceanalyzer.PolicyExceptions, error) {
	result := map[plugin.Analyzer]resourceanalyzer.PolicyExceptions{}
	for i, pack := range packs {
		if pack.Config == "" {
			continue
		}
		file, err := resourceanalyzer.LoadPolicyPackConfigFile(pack.Config)
		if err != nil {
			return nil, err
		}
		info, err := analyzers[i].GetAnalyzerInfo(ctx)
		if err != nil {
			return nil, err
		}
		for _, w := range file.Exceptions.UnknownPolicyWarnings(info.Name, info.Policies) {
			sink.Warningf(diag.Message("", "%s"), w)
		}
		result[analyzers[i]] = file.Exceptions
	}
	return result, nil
}

// HostFactory constructs the plugin host for a deployment.
type HostFactory func(
	ctx context.Context, d, statusD diag.Sink, debug plugin.DebugContext,
) (plugin.Host, error)

// UpdateOptions contains all the settings for customizing how an update (deploy, preview, or destroy) is performed.
//
// This structure is embedded in another which uses some of the unexported fields, which trips up the `structcheck`
// linter.
//
//nolint:structcheck
type UpdateOptions struct {
	// CloudCredentialEnv overrides the Pulumi backend credentials passed to plugins.
	CloudCredentialEnv map[string]string

	// HintRecorder, if non-nil, is called with each product hint that providers report for their failures.
	HintRecorder func(plugin.Hint)

	// true if the step generator should calculate diffs in parallel via DiffSteps.
	ParallelDiff bool

	// LocalPolicyPacks contains an optional set of policy packs to run as part of this deployment.
	LocalPolicyPacks []LocalPolicyPack

	// RequiredPolicies is the set of policies that are required to run as part of the update.
	RequiredPolicies []RequiredPolicy

	// PolicyEnvResolver resolves ESC environments for local policy packs.
	// Nil when the backend does not support ESC (e.g. DIY backend).
	PolicyEnvResolver PolicyEnvironmentResolver

	// the degree of parallelism for resource operations (<=1 for serial).
	Parallel int32

	// true if debugging output it enabled
	Debug bool

	// true if the plan should refresh before executing.
	Refresh bool

	// true if the plan should run the program as part of refresh.
	RefreshProgram bool

	// true if the plan should run the program as part of destroy.
	DestroyProgram bool

	// Specific resources to replace during an update operation.
	ReplaceTargets deploy.UrnTargets

	// Specific resources to update during a deployment.
	Targets deploy.UrnTargets

	// Specific snippet UUIDs to target during a deployment. Applied in addition to Targets.
	TargetSnippets []string

	// true if we're allowing dependent targets to change, even if not specified in one of the above
	// XXXTargets lists.
	TargetDependents bool

	// Specific resources to skip updating during a deployment.
	Excludes deploy.UrnTargets

	// true if we're ignoring dependent targets, even if not specified in the Excludes lists.
	ExcludeDependents bool

	// true if the engine should use legacy diffing behavior during an update.
	UseLegacyDiff bool

	// true if the engine should use legacy refresh diffing behavior and report
	// only output changes, as opposed to computing diffs against desired state.
	UseLegacyRefreshDiff bool

	// true if the engine should disable provider previews.
	DisableProviderPreview bool

	// true if the engine should disable resource reference support.
	DisableResourceReferences bool

	// true if the engine should disable output value support.
	DisableOutputValues bool

	// true if the engine should not advertise the INVOKE_OUTPUT_VALUES monitor feature. SDKs that check the
	// feature list before opting in will fall back to the legacy union-of-arg-deps behaviour on Invoke. Test-only
	// knob for exercising the fallback path against providers that do advertise `accepts_outputs_in_invoke`.
	DisableInvokeOutputValues bool

	// true if the engine should not advertise the CALL_OUTPUT_VALUES monitor feature. SDKs that check the
	// feature list before opting in will fall back to the legacy union-of-arg-deps behaviour on Call. Test-only
	// knob for exercising the fallback path against providers that do advertise `accepts_outputs_in_call`.
	DisableCallOutputValues bool

	// true if the engine should not advertise the REGISTER_RESOURCE_OUTPUT_VALUES monitor feature. SDKs that
	// check the feature list before opting in will fall back to sending propertyDependencies maps instead of
	// OutputValues on RegisterResource inputs. Test-only knob for exercising the legacy path.
	DisableRegisterResourceOutputValues bool

	// HostFactory builds the plugin host for this operation.
	HostFactory HostFactory

	// The plan to use for the update, if any.
	Plan *deploy.Plan

	// GeneratePlan when true cause plans to be generated, we skip this if we know their not needed (e.g. during up)
	GeneratePlan bool

	// Experimental is true if the engine is in experimental mode (i.e. PULUMI_EXPERIMENTAL was set)
	Experimental bool

	// Strict is true if the update should be constrained to the update plan. Requires GeneratePlan to be true.
	// (i.e. --strict flag was set)
	Strict bool

	// ContinueOnError is true if the engine should continue processing resources after an error is encountered.
	ContinueOnError bool

	// IgnoreProtect is true if the engine should ignore the protect option on resources, allowing
	// protected resources to be deleted or replaced by this operation.
	IgnoreProtect bool

	// AttachDebugger is the list of things to debug.  This can be "program", "all", "plugins", or "plugin:<plugin-name>".
	AttachDebugger []string

	// Autonamer can resolve user's preference for custom autonaming options for a given resource.
	Autonamer autonaming.Autonamer

	// The execution kind of the operation.
	ExecKind string

	// ShowSecrets is true if the engine should display secrets in the CLI.
	ShowSecrets bool

	// SkipPluginPreInstall is true if the engine should skip the up-front plugin install step that
	// otherwise happens during engine setup. Missing plugins will still be installed lazily by
	// the provider registry when they are actually requested.
	SkipPluginPreInstall bool

	// Snippets updates the PCL snippets stored in the stack snapshot as part of this deployment. Keys are snippet
	// UUIDs. A new UUID adds a snippet, an existing UUID replaces that snippet when the value is non-nil, and an
	// existing UUID with a nil value deletes that snippet.
	Snippets map[uuid.UUID]*resource.Snippet
}

func applySnippetUpdates(base []resource.Snippet, updates map[uuid.UUID]*resource.Snippet) ([]resource.Snippet, error) {
	if len(updates) == 0 {
		return base, nil
	}

	byUUID := make(map[uuid.UUID]int, len(base))
	result := make([]resource.Snippet, 0, len(base)+len(updates))
	for i, snippet := range base {
		id, err := uuid.FromString(snippet.UUID)
		if err != nil {
			return nil, fmt.Errorf("snippet at index %d has invalid uuid %q", i, snippet.UUID)
		}
		if other, ok := byUUID[id]; ok {
			return nil, fmt.Errorf("duplicate snippet uuid %q at indexes %d and %d", snippet.UUID, other, i)
		}
		byUUID[id] = len(result)
		result = append(result, snippet)
	}

	keys := make([]uuid.UUID, 0, len(updates))
	for id := range updates {
		if id == uuid.Nil {
			return nil, errors.New("snippet update contains nil uuid")
		}
		keys = append(keys, id)
	}
	sort.Slice(keys, func(i, j int) bool {
		return keys[i].String() < keys[j].String()
	})

	for _, id := range keys {
		snippet := updates[id]
		existing, exists := byUUID[id]
		if snippet == nil {
			if !exists {
				return nil, fmt.Errorf("cannot delete snippet %q: no such snippet in snapshot", id)
			}
			result = append(result[:existing], result[existing+1:]...)
			delete(byUUID, id)
			for i := existing; i < len(result); i++ {
				parsed, err := uuid.FromString(result[i].UUID)
				contract.AssertNoErrorf(err, "validated snippet UUID changed")
				byUUID[parsed] = i
			}
			continue
		}

		updated := *snippet
		if updated.UUID != "" && updated.UUID != id.String() {
			return nil, fmt.Errorf("snippet %q has mismatched uuid %q", id, updated.UUID)
		}
		updated.UUID = id.String()
		if exists {
			result[existing] = updated
		} else {
			byUUID[id] = len(result)
			result = append(result, updated)
		}
	}

	return result, nil
}

func targetWithSnippets(target *deploy.Target, snippets []resource.Snippet) *deploy.Target {
	if target == nil {
		return nil
	}
	next := *target
	if next.Snapshot == nil {
		next.Snapshot = deploy.NewSnapshot(deploy.Manifest{}, nil, nil, nil, deploy.SnapshotMetadata{}, snippets, nil)
		return &next
	}
	snapshot := *next.Snapshot
	snapshot.Snippets = snippets
	next.Snapshot = &snapshot
	return &next
}

// HasChanges returns true if there are any non-same changes in the resulting summary.
func HasChanges(changes display.ResourceChanges) bool {
	var c int
	for op, count := range changes {
		if op != deploy.OpSame &&
			op != deploy.OpRead &&
			op != deploy.OpReadDiscard &&
			op != deploy.OpReadReplacement {
			c += count
		}
	}
	return c > 0
}

func Update(u UpdateInfo, ctx *Context, opts UpdateOptions, dryRun bool) (
	*deploy.Plan, display.ResourceChanges, error,
) {
	contract.Requiref(ctx != nil, "ctx", "cannot be nil")
	defer func() { ctx.Events <- NewCancelEvent() }()

	var baseSnippets []resource.Snippet
	if u.Target != nil && u.Target.Snapshot != nil {
		baseSnippets = u.Target.Snapshot.Snippets
	}
	effectiveSnippets, err := applySnippetUpdates(baseSnippets, opts.Snippets)
	if err != nil {
		return nil, nil, err
	}
	// Snippet deletions are held back until the resources they registered are gone: removing a
	// snippet whose resource delete then fails would orphan the resource with no way to retry
	// the deletion.
	var snippetsPre []resource.Snippet
	var snippetDeletions *snippetDeletionTracker
	if len(opts.Snippets) > 0 {
		u.Target = targetWithSnippets(u.Target, effectiveSnippets)

		upserts := make(map[uuid.UUID]*resource.Snippet, len(opts.Snippets))
		deleted := map[string]bool{}
		for id, snippet := range opts.Snippets {
			if snippet == nil {
				deleted[id.String()] = true
				continue
			}
			upserts[id] = snippet
		}
		snippetsPre = effectiveSnippets
		if len(deleted) > 0 {
			snippetsPre, err = applySnippetUpdates(baseSnippets, upserts)
			if err != nil {
				return nil, nil, err
			}
			var oldResources []*pkgresource.State
			if u.Target != nil && u.Target.Snapshot != nil {
				oldResources = u.Target.Snapshot.Resources
			}
			snippetDeletions = newSnippetDeletionTracker(deleted, oldResources)
		}
	}

	info, err := newDeploymentContext(ctx.Cancel.Base(), u, "update", ctx.ParentSpan)
	if err != nil {
		return nil, nil, err
	}
	defer info.Close()

	emitter, err := makeEventEmitter(ctx.Events, u)
	if err != nil {
		return nil, nil, err
	}
	defer emitter.Close()

	logging.V(7).Infof("*** Starting Update(preview=%v) ***", dryRun)
	defer logging.V(7).Infof("*** Update(preview=%v) complete ***", dryRun)

	// We skip the target check here because the targeted resource may not exist yet.

	return update(ctx, info, &deploymentOptions{
		UpdateOptions:      opts,
		SourceFunc:         newUpdateSource,
		Events:             emitter,
		Diag:               newEventSink(emitter, false),
		StatusDiag:         newEventSink(emitter, true),
		DryRun:             dryRun,
		pluginManager:      ctx.PluginManager,
		snippetsPrePersist: snippetsPre,
		snippetDeletions:   snippetDeletions,
	})
}

// snippetDeletionTracker counts, for each snippet being deleted, how many old resources it
// registered are still in the stack. A snippet's deletion is only persisted once its count
// reaches zero, so a failed resource delete keeps its snippet and can be retried.
type snippetDeletionTracker struct {
	mu        sync.Mutex
	surviving map[string]int
}

func newSnippetDeletionTracker(deleted map[string]bool, oldResources []*pkgresource.State) *snippetDeletionTracker {
	t := &snippetDeletionTracker{surviving: make(map[string]int, len(deleted))}
	for id := range deleted {
		t.surviving[id] = 0
	}
	for _, r := range oldResources {
		if r == nil || r.ViewOf != "" || r.Delete {
			continue
		}
		if _, ok := t.surviving[r.SnippetID]; ok {
			t.surviving[r.SnippetID]++
		}
	}
	return t
}

// recordStep notes when a successfully applied step removed a resource registered by one of the
// tracked snippets.
func (t *snippetDeletionTracker) recordStep(step deploy.Step) {
	if step.Op() != deploy.OpDelete && step.Op() != deploy.OpRemovePendingReplace {
		return
	}
	old := step.Old()
	if old == nil || old.ViewOf != "" || old.Delete {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.surviving[old.SnippetID]; ok {
		t.surviving[old.SnippetID]--
	}
}

// remaining filters snippets down to those that must still be persisted, dropping the tracked
// deletions whose resources are all gone. The second return value reports whether anything was
// dropped.
func (t *snippetDeletionTracker) remaining(snippets []resource.Snippet) ([]resource.Snippet, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	dropped := false
	out := slice.Prealloc[resource.Snippet](len(snippets))
	for _, s := range snippets {
		if n, ok := t.surviving[s.UUID]; ok && n <= 0 {
			dropped = true
			continue
		}
		out = append(out, s)
	}
	return out, dropped
}

// persistValidatedSnippets validates the snippets in validate and persists the persist list on
// the snapshot manager; the two differ for deletions, which are persisted only after the
// deployment succeeds.
func persistValidatedSnippets(
	ctx context.Context,
	manager SnapshotManager,
	validate, persist []resource.Snippet,
	plugctx *plugin.Context,
) error {
	if manager == nil {
		return nil
	}
	loader := schema.NewPluginLoader(plugctx)
	for _, snippet := range validate {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := deploy.ValidateSnippet(ctx, snippet, loader); err != nil {
			return err
		}
	}
	return manager.SetSnippets(persist)
}

func installPlugins(
	ctx context.Context,
	proj *workspace.Project, pwd, main string, target *deploy.Target, opts *deploymentOptions,
	plugctx *plugin.Context, returnInstallErrors bool, manager *installManager,
) (PluginSet, map[tokens.Package]workspace.PackageDescriptor, error) {
	// Before launching the source, ensure that we have all of the plugins that we need in order to proceed.
	//
	// There are two places that we need to look for plugins:
	//   1. The language host, which reports to us the set of plugins that the program that's about to execute
	//      needs in order to create new resources. This is purely advisory by the language host and not all
	//      languages implement this (notably Python).
	//   2. The snapshot. The snapshot contains plugins in two locations: first, in the manifest, all plugins
	//      that were loaded are recorded. Second, all first class providers record the version of the plugin
	//      to which they are bound.
	//
	// In order to get a complete view of the set of plugins that we need for an update or query, we must
	// consult both sources and merge their results into a list of plugins.
	runtime := proj.Runtime.Name()
	programInfo := plugin.NewProgramInfo(
		/* rootDirectory */ plugctx.Root,
		/* programDirectory */ pwd,
		/* entryPoint */ main,
		/* options */ proj.Runtime.Options(),
	)
	languagePackages, err := gatherPackagesFromProgram(plugctx, runtime, programInfo)
	if err != nil {
		return nil, nil, err
	}
	snapshotPackages, err := gatherPackagesFromSnapshot(plugctx, target)
	if err != nil {
		return nil, nil, err
	}

	allPackages := languagePackages.Union(snapshotPackages)
	allPlugins := allPackages.ToPluginSet().Deduplicate()

	var waitNeeded bool
	if manager == nil {
		manager = newInstallManager(returnInstallErrors)
		waitNeeded = true
	}

	// If there are any plugins that are not available, we can attempt to install them here.
	//
	// Note that this is purely a best-effort thing. If we can't install missing plugins, just proceed; we'll fail later
	// with an error message indicating exactly what plugins are missing. If `returnInstallErrors` is set, then return
	// the error.
	//
	// When SkipPluginPreInstall is set we skip this up-front install attempt — the provider registry will install
	// plugins lazily when they are actually requested.
	if opts == nil || !opts.SkipPluginPreInstall {
		if err := ensurePluginsAreInstalled(ctx, opts, plugctx.Diag, allPlugins, plugctx.ProjectPlugins(),
			false /*reinstall*/, false /*explicitInstall*/, manager); err != nil {
			if returnInstallErrors {
				return nil, nil, err
			}
			logging.V(7).Infof("newUpdateSource(): failed to install missing plugins: %v", err)
		}
	}

	if waitNeeded {
		contract.IgnoreError(manager.Wait())
	}

	// Collect the version information for default providers.
	defaultProviderVersions, err := computeDefaultProviderPackages(languagePackages, allPackages)
	if err != nil {
		return nil, nil, err
	}

	return allPlugins, defaultProviderVersions, nil
}

// installPluginFunc is the function used to install plugins.
// It is a variable so tests can replace it with a stub.
var installPluginFunc = pkgWorkspace.InstallPlugin

// loadPolicyAnalyzer attempts to load a policy analyzer plugin. If the plugin is missing, it attempts
// to automatically install it and retry, similar to how resource provider plugins are auto-installed
// in loadProvider (pkg/resource/deploy/providers/registry.go).
func loadPolicyAnalyzer(
	ctx context.Context, plugctx *plugin.Context,
	name tokens.QName, path string, opts *plugin.PolicyAnalyzerOptions,
) (plugin.Analyzer, error) {
	analyzer, err := plugctx.Host.PolicyAnalyzer(plugctx, name, path, opts)
	if err == nil {
		return analyzer, nil
	}

	me, ok := errors.AsType[*workspace.MissingError](err)
	if !ok {
		return nil, err
	}

	if env.DisableAutomaticPluginAcquisition.Value() {
		return nil, policyAnalyzerMissingError(name, me)
	}

	log := func(sev diag.Severity, msg string) {
		plugctx.Host.Log(sev, "", msg, 0)
	}

	_, installErr := installPluginFunc(ctx, me.Spec(), log, schema.NewLoaderServerFromContext, plugctx.CloudCredentialEnv)
	if installErr != nil {
		return nil, fmt.Errorf("failed to automatically install analyzer plugin %q: %w: %w",
			string(name), installErr, me)
	}

	analyzer, err = plugctx.Host.PolicyAnalyzer(plugctx, name, path, opts)
	if err != nil {
		if retryMe, ok := errors.AsType[*workspace.MissingError](err); ok {
			return nil, policyAnalyzerMissingError(name, retryMe)
		}
		return nil, err
	}
	return analyzer, nil
}

func policyAnalyzerMissingError(name tokens.QName, me *workspace.MissingError) error {
	return fmt.Errorf("could not start policy pack %q because the built-in analyzer "+
		"plugin that runs policy plugins is missing. This might occur when the plugin "+
		"directory is not on your $PATH, when the installed version of the Pulumi SDK "+
		"does not support resource policies, or when the required analyzer plugin "+
		"has not been installed: %w", string(name), me)
}

// loadPolicyPlugins loads all required policy plugins and packages as well as any
// local policy packs. It returns fully populated metadata about those policy plugins.
func loadPolicyPlugins(plugctx *plugin.Context,
	deployOpts *deploymentOptions, analyzerOpts *plugin.PolicyAnalyzerOptions,
) error {
	var allValidationErrors []string
	appendValidationErrors := func(policyPackName, policyPackVersion string, validationErrors []string) {
		for _, validationError := range validationErrors {
			allValidationErrors = append(allValidationErrors,
				fmt.Sprintf("validating policy config: %s %s  %s",
					policyPackName, policyPackVersion, validationError))
		}
	}

	type loadedAnalyzer struct {
		analyzer plugin.Analyzer
		name     string
		version  string
		local    bool
	}
	var (
		wg               sync.WaitGroup
		analyzersMu      sync.Mutex
		loadedAnalyzers  []loadedAnalyzer
		policyExceptions = map[plugin.Analyzer]resourceanalyzer.PolicyExceptions{}
	)
	addAnalyzer := func(a plugin.Analyzer, info plugin.AnalyzerInfo, version string, local bool) {
		analyzersMu.Lock()
		loadedAnalyzers = append(loadedAnalyzers, loadedAnalyzer{
			analyzer: a,
			name:     info.Name,
			version:  version,
			local:    local,
		})
		analyzersMu.Unlock()
	}
	errs := make(chan error, len(deployOpts.RequiredPolicies)+len(deployOpts.LocalPolicyPacks))

	// Load required policy packs (installation already completed above).
	for _, policy := range deployOpts.RequiredPolicies {
		deployOpts.Events.PolicyLoadEvent()

		wg.Add(1)
		go func(policy RequiredPolicy) {
			defer wg.Done()

			// Resolve ESC environments if present.
			resolved, err := policy.ResolveEnvironments(plugctx.Base())
			if err != nil {
				errs <- fmt.Errorf("resolving ESC environments for %q: %w", policy.Name(), err)
				return
			}

			// Create per-policy analyzer options with ESC environment variables.
			policyOpts := *analyzerOpts
			if resolved != nil {
				if len(resolved.EnvironmentVariables) > 0 {
					policyOpts.AdditionalEnv = resolved.EnvironmentVariables
				}
				if len(resolved.Secrets) > 0 {
					logging.AddGlobalSecretFilter(resolved.Secrets, "[secret]")
				}
			}

			policyPath, err := policy.LocalPath()
			if err != nil {
				errs <- err
				return
			}

			analyzer, err := loadPolicyAnalyzer(
				plugctx.Base(), plugctx, tokens.QName(policy.Name()), policyPath, &policyOpts)
			if err != nil {
				errs <- err
				return
			}

			analyzerInfo, err := analyzer.GetAnalyzerInfo(plugctx.Request())
			if err != nil {
				errs <- err
				return
			}

			// Prefer the analyzer's own version, falling back to the version the service recorded for the pack.
			policyPackVersion := analyzerInfo.Version
			if policyPackVersion == "" {
				policyPackVersion = policy.Version()
			}

			// Invalid exceptions from the service are skipped, so the violations they match still fail the run.
			exceptions, parseErrs := resourceanalyzer.ParsePolicyExceptions(policy.Exceptions())
			for _, err := range parseErrs {
				plugctx.Diag.Warningf(diag.Message("", "policy pack %q: %v; ignoring it"), analyzerInfo.Name, err)
			}
			analyzersMu.Lock()
			policyExceptions[analyzer] = exceptions
			analyzersMu.Unlock()

			// Merge ESC policyConfig under API config (API config wins on conflict).
			var escConfig map[string]*json.RawMessage
			if resolved != nil {
				escConfig = resolved.Config
			}
			mergedConfig := mergePolicyConfig(policy.Config(), escConfig, policy.Name())

			// Parse the config, reconcile & validate it, and pass it to the policy pack.
			if !analyzerInfo.SupportsConfig {
				if len(mergedConfig) > 0 {
					logging.V(7).Infof("policy pack %q does not support config; skipping configure", analyzerInfo.Name)
				}
				addAnalyzer(analyzer, analyzerInfo, policyPackVersion, false)
				return
			}
			configFromAPI, err := resourceanalyzer.ParsePolicyPackConfigFromAPI(mergedConfig)
			if err != nil {
				errs <- err
				return
			}
			config, validationErrors, err := resourceanalyzer.ReconcilePolicyPackConfig(
				analyzerInfo.Policies, analyzerInfo.InitialConfig, configFromAPI)
			if err != nil {
				errs <- fmt.Errorf("reconciling config for %q: %w", analyzerInfo.Name, err)
				return
			}
			appendValidationErrors(analyzerInfo.Name, analyzerInfo.Version, validationErrors)
			if err = analyzer.Configure(plugctx.Request(), config); err != nil {
				errs <- fmt.Errorf("configuring policy pack %q: %w", analyzerInfo.Name, err)
				return
			}
			addAnalyzer(analyzer, analyzerInfo, policyPackVersion, false)
		}(policy)
	}

	// Load local policy packs.
	for i, pack := range deployOpts.LocalPolicyPacks {
		wg.Add(1)
		go func(i int, pack LocalPolicyPack) {
			defer wg.Done()
			deployOpts.Events.PolicyLoadEvent()
			abs, err := filepath.Abs(pack.Path)
			if err != nil {
				errs <- err
				return
			}

			// Load config, ESC environment references and exceptions from the config file.
			var configFromFile map[string]plugin.AnalyzerPolicyConfig
			var environments []string
			var exceptions resourceanalyzer.PolicyExceptions
			if pack.Config != "" {
				file, loadErr := resourceanalyzer.LoadPolicyPackConfigFile(pack.Config)
				if loadErr != nil {
					errs <- loadErr
					return
				}
				configFromFile, environments, exceptions = file.Config, file.Environments, file.Exceptions
			}

			// Resolve ESC environments if present.
			policyOpts := *analyzerOpts
			var resolved *ResolvedPolicyEnvironment
			if len(environments) > 0 {
				resolver := deployOpts.PolicyEnvResolver
				if resolver == nil {
					errs <- fmt.Errorf(
						"policy pack at %q specifies ESC environments but the current backend does not support them",
						pack.Path)
					return
				}
				var resolveErr error
				resolved, resolveErr = resolver.ResolveEnvironments(plugctx.Base(), environments)
				if resolveErr != nil {
					errs <- fmt.Errorf("resolving ESC environments for policy pack at %q: %w", pack.Path, resolveErr)
					return
				}
				if resolved != nil {
					if len(resolved.EnvironmentVariables) > 0 {
						policyOpts.AdditionalEnv = resolved.EnvironmentVariables
					}
					if len(resolved.Secrets) > 0 {
						logging.AddGlobalSecretFilter(resolved.Secrets, "[secret]")
					}
				}
			}

			analyzer, err := loadPolicyAnalyzer(plugctx.Base(), plugctx, tokens.QName(abs), pack.Path, &policyOpts)
			if err != nil {
				errs <- err
				return
			} else if analyzer == nil {
				errs <- fmt.Errorf("policy analyzer could not be loaded from path %q", pack.Path)
				return
			}

			// Update the Policy Pack names now that we have loaded the plugins and can access the name.
			analyzerInfo, err := analyzer.GetAnalyzerInfo(plugctx.Request())
			if err != nil {
				errs <- err
				return
			}

			// Read and store the name and version since it won't have been supplied by anyone else yet.
			deployOpts.LocalPolicyPacks[i].Name = analyzerInfo.Name
			deployOpts.LocalPolicyPacks[i].Version = analyzerInfo.Version

			for _, w := range exceptions.UnknownPolicyWarnings(analyzerInfo.Name, analyzerInfo.Policies) {
				plugctx.Diag.Warningf(diag.Message("", "%s"), w)
			}
			analyzersMu.Lock()
			policyExceptions[analyzer] = exceptions
			analyzersMu.Unlock()

			// Load config, reconcile & validate it, and pass it to the policy pack. Exceptions apply to every
			// pack, but other config needs the pack's support.
			if !analyzerInfo.SupportsConfig {
				if len(configFromFile) > 0 {
					errs <- fmt.Errorf("policy pack %q at %q does not support config", analyzerInfo.Name, pack.Path)
					return
				}
				addAnalyzer(analyzer, analyzerInfo, analyzerInfo.Version, true)
				return
			}

			// Merge ESC policyConfig as initialConfig; file config wins on conflict
			// (same precedence as cloud path where API config wins over ESC).
			initialConfig := analyzerInfo.InitialConfig
			if resolved != nil && len(resolved.Config) > 0 {
				escParsed, parseErr := resourceanalyzer.ParsePolicyPackConfigFromAPI(resolved.Config)
				if parseErr != nil {
					errs <- fmt.Errorf("parsing ESC config for policy pack at %q: %w", pack.Path, parseErr)
					return
				}
				// Layer: defaults < initialConfig < ESC config < file config.
				// ReconcilePolicyPackConfig applies initialConfig first, then config.
				// We merge ESC into initialConfig so file config can override it.
				initialConfig = mergeAnalyzerConfig(initialConfig, escParsed)
			}

			config, validationErrors, err := resourceanalyzer.ReconcilePolicyPackConfig(
				analyzerInfo.Policies, initialConfig, configFromFile)
			if err != nil {
				errs <- fmt.Errorf("reconciling policy config for %q at %q: %w", analyzerInfo.Name, pack.Path, err)
				return
			}
			appendValidationErrors(analyzerInfo.Name, analyzerInfo.Version, validationErrors)
			if err = analyzer.Configure(plugctx.Request(), config); err != nil {
				errs <- fmt.Errorf("configuring policy pack %q at %q: %w", analyzerInfo.Name, pack.Path, err)
				return
			}
			addAnalyzer(analyzer, analyzerInfo, analyzerInfo.Version, true)
		}(i, pack)
	}

	wg.Wait()
	if len(errs) > 0 {
		// If we have any errors return the first one.  Even
		// if we have more than one error, we only return the
		// first to not overwhelm the user.
		return <-errs
	}

	// Report any policy config validation errors and return an error.
	if len(allValidationErrors) > 0 {
		sort.Strings(allValidationErrors)
		for _, validationError := range allValidationErrors {
			plugctx.Diag.Errorf(diag.Message("", validationError))
		}
		return errors.New("validating policy config")
	}

	// A local pack shadows a required pack with the same name and version, so run only the local copy.
	type packKey struct {
		name    string
		version string
	}
	localPacks := map[packKey]struct{}{}
	for _, a := range loadedAnalyzers {
		if a.local && a.version != "" {
			localPacks[packKey{a.name, a.version}] = struct{}{}
		}
	}
	deployOpts.LoadedAnalyzers = make([]plugin.Analyzer, 0, len(loadedAnalyzers))
	deployOpts.PolicyExceptions = make(map[plugin.Analyzer]resourceanalyzer.PolicyExceptions, len(policyExceptions))
	for _, a := range loadedAnalyzers {
		if !a.local && a.version != "" {
			if _, shadowed := localPacks[packKey{a.name, a.version}]; shadowed {
				continue
			}
		}
		deployOpts.LoadedAnalyzers = append(deployOpts.LoadedAnalyzers, a.analyzer)
		if exceptions, ok := policyExceptions[a.analyzer]; ok {
			deployOpts.PolicyExceptions[a.analyzer] = exceptions
		}
	}
	return nil
}

func newUpdateSource(ctx context.Context,
	client deploy.BackendClient, opts *deploymentOptions, proj *workspace.Project, pwd, main, projectRoot string,
	target *deploy.Target, plugctx *plugin.Context, resourceHooks *deploy.ResourceHooks, panicErrs chan<- error,
) (deploy.Source, error) {
	//
	// Step 1: Install policy packs and plugins.
	//

	manager := newInstallManager(false /*returnPluginErrors*/)

	ensurePoliciesAreInstalled(ctx, plugctx, opts, opts.RequiredPolicies, manager)

	allPlugins, defaultProviderVersions, err := installPlugins(
		ctx,
		proj,
		pwd,
		main,
		target,
		opts,
		plugctx,
		false, /*returnInstallErrors*/
		manager,
	)
	if err != nil {
		return nil, err
	}

	if err := manager.Wait(); err != nil {
		return nil, err
	}

	//
	// Step 2: Load policy packs and plugins.
	//

	// Decrypt the configuration.
	config, err := target.Config.Decrypt(target.Decrypter)
	if err != nil {
		return nil, err
	}
	analyzerOpts := &plugin.PolicyAnalyzerOptions{
		Organization:     target.Organization.String(),
		Project:          proj.Name.String(),
		Stack:            target.Name.String(),
		Config:           config,
		ConfigSecretKeys: target.Config.SecureKeys(),
		DryRun:           opts.DryRun,
		Tags:             target.Tags,
	}
	if err := loadPolicyPlugins(plugctx, opts, analyzerOpts); err != nil {
		return nil, err
	}

	// Once we've installed all of the plugins we need, make sure that all analyzers and language plugins are
	// loaded up and ready to go. Provider plugins are loaded lazily by the provider registry and thus don't
	// need to be loaded here.
	const kinds = plugin.AnalyzerPlugins | plugin.LanguagePlugins
	if err := ensurePluginsAreLoaded(plugctx, allPlugins, kinds); err != nil {
		return nil, err
	}

	// If we are connecting to an existing client, stash the address of the engine in its arguments.
	var args []string
	if proj.Runtime.Name() == clientRuntimeName {
		args = []string{plugctx.Host.ServerAddr()}
	}

	runinfo := &deploy.EvalRunInfo{
		Proj:        proj,
		Pwd:         pwd,
		Program:     main,
		ProjectRoot: projectRoot,
		Args:        args,
		Target:      target,
	}

	evalOpts := deploy.EvalSourceOptions{
		DryRun:                              opts.DryRun,
		Parallel:                            opts.Parallel,
		DisableResourceReferences:           opts.DisableResourceReferences,
		DisableOutputValues:                 opts.DisableOutputValues,
		DisableInvokeOutputValues:           opts.DisableInvokeOutputValues,
		DisableCallOutputValues:             opts.DisableCallOutputValues,
		DisableRegisterResourceOutputValues: opts.DisableRegisterResourceOutputValues,
		AttachDebugger:                      opts.AttachDebugger,
		SupportsStateMigrations:             opts.supportsStateMigrations,
		ShowSecrets:                         opts.ShowSecrets,
	}

	program := deploy.NewProgramSource(plugctx, runinfo, evalOpts, panicErrs)

	var observer *deploy.RegistrationObserver
	// Now create sources for snippets in the snapshot and mux them with the main source.
	if target.Snapshot != nil && len(target.Snapshot.Snippets) > 0 {
		// Create a registration observer so concurrent sources (the program + any snippet sources below) can wait for
		// each other's RegisterResource calls. The resource monitor publishes outputs on the observer; snippet sources
		// consume them when their Snippet.References needs to read another resource's outputs.
		observer = deploy.NewRegistrationObserver()

		// We need a loader for snippets
		loader := schema.NewPluginLoader(plugctx)

		// When the operation targets specific snippets, evaluate only those; everything else is
		// carried forward from old state, so references into it are resolved from that state
		// (matching what an untargeted replay would publish).
		replaySnippets := target.Snapshot.Snippets
		if len(opts.TargetSnippets) > 0 {
			replaySnippets = slice.Prealloc[resource.Snippet](len(target.Snapshot.Snippets))
			for _, snippet := range target.Snapshot.Snippets {
				if slices.Contains(opts.TargetSnippets, snippet.UUID) {
					replaySnippets = append(replaySnippets, snippet)
				}
			}
			for _, r := range target.Snapshot.Resources {
				if r != nil && !r.Delete && !slices.Contains(opts.TargetSnippets, r.SnippetID) {
					observer.Resolve(r.URN, r.ID, resource.FromResourcePropertyMap(r.Outputs))
				}
			}
		}

		snippetSources := make([]func(string) *promise.Promise[struct{}], len(replaySnippets))
		for i, snippet := range replaySnippets {
			snippetSources[i] = deploy.NewSnippetSource(
				ctx, snippet, loader, runinfo.ProjectRoot, runinfo.Pwd, observer)
		}
		program = deploy.NewMuxSource(ctx, observer, program, snippetSources...)
	}

	// If that succeeded, create a new source that will perform interpretation of the compiled program.
	return deploy.NewEvalSource(plugctx, runinfo,
		defaultProviderVersions, resourceHooks, evalOpts, panicErrs, observer, program), nil
}

func update(
	ctx *Context,
	info *deploymentContext,
	opts *deploymentOptions,
) (*deploy.Plan, display.ResourceChanges, error) {
	// Ensure we have a plugin host for the operation. Constructed here (when not test-injected)
	// because the host's diag sinks are the engine's event sinks; newDeployment closes it.
	if err := ensureHost(ctx.Cancel.Base(), opts, info.TracingSpan); err != nil {
		return nil, nil, err
	}

	// Create an appropriate set of event listeners.
	var actions runActions
	if opts.DryRun {
		actions = newPreviewActions(ctx, opts)
	} else {
		actions = newUpdateActions(ctx, info.Update, opts)
	}

	// Initialize our deployment object with the context and options.
	deployment, err := newDeployment(ctx, info, actions, opts)
	if err != nil {
		return nil, nil, err
	}
	defer contract.IgnoreClose(deployment)

	// Execute the deployment.
	plan, changes, err := deployment.run(ctx)

	if !opts.DryRun && opts.snippetDeletions != nil && ctx.SnapshotManager != nil {
		if remaining, dropped := opts.snippetDeletions.remaining(opts.snippetsPrePersist); dropped {
			if serr := ctx.SnapshotManager.SetSnippets(remaining); serr != nil {
				err = errors.Join(err, fmt.Errorf("persist snippet deletions: %w", serr))
			}
		}
	}

	if ctx.FinalizeUpdateFunc != nil {
		ctx.FinalizeUpdateFunc()
	}

	return plan, changes, err
}

// abbreviateFilePath is a helper function that cleans up and shortens a provided file path.
// If the path is long, it will keep the first two and last two directories and then replace the
// middle directories with `...`.
func abbreviateFilePath(path string) string {
	path = filepath.Clean(path)
	if len(path) > 75 {
		// Do some shortening.
		separator := "/"
		dirs := strings.Split(path, separator)

		// If we get no splits, we will try to use the backslashes in support of a Windows path.
		if len(dirs) == 1 {
			separator = `\`
			dirs = strings.Split(path, separator)
		}

		if len(dirs) > 4 {
			back := dirs[len(dirs)-2:]
			dirs = append(dirs[:2], "...")
			dirs = append(dirs, back...)
		}
		path = strings.Join(dirs, separator)
	}
	return path
}

// updateActions pretty-prints the plan application process as it goes.
type updateActions struct {
	Context *Context
	Steps   int32
	Ops     map[display.StepOp]int
	Seen    map[resource.URN]deploy.Step
	MapLock sync.Mutex
	Update  UpdateInfo
	Opts    *deploymentOptions

	maybeCorrupt bool
}

func newUpdateActions(context *Context, u UpdateInfo, opts *deploymentOptions) *updateActions {
	return &updateActions{
		Context: context,
		Ops:     make(map[display.StepOp]int),
		Seen:    make(map[resource.URN]deploy.Step),
		Update:  u,
		Opts:    opts,
	}
}

func (acts *updateActions) OnSnapshotWrite(step *deploy.Snapshot) error {
	return acts.Context.SnapshotManager.Write(step)
}

func (acts *updateActions) OnRebuiltBaseState() error {
	return acts.Context.SnapshotManager.RebuiltBaseState()
}

func (acts *updateActions) OnStateMigration(transaction *deploy.StateMigrationTransaction) error {
	manager := acts.Context.SnapshotManager
	if manager == nil || !manager.SupportsStateMigrations() {
		return deploy.ErrStateMigrationsUnsupported
	}
	if err := manager.StateMigration(transaction); err != nil {
		return err
	}
	// TODO[https://github.com/pulumi/pulumi/issues/24714]: Replace with display event
	acts.Opts.Diag.Infof(diag.Message(transaction.RootURN,
		"State migration applied (state entries: %d before, %d after)."),
		len(transaction.PriorSubtree), len(transaction.ResultSubtree))
	return nil
}

func (acts *updateActions) OnResourceStepPre(step deploy.Step) (any, error) {
	// Ensure we've marked this step as observed.
	acts.MapLock.Lock()
	acts.Seen[step.URN()] = step
	acts.MapLock.Unlock()
	acts.Opts.Events.resourcePreEvent(step,
		false, /*planning*/
		acts.Opts.Debug,
		isInternalStep(step),
		acts.Opts.ShowSecrets,
	)

	// Inform the snapshot service that we are about to perform a step.
	return acts.Context.SnapshotManager.BeginMutation(step)
}

func (acts *updateActions) OnResourceStepPost(
	ctx any, step deploy.Step,
	status resource.Status, err error,
) error {
	acts.MapLock.Lock()
	assertSeen(acts.Seen, step)
	acts.MapLock.Unlock()

	// If we've already been terminated, exit without writing the checkpoint. We explicitly want to leave the
	// checkpoint in an inconsistent state in this event.
	if acts.Context.Cancel.TerminateErr() != nil {
		return nil
	}

	isInternalStep := isInternalStep(step)

	// Report the result of the step.
	if err != nil {
		if status == resource.StatusUnknown {
			acts.maybeCorrupt = true
		}

		errorURN := resource.URN("")
		if !isInternalStep {
			errorURN = step.URN()
		}

		// Issue a diagnostic for true bonafide errors. Await failures get none: the resource's
		// status and the summary already report it as awaiting.
		_, awaited := errors.AsType[*plugin.AwaitError](err)
		if !awaited {
			diagnostic := diag.GetResourceOperationFailedError(errorURN)
			if !isInternalStep {
				diagnostic.SourceContext = deploy.RenderedStepSourceContext(step)
			}
			acts.Opts.Diag.Errorf(diagnostic, err)
		}
		steps := atomic.LoadInt32(&acts.Steps)
		acts.Opts.Events.resourceOperationFailedEvent(step, status, steps, awaited, acts.Opts.Debug, acts.Opts.ShowSecrets)
	} else {
		if t := acts.Opts.snippetDeletions; t != nil {
			t.recordStep(step)
		}

		op, record := step.Op(), step.Logical()
		if acts.Opts.isRefresh && op == deploy.OpRefresh {
			// Refreshes are handled specially.
			switch s := step.(type) {
			case *deploy.RefreshStep:
				op, record = s.ResultOp(), true
			case *deploy.ViewStep:
				op, record = s.ResultOp(), true
			default:
				contract.Failf("step should implement ResultOp() for refreshes")
			}
		}

		if step.Op() == deploy.OpRead {
			record = shouldRecordReadStep(step)
		}

		if record && !isInternalStep {
			// Increment the counters.
			acts.MapLock.Lock()
			atomic.AddInt32(&acts.Steps, 1)
			acts.Ops[op]++
			acts.MapLock.Unlock()
		}

		// Also show outputs here for custom resources, since there might be some from the initial registration. We do
		// not show outputs for component resources at this point: any that exist must be from a previous execution of
		// the Pulumi program, as component resources only report outputs via calls to RegisterResourceOutputs.
		// Deletions emit the resourceOutputEvent so the display knows when to stop the time elapsed counter.
		// Additionally, emit the event for views with outputs.
		if res := step.Res(); res != nil && (res.Custom ||
			acts.Opts.Refresh && step.Op() == deploy.OpRefresh ||
			step.Op() == deploy.OpDelete ||
			res.ViewOf != "") {
			acts.Opts.Events.resourceOutputsEvent(
				op,
				step,
				false, /*planning*/
				acts.Opts.Debug,
				isInternalStep,
				acts.Opts.ShowSecrets,
			)
		}
	}

	// See pulumi/pulumi#2011 for details. Terraform always returns the existing state with the diff applied to it in
	// the event of an update failure. It's appropriate that we save this new state in the output of the resource, but
	// it is not appropriate to save the inputs, because the resource that exists was not created or updated
	// successfully with those inputs.
	//
	// If we were doing an update and got a `StatusPartialFailure`, the resource that ultimately gets persisted in the
	// snapshot should be old inputs and new outputs. We accomplish that here by clobbering the new resource's inputs
	// with the old inputs.
	//
	// This is a little kludgy given that these resources are global state. However, given the way that we have
	// implemented the snapshot manager and engine today, it's the easiest way to accomplish what we are trying to do.
	if status == resource.StatusPartialFailure && step.Op() == deploy.OpUpdate {
		logging.V(7).Infof(
			"OnResourceStepPost(%s): Step is partially-failed update, saving old inputs instead of new inputs",
			step.URN())
		new := step.New()
		old := step.Old()
		contract.Assertf(new != nil, "new state should not be nil for partially-failed update")
		contract.Assertf(old != nil, "old state should not be nil for partially-failed update")
		new.Inputs = make(resource.PropertyMap)
		maps.Copy(new.Inputs, old.Inputs)
	}

	// A custom resource without an ID can't be addressed later. Skip End() so its pending create
	// operation stays open for `pulumi refresh` to resolve.
	if status == resource.StatusPartialFailure && step.New() != nil &&
		step.New().Custom && step.New().ID == "" {
		return nil
	}

	// Write out the current snapshot. Note that even if a failure has occurred, we should still have a
	// safe checkpoint.  Note that any error that occurs when writing the checkpoint trumps the error
	// reported above.
	return ctx.(SnapshotMutation).End(step, err == nil ||
		status == resource.StatusPartialFailure)
}

func (acts *updateActions) OnResourceOutputs(step deploy.Step) error {
	acts.MapLock.Lock()
	assertSeen(acts.Seen, step)
	acts.MapLock.Unlock()

	acts.Opts.Events.resourceOutputsEvent(
		step.Op(),
		step,
		false, /*planning*/
		acts.Opts.Debug,
		isInternalStep(step),
		acts.Opts.ShowSecrets,
	)

	// There's a chance there are new outputs that weren't written out last time.
	// We need to perform another snapshot write to ensure they get written out.
	return acts.Context.SnapshotManager.RegisterResourceOutputs(step)
}

func (acts *updateActions) OnPolicyViolation(
	urn resource.URN, d plugin.AnalyzeDiagnostic, exceptions []apitype.PolicyEventException,
) {
	acts.Opts.Events.policyViolationEvent(urn, d, exceptions)
}

func (acts *updateActions) OnPolicyRemediation(urn resource.URN, t plugin.Remediation,
	before property.Map, after property.Map,
) {
	acts.Opts.Events.policyRemediationEvent(urn, t, before, after)
}

func (acts *updateActions) OnPolicyAnalyzeSummary(s plugin.PolicySummary) {
	acts.Opts.Events.policyAnalyzeSummaryEvent(s)
}

func (acts *updateActions) OnPolicyRemediateSummary(s plugin.PolicySummary) {
	acts.Opts.Events.policyRemediateSummaryEvent(s)
}

func (acts *updateActions) OnPolicyAnalyzeStackSummary(s plugin.PolicySummary) {
	acts.Opts.Events.policyAnalyzeStackSummaryEvent(s)
}

func (acts *updateActions) MaybeCorrupt() bool {
	return acts.maybeCorrupt
}

func (acts *updateActions) Changes() display.ResourceChanges {
	return display.ResourceChanges(acts.Ops)
}

type previewActions struct {
	Context *Context
	Ops     map[display.StepOp]int
	Opts    *deploymentOptions
	Seen    map[resource.URN]deploy.Step
	MapLock sync.Mutex
}

func isInternalStep(step deploy.Step) bool {
	if step.Op() == deploy.OpRemovePendingReplace ||
		step.Op() == deploy.OpExtendParameterize ||
		isDefaultProviderStep(step) {
		return true
	}
	refreshStep, ok := step.(*deploy.RefreshStep)
	return ok && refreshStep.IsInternal()
}

func shouldRecordReadStep(step deploy.Step) bool {
	contract.Assertf(step.Op() == deploy.OpRead, "Only call this on a Read step")

	// If reading a resource didn't result in any change to the resource, we then want to
	// record this as a 'same'.  That way, when things haven't actually changed, but a user
	// app did any 'reads' these don't show up in the resource summary at the end.
	return step.Old() != nil &&
		step.New() != nil &&
		step.Old().Outputs != nil &&
		step.New().Outputs != nil &&
		step.Old().Outputs.Diff(step.New().Outputs) != nil
}

func newPreviewActions(ctx *Context, opts *deploymentOptions) *previewActions {
	return &previewActions{
		Context: ctx,
		Ops:     make(map[display.StepOp]int),
		Opts:    opts,
		Seen:    make(map[resource.URN]deploy.Step),
	}
}

func (acts *previewActions) OnSnapshotWrite(base *deploy.Snapshot) error {
	return nil
}

func (acts *previewActions) OnRebuiltBaseState() error {
	return nil
}

func (acts *previewActions) OnStateMigration(transaction *deploy.StateMigrationTransaction) error {
	// TODO[https://github.com/pulumi/pulumi/issues/24714]: Replace with display event
	acts.Opts.Diag.Infof(diag.Message(transaction.RootURN,
		"State migration planned (state entries: %d before, %d after)."),
		len(transaction.PriorSubtree), len(transaction.ResultSubtree))
	return nil
}

func (acts *previewActions) OnResourceStepPre(step deploy.Step) (any, error) {
	acts.MapLock.Lock()
	acts.Seen[step.URN()] = step
	acts.MapLock.Unlock()

	acts.Opts.Events.resourcePreEvent(
		step, true, /*planning*/
		acts.Opts.Debug,
		isInternalStep(step),
		acts.Opts.ShowSecrets,
	)

	// If a SnapshotManager is wired up (e.g. by the backend for preview/dry-run), mutate it so
	// the in-memory snapshot reflects what would have happened. Nothing is persisted — the
	// backend installs a discarding persister for dry-run — but callers like `pulumi import
	// --preview-only` need the resulting snapshot to drive codegen.
	if acts.Context.SnapshotManager != nil {
		return acts.Context.SnapshotManager.BeginMutation(step)
	}
	return nil, nil
}

func (acts *previewActions) OnResourceStepPost(ctx any,
	step deploy.Step, status resource.Status, err error,
) error {
	acts.MapLock.Lock()
	assertSeen(acts.Seen, step)
	acts.MapLock.Unlock()

	isInternalStep := isInternalStep(step)

	if err != nil {
		// We always want to report a failure. If we intend to elide this step overall, though, we report it as a
		// global message.
		reportedURN := resource.URN("")
		if !isInternalStep {
			reportedURN = step.URN()
		}

		diagnostic := diag.GetPreviewFailedError(reportedURN)
		if !isInternalStep {
			diagnostic.SourceContext = deploy.RenderedStepSourceContext(step)
		}
		acts.Opts.Diag.Errorf(diagnostic, err)
	} else {
		op, record := step.Op(), step.Logical()
		if acts.Opts.isRefresh && op == deploy.OpRefresh {
			// Refreshes are handled specially.
			switch s := step.(type) {
			case *deploy.RefreshStep:
				op, record = s.ResultOp(), true
			case *deploy.ViewStep:
				op, record = s.ResultOp(), true
			default:
				contract.Failf("step should implement ResultOp() for refreshes")
			}
		}

		if step.Op() == deploy.OpRead {
			record = shouldRecordReadStep(step)
		}

		// Track the operation if shown and/or if it is a logically meaningful operation.
		if record && !isInternalStep {
			acts.MapLock.Lock()
			acts.Ops[op]++
			acts.MapLock.Unlock()
		}

		acts.Opts.Events.resourceOutputsEvent(
			op,
			step,
			true, /*planning*/
			acts.Opts.Debug,
			isInternalStep,
			acts.Opts.ShowSecrets,
		)
	}

	// Commit the step to the in-memory snapshot if a SnapshotManager is wired up. See
	// OnResourceStepPre for the rationale.
	if mutation, ok := ctx.(SnapshotMutation); ok && mutation != nil {
		return mutation.End(step, err == nil)
	}
	return nil
}

func (acts *previewActions) OnResourceOutputs(step deploy.Step) error {
	acts.MapLock.Lock()
	assertSeen(acts.Seen, step)
	acts.MapLock.Unlock()

	// Print the resource outputs separately.
	acts.Opts.Events.resourceOutputsEvent(
		step.Op(),
		step,
		true, /*planning*/
		acts.Opts.Debug,
		isInternalStep(step),
		acts.Opts.ShowSecrets,
	)

	return nil
}

func (acts *previewActions) OnPolicyViolation(
	urn resource.URN, d plugin.AnalyzeDiagnostic, exceptions []apitype.PolicyEventException,
) {
	acts.Opts.Events.policyViolationEvent(urn, d, exceptions)
}

func (acts *previewActions) OnPolicyRemediation(urn resource.URN, t plugin.Remediation,
	before property.Map, after property.Map,
) {
	acts.Opts.Events.policyRemediationEvent(urn, t, before, after)
}

func (acts *previewActions) OnPolicyAnalyzeSummary(s plugin.PolicySummary) {
	acts.Opts.Events.policyAnalyzeSummaryEvent(s)
}

func (acts *previewActions) OnPolicyRemediateSummary(s plugin.PolicySummary) {
	acts.Opts.Events.policyRemediateSummaryEvent(s)
}

func (acts *previewActions) OnPolicyAnalyzeStackSummary(s plugin.PolicySummary) {
	acts.Opts.Events.policyAnalyzeStackSummaryEvent(s)
}

func (acts *previewActions) MaybeCorrupt() bool {
	return false
}

func (acts *previewActions) Changes() display.ResourceChanges {
	return display.ResourceChanges(acts.Ops)
}
