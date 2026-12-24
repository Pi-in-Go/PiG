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

/** The rules inside a stylesheet's blocks for touch screens, each with its selectors and body. */
function touchRules(css) {
  const rules = [];
  for (const media of css.matchAll(/@media [^{]*\(pointer: coarse\)[^{]*\{((?:[^{}]*\{[^{}]*\})*)/g)) {
    for (const [, selectors, body] of media[1].matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
      rules.push({ selectors: selectors.split(",").map((selector) => selector.trim()), body });
    }
  }
  return rules;
}

for (const [dir, controls] of Object.entries(CONTROLS)) {
  test(`${dir}: controls are 44px high on a touch screen`, () => {
    const css = readFileSync(new URL(`../${dir}/styles.css`, import.meta.url), "utf8");
    const rules = touchRules(css);
    const pixels = (control, prop) =>
      Math.max(0, ...rules.filter((rule) => rule.selectors.includes(control)).map((rule) => Number(new RegExp(`${prop}: [^;]*?(\\d+)px`).exec(rule.body)?.[1] ?? 0)));
    expect(controls.filter((control) => pixels(control, "min-height") < 44)).toEqual([]);
    expect(pixels(FIELDS[dir], "font-size")).toBeGreaterThanOrEqual(16);
    const mouse = css.slice(0, [...css.matchAll(/@media [^{]*\(pointer: coarse\)/g)].at(-1).index);
    expect(controls.filter((control) => !mouse.includes(control))).toEqual([]);
  });
}
