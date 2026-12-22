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
	"net/url"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi-internal/gsync"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
	"google.golang.org/protobuf/proto"
)

const pulumiSDKModule = "github.com/pulumi/pulumi/sdk/v3"

// stackTraceRuntimeSource finds the standard library source root from the compiled path of [runtime.Callers].
var stackTraceRuntimeSource = sync.OnceValue(func() string {
	function := runtime.FuncForPC(reflect.ValueOf(runtime.Callers).Pointer())
	file, _ := function.FileLine(function.Entry())
	return filepath.Dir(filepath.Dir(file))
})

var stackTraceBuildInfo = sync.OnceValue(func() *debug.BuildInfo {
	info, _ := debug.ReadBuildInfo()
	return info
})

var stackTraceModules = sync.OnceValue(func() []string {
	modules := []string{pulumiSDKModule}
	if info := stackTraceBuildInfo(); info != nil {
		if info.Main.Path != "" {
			modules = append(modules, info.Main.Path)
		}
		for _, dependency := range info.Deps {
			// Keep the module's import identity, including when its source is replaced locally.
			modules = append(modules, dependency.Path)
		}
	}
	slices.SortFunc(modules, func(a, b string) int { return len(b) - len(a) })
	return modules
})

// stackFramePackage extracts the Go package import path from a runtime frame's function name.
func stackFramePackage(function string) string {
	// Receivers and generic arguments can contain dots and slashes of their own.
	if index := strings.IndexAny(function, "(["); index >= 0 {
		function = function[:index]
	}
	lastSlash := strings.LastIndexByte(function, '/')
	if dot := strings.IndexByte(function[lastSlash+1:], '.'); dot >= 0 {
		name := function[:lastSlash+1+dot]
		if decoded, err := url.PathUnescape(name); err == nil {
			return decoded
		}
		return name
	}
	return ""
}

func stackFrameIdentity(frame runtime.Frame, modules []string) (module, origin string) {
	pkg := stackFramePackage(frame.Function)
	if pkg == "" {
		return "", ""
	}
	if pkg == "main" {
		if info := stackTraceBuildInfo(); info != nil && info.Main.Path != "" {
			return info.Main.Path, ""
		}
	}
	for _, candidate := range modules {
		if pkg == candidate || strings.HasPrefix(pkg, candidate+"/") {
			if candidate == pulumiSDKModule {
				return candidate, "pulumi"
			}
			return candidate, ""
		}
	}
	// Standard-library frames have GOROOT source paths, or package-relative paths under -trimpath.
	runtimeSource := filepath.ToSlash(stackTraceRuntimeSource())
	file := filepath.ToSlash(frame.File)
	standardLibrary := filepath.IsAbs(runtimeSource) &&
		strings.HasPrefix(file, runtimeSource+"/")
	first, _, _ := strings.Cut(pkg, "/")
	trimmedStandardLibrary := pkg != "main" && !strings.Contains(first, ".") && strings.HasPrefix(file, pkg+"/")
	if standardLibrary || trimmedStandardLibrary {
		return pkg, "runtime"
	}
	// Test binaries and stripped build information may not identify the enclosing module.
	return pkg, ""
}

// getStackTrace captures its caller's stack, omitting skip additional caller frames.
// runtime.Callers and getStackTrace itself are always omitted.
func (ctx *Context) getStackTrace(skip int) *pulumirpc.StackTrace {
	pcs := make([]uintptr, 64)
	var count int
	for {
		count = runtime.Callers(skip+2, pcs)
		if count < len(pcs) {
			break
		}
		pcs = make([]uintptr, len(pcs)*2)
	}
	trace := &pulumirpc.StackTrace{}
	for _, pc := range pcs[:count] {
		frames, ok := stackTraceFrames.Load(pc)
		if !ok {
			frames = ctx.getStackFrames(pc)
			if runtime.FuncForPC(pc) != nil {
				frames, _ = stackTraceFrames.LoadOrStore(pc, frames)
			}
		}
		for _, frame := range frames {
			trace.Frames = append(trace.Frames, proto.CloneOf(frame))
		}
	}
	return trace
}

// stackTraceFrames holds the frames of each Go program counter that getStackTrace has captured. They depend on the
// program counter alone, so getStackTrace converts them on the first capture. Each trace gets its own copies, because
// mocks hand the request that holds the trace to user code. A program counter in C code is not kept: a cgo symbolizer
// may report other frames for it later.
var stackTraceFrames gsync.Map[uintptr, []*pulumirpc.StackFrame]

// getStackFrames converts the frames of one program counter from runtime.Callers. A Go program counter has one frame;
// one in C code has the frames that a cgo symbolizer reports, or none without a symbolizer.
func (ctx *Context) getStackFrames(pc uintptr) []*pulumirpc.StackFrame {
	var result []*pulumirpc.StackFrame
	frames := runtime.CallersFrames([]uintptr{pc})
	for {
		frame, more := frames.Next()
		if frame.PC == 0 {
			break
		}
		module, origin := stackFrameIdentity(frame, stackTraceModules())
		result = append(result, &pulumirpc.StackFrame{
			Pc: ctx.getSourcePositionForFrame(frame), Module: module, Origin: origin,
		})
		if !more {
			break
		}
	}
	return result
}
