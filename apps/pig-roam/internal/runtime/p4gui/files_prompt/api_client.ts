// Server API adapter bridging PiGRoamShell.apiFetch/fetchResponse to FilesClient, Mentions, and Prompt APIs.
// Verified endpoints against internal/server/{server,files_download,slice6_api,slice7_api}.go:
// - GET /api/workspace/files -> { cwd, files: string[], count }
// - GET /api/workspace/file -> { path, content, size, truncated, binary } (400/403/404)
// - GET/HEAD /api/workspace/file/download -> attachment bytes with inert MIME + nosniff + sandbox CSP
// - GET /api/files/index -> { cwd, dir, query, files: FilesFoundEntry[], partial }
// - GET /api/files/complete -> { cwd, dir, prefix, entries: FilesCompletedEntry[], partial }
// - GET /api/files/viewer-pick -> { cwd, path, classification, downloadMime, isPage, viewers }
// - GET/POST /api/mentions/complete -> { query, trigger, items: SourceItem[], count }
// - GET/POST /api/mentions/expand -> { text, mentions: ExpandedMention[], tokens: MentionToken[] }
// - GET /api/p4/prompt/context -> { plugin, dir, headingKey, agentsFiles, skills, skippedSkills, templates }
// - POST /api/p4/prompt/template-fill -> { plugin, template, description, argumentHint, text, spans }
// - GET /api/workspace/prompt-sources -> { cwd, agentsFiles, skills, templates, counts }
// - GET/PUT /api/preferences -> { version, theme, density, locale, notifications, updatedAt? }

import type {
  AgentsFilesSwitches,
  FileEntry,
  FilesClient,
  FilesCursor,
  FilesPage,
  MentionItem,
  PreferencesDocResponse,
  PromptContextData,
  ShellLike,
  TwoSwitches,
  WorkspacePromptSourcesResponse,
} from "./types.ts";
import { baseNameOf, isAuthOrForbiddenError, workspaceDownloadUrl } from "./types.ts";

export interface PlacedMentionPayload {
  readonly type: string;
  readonly subject: unknown;
  readonly label: string;
  readonly at: number;
  readonly end: number;
}

export interface ServerViewerPickResponse {
  readonly cwd: string;
  readonly path: string;
  readonly classification: {
    readonly kind: string;
    readonly mime: string;
    readonly ext?: string;
  };
  readonly downloadMime: string;
  readonly isPage: boolean;
  readonly viewers: ReadonlyArray<{
    readonly viewer: string;
    readonly title?: { readonly namespace?: string; readonly key?: string };
    readonly extensions?: readonly string[];
    readonly holds?: string;
  }>;
}

const SERVER_TO_LOCAL_VIEWER_ID: Readonly<Record<string, string>> = {
  picture: "pi.files.picture",
  media: "pi.files.sound",
  pdf: "pi.files.pdf",
  page: "pi.files.page",
  text: "pi.files.text",
};

export function normalizeServerViewerId(serverId: string): string {
  return SERVER_TO_LOCAL_VIEWER_ID[serverId] ?? serverId;
}

function joinDirPath(dir: string | undefined, name: string): string {
  if (!dir || dir === ".") return name;
  const cleanDir = dir.replace(/\/+$/, "");
  const cleanName = name.replace(/^\/+/, "");
  return cleanDir ? `${cleanDir}/${cleanName}` : cleanName;
}

