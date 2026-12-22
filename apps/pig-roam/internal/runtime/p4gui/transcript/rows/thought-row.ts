// Port of apps/p4/plugins/transcript/rows/thought-row.tsx
// Collapsible thought row (closed at detail 3, open at detail 4), reporting shown time when committed.

import { createThoughtIcon, createThoughtWords } from "../call-words.ts";
import type { TranscriptEntry } from "../types.ts";

export function renderThoughtRow(opts: {
	readonly entry: TranscriptEntry;
	readonly open: boolean;
	readonly streaming?: boolean;
	readonly answeredAt?: number;
	readonly onShown?: (answeredAt: number) => void;
}): HTMLElement {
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
	main.append(createThoughtIcon(), createThoughtWords(Boolean(opts.streaming)));

	const chevron = document.createElement("span");
	chevron.setAttribute("aria-hidden", "true");
	chevron.textContent = isOpen ? "▾" : "▸";
	trigger.append(main, chevron);

	const panel = document.createElement("div");
	panel.id = panelId;
	panel.className = "pg-tr-thought-panel";
	panel.hidden = !isOpen;
	panel.textContent = (opts.entry.thinking ?? opts.entry.text).trim();

	trigger.addEventListener("click", () => {
		isOpen = !isOpen;
		trigger.setAttribute("aria-expanded", isOpen ? "true" : "false");
		chevron.textContent = isOpen ? "▾" : "▸";
		panel.hidden = !isOpen;
	});

	root.append(trigger, panel);
	return root;
}
