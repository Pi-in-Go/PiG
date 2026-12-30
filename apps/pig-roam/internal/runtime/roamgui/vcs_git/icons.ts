// SPDX-License-Identifier: MIT
// The line icons of the Changes pane, drawn as nodes: the page's policy allows no markup in strings.

const paths = {
  branch: "M14 4h6v6M20 4l-8 8v8M4 10V4h6M4 4l5.5 5.5",
  back: "M15 6l-6 6 6 6",
  check: "M5 12.5l4.5 4.5L19 7.5",
  closed: "M9 6l6 6-6 6",
  open: "M6 9l6 6 6-6",
  refresh: "M19 12a7 7 0 1 1-2.05-4.95L19 9M19 4v5h-5",
  split: "M5 5h5v14H5zM14 5h5v14h-5z",
  unified: "M4 5h16v5H4zM4 14h16v5H4z",
} as const;

export function icon(name: keyof typeof paths): SVGElement {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("class", "vcs-icon");
  const path = document.createElementNS(ns, "path");
  path.setAttribute("d", paths[name]);
  svg.append(path);
  return svg;
}
