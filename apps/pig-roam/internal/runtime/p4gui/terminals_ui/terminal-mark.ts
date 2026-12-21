// Port of upstream apps/p4/plugins/terminals/terminal-mark.tsx.
// Resolves terminal display names (retaining seen titles, disambiguating duplicates),
// renders running vs ended icons, and draws the unseen-output dot badge.

import { createGlyph, el } from "./dom-utils.ts";
import { MESSAGES } from "./messages.ts";
import type { TerminalRow, TerminalScreenSnapshot } from "./types.ts";

export class TerminalNameCache {
  private readonly titles = new Map<string, string>();

  resolve(
    rows: readonly TerminalRow[],
    screens: readonly TerminalScreenSnapshot[] | undefined,
  ): ReadonlyMap<string, string> {
    for (const screen of screens ?? []) {
      if (screen.title) this.titles.set(screen.terminal, screen.title);
    }
    const base = rows.map((row) => row.name || this.titles.get(row.terminal) || "");
    const counts = new Map<string, number>();
    for (const name of base) {
      counts.set(name, (counts.get(name) ?? 0) + 1);
    }
    const out = new Map<string, string>();
    for (let i = 0; i < rows.length; i++) {
      const row = rows[i]!;
      const name = base[i]!;
      if (!name) {
        out.set(row.terminal, MESSAGES.untitled(row.number));
      } else if ((counts.get(name) ?? 0) > 1) {
        out.set(row.terminal, MESSAGES.numbered(name, row.number));
      } else {
        out.set(row.terminal, name);
      }
    }
    return out;
  }
}

export function createTerminalMarkIcon(row: TerminalRow): HTMLSpanElement {
  return row.run.kind === "ended"
    ? createGlyph("⏹", "pgt-mark-ended")
    : createGlyph(">_", "pgt-mark-running");
}

export function createUnseenMarker(label: string): HTMLSpanElement {
  return el("span", "pgt-unseen", {
    role: "img",
    "aria-label": label,
    "data-terminals-unseen-mark": "",
  });
}

export function computeUnseenSet(
  rows: readonly TerminalRow[],
  screens: readonly TerminalScreenSnapshot[] | undefined,
  shownId: string | undefined,
  seenSeq: Map<string, number>,
  seenEnded: Set<string>,
): Set<string> {
  const unseen = new Set<string>();
  const screenById = new Map<string, TerminalScreenSnapshot>();
  for (const s of screens ?? []) screenById.set(s.terminal, s);

  for (const row of rows) {
    const screen = screenById.get(row.terminal);
    const seq = screen?.seq ?? 0;
    const ended = row.run.kind === "ended" || Boolean(screen?.ended);
    if (row.terminal === shownId) {
      seenSeq.set(row.terminal, seq);
      if (ended) seenEnded.add(row.terminal);
      continue;
    }
    const lastSeq = seenSeq.get(row.terminal) ?? 0;
    if (seq > lastSeq || (ended && !seenEnded.has(row.terminal))) {
      unseen.add(row.terminal);
    }
  }
  return unseen;
}
