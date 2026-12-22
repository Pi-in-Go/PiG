// Port of apps/p4/plugins/transcript/answer-markdown.tsx
// Pure-DOM Markdown renderer with mention/path chip resolution, fenced code blocks with copy buttons,
// safe URL validation, and streaming last-block marking. Pure DOM node construction only.

import { renderCodeOrMention, renderTextRun, tokenizeMentions } from "./answer-chips.ts";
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

/** Mounts a CSP-strict Markdown answer renderer with live update support. */
export function createAnswerMarkdown(opts: AnswerMarkdownOptions): MountedMarkdown {
	const root = document.createElement("div");
	root.className = "pg-tr-md";
	root.dataset.answerMarkdown = "";
	let disposables: Array<() => void> = [];

	const clearDisposables = () => {
		for (const fn of disposables) fn();
		disposables = [];
	};

	const render = (rawText: string, writing: boolean) => {
		clearDisposables();
		root.dataset.writing = writing ? "true" : "false";
		const blocks = splitBlocks(rawText);
		const nodes: Node[] = [];
		for (let i = 0; i < blocks.length; i++) {
			const block = blocks[i]!;
			const isLast = i === blocks.length - 1;
			const node = renderBlock(block, opts.mentions, opts.onCopy, disposables);
			if (writing && isLast) node.dataset.streamingBlock = "true";
			nodes.push(node);
		}
		root.replaceChildren(...nodes);
	};

	render(opts.text, Boolean(opts.writing));

	return {
		el: root,
		update(nextText, nextWriting = false) {
			render(nextText, nextWriting);
		},
		dispose() {
			clearDisposables();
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

function splitBlocks(src: string): MdBlock[] {
	const lines = src.replace(/\r\n/g, "\n").split("\n");
	const out: MdBlock[] = [];
	let i = 0;
	while (i < lines.length) {
		const line = lines[i]!;
		if (!line.trim()) {
			i++;
			continue;
		}
		const fence = line.match(/^```([^\s`]*)\s*$/);
		if (fence) {
			const lang = fence[1] ?? "";
			const buf: string[] = [];
			i++;
			while (i < lines.length && !/^```\s*$/.test(lines[i]!)) {
				buf.push(lines[i]!);
				i++;
			}
			if (i < lines.length) i++;
			out.push({ kind: "code", lang, code: buf.join("\n") });
			continue;
		}
		const heading = line.match(/^(#{1,6})\s+(.*)$/);
		if (heading) {
			out.push({ kind: "heading", level: heading[1]!.length, text: heading[2]! });
			i++;
			continue;
		}
		if (line.startsWith(">")) {
			const buf: string[] = [];
			while (i < lines.length && lines[i]!.startsWith(">")) {
				buf.push(lines[i]!.replace(/^>\s?/, ""));
				i++;
			}
			out.push({ kind: "blockquote", text: buf.join("\n") });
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
			out.push({ kind: "table", headers, rows });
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
			out.push({ kind: "list", ordered, items });
			continue;
		}
		const buf: string[] = [];
		while (i < lines.length && lines[i]!.trim() && !/^(```|#{1,6}\s|>|\s*[-*+]\s|\s*\d+\.\s)/.test(lines[i]!)) {
			buf.push(lines[i]!);
			i++;
		}
		out.push({ kind: "paragraph", text: buf.join("\n") });
	}
	return out;
}

function isTableHeader(lines: string[], idx: number): boolean {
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

function renderBlock(
	block: MdBlock,
	mentions: AnswerMentionsContext | undefined,
	onCopy: ((text: string) => void) | undefined,
	disposables: Array<() => void>,
): HTMLElement {
	switch (block.kind) {
		case "code": {
			const wrap = document.createElement("div");
			wrap.className = "pg-tr-md-codeblock";
			const head = document.createElement("div");
			head.className = "pg-tr-md-codehead";
			const langEl = document.createElement("span");
			langEl.textContent = block.lang || "text";
			const copyBtn = document.createElement("button");
			copyBtn.type = "button";
			copyBtn.className = "pg-tr-btn";
			copyBtn.dataset.copyCode = "";
			copyBtn.textContent = msg.copy;
			copyBtn.addEventListener("click", () => {
				copyText(block.code, onCopy);
				copyBtn.textContent = msg.copied;
			});
			head.append(langEl, copyBtn);
			const pre = document.createElement("pre");
			const code = document.createElement("code");
			code.textContent = block.code;
			pre.appendChild(code);
			wrap.append(head, pre);
			return wrap;
		}
		case "heading": {
			const tag = `h${Math.min(6, Math.max(1, block.level))}`;
			const el = document.createElement(tag);
			appendInline(el, block.text, mentions, disposables);
			return el;
		}
		case "blockquote": {
			const el = document.createElement("blockquote");
			appendInline(el, block.text, mentions, disposables);
			return el;
		}
		case "list": {
			const el = document.createElement(block.ordered ? "ol" : "ul");
			for (const item of block.items) {
				const li = document.createElement("li");
				appendInline(li, item, mentions, disposables);
				el.appendChild(li);
			}
			return el;
		}
		case "table": {
			const table = document.createElement("table");
			table.className = "pg-tr-md-table";
			const thead = document.createElement("thead");
			const htr = document.createElement("tr");
			for (const h of block.headers) {
				const th = document.createElement("th");
				appendInline(th, h, mentions, disposables);
				htr.appendChild(th);
			}
			thead.appendChild(htr);
			const tbody = document.createElement("tbody");
			for (const row of block.rows) {
				const tr = document.createElement("tr");
				for (const cell of row) {
					const td = document.createElement("td");
					appendInline(td, cell, mentions, disposables);
					tr.appendChild(td);
				}
				tbody.appendChild(tr);
			}
			table.append(thead, tbody);
			return table;
		}
		case "paragraph": {
			const p = document.createElement("p");
			appendInline(p, block.text, mentions, disposables);
			return p;
		}
	}
}

function appendInline(
	parent: HTMLElement,
	text: string,
	mentions: AnswerMentionsContext | undefined,
	disposables: Array<() => void>,
): void {
	let last = 0;
	INLINE_RE.lastIndex = 0;
	let match: RegExpExecArray | null;
	while ((match = INLINE_RE.exec(text)) !== null) {
		const token = match[0];
		const idx = match.index;
		if (idx > last) {
			appendPlainWithMentions(parent, text.slice(last, idx), mentions, disposables);
		}
		if (token.startsWith("`") && token.endsWith("`")) {
			parent.appendChild(renderCodeOrMention(token.slice(1, -1), mentions, disposables));
		} else if (token.startsWith("**") && token.endsWith("**")) {
			const strong = document.createElement("strong");
			appendPlainWithMentions(strong, token.slice(2, -2), mentions, disposables);
			parent.appendChild(strong);
		} else if (token.startsWith("*") && token.endsWith("*")) {
			const em = document.createElement("em");
			appendPlainWithMentions(em, token.slice(1, -1), mentions, disposables);
			parent.appendChild(em);
		} else if (token.startsWith("~~") && token.endsWith("~~")) {
			const del = document.createElement("del");
			appendPlainWithMentions(del, token.slice(2, -2), mentions, disposables);
			parent.appendChild(del);
		} else if (token.startsWith("[")) {
			const linkMatch = token.match(/^\[([^\]]+)\]\(([^)]+)\)$/);
			if (linkMatch) {
				const label = linkMatch[1]!;
				const href = safeUrl(linkMatch[2]!);
				if (href) {
					const a = document.createElement("a");
					a.className = "pg-tr-md-link";
					a.href = href;
					a.setAttribute("rel", "noreferrer noopener");
					a.textContent = label;
					parent.appendChild(a);
				} else {
					parent.appendChild(document.createTextNode(label));
				}
			}
		}
		last = idx + token.length;
	}
	if (last < text.length) {
		appendPlainWithMentions(parent, text.slice(last), mentions, disposables);
	}
}

function appendPlainWithMentions(
	parent: HTMLElement,
	text: string,
	mentions: AnswerMentionsContext | undefined,
	disposables: Array<() => void>,
): void {
	for (const run of tokenizeMentions(text, mentions)) {
		parent.appendChild(renderTextRun(run, mentions, disposables));
	}
}
