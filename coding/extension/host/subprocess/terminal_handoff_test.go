//go:build !pig_strip_node_extensions

package subprocess

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
	"github.com/Pi-in-Go/PiG/internal/testbudget"
	"github.com/Pi-in-Go/PiG/tui"
)

// The tests of this package are a program with a terminal to hand over.
func init() { EnableTerminalHandoff() }

// A program that did not enable the handoff does not link it, and answers as a UI with no terminal does: nothing is taken over and nothing is owed back.
func TestTerminalHandoffIsRefusedUnlessEnabled(t *testing.T) {
	enabled := terminalServer.Swap(nil)
	t.Cleanup(func() { terminalServer.Store(enabled) })
	ui := &fakeTerminalUI{hardwareCursor: true}
	var h terminalHandoff
	owner := &Conn{}
	call := func(owner *Conn, args string) (string, error) {
		result, err := h.handle(t.Context(), ui, owner, json.RawMessage(args), false)
		if err != nil {
			return "", err
		}
		return string(result.Result), nil
	}
	for _, args := range []string{`{"action":"stop","lease":1}`, `{"action":"terminalStart","lease":1}`} {
		if _, err := call(owner, args); err == nil || err.Error() != "terminal handoff requires an interactive UI" {
			t.Errorf("%s: %v", args, err)
		}
	}
	for _, action := range []string{"start", "terminalStop", "drain", "restoreOnExit"} {
		if _, err := call(owner, `{"action":"`+action+`","lease":1}`); err != nil {
			t.Errorf("%s: %v", action, err)
		}
		if _, err := call(nil, `{"action":"`+action+`"}`); err == nil {
			t.Errorf("%s with no connection was answered", action)
		}
	}
	if got, err := call(owner, `{"action":"getShowHardwareCursor"}`); err != nil || got != `{"showHardwareCursor":true}` {
		t.Errorf("getShowHardwareCursor: %q, %v", got, err)
	}
	if ui.stopped != 0 {
		t.Errorf("the UI was stopped %d times", ui.stopped)
	}
}

type fakeTerminalUI struct {
	extension.UIContext
	mu             sync.Mutex
	stopped        int
	resumed        int
	writes         []string
	hardwareCursor bool
	cursorUpdates  []bool

	preserveScreen   bool
	onInput          func(string, bool) <-chan struct{}
	onResize         func(int, int)
	terminalStops    int
	drained          [2]time.Duration
	restored         []string
	programStatusLog []tui.ProgramStatus
	typeAhead        [][]string
	// hold makes a drain wait for its context.
	hold bool
	// suspending runs inside SuspendExtensionTerminal.
	suspending func()
	// resuming runs inside tui.start() before the untaken input is asked for.
	resuming func()
	// afterReply is left by tui.start() for after its answer.
	afterReply func()
}

func (f *fakeTerminalUI) resumes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.resumed
}

func (f *fakeTerminalUI) draining() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.drained[0] != 0
}

func (f *fakeTerminalUI) SuspendExtensionTerminal(_ context.Context, preserveScreen bool) (func(context.Context, func() []string) (int, int, error), error) {
	f.mu.Lock()
	f.stopped++
	f.preserveScreen = preserveScreen
	suspending := f.suspending
	f.mu.Unlock()
	if suspending != nil {
		suspending()
	}
	return func(reply context.Context, untaken func() []string) (int, int, error) {
		if f.afterReply != nil {
			extension.AfterCallerSettles(reply, f.afterReply)
		}
		if f.resuming != nil {
			f.resuming()
		}
		typeAhead := untaken()
		f.mu.Lock()
		f.resumed++
		f.typeAhead = append(f.typeAhead, typeAhead)
		f.mu.Unlock()
		return 90, 20, nil
	}, nil
}

func (f *fakeTerminalUI) WriteHandedOffTerminal(data string) { f.WriteExtensionTerminal(data) }

func (f *fakeTerminalUI) StartExtensionTerminal(_ context.Context, onInput func(string, bool) <-chan struct{}, onResize func(int, int)) (int, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onInput, f.onResize = onInput, onResize
	return 100, 30, nil
}

func (f *fakeTerminalUI) StopExtensionTerminal(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.terminalStops++
	return nil
}

