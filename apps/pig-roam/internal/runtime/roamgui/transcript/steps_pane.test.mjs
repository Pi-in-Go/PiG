// SPDX-License-Identifier: MIT
import { beforeEach, expect, test } from "bun:test";
import { createCodeSection } from "./code-section.ts";
import { createRowCache } from "./rows/row-view.ts";
import { chatMessagesToRows } from "./session-view.ts";
import { createStepsView } from "./steps-view.ts";
import { installDOM } from "./test_support.mjs";

beforeEach(() => { installDOM(); });

const call = (id, name, args, more = {}) => ({
	kind: "call", id, call: { toolCall: id, name, args: JSON.stringify(args), status: "done", ...more },
});
const shown = (...steps) => {
	const view = createStepsView({ spot: { conversation: "c", run: steps[0].id }, steps });
	return { view, items: view.el.querySelectorAll("[data-timeline-item]") };
};
const parts = (item) => ["title", "desc", "end"].map((part) => item.querySelector(`.pg-tr-tl-${part}`)?.textContent ?? "");

test("a step says what was done, its result and its time, and is closed until pressed", () => {
	const { items } = shown(
		call("a", "bash", { command: "sleep 1; echo tool-ran" }, { output: "first\ntool-ran\n", durationMs: 1065 }),
		call("b", "bash", { command: "rg needle" }, { status: "error", error: "bad pattern\n\nCommand exited with code 2", durationMs: 40 }),
		call("c", "bash", { command: "sleep 99" }, { status: "error", error: "Command timed out after 5 seconds" }),
		call("d", "read", { path: "src/app.ts", offset: 5, limit: 10 }, { output: "x" }),
		call("e", "read", { path: "gone.ts" }, { status: "error", error: "ENOENT: no such file or directory, open 'gone.ts'" }),
		call("f", "write", { path: "/w/new.ts", content: "a" }),
		call("g", "deploy", { target: "x" }, { output: "ok" }),
	);
	expect(items.map(parts)).toEqual([
		["Ran sleep 1; echo tool-ran", "tool-ran", "1.0s"],
		["Searched rg needle", "bad pattern", "exit 2 · 40ms"],
		["Ran sleep 99", "Command timed out after 5 seconds", "timed out"],
		["Read app.ts", "Lines 5–14", ""],
		["Read gone.ts", "No such file: gone.ts", "Failed"],
		["Wrote new.ts", "/w/new.ts", ""],
		["deploy x", "", ""],
	]);
	for (const item of items) expect(item.querySelector(".pg-tr-tl-panel").hidden).toBe(true);
	expect(items[0].querySelector("pre").textContent).toBe("$ sleep 1; echo tool-ranfirst\ntool-ran");
	expect(items[1].querySelector("pre").textContent).not.toContain("exited with code");
	expect(items[6].textContent).toContain('"target": "x"');
});

test("an edit shows the replacements it asked for", () => {
	const { items } = shown(
		call("a", "edit", { path: "a.ts", edits: [{ oldText: "one", newText: "two\nthree" }] }, { output: "Successfully replaced" }),
		call("b", "edit", { path: "a.ts", oldText: "x", newText: "y" }),
	);
	const lines = items[0].querySelectorAll("[data-diff]");
	expect(lines.map((line) => [line.dataset.diff, line.textContent])).toEqual([
		["hunk", "@@\n"], ["remove", "-one\n"], ["add", "+two\n"], ["add", "+three\n"],
	]);
	expect(items[0].textContent).not.toContain("Successfully");
	expect(items[1].querySelectorAll("[data-diff]")).toHaveLength(3);
});

test("an edit that worked shows what changed in the file, its lines with their numbers", () => {
	const args = { path: "a.ts", oldText: "x", newText: "y" };
	const details = { diff: " 1 one\n-2 x\n+2 y\n   ...\n 9 ", patch: "p" };
	const { items } = shown(
		call("a", "edit", args, { details }),
		call("b", "edit", args, { details, status: "error", error: "no" }),
		call("c", "edit", args, { details: { diff: { not: "text" } } }),
	);
	const lines = items.map((item) => item.querySelectorAll("[data-diff]").map((line) => [line.dataset.diff, line.textContent]));
	expect(lines[0]).toEqual([["same", " 1 one\n"], ["remove", "-2 x\n"], ["add", "+2 y\n"], ["same", "   ...\n"], ["same", " 9 \n"]]);
	for (const asked of lines.slice(1)) expect(asked).toEqual([["hunk", "@@\n"], ["remove", "-x\n"], ["add", "+y\n"]]);
	const long = shown(call("d", "edit", args, { details: { diff: Array.from({ length: 30 }, (_, i) => `+${String(i + 1).padStart(2)} l`).join("\n") } })).items[0];
	const toggle = long.querySelector(".pg-tr-code-toggle");
	expect([long.querySelectorAll("[data-diff]").length, toggle.textContent]).toEqual([12, "Show all 30 lines"]);
	toggle.click();
	expect([long.querySelectorAll("[data-diff]").length, toggle.textContent]).toEqual([30, "Show the first 12 lines"]);
});

