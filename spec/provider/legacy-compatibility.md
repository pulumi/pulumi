# Legacy Engine and Provider Compatibility

New providers SHOULD implement the modern baseline described in the core chapters (`Handshake` with `accept_secrets: true` and `accept_resources: true`, `CheckConfig2`, `ConfigureRequest.args`, and `DiffResponse` with `hasDetailedDiff: true`).

This document consolidates the backward-compatibility fallback paths retained by the Pulumi engine for older providers (and compatibility recommendations for providers targeting older engines).

## 1. Pre-`Handshake` Capability Negotiation

* If `Handshake` returns `codes.Unimplemented`, the engine proceeds and derives `accept_secrets`, `accept_resources`, `supportsPreview`, `accept_outputs`, and `supports_autonaming_configuration` from `ConfigureResponse` instead.
* Handshake-only capabilities (`accepts_byte_string`, `accepts_outputs_in_invoke`, `accepts_outputs_in_call`, `accepts_outputs_in_check`) default to `false` when `Handshake` is unimplemented.
* Providers implementing `Handshake` SHOULD still return matching capability flags (and `supportsPreview: true`) in `ConfigureResponse` for compatibility with older engines.

## 2. `CheckConfig` Fallback

* The engine calls `CheckConfig2` first and falls back to `CheckConfig` only on `codes.Unimplemented`.
* If `CheckConfig` also returns `codes.Unimplemented` (or legacy logical-unimplemented errors from older `pulumi-nodejs` or `kubernetes` providers), the engine treats configuration as valid and returns `news` unchanged.

## 3. Deprecated `ConfigureRequest.variables`

* In addition to `ConfigureRequest.args`, the engine still populates the deprecated `variables` map (`<pkg>:config:<key>`, excluding `"version"`, secrets stripped, non-strings JSON-encoded).
* Modern providers MUST read from `ConfigureRequest.args` and ignore `variables`.

## 4. `DiffConfig` Fallback

* If `DiffConfig` returns `codes.Unimplemented` or `DiffChanges.DIFF_UNKNOWN` (or legacy Kubernetes unmarshal errors), the engine computes equality locally (`oldOutputs == filteredNewInputs`) and treats differences as in-place updates (never replacements).

## 5. `DIFF_UNKNOWN` Fallback

* When `Diff` returns `DiffChanges.DIFF_UNKNOWN`, the engine computes a fallback diff locally by comparing `old_inputs` against `ignoreChanges`-processed `news` (with secrets and output wrappers unwrapped).
* Modern providers MUST return `DIFF_NONE` or `DIFF_SOME` and MUST NOT return `DIFF_UNKNOWN`.

## 6. `accept_secrets: false` Re-Annotation

* When a provider negotiates `accept_secrets: false`, the engine unwraps `Secret` envelopes before sending custom resource RPCs and re-annotates matching output keys on `Check`, `Create`, `Read`, and `Update` responses from the request's inputs.

## 7. `accept_resources: false` Downgrade

* When a provider negotiates `accept_resources: false`, the engine downgrades each `ResourceReference` before sending: to its `"id"` for custom resources (subject to unknown filtering if empty) or its `"urn"` string for component resources.

## 8. `supportsPreview: false`

* When a pre-`Handshake` provider reports `supportsPreview: false` (or `PULUMI_DISABLE_PROVIDER_PREVIEW` is set), the engine skips calling `Create` and `Update` during `preview` and echoes input properties verbatim as predicted outputs.
