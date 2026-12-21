// Ported from upstream v1.10.0 plugins/ssh/sign-in-fields.tsx.
// Offers Password, Pi's key (managed), Paste a private key, and (owners only) This machine's SSH setup.

import { sshMessages } from "./messages.ts";
import { btn, copyTextSafe, el, inputEl, replaceAll, textareaEl } from "./types.ts";

export interface StagedKey {
  readonly handle: string;
  readonly publicKey: string;
  readonly type: string;
  readonly fingerprint: string;
}

export type SignInMethod = "password" | "managed" | "pasted" | "system";

export interface SignInDraft {
  readonly method: SignInMethod;
  readonly password: string;
  readonly passwordHandle: string | undefined;
  readonly managed: StagedKey | undefined;
  readonly install: boolean;
  readonly installPassword: string;
  readonly installHandle: string | undefined;
  readonly pasted: string;
  readonly passphrase: string;
  readonly pastedKey: StagedKey | undefined;
  readonly identityFile: string;
}

export function freshSignIn(method: SignInMethod): SignInDraft {
  return {
    method,
    password: "",
    passwordHandle: undefined,
    managed: undefined,
    install: false,
    installPassword: "",
    installHandle: undefined,
    pasted: "",
    passphrase: "",
    pastedKey: undefined,
    identityFile: "",
  };
}

export function signInComplete(draft: SignInDraft): boolean {
  switch (draft.method) {
    case "password":
      return draft.passwordHandle !== undefined || draft.password !== "";
    case "managed":
      return (
        draft.managed !== undefined &&
        (!draft.install || draft.installHandle !== undefined || draft.installPassword !== "")
      );
    case "pasted":
      return draft.pastedKey !== undefined || draft.pasted.trim() !== "";
    case "system":
      return true;
  }
}

export function renderPublicKey(publicKey: string): HTMLElement {
  const line = publicKey.trim();
  const cmd = `mkdir -p ~/.ssh && chmod 700 ~/.ssh && echo '${line}' >> ~/.ssh/authorized_keys && chmod 600 ~/.ssh/authorized_keys`;
  const box = el("div", "pmsb-list");
  box.appendChild(el("span", "pmsb-label", sshMessages.publicKey));
  const row = el("div", "pmsb-row");
  const codeWrap = el("code", "pmsb-code", line);
  codeWrap.setAttribute("data-ssh-public-key", "");
  const copy = btn(sshMessages.publicKey, "pmsb-btn", () => {
    copyTextSafe(line);
    copy.textContent = sshMessages.copied;
  });
  row.append(codeWrap, copy);
  const installCmd = el("pre", "pmsb-code", cmd);
  installCmd.setAttribute("data-ssh-install-command", "");
  box.append(row, el("span", "pmsb-hint", sshMessages.publicKeyHint), installCmd);
  return box;
}

export interface SignInFieldsOptions {
  value: SignInDraft;
  isOwner?: boolean;
  disabled?: boolean;
  onChange: (next: SignInDraft) => void;
  onManaged?: () => void;
}

