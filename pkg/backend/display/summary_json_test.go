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
	"io"
	"strings"
	"testing"
	"time"

	"github.com/pulumi/pulumi/pkg/v3/display"
	"github.com/pulumi/pulumi/pkg/v3/engine"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/plugin"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// makePreEvent is a small helper to keep the per-resource event tests readable.
func makePreEvent(op display.StepOp, urn resource.URN, newParent, oldParent resource.URN, internal bool,
) engine.ResourcePreEventPayload {
	meta := engine.StepEventMetadata{
		Op:  op,
		URN: urn,
	}
	if newParent != "" || op != deploy.OpDelete {
		meta.New = &engine.StepEventStateMetadata{URN: urn, Parent: newParent}
	}
	if oldParent != "" {
		meta.Old = &engine.StepEventStateMetadata{URN: urn, Parent: oldParent}
	}
	return engine.ResourcePreEventPayload{Metadata: meta, Internal: internal}
}

func TestSummaryJSONFromEvent(t *testing.T) {
	t.Parallel()

	payload := engine.SummaryEventPayload{
		Result:          apitype.OperationResultSucceeded,
		Duration:        7 * time.Second,
		ResourceChanges: display.ResourceChanges{"create": 2, "update": 1},
	}

	got := summaryJSONFromEvent(payload)

	assert.Equal(t, apitype.OperationResultSucceeded, got.Result)
	assert.Equal(t, 7*time.Second, got.Duration)
	assert.Equal(t, 2, got.Summary["create"])
	assert.Equal(t, 1, got.Summary["update"])
}

func TestWriteSummaryJSON(t *testing.T) {
	t.Parallel()

	s := SummaryJSON{
		Result:   apitype.OperationResultFailed,
		Duration: 3 * time.Second,
		Summary:  display.ResourceChanges{"delete": 1},
	}

	var buf bytes.Buffer
	require.NoError(t, writeSummaryJSON(&buf, s))

	// Output is a single line of JSON terminated by a newline.
	out := buf.String()
	assert.True(t, strings.HasSuffix(out, "\n"), "output should end with newline")
	assert.Equal(t, 1, strings.Count(out, "\n"), "output should be a single line")

	var roundTrip SummaryJSON
	require.NoError(t, json.Unmarshal([]byte(out), &roundTrip))
	assert.Equal(t, s, roundTrip)

	// The wire shape uses our preferred keys.
	assert.Contains(t, out, `"result":"failed"`)
	assert.Contains(t, out, `"summary":`)
	assert.NotContains(t, out, "changeSummary")
	assert.NotContains(t, out, "resourceChanges")
}

func TestTapSummaryJSON_EmitsOnSummaryEvent(t *testing.T) {
	t.Parallel()

	in := make(chan engine.Event, 2)
	in <- engine.NewEvent(engine.SummaryEventPayload{
		Result:          apitype.OperationResultSucceeded,
		Duration:        1 * time.Second,
		ResourceChanges: display.ResourceChanges{"same": 5},
	})
	close(in)

	var buf bytes.Buffer
	out := tapSummaryJSON(in, Options{Stdout: &buf})

	// Drain the output channel so the goroutine completes.
	for range out {
	}

	var summary SummaryJSON
	require.NoError(t, json.Unmarshal(buf.Bytes(), &summary))
	assert.Equal(t, apitype.OperationResultSucceeded, summary.Result)
	assert.Equal(t, 1*time.Second, summary.Duration)
	assert.Equal(t, 5, summary.Summary["same"])
}

func TestResourceJSONFromEvent_SkipsInternal(t *testing.T) {
	t.Parallel()

	urn := resource.NewURN("dev", "myapp", "", "aws:s3/bucket:Bucket", "mybucket")
	payload := makePreEvent(deploy.OpCreate, urn, "parent-urn", "", true /* internal */)

	got := resourceJSONFromEvent(payload, false)
	assert.Nil(t, got, "internal events must not surface in the summary")
}

