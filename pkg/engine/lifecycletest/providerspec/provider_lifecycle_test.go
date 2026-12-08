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

package providerspec

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/blang/semver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/pulumi/pulumi/pkg/v3/engine"
	lt "github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/framework"
	"github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/providerspec/refprovider"
	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/deploytest"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/sig"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

// recordingServer wraps a real pulumirpc.ResourceProviderServer (typically *refprovider.Provider)
// over loopback gRPC and records every observed wire RPC for engine contract assertions.
type recordingServer struct {
	pulumirpc.ResourceProviderServer

	disableCheckConfig2 bool

	mu               sync.Mutex
	rpcs             []string
	handshakeReqs    []*pulumirpc.ProviderHandshakeRequest
	checkConfig2Reqs []*pulumirpc.CheckConfigRequest
	checkConfigReqs  []*pulumirpc.CheckRequest
	diffConfigReqs   []*pulumirpc.DiffRequest
	configureReqs    []*pulumirpc.ConfigureRequest
	checkReqs        []*pulumirpc.CheckRequest
	diffReqs         []*pulumirpc.DiffRequest
	createReqs       []*pulumirpc.CreateRequest
	readReqs         []*pulumirpc.ReadRequest
	updateReqs       []*pulumirpc.UpdateRequest
	deleteReqs       []*pulumirpc.DeleteRequest
}

func (r *recordingServer) rpcNames() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.rpcs)
}

func (r *recordingServer) Handshake(
	ctx context.Context, req *pulumirpc.ProviderHandshakeRequest,
) (*pulumirpc.ProviderHandshakeResponse, error) {
	r.mu.Lock()
	r.rpcs = append(r.rpcs, "Handshake")
	r.handshakeReqs = append(r.handshakeReqs, req)
	r.mu.Unlock()
	return r.ResourceProviderServer.Handshake(ctx, req)
}

func (r *recordingServer) CheckConfig2(
	ctx context.Context, req *pulumirpc.CheckConfigRequest,
) (*pulumirpc.CheckConfigResponse, error) {
	r.mu.Lock()
	r.rpcs = append(r.rpcs, "CheckConfig2")
	r.checkConfig2Reqs = append(r.checkConfig2Reqs, req)
	r.mu.Unlock()
	if r.disableCheckConfig2 {
		return nil, status.Error(codes.Unimplemented, "CheckConfig2 not implemented")
	}
	return r.ResourceProviderServer.CheckConfig2(ctx, req)
}

func (r *recordingServer) CheckConfig(
	ctx context.Context, req *pulumirpc.CheckRequest,
) (*pulumirpc.CheckResponse, error) {
	r.mu.Lock()
	r.rpcs = append(r.rpcs, "CheckConfig")
	r.checkConfigReqs = append(r.checkConfigReqs, req)
	r.mu.Unlock()
	return r.ResourceProviderServer.CheckConfig(ctx, req)
}

func (r *recordingServer) DiffConfig(
	ctx context.Context, req *pulumirpc.DiffRequest,
) (*pulumirpc.DiffResponse, error) {
	r.mu.Lock()
	r.rpcs = append(r.rpcs, "DiffConfig")
	r.diffConfigReqs = append(r.diffConfigReqs, req)
	r.mu.Unlock()
	return r.ResourceProviderServer.DiffConfig(ctx, req)
}

func (r *recordingServer) Configure(
	ctx context.Context, req *pulumirpc.ConfigureRequest,
) (*pulumirpc.ConfigureResponse, error) {
	r.mu.Lock()
	r.rpcs = append(r.rpcs, "Configure")
	r.configureReqs = append(r.configureReqs, req)
	r.mu.Unlock()
	return r.ResourceProviderServer.Configure(ctx, req)
}

func (r *recordingServer) Check(ctx context.Context, req *pulumirpc.CheckRequest) (*pulumirpc.CheckResponse, error) {
	r.mu.Lock()
	r.rpcs = append(r.rpcs, "Check")
	r.checkReqs = append(r.checkReqs, req)
	r.mu.Unlock()
	return r.ResourceProviderServer.Check(ctx, req)
}

func (r *recordingServer) Diff(ctx context.Context, req *pulumirpc.DiffRequest) (*pulumirpc.DiffResponse, error) {
	r.mu.Lock()
	r.rpcs = append(r.rpcs, "Diff")
	r.diffReqs = append(r.diffReqs, req)
	r.mu.Unlock()
	return r.ResourceProviderServer.Diff(ctx, req)
}

func (r *recordingServer) Create(
	ctx context.Context, req *pulumirpc.CreateRequest,
) (*pulumirpc.CreateResponse, error) {
	r.mu.Lock()
	r.rpcs = append(r.rpcs, "Create")
	r.createReqs = append(r.createReqs, req)
	r.mu.Unlock()
	return r.ResourceProviderServer.Create(ctx, req)
}

