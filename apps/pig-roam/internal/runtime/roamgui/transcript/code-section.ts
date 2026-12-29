// SPDX-License-Identifier: MIT
// Ports apps/p4/plugins/transcript/step-code.tsx and apps/p4/plugins/tools/code-block.tsx.
// A labelled block of code in a step: its first 12 lines, or a command's last 10, until "Show more" opens the rest in place.

import { type CodeLanguage, colorCode } from "./code_colors.ts";
import { type DiffForm, drawDiff, readDiff } from "./diff-lines.ts";
import { createIcon, setIcon } from "./icon.ts";
import { copyText, msg } from "./types.ts";

const SHOWN = { start: 12, end: 10 } as const;

export interface CodeSectionOptions {
	readonly label: string;
	readonly code: string;
	readonly keep?: keyof typeof SHOWN;
	/** The command its output follows; never cut. */
	readonly prompt?: string;
	readonly error?: boolean;
	/** The code is a diff, its lines in this form. */
	readonly diff?: DiffForm;
	/** What the code, or the file a diff is of, is written in, for its colors. */
	readonly of?: CodeLanguage;
	readonly copy?: string;
	/** The toggle says how many lines it shows, as the agent's own tools do. */
	readonly counted?: boolean;
	readonly onCopy?: (text: string) => void;
}

export function createCodeSection(opts: CodeSectionOptions): HTMLElement {
	const keep = opts.keep ?? "start";
	const section = document.createElement("section");
	section.className = "pg-tr-code-section";
	if (opts.error) section.dataset.stepError = "";

	const head = document.createElement("div");
	head.className = "pg-tr-code-head";
	const label = document.createElement("span");
	label.className = "pg-tr-tl-label";
	label.textContent = opts.label;
	const copy = document.createElement("button");
	copy.type = "button";
	copy.className = "pg-tr-btn";
	setIcon(copy, "copy", msg.copy);
	copy.addEventListener("click", () => {
		copyText(opts.copy ?? opts.code, opts.onCopy);
		setIcon(copy, "check", msg.copied);
	});
	head.append(label, copy);

	const pre = document.createElement("pre");
	pre.className = "pg-tr-step-code";
	if (opts.prompt !== undefined) {
		const prompt = document.createElement("span");
		prompt.className = "pg-tr-prompt";
		const sign = document.createElement("span");
		sign.className = "pg-tr-prompt-sign";
		sign.textContent = "$ ";
		const command = document.createElement("span");
		command.textContent = opts.prompt;
		colorCode(command, opts.prompt, { language: "bash" });
		prompt.append(sign, command);
		pre.appendChild(prompt);
	}
	const body = document.createElement("code");
	pre.appendChild(body);
	section.append(head, pre);

	// A final newline terminates the last line, not an extra empty line in the preview.
	const code = opts.code.endsWith("\n") ? opts.code.slice(0, -1) : opts.code;
	const lines = code.split("\n");
	const cut = lines.length > SHOWN[keep];
	const diff = opts.diff && readDiff(lines, opts.diff);
	let open = false;
	const show = () => {
		const shown = open || !cut ? lines : keep === "end" ? lines.slice(-SHOWN.end) : lines.slice(0, SHOWN.start);
		pre.dataset.stepCode = open ? "open" : cut ? `cut-${keep}` : "whole";
		if (diff) {
			const first = keep === "end" ? lines.length - shown.length : 0;
			body.replaceChildren(...drawDiff(diff, opts.of, first, first + shown.length));
		}
		else {
			const text = shown === lines ? code : shown.join("\n");
			body.textContent = text;
			const from = keep === "end" ? code.length - text.length : 0;
			if (opts.of) colorCode(body, opts.code, opts.of, from, from + text.length);
		}
	};
	show();
	if (cut) {
		const toggle = document.createElement("button");
		toggle.type = "button";
		toggle.className = "pg-tr-code-toggle";
		const words = document.createElement("span");
		toggle.append(words, createIcon("down"));
		const say = () => {
			words.textContent = opts.counted
				? open ? msg.showEnd(keep, SHOWN[keep]) : msg.showAllLines(lines.length)
				: open ? msg.showLess : msg.showMore;
			toggle.setAttribute("aria-expanded", String(open));
		};
		say();
		toggle.addEventListener("click", () => {
			open = !open;
			show();
			say();
		});
		section.appendChild(toggle);
	}
	return section;
}
