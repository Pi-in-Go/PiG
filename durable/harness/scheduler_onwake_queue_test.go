// SPDX-License-Identifier: MIT

package harness

import (
	"sync"
	"testing"

	"github.com/Pi-in-Go/PiG/durable"
)

func TestOnWakeDeliversTransientParkedWakeQueuedWhilePublishInFlight(t *testing.T) {
	clock := &clockAt{}
	clock.set(1_000)
	var mu sync.Mutex
	var wakes []Wake
	sleeper := sleeperTask(1_500)
	opened := tkOpenRoot(t, []durable.AnyTask{sleeper}, tkOptions{
		now: clock.now,
		onWake: func(wake Wake) {
			mu.Lock()
			defer mu.Unlock()
			wakes = append(wakes, wake)
		},
	})
	scheduler := opened.harness.(*harnessImpl).tasks

	// Hold wakeMu so the first scheduleWakeLocked leaves wakeScheduled == true and publishWake blocked.
	release := stallWake(t, scheduler)
	sleepsAtRest(t, opened, scheduler, sleeper)

	// Confirm the parked deadline is queued in pendingWakes while publishWake is still in flight.
	parked := 1_500.0
	want := Wake{Active: false, At: &parked}
	scheduler.mu.Lock()
	if !scheduler.wakeScheduled {
		scheduler.mu.Unlock()
		t.Fatal("expected wakeScheduled to remain true while wakeMu is held")
	}
	var queued bool
	for _, w := range scheduler.pendingWakes {
		if equalWake(w, want) {
			queued = true
			break
		}
	}
	scheduler.mu.Unlock()
	if !queued {
		t.Fatalf("expected parked wake %+v to be queued in pendingWakes while publishWake is in flight", want)
	}

	// Advance the clock past the sleep and call Resume() immediately before publishWake runs.
	// Without pendingWakes, the transient parked deadline would be overwritten before OnWake saw it.
	clock.set(1_500)
	opened.harness.Resume()
	release()

	eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, w := range wakes {
			if equalWake(w, want) {
				return true
			}
		}
		return false
	})
	mustClose(t, opened.harness)
}

func TestOnWakeNoStaleParkedAfterAdvance(t *testing.T) {
	c, task := &clockAt{}, sleeperTask(1_500)
	c.set(1_000)
	var mu sync.Mutex
	var ws []Wake
	o := tkOpenRoot(t, []durable.AnyTask{task}, tkOptions{now: c.now, onWake: func(w Wake) {
		mu.Lock()
		ws = append(ws, w)
		mu.Unlock()
	}})
	s := o.harness.(*harnessImpl).tasks
	rel := stallWake(t, s)
	sleepsAtRest(t, o, s, task)
	mu.Lock()
	ws = nil
	mu.Unlock()
	c.set(1_500)
	o.harness.Resume()
	rel()
	eventually(t, func() bool {
		s.mu.Lock()
		busy := s.wakeScheduled
		s.mu.Unlock()
		mu.Lock()
		defer mu.Unlock()
		return !busy && schedulerAtRest(s) && len(ws) > 0 && !ws[len(ws)-1].Active
	})
	mu.Lock()
	parked, active := false, false
	for _, w := range ws {
		if !w.Active && w.At != nil {
			if active {
				t.Fatal(ws)
			}
			parked = true
		} else if parked && w.Active {
			active = true
		}
	}
	if !parked || !active {
		t.Fatal(ws)
	}
	mu.Unlock()
	mustClose(t, o.harness)
}