func (r *recordingServer) Read(
	ctx context.Context, req *pulumirpc.ReadRequest,
) (*pulumirpc.ReadResponse, error) {
	r.mu.Lock()
	r.rpcs = append(r.rpcs, "Read")
	r.readReqs = append(r.readReqs, req)
	r.mu.Unlock()
	return r.ResourceProviderServer.Read(ctx, req)
}

func (r *recordingServer) Update(
	ctx context.Context, req *pulumirpc.UpdateRequest,
) (*pulumirpc.UpdateResponse, error) {
	r.mu.Lock()
	r.rpcs = append(r.rpcs, "Update")
	r.updateReqs = append(r.updateReqs, req)
	r.mu.Unlock()
	return r.ResourceProviderServer.Update(ctx, req)
}

func (r *recordingServer) Delete(ctx context.Context, req *pulumirpc.DeleteRequest) (*emptypb.Empty, error) {
	r.mu.Lock()
	r.rpcs = append(r.rpcs, "Delete")
	r.deleteReqs = append(r.deleteReqs, req)
	r.mu.Unlock()
	return r.ResourceProviderServer.Delete(ctx, req)
}

func (r *recordingServer) Cancel(ctx context.Context, req *emptypb.Empty) (*emptypb.Empty, error) {
	r.mu.Lock()
	r.rpcs = append(r.rpcs, "Cancel")
	r.mu.Unlock()
	return r.ResourceProviderServer.Cancel(ctx, req)
}

func serveRefProvider(t *testing.T, srv pulumirpc.ResourceProviderServer) (plugin.Provider, error) {
	t.Helper()

	stop := make(chan bool)
	handle, err := rpcutil.ServeWithOptions(rpcutil.ServeOptions{
		Cancel: stop,
		Init: func(g *grpc.Server) error {
			pulumirpc.RegisterResourceProviderServer(g, srv)
			return nil
		},
	})
	if err != nil {
		return nil, err
	}

	addr := fmt.Sprintf("127.0.0.1:%d", handle.Port)
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		close(stop)
		<-handle.Done
		return nil, err
	}

	t.Cleanup(func() {
		_ = conn.Close()
		close(stop)
		<-handle.Done
	})

	v := semver.MustParse("1.0.0")
	return plugin.NewProviderWithVersionOverride(nil, pulumirpc.NewResourceProviderClient(conn), false, &v), nil
}

func runKVProgram(
	t *testing.T,
	snap *deploy.Snapshot,
	dryRun bool,
	newServer func() pulumirpc.ResourceProviderServer,
	provInputs property.Map,
	itemValue string,
) (*deploy.Snapshot, []string, error) {
	t.Helper()

	v := semver.MustParse("1.0.0")
	loader := deploytest.NewProviderLoader("kv", v, func() (plugin.Provider, error) {
		return serveRefProvider(t, newServer())
	}, deploytest.WithHandshake)

	programF := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		provResp, err := monitor.RegisterResource(
			providers.MakeProviderType("kv"),
			"kv-prov",
			true,
			deploytest.ResourceOptions{
				Inputs:  provInputs,
				Version: v.String(),
			},
		)
		if err != nil {
			return err
		}
		provRef, err := providers.NewReference(provResp.URN, provResp.ID)
		if err != nil {
			return err
		}
		_, err = monitor.RegisterResource("kv:index:Item", "itemA", true, deploytest.ResourceOptions{
			Inputs:   property.NewMap(map[string]property.Value{"value": property.New(itemValue)}),
			Provider: provRef.String(),
		})
		return err
	})

	p := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T:                t,
			SkipDisplayTests: true,
			HostF:            deploytest.NewPluginHostF(nil, nil, programF, nil, nil, loader),
		},
	}

	var (
		diagMu     sync.Mutex
		diagErrors []string
	)
	validate := func(
		_ workspace.Project,
		_ deploy.Target,
		_ engine.JournalEntries,
		events []engine.Event,
		err error,
	) error {
		diagMu.Lock()
		defer diagMu.Unlock()
		for _, evt := range events {
			if evt.Type == engine.DiagEvent {
				payload := evt.Payload().(engine.DiagEventPayload)
				if payload.Severity == diag.Error {
					diagErrors = append(diagErrors, payload.Message)
				}
			}
		}
		return err
	}

	nextSnap, err := lt.TestOp(engine.Update).RunStep(
		p.GetProject(), p.GetTarget(t, snap), p.Options, dryRun, nil, validate, t.Name(),
	)
	return nextSnap, diagErrors, err
}

