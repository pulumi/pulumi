# Known engine and proto divergences

The core specification chapters define the target contract for building a new Pulumi resource provider. This page tracks places where the current `pulumi/pulumi` engine, CLI, or `proto/pulumi/provider.proto` comments diverge from that contract.

Entries are ordered numerically and tagged by layer (`Engine`, `CLI`, `Go adapter`, or `Proto`). Additional divergences for custom-resource CRUD and engine operations are added in their respective PRs.

### <a id="kd-01"></a>KD-01 (Engine): Config RPCs ignore `Handshake` capabilities and unknown policy

In `pkg/resource/plugin/provider_plugin.go`, `CheckConfig`, `CheckConfig2`, and `DiffConfig` always send `KeepSecrets: false`, `KeepResources: false`, and `RejectNonUTF8Strings: false`, ignoring `Handshake`. `ConfigureRequest.args` also omits `RejectNonUTF8Strings` (commit `91f148c80c`, PR 25275). In `pkg/resource/deploy/providers/registry.go`, `Registry.Check` always sets `AllowUnknowns: true` even during non-preview updates (commit `78c48204e0`, PR 16302), and `DiffConfig` ignores `req.AllowUnknowns`.

* **Target fix.** Honor `accept_secrets`, `accept_resources`, and `accepts_byte_string` on `CheckConfig2`, `CheckConfig`, and `DiffConfig`, plus `accepts_byte_string` on `Configure`. Reject unexpected unknowns on incoming and returned `inputs` during non-preview config checks, while preserving unknowns during `preview` and speculative `DiffConfig` calls.
* **Rollout note.** `pulumi-go-provider` advertises `AcceptResources: true` while `infer.Config` lacks `ResourceReference`-to-scalar fallback. Roll out `KeepResources: true` on config RPCs after [KD-07](#kd-07) lands and `pulumi-go-provider` adds scalar fallback.
* **Spec.** [wire-values.md](./wire-values.md#secrets), [provider-lifecycle.md](./provider-lifecycle.md#4-checkconfig2-and-checkconfig).

### <a id="kd-03"></a>KD-03 (Engine): CLI `pulumi import` drops `imp.Properties` filtering and `CheckConfig` outputs

Two regressions affect CLI `pulumi import`:

1. `pkg/resource/deploy/step.go` assigns `s.new.Inputs = inputs` before filtering `imp.Properties` and never clears `s.new.Inputs`, so unselected keys remain in state (PR 19339, commit `961156bb35`).
2. `pkg/resource/deploy/import.go` discards normalized `plugin.CheckResponse.Properties` returned by `Registry.Check` when registering imported providers (PR 16302, commit `78c48204e0`, and PR 21671).

* **Target fix.** Build the filtered `imp.Properties` subset into a fresh map keyed by `(type, id)` in `step.go`. Persist and `Configure` imported providers with `plugin.CheckResponse.Properties` in `import.go`.
* **Spec.** [provider-lifecycle.md](./provider-lifecycle.md#6-configure).

### <a id="kd-04"></a>KD-04 (Go adapter): `provider_server.go` mishandles `DetailedDiff`, `DiffDeleteReplace`, and `diffs`

`pkg/resource/plugin/provider_server.go` and the matching `sdk/go/common/resource/plugin` server adapter serialize `DetailedDiff` without setting `HasDetailedDiff: true`, so `provider_plugin.go` discards `DetailedDiff`. The adapters also map `DiffDeleteReplace` to `PropertyDiff_DELETE` instead of `DELETE_REPLACE`, and append full property paths instead of top-level names to `diffs`.

* **Target fix.** Fix both Go server adapters so `HasDetailedDiff`, `DELETE_REPLACE`, top-level `diffs`, and independent `ReplaceKeys` signals serialize accurately.
* **Spec.** [README.md](./README.md#testing-and-syncing-examples).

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

### <a id="kd-12"></a>KD-12 (Engine): Hash-only `Archive` restoration fails on `Read` and `Update` responses

When a provider returns an elided (hash-only) `Archive` envelope on `Read` or `Update`, `sdk/go/propertyrpc/unmarshal.go` calls `archive.Deserialize`, which builds a non-nil empty `Assets` map. `restoreElidedAssetContents` in `pkg/resource/plugin/provider_plugin.go` checks `v.Assets == nil`, so hash-only `Archive` values are never restored even when `"hash"` matches.

* **Target fix.** Fix `archive.Deserialize` for hash-only envelopes and update `restoreElidedAssetContents` to check `Archive.HasContents` semantics so both hash-only and legacy empty-map echoes restore cleanly without breaking genuinely empty archives.
* **Spec.** [wire-values.md](./wire-values.md#assets-archives-and-content-elision).

### <a id="kd-14"></a>KD-14 (Proto): `Handshake` and `ConfigureResponse` capability requirements in `provider.proto`

Comments in `proto/pulumi/provider.proto` state unconditionally that `Handshake` providers must return `true` for `acceptSecrets` and `acceptResources`, and that `ConfigureResponse` flags must echo `ProviderHandshakeResponse`. In practice, `provider_plugin.go` accepts `false` in `Handshake` and ignores `ConfigureResponse` capability flags once `Handshake` succeeds. Separately, `provider_server.go` hardcodes `acceptOutputs: true` and omits `supports_autonaming_configuration` in `ConfigureResponse`.

* **Target fix.** Update `proto/pulumi/provider.proto` so `Handshake` is authoritative on modern engines and matching `ConfigureResponse` flags is required only when targeting pre-`Handshake` engines. Fix `provider_server.go` to match.
* **Spec.** [provider-lifecycle.md](./provider-lifecycle.md#2-handshake-and-capability-negotiation), [legacy-compatibility.md](./legacy-compatibility.md#1-pre-handshake-capability-negotiation).

### <a id="kd-17"></a>KD-17 (Engine): `CheckConfig` and `CheckConfig2` secret re-annotation strips provider-added whole-object secret markers

When user config supplies a plain object and `CheckConfig` or `CheckConfig2` returns that object wrapped in a `Secret` envelope, `annotateSecrets` in `pkg/resource/plugin/provider_plugin.go` rebuilds the map from its plain input children and drops the outer provider-added `Secret` marker. Scalars, newly added objects, and already-secret objects retain theirs.

* **Target fix.** Update `annotateSecrets` to union provider-returned secret markers with input secret annotations so explicit provider markers are never stripped.
* **Spec.** [wire-values.md](./wire-values.md#secrets), [legacy-compatibility.md](./legacy-compatibility.md#6-secret-re-annotation-when-accept_secrets-is-false).

### <a id="kd-19"></a>KD-19 (Engine): `Registry.Check` publishes candidate provider before validating returned `"version"`

`Registry.Check` inserts the unconfigured candidate provider into the registry map before validating `"version"` in returned `inputs`. Validation failure leaks the candidate entry, and a non-string `"version"` panics.

* **Target fix.** Validate returned `"version"` before inserting the candidate provider. Reject non-string values, altered versions, and unsolicited `"version"` additions, and close and evict every rejected candidate.
* **Spec.** [provider-lifecycle.md](./provider-lifecycle.md#4-checkconfig2-and-checkconfig).
