# Legacy Engine and Provider Compatibility

New providers SHOULD implement the modern baseline described in the core chapters (`Handshake` with `accept_secrets: true` and `accept_resources: true`, `CheckConfig2`, `ConfigureRequest.args`, and `DiffResponse` with `hasDetailedDiff: true`).

This document consolidates the backward-compatibility fallback paths retained by the Pulumi engine for older providers and the **conditional `MUST`** requirements for providers that choose to support older engines. Because "old" is relative and shifts as new protocol features ship, legacy requirements apply only when targeting engines or providers predating the superseding RPC/field—they are not unconditional obligations on the modern baseline.

## 1. Pre-`Handshake` Capability Negotiation

* If `Handshake` returns `codes.Unimplemented`, the engine proceeds and derives `accept_secrets`, `accept_resources`, `supportsPreview`, `accept_outputs`, and `supports_autonaming_configuration` from `ConfigureResponse` instead.
* Handshake-only capabilities (`accepts_byte_string`, `accepts_outputs_in_invoke`, `accepts_outputs_in_call`, `accepts_outputs_in_check`) default to `false` when `Handshake` is unimplemented.
* Providers targeting pre-`Handshake` engines MUST return matching values for `acceptSecrets`, `acceptResources`, `acceptOutputs`, `supports_autonaming_configuration`, and `supportsPreview: true` in `ConfigureResponse`; otherwise older engines will treat secrets, resources, autonaming, and preview as unsupported (note that `pkg/resource/plugin/provider_server.go` currently diverges by hardcoding `acceptOutputs: true` and omitting `supports_autonaming_configuration`; see [KD-14](./known-divergences.md#kd-14)). Providers targeting only `Handshake`-capable engines MAY omit those fields.

## 2. `CheckConfig` Fallback

* The engine calls `CheckConfig2` first and falls back to `CheckConfig` only on `codes.Unimplemented`.
* Providers targeting pre-`CheckConfig2` engines MUST also implement `CheckConfig`; providers targeting only `CheckConfig2`-capable engines MAY leave `CheckConfig` unimplemented.
* If `CheckConfig` also returns `codes.Unimplemented` (or legacy logical-unimplemented errors from older `pulumi-nodejs` or `kubernetes` providers), the engine treats configuration as valid and returns `news` unchanged.

## 3. Deprecated `ConfigureRequest.variables`

* In addition to `ConfigureRequest.args`, the engine still populates the deprecated `variables` map (`<pkg>:config:<key>`, excluding `"version"`, secrets stripped, non-strings JSON-encoded).
* Modern providers MUST read from `ConfigureRequest.args` and ignore `variables`.

## 4. `DiffConfig` Fallback

* If `DiffConfig` returns `codes.Unimplemented`, legacy logically-unimplemented errors (NodeJS dynamic-provider `codes.Internal` or Kubernetes `codes.Unknown` containing `"Unimplemented"`), `DiffChanges.DIFF_UNKNOWN`, or legacy Kubernetes unmarshal errors, the engine computes equality locally (`oldOutputs == filteredNewInputs`) to fill in `DIFF_NONE` vs. `DIFF_SOME`. Providers MUST NOT combine `DIFF_UNKNOWN` with populated `replaces` or `*_REPLACE` entries; when `DiffConfig` is unimplemented (or returns an otherwise-empty `DIFF_UNKNOWN`), differences are treated as in-place updates.

## 5. `DIFF_UNKNOWN` Fallback

* When `Diff` returns `DiffChanges.DIFF_UNKNOWN`, the engine computes a fallback diff locally by comparing `old_inputs` against `ignoreChanges`-processed `news` (with secrets and output wrappers unwrapped).
* Modern providers MUST return `DIFF_NONE` or `DIFF_SOME` and MUST NOT return `DIFF_UNKNOWN`.

## 6. `accept_secrets: false` Re-Annotation

* When a provider negotiates `accept_secrets: false` (or prior to `Configure` on a pre-`Handshake` provider), the engine unwraps `Secret` envelopes before sending `CheckConfig2`/`CheckConfig`, `DiffConfig`, and custom resource RPCs, and re-annotates matching output keys on `CheckConfig2`/`CheckConfig`, `Check`, `Create`, and `Update` responses from the request's inputs—strictly unioning input secret annotations so explicit provider-returned `Secret` markers are never stripped (see [KD-17](./known-divergences.md#kd-17)). On `Read` responses, returned outputs are re-annotated from `ReadRequest.properties` (`State`) and returned inputs are re-annotated separately from `ReadRequest.inputs`.
* Providers targeting engines predating `Handshake`-governed config filtering ([KD-01](./known-divergences.md#kd-01)) MUST tolerate unwrapped secrets on `CheckConfig2`/`CheckConfig` and `DiffConfig`.

## 7. `accept_resources: false` Downgrade

* When a provider negotiates `accept_resources: false` (or prior to `Configure` on a pre-`Handshake` provider), the engine downgrades each `ResourceReference` before sending: to its `"id"` for custom resources (subject to unknown filtering if empty) or its `"urn"` string for component resources.
* Providers targeting engines predating `Handshake`-governed config filtering ([KD-01](./known-divergences.md#kd-01)) MUST tolerate downgraded resource references on `CheckConfig2`/`CheckConfig` and `DiffConfig`.

## 8. `supportsPreview: false`

* When a pre-`Handshake` provider reports `supportsPreview: false` (or `PULUMI_DISABLE_PROVIDER_PREVIEW` is set), the engine skips calling `Create` and `Update` during `preview` and echoes input properties verbatim as predicted outputs.
