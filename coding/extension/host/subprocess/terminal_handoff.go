package subprocess

import (
	"context"
	"errors"
	"sync"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// terminalHandoff coordinates tui.stop()/tui.start()/tui.terminal.{stop,start,write}
// and tui.getShowHardwareCursor() for Node extensions calling ctx.ui.custom.
// Only the connection that stopped the UI can resume it. If that connection
// closes before calling start, the host resumes the terminal automatically so
// the user is never stranded in raw or suspended mode.
type terminalHandoff struct {
	mu       sync.Mutex
	owner    *Conn
	released chan struct{}
	resume   func() error
}

type terminalRequest struct {
	Action string `json:"action"`
	Data   string `json:"data,omitempty"`
}

func (h *terminalHandoff) isOwner(owner *Conn) bool {
	if owner == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.owner == owner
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
	if !h.mu.TryLock() {
		return nil, errors.New("terminal is busy")
	}
	defer h.mu.Unlock()
	switch request.Action {
	case "stop":
		if h.owner != nil {
			return nil, errors.New("terminal already handed off")
		}
		resume, err := terminal.SuspendExtensionTerminal(ctx)
		if err != nil {
			return nil, err
		}
		released := make(chan struct{})
		h.owner, h.resume, h.released = owner, resume, released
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
		if h.owner == nil {
			return &CallResultPayload{}, nil
		}
		if h.owner != owner {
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
	h.owner, h.resume, h.released = nil, nil, nil
	if released != nil {
		close(released) //portlint:allow doubleclose callers hold h.mu and clear h.released above
	}
	return resume()
}
