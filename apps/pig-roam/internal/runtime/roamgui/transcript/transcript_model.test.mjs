// SPDX-License-Identifier: MIT
// Explicit-state checks of the shipped transcript view, Markdown renderer and composer. Every path up to the stated
// depth is explored; nothing is claimed beyond it. The shell's stream reducer lives inside the page script, so `Shell`
// below repeats its state changes, and the components under test are the real ones.
import { beforeEach, expect, mock, test } from "bun:test";
mock.module("@pig-roam/app/v1/web", () => ({ defineFacet: (setup) => ({ setup }) }));
import { createAnswerMarkdown } from "./answer-markdown.ts";
import { createComposerDrafts } from "./composer-drafts.ts";
import { createSessionComposer } from "./session-composer.ts";
import { createSessionView } from "./session-view.ts";
import { explore, fakeShell, installDOM, pending, serialize } from "./test_support.mjs";

beforeEach(() => {
	installDOM();
});

const must = (ok, invariant) => {
	if (!ok) throw new Error(`broken invariant: ${invariant}`);
};

test("Markdown grown by any pieces equals the same text rendered at once", () => {
	const pieces = ["\n", "\r\n", "a", "`", "```", "```ts x\n", "**", "- i", "1. n", "# h", "> q", "|", "| - |", "[l](/u)", " ", "  - j", "---", "|a|\n|-|", "- [ ] t\n"];
	const depth = 4;
	let texts = 0;
	const grow = (path) => {
		const text = path.join("");
		const md = createAnswerMarkdown({ text: "", writing: true });
		let sofar = "";
		for (const piece of path) md.update(sofar += piece, true);
		const once = createAnswerMarkdown({ text, writing: true });
		must(serialize(md.el) === serialize(once.el), `incremental equals from scratch, pieces ${JSON.stringify(path)}\n${serialize(md.el)}\n${serialize(once.el)}`);
		texts++;
		if (path.length < depth) for (const piece of pieces) grow([...path, piece]);
	};
	grow([]);
	expect(texts).toBe(Array.from({ length: depth + 1 }, (_, n) => pieces.length ** n).reduce((a, b) => a + b));
	console.log(`markdown: ${texts} texts, exhaustive up to ${depth} of ${pieces.length} pieces`);
}, 60_000);