export function createShellFilesClient(shell: ShellLike, cwdOverride?: string): FilesClient {
  const cwd = () => cwdOverride || shell.getState?.()?.cwd || "";

  const api = async <T = any>(path: string, opts?: RequestInit): Promise<T> => {
    if (shell.apiFetch) return shell.apiFetch<T>(path, opts);
    throw new Error("API client unavailable");
  };

  const toEntry = (raw: any, parentDir?: string): FileEntry => {
    const rawName = raw?.name ? String(raw.name) : "";
    const rawPath = raw?.path ? String(raw.path) : "";
    const p = rawPath || (parentDir ? joinDirPath(parentDir, rawName) : rawName);
    const name = rawName || baseNameOf(p);
    const kind =
      raw?.isDir || raw?.kind === "directory" || raw?.kind === "dir"
        ? "directory"
        : raw?.kind === "symlink"
          ? "symlink"
          : "file";
    return { name, path: p, kind, size: Number(raw?.size ?? 0) };
  };

  const relativizeDir = (rawDir?: string): string => {
    const clean = String(rawDir ?? "").trim();
    if (!clean || clean === ".") return "";
    const root = cwd().replace(/\/+$/, "");
    if (root && (clean === root || clean === `${root}/`)) return "";
    if (root && clean.startsWith(`${root}/`)) {
      return clean.slice(root.length + 1).replace(/^\/+/, "");
    }
    return clean;
  };

  const listDir = async (dir: string, _after?: FilesCursor, signal?: AbortSignal): Promise<FilesPage> => {
    const rel = relativizeDir(dir);
    const params = new URLSearchParams();
    if (cwd()) params.set("cwd", cwd());
    if (rel) params.set("dir", rel);
    try {
      const res = await api<any>(`/api/files/index?${params.toString()}`, { signal });
      const entries = Array.isArray(res?.files) ? res.files.map((f: any) => toEntry(f)) : [];
      return { entries };
    } catch (err) {
      if (isAuthOrForbiddenError(err) || rel) {
        throw err;
      }
      const fallback = await api<any>(`/api/workspace/files${cwd() ? `?cwd=${encodeURIComponent(cwd())}` : ""}`, { signal });
      const rawFiles: any[] = Array.isArray(fallback?.files) ? fallback.files : [];
      const entries = rawFiles.map((f) =>
        typeof f === "string" ? { name: baseNameOf(f), path: f, kind: "file" as const, size: 0 } : toEntry(f),
      );
      return { entries };
    }
  };

  return {
    async home() {
      return cwd() || ".";
    },
    async info(path, signal) {
      const params = new URLSearchParams({ path });
      if (cwd()) params.set("cwd", cwd());
      const picked = await api<ServerViewerPickResponse>(`/api/files/viewer-pick?${params.toString()}`, { signal });
      const resolvedPath = String(picked?.path || path);
      return {
        name: baseNameOf(resolvedPath),
        path: resolvedPath,
        kind: picked?.classification?.kind === "directory" ? "directory" : "file",
        size: Number((picked as { size?: number })?.size ?? 0),
      };
    },
    entries: listDir,
    async read(path, signal) {
      const params = new URLSearchParams({ path });
      if (cwd()) params.set("cwd", cwd());
      const preview = await api<{
        path?: string;
        content?: string;
        size?: number;
        truncated?: boolean;
        binary?: boolean;
      }>(`/api/workspace/file?${params.toString()}`, { signal });
      if (preview?.binary) return { kind: "binary" };
      return { kind: "text", text: String(preview?.content ?? "") };
    },
    async downloadUrl(path) {
      return workspaceDownloadUrl(path, cwd() || undefined);
    },
    async pageUrl(path) {
      return workspaceDownloadUrl(path, cwd() || undefined);
    },
    async search(query, dir, signal) {
      const rel = relativizeDir(dir);
      const params = new URLSearchParams();
      if (cwd()) params.set("cwd", cwd());
      if (rel) params.set("dir", rel);
      if (query) params.set("q", query);
      const res = await api<any>(`/api/files/index?${params.toString()}`, { signal });
      return Array.isArray(res?.files) ? res.files.map((f: any) => toEntry(f)) : [];
    },
    async complete(prefix, dir, signal) {
      const rel = relativizeDir(dir);
      const params = new URLSearchParams();
      if (cwd()) params.set("cwd", cwd());
      if (rel) params.set("dir", rel);
      if (prefix) params.set("prefix", prefix);
      const res = await api<any>(`/api/files/complete?${params.toString()}`, { signal });
      const effectiveDir = typeof res?.dir === "string" ? res.dir : dir;
      return Array.isArray(res?.entries) ? res.entries.map((e: any) => toEntry(e, effectiveDir)) : [];
    },
    async upload(file, _folder, onProgress) {
      if (!shell.uploadAttachment) throw new Error("Upload unavailable");
      const res = await shell.uploadAttachment(file, {
        onProgress: (pct) => onProgress(Math.round(((file.size || 100) * pct) / 100), file.size || 100),
      });
      return { path: res.path };
    },
    async attach(file, onProgress) {
      if (!shell.uploadAttachment) throw new Error("Attach unavailable");
      const res = await shell.uploadAttachment(file, {
        onProgress: (pct) => onProgress(Math.round(((file.size || 100) * pct) / 100), file.size || 100),
      });
      return { path: res.path, name: res.name };
    },
  };
}

