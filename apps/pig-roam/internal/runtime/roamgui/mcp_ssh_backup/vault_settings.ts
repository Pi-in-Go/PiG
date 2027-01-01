// Pure DOM Vault & Secrets inspector sub-panel for @pig-roam/gui-mcp-ssh-backup.
// Strictly wired to verified endpoints ONLY:
//   GET    /api/secrets          -> { secrets: SecretMeta[], backend, count }
//   POST   /api/secrets          -> { key, value } -> { ok, key, maskedValue }
//   DELETE /api/secrets?key=...  -> { ok, key }
//   GET    /api/p4/secrets/vault-selection (optional read-only metadata)
// Never renders plaintext secret values; clears secret inputs immediately on submit.
// Fails closed on 401/403. Strict #30 CSP: zero inline styles, zero HTML string sinks.

import { vaultMessages } from "./messages.ts";
import { renderRecoveryKeyRow } from "./recovery_key.ts";
import {
  btn,
  el,
  errorMessageOf,
  formatTimestamp,
  inputEl,
  isAuthDeniedError,
  keepFocus,
  replaceAll,
  type ShellLike,
} from "./types.ts";

export interface SecretMetaEntry {
  readonly key: string;
  readonly maskedValue: string;
  readonly updatedAt?: string;
  readonly source?: string;
}

export interface VaultSelectionMeta {
  readonly selectionAvailable?: boolean;
  readonly keyPresent?: boolean;
  readonly primaryVaultName?: string;
  readonly fileVaultKind?: string;
  readonly secretValuesExposed?: boolean;
}

