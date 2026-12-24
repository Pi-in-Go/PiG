// Port of apps/p4/plugins/transcript/rows/nested-row.tsx
// Renders a script's standalone nested tool call as a card row, settled or live.

import { cardOf } from "../own-cards.ts";
import { createCallIcon, createCallWords } from "../call-words.ts";
import type { CallRef, NestedCall, ToolCardSpec } from "../types.ts";

export function renderNestedRow(
	call: CallRef,
	toolCallId: string,
	toolCards?: ReadonlyMap<string, ToolCardSpec>,
): HTMLElement | null {
	const nested = call.calls?.find((each) => each.toolCall === toolCallId);
	if (!nested) return null;
	return renderNestedCard(nested, cardOf(toolCards, nested.name));
}

export function renderLiveNestedRow(
	nested: NestedCall,
	toolCards?: ReadonlyMap<string, ToolCardSpec>,
): HTMLElement {
	return renderNestedCard(nested, cardOf(toolCards, nested.name));
}

function renderNestedCard(call: NestedCall, card?: ToolCardSpec): HTMLElement {
	const root = document.createElement("div");
	root.className = "pg-tr-card";
	root.dataset.status = call.status;
	root.dataset.transcriptShown = call.name;

	if (card?.renderDetail) {
		card.renderDetail(root, call);
		return root;
	}
	const head = document.createElement("div");
	head.className = "pg-tr-card-head";
	head.append(createCallIcon(card, call), createCallWords(card, call));
	root.appendChild(head);
	return root;
}
