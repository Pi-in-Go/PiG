import { afterEach, expect, test } from "bun:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { mountFrame } from "./frame.ts";

const globals = ["window", "document", "Event", "CustomEvent", "KeyboardEvent", "MouseEvent"];
const original = globals.map((name) => Object.getOwnPropertyDescriptor(globalThis, name));
let dispose;

afterEach(() => {
  dispose?.();
  dispose = undefined;
  globals.forEach((name, i) => {
    if (original[i]) Object.defineProperty(globalThis, name, original[i]);
    else delete globalThis[name];
  });
});

function start(extra = [], prepare = () => {}) {
  const doc = createTestDOM();
  prepare(doc);
  const element = doc.createElement;
  doc.createElement = (tag) => {
    const node = element(tag);
    node.scrollIntoView = () => {};
    return node;
  };
  doc.createElementNS = (_, tag) => doc.createElement(tag);
  globalThis.window = doc.createElement("window");
  window.location = { hostname: "localhost" };
  globalThis.CustomEvent = class extends Event {
    stopImmediatePropagation() { this.stopPropagation(); }
  };
  const root = doc.body;
  const events = [];
  const listeners = new Set();
  const views = ["roam-home", "gui-coding-app", "gui-transcript-session", "files-prompt-main", "files-pane", "pi.terminals.pane", "gui-auth-providers-hub", "p4-gui-things"].map((id) => ({
    id, title: id, pluginName: "test", slot: id === "roam-home" ? "floor" : "inspector",
    render(host, ctx) {
      events.push(["open", id, ctx.provider]);
      host.append(doc.createElement("textarea"));
      return () => events.push(["close", id]);
    },
  }));
  const shell = createMockShell({
    state: { activeRoute: "home" },
    getViews: () => views.concat(extra),
    getChromeToolbarItems: () => [],
    getCodingInspectorTabs: () => [],
    getPaletteActions: () => [],
    subscribe(listener) { listeners.add(listener); return () => listeners.delete(listener); },
    setState(patch) {
      Object.assign(shell.getState(), patch);
      for (const listener of listeners) listener(shell.getState());
    },
    setRoute: (activeRoute) => shell.setState({ activeRoute }),
  });
  dispose = mountFrame(root, { shell }, () => () => {});
  const action = (id) => root.querySelector(`[data-roam-action="${id}"]`);
  const view = (id) => root.querySelector(`[data-roam-view="${id}"]`);
  const emit = (name, detail) => window.dispatchEvent(new CustomEvent(`pig-roam:${name}`, { detail }));
  const key = (key, ctrlKey = false) => window.dispatchEvent(new CustomEvent("keydown", { key, ctrlKey }));
  return { action, events, emit, key, root, shell, view };
}

test("stream updates and pane changes keep the live composer, and teardown releases the shortcut handlers", () => {
  const { shell, action, key, view, events, root } = start();
  shell.setRoute("coding");
  action("transcript").click();
  const draft = view("gui-transcript-session").querySelector("textarea");
  draft.focus();
  draft.value = "unsent";
  shell.setState({ streaming: true });
  expect(document.activeElement).toBe(draft);
  key("3", true);
  expect(view("files-prompt-main")).not.toBeNull();
  key("4", true);
  expect(view("pi.terminals.pane")).not.toBeNull();
  action("transcript").click();
  expect(view("gui-transcript-session").querySelector("textarea").value).toBe("unsent");
  expect(events.filter((e) => e[1] === "gui-transcript-session")).toEqual([["open", "gui-transcript-session", undefined]]);
  dispose();
  dispose = undefined;
  key("k", true);
  shell.setState({ streaming: false });
  expect(root.children).toHaveLength(0);
  expect(events.filter((e) => e[0] === "close" && e[1] === "gui-transcript-session")).toHaveLength(1);
});

test("nested sheets restore focus to the original trigger and ignore clicks inside the sheet", () => {
  const { action, key, root, view } = start();
  const me = action("me");
  me.focus();
  me.click();
  action("settings").click();
  action("keys").click();
  view("gui-auth-providers-hub").click();
  expect(root.querySelectorAll("[data-roam-panel]")).toHaveLength(1);
  key("Escape");
  expect(document.activeElement).toBe(me);
  expect(view("gui-auth-providers-hub")).toBeNull();
  me.click();
  root.querySelector("[data-roam-backdrop]").click();
  expect(root.querySelector("[data-roam-panel]")).toBeNull();
  expect(document.activeElement).toBe(me);
});

test("provider hints cannot be intercepted by an unrelated OAuth view and fall back to provider settings", () => {
  const { emit, view, root, events } = start([{ id: "oauth", title: "Other", slot: "inspector", pluginName: "other" }]);
  emit("panel", { viewId: "gui-auth-sign-ins", provider: "anthropic" });
  expect(view("oauth")).toBeNull();
  expect(events.at(-1)).toEqual(["open", "gui-auth-providers-hub", "anthropic"]);
  expect(root.querySelector(".roam-provider-note").textContent).toContain("Claude");
  expect(root.querySelector(".roam-provider-note").textContent).toContain("API key");
});

