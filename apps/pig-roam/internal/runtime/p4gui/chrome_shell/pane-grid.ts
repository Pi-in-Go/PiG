// SPDX-License-Identifier: MIT
// Ports apps/p4/plugins/layout/{pane-splits,tab-bar,tab-menu}.tsx and pane-drag.ts for the frame: a band of tabs per
// column with its "+" and "…", the dividers between the columns, and a tab dragged to another place. On a phone one
// band holds every tab. The panes themselves are the frame's: they are only told where they lie, so nothing in them is
// mounted anew when the columns change. Places are rules of a sheet of the page's own, as its policy allows no inline style.

import { placed, type AreaGrid, type Boundary, type Box } from "./area-grid.ts";
import { button, icon, type Glyph } from "./controls.ts";
import {
  DRAG_START, EDGE_SHARE, KEY_STEP, applyPaneDrop, panesOf, resizeSplit, splitRange,
  type DropTarget, type PaneEdge, type PaneGroup, type PaneId, type PaneNode,
} from "./pane-splits.ts";
import { el } from "./types.ts";

export interface PaneTab {
  readonly label: string;
  /** The whole path of a file, whose label is its name. */
  readonly hint?: string;
  readonly action: string;
  readonly glyph?: Glyph;
  readonly closable: boolean;
}

export interface GridHost {
  readonly frame: HTMLElement;
  readonly header: HTMLElement;
  readonly stage: HTMLElement;
  area(): AreaGrid;
  focused(): PaneId;
  tab(pane: PaneId): PaneTab;
  show(pane: PaneId): void;
  keep(pane: PaneId): void;
  close(panes: readonly PaneId[]): void;
  /** The person moved a divider, or `pane` to another place. */
  arrange(tree: PaneNode, pane?: PaneId): void;
  /** The "+" of `group` was pressed; its menu goes into `place`. */
  add(trigger: HTMLElement, place: HTMLElement, group?: string): void;
  /** Whether the "+" has anything to add for this person. */
  canAdd(): boolean;
  menu(label: string, items: HTMLElement[], place: HTMLElement, trigger: HTMLElement): void;
  sheet(title: string, rows: HTMLElement[]): void;
}

export interface PaneGrid {
  readonly nav: HTMLElement;
  paint(narrow: boolean): void;
  tabButton(pane: PaneId): HTMLElement | undefined;
  addButton(pane: PaneId): HTMLElement | undefined;
  /** Takes the tabs and the dividers off a page that shows no columns; `paint` brings the dividers back. */
  leave(): void;
  dispose(): void;
}

interface Band {
  readonly root: HTMLElement;
  readonly list: HTMLElement;
  readonly add: HTMLElement;
  readonly dots: HTMLElement;
  group: string;
  tabs: readonly PaneId[];
  shown: PaneId;
}

/** The least width the tabs of a column need in the title row, as upstream's: else every column's tabs go below it. */
const BAND_MIN = 200;

/** What closes from the tab `pane`: itself, the others, those to its right, or all. A permanent tab never does. */
export function closeItems(pane: PaneId, tabs: readonly PaneId[], closable: (pane: PaneId) => boolean): { label: string; closes: PaneId[] }[] {
  const own = { label: "Close", closes: closable(pane) ? [pane] : [] };
  if (tabs.length === 1) return [own];
  return [
    own,
    { label: "Close others", closes: tabs.filter((other) => other !== pane && closable(other)) },
    { label: "Close to the right", closes: tabs.slice(tabs.indexOf(pane) + 1).filter(closable) },
    { label: "Close all", closes: tabs.filter(closable) },
  ];
}

/** The close actions of a "…", where those that would do nothing, or the same, are left out. */
export function shownItems(pane: PaneId, tabs: readonly PaneId[], closable: (pane: PaneId) => boolean): { label: string; closes: PaneId[] }[] {
  const targets = tabs.filter(closable);
  if (!targets.length) return [];
  if (!closable(pane)) return [{ label: "Close all", closes: targets }];
  if (targets.length === 1) return [{ label: "Close", closes: targets }];
  return closeItems(pane, tabs, closable).filter((item) => item.closes.length);
}

