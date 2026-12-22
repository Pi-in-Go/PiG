// Port of apps/p4/plugins/transcript/answer-markdown.tsx
// Pure-DOM Markdown renderer with mention/path chip resolution, fenced code blocks with copy buttons,
// safe URL validation, and streaming last-block marking. Pure DOM node construction only.

import { renderCodeOrMention, renderTextRun, type TextRun, tokenizeMentions } from "./answer-chips.ts";
import { growText, sameData } from "./live.ts";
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

const INLINE_RE = /(`[^`]+`|\*\*[^*]+\*\*|\*[^*]+\*|~~[^~]+~~|\[[^\]]+\]\([^)]+\))/g;
const FENCE_END_RE = /^```\s*$/;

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
 * block is settled once a complete line follows it, because the grammar never looks further than that line.
 */
export function createAnswerMarkdown(opts: AnswerMarkdownOptions): MountedMarkdown {
	const root = document.createElement("div");
	root.className = "pg-tr-md";
	root.dataset.answerMarkdown = "";
	const shown: MountedBlock[] = [];
	let text = "";
	/** Blocks before this one are settled; `tailStart` is where the source of the rest starts. */
	let settled = 0;
	let tailStart = 0;
	/** The open fence at the end of the text: its complete lines, and where its last, incomplete line starts. */
	let fence: { lang: string; code: string; from: number } | undefined;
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
		if (lines.some((line) => FENCE_END_RE.test(line))) return false;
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
			const blocks = splitBlocks(lines);
			for (let i = 0; i < blocks.length; i++) show(settled + i, blocks[i]!.block);
			for (const gone of shown.splice(settled + blocks.length)) {
				gone.dispose();
				gone.el.remove();
			}
			let firstOpen = blocks.findIndex((each) => each.end >= lines.length - 1);
			if (firstOpen < 0) firstOpen = blocks.length;
			const open = blocks[firstOpen];
			settled += firstOpen;
			let line = open?.start ?? lines.length - 1;
			while (line-- > 0) tailStart = next.indexOf("\n", tailStart) + 1;
			if (open?.block.kind === "code" && open.end === lines.length && open.start < lines.length - 1 && !open.closed) {
				const last = lines.at(-1)!;
				const code = open.block.code;
				fence = { lang: open.block.lang, code: code.slice(0, code.length - last.length), from: next.length - last.length };
			}
		}
		root.dataset.writing = writing ? "true" : "false";
		const mark = writing ? shown.at(-1)?.el : undefined;
		if (marked !== mark) {
			delete marked?.dataset.streamingBlock;
			if (mark) mark.dataset.streamingBlock = "true";
			marked = mark;
		}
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

type MdBlock =
	| { kind: "code"; lang: string; code: string }
	| { kind: "heading"; level: number; text: string }
	| { kind: "blockquote"; text: string }
	| { kind: "list"; ordered: boolean; items: string[] }
	| { kind: "table"; headers: string[]; rows: string[][] }
	| { kind: "paragraph"; text: string };

/** A block, the line it starts on, the line after it, and whether a fence was closed. */
type ParsedBlock = { readonly block: MdBlock; readonly start: number; readonly end: number; readonly closed: boolean };

