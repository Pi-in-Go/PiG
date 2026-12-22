// SPDX-License-Identifier: MIT
// On a touch screen every control of the workspace plugins is at least 44px high, and a text field is 16px so that a
// phone doesn't zoom into it. This reads the stylesheets; it doesn't lay out a page.

import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";

const CONTROLS = {
  coding: [".pgc-btn", ".pgc-icon-btn", ".pgc-menu-item", ".pgc-input", ".pgc-select", ".pgc-pane-tab-btn", ".pgc-chip-tab", ".pgc-chip-remove", ".pgc-pane-tab-close"],
  files_prompt: [".pfp-btn", ".pfp-seg-btn", ".pfp-choice-row", ".pfp-menu-item", ".pfp-tree-row", ".pfp-tree-btn", ".pfp-input", ".pfp-crumb-btn", ".pfp-switch-row"],
  things: [".pt-btn", ".pt-gear", ".pt-row", ".pt-more", ".pt-pick-option", ".pt-input", ".pt-switch-label"],
  vcs_git: [".gvg-btn", ".gvg-tab", ".gvg-select", ".gvg-input", ".gvg-file-btn", ".gvg-check-label"],
};
const FIELDS = { coding: ".pgc-input", files_prompt: ".pfp-input", things: ".pt-input", vcs_git: ".gvg-input" };

for (const [dir, controls] of Object.entries(CONTROLS)) {
  test(`${dir}: controls are 44px high on a touch screen`, () => {
    const css = readFileSync(new URL(`../${dir}/styles.css`, import.meta.url), "utf8");
    const at = css.lastIndexOf("@media (pointer: coarse)");
    expect(at).toBeGreaterThan(-1);
    const rules = [...css.slice(css.indexOf("{", at) + 1).matchAll(/([^{}]+)\{([^{}]*)\}/g)];
    const covered = (prop, value) =>
      new Set(rules.filter(([, , body]) => body.includes(`${prop}: ${value}`)).flatMap(([, s]) => s.split(",").map((one) => one.trim())));
    const high = covered("min-height", "44px");
    expect(controls.filter((c) => !high.has(c))).toEqual([]);
    expect(covered("font-size", "16px").has(FIELDS[dir])).toBe(true);
    for (const control of controls) expect(css.slice(0, at)).toContain(control);
  });
}
