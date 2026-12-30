// Typed API adapter for @pig-roam/gui-docs-canvas.
// Every route verified against internal/server/*.go:
// - GET /api/files/index?dir=.           (slice6_api.go:234)
// - GET /api/workspace/file?path=<rel>   (server.go:1048)
// - GET /api/skills                      (shell_api_batch.go:720)
// - GET /api/workspace/recent            (server.go:933)

import {
  type FilePreviewResponse,
  type FilesIndexResponse,
  normalizeRelativePath,
  type ShellLike,
  type SkillsResponse,
  type WorkspaceRecentResponse,
} from "./types.ts";

export interface DocsCanvasApi {
  indexFiles(query?: string): Promise<FilesIndexResponse>;
  readWorkspaceFile(relPath: string): Promise<FilePreviewResponse>;
  listSkills(): Promise<SkillsResponse>;
  listRecentWorkspaces(): Promise<WorkspaceRecentResponse>;
}

export function createDocsCanvasApi(shell: ShellLike): DocsCanvasApi {
  const cwd = shell.getState().cwd;
  // The folder of the open chat, which the server otherwise takes to be its own.
  const scoped = (params = new URLSearchParams()) => {
    if (cwd) params.set("cwd", cwd);
    return params;
  };
  const call = async <T>(path: string, opts?: RequestInit): Promise<T> => {
    if (!shell.apiFetch) {
      throw new Error("PiG Roam API client unavailable.");
    }
    return shell.apiFetch<T>(path, opts);
  };

  return {
    indexFiles(query = "") {
      const params = new URLSearchParams();
      params.set("dir", ".");
      const q = query.trim();
      if (q) {
        params.set("q", q.slice(0, 200));
      }
      return call<FilesIndexResponse>(`/api/files/index?${scoped(params)}`);
    },

    readWorkspaceFile(relPath: string) {
      const safeRel = normalizeRelativePath(relPath);
      if (!safeRel) {
        return Promise.reject(new Error("Invalid relative document path."));
      }
      const params = new URLSearchParams();
      params.set("path", safeRel);
      return call<FilePreviewResponse>(`/api/workspace/file?${scoped(params)}`);
    },

    listSkills() {
      return call<SkillsResponse>(cwd ? `/api/skills?${scoped()}` : "/api/skills");
    },

    listRecentWorkspaces() {
      return call<WorkspaceRecentResponse>("/api/workspace/recent");
    },
  };
}
