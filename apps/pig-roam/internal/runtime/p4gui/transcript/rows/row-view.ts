// Port of apps/p4/plugins/transcript/rows/row-view.tsx
// Dispatches any transcript row kind to its dedicated DOM renderer with simple reference memoization.

import { createAnswerMarkdown } from "../answer-markdown.ts";
import { renderScriptDetail } from "../script-detail.ts";
import {
	type AnyRow,
	copyText,
	formatClock,
	formatElapsed,
	msg,
	type TranscriptContextValue,
} from "../types.ts";
import { renderMarkerRow } from "./marker-row.ts";
import { renderLiveNestedRow, renderNestedRow } from "./nested-row.ts";
import { renderResultsRow } from "./results-row.ts";
import { renderStepRow } from "./step-row.ts";
import { renderThoughtRow } from "./thought-row.ts";

export interface RowRendererCache {
	render(row: AnyRow, ctx: TranscriptContextValue): HTMLElement;
	clear(): void;
}

export function createRowCache(): RowRendererCache {
	const cache = new WeakMap<AnyRow, HTMLElement>();
	return {
		render(row, ctx) {
			const hit = cache.get(row);
			if (hit) return hit;
			const el = renderRow(row, ctx);
			cache.set(row, el);
			return el;
		},
		clear() {
			// WeakMap clears automatically with unreferenced row objects.
		},
	};
}

