package terminals

// One page attached to a terminal through the attach socket (socket_protocol.go):
// the screen first (a snapshot), then live output under flow control, the page's
// input, acknowledgements, resizes, and colors. Ports apps/p4/plugins/terminals/viewer.ts.

import (
	"encoding/json"
	"sync"
	"time"
)

// maxViewerBacklog is the max unsent buffered bytes before cutting off a stalled socket.
const maxViewerBacklog = 8 * 1024 * 1024

// WebSocketHandle abstracts a WebSocket connection for Viewer.
type WebSocketHandle interface {
	IsOpen() bool
	BufferedAmount() int
	SendText(data []byte)
	SendBinary(data []byte)
	Close(code int, reason string)
	Terminate()
}

// Viewer bridges one WebSocketHandle to a RunningTerminal.
type Viewer struct {
	mu          sync.Mutex
	socket      WebSocketHandle
	terminal    *RunningTerminal
	sent        int
	acked       int
	snapshotEnd int
	behind      bool
	stopped     bool
	stopPing    chan struct{}
	pingDone    chan struct{}
}

// NewViewer creates a Viewer for socket and terminal.
func NewViewer(socket WebSocketHandle, terminal *RunningTerminal) *Viewer {
	return &Viewer{
		socket:   socket,
		terminal: terminal,
	}
}

// Start sends the initial screen snapshot, attaches to terminal (or ends immediately
// if already ended), and starts keepalive pings.
func (v *Viewer) Start() {
	v.Resync()
	row := v.terminal.Row()
	if row.Run.Kind == "ended" {
		v.End(row.Run.ExitCode)
		return
	}
	v.terminal.AddViewer(v)

	v.mu.Lock()
	if !v.stopped {
		stop := make(chan struct{})
		done := make(chan struct{})
		v.stopPing = stop
		v.pingDone = done
		go v.pingLoop(stop, done)
	}
	v.mu.Unlock()
}

func (v *Viewer) pingLoop(stop chan struct{}, done chan struct{}) {
	defer close(done)
	ticker := time.NewTicker(PingMs * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			v.sendMessage(ServerMessage{Type: "ping"})
		}
	}
}

// Stop detaches from the terminal and stops keepalive pings. Safe to call repeatedly.
func (v *Viewer) Stop() {
	v.mu.Lock()
	if v.stopped {
		v.mu.Unlock()
		return
	}
	v.stopped = true
	stop := v.stopPing
	done := v.pingDone
	v.stopPing = nil
	v.pingDone = nil
	v.mu.Unlock()

	if stop != nil {
		close(stop)
	}
	if done != nil {
		<-done
	}
	v.terminal.RemoveViewer(v)
}

// Receive handles an incoming WebSocket message frame (binary = terminal input, text = ViewerMessage JSON).
func (v *Viewer) Receive(data []byte, binary bool) {
	if binary {
		v.terminal.Write(data)
		return
	}
	msg, err := ParseViewerMessage(data)
	if err != nil {
		return
	}
	switch msg.Type {
	case "ack":
		resync := false
		v.mu.Lock()
		v.acked += msg.Bytes
		if v.acked > v.sent {
			v.acked = v.sent
		}
		if v.behind && v.lagLocked() <= OutputWindow/4 {
			resync = true
		}
		v.mu.Unlock()
		if resync {
			v.Resync()
		}
	case "resize":
		v.terminal.Resize(msg.Cols, msg.Rows)
	case "theme":
		v.terminal.Theme(PageColors{Foreground: msg.Foreground, Background: msg.Background})
	}
}

// Output sends live output bytes unless the viewer is behind the flow-control window.
func (v *Viewer) Output(data []byte) {
	v.mu.Lock()
	if v.behind || v.stopped {
		v.mu.Unlock()
		return
	}
	if !v.sendBinaryLocked(data) {
		v.mu.Unlock()
		return
	}
	v.sent += len(data)
	if v.lagLocked() > OutputWindow {
		v.behind = true
	}
	v.mu.Unlock()
}

// Resync resets flow control and sends a fresh snapshot message + binary snapshot frame.
func (v *Viewer) Resync() {
	vt := v.terminal.VT()
	cols, rows := vt.Cols(), vt.Rows()
	snap := vt.Snapshot()

	v.mu.Lock()
	defer v.mu.Unlock()
	if v.stopped {
		return
	}
	v.behind = false
	v.sendMessageLocked(ServerMessage{Type: "snapshot", Cols: cols, Rows: rows})
	v.sendBinaryLocked(snap)
	v.sent += len(snap)
	v.snapshotEnd = v.sent
}

// Size notifies the viewer of a terminal resize.
func (v *Viewer) Size(cols, rows int) {
	v.sendMessage(ServerMessage{Type: "size", Cols: cols, Rows: rows})
}

// End notifies the viewer that the program ended and closes the socket with CloseEnded.
func (v *Viewer) End(exitCode *int) {
	v.Stop()
	v.sendMessage(ServerMessage{Type: "ended", ExitCode: exitCode})
	v.socket.Close(CloseEnded, "ended")
}

// Gone detaches and closes the socket with CloseGone.
func (v *Viewer) Gone() {
	v.Stop()
	v.socket.Close(CloseGone, "gone")
}

// Restart detaches and closes the socket with CloseRestart.
func (v *Viewer) Restart() {
	v.Stop()
	v.socket.Close(CloseRestart, "restart")
}

func (v *Viewer) lagLocked() int {
	acked := v.acked
	if v.snapshotEnd > acked {
		acked = v.snapshotEnd
	}
	return v.sent - acked
}

func (v *Viewer) sendMessage(msg ServerMessage) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.sendMessageLocked(msg)
}

func (v *Viewer) sendMessageLocked(msg ServerMessage) bool {
	if v.backloggedLocked() {
		return false
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		return false
	}
	v.socket.SendText(raw)
	return true
}

func (v *Viewer) sendBinaryLocked(data []byte) bool {
	if v.backloggedLocked() {
		return false
	}
	v.socket.SendBinary(data)
	return true
}

func (v *Viewer) backloggedLocked() bool {
	if !v.socket.IsOpen() {
		return true
	}
	if v.socket.BufferedAmount() <= maxViewerBacklog {
		return false
	}
	v.socket.Terminate()
	return true
}
