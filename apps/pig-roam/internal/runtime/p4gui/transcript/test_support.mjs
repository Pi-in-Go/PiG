// SPDX-License-Identifier: MIT
// Test-only DOM support for the transcript tests: the node methods the shared mock DOM lacks, a node/mutation counter,
// a canonical serializer for "incremental equals from scratch" checks, and a breadth-first explicit-state explorer.

import { createTestDOM } from "../dom_test_helper.mjs";

const counters = { created: 0, inserted: 0, removed: 0, text: 0, attrs: 0 };

/** Installs a fresh test DOM whose nodes also support insertBefore, contains, getAttributeNames, appendData and operation counting. */
export function installDOM() {
	const doc = createTestDOM();
	const elementProto = Object.getPrototypeOf(doc.createElement("div"));
	const textProto = Object.getPrototypeOf(doc.createTextNode(""));
	if (!elementProto.insertBefore) {
		elementProto.insertBefore = function (node, ref) {
			if (!ref) return this.appendChild(node);
			if (node === ref) return node;
			node.parentNode?.removeChild(node);
			const at = this.childNodes.indexOf(ref);
			if (at < 0) throw new Error("insertBefore: the reference node is not a child");
			this.childNodes.splice(at, 0, node);
			node.parentNode = this;
			counters.inserted++;
			return node;
		};
		elementProto.contains = function (node) {
			for (let cur = node; cur; cur = cur.parentNode) if (cur === this) return true;
			return false;
		};
		elementProto.getAttributeNames = function () {
			return [...this._attrs.keys()];
		};
		textProto.appendData = function (data) {
			this.textContent += data;
			counters.text++;
		};
		textProto.remove = function () {
			this.parentNode?.removeChild(this);
		};
		const wrap = (name, count) => {
			const original = elementProto[name];
			elementProto[name] = function (...args) {
				count(this, args);
				return original.apply(this, args);
			};
		};
		wrap("appendChild", () => counters.inserted++);
		// As in a browser, an element that leaves its parent loses the focus, and a disabled one cannot take it.
		const blur = (el) => {
			for (let cur = document.activeElement; cur; cur = cur.parentNode) if (cur === el) document.activeElement = null;
		};
		const { focus } = elementProto;
		elementProto.focus = function () { if (!this.disabled) focus.call(this); };
		wrap("removeChild", (_, [node]) => { counters.removed++; blur(node); });
		wrap("setAttribute", () => counters.attrs++);
		// Kept children are removed and inserted again by a real replaceChildren too.
		wrap("replaceChildren", (el) => { counters.removed += el.childNodes.length; el.childNodes.forEach(blur); });
		const text = Object.getOwnPropertyDescriptor(elementProto, "textContent");
		Object.defineProperty(elementProto, "textContent", {
			...text,
			set(value) {
				counters.text++;
				counters.removed += this.childNodes.length;
				this.childNodes.forEach(blur);
				text.set.call(this, value);
			},
		});
	}
	const { createElement, createTextNode } = doc;
	doc.createElement = (tag) => { counters.created++; return createElement(tag); };
	doc.createTextNode = (value) => { counters.created++; return createTextNode(value); };
	return doc;
}

/** The nodes created and DOM operations made while `fn` runs. */
export function countDOM(fn) {
	const before = { ...counters };
	fn();
	const created = counters.created - before.created;
	const ops = counters.inserted - before.inserted + counters.removed - before.removed +
		counters.text - before.text + counters.attrs - before.attrs;
	return { created, ops };
}

/** A canonical text form of `node`: tags, sorted attributes, element state and text, adjacent text nodes merged. */
export function serialize(node, skip = () => false) {
	if (node.nodeType === 3) return JSON.stringify(node.textContent);
	const attrs = [...node._attrs].filter(([k]) => !skip(k)).sort(([a], [b]) => (a < b ? -1 : 1)).map(([k, v]) => ` ${k}=${JSON.stringify(v)}`).join("");
	const state = `${node.hidden ? " HIDDEN" : ""}${node.disabled ? " DISABLED" : ""}`;
	let body = "";
	let text = node.childNodes.length ? "" : node._text;
	for (const child of node.childNodes) {
		if (child.nodeType === 3) { text += child.textContent; continue; }
		if (text) body += JSON.stringify(text);
		text = "";
		body += serialize(child, skip);
	}
	if (text) body += JSON.stringify(text);
	return `<${node.tagName}${attrs}${state}>${body}</>`;
}

