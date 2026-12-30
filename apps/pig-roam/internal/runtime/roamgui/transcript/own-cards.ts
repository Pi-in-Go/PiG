// SPDX-License-Identifier: MIT
// Ports apps/p4/plugins/tools/coding-words.ts, coding-cards.tsx, command-detail.tsx and file-details.tsx for the steps view:
// the words, description, failure and opened parts of the agent's own tools (`read`, `write`, `edit`, `bash`).

import { createCodeSection } from "./code-section.ts";
import type { CallLabel, CallRef, LabelKind, NestedCall, SummaryPlace, ToolCall, ToolCardSpec } from "./types.ts";

type Call = ToolCall | NestedCall | CallRef;

const failed = (call: Call) => call.status === "error" || call.status === "interrupted";
const going = (call: Call) => call.status === "running" || call.status === "pending";

/** The call's arguments: a model's, so nothing about them is certain. */
function argsOf(call: Call): Record<string, unknown> {
	if (typeof call.args !== "string") return call.args ?? {};
	try {
		const value: unknown = JSON.parse(call.args);
		return typeof value === "object" && value !== null && !Array.isArray(value) ? value as Record<string, unknown> : {};
	} catch {
		return {};
	}
}

function text(call: Call, name: string): string | undefined {
	const value = argsOf(call)[name];
	return typeof value === "string" && value !== "" ? value : undefined;
}

const lines = (value: string) => value.split("\n").map((line) => line.trim()).filter(Boolean);

/** What a command printed, and what the tool says after it about how it ended. */
const ENDED = /(?:^|\n)\s*(Command (?:exited with code (\d+)|timed out|aborted)[^\n]*)\s*$/;

function commandOutput(call: Call): { readonly output: string; readonly why?: string; readonly code?: string } {
	const all = (failed(call) ? call.error ?? call.output : call.output) ?? "";
	const ended = failed(call) ? ENDED.exec(all) : null;
	return ended ? { output: all.slice(0, ended.index), why: ended[1], code: ended[2] } : { output: all };
}

const SEARCH = /^\s*(rg|grep|egrep|fgrep|find|fd|ag|ack)(\s|$)/;

function label(kind: LabelKind, verb: string, object: string): CallLabel {
	return { kind, verb: `${verb} ${object}`, verbParams: [object], object };
}

const did = (verb: string, noun: string) => (count: number, place: SummaryPlace) =>
	`${place === "first" ? verb : verb.toLowerCase()} ${count === 1 ? `a ${noun}` : `${count} ${noun}s`}`;

const bash: ToolCardSpec = {
	tool: "bash",
	describe(call) {
		const command = text(call, "command") ?? "";
		const shown = going(call) ? lines(command)[0] ?? "" : command;
		const search = SEARCH.test(command);
		const verb = search ? (going(call) ? "Searching" : "Searched") : going(call) ? "Running" : "Ran";
		const { output, why } = commandOutput(call);
		// A failure's first line says what went wrong; a success's last line is its result.
		const said = lines(output);
		return {
			label: shown ? label(search ? "search" : "command", verb, shown) : { kind: "command", verb: `${verb} a command` },
			description: failed(call) ? said[0] ?? why : said.at(-1),
		};
	},
	failure(call) {
		const { why, code } = commandOutput(call);
		if (code !== undefined) return `exit ${code}`;
		return why?.startsWith("Command timed out") ? "timed out" : why ? "aborted" : undefined;
	},
	summary: did("Ran", "command"),
	renderDetail(el, call) {
		const { output, why, code } = commandOutput(call);
		const command = text(call, "command") ?? "";
		const shown = output.replace(/\n$/, "");
		el.appendChild(createCodeSection({
			label: "Terminal", code: output, keep: "end", prompt: command, error: failed(call), counted: true,
			copy: shown ? `$ ${command}\n${shown}` : `$ ${command}`,
		}));
		if (why && code === undefined) {
			const line = document.createElement("p");
			line.className = "pg-tr-step-error";
			line.textContent = why;
			el.appendChild(line);
		}
	},
};

const FILE_ERRORS: readonly (readonly [RegExp, string])[] = [
	[/^ENOENT:|\bError code: not_found\.$/, "No such file"],
	[/^E(ACCES|PERM):|\bError code: permission_denied\.$/, "No permission"],
	[/^EISDIR:|\bError code: is_directory\.$/, "A folder, not a file"],
];

