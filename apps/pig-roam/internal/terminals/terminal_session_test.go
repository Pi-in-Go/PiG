package terminals

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// Advance only the synthetic clock, then let the page and viewer go idle.
func passSessionTime(d time.Duration) {
	synctest.Wait()
	time.Sleep(d)
	synctest.Wait()
}

func frameText(frame Frame) string {
	var text strings.Builder
	for _, row := range frame.Changed {
		for _, cell := range row.Cells {
			text.WriteString(cell.Text)
		}
		text.WriteByte('\n')
	}
	return text.String()
}

func stopSession(s *TerminalSession) {
	s.Stop()
	<-s.Done()
}

func TestTerminalSessionSnapshotFitAndInput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rt := NewRunningTerminal(viewerTestRow(), TerminalSize{Cols: 20, Rows: 4}, PureGoGhostty{}, nil)
		defer rt.Close()
		remote := newFakeRemote()
		rt.Attached(remote, Attach{Kind: "continued", Cols: 20, Rows: 4})
		rt.Output([]byte("hello\x1b[?1h\x1b[?2004h"), 0)
		var states []string
		var frames []Frame
		modifiers := StickyModifiers{Ctrl: true}
		s := NewTerminalSession(TerminalSessionOptions{
			Ghostty: PureGoGhostty{},
			Attach: func(socket WebSocketHandle) *Viewer {
				v := NewViewer(socket, rt)
				v.Start()
				return v
			},
			Modifiers: func() StickyModifiers {
				current := modifiers
				modifiers = StickyModifiers{}
				return current
			},
			OnState: func(state string) { states = append(states, state) },
			OnFrame: func(frame Frame) { frames = append(frames, frame) },
		})
		defer stopSession(s)
		s.Fit(25, 5)
		s.Start()
		synctest.Wait()
		s.Text("not yet")
		if s.State() != "connecting" || len(remote.written) != 0 {
			t.Fatal("input enabled before the initial snapshot")
		}
		passSessionTime(50 * time.Millisecond)
		if !slices.Equal(states, []string{"connecting", "connected"}) || len(frames) == 0 {
			t.Fatalf("states %v, %d frames", states, len(frames))
		}
		initial := frames[0]
		if initial.Cols != 25 || initial.Rows != 5 || len(initial.Changed) != 5 || !strings.Contains(frameText(initial), "hello") {
			t.Fatalf("first frame: %dx%d %q", initial.Cols, initial.Rows, frameText(initial))
		}
		if _, err := json.Marshal(initial); err != nil {
			t.Fatal(err)
		}
		s.Fit(0, 0)
		s.Fit(25, 5)
		s.Key(*TmuxKey("Up"))
		s.Text("c")
		s.Text("typed")
		s.Paste("one\ntwo")
		passSessionTime(40 * time.Millisecond)
		if !slices.Equal(remote.sizes, [][2]int{{25, 5}}) {
			t.Fatalf("resizes echoed or applied while hidden: %v", remote.sizes)
		}
		if want := []string{"\x1bOA", "\x03", "typed", "\x1b[200~one\rtwo\x1b[201~"}; !slices.Equal(remote.written, want) {
			t.Fatalf("input %q, want %q", remote.written, want)
		}
		// A different viewer's size is authoritative until our box changes.
		rt.Resize(23, 6)
		page := PageColors{Foreground: 0x242323, Background: 0xfdfdfa}
		s.Theme(page)
		passSessionTime(30 * time.Millisecond)
		last := frames[len(frames)-1]
		palette := NewTerminalPalette(page)
		if last.Cols != 23 || last.Rows != 6 || last.Background != page.Background || last.Foreground != palette.Foreground || rt.VT().Frame(true).Foreground != palette.Foreground {
			t.Fatalf("server and page diverged: %dx%d fg=%x bg=%x", last.Cols, last.Rows, last.Foreground, last.Background)
		}
		// Only the program's terminal, not the page's, answers a query.
		rt.Output([]byte("\x1b[6n"), rt.Next())
		passSessionTime(40 * time.Millisecond)
		if len(remote.written) != 5 || !strings.HasSuffix(remote.written[4], "R") {
			t.Fatalf("unexpected query replies: %q", remote.written)
		}
	})
}

