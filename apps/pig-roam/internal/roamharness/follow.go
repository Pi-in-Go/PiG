package roamharness

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/Pi-in-Go/PiG/chord"
)

// Follow observes every new value of source and the end of its watch, calling changed until the
// returned stop function is called or ctx ends; after stop, nothing further is reported even
// from a watch that was still attaching (apps/p4/plugins/harness/follow.ts:8).
func Follow[T any](
	ctx context.Context,
	source chord.NativeWatchable[T],
	changed func(value T),
	onError ...func(error),
) func() {
	ownCtx, cancel := context.WithCancel(ctx)
	var stopped atomic.Bool
	var mu sync.Mutex
	var handle chord.NativeWatchHandle[T]

	var reportErr func(error)
	if len(onError) > 0 {
		reportErr = onError[0]
	}

	isStopped := func() bool {
		return stopped.Load() || ownCtx.Err() != nil
	}

	go func() {
		h, err := source.Watch(ownCtx)
		if err != nil {
			if !isStopped() && reportErr != nil {
				reportErr(err)
			}
			return
		}

		mu.Lock()
		if isStopped() {
			mu.Unlock()
			_, _ = h.Stop()
			return
		}
		handle = h
		mu.Unlock()

		// Notify on watch closure (e.g. a released reference ends its watch rather than sending a value).
		go func() {
			select {
			case <-h.Closed():
				if !isStopped() && changed != nil {
					changed(source.Value())
				}
			case <-ownCtx.Done():
			}
		}()

		if !isStopped() && changed != nil {
			changed(h.Value())
		}

		h.Start(func(_ context.Context, call chord.NativeWatchCall[T]) error {
			if call.Kind == chord.WatchCallValue && !isStopped() && changed != nil {
				changed(call.Value)
			}
			return nil
		})
	}()

	return func() {
		stopped.Store(true)
		cancel()
		mu.Lock()
		h := handle
		mu.Unlock()
		if h != nil {
			_, _ = h.Stop()
		}
	}
}
