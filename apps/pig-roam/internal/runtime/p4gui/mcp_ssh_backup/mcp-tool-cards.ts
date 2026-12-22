// Pure DOM strict-CSP transcript tool cards for MCP `config` / `configure` agent tools.
// Handles both object and JSON-stringified `tool.args` (as emitted by runtime web_entry.go ToolCardSpec).

import { el, PLUGIN_ID, replaceAll } from "./types.ts";

export interface McpToolCallInput {
  readonly id: string;
  readonly name: string;
  readonly status: "running" | "ok" | "err" | string;
  readonly args?: Record<string, unknown> | string;
  readonly result?: string;
  readonly error?: string;
}

export interface McpToolCardHost {
  registerToolCard(spec: {
    id: string;
    match: (toolName: string) => boolean;
    order?: number;
    render: (container: HTMLElement, tool: McpToolCallInput) => void | (() => void);
  }): () => void;
}

export type McpConfigToolAction = "config" | "configure";

export function matchMcpConfigTool(toolName: string): McpConfigToolAction | null {
  const lower = String(toolName || "").trim().toLowerCase();
  if (!lower) return null;
  if (/(?:^|__|[._-])mcp(?:_server|_files|__server|__files)?(?:__|[._-])configure$/.test(lower)) {
    return "configure";
  }
  if (/(?:^|__|[._-])mcp(?:_server|_files|__server|__files)?(?:__|[._-])config$/.test(lower)) {
    return "config";
  }
  return null;
}

/** Parses object or JSON-stringified tool args safely; returns undefined on malformed input. */
export function parseMcpToolArgs(
  raw: Record<string, unknown> | string | undefined,
): Record<string, unknown> | undefined {
  if (!raw) return undefined;
  if (typeof raw === "string") {
    const trimmed = raw.trim();
    if (!trimmed) return undefined;
    try {
      const parsed: unknown = JSON.parse(trimmed);
      if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
        return parsed as Record<string, unknown>;
      }
      return undefined;
    } catch {
      return undefined;
    }
  }
  if (typeof raw === "object" && !Array.isArray(raw)) return raw;
  return undefined;
}

function summarizeSwitches(raw: unknown): string {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return "";
  const rec = raw as Record<string, unknown>;
  const parts: string[] = [];
  if (typeof rec.machineFile === "boolean") {
    parts.push(`~/.pig-roam/mcp.json: ${rec.machineFile ? "on" : "off"}`);
  }
  if (typeof rec.projectFile === "boolean") {
    parts.push(`.pi/mcp.json: ${rec.projectFile ? "on" : "off"}`);
  }
  return parts.join(" · ");
}

function parseJsonObject(raw: string | undefined): Record<string, unknown> | undefined {
  if (!raw || !raw.trim()) return undefined;
  try {
    const parsed: unknown = JSON.parse(raw);
    if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
      return parsed as Record<string, unknown>;
    }
  } catch {
    // non-JSON result text is rendered verbatim below
  }
  return undefined;
}

export function renderMcpConfigToolCard(
  container: HTMLElement,
  tool: McpToolCallInput,
  action: McpConfigToolAction,
): void {
  const card = el("div", "pmsb-card");
  card.setAttribute("data-mcp-tool-card", action);
  card.setAttribute("data-mcp-tool-id", tool.id);

  const head = el("div", "pmsb-head");
  const title = action === "configure" ? "MCP configure" : "MCP config";
  const statusCls =
    tool.status === "ok"
      ? "pmsb-badge pmsb-dot-connected"
      : tool.status === "err"
        ? "pmsb-badge pmsb-dot-failed"
        : "pmsb-badge";
  const badge = el("span", statusCls, tool.status === "running" ? "Running…" : tool.status);
  badge.setAttribute("data-mcp-tool-status", tool.status);
  head.append(el("span", "pmsb-list-item-name", title), badge);
  card.appendChild(head);

  const args = parseMcpToolArgs(tool.args);
  const resObj = parseJsonObject(tool.result);

  const target =
    (typeof args?.server === "string" && args.server.trim()) ||
    (typeof args?.files === "string" && args.files.trim()) ||
    (typeof resObj?.name === "string" && resObj.name.trim()) ||
    "";
  if (target) {
    const tgtEl = el("span", "pmsb-muted", target);
    tgtEl.setAttribute("data-mcp-tool-target", target);
    card.appendChild(tgtEl);
  }

  const switchSummary = summarizeSwitches(args?.switches ?? resObj?.switches);
  if (switchSummary) {
    const swEl = el("p", "pmsb-note", switchSummary);
    swEl.setAttribute("data-mcp-tool-switches", "");
    card.appendChild(swEl);
  }

  if (typeof resObj?.status === "string" && resObj.status.trim()) {
    const stEl = el("p", "pmsb-note", `Status: ${resObj.status.trim()}`);
    stEl.setAttribute("data-mcp-tool-server-status", resObj.status.trim());
    card.appendChild(stEl);
  }

  if (tool.error) {
    const errEl = el("p", "pmsb-error", tool.error);
    errEl.setAttribute("role", "alert");
    card.appendChild(errEl);
  } else if (tool.result) {
    const out = el("pre", "pmsb-code", tool.result);
    out.setAttribute("data-mcp-tool-result", "");
    card.appendChild(out);
  }

  replaceAll(container, card);
}

export function registerMcpToolCards(host: McpToolCardHost): () => void {
  const disposers: Array<() => void> = [];
  const specs: Array<{ id: string; action: McpConfigToolAction; order: number }> = [
    { id: `${PLUGIN_ID}.card.mcp-config`, action: "config", order: 63 },
    { id: `${PLUGIN_ID}.card.mcp-configure`, action: "configure", order: 64 },
  ];
  for (const spec of specs) {
    disposers.push(
      host.registerToolCard({
        id: spec.id,
        match: (name) => matchMcpConfigTool(name) === spec.action,
        order: spec.order,
        render: (container, tool) => renderMcpConfigToolCard(container, tool, spec.action),
      }),
    );
  }
  return () => {
    while (disposers.length) disposers.pop()?.();
  };
}
