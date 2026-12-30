// SPDX-License-Identifier: MIT
// Ports apps/p4/src/api/v1/web/code-colors.ts
// Code in colors, as the server tells them (internal/server/code_colors.go). Code shows plain until they come, and
// stays so in a language it doesn't know. The chat, Files and the docs viewer each bundle a copy of this file.

export interface CodeLanguage {
  readonly language?: string;
  /** A file's name or path, which tells the language. */
  readonly file?: string;
}

type Runs = readonly number[] | null;
interface Asking {
  apiFetch?<T>(path: string, opts?: RequestInit): Promise<T>;
}

const KINDS = ["", "comment", "keyword", "function", "type", "variable", "string", "number", "punctuation"];
/** The code whose colors are kept, so what is drawn again is in color at once. */
const KEPT_CHARS = 2_000_000;
/** Runs drawn in one part; of longer code only the parts that were on screen have colors. */
const PART_RUNS = 1000;

let shell: Asking | undefined;
const kept = new Map<string, Runs>();
const asked = new Map<string, Promise<Runs>>();
let keptChars = 0;
/** The coloring each element waits for: colors that come for an earlier one are too late. */
const showing = new WeakMap<Element, object>();

export function useCodeColors(from: Asking | undefined): void {
  shell = from?.apiFetch ? from : undefined;
}

function ask(key: string, code: string, of: CodeLanguage): Promise<Runs> {
  let answer = asked.get(key);
  if (!answer) {
    answer = shell!.apiFetch!<{ runs?: Runs }>("/api/code/colors", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ code, language: of.language, file: of.file }),
    }).then(({ runs }) => {
      kept.set(key, runs ?? null);
      keptChars += key.length;
      for (const old of kept.keys()) {
        if (keptChars <= KEPT_CHARS || old === key) break;
        kept.delete(old);
        keptChars -= old.length;
      }
      return runs ?? null;
    }).finally(() => asked.delete(key));
    asked.set(key, answer);
  }
  return answer;
}

type Piece = readonly [text: string, kind: number];

function drawn(pieces: readonly Piece[]): Node[] {
  return pieces.map(([text, kind]) => {
    if (!kind) return document.createTextNode(text);
    const span = document.createElement("span");
    span.className = `code-${KINDS[kind]}`;
    span.textContent = text;
    return span;
  });
}

function draw(el: Element, pieces: readonly Piece[]): void {
  if (pieces.length <= PART_RUNS || typeof IntersectionObserver === "undefined") return el.replaceChildren(...drawn(pieces));
  const parts = new Map<Element, readonly Piece[]>();
  for (let i = 0; i < pieces.length; i += PART_RUNS) {
    const part = document.createElement("span");
    const some = pieces.slice(i, i + PART_RUNS);
    part.textContent = some.map(([text]) => text).join("");
    parts.set(part, some);
  }
  el.replaceChildren(...parts.keys());
  drawOnScreen(parts);
}

/** Draws each element's pieces once it comes on screen. */
function drawOnScreen(parts: ReadonlyMap<Element, readonly Piece[]>): void {
  const seen = new IntersectionObserver((entries) => {
    for (const { isIntersecting, target } of entries) {
      if (!isIntersecting) continue;
      seen.unobserve(target);
      target.replaceChildren(...drawn(parts.get(target)!));
    }
  });
  for (const part of parts.keys()) seen.observe(part);
}

/** An element and the stretch of the code it shows. */
export interface CodePart {
  readonly el: Element;
  readonly from: number;
  readonly to: number;
}

function drawParts(parts: readonly CodePart[], code: string, runs: readonly number[]): void {
  const pieces = new Map<Element, readonly Piece[]>();
  let count = 0;
  let run = 0;
  let start = 0;
  for (const { el, from, to } of parts) {
    while (run < runs.length && start + runs[run]! <= from) {
      start += runs[run]!;
      run += 2;
    }
    const own: Piece[] = [];
    for (let i = run, at = start; i < runs.length && at < to; i += 2) {
      const end = at + runs[i]!;
      own.push([code.slice(Math.max(at, from), Math.min(end, to)), runs[i + 1]!]);
      at = end;
    }
    pieces.set(el, own);
    count += own.length;
  }
  if (parts.length > 1 && count > PART_RUNS && typeof IntersectionObserver !== "undefined") return drawOnScreen(pieces);
  for (const [el, own] of pieces) draw(el, own);
}

/** Colors `el`, which shows `code` from `from` to `to`: at once when its colors are known, else when they come. */
export function colorCode(el: Element, code: string, of: CodeLanguage, from = 0, to = code.length): void {
  colorParts([{ el, from, to }], code, of);
}

/** Colors elements that each show a part of `code`, in its order, as `colorCode` does one. */
export function colorParts(parts: readonly CodePart[], code: string, of: CodeLanguage): void {
  if (!parts.length) return;
  const name = of.language || of.file;
  if (!shell || !name || !code.trim()) return parts.forEach(({ el }) => leavePlain(el));
  const key = `${of.language ? "" : "/"}${name}\n${code}`;
  const turn = {};
  for (const { el } of parts) showing.set(el, turn);
  const show = (runs: Runs) => {
    if (runs) drawParts(parts.filter(({ el }) => showing.get(el) === turn), code, runs);
  };
  const now = kept.get(key);
  if (now !== undefined) show(now);
  else ask(key, code, of).then(show, () => {});
}

/** `el` shows something else now: colors still to come are not for it. */
export function leavePlain(el: Element): void {
  showing.delete(el);
}
