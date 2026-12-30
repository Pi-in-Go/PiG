// Shared types, strict-CSP pure-DOM helpers, URL validation, and fail-closed auth helpers
// for @pig-roam/gui-agent-to-agent.

export const PLUGIN_ID = "gui-agent-to-agent";
export const PLUGIN_PKG = "@pig-roam/gui-agent-to-agent";

export const MAX_ID_LEN = 128;
export const MAX_BODY_LEN = 8000;

export type A2AInboxMode = "open" | "replies";
export type A2ASendMode = "followUp" | "steer";
export type A2AMessageAs = "message" | "reply";
export type A2AMessageStatus = "open" | "answered" | "stopped";

export interface A2AInboxView {
  readonly session: string;
  readonly inbox: A2AInboxMode;
  readonly mode: A2AInboxMode;
  readonly set: boolean;
  readonly private: boolean;
  readonly locked: boolean;
  readonly updatedAt?: string;
  readonly note?: string;
}

export interface A2ASession {
  readonly id: string;
  readonly name: string;
  readonly cwd?: string;
  readonly active: boolean;
  readonly archived?: boolean;
  readonly private: boolean;
  readonly inbox: A2AInboxMode;
  readonly inboxSet: boolean;
  readonly canStart: boolean;
  readonly pendingReplies?: number;
  readonly updatedAt?: number;
}

export interface A2AMessage {
  readonly id: string;
  readonly exchangeId: string;
  readonly from: string;
  readonly to: string;
  readonly body: string;
  readonly mode: A2ASendMode;
  readonly as: A2AMessageAs;
  readonly status: A2AMessageStatus;
  readonly createdAt: string;
  readonly updatedAt: string;
  readonly stoppedAt?: string;
  readonly stoppedBy?: string;
  /** How far it got on its way into the receiving chat; none: no chat takes it. */
  readonly delivery?: "queued" | "delivered" | "failed";
  readonly error?: string;
}

export interface A2AExchange {
  readonly exchangeId: string;
  readonly from: string;
  readonly to: string;
  readonly status: A2AMessageStatus;
  readonly messageCount: number;
  readonly lastBody: string;
  readonly updatedAt: string;
}

export interface A2AListResponse {
  readonly sessions: readonly A2ASession[];
  readonly messages: readonly A2AMessage[];
  readonly exchanges: readonly A2AExchange[];
  readonly inboxes: Readonly<Record<string, A2AInboxView>>;
}

export interface A2ASendRequest {
  readonly from?: string;
  readonly to: string;
  readonly body: string;
  readonly mode?: A2ASendMode;
  readonly exchangeId?: string;
}

export interface A2ASendResponse {
  readonly message: A2AMessage;
  readonly exchangeId: string;
  readonly as: A2AMessageAs;
  readonly mode: A2ASendMode;
  readonly inbox: A2AInboxView;
}

export interface A2AAnswerRequest {
  readonly exchangeId?: string;
  readonly messageId?: string;
  readonly from?: string;
  readonly body: string;
  readonly mode?: A2ASendMode;
}

export interface A2AAnswerResponse {
  readonly message: A2AMessage;
  readonly exchangeId: string;
  readonly status: A2AMessageStatus;
}

export interface A2AStopRequest {
  readonly exchangeId?: string;
  readonly messageId?: string;
  readonly by?: string;
}

export interface A2AStopResponse {
  readonly stopped: boolean;
  readonly exchangeId: string;
  readonly affected: number;
  readonly status: A2AMessageStatus;
}

export interface A2ASetInboxRequest {
  readonly session: string;
  readonly inbox: A2AInboxMode;
  readonly private?: boolean;
}

export interface ShellLike {
  getState(): Record<string, any>;
  setState?(patch: Record<string, any>): void;
  subscribe?(fn: (state: any) => void): () => void;
  t?(key: string, ...args: any[]): string;
  pluginAssetUrl?(pkg: string, rel: string): string;
  apiFetch?<T = any>(path: string, opts?: RequestInit): Promise<T>;
}

export type ToolCallStatus = "running" | "ok" | "err" | string;

