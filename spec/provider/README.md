# Pulumi Engine / Provider Contract Specification

Status: **Phase 1 Core Baseline (pending Phase 1.5 follow-ups & Phase 2 optional capabilities)**

This specification defines the observable gRPC contract between the Pulumi deployment engine and a Pulumi resource provider (`pulumirpc.ResourceProvider` in [provider.proto](../../proto/pulumi/provider.proto)). It is the intended successor to [implementers-guide.md](../../docs/architecture/providers/implementers-guide.md).

It is written for **both engine authors and provider authors** so neither side has to read `pkg/resource/deploy` source code to understand the protocol:

* Each RPC section separates **Engine** obligations (what the engine sends, accepts, and persists) from **Provider** obligations (what a provider accepts, computes, and returns).
* Normative keywords (**MUST**, **MUST NOT**, **REQUIRED**, **SHALL**, **SHALL NOT**, **SHOULD**, **SHOULD NOT**, **RECOMMENDED**, **MAY**, **OPTIONAL**) follow RFC 2119 and RFC 8174.
* Normative sections specify the **ideal greenfield contract** for building a new provider from scratch today—not a mirror of every quirk in existing providers or the current engine. Where current `pulumi/pulumi` engine or proto behavior diverges due to bugs, gaps, or legacy allowances, the spec keeps the ideal rule and calls out the divergence inline with a link to [known-divergences.md](./known-divergences.md); existing providers may exhibit additional noncompliance tracked separately.
* **Legacy compatibility policy:** The core chapters define the modern baseline. Requirements for superseded RPCs or fields (such as `ConfigureResponse` capability flags or `CheckConfig`) are expressed as **conditional `MUST`s** scoped to the compatibility target (e.g., *"Providers targeting pre-`Handshake` engines MUST..."*) in [Legacy Compatibility](./legacy-compatibility.md), so the baseline stays clean as the protocol evolves.
* Working Go examples are embedded directly from a compiled, tested reference provider (`kv`) in [refprovider](../../pkg/engine/lifecycletest/providerspec/refprovider) and exercised against the real Pulumi deployment engine over gRPC.

## End-to-End Lifecycle Overview

```text
spawn process & read TCP port from stdout
  -> Handshake -> [Attach in debug-attach mode]
  -> GetPluginInfo
  -> [optional] Parameterize / GetSchema
  -> CheckConfig2 -> DiffConfig -> Configure
  -> Resource & Function RPCs:
       Custom resources: Check -> Diff -> Create | Update | Delete, Read, List
       Functions:        Invoke
       Components:       Construct, Call
  -> Cancel -> Close
```

## Reading Path

### Core Contract (read in order to build any custom-resource provider)

1. [Wire Values and Property Encoding](./wire-values.md): `Struct` encodings (`null`, `Unknown`, `Secret`, `OutputValue`, `Asset`/`Archive` elision, `ResourceReference`, `ByteString`), URNs, `PropertyPath`, and the per-RPC filtering matrix.
2. [Provider Lifecycle and Configuration](./provider-lifecycle.md): Process startup, `Handshake`, `GetPluginInfo`, `GetSchema`, `CheckConfig2`, `DiffConfig`, `Configure`, and `Cancel`.
3. [Custom Resources](./custom-resources.md): Per-RPC contracts for `Check` (including `Autonaming`), `Diff`, `Create`, `Update`, `Read`, `Delete`, `List`, and partial initialization (`ErrorResourceInitFailed`).
4. [Engine Operations and Resource Options](./operations.md): End-to-end RPC sequences for `preview`, `up`, create-before-delete and delete-before-replace `replace`, `refresh`, `import` (CLI and program-level), `destroy`, external `read`, and resource options (`ignoreChanges`, `replaceOnChanges`, `retainOnDelete`, `deletedWith`, `protect`, `refresh_before_update`).

### Optional Capabilities (read only if your provider implements them)

* [Provider Functions](./functions.md): `Invoke`.
* [Component Resources](./components.md): `Construct`, `Call`, and `ResourceMonitor` interaction.
* [Parameterized Providers](./parameterized.md): `Parameterize` (replacement and extension) and sub-package `GetSchema`.
* [Resource Views and Ecosystem Mappings](./views-and-mappings.md): `ResourceStatus` views and `GetMapping` / `GetMappings`.

### Reference and Compatibility

