package terminals

import (
	"bytes"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"
)

// TerminalSessionOptions connects one page's renderer to a fresh Viewer on
// each attempt. Attach starts the viewer (as AttachConnection does), or closes
// the supplied socket if refused. Callbacks run serially without locks held.
// Frames are incremental: retain unchanged rows until the next full frame.
type TerminalSessionOptions struct {
	Attach    func(WebSocketHandle) *Viewer
	Ghostty   Ghostty
	Page      PageColors
	Modifiers func() StickyModifiers
	OnFrame   func(Frame)
	OnState   func(string)
	OnClose   func(code int, reason string) // final closes only, after the last frame
}

// TerminalSession owns the page's VT, not the terminal that answers the
// program. Its public methods may be called concurrently, even from callbacks.
// The session loop is the sole writer of VT, pump, timer and connection state.
type TerminalSession struct {
	opts TerminalSessionOptions

	mu      sync.Mutex
	started bool
	stopped bool
	state   string
	pending []func()
	wake    chan struct{}
	done    chan struct{}

	socket                    *sessionSocket
	viewer                    *Viewer
	opened                    time.Time
	backoff                   time.Duration
	ended                     bool
	finalCode                 int
	finalReason               string
	unacked                   int
	ack, silence, retry, hold sessionAlarm

	pump                   *OutputPump
	frames                 sessionFrames
	snapshot               TerminalSize
	box                    TerminalSize
	palette                TerminalPalette
	vt                     VtTerminal
	full, fitAfterSnapshot bool
}

const (
	firstRetry    = 250 * time.Millisecond
	selectionHold = 15 * time.Second
)

func NewTerminalSession(opts TerminalSessionOptions) *TerminalSession {
	if opts.Ghostty == nil {
		opts.Ghostty = WazeroGhostty{}
	}
	if opts.Page == (PageColors{}) {
		opts.Page = DefaultPageColors
	}
	s := &TerminalSession{
		opts: opts, state: "connecting", wake: make(chan struct{}, 1), done: make(chan struct{}),
		palette: NewTerminalPalette(opts.Page), backoff: firstRetry,
	}
	s.pump = NewOutputPump(sessionTarget{s}, &s.frames, nil)
	return s
}

// Start opens the first viewer. Fit and Theme may precede Start.
func (s *TerminalSession) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started || s.stopped {
		return
	}
	s.started = true
	s.enqueue(s.connect)
	go s.run()
}

// Stop rejects further events and cancels queued work. A callback already in
// progress may finish; Done closes after the viewer and VT have been released.
func (s *TerminalSession) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	s.stopped = true
	s.state = "waiting"
	s.pending = nil
	if !s.started {
		close(s.done)
		return
	}
	s.notify()
}

func (s *TerminalSession) Done() <-chan struct{} { return s.done }

// State returns connecting, connected (snapshot applied), or waiting.
func (s *TerminalSession) State() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *TerminalSession) emit(state string) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.state = state
	s.mu.Unlock()
	if s.opts.OnState != nil {
		s.opts.OnState(state)
	}
}

// Viewer can send synchronously during Attach, Receive (including a resync
// while acknowledging) and Stop. Never block its mutex on the session loop.
func (s *TerminalSession) post(fn func()) {
	s.mu.Lock()
	if !s.stopped {
		s.enqueue(fn)
	}
	s.mu.Unlock()
}

func (s *TerminalSession) enqueue(fn func()) {
	s.pending = append(s.pending, fn)
	if len(s.pending) == 1 {
		s.notify()
	}
}

