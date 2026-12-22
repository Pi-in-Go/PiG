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

export function createGlyph(symbol: string, className?: string): HTMLSpanElement {
  const span = el("span", className, { "aria-hidden": "true" });
  span.textContent = symbol;
  return span;
}

export function isNarrowViewport(): boolean {
  if (typeof globalThis.matchMedia === "function") {
    try {
      return globalThis.matchMedia("(max-width: 640px)").matches;
    } catch {
      return false;
    }
  }
  return false;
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
