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

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeGoLimitEnv, when set, makes the test binary act as a fake 'go' command for 'go list -m -json' and
// 'go mod download -json'. It fails like the operating system would when the module paths passed to it
// are longer than the value of the variable, and otherwise reports each module.
const fakeGoLimitEnv = "PULUMI_TEST_FAKE_GO_LIMIT"

func TestMain(m *testing.M) {
	if limit, ok := os.LookupEnv(fakeGoLimitEnv); ok {
		os.Exit(fakeGo(limit, os.Args[1:]))
	}
	os.Exit(m.Run())
}

// fakeGo is the fake 'go' command (see fakeGoLimitEnv). It returns the exit code.
func fakeGo(limit string, args []string) int {
	maxLength, err := strconv.Atoi(limit)
	if err != nil || len(args) < 3 {
		fmt.Fprintln(os.Stderr, "unexpected fake go invocation:", limit, args)
		return 2
	}
	// args: list -m -json <paths...>, or mod download -json <paths...>
	paths := args[3:]
	if length := len(strings.Join(paths, " ")); length > maxLength {
		fmt.Fprintf(os.Stderr, "argument list too long: %d > %d\n", length, maxLength)
		return 1
	}
	enc := json.NewEncoder(os.Stdout)
	for _, path := range paths {
		if err := enc.Encode(modInfo{Path: path, Version: "v1.0.0", Dir: "/modcache/" + path}); err != nil {
			return 2
		}
	}
	return 0
}

//nolint:paralleltest // sets an environment variable
func TestModuleCommandsStayUnderCommandLineLimit(t *testing.T) {
	// A program with this many dependencies passes about 100,000 characters of module paths, three times
	// the 32,767 characters a Windows command line can hold.
	modulePaths := make([]string, 0, 2000)
	for i := range 2000 {
		modulePaths = append(modulePaths, fmt.Sprintf("example.com/organization/a-fairly-long-module-name-%04d", i))
	}

	gobin, err := os.Executable()
	require.NoError(t, err)
	t.Setenv(fakeGoLimitEnv, "32767")

	for name, run := range map[string]func() ([]modInfo, error){
		"go list":         func() ([]modInfo, error) { return goListModules(t.Context(), gobin, t.TempDir(), modulePaths) },
		"go mod download": func() ([]modInfo, error) { return goModDownload(t.Context(), gobin, t.TempDir(), modulePaths) },
	} {
		t.Run(name, func(t *testing.T) {
			modules, err := run()
			require.NoError(t, err)
			require.Len(t, modules, len(modulePaths))
			for i, module := range modules {
				assert.Equal(t, modulePaths[i], module.Path)
				assert.Equal(t, "/modcache/"+modulePaths[i], module.Dir)
			}
		})
	}
}

func TestBatchModulePaths(t *testing.T) {
	t.Parallel()

	assert.Empty(t, batchModulePaths(nil))
	assert.Equal(t, [][]string{{"a", "b"}}, batchModulePaths([]string{"a", "b"}))

	long := strings.Repeat("x", maxModulePathsLength)
	assert.Equal(t, [][]string{{"a"}, {long}, {"b"}}, batchModulePaths([]string{"a", long, "b"}),
		"a path longer than the limit gets a batch of its own")
}
