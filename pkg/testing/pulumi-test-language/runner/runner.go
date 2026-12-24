// Copyright 2016, Pulumi Corporation.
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

package runner

import (
	"bytes"
	"context"
	b64 "encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"

	"github.com/blang/semver"
	"github.com/hashicorp/hcl/v2"
	"github.com/pulumi/pulumi/pkg/v3/backend"
	backendDisplay "github.com/pulumi/pulumi/pkg/v3/backend/display"
	"github.com/pulumi/pulumi/pkg/v3/backend/diy"
	"github.com/pulumi/pulumi/pkg/v3/codegen/convert"
	"github.com/pulumi/pulumi/pkg/v3/codegen/pcl"
	"github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/pkg/v3/engine"
	pkghost "github.com/pulumi/pulumi/pkg/v3/host"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/pkg/v3/resource/stack"
	"github.com/pulumi/pulumi/pkg/v3/secrets"
	b64secrets "github.com/pulumi/pulumi/pkg/v3/secrets/b64"
	"github.com/pulumi/pulumi/pkg/v3/testing/pulumi-test-language/tests"
	pkgWorkspace "github.com/pulumi/pulumi/pkg/v3/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/promise"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi-internal/gsync"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
	testingrpc "github.com/pulumi/pulumi/sdk/v3/proto/go/testing"
	"github.com/segmentio/encoding/json"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	pbempty "google.golang.org/protobuf/types/known/emptypb"
)

type LanguageTestServer interface {
	testingrpc.LanguageTestServer
	pulumirpc.EngineServer

	// Address returns the address at which the test RPC server may be reached.
	Address() string

	// Cancel signals that the test server should be terminated.
	Cancel()

	// Done awaits the test server's termination, and returns any errors that result.
	Done() error

	// SetDisableSnapshotWriting controls whether snapshot writing is disabled.
	// When true, snapshots are validated but not written to disk.
	SetDisableSnapshotWriting(bool)
}

func NewLanguageTestServer(testdata fs.FS, languageTests map[string]tests.LanguageTest) LanguageTestServer {
	return &languageTestServer{
		providersLock:  gsync.Map[string, *sync.Mutex]{},
		providersCache: gsync.Map[string, bool]{},
		sdkLocks:       gsync.Map[string, *sync.Mutex]{},
		artifactMap:    gsync.Map[string, string]{},
		testdata:       testdata,
		languageTests:  languageTests,
		runSlots:       make(chan struct{}, runtime.NumCPU()),
	}
}

func installDependencies(
	ctx context.Context,
	languageClient plugin.LanguageRuntime,
	programInfo plugin.ProgramInfo,
	isPlugin bool,
) *testingrpc.RunLanguageTestResponse {
	installStdout, installStderr, installDone, err := languageClient.InstallDependencies(
		ctx, plugin.InstallDependenciesRequest{Info: programInfo, IsPlugin: isPlugin},
	)
	programOrPlugin := "program"
	if isPlugin {
		programOrPlugin = "plugin"
	}
	if err != nil {
		return makeTestResponse(fmt.Sprintf("install %s dependencies: %v", programOrPlugin, err))
	}

	// We'll use a WaitGroup to wait for the stdout (1) and stderr (2) readers to be fully drained, as well as for the
	// done channel to close (3), before we carry on.
	var wg sync.WaitGroup
	wg.Add(3)

	var installStdoutBytes []byte
	var installStderrBytes []byte

	installErrorChan := make(chan error, 3)

	go func() {
		defer wg.Done()
		var err error
		if installStdoutBytes, err = io.ReadAll(installStdout); err != nil {
			installErrorChan <- err
		}
	}()

	go func() {
		defer wg.Done()
		var err error
		if installStderrBytes, err = io.ReadAll(installStderr); err != nil {
			installErrorChan <- err
		}
	}()

	go func() {
		defer wg.Done()
		if err := <-installDone; err != nil {
			installErrorChan <- err
		}
	}()

	var installErrs []error
	wg.Wait()
	close(installErrorChan)
	for err := range installErrorChan {
		if err != nil {
			installErrs = append(installErrs, err)
		}
	}

	err = errors.Join(installErrs...)
	if err != nil {
		return &testingrpc.RunLanguageTestResponse{
			Success:  false,
			Messages: []string{fmt.Sprintf("install %s dependencies: %v", programOrPlugin, err)},
			Stdout:   string(installStdoutBytes),
			Stderr:   string(installStderrBytes),
		}
	}

	return nil
}

// Start creates and starts a language test server parameterized by the given
// testdata filesystem and language-test map.
//
// testdata is an embed.FS (or any fs.FS) containing the PCL test-data tree,
// typically embedded via //go:embed testdata in the tests package.
//
// languageTests is the map of test-name → LanguageTest describing each
// conformance test that the server exposes.
func Start(
	ctx context.Context,
	testdata fs.FS,
	languageTests map[string]tests.LanguageTest,
) (LanguageTestServer, error) {
	// New up an engine RPC server.
	server := &languageTestServer{
		ctx:            ctx,
		cancel:         make(chan bool),
		providersLock:  gsync.Map[string, *sync.Mutex]{},
		providersCache: gsync.Map[string, bool]{},
		sdkLocks:       gsync.Map[string, *sync.Mutex]{},
		artifactMap:    gsync.Map[string, string]{},
		cliVersion:     "3.200.0",
		testdata:       testdata,
		languageTests:  languageTests,
		runSlots:       make(chan struct{}, runtime.NumCPU()),
	}

	mode, err := rpcutil.AuthModeFromEnv()
	if err != nil {
		return nil, err
	}

	// Fire up a gRPC server and start listening for incomings.
	handle, err := rpcutil.ServeWithOptions(rpcutil.ServeOptions{
		Cancel: server.cancel,
		Init: func(srv *grpc.Server) error {
			testingrpc.RegisterLanguageTestServer(srv, server)
			pulumirpc.RegisterEngineServer(srv, server)
			return nil
		},
		Options: rpcutil.AuthServerInterceptors(rpcutil.ProcessRunToken(), mode),
	})
	if err != nil {
		return nil, err
	}

	server.addr = fmt.Sprintf("127.0.0.1:%d", handle.Port)
	server.done = handle.Done

	return server, nil
}

// languageTestServer is the server side of the language testing RPC machinery.
type languageTestServer struct {
	testingrpc.UnsafeLanguageTestServer
	pulumirpc.UnimplementedEngineServer

	ctx    context.Context
	cancel chan bool
	done   <-chan error
	addr   string

	sdkLocks gsync.Map[string, *sync.Mutex]

	providersLock  gsync.Map[string, *sync.Mutex]
	providersCache gsync.Map[string, bool]

	// Bounds concurrent RunLanguageTest executions to the hardware. Test
	// suites run with more parallel subtests than CI runners have cores; that
	// used to be throttled incidentally by every project's dependency install,
	// but with the install cache the compile-and-run phases of all parallel
	// tests align and their combined memory demand can take down the runner.
	runSlots chan struct{}

	// Tests asserting runtime logs run exclusively. Logs share one endpoint, and
	// a program can send an error without a resource URN or other test identity.
	executionMu sync.RWMutex

	// A map storing the paths to the generated package artifacts
	artifactMap gsync.Map[string, string]

	// Used by _bad snapshot_ tests to disable snapshot writing.
	DisableSnapshotWriting bool

	logLock sync.Mutex
	// Points at the active test's error log buffer during an exclusive run.
	capturedErrors *[]string
	// Used by the Log method to track the number of times a message has been repeated.
	logRepeat int
	// Used by the Log method to track the last message logged, this is so we can elide duplicate messages.
	previousMessage string

	cliVersion string // Used by RequirePulumiVersion to mock the CLI version

	// testdata is the filesystem containing PCL test data.
	testdata fs.FS
	// languageTests is the map of all tests exposed by this server.
	languageTests map[string]tests.LanguageTest
}

func (eng *languageTestServer) Address() string {
	return eng.addr
}

func (eng *languageTestServer) Cancel() {
	eng.cancel <- true
}

func (eng *languageTestServer) Done() error {
	return <-eng.done
}

func (eng *languageTestServer) SetDisableSnapshotWriting(v bool) {
	eng.DisableSnapshotWriting = v
}

