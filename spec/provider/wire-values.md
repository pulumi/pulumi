# Wire values and property encoding

The engine and resource providers exchange property maps as `google.protobuf.Struct` fields on `pulumirpc` messages. Because JSON and `Struct` cannot natively represent `Unknown`, `Secret`, `OutputValue`, `Asset`, `Archive`, `ResourceReference`, or `ByteString`, Pulumi encodes them with reserved sentinel strings and special-signature objects.

The Go examples in this chapter come from [refprovider/values.go](../../pkg/engine/lifecycletest/providerspec/refprovider/values.go) and are tested against the deployment engine in [wire_values_test.go](../../pkg/engine/lifecycletest/providerspec/wire_values_test.go).

## Primitive JSON types

A `google.protobuf.Value` maps directly to a Pulumi primitive type:

* `NullValue` maps to `Null`.
* `BoolValue` maps to `Bool`.
* `NumberValue` maps to `Number` (IEEE-754 double).
* `StringValue` maps to `String`, unless it equals an `Unknown` sentinel string.
* `ListValue` maps to `Array`.
* `StructValue` maps to `Object`, unless it contains the reserved special-signature key.

## Special-signature objects

A `Struct` containing the key `"4dabf18193072939515e22adb298388d"` MUST be decoded as a typed Pulumi envelope identified by that key's string value, not as a plain user `Object`.

| Pulumi type | Signature value (`4dabf18193072939515e22adb298388d`) | Envelope fields |
| :--- | :--- | :--- |
| `Secret` | `"1b47061264138c4ac30d75fd1eb44270"` | `"value"` (required): marshaled inner value. |
| `ResourceReference` | `"5cf8f73096256a8f31e491e813e4eb8e"` | `"urn"` (required string), `"name"` (optional string), `"type"` (optional string), `"id"` (optional string), `"packageVersion"` (optional string). |
| `OutputValue` | `"d0e6a833031e9bbcd3f4e8bde6ca49a4"` | `"value"` (optional, present means known and absent means unknown), `"secret"` (optional bool), `"dependencies"` (optional array of URN strings). |
| `ByteString` | `"803fd3297a5875dc03ca845dda5d2a98"` | `"value"` (required string): standard base64 encoding of raw non-UTF-8 bytes. |
| `Asset` | `"c44067f5952c0a294b673a41bacd8c17"` | `"hash"` (optional SHA-256 hex), plus at most one of `"text"`, `"path"`, or `"uri"`. |
| `Archive` | `"0def7320c3a5731c473e5ecbe6d01bc7"` | `"hash"` (optional SHA-256 hex), plus at most one of `"assets"` (map of name to `Asset` or `Archive`), `"path"`, or `"uri"`. |

On the wire, a `google.protobuf.Struct` containing a secret string, an inline text asset, and a custom resource reference looks like this in JSON form:

```json
{
	"apiToken": {
		"4dabf18193072939515e22adb298388d": "1b47061264138c4ac30d75fd1eb44270",
		"value": "s3cr3t"
	},
	"content": {
		"4dabf18193072939515e22adb298388d": "c44067f5952c0a294b673a41bacd8c17",
		"hash": "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824",
		"text": "hello"
	},
	"bucket": {
		"4dabf18193072939515e22adb298388d": "5cf8f73096256a8f31e491e813e4eb8e",
		"urn": "urn:pulumi:dev::app::aws:s3/bucket:Bucket::assets",
		"id": "assets-1234",
		"packageVersion": "6.0.0"
	}
}
```

> [!NOTE]
> Core custom-resource CRUD RPCs do not send `OutputValue` envelopes today. `OutputValue` is used by `Construct`, `Call`, and `Invoke` (`accepts_outputs_in_check` is not yet supported by the engine). Custom-resource providers do not need to emit `OutputValue` envelopes.

## `null` values

* Both the engine and providers MUST preserve explicit `NullValue` entries on the wire as `Null`. An explicit `Null` is distinct from an absent map key on the wire, though resource schemas and providers may treat both identically for optional inputs.
* A `Secret` wrapping `null` MUST be encoded as `{"4dabf18193072939515e22adb298388d": "1b47061264138c4ac30d75fd1eb44270", "value": null}`. Both sides MUST preserve it as a secret `Null` instead of dropping it.
* An `OutputValue` wrapping a known `null` MUST include `"value": null`. Omitting `"value"` encodes an unknown `OutputValue`, not `null`.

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

