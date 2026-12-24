// SPDX-License-Identifier: MIT
import { beforeEach, expect, test } from "bun:test";
import { CHAT, FILE, FRESH_AREA, closeViews, loadArea, moved, openView, parseArea, placed, storeArea } from "./area-grid.ts";
import { groupOf, groupsOf, movePane, splitPane } from "./pane-splits.ts";

const FILES = "files-prompt-main";
const TERMINALS = "pi.terminals.pane";
const CHANGES = "gui-vcs-changes";
const a = `${FILE}a.txt`;
const b = `${FILE}b.txt`;
const columns = (area) => placed(area.tree).groups.map(({ group, box }) => [group.tabs.join(), Math.round(box.w * 100), Math.round(box.h * 100)]);
const open = (...panes) => panes.reduce((area, pane) => openView(area, pane), FRESH_AREA);

beforeEach(() => {
  const kept = new Map();
  globalThis.localStorage = { getItem: (k) => kept.get(k) ?? null, setItem: (k, v) => kept.set(k, v), removeItem: (k) => kept.delete(k) };
});

test("a view opens beside the chat, a file between them, and closing the file gives its room back", () => {
  let area = open(FILES);
  expect(columns(area)).toEqual([[CHAT, 60, 100], [FILES, 40, 100]]);
  area = openView(area, a);
  expect(columns(area)).toEqual([[CHAT, 30, 100], [a, 30, 100], [FILES, 40, 100]]);
  area = closeViews(area, [a], a).area;
  expect(columns(area)).toEqual([[CHAT, 60, 100], [FILES, 40, 100]]);
});

test("the next preview takes the last one's place, and a kept file stays", () => {
  let area = openView(open(FILES), a, { pending: true });
  expect(groupOf(area.tree, a).pending).toBe(a);
  area = openView(area, b, { pending: true });
  expect(groupOf(area.tree, b).tabs).toEqual([b]);
  expect(area.recent).toEqual([b, FILES]);
  expect(groupOf(openView(area, b).tree, b).pending).toBe(b);
  area = openView(openView(area, b, { pending: false }), a, { pending: true });
  expect(groupOf(area.tree, b).tabs).toEqual([b, a]);
});

test("terminals open under the chat, and the next view joins the one beside it", () => {
  const area = open(FILES, TERMINALS, CHANGES);
  expect(columns(area)).toEqual([[CHAT, 60, 65], [TERMINALS, 60, 35], [`${FILES},${CHANGES}`, 40, 100]]);
});

test("what a column's + adds is a tab of that column, and from the chat's a column of its own", () => {
  let area = openView(open(FILES), a);
  area = openView(area, CHANGES, { group: groupOf(area.tree, a).paneGroup });
  expect(columns(area)).toEqual([[CHAT, 30, 100], [`${a},${CHANGES}`, 30, 100], [FILES, 40, 100]]);
  area = closeViews(area, [CHANGES], CHANGES).area;
  area = openView(area, CHANGES, { group: groupOf(area.tree, CHAT).paneGroup });
  expect(groupOf(area.tree, CHANGES).tabs).toEqual([a, CHANGES]);
  const fresh = openView(FRESH_AREA, CHANGES, { group: "g1" });
  expect(columns(fresh)).toEqual([[CHAT, 60, 100], [CHANGES, 40, 100]]);
});

test("the focus goes back to what had it last, and the chat never closes", () => {
  const area = openView(open(FILES, CHANGES, TERMINALS), CHANGES);
  expect(closeViews(area, [CHANGES], CHANGES).focus).toBe(FILES);
  expect(closeViews(area, [CHANGES, FILES], CHANGES).focus).toBe(TERMINALS);
  const all = closeViews(area, [CHAT, CHANGES, FILES, TERMINALS], CHANGES);
  expect([all.focus, groupsOf(all.area.tree).map((g) => g.tabs), all.area.lastThing]).toEqual([CHAT, [[CHAT]], null]);
});

test("the column a view was moved into takes the next one", () => {
  let area = openView(open(FILES), a);
  area = moved(area, movePane(area.tree, FILES, groupOf(area.tree, a).paneGroup, 1), FILES);
  expect(columns(area)).toEqual([[CHAT, 30, 100], [`${a},${FILES}`, 70, 100]]);
  expect(groupOf(openView(area, CHANGES).tree, CHANGES).tabs).toEqual([a, FILES, CHANGES]);
  expect(moved(area, splitPane(area.tree, CHAT, "nowhere", "left"), CHAT).lastThing).toBe(area.lastThing);
});

test("each chat's area is kept, and a stored one that is none, or names what is gone, is mended", () => {
  const known = (pane) => pane === FILES || pane.startsWith(FILE);
  storeArea("one", openView(open(FILES), a, { pending: true }));
  storeArea("two", open(CHANGES));
  expect(columns(loadArea("one", known))).toEqual([[CHAT, 30, 100], [a, 30, 100], [FILES, 40, 100]]);
  expect(groupOf(loadArea("one", known).tree, a).pending).toBe(a);
  expect(columns(loadArea("two", known))).toEqual([[CHAT, 100, 100]]);
  expect(loadArea("three", known)).toBeUndefined();
  for (const bad of [null, 3, {}, { tree: { kind: "group", paneGroup: "g1", tabs: [FILES], active: FILES } }]) expect(parseArea(bad, known)).toBeUndefined();
  localStorage.setItem("pig-roam.areas", "{nonsense");
  expect(loadArea("one", known)).toBeUndefined();
});
