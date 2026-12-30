// SPDX-License-Identifier: MIT
import { beforeEach, describe, expect, test } from "bun:test";
import { createAnswerMarkdown } from "./answer-markdown.ts";
import { createSessionView } from "./session-view.ts";
import { createStepsView } from "./steps-view.ts";
import { countDOM, fakeShell, installDOM, longReply, longTranscript, serialize } from "./test_support.mjs";

beforeEach(() => {
	installDOM();
});

const live = (patch = {}) => ({ id: "live", role: "assistant", content: "", streaming: true, ...patch });

/** A session view over a fake shell, streaming `message` after `history`. */
function streamingView(history, detail = 2, message = live()) {
	const shell = fakeShell({ activeSessionId: "s", streaming: true, activeRunId: "r", messages: [...history, message] });
	const view = createSessionView({ session: "s", conversation: "s", shell, detail, onOpenSteps: () => {} });
	return { shell, view, stream: (patch) => shell.emit({ messages: [...history, live(patch)] }) };
}

/** What `view` would show if the page had just been opened on the shell's state. */
function fromScratch(shell, detail) {
	const view = createSessionView({ session: "s", conversation: "s", shell, detail, onOpenSteps: () => {} });
	const shown = serialize(view.listEl);
	view.dispose();
	return shown;
}

describe("streaming cost", () => {
	const measure = (label, reply, chunk = 25, key = "content") => {
		const history = longTranscript(200);
		const { view, stream } = streamingView(history, key === "thinking" ? 4 : 2);
		let deltas = 0;
		let worst = 0;
		const started = performance.now();
		const total = countDOM(() => {
			for (let end = chunk; end < reply.length + chunk; end += chunk) {
				deltas++;
				const one = countDOM(() => stream({ [key]: reply.slice(0, end) }));
				worst = Math.max(worst, one.created);
			}
		});
		const ms = performance.now() - started;
		view.dispose();
		const perDelta = { created: total.created / deltas, ops: total.ops / deltas };
		console.log(`${label}: ${deltas} deltas, ${perDelta.created.toFixed(1)} nodes and ${perDelta.ops.toFixed(1)} DOM operations per delta, worst delta ${worst} nodes (${ms.toFixed(0)} ms, noisy)`);
		return { ...perDelta, worst };
	};

	test("a 50 KB reply under 200 rows costs a few nodes per delta, not the transcript", () => {
		const cost = measure("mixed markdown", longReply(50_000));
		expect(cost.created).toBeLessThan(6);
		expect(cost.ops).toBeLessThan(25);
		expect(cost.worst).toBeLessThan(60);
	}, 120_000);

	test("one 50 KB code block and 50 KB of thinking cost no new nodes per delta", () => {
		const line = "const value = compute(input, 42);\n";
		const code = measure("one code block", "```ts\n" + line.repeat(Math.ceil(50_000 / line.length)));
		expect(code.created).toBeLessThan(0.1);
		const thinking = measure("thinking", "Weighing the options. ".repeat(2300), 25, "thinking");
		expect(thinking.created).toBeLessThan(0.1);
	}, 120_000);
});

