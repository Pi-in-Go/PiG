// Ported from upstream v1.10.0 plugins/backup/restore-card.tsx.
// Adds validated pig-roam-backup/v1 JSON bundle preview + explicit confirmation for POST /api/backup/import.

import { backupMessages } from "./messages.ts";
import { btn, el, errorMessageOf, formatTimestamp, replaceAll, textareaEl } from "./types.ts";

export interface BackupBundlePreview {
  readonly format: string;
  readonly exportedAt?: string;
  readonly instanceName?: string;
  readonly chordActive?: boolean;
  readonly durableActive?: boolean;
  readonly conversationCount?: number;
  readonly hasProviders: boolean;
  readonly hasPlugins: boolean;
  readonly chordArchiveCount: number;
  readonly rawJson: string;
}

export type RestoreStep =
  | { readonly kind: "where" }
  | { readonly kind: "preview"; readonly preview: BackupBundlePreview }
  | { readonly kind: "whose"; readonly targetLabel: string; readonly backups: readonly { device: string; name?: string }[] }
  | { readonly kind: "restored"; readonly importedKeys: readonly string[]; readonly result?: BackupImported };

export function parseBackupBundlePreview(raw: string): { ok: true; preview: BackupBundlePreview } | { ok: false; error: string } {
  const trimmed = String(raw || "").trim();
  if (!trimmed) return { ok: false, error: backupMessages.invalidBundle };
  let parsed: unknown;
  try {
    parsed = JSON.parse(trimmed);
  } catch {
    return { ok: false, error: backupMessages.invalidBundle };
  }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
    return { ok: false, error: backupMessages.invalidBundle };
  }
  const doc = parsed as Record<string, unknown>;
  const format = typeof doc.format === "string" ? doc.format : "";
  if (format !== "pig-roam-backup/v1") {
    return { ok: false, error: backupMessages.badFormat(format) };
  }
  const durable = doc.durable && typeof doc.durable === "object" ? (doc.durable as Record<string, unknown>) : undefined;
  const archives = Array.isArray(doc.chordArchives) ? doc.chordArchives : [];
  return {
    ok: true,
    preview: {
      format,
      exportedAt: typeof doc.exportedAt === "string" ? doc.exportedAt : undefined,
      instanceName: typeof doc.instanceName === "string" ? doc.instanceName : undefined,
      chordActive: Boolean(doc.chordActive),
      durableActive: durable ? Boolean(durable.active) : undefined,
      conversationCount: typeof durable?.conversationCount === "number" ? durable.conversationCount : undefined,
      hasProviders: Boolean(doc.providers && typeof doc.providers === "object"),
      hasPlugins: typeof doc.pluginsArchiveBase64 === "string" && doc.pluginsArchiveBase64.length > 0,
      chordArchiveCount: archives.length,
      rawJson: trimmed,
    },
  };
}

export interface BackupImported {
  readonly ok: boolean;
  readonly importedKeys?: string[];
  readonly conversations?: number;
  readonly kept?: number;
  readonly missing?: number;
  readonly pluginsMissing?: boolean;
}

export interface RestoreCardOptions {
  isOwner?: boolean;
  onExport?: () => Promise<string>;
  onImport: (rawJson: string) => Promise<BackupImported>;
  onListBackups?: (target: { type: "folder" | "radius"; machine?: string; path?: string }) => Promise<
    readonly { device: string; name?: string }[]
  >;
  onRestoreDevice?: (device: string) => Promise<void>;
}

