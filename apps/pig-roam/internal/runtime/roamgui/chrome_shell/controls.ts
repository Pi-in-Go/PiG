// SPDX-License-Identifier: MIT
// The frame's icons and buttons.

import { el } from "./types.ts";

const paths = {
  add: "M12 5v14M5 12h14",
  changes: "M14 4h6v6M20 4l-8 8v8M4 10V4h6M4 4l5.5 5.5",
  search: "M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0ZM15 15l6 6",
  home: "M3 11l9-8 9 8M5 10v10h14V10",
  coding: "m7 7-5 5 5 5m10-10 5 5-5 5M14 4l-4 16",
  transcript: "M4 4h16v13H9l-5 4zM8 9h8m-8 4h5",
  files: "M3 6a2 2 0 0 1 2-2h5l2 3h7a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z",
  terminals: "M4 5h16a1 1 0 0 1 1 1v12a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1ZM3 7.5h18M7 11l2.5 2.5L7 16m5 0h5",
  inspector: "M3 4h18v16H3zM14 4v16",
  drawer: "M3 6h18M3 12h18M3 18h18",
  keys: "M14 13a6 6 0 1 0-3-3l-8 8v3h4v-3h3v-2zM17 7h.1",
  policy: "M12 2l8 3v6q0 7-8 11-8-4-8-11V5zM8 11l3 3 5-5",
  me: "M16 8a4 4 0 1 1-8 0 4 4 0 1 1 8 0ZM4 21a8 7 0 0 1 16 0",
  "sign-out": "M10 4H5v16h5M9 12h12M17 8l4 4-4 4",
  dark: "M21 13A9 9 0 0 1 11 3a9 9 0 1 0 10 10Z",
  light: "M16 12a4 4 0 1 1-8 0 4 4 0 1 1 8 0ZM12 2v2m0 16v2M2 12h2m16 0h2M5 5l1 1m12 12 1 1M5 19l1-1M18 6l1-1",
  close: "m6 6 12 12M18 6 6 18",
  plugins: "M4 4h6a3 3 0 1 1 6 0h4v6a3 3 0 1 1 0 6v4h-6a3 3 0 1 0-6 0H4v-6a3 3 0 1 0 0-6z",
  settings: "M4 6h9m4 0h3M4 12h3m4 0h9M4 18h9m4 0h3M13 4v4M7 10v4m6 2v4",
  file: "M6 3h8l4 4v14H6zM14 3v4h4M9 12h6m-6 4h6",
  more: "M5 12h.1M12 12h.1M19 12h.1",
  steps: "M8 6h13M8 12h13M8 18h13M3 6h.1M3 12h.1M3 18h.1",
  back: "M20 12H4m7-7-7 7 7 7",
  link: "M10 14a4 4 0 0 0 6 0l4-4a4 4 0 0 0-6-6l-1 1m1 5a4 4 0 0 0-6 0l-4 4a4 4 0 0 0 6 6l1-1",
  keyboard: "M3 6h18v12H3zM7 10h.1m3.3 0h.1m3.3 0h.1m3.1 0h.1M8 14h8",
  archive: "M21 8v13H3V8M1 3h22v5H1zM10 12h4",
  things: "M12 3 3 9l9 6 9-6zM3 14l9 6 9-6",
  document: "M14 3H6v18h12V7zM14 3v4h4M9 12h6M9 16h6",
  help: "M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0ZM9 9a3 3 0 1 1 5 2c-1 1-2 1-2 3m0 3h.01",
};

export type Glyph = keyof typeof paths;

export function icon(name: Glyph) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("aria-hidden", "true");
  const path = document.createElementNS(ns, "path");
  path.setAttribute("d", paths[name]);
  svg.appendChild(path);
  return svg;
}

/** PiG's pig, in the sprite the user chose: the mark on every link to Home. */
export function homeMark(): HTMLElement {
  return el("img", { className: "pg-cs-home-mark", attrs: { src: "/logo.png", alt: "" } });
}

export function button(action: string, label: string, run: () => void, glyph?: Glyph | "brand", compact = false) {
  const b = el("button", {
    className: compact ? "roam-button roam-icon" : "roam-button",
    attrs: { type: "button", title: label, "aria-label": label, "data-roam-action": action },
  });
  if (glyph === "brand") b.append(el("img", { attrs: { src: "/logo.png", alt: "" } }));
  else if (glyph) b.append(icon(glyph));
  if (!compact) b.append(el("span", { text: label }));
  b.addEventListener("click", () => {
    // Pointer activation does not always focus buttons (notably in Safari).
    if (document.activeElement !== b) b.focus({ preventScroll: true });
    run();
  });
  return b;
}