func TestResourceJSONFromEvent_SkipsSameByDefault(t *testing.T) {
	t.Parallel()

	urn := resource.NewURN("dev", "myapp", "", "aws:s3/bucket:Bucket", "mybucket")
	payload := makePreEvent(deploy.OpSame, urn, "parent-urn", "", false)

	got := resourceJSONFromEvent(payload, false /* showSames */)
	assert.Nil(t, got, "same resources are filtered out unless --show-sames is set")
}

func TestResourceJSONFromEvent_IncludesSameWhenShowSames(t *testing.T) {
	t.Parallel()

	urn := resource.NewURN("dev", "myapp", "", "aws:s3/bucket:Bucket", "mybucket")
	payload := makePreEvent(deploy.OpSame, urn, "parent-urn", "", false)

	got := resourceJSONFromEvent(payload, true /* showSames */)
	require.NotNil(t, got)
	assert.Equal(t, apitype.OpType("same"), got.Op)
}

func TestResourceJSONFromEvent_ExtractsTypeAndName(t *testing.T) {
	t.Parallel()

	urn := resource.NewURN("dev", "myapp", "", "aws:s3/bucket:Bucket", "mybucket")
	parentURN := resource.NewURN("dev", "myapp", "", "pulumi:pulumi:Stack", "myapp-dev")
	payload := makePreEvent(deploy.OpUpdate, urn, parentURN, "", false)

	got := resourceJSONFromEvent(payload, false)
	require.NotNil(t, got)
	assert.Equal(t, string(urn), got.URN)
	assert.Equal(t, "aws:s3/bucket:Bucket", got.Type)
	assert.Equal(t, "mybucket", got.Name)
	assert.Equal(t, apitype.OpType("update"), got.Op)
	assert.Equal(t, string(parentURN), got.Parent)
}

func TestResourceJSONFromEvent_ParentFallsBackToOldOnDelete(t *testing.T) {
	t.Parallel()

	// Deletes carry only the Old state — New is nil. The parent URN must still
	// be reported.
	urn := resource.NewURN("dev", "myapp", "", "aws:s3/bucket:Bucket", "mybucket")
	parentURN := resource.NewURN("dev", "myapp", "", "pulumi:pulumi:Stack", "myapp-dev")
	payload := engine.ResourcePreEventPayload{
		Metadata: engine.StepEventMetadata{
			Op:  deploy.OpDelete,
			URN: urn,
			Old: &engine.StepEventStateMetadata{URN: urn, Parent: parentURN},
			// New is nil for deletes.
		},
	}

	got := resourceJSONFromEvent(payload, false)
	require.NotNil(t, got)
	assert.Equal(t, string(parentURN), got.Parent)
	assert.Equal(t, apitype.OpType("delete"), got.Op)
}

func TestTapSummaryJSON_AccumulatesResources(t *testing.T) {
	t.Parallel()

	bucketURN := resource.NewURN("dev", "myapp", "", "aws:s3/bucket:Bucket", "mybucket")
	stackURN := resource.NewURN("dev", "myapp", "", "pulumi:pulumi:Stack", "myapp-dev")
	tableURN := resource.NewURN("dev", "myapp", "", "aws:dynamodb/table:Table", "mytable")

	in := make(chan engine.Event, 5)
	// Stack: surfaced (not internal, not same).
	in <- engine.NewEvent(makePreEvent(deploy.OpCreate, stackURN, "", "", false))
	// Bucket: surfaced with parent.
	in <- engine.NewEvent(makePreEvent(deploy.OpCreate, bucketURN, stackURN, "", false))
	// Table same: filtered out (showSames = false below).
	in <- engine.NewEvent(makePreEvent(deploy.OpSame, tableURN, stackURN, "", false))
	// Internal create: filtered out regardless.
	in <- engine.NewEvent(makePreEvent(deploy.OpCreate, bucketURN, stackURN, "", true))
	in <- engine.NewEvent(engine.SummaryEventPayload{
		Result:          apitype.OperationResultSucceeded,
		Duration:        2 * time.Second,
		ResourceChanges: display.ResourceChanges{"create": 2},
	})
	close(in)

	var buf bytes.Buffer
	out := tapSummaryJSON(in, Options{Stdout: &buf})
	for range out {
	}

	var summary SummaryJSON
	require.NoError(t, json.Unmarshal(buf.Bytes(), &summary))

	require.Len(t, summary.Resources, 2, "expected stack + bucket; same and internal must be filtered")
	assert.Equal(t, string(stackURN), summary.Resources[0].URN)
	assert.Equal(t, apitype.OpType("create"), summary.Resources[0].Op)
	assert.Empty(t, summary.Resources[0].Parent)

	assert.Equal(t, string(bucketURN), summary.Resources[1].URN)
	assert.Equal(t, "aws:s3/bucket:Bucket", summary.Resources[1].Type)
	assert.Equal(t, "mybucket", summary.Resources[1].Name)
	assert.Equal(t, string(stackURN), summary.Resources[1].Parent)
}

