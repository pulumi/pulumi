# Open Questions and Known Quirks (Milestone 1 -> Milestone 2)

During the Milestone 1 audit of the engine (`pkg/resource/deploy`, `pkg/resource/plugin`) and protocol (`proto/pulumi/provider.proto`), we found several behaviors where the current engine implementation, proto comments, and existing docs diverge or leave edge cases under-specified.

Milestone 2 ("Write the specification and lock it in with tests ... clarifying or changing behavior where it is un- or under-specified") should explicitly resolve each item below by either codifying current behavior or fixing the engine/proto and locking in the resolved rule.

---

## Wire & Configuration Quirks

### <a id="oq-01"></a>OQ-01: `CheckConfig` and `DiffConfig` ignore `Handshake` capabilities
* **Observed behavior:** `provider_plugin.go` always sends `CheckConfig`/`CheckConfig2` and `DiffConfig` with `KeepSecrets: false, KeepResources: false, RejectNonUTF8Strings: false`, ignoring `p.protocol` negotiated during `Handshake`. Meanwhile, `ConfigureRequest.args` always sends `KeepSecrets: true, KeepResources: true`. Furthermore, `Registry.Check` always sets `AllowUnknowns: true` on `CheckConfig` even in non-preview updates, and `DiffConfig` ignores `req.AllowUnknowns` (always `KeepUnknowns: true`).
* **Question:** Should `CheckConfig2` and `DiffConfig` respect `Handshake.accept_secrets` / `accept_resources` / `accepts_byte_string`, or should stripping secrets on config check/diff remain part of the permanent contract?

### <a id="oq-02"></a>OQ-02: `Handshake` vs `ConfigureResponse` mismatch is not enforced
* **Observed behavior:** `provider.proto` states that `ConfigureResponse` capability flags *must* match `ProviderHandshakeResponse`. In practice, when `Handshake` succeeds, `provider_plugin.go` ignores `ConfigureResponse` completely.
* **Question:** Should the engine validate consistency (or warn/fail), or should the spec simply declare `Handshake` authoritative and `ConfigureResponse` legacy-only?

### <a id="oq-03"></a>OQ-03: Unused `CheckConfig2` fields and dropped failure metadata
* **Observed behavior:** `CheckConfigRequest` defines `old_outputs` and `random_seed`, but Go `plugin.CheckConfigRequest` does not expose or populate them. Also, `Registry.Check` drops `Remediations` and `Hint` when converting `CheckConfigFailure` to `plugin.CheckFailure` (though `HintRecorder` is invoked in `provider_plugin.go`).
* **Question:** Should `old_outputs` and `random_seed` be wired through or documented as currently unused?

### <a id="oq-04"></a>OQ-04: `AcceptsOutputsInCheck` is negotiated as `false` and unused
* **Observed behavior:** `provider_plugin.go` sends `accepts_outputs_in_check: false` and stores the response field on `p.protocol`, but `Check` never reads it.
* **Question:** Confirm this stays deferred out of the v1 core slice until engine support ships.

---

## Diff & `DiffResponse` Quirks

### <a id="oq-05"></a>OQ-05: `DiffResponse` proto invariants are not validated by the engine
* **Observed behavior:** `provider.proto` states four mandatory invariants on `DiffResponse` (bijection between top-level keys of `diffs` and `detailedDiff`, no duplicates). `provider_plugin.go` validates none of them, ignores `detailedDiff` if `hasDetailedDiff == false`, and silently maps unrecognized `PropertyDiff.Kind` values to `UPDATE`.
* **Question:** Should Milestone 2 keep these strictly as provider obligations (verified by Milestone 3 conformance tests), or should the engine also start warning/rejecting invalid `DiffResponse`s?

### <a id="oq-06"></a>OQ-06: `Refresh` inverted `Diff` polarity
* **Observed behavior:** During `refresh`, `RefreshStep` calls `Diff` with `olds = refreshed.properties`, `old_inputs = refreshed.inputs`, and `news = preRefresh.inputs`, then calls `diff.Invert()`.
* **Question:** This is deeply relied upon by bridged providers (`pulumi-terraform-bridge`), so Milestone 1 documents it verbatim. For Milestone 2, should we lock this exact inversion in as permanent v1 behavior, and clarify what providers should do with `ignoreChanges` during inverted refresh diffs?

