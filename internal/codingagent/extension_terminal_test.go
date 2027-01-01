package codingagent

import (
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pi-in-Go/PiG/internal/testbudget"
)

// discardStdout keeps the mode resets a take-back writes out of the test's output.
func discardStdout(t *testing.T) {
	t.Helper()
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = null
	t.Cleanup(func() { os.Stdout = stdout; _ = null.Close() })
}

// tui.start() queues the untaken input on the owner loop while the reader takes it on its own goroutine: with -race, no unguarded access, and nothing is lost.
func TestExtensionTerminalTypeAheadIsSharedSafely(t *testing.T) {
	discardStdout(t)
	m := &InteractiveMode{}
	state := &m.extensionTerminal
	const rounds = 200
	read := make(chan int)
	deadline := time.Now().Add(testbudget.Wait(t) / 4)
	go func() {
		count := 0
		defer func() { read <- count }()
		for ; count < rounds && time.Now().Before(deadline); runtime.Gosched() {
			if claim := state.claim(nil); claim.earlier && !claim.stopped {
				count++
			}
		}
	}()
	for range rounds {
		state.held.Store(true)
		m.reclaimExtensionTerminal(func() []string { return []string{"x"} })
	}
	if count, left := <-read, len(state.typeAhead); count != rounds || left != 0 {
		t.Fatalf("read %d of %d sequences, %d left", count, rounds, left)
	}
}

// An untaken sequence the reader is routing to the host is the reader's: an owner that starts meanwhile is not given it beside the reader, a give-back does not
// drop or repeat another in its place, and a route that changes before it arrives leaves it first in line.
func TestExtensionTerminalClaimedTypeAheadIsNeitherLostNorRepeated(t *testing.T) {
	discardStdout(t)
	t.Run("give-back while claimed", func(t *testing.T) {
		m := &InteractiveMode{}
		state := &m.extensionTerminal
		state.typeAhead = []string{"x", "y"}
		claim := state.claim(nil)
		state.held.Store(true)
		m.reclaimExtensionTerminal(func() []string { return []string{"w"} })
		if string(claim.next) != "x" || !slices.Equal(state.typeAhead, []string{"w", "y"}) {
			t.Fatalf("claimed %q, queued %q", claim.next, state.typeAhead)
		}
	})
	for name, change := range map[string]func(m *InteractiveMode, modal chan []byte){
		"a modal opens": func(m *InteractiveMode, modal chan []byte) { m.setModalInputChannel(modal) },
		"an owner starts": func(m *InteractiveMode, modal chan []byte) {
			m.extensionTerminal.held.Store(true)
			m.extensionTerminal.setInput(func(data string) <-chan struct{} {
				modal <- []byte(data)
				return nil
			})
			m.wakeInputRoute()
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := &InteractiveMode{}
				m.extensionTerminal.typeAhead = []string{"x", "y"}
				// Nobody reads readCh: the loop is busy.
				readCh := make(chan inputChunk)
				ctx := t.Context()
				go m.routeInputSequence(ctx, nil, false, nil, readCh)
				synctest.Wait()
				to := make(chan []byte, 2)
				change(m, to)
				synctest.Wait()
				var got []string
				for len(to) > 0 {
					got = append(got, string(<-to))
				}
				if !slices.Equal(got, []string{"x", "y"}) {
					t.Fatalf("delivered %q", got)
				}
			})
		})
	}
}

// The signal exit waits for a start or a write in progress, which would otherwise land after its restore, but not for one that does not finish: a terminal
// that takes nothing holds it, as does a failed write whose crash parks behind the signal exit.
func TestExtensionTerminalExitDoesNotWaitForAStuckWrite(t *testing.T) {
	var state extensionTerminalState
	state.screenMu.Lock()
	state.end()
	wait := func(bound time.Duration) <-chan struct{} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			state.waitEnded(bound)
		}()
		return done
	}
	waited := wait(time.Hour)
	select {
	case <-waited:
		t.Fatal("the exit did not wait for the write in progress")
	case <-time.After(20 * time.Millisecond):
	}
	select {
	case <-wait(time.Millisecond):
	case <-time.After(testbudget.Wait(t) / 4):
		t.Error("the exit still waits for a write that does not finish")
	}
	state.screenMu.Unlock()
	<-waited
}

// The take-back undoes what the owner's writes left on, read as the terminal reads them: one stream, however it is split.
func TestExtensionTerminalModesFollowTheOwnersWrites(t *testing.T) {
	for _, test := range []struct {
		name, writes   string
		alternate      bool
		main, onSecond int
	}{
		{"nothing", "text [?1049h \x1b]0;[?1049h\x07 \x1b[1049h \x1b[?1049$p \x1b(\x5b?1049h", false, 0, 0},
		{"alternate screen", "\x1b[?1049h", true, 0, 0},
		{"older modes", "\x1b[?47h\x1b[?47l\x1b[?1047h", true, 0, 0},
		{"several modes, leading zero", "\x1b[?1000;01049;1006h", true, 0, 0},
		{"left again", "\x1b[?1049h\x1b[?25;1049l", false, 0, 0},
		{"a control after ESC", "\x1b\n[?1049h", true, 0, 0},
		{"a control in the parameters", "\x1b[?10\r49h", true, 0, 0},
		{"cancelled", "\x1b[?10\x1849h\x1b[?1049\x1ah", false, 0, 0},
		{"begun again", "\x1b[?104\x1b[?1049h", true, 0, 0},
		{"a stack for each screen", "\x1b[>7u\x1b[>1u\x1b[?1049h\x1b[>u\x1b[?1049l\x1b[<u", false, 1, 1},
		{"a mode far into a long sequence", "\x1b[?" + strings.Repeat("25;", 30) + "1049h", true, 0, 0},
		{"a long parameter", "\x1b[?" + strings.Repeat("0", 100) + "1049h", true, 0, 0},
		{"an intermediate after the parameters", "\x1b[?1049$h", true, 0, 0},
		{"an intermediate before them", "\x1b[?$1049h", false, 0, 0},
		{"the first parameter counts the pops", "\x1b[>u\x1b[>u\x1b[>u\x1b[<2;5u", false, 1, 0},
		{"a pop with an intermediate", "\x1b[>u\x1b[>u\x1b[>u\x1b[<2$u", false, 1, 0},
		{"pops by count, never below none", "\x1b[>1u\x1b[>1u\x1b[>1u\x1b[<2u\x1b[?1049h\x1b[>1u\x1b[<9u", true, 1, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			var whole, split extensionTerminalModes
			whole.note(test.writes)
			for i := range len(test.writes) {
				split.note(test.writes[i : i+1])
			}
			for _, modes := range []*extensionTerminalModes{&whole, &split} {
				if modes.altScreen != test.alternate || modes.kittyPushes != [2]int{test.main, test.onSecond} {
					t.Errorf("%q: alternate %v, pushes %v", test.writes, modes.altScreen, modes.kittyPushes)
				}
			}
		})
	}
}
