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

package display

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/pulumi/pulumi/pkg/v3/engine"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/tokens"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiagnosticSourceContextRendering(t *testing.T) {
	t.Parallel()

	var jsonEvent apitype.EngineEvent
	require.NoError(t, json.Unmarshal([]byte(`{
        "diagnosticEvent": {
            "urn": "urn:pulumi:stack::project::example:index:Service::site",
            "severity": "error",
            "color": "raw",
            "sourceContext": {
                "rendered": "  ┌─ main.py:2\n>2│ site = Service(port=0)\n  └─"
            }
        }
    }`), &jsonEvent))
	jsonEvent.DiagnosticEvent.Message = colors.SpecNote + "invalid port\n\n" + colors.Reset + "\n"
	event, err := ConvertJSONEvent(jsonEvent)
	require.NoError(t, err)

	opts := defaultOpts()
	opts.Color = colors.Never
	diff := renderDiffDiagEvent(event.Payload().(engine.DiagEventPayload), opts)
	const wantDiff = `invalid port

  ┌─ main.py:2
>2│ site = Service(port=0)
  └─

`
	assert.Equal(t, wantDiff, diff)

	var stdout, stderr bytes.Buffer
	opts.Stdout, opts.Stderr = &stdout, &stderr
	events := sliceToBufferedChan([]engine.Event{event, engine.NewCancelEvent()})
	done := make(chan bool)
	go ShowProgressEvents("test", "update", tokens.MustParseStackName("stack"), "project", "", events, done, opts, false)
	<-done
	const wantProgress = `    invalid port

      ┌─ main.py:2
    >2│ site = Service(port=0)
      └─`
	output := strings.ReplaceAll(stdout.String(), "\n    \n", "\n\n")
	assert.Contains(t, output, wantProgress)
	assert.Equal(t, 1, strings.Count(output, "┌─ main.py:2"))
}

func TestDiagnosticANSIColors(t *testing.T) {
	t.Parallel()

	var jsonEvent apitype.EngineEvent
	require.NoError(t, json.Unmarshal([]byte(`{
        "diagnosticEvent": {
            "urn": "urn:pulumi:stack::project::pulumi:pulumi:Stack::project-stack",
            "severity": "error",
            "color": "never",
            "prefix": "\u001b[31merror: \u001b[0m",
            "message": "Error: failure\n    at main (\u001b[4mindex.ts:3:7\u001b[24m)\n"
        }
    }`), &jsonEvent))
	event, err := ConvertJSONEvent(jsonEvent)
	require.NoError(t, err)
	payload := event.Payload().(engine.DiagEventPayload)

	for _, color := range []colors.Colorization{colors.Never, colors.Always, colors.Raw} {
		t.Run(string(color), func(t *testing.T) {
			t.Parallel()

			opts := defaultOpts()
			opts.Color = color
			diff := renderDiffDiagEvent(payload, opts)

			var stdout, stderr bytes.Buffer
			opts.Stdout, opts.Stderr = &stdout, &stderr
			events := sliceToBufferedChan([]engine.Event{event, engine.NewCancelEvent()})
			done := make(chan bool)
			go ShowProgressEvents("test", "update", tokens.MustParseStackName("stack"), "project", "",
				events, done, opts, false)
			<-done

			for _, output := range []string{diff, stdout.String() + stderr.String()} {
				assert.Contains(t, output, "Error: failure")
				if color == colors.Never {
					assert.Contains(t, output, "error: Error: failure")
					assert.Contains(t, output, "at main (index.ts:3:7)")
					assert.NotContains(t, output, "\x1b")
				} else {
					assert.Contains(t, output, payload.Prefix)
					assert.Contains(t, output, "\x1b[4mindex.ts:3:7\x1b[24m")
				}
			}
		})
	}
}
