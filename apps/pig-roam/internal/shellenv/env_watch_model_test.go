// SPDX-License-Identifier: MIT
package shellenv

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
)

// Drives the real EnvWatch through every sequence of these events up to modelDepth, and checks after each event that
// it never holds two watches of a folder, loses one, leaks one, or stops before a second failure of a live watch.
const modelDepth = 5

type modelEvent struct {
	name string
	// apply delivers the event and reports whether it was a live watch's failure.
	apply func(m *standInMachine) bool
}

func modelLatest(m *standInMachine, back int) *fakeFolder {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.made) <= back {
		return nil
	}
	return m.made[len(m.made)-1-back]
}

func modelEvents() []modelEvent {
	file := ".zshrc"
	send := func(back int, ev FolderEvent) func(*standInMachine) bool {
		return func(m *standInMachine) bool {
			f := modelLatest(m, back)
			if f == nil {
				return false
			}
			live := !f.closed.Load()
			f.onEvent(ev)
			return live && ev.Kind == FolderEventFailed
		}
	}
	return []modelEvent{
		{"touch", send(0, FolderEvent{Kind: FolderEventChange, Name: &file})},
		{"edit", func(m *standInMachine) bool {
			m.mu.Lock()
			m.stamps["/home/ann/.zshrc"] += "+"
			m.mu.Unlock()
			return send(0, FolderEvent{Kind: FolderEventChange, Name: &file})(m)
		}},
		{"gone", send(0, FolderEvent{Kind: FolderEventGone})},
		{"fail", send(0, FolderEvent{Kind: FolderEventFailed, Code: "EIO"})},
		{"stale-fail", send(1, FolderEvent{Kind: FolderEventFailed, Code: "EIO"})},
		{"settle", func(m *standInMachine) bool { m.timers.settle(); return false }},
	}
}

func modelOpen(m *standInMachine) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, f := range m.made {
		if !f.closed.Load() {
			n++
		}
	}
	return n
}

func TestEnvWatchModel(t *testing.T) {
	events := modelEvents()
	explored := 0
	var walk func(prefix []int)
	walk = func(prefix []int) {
		if len(prefix) == modelDepth {
			explored++
			if problem := runModel(t, events, prefix); problem != "" {
				names := make([]string, len(prefix))
				for i, at := range prefix {
					names[i] = events[at].name
				}
				t.Fatalf("%s\nafter %s", problem, strings.Join(names, ", "))
			}
			return
		}
		for at := range events {
			walk(append(prefix[:len(prefix):len(prefix)], at))
		}
	}
	walk(nil)
	t.Logf("%d sequences of %d events", explored, modelDepth)
	if explored != 7776 {
		t.Fatalf("explored %d sequences, want 6^5 = 7776", explored)
	}
}

func runModel(t *testing.T, events []modelEvent, sequence []int) (problem string) {
	synctest.Test(t, func(t *testing.T) {
		m := newStandInMachine()
		m.stamps["/home/ann/.zshrc"] = "1"
		w := m.newWatch()
		w.Follow(nameSet("A"))
		synctest.Wait()

		failures := 0
		check := func(step int) string {
			m.mu.Lock()
			stopped := len(m.stopped)
			m.mu.Unlock()
			open := modelOpen(m)
			switch {
			case stopped > 1:
				return fmt.Sprintf("step %d: stopped told %d times", step, stopped)
			case stopped == 1 && failures < 2:
				return fmt.Sprintf("step %d: stopped after %d live failures", step, failures)
			case stopped == 0 && failures >= 2:
				return fmt.Sprintf("step %d: still following after %d failures", step, failures)
			case stopped == 1 && open != 0:
				return fmt.Sprintf("step %d: stopped with %d watches open", step, open)
			case stopped == 0 && open == 0 && m.timers.pending() == 0:
				return fmt.Sprintf("step %d: nothing is watched and nothing will watch again", step)
			case open > 1:
				return fmt.Sprintf("step %d: %d watches of one folder", step, open)
			}
			return ""
		}
		for step, at := range sequence {
			if events[at].apply(m) {
				failures++
			}
			synctest.Wait()
			if problem = check(step + 1); problem != "" {
				break
			}
		}
		if problem == "" {
			// Whatever happened, an edit from here on is read, unless the watch stopped.
			m.timers.settle()
			synctest.Wait()
			if failures < 2 {
				m.mu.Lock()
				reads := m.reads
				m.mu.Unlock()
				events[1].apply(m)
				m.timers.settle()
				synctest.Wait()
				m.mu.Lock()
				if m.reads != reads+1 {
					problem = fmt.Sprintf("an edit at the end led to %d reads, want 1", m.reads-reads)
				}
				m.mu.Unlock()
			}
		}
		w.Close()
		if open := modelOpen(m); problem == "" && open != 0 {
			problem = fmt.Sprintf("%d watches open after Close", open)
		}
		if problem == "" && m.timers.pending() != 0 {
			problem = "a timer is pending after Close"
		}
	})
	return problem
}