test("a chat's messages carry what an edit changed to its step", () => {
	const messages = [{ id: "m", role: "assistant", content: "", toolCalls: [{ id: "t", name: "edit", status: "ok", details: { diff: "+1 a" } }] }];
	for (const detail of [1, 4]) {
		const found = JSON.stringify(chatMessagesToRows(messages, { detail }));
		expect(found).toContain('"diff":"+1 a"');
	}
});

test("the running call is open until the reader chooses, and a press at a step opens that one", () => {
	const running = (id) => call(id, "bash", { command: id }, { status: "running" });
	const spot = { conversation: "c", run: "a" };
	const view = createStepsView({ spot, steps: [running("a")] });
	const open = () => view.el.querySelectorAll(".pg-tr-tl-trigger").map((each) => each.getAttribute("aria-expanded"));
	expect(open()).toEqual(["true"]);
	const steps = [call("a", "bash", { command: "a" }), running("b")];
	view.setRun(spot, steps);
	expect(open()).toEqual(["false", "true"]);
	view.el.querySelectorAll(".pg-tr-tl-trigger")[0].click();
	view.setRun(spot, [...steps, running("c")]);
	expect(open()).toEqual(["true", "true", "false"]);
	view.setRun({ ...spot, step: "c" }, [...steps, running("c")]);
	expect(open()).toEqual(["true", "true", "true"]);
});

test("long code is cut at its start or its end, whole once opened", () => {
	const code = Array.from({ length: 20 }, (_, i) => `l${i}`).join("\n");
	for (const [keep, first, count] of [["start", "l0", 12], ["end", "l10", 10]]) {
		const el = createCodeSection({ label: "Output", code, keep });
		const lines = () => el.querySelector("code").textContent.split("\n");
		expect([lines()[0], lines().length]).toEqual([first, count]);
		el.querySelector(".pg-tr-code-toggle").click();
		expect(lines()).toHaveLength(20);
	}
	expect(createCodeSection({ label: "Output", code: "a" }).querySelector(".pg-tr-code-toggle")).toBeNull();
});

test("a final newline closes a line, not an extra line displacing a terminal result", () => {
	const ten = Array.from({ length: 10 }, (_, i) => `line ${i + 1}\n`).join("");
	const output = (code) => createCodeSection({ label: "Terminal", keep: "end", code });
	expect(output(ten).querySelector(".pg-tr-code-toggle") === null).toBe(true);
	const long = output(`first\n${ten}`);
	expect(long.querySelector("code").textContent).toBe(ten.slice(0, -1));
	long.querySelector(".pg-tr-code-toggle").click();
	expect(long.querySelector("code").textContent).toBe(`first\n${ten.slice(0, -1)}`);
	expect(output("one\n\n").querySelector("code").textContent).toBe("one\n");
});

test("a run's line shows the time from its first call's start to its last call's end", () => {
	const at = (s) => new Date(1_760_000_000_000 + s * 1000).toISOString();
	const messages = [
		{ id: "1", role: "assistant", content: "", toolCalls: [{ id: "a", name: "bash", status: "ok", startedAt: at(0), endedAt: at(2) }] },
		{ id: "2", role: "assistant", content: "", toolCalls: [{ id: "b", name: "bash", status: "ok", startedAt: at(60), endedAt: at(65.9) }] },
		{ id: "3", role: "assistant", content: "Done" },
		{ id: "4", role: "assistant", content: "", toolCalls: [{ id: "c", name: "bash", status: "ok" }] },
	];
	const rows = chatMessagesToRows(messages).filter((row) => row.kind === "activity");
	expect(rows[0].steps[1].call.durationMs).toBe(5900);
	const parent = document.createElement("div");
	const cache = createRowCache();
	cache.sync(parent, rows, { conversation: "c", busy: false, onOpenSteps() {} });
	expect(parent.childNodes.map((line) => line.querySelector(".pg-tr-line-end").textContent)).toEqual(["1m 05s", ""]);
	cache.setShowingRun("b");
	expect(parent.childNodes.map((line) => line.getAttribute("aria-expanded"))).toEqual(["true", "false"]);
	cache.clear();
});
