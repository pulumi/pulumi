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
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/pulumi/pulumi/pkg/v3/display"
	"github.com/pulumi/pulumi/pkg/v3/engine"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/stack"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag/colors"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
)

// SummaryJSON is a one-line JSON summary of a stack operation, intended for
// programmatic / LLM consumers when `--output json` is set.
//
// The shape is intentionally narrower than `apitype.SummaryEvent`: it only
// surfaces the fields that make sense as a final summary of the run (no
// `isPreview`, no `policyPacks`, no `maybeCorrupt`).
type SummaryJSON struct {
	// Result is the high-level outcome of the operation.
	Result apitype.OperationResult `json:"result"`
	// Duration is how long the operation took.
	Duration time.Duration `json:"duration"`
	// Summary is the count per operation kind (create, update, etc).
	Summary display.ResourceChanges `json:"summary,omitempty"`
	// Resources lists each resource the operation acted on, with its planned
	// (or performed) operation. Unchanged (`same`) resources are omitted unless
	// the caller passed `--show-sames`, mirroring the human-readable display.
	Resources []ResourceJSON `json:"resources,omitempty"`
	// Diagnostics lists the errors reported by an operation that did not succeed.
	Diagnostics []DiagnosticJSON `json:"diagnostics,omitempty"`
}

// DiagnosticJSON is a single error in SummaryJSON.Diagnostics.
type DiagnosticJSON struct {
	// Severity is "error", or "info#err" for output the program wrote to stderr.
	Severity diag.Severity `json:"severity"`
	// URN is the resource the error relates to, if any.
	URN string `json:"urn,omitempty"`
	// Message is the error text, without color directives.
	Message string `json:"message"`
}

// ResourceJSON is the per-resource entry that appears in SummaryJSON.Resources.
// It is intentionally compact: property-level detail only appears when the
// caller opts in with `--diff`.
type ResourceJSON struct {
	// URN is the canonical, globally-unique identifier of the resource.
	URN string `json:"urn"`
	// Type is the resource type token (e.g. "aws:s3/bucket:Bucket").
	Type string `json:"type"`
	// Name is the resource's program-assigned name.
	Name string `json:"name"`
	// Op is the planned (preview) or performed (up/destroy/refresh) operation.
	Op apitype.OpType `json:"op"`
	// Parent is the URN of this resource's parent, if any.
	Parent string `json:"parent,omitempty"`
	// Diff maps property paths to their changes; only populated with `--diff`.
	Diff map[string]PropertyDiffJSON `json:"diff,omitempty"`
}

// PropertyDiffJSON is the change to a single property path in ResourceJSON.Diff.
type PropertyDiffJSON struct {
	// Kind is "add", "delete", or "update".
	Kind string `json:"kind"`
	// Old is the previous value; absent for adds.
	Old any `json:"old,omitzero"`
	// New is the new value; absent for deletes.
	New any `json:"new,omitzero"`
}

// summaryJSONFromEvent extracts the summary JSON shape from a SummaryEventPayload.
// The Resources and Diagnostics fields are populated separately by the tap as
// events flow past, so this helper only fills the run-level fields.
func summaryJSONFromEvent(p engine.SummaryEventPayload) SummaryJSON {
	return SummaryJSON{
		Result:   p.Result,
		Duration: p.Duration,
		Summary:  p.ResourceChanges,
	}
}

// resourceJSONFromEvent converts a per-resource pre-event into the summary's
// per-resource JSON shape. Returns nil when the event should be skipped:
// internal events never surface to users, and `same` (unchanged) resources are
// omitted unless the display is configured to show them.
func resourceJSONFromEvent(p engine.ResourcePreEventPayload, showSames bool) *ResourceJSON {
	if p.Internal {
		return nil
	}
	if p.Metadata.Op == deploy.OpSame && !showSames {
		return nil
	}

	// Parent lives on the post-step state when there is one, and falls back to
	// the pre-step state for deletes (where New is nil).
	var parent string
	switch {
	case p.Metadata.New != nil:
		parent = string(p.Metadata.New.Parent)
	case p.Metadata.Old != nil:
		parent = string(p.Metadata.Old.Parent)
	}

	return new(NewResourceJSON(p.Metadata.URN, apitype.OpType(p.Metadata.Op), parent))
}

