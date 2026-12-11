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

package pulumi

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

// The test is extracted from a panic using pulumi-docker and minified
// while still reproducing the panic. The issue is that the resource
// constructor `NewImage` processes `StringInput` and logs into a
// captured `*pulumi.Context` from `ApplyT`. The user program passes a
// vanilla `String`. The `ApplyT` is not tracked against the context
// join group, but the logging is, which causes the logging statement
// to appear as "dynamic" work that appeared unexpectedly after "all
// work was done", and race with the program completion `Wait`.
//
// The test is was made to pass by using a custom-made `workGroup`.
func TestLoggingFromApplyCausesNoPanics(t *testing.T) {
	t.Parallel()

	// Usually panics on iteration 100-200
	for i := range 1000 {
		t.Logf("Iteration %d\n", i)
		mocks := &testMonitor{}
		err := RunErr(func(ctx *Context) error {
			String("X").ToStringOutput().ApplyT(func(string) int {
				err := ctx.Log.Debug("Zzz", &LogArgs{})
				require.NoError(t, err)
				return 0
			})
			return nil
		}, WithMocks("project", "stack", mocks))
		require.NoError(t, err)
	}
}

func TestRunningUnderMocks(t *testing.T) {
	t.Parallel()

	t.Run("With mocks", func(t *testing.T) {
		t.Parallel()
		testCtxState := &contextState{
			monitor: &mockMonitor{},
		}
		testCtx := &Context{
			state: testCtxState,
		}
		assert.True(t, testCtx.RunningWithMocks())
	})

	t.Run("Without mocks", func(t *testing.T) {
		t.Parallel()
		testCtxState := &contextState{
			monitor: nil,
		}
		testCtx := &Context{
			state: testCtxState,
		}
		assert.False(t, testCtx.RunningWithMocks())
	})
}

// An extended version of `TestLoggingFromApplyCausesNoPanics`, more
// realistically demonstrating the original usage pattern.
func TestLoggingFromResourceApplyCausesNoPanics(t *testing.T) {
	t.Parallel()

	// Usually panics on iteration 100-200
	for i := range 1000 {
		t.Logf("Iteration %d\n", i)
		mocks := &testMonitor{}
		err := RunErr(func(ctx *Context) error {
			_, err := NewLoggingTestResource(t, ctx, "res", String("A"))
			require.NoError(t, err)
			return nil
		}, WithMocks("project", "stack", mocks))
		require.NoError(t, err)
	}
}

type LoggingTestResource struct {
	ResourceState
	TestOutput StringOutput
}

func NewLoggingTestResource(
	t *testing.T,
	ctx *Context,
	name string,
	input StringInput,
	opts ...ResourceOption,
) (*LoggingTestResource, error) {
	resource := &LoggingTestResource{}
	err := ctx.RegisterComponentResource("test:go:NewLoggingTestResource", name, resource, opts...)
	if err != nil {
		return nil, err
	}

	resource.TestOutput = input.ToStringOutput().ApplyT(func(inputValue string) (string, error) {
		time.Sleep(10 * time.Nanosecond)
		err := ctx.Log.Debug("Zzz", &LogArgs{})
		require.NoError(t, err)
		return inputValue, nil
	}).(StringOutput)

	outputs := Map(map[string]Input{
		"testOutput": resource.TestOutput,
	})

	err = ctx.RegisterResourceOutputs(resource, outputs)
	if err != nil {
		return nil, err
	}

	return resource, nil
}

// A contrived test demonstrating queueing work dynamically (`ApplyT`
// called from a separate goroutine). This used to cause a panic but
// is now resolved by using `workGroup`.
func TestWaitingCausesNoPanics(t *testing.T) {
	t.Parallel()

	for range 10 {
		mocks := &testMonitor{}
		err := RunErr(func(ctx *Context) error {
			o, set, _ := ctx.NewOutput()
			go func() {
				set(1)
				o.ApplyT(func(x any) any { return x })
			}()
			return nil
		}, WithMocks("project", "stack", mocks))
		require.NoError(t, err)
	}
}

func TestRegisterResourceMarshalErrorLogged(t *testing.T) {
	t.Parallel()

	var loggedErr error
	logError := func(_ *Context, err error) { loggedErr = err }

	mocks := &testMonitor{}
	err := runErrInner(func(ctx *Context) error {
		out, _, rejectOut := ctx.NewOutput()
		rejectOut(errors.New("intentional marshaling error"))
		var res struct{ CustomResourceState }
		return ctx.RegisterResource("test:index:res", "test", Map{"badProp": out}, &res)
	}, logError, WithMocks("project", "stack", mocks))

	require.Error(t, err)       //nolint:forbidigo // pre-existing
	require.Error(t, loggedErr) //nolint:forbidigo // pre-existing
	assert.Contains(t, loggedErr.Error(), "marshaling properties")
	assert.Contains(t, loggedErr.Error(), "badProp")
}

func TestCollapseAliases(t *testing.T) {
	t.Parallel()

	mocks := &testMonitor{
		NewResourceF: func(args MockResourceArgs) (string, resource.PropertyMap, error) {
			assert.Equal(t, "test:resource:type", args.TypeToken)
			return "myID", resource.PropertyMap{"foo": resource.NewProperty("qux")}, nil
		},
	}

	testCases := []struct {
		parentAliases  []Alias
		childAliases   []Alias
		totalAliasUrns int
		results        []URN
	}{
		{
			parentAliases:  []Alias{},
			childAliases:   []Alias{},
			totalAliasUrns: 0,
			results:        []URN{},
		},
		{
			parentAliases:  []Alias{},
			childAliases:   []Alias{{Type: String("test:resource:child2")}},
			totalAliasUrns: 1,
			results:        []URN{"urn:pulumi:stack::project::test:resource:type$test:resource:child2::myres-child"},
		},
		{
			parentAliases:  []Alias{},
			childAliases:   []Alias{{Name: String("child2")}},
			totalAliasUrns: 1,
			results:        []URN{"urn:pulumi:stack::project::test:resource:type$test:resource:child::child2"},
		},
		{
			parentAliases:  []Alias{{Type: String("test:resource:type3")}},
			childAliases:   []Alias{{Name: String("myres-child2")}},
			totalAliasUrns: 3,
			results: []URN{
				"urn:pulumi:stack::project::test:resource:type$test:resource:child::myres-child2",
				"urn:pulumi:stack::project::test:resource:type3$test:resource:child::myres-child",
				"urn:pulumi:stack::project::test:resource:type3$test:resource:child::myres-child2",
			},
		},
		{
			parentAliases:  []Alias{{Name: String("myres2")}},
			childAliases:   []Alias{{Name: String("myres-child2")}},
			totalAliasUrns: 3,
			results: []URN{
				"urn:pulumi:stack::project::test:resource:type$test:resource:child::myres-child2",
				"urn:pulumi:stack::project::test:resource:type$test:resource:child::myres2-child",
				"urn:pulumi:stack::project::test:resource:type$test:resource:child::myres2-child2",
			},
		},
		{
			parentAliases:  []Alias{{Name: String("myres2")}, {Type: String("test:resource:type3")}, {Name: String("myres3")}},
			childAliases:   []Alias{{Name: String("myres-child2")}, {Type: String("test:resource:child2")}},
			totalAliasUrns: 11,
			results: []URN{
				"urn:pulumi:stack::project::test:resource:type$test:resource:child::myres-child2",
				"urn:pulumi:stack::project::test:resource:type$test:resource:child2::myres-child",
				"urn:pulumi:stack::project::test:resource:type$test:resource:child::myres2-child",
				"urn:pulumi:stack::project::test:resource:type$test:resource:child::myres2-child2",
				"urn:pulumi:stack::project::test:resource:type$test:resource:child2::myres2-child",
				"urn:pulumi:stack::project::test:resource:type3$test:resource:child::myres-child",
				"urn:pulumi:stack::project::test:resource:type3$test:resource:child::myres-child2",
				"urn:pulumi:stack::project::test:resource:type3$test:resource:child2::myres-child",
				"urn:pulumi:stack::project::test:resource:type$test:resource:child::myres3-child",
				"urn:pulumi:stack::project::test:resource:type$test:resource:child::myres3-child2",
				"urn:pulumi:stack::project::test:resource:type$test:resource:child2::myres3-child",
			},
		},
	}

	for i := range testCases {
		testCase := testCases[i]
		err := RunErr(func(ctx *Context) error {
			var res testResource2
			err := ctx.RegisterResource("test:resource:type", "myres", &testResource2Inputs{}, &res,
				Aliases(testCase.parentAliases))
			require.NoError(t, err)
			urns, err := ctx.collapseAliases(testCase.childAliases, "test:resource:child", "myres-child", &res)
			require.NoError(t, err)
			require.Len(t, urns, testCase.totalAliasUrns)
			items := slice.Prealloc[any](len(urns))
			for _, item := range urns {
				items = append(items, item)
			}
			All(items...).ApplyT(func(urns any) bool {
				assert.ElementsMatch(t, urns, testCase.results)
				return true
			})
			return nil
		}, WithMocks("project", "stack", mocks))
		require.NoError(t, err)
	}
}

