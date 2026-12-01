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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/backend/backenderr"
)

func TestAgentAutomationRemove(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{automation: sampleAutomation(t, scheduledAutomation)}
	stdout, stderr, err := runAgentCmd(t, newAgentAutomationRemoveCmd, c, nil, "auto-1", "--yes")
	require.NoError(t, err)
	assert.Equal(t, []string{"auto-1"}, c.gotAutomationsDeleted)
	assert.Empty(t, stdout)
	assert.Equal(t, "Removed automation Weekly drift check (auto-1) from organization acme\n", stderr)

	stdout, stderr, err = runAgentCmd(t, newAgentAutomationRemoveCmd, c, nil, "auto-1", "--yes", "--output", "json")
	require.NoError(t, err)
	assert.JSONEq(t, `{"organizationName": "acme", "id": "auto-1", "name": "Weekly drift check"}`, stdout)
	assert.Empty(t, stderr)
}

func TestAgentAutomationRemoveNeedsConfirmation(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{automation: sampleAutomation(t, scheduledAutomation)}
	_, _, err := runAgentCmd(t, newAgentAutomationRemoveCmd, c, nil, "auto-1")
	assert.ErrorIs(t, err, backenderr.ErrNonInteractiveRequiresYes)
	assert.Empty(t, c.gotAutomationsDeleted)
}

func TestAgentAutomationRemoveNotFound(t *testing.T) {
	t.Parallel()

	c := &mockAgentClient{err: notFound()}
	_, _, err := runAgentCmd(t, newAgentAutomationRemoveCmd, c, nil, "auto-9", "--yes")
	assert.ErrorContains(t, err, "automation auto-9 not found in organization acme")
	assert.Empty(t, c.gotAutomationsDeleted)
}
