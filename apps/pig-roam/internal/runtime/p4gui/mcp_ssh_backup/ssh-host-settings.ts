// Ported from upstream v1.10.0 plugins/ssh/ssh-host-settings.tsx.
// Displays status, Test connection, Connection edit/save, Sign-in summary, Host key, and confirmed Delete.

import { sshMessages } from "./messages.ts";
import { type AddressDraft, addressOf, renderAddressFields, type SshConfigAlias } from "./ssh-address-fields.ts";
import { freshSignIn, renderSignInFields, type SignInDraft } from "./ssh-sign-in-fields.ts";
import { renderDetails, renderTestPanel, type TestRun } from "./ssh-test-panel.ts";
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
  let replacing: SignInDraft | null = null;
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
  const signInHost = el("div", "pmsb-section");
  const hostKeyHost = el("div", "pmsb-section");
  const deleteHost = el("div", "pmsb-actions");
  const errEl = el("p", "pmsb-error", "");
  errEl.setAttribute("role", "alert");
  errEl.hidden = true;

  const runProbe = async () => {
    const checked = addressOf(typed);
    if (!checked) return;
    const myTicket = ++ticket;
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

  const paintAll = () => {
    const statusKind = currentRun?.status === "passed" ? "ready" : currentRun?.status === "failed" ? "unavailable" : "waiting";
    const statusText =
      currentRun?.status === "passed"
        ? sshMessages.ready
        : currentRun?.status === "failed"
          ? sshMessages.unavailable
          : "Not tested";
    const statusLine = el("p", "pmsb-note", `${sshMessages.status}: ${statusText}`);
    statusLine.setAttribute("data-ssh-status", statusKind);
    const statusItems: Node[] = [statusLine];
    if (currentRun?.status === "failed") {
      const failStep = currentRun.steps.find((s) => s.status === "failed");
      if (failStep?.details) {
        const det = renderDetails(failStep.details);
        if (det) statusItems.push(det);
      }
    }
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
      renderTestPanel(probeHost, { run: currentRun, onTrust: () => void runProbe() });
    } else {
      probeHost.hidden = true;
      replaceAll(probeHost);
    }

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
          typed = next;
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

    if (replacing && !opts.readOnly) {
      const rf = el("div", "");
      renderSignInFields(rf, {
        value: replacing,
        isOwner: opts.isOwner,
        disabled: pending,
        onChange: (next) => {
          replacing = next;
          paintAll();
        },
      });
      replaceAll(
        signInHost,
        el("h4", "pmsb-heading", sshMessages.signIn),
        rf,
        btn(sshMessages.cancel, "pmsb-btn", () => {
          replacing = null;
          paintAll();
        }),
      );
    } else {
      const items: Node[] = [
        el("h4", "pmsb-heading", sshMessages.signIn),
        el("p", "pmsb-note", sshMessages.signInSystem),
      ];
      if (!opts.readOnly) {
        items.push(
          btn(sshMessages.replaceKey, "pmsb-btn", () => {
            replacing = freshSignIn("managed");
            paintAll();
          }, { attrs: { "data-ssh-sign-in-replace": "" } }),
        );
      }
      replaceAll(signInHost, ...items);
    }

    replaceAll(
      hostKeyHost,
      el("h4", "pmsb-heading", sshMessages.hostKey),
      el("p", "pmsb-note", sshMessages.noHostKeyYet),
      !opts.readOnly
        ? btn(sshMessages.checkAgain, "pmsb-btn", () => void runProbe(), {
            disabled: pending,
            attrs: { "data-ssh-check-again": "" },
          })
        : null,
    );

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

  root.append(head, statusHost, probeHost, connHost, signInHost, hostKeyHost, deleteHost, errEl);
  replaceAll(container, root);
  paintAll();

  return () => {
    ticket++;
    root.remove();
  };
}
