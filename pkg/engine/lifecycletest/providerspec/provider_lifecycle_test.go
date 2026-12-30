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

	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/providerspec/refprovider"
	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/sig"
	"github.com/pulumi/pulumi/sdk/v3/go/common/testing/diagtest"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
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

func (r *recordingServer) getHandshakeReqs() []*pulumirpc.ProviderHandshakeRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.handshakeReqs)
}

func (r *recordingServer) getCheckConfig2Reqs() []*pulumirpc.CheckConfigRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.checkConfig2Reqs)
}

func (r *recordingServer) getDiffConfigReqs() []*pulumirpc.DiffRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.diffConfigReqs)
}

func (r *recordingServer) getConfigureReqs() []*pulumirpc.ConfigureRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.configureReqs)
}

func (r *recordingServer) getCheckReqs() []*pulumirpc.CheckRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.checkReqs)
}

func (r *recordingServer) getDiffReqs() []*pulumirpc.DiffRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.diffReqs)
}

func (r *recordingServer) getCreateReqs() []*pulumirpc.CreateRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.createReqs)
}

func (r *recordingServer) getReadReqs() []*pulumirpc.ReadRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.readReqs)
}

func (r *recordingServer) getUpdateReqs() []*pulumirpc.UpdateRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.updateReqs)
}

func (r *recordingServer) getDeleteReqs() []*pulumirpc.DeleteRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.deleteReqs)
}

func (r *recordingServer) GetPluginInfo(
	ctx context.Context, req *emptypb.Empty,
) (*pulumirpc.PluginInfo, error) {
	r.mu.Lock()
	r.rpcs = append(r.rpcs, "GetPluginInfo")
	r.mu.Unlock()
	return r.ResourceProviderServer.GetPluginInfo(ctx, req)
}

