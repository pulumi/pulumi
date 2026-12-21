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

package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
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

	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"

	mapset "github.com/deckarep/golang-set/v2"
	opentracing "github.com/opentracing/opentracing-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/emptypb"

	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/deploytest"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/providers"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/promise"
	sdkproviders "github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/slice"
	"github.com/pulumi/pulumi/sdk/v3/go/common/testing/diagtest"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/pulumi/pulumi/sdk/v3/go/propertyrpc"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

type testRegEvent struct {
	goal         *pkgresource.Goal
	result       *RegisterResult
	extension    *apitype.Extension
	extensionRef apitype.ExtensionRef
}

var _ RegisterResourceEvent = (*testRegEvent)(nil)

func (g *testRegEvent) event() {}

func (g *testRegEvent) Goal() *pkgresource.Goal {
	return g.goal
}

func (g *testRegEvent) Done(result *RegisterResult) {
	contract.Assertf(g.result == nil, "Attempt to invoke testRegEvent.Done more than once")
	g.result = result
}

func (g *testRegEvent) Extension() *apitype.Extension             { return g.extension }
func (g *testRegEvent) ExtensionRef() apitype.ExtensionRef        { return g.extensionRef }
func (g *testRegEvent) StateMigrations() []StateMigrationFunction { return nil }

func fixedProgram(steps []RegisterResourceEvent) deploytest.ProgramFunc {
	return func(_ plugin.RunInfo, resmon *deploytest.ResourceMonitor) error {
		for _, s := range steps {
			g := s.Goal()
			resp, err := resmon.RegisterResource(g.Type, g.Name, g.Custom, deploytest.ResourceOptions{
				Parent:       g.Parent,
				Protect:      g.Protect,
				Dependencies: g.Dependencies,
				Provider:     g.Provider,
				Inputs:       g.Properties,
				PropertyDeps: g.PropertyDependencies,
			})
			if err != nil {
				return err
			}
			var protect bool
			if g.Protect != nil {
				protect = *g.Protect
			}
			s.Done(&RegisterResult{
				State: pkgresource.NewState{
					Type:                    g.Type,
					URN:                     resp.URN,
					Custom:                  g.Custom,
					Delete:                  false,
					ID:                      resp.ID,
					Inputs:                  resource.ToResourcePropertyMap(g.Properties),
					Outputs:                 resource.ToResourcePropertyMap(resp.Outputs),
					Parent:                  g.Parent,
					Protect:                 protect,
					Taint:                   false,
					External:                false,
					Dependencies:            g.Dependencies,
					InitErrors:              nil,
					Provider:                g.Provider,
					PropertyDependencies:    g.PropertyDependencies,
					PendingReplacement:      false,
					AdditionalSecretOutputs: nil,
					Aliases:                 nil,
					CustomTimeouts:          nil,
					ImportID:                "",
					RetainOnDelete:          false,
					DeletedWith:             "",
					ReplaceWith:             nil,
					Created:                 nil,
					Modified:                nil,
					SourcePosition:          "",
					StackTrace:              nil,
					IgnoreChanges:           nil,
					HideDiff:                nil,
					ReplaceOnChanges:        nil,
					ReplacementTrigger:      property.Value{},
					RefreshBeforeUpdate:     false,
					ViewOf:                  "",
					ResourceHooks:           nil,
					SnippetID:               "",
				}.Make(),
			})
		}
		return nil
	}
}

func newTestPluginContext(t testing.TB, program deploytest.ProgramFunc) (*plugin.Context, error) {
	sink := diagtest.LogSink(t)
	statusSink := diagtest.LogSink(t)
	lang := deploytest.NewLanguageRuntime(program)
	host := deploytest.NewPluginHost(sink, statusSink, lang)
	return plugin.NewContext(t.Context(), sink, statusSink, host, nil, "", nil, false,
		nil, nil)
}

type testProviderSource struct {
	providers map[sdkproviders.Reference]plugin.Provider
	m         sync.RWMutex
	// If nil, do not return a default provider. Otherwise, return this default provider
	defaultProvider plugin.Provider
}

func (s *testProviderSource) registerProvider(ref sdkproviders.Reference, provider plugin.Provider) {
	s.m.Lock()
	defer s.m.Unlock()

	s.providers[ref] = provider
}

func (s *testProviderSource) GetProvider(ref sdkproviders.Reference) (plugin.Provider, bool) {
	s.m.RLock()
	defer s.m.RUnlock()

	provider, ok := s.providers[ref]
	if !ok && s.defaultProvider != nil && sdkproviders.IsDefaultProvider(ref.URN()) {
		return s.defaultProvider, true
	}
	return provider, ok
}

func (s *testProviderSource) ParameterizeExtension(
	context.Context, sdkproviders.Reference, apitype.ExtensionRef, apitype.Extension,
) error {
	return errors.New("testProviderSource does not support extensions")
}

func newProviderEvent(pkg, name string, inputs property.Map, parent resource.URN) RegisterResourceEvent {
	goal := &pkgresource.Goal{
		Type:       sdkproviders.MakeProviderType(tokens.Package(pkg)),
		ID:         "id",
		Name:       name,
		Custom:     true,
		Properties: inputs,
		Parent:     parent,
	}
	return &testRegEvent{goal: goal}
}

func disableDefaultProviders(runInfo *EvalRunInfo, pkgs ...string) {
	if runInfo.Target.Config == nil {
		runInfo.Target.Config = config.Map{}
	}
	c := runInfo.Target.Config
	key := config.MustMakeKey("pulumi", "disable-default-providers")
	if _, ok, err := c.Get(key, false); err != nil {
		panic(err)
	} else if ok {
		panic("disableDefaultProviders cannot be called twice")
	}
	b, err := json.Marshal(pkgs)
	if err != nil {
		panic(err)
	}
	err = c.Set(key, config.NewValue(string(b)), false)
	if err != nil {
		panic(err)
	}
}

func TestRegisterNoDefaultProviders(t *testing.T) {
	t.Parallel()

	runInfo := &EvalRunInfo{
		ProjectRoot: "/",
		Pwd:         "/",
		Program:     ".",
		Proj: &workspace.Project{
			Name:    "test",
			Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
		},
		Target: &Target{Name: tokens.MustParseStackName("test")},
	}

	newURN := func(t tokens.Type, name string, parent resource.URN) resource.URN {
		var pt tokens.Type
		if parent != "" {
			pt = parent.Type()
		}
		return resource.NewURN(runInfo.Target.Name.Q(), runInfo.Proj.Name, pt, t, name)
	}

	newProviderURN := func(pkg tokens.Package, name string, parent resource.URN) resource.URN {
		return newURN(sdkproviders.MakeProviderType(pkg), name, parent)
	}

	componentURN := newURN("component", "component", "")

	providerARef, err := sdkproviders.NewReference(newProviderURN("pkgA", "providerA", ""), "id1")
	require.NoError(t, err)
	providerBRef, err := sdkproviders.NewReference(newProviderURN("pkgA", "providerB", componentURN), "id2")
	require.NoError(t, err)
	providerCRef, err := sdkproviders.NewReference(newProviderURN("pkgC", "providerC", ""), "id1")
	require.NoError(t, err)

	steps := []RegisterResourceEvent{
		// Register a provider.
		newProviderEvent("pkgA", "providerA", property.Map{}, ""),
		// Register a component resource.
		&testRegEvent{
			goal: pkgresource.NewGoal{
				Type:                    componentURN.Type(),
				Name:                    componentURN.Name(),
				Custom:                  false,
				Properties:              property.Map{},
				Parent:                  "",
				Protect:                 nil,
				Dependencies:            nil,
				Provider:                "",
				InitErrors:              []string{},
				DeleteBeforeReplace:     nil,
				IgnoreChanges:           nil,
				AdditionalSecretOutputs: nil,
				Aliases:                 nil,
				ID:                      "",
				CustomTimeouts:          nil,
				ReplaceOnChanges:        nil,
				ReplacementTrigger:      property.Value{},
				RetainOnDelete:          nil,
				HideDiff:                nil,
				DeletedWith:             "",
				ReplaceWith:             nil,
				SourcePosition:          "",
				StackTrace:              nil,
				ResourceHooks:           nil,
				SnippetID:               "",
			}.Make(),
		},
		// Register a couple resources using provider A.
		&testRegEvent{
			goal: pkgresource.NewGoal{
				Type:                    "pkgA:index:typA",
				Name:                    "res1",
				Custom:                  true,
				Properties:              property.Map{},
				Parent:                  componentURN,
				Protect:                 nil,
				Dependencies:            nil,
				Provider:                providerARef.String(),
				InitErrors:              []string{},
				DeleteBeforeReplace:     nil,
				IgnoreChanges:           nil,
				AdditionalSecretOutputs: nil,
				Aliases:                 nil,
				ID:                      "",
				CustomTimeouts:          nil,
				ReplaceOnChanges:        nil,
				ReplacementTrigger:      property.Value{},
				HideDiff:                nil,
				RetainOnDelete:          nil,
				DeletedWith:             "",
				ReplaceWith:             nil,
				SourcePosition:          "",
				StackTrace:              nil,
				ResourceHooks:           nil,
				SnippetID:               "",
			}.Make(),
		},
		&testRegEvent{
			goal: pkgresource.NewGoal{
				Type:                    "pkgA:index:typA",
				Name:                    "res2",
				Custom:                  true,
				Properties:              property.Map{},
				Parent:                  componentURN,
				Protect:                 nil,
				Dependencies:            nil,
				Provider:                providerARef.String(),
				InitErrors:              []string{},
				DeleteBeforeReplace:     nil,
				IgnoreChanges:           nil,
				AdditionalSecretOutputs: nil,
				Aliases:                 nil,
				ID:                      "",
				CustomTimeouts:          nil,
				ReplaceOnChanges:        nil,
				ReplacementTrigger:      property.Value{},
				RetainOnDelete:          nil,
				DeletedWith:             "",
				ReplaceWith:             nil,
				HideDiff:                nil,
				SourcePosition:          "",
				StackTrace:              nil,
				ResourceHooks:           nil,
				SnippetID:               "",
			}.Make(),
		},
		// Register two more providers.
		newProviderEvent("pkgA", "providerB", property.Map{}, ""),
		newProviderEvent("pkgC", "providerC", property.Map{}, componentURN),
		// Register a few resources that use the new providers.
		&testRegEvent{
			goal: pkgresource.NewGoal{
				Type:                    "pkgB:index:typB",
				Name:                    "res3",
				Custom:                  true,
				Properties:              property.Map{},
				Parent:                  "",
				Protect:                 nil,
				Dependencies:            nil,
				Provider:                providerBRef.String(),
				InitErrors:              []string{},
				DeleteBeforeReplace:     nil,
				IgnoreChanges:           nil,
				AdditionalSecretOutputs: nil,
				Aliases:                 nil,
				ID:                      "",
				CustomTimeouts:          nil,
				ReplaceOnChanges:        nil,
				ReplacementTrigger:      property.Value{},
				RetainOnDelete:          nil,
				HideDiff:                nil,
				DeletedWith:             "",
				ReplaceWith:             nil,
				SourcePosition:          "",
				StackTrace:              nil,
				ResourceHooks:           nil,
				SnippetID:               "",
			}.Make(),
		},
		&testRegEvent{
			goal: pkgresource.NewGoal{
				Type:                    "pkgB:index:typC",
				Name:                    "res4",
				Custom:                  true,
				Properties:              property.Map{},
				Parent:                  "",
				Protect:                 nil,
				Dependencies:            nil,
				Provider:                providerCRef.String(),
				InitErrors:              []string{},
				DeleteBeforeReplace:     nil,
				IgnoreChanges:           nil,
				AdditionalSecretOutputs: nil,
				Aliases:                 nil,
				ID:                      "",
				CustomTimeouts:          nil,
				HideDiff:                nil,
				ReplaceOnChanges:        nil,
				ReplacementTrigger:      property.Value{},
				RetainOnDelete:          nil,
				DeletedWith:             "",
				ReplaceWith:             nil,
				SourcePosition:          "",
				StackTrace:              nil,
				ResourceHooks:           nil,
				SnippetID:               "",
			}.Make(),
		},
	}

	// Create and iterate an eval source.
	ctx, err := newTestPluginContext(t, fixedProgram(steps))
	require.NoError(t, err)

	iter, err := NewEvalSource(
		ctx,
		runInfo,
		nil,
		nil,
		EvalSourceOptions{},
		nil,
		nil,
		NewProgramSource(ctx, runInfo, EvalSourceOptions{}, nil),
	).Iterate(t.Context(), &testProviderSource{})
	require.NoError(t, err)

	processed := 0
	for {
		event, err := iter.Next()
		require.NoError(t, err)

		if event == nil {
			break
		}

		reg := event.(RegisterResourceEvent)

		goal := reg.Goal()
		if sdkproviders.IsProviderType(goal.Type) {
			assert.NotEqual(t, "default", goal.Name)
		}
		urn := newURN(goal.Type, goal.Name, goal.Parent)
		id := resource.ID("")
		if goal.Custom {
			id = "id"
		}
		var protect bool
		if goal.Protect != nil {
			protect = *goal.Protect
		}
		reg.Done(&RegisterResult{
			State: pkgresource.NewState{
				Type:                    goal.Type,
				URN:                     urn,
				Custom:                  goal.Custom,
				Delete:                  false,
				ID:                      id,
				Inputs:                  resource.ToResourcePropertyMap(goal.Properties),
				Outputs:                 resource.PropertyMap{},
				Parent:                  goal.Parent,
				Protect:                 protect,
				Taint:                   false,
				External:                false,
				Dependencies:            goal.Dependencies,
				InitErrors:              nil,
				Provider:                goal.Provider,
				PropertyDependencies:    goal.PropertyDependencies,
				PendingReplacement:      false,
				AdditionalSecretOutputs: nil,
				Aliases:                 nil,
				CustomTimeouts:          nil,
				ImportID:                "",
				RetainOnDelete:          false,
				DeletedWith:             "",
				ReplaceWith:             nil,
				Created:                 nil,
				Modified:                nil,
				SourcePosition:          "",
				HideDiff:                nil,
				StackTrace:              nil,
				IgnoreChanges:           nil,
				ReplaceOnChanges:        nil,
				ReplacementTrigger:      property.Value{},
				RefreshBeforeUpdate:     false,
				ViewOf:                  "",
				ResourceHooks:           nil,
				SnippetID:               "",
			}.Make(),
		})

		processed++
	}

	assert.Equal(t, len(steps), processed)
}

func TestRegisterDefaultProviders(t *testing.T) {
	t.Parallel()

	runInfo := &EvalRunInfo{
		ProjectRoot: "/",
		Pwd:         "/",
		Program:     ".",
		Proj: &workspace.Project{
			Name:    "test",
			Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
		},
		Target: &Target{Name: tokens.MustParseStackName("test")},
	}

	newURN := func(t tokens.Type, name string, parent resource.URN) resource.URN {
		var pt tokens.Type
		if parent != "" {
			pt = parent.Type()
		}
		return resource.NewURN(runInfo.Target.Name.Q(), runInfo.Proj.Name, pt, t, name)
	}

	componentURN := newURN("component", "component", "")

	steps := []RegisterResourceEvent{
		// Register a component resource.
		&testRegEvent{
			goal: pkgresource.NewGoal{
				Type:                    componentURN.Type(),
				Name:                    componentURN.Name(),
				Custom:                  false,
				Properties:              property.Map{},
				Parent:                  "",
				Protect:                 nil,
				Dependencies:            nil,
				Provider:                "",
				InitErrors:              []string{},
				DeleteBeforeReplace:     nil,
				IgnoreChanges:           nil,
				AdditionalSecretOutputs: nil,
				Aliases:                 nil,
				ID:                      "",
				CustomTimeouts:          nil,
				ReplaceOnChanges:        nil,
				ReplacementTrigger:      property.Value{},
				HideDiff:                nil,
				RetainOnDelete:          nil,
				DeletedWith:             "",
				ReplaceWith:             nil,
				SourcePosition:          "",
				StackTrace:              nil,
				ResourceHooks:           nil,
				SnippetID:               "",
			}.Make(),
		},
		// Register a couple resources from package A.
		&testRegEvent{
			goal: pkgresource.NewGoal{
				Type:                    "pkgA:m:typA",
				Name:                    "res1",
				Custom:                  true,
				Properties:              property.Map{},
				Parent:                  componentURN,
				Protect:                 nil,
				Dependencies:            nil,
				Provider:                "",
				InitErrors:              []string{},
				DeleteBeforeReplace:     nil,
				IgnoreChanges:           nil,
				AdditionalSecretOutputs: nil,
				Aliases:                 nil,
				ID:                      "",
				HideDiff:                nil,
				CustomTimeouts:          nil,
				ReplaceOnChanges:        nil,
				ReplacementTrigger:      property.Value{},
				RetainOnDelete:          nil,
				DeletedWith:             "",
				ReplaceWith:             nil,
				SourcePosition:          "",
				StackTrace:              nil,
				ResourceHooks:           nil,
				SnippetID:               "",
			}.Make(),
		},
		&testRegEvent{
			goal: pkgresource.NewGoal{
				Type:                    "pkgA:m:typA",
				Name:                    "res2",
				Custom:                  true,
				Properties:              property.Map{},
				Parent:                  componentURN,
				Protect:                 nil,
				Dependencies:            nil,
				Provider:                "",
				InitErrors:              []string{},
				DeleteBeforeReplace:     nil,
				IgnoreChanges:           nil,
				AdditionalSecretOutputs: nil,
				Aliases:                 nil,
				ID:                      "",
				HideDiff:                nil,
				CustomTimeouts:          nil,
				ReplaceOnChanges:        nil,
				ReplacementTrigger:      property.Value{},
				RetainOnDelete:          nil,
				DeletedWith:             "",
				ReplaceWith:             nil,
				SourcePosition:          "",
				StackTrace:              nil,
				ResourceHooks:           nil,
				SnippetID:               "",
			}.Make(),
		},
		// Register a few resources from other packages.
		&testRegEvent{
			goal: pkgresource.NewGoal{
				Type:                    "pkgB:m:typB",
				Name:                    "res3",
				Custom:                  true,
				Properties:              property.Map{},
				Parent:                  "",
				Protect:                 nil,
				Dependencies:            nil,
				Provider:                "",
				InitErrors:              []string{},
				DeleteBeforeReplace:     nil,
				IgnoreChanges:           nil,
				AdditionalSecretOutputs: nil,
				HideDiff:                nil,
				Aliases:                 nil,
				ID:                      "",
				CustomTimeouts:          nil,
				ReplaceOnChanges:        nil,
				ReplacementTrigger:      property.Value{},
				RetainOnDelete:          nil,
				DeletedWith:             "",
				ReplaceWith:             nil,
				SourcePosition:          "",
				StackTrace:              nil,
				ResourceHooks:           nil,
				SnippetID:               "",
			}.Make(),
		},
		&testRegEvent{
			goal: pkgresource.NewGoal{
				Type:                    "pkgB:m:typC",
				Name:                    "res4",
				Custom:                  true,
				Properties:              property.Map{},
				Parent:                  "",
				Protect:                 nil,
				Dependencies:            nil,
				Provider:                "",
				InitErrors:              []string{},
				DeleteBeforeReplace:     nil,
				HideDiff:                nil,
				IgnoreChanges:           nil,
				AdditionalSecretOutputs: nil,
				Aliases:                 nil,
				ID:                      "",
				CustomTimeouts:          nil,
				ReplaceOnChanges:        nil,
				ReplacementTrigger:      property.Value{},
				RetainOnDelete:          nil,
				DeletedWith:             "",
				ReplaceWith:             nil,
				SourcePosition:          "",
				StackTrace:              nil,
				ResourceHooks:           nil,
				SnippetID:               "",
			}.Make(),
		},
	}

	// Create and iterate an eval source.
	ctx, err := newTestPluginContext(t, fixedProgram(steps))
	require.NoError(t, err)

	iter, err := NewEvalSource(
		ctx,
		runInfo,
		nil,
		nil,
		EvalSourceOptions{},
		nil,
		nil,
		NewProgramSource(ctx, runInfo, EvalSourceOptions{}, nil),
	).Iterate(t.Context(), &testProviderSource{})
	require.NoError(t, err)

	processed, defaults := 0, make(map[string]struct{})
	for {
		event, err := iter.Next()
		require.NoError(t, err)

		if event == nil {
			break
		}

		reg := event.(RegisterResourceEvent)

		goal := reg.Goal()
		urn := newURN(goal.Type, goal.Name, goal.Parent)
		id := resource.ID("")
		if goal.Custom {
			id = "id"
		}

		if sdkproviders.IsProviderType(goal.Type) {
			assert.Equal(t, "default", goal.Name)
			ref, err := sdkproviders.NewReference(urn, id)
			require.NoError(t, err)
			_, ok := defaults[ref.String()]
			assert.False(t, ok)
			defaults[ref.String()] = struct{}{}
		} else if goal.Custom {
			assert.NotEqual(t, "", goal.Provider)
			_, ok := defaults[goal.Provider]
			assert.True(t, ok)
		}

		var protect bool
		if goal.Protect != nil {
			protect = *goal.Protect
		}
		reg.Done(&RegisterResult{
			State: pkgresource.NewState{
				Type:                    goal.Type,
				URN:                     urn,
				Custom:                  goal.Custom,
				Delete:                  false,
				ID:                      id,
				Inputs:                  resource.ToResourcePropertyMap(goal.Properties),
				Outputs:                 resource.PropertyMap{},
				Parent:                  goal.Parent,
				Protect:                 protect,
				Taint:                   false,
				External:                false,
				Dependencies:            goal.Dependencies,
				InitErrors:              nil,
				Provider:                goal.Provider,
				PropertyDependencies:    goal.PropertyDependencies,
				PendingReplacement:      false,
				AdditionalSecretOutputs: nil,
				Aliases:                 nil,
				CustomTimeouts:          nil,
				ImportID:                "",
				RetainOnDelete:          false,
				DeletedWith:             "",
				HideDiff:                nil,
				Created:                 nil,
				Modified:                nil,
				ReplaceWith:             nil,
				SourcePosition:          "",
				StackTrace:              nil,
				IgnoreChanges:           nil,
				ReplaceOnChanges:        nil,
				ReplacementTrigger:      property.Value{},
				RefreshBeforeUpdate:     false,
				ViewOf:                  "",
				ResourceHooks:           nil,
				SnippetID:               "",
			}.Make(),
		})

		processed++
	}

	assert.Equal(t, len(steps)+len(defaults), processed)
}

