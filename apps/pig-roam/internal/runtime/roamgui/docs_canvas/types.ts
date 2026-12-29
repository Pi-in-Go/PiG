// Shared pure types, strict-CSP DOM helpers, URL/path guards, and fail-closed auth helpers
// for @pig-roam/gui-docs-canvas.

export const PLUGIN_ID = "gui-docs-canvas";
export const PLUGIN_PKG = "@pig-roam/gui-docs-canvas";
export const DOCS_VIEW_ID = "gui-docs-viewer";
export const CANVAS_VIEW_ID = "gui-canvas-widgets";

export interface FileIndexEntry {
  readonly path: string;
  readonly kind: string;
  readonly score?: number;
}

export interface FilesIndexResponse {
  readonly cwd: string;
  readonly dir: string;
  readonly query?: string;
  readonly files: readonly FileIndexEntry[];
  readonly partial: boolean;
}

export interface FilePreviewResponse {
  readonly path: string;
  readonly content: string;
  readonly size: number;
  readonly truncated: boolean;
  readonly binary: boolean;
}

export interface SkillInfo {
  readonly id: string;
  readonly name: string;
  readonly description?: string;
  readonly scope: string;
  readonly path: string;
}

export interface SkillsResponse {
  readonly skills: readonly SkillInfo[];
  readonly count: number;
}

export interface RecentWorkspace {
  readonly path: string;
  readonly name?: string;
  readonly lastOpened?: string;
}

export interface WorkspaceRecentResponse {
  readonly cwd: string;
  readonly recent: readonly RecentWorkspace[];
}

export interface ShellLike {
  getState(): Record<string, any>;
  setState?(patch: Record<string, any>): void;
  subscribe?(fn: (state: any) => void): () => void;
  t?(key: string, ...args: any[]): string;
  pluginAssetUrl?(pkg: string, rel: string): string;
  apiFetch?<T = any>(path: string, opts?: RequestInit): Promise<T>;
}

const CONTROL_CHAR_RE = /[\u0000-\u001f\u007f]/;
const PROTOCOL_REL_OR_BACKSLASH_RE = /^\/[\\/]|^\\/;
const SCHEME_PREFIX_RE = /^[a-z][a-z0-9+.-]*:/i;
const WINDOWS_DRIVE_RE = /^[a-z]:/i;

/** Returns HTTP status code attached to an Error or response-like object. */
export function httpStatusOf(err: unknown): number | undefined {
  if (!err || typeof err !== "object") return undefined;
  const rec = err as Record<string, unknown>;
  if (typeof rec.status === "number") return rec.status;
  if (typeof rec.statusCode === "number") return rec.statusCode;
  if (typeof rec.message === "string") {
    const match = rec.message.match(/\b(401|403)\b/);
    if (match) return Number(match[1]);
  }
  return undefined;
}

/** True when an error represents an authentication (401) or authorization (403) refusal. */
export function isAuthRefusal(err: unknown): boolean {
  const status = httpStatusOf(err);
  if (status === 401 || status === 403) return true;
  if (err instanceof Error) {
    return /unauthorized|forbidden|authentication required|owner only|access denied/i.test(err.message);
  }
  return false;
}

export function errorTextOf(err: unknown, fallback: string): string {
  if (isAuthRefusal(err)) {
    const status = httpStatusOf(err);
    return status === 403
      ? "Access denied (403): owner permission is required."
      : "Authentication required (401): please sign in to PiG Roam again.";
  }
  if (err instanceof Error && err.message.trim() !== "") return err.message;
  if (typeof err === "string" && err.trim() !== "") return err;
  return fallback;
}

/**
 * Strips whitespace/control chars check and validates an external http(s) URL.
 * Blocks control chars, protocol-relative // or /\ URLs, leading backslashes,
 * and dangerous schemes (javascript, vbscript, data, file, blob).
 */
export function safeExternalUrl(raw: string | undefined | null): string | undefined {
  if (typeof raw !== "string") return undefined;
  if (CONTROL_CHAR_RE.test(raw)) return undefined;
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  if (PROTOCOL_REL_OR_BACKSLASH_RE.test(trimmed)) return undefined;
  const lower = trimmed.toLowerCase();
  if (
    lower.startsWith("javascript:") ||
    lower.startsWith("vbscript:") ||
    lower.startsWith("data:") ||
    lower.startsWith("file:") ||
    lower.startsWith("blob:")
  ) {
    return undefined;
  }
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol !== "https:" && parsed.protocol !== "http:") return undefined;
    return parsed.href;
  } catch {
    return undefined;
  }
}