func (f *fakeTerminalUI) DrainExtensionTerminal(ctx context.Context, maxWait, idleWait time.Duration) error {
	f.mu.Lock()
	f.drained = [2]time.Duration{maxWait, idleWait}
	hold := f.hold
	f.mu.Unlock()
	if hold {
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

func (f *fakeTerminalUI) RestoreExtensionTerminal(_ context.Context, before, after string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.restored = append(f.restored, before+"|"+after)
	return nil
}

func (f *fakeTerminalUI) SetExtensionProgramStatus(status tui.ProgramStatus) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.programStatusLog = append(f.programStatusLog, status)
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
		res, err := h.handle(t.Context(), ui, owner, json.RawMessage(`{"action":"getShowHardwareCursor"}`), false)
		if err != nil {
			t.Fatalf("getShowHardwareCursor: %v", err)
		}
		var cursor struct {
			ShowHardwareCursor bool `json:"showHardwareCursor"`
		}
		if err := json.Unmarshal(res.Result, &cursor); err != nil || !cursor.ShowHardwareCursor {
			t.Fatalf("got cursor=%+v err=%v; want true", cursor, err)
		}

		// A write before stop is dropped: the caller does not own the terminal.
		h.write(owner, 0, ui, "nope")

		// stop suspends the UI for owner.
		if _, err := h.handle(t.Context(), ui, owner, json.RawMessage(`{"action":"stop"}`), false); err != nil {
			t.Fatalf("stop: %v", err)
		}
		if !h.isOwner(owner) || h.isOwner(other) {
			t.Fatalf("unexpected ownership state after stop")
		}

		// Second stop is rejected while owned.
		if _, err := h.handle(t.Context(), ui, other, json.RawMessage(`{"action":"stop"}`), false); err == nil {
			t.Fatal("expected error on concurrent stop by non-owner")
		}

		// Non-owner cannot start/release the terminal.
		if _, err := h.handle(t.Context(), ui, other, json.RawMessage(`{"action":"start"}`), false); err == nil {
			t.Fatal("expected error when non-owner calls start")
		}

		// Neither a non-owner nor a nil owner writes raw escape sequences to the terminal.
		h.write(other, 0, ui, "\x1b]0;pwned\x07")
		h.write(nil, 0, ui, "\x1b]0;pwned\x07")

		// write forwards the owner's data to the terminal.
		h.write(owner, 0, ui, "\x1b[?1049h")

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
    for (const k of ["start", "stop", "write", "drainInput", "moveBy", "hideCursor", "showCursor", "clearLine", "clearFromCursor", "clearScreen", "setTitle", "setProgress", "setProgramStatus", "restoreOnExit"]) {
      assert.equal(typeof tui.terminal[k], "function", "missing tui.terminal." + k);
    }
    // Pi's TUI and its terminal are two things: terminal.start takes the owner's handlers.
    assert.notEqual(tui.terminal.start, tui.start);
    assert.notEqual(tui.terminal.stop, tui.stop);
    assert.throws(() => tui.terminal.start(() => {}, () => {}), /tui\.stop\(\) first/);
    assert.throws(() => tui.terminal.stop(), /tui\.stop\(\) first/);
    assert.equal(tui.terminal.kittyProtocolActive, false);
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

// A tui.stop() whose request is cancelled while the host works gives back what the host may have stopped, and still fails.
{
  const { runtime, syncCalls } = makeRuntime();
  const call = runtime.conn.callSync;
  runtime.conn.callSync = (method, args) => {
    const result = call(method, args);
    if (args.action === "stop") throw new Error("host call cancelled with parent request 1");
    return result;
  };
  await assert.rejects(runtime.openCustomOverlay((tui) => { tui.stop(); }), /cancelled with parent/);
  assert.deepEqual(syncCalls.filter(c => c.method === "ui.terminal").map(c => [c.args.action, c.args.lease]), [["stop", 1], ["start", 1]]);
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

// terminalEnvelopes connects owner to a reader of the frames the host sends it.
func terminalEnvelopes(t *testing.T, name string) (*Conn, <-chan NotifyPayload) {
	t.Helper()
	hostSide, extSide := net.Pipe()
	conn := NewConn(name, hostSide)
	conn.Start(t.Context())
	notifies := make(chan NotifyPayload, 16)
	go func() {
		for {
			envelope, err := readEnvelopeFrom(extSide)
			if err != nil {
				return
			}
			if envelope.Notify != nil {
				notifies <- *envelope.Notify
			}
		}
	}()
	t.Cleanup(func() {
		_ = conn.Close("test done")
		_ = extSide.Close()
	})
	return conn, notifies
}

// What tui.start() leaves for after its answer begins when the reply is written, not when it is queued: the reader of this connection is not reading. A
// give-back that answers no call runs it at once, also long after the reply of the stop.
func TestTerminalStartAnswersBeforeWhatFollowsIt(t *testing.T) {
	hostSide, extSide := net.Pipe()
	conn := NewConn("agents", hostSide)
	conn.Start(t.Context())
	t.Cleanup(func() {
		_ = extSide.Close()
		_ = conn.Close("test done")
	})
	followed := make(chan struct{}, 1)
	ui := &fakeTerminalUI{afterReply: func() { followed <- struct{}{} }}
	h := NewHost(t.TempDir())
	t.Cleanup(func() { h.Shutdown("test done") })
	bridge := NewUIBridge(func() {})
	bridge.uiCtx, bridge.uiReady = ui, true
	bridge.extConns["agents"] = conn
	h.SetUIBridge(bridge)
	me := withConn(&managedExt{config: ExtConfig{Name: "agents"}, host: h}, conn)
	call := func(id, args string) {
		go h.runCall(me, conn, id, &CallPayload{Method: "ui.terminal", Args: json.RawMessage(args)}, nil)
	}
	answer := func(id string) {
		t.Helper()
		for {
			envelope, err := readEnvelopeFrom(extSide)
			if err != nil {
				t.Fatal(err)
			}
			if envelope.Type == MsgCallResult && envelope.ID == id {
				return
			}
		}
	}
	call("stop", `{"action":"stop","lease":1}`)
	answer("stop")
	call("start", `{"action":"start","lease":1}`)
	pollUntil(t, testbudget.Wait(t)/4, "the terminal was not resumed", func() bool { return ui.resumes() == 1 })
	select {
	case <-followed:
		t.Fatal("what follows tui.start() began while its reply was not written")
	case <-time.After(200 * time.Millisecond):
	}
	answer("start")
	select {
	case <-followed:
	case <-time.After(testbudget.Wait(t) / 4):
		t.Fatal("what follows tui.start() never began")
	}
	call("again", `{"action":"stop","lease":2}`)
	answer("again")
	_ = extSide.Close()
	select {
	case <-followed:
	case <-time.After(testbudget.Wait(t) / 4):
		t.Fatal("a give-back for a dead owner left the kept keys to a reply that was sent already")
	}
}

// A reload or a session replacement invalidates the generation whose command still runs its terminal cleanup: its give-backs are answered as late calls of a former takeover are, not with the stale message, which would throw out of the cleanup. One that still holds the terminal gives it back with them.
func TestTerminalGiveBackOfAStaleGeneration(t *testing.T) {
	supersede := func(h *Host, me *managedExt, _ *UIBridge) { h.superseded.Store(&map[*managedExt]struct{}{me: {}}) }
	invalidate := func(h *Host, _ *managedExt, _ *UIBridge) { h.Invalidate("") }
	for name, stale := range map[string]struct {
		make     func(*Host, *managedExt, *UIBridge)
		detached bool
	}{
		"superseded": {make: supersede},
		"stale host": {make: invalidate},
		// Interactive mode detaches the bridge of a replaced Session from the UI.
		"stale host without a UI": {make: func(h *Host, me *managedExt, bridge *UIBridge) {
			bridge.SetUIContext(extension.NoopUIContext)
			invalidate(h, me, bridge)
		}, detached: true},
	} {
		for _, takenBack := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, taken back %v", name, takenBack), func(t *testing.T) {
				hostSide, extSide := net.Pipe()
				conn := NewConn("agents", hostSide)
				conn.Start(t.Context())
				results := make(chan *CallResultPayload, 1)
				go func() {
					for {
						envelope, err := readEnvelopeFrom(extSide)
						if err != nil {
							return
						}
						if envelope.Type == MsgCallResult {
							results <- envelope.CallResult
						}
					}
				}()
				ui := &fakeTerminalUI{}
				h := NewHost(t.TempDir())
				t.Cleanup(func() {
					h.Shutdown("test done")
					_ = extSide.Close()
					_ = conn.Close("test done")
				})
				bridge := NewUIBridge(func() {})
				bridge.uiCtx, bridge.uiReady = ui, true
				bridge.extConns["agents"] = conn
				h.SetUIBridge(bridge)
				me := withConn(&managedExt{config: ExtConfig{Name: "agents"}, host: h}, conn)
				call := func(args string) *CallResultPayload {
					t.Helper()
					h.runCall(me, conn, args, &CallPayload{Method: "ui.terminal", Args: json.RawMessage(args)}, nil)
					select {
					case result := <-results:
						return result
					case <-time.After(testbudget.Wait(t) / 4):
						t.Fatalf("%s was not answered", args)
						return nil
					}
				}
				call(`{"action":"stop","lease":1}`)
				call(`{"action":"terminalStart","lease":1,"generation":1}`)
				if takenBack {
					bridge.ResetExtensionUI()
					pollUntil(t, testbudget.Wait(t)/4, "the host did not take the terminal back", func() bool { return ui.resumes() == 1 })
				}
				stale.make(h, me, bridge)
				for _, args := range []string{`{"action":"stop","lease":2}`, `{"action":"terminalStart","lease":1,"generation":2}`} {
					if result := call(args); result.Error == nil || result.Error.Message != (&inproc.StaleError{}).Error() {
						t.Errorf("%s was not refused as stale: %+v", args, result.Error)
					}
				}
				for _, args := range []string{`{"action":"restoreOnExit","lease":1,"before":"b","after":"a"}`, `{"action":"drain","lease":1,"maxMs":1000,"idleMs":50}`, `{"action":"terminalStop","lease":1}`, `{"action":"start","lease":1}`} {
					if result := call(args); result.Error != nil {
						t.Errorf("%s: %s", args, result.Error.Message)
					} else if (takenBack || stale.detached) && !strings.HasPrefix(args, `{"action":"start"`) && len(result.Result) != 0 {
						t.Errorf("%s answered %s", args, result.Result)
					}
				}
				acted := !takenBack && !stale.detached
				ui.mu.Lock()
				defer ui.mu.Unlock()
				if ui.resumed != 1 || bridge.terminal.isOwner(conn) || (ui.terminalStops == 1) != acted || (ui.drained != [2]time.Duration{}) != acted || (len(ui.restored) == 1) != acted {
					t.Errorf("resumed %d, held %v, stops %d, drained %v, restored %q", ui.resumed, bridge.terminal.isOwner(conn), ui.terminalStops, ui.drained, ui.restored)
				}
			})
		}
	}
}

