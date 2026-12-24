// SPDX-License-Identifier: MIT
// Markdown as upstream's parser (marked, GitHub's flavour) reads it, as data: the views draw it as nodes. Markup in the
// source stays text, but the tags of markdown_html.ts that a view asks for. The chat, Files and the docs viewer each
// bundle this file; a test keeps the copies equal.

import { closingOf, commentEnd, decodeReferences, DEEPEST_TAG, drawnTag, elementOf, htmlBlockEnd, isAsWritten, isBlockTag, isVoidTag, layOut, type LaidBlock, type MdAttrs, type MdHtml, type MdTag, tagAt, unlinked } from "./markdown_html.ts";
import { displayFormula, inlineFormula, type MathLayout } from "./markdown_math.ts";

export type MdInline =
  | { readonly kind: "text"; readonly text: string }
  | { readonly kind: "code"; readonly text: string }
  | { readonly kind: "break" }
  | { readonly kind: "math"; readonly tex: string; readonly layout: MathLayout }
  | { readonly kind: "strong" | "em" | "del"; readonly children: readonly MdInline[] }
  | { readonly kind: "link"; readonly href: string; readonly children: readonly MdInline[] }
  | { readonly kind: "image"; readonly href: string; readonly alt: string }
  | { readonly kind: "html"; readonly tag: string; readonly attrs: MdAttrs; readonly children: readonly MdInline[] };

/** Where a table's column puts its words. */
export type MdAlign = "start" | "center" | "end";

export interface MdItem {
  /** A task's box; undefined on an item that is no task. */
  readonly checked?: boolean;
  readonly blocks: readonly MdBlock[];
}

export type MdBlock =
  | { readonly kind: "code"; readonly lang: string; readonly code: string }
  | { readonly kind: "heading"; readonly level: number; readonly text: string }
  | { readonly kind: "blockquote"; readonly blocks: readonly MdBlock[] }
  | { readonly kind: "list"; readonly ordered: boolean; readonly start: number; readonly loose: boolean; readonly items: readonly MdItem[] }
  | { readonly kind: "table"; readonly align: readonly MdAlign[]; readonly headers: readonly string[]; readonly rows: readonly (readonly string[])[] }
  | { readonly kind: "hr" }
  | { readonly kind: "math"; readonly tex: string }
  | { readonly kind: "paragraph"; readonly text: string }
  | { readonly kind: "html"; readonly tag: string; readonly attrs: MdAttrs; readonly blocks: readonly MdBlock[] }
  /** Words of raw HTML among blocks, in no paragraph. */
  | { readonly kind: "run"; readonly nodes: readonly MdInline[] };

/** A block, the line it starts on, the line after it, and on a fence not closed yet what will close it. */
export interface PlacedBlock {
  readonly block: MdBlock;
  readonly start: number;
  readonly end: number;
  readonly fence?: { readonly indent: number; readonly closes: RegExp };
}

