# Legacy engine and provider compatibility

New providers SHOULD implement the modern baseline described in the core chapters: `Handshake` (with `accept_secrets: true` and `accept_resources: true`), `CheckConfig2`, `ConfigureRequest.args`, and `DiffResponse` with `hasDetailedDiff: true`.

This page documents two sets of compatibility rules:

1. Fallback paths the Pulumi engine retains for older providers.
2. Conditional requirements for providers that choose to support older engines.

These requirements apply only when targeting engines or providers that predate the superseding RPC or field.

## 1. Pre-`Handshake` capability negotiation

* If `Handshake` returns `UNIMPLEMENTED`, the engine derives `accept_secrets`, `accept_resources`, `supportsPreview`, `accept_outputs`, and `supports_autonaming_configuration` from `ConfigureResponse`.
* Handshake-only capabilities (`accepts_byte_string`, `accepts_outputs_in_invoke`, `accepts_outputs_in_call`, and `accepts_outputs_in_check`) default to `false` when `Handshake` is unimplemented.
* Providers targeting pre-`Handshake` engines MUST return matching values for `acceptSecrets`, `acceptResources`, `acceptOutputs`, `supports_autonaming_configuration`, and `supportsPreview: true` in `ConfigureResponse`. Otherwise older engines treat those capabilities as unsupported (see [KD-14](./known-divergences.md#kd-14) for a current Go server adapter gap).
* Providers targeting only `Handshake`-capable engines MAY omit those fields in `ConfigureResponse`.

## 2. `CheckConfig` fallback

* The engine calls `CheckConfig2` first and falls back to `CheckConfig` only when `CheckConfig2` returns `UNIMPLEMENTED`.
* Providers targeting pre-`CheckConfig2` engines MUST also implement `CheckConfig`. Providers targeting only `CheckConfig2`-capable engines MAY leave `CheckConfig` unimplemented.
* If `CheckConfig` returns `UNIMPLEMENTED` (or a legacy logical-unimplemented error from older `pulumi-nodejs` or `kubernetes` providers), the engine treats the configuration as valid and uses the request inputs unchanged.

## 3. Deprecated `ConfigureRequest.variables`

* Alongside `ConfigureRequest.args`, the engine still populates the deprecated `variables` map (`<pkg>:config:<key>`, excluding `"version"`, with secrets stripped and non-strings JSON-encoded).
* Modern providers MUST read from `ConfigureRequest.args` and ignore `variables`.

## 4. `DiffConfig` fallback

* The engine computes equality locally (comparing prior outputs to filtered new inputs) and treats differences as in-place updates when `DiffConfig` returns:
  * `UNIMPLEMENTED`
  * `DiffChanges.DIFF_UNKNOWN`
  * Legacy logically-unimplemented errors (NodeJS dynamic-provider `INTERNAL` or Kubernetes `UNKNOWN` containing `"Unimplemented"`)
  * Legacy Kubernetes unmarshal errors
* Providers MUST NOT combine `DIFF_UNKNOWN` with non-empty `replaces` or `*_REPLACE` entries in `detailedDiff`.

## 5. `DIFF_UNKNOWN` fallback

* When `Diff` returns `DiffChanges.DIFF_UNKNOWN`, the engine computes a fallback diff locally by comparing `old_inputs` against `ignoreChanges`-processed `news` (with secret and output wrappers unwrapped).
* Modern providers MUST return `DIFF_NONE` or `DIFF_SOME` and MUST NOT return `DIFF_UNKNOWN`.

## 6. Secret re-annotation when `accept_secrets` is `false`

* When a provider negotiates `accept_secrets: false` (or before `Configure` on a pre-`Handshake` provider), the engine unwraps `Secret` envelopes before sending config and custom-resource RPCs.
* The engine re-annotates matching output keys on `CheckConfig2`, `CheckConfig`, `Check`, `Create`, and `Update` responses from the request's inputs. It MUST union input secret annotations with provider-returned secret markers so explicit provider markers are never stripped (see [KD-17](./known-divergences.md#kd-17)).
* On `Read` responses, the engine re-annotates returned outputs from `ReadRequest.properties` and returned inputs from `ReadRequest.inputs`.
* Providers targeting engines that predate `Handshake`-governed config filtering ([KD-01](./known-divergences.md#kd-01)) MUST tolerate unwrapped secrets in `CheckConfig2`, `CheckConfig`, and `DiffConfig`.

## 7. Resource reference downgrade when `accept_resources` is `false`

* When a provider negotiates `accept_resources: false` (or before `Configure` on a pre-`Handshake` provider), the engine downgrades each `ResourceReference` before sending. Custom resources become their `"id"` (subject to unknown filtering if empty), and component resources become their `"urn"`.
* Providers targeting engines that predate `Handshake`-governed config filtering ([KD-01](./known-divergences.md#kd-01)) MUST tolerate downgraded resource references in `CheckConfig2`, `CheckConfig`, and `DiffConfig`.

## 8. Preview skipping when `supportsPreview` is `false`

* When a pre-`Handshake` provider reports `supportsPreview: false` (or `PULUMI_DISABLE_PROVIDER_PREVIEW` is set), the engine skips calling `Create` and `Update` during `preview` and echoes input properties verbatim as predicted outputs.
