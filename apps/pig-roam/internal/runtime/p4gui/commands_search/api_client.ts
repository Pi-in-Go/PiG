// Typed API adapter for @pig-roam/gui-commands-search.
// Verified server routes (internal/server/*.go):
// - GET /api/workspace/search?cwd=&q=&limit=      (server.go:1099)
// - GET /api/durable/conversations                (server.go:1540)
// - GET /api/coding/active-sessions?limit=&offset (parity_contracts.go:138)
// - GET /api/prefs                                (shell_api_batch.go:737)
// - GET /api/preferences                          (prompt_sources_preferences.go:454)

import type {
  ActiveSessionRow,
  DurableConversationSummary,
  NotificationPrefs,
  PreferencesDoc,
  ShellLike,
  WorkspaceSearchResponse,
} from "./types.ts";

export interface CommandsSearchApi {
  searchWorkspace(query: string, opts?: { cwd?: string; limit?: number; signal?: AbortSignal }): Promise<WorkspaceSearchResponse>;
  listDurableConversations(signal?: AbortSignal): Promise<readonly DurableConversationSummary[]>;
  listActiveSessions(limit?: number, signal?: AbortSignal): Promise<readonly ActiveSessionRow[]>;
  getPrefs(): Promise<NotificationPrefs>;
  getPreferences(): Promise<PreferencesDoc>;
}

export function createCommandsSearchApi(shell: ShellLike): CommandsSearchApi {
  const call = async <T>(path: string, opts?: RequestInit): Promise<T> => {
    if (!shell.apiFetch) {
      throw new Error("PiG Roam API client unavailable");
    }
    return shell.apiFetch<T>(path, opts);
  };

  return {
    async searchWorkspace(query, opts) {
      const params = new URLSearchParams();
      params.set("q", query.trim());
      if (opts?.cwd) params.set("cwd", opts.cwd);
      params.set("limit", String(opts?.limit ?? 50));
      const res = await call<Partial<WorkspaceSearchResponse>>(
        `/api/workspace/search?${params.toString()}`,
        { signal: opts?.signal },
      );
      return {
        cwd: typeof res?.cwd === "string" ? res.cwd : "",
        query: typeof res?.query === "string" ? res.query : query.trim(),
        matches: Array.isArray(res?.matches) ? res.matches : [],
      };
    },
    async listDurableConversations(signal) {
      const res = await call<{ conversations?: readonly DurableConversationSummary[] }>(
        "/api/durable/conversations",
        { signal },
      );
      return Array.isArray(res?.conversations) ? res.conversations : [];
    },
    async listActiveSessions(limit = 40, signal) {
      const params = new URLSearchParams();
      params.set("limit", String(Math.max(1, Math.min(100, limit))));
      const res = await call<{ rows?: readonly ActiveSessionRow[] }>(
        `/api/coding/active-sessions?${params.toString()}`,
        { signal },
      );
      return Array.isArray(res?.rows) ? res.rows : [];
    },
    async getPrefs() {
      const res = await call<NotificationPrefs>("/api/prefs");
      return res && typeof res === "object" ? res : {};
    },
    async getPreferences() {
      const res = await call<PreferencesDoc>("/api/preferences");
      return res && typeof res === "object" ? res : {};
    },
  };
}
