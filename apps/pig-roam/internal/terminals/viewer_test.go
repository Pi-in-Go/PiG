package terminals

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

type fakeSocket struct {
	mu       sync.Mutex
	open     bool
	buffered int
	texts    []ServerMessage
	frames   [][]byte
	closed   *int
}

func newFakeSocket() *fakeSocket {
	return &fakeSocket{open: true}
}

func (s *fakeSocket) IsOpen() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.open
}

func (s *fakeSocket) BufferedAmount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buffered
}

func (s *fakeSocket) SendText(raw []byte) {
	var msg ServerMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return
	}
	s.mu.Lock()
	s.texts = append(s.texts, msg)
	s.mu.Unlock()
}

func (s *fakeSocket) SendBinary(raw []byte) {
	cp := make([]byte, len(raw))
	copy(cp, raw)
	s.mu.Lock()
	s.frames = append(s.frames, cp)
	s.mu.Unlock()
}

func (s *fakeSocket) Close(code int, _ string) {
	s.mu.Lock()
	s.open = false
	c := code
	s.closed = &c
	s.mu.Unlock()
}

func (s *fakeSocket) Terminate() {
	s.Close(1006, "")
}

type fakeRemote struct {
	mu       sync.Mutex
	keptID   string
	written  []string
	sizes    [][2]int
	exited   chan TerminalExit
	fg       *ForegroundJob
	detached bool
}

func newFakeRemote() *fakeRemote {
	return &fakeRemote{
		keptID: "k",
		exited: make(chan TerminalExit, 1),
	}
}

func (r *fakeRemote) KeptID() string { return r.keptID }
func (r *fakeRemote) Write(data []byte) {
	r.mu.Lock()
	r.written = append(r.written, string(data))
	r.mu.Unlock()
}
func (r *fakeRemote) Resize(cols, rows int) {
	r.mu.Lock()
	r.sizes = append(r.sizes, [2]int{cols, rows})
	r.mu.Unlock()
}
func (r *fakeRemote) Detach() {
	r.mu.Lock()
	r.detached = true
	r.mu.Unlock()
}
func (r *fakeRemote) Foreground(_ context.Context) (*ForegroundJob, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.fg, nil
}
func (r *fakeRemote) Exited() <-chan TerminalExit { return r.exited }

var oscColourRe = regexp.MustCompile(`(?i)rgb:([0-9a-f]+)/([0-9a-f]+)/([0-9a-f]+)`)

func colourOfReport(report string) int {
	m := oscColourRe.FindStringSubmatch(report)
	if len(m) != 4 {
		return -1
	}
	ch := func(s string) int {
		if len(s) > 2 {
			s = s[:2]
		}
		v, _ := strconv.ParseInt(s, 16, 32)
		return int(v)
	}
	return (ch(m[1]) << 16) | (ch(m[2]) << 8) | ch(m[3])
}

func viewerTestRow() StoredTerminal {
	return StoredTerminal{
		Session:  "s",
		Terminal: "t",
		Number:   1,
		Location: harness.Location{Machine: "m", Folder: "/"},
		Opener:   things.PersonCaller("ann"),
		OpenedAt: 1,
		Run:      TerminalRun{Kind: "running"},
		Kept:     "k",
		ReadAt:   0,
	}
}

func newAttachedViewer(t *testing.T) (*RunningTerminal, *fakeRemote, *fakeSocket, *Viewer) {
	t.Helper()
	running := NewRunningTerminal(viewerTestRow(), TerminalSize{Cols: 80, Rows: 24}, PureGoGhostty{}, nil)
	machine := newFakeRemote()
	running.Attached(machine, Attach{Kind: "continued", From: 0, LiveFrom: 0, Cols: 80, Rows: 24})
	sock := newFakeSocket()
	v := NewViewer(sock, running)
	v.Start()
	t.Cleanup(func() {
		v.Stop()
		running.Close()
	})
	return running, machine, sock, v
}

