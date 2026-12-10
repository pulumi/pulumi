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

import "iter"

// peekable wraps a function that returns the next GlobSegment and allows peeking at the next segment without consuming
// it.
type peekable struct {
	next func() (GlobSegment, bool)
	peek GlobSegment
	has  bool
}

func (p *peekable) Next() (GlobSegment, bool) {
	if p.has {
		seg := p.peek
		p.peek = nil
		p.has = false
		return seg, true
	}
	return p.next()
}

func (p *peekable) Peek() (GlobSegment, bool) {
	if p.has {
		return p.peek, true
	}
	seg, ok := p.next()
	if !ok {
		return nil, false
	}
	p.peek = seg
	p.has = true
	return seg, true
}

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
	next, stop := iter.Pull(g.segments)
	defer stop()
	v, ok := resetValue(&peekable{next: next}, New(old), New(new), false, false)
	return v.AsMap(), ok
}

// resetValue applies a reset along segs. It returns the (possibly rewritten) new
// value. The input values must have their secret flavor stripped by the caller and
// communicated via oldSecret / newSecret.
func resetValue(segments *peekable, old, new Value, oldSecret, newSecret bool) (Value, bool) {
	seg, ok := segments.Next()
	if !ok {
		return new, false
	}

	_, ok = segments.Peek()
	leaf := !ok

	// Unwrap any secret flavor and lift it into the context flags.
	oldSecret = oldSecret || old.IsSecret()
	newSecret = newSecret || new.IsSecret()

	switch seg := seg.(type) {
	case IndexSegment:
		idx := seg.Index()
		if leaf {
			if !old.IsArray() && !new.IsArray() {
				return new.WithSecret(newSecret), true
			}
			if !old.IsArray() || !new.IsArray() {
				return new.WithSecret(newSecret), false
			}
			oa := old.AsArray().AsSlice()
			na := new.AsArray().AsSlice()
			if idx >= len(oa) && idx >= len(na) {
				return new.WithSecret(newSecret), true
			}
			if idx >= len(oa) || idx >= len(na) {
				return new.WithSecret(newSecret), false
			}
			v := oa[idx]
			if oldSecret && !newSecret {
				v = v.WithSecret(true)
			}
			na[idx] = v
			return WithGoValue(new, na).WithSecret(newSecret), true
		}

		if !old.IsArray() || !new.IsArray() {
			return new.WithSecret(newSecret), !old.IsArray() && !new.IsArray()
		}
		oa := old.AsArray().AsSlice()
		na := new.AsArray().AsSlice()
		if idx >= len(oa) || idx >= len(na) {
			return new.WithSecret(newSecret), false
		}
		child, ok := resetValue(segments, oa[idx], na[idx], oldSecret, newSecret)
		na[idx] = child
		return WithGoValue(new, na).WithSecret(newSecret), ok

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
					return new.WithSecret(newSecret), false
				}
				if oldSecret && !newSecret {
					v = v.WithSecret(true)
				}
				return WithGoValue(new, new.AsMap().Set(key, v)).WithSecret(newSecret), true
			}
			// Key missing in old: delete from new.
			if !new.IsMap() {
				return new.WithSecret(newSecret), true
			}
			return WithGoValue(new, new.AsMap().Delete(key)).WithSecret(newSecret), true
		}

		if !old.IsMap() || !new.IsMap() {
			return new.WithSecret(newSecret), !old.IsMap() && !new.IsMap()
		}
		om := old.AsMap()
		nm := new.AsMap()
		ov, oldHas := om.GetOk(key)
		nv, newHas := nm.GetOk(key)
		if oldHas && !newHas {
			return new.WithSecret(newSecret), false
		}
		if !oldHas && !newHas {
			return new.WithSecret(newSecret), true
		}
		child, ok := resetValue(segments, ov, nv, oldSecret, newSecret)
		return WithGoValue(new, nm.Set(key, child)).WithSecret(newSecret), ok

	case splat:
		if leaf {
			switch {
			case new.IsMap():
				if !old.IsMap() {
					return new.WithSecret(newSecret), true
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
				return WithGoValue(new, result).WithSecret(newSecret), true
			case new.IsArray():
				if !old.IsArray() {
					return new.WithSecret(newSecret), true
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
					return WithGoValue(new, na).WithSecret(newSecret), false
				}
				return WithGoValue(new, na).WithSecret(newSecret), true
			}
			return new.WithSecret(newSecret), false
		}

		switch {
		case old.IsMap() && new.IsMap():
			om := old.AsMap()
			nm := new.AsMap()
			result := nm
			for k, ov := range om.All() {
				nv, newHas := nm.GetOk(k)
				if !newHas {
					return new.WithSecret(newSecret), false
				}
				child, ok := resetValue(segments, ov, nv, oldSecret, newSecret)
				if !ok {
					return WithGoValue(new, result.Set(k, child)).WithSecret(newSecret), false
				}
				result = result.Set(k, child)
			}
			return WithGoValue(new, result).WithSecret(newSecret), true
		case old.IsArray() && new.IsArray():
			oa := old.AsArray().AsSlice()
			na := new.AsArray().AsSlice()
			allOK := true
			for i := range oa {
				if i >= len(na) {
					break
				}
				child, ok := resetValue(segments, oa[i], na[i], oldSecret, newSecret)
				na[i] = child
				if !ok {
					allOK = false
				}
			}
			if len(oa) != len(na) {
				return WithGoValue(new, na).WithSecret(newSecret), false
			}
			return WithGoValue(new, na).WithSecret(newSecret), allOK
		}
		return new.WithSecret(newSecret), false

	default:
		return new.WithSecret(newSecret), false
	}
}
