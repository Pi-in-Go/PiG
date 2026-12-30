// Pure DOM recovery key disclosure row/sheet ported from apps/p4/plugins/secrets/recovery-key-row.tsx.
// Does NOT invent a backend recovery-key endpoint; uses optional host callback when present
// and otherwise shows an honest status disclosure. Strict #30 CSP: zero inline styles, zero HTML sinks.

import { vaultMessages } from "./messages.ts";
import { btn, copyTextSafe, el, errorMessageOf, replaceAll } from "./types.ts";

export interface RecoveryKeyRowOptions {
  readonly isOwner?: boolean;
  readonly backend?: string;
  readonly onLoadRecoveryKey?: () => Promise<string | null>;
}

/**
 * Renders the owner-only Recovery key row. Clicking "Show" opens an inline sheet
 * that reads the key on demand (never retained in page state) or explains when
 * the current vault backend does not expose a downloadable recovery key.
 */
export function renderRecoveryKeyRow(container: HTMLElement, opts: RecoveryKeyRowOptions): () => void {
  if (opts.isOwner === false) {
    replaceAll(container);
    return () => {};
  }

  let open = false;
  let pending = false;
  let error = "";
  let keyValue: string | null | undefined = undefined;
  let copied = false;

  const root = el("div", "pmsb-list");
  root.setAttribute("data-secrets-recovery-key-row", "");

  const row = el("div", "pmsb-list-item");
  const sheet = el("div", "pmsb-sheet");
  sheet.hidden = true;

  const loadKey = async () => {
    if (!opts.onLoadRecoveryKey) {
      keyValue = null;
      paint();
      return;
    }
    pending = true;
    error = "";
    paint();
    try {
      keyValue = await opts.onLoadRecoveryKey();
    } catch (err) {
      error = errorMessageOf(err, vaultMessages.vaultUnavailable);
      keyValue = undefined;
    } finally {
      pending = false;
      paint();
    }
  };

  const paint = () => {
    replaceAll(
      row,
      el("span", "pmsb-list-item-name", vaultMessages.recoveryKey),
      btn(
        open ? vaultMessages.close : vaultMessages.recoveryKeyShow,
        "pmsb-btn",
        () => {
          open = !open;
          copied = false;
          if (open) {
            void loadKey();
          } else {
            keyValue = undefined;
            error = "";
          }
          paint();
        },
        { attrs: { "data-secrets-recovery-toggle": "" } },
      ),
    );

    sheet.hidden = !open;
    if (!open) {
      replaceAll(sheet);
      return;
    }

    const items: Node[] = [el("p", "pmsb-note", vaultMessages.recoveryKeyWhy)];
    if (pending) {
      items.push(el("p", "pmsb-muted", vaultMessages.vaultLoading));
    } else if (error) {
      const errEl = el("p", "pmsb-error", error);
      errEl.setAttribute("role", "alert");
      items.push(errEl);
    } else if (typeof keyValue === "string" && keyValue.trim()) {
      const code = el("code", "pmsb-code", keyValue);
      code.setAttribute("data-secrets-recovery-key", "");
      const copyBtn = btn(
        copied ? vaultMessages.recoveryKeyCopied : vaultMessages.recoveryKeyCopy,
        "pmsb-btn",
        () => {
          if (copyTextSafe(keyValue!)) {
            copied = true;
            paint();
          }
        },
        { attrs: { "data-secrets-recovery-copy": "" } },
      );
      items.push(code, copyBtn);
    } else {
      const note = el(
        "p",
        "pmsb-note",
        opts.backend
          ? `${vaultMessages.noRecoveryKey} (${opts.backend})`
          : vaultMessages.noRecoveryKey,
      );
      note.setAttribute("data-secrets-recovery-unavailable", "");
      items.push(note);
    }
    replaceAll(sheet, ...items);
  };

  root.append(row, sheet);
  replaceAll(container, root);
  paint();

  return () => {
    keyValue = undefined;
    root.remove();
  };
}
