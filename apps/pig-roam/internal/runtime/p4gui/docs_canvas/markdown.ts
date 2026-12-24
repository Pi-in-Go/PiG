// The docs viewer's Markdown: its outline, and its links and headings.
// Inspired by upstream apps/p4/plugins/docs/doc-text.ts and markdown-documents/.
// Strict CSP invariant: builds DOM strictly via createElement/textContent/createTextNode.

import { type MdBlock, parseInline, parseMarkdownBlocks, plainText } from "./markdown_blocks.ts";
import { copyFormulasAsTex } from "./markdown_math.ts";
import { drawMarkdown } from "./markdown_nodes.ts";
import { docsCanvasMessages } from "./messages.ts";
import { el, replaceAll, safeDocLinkUrl } from "./types.ts";

export interface DocHeading {
  readonly key: string;
  readonly level: number;
  readonly title: string;
}

/** Parses Markdown source into its blocks. */
export function parseMarkdown(source: string): MdBlock[] {
  return parseMarkdownBlocks(source);
}

function outlineOf(blocks: readonly MdBlock[]): DocHeading[] {
  return blocks
    .filter((block) => block.kind === "heading")
    .map((block, at) => ({ key: `h${at + 1}`, level: block.level, title: plainText(parseInline(block.text, "formatting")).slice(0, 200) }));
}

/** Extracts heading outline entries from Markdown text (matches upstream docs/doc-text.ts). */
export function extractOutline(source: string): DocHeading[] {
  return outlineOf(parseMarkdown(source));
}

export interface MarkdownRenderOptions {
  readonly onOpenDoc?: (relPath: string) => void;
  readonly onCopy?: (text: string) => void;
}

function link(rawUrl: string, children: readonly Node[], opts: MarkdownRenderOptions): Node {
  const safe = safeDocLinkUrl(rawUrl);
  if (!safe) {
    const span = el("span", "gdoc-md-blocked-link");
    span.append(...children);
    span.setAttribute("data-blocked-url", "true");
    span.title = docsCanvasMessages.blockedLinkNote(rawUrl);
    return span;
  }
  const a = el("a", "gdoc-md-link");
  a.append(...children);
  a.href = safe.kind === "doc" ? `#doc:${safe.href}` : safe.href;
  if (safe.kind === "external") {
    a.setAttribute("target", "_blank");
    a.setAttribute("rel", "noopener noreferrer");
  } else if (safe.kind === "doc") {
    a.setAttribute("data-doc-path", safe.href);
    a.addEventListener("click", (ev) => {
      ev.preventDefault();
      opts.onOpenDoc?.(safe.href);
    });
  }
  return a;
}

/** Renders Markdown source safely into `container` using pure DOM elements. */
export function renderMarkdownInto(
  container: HTMLElement,
  source: string,
  opts: MarkdownRenderOptions = {},
): DocHeading[] {
  const blocks = parseMarkdown(source);
  const outline = outlineOf(blocks);
  const root = el("div", "gdoc-md roam-prose");
  root.addEventListener("copy", copyFormulasAsTex);
  const nodes = drawMarkdown(blocks, {
    link: (href, children) => link(href, children, opts),
    copy: { label: docsCanvasMessages.copyCode, done: docsCanvasMessages.copiedCode, ...(opts.onCopy && { write: opts.onCopy }) },
  });
  let at = 0;
  blocks.forEach((block, i) => {
    if (block.kind !== "heading") return;
    const { key } = outline[at++]!;
    nodes[i]!.id = `gdoc-heading-${key}`;
    nodes[i]!.setAttribute("data-heading-key", key);
  });
  root.append(...nodes);
  replaceAll(container, root);
  return outline;
}
