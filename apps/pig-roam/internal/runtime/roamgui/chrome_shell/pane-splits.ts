// Port of apps/p4/plugins/layout/{pane-splits.tsx,tree.ts,pane-drag.ts}
// Interactive split pane tree with:
// - Drag + keyboard arrow resizing (clamped 10..90% discrete data-split-pct, zero inline styles)
// - Full tab drag (pointer followDrag with Escape cancel + drop preview) and keyboard reorder/move across split groups
// - DOM-preserving pane node movement on split/join/move/resize (active panes keep their mounted DOM nodes & state)
// - Strict tree validation & tidying + localStorage persistence.

import { PANE_SPLITS_KEY, type Translator, el, makeTranslator, safeStorageGet, safeStorageSet } from "./types.ts";

export type PaneId = string;
export type PaneEdge = "left" | "right" | "top" | "bottom";

export interface PaneSpec {
  pane: PaneId;
  title: string;
  render(): HTMLElement;
  closable?: boolean;
}

export interface PaneGroup {
  kind: "group";
  paneGroup: string;
  tabs: PaneId[];
  active: PaneId | null;
  /** The preview that the next one opened in the group takes the place of, until the person keeps it. */
  pending?: PaneId;
}

export interface PaneSplit {
  kind: "split";
  direction: "row" | "column";
  children: PaneNode[];
  sizes: number[];
}

export type PaneNode = PaneGroup | PaneSplit;

export type DropTarget =
  | { readonly kind: "tabs"; readonly paneGroup: string; readonly index: number }
  | { readonly kind: "body"; readonly paneGroup: string; readonly edge: PaneEdge | "center" };

export const MIN_SHARE = 0.1;
export const MAX_SHARE = 0.9;
export const KEY_STEP = 0.05;
export const DRAG_START = 6;
export const EDGE_SHARE = 0.25;
const FIRST_GROUP = "g1";

export function quantizePct(share: number): string {
  const clamped = Math.min(MAX_SHARE, Math.max(MIN_SHARE, share));
  const rounded = Math.round((clamped * 100) / 5) * 5;
  return String(Math.min(90, Math.max(10, rounded)));
}

export function panesOf(tree: PaneNode): PaneId[] {
  return tree.kind === "group" ? [...tree.tabs] : tree.children.flatMap(panesOf);
}

export function groupsOf(tree: PaneNode): PaneGroup[] {
  return tree.kind === "group" ? [tree] : tree.children.flatMap(groupsOf);
}

export function groupOf(tree: PaneNode, pane: PaneId): PaneGroup | undefined {
  return groupsOf(tree).find((group) => group.tabs.includes(pane));
}

function normalized(sizes: readonly number[]): number[] {
  const total = sizes.reduce((a, b) => a + b, 0);
  // Never rounded: a share rounded to 0 makes the stored tree unreadable.
  return sizes.map((s) => s / total);
}

function freshGroupId(tree: PaneNode): string {
  let max = 0;
  for (const g of groupsOf(tree)) {
    const m = /^g(\d+)$/.exec(g.paneGroup);
    if (m) max = Math.max(max, Number(m[1]));
  }
  return `g${max + 1}`;
}

export function mapGroups(tree: PaneNode, change: (group: PaneGroup) => PaneNode): PaneNode {
  if (tree.kind === "group") return change(tree);
  return { ...tree, children: tree.children.map((child) => mapGroups(child, change)) };
}

function removeTab(tree: PaneNode, pane: PaneId): PaneNode {
  return mapGroups(tree, (group) => {
    const at = group.tabs.indexOf(pane);
    if (at === -1) return group;
    const tabs = group.tabs.filter((tab) => tab !== pane);
    const active = group.active === pane ? (tabs[at] ?? tabs[at - 1] ?? null) : group.active;
    return { ...group, tabs, active, pending: group.pending === pane ? undefined : group.pending };
  });
}

/** `tree` with `pane`, a preview moved into another group, a preview there too unless the group has one. */
function pendingIfNone(tree: PaneNode, pane: PaneId): PaneNode {
  return mapGroups(tree, (group) => (group.tabs.includes(pane) && !group.pending ? { ...group, pending: pane } : group));
}

/** `tree` with `pane` kept: no longer its group's preview. */
export function keepPane(tree: PaneNode, pane: PaneId): PaneNode {
  if (groupOf(tree, pane)?.pending !== pane) return tree;
  return mapGroups(tree, (group) => (group.pending === pane ? { ...group, pending: undefined } : group));
}