// TestRegistrationObserverResolveOnRegisterResource verifies that the resource monitor publishes a registered
// custom resource's outputs to the registration observer so concurrent sources waiting on that URN can wake up.
func TestRegistrationObserverResolveOnRegisterResource(t *testing.T) {
	t.Parallel()

	runInfo := &EvalRunInfo{
		ProjectRoot: "/",
		Pwd:         "/",
		Program:     ".",
		Proj: &workspace.Project{
			Name:    "proj",
			Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
		},
		Target: &Target{Name: tokens.MustParseStackName("stack")},
	}

	expectedURN := resource.NewURN(
		runInfo.Target.Name.Q(), runInfo.Proj.Name, "", "pkgA:index:res", "res1",
	)
	expectedOutputs := resource.PropertyMap{"k": resource.NewProperty("v")}

	steps := []RegisterResourceEvent{
		// A single custom resource whose outputs we control via the iter-side reg.Done call below.
		&testRegEvent{
			goal: pkgresource.NewGoal{ //nolint:requiredfield
				Type:               "pkgA:index:res",
				Name:               "res1",
				Custom:             true,
				Properties:         property.Map{},
				InitErrors:         []string{},
				ReplacementTrigger: property.Value{},
			}.Make(),
		},
	}

	ctx, err := newTestPluginContext(t, fixedProgram(steps))
	require.NoError(t, err)

	observer := NewRegistrationObserver()

	// Spin up a getter for the URN before iteration begins. It must block until the monitor publishes.
	type result struct {
		reg URNRegistration
		err error
	}
	getterDone := make(chan result, 1)
	go func() {
		reg, err := observeRegistration(observer, expectedURN).Result(t.Context())
		getterDone <- result{reg, err}
	}()

	iter, err := NewEvalSource(
		ctx,
		runInfo,
		nil,
		nil,
		EvalSourceOptions{},
		nil,
		observer,
		NewProgramSource(ctx, runInfo, EvalSourceOptions{}, nil),
	).Iterate(t.Context(), &testProviderSource{})
	require.NoError(t, err)

	for {
		ev, err := iter.Next()
		require.NoError(t, err)
		if ev == nil {
			break
		}
		reg, ok := ev.(RegisterResourceEvent)
		require.True(t, ok, "expected a RegisterResourceEvent, got %T", ev)
		goal := reg.Goal()
		urn := resource.NewURN(runInfo.Target.Name.Q(), runInfo.Proj.Name, "", goal.Type, goal.Name)
		reg.Done(&RegisterResult{
			State: pkgresource.NewState{ //nolint:requiredfield
				Type:               goal.Type,
				URN:                urn,
				Custom:             goal.Custom,
				ID:                 "id1",
				Inputs:             resource.ToResourcePropertyMap(goal.Properties),
				Outputs:            expectedOutputs,
				ReplacementTrigger: property.Value{},
			}.Make(),
		})
	}

	got := <-getterDone
	require.NoError(t, got.err)
	require.Equal(t, resource.FromResourcePropertyMap(expectedOutputs),
		got.reg.Outputs, "observer should have received the registered outputs")
	require.Equal(t, resource.ID("id1"), got.reg.ID, "observer should have received the registered ID")
}

func TestRegistrationObserverNotResolvedForUnsuccessfulRegisterResource(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name        string
		resultState ResultState
	}{
		{name: "failed", resultState: ResultStateFailed},
		{name: "skipped", resultState: ResultStateSkipped},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			runInfo := &EvalRunInfo{
				ProjectRoot: "/",
				Pwd:         "/",
				Program:     ".",
				Proj: &workspace.Project{
					Name:    "proj",
					Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
				},
				Target: &Target{Name: tokens.MustParseStackName("stack")},
			}
			expectedURN := resource.NewURN(
				runInfo.Target.Name.Q(), runInfo.Proj.Name, "", "pkgA:index:res", "res1",
			)

			program := func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
				_, err := monitor.RegisterResource("pkgA:index:res", "res1", true, deploytest.ResourceOptions{
					SupportsResultReporting: true,
				})
				return err
			}

			ctx, err := newTestPluginContext(t, program)
			require.NoError(t, err)

			observer := NewRegistrationObserver()
			iter, err := NewEvalSource(
				ctx, runInfo, nil, nil, EvalSourceOptions{}, nil, observer,
				NewProgramSource(ctx, runInfo, EvalSourceOptions{}, nil),
			).Iterate(t.Context(), &testProviderSource{})
			require.NoError(t, err)

			for {
				ev, err := iter.Next()
				require.NoError(t, err)
				if ev == nil {
					break
				}

				reg, ok := ev.(RegisterResourceEvent)
				require.True(t, ok, "expected a RegisterResourceEvent, got %T", ev)
				goal := reg.Goal()
				urn := resource.NewURN(runInfo.Target.Name.Q(), runInfo.Proj.Name, "", goal.Type, goal.Name)
				result := ResultStateSuccess
				if urn == expectedURN {
					result = tt.resultState
				}
				reg.Done(&RegisterResult{
					State: pkgresource.NewState{ //nolint:requiredfield
						Type:               goal.Type,
						URN:                urn,
						Custom:             goal.Custom,
						ID:                 "id1",
						Inputs:             resource.ToResourcePropertyMap(goal.Properties),
						Outputs:            resource.PropertyMap{"k": resource.NewProperty("v")},
						ReplacementTrigger: property.Value{},
					}.Make(),
					Result: result,
				})
			}

			registration, _, ok := observeRegistration(observer, expectedURN).TryResult()
			require.False(t, ok, "observer should not resolve an unsuccessful registration: %+v", registration)
		})
	}
}

// TestRegistrationObserverNotResolvedForLocalComponentOnRegister verifies that the observer is NOT resolved at
// RegisterResource time for a local (non-remote) component, since its outputs aren't final yet — a
// later RegisterResourceOutputs call is what publishes them.
func TestRegistrationObserverNotResolvedForLocalComponentOnRegister(t *testing.T) {
	t.Parallel()

	runInfo := &EvalRunInfo{
		ProjectRoot: "/",
		Pwd:         "/",
		Program:     ".",
		Proj: &workspace.Project{
			Name:    "proj",
			Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
		},
		Target: &Target{Name: tokens.MustParseStackName("stack")},
	}

	expectedURN := resource.NewURN(
		runInfo.Target.Name.Q(), runInfo.Proj.Name, "", "pkgA:index:Comp", "comp",
	)

	steps := []RegisterResourceEvent{
		// A local component resource — Custom=false, Remote=false.
		&testRegEvent{
			goal: pkgresource.NewGoal{ //nolint:requiredfield
				Type:               "pkgA:index:Comp",
				Name:               "comp",
				Custom:             false,
				Properties:         property.Map{},
				InitErrors:         []string{},
				ReplacementTrigger: property.Value{},
			}.Make(),
		},
	}

	ctx, err := newTestPluginContext(t, fixedProgram(steps))
	require.NoError(t, err)

	observer := NewRegistrationObserver()

	iter, err := NewEvalSource(
		ctx,
		runInfo,
		nil,
		nil,
		EvalSourceOptions{},
		nil,
		observer,
		NewProgramSource(ctx, runInfo, EvalSourceOptions{}, nil),
	).Iterate(t.Context(), &testProviderSource{})
	require.NoError(t, err)

	for {
		ev, err := iter.Next()
		require.NoError(t, err)
		if ev == nil {
			break
		}
		reg, ok := ev.(RegisterResourceEvent)
		require.True(t, ok, "expected a RegisterResourceEvent, got %T", ev)
		goal := reg.Goal()
		urn := resource.NewURN(runInfo.Target.Name.Q(), runInfo.Proj.Name, "", goal.Type, goal.Name)
		reg.Done(&RegisterResult{
			State: pkgresource.NewState{ //nolint:requiredfield
				Type:               goal.Type,
				URN:                urn,
				Custom:             goal.Custom,
				Inputs:             resource.ToResourcePropertyMap(goal.Properties),
				Outputs:            resource.PropertyMap{"k": resource.NewProperty("v")},
				ReplacementTrigger: property.Value{},
			}.Make(),
		})
	}

	// After RegisterResource alone, a local component's observer entry should still be pending. We
	// check this by spawning a getter, giving it a brief window to settle, and asserting it has
	// not completed.
	type result struct {
		reg URNRegistration
		err error
	}
	getterDone := make(chan result, 1)
	getterCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		reg, err := observeRegistration(observer, expectedURN).Result(getterCtx)
		getterDone <- result{reg, err}
	}()

	select {
	case got := <-getterDone:
		require.FailNowf(t, "observer should not have resolved local component on RegisterResource alone",
			"got %+v err=%v", got.reg, got.err)
	case <-time.After(50 * time.Millisecond):
		// Expected: still pending.
	}
}

// driveIter pumps the EvalSourceIterator until it returns nil. Each RegisterResourceEvent is completed
// with a Same-shaped state built from the goal; each RegisterResourceOutputsEvent is acknowledged. Used
// by the observer tests below to exercise the full register + outputs flow without each test reinventing
// the loop.
func driveIter(t *testing.T, iter SourceIterator, runInfo *EvalRunInfo) {
	t.Helper()
	for {
		ev, err := iter.Next()
		require.NoError(t, err)
		if ev == nil {
			return
		}
		switch e := ev.(type) {
		case RegisterResourceEvent:
			goal := e.Goal()
			urn := resource.NewURN(
				runInfo.Target.Name.Q(), runInfo.Proj.Name, "", goal.Type, goal.Name,
			)
			id := resource.ID("")
			if goal.Custom {
				id = "id"
			}
			e.Done(&RegisterResult{
				State: pkgresource.NewState{ //nolint:requiredfield
					Type:               goal.Type,
					URN:                urn,
					Custom:             goal.Custom,
					ID:                 id,
					Inputs:             resource.ToResourcePropertyMap(goal.Properties),
					Outputs:            resource.PropertyMap{},
					ReplacementTrigger: property.Value{},
				}.Make(),
			})
		case RegisterResourceOutputsEvent:
			e.Done()
		default:
			require.FailNowf(t, "unexpected event type", "%T", ev)
		}
	}
}

// TestRegistrationObserverComponentResolvedAtRegisterResourceOutputs verifies that a local component
// resource is published when the program calls RegisterResourceOutputs — not at RegisterResource time.
// Pairs with TestRegistrationObserverNotResolvedForLocalComponentOnRegister, which covers the negative
// half of the same contract.
func TestRegistrationObserverComponentResolvedAtRegisterResourceOutputs(t *testing.T) {
	t.Parallel()

	runInfo := &EvalRunInfo{
		ProjectRoot: "/",
		Pwd:         "/",
		Program:     ".",
		Proj: &workspace.Project{
			Name:    "proj",
			Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
		},
		Target: &Target{Name: tokens.MustParseStackName("stack")},
	}
	expectedURN := resource.NewURN(
		runInfo.Target.Name.Q(), runInfo.Proj.Name, "", "pkgA:index:Comp", "comp",
	)
	expectedOutputs := resource.PropertyMap{"out": resource.NewProperty("v")}

	program := func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		resp, err := monitor.RegisterResource("pkgA:index:Comp", "comp", false, deploytest.ResourceOptions{})
		if err != nil {
			return err
		}
		return monitor.RegisterResourceOutputs(resp.URN, resource.FromResourcePropertyMap(expectedOutputs))
	}

	ctx, err := newTestPluginContext(t, program)
	require.NoError(t, err)

	observer := NewRegistrationObserver()

	iter, err := NewEvalSource(
		ctx, runInfo, nil, nil, EvalSourceOptions{}, nil, observer,
		NewProgramSource(ctx, runInfo, EvalSourceOptions{}, nil),
	).Iterate(t.Context(), &testProviderSource{})
	require.NoError(t, err)

	driveIter(t, iter, runInfo)

	// After both RegisterResource and RegisterResourceOutputs have run, the observer should resolve.
	got, err := observeRegistration(observer, expectedURN).Result(t.Context())
	require.NoError(t, err)
	require.Equal(t, resource.FromResourcePropertyMap(expectedOutputs), got.Outputs, "observer should publish ROC outputs")
	require.Equal(t, resource.ID(""), got.ID, "component ID should be empty")
}

// TestRegistrationObserverRemoteComponentNotResolvedOnRegister verifies that a remote component is treated the same as
// a local component for publish timing: nothing on the observer at RegisterResource time, even though the Construct
// response carries the URN. This pins the design choice that remote components publish via RegisterResourceOutputs
// rather than via the Construct return value. This is so the outputs match what is stored in state.
func TestRegistrationObserverRemoteComponentNotResolvedOnRegister(t *testing.T) {
	t.Parallel()

	runInfo := &EvalRunInfo{
		ProjectRoot: "/",
		Pwd:         "/",
		Program:     ".",
		Proj: &workspace.Project{
			Name:    "proj",
			Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
		},
		Target: &Target{Name: tokens.MustParseStackName("stack")},
	}
	expectedURN := resource.NewURN(
		runInfo.Target.Name.Q(), runInfo.Proj.Name, "", "pkgA:index:Comp", "comp",
	)

	program := func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:index:Comp", "comp", false, deploytest.ResourceOptions{
			Remote: true,
		})
		return err
	}

	ctx, err := newTestPluginContext(t, program)
	require.NoError(t, err)

	observer := NewRegistrationObserver()

	provider := &deploytest.Provider{
		ConstructF: func(
			_ context.Context, req plugin.ConstructRequest, _ *deploytest.ResourceMonitor,
		) (plugin.ConstructResponse, error) {
			return plugin.ConstructResponse{
				URN: resource.NewURN(runInfo.Target.Name.Q(), runInfo.Proj.Name, "", req.Type, req.Name),
				Outputs: property.NewMap(map[string]property.Value{
					"constructed": property.New("v"),
				}),
			}, nil
		},
	}

	iter, err := NewEvalSource(
		ctx, runInfo, nil, nil, EvalSourceOptions{}, nil, observer,
		NewProgramSource(ctx, runInfo, EvalSourceOptions{}, nil),
	).Iterate(t.Context(), &testProviderSource{defaultProvider: provider})
	require.NoError(t, err)

	driveIter(t, iter, runInfo)

	// No RegisterResourceOutputs was called, so the observer entry should still be pending.
	getterCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := observeRegistration(observer, expectedURN).Result(getterCtx)
		done <- err
	}()

	select {
	case err := <-done:
		require.FailNowf(t, "observer should not have resolved a remote component lacking RegisterResourceOutputs",
			"err=%v", err)
	case <-time.After(50 * time.Millisecond):
		// Expected: still pending.
	}
}