export async function fetchViewerPick(
  shell: ShellLike,
  path: string,
  cwdOverride?: string,
  signal?: AbortSignal,
): Promise<ServerViewerPickResponse> {
  if (!shell.apiFetch) throw new Error("API client unavailable");
  const cwd = cwdOverride || shell.getState?.()?.cwd || "";
  const params = new URLSearchParams({ path });
  if (cwd) params.set("cwd", cwd);
  const res = await shell.apiFetch<ServerViewerPickResponse>(`/api/files/viewer-pick?${params.toString()}`, { signal });
  return {
    cwd: String(res?.cwd ?? cwd),
    path: String(res?.path ?? path),
    classification: {
      kind: String(res?.classification?.kind ?? "text"),
      mime: String(res?.classification?.mime ?? "application/octet-stream"),
      ext: res?.classification?.ext ? String(res.classification.ext) : undefined,
    },
    downloadMime: String(res?.downloadMime ?? "application/octet-stream"),
    isPage: Boolean(res?.isPage),
    viewers: Array.isArray(res?.viewers) ? res.viewers : [],
  };
}

export async function fetchMentionCompletions(
  shell: ShellLike,
  query: string,
  cwdOverride?: string,
): Promise<readonly MentionItem[]> {
  if (!shell.apiFetch) return [];
  const cwd = cwdOverride || shell.getState?.()?.cwd || "";
  const params = new URLSearchParams();
  if (cwd) params.set("cwd", cwd);
  if (query) params.set("q", query);
  const res = await shell.apiFetch<any>(`/api/mentions/complete?${params.toString()}`);
  const items: any[] = Array.isArray(res?.items) ? res.items : [];
  return items.map((it, idx) => {
    const hint = it?.hint ? String(it.hint) : undefined;
    const label = String(it?.label ?? it?.typed ?? "");
    const subject = it?.subject ?? {};
    const iconKind: MentionItem["iconKind"] =
      hint === "party"
        ? subject?.kind === "agent"
          ? "agent"
          : "person"
        : hint === "skill"
          ? "skill"
          : label.endsWith("/")
            ? "folder"
            : "file";
    return {
      key: String(it?.key ?? `item:${idx}`),
      type: hint ?? "file",
      label,
      typed: it?.typed ? String(it.typed) : undefined,
      hint,
      subject,
      iconKind,
      score: Number(it?.score ?? 1),
    };
  });
}

export async function expandMentionsText(
  shell: ShellLike,
  text: string,
  cwdOverride?: string,
  mentions: readonly PlacedMentionPayload[] = [],
): Promise<{ readonly text: string; readonly mentions: readonly any[]; readonly tokens: readonly any[] }> {
  if (!shell.apiFetch) return { text, mentions: [], tokens: [] };
  const cwd = cwdOverride || shell.getState?.()?.cwd || "";
  const res = await shell.apiFetch<any>("/api/mentions/expand", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ text, mentions, cwd: cwd || undefined }),
  });
  return {
    text: String(res?.text ?? text),
    mentions: Array.isArray(res?.mentions) ? res.mentions : [],
    tokens: Array.isArray(res?.tokens) ? res.tokens : [],
  };
}

export async function fetchPromptContext(shell: ShellLike, cwdOverride?: string): Promise<PromptContextData> {
  if (!shell.apiFetch) return { agentsFiles: [], skills: [], templates: [] };
  const cwd = cwdOverride || shell.getState?.()?.cwd || "";
  const params = new URLSearchParams();
  if (cwd) params.set("cwd", cwd);
  const res = await shell.apiFetch<any>(`/api/p4/prompt/context?${params.toString()}`);
  return {
    dir: res?.dir ? String(res.dir) : undefined,
    agentsFiles: Array.isArray(res?.agentsFiles) ? res.agentsFiles : [],
    skills: Array.isArray(res?.skills) ? res.skills : [],
    skippedSkillCount: Number(res?.skippedSkills ?? 0),
    templates: Array.isArray(res?.templates) ? res.templates : [],
  };
}

export async function fillPromptTemplate(
  shell: ShellLike,
  templatePath: string,
  args = "",
  cwdOverride?: string,
): Promise<{ readonly text: string }> {
  if (!shell.apiFetch) return { text: "" };
  const cwd = cwdOverride || shell.getState?.()?.cwd || "";
  const res = await shell.apiFetch<any>("/api/p4/prompt/template-fill", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ cwd: cwd || undefined, template: templatePath, args }),
  });
  return { text: String(res?.text ?? "") };
}