func (s *TerminalSession) notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *TerminalSession) run() {
	defer func() {
		s.disconnect()
		s.retry.stop()
		s.hold.stop()
		s.pump.Stop()
		s.frames.stop()
		if s.vt != nil {
			s.vt.Free()
			s.vt = nil
		}
		close(s.done)
	}()
	for {
		select {
		case <-s.wake:
			s.mu.Lock()
			pending := s.pending
			s.pending = nil
			s.mu.Unlock()
			for _, fn := range pending {
				if s.isStopped() {
					return
				}
				fn()
			}
		case <-s.frames.c:
			s.frames.c = nil
			if parse := s.frames.parse; parse != nil {
				s.frames.parse = nil
				parse()
			} else {
				s.draw()
			}
			s.finishClose()
		case <-s.hold.c:
			s.release()
		case <-s.retry.c:
			s.retry.c = nil
			s.connect()
		case <-s.silence.c:
			s.socket.Terminate()
		case <-s.ack.c:
			s.flush()
		}
		if s.isStopped() {
			return
		}
	}
}

func (s *TerminalSession) isStopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopped
}

func (s *TerminalSession) connect() {
	s.emit("connecting")
	if s.isStopped() {
		return
	}
	s.pump.Drop()
	s.snapshot = TerminalSize{}
	s.socket = &sessionSocket{session: s}
	s.opened = time.Now()
	s.viewer = s.opts.Attach(s.socket)
	if s.viewer == nil {
		s.socket.Terminate()
		return
	}
	s.heard()
	s.sendTheme()
}

func (s *TerminalSession) heard() {
	s.silence.after(3 * PingMs * time.Millisecond)
}

func (s *TerminalSession) disconnect() {
	s.silence.stop()
	s.ack.stop()
	s.unacked = 0
	if s.socket != nil {
		s.socket.closed.Store(true)
		s.socket = nil
	}
	if s.viewer != nil {
		s.viewer.Stop()
		s.viewer = nil
	}
}

func (s *TerminalSession) closed(code int, reason string) {
	s.disconnect()
	s.emit("waiting")
	if s.ended || code == CloseEnded || code == CloseForbidden || code == CloseGone {
		s.finalCode, s.finalReason = code, reason
		s.release()
		s.finishClose()
		return
	}
	if time.Since(s.opened) >= 10*time.Second {
		s.backoff = firstRetry
	}
	s.retry.after(s.backoff)
	s.backoff = min(2*s.backoff, 5*time.Second)
}

// An already-ended viewer sends snapshot, bytes, ended and close synchronously.
// Let the pump finish that screen before telling the endpoint to close.
func (s *TerminalSession) finishClose() {
	if s.finalCode == 0 || s.frames.c != nil {
		return
	}
	if s.opts.OnClose != nil && !s.isStopped() {
		s.opts.OnClose(s.finalCode, s.finalReason)
	}
	s.finalCode = 0
}

func (s *TerminalSession) control(m ViewerMessage) {
	if s.viewer != nil && s.socket.IsOpen() {
		raw, _ := json.Marshal(m)
		s.viewer.Receive(raw, false)
	}
}

func (s *TerminalSession) sendTheme() {
	s.control(ViewerMessage{Type: "theme", Foreground: s.opts.Page.Foreground,
		Background: s.opts.Page.Background, Scheme: string(s.palette.Scheme)})
}

func (s *TerminalSession) acknowledge(n int) {
	if n == 0 || s.viewer == nil {
		return
	}
	s.unacked += n
	if s.unacked >= AckBatch {
		s.flush()
	} else if s.ack.c == nil {
		s.ack.after(AckDelayMs * time.Millisecond)
	}
}

func (s *TerminalSession) flush() {
	s.ack.stop()
	s.control(ViewerMessage{Type: "ack", Bytes: s.unacked})
	s.unacked = 0
}

func (s *TerminalSession) message(m ServerMessage) {
	switch m.Type {
	case "snapshot":
		// Dropped bytes still count on this socket, never on its replacement.
		s.acknowledge(s.pump.Drop())
		s.snapshot = TerminalSize{Cols: m.Cols, Rows: m.Rows}
	case "size":
		s.pump.Push(Delivered{Kind: "size", Cols: m.Cols, Rows: m.Rows})
	case "ended":
		s.ended = true
	}
}

