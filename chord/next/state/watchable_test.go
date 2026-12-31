package state_test

import (
	"errors"
	"reflect"
	"testing"
	"testing/synctest"
	"time"
	"weak"

	"github.com/Pi-in-Go/PiG/chord"
	chordctx "github.com/Pi-in-Go/PiG/chord/context"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/internal/nexttest"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// Ports packages/chord/test/state/watchable.test.ts. The watch and subscriber delivery cases use a document source in watchable_own_test.go.

func TestConstant(t *testing.T) {
	t.Run("never changes; its watches end only by stop or cancellation and hold nothing after", func(t *testing.T) {
		start := state.NewConstant(delta.JsonObjectOf("id", "S1"))
		value, err := start.Value()
		if err != nil {
			t.Fatalf("Value: %v", err)
		}
		if got := value.(*delta.JsonObject); got.Value("id") != "S1" {
			t.Fatalf("value = %v", got)
		}
		ref := func() weak.Pointer[chord.Watch[delta.JsonValue]] {
			watch, err := start.OpenWatch(background)
			if err != nil {
				t.Fatalf("OpenWatch: %v", err)
			}
			if watch.Value() != value {
				t.Fatal("the watch does not start at the constant's value")
			}
			end, err := watch.Stop()
			if err != nil || end != (chord.WatchEnd{Kind: chord.WatchStopped}) {
				t.Fatalf("Stop = %+v, %v; want stopped", end, err)
			}
			return weak.Make(watch)
		}()
		nexttest.ExpectCollected(t, ref)
	})
}

type watchOutcome struct {
	watch chord.WatchHandle[delta.JsonValue]
	err   error
}

type readingSource struct {
	state.FramedSource
	resumes int
	next    func() delta.JsonValue
}

func (r *readingSource) Resume() {
	r.resumes++
	r.Batch().QueueMicrotask(func() {
		_ = r.Batch().Commit(func() error { r.Set(r.next()); return nil }, background)
	})
}
func (r *readingSource) Pause() { r.Vacate() }

type countingFailingSource struct {
	state.FramedSource
	starts int
}

func newCountingFailing(h *harness) *countingFailingSource {
	s := &countingFailingSource{}
	s.FramedSource.Init(h.batch, &framedOwner{})
	s.Source.Init(h.batch, s)
	return s
}

func (s *countingFailingSource) Start() state.WatchStart {
	s.starts++
	return s.FramedSource.Start()
}

type burstSource struct{ state.FramedSource }

func (b *burstSource) Subscribe(sub state.Subscriber) {
	b.FramedSource.Subscribe(sub)
	_ = b.Batch().Commit(func() error { b.FailWith(errors.New("bad")); return nil }, background)
	_ = b.Batch().Commit(func() error { b.Set(float64(3)); return nil }, background)
	_ = b.Batch().Commit(func() error { b.Set(float64(4)); return nil }, background)
}

func commitIn(h *harness, fn func()) {
	h.batch.Section(func() { _ = h.batch.Commit(func() error { fn(); return nil }, background) })
}

func TestWatchOfUnfollowedSourceERNDL1242(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, nil)
		withMutexSection(h)
		var n float64
		src := &readingSource{next: func() delta.JsonValue { n++; return num(n) }}
		src.FramedSource.Init(h.batch, &framedOwner{})
		src.Source.Init(h.batch, src)
		src.Arm(src)
		h.batch.Section(func() { h.micro.run() })
		if !state.Valueless(src) {
			t.Fatal("expected valueless before follow")
		}
		done := make(chan watchOutcome, 1)
		go func() { w, err := src.Watch(background); done <- watchOutcome{w, err} }()
		synctest.Wait()
		h.batch.Section(func() { h.micro.run() })
		res := <-done
		if res.err != nil || !reflect.DeepEqual(res.watch.Value(), any(num(1))) || src.resumes != 1 || src.Followers() != 1 {
			t.Fatalf("got (%v, %v), resumes=%d, followers=%d; want ({n:1}, nil), 1, 1", res.watch, res.err, src.resumes, src.Followers())
		}
		if _, err := res.watch.Stop(); err != nil {
			t.Fatalf("Stop: %v", err)
		}
		h.batch.Section(func() { h.micro.run() })
		if !state.Valueless(src) || src.Followers() != 0 {
			t.Fatalf("after stop: valueless=%v followers=%d, want true, 0", state.Valueless(src), src.Followers())
		}
	})

	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, nil)
		withMutexSection(h)
		valued := newCountingFailing(h)
		commitIn(h, func() { valued.Set(float64(1)) })
		if got, err := state.OpenWhenValued(valued, h.batch, func() (string, error) { return "opened", nil }, background); err != nil || got != "opened" || valued.Followers() != 0 {
			t.Fatalf("OpenWhenValued = %q, %v, followers=%d; want opened, nil, 0", got, err, valued.Followers())
		}
		src := newCountingFailing(h)
		ctx, cancel := chordctx.WithCancel(background)
		done := make(chan error, 1)
		go func() { _, err := src.Watch(ctx); done <- err }()
		synctest.Wait()
		if src.Followers() != 1 {
			t.Fatal("pending watch did not follow")
		}
		cancel(errors.New("gone"))
		if err := <-done; err == nil || err.Error() != "gone" || src.Followers() != 0 {
			t.Fatalf("Watch err=%v followers=%d, want gone, 0", err, src.Followers())
		}
	})
}

