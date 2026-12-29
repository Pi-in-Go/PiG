package roamsessions

import (
	"context"
	"sync"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// `SessionWorker { session }` on the server: whether the session's worker runs
// now, followed from the base's record of each session's current worker
// (`ServerRuntime.followWorker`), for pages that read a worker's object only
// while it runs. Holding it never starts a worker. Admitted like presence: a
// person let in on the agent thing (`SessionAccess`), or the server; never a
// worker.
// Upstream: apps/p4/plugins/sessions/session-worker.ts.

// WorkerFollower returns a FollowAttach for a session's worker running boolean.
type WorkerFollower func(session SessionID) host.FollowAttach[delta.JsonValue]

// WorkerTracker tracks which session workers are currently running and exposes
// a FollowWorker compatible with ServeSessionWorker.
type WorkerTracker struct {
	mu       sync.Mutex
	running  map[SessionID]bool
	nextID   uint64
	watchers map[SessionID]map[uint64]host.FollowObserver[any]
}

// NewWorkerTracker constructs an empty WorkerTracker.
func NewWorkerTracker() *WorkerTracker {
	return &WorkerTracker{
		running:  make(map[SessionID]bool),
		watchers: make(map[SessionID]map[uint64]host.FollowObserver[any]),
	}
}

// Running reports whether session's worker is currently marked as running.
func (t *WorkerTracker) Running(session SessionID) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.running[session]
}

// SetRunning updates session's running state and notifies all attached observers
// when the value changes.
func (t *WorkerTracker) SetRunning(ctx context.Context, session SessionID, running bool) {
	t.mu.Lock()
	prev := t.running[session]
	if prev == running {
		t.mu.Unlock()
		return
	}
	if running {
		t.running[session] = true
	} else {
		delete(t.running, session)
	}
	obsMap := t.watchers[session]
	observers := make([]host.FollowObserver[any], 0, len(obsMap))
	for _, obs := range obsMap {
		observers = append(observers, obs)
	}
	t.mu.Unlock()

	call := chord.WatchCall[any]{
		Kind:  chord.WatchCallValue,
		Value: running,
		Ops:   []delta.Op{{"r", running}},
	}
	for _, obs := range observers {
		obs.Advance(call, ctx)
	}
}

// FollowWorker returns a FollowAttach for session's running boolean.
func (t *WorkerTracker) FollowWorker(session SessionID) host.FollowAttach[delta.JsonValue] {
	return func(observer host.FollowObserver[any], _ context.Context) (*host.FollowAttachment[delta.JsonValue], error) {
		t.mu.Lock()
		val := t.running[session]
		t.nextID++
		id := t.nextID
		if t.watchers[session] == nil {
			t.watchers[session] = make(map[uint64]host.FollowObserver[any])
		}
		t.watchers[session][id] = observer
		t.mu.Unlock()

		return &host.FollowAttachment[delta.JsonValue]{
			Value: val,
			Detach: func() {
				t.mu.Lock()
				if m := t.watchers[session]; m != nil {
					delete(m, id)
					if len(m) == 0 {
						delete(t.watchers, session)
					}
				}
				t.mu.Unlock()
			},
		}, nil
	}
}

// ServeSessionWorker serves `SessionWorker` (`pi.sessions.worker`) on h.
// Upstream: apps/p4/plugins/sessions/session-worker.ts (`serveSessionWorker`).
func ServeSessionWorker(h host.FacetHost, followWorker WorkerFollower) error {
	return h.Serve(
		SessionWorker,
		host.AdmittedFactory(func(params *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			session := SessionID(jsonStr(params, "session"))
			var running chord.Watchable[delta.JsonValue]
			if followWorker != nil {
				running = self.Follow(followWorker(session))
			} else {
				running = host.Expose(state.NewConstant(delta.JsonValue(false)))
			}
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"running": running,
				},
			}, nil
		}),
		host.ServeOptions{Admit: admitPresenceOrHere},
	)
}