func TestTapSummaryJSON_OmitsResourcesFieldWhenEmpty(t *testing.T) {
	t.Parallel()

	// No per-resource events: the summary JSON should not include a "resources"
	// key at all.
	in := make(chan engine.Event, 1)
	in <- engine.NewEvent(engine.SummaryEventPayload{
		Result:   apitype.OperationResultSucceeded,
		Duration: 1 * time.Second,
	})
	close(in)

	var buf bytes.Buffer
	out := tapSummaryJSON(in, Options{Stdout: &buf})
	for range out {
	}

	assert.NotContains(t, buf.String(), `"resources"`)
}

func TestTapSummaryJSON_Diagnostics(t *testing.T) {
	t.Parallel()

	urn := resource.NewURN("dev", "myapp", "", "aws:s3/bucket:Bucket", "mybucket")
	events := []engine.DiagEventPayload{
		{
			URN:      urn,
			Prefix:   colors.SpecError + "error: " + colors.Reset,
			Message:  colors.SpecNote + "creation failed: <quota>" + colors.Reset + "\n",
			Severity: diag.Error,
		},
		{Message: "Traceback\n", Severity: diag.Infoerr},
		{Message: "transient", Severity: diag.Error, Ephemeral: true},
		{Message: "deprecated", Severity: diag.Warning},
		{Message: "hello", Severity: diag.Info},
		{Message: "noise", Severity: diag.Debug},
	}
	diagnostics := `,"diagnostics":[` +
		`{"severity":"error","urn":"` + string(urn) + `","message":"creation failed: <quota>"},` +
		`{"severity":"info#err","message":"Traceback"}]`

	tests := []struct {
		result apitype.OperationResult
		want   string
	}{
		{apitype.OperationResultFailed, `{"result":"failed","duration":1` + diagnostics + "}\n"},
		{apitype.OperationResultCanceled, `{"result":"canceled","duration":1` + diagnostics + "}\n"},
		{apitype.OperationResultSucceeded, `{"result":"succeeded","duration":1}` + "\n"},
	}
	for _, tt := range tests {
		t.Run(string(tt.result), func(t *testing.T) {
			t.Parallel()

			in := make(chan engine.Event, len(events)+1)
			for _, e := range events {
				in <- engine.NewEvent(e)
			}
			in <- engine.NewEvent(engine.SummaryEventPayload{Result: tt.result, Duration: 1})
			close(in)

			var buf bytes.Buffer
			for range tapSummaryJSON(in, Options{Stdout: &buf}) {
			}
			assert.Equal(t, tt.want, buf.String())
		})
	}
}