test("the transcript view follows any stream, reload and session switch", async () => {
	const history = { a: [{ id: "a-old", role: "assistant", content: "A old", thinking: "A thought" }], b: [{ id: "b-old", role: "assistant", content: "B old" }] };
	const size = (view) => {
		const { listEl } = view;
		Object.defineProperty(listEl, "scrollHeight", { configurable: true, get: () => 200 + 10 * listEl.textContent.length + 40 * listEl.childNodes.length });
		listEl.clientHeight = 100;
		// A browser keeps the position inside the content.
		let top = 0;
		const end = () => Math.max(0, listEl.scrollHeight - 100);
		Object.defineProperty(listEl, "scrollTop", { configurable: true, get: () => Math.min(top, end()), set: (value) => { top = Math.min(value, end()); } });
	};
	const create = () => {
		const shell = fakeShell({ activeSessionId: "a", messages: history.a, streaming: false, activeRunId: null });
		const view = createSessionView({ session: "a", conversation: "a", detail: 4, shell });
		size(view);
		view.scrollToEnd();
		return { shell, view, live: undefined, toggled: false, top: undefined, texts: 0 };
	};
	const patchLive = (world, patch) => {
		const { messages } = world.shell.getState();
		world.shell.emit({ messages: messages.map((m) => (m.id === "live" ? { ...m, ...patch(m) } : m)) });
	};
	const call = (m, id, patch) => {
		const calls = [...(m.toolCalls ?? [])];
		const at = calls.findIndex((c) => c.id === id);
		if (at < 0) calls.push({ id, name: "bash", ...patch });
		else calls[at] = { ...calls[at], ...patch };
		return { toolCalls: calls };
	};
	const steps = {
		start: ({ shell }) => shell.emit({
			streaming: true, activeRunId: "r",
			messages: [...shell.getState().messages, { id: "u", role: "user", content: "A ask" }, { id: "live", role: "assistant", content: "", streaming: true }],
		}),
		text: (w) => { w.texts++; patchLive(w, (m) => ({ content: `${m.content}A *t*\n` })); },
		think: (w) => patchLive(w, (m) => ({ thinking: `${m.thinking ?? ""}A think ` })),
		toolStart: (w) => patchLive(w, (m) => ({ toolCalls: [...(m.toolCalls ?? []), { id: "t1", name: "bash", input: "A in", status: "running" }] })),
		toolEnd: (w) => patchLive(w, (m) => call(m, "t1", { output: "A out", status: "done" })),
		otherEnd: (w) => patchLive(w, (m) => call(m, "t2", { output: "A other", status: "error" })),
		error: (w) => patchLive(w, (m) => ({ kind: "error", content: `${m.content}A failed` })),
		finish: (w) => { patchLive(w, () => ({ streaming: false })); w.shell.emit({ streaming: false, activeRunId: null }); },
		toggle: (w) => { w.view.listEl.querySelector("[data-transcript-thought-row]").click(); w.toggled = true; },
		up: (w) => { w.view.listEl.scrollTop = w.top = 40; },
		down: (w) => { w.view.listEl.scrollTop = w.view.listEl.scrollHeight; w.view.listEl.dispatchEvent(new Event("scroll")); w.top = undefined; },
		toB: (w) => { w.toggled = false; w.top = undefined; w.shell.emit({ activeSessionId: "b", loadingSession: true }); },
		toA: (w) => { w.toggled = false; w.top = undefined; w.shell.emit({ activeSessionId: "a", loadingSession: true }); },
		loaded: (w) => w.shell.emit({ loadingSession: false, messages: history[w.shell.getState().activeSessionId] }),
	};
	const result = await explore({
		create, depth: 6,
		events: (w) => {
			const s = w.shell.getState();
			const live = s.messages.some((m) => m.id === "live");
			const out = [s.activeSessionId === "a" ? "toB" : "toA"];
			if (s.loadingSession) return [...out, "loaded", ...(s.streaming ? ["finish"] : [])];
			if (!s.streaming && !live && s.activeSessionId === "a") out.push("start");
			if (s.streaming && w.texts < 2) out.push("text");
			if (s.streaming) out.push("think", "toolStart", "toolEnd", "otherEnd", "error", "finish");
			if (s.activeSessionId === "a" && !w.toggled) out.push("toggle");
			out.push(w.top === undefined ? "up" : "down");
			return out;
		},
		apply: (w, event) => steps[event](w),
		key: (w) => JSON.stringify([w.shell.getState(), w.toggled, w.top, w.view.listEl.scrollTop, w.texts]),
		check: (w) => {
			const state = w.shell.getState();
			const { listEl, el, composer } = w.view;
			const mine = state.streaming && state.activeSessionId === "a";
			const other = state.activeSessionId === "a" ? /B old/ : /A (old|t|think|in|out|ask|failed)/;
			if (!state.loadingSession) must(!other.test(listEl.textContent), "no output of another session");
			else must(!/A |B /.test(listEl.textContent), "nothing of the old session while the new one loads");
			must((el.querySelector(".pg-tr-session").dataset.streaming === "true") === Boolean(mine), "running is shown for the session that runs");
			must(composer.el.querySelector("[data-composer-stop]").hidden === !mine, "Stop is offered for the session that runs");
			if (w.top !== undefined) must(listEl.scrollTop === w.top, "the reader's place is kept");
			else must(state.loadingSession || listEl.scrollTop === listEl.scrollHeight - 100, "the end is followed");
			const fresh = createSessionView({ session: state.activeSessionId, conversation: state.activeSessionId, detail: 4, shell: fakeShell(state), ownsRun: () => mine });
			if (w.toggled) {
				const [kept, again] = [listEl, fresh.listEl].map((list) => list.querySelector("[data-transcript-thought-row]"));
				must(kept.getAttribute("aria-expanded") !== again.getAttribute("aria-expanded"), "a thought stays as the reader left it");
				again.click();
			}
			must(serialize(listEl) === serialize(fresh.listEl), `the view equals a new one of the same state\n${serialize(listEl)}\n${serialize(fresh.listEl)}`);
			fresh.dispose();
		},
		destroy: (w) => w.view.dispose(),
	});
	console.log(`stream view: ${result.states} states, ${result.transitions} transitions, exhaustive up to 6 events`);
	expect(result.states).toBeGreaterThan(300);
}, 60_000);

