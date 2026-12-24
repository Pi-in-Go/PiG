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
import { renderMcpServerSettings, statusOf } from "./mcp-server-settings.ts";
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
  status?: string;
  problem?: string;
  tools?: readonly string[];
  source: string;
}

export function mergeMcpEntries(
  listed: readonly ServerListEntry[],
  redacted: readonly McpConfigServerEntry[],
): McpConfigServerEntry[] {
  // The toggle route addresses only scope:name, not a file. Never attach
  // a second file's metadata or let a duplicate toggle the first definition.
  const indexes = new Map<string, number>();
  const out = redacted.map((entry, index) => {
    const scope = entry.source.startsWith("workspace:") ? "project" : "global";
    indexes.set(`${entry.source}:${entry.name}`, index);
    return { ...entry, scope };
  });
  const seen = new Set<string>();
  const duplicates = new Set<string>();
  for (const server of listed) {
    if (seen.has(server.id)) duplicates.add(server.id);
    seen.add(server.id);
  }
  for (const server of listed) {
    const { name, scope, command, url, enabled, transport, status, problem, tools } = server;
    const path = server.source.replaceAll("\\", "/");
    const rel = [".pig/mcp.json", ".pi/mcp.json", ".mcp.json"].find(
      (file) => path === file || path.endsWith(`/${file}`),
    );
    const source = scope === "global" ? "agent:mcp.json" : rel ? `workspace:${rel}` : server.source;
    const index = indexes.get(`${source}:${name}`);
    const existing = index === undefined ? undefined : out[index];
    const entry = {
      ...existing,
      id: duplicates.has(server.id) ? undefined : server.id,
      name, source, scope, command, url, enabled, status, problem, tools,
      transport: existing?.transport || transport,
      commandOrUrl: existing?.commandOrUrl || url || command || "",
    };
    if (index === undefined) out.push(entry);
    else out[index] = entry;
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
  let checks = 0; // the newest list has the newest check
  let checking = false;
  let error = "";
  let denied = false;
  let disposed = false;
  let bodyDispose: (() => void) | null = null;
  let makeShown = false; // the form of a new server is on the page, with what the person typed

  const root = el("div", "pmsb-pane");
  root.setAttribute("data-mcp-panel", "");

  const bar = el("div", "pmsb-head");
  const tabRow = el("div", "pmsb-row");
  const refreshBtn = btn(mcpMessages.refresh, "pmsb-btn", () => void load(true), {
    attrs: { "data-mcp-refresh": "" },
  });
  bar.append(tabRow, refreshBtn);

  const body = el("div", "pmsb-list");
  root.append(bar, body);
  replaceAll(container, root);

  const getCwd = () => String(shell.getState?.()?.cwd || "").trim();

  const toggleServer = async (entry: McpConfigServerEntry, enabled: boolean) => {
    if (!entry.id || !shell.apiFetch || loading) return;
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
      if (disposed) return;
      denied = isAuthDeniedError(err);
      error = denied ? mcpMessages.denied : errorMessageOf(err, "Failed to toggle MCP server.");
      loading = false;
      paint();
    }
  };

  // The agent connects when it works, so the servers are asked now. That takes a while; the list is there before.
  const check = async (mine: number, cwd: string, configured: readonly McpConfigServerEntry[], force: boolean) => {
    try {
      const res = await shell.apiFetch!<{ servers?: ServerListEntry[]; error?: string }>("/api/mcp/servers/check", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ force, ...(cwd ? { cwd } : {}) }),
      });
      if (disposed || mine !== checks) return;
      if (Array.isArray(res?.servers)) take(res.servers, configured);
      error = res?.error || "";
    } catch (err) {
      if (disposed || mine !== checks) return;
      error = errorMessageOf(err, "Failed to check the MCP servers.");
    }
    checking = false;
    paint();
  };

  const take = (listed: readonly ServerListEntry[], configured: readonly McpConfigServerEntry[]) => {
    servers = mergeMcpEntries(listed, configured);
    if (!selected) return;
    selected = servers.find((s) => s.name === selected!.name && s.source === selected!.source) ?? null;
    if (!selected && mode === "detail") mode = "files";
  };

  const load = async (force = false) => {
    if (!shell.apiFetch || disposed) return;
    const mine = ++checks;
    checking = false;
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
      if (disposed || mine !== checks) return;
      take(srvRes?.servers ?? [], cfgRes?.servers ?? []);
      problems = cfgRes?.problems ?? [];
      if (srvRes?.servers?.some((s) => s.enabled && (force || s.status === "unchecked"))) {
        checking = true;
        void check(mine, cwd, cfgRes?.servers ?? [], force);
      }
    } catch (err) {
      if (disposed || mine !== checks) return;
      denied = isAuthDeniedError(err);
      error = denied ? mcpMessages.denied : errorMessageOf(err, "Failed to load MCP servers.");
      servers = [];
      problems = [];
      selected = null;
      mode = "files";
    } finally {
      if (!disposed && mine === checks) {
        loading = false;
        paint();
      }
    }
  };

  const paint = () => {
    const keepMake = makeShown && mode === "make" && !denied;
    if (!keepMake) {
      bodyDispose?.();
      bodyDispose = null;
      makeShown = false;
    }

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

    if (keepMake) return;

    if (loading && mode !== "files") {
      replaceAll(body, el("p", "pmsb-note", mcpMessages.filesReading));
      return;
    }

    if (mode === "make") {
      bodyDispose = renderMcpServerMake(body);
      makeShown = true;
      return;
    }

    if (mode === "detail" && selected) {
      const entry = selected;
      bodyDispose = renderMcpServerSettings(body, {
        name: entry.name,
        status: statusOf(entry, checking),
        readOnly: true,
        tools: (entry.tools ?? []).map((name) => ({ name })),
        transport: entryToTransport(entry),
        enabled: entry.enabled,
        envKeys: entry.envKeys,
        configuredHeaders: entry.configuredHeaders,
        onToggle: entry.id ? (next) => toggleServer(entry, next) : undefined,
        onClose: () => {
          mode = "files";
          paint();
        },
      });
      body.appendChild(el("p", "pmsb-note", entry.source));
      if (error) {
        const alert = el("p", "pmsb-error", error);
        alert.setAttribute("role", "alert");
        body.appendChild(alert);
      }
      return;
    }

    bodyDispose = renderMcpFilesSettings(body, {
      switches,
      servers,
      problems,
      pending: loading,
      checking,
      error: error || undefined,
      onTurn: (name, on) => {
        switches = { ...switches, [name]: on };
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
