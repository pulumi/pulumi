# Open Questions and Known Quirks (Milestone 1 -> Milestone 2)

During the Milestone 1 audit of the engine (`pkg/resource/deploy`, `pkg/resource/plugin`) and protocol (`proto/pulumi/provider.proto`), we found several behaviors where the current engine implementation, proto comments, and existing docs diverge or leave edge cases under-specified.

Milestone 2 ("Write the specification and lock it in with tests ... clarifying or changing behavior where it is un- or under-specified") should explicitly resolve each item below by either codifying current behavior or fixing the engine/proto and locking in the resolved rule.

---

## Wire & Configuration Quirks

### <a id="oq-01"></a>OQ-01: `CheckConfig` and `DiffConfig` ignore `Handshake` capabilities
* **Observed behavior:** `provider_plugin.go` always sends `CheckConfig`/`CheckConfig2` and `DiffConfig` with `KeepSecrets: false, KeepResources: false, RejectNonUTF8Strings: false`, ignoring `p.protocol` negotiated during `Handshake`. Meanwhile, `ConfigureRequest.args` always sends `KeepSecrets: true, KeepResources: true`. Furthermore, `Registry.Check` always sets `AllowUnknowns: true` on `CheckConfig` even in non-preview updates, and `DiffConfig` ignores `req.AllowUnknowns` (always `KeepUnknowns: true`).
* **Question:** Should `CheckConfig2` and `DiffConfig` respect `Handshake.accept_secrets` / `accept_resources` / `accepts_byte_string`, or should stripping secrets on config check/diff remain part of the permanent contract?

### <a id="oq-02"></a>OQ-02: `Handshake` vs `ConfigureResponse` mismatch is not enforced
* **Observed behavior:** `provider.proto:131-135,513-536` states unconditionally that `Handshake`-implementing providers *must* support and always return `true` for `acceptSecrets` and `acceptResources`, and that `ConfigureResponse` capability flags *must* match `ProviderHandshakeResponse` (with `supportsPreview: true`). In practice, `provider_plugin.go:333-342` accepts `false` values in `Handshake`, and once `Handshake` succeeds, `provider_plugin.go:1189-1200` ignores `ConfigureResponse` capability flags completely.
* **Resolution / Action:** `Handshake` is authoritative on modern engines, and `ConfigureResponse` capability flags are governed by the spec's conditional-`MUST` legacy compatibility policy ([provider-lifecycle.md](./provider-lifecycle.md#2-handshake-and-capability-negotiation), [legacy-compatibility.md](./legacy-compatibility.md#1-pre-handshake-capability-negotiation)): required only for providers targeting pre-`Handshake` engines. Update `proto/pulumi/provider.proto` doc comments in Milestone 2 to match.

### <a id="oq-03"></a>OQ-03: Unused `CheckConfig2` fields and dropped failure metadata
* **Observed behavior:** `CheckConfigRequest` defines `old_outputs` and `random_seed`, but Go `plugin.CheckConfigRequest` does not expose or populate them. Also, `Registry.Check` drops `Remediations` and `Hint` when converting `CheckConfigFailure` to `plugin.CheckFailure` (though `HintRecorder` is invoked in `provider_plugin.go`).
* **Question:** Should `old_outputs` and `random_seed` be wired through or documented as currently unused?

### <a id="oq-04"></a>OQ-04: `AcceptsOutputsInCheck` is negotiated as `false` and unused
* **Observed behavior:** `provider_plugin.go` sends `accepts_outputs_in_check: false` and stores the response field on `p.protocol`, but `Check` never reads it.
* **Question:** Confirm this stays deferred out of the v1 core slice until engine support ships.

---

## Diff & `DiffResponse` Quirks

### <a id="oq-05"></a>OQ-05: `DiffResponse` proto invariants are not validated by the engine
* **Observed behavior:** `provider.proto:915-920` states four mandatory invariants on `DiffResponse` (with minor textual ambiguities: stated unconditionally rather than scoped to `hasDetailedDiff: true`, referencing `diff` instead of `diffs`, and omitting `PropertyPath` syntax validation in invariant 4; `provider.proto:937-948` clarifies the intended `hasDetailedDiff` scoping). `provider_plugin.go` validates none of them, ignores `detailedDiff` if `hasDetailedDiff == false`, and silently maps unrecognized `PropertyDiff.Kind` values to `UPDATE`.
* **Question:** Should Milestone 2 keep these strictly as provider obligations (verified by Milestone 3 conformance tests), or should the engine also start warning/rejecting invalid `DiffResponse`s (and tighten `provider.proto:915-920` wording)?

