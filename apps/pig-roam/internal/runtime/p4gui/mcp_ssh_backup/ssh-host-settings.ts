// Ported from upstream v1.10.0 plugins/ssh/ssh-host-settings.tsx.
// Address registry settings, TCP reachability and confirmed deletion.

import { sshMessages } from "./messages.ts";
import { type AddressDraft, addressOf, renderAddressFields, type SshConfigAlias } from "./ssh-address-fields.ts";
import { renderTestPanel, type TestRun } from "./ssh-test-panel.ts";
import { btn, el, errorMessageOf, replaceAll } from "./types.ts";

export interface SshHostRecord {
  readonly id: string;
  readonly alias?: string;
  readonly hostname: string;
  readonly user?: string;
  readonly port: number;
  readonly createdAt?: string;
  readonly updatedAt?: string;
}

export interface SshHostSettingsOptions {
  host: SshHostRecord;
  aliases?: readonly SshConfigAlias[];
  isOwner?: boolean;
  readOnly?: boolean;
  lastRun?: TestRun | null;
  onProbe: (addr: { id?: string; host: string; port?: number }) => Promise<TestRun>;
  onSaveAddress: (payload: { id: string; alias: string; hostname: string; user: string; port: number }) => Promise<void>;
  onDelete?: (id: string) => Promise<void>;
  onClose?: () => void;
}

