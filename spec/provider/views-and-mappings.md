# Resource Views and Ecosystem Mappings

This document specifies optional provider capabilities for reporting sub-resource views during CRUD operations and exposing ecosystem conversion mappings (for example, Terraform to Pulumi).

*Status: Scaffold (Phase 2)*

## 1. Resource Views (`ResourceStatus`)

### Engine

* *TODO (Phase 2): Document `Handshake.supports_views`, `resource_status_address` and `resource_status_token` passed on `Create`/`Read`/`Update`/`Delete`, `old_views` passed on `Read`/`Update`/`Delete`, and `ResourceStatus.PublishViewSteps`.*

### Provider

* *TODO (Phase 2): Document publishing view steps during CRUD operations, handling `old_views`, and graceful degradation when `supports_views` is `false`.*

## 2. Ecosystem Conversion Mappings (`GetMappings` and `GetMapping`)

### Engine

* *TODO (Phase 2): Document how converters query `GetMappings(key)` first and fall back to `GetMapping(key, provider="")` when `GetMappings` is unimplemented.*

### Provider

* *TODO (Phase 2): Document `GetMappingsRequest`/`GetMappingsResponse`, `GetMappingRequest`/`GetMappingResponse` (returning an empty response rather than an error when no mapping exists for a key), and source provider name lookup.*
