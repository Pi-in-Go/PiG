package codingagent

// pig additive (D19): Pi's extensions run in its process and hold its Terminal. PiG's Node extensions run in a process of their own, so the host keeps the tty, its one reader and its one decoder, and serves the extension that stopped the TUI (SuspendExtensionTerminal) through these methods.

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Pi-in-Go/PiG/tui"
)

type extensionTerminalState struct {
	// held: an extension stopped the TUI and has not given it back.
	held atomic.Bool
	// mu orders input against a give-back: input and typeAhead are used under it, so no sequence is on its way to the owner once input is cleared, and held is cleared with typeAhead filled.
	mu sync.Mutex
	// input takes every framed input sequence while the owner's terminal is started; nil otherwise. An empty sequence only carries the keyboard protocol state. A non-nil result means the owner is behind: the reader reads on once it closes.
	input func(data string) <-chan struct{}
	// typeAhead is what was typed for an owner and never taken: the reader hands it on before anything else.
	typeAhead []string
	// kitty is the Kitty protocol state the owner was last told.
	kitty atomic.Bool
	// resize is the owner's, non-nil while its terminal is started. Owner loop only.
	resize func(columns, rows int)
	// pushedAlt: raw mode was entered with the alternate screen shown, so the host's Kitty push is on that screen's stack. Written on the owner loop.
	pushedAlt atomic.Bool
	// screenMu is held by a write of the owner, by the take-back that ends them and while onExtensionScreen has another screen shown, so no write lands there.
	screenMu sync.Mutex
	// startMu is held by the owner loop while it takes or starts the terminal for a handoff.
	startMu sync.Mutex
	// ending: a signal's or a crash's exit is restoring the terminal, which nothing of the handoff touches again.
	ending atomic.Bool
	// modes are what the owner's writes left on, which the take-back undoes.
	modes extensionTerminalModes
	// keys handle what a listener's verdict passed on after the extension took the terminal. Owner loop only.
	keys []func()
	// replaying counts the give-backs whose keys still wait for their tui.start() to be answered; nothing newer is routed meanwhile.
	replaying atomic.Int32
	// drainCancel ends a drainInput in progress. Owner loop only.
	drainCancel context.CancelFunc
}

// lockStart holds an exit off while the caller takes or starts the terminal for a handoff. Once an exit has begun it reports false and holds nothing.
func (s *extensionTerminalState) lockStart() (unlock func(), ok bool) {
	s.startMu.Lock()
	if s.ending.Load() {
		s.startMu.Unlock()
		return nil, false
	}
	return s.startMu.Unlock, true
}

// end leaves the terminal to an exit that restores it, while the owner loop and the extension go on: no start, screen switch or write of the handoff begins
// after it. It waits for nothing, so the exit of a failed write can call it from inside that write.
func (s *extensionTerminalState) end() { s.ending.Store(true) }

// waitEnded waits, after end, for the start, screen switch or write in progress, at most bound: one that does not finish must not hold the exit. Only a
// goroutine that is in none of them may call it.
func (s *extensionTerminalState) waitEnded(bound time.Duration) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.startMu.Lock()
		defer s.startMu.Unlock()
		s.screenMu.Lock()
		defer s.screenMu.Unlock()
	}()
	select {
	case <-done:
	case <-time.After(bound):
	}
}

// terminalInputClaim is what the reader does with its next sequence.
type terminalInputClaim struct {
	// next is the sequence to route: the reader's own, or, with earlier set, one an owner never took, which precedes it. followed: more follows an earlier one. next is nil when there is nothing to route.
	next              []byte
	earlier, followed bool
	// taken: the owner's started terminal has next; full is non-nil while that owner is behind.
	taken bool
	full  <-chan struct{}
	// stopped: an extension holds the terminal and has not started it, so the input waits for the next reader, as Pi's stays unread on stdin.
	stopped bool
}

