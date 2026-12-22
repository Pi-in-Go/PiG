// Shared DOM helpers, URL guards, error helpers, and shell contract for @pig-roam/gui-mcp-ssh-backup.
// Strict #30 CSP: zero inline style attributes, zero HTML string sinks, zero React imports.

export const PLUGIN_ID = "gui-mcp-ssh-backup";
export const PLUGIN_PKG = "@pig-roam/gui-mcp-ssh-backup";

export interface ShellStateLike {
  activeRoute?: string;
  theme?: string;
  cwd?: string;
  activeSessionId?: string | null;
  activeDurableId?: string | null;
  activeRunId?: string | null;
  activeWorkspace?: string | null;
  isOwner?: boolean;
  [key: string]: unknown;
}

export interface ShellLike {
  getState?(): ShellStateLike;
  setState?(patch: Partial<ShellStateLike> | ((prev: ShellStateLike) => Partial<ShellStateLike>)): void;
  subscribe?(fn: (state: ShellStateLike) => void): () => void;
  apiFetch?<T = any>(path: string, opts?: RequestInit): Promise<T>;
  fetchResponse?(path: string, opts?: RequestInit): Promise<Response>;
  pluginAssetUrl?(pkg: string, rel: string): string;
  t?(key: string, ...args: any[]): string;
  [key: string]: unknown;
}

export interface ApiError extends Error {
  status?: number;
}

export function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className = "",
  text?: string,
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

export function btn(
  label: string,
  className: string,
  onClick: (ev: Event) => void,
  opts?: { disabled?: boolean; title?: string; attrs?: Record<string, string> },
): HTMLButtonElement {
  const b = el("button", className, label);
  b.type = "button";
  if (opts?.disabled) b.disabled = true;
  if (opts?.title) b.setAttribute("title", opts.title);
  if (opts?.attrs) {
    for (const [k, v] of Object.entries(opts.attrs)) b.setAttribute(k, v);
  }
  b.addEventListener("click", onClick);
  return b;
}

export function inputEl(
  type: string,
  className: string,
  value: string,
  opts?: { placeholder?: string; disabled?: boolean; attrs?: Record<string, string> },
): HTMLInputElement {
  const input = el("input", className);
  input.type = type;
  input.value = value;
  if (opts?.placeholder !== undefined) input.setAttribute("placeholder", opts.placeholder);
  if (opts?.disabled) input.disabled = true;
  if (opts?.attrs) {
    for (const [k, v] of Object.entries(opts.attrs)) input.setAttribute(k, v);
  }
  return input;
}

export function textareaEl(
  className: string,
  value: string,
  opts?: { rows?: number; placeholder?: string; disabled?: boolean; attrs?: Record<string, string> },
): HTMLTextAreaElement {
  const ta = el("textarea", className);
  ta.value = value;
  if (opts?.rows !== undefined) ta.setAttribute("rows", String(opts.rows));
  if (opts?.placeholder !== undefined) ta.setAttribute("placeholder", opts.placeholder);
  if (opts?.disabled) ta.disabled = true;
  if (opts?.attrs) {
    for (const [k, v] of Object.entries(opts.attrs)) ta.setAttribute(k, v);
  }
  return ta;
}

export function selectEl(
  className: string,
  options: readonly { value: string; label: string }[],
  value: string,
  opts?: { disabled?: boolean; attrs?: Record<string, string> },
): HTMLSelectElement {
  const sel = el("select", className);
  for (const opt of options) {
    const o = el("option", "", opt.label);
    o.value = opt.value;
    if (opt.value === value) o.setAttribute("selected", "selected");
    sel.appendChild(o);
  }
  sel.value = value;
  if (opts?.disabled) sel.disabled = true;
  if (opts?.attrs) {
    for (const [k, v] of Object.entries(opts.attrs)) sel.setAttribute(k, v);
  }
  return sel;
}

export function replaceAll(target: HTMLElement, ...children: Array<Node | null | undefined>): void {
  const list = children.filter((c): c is Node => Boolean(c));
  if (typeof target.replaceChildren === "function") {
    target.replaceChildren(...list);
    return;
  }
  while (target.childNodes.length > 0) target.removeChild(target.childNodes[0]!);
  for (const child of list) target.appendChild(child);
}

/**
 * Wraps a paint that builds controls again: the one that had the focus, found by the first of `attrs` it carries, gets
 * it back with its caret. One that is disabled meanwhile gets it once it is enabled, unless the person moved on.
 */
