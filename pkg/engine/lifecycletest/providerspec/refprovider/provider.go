// Copyright 2026, Pulumi Corporation.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package refprovider implements a minimal, in-memory pulumirpc.ResourceProviderServer
// whose methods are embedded as live Go examples in spec/provider/ and exercised
// against the real Pulumi deployment engine over gRPC.
package refprovider

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"sync"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/pulumi/pulumi/sdk/v3/go/propertyrpc"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

// Store is a thread-safe in-memory backend shared across provider instances in tests,
// partitioned by management-boundary namespace (namespace -> id -> ItemRecord).
type Store struct {
	mu    sync.Mutex
	items map[string]map[string]ItemRecord
	next  int
}

// NewStore creates an empty in-memory Store.
func NewStore() *Store {
	return &Store{items: map[string]map[string]ItemRecord{}}
}

// Provider is a minimal reference implementation of pulumirpc.ResourceProviderServer
// managing a single custom resource type ("kv:index:Item") in an in-memory Store.
type Provider struct {
	pulumirpc.UnimplementedResourceProviderServer

	version string
	store   *Store

	mu        sync.Mutex
	namespace string
	apiToken  string
	opCtx     context.Context
	cancelAll context.CancelFunc
}

// New constructs a new reference Provider backed by store.
func New(store *Store) *Provider {
	if store == nil {
		store = NewStore()
	}
	opCtx, cancelAll := context.WithCancel(context.Background())
	return &Provider{
		version:   "1.0.0",
		store:     store,
		opCtx:     opCtx,
		cancelAll: cancelAll,
	}
}

// Namespace returns the configured management-boundary namespace.
func (p *Provider) Namespace() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.namespace
}

// Canceled reports whether Cancel has been invoked on this provider instance.
func (p *Provider) Canceled() bool {
	return p.opCtx.Err() != nil
}

// [spec:handshake]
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

// [/spec:handshake]

// [spec:info-and-schema]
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

// [/spec:info-and-schema]

// [spec:check-config]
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

// [/spec:check-config]

// CheckConfig supports callers that do not implement CheckConfig2.
func (p *Provider) CheckConfig(
	ctx context.Context, req *pulumirpc.CheckRequest,
) (*pulumirpc.CheckResponse, error) {
	resp, err := p.CheckConfig2(ctx, &pulumirpc.CheckConfigRequest{
		Urn:       req.GetUrn(),
		Name:      req.GetName(),
		Type:      req.GetType(),
		OldInputs: req.GetOlds(),
		NewInputs: req.GetNews(),
	})
	if err != nil {
		return nil, err
	}
	failures := make([]*pulumirpc.CheckFailure, 0, len(resp.GetFailures()))
	for _, f := range resp.GetFailures() {
		failures = append(failures, &pulumirpc.CheckFailure{
			Property: f.GetProperty(),
			Reason:   f.GetReason(),
		})
	}
	return &pulumirpc.CheckResponse{
		Inputs:   resp.GetInputs(),
		Failures: failures,
	}, nil
}

// [spec:diff-config]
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

// [/spec:diff-config]

func propertyDiffKind(hasOld, hasNew, isReplace bool) pulumirpc.PropertyDiff_Kind {
	switch {
	case !hasOld && hasNew:
		if isReplace {
			return pulumirpc.PropertyDiff_ADD_REPLACE
		}
		return pulumirpc.PropertyDiff_ADD
	case hasOld && !hasNew:
		if isReplace {
			return pulumirpc.PropertyDiff_DELETE_REPLACE
		}
		return pulumirpc.PropertyDiff_DELETE
	default:
		if isReplace {
			return pulumirpc.PropertyDiff_UPDATE_REPLACE
		}
		return pulumirpc.PropertyDiff_UPDATE
	}
}

// [spec:configure]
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

// [/spec:configure]

// [spec:cancel]
func (p *Provider) Cancel(_ context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	// Advisory and non-blocking: signal in-flight RPCs to stop and return promptly.
	p.cancelAll()
	return &emptypb.Empty{}, nil
}

// [/spec:cancel]
