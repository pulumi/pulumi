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

package testing

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func buildStubPulumi(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "pulumi")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	output, err := exec.Command("go", "build", "-o", bin, "./testdata/stub-pulumi").CombinedOutput()
	require.NoError(t, err, "%s", output)
	return bin
}

//nolint:paralleltest // sets environment variables
func TestStackRemover(t *testing.T) {
	const destroy = "project|file://a|destroy --yes --skip-preview --non-interactive --stack dev"
	const remove = "project|file://a|stack rm --yes --preserve-config --stack dev"

	tests := []struct {
		name         string
		testFails    bool
		destroyError string
		force        string
		want         []string
	}{
		{"passed", false, "", "", []string{destroy, remove}},
		{"passed, forced", false, "", "true", []string{destroy, remove}},
		{"failed", true, "", "", nil},
		{"failed, forced", true, "", "true", []string{destroy, remove}},
		{"destroy fails", false, "boom", "", []string{destroy}},
		{"destroy fails, forced", false, "boom", "true", []string{destroy, remove + " --force"}},
		{"already removed", false, "error: no stack named 'dev' found", "true", []string{destroy}},
	}
	bin := buildStubPulumi(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := filepath.Join(t.TempDir(), "log")
			require.NoError(t, os.WriteFile(log, nil, 0o600))
			t.Setenv(pulumiBinaryPathEnvVar, bin)
			t.Setenv("STUB_LOG", log)
			if tt.destroyError != "" {
				t.Setenv("STUB_FAIL", "^destroy")
				t.Setenv("STUB_ERROR", tt.destroyError)
			}
			t.Setenv(ForceStackRemovalEnvVar, tt.force)

			// A separate process, because a failing subtest would fail this test too.
			cmd := exec.Command(os.Args[0], "-test.run=^TestStackRemoverHelper$")
			cmd.Env = append(os.Environ(), fmt.Sprintf("STACK_REMOVER_HELPER_FAIL=%t", tt.testFails))
			output, err := cmd.CombinedOutput()
			assert.Equal(t, tt.testFails, err != nil, "%s", output)

			contents, err := os.ReadFile(log)
			require.NoError(t, err)
			var got []string
			for line := range strings.Lines(string(contents)) {
				got = append(got, strings.TrimSpace(line))
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

//nolint:paralleltest // run by TestStackRemover
func TestStackRemoverHelper(t *testing.T) {
	fail := os.Getenv("STACK_REMOVER_HELPER_FAIL")
	if fail == "" {
		t.Skip("run by TestStackRemover")
	}
	e := NewEnvironment(t)
	defer e.DeleteEnvironment()
	defer func() { assert.Equal(t, "file://b", e.Backend) }()

	e.CWD = filepath.Join(e.RootPath, "project")
	require.NoError(t, os.Mkdir(e.CWD, 0o700))
	e.Backend = "file://a"
	defer e.StackRemover("dev")()
	e.CWD, e.Backend = e.RootPath, "file://b"

	require.Equal(t, "false", fail)
}
