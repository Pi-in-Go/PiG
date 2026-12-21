// Pure-DOM Markdown AST parser, outline extractor, and XSS-immune renderer.
// Inspired by upstream apps/p4/plugins/docs/doc-text.ts and markdown-documents/.
// Strict CSP invariant: builds DOM strictly via createElement/textContent/createTextNode.

import { docsCanvasMessages } from "./messages.ts";
import { btn, el, replaceAll, safeDocLinkUrl } from "./types.ts";

export interface DocHeading {
  readonly key: string;
  readonly level: number;
  readonly title: string;
}

export type InlineNode =
  | { readonly kind: "text"; readonly value: string }
  | { readonly kind: "code"; readonly value: string }
  | { readonly kind: "strong"; readonly value: string }
  | { readonly kind: "em"; readonly value: string }
  | { readonly kind: "del"; readonly value: string }
  | { readonly kind: "link"; readonly label: string; readonly rawUrl: string };

export type BlockNode =
  | { readonly kind: "heading"; readonly key: string; readonly level: number; readonly text: string }
  | { readonly kind: "paragraph"; readonly text: string }
  | { readonly kind: "code"; readonly lang: string; readonly text: string }
  | { readonly kind: "blockquote"; readonly lines: readonly string[] }
  | { readonly kind: "list"; readonly ordered: boolean; readonly items: readonly ListItemNode[] }
  | { readonly kind: "table"; readonly headers: readonly string[]; readonly rows: readonly (readonly string[])[] }
  | { readonly kind: "hr" };

export interface ListItemNode {
  readonly text: string;
  readonly checked?: boolean;
}