// Only the owner of a handed-off terminal reaches it and is reached by it, and a former owner neither writes nor receives.
func TestTerminalHandoffServesItsOwnerOnly(t *testing.T) {
	for name, takeBack := range map[string]func(b *UIBridge, owner *Conn){
		"the host clears the owner": func(b *UIBridge, owner *Conn) { b.RetireExtensionConn("agents", owner) },
		"the session ends":          func(b *UIBridge, _ *Conn) { b.ResetExtensionUI() },
	} {
		t.Run(name, func(t *testing.T) {
			ui := &fakeTerminalUI{}
			owner, received := terminalEnvelopes(t, "owner")
			stranger, strangerReceived := terminalEnvelopes(t, "stranger")
			bridge := NewUIBridge(func() {})
			bridge.uiCtx, bridge.uiReady = ui, true
			bridge.extConns["agents"] = owner
			call := func(conn *Conn, args string) (*CallResultPayload, error) {
				return bridge.handleCall(t.Context(), "agents", conn, &CallPayload{Method: "ui.terminal", Args: json.RawMessage(args)})
			}
			write := func(conn *Conn, data string, lease uint64) {
				args, err := json.Marshal(EditorPayload{Key: "custom-1", Data: data, Lease: lease})
				if err != nil {
					t.Fatal(err)
				}
				bridge.handleEditorNotify("agents", conn, &NotifyPayload{Method: NotifyTerminalWrite, Args: args})
			}
			writes := func() []string {
				ui.mu.Lock()
				defer ui.mu.Unlock()
				return slices.Clone(ui.writes)
			}
			next := func() NotifyPayload {
				t.Helper()
				select {
				case notify := <-received:
					return notify
				case <-time.After(testbudget.Wait(t)):
					t.Fatal("the owner received nothing")
					return NotifyPayload{}
				}
			}

			if _, err := call(owner, `{"action":"stop","lease":7,"preserveScreen":true}`); err != nil || !ui.preserveScreen {
				t.Fatalf("stop: %v, preserveScreen %v", err, ui.preserveScreen)
			}
			for _, args := range []string{`{"action":"terminalStart"}`, `{"action":"terminalStop"}`, `{"action":"drain"}`, `{"action":"restoreOnExit"}`, `{"action":"start"}`} {
				if _, err := call(stranger, args); err == nil {
					t.Errorf("a stranger's %s was not refused", args)
				}
			}
			// A former takeover, whose cleanup runs late, is answered with nothing done.
			for _, args := range []string{`{"action":"start","lease":1}`, `{"action":"terminalStop","lease":1}`, `{"action":"drain","lease":1,"maxMs":1}`, `{"action":"restoreOnExit","lease":1}`} {
				if result, err := call(stranger, args); err != nil || len(result.Result) != 0 {
					t.Errorf("a former takeover's %s while another holds the terminal: %v", args, err)
				}
			}
			if ui.resumed != 0 || ui.terminalStops != 0 || ui.drained != [2]time.Duration{} || len(ui.restored) != 0 {
				t.Errorf("a former takeover acted: resumed %d, stops %d, drained %v, restored %q", ui.resumed, ui.terminalStops, ui.drained, ui.restored)
			}
			if _, err := call(stranger, `{"action":"setProgramStatus","status":{"state":"done"}}`); err != nil || len(ui.programStatusLog) != 0 {
				t.Errorf("a stranger's program status: %v, %v", err, ui.programStatusLog)
			}

			size, err := call(owner, `{"action":"terminalStart","lease":7,"generation":3}`)
			if err != nil || string(size.Result) != `{"columns":100,"rows":30}` {
				t.Fatalf("terminalStart: %v, %+v", err, size)
			}
			ui.onInput("a", false)
			ui.onInput("\x1b[97u", true)
			ui.onResize(120, 40)
			for _, want := range [][2]string{
				{NotifyTerminalInput, `{"data":"a","kittyProtocolActive":false,"generation":3,"seq":1}`},
				{NotifyTerminalInput, `{"data":"\u001b[97u","kittyProtocolActive":true,"generation":3,"seq":2}`},
				{NotifyTerminalResize, `{"columns":120,"rows":40,"generation":3}`},
			} {
				if got := next(); got.Method != want[0] || string(got.Args) != want[1] {
					t.Errorf("received %s %s, want %s %s", got.Method, got.Args, want[0], want[1])
				}
			}
			// A stranger's write is dropped even while it shows a custom overlay, which lets it write when nobody holds the terminal.
			bridge.customOverlays[customOverlayOwnerPrefix("agents", stranger)+"custom-1"] = &overlayProxy{}
			bridge.customOverlays[customOverlayOwnerPrefix("agents", owner)+"custom-1"] = &overlayProxy{}
			write(stranger, "stranger", 0)
			write(owner, "\x1b[?1049h", 7)
			if _, err := call(owner, `{"action":"setProgramStatus","lease":7,"status":{"state":"working","app":"agents"}}`); err != nil {
				t.Fatal(err)
			}
			if _, err := call(owner, `{"action":"drain","lease":7,"maxMs":1000,"idleMs":50}`); err != nil {
				t.Fatal(err)
			}
			if _, err := call(owner, `{"action":"restoreOnExit","lease":7,"before":"b","after":"a"}`); err != nil || !slices.Equal(ui.restored, []string{"b|a"}) {
				t.Fatalf("restoreOnExit: %v, %q", err, ui.restored)
			}
			if _, err := call(owner, `{"action":"terminalStop","lease":7}`); err != nil {
				t.Fatal(err)
			}
			if want := []string{"\x1b[?1049h"}; !slices.Equal(writes(), want) {
				t.Errorf("writes = %q, want %q", writes(), want)
			}
			if ui.drained != [2]time.Duration{time.Second, 50 * time.Millisecond} || ui.terminalStops != 1 || len(ui.programStatusLog) != 1 || ui.programStatusLog[0] != (tui.ProgramStatus{State: tui.ProgramStateWorking, App: "agents"}) {
				t.Errorf("drained %v, stops %d, status %+v", ui.drained, ui.terminalStops, ui.programStatusLog)
			}

			// The overlay of the former owner is gone in one case and retired, still registered, in the other: its late writes go nowhere either way.
			bridge.customOverlays = map[string]extension.RemoteOverlayHandle{}
			takeBack(bridge, owner)
			pollUntil(t, testbudget.Wait(t), "the host did not take the terminal back", func() bool { return !bridge.terminal.isOwner(owner) })
			bridge.terminal.mu.Lock() // the release resumes the UI under mu
			//lint:ignore SA2001 the empty critical section is the wait.
			bridge.terminal.mu.Unlock() //nolint:staticcheck // SA2001: see above.
			bridge.customOverlays[customOverlayOwnerPrefix("agents", owner)+"custom-1"] = &overlayProxy{}
			write(owner, "late frame", 7)
			ui.onInput("late", false)
			if _, err := call(owner, `{"action":"setProgramStatus","lease":7,"status":{"state":"done"}}`); err != nil {
				t.Fatal(err)
			}
			if _, err := call(owner, `{"action":"terminalStop","lease":7}`); err != nil {
				t.Errorf("a former owner's terminalStop: %v", err)
			}
			if _, err := call(owner, `{"action":"terminalStart","lease":7}`); err == nil {
				t.Error("a former owner started the terminal")
			}
			ui.mu.Lock()
			resumed, statuses := ui.resumed, len(ui.programStatusLog)
			ui.mu.Unlock()
			if resumed != 1 || statuses != 1 || !slices.Equal(writes(), []string{"\x1b[?1049h"}) {
				t.Errorf("resumed %d, statuses %d, writes %q", resumed, statuses, writes())
			}

			// The same connection takes over again while the component of the earlier takeover still runs: what that one says reaches nothing of the later one.
			if _, err := call(owner, `{"action":"stop","lease":8}`); err != nil {
				t.Fatal(err)
			}
			// A retired generation keeps no takeover, also one it asks for after its retirement.
			if owner.terminalRetired.Load() {
				ui.mu.Lock()
				defer ui.mu.Unlock()
				if bridge.terminal.isOwner(owner) || ui.resumed != 2 {
					t.Errorf("a retired generation holds the terminal: held %v, resumed %d", bridge.terminal.isOwner(owner), ui.resumed)
				}
				return
			}
			write(owner, "former frame", 7)
			write(owner, "unmarked", 0)
			for _, args := range []string{`{"action":"start","lease":7}`, `{"action":"terminalStop","lease":7}`, `{"action":"drain","lease":7,"maxMs":1}`, `{"action":"restoreOnExit","lease":7}`, `{"action":"setProgramStatus","lease":7,"status":{"state":"done"}}`} {
				if _, err := call(owner, args); err != nil {
					t.Errorf("a former takeover's %s: %v", args, err)
				}
			}
			_, _ = call(owner, `{"action":"terminalStart","lease":7}`)
			ui.mu.Lock()
			resumed, statuses, stops, drained, restored := ui.resumed, len(ui.programStatusLog), ui.terminalStops, ui.drained, len(ui.restored)
			ui.mu.Unlock()
			if !bridge.terminal.isOwner(owner) || resumed != 1 || statuses != 1 || stops != 1 || drained[0] != time.Second || restored != 1 || !slices.Equal(writes(), []string{"\x1b[?1049h"}) {
				t.Errorf("after the former takeover spoke: held %v, resumed %d, statuses %d, stops %d, drained %v, restored %d, writes %q", bridge.terminal.isOwner(owner), resumed, statuses, stops, drained, restored, writes())
			}
			write(owner, "later frame", 8)
			if _, err := call(owner, `{"action":"start","lease":8}`); err != nil {
				t.Fatal(err)
			}
			if got := writes(); got[len(got)-1] != "later frame" || ui.resumed != 2 {
				t.Errorf("the later takeover: writes %q, resumed %d", got, ui.resumed)
			}
			select {
			case notify := <-received:
				t.Errorf("a former owner received %s %s", notify.Method, notify.Args)
			case notify := <-strangerReceived:
				t.Errorf("a stranger received %s %s", notify.Method, notify.Args)
			case <-time.After(100 * time.Millisecond):
			}
		})
	}
}

