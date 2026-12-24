// Shared pure types, ranking/filtering utilities, safe URL guards, and CSP-strict DOM helpers.
// Uses only safe DOM creation, textContent, classList, dataset, and validated URLs.

export type FileEntryKind = "file" | "directory" | "symlink";

export interface FileEntry {
  readonly name: string;
  readonly path: string;
  readonly kind: FileEntryKind;
  readonly size: number;
}

export interface FilesCursor {
  readonly name: string;
  readonly folder: boolean;
}

export interface FilesPage {
  readonly entries: readonly FileEntry[];
  readonly next?: FilesCursor;
}

export type Answer<T> =
  | { readonly kind: "loading" }
  | { readonly kind: "done"; readonly value: T }
  | { readonly kind: "failed"; readonly error: unknown };

export type HeldFiles =
  | { readonly kind: "loading" }
  | { readonly kind: "refused"; readonly error: unknown }
  | { readonly kind: "ready"; readonly files: FilesClient };

export interface PagePart {
  readonly tag?: string;
  readonly text?: string;
  readonly children?: readonly PagePart[];
}

/** Where a workspace's folder is, and the outermost folder holding it that opens: full paths, the links followed. */
export interface FilesTop {
  readonly folder: string;
  readonly top: string;
  readonly home: string;
}

export interface FilesClient {
  /** None where the folders above the workspace's are not to be opened. */
  top?(signal?: AbortSignal): Promise<FilesTop>;
  home(signal?: AbortSignal): Promise<string>;
  info(path: string, signal?: AbortSignal): Promise<FileEntry>;
  entries(path: string, after?: FilesCursor, signal?: AbortSignal): Promise<FilesPage>;
  read(path: string, signal?: AbortSignal): Promise<{ readonly kind: "text"; readonly text: string } | { readonly kind: "binary" }>;
  downloadUrl(path: string, lasts?: "once" | "day", signal?: AbortSignal): Promise<string>;
  page(path: string, signal?: AbortSignal): Promise<PagePart>;
  blob?(path: string, signal?: AbortSignal): Promise<Blob>;
  search?(query: string, dir?: string, signal?: AbortSignal): Promise<readonly FileEntry[]>;
  complete?(prefix: string, dir?: string, signal?: AbortSignal): Promise<readonly FileEntry[]>;
  upload?(file: File, folder: string, onProgress: (sent: number, total: number) => void, signal?: AbortSignal): Promise<{ readonly path: string }>;
  attach?(file: File, onProgress: (sent: number, total: number) => void, signal?: AbortSignal): Promise<{ readonly path: string; readonly name: string }>;
}

export type FilePlace = "pane" | "inline";

export type ViewerStatus =
  | { readonly kind: "loading" }
  | { readonly kind: "shown" }
  | { readonly kind: "failed"; readonly text: string };

export interface ViewedFile {
  readonly name: string;
  readonly path: string;
  readonly size: number;
  text(signal?: AbortSignal): Promise<string | undefined>;
  url(lasts: "once" | "day", signal?: AbortSignal): Promise<string>;
  page(signal?: AbortSignal): Promise<PagePart>;
  blob?(signal?: AbortSignal): Promise<Blob>;
}

export interface FileViewerSpec {
  readonly viewer: string;
  readonly title: string;
  readonly extensions: readonly string[];
  readonly holds: "text" | "bytes";
  render(container: HTMLElement, file: ViewedFile, place: FilePlace, onStatus: (status: ViewerStatus) => void): () => void;
}

export type UploadState =
  | { readonly kind: "queued" }
  | { readonly kind: "asking" }
  | { readonly kind: "sending"; readonly sent: number }
  | { readonly kind: "failed"; readonly error: string };

export interface UploadItem {
  readonly id: number;
  readonly name: string;
  readonly folder: string;
  readonly size: number;
  readonly state: UploadState;
}

export interface MentionItem<S = unknown> {
  readonly key: string;
  readonly type: string;
  readonly label: string;
  readonly subject: S;
  readonly hint?: string;
  readonly typed?: string;
  readonly iconKind?: "person" | "agent" | "file" | "folder" | "skill" | "workspace" | "template";
  readonly score: number;
}

export interface MentionScope {
  readonly workspace: string;
  readonly location?: { readonly machine: string; readonly folder: string } | null;
}

export interface MentionWhere {
  readonly workspace: string;
  readonly session?: string;
  readonly conversation?: string;
}

export type MentionOpenTarget =
  | { readonly kind: "side"; readonly pane: "files-pane" | "file-pane"; readonly path: string; readonly machine?: string }
  | { readonly kind: "target"; readonly target: { readonly kind: "person"; readonly workspace: string; readonly person: string } };