func findItemState(t *testing.T, snap *deploy.Snapshot) *pkgresource.State {
	t.Helper()
	require.NotNil(t, snap)
	for _, r := range snap.Resources {
		if !r.Delete && r.Type == "kv:index:Item" {
			return r
		}
	}
	require.Fail(t, "kv:index:Item not found in snapshot")
	return nil
}

// Verifies Handshake, GetPluginInfo, GetSchema, CheckConfig2, and Configure behavior
// against the reference kv provider.
func TestProviderLifecycleBootstrapAndConfigure(t *testing.T) {
	t.Parallel()

	store := refprovider.NewStore()
	prov := refprovider.New(store)
	rec := &recordingServer{ResourceProviderServer: prov}

	// Verify GetPluginInfo and GetSchema on the reference provider directly.
	info, err := prov.GetPluginInfo(t.Context(), &emptypb.Empty{})
	require.NoError(t, err)
	assert.Equal(t, "1.0.0", info.GetVersion())

	schemaResp, err := prov.GetSchema(t.Context(), &pulumirpc.GetSchemaRequest{})
	require.NoError(t, err)
	var parsedSchema map[string]any
	require.NoError(t, json.Unmarshal([]byte(schemaResp.GetSchema()), &parsedSchema))
	assert.Equal(t, "kv", parsedSchema["name"])

	// Run a real deployment with a secret apiToken and omitted namespace (defaulted by CheckConfig2).
	snap, _, err := runKVProgram(
		t, nil, false,
		func() pulumirpc.ResourceProviderServer { return rec },
		property.NewMap(map[string]property.Value{
			"apiToken": property.New("secret-token").WithSecret(true),
		}),
		"hello",
	)
	require.NoError(t, err)

	assert.Equal(t, []string{"Handshake", "CheckConfig2", "Configure", "Check", "Create"}, rec.rpcNames())

	// Handshake carries modern engine capability flags.
	require.Len(t, rec.handshakeReqs, 1)
	assert.True(t, rec.handshakeReqs[0].GetConfigureWithUrn())
	assert.True(t, rec.handshakeReqs[0].GetSendsOldOutputsToCheck())

	// CheckConfig2 receives unwrapped secret values; refprovider defaults namespace to "default".
	require.Len(t, rec.checkConfig2Reqs, 1)
	assert.Equal(t, "secret-token", rec.checkConfig2Reqs[0].GetNewInputs().AsMap()["apiToken"])

	// Configure receives re-annotated secret in args plus modern protocol flags.
	require.Len(t, rec.configureReqs, 1)
	cfgReq := rec.configureReqs[0]
	assert.True(t, cfgReq.GetAcceptSecrets())
	assert.True(t, cfgReq.GetAcceptResources())
	assert.True(t, cfgReq.GetSendsOldInputs())
	assert.True(t, cfgReq.GetSendsOldInputsToDelete())
	assert.Equal(t, map[string]any{
		sig.Key: sig.Secret,
		"value": "secret-token",
	}, cfgReq.GetArgs().AsMap()["apiToken"])
	assert.Equal(t, "default", cfgReq.GetArgs().AsMap()["namespace"])

	item := findItemState(t, snap)
	assert.Equal(t, "default/item-1", string(item.ID))
	assert.Equal(t, resource.NewProperty("default"), item.Outputs["namespace"])
	assert.Equal(t, resource.NewProperty("hello"), item.Outputs["value"])
}

// Verifies CheckConfig2 failures abort provider registration before Configure.
func TestProviderLifecycleCheckConfig2Failure(t *testing.T) {
	t.Parallel()

	rec := &recordingServer{ResourceProviderServer: refprovider.New(refprovider.NewStore())}

	_, diags, err := runKVProgram(
		t, nil, false,
		func() pulumirpc.ResourceProviderServer { return rec },
		property.NewMap(map[string]property.Value{
			"apiToken": property.New("expired").WithSecret(true),
		}),
		"hello",
	)
	require.ErrorContains(t, err, "BAIL")
	assert.Contains(t, strings.Join(diags, "\n"), "apiToken has expired")
	assert.Equal(t, []string{"Handshake", "CheckConfig2"}, rec.rpcNames())
}

