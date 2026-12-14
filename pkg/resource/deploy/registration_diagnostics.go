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

package deploy

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/rivo/uniseg"

	pkgresource "github.com/pulumi/pulumi/pkg/v3/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
)

type registrationFrame struct {
	filename string
	location string
	line     int
	local    bool
}

// RenderedStepSourceContext formats a step's source context when it comes from the current program run.
func RenderedStepSourceContext(step Step) *apitype.DiagnosticSourceContext {
	state := step.Res()
	// Locations from old state may refer to a different version of the program.
	if state == step.Old() {
		return NewSourceContext(state.SourcePosition, state.StackTrace)
	}
	return renderSourceContext(step.Deployment().sourceContextProjectRoot(), state.SourcePosition, state.StackTrace)
}

func renderSourceContext(
	projectRoot, sourcePosition string, stackTrace []pkgresource.StackFrame,
) *apitype.DiagnosticSourceContext {
	context := NewSourceContext(sourcePosition, stackTrace)
	if projectRoot == "" || context == nil {
		return context
	}

	frames := context.StackTrace
	if len(frames) == 0 {
		frames = []pkgresource.StackFrame{{SourcePosition: context.SourcePosition}}
	}
	context.Rendered = formatRegistrationFrames(projectRoot, frames)
	return context
}

// formatRegistrationFrames shows frames in call order and expands the innermost excerpt when available.
//
//	      main.py:8  site = create_site()
//	   ┌─ components.py:23
//	 22│ def create_site():
//	>23│     site = Site()
//	 24│     return site
//	   └─
func formatRegistrationFrames(projectRoot string, frames []pkgresource.StackFrame) string {
	selected := registrationLocations(projectRoot, programRegistrationFrames(frames))
	if len(selected) == 0 {
		return ""
	}
	var result strings.Builder
	result.WriteString(colors.Reset)
	width := len(strconv.Itoa(selected[len(selected)-1].line + 1))
	gutter := strings.Repeat(" ", width+1)
	filenameIndent := gutter + "   "
	locationWidth := 0
	for _, frame := range selected[:len(selected)-1] {
		locationWidth = max(locationWidth, colors.MeasureColorizedString(frame.location))
	}
	for i, frame := range selected {
		line, location := frame.line, frame.location
		last := i == len(selected)-1
		start, end := line, line
		if last {
			start, end = max(1, line-1), line+1
		}
		var source []string
		if frame.local {
			source = registrationSourceLines(projectRoot, frame.filename, start, end)
		}
		if last && len(source) > 0 && line-start < len(source) {
			result.WriteString(colors.BrightBlack + gutter + "┌─ " + colors.Reset)
			result.WriteString(colors.Cyan + colors.Bold + location + colors.Reset + "\n")
			for i, text := range source {
				number := start + i
				marker := " "
				style := colors.BrightBlack
				if number == line {
					marker = ">"
					style = colors.Cyan + colors.Bold
				}
				fmt.Fprintf(&result, "%s%s%*d│ %s%s\n",
					style, marker, width, number, colors.Reset, literalRegistrationText(text))
			}
			result.WriteString(colors.BrightBlack + gutter + "└─" + colors.Reset + "\n")
			continue
		}
		fmt.Fprintf(&result, "%s%s%s%s", filenameIndent, colors.Cyan, location, colors.Reset)
		if !last && len(source) > 0 {
			if text := strings.TrimSpace(source[0]); text != "" {
				padding := strings.Repeat(" ", locationWidth-colors.MeasureColorizedString(location)+2)
				fmt.Fprintf(&result, "%s%s%s%s", padding, colors.BrightBlack, literalRegistrationText(text), colors.Reset)
			}
		}
		result.WriteByte('\n')
	}
	return strings.TrimSuffix(result.String(), "\n")
}

// programRegistrationFrames selects the program capture and starts at its call site.
func programRegistrationFrames(frames []pkgresource.StackFrame) []pkgresource.StackFrame {
	start, end, firstBoundary := 0, len(frames), len(frames)
	foundProgram := false
	for i, frame := range frames {
		if frame.Boundary == nil {
			continue
		}
		firstBoundary = min(firstBoundary, i)
		if foundProgram {
			end = i
			break
		}
		if frame.Boundary.Kind == apitype.StackTraceBoundaryKindProgram {
			start = i
			foundProgram = true
		}
	}
	if !foundProgram {
		return frames[:firstBoundary]
	}
	frames = frames[start:end]
	if callSite := frames[0].Boundary.CallSite; callSite != "" {
		for i, frame := range frames {
			if frame.SourcePosition == callSite {
				return frames[i:]
			}
		}
	}
	return frames
}

