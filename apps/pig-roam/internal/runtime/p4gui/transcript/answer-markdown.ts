// Port of apps/p4/plugins/transcript/answer-markdown.tsx
// Pure-DOM Markdown renderer with mention/path chip resolution, fenced code blocks with copy buttons,
// safe URL validation, and streaming last-block marking. Pure DOM node construction only.

import { renderCodeOrMention, renderTextRun, type TextRun, tokenizeMentions } from "./answer-chips.ts";
import { colorCode, leavePlain } from "./code_colors.ts";
import { setIcon } from "./icon.ts";
import { growText, sameData } from "./live.ts";
import { columnMeasure, type MdBlock, type MdInline, type MdItem, parseBlocks, parseInline, plainText } from "./markdown_blocks.ts";
import type { MdAttrs } from "./markdown_html.ts";
import { copyFormulasAsTex, formula } from "./markdown_math.ts";
import { textWidth } from "./text-width.ts";
import { type AnswerMentionsContext, copyText, msg, safeUrl } from "./types.ts";

export interface AnswerMarkdownOptions {
	readonly text: string;
	readonly writing?: boolean;
	readonly mentions?: AnswerMentionsContext;
	readonly onCopy?: (text: string) => void;
}

export interface MountedMarkdown {
	readonly el: HTMLElement;
	readonly update: (text: string, writing?: boolean) => void;
	readonly dispose: () => void;
}

/** The source lines of `raw`; only a complete line loses its carriage return. */
function linesOf(raw: string): string[] {
	const lines = raw.split("\n");
	for (let i = 0; i < lines.length - 1; i++) {
		if (lines[i]!.endsWith("\r")) lines[i] = lines[i]!.slice(0, -1);
	}
	return lines;
}

/**
 * Mounts a CSP-strict Markdown answer renderer with live update support.
 *
 * Text that grows is parsed again only from its first unsettled block, and only the DOM that changed is touched. A
 * block is settled once the next one starts on complete lines, because the grammar never looks back past a block.
 */