// Context with which to create a ProviderResource.
type Prov struct {
	name string
	t    string
}

// Invoke the creation
func (pr *Prov) i(ctx *Context, t *testing.T) ProviderResource {
	if pr == nil {
		return nil
	}
	p := &testProv{foo: pr.name}
	err := ctx.RegisterResource("pulumi:providers:"+pr.t, pr.name, nil, p)
	require.NoError(t, err)
	return p
}

// Context with which to create a Resource.
type Res struct {
	name string
	t    string
	// Providers to register with
	parent *Prov
}

// Invoke the creation
func (rs *Res) i(ctx *Context, t *testing.T) Resource {
	if rs == nil {
		return nil
	}
	r := &testRes{foo: rs.name}
	var err error
	if rs.parent == nil {
		err = ctx.RegisterResource(rs.t, rs.name, nil, r)
	} else {
		err = ctx.RegisterResource(rs.t, rs.name, nil, r, Provider(rs.parent.i(ctx, t)))
	}
	require.NoError(t, err)
	return r
}

func TestMergeProviders(t *testing.T) {
	t.Parallel()

	provType := func(t string) string {
		return "pulumi:providers:" + t
	}

	tests := []struct {
		t         string
		parent    *Res
		provider  *Prov
		providers []Prov

		// We expect that the names in expected match up with the providers in
		// the resulting map.
		expected []string
	}{
		{
			t:         provType("t"),
			providers: []Prov{{"t1", "t"}, {"r0", "r"}},
			expected:  []string{"t1", "r0"},
		},
		{
			t:         provType("t"),
			provider:  &Prov{"t0", "t"},
			providers: []Prov{{"t1", "t"}, {"r0", "r"}},
			// We expect that providers overrides provider
			expected: []string{"t1", "r0"},
		},
		{
			t:         provType("t"),
			provider:  &Prov{"t0", "t"},
			providers: []Prov{{"r0", "r"}},
			expected:  []string{"t0", "r0"},
		},
		{
			t:        provType("t"),
			parent:   &Res{"t0", "t", &Prov{"t1", "t"}},
			expected: []string{"t1"},
		},
		{
			t:        provType("t"),
			parent:   &Res{"t0", "t", nil},
			expected: []string{},
		},
		{
			t:         provType("t"),
			parent:    &Res{"t0", "t", &Prov{"t1", "t"}},
			provider:  &Prov{"t3", "t"},
			providers: []Prov{{"t2", "t"}},
			expected:  []string{"t2"},
		},
	}
	for i, tt := range tests {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()

			err := RunErr(func(ctx *Context) error {
				providers := map[string]ProviderResource{}
				for _, p := range tt.providers {
					providers[p.t] = p.i(ctx, t)
				}

				provMap, err := ctx.mergeProviders(tt.t, tt.parent.i(ctx, t), tt.provider.i(ctx, t), providers)
				if err != nil {
					return err
				}

				result := slice.Prealloc[string](len(provMap))
				for k, p := range provMap {
					assert.Equal(t, k, p.getPackage(), "pkg should match map key")
					result = append(result, strings.TrimPrefix(p.PulumiResourceName(), "pulumi:providers:"))
				}

				assert.ElementsMatch(t, tt.expected, result)
				return nil
			}, WithMocks("project", "stack", &testMonitor{}))
			require.NoError(t, err)
		})
	}
}

