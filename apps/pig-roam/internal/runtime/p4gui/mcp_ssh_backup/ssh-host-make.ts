// Ported from upstream v1.10.0 plugins/ssh/ssh-host-make.tsx.
// Address + Sign-in + Test connection (POST /api/ssh/test) with overlap-safe sequence ticketing and Save anyway.

import { sshMessages } from "./messages.ts";
import { type AddressDraft, addressOf, NO_ADDRESS, renderAddressFields, type SshConfigAlias } from "./ssh-address-fields.ts";
import { freshSignIn, renderSignInFields, type SignInDraft } from "./ssh-sign-in-fields.ts";
import { renderTestPanel, type StepName, type TestRun } from "./ssh-test-panel.ts";
import { btn, el, errorMessageOf, inputEl, replaceAll } from "./types.ts";

export function stepPassed(run: TestRun, name: StepName): boolean {
  return run.steps.some((s) => s.step === name && s.status === "passed");
}

export interface SshProbeResponse {
  reachable: boolean;
  host: string;
  port: number;
  latencyMs: number;
  error?: string;
}

export interface SshHostMakeOptions {
  aliases?: readonly SshConfigAlias[];
  isOwner?: boolean;
  onProbe: (addr: { host: string; port?: number }) => Promise<TestRun>;
  onSave: (payload: { alias: string; hostname: string; user: string; port: number }) => Promise<void>;
  onCancel?: () => void;
}

export function renderSshHostMake(container: HTMLElement, opts: SshHostMakeOptions): () => void {
  let address: AddressDraft = { ...NO_ADDRESS };
  let alias = "";
  let aliasEdited = false;
  let signIn: SignInDraft = freshSignIn("system");
  let currentRun: TestRun | null = null;
  let saveAnyway = false;
  let pending = false;
  let error = "";
  let ticket = 0;

  const root = el("div", "pmsb-card");
  root.setAttribute("data-ssh-make", "");

  const aliasField = el("label", "pmsb-field");
  aliasField.appendChild(el("span", "pmsb-label", sshMessages.alias));
  const aliasInput = inputEl("text", "pmsb-input", "", {
    placeholder: "user@host",
    attrs: { "data-ssh-alias": "" },
  });
  aliasField.appendChild(aliasInput);

  const addrHost = el("div", "");
  const signInHost = el("div", "");
  const actions = el("div", "pmsb-actions");
  const probeHost = el("div", "");
  const anywayHost = el("div", "pmsb-list");
  const errEl = el("p", "pmsb-error", "");
  errEl.setAttribute("role", "alert");
  errEl.hidden = true;

  const testBtn = btn(
    sshMessages.test,
    "pmsb-btn",
    () => void runProbe(),
    { attrs: { "data-ssh-test-run": "" } },
  );
  const saveBtn = btn(
    sshMessages.save,
    "pmsb-btn pmsb-btn-primary",
    () => void saveHost(),
    { attrs: { "data-ssh-save": "" } },
  );

  const syncAliasSuggestion = () => {
    if (aliasEdited) return;
    const h = address.host.trim();
    const u = address.user.trim();
    alias = h ? (u ? sshMessages.nameFrom(u, h) : h) : "";
    aliasInput.value = alias;
  };

  const runProbe = async () => {
    const checked = addressOf(address);
    if (!checked) return;
    const myTicket = ++ticket;
    pending = true;
    error = "";
    paintControls();
    try {
      const run = await opts.onProbe({ host: checked.host, ...(checked.port ? { port: checked.port } : {}) });
      if (myTicket !== ticket) return;
      currentRun = run;
    } catch (err) {
      if (myTicket !== ticket) return;
      error = errorMessageOf(err, "Probe failed.");
    } finally {
      if (myTicket === ticket) {
        pending = false;
        paintControls();
      }
    }
  };

  const saveHost = async () => {
    const checked = addressOf(address);
    if (!checked) {
      error = sshMessages.invalidAddress;
      paintControls();
      return;
    }
    pending = true;
    error = "";
    paintControls();
    try {
      await opts.onSave({
        alias: alias.trim() || checked.host,
        hostname: checked.host,
        user: checked.user || "",
        port: checked.port ?? 22,
      });
    } catch (err) {
      error = errorMessageOf(err, "Failed to save SSH host.");
    } finally {
      pending = false;
      paintControls();
    }
  };

  const invalidateRun = () => {
    ticket++;
    currentRun = null;
    saveAnyway = false;
  };

  const paintAddress = () => {
    renderAddressFields(addrHost, {
      value: address,
      aliases: opts.aliases,
      isOwner: opts.isOwner,
      disabled: pending,
      onChange: (next) => {
        const hostOrPortChanged = next.host !== address.host || next.port !== address.port;
        address = next;
        syncAliasSuggestion();
        if (hostOrPortChanged) invalidateRun();
        paintControls();
      },
    });
  };

  const paintSignIn = () => {
    renderSignInFields(signInHost, {
      value: signIn,
      isOwner: opts.isOwner,
      disabled: pending,
      onChange: (next) => {
        signIn = next;
        paintSignIn();
        paintControls();
      },
    });
  };

  const paintControls = () => {
    const checked = addressOf(address);
    const passed = currentRun !== null && currentRun.status === "passed";
    const failed = currentRun !== null && currentRun.status === "failed";
    testBtn.disabled = !checked || pending;
    testBtn.textContent = pending ? sshMessages.testing : sshMessages.test;
    saveBtn.disabled = !checked || pending || (!passed && !saveAnyway);

    if (currentRun) {
      probeHost.hidden = false;
      renderTestPanel(probeHost, {
        run: currentRun,
        onTrust: () => void runProbe(),
      });
    } else {
      probeHost.hidden = true;
      replaceAll(probeHost);
    }

    if (failed && !saveAnyway) {
      anywayHost.hidden = false;
      replaceAll(
        anywayHost,
        el("p", "pmsb-note", sshMessages.saveAnywayHint),
        btn(
          sshMessages.saveAnyway,
          "pmsb-btn",
          () => {
            saveAnyway = true;
            paintControls();
          },
          { attrs: { "data-ssh-save-anyway": "" } },
        ),
      );
    } else {
      anywayHost.hidden = true;
      replaceAll(anywayHost);
    }

    errEl.hidden = !error;
    errEl.textContent = error;
  };

  aliasInput.addEventListener("input", () => {
    aliasEdited = true;
    alias = aliasInput.value;
  });

  actions.append(testBtn, saveBtn);
  if (opts.onCancel) actions.appendChild(btn(sshMessages.cancel, "pmsb-btn", opts.onCancel));

  root.append(aliasField, addrHost, signInHost, actions, probeHost, anywayHost, errEl);
  replaceAll(container, root);

  paintAddress();
  paintSignIn();
  paintControls();

  return () => {
    ticket++;
    root.remove();
  };
}