export function createAnswerMarkdown(opts: AnswerMarkdownOptions): MountedMarkdown {
	const root = document.createElement("div");
	root.className = "pg-tr-md roam-prose";
	root.setAttribute("data-transcript-markdown", "");
	root.dataset.answerMarkdown = "";
	root.addEventListener("copy", copyFormulasAsTex);
	const shown: MountedBlock[] = [];
	let text = "";
	/** Blocks before this one are settled; `tailStart` is where the source of the rest starts. */
	let settled = 0;
	let tailStart = 0;
	/** The open fence at the end of the text: its complete lines, and where its last, incomplete line starts. */
	let fence: { lang: string; code: string; from: number; closes: RegExp } | undefined;
	let marked: HTMLElement | undefined;

	const show = (at: number, block: MdBlock) => {
		const old = shown[at];
		if (old?.update(block)) return;
		const next = mountBlock(block, opts.mentions, opts.onCopy);
		if (old) {
			root.insertBefore(next.el, old.el);
			old.dispose();
			old.el.remove();
		} else {
			root.appendChild(next.el);
		}
		shown[at] = next;
	};

	/** Continues an open fence without reading its earlier lines again; false once it may have closed. */
	const growFence = (next: string): boolean => {
		if (!fence) return false;
		const lines = linesOf(next.slice(fence.from));
		const { closes } = fence;
		if (lines.some((line) => closes.test(line))) return false;
		const last = lines.pop()!;
		if (lines.length > 0) fence.code += `${lines.join("\n")}\n`;
		fence.from = next.length - last.length;
		show(shown.length - 1, { kind: "code", lang: fence.lang, code: fence.code + last });
		return true;
	};

	const render = (next: string, writing: boolean) => {
		if (!next.startsWith(text)) {
			settled = tailStart = 0;
			fence = undefined;
		}
		text = next;
		if (!growFence(next)) {
			fence = undefined;
			const raw = next.slice(tailStart);
			const lines = linesOf(raw);
			const blocks = parseBlocks(lines, "github");
			for (let i = 0; i < blocks.length; i++) show(settled + i, blocks[i]!.block);
			for (const gone of shown.splice(settled + blocks.length)) {
				gone.dispose();
				gone.el.remove();
			}
			const isSettled = (at: number) => {
				const after = blocks[at + 1];
				// A table is one only with its second line.
				return after !== undefined && after.start + (after.block.kind === "table" ? 1 : 0) < lines.length - 1;
			};
			let firstOpen = 0;
			while (isSettled(firstOpen)) firstOpen++;
			// One block of raw HTML may make several of these: they are read again together.
			while (firstOpen > 0 && blocks[firstOpen]?.start === blocks[firstOpen - 1]!.start) firstOpen--;
			const open = blocks[firstOpen];
			settled += firstOpen;
			// With nothing shown the text is blank so far, or a comment that its next line may still be in.
			let line = open?.start ?? 0;
			while (line-- > 0) tailStart = next.indexOf("\n", tailStart) + 1;
			if (open?.block.kind === "code" && open.fence?.indent === 0 && open.start < lines.length - 1) {
				const last = lines.at(-1)!;
				const code = open.block.code;
				fence = { lang: open.block.lang, code: code.slice(0, code.length - last.length), from: next.length - last.length, closes: open.fence.closes };
			}
		}
		root.dataset.writing = writing ? "true" : "false";
		const mark = writing ? shown.at(-1)?.el : undefined;
		if (marked !== mark) {
			delete marked?.dataset.streamingBlock;
			if (mark) mark.dataset.streamingBlock = "true";
		}
		// Code gets its colors once it is whole.
		if (marked !== mark || !writing) {
			for (const code of root.querySelectorAll<HTMLElement>("[data-plain-lang]")) {
				if (mark?.contains(code)) continue;
				const language = code.dataset.plainLang;
				delete code.dataset.plainLang;
				colorCode(code, code.textContent ?? "", { language });
			}
		}
		marked = mark;
	};

	render(opts.text, Boolean(opts.writing));

	return {
		el: root,
		update(nextText, nextWriting = false) {
			render(nextText, nextWriting);
		},
		dispose() {
			for (const block of shown) block.dispose();
		},
	};
}

interface MountedBlock {
	readonly el: HTMLElement;
	/** Shows `next` in place; false when the block needs a new element. */
	readonly update: (next: MdBlock) => boolean;
	readonly dispose: () => void;
}

