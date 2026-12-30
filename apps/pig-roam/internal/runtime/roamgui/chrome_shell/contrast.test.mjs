// SPDX-License-Identifier: MIT
// WCAG AA (4.5:1) of every text color the shell stylesheets set, computed from the theme tokens.
import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";

const read = (path) => readFileSync(new URL(path, import.meta.url), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
const SHEETS = ["chrome_shell", "commands_search", "auth_providers", "onboarding"];

// The innermost rules of a sheet, with the selector of each.
const rulesOf = (css) => [...css.matchAll(/([^{};]+)\{([^{}]*)\}/g)].map(([, selector, body]) => ({
  selector: selector.trim().replace(/\s+/g, " "),
  props: Object.fromEntries(body.split(";").map((line) => line.split(/:(.*)/s).map((part) => part?.trim())).filter(([name, value]) => name && value)),
}));

function tokens(theme) {
  const out = {};
  for (const { selector, props } of rulesOf(read("../../roam_theme.css"))) {
    const dark = /\[data-theme=["']?dark/.test(selector);
    const light = /\[data-theme=["']?light/.test(selector);
    if (!/:root|html/.test(selector) || (theme === "dark" ? light && !dark : dark && !light)) continue;
    for (const [name, value] of Object.entries(props)) if (name.startsWith("--")) out[name] = value;
  }
  return out;
}

// [r, g, b, alpha], or undefined for a value this test does not judge (inherit, gradients).
function color(value, vars) {
  value = value.trim();
  let m;
  if ((m = value.match(/^var\((--[\w-]+)(?:,\s*(.*))?\)$/s))) return m[1] in vars ? color(vars[m[1]], vars) : m[2] && color(m[2], vars);
  if ((m = value.match(/^#([0-9a-f]{3}|[0-9a-f]{6})$/i))) return [...(m[1].length === 3 ? [...m[1]].map((c) => c + c).join("") : m[1]).matchAll(/../g)].map(([c]) => parseInt(c, 16)).concat(1);
  if ((m = value.match(/^rgba?\(([^)]*)\)$/))) {
    const n = m[1].split(/[\s,/]+/).filter(Boolean).map((c) => c.endsWith("%") ? parseFloat(c) / 100 : Number(c));
    return n.length === 3 ? [...n, 1] : n;
  }
  if ((m = value.match(/^color-mix\(in srgb,\s*(.+?)\s+(\d+)%,\s*(.+)\)$/))) {
    const [a, b, share] = [color(m[1], vars), color(m[3], vars), m[2] / 100];
    return a && b && a.map((c, i) => c * share + b[i] * (1 - share));
  }
}
const over = (top, under) => under.map((c, i) => i === 3 ? 1 : top[i] * top[3] + c * (1 - top[3]));
const luminance = (c) => c.slice(0, 3).map((x) => (x /= 255) <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4).reduce((sum, x, i) => sum + x * [0.2126, 0.7152, 0.0722][i], 0);
const ratio = (a, b) => { const [x, y] = [luminance(a), luminance(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };

test("text in the shell reaches 4.5:1 in both themes", () => {
  const low = [];
  let checked = 0;
  for (const theme of ["light", "dark"]) {
    const vars = tokens(theme);
    const bases = ["var(--bg)", "var(--bg-panel)"].map((value) => color(value, vars));
    expect(bases[0]).toEqual(theme === "dark" ? [16, 28, 26, 1] : [255, 255, 255, 1]);
    expect(color("var(--accent)", vars)).toEqual(theme === "dark" ? [37, 201, 155, 1] : [0, 133, 103, 1]);
    for (const sheet of SHEETS) {
      for (const { selector, props } of rulesOf(read(`../${sheet}/styles.css`))) {
        const text = props.color && color(props.color, vars);
        // Icons and dots need 3:1 only, and disabled controls nothing.
        if (!text || /disabled/.test(selector) || /^\.rh-(tile|provider) \.rh-|\.onb-dot-active$/.test(selector)) continue;
        // A rule that sets only the text of a filled button relies on the accent below it.
        const background = props.background ?? props["background-color"] ?? (props.color.includes("--on-accent") ? "var(--accent)" : undefined);
        const fill = background && color(background, vars);
        const worst = Math.min(...bases.map((base) => { const under = fill ? over(fill, base) : base; return ratio(over(text, under), under); }));
        checked++;
        if (worst < 4.5) low.push(`${theme} ${sheet} ${selector}: ${worst.toFixed(2)}`);
      }
    }
  }
  expect(low).toEqual([]);
  expect(checked).toBeGreaterThan(150);
});
