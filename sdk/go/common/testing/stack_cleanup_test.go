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
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const stubPulumi = `#!/bin/sh
[ -d "$PULUMI_HOME" ] || exit 1
echo "$(basename "$PWD")|$PULUMI_BACKEND_URL|$*" >> "$STUB_LOG"
if [ "$1" = destroy ] && [ -n "$STUB_DESTROY_ERROR" ]; then
  echo "$STUB_DESTROY_ERROR" >&2
  exit 1
fi
`

// useStubPulumi puts a stub in place of the CLI and returns a function that reads the commands it received.
func useStubPulumi(t *testing.T, destroyError string) func() []string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stub is a shell script")
	}
	dir := t.TempDir()
	bin, log := filepath.Join(dir, "pulumi"), filepath.Join(dir, "log")
	require.NoError(t, os.WriteFile(bin, []byte(stubPulumi), 0o700)) //nolint:gosec // must be executable
	t.Setenv(pulumiBinaryPathEnvVar, bin)
	t.Setenv("STUB_LOG", log)
	t.Setenv("STUB_DESTROY_ERROR", destroyError)
	return func() []string {
		contents, err := os.ReadFile(log)
		require.NoError(t, err)
		return strings.Split(strings.TrimSpace(string(contents)), "\n")
	}
}

func TestStackRemovedAtTestEnd(t *testing.T) {
	const destroy = "project|file://a|destroy --yes --skip-preview --non-interactive --stack dev"
	const remove = "project|file://a|stack rm --yes --preserve-config"

	tests := []struct {
		name         string
		destroyError string
		force        string
		want         []string
	}{
		{"destroyed", "", "", []string{destroy, remove + " --force --stack dev"}},
		{"destroy fails", "boom", "", []string{destroy, remove + " --stack dev"}},
		{"destroy fails, forced", "boom", "true", []string{destroy, remove + " --force --stack dev"}},
		{"already removed", "error: no stack named 'dev' found", "true", []string{destroy}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			commands := useStubPulumi(t, tt.destroyError)
			t.Setenv(ForceStackRemovalEnvVar, tt.force)

			t.Run("test", func(t *testing.T) {
				e := NewEnvironment(t)
				e.CWD = filepath.Join(e.RootPath, "project")
				require.NoError(t, os.Mkdir(e.CWD, 0o700))
				e.Backend = "file://a"
				e.StackInit("dev")
				e.CWD, e.Backend = e.RootPath, "file://b"
			})

			assert.Equal(t, append([]string{"project|file://a|stack init dev"}, tt.want...), commands())
		})
	}
}

//nolint:paralleltest // sets environment variables
func TestStacksRemovedOnce(t *testing.T) {
	commands := useStubPulumi(t, "")

	t.Run("test", func(t *testing.T) {
		e := NewEnvironment(t)
		e.RemoveStackOnExit("dev")
		e.Backend = "file://b"
		e.RemoveStacks()
		e.DeleteEnvironment()
		assert.Equal(t, "file://b", e.Backend)
	})

	require.Len(t, commands(), 2)
}

//nolint:paralleltest // sets environment variables
func TestStacksRemovedBeforeFiles(t *testing.T) {
	commands := useStubPulumi(t, "")

	t.Run("test", func(t *testing.T) {
		e := NewEnvironment(t)
		e.RemoveStackOnExit("dev")
		e.DeleteIfNotFailed()
		assert.NoDirExists(t, e.HomePath)
	})

	require.Len(t, commands(), 2)
}
