// Shared pure types, strict-CSP DOM helpers, safe URL guards, formatting helpers,
// and fail-closed auth refusal utilities for @pig-roam/gui-debug-context.

export const PLUGIN_ID = "gui-debug-context";
export const PLUGIN_PKG = "@pig-roam/gui-debug-context";

/** GET /api/runs — internal/harness/runner.go RunInfo */
export interface RunInfo {
  readonly id: string;
  readonly label: string;
  readonly kind: string;
  readonly harness: string;
  readonly cwd?: string;
  readonly status: string;
  readonly backgrounded: boolean;
  readonly startedAt: string;
  readonly endedAt?: string;
}

export interface RunsResponse {
  readonly runs: readonly RunInfo[];
  readonly backgroundJobs: readonly RunInfo[];
  readonly activeCount: number;
}

/** GET /api/workers — internal/runtime/workers.go WorkerStatus */
export interface WorkerStatus {
  readonly enabled: boolean;
  readonly kinds: readonly string[];
  readonly activeWorkers: number;
  readonly idleMs: number;
}

/** GET /api/system/resources — internal/server/shell_api_batch.go */
export interface SystemResources {
  readonly goos: string;
  readonly goarch: string;
  readonly numCPU: number;
  readonly goroutines: number;
  readonly memAllocBytes: number;
  readonly memSysBytes: number;
  readonly uptimeMs: number;
  readonly activeRuns: number;
  readonly activeTerminals: number;
  readonly diskFreeBytes?: number;
  readonly diskTotalBytes?: number;
}

/** GET /api/logs — internal/server/shell_api_batch.go ServerLogEntry */
export interface ServerLogEntry {
  readonly id: number;
  readonly timestamp: string;
  readonly level: string;
  readonly source: string;
  readonly message: string;
}

export interface LogsResponse {
  readonly logs: readonly ServerLogEntry[];
  readonly count: number;
}

/** GET /api/session/permissions — internal/server/shell_api.go */
export interface SessionPermissions {
  readonly ok: boolean;
  readonly canSend: boolean;
  readonly readOnly: boolean;
  readonly isOwner: boolean;
  readonly person?: string;
}

/** GET /api/workspace/prompt-sources — internal/server/prompt_sources_preferences.go */
export interface PromptAgentsFile {
  readonly name: string;
  readonly path: string;
  readonly source: string;
  readonly bytes: number;
}

export interface PromptSkillEntry {
  readonly name: string;
  readonly description: string;
  readonly path: string;
  readonly source: string;
  readonly disableModelInvocation?: boolean;
}

export interface PromptTemplateEntry {
  readonly name: string;
  readonly description?: string;
  readonly argumentHint?: string;
  readonly path: string;
  readonly source: string;
}

export interface WorkspacePromptSources {
  readonly cwd: string;
  readonly agentsFiles: readonly PromptAgentsFile[];
  readonly skills: readonly PromptSkillEntry[];
  readonly templates: readonly PromptTemplateEntry[];
  readonly counts: Readonly<Record<string, number>>;
}

/** GET /api/models — internal/fleet/models.go ModelOption */
export interface ServerModelOption {
  readonly id: string;
  readonly provider: string;
  readonly model: string;
  readonly context: string;
  readonly contextWindow?: number;
  readonly maxOut: string;
  readonly thinking: boolean;
  readonly images: boolean;
}

export interface ModelsResponse {
  readonly models: readonly ServerModelOption[];
  readonly count: number;
  readonly defaultModel: string;
}

/** GET /api/tools — internal/runtime/things_tools_ops.go ToolsPolicy */
export interface ToolsPolicy {
  readonly read: boolean;
  readonly write: boolean;
  readonly edit: boolean;
  readonly bash: boolean;
  readonly mcp: boolean;
}

export interface ToolsResponse {
  readonly ticks: ToolsPolicy;
}

export interface ShellLike {
  getState(): Record<string, unknown>;
  setState?(patch: Record<string, unknown>): void;
  subscribe?(fn: (state: Record<string, unknown>) => void): () => void;
  t?(key: string, ...args: unknown[]): string;
  pluginAssetUrl?(pkg: string, rel: string): string;
  apiFetch?<T = unknown>(path: string, opts?: RequestInit): Promise<T>;
}

export interface PanelHandle {
  readonly element: HTMLElement;
  refresh(): Promise<void>;
  dispose(): void;
}

/** Extracts an HTTP status code when present on a thrown error object or message. */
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
      ? "Access denied (403): PiG Roam owner permission is required."
      : "Authentication required (401): please sign in to PiG Roam again.";
  }
  if (err instanceof Error && err.message.trim() !== "") return err.message;
  if (typeof err === "string" && err.trim() !== "") return err;
  return fallback;
}