// claim gives the owner's started terminal the next sequence, or says why the caller routes or keeps it. A nil chunk asks for the untaken input alone. An untaken sequence that the caller is to route leaves the queue with the claim, so a give-back meanwhile neither drops it nor hands it out again; unclaim puts back one the caller could not route.
func (s *extensionTerminalState) claim(chunk []byte) terminalInputClaim {
	s.mu.Lock()
	defer s.mu.Unlock()
	claim := terminalInputClaim{next: chunk, earlier: len(s.typeAhead) > 0}
	if claim.earlier {
		claim.next, claim.followed = []byte(s.typeAhead[0]), len(s.typeAhead) > 1 || chunk != nil
	}
	switch {
	case claim.next == nil:
	case s.input != nil:
		claim.taken, claim.full = true, s.input(string(claim.next))
		if claim.earlier {
			s.typeAhead = s.typeAhead[1:]
		}
	case s.held.Load() || s.replaying.Load() > 0:
		claim.stopped = true
	case claim.earlier:
		s.typeAhead = s.typeAhead[1:]
	}
	return claim
}

// unclaim puts an untaken sequence the caller could not route back at the head of the queue.
func (s *extensionTerminalState) unclaim(claim terminalInputClaim) {
	if !claim.earlier {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.typeAhead = append([]string{string(claim.next)}, s.typeAhead...)
}

// toOwner gives data to the owner's started terminal and reports whether there is one.
func (s *extensionTerminalState) toOwner(data string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.input == nil {
		return false
	}
	s.input(data)
	return true
}

func (s *extensionTerminalState) setInput(input func(data string) <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.input = input
}

// extensionTerminalModeReset turns off what an owner may have left on: an unfinished control string (ST), synchronized output, every mouse and focus mode, color scheme reports (the renderer's start asks for them again), autowrap off, modifyOtherKeys, bracketed paste and the hidden cursor. Each is harmless when it is off already, and the renderer's start sets the ones it uses again.
const extensionTerminalModeReset = "\x1b\\\x1b[?2026l" +
	"\x1b[?9l\x1b[?1000l\x1b[?1001l\x1b[?1002l\x1b[?1003l\x1b[?1004l\x1b[?1005l\x1b[?1006l\x1b[?1015l\x1b[?1016l\x1b[?2031l" +
	"\x1b[?7h\x1b[>4;0m\x1b[?2004l\x1b[?25h"

// extensionTerminalModes follows the alternate screen and the Kitty keyboard stacks through the owner's writes. It reads them as one stream, as the terminal does, so a sequence split across writes or setting several modes counts.
type extensionTerminalModes struct {
	mu        sync.Mutex
	csi       csiScan
	altScreen bool
	// kittyPushes is what the owner pushed and did not pop, on the main screen and on the alternate screen: the terminal keeps a stack for each. The host's own push is popped by the raw mode restore, so it is not counted.
	kittyPushes [2]int
}

// csiScan is as much of a CSI sequence as the writes have reached. It is a scan of our own because nothing else in the pig binary links ansi.Parser.
type csiScan struct {
	// state is 0 outside a sequence, ESC after its ESC, '[' after CSI, ';' among the parameters and ' ' after an intermediate.
	state, prefix byte
	param, first  int
	// ended: first is set. alternate: a parameter names an alternate screen mode.
	ended, alternate bool
}

func (c *csiScan) endParam() {
	if !c.ended {
		c.first, c.ended = c.param, true
	}
	c.alternate = c.alternate || c.param == 47 || c.param == 1047 || c.param == 1049
	c.param = 0
}

func (s *extensionTerminalModes) note(data string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := &s.csi
	for i := range len(data) {
		switch b := data[i]; {
		case b == 0x1b:
			*c = csiScan{state: b}
		// CAN and SUB cancel a sequence.
		case b == 0x18 || b == 0x1a || b >= 0x80:
			c.state = 0
		// Outside a sequence, or a control the terminal executes inside one.
		case c.state == 0 || b < 0x20 || b == 0x7f:
		case c.state == 0x1b:
			c.state = 0
			if b == '[' {
				c.state = b
			}
		case b >= 0x40:
			c.endParam()
			s.dispatch(b)
			c.state = 0
		case b < '0':
			c.state = ' '
		// A parameter after an intermediate spoils the sequence.
		case c.state == ' ':
			c.state = 0
		default:
			switch {
			case b <= '9':
				c.param = min(10*c.param+int(b-'0'), 1<<16)
			case b == ':' || b == ';':
				c.endParam()
			case c.state == '[':
				c.prefix = b
			}
			c.state = ';'
		}
	}
}

// dispatch applies the sequence that final ends. It runs inside note, under mu.
func (s *extensionTerminalModes) dispatch(final byte) {
	switch prefix := s.csi.prefix; {
	case prefix == '?' && (final == 'h' || final == 'l') && s.csi.alternate:
		s.altScreen = final == 'h'
	case prefix == '>' && final == 'u':
		s.kittyPushes[s.screen()]++
	case prefix == '<' && final == 'u':
		s.kittyPushes[s.screen()] = max(0, s.kittyPushes[s.screen()]-max(1, s.csi.first))
	}
}

// alternateShown reports whether the owner's writes left the alternate screen shown.
func (s *extensionTerminalModes) alternateShown() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.altScreen
}

