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

package property

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValueEquals(t *testing.T) {
	t.Parallel()

	computed := New(Computed)
	secretFoo := New("foo").WithSecret(true)
	mapAB := New(NewMap(map[string]Value{
		"a": New(1.0),
		"b": New("x"),
	}))
	mapAComputedB := New(NewMap(map[string]Value{
		"a": New(1.0),
		"b": computed,
	}))
	mapAOnly := New(NewMap(map[string]Value{
		"a": New(1.0),
	}))

	tests := []struct {
		name          string
		a, b          Value
		strict        bool // expected result without EqualRelaxComputed
		relaxComputed bool // expected result with EqualRelaxComputed
	}{
		{
			name:          "identical strings",
			a:             New("foo"),
			b:             New("foo"),
			strict:        true,
			relaxComputed: true,
		},
		{
			name:          "different strings",
			a:             New("foo"),
			b:             New("bar"),
			strict:        false,
			relaxComputed: false,
		},
		{
			name:          "computed vs computed",
			a:             computed,
			b:             computed,
			strict:        true,
			relaxComputed: true,
		},
		{
			name:          "computed vs concrete",
			a:             computed,
			b:             New("foo"),
			strict:        false,
			relaxComputed: true,
		},
		{
			name:          "concrete vs computed",
			a:             New(42.0),
			b:             computed,
			strict:        false,
			relaxComputed: true,
		},
		{
			name:          "secretness mismatch blocks equality even with relax",
			a:             secretFoo,
			b:             New("foo"),
			strict:        false,
			relaxComputed: false,
		},
		{
			name:          "null vs computed",
			a:             New(Null),
			b:             computed,
			strict:        false,
			relaxComputed: true,
		},
		{
			name:          "maps equal",
			a:             mapAB,
			b:             mapAB,
			strict:        true,
			relaxComputed: true,
		},
		{
			name:          "map with computed value matches map with concrete value",
			a:             mapAComputedB,
			b:             mapAB,
			strict:        false,
			relaxComputed: true,
		},
		{
			name:          "map with computed key matches map missing that key (lhs computed)",
			a:             mapAComputedB,
			b:             mapAOnly,
			strict:        false,
			relaxComputed: true,
		},
		{
			name:          "map with computed key matches map missing that key (rhs computed)",
			a:             mapAOnly,
			b:             mapAComputedB,
			strict:        false,
			relaxComputed: true,
		},
		{
			name:          "map missing a concrete key is not equal under relax",
			a:             mapAB,
			b:             mapAOnly,
			strict:        false,
			relaxComputed: false,
		},
		{
			name:          "arrays equal",
			a:             New([]Value{New(1.0), New(2.0)}),
			b:             New([]Value{New(1.0), New(2.0)}),
			strict:        true,
			relaxComputed: true,
		},
		{
			name:          "array with computed element matches concrete",
			a:             New([]Value{New(1.0), computed}),
			b:             New([]Value{New(1.0), New(2.0)}),
			strict:        false,
			relaxComputed: true,
		},
		{
			name:          "array length mismatch is not equal under relax",
			a:             New([]Value{New(1.0), New(2.0)}),
			b:             New([]Value{New(1.0)}),
			strict:        false,
			relaxComputed: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.strict, tt.a.Equals(tt.b), "strict equality")
			assert.Equal(t, tt.relaxComputed, tt.a.Equals(tt.b, EqualRelaxComputed), "relaxComputed equality")
		})
	}
}
