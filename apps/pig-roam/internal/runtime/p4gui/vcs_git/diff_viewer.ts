// Pure-DOM strict-CSP diff viewer for @pig-roam/gui-vcs-git.
// Supports file selector, hunk headers, added/removed/context lines, unified/split layout,
// and word-level diff highlighting using <span> elements + textContent only.

import type { CodeCells, DiffColors } from "./diff_colors.ts";
import { vcsMessages } from "./messages.ts";
import { type DiffRow, type ParsedPatch, parseMultiPatch, type PatchNote } from "./patch.ts";
import { btn, el, replaceAll } from "./types.ts";
import { type Marks, wordChanges } from "./word_diff.ts";

export type DiffLayout = "unified" | "split";

export interface DiffViewerOptions {
  readonly colors?: DiffColors;
  readonly files?: readonly string[];
  readonly selectedFile?: string;
  readonly diffText: string;
  readonly wordHighlight?: boolean;
  readonly layout?: DiffLayout;
  readonly error?: string;
  /** The diff of the picked file is on its way: `diffText` is of another one, and isn't shown. */
  readonly loading?: boolean;
  readonly onSelectFile?: (file: string) => void;
  readonly onToggleWordHighlight?: (enabled: boolean) => void;
  readonly onChangeLayout?: (layout: DiffLayout) => void;
}

export function appendHighlightedText(target: HTMLElement, text: string, marks: Marks | undefined, change: "add" | "remove" | "same"): void {
  if (!marks || marks.length === 0 || change === "same") {
    target.appendChild(document.createTextNode(text));
    return;
  }
  const markClass = change === "add" ? "gvg-mark-add" : "gvg-mark-del";
  let cursor = 0;
  for (const [start, end] of marks) {
    if (start > cursor) {
      target.appendChild(document.createTextNode(text.slice(cursor, start)));
    }
    if (end > start) {
      const span = el("span", markClass, text.slice(start, end));
      span.setAttribute("data-gvg-word-mark", change);
      target.appendChild(span);
    }
    cursor = Math.max(cursor, end);
  }
  if (cursor < text.length) {
    target.appendChild(document.createTextNode(text.slice(cursor)));
  }
}

function noteText(note: PatchNote): string {
  switch (note.kind) {
    case "binary":
      return vcsMessages.binaryFile;
    case "renamed":
      return vcsMessages.renamedFrom(note.from);
    case "copied":
      return vcsMessages.copiedFrom(note.from);
    case "new":
      return vcsMessages.newFileMode(note.mode);
    case "deleted":
      return vcsMessages.deletedFileMode(note.mode);
    case "mode":
      return vcsMessages.modeChanged(note.from, note.to);
  }
}

type SplitPair =
  | { readonly kind: "hunk"; readonly rowIndex: number }
  | { readonly kind: "pair"; readonly left?: number; readonly right?: number };

export function buildSplitRows(rows: readonly DiffRow[]): SplitPair[] {
  const out: SplitPair[] = [];
  for (let i = 0; i < rows.length; ) {
    const row = rows[i]!;
    if (row.kind === "hunk") {
      out.push({ kind: "hunk", rowIndex: i });
      i++;
      continue;
    }
    if (row.change === "same") {
      out.push({ kind: "pair", left: i, right: i });
      i++;
      continue;
    }
    let remStart = i;
    while (i < rows.length) {
      const cur = rows[i]!;
      if (cur.kind !== "line" || cur.change !== "remove") break;
      i++;
    }
    const remEnd = i;
    const addStart = i;
    while (i < rows.length) {
      const cur = rows[i]!;
      if (cur.kind !== "line" || cur.change !== "add") break;
      i++;
    }
    const addEnd = i;
    const maxLen = Math.max(remEnd - remStart, addEnd - addStart);
    for (let k = 0; k < maxLen; k++) {
      out.push({
        kind: "pair",
        left: remStart + k < remEnd ? remStart + k : undefined,
        right: addStart + k < addEnd ? addStart + k : undefined,
      });
    }
  }
  return out;
}

function changeSign(change: "same" | "add" | "remove"): HTMLElement {
  const sign = el("span", "gvg-diff-sign", change === "add" ? "+" : change === "remove" ? "-" : " ");
  sign.setAttribute("aria-hidden", "true");
  return sign;
}