export function renderSignInFields(container: HTMLElement, opts: SignInFieldsOptions): void {
  const { value } = opts;
  const methods: readonly SignInMethod[] = opts.isOwner
    ? ["password", "managed", "pasted", "system"]
    : ["password", "managed", "pasted"];
  const labels: Record<SignInMethod, string> = {
    password: sshMessages.signInPassword,
    managed: sshMessages.signInManaged,
    pasted: sshMessages.signInPasted,
    system: sshMessages.signInSystem,
  };

  const root = el("div", "pmsb-fields");
  root.setAttribute("data-ssh-sign-in", value.method);

  const radioGroup = el("div", "pmsb-list");
  radioGroup.setAttribute("role", "radiogroup");
  radioGroup.setAttribute("aria-label", sshMessages.signIn);
  radioGroup.setAttribute("data-ssh-methods", "");

  for (const method of methods) {
    const label = el("label", "pmsb-radio-row");
    const radio = document.createElement("input");
    radio.type = "radio";
    radio.name = "pmsb-ssh-method";
    radio.value = method;
    radio.checked = value.method === method;
    radio.disabled = Boolean(opts.disabled);
    radio.setAttribute("data-ssh-method", method);
    radio.addEventListener("change", () => {
      opts.onChange({ ...value, method });
      if (method === "managed" && value.managed === undefined) opts.onManaged?.();
    });
    label.append(radio, el("span", "", labels[method]));
    radioGroup.appendChild(label);
  }
  root.appendChild(radioGroup);

  const fields = el("div", "pmsb-fields");
  if (value.method === "password") {
    if (value.passwordHandle !== undefined) {
      const saved = el("p", "pmsb-note", sshMessages.passwordSaved);
      saved.setAttribute("data-ssh-password-saved", "");
      fields.append(
        saved,
        btn(
          sshMessages.replacePassword,
          "pmsb-btn",
          () => opts.onChange({ ...value, passwordHandle: undefined }),
          { attrs: { "data-ssh-password-replace": "" } },
        ),
      );
    } else {
      const f = el("label", "pmsb-field");
      f.appendChild(el("span", "pmsb-label", sshMessages.password));
      const inp = inputEl("password", "pmsb-input", value.password, {
        disabled: opts.disabled,
        attrs: { "data-ssh-password": "", autocomplete: "new-password" },
      });
      inp.addEventListener("input", () => opts.onChange({ ...value, password: inp.value }));
      f.append(inp, el("span", "pmsb-hint", sshMessages.passwordHint));
      fields.appendChild(f);
    }
  } else if (value.method === "managed") {
    if (value.managed) fields.appendChild(renderPublicKey(value.managed.publicKey));
    const cbLabel = el("label", "pmsb-radio-row");
    const cb = document.createElement("input");
    cb.type = "checkbox";
    cb.checked = value.install;
    cb.disabled = Boolean(opts.disabled);
    cb.setAttribute("data-ssh-install", "");
    cb.addEventListener("change", () => opts.onChange({ ...value, install: cb.checked }));
    cbLabel.append(cb, el("span", "", sshMessages.install));
    fields.appendChild(cbLabel);

    if (value.install) {
      const f = el("label", "pmsb-field");
      f.appendChild(el("span", "pmsb-label", sshMessages.password));
      const inp = inputEl("password", "pmsb-input", value.installPassword, {
        disabled: opts.disabled,
        attrs: { "data-ssh-install-password": "", autocomplete: "off" },
      });
      inp.addEventListener("input", () =>
        opts.onChange({ ...value, installPassword: inp.value, installHandle: undefined }),
      );
      f.append(inp, el("span", "pmsb-hint", sshMessages.installHint));
      fields.appendChild(f);
    }
  } else if (value.method === "pasted") {
    if (value.pastedKey) {
      const facts = el("p", "pmsb-note", sshMessages.keyFacts(value.pastedKey.type, value.pastedKey.fingerprint));
      facts.setAttribute("data-ssh-pasted-facts", "");
      fields.append(
        facts,
        btn(
          sshMessages.replaceKey,
          "pmsb-btn",
          () => opts.onChange({ ...value, pastedKey: undefined }),
          { attrs: { "data-ssh-key-replace": "" } },
        ),
      );
    } else {
      const kf = el("label", "pmsb-field");
      kf.appendChild(el("span", "pmsb-label", sshMessages.privateKey));
      const ta = textareaEl("pmsb-textarea", value.pasted, {
        rows: 5,
        disabled: opts.disabled,
        attrs: { "data-ssh-private-key": "", autocomplete: "off", spellcheck: "false" },
      });
      ta.addEventListener("input", () => opts.onChange({ ...value, pasted: ta.value }));
      kf.append(ta, el("span", "pmsb-hint", sshMessages.privateKeyHint));
      const pf = el("label", "pmsb-field");
      pf.appendChild(el("span", "pmsb-label", sshMessages.passphrase));
      const pi = inputEl("password", "pmsb-input", value.passphrase, {
        disabled: opts.disabled,
        attrs: { "data-ssh-passphrase": "", autocomplete: "off" },
      });
      pi.addEventListener("input", () => opts.onChange({ ...value, passphrase: pi.value }));
      pf.appendChild(pi);
      fields.append(kf, pf);
    }
  } else {
    const f = el("label", "pmsb-field");
    f.appendChild(el("span", "pmsb-label", sshMessages.identityFile));
    const inp = inputEl("text", "pmsb-input", value.identityFile, {
      disabled: opts.disabled,
      attrs: { "data-ssh-identity-file": "", autocomplete: "off" },
    });
    inp.addEventListener("input", () => opts.onChange({ ...value, identityFile: inp.value }));
    f.append(inp, el("span", "pmsb-hint", sshMessages.identityFileHint));
    fields.appendChild(f);
  }

  root.appendChild(fields);
  replaceAll(container, root);
}
