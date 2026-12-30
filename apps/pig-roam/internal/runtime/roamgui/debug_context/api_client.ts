// Typed API adapter for @pig-roam/gui-debug-context.
// Every route and response shape matches internal/server/*.go:
// - GET /api/runs                     (shell_api_batch.go:336)
// - GET /api/workers                  (server.go:1523)
// - GET /api/system/resources         (shell_api_batch.go:1168)
// - GET /api/logs                     (shell_api_batch.go:243)
// - GET /api/session/permissions      (shell_api.go:192)
// - GET /api/workspace/prompt-sources (prompt_sources_preferences.go:333)
// - GET /api/models                   (server.go:809)
// - GET /api/tools                    (server.go:2076)

import type {
  LogsResponse,
  ModelsResponse,
  RunsResponse,
  SessionPermissions,
  ShellLike,
  SystemResources,
  ToolsPolicy,
  ToolsResponse,
  WorkerStatus,
  WorkspacePromptSources,
} from "./types.ts";

export interface DebugContextApi {
  fetchRuns(): Promise<RunsResponse>;
  fetchWorkers(): Promise<WorkerStatus>;
  fetchSystemResources(): Promise<SystemResources>;
  fetchLogs(opts?: { limit?: number; level?: string }): Promise<LogsResponse>;
  fetchSessionPermissions(): Promise<SessionPermissions>;
  fetchPromptSources(cwd?: string): Promise<WorkspacePromptSources>;
  fetchModels(): Promise<ModelsResponse>;
  fetchToolsPolicy(): Promise<ToolsPolicy>;
}

const DEFAULT_TOOLS_POLICY: ToolsPolicy = {
  read: false,
  write: false,
  edit: false,
  bash: false,
  mcp: false,
};

export function createDebugContextApi(shell: ShellLike): DebugContextApi {
  const call = async <T>(path: string, opts?: RequestInit): Promise<T> => {
    if (!shell.apiFetch) {
      throw new Error("PiG Roam API client unavailable");
    }
    return shell.apiFetch<T>(path, opts);
  };

  return {
    async fetchRuns() {
      const res = await call<Partial<RunsResponse>>("/api/runs");
      const runs = Array.isArray(res?.runs) ? res.runs : [];
      const backgroundJobs = Array.isArray(res?.backgroundJobs) ? res.backgroundJobs : runs;
      const activeCount = typeof res?.activeCount === "number" ? res.activeCount : runs.filter((r) => r.status === "running").length;
      return { runs, backgroundJobs, activeCount };
    },

    async fetchWorkers() {
      const res = await call<Partial<WorkerStatus>>("/api/workers");
      return {
        enabled: Boolean(res?.enabled),
        kinds: Array.isArray(res?.kinds) ? res.kinds : [],
        activeWorkers: typeof res?.activeWorkers === "number" ? res.activeWorkers : 0,
        idleMs: typeof res?.idleMs === "number" ? res.idleMs : 0,
      };
    },

    async fetchSystemResources() {
      const res = await call<Partial<SystemResources>>("/api/system/resources");
      return {
        goos: typeof res?.goos === "string" ? res.goos : "unknown",
        goarch: typeof res?.goarch === "string" ? res.goarch : "unknown",
        numCPU: typeof res?.numCPU === "number" ? res.numCPU : 0,
        goroutines: typeof res?.goroutines === "number" ? res.goroutines : 0,
        memAllocBytes: typeof res?.memAllocBytes === "number" ? res.memAllocBytes : 0,
        memSysBytes: typeof res?.memSysBytes === "number" ? res.memSysBytes : 0,
        uptimeMs: typeof res?.uptimeMs === "number" ? res.uptimeMs : 0,
        activeRuns: typeof res?.activeRuns === "number" ? res.activeRuns : 0,
        activeTerminals: typeof res?.activeTerminals === "number" ? res.activeTerminals : 0,
        diskFreeBytes: typeof res?.diskFreeBytes === "number" ? res.diskFreeBytes : undefined,
        diskTotalBytes: typeof res?.diskTotalBytes === "number" ? res.diskTotalBytes : undefined,
      };
    },

    async fetchLogs(opts = {}) {
      const params = new URLSearchParams();
      if (typeof opts.limit === "number" && Number.isFinite(opts.limit) && opts.limit > 0) {
        params.set("limit", String(Math.floor(opts.limit)));
      }
      const lvl = (opts.level || "").trim().toLowerCase();
      if (lvl && lvl !== "all") {
        params.set("level", lvl);
      }
      const qs = params.toString();
      const res = await call<Partial<LogsResponse>>(qs ? `/api/logs?${qs}` : "/api/logs");
      const logs = Array.isArray(res?.logs) ? res.logs : [];
      return {
        logs,
        count: typeof res?.count === "number" ? res.count : logs.length,
      };
    },

    async fetchSessionPermissions() {
      const res = await call<Partial<SessionPermissions>>("/api/session/permissions");
      const canSend = Boolean(res?.canSend);
      return {
        ok: res?.ok !== false,
        canSend,
        readOnly: typeof res?.readOnly === "boolean" ? res.readOnly : !canSend,
        isOwner: typeof res?.isOwner === "boolean" ? res.isOwner : canSend,
        person: typeof res?.person === "string" && res.person.trim() ? res.person.trim() : undefined,
      };
    },

    async fetchPromptSources(cwd) {
      const params = new URLSearchParams();
      const cleanCwd = (cwd || "").trim();
      if (cleanCwd) params.set("cwd", cleanCwd);
      const qs = params.toString();
      const res = await call<Partial<WorkspacePromptSources>>(
        qs ? `/api/workspace/prompt-sources?${qs}` : "/api/workspace/prompt-sources",
      );
      const agentsFiles = Array.isArray(res?.agentsFiles) ? res.agentsFiles : [];
      const skills = Array.isArray(res?.skills) ? res.skills : [];
      const templates = Array.isArray(res?.templates) ? res.templates : [];
      const counts =
        res?.counts && typeof res.counts === "object"
          ? res.counts
          : {
              agentsFiles: agentsFiles.length,
              skills: skills.length,
              templates: templates.length,
            };
      return {
        cwd: typeof res?.cwd === "string" ? res.cwd : cleanCwd,
        agentsFiles,
        skills,
        templates,
        counts,
      };
    },

    async fetchModels() {
      const res = await call<Partial<ModelsResponse>>("/api/models");
      const models = Array.isArray(res?.models) ? res.models : [];
      return {
        models,
        count: typeof res?.count === "number" ? res.count : models.length,
        defaultModel: typeof res?.defaultModel === "string" ? res.defaultModel : "",
      };
    },

    async fetchToolsPolicy() {
      const res = await call<Partial<ToolsResponse>>("/api/tools");
      const ticks = res?.ticks;
      if (!ticks || typeof ticks !== "object") {
        return { ...DEFAULT_TOOLS_POLICY };
      }
      return {
        read: Boolean(ticks.read),
        write: Boolean(ticks.write),
        edit: Boolean(ticks.edit),
        bash: Boolean(ticks.bash),
        mcp: Boolean(ticks.mcp),
      };
    },
  };
}
