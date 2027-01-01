// Shared pure types, strict-CSP DOM helpers, safe URL guards, and fail-closed auth error helpers
// for @pig-roam/gui-auth-providers.

export const PLUGIN_ID = "gui-auth-providers";
export const PLUGIN_PKG = "@pig-roam/gui-auth-providers";

export const THINKING_LEVELS = ["off", "minimal", "low", "medium", "high", "xhigh"] as const;
export type ThinkingLevel = (typeof THINKING_LEVELS)[number];

export interface ModelChoice {
  readonly provider: string;
  readonly model: string;
  readonly thinking: ThinkingLevel;
}

export interface ModelInfo {
  readonly model: string;
  readonly name: string;
  readonly reasoning: boolean;
  readonly contextWindow?: number;
  readonly maxOut?: string;
  readonly images?: boolean;
}

export interface ProviderRows {
  readonly provider: string;
  readonly name: string;
  readonly providerName: string;
  readonly models: readonly ModelInfo[];
}

export interface ServerModelOption {
  readonly id: string;
  readonly provider: string;
  readonly model: string;
  readonly context?: string;
  readonly contextWindow?: number;
  readonly maxOut?: string;
  readonly thinking?: boolean;
  readonly images?: boolean;
}

export interface ProviderSlot {
  readonly role: string;
  readonly provider: string;
  readonly model: string;
  readonly thinking: string;
}

export interface ProvidersConfigResponse {
  readonly defaultModel: string;
  readonly defaultHarness: string;
  readonly defaultThinking: string;
  readonly slots: readonly ProviderSlot[];
  readonly availableModelsCount: number;
}

export interface DetectedProviderEnv {
  readonly provider: string;
  readonly envVar: string;
  readonly configured: boolean;
}

export interface OAuthFlowMethod {
  readonly method: "oauth" | "apiKey" | string;
  readonly label: string;
}

export interface OAuthProviderFlow {
  readonly id: string;
  readonly name: string;
  readonly methods: readonly OAuthFlowMethod[];
  readonly signedIn: boolean;
  readonly source: "vault" | "env" | "none" | string;
}

export interface OAuthFlowsResponse {
  readonly providers: readonly OAuthProviderFlow[];
}

/** What `GET /api/providers/setup` says of one provider: how it is set up, never its key. */
export interface ProviderSetup {
  readonly id: string;
  readonly name: string;
  /** "Compatible endpoint", or the built-in provider's own name. */
  readonly kind: string;
  readonly compatible: boolean;
  /** Set in the agent's models.json, which alone changes it. */
  readonly kept: boolean;
  readonly status: "signedIn" | "signInAgain";
  readonly method: "apiKey" | "oauth";
  readonly signIn: boolean;
  readonly disconnect: boolean;
  readonly key: ProviderKeySource;
  readonly baseUrl: string;
  readonly api: string;
  readonly authHeader: boolean;
  readonly headers: readonly ProviderHeader[];
  readonly models: ReadonlyArray<{
    readonly id: string;
    readonly name: string;
    readonly api?: string;
    readonly contextWindow?: number;
    readonly maxTokens?: number;
    readonly reasoning: boolean;
    readonly input: readonly string[];
  }>;
  readonly overrides: Readonly<Record<string, Readonly<Record<string, unknown>>>> | null;
  readonly offered: ReadonlyArray<{
    readonly id: string;
    readonly name: string;
    readonly contextWindow?: number;
    readonly maxOut?: string;
    readonly thinking: boolean;
    readonly images: boolean;
  }>;
  readonly entry?: Readonly<Record<string, unknown>>;
  readonly revision: string;
}

export interface ProviderKeySource {
  readonly kind: "stored" | "none" | "config-value";
  readonly where?: string;
  readonly command?: boolean;
  readonly variables?: readonly string[];
}

export interface ProviderHeader {
  readonly name: string;
  readonly kind: "plain" | "config-value" | "set";
  readonly value?: string;
  readonly command?: boolean;
  readonly variables?: readonly string[];
}

export interface ProviderSetups {
  readonly providers: readonly ProviderSetup[];
  readonly apis: readonly string[];
}

export type ProviderChange =
  | "make" | "sign-in" | "rename" | "key" | "header" | "connection" | "model" | "override" | "replace" | "disconnect";

export interface SecretMeta {
  readonly key: string;
  readonly maskedValue: string;
}

export interface MySignInItem {
  readonly id: string;
  readonly provider: string;
  readonly via?: string;
  readonly label: string;
  readonly kind: string;
  readonly created: number;
  readonly lastUsed: number;
}

export interface MySignInsPage {
  readonly me?: { readonly kind?: string; readonly owner?: boolean; readonly person?: string; readonly name?: string } | null;
  readonly ownSignIn?: string;
  readonly rows: readonly MySignInItem[];
  readonly moreAfter: boolean;
  readonly next?: string;
}

export type LoginFoundSource =
  | { readonly kind: "env"; readonly variable: string }
  | { readonly kind: "auth_json"; readonly path?: string };

export interface LoginSourceSummary {
  readonly row: string;
  readonly providerType: string;
  readonly configured: boolean;
  readonly redacted: string;
  readonly sources: readonly LoginFoundSource[];
}

