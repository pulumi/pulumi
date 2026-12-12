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
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/pulumi/pulumi/pkg/v3/engine"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/pkg/v3/testing/pulumi-test-language/providers"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/result"
	"github.com/stretchr/testify/require"
)

func init() {
	LanguageTests["l2-resource-failure-source-context"] = LanguageTest{
		Providers: []func() plugin.Provider{
			func() plugin.Provider { return &providers.FailOnCreateProvider{} },
		},
		Runs: []TestRun{
			{
				AssertPreview: func(l *L, res AssertPreviewArgs) {
					require.True(l, result.IsBail(res.Err), "expected a bail result on preview")
					requireFailedCreateSourceContext(l, res.ProjectDirectory, res.Events, "Preview failed: failed create")
				},
				Assert: func(l *L, res AssertArgs) {
					require.True(l, result.IsBail(res.Err), "expected a bail result")
					requireFailedCreateSourceContext(l, res.ProjectDirectory, res.Events, "failed create")
				},
			},
		},
	}
}

func requireFailedCreateSourceContext(l *L, projectDir string, events []engine.Event, message string) {
	l.Helper()
	for _, d := range updateDiagnostics(events) {
		if d.Severity == diag.Error && d.URN.Name() == "failing" {
			require.Equal(l, colors.Reset+message+colors.Reset+"\n", d.Message)
			requireFailedCreateCallSite(l, projectDir, d.SourceContext)
			return
		}
	}
	require.FailNow(l, "expected to find error diagnostic for failing resource")
}

func requireFailedCreateCallSite(l *L, projectDir string, sourceContext *apitype.DiagnosticSourceContext) {
	l.Helper()
	require.NotNil(l, sourceContext, "expected source context for failing resource")
	require.NotEmpty(l, sourceContext.StackTrace, "expected a captured stack")
	boundary := sourceContext.StackTrace[0].Boundary
	require.NotNil(l, boundary, "expected a capture boundary")
	require.Equal(l, apitype.StackTraceBoundaryKindProgram, boundary.Kind)
	require.NotEmpty(l, boundary.CallSite, "expected a program call site")
	require.Equal(l, sourceContext.SourcePosition, boundary.CallSite)

	position, err := url.Parse(boundary.CallSite)
	require.NoError(l, err)
	require.Equal(l, "project", position.Scheme)
	require.Empty(l, position.Host)
	filename := filepath.FromSlash(strings.TrimPrefix(position.Path, "/"))
	require.True(l, filepath.IsLocal(filename), "expected a path within the project: %q", position.Path)
	lineNumber, _, _ := strings.Cut(position.Fragment, ",")
	line, err := strconv.Atoi(lineNumber)
	require.NoError(l, err)

	source, err := os.ReadFile(filepath.Join(projectDir, filename))
	require.NoError(l, err)
	lines := strings.Split(string(source), "\n")
	require.GreaterOrEqual(l, line, 1)
	require.LessOrEqual(l, line, len(lines))
	declaration := strings.TrimSuffix(lines[line-1], "\r")
	require.Contains(l, declaration, `"failing"`, "expected the call site to name the failing resource")

	rendered := colors.Never.Colorize(sourceContext.Rendered)
	require.Contains(l, rendered, fmt.Sprintf("%s:%d", filepath.ToSlash(filepath.Clean(filename)), line))
	excerpt := regexp.MustCompile(fmt.Sprintf(`(?m)^> *%d│ (.*)$`, line)).FindStringSubmatch(rendered)
	require.Len(l, excerpt, 2, "expected the highlighted declaration")
	require.Equal(l, strings.Fields(declaration), strings.Fields(excerpt[1]))
}
