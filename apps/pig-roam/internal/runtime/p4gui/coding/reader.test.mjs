// SPDX-License-Identifier: MIT
// Coding for somebody who is not an owner: what is shared with them, to read, and nothing that only an owner may do.

import assert from "node:assert/strict";
import { beforeEach, describe, it } from "node:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { mountCodingApp } from "./coding-app.ts";
import { createRailStore } from "./rail-data.ts";
import { settle } from "./test_support.mjs";

function reader({ projects = [{ id: "ws-1", name: "Shared", folder: "/w/a" }], state = {} } = {}) {
  const asked = [];
  const shell = createMockShell({
    state: {
      isOwner: false, canSend: false, cwd: "", activeSessionId: null, activeDurableId: null, sessions: [], models: [],
      durableConversations: [{ id: "7", title: "Fix the parser", cwd: "/w/a", updatedAt: 1 }],
      ...state,
    },
    listProjects: async () => { asked.push("listProjects"); return []; },
    selectProject: async (path) => { asked.push("selectProject"); return path; },
    apiFetch: async (path) => { asked.push(path); return path === "/api/coding/projects" ? { projects } : {}; },
  });
  return { shell, asked };
}

async function mount(world, opts) {
  const place = document.createElement("div");
  document.body.appendChild(place);
  const app = mountCodingApp(place, world.shell, opts);
  await settle();
  return { place, app };
}

describe("Coding for somebody who reads what is shared", () => {
  beforeEach(() => createTestDOM());

  it("opens the first of their places, says why no session starts there, and lists its sessions", async () => {
    const world = reader();
    const { place, app } = await mount(world);
    assert.match(place.querySelector("[data-coding-start-denied]").textContent, /You can't start a session here/);
    assert.equal(place.querySelector("[data-coding-start-input]"), null);
    assert.match(place.querySelector("[data-coding-main-header]").textContent, /Shared/);
    assert.match(place.querySelector("[data-coding-rail]").textContent, /Shared[^]*Fix the parser/);
    for (const only of ["[data-coding-new]", "[data-coding-row-new]", "[data-coding-pi-settings]", "[data-coding-settings-gear]"]) {
      assert.equal(place.querySelector(only), null, only);
    }
    assert.deepEqual(world.asked, ["/api/coding/projects"]);
    app.dispose();
  });

  it("starts nothing where nothing is shared", async () => {
    const { place, app } = await mount(reader({ projects: [], state: { durableConversations: [] } }));
    assert.ok(place.querySelector("[data-coding-start-denied]"));
    assert.equal(place.querySelector("[data-coding-main-header]"), null);
    app.dispose();
  });

  it("offers no composer over an open session either", async () => {
    const { place, app } = await mount(reader({ state: { activeDurableId: "7", activeSessionTitle: "Fix the parser" } }));
    assert.equal(place.querySelector("[data-coding-settings-gear]"), null);
    app.setRoute({ kind: "start", place: "pi" });
    assert.ok(place.querySelector("[data-coding-start-denied]"));
    assert.equal(place.querySelector("[data-coding-start-input]"), null);
    app.dispose();
  });

  it("lets a row be opened and linked to, and nothing more", async () => {
    const world = reader();
    const opened = [];
    const store = createRailStore(world.shell, { onChange() {}, onSelectTarget: (row) => opened.push(row.name), onOpenSettings() {} });
    await store.loadAsync();
    const [target] = store.model.level(store.model.root).places;
    assert.deepEqual(store.model.menu(target).items.map(({ id }) => id), ["open", "copy-link"]);
    store.model.openRow(target);
    assert.deepEqual(opened, ["Shared"]);
    assert.deepEqual(world.asked, ["/api/coding/projects"]);
    store.dispose();
  });
});
