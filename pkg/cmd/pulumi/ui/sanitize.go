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
	"fmt"
	"strings"
	"unicode"
	"unicode/utf16"
)

// TerminalSafe escapes the parts of s that can change how a terminal shows the text around them. Colorize reads <{% as
// the start of a directive, and a non-graphic rune anywhere in the line can forge, hide or reorder lines.
func TerminalSafe(s string) string {
	return terminalSafe(s, false)
}

// terminalSafe is TerminalSafe, writing a rune above U+FFFF as a UTF-16 surrogate pair when jsonEscapes is set, so
// that the escape is also valid in a JSON string.
func terminalSafe(s string, jsonEscapes bool) string {
	var b strings.Builder
	for i, r := range s {
		switch {
		case strings.HasPrefix(s[i:], "<{%"):
			b.WriteString(`\u003c`)
		case unicode.IsGraphic(r):
			b.WriteRune(r)
		case r > 0xFFFF && jsonEscapes:
			r1, r2 := utf16.EncodeRune(r)
			fmt.Fprintf(&b, `\u%04x\u%04x`, r1, r2)
		case r > 0xFFFF:
			fmt.Fprintf(&b, `\U%08x`, r)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}

// SanitizeText is TerminalSafe for multi-line text: it keeps newlines and tabs. Its escapes are also valid in JSON.
func SanitizeText(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i, line := range lines {
		fields := strings.Split(line, "\t")
		for j, field := range fields {
			fields[j] = terminalSafe(field, true)
		}
		lines[i] = strings.Join(fields, "\t")
	}
	return strings.Join(lines, "\n")
}

// SanitizeLine is TerminalSafe for a single-line field or a table cell: newlines and tabs become spaces, so that the
// text can't add a line that looks like the command's own output. Its escapes are also valid in JSON.
func SanitizeLine(s string) string {
	return terminalSafe(strings.NewReplacer("\r\n", " ", "\n", " ", "\t", " ").Replace(s), true)
}