/** `tree` with `next` in `pane`'s place, as its tab, active and a preview where `pane` was. */
export function replacePane(tree: PaneNode, pane: PaneId, next: PaneId): PaneNode {
  if (pane === next || !groupOf(tree, pane)) return tree;
  const without = groupOf(tree, next) ? (tidyPaneTree(removeTab(tree, next)) ?? tree) : tree;
  return mapGroups(without, (group) => group.tabs.includes(pane) ? {
    ...group,
    tabs: group.tabs.map((tab) => (tab === pane ? next : tab)),
    active: group.active === pane ? next : group.active,
    pending: group.pending === pane ? next : group.pending,
  } : group);
}

/** `tree` without the panes that `keep` leaves out; null when none is left. */
export function keepPanes(tree: PaneNode, keep: (pane: PaneId) => boolean): PaneNode | null {
  return tidyPaneTree(mapGroups(tree, (group) => {
    const tabs = group.tabs.filter(keep);
    if (tabs.length === group.tabs.length) return group;
    return {
      ...group,
      tabs,
      active: group.active !== null && tabs.includes(group.active) ? group.active : (tabs[0] ?? null),
      pending: group.pending && tabs.includes(group.pending) ? group.pending : undefined,
    };
  }));
}

export function insertTab(tree: PaneNode, groupId: string, pane: PaneId, index: number): PaneNode {
  return mapGroups(tree, (each) => {
    if (each.paneGroup !== groupId) return each;
    const tabs = [...each.tabs];
    tabs.splice(Math.max(0, Math.min(index, tabs.length)), 0, pane);
    return { ...each, tabs, active: pane };
  });
}

export function tidyPaneTree(node: PaneNode): PaneNode | null {
  if (node.kind === "group") {
    return node.tabs.length === 0 ? null : node;
  }
  // A group that goes gives its whole share to its neighbour, so the panes beyond it keep their size.
  const kept: { child: PaneNode; share: number }[] = [];
  let orphaned = 0;
  node.children.forEach((rawChild, i) => {
    const child = tidyPaneTree(rawChild);
    const share = node.sizes[i] ?? 1 / node.children.length;
    if (child) {
      kept.push({ child, share: share + orphaned });
      orphaned = 0;
    } else if (kept.length) kept[kept.length - 1]!.share += share;
    else orphaned += share;
  });
  const children: PaneNode[] = [];
  const sizes: number[] = [];
  for (const { child, share } of kept) {
    if (child.kind === "split" && child.direction === node.direction) {
      child.children.forEach((grand, gi) => {
        children.push(grand);
        sizes.push(share * (child.sizes[gi] ?? 1 / child.children.length));
      });
    } else {
      children.push(child);
      sizes.push(share);
    }
  }
  if (children.length === 0) return null;
  if (children.length === 1) return children[0]!;
  return { kind: "split", direction: node.direction, children, sizes: normalized(sizes) };
}

function splitGroup(tree: PaneNode, targetGroup: string, pane: PaneId, edge: PaneEdge): PaneNode {
  const added: PaneGroup = { kind: "group", paneGroup: freshGroupId(tree), tabs: [pane], active: pane };
  const direction: "row" | "column" = edge === "left" || edge === "right" ? "row" : "column";
  const before = edge === "left" || edge === "top";
  const replaced = mapGroups(tree, (group) => {
    if (group.paneGroup !== targetGroup) return group;
    const pair: PaneNode[] = before ? [added, group] : [group, added];
    return { kind: "split", direction, children: pair, sizes: [0.5, 0.5] };
  });
  return tidyPaneTree(replaced) ?? replaced;
}

// The shares of two neighbours once `by` moved from `shrink` to `grow`, at most the room above `least`.
function shifted(grow: number, shrink: number, by: number, least: number): [number, number] | null {
  const room = shrink - least;
  if (by === 0 || room <= 0) return null;
  return by >= room ? [grow + room, least] : [grow + by, shrink - by];
}

/** What the boundary between two neighbours moves in: `before` from `min` to `max`; `fixed` when it has no room. */
export function splitRange(before: number, after: number): { min: number; max: number; fixed: boolean } {
  const min = Math.min(MIN_SHARE, before, after);
  const max = before + after - min;
  return { min, max, fixed: max <= min };
}