func (eng *languageTestServer) Log(_ context.Context, req *pulumirpc.LogRequest) (*pbempty.Empty, error) {
	eng.logLock.Lock()
	defer eng.logLock.Unlock()

	if eng.capturedErrors != nil && req.Severity == pulumirpc.LogSeverity_ERROR {
		*eng.capturedErrors = append(*eng.capturedErrors, req.Message)
	}

	var sev diag.Severity
	switch req.Severity {
	case pulumirpc.LogSeverity_DEBUG:
		sev = diag.Debug
	case pulumirpc.LogSeverity_INFO:
		sev = diag.Info
	case pulumirpc.LogSeverity_WARNING:
		sev = diag.Warning
	case pulumirpc.LogSeverity_ERROR:
		sev = diag.Error
	default:
		return nil, fmt.Errorf("Unrecognized logging severity: %v", req.Severity)
	}

	message := req.Message
	if os.Getenv("PULUMI_LANGUAGE_TEST_SHOW_FULL_OUTPUT") != "true" {
		// Cut down logs so they don't overwhelm the test output
		if len(message) > 2048 {
			message = message[:2048] + "... (truncated, run with PULUMI_LANGUAGE_TEST_SHOW_FULL_OUTPUT=true to see full logs))"
		}
	}

	if eng.previousMessage == message {
		eng.logRepeat++
		return &pbempty.Empty{}, nil
	}

	if eng.logRepeat > 1 {
		_, err := fmt.Fprintf(os.Stderr, "Last message repeated %d times\n", eng.logRepeat)
		if err != nil {
			return nil, err
		}
	}
	eng.logRepeat = 1
	eng.previousMessage = message

	var err error
	if req.StreamId != 0 {
		_, err = fmt.Fprintf(os.Stderr, "(%d) %s[%s]: %s", req.StreamId, sev, req.Urn, message)
	} else {
		_, err = fmt.Fprintf(os.Stderr, "%s[%s]: %s", sev, req.Urn, message)
	}
	if err != nil {
		return nil, err
	}

	return &pbempty.Empty{}, nil
}

func (eng *languageTestServer) RequirePulumiVersion(ctx context.Context, req *pulumirpc.RequirePulumiVersionRequest,
) (*pulumirpc.RequirePulumiVersionResponse, error) {
	if err := plugin.ValidatePulumiVersionRange(req.PulumiVersionRange, eng.cliVersion); err != nil {
		return nil, err
	}
	return &pulumirpc.RequirePulumiVersionResponse{}, nil
}

// A providerLoader is a schema loader that loads schemas from a given set of providers.
type providerLoader struct {
	language, languageInfo string

	pctx *plugin.Context
	host plugin.Host
}

func (l *providerLoader) LoadPackageReference(pkg string, version *semver.Version) (schema.PackageReference, error) {
	return l.LoadPackageReferenceV2(context.TODO(), &schema.PackageDescriptor{
		Name:    pkg,
		Version: version,
	})
}

func (l *providerLoader) LoadPackageReferenceV2(
	ctx context.Context, descriptor *schema.PackageDescriptor,
) (schema.PackageReference, error) {
	if descriptor.Name == "pulumi" {
		return schema.DefaultPulumiPackage.Reference(), nil
	}

	// Defer to the host to find the provider for the given package descriptor.
	workspaceDescriptor := workspace.PluginDescriptor{
		Kind:              apitype.ResourcePlugin,
		Name:              descriptor.Name,
		Version:           descriptor.Version,
		PluginDownloadURL: descriptor.DownloadURL,
	}

	provider, err := l.host.Provider(l.pctx, workspaceDescriptor, env.Global())
	if err != nil {
		return nil, fmt.Errorf("could not load schema for %s: %w", descriptor.Name, err)
	}

	if provider == nil {
		return nil, fmt.Errorf("could not load schema for %s, provider not known", descriptor.Name)
	}

	getSchemaRequest := plugin.GetSchemaRequest{}
	if descriptor.Parameterization != nil {
		parameter := &plugin.ParameterizeValue{
			Name:    descriptor.Parameterization.Name,
			Version: descriptor.Parameterization.Version,
			Value:   descriptor.Parameterization.Value,
		}

		_, err := provider.Parameterize(ctx, plugin.ParameterizeRequest{
			Parameters: parameter,
		})
		if err != nil {
			return nil, fmt.Errorf("parameterize package '%s' failed: %w", descriptor.Name, err)
		}

		getSchemaRequest.SubpackageName = descriptor.Parameterization.Name
		getSchemaRequest.SubpackageVersion = &descriptor.Parameterization.Version
	}

	jsonSchema, err := provider.GetSchema(context.TODO(), getSchemaRequest)
	if err != nil {
		return nil, fmt.Errorf("get schema for %s: %w", descriptor.Name, err)
	}

	var spec schema.PartialPackageSpec
	if _, err := json.Parse(jsonSchema.Schema, &spec, json.ZeroCopy); err != nil {
		return nil, err
	}

	// Unconditionally set SupportPack
	if spec.Meta == nil {
		spec.Meta = &schema.MetadataSpec{}
	}
	spec.Meta.SupportPack = true

	// Set the LanguageInfo field if given
	if l.languageInfo != "" {
		// We don't expect the language field to be set in the core providers, they should be language agnostic
		spec.Language = map[string]schema.RawMessage{
			l.language: schema.RawMessage(l.languageInfo),
		}
	}

	p, err := schema.ImportPartialSpecWithContext(ctx, spec, nil, l)
	if err != nil {
		return nil, err
	}

	return p, nil
}

func (l *providerLoader) LoadPackage(pkg string, version *semver.Version) (*schema.Package, error) {
	ref, err := l.LoadPackageReference(pkg, version)
	if err != nil {
		return nil, err
	}
	return ref.Definition()
}

func (l *providerLoader) LoadPackageV2(
	ctx context.Context, descriptor *schema.PackageDescriptor,
) (*schema.Package, error) {
	ref, err := l.LoadPackageReferenceV2(ctx, descriptor)
	if err != nil {
		return nil, err
	}
	return ref.Definition()
}

func (eng *languageTestServer) GetLanguageTests(
	ctx context.Context,
	req *testingrpc.GetLanguageTestsRequest,
) (*testingrpc.GetLanguageTestsResponse, error) {
	filtered := make([]string, 0, len(eng.languageTests))
	for testName := range eng.languageTests {
		// Don't return internal tests
		if strings.HasPrefix(testName, "internal-") {
			continue
		}
		filtered = append(filtered, testName)
	}

	return &testingrpc.GetLanguageTestsResponse{
		Tests: filtered,
	}, nil
}

func makeTestResponse(msg string) *testingrpc.RunLanguageTestResponse {
	return &testingrpc.RunLanguageTestResponse{
		Success:  false,
		Messages: []string{msg},
	}
}

type replacement struct {
	Path        string
	Pattern     string
	Replacement string
}

type compiledReplacement struct {
	Path        *regexp.Regexp
	Pattern     *regexp.Regexp
	Replacement string
}

// programOverrides represent overrides whereby a test may specify a set of hardcoded or pre-generated programs to be
// used, in place of running GenerateProject on source PCL. This is useful for testing SDK functionality when the
// requisite program code generation is not yet complete enough to support generating programs which exercise that
// functionality.
type programOverride struct {
	// A list of paths to directories containing programs to use for the test. The length of this list should correspond
	// to the number of `Runs` in the test, with each entry being used for the corresponding run (e.g. entry 0 for run 0,
	// entry 1 for run 1, etc.).
	Paths []string
}

type testToken struct {
	LanguagePluginName    string
	LanguagePluginTarget  string
	TemporaryDirectory    string
	SnapshotDirectory     string
	CoreArtifact          string
	CoreVersion           string
	SnapshotEdits         []replacement
	LanguageInfo          string
	ProgramOverrides      map[string]programOverride
	PolicyPackDirectory   string
	Local                 bool
	ProvidersDirectory    string
	ConverterPluginTarget string
}

