// Port of apps/p4/plugins/chrome/add-plugin.tsx
// Inline Add Plugin helper with strict client-side source validation,
// preview ticket/generation tracking, and injectable lookup/install/cancel callbacks.
// Note: does NOT call nonexistent server endpoints; when no host handler is wired,
// displays clear manual install guidance.

import { type Translator, el, hasControlChars, makeTranslator } from "./types.ts";

export interface AddPluginPreview {
  kind: "ready" | "refused";
  ticket?: string;
  name?: string;
  version?: string;
  reason?: string;
  requires?: string[];
}

export interface AddPluginOptions {
  t?: Translator;
  onLookup?: (source: string) => Promise<AddPluginPreview>;
  onInstall?: (ticket: string, enabledRequires: string[]) => Promise<{ ok: boolean; error?: string }>;
  onCancel?: (ticket: string) => Promise<void> | void;
  onInstalled?: () => void;
}

export interface AddPluginHandle {
  element: HTMLElement;
  isOpen(): boolean;
  open(): void;
  close(): void;
  dispose(): void;
}

export function validatePluginSource(raw: string): { ok: true; source: string } | { ok: false; reason: string } {
  if (typeof raw !== "string") return { ok: false, reason: "Enter a plugin source." };
  if (hasControlChars(raw)) return { ok: false, reason: "Source must not contain control characters." };
  const source = raw.trim();
  if (!source) return { ok: false, reason: "Enter a plugin source." };
  if (/^(javascript|data|vbscript):/i.test(source)) {
    return { ok: false, reason: "Unsupported plugin source scheme." };
  }
  return { ok: true, source };
}