export function resizeSplit(node: PaneNode, path: readonly number[], index: number, delta: number): PaneNode {
  if (node.kind === "group") return node;
  if (path.length === 0) {
    if (index < 0 || index >= node.sizes.length - 1) return node;
    const left = node.sizes[index]!;
    const right = node.sizes[index + 1]!;
    const least = Math.min(MIN_SHARE, left, right);
    const moved = delta >= 0 ? shifted(left, right, delta, least) : shifted(right, left, -delta, least);
    if (!moved) return node;
    const nextSizes = [...node.sizes];
    [nextSizes[index], nextSizes[index + 1]] = delta >= 0 ? moved : [moved[1], moved[0]];
    return { ...node, sizes: nextSizes };
  }
  const [head, ...rest] = path;
  if (head === undefined || head < 0 || head >= node.children.length) return node;
  const nextChildren = node.children.map((child, i) => (i === head ? resizeSplit(child, rest, index, delta) : child));
  return { ...node, children: nextChildren };
}

export function activatePane(node: PaneNode, pane: PaneId): PaneNode {
  return mapGroups(node, (group) => (group.tabs.includes(pane) ? { ...group, active: pane } : group));
}

export function movePane(tree: PaneNode, pane: PaneId, targetGroup: string, index: number): PaneNode {
  const source = groupOf(tree, pane);
  if (!source || groupsOf(tree).every((g) => g.paneGroup !== targetGroup)) return tree;
  if (source.paneGroup === targetGroup) {
    const oldIdx = source.tabs.indexOf(pane);
    const tabs = source.tabs.filter((tab) => tab !== pane);
    const adjusted = index > oldIdx ? index - 1 : index;
    const at = Math.max(0, Math.min(adjusted, tabs.length));
    tabs.splice(at, 0, pane);
    return mapGroups(tree, (each) => (each.paneGroup === targetGroup ? { ...each, tabs, active: pane } : each));
  }
  const without = tidyPaneTree(removeTab(tree, pane));
  if (!without) return { kind: "group", paneGroup: FIRST_GROUP, tabs: [pane], active: pane };
  const moved = insertTab(without, targetGroup, pane, index);
  return source.pending === pane ? pendingIfNone(moved, pane) : moved;
}

export function splitPane(tree: PaneNode, pane: PaneId, targetGroup: string, edge: PaneEdge): PaneNode {
  const source = groupOf(tree, pane);
  if (!source || (source.paneGroup === targetGroup && source.tabs.length === 1)) return tree;
  if (groupsOf(tree).every((g) => g.paneGroup !== targetGroup)) return tree;
  const without = tidyPaneTree(removeTab(tree, pane));
  if (!without) return { kind: "group", paneGroup: FIRST_GROUP, tabs: [pane], active: pane };
  const split = splitGroup(without, targetGroup, pane, edge);
  return source.pending === pane ? pendingIfNone(split, pane) : split;
}

export function openPane(tree: PaneNode, pane: PaneId, anchor?: PaneId): PaneNode {
  if (groupOf(tree, pane)) return activatePane(tree, pane);
  const beside = groupsOf(tree).find((g) => anchor === undefined || !g.tabs.includes(anchor));
  if (beside) return insertTab(tree, beside.paneGroup, pane, beside.tabs.length);
  const target = (anchor !== undefined ? groupOf(tree, anchor) : undefined) ?? groupsOf(tree)[0];
  if (!target) return { kind: "group", paneGroup: FIRST_GROUP, tabs: [pane], active: pane };
  return splitGroup(tree, target.paneGroup, pane, "right");
}

// A tree whose last pane closed is one empty group.
function emptyGroup(): PaneGroup {
  return { kind: "group", paneGroup: FIRST_GROUP, tabs: [], active: null };
}

export function closePane(node: PaneNode, pane: PaneId): PaneNode {
  return tidyPaneTree(removeTab(node, pane)) ?? emptyGroup();
}

/** `tree` without the panes `closed`, and the pane the focus goes to (none when no pane is left). */
export function closePanes(
  tree: PaneNode,
  closed: readonly PaneId[],
  focused: PaneId | undefined,
): { readonly tree: PaneNode; readonly focus: PaneId | undefined } {
  const next = closed.reduce(closePane, tree);
  if (focused === undefined || !closed.includes(focused)) return { tree: next, focus: focused };
  const group = groupOf(tree, focused)?.paneGroup;
  const shown = groupsOf(next).find((each) => each.paneGroup === group)?.active;
  if (shown) return { tree: next, focus: shown };
  const order = panesOf(tree);
  const at = order.indexOf(focused);
  const nearest = [...order.slice(at + 1), ...order.slice(0, Math.max(0, at)).reverse()];
  return { tree: next, focus: nearest.find((pane) => !closed.includes(pane)) };
}

export function applyPaneDrop(tree: PaneNode, pane: PaneId, target: DropTarget): PaneNode {
  if (target.kind === "tabs") return movePane(tree, pane, target.paneGroup, target.index);
  if (target.edge !== "center") return splitPane(tree, pane, target.paneGroup, target.edge);
  if (groupOf(tree, pane)?.paneGroup === target.paneGroup) return tree;
  const targetTabs = groupsOf(tree).find((g) => g.paneGroup === target.paneGroup)?.tabs.length ?? 0;
  return movePane(tree, pane, target.paneGroup, targetTabs);
}