### <a id="oq-06"></a>OQ-06: `Refresh` inverted `Diff` polarity
* **Observed behavior:** During `refresh`, `RefreshStep` calls `Diff` with `olds = refreshed.properties`, `old_inputs = refreshed.inputs`, and `news = preRefresh.inputs`, then calls `diff.Invert()`.
* **Question:** This is deeply relied upon by bridged providers (`pulumi-terraform-bridge`), so Milestone 1 documents it verbatim. For Milestone 2, should we lock this exact inversion in as permanent v1 behavior, and clarify what providers should do with `ignoreChanges` during inverted refresh diffs?

### <a id="oq-07"></a>OQ-07: `SameStep` input rewriting on `DIFF_NONE` (including provider resources)
* **Observed behavior:** On ordinary `DIFF_NONE` updates, `SameStep` persists `new.Inputs` (the newly checked inputs) into state while keeping `old.Outputs` and `old.ID`. For provider resources, `SameStep` configures the live provider plugin with `old.Inputs` while writing `new.Inputs` to state. (By contrast, `Refresh` persists a candidate state assembled from `Read` rather than running `SameStep`, and program-level `import` has its own no-diff completion path that retains imported state without emitting a `SameStep`.)
* **Question:** Is rewriting `Inputs` on `DIFF_NONE` an intentional contract guarantee for `SameStep` (and how should it relate to `Refresh` and program import)? Should the provider-resource `old.Inputs` vs `new.Inputs` discrepancy be fixed?

---

## Partial Failure, `Read`, and `Import` Quirks

### <a id="oq-08"></a>OQ-08: Asymmetry in `ErrorResourceInitFailed` handling across RPCs
* **Observed behavior:**
  * `Create`: persists `new.Inputs` + partial `properties` + `id` + `initErrors`; ignores `ErrorResourceInitFailed.inputs`; turns empty `id` (non-preview) into a fatal error with no partial state; `OnError` retries switch to `Update` only once a partial response with a usable `id` establishes the partial resource.
  * `Update`: `OnResourceStepPost` overwrites `new.Inputs` with `old.Inputs` before persisting; ignores `id` and `inputs` on `ErrorResourceInitFailed`.
  * `Refresh`: converts `InitError` into a warning and **succeeds** (`err = nil`), persisting `initErrors` when `id` and `properties` are present (if `id == ""` or `properties == nil`, the resource is still marked deleted).
  * `Import`: records `initErrors` and **succeeds** (`err = nil`) provided partial `properties` and `inputs` are both non-nil (otherwise import still fails); on program-level import, this triggers a follow-up `Update` (or replacement if `replaceOnChanges` matches `#initerror`).
  * `Delete`: does not parse `ErrorResourceInitFailed` at all.
* **Question:** Which parts of this matrix are intentional contract guarantees vs. historical accidents to normalize?

### <a id="oq-09"></a>OQ-09: Empty `ReadResponse.id` means different things in `Refresh`, `Import`, and `Read` (external)
* **Observed behavior:**
  * `Refresh`: `id == ""` unconditionally marks the resource as deleted (even if `properties` is non-empty).
  * `Import` (CLI and program-level): `id == ""` falls back to `ImportID`; only `properties == nil` reports non-existence.
  * External `Read` (`get`): `id == ""` keeps the requested ID; only `properties == nil` reports non-existence.
* **Question:** Should providers always return `id == ""` AND `properties == nil` to signal "not found" across all `Read` contexts, while the engine locks in the current per-operation behavior?

### <a id="oq-10"></a>OQ-10: `Read` for external resources duplicates `inputs` into `properties`
* **Observed behavior:** `ReadStep.Apply` sends `s.new.Inputs` as both `ReadRequest.inputs` and `ReadRequest.properties`.
* **Question:** Should this remain codified as engine `Read` behavior (existing providers depend on `properties` being populated for external `get`), or be clarified?

### <a id="oq-11"></a>OQ-11: CLI `pulumi import` discards `Check` outputs and does not call `Diff`
* **Observed behavior:** Unlike `implementers-guide.md` (which describes import as `Read -> Check -> Diff`), standard ID-only CLI `pulumi import` (`import.go` / `planned=true`) runs `Read -> Check`, treats `Check` failures as warnings, discards `CheckResponse.inputs`, and never calls `Diff`. (CLI full-state imports can also skip `Read`, and CLI supplied inputs merge into `Read`-derived inputs before `Check`.) Program-level `import` (when `goal.ID != ""` and there is no prior resource, an external resource, or a different import ID) runs `Read -> Check -> Diff`, follows up with `Update` on in-place diffs, and fails on replacements in non-preview (in addition to normal check/read/provider errors). Also, `import.go` discards `CheckConfig` outputs when registering new providers during CLI import, and `step.go:2239,2313-2324` does not clear `s.new.Inputs` before filtering `imp.Properties`.
* **Question:** Should Milestone 2 fix the CLI import `imp.Properties` / discarded-Check-output bugs, or lock in the distinction between CLI import (`Read -> Check`) and program import (`Read -> Check -> Diff [-> Update]`)?

