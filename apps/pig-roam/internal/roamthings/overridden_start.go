package roamthings

// What a make form starts from when overriding a thing (`useOverriddenStart`).
// Locks the first value read even if the thing later becomes unreadable, and falls back
// to the kind's own default `first` value if denied from the start (never staying blank).
// Upstream: apps/p4/src/things/overridden-start.ts.

// OverriddenSource describes how the underlying hold of the overridden thing stands now.
type OverriddenSource string

const (
	OverriddenSourceLoading OverriddenSource = "loading"
	OverriddenSourceReady   OverriddenSource = "ready"
	OverriddenSourceDenied  OverriddenSource = "denied"
)

// OverriddenStart is the resolved starting state for an overriding make form.
type OverriddenStart[T any] struct {
	Start    *T
	Source   OverriddenSource
	HasStart bool
}

// OverriddenStartTracker implements the latch state machine of useOverriddenStart.
type OverriddenStartTracker[T any] struct {
	first    T
	start    T
	hasStart bool
}

// NewOverriddenStartTracker creates a tracker with the kind's fallback first value.
func NewOverriddenStartTracker[T any](first T) *OverriddenStartTracker[T] {
	return &OverriddenStartTracker[T]{first: first}
}

// Update advances the tracker with the hold's current source and optional read value.
// Once latched (either from a ready value or from an initial denied), Start stays fixed.
func (t *OverriddenStartTracker[T]) Update(source OverriddenSource, value *T) OverriddenStart[T] {
	if !t.hasStart {
		if value != nil {
			t.start = *value
			t.hasStart = true
		} else if source == OverriddenSourceDenied {
			t.start = t.first
			t.hasStart = true
		}
	}
	var out *T
	if t.hasStart {
		cp := t.start
		out = &cp
	}
	return OverriddenStart[T]{
		Start:    out,
		Source:   source,
		HasStart: t.hasStart,
	}
}
