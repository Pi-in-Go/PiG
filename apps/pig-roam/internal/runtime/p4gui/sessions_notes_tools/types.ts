// Shared types, strict-CSP DOM helpers, URL guard, message catalog, and stylesheet loader
// for @pig-roam/gui-sessions-notes-tools.
// Strict-CSP pure DOM implementation: textContent/createElement only, no raw HTML or dynamic code sinks.

export type WorkspaceId = string;
export type MachineId = string;
export type FolderPath = string;
export type ThingId = string;
export type NoteId = string;
export type SessionId = string;
export type NotesOrder = "newest" | "oldest";
export type CodingTool = "read" | "write" | "edit" | "bash";

export const CODING_TOOLS: readonly CodingTool[] = ["read", "write", "edit", "bash"] as const;

export interface Location {
  readonly machine: MachineId;
  readonly folder: FolderPath;
}

export interface MachineRow {
  readonly machine: MachineId;
  readonly name: string;
  readonly usable: boolean;
  readonly status?: "available" | "unavailable" | string;
}

export interface ModelChoice {
  readonly provider: string;
  readonly model: string;
  readonly thinking?: string;
}

export interface ProviderRow {
  readonly provider: string;
  readonly envVar?: string;
  readonly configured: boolean;
}

export interface SessionDefaultsSnapshot {
  readonly workspace: WorkspaceId;
  readonly thing: ThingId;
  readonly name: string;
  readonly depth: number;
  readonly here: boolean;
  readonly first: boolean;
  readonly defaults: {
    readonly model?: ModelChoice | null;
    readonly location?: Location | null;
    readonly shared?: boolean;
  };
  readonly canEdit: boolean;
  readonly mayMake: boolean;
  readonly machines: readonly MachineRow[];
  readonly models?: readonly unknown[];
}

export type NoteAuthor =
  | { readonly kind: "person"; readonly person?: string; readonly name: string }
  | { readonly kind: "agent"; readonly session: SessionId }
  | { readonly kind: "server" | "pi" | string };

export interface NoteRow {
  readonly note: NoteId;
  readonly text: string;
  readonly writtenAt: number;
  readonly author: NoteAuthor;
}

export interface NotebookRow {
  readonly thing: ThingId;
  readonly name: string;
  readonly depth: number;
  readonly here: boolean;
  readonly canRead: boolean;
  readonly canWrite: boolean;
}

export interface NotesPageSnapshot {
  readonly workspace: WorkspaceId;
  readonly notebook: ThingId;
  readonly order: NotesOrder;
  readonly rows: readonly NoteRow[];
  readonly next?: string;
  readonly moreAfter: boolean;
  readonly canWrite: boolean;
}

export interface ToolsPolicy {
  readonly read: boolean;
  readonly write: boolean;
  readonly edit: boolean;
  readonly bash: boolean;
  readonly mcp?: boolean;
}

export interface ShellLike {
  getState?(): Record<string, any>;
  setState?(patch: Record<string, any>): void;
  subscribe?(fn: () => void): () => void;
  pluginAssetUrl?(pluginName: string, assetPath: string): string;
  apiFetch<T = any>(path: string, opts?: RequestInit): Promise<T>;
  selectProject?(path: string): Promise<any>;
  setRoute?(route: string): void;
}

export interface EditCardLabel {
  readonly kind: "file" | "edit";
  readonly verb: string;
  readonly object: string;
}

export interface CardCallLike {
  readonly status: string;
  readonly args: { readonly kind: string; readonly value?: Record<string, unknown> };
}

export const PLUGIN_ID = "gui-sessions-notes-tools";
export const PLUGIN_PKG = "@pig-roam/gui-sessions-notes-tools";
const STYLESHEET_ATTR = "data-pig-roam-gui-snt-css";

/** Message catalog ported from upstream sessions/notes/tools messages.ts. */
export const MSG = {
  // Sessions
  sessionsPlugin: "Sessions",
  agentTitle: "Agent",
  defaultsTitle: "Session defaults",
  defaultsHidden:
    "Disabled here: new sessions here start from the built-in defaults (no model chosen, your home folder, shared).",
  sessionTitle: "Session",
  fixedLine: "Part of this session: it can't be removed or moved.",
  noModelYet: "No model yet: sign in to a model provider to start a session.",
  noModelMember: "No model provider yet: the owner of this PiG Roam signs in to one.",
  signIn: "Sign in",
  loginTitle: "Log in to a provider",
  waySignIn: "Sign in",
  waySignInWhy:
    "With a subscription account (ChatGPT, Claude, GitHub Copilot…) or an API key: pick the provider, then how.",
  save: "Save",
  noModel: "No model",
  defaultsNote: "What new sessions here start with.",
  folderRow: "Folder",
  whereItWorks: "Where it works",
  thisDevice: "This device",
  machineFolder: (first: string, second: string) => `${first} · ${second}`,
  machineHeading: "Machine",
  folderOnMachine: (machine: string) => `Folder on ${machine}`,
  machineOffline: "offline",
  machineGone: "a machine no longer here",
  home: "Home",
  connecting: "Connecting…",
  browse: "Browse…",
  back: "Back",
  whereItRuns: "Where it runs",
  fromNextRun: "from the next run",
  searchLocations: "Search machines or folders…",
  noMatchingLocations: "No matching machines or folders.",
  useFolder: "Use this folder",
  folderPlaceholder: "/path/to/folder",
  cardMoving: "Moving to",
  cardMoved: "From the next run in",
  cardEditing: "Changing",
  cardEdited: "Changed",
  cardEditedTimes: (count: number) => `Changed the session ${count} times`,
  close: "Close",
  // Notes
  notesPlugin: "Notes",
  notesKindTitle: "Notebook",
  notesView: "Notes",
  newest: "Newest first",
  oldest: "Oldest first",
  order: "Order",
  loading: "Loading…",
  emptyNotes: "No notes yet.",
  moreNotes: "More notes",
  newNote: "A new note",
  add: "Add",
  edit: "Edit",
  remove: "Delete",
  cancel: "Cancel",
  byPi: "PiG Roam",
  byAgentFallback: "an agent",
  newNotebook: "New notebook",
  notebookName: "Notebook name",
  createNotebook: "Create",
  noNotebooks: "No notebooks yet.",
  written: (author: string, at: number) => `${author} · ${formatTimeMs(at)}`,
  // Tools
  toolsPlugin: "Coding tools",
  toolsKindTitle: "Coding tools",
  toolsHiddenLine: "Disabled here: agents here and below get no coding tools.",
  toolsNote: "Which tools the agents here may use.",
  toolRead: "Read files",
  toolWrite: "Write files",
  toolEdit: "Edit files",
  toolBash: "Run commands",
  toolBashLine: "Can also change files.",
  toolsSection: "Tools",
  toolsLine: "The tools the agents of the sessions here work with.",
} as const;

