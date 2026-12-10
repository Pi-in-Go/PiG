// SPDX-License-Identifier: MIT

package state_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// pi: packages/chord/src/state/first-outcomes.ts
// Ports packages/chord/test/state/first-outcomes.test.ts (ERNDL-1476).

type firstOutcomesSlot struct {
	state.Source
	start state.WatchStart
}

func newFirstOutcomesSlot(batch *state.Batch, start state.WatchStart) *firstOutcomesSlot {
	s := &firstOutcomesSlot{start: start}
	s.Init(batch, s)
	return s
}

func (s *firstOutcomesSlot) Value() (delta.JsonValue, error) {
	switch s.start.Kind {
	case state.StartValue:
		return s.start.Value, nil
	case state.StartFailed:
		return nil, s.start.Error
	default:
		return nil, errors.New("none yet")
	}
}

func (s *firstOutcomesSlot) Start() state.WatchStart { return s.start }

func (s *firstOutcomesSlot) OpenWatch(ctx context.Context) (*chord.Watch[delta.JsonValue], error) {
	return nil, errors.New("unused")
}

func (s *firstOutcomesSlot) Deliver(context.Context) error { return nil }

func (s *firstOutcomesSlot) set(start state.WatchStart) {
	_ = s.Batch().Commit(func() error {
		s.start = start
		s.Changed()
		return nil
	}, background)
}

func TestFirstOutcomes(t *testing.T) {
	t.Run("a source with a value or a failure has one: nothing waits", func(t *testing.T) {
		h := newHarness(t, nil)
		told := 0
		firsts := state.NewFirstOutcomes(func() { told++ }, h.micro.enqueue)
		valued := newFirstOutcomesSlot(h.batch, state.WatchStart{Kind: state.StartValue, Value: float64(1)})
		failed := newFirstOutcomesSlot(h.batch, state.WatchStart{Kind: state.StartFailed, Error: errors.New("failed")})
		if !firsts.Has(valued) || !firsts.Has(failed) {
			t.Fatalf("Has(valued)=%v, Has(failed)=%v, want true, true", firsts.Has(valued), firsts.Has(failed))
		}
		if valued.DependentSet().Len() != 0 || failed.DependentSet().Len() != 0 {
			t.Fatalf("dependents = (%d, %d), want (0, 0)", valued.DependentSet().Len(), failed.DependentSet().Len())
		}
		valued.set(state.WatchStart{Kind: state.StartValue, Value: float64(2)})
		h.micro.run()
		h.delivered()
		if told != 0 {
			t.Fatalf("told = %d, want 0", told)
		}
	})

	t.Run("a source with none is waited for once, following nothing; its change tells the owner once, batched", func(t *testing.T) {
		h := newHarness(t, nil)
		told := 0
		firsts := state.NewFirstOutcomes(func() { told++ }, h.micro.enqueue)
		slot := newFirstOutcomesSlot(h.batch, state.NoneStart)
		other := newFirstOutcomesSlot(h.batch, state.NoneStart)
		first1 := firsts.Has(slot)
		first2 := firsts.Has(slot)
		first3 := firsts.Has(other)
		if first1 || first2 || first3 {
			t.Fatalf("expected Has to return false for none sources")
		}
		if slot.DependentSet().Len() != 1 || slot.Followers() != 0 {
			t.Fatalf("slot dependents=%d followers=%d, want 1, 0", slot.DependentSet().Len(), slot.Followers())
		}
		slot.set(state.WatchStart{Kind: state.StartValue, Value: float64(1)})
		if told != 0 {
			t.Fatalf("told inside batch = %d, want 0", told)
		}
		h.micro.run()
		h.delivered()
		if told != 1 {
			t.Fatalf("told after batch = %d, want 1", told)
		}
		if slot.DependentSet().Len() != 0 || other.DependentSet().Len() != 0 {
			t.Fatalf("dependents after invalidate = (%d, %d), want (0, 0)", slot.DependentSet().Len(), other.DependentSet().Len())
		}
		other.set(state.WatchStart{Kind: state.StartValue, Value: float64(2)})
		h.micro.run()
		h.delivered()
		if told != 1 {
			t.Fatalf("told after other change = %d, want 1", told)
		}
	})

	t.Run("asked again after a change, it waits anew", func(t *testing.T) {
		h := newHarness(t, nil)
		told := 0
		firsts := state.NewFirstOutcomes(func() { told++ }, h.micro.enqueue)
		first := newFirstOutcomesSlot(h.batch, state.NoneStart)
		second := newFirstOutcomesSlot(h.batch, state.NoneStart)
		firsts.Has(first)
		first.set(state.WatchStart{Kind: state.StartValue, Value: float64(1)})
		h.micro.run()
		h.delivered()
		if !firsts.Has(first) || firsts.Has(second) {
			t.Fatalf("Has(first)=%v, Has(second)=%v, want true, false", firsts.Has(first), firsts.Has(second))
		}
		second.set(state.WatchStart{Kind: state.StartFailed, Error: errors.New("failed")})
		h.micro.run()
		h.delivered()
		if told != 2 {
			t.Fatalf("told = %d, want 2", told)
		}
	})

	t.Run("drop(source) ends that wait alone and tells nothing; the other waits go on", func(t *testing.T) {
		h := newHarness(t, nil)
		told := 0
		firsts := state.NewFirstOutcomes(func() { told++ }, h.micro.enqueue)
		gone := newFirstOutcomesSlot(h.batch, state.NoneStart)
		kept := newFirstOutcomesSlot(h.batch, state.NoneStart)
		firsts.Has(gone)
		firsts.Has(kept)
		firsts.Drop(gone)
		firsts.Drop(gone)
		if gone.DependentSet().Len() != 0 || kept.DependentSet().Len() != 1 {
			t.Fatalf("dependents = (%d, %d), want (0, 1)", gone.DependentSet().Len(), kept.DependentSet().Len())
		}
		gone.set(state.WatchStart{Kind: state.StartValue, Value: float64(1)})
		h.micro.run()
		h.delivered()
		if told != 0 {
			t.Fatalf("told after dropped change = %d, want 0", told)
		}
		kept.set(state.WatchStart{Kind: state.StartValue, Value: float64(2)})
		h.micro.run()
		h.delivered()
		if told != 1 {
			t.Fatalf("told after kept change = %d, want 1", told)
		}
	})

	t.Run("end() stops every wait and tells nothing", func(t *testing.T) {
		h := newHarness(t, nil)
		told := 0
		firsts := state.NewFirstOutcomes(func() { told++ }, h.micro.enqueue)
		slot := newFirstOutcomesSlot(h.batch, state.NoneStart)
		firsts.Has(slot)
		firsts.End()
		if slot.DependentSet().Len() != 0 {
			t.Fatalf("dependents after End = %d, want 0", slot.DependentSet().Len())
		}
		slot.set(state.WatchStart{Kind: state.StartValue, Value: float64(1)})
		h.micro.run()
		h.delivered()
		if told != 0 {
			t.Fatalf("told after End = %d, want 0", told)
		}
	})
}
