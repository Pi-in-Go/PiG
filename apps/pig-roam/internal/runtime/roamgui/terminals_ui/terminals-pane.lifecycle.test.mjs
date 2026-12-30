// SPDX-License-Identifier: MIT
import { describe, expect, mock, test } from "bun:test";
mock.module("@pig-roam/app/v1/web", () => ({ defineFacet: (setup) => ({ setup }) }));
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { createEmptyPane } from "./empty-pane.ts";
import { createMachineTerminalsPart } from "./machine-terminals-part.ts";
import { createNewButton } from "./new-terminal.ts";
import { createTerminalList } from "./terminal-list.ts";
import { TerminalNameCache } from "./terminal-mark.ts";
import { createTerminalSwitcher } from "./terminal-switcher.ts";
import { createTerminalsPane } from "./terminals-pane.ts";

const settle = async () => { for (let i = 0; i < 12; i++) await Promise.resolve(); };
const status = (code) => Object.assign(new Error(`HTTP ${code}`), { status: code });
const key = (name) => new KeyboardEvent("keydown", { key: name });
const frame = (title) => ({
  Dirty: "full", Cols: 4, Rows: 1, Foreground: 0xffffff, Background: 0, Title: title,
  Changed: [{ Y: 0, Wrapped: false, Cells: [{ Text: "x", Width: 1, Fg: -1, Bg: -1, Flags: 0 }] }],
});

function installSockets() {
  const previous = globalThis.WebSocket;
  const sockets = [];
  globalThis.WebSocket = class {
    readyState = 0;
    sent = [];
    constructor(url) { this.id = String(url).match(/term-\d+/)[0]; sockets.push(this); }
    open() { this.readyState = 1; this.onopen(); }
    send(text) { this.sent.push(JSON.parse(text)); }
    frame(f) { this.onmessage({ data: JSON.stringify(f) }); }
    close() { if (this.readyState !== 3) { this.readyState = 3; this.onclose(); } }
  };
  return { sockets, restore: () => { globalThis.WebSocket = previous; } };
}

async function twoTerminals(options = {}, overrides = {}) {
  createTestDOM();
  const net = installSockets();
  let n = 0;
  const shell = createMockShell({
    listTerminals: async () => ({ supported: true, terminals: [], max: 8 }),
    openTerminal: async () => ({ id: `term-${++n}`, wsUrl: `/api/terminals/term-${n}/ws?ticket=t` }),
    ...overrides,
  });
  const pane = createTerminalsPane({ shell, narrow: false, ...options });
  document.body.append(pane.element);
  await pane.refresh();
  await pane.openNew();
  await pane.openNew();
  for (const ws of net.sockets) ws.open();
  return { ...net, pane, $: (sel) => pane.element.querySelector(sel), done: () => { pane.dispose(); net.restore(); } };
}