func TestWatchOfFailedBeforeFirstValueERNDL1797(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, nil)
		withMutexSection(h)
		src := newCountingFailing(h)
		done := make(chan watchOutcome, 1)
		go func() { w, err := src.Watch(background); done <- watchOutcome{w, err} }()
		synctest.Wait()
		waiting := src.starts
		// Pi advances fake time by one hour on each side of the first failure. No frame means no polling.
		time.Sleep(time.Hour)
		synctest.Wait()
		if src.starts != waiting || src.Followers() != 1 {
			t.Fatalf("empty source polled or released: starts=%d, followers=%d", src.starts, src.Followers())
		}
		commitIn(h, func() { src.FailWith(errors.New("first run failed")) })
		synctest.Wait()
		if got := src.starts - waiting; got != 1 || src.Followers() != 1 {
			t.Fatalf("starts delta=%d followers=%d, want 1, 1", got, src.Followers())
		}
		commitIn(h, func() { src.FailWith(errors.New("failed again")) })
		time.Sleep(time.Hour)
		synctest.Wait()
		if src.starts != waiting+1 || src.Followers() != 1 {
			t.Fatal("a repeated failure woke or released the waiting watch")
		}
		commitIn(h, func() { src.Set(num(1)) })
		res := <-done
		if res.err != nil || !reflect.DeepEqual(res.watch.Value(), num(1)) || src.Followers() != 1 {
			t.Fatalf("watch=(%v, %v) followers=%d; want ({n:1}, nil), 1", res.watch, res.err, src.Followers())
		}
		calls := nexttest.ChangesOf(res.watch)
		commitIn(h, func() { src.Set(num(2)) })
		h.delivered()
		if got := calls.Items(); len(got) != 1 || got[0].Kind != chord.WatchCallValue {
			t.Fatalf("calls = %+v, want one value call with no stale failure", got)
		}
		if _, err := res.watch.Stop(); err != nil || src.Followers() != 0 {
			t.Fatalf("Stop err=%v followers=%d, want nil, 0", err, src.Followers())
		}
	})

	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, nil)
		withMutexSection(h)
		ended := newCountingFailing(h)
		ended.End(errors.New("owner ended"))
		if _, err := ended.Watch(background); err == nil || err.Error() != "owner ended" || ended.Followers() != 0 {
			t.Fatalf("ended Watch err=%v followers=%d, want owner ended, 0", err, ended.Followers())
		}
		src := newCountingFailing(h)
		commitIn(h, func() { src.FailWith(errors.New("first")) })
		ctx, cancel := chordctx.WithCancel(background)
		done := make(chan error, 1)
		go func() { _, err := src.Watch(ctx); done <- err }()
		synctest.Wait()
		if src.Followers() != 1 {
			t.Fatal("failed source not followed")
		}
		cancel(errors.New("gone"))
		if err := <-done; err == nil || err.Error() != "gone" || src.Followers() != 0 {
			t.Fatalf("aborted Watch err=%v followers=%d, want gone, 0", err, src.Followers())
		}
	})
}

