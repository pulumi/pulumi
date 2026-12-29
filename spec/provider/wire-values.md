# Wire Values and Property Encoding

Pulumi exchanges structured property maps between the engine and resource providers using `google.protobuf.Struct` fields on `pulumirpc` messages. Because JSON / `Struct` cannot natively represent Pulumi's richer value types (`Unknown`, `Secret`, `OutputValue`, `Asset`, `Archive`, `ResourceReference`, `ByteString`), Pulumi encodes them using reserved sentinel strings and special-signature objects.

The Go examples in this document come directly from [refprovider/values.go](../../pkg/engine/lifecycletest/providerspec/refprovider/values.go) and are exercised against the real Pulumi deployment engine in [wire_values_test.go](../../pkg/engine/lifecycletest/providerspec/wire_values_test.go).

## Primitive JSON Types

A `google.protobuf.Value` maps directly to Pulumi primitives:

* `NullValue` -> `Null`
* `BoolValue` -> `Bool`
* `NumberValue` -> `Number` (IEEE-754 double)
* `StringValue` -> `String` (unless equal to an `Unknown` sentinel string; see below)
* `ListValue` -> `Array`
* `StructValue` -> `Object` (unless it carries the reserved special-signature key; see below)

## Special-Signature Objects

A `Struct` containing the reserved key `"4dabf18193072939515e22adb298388d"` MUST be interpreted as a typed Pulumi envelope identified by that key's string value, not as a plain user `Object`.

| Pulumi Type | Signature Value (`4dabf18193072939515e22adb298388d`) | Envelope Fields |
| :--- | :--- | :--- |
| `Secret` | `"1b47061264138c4ac30d75fd1eb44270"` | `"value"` (required): marshaled inner value |
| `ResourceReference` | `"5cf8f73096256a8f31e491e813e4eb8e"` | `"urn"` (required string), `"name"` (optional string), `"type"` (optional string), `"id"` (optional string), `"packageVersion"` (optional string) |
| `OutputValue` | `"d0e6a833031e9bbcd3f4e8bde6ca49a4"` | `"value"` (optional; presence = known, absence = unknown), `"secret"` (optional bool), `"dependencies"` (optional array of URN strings) |
| `ByteString` | `"803fd3297a5875dc03ca845dda5d2a98"` | `"value"` (required string): standard base64 encoding of raw non-UTF-8 bytes |
| `Asset` | `"c44067f5952c0a294b673a41bacd8c17"` | `"hash"` (optional SHA-256 hex), plus at most one of `"text"`, `"path"`, `"uri"` |
| `Archive` | `"0def7320c3a5731c473e5ecbe6d01bc7"` | `"hash"` (optional SHA-256 hex), plus at most one of `"assets"` (map of name to `Asset`/`Archive`), `"path"`, `"uri"` |

> [!NOTE]
> `OutputValue` envelopes are not sent on core custom-resource CRUD RPCs today (they are used by `Construct`/`Call`/`Invoke`; `accepts_outputs_in_check` is intentionally deferred). Custom-resource-only providers implementing the Milestone 1 core baseline do not need to emit `OutputValue` envelopes.

## `null` Semantics

* No provider RPC sets `SkipNulls`. Both the engine and providers MUST preserve explicit `NullValue` entries on the wire as `Null` (distinct from an absent map key on the wire, though resource schemas and providers may treat absent and plain `null` as semantically equivalent for optional inputs).
* A `Secret` wrapping `null` MUST be encoded as `{"4dabf18193072939515e22adb298388d": "1b47061264138c4ac30d75fd1eb44270", "value": null}` and MUST be preserved as a secret `Null` value, not dropped.
* An `OutputValue` wrapping a known `null` MUST include `"value": null`; omitting `"value"` encodes an **unknown** `OutputValue`, not `null`.

