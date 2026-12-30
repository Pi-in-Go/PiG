// Pure-DOM strict-CSP transcript tool cards for PiG Roam port forward tools.
// Supports list, open/forward, and close/stop tool call rendering with strict URL guards.

import { portsAddrMessages as msg } from "./messages.ts";
import {
  btn,
  copyToClipboard,
  el,
  formatHostPort,
  PLUGIN_ID,
  replaceAll,
  safeExternalUrl,
  type ToolCallInput,
  validatePortNumber,
} from "./types.ts";

export const LIST_TOOL = "pig-roam__ports__forwards__list";
export const OPEN_TOOL = "pig-roam__ports__forwards__open";
export const CLOSE_TOOL = "pig-roam__ports__forwards__close";

export type PortsToolAction = "list" | "open" | "close";

export interface ToolCardHost {
  registerToolCard(spec: {
    id: string;
    match: (toolName: string) => boolean;
    order?: number;
    render: (container: HTMLElement, tool: ToolCallInput) => void | (() => void);
  }): () => void;
}

export interface ToolCardRenderOptions {
  readonly copyText?: (text: string) => Promise<boolean>;
}

export function matchPortsToolAction(toolName: string): PortsToolAction | null {
  const lower = toolName.trim().toLowerCase();
  if (!lower) return null;
  if (
    lower === LIST_TOOL ||
    /(?:^|__|[._-])ports(?:__|[._-])(?:forwards(?:__|[._-]))?list$/.test(lower)
  ) {
    return "list";
  }
  if (
    lower === OPEN_TOOL ||
    /(?:^|__|[._-])ports(?:__|[._-])(?:forwards(?:__|[._-]))?(?:open|forward)$/.test(lower)
  ) {
    return "open";
  }
  if (
    lower === CLOSE_TOOL ||
    /(?:^|__|[._-])ports(?:__|[._-])(?:forwards(?:__|[._-]))?(?:close|stop|delete)$/.test(lower)
  ) {
    return "close";
  }
  return null;
}

function parseToolArgs(raw: Record<string, unknown> | string | undefined): Record<string, unknown> | undefined {
  if (!raw) return undefined;
  if (typeof raw === "string") {
    const trimmed = raw.trim();
    if (!trimmed) return undefined;
    try {
      const parsed = JSON.parse(trimmed);
      if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
        return parsed as Record<string, unknown>;
      }
      return undefined;
    } catch {
      return undefined;
    }
  }
  if (typeof raw === "object" && !Array.isArray(raw)) {
    return raw;
  }
  return undefined;
}

function readPortArg(args: Record<string, unknown> | undefined): number | undefined {
  if (!args) return undefined;
  const candidate = args.localPort ?? args.port ?? args.targetPort;
  if (typeof candidate === "number" || typeof candidate === "string") {
    const res = validatePortNumber(candidate);
    if (res.ok) return res.port;
  }
  return undefined;
}

function readStringArg(args: Record<string, unknown> | undefined, ...keys: string[]): string {
  if (!args) return "";
  for (const key of keys) {
    const val = args[key];
    if (typeof val === "string" && val.trim()) return val.trim();
  }
  return "";
}

