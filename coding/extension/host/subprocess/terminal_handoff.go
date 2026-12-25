package subprocess

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// terminalHandoff coordinates tui.stop()/tui.start()/tui.terminal.{stop,start,write}
// and tui.getShowHardwareCursor() for Node extensions calling ctx.ui.custom.
// Only the connection that stopped the UI can resume it. If that connection
// closes before calling start, the host resumes the terminal automatically so
// the user is never stranded in raw or suspended mode.
type terminalHandoff struct {
	// mu admits one stop or start at a time. It is held while the owner loop suspends or resumes the terminal, so the owner check of a connection's read path does not take it.
	mu       sync.Mutex
	owner    atomic.Pointer[Conn] // written under mu
	released chan struct{}
	resume   func() error
}

type terminalRequest struct {
	Action string `json:"action"`
	Data   string `json:"data,omitempty"`
}

func (h *terminalHandoff) isOwner(owner *Conn) bool {
	return owner != nil && h.owner.Load() == owner
}

func (h *terminalHandoff) handle(ctx context.Context, ui extension.UIContext, owner *Conn, args json.RawMessage) (*CallResultPayload, error) {
	var request terminalRequest
	if err := json.Unmarshal(args, &request); err != nil {
		return nil, err
	}
	if request.Action == "getShowHardwareCursor" {
		enabled := false
		if getter, ok := ui.(interface{ GetShowHardwareCursor() bool }); ok {
			enabled = getter.GetShowHardwareCursor()
		}
		data, err := json.Marshal(struct {
			ShowHardwareCursor bool `json:"showHardwareCursor"`
		}{ShowHardwareCursor: enabled})
		if err != nil {
			return nil, err
		}
		return &CallResultPayload{Result: data}, nil
	}
	if request.Action == "write" {
		if !h.isOwner(owner) {
			return nil, errors.New("extension does not own the terminal")
		}
		writer, ok := ui.(interface{ WriteExtensionTerminal(string) })
		if !ok {
			return nil, errors.New("terminal write requires an interactive UI")
		}
		writer.WriteExtensionTerminal(request.Data)
		return &CallResultPayload{}, nil
	}
	terminal, ok := ui.(interface {
		SuspendExtensionTerminal(context.Context) (func() error, error)
	})
	if !ok || owner == nil {
		return nil, errors.New("terminal handoff requires an interactive UI")
	}
	// The runtime sends one start per stop and does not repeat a refused one, so start waits for the operation in progress. A stop is refused instead: its caller still has the TUI.
	if request.Action == "start" {
		h.mu.Lock()
	} else if !h.mu.TryLock() {
		return nil, errors.New("terminal is busy")
	}
	defer h.mu.Unlock()
	switch request.Action {
	case "stop":
		if h.owner.Load() != nil {
			return nil, errors.New("terminal already handed off")
		}
		resume, err := terminal.SuspendExtensionTerminal(ctx)
		if err != nil {
			return nil, err
		}
		released := make(chan struct{})
		h.resume, h.released = resume, released
		h.owner.Store(owner)
		go func() {
			select {
			case <-released:
			case <-owner.Done():
				h.mu.Lock()
				defer h.mu.Unlock()
				if h.released == released {
					_ = h.release()
				}
			}
		}()
		return &CallResultPayload{}, nil
	case "start":
		if h.owner.Load() == nil {
			return &CallResultPayload{}, nil
		}
		if h.owner.Load() != owner {
			return nil, errors.New("extension does not own the terminal")
		}
		return &CallResultPayload{}, h.release()
	default:
		return nil, errors.New("unknown terminal operation")
	}
}

func (h *terminalHandoff) release() error {
	resume := h.resume
	released := h.released
	h.owner.Store(nil)
	h.resume, h.released = nil, nil
	if released != nil {
		close(released) //portlint:allow doubleclose callers hold h.mu and clear h.released above
	}
	return resume()
}
