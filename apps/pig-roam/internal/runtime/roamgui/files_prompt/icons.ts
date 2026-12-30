// SPDX-License-Identifier: MIT
// The line icons of the Files views, drawn as nodes: the page's policy allows no markup in strings.

const paths = {
  chevron: "M9 6l6 6-6 6",
  close: "M6 6l12 12M18 6L6 18",
  download: "M12 4v11M7 10l5 5 5-5M5 20h14",
  file: "M6 3h8l4 4v14H6zM14 3v5h4M9 12h6M9 16h6",
  folder: "M3 6h6l2 2h10v11H3z",
  "folder-open": "M3 19V6h6l2 2h8v3M3 19l3-8h16l-3 8z",
  link: "M7 17L17 7M9 7h8v8",
  more: "M5 12h.01M12 12h.01M19 12h.01",
  refresh: "M20 5v5h-5M20 10a8 8 0 1 0 0 5",
  upload: "M12 16V5M7 10l5-5 5 5M5 20h14",
} as const;

export type IconName = keyof typeof paths;

export function icon(name: IconName): SVGElement {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("class", `pfp-icon pfp-icon-${name}`);
  const path = document.createElementNS(ns, "path");
  path.setAttribute("d", paths[name]);
  svg.append(path);
  return svg;
}

/** The icon of an entry of a folder. */
export const entryIcon = (kind: string): SVGElement =>
  icon(kind === "directory" ? "folder" : kind === "symlink" ? "link" : "file");