### Example (`null` and `Secret`)

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/values.go#wire-null-and-secret -->
```go
// inspectOptionalString demonstrates how a provider distinguishes absent,
// plain null, secret-wrapped null, empty string, and known string values
// after propertyrpc.Unmarshal.
func inspectOptionalString(m property.Map, key string) (val string, present, isNull, secret bool) {
	v, ok := m.GetOk(key)
	if !ok {
		return "", false, false, false
	}
	secret = v.IsSecret()
	if v.IsNull() {
		// Plain null (secret == false) is distinct from a secret-wrapped null (secret == true).
		return "", true, true, secret
	}
	if v.IsString() {
		return v.AsString(), true, false, secret
	}
	return "", true, false, secret
}
```

## Unknown (Computed) Values

* Both the engine and modern providers MUST marshal unknown values without dependencies as the single canonical string sentinel `"04da6b54-80e4-46f7-96ec-b56ff0331ba9"` (never the legacy type-specific sentinels below).
* *(Legacy compatibility)* When unmarshaling, the engine — and providers targeting older engines — MUST also recognize the six additional legacy type-specific unknown sentinel strings as `Unknown`:
  * Bool: `"1c4a061d-8072-4f0a-a4cb-0ff528b18fe7"`
  * Number: `"3eeb2bf0-c639-47a8-9e75-3b44932eb421"`
  * String (canonical): `"04da6b54-80e4-46f7-96ec-b56ff0331ba9"`
  * Array: `"6a19a0b0-7e62-4c92-b797-7f8e31da9cc2"`
  * Asset: `"030794c1-ac77-496b-92df-f27374a8bd58"`
  * Archive: `"e48ece36-62e2-4504-bad9-02848725956a"`
  * Object: `"dd056dcd-154b-4c76-9bd3-c8f88648b5ff"`
* When the engine filters out unknown values (i.e., `KeepUnknowns: false` and `RejectUnknowns: false`), unknown map entries are omitted and unknown array elements are replaced with `null` (preserving array indices).
* On non-preview responses to `Check`, `CheckConfig2`, `Create`, `Update`, and on all responses to `Read`, the engine MUST reject unknown values returned by the provider (`RejectUnknowns: true`), including any retained `ResourceReference` whose `"id"` is unknown/computed (`""` or an unknown sentinel; component references that omit `"id"` remain valid).

