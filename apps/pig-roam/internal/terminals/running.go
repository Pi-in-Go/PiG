package terminals

// One terminal as the server holds it while its row exists: the headless
// terminal following its program's output, its latest output for the agents
// (OutputRing), its viewers, its title/size/colors, and its attachment to the
// machine's kept terminal. Ports apps/p4/plugins/terminals/running.ts.

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// DefaultPageColors are the page colours until a viewer says its own: a dark page's.
var DefaultPageColors = PageColors{Foreground: 0xe6e6e6, Background: 0x141414}

const (
	runningScrollback   = 10_000
	runningRingBytes    = 1024 * 1024
	runningOutputAtMs   = 1000
	runningPendingInput = 64 * 1024
)

// ForegroundJob describes the foreground process of a terminal shell.
type ForegroundJob struct {
	PID  int    `json:"pid"`
	Name string `json:"name,omitempty"`
}

// RemoteTerminal abstracts a live connection to a kept terminal on a machine.
type RemoteTerminal interface {
	KeptID() string
	Write(data []byte)
	Resize(cols, rows int)
	Detach()
	Foreground(ctx context.Context) (*ForegroundJob, error)
	Exited() <-chan TerminalExit
}

// TerminalExit is the completion signal of a RemoteTerminal.
type TerminalExit struct {
	ExitCode *int
	Err      error
}

// Attach describes how an attachment starts: continuing the headless terminal
// or on a fresh one, at the machine's size and output offsets.
type Attach struct {
	Kind     string // "continued" or "fresh"
	From     int
	LiveFrom int
	Cols     int
	Rows     int
}

// ViewerSink is one attached page as a terminal drives it (Viewer).
type ViewerSink interface {
	Output(data []byte)
	Resync()
	Size(cols, rows int)
	End(exitCode *int)
	Gone()
	Restart()
}

// RunningEvents notifies the holder when a terminal's screen changes.
type RunningEvents interface {
	ScreenChanged(running *RunningTerminal)
}

// streamLock is held through each whole step of a terminal's stream: an attachment, an output, a resize, a viewer's
// snapshot, the end and the close. Upstream runs each of them without interruption. Without it a page that attaches
// during output misses or repeats bytes, or waits on a terminal that is gone. It is a channel so that a synctest bubble
// can see a goroutine wait for it. Lock order: stream, then a Viewer's mu, then RunningTerminal's mu; call the holder's
// events and the waiters without it.
type streamLock chan struct{}

func (l streamLock) lock()   { l <- struct{}{} }
func (l streamLock) unlock() { <-l }

// RunningTerminal is one terminal the server holds.
type RunningTerminal struct {
	stream      streamLock
	mu          sync.Mutex
	row         StoredTerminal
	ring        *OutputRing
	viewers     map[ViewerSink]struct{}
	waiters     map[int]func()
	nextWaiter  int
	events      RunningEvents
	ghostty     Ghostty
	vt          VtTerminal
	palette     TerminalPalette
	title       string
	attachment  RemoteTerminal
	liveFrom    int
	next        int
	replaying   bool
	outputAt    base.EpochMs
	outputPause *time.Timer
	outputSince bool
	pending     [][]byte
	pendingSize int
	closed      bool
	farewell    func(ViewerSink) // how the close told its viewers; one that comes later hears the same
	now         func() base.EpochMs
	afterFunc   func(d time.Duration, f func()) *time.Timer
}

// NewRunningTerminal creates a RunningTerminal for row at initial size.
func NewRunningTerminal(row StoredTerminal, size TerminalSize, ghostty Ghostty, events RunningEvents) *RunningTerminal {
	if ghostty == nil {
		ghostty = WazeroGhostty{}
	}
	rt := &RunningTerminal{
		stream:    make(streamLock, 1),
		row:       row,
		ring:      NewOutputRing(runningRingBytes),
		viewers:   make(map[ViewerSink]struct{}),
		waiters:   make(map[int]func()),
		events:    events,
		ghostty:   ghostty,
		palette:   NewTerminalPalette(DefaultPageColors),
		now:       base.EpochNow,
		afterFunc: time.AfterFunc,
	}
	rt.vt = rt.newVT(size.Cols, size.Rows)
	return rt
}

// Row returns a snapshot of the stored terminal metadata.
func (rt *RunningTerminal) Row() StoredTerminal {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.row
}

// SetRow updates the stored terminal metadata.
func (rt *RunningTerminal) SetRow(row StoredTerminal) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.row = row
}

