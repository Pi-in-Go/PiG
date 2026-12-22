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

test.each(Object.entries(CONTROLS))("%s controls are at least 44px high under a finger", (dir, controls) => {
	const css = readFileSync(new URL(`../${dir}/styles.css`, import.meta.url), "utf8");
	const block = /@media \(pointer: coarse\) \{\s*([^{}]+)\{([^{}]*)\}/.exec(css);
	expect(block?.[2]).toContain("min-height: 44px");
	const covered = block[1].split(",").map((selector) => selector.trim());
	for (const control of controls) {
		expect(covered).toContain(control);
		expect(css).toMatch(new RegExp(`\\${control} [^{}]*\\{|\\${control}[,:]`));
	}
});