// pi-extensible-workflows' /agents runs Pi's real TuiAltScreen on tui.terminal behind a proxy that wraps the start callbacks (Issue #680).
func TestNodeAltScreenTakesOverTheHandedOffTerminal(t *testing.T) {
	nodeCellRequireNode(t)
	script := `
import assert from "node:assert/strict";
import { EventEmitter } from "node:events";
import { Runtime } from "./runtime-node/runtime.mjs";
import { TuiAltScreen, ProcessTerminal, matchesKey, isKittyProtocolActive } from "./runtime-node/shims/pi-tui.mjs";

const log = [];
const writes = () => log.filter(entry => entry.write !== undefined).map(entry => entry.write);
const actions = () => log.filter(entry => entry.action !== undefined).map(entry => entry.action);
const runtime = new Runtime("agents");
runtime.ready = { width: 100, height: 30, mode: "tui" };
const closers = new Map();
let refuse = false;
let restored;
const answer = (method, args) => {
  log.push({ action: args.action, args });
  if (refuse && args.action === "terminalStart") throw new Error("extension does not own the terminal");
  if (args.action === "start" && restored) return restored;
  return args.action === "terminalStart" ? { columns: runtime.ready.width, rows: runtime.ready.height } : {};
};
runtime.conn = { closed: false, socket: new EventEmitter(), callSync: answer, call: async (method, args) => answer(method, args) };
runtime.callSync = answer;
runtime.notify = (method, args) => {
  if (method === "ui.terminal.write") log.push({ write: args.data, lease: args.lease });
  else log.push({ method, args });
  if (method === "ui.custom.close") closers.get(args.key)();
};
runtime.fireAndForget = runtime.notify;
runtime.call = (method, args) => new Promise(resolve => { closers.set(args.key, resolve); });
runtime.requestOverlayFrames = () => {};

const generation = () => log.findLast(entry => entry.action === "terminalStart").args.generation;
let seq = 0;
const input = (data, kittyProtocolActive = false, sent = generation()) => runtime.handleNotify({ method: "ui.terminal.input", args: { data, kittyProtocolActive, generation: sent, seq: ++seq } });
const acked = () => log.filter(entry => entry.method === "ui.terminal.ack").map(entry => entry.args.seq);
const settle = () => new Promise(resolve => setTimeout(resolve, 60));

const seen = [], handled = [];
let resized = 0, alt, terminal;
const opened = runtime.openCustomOverlay((tui, _theme, _keybindings, done) => {
  tui.stop({ preserveScreen: true });
  terminal = new Proxy(tui.terminal, {
    get(target, property) {
      if (property === "start") return (onInput, onResize) => target.start(data => { seen.push(data); onInput(data); }, () => { resized++; onResize(); });
      return Reflect.get(target, property, target);
    },
  });
  alt = new TuiAltScreen(terminal, tui.getShowHardwareCursor(), undefined, {});
  const component = {
    render: () => Array.from({ length: 100 }, (_, i) => "line " + i),
    handleInput(data) {
      if (!matchesKey(data, "escape")) return handled.push(data);
      alt.stop({ preserveScreen: true });
      tui.start();
      tui.renderNow(false);
      done("left");
    },
    invalidate() {},
  };
  alt.addChild(component);
  alt.setFocus(component);
  alt.start();
  return { render: () => [], invalidate() {} };
});
await settle();
assert.deepEqual(actions(), ["stop", "getShowHardwareCursor", "terminalStart"]);
assert.equal(log.find(entry => entry.action === "stop").args.preserveScreen, true);
assert.ok(writes()[0].includes("\x1b[?1049h"), "the alternate screen is entered before the terminal starts: " + JSON.stringify(writes()[0]));
assert.ok(writes().some(data => data.includes("line 99")), "no frame reached the terminal");
const lease = log.find(entry => entry.action === "stop").args.lease;
assert.ok(lease > 0 && log.find(entry => entry.action === "terminalStart").args.lease === lease);
assert.ok(log.filter(entry => entry.write !== undefined).every(entry => entry.lease === lease));

// Keys and the wheel.
input("j");
assert.deepEqual([seen.at(-1), handled.at(-1)], ["j", "j"]);
const top = alt.viewportTop;
input("\x1b[<64;10;5M");
assert.ok(alt.viewportTop < top, "the wheel did not scroll: " + top + " -> " + alt.viewportTop);

// The keyboard protocol state the host negotiated reaches the terminal and pi-tui's own key matching with no key behind it, and its reset does.
assert.equal(matchesKey("\n", "shift+enter"), false);
const keys = seen.length;
input("", true);
assert.ok(terminal.kittyProtocolActive && isKittyProtocolActive() && matchesKey("\n", "shift+enter"));
input("", false);
assert.ok(!terminal.kittyProtocolActive && !isKittyProtocolActive());
assert.equal(seen.length, keys, "a state frame reached onInput");
input("\x1b[106u", true);
assert.equal(handled.at(-1), "\x1b[106u");
assert.ok(terminal.kittyProtocolActive && isKittyProtocolActive() && matchesKey("\n", "shift+enter"));

// A resize: the geometry first, then onResize.
runtime.handleNotify({ method: "ui.terminal.resize", args: { columns: 120, rows: 40, generation: generation() } });
assert.deepEqual([terminal.columns, terminal.rows, process.stdout.columns, process.stdout.rows, resized], [120, 40, 120, 40, 1]);
await settle();
assert.equal(alt.getScreenLines().length, 40);

// Every method that only writes produces the bytes of Pi's ProcessTerminal.
const real = new ProcessTerminal();
const captured = run => {
  const original = process.stdout.write;
  let out = "";
  process.stdout.write = chunk => { out += chunk; return true; };
  try { run(); } finally { process.stdout.write = original; }
  return out;
};
for (const [name, ...args] of [["write", "raw"], ["moveBy", 3], ["moveBy", -2], ["moveBy", 0], ["hideCursor"], ["showCursor"], ["clearLine"], ["clearFromCursor"], ["clearScreen"], ["setTitle", "a\x07b\x1bc"], ["setProgress", true], ["setProgress", false]]) {
  const want = captured(() => real[name](...args));
  const mark = writes().length;
  terminal[name](...args);
  assert.equal(writes().slice(mark).join(""), want, name);
}
terminal.setProgramStatus({ state: "blocked", kind: "question" });
assert.deepEqual(log.at(-1).args, { action: "setProgramStatus", lease, status: { state: "blocked", app: undefined, kind: "question", message: undefined } });
await terminal.drainInput(20, 5);
assert.deepEqual(log.at(-1).args, { action: "drain", lease, maxMs: 20, idleMs: 5 });
assert.equal(terminal.kittyProtocolActive, false);

// The exit handler of Pi's screen reaches the host as one call with its prefix and suffix. It only writes: the terminal stays started and takes input.
const exitMark = log.length;
alt.exitRestoreHandler();
const exiting = log.slice(exitMark);
assert.deepEqual(exiting.map(entry => entry.action ?? "notify"), ["restoreOnExit"], JSON.stringify(exiting));
assert.ok(exiting[0].args.before.includes("\x1b[?1000l"), JSON.stringify(exiting[0]));
assert.ok(exiting[0].args.after.includes("\x1b[?1049l"), JSON.stringify(exiting[0]));
terminal.setProgress(true);
terminal.restoreOnExit("b", "a");
assert.deepEqual(log.at(-1).args, { action: "restoreOnExit", lease, before: "b\x1b]9;4;0\x07", after: "a" });
terminal.setProgress(false);
input("still");
assert.deepEqual([seen.at(-1), handled.at(-1)], ["still", "still"]);

// Every chunk that reached the terminal is acknowledged under the takeover's lease; a frame with the protocol state alone carries none.
assert.ok(log.filter(entry => entry.method === "ui.terminal.ack").every(entry => entry.args.lease === lease));
assert.deepEqual(acked().slice(-2), [seq - 1, seq]);
// The window has its old size again when the TUI starts, which only the reply says.
restored = { columns: 100, rows: 30 };

// Leaving: Pi's order, the terminal stopped before the alternate screen is left and the TUI started last.
const mark = log.length;
input("\x1b");
const leaving = log.slice(mark);
const stopped = leaving.findIndex(entry => entry.action === "terminalStop");
const left = leaving.findIndex(entry => entry.write?.includes("\x1b[?1049l"));
const started = leaving.findIndex(entry => entry.action === "start");
assert.ok(stopped >= 0 && stopped < left && left < started, JSON.stringify(leaving));
assert.equal(await opened, "left");
assert.deepEqual([runtime.ready.width, runtime.ready.height, process.stdout.columns, process.stdout.rows], [100, 30, 100, 30]);
assert.deepEqual(log.filter(entry => entry.method === "ui.terminal.ack").at(-1).args.seq, seq, "the key that leaves was not acknowledged before onInput ran");
restored = undefined;
runtime.ready.width = 120;
const count = seen.length;
const earlier = generation();
const taken = acked().length;
input("x");
assert.equal(seen.length, count, "input reached a stopped terminal");
assert.equal(acked().length, taken, "input to a stopped terminal was acknowledged: the host would not give it to the next reader");
assert.ok(!log.some(entry => entry.method === "ui.onTerminalInput"), "the takeover registered a host input listener");

// An in-place editor stops and starts the terminal again and again; a callback that throws gives the terminal back.
log.length = 0;
const received = [];
let delayed;
const failing = runtime.openCustomOverlay((tui) => {
  tui.stop();
  tui.terminal.start(data => received.push("first " + data), () => {});
  delayed = generation();
  tui.terminal.stop();
  tui.terminal.stop();
  tui.terminal.start(data => { received.push(data); if (data === "!") throw new Error("boom"); }, () => {});
  return { render: () => [], invalidate() {} };
});
failing.catch(() => {});
await settle();
assert.deepEqual(actions(), ["stop", "terminalStart", "terminalStop", "terminalStart"]);
// The host tells this takeover from the one before it by its lease.
assert.ok(log[0].args.lease !== lease, "two takeovers share the lease " + lease);
const generationBefore = generation();
// Frames queued for the first start, or for the takeover before this one, arrive late. They stay unacknowledged: the host sends its own to the next reader.
const takenBefore = acked().length;
for (const sent of [delayed, earlier]) {
  assert.notEqual(sent, generation());
  input("stale", false, sent);
  runtime.handleNotify({ method: "ui.terminal.resize", args: { columns: 7, rows: 7, generation: sent } });
}
assert.equal(runtime.ready.width, 120);
assert.equal(acked().length, takenBefore);
// Another component's start that the host refuses leaves this one's input where it was.
const bystander = runtime.openCustomOverlay((tui) => {
  tui.stop();
  refuse = true;
  assert.throws(() => tui.terminal.start(() => received.push("bystander"), () => {}), /does not own/);
  refuse = false;
  return { render: () => [], invalidate() {} };
});
bystander.catch(() => {});
await settle();
log.push({ action: "terminalStart", args: { generation: generationBefore } });
input("y");
input("!");
assert.deepEqual(received, ["y", "!"]);
assert.equal(actions().at(-1), "start");
await assert.rejects(failing, /boom/);

process.exit(0);
`
	out, err := exec.CommandContext(t.Context(), "node", "--input-type=module", "--eval", script).CombinedOutput()
	if err != nil {
		t.Fatalf("node alternate screen takeover: %v\n%s", err, strings.TrimSpace(string(out)))
	}
}