* [Legacy Engine and Provider Compatibility](./legacy-compatibility.md): Pre-`Handshake` fallbacks, `ConfigureRequest.variables`, `CheckConfig`, `DIFF_UNKNOWN`, and `accept_secrets: false` / `accept_resources: false`.
* [Known Engine and Proto Divergences](./known-divergences.md): Milestone 2 action list (`KD-01`–`KD-23`) tracking current engine bugs and proto comment divergences from the ideal contract.
* [Open Questions](./open-questions.md): Accumulator for undecided protocol questions surfaced during Phase 1.5 and Phase 2 authoring.
* Wire message reference: [provider.proto](../../proto/pulumi/provider.proto).

## Complete `ResourceProvider` RPC Matrix

| RPC | Category | Required for New Custom-Resource Provider? | Specification |
| :--- | :--- | :--- | :--- |
| `Handshake` | Core | **Required** (modern baseline) | [Provider Lifecycle](./provider-lifecycle.md#2-handshake-and-capability-negotiation) |
| `GetPluginInfo` | Core | **Required** | [Provider Lifecycle](./provider-lifecycle.md#3-getplugininfo-and-getschema) |
| `GetSchema` | Core | **Required** (for SDKs & tooling) | [Provider Lifecycle](./provider-lifecycle.md#3-getplugininfo-and-getschema) |
| `CheckConfig2` | Core | **Required** (if provider has config) | [Provider Lifecycle](./provider-lifecycle.md#4-checkconfig2-and-checkconfig) |
| `DiffConfig` | Core | **Required** (if provider has config) | [Provider Lifecycle](./provider-lifecycle.md#5-diffconfig) |
| `Configure` | Core | **Required** | [Provider Lifecycle](./provider-lifecycle.md#6-configure) |
| `Cancel` | Core | **Recommended** | [Provider Lifecycle](./provider-lifecycle.md#7-cancel-and-shutdown) |
| `Check` | Core | **Required** | [Custom Resources](./custom-resources.md#1-check) |
| `Diff` | Core | **Required** | [Custom Resources](./custom-resources.md#2-diff) |
| `Create` | Core | **Required** | [Custom Resources](./custom-resources.md#3-create) |
| `Update` | Core | **Required** (for mutable resources) | [Custom Resources](./custom-resources.md#4-update) |
| `Read` | Core | **Required** (for refresh, import, `get`) | [Custom Resources](./custom-resources.md#5-read) |
| `Delete` | Core | **Required** | [Custom Resources](./custom-resources.md#6-delete) |
| `List` | Core / Optional | Optional (for resource discovery) | [Custom Resources](./custom-resources.md#7-list) |
| `Invoke` | Optional | Optional (if provider exposes functions) | [Provider Functions](./functions.md) |
| `Construct` | Optional | Optional (for component providers) | [Component Resources](./components.md) |
| `Call` | Optional | Optional (for component methods) | [Component Resources](./components.md) |
| `Parameterize` | Optional | Optional (for parameterized providers) | [Parameterized Providers](./parameterized.md) |
| `GetMapping` | Optional | Optional (for ecosystem converters) | [Views and Mappings](./views-and-mappings.md) |
| `GetMappings` | Optional | Optional (for ecosystem converters) | [Views and Mappings](./views-and-mappings.md) |
| `Attach` | Debug / Legacy | Optional (debug-attach mode) | [Provider Lifecycle](./provider-lifecycle.md#1-process-startup-and-connection) |
| `CheckConfig` | Legacy | Compatibility with pre-`CheckConfig2` engines | [Legacy Compatibility](./legacy-compatibility.md#2-checkconfig-fallback) |

## Verification and Syncing Reference Examples

The reference provider in [pkg/engine/lifecycletest/providerspec/refprovider](../../pkg/engine/lifecycletest/providerspec/refprovider) is exercised by standard Go tests in [pkg/engine/lifecycletest/providerspec](../../pkg/engine/lifecycletest/providerspec) over loopback gRPC against the deployment engine (`deploytest` drives handshake and skips OS process spawn/teardown, so native process bootstrap and host shutdown orchestration are outside this harness). Each embedded code block is preceded by an invisible `<!-- spec-embed: <path>#<tag> -->` marker checked by `TestSpecExamplesInSync`.

Run the contract tests and example sync check:

```sh
cd pkg && go test -count=1 ./engine/lifecycletest/providerspec/...
```

Refresh embedded Markdown blocks after editing `refprovider`:

```sh
cd pkg && PULUMI_ACCEPT=1 go test -count=1 ./engine/lifecycletest/providerspec -run TestSpecExamplesInSync
```
