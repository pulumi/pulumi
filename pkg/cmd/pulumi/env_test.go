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
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"

	declared "github.com/pulumi/pulumi/sdk/v3/go/common/util/env"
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

func declaredDescriptions(name string) []string {
	var descriptions []string
	for _, v := range declared.Variables() {
		if v.Name() == name {
			descriptions = append(descriptions, v.Description)
		}
	}
	return descriptions
}

func TestSharedFlagsDeclareOneEnvironmentVariable(t *testing.T) {
	t.Setenv("PULUMI_OPTION_TEST_SHARED_SAME", "x")

	root := &cobra.Command{Use: "root"}
	a := &cobra.Command{Use: "a"}
	b := &cobra.Command{Use: "b"}
	c := &cobra.Command{Use: "c"}
	root.AddCommand(a, b, c)

	same := map[*cobra.Command]*string{}
	for _, cmd := range []*cobra.Command{a, b} {
		same[cmd] = cmd.Flags().String("test-shared-same", "", "Same usage")
	}
	// The most common usage wins.
	a.Flags().Bool("test-shared-common", false, "Rare usage")
	b.Flags().Bool("test-shared-common", false, "Common usage")
	c.Flags().Bool("test-shared-common", false, "Common usage")
	// Ties are broken by the sorted command path.
	c.Flags().Bool("test-shared-tie", false, "Usage from c")
	b.Flags().Bool("test-shared-tie", false, "Usage from b")

	declareFlagsAsEnvironmentVariables(root)

	require.Equal(t, []string{"Same usage"}, declaredDescriptions("PULUMI_OPTION_TEST_SHARED_SAME"))
	require.Equal(t, []string{"Common usage"}, declaredDescriptions("PULUMI_OPTION_TEST_SHARED_COMMON"))
	require.Equal(t, []string{"Usage from b"}, declaredDescriptions("PULUMI_OPTION_TEST_SHARED_TIE"))

	// The value still applies to every command with the flag.
	require.Equal(t, "x", *same[a])
	require.Equal(t, "x", *same[b])
}

//nolint:paralleltest // NewPulumiCmd registers env vars in a process-wide registry
func TestNoDuplicateEnvironmentVariables(t *testing.T) {
	counts := map[string]int{}
	for _, v := range declared.Variables() {
		counts[v.Name()]--
	}
	_, cleanup := NewPulumiCmd(nil)
	defer cleanup()

	for _, v := range declared.Variables() {
		counts[v.Name()]++
	}
	for name, count := range counts {
		require.LessOrEqual(t, count, 1, "%s declared %d times", name, count)
	}
	require.Equal(t, 1, counts["PULUMI_OPTION_YES"])
}
