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
	"iter"

	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
)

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
	v, ok := resetValue(&peekable{next: next}, New(old), New(new))
	return v.AsMap(), ok
}

// resetValue applies a reset along segs. It returns the (possibly rewritten) new
// value. The input values must have their secret flavor stripped by the caller and
// communicated via oldSecret / newSecret.
func resetValue(segments *peekable, old, new Value) (Value, bool) {
	seg, ok := segments.Next()
	if !ok {
		return new, false
	}

	_, ok = segments.Peek()
	leaf := !ok

	// If this is the last component we want to do the reset, else we want to search for the next component.
	switch seg := seg.(type) {
	case IndexSegment:
		idx := seg.Index()

		// An index < 0 is always a path error, even for empty arrays or objects
		if idx < 0 {
			return new, false
		}

		// This is a leaf path element, so we want to reset the value at this index in new to the value at this index
		// from old
		if leaf {
			if !old.IsArray() && !new.IsArray() {
				// Neither old nor new are arrays, so we can't reset this index
				return new, true
			} else if !old.IsArray() || !new.IsArray() {
				// One of old or new is an array but the other isn't, so this is a path error
				return new, false
			}

			oa := old.AsArray()
			na := new.AsArray()

			// If neither array contains this index then this is a _same_ and so ok, e.g. given old:[1, 2] and new:[1]
			// and a path of [3] we can return true because new at [3] is the same as old at [3], it doesn't exist.
			if idx >= oa.Len() && idx >= na.Len() {
				return new, true
			}
			// If one array has this index but the other doesn't this is a path failure because we can't remove a
			// location from an array.
			if idx >= oa.Len() || idx >= na.Len() {
				return new, false
			}

			// Otherwise both arrays contain this index and we can reset the value of it in new to what is in old.
			na = na.Set(idx, oa.Get(idx))
			return WithGoValue(new, na), true
		}

		if !old.IsArray() || !new.IsArray() {
			// At least one of old or new is not an array, so we can't keep searching along this path but we only return
			// an error if both are not arrays.
			return new, !old.IsArray() && !new.IsArray()
		}

		oa := old.AsArray()
		na := new.AsArray()

		// If this index is out of bounds in either array then this is a path failure because we can't continue the
		// search of this path down each Value.
		if idx >= oa.Len() || idx >= na.Len() {
			return new, false
		}

		child, ok := resetValue(segments, oa.Get(idx), na.Get(idx))
		na = na.Set(idx, child)
		return WithGoValue(new, na), ok

	case KeySegment:
		key := seg.Key()

		// This is the leaf path entry, so we want to reset this property in new to it's value in old.
		if leaf {
			// Firstly if old doesn't have this key (either because it isn't a map or because it doesn't have the
			// property) then we want to delete this from new.
			var v Value
			var has bool
			if old.IsMap() {
				v, has = old.AsMap().GetOk(key)
			}

			if has {
				// If this path exists in old but new isn't a map than return a path error
				if !new.IsMap() {
					return new, false
				}
				// Else simply overwrite the value in new with the value from old.
				nm := new.AsMap()
				nm = nm.Set(key, v)
				return WithGoValue(new, nm), true
			}
			// If the path doesn't exist in old then we want to delete it from new, but if new isn't
			// an object then we can just do nothing we don't consider this a path error. e.g. given
			// old:{} and new:1 and a path of "a" we can return true because ["a"] in both is the
			// same (it doesn't exist).
			if new.IsMap() {
				nm := new.AsMap()
				nm = nm.Delete(key)
				return WithGoValue(new, nm), true
			}
			return new, true
		}

		if !old.IsMap() || !new.IsMap() {
			// At least one of old or new is not a map, so we can't keep searching along this path but
			// we only return an error if both are not maps.
			return new, !old.IsMap() && !new.IsMap()
		}

		om := old.AsMap()
		nm := new.AsMap()

		ov, hasOld := om.GetOk(key)
		nv, hasNew := nm.GetOk(key)

		if hasOld && !hasNew {
			// Old has this key but new doesn't, but we still searching for the leaf item to set so this
			// is a path error.
			return new, false
		}
		if !hasOld && !hasNew {
			// Neither value contain this path, so we're done.
			return new, true
		}

		child, ok := resetValue(segments, ov, nv)
		nm = nm.Set(key, child)
		return WithGoValue(new, nm), ok

	case splat:
		if leaf {
			if new.IsMap() {
				if old.IsMap() {
					om := old.AsMap()
					nm := new.AsMap()

					for k, v := range om.All() {
						nm = nm.Set(k, v)
					}
					for k := range nm.All() {
						if _, has := om.GetOk(k); !has {
							nm = nm.Delete(k)
						}
					}
					new = WithGoValue(new, nm)
				}
				return new, true
			} else if new.IsArray() {
				if old.IsArray() {
					oa := old.AsArray()
					na := new.AsArray()
					for i, v := range oa.All() {
						if i >= na.Len() {
							break
						}
						na = na.Set(i, v)
					}
					new = WithGoValue(new, na)

					// If arrays are of different length then this is a path failure because we can't
					// synchronise the two values.
					if oa.Len() != na.Len() {
						return new, false
					}
				}
				return new, true
			}
			return new, false
		}

		if old.IsMap() && new.IsMap() {
			om := old.AsMap()
			nm := new.AsMap()

			for k := range om.Keys() {
				var hasOld, hasNew bool
				oldValue, hasOld := om.GetOk(k)
				newValue, hasNew := nm.GetOk(k)
				if !hasOld || !hasNew {
					return new, false
				}

				child, ok := resetValue(segments, oldValue, newValue)
				nm = nm.Set(k, child)
				new = WithGoValue(new, nm)
				if !ok {
					return new, false
				}
			}
			return new, true
		} else if old.IsArray() && new.IsArray() {
			oa := old.AsArray()
			na := new.AsArray()
			for i := 0; i < oa.Len(); i++ {
				if i >= na.Len() {
					break
				}
				var ok bool
				child, ok := resetValue(segments, oa.Get(i), na.Get(i))
				na = na.Set(i, child)
				new = WithGoValue(new, na)
				if !ok {
					return new, false
				}
			}
			// If arrays are of different length then this is a path failure because we can't
			// continue the search of this path down each PropertyValue.
			if oa.Len() != na.Len() {
				return new, false
			}

			return new, true
		}
		return new, false

	default:
		contract.Failf("Invalid property path component type: %T", seg)
		return new, false
	}
}
