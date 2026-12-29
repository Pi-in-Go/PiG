// Ports packages/durable/src/codemode/nested-status.ts.
//
// The status of a code mode call's nested calls, as their pi.live slots show it, so the call learns when the last call
// its script waits for parks (and the call may park too) without reading every call's task on every commit.

package codemode

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/harness"
)

// parkedStatus reports whether a slot status is a parked call's: sleeping or waiting.
func parkedStatus(status any) bool {
	switch s := status.(type) {
	case string:
		return s == "sleeping" || s == "waiting"
	case harness.ToolSlotStatus:
		return s == harness.ToolSlotSleeping || s == harness.ToolSlotWaiting
	default:
		return false
	}
}

// nestedStatusWatch follows the nested slots of the conversation's pi.live once armed.
type nestedStatusWatch struct {
	api     durable.ToolExecutionApi
	changed func()

	mu      sync.Mutex
	arming  chan struct{}
	armErr  error
	watch   durable.DocumentWatch[harness.LiveState]
	stopped bool
}

func newNestedStatusWatch(api durable.ToolExecutionApi, changed func()) *nestedStatusWatch {
	return &nestedStatusWatch{api: api, changed: changed}
}

// armed reports whether the watch is armed: status() answers from it.
func (w *nestedStatusWatch) armed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.watch != nil
}

// arm arms the watch once; returns once every later commit that may park a nested call is sure to reach changed, so a
// status read after it misses none.
func (w *nestedStatusWatch) arm(ctx context.Context) error {
	w.mu.Lock()
	if w.arming != nil {
		ch := w.arming
		w.mu.Unlock()
		<-ch
		w.mu.Lock()
		err := w.armErr
		w.mu.Unlock()
		return err
	}
	ch := make(chan struct{})
	w.arming = ch
	w.mu.Unlock()

	watch, err := durable.WatchDoc[harness.LiveState](ctx, w.api, harness.LiveDoc, w.api.ConversationId())
	if err == nil && watch == nil {
		err = errors.New("pi.live is absent while a tool runs")
	}

	w.mu.Lock()
	if err != nil {
		w.armErr = err
		w.mu.Unlock()
		close(ch)
		return err
	}
	if w.stopped || ctx.Err() != nil {
		w.mu.Unlock()
		_, _ = watch.Stop()
		close(ch)
		return ctx.Err()
	}
	// The watch can stop concurrently if the Session/context closed right after WatchDoc returned.
	started := false
	func() {
		// upstream: packages/durable/src/codemode/nested-status.ts:watchDoc
		defer func() { _ = recover() }()
		watch.Start(func(_ context.Context, call durable.WatchCall[harness.LiveState]) error {
			if call.Kind == durable.WatchCallValue && slices.ContainsFunc(call.Ops, mayHaveParked) {
				w.changed()
			}
			return nil
		})
		started = true
	}()
	if started {
		w.watch = watch
	}
	w.mu.Unlock()
	close(ch)
	return nil
}

// status returns the status of task's nested slot in the latest value the watch delivered; empty while it shows none.
func (w *nestedStatusWatch) status(task durable.TaskId) harness.ToolSlotStatus {
	w.mu.Lock()
	watch := w.watch
	w.mu.Unlock()
	if watch == nil {
		return ""
	}
	slots := watch.Value().NestedTools
	index, found := slices.BinarySearchFunc(slots, task, func(slot harness.NestedToolSlot, id durable.TaskId) int {
		return cmp.Compare(slot.TaskId, id)
	})
	if !found {
		return ""
	}
	return slots[index].Status
}

// stop stops the watch, if armed; no changed call starts after this.
func (w *nestedStatusWatch) stop() {
	w.mu.Lock()
	w.stopped = true
	ch := w.arming
	w.mu.Unlock()
	if ch != nil {
		<-ch
	}
	w.mu.Lock()
	watch := w.watch
	w.watch = nil
	w.mu.Unlock()
	if watch != nil {
		_, _ = watch.Stop()
	}
}

// mayHaveParked reports whether op may have parked a nested call: it sets a slot's status to sleeping or waiting,
// writes slots that hold such a status, or replaces the document.
func mayHaveParked(op durable.Op) bool {
	if len(op) == 0 {
		return false
	}
	kind, _ := op[0].(string)
	if kind == "r" {
		return true
	}
	if len(op) < 2 {
		return false
	}
	path := opPath(op[1])
	if len(path) == 0 || path[0] != "nestedTools" {
		return false
	}
	if kind == "s" && len(path) == 3 && path[2] == "status" && len(op) >= 3 {
		return parkedStatus(op[2])
	}
	if kind == "s" && len(path) <= 2 && len(op) >= 3 {
		return holdsParked(op[2])
	}
	if kind == "p" && len(path) == 1 && len(op) >= 5 {
		if inserted, ok := op[4].([]any); ok {
			return slices.ContainsFunc(inserted, parkedSlot)
		}
	}
	return false
}

func opPath(raw any) []any {
	switch p := raw.(type) {
	case []any:
		return p
	case []string:
		out := make([]any, len(p))
		for i, s := range p {
			out[i] = s
		}
		return out
	default:
		return nil
	}
}

func holdsParked(value any) bool {
	if list, ok := value.([]any); ok {
		return slices.ContainsFunc(list, parkedSlot)
	}
	return parkedSlot(value)
}

func parkedSlot(value any) bool {
	switch m := value.(type) {
	case map[string]any:
		return parkedStatus(m["status"])
	case durable.JsonObject:
		return parkedStatus(m.Value("status"))
	default:
		return false
	}
}