function renderUnifiedSection(patch: ParsedPatch, showWordMarks: boolean, cells: CodeCells): HTMLElement {
  const body = el("div", "gvg-diff-body");
  body.setAttribute("data-gvg-diff-layout", "unified");
  const marks = showWordMarks ? wordChanges(patch.rows) : new Map<number, Marks>();

  for (let i = 0; i < patch.rows.length; i++) {
    const row = patch.rows[i]!;
    if (row.kind === "hunk") {
      const hunkEl = el("div", "gvg-diff-hunk", row.header);
      hunkEl.setAttribute("data-gvg-hunk", `${row.oldStart}:${row.newStart}`);
      body.appendChild(hunkEl);
      continue;
    }
    const lineClass =
      row.change === "add"
        ? "gvg-diff-line gvg-diff-add"
        : row.change === "remove"
          ? "gvg-diff-line gvg-diff-del"
          : "gvg-diff-line gvg-diff-ctx";
    const lineEl = el("div", lineClass);
    lineEl.setAttribute("data-gvg-line-kind", row.change);

    const oldNum = el("span", "gvg-diff-ln", row.old !== undefined ? String(row.old) : "");
    const newNum = el("span", "gvg-diff-ln", row.new !== undefined ? String(row.new) : "");
    const sign = changeSign(row.change);
    const code = el("span", "gvg-diff-code");
    if (row.change === "remove") cells.old[row.oldIndex!] = code;
    else cells.new[row.newIndex!] = code;
    appendHighlightedText(code, row.text, marks.get(i), row.change);
    if (row.noNewline) {
      const eof = el("span", "gvg-diff-eof", ` (${vcsMessages.noNewline})`);
      code.appendChild(eof);
    }
    lineEl.append(oldNum, newNum, sign, code);
    body.appendChild(lineEl);
  }
  return body;
}

function renderSplitCell(
  row: DiffRow | undefined,
  rowIndex: number | undefined,
  side: "old" | "new",
  marks: ReadonlyMap<number, Marks>,
  cells: CodeCells,
): HTMLElement {
  if (!row || row.kind !== "line" || rowIndex === undefined) {
    const empty = el("div", "gvg-split-cell gvg-diff-empty");
    return empty;
  }
  const cellClass =
    row.change === "add"
      ? "gvg-split-cell gvg-diff-add"
      : row.change === "remove"
        ? "gvg-split-cell gvg-diff-del"
        : "gvg-split-cell gvg-diff-ctx";
  const cell = el("div", cellClass);
  cell.setAttribute("data-gvg-line-kind", row.change);
  const numVal = side === "old" ? row.old : row.new;
  const num = el("span", "gvg-diff-ln", numVal !== undefined ? String(numVal) : "");
  const code = el("span", "gvg-diff-code");
  appendHighlightedText(code, row.text, marks.get(rowIndex), row.change);
  if (row.noNewline) {
    code.appendChild(el("span", "gvg-diff-eof", ` (${vcsMessages.noNewline})`));
  }
  cells[side][side === "old" ? row.oldIndex! : row.newIndex!] = code;
  cell.append(num, changeSign(row.change), code);
  return cell;
}

function renderSplitSection(patch: ParsedPatch, showWordMarks: boolean, cells: CodeCells): HTMLElement {
  const body = el("div", "gvg-diff-body");
  body.setAttribute("data-gvg-diff-layout", "split");
  const marks = showWordMarks ? wordChanges(patch.rows) : new Map<number, Marks>();
  const pairs = buildSplitRows(patch.rows);

  for (const item of pairs) {
    if (item.kind === "hunk") {
      const row = patch.rows[item.rowIndex]!;
      if (row.kind === "hunk") {
        const hunkEl = el("div", "gvg-diff-hunk", row.header);
        hunkEl.setAttribute("data-gvg-hunk", `${row.oldStart}:${row.newStart}`);
        body.appendChild(hunkEl);
      }
      continue;
    }
    const splitRow = el("div", "gvg-split-row");
    const leftRow = item.left !== undefined ? patch.rows[item.left] : undefined;
    const rightRow = item.right !== undefined ? patch.rows[item.right] : undefined;
    splitRow.append(
      renderSplitCell(leftRow, item.left, "old", marks, cells),
      renderSplitCell(rightRow, item.right, "new", marks, cells),
    );
    body.appendChild(splitRow);
  }
  return body;
}