func TestRegisterResource_aliasesSpecs(t *testing.T) {
	t.Parallel()

	parentURN := CreateURN(
		String("parent"),
		String("test:resource:parentType"),
		String(""),
		String("project"),
		String("stack"),
	)

	tests := []struct {
		desc string
		give []Alias

		// Whether the monitor supports aliasSpecs.
		supportsAliasSpecs bool

		// Specifies what we expect on the RegisterResourceRequest.
		// Typically, if a server supports AliasSpecs,
		// we won't send AliasURNs.
		wantAliases   []*pulumirpc.Alias
		wantAliasURNs []string
	}{
		{
			desc: "no parent/before alias specs",
			give: []Alias{
				{Name: String("resA"), NoParent: Bool(true)},
				{Name: String("resB"), NoParent: Bool(true)},
			},
			wantAliasURNs: []string{
				"urn:pulumi:stack::project::test:resource:type::resA",
				"urn:pulumi:stack::project::test:resource:type::resB",
			},
		},
		{
			desc:               "no parent/with alias specs",
			supportsAliasSpecs: true,
			give: []Alias{
				{Name: String("resA"), NoParent: Bool(true)},
				{Name: String("resB"), NoParent: Bool(true)},
			},
			wantAliases: []*pulumirpc.Alias{
				{
					Alias: &pulumirpc.Alias_Spec_{
						Spec: &pulumirpc.Alias_Spec{
							Name:   "resA",
							Parent: &pulumirpc.Alias_Spec_NoParent{NoParent: true},
						},
					},
				},
				{
					Alias: &pulumirpc.Alias_Spec_{
						Spec: &pulumirpc.Alias_Spec{
							Name:   "resB",
							Parent: &pulumirpc.Alias_Spec_NoParent{NoParent: true},
						},
					},
				},
			},
		},
		{
			desc: "parent urn/no alias specs",
			give: []Alias{
				{Name: String("child"), ParentURN: parentURN},
			},
			wantAliasURNs: []string{
				"urn:pulumi:stack::project::test:resource:parentType$test:resource:type::child",
			},
		},
		{
			desc: "parent urn/alias specs",
			give: []Alias{
				{Name: String("child"), ParentURN: parentURN},
			},
			supportsAliasSpecs: true,
			wantAliases: []*pulumirpc.Alias{
				{
					Alias: &pulumirpc.Alias_Spec_{
						Spec: &pulumirpc.Alias_Spec{
							Name: "child",
							Parent: &pulumirpc.Alias_Spec_ParentUrn{
								ParentUrn: "urn:pulumi:stack::project::test:resource:parentType::parent",
							},
						},
					},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			t.Parallel()

			var (
				gotAliases   []*pulumirpc.Alias
				gotAliasURNS []string
			)
			monitor := &testMonitor{
				NewResourceF: func(args MockResourceArgs) (string, resource.PropertyMap, error) {
					gotAliases = append(gotAliases, args.RegisterRPC.Aliases...)
					gotAliasURNS = append(gotAliasURNS, args.RegisterRPC.AliasURNs...)
					return args.Name, resource.PropertyMap{}, nil
				},
			}

			opts := []RunOption{
				WithMocks("project", "stack", monitor),
			}

			// The mock resource monitor client does not support
			// alias specs.
			// So if that's needed, wrap the monitor to claim it
			// does.
			if !tt.supportsAliasSpecs {
				opts = append(opts, WrapResourceMonitorClient(
					func(rmc pulumirpc.ResourceMonitorClient) pulumirpc.ResourceMonitorClient {
						return resourceMonitorClientWithoutFeatures(rmc, "aliasSpecs")
					}))
			}

			err := RunErr(func(ctx *Context) error {
				var res testResource2
				err := ctx.RegisterResource(
					"test:resource:type",
					"resNew",
					&testResource2Inputs{Foo: String("oof")},
					&res,
					Aliases(tt.give),
				)
				require.NoError(t, err)
				return nil
			}, opts...)
			require.NoError(t, err)

			if tt.supportsAliasSpecs {
				assert.Equal(t, tt.wantAliases, gotAliases, "Aliases did not match")
			} else {
				assert.Equal(t, tt.wantAliasURNs, gotAliasURNS, "AliasURNs did not match")
			}
		})
	}
}

// resmonClientWithFeatures wraps a ResourceMonitorClient
// to report various additional features as supported.
type resmonClientWithFeatures struct {
	pulumirpc.ResourceMonitorClient

	notFeatures map[string]struct{}
}

// resourceMonitorClientWithoutFeatures builds a ResourceMonitorClient
// that reports the provided feature names as not supported
// even if they are supported by the client.
func resourceMonitorClientWithoutFeatures(
	cl pulumirpc.ResourceMonitorClient,
	features ...string,
) pulumirpc.ResourceMonitorClient {
	notFeatureSet := make(map[string]struct{}, len(features))
	for _, f := range features {
		notFeatureSet[f] = struct{}{}
	}
	return &resmonClientWithFeatures{
		ResourceMonitorClient: cl,
		notFeatures:           notFeatureSet,
	}
}

// GetDeploymentInfo returns Unimplemented so that feature detection falls back to
// SupportsFeature, where notFeatures is applied.
func (c *resmonClientWithFeatures) GetDeploymentInfo(
	ctx context.Context,
	req *emptypb.Empty,
	opts ...grpc.CallOption,
) (*pulumirpc.DeploymentInfo, error) {
	return nil, status.Error(codes.Unimplemented, "GetDeploymentInfo is not implemented")
}

func (c *resmonClientWithFeatures) SupportsFeature(
	ctx context.Context,
	req *pulumirpc.SupportsFeatureRequest,
	opts ...grpc.CallOption,
) (*pulumirpc.SupportsFeatureResponse, error) {
	if _, ok := c.notFeatures[req.GetId()]; ok {
		return &pulumirpc.SupportsFeatureResponse{
			HasSupport: false,
		}, nil
	}
	return c.ResourceMonitorClient.SupportsFeature(ctx, req, opts...)
}

func TestStackTraceModuleSourceFile(t *testing.T) {
	t.Parallel()
	const modulePath = "example.com/infra"
	root := t.TempDir()
	programDir := filepath.Join(root, "cmd", "deploy")
	require.NoError(t, os.MkdirAll(programDir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "go.mod"), []byte("module "+modulePath+"\n"), 0o600))

	module := findStackTraceModule(programDir, modulePath)
	assert.Equal(t, filepath.Join(programDir, "main.go"), module.sourceFile(modulePath+"/cmd/deploy/main.go"))
	for _, file := range []string{
		filepath.Join(programDir, "main.go"),
		"example.com/infra-extra/main.go",
		"example.com/infra@v1.2.3/main.go",
		"example.com/infra/../main.go",
	} {
		assert.Equal(t, file, module.sourceFile(file))
	}

	otherModule := findStackTraceModule(programDir, "example.com/other")
	assert.Equal(t, "example.com/other/main.go", otherModule.sourceFile("example.com/other/main.go"))
}

func TestGetStackTraceAndSourcePosition(t *testing.T) {
	t.Parallel()

	// Stack captured from a run of this test before applying skip
	//   runtime.Callers                                    always skipped
	//   (*Context).getStackTrace                           always skipped
	//   TestGetStackTraceAndSourcePosition.func1 (capture) skip=0 starts here
	//   TestGetStackTraceAndSourcePosition.func2 (middle)  skip=1 starts here
	//   TestGetStackTraceAndSourcePosition.func3 (outer)   skip=2 starts here
	//   TestGetStackTraceAndSourcePosition
	//   testing.tRunner
	//   runtime.goexit
	ctx := &Context{}
	var stackCaptureLine, positionCaptureLine, middleLine, outerLine int
	capture := func(skip int) (*pulumirpc.StackTrace, *pulumirpc.SourcePosition) {
		_, _, line, _ := runtime.Caller(0)
		stackCaptureLine, positionCaptureLine = line+2, line+3 // 2 and 3 lines below the call to runtime.Caller(0)
		stack := ctx.getStackTrace(skip)
		position := ctx.getSourcePosition(skip)
		return stack, position
	}
	middle := func(skip int) (*pulumirpc.StackTrace, *pulumirpc.SourcePosition) {
		_, _, line, _ := runtime.Caller(0)
		middleLine = line + 2
		return capture(skip)
	}
	outer := func(skip int) (*pulumirpc.StackTrace, *pulumirpc.SourcePosition) {
		_, _, line, _ := runtime.Caller(0)
		outerLine = line + 2
		return middle(skip)
	}

	noSkip, positionNoSkip := outer(0)
	require.GreaterOrEqual(t, len(noSkip.Frames), 3)
	assert.True(t, strings.HasSuffix(noSkip.Frames[0].GetPc().GetUri(), "/context_test.go"))
	assert.Equal(t, int32(stackCaptureLine), noSkip.Frames[0].GetPc().GetLine())
	assert.Equal(t, int32(middleLine), noSkip.Frames[1].GetPc().GetLine())
	assert.Equal(t, int32(outerLine), noSkip.Frames[2].GetPc().GetLine())
	require.NotNil(t, positionNoSkip)
	assert.Equal(t, noSkip.Frames[0].GetPc().GetUri(), positionNoSkip.Uri)
	assert.Equal(t, int32(positionCaptureLine), positionNoSkip.Line)

	skipOne, positionSkipOne := outer(1)
	require.NotEmpty(t, skipOne.Frames)
	assert.Equal(t, int32(middleLine), skipOne.Frames[0].GetPc().GetLine())
	assert.Equal(t, skipOne.Frames[0].GetPc(), positionSkipOne)

	skipTwo, positionSkipTwo := outer(2)
	require.NotEmpty(t, skipTwo.Frames)
	assert.Equal(t, int32(outerLine), skipTwo.Frames[0].GetPc().GetLine())
	assert.Equal(t, skipTwo.Frames[0].GetPc(), positionSkipTwo)

	assert.Empty(t, ctx.getStackTrace(1000).Frames)
	assert.Nil(t, ctx.getSourcePosition(1000))
}