func (s *TerminalSession) binary(data []byte) {
	d := Delivered{Kind: "bytes", Bytes: data}
	if s.snapshot.Cols != 0 {
		d.Kind, d.Cols, d.Rows = "snapshot", s.snapshot.Cols, s.snapshot.Rows
		s.snapshot = TerminalSize{}
	}
	s.pump.Push(d)
}

type sessionTarget struct{ *TerminalSession }

func (sessionTarget) Ready() bool { return true }

func (s sessionTarget) Apply(d Delivered) {
	switch d.Kind {
	case "snapshot":
		if s.vt != nil {
			s.vt.Free()
		}
		s.vt = s.opts.Ghostty.NewTerminal(TerminalOptions{
			Cols: d.Cols, Rows: d.Rows, Scrollback: 10_000,
			Colors: ptrColors(colorsOfPalette(s.palette)),
		})
		s.vt.Write(d.Bytes)
		s.hold.stop()
		s.full, s.fitAfterSnapshot = true, true
		if s.viewer != nil && s.socket.IsOpen() && s.State() != "connected" {
			s.emit("connected")
		}
	case "size":
		if s.vt != nil && (s.vt.Cols() != d.Cols || s.vt.Rows() != d.Rows) {
			s.vt.Resize(d.Cols, d.Rows)
			s.full = true
		}
	case "bytes":
		if s.vt != nil {
			s.vt.Write(d.Bytes)
		}
	}
}

func (s sessionTarget) Parsed(n int) {
	s.acknowledge(n)
	if s.fitAfterSnapshot {
		s.fitAfterSnapshot = false
		if s.fit() {
			return // The echoed size will draw the first frame.
		}
	}
	s.draw()
}

// Fit follows the visible box measured in cells. A hidden view has no box;
// leave the program's size alone until the view becomes visible again.
func (s *TerminalSession) Fit(cols, rows int) {
	s.post(func() {
		s.box = TerminalSize{Cols: min(cols, TerminalSizeMax), Rows: min(rows, TerminalSizeMax)}
		s.fit()
	})
}

func (s *TerminalSession) fit() bool {
	cols, rows := s.box.Cols, s.box.Rows
	if s.viewer == nil || !s.socket.IsOpen() || s.vt == nil || cols < TerminalSizeMin || rows < TerminalSizeMin {
		return false
	}
	// Only the server's size event belongs in the output pump. A local
	// resize would move bytes awaiting the next frame to the new grid.
	vt := s.viewer.terminal.VT()
	if vt.Cols() == cols && vt.Rows() == rows {
		return false
	}
	s.control(ViewerMessage{Type: "resize", Cols: cols, Rows: rows})
	return true
}

// Theme paints with the derived palette, but sends the page's own colors.
func (s *TerminalSession) Theme(page PageColors) {
	s.post(func() {
		if page == s.opts.Page {
			return
		}
		s.opts.Page = page
		s.palette = NewTerminalPalette(page)
		if s.vt != nil {
			s.vt.SetColors(colorsOfPalette(s.palette))
			s.full = true
			s.frames.schedule()
		}
		s.sendTheme()
	})
}

// Hold renews or releases a selection. Output keeps parsing and earning
// acknowledgements while the selected rows are left untouched.
func (s *TerminalSession) Hold(selected bool) {
	s.post(func() {
		if selected && s.finalCode == 0 && !s.ended {
			s.hold.after(selectionHold)
		} else {
			s.release()
		}
	})
}

func (s *TerminalSession) release() {
	if s.hold.c != nil {
		s.hold.stop()
		s.full = true
		s.frames.schedule()
	}
}

// Scroll moves the viewport by rows (negative towards older output).
func (s *TerminalSession) Scroll(delta int) {
	s.post(func() {
		if s.vt != nil {
			s.release()
			s.vt.Scroll(delta)
			s.full = true
			s.frames.schedule()
		}
	})
}

func (s *TerminalSession) Key(input KeyInput) {
	s.input(func(vt VtTerminal) []byte {
		data, _ := vt.EncodeKey(input)
		return data
	})
}