// NewResourceJSON builds the per-resource summary entry from the fields
// shared by the live display and `pulumi stack history events --summary`.
func NewResourceJSON(urn resource.URN, op apitype.OpType, parent string) ResourceJSON {
	return ResourceJSON{
		URN:    string(urn),
		Type:   string(urn.Type()),
		Name:   urn.Name(),
		Op:     op,
		Parent: parent,
	}
}

// stepDiff returns the property diff that the diff display prints for a step. Creates and deletes, which the
// diff display prints as whole objects, are every property added or deleted.
func stepDiff(step engine.StepEventMetadata, refresh bool) *property.ObjectDiff {
	old, new := step.Old, step.New
	if step.Op == deploy.OpSame || (old == nil && new == nil) {
		return nil
	}
	if step.DetailedDiff != nil && old != nil && new != nil {
		diff, _ := engine.TranslateDetailedDiff(&step, refresh)
		return diff
	}

	var olds, news property.Map
	var include []resource.PropertyKey
	var hide []resource.PropertyPath
	switch {
	case old == nil && new.Outputs.Len() > 0:
		news = new.Outputs
	case old == nil:
		news = new.Inputs
	case new == nil:
		olds = old.Inputs
	default:
		olds, news, include = diffedProperties(step)
		hide = new.HideDiffs
	}

	diff, _ := diffOldNew(olds, news, hide)
	if diff != nil && include != nil {
		excluded := func(k string) bool { return !slices.Contains(include, resource.PropertyKey(k)) }
		maps.DeleteFunc(diff.Adds, func(k string, _ property.Value) bool { return excluded(k) })
		maps.DeleteFunc(diff.Deletes, func(k string, _ property.Value) bool { return excluded(k) })
		maps.DeleteFunc(diff.Updates, func(k string, _ property.ValueDiff) bool { return excluded(k) })
	}
	return diff
}

// StepDiffs computes ResourceJSON.Diff from an operation's resource events. A step has a diff exactly when the
// diff display would print one for it, which requires opts.Type to be DisplayDiff.
type StepDiffs struct {
	opts   Options
	preOps map[resource.URN]display.StepOp
}

func NewStepDiffs(opts Options) *StepDiffs {
	return &StepDiffs{opts: opts, preOps: map[resource.URN]display.StepOp{}}
}

func (d *StepDiffs) shows(step engine.StepEventMetadata) bool {
	return d.opts.Type == DisplayDiff && shouldShow(step, d.opts)
}

// Pre returns the diff for the step of a resource pre-event, or nil if it has none yet.
func (d *StepDiffs) Pre(step engine.StepEventMetadata) map[string]PropertyDiffJSON {
	d.preOps[step.URN] = step.Op
	if !d.shows(step) || diffWaitsForOutputs(step.Op) {
		return nil
	}
	return diffJSONFromStep(step, false, d.opts.ShowSecrets)
}

// Outputs returns the diff for the step of a resource outputs event, or nil if the event does not bring one. The
// resource's pre-event must have been passed to Pre.
func (d *StepDiffs) Outputs(step engine.StepEventMetadata) map[string]PropertyDiffJSON {
	refresh := d.preOps[step.URN] == deploy.OpRefresh
	if !d.shows(step) || !diffReadyAtOutputs(step.Op, refresh) {
		return nil
	}
	return diffJSONFromStep(step, refresh, d.opts.ShowSecrets)
}

// diffJSONFromStep flattens a step's diff into a property path → change map.
func diffJSONFromStep(step engine.StepEventMetadata, refresh, showSecrets bool) map[string]PropertyDiffJSON {
	diff := stepDiff(step, refresh)
	if diff == nil {
		return nil
	}
	out := map[string]PropertyDiffJSON{}
	flattenDiff(out, nil, diff.Adds, diff.Deletes, diff.Updates, showSecrets)
	return out
}

