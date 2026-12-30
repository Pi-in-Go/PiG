// SPDX-License-Identifier: MIT
// Shared mechanics for updating mounted transcript DOM in place: data equality, text that grows, focus held across a
// replaced element, and which conversation a live run belongs to.

import type { TranscriptShellStateLike } from "./types.ts";

/** Whether two plain-data values are equal; functions and other objects compare by identity. */
export function sameData(a: unknown, b: unknown): boolean {
	if (Object.is(a, b)) return true;
	if (typeof a !== "object" || typeof b !== "object" || a === null || b === null) return false;
	if (Array.isArray(a) || Array.isArray(b)) {
		return Array.isArray(a) && Array.isArray(b) && a.length === b.length && a.every((value, i) => sameData(value, b[i]));
	}
	if (Object.getPrototypeOf(a) !== Object.prototype || Object.getPrototypeOf(b) !== Object.prototype) return false;
	const left = a as Record<string, unknown>;
	const right = b as Record<string, unknown>;
	const keys = Object.keys(left);
	return keys.length === Object.keys(right).length && keys.every((key) => key in right && sameData(left[key], right[key]));
}

/** Sets a text node's text. Text that only grew is appended, so a selection inside it survives. */
export function growText(node: Text, next: string): void {
	const shown = node.textContent ?? "";
	if (shown === next) return;
	if (next.startsWith(shown)) node.appendData(next.slice(shown.length));
	else node.textContent = next;
}

/** Remembers the focused element inside `root`; the answer focuses the element at the same place in its replacement. */
export function holdFocus(root: HTMLElement): (next: HTMLElement) => void {
	let active = document.activeElement;
	if (!active || !root.contains(active)) return () => {};
	const path: number[] = [];
	const tag = active.tagName;
	while (active && active !== root) {
		const parent: Element | null = active.parentNode as Element | null;
		if (!parent) return () => {};
		path.unshift(Array.from(parent.children).indexOf(active));
		active = parent;
	}
	return (next) => {
		let target: Element | undefined = next;
		for (const at of path) target = target?.children[at];
		if (target?.tagName === tag) (target as HTMLElement).focus();
	};
}

/** Whether the live run of a shell state belongs to the conversation that state shows. */
export type RunOwner = (state: TranscriptShellStateLike | undefined) => boolean;

/**
 * Follows shell states to know whose run is live. The shell has one `streaming` flag, which stays set when another
 * conversation is opened during a run, so the run belongs to the conversation shown when the flag went up.
 */
export function createRunOwner(): RunOwner {
	let running = false;
	let owner: string | null = null;
	return (state) => {
		const session = state?.activeSessionId ?? null;
		if (!state?.streaming) {
			running = false;
			return false;
		}
		if (!running) owner = session;
		running = true;
		return owner === session;
	};
}