function fileFailure(call: Call, path: string | undefined): string | undefined {
	if (!failed(call)) return undefined;
	const error = (call.error ?? call.output ?? "").trim();
	const known = path === undefined ? undefined : FILE_ERRORS.find(([match]) => match.test(error));
	return known ? `${known[1]}: ${path}` : lines(error)[0];
}

function readRange(call: Call): string | undefined {
	const { offset, limit } = argsOf(call);
	const from = typeof offset === "number" ? offset : undefined;
	if (typeof limit === "number") return `Lines ${from ?? 1}–${(from ?? 1) + limit - 1}`;
	return from === undefined ? undefined : `From line ${from}`;
}

function fileCard(tool: string, kind: LabelKind, now: string, done: string, more: Partial<ToolCardSpec> = {}): ToolCardSpec {
	return {
		tool,
		describe(call) {
			const path = text(call, "path");
			const name = path?.split(/[\\/]/).filter(Boolean).at(-1);
			const verb = going(call) ? now : done;
			return {
				label: name ? label(kind, verb, name) : { kind, verb: `${verb} a file` },
				description: fileFailure(call, path) ?? (tool === "read" ? readRange(call) : undefined) ?? path,
			};
		},
		summary: did(done, "file"),
		...more,
	};
}

function appendError(el: HTMLElement, call: Call): void {
	const error = failed(call) ? call.error ?? call.output : undefined;
	if (error) el.appendChild(createCodeSection({ label: "Error", code: error, error: true, counted: true }));
}

/** What an edit that worked changed in its file, as the tool said it. */
function changed(call: Call): string | undefined {
	const diff = call.status === "done" ? call.details?.diff : undefined;
	return typeof diff === "string" && diff !== "" ? diff : undefined;
}

/** The replacements an edit asked for, as a diff: `edits`, one or a list, or either as JSON, then a single pair. */
function editDiff(call: Call): string | undefined {
	const { edits, oldText, newText } = argsOf(call);
	let given: unknown = edits;
	if (typeof edits === "string") {
		try { given = JSON.parse(edits); } catch { given = undefined; }
	}
	const all: unknown[] = [...(Array.isArray(given) ? given : [given]), { oldText, newText }];
	const signed = (value: string, sign: string) => value.split("\n").map((line) => sign + line);
	const hunks = all.flatMap((edit) => {
		const { oldText: before, newText: after } = (edit ?? {}) as { oldText?: unknown; newText?: unknown };
		return typeof before === "string" && typeof after === "string"
			? [["@@", ...signed(before, "-"), ...signed(after, "+")].join("\n")] : [];
	});
	return hunks.length ? hunks.join("\n") : undefined;
}

const OWN: ReadonlyMap<string, ToolCardSpec> = new Map([
	["bash", bash],
	["read", fileCard("read", "read", "Reading", "Read", { renderInput() {} })],
	["write", fileCard("write", "edit", "Writing", "Wrote", {
		renderDetail(el, call) {
			const content = argsOf(call).content;
			if (typeof content === "string") el.appendChild(createCodeSection({ label: "Content", code: content, of: { file: text(call, "path") }, counted: true }));
			appendError(el, call);
		},
	})],
	["edit", fileCard("edit", "edit", "Editing", "Edited", {
		renderDetail(el, call) {
			const args = argsOf(call);
			const done = changed(call);
			const diff = done ?? editDiff(call);
			if (diff !== undefined) {
				const of = { file: text(call, "path") };
				el.appendChild(createCodeSection({ label: "Changes", code: diff, diff: done === undefined ? "signed" : "numbered", of, counted: true }));
			} else if (Object.keys(args).length) {
				el.appendChild(createCodeSection({ label: "Changes", code: JSON.stringify(args, null, 2), of: { language: "json" }, counted: true }));
			}
			appendError(el, call);
		},
	})],
]);

/** The card of tool `name`: a plugin's, else the agent's own. */
export function cardOf(cards: ReadonlyMap<string, ToolCardSpec> | undefined, name: string): ToolCardSpec | undefined {
	return cards?.get(name) ?? OWN.get(name);
}