// TestRegistrationObserverCustomResourceAliasesArePublished verifies that when a custom resource is
// registered with aliases, the observer Resolve fires for every alias URN as well as the canonical
// one — consumers blocked on a pre-rename URN should still find the resource via its alias.
func TestRegistrationObserverCustomResourceAliasesArePublished(t *testing.T) {
	t.Parallel()

	runInfo := &EvalRunInfo{
		ProjectRoot: "/",
		Pwd:         "/",
		Program:     ".",
		Proj: &workspace.Project{
			Name:    "proj",
			Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
		},
		Target: &Target{Name: tokens.MustParseStackName("stack")},
	}
	canonicalURN := resource.NewURN(
		runInfo.Target.Name.Q(), runInfo.Proj.Name, "", "pkgA:index:res", "new-name",
	)
	aliasURN := resource.NewURN(
		runInfo.Target.Name.Q(), runInfo.Proj.Name, "", "pkgA:index:res", "old-name",
	)
	expectedOutputs := resource.PropertyMap{"k": resource.NewProperty("v")}

	program := func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:index:res", "new-name", true, deploytest.ResourceOptions{
			Aliases: []*pulumirpc.Alias{
				{Alias: &pulumirpc.Alias_Urn{Urn: string(aliasURN)}},
			},
		})
		return err
	}

	ctx, err := newTestPluginContext(t, program)
	require.NoError(t, err)

	observer := NewRegistrationObserver()

	iter, err := NewEvalSource(
		ctx, runInfo, nil, nil, EvalSourceOptions{}, nil, observer,
		NewProgramSource(ctx, runInfo, EvalSourceOptions{}, nil),
	).Iterate(t.Context(), &testProviderSource{})
	require.NoError(t, err)

	// Drive the iter. A custom resource implicitly requests a default provider, so two
	// RegisterResourceEvents arrive (the provider, then the resource). Each gets a URN computed from
	// its own goal — only the resource (not the provider event) receives expectedOutputs / "id1".
	for {
		ev, err := iter.Next()
		require.NoError(t, err)
		if ev == nil {
			break
		}
		reg, ok := ev.(RegisterResourceEvent)
		require.True(t, ok, "expected a RegisterResourceEvent, got %T", ev)
		goal := reg.Goal()
		urn := resource.NewURN(
			runInfo.Target.Name.Q(), runInfo.Proj.Name, "", goal.Type, goal.Name,
		)
		outputs := resource.PropertyMap{}
		id := resource.ID("prov-id")
		if !sdkproviders.IsProviderType(goal.Type) {
			outputs = expectedOutputs
			id = "id1"
		}
		reg.Done(&RegisterResult{
			State: pkgresource.NewState{ //nolint:requiredfield
				Type:               goal.Type,
				URN:                urn,
				Custom:             goal.Custom,
				ID:                 id,
				Inputs:             resource.ToResourcePropertyMap(goal.Properties),
				Outputs:            outputs,
				ReplacementTrigger: property.Value{},
			}.Make(),
		})
	}

	for _, urn := range []resource.URN{canonicalURN, aliasURN} {
		got, err := observeRegistration(observer, urn).Result(t.Context())
		require.NoError(t, err, "observe %s", urn)
		require.Equal(t, resource.FromResourcePropertyMap(expectedOutputs), got.Outputs, "outputs for %s", urn)
		require.Equal(t, resource.ID("id1"), got.ID, "id for %s", urn)
	}
}

// TestRegistrationObserverComponentAliasesArePublishedAtROC verifies that aliases for a component are
// stashed at RegisterResource time and republished alongside the canonical URN when
// RegisterResourceOutputs fires. The publish must NOT happen at register time (since the outputs
// aren't final yet) and MUST happen at outputs time (mirroring the canonical publish).
func TestRegistrationObserverComponentAliasesArePublishedAtROC(t *testing.T) {
	t.Parallel()

	runInfo := &EvalRunInfo{
		ProjectRoot: "/",
		Pwd:         "/",
		Program:     ".",
		Proj: &workspace.Project{
			Name:    "proj",
			Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
		},
		Target: &Target{Name: tokens.MustParseStackName("stack")},
	}
	canonicalURN := resource.NewURN(
		runInfo.Target.Name.Q(), runInfo.Proj.Name, "", "pkgA:index:Comp", "new-name",
	)
	aliasURN := resource.NewURN(
		runInfo.Target.Name.Q(), runInfo.Proj.Name, "", "pkgA:index:Comp", "old-name",
	)
	expectedOutputs := resource.PropertyMap{"k": resource.NewProperty("v")}

	program := func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		resp, err := monitor.RegisterResource("pkgA:index:Comp", "new-name", false, deploytest.ResourceOptions{
			Aliases: []*pulumirpc.Alias{
				{Alias: &pulumirpc.Alias_Urn{Urn: string(aliasURN)}},
			},
		})
		if err != nil {
			return err
		}
		return monitor.RegisterResourceOutputs(resp.URN, resource.FromResourcePropertyMap(expectedOutputs))
	}

	ctx, err := newTestPluginContext(t, program)
	require.NoError(t, err)

	observer := NewRegistrationObserver()

	iter, err := NewEvalSource(
		ctx, runInfo, nil, nil, EvalSourceOptions{}, nil, observer,
		NewProgramSource(ctx, runInfo, EvalSourceOptions{}, nil),
	).Iterate(t.Context(), &testProviderSource{})
	require.NoError(t, err)

	driveIter(t, iter, runInfo)

	for _, urn := range []resource.URN{canonicalURN, aliasURN} {
		got, err := observeRegistration(observer, urn).Result(t.Context())
		require.NoError(t, err, "observe %s", urn)
		require.Equal(t, resource.FromResourcePropertyMap(expectedOutputs),
			got.Outputs, "outputs for %s should be the ROC outputs", urn)
		require.Equal(t, resource.ID(""), got.ID, "component %s ID should be empty", urn)
	}
}

func TestReadInvokeNoDefaultProviders(t *testing.T) {
	t.Parallel()

	runInfo := &EvalRunInfo{
		ProjectRoot: "/",
		Pwd:         "/",
		Program:     ".",
		Proj: &workspace.Project{
			Name:    "test",
			Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
		},
		Target: &Target{Name: tokens.MustParseStackName("test")},
	}

	newURN := func(t tokens.Type, name string, parent resource.URN) resource.URN {
		var pt tokens.Type
		if parent != "" {
			pt = parent.Type()
		}
		return resource.NewURN(runInfo.Target.Name.Q(), runInfo.Proj.Name, pt, t, name)
	}

	newProviderURN := func(pkg tokens.Package, name string, parent resource.URN) resource.URN {
		return newURN(sdkproviders.MakeProviderType(pkg), name, parent)
	}

	providerARef, err := sdkproviders.NewReference(newProviderURN("pkgA", "providerA", ""), "id1")
	require.NoError(t, err)
	providerBRef, err := sdkproviders.NewReference(newProviderURN("pkgA", "providerB", ""), "id2")
	require.NoError(t, err)
	providerCRef, err := sdkproviders.NewReference(newProviderURN("pkgC", "providerC", ""), "id1")
	require.NoError(t, err)

	invokes := int32(0)
	noopProvider := &deploytest.Provider{
		InvokeF: func(context.Context, plugin.InvokeRequest) (plugin.InvokeResponse, error) {
			atomic.AddInt32(&invokes, 1)
			return plugin.InvokeResponse{}, nil
		},
	}

	providerSource := &testProviderSource{
		providers: map[sdkproviders.Reference]plugin.Provider{
			providerARef: noopProvider,
			providerBRef: noopProvider,
			providerCRef: noopProvider,
		},
	}

	expectedReads, expectedInvokes := 3, 3
	program := func(_ plugin.RunInfo, resmon *deploytest.ResourceMonitor) error {
		// Perform some reads and invokes with explicit provider references.
		_, _, perr := resmon.ReadResource(
			"pkgA:m:typA", "resA", "id1", "", property.Map{}, providerARef.String(), "", "", nil, "", "")
		require.NoError(t, perr)
		_, _, perr = resmon.ReadResource(
			"pkgA:m:typB", "resB", "id1", "", property.Map{}, providerBRef.String(), "", "", nil, "", "")
		require.NoError(t, perr)
		_, _, perr = resmon.ReadResource(
			"pkgC:m:typC", "resC", "id1", "", property.Map{}, providerCRef.String(), "", "", nil, "", "")
		require.NoError(t, perr)

		_, _, perr = resmon.Invoke("pkgA:m:funcA", property.Map{}, providerARef.String(), "", "")
		require.NoError(t, perr)
		_, _, perr = resmon.Invoke("pkgA:m:funcB", property.Map{}, providerBRef.String(), "", "")
		require.NoError(t, perr)
		_, _, perr = resmon.Invoke("pkgC:m:funcC", property.Map{}, providerCRef.String(), "", "")
		require.NoError(t, perr)

		return nil
	}

	// Create and iterate an eval source.
	ctx, err := newTestPluginContext(t, program)
	require.NoError(t, err)

	iter, err := NewEvalSource(
		ctx, runInfo, nil, nil, EvalSourceOptions{}, nil, nil,
		NewProgramSource(ctx, runInfo, EvalSourceOptions{}, nil),
	).Iterate(t.Context(), providerSource)
	require.NoError(t, err)

	reads := 0
	for {
		event, err := iter.Next()
		require.NoError(t, err)
		if event == nil {
			break
		}

		read := event.(ReadResourceEvent)
		urn := newURN(read.Type(), read.Name(), read.Parent())
		read.Done(&ReadResult{
			State: pkgresource.NewState{
				Type:                    read.Type(),
				URN:                     urn,
				Custom:                  true,
				Delete:                  false,
				ID:                      read.ID(),
				Inputs:                  resource.ToResourcePropertyMap(read.Properties()),
				Outputs:                 resource.PropertyMap{},
				Parent:                  read.Parent(),
				Protect:                 false,
				Taint:                   false,
				External:                false,
				Dependencies:            read.Dependencies(),
				InitErrors:              nil,
				Provider:                read.Provider(),
				PropertyDependencies:    nil,
				PendingReplacement:      false,
				AdditionalSecretOutputs: nil,
				Aliases:                 nil,
				CustomTimeouts:          nil,
				ImportID:                "",
				RetainOnDelete:          false,
				DeletedWith:             "",
				ReplaceWith:             nil,
				Created:                 nil,
				HideDiff:                nil,
				Modified:                nil,
				SourcePosition:          "",
				StackTrace:              nil,
				IgnoreChanges:           nil,
				ReplaceOnChanges:        nil,
				ReplacementTrigger:      property.Value{},
				RefreshBeforeUpdate:     false,
				ViewOf:                  "",
				ResourceHooks:           nil,
				SnippetID:               "",
			}.Make(),
		})
		reads++
	}

	assert.Equal(t, expectedReads, reads)
	assert.Equal(t, expectedInvokes, int(invokes))
}

func TestReadInvokeDefaultProviders(t *testing.T) {
	t.Parallel()

	runInfo := &EvalRunInfo{
		ProjectRoot: "/",
		Pwd:         "/",
		Program:     ".",
		Proj: &workspace.Project{
			Name:    "test",
			Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
		},
		Target: &Target{Name: tokens.MustParseStackName("test")},
	}

	newURN := func(t tokens.Type, name string, parent resource.URN) resource.URN {
		var pt tokens.Type
		if parent != "" {
			pt = parent.Type()
		}
		return resource.NewURN(runInfo.Target.Name.Q(), runInfo.Proj.Name, pt, t, name)
	}

	invokes := int32(0)
	noopProvider := &deploytest.Provider{
		InvokeF: func(context.Context, plugin.InvokeRequest) (plugin.InvokeResponse, error) {
			atomic.AddInt32(&invokes, 1)
			return plugin.InvokeResponse{}, nil
		},
	}

	expectedReads, expectedInvokes := 3, 3
	program := func(_ plugin.RunInfo, resmon *deploytest.ResourceMonitor) error {
		// Perform some reads and invokes with default provider references.
		_, _, err := resmon.ReadResource("pkgA:m:typA", "resA", "id1", "", property.Map{}, "", "", "", nil, "", "")
		require.NoError(t, err)
		_, _, err = resmon.ReadResource("pkgA:m:typB", "resB", "id1", "", property.Map{}, "", "", "", nil, "", "")
		require.NoError(t, err)
		_, _, err = resmon.ReadResource("pkgC:m:typC", "resC", "id1", "", property.Map{}, "", "", "", nil, "", "")
		require.NoError(t, err)

		_, _, err = resmon.Invoke("pkgA:m:funcA", property.Map{}, "", "", "")
		require.NoError(t, err)
		_, _, err = resmon.Invoke("pkgA:m:funcB", property.Map{}, "", "", "")
		require.NoError(t, err)
		_, _, err = resmon.Invoke("pkgC:m:funcC", property.Map{}, "", "", "")
		require.NoError(t, err)

		return nil
	}

	// Create and iterate an eval source.
	ctx, err := newTestPluginContext(t, program)
	require.NoError(t, err)

	providerSource := &testProviderSource{providers: make(map[sdkproviders.Reference]plugin.Provider)}

	iter, err := NewEvalSource(
		ctx, runInfo, nil, nil, EvalSourceOptions{}, nil, nil,
		NewProgramSource(ctx, runInfo, EvalSourceOptions{}, nil),
	).Iterate(t.Context(), providerSource)
	require.NoError(t, err)

	reads, registers := 0, 0
	for {
		event, err := iter.Next()
		require.NoError(t, err)

		if event == nil {
			break
		}

		switch e := event.(type) {
		case RegisterResourceEvent:
			goal := e.Goal()
			urn, id := newURN(goal.Type, goal.Name, goal.Parent), resource.ID("id")

			assert.True(t, sdkproviders.IsProviderType(goal.Type))
			assert.Equal(t, "default", goal.Name)
			ref, err := sdkproviders.NewReference(urn, id)
			require.NoError(t, err)
			_, ok := providerSource.GetProvider(ref)
			assert.False(t, ok)
			providerSource.registerProvider(ref, noopProvider)

			var protect bool
			if goal.Protect != nil {
				protect = *goal.Protect
			}

			e.Done(&RegisterResult{
				State: pkgresource.NewState{
					Type:                    goal.Type,
					URN:                     urn,
					Custom:                  goal.Custom,
					Delete:                  false,
					ID:                      id,
					Inputs:                  resource.ToResourcePropertyMap(goal.Properties),
					Outputs:                 resource.PropertyMap{},
					Parent:                  goal.Parent,
					Protect:                 protect,
					Taint:                   false,
					External:                false,
					Dependencies:            goal.Dependencies,
					InitErrors:              nil,
					Provider:                goal.Provider,
					PropertyDependencies:    goal.PropertyDependencies,
					PendingReplacement:      false,
					AdditionalSecretOutputs: nil,
					Aliases:                 nil,
					CustomTimeouts:          nil,
					ImportID:                "",
					RetainOnDelete:          false,
					DeletedWith:             "",
					ReplaceWith:             nil,
					Created:                 nil,
					Modified:                nil,
					HideDiff:                nil,
					SourcePosition:          "",
					StackTrace:              nil,
					IgnoreChanges:           nil,
					ReplaceOnChanges:        nil,
					ReplacementTrigger:      property.Value{},
					RefreshBeforeUpdate:     false,
					ViewOf:                  "",
					ResourceHooks:           nil,
					SnippetID:               "",
				}.Make(),
			})
			registers++

		case ReadResourceEvent:
			urn := newURN(e.Type(), e.Name(), e.Parent())
			e.Done(&ReadResult{
				State: pkgresource.NewState{
					Type:                    e.Type(),
					URN:                     urn,
					Custom:                  true,
					Delete:                  false,
					ID:                      e.ID(),
					Inputs:                  resource.ToResourcePropertyMap(e.Properties()),
					Outputs:                 resource.PropertyMap{},
					Parent:                  e.Parent(),
					Protect:                 false,
					Taint:                   false,
					External:                false,
					Dependencies:            e.Dependencies(),
					InitErrors:              nil,
					Provider:                e.Provider(),
					PropertyDependencies:    nil,
					PendingReplacement:      false,
					AdditionalSecretOutputs: nil,
					Aliases:                 nil,
					CustomTimeouts:          nil,
					ImportID:                "",
					RetainOnDelete:          false,
					DeletedWith:             "",
					ReplaceWith:             nil,
					Created:                 nil,
					Modified:                nil,
					SourcePosition:          "",
					StackTrace:              nil,
					HideDiff:                nil,
					IgnoreChanges:           nil,
					ReplaceOnChanges:        nil,
					ReplacementTrigger:      property.Value{},
					RefreshBeforeUpdate:     false,
					ViewOf:                  "",
					ResourceHooks:           nil,
					SnippetID:               "",
				}.Make(),
			})
			reads++
		}
	}

	assert.Equal(t, len(providerSource.providers), registers)
	assert.Equal(t, expectedReads, reads)
	assert.Equal(t, expectedInvokes, int(invokes))
}

