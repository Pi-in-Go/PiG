// Typed API adapter for @pig-roam/gui-vcs-git.
// Every route and request/response shape verified against internal/server/*.go:
// - GET    /api/workspace/status        (server.go:1087)
// - GET    /api/workspace/diff          (server.go:1074)
// - GET    /api/workspace/git/log       (git_ops.go:308)
// - GET    /api/workspace/git/{stack,stamp,files,patch} (git_review.go)
// - POST   /api/workspace/git/stage     (git_ops.go:121)
// - POST   /api/workspace/git/unstage   (git_ops.go:158)
// - POST   /api/workspace/git/commit    (git_ops.go:207)
// - POST   /api/workspace/git/discard   (git_ops.go:255)
// - GET    /api/workspace/worktrees     (skin_extras.go:558)
// - POST   /api/workspace/worktrees     (skin_extras.go:573)
// - DELETE /api/workspace/worktrees     (skin_extras.go:628)

import {
  activeCwdOf,
  type ChangedFiles,
  type DiffResult,
  type FilePatch,
  type GitCommitResult,
  type GitLogResult,
  type GitMutationResult,
  type GitStatusResult,
  type RepositoryRead,
  type ShellLike,
  type VcsRange,
  type WorktreesResult,
} from "./types.ts";

export interface VcsGitApi {
  getStatus(cwd?: string): Promise<GitStatusResult>;
  getDiff(file?: string, cwd?: string): Promise<DiffResult>;
  /** The stack of the repository holding the folder, with the stamp of what it shows. */
  getStack(): Promise<RepositoryRead>;
  /** The stamp alone: another one says the stack, the files or a patch read before are out of date. */
  getStamp(): Promise<RepositoryRead>;
  getFiles(range: VcsRange, folder?: string): Promise<ChangedFiles>;
  getPatch(range: VcsRange, file: { path: string; previous?: string }, full: boolean): Promise<FilePatch>;
  getLog(limit?: number, cwd?: string): Promise<GitLogResult>;
  stage(path: string, cwd?: string): Promise<GitMutationResult>;
  unstage(path: string, cwd?: string): Promise<GitMutationResult>;
  commit(message: string, stageAll?: boolean, cwd?: string): Promise<GitCommitResult>;
  discard(path: string, cwd?: string): Promise<GitMutationResult>;
  listWorktrees(cwd?: string): Promise<WorktreesResult>;
  createWorktree(req: { path: string; branch?: string; base?: string; cwd?: string }): Promise<WorktreesResult>;
  removeWorktree(req: { path: string; force?: boolean; cwd?: string }): Promise<WorktreesResult>;
}

function jsonRequest(method: string, body: unknown): RequestInit {
  return {
    method,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  };
}

/** The git routes. `workspace` is the folder every request is of (none: the shell's as each request is made). */
export function createVcsGitApi(shell: ShellLike, workspace?: string): VcsGitApi {
  const call = async <T>(path: string, opts?: RequestInit): Promise<T> => {
    if (!shell.apiFetch) {
      throw new Error("PiG Roam API client unavailable");
    }
    return shell.apiFetch<T>(path, opts);
  };

  const resolveCwd = (cwd?: string): string => {
    if (typeof cwd === "string" && cwd.trim() !== "") return cwd.trim();
    return workspace ?? activeCwdOf(shell);
  };

  const query = (params: Record<string, string> = {}): string => {
    const target = resolveCwd();
    return String(new URLSearchParams({ ...(target ? { cwd: target } : {}), ...params }));
  };

  return {
    getStack: () => call<RepositoryRead>(`/api/workspace/git/stack?${query()}`),
    getStamp: () => call<RepositoryRead>(`/api/workspace/git/stamp?${query()}`),
    getFiles: ({ from, to }, folder) =>
      call<ChangedFiles>(`/api/workspace/git/files?${query({ from, to, ...(folder ? { folder } : {}) })}`),
    getPatch: ({ from, to }, { path, previous }, full) =>
      call<FilePatch>(`/api/workspace/git/patch?${query({ from, to, path, ...(previous ? { previous } : {}), ...(full ? { full: "true" } : {}) })}`),

    getStatus(cwd) {
      const params = new URLSearchParams();
      const target = resolveCwd(cwd);
      if (target) params.set("cwd", target);
      const qs = params.toString();
      return call<GitStatusResult>(qs ? `/api/workspace/status?${qs}` : "/api/workspace/status");
    },

    getDiff(file = "", cwd) {
      const params = new URLSearchParams();
      const target = resolveCwd(cwd);
      if (target) params.set("cwd", target);
      const cleanFile = file.trim();
      if (cleanFile) params.set("file", cleanFile);
      const qs = params.toString();
      return call<DiffResult>(qs ? `/api/workspace/diff?${qs}` : "/api/workspace/diff");
    },

    async getLog(limit = 15, cwd) {
      const clamped = Math.max(1, Math.min(50, Math.floor(limit || 15)));
      const params = new URLSearchParams();
      params.set("limit", String(clamped));
      const target = resolveCwd(cwd);
      if (target) params.set("cwd", target);
      const res = await call<GitLogResult>(`/api/workspace/git/log?${params.toString()}`);
      return {
        commits: Array.isArray(res?.commits) ? res.commits : [],
      };
    },

    stage(path, cwd) {
      return call<GitMutationResult>(
        "/api/workspace/git/stage",
        jsonRequest("POST", { path, cwd: resolveCwd(cwd) }),
      );
    },

    unstage(path, cwd) {
      return call<GitMutationResult>(
        "/api/workspace/git/unstage",
        jsonRequest("POST", { path, cwd: resolveCwd(cwd) }),
      );
    },

    commit(message, stageAll = false, cwd) {
      return call<GitCommitResult>(
        "/api/workspace/git/commit",
        jsonRequest("POST", { message, stageAll, cwd: resolveCwd(cwd) }),
      );
    },

    discard(path, cwd) {
      return call<GitMutationResult>(
        "/api/workspace/git/discard",
        jsonRequest("POST", { path, cwd: resolveCwd(cwd) }),
      );
    },

    async listWorktrees(cwd) {
      const params = new URLSearchParams();
      const target = resolveCwd(cwd);
      if (target) params.set("cwd", target);
      const qs = params.toString();
      const res = await call<WorktreesResult>(
        qs ? `/api/workspace/worktrees?${qs}` : "/api/workspace/worktrees",
      );
      return {
        cwd: res?.cwd,
        worktrees: Array.isArray(res?.worktrees) ? res.worktrees : [],
      };
    },

    async createWorktree(req) {
      const res = await call<WorktreesResult>(
        "/api/workspace/worktrees",
        jsonRequest("POST", {
          cwd: resolveCwd(req.cwd),
          path: req.path.trim(),
          branch: (req.branch || "").trim(),
          base: (req.base || "").trim(),
        }),
      );
      return {
        ok: res?.ok !== false,
        path: res?.path,
        worktrees: Array.isArray(res?.worktrees) ? res.worktrees : [],
      };
    },

    async removeWorktree(req) {
      const res = await call<WorktreesResult>(
        "/api/workspace/worktrees",
        jsonRequest("DELETE", {
          cwd: resolveCwd(req.cwd),
          path: req.path.trim(),
          force: Boolean(req.force),
        }),
      );
      return {
        ok: res?.ok !== false,
        worktrees: Array.isArray(res?.worktrees) ? res.worktrees : [],
      };
    },
  };
}