function mountBlock(
	block: MdBlock,
	mentions: AnswerMentionsContext | undefined,
	onCopy: ((text: string) => void) | undefined,
): MountedBlock {
	switch (block.kind) {
		case "code":
			return mountCode(block, onCopy);
		case "heading": {
			// A heading of an answer stands below the page's own, as upstream.
			const el = document.createElement(`h${Math.min(6, block.level + 1)}`);
			const inline = mountInline(el, block.text, mentions);
			return {
				el,
				update(next) {
					if (next.kind !== "heading" || next.level !== block.level) return false;
					inline.update(next.text);
					return true;
				},
				dispose: inline.dispose,
			};
		}
		case "hr":
			return { el: document.createElement("hr"), update: (next) => next.kind === "hr", dispose() {} };
		case "math":
			return { el: formula(block.tex, "display"), update: (next) => next.kind === "math" && next.tex === block.tex, dispose() {} };
		case "blockquote": {
			const el = document.createElement("blockquote");
			const inner = mountBlocks(el, mentions, onCopy);
			inner.update(block.blocks);
			return {
				el,
				update(next) {
					if (next.kind !== "blockquote") return false;
					inner.update(next.blocks);
					return true;
				},
				dispose: inner.dispose,
			};
		}
		case "paragraph": {
			const el = document.createElement("p");
			const inline = mountInline(el, block.text, mentions);
			return {
				el,
				update(next) {
					if (next.kind !== "paragraph") return false;
					inline.update(next.text);
					return true;
				},
				dispose: inline.dispose,
			};
		}
		case "run": {
			const el = document.createElement("span");
			const inline = mountInline(el, block.nodes, mentions);
			return {
				el,
				update(next) {
					if (next.kind !== "run") return false;
					inline.update(next.nodes);
					return true;
				},
				dispose: inline.dispose,
			};
		}
		case "html": {
			const heading = /^h([1-6])$/.exec(block.tag);
			const inner = document.createElement(heading ? `h${Math.min(6, Number(heading[1]) + 1)}` : block.tag);
			setAttributes(inner, block.attrs);
			const blocks = mountBlocks(inner, mentions, onCopy);
			blocks.update(block.blocks);
			let el = inner;
			if (block.tag === "table") {
				el = document.createElement("div");
				el.dataset.table = "";
				el.appendChild(inner);
			}
			return {
				el,
				update(next) {
					// What the reader opened stays so: an element's own attributes are set once.
					if (next.kind !== "html" || next.tag !== block.tag || !sameData(next.attrs, block.attrs)) return false;
					blocks.update(next.blocks);
					return true;
				},
				dispose: blocks.dispose,
			};
		}
		case "list": {
			const el = document.createElement(block.ordered ? "ol" : "ul");
			const items = mountChildren(el, "li", (li, item: MdItem) => mountItem(li, item, mentions, onCopy));
			const show = (next: typeof block) => {
				if (next.start === 1) el.removeAttribute("start");
				else el.setAttribute("start", String(next.start));
				items.update(next.items);
			};
			show(block);
			return {
				el,
				update(next) {
					if (next.kind !== "list" || next.ordered !== block.ordered) return false;
					show(next);
					return true;
				},
				dispose: items.dispose,
			};
		}
		case "table": {
			const el = document.createElement("div");
			el.dataset.table = "";
			const table = document.createElement("table");
			const thead = document.createElement("thead");
			const tbody = document.createElement("tbody");
			const columns = measureColumns();
			let measures = columns([block.headers, ...block.rows]);
			const cells = (tag: "th" | "td") => (tr: HTMLElement, row: readonly string[]) => {
				const mounted = mountChildren(tr, tag, (cell, text: string, at) => {
					if (measures[at]) cell.dataset.measure = measures[at];
					const align = block.align[at];
					if (align && align !== "start") cell.dataset.align = align;
					return mountInline(cell, text, mentions);
				});
				mounted.update(row);
				return mounted;
			};
			const head = mountChildren(thead, "tr", cells("th"));
			head.update([block.headers]);
			const rows = mountChildren(tbody, "tr", cells("td"));
			rows.update(block.rows);
			table.append(thead, tbody);
			el.appendChild(table);
			return {
				el,
				update(next) {
					if (next.kind !== "table" || !sameData(next.align, block.align)) return false;
					const before = measures;
					measures = columns([next.headers, ...next.rows]);
					if (!sameData(before, measures)) {
						for (const row of [...thead.children, ...tbody.children]) {
							for (const [at, cell] of [...row.children].entries()) {
								if (measures[at]) (cell as HTMLElement).dataset.measure = measures[at];
							}
						}
					}
					head.update([next.headers]);
					rows.update(next.rows);
					return true;
				},
				dispose() {
					head.dispose();
					rows.dispose();
				},
			};
		}
	}
}

/** The attributes markdown_html.ts keeps; where words stand is the style sheet's. */
function setAttributes(el: HTMLElement, attrs: MdAttrs): void {
	for (const [name, value] of Object.entries(attrs)) {
		if (name === "align") el.dataset.align = value === "right" ? "end" : value;
		else el.setAttribute(name, value);
	}
}

/** How each column of a table sets (`columnMeasure`). A cell is measured once. */
function measureColumns(): (rows: readonly (readonly string[])[]) => string[] {
	let known = new Map<string, number>();
	return (rows) => {
		// Only what the table still says is kept: an answer being written changes its last cell with every word.
		const widths = new Map<string, number>();
		const widest: number[] = [];
		for (const row of rows) {
			for (const [at, text] of row.entries()) {
				const width = widths.get(text) ?? known.get(text) ?? textWidth(plainText(parseInline(text, "github")));
				widths.set(text, width);
				widest[at] = Math.max(widest[at] ?? 0, width);
			}
		}
		known = widths;
		return widest.map((width, at) => columnMeasure(at, width));
	};
}