// Test that we can run operations with default providers disabled.
//
// We run against the matrix of
// - enabled  vs disabled
// - explicit vs default
//
// B exists as a sanity check, to ensure that we can still perform arbitrary
// operations that belong to other packages.
func TestDisableDefaultProviders(t *testing.T) {
	t.Parallel()

	type TT struct {
		disableDefault bool
		hasExplicit    bool
		expectFail     bool
	}
	cases := slice.Prealloc[TT](4)
	for _, disableDefault := range []bool{true, false} {
		for _, hasExplicit := range []bool{true, false} {
			cases = append(cases, TT{
				disableDefault: disableDefault,
				hasExplicit:    hasExplicit,
				expectFail:     disableDefault && !hasExplicit,
			})
		}
	}
	for _, tt := range cases {
		var name []string
		if tt.disableDefault {
			name = append(name, "disableDefault")
		}
		if tt.hasExplicit {
			name = append(name, "hasExplicit")
		}
		if tt.expectFail {
			name = append(name, "expectFail")
		}
		if len(name) == 0 {
			name = append(name, "vanilla")
		}

		t.Run(strings.Join(name, "+"), func(t *testing.T) {
			t.Parallel()

			runInfo := &EvalRunInfo{
				ProjectRoot: "/",
				Pwd:         "/",
				Program:     ".",
				Proj: &workspace.Project{
					Name:    "test",
					Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
				},
				Target: &Target{Name: tokens.MustParseStackName("test")},
			}
			if tt.disableDefault {
				disableDefaultProviders(runInfo, "pkgA")
			}

			newURN := func(t tokens.Type, name string, parent resource.URN) resource.URN {
				var pt tokens.Type
				if parent != "" {
					pt = parent.Type()
				}
				return resource.NewURN(runInfo.Target.Name.Q(), runInfo.Proj.Name, pt, t, name)
			}

			newProviderURN := func(pkg tokens.Package, name string, parent resource.URN) resource.URN {
				return newURN(sdkproviders.MakeProviderType(pkg), name, parent)
			}

			providerARef, err := sdkproviders.NewReference(newProviderURN("pkgA", "providerA", ""), "id1")
			require.NoError(t, err)
			providerBRef, err := sdkproviders.NewReference(newProviderURN("pkgB", "providerB", ""), "id2")
			require.NoError(t, err)

			expectedReads, expectedInvokes, expectedRegisters := 3, 3, 1
			reads, invokes, registers := 0, int32(0), 0

			if tt.expectFail {
				expectedReads--
				expectedInvokes--
			}
			if !tt.hasExplicit && !tt.disableDefault && !tt.expectFail {
				// The register is creating the default provider
				expectedRegisters++
			}

			noopProvider := &deploytest.Provider{
				InvokeF: func(context.Context, plugin.InvokeRequest) (plugin.InvokeResponse, error) {
					atomic.AddInt32(&invokes, 1)
					return plugin.InvokeResponse{}, nil
				},
			}

			providerSource := &testProviderSource{
				providers: map[sdkproviders.Reference]plugin.Provider{
					providerARef: noopProvider,
					providerBRef: noopProvider,
				},
				defaultProvider: noopProvider,
			}

			program := func(_ plugin.RunInfo, resmon *deploytest.ResourceMonitor) error {
				aErrorAssert := require.NoError
				if tt.expectFail {
					aErrorAssert = require.Error //nolint:forbidigo // pre-existing
				}
				var aPkgProvider string
				if tt.hasExplicit {
					aPkgProvider = providerARef.String()
				}
				// Perform some reads and invokes with explicit provider references.
				_, _, perr := resmon.ReadResource(
					"pkgA:m:typA", "resA", "id1", "", property.Map{}, aPkgProvider, "", "", nil, "", "")
				aErrorAssert(t, perr)
				_, _, perr = resmon.ReadResource(
					"pkgB:m:typB", "resB", "id1", "", property.Map{}, providerBRef.String(), "", "", nil, "", "")
				require.NoError(t, perr)
				_, _, perr = resmon.ReadResource("pkgC:m:typC", "resC", "id1", "", property.Map{}, "", "", "", nil, "", "")
				require.NoError(t, perr)

				_, _, perr = resmon.Invoke("pkgA:m:funcA", property.Map{}, aPkgProvider, "", "")
				aErrorAssert(t, perr)
				_, _, perr = resmon.Invoke("pkgB:m:funcB", property.Map{}, providerBRef.String(), "", "")
				require.NoError(t, perr)
				_, _, perr = resmon.Invoke("pkgC:m:funcC", property.Map{}, "", "", "")
				require.NoError(t, perr)

				return nil
			}

			// Create and iterate an eval source.
			ctx, err := newTestPluginContext(t, program)
			require.NoError(t, err)

			iter, err := NewEvalSource(
				ctx, runInfo, nil, nil, EvalSourceOptions{}, nil, nil,
				NewProgramSource(ctx, runInfo, EvalSourceOptions{}, nil),
			).Iterate(t.Context(), providerSource)
			require.NoError(t, err)

			for {
				event, err := iter.Next()
				require.NoError(t, err)
				if event == nil {
					break
				}
				switch event := event.(type) {
				case ReadResourceEvent:
					urn := newURN(event.Type(), event.Name(), event.Parent())
					event.Done(&ReadResult{
						State: pkgresource.NewState{
							Type:                    event.Type(),
							URN:                     urn,
							Custom:                  true,
							Delete:                  false,
							ID:                      event.ID(),
							Inputs:                  resource.ToResourcePropertyMap(event.Properties()),
							Outputs:                 resource.PropertyMap{},
							Parent:                  event.Parent(),
							Protect:                 false,
							Taint:                   false,
							External:                false,
							Dependencies:            event.Dependencies(),
							InitErrors:              nil,
							Provider:                event.Provider(),
							PropertyDependencies:    nil,
							PendingReplacement:      false,
							AdditionalSecretOutputs: nil,
							Aliases:                 nil,
							CustomTimeouts:          nil,
							ImportID:                "",
							RetainOnDelete:          false,
							DeletedWith:             "",
							ReplaceWith:             nil,
							Created:                 nil,
							Modified:                nil,
							SourcePosition:          "",
							HideDiff:                nil,
							StackTrace:              nil,
							IgnoreChanges:           nil,
							ReplaceOnChanges:        nil,
							ReplacementTrigger:      property.Value{},
							RefreshBeforeUpdate:     false,
							ViewOf:                  "",
							ResourceHooks:           nil,
							SnippetID:               "",
						}.Make(),
					})
					reads++
				case RegisterResourceEvent:
					urn := newURN(event.Goal().Type, event.Goal().Name, event.Goal().Parent)
					event.Done(&RegisterResult{
						State: pkgresource.NewState{
							Type:                    event.Goal().Type,
							URN:                     urn,
							Custom:                  true,
							Delete:                  false,
							ID:                      "id",
							Inputs:                  resource.ToResourcePropertyMap(event.Goal().Properties),
							Outputs:                 resource.PropertyMap{},
							Parent:                  event.Goal().Parent,
							Protect:                 false,
							Taint:                   false,
							External:                false,
							Dependencies:            event.Goal().Dependencies,
							InitErrors:              nil,
							Provider:                event.Goal().Provider,
							PropertyDependencies:    nil,
							PendingReplacement:      false,
							AdditionalSecretOutputs: nil,
							Aliases:                 nil,
							CustomTimeouts:          nil,
							ImportID:                "",
							RetainOnDelete:          false,
							DeletedWith:             "",
							ReplaceWith:             nil,
							Created:                 nil,
							Modified:                nil,
							SourcePosition:          "",
							StackTrace:              nil,
							HideDiff:                nil,
							IgnoreChanges:           nil,
							ReplaceOnChanges:        nil,
							ReplacementTrigger:      property.Value{},
							RefreshBeforeUpdate:     false,
							ViewOf:                  "",
							ResourceHooks:           nil,
							SnippetID:               "",
						}.Make(),
					})
					registers++
				default:
					panic(event)
				}
			}

			assert.Equalf(t, expectedReads, reads, "Reads")
			assert.Equalf(t, expectedInvokes, int(invokes), "Invokes")
			assert.Equalf(t, expectedRegisters, registers, "Registers")
		})
	}
}

// Validates that a resource monitor appropriately propagates
// resource options from a RegisterResourceRequest to a Construct call
// for the remote component resource (MLC).
func TestResouceMonitor_remoteComponentResourceOptions(t *testing.T) {
	t.Parallel()

	// Helper to keep a some test cases simple.
	// Takes a pointer to a container (slice or map)
	// and sets it to nil if it's empty.
	nilIfEmpty := func(s any) {
		// The code below is roughly equivalent to:
		//      if len(*s) == 0 {
		//              *s = nil
		//      }
		v := reflect.ValueOf(s) // *T for some T = []T or map[T]*
		v = v.Elem()            // *T -> T
		if v.Len() == 0 {
			// Zero value of a slice or map is nil.
			v.Set(reflect.Zero(v.Type()))
		}
	}

	runInfo := &EvalRunInfo{
		ProjectRoot: "/",
		Pwd:         "/",
		Program:     ".",
		Proj: &workspace.Project{
			Name:    "test",
			Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
		},
		Target: &Target{Name: tokens.MustParseStackName("test")},
	}

	newURN := func(t tokens.Type, name string, parent resource.URN) resource.URN {
		var pt tokens.Type
		if parent != "" {
			pt = parent.Type()
		}
		return resource.NewURN(runInfo.Target.Name.Q(), runInfo.Proj.Name, pt, t, name)
	}

	// Used when we need a *bool.
	trueValue, falseValue := true, false

	tests := []struct {
		desc string
		give deploytest.ResourceOptions
		want plugin.ConstructOptions
	}{
		{
			desc: "AdditionalSecretOutputs",
			give: deploytest.ResourceOptions{
				AdditionalSecretOutputs: []resource.PropertyKey{"foo"},
			},
			want: plugin.ConstructOptions{
				AdditionalSecretOutputs: []string{"foo"},
			},
		},
		{
			desc: "CustomTimeouts/Create",
			give: deploytest.ResourceOptions{
				CustomTimeouts: &resource.CustomTimeouts{Create: 5},
			},
			want: plugin.ConstructOptions{
				CustomTimeouts: &plugin.CustomTimeouts{Create: "5s"},
			},
		},
		{
			desc: "CustomTimeouts/Update",
			give: deploytest.ResourceOptions{
				CustomTimeouts: &resource.CustomTimeouts{Update: 1},
			},
			want: plugin.ConstructOptions{
				CustomTimeouts: &plugin.CustomTimeouts{Update: "1s"},
			},
		},
		{
			desc: "CustomTimeouts/Delete",
			give: deploytest.ResourceOptions{
				CustomTimeouts: &resource.CustomTimeouts{Delete: 3},
			},
			want: plugin.ConstructOptions{
				CustomTimeouts: &plugin.CustomTimeouts{Delete: "3s"},
			},
		},
		{
			desc: "CustomTimeouts/Read",
			give: deploytest.ResourceOptions{
				CustomTimeouts: &resource.CustomTimeouts{Read: 2},
			},
			want: plugin.ConstructOptions{
				CustomTimeouts: &plugin.CustomTimeouts{Read: "2s"},
			},
		},
		{
			desc: "DeleteBeforeReplace/true",
			give: deploytest.ResourceOptions{
				DeleteBeforeReplace: &trueValue,
			},
			want: plugin.ConstructOptions{
				DeleteBeforeReplace: &trueValue,
			},
		},
		{
			desc: "DeleteBeforeReplace/false",
			give: deploytest.ResourceOptions{
				DeleteBeforeReplace: &falseValue,
			},
			want: plugin.ConstructOptions{
				DeleteBeforeReplace: &falseValue,
			},
		},
		{
			desc: "DeletedWith",
			give: deploytest.ResourceOptions{
				DeletedWith: newURN("pkgA:m:typB", "resB", ""),
			},
			want: plugin.ConstructOptions{
				DeletedWith: newURN("pkgA:m:typB", "resB", ""),
			},
		},
		{
			desc: "IgnoreChanges",
			give: deploytest.ResourceOptions{
				IgnoreChanges: []string{"foo"},
			},
			want: plugin.ConstructOptions{
				IgnoreChanges: []string{"foo"},
			},
		},
		{
			desc: "Protect",
			give: deploytest.ResourceOptions{
				Protect: &trueValue,
			},
			want: plugin.ConstructOptions{
				Protect: &trueValue,
			},
		},
		{
			desc: "ReplaceOnChanges",
			give: deploytest.ResourceOptions{
				ReplaceOnChanges: []string{"foo"},
			},
			want: plugin.ConstructOptions{
				ReplaceOnChanges: []string{"foo"},
			},
		},
		{
			desc: "RetainOnDelete",
			give: deploytest.ResourceOptions{
				RetainOnDelete: &trueValue,
			},
			want: plugin.ConstructOptions{
				RetainOnDelete: &trueValue,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			t.Parallel()

			give := tt.give
			give.Remote = true
			program := func(_ plugin.RunInfo, resmon *deploytest.ResourceMonitor) error {
				_, err := resmon.RegisterResource("pkgA:m:typA", "resA", false, give)
				require.NoError(t, err, "register resource")
				return nil
			}
			pluginCtx, err := newTestPluginContext(t, program)
			require.NoError(t, err, "build plugin context")

			evalSource := NewEvalSource(pluginCtx, runInfo, nil, nil, EvalSourceOptions{}, nil, nil,
				NewProgramSource(pluginCtx, runInfo, EvalSourceOptions{}, nil))
			defer func() {
				require.NoError(t, evalSource.Close(), "close eval source")
			}()

			var got plugin.ConstructOptions
			provider := &deploytest.Provider{
				ConstructF: func(
					_ context.Context,
					req plugin.ConstructRequest,
					monitor *deploytest.ResourceMonitor,
				) (plugin.ConstructResponse, error) {
					// To keep test cases above simple,
					// nil out properties that are empty when unset.
					nilIfEmpty(&req.Options.Aliases)
					nilIfEmpty(&req.Options.Dependencies)
					nilIfEmpty(&req.Options.PropertyDependencies)
					nilIfEmpty(&req.Options.Providers)
					nilIfEmpty(&req.Options.ReplaceWith)

					got = req.Options
					return plugin.ConstructResponse{
						URN: newURN(req.Type, req.Name, req.Parent),
					}, nil
				},
			}

			ctx := t.Context()
			iter, res := evalSource.Iterate(ctx, &testProviderSource{defaultProvider: provider})
			require.Nil(t, res, "iterate eval source")

			for ev, res := iter.Next(); ev != nil; ev, res = iter.Next() {
				require.Nil(t, res, "iterate eval source")
				switch ev := ev.(type) {
				case RegisterResourceEvent:
					goal := ev.Goal()
					id := goal.ID
					if id == "" {
						id = "id"
					}
					ev.Done(&RegisterResult{
						State: &pkgresource.State{
							Type:         goal.Type,
							URN:          newURN(goal.Type, goal.Name, goal.Parent),
							Custom:       goal.Custom,
							ID:           id,
							Inputs:       resource.ToResourcePropertyMap(goal.Properties),
							Parent:       goal.Parent,
							Dependencies: goal.Dependencies,
							Provider:     goal.Provider,
						},
					})
				default:
					require.FailNowf(t, "unexpected event", "%#v", ev)
				}
			}

			require.NotNil(t, got, "Provider.Construct was not called")
			assert.Equal(t, tt.want, got, "Provider.Construct options")
		})
	}
}

// TODO[pulumi/pulumi#2753]: We should re-enable these tests (and fix them up as needed) once we have a solution
// for #2753.
// func TestReadResourceAndInvokeVersion(t *testing.T) {
// 	runInfo := &EvalRunInfo{
//      ProjectRoot: "/",
// 		Pwd:         "/",
// 		Program:     ".",
// 		Proj:   &workspace.Project{Name: "test"},
// 		Target: &Target{Name: "test"},
// 	}

// 	newURN := func(t tokens.Type, name string, parent resource.URN) resource.URN {
// 		var pt tokens.Type
// 		if parent != "" {
// 			pt = parent.Type()
// 		}
// 		return resource.NewURN(runInfo.Target.Name, runInfo.Proj.Name, pt, t, tokens.QName(name))
// 	}

// 	invokes := int32(0)
// 	noopProvider := &deploytest.Provider{
// 		InvokeF: func(tokens.ModuleMember, resource.PropertyMap) (resource.PropertyMap, []plugin.CheckFailure, error) {
// 			atomic.AddInt32(&invokes, 1)
// 			return resource.PropertyMap{}, nil, nil
// 		},
// 	}

// 	// This program is designed to trigger the instantiation of two default providers:
// 	//  1. Provider pkgA, version 0.18.0
// 	//  2. Provider pkgC, version 0.18.0
// 	program := func(_ plugin.RunInfo, resmon *deploytest.ResourceMonitor) error {
// 		// Triggers pkgA, v0.18.0.
// 		_, _, err := resmon.ReadResource("pkgA:m:typA", "resA", "id1", "", property.Map{}, "", "0.18.0")
// 		require.NoError(t, err)
// 		// Uses pkgA's already-instantiated provider.
// 		_, _, err = resmon.ReadResource("pkgA:m:typB", "resB", "id1", "", property.Map{}, "", "0.18.0")
// 		require.NoError(t, err)

// 		// Triggers pkgC, v0.18.0.
// 		_, _, err = resmon.ReadResource("pkgC:m:typC", "resC", "id1", "", property.Map{}, "", "0.18.0")
// 		require.NoError(t, err)

// 		// Uses pkgA and pkgC's already-instantiated provider.
// 		_, _, err = resmon.Invoke("pkgA:m:funcA", property.Map{}, "", "0.18.0")
// 		require.NoError(t, err)
// 		_, _, err = resmon.Invoke("pkgA:m:funcB", property.Map{}, "", "0.18.0")
// 		require.NoError(t, err)
// 		_, _, err = resmon.Invoke("pkgC:m:funcC", property.Map{}, "", "0.18.0")
// 		require.NoError(t, err)

// 		return nil
// 	}

// 	ctx, err := newTestPluginContext(program)
// 	require.NoError(t, err)

// 	providerSource := &testProviderSource{providers: make(map[sdkproviders.Reference]plugin.Provider)}

// 	iter, err := NewEvalSource(ctx, runInfo, nil, false).Iterate(context.Background(), Options{}, providerSource)
// 	require.NoError(t, err)
// 	registrations, reads := 0, 0
// 	for {
// 		event, err := iter.Next()
// 		require.NoError(t, err)

// 		if event == nil {
// 			break
// 		}

// 		switch e := event.(type) {
// 		case RegisterResourceEvent:
// 			goal := e.Goal()
// 			urn, id := newURN(goal.Type, goal.Name, goal.Parent), resource.ID("id")

// 			assert.True(t, sdkproviders.IsProviderType(goal.Type))
// 			// The name of the provider resource is derived from the version requested.
// 			assert.Equal(t, "default_0_18_0", goal.Name)
// 			ref, err := sdkproviders.NewReference(urn, id)
// 			require.NoError(t, err)
// 			_, ok := providerSource.GetProvider(ref)
// 			assert.False(t, ok)
// 			providerSource.registerProvider(ref, noopProvider)

// 			e.Done(&RegisterResult{
// 				State: pkgresource.NewState(goal.Type, urn, goal.Custom, false, id, goal.Properties, resource.PropertyMap{},
// 					goal.Parent, goal.Protect, false, goal.Dependencies, nil, goal.Provider, goal.PropertyDependencies,
// 					false, nil),
// 			})
// 			registrations++

// 		case ReadResourceEvent:
// 			urn := newURN(e.Type(), string(e.Name()), e.Parent())
// 			e.Done(&ReadResult{
// 				State: pkgresource.NewState(e.Type(), urn, true, false, e.ID(), e.Properties(),
// 					resource.PropertyMap{}, e.Parent(), false, false, e.Dependencies(), nil, e.Provider(), nil, false,
// 					nil),
// 			})
// 			reads++
// 		}
// 	}

// 	assert.Equal(t, 2, registrations)
// 	assert.Equal(t, 3, reads)
// 	assert.Equal(t, int32(3), invokes)
// }

// func TestRegisterResourceWithVersion(t *testing.T) {
// 	runInfo := &EvalRunInfo{
// 		Proj:   &workspace.Project{Name: "test"},
// 		Target: &Target{Name: "test"},
// 	}

