// CSP-strict DOM helpers (zero raw HTML string sinks, zero inline attributes).

export function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className?: string,
  attrs?: Readonly<Record<string, string | number | boolean | undefined>>,
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (v === undefined || v === false) continue;
      node.setAttribute(k, v === true ? "" : String(v));
    }
  }
  return node;
}

export function setBoolAttr(node: HTMLElement, name: string, present: boolean): void {
  if (present) node.setAttribute(name, "");
  else node.removeAttribute(name);
}

/** Whether `node` is `root` or inside it. */
export function isWithin(root: Node | null | undefined, node: Node | null | undefined): boolean {
  for (let at = node; at; at = at.parentNode) if (at === root) return true;
  return false;
}

export function clearEl(node: HTMLElement): void {
  if (typeof node.replaceChildren === "function") {
    node.replaceChildren();
    return;
  }
  while (node.firstChild) node.removeChild(node.firstChild);
}

const ICONS = {
  add: "M12 5v14M5 12h14",
  close: "m6 6 12 12M18 6 6 18",
  terminal: "M4 5h16a1 1 0 0 1 1 1v12a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1ZM3 7.5h18M7 11l2.5 2.5L7 16m5 0h5",
};

export type Icon = keyof typeof ICONS;

export function createIcon(name: Icon): SVGSVGElement {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("aria-hidden", "true");
  const path = document.createElementNS(ns, "path");
  path.setAttribute("d", ICONS[name]);
  svg.append(path);
  return svg;
}

export function createGlyph(symbol: string, className?: string): HTMLSpanElement {
  const span = el("span", className, { "aria-hidden": "true" });
  span.textContent = symbol;
  return span;
}

/** Below 48rem of the window, as upstream's narrow viewport. */
const NARROW = "(width < 48rem)";

export function isNarrowViewport(): boolean {
  return globalThis.matchMedia?.(NARROW).matches ?? false;
}

/** Calls `changed` when the window crosses 48rem, until the function it returns is called. */
export function followNarrowViewport(changed: () => void): () => void {
  const list = globalThis.matchMedia?.(NARROW);
  list?.addEventListener?.("change", changed);
  return () => list?.removeEventListener?.("change", changed);
}

export function isTouchScreen(): boolean {
  if (typeof globalThis.matchMedia === "function") {
    try {
      return globalThis.matchMedia("(pointer: coarse)").matches;
    } catch {
      return false;
    }
  }
  return false;
}

export function readStorage(key: string): string | null {
  try {
    if (typeof globalThis.localStorage !== "undefined") {
      return globalThis.localStorage.getItem(key);
    }
  } catch {
    return null;
  }
  return null;
}

export function writeStorage(key: string, value: string): void {
  try {
    if (typeof globalThis.localStorage !== "undefined") {
      globalThis.localStorage.setItem(key, value);
    }
  } catch {
    // Storage may be unavailable in sandboxed or headless contexts.
  }
}

export function ensureStylesheet(href: string, id = "pgt-terminals-ui-styles"): void {
  if (!href || typeof document === "undefined" || !document.head) return;
  const existingById = document.head.querySelector(`#${id}`);
  if (existingById) return;
  const links = document.head.querySelectorAll("link");
  for (const link of Array.from(links)) {
    if (link.getAttribute("href") === href) return;
  }
  const link = document.createElement("link");
  link.id = id;
  link.setAttribute("rel", "stylesheet");
  link.setAttribute("href", href);
  document.head.appendChild(link);
}
