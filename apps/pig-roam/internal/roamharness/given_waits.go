package roamharness

import (
	"context"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// InstalledGive returns the things of kind's give whose extension is currently installed,
// or nil when none is installed (apps/p4/plugins/harness/given-waits.ts:13).
type InstalledGive func(kind string) []HeldThing

type givenWaiter struct {
	kind  string
	thing base.ThingId
	ch    chan GivenAnswer
	once  sync.Once
	timer *time.Timer
}

// GivenWaits manages bounded waits for things to appear in their kinds' installed gives
// (apps/p4/plugins/harness/given-waits.ts:19).
type GivenWaits struct {
	bound   time.Duration
	mu      sync.Mutex
	waiters map[*givenWaiter]struct{}
}

// NewGivenWaits constructs a GivenWaits whose waits resolve to GivenAnswerNotGiven after bound.
func NewGivenWaits(bound time.Duration) *GivenWaits {
	return &GivenWaits{
		bound:   bound,
		waiters: make(map[*givenWaiter]struct{}),
	}
}

func (gw *GivenWaits) resolveWaiter(w *givenWaiter, ans GivenAnswer) {
	w.once.Do(func() {
		gw.mu.Lock()
		delete(gw.waiters, w)
		gw.mu.Unlock()
		if w.timer != nil {
			w.timer.Stop()
		}
		w.ch <- ans
	})
}

// Wait blocks until kind's installed give holds thing, or returns GivenAnswerNotGiven when
// bound elapses, End() is called, or ctx is cancelled (including if ctx is already cancelled).
func (gw *GivenWaits) Wait(ctx context.Context, kind string, thing base.ThingId, installed InstalledGive) GivenAnswer {
	if ctx.Err() != nil {
		return GivenAnswerNotGiven
	}
	if installed != nil {
		if now, ok := answerOf(installed(kind), thing); ok {
			return now
		}
	}
	w := &givenWaiter{
		kind:  kind,
		thing: thing,
		ch:    make(chan GivenAnswer, 1),
	}
	gw.mu.Lock()
	gw.waiters[w] = struct{}{}
	if gw.bound > 0 {
		w.timer = time.AfterFunc(gw.bound, func() {
			gw.resolveWaiter(w, GivenAnswerNotGiven)
		})
	} else {
		gw.mu.Unlock()
		gw.resolveWaiter(w, GivenAnswerNotGiven)
		return <-w.ch
	}
	gw.mu.Unlock()

	select {
	case ans := <-w.ch:
		return ans
	case <-ctx.Done():
		gw.resolveWaiter(w, GivenAnswerNotGiven)
		return <-w.ch
	}
}

// Check resolves every active waiter whose thing its kind's installed give now holds
// (apps/p4/plugins/harness/given-waits.ts:54).
func (gw *GivenWaits) Check(installed InstalledGive) {
	if installed == nil {
		return
	}
	gw.mu.Lock()
	snapshot := make([]*givenWaiter, 0, len(gw.waiters))
	for w := range gw.waiters {
		snapshot = append(snapshot, w)
	}
	gw.mu.Unlock()

	for _, w := range snapshot {
		if ans, ok := answerOf(installed(w.kind), w.thing); ok {
			gw.resolveWaiter(w, ans)
		}
	}
}

// End resolves every active waiter with GivenAnswerNotGiven
// (apps/p4/plugins/harness/given-waits.ts:62).
func (gw *GivenWaits) End() {
	gw.mu.Lock()
	snapshot := make([]*givenWaiter, 0, len(gw.waiters))
	for w := range gw.waiters {
		snapshot = append(snapshot, w)
	}
	gw.mu.Unlock()

	for _, w := range snapshot {
		gw.resolveWaiter(w, GivenAnswerNotGiven)
	}
}

// WaiterCount returns the number of currently pending waiters.
func (gw *GivenWaits) WaiterCount() int {
	gw.mu.Lock()
	n := len(gw.waiters)
	gw.mu.Unlock()
	return n
}

func answerOf(things []HeldThing, thing base.ThingId) (GivenAnswer, bool) {
	if len(things) == 0 {
		return "", false
	}
	at := -1
	for i, held := range things {
		if held.Thing == thing {
			at = i
			break
		}
	}
	if at < 0 {
		return "", false
	}
	if at == len(things)-1 {
		return GivenAnswerLast, true
	}
	return GivenAnswerNotLast, true
}
