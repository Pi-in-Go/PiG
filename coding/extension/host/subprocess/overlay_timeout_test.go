package subprocess

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/MichaelKinsy/PiG/coding/extension"
)

type timeoutRemoteOverlayHandle struct {
	mu     sync.Mutex
	closed bool
	result any
	done   chan struct{}
}

func (h *timeoutRemoteOverlayHandle) UpdateLines([]string) {}
func (h *timeoutRemoteOverlayHandle) Close(result any) {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	h.result = result
	close(h.done)
	h.mu.Unlock()
}

type timeoutTestUI struct {
	extension.UIContext
	lastOpts extension.RemoteOverlayOptions
}

func (u *timeoutTestUI) RunRemoteOverlay(opts extension.RemoteOverlayOptions, _ extension.RemoteOverlayHost, onHandle func(extension.RemoteOverlayHandle)) (any, bool) {
	u.lastOpts = opts
	h := &timeoutRemoteOverlayHandle{done: make(chan struct{})}
	if onHandle != nil {
		onHandle(h)
	}
	<-h.done
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.result, true
}

func TestUIBridge_CustomOverlayTimeout(t *testing.T) {
	ui := &timeoutTestUI{UIContext: extension.NoopUIContext}
	b := NewUIBridge(func() {})
	b.SetUIContext(ui)

	args, err := json.Marshal(RemoteOverlayOpenPayload{
		Key:       "custom-timeout-1",
		Title:     "Timed",
		Overlay:   true,
		TimeoutMs: 30,
	})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	res, err := b.handleCall(context.Background(), "ext", nil, &CallPayload{
		Method: CallUICustom,
		Args:   args,
	})
	if err != nil {
		t.Fatalf("handleCall: %v", err)
	}
	if res.Error != nil {
		t.Fatalf("unexpected error: %+v", res.Error)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("overlay timeout took too long: %v", elapsed)
	}
	if ui.lastOpts.TimeoutMs != 30 {
		t.Fatalf("RunRemoteOverlay TimeoutMs = %d, want 30", ui.lastOpts.TimeoutMs)
	}
	var out struct {
		Ok       bool `json:"ok"`
		TimedOut bool `json:"timedOut"`
	}
	if err := json.Unmarshal(res.Result, &out); err != nil {
		t.Fatalf("unmarshal result: %v (%s)", err, res.Result)
	}
	if !out.Ok || !out.TimedOut {
		t.Fatalf("result = %+v, want {Ok:true TimedOut:true}", out)
	}
}