export const TOOL_LABELS: Record<CodingTool, string> = {
  read: MSG.toolRead,
  write: MSG.toolWrite,
  edit: MSG.toolEdit,
  bash: MSG.toolBash,
};

/** Format epoch ms cleanly without throwing in constrained runtimes. */
export function formatTimeMs(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return "";
  try {
    return new Date(ms).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
  } catch {
    return new Date(ms).toISOString().slice(0, 16).replace("T", " ");
  }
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

/** Strict URL guard: allows relative /... paths and http(s):// URLs only. */
export function guardUrl(raw: string): string | null {
  const trimmed = String(raw ?? "").trim();
  if (!trimmed || /[\u0000-\u001f\u007f]/.test(trimmed)) return null;
  if (trimmed.startsWith("/")) {
    return /^\/[\\/]/.test(trimmed) ? null : trimmed;
  }
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol === "https:" || parsed.protocol === "http:") {
      return parsed.toString();
    }
    return null;
  } catch {
    return null;
  }
}

/** Inject the plugin stylesheet once, deduplicating across repeated mounts. */
export function ensureStylesheet(shell: Pick<ShellLike, "pluginAssetUrl">): void {
  if (typeof document === "undefined" || !document.head) return;
  const existing = document.querySelector(`link[${STYLESHEET_ATTR}="true"]`);
  if (existing) return;
  const rawHref = shell.pluginAssetUrl
    ? shell.pluginAssetUrl(PLUGIN_PKG, "styles.css")
    : `/plugins/${PLUGIN_PKG}/assets/styles.css`;
  const href = guardUrl(rawHref);
  if (!href) return;
  const link = document.createElement("link");
  link.setAttribute("rel", "stylesheet");
  link.setAttribute(STYLESHEET_ATTR, "true");
  link.setAttribute("href", href);
  document.head.appendChild(link);
}

/** Ported from apps/p4/plugins/sessions/web.tsx: editLabel for agent session edits. */
export function editLabel(call: CardCallLike): EditCardLabel {
  const done = call.status === "done";
  const args = call.args.kind === "object" && call.args.value ? call.args.value : {};
  const location = args.location;
  const folder =
    typeof location === "object" && location !== null && !Array.isArray(location)
      ? (location as Record<string, unknown>).folder
      : null;
  if (typeof folder === "string") {
    return { kind: "file", verb: done ? MSG.cardMoved : MSG.cardMoving, object: folder };
  }
  return {
    kind: "edit",
    verb: done ? MSG.cardEdited : MSG.cardEditing,
    object: Object.keys(args).join(", "),
  };
}

/** Create a DOM element with optional className, text, and attributes (zero inline styles). */
export function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className?: string,
  text?: string,
  attrs?: Record<string, string | boolean | undefined | null>,
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (v === undefined || v === null || v === false) continue;
      if (k.toLowerCase() === "style") continue; // Hard CSP guard
      if (v === true) node.setAttribute(k, "");
      else node.setAttribute(k, String(v));
    }
  }
  return node;
}

/** Create a button element defaulting to type="button". */
export function btn(
  label: string,
  className: string,
  onClick?: () => void,
  attrs?: Record<string, string | boolean | undefined | null>,
): HTMLButtonElement {
  const button = el("button", className, label, { type: "button", ...attrs });
  if (attrs?.disabled === true) button.disabled = true;
  if (onClick) button.addEventListener("click", onClick);
  return button;
}

export function clearNode(node: Element): void {
  if (typeof node.replaceChildren === "function") {
    node.replaceChildren();
    return;
  }
  while (node.childNodes.length > 0) {
    node.removeChild(node.childNodes[0]);
  }
}

export function makeErrorLine(initialText = ""): HTMLParagraphElement {
  const p = el("p", "snt-error", initialText, { role: "alert", "data-snt-error": "" });
  if (!initialText) p.hidden = true;
  return p;
}

export function setErrorLine(node: HTMLElement, err: unknown): void {
  const msg =
    err instanceof Error
      ? err.message
      : typeof err === "string"
        ? err
        : err
          ? String(err)
          : "";
  node.textContent = msg;
  node.hidden = msg === "";
}
