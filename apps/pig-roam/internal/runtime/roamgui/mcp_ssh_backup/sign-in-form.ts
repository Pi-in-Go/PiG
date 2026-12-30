// Pure DOM port of apps/p4/plugins/mcp/sign-in-form.tsx.
// Renders the MCP sign-in request form card: connected -> Done, signIn -> SignInRow,
// unavailable -> explanatory text, plus Decline and reply-error handling.
// Strict #30 CSP: zero inline style attributes, zero HTML string sinks.

import { mcpMessages } from "./messages.ts";
import type { McpStatus } from "./mcp-server-settings.ts";
import { renderSignInRow } from "./sign-in-row.ts";
import { btn, el, replaceAll } from "./types.ts";

export interface McpSignInFormOptions {
  readonly serverName: string;
  readonly serverId: string;
  readonly status: McpStatus;
  readonly canAnswer: boolean;
  readonly canEdit: boolean;
  readonly hasHttpUrl: boolean;
  readonly sourced?: boolean;
  readonly pending?: boolean;
  readonly refreshing?: boolean;
  readonly failed?: boolean;
  readonly onStart?: (method: string) => Promise<string | void> | string | void;
  readonly onFinish?: (attempt: string) => Promise<void> | void;
  readonly onAnswer?: () => Promise<void> | void;
  readonly onDecline?: () => Promise<void> | void;
}

export function renderMcpSignInDescription(serverName: string): string {
  return `Sign in to ${serverName || "MCP server"}`;
}

export function renderMcpSignInForm(container: HTMLElement, opts: McpSignInFormOptions): () => void {
  if (!opts.canAnswer && !opts.refreshing) {
    replaceAll(container);
    return () => {};
  }

  let rowDispose: (() => void) | null = null;
  const root = el("div", "pmsb-card");
  root.setAttribute("data-mcp-sign-in-request", opts.serverId);
  if (opts.refreshing) root.hidden = true;

  const content = el("div", "pmsb-list");
  const errHost = el("div", "");
  const actions = el("div", "pmsb-actions");

  const unavailable = !opts.canEdit || !opts.hasHttpUrl || Boolean(opts.sourced);
  let doneBtn: HTMLButtonElement | null = null;

  if (unavailable) {
    const note = el("p", "pmsb-note", "You can't sign in to this MCP server here.");
    note.setAttribute("data-mcp-sign-in-unavailable", "");
    content.appendChild(note);
  } else if (opts.status.kind === "connected") {
    const ok = el("p", "pmsb-ok", mcpMessages.connected);
    ok.setAttribute("data-mcp-sign-in-done", "");
    content.appendChild(ok);
    if (opts.onAnswer) {
      doneBtn = btn("Done", "pmsb-btn pmsb-btn-primary", () => void opts.onAnswer?.(), {
        disabled: opts.pending,
        attrs: { "data-mcp-sign-in-finish": "" },
      });
    }
  } else if (opts.status.kind === "signIn") {
    const rowHost = el("div", "");
    rowDispose = renderSignInRow(rowHost, {
      name: opts.serverName,
      signIn: "ask",
      target: opts.serverId,
      disabled: Boolean(opts.pending || opts.refreshing),
      onStart: opts.onStart,
      onFinish: opts.onFinish,
    });
    content.appendChild(rowHost);
  } else {
    const st = el(
      "p",
      "pmsb-muted",
      opts.status.kind === "connecting"
        ? mcpMessages.connecting
        : opts.status.kind === "disabled"
          ? mcpMessages.disabled
          : mcpMessages.failed,
    );
    st.setAttribute("data-mcp-status", opts.status.kind);
    content.appendChild(st);
  }

  if (opts.failed) {
    const err = el("p", "pmsb-error", "Your reply wasn't saved. Try again.");
    err.setAttribute("role", "alert");
    errHost.appendChild(err);
  }

  if (opts.onDecline) {
    actions.appendChild(
      btn("Decline", "pmsb-btn", () => void opts.onDecline?.(), {
        disabled: opts.pending,
        attrs: { "data-mcp-sign-in-decline": "" },
      }),
    );
  }
  if (doneBtn) actions.appendChild(doneBtn);

  root.append(content, errHost, actions);
  replaceAll(container, root);

  return () => {
    rowDispose?.();
    root.remove();
  };
}
