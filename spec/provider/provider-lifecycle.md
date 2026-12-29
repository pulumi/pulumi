# Provider Lifecycle and Configuration

A Pulumi resource provider runs as a separate process (typically `pulumi-resource-<name>`) exposing the `pulumirpc.ResourceProvider` gRPC service. Within a Pulumi stack, each configured provider instance is also modeled as a custom provider resource (`pulumi:providers:<pkg>`) whose `Check`, `Diff`, `Create`, `Update`, and `Same` engine steps drive `CheckConfig2`/`CheckConfig`, `DiffConfig`, and `Configure`.

The Go examples throughout this document come directly from a compiled, tested reference provider (`kv`) in [refprovider/provider.go](../../pkg/engine/lifecycletest/providerspec/refprovider/provider.go) and are exercised against the real Pulumi deployment engine in [provider_lifecycle_test.go](../../pkg/engine/lifecycletest/providerspec/provider_lifecycle_test.go).

## High-Level Provider Lifecycle

```text
spawn process & read TCP port from stdout
  -> Handshake -> [Attach in debug-attach mode]
  -> GetPluginInfo
  -> [optional] GetSchema (for SDK/import/tooling)
  -> CheckConfig2 (fallback: CheckConfig)      [when inputs come from program]
  -> DiffConfig                                [when updating an existing provider resource]
  -> Configure                                 [skipped if any non-"version" input is unknown]
  -> Resource / Function RPCs (Check, Diff, Create, Read, Update, Delete, ...;
       switching a resource's provider reference may also call DiffConfig on the new
       registered provider, both after Configure and when Configure was skipped due to
       unknown inputs)
  -> Cancel
  -> Close (gRPC close + process termination)
```

## 1. Process Startup and Connection

### Engine

* In normal spawn mode, the engine launches the provider binary with `[--logtostderr] [-v=N] [--tracing ...] <engine_address>` and reads the first line written to `stdout` as the loopback TCP port number on which the provider's gRPC server is listening.
* In debug-attach mode (`PULUMI_DEBUG_PROVIDERS`), the engine skips spawning, dials `127.0.0.1:<port>`, calls `Handshake` (populating `engine_address` while omitting `root_directory` and `program_directory`), and then calls `Attach` with the engine address (retained for pre-`Handshake` debug providers). Each provider instance has a single Configure-once client lifecycle; debug-attach mode requires a fresh endpoint per provider instance rather than multiplexing multiple client lifecycles onto one process. Providers implementing `Attach` SHOULD handle an already-initialized engine client cleanly (for example, reusing or replacing it without leaking the prior connection).
* After dialing, the engine waits for gRPC readiness and calls `Handshake`, retrying on `codes.Unavailable`.

### Provider

* On startup, a provider MUST bind a gRPC server implementing `pulumirpc.ResourceProvider` on loopback (`127.0.0.1`), write only the decimal port number followed by a newline (`\n`) to `stdout`, and flush `stdout` before serving requests. Subsequent logs MUST be sent via the `pulumirpc.Engine.Log` RPC or `stderr`, not `stdout`.

## 2. `Handshake` and Capability Negotiation

### Engine

* `Handshake` MUST be the first RPC called on a newly started provider process. The current engine sets:
  * `engine_address`: gRPC address of the `pulumirpc.Engine` service
  * `root_directory`, `program_directory`: plugin directory (omitted in attach mode)
  * `configure_with_urn`: `true`
  * `supports_views`: `true`
  * `supports_refresh_before_update`: `true` (unless disabled via `PULUMI_DISABLE_REFRESH_BEFORE_UPDATE`)
  * `invoke_with_preview`: `true`
  * `accepts_byte_string`: `true`
  * `sends_old_outputs_to_check`: `true`
  * `accepts_outputs_in_invoke`: `true`
  * `accepts_outputs_in_call`: `true`
  * `accepts_outputs_in_check`: `false` *(intentionally deferred out of the v1 core baseline until engine support ships)*
  * Optional `mapper_target`, `loader_target`, `resolver_target` when available.
* When `Handshake` succeeds, the engine unconditionally assumes `supportsPreview = true` for that provider and ignores `ConfigureResponse` capability flags.
* *(Legacy)* If `Handshake` returns `codes.Unimplemented`, the engine proceeds and derives capabilities from `ConfigureResponse` instead (leaving handshake-only capabilities such as `accepts_byte_string` as `false`). After connection retries on `codes.Unavailable` are exhausted, any other gRPC error from `Handshake` aborts provider startup.

### Provider

