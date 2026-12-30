// Faithful pure-DOM port of upstream v1.10.0 apps/p4/plugins/login-import/{contract.web.ts,import-logins.tsx}.
// Backed by verified owner-only endpoints:
// - GET /api/login-import/sources
// - GET /api/shell-env/status
// Fails closed on 401/403 and never displays secret values or prefixes.

import type { AuthProvidersApi } from "./api_client.ts";
import { providerLabelOf } from "./api_client.ts";
import { loginImportMessages } from "./messages.ts";
import {
  btn,
  el,
  errorTextOf,
  isAuthRefusal,
  replaceAll,
  type LoginFoundSource,
  type LoginSourceSummary,
  type ShellEnvStatusResponse,
} from "./types.ts";

/** Upstream login-import web contract token (pi.login-import / import-logins). */
export const LOGIN_IMPORT_CONTRACT = {
  plugin: "pi.login-import",
  component: "import-logins",
} as const;

export interface ImportLoginsOptions {
  readonly api: AuthProvidersApi;
  readonly isOwner?: boolean;
  readonly onImportRows?: (rows: readonly string[]) => Promise<{ readonly made: number; readonly gone: boolean }>;
}

function sourcePlace(source: LoginFoundSource): string {
  return source.kind === "env" ? source.variable : loginImportMessages.fromPi;
}

/**
 * Renders the owner's login import card with checkbox toggles (all ticked by default),
 * Look for logins / Import selected actions, shell env probe, and fail-closed 401/403 handling.
 */
