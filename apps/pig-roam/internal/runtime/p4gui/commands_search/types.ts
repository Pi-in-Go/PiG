// Shared pure types, strict-CSP DOM helpers, safe URL guards, and fail-closed auth error helpers
// for @pig-roam/gui-commands-search.

export const PLUGIN_ID = "gui-commands-search";
export const PLUGIN_PKG = "@pig-roam/gui-commands-search";

export interface PaletteAction {
  readonly id: string;
  readonly label: string;
  readonly category?: string;
  readonly keywords?: string;
  readonly shortcut?: string;
  readonly run: () => void | Promise<void>;
}

export interface ShortcutHelpEntry {
  readonly group: string;
  readonly keys: string;
  readonly description: string;
  readonly pluginName?: string;
}

export interface WorkspaceSearchMatch {
  readonly path: string;
  readonly line: number;
  readonly text: string;
}

export interface WorkspaceSearchResponse {
  readonly cwd: string;
  readonly query: string;
  readonly matches: readonly WorkspaceSearchMatch[];
}

export interface DurableConversationSummary {
  readonly id: string;
  readonly parentId?: string;
  readonly forkEntryId?: string;
  readonly cwd?: string;
  readonly title: string;
  readonly entryCount: number;
  readonly createdAt: number;
  readonly updatedAt: number;
  readonly active: boolean;
  readonly archived?: boolean;
  readonly pinned?: boolean;
}

export interface ActiveSessionRow {
  readonly id: string;
  readonly title: string;
  readonly status: "working" | "failed" | "unread" | string;
  readonly touchedAt: number;
  readonly answeredAt?: number;
}

export interface NotificationPrefs {
  readonly desktop?: boolean;
  readonly sound?: boolean;
  readonly onComplete?: boolean;
  readonly onApproval?: boolean;
  readonly onError?: boolean;
  readonly locale?: string;
}

export interface PreferencesDoc {
  readonly version?: number;
  readonly theme?: "system" | "light" | "dark";
  readonly density?: "comfortable" | "compact";
  readonly locale?: "en" | "de" | "system";
  readonly updatedAt?: string;
}

export interface ShellLike {
  getState(): Record<string, any>;
  setState?(patch: Record<string, any>): void;
  subscribe?(fn: (state: any) => void): () => void;
  t?(key: string, ...args: any[]): string;
  pluginAssetUrl?(pkg: string, rel: string): string;
  apiFetch?<T = any>(path: string, opts?: RequestInit): Promise<T>;
  getPaletteActions?(): readonly PaletteAction[];
  getShortcutHelps?(): readonly ShortcutHelpEntry[];
  selectDurableConversation?(conv: DurableConversationSummary | string): Promise<void>;
}

/** Extract HTTP status code from a thrown API error when available. */
export function httpStatusOf(err: unknown): number | undefined {
  if (!err || typeof err !== "object") return undefined;
  const rec = err as Record<string, unknown>;
  if (typeof rec.status === "number") return rec.status;
  if (typeof rec.statusCode === "number") return rec.statusCode;
  if (typeof rec.message === "string") {
    const m = rec.message.match(/\b(401|403)\b/);
    if (m) return Number(m[1]);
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
      : "Authentication required (401): please sign in again.";
  }
  if (err instanceof Error && err.message.trim() !== "") return err.message;
  if (typeof err === "string" && err.trim() !== "") return err;
  return fallback;
}

/**
 * Strictly validates URLs before assigning to hrefs or stylesheet links.
 * Blocks protocol-relative //, /\ backslash tricks, control characters,
 * and javascript:, vbscript:, data:, file: schemes.
 * Allows safe relative / paths (not // or /\) or explicit http(s): URLs.
 */
export function safeUrl(raw: string | undefined | null, allowRelative = false): string | undefined {
  if (typeof raw !== "string") return undefined;
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  if (/[\u0000-\u001f\u007f]/.test(trimmed)) return undefined;
  if (/^\/[\\/]/.test(trimmed)) return undefined;
  if (/^\\/.test(trimmed)) return undefined;
  const lower = trimmed.toLowerCase();
  if (
    lower.startsWith("javascript:") ||
    lower.startsWith("data:") ||
    lower.startsWith("vbscript:") ||
    lower.startsWith("file:")
  ) {
    return undefined;
  }
  if (allowRelative && trimmed.startsWith("/")) {
    return trimmed;
  }
  if (/^[a-z][a-z0-9+.-]*:/i.test(trimmed)) {
    try {
      const parsed = new URL(trimmed);
      if (parsed.protocol !== "https:" && parsed.protocol !== "http:") return undefined;
      return parsed.href;
    } catch {
      return undefined;
    }
  }
  return undefined;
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
  const raw = shell.pluginAssetUrl(PLUGIN_PKG, "styles.css");
  const href = safeUrl(raw, true);
  if (!href) return;
  const link = document.createElement("link");
  link.rel = "stylesheet";
  link.href = href;
  link.setAttribute("data-pig-roam-plugin-css", PLUGIN_PKG);
  document.head.appendChild(link);
}
