// SPDX-License-Identifier: MIT
// Explicit-state model checks of the shipped pane tree and of the mounted PaneSplits view.
import { afterAll, beforeEach, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { createTestDOM } from "../dom_test_helper.mjs";
import {
  activatePane, closePane, closePanes, createPaneSplits, groupsOf, movePane, openPane, panesOf,
  parsePaneTree, resizeSplit, splitPane,
} from "./pane-splits.ts";

const PANES = ["a", "b", "c"];
const EDGES = ["left", "right", "top", "bottom"];
const savedDocument = Object.getOwnPropertyDescriptor(globalThis, "document");
afterAll(() => {
  if (savedDocument) Object.defineProperty(globalThis, "document", savedDocument);
  else delete globalThis.document;
});

const bits = new DataView(new ArrayBuffer(8));
function hex(x) {
  bits.setFloat64(0, x);
  return bits.getBigUint64(0).toString(16).padStart(16, "0");
}
// The same text as internal/layout/model_test.go: shares are compared bit for bit.
function canon(node) {
  if (node.kind === "group") return `[${node.paneGroup}:${node.tabs.join(",")}|${node.active ?? "-"}]`;
  return `${node.direction}(${node.children.map((c, i) => `${hex(node.sizes[i])}${canon(c)}`).join(" ")})`;
}
function splitsOf(node, path = []) {
  return node.kind === "group" ? [] : [[path, node], ...node.children.flatMap((c, i) => splitsOf(c, [...path, i]))];
}

function wellFormed(tree, where) {
  const fail = (why) => { throw new Error(`${why} after ${where}: ${canon(tree)}`); };
  const panes = panesOf(tree);
  const groups = groupsOf(tree);
  if (new Set(panes).size !== panes.length) fail("duplicate pane");
  if (new Set(groups.map((g) => g.paneGroup)).size !== groups.length) fail("duplicate group");
  for (const g of groups) {
    if (g.tabs.length ? !g.tabs.includes(g.active) : g.active !== null || tree !== g) fail("bad active tab");
  }
  for (const [, s] of splitsOf(tree)) {
    if (s.children.length < 2 || s.children.length !== s.sizes.length) fail("degenerate split");
    if (s.children.some((c) => c.kind === "split" && c.direction === s.direction)) fail("unmerged split");
    if (s.sizes.some((x) => !(x > 0))) fail("share is not positive");
    if (Math.abs(s.sizes.reduce((x, y) => x + y, 0) - 1) > 1e-9) fail("shares do not sum to 1");
  }
  const back = parsePaneTree(JSON.parse(JSON.stringify(tree)));
  const shape = (n) => canon(n).replace(/[0-9a-f]{16}/g, "");
  if (!back || shape(back) !== shape(tree)) fail("restore changed the tree");
  const sizes = (n) => splitsOf(n).flatMap(([, s]) => s.sizes);
  if (sizes(back).some((x, i) => Math.abs(x - sizes(tree)[i]) > 1e-9)) fail("restore changed the shares");
}

function* steps(tree) {
  const open = panesOf(tree);
  const groups = groupsOf(tree);
  for (const p of PANES) {
    if (open.includes(p)) {
      yield [`activate ${p}`, activatePane(tree, p), open];
      yield [`close ${p}`, closePane(tree, p), open.filter((x) => x !== p)];
      for (const g of groups) {
        for (let i = 0; i <= g.tabs.length; i++) yield [`move ${p} ${g.paneGroup} ${i}`, movePane(tree, p, g.paneGroup, i), open];
        for (const e of EDGES) yield [`split ${p} ${g.paneGroup} ${e}`, splitPane(tree, p, g.paneGroup, e), open];
      }
    } else {
      yield [`open ${p}`, openPane(tree, p), [...open, p]];
      for (const a of open) yield [`open ${p} beside ${a}`, openPane(tree, p, a), [...open, p]];
    }
  }
  for (const [path, s] of splitsOf(tree)) {
    for (let i = 0; i + 1 < s.sizes.length; i++) {
      for (const d of [-0.5, -0.05, 0.05, 0.5]) yield [`resize ${path.join(".")}/${i} ${d}`, resizeSplit(tree, path, i, d), open];
    }
  }
}

test("the pane tree stays well formed and matches the Go tree, exhaustively up to the recorded depth", () => {
  const want = JSON.parse(readFileSync(new URL("../../../layout/testdata/pane_tree_model.json", import.meta.url), "utf8"));
  const start = { kind: "group", paneGroup: "g1", tabs: [...PANES], active: "a" };
  const seen = new Set([canon(start)]);
  const hash = new Bun.CryptoHasher("sha256");
  let frontier = [start];
  let transitions = 0;
  for (let depth = 0; depth < want.depth; depth++) {
    const next = [];
    for (const tree of frontier) {
      const before = canon(tree);
      for (const focused of [undefined, ...panesOf(tree)]) {
        for (const p of panesOf(tree)) {
          const { tree: left, focus } = closePanes(tree, [p], focused);
          const ok = focused !== p ? focus === focused : panesOf(left).length ? panesOf(left).includes(focus) : focus === undefined;
          if (!ok) throw new Error(`focus ${focused} -> ${focus} after close ${p}: ${before}`);
          hash.update(`focus ${focused ?? "-"} ${p} ${focus ?? "-"}\n`);
        }
      }
      for (const [op, after, panes] of steps(tree)) {
        transitions++;
        const key = canon(after);
        hash.update(`${op} ${key}\n`);
        if (canon(tree) !== before) throw new Error(`${op} changed its argument ${before}`);
        if ([...panesOf(after)].sort().join() !== [...panes].sort().join()) throw new Error(`${op} lost a pane: ${before} -> ${key}`);
        if (seen.has(key)) continue;
        wellFormed(after, `${op} on ${before}`);
        seen.add(key);
        next.push(after);
      }
    }
    frontier = next;
  }
  expect({ depth: want.depth, states: seen.size, transitions, sha256: hash.digest("hex") }).toEqual(want);
});

const where = (node) => node?.getAttribute?.("data-pane-tab") ? `tab:${node.getAttribute("data-pane-tab")}`
  : node?.getAttribute?.("data-pane-divider") ? `divider:${node.getAttribute("data-pane-divider")}` : "";

function mountedSplits(tree, focused) {
  createTestDOM();
  const changes = [];
  const splits = createPaneSplits({
    tree, focused,
    panes: PANES.map((pane) => ({ pane, title: pane, render: () => document.createElement("p") })),
    onFocus: (pane) => changes.push(pane),
  });
  document.body.append(splits.element);
  return { splits, changes };
}

test("every keyboard and close sequence keeps the DOM on the tree and the focus on a live control", () => {
  const DEPTH = 5;
  const at = (root, id) => {
    const [kind, name] = id.split(":");
    return root.querySelector(kind === "tab" ? `[data-pane-tab="${name}"]` : `[data-pane-divider="${name}"]`);
  };
  const keys = [];
  for (const key of ["ArrowLeft", "ArrowRight", "Home", "End"]) keys.push({ key });
  for (const key of ["ArrowLeft", "ArrowRight"]) keys.push({ key, shiftKey: true });
  for (const key of ["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"]) keys.push({ key, altKey: true });
  const start = { tree: { kind: "group", paneGroup: "g1", tabs: [...PANES], active: "a" }, focused: "a", dom: "tab:a" };
  // Group numbers only grow, so states that differ in them alone behave alike.
  const id = (s) => {
    const names = new Map(groupsOf(s.tree).map((g, i) => [g.paneGroup, `n${i}`]));
    return canon(s.tree).replace(/\[(g\d+):/g, (_, g) => `[${names.get(g)}:`) + `|${s.focused}|${s.dom}`;
  };
  const seen = new Set([id(start)]);
  let frontier = [start];
  let transitions = 0;
  for (let depth = 0; depth < DEPTH; depth++) {
    const next = [];
    for (const state of frontier) {
      const events = [
        ...(state.dom ? keys.map((k) => [`${JSON.stringify(k)} on ${state.dom}`, (root) => at(root, state.dom).dispatchEvent(new KeyboardEvent("keydown", { ...k }))]) : []),
        ...panesOf(state.tree).flatMap((p) => [
          [`click ${p}`, (root) => { const t = at(root, `tab:${p}`); t.focus(); t.click(); }],
          [`close ${p}`, (root) => root.querySelector(`[data-pane-close="${p}"]`).click()],
        ]),
        ...splitsOf(state.tree).flatMap(([path, s]) => s.sizes.slice(1).map((_, i) => [`divider ${path}/${i}`, (root) => {
          const d = at(root, `divider:${[...path, i].join(".")}`);
          d.focus();
          d.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight" }));
        }])),
      ];
      for (const [name, run] of events) {
        transitions++;
        const { splits, changes } = mountedSplits(state.tree, state.focused);
        const root = splits.element;
        if (state.dom) at(root, state.dom).focus();
        run(root);
        const tree = splits.getTree();
        const fail = (why) => { throw new Error(`${why} after ${name} on ${id(state)} -> ${canon(tree)}`); };
        wellFormed(tree, name);
        const drawn = root.querySelectorAll("[data-pane-group]").map((g) => `${g.getAttribute("data-pane-group")}:${g.querySelectorAll("[data-pane-tab]").map((t) => t.getAttribute("data-pane-tab"))}`);
        if (drawn.join(" ") !== groupsOf(tree).map((g) => `${g.paneGroup}:${g.tabs}`).join(" ")) fail(`stale tabs ${drawn}`);
        for (const [path, s] of splitsOf(tree)) s.sizes.slice(1).forEach((_, i) => {
          if (at(root, `divider:${[...path, i].join(".")}`)?.getAttribute("aria-valuenow") !== String(Math.round(s.sizes[i] * 100))) fail("stale divider");
        });
        let top = document.activeElement;
        while (top?.parentNode) top = top.parentNode;
        if (panesOf(tree).length && top !== document.documentElement) fail(`keyboard focus left the page from ${where(document.activeElement)}`);
        const focused = changes.length ? changes.at(-1) : state.focused;
        if (panesOf(tree).length && !panesOf(tree).includes(focused)) fail(`focused pane ${focused} is closed`);
        const after = { tree, focused: panesOf(tree).length ? focused : undefined, dom: panesOf(tree).length ? where(document.activeElement) : "" };
        if (seen.has(id(after))) continue;
        seen.add(id(after));
        next.push(after);
      }
    }
    frontier = next;
  }
  console.log(`PaneSplits view: ${seen.size} states, ${transitions} transitions, depth ${DEPTH}`);
  expect(seen.size).toBeGreaterThan(200);
});