export function createAddPluginHelper(opts: AddPluginOptions = {}): AddPluginHandle {
  const t = opts.t ?? makeTranslator("en");
  let expanded = false;
  let sourceText = "";
  let generation = 0;
  let pending = false;
  let errorMsg = "";
  let lookedSource = "";
  let preview: AddPluginPreview | null = null;
  let selectedRequires = new Set<string>();
  const waitingTickets = new Set<string>();
  let disposed = false;

  const root = el("div", {
    className: "pg-cs-add-plugin",
    attrs: { "data-chrome-add-plugin-wrap": "" },
  });

  function declineTicket(ticket: string | undefined) {
    if (!ticket) return;
    if (waitingTickets.delete(ticket)) {
      void opts.onCancel?.(ticket);
    }
  }

  function clearPendingTickets() {
    generation += 1;
    for (const tk of waitingTickets) void opts.onCancel?.(tk);
    waitingTickets.clear();
  }

  function close() {
    if (!expanded) return;
    expanded = false;
    clearPendingTickets();
    preview = null;
    lookedSource = "";
    errorMsg = "";
    render();
  }

  function open() {
    if (expanded) return;
    expanded = true;
    errorMsg = "";
    render();
  }

  async function runLookup() {
    if (pending || disposed) return;
    const check = validatePluginSource(sourceText);
    if (!check.ok) {
      errorMsg = check.reason;
      preview = null;
      render();
      return;
    }
    if (!opts.onLookup) {
      errorMsg = "";
      preview = null;
      render();
      return;
    }
    if (preview?.kind === "ready" && preview.ticket) declineTicket(preview.ticket);
    preview = null;
    errorMsg = "";
    pending = true;
    const gen = generation;
    render();
    try {
      const next = await opts.onLookup(check.source);
      if (disposed || gen !== generation) {
        if (next.kind === "ready" && next.ticket) void opts.onCancel?.(next.ticket);
        return;
      }
      if (next.kind === "ready" && next.ticket) waitingTickets.add(next.ticket);
      lookedSource = check.source;
      preview = next;
      selectedRequires = new Set(next.requires ?? []);
    } catch (err) {
      if (disposed || gen !== generation) return;
      errorMsg = err instanceof Error && err.message ? err.message : "Lookup failed.";
    } finally {
      if (!disposed) {
        pending = false;
        render();
      }
    }
  }

  async function runInstall() {
    if (pending || disposed || preview?.kind !== "ready" || !preview.ticket || !opts.onInstall) return;
    const ticket = preview.ticket;
    waitingTickets.delete(ticket);
    pending = true;
    errorMsg = "";
    render();
    try {
      const res = await opts.onInstall(ticket, Array.from(selectedRequires));
      if (disposed) return;
      if (!res.ok) {
        errorMsg = res.error || "Install failed.";
        render();
        return;
      }
      preview = null;
      lookedSource = "";
      sourceText = "";
      expanded = false;
      opts.onInstalled?.();
    } catch (err) {
      if (disposed) return;
      errorMsg = err instanceof Error && err.message ? err.message : "Install failed.";
    } finally {
      if (!disposed) {
        pending = false;
        render();
      }
    }
  }

  function render() {
    const nodes: HTMLElement[] = [];
    const toggleBtn = el("button", {
      className: "pg-cs-row",
      attrs: {
        type: "button",
        "aria-expanded": expanded ? "true" : "false",
        "data-chrome-add-plugin": "",
      },
    });
    toggleBtn.appendChild(el("span", { text: `+ ${t("addPlugin")}` }));
    toggleBtn.appendChild(el("span", { text: expanded ? "▾" : "▸", attrs: { "aria-hidden": "true" } }));
    toggleBtn.addEventListener("click", () => {
      if (expanded) close();
      else open();
    });
    nodes.push(toggleBtn);

    if (expanded) {
      const panel = el("div", {
        className: "pg-cs-add-plugin-panel",
        attrs: { "data-chrome-add-plugin-panel": "" },
      });
      panel.appendChild(el("div", { className: "pg-cs-plugins-status", text: t("addPluginHint") }));

      const inputRow = el("div", { className: "pg-cs-add-plugin-row" });
      const input = el("input", {
        className: "pg-cs-target-input pg-cs-add-plugin-input",
        attrs: {
          type: "text",
          value: sourceText,
          placeholder: t("addPluginPlaceholder"),
          "aria-label": t("addPlugin"),
          "data-chrome-add-plugin-input": "",
        },
      });
      input.value = sourceText;
      input.addEventListener("input", () => {
        sourceText = input.value;
        if (preview && sourceText.trim() !== lookedSource) {
          if (preview.kind === "ready" && preview.ticket) declineTicket(preview.ticket);
          preview = null;
          render();
        }
      });
      inputRow.appendChild(input);

      const lookupBtn = el("button", {
        className: "pg-cs-icon-btn",
        text: t("lookUp"),
        attrs: {
          type: "button",
          disabled: pending || !opts.onLookup ? true : undefined,
          "data-chrome-add-plugin-lookup": "",
        },
      });
      lookupBtn.addEventListener("click", () => {
        void runLookup();
      });
      inputRow.appendChild(lookupBtn);
      panel.appendChild(inputRow);

      if (!opts.onLookup) {
        panel.appendChild(
          el("p", {
            className: "pg-cs-plugins-status",
            text: t("addPluginManualNote"),
            attrs: { "data-chrome-add-plugin-manual": "" },
          })
        );
      }

      if (errorMsg) {
        panel.appendChild(
          el("p", {
            className: "pg-cs-error-line",
            text: errorMsg,
            attrs: { role: "alert", "data-chrome-add-plugin-error": "" },
          })
        );
      }

      if (preview && sourceText.trim() === lookedSource) {
        if (preview.kind === "refused") {
          panel.appendChild(
            el("p", {
              className: "pg-cs-error-line",
              text: preview.reason || "Source refused.",
              attrs: { role: "alert", "data-chrome-add-plugin-refused": "" },
            })
          );
        } else {
          const prevBox = el("div", {
            className: "pg-cs-add-plugin-preview",
            attrs: { "data-chrome-add-plugin-preview": "" },
          });
          prevBox.appendChild(
            el("div", {
              text: `${preview.name ?? lookedSource}${preview.version ? ` v${preview.version}` : ""}`,
            })
          );
          if (preview.requires && preview.requires.length > 0) {
            for (const req of preview.requires) {
              const label = el("label", { className: "pg-cs-place-toggle" });
              const cb = el("input", { attrs: { type: "checkbox" } });
              cb.checked = selectedRequires.has(req);
              cb.addEventListener("change", () => {
                if (cb.checked) selectedRequires.add(req);
                else selectedRequires.delete(req);
              });
              label.appendChild(cb);
              label.appendChild(el("span", { text: req }));
              prevBox.appendChild(label);
            }
          }
          if (opts.onInstall) {
            const installBtn = el("button", {
              className: "pg-cs-icon-btn pg-cs-btn-primary",
              text: t("install"),
              attrs: {
                type: "button",
                disabled: pending ? true : undefined,
                "data-chrome-add-plugin-install": "",
              },
            });
            installBtn.addEventListener("click", () => {
              void runInstall();
            });
            prevBox.appendChild(installBtn);
          }
          panel.appendChild(prevBox);
        }
      }

      nodes.push(panel);
    }

    root.replaceChildren(...nodes);
  }

  render();

  return {
    element: root,
    isOpen: () => expanded,
    open,
    close,
    dispose() {
      disposed = true;
      clearPendingTickets();
      root.replaceChildren();
    },
  };
}
