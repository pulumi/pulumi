# Custom resources

A custom resource has two identifiers: a [URN](./wire-values.md#urn-grammar) inside the Pulumi stack, and a provider-assigned string **ID** in the external platform. The engine treats the ID as opaque. An empty ID (`""`) means the resource has not been created yet.

This chapter specifies the per-RPC contract for custom resources: `Check`, `Diff`, `Create`, `Update`, `Read`, `Delete`, and `List`. For end-to-end CLI flows (`preview`, `up`, `replace`, `refresh`, `import`, `destroy`) and resource options, see [Engine operations and resource options](./operations.md).

The Go examples in this chapter come from the reference provider (`kv:index:Item`) in [refprovider/item.go](../../pkg/engine/lifecycletest/providerspec/refprovider/item.go) and are tested against the deployment engine in [resource_lifecycle_test.go](../../pkg/engine/lifecycletest/providerspec/resource_lifecycle_test.go).

## Property map terms

Proto field names evolved over time and vary across messages. This chapter uses three consistent terms:

* **Raw inputs.** The property map supplied by the Pulumi program before `Check`.
* **Checked inputs.** The property map returned by `Check` (or output-derived `inputs` returned by `Read`). The engine persists checked inputs to state as `inputs` and passes them as `news` or `properties` to `Diff`, `Create`, and `Update`, and as `olds` or `old_inputs` on later operations.
* **Outputs.** The property map returned by `Create`, `Update`, or `Read`. The engine persists outputs to state as `outputs` and passes them as `old_outputs` (`Check`), `olds` (`Diff` and `Update`), or `properties` (`Read` and `Delete`).

`CreateRequest`, `ReadRequest`, `UpdateRequest`, and `DeleteRequest` also include optional `resource_status_address`, `resource_status_token`, and `old_views` fields for resource views. Providers that do not publish views can ignore these fields.

## 1. `Check`

`Check` validates raw inputs for a custom resource and computes any provider-defined defaults.

### Engine

* Before `Create`, `Diff`, or `Update` on a managed resource, the engine calls `Check` with `urn`, `name`, `type`, `olds`, `news`, `randomSeed` (32 bytes), and `old_outputs` (when `sends_old_outputs_to_check` is advertised).
* On initial creation, targeted replacement, recreation after eager delete, or taking ownership of an external resource, the engine sends an empty `Struct` for `olds` (never omitted, kept for legacy providers), omits `old_outputs`, and sends raw `news` without `ignoreChanges` preprocessing.
* On an update, same, or post-import check of an existing resource, the engine preprocesses `news` by resetting each resolvable `ignoreChanges` path to its value from prior checked inputs. The engine ignores invalid paths, and emits an informational diagnostic when a path cannot be reset because intermediate elements changed. It then sends `olds` (prior checked inputs), `old_outputs` (prior outputs), and the preprocessed `news`.
* If a non-targeted `Diff` requires replacement, the engine calls `Check` a second time with an empty `Struct` for `olds`, omitted `old_outputs`, and raw `news` without `ignoreChanges`. This lets the provider recompute fresh defaults and names for the replacement.
* During `preview`, the engine may send and receive `Unknown` values. During non-preview operations, the engine rejects any `Unknown` value in `CheckResponse.inputs`.
* If `CheckResponse.failures` is non-empty, resource registration fails and the engine does not call `Diff`, `Create`, or `Update`. During CLI `pulumi import`, `Check` failures emit warnings instead (see [Engine operations: `import`](./operations.md#5-import)).
* When rendering `CheckFailure` diagnostics, the engine MUST parse `CheckFailure.property` as a property path first, inherit secrecy from any secret ancestor (rendering `[secret]`), and fall back gracefully on unparseable legacy labels.
* Under `--continue-on-error`, if a resource depends on a failed or skipped resource, the engine skips `Check` and calls `Create` or `Update` with `preview: true` using raw goal inputs.

> [!NOTE]
> Today, the engine sends an empty `Struct` instead of omitting `old_outputs` on create and replace, and indexes `CheckFailure.property` as a flat map key instead of parsing property paths. See [KD-11](./known-divergences.md#kd-11) and [KD-13](./known-divergences.md#kd-13).

### Provider

* For a fixed provider configuration and environment, `Check` MUST be deterministic for a given `(urn, olds, news, old_outputs, randomSeed, autonaming)` tuple. Seed any randomness (such as autonaming suffixes) from `randomSeed`.
* Do not assume `old_outputs` is populated. Treat both an omitted field and an empty `Struct` as no prior outputs (see [KD-13](./known-divergences.md#kd-13)).
* `Check` MUST NOT mutate external state. Avoid network I/O during validation so `preview` works before target infrastructure exists.
* When `failures` is empty, user-facing properties in returned `inputs` MUST conform to the resource's input schema. Preserve the user's original representation unless normalizing equivalent forms.
* The engine reserves `"__defaults"` for default tracking. Avoid inventing ad-hoc `__`-prefixed private keys in new providers.
* Tolerate `Unknown` values in `news` during `preview` without failing validation for unknown fields.
* Report input validation errors in `CheckResponse.failures` rather than raw gRPC errors. Set `property` to a valid property path (using bracket notation such as `["a.b"]` for literal dotted keys) or `""` for resource-wide failures.
* Do not include secret values in plaintext in `CheckFailure.reason`. See [Wire values: Secrets](./wire-values.md#secrets).

### Autonaming (`CheckRequest.autonaming`)

Users can configure automatic physical naming strategies at resource-type, provider, or global stack scope. The engine resolves the active strategy in `resource`, then `provider`, then `global` order and passes it to `Check` in `CheckRequest.autonaming` (`proposed_name` and `mode`).

#### Engine

* The engine MUST populate `CheckRequest.autonaming` if and only if the provider negotiated `supports_autonaming_configuration: true`.
* When a provider does not advertise `supports_autonaming_configuration: true`, the engine MUST omit `CheckRequest.autonaming`. It MUST also emit a warning whenever a provider-scoped, resource-scoped, or enforced autonaming rule applies to that resource.
* Deterministic naming strategies (`verbatim`, `disabled`, or a `pattern` with no random token) select `deleteBeforeReplace: true` as the default replacement ordering only when the provider supports autonaming configuration and the user did not set `deleteBeforeReplace` on the resource. An explicit `deleteBeforeReplace: false` overrides the autonaming default (see [Engine operations: Replacement](./operations.md#3-replacement)).
* When a provider does not advertise `supports_autonaming_configuration: true`, the engine MUST NOT change `deleteBeforeReplace` based on autonaming configuration.
* On non-targeted replacement re-checks, the engine passes the same `randomSeed` and `autonaming` configuration alongside an empty `olds` map and raw `news`.

> [!NOTE]
> Today, the engine forces `deleteBeforeReplace` for deterministic autonaming before checking an explicit user `deleteBeforeReplace: false` or provider support. See [KD-24](./known-divergences.md#kd-24).

#### Provider

* Providers that synthesize default physical names SHOULD advertise `supports_autonaming_configuration: true` in `Handshake` (and in `ConfigureResponse` if targeting pre-`Handshake` engines, see [Legacy compatibility](./legacy-compatibility.md#1-pre-handshake-capability-negotiation)).
* When `CheckRequest.autonaming` is omitted, use the provider's default naming behavior. Typically this preserves the prior checked name on updates and derives a deterministic fresh name from `randomSeed` on creates and replacements.
* When `CheckRequest.autonaming` is set, the program did not supply an explicit name, and no prior checked name is being preserved on an in-place update:
  * **`PROPOSE`.** The provider MAY use `proposed_name` as the default name and MAY transform it, such as truncating to platform length limits or normalizing invalid characters.
  * **`ENFORCE`.** The provider MUST use `proposed_name` verbatim. If `proposed_name` is empty or violates platform naming rules, `Check` MUST return a `CheckFailure` instead of modifying it.
  * **`DISABLE`.** The provider MUST NOT synthesize a physical name. If the resource requires an explicit physical name and none was supplied, `Check` MUST return a `CheckFailure`. If the target platform allocates a name server-side without provider synthesis, `Check` MAY leave the name input omitted.

> [!NOTE]
> Comments in `proto/pulumi/provider.proto` currently require an error under `AutonamingMode.DISABLE` even when the target platform allocates names server-side. See [KD-28](./known-divergences.md#kd-28).

#### Example (autonaming)

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/item.go#autonaming -->
```go
func resolveAutoKey(
	req *pulumirpc.CheckRequest, olds property.Map,
) (property.Value, *pulumirpc.CheckFailure) {
	// Preserve a previously checked key on in-place updates.
	if oldKey, hadOld := olds.GetOk("key"); hadOld && oldKey.IsString() {
		return oldKey, nil
	}

	if auto := req.GetAutonaming(); auto != nil {
		switch auto.GetMode() {
		case pulumirpc.CheckRequest_AutonamingOptions_DISABLE:
			// kv:index:Item requires a physical key (not server-allocated), so fail when disabled.
			return property.Value{}, &pulumirpc.CheckFailure{
				Property: "key",
				Reason:   `missing required property "key" (autonaming is disabled)`,
			}
		case pulumirpc.CheckRequest_AutonamingOptions_ENFORCE:
			proposed := auto.GetProposedName()
			if proposed == "" {
				return property.Value{}, &pulumirpc.CheckFailure{
					Property: "key",
					Reason:   `autonaming mode ENFORCE requires a non-empty proposed_name`,
				}
			}
			return property.New(proposed), nil
		case pulumirpc.CheckRequest_AutonamingOptions_PROPOSE:
			if proposed := auto.GetProposedName(); proposed != "" {
				return property.New(proposed), nil
			}
		}
	}

	// Default strategy: deterministic suffix derived from randomSeed.
	suffix := hex.EncodeToString(req.GetRandomSeed())
	if len(suffix) > 8 {
		suffix = suffix[:8]
	}
	return property.New(fmt.Sprintf("%s-%s", req.GetName(), suffix)), nil
}
```

### Example (`Check`)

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

	// Deterministically default "key" when omitted, honoring CheckRequest.autonaming.
	if k, ok := checked["key"]; !ok || k.IsNull() {
		if autoKey, failure := resolveAutoKey(req, olds); failure != nil {
			failures = append(failures, failure)
		} else {
			checked["key"] = autoKey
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

## 2. `Diff`

`Diff` compares an existing resource's persisted state against desired checked inputs. It decides whether reconciliation requires no change, an in-place `Update`, or a replacement.

### Engine

* The engine calls `Diff` with `id`, `urn`, `name`, `type`, `old_inputs` (last checked inputs), `olds` (last persisted outputs), `news` (new checked inputs), and `ignoreChanges`. The engine elides asset and archive contents to hashes in all three property maps (see [Wire values: Assets and archives](./wire-values.md#assets-archives-and-content-elision)).
* The engine skips `Diff` when replacement is already forced externally, such as by `--replace`, a tainted resource, `replacementTrigger`, `replaceWith`, `deletedWith`, or a provider replacement whose `DiffConfig` requires replacement.
* When `DiffResponse.hasDetailedDiff` is `false`, the engine ignores `detailedDiff` and reads `changes`, `diffs`, and `replaces`.
* The engine plans a **replacement** when any of these conditions hold:
  * `replaces` is non-empty.
  * `hasDetailedDiff` is `true` and any entry in `detailedDiff` has a `*_REPLACE` kind (`ADD_REPLACE`, `UPDATE_REPLACE`, or `DELETE_REPLACE`).
  * A changed key or path matches the resource's `replaceOnChanges` option. Wildcard `replaceOnChanges: ["*"]` promotes any `DIFF_SOME` (even with empty `diffs` and `detailedDiff`) as well as `#initerror` (see [KD-22](./known-divergences.md#kd-22)).
* When `changes` is `DIFF_NONE` and the resource has no persisted `initErrors`, the engine skips `Update` and emits a `Same` step. Even on `DIFF_NONE`, the engine rewrites `inputs` in state to the newly checked `news` while keeping prior outputs and ID.
* When `changes` is `DIFF_NONE` and the resource has persisted `initErrors`, the engine schedules an `Update` to complete initialization, or a replacement if `replaceOnChanges` matches `#initerror`.
* For compatibility with older providers, the engine decoder tolerates unrecognized `PropertyDiff.Kind` values (mapping them to `UPDATE`) and ignores replacement markers when `changes` is `DIFF_NONE`. See [KD-15](./known-divergences.md#kd-15) and [Legacy compatibility](./legacy-compatibility.md#5-diff_unknown-fallback).

### Provider

* Modern providers MUST return `DIFF_NONE` or `DIFF_SOME` (never `DIFF_UNKNOWN`) and SHOULD set `hasDetailedDiff: true` with a populated `detailedDiff` map.
* **Comparing `olds` versus `old_inputs` (`PropertyDiff.inputDiff`).** A provider may compare `news` against prior outputs (`olds`) or against prior checked inputs (`old_inputs`). Set `PropertyDiff.inputDiff: false` when comparing against `olds`, and `PropertyDiff.inputDiff: true` when comparing against `old_inputs`. The CLI uses `inputDiff` to choose which stored map supplies the "before" value in diff display.
* `DiffResponse.stables` is an optional list of top-level property names guaranteed not to change during this update.
* When returning `DIFF_NONE`, leave `diffs`, `replaces`, and `detailedDiff` empty.
* Keep `diffs` and `replaces` populated alongside `detailedDiff` for compatibility with older consumers. Every `DiffResponse` MUST satisfy four invariants:
  1. When `hasDetailedDiff` is `true`, each top-level key in `diffs` has at least one matching path starting with that key in `detailedDiff`.
  2. When `hasDetailedDiff` is `true`, each entry in `detailedDiff` has its top-level property name listed in `diffs`.
  3. `diffs` MUST NOT contain duplicates.
  4. `detailedDiff` keys MUST be valid property path strings with no duplicates.
* `Diff` MUST return `DIFF_NONE` when `news` is physically or logically equivalent to the resource's prior state. Running `pulumi up` twice with the same program must produce no diff on the second run.
* Report replacement (`ADD_REPLACE`, `UPDATE_REPLACE`, or `DELETE_REPLACE`, plus the top-level key in `replaces`) whenever a change cannot be applied in place. This includes changes to immutable properties, changes to nested fields inside an immutable property, and changes to properties that do not support in-place updates.
* During `preview` or a delete-before-replace dependent probe, if an immutable property (or an object containing one) becomes `Unknown` in `news`, `Diff` SHOULD report replacement. This prevents previews from promising an in-place update that later replaces on `up`, and ensures delete-before-replace removes dependents in order.
* If the target platform does not distinguish secret values from plain values, toggling secretness on an unchanged value MUST NOT trigger replacement. Return `UPDATE` if derived outputs must be re-marked as secret, or `DIFF_NONE` otherwise.
* If the target platform stores secret and plain values differently (for example, encrypted versus plaintext fields), `Diff` MAY report a change when secretness changes.
* Set `deleteBeforeReplace: true` whenever creating a replacement before deleting the original would conflict, such as with a user-supplied unique name.
* Tolerate `Unknown` values in `news` during `preview` and during delete-before-replace dependent probes. `Diff` MUST NOT mutate external state.
* Apply `DiffRequest.ignoreChanges` directly to the `olds` and `news` in the request. Suppress matched paths without copying `olds` outputs into inputs, and do not special-case `refresh` (the engine handles inverting the diff direction for refresh).

### Example (`Diff`)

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

## 3. `Create`

`Create` provisions a new custom resource, or predicts its outputs when `preview` is `true`.

### Engine

* The engine calls `Create` with `urn`, `name`, `type`, `properties` (checked inputs from `Check`), `timeout` (in seconds, where `0` means the provider default), and `preview`.
* When `preview` is `false`, `properties` contains no `Unknown` values. The engine MUST reject an empty `CreateResponse.id` or any `Unknown` value in `CreateResponse.properties`.
* When `preview` is `true`, `properties` and `CreateResponse.properties` may contain `Unknown` values, and the engine MUST ignore `CreateResponse.id`.
* During `--continue-on-error` dry runs, the engine may call `Create` with `preview: true` and raw unchecked inputs even during a non-preview `up`. If the provider returns an error in that mode, the engine falls back to fully unknown outputs.
* If `Create` returns a gRPC error carrying `ErrorResourceInitFailed` with a non-empty `id`, the engine persists the resource (`id`, checked `inputs`, partial `properties`, and `initErrors`), ignores `detail.inputs`, and fails the step. If `detail.id` is empty over gRPC, the engine fails without persisting state or a pending operation.
* If an `OnError` hook retries a partially initialized `Create` via `Update` and that retry fails terminally or exhausts retries, the engine MUST fail the step while retaining the last usable partial state (`id` and `initErrors`). It records a pending operation carrying `id` only if the retry itself had an ambiguous transport outcome.

> [!NOTE]
> Today, the engine forwards non-empty preview IDs, drops `StatusUnknown` on non-partial `Create` errors, and can lose the created `id` when an `OnError` recovery retry fails. `provider.proto` comments also conflict on `Create` atomicity. See [KD-05](./known-divergences.md#kd-05), [KD-10](./known-divergences.md#kd-10), [KD-16](./known-divergences.md#kd-16), and [KD-18](./known-divergences.md#kd-18).

### Provider

* When `preview` is `true`:
  * Do not create or mutate external resources.
  * Do not return `ErrorResourceInitFailed`.
  * Leave `CreateResponse.id` empty (`""`) so placeholder IDs cannot leak downstream. Put predictable fields in `CreateResponse.properties`.
  * Return `Unknown` for any output whose value cannot be guaranteed to match a real create.
  * Tolerate raw unchecked inputs (without `Check` defaults) without panicking. Returning a gRPC error is safe when prediction is impossible.
* When `preview` is `false`, `Create` MUST return a non-empty `id` and fully known `properties` (no `Unknown` values).
* For independently owned resources, `Create` SHOULD fail if an object with the same external identity already exists instead of silently adopting or upserting it. Otherwise a logical rename without an alias could adopt the existing object right before the old `Delete` destroys it. Resources that intentionally support shared ownership SHOULD document how callers opt in and how `Delete` behaves.
* If creation fails before any external object exists, return a normal gRPC error without `ErrorResourceInitFailed`.
* If the external object was created but a later step (such as readiness polling or secondary configuration) failed or timed out, return a gRPC error with `ErrorResourceInitFailed` containing the created `id`, the known partial `properties`, and at least one non-empty string in `reasons`.

### Example (`Create`)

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

## 4. `Update`

`Update` mutates an existing custom resource in place, or predicts the resulting outputs when `preview` is `true`.

### Engine

* The engine calls `Update` with `id`, `urn`, `name`, `type`, `old_inputs` (prior checked inputs), `olds` (prior outputs), `news` (new checked inputs), `timeout`, `ignoreChanges`, and `preview`.
* The engine elides asset and archive contents in `old_inputs` and `olds` (not in `news`), and restores echoed elided assets and archives in `UpdateResponse.properties` by hash (see [KD-12](./known-divergences.md#kd-12) for the current `Archive` bug).
* When `preview` is `false`, `news` contains no `Unknown` values and the engine rejects any `Unknown` value in `UpdateResponse.properties`.
* During `--continue-on-error` dry runs, `Update` with `preview: true` may receive raw unchecked inputs, and any error falls back to fully unknown outputs.
* If `Update` returns `ErrorResourceInitFailed`, the engine reverts `inputs` to prior checked inputs (so the next run retries converging), persists partial `properties` and `initErrors`, and fails the step.
* If an `OnError` hook retries `Update` in the same step and the retry succeeds, the engine MUST persist the new inputs and outputs and clear superseded `initErrors` from earlier attempts (see [KD-20](./known-divergences.md#kd-20)).

### Provider

* `Update` MUST NOT change the resource's ID.
* When `preview` is `true`, do not mutate external state, do not return `ErrorResourceInitFailed`, mark uncomputable outputs as `Unknown`, and tolerate raw unchecked inputs without panicking.
* When `preview` is `false`, `Update` MUST return fully known `properties`.
* `Update` SHOULD honor `UpdateRequest.ignoreChanges` by leaving ignored fields unchanged on the target platform.
* General drift detection belongs in `Read`, so avoid reading live state during `Update` when `olds` and `news` are enough. If `ignoreChanges` is non-empty and the target API supports only full-object writes (`PUT`), `Update` MAY read live state specifically to preserve ignored fields.
* On partial mutation or readiness failure, `Update` SHOULD return `ErrorResourceInitFailed` with the accepted partial `properties` and at least one non-empty string in `reasons`.

### Example (`Update`)

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/item.go#update -->
```go
func (p *Provider) Update(
	_ context.Context, req *pulumirpc.UpdateRequest,
) (*pulumirpc.UpdateResponse, error) {
	olds, err := propertyrpc.Unmarshal(req.GetOlds())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding old state: %v", err)
	}
	news, err := propertyrpc.Unmarshal(req.GetNews())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding update inputs: %v", err)
	}

	ns := p.Namespace()
	out := news.AsMap()
	// Honor ignoreChanges by keeping prior values for ignored top-level properties.
	for _, prop := range req.GetIgnoreChanges() {
		if oldVal, ok := olds.GetOk(prop); ok {
			out[prop] = oldVal
		} else {
			delete(out, prop)
		}
	}
	effective := property.NewMap(out)
	out["namespace"] = property.New(ns)

	if req.GetPreview() {
		out["etag"] = property.New(property.Computed)
		return &pulumirpc.UpdateResponse{
			Properties: propertyrpc.Marshal(property.NewMap(out)),
		}, nil
	}

	etag := computeETag(effective)
	rec := recordFromProps(ns, effective, etag)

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

## 5. `Read`

`Read` fetches live state (and optionally output-derived inputs) for a resource. The engine calls `Read` in three contexts with different request fields and response rules:

| Context | `id` | `properties` | `inputs` | Empty `ReadResponse.id` | Omitted `ReadResponse.properties` | `ErrorResourceInitFailed` (valid partial state) |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **Refresh** (`pulumi refresh`) | Prior ID | Prior outputs (assets elided) | Prior checked inputs (assets elided, omitted if empty) | Marks resource deleted (even if `properties` is present) | Marks resource deleted | Emits a warning, persists `initErrors`, and succeeds |
| **Import** (CLI and program `import`) | Import ID | Empty `Struct` | Omitted | Falls back to import ID (not deleted) | Fails with `"does not exist"` | Emits a warning, persists `initErrors`, and succeeds |
| **External read** (`Resource.get`) | Requested ID | Caller properties (duplicated) | Caller properties (omitted if empty) | Retains requested ID (not deleted) | Fails with `"does not exist"` | Records `initErrors` and fails with partial failure |

> [!NOTE]
> Today, `ImportStep.Apply` persists `initErrors` without emitting a warning. See [KD-02](./known-divergences.md#kd-02).

Non-deployment callers (`ExistsResource` existence probes and stateless `pulumi do` commands) also call `Read` with narrower request shapes. Providers following the contract below work cleanly for all callers.

### Engine

* `Read` has no `preview` flag. The engine calls `Read` identically during `preview` and non-preview runs, except external reads (`Resource.get`) skip `Read` when the ID is `Unknown` or when a registered dependency is being created or replaced during `preview`.
* For compatibility with existing providers, external reads duplicate caller properties into both `inputs` and `properties`, and the engine retains the three-context empty-ID rules in the table above.
* The engine rejects any `Unknown` value in `ReadResponse.properties` or `ReadResponse.inputs`. It restores elided asset and archive contents from prior state or inputs by hash (ID-only imports have no prior state to restore from, and see [KD-12](./known-divergences.md#kd-12) for the current `Archive` bug).
* During `Import`, if `ReadResponse.inputs` is omitted, the engine fails with `"provider does not support importing resources"`.

### Provider

* `Read` MUST NOT mutate external state and MUST return fully known `properties` and `inputs` (no `Unknown` values).
* To report that the resource no longer exists, return an empty `id` (`""`) AND omit `properties`.
* When the resource exists, return a canonical non-empty `id` and a present `properties` map (even an empty `Struct`).
* Do not infer whether a `Read` call is a `refresh` or an external read (`Resource.get`) solely from `ReadRequest.properties` being populated.
* For any importable resource, `Read` MUST locate the resource from `id` alone (with empty `properties` and omitted `inputs`). Return both `properties` and a present `inputs` map (even an empty `Struct`) in a form valid as `Check` output so a follow-up `Check` and `Diff` produce `DIFF_NONE`.
* When returning `ErrorResourceInitFailed` from `Read`, populate a non-empty `id`, present `properties`, and at least one non-empty string in `reasons` (plus present `inputs` during import). Returning `ErrorResourceInitFailed` with an empty `id` or omitted `properties` is malformed. Use the not-found response or a normal gRPC error instead.
* Because a successful `Read` clears persisted `initErrors`, providers that use `ErrorResourceInitFailed` (especially with `refresh_before_update`) MUST keep returning `ErrorResourceInitFailed` from `Read` while the resource remains uninitialized.

### Example (`Read`)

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

## 6. `Delete`

`Delete` destroys an existing custom resource in the external platform.

### Engine

* The engine calls `Delete` with `id`, `urn`, `name`, `type`, `old_inputs` (last checked inputs), `properties` (last persisted outputs), and `timeout`. The engine elides asset and archive contents to hashes in both property maps.
* The engine MUST NOT call `Delete` during `preview`, or for external resources, component resources, resources with `retainOnDelete: true`, or resources deleted transitively via `deletedWith` when their target is also deleted.
* The engine does not parse `ErrorResourceInitFailed` on `Delete` errors. Unless an `OnError` retry hook recovers the step, any gRPC error fails the delete and keeps the resource in state so an idempotent retry or `refresh` can resolve it.

### Provider

* `Delete` MUST be idempotent. If the external resource is confirmed absent ("not found"), `Delete` MUST succeed instead of returning an error.
* Return an error whenever deletion fails or its outcome is uncertain, such as a timeout or ambiguous remote status.
* Do not mutate or delete the external object on definitive pre-deletion rejections such as validation or permission errors.

### Example (`Delete`)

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

## 7. `List`

`List` streams importable resource identifiers for a given resource type token in pages. Providers advertise `List` support per resource type by including a `listInputs` object (`objectTypeSpec`, even with empty `properties`) on that resource in `GetSchema`.

### Engine

* The engine calls `List` with a `ListRequest` containing:
  * `token`: the resource type token to list (for example, `kv:index:Item`).
  * `query`: an optional provider-defined filter map conforming to `listInputs`. The engine filters `query` using `Handshake` capabilities (`accept_secrets`, `accept_resources`, and `accepts_byte_string`) and MUST preserve `Unknown` values so callers never silently drop unknown filter keys and broaden a query.
  * `limit`: the total maximum number of resources to return across all pages (`0` means unbounded, and negative values are invalid).
  * `page_size`: the requested maximum number of `Result` items for this streaming call (`0` lets the provider choose page size, and negative values are invalid).
  * `continuation_token`: empty `""` for the first page, or the opaque token returned by the previous page's `Continuation` message.
* When requesting a follow-up page with a non-empty `continuation_token`, the caller MUST repeat the original `token`, `query`, and total `limit` unchanged. Callers that want fewer items on a follow-up page track remaining budget locally and MAY pass a smaller positive `page_size`. Callers SHOULD guard against repeating continuation tokens.
* If the provider's configuration contains an `Unknown` value (so `Configure` was skipped), the engine MUST NOT call `List` and instead resolves the stream locally as `Computed`.
* Callers MUST drain the stream to completion (or cancel the stream context on early exit) to observe trailing `Continuation`, `Computed`, or terminal gRPC errors (`UNIMPLEMENTED` means `List` is unsupported).
* Engine and client adapters MUST reject malformed streams: any stream that mixes `Result` and `Computed`, emits messages after `Continuation`, or emits multiple `Continuation` or `Computed` messages.

> [!NOTE]
> Today, `pulumi do resource list --count` decrements `limit` across pages, the engine drops unknown `query` keys and does not reject malformed streams, and `provider.proto` comments permit negative limits and disallow empty pages. See [KD-25](./known-divergences.md#kd-25), [KD-26](./known-divergences.md#kd-26), [KD-27](./known-divergences.md#kd-27), and [KD-28](./known-divergences.md#kd-28).

### Provider

* Validate `token` (return `INVALID_ARGUMENT` for unknown tokens, or `UNIMPLEMENTED` if `List` is unsupported) and reject negative `limit` or `page_size` values with `INVALID_ARGUMENT`.
* If any value in `ListRequest.query` is `Unknown` and prevents evaluating the filter, emit a single `ListResponse.Computed` message alone and end the stream (`EOF`).
* Every non-error `List` stream MUST follow one of two shapes:
  1. A single `ListResponse.Computed` message alone.
  2. Zero or more `ListResponse.Result` messages followed by at most one terminal `ListResponse.Continuation` message.
* An empty stream (zero messages before `EOF`) is a valid empty final page. A continuation-only page (zero `Result` messages followed by one non-empty `Continuation`) is valid when filtering sparse upstream pages locally, provided each continuation token strictly advances toward termination.
* Do not mix `Result` and `Computed`, send messages after `Continuation`, or emit multiple `Continuation` or `Computed` messages.
* When `limit > 0`, cap total yielded items across the paginated session at `limit` (`0` means unbounded). When `page_size > 0`, yield at most `page_size` `Result` items in that streaming call (fewer is allowed).
* If `continuation_token` is non-empty and the caller changed `token`, `query`, or `limit`, the provider MAY return `INVALID_ARGUMENT`. Omitting `Continuation` (or sending an empty `continuation_token`) signals that enumeration is complete.
* Every `ListResponse.Result.id` returned by a new provider MUST be directly usable as `id` in an import-style `Read` (empty `properties`, omitted `inputs`) under the same provider configuration. `Result.name` is optional.

### Example (`List`)

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/item.go#list -->
```go
func (p *Provider) List(
	req *pulumirpc.ListRequest,
	stream grpc.ServerStreamingServer[pulumirpc.ListResponse],
) error {
	if req.GetToken() != "kv:index:Item" {
		return status.Errorf(codes.InvalidArgument, "unsupported resource token %q", req.GetToken())
	}
	limit := req.GetLimit()
	pageSize := req.GetPageSize()
	if limit < 0 || pageSize < 0 {
		return status.Errorf(codes.InvalidArgument, "limit and page_size must be non-negative")
	}

	query, err := propertyrpc.Unmarshal(req.GetQuery())
	if err != nil {
		return status.Errorf(codes.InvalidArgument, "decoding list query: %v", err)
	}

	// If any filter value is Unknown, return a single Computed message alone and end the stream.
	var filterTag string
	var hasTagFilter bool
	if tagVal, ok := query.GetOk("tag"); ok && !tagVal.IsNull() {
		if tagVal.IsComputed() {
			return stream.Send(&pulumirpc.ListResponse{
				Response: &pulumirpc.ListResponse_Computed_{
					Computed: &pulumirpc.ListResponse_Computed{},
				},
			})
		}
		if !tagVal.IsString() {
			return status.Errorf(codes.InvalidArgument, `query filter "tag" must be a string`)
		}
		filterTag = tagVal.AsString()
		hasTagFilter = true
	}

	offset := 0
	if tok := req.GetContinuationToken(); tok != "" {
		parts := strings.Split(tok, ":")
		if len(parts) != 2 {
			return status.Errorf(codes.InvalidArgument, "invalid continuation_token %q", tok)
		}
		parsedOffset, offErr := strconv.Atoi(parts[0])
		origLimit, limErr := strconv.ParseInt(parts[1], 10, 64)
		if offErr != nil || limErr != nil || parsedOffset < 0 {
			return status.Errorf(codes.InvalidArgument, "invalid continuation_token %q", tok)
		}
		if origLimit != limit {
			return status.Errorf(
				codes.InvalidArgument,
				"continuation limit %d does not match initial limit %d",
				limit, origLimit,
			)
		}
		offset = parsedOffset
	}

	ns := p.Namespace()
	p.store.mu.Lock()
	ids := make([]string, 0, len(p.store.items[ns]))
	records := make(map[string]ItemRecord, len(p.store.items[ns]))
	for id, rec := range p.store.items[ns] {
		if hasTagFilter && (!rec.HasTag || rec.TagNull || rec.Tag != filterTag) {
			continue
		}
		ids = append(ids, id)
		records[id] = rec
	}
	p.store.mu.Unlock()
	sort.Strings(ids)

	// Cap total results by limit (0 means unbounded).
	if limit > 0 && int64(len(ids)) > limit {
		ids = ids[:limit]
	}
	if offset >= len(ids) {
		return nil
	}

	end := len(ids)
	if pageSize > 0 && offset+int(pageSize) < end {
		end = offset + int(pageSize)
	}

	// Emit zero or more Result messages (with directly Read-importable IDs),
	// followed by at most one terminal Continuation message if more items remain.
	for _, id := range ids[offset:end] {
		if err := stream.Send(&pulumirpc.ListResponse{
			Response: &pulumirpc.ListResponse_Result_{
				Result: &pulumirpc.ListResponse_Result{
					Id:   id,
					Name: records[id].Key,
				},
			},
		}); err != nil {
			return err
		}
	}
	if end < len(ids) {
		return stream.Send(&pulumirpc.ListResponse{
			Response: &pulumirpc.ListResponse_Continuation_{
				Continuation: &pulumirpc.ListResponse_Continuation{
					ContinuationToken: fmt.Sprintf("%d:%d", end, limit),
				},
			},
		})
	}
	return nil
}
```

## 8. Error and partial initialization semantics

Provider RPC failures carry two signals: the gRPC status code (which tells the engine whether resource state may be ambiguous) and optional protobuf error details (`ErrorResourceInitFailed`, `ErrorResourceAwaitFailed`, or `ConfigureErrorMissingKeys`).

### gRPC status code mapping

When a custom-resource RPC fails without a recognized structured detail, the engine maps the gRPC status code as follows:

| gRPC status code | Persisted state status | Meaning and engine handling |
| :--- | :--- | :--- |
| `INTERNAL`, `DATA_LOSS`, `UNKNOWN` | Unknown (`StatusUnknown`) | The operation outcome is ambiguous or the server hit an internal error. Persisted state may not match the platform, and the user may need `pulumi refresh`. |
| All other error codes (`INVALID_ARGUMENT`, `PERMISSION_DENIED`, `NOT_FOUND`, `ALREADY_EXISTS`, `FAILED_PRECONDITION`, `DEADLINE_EXCEEDED`, `UNAVAILABLE`, `CANCELLED`) | Authoritative (`StatusOK`) | The error is non-corrupting. Prior state (or absence of state on `Create`) remains authoritative. |

> [!NOTE]
> Today, the engine drops `StatusUnknown` on non-partial `Create` errors. See [KD-05](./known-divergences.md#kd-05).

### `ErrorResourceInitFailed`

`pulumirpc.ErrorResourceInitFailed` (`id`, `properties`, `reasons`, `inputs`, `refresh_before_update`) signals partial failure: the external object exists, but initialization or readiness did not finish.

* `reasons` MUST contain at least one non-empty human-readable message. Later runs check for non-empty `initErrors` to schedule recovery.
* `inputs` is used only on `Read` and is ignored on `Create` and `Update`.
* `refresh_before_update` persists onto the resource state even on partial failure when the engine advertised `supports_refresh_before_update: true`.
* Providers MUST NOT return `ErrorResourceInitFailed` when `preview` is `true`.

| RPC | Requirements and engine handling |
| :--- | :--- |
| `Create` | Valid only when `preview` is `false` and `id` is non-empty. Persists `id`, checked `inputs`, partial `properties`, and `initErrors`, then fails. Empty `id` over gRPC fails without persisting state. See [§3 `Create`](#3-create). |
| `Update` | Valid only when `preview` is `false`. Keeps prior `id`, reverts `inputs` to prior checked inputs, persists partial `properties` and `initErrors`, then fails. See [§4 `Update`](#4-update). |
| `Read` | Requires non-empty `id` and present `properties` (plus present `inputs` on `Import`). `Refresh` and `Import` warn, persist `initErrors`, and succeed. External `Read` records `initErrors` and fails. A later OK `Read` clears `initErrors`. See [§5 `Read`](#5-read). |
| `Delete` | Not parsed by the engine. Any gRPC error fails the delete and leaves the resource in state. See [§6 `Delete`](#6-delete). |

### `ErrorResourceAwaitFailed`

`pulumirpc.ErrorResourceAwaitFailed` (an empty detail message) signals on `Create` or `Update` that the provider had to await an external operation or prerequisite and wrote no new resource state.

* **Engine.** On `Create`, no resource or pending operation is persisted. On `Update`, prior state stays unchanged. The engine maps `ErrorResourceAwaitFailed` to a non-corrupt status (see [KD-05](./known-divergences.md#kd-05)), marks the resource failed while letting independent steps continue, and exits the CLI with a dedicated non-zero exit code.
* **Provider.** Use `ErrorResourceAwaitFailed` only when no partial object needs tracking. Whenever a real external object was created or partially mutated and must be tracked for recovery or cleanup, use `ErrorResourceInitFailed` with a non-empty `id` instead.
