// SPDX-License-Identifier: MIT
// Ports apps/p4/plugins/tools/diff-lines.tsx
// A diff's lines in an edit's changes, marked by their sign and colored in the edited file's language. The two sides are
// colored apart, the old (context and removed lines) and the new (context and added), so a line that opens a string or a
// comment on one side never colors the other's lines.

import { type CodeLanguage, type CodePart, colorParts } from "./code_colors.ts";

/**
 * How a diff writes its lines: `numbered`, what changed in the file (`+12 text`, `-12 text`, ` 12 text`, a gap as
 * ` ...`); `signed`, the replacements an edit asked for (`@@`, then `-text` and `+text`).
 */
export type DiffForm = "numbered" | "signed";

type Side = "old" | "new";

interface DiffLine {
	readonly kind: "add" | "remove" | "hunk" | "same";
	/** Its sign and number. */
	readonly head: string;
	readonly code: string;
	/** The side that colors it and where it starts there; a gap and a hunk's head are on neither. */
	readonly side?: Side;
	readonly from: number;
}

export interface Diff {
	readonly lines: readonly DiffLine[];
	readonly code: Readonly<Record<Side, string>>;
}

const HEADS: Readonly<Record<DiffForm, RegExp>> = { numbered: /^([+\- ])( *\d+ )(.*)$/s, signed: /^([+-])()(.*)$/s };

export function readDiff(texts: readonly string[], form: DiffForm): Diff {
	const sides: Record<Side, string[]> = { old: [], new: [] };
	const length: Record<Side, number> = { old: 0, new: 0 };
	const put = (side: Side, code: string) => {
		const from = length[side];
		sides[side].push(code);
		length[side] += code.length + 1;
		return from;
	};
	const lines = texts.map((text): DiffLine => {
		const [, sign, number = "", code = ""] = HEADS[form].exec(text) ?? [];
		if (sign === undefined) return { kind: text.startsWith("@@") ? "hunk" : "same", head: "", code: text, from: 0 };
		const head = sign + number;
		if (sign === "-") return { kind: "remove", head, code, side: "old", from: put("old", code) };
		if (sign === " ") put("old", code);
		return { kind: sign === "+" ? "add" : "same", head, code, side: "new", from: put("new", code) };
	});
	return { lines, code: { old: sides.old.join("\n"), new: sides.new.join("\n") } };
}

/** The diff's lines from `from` to `to`, in colors once they are known. */
export function drawDiff(diff: Diff, of: CodeLanguage | undefined, from: number, to: number): HTMLElement[] {
	const parts: Record<Side, CodePart[]> = { old: [], new: [] };
	const drawn = diff.lines.slice(from, to).map((line) => {
		const el = document.createElement("span");
		el.className = "pg-tr-diff-line";
		el.dataset.diff = line.kind;
		const code = document.createElement("span");
		code.className = "pg-tr-diff-code";
		code.textContent = line.code;
		el.append(line.head, code, "\n");
		if (line.side) parts[line.side].push({ el: code, from: line.from, to: line.from + line.code.length });
		return el;
	});
	if (of) for (const side of ["old", "new"] as const) colorParts(parts[side], diff.code[side], of);
	return drawn;
}