const HEADING_RE = /^(#{1,6})\s+(.+?)\s*#*$/;
const FENCE_RE = /^(`{3,}|~{3,})([a-zA-Z0-9_+-]*)\s*$/;
const HR_RE = /^\s*(?:(?:\*\s*){3,}|(?:-\s*){3,}|(?:_\s*){3,})$/;
const UL_RE = /^\s*[-*+]\s+(.*)$/;
const OL_RE = /^\s*\d+[.)]\s+(.*)$/;
const TASK_RE = /^\[([ xX])\]\s+(.*)$/;
const QUOTE_RE = /^\s*>\s?(.*)$/;
const TABLE_SEP_RE = /^\s*\|?(?:\s*:?-{3,}:?\s*\|)+\s*:?-{3,}:?\s*\|?\s*$/;

function splitTableRow(line: string): string[] {
  const trimmed = line.trim().replace(/^\|/, "").replace(/\|$/, "");
  return trimmed.split("|").map((cell) => cell.trim());
}

/** Parses Markdown source into a typed block AST. */
export function parseMarkdown(source: string): BlockNode[] {
  const normalized = source.replace(/\r\n/g, "\n").replace(/\r/g, "\n");
  const lines = normalized.split("\n");
  const blocks: BlockNode[] = [];
  let headingCount = 0;
  let i = 0;

  while (i < lines.length) {
    const line = lines[i] ?? "";
    if (line.trim() === "") {
      i++;
      continue;
    }

    // Fenced code block
    const fence = line.match(FENCE_RE);
    if (fence) {
      const marker = fence[1]!;
      const fenceChar = marker[0]!;
      const minLen = marker.length;
      const lang = (fence[2] ?? "").trim();
      const body: string[] = [];
      i++;
      while (i < lines.length) {
        const cur = lines[i] ?? "";
        const closeRe = new RegExp(`^${fenceChar}{${minLen},}\\s*$`);
        if (closeRe.test(cur)) {
          i++;
          break;
        }
        body.push(cur);
        i++;
      }
      blocks.push({ kind: "code", lang, text: body.join("\n") });
      continue;
    }

    // ATX Heading (h1..h6)
    const heading = line.match(HEADING_RE);
    if (heading) {
      headingCount++;
      blocks.push({
        kind: "heading",
        key: `h${headingCount}`,
        level: heading[1]!.length,
        text: heading[2]!.trim(),
      });
      i++;
      continue;
    }

    // Horizontal rule
    if (HR_RE.test(line)) {
      blocks.push({ kind: "hr" });
      i++;
      continue;
    }

    // GFM table (header row + separator row)
    if (line.includes("|") && i + 1 < lines.length && TABLE_SEP_RE.test(lines[i + 1] ?? "")) {
      const headers = splitTableRow(line);
      const rows: string[][] = [];
      i += 2;
      while (i < lines.length) {
        const cur = lines[i] ?? "";
        if (cur.trim() === "" || !cur.includes("|")) break;
        const cells = splitTableRow(cur);
        while (cells.length < headers.length) cells.push("");
        rows.push(cells.slice(0, headers.length));
        i++;
      }
      blocks.push({ kind: "table", headers, rows });
      continue;
    }

    // Blockquote
    if (QUOTE_RE.test(line)) {
      const qLines: string[] = [];
      while (i < lines.length) {
        const cur = lines[i] ?? "";
        const m = cur.match(QUOTE_RE);
        if (!m) break;
        qLines.push(m[1] ?? "");
        i++;
      }
      blocks.push({ kind: "blockquote", lines: qLines });
      continue;
    }

    // Unordered list
    if (UL_RE.test(line)) {
      const items: ListItemNode[] = [];
      while (i < lines.length) {
        const cur = lines[i] ?? "";
        const m = cur.match(UL_RE);
        if (!m) break;
        const rawText = m[1] ?? "";
        const task = rawText.match(TASK_RE);
        if (task) {
          items.push({
            checked: task[1]!.toLowerCase() === "x",
            text: task[2] ?? "",
          });
        } else {
          items.push({ text: rawText });
        }
        i++;
      }
      blocks.push({ kind: "list", ordered: false, items });
      continue;
    }

    // Ordered list
    if (OL_RE.test(line)) {
      const items: ListItemNode[] = [];
      while (i < lines.length) {
        const cur = lines[i] ?? "";
        const m = cur.match(OL_RE);
        if (!m) break;
        items.push({ text: m[1] ?? "" });
        i++;
      }
      blocks.push({ kind: "list", ordered: true, items });
      continue;
    }

    // Paragraph (coalesce consecutive plain lines)
    const pLines: string[] = [];
    while (i < lines.length) {
      const cur = lines[i] ?? "";
      if (
        cur.trim() === "" ||
        FENCE_RE.test(cur) ||
        HEADING_RE.test(cur) ||
        HR_RE.test(cur) ||
        QUOTE_RE.test(cur) ||
        UL_RE.test(cur) ||
        OL_RE.test(cur) ||
        (cur.includes("|") && i + 1 < lines.length && TABLE_SEP_RE.test(lines[i + 1] ?? ""))
      ) {
        break;
      }
      pLines.push(cur.trim());
      i++;
    }
    if (pLines.length > 0) {
      blocks.push({ kind: "paragraph", text: pLines.join(" ") });
    } else {
      i++;
    }
  }

  return blocks;
}

/** Extracts heading outline entries from Markdown text (matches upstream docs/doc-text.ts). */
export function extractOutline(source: string): DocHeading[] {
  const out: DocHeading[] = [];
  for (const block of parseMarkdown(source)) {
    if (block.kind === "heading") {
      out.push({ key: block.key, level: block.level, title: block.text.slice(0, 200) });
    }
  }
  return out;
}

/** Tokenizes inline Markdown into safe text/code/emphasis/link nodes (no raw HTML interpretation). */
export function parseInline(text: string): InlineNode[] {
  const tokens: InlineNode[] = [];
  let i = 0;
  let plain = "";

  const flushPlain = () => {
    if (plain) {
      tokens.push({ kind: "text", value: plain });
      plain = "";
    }
  };

  while (i < text.length) {
    const ch = text[i]!;

    // Inline code
    if (ch === "`") {
      const end = text.indexOf("`", i + 1);
      if (end > i + 1) {
        flushPlain();
        tokens.push({ kind: "code", value: text.slice(i + 1, end) });
        i = end + 1;
        continue;
      }
    }

    // Link [label](url)
    if (ch === "[") {
      const closeBracket = text.indexOf("]", i + 1);
      if (closeBracket > i + 1 && text[closeBracket + 1] === "(") {
        const closeParen = text.indexOf(")", closeBracket + 2);
        if (closeParen > closeBracket + 1) {
          flushPlain();
          tokens.push({
            kind: "link",
            label: text.slice(i + 1, closeBracket),
            rawUrl: text.slice(closeBracket + 2, closeParen),
          });
          i = closeParen + 1;
          continue;
        }
      }
    }

    // Bold **...**
    if (ch === "*" && text[i + 1] === "*") {
      const end = text.indexOf("**", i + 2);
      if (end > i + 2) {
        flushPlain();
        tokens.push({ kind: "strong", value: text.slice(i + 2, end) });
        i = end + 2;
        continue;
      }
    }

    // Strikethrough ~~...~~
    if (ch === "~" && text[i + 1] === "~") {
      const end = text.indexOf("~~", i + 2);
      if (end > i + 2) {
        flushPlain();
        tokens.push({ kind: "del", value: text.slice(i + 2, end) });
        i = end + 2;
        continue;
      }
    }

    // Italic *...*
    if (ch === "*" && text[i + 1] !== "*" && text[i + 1] !== " ") {
      const end = text.indexOf("*", i + 1);
      if (end > i + 1) {
        flushPlain();
        tokens.push({ kind: "em", value: text.slice(i + 1, end) });
        i = end + 1;
        continue;
      }
    }

    plain += ch;
    i++;
  }

  flushPlain();
  return tokens;
}

export interface MarkdownRenderOptions {
  readonly onOpenDoc?: (relPath: string) => void;
  readonly onCopy?: (text: string) => void;
}

