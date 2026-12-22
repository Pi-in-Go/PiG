// Strict CSP-compliant DOM helpers for @pig-roam/gui-coding.
// Builds all nodes via createElement, textContent, classList, dataset, and ARIA attributes only.

import type { CodingShellLike, IconName } from "./types.ts";

export type AttrValue = string | number | boolean | null | undefined;

export function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  opts: {
    className?: string;
    text?: string;
    attrs?: Record<string, AttrValue>;
    dataset?: Record<string, string | undefined>;
    children?: Array<Node | string | null | undefined | false>;
  } = {}
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (opts.className) node.className = opts.className;
  if (opts.text !== undefined) node.textContent = opts.text;
  if (opts.attrs) {
    for (const [k, v] of Object.entries(opts.attrs)) {
      if (v === undefined || v === null || v === false) continue;
      node.setAttribute(k, v === true ? "" : String(v));
    }
  }
  if (opts.dataset) {
    for (const [k, v] of Object.entries(opts.dataset)) {
      if (v === undefined) continue;
      node.dataset[k] = v;
    }
  }
  if (opts.children) {
    for (const child of opts.children) {
      if (!child) continue;
      node.appendChild(typeof child === "string" ? document.createTextNode(child) : child);
    }
  }
  return node;
}

export function clearEl(node: HTMLElement): void {
  if (typeof node.replaceChildren === "function") {
    node.replaceChildren();
    return;
  }
  while (node.firstChild) node.removeChild(node.firstChild);
}

const ICON_GLYPHS: Readonly<Record<IconName, string>> = {
  add: "+",
  more: "⋯",
  expand: "▾",
  collapse: "▴",
  folder: "📁",
  chat: "💬",
  code: "</>",
  settings: "⚙",
  archive: "🗄",
  unarchive: "↩",
  delete: "🗑",
  edit: "✎",
  link: "🔗",
  share: "👥",
  move: "↗",
  hide: "⊘",
  show: "◉",
  check: "✓",
  close: "×",
  back: "←",
  menu: "☰",
  people: "👥",
  person: "●",
  search: "⌕",
  send: "↑",
  thing: "◆",
  files: "▤",
  diff: "±",
  terminal: ">_",
  mcp: "⬡",
  skills: "✦",
  open: "↗",
  arrowDown: "▾",
  sidebar: "◧",
  inbox: "📥",
  layersNone: "◇",
  layersContent: "◫",
  layersAll: "▤",
};

const ICON_PATHS: Partial<Record<IconName, string>> = {
  add: "M12 5v14M5 12h14",
  more: "M6 12h.01M12 12h.01M18 12h.01",
  expand: "m6 9 6 6 6-6",
  collapse: "m18 15-6-6-6 6",
  arrowDown: "m6 9 6 6 6-6",
  check: "M20 6 9 17l-5-5",
  close: "M18 6 6 18M6 6l12 12",
  back: "M19 12H5m7 7-7-7 7-7",
  menu: "M4 6h16M4 12h16M4 18h16",
  folder: "M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z",
  chat: "M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z",
  settings: "M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6Z M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.6.85 1 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1Z",
  archive: "M21 8v13H3V8M1 3h22v5H1zM10 12h4",
  delete: "M3 6h18M8 6V4h8v2M19 6l-1 14H6L5 6",
  edit: "M12 20h9M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z",
  search: "M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16Zm10 2-4.35-4.35",
  send: "M12 19V5m-6 6 6-6 6 6",
  sidebar: "M3 4h18v16H3zM9 4v16",
  open: "M15 3h6v6M10 14 21 3M21 14v5a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5",
  link: "M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71",
  people: "M17 21v-2a4 4 0 0 0-4-4H5a4 4 0 0 0-4 4v2M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8Zm14 10v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75",
  inbox: "M22 12h-6l-2 3h-4l-2-3H2M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z",
  layersNone: "M12 4 3 9l9 5 9-5-9-5Z",
  layersContent: "M12 3 3 8l9 5 9-5-9-5ZM3 13l9 5 9-5",
  layersAll: "M12 2 3 7l9 5 9-5-9-5ZM3 12l9 5 9-5M3 17l9 5 9-5",
};

