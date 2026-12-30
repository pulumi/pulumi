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
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func stubOptions(t *testing.T, failOnRegexp string) (*ProgramTestOptions, func() []string) {
	t.Helper()
	dir := t.TempDir()
	bin, log := filepath.Join(dir, "pulumi"), filepath.Join(dir, "log")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	output, err := exec.Command("go", "build", "-o", bin,
		"github.com/pulumi/pulumi/sdk/v3/go/common/testing/testdata/stub-pulumi").CombinedOutput()
	require.NoError(t, err, "%s", output)
	project := filepath.Join(dir, "project")
	require.NoError(t, os.Mkdir(project, 0o700))
	require.NoError(t, os.WriteFile(
		filepath.Join(project, "Pulumi.yaml"), []byte("name: stub\nruntime: yaml\n"), 0o600))
	t.Setenv("STUB_LOG", log)
	t.Setenv("STUB_FAIL", failOnRegexp)
	t.Setenv("PULUMI_TEST_USE_SERVICE", "")
	// ProgramTest keeps the directories of failed and unfinished tests.
	temp := filepath.Join(dir, "temp")
	require.NoError(t, os.Mkdir(temp, 0o700))
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, temp)
	}
	t.Setenv("PULUMI_FAILED_TESTS_DIR", "")

	return stubProgram(project, bin), func() []string {
		contents, err := os.ReadFile(log)
		require.NoError(t, err)
		var cleanup []string
		for line := range strings.Lines(string(contents)) {
			line = line[strings.LastIndex(line, "|")+1:]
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

func stubProgram(dir, bin string) *ProgramTestOptions {
	return &ProgramTestOptions{
		Dir:                dir,
		Bin:                bin,
		CloudURL:           "file://" + filepath.ToSlash(filepath.Dir(dir)),
		Config:             map[string]string{"key": "value"},
		CreateEnvironments: []Environment{{Name: "env"}},
		NoParallel:         true,
		Quick:              true,
	}
}

//nolint:paralleltest // sets environment variables
func TestProgramTestStackCleanup(t *testing.T) {
	removed := []string{"destroy", "stack rm", "env rm"}
	tests := []struct {
		name       string
		failOn     string
		markFailed bool
		force      string
		cleanup    bool
		wantOutput []string
		want       []string
	}{
		{name: "success", want: removed},
		{name: "stack init fails", failOn: "^stack init", force: "true", wantOutput: []string{"initializing test project"}},
		{
			name: "config fails", failOn: "^config",
			wantOutput: []string{"initializing test project"}, want: []string{"destroy", "stack rm"},
		},
		{name: "update fails", failOn: "^up", wantOutput: []string{"initial failure"}, want: removed},
		{
			name: "update fails, destroy on cleanup", failOn: "^up", cleanup: true,
			wantOutput: []string{"initial failure"}, want: []string{"destroy"},
		},
		{
			name: "update fails, destroy on cleanup, forced", failOn: "^up", cleanup: true, force: "true",
			wantOutput: []string{"initial failure"}, want: removed,
		},
		{
			name: "marked as failed", markFailed: true,
			wantOutput: []string{"marked as failed"}, want: []string{"destroy"},
		},
		{
			name: "marked as failed, forced", markFailed: true, force: "true",
			wantOutput: []string{"marked as failed"}, want: removed,
		},
		{
			name: "destroy fails", failOn: "^destroy",
			wantOutput: []string{"destroy --non-interactive"}, want: []string{"destroy"},
		},
		{
			name: "destroy fails, forced", failOn: "^destroy", force: "true",
			wantOutput: []string{"destroy --non-interactive"}, want: []string{"destroy", "stack rm --force", "env rm"},
		},
		{
			name: "stack rm fails, forced", failOn: "^stack rm --yes$", force: "true",
			wantOutput: []string{"exit status 1"}, want: []string{"destroy", "stack rm", "stack rm --force", "env rm"},
		},
		{
			name: "env init fails", failOn: "^env init",
			wantOutput: []string{"initializing test project"}, want: removed,
		},
		{name: "env rm fails", failOn: "^env rm", wantOutput: []string{"exit status 1"}, want: removed},
		{
			name: "config and destroy fail", failOn: "^(config|destroy)",
			wantOutput: []string{"initializing test project", "destroy --non-interactive"}, want: []string{"destroy"},
		},
		{
			name: "update and destroy fail", failOn: "^(up|destroy)",
			wantOutput: []string{"initial failure", "destroy --non-interactive"}, want: []string{"destroy"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts, cleanup := stubOptions(t, tt.failOn)

			// A separate process, because a failing subtest would fail this test too.
			cmd := exec.Command(os.Args[0], "-test.v", "-test.run=^TestProgramTestHelper$")
			cmd.Env = append(os.Environ(),
				"PROGRAM_TEST_HELPER_DIR="+opts.Dir,
				"PROGRAM_TEST_HELPER_BIN="+opts.Bin,
				fmt.Sprintf("PROGRAM_TEST_HELPER_MARK_FAILED=%t", tt.markFailed),
				fmt.Sprintf("PROGRAM_TEST_HELPER_CLEANUP=%t", tt.cleanup),
				ptesting.ForceStackRemovalEnvVar+"="+tt.force)
			output, err := cmd.CombinedOutput()

			assert.Equal(t, len(tt.wantOutput) > 0, err != nil, "%s", output)
			_, failure, _ := strings.Cut(string(output), "Error Trace:")
			for _, want := range tt.wantOutput {
				assert.Contains(t, failure, want)
			}
			assert.Equal(t, tt.want, cleanup())
		})
	}
}

//nolint:paralleltest // run by TestProgramTestStackCleanup
func TestProgramTestHelper(t *testing.T) {
	dir := os.Getenv("PROGRAM_TEST_HELPER_DIR")
	if dir == "" {
		t.Skip("run by TestProgramTestStackCleanup")
	}
	opts := stubProgram(dir, os.Getenv("PROGRAM_TEST_HELPER_BIN"))
	opts.DestroyOnCleanup = os.Getenv("PROGRAM_TEST_HELPER_CLEANUP") == "true"
	if os.Getenv("PROGRAM_TEST_HELPER_MARK_FAILED") == "true" {
		opts.PrePulumiCommand = func(verb string) (func(error) error, error) {
			if verb == "up" {
				assert.Fail(t, "marked as failed")
			}
			return nil, nil
		}
	}
	ProgramTest(t, opts)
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
		{"destroy fails", "^destroy", "", false, []string{"destroy"}},
		{"destroy fails, forced", "^destroy", "true", false, []string{"destroy", "stack rm --force", "env rm"}},
		{"skip removal", "", "", true, []string{"destroy", "env rm"}},
		{"skip removal, forced", "", "true", true, []string{"destroy", "stack rm --force", "env rm"}},
		{"destroyed, forced", "", "true", false, []string{"destroy", "stack rm", "env rm"}},
		{"stack rm fails", "^stack rm", "", false, []string{"destroy", "stack rm"}},
		{
			"unforced stack rm fails, forced", "^stack rm --yes$", "true", false,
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
				t.Cleanup(pt.TestCleanUp)
				require.NoError(t, pt.TestLifeCycleInitialize())
				err := pt.TestLifeCycleDestroy()
				assert.Equal(t, tt.failOn != "", err != nil, "%v", err)
			})

			assert.Equal(t, tt.want, cleanup())
		})
	}
}

