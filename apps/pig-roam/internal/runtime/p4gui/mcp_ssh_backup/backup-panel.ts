// Interactive Backup inspector panel wiring:
// GET/PUT/DELETE /api/backup/settings, GET /api/backup/sessions,
// GET /api/backup/export, POST /api/backup/import, GET /api/p4/backup/commands.

import { renderRestoreCard, type BackupImported } from "./backup-restore-card.ts";
import { backupMessages } from "./messages.ts";
import { btn, el, errorMessageOf, formatTimestamp, inputEl, isAuthDeniedError, keepFocus, replaceAll, selectEl, type ShellLike } from "./types.ts";

interface BackupSettingsSnapshot {
  workspace?: string;
  backupId?: string;
  canManage?: boolean;
  enabled?: boolean;
  target?: { type?: string; settings?: { machine?: string; path?: string } } | null;
  counts?: Record<string, number>;
  machines?: Array<{ id?: string; machine?: string; name?: string }>;
}

interface BackupSessionRow {
  session: string;
  name?: string;
  state: string;
  changedAt?: number;
}

interface BackupCommandsInfo {
  plugin?: string;
  commands?: string[];
  chunkBytes?: number;
  listPageSize?: number;
}

export function mountBackupPanel(container: HTMLElement, shell: ShellLike): () => void {
  let settings: BackupSettingsSnapshot | null = null;
  let sessions: BackupSessionRow[] = [];
  let commands: BackupCommandsInfo | null = null;
  let sessionStateFilter = "synced";
  let machineInput = "";
  let folderInput = "";
  let edited = false; // the target's fields hold what the person typed, not what is stored
  let loading = false;
  let saving = false;
  // Counts loads and changes: an answer from before the latest one is out of date.
  let revision = 0;
  let error = "";
  let denied = false;
  let disposed = false;
  let restoreDispose: (() => void) | null = null;
  let restoreOwner: boolean | undefined;

  const isOwner = () => shell.getState?.()?.isOwner !== false;
  const workspace = () => String(shell.getState?.()?.activeWorkspace || "").trim();

  const root = el("div", "pmsb-pane");
  root.setAttribute("data-backup-panel", "");

  const bar = el("div", "pmsb-head");
  bar.append(
    el("h4", "pmsb-title", backupMessages.plugin),
    btn("Refresh", "pmsb-btn", () => void load(), { attrs: { "data-backup-refresh": "" } }),
  );
  const restoreHost = el("div", "");
  const settingsHost = el("div", "pmsb-card");
  const sessionsHost = el("div", "pmsb-card");
  const cmdHost = el("div", "pmsb-card");
  root.append(bar, restoreHost, settingsHost, sessionsHost, cmdHost);
  replaceAll(container, root);

  const load = async (keepError = false) => {
    if (!shell.apiFetch) return;
    const mine = ++revision;
    loading = true;
    if (!keepError) error = "";
    denied = false;
    paint();
    const ws = workspace();
    const wsQ = ws ? `?workspace=${encodeURIComponent(ws)}` : "";
    try {
      const [sRes, sessRes, cRes] = await Promise.all([
        shell.apiFetch<BackupSettingsSnapshot>(`/api/backup/settings${wsQ}`).catch((err) => {
          if (isAuthDeniedError(err)) throw err;
          return null;
        }),
        shell
          .apiFetch<{ rows?: BackupSessionRow[] }>(
            `/api/backup/sessions?state=${encodeURIComponent(sessionStateFilter)}${ws ? `&workspace=${encodeURIComponent(ws)}` : ""}`,
          )
          .catch((err) => {
            if (isAuthDeniedError(err)) throw err;
            return { rows: [] };
          }),
        shell.apiFetch<BackupCommandsInfo>("/api/p4/backup/commands").catch((err) => {
          if (isAuthDeniedError(err)) throw err;
          return null;
        }),
      ]);
      if (disposed || mine !== revision) return;
      settings = sRes;
      sessions = sessRes?.rows ?? [];
      commands = cRes;
      if (settings?.target?.settings && !edited) {
        machineInput = settings.target.settings.machine || machineInput;
        folderInput = settings.target.settings.path || folderInput;
      }
    } catch (err) {
      if (disposed || mine !== revision) return;
      denied = isAuthDeniedError(err);
      if (denied) {
        settings = null;
        sessions = [];
        commands = null;
      }
      error = denied ? backupMessages.denied : errorMessageOf(err, backupMessages.noBackupSettings);
    } finally {
      if (!disposed && mine === revision) {
        loading = false;
        paint();
      }
    }
  };

  // Runs one change of the settings at a time. A load it overtook read them too early, so it runs again.
  const change = async (fallback: string, request: () => Promise<BackupSettingsSnapshot>, done?: () => void) => {
    if (saving) return;
    saving = true;
    revision++;
    paint();
    try {
      const res = await request();
      if (disposed) return;
      settings = res;
      error = "";
      done?.();
    } catch (err) {
      if (disposed) return;
      denied = isAuthDeniedError(err);
      if (denied) {
        settings = null;
        sessions = [];
        commands = null;
      }
      error = denied ? backupMessages.denied : errorMessageOf(err, fallback);
    } finally {
      saving = false;
      if (!disposed) {
        if (loading && !denied) void load(true);
        else {
          loading = false;
          paint();
        }
      }
    }
  };

  const updateEnabled = async (enabled: boolean) => {
    if (!shell.apiFetch) return;
    await change("Failed to update backup setting.", () =>
      shell.apiFetch!<BackupSettingsSnapshot>("/api/backup/settings", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ workspace: workspace(), enabled }),
      }));
  };

  const saveTarget = async () => {
    if (!shell.apiFetch || !machineInput.trim() || !folderInput.trim()) return;
    await change("Failed to save backup target.", () =>
      shell.apiFetch!<BackupSettingsSnapshot>("/api/backup/settings", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          workspace: workspace(),
          machine: machineInput.trim(),
          folder: folderInput.trim(),
        }),
      }), () => {
      edited = false;
    });
  };

  const clearTarget = async () => {
    if (!shell.apiFetch) return;
    const ws = workspace();
    await change("Failed to clear backup target.", () =>
      shell.apiFetch!<BackupSettingsSnapshot>(
        `/api/backup/settings${ws ? `?workspace=${encodeURIComponent(ws)}` : ""}`,
        { method: "DELETE" },
      ), () => {
      machineInput = "";
      folderInput = "";
      edited = false;
    });
  };

  const exportBundle = async (): Promise<string> => {
    if (shell.fetchResponse) {
      const resp = await shell.fetchResponse("/api/backup/export");
      if (!resp.ok) throw new Error(`Export failed (${resp.status})`);
      return await resp.text();
    }
    if (!shell.apiFetch) throw new Error("Shell API unavailable.");
    const data = await shell.apiFetch<unknown>("/api/backup/export");
    return JSON.stringify(data, null, 2);
  };

  const importBundle = async (rawJson: string) => {
    if (!shell.apiFetch) throw new Error("Shell API unavailable.");
    return await shell.apiFetch<BackupImported>("/api/backup/import", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: rawJson,
    });
  };

  const paint = keepFocus(root, [
    "data-backup-machine", "data-backup-folder", "data-backup-enabled-toggle", "data-backup-save-target",
    "data-backup-clear-target", "data-backup-state-filter",
  ], () => {
    if (denied) {
      restoreDispose?.();
      restoreDispose = null;
      const deniedEl = el("p", "pmsb-error", error || backupMessages.denied);
      deniedEl.setAttribute("role", "alert");
      replaceAll(restoreHost, deniedEl);
      replaceAll(settingsHost);
      replaceAll(sessionsHost);
      replaceAll(cmdHost);
      return;
    }

    // The card holds a pasted bundle, its preview and a running import, so it stays through a refresh.
    if (!restoreDispose || restoreOwner !== isOwner()) {
      restoreDispose?.();
      restoreOwner = isOwner();
      restoreDispose = renderRestoreCard(restoreHost, {
        isOwner: restoreOwner,
        onExport: exportBundle,
        onImport: importBundle,
      });
    }

    const errorEl = error ? el("p", "pmsb-error", error) : null;
    errorEl?.setAttribute("role", "alert");
    errorEl?.setAttribute("data-backup-error", "");
    if (!settings) {
      replaceAll(settingsHost, errorEl ?? el("p", "pmsb-note", loading ? "Loading…" : backupMessages.noBackupSettings));
    } else {
      const canManage = settings.canManage !== false;
      const toggleRow = el("label", "pmsb-switch-row");
      const cb = document.createElement("input");
      cb.type = "checkbox";
      cb.checked = Boolean(settings.enabled);
      // Nothing uploads yet, so it can only be turned off, as upstream has it.
      cb.disabled = !canManage || saving || !settings.enabled;
      cb.setAttribute("data-backup-enabled-toggle", "");
      cb.addEventListener("change", () => void updateEnabled(cb.checked));
      toggleRow.append(el("span", "pmsb-label", backupMessages.enabled), cb);

      const mIn = inputEl("text", "pmsb-input", machineInput, {
        placeholder: backupMessages.machine,
        disabled: !canManage,
        attrs: { "data-backup-machine": "" },
      });
      mIn.addEventListener("input", () => {
        machineInput = mIn.value;
        edited = true;
      });
      const fIn = inputEl("text", "pmsb-input", folderInput, {
        placeholder: "/path/to/backup",
        disabled: !canManage,
        attrs: { "data-backup-folder": "" },
      });
      fIn.addEventListener("input", () => {
        folderInput = fIn.value;
        edited = true;
      });
      const row = el("div", "pmsb-actions");
      row.append(
        btn(backupMessages.chooseTarget, "pmsb-btn pmsb-btn-primary", () => void saveTarget(), {
          disabled: !canManage || saving,
          attrs: { "data-backup-save-target": "" },
        }),
        btn(backupMessages.clear, "pmsb-btn", () => void clearTarget(), {
          disabled: !canManage || saving,
          attrs: { "data-backup-clear-target": "" },
        }),
      );
      const policyNote = el("p", "pmsb-muted", backupMessages.placedPathNote);
      policyNote.setAttribute("data-backup-policy-note", "");
      const placedNodes: Node[] = [el("h4", "pmsb-heading", backupMessages.where), toggleRow];
      if (!settings.enabled) placedNodes.push(el("p", "pmsb-muted", backupMessages.enabledSoon));
      if (errorEl) placedNodes.unshift(errorEl);
      if (settings.target?.settings?.path) {
        const placed = el(
          "p",
          "pmsb-note",
          `Placed target: ${settings.target.settings.machine ? `${settings.target.settings.machine}:` : ""}${settings.target.settings.path}`,
        );
        placed.setAttribute("data-backup-placed-path", settings.target.settings.path);
        placedNodes.push(placed);
      }
      placedNodes.push(policyNote, mIn, fIn, row);
      replaceAll(settingsHost, ...placedNodes);
    }

    const filterSel = selectEl(
      "pmsb-select",
      [
        { value: "synced", label: backupMessages.sessionsSynced },
        { value: "uploading", label: backupMessages.uploading },
        { value: "retrying", label: backupMessages.sessionsRetrying },
        { value: "paused", label: backupMessages.sessionsPaused },
        { value: "stopped", label: backupMessages.sessionsStopped },
      ],
      sessionStateFilter,
      { attrs: { "data-backup-state-filter": "" } },
    );
    filterSel.addEventListener("change", () => {
      sessionStateFilter = filterSel.value;
      void load();
    });
    const sNodes: Node[] = [el("h4", "pmsb-heading", backupMessages.sessions), filterSel];
    if (sessions.length === 0) {
      sNodes.push(el("p", "pmsb-note", backupMessages.noSessions));
    } else {
      for (const s of sessions) {
        const row = el("div", "pmsb-list-item");
        row.append(
          el("span", "pmsb-list-item-name", s.name || s.session),
          el("span", "pmsb-muted", formatTimestamp(s.changedAt) || s.state),
        );
        sNodes.push(row);
      }
    }
    replaceAll(sessionsHost, ...sNodes);

    if (commands && Array.isArray(commands.commands) && commands.commands.length > 0) {
      replaceAll(
        cmdHost,
        el("h4", "pmsb-heading", backupMessages.commandsTitle),
        el("p", "pmsb-muted", commands.commands.join(", ")),
      );
      cmdHost.hidden = false;
    } else {
      replaceAll(cmdHost);
      cmdHost.hidden = true;
    }
  });

  paint();
  void load();

  return () => {
    disposed = true;
    restoreDispose?.();
    root.remove();
  };
}
