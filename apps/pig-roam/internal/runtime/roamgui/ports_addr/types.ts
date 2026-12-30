// Shared pure types, strict-CSP DOM helpers, safe URL guards, port/host validators,
// bind-posture classification, and fail-closed auth helpers for @pig-roam/gui-ports-addr.

export const PLUGIN_ID = "gui-ports-addr";
export const PLUGIN_PKG = "@pig-roam/gui-ports-addr";

export const MAX_PORT_FORWARDS = 100;
export const MAX_FORWARD_NAME_LEN = 40;
export const PORT_FORWARD_ID_PATTERN = /^[a-zA-Z0-9._-]{1,64}$/;

export interface PortForwardRecord {
  readonly id: string;
  readonly name?: string;
  readonly localHost: string;
  readonly localPort: number;
  readonly targetPort: number;
  readonly url: string;
  readonly public: boolean;
  readonly openedBy: string;
  readonly createdAt: string;
  readonly updatedAt: string;
}

export interface PortForwardView extends PortForwardRecord {
  readonly probed?: boolean;
  readonly healthy?: boolean;
  readonly latencyMs?: number;
  readonly probeError?: string;
}

export interface PortForwardsListResponse {
  readonly forwards: readonly PortForwardView[];
  readonly count: number;
}

export interface CreatePortForwardRequest {
  readonly id?: string;
  readonly name?: string;
  readonly localHost: string;
  readonly localPort: number;
  readonly targetPort?: number;
  readonly public?: boolean;
  readonly openedBy?: "person" | "agent";
  readonly probe?: boolean;
}

export interface CreatePortForwardResponse {
  readonly forward: PortForwardView;
  readonly forwards: readonly PortForwardView[];
  readonly count: number;
}

export interface DeletePortForwardResponse {
  readonly deleted: string;
  readonly forwards: readonly PortForwardView[];
  readonly count: number;
}

