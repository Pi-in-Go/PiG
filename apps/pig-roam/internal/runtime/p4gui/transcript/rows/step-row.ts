// Port of apps/p4/plugins/transcript/rows/step-row.tsx
// Collapsible/pressable ticker-style line for a single tool call step with status, call words, and failure extra.

import { createCallIcon, createCallWords, createExtra } from "../call-words.ts";
import { createIcon } from "../icon.ts";
import { cardOf } from "../own-cards.ts";
import { renderCallResultBlock, renderScriptDetail } from "../script-detail.ts";
import {
	type CallRef,
	CODEMODE_TOOL,
	msg,
	type ToolCall,
	type ToolCardSpec,
	type TranscriptContextValue,
} from "../types.ts";

/** `open` keeps the detail as the reader left it when the row is drawn again for a changed call. */
export function renderStepRow(call: CallRef, ctx: TranscriptContextValue, open?: boolean): HTMLElement {
	const wrap = document.createElement("div");
	wrap.className = "pg-tr-step-row";

	const card = call.kind === "call" ? cardOf(ctx.toolCards, call.name) : undefined;
	const status = call.status ?? (call.error ? "error" : ctx.busy ? "running" : "done");
	const failed = status === "error" || status === "interrupted";
	const toolCall: ToolCall = {
		toolCall: call.toolCall,
		name: call.name,
		args: call.args,
		output: call.output,
		error: call.error,
		status,
		calls: call.calls,
		images: call.images,
		durationMs: call.durationMs,
		details: call.details,
		kind: call.kind,
	};

	const btn = document.createElement("button");
	btn.type = "button";
	btn.className = "pg-tr-line";
	btn.dataset.transcriptStepRow = call.name;
	btn.dataset.status = status;

	// Where steps open beside the chat, the line opens them there and nothing under itself.
	const beside = ctx.onOpenSteps;
	let expanded = beside ? ctx.showingRun === call.toolCall : open ?? false;
	btn.setAttribute("aria-expanded", expanded ? "true" : "false");

	const main = document.createElement("span");
	main.className = "pg-tr-line-main";
	main.append(createCallIcon(card, toolCall), createCallWords(card, toolCall));

	if (failed) {
		const failureText =
			(status === "error" ? card?.failure?.(toolCall) : undefined) ??
			(status === "error" ? msg.statusError : msg.statusInterrupted);
		main.appendChild(createExtra(failureText, true));
	}

	const chevron = document.createElement("span");
	chevron.setAttribute("aria-hidden", "true");
	chevron.className = "pg-tr-line-end";
	chevron.append(createIcon("chevron"));
	btn.append(main, chevron);

	wrap.append(btn);
	if (beside) {
		btn.addEventListener("click", () => {
			beside({
				conversation: ctx.conversation,
				run: call.toolCall,
				step: call.toolCall,
				steps: [{ kind: "call", id: call.toolCall, call: toolCall }],
			});
		});
		return wrap;
	}

	const detailPanel = document.createElement("div");
	detailPanel.className = "pg-tr-thought-panel";
	detailPanel.dataset.stepDetail = call.toolCall;
	detailPanel.hidden = !expanded;

	const populateDetail = () => {
		if (detailPanel.childNodes.length > 0) return;
		if (call.name === CODEMODE_TOOL || (call.calls && call.calls.length > 0)) {
			detailPanel.appendChild(renderScriptDetail({ call: toolCall, toolCards: ctx.toolCards, onCopy: ctx.onCopy }));
		} else if (card?.renderDetail) {
			card.renderDetail(detailPanel, toolCall);
		} else {
			detailPanel.appendChild(renderCallResultBlock(toolCall, ctx.onCopy));
		}
	};
	if (expanded) populateDetail();

	btn.addEventListener("click", () => {
		expanded = !expanded;
		btn.setAttribute("aria-expanded", expanded ? "true" : "false");
		if (expanded) populateDetail();
		detailPanel.hidden = !expanded;
	});

	wrap.append(detailPanel);
	return wrap;
}