export interface MentionTypeSpec<S = any> {
  readonly name: string;
  readonly title: string;
  readonly describe: (subject: S) => string;
  readonly open?: (subject: S, label: string, where: MentionWhere) => MentionOpenTarget | undefined;
  readonly scope?: (subject: S, label: string, where: MentionWhere) => { readonly machine: string; readonly folder: string } | undefined;
}

export interface PartySubject {
  readonly kind: "person" | "agent";
  readonly person?: string;
  readonly session?: string;
}

export interface FileSubject {
  readonly machine: string;
  readonly path: string;
}

export interface SkillSubject {
  readonly name: string;
}

export interface AgentsFilesSwitches {
  readonly serverGlobal: boolean;
  readonly machineGlobal: boolean;
  readonly workingFolder: boolean;
}

export interface TwoSwitches {
  readonly user: boolean;
  readonly project: boolean;
}

export type PromptSourceKind = "user" | "project";
export type AgentsSourceKind = keyof AgentsFilesSwitches;

export interface AgentsFileEntry {
  readonly path: string;
  readonly source: AgentsSourceKind;
}

export interface SkillEntry {
  readonly name: string;
  readonly description: string;
  readonly path: string;
  readonly source: PromptSourceKind;
  readonly disableModelInvocation?: boolean;
}

export interface SkippedSkillEntry {
  readonly path: string;
  readonly source: PromptSourceKind;
}

export interface TemplateEntry {
  readonly name: string;
  readonly description: string;
  readonly argumentHint?: string;
  readonly path: string;
  readonly source: PromptSourceKind;
}

export interface PromptContextData {
  readonly dir?: string;
  readonly agentsFiles: readonly AgentsFileEntry[];
  readonly skills: readonly SkillEntry[];
  readonly skippedSkills?: readonly SkippedSkillEntry[];
  readonly skippedSkillCount?: number;
  readonly templates: readonly TemplateEntry[];
  /** Files of a folder that is not trusted, which the agent does not load. */
  readonly untrusted?: { readonly skills: readonly string[]; readonly templates: readonly string[] };
  readonly lockedSwitches?: Partial<Record<AgentsSourceKind | PromptSourceKind, boolean>>;
  readonly lockReason?: string;
}

export interface WorkspacePromptSourcesResponse {
  readonly cwd: string;
  readonly agentsFiles: ReadonlyArray<{ readonly name: string; readonly path: string; readonly source: string; readonly bytes: number }>;
  readonly skills: ReadonlyArray<{ readonly name: string; readonly description: string; readonly path: string; readonly source: string; readonly disableModelInvocation?: boolean }>;
  readonly templates: ReadonlyArray<{ readonly name: string; readonly description?: string; readonly argumentHint?: string; readonly path: string; readonly source: string }>;
  readonly counts: Readonly<Record<string, number>>;
}

export interface PreferencesDocResponse {
  readonly version: number;
  readonly theme: "system" | "light" | "dark";
  readonly density: "comfortable" | "compact";
  readonly locale: "en" | "de" | "system";
  readonly notifications: {
    readonly desktop: boolean;
    readonly sound: boolean;
    readonly onComplete: boolean;
    readonly onApproval: boolean;
    readonly onError: boolean;
  };
  readonly updatedAt?: string;
}

export type PlaceLocation =
  | { readonly kind: "reading" }
  | { readonly kind: "nowhere" }
  | { readonly kind: "denied" }
  | { readonly kind: "at"; readonly machine: string; readonly folder: string };

export interface PeopleRow {
  readonly party: { readonly kind: "person" | "agent"; readonly person?: string; readonly session?: string };
  readonly name: string;
}

export interface ShellLike {
  getState(): Record<string, any>;
  setState?(patch: Record<string, any>): void;
  subscribe?(fn: (state: any) => void): () => void;
  t?(key: string, ...args: any[]): string;
  pluginAssetUrl?(pkg: string, rel: string): string;
  apiFetch?<T = any>(path: string, opts?: RequestInit): Promise<T>;
  fetchResponse?(path: string, opts?: RequestInit): Promise<Response>;
  uploadAttachment?(file: File, opts?: { onProgress?: (pct: number) => void }): Promise<{ id: string; name: string; path: string; mime: string; size: number; createdAt: string }>;
  selectFile?(relPath: string): Promise<void>;
  getPromptSources?(cwd?: string): Promise<any>;
}

// ---------------------------------------------------------------------------
// Formatting & Classification
// ---------------------------------------------------------------------------

const SIZE_UNITS = ["B", "KB", "MB", "GB", "TB"] as const;
const SIZE_FORMAT = new Intl.NumberFormat(undefined, { maximumFractionDigits: 1 });

export function formatSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return "0 B";
  let unit = 0;
  let value = bytes;
  while (value >= 1000 && unit < SIZE_UNITS.length - 1) {
    value /= 1000;
    unit++;
  }
  return `${SIZE_FORMAT.format(value)} ${SIZE_UNITS[unit]}`;
}

