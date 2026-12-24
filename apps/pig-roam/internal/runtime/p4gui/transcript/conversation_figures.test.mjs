// SPDX-License-Identifier: MIT
import { expect, test } from "bun:test";
import { contextOf, conversationFigures } from "./conversation-figures.ts";
import { createConversationFigures } from "./figures.ts";
import { installDOM } from "./test_support.mjs";

const said = (role, chars, more = {}) => ({ id: "m", role, content: "x".repeat(chars), ...more });
const tokens = { input: 100, output: 20, cacheRead: 300, cacheWrite: 5 };

test("durable request prices are separate from the turn's ledger and the preceding answers", () => {
	const cost = { input: 0.3, output: 0.5, cacheRead: 0.1, cacheWrite: 0.1, total: 1 };
	const usage = { ...tokens, cost };
	const spent = { ...tokens, input: 200, cost: { ...cost, input: 1.3, total: 2 } };
	const figures = conversationFigures({ messages: [
		said("assistant", 10, { tokens: usage, cost: 1 }),
		said("assistant", 20, { tokens: usage, spent, cost: 2 }),
	] });
	expect(figures.last.cost).toEqual(cost);
	expect(figures.spent.cost).toEqual({ input: 1.6, output: 1, cacheRead: 0.2, cacheWrite: 0.2, total: 3 });
});

test("a billed turn without itemized prices does not claim every category was free", () => {
	installDOM();
	const view = createConversationFigures(conversationFigures({ messages: [
		said("assistant", 20, { tokens, spent: { ...tokens }, cost: 0.25 }),
	] }));
	view.el.querySelector('[data-figure="cost"]').click();
	const detail = view.el.querySelector('[data-figure-detail="cost"]');
	expect(detail.querySelectorAll("dd").map((dd) => dd.textContent)).toEqual(["–", "–", "–", "–", "$0.25"]);
	view.update(conversationFigures({ messages: [
		said("assistant", 20, { tokens, spent: { ...tokens, input: 300 }, cost: 0.75 }),
	] }));
	const multiple = view.el.querySelector('[data-figure-detail="cost"]');
	expect(multiple.querySelectorAll("dd").at(-1).textContent).toBe("–");
	expect(multiple.textContent).toContain("$0.75");
});

test("the cost of each kind of token is shown, also when the provider billed another total", () => {
	installDOM();
	const cost = { input: 0.3, output: 0.5, cacheRead: 0.1, cacheWrite: 0, total: 0.7 };
	const amounts = (...messages) => createConversationFigures(conversationFigures({ messages })).el
		.querySelector('[data-figure-detail="cost"]').querySelectorAll("dd").map((dd) => dd.textContent);
	const priced = said("assistant", 1, { tokens: { ...tokens, cost }, spent: { ...tokens, cost }, cost: 0.7 });
	expect(amounts(priced)).toEqual(["$0.3", "$0.5", "$0.1", "$0.00", "$0.7"]);
	expect(amounts(priced, said("user", 1), said("assistant", 1, { cost: 0 }))).toEqual(["$0.3", "$0.5", "$0.1", "$0.00", "$0.7"]);
	expect(amounts(said("assistant", 1, { tokens, spent: tokens, cost: 1 }), priced)).toEqual(["–", "–", "–", "–", "$0.7"]);
});

test("the context is the newest answer's measure and an estimate of what came after it", () => {
	expect(contextOf([])).toBe(0);
	expect(contextOf([said("user", 7)])).toBe(2);
	expect(contextOf([said("user", 700), said("assistant", 9, { tokens }), said("user", 8)])).toBe(428);
});

test("a stopped, failed or unfinished answer adds nothing, and a summary replaces what came before it", () => {
	const before = [said("user", 700), said("assistant", 9, { tokens })];
	const other = { input: 9000 };
	expect(contextOf([...before, said("assistant", 70, { stopped: true, tokens: other })])).toBe(425);
	expect(contextOf([...before, said("assistant", 70, { error: "no", tokens: other })])).toBe(425);
	expect(contextOf([...before, said("assistant", 70, { streaming: true })])).toBe(425);
	expect(contextOf([...before, said("system", 35, { kind: "compaction" }), said("user", 7)])).toBe(12);
});

test("the figures take the window of the model in use, and sum what each answer spent", () => {
	const messages = [
		said("assistant", 1, { tokens, spent: { input: 150, output: 30, cacheRead: 300, cacheWrite: 5 }, cost: 0.25 }),
		said("assistant", 1, { tokens: { input: 10, output: 1, cacheRead: 30 }, cost: 0.5 }),
	];
	const models = [{ id: "a", contextWindow: 1000 }, { id: "b", contextWindow: 2000 }];
	const figures = conversationFigures({ messages, models, activeModel: "b" });
	expect([figures.context, figures.contextWindow, figures.last.cacheRead]).toEqual([41, 2000, 30]);
	expect([figures.spent.input, figures.spent.output, figures.spent.cost.total]).toEqual([160, 31, 0.75]);
	const fresh = conversationFigures({ messages: [], models, activeModel: "gone" });
	expect([fresh.context, fresh.contextWindow, fresh.last, fresh.spent]).toEqual([0, null, undefined, undefined]);
});