func TestSourcePosition(t *testing.T) {
	t.Parallel()

	mocks := &testMonitor{
		NewResourceF: func(args MockResourceArgs) (string, resource.PropertyMap, error) {
			var sourcePosition *pulumirpc.SourcePosition
			var stackTrace *pulumirpc.StackTrace
			switch {
			case args.RegisterRPC != nil:
				sourcePosition, stackTrace = args.RegisterRPC.SourcePosition, args.RegisterRPC.StackTrace
			case args.ReadRPC != nil:
				sourcePosition, stackTrace = args.ReadRPC.SourcePosition, args.ReadRPC.StackTrace
			}

			require.NotNil(t, sourcePosition)
			assert.True(t, strings.HasPrefix(sourcePosition.Uri, "file:///"))
			assert.True(t, strings.HasSuffix(sourcePosition.Uri, "context_test.go"))

			require.NotNil(t, stackTrace)
			require.True(t, len(stackTrace.Frames) > 1)
			assert.Equal(t, pulumiSDKModule, stackTrace.Frames[0].Module)
			assert.Equal(t, "pulumi", stackTrace.Frames[0].Origin)
			assert.Contains(t, slice.Map(stackTrace.Frames, func(f *pulumirpc.StackFrame) *pulumirpc.SourcePosition {
				return f.Pc
			}), sourcePosition)

			t.Log(strings.Join(slice.Map(stackTrace.Frames, func(f *pulumirpc.StackFrame) string {
				return fmt.Sprintf("%v:%v", f.GetPc().GetUri(), f.GetPc().GetLine())
			}), "\n"))

			return "myID", resource.PropertyMap{"foo": resource.NewProperty("qux")}, nil
		},
	}

	err := RunErr(func(ctx *Context) error {
		reg := func() error {
			var res testResource2
			return ctx.RegisterResource("test:resource:type", "reg", &testResource2Inputs{}, &res)
		}

		read := func() error {
			var res testResource2
			return ctx.ReadResource("test:resource:type", "read", ID("myid"), &testResource2Inputs{}, &res)
		}

		err := reg()
		require.NoError(t, err)

		err = read()
		require.NoError(t, err)

		return nil
	}, WithMocks("project", "stack", mocks))
	require.NoError(t, err)
}

func TestWithValue(t *testing.T) {
	t.Parallel()

	key := "key"
	val := "val"
	testCtx := &Context{
		state: &contextState{},
		ctx:   t.Context(),
	}
	newCtx := testCtx.WithValue(key, val)

	assert.Equal(t, nil, testCtx.Value(key))
	assert.Equal(t, val, newCtx.Value(key))
	assert.Equal(t, newCtx.state, testCtx.state)
}

func TestExportMap(t *testing.T) {
	t.Parallel()

	var output map[string]Input
	err := RunErr(func(ctx *Context) error {
		ctx.Export("first", String("hello"))
		ctx.Export("second", String("world"))

		output = ctx.GetCurrentExportMap()
		return nil
	}, WithMocks("project", "stack", &testMonitor{}))
	require.NoError(t, err)

	expected := map[string]Input{
		"first":  String("hello"),
		"second": String("world"),
	}
	assert.Equal(t, expected, output)
}

func TestInvokeOutput(t *testing.T) {
	t.Parallel()

	mocks := &testMonitor{
		CallF: func(args MockCallArgs) (resource.PropertyMap, error) {
			if args.Token == "test:invoke:fail" {
				return nil, errors.New("invoke error")
			}
			return resource.PropertyMap{"result": resource.NewProperty("success!")}, nil
		},
	}

	type invokeArgs struct {
		Arg string
	}

	err := RunErr(func(ctx *Context) error {
		outType := AnyOutput{}
		output := ctx.InvokeOutput("test:invoke:success", &invokeArgs{"will succeed"}, outType, InvokeOutputOptions{})
		ctx.Export("output", output)
		return nil
	}, WithMocks("project", "stack", mocks))
	require.NoError(t, err)

	err = RunErr(func(ctx *Context) error {
		outType := AnyOutput{}
		output := ctx.InvokeOutput("test:invoke:fail", &invokeArgs{"will fail"}, outType, InvokeOutputOptions{})
		ctx.Export("output", output)
		return nil
	}, WithMocks("project", "stack", mocks))
	require.ErrorContains(t, err, "invoke error")
}

type callOutput struct {
	//nolint
	outputResult string
	*OutputState
}

func (c callOutput) ElementType() reflect.Type {
	return reflect.TypeFor[callOutputType]()
}

type callInput struct {
	inputArg string
}

func (c callInput) ElementType() reflect.Type {
	return reflect.TypeFor[callInputType]()
}

type callInputType struct {
	//nolint
	inputArg string
}

type callOutputType struct {
	//nolint
	outputResult string
}

func TestCall(t *testing.T) {
	t.Parallel()

	mocks := &testMonitor{
		MethodCallF: func(args MockCallArgs) (resource.PropertyMap, error) {
			if args.Token == "test:invoke:fail" {
				return nil, errors.New("invoke error")
			}
			return resource.PropertyMap{"result": resource.NewProperty("success!")}, nil
		},
	}

	self := newResource(t, URN("test::urn"), ID("testId"))

	err := RunErr(func(ctx *Context) error {
		outType := callOutput{}

		output, err := ctx.Call(
			"test:invoke:success", &callInput{"will succeed"}, outType, self,
		)
		if err != nil {
			return err
		}
		ctx.Export("output", output)
		return nil
	}, WithMocks("project", "stack", mocks))
	require.NoError(t, err)

	err = RunErr(func(ctx *Context) error {
		outType := AnyOutput{}
		output, err := ctx.Call(
			"test:invoke:fail", &callInput{"will fail"}, outType, self,
		)
		if err != nil {
			return err
		}
		ctx.Export("output", output)
		return nil
	}, WithMocks("project", "stack", mocks))
	require.ErrorContains(t, err, "invoke error")
}