## Unknown values

* The engine and modern providers MUST marshal unknown values without dependencies as the single canonical sentinel string `"04da6b54-80e4-46f7-96ec-b56ff0331ba9"`. Do not emit the legacy type-specific sentinels listed below.
* When unmarshaling, the engine MUST also recognize the six legacy type-specific unknown sentinels as `Unknown`. Providers targeting older engines MUST recognize them too:
  * Bool: `"1c4a061d-8072-4f0a-a4cb-0ff528b18fe7"`
  * Number: `"3eeb2bf0-c639-47a8-9e75-3b44932eb421"`
  * String (canonical): `"04da6b54-80e4-46f7-96ec-b56ff0331ba9"`
  * Array: `"6a19a0b0-7e62-4c92-b797-7f8e31da9cc2"`
  * Asset: `"030794c1-ac77-496b-92df-f27374a8bd58"`
  * Archive: `"e48ece36-62e2-4504-bad9-02848725956a"`
  * Object: `"dd056dcd-154b-4c76-9bd3-c8f88648b5ff"`
* When the engine strips unknown values before sending an RPC, it omits unknown map entries and replaces unknown array elements with `null` to preserve array indices.
* On non-preview responses to `Check`, `CheckConfig2`, `Create`, and `Update`, and on all responses to `Read`, the engine MUST reject any `Unknown` value returned by the provider. This includes any `ResourceReference` whose `"id"` is unknown (`""` or an unknown sentinel). Component references omit `"id"` and remain valid.

