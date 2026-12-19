// Copyright 2020, Pulumi Corporation.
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

package engine

import (
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/diag"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/stretchr/testify/assert"
)

func TestTrySendEvent(t *testing.T) {
	t.Parallel()
	e := Event{}
	c := make(chan Event, 100)
	assert.Equal(t, true, trySendEvent(c, e))
	close(c)
	assert.Equal(t, false, trySendEvent(c, e))
}

func TestTryCloseEventChan(t *testing.T) {
	t.Parallel()
	c := make(chan Event, 100)
	assert.Equal(t, true, tryCloseEventChan(c))
	assert.Equal(t, false, tryCloseEventChan(c))
}

func TestDiagEventReportsExistsURNAtStackLevel(t *testing.T) {
	t.Parallel()

	c := make(chan Event, 2)
	e := eventEmitter{ch: c}

	urn := resource.URN("urn:pulumi:stack::project::pkgA:m:typA::__exists__1")
	diagEvent(&e, diag.Message(urn, "exists"), "", "exists", diag.Warning, false)
	assert.Equal(t, resource.URN(""), (<-c).Payload().(DiagEventPayload).URN)

	urn = resource.URN("urn:pulumi:stack::project::pkgA:m:typA::res")
	diagEvent(&e, diag.Message(urn, "resource"), "", "resource", diag.Warning, false)
	assert.Equal(t, urn, (<-c).Payload().(DiagEventPayload).URN)
}

func TestUpdateStartedEventIsInternal(t *testing.T) {
	t.Parallel()

	e := NewEvent(UpdateStartedEventPayload{
		UpdateID:  "update-1",
		Version:   3,
		Permalink: "https://app.pulumi.com/org/proj/stack/updates/3",
	})

	assert.Equal(t, UpdateStartedEvent, e.Type)
	assert.True(t, e.Internal())
}

func TestDiagnosticSourceContextPreservesOriginalMessage(t *testing.T) {
	t.Parallel()
	events := make(chan Event, 1)
	emitter := eventEmitter{ch: events}
	source := &apitype.DiagnosticSourceContext{
		SourcePosition: "project:///main.py#5",
		StackTrace:     []apitype.StackFrameV1{{SourcePosition: "project:///main.py#5"}},
		Rendered:       "main.py:5 res = Resource('x')",
	}
	diagnostic := diag.Message("", "invalid port")
	diagnostic.SourceContext = source
	diagEvent(&emitter, diagnostic, "error: ", "invalid port", diag.Error, false)
	payload := (<-events).Payload().(DiagEventPayload)
	assert.Equal(t, "invalid port", payload.Message)
	assert.Equal(t, source, payload.SourceContext)
	source.Rendered = "changed"
	source.StackTrace[0].SourcePosition = "changed"
	assert.Equal(t, "main.py:5 res = Resource('x')", payload.SourceContext.Rendered)
	assert.Equal(t, "project:///main.py#5", payload.SourceContext.StackTrace[0].SourcePosition)
}
