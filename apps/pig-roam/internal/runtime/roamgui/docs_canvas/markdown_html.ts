// SPDX-License-Identifier: MIT
// The raw HTML a Markdown text may hold, as upstream's parser (elanor-markdown's `html.ts` and `flow.ts`) reads it: a
// closed list of tags and of attributes, as data. Nothing outside it reaches a view, which draws the data as nodes.
// The chat, Files and the docs viewer each bundle this file; a test keeps the copies equal.

import type { MdBlock, MdInline } from "./markdown_blocks.ts";

/**
 * Which raw HTML is drawn. `formatting`: the tags that only dress words, every other one words as written (a document).
 * `github`: what GitHub draws in a README, every other tag gone and its words kept (an answer). Without either, all of
 * it is words.
 */
export type MdHtml = "formatting" | "github";

/** The attributes an element keeps, checked. */
export type MdAttrs = Readonly<Record<string, string>>;

export interface MdTag {
  readonly name: string;
  readonly closing: boolean;
  readonly attrs: MdAttrs;
}

const set = (words: string): ReadonlySet<string> => new Set(words.split(" "));
const FORMATTING = set("b strong i em s del kbd sub sup u mark small code br");
const INLINE = set("a img picture source b strong i em s strike del kbd sub sup u mark small code br abbr bdo cite dfn ins q rp rt ruby samp span time tt var wbr");
const BLOCK = set("blockquote caption dd details div dl dt figcaption figure h1 h2 h3 h4 h5 h6 hr li ol p pre summary table tbody td tfoot th thead tr ul");
const VOID = set("br hr img source wbr");
const TABLE_PART = set("caption thead tbody tfoot tr td th");
/** Where only a table's parts go. */
const TABLE_ONLY = set("table thead tbody tfoot tr");
/** What a browser reads as text, or as another document: shown as written, to its closing tag. */
const AS_WRITTEN = set("script style iframe textarea title xmp plaintext noembed noframes noscript template svg math");
/** How deep tags stand in one another; a deeper one is words. */
export const DEEPEST_TAG = 32;

const isHeading = (name: string | undefined): boolean => /^h[1-6]$/.test(name ?? "");
export const isBlockTag = (name: string): boolean => BLOCK.has(name);
export const isVoidTag = (name: string): boolean => VOID.has(name);
export const isAsWritten = (name: string): boolean => AS_WRITTEN.has(name);