describe("live updates keep what the reader has", () => {
	test("the empty assistant placeholder shows Working until words or a tool arrive, never beside them", () => {
		const { shell, view, stream } = streamingView([]);
		const working = () => view.listEl.querySelectorAll("[data-transcript-working]");
		expect(view.listEl.querySelector('[role="status"]').textContent).toContain("Working…");
		expect(view.listEl.querySelector("[data-transcript-streaming]")).toBeNull();
		const call = { id: "one", name: "bash", input: JSON.stringify({ command: "pwd" }), status: "running" };
		stream({ toolCalls: [call] });
		expect(working()).toHaveLength(1);
		expect(view.listEl.querySelector("[data-transcript-activity]").textContent).toContain("pwd");
		expect(view.listEl.textContent).not.toContain("Working…");
		stream({ content: "Here", toolCalls: [{ ...call, status: "done", output: "/tmp" }] });
		expect(working()).toHaveLength(0);
		expect(view.listEl.querySelector("[data-transcript-streaming]").textContent).toContain("Here");
		shell.emit({ messages: [live({ content: "Here", stopped: true })] });
		expect(view.listEl.querySelector("[data-transcript-streaming]")).toBeNull();
		expect(view.listEl.querySelector("[data-transcript-marker]").textContent).toContain("Stopped");
		expect(working()).toHaveLength(0);
		view.dispose();
	});

	test("a stale placeholder after an early stop cannot keep a working indicator alive", () => {
		const { shell, view } = streamingView([]);
		shell.emit({ streaming: false });
		expect(view.listEl.querySelector("[data-transcript-working]")).toBeNull();
		expect(view.listEl.querySelector("[data-transcript-streaming]")).toBeNull();
		view.dispose();
	});

	test("a sent message past 12 lines is cut, and opens and closes in place", async () => {
		const { longText } = await import("./rows/long-text.ts");
		const before = [globalThis.ResizeObserver, globalThis.getComputedStyle];
		let report;
		globalThis.ResizeObserver = class { constructor(fn) { report = fn; } observe() {} };
		globalThis.getComputedStyle = () => ({ lineHeight: "20px" });
		try {
			const [body, more] = longText("words");
			const words = body.children[0];
			const measure = (height) => {
				Object.defineProperty(words, "offsetHeight", { value: height, configurable: true });
				report([{ target: words }]);
			};
			measure(12 * 20);
			expect([more.hidden, body.hasAttribute("data-truncated")]).toEqual([true, false]);
			measure(13 * 20);
			expect([more.hidden, body.hasAttribute("data-truncated"), more.textContent]).toEqual([false, true, "Show more"]);
			expect(body.textContent).toBe("words");
			more.click();
			expect([body.hasAttribute("data-expanded"), more.textContent, more.getAttribute("aria-expanded")]).toEqual([true, "Show less", "true"]);
			// A wider window lets it fit; a narrower one cuts it again, still open.
			measure(11 * 20);
			expect(more.hidden).toBe(true);
			measure(14 * 20);
			expect([more.hidden, body.hasAttribute("data-expanded")]).toEqual([false, true]);
			body.scrollIntoView = () => {};
			more.click();
			expect([body.hasAttribute("data-expanded"), more.textContent]).toEqual([false, "Show more"]);
		} finally {
			[globalThis.ResizeObserver, globalThis.getComputedStyle] = before;
		}
	});

	test("a fence with an info string or inline triple backticks renders instead of hanging the page", () => {
		const titled = createAnswerMarkdown({ text: "```ts title=\"a.ts\"\nconst a = 1;\n```\nafter" }).el;
		expect(titled.querySelector("pre").textContent).toBe("const a = 1;");
		expect(titled.querySelector("p").textContent).toBe("after");
		expect(createAnswerMarkdown({ text: "```inline``` words\nmore" }).el.textContent).toContain("words");
		expect(createAnswerMarkdown({ text: "# a\rb" }).el.textContent).toContain("b");
	});

	test("finished rows and settled blocks keep their nodes through deltas and through the end of the stream", () => {
		const { shell, view, stream } = streamingView(longTranscript(6));
		stream({ content: "First paragraph.\n\nSecond" });
		const rows = [...view.listEl.childNodes];
		const settled = view.listEl.querySelector("[data-transcript-streaming]").querySelector("p");
		stream({ content: "First paragraph.\n\nSecond one grows" });
		expect([...view.listEl.childNodes].every((row, i) => row === rows[i])).toBe(true);
		shell.emit({ streaming: false, messages: [...shell.getState().messages.slice(0, -1), live({ content: "First paragraph.\n\nSecond one grows", streaming: false })] });
		expect(view.listEl.querySelector("[data-transcript-streaming]")).toBeNull();
		expect(rows.at(-1).querySelector("p")).toBe(settled);
		expect(rows.at(-1).parentNode).toBe(view.listEl);
		expect(serialize(view.listEl)).toBe(fromScratch(shell, 2));
		view.dispose();
	});

	test("an opened thought and an opened step stay open and focused while the answer streams", () => {
		const call = { id: "c", name: "bash", input: "ls", status: "running" };
		const { view, stream } = streamingView([], 3, live({ thinking: "Hmm" }));
		const thought = () => view.listEl.querySelector("[data-transcript-thought-row]");
		thought().click();
		thought().focus();
		stream({ thinking: "Hmm, right" });
		expect(thought().getAttribute("aria-expanded")).toBe("true");
		expect(document.activeElement).toBe(thought());
		expect(view.listEl.querySelector(".pg-tr-thought-panel").textContent).toBe("Hmm, right");
		view.setDetail(4);
		stream({ toolCalls: [call] });
		const step = () => view.listEl.querySelector("[data-transcript-step-row]");
		view.setShowingRun(call.id);
		step().focus();
		stream({ toolCalls: [{ ...call, status: "done", output: "listing" }] });
		expect(step().getAttribute("aria-expanded")).toBe("true");
		expect(document.activeElement).toBe(step());
		view.dispose();
	});

	test("a table's columns keep a readable width, and take a new one as the answer grows", () => {
		const md = createAnswerMarkdown({ text: "| **a** | b |\n|---|---|\n| short | 0123456789012345 |" });
		const measures = () => [...md.el.querySelectorAll("tr")].map((row) => [...row.children].map((cell) => cell.dataset.measure));
		expect(measures()).toEqual([["nowrap", "nowrap"], ["nowrap", "nowrap"]]);
		const cell = md.el.querySelector("td");
		// The second column outgrows its 16 characters; wide characters count for two in the first one's 24.
		md.update("| **a** | b |\n|---|---|\n| short | 01234567890123456 |\n| 漢字漢字漢字漢字漢字漢字漢 | c |");
		expect(measures()).toEqual([["24", "16"], ["24", "16"], ["24", "16"]]);
		expect(md.el.querySelector("td")).toBe(cell);
		md.dispose();
	});

	test("a new window size keeps the end in view, and the row of a reader who scrolled up at the top", () => {
		const before = globalThis.ResizeObserver;
		let resized;
		globalThis.ResizeObserver = class { constructor(fn) { resized = fn; } observe() {} disconnect() {} };
		try {
			const { view, stream } = streamingView([]);
			const list = view.listEl;
			const scrolled = () => list.dispatchEvent(new Event("scroll"));
			const toEnd = view.el.querySelector("[data-transcript-to-end]");
			stream({ content: "a" });
			Object.assign(list, { scrollHeight: 1000, clientHeight: 100, clientWidth: 800, scrollTop: 1000 });
			resized();
			// Narrower: the rows wrap, so the list grows. Some browsers move it first and say so as a scroll.
			for (const first of [() => {}, scrolled]) {
				Object.assign(list, { scrollHeight: list.scrollHeight + 600, clientWidth: list.clientWidth - 200 });
				first();
				resized();
				expect(list.scrollTop).toBe(list.scrollHeight);
				expect(toEnd.hidden).toBe(true);
			}
			// Scrolled up, a quarter of a 400px row above the top; at the new width the row is 800px high.
			const row = list.children.at(-1);
			let height = 400;
			list.getBoundingClientRect = () => ({ top: 50, bottom: 150, height: 100 });
			for (const child of list.children) child.getBoundingClientRect = () => ({ top: 0, bottom: 0, height: 0 });
			row.getBoundingClientRect = () => ({ top: 50 + 200 - list.scrollTop, bottom: 50 + 200 + height - list.scrollTop, height });
			list.scrollTop = 300;
			scrolled();
			expect(toEnd.hidden).toBe(false);
			height = 800;
			list.clientWidth = 200;
			resized();
			expect(list.scrollTop).toBe(400);
			expect(toEnd.hidden).toBe(false);
			view.dispose();
		} finally {
			globalThis.ResizeObserver = before;
		}
	});

	test("a scroll event the page's own move sent, read after the room changed again, is not the reader's", () => {
		const { view } = streamingView([]);
		Object.assign(view.listEl, { scrollHeight: 1000, clientHeight: 100 });
		view.scrollToEnd();
		view.listEl.scrollHeight = 1400; // Laid out narrower before the event of the move to 1000 came.
		view.listEl.dispatchEvent(new Event("scroll"));
		expect(view.listEl.scrollTop).toBe(1400);
		Object.assign(view.listEl, { scrollHeight: 1800, scrollTop: 1500 }); // WebKit keeps a line in place, further down.
		view.listEl.dispatchEvent(new Event("scroll"));
		expect(view.listEl.scrollTop).toBe(1800);
		expect(view.el.querySelector("[data-transcript-to-end]").hidden).toBe(true);
		view.listEl.scrollTop = 700;
		view.listEl.dispatchEvent(new Event("scroll"));
		expect(view.listEl.scrollTop).toBe(700);
		expect(view.el.querySelector("[data-transcript-to-end]").hidden).toBe(false);
		view.dispose();
	});

	test("the button to the end is an arrow whose name is read out, not words over the answer", () => {
		const { view } = streamingView([]);
		const button = view.el.querySelector("[data-transcript-to-end]");
		expect(button.getAttribute("aria-label")).toBe("Scroll to the end");
		expect(button.textContent).toBe("");
		expect(button.querySelector("svg")).not.toBeNull();
		view.dispose();
	});

	test("a delta that lands before the scroll event does not pull a reader who scrolled up back down", () => {
		const { view, stream } = streamingView([]);
		Object.assign(view.listEl, { scrollHeight: 1000, clientHeight: 100 });
		view.scrollToEnd();
		view.listEl.scrollTop = 900;
		stream({ content: "a" });
		expect(view.listEl.scrollTop).toBe(1000);
		view.listEl.scrollTop = 400; // The wheel moved; the browser has not sent "scroll" yet.
		view.listEl.scrollHeight = 1100;
		stream({ content: "ab" });
		expect(view.listEl.scrollTop).toBe(400);
		expect(view.el.querySelector("[data-transcript-to-end]").hidden).toBe(false);
		view.dispose();
	});

	test("an open figure popover survives usage updates, and unchanged usage touches nothing", () => {
		const shell = fakeShell({ activeSessionId: "s", contextUsage: { used: 10, window: 100 }, messages: [] });
		const view = createSessionView({ session: "s", conversation: "s", shell });
		const figure = () => view.composer.el.querySelector('[data-figure="context"]');
		figure().click();
		figure().focus();
		expect(countDOM(() => shell.emit({ cwd: "/elsewhere" })).created).toBe(0);
		shell.emit({ contextUsage: { used: 20, window: 100 } });
		expect(figure().getAttribute("aria-expanded")).toBe("true");
		expect(document.activeElement).toBe(figure());
		expect(view.composer.el.querySelector('[data-figure-detail="context"]').textContent).toContain("20%");
		view.dispose();
	});

	test("the steps timeline updates the changed step only", () => {
		const spot = { conversation: "s", run: "r", step: "t" };
		const call = (patch) => ({ kind: "call", id: "c", call: { toolCall: "c", name: "bash", args: "ls", status: "running", ...patch } });
		const steps = createStepsView({ spot, steps: [{ kind: "thought", id: "t", text: "a", streaming: true }, call()] });
		const [thought, tool] = steps.el.querySelectorAll("[data-timeline-item]");
		const quiet = countDOM(() => steps.setRun(spot, [{ kind: "thought", id: "t", text: "a", streaming: true }, call()]));
		expect(quiet).toEqual({ created: 0, ops: 0 });
		steps.setRun(spot, [{ kind: "thought", id: "t", text: "a b", streaming: true }, call()]);
		expect(steps.el.querySelectorAll("[data-timeline-item]")).toEqual([thought, tool]);
		expect(thought.querySelector("pre").textContent).toBe("a b");
		steps.setRun(spot, [{ kind: "thought", id: "t", text: "a b" }, call({ status: "done", output: "ok" })]);
		expect(steps.el.querySelectorAll("[data-timeline-item]")[1].dataset.status).toBe("done");
		expect(steps.el.textContent).toContain("ok");
	});

	test("a conversation opened while another one's run streams is not shown as running", () => {
		const { shell, view } = streamingView(longTranscript(2));
		shell.emit({ activeSessionId: "other", loadingSession: true });
		shell.emit({ loadingSession: false, messages: [{ id: "x", role: "user", content: "other talk" }] });
		expect(view.listEl.querySelector("[data-transcript-working]")).toBeNull();
		expect(view.composer.el.querySelector("[data-composer-stop]").hidden).toBe(true);
		shell.emit({ activeSessionId: "s", messages: longTranscript(2) });
		expect(view.composer.el.querySelector("[data-composer-stop]").hidden).toBe(false);
		view.dispose();
	});
});