func (eng *languageTestServer) PrepareLanguageTests(
	ctx context.Context,
	req *testingrpc.PrepareLanguageTestsRequest,
) (*testingrpc.PrepareLanguageTestsResponse, error) {
	eng.executionMu.RLock()
	defer eng.executionMu.RUnlock()

	if req.LanguagePluginName == "" {
		return nil, errors.New("language plugin name must be specified")
	}
	if req.LanguagePluginTarget == "" {
		return nil, errors.New("language plugin target must be specified")
	}
	if req.SnapshotDirectory == "" {
		return nil, errors.New("snapshot directory must be specified")
	}
	if req.TemporaryDirectory == "" {
		return nil, errors.New("temporary directory must be specified")
	}

	err := os.MkdirAll(req.SnapshotDirectory, 0o755)
	if err != nil {
		return nil, fmt.Errorf("create snapshot directory %s: %w", req.SnapshotDirectory, err)
	}

	err = os.RemoveAll(req.TemporaryDirectory)
	if err != nil {
		return nil, fmt.Errorf("remove temporary directory %s: %w", req.TemporaryDirectory, err)
	}

	err = os.MkdirAll(req.TemporaryDirectory, 0o755)
	if err != nil {
		return nil, fmt.Errorf("create temporary directory %s: %w", req.TemporaryDirectory, err)
	}

	// Create a diagnostics sink for setup
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	snk := diag.DefaultSink(stdout, stderr, diag.FormatOptions{
		Color: colors.Never,
	})

	// Start up a plugin host and context. The host is owned here and closed after the context.
	pluginHost, err := pkghost.New(context.WithoutCancel(ctx), snk, snk, nil, pkgWorkspace.EnsureLanguageInstalled,
		schema.NewLoaderServerFromContext, convert.NewMapperServerFromContext, nil)
	if err != nil {
		return nil, fmt.Errorf("setup plugin host: %w", err)
	}
	defer contract.IgnoreClose(pluginHost)
	pctx, err := plugin.NewContextWithRoot(ctx, snk, snk, pluginHost, "", "", nil, false, nil, nil, nil, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("setup plugin context: %w", err)
	}
	defer contract.IgnoreClose(pctx)

	// Connect to the language host
	conn, err := grpc.NewClient(req.LanguagePluginTarget, append(rpcutil.AuthDialOptions(rpcutil.ProcessRunToken()),
		grpc.WithTransportCredentials(insecure.NewCredentials()))...)
	if err != nil {
		return nil, fmt.Errorf("dial language plugin: %w", err)
	}

	languageClient := plugin.NewLanguageRuntimeClient(
		req.LanguagePluginName, pulumirpc.NewLanguageRuntimeClient(conn))

	// Setup the artifacts directory
	err = os.MkdirAll(filepath.Join(req.TemporaryDirectory, "artifacts"), 0o755)
	if err != nil {
		return nil, fmt.Errorf("create artifacts directory: %w", err)
	}

	var coreArtifact string
	if req.CoreSdkDirectory != "" {
		coreArtifact, err = languageClient.Pack(ctx,
			req.CoreSdkDirectory, filepath.Join(req.TemporaryDirectory, "artifacts"))
		if err != nil {
			return nil, fmt.Errorf("pack core SDK: %w", err)
		}
	}

	edits := []replacement{}
	for _, replace := range req.SnapshotEdits {
		edits = append(edits, replacement{
			Path:        replace.Path,
			Pattern:     replace.Pattern,
			Replacement: replace.Replacement,
		})
	}

	programOverrides := map[string]programOverride{}
	for testName, override := range req.ProgramOverrides {
		test, has := eng.languageTests[testName]
		if !has {
			return nil, fmt.Errorf("program override for non-existent test: %s", testName)
		}

		if test.Runs != nil && len(test.Runs) != len(override.Paths) {
			return nil, fmt.Errorf(
				"program override for test %s has %d paths but %d runs",
				testName, len(override.Paths), len(test.Runs),
			)
		}

		programOverrides[testName] = programOverride{
			Paths: override.Paths,
		}
	}

	var policyPackDirectory string
	// If the policy pack directory is set, we need to absolute it so that later tests can find the policies
	// regardless of their working directory.
	if req.PolicyPackDirectory != "" {
		policyPackDirectory, err = filepath.Abs(req.PolicyPackDirectory)
		if err != nil {
			return nil, fmt.Errorf("get absolute path for policy pack directory %s: %w", req.PolicyPackDirectory, err)
		}
	}

	var providersDirectory string
	// Same as the policy pack directory, absolute the providers directory if set.
	if req.ProvidersDirectory != "" {
		providersDirectory, err = filepath.Abs(req.ProvidersDirectory)
		if err != nil {
			return nil, fmt.Errorf("get absolute path for providers directory %s: %w", req.ProvidersDirectory, err)
		}
	}

	tokenBytes, err := json.Marshal(&testToken{
		LanguagePluginName:    req.LanguagePluginName,
		LanguagePluginTarget:  req.LanguagePluginTarget,
		TemporaryDirectory:    req.TemporaryDirectory,
		SnapshotDirectory:     req.SnapshotDirectory,
		CoreArtifact:          coreArtifact,
		CoreVersion:           req.CoreSdkVersion,
		SnapshotEdits:         edits,
		LanguageInfo:          req.LanguageInfo,
		ProgramOverrides:      programOverrides,
		PolicyPackDirectory:   policyPackDirectory,
		Local:                 req.Local,
		ProvidersDirectory:    providersDirectory,
		ConverterPluginTarget: req.ConverterPluginTarget,
	})
	contract.AssertNoErrorf(err, "could not marshal test token")

	b64token := b64.StdEncoding.EncodeToString(tokenBytes)

	return &testingrpc.PrepareLanguageTestsResponse{
		Token: b64token,
	}, nil
}

func GetProviderVersion(ctx context.Context, provider plugin.Provider) (semver.Version, error) {
	info, err := provider.GetPluginInfo(ctx)
	if err != nil {
		return semver.Version{}, fmt.Errorf("get plugin info: %w", err)
	}
	if info.Version == nil {
		return semver.Version{}, errors.New("provider has no version")
	}
	return *info.Version, nil
}

func GetProviderName(ctx context.Context, provider plugin.Provider) (string, error) {
	resp, err := provider.GetSchema(ctx, plugin.GetSchemaRequest{})
	if err != nil {
		return "", err
	}
	var s schema.PartialPackageSpec
	if err := json.Unmarshal(resp.Schema, &s); err != nil {
		return "", fmt.Errorf("unable to unmarshal schema for name: %w", err)
	}
	if s.Name == "" {
		return "", errors.New("invalid schema: empty name")
	}
	return s.Name, nil
}

func hasDependency(pkg *schema.Package, dep string) bool {
	for _, d := range pkg.Dependencies {
		if d.Name == dep {
			return true
		}
	}
	return false
}

// TODO(https://github.com/pulumi/pulumi/issues/13944): We need a RunLanguageTest(t *testing.T) function that
// handles the machinery of plugging the language test logs into the testing.T.

