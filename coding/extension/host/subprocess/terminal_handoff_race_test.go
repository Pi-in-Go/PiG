//go:build !pig_strip_node_extensions

package subprocess

import (
	"context"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/internal/testbudget"

	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// blockingTerminalUI holds the suspension until the test lets it finish, as a busy owner loop does.
type blockingTerminalUI struct {
	fakeTerminalUI
	entered chan struct{}
	proceed chan struct{}
}

func (f *blockingTerminalUI) SuspendExtensionTerminal(ctx context.Context, preserveScreen bool) (func(context.Context, func() []string) (int, int, error), error) {
	close(f.entered)
	<-f.proceed
	return f.fakeTerminalUI.SuspendExtensionTerminal(ctx, preserveScreen)
}

// The runtime clears its own stopped flag before it sends start, so it never sends a second one: a start refused because another goroutine
// is inside the handoff at that moment strands the user with a suspended terminal until the extension's connection closes.
func TestTerminalStartWaitsForAConcurrentHandoffOperation(t *testing.T) {
	ui := &fakeTerminalUI{}
	owner := &Conn{done: make(chan struct{})}
	var h terminalHandoff
	if _, err := h.handle(t.Context(), ui, owner, json.RawMessage(`{"action":"stop"}`), false); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock() // another connection's refused stop is inside the handoff
	result := make(chan error, 1)
	go func() {
		_, err := h.handle(t.Context(), ui, owner, json.RawMessage(`{"action":"start"}`), false)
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

// The goroutine of a lease that tui.start() released still takes the handoff's lock to see that it has nothing to do. A tui.stop() that arrives meanwhile, with no
// owner, waits for it: refusing it throws "terminal is busy" into an extension that stops the TUI right after starting it.
func TestTerminalStopWaitsWhileNobodyOwnsTheTerminal(t *testing.T) {
	ui := &fakeTerminalUI{}
	owner := &Conn{done: make(chan struct{})}
	var h terminalHandoff
	h.mu.Lock() // as that goroutine holds it
	result := make(chan error, 1)
	go func() {
		_, err := h.handle(t.Context(), ui, owner, json.RawMessage(`{"action":"stop"}`), false)
		result <- err
	}()
	select {
	case err := <-result:
		h.mu.Unlock()
		t.Fatalf("stop returned %v while nobody owned the terminal, want it to wait and take it", err)
	case <-time.After(50 * time.Millisecond):
	}
	h.mu.Unlock()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if !h.isOwner(owner) {
		t.Fatal("the owner does not own the terminal after stop")
	}
	// While it is owned, another stop is refused at once: its caller still has the TUI, and the owner's drain may hold the lock for long.
	h.mu.Lock()
	_, err := h.handle(t.Context(), ui, &Conn{done: make(chan struct{})}, json.RawMessage(`{"action":"stop"}`), false)
	h.mu.Unlock()
	if err == nil || err.Error() != "terminal already handed off" {
		t.Fatalf("a second stop: %v", err)
	}
	if _, err := h.handle(t.Context(), ui, owner, json.RawMessage(`{"action":"start"}`), false); err != nil {
		t.Fatal(err)
	}
}

// A stop whose suspension is still in progress has no owner yet: another stop is refused at once, not queued behind the owner loop.
func TestTerminalStopIsRefusedWhileAnotherSuspends(t *testing.T) {
	ui := &blockingTerminalUI{entered: make(chan struct{}), proceed: make(chan struct{})}
	owner := &Conn{done: make(chan struct{})}
	var h terminalHandoff
	stop := func(conn *Conn) <-chan error {
		result := make(chan error, 1)
		go func() {
			_, err := h.handle(t.Context(), ui, conn, json.RawMessage(`{"action":"stop"}`), false)
			result <- err
		}()
		return result
	}
	first := stop(owner)
	<-ui.entered
	second := stop(&Conn{done: make(chan struct{})})
	select {
	case err := <-second:
		if err == nil || err.Error() != "terminal is busy" {
			t.Errorf("a second stop: %v", err)
		}
	case <-time.After(testbudget.Wait(t) / 4):
		close(ui.proceed)
		t.Fatalf("a second stop waits for the suspension in progress: %v, then %v", <-first, <-second)
	}
	close(ui.proceed)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if _, err := h.handle(t.Context(), ui, owner, json.RawMessage(`{"action":"start"}`), false); err != nil {
		t.Fatal(err)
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
		_, err := h.handle(t.Context(), ui, owner, json.RawMessage(`{"action":"stop"}`), false)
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
	if _, err := h.handle(t.Context(), ui, owner, json.RawMessage(`{"action":"start"}`), false); err != nil {
		t.Fatal(err)
	}
}