func TestCallSingle(t *testing.T) {
	t.Parallel()

	mocks := &testMonitor{
		MethodCallF: func(args MockCallArgs) (resource.PropertyMap, error) {
			if args.Token == "test:invoke:fail" {
				return nil, errors.New("invoke error")
			}
			return resource.PropertyMap{"result": resource.NewProperty("success!")}, nil
		},
	}

	self := newResource(t, URN("test::urn"), ID("testId"))

	err := RunErr(func(ctx *Context) error {
		output, err := ctx.CallPackageSingle(
			"test:invoke:success", &callInput{"will succeed"}, StringOutput{}, self, "",
		)
		if err != nil {
			return err
		}
		ctx.Export("output", output)
		return nil
	}, WithMocks("project", "stack", mocks))
	require.NoError(t, err)

	err = RunErr(func(ctx *Context) error {
		output, err := ctx.CallPackageSingle(
			"test:invoke:fail", &callInput{"will fail"}, StringOutput{}, self, "",
		)
		if err != nil {
			return err
		}
		ctx.Export("output", output)
		return nil
	}, WithMocks("project", "stack", mocks))
	require.ErrorContains(t, err, "invoke error")
}

func TestCallSingleFailsIfMultiField(t *testing.T) {
	t.Parallel()

	mocks := &testMonitor{
		MethodCallF: func(args MockCallArgs) (resource.PropertyMap, error) {
			if args.Token == "test:invoke:fail" {
				return nil, errors.New("invoke error")
			}
			return resource.PropertyMap{
				"result":    resource.NewProperty("success!"),
				"resultTwo": resource.NewProperty("but failure"),
			}, nil
		},
	}

	self := newResource(t, URN("test::urn"), ID("testId"))

	err := RunErr(func(ctx *Context) error {
		output, err := ctx.CallPackageSingle(
			"test:invoke:successButFails", &callInput{"will fail"}, StringOutput{}, self, "",
		)
		if err != nil {
			return err
		}
		ctx.Export("output", output)
		return nil
	}, WithMocks("project", "stack", mocks))
	require.ErrorContains(t, err, "result must have exactly one element")
}

func TestInvokePlainWithOutputArgument(t *testing.T) {
	// Unlike Node.js and Python, Go sensibly does not permit passing in outputs
	// as an argument to a plain invoke. This test verifies that we return an
	// error in this case.

	t.Parallel()

	mocks := &testMonitor{
		CallF: func(args MockCallArgs) (resource.PropertyMap, error) {
			return resource.PropertyMap{"result": resource.NewProperty("success!")}, nil
		},
	}

	type result struct {
		Result string
	}

	type InvokeOutputArgs struct {
		Arg StringInput `pulumi:"arg"`
	}

	args := InvokeOutputArgs{
		Arg: String("hello").ToStringOutput(),
	}

	err := RunErr(func(ctx *Context) error {
		res := result{}
		return ctx.Invoke("test:invoke:success", args, &res)
	}, WithMocks("project", "stack", mocks))
	require.ErrorContains(t, err, "cannot marshal Output value of type pulumi.StringOutput")
}

// This test ensures that ctx.RegisterResourceOutputs is a no-op on subsequent
// calls. This is important because user programs may call this method multiple
// times, and we don't want to error out if they do.
func TestRegisterResourceOutputs(t *testing.T) {
	t.Parallel()

	// Keep track of the number of times [monitor.RegisterResourceOutputs] is called.
	var count atomic.Int32

	mocks := &testMonitor{
		RegisterResourceOutputsF: func() (*emptypb.Empty, error) {
			resp := &emptypb.Empty{}
			if c := count.Load(); c > 2 {
				// Note: the first call registers the stack outputs for urn:
				//  - urn:pulumi:stack::project::pulumi:pulumi:Stack::project-stack
				// The second call registers the resource outputs for the component resource:
				//  - urn:pulumi:stack::project::test:go:NewLoggingTestResource::res
				return resp, fmt.Errorf("RegisterResourceOutputs called %d times; expected only 2 calls", c)
			}

			count.Add(1)
			return resp, nil
		},
	}

	var _ mockResourceMonitorWithRegisterResourceOutput = mocks // Surface compile-time error if the interface changes.

	err := RunErr(func(ctx *Context) error {
		resource, err := NewLoggingTestResource(t, ctx, "res", String("A"))
		require.NoError(t, err)

		// Attempt to register outputs again, it should be a no-op.
		err = ctx.RegisterResourceOutputs(resource, Map(map[string]Input{
			"testOutput": resource.TestOutput,
		}))
		require.NoError(t, err)

		// Attempt to register outputs again, it should be a no-op.
		err = ctx.RegisterResourceOutputs(resource, Map(map[string]Input{
			"testOutput": resource.TestOutput,
		}))
		require.NoError(t, err)
		return nil
	}, WithMocks("project", "stack", mocks))
	require.NoError(t, err)
	require.Equal(t, int32(2), count.Load(), "RegisterResourceOutputs should be called exactly twice")
}

// This test checks that transforms and hooks are no-ops under the mock monitor, rather than errors/panics.
func TestHooksAndTransformsNoop(t *testing.T) {
	t.Parallel()

	mocks := &testMonitor{}

	err := RunErr(func(ctx *Context) error {
		err := ctx.RegisterResourceTransform(func(_ context.Context, args *ResourceTransformArgs) *ResourceTransformResult {
			return &ResourceTransformResult{Props: args.Props, Opts: args.Opts}
		})
		require.NoError(t, err)

		hook, err := ctx.RegisterResourceHook("test-hook", func(args *ResourceHookArgs) error {
			return nil
		}, nil)
		require.NoError(t, err)

		transform := func(_ context.Context, args *ResourceTransformArgs) *ResourceTransformResult {
			return &ResourceTransformResult{Props: args.Props, Opts: args.Opts}
		}

		_, err = NewLoggingTestResource(t, ctx, "res", String("A"),
			Transforms([]ResourceTransform{transform}),
			ResourceHooks(&ResourceHookBinding{
				BeforeCreate: []*ResourceHook{hook},
				AfterCreate:  []*ResourceHook{hook},
			}),
		)
		require.NoError(t, err)
		return nil
	}, WithMocks("project", "stack", mocks))
	require.NoError(t, err)
}

type transformsTestMonitor struct {
	testMonitor
	transforms       []ResourceTransform
	invokeTransforms []InvokeTransform
}

func (m *transformsTestMonitor) RegisterTransform(t ResourceTransform) {
	m.transforms = append(m.transforms, t)
}

func (m *transformsTestMonitor) RegisterInvokeTransform(t InvokeTransform) {
	m.invokeTransforms = append(m.invokeTransforms, t)
}

