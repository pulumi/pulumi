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
	"strings"
	"testing"

	"github.com/blang/semver"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	"github.com/pulumi/pulumi/pkg/v3/engine"
	lt "github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/framework"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/deploytest"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/result"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/rpcutil/rpcerror"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

func TestProviderMissingConfigTargetsStack(t *testing.T) {
	t.Parallel()

	p := &lt.TestPlan{Project: "app", Stack: "prod"}
	loader := deploytest.NewProviderLoader("aws", semver.MustParse("1.0.0"),
		func() (plugin.Provider, error) {
			return &deploytest.Provider{
				ConfigureF: func(context.Context, plugin.ConfigureRequest) (plugin.ConfigureResponse, error) {
					return plugin.ConfigureResponse{}, rpcerror.WithDetails(
						rpcerror.New(codes.InvalidArgument, "provider configuration incomplete"),
						&pulumirpc.ConfigureErrorMissingKeys{
							MissingKeys: []*pulumirpc.ConfigureErrorMissingKeys_MissingKey{
								{Name: "aws:region", Description: "The region"},
							},
						})
				},
			}, nil
		}, deploytest.WithGrpc)

	program := deploytest.NewLanguageRuntimeF(func(_ plugin.RunInfo, monitor *deploytest.ResourceMonitor) error {
		_, err := monitor.RegisterResource(providers.MakeProviderType("aws"), "provider", true)
		return err
	})
	target := p.GetTarget(t, nil)
	target.QualifiedStackName = "acme/app/prod"
	options := lt.TestUpdateOptions{
		T: t, SkipDisplayTests: true,
		HostF: deploytest.NewPluginHostF(nil, nil, program, nil, nil, loader),
	}
	_, err := lt.TestOp(engine.Update).Run(p.GetProject(), target, options, false, nil,
		func(_ workspace.Project, _ deploy.Target, _ engine.JournalEntries, events []engine.Event, err error) error {
			require.True(t, result.IsBail(err))
			var messages strings.Builder
			for _, event := range events {
				if event.Type == engine.DiagEvent {
					messages.WriteString(event.Payload().(engine.DiagEventPayload).Message)
				}
			}
			require.Contains(t, messages.String(), `missing required configuration key "aws:region": The region`)
			require.Contains(t, messages.String(), "`pulumi config set aws:region <value> --stack acme/app/prod`")
			return nil
		})
	require.NoError(t, err)
}
