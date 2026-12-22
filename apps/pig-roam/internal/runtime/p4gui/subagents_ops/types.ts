// Shared types, strict-CSP pure-DOM helpers, and URL guard for @pig-roam/gui-subagents-ops.

export const PLUGIN_ID = "gui-subagents-ops";
export const PACKAGE_NAME = "@pig-roam/gui-subagents-ops";

export type ShellStateLike = {
  activeRoute?: string;
  activeSessionId?: string | null;
  activeSessionTitle?: string | null;
  activeDurableId?: string | null;
  activeRunId?: string | null;
  activeModel?: string | null;
  cwd?: string;
  theme?: string;
  selectedMachineId?: string | null;
};

export type ShellLike = {
  getState?: () => ShellStateLike;
  setState?: (patch: Partial<ShellStateLike>) => void;
  apiFetch?: <T = unknown>(path: string, opts?: RequestInit) => Promise<T>;
  fetchResponse?: (path: string, opts?: RequestInit) => Promise<Response>;
  pluginAssetUrl?: (pkg: string, rel: string) => string;
  selectDurableConversation?: (id: string) => Promise<void>;
  refreshData?: () => Promise<void>;
};

export type ToolCallInput = {
  id: string;
  name: string;
  status: string;
  args?: Record<string, unknown> | string | null;
  result?: string | null;
  details?: Record<string, unknown> | null;
  error?: string | null;
  output?: string | null;
  session?: string;
  turnAuthor?: string;
};

export type SubagentRow = {
  id: string;
  conversation: string;
  name: string;
  model?: string;
  folder?: string;
  forked?: boolean;
  runKind: "busy" | "idle" | "failed" | "stopped";
  stepKind?: "working" | "thinking" | "compacting" | "tools";
  toolNames?: string[];
  reason?: string;
  lastActivityAt?: number;
  archived?: boolean;
  runId?: string;
};

export type RunRecord = {
  id: string;
  label?: string;
  endedAt?: string;
  sessionId?: string;
  conversationId?: string;
  harness?: string;
  model?: string;
  cwd?: string;
  status?: string;
  background?: boolean;
  startedAt?: string;
  updatedAt?: string;
  error?: string;
  title?: string;
};

export type WorkersStatus = {
  enabled: boolean;
  kinds: string[];
  activeWorkers: number;
  idleMs: number;
};

export type ControlPluginInfo = {
  name?: string;
  id?: string;
  version?: string;
  enabled?: boolean;
  dirty?: boolean;
  status?: string;
};

export type ControlPluginsSnapshot = {
  owner: boolean;
  plugins: ControlPluginInfo[];
  marks: {
    dirty: string[];
    install: string[];
    base: string[];
  };
  failures: Array<{ plugin?: string; error?: string; message?: string; phase?: string }>;
  problems: Array<{ plugin?: string; message?: string; path?: string; severity?: string }>;
  lastApply: {
    ok?: boolean;
    appliedAt?: string;
    error?: string;
    errors?: string[];
    reloadedPlugins?: string[];
  } | null;
};

export type ControlToolsMeta = {
  plugin: string;
  contractName: string;
  applyTool: string;
  restartTool: string;
  messageCount: number;
  defaultState: string;
  restartedText: string;
};

export type ApplyResult = {
  ok: boolean;
  appliedAt?: string;
  reloadedPlugins?: string[];
  dirtyPlugins?: string[];
  steps?: string[];
  error?: string;
  errors?: string[];
};

export type HarnessToolsMeta = {
  plugin: string;
  replyTool: string;
  subagentTool: string;
  openTool: string;
  removeTool: string;
  renameTool: string;
  workspaceTools?: string[];
  messageCount: number;
  allowedCleared: boolean;
  allowedCodemode: boolean;
  allowedToolNames: string[];
  checkedTool: string;
  checkedToolRefusal?: string;
  replyExtensionActive: boolean;
};

export type LocateResult = {
  kind?: string;
  workspace?: string;
  thing?: string;
  name?: string;
  thingKind?: string;
  letIn?: boolean;
  row?: {
    kind?: string;
    name?: string;
    workspace?: string;
    from?: string;
    letIn?: boolean;
  };
};

export type WorkspaceThingSummary = {
  id: string;
  name?: string;
  kind?: string;
  workspace?: string;
};

export type EnvironmentsLocalMeta = {
  plugin: string;
  thisDeviceKind: string;
  thisDeviceFilesID: string;
  thisDeviceRoot: string;
  machineInterface: string;
  machineSettingsRegistry: string;
  machineHostsRegistry: string;
  machineEnvsRegistry: string;
  machineProcessesRegistry: string;
  tickRungs: string[];
  localModeKind: string;
  localModeValid: boolean;
  envVarsDumped: boolean;
};