const OPEN = /<([A-Za-z][A-Za-z0-9-]*)((?:\s+[A-Za-z_:][\w.:-]*(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s"'=<>`]+))?)*)\s*\/?>/y;
const CLOSE = /<\/([A-Za-z][A-Za-z0-9-]*)\s*>/y;
const ATTRIBUTE = /([A-Za-z_:][\w.:-]*)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>`]+)))?/g;

/** The whole tag at `at`: its source, its name, and what stands in it after the name. */
export function tagAt(text: string, at: number): { readonly raw: string; readonly name: string; readonly closing: boolean; readonly list: string } | undefined {
  const closing = text[at + 1] === "/";
  const pattern = closing ? CLOSE : OPEN;
  pattern.lastIndex = at;
  const found = pattern.exec(text);
  return found ? { raw: found[0], name: found[1]!.toLowerCase(), closing, list: found[2] ?? "" } : undefined;
}

const oneOf = (...values: string[]) => (value: string) => {
  const lower = value.trim().toLowerCase();
  return values.includes(lower) ? lower : undefined;
};
const number = (most: number) => (value: string) => {
  const read = /^\s*(\d{1,9})/.exec(value)?.[1];
  return read === undefined ? undefined : String(Math.min(Number(read), most));
};
const words = (value: string) => value;
type Check = (value: string) => string | undefined;
const EVERYWHERE: Readonly<Record<string, Check>> = {
  title: words,
  lang: (value) => (/^[A-Za-z0-9-]{1,35}$/.test(value) ? value : undefined),
  dir: oneOf("ltr", "rtl", "auto"),
};
const ALIGN = { align: oneOf("center", "right") };
const CELL = { ...ALIGN, colspan: number(1000), rowspan: number(1000), scope: oneOf("row", "col", "rowgroup", "colgroup") };
const DATED = { datetime: words };
/** What else each tag keeps. An address is checked again by the view, by the rule for every link of the text. */
const KEPT: Readonly<Record<string, Readonly<Record<string, Check>>>> = {
  a: { href: words },
  img: { src: words, alt: words },
  details: { open: () => "" },
  ol: { start: number(999_999_999) },
  li: { value: number(999_999_999) },
  td: CELL,
  th: CELL,
  p: ALIGN,
  div: ALIGN,
  h1: ALIGN,
  h2: ALIGN,
  h3: ALIGN,
  h4: ALIGN,
  h5: ALIGN,
  h6: ALIGN,
  time: DATED,
  ins: DATED,
};

/** The tag as `html` draws it, or undefined: it isn't drawn. */
export function drawnTag(found: { readonly name: string; readonly closing: boolean; readonly list: string }, html: MdHtml): MdTag | undefined {
  const { name, closing } = found;
  if (html === "formatting" ? !FORMATTING.has(name) : !INLINE.has(name) && !BLOCK.has(name)) return undefined;
  const attrs: Record<string, string> = {};
  if (closing) return { name, closing, attrs };
  const own = Object.hasOwn(KEPT, name) ? KEPT[name]! : {};
  const seen = new Set<string>();
  for (const [, key, double, single, bare] of found.list.matchAll(ATTRIBUTE)) {
    const attr = key!.toLowerCase();
    // A browser keeps an attribute's first value.
    if (seen.has(attr)) continue;
    seen.add(attr);
    const check = Object.hasOwn(own, attr) ? own[attr] : Object.hasOwn(EVERYWHERE, attr) ? EVERYWHERE[attr] : undefined;
    const value = check?.(decodeReferences(double ?? single ?? bare ?? ""));
    if (value !== undefined) attrs[attr] = value;
  }
  return { name, closing, attrs };
}

/** Where the closing tag of `name` in `text` starts and ends, from `from` on; undefined when it stays open. */
export function closingOf(text: string, from: number, name: string): { readonly start: number; readonly end: number } | undefined {
  for (let at = text.indexOf("</", from); at >= 0; at = text.indexOf("</", at + 2)) {
    const tag = tagAt(text, at);
    if (tag?.name === name) return { start: at, end: at + tag.raw.length };
  }
  return undefined;
}

const COMMENTS = [["<!--", "-->"], ["<?", "?>"], ["<![CDATA[", "]]>"]] as const;

/** Where the comment (or the like) at `at` ends; -1 when it stays open, undefined when there is none. */
export function commentEnd(text: string, at: number): number | undefined {
  // `<!-->` and `<!--->` are whole comments.
  for (const whole of ["<!-->", "<!--->"]) if (text.startsWith(whole, at)) return at + whole.length;
  for (const [opening, closing] of COMMENTS) {
    if (!text.startsWith(opening, at)) continue;
    const end = text.indexOf(closing, at + opening.length);
    return end < 0 ? -1 : end + closing.length;
  }
  if (!/^<![A-Za-z]/.test(text.slice(at, at + 3))) return undefined;
  const end = text.indexOf(">", at);
  return end < 0 ? -1 : end + 1;
}

// HTML 4's names of characters, each with its number.
const NAMES = "AElig 198 Aacute 193 Acirc 194 Agrave 192 Alpha 913 Aring 197 Atilde 195 Auml 196 Beta 914 Ccedil 199 Chi 935 Dagger 8225 Delta 916 ETH 208 Eacute 201 Ecirc 202 Egrave 200 Epsilon 917 Eta 919 Euml 203 Gamma 915 Iacute 205 Icirc 206 Igrave 204 Iota 921 Iuml 207 Kappa 922 Lambda 923 Mu 924 Ntilde 209 Nu 925 OElig 338 Oacute 211 Ocirc 212 Ograve 210 Omega 937 Omicron 927 Oslash 216 Otilde 213 Ouml 214 Phi 934 Pi 928 Prime 8243 Psi 936 Rho 929 Scaron 352 Sigma 931 THORN 222 Tau 932 Theta 920 Uacute 218 Ucirc 219 Ugrave 217 Upsilon 933 Uuml 220 Xi 926 Yacute 221 Yuml 376 Zeta 918 aacute 225 acirc 226 acute 180 aelig 230 agrave 224 alefsym 8501 alpha 945 amp 38 and 8743 ang 8736 aring 229 asymp 8776 atilde 227 auml 228 bdquo 8222 beta 946 brvbar 166 bull 8226 cap 8745 ccedil 231 cedil 184 cent 162 chi 967 circ 710 clubs 9827 cong 8773 copy 169 crarr 8629 cup 8746 curren 164 dArr 8659 dagger 8224 darr 8595 deg 176 delta 948 diams 9830 divide 247 eacute 233 ecirc 234 egrave 232 empty 8709 emsp 8195 ensp 8194 epsilon 949 equiv 8801 eta 951 eth 240 euml 235 euro 8364 exist 8707 fnof 402 forall 8704 frac12 189 frac14 188 frac34 190 frasl 8260 gamma 947 ge 8805 gt 62 hArr 8660 harr 8596 hearts 9829 hellip 8230 iacute 237 icirc 238 iexcl 161 igrave 236 image 8465 infin 8734 int 8747 iota 953 iquest 191 isin 8712 iuml 239 kappa 954 lArr 8656 lambda 955 lang 9001 laquo 171 larr 8592 lceil 8968 ldquo 8220 le 8804 lfloor 8970 lowast 8727 loz 9674 lrm 8206 lsaquo 8249 lsquo 8216 lt 60 macr 175 mdash 8212 micro 181 middot 183 minus 8722 mu 956 nabla 8711 nbsp 160 ndash 8211 ne 8800 ni 8715 not 172 notin 8713 nsub 8836 ntilde 241 nu 957 oacute 243 ocirc 244 oelig 339 ograve 242 oline 8254 omega 969 omicron 959 oplus 8853 or 8744 ordf 170 ordm 186 oslash 248 otilde 245 otimes 8855 ouml 246 para 182 part 8706 permil 8240 perp 8869 phi 966 pi 960 piv 982 plusmn 177 pound 163 prime 8242 prod 8719 prop 8733 psi 968 quot 34 rArr 8658 radic 8730 rang 9002 raquo 187 rarr 8594 rceil 8969 rdquo 8221 real 8476 reg 174 rfloor 8971 rho 961 rlm 8207 rsaquo 8250 rsquo 8217 sbquo 8218 scaron 353 sdot 8901 sect 167 shy 173 sigma 963 sigmaf 962 sim 8764 spades 9824 sub 8834 sube 8838 sum 8721 sup 8835 sup1 185 sup2 178 sup3 179 supe 8839 szlig 223 tau 964 there4 8756 theta 952 thetasym 977 thinsp 8201 thorn 254 tilde 732 times 215 trade 8482 uArr 8657 uacute 250 uarr 8593 ucirc 251 ugrave 249 uml 168 upsih 978 upsilon 965 uuml 252 weierp 8472 xi 958 yacute 253 yen 165 yuml 255 zeta 950 zwj 8205 zwnj 8204 apos 39";
let named: Map<string, string> | undefined;

/** `text` with its character references (`&amp;`, `&#35;`, `&#x22;`) as the characters they name. */
export function decodeReferences(text: string): string {
  if (!text.includes("&")) return text;
  return text.replace(/&(?:#(\d{1,7})|#[xX]([0-9a-fA-F]{1,6})|([A-Za-z][A-Za-z0-9]{1,31}));/g, (raw, decimal, hex, name) => {
    if (name !== undefined) {
      if (!named) {
        named = new Map();
        const list = NAMES.split(" ");
        for (let i = 0; i < list.length; i += 2) named.set(list[i]!, String.fromCodePoint(Number(list[i + 1])));
      }
      return named.get(name) ?? raw;
    }
    const code = decimal === undefined ? Number.parseInt(hex, 16) : Number(decimal);
    return code === 0 || code > 0x10ffff || (code >= 0xd800 && code <= 0xdfff) ? "\uFFFD" : String.fromCodePoint(code);
  });
}

/** What ends the block of raw HTML that starts with `line`: a pattern in a line of it, or an empty line; null: none starts. */
export function htmlBlockEnd(line: string, interrupting: boolean): RegExp | "blank" | null {
  const at = /^ {0,3}<(?=[A-Za-z/!?])/.exec(line);
  if (!at) return null;
  const start = line.slice(at[0].length - 1);
  if (/^<(?:script|pre|style|textarea)(?=[\s>]|$)/i.test(start)) return /<\/(?:script|pre|style|textarea)>/i;
  if (start.startsWith("<!--")) return /-->/;
  if (start.startsWith("<?")) return /\?>/;
  if (start.startsWith("<![CDATA[")) return /\]\]>/;
  if (/^<![A-Za-z]/.test(start)) return />/;
  if (BLOCKS.test(start)) return "blank";
  if (interrupting) return null;
  const tag = tagAt(start, 0);
  return tag && start.slice(tag.raw.length).trim() === "" ? "blank" : null;
}
const BLOCKS = /^<\/?(?:address|article|aside|base|basefont|blockquote|body|caption|center|col|colgroup|dd|details|dialog|dir|div|dl|dt|fieldset|figcaption|figure|footer|form|frame|frameset|h[1-6]|head|header|hr|html|iframe|legend|li|link|main|menu|menuitem|meta|nav|noframes|ol|optgroup|option|p|param|search|section|summary|table|tbody|td|tfoot|th|thead|title|tr|track|ul)(?=\s|\/?>|$)/i;

/** A block of a text before its elements are laid out: `raw` is a block of raw HTML. */
export interface LaidBlock {
  readonly block: MdBlock | { readonly kind: "raw"; readonly text: string };
  readonly start: number;
  readonly end: number;
}

interface Frame {
  readonly tag: string;
  readonly attrs: MdAttrs;
  readonly into: MdBlock[];
}

/** `nodes` with the words of their links and pictures in place of them. */
export const unlinked = (nodes: readonly MdInline[]): MdInline[] =>
  nodes.flatMap((node): MdInline[] => {
    if (node.kind === "link") return unlinked(node.children);
    if (node.kind === "image") return [{ kind: "text", text: node.alt }];
    return "children" in node ? [{ ...node, children: unlinked(node.children) }] : [node];
  });

/** What the tag draws around `children`: Markdown's own node where there is one. A link holds no other. */
export function elementOf({ name, attrs }: MdTag, children: readonly MdInline[]): readonly MdInline[] {
  switch (name) {
    case "br":
      return [{ kind: "break" }];
    case "b":
    case "strong":
      return [{ kind: "strong", children }];
    case "i":
    case "em":
      return [{ kind: "em", children }];
    case "s":
    case "strike":
    case "del":
      return [{ kind: "del", children }];
    case "a":
      return attrs.href ? [{ kind: "link", href: attrs.href, children: unlinked(children) }] : children;
    case "img":
      return attrs.src ? [{ kind: "image", href: attrs.src, alt: attrs.alt ?? "" }] : [{ kind: "text", text: attrs.alt ?? "" }];
    case "picture":
      return children;
    case "source":
      return [];
    default:
      return [{ kind: "html", tag: name, attrs, children }];
  }
}

/**
 * The blocks with the elements their raw HTML opens and closes: an element holds what stands between its tags, blocks
 * of Markdown too, and one left open the rest. Tags close one another as in a browser, as far as these tags do; what a
 * browser moves out of a table stands before it here too. `runOf` reads the words and tags within a block's line.
 */
export function layOut<Placed extends LaidBlock>(placed: readonly Placed[], depth: number, runOf: (source: string) => readonly MdInline[]): Array<Omit<Placed, "block"> & { block: MdBlock }> {
  const out: Array<Omit<Placed, "block"> & { block: MdBlock }> = [];
  const open: Frame[] = [];
  let deeper = 0;
  let from: Placed;

  const top = () => open.at(-1)?.tag;
  const tableAt = () => open.map((frame) => frame.tag).lastIndexOf("table");
  const add = (block: MdBlock, part = false) => {
    const table = TABLE_ONLY.has(top() ?? "") && !part ? tableAt() : -1;
    if (table > 0) open[table - 1]!.into.splice(-1, 0, block);
    else if (table === 0) out.splice(-1, 0, { ...from, block });
    else if (open.length > 0) open.at(-1)!.into.push(block);
    else out.push({ ...from, block });
  };
  const push = (tag: string, attrs: MdAttrs = {}) => {
    const into: MdBlock[] = [];
    add({ kind: "html", tag, attrs, blocks: into }, TABLE_PART.has(tag));
    if (!VOID.has(tag)) open.push({ tag, attrs, into });
  };
  const closeTo = (count: number) => {
    open.length = Math.min(open.length, count);
  };
  const openTag = ({ name, attrs }: MdTag) => {
    if (TABLE_PART.has(name)) {
      const table = tableAt();
      if (table < 0) return;
      const keep = name === "tr" ? ["thead", "tbody", "tfoot"] : name === "td" || name === "th" ? ["tr", "thead", "tbody", "tfoot"] : [];
      let at = open.length;
      while (at > table + 1 && !keep.includes(open[at - 1]!.tag)) at--;
      closeTo(at);
      if (keep.length > 0 && top() === "table") push("tbody");
      if (keep.length === 4 && top() !== "tr") push("tr");
      return push(name, attrs);
    }
    if (top() === "p" || (isHeading(name) && isHeading(top()))) closeTo(open.length - 1);
    if (name === "table" && TABLE_ONLY.has(top() ?? "")) closeTo(tableAt());
    const item = name === "li" ? ["li"] : name === "dd" || name === "dt" ? ["dd", "dt"] : [];
    if (item.length > 0) {
      let at = open.length - 1;
      while (at >= 0 && (open[at]!.tag === "div" || open[at]!.tag === "p")) at--;
      if (at >= 0 && item.includes(open[at]!.tag)) closeTo(at);
    }
    push(name, attrs);
  };
  /** Which open element `</name>` closes, or -1: its own, up to a table or a cell. */
  const closable = (name: string): number => {
    const ofTable = name === "table" || TABLE_PART.has(name);
    for (let at = open.length - 1; at >= 0; at--) {
      const { tag } = open[at]!;
      if (isHeading(name) ? isHeading(tag) : tag === name) return at;
      if (ofTable ? tag === "table" : tag === "table" || tag === "td" || tag === "th" || tag === "caption") return -1;
      if (name === "li" && (tag === "ul" || tag === "ol")) return -1;
    }
    return -1;
  };

  /** Reads a block of raw HTML: its block tags lay out, the words and tags between them are a run. */
  const read = (raw: string) => {
    let run = 0;
    let seek = 0;
    let words = "";
    const endRun = () => {
      const read = words.trim() ? runOf(words.trim()) : [];
      // What a summary says is pressed to open its details, so nothing in it is a link.
      const nodes = open.some((frame) => frame.tag === "summary") ? unlinked(read) : read;
      words = "";
      if (nodes.length === 0) return;
      const run: MdBlock = { kind: "run", nodes };
      // In no element, words are a paragraph.
      add(open.length === 0 || (TABLE_ONLY.has(top()!) && tableAt() === 0) ? { kind: "html", tag: "p", attrs: {}, blocks: [run] } : run);
    };
    const skip = (at: number, to: number) => {
      words += raw.slice(run, at);
      run = to;
    };
    for (let at = raw.indexOf("<"); at >= 0; at = raw.indexOf("<", Math.max(at + 1, run, seek))) {
      const comment = commentEnd(raw, at);
      if (comment !== undefined) {
        skip(at, comment < 0 ? raw.length : comment);
        if (comment >= 0) continue;
        // It holds the rest of the text, and is read again as that grows.
        endRun();
        add({ kind: "run", nodes: [] });
        return;
      }
      const found = tagAt(raw, at);
      if (!found) continue;
      const end = at + found.raw.length;
      seek = end;
      if (!found.closing && (AS_WRITTEN.has(found.name) || found.name === "code")) {
        // `runOf` reads it as written, or as code: what looks like a tag in it is none.
        const closed = closingOf(raw, end, found.name)?.end ?? raw.length;
        skip(closed, closed);
        continue;
      }
      if (!BLOCK.has(found.name)) continue;
      const tag = drawnTag(found, "github")!;
      if (deeper > 0 || (!tag.closing && !VOID.has(tag.name) && depth + open.length >= DEEPEST_TAG)) {
        deeper += tag.closing ? -1 : VOID.has(tag.name) ? 0 : 1;
        skip(at, end);
        words += found.raw.replaceAll("<", "&lt;");
        continue;
      }
      if (tag.closing) {
        const closes = closable(tag.name);
        skip(at, end);
        if (closes < 0) continue;
        endRun();
        closeTo(closes);
      } else if (tag.name === "pre") {
        skip(at, end);
        endRun();
        const closed = closingOf(raw, end, "pre");
        const code = raw.slice(end, closed?.start ?? raw.length).replace(/<\/?[A-Za-z][^<>]*>/g, "").replace(/^\n/, "").replace(/\n$/, "");
        if (top() === "p") closeTo(open.length - 1);
        add({ kind: "code", lang: "", code: decodeReferences(code) });
        run = closed?.end ?? raw.length;
      } else {
        skip(at, end);
        if (!TABLE_PART.has(tag.name) || tableAt() >= 0) endRun();
        openTag(tag);
      }
    }
    skip(raw.length, raw.length);
    endRun();
    while (top() === "p" || isHeading(top())) closeTo(open.length - 1);
  };

  for (from of placed) {
    const { block } = from;
    const held = open.length > 0;
    const before = out.length;
    if (block.kind === "raw") read(block.text);
    else if (block.kind === "paragraph" && open.length > 0) {
      // A line of words may close what is around it: `the end</details>`.
      let { text } = block;
      const closes: string[] = [];
      for (let last = CLOSED.exec(text); last && closes.length < open.length && closable(last[1]!.toLowerCase()) >= 0; last = CLOSED.exec(text)) {
        closes.push(last[1]!.toLowerCase());
        text = text.slice(0, last.index);
      }
      if (text.trim()) add({ kind: "paragraph", text });
      for (const name of closes.reverse()) {
        const at = closable(name);
        if (at >= 0) closeTo(at);
      }
    } else add(block);
    // An element ends where the last block that it holds or that closes it does.
    if (held || out.length > before) out[out.length - 1] = { ...out.at(-1)!, end: from.end };
  }
  return out;
}
const CLOSED = /<\/([A-Za-z][A-Za-z0-9]*)\s*>\s*$/;
