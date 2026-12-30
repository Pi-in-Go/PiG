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

/** Filled shapes on upstream's 960 grid (coding/rail-things-icons.tsx): one, two and three sheets. */
const FILLED_PATHS: Partial<Record<IconName, string>> = {
  layersNone: "M480 -216L144 -480L480 -744L816 -480ZM480 -308L698.9 -480L480 -652L261.1 -480Z",
  layersContent: "M480 -312L144 -576L480 -840L816 -576ZM480 -404L698.9 -576L480 -748L261.1 -576ZM480 -120L144 -384L202 -430L480 -211.6L758 -430L816 -384Z",
  layersAll: "M480 -394L180 -630L480 -866L780 -630ZM480 -486L663.1 -630L480 -774L296.9 -630ZM480 -244L180 -480L238 -526L480 -335.6L722 -526L780 -480ZM480 -94L180 -330L238 -376L480 -185.6L722 -376L780 -330Z",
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
  person: "M16 8a4 4 0 1 1-8 0 4 4 0 1 1 8 0ZM4 21v-1a5 5 0 0 1 5-5h6a5 5 0 0 1 5 5v1",
  robot: "M5 9h14v11H5zM12 9V4M9 4h6M2 13v3M22 13v3M9 13v2M15 13v2",
  document: "M14 3H6v18h12V7zM14 3v4h4M9 12h6M9 16h6",
  cloud: "M7 19a5 5 0 0 1-.6-9.96 6 6 0 0 1 11.5 1.5A4.3 4.3 0 0 1 17.5 19z",
  braces: "M8 4H7a2 2 0 0 0-2 2v4l-2 2 2 2v4a2 2 0 0 0 2 2h1M16 4h1a2 2 0 0 1 2 2v4l2 2-2 2v4a2 2 0 0 1-2 2h-1",
  brain: "M12 5a3 3 0 0 0-6 0 4 4 0 0 0-2 7 4 4 0 0 0 2 6 3 3 0 0 0 6 1zM12 5a3 3 0 0 1 6 0 4 4 0 0 1 2 7 4 4 0 0 1-2 6 3 3 0 0 1-6 1z",
  globe: "M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0ZM3 12h18M12 3a14 14 0 0 1 0 18 14 14 0 0 1 0-18Z",
  wrench: "M14.7 6.3a4 4 0 0 1 5-1.2L17 8l1 2 2 .5 1-2.2a4 4 0 0 1-6 4.6L7.5 20.5a2 2 0 0 1-3-3L12 10a4 4 0 0 1 2.7-3.7Z",
  laptop: "M5 5h14v11H5zM2 19h20",
  key: "M11 12a4 4 0 1 1-8 0 4 4 0 1 1 8 0ZM11 12h10v4M17 12v3",
  plugin: "M9 3v5M15 3v5M6 8h12v4a6 6 0 0 1-12 0zM12 18v3",
  shield: "M12 3l8 3v6q0 6-8 9-8-3-8-9V6z",
  chevron: "m9 6 6 6-6 6",
  home: "M3 11 12 3l9 8M5 10v11h5v-6h4v6h5V10",
  history: "M3 12a9 9 0 1 0 3-6.7L3 8M3 3v5h5M12 7v5l3 2",
  folderOpen: "M3 19V7a2 2 0 0 1 2-2h4l2 2h7a2 2 0 0 1 2 2v2M3 19l3-8h16l-3 8z",
  code: "m7 7-5 5 5 5m10-10 5 5-5 5M14 4l-4 16",
  unarchive: "M4 9h11a5 5 0 0 1 0 10h-3M8 5 4 9l4 4",
  share: "M12 8a4 4 0 1 1-8 0 4 4 0 1 1 8 0ZM2 20v-1a4 4 0 0 1 4-4h4a4 4 0 0 1 4 4v1M19 8v6M16 11h6",
  move: "M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2zM9 13h6m-2-2 2 2-2 2",
  fromAbove: "M5 4v11h13M14 11l4 4-4 4",
  hide: "M3 3l18 18M10 5.2A9.6 9.6 0 0 1 12 5c6 0 10 7 10 7a18 18 0 0 1-3 3.6M6.6 6.6A17 17 0 0 0 2 12s4 7 10 7a9.5 9.5 0 0 0 5-1.5M9.9 9.9a3 3 0 0 0 4.2 4.2",
  show: "M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12ZM15 12a3 3 0 1 1-6 0 3 3 0 1 1 6 0Z",
  thing: "M12 3l8 4.5v9L12 21l-8-4.5v-9zM4 7.5l8 4.5 8-4.5M12 12v9",
  files: "M3 6a2 2 0 0 1 2-2h5l2 3h7a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z",
  diff: "M12 3v12M6 9h12M6 21h12",
  terminal: "m4 6 6 6-6 6m9 0h7",
  mcp: "M9 3v5M15 3v5M6 8h12v4a6 6 0 0 1-12 0zM12 18v3",
  skills: "M14.7 6.3a4 4 0 0 1 5-1.2L17 8l1 2 2 .5 1-2.2a4 4 0 0 1-6 4.6L7.5 20.5a2 2 0 0 1-3-3L12 10a4 4 0 0 1 2.7-3.7Z",
};

export function createIcon(name: IconName, className?: string): HTMLElement {
  const wrap = el("span", {
    className: className ? `pgc-icon ${className}` : "pgc-icon",
    attrs: { "aria-hidden": "true" },
    dataset: { codingIcon: name },
  });
  const filled = FILLED_PATHS[name];
  const pathData = filled ?? ICON_PATHS[name];
  if (pathData && typeof document.createElementNS === "function") {
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", filled ? "0 -960 960 960" : "0 0 24 24");
    svg.setAttribute("width", filled ? "20" : "16");
    svg.setAttribute("height", filled ? "20" : "16");
    svg.setAttribute("fill", filled ? "currentColor" : "none");
    if (!filled) {
      svg.setAttribute("stroke", "currentColor");
      svg.setAttribute("stroke-width", "1.75");
      svg.setAttribute("stroke-linecap", "round");
      svg.setAttribute("stroke-linejoin", "round");
    }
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

/** A saved conversation's time, which the server gives in milliseconds, as the ISO text a session's record has. */
export function toIsoTime(time?: number | string): string | undefined {
  if (typeof time === "string") return time || undefined;
  if (typeof time !== "number" || !Number.isFinite(time) || time <= 0) return undefined;
  return new Date(time).toISOString();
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