func (eng *languageTestServer) RunLanguageTest(
	ctx context.Context, req *testingrpc.RunLanguageTestRequest,
) (resp *testingrpc.RunLanguageTestResponse, err error) {
	test, has := eng.languageTests[req.Test]
	if !has {
		return nil, fmt.Errorf("unknown test %s", req.Test)
	}

	if test.AssertRuntimeErrors != nil {
		eng.executionMu.Lock()
		defer eng.executionMu.Unlock()
	} else {
		eng.executionMu.RLock()
		defer eng.executionMu.RUnlock()
	}

	eng.runSlots <- struct{}{}
	defer func() { <-eng.runSlots }()

	// Decode the test token
	tokenBytes, err := b64.StdEncoding.DecodeString(req.Token)
	if err != nil {
		return nil, fmt.Errorf("invalid token: %w", err)
	}
	var token testToken
	err = json.Unmarshal(tokenBytes, &token)
	if err != nil {
		return nil, fmt.Errorf("invalid token: %w", err)
	}
	defer func() {
		if err == nil && resp != nil && resp.Success {
			removeTestDirectories(token.TemporaryDirectory, req.Test)
		}
	}()

	// If the language defines any snapshot edits compile those regexs to apply now
	snapshotEdits := []compiledReplacement{}
	for _, replace := range token.SnapshotEdits {
		pathRegex, err := regexp.Compile(replace.Path)
		if err != nil {
			return nil, fmt.Errorf("invalid path regex %s: %w", replace.Path, err)
		}
		editRegex, err := regexp.Compile(replace.Pattern)
		if err != nil {
			return nil, fmt.Errorf("invalid edit regex %s: %w", replace.Pattern, err)
		}
		snapshotEdits = append(snapshotEdits, compiledReplacement{
			Path:        pathRegex,
			Pattern:     editRegex,
			Replacement: replace.Replacement,
		})
	}

	// Create a diagnostics sink for the test
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	snk := diag.DefaultSink(stdout, stderr, diag.FormatOptions{
		Color: colors.Never,
	})

	if test.AssertRuntimeErrors != nil {
		var logs []string
		eng.logLock.Lock()
		eng.capturedErrors = &logs
		eng.logLock.Unlock()
		// Run after the plugin context closes to include provider teardown errors.
		defer func() {
			eng.logLock.Lock()
			eng.capturedErrors = nil
			eng.logLock.Unlock()
			if resp == nil || !resp.Success {
				return
			}
			stderrText := stderr.String()
			result := tests.WithL(func(l *tests.L) {
				test.AssertRuntimeErrors(l, logs, stderrText)
			})
			resp.Success = !result.Failed
			resp.Messages = append(resp.Messages, result.Messages...)
			resp.Stderr = stderrText
		}()
	}

	// Connect to the language host
	conn, err := grpc.NewClient(token.LanguagePluginTarget, append(rpcutil.AuthDialOptions(rpcutil.ProcessRunToken()),
		grpc.WithTransportCredentials(insecure.NewCredentials()))...)
	if err != nil {
		return nil, fmt.Errorf("dial language plugin: %w", err)
	}
	defer contract.IgnoreClose(conn)

	languageClient := plugin.NewLanguageRuntimeClient(
		token.LanguagePluginName, pulumirpc.NewLanguageRuntimeClient(conn))

	host := &testHost{
		engine:           eng,
		runtime:          languageClient,
		runtimeName:      token.LanguagePluginName,
		languageInfo:     token.LanguageInfo,
		providers:        make(map[string]func() (plugin.Provider, error)),
		connections:      make(map[plugin.Provider]io.Closer),
		contextServices:  make(map[*plugin.Context][]*plugin.GrpcServer),
		contextProviders: make(map[*plugin.Context][]plugin.Provider),
	}

	pctx, err := plugin.NewContextWithRoot(
		ctx, snk, snk, host, token.TemporaryDirectory, token.TemporaryDirectory, nil, false, nil, nil, nil, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("setup plugin context: %w", err)
	}
	defer contract.IgnoreClose(pctx)
	contract.Assertf(pctx.LoaderAddr() != "" && host.loader != nil, "NewContextWithRoot must invoke the host's loader")
	loader := host.loader

	// And fill that host with our test providers
	for _, provider := range test.Providers {
		p := provider()
		version, err := GetProviderVersion(ctx, p)
		if err != nil {
			return nil, err
		}
		pkg, err := GetProviderName(ctx, p)
		if err != nil {
			return nil, err
		}
		key := fmt.Sprintf("%s@%s", pkg, version)

		// If this is a provider that should be overridden using the languages plugin directory try and do that now.
		if slices.Contains(test.LanguageProviders, pkg) {
			cacheKey := fmt.Sprintf("%s@%s", key, token.TemporaryDirectory)
			// The second return value indicates whether the result was loaded or stored
			// in the map. We don't care here, the end result is always that there's a
			// mutex that we can lock safely in the map.
			lock, _ := eng.providersLock.LoadOrStore(cacheKey, &sync.Mutex{})
			lock.Lock()
			defer lock.Unlock()
			targetDirectory := filepath.Join(token.TemporaryDirectory, "providers", pkg)
			if _, ok := eng.providersCache.Load(cacheKey); ok {
				host.providers[key] = func() (plugin.Provider, error) {
					pluginProvider, err := host.ProviderFromPath(pctx, targetDirectory, env.Global())
					if err != nil {
						return nil, fmt.Errorf("load provider %s from %s: %w", pkg, targetDirectory, err)
					}
					return pluginProvider, nil
				}
			} else {
				if token.ProvidersDirectory == "" {
					return nil, fmt.Errorf("provider %s should be loaded from language providers directory, "+
						"but no providers directory was specified", pkg)
				}

				sourceDirectory := filepath.Join(token.ProvidersDirectory, pkg)

				// Copy to a new targetDirectory so we don't mutate the original test data
				err = copyDirectory(os.DirFS(sourceDirectory), ".", targetDirectory, nil, nil)
				if err != nil {
					return nil, fmt.Errorf("copy provider test data: %w", err)
				}

				// Link the provider program to the core SDK and install its dependencies
				providerInfo := plugin.NewProgramInfo(targetDirectory, targetDirectory, ".", nil)

				linkDeps := []workspace.LinkablePackageDescriptor{{
					Path: token.CoreArtifact,
					Descriptor: workspace.PackageDescriptor{
						PluginDescriptor: workspace.PluginDescriptor{
							Name: "pulumi",
						},
					},
				}}
				_, err = languageClient.Link(ctx, providerInfo, linkDeps, pctx.LoaderAddr())
				if err != nil {
					return makeTestResponse(fmt.Sprintf("link program: %v", err)), nil
				}

				resp := installDependencies(ctx, languageClient, providerInfo, true /* isPlugin */)
				if resp != nil {
					return resp, nil
				}

				host.providers[key] = func() (plugin.Provider, error) {
					pluginProvider, err := host.ProviderFromPath(pctx, targetDirectory, env.Global())
					if err != nil {
						return nil, fmt.Errorf("load provider %s from %s: %w", pkg, targetDirectory, err)
					}
					return pluginProvider, nil
				}
				eng.providersCache.Store(cacheKey, true)
			}
		} else {
			host.providers[key] = func() (plugin.Provider, error) {
				return host.serveProvider(provider())
			}
		}
	}

	// Generate SDKs for all the packages we need
	artifactsDir := filepath.Join(token.TemporaryDirectory, "artifacts")

	// For each test run collect the packages reported by PCL
	packages := []*schema.Package{}
	for i, run := range test.Runs {
		if i > 0 && test.RunsShareSource {
			break
		}

		// Create a source directory for the test
		sourceDir := filepath.Join(token.TemporaryDirectory, "source", req.Test)
		if len(test.Runs) > 1 && !test.RunsShareSource {
			sourceDir = filepath.Join(sourceDir, strconv.Itoa(i))
		}
		err = os.MkdirAll(sourceDir, 0o700)
		if err != nil {
			return nil, fmt.Errorf("create source dir: %w", err)
		}

		// Find and copy the tests PCL code to the source dir
		pclDir := filepath.Join("testdata", req.Test)
		if len(test.Runs) > 1 && !test.RunsShareSource {
			pclDir = filepath.Join(pclDir, strconv.Itoa(i))
		}
		err = copyDirectory(eng.testdata, pclDir, sourceDir, nil, nil)
		if err != nil {
			return nil, fmt.Errorf("copy source test data: %w", err)
		}
		if run.Main != "" {
			sourceDir = filepath.Join(sourceDir, run.Main)
		}

		program, diagnostics, err := pcl.BindDirectory(sourceDir, loader)
		if err != nil {
			return nil, fmt.Errorf("bind PCL program: %v", err)
		}
		if diagnostics.HasErrors() {
			return nil, fmt.Errorf("bind PCL program: %v", diagnostics)
		}

		pkgs := program.PackageReferences()
		// We should be able to get a full def for each package
		for _, pkg := range pkgs {
			if pkg.Name() == "pulumi" {
				// No need to write the pulumi package, it's builtin to core SDKs
				continue
			}
			def, err := pkg.Definition()
			if err != nil {
				return nil, fmt.Errorf("get package definition: %w", err)
			}
			exists := false
			for _, existing := range packages {
				if existing.Name == def.Name {
					exists = true
				}
			}
			if !exists {
				packages = append(packages, def)
			}
		}
	}

	// We always override the core "pulumi" package to point to the local core SDK we built as part of test
	// setup.
	sdks := map[string]string{}
	localDependencies := map[string]string{}
	if token.CoreArtifact != "" {
		localDependencies["pulumi"] = token.CoreArtifact
	}
	packageSet := make(map[string]struct{}, len(packages))
	for _, pkg := range packages {
		packageSet[pkg.Name] = struct{}{}
	}
	// Check that all dependencies are fulfilled
	for _, pkg := range packages {
		for _, dep := range pkg.Dependencies {
			if _, ok := packageSet[dep.Name]; !ok {
				return nil, fmt.Errorf("package %s depends on %s, but it is not present", pkg.Name, dep.Name)
			}
		}
	}
	// Sort the packages, so dependent packages are generated first
	sort.Slice(packages, func(i, j int) bool {
		return hasDependency(packages[j], packages[i].Name)
	})

	// We only generate sdks if running in non-local mode
	if !token.Local {
		for _, pkg := range packages {
			sdkName := fmt.Sprintf("%s-%s", pkg.Name, pkg.Version)
			sdkTempDir := filepath.Join(token.TemporaryDirectory, "sdks", sdkName)
			sdks[sdkName] = sdkTempDir
			// Multiple tests might try to generate the same SDK at the same time so we need to be atomic here. We do this
			// using a per-sdk lock for fine grained control. The generated SDK artifacts are then cached, and will be
			// reused.
			response, err := func() (*testingrpc.RunLanguageTestResponse, error) {
				lock, _ := eng.sdkLocks.LoadOrStore(sdkTempDir, &sync.Mutex{})
				lock.Lock()
				defer lock.Unlock()

				sdkArtifact, ok := eng.artifactMap.Load(sdkTempDir)
				if ok {
					// If the directory already exists then we know we already created the artifact.
					// Just use it
					localDependencies[pkg.Name] = sdkArtifact
					return nil, nil
				}

				err = os.MkdirAll(sdkTempDir, 0o755)
				if err != nil {
					return nil, fmt.Errorf("create temp sdks dir: %w", err)
				}

				schemaBytes, err := pkg.MarshalJSON()
				if err != nil {
					return nil, fmt.Errorf("marshal schema for provider %s: %w", pkg.Name, err)
				}

				diags, err := languageClient.GeneratePackage(ctx,
					sdkTempDir, string(schemaBytes), nil, pctx.LoaderAddr(), localDependencies, false,
					test.SDKPluginChecksums[pkg.Name])
				if err != nil {
					return makeTestResponse(fmt.Sprintf("generate package %s: %v", pkg.Name, err)), nil
				}
				// TODO: Might be good to test warning diagnostics here
				if diags.HasErrors() {
					return makeTestResponse(fmt.Sprintf("generate package %s: %v", pkg.Name, diags)), nil
				}

				snapshotDir := filepath.Join(token.SnapshotDirectory, "sdks", sdkName)
				sdkSnapshotDir, err := editSnapshot(sdkTempDir, snapshotEdits)
				if err != nil {
					return nil, fmt.Errorf("sdk snapshot creation for %s: %w", pkg.Name, err)
				}
				validations, err := doSnapshot(eng.DisableSnapshotWriting, sdkSnapshotDir, snapshotDir)
				// If we made a snapshot edit we can clean it up now
				if sdkSnapshotDir != sdkTempDir {
					err := os.RemoveAll(sdkSnapshotDir)
					if err != nil {
						return nil, fmt.Errorf("remove snapshot dir: %w", err)
					}
				}
				if err != nil {
					return nil, fmt.Errorf("sdk snapshot validation for %s: %w", pkg.Name, err)
				}
				if len(validations) > 0 {
					return makeTestResponse(
						fmt.Sprintf("sdk snapshot validation for %s failed:\n%s",
							pkg.Name, strings.Join(validations, "\n"))), nil
				}

				// Pack the SDK and add it to the artifact dependencies, we do this in the temporary directory so that
				// any intermediate build files don't end up getting captured in the snapshot folder.
				generatedFiles, err := listFiles(sdkTempDir)
				if err != nil {
					return nil, fmt.Errorf("list generated sdk files for %s: %w", pkg.Name, err)
				}
				sdkArtifact, err = languageClient.Pack(ctx, sdkTempDir, artifactsDir)
				if err != nil {
					return nil, fmt.Errorf("sdk packing for %s: %w", pkg.Name, err)
				}
				localDependencies[pkg.Name] = sdkArtifact
				eng.artifactMap.Store(sdkTempDir, sdkArtifact)

				// Check that packing the SDK didn't mutate any files, but it may have added ignorable build files.
				// Again we need to make a snapshot edit for this.
				sdkSnapshotDir, err = editSnapshot(sdkTempDir, snapshotEdits)
				if err != nil {
					return nil, fmt.Errorf("sdk snapshot creation for %s: %w", pkg.Name, err)
				}
				validations, err = compareDirectories(sdkSnapshotDir, snapshotDir, true /* allowNewFiles */)
				// If we made a snapshot edit we can clean it up now
				if sdkSnapshotDir != sdkTempDir {
					err := os.RemoveAll(sdkSnapshotDir)
					if err != nil {
						return nil, fmt.Errorf("remove snapshot dir: %w", err)
					}
				}
				if err != nil {
					return nil, fmt.Errorf("sdk post pack change validation for %s: %w", pkg.Name, err)
				}
				if len(validations) > 0 {
					return makeTestResponse(
						fmt.Sprintf("sdk post pack change validation for %s failed:\n%s",
							pkg.Name, strings.Join(validations, "\n"))), nil
				}

				if !isWithin(sdkArtifact, sdkTempDir) {
					if err := removeNewFiles(sdkTempDir, generatedFiles); err != nil {
						return nil, fmt.Errorf("remove sdk build files for %s: %w", pkg.Name, err)
					}
				}

				return nil, nil
			}()
			if response != nil || err != nil {
				return response, err
			}
		}
	}

	// Just use base64 "secrets" for these tests
	sm := b64secrets.NewBase64SecretsManager()

	// Create a temp dir for the a diy backend to run in for the test
	backendDir := filepath.Join(token.TemporaryDirectory, "backends", req.Test)
	err = os.MkdirAll(backendDir, 0o755)
	if err != nil {
		return nil, fmt.Errorf("create temp backend dir: %w", err)
	}
	testBackend, err := diy.New(ctx, snk, "file://"+backendDir, nil)
	if err != nil {
		return nil, fmt.Errorf("create diy backend: %w", err)
	}

	// Create any stack references needed for the test
	if err := createStackReferences(ctx, sm, testBackend, test.StackReferences); err != nil {
		return nil, err
	}

	languageTestResult, err := runLanguageTests(ctx, token, req.Test, test, loader, packages,
		sdks, localDependencies, languageClient,
		eng.DisableSnapshotWriting, snapshotEdits, testBackend, stdout, stderr, pctx, "projects", eng.testdata)
	if err != nil || !languageTestResult.Success || token.ConverterPluginTarget == "" || req.SkipConvertTests {
		return languageTestResult, err
	}

	// Now that normal language tests have run successfully, we want to run the converter test

	converterConn, err := grpc.NewClient(token.ConverterPluginTarget,
		append(rpcutil.AuthDialOptions(rpcutil.ProcessRunToken()),
			grpc.WithTransportCredentials(insecure.NewCredentials()))...)
	if err != nil {
		return nil, fmt.Errorf("dial converter plugin: %w", err)
	}

	// Use isolated temp and snapshot directories for the eject run so it doesn't overwrite the
	// normal project dir or project snapshots.

	ejectToken := token
	ejectToken.TemporaryDirectory = filepath.Join(token.TemporaryDirectory, "eject")
	if err := os.MkdirAll(ejectToken.TemporaryDirectory, 0o755); err != nil {
		return nil, fmt.Errorf("create eject temporary dir: %w", err)
	}

	ejectTestingClient := roundTripClient{
		LanguageRuntime:        languageClient,
		converter:              pulumirpc.NewConverterClient(converterConn),
		disableSnapshotWriting: eng.DisableSnapshotWriting,
		snapshotEdits:          snapshotEdits,
		projectsBaseDir:        filepath.Join(ejectToken.TemporaryDirectory, "round-tripped-project"),
		ejectSnapshotBaseDir:   filepath.Join(token.SnapshotDirectory, "eject-pcl"),
	}

	// Use a fresh backend dir so the eject run doesn't collide with the stack from the first run.
	ejectBackendDir := filepath.Join(token.TemporaryDirectory, "backends", req.Test+"-eject")
	if err := os.MkdirAll(ejectBackendDir, 0o755); err != nil {
		return nil, fmt.Errorf("create eject backend dir: %w", err)
	}
	ejectTestBackend, err := diy.New(ctx, snk, "file://"+ejectBackendDir, nil)
	if err != nil {
		return nil, fmt.Errorf("create eject diy backend: %w", err)
	}
	if err := createStackReferences(ctx, sm, ejectTestBackend, test.StackReferences); err != nil {
		return nil, err
	}

	return runLanguageTests(ctx, ejectToken, req.Test, test, loader, packages,
		sdks, localDependencies, ejectTestingClient,
		eng.DisableSnapshotWriting, snapshotEdits, ejectTestBackend, stdout, stderr, pctx,
		"round-tripped-project", eng.testdata)
}

