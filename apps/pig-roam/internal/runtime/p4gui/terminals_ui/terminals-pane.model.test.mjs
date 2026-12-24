// SPDX-License-Identifier: MIT
// Drives the shipped terminals pane, its sockets and its requests through every order of person, server and network
// events up to a bound. The server answers a request with what was true when it arrived.
import { expect, test } from "bun:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { createTerminalsPane } from "./terminals-pane.ts";

const settle = async () => { for (let i = 0; i < 8; i++) await Promise.resolve(); };
const status = (code) => Object.assign(new Error(`HTTP ${code}`), { status: code });

function world() {
  createTestDOM();
  const w = { sockets: [], requests: [], live: new Set(), opened: 0, removed: new Set(), disposed: false, typed: 0 };
  globalThis.WebSocket = class {
    readyState = 0;
    keys = 0;
    constructor(url) { this.id = String(url).match(/term-\d+/)[0]; w.sockets.push(this); }
    send(text) { if (JSON.parse(text).type === "key") this.keys++; }
    close() { if (this.readyState !== 3) { this.readyState = 3; w.live.delete(this.id); this.onclose?.(); } }
  };
  const ask = (name, answer) => new Promise((resolve, reject) => {
    w.requests.push({ name, reply: () => { try { resolve(answer()); } catch (err) { reject(err); } } });
  });
  const kill = (id) => {
    if (!w.live.delete(id)) throw status(404);
    w.sockets.find((s) => s.id === id)?.close();
  };
  const shell = createMockShell({
    listTerminals: () => {
      const terminals = [...w.live].map((id) => ({ id, cwd: "/w", cols: 80, rows: 24 }));
      return ask(`list ${[...w.live]}`, () => ({ supported: true, max: 8, terminals }));
    },
    openTerminal: () => {
      const id = `term-${++w.opened}`;
      w.live.add(id);
      return ask("open", () => ({ id, wsUrl: `/api/terminals/${id}/ws` }));
    },
    // The first terminal runs a job, the second one is idle.
    apiFetch: (path) => {
      const id = path.match(/term-\d+/)[0];
      return ask(`idle ${id}`, () => {
        if (id === "term-1" && w.live.has(id)) return { kind: "busy", program: "npm" };
        kill(id);
        return { kind: "ended" };
      });
    },
    closeTerminal: (id) => ask(`close ${id}`, () => kill(id)),
  });
  w.pane = createTerminalsPane({ shell, narrow: false, showKeyRow: false });
  document.body.append(w.pane.element);
  w.$ = (sel) => w.pane.element.querySelector(sel);
  w.items = () => w.pane.element.querySelectorAll("[data-terminals-item]");
  w.shown = () => w.$("[data-terminal]")?.getAttribute("data-terminal");
  return w;
}

function moves(w) {
  const out = [];
  w.requests.forEach((r, i) => out.push([`reply ${r.name}`, () => { w.requests.splice(i, 1); r.reply(); }]));
  for (const s of w.sockets) {
    if (s.readyState === 0) out.push([`connect ${s.id}`, () => { s.readyState = 1; s.onopen(); }]);
    if (s.readyState === 1) out.push([`exit ${s.id}`, () => s.close()]);
  }
  if (w.disposed) return out;
  if (w.opened < 2) out.push(["new", () => void w.pane.openNew()]);
  if (w.requests.filter((r) => r.name.startsWith("list")).length < 2) out.push(["refresh", () => void w.pane.refresh()]);
  for (const item of w.items()) {
    const id = item.getAttribute("data-terminals-item");
    if (id !== w.shown()) out.push([`show ${id}`, () => item.click()]);
    const button = w.$(`[data-terminals-kill="${id}"]`);
    if (!button.disabled) out.push([`kill ${id}`, () => button.click()]);
  }
  const confirm = w.$("[data-terminals-busy-confirm]");
  if (confirm) out.push(["confirm", () => confirm.click()], ["cancel", () => w.$("[data-terminals-busy-cancel]").click()]);
  out.push(["dispose", () => { w.disposed = true; w.pane.dispose(); }]);
  return out;
}

