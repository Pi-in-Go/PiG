package roamthings

// KeyedSets maintains sets indexed by key, creating a key's set on its first
// value and deleting the map entry when its last value is removed.
// Upstream: apps/p4/src/things/keyed-sets.ts (`addTo`, `removeFrom`).

// AddTo adds value to the set of key in sets, creating the set on first value.
func AddTo[K comparable, T comparable](sets map[K]map[T]struct{}, key K, value T) {
	set, ok := sets[key]
	if !ok {
		set = make(map[T]struct{})
		sets[key] = set
	}
	set[value] = struct{}{}
}

// RemoveFrom removes value from the set of key in sets, deleting key's entry
// when its set becomes empty.
func RemoveFrom[K comparable, T comparable](sets map[K]map[T]struct{}, key K, value T) {
	set, ok := sets[key]
	if !ok {
		return
	}
	if _, exists := set[value]; exists {
		delete(set, value)
		if len(set) == 0 {
			delete(sets, key)
		}
	}
}
