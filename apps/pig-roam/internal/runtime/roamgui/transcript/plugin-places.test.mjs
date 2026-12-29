// SPDX-License-Identifier: MIT
import { afterEach, beforeEach, expect, test } from "bun:test";
import { createTestDOM } from "../dom_test_helper.mjs";
import { createComposerPlaces } from "./plugin-places.ts";

let dom;
beforeEach(() => { dom = createTestDOM(); });
afterEach(() => dom?.cleanup?.());

test("each place is lent once per conversation and taken back when it changes or goes", () => {
	const lent = new Map();
	const places = createComposerPlaces({
		lend(el, place) { lent.set(el, place); return () => { if (lent.get(el) === place) lent.delete(el); }; },
		workspace: () => "/work", insert() {}, focus() {},
	});
	expect(lent.size).toBe(0);
	places.show(null);
	expect([...lent.values()].map((p) => [p.slot, "session" in p])).toEqual([["controls", false], ["footer", false], ["below", false]]);
	places.show("c1");
	expect([...lent.values()].map((p) => p.session)).toEqual(["c1", "c1", "c1"]);
	places.dispose();
	expect(lent.size).toBe(0);
});
