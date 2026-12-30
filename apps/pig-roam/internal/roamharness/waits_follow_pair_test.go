package roamharness

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

func TestCompletion(t *testing.T) {
	c := NewCompletion()
	if c.Done() {
		t.Fatal("new Completion must not be Done")
	}

	// Cancelled caller leaves immediately without blocking Complete.
	cancelCause := errors.New("left early")
	ctx, cancel := context.WithCancelCause(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- c.Wait(ctx)
	}()
	cancel(cancelCause)
	if err := <-errCh; !errors.Is(err, cancelCause) {
		t.Fatalf("cancelled Wait = %v, want %v", err, cancelCause)
	}

	// Pre-cancelled context returns cause immediately.
	if err := c.Wait(ctx); !errors.Is(err, cancelCause) {
		t.Fatalf("already-cancelled Wait = %v, want %v", err, cancelCause)
	}

	// Multiple live waiters wake on Complete.
	const n = 4
	resCh := make(chan error, n)
	for range n {
		go func() {
			resCh <- c.Wait(context.Background())
		}()
	}
	c.Complete()
	c.Complete() // idempotent
	if !c.Done() {
		t.Fatal("Completion should be Done after Complete")
	}
	for range n {
		if err := <-resCh; err != nil {
			t.Fatalf("Wait after Complete = %v", err)
		}
	}

	// Completed completion returns nil even for cancelled ctx.
	if err := c.Wait(ctx); err != nil {
		t.Fatalf("Wait on completed Completion with cancelled ctx = %v, want nil", err)
	}
}

func TestGivenWaits(t *testing.T) {
	gw := NewGivenWaits(80 * time.Millisecond)

	// Immediate last / not-last.
	installed := func(kind string) []HeldThing {
		if kind != "k1" {
			return nil
		}
		return []HeldThing{{Thing: "t1"}, {Thing: "t2"}}
	}
	if got := gw.Wait(context.Background(), "k1", "t2", installed); got != GivenAnswerLast {
		t.Fatalf("Wait(t2) = %q, want last", got)
	}
	if got := gw.Wait(context.Background(), "k1", "t1", installed); got != GivenAnswerNotLast {
		t.Fatalf("Wait(t1) = %q, want not-last", got)
	}

	// Cancelled before wait returns not-given even if already installed.
	cancelledCtx, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if got := gw.Wait(cancelledCtx, "k1", "t2", installed); got != GivenAnswerNotGiven {
		t.Fatalf("Wait(cancelled) = %q, want not-given", got)
	}

	// Wait wakes on Check.
	var mu sync.Mutex
	var current []HeldThing
	dynInstalled := func(kind string) []HeldThing {
		mu.Lock()
		defer mu.Unlock()
		if kind == "k1" {
			return current
		}
		return nil
	}
	ansCh := make(chan GivenAnswer, 1)
	go func() {
		ansCh <- gw.Wait(context.Background(), "k1", "t3", dynInstalled)
	}()
	deadline := time.Now().Add(time.Second)
	for gw.WaiterCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	mu.Lock()
	current = []HeldThing{{Thing: "t3"}}
	mu.Unlock()
	gw.Check(dynInstalled)
	if got := <-ansCh; got != GivenAnswerLast {
		t.Fatalf("Wait resolved by Check = %q, want last", got)
	}

	// Wait answers not-given on End().
	ansCh2 := make(chan GivenAnswer, 1)
	go func() {
		ansCh2 <- gw.Wait(context.Background(), "k2", "t4", dynInstalled)
	}()
	deadline = time.Now().Add(time.Second)
	for gw.WaiterCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	gw.End()
	if got := <-ansCh2; got != GivenAnswerNotGiven {
		t.Fatalf("Wait resolved by End = %q, want not-given", got)
	}

	// Bound expiry returns not-given.
	gwShort := NewGivenWaits(15 * time.Millisecond)
	if got := gwShort.Wait(context.Background(), "k2", "t5", dynInstalled); got != GivenAnswerNotGiven {
		t.Fatalf("Wait after bound = %q, want not-given", got)
	}
}

type fakeNativeHandle[T any] struct {
	mu       sync.Mutex
	val      T
	listener func(context.Context, chord.NativeWatchCall[T]) error
	closed   chan struct{}
	once     sync.Once
}

func (h *fakeNativeHandle[T]) Value() T {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.val
}

func (h *fakeNativeHandle[T]) Start(listener func(context.Context, chord.NativeWatchCall[T]) error) {
	h.mu.Lock()
	h.listener = listener
	h.mu.Unlock()
}

func (h *fakeNativeHandle[T]) Stop() (chord.WatchEnd, error) {
	h.once.Do(func() { close(h.closed) })
	return chord.WatchEnd{}, nil
}

func (h *fakeNativeHandle[T]) Closed() <-chan struct{} { return h.closed }
func (h *fakeNativeHandle[T]) End() chord.WatchEnd     { return chord.WatchEnd{} }

type fakeNativeWatchable[T any] struct {
	mu      sync.Mutex
	val     T
	handles []*fakeNativeHandle[T]
	gate    chan struct{} // optional gate before Watch returns
}

func newFakeWatchable[T any](initial T) *fakeNativeWatchable[T] {
	return &fakeNativeWatchable[T]{val: initial}
}

func (w *fakeNativeWatchable[T]) Value() T {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.val
}