func TestMockTransformsNotRun(t *testing.T) {
	t.Parallel()

	var inputs resource.PropertyMap
	var resourceTransforms []ResourceTransform
	mocks := &testMonitor{
		NewResourceF: func(args MockResourceArgs) (string, resource.PropertyMap, error) {
			if args.Name == "res" {
				inputs = args.Inputs
				resourceTransforms = args.Transforms
			}
			return args.Name + "_id", args.Inputs, nil
		},
	}

	err := RunErr(func(ctx *Context) error {
		transform := func(_ context.Context, args *ResourceTransformArgs) *ResourceTransformResult {
			props := args.Props
			props["foo"] = String("transformed")
			return &ResourceTransformResult{Props: props, Opts: args.Opts}
		}
		err := ctx.RegisterResourceTransform(transform)
		require.NoError(t, err)

		var res testResource2
		return ctx.RegisterResource("test:resource:type", "res", &testResource2Inputs{Foo: String("orig")}, &res,
			Transforms([]ResourceTransform{transform}))
	}, WithMocks("project", "stack", mocks))
	require.NoError(t, err)

	require.Equal(t, resource.NewProperty("orig"), inputs["foo"])

	require.Len(t, resourceTransforms, 1)
	result := resourceTransforms[0](t.Context(), &ResourceTransformArgs{
		Custom: true,
		Type:   "test:resource:type",
		Name:   "res",
		Props:  Map{"foo": String("orig")},
		Opts:   ResourceOptions{},
	})
	require.NotNil(t, result)
	require.Equal(t, Map{"foo": String("transformed")}, result.Props)
}

func TestMockTransformsExposed(t *testing.T) {
	t.Parallel()

	mock := &transformsTestMonitor{}
	var gotProps Map
	mock.NewResourceF = func(args MockResourceArgs) (string, resource.PropertyMap, error) {
		if args.Name != "res" {
			return args.Name + "_id", args.Inputs, nil
		}
		props := Map{"foo": String(args.Inputs["foo"].StringValue())}
		for _, transform := range append(append([]ResourceTransform{}, args.Transforms...), mock.transforms...) {
			result := transform(t.Context(), &ResourceTransformArgs{
				Custom: args.Custom,
				Type:   args.TypeToken,
				Name:   args.Name,
				Props:  props,
				Opts:   ResourceOptions{},
			})
			if result != nil {
				props = result.Props
			}
		}
		gotProps = props
		return args.Name + "_id", args.Inputs, nil
	}

	err := RunErr(func(ctx *Context) error {
		err := ctx.RegisterResourceTransform(
			func(_ context.Context, args *ResourceTransformArgs) *ResourceTransformResult {
				props := args.Props
				props["stack"] = String("yes")
				return &ResourceTransformResult{Props: props, Opts: args.Opts}
			})
		require.NoError(t, err)

		ownTransform := func(_ context.Context, args *ResourceTransformArgs) *ResourceTransformResult {
			props := args.Props
			props["own"] = String("yes")
			return &ResourceTransformResult{Props: props, Opts: args.Opts}
		}

		var res testResource2
		return ctx.RegisterResource("test:resource:type", "res", &testResource2Inputs{Foo: String("orig")}, &res,
			Transforms([]ResourceTransform{ownTransform}))
	}, WithMocks("project", "stack", mock))
	require.NoError(t, err)

	require.Equal(t, Map{
		"foo":   String("orig"),
		"own":   String("yes"),
		"stack": String("yes"),
	}, gotProps)
}

// TODO[pulumi/pulumi#25934]: Replace this test with a conformance test when PCL supports transforms.
func TestTransformKeepsOutputValueDependencies(t *testing.T) {
	t.Parallel()

	dep := resource.URN("urn:pulumi:stack::project::test:index:Resource::dep")
	props := resource.PropertyMap{
		"unknown": resource.NewProperty(resource.Output{Dependencies: []resource.URN{dep}}),
		"known": resource.NewProperty(resource.Output{
			Element:      resource.NewProperty("value"),
			Known:        true,
			Dependencies: []resource.URN{dep},
		}),
	}
	marshalOptions := plugin.MarshalOptions{
		KeepUnknowns:     true,
		KeepSecrets:      true,
		KeepResources:    true,
		KeepOutputValues: true,
	}
	rpcProps, err := plugin.MarshalProperties(props, marshalOptions)
	require.NoError(t, err)
	request, err := proto.Marshal(&pulumirpc.TransformRequest{
		Type:       "test:index:Component",
		Name:       "component",
		Properties: rpcProps,
		Options:    &pulumirpc.TransformResourceOptions{},
	})
	require.NoError(t, err)

	err = RunErr(func(ctx *Context) error {
		ctx.state.supportsTransforms = true
		ctx.state.keepOutputValues = true
		callback, err := ctx.registerTransform(
			func(_ context.Context, args *ResourceTransformArgs) *ResourceTransformResult {
				return &ResourceTransformResult{Props: args.Props, Opts: args.Opts}
			})
		require.NoError(t, err)

		response, err := ctx.state.callbacks.functions[callback.Token](t.Context(), request)
		require.NoError(t, err)

		actual, err := plugin.UnmarshalProperties(
			response.(*pulumirpc.TransformResponse).Properties, marshalOptions)
		require.NoError(t, err)
		assert.Equal(t, props, actual)
		return nil
	}, WithMocks("project", "stack", &testMonitor{}))
	require.NoError(t, err)
}

// identityTransformOptions sends options through a transform that returns its arguments
// unchanged, and returns the options of the response.
func identityTransformOptions(
	t *testing.T, options *pulumirpc.TransformResourceOptions,
) *pulumirpc.TransformResourceOptions {
	request, err := proto.Marshal(&pulumirpc.TransformRequest{
		Type:    "test:index:Resource",
		Name:    "resource",
		Custom:  true,
		Options: options,
	})
	require.NoError(t, err)

	var actual *pulumirpc.TransformResourceOptions
	err = RunErr(func(ctx *Context) error {
		ctx.state.supportsTransforms = true
		callback, err := ctx.registerTransform(
			func(_ context.Context, args *ResourceTransformArgs) *ResourceTransformResult {
				return &ResourceTransformResult{Props: args.Props, Opts: args.Opts}
			})
		require.NoError(t, err)

		response, err := ctx.state.callbacks.functions[callback.Token](t.Context(), request)
		require.NoError(t, err)
		actual = response.(*pulumirpc.TransformResponse).Options
		return nil
	}, WithMocks("project", "stack", &testMonitor{}))
	require.NoError(t, err)
	return actual
}

// TODO[pulumi/pulumi#25934]: Replace this test with a conformance test when PCL supports transforms.
func TestTransformKeepsHideDiffs(t *testing.T) {
	t.Parallel()

	actual := identityTransformOptions(t, &pulumirpc.TransformResourceOptions{
		HideDiff: []string{"foo"},
	})
	assert.Equal(t, &pulumirpc.TransformResourceOptions{
		Protect:        new(false),
		RetainOnDelete: new(false),
		HideDiff:       []string{"foo"},
	}, actual)
}

// TODO[pulumi/pulumi#25934]: Replace this test with a conformance test when PCL supports transforms.
func TestTransformKeepsDeletedWith(t *testing.T) {
	t.Parallel()

	actual := identityTransformOptions(t, &pulumirpc.TransformResourceOptions{
		DeletedWith: "urn:pulumi:stack::project::test:index:Resource::other",
	})
	assert.Equal(t, &pulumirpc.TransformResourceOptions{
		Protect:        new(false),
		RetainOnDelete: new(false),
		DeletedWith:    "urn:pulumi:stack::project::test:index:Resource::other",
	}, actual)
}

