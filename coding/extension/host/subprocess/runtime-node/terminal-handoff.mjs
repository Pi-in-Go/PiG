// customTerminal builds the TUI terminal lifecycle and raw-output bridge handed
// to ctx.ui.custom(factory(tui, theme, keybindings, done)) in Node/Bun
// extension subprocesses (Issue #680).
//
// Unlike Pi's in-process TUI, the live terminal descriptors stay in the Go
// host. Calling stop() asks the host to suspend its renderer and pause its
// input reader until start() is called, the overlay is disposed, or the
// connection closes.
export function customTerminal(runtime, overlay) {
  let active = false;
  let showHardwareCursor = false;
  let cursorKnown = false;

  const stop = () => {
    if (active) return;
    runtime.callSync("ui.terminal", { action: "stop" });
    active = true;
    runtime.conn?.socket?.once?.("close", start);
  };

  const start = () => {
    if (!active) return;
    active = false;
    runtime.conn?.socket?.off?.("close", start);
    // Release even if the request which called stop has been cancelled.
    if (runtime.conn && !runtime.conn.closed) {
      runtime.conn.callSync("ui.terminal", { action: "start" });
    }
  };

  const write = (data) => {
    if (overlay.disposed && !active) return;
    runtime.notify("ui.terminal.write", { key: overlay.key, data: String(data ?? "") });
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
    getShowHardwareCursor,
    setShowHardwareCursor,
    terminal: {
      stop,
      start,
      write,
    },
  };
}