func TestDestroyCanBeRetried(t *testing.T) {
	opts, cleanup := stubOptions(t, "^destroy")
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

func TestAbandonedStackCleanup(t *testing.T) {
	removed := []string{"destroy", "stack rm", "env rm"}
	tests := []struct {
		name    string
		force   string
		cleanUp bool
		want    []string
	}{
		{"default", "", false, nil},
		{"default, TestCleanUp", "", true, nil},
		{"forced", "true", false, removed},
		{"forced, TestCleanUp", "true", true, removed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts, cleanup := stubOptions(t, "")
			t.Setenv(ptesting.ForceStackRemovalEnvVar, tt.force)

			t.Run("test", func(t *testing.T) {
				pt := ProgramTestManualLifeCycle(t, opts)
				require.NoError(t, pt.TestLifeCyclePrepare())
				require.NoError(t, pt.TestLifeCycleInitialize())
				if tt.cleanUp {
					pt.TestFinished = true
					pt.TestCleanUp()
					assert.NoDirExists(t, pt.GetTmpDir())
					assert.Equal(t, tt.want, cleanup())
				}
			})

			assert.Equal(t, tt.want, cleanup())
		})
	}
}

func TestEnvironmentsRemovedOnce(t *testing.T) {
	opts, cleanup := stubOptions(t, "")
	t.Setenv(ptesting.ForceStackRemovalEnvVar, "")

	pt := ProgramTestManualLifeCycle(t, opts)
	require.NoError(t, pt.TestLifeCyclePrepare())
	t.Cleanup(pt.TestCleanUp)
	require.NoError(t, pt.TestLifeCycleInitialize())
	require.NoError(t, pt.TestLifeCycleDestroy())
	require.NoError(t, pt.TestLifeCycleDestroy())
	assert.Equal(t, []string{"destroy", "stack rm", "env rm", "destroy", "stack rm"}, cleanup())
}
