# Engine operations and resource options

[Custom resources](./custom-resources.md) defines each RPC on its own. This chapter specifies the end-to-end RPC sequences the engine executes for each CLI operation and how resource options change those calls.

## 1. `preview`

`pulumi preview` runs resource registration and planning in dry-run mode without mutating external infrastructure or writing a stack checkpoint.

* **`Check` and `CheckConfig2`.** The engine calls these RPCs normally with unknowns allowed. Inputs may contain `Unknown` values from resources that do not exist yet. Providers validate all known fields and tolerate `Unknown` values.
* **`Diff` and `DiffConfig`.** The engine calls these RPCs normally with unknowns allowed. When an immutable resource property or management-boundary config property is `Unknown`, providers SHOULD report replacement so previews do not understate a replacement on `up`.
* **`Create` and `Update`.** The engine calls `Create` or `Update` with `preview: true` for every planned create or update on `Handshake`-capable providers. Providers MUST NOT mutate external state, MUST leave `CreateResponse.id` empty (the engine ignores it per [KD-10](./known-divergences.md#kd-10)), MUST NOT return `ErrorResourceInitFailed`, and MUST return `Unknown` for outputs that cannot be guaranteed to match a real apply. For legacy providers with `supportsPreview: false`, see [Legacy compatibility](./legacy-compatibility.md#8-preview-skipping-when-supportspreview-is-false).
* **Per-request `preview` flag.** Even during a non-preview `pulumi up --continue-on-error`, the engine may call `Create` or `Update` with `preview: true` and raw unchecked inputs on skipped dependents so downstream SDK expressions receive per-property unknowns. Providers MUST honor the `preview` field on each request independently of the CLI command.
* **`Read`.** `Read` has no `preview` flag. During `preview`, `pulumi preview --refresh` and program-level `import` call `Read` normally. External reads (`Resource.get`) skip `Read` when the ID is `Unknown` or when a registered dependency is being created or replaced in the same preview. See [§6 External resource read](#6-external-resource-read-resourceget).
* **`Delete`.** The engine MUST NOT call `Delete` during `preview`. The engine plans and displays delete steps and synthesizes view deletions locally without calling `Delete`.
* **Unknown provider configuration.** If any non-`"version"` provider configuration property is `Unknown`, the engine skips `Configure` and handles subsequent resource calls on that provider locally. See [Provider lifecycle: `Configure`](./provider-lifecycle.md#6-configure).

## 2. `up`

For each managed custom resource registered by a Pulumi program, the engine runs one of two paths:

1. **New resource.** When no prior state exists, the engine calls `Check` with an empty `Struct` for `olds`, omitted `old_outputs`, and raw `news` (see [KD-13](./known-divergences.md#kd-13)). It then calls `Create`.
2. **Existing resource.** The engine calls `Check` with prior checked inputs, prior outputs, and `ignoreChanges`-preprocessed `news`, then calls `Diff`.
   * If `Diff` returns `DIFF_NONE` and the resource has no persisted `initErrors`, the engine skips `Update` and emits a `Same` step. `Same` still persists the newly checked inputs while keeping prior outputs and ID. For provider resources, `Same` configures the live provider with prior checked inputs and saves the new checked inputs for the next run.
   * If `Diff` returns `DIFF_SOME` without replacement, or `DIFF_NONE` with persisted `initErrors`, the engine calls `Update`. If `replaceOnChanges` matches `#initerror`, or `replaceOnChanges: ["*"]` matches any `DIFF_SOME` (see [KD-22](./known-divergences.md#kd-22)), the engine triggers replacement instead.

### `OnError` retry hooks

When `Create`, `Update`, or `Delete` fails, an attached `OnError` resource hook may instruct the engine to retry the step before it fails terminally. Retrying a partially initialized `Create` invokes `Update`.

If that recovery `Update` fails terminally or exhausts retries, the engine MUST fail the step while retaining the last usable managed partial state (`id` and `initErrors`). It records a pending operation carrying `id` only when the retry outcome itself was ambiguous (see [KD-18](./known-divergences.md#kd-18)). If a retried `Update` succeeds after an earlier partial failure in the same step, the engine MUST clear superseded `initErrors` (see [KD-20](./known-divergences.md#kd-20)).

## 3. Replacement

When `Diff` reports replacement, or when replacement is forced externally, the engine runs either **create-before-delete** or **delete-before-replace**.

For any non-targeted replacement, the engine calls `Check` a second time with an empty `Struct` for `olds`, omitted `old_outputs`, and raw `news` without `ignoreChanges`. This lets the provider recompute fresh defaults and names.

* **Create-before-delete (default).** The engine calls `Create` for the replacement and marks the old resource pending delete (`Delete: true`). After all other steps finish, it calls `Delete` on the old resource in reverse dependency order (skipped in `preview`).
* **Delete-before-replace.** The provider's `DiffResponse.deleteBeforeReplace` selects delete-before-replace by default unless the user explicitly sets the `deleteBeforeReplace` resource option, which overrides the provider. The engine probes unvisited transitive dependents by calling `Diff` with `Unknown` substituted for dependent inputs, deletes affected dependents in reverse dependency order, deletes the old resource (marking it `PendingReplacement` until the new create succeeds), and then calls `Create`. Current engine ordering guarantees reverse dependency order within the scheduled delete chain, not a global wait across unrelated in-flight steps (see [KD-23](./known-divergences.md#kd-23)).

### Create-before-delete sequence

```text
Engine                                                    Provider
  |-- Check(olds=old_inputs, old_outputs=olds, news) ----->|  1. Validate and default
  |<-- checked1 -------------------------------------------|
  |-- Diff(old_inputs, olds, news=checked1) -------------->|  2. Reports *_REPLACE (DBR=false)
  |<-- DIFF_SOME (replaces=[...], DBR=false) --------------|
  |-- Check(olds={}, old_outputs=omitted, news=raw) ------>|  3. Re-check fresh for replacement
  |<-- checked2 -------------------------------------------|
  |-- Create(properties=checked2, preview=...) ----------->|  4. Provision replacement
  |<-- newID, newOutputs ----------------------------------|
  |   [mark old state Delete=true (pending-delete)]        |
  |   ... remaining graph steps run ...                    |
  |-- Delete(id=oldID, old_inputs, properties=olds) ------>|  5. Delete old (skipped in preview)
  |<-- ok -------------------------------------------------|
```

### Delete-before-replace sequence

```text
Engine                                                    Provider
  |-- Check(olds=old_inputs, old_outputs=olds, news) ----->|  1. Validate and default
  |<-- checked1 -------------------------------------------|
  |-- Diff(old_inputs, olds, news=checked1) -------------->|  2. Reports *_REPLACE (DBR=true)
  |<-- DIFF_SOME (replaces=[...], DBR=true) ---------------|
  |-- Diff(dependent, news with Unknowns) ---------------->|  3. Probe unvisited dependents
  |<-- DIFF_SOME (replaces) -------------------------------|     (unknowns allowed)
  |-- Delete(dependent_N .. dependent_1) ----------------->|  4. Delete affected dependents
  |<-- ok -------------------------------------------------|     (reverse dep order; skipped in preview)
  |-- Delete(id=oldID, old_inputs, properties=olds) ------>|  5. Delete old resource
  |<-- ok -------------------------------------------------|
  |   [checkpoint old state PendingReplacement=true]       |
  |-- Check(olds={}, old_outputs=omitted, news=raw) ------>|  6. Re-check fresh for replacement
  |<-- checked2 -------------------------------------------|
  |-- Create(properties=checked2, preview=...) ----------->|  7. Provision replacement
  |<-- newID, newOutputs ----------------------------------|     (clears PendingReplacement)
```

### Forced replacements

Targeted replacement (`pulumi up --replace <urn>`) and tainted resources (`pulumi state taint`) share the same forced-replacement path. Because replacement is decided before `Check`, the engine runs a single fresh `Check` with empty `olds`, omitted `old_outputs`, and raw `news`. It skips `Diff` and synthesizes a replace diff, so ordering follows the resource's `deleteBeforeReplace` option (defaulting to create-before-delete). Completing replacement clears the taint flag.

Changes to `replacementTrigger`, replacements of a `replaceWith` or `deletedWith` target, and provider replacements whose `DiffConfig` requires replacement also skip `Diff` on the resource. Providers MUST tolerate `Create` without a preceding `Diff`.

### Crash recovery

Under delete-before-replace, the engine marks the checkpointed resource `PendingReplacement: true` only after `Delete` succeeds, so a failed `Delete` runs again on the next `up`. If the subsequent `Create` fails or the deployment stops early, the next `pulumi up` skips `Delete` and resumes at a fresh `Check` followed by `Create`. `refresh` skips `PendingReplacement` resources.

Under create-before-delete, once `Create` succeeds, the engine marks the old instance `Delete: true` while the new instance becomes primary. If the deployment stops early or `Delete` fails, the next `pulumi up` retries `Delete` on each pending-delete instance using its physical `id` and old state. Multiple old instances may share the same URN, so providers MUST key deletion on `id` and MUST NOT assume at most one `Delete` per URN.

## 4. `refresh`

For each managed custom resource in state (skipping `PendingReplacement` resources, providers, and components):

1. The engine calls `Read` with the prior ID, prior checked inputs, and prior outputs.
2. If `Read` returns an empty `id` (`""`) or omits `properties`, the engine removes the resource from state without calling `Diff` or `Delete`.
3. Otherwise, unless legacy refresh diffing is enabled or the resource is external, the engine calls `Diff` with inverted polarity:
   * `old_inputs`: refreshed inputs from `Read` (or prior checked inputs if `Read` omitted inputs)
   * `olds`: refreshed outputs from `Read`
   * `news`: pre-refresh checked inputs
   * `ignoreChanges`: saved `ignoreChanges` paths from state
   Providers honor `ignoreChanges` directly against the request without detecting refresh. The engine swaps `ADD` with `DELETE` and `ADD_REPLACE` with `DELETE_REPLACE` for display.
4. On a non-preview `refresh`, the engine persists the refreshed candidate state (`id`, `inputs`, `outputs`, and `initErrors`) even when `Diff` returns `DIFF_NONE`.

### `refresh_before_update` and `pulumi up --refresh`

Pulumi supports two ways to refresh state automatically as part of `up` or `preview`.

**Provider-requested `refresh_before_update`.** When the engine advertises `ProviderHandshakeRequest.supports_refresh_before_update: true`, a provider MAY set `refresh_before_update: true` on `CreateResponse`, `UpdateResponse`, `ReadResponse`, or `ErrorResourceInitFailed`. The engine persists that flag in checkpoint state. On the next `up` or `preview`, when full `--refresh` is not active, the engine runs a selective checkpoint refresh pre-pass for flagged resources before evaluating the Pulumi program.

* Because this pre-pass runs before program evaluation, the engine may refresh a flagged resource even if the later program run emits `Same`.
* Each `ReadResponse`, `CreateResponse`, and `UpdateResponse` overwrites the persisted flag. Returning `refresh_before_update: false` clears it, so providers that still need pre-update refreshes MUST set `refresh_before_update: true` on every applicable response.
* Passing `--run-program` without `--refresh` MUST NOT silently suppress `refresh_before_update` for flagged resources (see [KD-21](./known-divergences.md#kd-21)).

**User-requested `pulumi up --refresh`.** By default, `--refresh` refreshes all managed custom resources in the prior checkpoint via `Read` (using saved provider state) before running the Pulumi program. With `--refresh --run-program`, the engine evaluates the program first so updated provider credentials and versions take effect, then runs inline `Read` refreshes as resources register before `Check` and `Diff`. When upgrading a provider alongside `--run-program`, the inverted `Diff` may pass old-schema checkpoint inputs as `news` against `Read`-migrated `olds`, so providers SHOULD handle prior input shapes gracefully in `Diff`.

## 5. `import`

Pulumi has two import flows with distinct RPC sequences.

### CLI `pulumi import`

For ID-only imports, the engine calls `Read` with the import ID, an empty `Struct` for `properties`, and omitted `inputs`. It then calls `Check` with `olds` and `news` both set to the `inputs` returned by `Read`, and `old_outputs` omitted (see [KD-13](./known-divergences.md#kd-13)).

If an import file supplies full outputs, the engine skips `Read`. If it supplies inputs, the engine merges them into `Read`'s inputs before `Check`. The engine does not call `Diff`, reports `Check` failures as warnings only, and does not apply `CheckResponse.inputs` (see [KD-03](./known-divergences.md#kd-03) for two CLI import regressions).

### Program-level `import`

When a resource sets the `import` option in a Pulumi program, the engine runs three calls in sequence:

1. `Read` with the import ID, an empty `Struct` for `properties`, and omitted `inputs`.
2. `Check` with `olds` from `Read`'s inputs, `old_outputs` from `Read`'s outputs, and `ignoreChanges`-preprocessed program inputs as `news`.
3. `Diff` with `old_inputs` from `Read`'s inputs, `olds` from `Read`'s outputs, and checked program inputs as `news`.

If `Diff` returns `DIFF_NONE` and `Read` returned no `initErrors`, import succeeds with no further RPCs. If `Diff` requires replacement (including when `initErrors` from `Read` triggers replacement through `replaceOnChanges`), non-preview `up` fails and `preview` warns, because an imported resource cannot be replaced. Otherwise, if `Diff` returns `DIFF_SOME` without replacement, or if `Read` returned `initErrors`, the engine follows up with an in-place `Update`.

## 6. External resource read (`Resource.get`)

Calling `Resource.get` (`ResourceMonitor.ReadResource`) creates an external (`External: true`) resource in state so other resources can depend on it without transferring ownership to Pulumi.

### Request and response handling

The engine calls `Read` with the requested ID and `customTimeouts.Read`. For compatibility with older providers, it duplicates the caller's properties into both `inputs` (omitted if empty) and `properties` (an empty `Struct` if empty). Providers MUST NOT rely on populated `ReadRequest.properties` to distinguish `refresh` from `Resource.get` (see [Custom resources: `Read`](./custom-resources.md#5-read)).

If `ReadResponse.properties` is omitted, the step fails with `"resource '<id>' does not exist"`. If `ReadResponse.id` is non-empty, the engine adopts it. If `ReadResponse.id` is empty and `properties` is present, the engine keeps the requested ID. The engine stores returned outputs as state `outputs` and keeps the caller's properties as `inputs`. If `Read` returns `ErrorResourceInitFailed`, the engine records `initErrors` and fails with partial failure.

### Preview skip conditions

`Read` normally runs during `preview`. However, the engine skips the RPC (leaving outputs empty and clearing `id` to `""` so downstream SDK code sees unknown values) when either condition holds:

1. The requested ID is the `Unknown` sentinel (`"04da6b54-80e4-46f7-96ec-b56ff0331ba9"`), in preview or non-preview runs.
2. During `preview`, any registered dependency of the resource (including `dependsOn`) is being created or replaced in the same preview.

### Transitions between managed and external state

* **Relinquish (same ID).** If the prior checkpoint had a managed resource at the same URN with the same ID, `Resource.get` switches the state entry to `External: true` without deleting the physical object. Removing it later drops state tracking without calling `Delete`.
* **Read-replacement (different ID).** If the prior checkpoint had a managed resource at the same URN with a different ID, the engine reads the new external ID and marks the old managed resource `Delete: true` so cleanup deletes the previously managed object.
* **Adoption.** If a program changes an existing external URN into a normal managed resource without `import`, the engine runs a fresh `Check` and `Create` instead of updating the external record. Removing an external resource from the program drops it from state without calling `Delete`.

## 7. `destroy`

For every managed custom resource in state (in reverse dependency order), `pulumi destroy` configures each provider instance from saved state (`Configure`, skipping `CheckConfig2` and `DiffConfig`) and calls `Delete`. The engine skips `Delete` for `retainOnDelete`, external resources, components, and resources removed via `deletedWith`.

When invoked with `pulumi destroy --run-program`, the engine evaluates provider registrations normally and may call `CheckConfig2` and `DiffConfig` before `Configure`.

## 8. Resource options affecting provider RPCs

Most resource options (`parent`, `aliases`, `dependsOn`, `version`, `pluginDownloadURL`, `transformations`, `hideDiffs`) are handled inside the deployment engine. The table below covers every resource option that changes provider RPC calls or how the engine interprets their responses.

| Option | Engine behavior | Provider effect |
| :--- | :--- | :--- |
| `ignoreChanges` | On update, same, and post-import checks, resets resolvable paths in `news` to prior checked inputs before `Check` (omitted on create and non-targeted replace re-checks). Forwards paths in `DiffRequest.ignoreChanges` and `UpdateRequest.ignoreChanges`, including inverted `refresh` diffs and delete-before-replace probes using saved paths. | `Diff` MUST suppress matched paths relative to the request's `olds` and `news`. `Update` SHOULD leave ignored fields unchanged on the target platform. See [Custom resources: `Diff`](./custom-resources.md#2-diff). |
| `replaceOnChanges` | Evaluated after a successful `Diff`. If any reported diff path matches, or `["*"]` matches any `DIFF_SOME` (even pathless per [KD-22](./known-divergences.md#kd-22)) or `#initerror`, the engine promotes the step to a replacement and re-runs `Check` fresh. Persisted in state for delete-before-replace probes. | Not sent on the wire. Populate `detailedDiff` with valid property path keys to enable accurate matching. |
| `replacementTrigger` | Persisted in state. When its value changes between runs, the engine forces replacement after a single fresh `Check`, without calling `Diff`. | Provider receives a fresh `Check` followed by `Create` and `Delete`, with no preceding `Diff`. |
| `deleteBeforeReplace` | Explicit `true` or `false` overrides both `DiffResponse.deleteBeforeReplace` and any deterministic autonaming default (see [KD-24](./known-divergences.md#kd-24)). When `true`, runs delete-before-replace dependent probes and reverse-order deletes before `Create`. | `DiffResponse.deleteBeforeReplace` is advisory and may be overridden either way by the user. |
| `replaceWith` | When any URN listed in `replaceWith` is replaced, the engine forces replacement of this resource even if its inputs did not change, bypassing `Diff`. | Provider receives a forced replacement (`Check`, `Create`, and `Delete`) with no preceding `Diff`. |
| `deletedWith` | Inherited from parent unless overridden. If the target is deleted in the same operation, the engine skips calling `Delete` on this resource. If the target is replaced, the engine propagates replacement to this resource even if its inputs did not change. | Do not assume `Delete` is called when a resource is removed alongside its `deletedWith` target. |
| `retainOnDelete` | Inherited from parent unless overridden. When `true`, the engine removes the resource from state without calling `Delete`, both on `destroy` and during replacement cleanup. | Provider receives no `Delete` RPC and the external object stays live. |
| `protect` | Inherited from parent unless overridden. Blocks deletion (independent of `retainOnDelete`) and blocks replacement when both old and new states are protected, allowing unprotect-and-replace in one update. Previews still display the diff. | Enforced by the engine. Protected resources never receive `Delete` while blocked. |
| `customTimeouts` | Converts duration strings (`create`, `update`, `delete`, `read`) to numeric seconds (`double`) and sends them in `CreateRequest.timeout`, `UpdateRequest.timeout`, `DeleteRequest.timeout`, and `ReadRequest.timeout` (`0` means provider default). `Create` and `Update` use new options. `Delete` and `refresh` use saved options. The engine does not set a gRPC deadline from this field. | Providers SHOULD enforce positive `timeout` values (in seconds) on remote API and polling calls, and apply a default when `0`. |
| `additionalSecretOutputs` | Engine post-processing only. After `Create`, `Update`, or `Read` returns, the engine wraps each listed top-level output key in a `Secret` envelope before persisting to state or returning to the SDK. | Not sent on custom-resource requests. Later RPCs receive those outputs as `Secret` envelopes when `accept_secrets` is `true`. |
| `refresh_before_update` *(provider-driven)* | Returned by the provider on `Create`, `Update`, `Read`, or `ErrorResourceInitFailed` when `ProviderHandshakeRequest.supports_refresh_before_update` is `true`, and persisted in state. Triggers a selective `Read` pre-pass on the next `up` or `preview` (see [§4 `refresh`](#refresh_before_update-and-pulumi-up---refresh)). | Set `refresh_before_update: true` on every applicable response if the resource still requires pre-update freshness (a `false` response clears it). |