// TODO[pulumi/pulumi#25934]: Replace this test with a conformance test when PCL supports transforms.
func TestTransformKeepsReplaceWith(t *testing.T) {
	t.Parallel()

	actual := identityTransformOptions(t, &pulumirpc.TransformResourceOptions{
		ReplaceWith: []string{
			"urn:pulumi:stack::project::test:index:Resource::a",
			"urn:pulumi:stack::project::test:index:Resource::b",
		},
	})
	assert.Equal(t, &pulumirpc.TransformResourceOptions{
		Protect:        new(false),
		RetainOnDelete: new(false),
		ReplaceWith: []string{
			"urn:pulumi:stack::project::test:index:Resource::a",
			"urn:pulumi:stack::project::test:index:Resource::b",
		},
	}, actual)
}

// TODO[pulumi/pulumi#25934]: Replace this test with a conformance test when PCL supports transforms.
func TestTransformKeepsReplacementTrigger(t *testing.T) {
	t.Parallel()

	actual := identityTransformOptions(t, &pulumirpc.TransformResourceOptions{
		ReplacementTrigger: structpb.NewStringValue("trigger"),
	})
	assert.Equal(t, &pulumirpc.TransformResourceOptions{
		Protect:            new(false),
		RetainOnDelete:     new(false),
		ReplacementTrigger: structpb.NewStringValue("trigger"),
	}, actual)
}

func TestMockInvokeTransformExposed(t *testing.T) {
	t.Parallel()

	mock := &transformsTestMonitor{}
	var gotArgs Map
	mock.CallF = func(args MockCallArgs) (resource.PropertyMap, error) {
		callArgs := Map{"bang": String(args.Args["bang"].StringValue())}
		for _, transform := range mock.invokeTransforms {
			result := transform(t.Context(), &InvokeTransformArgs{
				Token: args.Token,
				Args:  callArgs,
				Opts:  InvokeOptions{},
			})
			if result != nil {
				callArgs = result.Args
			}
		}
		gotArgs = callArgs
		return resource.PropertyMap{"foo": resource.NewProperty("result")}, nil
	}

	err := RunErr(func(ctx *Context) error {
		err := ctx.RegisterInvokeTransform(
			func(_ context.Context, args *InvokeTransformArgs) *InvokeTransformResult {
				newArgs := args.Args
				newArgs["extra"] = String("added")
				return &InvokeTransformResult{Args: newArgs, Opts: args.Opts}
			})
		require.NoError(t, err)

		var result invokeResult
		return ctx.Invoke("test:index:MyFunction", invokeArgs{Bang: "3", Bar: "4"}, &result)
	}, WithMocks("project", "stack", mock))
	require.NoError(t, err)

	require.Equal(t, Map{"bang": String("3"), "extra": String("added")}, gotArgs)
}

// packageRefMonitor is a mock monitor that tracks RegisterPackage calls and
// returns configurable refs. It embeds mockMonitor for the full interface.
type packageRefMonitor struct {
	mockMonitor
	calls atomic.Int32
	ref   string
	err   error
}

func (m *packageRefMonitor) RegisterPackage(_ context.Context, _ *pulumirpc.RegisterPackageRequest,
	_ ...grpc.CallOption,
) (*pulumirpc.RegisterPackageResponse, error) {
	m.calls.Add(1)
	if m.err != nil {
		return nil, m.err
	}
	return &pulumirpc.RegisterPackageResponse{Ref: m.ref}, nil
}

// newTestContextWithMonitor creates a minimal Context for testing with
// the given monitor and supportsParameterization enabled.
func newTestContextWithMonitor(t *testing.T, monitor pulumirpc.ResourceMonitorClient) *Context {
	return &Context{
		ctx: t.Context(),
		state: &contextState{
			monitor:                  monitor,
			supportsParameterization: true,
		},
	}
}

func dummyRegisterReq() (*pulumirpc.RegisterPackageRequest, error) {
	return &pulumirpc.RegisterPackageRequest{
		Name:    "test-provider",
		Version: "1.0.0",
		Parameterization: &pulumirpc.Parameterization{
			Name:    "test-package",
			Version: "2.0.0",
			Value:   []byte("param"),
		},
	}, nil
}

func TestGetOrRegisterPackageRef(t *testing.T) {
	t.Parallel()

	t.Run("returns registered ref", func(t *testing.T) {
		t.Parallel()
		mon := &packageRefMonitor{ref: "uuid-1"}
		ctx := newTestContextWithMonitor(t, mon)

		ref, err := ctx.GetOrRegisterPackageRef("pkg:1.0", dummyRegisterReq)

		require.NoError(t, err)
		assert.Equal(t, "uuid-1", ref)
		assert.Equal(t, int32(1), mon.calls.Load())
	})

	t.Run("caches ref for same key", func(t *testing.T) {
		t.Parallel()
		mon := &packageRefMonitor{ref: "uuid-1"}
		ctx := newTestContextWithMonitor(t, mon)

		ref1, err := ctx.GetOrRegisterPackageRef("pkg:1.0", dummyRegisterReq)
		require.NoError(t, err)
		ref2, err := ctx.GetOrRegisterPackageRef("pkg:1.0", dummyRegisterReq)
		require.NoError(t, err)

		assert.Equal(t, ref1, ref2)
		assert.Equal(t, int32(1), mon.calls.Load(), "RegisterPackage should be called exactly once")
	})

	t.Run("different keys register separately", func(t *testing.T) {
		t.Parallel()
		mon := &packageRefMonitor{ref: "uuid-1"}
		ctx := newTestContextWithMonitor(t, mon)

		_, err := ctx.GetOrRegisterPackageRef("pkg-a:1.0", dummyRegisterReq)
		require.NoError(t, err)
		_, err = ctx.GetOrRegisterPackageRef("pkg-b:2.0", dummyRegisterReq)
		require.NoError(t, err)

		assert.Equal(t, int32(2), mon.calls.Load(), "each key should trigger its own RegisterPackage")
	})

	t.Run("error is cached", func(t *testing.T) {
		t.Parallel()
		expectedErr := errors.New("registration failed")
		mon := &packageRefMonitor{err: expectedErr}
		ctx := newTestContextWithMonitor(t, mon)

		_, err1 := ctx.GetOrRegisterPackageRef("pkg:1.0", dummyRegisterReq)
		_, err2 := ctx.GetOrRegisterPackageRef("pkg:1.0", dummyRegisterReq)

		assert.ErrorIs(t, err1, expectedErr)
		assert.ErrorIs(t, err2, expectedErr)
		assert.Equal(t, int32(1), mon.calls.Load(), "should only attempt registration once")
	})

	t.Run("separate contexts get independent refs", func(t *testing.T) {
		t.Parallel()
		monA := &packageRefMonitor{ref: "uuid-A"}
		monB := &packageRefMonitor{ref: "uuid-B"}
		ctxA := newTestContextWithMonitor(t, monA)
		ctxB := newTestContextWithMonitor(t, monB)

		refA, err := ctxA.GetOrRegisterPackageRef("pkg:1.0", dummyRegisterReq)
		require.NoError(t, err)
		refB, err := ctxB.GetOrRegisterPackageRef("pkg:1.0", dummyRegisterReq)
		require.NoError(t, err)

		assert.Equal(t, "uuid-A", refA)
		assert.Equal(t, "uuid-B", refB)
		assert.Equal(t, int32(1), monA.calls.Load())
		assert.Equal(t, int32(1), monB.calls.Load())
	})

	t.Run("concurrent goroutines same key single registration", func(t *testing.T) {
		t.Parallel()
		mon := &packageRefMonitor{ref: "uuid-concurrent"}
		ctx := newTestContextWithMonitor(t, mon)

		const goroutines = 50
		var wg sync.WaitGroup
		wg.Add(goroutines)
		refs := make([]string, goroutines)
		errs := make([]error, goroutines)

		for i := range goroutines {
			go func(idx int) {
				defer wg.Done()
				refs[idx], errs[idx] = ctx.GetOrRegisterPackageRef("pkg:1.0", dummyRegisterReq)
			}(i)
		}
		wg.Wait()

		for i := range goroutines {
			require.NoError(t, errs[i])
			assert.Equal(t, "uuid-concurrent", refs[i])
		}
		assert.Equal(t, int32(1), mon.calls.Load(), "concurrent calls should result in single registration")
	})
}

