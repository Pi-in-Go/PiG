// SPDX-License-Identifier: MIT
import assert from "node:assert/strict";
import { beforeEach, describe, it } from "node:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { createRailStore } from "./rail-data.ts";
import { renderPlacesSection } from "./rail-sections.ts";
import { renderThingsSwitchButton } from "./rail-switches.ts";

const row = (name, kind, extra) => ({ id: `id-${name}`, name, kind, letIn: true, ...extra });
const HERE = [
  row("Vault", "pi.secrets.settings"),
  row("This device", "p4.environments.this-device"),
  row("fake", "p4.providers.fake"),
  row("Backup", "p4.backup.backup"),
  row("Skills", "pi.prompt.skills"),
  row("Coding tools", "p4.tools.coding"),
  row("Subagents", "pi.subagents.tools"),
  row("AGENTS.md files", "pi.prompt.agents-files"),
  row("Coding", "coding.workspace", { app: true }),
];

describe("Global's things in the sidebar", () => {
  let store;
  beforeEach(async () => {
    createTestDOM();
    const shell = createMockShell({ state: { mcpServers: [], skills: [], sessions: [], durableConversations: [] } });
    shell.getState = () => ({ mcpServers: [], skills: [], sessions: [], durableConversations: [] });
    shell.apiFetch = async (path) => (path === "/api/things/managed" ? { here: HERE, above: [] } : {});
    store = createRailStore(shell, { onChange() {}, onSelectTarget() {}, onOpenSettings() {} });
    await store.loadAsync();
  });
  const names = () =>
    [...renderPlacesSection({ root: "pi", model: store.model, onDialog() {} }).querySelectorAll(".pgc-rail-name")].map((n) => n.textContent).filter((name) => name !== "Archive");

  it("Show all things lists Global's settings, the agent tools together, in upstream's order; the apps stay out", () => {
    store.model.setThings("content");
    assert.deepEqual(names(), []);
    store.model.setThings("all");
    assert.deepEqual(names(), ["Agent tools", "AGENTS.md files", "Skills", "Backup", "This device", "fake", "Vault"]);
    const section = renderPlacesSection({ root: "pi", model: store.model, onDialog() {} });
    const [archive, own] = [...section.children].slice(-2);
    assert.equal(own.querySelector(".pgc-group-label").textContent, "Global");
    assert.equal(archive.dataset.codingArchive, "folded");
  });

  it("a settings row opens the view that holds it", () => {
    store.model.setThings("all");
    const opened = [];
    const saved = globalThis.window;
    globalThis.window = { dispatchEvent: (ev) => opened.push([ev.type, ev.detail.viewId]) };
    const section = renderPlacesSection({ root: "pi", model: store.model, onDialog() {} });
    section.querySelector('[data-coding-thing="id-Vault"]').click();
    globalThis.window = saved;
    assert.deepEqual(opened, [["pig-roam:panel", "gui-secrets-vault"]]);
  });

  it("the switch draws upstream's one, two and three sheets, filled", () => {
    const sheets = ["none", "content", "all"].map((value) => {
      const svg = renderThingsSwitchButton({ value, onChange() {} }).querySelector("svg");
      assert.equal(svg.getAttribute("viewBox"), "0 -960 960 960");
      assert.equal(svg.getAttribute("fill"), "currentColor");
      assert.equal(svg.getAttribute("stroke"), null);
      return svg.querySelector("path").getAttribute("d").split("M").length - 1;
    });
    // Each sheet's outline and its hole; a lower sheet shows its edge alone.
    assert.deepEqual(sheets, [2, 3, 4]);
  });
});