// The members of a packed cell share pi-tui's key state. A drainInput of an earlier generation that resolves late leaves the state of the terminal started
// since alone, and the keyed terminal's own drain still clears it.
func TestNodeTerminalLateDrainKeepsTheNewerKeyState(t *testing.T) {
	nodeCellRequireNode(t)
	const script = `
import assert from "node:assert/strict";
import { EventEmitter } from "node:events";
import { Runtime } from "./runtime-node/runtime.mjs";
import { isKittyProtocolActive } from "./runtime-node/shims/pi-tui.mjs";

async function member(name) {
  const runtime = new Runtime(name);
  runtime.ready = { width: 100, height: 30, mode: "tui" };
  const answer = (_method, args) => args.action === "terminalStart" ? { columns: 100, rows: 30 } : {};
  let terminal, drained;
  runtime.conn = { closed: false, socket: new EventEmitter(), callSync: answer, call: () => new Promise(resolve => { drained = resolve; }) };
  runtime.callSync = answer;
  runtime.notify = () => {};
  runtime.call = () => new Promise(() => {});
  runtime.requestOverlayFrames = () => {};
  void runtime.openCustomOverlay((tui) => {
    tui.stop();
    terminal = tui.terminal;
    terminal.start(() => {}, () => {});
    return { render: () => [], invalidate() {} };
  });
  await new Promise(resolve => setTimeout(resolve, 30));
  runtime.handleNotify({ method: "ui.terminal.input", args: { data: "", kittyProtocolActive: true, generation: 1, seq: 1 } });
  return { terminal, drain() { const done = terminal.drainInput(); return async () => { drained({}); await done; }; } };
}

const former = await member("former");
const lateDrain = former.drain();
const current = await member("current");
await lateDrain();
assert.deepEqual([isKittyProtocolActive(), current.terminal.kittyProtocolActive, former.terminal.kittyProtocolActive], [true, true, false]);
await current.drain()();
assert.deepEqual([isKittyProtocolActive(), current.terminal.kittyProtocolActive], [false, false]);
process.exit(0);
`
	out, err := exec.CommandContext(t.Context(), "node", "--input-type=module", "--eval", script).CombinedOutput()
	if err != nil {
		t.Fatalf("late drain over a newer terminal: %v\n%s", err, strings.TrimSpace(string(out)))
	}
}

