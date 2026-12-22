package server

import (
	"errors"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/terminals"
	"github.com/gorilla/websocket"
)

// The classic workbench requests format=cells on the existing, ticketed
// socket. Skins with their own terminal emulator still use the byte stream.
// A local PTY has exactly one viewer, so its query responder and renderer can
// share one VT instead of replaying output into a second attach replica.
type cellStream struct {
	ts     *terminalSession
	conn   *websocket.Conn
	resize chan cellResize
	done   chan struct{}
}

type cellResize struct {
	cols, rows int
	result     chan error
}

func newCellStream(ts *terminalSession, conn *websocket.Conn) *cellStream {
	return &cellStream{ts, conn, make(chan cellResize), make(chan struct{})}
}

func (ts *terminalSession) resize(cols, rows int) error {
	ts.mu.Lock()
	c := ts.cells
	if c == nil {
		defer ts.mu.Unlock()
		return ts.resizeLocked(cols, rows)
	}
	ts.mu.Unlock()
	req := cellResize{cols, rows, make(chan error, 1)}
	select {
	case c.resize <- req:
		return <-req.result
	case <-c.done:
		return errors.New("terminal closed")
	}
}

func (ts *terminalSession) resizeLocked(cols, rows int) error {
	if ts.closed || (ts.cells != nil && (cols > 300 || rows > 120)) {
		return errors.New("invalid terminal resize")
	}
	if err := ts.pty.Resize(cols, rows); err != nil {
		return err
	}
	ts.info.Cols, ts.info.Rows = cols, rows
	return nil
}

func (c *cellStream) resizeBoth(vt terminals.VtTerminal, cols, rows int) error {
	c.ts.mu.Lock()
	err := c.ts.resizeLocked(cols, rows)
	c.ts.mu.Unlock()
	if err == nil {
		vt.Resize(cols, rows)
		return vt.Err()
	}
	return err
}

func (c *cellStream) size() (int, int) {
	c.ts.mu.Lock()
	defer c.ts.mu.Unlock()
	return c.ts.info.Cols, c.ts.info.Rows
}

type cellInput struct {
	Type              string
	Cols, Rows, Delta int
	Key               terminals.KeyInput
	Mouse             terminals.MouseInput
	Text, Scheme      string
	Deleted           int
	Hold              bool
}

type cellFrame struct {
	terminals.Frame
	Title           string
	Scrollbar       terminals.Scrollbar
	MouseTracking   bool
	AlternateScroll bool
}

// An input-method correction replaces a suffix with text or a modified key.
// Queue it as one PTY write, never as paste or as one write per deletion.
func (msg *cellInput) encodeEdit(vt terminals.VtTerminal) []byte {
	if msg.Deleted < 0 || msg.Deleted > 4096 {
		return nil
	}
	var key []byte
	text := msg.Text
	if msg.Type == "key" {
		var ok bool
		key, ok = vt.EncodeKey(msg.Key)
		if !ok {
			return nil
		}
		text = ""
	}
	if msg.Deleted == 0 {
		if key != nil {
			return key
		}
		return []byte(text)
	}
	backspace, ok := vt.EncodeKey(terminals.KeyInput{Code: "Backspace", Key: "Backspace"})
	if !ok {
		return nil
	}
	b := make([]byte, 0, len(backspace)*msg.Deleted+len(text)+len(key))
	for range msg.Deleted {
		b = append(b, backspace...)
	}
	b = append(b, key...)
	return append(b, text...)
}

// The classic workbench's text and background tokens. Solve each ANSI
// palette once; the VT copies these colors into its own state.
var cellColors = sync.OnceValue(func() map[string]*terminals.Colors {
	colors := func(fg, bg int) *terminals.Colors {
		p := terminals.NewTerminalPalette(terminals.PageColors{Foreground: fg, Background: bg})
		return &terminals.Colors{Foreground: p.Foreground, Background: p.Background, Cursor: &p.Cursor, Palette: p.Ansi}
	}
	return map[string]*terminals.Colors{
		terminals.ColorSchemeDark:  colors(0xe8f4f0, 0x101c1a),
		terminals.ColorSchemeLight: colors(0x18302c, 0xffffff),
	}
})

func cellSchemeReport(vt terminals.VtTerminal, scheme string) []byte {
	if !vt.Mode(2031, false) {
		return nil
	}
	if scheme == terminals.ColorSchemeDark {
		return []byte("\x1b[?997;1n")
	}
	return []byte("\x1b[?997;2n")
}

