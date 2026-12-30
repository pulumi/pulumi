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

package providerspec

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
)

const (
	repoRootRel = "../../../.."
	specDirRel  = "../../../../spec/provider"
)

var embedPattern = regexp.MustCompile(`^<!--\s*spec-embed:\s*([^#\s]+)#([^\s]+)\s*-->$`)

// TestSpecExamplesInSync verifies that every `<!-- spec-embed: <file>#<tag> -->` code block
// in spec/provider/*.md matches the compiled Go snippet between `// [spec:<tag>]` and
// `// [/spec:<tag>]`.
//
// Set PULUMI_ACCEPT=1 to update the embedded Markdown blocks from the Go source files.
func TestSpecExamplesInSync(t *testing.T) {
	t.Parallel()

	accept := cmdutil.IsTruthy(os.Getenv("PULUMI_ACCEPT"))

	entries, err := os.ReadDir(specDirRel)
	require.NoError(t, err)

	embedCount := 0

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		mdPath := filepath.Join(specDirRel, entry.Name())
		raw, err := os.ReadFile(mdPath)
		require.NoError(t, err)

		lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
		out := make([]string, 0, len(lines))
		changed := false

		for i := 0; i < len(lines); i++ {
			line := lines[i]
			out = append(out, line)

			trimmed := strings.TrimSpace(line)
			m := embedPattern.FindStringSubmatch(trimmed)
			if m == nil {
				require.Falsef(t, strings.HasPrefix(trimmed, "<!--") && strings.Contains(trimmed, "spec-embed"),
					"%s:%d: malformed spec-embed directive: %s", entry.Name(), i+1, trimmed)
				continue
			}

			embedCount++
			srcRel, tag := m[1], m[2]
			snippet, err := extractGoSnippet(filepath.Join(repoRootRel, filepath.FromSlash(srcRel)), tag)
			require.NoErrorf(t, err, "%s:%d: failed to extract snippet %s#%s", entry.Name(), i+1, srcRel, tag)

			require.Lessf(t, i+1, len(lines), "%s:%d: expected fenced go block after spec-embed", entry.Name(), i+1)
			require.Equalf(t, "```go", strings.TrimSpace(lines[i+1]),
				"%s:%d: spec-embed must be immediately followed by ```go", entry.Name(), i+1)

			end := -1
			for j := i + 2; j < len(lines); j++ {
				if strings.TrimSpace(lines[j]) == "```" {
					end = j
					break
				}
			}
			require.NotEqualf(t, -1, end, "%s:%d: unterminated ```go block", entry.Name(), i+2)

			current := strings.Join(lines[i+2:end], "\n")
			if current != snippet {
				changed = true
				if !accept {
					assert.Equalf(t, snippet, current,
						"%s:%d: embedded snippet %s#%s is out of date; run "+
							"'cd pkg && PULUMI_ACCEPT=1 go test -count=1 ./engine/lifecycletest/providerspec -run TestSpecExamplesInSync'",
						entry.Name(), i+1, srcRel, tag)
				}
			}

			out = append(out, lines[i+1])
			out = append(out, strings.Split(snippet, "\n")...)
			out = append(out, lines[end])
			i = end
		}

		if accept && changed {
			mode := os.FileMode(0o644)
			if info, statErr := os.Stat(mdPath); statErr == nil {
				mode = info.Mode().Perm()
			}
			err := os.WriteFile(mdPath, []byte(strings.Join(out, "\n")), mode)
			require.NoError(t, err)
		}
	}

	require.Positive(t, embedCount, "expected at least one spec-embed example block")
}

func extractGoSnippet(path, tag string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}

	startMarker := "// [spec:" + tag + "]"
	endMarker := "// [/spec:" + tag + "]"

	var (
		inRegion  bool
		found     bool
		collected []string
	)
	for line := range strings.SplitSeq(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if !inRegion {
			if trimmed == startMarker {
				if found {
					return "", fmt.Errorf("duplicate marker %q in %s", startMarker, path)
				}
				inRegion = true
				found = true
			}
			continue
		}
		if trimmed == endMarker {
			inRegion = false
			continue
		}
		collected = append(collected, line)
	}

	if !found {
		return "", fmt.Errorf("marker %q not found in %s", startMarker, path)
	}
	if inRegion {
		return "", fmt.Errorf("unterminated marker %q in %s (missing %q)", startMarker, path, endMarker)
	}
	return strings.Trim(strings.Join(collected, "\n"), "\n"), nil
}