test("registered auth UI receives scoped provider hints once for repeated open events", () => {
  const hints = [];
  const { emit } = start([{
    id: "gui-auth-oauth", title: "OAuth", slot: "inspector", pluginName: "@pig-roam/gui-auth-providers",
    render(node, ctx) { node.addEventListener("pig-roam:provider", (ev) => hints.push([ctx.provider, ev.detail.provider])); },
  }]);
  const detail = { viewId: "gui-auth-providers-hub", provider: "github-copilot" };
  emit("panel", detail);
  emit("panel", detail);
  expect(hints).toEqual([["github-copilot", "github-copilot"]]);
});

test("onboarding navigation consumes one-shot inspector requests without reopening a dismissed sheet", () => {
  const { shell, view, key, action } = start();
  shell.setState({ activeRoute: "coding", activeInspectorTab: "gui-things" });
  expect(view("p4-gui-things")).not.toBeNull();
  key("Escape");
  shell.setState({ activeSessionTitle: "New title" });
  expect(view("p4-gui-things")).toBeNull();
  shell.setState({ activeInspectorTab: "terminals" });
  expect(action("terminals").getAttribute("aria-current")).toBe("page");
});

test("empty palette results do not reuse a previous command, and legacy inspection uses the GUI equivalent", () => {
  const { key, root, emit, shell, view } = start();
  key("k", true);
  const search = root.querySelector('input[type="search"]');
  search.value = "no-such-result";
  search.dispatchEvent(new Event("input"));
  search.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));
  expect(shell.getState().activeRoute).toBe("home");
  search.value = "Transcript";
  search.dispatchEvent(new Event("input"));
  search.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));
  expect(view("gui-transcript-session")).not.toBeNull();
  emit("open-inspector", { viewId: "pig-roam.coding.inspector", tab: "files" });
  expect(root.querySelector("[data-roam-inspector]").querySelector('[data-roam-view="files-pane"]')).not.toBeNull();
});

test("keys pressed to record a shortcut, and Escape in the model picker, stay out of the frame", () => {
  const { shell, key, root, view, emit } = start();
  emit("panel", { viewId: "gui-auth-providers-hub" });
  const panel = view("gui-auth-providers-hub");
  const popup = document.createElement("div");
  popup.className = "gap-picker-popup";
  const search = document.createElement("input");
  popup.append(search);
  panel.append(popup);
  search.focus();
  key("Escape");
  expect(root.querySelectorAll("[data-roam-panel]")).toHaveLength(1);
  const capture = document.createElement("button");
  capture.setAttribute("data-gcs-recording", "x");
  panel.append(capture);
  capture.focus();
  key("k", true);
  key("1", true);
  key("Escape");
  expect(root.querySelector("[data-roam-panel]").getAttribute("aria-label")).toBe("gui-auth-providers-hub");
  expect(shell.getState().activeRoute).toBe("home");
  view("gui-auth-providers-hub").querySelector("textarea").focus();
  key("Escape");
  expect(root.querySelector("[data-roam-panel]")).toBeNull();
});

test("the palette lists a view once when an action opens the same view", () => {
  const { shell, key, root, view } = start([{ id: "gui-search-panel", title: "Search", slot: "inspector", pluginName: "test", render() {} }]);
  shell.getPaletteActions = () => [{ id: "search.open", label: "Search", keywords: "grep", run() {} }];
  key("k", true);
  const search = root.querySelector('input[type="search"]');
  search.value = "search";
  search.dispatchEvent(new Event("input"));
  expect(root.querySelectorAll('[data-roam-action="command"]')).toHaveLength(1);
  search.value = "grep";
  search.dispatchEvent(new Event("input"));
  search.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));
  expect(view("gui-search-panel")).not.toBeNull();
});

test("closing the inspector by shortcut or changing the page leaves the focus on a control that is still there", () => {
  const { shell, key, action, view } = start();
  shell.setRoute("coding");
  key("i", true);
  view("files-pane").querySelector("textarea").focus();
  key("i", true);
  expect(document.activeElement).toBe(action("inspector"));
  shell.setRoute("home");
  expect(document.activeElement).toBe(action("home"));
  view("roam-home").querySelector("textarea").focus();
  shell.setRoute("coding");
  expect(document.activeElement).toBe(action("coding"));
});

