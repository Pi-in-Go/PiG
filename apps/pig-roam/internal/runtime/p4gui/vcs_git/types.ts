// Shared pure types, strict-CSP DOM helpers, safe URL guards, git status grouping,
// and fail-closed auth error helpers for @pig-roam/gui-vcs-git.

export const PLUGIN_ID = "gui-vcs-git";
export const PLUGIN_PKG = "@pig-roam/gui-vcs-git";

export interface GitStatusFile {
  readonly path: string;
  readonly status: string;
  readonly staged: boolean;
}

export interface GitStatusResult {
  readonly cwd: string;
  readonly branch: string;
  readonly dirty: boolean;
  readonly files: readonly GitStatusFile[];
  readonly ahead?: number;
  readonly behind?: number;
  readonly error?: string;
}

export interface DiffResult {
  readonly cwd: string;
  readonly diff: string;
  readonly hasChanges: boolean;
  readonly error?: string;
}

export interface GitLogCommit {
  readonly hash: string;
  readonly subject: string;
  readonly author: string;
  readonly date: string;
}

export interface GitLogResult {
  readonly commits: readonly GitLogCommit[];
}

export interface GitMutationResult {
  readonly ok: boolean;
  readonly status: GitStatusResult;
}

export interface GitCommitResult {
  readonly ok: boolean;
  readonly hash: string;
  readonly summary: string;
  readonly status: GitStatusResult;
}

export interface WorktreeInfo {
  readonly path: string;
  readonly head?: string;
  readonly branch?: string;
  readonly bare?: boolean;
}

export interface WorktreesResult {
  readonly cwd?: string;
  readonly ok?: boolean;
  readonly path?: string;
  readonly worktrees: readonly WorktreeInfo[];
}

/** One entry of a stack: a commit, or the working copy. `at` is in epoch milliseconds. */
export interface Revision {
  readonly revision: string;
  readonly kind: "commit" | "working";
  readonly short: string;
  readonly title: string;
  readonly author: string;
  readonly at: number;
}

/** A branch's revisions, newest first, back to where it left its base (`null`: none found). */
export interface Stack {
  readonly root: string;
  readonly branch: string;
  readonly base: { readonly name: string; readonly revision: string } | null;
  readonly revisions: readonly Revision[];
  readonly cut: boolean;
}

export interface RepositoryRead {
  readonly kind: "none" | "repository";
  readonly cwd: string;
  readonly stamp: string;
  readonly stack?: Stack;
}

/** The changes from `from` to `to`, both entries of a stack and both included. */
export interface VcsRange {
  readonly from: string;
  readonly to: string;
}

export type FileStatus = "added" | "modified" | "deleted" | "renamed" | "copied" | "typechange";

export interface ChangedFile {
  readonly path: string;
  readonly previous?: string;
  readonly status: FileStatus;
  readonly additions: number;
  readonly deletions: number;
  readonly binary: boolean;
}

/** A range's files, and the new folders of many files standing for theirs. */
export interface ChangedFiles {
  readonly files: readonly ChangedFile[];
  readonly folders: readonly { readonly path: string; readonly files: number }[];
  readonly cut: boolean;
}

export interface FilePatch {
  readonly text: string;
  readonly cut: boolean;
}

export interface GroupedStatusFiles {
  readonly staged: readonly GitStatusFile[];
  readonly unstaged: readonly GitStatusFile[];
  readonly untracked: readonly GitStatusFile[];
}

export interface ShellLike {
  getState(): Record<string, any>;
  setState?(patch: Record<string, any>): void;
  subscribe?(fn: (state: any) => void): () => void;
  t?(key: string, ...args: any[]): string;
  pluginAssetUrl?(pkg: string, rel: string): string;
  apiFetch?<T = any>(path: string, opts?: RequestInit): Promise<T>;
}

/** True when a status code represents an untracked file. */
export function isUntracked(file: GitStatusFile): boolean {
  return file.status.trim() === "??";
}