func TestDiffJSONFromStep(t *testing.T) {
	t.Parallel()

	props := func(kvs map[string]property.Value) property.Map { return property.NewMap(kvs) }
	state := func(inputs, outputs property.Map) *engine.StepEventStateMetadata {
		return &engine.StepEventStateMetadata{Inputs: inputs, Outputs: outputs}
	}
	private := props(map[string]property.Value{"acl": property.New("private")})
	public := props(map[string]property.Value{"acl": property.New("public-read")})
	aclUpdate := map[string]PropertyDiffJSON{"acl": {Kind: "update", Old: "private", New: "public-read"}}

	tests := []struct {
		name    string
		step    engine.StepEventMetadata
		refresh bool
		want    map[string]PropertyDiffJSON
	}{
		{
			name: "update diffs inputs at each changed path",
			step: engine.StepEventMetadata{
				Op: deploy.OpUpdate,
				Old: state(props(map[string]property.Value{
					"acl":    property.New("private"),
					"tags":   property.New(map[string]property.Value{"env": property.New("dev")}),
					"ports":  property.New([]property.Value{property.New(80.0)}),
					"secret": property.New("hunter2").WithSecret(true),
				}), property.Map{}),
				New: state(props(map[string]property.Value{
					"acl": property.New("public-read"),
					"tags": property.New(map[string]property.Value{
						"env": property.New("dev"), "team": property.New("infra"),
					}),
					"ports": property.New([]property.Value{property.New(80.0), property.New(443.0)}),
				}), property.Map{}),
			},
			want: map[string]PropertyDiffJSON{
				"acl":       {Kind: "update", Old: "private", New: "public-read"},
				"tags.team": {Kind: "add", New: "infra"},
				"ports[1]":  {Kind: "add", New: 443.0},
				"secret":    {Kind: "delete", Old: "[secret]"},
			},
		},
		{
			name: "update limited to the keys the provider reported",
			step: engine.StepEventMetadata{
				Op:    deploy.OpUpdate,
				Diffs: []resource.PropertyKey{"acl"},
				Old: state(props(map[string]property.Value{
					"acl": property.New("private"), "etag": property.New("abc"),
				}), property.Map{}),
				New: state(props(map[string]property.Value{
					"acl": property.New("public-read"), "etag": property.New("def"),
				}), property.Map{}),
			},
			want: aclUpdate,
		},
		{
			name: "update with new outputs diffs outputs",
			step: engine.StepEventMetadata{
				Op:  deploy.OpUpdate,
				Old: state(private, private),
				New: state(private, public),
			},
			want: aclUpdate,
		},
		{
			name: "import diffs inputs even with new outputs",
			step: engine.StepEventMetadata{
				Op:  deploy.OpImport,
				Old: state(private, private),
				New: state(public, private),
			},
			want: aclUpdate,
		},
		{
			name: "hidden paths are left out",
			step: engine.StepEventMetadata{
				Op:  deploy.OpUpdate,
				Old: state(private, property.Map{}),
				New: &engine.StepEventStateMetadata{Inputs: public, HideDiffs: []resource.PropertyPath{{"acl"}}},
			},
			want: nil,
		},
		{
			name: "detailed diff is used when the provider gives one",
			step: engine.StepEventMetadata{
				Op:           deploy.OpUpdate,
				Old:          state(property.Map{}, private),
				New:          state(public, property.Map{}),
				DetailedDiff: map[string]plugin.PropertyDiff{"acl": {Kind: plugin.DiffUpdate}},
			},
			want: aclUpdate,
		},
		{
			name: "refresh detailed diff reads new values from outputs",
			step: engine.StepEventMetadata{
				Op:           deploy.OpUpdate,
				Old:          state(private, private),
				New:          state(private, public),
				DetailedDiff: map[string]plugin.PropertyDiff{"acl": {Kind: plugin.DiffUpdate}},
			},
			refresh: true,
			want:    aclUpdate,
		},
		{
			name: "create adds every input",
			step: engine.StepEventMetadata{Op: deploy.OpCreate, New: state(private, property.Map{})},
			want: map[string]PropertyDiffJSON{"acl": {Kind: "add", New: "private"}},
		},
		{
			name: "delete removes every input",
			step: engine.StepEventMetadata{Op: deploy.OpDelete, Old: state(private, property.Map{})},
			want: map[string]PropertyDiffJSON{"acl": {Kind: "delete", Old: "private"}},
		},
		{
			name: "step without states has no diff",
			step: engine.StepEventMetadata{Op: deploy.OpUpdate},
			want: nil,
		},
		{
			name: "same never has a diff",
			step: engine.StepEventMetadata{
				Op:  deploy.OpSame,
				Old: state(private, property.Map{}),
				New: state(public, property.Map{}),
			},
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := diffJSONFromStep(tt.step, tt.refresh, false)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestTapSummaryJSON_Diff(t *testing.T) {
	t.Parallel()

	urn := resource.NewURN("dev", "myapp", "", "aws:s3/bucket:Bucket", "mybucket")
	state := func(acl string) *engine.StepEventStateMetadata {
		acls := property.NewMap(map[string]property.Value{"acl": property.New(acl)})
		return &engine.StepEventStateMetadata{URN: urn, Inputs: acls, Outputs: acls}
	}
	step := func(op display.StepOp) engine.StepEventMetadata {
		return engine.StepEventMetadata{Op: op, URN: urn, Old: state("private"), New: state("public-read")}
	}
	aclUpdate := map[string]PropertyDiffJSON{"acl": {Kind: "update", Old: "private", New: "public-read"}}

	tests := []struct {
		name   string
		opts   Options
		events []any
		want   map[string]PropertyDiffJSON
	}{
		{
			name:   "no diff without --diff",
			events: []any{engine.ResourcePreEventPayload{Metadata: step(deploy.OpUpdate)}},
			want:   nil,
		},
		{
			name:   "update is diffed at its pre-event",
			opts:   Options{Type: DisplayDiff},
			events: []any{engine.ResourcePreEventPayload{Metadata: step(deploy.OpUpdate)}},
			want:   aclUpdate,
		},
		{
			name:   "replacement steps the diff display hides have no diff",
			opts:   Options{Type: DisplayDiff},
			events: []any{engine.ResourcePreEventPayload{Metadata: step(deploy.OpCreateReplacement)}},
			want:   nil,
		},
		{
			name:   "refresh has no diff until its outputs arrive",
			opts:   Options{Type: DisplayDiff},
			events: []any{engine.ResourcePreEventPayload{Metadata: step(deploy.OpRefresh)}},
			want:   nil,
		},
		{
			name: "refresh that found a change is diffed at its outputs event",
			opts: Options{Type: DisplayDiff},
			events: []any{
				engine.ResourcePreEventPayload{Metadata: step(deploy.OpRefresh)},
				engine.ResourceOutputsEventPayload{Metadata: step(deploy.OpUpdate)},
			},
			want: aclUpdate,
		},
		{
			name: "refresh that found a deletion has no diff",
			opts: Options{Type: DisplayDiff},
			events: []any{
				engine.ResourcePreEventPayload{Metadata: step(deploy.OpRefresh)},
				engine.ResourceOutputsEventPayload{Metadata: step(deploy.OpDelete)},
			},
			want: nil,
		},
		{
			name: "import is diffed at its outputs event",
			opts: Options{Type: DisplayDiff},
			events: []any{
				engine.ResourcePreEventPayload{Metadata: step(deploy.OpImport)},
				engine.ResourceOutputsEventPayload{Metadata: step(deploy.OpImport)},
			},
			want: aclUpdate,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			in := make(chan engine.Event, len(tt.events)+1)
			for _, e := range tt.events {
				switch e := e.(type) {
				case engine.ResourcePreEventPayload:
					in <- engine.NewEvent(e)
				case engine.ResourceOutputsEventPayload:
					in <- engine.NewEvent(e)
				}
			}
			in <- engine.NewEvent(engine.SummaryEventPayload{Result: apitype.OperationResultSucceeded})
			close(in)

			var buf bytes.Buffer
			tt.opts.Stdout = &buf
			for range tapSummaryJSON(in, tt.opts) {
			}

			var summary SummaryJSON
			require.NoError(t, json.Unmarshal(buf.Bytes(), &summary))
			require.Len(t, summary.Resources, 1)
			assert.Equal(t, tt.want, summary.Resources[0].Diff)
		})
	}
}

func TestTapSummaryJSON_ReturnsOnCancelEvent(t *testing.T) {
	t.Parallel()

	// The input channel is intentionally never closed: the tap must terminate
	// on CancelEvent alone. startEventLogger never closes its output channel,
	// so a tap that waits for closure deadlocks the whole display pipeline.
	in := make(chan engine.Event, 1)
	in <- engine.NewCancelEvent()

	out := tapSummaryJSON(in, Options{Stdout: io.Discard})

	done := make(chan struct{})
	go func() {
		for range out {
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		require.FailNow(t, "tap did not return after CancelEvent")
	}
}
