// Interactive MCP inspector panel wiring GET /api/mcp/servers, GET /api/mcp/config, and POST /api/mcp/servers/<id>/toggle.

import { mcpMessages } from "./messages.ts";
import {
  FIRST_SWITCHES,
  type McpConfigProblem,
  type McpConfigServerEntry,
  type McpFilesSwitches,
  renderMcpFilesSettings,
} from "./mcp-files-settings.ts";
import { renderMcpServerMake } from "./mcp-server-make.ts";
import { renderMcpServerSettings } from "./mcp-server-settings.ts";
import { checkedTransport, type McpTransport } from "./mcp-transport.ts";
import { btn, el, errorMessageOf, isAuthDeniedError, replaceAll, safeHttpUrl, type ShellLike } from "./types.ts";

interface ServerListEntry {
  id: string;
  name: string;
  scope: string;
  transport: string;
  command?: string;
  url?: string;
  enabled: boolean;
  connected?: boolean;
  source: string;
}

export function mergeMcpEntries(
  listed: readonly ServerListEntry[],
  redacted: readonly McpConfigServerEntry[],
): McpConfigServerEntry[] {
  const byNameAndScope = new Map<string, McpConfigServerEntry>();
  const out: McpConfigServerEntry[] = [];
  for (const r of redacted) {
    const scope = r.source.startsWith("workspace:") ? "project" : "global";
    const key = `${scope}:${r.name}`;
    const entry: McpConfigServerEntry = { ...r, scope };
    byNameAndScope.set(key, entry);
    out.push(entry);
  }
  for (const s of listed) {
    const key = `${s.scope}:${s.name}`;
    const existing = byNameAndScope.get(key);
    if (existing) {
      const idx = out.indexOf(existing);
      out[idx] = {
        ...existing,
        id: s.id,
        enabled: s.enabled,
        connected: s.connected,
        command: s.command,
        url: s.url,
        commandOrUrl: existing.commandOrUrl || s.url || s.command || "",
      };
    } else {
      out.push({
        id: s.id,
        name: s.name,
        source: s.source,
        scope: s.scope,
        transport: s.transport,
        commandOrUrl: s.url || s.command || "",
        command: s.command,
        url: s.url,
        enabled: s.enabled,
        connected: s.connected,
      });
    }
  }
  return out;
}

function entryToTransport(entry: McpConfigServerEntry): McpTransport {
  const rawUrl = entry.url || (entry.commandOrUrl?.startsWith("http") ? entry.commandOrUrl : "");
  const safe = rawUrl ? safeHttpUrl(rawUrl) : null;
  if (entry.transport === "sse" && safe) return { kind: "sse", url: safe };
  if (entry.transport === "http" && safe) return { kind: "http", url: safe };
  const cmd = (entry.command || entry.commandOrUrl || "mcp-server").trim();
  const checked = checkedTransport({ kind: "stdio", url: "", command: cmd, folder: "" });
  return checked.kind === "ready" ? checked.transport : { kind: "stdio", command: cmd, args: [] };
}