func TestWatchOfFailedSourceInitiallyWaitsThenOpensOrEnds(t *testing.T) {
	for _, ending := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t, nil)
			withMutexSection(h)
			src := newCountingFailing(h)
			commitIn(h, func() { src.FailWith(errors.New("first run failed")) })
			done := make(chan watchOutcome, 1)
			go func() { w, err := src.Watch(background); done <- watchOutcome{w, err} }()
			synctest.Wait()
			if len(done) != 0 || src.Followers() != 1 {
				t.Fatal("first failure did not hold the watch open")
			}
			if ending {
				h.batch.Section(func() { src.End(errors.New("owner ended")) })
				if result := <-done; result.err == nil || result.err.Error() != "owner ended" || src.Followers() != 0 {
					t.Fatalf("end: error=%v, followers=%d", result.err, src.Followers())
				}
				return
			}
			commitIn(h, func() { src.FailWith(errors.New("failed again")) })
			synctest.Wait()
			if len(done) != 0 || src.Followers() != 1 {
				t.Fatal("second failure settled the watch")
			}
			commitIn(h, func() { src.Set(num(1)) })
			result := <-done
			if result.err != nil || !reflect.DeepEqual(result.watch.Value(), num(1)) || src.Followers() != 1 {
				t.Fatalf("open after recovery: %v, followers=%d", result, src.Followers())
			}
			calls := nexttest.ChangesOf(result.watch)
			commitIn(h, func() { src.Set(num(2)) })
			h.delivered()
			if got := calls.Items(); len(got) != 1 || got[0].Kind != chord.WatchCallValue {
				t.Fatalf("recovery calls = %v", got)
			}
			if _, err := result.watch.Stop(); err != nil || src.Followers() != 0 {
				t.Fatalf("stop: %v, followers=%d", err, src.Followers())
			}
		})
	}
}

func TestWatchReentrancyAndSourceEndInStateERNDL1797(t *testing.T) {
	t.Run("refuses watch and openWatch inside compute before asking Start across none, failed, and value", func(t *testing.T) {
		h := newHarness(t, nil)
		src := newCountingFailing(h)
		for _, kind := range []string{"none", "failed", "value"} {
			if kind == "failed" {
				commitIn(h, func() { src.FailWith(errors.New("failed")) })
			} else if kind == "value" {
				commitIn(h, func() { src.Set(num(1)) })
			}
			before := src.starts
			_ = h.batch.Compute(func() error {
				_, wErr := src.Watch(background)
				requireReentrant(t, "watch in "+kind, wErr)
				_, oErr := src.OpenWatch(background)
				requireReentrant(t, "openWatch in "+kind, oErr)
				return nil
			})
			if src.Watched() || src.Followers() != 0 || src.starts != before {
				t.Fatalf("%s: watched=%v followers=%d starts=%d (before=%d)", kind, src.Watched(), src.Followers(), src.starts, before)
			}
		}
	})

	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, nil)
		withMutexSection(h)
		d := state.NewDerive(nil, func([]any) (delta.JsonValue, error) { return nil, errors.New("bad") }, h.batch)
		ended := data.NewChordError(data.ChordErrorInit{Code: data.CodeReleased, Message: "test ended"}, nil)
		done := make(chan error, 1)
		go func() { _, err := d.Watch(background); done <- err }()
		synctest.Wait()
		if d.Followers() != 1 {
			t.Fatal("derive did not acquire a pending watch")
		}
		h.batch.Section(func() { d.Detach(ended) })
		if err := <-done; !reflect.DeepEqual(err, ended) || d.Followers() != 0 || d.Watched() {
			t.Fatalf("waiting Watch err=%v followers=%d watched=%v", err, d.Followers(), d.Watched())
		}
		if _, err := d.Watch(background); !reflect.DeepEqual(err, ended) || d.Followers() != 0 || d.Watched() {
			t.Fatalf("later Watch err=%v followers=%d watched=%v", err, d.Followers(), d.Watched())
		}
		burst := &burstSource{}
		burst.FramedSource.Init(h.batch, &framedOwner{})
		burst.Source.Init(h.batch, burst)
		watch, err := burst.Watch(background)
		if err != nil || watch.Value() != float64(4) {
			t.Fatalf("burst Watch = %v, %v; want 4", watch, err)
		}
		if _, err := watch.Stop(); err != nil || burst.Followers() != 0 || burst.Watched() {
			t.Fatalf("after burst Stop: err=%v followers=%d watched=%v", err, burst.Followers(), burst.Watched())
		}
	})
}
