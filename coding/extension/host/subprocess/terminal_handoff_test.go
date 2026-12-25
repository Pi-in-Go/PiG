//go:build !pig_strip_node_extensions

package subprocess

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

type fakeTerminalUI struct {
	extension.UIContext
	mu             sync.Mutex
	stopped        int
	resumed        int
	writes         []string
	hardwareCursor bool
	cursorUpdates  []bool
}

func (f *fakeTerminalUI) SuspendExtensionTerminal(context.Context) (func() error, error) {
	f.mu.Lock()
	f.stopped++
	f.mu.Unlock()
	return func() error {
		f.mu.Lock()
		f.resumed++
		f.mu.Unlock()
		return nil
	}, nil
}

func (f *fakeTerminalUI) WriteExtensionTerminal(data string) {
	f.mu.Lock()
	f.writes = append(f.writes, data)
	f.mu.Unlock()
}

func (f *fakeTerminalUI) GetShowHardwareCursor() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hardwareCursor
}

func (f *fakeTerminalUI) SetShowHardwareCursor(enabled bool) {
	f.mu.Lock()
	f.hardwareCursor = enabled
	f.cursorUpdates = append(f.cursorUpdates, enabled)
	f.mu.Unlock()
}

func TestUICustomTerminalHandoffBridge(t *testing.T) {
	t.Run("stop start ownership and disconnect release", func(t *testing.T) {
		ui := &fakeTerminalUI{hardwareCursor: true}
		owner := &Conn{done: make(chan struct{})}
		other := &Conn{done: make(chan struct{})}
		var h terminalHandoff

		// getShowHardwareCursor reflects host state.
		res, err := h.handle(t.Context(), ui, owner, json.RawMessage(`{"action":"getShowHardwareCursor"}`))
		if err != nil {
			t.Fatalf("getShowHardwareCursor: %v", err)
		}
		var cursor struct {
			ShowHardwareCursor bool `json:"showHardwareCursor"`
		}
		if err := json.Unmarshal(res.Result, &cursor); err != nil || !cursor.ShowHardwareCursor {
			t.Fatalf("got cursor=%+v err=%v; want true", cursor, err)
		}

		// write before stop is rejected because caller does not own the terminal.
		if _, err := h.handle(t.Context(), ui, owner, json.RawMessage(`{"action":"write","data":"nope"}`)); err == nil {
			t.Fatal("expected error when writing before stop")
		}

		// stop suspends the UI for owner.
		if _, err := h.handle(t.Context(), ui, owner, json.RawMessage(`{"action":"stop"}`)); err != nil {
			t.Fatalf("stop: %v", err)
		}
		if !h.isOwner(owner) || h.isOwner(other) {
			t.Fatalf("unexpected ownership state after stop")
		}

		// Second stop is rejected while owned.
		if _, err := h.handle(t.Context(), ui, other, json.RawMessage(`{"action":"stop"}`)); err == nil {
			t.Fatal("expected error on concurrent stop by non-owner")
		}

		// Non-owner cannot start/release the terminal.
		if _, err := h.handle(t.Context(), ui, other, json.RawMessage(`{"action":"start"}`)); err == nil {
			t.Fatal("expected error when non-owner calls start")
		}

		// Non-owner (and nil owner) cannot write raw escape sequences to the terminal.
		if _, err := h.handle(t.Context(), ui, other, json.RawMessage(`{"action":"write","data":"\u001b]0;pwned\u0007"}`)); err == nil {
			t.Fatal("expected error when non-owner calls write")
		}
		if _, err := h.handle(t.Context(), ui, nil, json.RawMessage(`{"action":"write","data":"\u001b]0;pwned\u0007"}`)); err == nil {
			t.Fatal("expected error when nil owner calls write")
		}

		// write forwards to WriteExtensionTerminal.
		if _, err := h.handle(t.Context(), ui, owner, json.RawMessage(`{"action":"write","data":"\u001b[?1049h"}`)); err != nil {
			t.Fatalf("write: %v", err)
		}

		// Closing owner without calling start auto-releases the terminal.
		close(owner.done)
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			ui.mu.Lock()
			resumed := ui.resumed
			ui.mu.Unlock()
			if resumed == 1 {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		ui.mu.Lock()
		defer ui.mu.Unlock()
		if ui.stopped != 1 || ui.resumed != 1 {
			t.Fatalf("stopped=%d resumed=%d; want 1, 1", ui.stopped, ui.resumed)
		}
		if len(ui.writes) != 1 || ui.writes[0] != "\x1b[?1049h" {
			t.Fatalf("writes=%q; want [\\x1b[?1049h]", ui.writes)
		}
	})

	t.Run("terminal write works for active custom owner without editor", func(t *testing.T) {
		ui := &fakeTerminalUI{}
		owner := &Conn{done: make(chan struct{})}
		stranger := &Conn{done: make(chan struct{})}
		bridge := NewUIBridge(nil)
		bridge.uiCtx = ui
		bridge.uiReady = true
		bridge.customOverlays[customOverlayOwnerPrefix("agents", owner)+"custom-1"] = &overlayProxy{}

		args, _ := json.Marshal(EditorPayload{Key: "custom-1", Data: "alt-frame"})
		// Active custom owner write succeeds with no custom editor installed.
		if !bridge.handleEditorNotify("agents", owner, &NotifyPayload{Method: NotifyTerminalWrite, Args: args}) {
			t.Fatal("expected handleEditorNotify to handle NotifyTerminalWrite")
		}
		// Unrelated connection write is ignored.
		bridge.handleEditorNotify("other", stranger, &NotifyPayload{Method: NotifyTerminalWrite, Args: args})

		// Hardware cursor toggle works for active custom owner without editor.
		cursorArgs, _ := json.Marshal(EditorPayload{Key: "custom-1", Enabled: true})
		bridge.handleEditorNotify("agents", owner, &NotifyPayload{Method: NotifyHardwareCursor, Args: cursorArgs})

		ui.mu.Lock()
		defer ui.mu.Unlock()
		if len(ui.writes) != 1 || ui.writes[0] != "alt-frame" {
			t.Fatalf("writes=%q; want [alt-frame]", ui.writes)
		}
		if len(ui.cursorUpdates) != 1 || !ui.cursorUpdates[0] {
			t.Fatalf("cursorUpdates=%v; want [true]", ui.cursorUpdates)
		}
	})

	t.Run("node runtime exposes full #680 tui bridge and preserves persistent takeover", func(t *testing.T) {
		nodeCellRequireNode(t)
		script := `
import assert from "node:assert/strict";
import { EventEmitter } from "node:events";
import { Runtime } from "./runtime-node/runtime.mjs";

function makeRuntime() {
  const runtime = new Runtime("agents");
  const syncCalls = [];
  const notifies = [];
  const socket = new EventEmitter();
  runtime.ready = { width: 100, height: 30 };
  runtime.conn = {
    closed: false,
    socket,
    callSync(method, args) {
      syncCalls.push({ method, args });
      if (method === "ui.terminal" && args.action === "getShowHardwareCursor") {
        return { showHardwareCursor: true };
      }
      return {};
    },
  };
  runtime.callSync = (method, args) => runtime.conn.callSync(method, args);
  runtime.notify = (method, args) => { notifies.push({ method, args }); };
  runtime.fireAndForget = (method, args) => { notifies.push({ method, args }); };
  runtime.call = () => new Promise(() => {});
  runtime.requestOverlayFrames = () => { notifies.push({ method: "requestOverlayFrames" }); };
  return { runtime, syncCalls, notifies };
}

// 1. Persistent takeover (e.g. /agents TuiAltScreen) keeps terminal stopped
//    after factory returns and only restarts on dispose/done/tui.start().
{
  const { runtime, syncCalls, notifies } = makeRuntime();
  let capturedTui;
  let capturedDone;
  let received = [];
  let unsub;
  const openPromise = runtime.openCustomOverlay((tui, _theme, _kb, done) => {
    capturedTui = tui;
    capturedDone = done;
    for (const k of ["stop", "start", "renderNow", "getShowHardwareCursor", "requestRender", "addInputListener"]) {
      assert.equal(typeof tui[k], "function", "missing tui." + k);
    }
    for (const k of ["start", "stop", "write"]) {
      assert.equal(typeof tui.terminal[k], "function", "missing tui.terminal." + k);
    }
    assert.equal(tui.terminal.columns, 100);
    assert.equal(tui.terminal.rows, 30);

    // Hardware cursor query & setter.
    assert.equal(tui.getShowHardwareCursor(), true);
    tui.setShowHardwareCursor(false);
    assert.equal(tui.getShowHardwareCursor(), false);

    // Take over the terminal and keep it stopped past factory return.
    tui.stop();
    tui.terminal.write("\x1b[?1049h");
    unsub = tui.addInputListener((data) => {
      received.push(data);
      return { consume: true };
    });
    return { render: () => ["alt"], invalidate() {} };
  });

  // Yield a tick to verify the factory return did NOT call terminal.start().
  await Promise.resolve();
  const stopActions = syncCalls.filter(c => c.method === "ui.terminal" && c.args.action === "stop");
  const startActions = syncCalls.filter(c => c.method === "ui.terminal" && c.args.action === "start");
  assert.equal(stopActions.length, 1, "expected exactly one stop");
  assert.equal(startActions.length, 0, "persistent takeover must NOT restart terminal after factory returns");
  assert.ok(notifies.some(n => n.method === "ui.terminal.write" && n.args.data === "\x1b[?1049h"));
  assert.ok(notifies.some(n => n.method === "ui.onTerminalInput"));

  // renderNow triggers immediate frame + overlay frames.
  let immediate = 0;
  const overlay = runtime.customOverlays.get("custom-1");
  overlay.renderImmediate = () => { immediate++; };
  capturedTui.renderNow();
  assert.equal(immediate, 1);

  // Explicit unsubscribe removes input listener and fires ui.offTerminalInput.
  unsub();
  unsub();
  assert.ok(notifies.some(n => n.method === "ui.offTerminalInput"));

  // Calling overlay.dispose() (as teardown/done does) restarts terminal.
  overlay.dispose();
  assert.equal(syncCalls.filter(c => c.method === "ui.terminal" && c.args.action === "start").length, 1);
  // Idempotent: second dispose does not issue another start.
  overlay.dispose();
  assert.equal(syncCalls.filter(c => c.method === "ui.terminal" && c.args.action === "start").length, 1);
  assert.equal(typeof capturedDone, "function");
  void openPromise;
}

// 2. A throwing factory that called tui.stop() MUST restart the terminal
//    and clean up any registered input listeners.
{
  const { runtime, syncCalls, notifies } = makeRuntime();
  await assert.rejects(
    runtime.openCustomOverlay((tui) => {
      tui.stop();
      tui.addInputListener(() => undefined);
      throw new Error("boom");
    }),
    /boom/,
  );
  assert.equal(syncCalls.filter(c => c.method === "ui.terminal" && c.args.action === "stop").length, 1);
  assert.equal(syncCalls.filter(c => c.method === "ui.terminal" && c.args.action === "start").length, 1);
  assert.ok(notifies.some(n => n.method === "ui.offTerminalInput"));
}
`
		out, err := exec.CommandContext(t.Context(), "node", "--input-type=module", "--eval", script).CombinedOutput()
		if err != nil {
			t.Fatalf("node bridge test failed: %v\n%s", err, strings.TrimSpace(string(out)))
		}
	})
}
