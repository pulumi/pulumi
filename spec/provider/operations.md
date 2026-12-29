# Engine Operations and Resource Options

While [Custom Resources](./custom-resources.md) defines each RPC in isolation, this document specifies the **end-to-end RPC sequences** the Pulumi engine executes for each CLI operation and how resource options modify those calls.

## 1. `preview`

*TODO (Phase 1.5): Document dry-run behavior across `Check`, `Diff`, `Create(preview=true)`, `Update(preview=true)`, `Read`, skipped `Delete`, unknown propagation, and unknown provider config short-circuiting.*

## 2. `up` (Create, Same, Update)

For each managed custom resource registered by a Pulumi program:

1. **Create (no prior state):** `Check(olds={}, old_outputs=nil, news=raw)` -> `Create(preview=DryRun)` (see [KD-13](./known-divergences.md#kd-13) for the current empty-`Struct{}` divergence on `old_outputs`).
2. **Existing resource:** `Check(olds=old.Inputs, old_outputs=old.Outputs, news=ignoreChanges(raw))` -> `Diff(old_inputs, olds, news, ignoreChanges)`.
   * **`DIFF_NONE` (no `initErrors`):** No `Update`; `Same` intentionally persists the newly checked `inputs` (`DIFF_NONE` indicates semantic equivalence, not byte equality) while keeping `old.Outputs` and `old.ID`. For provider resources, `Same` configures the live provider with `old.Inputs` while persisting `new.Inputs` as the next deployment's baseline.
   * **`DIFF_SOME` (no replace) or `DIFF_NONE` with `initErrors`:** `Update(preview=DryRun)` (unless `replaceOnChanges` matches `#initerror`—or `replaceOnChanges: ["*"]` matches any `DIFF_SOME`, even if `diffs`/`detailedDiff` are empty; see [KD-22](./known-divergences.md#kd-22)—which triggers replacement instead).
   * **`OnError` hooks:** When `Create`, `Update`, or `Delete` fails, an attached `OnError` resource hook may instruct the engine to retry the step before it terminally fails (retrying a partially initialized `Create` invokes `Update`). If a recovery `Update` fails terminally or exhausts retries after a partial `Create`, the engine MUST preserve the last usable managed partial state carrying `id` and `initErrors` (or a pending op carrying `id` on transport ambiguity; see [KD-18](./known-divergences.md#kd-18)). If a retried `Update` succeeds after an earlier partial failure in the same step, the engine MUST clear superseded `initErrors` (see [KD-20](./known-divergences.md#kd-20)).

## 3. Replacement (Create-Before-Delete vs. Delete-Before-Replace)

When `Diff` indicates replacement (or replacement is forced externally):

* For a non-targeted replacement, the engine calls `Check` a **second time** with empty `olds`, omitted `old_outputs` (`nil`), and **raw** `news` (without `ignoreChanges` applied).
* **Create-before-delete (default when `deleteBeforeReplace` is false):** `Create(preview=DryRun)` new resource -> mark old resource pending delete -> after all steps, `Delete` old resource in reverse dependency order (skipped in `preview`).
* **Delete-before-replace (`deleteBeforeReplace` is `true`):** The provider's `DiffResponse.deleteBeforeReplace` value selects DBR by default, unless the user explicitly sets the `deleteBeforeReplace` resource option (`true` or `false`), which **overrides** the provider's recommendation. When DBR is selected, the engine identifies unvisited transitive dependents that would also require replacement (diffing them with `Unknown` substituted for dependent inputs), deletes those scheduled dependents in reverse dependency order, `Delete`s the old resource (marking it `PendingReplacement` in state until the new create succeeds), and then `Create`s the replacement. *(Note: current v1 ordering guarantees reverse dependency order within the scheduled delete chain, not a global wait across unrelated in-flight steps; see [KD-23](./known-divergences.md#kd-23).)*

*TODO (Phase 1.5): Add sequence diagrams for CBD and DBR, plus `--replace`, `taint`, and `PendingReplacement` recovery.*

## 4. `refresh`

* For each managed custom resource in state (skipping `PendingReplacement` resources as well as provider and component resources), the engine calls `Read(id=old.ID, inputs=old.Inputs, properties=old.Outputs)`.
* If `Read` returns empty `id` (`""`) or `properties == nil`, the engine marks the resource deleted from state without calling `Diff` or `Delete`.
* Otherwise (unless `UseLegacyRefreshDiff` is set or the resource is external), the v1 engine performs a desired-state refresh diff by calling `Diff` with **inverted polarity**:
  * `old_inputs = refreshed.Inputs` (or `old.Inputs` if `Read` returned nil inputs)
  * `olds = refreshed.Outputs`
  * `news = old.Inputs` (pre-refresh inputs)
  * `ignoreChanges = old.IgnoreChanges`
  Providers honor `ignoreChanges` using standard request-relative semantics without detecting refresh; the engine owns inverting the returned `DiffResponse` (`ADD <-> DELETE`, `ADD_REPLACE <-> DELETE_REPLACE`) for display.
* On non-preview `refresh`, the refreshed candidate state (`id`, `inputs`, `outputs`, `initErrors`) is persisted to state even when `Diff` returns `DIFF_NONE`. Passing `--run-program` without `--refresh` MUST NOT silently suppress provider-requested `refresh_before_update` (see [KD-21](./known-divergences.md#kd-21)).

*TODO (Phase 1.5): Document `refresh_before_update` pre-pass and `pulumi up --refresh` (program-driven refresh).*

## 5. `import`

Pulumi intentionally has two import flows with distinct RPC sequences (CLI adoption vs. program reconciliation):

* **CLI `pulumi import`:** For standard ID-only imports, calls `Read(id=importID, properties={}, inputs=nil)` -> `Check(olds=read.Inputs, news=read.Inputs, old_outputs=nil)` (no prior outputs; see [KD-13](./known-divergences.md#kd-13) for the current empty-`Struct{}` wire divergence). If the import file supplies full resource outputs, `Read` is skipped; if it supplies inputs, those inputs are merged into `read.Inputs` before `Check`. `Diff` is intentionally **not** called; `Check` failures emit warnings only, and `CheckResponse.inputs` is not applied (see [KD-03](./known-divergences.md#kd-03) for two separate CLI import engine regressions).
* **Program-level `import` (`import` resource option):** Calls `Read(id=importID, properties={}, inputs=nil)` -> `Check(olds=read.Inputs, old_outputs=read.Outputs, news=ignoreChanges(goal.Properties))` -> `Diff(old_inputs=read.Inputs, olds=read.Outputs, news=checkedGoalInputs)`.
  * If `DIFF_NONE` (and no `initErrors`), import succeeds with no further RPCs.
  * If `DIFF_SOME` requires replacement — including when `initErrors` from `Read` triggers replacement because `replaceOnChanges` matches `#initerror` — non-preview `up` fails (preview warns), because a resource specifying `import` cannot be replaced.
  * Otherwise, if `DIFF_SOME` without replace (or `initErrors` from `Read`), the engine follows up with an in-place `Update`.

## 6. External Resource Read (`Resource.get`)

*TODO (Phase 1.5): Document `ReadStep` request fields (`inputs` duplicated into `properties`), preview skip conditions (unknown ID or creating/replacing dependencies), and relinquish/adoption transitions.*

## 7. `destroy`

* For every managed custom resource in state (respecting reverse dependency order), standard `pulumi destroy` configures each provider instance from state (`Configure`, skipping `CheckConfig2`/`DiffConfig`) and calls `Delete` (except when `Delete` is skipped for `retainOnDelete`, external resources, components, or `deletedWith`). When invoked with `pulumi destroy --run-program`, the engine evaluates provider registrations normally and may invoke `CheckConfig2`/`DiffConfig` before configuring providers.

## 8. Resource Options Affecting Provider RPCs

*TODO (Phase 1.5): Document exact engine/provider contract effects of:*

* `ignoreChanges`
* `replaceOnChanges` and `replacementTrigger`
* `deleteBeforeReplace`
* `replaceWith` and `deletedWith`
* `retainOnDelete`
* `protect`
* `customTimeouts`
* `additionalSecretOutputs`
* `refresh_before_update` (provider-driven)