> [!NOTE]
> **Current engine divergence ([KD-01](./known-divergences.md#kd-01), [KD-08](./known-divergences.md#kd-08)):** `Registry.Check` currently passes `AllowUnknowns: true` on `CheckConfig`/`CheckConfig2` even during non-preview updates, and `FilterProperties` with `KeepResources: true` does not inspect whether a retained `ResourceReference` carries a computed ID.

### Example (`Unknown`)

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/values.go#wire-unknown -->
```go
// validateKnownString tolerates Unknown (computed) values during preview
// and validates concrete string values once known.
func validateKnownString(v property.Value) (ok bool) {
	if v.IsComputed() {
		return true
	}
	return v.IsString()
}
```

## Secrets

* A `Secret` envelope MUST contain a `"value"` key; a `Secret` envelope missing `"value"` is malformed.
* **Engine (`CheckConfig2`/`CheckConfig`, `DiffConfig`, and custom resource RPCs):** For `CheckConfig2`, `CheckConfig`, `DiffConfig`, `Check`, `Diff`, `Create`, `Read`, `Update`, and `Delete`, the engine MUST send `Secret` envelopes if and only if the provider negotiated `accept_secrets: true` (via `Handshake`, or via `ConfigureResponse` for legacy pre-`Handshake` providers on post-`Configure` RPCs). When `accept_secrets: false` (or prior to `Configure` on a pre-`Handshake` provider), the engine unwraps secrets before sending and re-annotates matching output keys on `CheckConfig2`/`CheckConfig`, `Check`, `Create`, `Read`, and `Update` responses. Whenever re-annotating secrets onto a response, the engine MUST strictly union input secret annotations with provider-returned secret markers—it MUST NOT strip an explicit `Secret` marker returned by the provider (including a whole-object `Secret` marker when the submitted input object was plain).
* **Engine (`ConfigureRequest.args`):** Per `proto/pulumi/provider.proto`, the engine preserves `Secret` envelopes in `ConfigureRequest.args` regardless of `Handshake`, and providers MUST handle `Secret` envelopes in `ConfigureRequest.args`.

> [!NOTE]
> **Current engine divergence ([KD-01](./known-divergences.md#kd-01), [KD-07](./known-divergences.md#kd-07), [KD-17](./known-divergences.md#kd-17)):** `provider_plugin.go` currently always unwraps secrets and downgrades resource references before calling `CheckConfig`/`CheckConfig2` and `DiffConfig` even when `Handshake` negotiates `accept_secrets: true` and `accept_resources: true` (`KD-01`), and `CheckConfig`/`CheckConfig2` secret re-annotation currently strips a provider-added outer `Secret` marker from an object whose submitted input was plain (`KD-17`). Separately, although `ConfigureRequest.args` filters with `KeepResources: true`, building the deprecated `ConfigureRequest.variables` map via `removeSecrets` currently panics if a `ResourceReference` reaches `Configure` (`KD-07`).
* **Provider:** A provider advertising `accept_secrets: true` MUST preserve secretness on sensitive inputs that flow into checked inputs or outputs (including renamed and provider-derived values where known to the provider), MUST wrap any schema-declared (top-level or nested) or inherently sensitive outputs in a `Secret` envelope, MUST NOT include secret values (secret-wrapped or schema-declared) in plaintext in provider-generated `CheckFailure.reason` or diagnostic messages, and SHOULD scrub upstream SDK error messages if they might echo secrets. Providers targeting older engines MUST also tolerate unwrapped secrets on `CheckConfig2`/`CheckConfig` and `DiffConfig` (see [Legacy Compatibility](./legacy-compatibility.md#6-accept_secrets-false-re-annotation)).

## Resource References

* In a `ResourceReference` envelope:
  * `"urn"` is REQUIRED.
  * For a component resource (no ID), `"id"` MUST be omitted.
  * For a custom resource whose ID is unknown (e.g., during preview), `"id"` MUST be the empty string `""` (for legacy compatibility, the engine and providers also accept any unknown sentinel string in `"id"` when unmarshaling).
  * For a custom resource with a known ID, `"id"` MUST be that non-empty string.
* **Engine:** When a provider negotiates `accept_resources: false`, the engine downgrades each `ResourceReference` before sending: to its `"id"` if it is a custom resource (subject to unknown filtering if the ID is unknown), or to its `"urn"` string if it is a component resource.
* **Provider:** Custom resource CRUD methods (`Check`, `Diff`, `Create`, `Read`, `Update`, `Delete`) and configuration methods do not have a `ResourceMonitor` connection and therefore MUST NOT attempt to resolve resource references; they treat them via their ID (or URN if no ID) and treat an empty ID as `Unknown`.

## Assets, Archives, and Content Elision

* Every `Asset` and `Archive` is content-addressed by its SHA-256 hex digest in `"hash"`.
* **Engine (hashing):** The engine MUST populate `"hash"` on every `Asset` and `Archive` it sends to a provider. When a provider returns a full inline `Asset` (`"text"`) or `Archive` (`"assets"` map) whose `"hash"` is omitted, the engine MUST compute and populate `"hash"` (including nested archive members) before persisting to state or eliding on subsequent RPCs.
* **Engine (elision):** To avoid sending large blobs unnecessarily, the engine elides asset and archive contents (sending only the signature key and `"hash"`) on:
  * `Diff`: `olds`, `old_inputs`, and `news`
  * `Read`: `properties` and `inputs`
  * `Update`: `olds` and `old_inputs` (NOT `news`, which carries full contents)
  * `Delete`: `properties` and `old_inputs`
* **Engine (restoration):** On `Read` and `Update` responses, if the provider echoes back an elided `Asset`/`Archive` (matching `"hash"` with no content keys — or, for compatibility with older Go SDK codecs, an `Archive` carrying a matching `"hash"` and empty `"assets": {}` that does not match the empty-archive hash, using `Archive.HasContents` semantics), the engine restores the original contents from the prior state/inputs by hash.
* **Provider:** Providers MUST compare assets/archives by `"hash"` during `Diff` and MUST NOT assume literal `"text"`/`"path"`/`"uri"`/`"assets"` payloads are populated in elided fields (`Diff`, `Read`, `Update.olds`, `Delete`). When returning an elided (hash-only) `Asset`/`Archive` on `Read` or `Update`, the provider MUST include the original `"hash"` and omit content keys. When returning a full `Asset`/`Archive` backed by `"path"` or `"uri"`, the provider MUST supply `"hash"` (because the engine host may not have access to the provider's filesystem or remote URI); when returning an inline `"text"` `Asset` or `"assets"` `Archive`, `"hash"` is OPTIONAL.

> [!NOTE]
> **Current engine divergence ([KD-09](./known-divergences.md#kd-09), [KD-12](./known-divergences.md#kd-12)):** `source_eval.go` computes missing hashes on program inputs via `WorkingDirectory`, but `provider_plugin.go` does not currently compute missing hashes on provider responses (`Check`/`Create`/`Update`/`Read`) or before `ElideAssetContents: true` (omitting `"hash"` on a provider-constructed asset persists `Hash: ""` and causes subsequent elision to send an empty envelope). Separately, `archive.Deserialize` constructs a non-nil empty `Assets` map for hash-only `Archive` envelopes while `restoreElidedAssetContents` checks `Assets == nil`, so elided `Archive` restoration currently fails even when `"hash"` matches.

### Example (`Asset` Hash Comparison)

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/values.go#wire-asset-hash -->
```go
// assetsEqual compares two Asset values by SHA-256 hash and secretness so Diff
// works even when the engine elides literal asset contents on the wire.
func assetsEqual(oldVal, newVal property.Value) bool {
	if oldVal.IsSecret() != newVal.IsSecret() {
		return false
	}
	if !oldVal.IsAsset() || !newVal.IsAsset() {
		return oldVal.Equals(newVal)
	}
	oldHash := oldVal.AsAsset().Hash
	newHash := newVal.AsAsset().Hash
	if oldHash == "" || newHash == "" {
		return oldVal.Equals(newVal)
	}
	return oldHash == newHash
}
```

## Byte Strings (Non-UTF-8)

* Strings containing invalid UTF-8 bytes are encoded as `ByteString` envelopes with standard base64 in `"value"`.
* **Engine:** The engine advertises `accepts_byte_string: true` in `Handshake`. Across both configuration RPCs (`CheckConfig2`, `CheckConfig`, `DiffConfig`, `Configure`) and custom resource RPCs (`Check`, `Diff`, `Create`, `Read`, `Update`, `Delete`), the engine MUST reject sending non-UTF-8 strings to any provider that did not negotiate `accepts_byte_string: true`.

> [!NOTE]
> **Current engine divergence ([KD-01](./known-divergences.md#kd-01)):** `provider_plugin.go` currently omits `RejectNonUTF8Strings: !protocol.acceptsByteString` on `CheckConfig`/`CheckConfig2`, `DiffConfig`, and `Configure`, allowing `ByteString` envelopes to be sent on config RPCs without negotiated support.
* **Provider:** Directionality follows `ProviderHandshakeRequest.accepts_byte_string` and `ProviderHandshakeResponse.accepts_byte_string` independently: providers advertising `accepts_byte_string: true` MUST decode `ByteString` envelopes sent by the engine, and providers MAY emit `ByteString` envelopes if and only if the engine advertised `accepts_byte_string: true` in `ProviderHandshakeRequest` (providers MUST NOT emit `ByteString` envelopes to engines that did not advertise `accepts_byte_string: true`).

## Identifiers: URNs and Property Paths

### URN Grammar

Every resource is logically identified by a Uniform Resource Name (URN) matching:

```ebnf
urn                 = "urn:pulumi:" stack "::" project "::" qualified_type_name "::" name ;
stack               = segment ;
project             = segment ;
segment             = (* any sequence of unicode code points not containing "::" *) ;
name                = (* any sequence of unicode code points; MAY contain "::" *) ;
qualified_type_name = { parent_type "$" } type ;
parent_type         = type ;
type                = package ":" [ module ":" ] type_name ;
```

Everything after the third `"::"` delimiter is part of `name`. Every URN-bearing core resource RPC request also passes pre-parsed `name` and `type` fields matching the URN so providers do not need to parse URNs themselves.

### Property Paths

`PropertyPath` strings (used in `DiffRequest.ignoreChanges`, `UpdateRequest.ignoreChanges`, `DiffResponse.detailedDiff` keys, and non-empty `CheckFailure.property` values) address nested fields using dot notation for object keys (`a.b`), quoted brackets for keys containing special characters (`a["b.c"]`), integer indices for arrays (`a[0]`), and `[*]` for array wildcards (in `ignoreChanges` / `replaceOnChanges`).

## Per-RPC Wire Filtering Matrix (Current Engine Behavior)

The table below summarizes the exact filtering options the engine applies in `pkg/resource/plugin/provider_plugin.go` for the core v1 RPCs (`P.sec` = `accept_secrets`, `P.res` = `accept_resources`, `P.noUTF8` = `!accepts_byte_string`; all core RPCs below also leave `KeepDependencies: false`, stripping output dependency metadata by default):

| RPC | Direction & Fields | KeepUnknowns | RejectUnknowns | KeepSecrets | KeepResources | ElideAssets | RejectNonUTF8 |
| :--- | :--- | :---: | :---: | :---: | :---: | :---: | :---: |
| `CheckConfig2` / `CheckConfig` | Send `old_inputs`/`olds`, `new_inputs`/`news` | `allowUnknowns` (`true` via Registry) | `false` | `false` | `false` | `false` | `false` |
| `CheckConfig2` / `CheckConfig` | Recv `inputs` | `allowUnknowns` | `!allowUnknowns` | `true` | `true` | `false` | `false` |
| `DiffConfig` | Send `old_inputs`, `olds`, `news` | `true` | `false` | `false` | `false` | `false` | `false` |
| `Configure` | Send `args` | `true` | `false` | `true` | `true` | `false` | `false` |
| `Check` | Send `olds`, `news`, `old_outputs` | `preview` | `false` | `P.sec` | `P.res` | `false` | `P.noUTF8` |
| `Check` | Recv `inputs` | `preview` | `!preview` | `true` | `true` | `false` | `false` |
| `Diff` | Send `old_inputs`, `olds`, `news` | `allowUnknowns`<sup>1</sup> | `false` | `P.sec` | `P.res` | `true` | `P.noUTF8` |
| `Create` | Send `properties` | `preview` | `false` | `P.sec` | `P.res` | `false` | `P.noUTF8` |
| `Create` | Recv `properties` | `preview` | `!preview` | `true` | `true` | `false` | `false` |
| `Read` | Send `inputs` (nil if empty), `properties` | `false` | `false` | `P.sec` | `P.res` | `true` | `P.noUTF8` |
| `Read` | Recv `properties`, `inputs` | `false` | `true` | `true` | `true` | `false` | `false` |
| `Update` | Send `old_inputs`, `olds` | `false` | `false` | `P.sec` | `P.res` | `true` | `P.noUTF8` |
| `Update` | Send `news` | `preview` | `false` | `P.sec` | `P.res` | `false` | `P.noUTF8` |
| `Update` | Recv `properties` | `preview` | `!preview` | `true` | `true` | `false` | `false` |
| `Delete` | Send `old_inputs`, `properties` | `false` | `false` | `P.sec` | `P.res` | `true` | `P.noUTF8` |

<sup>1</sup> `allowUnknowns` is `true` during `preview` and during non-preview delete-before-replace dependent diffing (where inputs depending on a replacing resource are substituted with `Unknown`).