// screen indexes kittyPushes with the screen that is shown.
func (s *extensionTerminalModes) screen() int {
	if s.altScreen {
		return 1
	}
	return 0
}

// takeBack returns what undoes the modes left on and forgets them. hostReset, when set, takes the pop of the host's own Kitty push, which is on the alternate screen's stack.
func (s *extensionTerminalModes) takeBack(hostReset func() string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	host := ""
	if hostReset != nil {
		host = hostReset()
	}
	reset := extensionTerminalModeReset
	pop := func(entries int) {
		if entries > 0 {
			reset += "\x1b[<" + strconv.Itoa(entries) + "u"
		}
	}
	// The alternate screen's stack pops while it is shown, the main screen's after it is left.
	if (s.kittyPushes[1] > 0 || host != "") && !s.altScreen {
		reset += "\x1b[?1049h"
		s.altScreen = true
	}
	if s.altScreen {
		pop(s.kittyPushes[1])
		reset += host + "\x1b[?1049l\x1b[?25h"
	}
	pop(s.kittyPushes[0])
	s.csi, s.altScreen, s.kittyPushes = csiScan{}, false, [2]int{}
	return reset
}

// StartExtensionTerminal is the owner's terminal.start(): the host enters raw mode as ProcessTerminal.start does and its reader and decoder hand every sequence to onInput, with the keyboard protocol state it was decoded under. When onInput returns a channel, the reader reads on once it closes. A second start replaces the callbacks. It returns the terminal's size.
func (u *ExtUIContext) StartExtensionTerminal(ctx context.Context, onInput func(data string, kittyProtocolActive bool) <-chan struct{}, onResize func(columns, rows int)) (columns, rows int, err error) {
	m := u.m
	err = m.runOnMainAndWait(ctx, func() error {
		state := &m.extensionTerminal
		unlock, ok := state.lockStart()
		if !ok {
			return errors.New("terminal unavailable: PiG is exiting")
		}
		defer unlock()
		if !state.held.Load() {
			return errors.New("terminal is not handed off")
		}
		if state.resize == nil {
			// Raw mode starts with the protocol off, here and in the owner.
			state.kitty.Store(false)
			state.pushedAlt.Store(state.modes.alternateShown())
			restore, drain, err := m.startTerminal(false)
			if err != nil {
				m.exitIfDeadTerminal(err)
				return err
			}
			m.rawRestore, m.rawDrain = restore, drain
		}
		state.resize = onResize
		state.setInput(func(data string) <-chan struct{} {
			active := tui.IsKittyProtocolActive()
			state.kitty.Store(active)
			return onInput(data, active)
		})
		m.wakeInputRoute()
		// Type-ahead the loop held while nothing read the terminal is the owner's.
		if held := m.externalEditorInput; held != nil {
			m.externalEditorInput = nil
			held()
		}
		if m.inputReader != nil {
			m.inputReader.resume()
		}
		terminal := m.tuiInst.Terminal()
		columns, rows = terminal.Columns(), terminal.Rows()
		return nil
	})
	return columns, rows, err
}

