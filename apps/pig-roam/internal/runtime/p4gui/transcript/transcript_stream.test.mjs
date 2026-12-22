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
	test("a fence with an info string or inline triple backticks renders instead of hanging the page", () => {
		const titled = createAnswerMarkdown({ text: "```ts title=\"a.ts\"\nconst a = 1;\n```\nafter" }).el;
		expect(titled.querySelector("pre").textContent).toBe("const a = 1;");
		expect(titled.querySelector(".pg-tr-md-codehead").textContent).toContain("ts");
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
		step().click();
		step().focus();
		stream({ toolCalls: [{ ...call, status: "done", output: "listing" }] });
		expect(step().getAttribute("aria-expanded")).toBe("true");
		expect(document.activeElement).toBe(step());
		expect(view.listEl.querySelector("[data-step-detail]").textContent).toContain("listing");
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
