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

package a

import p "github.com/pulumi/pulumi/sdk/v3/go/property"

func consume([]p.Value) {}

func repro(value p.Value) []p.Value {
	elements := value.AsArray().AsSlice() // want "AsSlice makes an unnecessary copy"
	result := make([]p.Value, len(elements))
	for i, v := range elements {
		result[i] = v
	}
	return result
}

func direct(a p.Array) {
	for range a.AsSlice() { // want "AsSlice makes an unnecessary copy"
	}
	_ = len(a.AsSlice())            // want "AsSlice makes an unnecessary copy"
	for _, v := range a.AsSlice() { // want "AsSlice makes an unnecessary copy"
		_ = v
	}
	var elements = a.AsSlice() // want "AsSlice makes an unnecessary copy"
	_ = len((elements))
	for range elements {
	}
}

func necessary(a p.Array) []p.Value {
	s := a.AsSlice()
	s[0] = p.Value{}
	for range s {
	}
	t := a.AsSlice()
	consume(t)
	u := a.AsSlice()
	u = nil
	_ = len(u)
	v := a.AsSlice()
	_ = v[0]
	w := a.AsSlice()
	w = append(w, p.Value{})
	x := a.AsSlice()
	_ = x == nil
	y := a.AsSlice()
	_ = &y
	return a.AsSlice()
}

func shadowedLen(a p.Array, len func([]p.Value) int) {
	s := a.AsSlice()
	_ = len(s)
	_ = len(a.AsSlice())
}

type other struct{}

func (other) AsSlice() []p.Value { return nil }

func unrelated(a other) {
	for range a.AsSlice() {
	}
}

var global = p.Array{}.AsSlice()

func globals(a p.Array) {
	global = a.AsSlice()
	_ = len(global)
}

func shadowed(a p.Array) {
	s := a.AsSlice() // want "AsSlice makes an unnecessary copy"
	for range s {
		s := a.AsSlice()
		consume(s)
	}
}

func methodExpression(a p.Array) {
	consume(p.Array.AsSlice(a))
}

type alias = p.Array

func aliasAndPointer(a alias, b *p.Array) {
	_ = len(a.AsSlice()) // want "AsSlice makes an unnecessary copy"
	_ = len(b.AsSlice()) // want "AsSlice makes an unnecessary copy"
}

func closure(a p.Array) func() int {
	s := a.AsSlice() // want "AsSlice makes an unnecessary copy"
	return func() int { return len(s) }
}
