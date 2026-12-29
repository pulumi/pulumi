# Known engine and proto divergences

The core specification chapters define the target contract for building a new Pulumi resource provider. This page tracks places where the current `pulumi/pulumi` engine, CLI, or `proto/pulumi/provider.proto` comments diverge from that contract.

Entries are ordered numerically and tagged by layer (`Engine`, `CLI`, `Go adapter`, or `Proto`).

### <a id="kd-01"></a>KD-01 (Engine): Config RPCs ignore `Handshake` capabilities and unknown policy

In `pkg/resource/plugin/provider_plugin.go`, `CheckConfig`, `CheckConfig2`, and `DiffConfig` always send `KeepSecrets: false`, `KeepResources: false`, and `RejectNonUTF8Strings: false`, ignoring `Handshake`. `ConfigureRequest.args` also omits `RejectNonUTF8Strings` (commit `91f148c80c`, PR 25275). In `pkg/resource/deploy/providers/registry.go`, `Registry.Check` always sets `AllowUnknowns: true` even during non-preview updates (commit `78c48204e0`, PR 16302), and `DiffConfig` ignores `req.AllowUnknowns`.

* **Target fix.** Honor `accept_secrets`, `accept_resources`, and `accepts_byte_string` on `CheckConfig2`, `CheckConfig`, and `DiffConfig`, plus `accepts_byte_string` on `Configure`. Reject unexpected unknowns on incoming and returned `inputs` during non-preview config checks, while preserving unknowns during `preview` and speculative `DiffConfig` calls.
* **Rollout note.** `pulumi-go-provider` advertises `AcceptResources: true` while `infer.Config` lacks `ResourceReference`-to-scalar fallback. Roll out `KeepResources: true` on config RPCs after [KD-07](#kd-07) lands and `pulumi-go-provider` adds scalar fallback.
* **Spec.** [wire-values.md](./wire-values.md#secrets), [provider-lifecycle.md](./provider-lifecycle.md#4-checkconfig2-and-checkconfig).

### <a id="kd-02"></a>KD-02 (Engine): `ImportStep.Apply` swallows `ErrorResourceInitFailed` without a warning

During `Import`, `ImportStep.Apply` in `pkg/resource/deploy/step.go` (PR 2893, commit `e1a52693dc`) catches `*plugin.InitError`, persists `s.new.InitErrors`, and succeeds without emitting a warning. `RefreshStep.Apply` emits an unhealthy-resource warning (PR 2633, commit `fac6944781`).

* **Target fix.** Keep `Import` succeeding with `initErrors` persisted when `properties` and `inputs` are present, and emit a warning diagnostic once during adoption.
* **Spec.** [custom-resources.md](./custom-resources.md#5-read).

### <a id="kd-03"></a>KD-03 (Engine): CLI `pulumi import` drops `imp.Properties` filtering and `CheckConfig` outputs

Two regressions affect CLI `pulumi import`:

1. `pkg/resource/deploy/step.go` assigns `s.new.Inputs = inputs` before filtering `imp.Properties` and never clears `s.new.Inputs`, so unselected keys remain in state (PR 19339, commit `961156bb35`).
2. `pkg/resource/deploy/import.go` discards normalized `plugin.CheckResponse.Properties` returned by `Registry.Check` when registering imported providers (PR 16302, commit `78c48204e0`, and PR 21671).

* **Target fix.** Build the filtered `imp.Properties` subset into a fresh map keyed by `(type, id)` in `step.go`. Persist and `Configure` imported providers with `plugin.CheckResponse.Properties` in `import.go`.
* **Spec.** [provider-lifecycle.md](./provider-lifecycle.md#6-configure), [operations.md](./operations.md#5-import).

### <a id="kd-04"></a>KD-04 (Go adapter): `provider_server.go` mishandles `DetailedDiff`, `DiffDeleteReplace`, and `diffs`

`pkg/resource/plugin/provider_server.go` and the matching `sdk/go/common/resource/plugin` server adapter serialize `DetailedDiff` without setting `HasDetailedDiff: true`, so `provider_plugin.go` discards `DetailedDiff`. The adapters also map `DiffDeleteReplace` to `PropertyDiff_DELETE` instead of `DELETE_REPLACE`, and append full property paths instead of top-level names to `diffs`.

* **Target fix.** Fix both Go server adapters so `HasDetailedDiff`, `DELETE_REPLACE`, top-level `diffs`, and independent `ReplaceKeys` signals serialize accurately.
* **Spec.** [README.md](./README.md#testing-and-syncing-examples).

### <a id="kd-05"></a>KD-05 (Engine): `Create` drops `StatusUnknown` on non-partial errors

`pkg/resource/plugin/provider_plugin.go` returns a zero-value `CreateResponse` (`StatusOK`) on `INTERNAL`, `DATA_LOSS`, and `UNKNOWN` gRPC errors, unlike `Read` and `Update` which propagate `StatusUnknown`.

* **Target fix.** Propagate `StatusUnknown` on ordinary non-partial `Create` errors in `provider_plugin.go`, while excluding `ErrorResourceAwaitFailed` from corruption reporting.
* **Spec.** [custom-resources.md](./custom-resources.md#3-create), [custom-resources.md](./custom-resources.md#8-error-and-partial-initialization-semantics).

### <a id="kd-06"></a>KD-06 (Engine): `Registry.Diff` DBR fallback closes live provider without removing it from the registry

When `Registry.Diff` falls back to `(URN, ID)` during delete-before-replace fanout and `DiffConfig` indicates replacement, `pkg/resource/deploy/providers/registry.go` closes the live old provider without removing it from the registry map.

* **Target fix.** Keep the borrowed live old provider usable until its own delete step completes, or evict it from the registry map so dependent deletes reload a fresh instance from prior state.
* **Spec.** [provider-lifecycle.md](./provider-lifecycle.md#5-diffconfig).

### <a id="kd-07"></a>KD-07 (Engine): `Configure` panics on `ResourceReference` values when building deprecated `variables`

`pkg/resource/plugin/provider_plugin.go` filters `ConfigureRequest.args` with `KeepResources: true`, but first builds deprecated `ConfigureRequest.variables` using `removeSecrets`. `removeSecrets` has no `ResourceReference` case and panics.

* **Target fix.** Keep `ConfigureRequest.args` unchanged and project `ResourceReference` to its scalar ID (or component URN) inside `removeSecrets` for deprecated `variables`.
* **Spec.** [wire-values.md](./wire-values.md#secrets), [provider-lifecycle.md](./provider-lifecycle.md#6-configure).

### <a id="kd-08"></a>KD-08 (Engine): `RejectUnknowns: true` ignores unknown IDs inside retained `ResourceReference` values

`pkg/resource/plugin/property_filter.go` returns a `ResourceReference` immediately when `KeepResources: true` without checking `ref.ID.IsComputed()`. A `ResourceReference` with an unknown ID (`""` or an unknown sentinel) therefore passes response validation on non-preview `Check`, `CheckConfig2`, `Create`, `Update`, and `Read`.

* **Target fix.** Reject retained `ResourceReference` values where `ref.ID.IsComputed()` is `true` whenever `RejectUnknowns: true`, while keeping component references (`ref.ID.IsNull() == true`) valid.
* **Spec.** [wire-values.md](./wire-values.md#unknown-values).

### <a id="kd-09"></a>KD-09 (Engine): Engine does not compute missing inline `Asset` or `Archive` hashes on provider responses

`source_eval.go` computes missing hashes on program inputs, but `provider_plugin.go` does not populate missing hashes on provider responses (`Check`, `Create`, `Update`, `Read`) or before eliding contents. If a provider returns an inline `"text"` `Asset` or `"assets"` `Archive` without `"hash"`, the engine persists an empty hash and later elides it into an empty envelope.

* **Target fix.** Compute missing SHA-256 hashes (including nested archive members) on provider-returned inline `"text"` assets and `"assets"` archives before persisting or eliding. Providers remain responsible for supplying `"hash"` on `"path"` and `"uri"` assets and archives.
* **Spec.** [wire-values.md](./wire-values.md#assets-archives-and-content-elision).

### <a id="kd-10"></a>KD-10 (Engine): Preview `CreateResponse.id` is forwarded instead of ignored

During `preview`, `provider_plugin.go` reads `resp.GetId()` and `step.go` assigns `s.new.ID = id`, skipping only the empty-ID check. A non-empty preview ID leaks into downstream registration responses, where expressions can observe a predicted ID that differs from the real ID created during `up`.

* **Target fix.** Ignore `CreateResponse.id` when `preview` is `true` (leaving `.id` unknown while keeping predicted `properties`). New providers must leave `CreateResponse.id` empty during preview.
* **Spec.** [custom-resources.md](./custom-resources.md#3-create).

### <a id="kd-11"></a>KD-11 (Engine): `CheckFailure.property` is not parsed as a property path during diagnostic rendering

`issueCheckFailures` in `pkg/resource/deploy/step_generator.go` indexes `inputs[failure.Property]` as a top-level map key instead of parsing a property path. Nested paths such as `settings.port` or `rules[0].cidr` fail to resolve the offending input value when formatting the diagnostic.

* **Target fix.** Parse and resolve `CheckFailure.property` as a property path first, inherit secrecy from any secret ancestor (rendering `[secret]`), and fall back to literal-key or reason-only rendering on unparseable legacy labels.
* **Spec.** [custom-resources.md](./custom-resources.md#1-check).

### <a id="kd-12"></a>KD-12 (Engine): Hash-only `Archive` restoration fails on `Read` and `Update` responses

When a provider returns an elided (hash-only) `Archive` envelope on `Read` or `Update`, `sdk/go/propertyrpc/unmarshal.go` calls `archive.Deserialize`, which builds a non-nil empty `Assets` map. `restoreElidedAssetContents` in `pkg/resource/plugin/provider_plugin.go` checks `v.Assets == nil`, so hash-only `Archive` values are never restored even when `"hash"` matches.

* **Target fix.** Fix `archive.Deserialize` for hash-only envelopes and update `restoreElidedAssetContents` to check `Archive.HasContents` semantics so both hash-only and legacy empty-map echoes restore cleanly without breaking genuinely empty archives.
* **Spec.** [wire-values.md](./wire-values.md#assets-archives-and-content-elision), [custom-resources.md](./custom-resources.md#4-update).

### <a id="kd-13"></a>KD-13 (Engine): `CheckRequest.old_outputs` sends an empty `Struct` instead of omitting the field on create and replace

`proto/pulumi/provider.proto` specifies that `CheckRequest.old_outputs` is populated only when prior resource state exists. Because `plugin.CheckRequest.OldOutputs` is a non-nullable `property.Map`, `provider_plugin.go` sends an empty `Struct` instead of omitting `old_outputs` on create, replace, and CLI import.

* **Target fix.** Omit `old_outputs` on create, replace, and CLI import while keeping `olds` as an empty `Struct` for legacy providers.
* **Spec.** [custom-resources.md](./custom-resources.md#1-check).

### <a id="kd-14"></a>KD-14 (Proto): `Handshake` and `ConfigureResponse` capability requirements in `provider.proto`

Comments in `proto/pulumi/provider.proto` state unconditionally that `Handshake` providers must return `true` for `acceptSecrets` and `acceptResources`, and that `ConfigureResponse` flags must echo `ProviderHandshakeResponse`. In practice, `provider_plugin.go` accepts `false` in `Handshake` and ignores `ConfigureResponse` capability flags once `Handshake` succeeds. Separately, `provider_server.go` hardcodes `acceptOutputs: true` and omits `supports_autonaming_configuration` in `ConfigureResponse`.

* **Target fix.** Update `proto/pulumi/provider.proto` so `Handshake` is authoritative on modern engines and matching `ConfigureResponse` flags is required only when targeting pre-`Handshake` engines. Fix `provider_server.go` to match.
* **Spec.** [provider-lifecycle.md](./provider-lifecycle.md#2-handshake-and-capability-negotiation), [legacy-compatibility.md](./legacy-compatibility.md#1-pre-handshake-capability-negotiation).

### <a id="kd-15"></a>KD-15 (Proto): `DiffResponse` invariant wording in `provider.proto` and inconsistent `DIFF_NONE` handling

`proto/pulumi/provider.proto` states the four `DiffResponse` invariants without scoping them to `hasDetailedDiff: true`, names a nonexistent `diff` field instead of `diffs`, and omits property path validation in invariant 4. Meanwhile, `provider_plugin.go` remains tolerant for compatibility (issue 17610), and `pulumi-terraform-bridge` (PR 3742) emits output-only `tagsAll` diffs without matching `detailedDiff` entries to work around engine display issue 26087.

* **Target fix.** Keep all four invariants for new providers, treat the `tagsAll` bridge workaround as existing-provider noncompliance (issue 26087), ignore replacement markers on `DIFF_NONE` consistently across ordinary planning and delete-before-replace probes, and tighten `provider.proto`.
* **Spec.** [custom-resources.md](./custom-resources.md#2-diff).

### <a id="kd-16"></a>KD-16 (Proto): Conflicting `provider.proto` comments on `Create` atomicity and `ErrorResourceInitFailed`

`proto/pulumi/provider.proto` states that a failed `Create` may return `ErrorResourceInitFailed`, and in the next sentence states that any errored `Create` must not have created the resource. Separately, an empty-ID `ErrorResourceInitFailed` over gRPC fails cleanly with zero pending operations, whereas an in-process provider test path leaves a pending create.

* **Target fix.** Update `proto/pulumi/provider.proto` to match [custom-resources.md](./custom-resources.md#3-create): a pre-creation failure returns a normal error with nothing created, and a post-creation failure returns `ErrorResourceInitFailed` with a non-empty `id` persisted for recovery.
* **Spec.** [custom-resources.md](./custom-resources.md#3-create).

### <a id="kd-17"></a>KD-17 (Engine): `CheckConfig` and `CheckConfig2` secret re-annotation strips provider-added whole-object secret markers

When user config supplies a plain object and `CheckConfig` or `CheckConfig2` returns that object wrapped in a `Secret` envelope, `annotateSecrets` in `pkg/resource/plugin/provider_plugin.go` rebuilds the map from its plain input children and drops the outer provider-added `Secret` marker. Scalars, newly added objects, and already-secret objects retain theirs.

* **Target fix.** Update `annotateSecrets` to union provider-returned secret markers with input secret annotations so explicit provider markers are never stripped.
* **Spec.** [wire-values.md](./wire-values.md#secrets), [legacy-compatibility.md](./legacy-compatibility.md#6-secret-re-annotation-when-accept_secrets-is-false).

### <a id="kd-18"></a>KD-18 (Engine): Failed `OnError` recovery `Update` after partial `Create` loses created resource `id`

When `Create` returns `ErrorResourceInitFailed` with a non-empty `id` and an `OnError` hook retries via `Update`, two paths lose the ID in `CreateStep.Apply` (`pkg/resource/deploy/step.go`):

1. If the recovery `Update` fails with an ordinary gRPC error and retries stop, `CreateStep.Apply` returns early before copying the captured partial `id` and outputs onto `s.new`, leaving neither a managed resource nor a pending operation.
2. If retries hit the 100-failure cap, `CreateStep.Apply` leaves a pending `creating` operation with an empty ID even when earlier attempts returned a valid `id`.

* **Target fix.** Once a partial `Create` returns a non-empty `id`, fail the step on terminal recovery failure or retry-cap exhaustion while checkpointing the last usable managed partial state (`id` and `initErrors`), or a pending operation carrying `id` if the retry failed ambiguously.
* **Spec.** [custom-resources.md](./custom-resources.md#3-create), [operations.md](./operations.md#2-up).

### <a id="kd-19"></a>KD-19 (Engine): `Registry.Check` publishes candidate provider before validating returned `"version"`

`Registry.Check` inserts the unconfigured candidate provider into the registry map before validating `"version"` in returned `inputs`. Validation failure leaks the candidate entry, and a non-string `"version"` panics.

* **Target fix.** Validate returned `"version"` before inserting the candidate provider. Reject non-string values, altered versions, and unsolicited `"version"` additions, and close and evict every rejected candidate.
* **Spec.** [provider-lifecycle.md](./provider-lifecycle.md#4-checkconfig2-and-checkconfig).

### <a id="kd-20"></a>KD-20 (Engine): Successful `OnError`-retried `Update` leaves stale `InitErrors` in state

When `Update` returns `ErrorResourceInitFailed` and an `OnError` hook retries in the same step and succeeds, `UpdateStep.Apply` in `pkg/resource/deploy/step.go` clears its local error without clearing `InitErrors` on the persisted resource. The next unchanged `pulumi up` then schedules an unnecessary `Update`.

* **Target fix.** Clear superseded `InitErrors` when a retried `Update` succeeds in `UpdateStep.Apply`, keeping prior attempt errors in hook and diagnostic logs.
* **Spec.** [custom-resources.md](./custom-resources.md#4-update), [operations.md](./operations.md#2-up).

### <a id="kd-21"></a>KD-21 (Engine): `pulumi up --run-program` without `--refresh` suppresses `refresh_before_update`

Passing `--run-program` without `--refresh` skips the checkpoint refresh pre-pass for resources flagged `refresh_before_update` while leaving inline program-driven refresh off, so provider-requested refreshes never run.

* **Target fix.** Run `refresh_before_update` for flagged resources even when `--run-program` is passed without `--refresh`, either inline during registration or in a pre-pass.
* **Spec.** [operations.md](./operations.md#4-refresh).

### <a id="kd-22"></a>KD-22 (Engine): `replaceOnChanges: ["*"]` skips replacement on pathless `DIFF_SOME`

`pkg/resource/deploy/step_generator.go` evaluates `replaceOnChanges` only against reported `diffs` keys, `detailedDiff` paths, and `#initerror`. A `DIFF_SOME` response with empty `diffs` and empty `detailedDiff` therefore falls back to an in-place `Update` even when `replaceOnChanges: ["*"]` is set.

* **Target fix.** Promote any `DIFF_SOME` to a replacement when `replaceOnChanges` includes `"*"`, even if `diffs` and `detailedDiff` are empty.
* **Spec.** [custom-resources.md](./custom-resources.md#2-diff), [operations.md](./operations.md#2-up).

### <a id="kd-23"></a>KD-23 (Engine): Delete-before-replace dependent ordering does not wait for unrelated in-flight steps

Delete-before-replace deletes unvisited transitive dependents in reverse dependency order within the scheduled delete chain, but does not wait globally for unrelated in-flight updates or pending deletes on already-processed dependents.

* **Target fix.** Track a global dependency-availability invariant as an engine scheduling improvement. The operations chapter scopes the current guarantee to the scheduled delete chain.
* **Spec.** [operations.md](./operations.md#3-replacement).

### <a id="kd-24"></a>KD-24 (Engine): Deterministic autonaming forces `deleteBeforeReplace` before checking explicit user `false` or provider support

`pkg/resource/deploy/step_generator.go` overwrites `goal.DeleteBeforeReplace = &dbr` whenever a deterministic autonaming strategy (`verbatim`, `disabled`, or a non-random `pattern`) sets `dbr = true`. It does this before checking an explicit user `deleteBeforeReplace: false` option or provider support for autonaming configuration.

* **Target fix.** Gate the deterministic autonaming `deleteBeforeReplace` default on `supports_autonaming_configuration: true` and apply it only when `goal.DeleteBeforeReplace` is unset.
* **Spec.** [custom-resources.md](./custom-resources.md#autonaming-checkrequestautonaming), [operations.md](./operations.md#8-resource-options-affecting-provider-rpcs).

### <a id="kd-25"></a>KD-25 (CLI): `pulumi do resource list --count` decrements `ListRequest.limit` across continuation pages

`pkg/cmd/pulumi/do/do_resource.go` subtracts items already received from `limit` before fetching the next continuation page. Providers that bind continuation cursors to initial request parameters (such as the Terraform Plugin Framework bridge) reject the changed `limit` with `INVALID_ARGUMENT` on page two.

* **Target fix.** Repeat the original `(token, query, limit)` unchanged across continuation pages in `pulumi do resource list`, tracking remaining count locally and passing a smaller positive `page_size` if desired.
* **Spec.** [custom-resources.md](./custom-resources.md#7-list).

### <a id="kd-26"></a>KD-26 (Engine): `List` client omits `KeepUnknowns: true` on `ListRequest.query`

`pkg/resource/plugin/provider_plugin.go` filters `ListRequest.query` with `KeepUnknowns: false` and `RejectUnknowns: false`, so `property_filter.go` drops unknown map entries before sending the RPC. A query with one known filter and one unknown filter is silently broadened instead of letting the provider return `ListResponse.Computed`.

* **Target fix.** Set `KeepUnknowns: true` when filtering `ListRequest.query` in `provider_plugin.go` so unknown filter values reach the provider intact.
* **Spec.** [custom-resources.md](./custom-resources.md#7-list), [wire-values.md](./wire-values.md#wire-filtering-by-rpc).

### <a id="kd-27"></a>KD-27 (Engine): `List` client accepts malformed mixed or reordered streams

`pkg/resource/plugin/provider_plugin.go` consumes `ListResponse` messages without validating stream order. It accepts a `Result` followed by `Computed`, messages after `Continuation`, and duplicate `Continuation` messages. Separately, `provider_server.go` emits results before checking `Computed`.

* **Target fix.** Reject streams that mix `Result` and `Computed`, emit messages after `Continuation`, or emit multiple `Continuation` or `Computed` messages, and enforce mutual exclusivity in `provider_server.go`.
* **Spec.** [custom-resources.md](./custom-resources.md#7-list).

### <a id="kd-28"></a>KD-28 (Proto): Proto comment mismatches on `AutonamingMode.DISABLE`, `ListRequest.limit`, and empty `ListResponse` pages

Three comments in `proto/pulumi/provider.proto` disagree with the contract:

1. `AutonamingMode.DISABLE` tells providers to always return an error if no explicit name is supplied, without allowing omitted optional names when the target platform allocates a name server-side.
2. `ListRequest.limit` documents `limit < 1` (including negative values) as unbounded, whereas Kubernetes, AWS Native, and the Terraform bridge reject negative limits.
3. `ListResponse` requires "one or more `Result` items", contradicting empty-page rules that allow zero `Result` items.

* **Target fix.** Update all three comments in `proto/pulumi/provider.proto` to match the contract.
* **Spec.** [custom-resources.md](./custom-resources.md#autonaming-checkrequestautonaming), [custom-resources.md](./custom-resources.md#7-list).
