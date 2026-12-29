// SPDX-License-Identifier: MIT
// Draws the blocks of markdown_blocks.ts as nodes, once. Files and the docs viewer each bundle this file; a test keeps
// the copies equal. A view draws its own links; `.roam-prose` dresses the rest.

import { colorCode } from "./code_colors.ts";
import { type MdAlign, type MdBlock, type MdInline, columnMeasure, parseInline } from "./markdown_blocks.ts";
import { formula } from "./markdown_math.ts";
import { textWidth } from "./text-width.ts";

export interface MarkdownDress {
  /** The node of a link or a picture's address: what it says is `children`. */
  readonly link: (href: string, children: readonly Node[]) => Node;
  readonly copy: { readonly label: string; readonly done: string; readonly write?: (text: string) => void };
}

function make(tag: string, children: readonly Node[]): HTMLElement {
  const node = document.createElement(tag);
  node.append(...children);
  return node;
}

const inline = (nodes: readonly MdInline[], dress: MarkdownDress): Node[] =>
  nodes.map((node) => {
    switch (node.kind) {
      case "text":
        return document.createTextNode(node.text);
      case "code":
        return make("code", [document.createTextNode(node.text)]);
      case "break":
        return document.createElement("br");
      case "math":
        return formula(node.tex, node.layout);
      case "link":
        return dress.link(node.href, inline(node.children, dress));
      case "image":
        return dress.link(node.href, [document.createTextNode(node.alt || node.href)]);
      case "html":
        return make(node.tag, inline(node.children, dress));
      default:
        return make(node.kind, inline(node.children, dress));
    }
  });

/** The box of a task, which only shows its state. */
function taskBox(checked: boolean): HTMLElement {
  const box = document.createElement("input");
  box.type = "checkbox";
  box.checked = checked;
  box.disabled = true;
  return box;
}

function aligned(cell: HTMLElement, align: MdAlign | undefined): HTMLElement {
  if (align && align !== "start") cell.setAttribute("data-align", align);
  return cell;
}

const COPY = "M9 9h11v11H9zM5 15H4V4h11v1";
const DONE = "M20 6 9 17l-5-5";

function copyButton(code: string, copy: MarkdownDress["copy"]): HTMLElement {
  const button = document.createElement("button");
  button.type = "button";
  button.setAttribute("data-copy-code", "");
  const show = (label: string, path: string) => {
    const ns = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(ns, "svg");
    for (const [key, value] of Object.entries({
      viewBox: "0 0 24 24", width: "16", height: "16", fill: "none", stroke: "currentColor", "stroke-width": "1.75", "aria-hidden": "true",
    })) svg.setAttribute(key, value);
    const line = document.createElementNS(ns, "path");
    line.setAttribute("d", path);
    svg.append(line);
    button.setAttribute("aria-label", label);
    button.title = label;
    button.replaceChildren(svg);
  };
  show(copy.label, COPY);
  button.addEventListener("click", () => {
    if (copy.write) copy.write(code);
    else void navigator.clipboard?.writeText(code).catch(() => {});
    show(copy.done, DONE);
  });
  return button;
}

/** The blocks of a document: its raw HTML is words, but the tags that dress them. */
export function drawMarkdown(blocks: readonly MdBlock[], dress: MarkdownDress): HTMLElement[] {
  const words = (text: string) => inline(parseInline(text, "formatting"), dress);
  return blocks.map((block) => {
    switch (block.kind) {
      case "heading":
        return make(`h${block.level}`, words(block.text));
      case "paragraph":
        return make("p", words(block.text));
      case "code": {
        const code = make("code", [document.createTextNode(block.code)]);
        if (block.lang) {
          code.setAttribute("data-lang", block.lang);
          colorCode(code, block.code, { language: block.lang });
        }
        const box = make("div", [make("pre", [code]), copyButton(block.code, dress.copy)]);
        box.setAttribute("data-code", "");
        return box;
      }
      case "blockquote":
        return make("blockquote", drawMarkdown(block.blocks, dress));
      case "list": {
        const list = make(block.ordered ? "ol" : "ul", block.items.map((item) => {
          const li = make("li", drawMarkdown(item.blocks, dress));
          if (item.checked !== undefined) {
            li.setAttribute("data-task", "");
            li.insertBefore(taskBox(item.checked), li.firstChild);
          }
          return li;
        }));
        if (block.ordered && block.start !== 1) list.setAttribute("start", String(block.start));
        return list;
      }
      case "table": {
        const row = (tag: string, cells: readonly string[]) => make("tr", cells.map((cell, at) => aligned(make(tag, words(cell)), block.align[at])));
        const table = make("table", [
          make("thead", [row("th", block.headers)]),
          make("tbody", block.rows.map((cells) => row("td", cells))),
        ]);
        const drawn = Array.from(table.querySelectorAll("tr"), (tr) => Array.from(tr.children));
        block.headers.forEach((_, at) => {
          const width = Math.max(...drawn.map((cells) => textWidth(cells[at]?.textContent ?? "")));
          for (const cells of drawn) cells[at]?.setAttribute("data-measure", columnMeasure(at, width));
        });
        const wrap = make("div", [table]);
        wrap.setAttribute("data-table", "");
        return wrap;
      }
      case "hr":
        return document.createElement("hr");
      case "math":
        return formula(block.tex, "display");
      case "run":
        return make("span", inline(block.nodes, dress));
      case "html":
        return make(block.tag, drawMarkdown(block.blocks, dress));
    }
  });
}