// StopExtensionTerminal is the owner's terminal.stop(): the reader pauses and the mode is restored. The owner keeps the screen.
func (u *ExtUIContext) StopExtensionTerminal(ctx context.Context) error {
	err := u.m.runOnMainAndWait(ctx, func() error {
		u.m.stopExtensionTerminal()
		return nil
	})
	// A quit leaves the owner loop after it took the terminal back; Pi's stop() does not throw then.
	if err != nil && !u.m.extensionTerminal.held.Load() {
		return nil
	}
	return err
}

// RestoreExtensionTerminal is the owner's terminal.restoreOnExit(): before, the terminal's mode resets and after are written. The terminal stays started.
func (u *ExtUIContext) RestoreExtensionTerminal(ctx context.Context, before, after string) error {
	m := u.m
	return m.runOnMainAndWait(ctx, func() error {
		if m.extensionTerminal.resize == nil {
			return nil
		}
		u.WriteHandedOffTerminal(before)
		m.onExtensionScreen(m.extensionTerminal.pushedAlt.Load(), tui.WriteTerminalModeResets)
		u.WriteHandedOffTerminal(after)
		m.publishExtensionKeyboard()
		return nil
	})
}

// DrainExtensionTerminal is the owner's terminal.drainInput(): the keyboard protocol goes off and pending input is discarded, off the owner loop.
func (u *ExtUIContext) DrainExtensionTerminal(ctx context.Context, maxWait, idleWait time.Duration) error {
	m := u.m
	var reader *interactiveTerminalReader
	var pushedAlt bool
	drain, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := m.runOnMainAndWait(ctx, func() error {
		if m.extensionTerminal.resize != nil && m.inputReader != nil {
			reader, pushedAlt = m.inputReader, m.extensionTerminal.pushedAlt.Load()
			m.extensionTerminal.drainCancel = cancel
			reader.pause()
		}
		return nil
	}); err != nil || reader == nil {
		return err
	}
	// Only the pop depends on the screen; the drain that follows finds it done and lasts as long as the owner keeps writing.
	m.onExtensionScreen(pushedAlt, reader.terminal.DisableKeyboardProtocol)
	var drainErr error
	// Pi's loop ends at once when either wait is not positive and discards nothing (terminal.js drainInput); DrainInputContext takes 0 for its default.
	if maxWait > 0 && idleWait > 0 {
		drainErr = reader.terminal.DrainInputContext(drain, maxWait, idleWait)
	}
	// The reader comes back even when the call that drained was cancelled meanwhile.
	return errors.Join(drainErr, m.runOnMainAndWait(context.WithoutCancel(ctx), func() error {
		if m.extensionTerminal.resize != nil {
			m.publishExtensionKeyboard()
			reader.resume()
		}
		return nil
	}))
}

// WriteHandedOffTerminal is terminal.write of the takeover that stopped the TUI. The renderer is stopped, so it goes out now, ahead of the next call of its
// connection. The take-back holds the same lock, so nothing of an owner follows it, not to PiG's screen and not to the shell after a quit.
func (u *ExtUIContext) WriteHandedOffTerminal(data string) {
	if u == nil || u.m == nil {
		return
	}
	state := &u.m.extensionTerminal
	state.screenMu.Lock()
	defer state.screenMu.Unlock()
	if state.held.Load() && !state.ending.Load() {
		state.modes.note(data)
		u.m.writeDirectOutsideStop(data)
	}
}

