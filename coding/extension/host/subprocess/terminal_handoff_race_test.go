//go:build !pig_strip_node_extensions

package subprocess

import (
	"context"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// blockingTerminalUI holds the suspension until the test lets it finish, as a busy owner loop does.
type blockingTerminalUI struct {
	fakeTerminalUI
	entered chan struct{}
	proceed chan struct{}
}

func (f *blockingTerminalUI) SuspendExtensionTerminal(ctx context.Context) (func() error, error) {
	close(f.entered)
	<-f.proceed
	return f.fakeTerminalUI.SuspendExtensionTerminal(ctx)
}

// The runtime clears its own stopped flag before it sends start, so it never sends a second one: a start refused because another goroutine
// is inside the handoff at that moment strands the user with a suspended terminal until the extension's connection closes.
func TestTerminalStartWaitsForAConcurrentHandoffOperation(t *testing.T) {
	ui := &fakeTerminalUI{}
	owner := &Conn{done: make(chan struct{})}
	var h terminalHandoff
	if _, err := h.handle(t.Context(), ui, owner, json.RawMessage(`{"action":"stop"}`)); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock() // another connection's refused stop is inside the handoff
	result := make(chan error, 1)
	go func() {
		_, err := h.handle(t.Context(), ui, owner, json.RawMessage(`{"action":"start"}`))
		result <- err
	}()
	select {
	case err := <-result:
		h.mu.Unlock()
		t.Fatalf("start returned %v while another operation held the handoff, want it to wait and resume the terminal", err)
	case <-time.After(50 * time.Millisecond):
	}
	h.mu.Unlock()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if ui.resumed != 1 {
		t.Fatalf("resumed = %d, want 1", ui.resumed)
	}
}

// A connection's read path asks isOwner for each terminal write. It must not wait for a stop that waits for the owner loop: the loop can be waiting for a frame that the same read path delivers.
func TestTerminalOwnerCheckDoesNotWaitForAStopInProgress(t *testing.T) {
	ui := &blockingTerminalUI{entered: make(chan struct{}), proceed: make(chan struct{})}
	owner := &Conn{done: make(chan struct{})}
	other := &Conn{done: make(chan struct{})}
	var h terminalHandoff
	stopped := make(chan error, 1)
	go func() {
		_, err := h.handle(t.Context(), ui, owner, json.RawMessage(`{"action":"stop"}`))
		stopped <- err
	}()
	<-ui.entered
	checked := make(chan bool, 1)
	go func() { checked <- h.isOwner(other) }()
	select {
	case got := <-checked:
		if got {
			t.Error("a stranger owns the terminal")
		}
	case <-time.After(2 * time.Second):
		t.Error("isOwner waited for the stop in progress")
	}
	close(ui.proceed)
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	if !h.isOwner(owner) {
		t.Fatal("the owner does not own the terminal after stop")
	}
	if _, err := h.handle(t.Context(), ui, owner, json.RawMessage(`{"action":"start"}`)); err != nil {
		t.Fatal(err)
	}
}
