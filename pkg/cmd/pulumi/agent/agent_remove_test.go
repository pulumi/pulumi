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

	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
)

func TestAgentRemove(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents()}
	stdout, stderr, err := runAgentCmd(t, newAgentRemoveCmd, c, nil, "drift-fixer", "--yes")
	require.NoError(t, err)
	assert.Equal(t, []string{"agent-1"}, c.gotDeleted)
	assert.Empty(t, stdout)
	assert.Equal(t, "Removed agent drift-fixer from organization acme\n", stderr)

	stdout, stderr, err = runAgentCmd(t, newAgentRemoveCmd, c, nil, "cost-reviewer", "--yes", "--output", "json")
	require.NoError(t, err)
	assert.JSONEq(t, `{"organizationName": "acme", "id": "agent-2", "name": "cost-reviewer"}`, stdout)
	assert.Empty(t, stderr)
}

func TestAgentRemove_NeedsConfirmation(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents()}
	_, _, err := runAgentCmd(t, newAgentRemoveCmd, c, nil, "drift-fixer")
	assert.ErrorIs(t, err, backenderr.ErrNonInteractiveRequiresYes)
	assert.Empty(t, c.gotDeleted)
}

func TestAgentRemove_Errors(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{agents: sampleAgents()}
	_, _, err := runAgentCmd(t, newAgentRemoveCmd, c, nil, "nope", "--yes")
	assert.ErrorContains(t, err, `agent "nope" not found in organization acme`)
	assert.Empty(t, c.gotDeleted)

	c = &mockAgentClient{agents: sampleAgents(), writeErr: errors.New("automations use this agent")}
	_, stderr, err := runAgentCmd(t, newAgentRemoveCmd, c, nil, "drift-fixer", "--yes")
	assert.EqualError(t, err, "automations use this agent")
	assert.Empty(t, stderr)
}