// Mirrors test/viewer.test.ts.
func TestViewer(t *testing.T) {
	t.Run("gets the screen first, then live output", func(t *testing.T) {
		running, _, sock, _ := newAttachedViewer(t)
		running.Output([]byte("hello"), 0)
		sock.mu.Lock()
		defer sock.mu.Unlock()
		if len(sock.texts) == 0 || sock.texts[0].Type != "snapshot" || sock.texts[0].Cols != 80 || sock.texts[0].Rows != 24 {
			t.Fatalf("texts[0] = %+v", sock.texts)
		}
		if len(sock.frames) == 0 || string(sock.frames[len(sock.frames)-1]) != "hello" {
			t.Fatalf("last frame = %q", string(sock.frames[len(sock.frames)-1]))
		}
	})

	t.Run("gets no output past the window until it catches up, then a fresh snapshot", func(t *testing.T) {
		running, _, sock, v := newAttachedViewer(t)
		chunk := bytes.Repeat([]byte("a"), 64*1024)
		offset := 0
		for i := 0; i < 6; i++ {
			running.Output(chunk, offset)
			offset += len(chunk)
		}
		sock.mu.Lock()
		sent := len(sock.frames)
		sock.mu.Unlock()
		if sent-1 > OutputWindow/len(chunk)+1 {
			t.Fatalf("did not stop near window: sent=%d", sent)
		}
		running.Output(chunk, offset)
		sock.mu.Lock()
		after := len(sock.frames)
		sock.mu.Unlock()
		if after != sent {
			t.Fatalf("expected nothing while behind: before=%d after=%d", sent, after)
		}
		ack, _ := json.Marshal(ViewerMessage{Type: "ack", Bytes: 6 * len(chunk)})
		v.Receive(ack, false)
		sock.mu.Lock()
		lastText := sock.texts[len(sock.texts)-1]
		sock.mu.Unlock()
		if lastText.Type != "snapshot" || lastText.Cols != 80 || lastText.Rows != 24 {
			t.Fatalf("lastText = %+v", lastText)
		}
	})

	t.Run("passes input to the program and ignores a malformed message", func(t *testing.T) {
		_, machine, _, v := newAttachedViewer(t)
		v.Receive([]byte("ls\r"), true)
		v.Receive([]byte(`{"type":"resize","cols":0,"rows":5}`), false)
		v.Receive([]byte("{nope"), false)
		machine.mu.Lock()
		defer machine.mu.Unlock()
		if len(machine.written) != 1 || machine.written[0] != "ls\r" {
			t.Fatalf("written = %v", machine.written)
		}
		if len(machine.sizes) != 0 {
			t.Fatalf("sizes = %v", machine.sizes)
		}
	})

	t.Run("sizes the terminal on a resize; every viewer hears the size, the one that asked included", func(t *testing.T) {
		running, machine, sock, v := newAttachedViewer(t)
		otherSock := newFakeSocket()
		other := NewViewer(otherSock, running)
		other.Start()
		defer other.Stop()

		msg, _ := json.Marshal(ViewerMessage{Type: "resize", Cols: 100, Rows: 30})
		v.Receive(msg, false)

		machine.mu.Lock()
		sizes := append([][2]int(nil), machine.sizes...)
		machine.mu.Unlock()
		if len(sizes) != 1 || sizes[0] != [2]int{100, 30} {
			t.Fatalf("machine sizes = %v", sizes)
		}
		sock.mu.Lock()
		sLast := sock.texts[len(sock.texts)-1]
		sock.mu.Unlock()
		otherSock.mu.Lock()
		oLast := otherSock.texts[len(otherSock.texts)-1]
		otherSock.mu.Unlock()
		if sLast.Type != "size" || sLast.Cols != 100 || sLast.Rows != 30 {
			t.Fatalf("sock last = %+v", sLast)
		}
		if oLast.Type != "size" || oLast.Cols != 100 || oLast.Rows != 30 {
			t.Fatalf("other last = %+v", oLast)
		}
	})

	t.Run("ends with the program", func(t *testing.T) {
		running, _, sock, _ := newAttachedViewer(t)
		code2 := 2
		row := viewerTestRow()
		row.Run = TerminalRun{Kind: "ended", At: 2, ExitCode: &code2}
		running.End(&code2, row)
		sock.mu.Lock()
		defer sock.mu.Unlock()
		last := sock.texts[len(sock.texts)-1]
		if last.Type != "ended" || last.ExitCode == nil || *last.ExitCode != 2 {
			t.Fatalf("last = %+v", last)
		}
		if sock.closed == nil || *sock.closed != CloseEnded {
			t.Fatalf("closed = %v", sock.closed)
		}
	})
}

