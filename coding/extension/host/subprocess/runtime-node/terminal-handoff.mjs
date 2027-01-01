import { setKittyProtocolActive } from "./shims/pi-dist/pi-tui/keys.js";
import { runtimeRequire as requireModule } from "./runtime-modules.mjs";
import { syncTerminalGeometry } from "./terminal-geometry.mjs";

const PROGRESS_ACTIVE = "\x1b]9;4;3\x07";
const PROGRESS_CLEAR = "\x1b]9;4;0\x07";

// The terminal whose start() pi-tui's key state follows. The members of a packed cell share pi-tui, so one that ends after another started leaves it alone.
let keyed;

// customTerminal builds the TUI terminal lifecycle handed to
// ctx.ui.custom(factory(tui, theme, keybindings, done)) in Node/Bun
// extension subprocesses (Issue #680): tui.stop(), tui.start() and Pi's
// Terminal (pi-tui terminal.ts) as tui.terminal.
//
// Unlike Pi's in-process TUI, the live terminal descriptors stay in the Go
// host. tui.stop() asks the host to suspend its renderer and pause its input
// reader until tui.start() is called, the overlay is disposed, or the
// connection closes. Between those, terminal.start() has the host enter raw
// mode and send what its one reader and decoder take from the terminal here.
export function customTerminal(runtime, overlay) {
  let active = false; // this component stopped the TUI and has not started it
  let lease; // names that takeover to the host, unique on this connection
  let stopped = false; // tui.stop() was ever called
  let handlers; // terminal.start()'s, until terminal.stop()
  let generation; // of the running terminal.start(), unique on this connection
  let draining = false;
  let kitty = false;
  let progress;
  let showHardwareCursor = false;
  let cursorKnown = false;

  const connected = () => Boolean(runtime.conn && !runtime.conn.closed);
  // Without a parent request: a cancelled handler still gets the terminal back.
  const host = (action, args) => runtime.conn.callSync("ui.terminal", { action, lease: active ? lease : undefined, ...args });

  const write = (data) => {
    if (overlay.disposed && !active) return;
    // The host drops the write of a takeover it has taken back.
    runtime.notify("ui.terminal.write", { key: overlay.key, data: String(data ?? ""), lease: active ? lease : undefined });
  };

  const setKitty = (value) => {
    kitty = value;
    setKittyProtocolActive(value);
  };

  const clearProgress = () => {
    if (progress === undefined) return false;
    clearInterval(progress);
    progress = undefined;
    return true;
  };

  // A closed connection takes no write, and end() also runs from its close event, where a throw ends the process.
  const endProgress = () => {
    if (clearProgress() && connected()) write(PROGRESS_CLEAR);
  };

  // end is what Pi's terminal.stop() does in this process.
  const end = () => {
    endProgress();
    if (!handlers) return false;
    handlers = undefined;
    if (runtime.terminalOwner === owner) runtime.terminalOwner = undefined;
    if (keyed === owner) {
      keyed = undefined;
      setKitty(false);
    }
    kitty = false;
    return true;
  };

  const start = () => {
    // Also without a takeover: a component that failed before tui.stop() has nothing else to end its progress keepalive.
    end();
    if (!active) return;
    active = false;
    runtime.conn?.socket?.off?.("close", start);
    // Release even if the request which called stop has been cancelled. The reply is the size now: the window may have changed while nothing told this process.
    if (connected()) resize(host("start", { lease }));
  };

  const stop = (options) => {
    if (active) return;
    lease = runtime.terminalLease = (runtime.terminalLease ?? 0) + 1;
    try {
      runtime.callSync("ui.terminal", { action: "stop", lease, preserveScreen: options?.preserveScreen === true });
    } catch (error) {
      // A request cancelled during the call may leave the TUI stopped with nobody to start it. A lease the host never gave is nothing to give back.
      active = true;
      start();
      throw error;
    }
    active = true;
    stopped = true;
    runtime.conn?.socket?.once?.("close", start);
  };

  const resize = (size) => {
    const ready = runtime.ready;
    if (!(size?.columns > 0 && size.rows > 0) || (size.columns === ready.width && size.rows === ready.height)) return;
    ready.width = size.columns;
    ready.height = size.rows;
    syncTerminalGeometry(ready);
    handlers?.onResize?.();
  };

  // A callback that throws ends Pi's process. Here it ends the takeover, so the user is not left typing into it, and fails the component.
  const deliver = (callback) => {
    try {
      callback();
    } catch (error) {
      start();
      overlay.reject?.(error instanceof Error ? error : new Error(String(error)));
    }
  };

  // owner is what the host's ui.terminal.input and ui.terminal.resize reach.
  // A frame the host queued for an earlier start is not this one's.
  const owner = {
    input({ data, kittyProtocolActive, generation: sent, seq }) {
      if (sent !== generation || !handlers) return;
      setKitty(kittyProtocolActive === true);
      // A frame without data only carries that state: the host's decoder consumed the terminal's reply.
      if (!data) return;
      // Taken on delivery, as Pi's read from stdin is, whatever onInput does next. The host gives what is not taken to the next reader.
      runtime.notify("ui.terminal.ack", { lease, seq });
      if (!draining) deliver(() => handlers.onInput?.(data));
    },
    resize(size) {
      if (size.generation === generation) deliver(() => resize(size));
    },
  };

  const terminal = {
    get columns() { return runtime.ready?.width || 80; },
    get rows() { return runtime.ready?.height || 24; },
    get kittyProtocolActive() { return kitty; },
    start(onInput, onResize) {
      if (!active) throw new Error("tui.terminal.start() needs tui.stop() first: PiG's renderer holds the terminal");
      if (!handlers) generation = runtime.terminalGeneration = (runtime.terminalGeneration ?? 0) + 1;
      handlers = { onInput, onResize };
      // Set before the call: input can follow its reply at once.
      const previous = runtime.terminalOwner;
      runtime.terminalOwner = owner;
      let size;
      try {
        size = host("terminalStart", { generation });
      } catch (error) {
        handlers = undefined;
        runtime.terminalOwner = previous;
        throw error;
      }
      keyed = owner;
      resize(size);
    },
    stop() {
      if (!stopped) throw new Error("tui.terminal.stop() needs tui.stop() first: PiG's renderer holds the terminal");
      if (end() && connected()) host("terminalStop");
    },
    async drainInput(maxMs = 1000, idleMs = 50) {
      if (!handlers || !connected()) return;
      draining = true;
      try {
        await runtime.conn.call("ui.terminal", { action: "drain", lease, maxMs, idleMs });
        // A drain of a stale generation resolves late too, and the members of a packed cell share pi-tui's key state: only the keyed terminal clears it.
        if (keyed === owner) setKitty(false);
        else kitty = false;
      } finally {
        draining = false;
      }
    },
    write,
    moveBy(lines) {
      if (lines > 0) write(`\x1b[${lines}B`);
      else if (lines < 0) write(`\x1b[${-lines}A`);
    },
    hideCursor() { write("\x1b[?25l"); },
    showCursor() { write("\x1b[?25h"); },
    clearLine() { write("\x1b[K"); },
    clearFromCursor() { write("\x1b[J"); },
    clearScreen() { write("\x1b[2J\x1b[H"); },
    setTitle(title) {
      const { replaceControlCharacters } = requireModule("./shims/pi-dist/pi-tui/utils.js");
      write(`\x1b]0;${replaceControlCharacters(title)}\x07`);
    },
    setProgress(on) {
      write(on ? PROGRESS_ACTIVE : PROGRESS_CLEAR);
      if (!on) clearProgress();
      else progress ??= setInterval(() => {
        // A component that never called tui.stop() has no close listener, and a write on a closed socket throws.
        if (connected()) write(PROGRESS_ACTIVE);
        else clearProgress();
      }, 1000);
    },
    // The host's terminal knows whether OSC 7501 is supported, and keeps the latest status until it does.
    setProgramStatus({ state, app, kind, message }) {
      if (connected()) host("setProgramStatus", { status: { state, app, kind, message } });
    },
    // Pi writes before, its own mode resets and after, synchronously, and changes nothing else. The keyboard protocol and the paste mode are the host's, so
    // the host writes all three, in a call that is complete when it returns.
    restoreOnExit(before, after) {
      if (!handlers || !connected()) return;
      try {
        host("restoreOnExit", { before: String(before) + (progress === undefined ? "" : PROGRESS_CLEAR), after: String(after) });
      } catch {
        // An exit handler never throws; the host restores the terminal when this process is gone.
      }
    },
  };

  const getShowHardwareCursor = () => {
    if (!cursorKnown && runtime.conn && !runtime.conn.closed && typeof runtime.callSync === "function") {
      try {
        const res = runtime.callSync("ui.terminal", { action: "getShowHardwareCursor" });
        showHardwareCursor = Boolean(res?.showHardwareCursor);
        cursorKnown = true;
      } catch {
        // Leave last known value when the host does not support the query.
      }
    }
    return showHardwareCursor;
  };

  const setShowHardwareCursor = (enabled) => {
    showHardwareCursor = enabled === true;
    cursorKnown = true;
    if (!overlay.disposed) {
      runtime.notify("ui.setShowHardwareCursor", { key: overlay.key, enabled: showHardwareCursor });
    }
  };

  return {
    stop,
    start,
    endProgress,
    getShowHardwareCursor,
    setShowHardwareCursor,
    terminal,
  };
}