/** Renders a parsed or raw unified diff into a container using strict CSP-safe DOM calls. */
export function renderDiffViewer(container: HTMLElement, opts: DiffViewerOptions): void {
  const showWordMarks = opts.wordHighlight !== false;
  const layout: DiffLayout = opts.layout === "split" ? "split" : "unified";
  const active = document.activeElement;
  const focus = active && container.contains(active) ? active : null;
  const show = () => {
    replaceAll(container, wrap);
    if (!focus) return;
    const button = focus.getAttribute("data-gvg-layout-btn");
    const selector = button ? `[data-gvg-layout-btn="${button}"]`
      : focus.hasAttribute("data-gvg-word-toggle") ? "[data-gvg-word-toggle]" : "[data-gvg-diff-select]";
    wrap.querySelector<HTMLElement>(selector)?.focus({ preventScroll: true });
  };
  const wrap = el("div", "gvg-diff-viewer");
  wrap.setAttribute("data-gvg-diff-viewer", "true");

  const toolbar = el("div", "gvg-diff-toolbar");
  const title = el("span", "gvg-subtitle", vcsMessages.diffTitle);
  toolbar.appendChild(title);

  if (opts.files && opts.files.length > 0 && opts.onSelectFile) {
    const select = el("select", "gvg-select");
    select.setAttribute("aria-label", vcsMessages.diffTitle);
    select.setAttribute("data-gvg-diff-select", "true");
    const allOpt = el("option", "", vcsMessages.allFiles);
    allOpt.value = "";
    select.appendChild(allOpt);
    for (const f of opts.files) {
      const opt = el("option", "", f);
      opt.value = f;
      select.appendChild(opt);
    }
    select.value = opts.selectedFile || "";
    select.addEventListener("change", () => {
      opts.onSelectFile?.(select.value);
    });
    toolbar.appendChild(select);
  }

  if (opts.onChangeLayout) {
    const unifiedBtn = btn(
      vcsMessages.unified,
      layout === "unified" ? "gvg-btn gvg-btn-active" : "gvg-btn",
      () => opts.onChangeLayout?.("unified"),
    );
    unifiedBtn.setAttribute("data-gvg-layout-btn", "unified");
    unifiedBtn.setAttribute("aria-pressed", String(layout === "unified"));
    const splitBtn = btn(
      vcsMessages.split,
      layout === "split" ? "gvg-btn gvg-btn-active" : "gvg-btn",
      () => opts.onChangeLayout?.("split"),
    );
    splitBtn.setAttribute("data-gvg-layout-btn", "split");
    splitBtn.setAttribute("aria-pressed", String(layout === "split"));
    toolbar.append(unifiedBtn, splitBtn);
  }

  if (opts.onToggleWordHighlight) {
    const label = el("label", "gvg-check-label");
    const checkbox = el("input", "");
    checkbox.type = "checkbox";
    checkbox.checked = showWordMarks;
    checkbox.setAttribute("data-gvg-word-toggle", "true");
    checkbox.addEventListener("change", () => {
      opts.onToggleWordHighlight?.(checkbox.checked);
    });
    label.append(checkbox, el("span", "", vcsMessages.wordDiff));
    toolbar.appendChild(label);
  }

  wrap.appendChild(toolbar);

  if (opts.error) {
    const alert = el("div", "gvg-error", opts.error);
    alert.setAttribute("role", "alert");
    wrap.appendChild(alert);
    show();
    return;
  }

  if (opts.loading) {
    const waiting = el("p", "gvg-muted", vcsMessages.loading);
    waiting.setAttribute("role", "status");
    wrap.appendChild(waiting);
    show();
    return;
  }

  const patches = parseMultiPatch(opts.diffText);
  if (patches.length === 0) {
    wrap.appendChild(el("p", "gvg-muted", vcsMessages.noDiff));
    show();
    return;
  }

  for (const patch of patches) {
    const card = el("div", "gvg-diff-file");
    const header = el("div", "gvg-diff-file-head", patch.path || opts.selectedFile || vcsMessages.allFiles);
    card.appendChild(header);

    if (patch.notes.length > 0) {
      const notesEl = el("div", "gvg-diff-notes");
      for (const note of patch.notes) {
        notesEl.appendChild(el("div", "gvg-muted", noteText(note)));
      }
      card.appendChild(notesEl);
    }

    const isBinary = patch.notes.some((n) => n.kind === "binary");
    if (isBinary) {
      card.appendChild(el("p", "gvg-muted", vcsMessages.binaryFile));
    } else if (patch.rows.length === 0) {
      card.appendChild(el("p", "gvg-muted", vcsMessages.noTextChange));
    } else {
      const cells: CodeCells = { old: [], new: [] };
      const section = layout === "split" ? renderSplitSection : renderUnifiedSection;
      const body = section(patch, showWordMarks, cells);
      card.appendChild(body);
      opts.colors?.show(body, patch.path || opts.selectedFile || "", patch, cells);
    }
    wrap.appendChild(card);
  }

  show();
}