func TestRunningTerminal(t *testing.T) {
	t.Run("says when its program last printed live, at most once a second; replayed output is none", func(t *testing.T) {
		nowMs := base.EpochMs(10_000)
		var scheduled []func()
		running := NewRunningTerminal(viewerTestRow(), TerminalSize{Cols: 80, Rows: 24}, PureGoGhostty{}, nil)
		running.now = func() base.EpochMs { return nowMs }
		running.afterFunc = func(_ time.Duration, f func()) *time.Timer {
			scheduled = append(scheduled, f)
			return time.NewTimer(time.Hour)
		}
		defer running.Close()

		running.Attached(newFakeRemote(), Attach{Kind: "fresh", From: 0, LiveFrom: 4, Cols: 80, Rows: 24})
		running.Output([]byte("abcd"), 0)
		if running.Screen().OutputAt != 0 {
			t.Fatalf("replayed outputAt = %d", running.Screen().OutputAt)
		}
		running.Output([]byte("e"), 4)
		if running.Screen().OutputAt != 10_000 {
			t.Fatalf("live outputAt = %d", running.Screen().OutputAt)
		}
		nowMs = 10_500
		running.Output([]byte("f"), 5)
		if running.Screen().OutputAt != 10_000 {
			t.Fatalf("within second outputAt = %d", running.Screen().OutputAt)
		}
		nowMs = 11_000
		if len(scheduled) == 0 {
			t.Fatal("expected scheduled callback")
		}
		scheduled[0]()
		if running.Screen().OutputAt != 11_000 {
			t.Fatalf("after second outputAt = %d", running.Screen().OutputAt)
		}
	})

	t.Run("answers colour queries with the palette made from the latest page's colours", func(t *testing.T) {
		running := NewRunningTerminal(viewerTestRow(), TerminalSize{Cols: 80, Rows: 24}, PureGoGhostty{}, nil)
		defer running.Close()
		machine := newFakeRemote()
		running.Attached(machine, Attach{Kind: "continued", From: 0, LiveFrom: 0, Cols: 80, Rows: 24})
		page := PageColors{Foreground: 0x202020, Background: 0xfafafa}
		running.Theme(page)
		palette := NewTerminalPalette(page)
		running.Output([]byte("\x1b]4;1;?\x07\x1b]10;?\x07"), 0)
		machine.mu.Lock()
		defer machine.mu.Unlock()
		if len(machine.written) != 2 {
			t.Fatalf("written = %v", machine.written)
		}
		if c := colourOfReport(machine.written[0]); c != palette.Ansi[1] {
			t.Fatalf("ansi[1] = 0x%06x, want 0x%06x", c, palette.Ansi[1])
		}
		if c := colourOfReport(machine.written[1]); c != palette.Foreground {
			t.Fatalf("fg = 0x%06x, want 0x%06x", c, palette.Foreground)
		}
	})

	t.Run("drops output it has, and answers no query that replays the past", func(t *testing.T) {
		running := NewRunningTerminal(viewerTestRow(), TerminalSize{Cols: 80, Rows: 24}, PureGoGhostty{}, nil)
		defer running.Close()
		machine := newFakeRemote()
		running.Attached(machine, Attach{Kind: "fresh", From: 0, LiveFrom: 8, Cols: 80, Rows: 24})
		running.Output([]byte("ab\x1b[6ncd"), 0)
		machine.mu.Lock()
		if len(machine.written) != 0 {
			t.Fatalf("expected no replay reply, got %v", machine.written)
		}
		machine.mu.Unlock()
		running.Output([]byte("cd"), 6)
		if running.Ring().End() != 8 {
			t.Fatalf("ring.End() = %d", running.Ring().End())
		}
		running.Output([]byte("\x1b[6n"), 8)
		machine.mu.Lock()
		if len(machine.written) != 1 {
			t.Fatalf("expected 1 live reply, got %v", machine.written)
		}
		machine.mu.Unlock()
	})
}

func TestVtAndCaptureScreen(t *testing.T) {
	vt := PureGoGhostty{}.NewTerminal(TerminalOptions{Cols: 20, Rows: 3, Scrollback: 100})
	defer vt.Free()
	vt.Write([]byte("line1\r\nline2\r\nline3\r\nline4\r\nline5"))
	if got := CaptureScreen(vt, 0); got != "line3\nline4\nline5" {
		t.Fatalf("capture(0) = %q", got)
	}
	if got := CaptureScreen(vt, 2); got != "line1\nline2\nline3\nline4\nline5" {
		t.Fatalf("capture(2) = %q", got)
	}
	vt.Write([]byte("\x1b[?1049hALT SCREEN"))
	if !vt.AlternateScreen() {
		t.Fatal("expected alternate screen")
	}
	if got := CaptureScreen(vt, 10); got != "ALT SCREEN" {
		t.Fatalf("alt capture = %q", got)
	}
}