func (s *TerminalSession) Text(text string) {
	s.input(func(vt VtTerminal) []byte {
		if s.opts.Modifiers != nil {
			if key := StickyKey(text, s.opts.Modifiers()); key != nil {
				if data, ok := vt.EncodeKey(*key); ok {
					return data
				}
			}
		}
		return []byte(text)
	})
}

func (s *TerminalSession) Paste(text string) {
	s.input(func(vt VtTerminal) []byte { return vt.EncodePaste(text) })
}

func (s *TerminalSession) input(encode func(VtTerminal) []byte) {
	if s.State() != "connected" {
		return
	}
	s.post(func() {
		if s.viewer == nil || !s.socket.IsOpen() || s.State() != "connected" {
			return
		}
		data := encode(s.vt)
		if len(data) == 0 || !s.socket.IsOpen() {
			return
		}
		s.release()
		bar := s.vt.Scrollbar()
		if bar.Offset+bar.Length < bar.Total {
			s.vt.ScrollBottom()
			s.full = true
			s.frames.schedule()
		}
		s.viewer.Receive(data, true)
	})
}

func (s *TerminalSession) draw() {
	if s.vt == nil || s.hold.c != nil || s.opts.OnFrame == nil || s.isStopped() {
		return
	}
	frame := s.vt.Frame(s.full)
	if s.full {
		frame.Dirty = "full"
		s.full = false
	}
	s.opts.OnFrame(frame)
}

// One page-side socket per attach attempt. The loop checks identity when a
// delivery runs so late sends from a detached viewer cannot reach a new VT.
type sessionSocket struct {
	session  *TerminalSession
	closed   atomic.Bool
	buffered atomic.Int64
}

func (w *sessionSocket) IsOpen() bool        { return !w.closed.Load() && !w.session.isStopped() }
func (w *sessionSocket) BufferedAmount() int { return int(w.buffered.Load()) }

func (w *sessionSocket) SendText(raw []byte) {
	var m ServerMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		w.Terminate()
		return
	}
	s := w.session
	s.post(func() {
		if w == s.socket {
			s.heard()
			s.message(m)
		}
	})
}

func (w *sessionSocket) SendBinary(raw []byte) {
	// The producer can reuse the source buffer as soon as this method returns.
	data := bytes.Clone(raw)
	w.buffered.Add(int64(len(data)))
	s := w.session
	s.post(func() {
		w.buffered.Add(-int64(len(data)))
		if w == s.socket {
			s.heard()
			s.binary(data)
		}
	})
}

func (w *sessionSocket) Close(code int, reason string) {
	if w.closed.Swap(true) {
		return
	}
	s := w.session
	s.post(func() {
		if w == s.socket {
			s.closed(code, reason)
		}
	})
}

func (w *sessionSocket) Terminate() { w.Close(1006, "") }

// Timers are consumed and reset on the same loop as the pump. A nil channel
// disables its select case, including after cancelling a pending frame.
type sessionAlarm struct {
	timer *time.Timer
	c     <-chan time.Time
}

func (a *sessionAlarm) after(d time.Duration) {
	if a.timer == nil {
		a.timer = time.NewTimer(d)
	} else {
		a.timer.Reset(d)
	}
	a.c = a.timer.C
}

func (a *sessionAlarm) stop() {
	if a.c != nil {
		a.timer.Stop()
		a.c = nil
	}
}

// Only the pump requests a callback. A draw requested for other reasons uses
// the same frame, since Parsed draws after the last slice.
type sessionFrames struct {
	sessionAlarm
	parse func()
}

func (f *sessionFrames) schedule() {
	if f.c == nil {
		f.after(time.Second / 60)
	}
}

func (f *sessionFrames) Request(parse func()) int {
	f.parse = parse
	f.schedule()
	return 1
}

func (f *sessionFrames) Cancel(int) {
	f.parse = nil
	f.stop()
}
