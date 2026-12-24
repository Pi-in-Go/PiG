// SPDX-License-Identifier: MIT
// Ports apps/p4/plugins/coding/area-grid.ts: a chat's area as the frame keeps it. The pane tree holds the chat, which
// is never closed, and the views opened from it. This says where a view opens, what a close leaves and where the
// focus goes then. Plain data and pure functions; an area is stored per chat and read back by `parseArea`.

import {
  activatePane, closePanes, groupOf, groupsOf, insertTab, keepPane, keepPanes, mapGroups, openPane, panesOf, parsePaneTree,
  replacePane, splitPane, type PaneGroup, type PaneId, type PaneNode,
} from "./pane-splits.ts";
import { safeStorageGet, safeStorageSet } from "./types.ts";

export interface AreaGrid {
  readonly tree: PaneNode;
  /** The group that last took a view placed beside the chat. */
  readonly lastThing: string | null;
  /** The panes in the order they last had the focus, the last one first. */
  readonly recent: readonly PaneId[];
}

/** Where a view opens the first time: beside the chat, under it, or in the group of its own kind. */
export type Placement = "beside" | "below" | "grouped";

/** The chat's pane. */
export const CHAT: PaneId = "gui-transcript-session";
/** A file's pane is this and its path: a tab per file. */
export const FILE = "file:";
export const TRANSCRIPT_SHARE = 0.6;
export const TRANSCRIPT_ABOVE_SHARE = 0.65;

export const FRESH_AREA: AreaGrid = {
  tree: { kind: "group", paneGroup: "g1", tabs: [CHAT], active: CHAT }, lastThing: null, recent: [],
};

export function placementOf(pane: PaneId): Placement {
  if (pane.startsWith(FILE)) return "grouped";
  return pane === "pi.terminals.pane" ? "below" : "beside";
}

/**
 * `area` with `pane` open and focused. An open one stays where it is. One picked from the "+" of `group` is a tab there,
 * except from the chat's group, which the chat keeps to itself. `pending` opens a preview, in the place of the group's
 * last one, and `false` keeps one that is open.
 */
export function openView(area: AreaGrid, pane: PaneId, { pending, group }: { pending?: boolean; group?: string } = {}): AreaGrid {
  const focused = (tree: PaneNode, lastThing = area.lastThing): AreaGrid => {
    const open = panesOf(tree);
    return { tree, lastThing, recent: [pane, ...area.recent.filter((each) => each !== pane && open.includes(each))] };
  };
  if (groupOf(area.tree, pane)) {
    const shown = activatePane(area.tree, pane);
    return focused(pending === false ? keepPane(shown, pane) : shown);
  }
  const placement = placementOf(pane);
  const groups = groupsOf(area.tree);
  const picked = groups.find((each) => each.paneGroup === group);
  const chat = groupOf(area.tree, CHAT)!;
  let into: PaneGroup | undefined;
  let from = chat.paneGroup;
  if (picked && !picked.tabs.includes(CHAT)) into = picked;
  else if (picked) {
    from = picked.paneGroup;
    if (placement === "beside") into = rightOf(area.tree, from);
    else if (placement === "grouped") into = picked;
  } else if (placement === "grouped") into = groups.find((each) => each.tabs.some((tab) => tab.startsWith(FILE)));
  else if (placement === "beside") {
    into = groups.find((each) => each.paneGroup === area.lastThing) ?? groups.find((each) => !each.tabs.includes(CHAT));
  }
  let tree: PaneNode;
  if (into) {
    tree = pending && into.pending ? replacePane(area.tree, into.pending, pane) : insertTab(area.tree, into.paneGroup, pane, into.tabs.length);
  } else tree = placement === "below" ? belowGroup(area.tree, pane, from) : besideGroup(area.tree, pane, from);
  if (pending) tree = mapGroups(tree, (each) => (each.tabs.includes(pane) ? { ...each, pending: pane } : each));
  return focused(tree, placement === "beside" ? groupOf(tree, pane)!.paneGroup : area.lastThing);
}

/** The group directly right of `group`. */
function rightOf(tree: PaneNode, group: string): PaneGroup | undefined {
  if (tree.kind === "group") return undefined;
  const at = tree.children.findIndex((child) => groupsOf(child).some((each) => each.paneGroup === group));
  if (at < 0) return undefined;
  const inner = rightOf(tree.children[at]!, group);
  if (inner || tree.direction !== "row") return inner;
  const next = tree.children[at + 1];
  return next && groupsOf(next)[0];
}

/** `pane` in a new group right beside `from`, halving its share; the first one leaves the chat `TRANSCRIPT_SHARE`. */
function besideGroup(tree: PaneNode, pane: PaneId, from: string): PaneNode {
  const split = splitOff(tree, pane, from, "right");
  return tree.kind === "group" && split.kind === "split" ? { ...split, sizes: [TRANSCRIPT_SHARE, 1 - TRANSCRIPT_SHARE] } : split;
}

/** `pane` in a new group under `from`, which keeps `TRANSCRIPT_ABOVE_SHARE` of what the two hold. */
function belowGroup(tree: PaneNode, pane: PaneId, from: string): PaneNode {
  const split = splitOff(tree, pane, from, "bottom");
  return withShare(split, from, groupOf(split, pane)!.paneGroup, TRANSCRIPT_ABOVE_SHARE);
}

/** Only an open pane can be split off: it joins `from` first, whose shown tab is put back. */
function splitOff(tree: PaneNode, pane: PaneId, from: string, edge: "right" | "bottom"): PaneNode {
  const shown = groupsOf(tree).find((each) => each.paneGroup === from)!.active;
  const split = splitPane(insertTab(tree, from, pane, Number.MAX_SAFE_INTEGER), pane, from, edge);
  return shown === null ? split : activatePane(split, shown);
}