// 	newURN := func(t tokens.Type, name string, parent resource.URN) resource.URN {
// 		var pt tokens.Type
// 		if parent != "" {
// 			pt = parent.Type()
// 		}
// 		return resource.NewURN(runInfo.Target.Name, runInfo.Proj.Name, pt, t, tokens.QName(name))
// 	}

// 	noopProvider := &deploytest.Provider{}

// 	// This program is designed to trigger the instantiation of two default providers:
// 	//  1. Provider pkgA, version 0.18.0
// 	//  2. Provider pkgC, version 0.18.0
// 	program := func(_ plugin.RunInfo, resmon *deploytest.ResourceMonitor) error {
// 		// Triggers pkgA, v0.18.1.
// 		_, err := resmon.RegisterResource("pkgA:m:typA", "resA", true, "", false, nil, "",
// 			resource.PropertyMap{}, nil, false, "0.18.1", nil)
// 		require.NoError(t, err)

// 		// Re-uses pkgA's already-instantiated provider.
// 		_, err = resmon.RegisterResource("pkgA:m:typA", "resB", true, "", false, nil, "",
// 			resource.PropertyMap{}, nil, false, "0.18.1", nil)
// 		require.NoError(t, err)

// 		// Triggers pkgA, v0.18.2
// 		_, err = resmon.RegisterResource("pkgA:m:typA", "resB", true, "", false, nil, "",
// 			resource.PropertyMap{}, nil, false, "0.18.2", nil)
// 		require.NoError(t, err)
// 		return nil
// 	}

// 	ctx, err := newTestPluginContext(program)
// 	require.NoError(t, err)

// 	providerSource := &testProviderSource{providers: make(map[sdkproviders.Reference]plugin.Provider)}

// 	iter, err := NewEvalSource(ctx, runInfo, nil, false).Iterate(context.Background(), Options{}, providerSource)
// 	require.NoError(t, err)
// 	registered181, registered182 := false, false
// 	for {
// 		event, err := iter.Next()
// 		require.NoError(t, err)

// 		if event == nil {
// 			break
// 		}

// 		switch e := event.(type) {
// 		case RegisterResourceEvent:
// 			goal := e.Goal()
// 			urn, id := newURN(goal.Type, goal.Name, goal.Parent), resource.ID("id")

// 			if sdkproviders.IsProviderType(goal.Type) {
// 				switch goal.Name {
// 				case "default_0_18_1":
// 					assert.False(t, registered181)
// 					registered181 = true
// 				case "default_0_18_2":
// 					assert.False(t, registered182)
// 					registered182 = true
// 				}

// 				ref, err := sdkproviders.NewReference(urn, id)
// 				require.NoError(t, err)
// 				_, ok := providerSource.GetProvider(ref)
// 				assert.False(t, ok)
// 				providerSource.registerProvider(ref, noopProvider)
// 			}

// 			e.Done(&RegisterResult{
// 				State: pkgresource.NewState(goal.Type, urn, goal.Custom, false, id, goal.Properties, resource.PropertyMap{},
// 					goal.Parent, goal.Protect, false, goal.Dependencies, nil, goal.Provider, goal.PropertyDependencies,
// 					false, nil),
// 			})
// 		}
// 	}

// 	assert.True(t, registered181)
// 	assert.True(t, registered182)
// }

func TestResourceInheritsOptionsFromParent(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name              string
		parentDeletedWith resource.URN
		childDeletedWith  resource.URN
		wantDeletedWith   resource.URN
	}{
		{
			// Children missing DeletedWith should inherit DeletedWith
			name:              "inherit",
			parentDeletedWith: "parent-deleted-with",
			childDeletedWith:  "",
			wantDeletedWith:   "parent-deleted-with",
		},
		{
			// Children with DeletedWith should not inherit DeletedWith
			name:              "override",
			parentDeletedWith: "parent-deleted-with",
			childDeletedWith:  "this-value-is-set-and-should-not-change",
			wantDeletedWith:   "this-value-is-set-and-should-not-change",
		},
		{
			// Children with DeletedWith should not inherit empty DeletedWith.
			name:              "keep",
			parentDeletedWith: "",
			childDeletedWith:  "this-value-is-set-and-should-not-change",
			wantDeletedWith:   "this-value-is-set-and-should-not-change",
		},
	}

	for _, tt := range tests {
		test := tt
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			parentURN := resource.NewURN("a", "proj", "d:e:f", "a:b:c", "parent")
			parentGoal := &pkgresource.Goal{
				Parent:      "",
				Type:        parentURN.Type(),
				DeletedWith: test.parentDeletedWith,
			}

			childURN := resource.NewURN("a", "proj", "d:e:f", "a:b:c", "child")
			request := &pulumirpc.RegisterResourceRequest{
				Parent:      string(parentURN),
				Type:        string(childURN.Type()),
				Name:        childURN.Name(),
				DeletedWith: string(test.childDeletedWith),
			}

			inheritFromParent(request, *parentGoal)

			assert.Equal(t, string(test.wantDeletedWith), request.DeletedWith)
		})
	}
}

func TestRequestFromNodeJS(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	newContext := func(md map[string]string) context.Context {
		return metadata.NewIncomingContext(ctx, metadata.New(md))
	}

	tests := []struct {
		name     string
		ctx      context.Context
		expected bool
	}{
		{
			name:     "no metadata",
			ctx:      ctx,
			expected: false,
		},
		{
			name:     "empty metadata",
			ctx:      newContext(map[string]string{}),
			expected: false,
		},
		{
			name:     "user-agent foo/1.0",
			ctx:      newContext(map[string]string{"user-agent": "foo/1.0"}),
			expected: false,
		},
		{
			name:     "user-agent grpc-node-js/1.8.15",
			ctx:      newContext(map[string]string{"user-agent": "grpc-node-js/1.8.15"}),
			expected: true,
		},
		{
			name:     "pulumi-runtime foo",
			ctx:      newContext(map[string]string{"pulumi-runtime": "foo"}),
			expected: false,
		},
		{
			name:     "pulumi-runtime nodejs",
			ctx:      newContext(map[string]string{"pulumi-runtime": "nodejs"}),
			expected: true,
		},
		{
			// Always respect the value of pulumi-runtime, regardless of the user-agent.
			name: "user-agent grpc-go/1.54.0, pulumi-runtime nodejs",
			ctx: newContext(map[string]string{
				"user-agent":     "grpc-go/1.54.0",
				"pulumi-runtime": "nodejs",
			}),
			expected: true,
		},
		{
			name: "user-agent grpc-node-js/1.8.15, pulumi-runtime python",
			ctx: newContext(map[string]string{
				"user-agent":     "grpc-node-js/1.8.15",
				"pulumi-runtime": "python",
			}),
			expected: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			actual := requestFromNodeJS(tt.ctx)
			assert.Equal(t, tt.expected, actual)
		})
	}
}

func TestTransformAliasForNodeJSCompat(t *testing.T) {
	t.Parallel()

	makeAlias := func(parent *string, noParent *bool, name string) *pulumirpc.Alias {
		spec := &pulumirpc.Alias_Spec{
			Name: name,
		}
		if parent != nil {
			spec.Parent = &pulumirpc.Alias_Spec_ParentUrn{ParentUrn: *parent}
		}
		if noParent != nil {
			spec.Parent = &pulumirpc.Alias_Spec_NoParent{NoParent: *noParent}
		}

		return &pulumirpc.Alias{
			Alias: &pulumirpc.Alias_Spec_{
				Spec: spec,
			},
		}
	}

	tests := []struct {
		name     string
		input    *pulumirpc.Alias
		expected *pulumirpc.Alias
	}{
		{
			name:     `{Parent: "", NoParent: true} (transformed)`,
			input:    makeAlias(nil, new(true), ""),
			expected: makeAlias(nil, nil, ""),
		},
		{
			name:     `{Parent: "", NoParent: false} (transformed)`,
			input:    makeAlias(new(""), nil, ""),
			expected: makeAlias(nil, new(true), ""),
		},
		{
			name:     `{Parent: "", NoParent: false, Name: "name"} (transformed)`,
			input:    makeAlias(new(""), nil, "name"),
			expected: makeAlias(nil, new(true), "name"),
		},
		{
			name:     `{Parent: "", NoParent: true, Name: "name"} (transformed)`,
			input:    makeAlias(nil, new(true), "name"),
			expected: makeAlias(nil, nil, "name"),
		},
		{
			name:     `{Parent: "foo", NoParent: false} (no transform)`,
			input:    makeAlias(new("foo"), nil, ""),
			expected: makeAlias(new("foo"), nil, ""),
		},
		{
			name:     `{Parent: "foo", NoParent: false, Name: "name"} (no transform)`,
			input:    makeAlias(new("foo"), nil, "name"),
			expected: makeAlias(new("foo"), nil, "name"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			actual := transformAliasForNodeJSCompat(tt.input)
			assert.Equal(t, tt.expected, actual)
		})
	}
}

type providerSourceMock struct {
	Provider plugin.Provider
}

func (ps *providerSourceMock) GetProvider(ref sdkproviders.Reference) (plugin.Provider, bool) {
	return ps.Provider, ps.Provider != nil
}

func (ps *providerSourceMock) ParameterizeExtension(
	context.Context, sdkproviders.Reference, apitype.ExtensionRef, apitype.Extension,
) error {
	return errors.New("providerSourceMock does not support extensions")
}

var _ ProviderSource = (*providerSourceMock)(nil)

type decrypterMock struct {
	DecryptValueF func(
		ctx context.Context, ciphertext string) (string, error)
	BatchDecryptF func(
		ctx context.Context, ciphertexts []string) ([]string, error)
}

var _ config.Decrypter = (*decrypterMock)(nil)

func (d *decrypterMock) DecryptValue(ctx context.Context, ciphertext string) (string, error) {
	if d.DecryptValueF != nil {
		return d.DecryptValueF(ctx, ciphertext)
	}
	panic("unimplemented")
}

func (d *decrypterMock) BatchDecrypt(ctx context.Context, ciphertexts []string) ([]string, error) {
	if d.BatchDecryptF != nil {
		return d.BatchDecryptF(ctx, ciphertexts)
	}
	panic("unimplemented")
}

func TestEvalSource(t *testing.T) {
	t.Parallel()

	t.Run("Stack", func(t *testing.T) {
		t.Parallel()
		src := &evalSource{
			runinfo: &EvalRunInfo{
				Target: &Target{
					Name: tokens.MustParseStackName("target-name"),
				},
			},
		}
		assert.Equal(t, tokens.MustParseStackName("target-name"), src.Stack())
	})
	t.Run("Iterate", func(t *testing.T) {
		t.Parallel()
		t.Run("config decrypt value error", func(t *testing.T) {
			t.Parallel()
			var decrypterCalled bool
			src := &evalSource{
				plugctx: &plugin.Context{
					Diag: &deploytest.NoopSink{},
				},

				runinfo: &EvalRunInfo{
					ProjectRoot: "/",
					Pwd:         "/",
					Program:     ".",
					Proj: &workspace.Project{
						Name:    "proj",
						Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
					},
					Target: &Target{
						Name: tokens.MustParseStackName("target-name"),
						Config: config.Map{
							config.MustMakeKey("test", "secret"): config.NewSecureValue("secret"),
						},
						Decrypter: &decrypterMock{
							DecryptValueF: func(ctx context.Context, ciphertext string) (string, error) {
								decrypterCalled = true
								return "", errors.New("expected fail")
							},
							BatchDecryptF: func(ctx context.Context, ciphertexts []string) ([]string, error) {
								decrypterCalled = true
								return nil, errors.New("expected fail")
							},
						},
					},
				},
			}
			_, err := src.Iterate(t.Context(), &providerSourceMock{})
			assert.ErrorContains(t, err, "failed to decrypt config")
			assert.True(t, decrypterCalled)
		})
	})
}

func TestResmonCancel(t *testing.T) {
	t.Parallel()
	done := make(chan error)
	waitForShutdownChan := make(chan struct{}, 1)
	programComplete := &promise.CompletionSource[struct{}]{}

	rm := &resmon{
		cancel:              make(chan bool),
		done:                done,
		waitForShutdownChan: waitForShutdownChan,
		programComplete:     programComplete.Promise(),
	}
	err := errors.New("my error")

	go func() {
		// This ensures that cancel doesn't hang.
		programComplete.Reject(err) // Signal from the program to resmon that it completed with the error.
		done <- nil                 // Signal from the GRPC server to resmon that it is done.
	}()

	// Cancel always returns nil or a joinErrors.
	assert.Equal(t, errors.Join(err), rm.Cancel(t.Context()))
}

func TestRegisterPackageSameExtensionThreeTimesDoesNotDeadlock(t *testing.T) {
	t.Parallel()

	rm := &resmon{
		packageRefMap:   map[string]providers.ProviderRequest{},
		extensionRefMap: map[string]extensionRef{},
	}
	req := &pulumirpc.RegisterPackageRequest{
		Name:    "pkgA",
		Version: "1.0.0",
		Extension: &pulumirpc.Parameterization{
			Name:    "pkgA-ext",
			Version: "1.0.0",
			Value:   []byte("extension-value"),
		},
	}

	type result struct {
		refs []string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		refs := make([]string, 0, 3)
		for range 3 {
			resp, err := rm.RegisterPackage(t.Context(), req)
			if err != nil {
				done <- result{err: err}
				return
			}
			refs = append(refs, resp.Ref)
		}
		done <- result{refs: refs}
	}()

	select {
	case res := <-done:
		require.NoError(t, res.err)
		require.Len(t, res.refs, 3)
		assert.Equal(t, res.refs[0], res.refs[1])
		assert.Equal(t, res.refs[0], res.refs[2])
	case <-time.After(2 * time.Second):
		require.FailNow(t, "RegisterPackage deadlocked when registering the same extension package three times")
	}
}

func TestGetDeploymentInfo(t *testing.T) {
	t.Parallel()

	plugctx, err := plugin.NewContext(t.Context(),
		&deploytest.NoopSink{}, &deploytest.NoopSink{},
		deploytest.NewPluginHostF(nil, nil, nil, nil, nil)(),
		nil, "", nil, false, nil, nil)
	require.NoError(t, err)

	plainKey := config.MustMakeKey("test", "region")
	secretKey := config.MustMakeKey("test", "apiKey")
	cfg := map[config.Key]string{
		plainKey:  "us-west-2",
		secretKey: "super-secret",
	}
	secretKeys := []config.Key{secretKey}
	programComplete := &promise.CompletionSource[struct{}]{}
	programComplete.Fulfill(struct{}{})

	mon, err := newResourceMonitor(&evalSource{
		plugctx: plugctx,
		runinfo: &EvalRunInfo{
			ProjectRoot: "/",
			Pwd:         "/",
			Program:     ".",
			Proj: &workspace.Project{
				Name:    "proj",
				Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
			},
			Target: &Target{
				Name:         tokens.MustParseStackName("dev"),
				Organization: tokens.Name("acme"),
			},
		},
		opts: EvalSourceOptions{
			DryRun:                    true,
			Parallel:                  17,
			DisableOutputValues:       true,
			DisableResourceReferences: false,
			SupportsStateMigrations:   true,
		},
	}, &providerSourceMock{}, nil, nil, nil, nil, programComplete.Promise(), cfg, secretKeys,
		opentracing.SpanFromContext(t.Context()))
	require.NoError(t, err)

	conn, err := grpc.NewClient(mon.Address(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, conn.Close())
	})

	client := pulumirpc.NewResourceMonitorClient(conn)
	info, err := client.GetDeploymentInfo(t.Context(), &emptypb.Empty{})
	require.NoError(t, err)

	assert.Equal(t, "proj", info.GetProject())
	assert.Equal(t, "dev", info.GetStack())
	assert.Equal(t, "acme", info.GetOrganization())
	assert.Equal(t, true, info.GetDryRun())
	assert.Equal(t, int32(17), info.GetParallel())
	assert.Equal(t, map[string]string{
		plainKey.String():  "us-west-2",
		secretKey.String(): "super-secret",
	}, info.GetConfig())
	assert.Equal(t, []string{secretKey.String()}, info.GetConfigSecretKeys())

	features := info.GetSupportedFeatures()
	assert.NotEmpty(t, features)
	assert.Contains(t, features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_SECRETS)
	assert.Contains(t, features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_RESOURCE_REFERENCES)
	assert.NotContains(t, features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_OUTPUT_VALUES)
	assert.Contains(t, features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_INVOKE_DEPENDS_ON)
	assert.Contains(t, features, pulumirpc.ResourceMonitorFeature_RESOURCE_MONITOR_FEATURE_STATE_MIGRATIONS)
}

func TestSourceEvalServeOptions(t *testing.T) {
	t.Parallel()
	require.Len(
		t,
		sourceEvalServeOptions(nil, opentracing.SpanFromContext(t.Context()), nil, "" /* logFile */),
		2,
	)

	require.Len(
		t,
		sourceEvalServeOptions(&plugin.Context{
			DebugTraceMutex: &sync.Mutex{},
		}, opentracing.SpanFromContext(t.Context()), nil, "logFile.log"),
		4,
	)
}

func TestEvalSourceIterator(t *testing.T) {
	t.Parallel()
	t.Run("Next", func(t *testing.T) {
		t.Parallel()
		t.Run("iter.done", func(t *testing.T) {
			t.Parallel()
			iter := &evalSourceIterator{
				done: true,
			}
			evt, err := iter.Next()
			assert.Nil(t, evt)
			require.NoError(t, err)
		})
	})
	t.Run("Abort", func(t *testing.T) {
		t.Parallel()
		abortChan := make(chan bool)
		iter := &evalSourceIterator{
			mon: &resmon{
				abortChan: abortChan,
			},
		}
		go func() {
			abortChan <- true
		}()
		evt, err := iter.Next()
		assert.ErrorContains(t, err, "EvalSourceIterator aborted")
		assert.Nil(t, evt)

		evt, err = iter.Next()
		assert.ErrorContains(t, err, "EvalSourceIterator aborted")
		assert.Nil(t, evt)
	})
}

func TestParseSourcePositionAbsoluteFileURI(t *testing.T) {
	t.Parallel()

	root := "/app"
	uri := "file:///app/my%20program.ts"
	if runtime.GOOS == "windows" {
		root = `C:\app`
		uri = "file:///C:/app/my%20program.ts"
	}
	positions := newSourcePositions(root)
	position, err := positions.parseSourcePosition(&pulumirpc.SourcePosition{
		Uri: uri, Line: 12, Column: 3,
	})
	require.NoError(t, err)
	assert.Equal(t, "project:///my%20program.ts#12,3", position)
}

