// Copyright 2016, Pulumi Corporation.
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
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/backend/httpstate/client"
)

func TestDeclaredEnvironmentVariable(t *testing.T) {
	t.Setenv("PULUMI_OPTION_REFRESH", "true")

	cmd, cleanup := NewPulumiCmd(nil)
	defer cleanup()

	up, _, err := cmd.Find([]string{"up"})
	require.NoError(t, err)

	refresh, err := up.PersistentFlags().GetString("refresh")
	require.NoError(t, err)
	require.Equal(t, "true", refresh)
}

func TestEnvironmentVariableWorksWithMultipleCommands(t *testing.T) {
	t.Setenv("PULUMI_OPTION_REFRESH", "true")

	cmd, cleanup := NewPulumiCmd(nil)
	defer cleanup()

	preview, _, err := cmd.Find([]string{"preview"})
	require.NoError(t, err)

	refresh, err := preview.PersistentFlags().GetString("refresh")
	require.NoError(t, err)
	require.Equal(t, "true", refresh)
}

func TestThatDefaultsAreNotOverriddenByEnvironmentVariables(t *testing.T) {
	t.Setenv("PULUMI_OPTION_REFRESH", "true")

	cmd, cleanup := NewPulumiCmd(nil)
	defer cleanup()

	color, err := cmd.PersistentFlags().GetString("color")

	require.NoError(t, err)
	require.Equal(t, "auto", color)
}

func TestBooleanEnvironmentVariables(t *testing.T) {
	t.Setenv("PULUMI_OPTION_EMOJI", "true")

	cmd, cleanup := NewPulumiCmd(nil)
	defer cleanup()

	emoji, err := cmd.PersistentFlags().GetBool("emoji")
	require.NoError(t, err)
	require.True(t, emoji)
}

func TestNumericEnvironmentVariables(t *testing.T) {
	t.Setenv("PULUMI_OPTION_VERBOSE", "2")

	cmd, cleanup := NewPulumiCmd(nil)
	defer cleanup()

	verbose, err := cmd.PersistentFlags().GetInt("verbose")
	require.NoError(t, err)
	require.Equal(t, 2, verbose)
}

func TestTypedFlagEnvironmentVariables(t *testing.T) {
	tests := []struct {
		name  string
		env   string
		value string
		path  []string
		flag  string
	}{
		{"int32", "PULUMI_OPTION_PARALLEL", "3", []string{"up"}, "parallel"},
		{"int64", "PULUMI_OPTION_LOOKBACK_DAYS", "7", []string{"org", "usage", "get"}, "lookback-days"},
		{"duration", "PULUMI_OPTION_DELAY", "2s", []string{"replay-events"}, "delay"},
		{"Delimiter", "PULUMI_OPTION_DELIMITER", ";", []string{"org", "search"}, "delimiter"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(tt.env, tt.value)

			cmd, cleanup := NewPulumiCmd(nil)
			defer cleanup()

			sub, _, err := cmd.Find(tt.path)
			require.NoError(t, err)

			flag := sub.Flag(tt.flag)
			require.NotNil(t, flag)
			require.Equal(t, tt.value, flag.Value.String())
		})
	}
}

func TestStringArrayEnvironmentVariables(t *testing.T) {
	t.Setenv("PULUMI_OPTION_TARGET", "foo,bar,baz")

	cmd, cleanup := NewPulumiCmd(nil)
	defer cleanup()

	up, _, err := cmd.Find([]string{"up"})
	require.NoError(t, err)

	targets, err := up.PersistentFlags().GetStringArray("target")
	require.NoError(t, err)
	require.Equal(t, []string{"foo", "bar", "baz"}, targets)
}

func TestStringArrayOneElement(t *testing.T) {
	t.Setenv("PULUMI_OPTION_TARGET", "foo")

	cmd, cleanup := NewPulumiCmd(nil)
	defer cleanup()

	up, _, err := cmd.Find([]string{"up"})
	require.NoError(t, err)

	targets, err := up.PersistentFlags().GetStringArray("target")
	require.NoError(t, err)
	require.Equal(t, []string{"foo"}, targets)
}

func TestStringSliceEnvironmentVariables(t *testing.T) {
	t.Setenv("PULUMI_OPTION_MAPPINGS", "foo,bar,baz")

	cmd, cleanup := NewPulumiCmd(nil)
	defer cleanup()

	convert, _, err := cmd.Find([]string{"convert"})
	require.NoError(t, err)

	mappings, err := convert.PersistentFlags().GetStringSlice("mappings")
	require.NoError(t, err)
	require.Equal(t, []string{"foo", "bar", "baz"}, mappings)
}

func TestStringArrayNoSplitOnComma(t *testing.T) {
	t.Setenv("PULUMI_OPTION_PLAINTEXT", "\"a=foo,bar,baz\"")

	cmd, cleanup := NewPulumiCmd(nil)
	defer cleanup()

	config, _, err := cmd.Find([]string{"config", "set-all"})
	require.NoError(t, err)

	plaintext, err := config.PersistentFlags().GetStringArray("plaintext")
	require.NoError(t, err)
	require.Equal(t, []string{"a=foo,bar,baz"}, plaintext)
}

// Each flag is registered as an environment variable on every command that
// defines it. pulumi about env should still list each name once.
//
//nolint:paralleltest // NewPulumiCmd registers env vars in a process-wide registry
func TestAboutEnvListsOptionVariablesOnce(t *testing.T) {
	cmd, cleanup := NewPulumiCmd(nil)
	defer cleanup()

	aboutEnv, _, err := cmd.Find([]string{"about", "env"})
	require.NoError(t, err)

	var buf bytes.Buffer
	aboutEnv.SetOut(&buf)
	require.NoError(t, aboutEnv.RunE(aboutEnv, nil))

	counts := map[string]int{}
	for line := range strings.SplitSeq(buf.String(), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "PULUMI_OPTION_") {
			continue
		}
		name, _, _ := strings.Cut(line, " ")
		counts[name]++
	}

	require.Contains(t, buf.String(), "PULUMI_SKIP_UPDATE_CHECK")
	require.Equal(t, 1, counts["PULUMI_OPTION_YES"])
	require.Equal(t, 1, counts["PULUMI_OPTION_DIFF"])
	for name, n := range counts {
		require.Equal(t, 1, n, name)
	}
}

func TestEnvCommandSendsAgentInUserAgent(t *testing.T) {
	var mu sync.Mutex
	userAgents := map[string]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		userAgents[r.URL.Path] = r.Header.Get("User-Agent")
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"githubLogin":"user","name":"user","organizations":[]}`))
	}))
	defer server.Close()

	t.Setenv("AI_AGENT", "claude-code")
	t.Setenv("PULUMI_HOME", t.TempDir())
	t.Setenv("PULUMI_BACKEND_URL", server.URL)
	t.Setenv("PULUMI_ACCESS_TOKEN", "pul-test")
	t.Setenv("PULUMI_SKIP_UPDATE_CHECK", "true")
	t.Cleanup(func() {
		client.SetUserAgentCommand("")
		client.SetUserAgentAIAgent("")
	})

	cmd, cleanup := NewPulumiCmd(nil)
	defer cleanup()
	cmd.SetArgs([]string{"env", "ls"})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	require.NoError(t, cmd.Execute())

	mu.Lock()
	defer mu.Unlock()
	require.Contains(t, userAgents, "/api/esc/environments")
	for path, ua := range userAgents {
		require.Contains(t, ua, "cmd=env-list", path)
		require.Contains(t, ua, "agent=claude-code", path)
	}
}
