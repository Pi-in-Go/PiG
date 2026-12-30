// SPDX-License-Identifier: MIT
// A sent message past 12 lines shows 12, the last fading out, with "Show more" under it, as Elanor's `Message.Text`.
// Only the height is limited, so finding in the page, copying and assistive technology get the whole text.

import { parseInline, plainText } from "../markdown_blocks.ts";
import { msg } from "../types.ts";

const decide = new WeakMap<Element, () => void>();
// The observer holds what it watches weakly: a row that is gone needs no word here. It answers before the first paint.
let sizes: ResizeObserver | undefined;

// The durable prompt records uploaded files as [Attachment: name (path)]. Recognize only the
// server's receipt form. It's text, not authority to open a path or to retrieve an upload.
function uploadName(line: string): string | undefined {
	if (!line.startsWith("[Attachment: ") || !line.endsWith(")]")) return;
	const path = line.search(/ \((?:[A-Za-z]:)?[\\/]/);
	if (path < 0) return;
	const name = line.slice("[Attachment: ".length, path);
	const stored = /[\\/]attachments[\\/]att-[0-9a-f]{16}-([\w.-]+)\)\]$/.exec(line);
	if (stored && stored[1] === name.replace(/[^\w.-]/gu, "_")) return name;
}

/** A sent message's own text is literal, including > lines in fenced code. Only references read as plain Markdown. */
function saidText(words: HTMLElement, text: string): void {
	if (!/^ {0,3}>|^\[Attachment: /m.test(text)) {
		words.textContent = text;
		return;
	}
	const lines = text.split("\n");
	let fence: string | undefined;
	let start = 0;
	const flush = (end: number) => {
		const own = lines.slice(start, end).join("\n").trim();
		if (!own) return;
		const para = document.createElement("div");
		para.textContent = own;
		words.appendChild(para);
	};
	for (let i = 0; i < lines.length; i++) {
		const line = lines[i]!;
		const marker = /^ {0,3}(`{3,}|~{3,})/.exec(line)?.[1];
		if (fence) {
			if (marker && marker[0] === fence[0] && marker.length >= fence.length && line.trim() === marker) fence = undefined;
			continue;
		}
		if (marker) {
			fence = marker;
			continue;
		}
		const file = uploadName(line);
		if (file) {
			flush(i);
			const label = document.createElement("bdi");
			label.className = "pg-tr-sent-file";
			label.textContent = file;
			words.appendChild(label);
		} else if (/^ {0,3}>/.test(line)) {
			flush(i);
			const reference = document.createElement("blockquote");
			reference.dataset.transcriptQuoted = "";
			const from = i;
			while (i + 1 < lines.length && /^ {0,3}>/.test(lines[i + 1]!)) i++;
			const quote = lines.slice(from, i + 1).map((part) => part.replace(/^ {0,3}> ?/, "")).join("\n");
			const prose = quote.replace(/^ {0,3}(?:`{3,}|~{3,}).*$/gm, "")
				.replace(/^ {0,3}(?:#{1,6} |[-*+] |[0-9]+[.)] |(?:> ?)+)/gm, "");
			reference.textContent = plainText(parseInline(prose)).replace(/\s+/g, " ").trim() || quote;
			words.appendChild(reference);
		} else continue;
		start = i + 1;
	}
	if (!start) words.textContent = text;
	else flush(lines.length);
}

/** The nodes of `text`: its words and, once they are cut, the button after them. */
export function longText(text: string): readonly [HTMLElement, HTMLElement] {
	const body = document.createElement("div");
	body.className = "pg-tr-user-text";
	const words = document.createElement("div");
	saidText(words, text);
	body.appendChild(words);

	const button = document.createElement("button");
	button.type = "button";
	button.className = "pg-tr-user-more";
	button.dataset.showMore = "";
	button.hidden = true;
	let open = false;
	const show = () => {
		if (open) body.dataset.expanded = "";
		else delete body.dataset.expanded;
		button.textContent = open ? msg.showLess : msg.showMore;
		button.setAttribute("aria-expanded", String(open));
	};
	show();
	button.addEventListener("click", () => {
		open = !open;
		show();
		// What is left of a message that was read to its end stays in view.
		if (!open) body.scrollIntoView({ block: "nearest" });
	});

	if (typeof ResizeObserver === "function") {
		sizes ??= new ResizeObserver((entries) => {
			for (const target of new Set(entries.map((entry) => entry.target))) decide.get(target)?.();
		});
		decide.set(words, () => {
			const line = Number.parseFloat(getComputedStyle(words).lineHeight) || 24;
			const long = words.offsetHeight > line * 12.5;
			button.hidden = !long;
			if (long) body.dataset.truncated = "";
			else delete body.dataset.truncated;
		});
		sizes.observe(words);
	}
	return [body, button];
}