export function keepFocus(root: HTMLElement, attrs: readonly string[], paint: () => void): () => void {
  let lost: { selector: string; start: number | null; end: number | null } | null = null;
  const isIn = (node: Node | null): boolean => {
    for (let at = node; at; at = at.parentNode) if (at === root) return true;
    return false;
  };
  return () => {
    const active = document.activeElement as HTMLInputElement | null;
    if (active && isIn(active)) {
      const attr = attrs.find((name) => active.hasAttribute(name));
      const value = attr && active.getAttribute(attr);
      lost = attr
        ? { selector: value ? `[${attr}="${value}"]` : `[${attr}]`, start: active.selectionStart ?? null, end: active.selectionEnd ?? null }
        : null;
    } else if (active && active !== document.body && active.isConnected) {
      lost = null;
    }
    paint();
    if (!lost || (active && isIn(active))) return;
    const next = root.querySelector<HTMLInputElement>(lost.selector);
    if (!next) lost = null;
    if (!next || next.disabled) return;
    const { start, end } = lost;
    lost = null;
    next.focus({ preventScroll: true });
    if (start !== null) next.setSelectionRange?.(start, end);
  };
}

/** Rejects javascript:, data:, vbscript:, and protocol-relative // URLs. Allows http(s) URLs. */
export function safeHttpUrl(raw: string): string | null {
  const trimmed = String(raw || "").trim();
  if (!trimmed || trimmed.startsWith("//") || /[\u0000-\u001f\u007f]/.test(trimmed)) return null;
  if (/^(javascript|vbscript|data):/i.test(trimmed)) return null;
  if (!/^https?:\/\/\S+$/i.test(trimmed)) return null;
  try {
    const u = new URL(trimmed);
    if (u.protocol !== "http:" && u.protocol !== "https:") return null;
    if (!u.hostname) return null;
    return u.toString();
  } catch {
    return null;
  }
}

/** Guards same-origin relative paths or http(s) URLs; always rejects protocol-relative // and unsafe schemes. */
export function safeHref(raw: string): string | null {
  const trimmed = String(raw || "").trim();
  if (!trimmed || /^\/[\\/]/.test(trimmed) || /[\u0000-\u001f\u007f]/.test(trimmed)) return null;
  if (trimmed.startsWith("/")) return trimmed;
  return safeHttpUrl(trimmed);
}

/** Returns true if a URL is acceptable for MCP HTTP/SSE endpoints. */
export function isValidMcpEndpointUrl(raw: string): boolean {
  return safeHttpUrl(raw) !== null;
}

/** Duplicate-guarded external stylesheet injection for strict #30 CSP. */
export function ensureStylesheet(shell: ShellLike): void {
  if (typeof document === "undefined" || !document.head || !shell.pluginAssetUrl) return;
  const existing = document.querySelector(`link[data-pig-roam-plugin-css="${PLUGIN_PKG}"]`);
  if (existing) return;
  const href = safeHref(shell.pluginAssetUrl(PLUGIN_PKG, "styles.css"));
  if (!href) return;
  const link = document.createElement("link");
  link.rel = "stylesheet";
  link.href = href;
  link.setAttribute("data-pig-roam-plugin-css", PLUGIN_PKG);
  document.head.appendChild(link);
}

export function apiErrorStatus(err: unknown): number | undefined {
  if (!err || typeof err !== "object") return undefined;
  const rec = err as { status?: unknown; message?: unknown };
  if (typeof rec.status === "number" && Number.isFinite(rec.status)) return rec.status;
  const msg = typeof rec.message === "string" ? rec.message : "";
  const m = msg.match(/\b(401|403|404|409|413|429|500|502|503)\b/);
  return m ? Number(m[1]) : undefined;
}

export function isAuthDeniedError(err: unknown): boolean {
  const st = apiErrorStatus(err);
  return st === 401 || st === 403;
}

export function errorMessageOf(err: unknown, fallback = "Request failed."): string {
  if (err instanceof Error && err.message.trim()) return err.message.trim();
  if (typeof err === "string" && err.trim()) return err.trim();
  return fallback;
}

export function formatTimestamp(value: string | number | undefined): string {
  if (value === undefined || value === null || value === "") return "";
  const d = typeof value === "number" ? new Date(value) : new Date(String(value));
  if (Number.isNaN(d.getTime())) return String(value);
  return d.toISOString().replace("T", " ").slice(0, 19) + "Z";
}

export function copyTextSafe(text: string): boolean {
  const nav = typeof navigator !== "undefined" ? (navigator as { clipboard?: { writeText?: (s: string) => Promise<void> } }) : undefined;
  if (nav?.clipboard?.writeText) {
    void nav.clipboard.writeText(text).catch(() => {});
    return true;
  }
  return false;
}

export function makeCollapsible(
  label: string,
  content: Node,
  attrs?: Record<string, string>,
): HTMLElement {
  const details = el("details", "pmsb-details");
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) details.setAttribute(k, v);
  }
  const summary = el("summary", "pmsb-summary", label);
  details.append(summary, content);
  return details;
}
