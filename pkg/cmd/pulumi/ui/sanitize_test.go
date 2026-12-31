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

	"github.com/stretchr/testify/require"
)

func TestSanitizeTerminalText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"plain", "hello world", "hello world"},
		{"unicode", "héllo 🌍", "héllo 🌍"},
		{"newline and tab", "a\tb\nc", "a\tb\nc"},
		{"sgr", "\x1b[31mred\x1b[0m", "red"},
		{"csi erase line", "\x1b[2Kfake status", "fake status"},
		{"osc bel", "\x1b]0;spoof\x07title", "title"},
		{"osc st", "\x1b]8;;https://evil.example\x1b\\link\x1b]8;;\x1b\\", "link"},
		{"dcs", "\x1bPq#0;2;0;0;0\x1b\\after", "after"},
		{"lone esc", "a\x1bb", "a"},
		{"carriage return", "ok\rspoofed", "okspoofed"},
		{"backspace and bell", "a\b\x07b", "ab"},
		{"crlf", "line1\r\nline2", "line1\nline2"},
		{"c1 csi", "a\u009b2Kb", "a2Kb"},
		{"raw c1 csi byte", "a\x9b2Kb", "ab"},
		{"del", "a\x7fb", "ab"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, SanitizeTerminalText(tt.input))
		})
	}
}