describe("an answer is shown in the order it happened", () => {
	const calls = [
		{ id: "one", name: "bash", input: "{}", output: "1", status: "done" },
		{ id: "two", name: "bash", input: "{}", output: "2", status: "done" },
	];
	const parts = [
		{ kind: "text", text: "first" }, { kind: "tool", tool: 0 }, { kind: "text", text: "\n\n" },
		{ kind: "text", text: "second" }, { kind: "tool", tool: 1 }, { kind: "text", text: "third" },
	];
	const kinds = (view) => [...view.listEl.children].slice(1).map((el) =>
		el.dataset.transcriptActivity !== undefined ? "calls"
			: el.className === "pg-tr-failure" ? `failed ${el.children[1].textContent}: ${el.children[2]?.textContent}`
			: el.dataset.transcriptMarker ?? (el.getAttribute("role") === "status" ? "working" : el.children[0].textContent.trim()));

	test("text, calls and text stand where they happened, live and saved alike", () => {
		const { shell, view, stream } = streamingView([]);
		const all = { content: "first\n\nsecondthird", toolCalls: calls };
		for (let n = 1; n <= parts.length; n++) {
			stream({ ...all, parts: parts.slice(0, n) });
			expect(serialize(view.listEl)).toBe(fromScratch(shell, 2));
		}
		expect(kinds(view)).toEqual(["first", "calls", "second", "calls", "third"]);
		// Only the answer itself can be copied and quoted.
		shell.emit({ streaming: false, messages: [live({ ...all, parts, streaming: false })] });
		expect(kinds(view)).toEqual(["first", "calls", "second", "calls", "third"]);
		const rows = view.listEl.querySelectorAll("[data-transcript-answer-row]");
		expect(rows.map((row) => Boolean(row.querySelector("[data-transcript-answer-foot]")))).toEqual([false, false, true]);
		view.dispose();
	});

	test("a line of steps goes on while the run does, and ends with it", () => {
		const { shell, view, stream } = streamingView([]);
		stream({ toolCalls: calls.slice(0, 1), parts: parts.slice(1, 2) });
		const line = () => view.listEl.querySelector("[data-transcript-activity]").dataset.status;
		expect(line()).toBe("running");
		shell.emit({ streaming: false, messages: [live({ toolCalls: calls.slice(0, 1), parts: parts.slice(1, 2), streaming: false })] });
		expect(line()).toBe("done");
		view.dispose();
	});

	test("an attempt that failed stays above the answer that followed it", () => {
		const { shell, view, stream } = streamingView([]);
		const failed = { kind: "failed", text: "503 busy" };
		stream({ parts: [failed], kind: "retry", retry: { attempt: 1, message: "503 busy" } });
		expect(kinds(view)).toEqual(["failed The answer failed: 503 busy"]);
		stream({ content: "here", parts: [failed, { kind: "text", text: "here" }] });
		expect(kinds(view)).toEqual(["failed The answer failed: 503 busy", "here"]);
		// The last attempt fails too: the run is over without an answer.
		shell.emit({ streaming: false, messages: [live({ streaming: false, kind: "error", content: "400 no", error: "400 no", parts: [failed] })] });
		expect(kinds(view)).toEqual([
			"failed The answer failed: 503 busy", "failed The answer failed: 400 no", "failed The run ended without an answer: 400 no",
		]);
		view.dispose();
	});

	test("Stop after a failed attempt says so below it", () => {
		const { shell, view } = streamingView([]);
		shell.emit({ streaming: false, messages: [live({ streaming: false, stopped: true, parts: [{ kind: "failed", text: "503" }] })] });
		expect(kinds(view)).toEqual(["failed The answer failed: 503", "stopped"]);
		view.dispose();
	});
});