function splitBlocks(lines: readonly string[]): ParsedBlock[] {
	const out: ParsedBlock[] = [];
	let i = 0;
	let start = 0;
	const push = (block: MdBlock, closed = true) => out.push({ block, start, end: i, closed });
	while (i < lines.length) {
		const line = lines[i]!;
		if (!line.trim()) {
			i++;
			continue;
		}
		start = i;
		// The info string may hold more than the language; a backtick in it makes the line inline code instead.
		const fence = line.match(/^```\s*([^\s`]*)[^`]*$/);
		if (fence) {
			const lang = fence[1] ?? "";
			const buf: string[] = [];
			i++;
			while (i < lines.length && !FENCE_END_RE.test(lines[i]!)) {
				buf.push(lines[i]!);
				i++;
			}
			const closed = i < lines.length;
			if (closed) i++;
			push({ kind: "code", lang, code: buf.join("\n") }, closed);
			continue;
		}
		const heading = line.match(/^(#{1,6})\s+(.*)$/);
		if (heading) {
			i++;
			push({ kind: "heading", level: heading[1]!.length, text: heading[2]! });
			continue;
		}
		if (line.startsWith(">")) {
			const buf: string[] = [];
			while (i < lines.length && lines[i]!.startsWith(">")) {
				buf.push(lines[i]!.replace(/^>\s?/, ""));
				i++;
			}
			push({ kind: "blockquote", text: buf.join("\n") });
			continue;
		}
		if (isTableHeader(lines, i)) {
			const headers = parseTableRow(line);
			i += 2;
			const rows: string[][] = [];
			while (i < lines.length && lines[i]!.includes("|") && lines[i]!.trim()) {
				rows.push(parseTableRow(lines[i]!));
				i++;
			}
			push({ kind: "table", headers, rows });
			continue;
		}
		const ulMatch = line.match(/^\s*[-*+]\s+(.*)$/);
		const olMatch = line.match(/^\s*\d+\.\s+(.*)$/);
		if (ulMatch || olMatch) {
			const ordered = Boolean(olMatch);
			const re = ordered ? /^\s*\d+\.\s+(.*)$/ : /^\s*[-*+]\s+(.*)$/;
			const items: string[] = [];
			while (i < lines.length) {
				const m = lines[i]!.match(re);
				if (!m) break;
				items.push(m[1]!);
				i++;
			}
			push({ kind: "list", ordered, items });
			continue;
		}
		// The first line always belongs to the paragraph, so a line no other block took cannot stop the parse.
		const buf: string[] = [line];
		i++;
		while (i < lines.length && lines[i]!.trim() && !/^(```|#{1,6}\s|>|\s*[-*+]\s|\s*\d+\.\s)/.test(lines[i]!)) {
			buf.push(lines[i]!);
			i++;
		}
		push({ kind: "paragraph", text: buf.join("\n") });
	}
	return out;
}

function isTableHeader(lines: readonly string[], idx: number): boolean {
	if (idx + 1 >= lines.length) return false;
	const head = lines[idx]!;
	const sep = lines[idx + 1]!;
	return head.includes("|") && /^\s*\|?[\s:|-]+\|[\s:|-]*$/.test(sep);
}