// The progress keepalive ends with its connection and writes nothing to it. end() also runs from the connection's close event, and a write on a closed socket
// throws, as ProviderSocket.write does: thrown there or from the keepalive's timer, it ends a packed process with every extension in it. A component that never
// called tui.stop() has no close listener, and its failure ends its keepalive.
func TestNodeTerminalProgressSurvivesAClosedConnection(t *testing.T) {
	nodeCellRequireNode(t)
	const script = `
import assert from "node:assert/strict";
import { EventEmitter } from "node:events";
import { Runtime } from "./runtime-node/runtime.mjs";

const runtime = new Runtime("progress");
runtime.ready = { width: 100, height: 30, mode: "tui" };
const socket = new EventEmitter();
let writes = 0, gone = false;
socket.write = () => {
  if (gone) throw new Error("connection closed");
  writes++;
  return true;
};
runtime.conn = runtime.attachConnection(socket);
runtime.conn.callSync = runtime.callSync = (_method, args) => args.action === "terminalStart" ? { columns: 100, rows: 30 } : {};
runtime.conn.call = runtime.call = () => new Promise(() => {});
runtime.requestOverlayFrames = () => {};
const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
void runtime.openCustomOverlay((tui) => {
  const terminal = tui.terminal;
  FACTORY
}).catch(() => {});
await wait(30);
assert.ok(writes > 0, "no write reached the connection");
if (FAILED) {
  const after = writes;
  await wait(1100);
  assert.equal(writes, after, "the keepalive of the failed component still runs");
}
const before = writes;
gone = true;
socket.emit("close");
assert.equal(runtime.conn.closed, true);
// The keepalive is off: nothing writes a second later.
await wait(1100);
assert.equal(writes, before);
process.exit(0);
`
	const component = "return { render: () => [], invalidate() {} };"
	for name, c := range map[string]struct {
		factory string
		failed  string
	}{
		"takeover":                 {"tui.stop(); terminal.start(() => {}, () => {}); terminal.setProgress(true); " + component, "false"},
		"mounted without tui.stop": {"terminal.setProgress(true); " + component, "false"},
		"threw without tui.stop":   {`terminal.setProgress(true); throw new Error("boom");`, "true"},
		"null without tui.stop":    {"terminal.setProgress(true); return null;", "true"},
	} {
		t.Run(name, func(t *testing.T) {
			source := strings.NewReplacer("FACTORY", c.factory, "FAILED", c.failed).Replace(script)
			out, err := exec.CommandContext(t.Context(), "node", "--input-type=module", "--eval", source).CombinedOutput()
			if err != nil {
				t.Fatalf("node progress over a closed connection: %v\n%s", err, strings.TrimSpace(string(out)))
			}
		})
	}
}

// The progress sign of a component that never called tui.stop() is cleared before the host hears that the component closed and takes no more of its writes.
func TestNodeTerminalProgressIsClearedBeforeItsComponentCloses(t *testing.T) {
	nodeCellRequireNode(t)
	const script = `
import assert from "node:assert/strict";
import { Runtime } from "./runtime-node/runtime.mjs";

const runtime = new Runtime("progress");
runtime.ready = { width: 100, height: 30, mode: "tui" };
runtime.conn = { closed: false };
runtime.call = runtime.conn.call = () => new Promise(() => {});
runtime.requestOverlayFrames = () => {};
const log = [];
runtime.notify = (method, args) => { if (method !== "ui.custom.render") log.push(method === "ui.terminal.write" ? args.data : method); };
let finish;
void runtime.openCustomOverlay((tui, _theme, _keybindings, done) => {
  finish = done;
  tui.terminal.setProgress(true);
  return { render: () => [], invalidate() {}, dispose() { tui.terminal.setProgress(false); } };
}).catch(() => {});
await new Promise((resolve) => setTimeout(resolve, 30));
finish("ok");
assert.deepEqual(log, ["\x1b]9;4;3\x07", "\x1b]9;4;0\x07", "ui.custom.close"]);
process.exit(0);
`
	out, err := exec.CommandContext(t.Context(), "node", "--input-type=module", "--eval", script).CombinedOutput()
	if err != nil {
		t.Fatalf("node progress of a closed component: %v\n%s", err, strings.TrimSpace(string(out)))
	}
}

