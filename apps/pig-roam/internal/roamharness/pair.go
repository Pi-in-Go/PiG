package roamharness

import (
	"context"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// LoadingMs is how long a pair that is only loading keeps its give (5s), matching the sessions
// plugin's hand-over bound (apps/p4/plugins/harness/pair.ts:27).
const LoadingMs = 5000 * time.Millisecond

// PairState describes where a session's (here, agent) pair stands
// (apps/p4/plugins/harness/pair.ts:30).
type PairState string

const (
	PairLive    PairState = "live"
	PairLoading PairState = "loading"
	PairGone    PairState = "gone"
)

// WatchedRef is one reference of a pair whose state can be read and watched
// (satisfied by *host.Reference and test doubles).
type WatchedRef interface {
	State() chord.NativeWatchable[*host.RefState]
}

// Holding is one value of HeldThings: the held things by slot, and the session's live pair
// (apps/p4/plugins/harness/contract.worker.ts:116).
type Holding struct {
	Here      WatchedRef
	Agent     WatchedRef
	Workspace base.WorkspaceId
	Things    map[string][]HeldThing
}

// PairStateOf returns where holding's (here, agent) pair stands
// (apps/p4/plugins/harness/pair.ts:33).
func PairStateOf(here, agent WatchedRef) PairState {
	if here == nil || agent == nil {
		return PairGone
	}
	stA := here.State().Value()
	stB := agent.State().Value()
	var a, b host.RefStateKind
	if stA != nil {
		a = stA.Kind
	}
	if stB != nil {
		b = stB.Kind
	}
	if a == host.RefStateLive && b == host.RefStateLive {
		return PairLive
	}
	if (a == host.RefStateLive || a == host.RefStateLoading) &&
		(b == host.RefStateLive || b == host.RefStateLoading) {
		return PairLoading
	}
	return PairGone
}

type loadingBound struct {
	timer   *time.Timer
	expired bool
}

// AppliedHolding selects which holding the harness gives the parts and follows the pairs'
// states to detect transitions and loading-bound expiries (apps/p4/plugins/harness/pair.ts:41).
type AppliedHolding struct {
	ctx       context.Context
	changed   func()
	onError   func(error)
	loadingMs time.Duration

	mu       sync.Mutex
	closed   bool
	applied  *Holding
	loading  *loadingBound
	followed map[WatchedRef]func()
}

// NewAppliedHolding creates an AppliedHolding manager.
func NewAppliedHolding(
	ctx context.Context,
	changed func(),
	loadingMs time.Duration,
	onError ...func(error),
) *AppliedHolding {
	var errFn func(error)
	if len(onError) > 0 {
		errFn = onError[0]
	}
	return &AppliedHolding{
		ctx:       ctx,
		changed:   changed,
		onError:   errFn,
		loadingMs: loadingMs,
		followed:  make(map[WatchedRef]func()),
	}
}

// Choose picks the holding to give the parts now (published if live, else previously applied
// while usable within loadingMs, else nil to withdraw), and follows both pairs' states
// (apps/p4/plugins/harness/pair.ts:66).
func (ah *AppliedHolding) Choose(published *Holding) *Holding {
	ah.mu.Lock()
	defer ah.mu.Unlock()
	if ah.closed {
		return nil
	}

	candidate := published
	applied := ah.applied
	var chosen *Holding
	if candidate != nil && PairStateOf(candidate.Here, candidate.Agent) == PairLive {
		chosen = candidate
	} else if applied != nil && ah.usableLocked(applied) {
		chosen = applied
	}

	if chosen == nil || PairStateOf(chosen.Here, chosen.Agent) == PairLive {
		ah.loadedLocked()
	}
	ah.applied = chosen
	ah.followLocked([]*Holding{candidate, chosen})
	return chosen
}

// Close stops following all references and disarms any pending loading timer
// (apps/p4/plugins/harness/pair.ts:82).
func (ah *AppliedHolding) Close() {
	ah.mu.Lock()
	if ah.closed {
		ah.mu.Unlock()
		return
	}
	ah.closed = true
	ah.loadedLocked()
	stops := make([]func(), 0, len(ah.followed))
	for ref, stop := range ah.followed {
		stops = append(stops, stop)
		delete(ah.followed, ref)
	}
	ah.mu.Unlock()

	for _, stop := range stops {
		stop()
	}
}

func (ah *AppliedHolding) usableLocked(applied *Holding) bool {
	state := PairStateOf(applied.Here, applied.Agent)
	if state != PairLoading {
		return state == PairLive
	}
	if ah.loading == nil {
		lb := &loadingBound{}
		lb.timer = time.AfterFunc(ah.loadingMs, func() {
			ah.mu.Lock()
			if ah.closed || ah.loading != lb {
				ah.mu.Unlock()
				return
			}
			lb.expired = true
			changed := ah.changed
			ah.mu.Unlock()
			if changed != nil {
				changed()
			}
		})
		ah.loading = lb
	}
	return !ah.loading.expired
}

func (ah *AppliedHolding) loadedLocked() {
	if ah.loading != nil && ah.loading.timer != nil {
		ah.loading.timer.Stop()
	}
	ah.loading = nil
}

func (ah *AppliedHolding) followLocked(holdings []*Holding) {
	wanted := make(map[WatchedRef]struct{})
	for _, h := range holdings {
		if h == nil {
			continue
		}
		if h.Here != nil {
			wanted[h.Here] = struct{}{}
		}
		if h.Agent != nil {
			wanted[h.Agent] = struct{}{}
		}
	}
	for ref, stop := range ah.followed {
		if _, ok := wanted[ref]; ok {
			continue
		}
		stop()
		delete(ah.followed, ref)
	}
	for ref := range wanted {
		if _, ok := ah.followed[ref]; !ok {
			ah.followed[ref] = Follow(ah.ctx, ref.State(), func(*host.RefState) {
				if ah.changed != nil {
					ah.changed()
				}
			}, ah.onError)
		}
	}
}