/**
 * Strictly validates a URL for Markdown links and sandboxed widget frames.
 * Allows:
 * - Same-origin absolute paths starting with a single "/" (blocks "//" and "/\").
 * - Explicit http:// or https:// URLs.
 * Rejects control chars, backslashes in leading/scheme positions, and all other schemes.
 */
export function safeFrameUrl(raw: string | undefined | null): string | undefined {
  if (typeof raw !== "string") return undefined;
  if (CONTROL_CHAR_RE.test(raw)) return undefined;
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  if (PROTOCOL_REL_OR_BACKSLASH_RE.test(trimmed)) return undefined;
  const lower = trimmed.toLowerCase();
  if (
    lower.startsWith("javascript:") ||
    lower.startsWith("vbscript:") ||
    lower.startsWith("data:") ||
    lower.startsWith("file:") ||
    lower.startsWith("blob:")
  ) {
    return undefined;
  }
  if (trimmed.startsWith("/")) {
    // Disallow backslashes anywhere in the path segment before ?/# so browsers cannot normalize to scheme-relative.
    const pathOnly = trimmed.split(/[?#]/, 1)[0] ?? "";
    if (pathOnly.includes("\\")) return undefined;
    return trimmed;
  }
  if (SCHEME_PREFIX_RE.test(trimmed)) {
    return safeExternalUrl(trimmed);
  }
  return undefined;
}

/**
 * Validates Markdown link targets: allows #fragment, safe relative doc paths,
 * same-origin /paths (not // or /\), and explicit http(s) URLs.
 */
export function safeDocLinkUrl(raw: string | undefined | null): {
  readonly kind: "external" | "fragment" | "doc";
  readonly href: string;
} | undefined {
  if (typeof raw !== "string") return undefined;
  if (CONTROL_CHAR_RE.test(raw)) return undefined;
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  if (PROTOCOL_REL_OR_BACKSLASH_RE.test(trimmed)) return undefined;
  const lower = trimmed.toLowerCase();
  if (
    lower.startsWith("javascript:") ||
    lower.startsWith("vbscript:") ||
    lower.startsWith("data:") ||
    lower.startsWith("file:") ||
    lower.startsWith("blob:")
  ) {
    return undefined;
  }
  if (trimmed.startsWith("#")) {
    return { kind: "fragment", href: trimmed };
  }
  if (trimmed.startsWith("/")) {
    const ext = safeFrameUrl(trimmed);
    return ext ? { kind: "external", href: ext } : undefined;
  }
  if (SCHEME_PREFIX_RE.test(trimmed)) {
    const ext = safeExternalUrl(trimmed);
    return ext ? { kind: "external", href: ext } : undefined;
  }
  const rel = normalizeRelativePath(trimmed.split(/[?#]/, 1)[0] ?? "");
  if (!rel) return undefined;
  return { kind: "doc", href: rel };
}

/**
 * Normalizes and validates a workspace-relative path.
 * Blocks absolute paths, backslashes, Windows drive letters, control chars,
 * ".." traversal segments, and ".git" internal paths.
 */
export function normalizeRelativePath(raw: string | undefined | null): string | undefined {
  if (typeof raw !== "string") return undefined;
  if (CONTROL_CHAR_RE.test(raw)) return undefined;
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  if (trimmed.startsWith("/") || trimmed.startsWith("\\")) return undefined;
  if (WINDOWS_DRIVE_RE.test(trimmed)) return undefined;
  if (trimmed.includes("\\")) return undefined;

  const rawParts = trimmed.split("/");
  const clean: string[] = [];
  for (const part of rawParts) {
    if (!part || part === ".") continue;
    if (part === "..") return undefined;
    if (part.toLowerCase() === ".git") return undefined;
    clean.push(part);
  }
  if (clean.length === 0) return undefined;
  return clean.join("/");
}

/**
 * Resolves a skill document path to a safe workspace-relative path when possible.
 * Live GET /api/skills returns absolute OS paths; project skills under workspaceCwd
 * are stripped to workspace-relative paths so /api/workspace/file can open them.
 */
export function resolveSkillRelPath(
  rawPath: string | undefined | null,
  workspaceCwd?: string | null,
): string | undefined {
  const direct = normalizeRelativePath(rawPath);
  if (direct) return direct;
  if (typeof rawPath !== "string" || typeof workspaceCwd !== "string") return undefined;
  if (CONTROL_CHAR_RE.test(rawPath) || CONTROL_CHAR_RE.test(workspaceCwd)) return undefined;
  const cleanFile = rawPath.trim().replace(/\\/g, "/");
  const cleanRoot = workspaceCwd.trim().replace(/\\/g, "/").replace(/\/+$/, "");
  if (!cleanFile || !cleanRoot) return undefined;
  if (!cleanFile.startsWith(`${cleanRoot}/`)) return undefined;
  return normalizeRelativePath(cleanFile.slice(cleanRoot.length + 1));
}

/** True when a workspace-relative path looks like a Markdown document. */
export function isMarkdownPath(relPath: string): boolean {
  const lower = relPath.toLowerCase();
  return lower.endsWith(".md") || lower.endsWith(".markdown") || lower.endsWith(".mdx");
}

/** Formats byte counts cleanly for display. */
export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return "0 B";
  if (bytes < 1024) return `${Math.round(bytes)} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KiB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MiB`;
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
  type: "button" | "submit" = "button",
): HTMLButtonElement {
  const button = el("button", className, label);
  button.type = type;
  button.addEventListener("click", onClick);
  return button;
}

export function replaceAll(parent: HTMLElement, ...children: Array<Node | null | undefined | false>): void {
  const nodes: Node[] = [];
  for (const ch of children) {
    if (ch) nodes.push(ch);
  }
  if (typeof parent.replaceChildren === "function") {
    parent.replaceChildren(...nodes);
    return;
  }
  while (parent.childNodes.length > 0) {
    parent.removeChild(parent.childNodes[0]!);
  }
  for (const n of nodes) parent.appendChild(n);
}

/** Deduplicated external stylesheet injection (strict CSP). */
export function ensureStylesheet(shell: ShellLike): void {
  if (typeof document === "undefined" || !document.head || !shell.pluginAssetUrl) return;
  const existing = document.querySelector(`link[data-pig-roam-plugin-css="${PLUGIN_PKG}"]`);
  if (existing) return;
  const href = shell.pluginAssetUrl(PLUGIN_PKG, "styles.css");
  if (!href) return;
  const safeHref = safeFrameUrl(href);
  if (!safeHref) return;
  const link = document.createElement("link");
  link.rel = "stylesheet";
  link.href = safeHref;
  link.setAttribute("data-pig-roam-plugin-css", PLUGIN_PKG);
  document.head.appendChild(link);
}

/**
 * Runs a paint that rebuilds the controls in `root` and focuses the same control again: the one with the same first
 * data attribute and value. A control that is disabled meanwhile gets the focus back at the first paint that enables it.
 */
export function createFocusKeeper(root: HTMLElement): (paint: () => void) => void {
  let wanted: { name: string; value: string; caret?: readonly [number, number] } | undefined;
  const inRoot = (node: Element | null): boolean => {
    for (let cur: Node | null = node; cur; cur = cur.parentNode) if (cur === root) return true;
    return false;
  };
  return (paint) => {
    const active = document.activeElement as HTMLInputElement | null;
    if (active && inRoot(active)) {
      const [name] = active.getAttributeNames().filter((each) => each.startsWith("data-"));
      const { selectionStart: start, selectionEnd: end } = active;
      wanted = name === undefined ? undefined : {
        name,
        value: active.getAttribute(name) ?? "",
        caret: typeof start === "number" ? [start, end ?? start] : undefined,
      };
    } else if (active && active !== document.body) {
      wanted = undefined;
    }
    paint();
    if (!wanted || inRoot(document.activeElement)) return;
    const { name, value, caret } = wanted;
    const next = Array.from(root.querySelectorAll<HTMLInputElement>(`[${name}]`)).find((each) => each.getAttribute(name) === value);
    if (!next || next.disabled) return;
    next.focus();
    if (caret && typeof next.setSelectionRange === "function") next.setSelectionRange(caret[0], caret[1]);
    wanted = undefined;
  };
}
