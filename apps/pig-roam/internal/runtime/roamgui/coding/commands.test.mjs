// SPDX-License-Identifier: MIT
// Coding's rows in Search (upstream coding/commands.tsx and pane-commands.tsx): each does what it says, also before
// Coding was opened.

import assert from "node:assert/strict";
import { mock } from "bun:test";
import { after, beforeEach, describe, it } from "node:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { settle } from "./test_support.mjs";

mock.module("@pig-roam/app/v1/web", () => ({ defineFacet: (setup) => ({ setup }) }));
const { default: facet } = await import("./web.ts");

function open() {
  const dom = createTestDOM();
  const stored = new Map();
  Object.defineProperty(globalThis, "localStorage", {
    configurable: true, writable: true, value: { getItem: (key) => stored.get(key) ?? null, setItem: (key, value) => stored.set(key, value) },
  });
  globalThis.window = dom.createElement("window");
  globalThis.CustomEvent = class extends Event {
    stopImmediatePropagation() { this.stopPropagation(); }
  };
  const routes = [];
  const patched = [];
  const actions = new Map();
  let view;
  const drawn = [];
  const shell = createMockShell({
    renderPluginViews(host, slot) {
      const view = document.createElement("p");
      view.textContent = `a plugin's ${slot}`;
      host.append(view);
      drawn.push(slot);
      return () => drawn.splice(drawn.indexOf(slot), 1);
    },
    getState: () => ({ cwd: "/launch", sessions: [], durableConversations: [], models: [] }),
    setRoute: (route) => routes.push(route),
    getViews: () => [],
    async selectProject(path) { return path; },
    async apiFetch(path, init) {
      if (path === "/api/coding/projects?archived=true") return { projects: [{ id: "p1", name: "Alpha" }, { id: "p2", name: "Beta" }] };
      if (init?.method === "PATCH") {
        patched.push([path, JSON.parse(init.body)]);
        return { project: { id: "p2", name: "Beta", folder: "/w/b" } };
      }
      return {};
    },
  });
  facet.setup({
    shell,
    registerView: (spec) => { view = spec; return () => {}; },
    registerPaletteAction: (spec) => { actions.set(spec.id, spec); return () => {}; },
    registerShortcutHelp: () => () => {},
  });
  const root = document.createElement("div");
  document.body.appendChild(root);
  const mount = () => view.render(root, { shell });
  const offered = () => [...actions.values()].filter((action) => action.when?.() ?? true).map((action) => action.label);
  const run = (label) => [...actions.values()].find((action) => action.label === label).run();
  return { root, mount, offered, run, routes, patched, drawn };
}

const globals = ["CustomEvent", "localStorage", "window"].map((name) => [name, Object.getOwnPropertyDescriptor(globalThis, name)]);

describe("Coding in Search", () => {
  after(() => {
    for (const [name, was] of globals) {
      if (was) Object.defineProperty(globalThis, name, was);
      else delete globalThis[name];
    }
  });
  let page;
  let unmount;
  beforeEach(() => {
    unmount?.();
    unmount = undefined;
    page = open();
  });

  it("offers upstream's commands, and the things switch where it isn't", () => {
    assert.deepEqual(page.offered(), ["New session", "New project…", "New thing…", "Open settings", "Restore project…", "Hide things", "Show all things"]);
    unmount = page.mount();
    page.run("Show all things");
    assert.deepEqual(page.offered().slice(-2), ["Hide things", "Show content"]);
    page.run("Hide things");
    assert.deepEqual(page.offered().slice(-2), ["Show content", "Show all things"]);
  });

  it("opens the form a project is made with, waiting for Coding to be drawn", async () => {
    page.run("New project…");
    assert.deepEqual(page.routes, ["coding"]);
    unmount = page.mount();
    await settle();
    assert.ok(page.root.querySelector("[data-coding-new-dialog]"));
    assert.equal(page.root.querySelector("[data-coding-new-kind]").value, "project");
  });

  it("asks the Things view for what can be made", () => {
    const asked = [];
    window.addEventListener("pig-roam:panel", (ev) => asked.push(ev.detail));
    page.run("New thing…");
    assert.deepEqual(asked, [{ viewId: "p4-gui-things", part: "new" }]);
  });

  it("brings an archived project back and starts there", async () => {
    unmount = page.mount();
    page.run("Restore project…");
    await settle();
    assert.deepEqual([...document.body.querySelectorAll(".pgc-page-name")].map((n) => n.textContent), ["Alpha", "Beta"]);
    document.body.querySelector('[data-coding-restore-project="p2"]').click();
    await settle();
    assert.deepEqual(page.patched, [["/api/coding/projects/p2", { archived: false }]]);
    assert.equal(document.body.querySelector(".pgc-page"), null);
    assert.equal(page.root.querySelector("[data-coding-where]").dataset.codingWhere, "/w/b");
  });

  it("draws what plugins add to the sidebar and the page, the same nodes until it closes", async () => {
    unmount = page.mount();
    const at = (slot) => page.root.querySelector(`[data-coding-slot="${slot}"]`);
    const [sidebar, main] = [at("sidebar"), at("main")];
    assert.equal(sidebar.parentNode, page.root.querySelector("[data-coding-sidebar]"));
    assert.equal(main.parentNode, page.root.querySelector("[data-coding-main]"));
    page.run("Show all things");
    await settle();
    assert.equal(at("sidebar"), sidebar);
    assert.equal(at("main"), main);
    unmount();
    unmount = undefined;
    assert.deepEqual(page.drawn, []);
  });
});
