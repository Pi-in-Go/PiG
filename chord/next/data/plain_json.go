package data

import "github.com/Pi-in-Go/PiG/chord/delta"

// How deep the comparison recurses before it goes on through a list of pending pairs: unoptimized frames overflowed
// V8's stack on equal values nested 5,000 deep (admission.test.ts), and plain values read from plugin code are rarely
// more than a few levels deep, so only deeper ones pay for the list.
const recursionDepth = 256

type samePair struct {
	kept  any
	value any
}

// SameJson reports whether value is the plain JSON kept is (a value read before), as their canonical JSON texts were
// the same: object keys in any order, -0 as 0. skip names a key of the outer objects left out of both (empty to skip
// none). Allocates nothing for values up to recursionDepth deep, any depth without overflowing the stack. Counts
// nothing: its caller counts the walk.
func SameJson(kept, value any, skip string) bool {
	return sameNode(kept, value, skip, recursionDepth, nil)
}

// sameNode reports whether kept and value are equal at this node. Their items and fields are compared at once while
// room lasts; with pending they are pushed to it in pairs, for the loop of samePending to compare.
func sameNode(kept, value any, skip string, room int, pending *[]samePair) bool {
	if kept == nil && value == nil {
		return true
	}
	if kept == nil || value == nil {
		return false
	}
	switch l := kept.(type) {
	case bool:
		r, ok := value.(bool)
		return ok && l == r
	case string:
		r, ok := value.(string)
		return ok && l == r
	case float64:
		r, ok := value.(float64)
		return ok && l == r
	case []any:
		r, ok := value.([]any)
		if !ok || len(l) != len(r) {
			return false
		}
		if room == 0 && pending == nil {
			return samePending(kept, value)
		}
		for i := range l {
			if !sameChild(l[i], r[i], room, pending) {
				return false
			}
		}
		return true
	case *delta.JsonObject:
		r, ok := value.(*delta.JsonObject)
		if !ok {
			return false
		}
		if l == r {
			return true
		}
		if room == 0 && pending == nil {
			return samePending(kept, value)
		}
		keys := 0
		for k, rv := range r.All() {
			if skip != "" && k == skip {
				continue
			}
			lv, exists := l.Get(k)
			if !exists || !sameChild(lv, rv, room, pending) {
				return false
			}
			keys++
		}
		for k := range l.All() {
			if skip != "" && k == skip {
				continue
			}
			keys--
		}
		return keys == 0
	default:
		return false
	}
}

// sameChild compares an item or field pair one level down at once, or pushes it to pending for later; false when it differs.
func sameChild(kept, value any, room int, pending *[]samePair) bool {
	if pending == nil {
		return sameNode(kept, value, "", room-1, nil)
	}
	*pending = append(*pending, samePair{kept: kept, value: value})
	return true
}

// samePending compares the objects or lists kept and value, nested any depth, in a loop over a list of pending pairs.
func samePending(kept, value any) bool {
	pending := []samePair{{kept: kept, value: value}}
	for len(pending) > 0 {
		last := len(pending) - 1
		pair := pending[last]
		pending = pending[:last]
		if !sameNode(pair.kept, pair.value, "", 0, &pending) {
			return false
		}
	}
	return true
}