export function renderRow(row: AnyRow, ctx: TranscriptContextValue): HTMLElement {
	switch (row.kind) {
		case "edge": {
			const el = document.createElement("div");
			el.className = "pg-tr-empty";
			el.dataset.transcriptEdge = "";
			el.textContent = msg.start;
			return el;
		}
		case "gap": {
			const btn = document.createElement("button");
			btn.type = "button";
			btn.className = "pg-tr-gap-btn";
			btn.dataset.transcriptGap = "";
			btn.textContent = `${msg.gap} (${row.count})`;
			if (row.onLoad) {
				btn.addEventListener("click", () => row.onLoad?.());
			} else {
				btn.disabled = true;
				btn.title = "History loader unavailable";
			}
			return btn;
		}
		case "user": {
			const wrap = document.createElement("article");
			wrap.className = "pg-tr-user-row";
			wrap.dataset.transcriptUserRow = row.entry.id;
			wrap.setAttribute("aria-label", row.entry.senderName ?? msg.you);
			const meta = document.createElement("div");
			meta.className = "pg-tr-user-meta";
			const who = document.createElement("span");
			who.textContent = row.entry.senderName ?? msg.you;
			meta.appendChild(who);
			if (row.entry.timestamp) {
				const time = document.createElement("span");
				time.textContent = formatClock(row.entry.timestamp);
				meta.appendChild(time);
			}
			const body = document.createElement("div");
			body.textContent = row.entry.text;
			wrap.append(meta, body);
			return wrap;
		}
		case "answer": {
			const wrap = document.createElement("article");
			wrap.className = "pg-tr-answer-row";
			wrap.dataset.transcriptAnswerRow = row.entry.id;
			const md = createAnswerMarkdown({
				text: row.entry.text,
				writing: false,
				mentions: ctx.mentions,
				onCopy: ctx.onCopy,
			});
			wrap.appendChild(md.el);
			const foot = document.createElement("div");
			foot.className = "pg-tr-answer-foot";
			foot.dataset.transcriptAnswerFoot = "";
			if (row.final) foot.dataset.arrived = "";
			const actions = document.createElement("div");
			actions.className = "pg-tr-answer-actions";
			const copyBtn = document.createElement("button");
			copyBtn.type = "button";
			copyBtn.className = "pg-tr-btn";
			copyBtn.dataset.answerCopy = "";
			copyBtn.textContent = msg.copyAnswer;
			copyBtn.addEventListener("click", () => {
				copyText(row.entry.text, ctx.onCopy);
				copyBtn.textContent = msg.copied;
			});
			actions.appendChild(copyBtn);
			if (ctx.onQuote) {
				const quoteBtn = document.createElement("button");
				quoteBtn.type = "button";
				quoteBtn.className = "pg-tr-btn";
				quoteBtn.dataset.answerQuote = "";
				quoteBtn.textContent = msg.quote;
				quoteBtn.addEventListener("click", () => {
					ctx.onQuote?.({ messageId: row.entry.id, text: row.entry.text });
				});
				actions.appendChild(quoteBtn);
			}
			foot.appendChild(actions);
			const ts = row.entry.answeredAt ?? row.entry.timestamp;
			if (ts !== undefined && Number.isFinite(ts)) {
				const timeEl = document.createElement("span");
				timeEl.className = "pg-tr-answer-time";
				timeEl.dataset.answerTime = "";
				timeEl.textContent = formatClock(ts);
				foot.appendChild(timeEl);
			}
			wrap.appendChild(foot);
			if (row.entry.answeredAt !== undefined) ctx.onShown?.(row.entry.answeredAt);
			return wrap;
		}
		case "activity": {
			const btn = document.createElement("button");
			btn.type = "button";
			btn.className = "pg-tr-line";
			btn.dataset.transcriptActivity = row.key;
			btn.dataset.status = row.state;
			const label = row.steps.length > 0 ? msg.stepsCount(row.steps.length) : msg.working;
			const extra = row.elapsedSec !== undefined ? ` · ${formatElapsed(row.elapsedSec)}` : "";
			btn.textContent = `${label}${extra}`;
			if (ctx.onOpenSteps) {
				btn.addEventListener("click", () => {
					const firstStep = row.steps[0]?.id ?? row.key;
					ctx.onOpenSteps?.({
						conversation: ctx.conversation,
						run: row.key,
						step: firstStep,
						steps: row.steps,
					});
				});
			} else {
				btn.disabled = true;
				btn.title = "Steps panel unavailable";
			}
			return btn;
		}
		case "working": {
			const el = document.createElement("div");
			el.className = "pg-tr-line";
			el.dataset.transcriptWorking = row.state;
			el.setAttribute("role", "status");
			el.textContent = row.state === "thinking" ? msg.thinking : msg.working;
			return el;
		}
		case "call": {
			const card = document.createElement("div");
			card.className = "pg-tr-card";
			card.dataset.transcriptCall = row.call.name;
			card.appendChild(
				renderScriptDetail({
					call: {
						toolCall: row.call.toolCall,
						name: row.call.name,
						args: row.call.args,
						output: row.call.output,
						error: row.call.error,
						status: row.call.status ?? "done",
						calls: row.call.calls,
						images: row.call.images,
					},
					toolCards: ctx.toolCards,
					onCopy: ctx.onCopy,
				}),
			);
			return card;
		}
		case "step":
			return renderStepRow(row.call, ctx);
		case "thought":
			return renderThoughtRow({
				entry: row.entry,
				open: row.open,
				streaming: row.streaming,
				answeredAt: row.answeredAt,
				onShown: ctx.onShown,
			});
		case "results":
			return renderResultsRow({
				calls: row.calls,
				inline: row.placed === "inline",
				toolCards: ctx.toolCards,
				onCopy: ctx.onCopy,
			});
		case "nested":
			return (
				renderNestedRow(row.call, row.toolCall, ctx.toolCards) ??
				document.createElement("span")
			);
		case "live-nested":
			return renderLiveNestedRow(row.nested, ctx.toolCards);
		case "entry": {
			const el = document.createElement("div");
			el.dataset.transcriptEntry = row.entry.kind ?? "custom";
			const custom = row.entry.kind ? ctx.entryRenderers?.get(row.entry.kind) : undefined;
			if (custom) {
				custom(el, row.entry);
			} else {
				el.textContent = row.entry.text;
			}
			return el;
		}
		case "marker":
			return renderMarkerRow(row.marks, Boolean(row.active), {
				label: row.label,
				detail: row.detail,
				attempt: row.attempt,
				maxAttempts: row.maxAttempts,
				semantic: row.semantic,
				entryId: row.entryId,
				summary: row.summary,
				onOpen: row.onOpen ?? ctx.onOpenMarker,
			});
		case "failed": {
			const el = document.createElement("div");
			el.className = "pg-tr-notice";
			el.dataset.semantic = "negative";
			el.dataset.transcriptFailed = row.entry.id;
			el.setAttribute("role", "alert");
			el.textContent = row.entry.error ? `${msg.answerFailed}: ${row.entry.error}` : msg.answerFailed;
			return el;
		}
		case "streaming": {
			const el = document.createElement("div");
			el.className = "pg-tr-answer-row";
			el.dataset.transcriptStreaming = row.key;
			el.appendChild(createAnswerMarkdown({ text: row.text, writing: true, mentions: ctx.mentions, onCopy: ctx.onCopy }).el);
			return el;
		}
		case "queued": {
			const el = document.createElement("article");
			el.className = "pg-tr-queued-row";
			el.dataset.transcriptQueued = row.item.id;
			el.dataset.mode = row.item.mode;
			el.dataset.pending = "true";
			el.setAttribute("aria-label", msg.you);

			const bubble = document.createElement("div");
			bubble.className = "pg-tr-queued-bubble";

			const body = document.createElement("div");
			body.className = "pg-tr-queued-text";
			body.textContent = row.item.text;

			const note = document.createElement("span");
			note.className = "pg-tr-said-note";
			note.dataset.transcriptNote = "";
			note.textContent = row.item.mode === "steer" ? msg.queuedSteer : msg.queuedFollowUp;

			bubble.append(body, note);
			el.appendChild(bubble);

			const onEdit = row.onEdit ?? ctx.onEditQueued;
			const onCancel = row.onCancel ?? ctx.onCancelQueued;
			if (onEdit || onCancel) {
				const footer = document.createElement("div");
				footer.className = "pg-tr-queued-footer";
				const actions = document.createElement("div");
				actions.className = "pg-tr-message-actions";
				actions.dataset.transcriptActions = "";
				if (onEdit) {
					const edit = document.createElement("button");
					edit.type = "button";
					edit.className = "pg-tr-btn pg-tr-queued-action";
					edit.dataset.transcriptAction = "edit";
					edit.setAttribute("aria-label", msg.editQueued);
					edit.textContent = msg.editQueued;
					edit.disabled = Boolean(row.disabled);
					edit.addEventListener("click", () => onEdit(row.item));
					actions.appendChild(edit);
				}
				if (onCancel) {
					const cancel = document.createElement("button");
					cancel.type = "button";
					cancel.className = "pg-tr-btn pg-tr-queued-action";
					cancel.dataset.transcriptAction = "cancel";
					cancel.setAttribute("aria-label", msg.cancelQueued);
					cancel.textContent = msg.cancelQueued;
					cancel.disabled = Boolean(row.disabled);
					cancel.addEventListener("click", () => onCancel(row.item));
					actions.appendChild(cancel);
				}
				footer.appendChild(actions);
				el.appendChild(footer);
			}
			return el;
		}
		case "compacting":
			return renderMarkerRow("compacted", true);
		case "run-failed": {
			const el = document.createElement("div");
			el.className = "pg-tr-notice";
			el.dataset.semantic = "negative";
			el.dataset.transcriptRunFailed = "";
			el.setAttribute("role", "alert");
			el.textContent = row.message ? `${msg.runFailed}: ${row.message}` : msg.runFailed;
			return el;
		}
	}
}