export interface LoginImportSourcesResponse {
  readonly sources: readonly LoginSourceSummary[];
  readonly count: number;
  readonly agentDirConfigured: boolean;
  readonly homeSandboxed: boolean;
}

export interface ShellEnvStatusResponse {
  readonly plugin: string;
  readonly platform: string;
  readonly shell: string;
  readonly readKind: string;
  readonly homeSandboxed: boolean;
  readonly variables: Readonly<Record<string, boolean>>;
  readonly watchedFiles?: readonly string[];
  readonly readTimeoutMs: number;
  readonly settleDurationMs: number;
}

export interface ProviderOffersResponse {
  readonly plugin: string;
  readonly interfaceName: string;
  readonly builtInCount: number;
  readonly builtInKinds: readonly string[];
  readonly tickRungs?: readonly string[];
  readonly filteredRowCount: number;
  readonly filteredModelCount: number;
  readonly matchingLevelCount: number;
  readonly secretsIncluded: boolean;
}

export interface AuthTextsResponse {
  readonly plugin: string;
  readonly provider: string;
  readonly publicText: string;
  readonly questionCount: number;
  readonly failureCount: number;
  readonly matched?: boolean;
  readonly message?: string;
}

export interface SignInSummaryResponse {
  readonly plugin: string;
  readonly pageSignInStorage?: string;
  readonly mySignInsContract?: string;
  readonly peopleContract?: string;
  readonly messagesNamespace?: string;
  readonly countedPeople: number;
  readonly tokensExposed: boolean;
}

export interface NotificationPrefs {
  readonly desktop: boolean;
  readonly sound: boolean;
  readonly onComplete: boolean;
  readonly onApproval: boolean;
  readonly onError: boolean;
}

export interface PreferencesDoc {
  readonly version: number;
  readonly theme: "system" | "light" | "dark";
  readonly density: "comfortable" | "compact";
  readonly locale: string;
  readonly notifications: NotificationPrefs;
  readonly updatedAt?: string;
}

export interface PreferenceViewMeta {
  readonly name: string;
  readonly version: number;
  readonly viewId: string;
  readonly default: unknown;
  readonly options?: readonly string[];
}

export interface PreferencesViewsResponse {
  readonly plugin: string;
  readonly version: number;
  readonly keyPattern: string;
  readonly defaults: PreferencesDoc;
  readonly views: readonly PreferenceViewMeta[];
}

export interface ShellLike {
  getState(): Record<string, any>;
  setState?(patch: Record<string, any>): void;
  subscribe?(fn: (state: any) => void): () => void;
  t?(key: string, ...args: any[]): string;
  pluginAssetUrl?(pkg: string, rel: string): string;
  apiFetch?<T = any>(path: string, opts?: RequestInit): Promise<T>;
  /** Saves preferences, and has the page follow them. */
  updatePreferences?(patch: Record<string, any>): Promise<any>;
}

/** Error with optional HTTP status for fail-closed 401/403 handling. */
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

/** The element that has the keyboard focus, when it is inside `root`. */
export function focusWithin(root: HTMLElement): HTMLElement | null {
  const active = document.activeElement as HTMLElement | null;
  for (let node: Node | null = active; node; node = node.parentNode) if (node === root) return active;
  return null;
}

/** Whether no control has the focus: a repaint removed the one that had it. */
export function focusIsFree(): boolean {
  const active = document.activeElement;
  return !active || active === document.body || !focusWithin(document.body);
}

/** Gives the focus back to the control that took the place of `was`, found by the first of `attrs` it has. */
export function refocus(root: HTMLElement, was: HTMLElement | null, attrs: readonly string[]): boolean {
  if (!was) return false;
  if (focusWithin(root)) return true;
  for (const attr of attrs) {
    const value = was.getAttribute(attr);
    if (value === null) continue;
    const node = value ? root.querySelector(`[${attr}="${value}"]`) : root.querySelector(`[${attr}]`);
    if (!node) continue;
    (node as HTMLElement).focus();
    return true;
  }
  return false;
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
 * Guards external URLs before assigning to anchor hrefs.
 * Rejects javascript:, data:, vbscript:, file:, and protocol-relative // URLs.
 * Allows only explicit http: and https: URLs.
 */
export function safeExternalUrl(raw: string | undefined | null): string | undefined {
  if (typeof raw !== "string") return undefined;
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  // Reject control chars or whitespace tricks inside schemes.
  if (/[\u0000-\u001f\u007f]/.test(trimmed)) return undefined;
  if (trimmed.startsWith("//")) return undefined;
  const lower = trimmed.toLowerCase();
  if (
    lower.startsWith("javascript:") ||
    lower.startsWith("data:") ||
    lower.startsWith("vbscript:") ||
    lower.startsWith("file:")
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
  const trimmed = href.trim();
  if (
    !trimmed ||
    /[\u0000-\u001f\u007f]/.test(trimmed) ||
    /^\/[\\/]/.test(trimmed) ||
    (/^[a-z][a-z0-9+.-]*:/i.test(trimmed) && !/^https?:/i.test(trimmed))
  ) {
    return;
  }
  const link = document.createElement("link");
  link.rel = "stylesheet";
  link.href = trimmed;
  link.setAttribute("data-pig-roam-plugin-css", PLUGIN_PKG);
  document.head.appendChild(link);
}
