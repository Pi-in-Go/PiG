// SPDX-License-Identifier: MIT
import { afterEach, beforeEach, expect, test } from "bun:test";
import { createTestDOM } from "../dom_test_helper.mjs";
import { createPaneSplits, groupOf, loadStoredPaneTree, panesOf } from "./pane-splits.ts";

const names = ["window", "document", "localStorage"];
const saved = names.map((name) => Object.getOwnPropertyDescriptor(globalThis, name));
let listeners;
let writes;

beforeEach(() => {
  createTestDOM();
  listeners = new Map();
  writes = [];
  const store = new Map();
  const window = {
    addEventListener(type, fn) { listeners.set(type, [...(listeners.get(type) ?? []), fn]); },
    removeEventListener(type, fn) { listeners.set(type, (listeners.get(type) ?? []).filter((each) => each !== fn)); },
  };
  const localStorage = {
    getItem: (key) => store.get(key) ?? null,
    setItem: (key, value) => { writes.push(key); store.set(key, value); },
    removeItem: (key) => store.delete(key),
  };
  Object.defineProperty(globalThis, "window", { value: window, configurable: true, writable: true });
  Object.defineProperty(globalThis, "localStorage", { value: localStorage, configurable: true, writable: true });
});
afterEach(() => names.forEach((name, i) => {
  if (saved[i]) Object.defineProperty(globalThis, name, saved[i]);
  else delete globalThis[name];
}));

const emit = (type, event) => { for (const fn of listeners.get(type) ?? []) fn(event); };
const listening = () => [...listeners.values()].flat().length;
const twoGroups = () => ({
  kind: "split", direction: "row", sizes: [0.5, 0.5],
  children: [
    { kind: "group", paneGroup: "g1", tabs: ["a", "b"], active: "a" },
    { kind: "group", paneGroup: "g2", tabs: ["c"], active: "c" },
  ],
});
function mount(tree = twoGroups(), options = {}) {
  const splits = createPaneSplits({
    tree, persistKey: "panes",
    panes: ["a", "b", "c", "d"].map((pane) => ({ pane, title: pane, render: () => document.createElement("p") })),
    ...options,
  });
  document.body.append(splits.element);
  return splits;
}

test("a layout whose pane was squeezed many times is still there after a reload", () => {
  const splits = mount({
    kind: "split", direction: "row", sizes: [0.5, 0.5],
    children: [
      { kind: "group", paneGroup: "g1", tabs: ["a"], active: "a" },
      { kind: "group", paneGroup: "g2", tabs: ["c", "b", "d"], active: "c" },
    ],
  });
  const group = (pane) => groupOf(splits.getTree(), pane).paneGroup;
  for (let i = 0; i < 20; i++) {
    splits.split("b", group("a"), "right");
    splits.move("b", group("c"), 0);
  }
  splits.split("b", group("a"), "bottom");
  splits.split("d", group("a"), "right");
  splits.resize([0, 0], 0, -0.5);
  splits.close("b");
  expect(panesOf(splits.getTree())).toEqual(["a", "d", "c"]);
  expect(loadStoredPaneTree("panes") && panesOf(loadStoredPaneTree("panes"))).toEqual(["a", "d", "c"]);
});

test("arrow keys keep resizing while the divider has the focus", () => {
  const splits = mount();
  splits.element.querySelector("[data-pane-divider]").focus();
  for (let i = 0; i < 3; i++) document.activeElement.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight" }));
  expect(splits.getTree().sizes[0]).toBeCloseTo(0.65, 9);
  const divider = splits.element.querySelector("[data-pane-divider]");
  expect(document.activeElement).toBe(divider);
  expect(divider.getAttribute("aria-valuenow")).toBe("65");
  expect(splits.element.querySelectorAll(".pg-cs-cell").map((cell) => cell.getAttribute("data-split-pct"))).toEqual(["65", "35"]);
});

test("a clicked tab keeps the keyboard focus", () => {
  const splits = mount();
  const tab = splits.element.querySelector('[data-pane-tab="b"]');
  tab.focus();
  tab.click();
  expect(document.activeElement).toBe(splits.element.querySelector('[data-pane-tab="b"]'));
});

test("closing the focused pane focuses the one shown next, and the last pane can close", () => {
  const focus = [];
  const splits = mount(twoGroups(), { focused: "a", onFocus: (pane) => focus.push(pane) });
  splits.element.querySelector('[data-pane-tab="a"]').focus();
  splits.element.querySelector('[data-pane-close="a"]').click();
  expect(focus).toEqual(["b"]);
  expect(document.activeElement).toBe(splits.element.querySelector('[data-pane-tab="b"]'));
  expect(splits.element.querySelector('[data-pane-group="g1"]').hasAttribute("data-focused")).toBe(true);
  splits.element.querySelector('[data-pane-close="b"]').click();
  splits.element.querySelector('[data-pane-close="c"]').click();
  expect(focus).toEqual(["b", "c"]);
  expect(panesOf(splits.getTree())).toEqual([]);
  expect(splits.element.querySelectorAll("[data-pane-tab]")).toHaveLength(0);
});

test("dragging a divider moves the mounted one, saves once and stops on pointercancel", () => {
  const splits = mount();
  const divider = splits.element.querySelector("[data-pane-divider]");
  divider.parentElement = divider.parentNode;
  divider.parentNode.getBoundingClientRect = () => ({ left: 0, top: 0, width: 1000, height: 100 });
  const drag = (end) => {
    divider.dispatchEvent(new Event("pointerdown", { button: 0, pointerId: 7, clientX: 500, clientY: 0 }));
    for (let x = 501; x <= 600; x++) emit("pointermove", { pointerId: 7, clientX: x, clientY: 0 });
    emit("pointermove", { pointerId: 8, clientX: 0, clientY: 0 });
    emit(end, { pointerId: 7, clientX: 600, clientY: 0 });
  };
  drag("pointerup");
  // A replaced divider ends a touch drag: the browser sends the rest of the gesture to the removed node.
  expect(splits.element.querySelector("[data-pane-divider]")).toBe(divider);
  expect(splits.getTree().sizes[0]).toBeCloseTo(0.6, 9);
  expect(writes).toHaveLength(1);
  expect(loadStoredPaneTree("panes").sizes[0]).toBeCloseTo(0.6, 9);
  expect(listening()).toBe(0);
  drag("pointercancel");
  expect(listening()).toBe(0);
});

test("dispose ends a drag in progress", () => {
  const splits = mount();
  const divider = splits.element.querySelector("[data-pane-divider]");
  divider.parentElement = divider.parentNode;
  divider.parentNode.getBoundingClientRect = () => ({ left: 0, top: 0, width: 1000, height: 100 });
  divider.dispatchEvent(new Event("pointerdown", { button: 0, pointerId: 1, clientX: 500, clientY: 0 }));
  splits.element.querySelector('[data-pane-tab="a"]').dispatchEvent(new Event("pointerdown", { button: 0, pointerId: 2, clientX: 5, clientY: 5 }));
  expect(listening()).toBeGreaterThan(0);
  splits.dispose();
  expect(listening()).toBe(0);
});