// registrationLocations skips SDK and runtime frames and resolves positions such as project:///main.py#12,5
// or file:///app/main.py#12.
func registrationLocations(projectRoot string, frames []pkgresource.StackFrame) []registrationFrame {
	var selected []registrationFrame
	for _, frame := range frames {
		if frame.Origin == "pulumi" || frame.Origin == "runtime" {
			continue
		}
		filename, line := "", 0
		position, err := url.Parse(frame.SourcePosition)
		if err == nil && position.Host == "" {
			lineNumber, _, _ := strings.Cut(position.Fragment, ",")
			line, err = strconv.Atoi(lineNumber)
			if err == nil && line > 0 && line < math.MaxInt {
				switch position.Scheme {
				case "project":
					filename = filepath.Join(projectRoot, filepath.FromSlash(strings.TrimPrefix(position.Path, "/")))
				case "file":
					filename = filepath.FromSlash(position.Path)
				}
			}
		}
		if filename == "" {
			if frame.Module != "" {
				location := literalRegistrationText(logging.FilterString(frame.Module))
				selected = append(selected, registrationFrame{location: location})
			}
			continue
		}
		rel, err := filepath.Rel(projectRoot, filename)
		local := err == nil && filepath.IsLocal(rel)
		display := filepath.ToSlash(filename)
		if local {
			display = filepath.ToSlash(rel)
		} else if frame.Module != "" {
			display = frame.Module + " — " + display
		}
		location := fmt.Sprintf("%s:%d", literalRegistrationText(logging.FilterString(display)), line)
		selected = append(selected, registrationFrame{
			filename: filename, location: location, line: line, local: local,
		})
	}
	slices.Reverse(selected)
	return selected
}

// registrationSourceLines reads an inclusive, one-based line range from a file under the project root
// and redacts secrets before returning the excerpt.
func registrationSourceLines(projectRoot, filename string, first, last int) []string {
	rel, err := filepath.Rel(projectRoot, filename)
	if err != nil || !filepath.IsLocal(rel) {
		return nil
	}
	root, err := os.OpenRoot(projectRoot)
	if err != nil {
		return nil
	}
	defer root.Close()
	info, err := root.Stat(rel)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	file, err := root.Open(rel)
	if err != nil {
		return nil
	}
	defer file.Close()
	scanner := bufio.NewScanner(io.LimitReader(file, 1024*1024))
	var lines []string
	for n := 1; n <= last && scanner.Scan(); n++ {
		if n >= first {
			lines = append(lines, scanner.Text())
		}
	}
	filtered := strings.Split(logging.FilterString(strings.Join(lines, "\n")), "\n")
	if len(filtered) != len(lines) {
		// A multiline redaction changed the line numbers, or there was no source.
		return nil
	}
	for i, line := range filtered {
		filtered[i] = expandRegistrationTabs(line)
	}
	return filtered
}

// expandRegistrationTabs expands tabs to four-column stops relative to the source line.
func expandRegistrationTabs(line string) string {
	if !strings.ContainsRune(line, '\t') {
		return line
	}
	const tabWidth = 4
	var expanded strings.Builder
	column := 0
	for {
		prefix, rest, tab := strings.Cut(line, "\t")
		expanded.WriteString(prefix)
		if !tab {
			return expanded.String()
		}
		column += uniseg.StringWidth(prefix)
		padding := tabWidth - column%tabWidth
		expanded.WriteString(strings.Repeat(" ", padding))
		column += padding
		line = rest
	}
}

// literalRegistrationText splits markup openers with a reset so text like <{%reset%}> prints literally.
func literalRegistrationText(s string) string {
	return strings.ReplaceAll(s, "<{%", "<"+colors.Reset+"{%")
}

func (d *Deployment) sourceContextProjectRoot() string {
	if source, ok := d.source.(*evalSource); ok {
		return source.runinfo.ProjectRoot
	}
	return ""
}
