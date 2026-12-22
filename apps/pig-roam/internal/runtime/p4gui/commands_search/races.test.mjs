// SPDX-License-Identifier: MIT
import { afterAll, beforeEach, expect, mock, test } from "bun:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { createCommandsSearchApi } from "./api_client.ts";
import { renderCommandPalette } from "./command_palette.ts";
import { createKeybindingStore } from "./keybindings.ts";
import { renderKeysEditor } from "./keys_editor.ts";
import { messages } from "./messages.ts";
import { renderSearchPanel } from "./search_panel.ts";

mock.module("@pig-roam/app/v1/web", () => ({ defineFacet: (setup) => ({ setup }) }));
const { default: facet } = await import("./web.ts");

const saved = Object.getOwnPropertyDescriptor(globalThis, "document");
afterAll(() => {
  if (saved) Object.defineProperty(globalThis, "document", saved);
  else delete globalThis.document;
});
beforeEach(() => { createTestDOM(); });

const flush = async () => { for (let i = 0; i < 12; i++) await Promise.resolve(); };
const press = (node, key, more = {}) => node.dispatchEvent(new KeyboardEvent("keydown", { key, ...more }));
function deferred() {
  let resolve, reject;
  const promise = new Promise((yes, no) => { resolve = yes; reject = no; });
  return { promise, resolve, reject };
}

// Every search is held open until the test answers it.
function mountSearch() {
  const host = document.createElement("div");
  document.body.append(host);
  const searches = [];
  const signals = [];
  const shell = createMockShell({
    async apiFetch(path, opts) {
      if (opts?.signal) signals.push(opts.signal);
      if (path.startsWith("/api/durable")) return { conversations: [] };
      if (path.startsWith("/api/coding")) return { rows: [] };
      const query = new URLSearchParams(path.split("?")[1]).get("q");
      const call = { query, open: true, ...deferred() };
      searches.push(call);
      return call.promise;
    },
  });
  const dispose = renderSearchPanel(host, { api: createCommandsSearchApi(shell), shell, debounceMs: 0 });
  const input = host.querySelector("input");
  const type = (value) => { input.value = value; input.dispatchEvent(new Event("input")); };
  const answer = (call, error) => {
    call.open = false;
    if (error) call.reject(new Error(error));
    else call.resolve({ cwd: "", query: call.query, matches: [{ path: `${call.query}.txt`, line: 1, text: "" }] });
    return flush();
  };
  return { host, input, type, answer, searches, signals, dispose };
}
// The mock DOM keeps an element's own text apart from the text of its children.
const alertText = (host) => { const node = host.querySelector('[role="alert"]'); return node ? node._text || node.textContent : ""; };
const files = (host) => host.querySelectorAll("[data-gcs-file-path]").map((row) => row.getAttribute("data-gcs-file-path"));

test("Escape and an emptied field end a search in flight", async () => {
  for (const clear of [(s) => press(s.input, "Escape"), (s) => s.type("")]) {
    const s = mountSearch();
    s.type("alpha");
    clear(s);
    expect(s.host.querySelector(".gcs-search-results").textContent).toBe(messages.searchIdle);
    await s.answer(s.searches[0], "workspace is offline");
    expect(s.host.querySelector('[role="alert"]')).toBeNull();
    s.dispose();
  }
});

test("a result for an earlier query does not replace the too-long notice", async () => {
  const s = mountSearch();
  s.type("alpha");
  s.type("x".repeat(201));
  await s.answer(s.searches[0]);
  expect(alertText(s.host)).toContain("200");
  expect(files(s.host)).toEqual([]);
});

test("a replaced or closed search is aborted", async () => {
  const s = mountSearch();
  s.type("a");
  const first = [...s.signals];
  expect(first).toHaveLength(3);
  s.type("ab");
  expect(first.every((signal) => signal.aborted)).toBe(true);
  s.dispose();
  expect(s.signals.every((signal) => signal.aborted)).toBe(true);
});