export interface HealthResponse {
  readonly ok: boolean;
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

export interface SystemResourcesResponse {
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

export type BindPostureKind = "loopback" | "tailscale" | "lan" | "wildcard" | "remote" | "unknown";

export interface BindPosture {
  readonly kind: BindPostureKind;
  readonly host: string;
  readonly label: string;
  readonly summary: string;
}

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

const CONTROL_CHAR_RE = /[\u0000-\u001f\u007f]/;
const PROTOCOL_RELATIVE_OR_BACKSLASH_RE = /^\/[\\/]/;
const SCHEME_PREFIX_RE = /^[a-z][a-z0-9+.-]*:/i;

/**
 * Strict URL validator allowing ONLY:
 * - same-origin absolute paths starting with a single "/" (blocking "//" and "/\\")
 * - explicit http:// or https:// URLs
 * Blocks control characters, backslashes at path start, javascript:, vbscript:, data:, file:, etc.
 */
export function safeUrl(raw: string | undefined | null): string | undefined {
  if (typeof raw !== "string") return undefined;
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  if (CONTROL_CHAR_RE.test(trimmed)) return undefined;
  if (PROTOCOL_RELATIVE_OR_BACKSLASH_RE.test(trimmed)) return undefined;

  if (trimmed.startsWith("/")) {
    // Disallow scheme-like prefixes hidden after whitespace or raw backslashes in authority position.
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

/** Strict validator for external/full http(s) URLs only (used for port-forward links and origin URLs). */
export function safeExternalUrl(raw: string | undefined | null): string | undefined {
  const checked = safeUrl(raw);
  if (!checked || checked.startsWith("/")) return undefined;
  return checked;
}

/** Validates a TCP port number string or number strictly in range 1..65535. */
export function validatePortNumber(raw: string | number): { ok: true; port: number } | { ok: false; error: string } {
  const text = typeof raw === "number" ? String(raw) : raw.trim();
  if (!/^\d+$/.test(text)) {
    return { ok: false, error: "Port must be a whole number from 1 to 65535." };
  }
  const num = Number(text);
  if (!Number.isInteger(num) || num < 1 || num > 65535) {
    return { ok: false, error: "Port must be a whole number from 1 to 65535." };
  }
  return { ok: true, port: num };
}

/** Validates the loopback bind host accepted by /api/ports/forwards. */
export function validateLocalHost(raw: string): { ok: true; host: "127.0.0.1" | "::1" } | { ok: false; error: string } {
  const cleaned = raw.trim().replace(/^\[/, "").replace(/\]$/, "");
  if (cleaned === "" || cleaned === "127.0.0.1") {
    return { ok: true, host: "127.0.0.1" };
  }
  if (cleaned === "::1") {
    return { ok: true, host: "::1" };
  }
  return { ok: false, error: "Local host must be loopback (127.0.0.1 or ::1)." };
}

/** Validates an optional forward label/name matching server rules (max 40 chars, no control chars). */
export function validateForwardName(raw: string): { ok: true; name: string } | { ok: false; error: string } {
  const trimmed = raw.trim();
  if (!trimmed) return { ok: true, name: "" };
  if ([...trimmed].length > MAX_FORWARD_NAME_LEN) {
    return { ok: false, error: `Name must be at most ${MAX_FORWARD_NAME_LEN} characters.` };
  }
  if (CONTROL_CHAR_RE.test(trimmed)) {
    return { ok: false, error: "Name contains invalid control characters." };
  }
  return { ok: true, name: trimmed };
}

export function validateForwardId(raw: string): boolean {
  return PORT_FORWARD_ID_PATTERN.test(raw.trim());
}

/** Formats host:port safely with IPv6 bracketing. */
export function formatHostPort(host: string, port: number): string {
  const bare = host.trim().replace(/^\[/, "").replace(/\]$/, "");
  if (bare.includes(":")) return `[${bare}]:${port}`;
  return `${bare}:${port}`;
}

function parseIPv4(host: string): [number, number, number, number] | null {
  const m = host.match(/^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/);
  if (!m) return null;
  const octets = m.slice(1).map(Number);
  if (octets.some((n) => n < 0 || n > 255)) return null;
  return [octets[0]!, octets[1]!, octets[2]!, octets[3]!];
}

/** Honestly classifies a bind/origin hostname into loopback, Tailscale, LAN, wildcard, or remote. */
export function classifyBindHost(rawHost: string): BindPosture {
  const host = rawHost.trim().replace(/^\[/, "").replace(/\]$/, "").toLowerCase();
  if (!host) {
    return {
      kind: "unknown",
      host: "",
      label: "Unknown",
      summary: "No active browser hostname is available in this context.",
    };
  }
  if (host === "0.0.0.0" || host === "::") {
    return {
      kind: "wildcard",
      host,
      label: "All interfaces (wildcard)",
      summary: "Bound to all network interfaces. Ensure --allow-remote and owner authentication are intentional.",
    };
  }
  if (host === "localhost" || host === "::1") {
    return {
      kind: "loopback",
      host,
      label: "Loopback only",
      summary: "Reachable only from this machine. Other devices cannot connect directly.",
    };
  }
  const v4 = parseIPv4(host);
  if (v4) {
    const [a, b] = v4;
    if (a === 127) {
      return {
        kind: "loopback",
        host,
        label: "Loopback only",
        summary: "Reachable only from this machine. Other devices cannot connect directly.",
      };
    }
    if (a === 100 && b >= 64 && b <= 127) {
      return {
        kind: "tailscale",
        host,
        label: "Tailscale / CGNAT",
        summary: "Served over a CGNAT/tailnet address range (100.64.0.0/10). Reachable by peers on that overlay network.",
      };
    }
    if (a === 10 || (a === 172 && b >= 16 && b <= 31) || (a === 192 && b === 168) || (a === 169 && b === 254)) {
      return {
        kind: "lan",
        host,
        label: "LAN / Private network",
        summary: "Served on a private local-network address. Devices on the same LAN may reach this PiG Roam instance.",
      };
    }
    return {
      kind: "remote",
      host,
      label: "Public / Routable IP",
      summary: "Served on a routable IP address. Keep owner authentication enforced.",
    };
  }
  if (host.endsWith(".ts.net")) {
    return {
      kind: "tailscale",
      host,
      label: "Tailscale host",
      summary: "Served via a Tailscale MagicDNS hostname. Reachable only by authorized tailnet peers.",
    };
  }
  if (host.endsWith(".local") || host.startsWith("fc") || host.startsWith("fd") || host.startsWith("fe80:")) {
    return {
      kind: "lan",
      host,
      label: "LAN / Private network",
      summary: "Served on a local-link or private hostname. Reachable by devices on the same network.",
    };
  }
  return {
    kind: "remote",
    host,
    label: "Non-local hostname",
    summary: "Accessed through a custom hostname or reverse proxy. PiG Roam serves directly without a built-in cloud relay.",
  };
}

export function formatBytes(bytes: number | undefined): string {
  if (typeof bytes !== "number" || !Number.isFinite(bytes) || bytes < 0) return "—";
  if (bytes < 1024) return `${Math.round(bytes)} B`;
  const units = ["KiB", "MiB", "GiB", "TiB"];
  let value = bytes;
  let idx = -1;
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024;
    idx += 1;
  }
  return `${value >= 10 ? value.toFixed(1) : value.toFixed(2)} ${units[idx]}`;
}

export function formatUptime(ms: number | undefined): string {
  if (typeof ms !== "number" || !Number.isFinite(ms) || ms < 0) return "—";
  const totalSec = Math.floor(ms / 1000);
  const days = Math.floor(totalSec / 86400);
  const hours = Math.floor((totalSec % 86400) / 3600);
  const minutes = Math.floor((totalSec % 3600) / 60);
  const seconds = totalSec % 60;
  if (days > 0) return `${days}d ${hours}h ${minutes}m`;
  if (hours > 0) return `${hours}h ${minutes}m`;
  if (minutes > 0) return `${minutes}m ${seconds}s`;
  return `${seconds}s`;
}

export async function copyToClipboard(text: string): Promise<boolean> {
  if (!text) return false;
  try {
    const nav = typeof navigator !== "undefined" ? navigator : undefined;
    if (nav?.clipboard && typeof nav.clipboard.writeText === "function") {
      await nav.clipboard.writeText(text);
      return true;
    }
  } catch {
    return false;
  }
  return false;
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
