// Copyright 2023, Pulumi Corporation.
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

import "strings"

// These are written out by hand rather than with text/template: executing any template stops the linker from
// removing unused methods, which adds tens of megabytes to the pulumi binary.

func renderEnvGet(data *envGetTemplateData) string {
	var b strings.Builder
	if data.Value != "" {
		b.WriteString("# Value\n```json\n" + data.Value + "\n```\n")
	}
	if data.Definition != "" {
		b.WriteString("# Definition\n```yaml\n" + data.Definition + "\n```\n")
	}
	if len(data.Stack) != 0 {
		b.WriteString("\n# Defined at\n")
		for _, s := range data.Stack {
			b.WriteString("- " + s + "\n")
		}
	}
	b.WriteString("\n")
	return b.String()
}

func renderEnvDiff(data envDiffTemplateData) string {
	var b strings.Builder
	if data.Value != "" {
		b.WriteString("# Value\n```diff\n" + data.Value + "\n```\n")
	}
	if data.Definition != "" {
		b.WriteString("# Definition\n```diff\n" + data.Definition + "\n```\n")
	}
	return b.String()
}