---

## Internal Server, Client, and Proto Bugs Spotted During Audit

### <a id="oq-12"></a>OQ-12: `pkg/resource/plugin/provider_server.go` mishandles `DetailedDiff`, `DiffDeleteReplace`, and `diffs`
* **Observed behavior:** `provider_server.go:153-186` serializes `DetailedDiff` on the wire but never sets `HasDetailedDiff: true`, causing the engine client (`provider_plugin.go:827-830`) to discard `DetailedDiff`. It also maps `DiffDeleteReplace` to `PropertyDiff_DELETE` (instead of `DELETE_REPLACE`) at line 165–166, and appends full detailed property paths rather than top-level property names to `diffs` at line 155 (violating `provider.proto:937-939`).
* **Action:** Worth fixing as a standalone bugfix PR in `pulumi/pulumi`. (The `providerspec` test harness and `refprovider` implement `pulumirpc.ResourceProviderServer` directly to avoid these bugs.)

### <a id="oq-13"></a>OQ-13: `Create` drops `StatusUnknown` on non-partial errors
* **Observed behavior:** `provider_plugin.go:1514-1515` returns zero-value `CreateResponse{}` (`Status: StatusOK`) on `Internal`/`DataLoss`/`Unknown` gRPC errors, unlike `Read` and `Update` which propagate `StatusUnknown`.

### <a id="oq-14"></a>OQ-14: `Registry.Diff` DBR fallback closes live provider
* **Observed behavior:** When `Registry.Diff` falls back to `(URN, ID)` during delete-before-replace fanout and `DiffConfig` indicates replacement, `registry.go:789-791` closes the live old provider without removing it from the registry map.

### <a id="oq-15"></a>OQ-15: `Configure` panics on `ResourceReference` values when building deprecated `variables`
* **Observed behavior:** `provider_plugin.go:1143-1147` filters `ConfigureRequest.args` with `KeepResources: true`, but lines 1112–1135 first build the deprecated `ConfigureRequest.variables` map using `removeSecrets` (`provider_plugin.go:986-1015`), which has no `ResourceReference` case and panics at `contract.Assertf(v.IsMap(), ...)`.
* **Action:** Engine bug; do not weaken the `ConfigureRequest.args` contract. Handle `ResourceReference` in `removeSecrets` (or downgrade/skip it for deprecated `variables`).

### <a id="oq-16"></a>OQ-16: `RejectUnknowns: true` does not inspect computed IDs inside retained `ResourceReference` values
* **Observed behavior:** `pkg/resource/plugin/property_filter.go:200-203` returns a `ResourceReference` immediately when `KeepResources: true` without checking whether `ref.ID.IsComputed()`. As a result, a `ResourceReference` with an unknown ID can pass through non-preview `Create`/`Update`/`Read` response validation even when `RejectUnknowns: true`.
* **Question:** Should `FilterProperties` reject a `ResourceReference` with a computed ID when `RejectUnknowns: true`, or should the spec explicitly allow unresolved resource-reference IDs in retained references?