function extractUrlFromTool(
  args: Record<string, unknown> | undefined,
  result: string | undefined,
): string | undefined {
  const direct = readStringArg(args, "url");
  if (direct) return direct;
  if (result) {
    const m = result.match(/https?:\/\/[^\s"'<>)]+/i);
    if (m) return m[0];
  }
  return undefined;
}

function verbLabel(action: PortsToolAction, status: string, port?: number): string {
  const portStr = port !== undefined ? String(port) : undefined;
  if (status === "running") {
    if (action === "list") return msg.cardListing;
    if (action === "open") return portStr ? msg.cardForwardingPort(portStr) : msg.cardForwardingNothing;
    return portStr ? msg.cardClosingPort(portStr) : msg.cardClosingNothing;
  }
  if (status === "err") return msg.cardError;
  if (action === "list") return msg.cardListed;
  if (action === "open") return portStr ? msg.cardForwardedPort(portStr) : msg.cardForwardedNothing;
  return portStr ? msg.cardClosedPort(portStr) : msg.cardClosedNothing;
}

export function renderPortsToolCard(
  container: HTMLElement,
  tool: ToolCallInput,
  action: PortsToolAction,
  opts: ToolCardRenderOptions = {},
): void {
  const copyFn = opts.copyText ?? copyToClipboard;

  const card = el("div", "gpa-tool-card");
  card.setAttribute("data-gpa-tool-card", action);
  card.setAttribute("data-tool-id", tool.id);
  card.setAttribute("data-tool-status", tool.status);

  const parsedArgs = parseToolArgs(tool.args);
  const port = readPortArg(parsedArgs);
  const name = readStringArg(parsedArgs, "name", "label");
  const localHost = readStringArg(parsedArgs, "localHost", "host") || "127.0.0.1";
  const idArg = readStringArg(parsedArgs, "id", "forwardId");

  const head = el("div", "gpa-tool-head");
  const verb = el("span", "gpa-forward-title", verbLabel(action, tool.status, port));
  const statusCls =
    tool.status === "ok"
      ? "gpa-badge gpa-badge-ok"
      : tool.status === "err"
        ? "gpa-badge gpa-badge-err"
        : "gpa-badge";
  const statusText = tool.status === "running" ? msg.cardRunning : tool.status;
  head.append(verb, el("span", statusCls, statusText));
  card.append(head);

  const summaryParts: string[] = [];
  if (name) summaryParts.push(name);
  if (port !== undefined) summaryParts.push(formatHostPort(localHost, port));
  else if (idArg) summaryParts.push(idArg);
  if (summaryParts.length > 0) {
    card.append(el("span", "gpa-mono gpa-muted", summaryParts.join(" · ")));
  }

  const rawUrl = extractUrlFromTool(parsedArgs, tool.result);
  const safeHref = rawUrl ? safeExternalUrl(rawUrl) : undefined;
  const feedback = el("p", "gpa-muted");
  feedback.setAttribute("data-gpa-tool-feedback", "true");

  if (action === "open" && rawUrl) {
    if (safeHref) {
      const actions = el("div", "gpa-actions");
      const openLink = el("a", "gpa-link", msg.openLink);
      openLink.href = safeHref;
      openLink.target = "_blank";
      openLink.rel = "noopener noreferrer";
      openLink.setAttribute("target", "_blank");
      openLink.setAttribute("rel", "noopener noreferrer");
      openLink.setAttribute("data-gpa-tool-open", tool.id);

      const copyBtn = btn(msg.copyUrl, "gpa-btn", () => {
        void (async () => {
          const ok = await copyFn(safeHref);
          feedback.className = ok ? "gpa-status" : "gpa-error";
          feedback.textContent = ok ? msg.copied : msg.copyFailed;
        })();
      });
      copyBtn.setAttribute("data-gpa-tool-copy", tool.id);
      actions.append(openLink, copyBtn);
      card.append(actions, feedback);
    } else {
      const bad = el("span", "gpa-badge gpa-badge-err", msg.unsafeUrl);
      bad.setAttribute("data-gpa-tool-unsafe-url", tool.id);
      card.append(bad);
    }
  } else if (action === "open" && tool.status === "ok" && !rawUrl) {
    card.append(el("span", "gpa-muted", msg.cardNoAddress));
  }

  if (tool.error) {
    const errEl = el("p", "gpa-error", tool.error);
    errEl.setAttribute("role", "alert");
    card.append(errEl);
  } else if (tool.result) {
    const out = el("pre", "gpa-tool-output", tool.result);
    out.setAttribute("data-gpa-tool-output", "true");
    card.append(out);
  }

  replaceAll(container, card);
}

export function registerPortsToolCards(
  host: ToolCardHost,
  opts: ToolCardRenderOptions = {},
): () => void {
  const disposers: Array<() => void> = [];
  const specs: Array<{ id: string; action: PortsToolAction; order: number }> = [
    { id: `${PLUGIN_ID}.card.list`, action: "list", order: 63 },
    { id: `${PLUGIN_ID}.card.open`, action: "open", order: 63 },
    { id: `${PLUGIN_ID}.card.close`, action: "close", order: 64 },
  ];
  for (const spec of specs) {
    disposers.push(
      host.registerToolCard({
        id: spec.id,
        match: (name) => matchPortsToolAction(name) === spec.action,
        order: spec.order,
        render: (container, tool) => renderPortsToolCard(container, tool, spec.action, opts),
      }),
    );
  }
  return () => {
    while (disposers.length) disposers.pop()?.();
  };
}