/** Lets every promise already settled run its reactions. */
export async function settle() {
	for (let i = 0; i < 12; i++) await Promise.resolve();
}

/**
 * Explores a real component breadth first, up to `depth` events. Components cannot be cloned, so each path is replayed
 * from `create()`; a path is extended only from the first time its state (`key`) is seen. `events(world)` names what may
 * happen next, `apply(world, event)` makes it happen and `check(world, path)` throws when an invariant is broken.
 */
export async function explore({ create, events, apply, key, check, destroy, depth }) {
	const run = async (path) => {
		const world = create();
		for (const event of path) {
			await apply(world, event);
			await settle();
		}
		return world;
	};
	const failed = (path, err) => new Error(`${err.message}\n  after: ${path.join(" -> ") || "(start)"}`);
	const start = await run([]);
	await check(start, []);
	const seen = new Set([key(start)]);
	let frontier = [{ path: [], next: events(start) }];
	destroy?.(start);
	let transitions = 0;
	for (let level = 0; level < depth && frontier.length; level++) {
		const following = [];
		for (const { path, next } of frontier) {
			for (const event of next) {
				const longer = [...path, event];
				transitions++;
				const world = await run(longer);
				try {
					await check(world, longer);
				} catch (err) {
					throw failed(longer, err);
				}
				const id = key(world);
				if (!seen.has(id)) {
					seen.add(id);
					following.push({ path: longer, next: events(world) });
				}
				destroy?.(world);
			}
		}
		frontier = following;
	}
	return { states: seen.size, transitions };
}

/** Calls to `fn` stay pending until the test settles them, in any order it likes. */
export function pending() {
	const calls = [];
	return { calls, fn: (...args) => new Promise((resolve, reject) => calls.push({ args, resolve, reject })) };
}

/** A shell whose state the test sets; `emit` replaces it and tells every subscriber, as the web shell does. */
export function fakeShell(initial, methods = {}) {
	let state = initial;
	const listeners = new Set();
	return {
		listeners,
		getState: () => state,
		subscribe(fn) {
			listeners.add(fn);
			return () => listeners.delete(fn);
		},
		emit(patch) {
			state = { ...state, ...patch };
			for (const fn of [...listeners]) fn(state);
		},
		...methods,
	};
}

/** `rows` finished messages (a user's, then an answer with thinking and tool calls), as a loaded conversation holds. */
export function longTranscript(rows) {
	return Array.from({ length: rows }, (_, i) => i % 2 === 0
		? { id: `u${i}`, role: "user", content: `Question ${i} about the build`, timestamp: 1_760_000_000_000 + i }
		: {
			id: `a${i}`, role: "assistant", timestamp: 1_760_000_000_000 + i,
			content: `# Answer ${i}\n\nSome **bold** words and \`code\`.\n\n- one\n- two\n\n\`\`\`ts\nconst x = ${i};\n\`\`\``,
			thinking: `Thinking about ${i}`,
			toolCalls: [{ id: `t${i}`, name: "bash", input: "ls", output: "listing", status: "done" }],
		});
}

/** About `bytes` of answer text with every block kind the renderer knows. */
export function longReply(bytes) {
	const section = (i) => `## Part ${i}\n\nThis paragraph has **bold**, *soft*, ~~old~~ and \`inline\` words, and a [link](https://example.com/${i}).\n\n` +
		`1. first ${i}\n2. second\n3. third\n\n> A quoted line\n> and another\n\n| name | value |\n| --- | --- |\n| a | ${i} |\n| b | 2 |\n\n` +
		`\`\`\`ts\nexport const value${i} = ${i};\nconsole.log(value${i});\n\`\`\`\n\n`;
	let out = "";
	for (let i = 0; out.length < bytes; i++) out += section(i);
	return out.slice(0, bytes);
}