// SetExtensionProgramStatus is the owner's terminal.setProgramStatus(): the process terminal keeps the latest status and writes it once the terminal has confirmed it supports OSC 7501.
func (u *ExtUIContext) SetExtensionProgramStatus(status tui.ProgramStatus) {
	if u == nil || u.m == nil {
		return
	}
	u.m.writeOutsideStop(func() { tui.SetTerminalProgramStatus(status) })
}

// publishExtensionKeyboard tells the owner of a started terminal that the Kitty protocol state changed: the decoder consumes the terminal's replies, so no input says so by itself.
func (m *InteractiveMode) publishExtensionKeyboard() {
	state := &m.extensionTerminal
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.input != nil && state.kitty.Load() != tui.IsKittyProtocolActive() {
		state.input("")
	}
}

// stopExtensionTerminal runs on the owner loop. It does nothing unless the owner's terminal is started.
func (m *InteractiveMode) stopExtensionTerminal() {
	state := &m.extensionTerminal
	if state.resize == nil {
		return
	}
	state.resize = nil
	state.setInput(nil)
	// A reader waiting for the owner to catch up looks again.
	m.wakeInputRoute()
	if state.drainCancel != nil {
		state.drainCancel()
		state.drainCancel = nil
	}
	if m.inputReader != nil {
		m.inputReader.pause()
	}
	if m.rawRestore != nil {
		m.onExtensionScreen(state.pushedAlt.Load(), m.rawRestore)
		m.rawRestore = nil
		m.rawDrain = nil
	}
}

// onExtensionScreen runs fn, which pops or pushes the host's Kitty flags, with the screen of that push shown: the terminal keeps a stack for each, and the owner may have switched since. Mode 47 switches and switches back without clearing a screen or moving the cursor. fn is brief and writes nothing through WriteExtensionTerminal.
func (m *InteractiveMode) onExtensionScreen(alternate bool, fn func()) {
	m.extensionTerminal.screenMu.Lock()
	defer m.extensionTerminal.screenMu.Unlock()
	// The exit's restore pops the flags itself; a switch begun now could lose its way back to that restore.
	if m.extensionTerminal.ending.Load() {
		return
	}
	if m.extensionTerminal.modes.alternateShown() == alternate {
		fn()
		return
	}
	show, back := "\x1b[?47h", "\x1b[?47l"
	if !alternate {
		show, back = back, show
	}
	m.writeDirectOutsideStop(show)
	defer m.writeDirectOutsideStop(back)
	fn()
}

// replayKeptKeys handles the keys kept during a handoff, on the owner loop and ahead of anything the reader read later, which it held back meanwhile.
func (m *InteractiveMode) replayKeptKeys(keys []func()) {
	m.extensionTerminal.replaying.Add(-1)
	m.wakeInputRoute()
	if m.tuiTornDown {
		return
	}
	for _, key := range keys {
		key()
	}
}

// reclaimExtensionTerminal takes the terminal back from its owner on the owner loop and undoes the modes the owner left on, whether or not it left them cleanly. untaken, when set, is asked once nothing more goes to the owner for what was typed for it and it never took.
func (m *InteractiveMode) reclaimExtensionTerminal(untaken func() []string) {
	state := &m.extensionTerminal
	if !state.held.Load() {
		return
	}
	m.stopExtensionTerminal()
	var typeAhead []string
	if untaken != nil {
		typeAhead = untaken()
	}
	state.screenMu.Lock()
	defer state.screenMu.Unlock()
	state.mu.Lock()
	// What an owner was given left the head of the queue, so what it never took precedes what is still there.
	state.typeAhead = append(typeAhead, state.typeAhead...)
	state.held.Store(false)
	state.mu.Unlock()
	m.wakeInputRoute()
	tui.SetExitRestoreResets(nil)
	m.writeDirectOutsideStop(state.modes.takeBack(nil))
}