function parsePaneNode(value: unknown): PaneNode | null {
  if (!value || typeof value !== "object") return null;
  const raw = value as Record<string, unknown>;
  if (raw.kind === "group") {
    const { paneGroup, tabs, active, pending } = raw;
    if (typeof paneGroup !== "string" || !Array.isArray(tabs) || !tabs.every((t) => typeof t === "string")) {
      return null;
    }
    const list = tabs as PaneId[];
    const shown = typeof active === "string" && list.includes(active) ? active : (list[0] ?? null);
    const group: PaneGroup = { kind: "group", paneGroup, tabs: [...list], active: shown };
    return typeof pending === "string" && list.includes(pending) ? { ...group, pending } : group;
  }
  if (raw.kind === "split") {
    const { direction, children, sizes } = raw;
    if ((direction !== "row" && direction !== "column") || !Array.isArray(children) || !Array.isArray(sizes)) {
      return null;
    }
    if (children.length !== sizes.length || !sizes.every((s) => typeof s === "number" && s > 0)) {
      return null;
    }
    const parsedChildren: PaneNode[] = [];
    for (const c of children) {
      const pc = parsePaneNode(c);
      if (!pc) return null;
      parsedChildren.push(pc);
    }
    return { kind: "split", direction, children: parsedChildren, sizes: normalized(sizes as number[]) };
  }
  return null;
}

export function parsePaneTree(value: unknown): PaneNode | null {
  const node = parsePaneNode(value);
  if (!node) return null;
  const gIds = groupsOf(node).map((g) => g.paneGroup);
  if (new Set(gIds).size !== gIds.length) return null;
  const pIds = panesOf(node);
  if (new Set(pIds).size !== pIds.length) return null;
  return tidyPaneTree(node) ?? emptyGroup();
}

export function loadStoredPaneTree(storageKey = PANE_SPLITS_KEY): PaneNode | null {
  const raw = safeStorageGet(storageKey);
  if (!raw) return null;
  try {
    return parsePaneTree(JSON.parse(raw));
  } catch {
    return null;
  }
}

function closestMatching(el: Element | null, selector: string): HTMLElement | null {
  let cur: Element | null = el;
  while (cur) {
    if (typeof (cur as HTMLElement).closest === "function") {
      return (cur as HTMLElement).closest(selector);
    }
    const he = cur as HTMLElement;
    const attrMatch = /^\[([a-zA-Z0-9_-]+)(?:="([^"]*)")?\]$/.exec(selector);
    if (attrMatch) {
      const [, attr, val] = attrMatch;
      if (he.hasAttribute?.(attr!) && (val === undefined || he.getAttribute(attr!) === val)) {
        return he;
      }
    }
    cur = he.parentElement ?? (he.parentNode?.nodeType === 1 ? (he.parentNode as Element) : null);
  }
  return null;
}

export function dropTargetAt(root: HTMLElement, x: number, y: number): DropTarget | null {
  if (typeof document === "undefined" || typeof document.elementFromPoint !== "function") return null;
  const hit = document.elementFromPoint(x, y);
  if (!hit) return null;
  const hitRoot = closestMatching(hit, "[data-pane-splits]");
  if (hitRoot !== root) return null;
  const groupEl = closestMatching(hit, "[data-pane-group]");
  if (!groupEl || closestMatching(groupEl, "[data-pane-splits]") !== root) return null;
  const paneGroup = groupEl.getAttribute("data-pane-group");
  if (!paneGroup) return null;

  const bar = closestMatching(hit, "[data-pane-tabs]");
  if (bar && closestMatching(bar, "[data-pane-group]") === groupEl) {
    const tabs = Array.from(bar.querySelectorAll("[data-pane-tab]"));
    const index = tabs.findIndex((tab) => {
      if (typeof tab.getBoundingClientRect !== "function") return false;
      const box = tab.getBoundingClientRect();
      return x < box.left + box.width / 2;
    });
    return { kind: "tabs", paneGroup, index: index === -1 ? tabs.length : index };
  }

  const bodyEl = groupEl.querySelector("[data-pane-body]");
  if (!bodyEl || typeof bodyEl.getBoundingClientRect !== "function") return null;
  const box = bodyEl.getBoundingClientRect();
  if (box.width <= 0 || box.height <= 0) return { kind: "body", paneGroup, edge: "center" };
  const across = (x - box.left) / box.width;
  const down = (y - box.top) / box.height;
  const edges: Array<[PaneEdge, number]> = [
    ["left", across],
    ["right", 1 - across],
    ["top", down],
    ["bottom", 1 - down],
  ];
  edges.sort((a, b) => a[1] - b[1]);
  const [edge, dist] = edges[0]!;
  return { kind: "body", paneGroup, edge: dist < EDGE_SHARE ? edge : "center" };
}

