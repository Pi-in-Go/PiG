// Port of apps/p4/plugins/chrome/person-initial.tsx
// Renders the first Unicode glyph of a person's name, upper-cased, hidden from AT.

import { el } from "./types.ts";

export function createPersonInitial(name: string): HTMLElement {
  const first = Array.from(String(name || ""))[0]?.toUpperCase() ?? "";
  return el("span", {
    className: "pg-cs-person-initial",
    text: first,
    attrs: { "aria-hidden": "true", "data-person-initial": "" },
  });
}
