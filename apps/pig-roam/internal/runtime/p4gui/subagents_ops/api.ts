// Typed API client for @pig-roam/gui-subagents-ops.
// Every endpoint below is verified against internal/server/*.go.

import type {
  ApplyResult,
  ControlPluginsSnapshot,
  ControlToolsMeta,
  EnvironmentsLocalMeta,
  HarnessToolsMeta,
  HostBridgeSpecMeta,
  LocateResult,
  MySignInsPage,
  RunRecord,
  ShellLike,
  SSHHostRecord,
  SSHTarget,
  SubagentsTasksResponse,
  WorkersStatus,
  WorkspaceThingSummary,
} from "./types.ts";

async function reqJSON<T>(shell: ShellLike, path: string, opts?: RequestInit): Promise<T> {
  if (typeof shell.apiFetch === "function") {
    return await shell.apiFetch<T>(path, opts);
  }
  const res =
    typeof shell.fetchResponse === "function"
      ? await shell.fetchResponse(path, opts)
      : await fetch(path, {
          credentials: "same-origin",
          headers: opts?.body ? { "Content-Type": "application/json", ...(opts.headers || {}) } : opts?.headers,
          ...opts,
        });
  if (!res.ok) {
    let msg = `${res.status} ${res.statusText}`;
    try {
      const body = (await res.json()) as { error?: string; message?: string };
      if (body.error) msg = body.error;
      else if (body.message) msg = body.message;
    } catch {
      // keep status text
    }
    throw new Error(msg);
  }
  return (await res.json()) as T;
}

// --- Subagents & Runs ---

export function fetchSubagentsTasks(
  shell: ShellLike,
  opts?: { action?: string; name?: string },
): Promise<SubagentsTasksResponse> {
  const qs = new URLSearchParams();
  if (opts?.action) qs.set("action", opts.action);
  if (opts?.name) qs.set("name", opts.name);
  const suffix = qs.toString() ? `?${qs.toString()}` : "";
  return reqJSON<SubagentsTasksResponse>(shell, `/api/p4/subagents/tasks${suffix}`);
}

export function fetchRuns(shell: ShellLike): Promise<{
  runs: RunRecord[];
  backgroundJobs?: RunRecord[];
  activeCount?: number;
}> {
  return reqJSON(shell, "/api/runs");
}

export function stopRun(shell: ShellLike, runId: string): Promise<{ ok: boolean; stopped: boolean }> {
  return reqJSON(shell, "/api/chat/stop", {
    method: "POST",
    body: JSON.stringify({ runId }),
  });
}

export function fetchWorkers(shell: ShellLike): Promise<WorkersStatus> {
  return reqJSON<WorkersStatus>(shell, "/api/workers");
}

export function archiveDurableConversation(
  shell: ShellLike,
  conversationId: string,
  archived: boolean,
): Promise<{ ok?: boolean }> {
  return reqJSON(shell, `/api/durable/conversations/${encodeURIComponent(conversationId)}/archive`, {
    method: "POST",
    body: JSON.stringify({ archived }),
  });
}

// --- Control ---

export function fetchControlPlugins(shell: ShellLike): Promise<ControlPluginsSnapshot> {
  return reqJSON<ControlPluginsSnapshot>(shell, "/api/control/plugins");
}

export function fetchControlToolsMeta(shell: ShellLike): Promise<ControlToolsMeta> {
  return reqJSON<ControlToolsMeta>(shell, "/api/p4/control/tools");
}

export function applyPluginChanges(shell: ShellLike): Promise<ApplyResult> {
  return reqJSON<ApplyResult>(shell, "/api/plugins/apply", {
    method: "POST",
    body: JSON.stringify({}),
  });
}

export function requestServerStop(shell: ShellLike): Promise<{ ok: boolean; stopping?: boolean }> {
  return reqJSON(shell, "/api/runtime/stop", {
    method: "POST",
    body: JSON.stringify({}),
  });
}

// --- Harness ---

export function fetchHarnessToolsMeta(
  shell: ShellLike,
  opts?: { allow?: string[]; checkTool?: string },
): Promise<HarnessToolsMeta> {
  const qs = new URLSearchParams();
  if (opts?.allow && opts.allow.length > 0) qs.set("allow", opts.allow.join(","));
  if (opts?.checkTool) qs.set("checkTool", opts.checkTool);
  const suffix = qs.toString() ? `?${qs.toString()}` : "";
  return reqJSON<HarnessToolsMeta>(shell, `/api/p4/harness/tools${suffix}`);
}

export function fetchThings(shell: ShellLike): Promise<{ things: WorkspaceThingSummary[] }> {
  return reqJSON(shell, "/api/things");
}

export function locateThing(
  shell: ShellLike,
  params: { workspace?: string; thing: string },
): Promise<LocateResult> {
  const qs = new URLSearchParams();
  if (params.workspace) qs.set("workspace", params.workspace);
  qs.set("thing", params.thing);
  return reqJSON<LocateResult>(shell, `/api/things/locate?${qs.toString()}`);
}

// --- Environments ---

export function fetchEnvironmentsLocal(shell: ShellLike): Promise<EnvironmentsLocalMeta> {
  return reqJSON<EnvironmentsLocalMeta>(shell, "/api/p4/environments/local");
}

export function fetchSSHHosts(shell: ShellLike): Promise<{ hosts: SSHHostRecord[]; count: number }> {
  return reqJSON(shell, "/api/ssh/hosts");
}

export function fetchSSHTargets(shell: ShellLike): Promise<{ targets: SSHTarget[] }> {
  return reqJSON(shell, "/api/p4/ssh/targets");
}

// --- Host Bridge & Sign-ins ---

export function fetchHostBridgeSpec(shell: ShellLike, routeKey?: string): Promise<HostBridgeSpecMeta> {
  const qs = new URLSearchParams();
  if (routeKey) qs.set("routeKey", routeKey);
  const suffix = qs.toString() ? `?${qs.toString()}` : "";
  return reqJSON<HostBridgeSpecMeta>(shell, `/api/p4/host-bridge/spec${suffix}`);
}

export function fetchMySignIns(shell: ShellLike, limit = 50): Promise<MySignInsPage> {
  return reqJSON<MySignInsPage>(shell, `/api/me/sign-ins?limit=${encodeURIComponent(String(limit))}`);
}

export function revokeMySignIn(shell: ShellLike, signInId: string): Promise<{ ok: boolean; revoked: boolean }> {
  return reqJSON(shell, `/api/me/sign-ins/${encodeURIComponent(signInId)}`, {
    method: "DELETE",
  });
}