export interface ToolCallInput {
  readonly id: string;
  readonly name: string;
  readonly status: ToolCallStatus;
  readonly args?: Record<string, unknown> | string;
  readonly result?: string;
  readonly error?: string;
}

const CONTROL_CHAR_RE = /[\u0000-\u001f\u007f]/;
const PROTOCOL_RELATIVE_OR_BACKSLASH_RE = /^\/[\\/]/;
const SCHEME_PREFIX_RE = /^[a-z][a-z0-9+.-]*:/i;

/** Extracts an HTTP status code from an error object or message when present. */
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

/** True when a 403 represents a replies-only inbox policy refusal rather than session auth loss. */
export function isRepliesOnlyPolicyError(err: unknown): boolean {
  if (!err || typeof err !== "object") {
    return typeof err === "string" && /takes only replies|only replies/i.test(err);
  }
  const msg =
    err instanceof Error
      ? err.message
      : typeof (err as Record<string, unknown>).message === "string"
        ? ((err as Record<string, unknown>).message as string)
        : "";
  return /takes only replies|may be written to once it wrote to you/i.test(msg);
}

/** True when an error represents an authentication (401) or authorization (403) refusal. */
export function isAuthRefusal(err: unknown): boolean {
  if (isRepliesOnlyPolicyError(err)) return false;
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

export function validateSessionId(raw: string): { ok: true; value: string } | { ok: false; error: string } {
  const trimmed = raw.trim();
  if (!trimmed) return { ok: false, error: "Session ID is required." };
  if ([...trimmed].length > MAX_ID_LEN) {
    return { ok: false, error: `Session ID must be at most ${MAX_ID_LEN} characters.` };
  }
  if (CONTROL_CHAR_RE.test(trimmed)) {
    return { ok: false, error: "Session ID contains invalid control characters." };
  }
  return { ok: true, value: trimmed };
}

export function validateMessageBody(raw: string): { ok: true; value: string } | { ok: false; error: string } {
  const trimmed = raw.trim();
  if (!trimmed) return { ok: false, error: "Message text is required." };
  if ([...trimmed].length > MAX_BODY_LEN) {
    return { ok: false, error: `Message must be at most ${MAX_BODY_LEN} characters.` };
  }
  return { ok: true, value: trimmed };
}

export function safeUrl(raw: string | undefined | null): string | undefined {
  if (typeof raw !== "string") return undefined;
  if (CONTROL_CHAR_RE.test(raw)) return undefined;
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  if (PROTOCOL_RELATIVE_OR_BACKSLASH_RE.test(trimmed) || trimmed.includes("\\")) return undefined;
  if (trimmed.startsWith("/")) {
    if (trimmed.startsWith("/\\") || trimmed.startsWith("//")) return undefined;
    return trimmed;
  }
  const lower = trimmed.toLowerCase();
  if (
    lower.startsWith("javascript:") ||
    lower.startsWith("vbscript:") ||
    lower.startsWith("data:") ||
    lower.startsWith("file:")
  ) {
    return undefined;
  }
  if (!SCHEME_PREFIX_RE.test(trimmed)) return undefined;
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol !== "https:" && parsed.protocol !== "http:") return undefined;
    if (!parsed.host) return undefined;
    return parsed.href;
  } catch {
    return undefined;
  }
}

export function firstLine(text: unknown): string | undefined {
  if (typeof text !== "string") return undefined;
  const line = text.split("\n", 1)[0]?.trim() ?? "";
  return line === "" ? undefined : line;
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

/** Deduplicated external stylesheet injection with strict URL validation (CSP compliant). */
export function ensureStylesheet(shell: ShellLike): void {
  if (typeof document === "undefined" || !document.head || !shell.pluginAssetUrl) return;
  const existing = document.querySelector(`link[data-pig-roam-plugin-css="${PLUGIN_PKG}"]`);
  if (existing) return;
  const rawHref = shell.pluginAssetUrl(PLUGIN_PKG, "styles.css");
  const safeHref = safeUrl(rawHref);
  if (!safeHref) return;
  const link = document.createElement("link");
  link.rel = "stylesheet";
  link.href = safeHref;
  link.setAttribute("data-pig-roam-plugin-css", PLUGIN_PKG);
  document.head.appendChild(link);
}