export function renderImportLoginsCard(container: HTMLElement, opts: ImportLoginsOptions): () => void {
  if (opts.isOwner === false) {
    const empty = el("div", "gap-section");
    empty.setAttribute("data-login-import-denied", "");
    empty.appendChild(el("p", "gap-muted", loginImportMessages.ownerOnly));
    replaceAll(container, empty);
    return () => {};
  }

  let found: readonly LoginSourceSummary[] | undefined;
  let changed = new Map<string, boolean>();
  let pending = false;
  let errorMsg = "";
  let authDenied = false;
  let outcome: { readonly made: number; readonly gone: boolean } | undefined;
  let shellStatus: ShellEnvStatusResponse | undefined;
  let disposed = false;

  const isTicked = (row: LoginSourceSummary) => changed.get(row.row) ?? true;
  const pickedRows = () => (found ?? []).filter(isTicked);

  const look = async () => {
    pending = true;
    errorMsg = "";
    outcome = undefined;
    changed = new Map();
    paint();
    try {
      const res = await opts.api.fetchLoginImportSources();
      if (disposed) return;
      found = Array.isArray(res?.sources) ? res.sources : [];
      authDenied = false;
    } catch (err) {
      if (disposed) return;
      found = undefined;
      shellStatus = undefined;
      authDenied = isAuthRefusal(err);
      errorMsg = errorTextOf(err, "Failed to scan login sources.");
    } finally {
      pending = false;
      paint();
    }
  };

  const probeShell = async () => {
    pending = true;
    errorMsg = "";
    paint();
    try {
      const status = await opts.api.fetchShellEnvStatus(true);
      if (disposed) return;
      shellStatus = status;
      authDenied = false;
    } catch (err) {
      if (disposed) return;
      shellStatus = undefined;
      found = undefined;
      authDenied = isAuthRefusal(err);
      errorMsg = errorTextOf(err, "Failed to probe login shell.");
    } finally {
      pending = false;
      paint();
    }
  };

  const importSelected = async () => {
    const picked = pickedRows();
    if (picked.length === 0) return;
    pending = true;
    errorMsg = "";
    paint();
    try {
      if (!opts.onImportRows) {
        throw new Error("Login import action is not configured.");
      }
      outcome = await opts.onImportRows(picked.map((r) => r.row));
      if (disposed) return;
      found = undefined;
      changed = new Map();
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        found = undefined;
        shellStatus = undefined;
        authDenied = true;
      }
      errorMsg = errorTextOf(err, "Import failed.");
    } finally {
      pending = false;
      paint();
    }
  };

  const paint = () => {
    if (disposed) return;
    const card = el("section", "gap-section gap-card");
    card.setAttribute("data-login-import", "");
    card.appendChild(el("h3", "gap-title", loginImportMessages.title));
    card.appendChild(el("p", "gap-muted", loginImportMessages.why));

    if (authDenied) {
      const denied = el("p", "gap-error", errorMsg || loginImportMessages.ownerOnly);
      denied.setAttribute("data-login-import-denied", "");
      card.appendChild(denied);
      replaceAll(container, card);
      return;
    }

    if (found !== undefined) {
      if (found.length === 0) {
        const none = el("p", "gap-muted", loginImportMessages.nothing);
        none.setAttribute("data-login-import-nothing", "");
        card.appendChild(none);
      } else {
        const list = el("div", "gap-import-rows");
        for (const row of found) {
          const item = el("div", "gap-import-row");
          item.setAttribute("data-login-import-row", row.providerType);

          const label = el("label", "gap-check-label");
          const cb = document.createElement("input");
          cb.type = "checkbox";
          cb.checked = isTicked(row);
          cb.setAttribute("data-login-import-check", row.row);
          cb.addEventListener("change", () => {
            changed.set(row.row, cb.checked);
            paint();
          });

          const [first, ...also] = row.sources;
          const providerName = providerLabelOf(row.providerType);
          const sourceText =
            first?.kind === "env"
              ? loginImportMessages.fromVariable(first.variable)
              : loginImportMessages.apiKey;
          label.append(cb, el("span", "gap-row-label", `${providerName} · ${sourceText}`));
          item.appendChild(label);

          const detail = el("div", "gap-import-detail");
          if (first) {
            const desc = el(
              "span",
              "gap-muted",
              first.kind === "env"
                ? `${row.redacted} · ${loginImportMessages.follows}`
                : `${sourcePlace(first)} · ${row.redacted} · ${loginImportMessages.copy}`,
            );
            if (first.kind === "env") desc.setAttribute("data-login-import-follows", "");
            detail.appendChild(desc);
          } else {
            detail.appendChild(el("span", "gap-muted", loginImportMessages.redactedNote));
          }
          if (also.length > 0) {
            detail.appendChild(
              el("span", "gap-muted", loginImportMessages.alsoIn(also.map(sourcePlace).join(", "))),
            );
          }
          item.appendChild(detail);
          list.appendChild(item);
        }
        card.appendChild(list);
      }
    }

    if (outcome) {
      const done = el(
        "p",
        "gap-ok",
        outcome.gone ? loginImportMessages.gone : loginImportMessages.imported(outcome.made),
      );
      done.setAttribute("data-login-import-done", "");
      card.appendChild(done);
    }

    if (errorMsg) {
      const errEl = el("p", "gap-error", errorMsg);
      errEl.setAttribute("data-login-import-error", "");
      card.appendChild(errEl);
    }

    const actions = el("div", "gap-actions");
    if (found === undefined || found.length === 0) {
      const lookBtn = btn(
        pending ? loginImportMessages.looking : loginImportMessages.look,
        "gap-btn gap-btn-secondary",
        () => void look(),
      );
      lookBtn.disabled = pending;
      lookBtn.setAttribute("data-login-import-look", "");
      actions.appendChild(lookBtn);
    } else {
      const pickedCount = pickedRows().length;
      if (opts.onImportRows) {
        const goBtn = btn(
          loginImportMessages.import,
          "gap-btn gap-btn-primary",
          () => void importSelected(),
        );
        goBtn.disabled = pending || pickedCount === 0;
        goBtn.setAttribute("data-login-import-go", "");
        actions.appendChild(goBtn);
      } else {
        const readOnlyNote = el("span", "gap-muted", "Read-only discovery; configure logins in Providers or CLI.");
        readOnlyNote.setAttribute("data-login-import-readonly", "");
        actions.appendChild(readOnlyNote);
      }

      const rescanBtn = btn(loginImportMessages.look, "gap-btn gap-btn-quiet", () => void look());
      rescanBtn.disabled = pending;
      actions.appendChild(rescanBtn);
    }

    const probeBtn = btn(loginImportMessages.probeShell, "gap-btn gap-btn-quiet", () => void probeShell());
    probeBtn.disabled = pending;
    probeBtn.setAttribute("data-login-import-probe", "");
    actions.appendChild(probeBtn);
    card.appendChild(actions);

    if (shellStatus) {
      const statusBox = el("div", "gap-shell-status");
      statusBox.setAttribute("data-shell-env-status", "");
      statusBox.appendChild(el("strong", "", loginImportMessages.shellStatusTitle));
      statusBox.appendChild(
        el("span", "gap-muted", `${shellStatus.shell} · ${shellStatus.platform} · ${shellStatus.readKind}`),
      );
      const entries = Object.entries(shellStatus.variables || {});
      const configured = entries.filter(([, present]) => present).map(([k]) => k);
      statusBox.appendChild(
        el(
          "span",
          "gap-muted",
          configured.length > 0 ? `Detected: ${configured.join(", ")}` : "No provider env vars set.",
        ),
      );
      card.appendChild(statusBox);
    }

    replaceAll(container, card);
  };

  paint();
  return () => {
    disposed = true;
  };
}