function withShare(tree: PaneNode, first: string, second: string, share: number): PaneNode {
  if (tree.kind === "group") return tree;
  const at = tree.children.findIndex((child) => child.kind === "group" && child.paneGroup === first);
  const next = tree.children[at + 1];
  if (at >= 0 && next?.kind === "group" && next.paneGroup === second) {
    const sizes = [...tree.sizes];
    const both = sizes[at]! + sizes[at + 1]!;
    sizes[at] = both * share;
    sizes[at + 1] = both * (1 - share);
    return { ...tree, sizes };
  }
  return { ...tree, children: tree.children.map((child) => withShare(child, first, second, share)) };
}

/** `area` with `tree`, which `pane` was moved in: the group it is in now takes the next view. */
export function moved(area: AreaGrid, tree: PaneNode, pane: PaneId): AreaGrid {
  const into = groupOf(tree, pane)?.paneGroup;
  const groups = groupsOf(tree);
  const last = pane !== CHAT && into && into !== groupOf(area.tree, pane)?.paneGroup ? into : area.lastThing;
  return { ...area, tree, lastThing: groups.some((each) => each.paneGroup === last) ? last : null };
}

/** `area` without `closed`, and the pane the focus goes to: the last one focused in the same group, else anywhere. */
export function closeViews(area: AreaGrid, closed: readonly PaneId[], focused: PaneId): { area: AreaGrid; focus: PaneId } {
  const gone = closed.filter((pane) => pane !== CHAT);
  const next = closePanes(area.tree, gone, focused);
  const recent = area.recent.filter((pane) => !gone.includes(pane));
  let tree = next.tree;
  for (const group of groupsOf(area.tree)) {
    if (group.active === null || !gone.includes(group.active)) continue;
    const last = recent.find((pane) => group.tabs.includes(pane));
    if (last) tree = activatePane(tree, last);
  }
  const home = groupOf(area.tree, focused)?.paneGroup;
  const inGroup = groupsOf(tree).find((each) => each.paneGroup === home)?.active;
  return {
    area: { tree, recent, lastThing: groupsOf(tree).some((each) => each.paneGroup === area.lastThing) ? area.lastThing : null },
    focus: gone.includes(focused) ? (inGroup ?? recent[0] ?? next.focus ?? CHAT) : focused,
  };
}

/** A stored area read back, of the panes that `known` holds; undefined when it is none. */
export function parseArea(value: unknown, known: (pane: PaneId) => boolean): AreaGrid | undefined {
  if (typeof value !== "object" || value === null) return undefined;
  const { tree: stored, lastThing, recent } = value as Record<string, unknown>;
  const parsed = parsePaneTree(stored);
  const tree = parsed && keepPanes(parsed, (pane) => pane === CHAT || known(pane));
  if (!tree || !groupOf(tree, CHAT)) return undefined;
  const panes = panesOf(tree);
  return {
    tree,
    lastThing: typeof lastThing === "string" && groupsOf(tree).some((each) => each.paneGroup === lastThing) ? lastThing : null,
    recent: Array.isArray(recent) ? [...new Set(recent.filter((pane): pane is PaneId => panes.includes(pane)))] : [],
  };
}

const AREAS = "pig-roam.areas";
/** How many chats' areas are kept, the last used first. */
const AREAS_KEPT = 100;

function storedAreas(): [string, unknown][] {
  try {
    const value: unknown = JSON.parse(safeStorageGet(AREAS) ?? "[]");
    return Array.isArray(value) ? value.filter((each) => Array.isArray(each) && typeof each[0] === "string") : [];
  } catch {
    return [];
  }
}

export function loadArea(chat: string, known: (pane: PaneId) => boolean): AreaGrid | undefined {
  return parseArea(storedAreas().find(([id]) => id === chat)?.[1], known);
}

export function storeArea(chat: string, area: AreaGrid): void {
  const others = storedAreas().filter(([id]) => id !== chat);
  safeStorageSet(AREAS, JSON.stringify([[chat, area], ...others].slice(0, AREAS_KEPT)));
}

/** A box in shares of the area. */
export interface Box { readonly x: number; readonly y: number; readonly w: number; readonly h: number }
/** The boundary after child `index` of the split at `path`: `box` is the split's. */
export interface Boundary {
  readonly path: readonly number[];
  readonly index: number;
  readonly direction: "row" | "column";
  readonly box: Box;
  /** Where it is, in shares of the split. */
  readonly at: number;
  readonly before: number;
  readonly after: number;
}

/** Where every group and boundary of `tree` lies. */
export function placed(tree: PaneNode): { groups: { group: PaneGroup; box: Box }[]; boundaries: Boundary[] } {
  const groups: { group: PaneGroup; box: Box }[] = [];
  const boundaries: Boundary[] = [];
  const walk = (node: PaneNode, box: Box, path: readonly number[]) => {
    if (node.kind === "group") return void groups.push({ group: node, box });
    const row = node.direction === "row";
    let at = 0;
    node.children.forEach((child, index) => {
      const share = node.sizes[index]!;
      walk(child, row ? { ...box, x: box.x + at * box.w, w: box.w * share } : { ...box, y: box.y + at * box.h, h: box.h * share }, [...path, index]);
      at += share;
      const after = node.sizes[index + 1];
      if (after !== undefined) boundaries.push({ path, index, direction: node.direction, box, at, before: share, after });
    });
  };
  walk(tree, { x: 0, y: 0, w: 1, h: 1 }, []);
  return { groups, boundaries };
}
