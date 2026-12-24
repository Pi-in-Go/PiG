// Port of apps/p4/plugins/transcript/rows/row-view.tsx
// Dispatches any transcript row kind to its dedicated DOM renderer, and keeps a list of rows mounted by key.

import { longText } from "./long-text.ts";
import { createAnswerMarkdown } from "../answer-markdown.ts";
import { activityWords, createCallWords, createExtra, createNoteWords, createThoughtWords } from "../call-words.ts";
import { createIcon, setIcon } from "../icon.ts";
import { holdFocus, sameData } from "../live.ts";
import { cardOf } from "../own-cards.ts";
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
import { mountThoughtRow } from "./thought-row.ts";

type RowOf<K extends AnyRow["kind"]> = Extract<AnyRow, { kind: K }>;

interface MountedRow {
	readonly el: HTMLElement;
	/** Shows `next` in place; false when the row must be drawn again. */
	readonly update?: (next: AnyRow, ctx: TranscriptContextValue) => boolean;
	readonly dispose?: () => void;
	readonly setShowingRun?: (run: string | undefined) => void;
}

export interface RowRendererCache {
	/** Makes `parent` show exactly `rows`, touching only the rows whose data changed. */
	sync(parent: HTMLElement, rows: readonly AnyRow[], ctx: TranscriptContextValue): void;
	/** Marks the row holding step `run` as the one whose steps are open. */
	setShowingRun(run: string | undefined): void;
	clear(): void;
}

export function createRowCache(): RowRendererCache {
	type Entry = { row: AnyRow; busy: boolean; mounted: MountedRow };
	let shown = new Map<string, Entry>();
	const dispose = (entry: Entry) => entry.mounted.dispose?.();

	return {
		sync(parent, rows, ctx) {
			const old = shown;
			const next = new Map<string, Entry>();
			for (const row of rows) {
				// Two notices of one millisecond share an id, so a key counts its earlier uses.
				let key = row.key;
				for (let n = 2; next.has(key); n++) key = `${row.key}#${n}`;
				let was = old.get(key) ? key : undefined;
				// The answer a stream ends in takes over the row it streamed into.
				if (!was && row.kind === "answer" && old.has(`s-${row.entry.id}`)) was = `s-${row.entry.id}`;
				const entry = was === undefined ? undefined : old.get(was)!;
				if (was !== undefined) old.delete(was);
				if (!entry) {
					next.set(key, { row, busy: ctx.busy, mounted: mountRow(row, ctx) });
					continue;
				}
				next.set(key, entry);
				// A step without a status of its own shows the conversation's.
				const same = sameData(entry.row, row) &&
					(row.kind !== "step" || row.call.status !== undefined || entry.busy === ctx.busy);
				if (!same && !entry.mounted.update?.(row, ctx)) {
					const { el } = entry.mounted;
					const refocus = holdFocus(el);
					const open = row.kind === "step"
						? el.querySelector("[data-transcript-step-row]")?.getAttribute("aria-expanded") === "true"
						: undefined;
					dispose(entry);
					entry.mounted = row.kind === "step" ? { el: renderStepRow(row.call, ctx, open) } : mountRow(row, ctx);
					parent.insertBefore(entry.mounted.el, el);
					el.remove();
					refocus(entry.mounted.el);
				}
				entry.row = row;
				entry.busy = ctx.busy;
			}
			for (const gone of old.values()) {
				dispose(gone);
				gone.mounted.el.remove();
			}
			shown = next;
			let at = 0;
			for (const { mounted } of next.values()) {
				if (parent.childNodes[at] !== mounted.el) parent.insertBefore(mounted.el, parent.childNodes[at] ?? null);
				at++;
			}
		},
		setShowingRun(run) {
			for (const { row, mounted } of shown.values()) {
				if (row.kind === "step") {
					mounted.el.querySelector("[data-transcript-step-row]")?.setAttribute("aria-expanded", String(row.call.toolCall === run));
				} else mounted.setShowingRun?.(run);
			}
		},
		clear() {
			for (const entry of shown.values()) {
				dispose(entry);
				entry.mounted.el.remove();
			}
			shown = new Map();
		},
	};
}

