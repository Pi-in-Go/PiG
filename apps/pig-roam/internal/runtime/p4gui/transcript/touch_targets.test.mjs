// SPDX-License-Identifier: MIT
import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";

/** The controls of each stylesheet that a finger has to hit. */
const CONTROLS = {
	transcript: [".pg-tr-btn", ".pg-tr-gap-btn", ".pg-tr-figure-btn", ".pg-tr-detail-option", ".pg-tr-line"],
	subagents_ops: [".pso-btn", ".pso-tab-btn", ".pso-link-btn", ".pso-icon-btn", ".pso-fold-btn", ".pso-chip", ".pso-row-open", ".pso-input"],
	docs_canvas: [".gdoc-btn", ".gdoc-input", ".gdoc-select", ".gdoc-row-btn", ".gdoc-outline-btn"],
	sessions_notes_tools: [".snt-btn", ".snt-icon-btn", ".snt-tab", ".snt-input", ".snt-select", ".snt-switch-row", ".snt-loc-pill", ".snt-loc-row", ".snt-loc-line"],
};

/** The rules inside a stylesheet's blocks for touch screens, each with its selectors and least height in pixels. */
function touchRules(css) {
	const rules = [];
	for (const media of css.matchAll(/@media [^{]*\(pointer: coarse\)[^{]*\{((?:[^{}]*\{[^{}]*\})*)/g)) {
		for (const [, selectors, body] of media[1].matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
			const height = /min-height: (?:max\()?(\d+)px/.exec(body)?.[1];
			rules.push({ selectors: selectors.split(",").map((selector) => selector.trim()), height: Number(height ?? 0) });
		}
	}
	return rules;
}

test.each(Object.entries(CONTROLS))("%s controls are at least 44px high under a finger", (dir, controls) => {
	const css = readFileSync(new URL(`../${dir}/styles.css`, import.meta.url), "utf8");
	const rules = touchRules(css);
	for (const control of controls) {
		const heights = rules.filter((rule) => rule.selectors.includes(control)).map((rule) => rule.height);
		expect([control, Math.max(0, ...heights) >= 44]).toEqual([control, true]);
		expect(css).toMatch(new RegExp(`\\${control} [^{}]*\\{|\\${control}[,:]`));
	}
});
