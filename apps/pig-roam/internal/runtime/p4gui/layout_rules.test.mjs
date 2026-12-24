// SPDX-License-Identifier: MIT
import { expect, test } from "bun:test";
import { readdirSync, readFileSync } from "node:fs";
import { columnMeasure } from "./transcript/markdown_blocks.ts";

const here = new URL("./", import.meta.url);
const sheets = readdirSync(here, { withFileTypes: true }).filter((entry) => entry.isDirectory()).map((entry) => `${entry.name}/styles.css`);
const read = (path) => { try { return readFileSync(new URL(path, here), "utf8"); } catch { return ""; } };

test("every stylesheet goes over to the phone layout at the same width", () => {
	// At 768px, an upright iPad's width, "max-width: 768px" and "min-width: 48rem" both hold: half a page each.
	const found = [...sheets, "../roam_theme.css"].flatMap((path) =>
		[...read(path).matchAll(/@media[^{]*max-width: (?:76\d(?:\.\d+)?px|4[78](?:\.\d+)?rem)[^{]*/g)].map(([rule]) => `${path}: ${rule.trim()}`));
	expect(found).toEqual([]);
});

test("a table's column keeps its line up to upstream's measures", () => {
	expect([[0, 24], [0, 25], [1, 16], [1, 17]].map(([at, width]) => columnMeasure(at, width))).toEqual(["nowrap", "24", "nowrap", "16"]);
});
