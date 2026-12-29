// SPDX-License-Identifier: MIT
// A file's diff drawn, from upstream plugins/vcs/diff-lines.tsx: its rows unified (one column, old and new numbers in
// the gutter) or split (the old side left, the new side right, removed and added lines paired), with the words a
// changed line changed marked.

import type { CodeCells } from "./diff_colors.ts";
import { appendHighlightedText, buildSplitRows, type DiffLayout } from "./diff_viewer.ts";
import { vcsMessages } from "./messages.ts";
import type { DiffRow, ParsedPatch } from "./patch.ts";
import { el } from "./types.ts";
import { type Marks, wordChanges } from "./word_diff.ts";

type Line = Extract<DiffRow, { kind: "line" }>;
const SIGNS = { same: " ", add: "+", remove: "-" } as const;

const numberCell = (value: number | undefined) => el("span", "vcs-number", value === undefined ? "" : String(value));

function codeCells(row: Line, marks: Marks | undefined): HTMLElement[] {
  const sign = el("span", "vcs-sign", SIGNS[row.change]);
  sign.setAttribute("aria-hidden", "true");
  const code = el("span", "vcs-code");
  appendHighlightedText(code, row.text, marks, row.change);
  if (row.noNewline) {
    const end = el("span", "vcs-no-newline");
    end.title = vcsMessages.noNewline;
    code.append(end);
  }
  return [sign, code];
}

function hunk(row: Extract<DiffRow, { kind: "hunk" }>): HTMLElement {
  const line = el("div", "vcs-hunk");
  line.setAttribute("data-vcs-hunk", "");
  line.append(el("span", "", `@@ -${row.oldStart} +${row.newStart} @@`));
  if (row.section) line.append(el("span", "vcs-hunk-section", row.section));
  return line;
}

/** The rows of `patch`, and its code cells by the line of each side for the colors to go in. */
export function renderDiffLines(patch: ParsedPatch, layout: DiffLayout): { readonly node: HTMLElement; readonly cells: CodeCells } {
  const node = el("div", "vcs-diff");
  node.setAttribute("data-vcs-diff", layout);
  const rows = el("div", "vcs-rows");
  node.append(rows);
  const cells: CodeCells = { old: [], new: [] };
  const marks = wordChanges(patch.rows);
  if (layout === "unified") {
    patch.rows.forEach((row, index) => {
      if (row.kind === "hunk") return void rows.append(hunk(row));
      const line = el("div", "vcs-row");
      line.setAttribute("data-change", row.change);
      const [sign, code] = codeCells(row, marks.get(index));
      line.append(numberCell(row.old), numberCell(row.new), sign, code);
      if (row.change === "remove") cells.old[row.oldIndex!] = code;
      else cells.new[row.newIndex!] = code;
      rows.append(line);
    });
    return { node, cells };
  }
  const half = (index: number | undefined, side: "old" | "new") => {
    const cell = el("div", "vcs-half");
    const row = index === undefined ? undefined : patch.rows[index];
    if (row?.kind !== "line") {
      cell.setAttribute("data-change", "empty");
      return cell;
    }
    cell.setAttribute("data-change", row.change);
    const [sign, code] = codeCells(row, marks.get(index!));
    cells[side][(side === "old" ? row.oldIndex : row.newIndex)!] = code;
    cell.append(numberCell(row[side]), sign, code);
    return cell;
  };
  for (const split of buildSplitRows(patch.rows)) {
    if (split.kind === "hunk") {
      rows.append(hunk(patch.rows[split.rowIndex] as Extract<DiffRow, { kind: "hunk" }>));
      continue;
    }
    const pair = el("div", "vcs-pair");
    pair.append(half(split.left, "old"), half(split.right, "new"));
    rows.append(pair);
  }
  return { node, cells };
}
