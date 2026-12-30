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

package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/pkg/v3/cmd/esc/cli/client"
)

func TestPrintRebaseConflictsDeletedLine(t *testing.T) {
	t.Parallel()

	base := "values:\n  a: 1\n  timeout: 30\n  b: 2\n  c: 3\n  d: 4\n  e: 5\n  f: 6\n  g: 7\n"
	draft := strings.Replace(base, "  timeout: 30\n", "", 1)
	current := strings.Replace(base, "timeout: 30", "timeout: 60", 1)

	var out strings.Builder
	printRebaseConflicts(&out,
		[]client.EnvironmentDraftConflict{{
			StartLine: 3, EndLine: 4, HeadStartLine: 3, HeadEndLine: 4, DraftStartLine: 3, DraftEndLine: 3,
		}},
		&client.EnvironmentDraftStatus{BaseRevision: 5, EnvironmentRevision: 7},
		base, current, draft)

	assert.Equal(t, `Conflict 1:
  Base (revision 5):
      timeout: 30
  Your draft:
    (deleted)
  Current (revision 7):
      timeout: 60
`, out.String())
}

const (
	spoofedText = "ok\x1b[2K\r\x1b]0;title\x07 spoofed\nline 2"
	spoofedUser = "mal\x1b[1Alory\r"
)

type changeRequestTestClient struct {
	client.Client

	current, draft string
}

func (c *changeRequestTestClient) GetEnvironment(
	context.Context, string, string, string, string, bool,
) ([]byte, string, int, error) {
	return []byte(c.current), "", 1, nil
}

func (c *changeRequestTestClient) GetEnvironmentDraft(
	context.Context, string, string, string, string,
) ([]byte, string, error) {
	return []byte(c.draft), "", nil
}

func (c *changeRequestTestClient) GetEnvironmentOpenRequest(
	context.Context, string, string, string, string,
) (*client.EnvironmentOpenRequest, error) {
	return &client.EnvironmentOpenRequest{}, nil
}

func confirmDryRun(t *testing.T, c *changeRequestTestClient, action string) string {
	cr := &changeRequestCommand{env: &envCommand{esc: &escCommand{client: c}}}
	var out strings.Builder
	ok, err := cr.confirm(t.Context(), &out, "org", &client.ChangeRequest{
		ID:          "cr-1",
		Status:      "pending",
		Action:      action,
		Description: spoofedText,
		CreatedBy:   client.ChangeRequestUser{GithubLogin: spoofedUser},
		Entity:      client.ChangeRequestEntity{Project: "proj", Name: "env"},
	}, "approve", false, true)
	require.NoError(t, err)
	assert.False(t, ok)
	return out.String()
}

func TestConfirmOpenRequestSanitizesOutput(t *testing.T) {
	t.Parallel()

	out := confirmDryRun(t, &changeRequestTestClient{}, "open")
	assert.Contains(t, out, "will allow mallory to open")
	assert.Contains(t, out, "Description:\n  ok spoofed\n  line 2\n")
	assert.NotContains(t, out, "\x1b")
	assert.NotContains(t, out, "\r")
}

func TestConfirmDraftDiffShowsControlCharacters(t *testing.T) {
	t.Parallel()

	out := confirmDryRun(t, &changeRequestTestClient{
		current: "values:\r\n  a: 1\r\n",
		draft:   "values:\r\n  a: 1\r\n  evil: x\r  # harmless\r\n  b: \x1b[2K2\r\n",
	}, "update")
	assert.Contains(t, out, " values:\n   a: 1\n+  evil: x\\r  # harmless\n+  b: \\x1b[2K2\n")
	assert.NotContains(t, out, "\x1b")
	assert.NotContains(t, out, "\r")
}

func TestPrintChangeRequestSanitizesOutput(t *testing.T) {
	t.Parallel()

	user := client.ChangeRequestUser{Name: spoofedUser, GithubLogin: spoofedUser}
	var out strings.Builder
	printChangeRequest(&out, environmentRef{orgName: "org", projectName: "proj", envName: "env"},
		&client.GetChangeRequestResponse{
			ChangeRequest: client.ChangeRequest{Description: spoofedText, CreatedBy: user},
			GateEvaluation: client.ChangeRequestGateEvaluation{
				ApplicableGates: []client.ChangeGateEvaluation{{
					Name: "gate\x1b[2K",
					RuleDetails: client.ChangeGateRuleEvaluation{
						RuleType: "approval_required", RequiredApprovals: 2, Approvers: []client.ChangeRequestUser{user},
					},
				}},
			},
		}, nil, nil, "")

	assert.Contains(t, out.String(), "Author: mallory <mallory>\n")
	assert.Contains(t, out.String(), "Description:\n  ok spoofed\n  line 2\n")
	assert.Contains(t, out.String(), "  gate (not satisfied): 1 of 2 approvals (mallory)\n")
	assert.NotContains(t, out.String(), "\x1b")
	assert.NotContains(t, out.String(), "\r")
}

func TestPrintChangeRequestEventSanitizesOutput(t *testing.T) {
	t.Parallel()

	user := client.ChangeRequestUser{GithubLogin: spoofedUser}
	var out strings.Builder
	printChangeRequestEvent(&out, client.ChangeRequestEvent{
		EventType: "commented", CreatedAt: time.Now(), CreatedBy: user, Comment: spoofedText,
	})
	printChangeRequestEvent(&out, client.ChangeRequestEvent{
		EventType: "description_updated", CreatedAt: time.Now(), CreatedBy: user, NewDescription: spoofedText,
	})

	assert.Contains(t, out.String(), "mallory commented\n    ok spoofed\n    line 2\n")
	assert.Contains(t, out.String(), "mallory updated the description\n    ok spoofed\n    line 2\n")
	assert.NotContains(t, out.String(), "\x1b")
	assert.NotContains(t, out.String(), "\r")
}

func TestSanitizeDefinitionShowsYAMLLineBreaks(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"\n":     "\n",
		"\r\n":   "\n",
		"\r":     `\r`,
		"\u0085": `\u0085`,
		"\u2028": `\u2028`,
		"\u2029": `\u2029`,
	} {
		assert.Equal(t, "a: 1 # harmless"+want+"  evil: x", sanitizeDefinition("a: 1 # harmless"+in+"  evil: x"))
	}
}
