// Ported from upstream v1.10.0 plugins/mcp/server-settings.tsx.
// Renders status dot/line, problem details (collapsible + copy), tools sheet, transport editor, and toggle/reconnect actions.

import { mcpMessages } from "./messages.ts";
import { checkedTransport, draftOf, type McpTransport, sameTransport, transportToConfigSnippet } from "./mcp-transport.ts";
import { renderTransportFields, renderTransportRows } from "./mcp-transport-fields.ts";
import { renderSignInRow } from "./sign-in-row.ts";
import { btn, copyTextSafe, el, makeCollapsible, replaceAll } from "./types.ts";

export type McpStatus =
  | { readonly kind: "configured" }
  | { readonly kind: "connected" }
  | { readonly kind: "connecting" }
  | { readonly kind: "signIn"; readonly details?: string }
  | { readonly kind: "failed"; readonly message?: string; readonly details?: string }
  | { readonly kind: "notLoaded"; readonly message?: string; readonly details?: string }
  | { readonly kind: "disabled" };

export interface McpTool {
  readonly name: string;
  readonly title?: string;
  readonly description?: string;
}

export interface McpProblem {
  readonly message: string;
  readonly details: string;
}

export function renderStatusDot(status: McpStatus["kind"]): HTMLElement {
  const dot = el("span", `pmsb-dot pmsb-dot-${status}`);
  dot.setAttribute("data-status", status);
  dot.setAttribute("aria-hidden", "true");
  return dot;
}

export function renderStatusLine(status: McpStatus, count: number): HTMLElement {
  const line = el("span", "pmsb-row");
  line.setAttribute("data-mcp-status", status.kind);
  line.appendChild(renderStatusDot(status.kind));
  line.appendChild(el("span", "", statusWords(status, count)));
  return line;
}

export function statusWords(status: McpStatus, count: number): string {
  switch (status.kind) {
    case "configured": return mcpMessages.notChecked;
    case "connected": return mcpMessages.connectedTools(count);
    case "connecting": return mcpMessages.connecting;
    case "signIn": return mcpMessages.signIn;
    case "notLoaded": return mcpMessages.notLoaded;
    case "disabled": return mcpMessages.disabled;
    case "failed": return mcpMessages.failed;
  }
}

/** What is known of a listed server. checking: the server is being asked now. */
export function statusOf(
  entry: { readonly enabled: boolean; readonly status?: string; readonly problem?: string },
  checking: boolean,
): McpStatus {
  if (!entry.enabled) return { kind: "disabled" };
  switch (entry.status) {
    case "connected":
    case "disabled":
      return { kind: entry.status };
    case "signIn":
      return { kind: "signIn", details: entry.problem };
    case "failed":
    case "notLoaded":
      return { kind: entry.status, message: entry.problem };
  }
  return { kind: checking ? "connecting" : "configured" };
}

export function renderProblemLines(problem: McpProblem, retrying: boolean): HTMLElement {
  const wrap = el("div", "pmsb-list");
  wrap.setAttribute("data-mcp-problem", "true");
  wrap.appendChild(el("p", "pmsb-error", problem.message));
  if (retrying) wrap.appendChild(el("p", "pmsb-muted", mcpMessages.retrying));
  if (problem.details.trim()) {
    const inner = el("div", "pmsb-list");
    const pre = el("pre", "pmsb-code", problem.details);
    pre.setAttribute("data-mcp-details", "");
    const copy = btn(mcpMessages.details, "pmsb-btn", () => {
      copyTextSafe(problem.details);
      copy.textContent = mcpMessages.copied;
    });
    inner.append(pre, copy);
    wrap.appendChild(makeCollapsible(mcpMessages.details, inner, { "data-mcp-details-toggle": "" }));
  }
  return wrap;
}

export function renderToolList(tools: readonly McpTool[]): HTMLElement {
  if (tools.length === 0) return el("p", "pmsb-muted", mcpMessages.noTools);
  const ul = el("ul", "pmsb-tools-list");
  for (const tool of tools) {
    const li = el("li", "pmsb-tool-item");
    li.setAttribute("data-mcp-tool", tool.name);
    li.appendChild(el("span", "pmsb-list-item-name", tool.title && tool.title.trim() ? tool.title : tool.name));
    if (tool.description) li.appendChild(el("span", "pmsb-muted", tool.description));
    ul.appendChild(li);
  }
  return ul;
}

