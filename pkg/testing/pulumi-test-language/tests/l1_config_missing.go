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

package tests

import (
	"strings"

	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/result"
	"github.com/stretchr/testify/require"
)

func init() {
	cases := []struct {
		key     string
		command string
		config  config.Map
	}{
		{key: "plain", command: "pulumi config set l1-config-missing:plain"},
		{
			key:     "secret",
			command: "pulumi config set --secret l1-config-missing:secret",
			config:  config.Map{config.MustMakeKey("l1-config-missing", "plain"): config.NewValue("configured")},
		},
	}
	runs := make([]TestRun, 0, len(cases))
	for _, test := range cases {
		runs = append(runs, TestRun{
			Config: test.config,
			AssertPreview: func(l *L, res AssertPreviewArgs) {
				require.True(l, result.IsBail(res.Err), "expected missing configuration to fail preview")
			},
			Assert: func(l *L, res AssertArgs) {
				require.True(l, result.IsBail(res.Err), "expected missing configuration to fail update")
			},
		})
	}
	LanguageTests["l1-config-missing"] = LanguageTest{
		Runs: runs, RunsShareSource: true,
		AssertRuntimeErrors: func(l *L, messages []string, stderr string) {
			output := strings.Join(messages, "\n") + "\n" + stderr
			for _, test := range cases {
				require.Contains(l, output, "Missing required configuration variable 'l1-config-missing:"+test.key+"'")
				require.Contains(l, output, "`"+test.command+" <value> --stack organization/l1-config-missing/test`")
			}
		},
	}
}
