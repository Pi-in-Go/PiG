import { describe, expect, mock, test } from "bun:test";
mock.module("@pig-roam/app/v1/web", () => ({
  defineFacet: (setup) => ({ setup }),
}));
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { callLine, usedTerminal } from "./call-line.ts";
import { ensureStylesheet } from "./dom-utils.ts";
import { createEmptyPane } from "./empty-pane.ts";
import { createKeyRow, formatTmuxKeyName } from "./key-row.ts";
import { createMachineTerminalsPart } from "./machine-terminals-part.ts";
import { createNewButton } from "./new-terminal.ts";
import { createPaneButton } from "./pane-button.ts";
import { createTerminalFooter } from "./terminal-footer.ts";
import { createTerminalList } from "./terminal-list.ts";
import { computeUnseenSet, TerminalNameCache } from "./terminal-mark.ts";
import { createTerminalSwitcher } from "./terminal-switcher.ts";
import { MESSAGES, shortFolder } from "./messages.ts";
import { createTerminalView } from "./terminal-view.ts";
import { createTerminalsPane, parseTerminalRoute } from "./terminals-pane.ts";
import { registerTerminalToolCards, renderTerminalToolCard } from "./tool-cards.ts";

function makeSampleFrame(text = "pig-roam vt ready", cursorX = 14) {
  return {
    Dirty: "full",
    Cols: 40,
    Rows: 4,
    Foreground: 0xeceff4,
    Background: 0x1e222a,
    Cursor: { X: cursorX, Y: 0, Style: "block" },
    Changed: [
      {
        Y: 0,
        Wrapped: false,
        Cells: Array.from(text).map((ch) => ({
          Text: ch,
          Width: 1,
          Fg: -1,
          Bg: -1,
          Flags: 0,
        })),
      },
    ],
  };
}

function makeTerminalRow(id, num, overrides = {}) {
  return {
    terminal: id,
    number: num,
    name: "",
    cwd: "/workspace/demo",
    cols: 80,
    rows: 24,
    run: { kind: "running" },
    opener: { kind: "user" },
    location: { folder: "/workspace/demo" },
    ...overrides,
  };
}