export interface McpServerSettingsOptions {
  name: string;
  status: McpStatus;
  tools: readonly McpTool[];
  transport: McpTransport;
  sourceLabel?: string | null;
  signedIn?: boolean;
  readOnly?: boolean;
  enabled?: boolean;
  envKeys?: readonly string[];
  configuredHeaders?: readonly string[];
  onSaveTransport?: (transport: McpTransport) => Promise<void> | void;
  onToggle?: (enabled: boolean) => Promise<void> | void;
  onReconnect?: () => Promise<void> | void;
  onSignIn?: () => Promise<void> | void;
  onSignOut?: () => Promise<void> | void;
  onClose?: () => void;
}

export function renderMcpServerSettings(container: HTMLElement, opts: McpServerSettingsOptions): () => void {
  let draft = draftOf(opts.transport);
  let toolsOpen = false;
  let pending = false;
  let actionError = "";
  let savedSnippet = "";

  const root = el("div", "pmsb-card");
  root.setAttribute("data-mcp-settings", opts.name);

  const head = el("div", "pmsb-head");
  const titleWrap = el("div", "pmsb-list-item-main");
  titleWrap.append(el("h4", "pmsb-title", opts.name), renderStatusLine(opts.status, opts.tools.length));
  head.appendChild(titleWrap);
  if (opts.onClose) {
    head.appendChild(btn(mcpMessages.close, "pmsb-btn", opts.onClose));
  }

  const problemHost = el("div", "");
  const toolsRow = el("div", "pmsb-list-item");
  const toolsOpenBtn = btn(
    `${mcpMessages.tools} (${opts.tools.length})`,
    "pmsb-btn",
    () => {
      toolsOpen = !toolsOpen;
      paintTools();
    },
    { attrs: { "data-mcp-tools-open": "" } },
  );
  toolsRow.append(el("span", "pmsb-label", mcpMessages.tools), toolsOpenBtn);
  toolsRow.hidden = Boolean(opts.readOnly && opts.tools.length === 0);
  const toolsSheet = el("div", "pmsb-sheet");
  toolsSheet.hidden = true;
  const signInHost = el("div", "");
  let signInDispose: (() => void) | null = null;

  const metaHost = el("div", "pmsb-list");
  if (opts.sourceLabel) {
    const srcNote = el("p", "pmsb-muted", mcpMessages.signedInThrough(opts.sourceLabel));
    srcNote.setAttribute("data-mcp-source", "");
    metaHost.appendChild(srcNote);
  }
  if (opts.envKeys && opts.envKeys.length > 0) {
    metaHost.appendChild(el("p", "pmsb-muted", `${mcpMessages.envKeysLabel}: ${opts.envKeys.join(", ")}`));
  }
  if (opts.configuredHeaders && opts.configuredHeaders.length > 0) {
    metaHost.appendChild(
      el("p", "pmsb-muted", `${mcpMessages.headerKeysLabel}: ${opts.configuredHeaders.join(", ")}`),
    );
  }

  const transportHost = el("div", "pmsb-section");
  const draftNote = el("p", "pmsb-note", "");
  const snippetEl = el("pre", "pmsb-code", "");
  snippetEl.hidden = true;
  const actions = el("div", "pmsb-actions");
  const errorEl = el("p", "pmsb-error", "");
  errorEl.setAttribute("role", "alert");
  errorEl.hidden = true;

  const saveBtn = btn(
    mcpMessages.save,
    "pmsb-btn pmsb-btn-primary",
    () => {
      const checked = checkedTransport(draft);
      if (checked.kind !== "ready") return;
      if (opts.onSaveTransport) {
        pending = true;
        actionError = "";
        paintActions();
        Promise.resolve(opts.onSaveTransport(checked.transport))
          .catch((err) => {
            actionError = err instanceof Error ? err.message : "Save failed.";
          })
          .finally(() => {
            pending = false;
            paintActions();
          });
      } else {
        savedSnippet = transportToConfigSnippet(opts.name, checked.transport);
        snippetEl.hidden = false;
        snippetEl.textContent = savedSnippet;
        draftNote.textContent = mcpMessages.readOnlyConfigNotice;
      }
    },
    { attrs: { "data-mcp-save": "" } },
  );

  const paintTools = () => {
    toolsSheet.hidden = !toolsOpen;
    if (toolsOpen) {
      replaceAll(toolsSheet, renderToolList(opts.tools));
    }
  };

  const paintProblem = () => {
    if (opts.status.kind === "failed" || (opts.status.kind === "notLoaded" && opts.status.message)) {
      problemHost.hidden = false;
      replaceAll(
        problemHost,
        renderProblemLines(
          {
            message: opts.status.message || mcpMessages.failed,
            details: opts.status.details || "",
          },
          Boolean(opts.onReconnect),
        ),
      );
    } else if (opts.status.kind === "signIn" && opts.status.details) {
      problemHost.hidden = false;
      replaceAll(
        problemHost,
        renderProblemLines({ message: mcpMessages.signIn, details: opts.status.details }, false),
      );
    } else {
      problemHost.hidden = true;
      replaceAll(problemHost);
    }
  };

  const paintTransport = () => {
    if (opts.readOnly || opts.sourceLabel) {
      replaceAll(transportHost);
      renderTransportRows(transportHost, opts.transport);
      draftNote.textContent = "";
      return;
    }
    renderTransportFields(transportHost, {
      value: draft,
      disabled: pending,
      onChange: (next) => {
        const kindChanged = next.kind !== draft.kind;
        draft = next;
        savedSnippet = "";
        snippetEl.hidden = true;
        snippetEl.textContent = "";
        if (kindChanged) paintTransport();
        paintActions();
      },
    });
  };

  const paintActions = () => {
    const checked = checkedTransport(draft);
    const changed = checked.kind === "ready" && !sameTransport(checked.transport, opts.transport);
    saveBtn.disabled = !changed || pending;

    if (!opts.readOnly && !opts.sourceLabel) {
      if (checked.kind === "missing") {
        draftNote.textContent = mcpMessages[checked.key];
      } else if (!savedSnippet) {
        draftNote.textContent = "";
      }
    }

    const rowBtns: Node[] = [];
    if (!opts.readOnly && !opts.sourceLabel) rowBtns.push(saveBtn);
    if (opts.onToggle) {
      const nextEnabled = opts.enabled === false;
      rowBtns.push(
        btn(
          nextEnabled ? mcpMessages.enable : mcpMessages.disable,
          "pmsb-btn",
          () => {
            pending = true;
            actionError = "";
            paintActions();
            Promise.resolve(opts.onToggle!(nextEnabled))
              .catch((err) => {
                actionError = err instanceof Error ? err.message : "Toggle failed.";
              })
              .finally(() => {
                pending = false;
                paintActions();
              });
          },
          { disabled: pending, attrs: { "data-mcp-toggle": "" } },
        ),
      );
    }
    signInDispose?.();
    signInDispose = null;
    if (!opts.readOnly && !opts.sourceLabel && opts.transport.kind !== "stdio") {
      if (opts.status.kind === "signIn" && opts.onSignIn) {
        signInHost.hidden = false;
        signInDispose = renderSignInRow(signInHost, {
          name: opts.name,
          signIn: "ask",
          disabled: pending,
          onStart: () => opts.onSignIn?.(),
        });
      } else if (opts.signedIn && (opts.onSignIn || opts.onSignOut)) {
        signInHost.hidden = false;
        signInDispose = renderSignInRow(signInHost, {
          name: opts.name,
          signIn: "again",
          disabled: pending,
          onStart: opts.onSignIn ? () => opts.onSignIn?.() : undefined,
          onSignOut: opts.onSignOut ? () => Promise.resolve(opts.onSignOut?.()) : undefined,
        });
      } else {
        signInHost.hidden = true;
        replaceAll(signInHost);
      }
    } else {
      signInHost.hidden = true;
      replaceAll(signInHost);
    }
    if (opts.onReconnect) {
      rowBtns.push(
        btn(mcpMessages.reconnect, "pmsb-btn", () => void opts.onReconnect?.(), {
          disabled: pending,
          attrs: { "data-mcp-reconnect": "" },
        }),
      );
    }
    replaceAll(actions, ...rowBtns);

    errorEl.hidden = !actionError;
    errorEl.textContent = actionError;
  };

  root.append(head, problemHost, signInHost, toolsRow, toolsSheet, metaHost, transportHost, draftNote, snippetEl, actions, errorEl);
  replaceAll(container, root);

  paintProblem();
  paintTools();
  paintTransport();
  paintActions();

  return () => {
    signInDispose?.();
    root.remove();
  };
}
