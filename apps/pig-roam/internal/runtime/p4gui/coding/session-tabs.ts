// Pure session tabs state model: open views, focus history, unseen indicators, side entries,
// and unopened session things. Used by add-view.ts, session-area.ts, and coding-app.ts.

import { TRANSCRIPT_PANE_ID } from "./session-strip.ts";
import { type IconName, type SessionThingItem, type ThingId } from "./types.ts";

export interface SessionTabEntry {
  readonly part: string;
  readonly title: string;
  readonly icon: IconName;
}

export type SessionTabThings =
  | { readonly kind: "loading" }
  | { readonly kind: "ready"; readonly rows: readonly SessionThingItem[] }
  | { readonly kind: "failed"; readonly error: string };

export type SessionTabPick =
  | { readonly kind: "part"; readonly part: string; readonly title?: string; readonly icon?: IconName }
  | { readonly kind: "thing"; readonly thing: ThingId; readonly title?: string; readonly icon?: IconName };

export interface SessionTabsModel {
  readonly openPanes: readonly string[];
  readonly focused: string;
  readonly unseen: ReadonlySet<string>;
  readonly entries: readonly SessionTabEntry[];
  readonly things: SessionTabThings;
  open(pick: SessionTabPick): string;
  close(paneId: string): void;
  focus(paneId: string): void;
  markUnseen(paneId: string): void;
  markSeen(paneId: string): void;
  availableEntries(): readonly SessionTabEntry[];
  unopenedThings(): SessionTabThings;
  setThings(next: SessionTabThings): void;
  setEntries(next: readonly SessionTabEntry[]): void;
  getCustomTitle(paneId: string): string | undefined;
}

export const DEFAULT_SIDE_ENTRIES: readonly SessionTabEntry[] = [
  { part: "side:files", title: "Files", icon: "files" },
  { part: "side:diff", title: "Diff", icon: "diff" },
  { part: "side:terminal", title: "Terminal", icon: "terminal" },
  { part: "side:settings", title: "Session settings", icon: "settings" },
];

export function createSessionTabsModel(opts: {
  initialOpen?: readonly string[];
  initialFocused?: string;
  entries?: readonly SessionTabEntry[];
  things?: SessionTabThings;
  onChange?: () => void;
} = {}): SessionTabsModel {
  const openPanes: string[] = Array.isArray(opts.initialOpen) ? [...opts.initialOpen] : [];
  const unseen = new Set<string>();
  const customTitles = new Map<string, string>();
  const focusHistory: string[] = [];
  let focused = opts.initialFocused || TRANSCRIPT_PANE_ID;
  let entries: readonly SessionTabEntry[] = opts.entries || DEFAULT_SIDE_ENTRIES;
  let things: SessionTabThings = opts.things || { kind: "ready", rows: [] };

  const notify = () => opts.onChange?.();

  const open = (pick: SessionTabPick): string => {
    const paneId = pick.kind === "part" ? pick.part : pick.thing;
    if (pick.title) customTitles.set(paneId, pick.title);
    if (!openPanes.includes(paneId)) {
      openPanes.push(paneId);
    }
    if (focused !== paneId) {
      focusHistory.push(focused);
    }
    focused = paneId;
    unseen.delete(paneId);
    notify();
    return paneId;
  };

  const close = (paneId: string): void => {
    if (paneId === TRANSCRIPT_PANE_ID) return;
    const idx = openPanes.indexOf(paneId);
    if (idx < 0) return;
    openPanes.splice(idx, 1);
    unseen.delete(paneId);
    customTitles.delete(paneId);
    for (let i = focusHistory.length - 1; i >= 0; i--) {
      if (focusHistory[i] === paneId) focusHistory.splice(i, 1);
    }
    if (focused === paneId) {
      let next = TRANSCRIPT_PANE_ID;
      while (focusHistory.length > 0) {
        const prev = focusHistory.pop()!;
        if (prev === TRANSCRIPT_PANE_ID || openPanes.includes(prev)) {
          next = prev;
          break;
        }
      }
      if (next === TRANSCRIPT_PANE_ID && openPanes.length > 0) {
        next = openPanes[openPanes.length - 1];
      }
      focused = next;
    }
    notify();
  };

  const focus = (paneId: string): void => {
    if (paneId !== TRANSCRIPT_PANE_ID && !openPanes.includes(paneId)) return;
    if (focused !== paneId) {
      focusHistory.push(focused);
    }
    focused = paneId;
    unseen.delete(paneId);
    notify();
  };

  const availableEntries = (): readonly SessionTabEntry[] => {
    const openSet = new Set(openPanes);
    return entries.filter((entry) => !openSet.has(entry.part));
  };

  const unopenedThings = (): SessionTabThings => {
    if (things.kind !== "ready") return things;
    const openSet = new Set(openPanes);
    const rows = things.rows.filter((t) => !t.fixed && !openSet.has(t.thing));
    return { kind: "ready", rows };
  };

  return {
    get openPanes() {
      return openPanes;
    },
    get focused() {
      return focused;
    },
    get unseen() {
      return unseen;
    },
    get entries() {
      return entries;
    },
    get things() {
      return things;
    },
    open,
    close,
    focus,
    markUnseen(paneId: string) {
      if (paneId === focused) return;
      unseen.add(paneId);
      notify();
    },
    markSeen(paneId: string) {
      if (unseen.delete(paneId)) notify();
    },
    availableEntries,
    unopenedThings,
    setThings(next: SessionTabThings) {
      things = next;
    },
    setEntries(next: readonly SessionTabEntry[]) {
      entries = next;
    },
    getCustomTitle(paneId: string) {
      return customTitles.get(paneId);
    },
  };
}