func (c *cellStream) run() {
	defer close(c.done)
	cols, rows := c.size()
	if cols > 300 || rows > 120 {
		return
	}
	// Both reads and PTY writes may block. Keep one owner of VT state and
	// WebSocket writes. Bound pending input, including program-generated
	// replies, so a non-reading program cannot stall or exhaust the server.
	done := make(chan struct{})
	out := make(chan []byte)
	input := make(chan cellInput)
	writes := make(chan []byte, 32)
	var pumps sync.WaitGroup
	defer func() { close(done); c.ts.close(); pumps.Wait() }()
	pumps.Go(func() {
		defer close(out)
		for {
			b := make([]byte, 16384)
			n, err := c.ts.pty.Read(b)
			if n > 0 {
				select {
				case out <- b[:n]:
				case <-done:
					return
				}
			}
			if err != nil {
				return
			}
		}
	})
	pumps.Go(func() {
		defer close(input)
		for {
			var msg cellInput
			if c.conn.ReadJSON(&msg) != nil {
				return
			}
			select {
			case input <- msg:
			case <-done:
				return
			}
		}
	})
	pumps.Go(func() {
		for {
			select {
			case b := <-writes:
				if _, err := c.ts.pty.Write(b); err != nil {
					c.conn.Close()
					return
				}
			case <-done:
				return
			}
		}
	})
	overflow := false
	send := func(data []byte) {
		if len(data) == 0 {
			return
		}
		select {
		case writes <- data:
		default:
			overflow = true
		}
	}
	// One PTY read can contain hundreds of cursor/color queries. Queue
	// a single ordered reply batch, not a queue slot per query.
	var replies []byte
	reply := func(data []byte) {
		if len(replies)+len(data) > maxTerminalWSReadBytes {
			overflow = true
			return
		}
		replies = append(replies, data...)
	}
	scheme := terminals.ColorSchemeDark
	vt := (terminals.WazeroGhostty{}).NewTerminal(terminals.TerminalOptions{
		Cols: cols, Rows: rows, Scrollback: 10000, OnReply: reply,
		ColorScheme: func() string { return scheme },
		Colors:      cellColors()[scheme],
	})
	defer vt.Free()
	// Coalesce bursts into one frame. An idle terminal has no timer running.
	timer := time.NewTimer(0)
	defer timer.Stop()
	pending, full, held := true, true, false
	for !overflow && vt.Err() == nil {
		select {
		case data, ok := <-out:
			if !ok {
				if pending {
					c.draw(vt, full)
				}
				return
			}
			vt.Write(data)
			send(replies)
			replies = nil
		case req := <-c.resize:
			err := c.resizeBoth(vt, req.cols, req.rows)
			req.result <- err
			if err != nil {
				continue
			}
			full = true
		case msg, ok := <-input:
			if !ok {
				return
			}
			switch msg.Type {
			case "resize":
				if c.resizeBoth(vt, msg.Cols, msg.Rows) != nil {
					continue
				}
				full = true
			case "scroll":
				vt.Scroll(msg.Delta)
			case "key", "text":
				b := msg.encodeEdit(vt)
				if len(b) == 0 {
					continue
				}
				vt.ScrollBottom()
				send(b)
			case "mouse":
				send(terminals.EncodeMouse(vt, msg.Mouse))
				continue // Only the program's response can change the screen.
			case "theme":
				colors := cellColors()[msg.Scheme]
				if colors == nil || msg.Scheme == scheme {
					continue
				}
				scheme = msg.Scheme
				vt.SetColors(*colors)
				send(cellSchemeReport(vt, scheme))
				full = true
			case "hold":
				// Keep consuming output and answering VT queries during
				// selection, but leave the selected rows untouched.
				if held == msg.Hold {
					continue
				}
				held = msg.Hold
				if held {
					timer.Stop()
					pending = false
					continue
				}
				full = true
			case "paste":
				vt.ScrollBottom()
				send(vt.EncodePaste(msg.Text))
			default:
				return
			}
		case <-timer.C:
			if c.draw(vt, full) != nil {
				return
			}
			pending, full = false, false
			continue
		}
		if !held && !pending {
			timer.Reset(time.Second / 60)
			pending = true
		}
	}
}

func (c *cellStream) draw(vt terminals.VtTerminal, full bool) error {
	frame := cellFrame{
		Frame:           vt.Frame(full),
		Title:           vt.Title(),
		Scrollbar:       vt.Scrollbar(),
		MouseTracking:   terminals.UsesWazero(vt) && vt.MouseTracking(),
		AlternateScroll: vt.AlternateScreen() && vt.Mode(1007, false),
	}
	if full {
		frame.Dirty = "full"
	}
	if err := vt.Err(); err != nil {
		return err
	}
	c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return c.conn.WriteJSON(frame)
}