func flattenDiff[K string | int](
	out map[string]PropertyDiffJSON, parent resource.PropertyPath,
	adds, deletes map[K]property.Value, updates map[K]property.ValueDiff, showSecrets bool,
) {
	path := func(k K) resource.PropertyPath { return append(slices.Clone(parent), k) }
	for k, v := range adds {
		out[path(k).String()] = PropertyDiffJSON{Kind: "add", New: propertyValueJSON(v, showSecrets)}
	}
	for k, v := range deletes {
		out[path(k).String()] = PropertyDiffJSON{Kind: "delete", Old: propertyValueJSON(v, showSecrets)}
	}
	for k, u := range updates {
		switch {
		case u.Object != nil:
			flattenDiff(out, path(k), u.Object.Adds, u.Object.Deletes, u.Object.Updates, showSecrets)
		case u.Array != nil:
			flattenDiff(out, path(k), u.Array.Adds, u.Array.Deletes, u.Array.Updates, showSecrets)
		case u.Old.IsNull():
			out[path(k).String()] = PropertyDiffJSON{Kind: "add", New: propertyValueJSON(u.New, showSecrets)}
		case u.New.IsNull():
			out[path(k).String()] = PropertyDiffJSON{Kind: "delete", Old: propertyValueJSON(u.Old, showSecrets)}
		default:
			out[path(k).String()] = PropertyDiffJSON{
				Kind: "update",
				Old:  propertyValueJSON(u.Old, showSecrets),
				New:  propertyValueJSON(u.New, showSecrets),
			}
		}
	}
}

func propertyValueJSON(v property.Value, showSecrets bool) any {
	serialized, err := stack.SerializePropertyValue(context.Background(),
		resource.ToResourcePropertyValue(massagePropertyValue(v, showSecrets)), config.NewPanicCrypter(), showSecrets)
	if err != nil {
		logging.V(7).Infof("failed to serialize property value for the summary diff: %v", err)
		return nil
	}
	return serialized
}

// diagnosticJSONFromEvent converts a diagnostic event into the summary's JSON
// shape. Returns nil for ephemeral events and those that do not report errors.
func diagnosticJSONFromEvent(p engine.DiagEventPayload) *DiagnosticJSON {
	if p.Ephemeral || (p.Severity != diag.Error && p.Severity != diag.Infoerr) {
		return nil
	}
	return &DiagnosticJSON{
		Severity: p.Severity,
		URN:      string(p.URN),
		Message:  strings.TrimRight(colors.Never.Colorize(p.Message), "\n"),
	}
}

// writeSummaryJSON encodes a SummaryJSON to w as a single line.
func writeSummaryJSON(w io.Writer, s SummaryJSON) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return err
	}
	// json.Encoder always appends a trailing newline; that's the line break we want.
	_, err := io.Copy(w, &buf)
	return err
}

// tapSummaryJSON returns a copy of the input channel that, in addition to
// forwarding every event, watches for per-resource events to build up a list
// of affected resources, for diagnostic events to collect errors, and for the
// SummaryEvent to flush the combined summary JSON to stdout as a single line.
//
// The tap is only attached when Options.SummaryJSON is set; the rest of the
// display pipeline is otherwise unaffected.
func tapSummaryJSON(in <-chan engine.Event, opts Options) <-chan engine.Event {
	out := make(chan engine.Event)
	stdout := opts.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	go func() {
		defer close(out)
		var resources []ResourceJSON
		var diagnostics []DiagnosticJSON
		diffs := NewStepDiffs(opts)
		for e := range in {
			switch e.Type { //nolint:exhaustive
			case engine.ResourcePreEvent:
				if payload, ok := e.Payload().(engine.ResourcePreEventPayload); ok {
					diff := diffs.Pre(payload.Metadata)
					if r := resourceJSONFromEvent(payload, opts.ShowSameResources); r != nil {
						r.Diff = diff
						resources = append(resources, *r)
					}
				}
			case engine.ResourceOutputsEvent:
				if payload, ok := e.Payload().(engine.ResourceOutputsEventPayload); ok {
					if diff := diffs.Outputs(payload.Metadata); diff != nil {
						for i, r := range slices.Backward(resources) {
							if r.URN == string(payload.Metadata.URN) {
								resources[i].Diff = diff
								break
							}
						}
					}
				}
			case engine.DiagEvent:
				if payload, ok := e.Payload().(engine.DiagEventPayload); ok {
					if d := diagnosticJSONFromEvent(payload); d != nil {
						diagnostics = append(diagnostics, *d)
					}
				}
			case engine.SummaryEvent:
				if payload, ok := e.Payload().(engine.SummaryEventPayload); ok {
					s := summaryJSONFromEvent(payload)
					s.Resources = resources
					if s.Result != apitype.OperationResultSucceeded {
						s.Diagnostics = diagnostics
					}
					if err := writeSummaryJSON(stdout, s); err != nil {
						fmt.Fprintf(stderr, "warning: failed to write summary JSON: %v\n", err)
					}
				}
			}
			out <- e
			if e.Type == engine.CancelEvent {
				return
			}
		}
	}()
	return out
}