export function mountVaultPanel(container: HTMLElement, shell: ShellLike): () => void {
  let secrets: SecretMetaEntry[] = [];
  let backend = "";
  let selection: VaultSelectionMeta | null = null;
  let selectionLoading = false;
  let newKey = "";
  let newValue = "";
  let confirmDeleteKey: string | null = null;
  let loading = false;
  let saving = false;
  let error = "";
  let denied = false;
  let notice = "";
  let disposed = false;
  let recoveryDispose: (() => void) | null = null;
  let recoveryFor = "";
  let latestLoad = 0;

  const isOwner = () => shell.getState?.()?.isOwner !== false;

  const root = el("div", "pmsb-pane");
  root.setAttribute("data-secrets-vault-panel", "");

  const bar = el("div", "pmsb-head");
  const refreshBtn = btn("Refresh", "pmsb-btn", () => void load(), {
    attrs: { "data-secrets-refresh": "" },
  });
  bar.append(el("h4", "pmsb-title", vaultMessages.vault), refreshBtn);

  const summaryHost = el("div", "pmsb-card");
  const formHost = el("div", "pmsb-card");
  const listHost = el("div", "pmsb-card");
  const recoveryHost = el("div", "");
  root.append(bar, summaryHost, formHost, listHost, recoveryHost);
  replaceAll(container, root);

  const load = async () => {
    if (!shell.apiFetch) return;
    const mine = ++latestLoad;
    loading = true;
    selection = null;
    selectionLoading = false;
    error = "";
    denied = false;
    paint();
    try {
      const secRes = await shell.apiFetch<{ secrets?: SecretMetaEntry[]; backend?: string; count?: number }>(
        "/api/secrets",
      );
      if (disposed || mine !== latestLoad) return;
      secrets = Array.isArray(secRes?.secrets) ? secRes.secrets : [];
      backend = String(secRes?.backend ?? "");
      selection = null;
      selectionLoading = true;
      loading = false;
      paint();
    } catch (err) {
      if (disposed || mine !== latestLoad) return;
      denied = isAuthDeniedError(err);
      secrets = [];
      backend = "";
      selection = null;
      selectionLoading = false;
      error = denied ? vaultMessages.denied : errorMessageOf(err, vaultMessages.inventoryFailed);
      loading = false;
      paint();
      return;
    }

    // Request optional read-only vault metadata only after /api/secrets finishes
    // (opening the secrets list can initialize a runtime vault while metadata deliberately does not)
    // and without blocking the rendered secrets list.
    void shell.apiFetch<VaultSelectionMeta>("/api/p4/secrets/vault-selection").then(
      (selRes) => {
        if (disposed || mine !== latestLoad) return;
        selection = selRes && typeof selRes === "object" ? selRes : null;
        selectionLoading = false;
        paint();
      },
      (err) => {
        if (disposed || mine !== latestLoad) return;
        selectionLoading = false;
        if (isAuthDeniedError(err)) {
          denied = true;
          secrets = [];
          backend = "";
          selection = null;
          error = vaultMessages.denied;
        } else {
          selection = null;
        }
        paint();
      },
    );
  };

  const saveSecret = async () => {
    if (!shell.apiFetch || saving) return;
    const key = newKey.trim();
    const value = newValue;
    if (!key) {
      error = vaultMessages.keyRequired;
      paint();
      return;
    }
    if (!value) {
      error = vaultMessages.valueRequired;
      paint();
      return;
    }
    saving = true;
    error = "";
    notice = "";
    // Clear plaintext from memory/draft before repainting.
    newValue = "";
    paint();
    try {
      const res = await shell.apiFetch<{ ok?: boolean; key?: string; maskedValue?: string }>("/api/secrets", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ key, value }),
      });
      if (disposed) return;
      newKey = "";
      notice = `Saved ${res?.key || key} (${res?.maskedValue || "••••••••"}).`;
      await load();
    } catch (err) {
      if (disposed) return;
      denied = isAuthDeniedError(err);
      if (denied) {
        latestLoad++;
        secrets = [];
        backend = "";
        selection = null;
        selectionLoading = false;
        error = vaultMessages.denied;
      } else {
        error = errorMessageOf(err, vaultMessages.vaultFailed);
      }
    } finally {
      if (!disposed) {
        saving = false;
        paint();
      }
    }
  };

  const deleteSecret = async (key: string) => {
    if (!shell.apiFetch || saving) return;
    saving = true;
    error = "";
    notice = "";
    paint();
    try {
      await shell.apiFetch(`/api/secrets?key=${encodeURIComponent(key)}`, {
        method: "DELETE",
      });
      if (disposed) return;
      confirmDeleteKey = null;
      notice = `Deleted ${key}.`;
      await load();
    } catch (err) {
      if (disposed) return;
      denied = isAuthDeniedError(err);
      if (denied) {
        latestLoad++;
        secrets = [];
        backend = "";
        selection = null;
        selectionLoading = false;
        error = vaultMessages.denied;
      } else {
        error = errorMessageOf(err, vaultMessages.vaultFailed);
      }
    } finally {
      if (!disposed) {
        saving = false;
        paint();
      }
    }
  };

  const paint = keepFocus(root, [
    "data-secrets-key-input", "data-secrets-value-input", "data-secrets-save-btn", "data-secrets-delete",
    "data-secrets-delete-confirm",
  ], () => {
    refreshBtn.disabled = loading || saving;

    if (denied) {
      recoveryDispose?.();
      recoveryDispose = null;
      const deniedEl = el("p", "pmsb-error", error || vaultMessages.denied);
      deniedEl.setAttribute("role", "alert");
      deniedEl.setAttribute("data-secrets-denied", "");
      replaceAll(summaryHost, deniedEl);
      replaceAll(formHost);
      replaceAll(listHost);
      replaceAll(recoveryHost);
      formHost.hidden = true;
      listHost.hidden = true;
      recoveryHost.hidden = true;
      return;
    }

    formHost.hidden = false;
    listHost.hidden = false;
    recoveryHost.hidden = false;

    const summaryNodes: Node[] = [el("h4", "pmsb-heading", vaultMessages.currentVault)];
    const kv = (k: string, v: string, attr?: string) => {
      const r = el("div", "pmsb-kv");
      const val = el("span", "", v);
      if (attr) val.setAttribute(attr, "");
      r.append(el("span", "pmsb-kv-key", k), val);
      return r;
    };
    summaryNodes.push(kv("Backend", backend || (loading ? "loading…" : "unavailable"), "data-secrets-backend"));
    if (loading || selectionLoading) {
      summaryNodes.push(kv("Vault status", "loading…", "data-secrets-vault-status"));
    } else if (!selection || typeof selection.selectionAvailable !== "boolean") {
      summaryNodes.push(kv("Vault status", vaultMessages.vaultStatusUnavailable, "data-secrets-vault-status"));
    } else if (!selection.selectionAvailable) {
      summaryNodes.push(kv("Vault status", vaultMessages.vaultStatusClosed, "data-secrets-vault-status"));
    } else {
      const primaryName = typeof selection.primaryVaultName === "string" ? selection.primaryVaultName.trim() : "";
      if (primaryName) {
        summaryNodes.push(kv("Vault", primaryName, "data-secrets-primary-vault"));
      }
      const statusText =
        selection.keyPresent === true
          ? vaultMessages.vaultStatusOpenKeyPresent
          : selection.keyPresent === false
            ? vaultMessages.vaultStatusOpenKeyMissing
            : vaultMessages.vaultStatusOpen;
      summaryNodes.push(kv("Vault status", statusText, "data-secrets-vault-status"));
    }
    summaryNodes.push(el("p", "pmsb-muted", vaultMessages.metadataOnlyNote));
    if (notice) {
      const nEl = el("p", "pmsb-ok", notice);
      nEl.setAttribute("data-secrets-notice", "");
      summaryNodes.push(nEl);
    }
    if (error) {
      const eEl = el("p", "pmsb-error", error);
      eEl.setAttribute("role", "alert");
      summaryNodes.push(eEl);
    }
    replaceAll(summaryHost, ...summaryNodes);

    const keyInput = inputEl("text", "pmsb-input", newKey, {
      placeholder: "API_KEY_NAME",
      disabled: saving,
      attrs: { "data-secrets-key-input": "", autocomplete: "off" },
    });
    keyInput.addEventListener("input", () => {
      newKey = keyInput.value;
    });
    const valInput = inputEl("password", "pmsb-input", newValue, {
      placeholder: "Secret value (never shown again)",
      disabled: saving,
      attrs: { "data-secrets-value-input": "", autocomplete: "new-password" },
    });
    valInput.addEventListener("input", () => {
      newValue = valInput.value;
    });
    const saveBtn = btn(
      saving ? "Saving…" : vaultMessages.saveSecret,
      "pmsb-btn pmsb-btn-primary",
      () => void saveSecret(),
      { disabled: saving, attrs: { "data-secrets-save-btn": "" } },
    );
    const saveActions = el("div", "pmsb-actions");
    saveActions.appendChild(saveBtn);
    replaceAll(
      formHost,
      el("h4", "pmsb-heading", vaultMessages.addSecret),
      keyInput,
      valInput,
      saveActions,
    );

    const listNodes: Node[] = [el("h4", "pmsb-heading", `${vaultMessages.inventory} (${secrets.length})`)];
    if (loading && secrets.length === 0) {
      listNodes.push(el("p", "pmsb-muted", vaultMessages.inventoryLoading));
    } else if (secrets.length === 0) {
      const empty = el("p", "pmsb-note", `${vaultMessages.noSecrets}. ${vaultMessages.noSecretsDetail}`);
      empty.setAttribute("data-secrets-empty", "");
      listNodes.push(empty);
    } else {
      for (const s of secrets) {
        const row = el("div", "pmsb-list-item");
        row.setAttribute("data-secrets-row", s.key);
        const main = el("div", "pmsb-list-item-main");
        const metaParts = [s.maskedValue || "••••••••"];
        if (s.source) metaParts.push(s.source);
        if (s.updatedAt) metaParts.push(formatTimestamp(s.updatedAt));
        main.append(el("span", "pmsb-list-item-name", s.key), el("span", "pmsb-muted", metaParts.join(" · ")));

        const actions = el("div", "pmsb-actions");
        if (confirmDeleteKey === s.key) {
          actions.append(
            btn(
              vaultMessages.confirmDelete,
              "pmsb-btn pmsb-btn-danger",
              () => void deleteSecret(s.key),
              { disabled: saving, attrs: { "data-secrets-delete-confirm": s.key } },
            ),
            btn(
              vaultMessages.cancel,
              "pmsb-btn",
              () => {
                confirmDeleteKey = null;
                paint();
              },
              { disabled: saving },
            ),
          );
        } else {
          actions.append(
            btn(
              vaultMessages.deleteSecret,
              "pmsb-btn pmsb-btn-danger",
              () => {
                confirmDeleteKey = s.key;
                paint();
              },
              { disabled: saving, attrs: { "data-secrets-delete": s.key } },
            ),
          );
        }
        row.append(main, actions);
        listNodes.push(row);
      }
    }
    replaceAll(listHost, ...listNodes);

    const recovery = `${isOwner()} ${backend}`;
    if (!recoveryDispose || recovery !== recoveryFor) {
      recoveryDispose?.();
      recoveryFor = recovery;
      recoveryDispose = renderRecoveryKeyRow(recoveryHost, { isOwner: isOwner(), backend });
    }
  });

  paint();
  void load();

  return () => {
    disposed = true;
    newValue = "";
    recoveryDispose?.();
    root.remove();
  };
}
