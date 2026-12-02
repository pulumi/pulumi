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
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateWebhookName(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		in      string
		wantErr string
	}{
		{"empty", "", "webhook name cannot be empty"},
		{"basic", "deploy", ""},
		{"dots-dashes-underscores", "a.b-c_d", ""},
		{"slash", "a/b", `webhook name "a/b" must only contain letters, digits, '.', '_', or '-'`},
		{"space", "a b", `webhook name "a b" must only contain letters, digits, '.', '_', or '-'`},
		{"max-len", strings.Repeat("a", webhookNameMaxLen), ""},
		{"too-long", strings.Repeat("a", webhookNameMaxLen+1), "webhook name must be at most 32 characters"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateWebhookName(tc.in)
			if tc.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.EqualError(t, err, tc.wantErr)
			}
		})
	}
}

func TestValidateWebhookFormat(t *testing.T) {
	t.Parallel()
	for _, f := range webhookFormats {
		require.NoError(t, validateWebhookFormat(f), "expected %q to be valid", f)
	}
	require.EqualError(t, validateWebhookFormat("json"),
		`invalid --format "json": must be one of raw, slack, ms_teams, pulumi_deployments`)
	require.EqualError(t, validateWebhookFormat(""),
		`invalid --format "": must be one of raw, slack, ms_teams, pulumi_deployments`)
}

func TestValidateWebhookURL(t *testing.T) {
	t.Parallel()
	const slackURLErr = "slack webhooks require a --url starting with https://hooks.slack.com/"
	const deploymentsURLErr = "pulumi_deployments webhooks require --url to be of the form <project>/<stack>"
	cases := []struct {
		name    string
		format  string
		url     string
		wantErr string
	}{
		{"raw-https", webhookFormatRaw, "https://example.com/hook", ""},
		{"raw-http", webhookFormatRaw, "http://example.com/hook", ""},
		{"raw-no-scheme", webhookFormatRaw, "example.com/hook", `--url "example.com/hook" must use http or https`},
		{"raw-ftp", webhookFormatRaw, "ftp://example.com/hook", `--url "ftp://example.com/hook" must use http or https`},
		{"raw-empty", webhookFormatRaw, "", "--url cannot be empty"},
		{"slack-ok", webhookFormatSlack, "https://hooks.slack.com/services/abc", ""},
		{"slack-wrong-host", webhookFormatSlack, "https://example.com/hook", slackURLErr},
		{"slack-http", webhookFormatSlack, "http://hooks.slack.com/services/abc", slackURLErr},
		{"deployments-ok", webhookFormatPulumiDeployments, "myproject/mystack", ""},
		{"deployments-extra-slash", webhookFormatPulumiDeployments, "myproject/mystack/foo", deploymentsURLErr},
		{"deployments-no-slash", webhookFormatPulumiDeployments, "myproject", deploymentsURLErr},
		{"deployments-space", webhookFormatPulumiDeployments, "my project/stack", deploymentsURLErr},
		{"msteams-https", webhookFormatMSTeams, "https://outlook.office.com/webhook/abc", ""},
		{"empty-format-https", "", "https://example.com/hook", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateWebhookURL(tc.format, tc.url)
			if tc.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.EqualError(t, err, tc.wantErr)
			}
		})
	}
}