export interface PaneSplitsOptions {
  tree: PaneNode;
  panes: PaneSpec[];
  focused?: PaneId;
  persistKey?: string;
  t?: Translator;
  onChange?: (nextTree: PaneNode) => void;
  onFocus?: (pane: PaneId) => void;
  onClose?: (pane: PaneId) => void;
}

export interface PaneSplitsHandle {
  element: HTMLElement;
  getTree(): PaneNode;
  setTree(tree: PaneNode): void;
  resize(path: readonly number[], index: number, delta: number): void;
  move(pane: PaneId, targetGroup: string, index: number): void;
  split(pane: PaneId, targetGroup: string, edge: PaneEdge): void;
  open(pane: PaneId, anchor?: PaneId): void;
  close(pane: PaneId): void;
  getMountedPaneElement(pane: PaneId): HTMLElement | null;
  /** Ends a drag in progress, whose listeners are on the window. */
  dispose(): void;
}

export function createPaneSplits(opts: PaneSplitsOptions): PaneSplitsHandle {
  const t = opts.t ?? makeTranslator("en");
  const paneMap = new Map(opts.panes.map((p) => [p.pane, p]));
  // DOM-preserving cache: active panes keep their exact rendered DOM element across split/join/move/resize.
  const paneBodies = new Map<PaneId, HTMLElement>();
  let tree: PaneNode = opts.tree;
  let focused: PaneId | undefined = opts.focused;
  let pendingFocusTab: PaneId | null = null;
  let dragTarget: DropTarget | null = null;
  let dragGhost: HTMLElement | null = null;
  let endDrag: (() => void) | null = null;
  let cells = new Map<string, HTMLElement>();
  let dividers = new Map<string, HTMLElement>();

  const root = el("div", {
    className: "pg-cs-splits-root",
    attrs: { "data-pane-splits": "" },
  });

  function paneContentFor(paneId: PaneId): HTMLElement | null {
    const existing = paneBodies.get(paneId);
    if (existing) return existing;
    const spec = paneMap.get(paneId);
    if (!spec) return null;
    const holder = el("div", {
      className: "pg-cs-pane-content",
      attrs: { "data-pane-content": paneId },
    });
    holder.appendChild(spec.render());
    paneBodies.set(paneId, holder);
    return holder;
  }

  function pruneInactiveBodies(nextTree: PaneNode) {
    const activeIds = new Set<PaneId>();
    for (const g of groupsOf(nextTree)) {
      if (g.active) activeIds.add(g.active);
    }
    for (const id of Array.from(paneBodies.keys())) {
      if (!activeIds.has(id)) paneBodies.delete(id);
    }
  }

  function persist() {
    if (opts.persistKey) safeStorageSet(opts.persistKey, JSON.stringify(tree));
  }

  function commitTree(next: PaneNode) {
    tree = next;
    persist();
    opts.onChange?.(tree);
    render();
  }

  // A resize keeps the mounted DOM: replacing the divider would drop its focus and end a touch drag.
  function applySizes(node: PaneNode, path: number[]) {
    if (node.kind === "group") return;
    node.children.forEach((child, index) => {
      const key = [...path, index].join(".");
      setShare(cells.get(key), node.sizes[index]!);
      dividers.get(key)?.setAttribute("aria-valuenow", String(Math.round(node.sizes[index]! * 100)));
      applySizes(child, [...path, index]);
    });
  }

  function setShare(cell: HTMLElement | undefined, share: number) {
    cell?.setAttribute("data-share", share.toFixed(3));
    cell?.setAttribute("data-split-pct", quantizePct(share));
  }

  function resizeTo(next: PaneNode) {
    tree = next;
    opts.onChange?.(tree);
    applySizes(tree, []);
  }

  function closeTab(pane: PaneId) {
    const hadFocus = closestMatching(document.activeElement, "[data-pane-splits]") === root;
    const { tree: next, focus } = closePanes(tree, [pane], focused);
    if (hadFocus) pendingFocusTab = closePanes(tree, [pane], pane).focus ?? null;
    if (focus !== focused) {
      focused = focus;
      if (focus !== undefined) opts.onFocus?.(focus);
    }
    commitTree(next);
    opts.onClose?.(pane);
  }

  function applyDropPreview(target: DropTarget | null) {
    dragTarget = target;
    for (const g of Array.from(root.querySelectorAll("[data-drop-preview]"))) {
      g.removeAttribute("data-drop-preview");
    }
    for (const g of Array.from(root.querySelectorAll("[data-drop-index]"))) {
      g.removeAttribute("data-drop-index");
    }
    if (!target) return;
    const groupEl = root.querySelector(`[data-pane-group="${target.paneGroup}"]`);
    if (!groupEl) return;
    if (target.kind === "tabs") {
      groupEl.setAttribute("data-drop-preview", "tabs");
      groupEl.setAttribute("data-drop-index", String(target.index));
    } else {
      groupEl.setAttribute("data-drop-preview", target.edge);
    }
  }

  function clearDragUI() {
    root.removeAttribute("data-dragging");
    applyDropPreview(null);
    if (dragGhost) {
      dragGhost.remove();
      dragGhost = null;
    }
  }

  function beginTabDrag(paneId: PaneId, pe: PointerEvent) {
    if (pe.button !== undefined && pe.button !== 0) return;
    if (typeof window === "undefined" || typeof window.addEventListener !== "function") return;
    endDrag?.();
    const pointerId = pe.pointerId ?? 0;
    const startX = pe.clientX ?? 0;
    const startY = pe.clientY ?? 0;
    let dragging = false;

    const cleanup = () => {
      endDrag = null;
      window.removeEventListener("pointermove", onMove, true);
      window.removeEventListener("pointerup", onUp, true);
      window.removeEventListener("pointercancel", onCancel, true);
      window.removeEventListener("keydown", onKey, true);
      clearDragUI();
    };

    const onMove = (ev: Event) => {
      const me = ev as PointerEvent;
      if ((me.pointerId ?? 0) !== pointerId) return;
      const x = me.clientX ?? 0;
      const y = me.clientY ?? 0;
      if (!dragging && Math.hypot(x - startX, y - startY) < DRAG_START) return;
      if (!dragging) {
        dragging = true;
        root.setAttribute("data-dragging", "");
        dragGhost = el("div", {
          className: "pg-cs-pane-ghost",
          text: paneMap.get(paneId)?.title ?? paneId,
          attrs: { "data-pane-ghost": paneId, "aria-hidden": "true" },
        });
        root.appendChild(dragGhost);
      }
      applyDropPreview(dropTargetAt(root, x, y));
    };

    const onUp = (ev: Event) => {
      const ue = ev as PointerEvent;
      if ((ue.pointerId ?? 0) !== pointerId) return;
      const finalTarget = dragging ? (dropTargetAt(root, ue.clientX ?? 0, ue.clientY ?? 0) ?? dragTarget) : null;
      cleanup();
      if (finalTarget) {
        const next = applyPaneDrop(tree, paneId, finalTarget);
        if (next !== tree) commitTree(next);
      }
    };

    const onCancel = (ev: Event) => {
      const ce = ev as PointerEvent;
      if ((ce.pointerId ?? 0) !== pointerId) return;
      cleanup();
    };

    const onKey = (ev: Event) => {
      const ke = ev as KeyboardEvent;
      if (ke.key === "Escape") {
        ke.preventDefault?.();
        cleanup();
      }
    };

    window.addEventListener("pointermove", onMove, true);
    window.addEventListener("pointerup", onUp, true);
    window.addEventListener("pointercancel", onCancel, true);
    window.addEventListener("keydown", onKey, true);
    endDrag = cleanup;
  }

  function handleTabKeyDown(group: PaneGroup, paneId: PaneId, ke: KeyboardEvent) {
    const idx = group.tabs.indexOf(paneId);
    const groups = groupsOf(tree);
    const gIdx = groups.findIndex((g) => g.paneGroup === group.paneGroup);

    // Alt+Arrow splits the tab out onto that edge when the group has multiple tabs.
    if (ke.altKey && (ke.key === "ArrowLeft" || ke.key === "ArrowRight" || ke.key === "ArrowUp" || ke.key === "ArrowDown")) {
      ke.preventDefault();
      const edge: PaneEdge =
        ke.key === "ArrowLeft" ? "left" : ke.key === "ArrowRight" ? "right" : ke.key === "ArrowUp" ? "top" : "bottom";
      const next = splitPane(tree, paneId, group.paneGroup, edge);
      if (next !== tree) {
        pendingFocusTab = paneId;
        commitTree(next);
      }
      return;
    }

    // Shift+ArrowLeft / Shift+ArrowRight reorders within the group and moves across adjacent split groups at edges.
    if (ke.shiftKey && (ke.key === "ArrowLeft" || ke.key === "ArrowRight")) {
      ke.preventDefault();
      if (ke.key === "ArrowLeft") {
        if (idx > 0) {
          pendingFocusTab = paneId;
          commitTree(movePane(tree, paneId, group.paneGroup, idx - 1));
        } else if (gIdx > 0) {
          const prevGroup = groups[gIdx - 1]!;
          pendingFocusTab = paneId;
          commitTree(movePane(tree, paneId, prevGroup.paneGroup, prevGroup.tabs.length));
        }
      } else {
        if (idx < group.tabs.length - 1) {
          pendingFocusTab = paneId;
          commitTree(movePane(tree, paneId, group.paneGroup, idx + 2));
        } else if (gIdx >= 0 && gIdx < groups.length - 1) {
          const nextGroup = groups[gIdx + 1]!;
          pendingFocusTab = paneId;
          commitTree(movePane(tree, paneId, nextGroup.paneGroup, 0));
        }
      }
      return;
    }

    // Plain Arrow / Home / End navigate focus & activation within the tablist.
    if (ke.key === "ArrowLeft" && idx > 0) {
      ke.preventDefault();
      const target = group.tabs[idx - 1]!;
      focused = target;
      pendingFocusTab = target;
      opts.onFocus?.(target);
      commitTree(activatePane(tree, target));
    } else if (ke.key === "ArrowRight" && idx < group.tabs.length - 1) {
      ke.preventDefault();
      const target = group.tabs[idx + 1]!;
      focused = target;
      pendingFocusTab = target;
      opts.onFocus?.(target);
      commitTree(activatePane(tree, target));
    } else if (ke.key === "Home" && group.tabs.length > 0) {
      ke.preventDefault();
      const target = group.tabs[0]!;
      focused = target;
      pendingFocusTab = target;
      opts.onFocus?.(target);
      commitTree(activatePane(tree, target));
    } else if (ke.key === "End" && group.tabs.length > 0) {
      ke.preventDefault();
      const target = group.tabs[group.tabs.length - 1]!;
      focused = target;
      pendingFocusTab = target;
      opts.onFocus?.(target);
      commitTree(activatePane(tree, target));
    }
  }

  function buildDivider(split: PaneSplit, path: number[], index: number): HTMLElement {
    const row = split.direction === "row";
    const pct = Math.round((split.sizes[index] ?? 0.5) * 100);
    const divider = el("div", {
      className: "pg-cs-divider",
      attrs: {
        role: "separator",
        tabindex: 0,
        "aria-label": t("resize"),
        "aria-orientation": row ? "vertical" : "horizontal",
        "aria-valuemin": 10,
        "aria-valuemax": 90,
        "aria-valuenow": pct,
        "data-direction": split.direction,
        "data-pane-divider": [...path, index].join("."),
      },
    });

    divider.addEventListener("keydown", (ev) => {
      const ke = ev as KeyboardEvent;
      let step = 0;
      if (ke.key === "ArrowLeft" || ke.key === "ArrowUp") step = -1;
      else if (ke.key === "ArrowRight" || ke.key === "ArrowDown") step = 1;
      if (step === 0) return;
      ke.preventDefault();
      resizeTo(resizeSplit(tree, path, index, step * KEY_STEP));
      persist();
    });

    divider.addEventListener("pointerdown", (ev) => {
      const pe = ev as PointerEvent;
      if (pe.button !== undefined && pe.button !== 0) return;
      const parent = divider.parentElement;
      if (!parent || typeof parent.getBoundingClientRect !== "function") return;
      const rect = parent.getBoundingClientRect();
      const size = row ? rect.width : rect.height;
      if (size <= 0) return;
      if (typeof window === "undefined") return;
      endDrag?.();
      const pointerId = pe.pointerId ?? 0;
      const startPos = row ? pe.clientX : pe.clientY;
      const baseTree = tree;

      const onMove = (moveEv: Event) => {
        const me = moveEv as PointerEvent;
        if ((me.pointerId ?? 0) !== pointerId) return;
        const delta = ((row ? me.clientX : me.clientY) - startPos) / size;
        resizeTo(resizeSplit(baseTree, path, index, delta));
      };
      const cleanup = () => {
        endDrag = null;
        window.removeEventListener("pointermove", onMove);
        window.removeEventListener("pointerup", onEnd);
        window.removeEventListener("pointercancel", onEnd);
        if (tree !== baseTree) persist();
      };
      const onEnd = (endEv: Event) => {
        if (((endEv as PointerEvent).pointerId ?? 0) === pointerId) cleanup();
      };
      window.addEventListener("pointermove", onMove);
      window.addEventListener("pointerup", onEnd);
      window.addEventListener("pointercancel", onEnd);
      endDrag = cleanup;
    });

    return divider;
  }

  function buildGroup(group: PaneGroup): HTMLElement {
    const section = el("section", {
      className: "pg-cs-group",
      attrs: {
        "data-pane-group": group.paneGroup,
        "data-focused": focused && group.tabs.includes(focused) ? "" : undefined,
      },
    });
    const tabBar = el("div", {
      className: "pg-cs-tabs",
      attrs: { role: "tablist", "aria-label": t("tabs"), "data-pane-tabs": "" },
    });
    for (const id of group.tabs) {
      const spec = paneMap.get(id);
      const isSelected = group.active === id;
      const tab = el("button", {
        className: "pg-cs-tab",
        attrs: {
          type: "button",
          role: "tab",
          "aria-selected": isSelected ? "true" : "false",
          tabindex: isSelected ? 0 : -1,
          "data-pane-tab": id,
        },
      });
      tab.appendChild(el("span", { text: spec?.title ?? id }));
      tab.addEventListener("click", () => {
        focused = id;
        pendingFocusTab = id;
        opts.onFocus?.(id);
        commitTree(activatePane(tree, id));
      });
      tab.addEventListener("keydown", (ev) => handleTabKeyDown(group, id, ev as KeyboardEvent));
      tab.addEventListener("pointerdown", (ev) => beginTabDrag(id, ev as PointerEvent));
      if (spec?.closable !== false && group.tabs.length > 0) {
        const closeBtn = el("span", {
          className: "pg-cs-tab-close",
          text: "×",
          attrs: { role: "button", "aria-label": `${t("closeTab")}: ${spec?.title ?? id}`, "data-pane-close": id },
        });
        closeBtn.addEventListener("pointerdown", (ev) => ev.stopPropagation());
        closeBtn.addEventListener("click", (ev) => {
          ev.stopPropagation();
          closeTab(id);
        });
        tab.appendChild(closeBtn);
      }
      tabBar.appendChild(tab);
    }

    const body = el("div", {
      className: "pg-cs-pane-body",
      attrs: { "data-pane-body": "", "data-pane": group.active ?? undefined },
    });
    if (group.active) {
      const cached = paneContentFor(group.active);
      if (cached) body.appendChild(cached);
    }

    section.appendChild(tabBar);
    section.appendChild(body);
    return section;
  }

  function buildNode(node: PaneNode, path: number[]): HTMLElement {
    if (node.kind === "group") return buildGroup(node);
    const wrap = el("div", {
      className: "pg-cs-split",
      attrs: { "data-direction": node.direction },
    });
    node.children.forEach((child, index) => {
      if (index > 0) {
        const divider = buildDivider(node, path, index - 1);
        dividers.set([...path, index - 1].join("."), divider);
        wrap.appendChild(divider);
      }
      const cell = el("div", { className: "pg-cs-cell" });
      setShare(cell, node.sizes[index] ?? 0.5);
      cells.set([...path, index].join("."), cell);
      cell.appendChild(buildNode(child, [...path, index]));
      wrap.appendChild(cell);
    });
    return wrap;
  }

  function render() {
    pruneInactiveBodies(tree);
    cells = new Map();
    dividers = new Map();
    root.replaceChildren(buildNode(tree, []));
    if (pendingFocusTab) {
      const targetTab = root.querySelector(`[data-pane-tab="${pendingFocusTab}"]`) as HTMLElement | null;
      pendingFocusTab = null;
      targetTab?.focus?.();
    }
  }

  render();

  return {
    element: root,
    getTree: () => tree,
    setTree(next: PaneNode) {
      tree = next;
      render();
    },
    resize(path: readonly number[], index: number, delta: number) {
      resizeTo(resizeSplit(tree, path, index, delta));
      persist();
    },
    move(pane: PaneId, targetGroup: string, index: number) {
      const next = movePane(tree, pane, targetGroup, index);
      if (next !== tree) commitTree(next);
    },
    split(pane: PaneId, targetGroup: string, edge: PaneEdge) {
      const next = splitPane(tree, pane, targetGroup, edge);
      if (next !== tree) commitTree(next);
    },
    open(pane: PaneId, anchor?: PaneId) {
      const next = openPane(tree, pane, anchor);
      if (next !== tree) commitTree(next);
    },
    close(pane: PaneId) {
      closeTab(pane);
    },
    getMountedPaneElement(pane: PaneId) {
      return paneBodies.get(pane) ?? null;
    },
    dispose() {
      endDrag?.();
    },
  };
}
