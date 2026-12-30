// Port of apps/p4/plugins/transcript/call-words.tsx
// Renders tool call icons, verbs, objects, quiet extras, thought words, and note words.

import {
	type CallRef,
	type LabelKind,
	msg,
	type NestedCall,
	shortArgument,
	type ToolCall,
	type ToolCardSpec,
} from "./types.ts";
import { createIcon, type IconName } from "./icon.ts";
import { cardOf } from "./own-cards.ts";

const ICONS: Record<LabelKind, IconName> = {
	command: "command", search: "search", read: "file", edit: "edit", script: "script", agent: "agent", file: "file", tool: "tool",
};

const CODE_KINDS: ReadonlySet<LabelKind> = new Set(["command", "search"]);

function iconOf(kind: string, name: IconName): HTMLElement {
	const el = document.createElement("span");
	el.className = "pg-tr-call-icon";
	el.dataset.iconKind = kind;
	el.setAttribute("aria-hidden", "true");
	el.appendChild(createIcon(name));
	return el;
}

export function createCallIcon(card: ToolCardSpec | undefined, call: ToolCall | NestedCall | CallRef): HTMLElement {
	const described = call.kind === "result" ? undefined : card?.describe?.(call as ToolCall);
	const kind: LabelKind = described?.label?.kind ?? "tool";
	return iconOf(kind, ICONS[kind]);
}

export const createThoughtIcon = (): HTMLElement => iconOf("thought", "thought");
export const createNoteIcon = (): HTMLElement => iconOf("note", "note");

/** Private-use marker standing for the object while placing it in a translated verb template. */
const OBJECT_MARK = "\uE000";

/**
 * Splits a verb template at the object's position when the verb places the object parameter
 * (so each language controls word order while the object keeps its styled element).
 * Returns undefined when the object does not appear inside the verb text.
 */
export function placedObject(
	verb: string,
	object: string,
	params?: readonly string[],
): { readonly before: string; readonly after: string } | undefined {
	if (!object) return undefined;
	if (params && params.includes(object)) {
		const marked = verb.replace(object, OBJECT_MARK);
		const split = marked.indexOf(OBJECT_MARK);
		if (split !== -1) {
			return {
				before: marked.slice(0, split),
				after: marked.slice(split + OBJECT_MARK.length).replaceAll(OBJECT_MARK, object),
			};
		}
	}
	const direct = verb.indexOf(OBJECT_MARK);
	if (direct !== -1) {
		return {
			before: verb.slice(0, direct),
			after: verb.slice(direct + OBJECT_MARK.length).replaceAll(OBJECT_MARK, object),
		};
	}
	return undefined;
}

export function createCallWords(card: ToolCardSpec | undefined, call: ToolCall | NestedCall | CallRef): HTMLElement {
	const wrap = document.createElement("span");
	wrap.className = "pg-tr-call-words";
	const described = call.kind === "result" ? undefined : card?.describe?.(call as ToolCall);
	const label = described?.label;
	if (!label) {
		const verb = document.createElement("span");
		verb.className = "pg-tr-verb";
		verb.textContent = call.name;
		wrap.appendChild(verb);
		const arg = shortArgument(call);
		if (arg) {
			wrap.appendChild(document.createTextNode(" "));
			const code = document.createElement("code");
			code.className = "pg-tr-call-code";
			code.textContent = arg;
			wrap.appendChild(code);
		}
		return wrap;
	}
	if (!label.object) {
		const verb = document.createElement("span");
		verb.className = "pg-tr-verb";
		verb.textContent = label.verb;
		wrap.appendChild(verb);
		if (label.extra) wrap.appendChild(createExtra(label.extra));
		return wrap;
	}
	const objectEl = CODE_KINDS.has(label.kind)
		? (() => {
				const code = document.createElement("code");
				code.className = "pg-tr-call-code";
				code.textContent = label.object;
				return code;
			})()
		: (() => {
				const bdi = document.createElement("bdi");
				bdi.textContent = label.object;
				return bdi;
			})();
	const placed = placedObject(label.verb, label.object, label.verbParams);
	if (placed) {
		if (placed.before) {
			const before = document.createElement("span");
			before.className = "pg-tr-verb";
			before.textContent = placed.before;
			wrap.appendChild(before);
		}
		wrap.appendChild(objectEl);
		if (placed.after) {
			const after = document.createElement("span");
			after.className = "pg-tr-verb";
			after.textContent = placed.after;
			wrap.appendChild(after);
		}
	} else {
		const verb = document.createElement("span");
		verb.className = "pg-tr-verb";
		verb.textContent = label.verb;
		wrap.append(verb, document.createTextNode(" "), objectEl);
	}
	if (label.extra) {
		wrap.appendChild(createExtra(label.extra));
	}
	return wrap;
}

export function createThoughtWords(streaming: boolean): HTMLElement {
	const el = document.createElement("span");
	el.className = "pg-tr-verb";
	el.textContent = streaming ? msg.thinking : msg.thought;
	return el;
}

export function createNoteWords(): HTMLElement {
	const el = document.createElement("span");
	el.className = "pg-tr-verb";
	el.textContent = msg.note;
	return el;
}

export function createExtra(text: string, negative = false): HTMLElement {
	const span = document.createElement("span");
	span.className = "pg-tr-extra";
	if (negative) span.dataset.semantic = "negative";
	const sr = document.createElement("span");
	sr.className = "pg-tr-sr-only";
	sr.textContent = ", ";
	span.append(sr, document.createTextNode(text));
	return span;
}

/** What a finished run did, tool by tool in the order they were first called. */
export function activityWords(
	calls: readonly { readonly name: string }[],
	cards: ReadonlyMap<string, ToolCardSpec> | undefined,
): string {
	if (calls.length === 0) return msg.thought;
	const counts = new Map<string, number>();
	for (const { name } of calls) counts.set(name, (counts.get(name) ?? 0) + 1);
	return [...counts].map(([name, count], i) => {
		const place = i === 0 ? "first" : "later";
		const summary = cardOf(cards, name)?.summary;
		return summary ? summary(count, place)
			: `${place === "first" ? "Used" : "used"} ${name}${count === 1 ? "" : ` ${count} times`}`;
	}).join(", ");
}