function parseTableRow(line: string): string[] {
	return line
		.trim()
		.replace(/^\|/, "")
		.replace(/\|$/, "")
		.split("|")
		.map((c) => c.trim());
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
			const el = document.createElement(`h${Math.min(6, Math.max(1, block.level))}`);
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
		case "blockquote":
		case "paragraph": {
			const el = document.createElement(block.kind === "paragraph" ? "p" : "blockquote");
			const inline = mountInline(el, block.text, mentions);
			return {
				el,
				update(next) {
					if (next.kind !== block.kind) return false;
					inline.update((next as typeof block).text);
					return true;
				},
				dispose: inline.dispose,
			};
		}
		case "list": {
			const el = document.createElement(block.ordered ? "ol" : "ul");
			const items = mountChildren(el, "li", (li, item: string) => mountInline(li, item, mentions));
			items.update(block.items);
			return {
				el,
				update(next) {
					if (next.kind !== "list" || next.ordered !== block.ordered) return false;
					items.update(next.items);
					return true;
				},
				dispose: items.dispose,
			};
		}
		case "table": {
			const el = document.createElement("table");
			el.className = "pg-tr-md-table";
			const thead = document.createElement("thead");
			const cells = (tag: "th" | "td") => (tr: HTMLElement, row: readonly string[]) => {
				const mounted = mountChildren(tr, tag, (cell, text: string) => mountInline(cell, text, mentions));
				mounted.update(row);
				return mounted;
			};
			const head = mountChildren(thead, "tr", cells("th"));
			head.update([block.headers]);
			const tbody = document.createElement("tbody");
			const rows = mountChildren(tbody, "tr", cells("td"));
			rows.update(block.rows);
			el.append(thead, tbody);
			return {
				el,
				update(next) {
					if (next.kind !== "table") return false;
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

function mountCode(
	block: Extract<MdBlock, { kind: "code" }>,
	onCopy: ((text: string) => void) | undefined,
): MountedBlock {
	let current = block;
	const el = document.createElement("div");
	el.className = "pg-tr-md-codeblock";
	const head = document.createElement("div");
	head.className = "pg-tr-md-codehead";
	const lang = document.createElement("span");
	lang.textContent = block.lang || "text";
	const copyBtn = document.createElement("button");
	copyBtn.type = "button";
	copyBtn.className = "pg-tr-btn";
	copyBtn.dataset.copyCode = "";
	copyBtn.textContent = msg.copy;
	let copied = false;
	copyBtn.addEventListener("click", () => {
		copyText(current.code, onCopy);
		copied = true;
		copyBtn.textContent = msg.copied;
	});
	head.append(lang, copyBtn);
	const pre = document.createElement("pre");
	const code = document.createElement("code");
	const text = document.createTextNode(block.code);
	code.appendChild(text);
	pre.appendChild(code);
	el.append(head, pre);
	return {
		el,
		update(next) {
			if (next.kind !== "code") return false;
			if (next.lang !== current.lang) lang.textContent = next.lang || "text";
			if (next.code !== current.code) {
				growText(text, next.code);
				if (copied) copyBtn.textContent = msg.copy;
				copied = false;
			}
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
	mount: (el: HTMLElement, value: T) => MountedPart<T>,
): MountedPart<readonly T[]> {
	let shown: Array<{ el: HTMLElement; value: T; part: MountedPart<T> }> = [];
	return {
		update(values) {
			for (let i = 0; i < values.length; i++) {
				const value = values[i]!;
				const old = shown[i];
				if (!old) {
					const el = document.createElement(tag);
					shown.push({ el, value, part: mount(el, value) });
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

type InlinePart =
	| TextRun
	| { readonly kind: "code"; readonly text: string }
	| { readonly kind: "strong" | "em" | "del"; readonly runs: readonly TextRun[] }
	| { readonly kind: "link"; readonly label: string; readonly href: string };

function parseInline(text: string, mentions: AnswerMentionsContext | undefined): InlinePart[] {
	const out: InlinePart[] = [];
	let last = 0;
	for (const match of text.matchAll(INLINE_RE)) {
		const token = match[0];
		if (match.index > last) out.push(...tokenizeMentions(text.slice(last, match.index), mentions));
		last = match.index + token.length;
		if (token.startsWith("`")) out.push({ kind: "code", text: token.slice(1, -1) });
		else if (token.startsWith("**")) out.push({ kind: "strong", runs: tokenizeMentions(token.slice(2, -2), mentions) });
		else if (token.startsWith("*")) out.push({ kind: "em", runs: tokenizeMentions(token.slice(1, -1), mentions) });
		else if (token.startsWith("~~")) out.push({ kind: "del", runs: tokenizeMentions(token.slice(2, -2), mentions) });
		else {
			const link = token.match(/^\[([^\]]+)\]\(([^)]+)\)$/);
			if (!link) continue;
			const href = safeUrl(link[2]!);
			out.push(href ? { kind: "link", label: link[1]!, href } : { kind: "words", text: link[1]! });
		}
	}
	if (last < text.length) out.push(...tokenizeMentions(text.slice(last), mentions));
	return out;
}

function renderInline(part: InlinePart, mentions: AnswerMentionsContext | undefined, disposables: Array<() => void>): Node {
	switch (part.kind) {
		case "code":
			return renderCodeOrMention(part.text, mentions, disposables);
		case "strong":
		case "em":
		case "del": {
			const el = document.createElement(part.kind);
			for (const run of part.runs) el.appendChild(renderTextRun(run, mentions, disposables));
			return el;
		}
		case "link": {
			const a = document.createElement("a");
			a.className = "pg-tr-md-link";
			a.href = part.href;
			a.setAttribute("rel", "noreferrer noopener");
			a.textContent = part.label;
			return a;
		}
		default:
			return renderTextRun(part, mentions, disposables);
	}
}

/** Shows inline Markdown in `parent`: the parts before the first change keep their nodes, and words grow in place. */
function mountInline(
	parent: HTMLElement,
	text: string,
	mentions: AnswerMentionsContext | undefined,
): MountedPart<string> {
	let shown: Array<{ part: InlinePart; node: Node; disposables: Array<() => void> }> = [];
	const drop = (from: number) => {
		for (const { node, disposables } of shown.splice(from)) {
			for (const fn of disposables) fn();
			parent.removeChild(node);
		}
	};
	const update = (next: string) => {
		const parts = parseInline(next, mentions);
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
	update(text);
	return {
		update,
		dispose() {
			for (const { disposables } of shown) for (const fn of disposables) fn();
			shown = [];
		},
	};
}
