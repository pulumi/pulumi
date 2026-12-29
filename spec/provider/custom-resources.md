# Custom Resources

A custom resource is uniquely identified in a Pulumi stack by its [URN](./wire-values.md#urn-grammar) and in the external platform by a provider-assigned string **ID** (opaque to the engine; empty `""` indicates the resource has not yet been created).

This document defines the per-RPC contract for custom resources (`Check`, `Diff`, `Create`, `Update`, `Read`, `Delete`, `List`). For end-to-end CLI flows (`preview`, `up`, `replace`, `refresh`, `import`, `destroy`) and resource options, see [Engine Operations and Resource Options](./operations.md).

The Go examples throughout this document come directly from the compiled, tested reference provider (`kv:index:Item`) in [refprovider/item.go](../../pkg/engine/lifecycletest/providerspec/refprovider/item.go) and are exercised against the real Pulumi deployment engine in [resource_lifecycle_test.go](../../pkg/engine/lifecycletest/providerspec/resource_lifecycle_test.go).

## Property Map Nomenclature

Proto field names have evolved over time and are inconsistent across messages. This specification uses three canonical terms:

* **Raw inputs:** Property map supplied by the Pulumi program (before `Check`).
* **Checked inputs:** Property map returned by `Check` (or output-derived `inputs` returned by `Read`). Persisted to state as `inputs` and passed as `news` / `properties` to `Diff`, `Create`, and `Update`, and as `olds` / `old_inputs` on subsequent operations.
* **Outputs (state):** Property map returned by `Create`, `Update`, or `Read`. Persisted to state as `outputs` and passed as `old_outputs` (`Check`), `olds` (`Diff`, `Update`), or `properties` (`Read`, `Delete`).

---

## 1. `Check`

`Check` validates raw inputs for a custom resource and computes any provider-defined defaults.

### Engine

* Before `Create`, `Diff`, or `Update` on a managed resource, the engine normally calls `Check` with `urn`, `name`, `type`, `olds`, `news`, `randomSeed` (32 bytes), and `old_outputs` (when `sends_old_outputs_to_check` is advertised). *(Exception: under `--continue-on-error`, when a resource depends on a failed or skipped resource, the engine skips `Check` and invokes `Create(preview=true)` or `Update(preview=true)` directly with raw goal inputs so downstream SDK code receives per-property unknowns rather than failing; any provider error falls back to fully unknown outputs.)*
* On initial create, targeted replace, recreation after eager delete, or taking ownership of an external resource, the engine sends empty `olds` (as an empty `Struct{}`, never `nil`, retained for compatibility with legacy providers), omits `old_outputs` (`nil`), and sends **raw** `news` (without `ignoreChanges` preprocessing).
* On an update/same/post-import check of an existing resource, the engine preprocesses `news` on a best-effort basis by resetting each resolvable path listed in `ignoreChanges` to its value from `old.Inputs` (invalid paths are ignored; paths that cannot be reset due to added/removed intermediate elements emit an informational diagnostic and continue), and sends `olds = old.Inputs`, `old_outputs = old.Outputs`, and the preprocessed `news`.
* If a non-targeted `Diff` determines that an existing resource must be **replaced**, the engine calls `Check` a **second time** with empty `olds`, omitted `old_outputs` (`nil`), and **raw** `news` (without `ignoreChanges` applied) so defaults and names are recomputed fresh for the replacement resource.

> [!NOTE]
> **Current engine divergence ([KD-13](./known-divergences.md#kd-13)):** Because `plugin.CheckRequest.OldOutputs` (`pkg/resource/plugin/provider.go:303`) is a non-nullable `property.Map`, `provider_plugin.go:1280` currently marshals an empty `Struct{}` instead of `nil` for `old_outputs` on create and replace. Conformance tests MUST verify `olds` presence and `old_outputs` omission directly on raw protobuf `CheckRequest` messages before any Go `property.Map` conversion.
* During `preview`, `Check` MAY send and receive `Unknown` values. During non-preview operations, the engine rejects any `Unknown` value in `CheckResponse.inputs`.
* If `CheckResponse.failures` is non-empty (except during CLI `pulumi import`, see [Operations: Import](./operations.md#5-import)), resource registration fails and no subsequent `Diff`, `Create`, or `Update` is called.

### Provider

* For a fixed provider configuration and environment, `Check` MUST be deterministic for a given `(urn, olds, news, old_outputs, randomSeed, autonaming)` tuple. Any randomness (such as autonaming suffixes) MUST be seeded from `randomSeed`.
* `Check` MUST NOT assume `old_outputs` is populated (it is omitted on create/replace and by older engines) and SHOULD treat both `nil` and an empty `Struct{}` as no prior outputs (see [KD-13](./known-divergences.md#kd-13)).
* `Check` MUST NOT perform mutating external side effects, and SHOULD avoid network I/O when validating inputs (so `preview` works even before target infrastructure exists).
* When `failures` is empty, user-facing properties in checked `inputs` MUST conform to the resource's input schema and SHOULD preserve the user's original representation unless normalizing equivalent forms. Engine-reserved `"__defaults"` is permitted; new providers SHOULD avoid inventing ad-hoc `__`-prefixed private keys.
* `Check` MUST tolerate `Unknown` values in `news` during preview without failing validation for fields whose values are unknown.
* Input validation errors MUST be reported in `CheckResponse.failures` rather than raw gRPC errors, with `property` set to either a valid `PropertyPath` string (using bracket notation such as `["a.b"]` for literal dotted keys) or `""` for resource-wide validation failures. Providers MUST NOT include secret values in plaintext in `CheckFailure.reason` (see [Wire Values: Secrets](./wire-values.md#secrets)). When rendering diagnostics, the engine MUST parse `CheckFailure.property` as a `PropertyPath` first, propagate secrecy from any secret ancestor (rendering `[secret]`), and fall back gracefully on unparseable legacy labels.

> [!NOTE]
> **Current engine divergence ([KD-11](./known-divergences.md#kd-11)):** `issueCheckFailures` (`step_generator.go:3227-3231`) currently indexes `inputs[failure.Property]` as a top-level map key instead of parsing `PropertyPath`, so nested paths do not resolve their input value when rendering diagnostics.

### Autonaming (`CheckRequest.autonaming`)

*TODO (Phase 1.5): Document `supports_autonaming_configuration` handshake gating, `PROPOSE` / `ENFORCE` / `DISABLE` modes, interaction with `DeleteBeforeReplace`, and warning diagnostics when unsupported.*

### Example

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/item.go#check -->
```go
func (p *Provider) Check(
	_ context.Context, req *pulumirpc.CheckRequest,
) (*pulumirpc.CheckResponse, error) {
	news, err := propertyrpc.Unmarshal(req.GetNews())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding inputs: %v", err)
	}
	olds, err := propertyrpc.Unmarshal(req.GetOlds())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding old inputs: %v", err)
	}

	checked := news.AsMap()
	var failures []*pulumirpc.CheckFailure

	// Validate required "value" property while tolerating Unknown during preview.
	if val, ok := checked["value"]; !ok || val.IsNull() {
		failures = append(failures, &pulumirpc.CheckFailure{
			Property: "value",
			Reason:   `missing required property "value"`,
		})
	} else if !validateKnownString(val) {
		failures = append(failures, &pulumirpc.CheckFailure{
			Property: "value",
			Reason:   `"value" must be a string`,
		})
	}

	// Deterministically default "key" when omitted: preserve prior checked key on updates,
	// or derive a deterministic suffix from randomSeed on creates and replacements.
	if k, ok := checked["key"]; !ok || k.IsNull() {
		if oldKey, hadOld := olds.GetOk("key"); hadOld && oldKey.IsString() {
			checked["key"] = oldKey
		} else {
			suffix := hex.EncodeToString(req.GetRandomSeed())
			if len(suffix) > 8 {
				suffix = suffix[:8]
			}
			checked["key"] = property.New(fmt.Sprintf("%s-%s", req.GetName(), suffix))
		}
	} else if !validateKnownString(k) {
		failures = append(failures, &pulumirpc.CheckFailure{
			Property: "key",
			Reason:   `"key" must be a string`,
		})
	}

	// Validate optional "tag" (string) and "content" (Asset) when present and non-null.
	if tag, ok := checked["tag"]; ok && !tag.IsNull() && !validateKnownString(tag) {
		failures = append(failures, &pulumirpc.CheckFailure{
			Property: "tag",
			Reason:   `"tag" must be a string`,
		})
	}
	if content, ok := checked["content"]; ok && !content.IsNull() && !content.IsComputed() && !content.IsAsset() {
		failures = append(failures, &pulumirpc.CheckFailure{
			Property: "content",
			Reason:   `"content" must be an Asset`,
		})
	}

	return &pulumirpc.CheckResponse{
		Inputs:   propertyrpc.Marshal(property.NewMap(checked)),
		Failures: failures,
	}, nil
}
```

---

## 2. `Diff`

`Diff` computes whether an existing resource's live state matches desired checked inputs and, if not, whether reconciliation requires an in-place `Update` or a `Replace`.

### Engine

* The engine calls `Diff` with `id`, `urn`, `name`, `type`, `old_inputs` (last checked inputs), `olds` (last persisted outputs), `news` (new checked inputs), and `ignoreChanges`. Asset/archive contents in `old_inputs`, `olds`, and `news` are elided to their hashes (see [Assets, Archives, and Content Elision](./wire-values.md#assets-archives-and-content-elision)).
* The engine short-circuits without calling `Diff` when replacement is forced externally (for example `--replace`, tainted resource, `replacementTrigger`, `replaceWith`, `deletedWith`, or a provider change whose `DiffConfig` requires replacement).
* When `DiffResponse.hasDetailedDiff` is `false`, the engine ignores `DiffResponse.detailedDiff` and relies on `changes`, `diffs`, and `replaces`. For v1 compatibility with existing providers, the engine's `DiffResponse` decoder remains tolerant (mapping unrecognized `PropertyDiff.Kind` values to `UPDATE` rather than rejecting inconsistent `DiffResponse`s, and consistently ignoring inconsistent replacement markers when `changes == DIFF_NONE` across both ordinary planning and delete-before-replace probes); the four invariants below are strict Provider obligations for new providers and conformance tests (see [KD-15](./known-divergences.md#kd-15), and [Legacy Compatibility](./legacy-compatibility.md#5-diff_unknown-fallback) for `DIFF_UNKNOWN`).
* The engine treats the resource as requiring **replacement** if `replaces` is non-empty OR any entry in `detailedDiff` (when `hasDetailedDiff` is `true`) has a `*_REPLACE` kind (`ADD_REPLACE`, `UPDATE_REPLACE`, `DELETE_REPLACE`), or if a changed key/path matches the user's `replaceOnChanges` option (with wildcard `replaceOnChanges: ["*"]` promoting any `DIFF_SOME`—even if `diffs` and `detailedDiff` are empty—as well as `#initerror`; see [KD-22](./known-divergences.md#kd-22)).
* On `DIFF_NONE` (with no `initErrors`), the engine skips `Update` and emits a `Same` step. Even on `DIFF_NONE`, the engine **rewrites `inputs` in state** to the newly checked `news` while preserving `old.Outputs` and `old.ID`.
* On `DIFF_NONE` when the existing resource has persisted `initErrors`, the engine emits an `Update` step to retry/complete initialization (or a **replacement** if `replaceOnChanges` matches `#initerror`).

### Provider

* Modern providers MUST return `DIFF_NONE` or `DIFF_SOME` (never `DIFF_UNKNOWN`) and SHOULD set `hasDetailedDiff: true` with a populated `detailedDiff` map.
* When returning `DIFF_NONE`, `diffs`, `replaces`, and `detailedDiff` MUST be empty.
* `DiffResponse` MUST satisfy the four protocol invariants from `provider.proto` (`diffs` and `replaces` predate `detailedDiff` and are kept populated alongside it for v1 compatibility with pre-`detailedDiff` consumers):
  1. When `hasDetailedDiff` is `true`, for each top-level key in `diffs`, there is at least one matching property path starting at that key in `detailedDiff`.
  2. When `hasDetailedDiff` is `true`, for each entry in `detailedDiff`, its top-level property name is present in `diffs`.
  3. `diffs` MUST NOT contain duplicates.
  4. `detailedDiff` keys MUST be valid `PropertyPath` strings with no duplicates.
* `Diff` MUST return `DIFF_NONE` when `news` is physically or logically equivalent to the resource's prior inputs/state (idempotence: running `up` twice with the same program must produce no diff on the second run).
* `Diff` MUST mark a change as `*_REPLACE` (or include it in `replaces`) whenever the change cannot safely be applied in place—whether due to underlying platform immutability (including changes to nested descendants of an immutable property) or because the provider does not implement in-place updates for that property. When an immutable property (or a parent object containing an immutable child) becomes `Unknown` in `news` (during `preview` or a delete-before-replace dependent probe), `Diff` SHOULD conservatively report `*_REPLACE` so previews never understate a replacement and delete-before-replace deletes dependents in the right order. When secretness is purely Pulumi state metadata (not an upstream platform distinction), toggling secrecy on an unchanged physical value MUST NOT trigger replacement (emit an in-place `UPDATE` if derived outputs need re-marking, or `DIFF_NONE` otherwise). Providers whose target platform itself distinguishes secret vs. non-secret storage (for example, marking upstream items encrypted vs. plaintext) MAY report a diff when secretness changes.
* `Diff` MUST set `deleteBeforeReplace: true` whenever creating a replacement before deleting the original would conflict (for example, a user-specified unique name).
* `Diff` MUST tolerate `Unknown` values in `news` during preview (and during delete-before-replace dependent diffing, where the engine substitutes `Unknown` for inputs depending on a replacing resource) and MUST NOT perform mutating side effects.
* `Diff` MUST independently honor `DiffRequest.ignoreChanges` using ordinary request-relative semantics—suppressing matched paths without copying `olds` outputs into inputs—including during inverted managed `refresh` diffs where the engine skips pre-`Check` input resetting and owns inverting the returned `DiffResponse`.

### Example

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/item.go#diff -->
```go
func (p *Provider) Diff(
	_ context.Context, req *pulumirpc.DiffRequest,
) (*pulumirpc.DiffResponse, error) {
	olds, err := propertyrpc.Unmarshal(req.GetOlds())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding old state: %v", err)
	}
	news, err := propertyrpc.Unmarshal(req.GetNews())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding new inputs: %v", err)
	}

	detailed := map[string]*pulumirpc.PropertyDiff{}
	var diffs, replaces []string

	for _, prop := range []string{"key", "value", "tag", "content"} {
		// kv:index:Item has flat top-level keys; providers with nested schemas should parse PropertyPath.
		if slices.Contains(req.GetIgnoreChanges(), prop) {
			continue
		}
		oldVal, hasOld := olds.GetOk(prop)
		newVal, hasNew := news.GetOk(prop)
		if !hasOld && !hasNew {
			continue
		}
		if hasOld && hasNew && !newVal.IsComputed() {
			if prop == "content" && assetsEqual(oldVal, newVal) {
				continue
			}
			if prop != "content" && oldVal.Equals(newVal) {
				continue
			}
		}

		// "key" is immutable on the backend and requires replacement when its physical value
		// changes; a secret-annotation-only toggle on the same key updates in place.
		isReplace := prop == "key" &&
			(!hasOld || !hasNew || !oldVal.WithSecret(false).Equals(newVal.WithSecret(false)))
		kind := propertyDiffKind(hasOld, hasNew, isReplace)
		detailed[prop] = &pulumirpc.PropertyDiff{Kind: kind}
		diffs = append(diffs, prop)
		if isReplace {
			replaces = append(replaces, prop)
		}
	}

	sort.Strings(diffs)
	sort.Strings(replaces)
	changes := pulumirpc.DiffResponse_DIFF_NONE
	if len(diffs) > 0 {
		changes = pulumirpc.DiffResponse_DIFF_SOME
	}
	return &pulumirpc.DiffResponse{
		Changes:         changes,
		Diffs:           diffs,
		Replaces:        replaces,
		HasDetailedDiff: true,
		DetailedDiff:    detailed,
	}, nil
}
```

---

## 3. `Create`

`Create` provisions a new custom resource (or computes a hypothetical preview state when `preview: true`).

### Engine

* The engine calls `Create` with `urn`, `name`, `type`, `properties` (checked inputs from `Check`, except during `--continue-on-error` skipped-step dry runs where `Create(preview=true)` MAY receive raw unchecked goal inputs even during a non-preview `up`), `timeout` (seconds; `0` means provider default), and `preview`.
* When `preview: false`, `properties` is guaranteed to contain no `Unknown` values, and the engine MUST reject empty `CreateResponse.id` or any `Unknown` value in `CreateResponse.properties`.
* When `preview: true`, `properties` MAY contain `Unknown` values (and, under `--continue-on-error` skipped-step dry runs, raw unchecked inputs; any error returned falls back to fully unknown outputs), the engine MUST ignore `CreateResponse.id`, and `CreateResponse.properties` MAY contain `Unknown` values.

> [!NOTE]
> **Current engine divergence ([KD-10](./known-divergences.md#kd-10)):** `provider_plugin.go:1519` and `step.go:518` currently assign any non-empty `CreateResponse.id` to `s.new.ID` even during preview (only skipping the empty-ID error check), allowing a preview ID to leak into registration responses (`source_eval.go:3445`).
* **Partial initialization (`ErrorResourceInitFailed`) & recovery retries:** If `Create` returns a gRPC error carrying `pulumirpc.ErrorResourceInitFailed` detail with a **non-empty `id`**, the engine persists the resource into state with `id = detail.id`, `inputs = new.Inputs`, `outputs = detail.properties`, and `initErrors = detail.reasons`, and fails the step. (`detail.inputs` is ignored.) If an `OnError` hook retries a partially initialized `Create` via `Update` and that recovery `Update` fails terminally (or hits the retry cap), the engine MUST still fail the step and MUST retain the last usable managed partial state carrying `id` and `initErrors` (recording a pending operation carrying `id` only if the retry outcome itself was transport-ambiguous; see [KD-18](./known-divergences.md#kd-18)). If `detail.id` is empty on a non-preview create over gRPC, the engine treats it as a hard failure with zero pending operations and persists nothing.

### Provider

* When `preview: true`, `Create` MUST NOT create or mutate any external resource, MUST NOT return `ErrorResourceInitFailed`, and MUST leave `CreateResponse.id` empty (`""`) so placeholder IDs cannot leak downstream (any predictable fields belong in `CreateResponse.properties`). It MUST return a best-effort predicted state `properties` using `Unknown` for any output whose value cannot be guaranteed to match an actual create, and MUST tolerate raw unchecked inputs (without `Check` defaults) without panicking (returning a gRPC error is safe when prediction is impossible).
* When `preview: false`, `Create` MUST return a non-empty `id` and fully known `properties` (no `Unknown` values).
* **Ownership collision:** For independently owned resources, `Create` SHOULD fail if an object with the same external identity already exists rather than silently adopting/upserting it (so a logical rename without an alias cannot adopt an object right before the old `Delete` destroys it). Any resource that intentionally supports adoption or shared ownership SHOULD document how callers opt in and how `Delete` interacts with other owners.
* **Atomicity vs. partial state:**
  * If creation fails *before* any external object exists (a definitive pre-creation failure), `Create` MUST return a normal gRPC error (without `ErrorResourceInitFailed`), guaranteeing nothing was created.
  * If the external object *was* created but a subsequent step (such as readiness polling or attaching secondary configuration) failed or timed out, `Create` MUST return a gRPC error with `ErrorResourceInitFailed` containing the created `id`, the known partial `properties`, and at least one non-empty human-readable string in `reasons`, leaving enough state for a subsequent `Update` or `Delete` to recover.

> [!NOTE]
> **Current engine & proto divergence ([KD-05](./known-divergences.md#kd-05), [KD-16](./known-divergences.md#kd-16), [KD-18](./known-divergences.md#kd-18)):** `proto/pulumi/provider.proto` comments currently permit `ErrorResourceInitFailed` while simultaneously stating that any errored `Create` must not have created the resource (`KD-16`); `provider_plugin.go` currently drops `StatusUnknown` on ordinary `Internal`/`DataLoss`/`Unknown` `Create` errors (`KD-05`); and `CreateStep.Apply` currently drops the captured partial `id` when an `OnError` recovery `Update` fails with an ordinary error or exhausts retries (`KD-18`).

### Example

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/item.go#create -->
```go
func (p *Provider) Create(
	_ context.Context, req *pulumirpc.CreateRequest,
) (*pulumirpc.CreateResponse, error) {
	props, err := propertyrpc.Unmarshal(req.GetProperties())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding create properties: %v", err)
	}

	ns := p.Namespace()
	out := props.AsMap()
	out["namespace"] = property.New(ns)

	// During preview, do not mutate external state; return Unknown for server-computed fields.
	if req.GetPreview() {
		out["etag"] = property.New(property.Computed)
		return &pulumirpc.CreateResponse{
			Properties: propertyrpc.Marshal(property.NewMap(out)),
		}, nil
	}

	p.store.mu.Lock()
	p.store.next++
	id := fmt.Sprintf("%s/item-%d", ns, p.store.next)
	rec := recordFromProps(ns, props, "etag-1")
	if p.store.items[ns] == nil {
		p.store.items[ns] = map[string]ItemRecord{}
	}
	p.store.items[ns][id] = rec
	p.store.mu.Unlock()

	out["etag"] = property.New(rec.ETag)

	// Simulate an object that was created on the platform but failed a post-create readiness check.
	if rec.Value == "fail-init" {
		st, detailErr := status.New(codes.Unknown, "resource initialization failed").WithDetails(
			&pulumirpc.ErrorResourceInitFailed{
				Id:         id,
				Properties: propertyrpc.Marshal(property.NewMap(out)),
				Reasons:    []string{"item did not become ready after creation"},
			},
		)
		if detailErr != nil {
			return nil, detailErr
		}
		return nil, st.Err()
	}

	return &pulumirpc.CreateResponse{
		Id:         id,
		Properties: propertyrpc.Marshal(property.NewMap(out)),
	}, nil
}
```

---

## 4. `Update`

`Update` mutates an existing custom resource in place (or predicts the resulting outputs when `preview: true`).

### Engine

* The engine calls `Update` with `id`, `urn`, `name`, `type`, `old_inputs` (prior checked inputs), `olds` (prior persisted outputs), `news` (new checked inputs, except during `--continue-on-error` skipped-step dry runs where `Update(preview=true)` MAY receive raw unchecked goal inputs even during a non-preview `up`, with any returned error falling back to fully unknown outputs), `timeout`, `ignoreChanges`, and `preview`. Asset and archive contents are elided in `old_inputs` and `olds` (NOT in `news`), and echoed elided assets/archives in `UpdateResponse.properties` are restored by hash (see [Wire Values: Assets and Archives](./wire-values.md#assets-archives-and-content-elision) and [KD-12](./known-divergences.md#kd-12) for the current `Archive` restoration bug).
* When `preview: false`, `news` contains no `Unknown` values and the engine rejects any `Unknown` in `UpdateResponse.properties`.
* **Partial failure (`ErrorResourceInitFailed`) & recovery retries:** If `Update` returns a gRPC error carrying `ErrorResourceInitFailed`, the engine persists `old.Inputs` (reverting `new.Inputs` to `old.Inputs` so the next update still attempts to converge), `outputs = detail.properties`, and `initErrors = detail.reasons`, and fails the step. If an `OnError` hook retries the `Update` in the same step and that retry succeeds, the engine MUST persist the successful inputs/outputs and clear superseded `initErrors` from earlier attempts (leaving attempt history only in hook/diagnostic logs; see [KD-20](./known-divergences.md#kd-20)).

### Provider

* `Update` MUST NOT change the resource's ID.
* When `preview: true`, `Update` MUST NOT mutate external state, MUST NOT return `ErrorResourceInitFailed`, MUST mark uncomputable outputs as `Unknown`, and MUST tolerate raw unchecked inputs (without `Check` defaults) during `--continue-on-error` dry runs without panicking (returning a gRPC error is safe when prediction is impossible).
* When `preview: false`, `Update` MUST return fully known `properties`.
* `Update` SHOULD honor `UpdateRequest.ignoreChanges` (avoiding mutating ignored fields on the target platform when constructing a patch). General drift detection belongs in `Read`/`refresh`, so `Update` SHOULD NOT read live state from the platform when `olds` and `news` are sufficient; however, when `ignoreChanges` is non-empty and the target API only supports full-object writes (`PUT`), `Update` MAY read live state from the target platform specifically to preserve the ignored fields rather than overwriting them.
* On partial mutation or readiness failure, `Update` SHOULD return `ErrorResourceInitFailed` with the accepted partial `properties` and at least one non-empty string in `reasons`.

### Example

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/item.go#update -->
```go
func (p *Provider) Update(
	_ context.Context, req *pulumirpc.UpdateRequest,
) (*pulumirpc.UpdateResponse, error) {
	news, err := propertyrpc.Unmarshal(req.GetNews())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding update inputs: %v", err)
	}

	ns := p.Namespace()
	out := news.AsMap()
	out["namespace"] = property.New(ns)

	if req.GetPreview() {
		out["etag"] = property.New(property.Computed)
		return &pulumirpc.UpdateResponse{
			Properties: propertyrpc.Marshal(property.NewMap(out)),
		}, nil
	}

	etag := computeETag(news)
	rec := recordFromProps(ns, news, etag)

	p.store.mu.Lock()
	if p.store.items[ns] == nil {
		p.store.items[ns] = map[string]ItemRecord{}
	}
	p.store.items[ns][req.GetId()] = rec
	p.store.mu.Unlock()

	out["etag"] = property.New(etag)
	return &pulumirpc.UpdateResponse{
		Properties: propertyrpc.Marshal(property.NewMap(out)),
	}, nil
}
```

---

## 5. `Read`

`Read` fetches live state (and optionally output-derived inputs) for a resource. The engine calls `Read` in **three distinct contexts** with meaningfully different request fields and empty-ID rules:

| Context | `id` | `properties` (`State`) | `inputs` | Empty `ReadResponse.id` | `ReadResponse.properties == nil` | `ErrorResourceInitFailed` (with valid partial state) |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **Refresh** (`pulumi refresh`) | `old.ID` | `old.Outputs` (assets elided) | `old.Inputs` (assets elided; `nil` if empty) | **Marks resource deleted** (even if `properties` non-nil) | Marks resource deleted | Converted to **warning**, persists `initErrors`, refresh **succeeds** |
| **Import** (CLI & program `import`) | `importID` | Empty `Struct{}` | `nil` (omitted) | Falls back to `importID` (NOT deleted) | Fails (`"does not exist"`) | Emits **warning**, persists `initErrors`, import **succeeds** |
| **External Read** (`Resource.get`) | `goal.ID` | `goal.Properties` (duplicated from inputs) | `goal.Properties` (`nil` if empty) | Retains `goal.ID` (NOT deleted) | Fails (`"does not exist"`) | Records `initErrors`, returns partial failure |

> [!NOTE]
> **Current engine divergence ([KD-02](./known-divergences.md#kd-02)):** `ImportStep.Apply` (`step.go:2198-2219`) currently persists `initErrors` and succeeds without emitting a warning diagnostic.
>
> **Non-deployment callers:** The matrix above covers the three deployment engine `Read` steps. Non-deployment callers (`ExistsResource` existence probes and stateless `pulumi do` commands) also invoke `Read` with narrower request shapes (for example, `ExistsResource` currently interprets empty `ReadResponse.properties` rather than an explicit unknown signal); providers implementing the contract below work cleanly for all callers.

### Engine

* `Read` has no `preview` flag; the engine calls `Read` identically during `preview` and non-preview operations, except for external `Read` which skips the RPC when the ID is the `Unknown` sentinel (unconditionally) or, during `preview`, when any registered dependency of the resource (including `dependsOn`) is being newly created or replaced in the same operation.
* For v1 compatibility with existing providers, external `Read` (`Resource.get`) duplicates `goal.Properties` into both `inputs` and `properties`, and the engine retains the three-context empty-ID compatibility matrix above.
* The engine rejects any `Unknown` value in `ReadResponse.properties` or `ReadResponse.inputs`, and restores elided asset/archive contents from prior state/inputs by hash (note that ID-only `Import` has no prior state/inputs to restore from, and see [KD-12](./known-divergences.md#kd-12) for the current `Archive` restoration bug).
* During `Import`, if `ReadResponse.inputs` is `nil`, the engine fails with `"provider does not support importing resources"`.

### Provider

* `Read` MUST NOT mutate external state and MUST return fully known `properties` and `inputs` (no `Unknown` values).
* To indicate that the resource no longer exists in the external platform, `Read` MUST return an empty `id` (`""`) AND omit `properties` (`nil`). When the resource exists, `Read` MUST return a canonical non-empty `id` and present `properties` (even an empty `Struct{}`).
* Providers MUST NOT infer whether a `Read` call is a `refresh` vs. an external `Read` (`Resource.get`) solely from `ReadRequest.properties` being populated.
* For any importable resource, `Read` MUST be able to locate the resource from `id` alone (with empty `properties` and absent `inputs`) and MUST return both `properties` (outputs) and present `inputs` (even an empty `Struct{}`, in a form valid as `Check` output so a subsequent `Check -> Diff` shows `DIFF_NONE`).
* When returning `ErrorResourceInitFailed` from `Read`, a provider MUST populate a non-empty `id`, non-nil `properties`, and at least one non-empty string in `reasons` (plus non-nil `inputs` when importing; `ErrorResourceInitFailed.inputs` is `Read`-only and ignored by `Create`/`Update`). Returning `ErrorResourceInitFailed` with an empty `id` or `nil` `properties` is malformed (use the not-found response or a normal gRPC error instead). Because a successful (OK) `Read` clears persisted `initErrors`, any provider that uses `ErrorResourceInitFailed` (especially alongside `refresh_before_update`) MUST continue returning `ErrorResourceInitFailed` from `Read` while the resource remains uninitialized.

### Example

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/item.go#read -->
```go
func (p *Provider) Read(
	_ context.Context, req *pulumirpc.ReadRequest,
) (*pulumirpc.ReadResponse, error) {
	ns := p.Namespace()
	p.store.mu.Lock()
	rec, ok := p.store.items[ns][req.GetId()]
	p.store.mu.Unlock()

	// Signal "not found" by returning both an empty ID and nil properties.
	if !ok {
		return &pulumirpc.ReadResponse{Id: ""}, nil
	}

	valProp := property.New(rec.Value).WithSecret(rec.ValueSecret)
	inputs := map[string]property.Value{
		"key":   property.New(rec.Key).WithSecret(rec.KeySecret),
		"value": valProp,
	}
	if rec.HasTag {
		var tagProp property.Value
		if rec.TagNull {
			tagProp = property.Value{}.WithSecret(rec.TagSecret)
		} else {
			tagProp = property.New(rec.Tag).WithSecret(rec.TagSecret)
		}
		inputs["tag"] = tagProp
	}
	if rec.ContentHash != "" {
		// Return the elided Asset envelope by hash; the engine restores literal
		// asset contents from prior state when the hash matches (real providers
		// returning newly imported or out-of-band changed content emit a full Asset).
		inputs["content"] = property.New(&asset.Asset{Hash: rec.ContentHash}).WithSecret(rec.ContentSecret)
	}

	outputs := make(map[string]property.Value, len(inputs)+2)
	maps.Copy(outputs, inputs)
	outputs["namespace"] = property.New(rec.Namespace)
	outputs["etag"] = property.New(rec.ETag)

	return &pulumirpc.ReadResponse{
		Id:         req.GetId(),
		Inputs:     propertyrpc.Marshal(property.NewMap(inputs)),
		Properties: propertyrpc.Marshal(property.NewMap(outputs)),
	}, nil
}
```

---

## 6. `Delete`

`Delete` destroys an existing custom resource in the external platform.

### Engine

* The engine calls `Delete` with `id`, `urn`, `name`, `type`, `old_inputs` (last checked inputs), `properties` (last persisted outputs), and `timeout`. Asset contents in both `old_inputs` and `properties` are elided to hashes.
* The engine MUST NOT call `Delete` during `preview`, or for external resources, component resources, resources with `retainOnDelete: true`, or resources deleted transitively via `deletedWith` when their parent target is also deleted.
* The engine does not parse `ErrorResourceInitFailed` on `Delete` errors; unless recovered by an `OnError` retry hook, any non-nil gRPC error fails the delete and keeps the resource in state as a safe recovery assumption (resolved by idempotent retry or `refresh`).

### Provider

* `Delete` MUST be idempotent: if the external resource is authoritatively confirmed absent ("not found"), `Delete` MUST succeed rather than fail.
* `Delete` MUST return an error whenever deletion fails or its outcome is uncertain (for example, timeout or ambiguous remote status), and MUST NOT mutate or delete the external object on definitive pre-deletion rejections (such as validation or permission errors).

### Example

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/item.go#delete -->
```go
func (p *Provider) Delete(
	_ context.Context, req *pulumirpc.DeleteRequest,
) (*emptypb.Empty, error) {
	ns := p.Namespace()
	p.store.mu.Lock()
	// Deleting a resource that is already absent is a no-op (idempotent).
	delete(p.store.items[ns], req.GetId())
	p.store.mu.Unlock()
	return &emptypb.Empty{}, nil
}
```

---

## 7. `List`

`List` streams importable resource identifiers of a given resource type token in pages.

### Engine

* *TODO (Phase 1.5): Document `ListRequest` fields (`token`, `query`, `limit`, `page_size`, `continuation_token`), wire filtering options (`KeepSecrets`, `KeepResources`, `RejectNonUTF8`), streaming order validation, and `Unimplemented` handling.*

### Provider

* *TODO (Phase 1.5): Document stream ordering (`Computed` alone vs. zero or more `Result` items followed optionally by `Continuation`), `page_size` and `limit` semantics, importable `id` contract, and unknown `query` handling.*

### Example

*TODO (Phase 1.5): Embed `List` from `refprovider/item.go`.*

---

## 8. Error and Partial Initialization Semantics

*TODO (Phase 1.5): Consolidate gRPC status code mapping (`Internal`/`DataLoss`/`Unknown` -> `StatusUnknown` vs. `StatusOK`), `ErrorResourceInitFailed` across `Create`/`Update`/`Read`/`Delete`, and `ErrorResourceAwaitFailed`.*
