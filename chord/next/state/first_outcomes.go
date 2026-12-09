// SPDX-License-Identifier: MIT

package state

// Ports packages/chord/src/state/first-outcomes.ts (ERNDL-1476, design §11 "Followed members and demand", §27):
// a one-shot wait for sources' first outcomes. A holder hydrated only once members have a value or a failure asks for
// each whether it has one; the first that has none is waited for as a dependent, which flags only and follows nothing,
// so nothing computes for the wait. The first change of a waited source ends every wait and tells the owner once, after
// the batch; it asks again then.

import "slices"

// FirstOutcomes waits for the first outcome of the sources asked about that had none, and tells arrived once one changed.
type FirstOutcomes struct {
	arrived        func()
	queueMicrotask func(func())
	waits          []SourceHandle
}

var _ Dependent = (*FirstOutcomes)(nil)

// NewFirstOutcomes creates a FirstOutcomes wait that queues arrived on queueMicrotask when a waited source changes.
func NewFirstOutcomes(arrived func(), queueMicrotask func(func())) *FirstOutcomes {
	return &FirstOutcomes{arrived: arrived, queueMicrotask: queueMicrotask}
}

// Has reports whether source has a value or a failure now; without one it is waited for (the owner told once it changed).
func (f *FirstOutcomes) Has(source SourceHandle) bool {
	if source.Start().Kind != StartNone {
		return true
	}
	if !slices.Contains(f.waits, source) {
		f.waits = append(f.waits, source)
		source.DependentSet().Add(f)
	}
	return false
}

// Invalidate is a waited source changed, inside its batch: every wait ends, and the owner is told once the batch ended.
func (f *FirstOutcomes) Invalidate() {
	f.End()
	f.queueMicrotask(f.arrived)
}

// SourceRetired is a no-op.
func (*FirstOutcomes) SourceRetired(map[Dependent]struct{}) {}

// Drop stops waiting for source (its instance detached), telling nothing: its owner asked again of what replaced it
// when that was shown. The other waits go on.
func (f *FirstOutcomes) Drop(source SourceHandle) {
	idx := slices.Index(f.waits, source)
	if idx < 0 {
		return
	}
	f.waits = slices.Delete(f.waits, idx, idx+1)
	if len(f.waits) == 0 {
		f.waits = nil
	}
	source.DependentSet().Delete(f)
}

// End stops waiting for every source (nobody waits any more): nothing is told.
func (f *FirstOutcomes) End() {
	waits := f.waits
	if len(waits) == 0 {
		return
	}
	f.waits = nil
	for _, source := range waits {
		source.DependentSet().Delete(f)
	}
}
