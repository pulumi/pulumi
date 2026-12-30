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

package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSanitize(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, in, text, line string
	}{
		{"plain", "héllo 世界 ✅", "héllo 世界 ✅", "héllo 世界 ✅"},
		{"csi", "a\x1b[2Kb", `a\u001b[2Kb`, `a\u001b[2Kb`},
		{"osc", "\x1b]0;title\ab", `\u001b]0;title\u0007b`, `\u001b]0;title\u0007b`},
		{"c1", "a\u009b2K", `a\u009b2K`, `a\u009b2K`},
		{"raw c1 byte", "a\x9b2K", "a\uFFFD2K", "a\uFFFD2K"},
		{"del and backspace", "a\x7f\bb", `a\u007f\u0008b`, `a\u007f\u0008b`},
		{"bidi override", "a\u202eb", `a\u202eb`, `a\u202eb`},
		{"tag space", "a\U000e0020b", `a\udb40\udc20b`, `a\udb40\udc20b`},
		{"color directive", "<{%fg 1%}>a", `\u003c{%fg 1%}>a`, `\u003c{%fg 1%}>a`},
		{"whitespace", "a\tb\nc\r\nd", "a\tb\nc\nd", "a b c d"},
		{"lone carriage return", "a\rb", `a\u000db`, `a\u000db`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.text, SanitizeText(tt.in))
			assert.Equal(t, tt.line, SanitizeLine(tt.in))
		})
	}
}

func TestTerminalSafeKeepsLongEscapes(t *testing.T) {
	t.Parallel()

	assert.Equal(t, `a\U000e0020b`, TerminalSafe("a\U000e0020b"))
}
