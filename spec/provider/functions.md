# Provider Functions (`Invoke`)

Provider functions expose stateless, read-only operations (such as data lookups or queries against the target platform) that do not have a managed resource lifecycle.

*Status: Scaffold (Phase 2)*

## 1. `Invoke`

### Engine

* *TODO (Phase 2): Document `InvokeRequest` fields (`tok`, `args`, `preview` gated by `Handshake.invoke_with_preview`), wire filtering (`KeepSecrets`, `KeepResources`, `RejectUnknowns`, `KeepDependencies` gated by `accepts_outputs_in_invoke`), and behavior when provider config is unknown.*

### Provider

* *TODO (Phase 2): Document read-only/non-mutating expectation, argument validation via `InvokeResponse.failures` (`CheckFailure`), unknown/secret rules, and handling `preview: true`.*

### Example

* *TODO (Phase 2): Embed `Invoke` implementation from `refprovider`.*