// An owner that stops reading fills its connection's writer queue. What its terminal receives is queued without waiting, so the caller, the owner loop in
// production, stays free to take the terminal back, and an owner too far behind loses it.
func TestTerminalFramesDoNotWaitForAStalledOwner(t *testing.T) {
	hostSide, extSide := net.Pipe() // nothing reads extSide
	owner := NewConn("stalled", hostSide)
	owner.Start(t.Context())
	t.Cleanup(func() {
		_ = extSide.Close()
		_ = owner.Close("test done")
	})
	ui := &fakeTerminalUI{}
	bridge := NewUIBridge(func() {})
	bridge.uiCtx, bridge.uiReady = ui, true
	bridge.extConns["agents"] = owner
	takeOver := func() {
		t.Helper()
		for _, args := range []string{`{"action":"stop"}`, `{"action":"terminalStart","generation":1}`} {
			if _, err := bridge.handleCall(t.Context(), "agents", owner, &CallPayload{Method: "ui.terminal", Args: json.RawMessage(args)}); err != nil {
				t.Fatal(err)
			}
		}
	}
	// deliver sends more frames than the writer queue holds and fails when one waits.
	deliver := func(frames int) {
		t.Helper()
		done := make(chan struct{})
		go func() {
			defer close(done)
			ui.mu.Lock()
			onInput := ui.onInput
			ui.mu.Unlock()
			for range frames {
				onInput("x", false)
			}
		}()
		select {
		case <-done:
		case <-time.After(testbudget.Wait(t)):
			t.Fatal("delivering input to a stalled owner waited")
		}
	}
	resumed := func(want int) {
		t.Helper()
		pollUntil(t, testbudget.Wait(t), fmt.Sprintf("the terminal was not resumed %d times", want), func() bool { return ui.resumes() == want })
	}

	takeOver()
	deliver(1000)
	resumed(0)
	bridge.ResetExtensionUI()
	resumed(1)

	// The callback of the lease that ended is called on and on while the same connection holds a later one: it ends nothing.
	ui.mu.Lock()
	former := ui.onInput
	ui.mu.Unlock()
	takeOver()
	for range 2 * terminalBacklog {
		former("x", false)
	}
	bridge.terminal.mu.Lock()
	revoked := bridge.terminal.lease == nil || bridge.terminal.lease.Err() != nil
	bridge.terminal.mu.Unlock()
	if revoked || !bridge.terminal.isOwner(owner) {
		t.Fatal("a callback of an ended lease took back the later one")
	}

	// An owner that is behind holds the reader instead of losing the terminal: Pi's unread bytes wait on stdin.
	ui.mu.Lock()
	onInput := ui.onInput
	ui.mu.Unlock()
	var full <-chan struct{}
	for sent := 1; sent <= terminalBacklog; sent++ {
		if full = onInput("x", false); (full != nil) != (sent == terminalBacklog) {
			t.Fatalf("input %d: held %v", sent, full != nil)
		}
	}
	closed := func() bool {
		select {
		case <-full:
			return true
		default:
			return false
		}
	}
	if closed() {
		t.Fatal("the reader was let on with nothing taken")
	}
	bridge.handleEditorNotify("agents", owner, &NotifyPayload{Method: NotifyTerminalAck, Args: json.RawMessage(`{"seq":1}`)})
	if !closed() {
		t.Fatal("the reader stays held after the owner took input")
	}
	resumed(1)
}

// handoffCalls drives one bridge with a fake UI and one owner, and returns the frames that reach the owner.
func handoffCalls(t *testing.T, ui *fakeTerminalUI) (*UIBridge, *Conn, <-chan NotifyPayload, func(string) *CallResultPayload) {
	t.Helper()
	owner, received := terminalEnvelopes(t, "owner")
	bridge := NewUIBridge(func() {})
	bridge.uiCtx, bridge.uiReady = ui, true
	bridge.extConns["agents"] = owner
	return bridge, owner, received, func(args string) *CallResultPayload {
		t.Helper()
		result, err := bridge.handleCall(t.Context(), "agents", owner, &CallPayload{Method: "ui.terminal", Args: json.RawMessage(args)})
		if err != nil {
			t.Fatalf("%s: %v", args, err)
		}
		return result
	}
}

// Keys queued to an owner when it stops are not lost: they reach its restarted terminal, then PiG's editor, in order and ahead of newer input. Only a
// takeover the host revoked drops them.
func TestTerminalTypeAheadGoesToTheNextReader(t *testing.T) {
	ui := &fakeTerminalUI{}
	bridge, owner, received, call := handoffCalls(t, ui)
	next := func() terminalInput {
		t.Helper()
		select {
		case notify := <-received:
			var input terminalInput
			if err := json.Unmarshal(notify.Args, &input); err != nil {
				t.Fatal(err)
			}
			return input
		case <-time.After(testbudget.Wait(t)):
			t.Fatal("the owner received nothing")
			return terminalInput{}
		}
	}
	expect := func(generation uint64, data ...string) {
		t.Helper()
		for _, want := range data {
			if got := next(); got.Data != want || got.Generation != generation {
				t.Fatalf("received %q of start %d, want %q of start %d", got.Data, got.Generation, want, generation)
			}
		}
	}
	call(`{"action":"stop","lease":1}`)
	call(`{"action":"terminalStart","lease":1,"generation":1}`)
	for _, data := range []string{"a", "b", "c"} {
		ui.onInput(data, false)
	}
	expect(1, "a", "b", "c")
	bridge.handleEditorNotify("agents", owner, &NotifyPayload{Method: NotifyTerminalAck, Args: json.RawMessage(`{"lease":1,"seq":1}`)})
	former := ui.onInput
	call(`{"action":"terminalStop","lease":1}`)
	former("d", false)
	expect(1, "d")
	call(`{"action":"terminalStart","lease":1,"generation":2}`)
	ui.onInput("e", false)
	expect(2, "b", "c", "d", "e")
	// A second start of a started terminal replaces the callbacks and repeats nothing.
	call(`{"action":"terminalStart","lease":1,"generation":2}`)
	ui.onInput("f", false)
	expect(2, "f")
	bridge.handleEditorNotify("agents", owner, &NotifyPayload{Method: NotifyTerminalAck, Args: json.RawMessage(`{"lease":1,"seq":2}`)})
	if got := call(`{"action":"start","lease":1}`); string(got.Result) != `{"columns":90,"rows":20}` {
		t.Errorf("tui.start reports %s", got.Result)
	}
	if want := []string{"c", "d", "e", "f"}; !slices.Equal(ui.typeAhead[0], want) {
		t.Errorf("tui.start reads %q first, want %q", ui.typeAhead[0], want)
	}

	call(`{"action":"stop","lease":2}`)
	call(`{"action":"terminalStart","lease":2,"generation":3}`)
	ui.onInput("lost", false)
	bridge.ResetExtensionUI()
	call(`{"action":"start","lease":2}`)
	bridge.terminal.mu.Lock() // the release resumes the UI under mu
	//lint:ignore SA2001 the empty critical section is the wait.
	bridge.terminal.mu.Unlock() //nolint:staticcheck // SA2001: see above.
	ui.mu.Lock()
	defer ui.mu.Unlock()
	if ui.resumed != 2 || len(ui.typeAhead[1]) != 0 {
		t.Errorf("a revoked takeover: resumed %d, type-ahead %q", ui.resumed, ui.typeAhead)
	}
}