func TestParseSourcePositionSymlinkedProjectRoot(t *testing.T) {
	t.Parallel()

	projectRoot, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	alias := filepath.Join(t.TempDir(), "project")
	err = os.Symlink(projectRoot, alias)
	if err != nil && runtime.GOOS == "windows" {
		t.Skipf("symlinks unavailable: %v", err)
	}
	require.NoError(t, err)

	positions := newSourcePositions(alias)
	for _, root := range []string{alias, projectRoot} {
		filename := filepath.ToSlash(filepath.Join(root, "main.go"))
		uri := (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filename, "/")}).String()
		position, err := positions.parseSourcePosition(&pulumirpc.SourcePosition{Uri: uri, Line: 12})
		require.NoError(t, err)
		assert.Equal(t, "project:///main.go#12", position, "source path %s", filename)
	}
}

func TestParseSourcePosition(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name        string
		input       *pulumirpc.SourcePosition
		expected    string
		errContains string
	}{
		{
			name:        "NilInput",
			input:       nil,
			expected:    "",
			errContains: "",
		},
		{
			name:        "InvalidLine",
			input:       &pulumirpc.SourcePosition{Line: -1},
			expected:    "",
			errContains: "invalid line number -1",
		},
		{
			name:        "InvalidColumn",
			input:       &pulumirpc.SourcePosition{Line: 1, Column: -1},
			expected:    "",
			errContains: "invalid column number -1",
		},
		{
			name:        "InvalidURI",
			input:       &pulumirpc.SourcePosition{Line: 1, Column: 1, Uri: ":invalid-uri:"},
			expected:    "",
			errContains: `parse ":invalid-uri:": missing protocol scheme`,
		},
		{
			name:        "UnrecognizedScheme",
			input:       &pulumirpc.SourcePosition{Line: 1, Column: 1, Uri: "http://example.com/file.txt"},
			expected:    "",
			errContains: "unrecognized scheme \"http\"",
		},
		{
			name:        "NonAbsolutePath",
			input:       &pulumirpc.SourcePosition{Line: 1, Column: 1, Uri: "file:relative/path/file.txt"},
			expected:    "",
			errContains: "source positions must include absolute paths",
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := &sourcePositions{
				projectRoot: "/absolute/path/",
			}
			result, err := s.parseSourcePosition(tt.input)

			assert.Equal(t, tt.expected, result)
			if tt.errContains != "" {
				assert.ErrorContains(t, err, tt.errContains, result)
				assert.Equal(t, tt.expected, result)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

type configSourceMock struct {
	GetPackageConfigF func(pkg tokens.Package) (property.Map, error)
}

var _ plugin.ConfigSource = (*configSourceMock)(nil)

func (c *configSourceMock) GetPackageConfig(pkg tokens.Package) (property.Map, error) {
	if c.GetPackageConfigF != nil {
		return c.GetPackageConfigF(pkg)
	}
	return property.Map{}, nil
}

func TestInvoke(t *testing.T) {
	t.Parallel()
	t.Run("bad version", func(t *testing.T) {
		t.Parallel()
		rm := &resmon{}
		_, err := rm.Invoke(t.Context(), &pulumirpc.ResourceInvokeRequest{
			Tok:     "pkgA:index:func",
			Version: "bad-version",
		})
		assert.ErrorContains(t, err, "No Major.Minor.Patch elements found")
	})
	t.Run("error in invoke", func(t *testing.T) {
		t.Parallel()

		plugctx, err := plugin.NewContext(t.Context(),
			&deploytest.NoopSink{}, &deploytest.NoopSink{},
			deploytest.NewPluginHostF(nil, nil, nil, nil, nil)(),
			nil, "", nil, false, nil, nil)
		require.NoError(t, err)

		providerRegChan := make(chan *registerResourceEvent, 1)
		var called bool
		expectedErr := errors.New("expected error")

		mon, err := newResourceMonitor(&evalSource{
			runinfo: &EvalRunInfo{
				ProjectRoot: "/",
				Pwd:         "/",
				Program:     ".",
				Proj: &workspace.Project{
					Name:    "proj",
					Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
				},
				Target: &Target{
					Name: tokens.MustParseStackName("stack"),
				},
			},
			plugctx: plugctx,
		}, &providerSourceMock{
			Provider: &deploytest.Provider{
				InvokeF: func(context.Context, plugin.InvokeRequest) (plugin.InvokeResponse, error) {
					called = true
					return plugin.InvokeResponse{}, expectedErr
				},
			},
		}, providerRegChan, nil, nil, nil, nil, nil, nil, opentracing.SpanFromContext(t.Context()))
		require.NoError(t, err)

		wg := &sync.WaitGroup{}
		// Needed so defaultProviders.handleRequest() doesn't hang.
		wg.Go(func() {
			evt := <-providerRegChan
			evt.done <- &RegisterResult{
				State: &pkgresource.State{
					ID:  "b2562429-e255-4b8f-904b-2bd239301ff2",
					URN: "urn:pulumi:stack::project::pulumi:providers:aws::default_5_42_0",
				},
			}
		})

		_, err = mon.Invoke(t.Context(), &pulumirpc.ResourceInvokeRequest{
			Tok:     "pkgA:index:func",
			Version: "1.0.0",
		})
		assert.ErrorContains(t, err, "returned an error")
		// Ensure the channel is read from.
		wg.Wait()
		assert.True(t, called)
	})
	t.Run("error in invoke", func(t *testing.T) {
		t.Parallel()

		plugctx, err := plugin.NewContext(t.Context(),
			&deploytest.NoopSink{}, &deploytest.NoopSink{},
			deploytest.NewPluginHostF(nil, nil, nil, nil, nil)(),
			nil, "", nil, false, nil, nil)
		require.NoError(t, err)

		providerRegChan := make(chan *registerResourceEvent, 1)
		var called bool

		mon, err := newResourceMonitor(&evalSource{
			runinfo: &EvalRunInfo{
				ProjectRoot: "/",
				Pwd:         "/",
				Program:     ".",
				Proj: &workspace.Project{
					Name:    "proj",
					Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
				},
				Target: &Target{
					Name: tokens.MustParseStackName("stack"),
				},
			},
			plugctx: plugctx,
		}, &providerSourceMock{
			Provider: &deploytest.Provider{
				InvokeF: func(context.Context, plugin.InvokeRequest) (plugin.InvokeResponse, error) {
					called = true
					return plugin.InvokeResponse{
						Failures: []plugin.CheckFailure{
							{
								Property: "some-property",
								Reason:   "expect failure",
							},
						},
					}, nil
				},
			},
		}, providerRegChan, nil, nil, nil, nil, nil, nil, opentracing.SpanFromContext(t.Context()))
		require.NoError(t, err)

		wg := &sync.WaitGroup{}
		// Needed so defaultProviders.handleRequest() doesn't hang.
		wg.Go(func() {
			evt := <-providerRegChan
			evt.done <- &RegisterResult{
				State: &pkgresource.State{
					ID:  "b2562429-e255-4b8f-904b-2bd239301ff2",
					URN: "urn:pulumi:stack::project::pulumi:providers:aws::default_5_42_0",
				},
			}
		})

		res, err := mon.Invoke(t.Context(), &pulumirpc.ResourceInvokeRequest{
			Tok:     "pkgA:index:func",
			Version: "1.0.0",
		})
		require.NoError(t, err)
		assert.Equal(t, "some-property", res.Failures[0].Property)
		assert.Equal(t, "expect failure", res.Failures[0].Reason)
		// Ensure the channel is read from.
		wg.Wait()
		assert.True(t, called)
	})
}

func TestCall(t *testing.T) {
	t.Parallel()
	t.Run("bad version", func(t *testing.T) {
		t.Parallel()
		rm := &resmon{}
		_, err := rm.Call(t.Context(), &pulumirpc.ResourceCallRequest{
			Tok:     "pkgA:index:func",
			Version: "bad-version",
		})
		assert.ErrorContains(t, err, "No Major.Minor.Patch elements found")
	})
	t.Run("error in call", func(t *testing.T) {
		t.Parallel()

		plugctx, err := plugin.NewContext(t.Context(),
			&deploytest.NoopSink{}, &deploytest.NoopSink{},
			deploytest.NewPluginHostF(nil, nil, nil, nil, nil)(),
			nil, "", nil, false, nil, nil)
		require.NoError(t, err)

		providerRegChan := make(chan *registerResourceEvent, 1)
		var called bool
		expectedErr := errors.New("expected error")

		mon, err := newResourceMonitor(&evalSource{
			runinfo: &EvalRunInfo{
				ProjectRoot: "/",
				Pwd:         "/",
				Program:     ".",
				Proj: &workspace.Project{
					Name:    "proj",
					Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
				},
				Target: &Target{
					Name: tokens.MustParseStackName("stack"),
				},
			},
			plugctx: plugctx,
		}, &providerSourceMock{
			Provider: &deploytest.Provider{
				CallF: func(context.Context, plugin.CallRequest, *deploytest.ResourceMonitor) (plugin.CallResponse, error) {
					called = true
					return plugin.CallResponse{}, expectedErr
				},
			},
		}, providerRegChan, nil, nil, nil, nil, nil, nil, opentracing.SpanFromContext(t.Context()))
		require.NoError(t, err)

		abortChan := make(chan bool)
		cancel := make(chan bool)
		mon.abortChan = abortChan
		mon.cancel = cancel

		wg := &sync.WaitGroup{}
		// Needed so defaultProviders.handleRequest() doesn't hang.
		wg.Go(func() {
			evt := <-providerRegChan
			evt.done <- &RegisterResult{
				State: &pkgresource.State{
					ID:  "b2562429-e255-4b8f-904b-2bd239301ff2",
					URN: "urn:pulumi:stack::project::pulumi:providers:aws::default_5_42_0",
				},
			}
		})

		go func() {
			// the resource monitor should send a true value to the abort channel to indicate that the
			// iterator should shut down.
			val, ok := <-abortChan
			assert.True(t, ok)
			assert.True(t, val)
			close(cancel)
		}()

		_, err = mon.Call(t.Context(), &pulumirpc.ResourceCallRequest{
			Tok:     "pkgA:index:func",
			Version: "1.0.0",
		})
		assert.ErrorContains(t, err, "returned an error")
		// Ensure the channel is read from.
		wg.Wait()
		assert.True(t, called)
	})
	t.Run("handles args and arg dependencies", func(t *testing.T) {
		t.Parallel()

		plugctx, err := plugin.NewContext(t.Context(),
			&deploytest.NoopSink{}, &deploytest.NoopSink{},
			deploytest.NewPluginHostF(nil, nil, nil, nil, nil)(),
			nil, "", nil, false, nil, nil)
		require.NoError(t, err)

		providerRegChan := make(chan *registerResourceEvent, 1)
		wg := &sync.WaitGroup{}
		defer wg.Wait()
		// Needed so defaultProviders.handleRequest() doesn't hang.
		wg.Go(func() {
			evt := <-providerRegChan
			evt.done <- &RegisterResult{
				State: &pkgresource.State{
					ID:  "b2562429-e255-4b8f-904b-2bd239301ff2",
					URN: "urn:pulumi:stack::project::pulumi:providers:aws::default_5_42_0",
				},
			}
		})
		var called bool
		expectedErr := errors.New("expected error")

		mon, err := newResourceMonitor(&evalSource{
			runinfo: &EvalRunInfo{
				ProjectRoot: "/",
				Pwd:         "/",
				Program:     ".",
				Proj: &workspace.Project{
					Name:    "proj",
					Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
				},
				Target: &Target{
					Name: tokens.MustParseStackName("stack"),
				},
			},
			plugctx: plugctx,
		}, &providerSourceMock{
			Provider: &deploytest.Provider{
				CallF: func(
					_ context.Context,
					req plugin.CallRequest,
					_ *deploytest.ResourceMonitor,
				) (plugin.CallResponse, error) {
					assert.Equal(t,
						property.NewMap(map[string]property.Value{
							"test": property.New("test-value"),
						}),
						req.Args)
					require.Len(t, req.Options.ArgDependencies, 1)
					assert.ElementsMatch(t,
						[]resource.URN{
							"urn:pulumi:stack::project::type::dep1",
							"urn:pulumi:stack::project::type::dep2",
							"urn:pulumi:stack::project::type::dep3",
						},
						req.Options.ArgDependencies["test"])
					called = true
					return plugin.CallResponse{}, expectedErr
				},
			},
		}, providerRegChan, nil, nil, nil, nil, nil, nil, opentracing.SpanFromContext(t.Context()))
		require.NoError(t, err)

		abortChan := make(chan bool)
		cancel := make(chan bool)
		mon.abortChan = abortChan
		mon.cancel = cancel

		go func() {
			// the resource monitor should send a true value to the abort channel to indicate that the
			// iterator should shut down.
			val, ok := <-abortChan
			assert.True(t, ok)
			assert.True(t, val)
			close(cancel)
		}()

		args := propertyrpc.Marshal(property.NewMap(map[string]property.Value{
			"test": property.New("test-value"),
		}))

		_, err = mon.Call(t.Context(), &pulumirpc.ResourceCallRequest{
			Tok:     "pkgA:index:func",
			Version: "1.0.0",
			Args:    args,
			ArgDependencies: map[string]*pulumirpc.ResourceCallRequest_ArgumentDependencies{
				"test": {
					Urns: []string{
						"urn:pulumi:stack::project::type::dep1",
						"urn:pulumi:stack::project::type::dep2",
						"urn:pulumi:stack::project::type::dep3",
					},
				},
			},
		})
		assert.ErrorContains(t, err, "returned an error")
		// Ensure the channel is read from.
		assert.True(t, called)
	})
	t.Run("catch invalid arg dependencies", func(t *testing.T) {
		t.Parallel()

		plugctx, err := plugin.NewContext(t.Context(),
			&deploytest.NoopSink{}, &deploytest.NoopSink{},
			deploytest.NewPluginHostF(nil, nil, nil, nil, nil)(),
			nil, "", nil, false, nil, nil)
		require.NoError(t, err)

		providerRegChan := make(chan *registerResourceEvent, 1)
		wg := &sync.WaitGroup{}
		defer wg.Wait()
		// Needed so defaultProviders.handleRequest() doesn't hang.
		wg.Go(func() {
			evt := <-providerRegChan
			evt.done <- &RegisterResult{
				State: &pkgresource.State{
					ID:  "b2562429-e255-4b8f-904b-2bd239301ff2",
					URN: "urn:pulumi:stack::project::pulumi:providers:aws::default_5_42_0",
				},
			}
		})

		mon, err := newResourceMonitor(&evalSource{
			runinfo: &EvalRunInfo{
				ProjectRoot: "/",
				Pwd:         "/",
				Program:     ".",
				Proj: &workspace.Project{
					Name:    "proj",
					Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
				},
				Target: &Target{
					Name: tokens.MustParseStackName("stack"),
				},
			},
			plugctx: plugctx,
		}, &providerSourceMock{
			Provider: &deploytest.Provider{
				CallF: func(context.Context, plugin.CallRequest, *deploytest.ResourceMonitor) (plugin.CallResponse, error) {
					assert.Fail(t, "Call should not be called")
					return plugin.CallResponse{}, nil
				},
			},
		}, providerRegChan, nil, nil, nil, nil, nil, nil, opentracing.SpanFromContext(t.Context()))
		require.NoError(t, err)

		args := propertyrpc.Marshal(property.NewMap(map[string]property.Value{
			"test": property.New("test-value"),
		}))

		_, err = mon.Call(t.Context(), &pulumirpc.ResourceCallRequest{
			Tok:     "pkgA:index:func",
			Version: "1.0.0",
			Args:    args,
			ArgDependencies: map[string]*pulumirpc.ResourceCallRequest_ArgumentDependencies{
				"test": {
					Urns: []string{
						"invalid urn",
					},
				},
			},
		})
		assert.ErrorContains(t, err, "invalid dependency")
	})
	t.Run("catch invalid arg dependencies", func(t *testing.T) {
		t.Parallel()

		plugctx, err := plugin.NewContext(t.Context(),
			&deploytest.NoopSink{}, &deploytest.NoopSink{},
			deploytest.NewPluginHostF(nil, nil, nil, nil, nil)(),
			nil, "", nil, false, nil, nil)
		require.NoError(t, err)

		providerRegChan := make(chan *registerResourceEvent, 1)
		wg := &sync.WaitGroup{}
		defer wg.Wait()
		// Needed so defaultProviders.handleRequest() doesn't hang.
		wg.Go(func() {
			evt := <-providerRegChan
			evt.done <- &RegisterResult{
				State: &pkgresource.State{
					ID:  "b2562429-e255-4b8f-904b-2bd239301ff2",
					URN: "urn:pulumi:stack::project::pulumi:providers:aws::default_5_42_0",
				},
			}
		})

		mon, err := newResourceMonitor(&evalSource{
			runinfo: &EvalRunInfo{
				ProjectRoot: "/",
				Pwd:         "/",
				Program:     ".",
				Proj: &workspace.Project{
					Name:    "proj",
					Runtime: workspace.NewProjectRuntimeInfo("mock", nil),
				},
				Target: &Target{
					Name: tokens.MustParseStackName("stack"),
				},
			},
			plugctx: plugctx,
		}, &providerSourceMock{
			Provider: &deploytest.Provider{
				CallF: func(context.Context, plugin.CallRequest, *deploytest.ResourceMonitor) (plugin.CallResponse, error) {
					return plugin.CallResponse{
						Return: property.NewMap(map[string]property.Value{
							"result": property.New(100.0),
						}),
						ReturnDependencies: map[resource.PropertyKey][]resource.URN{
							"prop": {
								"urn:pulumi:stack::project::type::dep1",
								"urn:pulumi:stack::project::type::dep2",
								"urn:pulumi:stack::project::type::dep3",
							},
						},
						Failures: []plugin.CheckFailure{
							{
								Property: "some-prop",
								Reason:   "expected failure",
							},
						},
					}, nil
				},
			},
		}, providerRegChan, nil, nil, nil, nil, nil, nil, opentracing.SpanFromContext(t.Context()))
		require.NoError(t, err)

		args := propertyrpc.Marshal(property.NewMap(map[string]property.Value{
			"test": property.New("test-value"),
		}))

		res, err := mon.Call(t.Context(), &pulumirpc.ResourceCallRequest{
			Tok:     "pkgA:index:func",
			Version: "1.0.0",
			Args:    args,
		})
		require.NoError(t, err)
		assert.Equal(t,
			map[string]any{
				"result": float64(100),
			}, res.Return.AsMap())
		assert.Equal(t,
			[]string{
				"urn:pulumi:stack::project::type::dep1",
				"urn:pulumi:stack::project::type::dep2",
				"urn:pulumi:stack::project::type::dep3",
			}, res.ReturnDependencies["prop"].Urns)
		assert.Equal(t, &pulumirpc.CheckFailure{
			Property: "some-prop",
			Reason:   "expected failure",
		}, res.Failures[0])
	})
}

func TestReadResource(t *testing.T) {
	t.Parallel()
	t.Run("bad parent", func(t *testing.T) {
		t.Parallel()
		rm := &resmon{}
		_, err := rm.ReadResource(t.Context(), &pulumirpc.ReadResourceRequest{
			Type:   "foo:bar:some-type",
			Parent: "invalid-parent",
		})
		assert.ErrorContains(t, err, "invalid parent URN")
	})
	t.Run("handles error from parseProviderRequest", func(t *testing.T) {
		t.Parallel()
		cancel := make(chan bool, 1)
		cancel <- true
		rm := &resmon{
			defaultProviders: &defaultProviders{
				cancel: cancel,
				config: &configSourceMock{},
			},
		}
		_, err := rm.ReadResource(t.Context(), &pulumirpc.ReadResourceRequest{
			Type:    "foo:bar:some-type",
			Version: "1.0.0",
		})
		assert.ErrorIs(t, err, context.Canceled)
	})
	t.Run("handles invalid dependencies", func(t *testing.T) {
		t.Parallel()
		rm := &resmon{
			defaultProviders: &defaultProviders{
				config: &configSourceMock{},
			},
		}
		_, err := rm.ReadResource(t.Context(), &pulumirpc.ReadResourceRequest{
			Type:    "pulumi:providers:fake-provider",
			Version: "1.0.0",
			Dependencies: []string{
				"urn:pulumi:stack::project::type::dep1",
				"urn:pulumi:stack::project::type::dep2",
				"invalidURN",
			},
		})
		assert.ErrorContains(t, err, "invalid URN")
	})
	t.Run("handles invalid dependencies", func(t *testing.T) {
		t.Parallel()
		rm := &resmon{
			defaultProviders: &defaultProviders{
				config: &configSourceMock{},
			},
		}
		_, err := rm.ReadResource(t.Context(), &pulumirpc.ReadResourceRequest{
			Type:    "pulumi:providers:fake-provider",
			Version: "1.0.0",
			Dependencies: []string{
				"urn:pulumi:stack::project::type::dep1",
				"urn:pulumi:stack::project::type::dep2",
				"invalidURN",
			},
		})
		assert.ErrorContains(t, err, "invalid URN")
	})
	t.Run("handles additional secret outputs", func(t *testing.T) {
		t.Parallel()
		regReadChan := make(chan *readResourceEvent, 1)
		rm := &resmon{
			regReadChan: regReadChan,
			parents:     map[resource.URN]resource.URN{},
			defaultProviders: &defaultProviders{
				config: &configSourceMock{},
			},
		}
		wg := &sync.WaitGroup{}
		wg.Go(func() {
			evt := <-regReadChan
			assert.Equal(t, []resource.PropertyKey{"foo"}, evt.additionalSecretOutputs)
			evt.done <- &ReadResult{
				State: &pkgresource.State{},
			}
		})
		_, err := rm.ReadResource(t.Context(), &pulumirpc.ReadResourceRequest{
			Type:                    "pulumi:providers:fake-provider",
			Version:                 "1.0.0",
			AdditionalSecretOutputs: []string{"foo"},
		})
		require.NoError(t, err)
		wg.Wait()
	})
	t.Run("resource monitor shut down while sending resource registration", func(t *testing.T) {
		t.Parallel()
		cancel := make(chan bool, 1)
		rm := &resmon{
			cancel: cancel,
			defaultProviders: &defaultProviders{
				config: &configSourceMock{},
			},
		}
		wg := &sync.WaitGroup{}
		wg.Go(func() {
			cancel <- true
		})
		_, err := rm.ReadResource(t.Context(), &pulumirpc.ReadResourceRequest{
			Type:    "pulumi:providers:fake-provider",
			Version: "1.0.0",
		})
		assert.ErrorContains(t, err, "resource monitor shut down while sending resource registration")
		wg.Wait()
	})
	t.Run("resource monitor shut down while waiting on step's done channel", func(t *testing.T) {
		t.Parallel()
		// requests := make(chan
		cancel := make(chan bool, 1)
		regReadChan := make(chan *readResourceEvent, 1)
		rm := &resmon{
			regReadChan: regReadChan,
			parents:     map[resource.URN]resource.URN{},
			cancel:      cancel,
			defaultProviders: &defaultProviders{
				config: &configSourceMock{},
			},
		}
		wg := &sync.WaitGroup{}
		wg.Go(func() {
			<-regReadChan
			cancel <- true
		})
		_, err := rm.ReadResource(t.Context(), &pulumirpc.ReadResourceRequest{
			Type:    "pulumi:providers:fake-provider",
			Version: "1.0.0",
		})
		assert.ErrorContains(t, err, "resource monitor shut down while waiting on step's done channel")
		wg.Wait()
	})
}

func TestRegisterResource(t *testing.T) {
	t.Parallel()
	t.Run("rejects state migrations when unsupported", func(t *testing.T) {
		t.Parallel()

		rm := &resmon{}
		_, err := rm.RegisterResource(t.Context(), &pulumirpc.RegisterResourceRequest{
			StateMigrations: []*pulumirpc.Callback{{}},
		})
		require.Error(t, err) //nolint:forbidigo // pre-existing
		assert.Equal(t, codes.FailedPrecondition, status.Code(err))
		assert.ErrorContains(t, err, "state migrations are not supported by this deployment")
	})
	t.Run("gracefully handle cancellation", func(t *testing.T) {
		t.Parallel()
		t.Run("resource monitor shut down while sending resource registration", func(t *testing.T) {
			t.Parallel()
			cancel := make(chan bool, 1)
			cancel <- true
			rm := &resmon{
				cancel: cancel,
			}
			_, err := rm.RegisterResource(t.Context(), &pulumirpc.RegisterResourceRequest{})
			assert.ErrorContains(t, err, "resource monitor shut down while sending resource registration")
		})
		t.Run("resource monitor shut down while waiting on step's done channel", func(t *testing.T) {
			t.Parallel()
			regChan := make(chan *registerResourceEvent, 1)
			cancel := make(chan bool, 1)
			go func() {
				<-regChan
				cancel <- true
			}()

			rm := &resmon{
				regChan: regChan,
				cancel:  cancel,
			}
			_, err := rm.RegisterResource(t.Context(), &pulumirpc.RegisterResourceRequest{})
			assert.ErrorContains(t, err, "resource monitor shut down while waiting on step's done channel")
		})
		t.Run("resource monitor shut down while waiting on step's done channel", func(t *testing.T) {
			t.Parallel()
			regChan := make(chan *registerResourceEvent, 1)
			cancel := make(chan bool, 1)
			go func() {
				<-regChan
				cancel <- true
			}()

			rm := &resmon{
				regChan: regChan,
				cancel:  cancel,
			}
			_, err := rm.RegisterResource(t.Context(), &pulumirpc.RegisterResourceRequest{})
			assert.ErrorContains(t, err, "resource monitor shut down while waiting on step's done channel")
		})
	})
	t.Run("remote handles improper version", func(t *testing.T) {
		t.Parallel()
		regChan := make(chan *registerResourceEvent, 1)
		go func() {
			evt := <-regChan
			evt.done <- &RegisterResult{
				State: &pkgresource.State{},
			}
		}()
		rm := &resmon{}
		req := &pulumirpc.RegisterResourceRequest{
			Type:    "foo:bar:some-type",
			Version: "improper-version",
			Remote:  true,
		}
		_, err := rm.RegisterResource(t.Context(), req)
		assert.ErrorContains(t, err, "No Major.Minor.Patch elements found")
	})
	t.Run("custom handles improper version", func(t *testing.T) {
		t.Parallel()
		regChan := make(chan *registerResourceEvent, 1)
		go func() {
			evt := <-regChan
			evt.done <- &RegisterResult{
				State: &pkgresource.State{},
			}
		}()
		rm := &resmon{}
		req := &pulumirpc.RegisterResourceRequest{
			Type:    "foo:bar:some-type",
			Version: "improper-version",
			Custom:  true,
		}
		require.False(t, sdkproviders.IsProviderType(tokens.Type(req.GetType())))
		_, err := rm.RegisterResource(t.Context(), req)
		assert.ErrorContains(t, err, "No Major.Minor.Patch elements found")
	})
	t.Run("custom provider handles improper version", func(t *testing.T) {
		t.Parallel()
		regChan := make(chan *registerResourceEvent, 1)
		go func() {
			evt := <-regChan
			evt.done <- &RegisterResult{
				State: &pkgresource.State{},
			}
		}()
		rm := &resmon{}
		req := &pulumirpc.RegisterResourceRequest{
			Type:    "pulumi:providers:some-type",
			Version: "improper-version",
			Custom:  true,
		}
		require.True(t, sdkproviders.IsProviderType(tokens.Type(req.GetType())))
		_, err := rm.RegisterResource(t.Context(), req)
		assert.ErrorContains(t, err, "passed invalid version")
	})
	t.Run("invalid alias URN", func(t *testing.T) {
		t.Parallel()
		rm := &resmon{}
		req := &pulumirpc.RegisterResourceRequest{
			Type: "pulumi:providers:some-type",
			AliasURNs: []string{
				"invalid-urn",
			},
		}
		_, err := rm.RegisterResource(t.Context(), req)
		assert.ErrorContains(t, err, "invalid alias URN")
	})
	t.Run("invalid dependency on property", func(t *testing.T) {
		t.Parallel()
		rm := &resmon{
			defaultProviders: &defaultProviders{
				defaultProviderInfo: map[tokens.Package]workspace.PackageDescriptor{},
			},
		}
		req := &pulumirpc.RegisterResourceRequest{
			Type:    "pulumi:providers:some-type",
			Version: "1.0.0",
			PropertyDependencies: map[string]*pulumirpc.RegisterResourceRequest_PropertyDependencies{
				"invalid-urn": {
					Urns: []string{"bad-urn"},
				},
			},
		}
		_, err := rm.RegisterResource(t.Context(), req)
		assert.ErrorContains(t, err, "invalid dependency on property")
	})
	t.Run("remote resource", func(t *testing.T) {
		t.Parallel()
		t.Run("invalid provider in providers", func(t *testing.T) {
			t.Parallel()
			requests := make(chan defaultProviderRequest, 1)
			go func() {
				evt := <-requests
				ref, err := sdkproviders.NewReference(
					"urn:pulumi:stack::project::pulumi:providers:aws::default_5_42_0",
					"b2562429-e255-4b8f-904b-2bd239301ff2",
				)
				require.NoError(t, err)
				evt.response <- defaultProviderResponse{
					ref: ref,
				}
			}()
			rm := &resmon{
				defaultProviders: &defaultProviders{
					requests: requests,
					config:   &configSourceMock{},
				},
			}
			req := &pulumirpc.RegisterResourceRequest{
				Version: "1.0.0",
				Type:    "pulumi:providers:some-type",
				Remote:  true,
				Providers: map[string]string{
					"name": "not-an-urn::id",
				},
			}
			_, err := rm.RegisterResource(t.Context(), req)
			assert.ErrorContains(t, err, "could not parse provider reference")
		})
		t.Run("catch denied default provider", func(t *testing.T) {
			t.Parallel()
			requests := make(chan defaultProviderRequest, 1)
			go func() {
				evt := <-requests
				ref, err := sdkproviders.NewReference(
					"urn:pulumi:stack::project::pulumi:providers:aws::default_5_42_0",
					"denydefaultprovider",
				)
				require.NoError(t, err)
				evt.response <- defaultProviderResponse{
					ref: ref,
				}
			}()
			rm := &resmon{
				defaultProviders: &defaultProviders{
					requests: requests,
					config:   &configSourceMock{},
				},
				providers: &providerSourceMock{
					Provider: &deploytest.Provider{},
				},
			}
			req := &pulumirpc.RegisterResourceRequest{
				Version: "1.0.0",
				Type:    "pulumi:providers:some-type",
				Remote:  true,
				Providers: map[string]string{
					"missing": "urn:pulumi:stack::project::pulumi:providers:aws::prov-1::uuid",
				},
			}
			_, err := rm.RegisterResource(t.Context(), req)
			assert.ErrorContains(t, err,
				"Default provider for 'pulumi' disabled. 'pulumi:providers:some-type' must use an explicit provider.")
		})
		t.Run("unknown provider", func(t *testing.T) {
			t.Parallel()
			requests := make(chan defaultProviderRequest, 1)
			go func() {
				evt := <-requests
				ref, err := sdkproviders.NewReference(
					"urn:pulumi:stack::project::pulumi:providers:aws::default_5_42_0",
					"b2562429-e255-4b8f-904b-2bd239301ff2",
				)
				require.NoError(t, err)
				evt.response <- defaultProviderResponse{
					ref: ref,
				}
			}()
			rm := &resmon{
				defaultProviders: &defaultProviders{
					requests: requests,
					config:   &configSourceMock{},
				},
				providers: &providerSourceMock{},
			}
			req := &pulumirpc.RegisterResourceRequest{
				Version: "1.0.0",
				Type:    "pulumi:providers:some-type",
				Remote:  true,
				Providers: map[string]string{
					"missing": "urn:pulumi:stack::project::pulumi:providers:aws::prov-1::uuid",
				},
			}
			_, err := rm.RegisterResource(t.Context(), req)
			assert.ErrorContains(t, err, "unknown provider")
		})
	})
	t.Run("output dependencies", func(t *testing.T) {
		t.Parallel()
		requests := make(chan defaultProviderRequest, 1)
		go func() {
			evt := <-requests
			ref, err := sdkproviders.NewReference(
				"urn:pulumi:stack::project::pulumi:providers:aws::default_5_42_0",
				"b2562429-e255-4b8f-904b-2bd239301ff2",
			)
			require.NoError(t, err)
			evt.response <- defaultProviderResponse{
				ref: ref,
			}
		}()
		rm := &resmon{
			defaultProviders: &defaultProviders{
				requests: requests,
				config:   &configSourceMock{},
			},
			providers: &providerSourceMock{
				Provider: &deploytest.Provider{
					DialMonitorF: func(
						ctx context.Context, endpoint string,
					) (*deploytest.ResourceMonitor, error) {
						return nil, nil
					},
					ConstructF: func(
						context.Context,
						plugin.ConstructRequest,
						*deploytest.ResourceMonitor,
					) (plugin.ConstructResponse, error) {
						return plugin.ConstructResponse{
							OutputDependencies: map[resource.PropertyKey][]resource.URN{
								"expected-key-1": {
									"untrusted-urn-1",
								},
								"expected-key-2": {
									"untrusted-urn-1",
									"untrusted-urn-2",
								},
							},
						}, nil
					},
				},
			},
		}
		req := &pulumirpc.RegisterResourceRequest{
			Version: "1.0.0",
			Type:    "pulumi:providers:some-type",
			Remote:  true,
		}
		res, err := rm.RegisterResource(t.Context(), req)
		require.NoError(t, err)
		assert.Equal(t, []string{
			"untrusted-urn-1",
		}, res.PropertyDependencies["expected-key-1"].Urns)
		assert.Equal(t, []string{
			"untrusted-urn-1",
			"untrusted-urn-2",
		}, res.PropertyDependencies["expected-key-2"].Urns)
	})
	t.Run("not remote resource", func(t *testing.T) {
		t.Parallel()
		t.Run("additional secret keys", func(t *testing.T) {
			t.Parallel()
			regChan := make(chan *registerResourceEvent, 1)
			go func() {
				evt := <-regChan
				evt.done <- &RegisterResult{
					State: &pkgresource.State{},
				}
			}()
			rm := &resmon{
				regChan: regChan,
				componentProviders: map[resource.URN]map[string]string{
					"urn:pulumi:stack::project::type::foo": {
						"urn:pulumi:stack::project::type::prov1": "",
						"urn:pulumi:stack::project::type::prov2": "expected-value",
					},
				},
			}
			req := &pulumirpc.RegisterResourceRequest{
				Provider: "urn:pulumi:stack::project::type::bar",
				Parent:   "urn:pulumi:stack::project::type::foo",
				AdditionalSecretOutputs: []string{
					"a",
					"b",
					"c",
				},
			}
			_, err := rm.RegisterResource(t.Context(), req)
			require.NoError(t, err)
			assert.Equal(t,
				[]string{"a", "b", "c"},
				req.AdditionalSecretOutputs)
		})
		t.Run("handle invalid custom timeouts", func(t *testing.T) {
			t.Parallel()
			t.Run("Create", func(t *testing.T) {
				t.Parallel()
				regChan := make(chan *registerResourceEvent, 1)
				go func() {
					evt := <-regChan
					evt.done <- &RegisterResult{
						State: &pkgresource.State{},
					}
				}()
				rm := &resmon{
					regChan:            regChan,
					componentProviders: map[resource.URN]map[string]string{},
				}
				req := &pulumirpc.RegisterResourceRequest{
					CustomTimeouts: &pulumirpc.RegisterResourceRequest_CustomTimeouts{
						Create: "invalid",
					},
				}
				_, err := rm.RegisterResource(t.Context(), req)
				assert.ErrorContains(t, err, "unable to parse customTimeout Value")
			})
			t.Run("Delete", func(t *testing.T) {
				t.Parallel()
				regChan := make(chan *registerResourceEvent, 1)
				go func() {
					evt := <-regChan
					evt.done <- &RegisterResult{
						State: &pkgresource.State{},
					}
				}()
				rm := &resmon{
					regChan:            regChan,
					componentProviders: map[resource.URN]map[string]string{},
				}
				req := &pulumirpc.RegisterResourceRequest{
					CustomTimeouts: &pulumirpc.RegisterResourceRequest_CustomTimeouts{
						Delete: "invalid",
					},
				}
				_, err := rm.RegisterResource(t.Context(), req)
				assert.ErrorContains(t, err, "unable to parse customTimeout Value")
			})
			t.Run("Update", func(t *testing.T) {
				t.Parallel()
				regChan := make(chan *registerResourceEvent, 1)
				go func() {
					evt := <-regChan
					evt.done <- &RegisterResult{
						State: &pkgresource.State{},
					}
				}()
				rm := &resmon{
					regChan:            regChan,
					componentProviders: map[resource.URN]map[string]string{},
				}
				req := &pulumirpc.RegisterResourceRequest{
					CustomTimeouts: &pulumirpc.RegisterResourceRequest_CustomTimeouts{
						Update: "invalid",
					},
				}
				_, err := rm.RegisterResource(t.Context(), req)
				assert.ErrorContains(t, err, "unable to parse customTimeout Value")
			})
		})
	})
}

func TestValidationFailures(t *testing.T) {
	t.Parallel()

	s, _ := status.Newf(codes.InvalidArgument, "bad request").WithDetails(
		&pulumirpc.InputPropertiesError{
			Errors: []*pulumirpc.InputPropertiesError_PropertyError{
				{
					Reason:       "missing",
					PropertyPath: "testproperty",
				},
				{
					Reason:       "nested property error",
					PropertyPath: "nested[0]",
				},
				{
					Reason:       "invalid",
					PropertyPath: "secretproperty",
				},
			},
		},
	)
	badRequestError := s.Err()

	cases := []struct {
		name           string
		err            error
		showSecrets    bool
		expectedStderr string
	}{
		{
			name:           "regular error",
			err:            errors.New("test error"),
			expectedStderr: "error: pulumi:providers:some-type resource 'some-name' has a problem: test error\n",
		},
		{
			name: "bad request",
			err:  badRequestError,
			expectedStderr: "error: pulumi:providers:some-type resource 'some-name' has a problem: bad request\n" +
				"\t\t- property testproperty with value \"testvalue\" has a problem: missing\n" +
				"\t\t- property nested[0] with value \"nestedvalue\" has a problem: nested property error\n" +
				"\t\t- property secretproperty with value <secret> has a problem: invalid\n",
		},
		{
			name:        "bad request with --show-secrets",
			err:         badRequestError,
			showSecrets: true,
			expectedStderr: "error: pulumi:providers:some-type resource 'some-name' has a problem: bad request\n" +
				"\t\t- property testproperty with value \"testvalue\" has a problem: missing\n" +
				"\t\t- property nested[0] with value \"nestedvalue\" has a problem: nested property error\n" +
				"\t\t- property secretproperty with value \"secretvalue\" has a problem: invalid\n",
		},
	}
	for _, c := range cases {
		cancel := make(chan bool)
		abortChan := make(chan bool)
		go func() {
			// the resource monitor should send a true value to the abort channel to indicate that the
			// iterator should shut down.
			val, ok := <-abortChan
			assert.True(t, ok)
			assert.True(t, val)
			close(cancel)
		}()
		requests := make(chan defaultProviderRequest, 1)
		go func() {
			evt := <-requests
			ref, err := sdkproviders.NewReference(
				"urn:pulumi:stack::project::pulumi:providers:aws::default_5_42_0",
				"b2562429-e255-4b8f-904b-2bd239301ff2",
			)
			require.NoError(t, err)
			evt.response <- defaultProviderResponse{
				ref: ref,
			}
		}()
		var stdout, stderr bytes.Buffer
		rm := &resmon{
			diagnostics: diagtest.MockSink(&stdout, &stderr),
			cancel:      cancel,
			abortChan:   abortChan,
			opts:        EvalSourceOptions{ShowSecrets: c.showSecrets},
			defaultProviders: &defaultProviders{
				requests: requests,
				config:   &configSourceMock{},
			},
			providers: &providerSourceMock{
				Provider: &deploytest.Provider{
					DialMonitorF: func(
						ctx context.Context, endpoint string,
					) (*deploytest.ResourceMonitor, error) {
						return nil, nil
					},
					ConstructF: func(ctx context.Context, req plugin.ConstructRequest, monitor *deploytest.ResourceMonitor,
					) (plugin.ConstructResult, error) {
						return plugin.ConstructResult{}, c.err
					},
				},
			},
		}

		marshalledProps := propertyrpc.Marshal(property.NewMap(map[string]property.Value{
			"testproperty":   property.New("testvalue"),
			"nested":         property.New(property.NewArray([]property.Value{property.New("nestedvalue")})),
			"secretproperty": property.New("secretvalue").WithSecret(true),
		}))

		req := &pulumirpc.RegisterResourceRequest{
			Version: "1.0.0",
			Type:    "pulumi:providers:some-type",
			Name:    "some-name",
			Remote:  true,
			Object:  marshalledProps,
		}
		_, err := rm.RegisterResource(t.Context(), req)
		assert.ErrorContains(t, err, "resource monitor shut down")
		assert.Equal(t, c.expectedStderr, stderr.String())
		assert.Equal(t, "", stdout.String())
	}
}

type constructShutdownProvider struct {
	pulumirpc.UnimplementedResourceProviderServer
	construct func(context.Context) error
}

func (p constructShutdownProvider) Configure(
	context.Context, *pulumirpc.ConfigureRequest,
) (*pulumirpc.ConfigureResponse, error) {
	return &pulumirpc.ConfigureResponse{AcceptSecrets: true}, nil
}

func (p constructShutdownProvider) Construct(
	ctx context.Context, _ *pulumirpc.ConstructRequest,
) (*pulumirpc.ConstructResponse, error) {
	return nil, p.construct(ctx)
}

func TestDefaultProviderShutdownAlreadyReported(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{"register", "read", "exists", "invoke", "call"} {
		for _, tt := range []struct {
			name     string
			err      error
			shutdown bool
			marked   bool
		}{
			{name: "monitor shutdown", err: context.Canceled, shutdown: true, marked: true},
			{name: "unrelated cancellation", err: context.Canceled},
			{name: "provider error during shutdown", err: errors.New("provider configuration failed"), shutdown: true},
		} {
			t.Run(operation+"/"+tt.name, func(t *testing.T) {
				t.Parallel()
				ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
				defer stop()
				cancel := make(chan bool)
				requests := make(chan defaultProviderRequest)
				go func() {
					select {
					case request := <-requests:
						if tt.shutdown {
							close(cancel)
						}
						request.response <- defaultProviderResponse{err: tt.err}
					case <-ctx.Done():
					}
				}()
				monitor := &resmon{
					cancel: cancel,
					defaultProviders: &defaultProviders{
						requests: requests,
						cancel:   cancel,
					},
				}
				listener := bufconn.Listen(1024 * 1024)
				server := grpc.NewServer()
				pulumirpc.RegisterResourceMonitorServer(server, monitor)
				serveDone := make(chan error, 1)
				go func() { serveDone <- server.Serve(listener) }()
				t.Cleanup(func() {
					server.Stop()
					require.NoError(t, <-serveDone)
				})
				conn, err := grpc.NewClient("passthrough:///default-provider-test",
					grpc.WithTransportCredentials(insecure.NewCredentials()),
					grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
						return listener.DialContext(ctx)
					}),
				)
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, conn.Close()) })
				client := pulumirpc.NewResourceMonitorClient(conn)
				var trailers metadata.MD
				switch operation {
				case "register":
					_, err = client.RegisterResource(ctx, &pulumirpc.RegisterResourceRequest{
						Type: "pkg:index:Resource", Name: "resource", Custom: true,
					}, grpc.Trailer(&trailers))
				case "read":
					_, err = client.ReadResource(ctx, &pulumirpc.ReadResourceRequest{
						Type: "pkg:index:Resource", Name: "resource", Id: "id",
					}, grpc.Trailer(&trailers))
				case "exists":
					_, err = client.ExistsResource(ctx, &pulumirpc.ExistsResourceRequest{
						Type: "pkg:index:Resource", Id: "id",
					}, grpc.Trailer(&trailers))
				case "invoke":
					_, err = client.Invoke(ctx, &pulumirpc.ResourceInvokeRequest{
						Tok: "pkg:index:lookup",
					}, grpc.Trailer(&trailers))
				case "call":
					_, err = client.Call(ctx, &pulumirpc.ResourceCallRequest{
						Tok: "pkg:index:method",
					}, grpc.Trailer(&trailers))
				}
				require.ErrorContains(t, err, tt.err.Error())
				if tt.marked {
					assert.Contains(t, trailers.Get(plugin.ErrorAlreadyReportedTrailer), "true")
				} else {
					assert.Empty(t, trailers.Get(plugin.ErrorAlreadyReportedTrailer))
				}
			})
		}
	}
}