function mountRow(row: AnyRow, ctx: TranscriptContextValue): MountedRow {
	switch (row.kind) {
		case "answer":
		case "streaming":
			return mountAnswer(row, ctx);
		case "activity":
			return mountActivity(row, ctx);
		case "thought": {
			const thought = mountThoughtRow({ ...row, onShown: ctx.onShown });
			return {
				el: thought.el,
				update(next) {
					if (next.kind !== "thought" || next.open !== row.open || next.entry.id !== row.entry.id) return false;
					thought.update(next.entry, Boolean(next.streaming));
					return true;
				},
			};
		}
		default:
			return { el: renderRow(row, ctx) };
	}
}

/** An answer, streaming or finished. The stream's row becomes the finished answer's, so what was read stays put. */
function mountAnswer(start: RowOf<"answer"> | RowOf<"streaming">, ctx: TranscriptContextValue): MountedRow {
	const el = document.createElement("article");
	el.className = "pg-tr-answer-row";
	el.setAttribute("data-transcript-answer", "final");
	const md = createAnswerMarkdown({
		text: start.kind === "answer" ? start.entry.text : start.text,
		writing: start.kind === "streaming",
		mentions: ctx.mentions,
		onCopy: ctx.onCopy,
	});
	el.appendChild(md.el);
	const finish = (row: RowOf<"answer">, now: TranscriptContextValue) => {
		el.dataset.transcriptAnswerRow = row.entry.id;
		// What is written between two steps isn't the answer yet, so there is nothing to copy or quote.
		if (row.final) el.appendChild(renderAnswerFoot(row, now));
		if (row.entry.answeredAt !== undefined) now.onShown?.(row.entry.answeredAt);
	};
	let streaming = start.kind === "streaming";
	if (start.kind === "answer") finish(start, ctx);
	else el.dataset.transcriptStreaming = start.key;
	return {
		el,
		update(next, now) {
			if (!streaming) return false;
			if (next.kind === "streaming") {
				md.update(next.text, true);
				return true;
			}
			if (next.kind !== "answer") return false;
			streaming = false;
			delete el.dataset.transcriptStreaming;
			md.update(next.entry.text, false);
			finish(next, now);
			return true;
		},
		dispose: md.dispose,
	};
}

