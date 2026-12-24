// SPDX-License-Identifier: MIT
package shellenv

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// The helper can end or print before WatchRegistry returns: a process that fails to start does so from its own
// goroutine. Upstream's callbacks compare against the helper once it is held, so neither event is lost.
func TestEnvWatchKeepsRegistryEventsThatPrecedeTheHandle(t *testing.T) {
	t.Run("an early end starts over", func(t *testing.T) {
		m := newStandInMachine()
		m.answer = func() (ShellRead, error) { return regAns(map[string]string{"A": "1"}), nil }
		start := m.deps.WatchRegistry
		first := true
		m.deps.WatchRegistry = func(h RegistryHandlers) RegistryWatch {
			helper := start(h)
			if first {
				first = false
				h.End("ENOENT")
			}
			return helper
		}
		w := m.newWatch()
		defer w.Close()
		w.Follow(nameSet("A"))
		waitCond(t, func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return len(m.helpers) == 2 && m.helpers[0].stopped.Load() && !m.helpers[1].stopped.Load()
		})
	})

	t.Run("a line printed while starting reads again", func(t *testing.T) {
		m := newStandInMachine()
		m.answer = func() (ShellRead, error) { return regAns(map[string]string{"A": "1"}), nil }
		start := m.deps.WatchRegistry
		m.deps.WatchRegistry = func(h RegistryHandlers) RegistryWatch {
			helper := start(h)
			// Prints while this call returns: under -race this also fails when the handle is shared without a lock.
			go func() {
				for range 200 {
					h.Line()
				}
			}()
			// Let it print before the handle is out. A channel would order the two and hide the race from the detector.
			time.Sleep(5 * time.Millisecond)
			return helper
		}
		w := m.newWatch()
		defer w.Close()
		w.Follow(nameSet("A"))
		waitCond(t, func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return m.reads >= 2
		})
	})
}

// A folder removed while its watch is being set up must not be installed as a watch that never fires again.
func TestEnvWatchReplacesFolderGoneDuringSetup(t *testing.T) {
	m := newStandInMachine()
	const folder = "/home/ann"
	start := m.deps.WatchFolder
	starts := 0
	m.deps.WatchFolder = func(f string, onEvent func(FolderEvent)) WatchStart {
		started := start(f, onEvent)
		if f == folder {
			starts++
			if starts == 1 {
				onEvent(FolderEvent{Kind: FolderEventGone})
			}
		}
		return started
	}
	w := m.newWatch()
	defer w.Close()
	w.Follow(nameSet("A"))
	waitCond(t, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.told) == 1
	})
	m.timers.settle()
	waitCond(t, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.made) == 2 && m.made[0].closed.Load() && !m.made[1].closed.Load()
	})
}

// A closed watch's late event belongs to nothing: it must not use up the start-over or stop the new watches.
func TestEnvWatchIgnoresEventsOfReplacedFolders(t *testing.T) {
	m := newStandInMachine()
	w := m.newWatch()
	defer w.Close()
	w.Follow(nameSet("A"))
	waitCond(t, func() bool { return len(m.openFolders()) == 1 })
	m.mu.Lock()
	old := m.made[0]
	m.mu.Unlock()
	old.onEvent(FolderEvent{Kind: FolderEventFailed, Code: "EIO"})
	waitCond(t, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.made) == 2
	})
	old.onEvent(FolderEvent{Kind: FolderEventFailed, Code: "EIO"})
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.stopped) != 0 || m.made[1].closed.Load() {
		t.Fatalf("a replaced folder's failure stopped the watch: %+v", m.stopped)
	}
}

// Ports env-watch.test.ts "ends the folder watches and the timer, and tells nothing of a read under way".
func TestEnvWatchCloseTellsNothingOfAReadUnderWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newStandInMachine()
		m.stamps["/home/ann/.zshrc"] = "1"
		w := m.newWatch()
		w.Follow(nameSet("OPENAI_API_KEY"))
		synctest.Wait()
		file := ".zshrc"
		modelLatest(m, 0).onEvent(FolderEvent{Kind: FolderEventChange, Name: &file})

		gate := make(chan struct{})
		m.mu.Lock()
		m.answer = func() (ShellRead, error) {
			<-gate
			return shellAns(map[string]string{"OPENAI_API_KEY": "sk-late", "GEMINI_API_KEY": "sk-g"}, nil, nil), nil
		}
		m.mu.Unlock()
		w.Follow(nameSet("OPENAI_API_KEY", "GEMINI_API_KEY"))
		synctest.Wait()

		closed := make(chan struct{})
		go func() { w.Close(); close(closed) }()
		synctest.Wait()
		if open := modelOpen(m); open != 0 {
			t.Errorf("%d folder watches open", open)
		}
		if m.timers.pending() != 0 {
			t.Error("a timer is left")
		}
		m.mu.Lock()
		told := len(m.told)
		m.mu.Unlock()
		close(gate)
		<-closed
		synctest.Wait()
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.reads != 2 {
			t.Errorf("reads = %d, want one under way at the close", m.reads)
		}
		if len(m.told) != told || len(m.stopped) != 0 {
			t.Errorf("after the close: told %v, stopped %v", m.told[told:], m.stopped)
		}
	})
}

// Ports env-watch.test.ts "keeps following when a later read fails while watched, said once with a fixed text".
func TestEnvWatchKeepsFollowingAfterALaterReadFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newStandInMachine()
		m.stamps["/home/ann/.zshrc"] = "1"
		w := m.newWatch()
		defer w.Close()
		w.Follow(nameSet("OPENAI_API_KEY"))
		synctest.Wait()
		edit := func(stamp string, answer func() (ShellRead, error)) {
			m.mu.Lock()
			m.stamps["/home/ann/.zshrc"] = stamp
			m.answer = answer
			m.mu.Unlock()
			file := ".zshrc"
			modelLatest(m, 0).onEvent(FolderEvent{Kind: FolderEventChange, Name: &file})
			m.timers.settle()
			synctest.Wait()
		}
		broken := func() (ShellRead, error) { return ShellRead{}, errors.New("OPENAI_API_KEY=sk-leak") }
		edit("2", broken)
		edit("3", broken)
		m.mu.Lock()
		if len(m.stopped) != 0 || len(m.log) != 1 || strings.Contains(m.log[0], "sk-") {
			t.Errorf("stopped %v, log %q", m.stopped, m.log)
		}
		m.mu.Unlock()
		edit("4", func() (ShellRead, error) {
			return shellAns(map[string]string{"OPENAI_API_KEY": "sk-fixed"}, nil, nil), nil
		})
		m.mu.Lock()
		defer m.mu.Unlock()
		last := m.told[len(m.told)-1]
		if last.value == nil || *last.value != "sk-fixed" {
			t.Errorf("last told = %+v", last)
		}
	})
}
