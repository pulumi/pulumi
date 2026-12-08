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

func consumeMap(map[string]p.Value) {}

func mapRepro(value p.Value) map[string]p.Value {
	elements := value.AsMap().AsMap() // want "AsMap makes an unnecessary copy"
	result := make(map[string]p.Value, len(elements))
	for k, v := range elements {
		result[k] = v
	}
	return result
}

func mapDirect(m p.Map) {
	for range m.AsMap() { // want "AsMap makes an unnecessary copy"
	}
	_ = len(m.AsMap())       // want "AsMap makes an unnecessary copy"
	var elements = m.AsMap() // want "AsMap makes an unnecessary copy"
	_ = len(elements)
}

func mapNecessary(m p.Map) map[string]p.Value {
	a := m.AsMap()
	a["key"] = p.Value{}
	for range a {
	}
	b := m.AsMap()
	delete(b, "key")
	c := m.AsMap()
	clear(c)
	d := m.AsMap()
	consumeMap(d)
	e := m.AsMap()
	_ = e["key"]
	f := m.AsMap()
	_ = f == nil
	g := m.AsMap()
	g = nil
	_ = len(g)
	return m.AsMap()
}

func mapShadowedLen(m p.Map, len func(map[string]p.Value) int) {
	s := m.AsMap()
	_ = len(s)
	_ = len(m.AsMap())
}

func (other) AsMap() map[string]p.Value { return nil }

func mapUnrelated(m other) {
	for range m.AsMap() {
	}
}

type mapAlias = p.Map

func mapAliasAndPointer(m mapAlias, ptr *p.Map) {
	_ = len(m.AsMap())   // want "AsMap makes an unnecessary copy"
	_ = len(ptr.AsMap()) // want "AsMap makes an unnecessary copy"
}
