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

package lifecycletest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/blang/semver"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/engine"
	lt "github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/framework"
	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/deploytest"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/result"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
)

func TestResourceFailureSourceContext(t *testing.T) {
	t.Parallel()
	const caller = "/test/program/main.py#3"
	const wrapper = "/test/sdk/resource.py#7"
	for _, test := range []struct {
		name, message string
		preview       bool
	}{
		{name: "check", message: "invalid fixture port"},
		{name: "create", message: "denied fixture create"},
		{name: "preview", message: "denied fixture create", preview: true},
		{name: "construct", message: "denied fixture construct"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			loader := deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
				return &deploytest.Provider{
					CheckF: func(_ context.Context, req plugin.CheckRequest) (plugin.CheckResponse, error) {
						response := plugin.CheckResponse{Properties: req.NewInputs}
						if test.name == "check" {
							response.Failures = []plugin.CheckFailure{{Property: "port", Reason: test.message}}
						}
						return response, nil
					},
					ConstructF: func(
						context.Context, plugin.ConstructRequest, *deploytest.ResourceMonitor,
					) (plugin.ConstructResponse, error) {
						return plugin.ConstructResponse{}, errors.New(test.message)
					},
					CreateF: func(context.Context, plugin.CreateRequest) (plugin.CreateResponse, error) {
						return plugin.CreateResponse{}, errors.New(test.message)
					},
				}, nil
			})
			program := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
				options := deploytest.ResourceOptions{
					Remote:         test.name == "construct",
					Inputs:         property.NewMap(map[string]property.Value{"port": property.New(0.0)}),
					SourcePosition: "file://" + caller,
					StackTrace: []pkgresource.StackFrame{
						{SourcePosition: "file://" + wrapper},
						{SourcePosition: "file://" + caller},
					},
				}
				_, err := monitor.RegisterResource("pkgA:index:Service", "site", !options.Remote, options)
				return err
			})
			plan := &lt.TestPlan{Options: lt.TestUpdateOptions{
				T: t, HostF: deploytest.NewPluginHostF(nil, nil, program, nil, nil, loader),
				SkipDisplayTests: true,
			}}
			validate := func(
				_ workspace.Project, _ deploy.Target, _ engine.JournalEntries, events []engine.Event, err error,
			) error {
				var contexts []*apitype.DiagnosticSourceContext
				for _, event := range events {
					if event.Type != engine.DiagEvent {
						continue
					}
					diagnostic := event.Payload().(engine.DiagEventPayload)
					if diagnostic.Severity == diag.Error && strings.Contains(diagnostic.Message, test.message) {
						require.NotNil(t, diagnostic.SourceContext)
						context := *diagnostic.SourceContext
						context.Rendered = ""
						contexts = append(contexts, &context)
					}
				}
				require.Equal(t, []*apitype.DiagnosticSourceContext{{
					SourcePosition: "project://" + caller,
					StackTrace: []apitype.StackFrameV1{
						{
							SourcePosition: "project://" + wrapper,
							Boundary: &apitype.StackTraceBoundaryV1{
								Kind:     apitype.StackTraceBoundaryKindProgram,
								CallSite: "project://" + caller,
							},
						},
						{SourcePosition: "project://" + caller},
					},
				}}, contexts)
				return err
			}
			_, err := lt.TestOp(engine.Update).RunStep(
				plan.GetProject(), plan.GetTarget(t, nil), plan.Options, test.preview, nil, validate, test.name,
			)
			require.True(t, result.IsBail(err), "expected the resource failure, got %v", err)
		})
	}
}