/** Groups flat GitStatusFile entries into staged, unstaged, and untracked buckets. */
export function groupStatusFiles(files: readonly GitStatusFile[]): GroupedStatusFiles {
  const staged: GitStatusFile[] = [];
  const unstaged: GitStatusFile[] = [];
  const untracked: GitStatusFile[] = [];
  for (const f of files) {
    const code = (f.status || "").trim();
    if (code === "??") {
      untracked.push(f);
      continue;
    }
    if (f.staged) {
      staged.push(f);
      // Files with both index and worktree modifications (e.g. "MM", "AM", "MD") appear in both groups.
      if (code.length >= 2 && code[1] !== " " && code[1] !== "?") {
        unstaged.push(f);
      }
      continue;
    }
    unstaged.push(f);
  }
  return { staged, unstaged, untracked };
}

/** Human-readable status badge label for a git porcelain code. */
export function statusLabelOf(code: string): string {
  const s = (code || "").trim();
  if (s === "??") return "Untracked";
  if (s.includes("U")) return "Conflict";
  if (s.includes("R")) return "Renamed";
  if (s.includes("C")) return "Copied";
  if (s.includes("D")) return "Deleted";
  if (s.includes("A")) return "Added";
  if (s.includes("T")) return "Type changed";
  if (s.includes("M")) return "Modified";
  return s || "Changed";
}

/** Extracts an HTTP status code from a thrown fetch/API error when available. */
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

/** Returns the active workspace cwd from shell state, or empty string. */
export function activeCwdOf(shell: ShellLike): string {
  const raw = shell.getState?.()?.cwd;
  return typeof raw === "string" ? raw.trim() : "";
}

/** Creates an element with optional className and safe textContent. */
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

/** Creates a typed button with a click handler. */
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
 * Makes `children` the child nodes of parent without touching markup strings. A node already in its place stays there,
 * its focus and scroll with it.
 */
export function replaceAll(parent: HTMLElement, ...children: Array<Node | null | undefined | false>): void {
  const nodes: Node[] = [];
  for (const ch of children) {
    if (ch) nodes.push(ch);
  }
  const now = Array.from(parent.childNodes);
  if (now.length === nodes.length && now.every((n, i) => n === nodes[i])) return;
  const wanted = new Set(nodes);
  if (typeof parent.insertBefore === "function" && now.some((n) => wanted.has(n))) {
    for (const n of now) if (!wanted.has(n)) parent.removeChild(n);
    nodes.forEach((n, i) => {
      if (parent.childNodes[i] !== n) parent.insertBefore(n, parent.childNodes[i] ?? null);
    });
    return;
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

/**
 * Validates a plugin stylesheet URL before assigning link.href.
 * Blocks protocol-relative URLs (// and /\), control chars, javascript:, vbscript:, data:,
 * and any explicit scheme other than http: or https:.
 */
export function validateStylesheetUrl(raw: string | undefined | null): string | undefined {
  if (typeof raw !== "string") return undefined;
  if (/[\u0000-\u001f\u007f]/.test(raw)) return undefined;
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  if (/^\/[\\/]/.test(trimmed)) return undefined;
  if (/^\\/.test(trimmed)) return undefined;
  const lower = trimmed.toLowerCase();
  if (
    lower.startsWith("javascript:") ||
    lower.startsWith("vbscript:") ||
    lower.startsWith("data:")
  ) {
    return undefined;
  }
  if (/^[a-z][a-z0-9+.-]*:/i.test(trimmed)) {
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

/** Deduplicated external stylesheet injection (strict CSP). */
export function ensureStylesheet(shell: ShellLike): void {
  if (typeof document === "undefined" || !document.head || !shell.pluginAssetUrl) return;
  const existing = document.querySelector(`link[data-pig-roam-plugin-css="${PLUGIN_PKG}"]`);
  if (existing) return;
  const raw = shell.pluginAssetUrl(PLUGIN_PKG, "styles.css");
  const safe = validateStylesheetUrl(raw);
  if (!safe) return;
  const link = document.createElement("link");
  link.rel = "stylesheet";
  link.href = safe;
  link.setAttribute("data-pig-roam-plugin-css", PLUGIN_PKG);
  document.head.appendChild(link);
}
