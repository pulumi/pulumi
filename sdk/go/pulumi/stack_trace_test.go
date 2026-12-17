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

package pulumi

import (
	"fmt"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

func TestStackFrameIdentity(t *testing.T) {
	t.Parallel()
	modules := []string{
		pulumiSDKModule, "github.com/pulumi/pulumi-aws/sdk/v7",
		"example.com/app/plugin", "example.com/app", "gopkg.in/yaml.v3",
	}
	for _, test := range []struct {
		name, function, file, module, origin string
	}{
		{"SDK", pulumiSDKModule + "/go/pulumi.(*Context).RegisterResource", "", pulumiSDKModule, "pulumi"},
		{
			"provider SDK", "github.com/pulumi/pulumi-aws/sdk/v7/go/aws/s3.NewBucket", "",
			"github.com/pulumi/pulumi-aws/sdk/v7", "",
		},
		{"similar module", pulumiSDKModule + "0/go/pulumi.RegisterResource", "", pulumiSDKModule + "0/go/pulumi", ""},
		{"application", "example.com/app/components.NewSite", "", "example.com/app", ""},
		{"nested module", "example.com/app/plugin/handler.Handle", "", "example.com/app/plugin", ""},
		{
			"generic receiver", "example.com/app/components.(*Builder[example.com/other.Type]).Build", "",
			"example.com/app", "",
		},
		{"escaped package", "gopkg.in/yaml%2ev3.Marshal", "", "gopkg.in/yaml.v3", ""},
		{"runtime", "runtime.goexit", filepath.Join(stackTraceRuntimeSource(), "runtime/asm_arm64.s"), "runtime", "runtime"},
		{"trimpath runtime", "net/http.(*Server).Serve", "net/http/server.go", "net/http", "runtime"},
		{"unknown", "", "", "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			module, origin := stackFrameIdentity(runtime.Frame{Function: test.function, File: test.file}, modules)
			assert.Equal(t, test.module, module)
			assert.Equal(t, test.origin, origin)
		})
	}
}

func TestStackTraceRetainsDeepFramesAndMetadata(t *testing.T) {
	t.Parallel()
	ctx := &Context{}
	var capture func(int) *pulumirpc.StackTrace
	capture = func(depth int) *pulumirpc.StackTrace {
		if depth == 0 {
			return ctx.getStackTrace(0)
		}
		return capture(depth - 1)
	}
	trace := capture(300)
	require.Greater(t, len(trace.Frames), 300)
	assert.Equal(t, pulumiSDKModule, trace.Frames[0].Module)
	assert.Equal(t, "pulumi", trace.Frames[0].Origin)
	assert.Equal(t, "runtime", trace.Frames[len(trace.Frames)-1].Module)
	assert.Equal(t, "runtime", trace.Frames[len(trace.Frames)-1].Origin)
}

func TestStackTracesDoNotShareFrames(t *testing.T) {
	t.Parallel()
	ctx := &Context{}
	lines := make([]int32, 0, 2)
	for range 2 {
		trace := ctx.getStackTrace(0)
		require.NotNil(t, trace.Frames[0].Pc)
		lines = append(lines, trace.Frames[0].Pc.Line)
		trace.Frames[0].Pc.Line = 0
	}
	assert.Equal(t, lines[0], lines[1])
}

// BenchmarkGetStackTrace captures stacks of growing depths, as a program does for each resource that it registers.
func BenchmarkGetStackTrace(b *testing.B) {
	ctx := &Context{}
	var capture func(int) *pulumirpc.StackTrace
	capture = func(depth int) *pulumirpc.StackTrace {
		if depth == 0 {
			return ctx.getStackTrace(0)
		}
		return capture(depth - 1)
	}
	for _, depth := range []int{10, 50, 100} {
		b.Run(fmt.Sprintf("depth-%d", depth), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				capture(depth)
			}
		})
	}
}