export function renderRestoreCard(container: HTMLElement, opts: RestoreCardOptions): () => void {
  if (opts.isOwner === false) {
    const denied = el("p", "pmsb-error", backupMessages.denied);
    denied.setAttribute("data-backup-denied", "");
    replaceAll(container, denied);
    return () => denied.remove();
  }

  let step: RestoreStep = { kind: "where" };
  let bundleText = "";
  let pending = false;
  let error = "";

  const root = el("div", "pmsb-card");
  root.setAttribute("data-backup-restore", "");

  const title = el("h4", "pmsb-title", backupMessages.restoreTitle);
  const body = el("div", "pmsb-list");
  const errEl = el("p", "pmsb-error", "");
  errEl.setAttribute("role", "alert");
  errEl.hidden = true;
  root.append(title, body, errEl);
  replaceAll(container, root);

  const previewBundle = () => {
    const parsed = parseBackupBundlePreview(bundleText);
    if (!parsed.ok) {
      error = parsed.error;
      paint();
      return;
    }
    error = "";
    step = { kind: "preview", preview: parsed.preview };
    paint();
  };

  const confirmImport = async (rawJson: string) => {
    pending = true;
    error = "";
    paint();
    try {
      const res = await opts.onImport(rawJson);
      step = { kind: "restored", importedKeys: res?.importedKeys ?? [], result: res };
    } catch (err) {
      error = errorMessageOf(err, "Restore failed.");
    } finally {
      pending = false;
      paint();
    }
  };

  const runExport = async () => {
    if (!opts.onExport) return;
    pending = true;
    error = "";
    paint();
    try {
      bundleText = await opts.onExport();
    } catch (err) {
      error = errorMessageOf(err, "Export failed.");
    } finally {
      pending = false;
      paint();
    }
  };

  const paint = () => {
    const items: Node[] = [];

    if (step.kind === "where") {
      items.push(el("p", "pmsb-note", backupMessages.restoreWhy));
      const ta = textareaEl("pmsb-textarea", bundleText, {
        rows: 5,
        placeholder: '{"format":"pig-roam-backup/v1",...}',
        disabled: pending,
        attrs: { "data-backup-bundle-input": "" },
      });
      ta.addEventListener("input", () => {
        bundleText = ta.value;
      });
      items.push(ta);

      const actions = el("div", "pmsb-actions");
      actions.appendChild(
        btn(backupMessages.restorePreviewTitle, "pmsb-btn pmsb-btn-primary", previewBundle, {
          disabled: pending,
          attrs: { "data-backup-preview-btn": "" },
        }),
      );
      if (opts.onExport) {
        actions.appendChild(
          btn(pending ? backupMessages.exporting : backupMessages.exportBundle, "pmsb-btn", () => void runExport(), {
            disabled: pending,
            attrs: { "data-backup-export-btn": "" },
          }),
        );
      }
      if (opts.onListBackups) {
        actions.appendChild(
          btn(
            backupMessages.radius,
            "pmsb-btn",
            () => {
              pending = true;
              error = "";
              paint();
              void opts
                .onListBackups!({ type: "radius" })
                .then((backups) => {
                  step = { kind: "whose", targetLabel: backupMessages.radius, backups };
                })
                .catch((err) => {
                  error = errorMessageOf(err, "Failed to list backups.");
                })
                .finally(() => {
                  pending = false;
                  paint();
                });
            },
            { disabled: pending, attrs: { "data-backup-restore-radius": "" } },
          ),
        );
      }
      items.push(actions);
    } else if (step.kind === "preview") {
      const p = step.preview;
      const box = el("div", "pmsb-list");
      box.setAttribute("data-backup-preview", "");
      box.appendChild(el("strong", "pmsb-heading", backupMessages.restorePreviewTitle));
      const kv = (k: string, v: string) => {
        const row = el("div", "pmsb-kv");
        row.append(el("span", "pmsb-kv-key", k), el("span", "", v));
        return row;
      };
      box.append(
        kv("Format", p.format),
        kv("Instance", p.instanceName || "unnamed"),
        kv("Exported", formatTimestamp(p.exportedAt) || "unknown"),
        kv("Durable conversations", p.conversationCount !== undefined ? String(p.conversationCount) : "n/a"),
        kv("Providers config", p.hasProviders ? "included" : "none"),
        kv("Chord archives", String(p.chordArchiveCount)),
      );
      box.appendChild(el("p", "pmsb-note", p.hasPlugins ? "Export this device first. Import replaces all JavaScript plugin data and matching sessions; it does not merge changes." : backupMessages.noPlugins));
      items.push(box);

      const actions = el("div", "pmsb-actions");
      actions.append(
        btn(
          backupMessages.restoreConfirm,
          "pmsb-btn pmsb-btn-danger",
          () => void confirmImport(p.rawJson),
          { disabled: pending, attrs: { "data-backup-confirm-btn": "" } },
        ),
        btn(
          backupMessages.restoreCancel,
          "pmsb-btn",
          () => {
            step = { kind: "where" };
            error = "";
            paint();
          },
          { disabled: pending, attrs: { "data-backup-cancel-btn": "" } },
        ),
      );
      items.push(actions);
    } else if (step.kind === "whose") {
      if (step.backups.length === 0) {
        const none = el("p", "pmsb-note", backupMessages.restoreNone);
        none.setAttribute("data-backup-restore-none", "");
        items.push(none);
      } else {
        items.push(el("p", "pmsb-note", backupMessages.restoreWhose));
        for (const b of step.backups) {
          items.push(
            btn(
              backupMessages.restoreDevice(b.name ?? backupMessages.restoreUnnamed, b.device.slice(0, 8)),
              "pmsb-btn",
              () => {
                if (!opts.onRestoreDevice) return;
                pending = true;
                error = "";
                paint();
                void opts
                  .onRestoreDevice(b.device)
                  .then(() => {
                    step = { kind: "restored", importedKeys: [b.device] };
                  })
                  .catch((err) => {
                    error = errorMessageOf(err, "Restore failed.");
                  })
                  .finally(() => {
                    pending = false;
                    paint();
                  });
              },
              { disabled: pending, attrs: { "data-backup-restore-device": b.device } },
            ),
          );
        }
      }
      items.push(
        btn(backupMessages.restoreBack, "pmsb-btn", () => {
          step = { kind: "where" };
          paint();
        }),
      );
    } else {
      const done = el("p", "pmsb-ok", backupMessages.restoreSuccess);
      done.setAttribute("data-backup-restored", "");
      items.push(done);
      const { result } = step;
      if (result?.pluginsMissing) items.push(el("p", "pmsb-note", backupMessages.noPlugins));
      if (typeof result?.conversations === "number") {
        items.push(el("p", "pmsb-note", backupMessages.restoredConversations(result.conversations, result.kept ?? 0, result.missing ?? 0)));
      } else if (step.importedKeys.length > 0) {
        items.push(el("p", "pmsb-muted", `Imported: ${step.importedKeys.join(", ")}`));
      }
      items.push(
        btn(backupMessages.restoreBack, "pmsb-btn", () => {
          step = { kind: "where" };
          bundleText = "";
          paint();
        }),
      );
    }

    replaceAll(body, ...items);
    errEl.hidden = !error;
    errEl.textContent = error;
  };

  paint();
  return () => root.remove();
}