function appendInline(parent: HTMLElement, text: string, opts: MarkdownRenderOptions): void {
  for (const token of parseInline(text)) {
    switch (token.kind) {
      case "text":
        parent.appendChild(document.createTextNode(token.value));
        break;
      case "code":
        parent.appendChild(el("code", "gdoc-md-inline-code", token.value));
        break;
      case "strong":
        parent.appendChild(el("strong", "", token.value));
        break;
      case "em":
        parent.appendChild(el("em", "", token.value));
        break;
      case "del":
        parent.appendChild(el("del", "", token.value));
        break;
      case "link": {
        const safe = safeDocLinkUrl(token.rawUrl);
        if (!safe) {
          const span = el("span", "gdoc-md-blocked-link", token.label);
          span.setAttribute("data-blocked-url", "true");
          span.title = docsCanvasMessages.blockedLinkNote(token.rawUrl);
          parent.appendChild(span);
        } else if (safe.kind === "external") {
          const a = el("a", "gdoc-md-link", token.label);
          a.href = safe.href;
          a.setAttribute("target", "_blank");
          a.setAttribute("rel", "noopener noreferrer");
          parent.appendChild(a);
        } else if (safe.kind === "fragment") {
          const a = el("a", "gdoc-md-link", token.label);
          a.href = safe.href;
          parent.appendChild(a);
        } else {
          const a = el("a", "gdoc-md-link", token.label);
          a.href = `#doc:${safe.href}`;
          a.setAttribute("data-doc-path", safe.href);
          a.addEventListener("click", (ev) => {
            ev.preventDefault();
            opts.onOpenDoc?.(safe.href);
          });
          parent.appendChild(a);
        }
        break;
      }
    }
  }
}

/** Renders Markdown source safely into `container` using pure DOM elements. */
export function renderMarkdownInto(
  container: HTMLElement,
  source: string,
  opts: MarkdownRenderOptions = {},
): DocHeading[] {
  const root = el("div", "gdoc-md");
  const blocks = parseMarkdown(source);
  const outline: DocHeading[] = [];

  for (const block of blocks) {
    switch (block.kind) {
      case "heading": {
        const level = Math.min(6, Math.max(1, block.level));
        const tag = `h${level}` as "h1" | "h2" | "h3" | "h4" | "h5" | "h6";
        const headingEl = el(tag, `gdoc-md-h${level}`);
        headingEl.id = `gdoc-heading-${block.key}`;
        headingEl.setAttribute("data-heading-key", block.key);
        appendInline(headingEl, block.text, opts);
        root.appendChild(headingEl);
        outline.push({ key: block.key, level, title: block.text.slice(0, 200) });
        break;
      }
      case "paragraph": {
        const p = el("p", "gdoc-md-p");
        appendInline(p, block.text, opts);
        root.appendChild(p);
        break;
      }
      case "code": {
        const wrap = el("div", "gdoc-md-code-wrap");
        const head = el("div", "gdoc-md-code-head");
        head.appendChild(el("span", "", block.lang || "text"));
        const copyBtn = btn(docsCanvasMessages.copyCode, "gdoc-btn", () => {
          if (opts.onCopy) {
            opts.onCopy(block.text);
          } else if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
            void navigator.clipboard.writeText(block.text).catch(() => {});
          }
          copyBtn.textContent = docsCanvasMessages.copiedCode;
        });
        head.appendChild(copyBtn);
        const pre = el("pre", "gdoc-md-pre");
        const code = el("code", "", block.text);
        if (block.lang) code.setAttribute("data-lang", block.lang);
        pre.appendChild(code);
        wrap.append(head, pre);
        root.appendChild(wrap);
        break;
      }
      case "blockquote": {
        const quote = el("blockquote", "gdoc-md-quote");
        const p = el("p", "gdoc-md-p");
        appendInline(p, block.lines.join(" "), opts);
        quote.appendChild(p);
        root.appendChild(quote);
        break;
      }
      case "list": {
        const listEl = el(block.ordered ? "ol" : "ul", "gdoc-md-list");
        for (const item of block.items) {
          const li = el("li", "");
          if (item.checked !== undefined) {
            const box = el("input", "");
            box.type = "checkbox";
            box.checked = item.checked;
            box.disabled = true;
            li.appendChild(box);
            li.appendChild(document.createTextNode(" "));
          }
          appendInline(li, item.text, opts);
          listEl.appendChild(li);
        }
        root.appendChild(listEl);
        break;
      }
      case "table": {
        const wrap = el("div", "gdoc-table-wrap");
        const table = el("table", "gdoc-table");
        const thead = el("thead", "");
        const headRow = el("tr", "");
        for (const cell of block.headers) {
          const th = el("th", "");
          appendInline(th, cell, opts);
          headRow.appendChild(th);
        }
        thead.appendChild(headRow);
        const tbody = el("tbody", "");
        for (const row of block.rows) {
          const tr = el("tr", "");
          for (const cell of row) {
            const td = el("td", "");
            appendInline(td, cell, opts);
            tr.appendChild(td);
          }
          tbody.appendChild(tr);
        }
        table.append(thead, tbody);
        wrap.appendChild(table);
        root.appendChild(wrap);
        break;
      }
      case "hr":
        root.appendChild(el("hr", "gdoc-md-hr"));
        break;
    }
  }

  replaceAll(container, root);
  return outline;
}