test("a chosen search scope keeps the focus", async () => {
  const s = mountSearch();
  const tab = s.host.querySelector('[data-gcs-scope="files"]');
  tab.focus();
  tab.click();
  expect(document.activeElement).toBe(s.host.querySelector('[data-gcs-scope="files"]'));
  expect(document.activeElement.classList.contains("gcs-tab-active")).toBe(true);
});

test("the search panel shows only the latest query, for every order of typing, answers and Escape", async () => {
  const DEPTH = 6;
  const seen = new Set();
  let frontier = [[]];
  let sequences = 0;
  const run = async (trace) => {
    const s = mountSearch();
    let query = "";
    for (const op of trace) {
      if (op.type !== undefined) { query = op.type; s.type(op.type); }
      else if (op.escape) { query = ""; press(s.input, "Escape"); }
      else await s.answer(s.searches[op.answer], op.error);
    }
    const label = JSON.stringify(trace);
    const alert = alertText(s.host);
    const results = s.host.querySelector(".gcs-search-results").textContent;
    const last = s.searches.findLastIndex((c) => c.query === query);
    // Only the last search started may speak, and only while its query is the one typed.
    const live = query !== "" && query.length <= 200 ? s.searches[last] : undefined;
    const settled = live && !live.open ? trace.find((op) => op.answer === last) : undefined;
    if (!query && (results !== messages.searchIdle || alert)) throw new Error(`not idle: ${label}: ${results} ${alert}`);
    if (query.length > 200 && (!alert.includes("200") || files(s.host).length)) throw new Error(`notice lost: ${label}`);
    if (live?.open && results !== messages.searchLoading) throw new Error(`not loading: ${label}: ${results}`);
    if (settled && !settled.error && files(s.host).join() !== `${query}.txt`) throw new Error(`stale results: ${label}: ${files(s.host)}`);
    if (settled?.error && !alert.includes(settled.error)) throw new Error(`error lost: ${label}`);
    const state = JSON.stringify([query, results, alert, s.searches.map((c) => [c.query, c.open])]);
    const next = [
      ...["a", "ab", "", "x".repeat(201)].map((type) => ({ type })), { escape: true },
      ...s.searches.flatMap((c, answer) => c.open ? [{ answer }, { answer, error: `E${answer}` }] : []),
    ];
    s.dispose();
    return { state, next };
  };
  for (let depth = 0; depth <= DEPTH; depth++) {
    const level = [];
    for (const trace of frontier) {
      sequences++;
      const { state, next } = await run(trace);
      if (seen.has(state)) continue;
      seen.add(state);
      for (const op of next) level.push([...trace, op]);
    }
    frontier = level;
  }
  console.log(`search panel: ${seen.size} states, ${sequences} sequences, depth ${DEPTH}`);
  expect(seen.size).toBeGreaterThan(500);
});

function mountPalette(actions, conversations) {
  const host = document.createElement("div");
  document.body.append(host);
  const shell = createMockShell({ getPaletteActions: () => actions, selectDurableConversation: async (id) => ran.push(id) });
  const ran = [];
  renderCommandPalette(host, {
    shell, store: createKeybindingStore(),
    api: { listDurableConversations: () => conversations },
  });
  return { host, input: host.querySelector("input"), ran };
}

test("recent sessions that load late do not move the selection to another entry", async () => {
  const ran = [];
  const rows = deferred();
  const actions = ["Deploy docs", "Deploy site"].map((label) => ({ id: label, label, run: () => { ran.push(label); } }));
  const p = mountPalette(actions, rows.promise);
  p.input.value = "docs";
  p.input.dispatchEvent(new Event("input"));
  expect(p.host.querySelector('[aria-selected="true"]').textContent).toContain("Deploy docs");
  rows.resolve([{ id: "s1", title: "docs", cwd: "" }]);
  await flush();
  p.input.value = "deploy";
  p.input.dispatchEvent(new Event("input"));
  press(p.input, "ArrowDown");
  const picked = p.host.querySelector('[aria-selected="true"]').textContent;
  press(p.input, "Enter");
  expect(picked).toContain(ran[0]);
});