export type SSHHostRecord = {
  id: string;
  alias?: string;
  hostname?: string;
  host?: string;
  user?: string;
  port?: number;
};

export type SSHTarget = {
  alias: string;
  argv: string[];
};

export type HostBridgeSpecMeta = {
  plugin: string;
  spec: string;
  version: string | number;
  hostMessageCount: number;
  pageMessageCount: number;
  routeKeyCount: number;
  traceCount: number;
  windowTraceCount: number;
  safeAreaProperties: string[];
  interactiveSelectorCount: number;
  routeKeyProbe: string;
  routeKeyValid: boolean;
};

export type MySignInItem = {
  id: string;
  provider: string;
  via?: string;
  label: string;
  kind: string;
  created: number;
  lastUsed: number;
};

export type MySignInsPage = {
  me?: { id?: string; name?: string } | null;
  ownSignIn?: string;
  rows: MySignInItem[];
  moreAfter: boolean;
  next?: string;
};

export function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className?: string,
  attrs?: Record<string, string | number | boolean | undefined | null>,
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (v === undefined || v === null || v === false) continue;
      node.setAttribute(k, v === true ? "" : String(v));
    }
  }
  return node;
}

export function clearEl(node: HTMLElement): void {
  if (typeof node.replaceChildren === "function") {
    node.replaceChildren();
    return;
  }
  while (node.firstChild) {
    node.removeChild(node.firstChild);
  }
}

export function replaceAll(node: HTMLElement, ...children: Array<Node | string | null | undefined>): void {
  const clean = children.filter((c): c is Node | string => c !== null && c !== undefined);
  if (typeof node.replaceChildren === "function") {
    node.replaceChildren(...clean);
    return;
  }
  clearEl(node);
  for (const c of clean) {
    node.appendChild(typeof c === "string" ? document.createTextNode(c) : c);
  }
}

export function btn(
  label: string,
  className: string,
  onClick: () => void,
  attrs?: Record<string, string | number | boolean | undefined | null>,
): HTMLButtonElement {
  const b = el("button", className, { type: "button", ...attrs });
  b.textContent = label;
  b.addEventListener("click", onClick);
  return b;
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

/** Strict URL guard: allow only same-origin relative paths or http/https URLs. */
export function safeUrl(raw: string | undefined | null): string | null {
  if (typeof raw !== "string") return null;
  const trimmed = raw.trim();
  if (!trimmed || /[\u0000-\u001f\u007f]/.test(trimmed)) return null;
  if (trimmed.startsWith("/")) return /^\/[\\/]/.test(trimmed) ? null : trimmed;
  if (/^https?:\/\//i.test(trimmed)) return trimmed;
  return null;
}

export function isAuthDenied(err: unknown): boolean {
  if (typeof err === "object" && err !== null && "status" in err) {
    const status = Number((err as { status?: unknown }).status);
    if (status === 401 || status === 403) return true;
  }
  const msg = err instanceof Error ? err.message : String(err ?? "");
  return /\b(401|403)\b|unauthorized|forbidden|owner only/i.test(msg);
}

/** Inject plugin stylesheet once into document.head with safe URL validation. */
export function ensureStylesheet(shell: ShellLike): void {
  if (typeof document === "undefined" || !document.head || !shell.pluginAssetUrl) return;
  const existing = document.querySelector(`link[data-pig-roam-plugin-css="${PACKAGE_NAME}"]`);
  if (existing) return;
  const href = safeUrl(shell.pluginAssetUrl(PACKAGE_NAME, "styles.css"));
  if (!href) return;
  const link = document.createElement("link");
  link.rel = "stylesheet";
  link.href = href;
  link.setAttribute("data-pig-roam-plugin-css", PACKAGE_NAME);
  document.head.appendChild(link);
}

/** Word-boundary case-insensitive filter matching upstream `matchesWords`. */
export function matchesWords(text: string, query: string): boolean {
  const q = query.trim().toLowerCase();
  if (!q) return true;
  const hay = text.toLowerCase();
  return q.split(/\s+/).every((part) => hay.includes(part));
}

export function formatRelativeTime(ts?: number): string {
  if (!ts || ts <= 0) return "";
  const deltaSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (deltaSec < 60) return `${deltaSec}s ago`;
  const deltaMin = Math.floor(deltaSec / 60);
  if (deltaMin < 60) return `${deltaMin}m ago`;
  const deltaHr = Math.floor(deltaMin / 60);
  if (deltaHr < 24) return `${deltaHr}h ago`;
  return `${Math.floor(deltaHr / 24)}d ago`;
}
