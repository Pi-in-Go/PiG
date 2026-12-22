// Port of apps/p4/plugins/transcript/script-detail.tsx
// Code mode tool card detail: call count & failure summary, nested calls described by their own tool cards,
// and the script's output/error/images block.

import { createCallIcon, createCallWords } from "./call-words.ts";
import { copyText, msg, safeUrl, type NestedCall, type ToolCall, type ToolCardSpec } from "./types.ts";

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

	const caption = document.createElement("div");
	caption.className = "pg-tr-card-caption";
	caption.dataset.transcriptScriptCalls = "";
	caption.textContent = msg.scriptCalls(calls.length, failed);
	root.appendChild(caption);

	for (const nested of calls) {
		root.appendChild(renderNestedEntry(nested, toolCards?.get(nested.name)));
	}

	root.appendChild(renderCallResultBlock(call, onCopy));
	return root;
}

function renderNestedEntry(nested: NestedCall, card?: ToolCardSpec): HTMLElement {
	const item = document.createElement("div");
	item.className = "pg-tr-nested-item";
	item.dataset.status = nested.status;
	item.dataset.transcriptNested = nested.name;

	const head = document.createElement("div");
	head.className = "pg-tr-card-head";
	head.append(createCallIcon(card, nested), createCallWords(card, nested));
	item.appendChild(head);

	if (card?.renderInput) {
		const inputWrap = document.createElement("div");
		inputWrap.className = "pg-tr-nested-input";
		card.renderInput(inputWrap, nested);
		item.appendChild(inputWrap);
	}
	if (card?.renderDetail) {
		const detailWrap = document.createElement("div");
		detailWrap.className = "pg-tr-nested-detail";
		card.renderDetail(detailWrap, nested);
		item.appendChild(detailWrap);
	}
	return item;
}

export function renderCallResultBlock(call: ToolCall | NestedCall, onCopy?: (text: string) => void): HTMLElement {
	const wrap = document.createElement("div");
	wrap.className = "pg-tr-call-result";
	const text = call.error ?? call.output ?? "";
	if (!text && (!call.images || call.images.length === 0)) {
		const empty = document.createElement("div");
		empty.className = "pg-tr-card-caption";
		empty.textContent = call.status === "running" || call.status === "pending" ? msg.runningNow : msg.noOutput;
		wrap.appendChild(empty);
		return wrap;
	}
	if (text) {
		const box = document.createElement("div");
		box.className = "pg-tr-md-codeblock";
		const head = document.createElement("div");
		head.className = "pg-tr-md-codehead";
		const label = document.createElement("span");
		label.textContent = call.error ? msg.error : msg.output;
		const copyBtn = document.createElement("button");
		copyBtn.type = "button";
		copyBtn.className = "pg-tr-btn";
		copyBtn.textContent = msg.copy;
		copyBtn.addEventListener("click", () => {
			copyText(text, onCopy);
			copyBtn.textContent = msg.copied;
		});
		head.append(label, copyBtn);
		const pre = document.createElement("pre");
		pre.className = "pg-tr-code";
		pre.textContent = text;
		box.append(head, pre);
		wrap.appendChild(box);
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