test("the selected entry survives sessions that rank above it", async () => {
  const ran = [];
  const rows = deferred();
  const p = mountPalette([{ id: "x", label: "Review", keywords: "docs", run: () => { ran.push("Review"); } }], rows.promise);
  p.input.value = "docs";
  p.input.dispatchEvent(new Event("input"));
  rows.resolve([{ id: "s1", title: "docs", cwd: "" }]);
  await flush();
  expect(p.host.querySelectorAll('[role="option"]')).toHaveLength(2);
  press(p.input, "Enter");
  await flush();
  expect([ran, p.ran]).toEqual([["Review"], []]);
});

test("arrow keys scroll the selected entry into view, and Enter ends an IME composition only", () => {
  const ran = [];
  const p = mountPalette(["one", "two", "three"].map((label) => ({ id: label, label, run: () => { ran.push(label); } })), new Promise(() => {}));
  const scrolled = [];
  for (const row of p.host.querySelectorAll('[role="option"]')) row.scrollIntoView = () => scrolled.push(row.id);
  press(p.input, "ArrowDown");
  expect(scrolled).toEqual(["gcs-opt-1"]);
  press(p.input, "Enter", { isComposing: true });
  expect(ran).toEqual([]);
});

function mountKeys(getPrefs = async () => ({})) {
  const host = document.createElement("div");
  document.body.append(host);
  renderKeysEditor(host, { shell: createMockShell(), store: createKeybindingStore(), api: { getPrefs, getPreferences: async () => ({}) } });
  return host;
}
const keyOf = (host, id) => host.querySelector(`[data-gcs-key-action="${id}"]`).querySelectorAll("kbd").map((k) => k.textContent).join("+");

test("a shortcut is recorded from the keys a keyboard sends, modifiers first", async () => {
  const host = mountKeys();
  await flush();
  host.querySelector('[data-gcs-rebind="session.new"]').click();
  press(document.activeElement, "Meta", { metaKey: true });
  press(document.activeElement, "Shift", { metaKey: true, shiftKey: true });
  expect(host.querySelector('[role="alert"]')).toBeNull();
  press(document.activeElement, "y", { metaKey: true, shiftKey: true });
  expect(keyOf(host, "session.new")).toBe("Mod+Shift+Y");
  expect(document.activeElement).toBe(host.querySelector('[data-gcs-rebind="session.new"]'));
});

test("an unusable key keeps recording", async () => {
  const host = mountKeys();
  await flush();
  host.querySelector('[data-gcs-rebind="session.new"]').click();
  press(document.activeElement, "y");
  expect(host.querySelector('[role="alert"]').textContent).toBe(messages.keysInvalidCombo);
  press(document.activeElement, "y", { ctrlKey: true });
  expect(keyOf(host, "session.new")).toBe("Mod+Y");
});

test("a shortcut changed while the panel loads is kept", async () => {
  const prefs = deferred();
  const host = mountKeys(() => prefs.promise);
  host.querySelector('[data-gcs-rebind="session.new"]').click();
  press(document.activeElement, "y", { ctrlKey: true });
  prefs.resolve({});
  await flush();
  expect(keyOf(host, "session.new")).toBe("Mod+Y");
});

test("a chosen hub tab keeps the focus", () => {
  let tab;
  const host = {
    shell: createMockShell(), registerCodingInspectorTab: (spec) => { tab = spec; return () => {}; },
    registerView: () => () => {}, onDispose() {},
  };
  facet.setup(host);
  const container = document.createElement("div");
  document.body.append(container);
  tab.render(container, { shell: host.shell });
  const button = container.querySelector('[data-gcs-tab="search"]');
  button.focus();
  button.click();
  expect(document.activeElement).toBe(container.querySelector('[data-gcs-tab="search"]'));
  expect(document.activeElement.classList.contains("gcs-tab-active")).toBe(true);
});
