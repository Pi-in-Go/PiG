// Port of apps/p4/plugins/transcript/rows/thought-row.tsx
// Collapsible thought row (closed at detail 3, open at detail 4), reporting shown time when committed.

import { createThoughtIcon, createThoughtWords } from "../call-words.ts";
import { growText } from "../live.ts";
import type { TranscriptEntry } from "../types.ts";

export interface ThoughtRowOptions {
	readonly entry: TranscriptEntry;
	readonly open: boolean;
	readonly streaming?: boolean;
	readonly answeredAt?: number;
	readonly onShown?: (answeredAt: number) => void;
}

export function renderThoughtRow(opts: ThoughtRowOptions): HTMLElement {
	return mountThoughtRow(opts).el;
}

/** A thought row whose words and text follow `update`; whether it is open stays the reader's choice. */
export function mountThoughtRow(opts: ThoughtRowOptions): {
	readonly el: HTMLElement;
	readonly update: (entry: TranscriptEntry, streaming: boolean) => void;
} {
	const root = document.createElement("div");
	root.className = "pg-tr-thought-row";
	let isOpen = opts.open;

	if (opts.answeredAt !== undefined) {
		opts.onShown?.(opts.answeredAt);
	}

	const panelId = `pg-tr-thought-${opts.entry.id}`;
	const trigger = document.createElement("button");
	trigger.type = "button";
	trigger.className = "pg-tr-line";
	trigger.dataset.transcriptThoughtRow = "";
	trigger.setAttribute("aria-expanded", isOpen ? "true" : "false");
	trigger.setAttribute("aria-controls", panelId);

	const main = document.createElement("span");
	main.className = "pg-tr-line-main";
	let streaming = Boolean(opts.streaming);
	let words = createThoughtWords(streaming);
	main.append(createThoughtIcon(), words);

	const chevron = document.createElement("span");
	chevron.setAttribute("aria-hidden", "true");
	chevron.textContent = isOpen ? "▾" : "▸";
	trigger.append(main, chevron);

	const panel = document.createElement("div");
	panel.id = panelId;
	panel.className = "pg-tr-thought-panel";
	panel.hidden = !isOpen;
	const shown = (entry: TranscriptEntry) => (entry.thinking ?? entry.text).trim();
	const text = document.createTextNode(shown(opts.entry));
	panel.appendChild(text);

	trigger.addEventListener("click", () => {
		isOpen = !isOpen;
		trigger.setAttribute("aria-expanded", isOpen ? "true" : "false");
		chevron.textContent = isOpen ? "▾" : "▸";
		panel.hidden = !isOpen;
	});

	root.append(trigger, panel);
	return {
		el: root,
		update(entry, nextStreaming) {
			growText(text, shown(entry));
			if (nextStreaming === streaming) return;
			streaming = nextStreaming;
			words.remove();
			words = createThoughtWords(streaming);
			main.appendChild(words);
		},
	};
}