/**
 * Validates any URL before assigning to href/src attributes.
 * Blocks protocol-relative //, backslash-prefixed /\ (Windows/browser ambiguity),
 * ASCII control characters, and dangerous schemes (javascript:, vbscript:, data:, file:).
 * Allows explicit http:/https: URLs or clean single-slash relative paths.
 */
export function safeUrl(raw: string | undefined | null): string | null {
  if (typeof raw !== "string") return null;
  const trimmed = raw.trim();
  if (!trimmed) return null;
  if (/[\u0000-\u001f\u007f]/.test(trimmed)) return null;
  if (/^\/[\\/]/.test(trimmed) || trimmed.startsWith("\\")) return null;
  const lower = trimmed.toLowerCase();
  if (
    lower.startsWith("javascript:") ||
    lower.startsWith("vbscript:") ||
    lower.startsWith("data:") ||
    lower.startsWith("file:")
  ) {
    return null;
  }
  if (/^[a-z][a-z0-9+.-]*:/i.test(trimmed)) {
    try {
      const parsed = new URL(trimmed);
      if (parsed.protocol !== "https:" && parsed.protocol !== "http:") return null;
      return parsed.href;
    } catch {
      return null;
    }
  }
  if (trimmed.startsWith("/")) {
    return trimmed;
  }
  return null;
}

/** Strictly guards external links (http:/https: only; rejects relative paths and unsafe schemes). */
export function safeExternalUrl(raw: string | undefined | null): string | null {
  const checked = safeUrl(raw);
  if (!checked) return null;
  if (!/^https?:\/\//i.test(checked)) return null;
  return checked;
}

export function formatBytes(bytes: number | undefined | null): string {
  if (typeof bytes !== "number" || !Number.isFinite(bytes) || bytes < 0) return "—";
  if (bytes < 1024) return `${Math.round(bytes)} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let value = bytes / 1024;
  let unitIdx = 0;
  while (value >= 1024 && unitIdx < units.length - 1) {
    value /= 1024;
    unitIdx += 1;
  }
  return `${value >= 100 ? value.toFixed(0) : value.toFixed(1)} ${units[unitIdx]}`;
}

export function formatDurationMs(ms: number | undefined | null): string {
  if (typeof ms !== "number" || !Number.isFinite(ms) || ms < 0) return "—";
  const totalSec = Math.floor(ms / 1000);
  if (totalSec < 60) return `${totalSec}s`;
  const mins = Math.floor(totalSec / 60);
  const secs = totalSec % 60;
  if (mins < 60) return secs > 0 ? `${mins}m ${secs}s` : `${mins}m`;
  const hrs = Math.floor(mins / 60);
  const remMins = mins % 60;
  return remMins > 0 ? `${hrs}h ${remMins}m` : `${hrs}h`;
}

export function formatContextWindow(tokens: number | undefined | null, fallbackLabel?: string): string {
  if (typeof tokens === "number" && Number.isFinite(tokens) && tokens > 0) {
    if (tokens >= 1_000_000) {
      const m = tokens / 1_000_000;
      return `${Number.isInteger(m) ? m : m.toFixed(1)}M`;
    }
    if (tokens >= 1000) {
      const k = tokens / 1000;
      return `${Number.isInteger(k) ? k : k.toFixed(1)}K`;
    }
    return String(Math.round(tokens));
  }
  const clean = (fallbackLabel || "").trim();
  return clean || "—";
}

export function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className = "",
  attrs?: Record<string, string>,
  text?: string,
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      node.setAttribute(k, v);
    }
  }
  if (text !== undefined) node.textContent = text;
  return node;
}

export function btn(
  label: string,
  className: string,
  onClick: (ev: Event) => void,
  attrs?: Record<string, string>,
): HTMLButtonElement {
  const button = el("button", className, attrs, label);
  button.type = "button";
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

/** Deduplicated external stylesheet injection with strict URL validation (CSP-strict). */
export function ensureStylesheet(shell: ShellLike): void {
  if (typeof document === "undefined" || !document.head || !shell.pluginAssetUrl) return;
  const existing = document.querySelector(`link[data-pig-roam-plugin-css="${PLUGIN_PKG}"]`);
  if (existing) return;
  const rawHref = shell.pluginAssetUrl(PLUGIN_PKG, "styles.css");
  const href = safeUrl(rawHref);
  if (!href) return;
  const link = document.createElement("link");
  link.rel = "stylesheet";
  link.href = href;
  link.setAttribute("data-pig-roam-plugin-css", PLUGIN_PKG);
  document.head.appendChild(link);
}
