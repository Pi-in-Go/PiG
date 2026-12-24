// Ported from upstream v1.10.0 plugins/mcp/server-make.tsx.
// Validates stdio/http/sse transports, derives a suggested name, and emits ready state or a copyable mcp.json snippet.

import { mcpMessages } from "./messages.ts";
import {
  checkedTransport,
  type McpTransport,
  nameOf,
  NO_DRAFT,
  type TransportDraft,
  transportToConfigSnippet,
} from "./mcp-transport.ts";
import { renderTransportFields } from "./mcp-transport-fields.ts";
import { btn, el, inputEl, replaceAll } from "./types.ts";

export type McpMakeState =
  | { readonly kind: "ready"; readonly name: string; readonly transport: McpTransport }
  | { readonly kind: "missing"; readonly line: string };

export interface McpServerMakeOptions {
  initialDraft?: TransportDraft;
  onState?: (state: McpMakeState) => void;
  onSuggestName?: (name: string) => void;
  onCreate?: (payload: { name: string; transport: McpTransport }) => Promise<void> | void;
}

export function renderMcpServerMake(container: HTMLElement, opts: McpServerMakeOptions = {}): () => void {
  let draft: TransportDraft = opts.initialDraft ? { ...opts.initialDraft } : { ...NO_DRAFT };
  let customName = "";
  let nameEdited = false;
  let snippetText = "";
  let statusMsg = "";
  let statusIsError = false;
  let pending = false;

  const root = el("div", "pmsb-card");
  root.setAttribute("data-mcp-make", "");

  const nameField = el("label", "pmsb-field");
  nameField.appendChild(el("span", "pmsb-label", "Server name"));
  const nameInput = inputEl("text", "pmsb-input", "", {
    placeholder: "e.g. files",
    attrs: { "data-mcp-name": "" },
  });
  nameField.appendChild(nameInput);

  const fieldsHost = el("div", "pmsb-fields");
  const feedbackEl = el("p", "pmsb-note", "");
  const snippetEl = el("pre", "pmsb-code", "");
  snippetEl.setAttribute("data-mcp-snippet", "");
  snippetEl.hidden = true;

  const actions = el("div", "pmsb-actions");
  const submitBtn = btn(
    opts.onCreate ? mcpMessages.save : mcpMessages.addServer,
    "pmsb-btn pmsb-btn-primary",
    () => {
      const checked = checkedTransport(draft);
      if (checked.kind !== "ready") {
        statusMsg = mcpMessages[checked.key];
        statusIsError = true;
        updateStatus();
        return;
      }
      const effectiveName = (nameEdited ? customName : nameOf(checked.transport)).trim();
      snippetText = transportToConfigSnippet(effectiveName, checked.transport);
      if (opts.onCreate) {
        pending = true;
        updateStatus();
        Promise.resolve(opts.onCreate({ name: effectiveName, transport: checked.transport }))
          .then(() => {
            statusMsg = `Saved ${effectiveName || "server"}.`;
            statusIsError = false;
          })
          .catch((err) => {
            statusMsg = err instanceof Error ? err.message : "Failed to save server.";
            statusIsError = true;
          })
          .finally(() => {
            pending = false;
            updateStatus();
          });
      } else {
        statusMsg = mcpMessages.readOnlyConfigNotice;
        statusIsError = false;
        updateStatus();
      }
    },
    { attrs: { "data-mcp-create": "" } },
  );

  const copyBtn = btn(
    mcpMessages.copyJson,
    "pmsb-btn",
    async () => {
      const text = snippetText;
      if (!text) return;
      try {
        await navigator.clipboard.writeText(text);
        if (text === snippetText) copyBtn.textContent = mcpMessages.copied;
      } catch {
        if (text === snippetText) copyBtn.textContent = "Clipboard unavailable. Copy the snippet below.";
      }
    },
    { attrs: { "data-mcp-copy-json": "" } },
  );
  copyBtn.hidden = true;

  actions.append(submitBtn, copyBtn);
  root.append(nameField, fieldsHost, feedbackEl, actions, snippetEl);
  replaceAll(container, root);

  const updateStatus = () => {
    const checked = checkedTransport(draft);
    const suggested = checked.kind === "ready" ? nameOf(checked.transport) : "";
    if (!nameEdited) {
      customName = suggested;
      nameInput.value = suggested;
    }
    opts.onSuggestName?.(suggested);
    const effectiveName = (nameEdited ? customName : suggested).trim();

    if (checked.kind === "ready") {
      opts.onState?.({ kind: "ready", name: effectiveName, transport: checked.transport });
      submitBtn.disabled = pending;
      if (!statusMsg) {
        feedbackEl.className = "pmsb-note";
        feedbackEl.textContent = `Ready (${checked.transport.kind}${effectiveName ? ` · ${effectiveName}` : ""})`;
      } else {
        feedbackEl.className = statusIsError ? "pmsb-error" : "pmsb-note";
        feedbackEl.textContent = statusMsg;
      }
    } else {
      opts.onState?.({ kind: "missing", line: mcpMessages[checked.key] });
      submitBtn.disabled = true;
      feedbackEl.className = "pmsb-note";
      feedbackEl.textContent = mcpMessages[checked.key];
      snippetText = "";
    }

    if (snippetText) {
      snippetEl.hidden = false;
      snippetEl.textContent = snippetText;
      copyBtn.hidden = false;
      copyBtn.textContent = mcpMessages.copyJson;
    } else {
      snippetEl.hidden = true;
      snippetEl.textContent = "";
      copyBtn.hidden = true;
    }
  };

  const draftChanged = () => {
    snippetText = "";
    statusMsg = "";
    statusIsError = false;
    updateStatus();
  };

  const paintFields = () => {
    renderTransportFields(fieldsHost, {
      value: draft,
      disabled: pending,
      onChange: (next) => {
        const kindChanged = next.kind !== draft.kind;
        draft = next;
        if (kindChanged) paintFields();
        draftChanged();
      },
    });
  };

  nameInput.addEventListener("input", () => {
    nameEdited = true;
    customName = nameInput.value;
    draftChanged();
  });

  paintFields();
  updateStatus();

  return () => {
    root.remove();
  };
}