test("the composer never loses, doubles or misdirects a message", async () => {
	const create = () => {
		const calls = [];
		const drafts = createComposerDrafts();
		const world = { calls, drafts, typed: 0, run: 0, done: [], owner: undefined, home: new Map(), sent: new Map(), sends: 0 };
		const request = (kind) => (...args) => new Promise((resolve, reject) => {
			calls.push({ kind, text: kind === "steer" ? args[1] : args[0], session: shell.getState().activeSessionId, run: world.run, owner: world.owner, resolve, reject });
		});
		const shell = fakeShell({ activeSessionId: "a", streaming: false, activeRunId: null, messages: [] }, {
			steerRun: request("steer"),
			stopRun: request("stop"),
			sendPrompt: (text) => {
				if (shell.getState().streaming) return Promise.reject(new Error("busy"));
				const sent = request("prompt")(text);
				world.run++;
				world.owner = shell.getState().activeSessionId;
				shell.emit({ streaming: true, activeRunId: "r" });
				return sent;
			},
		});
		world.shell = shell;
		world.composer = createSessionComposer({ shell, drafts });
		return world;
	};
	const words = (text) => text.match(/m\d/g) ?? [];
	const ofKind = (w, kind) => w.calls.filter((c) => c.kind === kind);
	const settleCall = (w, call, ok) => {
		w.calls.splice(w.calls.indexOf(call), 1);
		if (call.kind === "prompt") w.shell.emit({ streaming: false, activeRunId: null });
		if (ok) {
			if (call.kind !== "stop") w.done.push(...words(call.text));
			call.resolve();
		} else {
			call.reject(new Error("offline"));
		}
	};
	const result = await explore({
		create, depth: 8,
		events: (w) => [
			...(w.typed < 3 ? ["type"] : []), "send", "switch",
			...(w.composer.el.querySelector("[data-composer-stop]").hidden ? [] : ["stop"]),
			...w.calls.flatMap((_, i) => [`ok ${i}`, `fail ${i}`]),
		],
		apply: (w, event) => {
			const { composer, shell } = w;
			const [name, at] = event.split(" ");
			if (name === "type") {
				const word = `m${++w.typed}`;
				w.home.set(word, shell.getState().activeSessionId);
				composer.textarea.value = [composer.textarea.value, word].filter(Boolean).join("\n");
				composer.textarea.dispatchEvent(new Event("input"));
			} else if (name === "send") {
				const text = composer.getValue();
				composer.el.querySelector("[data-composer-send]").click();
				if (text && !composer.getValue()) for (const word of words(text)) w.sent.set(word, ++w.sends);
			}
			else if (name === "stop") composer.el.querySelector("[data-composer-stop]").click();
			else if (name === "switch") shell.emit({ activeSessionId: shell.getState().activeSessionId === "a" ? "b" : "a" });
			else settleCall(w, w.calls[Number(at)], name === "ok");
		},
		key: (w) => JSON.stringify([
			w.shell.getState(), w.owner, w.composer.getValue(), hidden(w), w.typed, w.done, [...w.sent], w.calls.map((c) => [c.kind, c.text, c.session, c.run === w.run]),
			w.composer.el.querySelector("[data-composer-stop]").disabled,
		]),
		check: (w) => {
			const session = w.shell.getState().activeSessionId;
			const asleep = session === "a" ? "b" : "a";
			const places = [
				...words(w.composer.getValue()).map((word) => [word, session]),
				...words(hidden(w)).map((word) => [word, asleep]),
				...w.calls.filter((c) => c.kind !== "stop").flatMap((c) => words(c.text).map((word) => [word, c.session])),
				...w.done.map((word) => [word, w.home.get(word)]),
			];
			must(new Set(places.map(([word]) => word)).size === places.length, "a message is in one place only");
			must(places.length === w.typed, "no message is lost");
			must(places.every(([word, where]) => w.home.get(word) === where), "a message stays with its conversation");
			must(ofKind(w, "steer").every((c) => c.session === c.owner), "only the conversation that runs is steered");
			must(ofKind(w, "prompt").length <= 1, "one prompt is under way");
			for (const text of [w.composer.getValue(), hidden(w)]) {
				const order = words(text).map((word) => w.sent.get(word) ?? Infinity);
				must(order.every((at, i) => i === 0 || order[i - 1] <= at), "returned messages stand in the order they were last sent, before unsent ones");
			}
			must(ofKind(w, "stop").every((c) => c.session === c.owner), "only the conversation that runs is stopped");
			const stops = ofKind(w, "stop").map((c) => c.run);
			must(new Set(stops).size === stops.length, "one stop per run is under way");
		},
		destroy: (w) => w.composer.dispose(),
	});
	function hidden(w) {
		const asleep = w.shell.getState().activeSessionId === "a" ? "b" : "a";
		const draft = w.drafts.take(asleep);
		if (draft) w.drafts.keep(asleep, draft);
		return draft?.text ?? "";
	}
	console.log(`composer: ${result.states} states, ${result.transitions} transitions, exhaustive up to 8 events`);
	expect(result.states).toBeGreaterThan(300);
}, 60_000);