describe("terminals pane upkeep", () => {
  test("a background title change keeps the focused row, the splitter and an open menu", async () => {
    const machines = [{ machine: "gpu", name: "GPU", status: "available", home: "/srv" }];
    const t = await twoTerminals({ machines });
    try {
      t.$('[data-terminals-kill="term-2"]').focus();
      const splitter = t.$("[data-terminals-splitter]");
      t.$("[data-terminals-new-on]").click();
      t.sockets[0].frame(frame("build"));
      expect(document.activeElement).toBe(t.$('[data-terminals-kill="term-2"]'));
      expect(t.$("[data-terminals-splitter]")).toBe(splitter);
      expect(t.$("[data-terminals-new-menu]").hidden).toBe(false);
      expect(t.$('[data-terminals-item="term-1"]').textContent).toContain("build");
    } finally { t.done(); }
  });

  test("the list goes and comes back as the window crosses the narrow width", async () => {
    const was = globalThis.matchMedia;
    const listeners = new Set();
    let narrow = false;
    globalThis.matchMedia = (query) => ({
      get matches() { return query === "(width < 48rem)" && narrow; },
      addEventListener: (_, call) => { if (query === "(width < 48rem)") listeners.add(call); },
      removeEventListener: (_, call) => listeners.delete(call),
    });
    const t = await twoTerminals({ narrow: undefined });
    try {
      for (narrow of [true, false]) {
        for (const call of listeners) call();
        expect(t.$("[data-terminals-list]") === null).toBe(narrow);
        expect(t.$("[data-terminals-switcher]") === null).toBe(!narrow);
      }
    } finally {
      t.done();
      globalThis.matchMedia = was;
    }
    expect(listeners.size).toBe(0);
  });

  test("a narrow pane keeps its open switcher and the focus inside it", async () => {
    const t = await twoTerminals({ narrow: true });
    try {
      t.$("[data-terminals-switcher]").click();
      t.$('[data-terminals-item="term-1"]').focus();
      t.sockets[0].frame(frame("build"));
      expect(t.$("[data-terminals-menu]").hidden).toBe(false);
      expect(document.activeElement).toBe(t.$('[data-terminals-item="term-1"]'));
    } finally { t.done(); }
  });

  test("the list's width survives a render without storage", async () => {
    const t = await twoTerminals();
    try {
      const splitter = t.$("[data-terminals-splitter]");
      splitter.dispatchEvent(key("ArrowLeft"));
      const width = splitter.getAttribute("aria-valuenow");
      t.sockets[0].frame(frame("build"));
      expect(t.$("[data-terminals-splitter]").getAttribute("aria-valuenow")).toBe(width);
      expect(t.$("[data-terminals-list]").classList.contains(`pgt-list-w-${width}`)).toBe(true);
    } finally { t.done(); }
  });

  test("the busy question takes the focus, keeps it through output, and Escape gives it back", async () => {
    const t = await twoTerminals({ checkIfIdle: async () => ({ kind: "busy", program: "npm" }) });
    try {
      t.$('[data-terminals-kill="term-2"]').focus();
      t.$('[data-terminals-kill="term-2"]').click();
      await settle();
      const cancel = t.$("[data-terminals-busy-cancel]");
      expect(document.activeElement).toBe(cancel);
      t.sockets[0].frame(frame("build"));
      expect(t.$("[data-terminals-busy-cancel]")).toBe(cancel);
      expect(document.activeElement).toBe(cancel);
      cancel.dispatchEvent(key("Escape"));
      expect(t.$("[data-terminals-busy]")).toBeNull();
      expect(document.activeElement).toBe(t.$('[data-terminals-kill="term-2"]'));
    } finally { t.done(); }
  });

  test("killing a terminal that ended meanwhile removes it without an error", async () => {
    const t = await twoTerminals(
      { checkIfIdle: async () => ({ kind: "busy", program: "npm" }) },
      { closeTerminal: async () => { throw status(404); } },
    );
    try {
      t.$('[data-terminals-kill="term-2"]').click();
      await settle();
      t.$("[data-terminals-busy-confirm]").click();
      await settle();
      expect(t.$("[data-terminals-error]")).toBeNull();
      expect(t.$('[data-terminals-item="term-2"]')).toBeNull();
      expect(t.sockets[1].readyState).toBe(3);
      expect(document.activeElement).toBe(t.$("[data-terminal-input]"));
    } finally { t.done(); }
  });

  test("answering the busy question during another action keeps the question", async () => {
    let answer;
    let opened = 0;
    const closed = [];
    const t = await twoTerminals(
      { checkIfIdle: async () => ({ kind: "busy", program: "npm" }) },
      {
        openTerminal: () => ++opened < 3
          ? Promise.resolve({ id: `term-${opened}`, wsUrl: `/api/terminals/term-${opened}/ws` })
          : new Promise((resolve) => { answer = resolve; }),
        closeTerminal: async (id) => { closed.push(id); },
      },
    );
    try {
      t.$('[data-terminals-kill="term-2"]').click();
      await settle();
      t.$("[data-terminals-new]").click();
      t.$("[data-terminals-busy-confirm]").click();
      expect(t.$("[data-terminals-busy]")).not.toBeNull();
      answer({ id: "term-3", wsUrl: "/api/terminals/term-3/ws" });
      await settle();
      t.$("[data-terminals-busy-confirm]").click();
      await settle();
      expect(closed).toEqual(["term-2"]);
    } finally { t.done(); }
  });

  test("opening a terminal while the first list loads still loads it afterwards", async () => {
    createTestDOM();
    const net = installSockets();
    const lists = [];
    const shell = createMockShell({
      listTerminals: () => new Promise((resolve) => lists.push(resolve)),
      openTerminal: async () => ({ id: "term-1", wsUrl: "/api/terminals/term-1/ws" }),
    });
    const pane = createTerminalsPane({ shell, narrow: false });
    try {
      void pane.refresh();
      await pane.openNew();
      const listed = { supported: true, max: 8, terminals: [{ id: "term-1", cwd: "/workspace/demo", cols: 80, rows: 24 }] };
      while (lists.length) { lists.shift()(listed); await settle(); }
      expect(pane.element.querySelector("[data-terminals-new]").disabled).toBe(false);
    } finally { pane.dispose(); net.restore(); }
  });
});