func TestExistsResource(t *testing.T) {
	t.Parallel()

	err := RunErr(func(ctx *Context) error {
		var res testResource
		require.NoError(t, ctx.RegisterResource("pkg:index:Resource", "existing", nil, &res))
		_, _, _, _, err := await(res.ID())
		require.NoError(t, err)

		exists, known, _, _, err := await(ctx.ExistsResource("pkg:index:Resource", String("existing"), nil, ""))
		require.NoError(t, err)
		assert.True(t, known)
		assert.Equal(t, true, exists)

		exists, known, _, _, err = await(ctx.ExistsResource("pkg:index:Resource", String("missing"), nil, ""))
		require.NoError(t, err)
		assert.True(t, known)
		assert.Equal(t, false, exists)
		return nil
	}, WithMocks("project", "stack", &testMonitor{}))
	require.NoError(t, err)
}

type invokeSourceMonitor struct {
	pulumirpc.ResourceMonitorClient
	requests chan *pulumirpc.ResourceInvokeRequest
}

func (m *invokeSourceMonitor) Invoke(_ context.Context, req *pulumirpc.ResourceInvokeRequest,
	_ ...grpc.CallOption,
) (*pulumirpc.ResourceInvokeResponse, error) {
	m.requests <- req
	return &pulumirpc.ResourceInvokeResponse{}, nil
}

func TestInvokeSourceContext(t *testing.T) {
	t.Parallel()
	variants := map[string]func(*Context) error{
		"Invoke": func(ctx *Context) error {
			var result map[string]any
			return ctx.Invoke("test:index:lookup", nil, &result)
		},
		"InvokePackage": func(ctx *Context) error {
			var result map[string]any
			return ctx.InvokePackage("test:index:lookup", nil, &result, "")
		},
		"InvokePackageRaw": func(ctx *Context) error {
			var result map[string]any
			_, err := ctx.InvokePackageRaw("test:index:lookup", nil, &result, "")
			return err
		},
		"InvokeOutput": func(ctx *Context) error {
			output := ctx.InvokeOutput("test:index:lookup", nil, AnyOutput{}, InvokeOutputOptions{})
			_, _, _, _, err := await(output)
			return err
		},
	}
	for name, invoke := range variants {
		for _, handle := range []string{"", "caller-stack"} {
			t.Run(name+"/"+handle, func(t *testing.T) {
				t.Parallel()
				requests := make(chan *pulumirpc.ResourceInvokeRequest, 1)
				var sourceLine int
				err := RunErr(func(ctx *Context) error {
					_, _, _, _, err := await(ctx.state.stack.URN())
					require.NoError(t, err)
					ctx.state.monitor = &invokeSourceMonitor{ctx.state.monitor, requests}
					ctx.state.parentStackTraceHandle = handle
					_, _, line, _ := runtime.Caller(0)
					sourceLine = line + 2 // The invoke call below is two lines below runtime.Caller
					return invoke(ctx)
				}, WithMocks("project", "stack", &testMonitor{}))
				require.NoError(t, err)
				require.Len(t, requests, 1)
				req := <-requests
				require.NotNil(t, req.SourcePosition)
				assert.True(t, strings.HasSuffix(req.SourcePosition.Uri, "/context_test.go"), req.SourcePosition.Uri)
				assert.Equal(t, int32(sourceLine), req.SourcePosition.Line)
				require.NotEmpty(t, req.GetStackTrace().GetFrames())
				assert.True(t, strings.HasSuffix(req.StackTrace.Frames[0].GetPc().GetUri(), "/context.go"))
				assert.Equal(t, "pulumi", req.StackTrace.Frames[0].Origin)
				assert.Contains(t, slice.Map(req.StackTrace.Frames, func(f *pulumirpc.StackFrame) *pulumirpc.SourcePosition {
					return f.Pc
				}), req.SourcePosition)
				assert.Equal(t, handle, req.ParentStackTraceHandle)
			})
		}
	}
}

type deploymentInfoMonitor struct {
	pulumirpc.UnimplementedResourceMonitorServer
}

func (deploymentInfoMonitor) GetDeploymentInfo(context.Context, *emptypb.Empty) (*pulumirpc.DeploymentInfo, error) {
	return &pulumirpc.DeploymentInfo{}, nil
}

func TestNewContextSendsRunToken(t *testing.T) {
	cancel := make(chan bool)
	handle, err := rpcutil.ServeWithOptions(rpcutil.ServeOptions{
		Cancel: cancel,
		Init: func(srv *grpc.Server) error {
			pulumirpc.RegisterResourceMonitorServer(srv, deploymentInfoMonitor{})
			pulumirpc.RegisterEngineServer(srv, pulumirpc.UnimplementedEngineServer{})
			return nil
		},
		Options: rpcutil.AuthServerInterceptors("run-token", rpcutil.AuthModeRequire),
	})
	require.NoError(t, err)
	t.Cleanup(func() { close(cancel); <-handle.Done })
	addr := fmt.Sprintf("127.0.0.1:%d", handle.Port)
	info := RunInfo{Project: "proj", Stack: "stack", MonitorAddr: addr, EngineAddr: addr}

	t.Setenv("PULUMI_RPC_TOKEN", "")
	_, err = NewContext(t.Context(), info)
	require.ErrorContains(t, err, "missing run token")

	t.Setenv("PULUMI_RPC_TOKEN", "run-token")
	ctx, err := NewContext(t.Context(), info)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ctx.Close()) })
	_, err = ctx.state.engine.GetRootResource(t.Context(), &pulumirpc.GetRootResourceRequest{})
	require.Equal(t, codes.Unimplemented, status.Code(err))
}
