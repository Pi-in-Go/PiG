// SPDX-License-Identifier: MIT
import { beforeEach, expect, test } from "bun:test";
import { createAnswerMarkdown } from "./answer-markdown.ts";
import { createCodeSection } from "./code-section.ts";
import { colorCode, useCodeColors } from "./code_colors.ts";
import { installDOM } from "./test_support.mjs";

const settle = () => new Promise((resolve) => setTimeout(resolve, 0));
let asked;
beforeEach(() => {
	installDOM();
	asked = [];
	// Every "k" is a keyword; the rest is plain.
	useCodeColors({ apiFetch: async (path, opts) => {
		const { code, ...of } = JSON.parse(opts.body);
		asked.push([path, code, of]);
		return { runs: of.language === "none" ? null : [...code].flatMap((c) => [1, c === "k" ? 2 : 0]) };
	} });
});
const kinds = (el) => [...el.querySelectorAll(".code-keyword")].map((each) => each.textContent).join("");

test("code shows plain, then in colors, and in colors at once when it is drawn again", async () => {
	const draw = (code, language) => {
		const el = document.createElement("code");
		el.textContent = code;
		colorCode(el, code, { language });
		return el;
	};
	const first = draw("a k", "x");
	expect([kinds(first), first.textContent]).toEqual(["", "a k"]);
	const twin = draw("a k", "x");
	await settle();
	expect([kinds(first), kinds(twin), first.textContent]).toEqual(["k", "k", "a k"]);
	expect(kinds(draw("a k", "x"))).toBe("k");
	expect(asked).toEqual([["/api/code/colors", "a k", { language: "x" }]]);
	const plain = draw("a k", "none");
	await settle();
	expect([kinds(plain), plain.textContent]).toEqual(["", "a k"]);
});

test("colors that come for code no longer shown are dropped", async () => {
	const el = document.createElement("code");
	colorCode(el, "old k", { language: "x" });
	el.textContent = "new k";
	colorCode(el, "new k", { language: "none" });
	await settle();
	expect([kinds(el), el.textContent]).toEqual(["", "new k"]);
});

test("an answer's code gets its colors once it is written", async () => {
	const answer = createAnswerMarkdown({ text: "```x\nk1", writing: true });
	await settle();
	answer.update("```x\nk1 k2\n", true);
	await settle();
	expect(asked).toEqual([]);
	answer.update("```x\nk1 k2\n```\nand", true);
	await settle();
	expect([asked.length, asked[0][1], kinds(answer.el)]).toEqual([1, "k1 k2", "kk"]);
	answer.update("```x\nk1 k2 k3\n```\nand more", false);
	await settle();
	expect(kinds(answer.el)).toBe("kkk");
	expect(answer.el.querySelector("code").textContent).toBe("k1 k2 k3");
});

test("a cut section asks for all its code and colors the lines it shows", async () => {
	const code = Array.from({ length: 20 }, (_, i) => `k${i}`).join("\n");
	const start = createCodeSection({ label: "Content", code, of: { file: "a.x" } });
	const end = createCodeSection({ label: "Output", code, keep: "end", of: { file: "a.x" } });
	await settle();
	expect([start, end].map((el) => el.querySelector("code").textContent)).toEqual([code.split("\n").slice(0, 12).join("\n"), code.split("\n").slice(-10).join("\n")]);
	expect([kinds(start).length, kinds(end).length, asked.length]).toEqual([12, 10, 1]);
	start.querySelector(".pg-tr-code-toggle").click();
	expect(kinds(start).length).toBe(20);
});

test("an edit's two sides are colored apart, in its file's language", async () => {
	const code = "-1 k old\n+1 k new\n 2 kk\n   ...\n+9 k9";
	const el = createCodeSection({ label: "Changes", code, diff: "numbered", of: { file: "a.x" } });
	await settle();
	expect(asked.map(([, text, of]) => [text, of])).toEqual([["k old\nkk", { file: "a.x" }], ["k new\nkk\nk9", { file: "a.x" }]]);
	expect(el.querySelectorAll("[data-diff]").map((line) => [kinds(line), line.textContent])).toEqual([
		["k", "-1 k old\n"], ["k", "+1 k new\n"], ["kk", " 2 kk\n"], ["", "   ...\n"], ["k", "+9 k9\n"],
	]);
});

test("a long edit colors the lines on screen only", async () => {
	const watching = new Map();
	globalThis.IntersectionObserver = class {
		constructor(tell) { this.tell = tell; }
		observe(el) { watching.set(el, this); }
		unobserve(el) { watching.delete(el); }
	};
	try {
		const code = Array.from({ length: 800 }, (_, i) => `+${String(i + 1).padStart(3)} k k`).join("\n");
		const el = createCodeSection({ label: "Changes", code, diff: "numbered", of: { file: "b.x" } });
		el.querySelector(".pg-tr-code-toggle").click();
		await settle();
		const lines = el.querySelectorAll("[data-diff]");
		expect([lines.length, kinds(el), lines[799].textContent]).toEqual([800, "", "+800 k k\n"]);
		const last = lines[799].children[0];
		watching.get(last).tell([{ target: last, isIntersecting: true }]);
		expect([kinds(lines[799]), kinds(lines[798]), watching.has(last)]).toEqual(["kk", "", false]);
	} finally {
		delete globalThis.IntersectionObserver;
	}
});