/** Keeps the blocks inside a quote or a list's item, after what else its element holds. */
function mountBlocks(
	parent: HTMLElement,
	mentions: AnswerMentionsContext | undefined,
	onCopy: ((text: string) => void) | undefined,
): MountedPart<readonly MdBlock[]> {
	const shown: MountedBlock[] = [];
	return {
		update(blocks) {
			blocks.forEach((block, at) => {
				const old = shown[at];
				if (old?.update(block)) return;
				const next = mountBlock(block, mentions, onCopy);
				if (old) {
					parent.insertBefore(next.el, old.el);
					old.dispose();
					old.el.remove();
				} else parent.appendChild(next.el);
				shown[at] = next;
			});
			for (const gone of shown.splice(blocks.length)) {
				gone.dispose();
				gone.el.remove();
			}
		},
		dispose() {
			for (const each of shown.splice(0)) each.dispose();
		},
	};
}

function mountItem(
	li: HTMLElement,
	item: MdItem,
	mentions: AnswerMentionsContext | undefined,
	onCopy: ((text: string) => void) | undefined,
): MountedPart<MdItem> {
	const blocks = mountBlocks(li, mentions, onCopy);
	let box: HTMLInputElement | undefined;
	const update = (next: MdItem) => {
		if (next.checked === undefined) {
			box?.remove();
			box = undefined;
			delete li.dataset.task;
		} else {
			if (!box) {
				box = document.createElement("input");
				box.type = "checkbox";
				box.disabled = true;
				li.insertBefore(box, li.firstChild);
				li.dataset.task = "";
			}
			box.checked = next.checked;
		}
		blocks.update(next.blocks);
	};
	update(item);
	return { update, dispose: blocks.dispose };
}

function mountCode(
	block: Extract<MdBlock, { kind: "code" }>,
	onCopy: ((text: string) => void) | undefined,
): MountedBlock {
	let current = block;
	const el = document.createElement("div");
	el.dataset.code = "";
	const copyBtn = document.createElement("button");
	copyBtn.type = "button";
	copyBtn.className = "pg-tr-btn";
	const showCopy = (done: boolean) => setIcon(copyBtn, done ? "check" : "copy", done ? msg.copied : msg.copy);
	copyBtn.dataset.copyCode = "";
	showCopy(false);
	let copied = false;
	copyBtn.addEventListener("click", () => {
		copyText(current.code, onCopy);
		copied = true;
		showCopy(true);
	});
	const pre = document.createElement("pre");
	const code = document.createElement("code");
	const text = document.createTextNode(block.code);
	code.appendChild(text);
	if (block.lang) code.dataset.plainLang = block.lang;
	pre.appendChild(code);
	el.append(pre, copyBtn);
	return {
		el,
		update(next) {
			if (next.kind !== "code") return false;
			if (next.code !== current.code) {
				growText(text, next.code);
				leavePlain(code);
				if (text.parentNode !== code) code.replaceChildren(text);
				if (copied) showCopy(false);
				copied = false;
			}
			if (next.lang && (next.code !== current.code || next.lang !== current.lang)) code.dataset.plainLang = next.lang;
			current = next;
			return true;
		},
		dispose() {},
	};
}

interface MountedPart<T> {
	readonly update: (next: T) => void;
	readonly dispose: () => void;
}