export function extensionOf(name: string): string | undefined {
  const base = name.slice(name.lastIndexOf("/") + 1);
  const dot = base.lastIndexOf(".");
  if (dot <= 0 || dot + 1 >= base.length) return undefined;
  return base.slice(dot + 1).toLowerCase();
}

export const IMAGE_EXTENSIONS = ["png", "jpg", "jpeg", "gif", "webp", "avif", "bmp", "ico"] as const;
export const AUDIO_EXTENSIONS = ["mp3", "m4a", "aac", "wav", "flac", "ogg", "oga", "opus"] as const;
export const VIDEO_EXTENSIONS = ["mp4", "m4v", "mov", "webm", "ogv"] as const;
export const PAGE_EXTENSIONS = ["html", "htm"] as const;
export const PDF_EXTENSIONS = ["pdf"] as const;

export function folderOf(path: string): string {
  const slash = path.lastIndexOf("/");
  if (slash <= 0) return path.startsWith("/") ? "/" : ".";
  return path.slice(0, slash);
}

/** Whether `path` is a full one (`/a`, `C:/a`), not one below a workspace's folder. */
export const isFullPath = (path: string): boolean => /^(?:[A-Za-z]:)?\//.test(path);

/** `path` as named below `folder` (`.` for the folder itself), unchanged when it isn't in it. */
export function pathWithin(folder: string, path: string): string {
  if (!folder || path === folder) return folder ? "." : path;
  const lead = folder.endsWith("/") ? folder : `${folder}/`;
  return path.startsWith(lead) ? path.slice(lead.length) : path;
}

export function baseNameOf(path: string): string {
  const slash = path.lastIndexOf("/");
  return slash < 0 ? path : path.slice(slash + 1);
}

// ---------------------------------------------------------------------------
// Safe URL validation (strict CSP hygiene)
// ---------------------------------------------------------------------------

export function isSafeMediaOrLinkUrl(raw: string, allowBlob = false): boolean {
  const rawStr = String(raw ?? "");
  // Reject ASCII control characters (CR/LF/NUL/tabs/etc.) and backslashes before trimming/URL normalization.
  if (/[\u0000-\u001f\u007f\\]/.test(rawStr)) return false;
  const trimmed = rawStr.trim();
  if (!trimmed) return false;
  if (trimmed.startsWith("/")) {
    if (trimmed.startsWith("//") || trimmed.startsWith("/\\")) return false;
    try {
      const parsed = new URL(trimmed, "https://pig-roam.invalid");
      return parsed.origin === "https://pig-roam.invalid";
    } catch {
      return false;
    }
  }
  const lower = trimmed.toLowerCase();
  if (allowBlob && lower.startsWith("blob:")) {
    // Allow only blob: backed by http(s) or opaque null origin, never javascript:/data:/vbscript:.
    return /^blob:(?:https?:\/\/[^/\s\\]+|null)\/[^\s\\]*$/i.test(trimmed);
  }
  try {
    if (lower.startsWith("http://") || lower.startsWith("https://")) {
      const parsed = new URL(trimmed);
      return parsed.protocol === "http:" || parsed.protocol === "https:";
    }
    return false;
  } catch {
    return false;
  }
}

export function isAuthOrForbiddenError(err: unknown): boolean {
  if (!err || typeof err !== "object") return false;
  const status = (err as { status?: number }).status;
  if (status === 400 || status === 401 || status === 403) return true;
  const msg = err instanceof Error ? err.message : String((err as { message?: unknown }).message ?? "");
  return /\b(400|401|403|unauthorized|forbidden|not accessible|escapes workspace|\.git)\b/i.test(msg);
}

export function workspaceDownloadUrl(relPath: string, cwd?: string): string {
  const params = new URLSearchParams();
  params.set("path", relPath);
  if (cwd) params.set("cwd", cwd);
  return `/api/workspace/file/download?${params.toString()}`;
}

export function errorTextOf(error: unknown): string {
  if (error instanceof Error && error.message) return error.message;
  if (typeof error === "string" && error) return error;
  return "Unexpected error";
}

// ---------------------------------------------------------------------------
// Ranking, filtering & `offered` (mirrors upstream mentions & prompt/offered.ts)
// ---------------------------------------------------------------------------

export function matchesWords(text: string, query: string): boolean {
  const lower = text.toLowerCase();
  const words = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  return words.every((w) => lower.includes(w));
}