func createStackReferences(
	ctx context.Context, sm secrets.Manager, b diy.Backend, stackRefs map[string]property.Map,
) error {
	for name, outputs := range stackRefs {
		ref, err := b.ParseStackReference(name)
		if err != nil {
			return fmt.Errorf("parse test stack reference: %w", err)
		}

		s, err := b.CreateStack(ctx, ref, "", nil, nil)
		if err != nil {
			return fmt.Errorf("create test stack reference: %w", err)
		}

		stackName := ref.Name()
		projectName, has := ref.Project()
		if !has {
			return fmt.Errorf("stack reference %s has no project", ref)
		}
		resourceName := fmt.Sprintf("%s-%s", projectName, stackName)

		snap := &deploy.Snapshot{
			SecretsManager: sm,
			Resources: []*pkgresource.State{
				{
					Type: resource.RootStackType,
					URN: resource.CreateURN(resourceName, string(resource.RootStackType), "",
						string(projectName), stackName.String()),
					Outputs: resource.ToResourcePropertyMap(outputs),
				},
			},
		}

		untypedDeployment, err := stack.SerializeUntypedDeployment(ctx, snap, nil /*opts*/)
		if err != nil {
			return fmt.Errorf("serialize deployment: %w", err)
		}

		if err := backend.ImportStackDeployment(ctx, s, untypedDeployment); err != nil {
			return fmt.Errorf("import deployment: %w", err)
		}
	}
	return nil
}

