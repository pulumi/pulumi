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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/backend"
	"github.com/pulumi/pulumi/pkg/v3/resource/stack"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/encoding"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/testing/diagtest"
	"github.com/pulumi/pulumi/sdk/v3/go/common/workspace"
)

const persisterTestStackURN = "urn:pulumi:test-stack::testproj::pulumi:pulumi:Stack::testproj-test-stack"

// stepDeployment returns a valid deployment whose stack resource records step, so that tests can tell
// the checkpoints written at each step apart.
func stepDeployment(step int) apitype.TypedDeployment {
	return apitype.TypedDeployment{
		Version: apitype.DeploymentSchemaVersionCurrent,
		Deployment: &apitype.DeploymentV3{
			Resources: []apitype.ResourceV3{{
				URN:     persisterTestStackURN,
				Type:    "pulumi:pulumi:Stack",
				Outputs: map[string]any{"step": float64(step)},
			}},
		},
	}
}

// checkpointStep reads the checkpoint at key and returns the step recorded by stepDeployment, or -1 if
// the checkpoint has no resources.
func checkpointStep(t *testing.T, b *diyBackend, key string) float64 {
	t.Helper()

	byts, err := b.bucket.ReadAll(t.Context(), key)
	require.NoError(t, err)
	m := encoding.Compress(encoding.JSON, encoding.DetectCompression(byts))
	chk, _, _, err := stack.UnmarshalVersionedCheckpointToLatestCheckpoint(m, byts)
	require.NoError(t, err)
	if chk.Latest == nil || len(chk.Latest.Resources) == 0 {
		return -1
	}
	return chk.Latest.Resources[0].Outputs["step"].(float64)
}

// TestSnapshotPersisterSkipsLookupsAfterFirstSave verifies that once a persister has written a stack's
// checkpoint, later saves in the same operation write it directly: no listing to find the file, and no
// existence check or copy to back it up. Each of those is a round trip on remote backends, and the
// snapshot manager saves before and after every step.
func TestSnapshotPersisterSkipsLookupsAfterFirstSave(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// The compression the stack is created with.
		existingCompression encoding.Compression
		// The compression the operation writes with.
		compression encoding.Compression
		// The file the operation leaves as the stack's checkpoint.
		wantFile string
		// The file holding the checkpoint from before the operation.
		wantBackup string
		// Bucket calls expected from the first save, which finds and backs up the existing checkpoint.
		wantFirstList, wantFirstExists, wantFirstCopy, wantFirstDelete int
	}{
		{
			name:                "no compression",
			existingCompression: encoding.CompressionNone,
			compression:         encoding.CompressionNone,
			wantFile:            "test-stack.json",
			wantBackup:          "test-stack.json.bak",
			wantFirstList:       1,
			wantFirstExists:     1,
			wantFirstCopy:       1,
		},
		{
			name:                "gzip",
			existingCompression: encoding.CompressionGzip,
			compression:         encoding.CompressionGzip,
			wantFile:            "test-stack.json.gz",
			wantBackup:          "test-stack.json.gz.bak",
			wantFirstList:       1,
			wantFirstExists:     1,
			wantFirstCopy:       1,
		},
		{
			// The first save switches the stack to gzip, backing up and deleting the plain file. Later
			// saves must keep writing the gzip file and must not touch the plain one again.
			name:                "switching from none to gzip",
			existingCompression: encoding.CompressionNone,
			compression:         encoding.CompressionGzip,
			wantFile:            "test-stack.json.gz",
			wantBackup:          "test-stack.json.bak",
			wantFirstList:       1,
			wantFirstExists:     2,
			wantFirstCopy:       1,
			wantFirstDelete:     1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stateDir := t.TempDir()
			ctx := t.Context()
			project := &workspace.Project{Name: "testproj"}
			stacksDir := ".pulumi/stacks/testproj/"

			newBackend := func(compression encoding.Compression) *diyBackend {
				t.Helper()
				store := env.MapStore{}
				switch compression {
				case encoding.CompressionNone:
					// The default; no variable needed.
				case encoding.CompressionGzip:
					store[env.DIYBackendGzip.Var().Name()] = "true"
				case encoding.CompressionZstd:
					store[env.DIYBackendZstd.Var().Name()] = "true"
				}
				b, err := newDIYBackend(
					ctx, diagtest.LogSink(t),
					"file://"+filepath.ToSlash(stateDir),
					project,
					&diyBackendOptions{Env: env.NewEnv(store)},
				)
				require.NoError(t, err)
				return b
			}

			// Create the stack, with no resources, as the state before the operation.
			b := newBackend(tt.existingCompression)
			ref, err := b.ParseStackReference("test-stack")
			require.NoError(t, err)
			_, err = b.CreateStack(ctx, ref, "", nil, nil)
			require.NoError(t, err)

			b = newBackend(tt.compression)
			spy := &spyBucket{inner: b.bucket}
			b.bucket = spy
			persister := b.newSnapshotPersister(ctx, ref.(*diyBackendReference))

			require.NoError(t, persister.Save(stepDeployment(1)))
			assert.Equal(t, tt.wantFirstList, spy.listCalls, "first save: List calls")
			assert.Equal(t, tt.wantFirstExists, spy.existsCalls, "first save: Exists calls")
			assert.Equal(t, tt.wantFirstCopy, spy.copyCalls, "first save: Copy calls")
			assert.Equal(t, tt.wantFirstDelete, spy.deleteCalls, "first save: Delete calls")
			assert.Equal(t, 1, spy.writeCalls, "first save: WriteAll calls")

			const laterSaves = 3
			for step := 2; step <= 1+laterSaves; step++ {
				require.NoError(t, persister.Save(stepDeployment(step)))
			}
			assert.Equal(t, tt.wantFirstList, spy.listCalls, "later saves should not list the bucket")
			assert.Equal(t, tt.wantFirstExists, spy.existsCalls, "later saves should not check for the file")
			assert.Equal(t, tt.wantFirstCopy, spy.copyCalls, "later saves should not copy a backup")
			assert.Equal(t, tt.wantFirstDelete, spy.deleteCalls, "later saves should not delete anything")
			assert.Equal(t, 1+laterSaves, spy.writeCalls, "each later save should be a single write")

			// The checkpoint holds the last step, and the backup still holds the state from before the
			// operation rather than one of the operation's own intermediate checkpoints.
			assert.Equal(t, float64(1+laterSaves), checkpointStep(t, b, stacksDir+tt.wantFile))
			assert.Equal(t, float64(-1), checkpointStep(t, b, stacksDir+tt.wantBackup))

			// Exactly one checkpoint variant remains, so the stack reads back as the last step.
			for _, other := range []string{"test-stack.json", "test-stack.json.gz", "test-stack.json.zst"} {
				exists, err := spy.inner.Exists(ctx, stacksDir+other)
				require.NoError(t, err)
				assert.Equal(t, other == tt.wantFile, exists, "%s exists", other)
			}
			chk, _, _, err := b.getCheckpoint(ctx, ref.(*diyBackendReference))
			require.NoError(t, err)
			require.Len(t, chk.Latest.Resources, 1)
			assert.Equal(t, float64(1+laterSaves), chk.Latest.Resources[0].Outputs["step"])
		})
	}
}