/** Where a point falls on a column's body: near an edge it splits the column there, else the pane joins its tabs. */
export function edgeAt(box: { left: number; top: number; width: number; height: number }, x: number, y: number): PaneEdge | "center" {
  const across = (x - box.left) / box.width;
  const down = (y - box.top) / box.height;
  const edges: [PaneEdge, number][] = [["left", across], ["right", 1 - across], ["top", down], ["bottom", 1 - down]];
  const [edge, distance] = edges.sort((a, b) => a[1] - b[1])[0]!;
  return distance < EDGE_SHARE ? edge : "center";
}

const inside = (box: DOMRect, x: number, y: number) => x >= box.left && x < box.right && y >= box.top && y < box.bottom;
const flag = (node: HTMLElement, name: string, on: boolean) => (on ? node.setAttribute(name, "") : node.removeAttribute(name));
const percent = (share: number) => String(Math.round(share * 100));

export function mountGrid(host: GridHost): PaneGrid {
  const nav = el("nav", { className: "roam-tabs", attrs: { "aria-label": "Workspace panes" } });
  const bands = new Map<string, Band>();
  const tabs = new Map<PaneId, { root: HTMLElement; button: HTMLButtonElement; title: string }>();
  const dividers: HTMLElement[] = [];
  let boundaries: Boundary[] = [];
  let narrow = true;
  let up = true;
  // A divider being dragged shows its size before the area takes it.
  let sizing: PaneNode | undefined;
  let endDrag: (() => void) | undefined;
  const sheet = typeof CSSStyleSheet === "undefined" ? undefined : new CSSStyleSheet();
  if (sheet) document.adoptedStyleSheets = [...document.adoptedStyleSheets, sheet];
  let point: { x: number; y: number } | undefined;
  let clearEnd = 0;

  const closable = (pane: PaneId) => host.tab(pane).closable;
  const tree = () => sizing ?? host.area().tree;

  function writePlaces() {
    const { groups, boundaries: lines } = placed(tree());
    boundaries = lines;
    const rule = (cell: string, box: Box, band = 0) =>
      `.roam-frame [data-cell="${cell}"]{--x:${box.x};--y:${box.y};--w:${box.w};--h:${box.h};--band:${band}}`;
    sheet?.replaceSync([
      `.roam-frame{--clear-end:${clearEnd}px}`,
      ...(point ? [`.roam-ghost{--at-x:${point.x}px;--at-y:${point.y}px}`] : []),
      ...groups.map(({ box }, i) => rule(String(i), box, up && box.y === 0 ? 0 : 1)),
      ...lines.map(({ direction, box, at }, i) => rule(`b${i}`, direction === "row"
        ? { ...box, x: box.x + at * box.w, w: 0 } : { ...box, y: box.y + at * box.h, h: 0 })),
    ].join("\n"));
    lines.forEach((line, i) => {
      const node = dividers[i];
      if (!node) return;
      const range = splitRange(line.before, line.after);
      node.setAttribute("aria-valuemin", percent(range.min));
      node.setAttribute("aria-valuemax", percent(range.max));
      node.setAttribute("aria-valuenow", percent(line.before));
      if (range.fixed) node.setAttribute("aria-disabled", "true");
      else node.removeAttribute("aria-disabled");
    });
  }

  /** Whether each top column's tabs have room in the title row, beside what stands at its ends. */
  function fits(): boolean {
    if (typeof nav.getBoundingClientRect !== "function" || !nav.isConnected) return true;
    const room = nav.getBoundingClientRect();
    if (!room.width) return up;
    const ends = [...host.header.children].filter((node) => node.matches(".roam-toolbar, .roam-end"))
      .map((node) => node.getBoundingClientRect()).filter((box) => box.width);
    const style = getComputedStyle(host.header);
    const first = ends.length ? Math.min(...ends.map((box) => box.left)) : host.header.getBoundingClientRect().right - Number.parseFloat(style.paddingRight);
    clearEnd = Math.max(0, Math.ceil(room.right - first));
    const start = Number.parseFloat(style.paddingLeft) || 0;
    const control = host.frame.querySelector<HTMLElement>(".roam-add > .roam-button")?.offsetHeight ?? 0;
    return placed(tree()).groups.every(({ box }) => box.y > 0 ||
      box.w * room.width - (box.x === 0 ? start : 0) - (box.x + box.w > 1 - 1e-6 ? clearEnd : 0) >= Math.max(BAND_MIN, 5 * control));
  }

  function place() {
    if (narrow) return;
    const before = clearEnd;
    const next = fits();
    if (next !== up || before !== clearEnd || !host.frame.dataset.bands) {
      up = next;
      host.frame.dataset.bands = up ? "up" : "down";
    }
    writePlaces();
  }

  function tabFor(pane: PaneId) {
    const known = tabs.get(pane);
    if (known) return known;
    const { label, hint, action, glyph } = host.tab(pane);
    const root = el("span", { className: "roam-tab", attrs: { "data-pane-tab": pane } });
    const open = button(action, label, () => host.show(pane), glyph);
    if (hint) open.title = hint;
    open.addEventListener("dblclick", () => host.keep(pane));
    open.addEventListener("auxclick", (ev) => { if (ev.button === 1 && closable(pane)) host.close([pane]); });
    root.addEventListener("contextmenu", (ev) => {
      ev.preventDefault();
      openTabMenu(pane, open, { x: ev.clientX, y: ev.clientY });
    });
    open.addEventListener("pointerdown", (ev) => { if (!narrow && ev.button === 0) startDrag(pane, open, ev); });
    root.append(open);
    if (closable(pane)) root.append(button(`close-${action}`, `Close ${label}`, () => host.close([pane]), "close", true));
    const made = { root, button: open, title: label };
    tabs.set(pane, made);
    return made;
  }

  const closeRows = (items: { label: string; closes: PaneId[] }[]) => items.map(({ label, closes }) => {
    const row = button("close-tabs", label, () => host.close(closes));
    row.disabled = !closes.length;
    return row;
  });

  const bandOf = (pane: PaneId) => [...bands.values()].find((band) => band.tabs.includes(pane));

  /** A tab's own menu, at the pointer. */
  function openTabMenu(pane: PaneId, trigger: HTMLElement, at: { x: number; y: number }) {
    const band = bandOf(pane);
    if (!band) return;
    const box = band.root.getBoundingClientRect?.();
    const spot = el("div", { className: "roam-menu-spot" });
    point = box ? { x: Math.min(at.x, window.innerWidth - 190), y: at.y } : at;
    writePlaces();
    band.root.append(spot);
    host.menu("Tab actions", closeRows(closeItems(pane, band.tabs, closable)), spot, trigger);
  }

  /** The "…" of a column: its tabs, then what closes. */
  function openTabs(band: Band, trigger: HTMLElement, spot: HTMLElement) {
    const items = closeRows(shownItems(band.shown, band.tabs, closable));
    const rows = band.tabs.length < 2 && !narrow ? [] : band.tabs.map((pane) => {
      const { label, glyph } = host.tab(pane);
      const row = button("pick-tab", label, () => {
        host.show(pane);
        tabs.get(pane)?.root.scrollIntoView?.({ block: "nearest", inline: "nearest" });
      }, glyph ?? "file");
      if (pane === band.shown) row.setAttribute("aria-current", "true");
      return row;
    });
    if (narrow) return host.sheet(`Tabs · ${band.tabs.length}`, [...rows, ...items]);
    if (rows.length && items.length) items[0]!.classList.add("roam-menu-next");
    host.menu("Tab actions", [...rows, ...items], spot, trigger);
  }

  function bandFor(key: string): Band {
    const known = bands.get(key);
    if (known) return known;
    const root = el("div", { className: "roam-band" });
    const list = el("div", { className: "roam-tab-list" });
    const addPlace = el("div", { className: "roam-add" });
    const dotsPlace = el("div", { className: "roam-add roam-dots" });
    const add = button("add-view", "Add a view", () => host.add(add, addPlace, narrow ? undefined : band.group), "add", true);
    const dots = button("tab-actions", "Tab actions", () => openTabs(band, dots, dotsPlace), "more", true);
    for (const node of [add, dots]) {
      node.setAttribute("aria-haspopup", "menu");
      node.setAttribute("aria-expanded", "false");
    }
    addPlace.append(add);
    addPlace.hidden = !host.canAdd();
    dotsPlace.append(dots);
    root.append(list, addPlace, dotsPlace);
    list.addEventListener("scroll", () => markCut(list), { passive: true });
    const band: Band = { root, list, add, dots, group: key, tabs: [], shown: "" };
    bands.set(key, band);
    return band;
  }

  /** The edges where a tab is cut fade out. */
  function markCut(list: HTMLElement) {
    if (list.clientWidth === undefined) return;
    flag(list, "data-cut-start", list.scrollLeft > 1);
    flag(list, "data-cut-end", list.scrollLeft + list.clientWidth < list.scrollWidth - 1);
  }

  /** Moving a node drops the focus in it, so only what is out of place moves. */
  function settle(parent: HTMLElement, wanted: readonly HTMLElement[]) {
    for (const node of [...parent.children] as HTMLElement[]) if (!wanted.includes(node)) node.remove();
    wanted.forEach((node, i) => { if (parent.children[i] !== node) parent.insertBefore(node, parent.children[i] ?? null); });
  }

  function paint(isNarrow: boolean) {
    const held = document.activeElement as HTMLElement | null;
    const kept = nav.contains(held);
    if (narrow !== isNarrow) endDrag?.();
    narrow = isNarrow;
    const now = tree();
    const { groups } = placed(now);
    const focused = host.focused();
    const open = panesOf(now);
    for (const [pane, tab] of tabs) if (!open.includes(pane)) { tabs.delete(pane); tab.root.remove(); }
    const wanted: { key: string; group: PaneGroup }[] = narrow
      ? [{ key: "", group: { kind: "group", paneGroup: "", tabs: open, active: focused } }]
      : groups.map(({ group }) => ({ key: group.paneGroup, group }));
    for (const key of [...bands.keys()]) if (!wanted.some((each) => each.key === key)) { bands.get(key)!.root.remove(); bands.delete(key); }
    const shown = wanted.map(({ key, group }, i) => {
      const band = bandFor(key);
      band.tabs = group.tabs;
      const changed = band.shown !== group.active;
      band.shown = group.active ?? group.tabs[0]!;
      band.root.dataset.cell = String(i);
      band.root.dataset.paneGroup = key;
      flag(band.root, "data-focused", group.tabs.includes(focused));
      // The one strip of a phone is over the whole page.
      const placedAt = narrow ? { x: 0, y: 0, w: 1 } : groups[i]!.box;
      flag(band.root, "data-first", placedAt.x === 0);
      flag(band.root, "data-last", placedAt.x + placedAt.w > 1 - 1e-6);
      flag(band.root, "data-top", placedAt.y === 0);
      settle(band.list, group.tabs.map((pane) => {
        const { root, button: open } = tabFor(pane);
        flag(root, "data-active", pane === band.shown);
        flag(root, "data-pending", groups.some(({ group: each }) => each.pending === pane));
        open.setAttribute("aria-current", pane === focused ? "page" : "false");
        return root;
      }));
      (band.dots.parentNode as HTMLElement).hidden = band.tabs.length === 1 && !closable(band.tabs[0]!);
      if (changed) tabs.get(band.shown)?.root.scrollIntoView?.({ block: "nearest", inline: "nearest" });
      return band.root;
    });
    settle(nav, shown);
    for (const slot of [...host.stage.children] as HTMLElement[]) {
      const id = slot.dataset.roamPane;
      if (!id) continue;
      const cell = narrow ? -1 : groups.findIndex(({ group }) => group.active === id);
      if (cell < 0) delete slot.dataset.cell;
      else slot.dataset.cell = String(cell);
    }
    paintDividers(narrow ? [] : placed(now).boundaries);
    place();
    for (const band of bands.values()) markCut(band.list);
    if (kept && held && document.activeElement !== held && nav.contains(held)) held.focus({ preventScroll: true });
  }

  function paintDividers(lines: readonly Boundary[]) {
    while (dividers.length > lines.length) dividers.pop()!.remove();
    lines.forEach((line, i) => {
      const node = dividers[i] ??= dividerAt(i);
      node.dataset.direction = line.direction;
      node.dataset.paneDivider = [...line.path, line.index].join(".");
      node.setAttribute("aria-orientation", line.direction === "row" ? "vertical" : "horizontal");
      if (node.parentNode !== host.stage) host.stage.append(node);
    });
  }

  function dividerAt(i: number): HTMLElement {
    const node = el("div", { className: "roam-divider", attrs: { role: "separator", tabindex: "0", "aria-label": "Resize" } });
    node.dataset.cell = `b${i}`;
    node.addEventListener("keydown", (ev) => {
      const step = { ArrowLeft: -1, ArrowUp: -1, ArrowRight: 1, ArrowDown: 1 }[ev.key];
      const line = boundaries[i];
      if (step === undefined || !line) return;
      ev.preventDefault();
      host.arrange(resizeSplit(host.area().tree, line.path, line.index, step * KEY_STEP));
    });
    node.addEventListener("pointerdown", (ev) => {
      const line = boundaries[i];
      if (ev.button !== 0 || !line) return;
      ev.preventDefault();
      const room = areaRect();
      const row = line.direction === "row";
      const size = row ? room.width * line.box.w : room.height * line.box.h;
      const from = row ? ev.clientX : ev.clientY;
      const start = host.area().tree;
      node.dataset.dragging = "";
      follow(node, ev, (x, y) => {
        sizing = resizeSplit(start, line.path, line.index, ((row ? x : y) - from) / size);
        writePlaces();
      }, () => {
        delete node.dataset.dragging;
        const reached = sizing;
        sizing = undefined;
        if (reached) host.arrange(reached);
      });
    });
    return node;
  }

  /** The part of the page the columns share, below the title row. */
  function areaRect(): { left: number; top: number; width: number; height: number } {
    const across = nav.getBoundingClientRect();
    const stage = host.stage.getBoundingClientRect();
    const top = host.header.getBoundingClientRect().bottom;
    return { left: across.left, top, width: across.width, height: stage.bottom - top };
  }

  /**
   * Follows the pointer of `press` once it has moved a little, until it is let go, or taken away by Escape or the
   * browser. The pressed element holds the pointer: else a frame under it would take its moves.
   */
  function follow(on: HTMLElement, press: PointerEvent, moved: (x: number, y: number) => void, ended: (at?: { x: number; y: number }) => void) {
    endDrag?.();
    const { pointerId, clientX, clientY } = press;
    on.setPointerCapture?.(pointerId);
    let dragging = false;
    const move = (ev: PointerEvent) => {
      if (ev.pointerId !== pointerId) return;
      if (!dragging && Math.hypot(ev.clientX - clientX, ev.clientY - clientY) < DRAG_START) return;
      dragging = true;
      moved(ev.clientX, ev.clientY);
    };
    const stop = (at?: { x: number; y: number }) => {
      endDrag = undefined;
      window.removeEventListener("pointermove", move, true);
      window.removeEventListener("pointerup", letGo, true);
      window.removeEventListener("pointercancel", cancel, true);
      window.removeEventListener("keydown", key, true);
      ended(dragging ? at : undefined);
    };
    const letGo = (ev: PointerEvent) => { if (ev.pointerId === pointerId) stop({ x: ev.clientX, y: ev.clientY }); };
    const cancel = (ev: PointerEvent) => { if (ev.pointerId === pointerId) stop(); };
    const key = (ev: KeyboardEvent) => {
      if (ev.key !== "Escape") return;
      ev.preventDefault();
      ev.stopPropagation();
      stop();
    };
    endDrag = () => stop();
    window.addEventListener("pointermove", move, true);
    window.addEventListener("pointerup", letGo, true);
    window.addEventListener("pointercancel", cancel, true);
    window.addEventListener("keydown", key, true);
  }

  function dropAt(x: number, y: number): DropTarget | undefined {
    for (const band of bands.values()) {
      if (inside(band.root.getBoundingClientRect(), x, y)) {
        const index = band.tabs.findIndex((pane) => {
          const box = tabs.get(pane)!.root.getBoundingClientRect();
          return x < box.left + box.width / 2;
        });
        return { kind: "tabs", paneGroup: band.group, index: index < 0 ? band.tabs.length : index };
      }
    }
    const room = areaRect();
    const bar = [...bands.values()][0]?.root.getBoundingClientRect().height ?? 0;
    for (const { group, box } of placed(host.area().tree).groups) {
      const above = up && box.y === 0 ? 0 : bar;
      const body = { left: room.left + box.x * room.width, top: room.top + box.y * room.height + above, width: box.w * room.width, height: box.h * room.height - above };
      if (x >= body.left && x < body.left + body.width && y >= body.top && y < body.top + body.height) {
        return { kind: "body", paneGroup: group.paneGroup, edge: edgeAt(body, x, y) };
      }
    }
    return undefined;
  }

  /** A tab dragged: only the arrangement changes, not what has the focus. */
  function startDrag(pane: PaneId, on: HTMLElement, press: PointerEvent) {
    const { label, glyph } = host.tab(pane);
    let ghost: HTMLElement | undefined;
    const mark = el("div", { className: "roam-drop", attrs: { "aria-hidden": "true" } });
    const line = el("span", { className: "roam-insert", attrs: { "aria-hidden": "true" } });
    follow(on, press, (x, y) => {
      if (!ghost) {
        ghost = el("div", { className: "roam-ghost", attrs: { "aria-hidden": "true" } });
        if (glyph) ghost.append(icon(glyph));
        ghost.append(el("span", { text: label }));
        host.frame.append(ghost);
        host.frame.dataset.dragging = "";
      }
      point = { x, y };
      const target = dropAt(x, y);
      if (target?.kind === "body") {
        mark.dataset.cell = String(placed(host.area().tree).groups.findIndex(({ group }) => group.paneGroup === target.paneGroup));
        mark.dataset.edge = target.edge;
        if (mark.parentNode !== host.stage) host.stage.append(mark);
      } else mark.remove();
      if (target?.kind === "tabs") {
        const { list } = bands.get(target.paneGroup)!;
        const before = tabs.get(bands.get(target.paneGroup)!.tabs[target.index] ?? "")?.root ?? null;
        if (line.parentNode !== list || line.nextSibling !== before) list.insertBefore(line, before);
      } else line.remove();
      writePlaces();
    }, (at) => {
      const dragged = !!ghost;
      ghost?.remove();
      mark.remove();
      line.remove();
      point = undefined;
      delete host.frame.dataset.dragging;
      if (dragged) swallowClick(on.parentNode as HTMLElement);
      const target = at && dropAt(at.x, at.y);
      const before = host.area().tree;
      const next = target ? applyPaneDrop(before, pane, target) : before;
      if (next !== before) host.arrange(next, pane);
    });
  }

  /** The click that letting go of a drag makes on its tab shows nothing. */
  function swallowClick(on: HTMLElement) {
    const done = () => {
      on.removeEventListener("click", click, true);
      on.removeEventListener("pointerdown", done, true);
    };
    const click = (ev: MouseEvent) => {
      if (ev.detail === 0) return;
      ev.preventDefault();
      ev.stopPropagation();
      done();
    };
    on.addEventListener("click", click, true);
    on.addEventListener("pointerdown", done, true);
  }

  const watch = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(() => { if (nav.isConnected) { place(); for (const band of bands.values()) markCut(band.list); } });
  watch?.observe(nav);
  for (const node of host.header.children) watch?.observe(node);

  return {
    nav,
    paint,
    tabButton: (pane) => tabs.get(pane)?.button,
    addButton: (pane) => bandOf(pane)?.add,
    leave() {
      endDrag?.();
      nav.remove();
      paintDividers([]);
    },
    dispose() {
      endDrag?.();
      watch?.disconnect();
      if (sheet) document.adoptedStyleSheets = document.adoptedStyleSheets.filter((each) => each !== sheet);
    },
  };
}
