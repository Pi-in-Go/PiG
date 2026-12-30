// Port of apps/p4/plugins/transcript/script-detail.tsx
// Code mode tool card detail: call count & failure summary, nested calls described by their own tool cards,
// and the script's output/error/images block.

import { createCallIcon, createCallWords } from "./call-words.ts";
import { createCodeSection } from "./code-section.ts";
import { cardOf } from "./own-cards.ts";
import { createTimelineRoot, createTimelineSection, type TimelineStatus } from "./stand-ins/timeline.ts";
import { CODEMODE_TOOL, formatStepTime, msg, safeUrl, type NestedCall, type ToolCall, type ToolCardSpec } from "./types.ts";

const SAFE_DATA_IMAGE_RE = /^data:image\/(png|jpeg|jpg|gif|webp);base64,[A-Za-z0-9+/=]+$/i;

function safeImageUrl(src: string): string | null {
	const clean = String(src ?? "").trim();
	if (!clean) return null;
	if (SAFE_DATA_IMAGE_RE.test(clean)) return clean;
	return safeUrl(clean);
}

export interface ScriptDetailOptions {
	readonly call: ToolCall;
	readonly toolCards?: ReadonlyMap<string, ToolCardSpec>;
	readonly onCopy?: (text: string) => void;
}

export function renderScriptDetail(opts: ScriptDetailOptions): HTMLElement {
	const { call, toolCards, onCopy } = opts;
	const root = document.createElement("div");
	root.className = "pg-tr-script-detail";
	root.dataset.transcriptScript = "";

	const calls = call.calls ?? [];
	const failed = calls.filter((n) => n.status === "error").length;

	if (calls.length > 0) {
		const timeline = createTimelineRoot();
		for (const nested of calls) {
			const card = cardOf(toolCards, nested.name);
			const panel = document.createElement("div");
			panel.className = "pg-tr-step-parts";
			const said = nested.status === "error" ? undefined : card?.describe?.(nested)?.description;
			if (said) panel.appendChild(quietLine(said));
			appendCallParts(panel, nested, card, onCopy);
			const item = timeline.addItem({
				id: nested.toolCall,
				status: timelineStatus(nested),
				icon: createCallIcon(card, nested),
				title: createCallWords(card, nested),
				end: createStepEnd(card, nested),
				panelContent: panel,
			});
			item.el.dataset.transcriptNested = nested.name;
		}
		const section = createTimelineSection(msg.scriptCalls(calls.length, failed), timeline.el);
		section.children[0]!.setAttribute("data-transcript-script-calls", "");
		root.appendChild(section);
	}
	root.appendChild(renderCallResultBlock(call, onCopy));
	return root;
}

function quietLine(text: string): HTMLElement {
	const line = document.createElement("p");
	line.className = "pg-tr-card-caption";
	line.textContent = text;
	return line;
}

export function timelineStatus(call: ToolCall | NestedCall): TimelineStatus {
	if (call.status === "error" || call.status === "interrupted") return "failed";
	return call.status === "running" || call.status === "pending" ? "running" : "done";
}

/** What stays at the end of a call's title line: how it failed and how long it took. */
export function createStepEnd(card: ToolCardSpec | undefined, call: ToolCall | NestedCall): HTMLElement | undefined {
	const word = call.status === "error" ? card?.failure?.(call) ?? msg.statusError
		: call.status === "interrupted" ? msg.statusInterrupted : undefined;
	if (word === undefined && call.durationMs === undefined) return undefined;
	const end = document.createElement("span");
	if (word !== undefined) {
		const failure = document.createElement("span");
		failure.className = "pg-tr-step-failure";
		failure.textContent = word;
		end.append(failure);
	}
	if (call.durationMs !== undefined) {
		const time = document.createElement("span");
		time.dataset.stepTime = "";
		time.textContent = `${word === undefined ? "" : " · "}${formatStepTime(call.durationMs)}`;
		end.append(time);
	}
	return end;
}

/** An opened call's parts: its card's, else its input and what it gave back. */
export function appendCallParts(
	el: HTMLElement,
	call: ToolCall | NestedCall,
	card: ToolCardSpec | undefined,
	onCopy?: (text: string) => void,
): void {
	if (card?.renderInput) card.renderInput(el, call);
	else if (!card?.renderDetail) {
		const args = typeof call.args === "string" ? call.args : call.args === undefined ? "" : JSON.stringify(call.args, null, 2);
		if (args.trim() && args.trim() !== "{}") {
			el.appendChild(createCodeSection({ label: call.name === CODEMODE_TOOL ? msg.script : msg.input, code: indented(args), of: { language: call.name === CODEMODE_TOOL ? "javascript" : "json" }, onCopy }));
		}
	}
	if (!card?.renderDetail) {
		el.appendChild(renderCallResultBlock(call, onCopy));
		return;
	}
	card.renderDetail(el, call);
	if (timelineStatus(call) === "running") el.appendChild(quietLine(msg.runningNow));
}

/** Arguments kept as one line of JSON, laid out to be read; anything else as it is. */
function indented(args: string): string {
	try {
		return JSON.stringify(JSON.parse(args), null, 2);
	} catch {
		return args;
	}
}

export function renderCallResultBlock(call: ToolCall | NestedCall, onCopy?: (text: string) => void): HTMLElement {
	const wrap = document.createElement("div");
	wrap.className = "pg-tr-call-result";
	const text = call.error ?? call.output ?? "";
	if (!text && (!call.images || call.images.length === 0)) {
		wrap.appendChild(quietLine(call.status === "running" || call.status === "pending" ? msg.runningNow : msg.noOutput));
		return wrap;
	}
	if (text) {
		wrap.appendChild(createCodeSection({ label: call.error ? msg.error : msg.output, code: text, error: Boolean(call.error), onCopy }));
	}
	if (call.images && call.images.length > 0) {
		const gallery = document.createElement("div");
		gallery.className = "pg-tr-images";
		for (const img of call.images) {
			const cleanSrc = safeImageUrl(img.src);
			if (!cleanSrc) continue;
			const el = document.createElement("img");
			el.src = cleanSrc;
			el.alt = img.alt ?? msg.images(call.images.length);
			gallery.appendChild(el);
		}
		if (gallery.children.length > 0) {
			wrap.appendChild(gallery);
		}
	}
	return wrap;
}
