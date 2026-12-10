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

package property_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/urn"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
)

func mustGlob(t *testing.T, s string) property.Glob {
	var g property.Glob
	require.NoError(t, g.UnmarshalText([]byte(s)))
	return g
}

func TestGlobReset(t *testing.T) {
	t.Parallel()

	n := func(v float64) property.Value { return property.New(v) }
	m := func(kv ...any) property.Map {
		r := make(map[string]property.Value)
		for i := 0; i < len(kv); i += 2 {
			r[kv[i].(string)] = kv[i+1].(property.Value)
		}
		return property.NewMap(r)
	}
	a := func(vs ...property.Value) property.Value { return property.New(vs) }

	cases := []struct {
		name   string
		path   string
		old    property.Map
		new    property.Map
		want   property.Map
		wantOK bool
	}{
		{
			"missing key at root",
			"missing",
			m("root", n(1)),
			m("root", n(2)),
			m("root", n(2)),
			true,
		},
		{
			"missing key, new scalar at parent",
			"root.missing",
			m("root", n(1)),
			m("root", n(2)),
			m("root", n(2)),
			true,
		},
		{
			"key removed: old missing, new has it -> deleted",
			"root.nested",
			m("root", n(1)),
			m("root", property.New(m("nested", n(2)))),
			m("root", property.New(property.Map{})),
			true,
		},
		{
			"shape mismatch: old map, new scalar",
			"root.nested",
			m("root", property.New(m("nested", n(1)))),
			m("root", n(2)),
			m("root", n(2)),
			false,
		},
		{
			"reset leaf scalar",
			"root.a",
			m("root", property.New(m("a", n(1)))),
			m("root", property.New(m("a", n(2)))),
			m("root", property.New(m("a", n(1)))),
			true,
		},
		{
			"reset array element",
			"arr[1]",
			m("arr", a(n(1), n(2), n(3))),
			m("arr", a(n(10), n(20), n(30))),
			m("arr", a(n(10), n(2), n(30))),
			true,
		},
		{
			"array length mismatch",
			"arr[1]",
			m("arr", a(n(1))),
			m("arr", a(n(10), n(20))),
			m("arr", a(n(10), n(20))),
			false,
		},
		{
			"splat leaf maps copies keys and deletes extras",
			"root.*",
			m("root", property.New(m("a", n(1), "b", n(2)))),
			m("root", property.New(m("a", n(10), "c", n(99)))),
			m("root", property.New(m("a", n(1), "b", n(2)))),
			true,
		},
		{
			"splat leaf arrays same length",
			"arr[*]",
			m("arr", a(n(1), n(2))),
			m("arr", a(n(10), n(20))),
			m("arr", a(n(1), n(2))),
			true,
		},
	}

	// Attach a dummy dependency to each top-level value in `new` and check that
	// Reset preserves it on the corresponding key in the result.
	deps := []urn.URN{"urn:pulumi:stack::proj::pkg:mod:Res::dep"}
	withDeps := func(mp property.Map) property.Map {
		out := map[string]property.Value{}
		for k, v := range mp.All() {
			out[k] = v.WithDependencies(deps)
		}
		return property.NewMap(out)
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := mustGlob(t, tt.path)
			newWithDeps := withDeps(tt.new)
			wantWithDeps := withDeps(tt.want)
			got, ok := g.Reset(tt.old, newWithDeps)
			assert.Equal(t, tt.wantOK, ok)
			assert.True(t, got.Equals(wantWithDeps), "got %v want %v", got, wantWithDeps)
			for k := range newWithDeps.All() {
				v, has := got.GetOk(k)
				require.True(t, has, "key %q missing in result", k)
				assert.Equal(t, deps, v.Dependencies(), "dependencies lost on key %q", k)
			}
		})
	}
}

func TestGlobResetSecretLifting(t *testing.T) {
	t.Parallel()

	g := mustGlob(t, "root.a")
	// Old has secret value, new is not secret: lift secret into reset value.
	old := property.NewMap(map[string]property.Value{
		"root": property.New(map[string]property.Value{
			"a": property.New(1.0).WithSecret(true),
		}),
	})
	new := property.NewMap(map[string]property.Value{
		"root": property.New(map[string]property.Value{
			"a": property.New(2.0),
		}),
	})
	got, ok := g.Reset(old, new)
	assert.True(t, ok)
	v, has := got.Get("root").AsMap().GetOk("a")
	require.True(t, has)
	assert.True(t, v.IsSecret())
	assert.Equal(t, 1.0, v.AsNumber())
}

func TestGlobResetDependencyLifting(t *testing.T) {
	t.Parallel()

	g := mustGlob(t, "root.a")
	deps := []urn.URN{"urn:pulumi:stack::proj::pkg:mod:Res::dep"}
	// Old has dependency, new does not: lift dependency into reset value.
	old := property.NewMap(map[string]property.Value{
		"root": property.New(map[string]property.Value{
			"a": property.New(1.0).WithDependencies(deps),
		}),
	})
	new := property.NewMap(map[string]property.Value{
		"root": property.New(map[string]property.Value{
			"a": property.New(2.0),
		}),
	})
	got, ok := g.Reset(old, new)
	assert.True(t, ok)
	v, has := got.Get("root").AsMap().GetOk("a")
	require.True(t, has)
	assert.Equal(t, deps, v.Dependencies())
	assert.Equal(t, 1.0, v.AsNumber())
}