func (r *recordingServer) GetSchema(
	ctx context.Context, req *pulumirpc.GetSchemaRequest,
) (*pulumirpc.GetSchemaResponse, error) {
	r.mu.Lock()
	r.rpcs = append(r.rpcs, "GetSchema")
	r.mu.Unlock()
	return r.ResourceProviderServer.GetSchema(ctx, req)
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

func (r *recordingServer) List(
	req *pulumirpc.ListRequest,
	stream grpc.ServerStreamingServer[pulumirpc.ListResponse],
) error {
	r.mu.Lock()
	r.rpcs = append(r.rpcs, "List")
	r.mu.Unlock()
	return r.ResourceProviderServer.List(req, stream)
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

	dir := t.TempDir()
	sink := diagtest.LogSink(t)
	pctx, err := plugin.NewContextWithRoot(
		t.Context(),
		sink, sink,
		&plugin.MockHost{},
		dir, dir,
		nil, false, nil, nil, nil, nil, nil,
	)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() {
		_ = pctx.Close()
	})

	return plugin.NewProviderWithClient(pctx, pulumirpc.NewResourceProviderClient(conn), false), nil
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
	return runKVItem(t, snap, dryRun, newServer, provInputs, itemOpts{
		inputs: property.NewMap(map[string]property.Value{"value": property.New(itemValue)}),
	})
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

func findProviderState(t *testing.T, snap *deploy.Snapshot) *pkgresource.State {
	t.Helper()
	require.NotNil(t, snap)
	for _, r := range snap.Resources {
		if !r.Delete && r.Type == providers.MakeProviderType("kv") {
			return r
		}
	}
	require.Fail(t, "kv provider not found in snapshot")
	return nil
}

// Verifies Handshake, GetPluginInfo, GetSchema, CheckConfig2, and Configure behavior
// against the reference kv provider.
func TestProviderLifecycleBootstrapAndConfigure(t *testing.T) {
	t.Parallel()

	store := refprovider.NewStore()
	prov := refprovider.New(store)
	rec := &recordingServer{ResourceProviderServer: prov}

	// Isolated RPC test for GetPluginInfo and GetSchema over loopback gRPC (does not
	// exercise full host startup Handshake ordering), validating the schema via BindSpec.
	metaRec := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	metaClient, err := serveRefProvider(t, metaRec)
	require.NoError(t, err)

	info, err := metaClient.GetPluginInfo(t.Context())
	require.NoError(t, err)
	assert.Equal(t, semver.MustParse("1.0.0"), *info.Version)

	schemaResp, err := metaClient.GetSchema(t.Context(), plugin.GetSchemaRequest{})
	require.NoError(t, err)
	assert.Equal(t, []string{"GetPluginInfo", "GetSchema"}, metaRec.rpcNames())

	var pkgSpec schema.PackageSpec
	require.NoError(t, json.Unmarshal(schemaResp.Schema, &pkgSpec))
	pkg, diags, err := schema.BindSpec(pkgSpec, schema.NewNullLoader(), schema.ValidationOptions{})
	require.NoError(t, err)
	assert.False(t, diags.HasErrors(), "schema diagnostics: %v", diags)
	assert.Equal(t, "kv", pkg.Name)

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
	handshakeReqs := rec.getHandshakeReqs()
	require.Len(t, handshakeReqs, 1)
	hs := handshakeReqs[0]
	assert.True(t, hs.GetConfigureWithUrn())
	assert.True(t, hs.GetSupportsViews())
	assert.True(t, hs.GetSupportsRefreshBeforeUpdate())
	assert.True(t, hs.GetInvokeWithPreview())
	assert.True(t, hs.GetAcceptsByteString())
	assert.True(t, hs.GetSendsOldOutputsToCheck())
	assert.True(t, hs.GetAcceptsOutputsInInvoke())
	assert.False(t, hs.GetAcceptsOutputsInCheck())
	// Note: deploytest.WithHandshake omits AcceptsOutputsInCall (real provider_plugin.go sets it to true).

	// Current engine unwraps secrets on CheckConfig2 even after Handshake (KD-01);
	// refprovider defaults namespace to "default".
	checkConfig2Reqs := rec.getCheckConfig2Reqs()
	require.Len(t, checkConfig2Reqs, 1)
	assert.Equal(t, "secret-token", checkConfig2Reqs[0].GetNewInputs().AsMap()["apiToken"])

	// Configure receives re-annotated secret in args plus modern protocol flags.
	configureReqs := rec.getConfigureReqs()
	require.Len(t, configureReqs, 1)
	cfgReq := configureReqs[0]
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

	// Plain (non-secret) apiToken input must still be marked secret by CheckConfig2 so
	// provider state and ConfigureRequest.args do not persist or receive plaintext credentials.
	plainRec := &recordingServer{ResourceProviderServer: refprovider.New(refprovider.NewStore())}
	plainSnap, _, err := runKVProgram(
		t, nil, false,
		func() pulumirpc.ResourceProviderServer { return plainRec },
		property.NewMap(map[string]property.Value{
			"apiToken": property.New("plain-token"),
		}),
		"hello",
	)
	require.NoError(t, err)
	plainProv := findProviderState(t, plainSnap)
	assert.True(t, plainProv.Inputs["apiToken"].IsSecret(), "CheckConfig2 must mark apiToken secret in inputs")
	assert.True(t, plainProv.Outputs["apiToken"].IsSecret(), "CheckConfig2 must mark apiToken secret in outputs")
	plainCfgReqs := plainRec.getConfigureReqs()
	require.Len(t, plainCfgReqs, 1)
	assert.Equal(t, map[string]any{
		sig.Key: sig.Secret,
		"value": "plain-token",
	}, plainCfgReqs[0].GetArgs().AsMap()["apiToken"])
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
	prov1 := findProviderState(t, snap1)
	item1 := findItemState(t, snap1)
	assert.Equal(t, "ns-a/item-1", string(item1.ID))

	// Step 2: Rotate apiToken (same management boundary) -> provider updates in place, itemA keeps its ID.
	rec2 := &recordingServer{ResourceProviderServer: refprovider.New(store)}
	snap2, _, err := runKVProgram(t, snap1, false,
		func() pulumirpc.ResourceProviderServer { return rec2 },
		property.NewMap(map[string]property.Value{
			"namespace": property.New("ns-a"),
			"apiToken":  property.New("tok-2").WithSecret(true),
		}), "v1")
	require.NoError(t, err)
	prov2 := findProviderState(t, snap2)
	item2 := findItemState(t, snap2)
	assert.Equal(t, prov1.ID, prov2.ID, "credential rotation must update provider in place")
	assert.Equal(t, item1.ID, item2.ID, "credential rotation must not replace managed resources")
	diffCfg2 := rec2.getDiffConfigReqs()
	require.Len(t, diffCfg2, 1)
	assert.Empty(t, diffCfg2[0].GetId(), "DiffConfigRequest.id must be empty")
	assert.Equal(t, "ns-a", diffCfg2[0].GetOldInputs().AsMap()["namespace"])
	assert.Equal(t, "tok-1", diffCfg2[0].GetOlds().AsMap()["apiToken"])
	assert.Equal(t, "tok-2", diffCfg2[0].GetNews().AsMap()["apiToken"])

	// Step 3: Change namespace (new management boundary) -> provider AND itemA are replaced.
	// Under CBD provider replacement, the engine also invokes DiffConfig on the already-configured
	// new provider instance when evaluating dependent resources whose provider reference changed.
	var step3Mu sync.Mutex
	var step3Recs []*recordingServer
	snap3, _, err := runKVProgram(t, snap2, false,
		func() pulumirpc.ResourceProviderServer {
			r := &recordingServer{ResourceProviderServer: refprovider.New(store)}
			step3Mu.Lock()
			step3Recs = append(step3Recs, r)
			step3Mu.Unlock()
			return r
		},
		property.NewMap(map[string]property.Value{
			"namespace": property.New("ns-b"),
			"apiToken":  property.New("tok-2").WithSecret(true),
		}), "v1")
	require.NoError(t, err)
	prov3 := findProviderState(t, snap3)
	item3 := findItemState(t, snap3)
	assert.NotEqual(t, prov2.ID, prov3.ID, "management-boundary change must replace provider")
	assert.NotEqual(t, item2.ID, item3.ID, "management-boundary change must replace managed resources")
	assert.Equal(t, "ns-b/item-2", string(item3.ID))
	assert.Equal(t, resource.NewProperty("ns-b"), item3.Outputs["namespace"])
	_, oldStillExists := store.GetItem("ns-a", "ns-a/item-1")
	assert.False(t, oldStillExists, "replaced item must be deleted from old namespace")

	sawPostConfigureDiffConfig := false
	for _, r := range step3Recs {
		names := r.rpcNames()
		cfgIdx := slices.Index(names, "Configure")
		if cfgIdx >= 0 && slices.Contains(names[cfgIdx+1:], "DiffConfig") {
			sawPostConfigureDiffConfig = true
			diffCfgs := r.getDiffConfigReqs()
			require.NotEmpty(t, diffCfgs)
			last := diffCfgs[len(diffCfgs)-1]
			assert.Empty(t, last.GetId())
			assert.Equal(t, "ns-a", last.GetOldInputs().AsMap()["namespace"])
			assert.Equal(t, "ns-b", last.GetNews().AsMap()["namespace"])
		}
	}
	assert.True(t, sawPostConfigureDiffConfig,
		"CBD provider replacement must invoke DiffConfig on the already-configured new provider")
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
