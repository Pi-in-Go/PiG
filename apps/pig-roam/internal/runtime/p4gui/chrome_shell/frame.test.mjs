import { afterEach, expect, test } from "bun:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { mountFrame } from "./frame.ts";

const globals = ["window", "document", "localStorage", "getComputedStyle", "Event", "CustomEvent", "KeyboardEvent", "MouseEvent"];
const original = globals.map((name) => Object.getOwnPropertyDescriptor(globalThis, name));
let dispose;
// What `shell.renderPluginViews` draws, when a test has plugins' views.
const slots = {};

afterEach(() => {
  delete slots.render;
  dispose?.();
  dispose = undefined;
  globals.forEach((name, i) => {
    if (original[i]) Object.defineProperty(globalThis, name, original[i]);
    else delete globalThis[name];
  });
});

function start(extra = [], prepare = () => {}, { at = "/", state = {}, matchMedia } = {}) {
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
  if (matchMedia) window.matchMedia = matchMedia;
  // The page's history: what is pushed and replaced, and Back with the popstate a browser sends.
  const entries = [at];
  const place = () => {
    const url = new URL(entries.at(-1), "http://localhost");
    window.location = { hostname: "localhost", pathname: url.pathname, search: url.search, hash: url.hash };
  };
  window.history = {
    pushState(_state, _title, url) { entries.push(url); place(); },
    replaceState(_state, _title, url) { entries[entries.length - 1] = url; place(); },
    back() { entries.pop(); place(); window.dispatchEvent(new CustomEvent("popstate")); },
  };
  place();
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
    state: { activeRoute: "home", activeSessionId: null, ...state },
    getViews: () => views.concat(extra),
    getChromeToolbarItems: () => [],
    getCodingInspectorTabs: () => [],
    getPaletteActions: () => [],
    getShortcutHelps: () => [],
    renderPluginViews: (host, slot) => slots.render?.(host, slot) ?? (() => {}),
    subscribe(listener) { listeners.add(listener); return () => listeners.delete(listener); },
    setState(patch) {
      Object.assign(shell.getState(), patch);
      for (const listener of listeners) listener(shell.getState());
    },
    setRoute: (activeRoute) => shell.setState({ activeRoute }),
  });
  const mine = [];
  dispose = mountFrame(root, { shell }, () => () => {}, (host, opts) => {
    mine.push(opts);
    host.append(doc.createElement("input"));
    return () => events.push(["close", "me"]);
  });
  const action = (id) => root.querySelector(`[data-roam-action="${id}"]`);
  const view = (id) => root.querySelector(`[data-roam-view="${id}"]`);
  const emit = (name, detail) => window.dispatchEvent(new CustomEvent(`pig-roam:${name}`, { detail }));
  const key = (key, ctrlKey = false) => window.dispatchEvent(new CustomEvent("keydown", { key, ctrlKey }));
  const back = () => window.history.back();
  return { action, back, entries, events, emit, key, mine, root, shell, view };
}

const open = (id) => ({ activeRoute: "coding", activeDurableId: id, activeSessionId: id });
const blank = { activeDurableId: null, activeSessionId: null };

test("Home, what Coding starts and each chat have an address, and Back returns to them", () => {
  const { action, back, emit, entries, root, shell } = start();
  shell.setRoute("coding");
  shell.setState(open("a/1"));
  emit("session-loading");
  shell.setState({ streaming: true });
  action("add-view").click();
  action("add-files").click();
  shell.setState(open("b"));
  emit("session-loading");
  shell.setRoute("home");
  expect(entries).toEqual(["/", "/#/coding", "/#/durable/a%2F1", "/#/durable/a%2F1/~side/files", "/#/durable/b", "/"]);
  shell.setState(open("b"));
  expect(entries.at(-1)).toBe("/#/durable/b");
  back();
  expect(shell.getState().activeRoute).toBe("home");
  back();
  // The shell opens a chat's address before the frame hears of it.
  shell.setState(open("b"));
  back();
  shell.setState(open("a/1"));
  expect(root.querySelector(".roam-frame").dataset.pane).toBe("files");
  back();
  expect(root.querySelector(".roam-frame").dataset.pane).toBe("transcript");
  expect(entries).toEqual(["/", "/#/coding", "/#/durable/a%2F1"]);
  back();
  expect(entries).toEqual(["/", "/#/coding"]);
  expect(root.querySelector(".roam-frame").dataset.pane).toBe("coding");
  back();
  expect(root.querySelector(".roam-frame").dataset.pane).toBe("home");
  expect(entries).toEqual(["/"]);
});

test("a page opened at a chat's address keeps it, and a deleted chat leaves none to go back to", () => {
  const { entries, shell } = start([], undefined, { at: "/#/durable/a", state: open("a") });
  expect(entries).toEqual(["/#/durable/a"]);
  shell.setState(blank);
  expect(entries).toEqual(["/#/coding"]);
});

