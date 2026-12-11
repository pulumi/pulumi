# Engine Operations and Resource Options

While [Custom Resources](./custom-resources.md) defines each RPC in isolation, this document specifies the **end-to-end RPC sequences** the Pulumi engine executes for each CLI operation and how resource options modify those calls.

## 1. `preview`

*TODO (Phase 1): Document dry-run behavior across `Check`, `Diff`, `Create(preview=true)`, `Update(preview=true)`, `Read`, skipped `Delete`, unknown propagation, and unknown provider config short-circuiting.*

## 2. `up` (Create, Same, Update)

For each managed custom resource registered by a Pulumi program:

1. **Create (no prior state):** `Check(olds={}, old_outputs={}, news=raw)` -> `Create(preview=DryRun)`.
2. **Existing resource:** `Check(olds=old.Inputs, old_outputs=old.Outputs, news=ignoreChanges(raw))` -> `Diff(old_inputs, olds, news, ignoreChanges)`.
   * **`DIFF_NONE` (no `initErrors`):** No `Update`; `Same` persists new checked `inputs` while keeping `old.Outputs` and `old.ID`.
   * **`DIFF_SOME` (no replace) or `DIFF_NONE` with `initErrors`:** `Update(preview=DryRun)`.

## 3. Replacement (Create-Before-Delete vs. Delete-Before-Replace)

When `Diff` indicates replacement (or replacement is forced externally):

* For a non-targeted replacement, the engine calls `Check` a **second time** with empty `olds`/`old_outputs` and **raw** `news` (without `ignoreChanges` applied).
* **Create-before-delete (default when `deleteBeforeReplace` is false):** `Create(preview=DryRun)` new resource -> mark old resource pending delete -> after all steps, `Delete` old resource in reverse dependency order (skipped in `preview`).
* **Delete-before-replace (`deleteBeforeReplace` is true via `DiffResponse` or resource option):** Engine identifies transitive dependents that would also require replacement (diffing them with `Unknown` substituted for dependent inputs), deletes dependents in reverse dependency order, `Delete`s the old resource (marking it `PendingReplacement` in state until the new create succeeds), and then `Create`s the replacement.

*TODO (Phase 1): Add sequence diagrams for CBD and DBR, plus `--replace`, `taint`, and `PendingReplacement` recovery.*

## 4. `refresh`

* For each managed custom resource in state, the engine calls `Read(id=old.ID, inputs=old.Inputs, properties=old.Outputs)`.
* If `Read` returns empty `id` (`""`) or `properties == nil`, the engine marks the resource deleted from state without calling `Diff` or `Delete`.
* Otherwise (unless `UseLegacyRefreshDiff` is set or the resource is external), the engine calls `Diff` with **inverted polarity**:
  * `old_inputs = refreshed.Inputs` (or `old.Inputs` if `Read` returned nil inputs)
  * `olds = refreshed.Outputs`
  * `news = old.Inputs` (pre-refresh inputs)
  * `ignoreChanges = old.IgnoreChanges`
  The engine then inverts the returned `DiffResponse` (`ADD <-> DELETE`, `ADD_REPLACE <-> DELETE_REPLACE`) for display.
* On non-preview `refresh`, the refreshed candidate state (`id`, `inputs`, `outputs`, `initErrors`) is persisted to state even when `Diff` returns `DIFF_NONE`.

*TODO (Phase 1): Document `refresh_before_update` pre-pass and `pulumi up --refresh` (program-driven refresh).*

## 5. `import`

Pulumi has two import flows with distinct RPC sequences:

* **CLI `pulumi import`:** Calls `Read(id=importID, properties={}, inputs=nil)` -> `Check(olds=read.Inputs, news=read.Inputs, old_outputs={})`. `Diff` is **not** called; `Check` failures emit warnings only, and `CheckResponse.inputs` is not applied (see [open-questions.md](./open-questions.md#oq-11)).
* **Program-level `import` (`import` resource option):** Calls `Read(id=importID, properties={}, inputs=nil)` -> `Check(olds=read.Inputs, old_outputs=read.Outputs, news=ignoreChanges(goal.Properties))` -> `Diff(old_inputs=read.Inputs, olds=read.Outputs, news=checkedGoalInputs)`.
  * If `DIFF_NONE` (and no `initErrors`), import succeeds with no further RPCs.
  * If `DIFF_SOME` without replace (or `initErrors` from `Read`), the engine follows up with an in-place `Update`.
  * If `DIFF_SOME` requires replacement, non-preview `up` fails (preview warns).

## 6. External Resource Read (`Resource.get`)

*TODO (Phase 1): Document `ReadStep` request fields (`inputs` duplicated into `properties`), preview skip conditions (unknown ID or creating/replacing dependencies), and relinquish/adoption transitions.*

## 7. `destroy`

* For every managed custom resource in state (respecting reverse dependency order), the engine configures its provider from state (`Configure`, skipping `CheckConfig`/`DiffConfig`) and calls `Delete` (except when `Delete` is skipped for `retainOnDelete`, external resources, components, or `deletedWith`).

## 8. Resource Options Affecting Provider RPCs

*TODO (Phase 1): Document exact engine/provider contract effects of:*

* `ignoreChanges`
* `replaceOnChanges` and `replacementTrigger`
* `deleteBeforeReplace`
* `replaceWith` and `deletedWith`
* `retainOnDelete`
* `protect`
* `customTimeouts`
* `additionalSecretOutputs`
* `refresh_before_update` (provider-driven)
