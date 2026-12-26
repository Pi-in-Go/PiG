// Package reach provides a zero-overhead branch reachability tracker for pure
// deterministic kernels.
//
// In production builds where no tracker is active, Hit and Sometimes perform a
// single nil-pointer check with zero allocations. During tests and verification
// runs, callers activate a Tracker via Enable() or SetActive(...) to assert that
// every declared security guard and refusal branch was actually executed.
package reach

import (
	"maps"
	"slices"
)

// CheckpointKind distinguishes always-expected checkpoints from conditional
// guard/refusal checkpoints.
type CheckpointKind string

const (
	KindHit       CheckpointKind = "hit"
	KindSometimes CheckpointKind = "sometimes"
)

// Tracker records hit counts for named kernel checkpoints.
type Tracker struct {
	counts map[string]int
	kinds  map[string]CheckpointKind
}

// NewTracker creates an empty reachability tracker.
func NewTracker() *Tracker {
	return &Tracker{
		counts: make(map[string]int),
		kinds:  make(map[string]CheckpointKind),
	}
}

// Hit records execution of a standard checkpoint.
func (t *Tracker) Hit(id string) {
	if t == nil {
		return
	}
	t.counts[id]++
	if _, ok := t.kinds[id]; !ok {
		t.kinds[id] = KindHit
	}
}

// Sometimes records execution of a conditional guard or error-path checkpoint.
func (t *Tracker) Sometimes(id string) {
	if t == nil {
		return
	}
	t.counts[id]++
	t.kinds[id] = KindSometimes
}

// Count returns the number of times id was reached.
func (t *Tracker) Count(id string) int {
	if t == nil {
		return 0
	}
	return t.counts[id]
}

// Kind returns the recorded CheckpointKind for id.
func (t *Tracker) Kind(id string) (CheckpointKind, bool) {
	if t == nil {
		return "", false
	}
	k, ok := t.kinds[id]
	return k, ok
}

// Snapshot returns a detached copy of all recorded checkpoint counts.
func (t *Tracker) Snapshot() map[string]int {
	if t == nil {
		return nil
	}
	return maps.Clone(t.counts)
}

// Missing returns the sorted subset of declared checkpoint IDs with zero hits.
func (t *Tracker) Missing(declared []string) []string {
	var missing []string
	for _, id := range declared {
		if t.Count(id) == 0 {
			missing = append(missing, id)
		}
	}
	slices.Sort(missing)
	return missing
}

// Reset clears all recorded counts and kinds.
func (t *Tracker) Reset() {
	if t == nil {
		return
	}
	clear(t.counts)
	clear(t.kinds)
}

var active *Tracker

// Enable installs and returns a fresh active package-level Tracker.
func Enable() *Tracker {
	t := NewTracker()
	active = t
	return t
}

// SetActive sets the active package-level Tracker (nil disables tracking).
func SetActive(t *Tracker) {
	active = t
}

// Disable disables package-level reachability tracking.
func Disable() {
	active = nil
}

// Active returns the currently active package-level Tracker, or nil.
func Active() *Tracker {
	return active
}

// Hit records a standard checkpoint on the active tracker, if enabled.
func Hit(id string) {
	if active != nil {
		active.Hit(id)
	}
}

// Sometimes records a conditional checkpoint on the active tracker, if enabled.
func Sometimes(id string) {
	if active != nil {
		active.Sometimes(id)
	}
}
