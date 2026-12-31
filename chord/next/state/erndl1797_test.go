package state_test

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord"
	chordctx "github.com/Pi-in-Go/PiG/chord/context"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

func testGoroutineID() uint64 {
	var buf [64]byte
	s := strings.TrimPrefix(string(buf[:runtime.Stack(buf[:], false)]), "goroutine ")
	var id uint64
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		id = id*10 + uint64(c-'0')
	}
	return id
}

func withMutexSection(h *harness) {
	var mu sync.Mutex
	var holder atomic.Uint64
	inSection := func() bool { return holder.Load() == testGoroutineID() }
	h.batch.UseSection(func(work func()) {
		id := testGoroutineID()
		if holder.Load() == id {
			work()
			return
		}
		mu.Lock()
		holder.Store(id)
		defer func() {
			holder.Store(0)
			mu.Unlock()
		}()
		work()
	}, inSection)
}

func TestOpenWhenValuedWaitsThroughFirstFailureAndFirstFailureKey(t *testing.T) {
	h := newHarness(t, nil)
	withMutexSection(h)
	owner := &framedOwner{}
	rows := newRows(h, owner)

	boom := errors.New("initial failure")
	h.batch.Section(func() { rows.feed(t, h, func() { rows.FailWith(boom) }) })

	if state.Startable(rows) {
		t.Fatal("failed source without last good value should not be Startable")
	}

	var notified atomic.Int32
	ctx := chordctx.WithValue(background, state.FirstFailure, func() {
		notified.Add(1)
	})

	opened := make(chan chord.WatchHandle[delta.JsonValue], 1)
	go func() {
		w, err := rows.Watch(ctx)
		if err != nil {
			t.Errorf("Watch: %v", err)
			return
		}
		opened <- w
	}()

	// Wait until Watch subscribes and queues NotifyFirstFailure microtask, then drain microtasks.
	deadline := time.Now().Add(2 * time.Second)
	for h.micro.pending() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	h.batch.Section(func() { h.micro.run() })
	if notified.Load() != 1 {
		t.Fatalf("FirstFailure notified = %d, want 1", notified.Load())
	}

	// A value and a failure in one batch gives it a last good value: TellRecheck wakes Watch!
	want := num(7)
	h.batch.Section(func() {
		rows.feed(t, h, func() {
			rows.Set(want)
			rows.FailWith(errors.New("second failure"))
		})
	})

	select {
	case w := <-opened:
		defer func() { _, _ = w.Stop() }()
		if got := w.Value(); !state.Identical[any](got, want) {
			t.Fatalf("Watch opened at %v, want %v", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Watch did not wake after TellRecheck")
	}
}

func TestOpenWhenValuedRejectsWhenSourceEnds(t *testing.T) {
	h := newHarness(t, nil)
	withMutexSection(h)
	rows := newRows(h, &framedOwner{})
	h.batch.Section(func() { rows.feed(t, h, func() { rows.FailWith(errors.New("boom")) }) })

	gone := errors.New("ended for good")
	errCh := make(chan error, 1)
	go func() {
		_, err := rows.Watch(background)
		errCh <- err
	}()
	for rows.Followers() == 0 {
		time.Sleep(time.Millisecond)
	}
	h.batch.Section(func() {
		rows.End(gone)
		if !rows.Ended() {
			t.Error("rows.Ended() = false after End")
		}
	})
	select {
	case err := <-errCh:
		if !errors.Is(err, gone) {
			t.Fatalf("Watch error = %v, want %v", err, gone)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Watch did not reject on End")
	}
}

type failingNativeSource struct {
	state.FollowedSource[string]
	start state.NativeStart[string]
}

func (f *failingNativeSource) Value() string                    { return f.start.Value }
func (f *failingNativeSource) Start() state.NativeStart[string] { return f.start }

func TestNotifyChangesReleasesAbortedFollowersBeforeDelivery(t *testing.T) {
	for _, end := range []bool{false, true} {
		h := newHarness(t, nil)
		src := &failingNativeSource{start: state.NativeStart[string]{Kind: state.StartValue, Value: "v1"}}
		src.Init(h.batch, src)
		ctx, abort := chordctx.WithCancel(background)
		stop := src.NotifyChanges(func() { t.Error("aborted notification ran") }, ctx)
		if !src.Watched() {
			t.Fatal("notification did not follow its source")
		}
		if err := h.batch.Within(func() error {
			src.start.Value = "v2"
			src.Changed()
			return nil
		}, background); err != nil {
			t.Fatal(err)
		}
		if end {
			src.End()
		}
		if h.micro.pending() != 1 {
			t.Fatal("missing or duplicate pending notification")
		}
		abort(context.Canceled)
		if src.Watched() {
			t.Fatal("aborted observer still attached after cancel returned")
		}
		h.micro.run()
		stop()
	}
}

func TestFollowedSourceLossAndNotifyChanges(t *testing.T) {
	h := newHarness(t, nil)
	src := &failingNativeSource{
		start: state.NativeStart[string]{Kind: state.StartValue, Value: "v1"},
	}
	src.Init(h.batch, src)

	watch, err := src.OpenWatch(background)
	if err != nil {
		t.Fatalf("OpenWatch: %v", err)
	}
	defer func() { _, _ = watch.Stop() }()

	var notifyCount atomic.Int32
	stop := src.NotifyChanges(func() {
		notifyCount.Add(1)
	}, background)
	defer stop()

	// 1. Failure WITH last good value: followers get failed call.
	err1 := errors.New("compose failed")
	if err := h.batch.Within(func() error {
		src.start = state.NativeStart[string]{Kind: state.StartFailed, Error: err1, HasLast: true, Last: "v1"}
		src.Changed()
		return nil
	}, background); err != nil {
		t.Fatalf("Within 1: %v", err)
	}
	h.micro.run()
	if notifyCount.Load() != 1 {
		t.Fatalf("notifyCount after failure = %d, want 1", notifyCount.Load())
	}

	// 2. Loss of value (failure WITHOUT last good value) AFTER a failure with last good value:
	// followers get a second failed call (shownLost).
	err2 := errors.New("provider gone")
	if err := h.batch.Within(func() error {
		src.start = state.NativeStart[string]{Kind: state.StartFailed, Error: err2, HasLast: false}
		src.Changed()
		return nil
	}, background); err != nil {
		t.Fatalf("Within 2: %v", err)
	}
	h.micro.run()
	if notifyCount.Load() != 2 {
		t.Fatalf("notifyCount after loss = %d, want 2", notifyCount.Load())
	}

	// 3. Another failure without last good value: loss already told, no duplicate call.
	if err := h.batch.Within(func() error {
		src.start = state.NativeStart[string]{Kind: state.StartFailed, Error: errors.New("still gone"), HasLast: false}
		src.Changed()
		return nil
	}, background); err != nil {
		t.Fatalf("Within 3: %v", err)
	}
	h.micro.run()
	if notifyCount.Load() != 2 {
		t.Fatalf("notifyCount after repeated loss = %d, want 2", notifyCount.Load())
	}

	// 4. Already aborted context returns no-op stop.
	ctx, cancel := context.WithCancel(background)
	cancel()
	abortedStop := src.NotifyChanges(func() { t.Error("should not be called for aborted ctx") }, ctx)
	abortedStop()

	// 5. End triggers one last notification.
	src.End()
	h.micro.run()
	if notifyCount.Load() != 3 {
		t.Fatalf("notifyCount after End = %d, want 3", notifyCount.Load())
	}
}