// TestSnapshotPersisterKeepsCheckpointAfterIntegrityFailure verifies that a save whose deployment
// fails its integrity check, which is still written, counts as the persister's previous write: the next
// save neither lists the bucket nor replaces the pre-operation backup with the invalid checkpoint.
//
//nolint:paralleltest // mutates global configuration
func TestSnapshotPersisterKeepsCheckpointAfterIntegrityFailure(t *testing.T) {
	old := backend.DisableIntegrityChecking
	backend.DisableIntegrityChecking = false
	t.Cleanup(func() { backend.DisableIntegrityChecking = old })

	stateDir := t.TempDir()
	ctx := t.Context()
	project := &workspace.Project{Name: "testproj"}
	stacksDir := ".pulumi/stacks/testproj/"

	b, err := newDIYBackend(
		ctx, diagtest.LogSink(t),
		"file://"+filepath.ToSlash(stateDir),
		project,
		&diyBackendOptions{Env: env.NewEnv(env.MapStore{})},
	)
	require.NoError(t, err)
	ref, err := b.ParseStackReference("test-stack")
	require.NoError(t, err)
	_, err = b.CreateStack(ctx, ref, "", nil, nil)
	require.NoError(t, err)

	spy := &spyBucket{inner: b.bucket}
	b.bucket = spy
	persister := b.newSnapshotPersister(ctx, ref.(*diyBackendReference))

	// The same URN twice fails the integrity check, but the checkpoint is written regardless.
	invalid := stepDeployment(1)
	invalid.Deployment.Resources = append(invalid.Deployment.Resources, invalid.Deployment.Resources[0])
	require.ErrorContains(t, persister.Save(invalid), "snapshot integrity failure")
	require.Equal(t, 1, spy.listCalls)
	require.Equal(t, 1, spy.copyCalls)

	require.NoError(t, persister.Save(stepDeployment(2)))
	assert.Equal(t, 1, spy.listCalls, "the save after an integrity failure should not list the bucket")
	assert.Equal(t, 1, spy.copyCalls, "the save after an integrity failure should not copy a backup")
	assert.Equal(t, float64(2), checkpointStep(t, b, stacksDir+"test-stack.json"))
	assert.Equal(t, float64(-1), checkpointStep(t, b, stacksDir+"test-stack.json.bak"))
}