func runLanguageTests(
	ctx context.Context, token testToken, testName string, test tests.LanguageTest,
	loader schema.ReferenceLoader, packages []*schema.Package, sdks, localDependencies map[string]string,
	languageClient plugin.LanguageRuntime,
	disableSnapshotWriting bool, snapshotEdits []compiledReplacement,
	testBackend diy.Backend,
	stdout, stderr *bytes.Buffer,
	pctx *plugin.Context,
	projectDir string,
	testdata fs.FS,
) (*testingrpc.RunLanguageTestResponse, error) {
	sm := b64secrets.NewBase64SecretsManager()
	dec := sm.Decrypter()

	var result tests.LResult
	for i, run := range test.Runs {
		sourceDir := filepath.Join(token.TemporaryDirectory, "source", testName)
		projectSubDir := projectDir
		projectDir := filepath.Join(token.TemporaryDirectory, projectDir, testName)
		if i == 0 || !test.RunsShareSource {
			// Create a source directory for the test
			if len(test.Runs) > 1 && !test.RunsShareSource {
				sourceDir = filepath.Join(sourceDir, strconv.Itoa(i))
			}

			if err := os.MkdirAll(sourceDir, 0o700); err != nil {
				return nil, fmt.Errorf("create source dir: %w", err)
			}

			// Find and copy the tests PCL code to the source dir
			pclDir := filepath.Join("testdata", testName)
			if len(test.Runs) > 1 && !test.RunsShareSource {
				pclDir = filepath.Join(pclDir, strconv.Itoa(i))
			}

			if err := copyDirectory(testdata, pclDir, sourceDir, nil, nil); err != nil {
				return nil, fmt.Errorf("copy source test data: %w", err)
			}

			// Create a directory for the project
			if len(test.Runs) > 1 && !test.RunsShareSource {
				projectDir = filepath.Join(projectDir, strconv.Itoa(i))
			}

			if err := os.MkdirAll(projectDir, 0o755); err != nil {
				return nil, fmt.Errorf("create project dir: %w", err)
			}
		}

		// Generate the project and read in the Pulumi.yaml
		rootDirectory := sourceDir
		projectJSON := func() string {
			if run.Main == "" {
				return fmt.Sprintf(`{"name": "%s"}`, testName)
			}
			sourceDir = filepath.Join(sourceDir, run.Main)
			return fmt.Sprintf(`{"name": "%s", "main": "%s"}`, testName, run.Main)
		}()

		// Check the PCL is valid and get the list of packages it reports
		program, diags, err := pcl.BindDirectory(sourceDir, loader)
		if err != nil {
			return nil, fmt.Errorf("bind PCL program: %v", err)
		}
		if diags.HasErrors() {
			return nil, fmt.Errorf("bind PCL program: %v", diags)
		}
		programPackages := program.PackageReferences()

		if i == 0 || !test.RunsShareSource {
			// TODO(https://github.com/pulumi/pulumi/issues/13940): We don't report back warning diagnostics here
			var diagnostics hcl.Diagnostics

			// If we're running in local mode we need to generate the packages first before calling GenerateProject
			if token.Local {
				for _, pkg := range packages {
					sdkName := fmt.Sprintf("%s-%s", pkg.Name, pkg.Version)
					sdkTargetDir := filepath.Join(projectDir, "sdks", sdkName)
					sdks[sdkName] = sdkTargetDir

					schemaBytes, err := pkg.MarshalJSON()
					if err != nil {
						return nil, fmt.Errorf("marshal schema for provider %s: %w", pkg.Name, err)
					}

					diags, err := languageClient.GeneratePackage(ctx,
						sdkTargetDir, string(schemaBytes), nil, pctx.LoaderAddr(), localDependencies, false,
						test.SDKPluginChecksums[pkg.Name])
					if err != nil {
						return makeTestResponse(fmt.Sprintf("generate package %s: %v", pkg.Name, err)), nil
					}
					// TODO: Might be good to test warning diagnostics here
					if diags.HasErrors() {
						return makeTestResponse(fmt.Sprintf("generate package %s: %v", pkg.Name, diags)), nil
					}
					localDependencies[pkg.Name] = sdkTargetDir
				}
			}

			// If an override has been supplied for the given test, we'll just copy that over as-is, instead of calling
			// GenerateProject to generate a program for testing.
			if programOverride, ok := token.ProgramOverrides[testName]; ok {
				err = copyDirectory(os.DirFS(programOverride.Paths[i]), ".", projectDir, nil, nil)
				if err != nil {
					return nil, fmt.Errorf("copy override testdata: %w", err)
				}
			} else {
				diagnostics, err = languageClient.GenerateProject(
					ctx,
					sourceDir, projectDir, projectJSON, true, pctx.LoaderAddr(), pctx.MapperAddr(), localDependencies)
				if err != nil {
					return makeTestResponse(fmt.Sprintf("generate project: %v", err)), nil
				}
				if diagnostics.HasErrors() {
					return makeTestResponse(fmt.Sprintf("generate project: %v", diagnostics)), nil
				}

				// GenerateProject only handles the .pp source files it doesn't copy across other files like testdata so we copy
				// them across here.
				err = copyDirectory(os.DirFS(rootDirectory), ".", projectDir, nil, []string{".pp"})
				if err != nil {
					return nil, fmt.Errorf("copy testdata: %w", err)
				}
				snapshotDir := filepath.Join(token.SnapshotDirectory, projectSubDir, testName)
				if len(test.Runs) > 1 && !test.RunsShareSource {
					snapshotDir = filepath.Join(snapshotDir, strconv.Itoa(i))
				}
				projectDirSnapshot, err := editSnapshot(projectDir, snapshotEdits)
				if err != nil {
					return nil, fmt.Errorf("program snapshot creation: %w", err)
				}
				validations, err := doSnapshot(disableSnapshotWriting, projectDirSnapshot, snapshotDir)
				if err != nil {
					return nil, fmt.Errorf("program snapshot validation: %w", err)
				}
				if len(validations) > 0 {
					return makeTestResponse("program snapshot validation failed:\n" + strings.Join(validations, "\n")), nil
				}
				// If we made a snapshot edit we can clean it up now
				if projectDirSnapshot != projectDir {
					err = os.RemoveAll(projectDirSnapshot)
					if err != nil {
						return nil, fmt.Errorf("remove snapshot dir: %w", err)
					}
				}
			}
		}

		project, err := workspace.LoadProject(filepath.Join(projectDir, "Pulumi.yaml"))
		if err != nil {
			return makeTestResponse(fmt.Sprintf("load project: %v", err)), nil
		}

		info := &engine.Projinfo{Proj: project, Root: projectDir}
		pwd, main, err := info.GetPwdMain()
		if err != nil {
			return makeTestResponse(fmt.Sprintf("get pwd main: %v", err)), nil
		}

		programInfo := plugin.NewProgramInfo(
			projectDir, /* rootDirectory */
			pwd,        /* programDirectory */
			main,
			project.Runtime.Options())

		resp := installDependencies(ctx, languageClient, programInfo, false /* isPlugin */)
		if resp != nil {
			return resp, nil
		}

		// TODO(https://github.com/pulumi/pulumi/issues/13942): This should only add new things, don't modify

		// Query the language plugin for what it thinks the project dependencies are, we expect to see pulumi and the SDKs.
		// We make a transitive query here because some languages (e.g. Python) treat dependencies as transitive if any of
		// their dependencies has a dependency on the package, even if the program also directly lists it as a dependency as
		// well.
		dependencies, err := languageClient.GetProgramDependencies(ctx, programInfo, true)
		if err != nil {
			return makeTestResponse(fmt.Sprintf("get program dependencies: %v", err)), nil
		}
		expectedDependencies := []plugin.DependencyInfo{}
		if token.CoreVersion != "" {
			expectedDependencies = append(expectedDependencies, plugin.DependencyInfo{
				Name: "pulumi", Version: token.CoreVersion,
			})
		}
		for _, pkg := range programPackages {
			if pkg.Name() == "pulumi" {
				// Skip the pulumi package, the version for that is handled above.
				continue
			}

			expectedDependencies = append(expectedDependencies, plugin.DependencyInfo{
				Name:    pkg.Name(),
				Version: pkg.Version().String(),
			})
		}
		for _, expectedDependency := range expectedDependencies {
			// We have to do some fuzzy matching by name here because the language plugin returns the name of the
			// library, which is generally _not_ just the plugin name. e.g. "@pulumi/aws" for the nodejs aws library.

			// When checking for version equality we _want_ to do a semver exact match but not all languages support
			// semver, so we will allow a fuzzy match of the version as well.
			versionsMatch := func(expected, actual string) bool {
				if expected == actual {
					return true
				}
				// Actual might be the empty string, some languages can't always return versions especially for local
				// dependencies. In this case we treat it as matching as this is just supposed to be a best effort check.
				if actual == "" {
					return true
				}

				// Expected _will_ be a semver (because we got it from the provider version), but actual could be
				// _anything_. We assume it will at least have the major.minor.patch part from the expected semver.
				expectedSV := semver.MustParse(expected)
				expectedSV.Pre = nil
				expectedSV.Build = nil
				expected = expectedSV.String()

				return strings.Contains(actual, expected)
			}

			// found is the version we've found for this dependency, if any. We fuzzy match by name and then check version
			// so this is just to give better error messages. For our main dependencies we should have a different version
			// for every package, so the fuzzy check by name then exact check by version should be unique.
			var found *string
			for _, actual := range dependencies {
				sanatize := func(s string) string {
					return strings.ToLower(
						strings.ReplaceAll(
							strings.ReplaceAll(s, "_", ""),
							"-", ""))
				}

				if strings.Contains(sanatize(actual.Name), sanatize(expectedDependency.Name)) {
					found = &actual.Version
					if versionsMatch(expectedDependency.Version, actual.Version) {
						break
					}
				}
			}

			if found == nil {
				return makeTestResponse("missing expected dependency " + expectedDependency.Name), nil
			} else if !versionsMatch(expectedDependency.Version, *found) {
				return makeTestResponse(fmt.Sprintf("dependency %s has unexpected version %s, expected %s",
					expectedDependency.Name, *found, expectedDependency.Version)), nil
			}
		}

		// Query the language plugin for what it thinks the project packages are, we expect to see the SDKs.
		// This is the conformance hook that used to live behind Host.EnsurePlugins: now that the engine ensures
		// plugins inline, the runner checks GetRequiredPackages directly here. Tests opt out of the check with
		// SkipEnsurePluginsValidation when the program intentionally diverges (e.g. version-pinning tests).
		if !test.SkipEnsurePluginsValidation {
			packages, _, err := languageClient.GetRequiredPackages(ctx, programInfo)
			if err != nil {
				return makeTestResponse(fmt.Sprintf("get required packages: %v", err)), nil
			}
			expectedPackages := []workspace.PackageDescriptor{}
			for _, pkg := range programPackages {
				if pkg.Name() == "pulumi" {
					// Skip the pulumi package, the version for that is handled above.
					continue
				}

				pkgDef, err := pkg.Definition()
				if err != nil {
					return makeTestResponse(fmt.Sprintf("get package definition: %v", err)), nil
				}

				// Replacement and extension parameterization keep their base plugin
				// in different slots, but both resolve to the same base-plugin +
				// parameterization descriptor a program depends on.
				var baseName string
				var baseVersion semver.Version
				var parameter []byte
				var parameterized bool
				var isExtension bool
				switch {
				case pkgDef.Parameterization != nil:
					baseName = pkgDef.Parameterization.BasePlugin.Name
					baseVersion = pkgDef.Parameterization.BasePlugin.Version
					parameter = pkgDef.Parameterization.Parameter
					parameterized = true
				case pkgDef.ExtensionParameterization != nil:
					baseName = pkgDef.ExtensionParameterization.BaseProvider.Name
					baseVersion = pkgDef.ExtensionParameterization.BaseProvider.Version
					parameter = pkgDef.ExtensionParameterization.Parameter
					parameterized = true
					isExtension = true
				}

				var desc workspace.PackageDescriptor
				if !parameterized {
					desc = workspace.PackageDescriptor{
						PluginDescriptor: workspace.PluginDescriptor{
							Name:    pkgDef.Name,
							Version: pkgDef.Version,
						},
					}
				} else {
					desc = workspace.PackageDescriptor{
						PluginDescriptor: workspace.PluginDescriptor{
							Name:    baseName,
							Version: &baseVersion,
						},
					}
					param := &workspace.Parameterization{
						Name:    pkgDef.Name,
						Version: *pkgDef.Version,
						Value:   parameter,
					}
					// Replacement and extension parameterization live in different
					// descriptor slots; the real language hosts report extensions via
					// the extension slot, so the expectation must match.
					if isExtension {
						desc.ExtensionParameterization = param
					} else {
						desc.Parameterization = param
					}
				}

				expectedPackages = append(expectedPackages, desc)
			}

			versionsMatch := func(expected, actual *semver.Version) bool {
				if expected == nil && actual == nil {
					return true
				}
				if expected == nil || actual == nil {
					return false
				}
				return expected.EQ(*actual)
			}
			parameterizationsMatch := func(expected, actual *workspace.Parameterization) bool {
				if expected == nil && actual == nil {
					return true
				}
				if expected == nil || actual == nil {
					return false
				}
				return expected.Name == actual.Name &&
					versionsMatch(&expected.Version, &actual.Version) &&
					slices.Equal(expected.Value, actual.Value)
			}
			// Replacement and extension parameterization both carry base+name+value.
			// SDK language hosts report an extension in the extension slot while the
			// PCL host reports it in the parameterization slot, so compare whichever
			// slot holds the parameterization.
			effectiveParam := func(d workspace.PackageDescriptor) *workspace.Parameterization {
				if d.ExtensionParameterization != nil {
					return d.ExtensionParameterization
				}
				return d.Parameterization
			}
			for _, expectedPackage := range expectedPackages {
				var found bool
				for _, actual := range packages {
					if actual.Name == expectedPackage.Name &&
						versionsMatch(expectedPackage.Version, actual.Version) &&
						parameterizationsMatch(effectiveParam(expectedPackage), effectiveParam(actual)) {
						checksums := test.SDKPluginChecksums[expectedPackage.PackageName()]
						if len(checksums) != 0 && !maps.EqualFunc(checksums, actual.Checksums, bytes.Equal) {
							return makeTestResponse(fmt.Sprintf("package %v checksums: got %x, want %x",
								actual, actual.Checksums, checksums)), nil
						}
						found = true
						break
					}
				}

				if !found {
					return makeTestResponse(fmt.Sprintf("missing expected package %v", expectedPackage)), nil
				}
			}
			// For packages we need a symmetric check, we shouldn't have any packages that _aren't_ expected.
			for _, actual := range packages {
				var found bool
				for _, expectedPackage := range expectedPackages {
					if actual.Name == expectedPackage.Name &&
						versionsMatch(expectedPackage.Version, actual.Version) &&
						parameterizationsMatch(effectiveParam(expectedPackage), effectiveParam(actual)) {
						found = true
						break
					}
				}

				if !found {
					return makeTestResponse(fmt.Sprintf("unexpected extra package %v", actual)), nil
				}
			}
		}

		testBackend.SetCurrentProject(project)

		// Create a new stack for the test
		stackReference, err := testBackend.ParseStackReference("test")
		if err != nil {
			return nil, fmt.Errorf("parse test stack reference: %w", err)
		}
		var s backend.Stack
		if i == 0 {
			s, err = testBackend.CreateStack(ctx, stackReference, projectDir, nil, nil)
			if err != nil {
				return nil, fmt.Errorf("create test stack: %w", err)
			}
		} else {
			s, err = testBackend.GetStack(ctx, stackReference)
			if err != nil {
				return nil, fmt.Errorf("get test stack: %w", err)
			}
		}
		// Update the stack tags for the test run, nil is not valid so check for that and use an empty map
		// instead if needed.
		tags := run.StackTags
		if tags == nil {
			tags = map[string]string{}
		}
		err = testBackend.UpdateStackTags(ctx, s, tags)
		if err != nil {
			return nil, fmt.Errorf("update stack tags: %w", err)
		}

		updateOptions := run.UpdateOptions
		updateOptions.HostFactory = func(
			ctx context.Context, d, statusD diag.Sink, debug plugin.DebugContext,
		) (plugin.Host, error) {
			return pctx.Host, nil
		}

		// Translate the policy pack option on the test to point to the paths given by the testdata
		if len(run.PolicyPacks) > 0 && token.PolicyPackDirectory == "" {
			return nil, errors.New("policy packs specified but no policy pack directory given")
		}

		for policyPack, policyConfig := range run.PolicyPacks {
			// Write the policy config to a JSON file
			var policyConfigFile string
			if len(policyConfig) != 0 {
				policyConfigFile = filepath.Join(projectDir, policyPack+".json")
				jsonBytes, err := json.Marshal(policyConfig)
				if err != nil {
					return nil, fmt.Errorf("marshal policy config: %w", err)
				}
				err = os.WriteFile(policyConfigFile, jsonBytes, 0o600)
				if err != nil {
					return nil, fmt.Errorf("write policy config: %w", err)
				}
			}

			// Copy the policy pack to a temporary directory and link in the core SDK into it
			policyPackDir := filepath.Join(token.TemporaryDirectory, "policy_packs", policyPack)
			err = os.MkdirAll(policyPackDir, 0o755)
			if err != nil {
				return nil, fmt.Errorf("create policy pack dir: %w", err)
			}
			err = copyDirectory(os.DirFS(token.PolicyPackDirectory), policyPack, policyPackDir, nil, nil)
			if err != nil {
				return nil, fmt.Errorf("copy policy pack: %w", err)
			}

			policyInfo := plugin.NewProgramInfo(policyPackDir, policyPackDir, ".", nil)

			// Link the core SDK into the policy pack
			linkDeps := []workspace.LinkablePackageDescriptor{{
				Path: token.CoreArtifact,
				Descriptor: workspace.PackageDescriptor{
					PluginDescriptor: workspace.PluginDescriptor{
						Name: "pulumi",
					},
				},
			}}
			_, err = languageClient.Link(ctx, policyInfo, linkDeps, pctx.LoaderAddr())
			if err != nil {
				return makeTestResponse(fmt.Sprintf("link program: %v", err)), nil
			}

			// Install the dependencies for the policy pack
			resp := installDependencies(ctx, languageClient, policyInfo, true /* isPlugin */)
			if resp != nil {
				return resp, nil
			}

			pack := engine.LocalPolicyPack{
				Path:   policyPackDir,
				Config: policyConfigFile,
			}

			updateOptions.LocalPolicyPacks = append(updateOptions.LocalPolicyPacks, pack)
		}

		if run.AssertPolicyInfo != nil {
			policyInfos := make(map[string]plugin.AnalyzerInfo, len(updateOptions.LocalPolicyPacks))
			for _, pack := range updateOptions.LocalPolicyPacks {
				name := filepath.Base(pack.Path)
				analyzer, err := pctx.Host.PolicyAnalyzer(pctx, tokens.QName(name), pack.Path,
					&plugin.PolicyAnalyzerOptions{
						Project: string(project.Name),
						Stack:   stackReference.Name().String(),
					})
				if err != nil {
					return makeTestResponse(fmt.Sprintf("load policy pack %s: %v", name, err)), nil
				}
				info, err := analyzer.GetAnalyzerInfo(ctx)
				if err != nil {
					return makeTestResponse(fmt.Sprintf("get policy pack %s info: %v", name, err)), nil
				}
				policyInfos[name] = info
			}

			result = tests.WithL(func(l *tests.L) {
				run.AssertPolicyInfo(l, policyInfos)
			})
			if result.Failed {
				return &testingrpc.RunLanguageTestResponse{
					Success:  !result.Failed,
					Messages: result.Messages,
					Stdout:   stdout.String(),
					Stderr:   stderr.String(),
				}, nil
			}
		}

		// Set up the stack and engine configuration
		opts := backend.UpdateOptions{
			AutoApprove: true,
			SkipPreview: true,
			Display: backendDisplay.Options{
				Color:  colors.Never,
				Stdout: stdout,
				Stderr: stderr,
				// Match the default of the CLI, so that a large output value does not dominate the test log
				// and the time of the test.
				TruncateOutput: os.Getenv("PULUMI_LANGUAGE_TEST_SHOW_FULL_OUTPUT") != "true",
			},
			Engine: updateOptions,
		}

		cfg := backend.StackConfiguration{
			Config:    run.Config,
			Decrypter: dec,
		}

		updateOperation := backend.UpdateOperation{
			Proj:               project,
			Root:               projectDir,
			Opts:               opts,
			M:                  &backend.UpdateMetadata{},
			StackConfiguration: cfg,
			SecretsManager:     sm,
			SecretsProvider:    b64secrets.Base64SecretsProvider,
			Scopes:             backend.CancellationScopes,
		}

		assertPreview := run.AssertPreview
		if assertPreview == nil {
			// if no assertPreview is provided for the test run, we create a default implementation
			// where we simply assert that the preview changes did not error
			assertPreview = func(
				l *tests.L, args tests.AssertPreviewArgs,
			) {
				require.NoErrorf(l, args.Err, "expected no error in preview")
			}
		}

		// Perform a preview on the stack
		eventsCts := &promise.CompletionSource[[]engine.Event]{}
		eventSink := make(chan engine.Event, 1)
		go func() {
			events := []engine.Event{}
			for event := range eventSink {
				events = append(events, event)
			}
			eventsCts.Fulfill(events)
		}()

		plan, previewChanges, res := backend.PreviewStack(ctx, s, updateOperation, eventSink)
		close(eventSink)
		events, err := eventsCts.Promise().Result(ctx)
		if err != nil {
			return nil, fmt.Errorf("preview events: %w", err)
		}

		// assert preview results
		previewResult := tests.WithL(func(l *tests.L) {
			assertPreview(l, tests.AssertPreviewArgs{
				ProjectDirectory: projectDir,
				Err:              res,
				Plan:             plan,
				Changes:          previewChanges,
				Events:           events,
				SDKs:             sdks,
			})
		})

		if previewResult.Failed {
			return &testingrpc.RunLanguageTestResponse{
				Success:  !previewResult.Failed,
				Messages: previewResult.Messages,
				Stdout:   stdout.String(),
				Stderr:   stderr.String(),
			}, nil
		}

		eventsCts = &promise.CompletionSource[[]engine.Event]{}
		eventSink = make(chan engine.Event, 1)
		go func() {
			events := []engine.Event{}
			for event := range eventSink {
				events = append(events, event)
			}
			eventsCts.Fulfill(events)
		}()
		changes, res := backend.UpdateStack(ctx, s, updateOperation, eventSink)
		close(eventSink)
		events, err = eventsCts.Promise().Result(ctx)
		if err != nil {
			return nil, fmt.Errorf("preview events: %w", err)
		}

		var snap *deploy.Snapshot
		if res == nil {
			// Refetch the stack so we can get the snapshot
			s, err = testBackend.GetStack(ctx, stackReference)
			if err != nil {
				return nil, fmt.Errorf("get stack: %w", err)
			}

			snap, err = s.Snapshot(ctx, b64secrets.Base64SecretsProvider)
			if err != nil {
				return nil, fmt.Errorf("snapshot: %w", err)
			}
		} else {
			// We still want to try to get a snapshot, but won't error out
			// if we can't.
			s, err = testBackend.GetStack(ctx, stackReference)
			if err == nil {
				snap, _ = s.Snapshot(ctx, b64secrets.Base64SecretsProvider)
			}
		}

		result = tests.WithL(func(l *tests.L) {
			run.Assert(l, tests.AssertArgs{
				ProjectDirectory: projectDir,
				Err:              res,
				Snap:             snap,
				Changes:          changes,
				Events:           events,
				SDKs:             sdks,
			})
		})
		if result.Failed {
			return &testingrpc.RunLanguageTestResponse{
				Success:  !result.Failed,
				Messages: result.Messages,
				Stdout:   stdout.String(),
				Stderr:   stderr.String(),
			}, nil
		}
	}

	return &testingrpc.RunLanguageTestResponse{
		Success:  !result.Failed,
		Messages: result.Messages,
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
	}, nil
}

