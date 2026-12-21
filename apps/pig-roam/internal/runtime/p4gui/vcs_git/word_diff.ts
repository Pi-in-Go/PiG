// Word-level diff highlighting ported from upstream apps/p4/plugins/vcs/word-diff.ts.
// Pure TypeScript, zero DOM/framework dependencies.

import type { DiffRow } from "./patch.ts";

/** Character ranges `[start, end)` of a line's text that changed. */
export type Marks = readonly (readonly [number, number])[];

const TOKENS_MAX = 400;
const TOKEN = /\w+|\s+|[^\w\s]/gu;

function runOf(rows: readonly DiffRow[], at: number, change: "add" | "remove"): number {
  let end = at;
  while (end < rows.length) {
    const row = rows[end]!;
    if (row.kind !== "line" || row.change !== change) break;
    end++;
  }
  return end - at;
}

function commonTokens(
  a: readonly string[],
  b: readonly string[],
): { readonly a: readonly boolean[]; readonly b: readonly boolean[] } {
  const width = b.length + 1;
  const lengths = new Uint16Array((a.length + 1) * width);
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) {
      lengths[i * width + j] =
        a[i] === b[j]
          ? lengths[(i + 1) * width + j + 1]! + 1
          : Math.max(lengths[(i + 1) * width + j]!, lengths[i * width + j + 1]!);
    }
  }
  const keptA = new Array<boolean>(a.length).fill(false);
  const keptB = new Array<boolean>(b.length).fill(false);
  let i = 0;
  let j = 0;
  while (i < a.length && j < b.length) {
    if (a[i] === b[j]) {
      keptA[i++] = true;
      keptB[j++] = true;
    } else if (lengths[(i + 1) * width + j]! >= lengths[i * width + j + 1]!) {
      i++;
    } else {
      j++;
    }
  }
  return { a: keptA, b: keptB };
}

function rangesOf(tokens: readonly string[], kept: readonly boolean[]): Marks {
  const ranges: [number, number][] = [];
  let offset = 0;
  let gap: number | undefined;
  for (let index = 0; index < tokens.length; index++) {
    const token = tokens[index]!;
    const end = offset + token.length;
    const last = ranges.at(-1);
    if (!kept[index]) {
      if (last !== undefined && (last[1] === offset || gap === last[1])) {
        last[1] = end;
      } else {
        ranges.push([offset, end]);
      }
      gap = undefined;
    } else if (last !== undefined && token.trim() === "" && (gap === last[1] || last[1] === offset)) {
      gap = last[1];
    } else {
      gap = undefined;
    }
    offset = end;
  }
  return ranges;
}

/**
 * Returns changed character ranges for a removed/added line pair, or undefined when
 * either line exceeds the token budget or less than a third of characters are shared.
 */
export function pairMarks(before: string, after: string): readonly [Marks, Marks] | undefined {
  const a = before.match(TOKEN) ?? [];
  const b = after.match(TOKEN) ?? [];
  if (a.length > TOKENS_MAX || b.length > TOKENS_MAX) return undefined;
  const kept = commonTokens(a, b);
  let shared = 0;
  for (let index = 0; index < a.length; index++) {
    if (kept.a[index]) shared += a[index]!.length;
  }
  if (shared * 3 < Math.max(before.length, after.length)) return undefined;
  return [rangesOf(a, kept.a), rangesOf(b, kept.b)];
}

/** Computes changed word ranges keyed by row index for paired removed/added runs. */
export function wordChanges(rows: readonly DiffRow[]): ReadonlyMap<number, Marks> {
  const marks = new Map<number, Marks>();
  for (let at = 0; at < rows.length; ) {
    const removed = runOf(rows, at, "remove");
    const added = runOf(rows, at + removed, "add");
    if (removed === 0 || added === 0) {
      at += Math.max(1, removed + added);
      continue;
    }
    for (let pair = 0; pair < Math.min(removed, added); pair++) {
      const before = rows[at + pair]!;
      const after = rows[at + removed + pair]!;
      if (before.kind !== "line" || after.kind !== "line") continue;
      const marked = pairMarks(before.text, after.text);
      if (marked === undefined) continue;
      marks.set(at + pair, marked[0]);
      marks.set(at + removed + pair, marked[1]);
    }
    at += removed + added;
  }
  return marks;
}
