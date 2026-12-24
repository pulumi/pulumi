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

package npm

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/blang/semver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPnpmAllowBuildScripts runs allowBuildScripts against a fake pnpm executable that prints a fixed value for
// `pnpm config get` and records the arguments of `pnpm config set`. pnpm >= 12 prints "null" for an unset setting.
func TestPnpmAllowBuildScripts(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the fake pnpm executable is a shell script")
	}

	for _, tc := range []struct {
		name        string
		version     string
		current     string
		expectedSet string
	}{
		{
			name:        "pnpm 12 prints null for an unset allowBuilds",
			version:     "12.3.4",
			current:     "null",
			expectedSet: `config set allowBuilds {"foo@file:./sdk":true} --location project --json`,
		},
		{
			name:        "pnpm 11 prints undefined for an unset allowBuilds",
			version:     "11.0.0",
			current:     "undefined",
			expectedSet: `config set allowBuilds {"foo@file:./sdk":true} --location project --json`,
		},
		{
			name:        "existing allowBuilds entries are kept",
			version:     "11.0.0",
			current:     `{"bar@file:./bar":true}`,
			expectedSet: `config set allowBuilds {"bar@file:./bar":true,"foo@file:./sdk":true} --location project --json`,
		},
		{
			name:        "pnpm 10 prints null for an unset onlyBuiltDependencies",
			version:     "10.34.2",
			current:     "null",
			expectedSet: `config set onlyBuiltDependencies ["foo@file:./sdk"] --location project --json`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			record := filepath.Join(dir, "set-args")
			shim := filepath.Join(dir, "pnpm")
			writeFile(t, shim, `#!/bin/sh
case "$1 $2" in
	"config get") echo '`+tc.current+`' ;;
	"config set") printf '%s' "$*" > "`+record+`" ;;
	*) echo "unexpected args: $*" >&2; exit 1 ;;
esac
`)
			require.NoError(t, os.Chmod(shim, 0o700))

			pm := &pnpmManager{executable: shim}
			err := pm.allowBuildScripts(t.Context(), semver.MustParse(tc.version), dir, "foo", "./sdk")
			require.NoError(t, err)

			set, err := os.ReadFile(record)
			require.NoError(t, err)
			assert.Equal(t, tc.expectedSet, string(set))
		})
	}
}

// TestPnpmAllowBuildScriptsWorkspace checks that, when the project is a package inside a pnpm workspace,
// allowBuildScripts writes the allowlist with the workspace root as the working directory and keys the linked SDK
// relative to that root (pnpm keys local directory dependencies relative to the workspace root). Outside a pnpm
// workspace, the project directory and the project-relative path are kept. See https://github.com/pulumi/pulumi/issues/25219.
func TestPnpmAllowBuildScriptsWorkspace(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the fake pnpm executable is a shell script")
	}

	for _, tc := range []struct {
		name string
		// setup lays out the project under root and returns the project directory.
		setup func(t *testing.T, root string) string
		// expectedDir returns the directory pnpm should be invoked in, given the root and the project directory.
		expectedDir func(root, project string) string
		expectedKey string
	}{
		{
			name: "project inside a pnpm workspace uses the workspace root and a root-relative path",
			setup: func(t *testing.T, root string) string {
				writeFile(t, filepath.Join(root, "package.json"), `{"name":"root","private":true}`)
				writeFile(t, filepath.Join(root, "pnpm-workspace.yaml"), "packages:\n  - \"packages/*\"\n")
				project := filepath.Join(root, "packages", "infra")
				writeFile(t, filepath.Join(project, "package.json"), `{"name":"infra"}`)
				return project
			},
			expectedDir: func(root, _ string) string { return root },
			expectedKey: "@pulumi/random@file:packages/infra/sdks/random",
		},
		{
			name: "project inside an npm/yarn workspace without pnpm-workspace.yaml keeps the project directory",
			setup: func(t *testing.T, root string) string {
				writeFile(t, filepath.Join(root, "package.json"),
					`{"name":"root","private":true,"workspaces":["packages/*"]}`)
				project := filepath.Join(root, "packages", "infra")
				writeFile(t, filepath.Join(project, "package.json"), `{"name":"infra"}`)
				return project
			},
			expectedDir: func(_, project string) string { return project },
			expectedKey: "@pulumi/random@file:sdks/random",
		},
		{
			name: "project outside a workspace keeps the project directory",
			setup: func(t *testing.T, root string) string {
				writeFile(t, filepath.Join(root, "package.json"), `{"name":"solo"}`)
				return root
			},
			expectedDir: func(_, project string) string { return project },
			expectedKey: "@pulumi/random@file:sdks/random",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			project := tc.setup(t, root)

			shimDir := t.TempDir()
			record := filepath.Join(shimDir, "record")
			shim := filepath.Join(shimDir, "pnpm")
			writeFile(t, shim, "#!/bin/sh\n"+
				"case \"$1 $2\" in\n"+
				"\t\"config get\") echo undefined ;;\n"+
				"\t\"config set\") pwd -P > \""+record+".dir\"; printf '%s' \"$*\" > \""+record+".args\" ;;\n"+
				"\t*) echo \"unexpected args: $*\" >&2; exit 1 ;;\n"+
				"esac\n")
			require.NoError(t, os.Chmod(shim, 0o700))

			pm := &pnpmManager{executable: shim}
			err := pm.allowBuildScripts(t.Context(), semver.MustParse("11.0.0"), project, "@pulumi/random", "sdks/random")
			require.NoError(t, err)

			gotDir, err := os.ReadFile(record + ".dir")
			require.NoError(t, err)
			wantDir, err := filepath.EvalSymlinks(tc.expectedDir(root, project))
			require.NoError(t, err)
			assert.Equal(t, wantDir, strings.TrimSpace(string(gotDir)), "directory pnpm was invoked in")

			args, err := os.ReadFile(record + ".args")
			require.NoError(t, err)
			assert.Equal(t, `config set allowBuilds {"`+tc.expectedKey+`":true} --location project --json`, string(args))
		})
	}
}
