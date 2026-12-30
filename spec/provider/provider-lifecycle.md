# Provider lifecycle and configuration

A Pulumi resource provider runs as a separate process (typically named `pulumi-resource-<name>`) exposing the `pulumirpc.ResourceProvider` gRPC service. Inside a Pulumi stack, each configured provider instance is modeled as a custom provider resource (`pulumi:providers:<pkg>`). Its engine lifecycle steps drive `CheckConfig2` (or `CheckConfig`), `DiffConfig`, and `Configure`.

The Go examples in this chapter come from the reference provider (`kv`) in [refprovider/provider.go](../../pkg/engine/lifecycletest/providerspec/refprovider/provider.go) and are tested against the deployment engine in [provider_lifecycle_test.go](../../pkg/engine/lifecycletest/providerspec/provider_lifecycle_test.go).

## Lifecycle overview

```text
spawn process and read TCP port from stdout
  -> Handshake -> [Attach in debug-attach mode]
  -> GetPluginInfo
  -> [optional] GetSchema (for SDK, import, and tooling)
  -> CheckConfig2 (fallback: CheckConfig)      [when inputs come from a program]
  -> DiffConfig                                [when updating an existing provider resource]
  -> Configure                                 [skipped if any non-"version" input is unknown]
  -> Resource and function RPCs (Check, Diff, Create, Read, Update, Delete, ...)
  -> Cancel
  -> Close (gRPC close and process termination)
```

Switching a resource's provider reference can also invoke `DiffConfig` on the new provider after `Configure`, or even when `Configure` was skipped because of unknown inputs.

## 1. Process startup and connection

### Engine

* In normal spawn mode, the engine starts the provider binary with `[--logtostderr] [-v=N] [--tracing ...] <engine_address>`. It reads the first line written to `stdout` as the loopback TCP port number for the provider's gRPC server.
* After dialing the port, the engine waits for gRPC readiness and calls `Handshake`, retrying on gRPC `UNAVAILABLE`.
* In debug-attach mode (`PULUMI_DEBUG_PROVIDERS`), the engine skips spawning and dials `127.0.0.1:<port>`. It calls `Handshake` with `engine_address` populated and `root_directory` and `program_directory` omitted. It then calls `Attach` with the engine address for compatibility with pre-`Handshake` debug providers.
* A provider process can only be configured once. Debug-attach mode requires a separate endpoint for each provider instance rather than sharing one process across instances.

### Provider

* On startup, a provider MUST bind a gRPC server implementing `pulumirpc.ResourceProvider` on loopback (`127.0.0.1`).
* The provider MUST write only the decimal port number followed by a newline (`\n`) to `stdout`, and flush `stdout` before serving requests.
* All subsequent logs MUST go to `pulumirpc.Engine.Log` or `stderr`, never `stdout`.
* Read the engine's gRPC address from `ProviderHandshakeRequest.engine_address`, which is populated in both spawn and debug-attach modes. Fall back to the positional `<engine_address>` CLI argument only when supporting pre-`Handshake` engines.
* A provider implementing `Attach` SHOULD handle an already-initialized engine client cleanly, such as reusing it or closing the prior connection before replacing it.

## 2. `Handshake` and capability negotiation

### Engine

* `Handshake` MUST be the first RPC called on a newly started provider process.
* In `ProviderHandshakeRequest`, the engine sends `engine_address` along with optional `root_directory`, `program_directory`, `mapper_target`, `loader_target`, and `resolver_target` values.
* The engine advertises its supported protocol flags in `ProviderHandshakeRequest`:
  * `configure_with_urn`: `true`
  * `supports_views`: `true`
  * `supports_refresh_before_update`: `true` (unless `PULUMI_DISABLE_REFRESH_BEFORE_UPDATE` is set)
  * `invoke_with_preview`: `true`
  * `accepts_byte_string`: `true`
  * `sends_old_outputs_to_check`: `true`
  * `accepts_outputs_in_invoke`: `true`
  * `accepts_outputs_in_call`: `true`
  * `accepts_outputs_in_check`: `false` (deferred until engine support ships)