export async function fetchWorkspacePromptSources(
  shell: ShellLike,
  cwdOverride?: string,
): Promise<WorkspacePromptSourcesResponse> {
  if (!shell.apiFetch) throw new Error("API client unavailable");
  const cwd = cwdOverride || shell.getState?.()?.cwd || "";
  const params = new URLSearchParams();
  if (cwd) params.set("cwd", cwd);
  const qs = params.toString();
  const res = await shell.apiFetch<WorkspacePromptSourcesResponse>(
    `/api/workspace/prompt-sources${qs ? `?${qs}` : ""}`,
  );
  return {
    cwd: String(res?.cwd ?? cwd),
    agentsFiles: Array.isArray(res?.agentsFiles) ? res.agentsFiles : [],
    skills: Array.isArray(res?.skills) ? res.skills : [],
    templates: Array.isArray(res?.templates) ? res.templates : [],
    counts: res?.counts && typeof res.counts === "object" ? res.counts : {},
  };
}

export interface PromptSettingsDoc {
  readonly scope: string;
  readonly cwd: string;
  readonly instructions: string;
  readonly agentsFiles: AgentsFilesSwitches;
  readonly skills: TwoSwitches;
  readonly templates: TwoSwitches;
  readonly updatedAt?: string;
}

export async function fetchPromptSettings(shell: ShellLike, cwdOverride?: string): Promise<PromptSettingsDoc> {
  if (!shell.apiFetch) {
    return {
      scope: "global",
      cwd: cwdOverride || "",
      instructions: String(shell.getState?.()?.instructions ?? ""),
      agentsFiles: { serverGlobal: true, machineGlobal: true, workingFolder: true },
      skills: { user: true, project: true },
      templates: { user: true, project: true },
    };
  }
  const cwd = cwdOverride || shell.getState?.()?.cwd || "";
  const qs = cwd ? `?cwd=${encodeURIComponent(cwd)}` : "";
  const res = await shell.apiFetch<any>(`/api/roam/prompt/settings${qs}`);
  return {
    scope: String(res?.scope ?? "global"),
    cwd: String(res?.cwd ?? cwd),
    instructions: String(res?.instructions ?? ""),
    agentsFiles: {
      serverGlobal: res?.agentsFiles?.serverGlobal !== false,
      machineGlobal: res?.agentsFiles?.machineGlobal !== false,
      workingFolder: res?.agentsFiles?.workingFolder !== false,
    },
    skills: {
      user: res?.skills?.user !== false,
      project: res?.skills?.project !== false,
    },
    templates: {
      user: res?.templates?.user !== false,
      project: res?.templates?.project !== false,
    },
    ...(res?.updatedAt ? { updatedAt: String(res.updatedAt) } : {}),
  };
}

export async function savePromptSettings(
  shell: ShellLike,
  patch: Partial<{
    instructions: string;
    agentsFiles: AgentsFilesSwitches;
    skills: TwoSwitches;
    templates: TwoSwitches;
  }>,
  cwdOverride?: string,
): Promise<PromptSettingsDoc> {
  if (!shell.apiFetch) {
    throw new Error("API client unavailable");
  }
  const cwd = cwdOverride || shell.getState?.()?.cwd || "";
  const res = await shell.apiFetch<any>("/api/roam/prompt/settings", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ cwd: cwd || undefined, ...patch }),
  });
  return {
    scope: String(res?.scope ?? "global"),
    cwd: String(res?.cwd ?? cwd),
    instructions: String(res?.instructions ?? ""),
    agentsFiles: {
      serverGlobal: res?.agentsFiles?.serverGlobal !== false,
      machineGlobal: res?.agentsFiles?.machineGlobal !== false,
      workingFolder: res?.agentsFiles?.workingFolder !== false,
    },
    skills: {
      user: res?.skills?.user !== false,
      project: res?.skills?.project !== false,
    },
    templates: {
      user: res?.templates?.user !== false,
      project: res?.templates?.project !== false,
    },
    ...(res?.updatedAt ? { updatedAt: String(res.updatedAt) } : {}),
  };
}

export async function fetchPreferences(shell: ShellLike): Promise<PreferencesDocResponse> {
  if (!shell.apiFetch) throw new Error("API client unavailable");
  const res = await shell.apiFetch<PreferencesDocResponse>("/api/preferences");
  return {
    version: Number(res?.version ?? 1),
    theme: res?.theme === "light" || res?.theme === "dark" ? res.theme : "system",
    density: res?.density === "compact" ? "compact" : "comfortable",
    locale: res?.locale === "de" || res?.locale === "system" ? res.locale : "en",
    notifications: {
      desktop: Boolean(res?.notifications?.desktop),
      sound: Boolean(res?.notifications?.sound),
      onComplete: res?.notifications?.onComplete !== false,
      onApproval: res?.notifications?.onApproval !== false,
      onError: res?.notifications?.onError !== false,
    },
    ...(res?.updatedAt ? { updatedAt: String(res.updatedAt) } : {}),
  };
}