type roundTripClient struct {
	plugin.LanguageRuntime
	converter              pulumirpc.ConverterClient
	disableSnapshotWriting bool
	snapshotEdits          []compiledReplacement
	// projectsBaseDir is the base directory under which per-test project dirs live.
	// It is used to derive the relative path when constructing the eject PCL snapshot path.
	projectsBaseDir string
	// ejectSnapshotBaseDir is the root under which ejected-PCL snapshots are stored
	// (e.g. {SnapshotDirectory}/eject-pcl).
	ejectSnapshotBaseDir string
}

func (rtc roundTripClient) GenerateProject(ctx context.Context,
	sourceDirectory, targetDirectory, project string,
	strict bool, loaderTarget, mapperTarget string, localDependencies map[string]string,
) (hcl.Diagnostics, error) {
	pclDir, diags, err := rtc.roundTrip(
		context.TODO(), sourceDirectory, project, loaderTarget, mapperTarget, strict, localDependencies)
	if err != nil || diags.HasErrors() {
		return diags, err
	}
	defer func() { contract.IgnoreError(os.RemoveAll(pclDir)) }()

	if rtc.ejectSnapshotBaseDir != "" && rtc.projectsBaseDir != "" {
		rel, relErr := filepath.Rel(rtc.projectsBaseDir, targetDirectory)
		if relErr == nil {
			ejectSnapshotDir := filepath.Join(rtc.ejectSnapshotBaseDir, rel)
			pclDirSnapshot, snapErr := editSnapshot(pclDir, rtc.snapshotEdits)
			if snapErr != nil {
				return diags, fmt.Errorf("eject PCL snapshot creation: %w", snapErr)
			}
			validations, snapErr := doSnapshot(rtc.disableSnapshotWriting, pclDirSnapshot, ejectSnapshotDir)
			if pclDirSnapshot != pclDir {
				contract.IgnoreError(os.RemoveAll(pclDirSnapshot))
			}
			if snapErr != nil {
				return diags, fmt.Errorf("eject PCL snapshot validation: %w", snapErr)
			}
			if len(validations) > 0 {
				return diags, fmt.Errorf("eject PCL snapshot validation failed:\n%s",
					strings.Join(validations, "\n"))
			}
		}
	}

	diags2, err := rtc.LanguageRuntime.GenerateProject(ctx, pclDir, targetDirectory, project,
		strict, loaderTarget, mapperTarget, localDependencies)
	return diags.Extend(diags2), err
}