* When `Handshake` succeeds, the engine assumes `supportsPreview: true` for that provider and ignores capability flags in `ConfigureResponse`.
* If `Handshake` fails with any gRPC status other than `UNIMPLEMENTED` after `UNAVAILABLE` retries are exhausted, the engine aborts provider startup.
* If `Handshake` returns `UNIMPLEMENTED`, the engine falls back to `ConfigureResponse` capability flags. See [Legacy compatibility](./legacy-compatibility.md#1-pre-handshake-capability-negotiation).

### Provider

* A provider MUST implement `Handshake` and return its supported capabilities:
  * `accept_secrets`: provider preserves `Secret` envelopes on requests and responses.
  * `accept_resources`: provider accepts `ResourceReference` envelopes instead of downgraded IDs or URNs.
  * `accept_outputs`: provider accepts `OutputValue` envelopes as inputs where the engine passes them (used by `Construct`, `Call`, and `Invoke`, not core custom-resource CRUD RPCs today).
  * `supports_autonaming_configuration`: provider honors `CheckRequest.autonaming`.
  * `accepts_byte_string`: provider decodes `ByteString` envelopes for non-UTF-8 strings.
* `Handshake` is authoritative on engines that call it. Providers targeting only `Handshake`-capable engines MAY omit capability flags in `ConfigureResponse`.
* Providers targeting pre-`Handshake` engines MUST return matching capability flags and `supportsPreview: true` in `ConfigureResponse`. See [Legacy compatibility](./legacy-compatibility.md#1-pre-handshake-capability-negotiation).

> [!NOTE]
> Comments in `proto/pulumi/provider.proto` currently require `ConfigureResponse` flags to echo `Handshake` unconditionally. See [KD-14](./known-divergences.md#kd-14).

### Example

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/provider.go#handshake -->
```go
func (p *Provider) Handshake(
	_ context.Context, _ *pulumirpc.ProviderHandshakeRequest,
) (*pulumirpc.ProviderHandshakeResponse, error) {
	return &pulumirpc.ProviderHandshakeResponse{
		AcceptSecrets:                   true,
		AcceptResources:                 true,
		AcceptsByteString:               true,
		SupportsAutonamingConfiguration: true,
	}, nil
}
```

## 3. `GetPluginInfo` and `GetSchema`

### Engine

* After `Handshake`, the host calls `GetPluginInfo`, except for Git plugins with an explicit override version, which the host resolves locally.
* If `GetPluginInfo` fails, the host sends `Cancel` with a 5-second timeout and closes the provider.

### Provider

* `GetPluginInfo` MUST return the provider's semver version string in `PluginInfo.version`.
* `GetSchema` MUST return a valid JSON-encoded Pulumi package schema describing the provider's `config`, `resources`, `types`, and `functions`.

### Example

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/provider.go#info-and-schema -->
```go
func (p *Provider) GetPluginInfo(_ context.Context, _ *emptypb.Empty) (*pulumirpc.PluginInfo, error) {
	return &pulumirpc.PluginInfo{Version: p.version}, nil
}

func (p *Provider) GetSchema(
	_ context.Context, _ *pulumirpc.GetSchemaRequest,
) (*pulumirpc.GetSchemaResponse, error) {
	schema := map[string]any{
		"name":    "kv",
		"version": p.version,
		"config": map[string]any{
			"variables": map[string]any{
				"namespace": map[string]any{"type": "string", "default": "default"},
				"apiToken":  map[string]any{"type": "string", "secret": true},
			},
			"defaults": []string{"namespace"},
		},
		"provider": map[string]any{
			"inputProperties": map[string]any{
				"namespace": map[string]any{"type": "string", "default": "default"},
				"apiToken":  map[string]any{"type": "string", "secret": true},
			},
			"properties": map[string]any{
				"namespace": map[string]any{"type": "string"},
				"apiToken":  map[string]any{"type": "string", "secret": true},
			},
		},
		"resources": map[string]any{
			"kv:index:Item": map[string]any{
				"inputProperties": map[string]any{
					"key":     map[string]any{"type": "string"},
					"value":   map[string]any{"type": "string"},
					"tag":     map[string]any{"type": "string"},
					"content": map[string]any{"$ref": "pulumi.json#/Asset"},
				},
				"requiredInputs": []string{"value"},
				"listInputs": map[string]any{
					"properties": map[string]any{
						"tag": map[string]any{"type": "string"},
					},
				},
				"properties": map[string]any{
					"key":       map[string]any{"type": "string"},
					"value":     map[string]any{"type": "string"},
					"tag":       map[string]any{"type": "string"},
					"content":   map[string]any{"$ref": "pulumi.json#/Asset"},
					"namespace": map[string]any{"type": "string"},
					"etag":      map[string]any{"type": "string"},
				},
				"required": []string{"key", "value", "namespace", "etag"},
			},
		},
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	return &pulumirpc.GetSchemaResponse{Schema: string(raw)}, nil
}
```

## 4. `CheckConfig2` and `CheckConfig`

`CheckConfig2` (and its predecessor `CheckConfig`) validates user-supplied provider configuration and computes dynamic defaults. The engine calls it when provider inputs come from a program or CLI config. It skips the call when reusing already-checked inputs from state, such as during `refresh` or `destroy`.

### Engine

* Before calling `CheckConfig2`, the engine strips `"__internal"` metadata from provider inputs while keeping `"version"`.
* The engine MUST call `CheckConfig2` first with `urn`, `name`, `type`, `old_inputs`, and `new_inputs`. Only if `CheckConfig2` returns `UNIMPLEMENTED` MUST the engine fall back to `CheckConfig` (`urn`, `name`, `type`, `olds`, and `news`).
* `CheckConfigRequest.old_outputs` and `random_seed` are reserved optional fields and are not currently populated by the engine.
* The engine MUST filter request inputs according to the provider's `Handshake` capabilities (`accept_secrets`, `accept_resources`, and `accepts_byte_string`).
* During `preview`, the engine allows `Unknown` values in both request inputs and returned `inputs`. During non-preview operations, the engine MUST reject unexpected `Unknown` values on both incoming and returned `inputs`.
* Before registering the candidate provider, the engine MUST validate `"version"` in returned `inputs`. If the provider omits `"version"`, the engine restores it from the request. If the provider returns a non-string `"version"`, alters `"version"`, or adds `"version"` when the request omitted it, the engine MUST fail the check without panicking. The engine then restores `"__internal"` metadata.
* If `CheckConfig2` returns an error, fails validation, or returns non-empty `failures`, the engine MUST close and evict the unconfigured candidate provider and fail provider registration.
* If `CheckConfig` also returns `UNIMPLEMENTED`, the engine uses the request inputs unchanged. See [Legacy compatibility](./legacy-compatibility.md#2-checkconfig-fallback).

Direct callers such as `pulumi new` may also consume `CheckConfigFailure.remediations`, and the host records `CheckConfigFailure.hint` out of band.

> [!NOTE]
> Today, the engine diverges on capability filtering, non-preview unknowns, whole-object secret re-annotation, and `"version"` validation order. See [KD-01](./known-divergences.md#kd-01), [KD-17](./known-divergences.md#kd-17), and [KD-19](./known-divergences.md#kd-19).

### Provider

* `CheckConfig2` MUST be deterministic for the same inputs and prior configuration, and MUST NOT perform mutating external operations.
* Do not assume `CheckConfigRequest.old_outputs` or `random_seed` are populated.
* When `failures` is empty, returned `inputs` MUST conform to the provider's `config` schema. Preserve the user's original representation where possible because checked inputs are persisted to state and shown in diffs.
* Do not alter `"version"` or write `"__internal"` in returned `inputs`.
* Avoid inventing provider-private `__`-prefixed keys in new providers (other than engine-reserved `"__defaults"`). Legacy frameworks that emit `__`-prefixed keys MUST ignore them when computing `DiffConfig`.
* Report invalid configuration as structured `failures` (`property`, `reason`, and on `CheckConfig2` optional `remediations` and `hint`) rather than raw gRPC errors.
* Providers targeting older engines MUST tolerate unwrapped secrets and downgraded resource references in `CheckConfig2` and `CheckConfig` requests. See [KD-01](./known-divergences.md#kd-01).

### Example

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/provider.go#check-config -->
```go
func (p *Provider) CheckConfig2(
	_ context.Context, req *pulumirpc.CheckConfigRequest,
) (*pulumirpc.CheckConfigResponse, error) {
	news, err := propertyrpc.Unmarshal(req.GetNewInputs())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding config inputs: %v", err)
	}

	checked := news.AsMap()
	var failures []*pulumirpc.CheckConfigFailure

	// Apply a deterministic default for namespace when omitted or empty, while tolerating unknowns.
	if ns, ok := checked["namespace"]; !ok || ns.IsNull() || (ns.IsString() && ns.AsString() == "") {
		checked["namespace"] = property.New("default")
	} else if !ns.IsComputed() && !ns.IsString() {
		failures = append(failures, &pulumirpc.CheckConfigFailure{
			Property: "namespace",
			Reason:   "namespace must be a string",
		})
	}

	// Report invalid or expired credentials as structured CheckConfigFailure values,
	// and ensure schema-secret credentials are marked secret in checked config.
	if tok, ok := checked["apiToken"]; ok && !tok.IsNull() && !tok.IsComputed() {
		if !tok.IsString() {
			failures = append(failures, &pulumirpc.CheckConfigFailure{
				Property: "apiToken",
				Reason:   "apiToken must be a string",
			})
		} else {
			checked["apiToken"] = tok.WithSecret(true)
			if tok.AsString() == "expired" {
				failures = append(failures, &pulumirpc.CheckConfigFailure{
					Property: "apiToken",
					Reason:   "apiToken has expired; refresh your credentials",
					Hint: &pulumirpc.Hint{
						Kind:    pulumirpc.Hint_DYNAMIC_CREDENTIALS,
						Message: "Use short-lived credentials to avoid expired API tokens.",
					},
				})
			}
		}
	}

	// Preserve "version" untouched and never write "__internal".
	return &pulumirpc.CheckConfigResponse{
		Inputs:   propertyrpc.Marshal(property.NewMap(checked)),
		Failures: failures,
	}, nil
}
```

## 5. `DiffConfig`

`DiffConfig` compares a provider's prior configuration against its new checked configuration. It determines whether existing resources managed by that provider can stay under the new configuration or must be replaced.

### Engine

* The engine calls `DiffConfig` with `urn`, `name`, `type`, `old_inputs` (prior checked config), `olds` (prior provider outputs), `news` (new checked config), and `ignoreChanges`. The `id` field is empty.
* The engine MUST filter property maps according to the provider's `Handshake` capabilities (`accept_secrets`, `accept_resources`, and `accepts_byte_string`). It allows `Unknown` values during `preview` and during speculative dependent diffs in real updates.
* If `DiffConfig` indicates replacement (non-empty `replaces` or any `*_REPLACE` entry in `detailedDiff`), the engine replaces the provider resource:
  * Under **delete-before-replace**, the engine replaces every managed custom resource referencing that provider. It keeps the old provider usable until its own delete step completes, or evicts and reloads it from prior state (see [KD-06](./known-divergences.md#kd-06)).
  * Under **create-before-delete**, or when a resource switches between distinct non-aliased provider references, the engine calls `DiffConfig` on the **new registered provider** for each affected dependent resource. If `DiffConfig` reports replacement, the engine replaces that resource.
* That per-dependent `DiffConfig` call runs both after `Configure` and when `Configure` was skipped due to unknown inputs.
* If `DiffConfig` returns `UNIMPLEMENTED` or `DIFF_UNKNOWN`, the engine computes equality locally and treats differences as in-place updates. See [Legacy compatibility](./legacy-compatibility.md#4-diffconfig-fallback).

> [!NOTE]
> Today, the engine strips secrets and resource references on `DiffConfig`, omits non-UTF-8 rejection, and always keeps unknowns. See [KD-01](./known-divergences.md#kd-01).

### Provider

* Providers MUST handle `DiffConfig` both before and after `Configure`.
* `DiffConfig` typically compares `old_inputs` against `news` and sets `PropertyDiff.inputDiff: true` on each entry in `detailedDiff`, telling the CLI to render the "before" value from prior checked inputs rather than outputs.
* `DiffConfig` MUST satisfy the same `DiffResponse` invariants as `Diff` (see [Custom resources: `Diff`](./custom-resources.md#2-diff)). Do not return `DIFF_UNKNOWN`, and do not combine `DIFF_NONE` with non-empty `diffs`, `replaces`, or `detailedDiff`.
* `DiffConfig` MUST indicate replacement only when the new configuration changes the provider's management boundary, meaning old resource IDs no longer identify the same physical objects (for example, changing AWS region, Kubernetes cluster, or target database).
* During `preview`, if a management-boundary property becomes `Unknown`, `DiffConfig` SHOULD report replacement so previews do not understate cascading replacements.
* Rotating credentials for the same target (such as changing an access key or OIDC token for the same account and region) MUST NOT trigger replacement.
* Whenever new configuration values require reconfiguring the live provider instance, `DiffConfig` MUST return `DIFF_SOME`, not `DIFF_NONE`.
* Providers targeting older engines MUST tolerate unwrapped secrets and downgraded resource references in `DiffConfig`. See [KD-01](./known-divergences.md#kd-01).

### Example

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/provider.go#diff-config -->
```go
func (p *Provider) DiffConfig(
	_ context.Context, req *pulumirpc.DiffRequest,
) (*pulumirpc.DiffResponse, error) {
	olds, err := propertyrpc.Unmarshal(req.GetOldInputs())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding old config: %v", err)
	}
	news, err := propertyrpc.Unmarshal(req.GetNews())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding new config: %v", err)
	}

	detailed := map[string]*pulumirpc.PropertyDiff{}
	var diffs, replaces []string

	for _, key := range []string{"namespace", "apiToken"} {
		if slices.Contains(req.GetIgnoreChanges(), key) {
			continue
		}
		oldVal, hasOld := olds.GetOk(key)
		newVal, hasNew := news.GetOk(key)
		if hasOld == hasNew && oldVal.Equals(newVal) {
			continue
		}

		// Changing namespace switches the management boundary, so existing
		// resource IDs no longer identify objects in the new namespace.
		// Rotating apiToken keeps the same management boundary and updates in place.
		isReplace := key == "namespace"
		kind := propertyDiffKind(hasOld, hasNew, isReplace)
		detailed[key] = &pulumirpc.PropertyDiff{Kind: kind, InputDiff: true}
		diffs = append(diffs, key)
		if isReplace {
			replaces = append(replaces, key)
		}
	}

	sort.Strings(diffs)
	sort.Strings(replaces)
	changes := pulumirpc.DiffResponse_DIFF_NONE
	if len(diffs) > 0 {
		changes = pulumirpc.DiffResponse_DIFF_SOME
	}
	return &pulumirpc.DiffResponse{
		Changes:         changes,
		Diffs:           diffs,
		Replaces:        replaces,
		HasDetailedDiff: true,
		DetailedDiff:    detailed,
	}, nil
}
```

## 6. `Configure`

`Configure` initializes a provider instance with checked configuration values. Each provider process receives at most one `Configure` call.

### Engine

* When all non-`"version"` configuration properties are known, the engine calls `Configure` with:
  * `args`: checked configuration map, including `"version"`. `Secret` and `ResourceReference` envelopes are preserved regardless of `Handshake`.
  * `variables` *(deprecated)*: string map keyed by `<pkg>:config:<key>`, excluding `"version"`, with secrets stripped and non-strings JSON-encoded.
  * `id`, `urn`, `name`, and `type` (when `configure_with_urn` is `true`).
  * Legacy pre-`Handshake` flags (`acceptSecrets`, `acceptResources`, `sends_old_inputs`, and `sends_old_inputs_to_delete`, all set to `true`). Modern providers MAY ignore them.
* When `DiffConfig` returns `DIFF_NONE` (a provider `Same` step), the engine configures the live provider with the prior checked inputs and persists the newly checked inputs into state as the next deployment's baseline.
* If `Configure` fails with `pulumirpc.ConfigureErrorMissingKeys` error details, the engine formats each `MissingKey` into a missing-config diagnostic using the Pulumi config key name.
* If any non-`"version"` configuration input contains an `Unknown` value (typically during `preview` when provider config depends on a not-yet-created resource), the engine MUST NOT call `Configure`. Instead, it marks the provider's configuration as unknown and handles subsequent resource calls locally:
  * `Check` skips the RPC and returns `news` unchanged.
  * `Diff` skips the RPC, warns that the diff is unavailable, and conservatively plans an update.
  * `Create` and `Update` with `preview: true` skip the RPC and return empty outputs (or echo inputs under legacy preview).
  * `Read` skips the RPC and returns empty inputs and outputs with an unknown status.
  * Non-preview `Create`, `Update`, and `Delete` cannot run on an unconfigured provider.

> [!NOTE]
> Today, the engine panics if a `ResourceReference` reaches deprecated `variables`, and CLI `pulumi import` configures imported providers with pre-`CheckConfig` inputs. See [KD-03](./known-divergences.md#kd-03) and [KD-07](./known-divergences.md#kd-07).

### Provider

* Providers MUST read configuration from `ConfigureRequest.args` and ignore the deprecated `variables` map.
* Providers MUST handle `Secret` envelopes inside `args`, even if they set `accept_secrets: false`.
* When required configuration keys are missing, return a gRPC error with `ConfigureErrorMissingKeys` details. Use Pulumi config key names (`<pkg>:<key>`, such as `kv:apiToken`, matching `pulumi config set`) rather than upstream or internal field names.
* Providers MAY assume at most one `Configure` call per provider client instance.

### Example

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/provider.go#configure -->
```go
func (p *Provider) Configure(
	_ context.Context, req *pulumirpc.ConfigureRequest,
) (*pulumirpc.ConfigureResponse, error) {
	// Read from Args (not deprecated Variables). propertyrpc.Unmarshal handles
	// Secret envelopes transparently so apiToken works whether secret or plain.
	args, err := propertyrpc.Unmarshal(req.GetArgs())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding configure args: %v", err)
	}

	tok, ok := args.GetOk("apiToken")
	if !ok || tok.IsNull() || !tok.IsString() || tok.AsString() == "" {
		st, detailErr := status.New(codes.InvalidArgument, "missing required configuration").WithDetails(
			&pulumirpc.ConfigureErrorMissingKeys{
				MissingKeys: []*pulumirpc.ConfigureErrorMissingKeys_MissingKey{{
					Name:        "kv:apiToken",
					Description: "API token used to authenticate with the KV store",
				}},
			},
		)
		if detailErr != nil {
			return nil, detailErr
		}
		return nil, st.Err()
	}

	ns := "default"
	if v, hasNS := args.GetOk("namespace"); hasNS {
		if v.IsSecret() {
			return nil, status.Error(codes.InvalidArgument, "namespace is a resource ID prefix and must not be secret")
		}
		if v.IsString() && v.AsString() != "" {
			ns = v.AsString()
		}
	}

	p.mu.Lock()
	p.namespace = ns
	p.apiToken = tok.AsString()
	p.mu.Unlock()

	// Match the capabilities advertised in Handshake for compatibility with older engines.
	return &pulumirpc.ConfigureResponse{
		AcceptSecrets:                   true,
		AcceptResources:                 true,
		SupportsPreview:                 true,
		SupportsAutonamingConfiguration: true,
	}, nil
}
```

## 7. `Cancel` and shutdown

### Engine

* On user cancellation, the engine calls `Cancel` on live providers with a 30-second timeout.
* On normal teardown, the engine calls `Cancel` with a 5-second timeout and closes the gRPC connection. It then sends an interrupt signal to the process, waits up to 5 seconds, and force-kills the process if it has not exited.
* If `Cancel` returns `UNIMPLEMENTED`, the engine treats cancellation as acknowledged.
* Deleting a provider resource from a stack never calls `ResourceProvider.Delete`. The engine removes the provider from its registry and shuts down the process.

### Provider

* `Cancel` MUST be non-blocking and advisory. Signal cancellation to all in-flight RPCs (such as polling loops in `Create`, `Update`, and `Delete`) and return promptly.
* If an in-flight `Create` or `Update` is canceled after creating or mutating a remote object, return `ErrorResourceInitFailed` with the created ID and known partial state so the engine does not leak the resource.

### Example

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/provider.go#cancel -->
```go
func (p *Provider) Cancel(_ context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	// Advisory and non-blocking: signal in-flight RPCs to stop and return promptly.
	p.cancelAll()
	return &emptypb.Empty{}, nil
}
```
