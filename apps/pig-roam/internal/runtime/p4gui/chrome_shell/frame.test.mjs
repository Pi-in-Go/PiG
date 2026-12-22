// SPDX-License-Identifier: MIT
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

function start(extra = []) {
  const doc = createTestDOM();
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
