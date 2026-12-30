// Port of apps/p4/plugins/transcript/rows/results-row.tsx
// Renders tool result cards (inline after a call, or after an answer) outside collapsible run lines.

import { cardOf } from "../own-cards.ts";
import { renderCallResultBlock } from "../script-detail.ts";
import type { CallRef, ToolCall, ToolCardSpec } from "../types.ts";

export function renderResultsRow(opts: {
	readonly calls: readonly CallRef[];
	readonly inline: boolean;
	readonly toolCards?: ReadonlyMap<string, ToolCardSpec>;
	readonly onCopy?: (text: string) => void;
}): HTMLElement {
	const root = document.createElement("div");
	root.className = "pg-tr-results";
	root.dataset.transcriptResults = "";
	root.dataset.placed = opts.inline ? "inline" : "after";

	for (const ref of opts.calls) {
		const call: ToolCall = {
			toolCall: ref.toolCall,
			name: ref.name,
			args: ref.args,
			output: ref.output,
			error: ref.error,
			status: ref.status ?? (ref.error ? "error" : "done"),
			calls: ref.calls,
			images: ref.images,
			details: ref.details,
			kind: ref.kind,
		};
		const card = cardOf(opts.toolCards, ref.name);
		const wrap = document.createElement("div");
		wrap.className = "pg-tr-card";
		wrap.dataset.resultFor = ref.name;
		wrap.dataset.status = call.status;
		if (card?.renderResult) {
			card.renderResult(wrap, call, opts.inline);
		} else {
			wrap.appendChild(renderCallResultBlock(call, opts.onCopy));
		}
		root.appendChild(wrap);
	}
	return root;
}
