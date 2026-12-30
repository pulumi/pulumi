# Pulumi engine and provider contract

Status: Core custom-resource contract complete. Optional capabilities follow in separate PRs.

This specification defines the gRPC contract between the Pulumi deployment engine and a Pulumi resource provider (`pulumirpc.ResourceProvider` in [provider.proto](../../proto/pulumi/provider.proto)). It is the intended successor to [implementers-guide.md](../../docs/architecture/providers/implementers-guide.md).

Engine authors and provider authors can use this specification as a standalone reference without reading `pkg/resource/deploy`.

* Each RPC section separates **Engine** requirements (what the engine sends, accepts, and persists) from **Provider** requirements (what a provider accepts, computes, and returns).
* Normative keywords (**MUST**, **MUST NOT**, **REQUIRED**, **SHALL**, **SHALL NOT**, **SHOULD**, **SHOULD NOT**, **RECOMMENDED**, **MAY**, **OPTIONAL**) follow RFC 2119 and RFC 8174.
* Normative chapters specify the target contract for building a new provider today. When the current engine or proto comments disagree with that contract, the spec keeps the target rule, adds a short note inline, and tracks the mismatch in [known-divergences.md](./known-divergences.md).
* Compatibility rules for older engines and superseded RPCs live in [legacy-compatibility.md](./legacy-compatibility.md) as conditional requirements (for example, "Providers targeting pre-`Handshake` engines MUST...").
* Go examples in these documents are embedded from a compiled reference provider (`kv`) in [refprovider](../../pkg/engine/lifecycletest/providerspec/refprovider) and tested against the Pulumi deployment engine over loopback gRPC.

## Lifecycle overview

```text
spawn process and read TCP port from stdout
  -> Handshake -> [Attach in debug-attach mode]
  -> GetPluginInfo
  -> [optional] Parameterize / GetSchema
  -> CheckConfig2 -> DiffConfig -> Configure
  -> Resource and function RPCs:
       Custom resources: Check -> Diff -> Create | Update | Delete, Read, List
       Functions:        Invoke
       Components:       Construct, Call
  -> Cancel -> Close
```

## Reading order

### Core contract

Read these chapters in sequence to build a custom-resource provider.

1. [Wire values and property encoding](./wire-values.md) covers protobuf `Struct` encodings (`null`, `Unknown`, `Secret`, `OutputValue`, `Asset` and `Archive` elision, `ResourceReference`, `ByteString`), URNs, property paths, and wire filtering rules.
2. [Provider lifecycle and configuration](./provider-lifecycle.md) covers process startup, `Handshake`, `GetPluginInfo`, `GetSchema`, `CheckConfig2`, `DiffConfig`, `Configure`, and `Cancel`.
3. [Custom resources](./custom-resources.md) covers `Check` (including autonaming), `Diff`, `Create`, `Update`, `Read`, `Delete`, `List`, and `ErrorResourceInitFailed`.
4. [Engine operations and resource options](./operations.md) covers end-to-end RPC sequences for `preview`, `up`, `replace`, `refresh`, `import`, `destroy`, external `read`, and resource options.

### Optional capabilities *(upcoming)*

* Provider functions (`Invoke`)
* Component resources (`Construct`, `Call`, and `ResourceMonitor` interaction)
* Parameterized providers (`Parameterize` and sub-package `GetSchema`)
* Resource views and ecosystem mappings (`ResourceStatus` views, `GetMapping`, and `GetMappings`)

### Reference and compatibility

* [Legacy engine and provider compatibility](./legacy-compatibility.md) covers fallbacks for pre-`Handshake` engines, `ConfigureRequest.variables`, `CheckConfig`, `DIFF_UNKNOWN`, and disabled secret or resource-reference capabilities.
* [Known engine and proto divergences](./known-divergences.md) tracks current engine bugs and proto comment mismatches against the target contract (`KD-01` through `KD-28`).
* [provider.proto](../../proto/pulumi/provider.proto) defines the wire messages.