function check(w) {
  const open = w.sockets.filter((s) => s.readyState !== 3);
  if (w.disposed) return open.length ? "a socket outlives the pane" : "";
  if (w.$("[data-terminals-error]")?.textContent.includes("404")) return "removing a gone terminal failed";
  const ids = w.items().map((i) => i.getAttribute("data-terminals-item"));
  if (new Set(ids).size !== ids.length) return `a terminal is listed twice: ${ids}`;
  for (const s of open) if (!ids.includes(s.id)) return `${s.id} is connected but not listed`;
  const shown = w.shown();
  if (ids.length > 0 !== Boolean(shown)) return "terminals exist but none is shown";
  if (shown) {
    const socket = w.sockets.find((s) => s.id === shown);
    const field = w.$("[data-terminal-input]");
    if (field.disabled !== (socket?.readyState !== 1)) return `${shown}'s input is ${field.disabled ? "off" : "on"} with its socket in state ${socket?.readyState}`;
    const before = w.sockets.map((s) => s.keys);
    if (!field.disabled) {
      field.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", code: "Enter" }));
      if (w.sockets.some((s, i) => s.keys - before[i] !== (s === socket ? 1 : 0))) return "a key reached another terminal";
    }
  }
  for (const id of w.removed) if (ids.includes(id)) return `${id} came back after it was removed`;
  for (const s of w.sockets) if (s.readyState === 3 && !ids.includes(s.id)) w.removed.add(s.id);
  return "";
}

const look = (w) => JSON.stringify([
  w.disposed, w.opened, [...w.removed], [...w.live], w.requests.map((r) => r.name), w.sockets.map((s) => s.readyState),
  w.disposed ? "" : [w.shown(), w.items().map((i) => i.getAttribute("data-terminals-item") + i.hasAttribute("data-terminals-ended")),
    Boolean(w.$("[data-terminals-busy]")), w.$("[data-terminals-error]")?.textContent, w.$("[data-terminals-new]")?.disabled],
]);

test("every order of the pane's requests, sockets and clicks up to nine keeps it consistent and never stuck", async () => {
  const previous = globalThis.WebSocket;
  const seen = new Set();
  let runs = 0;
  try {
    // The person starts from a pane whose first list is still on its way.
    const run = async (route) => {
      runs++;
      const w = world();
      void w.pane.refresh();
      await settle();
      for (const index of route) {
        const [name, act] = moves(w)[index];
        w.trace = [...(w.trace ?? []), name];
        act();
        await settle();
        const wrong = check(w);
        if (wrong) throw new Error(`${wrong} after ${w.trace.join(", ")}`);
      }
      const result = { key: look(w), next: moves(w).length };
      // Let the network finish: the pane must have loaded, be ready for a new action, and list all that lives.
      for (let i = 0; w.requests.length; i++) {
        if (i > 20) throw new Error(`requests never end after ${w.trace}`);
        w.requests.shift().reply();
        await settle();
      }
      const wrong = check(w);
      if (wrong) throw new Error(`${wrong} once settled after ${w.trace}`);
      if (w.disposed) {
        if (w.live.size) throw new Error(`${[...w.live]} runs unseen after ${w.trace}`);
      } else {
        if (w.$("[data-terminals-new]").disabled) throw new Error(`no new terminal can be opened after ${w.trace}`);
        const ids = w.items().map((i) => i.getAttribute("data-terminals-item"));
        for (const id of w.live) if (!ids.includes(id)) throw new Error(`${id} runs unlisted after ${w.trace}`);
        w.pane.dispose();
      }
      return result;
    };
    let frontier = [[]];
    seen.add((await run([])).key);
    for (let depth = 0; depth < 9; depth++) {
      const next = [];
      for (const route of frontier) {
        const w = await run(route);
        for (let i = 0; i < w.next; i++) {
          const { key } = await run([...route, i]);
          if (seen.has(key)) continue;
          seen.add(key);
          next.push([...route, i]);
        }
      }
      frontier = next;
    }
    console.log(`terminals pane: ${seen.size} states, ${runs} runs`);
    expect(seen.size).toBeGreaterThan(500);
  } finally {
    globalThis.WebSocket = previous;
  }
}, 30000);