func (rtc roundTripClient) GenerateProgram(ctx context.Context,
	program map[string]string, loaderTarget, mapperTarget string, strict bool,
) (map[string][]byte, hcl.Diagnostics, error) {
	sourceDir, err := os.MkdirTemp("", "lang-to-pcl-source-*")
	if err != nil {
		return nil, nil, err
	}
	defer func() { contract.IgnoreError(os.RemoveAll(sourceDir)) }()

	for p, f := range program {
		p = filepath.Join(sourceDir, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return nil, nil, err
		}
		if err := os.WriteFile(p, []byte(f), 0o600); err != nil {
			return nil, nil, err
		}
	}

	project := "{\"name\": \"roundtrip\"}"
	pclDir, diags, err := rtc.roundTrip(ctx, sourceDir, project, loaderTarget, mapperTarget, strict, nil)
	if err != nil || diags.HasErrors() {
		return nil, diags, err
	}

	pclFiles := map[string]string{}
	walk := func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		pclFiles[strings.TrimPrefix(path, pclDir)] = string(content)
		return nil
	}
	if err := filepath.WalkDir(pclDir, walk); err != nil {
		return nil, diags, err
	}
	// TODO: Snapshot files
	lang, diags2, err := rtc.LanguageRuntime.GenerateProgram(ctx, pclFiles, loaderTarget, mapperTarget, strict)
	return lang, diags.Extend(diags2), err
}

func (rtc roundTripClient) roundTrip(
	ctx context.Context,
	sourceDirectory, project, loaderTarget, mapperTarget string, strict bool,
	localDependencies map[string]string,
) (string, hcl.Diagnostics, error) {
	tmpDir, err := os.MkdirTemp("", "pcl-to-lang-1-*")
	if err != nil {
		return "", nil, err
	}
	defer func() { contract.IgnoreError(os.RemoveAll(tmpDir)) }()

	diags, err := rtc.LanguageRuntime.GenerateProject(ctx,
		sourceDirectory, tmpDir, project, strict, loaderTarget, mapperTarget, localDependencies)
	if err != nil || diags.HasErrors() {
		return "", diags, err
	}

	ejectDir, err := os.MkdirTemp("", "lang-to-pcl-1-*")
	if err != nil {
		return "", diags, err
	}

	resp, err := rtc.converter.ConvertProgram(ctx, &pulumirpc.ConvertProgramRequest{
		SourceDirectory: tmpDir,
		TargetDirectory: ejectDir,
		LoaderTarget:    loaderTarget,
		MapperTarget:    mapperTarget,
	})
	for _, diag := range resp.GetDiagnostics() {
		diags = append(diags, plugin.RPCDiagnosticToHclDiagnostic(diag))
	}
	if err != nil || diags.HasErrors() {
		contract.IgnoreError(os.RemoveAll(tmpDir))
		return "", diags, err
	}

	// If the Pulumi.yaml has `main` set return the subpath
	proj, err := workspace.LoadProject(filepath.Join(ejectDir, "Pulumi.yaml"))
	if err != nil {
		return "", diags, fmt.Errorf("load ejected project: %w", err)
	}
	if proj.Main != "" {
		ejectDir = filepath.Join(ejectDir, proj.Main)
	}

	return ejectDir, diags, nil
}
