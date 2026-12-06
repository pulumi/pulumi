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

// Reset attempts to reset the values located by the [Glob] inside new to the values from
// the same locations in old. Reset behaves like [Path.Set] in that it will not create
// intermediate locations; it also won't create or delete array locations (because that
// would change the size of the array).
//
// Reset returns the modified map and true if the path could be applied cleanly. It
// returns false if the path encountered a shape mismatch (e.g. one side an array, the
// other not, or an array index present in one but not the other). On failure, the
// returned [Map] may still reflect partial resets.
func (g Glob) Reset(old, new Map) (Map, bool) {
	segs := make([]GlobSegment, 0, g.len())
	for s := range g.segments {
		segs = append(segs, s)
	}
	v, ok := resetValue(segs, New(old), New(new), false, false)
	return v.AsMap(), ok
}

func withSecret(v Value, secret bool) Value {
	if secret {
		return v.WithSecret(true)
	}
	return v
}

// resetValue applies a reset along segs. It returns the (possibly rewritten) new
// value. The input values must have their secret flavor stripped by the caller and
// communicated via oldSecret / newSecret.
func resetValue(segs []GlobSegment, old, new Value, oldSecret, newSecret bool) (Value, bool) {
	if len(segs) == 0 {
		return new, false
	}

	// Unwrap any secret flavor and lift it into the context flags.
	if old.IsSecret() {
		oldSecret = true
		old = old.WithSecret(false)
	}
	if new.IsSecret() {
		newSecret = true
		new = new.WithSecret(false)
	}

	seg := segs[0]
	rest := segs[1:]
	leaf := len(rest) == 0

	switch seg := seg.(type) {
	case IndexSegment:
		idx := seg.Index()
		if leaf {
			if !old.IsArray() && !new.IsArray() {
				return withSecret(new, newSecret), true
			}
			if !old.IsArray() || !new.IsArray() {
				return withSecret(new, newSecret), false
			}
			oa := old.AsArray().AsSlice()
			na := new.AsArray().AsSlice()
			if idx >= len(oa) && idx >= len(na) {
				return withSecret(new, newSecret), true
			}
			if idx >= len(oa) || idx >= len(na) {
				return withSecret(new, newSecret), false
			}
			v := oa[idx]
			if oldSecret && !newSecret {
				v = v.WithSecret(true)
			}
			na[idx] = v
			return withSecret(New(na), newSecret), true
		}

		if !old.IsArray() || !new.IsArray() {
			return withSecret(new, newSecret), !old.IsArray() && !new.IsArray()
		}
		oa := old.AsArray().AsSlice()
		na := new.AsArray().AsSlice()
		if idx >= len(oa) || idx >= len(na) {
			return withSecret(new, newSecret), false
		}
		child, ok := resetValue(rest, oa[idx], na[idx], oldSecret, newSecret)
		na[idx] = child
		return withSecret(New(na), newSecret), ok

	case KeySegment:
		key := seg.Key()
		if leaf {
			var oldHas bool
			var v Value
			if old.IsMap() {
				v, oldHas = old.AsMap().GetOk(key)
			}
			if oldHas {
				if !new.IsMap() {
					return withSecret(new, newSecret), false
				}
				if oldSecret && !newSecret {
					v = v.WithSecret(true)
				}
				return withSecret(New(new.AsMap().Set(key, v)), newSecret), true
			}
			// Key missing in old: delete from new.
			if !new.IsMap() {
				return withSecret(new, newSecret), true
			}
			return withSecret(New(new.AsMap().Delete(key)), newSecret), true
		}

		if !old.IsMap() || !new.IsMap() {
			return withSecret(new, newSecret), !old.IsMap() && !new.IsMap()
		}
		om := old.AsMap()
		nm := new.AsMap()
		ov, oldHas := om.GetOk(key)
		nv, newHas := nm.GetOk(key)
		if oldHas && !newHas {
			return withSecret(new, newSecret), false
		}
		if !oldHas && !newHas {
			return withSecret(new, newSecret), true
		}
		child, ok := resetValue(rest, ov, nv, oldSecret, newSecret)
		return withSecret(New(nm.Set(key, child)), newSecret), ok

	case splat:
		if leaf {
			switch {
			case new.IsMap():
				if !old.IsMap() {
					return withSecret(new, newSecret), true
				}
				om := old.AsMap()
				result := new.AsMap()
				for k, v := range om.All() {
					if oldSecret && !newSecret {
						v = v.WithSecret(true)
					}
					result = result.Set(k, v)
				}
				// Delete any keys in new not present in old.
				for k := range result.All() {
					if _, has := om.GetOk(k); !has {
						result = result.Delete(k)
					}
				}
				return withSecret(New(result), newSecret), true
			case new.IsArray():
				if !old.IsArray() {
					return withSecret(new, newSecret), true
				}
				oa := old.AsArray().AsSlice()
				na := new.AsArray().AsSlice()
				for i := range oa {
					if i >= len(na) {
						break
					}
					v := oa[i]
					if oldSecret && !newSecret {
						v = v.WithSecret(true)
					}
					na[i] = v
				}
				if len(oa) != len(na) {
					return withSecret(New(na), newSecret), false
				}
				return withSecret(New(na), newSecret), true
			}
			return withSecret(new, newSecret), false
		}

		switch {
		case old.IsMap() && new.IsMap():
			om := old.AsMap()
			nm := new.AsMap()
			result := nm
			for k, ov := range om.All() {
				nv, newHas := nm.GetOk(k)
				if !newHas {
					return withSecret(new, newSecret), false
				}
				child, ok := resetValue(rest, ov, nv, oldSecret, newSecret)
				if !ok {
					return withSecret(New(result.Set(k, child)), newSecret), false
				}
				result = result.Set(k, child)
			}
			return withSecret(New(result), newSecret), true
		case old.IsArray() && new.IsArray():
			oa := old.AsArray().AsSlice()
			na := new.AsArray().AsSlice()
			allOK := true
			for i := range oa {
				if i >= len(na) {
					break
				}
				child, ok := resetValue(rest, oa[i], na[i], oldSecret, newSecret)
				na[i] = child
				if !ok {
					allOK = false
				}
			}
			if len(oa) != len(na) {
				return withSecret(New(na), newSecret), false
			}
			return withSecret(New(na), newSecret), allOK
		}
		return withSecret(new, newSecret), false

	default:
		return withSecret(new, newSecret), false
	}
}
