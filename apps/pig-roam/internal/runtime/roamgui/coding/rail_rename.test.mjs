// SPDX-License-Identifier: MIT
import assert from "node:assert/strict";
import { beforeEach, describe, it } from "node:test";
import { createTestDOM } from "../dom_test_helper.mjs";
import { renderRailRow } from "./rail-row-view.ts";

const ROW = { kind: "workspace", workspace: "s-1", parent: "pi", workspaceKind: "session", name: "Old name", presence: { kind: "present" } };

describe("Rename in the sidebar's row", () => {
  let line, calls, opened, dialogs, fail, ended;
  const draw = (narrow, row = ROW) => {
    calls = []; dialogs = []; opened = 0; ended = 0; fail = undefined;
    const rename = async (next) => { calls.push(next); if (fail) throw new Error(fail); };
    const model = {
      selected: null, folds: () => false, expanded: () => false, newIn: () => false, openRow: () => opened++,
      menu: () => ({ kind: "ready", items: [{ id: "rename", kind: "dialog", title: "Rename", icon: "rename", dialog: { kind: "rename", row, name: row.name, rename } }] }),
    };
    line = renderRailRow({ row, model, narrow, onDialog: (d) => dialogs.push(d.kind), onMenuClosed: () => ended++ });
    document.body.append(line);
  };
  const fire = (node, type, props = {}) => {
    const ev = new Event(type, { bubbles: true, cancelable: true });
    for (const [k, v] of Object.entries(props)) Object.defineProperty(ev, k, { value: v, configurable: true });
    node.dispatchEvent(ev);
  };
  const link = () => line.querySelector(".pgc-rail-link");
  const field = () => line.querySelector("[data-coding-rename]");
  const click = (detail, pointerType = "mouse", extra = {}) => {
    fire(link(), "pointerdown", { pointerType });
    fire(link(), "click", { button: 0, detail, ...extra });
  };
  const fromMenu = () => {
    line.querySelector("[data-coding-more]").click();
    line.querySelector('[data-coding-action="rename"]').click();
  };
  const settle = () => new Promise((done) => setTimeout(done, 0));
  beforeEach(() => { createTestDOM(); draw(false); });

  it("the menu's Rename makes the name a field in the row, and Enter saves it", async () => {
    fromMenu();
    assert.deepEqual(dialogs, []);
    assert.equal(field().value, "Old name");
    assert.equal(link().hidden, true);
    assert.equal(line.querySelector("[role=menu]"), null);
    field().value = "  New name ";
    fire(field(), "keydown", { key: "Enter" });
    fire(field(), "blur");
    await settle();
    assert.deepEqual(calls, ["New name"]);
    assert.equal(field(), null);
    assert.equal(link().hidden, false);
  });

  it("the second plain click of the mouse renames, the first opens; a touch or a modified click doesn't", () => {
    click(1);
    assert.equal(opened, 1);
    assert.equal(field(), null);
    click(2);
    assert.equal(opened, 1);
    assert.ok(field());
    draw(false);
    click(1, "touch"); click(2, "touch");
    assert.equal(field(), null);
    click(1); click(2, "mouse", { metaKey: true });
    assert.equal(field(), null);
  });

  it("leaving saves, Escape doesn't, and an empty or unchanged name calls nothing", async () => {
    fromMenu();
    field().value = "By blur";
    fire(field(), "blur");
    await settle();
    assert.deepEqual(calls, ["By blur"]);
    for (const [value, key] of [["Thrown away", "Escape"], ["  ", "Enter"], ["Old name", "Enter"]]) {
      draw(false);
      fromMenu();
      field().value = value;
      fire(field(), "keydown", { key });
      await settle();
      assert.deepEqual(calls, [], value);
      assert.equal(field(), null, value);
    }
  });

  it("a refusal keeps the field with its reason; leaving then sends nothing more", async () => {
    fail = "No such session";
    fromMenu();
    field().value = "Refused";
    fire(field(), "keydown", { key: "Enter" });
    await settle();
    assert.equal(field().getAttribute("aria-invalid"), "true");
    assert.equal(line.querySelector("[role=alert]").textContent, "That didn't work: No such session");
    fire(field(), "blur");
    await settle();
    assert.deepEqual(calls, ["Refused"]);
    fail = undefined;
    fire(field(), "input");
    assert.equal(field().getAttribute("aria-invalid"), null);
    fire(field(), "keydown", { key: "Enter" });
    await settle();
    assert.deepEqual(calls, ["Refused", "Refused"]);
    assert.equal(field(), null);
  });

  it("a composition's Enter isn't a save, and a phone keeps the dialog", async () => {
    fromMenu();
    field().value = "名";
    fire(field(), "keydown", { key: "Enter", isComposing: true });
    fire(field(), "keydown", { key: "Enter", keyCode: 229 });
    await settle();
    assert.deepEqual(calls, []);
    assert.ok(field());
    draw(true);
    fromMenu();
    assert.deepEqual(dialogs, ["rename"]);
    assert.equal(field(), null);
  });
});