const FENCE = /^( {0,3})(`{3,}(?=[^`]*$)|~{3,})[ \t]*([^\s`]*)/;
const HEADING = /^ {0,3}(#{1,6})(?=[ \t]|$)(.*)$/;
const RULE = /^ {0,3}(?:(?:\*[ \t]*){3,}|(?:-[ \t]*){3,}|(?:_[ \t]*){3,})$/;
const UNDERLINE = /^ {0,3}(=+|-+)[ \t]*$/;
const QUOTE = /^ {0,3}> ?/;
const ITEM = /^( {0,3})([-*+]|\d{1,9}[.)])(?=[ \t]|$)/;
const TASK = /^\[([ xX])\][ \t]+(?=\S)/;
const COLUMNS = /^ {0,3}\|?[ \t]*:?-+:?[ \t]*(?:\|[ \t]*:?-+:?[ \t]*)*\|?[ \t]*$/;
/** Lists and quotes inside one another are read this deep; what is deeper is text. */
const DEEPEST = 32;
/** What stands before a line that only continues a paragraph: so far in, it can be nothing else. */
const LAZY = "    ";
/** Words, in any quotes and items: after a paragraph such a line leaves one open, whichever of them it is in. */
const WORDS = /^(?: {0,3}(?:>|[-+*]|\d{1,9}[.)]) )*\s*[A-Za-z][^|]*$/;
/**
 * How many lines a text may have read again to find out whether a paragraph goes on. Each container reads what is in
 * it again, so a few nested ones could take minutes; past this, a line that may go on does.
 */
const REREAD = 100_000;
let reread = 0;

const blank = (line: string | undefined): boolean => line === undefined || !/\S/.test(line);
const indentOf = (line: string): number => line.length - line.trimStart().length;

/** Tabs in a line's indentation as spaces, to the next stop of four. */
function untab(line: string): string {
  const lead = /^[ \t]*/.exec(line)![0];
  if (!lead.includes("\t")) return line;
  let wide = "";
  for (const char of lead) wide += char === "\t" ? " ".repeat(4 - (wide.length % 4)) : " ";
  return wide + line.slice(lead.length);
}

/** Whether `line` ends the paragraph before it. */
function interrupts(line: string, html: MdHtml | undefined): boolean {
  if (html === "github" && htmlBlockEnd(line, true)) return true;
  if (FENCE.test(line) || HEADING.test(line) || RULE.test(line) || QUOTE.test(line)) return true;
  const item = ITEM.exec(line);
  if (!item || blank(line.slice(item[0].length))) return false;
  return item[2]!.length === 1 || /^1[.)]$/.test(item[2]!);
}

function cellsOf(line: string): string[] {
  const cells: string[] = [];
  let cell = "";
  const row = line.trim().replace(/^\|/, "");
  for (let i = 0; i < row.length; i++) {
    if (row[i] === "\\" && row[i + 1] === "|") {
      cell += "|";
      i++;
    } else if (row[i] === "|") {
      cells.push(cell.trim());
      cell = "";
    } else cell += row[i];
  }
  if (cell.trim()) cells.push(cell.trim());
  return cells;
}

function isTable(lines: readonly string[], at: number): boolean {
  const columns = lines[at + 1];
  if (columns === undefined || !lines[at]!.includes("|") || !columns.includes("-") || !COLUMNS.test(columns)) return false;
  return cellsOf(lines[at]!).length === cellsOf(columns).length;
}

type Read = LaidBlock & Pick<PlacedBlock, "fence">;

export function parseBlocks(source: readonly string[], html?: MdHtml, depth = 0): PlacedBlock[] {
  if (depth === 0) reread = 0;
  const lines = source.map(untab);
  const out: Read[] = [];
  let laidOut = true;
  let i = 0;
  while (i < lines.length) {
    const line = lines[i]!;
    if (blank(line)) {
      i++;
      continue;
    }
    const start = i;
    const push = (block: Read["block"], end: number, fence?: PlacedBlock["fence"]) => {
      out.push(fence ? { block, start, end, fence } : { block, start, end });
      i = end;
    };

    const fence = FENCE.exec(line);
    if (fence) {
      const indent = fence[1]!.length;
      const closes = new RegExp(`^ {0,3}${fence[2]![0]}{${fence[2]!.length},}[ \\t]*$`);
      const code: string[] = [];
      let at = i + 1;
      while (at < lines.length && !closes.test(lines[at]!)) code.push(outdent(source[at++]!, indent));
      const block: MdBlock = { kind: "code", lang: fence[3]!, code: code.join("\n") };
      if (at < lines.length) push(block.lang === "math" ? { kind: "math", tex: block.code } : block, at + 1);
      else push(block, at, { indent, closes });
      continue;
    }
    if (indentOf(line) >= 4) {
      let at = i;
      let end = i;
      while (at < lines.length && (blank(lines[at]) || indentOf(lines[at]!) >= 4)) if (!blank(lines[at++])) end = at;
      push({ kind: "code", lang: "", code: lines.slice(i, end).map((each) => each.slice(4)).join("\n") }, end);
      continue;
    }
    const ends = html === "github" ? htmlBlockEnd(line, false) : null;
    if (ends) {
      let at = i;
      if (ends === "blank") while (at < lines.length && !blank(lines[at])) at++;
      else {
        while (at < lines.length && !ends.test(lines[at]!)) at++;
        at = Math.min(at + 1, lines.length);
      }
      laidOut = false;
      push({ kind: "raw", text: lines.slice(i, at).join("\n") }, at);
      continue;
    }
    const formula = displayFormula(lines, i);
    if (formula) {
      push({ kind: "math", tex: formula.tex }, formula.end);
      continue;
    }
    const heading = HEADING.exec(line);
    if (heading) {
      push({ kind: "heading", level: heading[1]!.length, text: heading[2]!.replace(/(^|[ \t])#+[ \t]*$/, "").trim() }, i + 1);
      continue;
    }
    if (RULE.test(line)) {
      push({ kind: "hr" }, i + 1);
      continue;
    }
    if (depth < DEEPEST && QUOTE.test(line)) {
      const inner: string[] = [];
      let at = i;
      let open = false; // known to end with a paragraph
      // A paragraph in the quote goes on over lines without the mark.
      for (; at < lines.length; at++) {
        const quoted = QUOTE.test(lines[at]!);
        if (quoted) inner.push(lines[at]!.replace(QUOTE, ""));
        else if (continues(inner, lines[at]!, html, depth, open)) inner.push(LAZY + lines[at]!.trimStart());
        else break;
        open = (open || !quoted) && WORDS.test(inner.at(-1)!);
      }
      push({ kind: "blockquote", blocks: parseBlocks(inner, html, depth + 1).map((each) => each.block) }, at);
      continue;
    }
    if (depth < DEEPEST && ITEM.test(line)) {
      const list = parseList(lines, i, html, depth);
      push(list.block, list.end);
      continue;
    }
    if (isTable(lines, i)) {
      const headers = cellsOf(line);
      const align = cellsOf(lines[i + 1]!).map((cell): MdAlign => (!cell.endsWith(":") ? "start" : cell.startsWith(":") ? "center" : "end"));
      const rows: string[][] = [];
      let at = i + 2;
      while (at < lines.length && !blank(lines[at]) && !interrupts(lines[at]!, html)) {
        const cells = cellsOf(lines[at++]!);
        rows.push(headers.map((_, column) => cells[column] ?? ""));
      }
      push({ kind: "table", align, headers, rows }, at);
      continue;
    }

    // The first line always belongs to the paragraph, so a line no other block took cannot stop the parse.
    let at = i + 1;
    let underline: RegExpExecArray | null = null;
    while (at < lines.length && !blank(lines[at])) {
      underline = UNDERLINE.exec(lines[at]!);
      if (underline || interrupts(lines[at]!, html) || isTable(lines, at) || displayFormula(lines, at)) break;
      at++;
    }
    const text = lines.slice(i, at).map((each) => each.trimStart()).join("\n").trimEnd();
    if (underline) push({ kind: "heading", level: underline[1]![0] === "=" ? 1 : 2, text }, at + 1);
    else push({ kind: "paragraph", text }, at);
  }
  return laidOut ? (out as PlacedBlock[]) : layOut(out, depth, parseRun);
}

const outdent = (line: string, indent: number): string => line.slice(Math.min(indent, indentOf(untab(line)), line.length));

/**
 * Whether `line`, without the mark of what `inner` is in, still belongs to the paragraph `inner` ends with. `open` says
 * that it is known to end with one.
 */
function continues(inner: readonly string[], line: string, html: MdHtml | undefined, depth: number, open: boolean): boolean {
  if (inner.length === 0 || blank(line) || blank(inner.at(-1)) || interrupts(line, html) || ITEM.test(line)) return false;
  reread += open ? 0 : inner.length;
  if (open || reread > REREAD) return true;
  let last = parseBlocks(inner, html, depth + 1).at(-1)?.block;
  while (last?.kind === "blockquote" || last?.kind === "list") {
    last = last.kind === "list" ? last.items.at(-1)?.blocks.at(-1) : last.blocks.at(-1);
  }
  return last?.kind === "paragraph";
}

function parseList(lines: readonly string[], from: number, html: MdHtml | undefined, depth: number): { block: MdBlock; end: number } {
  const first = ITEM.exec(lines[from]!)!;
  const mark = first[2]!.at(-1)!;
  const ordered = first[2]!.length > 1;
  const items: MdItem[] = [];
  let loose = false;
  let at = from;
  let end = from;
  while (at < lines.length) {
    const found = ITEM.exec(lines[at]!);
    if (!found || found[2]!.at(-1) !== mark || found[2]!.length > 1 !== ordered || RULE.test(lines[at]!)) break;
    if (at > end) loose = true;
    const rest = lines[at]!.slice(found[0].length);
    const gap = blank(rest) ? 1 : indentOf(untab(" ".repeat(found[0].length % 4) + rest)) - (found[0].length % 4);
    // More than four spaces after the mark are the item's own: code.
    const width = found[0].length + (gap > 4 ? 1 : gap);
    const inner = [blank(rest) ? "" : " ".repeat(found[0].length + gap - width) + rest.trimStart()];
    at++;
    end = at;
    let open = false;
    while (at < lines.length) {
      const line = lines[at]!;
      if (blank(line)) {
        // An item that starts with an empty line has nothing after it.
        if (inner.length === 1 && !inner[0]) break;
        inner.push("");
        at++;
        continue;
      }
      const own = indentOf(line) >= width;
      if (own) inner.push(line.slice(width));
      else if (at === end && continues(inner, line, html, depth, open)) inner.push(LAZY + line.trimStart());
      else break;
      open = (open || !own) && WORDS.test(inner.at(-1)!);
      at++;
      end = at;
    }
    inner.length -= at - end;
    while (at < lines.length && blank(lines[at])) at++;
    const task = TASK.exec(inner[0]!);
    if (task) inner[0] = inner[0]!.slice(task[0].length);
    const blocks = parseBlocks(inner, html, depth + 1);
    if (blocks.some((block, k) => k > 0 && block.start > blocks[k - 1]!.end)) loose = true;
    items.push({ ...(task && { checked: task[1] !== " " }), blocks: blocks.map((each) => each.block) });
  }
  return { block: { kind: "list", ordered, start: ordered ? Number.parseInt(first[2]!, 10) : 1, loose, items }, end };
}

/** The blocks of a whole text. */
export function parseMarkdownBlocks(text: string, html?: MdHtml): MdBlock[] {
  return parseBlocks(text.replace(/\r\n?/g, "\n").split("\n"), html).map((each) => each.block);
}

interface Mark {
  readonly char: string;
  /** How long the run was, and what is left of it. */
  readonly length: number;
  left: number;
  readonly opens: boolean;
  readonly closes: boolean;
}
type Piece = { readonly node: MdInline } | { readonly tag: MdTag; readonly raw: string } | { readonly mark: Mark } | { readonly bracket: { readonly image: boolean; readonly at: number } };

const SPECIAL = /[\\`*_~[\]!<&$\n]|https?:\/\//g;
/** What is read in raw HTML, which holds no Markdown. */
const MARKUP = /[<&]/g;
const REFERENCE = /&(?:#\d{1,7}|#[xX][0-9a-fA-F]{1,6}|[A-Za-z][A-Za-z0-9]{1,31});/y;
const PUNCTUATION = /[\p{P}\p{S}]/u;
const DESTINATION = /\(\s*(?:<([^<>\n]*)>|((?:[^\s()\\]|\\.|\((?:[^\s()\\]|\\.)*\))*))(?:\s+(?:"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'))?\s*\)/y;
const ESCAPED = /\\([!-/:-@[-`{-~])/g;

const textOf = (piece: Piece): MdInline =>
  "node" in piece
    ? piece.node
    : "tag" in piece
    ? { kind: "text", text: piece.raw }
    : { kind: "text", text: "mark" in piece ? piece.mark.char.repeat(piece.mark.left) : piece.bracket.image ? "![" : "[" };

/** The pieces as nodes, words beside words joined. */
function joined(pieces: readonly Piece[]): MdInline[] {
  const out: MdInline[] = [];
  for (const piece of pieces) {
    const node = textOf(piece);
    const last = out.at(-1);
    if (node.kind !== "text") out.push(node);
    else if (last?.kind === "text") out[out.length - 1] = { kind: "text", text: last.text + node.text };
    else if (node.text) out.push(node);
  }
  return out;
}

/** Pairs the marks of emphasis, as CommonMark's "process emphasis" does. */
function emphasis(pieces: Piece[]): MdInline[] {
  const bottoms = new Map<string, number>();
  for (let i = 0; i < pieces.length; i++) {
    const closer = pieces[i]!;
    if (!("mark" in closer) || !closer.mark.closes) continue;
    const { mark } = closer;
    while (mark.left > 0) {
      const key = `${mark.char}${mark.opens}${mark.length % 3}${mark.char === "~" ? mark.length : ""}`;
      let j = i - 1;
      for (const bottom = bottoms.get(key) ?? 0; j >= bottom; j--) {
        const opener = pieces[j]!;
        if (!("mark" in opener) || opener.mark.char !== mark.char || !opener.mark.opens || opener.mark.left === 0) continue;
        if (mark.char === "~" ? opener.mark.length === mark.length : !((opener.mark.closes || mark.opens)
          && (opener.mark.length + mark.length) % 3 === 0 && (opener.mark.length % 3 !== 0 || mark.length % 3 !== 0))) break;
      }
      if (j < (bottoms.get(key) ?? 0)) {
        bottoms.set(key, i);
        break;
      }
      const opener = (pieces[j] as { mark: Mark }).mark;
      const used = mark.char === "~" ? mark.length : opener.left > 1 && mark.left > 1 ? 2 : 1;
      const children = joined(pieces.slice(j + 1, i));
      opener.left -= used;
      mark.left -= used;
      const node: MdInline = { kind: mark.char === "~" ? "del" : used === 2 ? "strong" : "em", children };
      pieces.splice(j + 1, i - j - 1, { node });
      i = j + 2;
    }
  }
  return joined(pieces);
}

/** `pieces` with what the tags left open in them hold; `formatting` leaves such a tag its words. */
function closed(pieces: Piece[], html: MdHtml | undefined): MdInline[] {
  if (html === "github") {
    for (let at = pieces.length - 1; at >= 0; at--) {
      const piece = pieces[at]!;
      if ("tag" in piece) pieces.push(...elementOf(piece.tag, emphasis(pieces.splice(at).slice(1))).map((node) => ({ node })));
    }
  }
  return emphasis(pieces);
}

/** The words and tags of raw HTML, in which nothing is Markdown and a line's end is a space. */
export const parseRun = (text: string): MdInline[] => parseWords(text.replace(/\s+/g, " "), "github", MARKUP);

export const parseInline = (text: string, html?: MdHtml): MdInline[] => parseWords(text, html, SPECIAL);

function parseWords(text: string, html: MdHtml | undefined, special: RegExp): MdInline[] {
  const pieces: Piece[] = [];
  const brackets: number[] = [];
  /** The tags open here, each the index of its piece, and how many more are words for being too deep. */
  const opened: number[] = [];
  let deeper = 0;
  /** What was looked for in vain, to the end of the text. */
  const missing = new Set<string>();
  let plain = 0;
  let i = 0;
  const words = (to: number) => {
    if (to > plain) pieces.push({ node: { kind: "text", text: text.slice(plain, to) } });
  };
  const add = (piece: Piece, to: number) => {
    words(i);
    pieces.push(piece);
    plain = i = to;
  };
  /** Reads the tag, the comment or the element that is code at `i`; what isn't drawn is words, or in `github` gone. */
  const markup = (html: MdHtml) => {
    const github = html === "github";
    const drop = (to: number) => {
      if (github) words(i);
      if (github) plain = to;
      i = to;
    };
    const comment = github && !missing.has("comment") ? commentEnd(text, i) : undefined;
    if (comment === -1) missing.add("comment");
    if (comment !== undefined && comment > 0) return drop(comment);
    const found = tagAt(text, i);
    if (!found) return void i++;
    const { name, raw } = found;
    const end = i + raw.length;
    if (github && !found.closing && isAsWritten(name)) {
      const to = closingOf(text, end, name)?.end ?? text.length;
      return add({ node: { kind: "text", text: text.slice(i, to) } }, to);
    }
    const tag = drawnTag(found, html);
    if (!tag || isBlockTag(name)) return drop(end);
    if (name === "code" && !tag.closing) {
      const close = missing.has("code") ? undefined : closingOf(text, end, "code");
      if (!close) missing.add("code");
      if (!close && !github) return void (i = end);
      return add({ node: { kind: "code", text: decodeReferences(text.slice(end, close?.start)).replaceAll("\n", " ") } }, close?.end ?? text.length);
    }
    const node = (nodes: readonly MdInline[], to: number) => {
      words(i);
      for (const each of nodes) pieces.push({ node: each });
      plain = i = to;
    };
    if (isVoidTag(name)) return tag.closing && name !== "br" ? drop(end) : node(elementOf(tag, []), end);
    if (!tag.closing) {
      if (deeper > 0 || opened.length >= DEEPEST_TAG) {
        deeper++;
        i = end;
        return;
      }
      words(i);
      opened.push(pieces.length);
      pieces.push({ tag, raw });
      plain = i = end;
      return;
    }
    if (deeper > 0) {
      deeper--;
      i = end;
      return;
    }
    const nameAt = (at: number) => (pieces[opened[at]!] as { tag: MdTag }).tag.name;
    let at = opened.length - 1;
    while (github && at >= 0 && nameAt(at) !== name) at--;
    if (at < 0 || nameAt(at) !== name) return drop(end);
    words(i);
    const from = opened[at]!;
    opened.length = at;
    while (brackets.length > 0 && brackets.at(-1)! > from) brackets.pop();
    const [open, ...inner] = pieces.splice(from);
    for (const each of elementOf((open as { tag: MdTag }).tag, closed(inner, html))) pieces.push({ node: each });
    plain = i = end;
  };
  while (true) {
    special.lastIndex = i;
    const found = special.exec(text);
    if (!found) break;
    i = found.index;
    const char = text[i]!;
    const maths = html && special === SPECIAL && (char === "$" || char === "\\") ? inlineFormula(text, i) : undefined;
    if (found[0].length > 1) {
      const url = /^https?:\/\/[^\s<]+/.exec(text.slice(i))?.[0];
      const href = url && trimUrl(url);
      if (href && href.length > found[0].length && !/[\p{L}\p{N}_]/u.test(text[i - 1] ?? "")) add({ node: { kind: "link", href, children: [{ kind: "text", text: href }] } }, i + href.length);
      else i += found[0].length;
    } else if (maths) {
      add({ node: { kind: "math", tex: maths.tex, layout: maths.layout } }, maths.end);
    } else if (char === "$") {
      while (text[i] === "$") i++;
    } else if (char === "\\") {
      const next = text[i + 1];
      if (next === "\n") add({ node: { kind: "break" } }, i + 2);
      else if (next !== undefined && /[!-/:-@[-`{-~]/.test(next)) add({ node: { kind: "text", text: next } }, i + 2);
      else i++;
    } else if (char === "\n") {
      const spaces = /[ ]*$/.exec(text.slice(plain, i))![0].length;
      words(i - spaces);
      pieces.push({ node: spaces > 1 ? { kind: "break" } : { kind: "text", text: "\n" } });
      plain = i = i + 1;
    } else if (char === "`") {
      const run = /^`+/.exec(text.slice(i))![0];
      let close = i + run.length;
      for (; close < text.length; close++) {
        if (text[close] !== "`") continue;
        const from = close;
        while (text[close] === "`") close++;
        if (close - from === run.length) {
          close = from;
          break;
        }
      }
      if (close >= text.length) i += run.length;
      else {
        const code = text.slice(i + run.length, close).replaceAll("\n", " ");
        const padded = code.length > 2 && code.startsWith(" ") && code.endsWith(" ") && !blank(code);
        add({ node: { kind: "code", text: padded ? code.slice(1, -1) : code } }, close + run.length);
      }
    } else if (char === "<") {
      const auto = /^<(https?:\/\/[^\s<>]*)>/i.exec(text.slice(i));
      if (auto) add({ node: { kind: "link", href: auto[1]!, children: [{ kind: "text", text: auto[1]! }] } }, i + auto[0].length);
      else if (html) markup(html);
      else i++;
    } else if (char === "&") {
      REFERENCE.lastIndex = i;
      const reference = html && REFERENCE.exec(text)?.[0];
      const named = reference && decodeReferences(reference);
      if (reference && named !== reference) add({ node: { kind: "text", text: named! } }, i + reference.length);
      else i++;
    } else if (char === "[" || (char === "!" && text[i + 1] === "[")) {
      const image = char === "!";
      words(i);
      plain = i;
      brackets.push(pieces.length);
      add({ bracket: { image, at: i } }, i + (image ? 2 : 1));
    } else if (char === "]") {
      const open = brackets.pop();
      DESTINATION.lastIndex = i + 1;
      const to = open === undefined ? null : DESTINATION.exec(text);
      if (open === undefined || !to) {
        i++;
        continue;
      }
      words(i);
      const { image } = (pieces[open] as { bracket: { image: boolean } }).bracket;
      while (opened.length > 0 && opened.at(-1)! > open) opened.pop();
      const inner = closed(pieces.splice(open).slice(1), html);
      const children = image ? inner : unlinked(inner);
      const href = decodeReferences((to[1] ?? to[2] ?? "").replace(ESCAPED, "$1"));
      pieces.push({ node: image ? { kind: "image", href, alt: plainText(children) } : { kind: "link", href, children } });
      // A link holds no other link: the brackets around it are words.
      if (!image) for (let at = brackets.length - 1; at >= 0; at--) if (!(pieces[brackets[at]!] as { bracket: { image: boolean } }).bracket.image) brackets.splice(at, 1);
      plain = i = i + 1 + to[0].length;
    } else if (char === "!") {
      i++;
    } else {
      let end = i;
      while (text[end] === char) end++;
      const before = text[i - 1] ?? " ";
      const after = text[end] ?? " ";
      const spaceBefore = /\s/.test(before), spaceAfter = /\s/.test(after);
      const pointBefore = PUNCTUATION.test(before), pointAfter = PUNCTUATION.test(after);
      const left = !spaceAfter && (!pointAfter || spaceBefore || pointBefore);
      const right = !spaceBefore && (!pointBefore || spaceAfter || pointAfter);
      const length = end - i;
      if (char === "~" && length > 2) i = end;
      else {
        add({ mark: {
          char, length, left: length,
          opens: char === "_" ? left && (!right || pointBefore) : left,
          closes: char === "_" ? right && (!left || pointAfter) : right,
        } }, end);
      }
    }
  }
  i = text.length;
  words(i);
  return closed(pieces, html);
}

/** A bare address without the punctuation of the sentence it stands in. */
function trimUrl(url: string): string {
  let href = url;
  while (true) {
    const next = href.replace(/[?!.,:;*_~'"]+$/, "");
    const trimmed = next.endsWith(")") && next.split(")").length > next.split("(").length ? next.slice(0, -1) : next;
    if (trimmed === href) return href;
    href = trimmed;
  }
}

export function plainText(nodes: readonly MdInline[]): string {
  return nodes.map((node) => {
    if (node.kind === "text" || node.kind === "code") return node.text;
    if (node.kind === "break") return "\n";
    if (node.kind === "math") return node.tex;
    return node.kind === "image" ? node.alt : plainText(node.children);
  }).join("");
}

/** How a table's column gives way, as upstream's Markdown: one that fits its line (24 characters for the first column,
 * which names the rows, 16 for the others) keeps it; a wider one wraps, its lines no shorter than that. */
export function columnMeasure(column: number, width: number): string {
  const line = column === 0 ? 24 : 16;
  return width <= line ? "nowrap" : String(line);
}