test("the frame keeps one page, one sheet and a live focus for every order of navigation, up to the bound", () => {
  const DEPTH = 4;
  const isLive = (node) => { while (node?.parentNode) node = node.parentNode; return node === document.documentElement; };
  const panes = { coding: "gui-coding-app", transcript: "gui-transcript-session", files: "files-prompt-main", terminals: "pi.terminals.pane" };
  // Every operation with the page it must lead to; "" keeps the page.
  const ops = {
    home: ["roam-home", (s) => s.shell.setRoute("home")],
    route: ["", (s) => s.shell.setRoute("coding")],
    ...Object.fromEntries(Object.entries(panes).map(([id, page], i) => [id, [page, (s) => s.key(String(i + 1), true)]])),
    inspector: ["", (s) => s.key("i", true)],
    things: ["", (s) => s.emit("panel", { viewId: "p4-gui-things" })],
    inspect: ["", (s) => s.emit("open-inspector", { viewId: "p4-gui-things" })],
    tab: ["", (s) => s.shell.setState({ activeInspectorTab: "gui-things" })],
    settings: ["", (s) => s.shell.setState({ activeRoute: "settings" })],
    palette: ["", (s) => s.key("k", true)],
    menu: ["", (s) => s.emit("toggle-sidebar")],
    escape: ["", (s) => s.key("Escape")],
    loading: [panes.transcript, (s) => s.emit("session-loading")],
    type: ["", (s) => (s.root.querySelector("[data-roam-panel] textarea") ?? s.root.querySelector("[data-roam-inspector] textarea") ?? s.root.querySelectorAll(".roam-pane").find((n) => !n.hidden).querySelector("textarea")).focus()],
  };
  const seen = new Set();
  let frontier = [[]];
  let sequences = 0;
  const run = (trace) => {
    dispose?.();
    const s = start();
    let page = "roam-home";
    const fail = (why) => { throw new Error(`${why}: ${trace.join(" ")}`); };
    const shown = () => s.root.querySelectorAll(".roam-pane").filter((n) => !n.hidden).map((n) => n.children.find((c) => c.dataset.roamView).dataset.roamView);
    const inspecting = () => s.root.querySelector("[data-roam-inspector]");
    for (const op of trace) {
      const before = { sheet: s.root.querySelector("[data-roam-panel]"), page: shown()[0] };
      ops[op][1](s);
      if (ops[op][0]) page = ops[op][0];
      if ((op === "route" || op === "inspector" || op === "inspect") && page === "roam-home") page = panes.coding;
      if (op === "escape" && before.sheet && s.root.querySelector("[data-roam-panel]")) fail("Escape kept the sheet");
      if (shown().join() !== page) fail(`shows ${shown()} for ${page}`);
      const sheets = s.root.querySelectorAll("[data-roam-panel]");
      if (sheets.length > 1) fail("two sheets");
      if (sheets.length && before.page !== page) fail("a sheet of the page before covers the new one");
      const main = s.root.querySelector("main");
      if (Boolean(main.inert) !== sheets.length > 0) fail("the page behind the sheet is not inert, or stays so");
      if (page === "roam-home" && inspecting()) fail("Home shows the inspector");
      const current = (s.root.querySelector(".roam-tabs")?.children ?? []).filter((b) => b.getAttribute("aria-current") === "page").map((b) => panes[b.dataset.roamAction]);
      if (current.join() !== (page === "roam-home" ? "" : page)) fail(`marks ${current} for ${page}`);
      if (document.activeElement && !isLive(document.activeElement)) fail("focus is on a removed control");
      if (s.shell.getState().activeInspectorTab) fail("an inspector request was not consumed");
      const live = {};
      for (const [kind, id] of s.events) live[id] = (live[id] ?? 0) + (kind === "open" ? 1 : -1);
      for (const [id, count] of Object.entries(live)) {
        if (count !== s.root.querySelectorAll(`[data-roam-view="${id}"]`).length) fail(`${id} is open ${count} times`);
      }
    }
    const active = document.activeElement;
    return JSON.stringify([page, s.root.querySelectorAll("[data-roam-view]").map((n) => n.dataset.roamView),
      s.root.querySelector("[data-roam-panel]")?.getAttribute("aria-label"), Boolean(inspecting()),
      active?.dataset?.roamAction ?? active?.tagName, active?.parentNode?.dataset?.roamView]);
  };
  for (let depth = 0; depth <= DEPTH; depth++) {
    const level = [];
    for (const trace of frontier) {
      sequences++;
      const state = run(trace);
      if (seen.has(state)) continue;
      seen.add(state);
      for (const op of Object.keys(ops)) level.push([...trace, op]);
    }
    frontier = level;
  }
  console.log(`frame: ${seen.size} states, ${sequences} sequences, depth ${DEPTH}`);
  expect(seen.size).toBeGreaterThan(200);
}, 30000);

test("the frame waits for the stylesheets of its views, and a failed one does not keep it hidden", () => {
  const sheets = [];
  const { root } = start([], (doc) => {
    for (const sheet of [{}, null, null]) {
      const link = doc.createElement("link");
      link.setAttribute("rel", "stylesheet");
      link.sheet = sheet;
      sheets.push(link);
      doc.head.append(link);
    }
  });
  const frame = root.querySelector(".roam-frame");
  expect(frame.hidden).toBe(true);
  sheets[1].dispatchEvent(new Event("load"));
  expect(frame.hidden).toBe(true);
  sheets[2].dispatchEvent(new Event("error"));
  expect(frame.hidden).toBe(false);
});