/** Keeps one `tag` child of `parent` per value: values that did not change are not touched. */
function mountChildren<T>(
	parent: HTMLElement,
	tag: "li" | "tr" | "th" | "td",
	mount: (el: HTMLElement, value: T, at: number) => MountedPart<T>,
): MountedPart<readonly T[]> {
	let shown: Array<{ el: HTMLElement; value: T; part: MountedPart<T> }> = [];
	return {
		update(values) {
			for (let i = 0; i < values.length; i++) {
				const value = values[i]!;
				const old = shown[i];
				if (!old) {
					const el = document.createElement(tag);
					shown.push({ el, value, part: mount(el, value, i) });
					parent.appendChild(el);
				} else if (!sameData(old.value, value)) {
					old.value = value;
					old.part.update(value);
				}
			}
			for (const gone of shown.splice(values.length)) {
				gone.part.dispose();
				gone.el.remove();
			}
		},
		dispose() {
			for (const each of shown) each.part.dispose();
			shown = [];
		},
	};
}

type InlinePart = TextRun | Exclude<MdInline, { kind: "text" }>;

/** The words of `nodes` with their mentions and paths; a link that may not be followed is its words. */
function partsOf(nodes: readonly MdInline[], mentions: AnswerMentionsContext | undefined): InlinePart[] {
	return nodes.flatMap((node): InlinePart[] => {
		if (node.kind === "text") return tokenizeMentions(node.text, mentions);
		if (node.kind === "link" && !safeUrl(node.href)) return partsOf(node.children, mentions);
		if (node.kind === "image" && !safeUrl(node.href)) return [{ kind: "words", text: node.alt }];
		return [node];
	});
}

function renderInline(part: InlinePart, mentions: AnswerMentionsContext | undefined, disposables: Array<() => void>): Node {
	switch (part.kind) {
		case "code":
			return renderCodeOrMention(part.text, mentions, disposables);
		case "break":
			return document.createElement("br");
		case "math":
			return formula(part.tex, part.layout);
		case "strong":
		case "em":
		case "del": {
			const el = document.createElement(part.kind);
			for (const each of partsOf(part.children, mentions)) el.appendChild(renderInline(each, mentions, disposables));
			return el;
		}
		case "html": {
			const el = document.createElement(part.tag);
			setAttributes(el, part.attrs);
			for (const each of partsOf(part.children, mentions)) el.appendChild(renderInline(each, mentions, disposables));
			return el;
		}
		case "link":
		case "image": {
			const a = document.createElement("a");
			a.className = "pg-tr-md-link";
			a.href = safeUrl(part.href)!;
			// A link opens beside the app, never in its place.
			a.setAttribute("target", "_blank");
			a.setAttribute("rel", "noreferrer noopener");
			const children: readonly MdInline[] = part.kind === "link" ? part.children : [{ kind: "text", text: part.alt || part.href }];
			for (const each of partsOf(children, undefined)) a.appendChild(renderInline(each, undefined, disposables));
			return a;
		}
		default:
			return renderTextRun(part, mentions, disposables);
	}
}

/** Shows inline Markdown in `parent`: the parts before the first change keep their nodes, and words grow in place. */
function mountInline(
	parent: HTMLElement,
	source: string | readonly MdInline[],
	mentions: AnswerMentionsContext | undefined,
): MountedPart<string | readonly MdInline[]> {
	let shown: Array<{ part: InlinePart; node: Node; disposables: Array<() => void> }> = [];
	const drop = (from: number) => {
		for (const { node, disposables } of shown.splice(from)) {
			for (const fn of disposables) fn();
			parent.removeChild(node);
		}
	};
	const update = (next: string | readonly MdInline[]) => {
		const parts = partsOf(typeof next === "string" ? parseInline(next, "github") : next, mentions);
		let at = 0;
		while (at < parts.length && at < shown.length && sameData(shown[at]!.part, parts[at])) at++;
		const old = shown[at];
		const changed = parts[at];
		if (old?.part.kind === "words" && changed?.kind === "words") {
			growText(old.node as Text, changed.text);
			old.part = changed;
			at++;
		}
		drop(at);
		for (const part of parts.slice(at)) {
			const disposables: Array<() => void> = [];
			const node = renderInline(part, mentions, disposables);
			parent.appendChild(node);
			shown.push({ part, node, disposables });
		}
	};
	update(source);
	return {
		update,
		dispose() {
			for (const { disposables } of shown) for (const fn of disposables) fn();
			shown = [];
		},
	};
}