func TestConstructAlreadyReported(t *testing.T) {
	t.Parallel()
	const message = "resource monitor shut down"
	const trailer = "pulumi-error-already-reported"
	for _, tt := range []struct {
		name        string
		marked      bool
		cancelFirst bool
		wantCode    codes.Code
		wantReport  bool
	}{
		{name: "marked error arrives first", marked: true, wantCode: codes.Canceled},
		{name: "monitor cancellation arrives first", marked: true, cancelFirst: true, wantCode: codes.Unavailable},
		{name: "unmarked cancellation is reported", wantCode: codes.Unknown, wantReport: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
			defer stop()
			listener := bufconn.Listen(1024 * 1024)
			conn, err := grpc.NewClient("passthrough:///construct-test",
				grpc.WithTransportCredentials(insecure.NewCredentials()),
				grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
					return listener.DialContext(ctx)
				}),
			)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, conn.Close()) })
			provider := plugin.NewProviderWithClient(nil, pulumirpc.NewResourceProviderClient(conn), false)
			var stdout, stderr bytes.Buffer
			cancel := make(chan bool)
			abort := make(chan bool, 1)
			monitor := &resmon{
				diagnostics: diagtest.MockSink(&stdout, &stderr),
				cancel:      cancel,
				abortChan:   abort,
				providers:   &providerSourceMock{Provider: provider},
			}
			server := grpc.NewServer()
			serveDone := make(chan error, 1)
			t.Cleanup(func() {
				server.Stop()
				require.NoError(t, <-serveDone)
			})
			pulumirpc.RegisterResourceMonitorServer(server, monitor)
			pulumirpc.RegisterResourceProviderServer(server, constructShutdownProvider{
				construct: func(ctx context.Context) error {
					if tt.marked {
						if err := grpc.SetTrailer(ctx, metadata.Pairs(trailer, "true")); err != nil {
							return err
						}
					}
					if tt.cancelFirst {
						close(cancel)
					}
					return status.Error(codes.Canceled, message)
				},
			})
			go func() { serveDone <- server.Serve(listener) }()
			_, err = provider.Configure(ctx, plugin.ConfigureRequest{Type: new(tokens.Type("pulumi:providers:test"))})
			require.NoError(t, err)
			var trailers metadata.MD
			_, err = pulumirpc.NewResourceMonitorClient(conn).RegisterResource(ctx, &pulumirpc.RegisterResourceRequest{
				Type:     "test:index:Outer",
				Name:     "outer",
				Remote:   true,
				Provider: "urn:pulumi:stack::project::pulumi:providers:test::default::id",
			}, grpc.Trailer(&trailers))
			require.ErrorContains(t, err, message)
			assert.Equal(t, tt.wantCode, status.Code(err))
			assert.Contains(t, trailers.Get(trailer), "true")
			if tt.wantReport {
				assert.Contains(t, stderr.String(), "resource 'outer' has a problem: "+message)
				require.Len(t, abort, 1)
			} else {
				assert.Empty(t, stderr.String())
				require.Len(t, abort, 0, "reporting the same failure again would request another abort")
			}
		})
	}
}

