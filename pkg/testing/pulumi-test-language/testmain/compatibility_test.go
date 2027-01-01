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

package testmain

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGoTestCompatibility(t *testing.T) {
	t.Parallel()
	goTool, err := exec.LookPath("go")
	require.NoError(t, err)
	dir, err := filepath.Abs("testdata/fixture")
	require.NoError(t, err)
	binary := filepath.Join(t.TempDir(), "fixture.test")
	if os.PathSeparator == '\\' {
		binary += ".exe"
	}
	build := exec.CommandContext(t.Context(), goTool, "test", "-c", "-o", binary, ".")
	build.Dir = dir
	build.Env = append(os.Environ(), "GOWORK=off")
	output, err := build.CombinedOutput()
	require.NoError(t, err, "build fixture: %s", output)

	for _, tc := range []struct {
		name     string
		args     []string
		env      []string
		want     []string
		unwanted []string
		fails    bool
		exitCode int
	}{
		{
			name: "list without setup",
			args: []string{"-test.list=."},
			want: []string{
				"\nl1-empty\n", "\nl2-large-string\n", "TestNormal\n", "BenchmarkNormal\n", "FuzzNormal\n", "Example\n",
			},
			unwanted: []string{"internal-bad-schema", "language case:", "suite setup", "suite cleanup", "TestLanguage/"},
		},
		{
			name: "select a raw language name",
			args: []string{"-test.run=^l1-empty$", "-test.v"},
			want: []string{
				"=== RUN   l1-empty", "=== PAUSE l1-empty", "--- PASS: l1-empty", "case cleanup", "suite cleanup",
			},
			unwanted: []string{"=== RUN   TestNormal", "=== RUN   l2-large-string"},
		},
		{
			name:     "ordinary tests still work",
			args:     []string{"-test.run=^TestNormal$", "-test.v"},
			env:      []string{"TESTMAIN_SETUP_FAIL=1", "TESTMAIN_CLOSE_FAIL=1"},
			want:     []string{"--- PASS: TestNormal"},
			unwanted: []string{"language case:", "suite setup", "suite cleanup"},
		},
		{
			name: "setup and close surround skipped cases",
			args: []string{"-test.run=^l1-empty$", "-test.v"},
			env:  []string{"TESTMAIN_SKIP=l1-empty"},
			want: []string{"--- SKIP: l1-empty", "suite setup", "suite cleanup"},
		},
		{
			name:  "language failures propagate",
			args:  []string{"-test.run=^l1-empty$", "-test.v"},
			env:   []string{"TESTMAIN_FAIL=l1-empty"},
			want:  []string{"--- FAIL: l1-empty", "suite cleanup"},
			fails: true,
		},
		{
			name:  "ordinary failures propagate",
			args:  []string{"-test.run=^TestNormal$", "-test.v"},
			env:   []string{"TESTMAIN_FAIL=TestNormal"},
			want:  []string{"--- FAIL: TestNormal"},
			fails: true,
		},
		{
			name:  "timeout",
			args:  []string{"-test.run=^l1-empty$", "-test.timeout=100ms"},
			env:   []string{"TESTMAIN_SLEEP=l1-empty"},
			want:  []string{"test timed out"},
			fails: true,
		},
		{
			name:     "reject registration after Run",
			args:     []string{"-test.run=^TestNormal$", "-test.v"},
			env:      []string{"TESTMAIN_REGISTER_AFTER_RUN=1"},
			want:     []string{"--- PASS: TestNormal", "register tests before calling testing.M.Run"},
			fails:    true,
			exitCode: 1,
		},
		{
			name:     "registration errors exit one",
			args:     []string{"-test.list=."},
			env:      []string{"TESTMAIN_NIL_LANGUAGE=1"},
			want:     []string{"testmain: language must not be nil"},
			unwanted: []string{"suite setup", "suite cleanup"},
			fails:    true,
			exitCode: 1,
		},
		{
			name: "failed setup fails only language tests and still closes",
			args: []string{"-test.run=^(l1-empty|l2-large-string|TestNormal)$", "-test.v", "-test.count=2"},
			env:  []string{"TESTMAIN_SETUP_FAIL=1"},
			want: []string{
				"intentional setup failure", "--- FAIL: l1-empty", "--- FAIL: l2-large-string",
				"--- PASS: TestNormal", "suite setup", "suite cleanup",
			},
			unwanted: []string{"language case:", "case cleanup"},
			fails:    true,
			exitCode: 1,
		},
		{
			name: "failed close retains successful test results",
			args: []string{"-test.run=^(l1-empty|TestNormal)$", "-test.v"},
			env:  []string{"TESTMAIN_CLOSE_FAIL=1"},
			want: []string{
				"--- PASS: l1-empty", "--- PASS: TestNormal", "suite cleanup",
				"testmain: close language: intentional close failure",
			},
			fails:    true,
			exitCode: 1,
		},
		{
			name: "failed setup and close both report errors",
			args: []string{"-test.run=^(l1-empty|TestNormal)$", "-test.v"},
			env:  []string{"TESTMAIN_SETUP_FAIL=1", "TESTMAIN_CLOSE_FAIL=1"},
			want: []string{
				"intentional setup failure", "intentional close failure", "--- PASS: TestNormal", "suite cleanup",
			},
			unwanted: []string{"language case:"},
			fails:    true,
			exitCode: 1,
		},
		{
			name: "retain examples and fuzz seeds",
			args: []string{"-test.run=^(Example|FuzzNormal)$", "-test.v"},
			want: []string{"--- PASS: Example", "--- PASS: FuzzNormal"},
		},
		{
			name: "retain benchmarks",
			args: []string{"-test.run=^$", "-test.bench=^BenchmarkNormal$", "-test.benchtime=1x"},
			want: []string{"BenchmarkNormal", "PASS"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.CommandContext(t.Context(), binary, tc.args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), tc.env...)
			output, err := cmd.CombinedOutput()
			if tc.fails {
				var exitError *exec.ExitError
				require.ErrorAs(t, err, &exitError, "expected a failing test process: %s", output)
				if tc.exitCode != 0 {
					assert.Equal(t, tc.exitCode, exitError.ExitCode())
				}
			} else {
				require.NoError(t, err, "fixture: %s", output)
			}
			assert.LessOrEqual(t, strings.Count(string(output), "suite setup"), 1)
			assert.LessOrEqual(t, strings.Count(string(output), "suite cleanup"), 1)
			for _, want := range tc.want {
				assert.Contains(t, string(output), want)
			}
			for _, unwanted := range tc.unwanted {
				assert.NotContains(t, string(output), unwanted)
			}
		})
	}

	t.Run("profiling", func(t *testing.T) {
		t.Parallel()
		profile := filepath.Join(t.TempDir(), "cpu.out")
		cmd := exec.CommandContext(t.Context(), binary, "-test.run=^l1-empty$", "-test.cpuprofile="+profile)
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "fixture: %s", output)
		assert.NotContains(t, string(output), "can't start cpu profile")
		info, err := os.Stat(profile)
		require.NoError(t, err)
		assert.Positive(t, info.Size())
	})

	t.Run("count and shuffle", func(t *testing.T) {
		t.Parallel()
		cmd := exec.CommandContext(t.Context(), binary,
			"-test.run=^(l1-empty|l2-large-string)$", "-test.count=2", "-test.shuffle=123", "-test.parallel=2", "-test.v")
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "fixture: %s", output)
		assert.Equal(t, 2, strings.Count(string(output), "--- PASS: l1-empty"))
		assert.Equal(t, 2, strings.Count(string(output), "--- PASS: l2-large-string"))
		assert.Equal(t, 1, strings.Count(string(output), "suite setup"))
		assert.Equal(t, 1, strings.Count(string(output), "suite cleanup"))
	})

	// Exercise cmd/go too: the legacy testing.Main can run a test binary but fails
	// when cmd/go enables test-result caching and supplies its test-log flags.
	t.Run("go test JSON and caching", func(t *testing.T) {
		t.Parallel()
		for attempt := range 2 {
			cmd := exec.CommandContext(t.Context(), goTool, "test", "-json", "-run", "^(l1-empty|TestNormal)$", ".")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GOWORK=off")
			output, err := cmd.CombinedOutput()
			require.NoError(t, err, "go test: %s", output)
			if attempt == 1 {
				assert.Contains(t, string(output), "(cached)", "the second identical invocation should use Go's test cache")
			}
			assert.Equal(t, map[string]string{"": "pass", "TestNormal": "pass", "l1-empty": "pass"},
				testResults(t, output))
		}
	})

	for _, tc := range []struct {
		name   string
		env    string
		result string
	}{
		{name: "setup", env: "TESTMAIN_SETUP_FAIL=1", result: "fail"},
		{name: "close", env: "TESTMAIN_CLOSE_FAIL=1", result: "pass"},
	} {
		t.Run(tc.name+" failure JSON", func(t *testing.T) {
			t.Parallel()
			cmd := exec.CommandContext(t.Context(), goTool, "test", "-json", "-count=1",
				"-run", "^(l1-empty|l2-large-string|TestNormal)$", ".")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GOWORK=off", tc.env)
			output, err := cmd.CombinedOutput()
			var exitError *exec.ExitError
			require.ErrorAs(t, err, &exitError, "go test should fail: %s", output)
			assert.Equal(t, map[string]string{
				"": "fail", "TestNormal": "pass", "l1-empty": tc.result, "l2-large-string": tc.result,
			}, testResults(t, output))
		})
	}

	t.Run("coverage", func(t *testing.T) {
		t.Parallel()
		profile := filepath.Join(t.TempDir(), "cover.out")
		cmd := exec.CommandContext(t.Context(), goTool, "test", "-run", "^l1-empty$", "-coverprofile="+profile, ".")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off")
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "go test: %s", output)
		assert.Contains(t, string(output), "coverage: 100.0% of statements")
		coverage, err := os.ReadFile(profile)
		require.NoError(t, err)
		assert.Contains(t, string(coverage), "fixture.go:")
	})
}

func testResults(t *testing.T, output []byte) map[string]string {
	t.Helper()
	results := map[string]string{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(output)), "\n") {
		var event struct {
			Action string
			Test   string
		}
		require.NoError(t, json.Unmarshal([]byte(line), &event), "test2json event: %s", line)
		if event.Action == "pass" || event.Action == "fail" || event.Action == "skip" {
			results[event.Test] = event.Action
		}
	}
	return results
}
