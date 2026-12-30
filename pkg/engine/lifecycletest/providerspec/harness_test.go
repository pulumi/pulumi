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
	"runtime"
	"sync"
	"testing"

	"github.com/blang/semver"

	"github.com/pulumi/pulumi/pkg/v3/engine"
	lt "github.com/pulumi/pulumi/pkg/v3/engine/lifecycletest/framework"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy/deploytest"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

type itemOpts struct {
	inputs        property.Map
	ignoreChanges []string
	importID      resource.ID
	onOutputs     func(property.Map)
}

func defaultKVConfig() property.Map {
	return property.NewMap(map[string]property.Value{
		"namespace": property.New("default"),
		"apiToken":  property.New("tok-1").WithSecret(true),
	})
}

func runKVItem(
	t *testing.T,
	snap *deploy.Snapshot,
	dryRun bool,
	newServer func() pulumirpc.ResourceProviderServer,
	provInputs property.Map,
	opts itemOpts,
) (*deploy.Snapshot, []string, error) {
	t.Helper()

	v := semver.MustParse("1.0.0")
	loader := deploytest.NewProviderLoader("kv", v, func() (plugin.Provider, error) {
		return serveRefProvider(t, newServer())
	}, deploytest.WithHandshake, deploytest.WithoutGrpc)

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
		resp, err := monitor.RegisterResource("kv:index:Item", "itemA", true, deploytest.ResourceOptions{
			Inputs:        opts.inputs,
			IgnoreChanges: opts.ignoreChanges,
			ImportID:      opts.importID,
			Provider:      provRef.String(),
		})
		if err == nil && opts.onOutputs != nil {
			opts.onOutputs(resp.Outputs)
		}
		return err
	})

	return runKVOp(t, lt.TestOp(engine.Update), snap, dryRun, programF, loader)
}

func skipLifecycleTestOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("lifecycletest framework is not supported on windows (pulumi/pulumi#19675)")
	}
}

func runKVOp(
	t *testing.T,
	op lt.TestOp,
	snap *deploy.Snapshot,
	dryRun bool,
	programF deploytest.LanguageRuntimeFactory,
	loader *deploytest.ProviderLoader,
) (*deploy.Snapshot, []string, error) {
	t.Helper()
	skipLifecycleTestOnWindows(t)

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

	nextSnap, err := op.RunStep(p.GetProject(), p.GetTarget(t, snap), p.Options, dryRun, nil, validate, t.Name())
	return nextSnap, diagErrors, err
}
