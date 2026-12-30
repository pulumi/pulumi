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

//go:build windows

package executable

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIsExecutableOnWindows(t *testing.T) {
	t.Parallel()

	exe, err := os.Executable()
	require.NoError(t, err)

	isExec, err := IsExecutable(exe)
	require.NoError(t, err)
	require.True(t, isExec)
}

func TestIsExecutableNotPEOnWindows(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "main.a")
	require.NoError(t, os.WriteFile(path, []byte("!<arch>\n"), 0o600))

	isExec, err := IsExecutable(path)
	require.NoError(t, err)
	require.False(t, isExec)
}

func TestIsExecutableMissingOnWindows(t *testing.T) {
	t.Parallel()

	_, err := IsExecutable(filepath.Join(t.TempDir(), "missing.exe"))
	require.ErrorIs(t, err, os.ErrNotExist)
}
