package terminals

// The attach socket's messages (AttachPath), between a page's terminal view and the server: binary frames are the
// terminal's bytes (output to the page, the person's input to the program); text frames are these JSON messages.
// Control (open, close, rename, the list, titles) is Terminals' over Chord; the socket carries only what is per
// byte. Ports apps/p4/plugins/terminals/socket-protocol.ts.
//
//   - Address: Terminals.attach answers a path, /x/pi.terminals/attach/<session>/<terminal>?<token> (the token signs
//     in once, within 60 s, for that terminal only); the page makes it a WebSocket address of its own origin.
//   - Attaching: the server sends "snapshot" (text), the screen as one binary frame, then live output. For a terminal
//     whose program ended: "snapshot" and its bytes, then "ended", then the close (CloseEnded).
//   - Acks: the page acknowledges every binary byte its socket delivered, snapshots included, counted per socket from
//     0 ("ack", in batches). A viewer's lag is sent - max(acked, sent at the end of its latest snapshot); a viewer
//     whose lag passes OutputWindow gets no output until its lag is at most a quarter of it, then a fresh "snapshot".
//   - Size: "size" is sent on every change of the terminal's size; a "snapshot" carries the size too.
//   - Closing: a socket that closes with another code than CloseEnded, CloseForbidden or CloseGone is opened again
//     by the page, with a new address from Terminals.attach.

import (
	"encoding/json"
	"errors"
	"fmt"
)

// ServerMessage is what the server sends as text: "snapshot" (cols, rows), "size" (cols, rows), "ended" (exitCode,
// nil: unknown) or "ping".
type ServerMessage struct {
	Type     string `json:"type"`
	Cols     int    `json:"cols,omitempty"`
	Rows     int    `json:"rows,omitempty"`
	ExitCode *int   `json:"-"`
}

// MarshalJSON writes the message as upstream's union: "ended" always carries exitCode (null when unknown).
func (m ServerMessage) MarshalJSON() ([]byte, error) {
	switch m.Type {
	case "snapshot", "size":
		return json.Marshal(struct {
			Type string `json:"type"`
			Cols int    `json:"cols"`
			Rows int    `json:"rows"`
		}{m.Type, m.Cols, m.Rows})
	case "ended":
		return json.Marshal(struct {
			Type     string `json:"type"`
			ExitCode *int   `json:"exitCode"`
		}{m.Type, m.ExitCode})
	default:
		return json.Marshal(struct {
			Type string `json:"type"`
		}{m.Type})
	}
}

