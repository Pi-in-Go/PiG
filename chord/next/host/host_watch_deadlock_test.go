// SPDX-License-Identifier: MIT

package host

import (
	"context"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

type deadlockTestSource struct {
	state.Source
	value delta.JsonValue
}

func (s *deadlockTestSource) Value() (delta.JsonValue, error) { return s.value, nil }
func (s *deadlockTestSource) Deliver(context.Context) error   { return nil }

// TestWatchStopOnHostLoopDoesNotDeadlockWithConcurrentAbort reproduces the shutdown deadlock where a watch's
// context is canceled from another goroutine (blocking inside watchLifecycle.Abort waiting to acquire the host
// loop to unsubscribe) while the host loop itself runs a detach callback that calls watch.Stop().
func TestWatchStopOnHostLoopDoesNotDeadlockWithConcurrentAbort(t *testing.T) {
	t.Run("referenceSource.OpenWatch", func(t *testing.T) {
		loop := NewLoop()
		scheduler := chord.NewDeliveryScheduler()
		batch := state.NewBatch(func(state.BatchError) {}, nil).
			UseScheduler(scheduler).
			UseMicrotasks(loop.Queue).
			UseSection(loop.Run, loop.InSection)

		doc := &deadlockTestSource{value: delta.JsonObjectOf("k", "v")}
		doc.Init(batch, doc)
		refSrc := newReferenceSource(batch, scheduler, nil, nil)
		loop.Run(func() {
			refSrc.bind(doc)
		})

		watchCtx, cancel := context.WithCancel(context.Background())
		var watch *chord.Watch[delta.JsonValue]
		loop.Run(func() {
			var err error
			watch, err = refSrc.OpenWatch(watchCtx)
			if err != nil {
				t.Fatalf("OpenWatch: %v", err)
			}
		})

		stopDone := make(chan struct{})
		loop.Run(func() {
			// Cancel while holding the host loop so the AfterFunc goroutine enters watchLifecycle.Abort,
			// sets watch.end, and blocks on loop.Run trying to unsubscribe.
			cancel()
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				if watch.End().Kind == chord.WatchAborted {
					break
				}
				time.Sleep(time.Millisecond)
			}
			// Now call Stop() from inside the host loop (the exact interleaving of HereRows.Detach).
			end, err := watch.Stop()
			if err != nil {
				t.Fatalf("watch.Stop: %v", err)
			}
			if end.Kind != chord.WatchAborted && end.Kind != chord.WatchStopped {
				t.Fatalf("unexpected end kind: %v", end.Kind)
			}
			select {
			case <-watch.Closed():
			default:
				t.Fatal("watch.Closed() was not closed when Stop() returned")
			}
			close(stopDone)
		})

		select {
		case <-stopDone:
		case <-time.After(5 * time.Second):
			t.Fatal("deadlocked calling watch.Stop() on host loop during concurrent Abort()")
		}
		// Let the AfterFunc goroutine finish its no-op Section call and verify unsubscribe completed cleanly.
		loop.Wait()
		loop.Run(func() {
			if refSrc.Watched() {
				t.Fatal("expected referenceSource to be unwatched after Stop()")
			}
			if doc.Watched() {
				t.Fatal("expected underlying document to be unwatched after Stop()")
			}
		})
	})

	t.Run("state.Source.OpenWatch", func(t *testing.T) {
		loop := NewLoop()
		scheduler := chord.NewDeliveryScheduler()
		batch := state.NewBatch(func(state.BatchError) {}, nil).
			UseScheduler(scheduler).
			UseMicrotasks(loop.Queue).
			UseSection(loop.Run, loop.InSection)

		doc := &deadlockTestSource{value: delta.JsonObjectOf("k", "v")}
		doc.Init(batch, doc)

		watchCtx, cancel := context.WithCancel(context.Background())
		var watch *chord.Watch[delta.JsonValue]
		loop.Run(func() {
			var err error
			watch, err = doc.OpenWatch(watchCtx)
			if err != nil {
				t.Fatalf("doc.OpenWatch: %v", err)
			}
		})

		stopDone := make(chan struct{})
		loop.Run(func() {
			cancel()
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				if watch.End().Kind == chord.WatchAborted {
					break
				}
				time.Sleep(time.Millisecond)
			}
			end, err := watch.Stop()
			if err != nil {
				t.Fatalf("watch.Stop: %v", err)
			}
			if end.Kind != chord.WatchAborted && end.Kind != chord.WatchStopped {
				t.Fatalf("unexpected end kind: %v", end.Kind)
			}
			select {
			case <-watch.Closed():
			default:
				t.Fatal("watch.Closed() was not closed when Stop() returned")
			}
			close(stopDone)
		})

		select {
		case <-stopDone:
		case <-time.After(5 * time.Second):
			t.Fatal("deadlocked calling watch.Stop() on host loop during concurrent Abort()")
		}
		loop.Wait()
		loop.Run(func() {
			if doc.Watched() {
				t.Fatal("expected document to be unwatched after Stop()")
			}
		})
	})
}