test("a link's question stays until the person moves on, and the rest of the query stays after", () => {
  const { entries, shell } = start([], undefined, { at: "/?tab=files&keep=1", state: { activeRoute: "coding" } });
  expect(entries).toEqual(["/?tab=files&keep=1"]);
  shell.setRoute("home");
  expect(entries).toEqual(["/?keep=1"]);
});

test("stream updates and pane changes keep the live composer, and teardown releases the shortcut handlers", () => {
  const { shell, action, key, view, events, root } = start();
  shell.setRoute("coding");
  key("2", true);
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

test("nested sheets restore focus to the original trigger and ignore clicks inside the sheet", async () => {
  const { action, events, key, mine, root, view } = start();
  // The person's button shows once their name has been asked for.
  await new Promise((resolve) => setTimeout(resolve));
  const me = action("me");
  me.focus();
  me.click();
  mine[0].onHelp();
  expect(events.filter(([, id]) => id === "me")).toEqual([["close", "me"]]);
  key("Escape");
  expect(document.activeElement).toBe(me);
  me.click();
  const host = document.createElement("div");
  expect(mine[1].mountView("no-such-view", host)).toBeUndefined();
  const close = mine[1].mountView("gui-auth-providers-hub", host);
  expect(host.querySelector("textarea")).not.toBeNull();
  close();
  window.dispatchEvent(new CustomEvent("pig-roam:panel", { detail: { viewId: "gui-auth-providers-hub" } }));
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

test("the person's page opens at the section asked for, and Escape takes a changed name back before it closes", async () => {
  const { action, emit, key, mine, root } = start();
  await new Promise((resolve) => setTimeout(resolve));
  emit("me", { section: "profile" });
  expect(mine[0].section).toBe("profile");
  const name = root.querySelector('[data-roam-panel="me"]').querySelector("input");
  name.setAttribute("data-me-edited", "");
  name.focus();
  key("Escape");
  expect(root.querySelector('[data-roam-panel="me"]')).not.toBeNull();
  name.removeAttribute("data-me-edited");
  key("Escape");
  expect(root.querySelector('[data-roam-panel="me"]')).toBeNull();
  mine[0].onRename("Ada");
  expect(action("me").textContent).toBe("AdaA");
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
  search.value = "Chat";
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

test("Search finds the documents of the folder for the words typed last, and opens one in its view", async () => {
  const { shell, key, root, view } = start([{ id: "gui-docs-viewer", title: "Docs", slot: "inspector", pluginName: "test", render() {} }], undefined, { state: { cwd: "/w" } });
  const asked = [];
  shell.apiFetch = (path) => new Promise((resolve) => asked.push({ query: new URLSearchParams(path.split("?")[1]), resolve }));
  key("k", true);
  const search = root.querySelector('input[type="search"]');
  const type = async (text) => {
    search.value = text;
    search.dispatchEvent(new Event("input"));
    const had = asked.length;
    for (let i = 0; i < 100 && asked.length === had; i++) await Bun.sleep(10);
    return asked.at(-1);
  };
  const rows = () => [...root.querySelectorAll('[data-roam-action="command"]')].map((row) => row.getAttribute("aria-label"));
  const guide = await type("guide");
  expect([guide.query.get("q"), guide.query.get("cwd")]).toEqual(["guide", "/w"]);
  const read = await type("read");
  read.resolve({ files: [{ path: "docs/read.md", kind: "file" }, { path: "read.go", kind: "file" }, { path: "read.md", kind: "directory" }] });
  guide.resolve({ files: [{ path: "guide.md", kind: "file" }] });
  await Bun.sleep(0);
  expect(rows()).toEqual(["docs/read.md"]);
  const opened = [];
  window.addEventListener("pig-roam:panel", ({ detail }) => opened.push(detail));
  search.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));
  expect(opened).toEqual([{ viewId: "gui-docs-viewer", part: "docs/read.md" }]);
  expect(view("gui-docs-viewer")).not.toBeNull();
});

test("what plugins add to a slot stands beside its page and goes with it", () => {
  const { action, emit, root, shell } = start([], (doc) => {
    slots.open = [];
    slots.render = (host, slot) => {
      if (slot === "layout") return () => {};
      const name = doc.createElement("p");
      name.textContent = slot;
      host.append(name);
      slots.open.push(slot);
      return () => { slots.open = slots.open.filter((each) => each !== slot); };
    };
  });
  const shown = (id) => [...root.querySelector(`[data-roam-pane="${id}"]`).children].map((node) => node.dataset.roamSlot ?? node.dataset.roamView).filter(Boolean);
  expect(slots.open).toEqual(["chrome", "home"]);
  expect(root.querySelector('[data-roam-slot="layout"]')).toBeNull();
  expect(root.querySelector('[data-roam-slot="chrome"]').parentNode.className).toContain("roam-header");
  expect(shown("roam-home")).toEqual(["roam-home", "home"]);
  shell.setState(open("a"));
  emit("session-loading");
  expect(slots.open).toEqual(["chrome", "transcript", "composer"]);
  expect(shown("gui-transcript-session")).toEqual(["transcript", "gui-transcript-session", "composer"]);
  action("home").click();
  expect(slots.open).toEqual(["chrome", "home"]);
  dispose();
  dispose = undefined;
  expect(slots.open).toEqual([]);
});

test("closing the inspector by shortcut or changing the page leaves the focus on a control that is still there", () => {
  const { shell, key, action, view } = start();
  shell.setRoute("coding");
  key("i", true);
  view("files-pane").querySelector("textarea").focus();
  key("i", true);
  expect(document.activeElement).toBe(action("me"));
  key("2", true);
  key("i", true);
  view("files-pane").querySelector("textarea").focus();
  key("i", true);
  expect(document.activeElement).toBe(action("add-view"));
  shell.setRoute("home");
  expect(document.activeElement).toBe(action("home"));
  view("roam-home").querySelector("textarea").focus();
  shell.setRoute("coding");
  expect(document.activeElement).toBe(action("me"));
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
    rail: ["", (s) => s.emit("toggle-sidebar")],
    add: ["", (s) => s.action("add-view")?.click()],
    pick: [undefined, (s) => s.action("add-files")?.click()],
    close: [undefined, (s) => s.action("close-files")?.click()],
    escape: ["", (s) => s.key("Escape")],
    loading: [panes.transcript, (s) => s.emit("session-loading")],
    type: ["", (s) => (s.root.querySelector("[data-roam-panel] textarea") ?? s.root.querySelector("[data-roam-inspector] textarea") ?? s.root.querySelectorAll(".roam-pane").filter((n) => !n.hidden).at(-1).querySelector("textarea")).focus()],
  };
  const seen = new Set();
  let frontier = [[]];
  let sequences = 0;
  const run = (trace) => {
    dispose?.();
    const s = start();
    let page = "roam-home";
    // The views of the chat, the one shown last first: closing one goes back to the next, as upstream's `recent`.
    let recent = [];
    const fail = (why) => { throw new Error(`${why}: ${trace.join(" ")}`); };
    // The coding pane's projects and sessions stay beside every other pane, and never beside Home.
    const shown = () => {
      const open = s.root.querySelectorAll(".roam-pane").filter((n) => !n.hidden).map((n) => n.children.find((c) => c.dataset.roamView).dataset.roamView);
      const beside = open.length === 2 && open[0] === panes.coding && open[1] !== "roam-home";
      if (beside && s.root.querySelector(".roam-stage").dataset.pane === "coding") fail("two pages");
      return beside ? open.slice(1) : open;
    };
    const inspecting = () => s.root.querySelector("[data-roam-inspector]");
    for (const op of trace) {
      const before = { sheet: s.root.querySelector("[data-roam-panel]"), page: shown()[0], pick: s.action("add-files"), close: s.action("close-files") };
      ops[op][1](s);
      const acts = op === "pick" ? before.pick : op === "close" && before.close;
      if (acts && op === "close") recent = recent.filter((each) => each !== panes.files);
      if (acts) page = op === "pick" ? panes.files : page === panes.files ? recent[0] ?? panes.transcript : page;
      if (ops[op][0]) page = ops[op][0];
      if ((op === "route" || op === "rail" || op === "inspector" || op === "inspect") && page === "roam-home") page = panes.coding;
      if (page !== "roam-home" && page !== panes.coding) recent = [page, ...recent.filter((each) => each !== page)];
      if (op === "escape" && before.sheet && s.root.querySelector("[data-roam-panel]")) fail("Escape kept the sheet");
      if (shown().join() !== page) fail(`shows ${shown()} for ${page}`);
      const sheets = s.root.querySelectorAll("[data-roam-panel]");
      if (sheets.length > 1) fail("two sheets");
      if (sheets.length && before.page !== page) fail("a sheet of the page before covers the new one");
      const main = s.root.querySelector("main");
      if (Boolean(main.inert) !== sheets.length > 0) fail("the page behind the sheet is not inert, or stays so");
      if (sheets.length && s.root.querySelector(".roam-menu")) fail("a menu under the sheet");
      if (page === "roam-home" && inspecting()) fail("Home shows the inspector");
      const current = (s.root.querySelector(".roam-tabs")?.querySelectorAll("[aria-current=page]") ?? []).map((b) => panes[b.dataset.roamAction]);
      if (current.join() !== (page === "roam-home" || page === panes.coding ? "" : page)) fail(`marks ${current} for ${page}`);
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
      s.root.querySelector("[data-roam-panel]")?.getAttribute("aria-label"), Boolean(inspecting()), Boolean(s.root.querySelector(".roam-menu")),
      s.root.querySelector(".roam-stage").dataset.projects, s.root.querySelectorAll(".roam-tab").length,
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

for (const outcome of ["loaded", "failed"]) {
  test(`the frame asks for its font once the font's stylesheet is here, and shows when it has ${outcome}`, async () => {
    const link = {};
    const asked = [];
    let settle;
    const { root } = start([], (doc) => {
      link.el = doc.createElement("link");
      link.el.setAttribute("rel", "stylesheet");
      link.el.sheet = null;
      doc.head.append(link.el);
      doc.fonts = {
        check: () => true, // true too while no stylesheet names the font
        load: (font) => { asked.push(font); return new Promise((ok, no) => { settle = outcome === "loaded" ? ok : no; }); },
      };
    });
    const frame = root.querySelector(".roam-frame");
    expect([frame.hidden, asked.length]).toEqual([true, 0]);
    link.el.dispatchEvent(new Event("load"));
    expect([frame.hidden, asked.length]).toEqual([true, 1]);
    settle();
    await Promise.resolve();
    await Promise.resolve();
    expect(frame.hidden).toBe(false);
  });
}

test("what the sidebar opens beside a chat brings the coding pane forward, without the chat's tabs", () => {
  const { shell, action, emit, key, root } = start();
  shell.setRoute("coding");
  expect(action("transcript")).toBeNull();
  key("2", true);
  expect(action("transcript").getAttribute("aria-current")).toBe("page");
  emit("coding");
  expect(root.querySelector(".roam-stage").dataset.pane).toBe("coding");
  expect(action("transcript")).toBeNull();
  emit("chat");
  expect(root.querySelector(".roam-stage").dataset.pane).toBe("transcript");
  shell.setRoute("home");
  emit("coding");
  expect(shell.getState().activeRoute).toBe("coding");
});

test("the + adds a tab beside Chat, whose close goes back to the chat", () => {
  const { action, key, root, view } = start();
  key("2", true);
  const labels = () => root.querySelectorAll(".roam-tab").map((tab) => tab.textContent);
  expect(labels()).toEqual(["Chat"]);
  action("add-view").click();
  expect(document.activeElement).toBe(action("add-files"));
  key("ArrowDown");
  expect(document.activeElement).toBe(action("add-terminals"));
  key("Escape");
  expect(root.querySelector(".roam-menu")).toBeNull();
  expect(document.activeElement).toBe(action("add-view"));
  action("add-view").click();
  action("add-files").click();
  expect(labels()).toEqual(["Chat", "Files"]);
  expect(view("files-prompt-main")).not.toBeNull();
  action("add-view").click();
  expect(action("add-files")).toBeNull();
  action("close-files").click();
  expect(labels()).toEqual(["Chat"]);
  expect(view("files-prompt-main")).toBeNull();
  expect(action("transcript").getAttribute("aria-current")).toBe("page");
});

// Upstream opens Files in a split at the end, the chat beside it.
test("where there is room the chat stays beside Files, and follows the window", () => {
  let roomy = true;
  const changed = [];
  const matchMedia = (query) => ({
    get matches() { return roomy; },
    addEventListener: (_, fn) => { if (query.includes("48rem")) changed.push(fn); },
    removeEventListener() {},
  });
  const { action, key, root } = start([], () => {}, { matchMedia });
  const shown = () => root.querySelectorAll(".roam-pane").filter((pane) => !pane.hidden).map((pane) => pane.dataset.roamPane);
  key("2", true);
  action("add-view").click();
  action("add-files").click();
  expect(shown()).toEqual(["gui-coding-app", "gui-transcript-session", "files-prompt-main"]);
  roomy = false;
  for (const fn of changed) fn();
  expect(shown()).toEqual(["gui-coding-app", "files-prompt-main"]);
  roomy = true;
  for (const fn of changed) fn();
  expect(shown()).toEqual(["gui-coding-app", "gui-transcript-session", "files-prompt-main"]);
  key("2", true);
  expect(shown()).toEqual(["gui-coding-app", "gui-transcript-session", "files-prompt-main"]);
  expect(action("transcript").getAttribute("aria-current")).toBe("page");
  action("close-files").click();
  expect(shown()).toEqual(["gui-coding-app", "gui-transcript-session"]);
});

// Upstream opens Changes as a view of the session, never over its chat.
test("Changes opens in a tab beside the chat, from the + and from a request for the side panel", () => {
  const { action, emit, key, root, view } = start([{ id: "gui-vcs-changes", title: "Changes", slot: "inspector", pluginName: "test", render() {} }], () => {}, { matchMedia: () => ({ matches: true, addEventListener() {}, removeEventListener() {} }) });
  const shown = () => root.querySelectorAll(".roam-pane").filter((pane) => !pane.hidden).map((pane) => pane.dataset.roamPane);
  const frame = root.querySelector(".roam-frame");
  key("2", true);
  expect(frame.dataset.beside).toBeUndefined();
  action("add-view").click();
  action("add-changes").click();
  expect(shown()).toEqual(["gui-coding-app", "gui-transcript-session", "gui-vcs-changes"]);
  expect(frame.dataset.beside).toBe("");
  expect(root.querySelector("[data-roam-inspector]")).toBeNull();
  action("close-changes").click();
  expect(view("gui-vcs-changes")).toBeNull();
  expect(frame.dataset.beside).toBeUndefined();
  emit("open-inspector", { viewId: "gui-vcs-changes" });
  expect(shown()).toEqual(["gui-coding-app", "gui-transcript-session", "gui-vcs-changes"]);
});

test("the + leaves out Changes where nothing draws it", () => {
  const { action, key } = start();
  key("2", true);
  action("add-view").click();
  expect(action("add-files")).not.toBeNull();
  expect(action("add-changes")).toBeNull();
});

test("the search lists a name once, and its rows of sessions apart from its commands", () => {
  const view = (id) => ({ id, title: "Model providers", slot: "inspector", pluginName: "test", render() {} });
  const { key, root, shell } = start([view("providers-one"), view("providers-two")]);
  shell.setState({ durableConversations: [{ id: "a", title: "Model talk" }] });
  key("k", true);
  const search = root.querySelector('input[type="search"]');
  search.value = "model";
  search.dispatchEvent(new Event("input"));
  expect(root.querySelector(".roam-results").children.map((row) => row.getAttribute("aria-label") ?? row.textContent)).toEqual(["Commands", "Model providers", "Sessions", "Model talk"]);
});

test("Steps opens from the chat in a tab of its own, which the + does not offer", () => {
  const { action, emit, key, root, view } = start([{ id: "gui-transcript-steps", title: "Steps", slot: "inspector", pluginName: "test", render() {} }]);
  key("2", true);
  action("add-view").click();
  expect(action("add-steps")).toBeNull();
  emit("panel", { viewId: "gui-transcript-steps" });
  expect(root.querySelectorAll(".roam-tab").map((tab) => tab.textContent)).toEqual(["Chat", "Steps"]);
  expect(view("gui-transcript-steps")).not.toBeNull();
  action("close-steps").click();
  expect(view("gui-transcript-steps")).toBeNull();
  expect(action("transcript").getAttribute("aria-current")).toBe("page");
});

test("Coding on Home goes back to the open chat, and New session starts another", () => {
  const { shell, key, root } = start();
  let started = 0;
  window.addEventListener("pig-roam:new-session", () => started++);
  shell.setState({ activeDurableId: "c1" });
  shell.setRoute("coding");
  expect(root.querySelector(".roam-stage").dataset.pane).toBe("transcript");
  key("1", true);
  expect([root.querySelector(".roam-stage").dataset.pane, started]).toEqual(["coding", 1]);
});

test("the command menu finds sessions by the words typed", () => {
  const { shell, key, root } = start();
  const opened = [];
  shell.selectDurableConversation = async (c) => { opened.push(c.id); };
  shell.setState({ durableConversations: [{ id: "a", title: "Fix the parser", cwd: "/p/one" }, { id: "b", title: "Parser notes", archived: true }] });
  key("k", true);
  const rows = () => root.querySelectorAll('[data-roam-action="command"]').map((row) => row.getAttribute("aria-label"));
  expect(rows()).not.toContain("Fix the parser");
  const search = root.querySelector('input[type="search"]');
  search.value = "parser";
  search.dispatchEvent(new Event("input"));
  expect(rows()).toEqual(["Fix the parser"]);
  search.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));
  expect(opened).toEqual(["a"]);
});

test("somebody who is not an owner is offered nothing that only an owner may open", () => {
  const { action, emit, key, mine, root, shell, view } = start([], undefined, { state: { isOwner: false, canSend: false, activeRoute: "coding", activeDurableId: "7", activeModel: "", models: [] } });
  expect(action("connect").hidden).toBe(true);
  expect(root.querySelectorAll('[data-roam-action="add-view"]').every((add) => add.parentNode.hidden)).toBe(true);
  key("4", true);
  key("i", true);
  expect(view("pi.terminals.pane")).toBeNull();
  expect(root.querySelector("[data-roam-inspector]")).toBeNull();
  action("me").click();
  for (const owners of ["settings", "plugins", "keys"]) expect(action(owners)).toBeNull();
  expect(mine.length).toBe(1); // their own page, which holds only what is theirs
  emit("open-palette");
  expect(root.textContent).toContain("Toggle theme");
  expect(root.textContent).not.toContain("New session");
  expect(root.textContent).not.toContain("Terminals");
  shell.setState({ isOwner: true });
  expect(action("connect").hidden).toBe(false);
});

const FILE_VIEW = { id: "files-prompt-file", title: "File", slot: "inspector", pluginName: "test", render(host, ctx) { host.textContent = ctx.piece[0]; } };
const CHANGES_VIEW = { id: "gui-vcs-changes", title: "Changes", slot: "inspector", pluginName: "test", render() {} };
const roomy = () => ({ matches: true, addEventListener() {}, removeEventListener() {} });
const bandsOf = (root) => root.querySelectorAll(".roam-band").map((band) => band.querySelectorAll(".roam-tab").map((tab) => tab.children[0].textContent));
const columnsOf = (root) => root.querySelectorAll(".roam-divider").map((node) => node.getAttribute("aria-valuenow"));
function store() {
  const kept = new Map();
  globalThis.localStorage = { getItem: (k) => kept.get(k) ?? null, setItem: (k, v) => kept.set(k, v), removeItem: (k) => kept.delete(k) };
}

// Upstream: a "+" and a "…" at each group of the pane grid (layout/tab-bar.tsx, tab-menu.tsx).
test("each column has a + that adds to it and a … that lists and closes its tabs", () => {
  const { emit, key, root } = start([FILE_VIEW, CHANGES_VIEW], undefined, { matchMedia: roomy });
  key("2", true);
  const at = (i, action) => root.querySelectorAll(".roam-band")[i].querySelector(`[data-roam-action="${action}"]`);
  const menu = () => root.querySelector(".roam-menu").children.map((item) => item.textContent + (item.disabled ? " (off)" : ""));
  // A lone tab that stays has nothing to list or close.
  expect(at(0, "tab-actions").parentNode.hidden).toBe(true);
  at(0, "add-view").click();
  root.querySelector('[data-roam-action="add-files"]').click();
  emit("open-file", { path: "src/a.txt" });
  expect(bandsOf(root)).toEqual([["Chat"], ["a.txt"], ["Files"]]);
  expect(root.querySelectorAll('[data-roam-action="add-view"]')).toHaveLength(3);
  at(1, "add-view").click();
  root.querySelector('[data-roam-action="add-changes"]').click();
  expect(bandsOf(root)).toEqual([["Chat"], ["a.txt", "Changes"], ["Files"]]);
  at(1, "tab-actions").click();
  expect(menu()).toEqual(["a.txt", "Changes", "Close", "Close others", "Close all"]);
  root.querySelector(".roam-menu").children[0].click();
  expect(root.querySelector("[aria-current=page]").textContent).toBe("a.txt");
  const tab = root.querySelectorAll(".roam-tab").find((node) => node.dataset.paneTab === "gui-vcs-changes");
  tab.dispatchEvent(new Event("contextmenu", { clientX: 5, clientY: 5 }));
  expect(menu()).toEqual(["Close", "Close others", "Close to the right (off)", "Close all"]);
  root.querySelector(".roam-menu").children[1].click();
  expect(bandsOf(root)).toEqual([["Chat"], ["Changes"], ["Files"]]);
  expect(root.querySelector(".roam-menu")).toBeNull();
  root.querySelectorAll(".roam-tab").find((node) => node.dataset.paneTab === "gui-vcs-changes").children[0].dispatchEvent(new Event("auxclick", { button: 1 }));
  expect(bandsOf(root)).toEqual([["Chat"], ["Files"]]);
});

test("closing the side panel returns to the \"+\" that opened it", () => {
  const { action, key, root } = start([CHANGES_VIEW], undefined, { matchMedia: roomy });
  key("2", true);
  action("add-view").click();
  action("add-changes").click();
  action("transcript").click();
  const adds = root.querySelectorAll("[data-roam-action]").filter((node) => node.dataset.roamAction === "add-view");
  expect(adds).toHaveLength(2);
  adds[1].click();
  action("inspector").click();
  action("close-inspector").click();
  expect(document.activeElement).toBe(adds[1]);
});

test("the dividers go with the columns when the page shows something else, and return with them", () => {
  const { action, key, root } = start([CHANGES_VIEW], undefined, { matchMedia: roomy });
  key("2", true);
  action("add-view").click();
  action("add-changes").click();
  expect(root.querySelectorAll(".roam-divider")).toHaveLength(1);
  key("1", true);
  expect([root.querySelectorAll(".roam-band").length, root.querySelectorAll(".roam-divider").length]).toEqual([0, 0]);
  key("2", true);
  expect([root.querySelectorAll(".roam-band").length, root.querySelectorAll(".roam-divider").length]).toEqual([2, 1]);
});

test("the side panel offers the views that are of no file", () => {
  const { action, key, root } = start([FILE_VIEW], undefined, { matchMedia: roomy });
  key("2", true);
  action("add-view").click();
  action("inspector").click();
  const offered = root.querySelector("select").children.map((option) => option.value);
  expect([offered.length > 0, offered.includes("files-prompt-file")]).toEqual([true, false]);
});

test("a phone lists the open tabs in a sheet", () => {
  const { action, key, root, view } = start();
  key("2", true);
  action("add-view").click();
  action("add-files").click();
  action("tab-actions").click();
  expect(root.querySelector("[data-roam-panel]").getAttribute("aria-label")).toBe("Tabs · 2");
  expect(root.querySelector(".roam-panel-body").children.map((row) => row.textContent)).toEqual(["Chat", "Files", "Close"]);
  root.querySelector(".roam-panel-body").children[2].click();
  expect(root.querySelector("[data-roam-panel]")).toBeNull();
  expect(view("files-prompt-main")).toBeNull();
});

// Upstream: files open `grouped`, `tabs: "each"` and pending (coding/area-grid.ts, layout/tree.ts).
test("a file opens in a tab of its own, which the next preview replaces until it is kept", () => {
  const { emit, key, root } = start([FILE_VIEW], undefined, { matchMedia: roomy });
  key("2", true);
  emit("open-file", { path: "a.txt" });
  emit("open-file", { path: "src/b.txt" });
  expect(bandsOf(root)).toEqual([["Chat"], ["b.txt"]]);
  expect(root.querySelector('[data-roam-view="files-prompt-file"]').textContent).toBe("src/b.txt");
  const tab = () => root.querySelectorAll(".roam-tab").at(-1);
  expect([tab().hasAttribute("data-pending"), tab().children[0].title]).toEqual([true, "src/b.txt"]);
  tab().children[0].dispatchEvent(new Event("dblclick"));
  expect(tab().hasAttribute("data-pending")).toBe(false);
  emit("open-file", { path: "a.txt" });
  expect(bandsOf(root)).toEqual([["Chat"], ["b.txt", "a.txt"]]);
});

test("a divider moves by the arrow keys and by a drag, within upstream's limits, and its chat keeps the sizes", () => {
  store();
  const { action, emit, key, root, shell } = start([FILE_VIEW], undefined, { matchMedia: roomy, state: open("a") });
  emit("session-loading");
  action("add-view").click();
  action("add-files").click();
  const divider = () => root.querySelector(".roam-divider");
  const press = (key) => divider().dispatchEvent(new KeyboardEvent("keydown", { key }));
  expect([divider().getAttribute("role"), divider().getAttribute("aria-label"), divider().getAttribute("aria-orientation"), divider().getAttribute("aria-valuemin"), divider().getAttribute("aria-valuemax")]).toEqual(["separator", "Resize", "vertical", "10", "90"]);
  press("ArrowRight");
  expect(columnsOf(root)).toEqual(["65"]);
  for (let i = 0; i < 9; i++) press("ArrowRight");
  expect(columnsOf(root)).toEqual(["90"]);
  layOut(root);
  const send = (type, clientX, pointerId = 7) => window.dispatchEvent(new Event(type, { pointerId, clientX, clientY: 300 }));
  divider().dispatchEvent(new Event("pointerdown", { button: 0, pointerId: 7, clientX: 900, clientY: 300 }));
  send("pointermove", 700);
  expect(columnsOf(root)).toEqual(["70"]);
  send("pointermove", 100, 8);
  send("pointerup", 700);
  expect(columnsOf(root)).toEqual(["70"]);
  send("pointermove", 300);
  expect(columnsOf(root)).toEqual(["70"]);
  shell.setState(open("b"));
  emit("session-loading");
  expect(bandsOf(root)).toEqual([["Chat"]]);
  shell.setState(open("a"));
  emit("session-loading");
  expect(columnsOf(root)).toEqual(["70"]);
  key("Escape");
});

/** An area of 1000 by 600 under a row of 40, its columns as wide as their shares. */
function layOut(root) {
  const box = (left, top, width, height) => ({ left, top, width, height, right: left + width, bottom: top + height });
  const at = (node, rect) => { node.getBoundingClientRect = rect; };
  globalThis.getComputedStyle = () => ({ paddingLeft: "0", paddingRight: "0" });
  at(root.querySelector(".roam-tabs"), () => box(0, 0, 1000, 640));
  at(root.querySelector(".roam-stage"), () => box(0, 0, 1000, 640));
  const header = root.querySelector(".roam-header");
  at(header, () => box(0, 0, 1000, 40));
  for (const node of header.children) node.matches = () => false;
  const shares = () => [0, ...columnsOf(root).map((now) => Number(now) * 10)];
  root.querySelectorAll(".roam-band").forEach((band, i, all) => {
    const starts = shares().map((_, k, list) => list.slice(0, k + 1).reduce((a, b) => a + b, 0));
    const left = starts[i];
    at(band, () => box(left, 0, (starts[i + 1] ?? 1000) - left, 40));
    band.querySelectorAll(".roam-tab").forEach((tab, k) => at(tab, () => box(left + k * 100, 4, 100, 36)));
  });
}

// Upstream: layout/pane-drag.ts, a tab dropped on a band before the tab it is over, or on a body's edge or middle.
test("a tab is dragged to another column, to a new one, and back by Escape, without a change of what is shown", () => {
  const { action, emit, key, root } = start([FILE_VIEW, CHANGES_VIEW], undefined, { matchMedia: roomy });
  key("2", true);
  action("add-view").click();
  action("add-files").click();
  emit("open-file", { path: "a.txt" });
  const drag = (label, x, y, cancel = false) => {
    layOut(root);
    const tab = root.querySelectorAll(".roam-tab").find((node) => node.children[0].textContent === label).children[0];
    tab.dispatchEvent(new Event("pointerdown", { button: 0, pointerId: 1, clientX: 5, clientY: 20 }));
    window.dispatchEvent(new Event("pointermove", { pointerId: 1, clientX: 7, clientY: 20 }));
    expect(root.querySelector(".roam-ghost")).toBeNull();
    window.dispatchEvent(new Event("pointermove", { pointerId: 1, clientX: x, clientY: y }));
    expect(root.querySelector(".roam-ghost").textContent).toBe(label);
    if (cancel) window.dispatchEvent(new CustomEvent("keydown", { key: "Escape" }));
    window.dispatchEvent(new Event("pointerup", { pointerId: 1, clientX: x, clientY: y }));
    expect(root.querySelector(".roam-ghost")).toBeNull();
  };
  expect(bandsOf(root)).toEqual([["Chat"], ["a.txt"], ["Files"]]);
  drag("Files", 310, 20, true);
  expect(bandsOf(root)).toEqual([["Chat"], ["a.txt"], ["Files"]]);
  drag("Files", 310, 20);
  expect(bandsOf(root)).toEqual([["Chat"], ["Files", "a.txt"]]);
  drag("Files", 20, 300);
  expect(bandsOf(root)).toEqual([["Files"], ["Chat"], ["a.txt"]]);
  // The middle of a column takes the tab.
  drag("Files", 650, 300);
  expect(bandsOf(root)).toEqual([["Chat"], ["a.txt", "Files"]]);
  // What it shows there is what the page is at.
  expect(root.querySelector("[aria-current=page]").textContent).toBe("Files");
});

test("a press inside a column makes it the page's, and one on a control does not", () => {
  const { action, entries, key, root, view } = start([], undefined, { matchMedia: roomy, state: open("a") });
  key("2", true);
  action("add-view").click();
  action("add-files").click();
  const steps = entries.length;
  const current = () => root.querySelector("[aria-current=page]").dataset.roamAction;
  const press = (node) => node.dispatchEvent(new Event("pointerdown", { button: 0 }));
  const control = document.createElement("button");
  view("gui-transcript-session").append(control);
  press(control);
  expect(current()).toBe("files");
  press(view("gui-transcript-session").querySelector("textarea"));
  expect([current(), entries.at(-1), entries.length]).toEqual(["transcript", "/#/durable/a", steps]);
});

// Upstream keeps the focused view (`~side/<part>/…`) and an open modal route in the address.
test("a reload at a file's address, or a sheet's, shows them again, and Back goes through both", () => {
  store();
  const first = start([FILE_VIEW], undefined, { matchMedia: roomy, state: open("a") });
  first.emit("session-loading");
  first.emit("open-file", { path: "src/a b.txt" });
  first.emit("panel", { viewId: "p4-gui-things" });
  const address = "/#/durable/a/~side/file/src/a%20b.txt";
  expect(first.entries).toEqual(["/", "/#/durable/a", address, `${address}/~p4-gui-things`].slice(first.entries.length === 4 ? 0 : 1));
  const at = first.entries.at(-1);
  dispose();
  const { back, emit, entries, key, root } = start([FILE_VIEW], undefined, { matchMedia: roomy, state: open("a"), at });
  emit("session-loading");
  expect(root.querySelector('[data-roam-view="files-prompt-file"]').textContent).toBe("src/a b.txt");
  expect(root.querySelector("[data-roam-panel]").dataset.roamPanel).toBe("p4-gui-things");
  expect(entries).toEqual([at]);
  key("Escape");
  expect(entries).toEqual([address]);
  // Opened from this page, a sheet's own step is what closing goes back over.
  emit("panel", { viewId: "p4-gui-things" });
  expect(entries).toEqual([address, at]);
  key("Escape");
  expect(entries).toEqual([address]);
  emit("panel", { viewId: "p4-gui-things" });
  back();
  expect([root.querySelector("[data-roam-panel]"), entries]).toEqual([null, [address]]);
  key("2", true);
  expect(entries).toEqual([address, "/#/durable/a"]);
  back();
  expect(root.querySelector(".roam-frame").dataset.pane).toBe("file");
});

test("a sheet over Home has an address, and a view waits for the folder of a chat still being read", () => {
  const home = start([], undefined, { at: "/#/~settings" });
  expect(home.root.querySelector("[data-roam-panel]").dataset.roamPanel).toBe("settings");
  home.key("Escape");
  expect(home.entries).toEqual(["/"]);
  dispose();
  const { root, shell, view } = start([FILE_VIEW], undefined, { matchMedia: roomy, at: "/#/durable/a/~side/file/a.txt", state: { ...open("a"), loadingSession: true, activeSessionTitle: null } });
  expect(view("files-prompt-file")).toBeNull();
  shell.setState({ loadingSession: false, activeSessionTitle: "A" });
  expect(view("files-prompt-file").textContent).toBe("a.txt");
  expect(root.querySelector("[aria-current=page]").textContent).toBe("a.txt");
});

test("a folder named like a mark of the address is a folder", () => {
  store();
  const first = start([FILE_VIEW], undefined, { matchMedia: roomy, state: open("a") });
  first.emit("session-loading");
  first.emit("open-file", { path: "~plugins/~side/a.txt" });
  const at = first.entries.at(-1);
  expect(at).toBe("/#/durable/a/~side/file/%7Eplugins/%7Eside/a.txt");
  dispose();
  const { emit, root } = start([FILE_VIEW], undefined, { matchMedia: roomy, state: open("a"), at });
  emit("session-loading");
  expect(root.querySelector('[data-roam-view="files-prompt-file"]').textContent).toBe("~plugins/~side/a.txt");
  expect(root.querySelector("[data-roam-panel]")).toBe(null);
});