export function renderSshHostSettings(container: HTMLElement, opts: SshHostSettingsOptions): () => void {
  const saved: AddressDraft = {
    host: opts.host.hostname,
    port: opts.host.port && opts.host.port !== 22 ? String(opts.host.port) : "",
    user: opts.host.user || "",
  };
  let typed: AddressDraft = { ...saved };
  let currentRun: TestRun | null = opts.lastRun ?? null;
  let confirmDelete = false;
  let pending = false;
  let error = "";
  let ticket = 0;

  const root = el("div", "pmsb-card");
  root.setAttribute("data-ssh-settings", opts.readOnly ? "read" : opts.host.id);

  const head = el("div", "pmsb-head");
  head.appendChild(el("h4", "pmsb-title", opts.host.alias || opts.host.hostname));
  if (opts.onClose) head.appendChild(btn(sshMessages.cancel, "pmsb-btn", opts.onClose));

  const statusHost = el("div", "pmsb-list");
  const probeHost = el("div", "");
  const connHost = el("div", "pmsb-section");
  const deleteHost = el("div", "pmsb-actions");
  const errEl = el("p", "pmsb-error", "");
  errEl.setAttribute("role", "alert");
  errEl.hidden = true;

  const runProbe = async () => {
    const checked = addressOf(typed);
    if (!checked) return;
    const myTicket = ++ticket;
    currentRun = null;
    pending = true;
    error = "";
    paintAll();
    try {
      const run = await opts.onProbe({
        id: opts.host.id,
        host: checked.host,
        ...(checked.port ? { port: checked.port } : {}),
      });
      if (myTicket !== ticket) return;
      currentRun = run;
    } catch (err) {
      if (myTicket !== ticket) return;
      error = errorMessageOf(err, "Probe failed.");
    } finally {
      if (myTicket === ticket) {
        pending = false;
        paintAll();
      }
    }
  };

  const saveAddress = async () => {
    const checked = addressOf(typed);
    if (!checked) {
      error = sshMessages.invalidAddress;
      paintAll();
      return;
    }
    pending = true;
    error = "";
    paintAll();
    try {
      await opts.onSaveAddress({
        id: opts.host.id,
        alias: opts.host.alias || checked.host,
        hostname: checked.host,
        user: checked.user || "",
        port: checked.port ?? 22,
      });
    } catch (err) {
      error = errorMessageOf(err, "Save failed.");
    } finally {
      pending = false;
      paintAll();
    }
  };

  const paintStatus = () => {
    const statusKind = currentRun?.status === "passed" ? "ready" : currentRun?.status === "failed" ? "unavailable" : "waiting";
    const statusText =
      currentRun?.status === "passed"
        ? "TCP reachable"
        : currentRun?.status === "failed"
          ? sshMessages.unavailable
          : "Not tested";
    const statusLine = el("p", "pmsb-note", `${sshMessages.status}: ${statusText}`);
    statusLine.setAttribute("data-ssh-status", statusKind);
    const statusItems: Node[] = [statusLine];
    if (!opts.readOnly) {
      statusItems.push(
        btn(pending ? sshMessages.testing : sshMessages.test, "pmsb-btn", () => void runProbe(), {
          disabled: pending || !addressOf(typed),
          attrs: { "data-ssh-test-run": "" },
        }),
      );
    }
    replaceAll(statusHost, ...statusItems);

    if (currentRun) {
      probeHost.hidden = false;
      renderTestPanel(probeHost, { run: currentRun });
    } else {
      probeHost.hidden = true;
      replaceAll(probeHost);
    }

  };

  const paintAll = () => {
    paintStatus();
    if (opts.readOnly) {
      replaceAll(
        connHost,
        el("h4", "pmsb-heading", sshMessages.connection),
        el("p", "pmsb-note", `${sshMessages.host}: ${opts.host.hostname}`),
        el("p", "pmsb-note", `${sshMessages.port}: ${opts.host.port || 22}`),
        opts.host.user ? el("p", "pmsb-note", `${sshMessages.user}: ${opts.host.user}`) : null,
      );
    } else {
      const addrFields = el("div", "");
      renderAddressFields(addrFields, {
        value: typed,
        aliases: opts.aliases,
        isOwner: opts.isOwner,
        disabled: pending,
        onChange: (next) => {
          if (next.host !== typed.host || next.port !== typed.port) currentRun = null;
          typed = next;
          paintStatus();
          paintSaveBtn();
        },
      });
      const checked = addressOf(typed);
      const changed =
        Boolean(checked) &&
        (typed.host.trim() !== saved.host ||
          typed.port.trim() !== saved.port ||
          typed.user.trim() !== saved.user);
      const saveBtn = btn(sshMessages.save, "pmsb-btn pmsb-btn-primary", () => void saveAddress(), {
        disabled: !changed || pending,
        attrs: { "data-ssh-save-address": "" },
      });
      const paintSaveBtn = () => {
        const c = addressOf(typed);
        const diff =
          Boolean(c) &&
          (typed.host.trim() !== saved.host ||
            typed.port.trim() !== saved.port ||
            typed.user.trim() !== saved.user);
        saveBtn.disabled = !diff || pending;
      };
      replaceAll(connHost, el("h4", "pmsb-heading", sshMessages.connection), addrFields, saveBtn);
    }

    if (!opts.readOnly && opts.onDelete) {
      if (confirmDelete) {
        replaceAll(
          deleteHost,
          btn(
            sshMessages.confirmDelete,
            "pmsb-btn pmsb-btn-danger",
            () => {
              pending = true;
              paintAll();
              void opts.onDelete!(opts.host.id).catch((err) => {
                error = errorMessageOf(err, "Delete failed.");
                pending = false;
                confirmDelete = false;
                paintAll();
              });
            },
            { disabled: pending, attrs: { "data-ssh-delete-confirm": "" } },
          ),
          btn(sshMessages.cancel, "pmsb-btn", () => {
            confirmDelete = false;
            paintAll();
          }),
        );
      } else {
        replaceAll(
          deleteHost,
          btn(
            sshMessages.deleteHost,
            "pmsb-btn pmsb-btn-danger",
            () => {
              confirmDelete = true;
              paintAll();
            },
            { attrs: { "data-ssh-delete": "" } },
          ),
        );
      }
    } else {
      replaceAll(deleteHost);
    }

    errEl.hidden = !error;
    errEl.textContent = error;
  };

  root.append(head, statusHost, probeHost, connHost, el("p", "pmsb-note", sshMessages.tcpOnlyNote), deleteHost, errEl);
  replaceAll(container, root);
  paintAll();

  return () => {
    ticket++;
    root.remove();
  };
}