func (w *fakeNativeWatchable[T]) Watch(ctx context.Context) (chord.NativeWatchHandle[T], error) {
	if w.gate != nil {
		select {
		case <-w.gate:
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	h := &fakeNativeHandle[T]{
		val:    w.val,
		closed: make(chan struct{}),
	}
	w.handles = append(w.handles, h)
	return h, nil
}

func (w *fakeNativeWatchable[T]) Set(v T) {
	w.mu.Lock()
	w.val = v
	hs := append([]*fakeNativeHandle[T](nil), w.handles...)
	w.mu.Unlock()
	for _, h := range hs {
		h.mu.Lock()
		h.val = v
		l := h.listener
		h.mu.Unlock()
		if l != nil {
			_ = l(context.Background(), chord.NativeWatchCall[T]{
				Kind:  chord.WatchCallValue,
				Value: v,
			})
		}
	}
}

func (w *fakeNativeWatchable[T]) CloseHandles(final T) {
	w.mu.Lock()
	w.val = final
	hs := append([]*fakeNativeHandle[T](nil), w.handles...)
	w.mu.Unlock()
	for _, h := range hs {
		_, _ = h.Stop()
	}
}

type fakeWatchedRef struct {
	state *fakeNativeWatchable[*host.RefState]
}

func newFakeRef(kind host.RefStateKind) *fakeWatchedRef {
	return &fakeWatchedRef{
		state: newFakeWatchable(&host.RefState{Kind: kind}),
	}
}

func (r *fakeWatchedRef) State() chord.NativeWatchable[*host.RefState] { return r.state }
func (r *fakeWatchedRef) SetKind(kind host.RefStateKind) {
	r.state.Set(&host.RefState{Kind: kind})
}

func TestFollowAndPairHolding(t *testing.T) {
	// Follow delivers initial value, updates, and watch closure, and stops cleanly.
	src := newFakeWatchable("one")
	var seen []string
	var mu sync.Mutex
	gotTwo := make(chan struct{})
	stop := Follow(context.Background(), src, func(v string) {
		mu.Lock()
		seen = append(seen, v)
		n := len(seen)
		mu.Unlock()
		if n == 2 {
			close(gotTwo)
		}
	})
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(seen)
		mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	src.Set("two")
	<-gotTwo
	stop()
	src.Set("three")
	time.Sleep(10 * time.Millisecond)
	mu.Lock()
	if len(seen) != 2 || seen[0] != "one" || seen[1] != "two" {
		t.Fatalf("Follow seen = %v, want [one two]", seen)
	}
	mu.Unlock()

	// Stopping while Watch is still attaching tells nothing.
	gated := &fakeNativeWatchable[string]{val: "init", gate: make(chan struct{})}
	var gatedCalls atomic.Int32
	stopGated := Follow(context.Background(), gated, func(string) {
		gatedCalls.Add(1)
	})
	stopGated()
	close(gated.gate)
	time.Sleep(10 * time.Millisecond)
	if gatedCalls.Load() != 0 {
		t.Fatalf("expected 0 callbacks after early stop, got %d", gatedCalls.Load())
	}

	// PairStateOf checks all combinations.
	live := newFakeRef(host.RefStateLive)
	loading := newFakeRef(host.RefStateLoading)
	ended := newFakeRef(host.RefStateEnded)
	if PairStateOf(live, live) != PairLive {
		t.Fatal("expected PairLive")
	}
	if PairStateOf(live, loading) != PairLoading {
		t.Fatal("expected PairLoading")
	}
	if PairStateOf(live, ended) != PairGone {
		t.Fatal("expected PairGone")
	}

	// AppliedHolding: keeps live holding across loading within bound, then expires; withdraws immediately on gone.
	var changes atomic.Int32
	expiredCh := make(chan struct{}, 4)
	ah := NewAppliedHolding(context.Background(), func() {
		changes.Add(1)
		select {
		case expiredCh <- struct{}{}:
		default:
		}
	}, 25*time.Millisecond)
	defer ah.Close()

	h1 := &Holding{Here: live, Agent: live, Workspace: base.WorkspaceId("s1")}
	if got := ah.Choose(h1); got != h1 {
		t.Fatalf("Choose(live) = %v, want h1", got)
	}
	// Transition to loading: kept while within loadingMs.
	live.SetKind(host.RefStateLoading)
	if got := ah.Choose(nil); got != h1 {
		t.Fatalf("Choose(nil while loading) = %v, want h1 kept", got)
	}
	// Wait for loading bound to expire (polling Choose(nil) on each changed notification).
	expDeadline := time.Now().Add(time.Second)
	for ah.Choose(nil) != nil && time.Now().Before(expDeadline) {
		select {
		case <-expiredCh:
		case <-time.After(10 * time.Millisecond):
		}
	}
	if got := ah.Choose(nil); got != nil {
		t.Fatalf("Choose after loading expiry = %v, want nil", got)
	}

	// Close stops following immediately even if watch is still attaching (Astra 2).
	var told atomic.Int32
	ah2 := NewAppliedHolding(context.Background(), func() { told.Add(1) }, LoadingMs)
	h2 := &Holding{Here: newFakeRef(host.RefStateLive), Agent: newFakeRef(host.RefStateLive), Workspace: "s2"}
	if got := ah2.Choose(h2); got != h2 {
		t.Fatalf("ah2.Choose = %v, want h2", got)
	}
	ah2.Close()
	told.Store(0)
	time.Sleep(10 * time.Millisecond)
	if told.Load() != 0 {
		t.Fatalf("expected 0 callbacks after Close, got %d", told.Load())
	}
}
