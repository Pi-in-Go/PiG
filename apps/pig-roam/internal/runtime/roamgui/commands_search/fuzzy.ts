// Pure fuzzy matching and XSS-safe highlight segment helpers.

export interface HighlightSegment {
  readonly text: string;
  readonly match: boolean;
}

export interface FuzzyResult {
  readonly score: number;
  readonly ranges: ReadonlyArray<readonly [number, number]>;
}

/**
 * Computes a fuzzy subsequence score for `query` against `text`.
 * Returns null if not all query tokens match.
 */
export function fuzzyMatch(query: string, text: string): FuzzyResult | null {
  const q = query.trim().toLowerCase();
  if (!q) return { score: 0, ranges: [] };
  const hay = text.toLowerCase();

  // Direct substring match gets highest priority.
  const exactIdx = hay.indexOf(q);
  if (exactIdx >= 0) {
    const boundaryBonus = exactIdx === 0 || /[\s/_.:-]/.test(hay[exactIdx - 1] ?? "") ? 40 : 0;
    const prefixBonus = exactIdx === 0 ? 30 : 0;
    return {
      score: 100 + boundaryBonus + prefixBonus - Math.min(exactIdx, 40),
      ranges: [[exactIdx, exactIdx + q.length]],
    };
  }

  // Multi-word token match (every whitespace-delimited token must appear).
  const tokens = q.split(/\s+/).filter(Boolean);
  if (tokens.length > 1) {
    const ranges: Array<[number, number]> = [];
    let total = 0;
    for (const tok of tokens) {
      const idx = hay.indexOf(tok);
      if (idx < 0) return null;
      total += 40 + (idx === 0 || /[\s/_.:-]/.test(hay[idx - 1] ?? "") ? 15 : 0);
      ranges.push([idx, idx + tok.length]);
    }
    return { score: total, ranges: mergeRanges(ranges) };
  }

  // Single-token subsequence match.
  const ranges: Array<[number, number]> = [];
  let score = 0;
  let hi = 0;
  let consecutive = 0;
  for (let qi = 0; qi < q.length; qi++) {
    const ch = q[qi]!;
    const found = hay.indexOf(ch, hi);
    if (found < 0) return null;
    if (found === hi && qi > 0) {
      consecutive += 1;
      score += 12 + consecutive * 4;
    } else {
      consecutive = 0;
      score += found === 0 || /[\s/_.:-]/.test(hay[found - 1] ?? "") ? 14 : 4;
    }
    ranges.push([found, found + 1]);
    hi = found + 1;
  }
  return { score: Math.max(1, score - Math.floor((hay.length - q.length) * 0.15)), ranges: mergeRanges(ranges) };
}

/** Case-insensitive literal match ranges for search snippets. */
export function literalMatchRanges(query: string, text: string): ReadonlyArray<readonly [number, number]> {
  const q = query.trim().toLowerCase();
  if (!q || !text) return [];
  const hay = text.toLowerCase();
  const terms = [...new Set(q.split(/\s+/).filter(Boolean))];
  const raw: Array<[number, number]> = [];
  for (const term of terms) {
    let from = 0;
    while (from < hay.length) {
      const idx = hay.indexOf(term, from);
      if (idx < 0) break;
      raw.push([idx, idx + term.length]);
      from = idx + term.length;
    }
  }
  return mergeRanges(raw);
}

function mergeRanges(ranges: Array<[number, number]>): ReadonlyArray<readonly [number, number]> {
  if (ranges.length <= 1) return ranges;
  const sorted = [...ranges].sort((a, b) => a[0] - b[0] || a[1] - b[1]);
  const merged: Array<[number, number]> = [sorted[0]!];
  for (let i = 1; i < sorted.length; i++) {
    const cur = sorted[i]!;
    const last = merged[merged.length - 1]!;
    if (cur[0] <= last[1]) {
      last[1] = Math.max(last[1], cur[1]);
    } else {
      merged.push([cur[0], cur[1]]);
    }
  }
  return merged;
}

/** Splits `text` into plain/highlighted segments for safe DOM `<mark>` creation via `textContent`. */
export function splitHighlightSegments(
  text: string,
  ranges: ReadonlyArray<readonly [number, number]>,
): HighlightSegment[] {
  if (!text) return [];
  if (!ranges.length) return [{ text, match: false }];
  const out: HighlightSegment[] = [];
  let cursor = 0;
  for (const [start, end] of ranges) {
    const s = Math.max(cursor, Math.min(start, text.length));
    const e = Math.max(s, Math.min(end, text.length));
    if (s > cursor) out.push({ text: text.slice(cursor, s), match: false });
    if (e > s) out.push({ text: text.slice(s, e), match: true });
    cursor = e;
  }
  if (cursor < text.length) out.push({ text: text.slice(cursor), match: false });
  return out;
}

/** Renders highlighted text using ONLY `createTextNode` and `<mark>.textContent` (zero HTML injection). */
export function appendHighlightedText(
  parent: HTMLElement,
  text: string,
  query: string,
  mode: "literal" | "fuzzy" = "literal",
): void {
  const ranges =
    mode === "fuzzy" ? fuzzyMatch(query, text)?.ranges ?? [] : literalMatchRanges(query, text);
  const segs = splitHighlightSegments(text, ranges);
  for (const seg of segs) {
    if (seg.match) {
      const mark = document.createElement("mark");
      mark.className = "gcs-mark";
      mark.textContent = seg.text;
      parent.appendChild(mark);
    } else {
      parent.appendChild(document.createTextNode(seg.text));
    }
  }
}