## `ResourceProvider` RPC matrix

| RPC | Category | Required for a new custom-resource provider? | Specification |
| :--- | :--- | :--- | :--- |
| `Handshake` | Core | **Required** | [Provider lifecycle](./provider-lifecycle.md#2-handshake-and-capability-negotiation) |
| `GetPluginInfo` | Core | **Required** | [Provider lifecycle](./provider-lifecycle.md#3-getplugininfo-and-getschema) |
| `GetSchema` | Core | **Required** (for SDKs and tooling) | [Provider lifecycle](./provider-lifecycle.md#3-getplugininfo-and-getschema) |
| `CheckConfig2` | Core | **Required** (if provider has config) | [Provider lifecycle](./provider-lifecycle.md#4-checkconfig2-and-checkconfig) |
| `DiffConfig` | Core | **Required** (if provider has config) | [Provider lifecycle](./provider-lifecycle.md#5-diffconfig) |
| `Configure` | Core | **Required** | [Provider lifecycle](./provider-lifecycle.md#6-configure) |
| `Cancel` | Core | **Recommended** | [Provider lifecycle](./provider-lifecycle.md#7-cancel-and-shutdown) |
| `Check` | Core | **Required** | [Custom resources](./custom-resources.md#1-check) |
| `Diff` | Core | **Required** | [Custom resources](./custom-resources.md#2-diff) |
| `Create` | Core | **Required** | [Custom resources](./custom-resources.md#3-create) |
| `Update` | Core | **Required** (for mutable resources) | [Custom resources](./custom-resources.md#4-update) |
| `Read` | Core | **Required** (for refresh, import, and `get`) | [Custom resources](./custom-resources.md#5-read) |
| `Delete` | Core | **Required** | [Custom resources](./custom-resources.md#6-delete) |
| `List` | Core or optional | Optional (for resource discovery) | [Custom resources](./custom-resources.md#7-list) |
| `Invoke` | Optional | Optional (if provider exposes functions) | Provider functions *(upcoming)* |
| `Construct` | Optional | Optional (for component providers) | Component resources *(upcoming)* |
| `Call` | Optional | Optional (for component methods) | Component resources *(upcoming)* |
| `Parameterize` | Optional | Optional (for parameterized providers) | Parameterized providers *(upcoming)* |
| `GetMapping` | Optional | Optional (for ecosystem converters) | Views and mappings *(upcoming)* |
| `GetMappings` | Optional | Optional (for ecosystem converters) | Views and mappings *(upcoming)* |
| `Attach` | Debug or legacy | Optional (for debug-attach mode) | [Provider lifecycle](./provider-lifecycle.md#1-process-startup-and-connection) |
| `CheckConfig` | Legacy | Only when targeting pre-`CheckConfig2` engines | [Legacy compatibility](./legacy-compatibility.md#2-checkconfig-fallback) |

## Testing and syncing examples

Standard Go tests in [pkg/engine/lifecycletest/providerspec](../../pkg/engine/lifecycletest/providerspec) run the [refprovider](../../pkg/engine/lifecycletest/providerspec/refprovider) reference provider against the deployment engine over loopback gRPC. The test runner calls `Handshake` directly over loopback without spawning an OS process, so process startup and OS signal teardown are outside these tests. `refprovider` implements `pulumirpc.ResourceProviderServer` directly to avoid known bugs in Go's internal `provider_server.go` adapter (see [KD-04](./known-divergences.md#kd-04)).

Each embedded Go block is preceded by an HTML comment (`<!-- spec-embed: <path>#<tag> -->`). `TestSpecExamplesInSync` verifies that every embedded block matches the compiled Go source.

Run the contract tests and example sync check:

```sh
cd pkg && go test -count=1 ./engine/lifecycletest/providerspec/...
```

Update embedded Markdown blocks after editing `refprovider`:

```sh
cd pkg && PULUMI_ACCEPT=1 go test -count=1 ./engine/lifecycletest/providerspec -run TestSpecExamplesInSync
```