// Verifies DiffConfig management-boundary replacement semantics against refprovider:
//   - Credential rotation (apiToken) updates the provider in place without replacing managed items.
//   - Management-boundary change (namespace) replaces both the provider and its managed items.
func TestProviderLifecycleDiffConfigManagementBoundary(t *testing.T) {
	t.Parallel()

	store := refprovider.NewStore()
	newProv := func() pulumirpc.ResourceProviderServer { return refprovider.New(store) }

	// Step 1: Create provider (namespace=ns-a, apiToken=tok-1) and itemA.
	snap1, _, err := runKVProgram(t, nil, false, newProv, property.NewMap(map[string]property.Value{
		"namespace": property.New("ns-a"),
		"apiToken":  property.New("tok-1").WithSecret(true),
	}), "v1")
	require.NoError(t, err)
	item1 := findItemState(t, snap1)
	assert.Equal(t, "ns-a/item-1", string(item1.ID))

	// Step 2: Rotate apiToken (same management boundary) -> provider updates in place, itemA keeps its ID.
	snap2, _, err := runKVProgram(t, snap1, false, newProv, property.NewMap(map[string]property.Value{
		"namespace": property.New("ns-a"),
		"apiToken":  property.New("tok-2").WithSecret(true),
	}), "v1")
	require.NoError(t, err)
	item2 := findItemState(t, snap2)
	assert.Equal(t, item1.ID, item2.ID, "credential rotation must not replace managed resources")

	// Step 3: Change namespace (new management boundary) -> provider AND itemA are replaced.
	snap3, _, err := runKVProgram(t, snap2, false, newProv, property.NewMap(map[string]property.Value{
		"namespace": property.New("ns-b"),
		"apiToken":  property.New("tok-2").WithSecret(true),
	}), "v1")
	require.NoError(t, err)
	item3 := findItemState(t, snap3)
	assert.NotEqual(t, item2.ID, item3.ID, "management-boundary change must replace managed resources")
	assert.Equal(t, "ns-b/item-2", string(item3.ID))
	assert.Equal(t, resource.NewProperty("ns-b"), item3.Outputs["namespace"])
}

// Verifies ConfigureErrorMissingKeys details are formatted with the Pulumi config key name.
func TestProviderLifecycleConfigureMissingKeys(t *testing.T) {
	t.Parallel()

	rec := &recordingServer{ResourceProviderServer: refprovider.New(refprovider.NewStore())}

	_, diags, err := runKVProgram(
		t, nil, false,
		func() pulumirpc.ResourceProviderServer { return rec },
		property.NewMap(map[string]property.Value{
			"namespace": property.New("ns-a"),
		}),
		"hello",
	)
	require.ErrorContains(t, err, "BAIL")
	assert.Contains(t, strings.Join(diags, "\n"), `missing required configuration key "kv:apiToken"`)
	assert.Equal(t, []string{"Handshake", "CheckConfig2", "Configure"}, rec.rpcNames())
}

// Verifies the engine falls back from CheckConfig2 to CheckConfig on Unimplemented.
func TestProviderLifecycleCheckConfig2Fallback(t *testing.T) {
	t.Parallel()

	rec := &recordingServer{
		ResourceProviderServer: refprovider.New(refprovider.NewStore()),
		disableCheckConfig2:    true,
	}

	snap, _, err := runKVProgram(
		t, nil, false,
		func() pulumirpc.ResourceProviderServer { return rec },
		property.NewMap(map[string]property.Value{
			"apiToken": property.New("tok-1").WithSecret(true),
		}),
		"hello",
	)
	require.NoError(t, err)

	assert.Equal(t, []string{"Handshake", "CheckConfig2", "CheckConfig", "Configure", "Check", "Create"}, rec.rpcNames())
	assert.Equal(t, "default/item-1", string(findItemState(t, snap).ID))
}

// Verifies unknown provider configuration during preview skips Configure, Check, and Create.
func TestProviderLifecycleUnknownConfigSkipsConfigure(t *testing.T) {
	t.Parallel()

	rec := &recordingServer{ResourceProviderServer: refprovider.New(refprovider.NewStore())}

	_, _, err := runKVProgram(
		t, nil, true,
		func() pulumirpc.ResourceProviderServer { return rec },
		property.NewMap(map[string]property.Value{
			"namespace": property.New(property.Computed),
			"apiToken":  property.New("tok-1").WithSecret(true),
		}),
		"hello",
	)
	require.NoError(t, err)
	assert.Equal(t, []string{"Handshake", "CheckConfig2"}, rec.rpcNames())
}

// Verifies SignalCancellation invokes Cancel non-blockingly.
func TestProviderLifecycleCancel(t *testing.T) {
	t.Parallel()

	prov := refprovider.New(refprovider.NewStore())
	rec := &recordingServer{ResourceProviderServer: prov}

	client, err := serveRefProvider(t, rec)
	require.NoError(t, err)

	assert.False(t, prov.Canceled())
	require.NoError(t, client.SignalCancellation(t.Context()))
	assert.True(t, prov.Canceled())
	assert.Equal(t, []string{"Cancel"}, rec.rpcNames())
}
