# Parameterized Providers (`Parameterize`)

Parameterized providers dynamically produce a sub-package schema and behavior from either CLI arguments (`ParametersArgs`) or an opaque byte payload embedded in a generated SDK (`ParametersValue`).

*Status: Scaffold (Phase 2)*

## 1. Replacement vs. Extension Parameterization

* *TODO (Phase 2): Define replacement parameterization (single `Parameterize` call replacing the provider's schema) vs. extension parameterization (multiple `Parameterize` calls extending the base schema with versioned sub-packages).*

## 2. `Parameterize`

### Engine

* *TODO (Phase 2): Document when the engine calls `Parameterize` (after `Handshake`/`GetPluginInfo`, before `GetSchema` / `CheckConfig2`), `ParametersArgs` vs. `ParametersValue`, `ParameterizeResponse` (`name`, `version`) validation, and `__internal.parameterization` persistence in provider state.*

### Provider

* *TODO (Phase 2): Document equivalence between `ParametersArgs` and `ParametersValue`, idempotency and multi-call expectations for extensions, and returning sub-package name/version.*

## 3. Sub-Package `GetSchema`

* *TODO (Phase 2): Document `GetSchemaRequest.subpackage_name` and `subpackage_version` lookup semantics.*
