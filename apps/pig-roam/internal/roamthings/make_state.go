package roamthings

import "reflect"

// Make form state reporting (`useMakeState`): reports the form's state to its frame
// only when one of its dependencies changed.
// Upstream: apps/p4/src/things/make-state.ts.

// MakeState represents whether a make form is ready with an input value or incomplete/invalid.
type MakeState[Input any] struct {
	Ready   bool
	Input   Input
	Message string // optional explanation when not ready
}

// MakeStateTracker mirrors useMakeState: invokes onState only on the first Update or
// when any element of deps differs from the previous call.
type MakeStateTracker[Input any] struct {
	onState func(MakeState[Input])
	hasDeps bool
	last    []any
}

// NewMakeStateTracker creates a MakeStateTracker calling onState on dependency changes.
func NewMakeStateTracker[Input any](onState func(MakeState[Input])) *MakeStateTracker[Input] {
	return &MakeStateTracker[Input]{onState: onState}
}

// Update checks deps against the last recorded deps and calls onState(stateFn()) if changed.
// Returns true if onState was called.
func (t *MakeStateTracker[Input]) Update(stateFn func() MakeState[Input], deps ...any) bool {
	if t.hasDeps && sameDeps(t.last, deps) {
		return false
	}
	t.hasDeps = true
	t.last = append([]any(nil), deps...)
	if t.onState != nil {
		t.onState(stateFn())
	}
	return true
}

func sameDeps(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !reflect.DeepEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}