// Ring returns the terminal's output ring.
func (rt *RunningTerminal) Ring() *OutputRing {
	return rt.ring
}

// Reachable reports whether the machine's kept terminal is attached now.
func (rt *RunningTerminal) Reachable() bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.attachment != nil
}

// Attachment returns the current RemoteTerminal if attached.
func (rt *RunningTerminal) Attachment() RemoteTerminal {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.attachment
}

// VT returns the headless VtTerminal.
func (rt *RunningTerminal) VT() VtTerminal {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.vt
}

// Ended reports whether the terminal's program has ended.
func (rt *RunningTerminal) Ended() bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.row.Run.Kind == "ended"
}

// Closed reports whether the server let it go (closed or host stopped).
func (rt *RunningTerminal) Closed() bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.closed
}

// Next returns the offset the next output starts at.
func (rt *RunningTerminal) Next() int {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.next
}

// Screen returns the TerminalScreen state as Terminals.screens publishes it.
func (rt *RunningTerminal) Screen() TerminalScreen {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return TerminalScreen{
		Terminal:  rt.row.Terminal,
		Title:     rt.title,
		Cols:      rt.vt.Cols(),
		Rows:      rt.vt.Rows(),
		Reachable: rt.attachment != nil,
		OutputAt:  rt.outputAt,
	}
}

// UpdateRow changes the stored terminal metadata in one step, so that no concurrent change is undone.
func (rt *RunningTerminal) UpdateRow(change func(*StoredTerminal)) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	change(&rt.row)
}

// Attached attaches the terminal to remote as attach describes. A terminal closed meanwhile lets remote go.
func (rt *RunningTerminal) Attached(remote RemoteTerminal, attach Attach) {
	rt.stream.lock()
	if rt.Closed() {
		rt.stream.unlock()
		remote.Detach()
		return
	}
	var old VtTerminal
	vt := rt.VT()
	if attach.Kind == "fresh" {
		old, vt = vt, rt.newVT(attach.Cols, attach.Rows)
	}
	if cols, rows := vt.Cols(), vt.Rows(); cols != attach.Cols || rows != attach.Rows {
		remote.Resize(cols, rows)
	}
	// Held input goes first: until it is written, new input still joins it.
	rt.mu.Lock()
	for len(rt.pending) > 0 {
		pending := rt.pending
		rt.pending = nil
		rt.pendingSize = 0
		rt.mu.Unlock()
		for _, chunk := range pending {
			remote.Write(chunk)
		}
		rt.mu.Lock()
	}
	rt.attachment = remote
	rt.liveFrom = attach.LiveFrom
	rt.next = attach.From
	rt.vt = vt
	viewers := rt.viewerSliceLocked()
	events := rt.events
	rt.mu.Unlock()

	if old != nil {
		old.Free()
		for _, v := range viewers {
			v.Resync()
		}
	}
	rt.stream.unlock()
	if events != nil {
		events.ScreenChanged(rt)
	}
}

// Detached marks the attachment lost without ending the program.
func (rt *RunningTerminal) Detached() {
	rt.mu.Lock()
	if rt.attachment == nil {
		rt.mu.Unlock()
		return
	}
	rt.attachment = nil
	events := rt.events
	rt.mu.Unlock()
	if events != nil {
		events.ScreenChanged(rt)
	}
}

// Output processes output bytes arriving at absolute offset.
func (rt *RunningTerminal) Output(data []byte, offset int) {
	rt.stream.lock()
	rt.mu.Lock()
	if rt.closed || offset+len(data) <= rt.next {
		rt.mu.Unlock()
		rt.stream.unlock()
		return
	}
	at := offset
	if rt.next > at {
		at = rt.next
	}
	fresh := data[at-offset:]
	rt.next = at + len(fresh)
	replayed := rt.liveFrom - at
	if replayed < 0 {
		replayed = 0
	}
	if replayed > len(fresh) {
		replayed = len(fresh)
	}
	vt := rt.vt
	rt.replaying = true
	rt.mu.Unlock()

	if replayed > 0 {
		vt.Write(fresh[:replayed])
	}

	rt.mu.Lock()
	rt.replaying = false
	rt.mu.Unlock()

	if replayed < len(fresh) {
		vt.Write(fresh[replayed:])
	}

	if at > rt.ring.End() {
		rt.ring.SkipTo(at)
	}
	if ringEnd := rt.ring.End(); rt.next > ringEnd {
		tail := len(fresh) - (rt.next - ringEnd)
		if tail < 0 {
			tail = 0
		}
		rt.ring.Append(fresh[tail:])
	}

	rt.mu.Lock()
	viewers := rt.viewerSliceLocked()
	waiters := rt.waiterSliceLocked()
	events := rt.events
	livePrinted := replayed < len(fresh)
	if livePrinted {
		rt.printedLocked()
	}
	title := vt.Title()
	titleChanged := title != rt.title
	if titleChanged {
		rt.title = title
	}
	rt.mu.Unlock()

	for _, v := range viewers {
		v.Output(fresh)
	}
	rt.stream.unlock()
	if titleChanged && events != nil {
		events.ScreenChanged(rt)
	}
	for _, w := range waiters {
		w()
	}
}

