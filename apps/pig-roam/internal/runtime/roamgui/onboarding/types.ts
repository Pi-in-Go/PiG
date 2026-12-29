// Shared pure types, strict-CSP DOM helpers, safe URL guards, and fail-closed auth error helpers
// for @pig-roam/gui-onboarding.

export const PLUGIN_ID = "gui-onboarding";
export const PLUGIN_PKG = "@pig-roam/gui-onboarding";
export const INSPECTOR_TAB_LABEL = "Tour & Setup";

export interface ProviderSlotSummary {
  readonly role: string;
  readonly provider: string;
  readonly model: string;
  readonly thinking: string;
}

export interface ProvidersConfigResponse {
  readonly defaultModel?: string;
  readonly defaultHarness?: string;
  readonly defaultThinking?: string;
  readonly slots?: readonly ProviderSlotSummary[];
  readonly availableModelsCount?: number;
}

export interface DetectedProviderEnv {
  readonly provider: string;
  readonly envVar: string;
  readonly configured: boolean;
}

export interface DetectedProvidersResponse {
  readonly providers?: readonly DetectedProviderEnv[];
}

export interface ModelEntry {
  readonly id?: string;
  readonly provider?: string;
  readonly model?: string;
  readonly thinking?: boolean;
}

export interface ModelsResponse {
  readonly models?: readonly ModelEntry[];
  readonly count?: number;
  readonly defaultModel?: string;
}

export interface RecentWorkspaceEntry {
  readonly path: string;
  readonly name?: string;
  readonly lastOpened?: string | number;
}

export interface WorkspaceRecentResponse {
  readonly cwd?: string;
  readonly recent?: readonly RecentWorkspaceEntry[];
}

export interface ThingSummary {
  readonly id?: string;
  readonly name?: string;
  readonly kind?: string;
}

export interface ThingsResponse {
  readonly things?: readonly ThingSummary[];
}

export interface HealthResponse {
  readonly ok?: boolean;
  readonly service?: string;
  readonly version?: string;
  readonly build?: string;
  readonly cwd?: string;
  readonly harnessCount?: number;
  readonly activeRuns?: number;
  readonly instance?: string;
  readonly chordActive?: boolean;
  readonly durableActive?: boolean;
  readonly applyCount?: number;
}

export interface EndpointResult<T> {
  readonly ok: boolean;
  readonly data?: T;
  readonly error?: unknown;
  readonly status?: number;
  readonly authRefused: boolean;
}

export interface OnboardingSnapshot {
  readonly providers: EndpointResult<ProvidersConfigResponse>;
  readonly detected: EndpointResult<DetectedProvidersResponse>;
  readonly models: EndpointResult<ModelsResponse>;
  readonly workspace: EndpointResult<WorkspaceRecentResponse>;
  readonly things: EndpointResult<ThingsResponse>;
  readonly health: EndpointResult<HealthResponse>;
  readonly authRefused: boolean;
  readonly authStatus?: number;
  readonly authMessage?: string;
}

export interface ShellLike {
  getState(): Record<string, unknown>;
  setState?(patch: Record<string, unknown>): void;
  subscribe?(fn: (state: Record<string, unknown>) => void): () => void;
  t?(key: string, ...args: unknown[]): string;
  pluginAssetUrl?(pkg: string, rel: string): string;
  apiFetch?<T = unknown>(path: string, opts?: RequestInit): Promise<T>;
}

/** Extract HTTP status code from a thrown fetch/API error when present. */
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
  if (typeof err === "string") {
    return /unauthorized|forbidden|authentication required|owner only|access denied/i.test(err);
  }
  return false;
}

export function errorTextOf(err: unknown, fallback: string): string {
  if (isAuthRefusal(err)) {
    const status = httpStatusOf(err);
    return status === 403
      ? "Access denied (403): owner permission is required to view PiG Roam readiness."
      : "Authentication required (401): please sign in again to view PiG Roam readiness.";
  }
  if (err instanceof Error && err.message.trim() !== "") return err.message.trim();
  if (typeof err === "string" && err.trim() !== "") return err.trim();
  return fallback;
}

const CONTROL_CHAR_RE = /[\u0000-\u001f\u007f]/;
const PROTOCOL_RELATIVE_RE = /^\/[\\/]/;
const FORBIDDEN_SCHEME_RE = /^(?:javascript|vbscript|data|file):/i;
const ANY_SCHEME_RE = /^[a-z][a-z0-9+.-]*:/i;

/**
 * Guards external URLs before assigning to anchor hrefs.
 * Rejects control chars, protocol-relative // or /\, javascript:, vbscript:, data:, and file:.
 * Allows only explicit http: and https: URLs.
 */
export function safeExternalUrl(raw: string | undefined | null): string | undefined {
  if (typeof raw !== "string") return undefined;
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  if (CONTROL_CHAR_RE.test(trimmed)) return undefined;
  if (PROTOCOL_RELATIVE_RE.test(trimmed) || trimmed.startsWith("\\")) return undefined;
  if (FORBIDDEN_SCHEME_RE.test(trimmed)) return undefined;
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol !== "https:" && parsed.protocol !== "http:") return undefined;
    return parsed.href;
  } catch {
    return undefined;
  }
}

/**
 * Validates stylesheet/asset URLs (relative same-origin paths or explicit http:/https: URLs).
 * Rejects control chars, /^\/[\\/]/, leading backslash, javascript:, vbscript:, data:, file:,
 * and any other non-http(s) scheme.
 */
export function safeStylesheetUrl(raw: string | undefined | null): string | undefined {
  if (typeof raw !== "string") return undefined;
  if (CONTROL_CHAR_RE.test(raw)) return undefined;
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  if (PROTOCOL_RELATIVE_RE.test(trimmed) || trimmed.startsWith("\\")) return undefined;
  if (FORBIDDEN_SCHEME_RE.test(trimmed)) return undefined;
  if (ANY_SCHEME_RE.test(trimmed)) {
    if (!/^https?:\/\//i.test(trimmed)) return undefined;
    try {
      const parsed = new URL(trimmed);
      if (parsed.protocol !== "http:" && parsed.protocol !== "https:") return undefined;
    } catch {
      return undefined;
    }
  }
  return trimmed;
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
  const rawHref = shell.pluginAssetUrl(PLUGIN_PKG, "styles.css");
  const safeHref = safeStylesheetUrl(rawHref);
  if (!safeHref) return;
  const link = document.createElement("link");
  link.rel = "stylesheet";
  link.href = safeHref;
  link.setAttribute("data-pig-roam-plugin-css", PLUGIN_PKG);
  document.head.appendChild(link);
}