func TestTerminalSessionSelectionAndFlowControl(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rt := NewRunningTerminal(viewerTestRow(), TerminalSize{Cols: 24, Rows: 3}, PureGoGhostty{}, nil)
		defer rt.Close()
		var viewer *Viewer
		var frames []Frame
		s := NewTerminalSession(TerminalSessionOptions{
			Ghostty: PureGoGhostty{},
			Attach: func(socket WebSocketHandle) *Viewer {
				viewer = NewViewer(socket, rt)
				viewer.Start()
				return viewer
			},
			OnFrame: func(frame Frame) { frames = append(frames, frame) },
		})
		defer stopSession(s)
		s.Start()
		passSessionTime(time.Second)
		frames = nil
		s.Hold(true)
		rt.Output([]byte("pending"), 0)
		passSessionTime(14 * time.Second)
		s.Hold(true)
		passSessionTime(2 * time.Second)
		if len(frames) != 0 || viewer.acked != viewer.sent {
			t.Fatalf("selection held %d frames, acknowledged %d/%d", len(frames), viewer.acked, viewer.sent)
		}
		// Establish a happens-before edge from the observation above to the
		// timer-driven callback. Advancing a synthetic clock is not a fence.
		held := make(chan struct{})
		s.post(func() { close(held) })
		<-held
		passSessionTime(14 * time.Second)
		if len(frames) != 1 || frames[0].Dirty != "full" || !strings.Contains(frameText(frames[0]), "pending") {
			t.Fatalf("expired selection did not catch up: %+v", frames)
		}
		frames = nil
		s.Hold(true)
		viewer.Output([]byte("obsolete"))
		viewer.Resync()
		passSessionTime(100 * time.Millisecond)
		if len(frames) != 1 || strings.Contains(frameText(frames[0]), "obsolete") || viewer.acked != viewer.sent {
			t.Fatalf("resync failed to replace held output or settle dropped bytes: frames=%d ack=%d/%d", len(frames), viewer.acked, viewer.sent)
		}
		// Crossing the output window suppresses the next incremental update.
		// Parsing the backlog must trigger a fresh snapshot containing it.
		viewer.Output(bytes.Repeat([]byte{'\r'}, OutputWindow+1))
		rt.Output([]byte("-latest"), rt.Next())
		passSessionTime(time.Second)
		if viewer.behind || !strings.Contains(frameText(frames[len(frames)-1]), "pending-latest") {
			t.Fatal("window recovery did not resnapshot the server's latest output")
		}
		frames = nil
		s.Hold(true)
		rt.Output([]byte("!"), rt.Next())
		passSessionTime(time.Second)
		s.Text("a")
		passSessionTime(30 * time.Millisecond)
		if len(frames) != 1 || frames[0].Dirty != "full" || !strings.Contains(frameText(frames[0]), "latest!") {
			t.Fatal("typing did not release the held rows")
		}
		rt.Output([]byte("\r\none\r\ntwo\r\nthree\r\nfour"), rt.Next())
		passSessionTime(time.Second)
		s.Hold(true)
		s.Scroll(-2)
		passSessionTime(30 * time.Millisecond)
		if visible := frameText(frames[len(frames)-1]); !strings.Contains(visible, "pending") || strings.Contains(visible, "four") {
			t.Fatalf("scroll did not expose history: %q", visible)
		}
		s.Key(*TmuxKey("Enter"))
		passSessionTime(30 * time.Millisecond)
		if visible := frameText(frames[len(frames)-1]); strings.Contains(visible, "pending") || !strings.Contains(visible, "four") {
			t.Fatalf("key did not restore the live viewport: %q", visible)
		}
	})
}

func TestTerminalSessionReconnectAndFinalSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first := NewRunningTerminal(viewerTestRow(), TerminalSize{Cols: 16, Rows: 3}, PureGoGhostty{}, nil)
		defer first.Close()
		second := NewRunningTerminal(viewerTestRow(), TerminalSize{Cols: 20, Rows: 4}, PureGoGhostty{}, nil)
		defer second.Close()
		first.Output([]byte("old"), 0)
		second.Output([]byte("replacement"), 0)
		var stale WebSocketHandle
		var views []*Viewer
		var events []string
		s := NewTerminalSession(TerminalSessionOptions{
			Ghostty: PureGoGhostty{},
			Attach: func(socket WebSocketHandle) *Viewer {
				rt := second
				if len(views) == 0 {
					stale, rt = socket, first
				}
				v := NewViewer(socket, rt)
				views = append(views, v)
				v.Start()
				return v
			},
			OnState: func(state string) { events = append(events, state) },
			OnFrame: func(f Frame) { events = append(events, strings.TrimSpace(frameText(f))) },
			OnClose: func(_ int, reason string) { events = append(events, reason) },
		})
		defer stopSession(s)
		s.Start()
		passSessionTime(20 * time.Millisecond)
		views[0].Restart()
		passSessionTime(260 * time.Millisecond)
		if s.State() != "connecting" || len(views) != 2 {
			t.Fatalf("reconnect did not wait for snapshot: %v", events)
		}
		stale.SendBinary([]byte("late"))
		passSessionTime(30 * time.Millisecond)
		if views[1].acked != 0 || !slices.Equal(events, []string{"connecting", "connected", "old", "waiting", "connecting", "connected", "replacement"}) {
			t.Fatalf("reconnect leaked old bytes or receipts: %v, ack=%d", events, views[1].acked)
		}
		second.Output([]byte("-done"), second.Next())
		views[1].End(nil)
		s.Hold(true) // A late selection renewal cannot hide the final frame.
		passSessionTime(20 * time.Second)
		if len(views) != 2 || events[len(events)-1] != "ended" || !strings.Contains(events[len(events)-2], "-done") {
			t.Fatalf("ended loop lost its final frame or reattached: %v", events)
		}
	})
}

func TestTerminalSessionResizeOrderAndStopDuringEncoding(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rt := NewRunningTerminal(viewerTestRow(), TerminalSize{Cols: 5, Rows: 3}, PureGoGhostty{}, nil)
		defer rt.Close()
		remote := newFakeRemote()
		rt.Attached(remote, Attach{Kind: "continued", Cols: 5, Rows: 3})
		var last Frame
		var s *TerminalSession
		s = NewTerminalSession(TerminalSessionOptions{
			Ghostty: PureGoGhostty{},
			Attach: func(socket WebSocketHandle) *Viewer {
				v := NewViewer(socket, rt)
				v.Start()
				return v
			},
			OnFrame:   func(frame Frame) { last = frame },
			Modifiers: func() StickyModifiers { s.Stop(); return StickyModifiers{} },
		})
		s.Start()
		passSessionTime(time.Second)
		rt.Output([]byte("\x1b[8GX"), 0)
		s.Fit(10, 3)
		passSessionTime(time.Second)
		if last.Cols != 10 || last.Changed[0].Cells[4].Text != "X" {
			t.Fatalf("pre-resize output moved to the new grid: %+v", last)
		}
		s.Text("discard")
		<-s.Done()
		if len(remote.written) != 0 {
			t.Fatalf("post-stop bytes: %q", remote.written)
		}
	})
}

func TestTerminalSessionStopFromCallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rt := NewRunningTerminal(viewerTestRow(), TerminalSize{Cols: 12, Rows: 2}, PureGoGhostty{}, nil)
		defer rt.Close()
		var s *TerminalSession
		var frames int
		s = NewTerminalSession(TerminalSessionOptions{
			Ghostty: PureGoGhostty{},
			Attach: func(socket WebSocketHandle) *Viewer {
				v := NewViewer(socket, rt)
				v.Start()
				return v
			},
			OnFrame: func(Frame) {
				frames++
				s.Stop()
			},
		})
		s.Start()
		<-s.Done()
		var wg sync.WaitGroup
		wg.Go(func() { s.Start(); s.Stop() })
		wg.Go(func() { s.Text("lost"); s.Fit(22, 3) })
		wg.Go(func() { rt.Output([]byte("more"), 0) })
		wg.Wait()
		passSessionTime(time.Minute)
		if frames != 1 || len(rt.viewers) != 0 || rt.VT().Cols() != 12 || len(rt.pending) != 0 {
			t.Fatal("stopped session still controls the program")
		}
	})
}
