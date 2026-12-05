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

package agent

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAgentList(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents()}
	stdout, stderr, err := runAgentCmd(t, newAgentListCmd, c, nil, "--org", "other")
	require.NoError(t, err)
	assert.Equal(t, "other", c.gotOrg)
	assert.Empty(t, stderr)
	assert.Equal(t, ""+
		"┌───────────────┬─────────────┬────────┬───────────────┬─────────────┐\n"+
		"│ NAME          │ PURPOSE     │ STATUS │ RUNNING TASKS │ TOTAL TASKS │\n"+
		"├───────────────┼─────────────┼────────┼───────────────┼─────────────┤\n"+
		"│ drift-fixer   │ Fixes drift │ active │             3 │          12 │\n"+
		"│ cost-reviewer │             │ paused │             0 │           0 │\n"+
		"└───────────────┴─────────────┴────────┴───────────────┴─────────────┘\n", stdout)

	stdout, _, err = runAgentCmd(t, newAgentListCmd, c, nil, "--output", "json")
	require.NoError(t, err)
	assert.Contains(t, stdout, `"definitions": [`)
	assert.Contains(t, stdout, `"name": "drift-fixer"`)
}

func TestAgentList_Empty(t *testing.T) {
	t.Parallel()

	stdout, stderr, err := runAgentCmd(t, newAgentListCmd, &mockAgentClient{}, nil)
	require.NoError(t, err)
	assert.Empty(t, stdout)
	assert.Equal(t, "No agents found. Create one with `pulumi agent new`.\n", stderr)

	stdout, stderr, err = runAgentCmd(t, newAgentListCmd, &mockAgentClient{}, nil, "--output", "json")
	require.NoError(t, err)
	assert.JSONEq(t, `{"definitions": []}`, stdout)
	assert.Empty(t, stderr)
}

func TestAgentList_Errors(t *testing.T) {
	t.Parallel()

	_, _, err := runAgentCmd(t, newAgentListCmd, &mockAgentClient{err: errors.New("boom")}, nil)
	assert.EqualError(t, err, "boom")
}

func TestTruncate(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "short", truncate("short", 8))
	assert.Equal(t, "a lon...", truncate("a long name", 8))
}