describe("@pig-roam/gui-terminals-ui", () => {
  test("ensureStylesheet injects link once and guards duplicates", () => {
    const doc = createTestDOM();
    ensureStylesheet("/plugins/@pig-roam/gui-terminals-ui/assets/styles.css");
    ensureStylesheet("/plugins/@pig-roam/gui-terminals-ui/assets/styles.css");
    const links = doc.head.querySelectorAll("link");
    expect(links.length).toBe(1);
    expect(links[0].getAttribute("rel")).toBe("stylesheet");
    expect(links[0].getAttribute("href")).toBe("/plugins/@pig-roam/gui-terminals-ui/assets/styles.css");
  });

  test("empty pane renders empty, nowhere, and remote-disabled states plus machine menu", () => {
    createTestDOM();
    const opened = [];
    const base = {
      machines: [
        { machine: "local", name: "This device", status: "available", home: "~" },
        { machine: "devbox", name: "DevBox", status: "available", home: "/home/dev" },
      ],
      sessionMachine: "local",
      pending: false,
      narrow: false,
      open: (at) => opened.push(at),
      show: () => {},
      kill: () => {},
      again: () => {},
    };

    const emptyEl = createEmptyPane({
      ...base,
      where: { kind: "somewhere", cwd: "/workspace/demo", machine: "local" },
    });
    expect(emptyEl.hasAttribute("data-terminals-empty")).toBe(true);
    expect(emptyEl.textContent).toContain("No terminals in this session");
    emptyEl.querySelector("[data-terminals-new]").click();
    expect(opened[0]).toEqual({ kind: "session" });

    // Open "On another machine…" menu and pick devbox.
    emptyEl.querySelector("[data-terminals-elsewhere]").click();
    const menu = emptyEl.querySelector("[data-terminals-new-menu]");
    expect(menu.hidden).toBe(false);
    emptyEl.querySelector('[data-terminals-new-at="devbox"]').click();
    expect(opened[1]).toEqual({ kind: "machine", machine: "devbox" });

    const nowhereEl = createEmptyPane({ ...base, where: { kind: "nowhere" } });
    expect(nowhereEl.hasAttribute("data-terminals-nowhere")).toBe(true);
    expect(nowhereEl.querySelector("[data-terminals-new]")).toBeNull();
    expect(nowhereEl.textContent).toContain("works nowhere");

    const disabledEl = createEmptyPane({
      ...base,
      where: { kind: "disabled", reason: "Remote terminals disabled" },
    });
    expect(disabledEl.hasAttribute("data-terminals-disabled")).toBe(true);
    expect(disabledEl.textContent).toContain("Remote terminals disabled");
    expect(disabledEl.querySelector("[data-terminals-new]").disabled).toBe(true);
  });

  test("a folder reads from the home folder, and a deep one by its last two names", () => {
    for (const [folder, home, words] of [
      ["/Users/me", "/Users/me", "~"],
      ["/Users/me/web", "/Users/me", "~/web"],
      ["/Users/me/code/apps/web", "/Users/me", "~/…/apps/web"],
      ["/Users/meter/a", "/Users/me", "…/meter/a"],
      ["/var/www", undefined, "/var/www"],
      ["/srv/a/b/c", "/Users/me", "…/b/c"],
      ["C:\\Users\\me\\code\\apps\\web", "C:\\Users\\me", "~\\…\\apps\\web"],
    ]) expect(shortFolder(folder, home)).toBe(words);
  });

  test("new-terminal split button and pane-button accessibility", () => {
    createTestDOM();
    const calls = [];
    const btn = createPaneButton({
      label: "Kill terminal 2",
      glyph: "×",
      narrow: true,
      data: { "data-terminals-kill": "term-2" },
      onClick: () => calls.push("kill"),
    });
    expect(btn.getAttribute("aria-label")).toBe("Kill terminal 2");
    expect(btn.hasAttribute("data-narrow")).toBe(true);
    btn.click();
    expect(calls).toEqual(["kill"]);

    const split = createNewButton({
      where: { kind: "somewhere", cwd: "/repo" },
      machines: [
        { machine: "local", name: "Local", status: "available" },
        { machine: "gpu", name: "GPU Box", status: "available", home: "/srv" },
      ],
      sessionMachine: "local",
      pending: false,
      narrow: false,
      open: (at) => calls.push(at),
      show: () => {},
      kill: () => {},
      again: () => {},
    });
    split.querySelector("[data-terminals-new]").click();
    expect(calls[1]).toEqual({ kind: "session" });
    split.querySelector("[data-terminals-new-on]").click();
    split.querySelector('[data-terminals-new-at="gpu"]').click();
    expect(calls[2]).toEqual({ kind: "machine", machine: "gpu" });
  });

  test("key-row dispatches sticky Ctrl/Alt modifiers, Esc, Tab, Arrows, and Paste", () => {
    createTestDOM();
    const keys = [];
    let pasted = 0;
    let mods = { ctrl: false, alt: false };
    const row = createKeyRow({
      modifiers: mods,
      onModifiers: (next) => { mods = next; },
      onKey: (k) => keys.push(k),
      onPaste: () => { pasted += 1; },
    });

    const ctrl = row.element.querySelector('[data-terminal-key="ctrl"]');
    const alt = row.element.querySelector('[data-terminal-key="alt"]');
    const esc = row.element.querySelector('[data-terminal-key="Escape"]');
    const tab = row.element.querySelector('[data-terminal-key="Tab"]');
    const up = row.element.querySelector('[data-terminal-key="ArrowUp"]');
    const paste = row.element.querySelector("[data-terminal-paste]");

    ctrl.click();
    expect(ctrl.getAttribute("aria-pressed")).toBe("true");
    expect(mods.ctrl).toBe(true);

    tab.click();
    expect(keys[0]).toEqual({ code: "Tab", key: "Tab", ctrl: true, alt: false });
    expect(formatTmuxKeyName(keys[0])).toBe("C-Tab");
    // Sticky modifier resets after key dispatch.
    expect(ctrl.getAttribute("aria-pressed")).toBe("false");
    expect(mods.ctrl).toBe(false);

    alt.click();
    esc.click();
    expect(keys[1]).toEqual({ code: "Escape", key: "Escape", ctrl: false, alt: true });
    expect(formatTmuxKeyName(keys[1])).toBe("M-Escape");

    up.click();
    expect(formatTmuxKeyName(keys[2])).toBe("Up");

    paste.click();
    expect(pasted).toBe(1);
  });

  test("terminal-mark name disambiguation, retained titles, and unseen markers", () => {
    const cache = new TerminalNameCache();
    const r1 = makeTerminalRow("term-1", 1);
    const r2 = makeTerminalRow("term-2", 2);
    const screens = [
      { terminal: "term-1", title: "zsh", reachable: true, seq: 3 },
      { terminal: "term-2", title: "zsh", reachable: true, seq: 1 },
    ];
    const names = cache.resolve([r1, r2], screens);
    expect(names.get("term-1")).toBe("zsh · 1");
    expect(names.get("term-2")).toBe("zsh · 2");

    // Ended terminal retains previously seen title even when absent from screens.
    const endedR1 = makeTerminalRow("term-1", 1, { run: { kind: "ended", exitCode: 0 } });
    const namesAfter = cache.resolve([endedR1], []);
    expect(namesAfter.get("term-1")).toBe("zsh");

    const seenSeq = new Map();
    const seenEnded = new Set();
    const unseen = computeUnseenSet([r1, r2], screens, "term-2", seenSeq, seenEnded);
    expect(unseen.has("term-1")).toBe(true);
    expect(unseen.has("term-2")).toBe(false);
  });

  test("terminal-list, terminal-switcher, and terminal-footer interactions", () => {
    createTestDOM();
    const events = [];
    const r1 = makeTerminalRow("term-1", 1, { name: "build" });
    const r2 = makeTerminalRow("term-2", 2, {
      name: "logs",
      opener: { kind: "agent" },
      run: { kind: "ended", exitCode: 130 },
    });
    const controls = {
      where: { kind: "somewhere", cwd: "/workspace/demo" },
      machines: [],
      pending: false,
      narrow: false,
      engine: "libghostty-vt",
      open: () => events.push("open"),
      show: (id) => events.push(["show", id]),
      kill: (row) => events.push(["kill", row.terminal]),
      again: (row) => events.push(["again", row.terminal]),
    };

    const nameCache = new TerminalNameCache();
    const [splitter, nav] = createTerminalList({
      controls,
      rows: [r1, r2],
      screens: [],
      shown: r1,
      unseen: new Set(["term-2"]),
      nameCache,
    });
    expect(splitter.getAttribute("role")).toBe("separator");
    expect(nav.querySelectorAll("[data-terminals-item]").length).toBe(2);

    // Clicking kill stops propagation and does not trigger show.
    nav.querySelector('[data-terminals-kill="term-2"]').click();
    expect(events).toEqual([["kill", "term-2"]]);

    // Keyboard resize updates splitter aria-valuenow.
    const before = Number(splitter.getAttribute("aria-valuenow"));
    splitter.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft" }));
    expect(Number(splitter.getAttribute("aria-valuenow"))).toBe(before + 1);

    // Switcher selection on narrow viewport.
    const switcher = createTerminalSwitcher({
      controls: { ...controls, narrow: true },
      rows: [r1, r2],
      screens: [],
      shown: r1,
      unseen: new Set(["term-2"]),
      nameCache,
    });
    switcher.querySelector('[data-terminals-switcher="term-1"]').click();
    const menu = switcher.querySelector("[data-terminals-menu]");
    expect(menu.hidden).toBe(false);
    expect(menu.textContent).toContain("exited 130");
    switcher.querySelector('[data-terminals-item="term-2"]').click();
    expect(events[1]).toEqual(["show", "term-2"]);

    // Footer shows engine badge, exit code, and Start again here button.
    const footer = createTerminalFooter({
      controls,
      row: r2,
      connection: "disconnected",
      reachable: true,
    });
    expect(footer.textContent).toContain("Exited with code 130");
    expect(footer.textContent).toContain("libghostty-vt");
    footer.querySelector("[data-terminals-again]").click();
    expect(events[2]).toEqual(["again", "term-2"]);
  });

  test("terminal-view renders JSON cell frames and paste fallback note", async () => {
    createTestDOM();
    const sent = [];
    const encoded = [];
    const view = createTerminalView({
      terminal: "term-1",
      run: { kind: "running" },
      initialFrame: makeSampleFrame("hello world", 5),
      showKeyRow: true,
      onSend: (m) => sent.push(m),
      onKeyEncode: (k) => encoded.push(k),
      onClipboardRead: () => Promise.reject(new Error("denied")),
    });
    expect(view.element.querySelector("[data-terminal-screen]").textContent).toContain("hello world");
    expect(view.element.getAttribute("data-cursor-x")).toBe("5");

    view.element.querySelector("[data-terminal-paste]").click();
    await new Promise((r) => setTimeout(r, 10));
    expect(view.element.querySelector("[data-terminal-paste-note]").hidden).toBe(false);

    view.element.querySelector('[data-terminal-key="Escape"]').click();
    expect(encoded[0]).toEqual(["Escape"]);
    expect(sent[0].type).toBe("key");
    view.stop();
  });

  test("composition commits once, corrections delete code points and wheel follows VT mode", () => {
    createTestDOM();
    const sent = [];
    const frame = makeSampleFrame("prompt");
    const view = createTerminalView({
      terminal: "term-1", run: { kind: "running" }, initialFrame: frame,
      onSend: (msg) => sent.push(msg),
    });
    const screen = view.element.querySelector("[data-terminal-screen]");
    screen.clientWidth = 480;
    screen.clientHeight = 360;
    view.setConnectionState("connected");
    expect(sent.shift()).toEqual({ type: "resize", cols: 60, rows: 20 });
    const field = view.field;
    field.dispatchEvent(new Event("compositionstart"));
    field.value = "ka";
    field.dispatchEvent(new Event("input"));
    field.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", isComposing: true }));
    field.value = "界𠮷";
    field.dispatchEvent(new Event("compositionend"));
    field.dispatchEvent(new Event("input"));
    field.value = "界面";
    field.dispatchEvent(new Event("input"));
    expect(sent.splice(0)).toEqual([
      { type: "text", text: "界𠮷", deleted: 0 },
      { type: "text", text: "面", deleted: 1 },
    ]);
    const paste = new KeyboardEvent("keydown", { key: "v", code: "KeyV", ctrlKey: true });
    field.dispatchEvent(paste);
    expect(paste.defaultPrevented).toBe(false);
    field.dispatchEvent(new Event("paste", { clipboardData: { getData: () => "paste\n" } }));
    expect(sent.shift()).toEqual({ type: "paste", text: "paste\n" });
    field.dispatchEvent(new Event("beforeinput", { inputType: "deleteContentBackward" }));
    expect(sent.shift().key.code).toBe("Backspace");
    screen.dispatchEvent(new Event("wheel", { deltaMode: 1, deltaY: -3 }));
    expect(sent.shift()).toEqual({ type: "scroll", delta: -3 });
    view.drawFrame({ ...frame, AlternateScroll: true, Dirty: "none", Cursor: null, Changed: null });
    expect(view.element.hasAttribute("data-cursor-x")).toBe(false);
    screen.dispatchEvent(new Event("wheel", { deltaMode: 0, deltaY: 18 }));
    expect(sent.shift().key.code).toBe("ArrowDown");
    view.stop();
  });

  test("ticketed terminals keep deltas and input ownership across tab changes and failed closes", async () => {
    createTestDOM();
    const previous = globalThis.WebSocket;
    const sockets = [];
    globalThis.WebSocket = class {
      readyState = 0;
      sent = [];
      constructor(url) {
        this.url = new URL(url);
        sockets.push(this);
      }
      open() { this.readyState = 1; this.onopen(); }
      send(text) { this.sent.push(JSON.parse(text)); }
      frame(frame) { this.onmessage({ data: JSON.stringify(frame) }); }
      close() { this.readyState = 3; this.onclose(); }
    };
    let forced = false;
    const shell = createMockShell({
      state: { theme: "light" },
      listTerminals: async () => ({ supported: true, terminals: [], max: 8 }),
      openTerminal: async () => {
        const id = `term-${sockets.length + 1}`;
        return { id, wsUrl: `/api/terminals/${id}/ws?ticket=once` };
      },
      apiFetch: async () => { throw Object.assign(new Error("service unavailable"), { status: 503 }); },
      closeTerminal: async () => { forced = true; },
    });
    const pane = createTerminalsPane({ shell, narrow: false });
    try {
      await pane.refresh();
      await pane.openNew();
      const first = sockets[0];
      expect(first.url.searchParams.get("format")).toBe("cells");
      expect(first.url.searchParams.get("ticket")).toBe("once");
      first.open();
      expect(first.sent.shift()).toEqual({ type: "theme", scheme: "light" });
      const initial = { ...makeSampleFrame("first line"), Title: "Build" };
      first.frame(initial);
      await pane.openNew();
      const second = sockets[1];
      second.open();
      second.frame(makeSampleFrame("other shell"));
      first.frame({ ...initial, Dirty: "partial", Changed: [{ ...makeSampleFrame("second line").Changed[0], Y: 1 }] });
      first.frame({ ...initial, Dirty: "none", Changed: null, Cursor: null });
      const item = pane.element.querySelector('[data-terminals-item="term-1"]');
      expect(item.textContent).toContain("Build");
      expect(item.hasAttribute("data-terminals-unseen")).toBe(true);
      item.click();
      const screen = pane.element.querySelector("[data-terminal-screen]");
      expect(screen.textContent).toContain("first line");
      expect(screen.textContent).toContain("second line");
      expect(screen.textContent).not.toContain("other shell");
      expect(pane.element.querySelector("[data-terminals-state]").textContent).toBe("Running");
      pane.element.querySelector('[data-terminals-kill="term-1"]').click();
      await new Promise((resolve) => setTimeout(resolve, 0));
      expect(pane.element.querySelector("[data-terminals-error]").textContent).toContain("service unavailable");
      expect(forced).toBe(false);
      const field = pane.element.querySelector("[data-terminal-input]");
      field.dispatchEvent(new KeyboardEvent("keydown", { code: "KeyC", key: "c", ctrlKey: true }));
      expect(first.sent.at(-1).key.ctrl).toBe(true);
      expect(second.sent.some((msg) => msg.type === "key")).toBe(false);
      second.close();
      pane.selectTerminal("term-2");
      expect(pane.element.querySelector("[data-terminal-input]").disabled).toBe(true);
      expect(pane.element.querySelector("[data-terminals-again]")).not.toBeNull();
    } finally {
      pane.dispose();
      globalThis.WebSocket = previous;
    }
  });

  test("terminals-pane handles creation, switching, busy close confirmation, and remote-disabled", async () => {
    createTestDOM();
    const prevWS = globalThis.WebSocket;
    globalThis.WebSocket = undefined;
    try {
    expect(parseTerminalRoute("#~side/pi.terminals.pane/term-3")).toBe("term-3");
    expect(parseTerminalRoute("#~side/pi.terminals.pane/bad")).toBeNull();

    const closed = [];
    let seq = 0;
    const shell = createMockShell({
      listTerminals: async () => ({ supported: true, terminals: [], max: 8 }),
      openTerminal: async (opts) => {
        seq += 1;
        return {
          id: `term-${seq}`,
          wsUrl: `/api/terminals/term-${seq}/ws?ticket=t${seq}`,
          terminal: { id: `term-${seq}`, cwd: opts.cwd, cols: 80, rows: 24 },
        };
      },
      closeTerminal: async (id) => { closed.push(id); },
      resizeTerminal: async () => {},
    });

    const pane = createTerminalsPane({
      shell,
      narrow: false,
      showKeyRow: true,
      checkIfIdle: async (id) => (id === "term-1" ? { kind: "busy", program: "npm" } : { kind: "idle" }),
    });
    await pane.refresh();
    expect(pane.element.querySelector("[data-terminals-empty]")).not.toBeNull();
    // Without a terminal the list and the footer stay, so the pane keeps its layout.
    expect(pane.element.querySelector("[data-terminals-list]").querySelector("[data-terminals-new]")).not.toBeNull();
    expect(pane.element.querySelector("[data-terminals-none]").textContent).toBe("No terminals");
    expect(pane.element.querySelector("[data-terminals-opens-footer]").textContent).toContain("Opens on");

    // Create two terminals.
    await pane.openNew();
    await pane.openNew();
    expect(pane.element.querySelectorAll("[data-terminals-item]").length).toBe(2);
    expect(pane.element.querySelector("[data-terminal]").getAttribute("data-terminal")).toBe("term-2");

    // Switch back to term-1.
    pane.element.querySelector('[data-terminals-item="term-1"]').click();
    expect(pane.element.querySelector("[data-terminal]").getAttribute("data-terminal")).toBe("term-1");

    // Close term-1 triggers busy confirmation sheet.
    pane.element.querySelector('[data-terminals-kill="term-1"]').click();
    await new Promise((r) => setTimeout(r, 15));
    const busySheet = pane.element.querySelector('[data-terminals-busy="term-1"]');
    expect(busySheet).not.toBeNull();
    expect(busySheet.textContent).toContain("npm is running");

    // Cancel keeps term-1 alive.
    busySheet.querySelector('[data-terminals-busy-cancel="term-1"]').click();
    expect(closed).toEqual([]);

    // Confirm kills term-1.
    pane.element.querySelector('[data-terminals-kill="term-1"]').click();
    await new Promise((r) => setTimeout(r, 15));
    pane.element.querySelector('[data-terminals-busy-confirm="term-1"]').click();
    await new Promise((r) => setTimeout(r, 15));
    expect(closed).toEqual(["term-1"]);
    pane.dispose();

    // A listed terminal owned by a different viewer cannot accept input here.
    const api409Shell = createMockShell({
      listTerminals: async () => ({
        supported: true,
        terminals: [{ id: "term-9", cwd: "/tmp/proj", cols: 80, rows: 24 }],
        max: 4,
      }),
      apiFetch: async (path, opts) => {
        if (path.startsWith("/api/terminals/term-9?ifIdle=1")) {
          const err = new Error("HTTP 409");
          err.status = 409;
          err.body = { kind: "busy" };
          throw err;
        }
        throw new Error(`Unexpected request: ${path}`);
      },
      closeTerminal: async () => {
        throw new Error("should not force-close on HTTP 409 busy");
      },
    });
    const busyPane = createTerminalsPane({ shell: api409Shell, showKeyRow: true });
    await busyPane.refresh();
    busyPane.element.querySelector('[data-terminals-kill="term-9"]').click();
    await new Promise((r) => setTimeout(r, 15));
    expect(busyPane.element.querySelector('[data-terminals-busy="term-9"]')).not.toBeNull();
    expect(busyPane.element.querySelector("[data-terminal-input]").disabled).toBe(true);
    expect(busyPane.element.querySelector("[data-terminal-key]")).toBeNull();
    busyPane.dispose();

    // Remote-disabled state.
    const disabledShell = createMockShell({
      listTerminals: async () => ({ supported: false, reason: "disabled remotely", terminals: [], max: 0 }),
    });
    const disabledPane = createTerminalsPane({ shell: disabledShell });
    await disabledPane.refresh();
    expect(disabledPane.element.querySelector("[data-terminals-disabled]")).not.toBeNull();
    expect(disabledPane.element.textContent).toContain("disabled remotely");
    disabledPane.dispose();
    } finally {
      globalThis.WebSocket = prevWS;
    }
  });

  test("machine-terminals-part groups session vs lost terminals, confirms kill, respects readOnly", async () => {
    createTestDOM();
    const killed = [];
    const openedSessions = [];
    const rows = [
      {
        kept: "k-1",
        number: 1,
        name: "dev",
        folder: "/repo/app",
        startedAt: "2026-12-20T10:00:00Z",
        exitCode: null,
        owner: { kind: "session", sessionId: "s-1", name: "Webshop" },
      },
      {
        kept: "k-2",
        number: 2,
        name: "",
        folder: "/repo/old",
        startedAt: "2026-12-20T09:00:00Z",
        exitCode: 0,
        owner: { kind: "lost" },
      },
    ];
    const part = createMachineTerminalsPart({
      machineName: "This device",
      rows,
      onOpenSession: (id) => openedSessions.push(id),
      onKill: async (id) => { killed.push(id); },
    });

    expect(part.element.querySelector('[data-terminals-kept-group="session"]')).not.toBeNull();
    expect(part.element.querySelector('[data-terminals-kept-group="lost"]')).not.toBeNull();
    part.element.querySelector('[data-terminals-kept-session="s-1"]').click();
    expect(openedSessions).toEqual(["s-1"]);

    part.element.querySelector('[data-terminals-kept-kill="k-2"]').click();
    expect(part.element.querySelector('[data-terminals-kept-confirm="k-2"]')).not.toBeNull();
    part.element.querySelector('[data-terminals-kept-confirm-kill="k-2"]').click();
    await new Promise((r) => setTimeout(r, 10));
    expect(killed).toEqual(["k-2"]);
    expect(part.element.querySelector('[data-terminals-kept-group="lost"]')).toBeNull();

    // readOnly hides kill buttons.
    const roPart = createMachineTerminalsPart({
      rows,
      readOnly: true,
      onKill: () => {},
    });
    expect(roPart.element.querySelector("[data-terminals-kept-kill]")).toBeNull();
  });

  test("tool-cards renders all six terminal tools and Open terminal link", () => {
    createTestDOM();
    expect(callLine("terminal__open", { name: "dev", command: "npm run dev" })).toBe("open dev: npm run dev");
    expect(callLine("terminal__send", { window: 1, keys: ["C-c", "ls -la"], match: "ready" })).toBe('send 1: C-c "ls -la" until /ready/');
    expect(callLine("terminal__list", {})).toBe("list");
    expect(usedTerminal('{"details":{"terminal":"term-4","window":4}}')).toEqual({ terminal: "term-4", window: 4 });

    const registered = [];
    const dispose = registerTerminalToolCards({
      registerToolCard: (spec) => {
        registered.push(spec);
        return () => {};
      },
    });
    expect(registered.length).toBe(6);
    expect(registered.some((s) => s.match("terminal__open"))).toBe(true);
    expect(registered.some((s) => s.match("terminal__close"))).toBe(true);
    dispose();

    const opened = [];
    const box = document.createElement("div");
    renderTerminalToolCard(
      box,
      {
        id: "call-1",
        name: "terminal__open",
        args: JSON.stringify({ name: "server", command: "go test" }),
        result: JSON.stringify({ details: { terminal: "term-4", window: 4 } }),
        status: "ok",
      },
      (id) => opened.push(id),
    );
    expect(box.textContent).toContain("open server: go test");
    const openBtn = box.querySelector('[data-terminals-open="term-4"]');
    expect(openBtn).not.toBeNull();
    openBtn.click();
    expect(opened).toEqual(["term-4"]);
  });

  test("Wave 19C terminal messages format counts and labels", () => {
    expect(MESSAGES.newTerminalOn).toBe("New terminal on another machine…");
    expect(MESSAGES.cardTerminalLine("send 1: C-c")).toBe("Terminal send 1: C-c");
    expect(MESSAGES.cardTerminals(1, "later")).toBe("used a terminal");
    expect(MESSAGES.cardTerminals(1200, "first")).toBe("Used terminals 1,200 times");
  });

  test("terminals_ui web facet wires New Terminal palette, machine-terminals refresh & error alert, and pane refresh retry", async () => {
    // 1. terminals-pane refresh() catches 500 error and Retry button recovers
    let shouldFail = true;
    const pane = createTerminalsPane({
      shell: {
        getState: () => ({ cwd: "/repo" }),
        listTerminals: async () => {
          if (shouldFail) throw new Error("Server error 500");
          return { supported: true, terminals: [], max: 4 };
        },
        openTerminal: async () => ({ id: "term-1", wsUrl: "" }),
        closeTerminal: async () => {},
        resizeTerminal: async () => {},
        apiFetch: async () => ({}),
      },
    });
    await pane.refresh();
    expect(pane.element.querySelector("[data-terminals-error]").textContent).toContain("Server error 500");
    const retryBtn = pane.element.querySelector("[data-terminals-retry]");
    expect(retryBtn).not.toBeNull();
    shouldFail = false;
    retryBtn.click();
    await new Promise((r) => setTimeout(r, 15));
    expect(pane.element.querySelector("[data-terminals-error]")).toBeNull();
    expect(pane.element.querySelector("[data-terminals-new]").disabled).toBe(false);
    pane.dispose();

    // 2. web.ts wires New Terminal palette action even before pane mounts, plus machine-terminals refresh & 401 handling
    const facetMod = await import("./web.ts");
    const facet = facetMod.default;
    const views = new Map();
    const palette = new Map();
    let listFail = true;
    let openedCount = 0;
    const stateChanges = [];
    const host = {
      shell: {
        pluginAssetUrl: (pkg, asset) => `/plugins/${pkg}/assets/${asset}`,
        getState: () => ({ cwd: "/repo" }),
        setState: (patch) => stateChanges.push(patch),
        listTerminals: async () => {
          if (listFail) {
            const err = new Error("Unauthorized");
            err.status = 401;
            throw err;
          }
          const terminals = [{ id: "term-7", cwd: "/repo", cols: 80, rows: 24 }];
          if (openedCount) terminals.push({ id: "term-8", cwd: "/repo", cols: 80, rows: 24 });
          return { supported: true, terminals, max: 4 };
        },
        openTerminal: async () => {
          openedCount += 1;
          return { id: "term-8", wsUrl: "" };
        },
        closeTerminal: async () => {},
        resizeTerminal: async () => {},
        apiFetch: async () => ({}),
      },
      registerView: (spec) => { views.set(spec.id, spec); return () => {}; },
      registerCodingInspectorTab: () => () => {},
      registerToolCard: () => () => {},
      registerPaletteAction: (act) => { palette.set(act.id, act); return () => {}; },
      registerShortcutHelp: () => () => {},
    };
    const disposeFacet = facet.setup(host);

    // Trigger New Terminal palette before pane is mounted -> sets route & queues openNew on mount
    palette.get("pi.terminals.new").run();
    expect(stateChanges.some((s) => s.activeRoute === "coding" && s.inspectorTab === "terminals")).toBe(true);
    listFail = false;
    const paneHost = document.createElement("div");
    const dPane = views.get("pi.terminals.pane").render(paneHost, { shell: host.shell });
    await new Promise((r) => setTimeout(r, 25));
    expect(openedCount).toBe(1);
    const original = paneHost.querySelector('[data-terminal="term-8"]');
    expect(original).not.toBeNull();
    dPane();
    const unmount = views.get("pi.terminals.pane").render(paneHost, { shell: host.shell });
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(paneHost.querySelector('[data-terminal="term-8"]')).toBe(original);

    // Machine terminals: 401 shows alert; Refresh recovers and displays row
    listFail = true;
    const machHost = document.createElement("div");
    const dMach = views.get("pi.terminals.machine-terminals").render(machHost, { shell: host.shell });
    await new Promise((r) => setTimeout(r, 15));
    expect(machHost.querySelector('[role="alert"]').textContent).toContain("Unauthorized");

    listFail = false;
    machHost.querySelector("[data-terminals-machine-refresh]").click();
    await new Promise((r) => setTimeout(r, 15));
    expect(machHost.querySelector('[data-terminals-kept="term-7"]')).not.toBeNull();

    unmount();
    dMach?.();
    disposeFacet?.();
  });
});