* A modern provider MUST implement `Handshake` and return its supported capabilities (`accept_secrets`, `accept_resources`, `accept_outputs`, `supports_autonaming_configuration`, `accepts_byte_string`, and any opted-in output flags). `Handshake` is authoritative on modern engines.
* *(Compatibility with older engines)* Providers targeting pre-`Handshake` engines MUST return matching values for `acceptSecrets`, `acceptResources`, `acceptOutputs`, `supports_autonaming_configuration`, and `supportsPreview: true` in `ConfigureResponse`. Providers targeting only `Handshake`-capable engines MAY omit those fields (see [Legacy Compatibility](./legacy-compatibility.md#1-pre-handshake-capability-negotiation)).

> [!NOTE]
> **Current proto divergence ([KD-14](./known-divergences.md#kd-14)):** `proto/pulumi/provider.proto` comments currently state unconditionally that `Handshake`-implementing providers *must* support and return `true` for `acceptSecrets` and `acceptResources`, and that `ConfigureResponse` flags *must* match `Handshake` (with `supportsPreview: true`), even though modern engines accept `false` in `Handshake` and ignore `ConfigureResponse` capability flags once `Handshake` succeeds.

### Example

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/provider.go#handshake -->
```go
func (p *Provider) Handshake(
	_ context.Context, _ *pulumirpc.ProviderHandshakeRequest,
) (*pulumirpc.ProviderHandshakeResponse, error) {
	return &pulumirpc.ProviderHandshakeResponse{
		AcceptSecrets:     true,
		AcceptResources:   true,
		AcceptsByteString: true,
	}, nil
}
```

## 3. `GetPluginInfo` and `GetSchema`

### Engine

* After `Handshake`, the host calls `GetPluginInfo` (except for Git plugins with an explicit override version, where the client satisfies `GetPluginInfo` locally without a wire RPC). If `GetPluginInfo` fails, the host sends `Cancel` (5s timeout) and closes the provider.

### Provider

* `GetPluginInfo` MUST return the provider's semver version string in `PluginInfo.version`.
* `GetSchema` MUST return a valid JSON-encoded Pulumi Package Schema conforming to the Pulumi metaschema describing the provider's `config`, `resources`, `types`, and `functions`.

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

`CheckConfig2` (and its predecessor `CheckConfig`) validates user-supplied provider configuration and computes any dynamic defaults. It is invoked when provider inputs originate from a program or CLI config; it is skipped when reusing already-checked inputs from state (for example during `refresh` or `destroy`).

### Engine

* Before calling `CheckConfig2`/`CheckConfig`, the engine strips `__internal` metadata from provider inputs while retaining `"version"`.
* The engine MUST call `CheckConfig2` first (`urn`, `name`, `type`, `old_inputs`, `new_inputs`). Only if `CheckConfig2` returns `codes.Unimplemented` MUST the engine fall back to `CheckConfig` (`urn`, `name`, `type`, `olds`, `news`). `CheckConfigRequest.old_outputs` and `random_seed` are optional fields reserved for future use and currently unpopulated by the engine; `CheckConfigFailure.hint` is recorded out-of-band via `HintRecorder` and `remediations` are consumed by direct callers such as `pulumi new` (neither flows through `Registry.Check`).
* *(Legacy)* If `CheckConfig` also returns `codes.Unimplemented`, the engine treats configuration as valid and uses `news` unchanged.
* The engine MUST filter `CheckConfig2`/`CheckConfig` inputs according to the provider's `Handshake`-negotiated `accept_secrets`, `accept_resources`, and `accepts_byte_string` capabilities (falling back to unwrapped secrets, downgraded resource references, and UTF-8-only strings when `Handshake` is unimplemented or returns `false`), and MUST allow `Unknown` values during `preview` while rejecting unexpected `Unknown` values on both incoming inputs and returned `inputs` during non-preview `CheckConfig2`/`CheckConfig`.

> [!NOTE]
> **Current engine divergence ([KD-01](./known-divergences.md#kd-01), [KD-17](./known-divergences.md#kd-17)):** `provider_plugin.go` currently ignores `Handshake` capabilities on `CheckConfig`/`CheckConfig2` (always stripping secrets and resource references, re-annotating secrets onto returned `inputs` from `news`—which can also strip a provider-added outer `Secret` marker on a plain input object per `KD-17`—and omitting `RejectNonUTF8Strings`), and `Registry.Check` currently hardcodes `AllowUnknowns: true` even during non-preview updates.
* Before publishing a candidate provider in the registry, the engine MUST validate `"version"` in returned `inputs`: if the provider omits `"version"`, the engine restores `"version"` from `news`; if the provider returns a non-string `"version"`, alters `"version"`, or adds an unsolicited `"version"` when `news` omitted it, the engine MUST fail the check without panicking. The engine also restores `__internal` metadata.
* If `CheckConfig2`/`CheckConfig` fails validation or returns an error or non-empty `failures`, the engine MUST close and evict the unconfigured candidate provider from the registry and fail provider registration.

> [!NOTE]
> **Current engine divergence ([KD-19](./known-divergences.md#kd-19)):** `Registry.Check` currently registers the candidate provider in the registry map before validating `"version"`, leaking the candidate entry on rejection and panicking if returned `"version"` is not a string.

### Provider

* `CheckConfig2`/`CheckConfig` MUST be deterministic (given the same inputs and prior config) and MUST NOT perform mutating cloud operations. Providers MUST NOT assume `CheckConfigRequest.old_outputs` or `random_seed` are populated.
* *(Compatibility with older engines)* Providers targeting engines predating `Handshake`-governed config filtering ([KD-01](./known-divergences.md#kd-01)) MUST tolerate unwrapped secrets and downgraded resource references in `CheckConfig2`/`CheckConfig` requests.
* When `failures` is empty, returned `inputs` MUST conform to the provider's schema for `config` and SHOULD preserve the user's original representation where possible (because checked inputs are persisted to state and shown in diffs). Provider-private `__`-prefixed keys (other than engine-reserved `"__internal"`) SHOULD be avoided in new providers — while the current engine treats `__`-prefixed keys as internal (`IsInternalPropertyKey`, hidden from CLI diff display and update plans for legacy frameworks such as `tfbridge` and `pulumi-go-provider`), any framework that emits them MUST ignore them when computing `DiffConfig`.
* A provider MUST NOT alter `"version"` or write `"__internal"` in returned `inputs`.
* Validation errors SHOULD be returned as structured `failures` (`property`, `reason`, and on `CheckConfig2` optional `remediations` and `hint`) rather than raw gRPC errors whenever inputs are invalid.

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

`DiffConfig` compares a provider's prior configuration against its new checked configuration to decide whether existing resources managed by that provider can still be managed by the new configuration or must be replaced.

### Engine

* The engine calls `DiffConfig` with `urn`, `name`, `type`, `old_inputs` (prior checked config), `olds` (prior provider outputs), `news` (new checked config), and `ignoreChanges`. `id` is empty. The engine MUST filter property maps according to the provider's `Handshake`-negotiated `accept_secrets`, `accept_resources`, and `accepts_byte_string` capabilities (falling back when `Handshake` is absent or returns `false`), and allow `Unknown` values when unknowns are permitted (such as during `preview` and speculative dependent diffs during real updates).

> [!NOTE]
> **Current engine divergence ([KD-01](./known-divergences.md#kd-01)):** `provider_plugin.go` currently always strips secrets and resource references, omits `RejectNonUTF8Strings`, and ignores `req.AllowUnknowns` (always setting `KeepUnknowns: true`) on `DiffConfig`.
* *(Legacy)* If `DiffConfig` returns `codes.Unimplemented` or `DiffChanges.DIFF_UNKNOWN` (with no replacement keys), the engine computes equality locally (`oldOutputs == filteredNewInputs`) and treats differences as in-place updates.
* If `DiffConfig` indicates replacement (either via non-empty `replaces` or any `*_REPLACE` entry in `detailedDiff`), the engine schedules replacement of the provider resource:
  * Under **delete-before-replace (DBR)**, the engine unconditionally replaces every managed custom resource referencing that provider, keeping the borrowed live old provider usable until its own delete step completes (or cleanly evicting and reloading it from prior state; see [KD-06](./known-divergences.md#kd-06)).
  * Under **create-before-delete (CBD)**—and whenever a resource switches between distinct non-aliased provider references—the engine evaluates each affected dependent resource by calling `DiffConfig` **on the new registered provider** with the old and new provider configurations, replacing that resource if `DiffConfig` indicates replacement. This per-dependent `DiffConfig` runs both after `Configure` and when the wire `Configure` call was skipped due to unknown inputs. Providers MUST therefore handle `DiffConfig` both before and after `Configure`.

### Provider

* `DiffConfig` MUST satisfy the same `DiffResponse` invariants as `Diff` (see [Custom Resources](./custom-resources.md#2-diff)); in particular, providers MUST NOT return `DIFF_UNKNOWN` or combine `DIFF_NONE` with non-empty `diffs`, `replaces`, or `detailedDiff`.
* `DiffConfig` MUST ONLY indicate replacement when the new configuration changes the provider's **management boundary** such that resource IDs from the old configuration no longer identify the same physical objects (for example, changing AWS region, Kubernetes cluster, or target database)—or, conservatively during `preview`, when such a management-boundary property becomes `Unknown` (so previews never understate a potential cascading replacement). Credential rotation (for example, changing an access key or OIDC token for the same account/region) MUST NOT trigger replacement. Whenever new configuration values require reconfiguring the live provider instance, `DiffConfig` MUST return `DIFF_SOME` (not `DIFF_NONE`).
* *(Compatibility with older engines)* Providers targeting engines predating `Handshake`-governed config filtering ([KD-01](./known-divergences.md#kd-01)) MUST tolerate unwrapped secrets and downgraded resource references in `DiffConfig` requests.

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
  * `args`: checked configuration map (including `"version"`, and — for backwards compatibility with pre-`Handshake` callers per `provider.proto` — preserving `Secret` and `ResourceReference` envelopes regardless of `Handshake`)
  * `variables`: *(deprecated)* string map `<pkg>:config:<key>` excluding `"version"`, with secrets stripped and non-strings JSON-encoded
  * `acceptSecrets: true`, `acceptResources: true`, `sends_old_inputs: true`, `sends_old_inputs_to_delete: true` *(legacy pre-`Handshake` engine advertisements; modern providers MAY ignore these flags)*
  * `id`, `urn`, `name`, `type` (when `configure_with_urn: true`).

* On a provider `Same` step (`DiffConfig` returned `DIFF_NONE`), the engine intentionally configures the live provider instance with `old.Inputs` (preserving consistency with already-configured providers during `up --refresh`) while persisting the newly checked `new.Inputs` into state as the next deployment's baseline.

> [!NOTE]
> **Current engine divergence ([KD-03](./known-divergences.md#kd-03), [KD-07](./known-divergences.md#kd-07)):** Constructing deprecated `variables` via `removeSecrets` currently panics if a `ResourceReference` is present in configuration inputs (`KD-07`), and CLI `pulumi import` currently configures newly registered providers with pre-`CheckConfig` inputs (`KD-03`).
* If `Configure` fails with gRPC error details containing `pulumirpc.ConfigureErrorMissingKeys`, the engine formats each `MissingKey` into an actionable missing-config error referencing the Pulumi config key name.
* **Unknown-config short-circuit:** If *any* non-`"version"` configuration input contains an `Unknown` value (typically during `preview` when provider config depends on a not-yet-created resource), the engine **MUST NOT call `Configure`**. Instead, it marks the provider as having unknown configuration:
  * Subsequent `Check` calls skip the RPC and return `news` unchanged.
  * Subsequent `Diff` calls skip the RPC and return `DiffUnavailableError` (causing the engine to warn and conservatively plan an update).
  * Subsequent `Create` and `Update` calls with `preview: true` skip the RPC and return empty outputs (or inputs under legacy preview).
  * Subsequent `Read` calls skip the RPC and return empty inputs/outputs with `StatusUnknown`.
  * Non-preview `Create`, `Update`, and `Delete` cannot run on an unconfigured provider.

### Provider

* Providers MUST read configuration from `ConfigureRequest.args` (not the deprecated `variables` map) and MUST handle `Secret` envelopes inside `args` even if they do not set `accept_secrets: true`.
* If required configuration keys are missing, the provider SHOULD return a gRPC error with `ConfigureErrorMissingKeys` details using **Pulumi config key names** (`<pkg>:<key>`, e.g. `kv:apiToken`, matching `pulumi config set <name> <value>` — not upstream/internal names).
* Providers MAY assume at most one `Configure` call per provider client instance (in normal spawn mode, one instance per process; in `PULUMI_DEBUG_PROVIDERS` attach mode, one dedicated endpoint per provider instance).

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
		AcceptSecrets:   true,
		AcceptResources: true,
		SupportsPreview: true,
	}, nil
}
```

## 7. `Cancel` and Shutdown

### Engine

* On user cancellation, the engine invokes `Cancel` on live providers (30s timeout). On normal teardown (`ReleaseContext` / `Host.Close` / provider close), the engine invokes `Cancel` (5s timeout) before closing the gRPC connection and terminating the process (interrupt, 5s grace period, then force kill).
* `Cancel` returning `codes.Unimplemented` is treated as acknowledged by the engine.
* Deleting a provider resource in a stack never calls `ResourceProvider.Delete`; the engine removes the provider from its registry and shuts down the plugin process.

### Provider

* `Cancel` MUST be non-blocking and advisory: the provider SHOULD signal cancellation to all in-flight RPCs (such as polling loops in `Create`/`Update`/`Delete`) and return from `Cancel` promptly.
* When an in-flight `Create` or `Update` is canceled after creating or mutating a remote object, the provider SHOULD return `ErrorResourceInitFailed` containing the created ID and known partial state so the engine does not leak the resource.

### Example

<!-- spec-embed: pkg/engine/lifecycletest/providerspec/refprovider/provider.go#cancel -->
```go
func (p *Provider) Cancel(_ context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	// Advisory and non-blocking: signal in-flight RPCs to stop and return promptly.
	p.cancelAll()
	return &emptypb.Empty{}, nil
}
```
