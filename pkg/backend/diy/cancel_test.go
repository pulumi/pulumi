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

package diy

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/testing/diagtest"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

func TestCancelledUpdateDoesNotOverwriteNewerState(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	url := "file://" + filepath.ToSlash(t.TempDir())
	open := func() (*diyBackend, *diyBackendReference) {
		b, err := newDIYBackend(ctx, diagtest.LogSink(t), url,
			&workspace.Project{Name: "testproj"},
			&diyBackendOptions{Env: env.NewEnv(env.MapStore{})})
		require.NoError(t, err)
		ref, err := b.ParseStackReference("dev")
		require.NoError(t, err)
		return b, ref.(*diyBackendReference)
	}
	state := func(name string) apitype.TypedDeployment {
		d := &apitype.DeploymentV3{Resources: []apitype.ResourceV3{{
			URN:  resource.URN("urn:pulumi:dev::testproj::pkg:index:Res::" + name),
			Type: "pkg:index:Res",
		}}}
		d.Manifest.Magic = d.Manifest.NewMagic()
		return apitype.TypedDeployment{Version: 3, Deployment: d}
	}

	// Two backends on the same directory stand for two CLI processes.
	a, aRef := open()
	_, err := a.CreateStack(ctx, aRef, "", nil, nil)
	require.NoError(t, err)
	b, bRef := open()

	require.NoError(t, a.Lock(ctx, aRef)) // update A starts
	aSaver := a.newSnapshotPersister(ctx, aRef)

	require.NoError(t, b.CancelCurrentUpdate(ctx, bRef)) // pulumi cancel
	require.NoError(t, b.Lock(ctx, bRef))                 // update B starts
	require.NoError(t, b.newSnapshotPersister(ctx, bRef).Save(state("from-b")))

	aErr := aSaver.Save(state("from-a")) // A was never stopped

	chk, _, _, err := b.getCheckpoint(ctx, bRef)
	require.NoError(t, err)
	require.Len(t, chk.Latest.Resources, 1)
	require.Equal(t, "from-b", chk.Latest.Resources[0].URN.Name())
	require.Error(t, aErr)
}
