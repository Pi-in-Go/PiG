// Port of apps/p4/plugins/transcript/answer-chips.tsx
// Draws known mention chips and path mention chips (updating live as the path resolver resolves).

import type { AnswerMentionsContext, MentionTarget } from "./types.ts";

export type TextRun =
	| { readonly kind: "words"; readonly text: string }
	| { readonly kind: "mention"; readonly text: string; readonly target: MentionTarget }
	| { readonly kind: "path"; readonly text: string; readonly path: string; readonly label: string };

const TOKEN_RE = /(@[A-Za-z0-9_./-]+|(?:[A-Za-z0-9_.-]+\/)+[A-Za-z0-9_.-]+(?:#L?\d+)?)/g;

/** Splits plain text into words, known @mentions, and file-like path runs. */
export function tokenizeMentions(text: string, ctx?: AnswerMentionsContext): TextRun[] {
	if (!ctx || !text) return [{ kind: "words", text }];
	const out: TextRun[] = [];
	let last = 0;
	TOKEN_RE.lastIndex = 0;
	let match: RegExpExecArray | null;
	while ((match = TOKEN_RE.exec(text)) !== null) {
		const raw = match[0];
		const start = match.index;
		if (start > last) out.push({ kind: "words", text: text.slice(last, start) });
		if (raw.startsWith("@")) {
			const label = raw.slice(1);
			const known = ctx.labels.get(label) ?? ctx.labels.get(raw);
			if (known) {
				out.push({ kind: "mention", text: raw, target: known });
			} else if (looksLikePath(label) && ctx.paths) {
				out.push({ kind: "path", text: raw, path: label, label });
			} else {
				out.push({ kind: "words", text: raw });
			}
		} else if (looksLikePath(raw) && ctx.paths) {
			const base = raw.split("/").pop() ?? raw;
			out.push({ kind: "path", text: raw, path: raw, label: base });
		} else {
			out.push({ kind: "words", text: raw });
		}
		last = start + raw.length;
	}
	if (last < text.length) out.push({ kind: "words", text: text.slice(last) });
	return out.length === 0 ? [{ kind: "words", text }] : out;
}

function looksLikePath(candidate: string): boolean {
	if (!candidate.includes("/") && !/\.[a-zA-Z0-9]{1,8}$/.test(candidate)) return false;
	if (/^https?:\/\//i.test(candidate)) return false;
	return !candidate.startsWith("//");
}

/** Creates an interactive chip button for a resolved mention target. */
export function createMentionChip(
	target: MentionTarget,
	labelOverride: string | undefined,
	ctx: AnswerMentionsContext,
): HTMLElement {
	const btn = document.createElement("button");
	btn.type = "button";
	btn.className = "pg-tr-chip";
	btn.dataset.mentionType = target.type;
	btn.dataset.mentionSubject = target.subject;
	btn.dataset.mentionPlace = "transcript";
	const shown = labelOverride ?? target.label;
	btn.textContent = `@${shown}`;
	const baseAria = `@${shown}, ${target.type}`;
	btn.setAttribute("aria-label", target.warning ? `${baseAria}: ${target.warning}` : baseAria);
	if (target.warning) btn.dataset.warning = "true";
	btn.addEventListener("click", () => {
		ctx.onOpenMention?.(target);
	});
	return btn;
}

/** Creates a path chip that renders `written` until `ctx.paths` resolves the path. */
export function createPathChip(
	path: string,
	label: string,
	written: HTMLElement | Text,
	ctx: AnswerMentionsContext,
): { node: Node; dispose: () => void } {
	const paths = ctx.paths;
	if (!paths) return { node: written, dispose: () => {} };
	const resolved = paths.found(path);
	if (resolved) {
		return { node: createMentionChip(resolved, label, ctx), dispose: () => {} };
	}
	const holder = document.createElement("span");
	holder.className = "pg-tr-path-chip-slot";
	holder.dataset.mentionPath = path;
	holder.appendChild(written);
	const dispose = paths.follow(path, () => {
		const next = paths.found(path);
		if (next) {
			holder.replaceChildren(createMentionChip(next, label, ctx));
		}
	});
	return { node: holder, dispose };
}

/** Renders an inline code span, upgrading to a mention/path chip when recognized. */
export function renderCodeOrMention(
	code: string,
	ctx?: AnswerMentionsContext,
	disposables?: Array<() => void>,
): Node {
	const el = document.createElement("code");
	el.className = "pg-tr-inline-code";
	el.textContent = code;
	if (!ctx) return el;
	const known = ctx.labels.get(code) ?? (code.startsWith("@") ? ctx.labels.get(code.slice(1)) : undefined);
	if (known) return createMentionChip(known, known.label, ctx);
	if (looksLikePath(code) && ctx.paths) {
		const base = code.split("/").pop() ?? code;
		const res = createPathChip(code, base, el, ctx);
		disposables?.push(res.dispose);
		return res.node;
	}
	return el;
}

/** Renders a text run into a DOM node. */
export function renderTextRun(
	run: TextRun,
	ctx?: AnswerMentionsContext,
	disposables?: Array<() => void>,
): Node {
	switch (run.kind) {
		case "words":
			return document.createTextNode(run.text);
		case "mention":
			return createMentionChip(run.target, run.target.label, ctx!);
		case "path": {
			const res = createPathChip(run.path, run.label, document.createTextNode(run.text), ctx!);
			disposables?.push(res.dispose);
			return res.node;
		}
	}
}
