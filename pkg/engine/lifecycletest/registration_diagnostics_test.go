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
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/blang/semver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	"github.com/pulumi/pulumi/pkg/v3/engine"
	lt "github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/framework"
	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/deploytest"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

func TestDefaultProviderCheckFailureAlreadyReported(t *testing.T) {
	t.Parallel()

	const message = "No valid credential sources found"
	loader := deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
		return &deploytest.Provider{
			CheckConfigF: func(_ context.Context, req plugin.CheckConfigRequest) (plugin.CheckConfigResponse, error) {
				return plugin.CheckConfigResponse{
					Properties: req.News,
					Failures:   []plugin.CheckConfigFailure{{Reason: message}},
				}, nil
			},
		}, nil
	})
	program := deploytest.NewLanguageRuntimeF(func(info plugin.RunInfo, _ *deploytest.ResourceMonitor) error {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		conn, err := grpc.NewClient(info.MonitorAddress, grpc.WithTransportCredentials(insecure.NewCredentials()))
		require.NoError(t, err)
		defer func() { require.NoError(t, conn.Close()) }()
		var trailers metadata.MD
		_, err = pulumirpc.NewResourceMonitorClient(conn).RegisterResource(ctx, &pulumirpc.RegisterResourceRequest{
			Type: "pkgA:index:Service", Name: "site", Custom: true,
		}, grpc.Trailer(&trailers))
		require.ErrorContains(t, err, "context canceled")
		assert.Contains(t, trailers.Get(plugin.ErrorAlreadyReportedTrailer), "true")
		return nil
	})
	plan := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t, HostF: deploytest.NewPluginHostF(nil, nil, program, nil, nil, loader), SkipDisplayTests: true,
		},
		Steps: []lt.TestStep{{
			Op: engine.Update, ExpectFailure: true,
			Validate: func(
				_ workspace.Project, _ deploy.Target, _ engine.JournalEntries, events []engine.Event, err error,
			) error {
				var diagnostics []engine.DiagEventPayload
				for _, event := range events {
					if event.Type == engine.DiagEvent {
						diagnostic := event.Payload().(engine.DiagEventPayload)
						if diagnostic.Severity == diag.Error {
							diagnostics = append(diagnostics, diagnostic)
						}
					}
				}
				require.Len(t, diagnostics, 1)
				assert.Contains(t, diagnostics[0].Message, message)
				assert.Contains(t, string(diagnostics[0].URN), "pulumi:providers:pkgA::default")
				return err
			},
		}},
	}
	plan.Run(t, nil)
}

func TestDeleteFailureDoesNotRenderSavedSourceContext(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "main.py")
	require.NoError(t, os.WriteFile(file, []byte("site = Service()\n"), 0o600))
	position := (&url.URL{Scheme: "file", Path: filepath.ToSlash(file), Fragment: "1"}).String()
	loader := deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
		return &deploytest.Provider{
			DeleteF: func(context.Context, plugin.DeleteRequest) (plugin.DeleteResponse, error) {
				return plugin.DeleteResponse{Status: resource.StatusOK}, errors.New("denied fixture delete")
			},
		}, nil
	})
	program := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:index:Service", "site", true, deploytest.ResourceOptions{
			SourcePosition: position,
			StackTrace:     []pkgresource.StackFrame{{SourcePosition: position}},
		})
		return err
	})
	plan := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t, HostF: deploytest.NewPluginHostF(nil, nil, program, nil, nil, loader), SkipDisplayTests: true,
		},
		Steps: []lt.TestStep{{Op: engine.Update, SkipPreview: true}},
	}
	snapshot := plan.Run(t, nil)

	require.NoError(t, os.WriteFile(file, []byte("other = OtherResource()\n"), 0o600))
	plan.Steps = []lt.TestStep{{
		Op: engine.DestroyV2, SkipPreview: true, ExpectFailure: true,
		Validate: func(
			_ workspace.Project, _ deploy.Target, _ engine.JournalEntries, events []engine.Event, err error,
		) error {
			for _, event := range events {
				if event.Type != engine.DiagEvent {
					continue
				}
				diagnostic := event.Payload().(engine.DiagEventPayload)
				if diagnostic.Severity != diag.Error || diagnostic.SourceContext == nil {
					continue
				}
				assert.Contains(t, diagnostic.Message, "denied fixture delete")
				assert.Empty(t, diagnostic.SourceContext.Rendered)
				return err
			}
			t.Error("expected diagnostic")
			return err
		},
	}}
	plan.Run(t, snapshot)
}

func TestConstructFailureShowsRegistrationExcerpt(t *testing.T) {
	t.Parallel()

	const source = "site = Service(port=0)"
	file := filepath.Join(t.TempDir(), "main.py")
	require.NoError(t, os.WriteFile(file, []byte(source+"\n"), 0o600))
	position := (&url.URL{Scheme: "file", Path: filepath.ToSlash(file), Fragment: "1"}).String()
	loader := deploytest.NewProviderLoader("pkgA", semver.MustParse("1.0.0"), func() (plugin.Provider, error) {
		return &deploytest.Provider{
			ConstructF: func(
				context.Context, plugin.ConstructRequest, *deploytest.ResourceMonitor,
			) (plugin.ConstructResponse, error) {
				return plugin.ConstructResponse{}, errors.New("denied fixture construct")
			},
		}, nil
	})
	program := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource("pkgA:index:Service", "site", false, deploytest.ResourceOptions{
			Remote:         true,
			SourcePosition: position,
			StackTrace:     []pkgresource.StackFrame{{SourcePosition: position}},
		})
		return err
	})
	plan := &lt.TestPlan{
		Options: lt.TestUpdateOptions{
			T: t, HostF: deploytest.NewPluginHostF(nil, nil, program, nil, nil, loader), SkipDisplayTests: true,
		},
		Steps: []lt.TestStep{{
			Op: engine.Update, SkipPreview: true, ExpectFailure: true,
			Validate: func(
				_ workspace.Project, _ deploy.Target, _ engine.JournalEntries, events []engine.Event, err error,
			) error {
				for _, event := range events {
					if event.Type != engine.DiagEvent {
						continue
					}
					diagnostic := event.Payload().(engine.DiagEventPayload)
					if diagnostic.Severity != diag.Error || diagnostic.SourceContext == nil {
						continue
					}
					assert.Contains(t, diagnostic.Message, "denied fixture construct")
					assert.NotContains(t, diagnostic.Message, source)
					rendered := colors.Never.Colorize(diagnostic.SourceContext.Rendered)
					assert.Contains(t, rendered, "main.py:1")
					assert.Contains(t, rendered, source)
					return err
				}
				t.Error("expected source context on the Construct diagnostic")
				return err
			},
		}},
	}
	plan.Run(t, nil)
}
