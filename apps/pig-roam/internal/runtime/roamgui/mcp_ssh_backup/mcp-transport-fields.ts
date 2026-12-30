// Ported from upstream v1.10.0 plugins/mcp/transport-fields.tsx (with SSE transport option).
// Renders editable TransportFields and read-only TransportRows in pure CSP-strict DOM.

import { mcpMessages } from "./messages.ts";
import { draftOf, type McpTransport, type McpTransportKind, type TransportDraft } from "./mcp-transport.ts";
import { el, inputEl, replaceAll, selectEl } from "./types.ts";

export interface TransportFieldsOptions {
  value: TransportDraft;
  disabled?: boolean;
  onChange: (next: TransportDraft) => void;
}

export function renderTransportFields(container: HTMLElement, opts: TransportFieldsOptions): void {
  let value = opts.value;
  const update = (change: Partial<TransportDraft>) => {
    value = { ...value, ...change };
    opts.onChange(value);
  };
  const wrap = el("div", "pmsb-fields");
  wrap.setAttribute("data-mcp-transport", opts.value.kind);

  const kindField = el("label", "pmsb-field");
  kindField.appendChild(el("span", "pmsb-label", mcpMessages.connectsThrough));
  const kindSel = selectEl(
    "pmsb-select",
    [
      { value: "http", label: mcpMessages.http },
      { value: "sse", label: mcpMessages.sse },
      { value: "stdio", label: mcpMessages.stdio },
    ],
    opts.value.kind,
    { disabled: opts.disabled, attrs: { "data-mcp-kind": "" } },
  );
  kindSel.addEventListener("change", () => {
    const nextKind = kindSel.value as McpTransportKind;
    update({ kind: nextKind });
  });
  kindField.appendChild(kindSel);
  wrap.appendChild(kindField);

  if (opts.value.kind === "http" || opts.value.kind === "sse") {
    const urlField = el("label", "pmsb-field");
    urlField.appendChild(el("span", "pmsb-label", mcpMessages.url));
    const urlInput = inputEl("url", "pmsb-input", opts.value.url, {
      placeholder: opts.value.kind === "sse" ? mcpMessages.ssePlaceholder : mcpMessages.urlPlaceholder,
      disabled: opts.disabled,
      attrs: { "data-mcp-url": "" },
    });
    urlInput.addEventListener("input", () => {
      update({ url: urlInput.value });
    });
    urlField.appendChild(urlInput);
    wrap.appendChild(urlField);
  } else {
    const cmdField = el("label", "pmsb-field");
    cmdField.appendChild(el("span", "pmsb-label", mcpMessages.command));
    const cmdInput = inputEl("text", "pmsb-input", opts.value.command, {
      placeholder: mcpMessages.commandPlaceholder,
      disabled: opts.disabled,
      attrs: { "data-mcp-command": "" },
    });
    cmdInput.addEventListener("input", () => {
      update({ command: cmdInput.value });
    });
    cmdField.appendChild(cmdInput);
    wrap.appendChild(cmdField);

    const folderField = el("label", "pmsb-field");
    folderField.appendChild(el("span", "pmsb-label", mcpMessages.folder));
    const folderInput = inputEl("text", "pmsb-input", opts.value.folder, {
      placeholder: mcpMessages.folderPlaceholder,
      disabled: opts.disabled,
      attrs: { "data-mcp-folder": "" },
    });
    folderInput.addEventListener("input", () => {
      update({ folder: folderInput.value });
    });
    folderField.appendChild(folderInput);
    wrap.appendChild(folderField);
    wrap.appendChild(el("p", "pmsb-note", mcpMessages.stdioLine));
  }

  replaceAll(container, wrap);
}

export function renderTransportRows(container: HTMLElement, transport: McpTransport): void {
  const shown = draftOf(transport);
  const wrap = el("div", "pmsb-list");
  wrap.setAttribute("data-mcp-transport", shown.kind);

  const kv = (label: string, val: string, attr?: string) => {
    const row = el("div", "pmsb-kv");
    if (attr) row.setAttribute(attr, "");
    row.append(el("span", "pmsb-kv-key", label), el("span", "", val));
    return row;
  };

  const kindLabel =
    shown.kind === "http" ? mcpMessages.http : shown.kind === "sse" ? mcpMessages.sse : mcpMessages.stdio;
  wrap.appendChild(kv(mcpMessages.connectsThrough, kindLabel));
  if (shown.kind === "http" || shown.kind === "sse") {
    wrap.appendChild(kv(mcpMessages.url, shown.url, "data-mcp-url"));
  } else {
    wrap.appendChild(kv(mcpMessages.command, shown.command, "data-mcp-command"));
    wrap.appendChild(
      kv(mcpMessages.folder, shown.folder === "" ? mcpMessages.folderPlaceholder : shown.folder, "data-mcp-folder"),
    );
  }
  replaceAll(container, wrap);
}