> [!NOTE]
> Today, the engine allows unknowns on non-preview `CheckConfig2` and does not inspect unknown IDs inside retained `ResourceReference` values. See [KD-01](./known-divergences.md#kd-01) and [KD-08](./known-divergences.md#kd-08).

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

A `Secret` envelope MUST contain a `"value"` key. A `Secret` envelope without `"value"` is malformed.

### Engine

* For `CheckConfig2`, `CheckConfig`, `DiffConfig`, `Check`, `Diff`, `Create`, `Read`, `Update`, and `Delete`, the engine MUST send `Secret` envelopes if and only if the provider negotiated `accept_secrets: true`.
* When `accept_secrets` is `false` (or before `Configure` on a pre-`Handshake` provider), the engine unwraps secrets before sending the request. It then re-annotates matching keys on `CheckConfig2`, `CheckConfig`, `Check`, `Create`, `Read`, and `Update` responses.
* When re-annotating secrets onto a response, the engine MUST union the input secret annotations with any secret markers returned by the provider. It MUST NOT strip an explicit `Secret` marker that the provider added, including a whole-object `Secret` marker on an input object that was originally plain.
* In `ConfigureRequest.args`, the engine preserves `Secret` envelopes regardless of `Handshake`, matching `provider.proto`.

> [!NOTE]
> Today, the engine still unwraps secrets on `CheckConfig2` and `DiffConfig`, drops whole-object secret markers during config re-annotation, and panics if a `ResourceReference` reaches deprecated `ConfigureRequest.variables`. See [KD-01](./known-divergences.md#kd-01), [KD-07](./known-divergences.md#kd-07), and [KD-17](./known-divergences.md#kd-17).

### Provider

* A provider that advertises `accept_secrets: true` MUST preserve secretness on sensitive inputs that flow into checked inputs or outputs. This includes renamed or derived values when the provider knows they come from a secret input.
* A provider MUST wrap any schema-declared secret output (top-level or nested) and any inherently sensitive output in a `Secret` envelope.
* A provider MUST handle `Secret` envelopes in `ConfigureRequest.args`, even if it sets `accept_secrets: false`.
* A provider MUST NOT include secret values in plaintext in `CheckFailure.reason` or other diagnostic messages. It SHOULD scrub upstream SDK error messages if they might echo secrets.
* Providers targeting older engines MUST also tolerate unwrapped secrets in `CheckConfig2`, `CheckConfig`, and `DiffConfig`. See [Legacy compatibility](./legacy-compatibility.md#6-secret-re-annotation-when-accept_secrets-is-false).

## Resource references

In a `ResourceReference` envelope:

* `"urn"` is REQUIRED.
* For a component resource (no ID), `"id"` MUST be omitted.
* For a custom resource whose ID is unknown (for example, during `preview`), `"id"` MUST be the empty string `""`. When unmarshaling, the engine and providers also accept any legacy unknown sentinel string in `"id"`.
* For a custom resource with a known ID, `"id"` MUST be that non-empty string.

### Engine

* When a provider negotiates `accept_resources: false`, the engine downgrades each `ResourceReference` before sending. Custom resource references become their `"id"` string (or are filtered as unknown if `"id"` is empty). Component resource references become their `"urn"` string.

### Provider

* Custom-resource CRUD RPCs (`Check`, `Diff`, `Create`, `Read`, `Update`, `Delete`) and configuration RPCs have no `ResourceMonitor` connection. Providers MUST NOT attempt to resolve resource references in these RPCs.
* Treat each reference as its `"id"` (or `"urn"` if it has no `"id"`), and treat an empty `"id"` as `Unknown`.

## Assets, archives, and content elision

Every `Asset` and `Archive` is content-addressed by its SHA-256 hex digest in `"hash"`.

### Engine

* The engine MUST populate `"hash"` on every `Asset` and `Archive` it sends to a provider.
* When a provider returns an inline `"text"` `Asset` or an `"assets"` `Archive` without `"hash"`, the engine MUST compute and populate `"hash"` (including nested archive members) before persisting to state or eliding on later RPCs.
* To avoid sending large payloads repeatedly, the engine elides asset and archive contents (sending only the signature key and `"hash"`) on these fields:
  * `Diff`: `olds`, `old_inputs`, and `news`
  * `Read`: `properties` and `inputs`
  * `Update`: `olds` and `old_inputs` (not `news`, which carries full contents)
  * `Delete`: `properties` and `old_inputs`
* On `Read` and `Update` responses, if the provider echoes an elided `Asset` or `Archive` whose `"hash"` matches prior state or inputs, the engine restores the original contents by hash.
* For compatibility with older Go SDK codecs, the engine also restores an `Archive` carrying a matching `"hash"` and an empty `"assets": {}` map when that hash does not match the empty-archive digest.

> [!NOTE]
> Today, the engine does not compute missing hashes on provider responses and fails to restore elided `Archive` envelopes. See [KD-09](./known-divergences.md#kd-09) and [KD-12](./known-divergences.md#kd-12).

### Provider

* During `Diff`, providers MUST compare assets and archives by `"hash"`. Do not assume `"text"`, `"path"`, `"uri"`, or `"assets"` payloads are present in elided fields (`Diff`, `Read`, `Update.olds`, `Update.old_inputs`, `Delete`).
* When returning an elided `Asset` or `Archive` on `Read` or `Update`, include the original `"hash"` and omit content keys.
* When returning a full `Asset` or `Archive` backed by `"path"` or `"uri"`, the provider MUST supply `"hash"`, because the engine host might not have access to the provider's filesystem or remote URI.
* When returning an inline `"text"` `Asset` or `"assets"` `Archive`, `"hash"` is OPTIONAL.

### Example (`Asset` hash comparison)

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

## Byte strings

Strings containing invalid UTF-8 bytes are encoded as `ByteString` envelopes with standard base64 in `"value"`.

### Engine

* The engine advertises `accepts_byte_string: true` in `Handshake`.
* Across both configuration RPCs (`CheckConfig2`, `CheckConfig`, `DiffConfig`, `Configure`) and custom-resource RPCs (`Check`, `Diff`, `Create`, `Read`, `Update`, `Delete`), the engine MUST reject sending non-UTF-8 strings to any provider that did not negotiate `accepts_byte_string: true`.

> [!NOTE]
> Today, the engine does not enforce non-UTF-8 rejection on config RPCs. See [KD-01](./known-divergences.md#kd-01).

### Provider

* The engine and provider negotiate `accepts_byte_string` independently in each direction (`ProviderHandshakeRequest.accepts_byte_string` and `ProviderHandshakeResponse.accepts_byte_string`).
* Providers that return `accepts_byte_string: true` MUST decode `ByteString` envelopes sent by the engine.
* Providers MAY emit `ByteString` envelopes if and only if the engine set `accepts_byte_string: true` in `ProviderHandshakeRequest`.

## Identifiers

### URN grammar

Every resource is logically identified by a Uniform Resource Name (URN):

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

Everything after the third `"::"` delimiter is part of `name`. Every URN-bearing core resource RPC request also passes pre-parsed `name` and `type` fields matching the URN, so providers do not need to parse URNs themselves.

### Property paths

Property path strings appear in `DiffRequest.ignoreChanges`, `UpdateRequest.ignoreChanges`, `DiffResponse.detailedDiff` keys, `replaceOnChanges`, and non-empty `CheckFailure.property` values. They address nested fields using:

* Dot notation for identifier keys: `a.b`
* Quoted brackets for nested or top-level keys with special characters: `a["b.c"]`, `["a.b"]`
* Escaped quotes inside bracketed keys: `a["b\"c"]`
* Integer indices for array elements: `a[0]`
* Array wildcards (`a[*]`) and map wildcards (`a["*"]`) in `ignoreChanges` and `replaceOnChanges`

## Wire filtering by RPC

The table below summarizes the target filtering rules the engine applies to each core RPC. All core RPCs strip output dependency metadata by default.

In the table, "Negotiated" means the engine preserves the envelope when the provider advertised the matching capability (`accept_secrets`, `accept_resources`, or `accepts_byte_string`), and unwraps, downgrades, or rejects it otherwise.

| RPC | Direction and fields | Unknowns | Secrets | Resource references | Assets and archives | Non-UTF-8 strings |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| `CheckConfig2`, `CheckConfig` | Send `old_inputs` or `olds`, `new_inputs` or `news` | Keep on preview, strip otherwise | Negotiated<sup>1</sup> | Negotiated<sup>1</sup> | Full | Negotiated<sup>1</sup> |
| `CheckConfig2`, `CheckConfig` | Receive `inputs` | Keep on preview, reject otherwise<sup>1</sup> | Keep | Keep | Full | Keep |
| `DiffConfig` | Send `old_inputs`, `olds`, `news` | Keep when allowed<sup>2</sup> | Negotiated<sup>1</sup> | Negotiated<sup>1</sup> | Full | Negotiated<sup>1</sup> |
| `Configure` | Send `args` | Not called if any non-`"version"` key is unknown | Always keep | Always keep | Full | Negotiated<sup>1</sup> |
| `Check` | Send `olds`, `news`, `old_outputs` | Keep on preview, strip otherwise | Negotiated | Negotiated | Full | Negotiated |
| `Check` | Receive `inputs` | Keep on preview, reject otherwise | Keep | Keep | Full | Keep |
| `Diff` | Send `old_inputs`, `olds`, `news` | Keep when allowed<sup>2</sup> | Negotiated | Negotiated | Elide contents | Negotiated |
| `Create` | Send `properties` | Keep on preview, strip otherwise | Negotiated | Negotiated | Full | Negotiated |
| `Create` | Receive `properties` | Keep on preview, reject otherwise | Keep | Keep | Full | Keep |
| `Read` | Send `inputs` (omitted if empty), `properties` | Strip | Negotiated | Negotiated | Elide contents | Negotiated |
| `Read` | Receive `properties`, `inputs` | Reject | Keep | Keep | Full | Keep |
| `Update` | Send `old_inputs`, `olds` | Strip | Negotiated | Negotiated | Elide contents | Negotiated |
| `Update` | Send `news` | Keep on preview, strip otherwise | Negotiated | Negotiated | Full | Negotiated |
| `Update` | Receive `properties` | Keep on preview, reject otherwise | Keep | Keep | Full | Keep |
| `Delete` | Send `old_inputs`, `properties` | Strip | Negotiated | Negotiated | Elide contents | Negotiated |
| `List` | Send `query` | Keep<sup>3</sup> | Negotiated | Negotiated | Full | Negotiated |

<sup>1</sup> Today, the engine strips secrets and resource references on `CheckConfig2`, `CheckConfig`, and `DiffConfig`, allows unknowns on non-preview `CheckConfig2` and `CheckConfig`, and omits non-UTF-8 rejection on config RPCs. See [KD-01](./known-divergences.md#kd-01).
<sup>2</sup> Unknowns are allowed during `preview` and during delete-before-replace dependent probes in real updates, where inputs depending on a replacing resource are substituted with `Unknown`.
<sup>3</sup> Current engine behavior strips unknown values from `ListRequest.query`. See [KD-26](./known-divergences.md#kd-26).
