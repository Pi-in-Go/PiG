// SPDX-License-Identifier: MIT
import { beforeEach, expect, test } from "bun:test";
import { activityWords } from "./call-words.ts";
import { createRowCache } from "./rows/row-view.ts";
import { installDOM } from "./test_support.mjs";

beforeEach(() => { installDOM(); });

const calls = (...names) => names.map((name) => ({ name }));

test("a finished run says what it did, each tool once in the order it was first called", () => {
	expect(activityWords(calls("bash"))).toBe("Ran a command");
	expect(activityWords(calls("read", "bash", "read", "deploy", "deploy"))).toBe("Read 2 files, ran a command, used deploy 2 times");
	expect(activityWords([])).toBe("Thought");
	const cards = new Map([["bash", { tool: "bash", summary: (count, place) => `${place}:${count}` }]]);
	expect(activityWords(calls("edit", "bash"), cards)).toBe("Edited a file, later:1");
});

const call = (name, status) => ({ kind: "call", id: name, call: { kind: "call", toolCall: name, name, status, args: { command: "ls" } } });

test("a run's line names the newest step while it goes, then sums up, counting what failed", () => {
	const parent = document.createElement("div");
	const cache = createRowCache();
	const ctx = { conversation: "c", busy: true, onOpenSteps() {} };
	const show = (state, ...steps) => {
		cache.sync(parent, [{ kind: "activity", key: "r", state, steps }], ctx);
		return parent.childNodes[0].textContent;
	};
	expect(show("running", call("bash", "running"))).toContain("ls");
	const line = parent.childNodes[0];
	expect(show("done", call("bash", "done"), call("read", "error"))).toBe("Ran a command, read a file, 2 steps, 1 failed");
	expect(parent.childNodes[0]).toBe(line);
});