// Write queues or sends input bytes to the attached kept terminal.
func (rt *RunningTerminal) Write(data []byte) {
	rt.mu.Lock()
	if rt.closed || rt.row.Run.Kind == "ended" {
		rt.mu.Unlock()
		return
	}
	att := rt.attachment
	if att != nil {
		rt.mu.Unlock()
		att.Write(data)
		return
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	rt.pending = append(rt.pending, cp)
	rt.pendingSize += len(cp)
	for rt.pendingSize > runningPendingInput && len(rt.pending) > 0 {
		rt.pendingSize -= len(rt.pending[0])
		rt.pending = rt.pending[1:]
	}
	rt.mu.Unlock()
}

// Resize resizes the terminal and notifies attachment and all viewers.
func (rt *RunningTerminal) Resize(cols, rows int) {
	rt.stream.lock()
	rt.mu.Lock()
	if rt.closed || (rt.vt.Cols() == cols && rt.vt.Rows() == rows) {
		rt.mu.Unlock()
		rt.stream.unlock()
		return
	}
	vt := rt.vt
	att := rt.attachment
	viewers := rt.viewerSliceLocked()
	events := rt.events
	rt.mu.Unlock()

	vt.Resize(cols, rows)
	if att != nil {
		att.Resize(cols, rows)
	}
	for _, v := range viewers {
		v.Size(cols, rows)
	}
	rt.stream.unlock()
	if events != nil {
		events.ScreenChanged(rt)
	}
}

// Theme applies a viewer's page colours and notifies mode-2031 programs on scheme changes.
func (rt *RunningTerminal) Theme(page PageColors) {
	rt.stream.lock()
	defer rt.stream.unlock()
	rt.mu.Lock()
	if rt.closed {
		rt.mu.Unlock()
		return
	}
	before := rt.palette.Scheme
	rt.palette = NewTerminalPalette(page)
	colors := colorsOfPalette(rt.palette)
	vt := rt.vt
	scheme := rt.palette.Scheme
	rt.mu.Unlock()

	vt.SetColors(colors)
	if before != scheme && vt.Mode(2031, false) {
		code := 2
		if scheme == SchemeDark {
			code = 1
		}
		rt.Write([]byte(fmt.Sprintf("\x1b[?997;%dn", code)))
	}
}

// attach shows a viewer the screen and registers it in one step of the stream, so that its live output starts where its
// snapshot ends. A viewer that comes after the end or the close hears of it at once.
func (rt *RunningTerminal) attach(viewer ViewerSink) {
	rt.stream.lock()
	defer rt.stream.unlock()
	rt.mu.Lock()
	farewell, run := rt.farewell, rt.row.Run
	rt.mu.Unlock()
	if farewell != nil {
		farewell(viewer)
		return
	}
	viewer.Resync()
	if run.Kind == "ended" {
		viewer.End(run.ExitCode)
		return
	}
	rt.AddViewer(viewer)
}

// resync shows an attached viewer the screen again, between two outputs.
func (rt *RunningTerminal) resync(viewer ViewerSink) {
	rt.stream.lock()
	defer rt.stream.unlock()
	if !rt.Closed() {
		viewer.Resync()
	}
}

// AddViewer registers a viewer.
func (rt *RunningTerminal) AddViewer(viewer ViewerSink) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.closed {
		return
	}
	rt.viewers[viewer] = struct{}{}
}

// RemoveViewer unregisters a viewer.
func (rt *RunningTerminal) RemoveViewer(viewer ViewerSink) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	delete(rt.viewers, viewer)
}

// End marks the program as ended with exitCode and notifies viewers and waiters.
func (rt *RunningTerminal) End(exitCode *int, row StoredTerminal) {
	rt.end(exitCode, func(current *StoredTerminal) { *current = row })
}

