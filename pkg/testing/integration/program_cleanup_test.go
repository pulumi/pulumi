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

package integration

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const stubPulumi = `#!/bin/sh
echo "$*" >> "$STUB_LOG"
case "$*" in $STUB_FAIL) exit 1 ;; esac
`

// stubOptions returns options that run a stub CLI and a function that reads the cleanup commands it received.
// The stub fails commands matching the shell pattern failOn.
func stubOptions(t *testing.T, failOn string) (*ProgramTestOptions, func() []string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stub is a shell script")
	}
	dir := t.TempDir()
	bin, log := filepath.Join(dir, "pulumi"), filepath.Join(dir, "log")
	require.NoError(t, os.WriteFile(bin, []byte(stubPulumi), 0o700)) //nolint:gosec // must be executable
	project := filepath.Join(dir, "project")
	require.NoError(t, os.Mkdir(project, 0o700))
	require.NoError(t, os.WriteFile(
		filepath.Join(project, "Pulumi.yaml"), []byte("name: stub\nruntime: yaml\n"), 0o600))
	t.Setenv("STUB_LOG", log)
	t.Setenv("STUB_FAIL", failOn)
	t.Setenv("PULUMI_TEST_USE_SERVICE", "")

	opts := &ProgramTestOptions{
		Dir:                project,
		Bin:                bin,
		CloudURL:           "file://" + dir,
		Config:             map[string]string{"key": "value"},
		CreateEnvironments: []Environment{{Name: "env"}},
		NoParallel:         true,
		Quick:              true,
	}
	return opts, func() []string {
		contents, err := os.ReadFile(log)
		require.NoError(t, err)
		var cleanup []string
		for line := range strings.Lines(string(contents)) {
			for _, prefix := range []string{"destroy", "stack rm", "env rm"} {
				if strings.HasPrefix(line, prefix) {
					cleanup = append(cleanup, strings.Join(strings.Fields(line)[:len(strings.Fields(prefix))], " "))
					if strings.Contains(line, "--force") {
						cleanup[len(cleanup)-1] += " --force"
					}
				}
			}
		}
		return cleanup
	}
}

func TestProgramTestStackCleanup(t *testing.T) {
	tests := []struct {
		name    string
		failOn  string
		retain  string
		wantErr string
		want    []string
	}{
		{"success", "", "", "", []string{"destroy", "stack rm", "env rm"}},
		{"success, retain failed", "", "true", "", []string{"destroy", "stack rm", "env rm"}},
		{"stack init fails", "stack init*", "", "initializing test project", nil},
		{"config fails", "config*", "", "initializing test project", []string{"destroy", "stack rm"}},
		{"update fails", "up*", "", "initial failure", []string{"destroy", "stack rm", "env rm"}},
		{"update fails, retain failed", "up*", "true", "initial failure", []string{"destroy"}},
	}
	for _, destroyOnCleanup := range []bool{false, true} {
		for _, tt := range tests {
			t.Run(fmt.Sprintf("%s, destroyOnCleanup=%t", tt.name, destroyOnCleanup), func(t *testing.T) {
				opts, cleanup := stubOptions(t, tt.failOn)
				opts.DestroyOnCleanup = destroyOnCleanup
				t.Setenv(RetainFailedStacksEnvVar, tt.retain)
				t.Setenv(ptesting.ForceStackRemovalEnvVar, "")

				t.Run("test", func(t *testing.T) {
					err := ProgramTestManualLifeCycle(t, opts).TestLifeCycleInitAndDestroy()
					if tt.wantErr == "" {
						require.NoError(t, err)
					} else {
						require.ErrorContains(t, err, tt.wantErr)
					}
				})

				assert.Equal(t, tt.want, cleanup())
			})
		}
	}
}

func TestManualLifeCycleStackCleanup(t *testing.T) {
	tests := []struct {
		name        string
		failOn      string
		force       string
		skipRemoval bool
		want        []string
	}{
		{"destroyed", "", "", false, []string{"destroy", "stack rm", "env rm"}},
		{"destroy fails", "destroy*", "", false, []string{"destroy"}},
		{"destroy fails, forced", "destroy*", "true", false, []string{"destroy", "stack rm --force", "env rm"}},
		{"skip removal", "", "", true, []string{"destroy", "env rm"}},
		{"skip removal, forced", "", "true", true, []string{"destroy", "stack rm --force", "env rm"}},
		{"destroyed, forced", "", "true", false, []string{"destroy", "stack rm", "env rm"}},
		{"stack rm fails", "stack rm*", "", false, []string{"destroy", "stack rm"}},
		{
			"unforced stack rm fails, forced", "stack rm --yes", "true", false,
			[]string{"destroy", "stack rm", "stack rm --force", "env rm"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts, cleanup := stubOptions(t, tt.failOn)
			opts.SkipStackRemoval = tt.skipRemoval
			t.Setenv(ptesting.ForceStackRemovalEnvVar, tt.force)

			t.Run("test", func(t *testing.T) {
				pt := ProgramTestManualLifeCycle(t, opts)
				require.NoError(t, pt.TestLifeCyclePrepare())
				t.Cleanup(func() {
					pt.TestFinished = true
					pt.TestCleanUp()
					assert.NoDirExists(t, pt.GetTmpDir())
					assert.Equal(t, tt.want, cleanup())
				})
				require.NoError(t, pt.TestLifeCycleInitialize())
			})

			assert.Equal(t, tt.want, cleanup())
		})
	}
}

func TestDestroyCanBeRetried(t *testing.T) {
	opts, cleanup := stubOptions(t, "destroy*")
	t.Setenv(ptesting.ForceStackRemovalEnvVar, "")

	pt := ProgramTestManualLifeCycle(t, opts)
	require.NoError(t, pt.TestLifeCyclePrepare())
	t.Cleanup(pt.TestCleanUp)
	require.NoError(t, pt.TestLifeCycleInitialize())

	require.ErrorContains(t, pt.TestLifeCycleDestroy(), "did not succeed")
	t.Setenv("STUB_FAIL", "")
	require.NoError(t, pt.TestLifeCycleDestroy())
	assert.Equal(t, []string{"destroy", "destroy", "stack rm", "env rm"}, cleanup())
}

func TestStackRemovedWithoutExplicitCleanup(t *testing.T) {
	opts, cleanup := stubOptions(t, "")
	t.Setenv(ptesting.ForceStackRemovalEnvVar, "")

	t.Run("test", func(t *testing.T) {
		pt := ProgramTestManualLifeCycle(t, opts)
		require.NoError(t, pt.TestLifeCyclePrepare())
		require.NoError(t, pt.TestLifeCycleInitialize())
	})

	assert.Equal(t, []string{"destroy", "stack rm", "env rm"}, cleanup())
}
