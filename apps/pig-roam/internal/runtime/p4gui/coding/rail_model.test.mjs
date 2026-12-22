// SPDX-License-Identifier: MIT
// Explicit-state checks of the rail's incremental drawing, over the shipped functions:
// - `syncChildren` for every pair of child orders of up to five nodes,
// - `renderPlacesSection` over `createRailStore`, for every sequence of rail events up to a depth: the rail brought up
//   to date is the rail a first draw of the same model gives.

import assert from "node:assert/strict";
import { beforeEach, describe, it } from "node:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { createParts, syncChildren } from "./keep.ts";
import { createRailStore } from "./rail-data.ts";
import { renderPlacesSection } from "./rail-sections.ts";
import { explore, instrumentDom, serialize } from "./test_support.mjs";

function arrangements(items) {
  const out = [[]];
  const walk = (chosen, left) => {
    left.forEach((item, i) => {
      const next = [...chosen, item];
      out.push(next);
      walk(next, [...left.slice(0, i), ...left.slice(i + 1)]);
    });
  };
  walk([], items);
  return out;
}

describe("incremental drawing", () => {
  let dom;
  beforeEach(() => {
    dom = instrumentDom(createTestDOM());
  });

  it("syncChildren gives every wanted order from every present one, moving no node already in place", () => {
    const nodes = Array.from({ length: 5 }, (_, i) => {
      const n = document.createElement("i");
      n.id = `n${i}`;
      return n;
    });
    const all = arrangements([0, 1, 2, 3, 4]);
    assert.equal(all.length, 326);
    let pairs = 0;
    for (const from of all) {
      for (const to of all) {
        const parent = document.createElement("div");
        parent.replaceChildren(...from.map((i) => nodes[i]));
        dom.reset();
        syncChildren(parent, to.map((i) => nodes[i]));
        pairs += 1;
        const got = parent.childNodes.map((n) => n.id).join();
        if (got !== to.map((i) => `n${i}`).join()) assert.fail(`${from} to ${to} gave ${got}`);
        const kept = from.filter((i) => to.includes(i));
        const inserted = to.length - kept.length;
        if (kept.join() === to.filter((i) => from.includes(i)).join() && dom.counts.moves !== inserted) {
          assert.fail(`${from} to ${to}: ${dom.counts.moves} moves for ${inserted} new nodes`);
        }
      }
    }
    console.log(`syncChildren: ${pairs} pairs checked`);
    assert.equal(pairs, 326 * 326);
  });

  it("the rail after any four events is the rail drawn from scratch", async () => {
    const at = (min) => new Date(Date.UTC(2026, 0, 1, 0, min)).toISOString();
    const session = (id, cwd, min) => ({ id, title: `Title ${id}`, cwd, updatedAt: at(min) });
    // Five sessions fill a level; the sixth folds under "older".
    const base = [1, 2, 3, 4].map((i) => session(`f${i}`, "/p/a", 10 + i));

    const make = () => {
      let state = {
        cwd: "/p/a",
        activeSessionId: null,
        activeDurableId: null,
        streaming: false,
        sessions: [...base, session("x", "/p/a", 5), session("y", "/p/b", 6)],
        durableConversations: [{ id: "d", title: "Old", cwd: "/p/a", updatedAt: at(1), archived: true }],
        mcpServers: [{ id: "fs", name: "Files", enabled: true }, { id: "gh", name: "Hub", enabled: false }],
      };
      const world = { redraws: 0 };
      const shell = createMockShell({
        getState: () => state,
        subscribe(fn) {
          world.emit = fn;
          return () => {};
        },
      });
      const parts = createParts();
      const store = createRailStore(shell, {
        onChange: () => world.draw(),
        onSelectTarget() {},
        onOpenSettings() {},
      });
      const options = () => ({ root: "pi", model: store.model, onDialog() {}, filterQuery: world.filter, onRedraw: () => world.draw() });
      world.filter = "";
      world.draw = () => {
        world.nav = renderPlacesSection({ ...options(), parts });
        parts.finish();
      };
      world.set = (patch) => {
        state = { ...state, ...patch };
        world.emit(state);
      };
      world.state = () => state;
      world.fresh = () => {
        const own = createParts();
        for (const key of ["places:older", "places:groups", "places:folds"]) {
          const open = parts.state(key, () => new Set());
          own.state(key, () => new Set(open));
        }
        return renderPlacesSection({ ...options(), parts: own });
      };
      world.store = store;
      world.dispose = () => store.dispose();
      store.model.setThings("all");
      world.draw();
      return world;
    };

    const rows = (world) => world.state().sessions;
    const patchRow = (world, id, patch) => world.set({ sessions: rows(world).map((s) => (s.id === id ? { ...s, ...patch } : s)) });
    const moves = {
      poll: (w) => w.set({ sessions: rows(w).map((s) => ({ ...s })) }),
      rename: (w) => patchRow(w, "x", { title: "Renamed", updatedAt: at(50) }),
      moveFolder: (w) => patchRow(w, "x", { cwd: "/p/b" }),
      remove: (w) => w.set({ sessions: rows(w).filter((s) => s.id !== "x") }),
      add: (w) => w.set({ sessions: [session("z", "/p/c", 60), ...rows(w).filter((s) => s.id !== "z")] }),
      twin: (w) => w.set({ sessions: [...rows(w).filter((s) => s.harness !== "other"), { ...session("y", "/p/b", 7), harness: "other" }] }),
      select: (w) => w.set({ activeSessionId: "x" }),
      stream: (w) => w.set({ streaming: !w.state().streaming }),
      restore: (w) => w.set({ durableConversations: w.state().durableConversations.map((c) => ({ ...c, archived: false })) }),
      foldA: (w) => w.store.model.toggle("/p/a", !w.store.model.expanded("/p/a")),
      archive: (w) => w.store.model.setArchiveOpen(!w.store.model.archiveOpen),
      older: (w) => w.nav.querySelector("[data-coding-older]")?.click(),
      hidden: (w) => w.nav.querySelector("[data-coding-things-fold]")?.click(),
      menu: (w) => w.nav.querySelector('[data-coding-item="x"]')?.querySelector("[data-coding-more]")?.click(),
      filter: (w) => {
        w.filter = w.filter ? "" : "title";
        w.draw();
      },
    };

    const depth = 4;
    const result = await explore({
      make,
      depth,
      actions: () => Object.keys(moves),
      apply: (world, name) => moves[name](world),
      key: (world) =>
        serialize(world.nav) +
        JSON.stringify([world.state(), world.filter]) +
        ["/p/a", "/p/b"].map((p) => world.store.model.expanded(p)).join() ,
      check(world) {
        const held = world.nav.querySelector("[role=menu]");
        if (!held && serialize(world.nav) !== serialize(world.fresh())) {
          assert.fail(`incremental rail differs:\n${serialize(world.nav)}\n${serialize(world.fresh())}`);
        }
        // Another poll of the same rows creates nothing and leaves every node where it is.
        const before = world.nav.querySelectorAll("li");
        dom.reset();
        moves.poll(world);
        assert.equal(dom.created() + dom.counts.moves, 0, "an unchanged poll touched the page");
        const after = world.nav.querySelectorAll("li");
        assert.ok(before.length === after.length && before.every((n, i) => n === after[i]), "a row was replaced");
        if (held) {
          // The row changes under its open menu: the menu stays, and the change shows once it closes.
          patchRow(world, "x", { title: "Title changed while open" });
          assert.ok(world.nav.querySelector("[role=menu]") === held, "the open menu closed");
          moves.menu(world);
          assert.equal(serialize(world.nav), serialize(world.fresh()));
        }
      },
    });
    console.log(`rail merge: ${result.states} states, ${result.transitions} transitions, depth ${depth}`);
    assert.ok(result.states > 800, `explored only ${result.states} states`);
  });
});