func (rt *RunningTerminal) end(exitCode *int, change func(*StoredTerminal)) {
	rt.stream.lock()
	rt.mu.Lock()
	change(&rt.row)
	rt.attachment = nil
	viewers := rt.viewerSliceLocked()
	rt.viewers = make(map[ViewerSink]struct{})
	waiters := rt.waiterSliceLocked()
	events := rt.events
	rt.mu.Unlock()

	for _, v := range viewers {
		v.End(exitCode)
	}
	rt.stream.unlock()
	if events != nil {
		events.ScreenChanged(rt)
	}
	for _, w := range waiters {
		w()
	}
}

// Watch registers waiter to be called on output, end, and close until the returned function is called.
func (rt *RunningTerminal) Watch(waiter func()) func() {
	rt.mu.Lock()
	id := rt.nextWaiter
	rt.nextWaiter++
	rt.waiters[id] = waiter
	rt.mu.Unlock()
	return func() {
		rt.mu.Lock()
		delete(rt.waiters, id)
		rt.mu.Unlock()
	}
}

// Close closes the terminal (its row removed), notifying viewers with Gone.
func (rt *RunningTerminal) Close() {
	rt.let(func(v ViewerSink) { v.Gone() })
}

// Release lets the terminal go while it lives on (host stop/reload), notifying viewers with Restart.
func (rt *RunningTerminal) Release() {
	rt.let(func(v ViewerSink) { v.Restart() })
}

func (rt *RunningTerminal) let(tell func(ViewerSink)) {
	rt.stream.lock()
	rt.mu.Lock()
	if rt.closed {
		rt.mu.Unlock()
		rt.stream.unlock()
		return
	}
	rt.closed = true
	rt.farewell = tell
	attachment := rt.attachment
	rt.attachment = nil
	if rt.outputPause != nil {
		rt.outputPause.Stop()
		rt.outputPause = nil
	}
	viewers := rt.viewerSliceLocked()
	rt.viewers = make(map[ViewerSink]struct{})
	waiters := rt.waiterSliceLocked()
	vt := rt.vt
	rt.mu.Unlock()

	for _, v := range viewers {
		tell(v)
	}
	vt.Free()
	rt.stream.unlock()
	if attachment != nil {
		attachment.Detach()
	}
	for _, w := range waiters {
		w()
	}
}

func (rt *RunningTerminal) printedLocked() {
	rt.outputSince = true
	if rt.outputPause != nil {
		return
	}
	rt.outputSince = false
	rt.outputAt = rt.now()
	events := rt.events
	if events != nil {
		go events.ScreenChanged(rt)
	}
	rt.outputPause = rt.afterFunc(runningOutputAtMs*time.Millisecond, func() {
		rt.mu.Lock()
		rt.outputPause = nil
		again := rt.outputSince && !rt.closed
		if again {
			rt.printedLocked()
		}
		rt.mu.Unlock()
	})
}

func (rt *RunningTerminal) viewerSliceLocked() []ViewerSink {
	out := make([]ViewerSink, 0, len(rt.viewers))
	for v := range rt.viewers {
		out = append(out, v)
	}
	return out
}

func (rt *RunningTerminal) waiterSliceLocked() []func() {
	out := make([]func(), 0, len(rt.waiters))
	for _, w := range rt.waiters {
		out = append(out, w)
	}
	return out
}

func (rt *RunningTerminal) newVT(cols, rows int) VtTerminal {
	return rt.ghostty.NewTerminal(TerminalOptions{
		Cols:       cols,
		Rows:       rows,
		Scrollback: runningScrollback,
		Colors:     ptrColors(colorsOfPalette(rt.palette)),
		ColorScheme: func() string {
			rt.mu.Lock()
			defer rt.mu.Unlock()
			return string(rt.palette.Scheme)
		},
		OnReply: func(data []byte) {
			rt.mu.Lock()
			replaying := rt.replaying
			att := rt.attachment
			rt.mu.Unlock()
			if !replaying && att != nil {
				att.Write(data)
			}
		},
	})
}

func colorsOfPalette(p TerminalPalette) Colors {
	cursor := p.Cursor
	ansi := make([]int, len(p.Ansi))
	copy(ansi, p.Ansi)
	return Colors{
		Foreground: p.Foreground,
		Background: p.Background,
		Cursor:     &cursor,
		Palette:    ansi,
	}
}

func ptrColors(c Colors) *Colors { return &c }