export function mountMcpPanel(
  container: HTMLElement,
  shell: ShellLike,
  opts?: { initialMode?: "files" | "server" },
): () => void {
  let mode: "files" | "make" | "detail" = opts?.initialMode === "server" ? "make" : "files";
  let switches: McpFilesSwitches = { ...FIRST_SWITCHES };
  let servers: McpConfigServerEntry[] = [];
  let problems: McpConfigProblem[] = [];
  let selected: McpConfigServerEntry | null = null;
  let loading = false;
  let error = "";
  let denied = false;
  let disposed = false;
  let bodyDispose: (() => void) | null = null;

  const root = el("div", "pmsb-pane");
  root.setAttribute("data-mcp-panel", "");

  const bar = el("div", "pmsb-head");
  const tabRow = el("div", "pmsb-row");
  const refreshBtn = btn(mcpMessages.refresh, "pmsb-btn", () => void load(), {
    attrs: { "data-mcp-refresh": "" },
  });
  bar.append(tabRow, refreshBtn);

  const body = el("div", "pmsb-list");
  root.append(bar, body);
  replaceAll(container, root);

  const getCwd = () => String(shell.getState?.()?.cwd || "").trim();

  const toggleServer = async (entry: McpConfigServerEntry, enabled: boolean) => {
    if (!entry.id || !shell.apiFetch) return;
    loading = true;
    error = "";
    paint();
    try {
      const cwd = getCwd();
      await shell.apiFetch(`/api/mcp/servers/${encodeURIComponent(entry.id)}/toggle`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          enabled,
          ...(entry.scope ? { scope: entry.scope } : {}),
          ...(cwd ? { cwd } : {}),
        }),
      });
      await load();
    } catch (err) {
      denied = isAuthDeniedError(err);
      error = denied ? mcpMessages.denied : errorMessageOf(err, "Failed to toggle MCP server.");
      loading = false;
      paint();
    }
  };

  const load = async () => {
    if (!shell.apiFetch) return;
    loading = true;
    error = "";
    denied = false;
    paint();
    const cwd = getCwd();
    const qs = cwd ? `?cwd=${encodeURIComponent(cwd)}` : "";
    try {
      const [srvRes, cfgRes] = await Promise.all([
        shell.apiFetch<{ servers?: ServerListEntry[] }>(`/api/mcp/servers${qs}`),
        shell.apiFetch<{ servers?: McpConfigServerEntry[]; problems?: McpConfigProblem[] }>(`/api/mcp/config${qs}`),
      ]);
      if (disposed) return;
      servers = mergeMcpEntries(srvRes?.servers ?? [], cfgRes?.servers ?? []);
      problems = cfgRes?.problems ?? [];
      if (selected) {
        selected = servers.find((s) => s.name === selected!.name && s.source === selected!.source) ?? selected;
      }
    } catch (err) {
      if (disposed) return;
      denied = isAuthDeniedError(err);
      error = denied ? mcpMessages.denied : errorMessageOf(err, "Failed to load MCP servers.");
      servers = [];
      problems = [];
    } finally {
      if (!disposed) {
        loading = false;
        paint();
      }
    }
  };

  const paint = () => {
    bodyDispose?.();
    bodyDispose = null;

    const filesBtn = btn(
      mcpMessages.filesTitle,
      mode === "files" ? "pmsb-btn pmsb-tab-active" : "pmsb-btn",
      () => {
        mode = "files";
        paint();
      },
      { attrs: { "data-mcp-tab": "files" } },
    );
    const makeBtn = btn(
      mcpMessages.addServer,
      mode === "make" ? "pmsb-btn pmsb-tab-active" : "pmsb-btn",
      () => {
        mode = "make";
        paint();
      },
      { attrs: { "data-mcp-tab": "make" } },
    );
    replaceAll(tabRow, filesBtn, makeBtn);
    refreshBtn.disabled = loading;

    if (denied) {
      const box = el("p", "pmsb-error", mcpMessages.denied);
      box.setAttribute("data-mcp-denied", "");
      replaceAll(body, box);
      return;
    }

    if (mode === "make") {
      bodyDispose = renderMcpServerMake(body);
      return;
    }

    if (mode === "detail" && selected) {
      const entry = selected;
      bodyDispose = renderMcpServerSettings(body, {
        name: entry.name,
        status: entry.enabled ? (entry.connected === false ? { kind: "failed", message: mcpMessages.failed } : { kind: "connected" }) : { kind: "disabled" },
        tools: [],
        transport: entryToTransport(entry),
        enabled: entry.enabled,
        envKeys: entry.envKeys,
        configuredHeaders: entry.configuredHeaders,
        onToggle: entry.id ? (next) => toggleServer(entry, next) : undefined,
        onReconnect: () => load(),
        onClose: () => {
          mode = "files";
          paint();
        },
      });
      return;
    }

    bodyDispose = renderMcpFilesSettings(body, {
      switches,
      servers,
      problems,
      pending: loading,
      error: error || undefined,
      onTurn: (name, on) => {
        switches = { ...switches, [name]: on };
        paint();
      },
      onToggleServer: (entry, next) => void toggleServer(entry, next),
      onSelectServer: (entry) => {
        selected = entry;
        mode = "detail";
        paint();
      },
    });
  };

  paint();
  void load();

  return () => {
    disposed = true;
    bodyDispose?.();
    root.remove();
  };
}