export function createIcon(name: IconName, className?: string): HTMLElement {
  const wrap = el("span", {
    className: className ? `pgc-icon ${className}` : "pgc-icon",
    attrs: { "aria-hidden": "true" },
    dataset: { codingIcon: name },
  });
  const pathData = ICON_PATHS[name];
  if (pathData && typeof document.createElementNS === "function") {
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("width", "16");
    svg.setAttribute("height", "16");
    svg.setAttribute("fill", "none");
    svg.setAttribute("stroke", "currentColor");
    svg.setAttribute("stroke-width", "1.75");
    svg.setAttribute("stroke-linecap", "round");
    svg.setAttribute("stroke-linejoin", "round");
    const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
    path.setAttribute("d", pathData);
    svg.appendChild(path);
    wrap.appendChild(svg);
  } else {
    wrap.textContent = ICON_GLYPHS[name] || "•";
  }
  return wrap;
}

export function iconButton(opts: {
  icon: IconName;
  label: string;
  className?: string;
  pressed?: boolean;
  expanded?: boolean;
  disabled?: boolean;
  attrs?: Record<string, AttrValue>;
  onClick?: (ev: Event) => void;
}): HTMLButtonElement {
  const b = el("button", {
    className: opts.className ? `pgc-icon-btn ${opts.className}` : "pgc-icon-btn",
    attrs: {
      type: "button",
      "aria-label": opts.label,
      title: opts.label,
      ...(opts.pressed !== undefined ? { "aria-pressed": String(opts.pressed) } : {}),
      ...(opts.expanded !== undefined ? { "aria-expanded": String(opts.expanded) } : {}),
      ...(opts.disabled ? { disabled: true } : {}),
      ...(opts.attrs || {}),
    },
    children: [createIcon(opts.icon)],
  });
  if (opts.onClick) b.addEventListener("click", opts.onClick);
  return b;
}

export function ensureStylesheet(shell: CodingShellLike, pkgName = "@pig-roam/gui-coding"): void {
  if (typeof document === "undefined" || !document.head) return;
  const href =
    typeof shell.pluginAssetUrl === "function"
      ? shell.pluginAssetUrl(pkgName, "styles.css")
      : `/plugins/${pkgName}/assets/styles.css`;
  const existing = document.querySelectorAll('link[rel="stylesheet"]');
  for (const node of Array.from(existing)) {
    if (node.getAttribute("href") === href || node.getAttribute("data-pig-roam-gui-css") === pkgName) {
      return;
    }
  }
  const link = el("link", {
    attrs: {
      rel: "stylesheet",
      href,
      "data-pig-roam-gui-css": pkgName,
    },
  });
  document.head.appendChild(link);
}

export function matchesWords(text: string, query: string): boolean {
  const q = query.trim().toLowerCase();
  if (!q) return true;
  const hay = text.toLowerCase();
  return q.split(/\s+/).every((part) => hay.includes(part));
}

export function timeAgo(iso?: string, nowMs = Date.now()): string {
  if (!iso) return "";
  const parsed = Date.parse(iso);
  if (!Number.isFinite(parsed)) return "";
  const diffSec = Math.max(0, Math.floor((nowMs - parsed) / 1000));
  if (diffSec < 60) return "now";
  const min = Math.floor(diffSec / 60);
  if (min < 60) return `${min}m`;
  const hr = Math.floor(min / 60);
  if (hr < 24) return `${hr}h`;
  const days = Math.floor(hr / 24);
  if (days < 30) return `${days}d`;
  return `${Math.floor(days / 30)}mo`;
}

export function basenameOf(path: string): string {
  const clean = String(path || "").replace(/[\\/]+$/, "");
  if (!clean) return path || "Global";
  const parts = clean.split(/[\\/]/);
  return parts[parts.length - 1] || clean;
}

export function initialsOf(name: string): string {
  const trimmed = String(name || "").trim();
  if (!trimmed) return "?";
  const words = trimmed.split(/\s+/);
  if (words.length >= 2) {
    return (words[0][0] + words[1][0]).toUpperCase();
  }
  return trimmed.slice(0, 2).toUpperCase();
}

export function copyTextSafe(text: string): Promise<void> {
  const nav = (globalThis as any).navigator;
  if (nav?.clipboard?.writeText) {
    return Promise.resolve(nav.clipboard.writeText(text)).catch(() => {});
  }
  return Promise.resolve();
}

export function randomRequestId(): string {
  const c = (globalThis as any).crypto;
  if (c?.randomUUID) return c.randomUUID();
  return `req-${Date.now()}-${Math.random().toString(16).slice(2, 10)}`;
}

export function escapeAttr(val: string): string {
  return String(val).replace(/["\\]/g, "\\$&");
}