function renderAnswerFoot(row: RowOf<"answer">, ctx: TranscriptContextValue): HTMLElement {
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
	setIcon(copyBtn, "copy", msg.copyAnswer);
	copyBtn.addEventListener("click", () => {
		copyText(row.entry.text, ctx.onCopy);
		setIcon(copyBtn, "check", msg.copied);
	});
	actions.appendChild(copyBtn);
	if (ctx.onQuote) {
		const quoteBtn = document.createElement("button");
		quoteBtn.type = "button";
		quoteBtn.className = "pg-tr-btn";
		quoteBtn.dataset.answerQuote = "";
		setIcon(quoteBtn, "quote", msg.quote);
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
	return foot;
}

function workingMark(): HTMLElement {
	const mark = document.createElement("span");
	mark.dataset.transcriptWorking = "";
	mark.className = "pg-tr-working";
	mark.setAttribute("aria-hidden", "true");
	return mark;
}

function mountActivity(start: RowOf<"activity">, ctx: TranscriptContextValue): MountedRow {
	let row = start;
	const btn = document.createElement("button");
	btn.type = "button";
	btn.className = "pg-tr-line";
	btn.dataset.transcriptActivity = row.key;
	const time = document.createElement("span");
	const end = document.createElement("span");
	end.className = "pg-tr-line-end";
	end.setAttribute("aria-hidden", "true");
	end.append(time);
	if (ctx.onOpenSteps) end.append(createIcon("chevron"));
	let timer: ReturnType<typeof setInterval> | undefined;
	// Counting writes only its own text, so the line's words and a reader's selection stay.
	const count = () => {
		if (row.startedAt !== undefined) time.textContent = formatElapsed(Date.now() - row.startedAt);
	};
	let showing = ctx.showingRun;
	const mark = () => {
		if (ctx.onOpenSteps) btn.setAttribute("aria-expanded", String(row.steps.some((step) => step.id === showing)));
	};
	let words: HTMLElement | undefined;
	const show = () => {
		btn.dataset.status = row.state;
		const last = row.steps.at(-1);
		const next = document.createElement("span");
		next.className = "pg-tr-line-main";
		if (last && row.state !== "running") {
			const calls = row.steps.flatMap((step) => (step.kind === "call" ? [step.call] : []));
			const failed = calls.filter((call) => call.status === "error").length;
			next.append(activityWords(calls, ctx.toolCards), createExtra(msg.stepsCount(row.steps.length)));
			if (failed) next.append(createExtra(msg.failures(failed), true));
		} else if (last) {
			next.append(
				workingMark(),
				last.kind === "call" ? createCallWords(cardOf(ctx.toolCards, last.call.name), last.call)
					: last.kind === "thought" ? createThoughtWords(Boolean(last.streaming)) : createNoteWords(),
			);
		} else next.textContent = msg.working;
		// Replacing equal words would drop a reader's selection while the run streams.
		if (words?.textContent !== next.textContent) {
			btn.replaceChildren(next, end);
			words = next;
		}
		mark();
		if (row.state === "running" && row.startedAt !== undefined) {
			count();
			timer ??= setInterval(count, 1000);
			return;
		}
		clearInterval(timer);
		timer = undefined;
		time.textContent = row.startedAt !== undefined && row.endedAt !== undefined
			? formatElapsed(row.endedAt - row.startedAt) : "";
	};
	show();
	if (ctx.onOpenSteps) {
		btn.addEventListener("click", () => {
			ctx.onOpenSteps?.({ conversation: ctx.conversation, run: row.steps[0]?.id ?? row.key, steps: row.steps });
		});
	} else {
		btn.disabled = true;
		btn.title = "Steps panel unavailable";
	}
	return {
		el: btn,
		update(next) {
			if (next.kind !== "activity") return false;
			row = next;
			show();
			return true;
		},
		dispose: () => clearInterval(timer),
		setShowingRun(run) {
			showing = run;
			mark();
		},
	};
}

/** A failure as Elanor's Notice words it: what happened, and its reason in small print below. */
function fillFailure(el: HTMLElement, title: string, detail?: string): void {
	el.setAttribute("role", "alert");
	const what = document.createElement("div");
	what.className = "pg-tr-failure-title";
	what.textContent = title;
	el.append(createIcon("alert"), what);
	if (!detail) return;
	const why = document.createElement("div");
	why.className = "pg-tr-failure-detail";
	why.textContent = detail;
	el.appendChild(why);
}

export function renderRow(row: AnyRow, ctx: TranscriptContextValue): HTMLElement {
	switch (row.kind) {
		case "edge": {
			const el = document.createElement("div");
			el.className = "pg-tr-edge";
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
			if (row.entry.senderName) {
				const who = document.createElement("span");
				who.textContent = row.entry.senderName;
				meta.appendChild(who);
			}
			if (row.entry.timestamp) {
				const time = document.createElement("span");
				time.textContent = formatClock(row.entry.timestamp);
				meta.appendChild(time);
			}
			wrap.append(...longText(row.entry.text), meta);
			return wrap;
		}
		case "answer":
		case "activity":
		case "thought":
		case "streaming":
			return mountRow(row, ctx).el;
		case "working": {
			const el = document.createElement("div");
			el.className = "pg-tr-line";
			el.setAttribute("role", "status");
			el.append(workingMark(), row.state === "thinking" ? msg.thinking : msg.working);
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
						details: row.call.details,
					},
					toolCards: ctx.toolCards,
					onCopy: ctx.onCopy,
				}),
			);
			return card;
		}
		case "step":
			return renderStepRow(row.call, ctx);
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
			el.className = "pg-tr-failure";
			el.dataset.semantic = "negative";
			el.dataset.transcriptFailed = row.entry.id;
			fillFailure(el, msg.answerFailed, row.entry.error);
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

			bubble.append(...longText(row.item.prompt ?? row.item.text));
			if (row.noted !== false) {
				const note = document.createElement("span");
				note.className = "pg-tr-said-note";
				note.dataset.transcriptNote = "";
				note.textContent = row.item.mode === "steer" ? msg.queuedSteer : msg.queuedFollowUp;
				bubble.append(note);
			}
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
					setIcon(edit, "edit", msg.editQueued);
					edit.disabled = Boolean(row.disabled);
					edit.addEventListener("click", () => onEdit(row.item));
					actions.appendChild(edit);
				}
				if (onCancel) {
					const cancel = document.createElement("button");
					cancel.type = "button";
					cancel.className = "pg-tr-btn pg-tr-queued-action";
					cancel.dataset.transcriptAction = "cancel";
					setIcon(cancel, "close", msg.cancelQueued);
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
			el.className = "pg-tr-failure";
			el.dataset.semantic = "negative";
			el.dataset.transcriptRunFailed = "";
			fillFailure(el, msg.runFailed, row.message);
			return el;
		}
	}
}