// UnmarshalJSON reads a server message (the page's side).
func (m *ServerMessage) UnmarshalJSON(data []byte) error {
	var raw struct {
		Type     string `json:"type"`
		Cols     int    `json:"cols"`
		Rows     int    `json:"rows"`
		ExitCode *int   `json:"exitCode"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw.Type {
	case "snapshot", "size", "ended", "ping":
	default:
		return fmt.Errorf("terminals: unknown server message %q", raw.Type)
	}
	*m = ServerMessage{Type: raw.Type, Cols: raw.Cols, Rows: raw.Rows, ExitCode: raw.ExitCode}
	return nil
}

// ViewerMessage is what the page sends as text, checked by the server (its trust boundary): "ack" (bytes its socket
// delivered since its last ack), "resize" (cols, rows) or "theme" (foreground, background, scheme).
type ViewerMessage struct {
	Type       string `json:"type"`
	Bytes      int    `json:"bytes,omitempty"`
	Cols       int    `json:"cols,omitempty"`
	Rows       int    `json:"rows,omitempty"`
	Foreground int    `json:"foreground,omitempty"`
	Background int    `json:"background,omitempty"`
	Scheme     string `json:"scheme,omitempty"`
}

// MarshalJSON writes the message with exactly its variant's fields.
func (m ViewerMessage) MarshalJSON() ([]byte, error) {
	switch m.Type {
	case "ack":
		return json.Marshal(struct {
			Type  string `json:"type"`
			Bytes int    `json:"bytes"`
		}{m.Type, m.Bytes})
	case "resize":
		return json.Marshal(struct {
			Type string `json:"type"`
			Cols int    `json:"cols"`
			Rows int    `json:"rows"`
		}{m.Type, m.Cols, m.Rows})
	default:
		return json.Marshal(struct {
			Type       string `json:"type"`
			Foreground int    `json:"foreground"`
			Background int    `json:"background"`
			Scheme     string `json:"scheme"`
		}{m.Type, m.Foreground, m.Background, m.Scheme})
	}
}

// ParseViewerMessage checks a page's text frame against upstream's ViewerMessage schema: an object of exactly one
// variant's fields, every number an integer in bounds. It answers an error for anything else.
func ParseViewerMessage(data []byte) (ViewerMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return ViewerMessage{}, err
	}
	var kind string
	if raw, ok := fields["type"]; !ok || json.Unmarshal(raw, &kind) != nil {
		return ViewerMessage{}, errors.New("terminals: a viewer message has no type")
	}
	integer := func(name string, min, max int) (int, error) {
		raw, ok := fields[name]
		if !ok {
			return 0, fmt.Errorf("terminals: %s has no %s", kind, name)
		}
		var number float64
		if err := json.Unmarshal(raw, &number); err != nil {
			return 0, fmt.Errorf("terminals: %s's %s is no number", kind, name)
		}
		if number != float64(int64(number)) || number < float64(min) || number > float64(max) {
			return 0, fmt.Errorf("terminals: %s's %s is out of bounds", kind, name)
		}
		return int(number), nil
	}
	only := func(names ...string) error {
		allowed := map[string]bool{"type": true}
		for _, name := range names {
			allowed[name] = true
		}
		for name := range fields {
			if !allowed[name] {
				return fmt.Errorf("terminals: %s has an unknown field %s", kind, name)
			}
		}
		return nil
	}
	const unbounded = int(^uint(0) >> 1)
	switch kind {
	case "ack":
		if err := only("bytes"); err != nil {
			return ViewerMessage{}, err
		}
		bytes, err := integer("bytes", 0, unbounded)
		if err != nil {
			return ViewerMessage{}, err
		}
		return ViewerMessage{Type: kind, Bytes: bytes}, nil
	case "resize":
		if err := only("cols", "rows"); err != nil {
			return ViewerMessage{}, err
		}
		cols, err := integer("cols", TerminalSizeMin, TerminalSizeMax)
		if err != nil {
			return ViewerMessage{}, err
		}
		rows, err := integer("rows", TerminalSizeMin, TerminalSizeMax)
		if err != nil {
			return ViewerMessage{}, err
		}
		return ViewerMessage{Type: kind, Cols: cols, Rows: rows}, nil
	case "theme":
		if err := only("foreground", "background", "scheme"); err != nil {
			return ViewerMessage{}, err
		}
		foreground, err := integer("foreground", 0, 0xffffff)
		if err != nil {
			return ViewerMessage{}, err
		}
		background, err := integer("background", 0, 0xffffff)
		if err != nil {
			return ViewerMessage{}, err
		}
		var scheme string
		if raw, ok := fields["scheme"]; !ok || json.Unmarshal(raw, &scheme) != nil || !ValidColorScheme(scheme) {
			return ViewerMessage{}, errors.New("terminals: theme's scheme is neither light nor dark")
		}
		return ViewerMessage{Type: kind, Foreground: foreground, Background: background, Scheme: scheme}, nil
	}
	return ViewerMessage{}, fmt.Errorf("terminals: unknown viewer message %q", kind)
}

// CloseEnded is the close code after "ended": the program ended, the page shows how and attaches no more.
const CloseEnded = 4000

// CloseForbidden is the close code when the person may no longer use the terminal's machine: the page stops.
const CloseForbidden = 4403

// CloseGone is the close code when the terminal is gone (closed, or never there): the page stops.
const CloseGone = 4404

// CloseRestart is the close code when the server lets the terminal go while it runs on (a reload of the plugin, the
// server closing): WebSocket's "Service Restart", one of the codes after which the page attaches again.
const CloseRestart = 1012

// OutputWindow is the output a viewer may have unacknowledged (256 KiB: at 5 Mbit/s, 0.4 s of echo delay).
const OutputWindow = 256 * 1024

// AckBatch is how many delivered bytes the page acknowledges at once (or after AckDelayMs).
const AckBatch = 64 * 1024

// AckDelayMs is the longest the page waits before acknowledging delivered bytes below AckBatch.
const AckDelayMs = 50

// PingMs is how often the server pings an attached page.
const PingMs = 15_000