export function rankLabel(query: string, label: string): number {
  const q = query.trim().toLowerCase();
  const l = label.toLowerCase();
  if (!q) return 1;
  if (!l) return 0;
  if (l === q) return 100;
  if (l.startsWith(q)) return 85;
  const wordIdx = l.search(new RegExp(`(?:^|[\\s/_.-])${escapeRegex(q)}`));
  if (wordIdx >= 0) return 70;
  if (l.includes(q)) return 55;
  // Ordered subsequence fallback (scores below DESCRIPTION_MIN = 50)
  let qi = 0;
  for (let li = 0; li < l.length && qi < q.length; li++) {
    if (l[li] === q[qi]) qi++;
  }
  return qi === q.length ? 20 : 0;
}

function escapeRegex(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

export function offered<E extends { readonly name: string; readonly path: string; readonly source: PromptSourceKind }>(
  entries: readonly E[],
  switches: TwoSwitches,
): { readonly offered: readonly E[]; readonly taken: readonly { readonly path: string; readonly source: PromptSourceKind; readonly by: string }[] } {
  const kept: E[] = [];
  const taken: { readonly path: string; readonly source: PromptSourceKind; readonly by: string }[] = [];
  const named = new Map<string, string>();
  for (const entry of entries) {
    if (!switches[entry.source]) continue;
    const by = named.get(entry.name);
    if (by === undefined) {
      named.set(entry.name, entry.path);
      kept.push(entry);
    } else {
      taken.push({ path: entry.path, source: entry.source, by });
    }
  }
  return { offered: kept, taken };
}

const DESCRIPTION_MIN = 50;
const ITEMS_MAX = 20;

export function matchingSkills(
  skills: readonly SkillEntry[],
  switches: TwoSwitches,
  query: string,
): readonly MentionItem<SkillSubject>[] {
  const list = offered(skills, switches).offered;
  const items: MentionItem<SkillSubject>[] = [];
  for (let at = 0; at < list.length; at++) {
    const entry = list[at];
    const byDesc = rankLabel(query, entry.description || "");
    const score = Math.max(rankLabel(query, entry.name), byDesc >= DESCRIPTION_MIN ? byDesc : 0);
    if (score > 0) {
      items.push({
        key: `skill:${entry.name}`,
        type: "skill",
        label: entry.name,
        hint: entry.description,
        subject: { name: entry.name },
        iconKind: "skill",
        score: score - at / 1000,
      });
    }
  }
  return items.sort((a, b) => b.score - a.score).slice(0, ITEMS_MAX);
}

export interface TemplateCompletionItem {
  readonly key: string;
  readonly label: string;
  readonly insert: string;
  readonly hint: string;
  readonly score: number;
  readonly path: string;
}

export function matchingTemplates(
  templates: readonly TemplateEntry[],
  switches: TwoSwitches,
  query: string,
): readonly TemplateCompletionItem[] {
  const list = offered(templates, switches).offered;
  const items: TemplateCompletionItem[] = [];
  for (let at = 0; at < list.length; at++) {
    const entry = list[at];
    const byDesc = rankLabel(query, entry.description || "");
    const score = Math.max(rankLabel(query, entry.name), byDesc >= DESCRIPTION_MIN ? byDesc : 0);
    if (score > 0) {
      items.push({
        key: entry.name,
        label: entry.name,
        insert: `/${entry.name} `,
        hint: entry.argumentHint ? `${entry.argumentHint} · ${entry.description || ""}` : entry.description || "",
        score: score - at / 1000,
        path: entry.path,
      });
    }
  }
  return items.sort((a, b) => b.score - a.score).slice(0, ITEMS_MAX);
}

export function isPathQuery(query: string): boolean {
  return query.startsWith("/") || query.startsWith("~/") || query.startsWith("../") || query.includes("/");
}

// ---------------------------------------------------------------------------
// CSP-strict DOM builders
// ---------------------------------------------------------------------------

export function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className?: string,
  text?: string,
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

export function btn(label: string, className: string, onClick: (ev: Event) => void): HTMLButtonElement {
  const b = el("button", className, label);
  b.type = "button";
  b.addEventListener("click", onClick);
  return b;
}

/** Makes `children` the children of `parent`; a node already in its place stays there, its focus and scroll with it. */
export function replaceAll(parent: HTMLElement, ...children: Array<Node | null | undefined | false>): void {
  const nodes = children.filter(Boolean) as Node[];
  const wanted = new Set(nodes);
  const now = Array.from(parent.childNodes);
  if (typeof parent.insertBefore !== "function" || !now.some((n) => wanted.has(n))) {
    parent.replaceChildren(...nodes);
    return;
  }
  for (const n of now) if (!wanted.has(n)) parent.removeChild(n);
  // `left` are the nodes still in the page's order; a node wanted here that stands further down moves up.
  const left = now.filter((n) => wanted.has(n));
  const placed = new Set<Node>();
  let at = 0;
  for (const node of nodes) {
    while (at < left.length && placed.has(left[at]!)) at += 1;
    if (left[at] === node) at += 1;
    else {
      parent.insertBefore(node, left[at] ?? null);
      placed.add(node);
    }
  }
}
