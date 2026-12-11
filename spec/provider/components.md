# Component Resources (`Construct` and `Call`)

Component providers implement logical containers composed of child custom or component resources, plus methods attached to those components. Unlike custom resource CRUD methods, `Construct` and `Call` receive a `ResourceMonitor` endpoint to register child resources and resolve dependencies.

*Status: Scaffold (Phase 2)*

## 1. `Construct`

### Engine

* *TODO (Phase 2): Document `ConstructRequest` fields (`type`, `name`, `parent`, `inputs`, `inputDependencies`, `providers`, `monitorEndpoint`, `dryRun`, `parallel`, `config`, `configSecretKeys`, resource options, `accepts_output_values`), `OutputValue` wire marshaling (`PreferOutputValues`), and `ConstructResponse` handling (`urn`, `state`, `stateDependencies`).*

### Provider

* *TODO (Phase 2): Document connecting to `ResourceMonitor`, registering the component root resource and child resources, propagating resource options (`parent`, `providers`, `protect`, `aliases`, etc.), calling `RegisterResourceOutputs`, and returning outputs with dependencies.*

### Example

* *TODO (Phase 2): Embed `Construct` example.*

## 2. `Call`

### Engine

* *TODO (Phase 2): Document `CallRequest` fields (`tok`, `args`, `argDependencies`, `monitorEndpoint`, `accepts_output_values`, `stack_trace_handle`), `Handshake.accepts_outputs_in_call` negotiation, and `CallResponse` handling (`return`, `returnDependencies`, `failures`).*

### Provider

* *TODO (Phase 2): Document resolving the receiver (`__self__` `ResourceReference`), validating arguments via `CheckFailure`, preserving secrets and dependencies, and respecting `dryRun`.*

## 3. `ResourceMonitor` Interaction

* *TODO (Phase 2): Document `GetDeploymentInfo` vs. legacy execution context fields, `RegisterResource`, `RegisterResourceOutputs`, and resolving `ResourceReference` values via the built-in `getResource` invoke.*
