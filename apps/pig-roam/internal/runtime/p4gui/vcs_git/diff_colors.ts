// SPDX-License-Identifier: MIT
// Like Files, ask the local code service for UTF-16 run lengths and token kinds. Each side is one
// source, so comments and strings can span rows. The service returns no markup or replacement text.
import { el, type ShellLike } from "./types.ts";

const KINDS = ["", "comment", "keyword", "function", "type", "variable", "string", "number", "punctuation"];
type Runs = readonly number[] | null;
export type CodeCells = { old: HTMLElement[]; new: HTMLElement[] };

/** The cells are indexed by source line, not display row. Unified context has no old cell. */
function paint(lines: readonly string[], cells: HTMLElement[], runs: readonly number[]): void {
  let run = 0;
  let end = runs[0]!;
  let start = 0;
  for (let i = 0; i < lines.length; i++) {
    const cell = cells[i];
    let at = start;
    start += lines[i]!.length + 1;
    if (!cell) continue;
    // A cell already holds the plain pieces and changed-word spans. Keep each mark intact,
    // cutting its contents at token boundaries, and leave the end-of-file note alone.
    for (const piece of Array.from(cell.childNodes)) {
      if (at >= start - 1) break;
      const text = piece.textContent!;
      const from = at;
      const limit = from + text.length;
      const marked = piece.nodeType === 1;
      const parent = marked ? piece as HTMLElement : cell;
      if (marked) parent.textContent = "";
      while (at < limit) {
        while (at >= end && run + 2 < runs.length) {
          run += 2;
          end += runs[run]!;
        }
        if (at >= end) return;
        const next = Math.min(end, limit);
        const kind = KINDS[runs[run + 1]!];
        const part = text.slice(at - from, next - from);
        parent.insertBefore(kind ? el("span", `code-${kind}`, part) : document.createTextNode(part), marked ? null : piece);
        at = next;
      }
      if (!marked) cell.removeChild(piece);
    }
  }
}

/** One pane's visible patches. Keep answers through layout switches, not through a new diff. */
export class DiffColors {
  private readonly kept = new Map<string, Promise<Runs>>();
  private readonly waiting = new Map<Element, () => void>();
  private readonly observer = typeof IntersectionObserver === "undefined" ? undefined : new IntersectionObserver(entries => {
    for (const { target, isIntersecting } of entries) {
      if (!isIntersecting) continue;
      this.observer!.unobserve(target);
      this.waiting.get(target)?.();
      this.waiting.delete(target);
    }
  });
  private version = 0;

  constructor(private readonly shell: ShellLike) {}

  reset(keep: boolean): void {
    this.version++;
    this.observer?.disconnect();
    this.waiting.clear();
    if (!keep) this.kept.clear();
  }

  show(body: HTMLElement, file: string, patch: { old: readonly string[]; new: readonly string[] }, cells: CodeCells): void {
    if (!file) return;
    const version = this.version;
    const draw = () => {
      for (const side of ["old", "new"] as const) {
        if (!cells[side].length) continue;
        const lines = patch[side];
        const code = lines.join("\n");
        if (!code.trim() || code.length > 512 * 1024) continue;
        const key = `${file}\n${code}`;
        let answer = this.kept.get(key);
        if (!answer) {
          answer = this.shell.apiFetch!<{ runs: Runs }>("/api/code/colors", {
            method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ file, code }),
          }).then(result => result.runs, () => null);
          this.kept.set(key, answer);
        }
        void answer.then(runs => {
          if (runs?.length && version === this.version) paint(lines, cells[side], runs);
        });
      }
    };
    if (!this.observer) return draw();
    this.waiting.set(body, draw);
    this.observer.observe(body);
  }
}