### <a id="oq-17"></a>OQ-17: Literal proto comment conflict on `Create` atomicity vs. `ErrorResourceInitFailed`
* **Observed behavior:** `proto/pulumi/provider.proto:171-174` states that if `Create` fails it may return `ErrorResourceInitFailed`, and in the very next sentence says that if `Create` returns an error, the resource must *not* have been created ("transactional or atomic").
* **Action:** The spec ([custom-resources.md](./custom-resources.md#3-create)) defines the intended two-case contract (normal error = atomic / nothing created; `ErrorResourceInitFailed` with non-empty `id` = partial state persisted for recovery). Update the `provider.proto` doc comment in Milestone 2 to match.

### <a id="oq-18"></a>OQ-18: Engine does not compute missing `Asset`/`Archive` hashes on provider responses or before elision
* **Observed behavior:** `source_eval.go` computes missing hashes on program inputs using `WorkingDirectory: rm.workingDirectory`, but `provider_plugin.go` does not populate missing hashes on provider responses (`Check`/`Create`/`Update`/`Read`) or before applying `ElideAssetContents: true` (`property_filter.go:172-197`). If a provider returns a newly constructed full `Asset`/`Archive` without `"hash"`, the engine persists `Hash: ""` and later elides it into an empty envelope (no hash, no content), breaking diffing and restoration.
* **Action:** Computing canonical `Archive` hashes (raw bytes for existing archive files, with deterministic POSIX tar streaming fallback for non-archive sources like directories and `AssetArchive`s in `archive.go:806-834`) and resolving relative paths belong on the engine, not providers. The ideal spec ([wire-values.md](./wire-values.md#assets-archives-and-content-elision)) makes `"hash"` optional on newly returned full assets/archives from providers and requires the engine to compute missing hashes before persisting or eliding; update `provider_plugin.go` in Milestone 2 to close this gap.

### <a id="oq-19"></a>OQ-19: Preview `CreateResponse.id` is forwarded instead of ignored
* **Observed behavior:** During `preview`, `provider_plugin.go:1519` reads `resp.GetId()` and `step.go:518` assigns `s.new.ID = id` (only skipping the empty-ID error check), so a non-empty preview ID leaks into downstream registration responses (`source_eval.go:3445`).
* **Action:** The ideal spec ([custom-resources.md](./custom-resources.md#3-create)) requires the engine to ignore `CreateResponse.id` during preview so placeholder IDs cannot leak downstream. Update `provider_plugin.go` / `step.go` in Milestone 2 (or verify whether any existing providers rely on predicted preview IDs before enforcing).

### <a id="oq-20"></a>OQ-20: `CheckFailure.property` is not parsed as a `PropertyPath` during diagnostic rendering
* **Observed behavior:** `issueCheckFailures` (`step_generator.go:3227-3231`) renders non-empty `CheckFailure.property` values by indexing `inputs[failure.Property]` directly as a top-level map key rather than parsing `PropertyPath`. Nested paths (e.g. `settings.port` or `rules[0].cidr`) therefore fail to look up the offending input value when formatting the diagnostic.
* **Action:** The ideal spec ([custom-resources.md](./custom-resources.md#1-check)) allows `""` (resource-wide) or any valid `PropertyPath` in `CheckFailure.property`. Update `issueCheckFailures` in `step_generator.go` in Milestone 2 to resolve `PropertyPath` values when rendering diagnostics.

### <a id="oq-21"></a>OQ-21: Hash-only `Archive` restoration fails on `Read`/`Update` responses
* **Observed behavior:** When a provider echoes an elided (hash-only) `Archive` envelope on `Read` or `Update`, `sdk/go/propertyrpc/unmarshal.go:153-158` calls `archive.Deserialize`, which returns `&Archive{Sig: ArchiveSig, Assets: make(map[string]any), Hash: hash}` (`sdk/go/common/resource/archive/archive.go:313`) — a **non-nil** empty `Assets` map. `restoreElidedAssetContents` (`pkg/resource/plugin/provider_plugin.go:1027-1029,1066-1071`) checks `v.Assets == nil` in `isEmptyArchive`, so hash-only `Archive` values are never restored from prior state/inputs even when `"hash"` matches.
* **Action:** Engine bug (distinct from `OQ-18`). Fix `isEmptyArchive` (or `archive.Deserialize` for hash-only envelopes) in Milestone 2 and add a `providerspec` `Archive` elision/restoration test.

### <a id="oq-22"></a>OQ-22: `CheckRequest.old_outputs` sends empty `Struct{}` instead of `nil` on create and replace
* **Observed behavior:** `proto/pulumi/provider.proto:693-695` specifies that `CheckRequest.old_outputs` is populated only for `Check` calls following existing resource state (not create or replace). However, `plugin.CheckRequest.OldOutputs` (`pkg/resource/plugin/provider.go:303`) is a non-nullable `property.Map` and `propertyrpc.Marshal` (`sdk/go/propertyrpc/marshal.go:39-45`) unconditionally emits `&structpb.Struct{}`, so `provider_plugin.go:1280` sends an empty `Struct{}` rather than omitting `old_outputs` (`nil`) on create and replace.
* **Action:** The ideal spec ([custom-resources.md](./custom-resources.md#1-check)) aligns with `provider.proto:693-695` and the engine's `nil != empty` protobuf `Struct` convention: `old_outputs` MUST be omitted (`nil`) on create and replace (unlike `olds`, which remains empty `Struct{}` for legacy provider compatibility). Update `plugin.CheckRequest.OldOutputs` (or pass a presence signal) and `provider_plugin.go:1280` in Milestone 2 to omit `old_outputs` when there is no prior state.
