// Pure-DOM strict-CSP transcript tool cards for agent-to-agent tools.
// Parses BOTH JSON-stringified tool.args (web_entry.go) and plain object tool.args.

import { a2aMessages as msg } from "./messages.ts";
import {
  el,
  firstLine,
  PLUGIN_ID,
  replaceAll,
  type ToolCallInput,
} from "./types.ts";

export type A2AToolAction = "send" | "answer" | "stop" | "list" | "inbox";

export interface ToolCardHost {
  registerToolCard(spec: {
    id: string;
    match: (toolName: string) => boolean;
    order?: number;
    render: (container: HTMLElement, tool: ToolCallInput) => void | (() => void);
  }): () => void;
}

export function matchA2AToolAction(toolName: string): A2AToolAction | null {
  const lower = toolName.trim().toLowerCase();
  if (!lower) return null;
  if (/(?:^|__|[._-])agent[_-]to[_-]agent(?:__|[._-])(?:messages(?:__|[._-]))?send$/.test(lower)) {
    return "send";
  }
  if (/(?:^|__|[._-])agent[_-]to[_-]agent(?:__|[._-])(?:messages(?:__|[._-]))?answer$/.test(lower)) {
    return "answer";
  }
  if (/(?:^|__|[._-])agent[_-]to[_-]agent(?:__|[._-])(?:messages(?:__|[._-]))?stop$/.test(lower)) {
    return "stop";
  }
  if (/(?:^|__|[._-])agent[_-]to[_-]agent(?:__|[._-])(?:messages(?:__|[._-]))?list$/.test(lower)) {
    return "list";
  }
  if (/(?:^|__|[._-])agent[_-]to[_-]agent(?:__|[._-])(?:messages(?:__|[._-]))?inbox$/.test(lower)) {
    return "inbox";
  }
  return null;
}

export function parseToolArgs(
  raw: Record<string, unknown> | string | undefined,
): Record<string, unknown> | undefined {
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

function readStringArg(args: Record<string, unknown> | undefined, ...keys: string[]): string {
  if (!args) return "";
  for (const key of keys) {
    const val = args[key];
    if (typeof val === "string" && val.trim()) return val.trim();
  }
  return "";
}

function verbFor(
  action: A2AToolAction,
  status: string,
  args: Record<string, unknown> | undefined,
): string {
  const setsInbox = args !== undefined && args.inbox !== undefined;
  if (status === "running") {
    switch (action) {
      case "send":
        return msg.cardSending;
      case "answer":
        return msg.cardReadingAnswers;
      case "stop":
        return msg.cardStopping;
      case "list":
        return msg.cardListing;
      case "inbox":
        return setsInbox ? msg.cardInboxSetting : msg.cardInboxReading;
    }
  }
  if (status === "err") return msg.cardError;
  switch (action) {
    case "send":
      return msg.cardSent;
    case "answer":
      return msg.cardAnswers;
    case "stop":
      return msg.cardStopped;
    case "list":
      return msg.cardListed;
    case "inbox":
      return setsInbox ? msg.cardInboxSet : msg.cardInboxRead;
  }
}

export function renderA2AToolCard(
  container: HTMLElement,
  tool: ToolCallInput,
  action: A2AToolAction,
): void {
  const parsedArgs = parseToolArgs(tool.args);
  const card = el("div", "ga2a-tool-card");
  card.setAttribute("data-ga2a-tool-card", action);
  card.setAttribute("data-tool-id", tool.id);
  card.setAttribute("data-tool-status", tool.status);

  const head = el("div", "ga2a-tool-head");
  const verb = el("span", "ga2a-session-title", verbFor(action, tool.status, parsedArgs));
  const badgeCls =
    tool.status === "ok"
      ? "ga2a-badge ga2a-badge-ok"
      : tool.status === "err"
        ? "ga2a-badge ga2a-badge-err"
        : "ga2a-badge";
  const badgeText = tool.status === "running" ? msg.cardRunning : tool.status;
  head.append(verb, el("span", badgeCls, badgeText));
  card.append(head);

  const targetSession = readStringArg(parsedArgs, "session", "to");
  if (targetSession) {
    const sessEl = el("span", "ga2a-mono ga2a-muted", targetSession);
    sessEl.setAttribute("data-ga2a-tool-session", targetSession);
    card.append(sessEl);
  }

  if (action === "send") {
    const summary = firstLine(parsedArgs?.message ?? parsedArgs?.body);
    if (summary) {
      const line = el("p", "ga2a-msg-body", summary);
      line.setAttribute("data-ga2a-tool-preview", "true");
      card.append(line);
    }
  } else if (action === "inbox") {
    const mode = readStringArg(parsedArgs, "inbox", "mode");
    if (mode) {
      card.append(el("span", "ga2a-badge", mode));
    }
  }

  if (tool.error) {
    const errEl = el("p", "ga2a-error", tool.error);
    errEl.setAttribute("role", "alert");
    card.append(errEl);
  } else if (tool.result) {
    const out = el("pre", "ga2a-tool-output", tool.result);
    out.setAttribute("data-ga2a-tool-output", "true");
    card.append(out);
  }

  replaceAll(container, card);
}

export function registerA2AToolCards(host: ToolCardHost): () => void {
  const disposers: Array<() => void> = [];
  const specs: Array<{ id: string; action: A2AToolAction; order: number }> = [
    { id: `${PLUGIN_ID}.card.send`, action: "send", order: 75 },
    { id: `${PLUGIN_ID}.card.answer`, action: "answer", order: 75 },
    { id: `${PLUGIN_ID}.card.stop`, action: "stop", order: 75 },
    { id: `${PLUGIN_ID}.card.list`, action: "list", order: 76 },
    { id: `${PLUGIN_ID}.card.inbox`, action: "inbox", order: 76 },
  ];
  for (const spec of specs) {
    disposers.push(
      host.registerToolCard({
        id: spec.id,
        match: (name) => matchA2AToolAction(name) === spec.action,
        order: spec.order,
        render: (container, tool) => renderA2AToolCard(container, tool, spec.action),
      }),
    );
  }
  return () => {
    while (disposers.length) disposers.pop()?.();
  };
}