func TestUpgradeOutputValues(t *testing.T) {
	t.Parallel()

	a := resource.URN("urn:pulumi:stack::project::pkg:mod:Resource::a")
	b := resource.URN("urn:pulumi:stack::project::pkg:mod:Resource::b")
	c := resource.URN("urn:pulumi:stack::project::pkg:mod:Resource::c")
	value := property.New("value").WithDependencies([]resource.URN{a})
	nested := property.New(map[string]property.Value{"value": value})
	array := property.New([]property.Value{value})
	outer := nested.WithDependencies([]resource.URN{b})

	for _, tt := range []struct {
		name     string
		input    property.Value
		deps     []resource.URN
		expected property.Value
	}{
		{"no declared dependencies", nested, nil, nested},
		{"existing dependency", value, []resource.URN{a}, value},
		{"nested object dependency", nested, []resource.URN{a}, nested},
		{"nested array dependency", array, []resource.URN{a}, array},
		{"outer and nested dependencies", outer, []resource.URN{a, b}, outer},
		{"missing dependency", property.New("value"), []resource.URN{a}, value},
		{
			"missing dependency preserves outer and nested dependencies",
			outer,
			[]resource.URN{c},
			outer.WithDependencies([]resource.URN{b, c}),
		},
		{
			"partially represented dependencies",
			outer,
			[]resource.URN{a, c},
			outer.WithDependencies([]resource.URN{a, b, c}),
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			input := property.NewMap(map[string]property.Value{"wrapper": tt.input})
			actual := upgradeOutputValues(input, map[resource.PropertyKey]mapset.Set[resource.URN]{
				"wrapper": mapset.NewSet(tt.deps...),
			})
			assert.True(t, tt.expected.Equals(actual.Get("wrapper")),
				"expected %v, got %v", tt.expected, actual.Get("wrapper"))
		})
	}
}

func TestConfigLogValue(t *testing.T) {
	t.Parallel()

	secretKey := config.MustMakeKey("proj", "dbPass")
	plainKey := config.MustMakeKey("proj", "region")
	cfg := map[config.Key]string{
		secretKey: "hunter2",
		plainKey:  "us-west-2",
	}

	m := configLogValue(cfg, []config.Key{secretKey})

	require.True(t, m.Get(secretKey.String()).IsSecret())
	require.Equal(t, "us-west-2", m.Get(plainKey.String()).AsString())

	redacted := m.RedactedLogValue().Any().(property.Map)
	require.Equal(t, "[secret]", redacted.Get(secretKey.String()).AsString())
	require.Equal(t, "us-west-2", redacted.Get(plainKey.String()).AsString())
}

func TestRegistrationTraceBoundaries(t *testing.T) {
	t.Parallel()
	positions := newSourcePositions("/project")
	request := func(file, module, origin string) *pulumirpc.RegisterResourceRequest {
		pos := &pulumirpc.SourcePosition{Uri: "file:///project/" + file, Line: 2}
		return &pulumirpc.RegisterResourceRequest{
			SourcePosition: pos,
			StackTrace: &pulumirpc.StackTrace{Frames: []*pulumirpc.StackFrame{
				{Module: "pulumi.runtime.resource", Origin: "pulumi"},
				{Pc: pos, Module: module, Origin: origin},
			}},
		}
	}
	outer := positions.recordParentRequest(request("main.py", "__main__", ""),
		&apitype.StackTraceBoundaryV1{
			Kind: apitype.StackTraceBoundaryKindConstruct, ResourceType: "test:index:Outer", ResourceName: "outer",
		})
	defer outer.Release()
	innerRequest := request("outer.py", "provider.outer", "")
	innerRequest.ParentStackTraceHandle = outer.value
	inner := positions.recordParentRequest(innerRequest,
		&apitype.StackTraceBoundaryV1{
			Kind: apitype.StackTraceBoundaryKindConstruct, ResourceType: "test:index:Inner", ResourceName: "inner",
		})
	defer inner.Release()
	child := request("inner.py", "provider.inner", "")
	child.ParentStackTraceHandle = inner.value
	_, frames := positions.getFromRequest(child)
	require.Len(t, frames, 6)
	locations := make([]string, 0, len(frames))
	for _, frame := range frames {
		locations = append(locations, frame.SourcePosition)
	}
	assert.Equal(t, []string{
		"", "project:///inner.py#2", "", "project:///outer.py#2", "", "project:///main.py#2",
	}, locations)
	assert.Equal(t, apitype.StackFrameOriginPulumi, frames[0].Origin)
	assert.Empty(t, frames[0].SourcePosition)
	assert.Equal(t, "inner", frames[0].Boundary.ResourceName)
	assert.Equal(t, "outer", frames[2].Boundary.ResourceName)
	assert.Equal(t, apitype.StackTraceBoundaryKindProgram, frames[4].Boundary.Kind)
	assert.Equal(t, "project:///outer.py#2", frames[2].Boundary.CallSite)
	assert.Equal(t, "provider.inner", frames[1].Module)
	assert.Equal(t, "__main__", frames[5].Module)
	// Reusing the parent capture must not mutate its earlier sections.
	_, again := positions.getFromRequest(innerRequest)
	assert.Equal(t, "outer", again[0].Boundary.ResourceName)
	assert.Equal(t, apitype.StackTraceBoundaryKindProgram, again[2].Boundary.Kind)
}

func TestResourceMonitorRequiresRunToken(t *testing.T) {
	t.Setenv("PULUMI_GRPC_AUTH", "require")

	plugctx, err := plugin.NewContext(t.Context(),
		&deploytest.NoopSink{}, &deploytest.NoopSink{},
		deploytest.NewPluginHostF(nil, nil, nil, nil, nil)(),
		nil, "", nil, false, nil, nil)
	require.NoError(t, err)

	programComplete := &promise.CompletionSource[struct{}]{}
	programComplete.Fulfill(struct{}{})
	mon, err := newResourceMonitor(&evalSource{
		plugctx: plugctx,
		runinfo: &EvalRunInfo{
			Proj:   &workspace.Project{Name: "proj"},
			Target: &Target{Name: tokens.MustParseStackName("dev")},
		},
	}, &providerSourceMock{}, nil, nil, nil, nil, programComplete.Promise(), nil, nil,
		opentracing.SpanFromContext(t.Context()))
	require.NoError(t, err)

	call := func(dialOpts ...grpc.DialOption) error {
		conn, err := grpc.NewClient(mon.Address(),
			append(dialOpts, grpc.WithTransportCredentials(insecure.NewCredentials()))...)
		require.NoError(t, err)
		defer func() { require.NoError(t, conn.Close()) }()
		_, err = pulumirpc.NewResourceMonitorClient(conn).GetDeploymentInfo(t.Context(), &emptypb.Empty{})
		return err
	}

	require.Equal(t, codes.Unauthenticated, status.Code(call()))
	require.NoError(t, call(rpcutil.AuthDialOptions(plugctx.RunToken())...))
}

func TestCallbacksClientSendsRunToken(t *testing.T) {
	t.Parallel()

	cancel := make(chan bool)
	handle, err := rpcutil.ServeWithOptions(rpcutil.ServeOptions{
		Cancel: cancel,
		Init: func(srv *grpc.Server) error {
			pulumirpc.RegisterCallbacksServer(srv, pulumirpc.UnimplementedCallbacksServer{})
			return nil
		},
		Options: rpcutil.AuthServerInterceptors(plugin.RunToken(), rpcutil.AuthModeRequire),
	})
	require.NoError(t, err)
	t.Cleanup(func() { close(cancel); <-handle.Done })

	rm := &resmon{callbacks: map[string]*CallbacksClient{}}
	client, err := rm.GetCallbacksClient("127.0.0.1:" + strconv.Itoa(handle.Port))
	require.NoError(t, err)
	_, err = client.Invoke(t.Context(), &pulumirpc.CallbackInvokeRequest{})
	require.Equal(t, codes.Unimplemented, status.Code(err))
}
