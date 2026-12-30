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
	"bytes"
	"testing"

	"github.com/pulumi/pulumi/pkg/v3/cmd/esc/cli/client"
	"github.com/pulumi/pulumi/pkg/v3/cmd/esc/cli/style"
	"github.com/stretchr/testify/assert"
)

const testEscapes = "\x1b[2K\x1b[1A\x1b]8;;http://example.com\x07\r\u009b"

func TestPrintRevisionSanitizesText(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		revision client.EnvironmentRevision
		want     string
	}{
		{
			name: "retracted",
			revision: client.EnvironmentRevision{
				Number:       2,
				CreatorLogin: "creator" + testEscapes,
				CreatorName:  "Creator" + testEscapes,
				Retracted: &client.EnvironmentRevisionRetracted{
					Replacement: 1,
					ByLogin:     "retractor" + testEscapes,
					ByName:      "Retractor" + testEscapes,
					Reason:      "first" + testEscapes + "\nsecond" + testEscapes,
				},
			},
			want: "revision 2 (retracted)\n" +
				"Author: Creator <creator>\n" +
				"Date:   0001-01-01 00:00:00 +0000 UTC\n" +
				"\n" +
				"    Retracted by Retractor <retractor> at 0001-01-01 00:00:00 +0000 UTC and replaced with revision 1.\n" +
				"\n" +
				"    first\n" +
				"    second\n",
		},
		{
			name:     "one tag",
			revision: client.EnvironmentRevision{Number: 2, Tags: []string{"a" + testEscapes}},
			want: "revision 2 (tag: a)\n" +
				"Author: <unknown>\n" +
				"Date:   0001-01-01 00:00:00 +0000 UTC\n",
		},
		{
			name:     "multiple tags",
			revision: client.EnvironmentRevision{Number: 2, Tags: []string{"a" + testEscapes, "b" + testEscapes}},
			want: "revision 2 (tags: a, b)\n" +
				"Author: <unknown>\n" +
				"Date:   0001-01-01 00:00:00 +0000 UTC\n",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var out bytes.Buffer
			printRevision(&out, style.NewStylist(style.Profile(&out)), tt.revision, true)
			assert.Equal(t, tt.want, out.String())
		})
	}
}

func TestPrintRevisionTagSanitizesText(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	printRevisionTag(&out, style.NewStylist(style.Profile(&out)), client.EnvironmentRevisionTag{
		Name:        "stable" + testEscapes,
		Revision:    2,
		EditorLogin: "editor" + testEscapes,
		EditorName:  "Editor" + testEscapes,
	}, true)
	assert.Equal(t, "stable\n"+
		"Revision 2\n"+
		"Last updated at 0001-01-01 00:00:00 +0000 UTC by Editor <editor>\n", out.String())
}