### <a id="oq-07"></a>OQ-07: `SameStep` input rewriting on `DIFF_NONE` (including provider resources)
* **Observed behavior:** On `DIFF_NONE`, `SameStep` persists `new.Inputs` (the newly checked inputs) into state while keeping `old.Outputs` and `old.ID`. For provider resources, `SameStep` configures the live provider plugin with `old.Inputs` while writing `new.Inputs` to state.
* **Question:** Is rewriting `Inputs` on `DIFF_NONE` an intentional contract guarantee (both on `up` and `refresh`)? Should the provider-resource `old.Inputs` vs `new.Inputs` discrepancy be fixed?

---

## Partial Failure, `Read`, and `Import` Quirks

### <a id="oq-08"></a>OQ-08: Asymmetry in `ErrorResourceInitFailed` handling across RPCs
* **Observed behavior:**
  * `Create`: persists `new.Inputs` + partial `properties` + `id` + `initErrors`; ignores `ErrorResourceInitFailed.inputs`; turns empty `id` (non-preview) into a fatal error with no partial state; `OnError` retries call `Update` instead of `Create`.
  * `Update`: `OnResourceStepPost` overwrites `new.Inputs` with `old.Inputs` before persisting; ignores `id` and `inputs` on `ErrorResourceInitFailed`.
  * `Refresh`: converts `InitError` into a warning and **succeeds** (`err = nil`), persisting `initErrors`.
  * `Import`: records `initErrors` and **succeeds** (`err = nil`); on program-level import, this triggers a follow-up `Update`.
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
* **Observed behavior:** Unlike `implementers-guide.md` (which describes import as `Read -> Check -> Diff`), CLI `pulumi import` (`import.go` / `planned=true`) runs `Read -> Check`, treats `Check` failures as warnings, discards `CheckResponse.inputs`, and never calls `Diff`. Program-level `import` (`goal.ID != ""`) runs `Read -> Check -> Diff` (and runs `Update` on in-place diffs, failing only on replacements in non-preview). Also, `import.go` discards `CheckConfig` outputs when registering new providers during CLI import, and `step.go:2295-2314` does not clear `s.new.Inputs` before filtering `imp.Properties`.
* **Question:** Should Milestone 2 fix the CLI import `imp.Properties` / discarded-Check-output bugs, or lock in the distinction between CLI import (`Read -> Check`) and program import (`Read -> Check -> Diff [-> Update]`)?

---

## Internal Server & Client Bugs Spotted During Audit

### <a id="oq-12"></a>OQ-12: `pkg/resource/plugin/provider_server.go` drops `DetailedDiff` and mismaps `DiffDeleteReplace`
* **Observed behavior:** `provider_server.go:165-166` maps `DiffDeleteReplace` to `PropertyDiff_DELETE` (instead of `DELETE_REPLACE`), and `provider_server.go:180-186` never sets `HasDetailedDiff: true`. Any test or provider using `plugin.NewProviderServer` loses `DetailedDiff` over gRPC.
* **Action:** Worth fixing as a standalone bugfix PR in `pulumi/pulumi`. (The Milestone 2 literate spec test harness implements `pulumirpc.ResourceProviderServer` directly to avoid this bug.)

### <a id="oq-13"></a>OQ-13: `Create` drops `StatusUnknown` on non-partial errors
* **Observed behavior:** `provider_plugin.go:1516-1518` returns zero-value `CreateResponse{}` (`Status: StatusOK`) on `Internal`/`DataLoss`/`Unknown` gRPC errors, unlike `Read` and `Update` which propagate `StatusUnknown`.

### <a id="oq-14"></a>OQ-14: `Registry.Diff` DBR fallback closes live provider
* **Observed behavior:** When `Registry.Diff` falls back to `(URN, ID)` during delete-before-replace fanout and `DiffConfig` indicates replacement, `registry.go:780-782` closes the live old provider without removing it from the registry map.