const listProps = (extra = {}) => {
  const row = (n) => ({
    terminal: `term-${n}`, number: n, name: `t${n}`, cwd: "/w", cols: 80, rows: 24,
    run: { kind: "running" }, opener: { kind: "user" }, location: { folder: "/w" },
  });
  const rows = [row(1), row(2), row(3)];
  return {
    controls: {
      where: { kind: "somewhere", cwd: "/w" }, pending: false, narrow: false, engine: "e", sessionMachine: "local",
      machines: [{ machine: "gpu", name: "GPU", status: "available", home: "/srv" }],
      open() {}, show() {}, kill() {}, again() {}, ...extra,
    },
    rows, screens: [], shown: rows[0], unseen: new Set(), nameCache: new TerminalNameCache(),
  };
};

describe("terminal lists by keyboard", () => {
  test("arrows, Home and End reach every row of the list", () => {
    createTestDOM();
    const shown = [];
    const [, nav] = createTerminalList(listProps({ show: (id) => shown.push(id) }));
    const items = nav.querySelectorAll("[data-terminals-item]");
    items[0].focus();
    const press = (name) => { document.activeElement.dispatchEvent(key(name)); return items.indexOf(document.activeElement); };
    expect(["ArrowDown", "ArrowDown", "ArrowDown", "ArrowUp", "Home", "End"].map(press)).toEqual([1, 2, 2, 1, 0, 2]);
    expect(items.map((i) => i.getAttribute("tabindex"))).toEqual(["-1", "-1", "0"]);
    press("Enter");
    expect(shown).toEqual(["term-3"]);
  });

  test("Escape on the button that opened a menu closes it", () => {
    createTestDOM();
    const props = listProps();
    const cases = [
      [createTerminalSwitcher(props), "[data-terminals-switcher]", "[data-terminals-menu]"],
      [createNewButton(props.controls), "[data-terminals-new-on]", "[data-terminals-new-menu]"],
      [createEmptyPane(props.controls), "[data-terminals-elsewhere]", "[data-terminals-new-menu]"],
    ];
    for (const [root, trigger, menu] of cases) {
      const button = root.querySelector(trigger);
      button.click();
      expect(root.querySelector(menu).hidden).toBe(false);
      button.dispatchEvent(key("Escape"));
      expect(root.querySelector(menu).hidden).toBe(true);
      expect(button.getAttribute("aria-expanded")).toBe("false");
    }
  });
});

describe("machine terminals", () => {
  const row = (kept) => ({ kept, number: 1, name: kept, folder: "/w", startedAt: "2026-12-20T10:00:00Z", exitCode: null, owner: { kind: "session", name: "s" } });

  test("a failed kill says why and can be tried again", async () => {
    createTestDOM();
    const part = createMachineTerminalsPart({ machineName: "m", rows: [row("k-1")], onKill: async () => { throw new Error("machine asleep"); } });
    part.element.querySelector("[data-terminals-kept-kill]").click();
    part.element.querySelector("[data-terminals-kept-confirm-kill]").click();
    await settle();
    expect(part.element.querySelector('[role="alert"]').textContent).toContain("machine asleep");
    expect(part.element.querySelector("[data-terminals-kept-confirm-kill]").disabled).toBe(false);
  });

  test("an older list never replaces a newer one, and a kill of a gone terminal succeeds", async () => {
    createTestDOM();
    const facet = (await import("./web.ts")).default;
    const views = [], lists = [];
    const shell = createMockShell({
      listTerminals: () => new Promise((resolve) => lists.push(resolve)),
      closeTerminal: async () => { throw status(404); },
    });
    const host = new Proxy({ shell: { ...shell, pluginAssetUrl: () => "/s.css" } }, {
      get: (target, name) => target[name] ?? ((spec) => { if (name === "registerView") views.push(spec); return () => {}; }),
    });
    facet.setup(host);
    const box = document.createElement("div");
    const stop = views.find((v) => v.id === "pi.terminals.machine-terminals").render(box);
    box.querySelector("[data-terminals-machine-refresh]").click();
    const listed = (id) => ({ supported: true, max: 8, terminals: [{ id, cwd: "/w", cols: 80, rows: 24 }] });
    lists[1](listed("term-2"));
    await settle();
    lists[0](listed("term-1"));
    await settle();
    expect(box.querySelector('[data-terminals-kept="term-2"]')).not.toBeNull();
    box.querySelector("[data-terminals-kept-kill]").click();
    box.querySelector("[data-terminals-kept-confirm-kill]").click();
    await settle();
    expect(box.querySelector('[data-terminals-kept="term-2"]')).toBeNull();
    stop();
  });
});