func TestTerminalResetDuringASuspendIsNotMissed(t *testing.T) {
	for name, takeBack := range map[string]func(b *UIBridge, owner *Conn){
		"reset":      func(b *UIBridge, _ *Conn) { b.ResetExtensionUI() },
		"retirement": func(b *UIBridge, owner *Conn) { b.RetireExtensionConn("agents", owner) },
	} {
		t.Run(name, func(t *testing.T) {
			ui := &fakeTerminalUI{}
			bridge, owner, _, call := handoffCalls(t, ui)
			ui.suspending = func() { takeBack(bridge, owner) }
			call(`{"action":"stop","lease":1}`)
			ui.mu.Lock()
			defer ui.mu.Unlock()
			if ui.resumed != 1 || bridge.terminal.isOwner(owner) {
				t.Fatalf("the terminal is still the outgoing extension's: resumed %d", ui.resumed)
			}
		})
	}
}

// Esc or a session switch while the owner loop stops the TUI leaves the runtime believing it never stopped, so the host gives the terminal back itself.
func TestTerminalStopCancelledDuringASuspendIsGivenBack(t *testing.T) {
	ui := &fakeTerminalUI{}
	bridge, owner, _, _ := handoffCalls(t, ui)
	ctx, cancel := context.WithCancel(t.Context())
	ui.suspending = cancel
	_, err := bridge.handleCall(ctx, "agents", owner, &CallPayload{Method: "ui.terminal", Args: json.RawMessage(`{"action":"stop","lease":1}`)})
	ui.mu.Lock()
	defer ui.mu.Unlock()
	if !errors.Is(err, context.Canceled) || ui.resumed != 1 || bridge.terminal.isOwner(owner) {
		t.Fatalf("stop: %v, resumed %d, held %v", err, ui.resumed, bridge.terminal.isOwner(owner))
	}
}

// tui.start() without terminal.stop() leaves the reader delivering until the owner loop takes the terminal back: what it reads until then is given back too.
func TestTerminalInputDuringAGiveBackIsKept(t *testing.T) {
	ui := &fakeTerminalUI{}
	_, _, _, call := handoffCalls(t, ui)
	call(`{"action":"stop","lease":1}`)
	call(`{"action":"terminalStart","lease":1,"generation":1}`)
	ui.onInput("a", false)
	ui.resuming = func() { ui.onInput("late", false) }
	call(`{"action":"start","lease":1}`)
	ui.mu.Lock()
	defer ui.mu.Unlock()
	if len(ui.typeAhead) != 1 || !slices.Equal(ui.typeAhead[0], []string{"a", "late"}) {
		t.Fatalf("tui.start reads %q first, want a and late", ui.typeAhead)
	}
}

// A call that looked for a drain before the drain registered waits for mu all the same: the drain ends at its registration.
func TestTerminalDrainRegisteredAfterACallLookedEndsAtOnce(t *testing.T) {
	ui := &fakeTerminalUI{hold: true}
	bridge, owner, _, call := handoffCalls(t, ui)
	call(`{"action":"stop","lease":1}`)
	bridge.terminal.endDrain(1) // the other call has looked and found no drain
	drained := make(chan error, 1)
	go func() {
		_, err := bridge.handleCall(t.Context(), "agents", owner, &CallPayload{Method: "ui.terminal", Args: json.RawMessage(`{"action":"drain","lease":1,"maxMs":600000,"idleMs":600000}`)})
		drained <- err
	}()
	select {
	case err := <-drained:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(testbudget.Wait(t) / 4):
		t.Fatal("the drain holds up the call that waits for it")
	}
	bridge.terminal.endDrain(-1)
	// With that call done, a drain runs its wait again.
	ui.mu.Lock()
	ui.drained = [2]time.Duration{}
	ui.mu.Unlock()
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		_, err := bridge.handleCall(ctx, "agents", owner, &CallPayload{Method: "ui.terminal", Args: json.RawMessage(`{"action":"drain","lease":1,"maxMs":600000,"idleMs":600000}`)})
		drained <- err
	}()
	select {
	case err := <-drained:
		t.Fatalf("a later drain ended at once: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	cancel()
	<-drained
}

// The runtime's synchronous calls block its main thread, so none of them waits out a drainInput nobody awaits.
func TestTerminalDrainDoesNotHoldUpItsTakeover(t *testing.T) {
	for _, action := range []string{"terminalStop", "start", "terminalStart", "restoreOnExit"} {
		t.Run(action, func(t *testing.T) {
			ui := &fakeTerminalUI{hold: true}
			bridge, owner, _, call := handoffCalls(t, ui)
			call(`{"action":"stop","lease":1}`)
			call(`{"action":"terminalStart","lease":1,"generation":1}`)
			async := func(args string) <-chan error {
				done := make(chan error, 1)
				go func() {
					_, err := bridge.handleCall(t.Context(), "agents", owner, &CallPayload{Method: "ui.terminal", Args: json.RawMessage(args)})
					done <- err
				}()
				return done
			}
			drained := async(`{"action":"drain","lease":1,"maxMs":600000,"idleMs":600000}`)
			pollUntil(t, testbudget.Wait(t)/4, "the drain did not start", ui.draining)
			for what, done := range map[string]<-chan error{action: async(`{"action":"` + action + `","lease":1,"generation":1}`), "drainInput": drained} {
				select {
				case err := <-done:
					if err != nil {
						t.Errorf("%s: %v", what, err)
					}
				case <-time.After(testbudget.Wait(t) / 8):
					t.Fatalf("%s still waits for the drain", what)
				}
			}
		})
	}
}

func TestTerminalDrainEndsWithTheLease(t *testing.T) {
	ui := &fakeTerminalUI{hold: true}
	bridge, owner, _, call := handoffCalls(t, ui)
	call(`{"action":"stop","lease":1}`)
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		_, _ = bridge.handleCall(t.Context(), "agents", owner, &CallPayload{Method: "ui.terminal", Args: json.RawMessage(`{"action":"drain","lease":1,"maxMs":600000,"idleMs":600000}`)})
	}()
	pollUntil(t, testbudget.Wait(t), "the drain did not start", ui.draining)
	_ = owner.Close("the extension died")
	select {
	case <-drained:
	case <-time.After(testbudget.Wait(t) / 4):
		t.Fatal("the drain outlived the extension")
	}
	pollUntil(t, testbudget.Wait(t)/4, "the terminal was not resumed", func() bool { return ui.resumes() == 1 })
}

// The method decides what its call may do: ui.externalEditor starts off its lane and only edits, and ui.terminal, whose lane the runtime's synchronous calls wait in, never does.
func TestTerminalMethodsKeepToTheirActions(t *testing.T) {
	EnableTerminalHandoff()
	ui := &fakeTerminalUI{}
	var h terminalHandoff
	owner := &Conn{done: make(chan struct{})}
	for _, tc := range []struct {
		args   string
		editor bool
	}{
		{`{"action":"stop","lease":1}`, true},
		{`{"action":"externalEditor","command":"vi"}`, false},
	} {
		if _, err := h.handle(t.Context(), ui, owner, json.RawMessage(tc.args), tc.editor); err == nil || err.Error() != "unknown terminal operation" {
			t.Errorf("%s, editor %v: %v", tc.args, tc.editor, err)
		}
	}
	if ui.stopped != 0 {
		t.Errorf("the UI was stopped %d times", ui.stopped)
	}
}
