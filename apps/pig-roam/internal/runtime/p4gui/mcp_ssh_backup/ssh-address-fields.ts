// Ported from upstream v1.10.0 plugins/ssh/address-fields.tsx.
// Host, Port (default 22), User fields with owner ~/.ssh/config alias suggestions (auto-filling port & user).

import { sshMessages } from "./messages.ts";
import { el, inputEl, replaceAll } from "./types.ts";

export interface AddressDraft {
  readonly host: string;
  readonly port: string;
  readonly user: string;
}

export interface SshConfigAlias {
  readonly alias: string;
  readonly hostname?: string;
  readonly port?: number;
  readonly user?: string;
}

export const NO_ADDRESS: AddressDraft = { host: "", port: "", user: "" };

export function addressOf(
  draft: AddressDraft,
): { readonly host: string; readonly port?: number; readonly user?: string } | undefined {
  const host = draft.host.trim();
  const rawPort = draft.port.trim();
  const port = rawPort === "" ? undefined : Number(rawPort);
  if (!host || (port !== undefined && !(Number.isInteger(port) && port > 0 && port < 65_536))) {
    return undefined;
  }
  const user = draft.user.trim();
  return {
    host,
    ...(port === undefined ? {} : { port }),
    ...(user === "" ? {} : { user }),
  };
}

export interface AddressFieldsOptions {
  value: AddressDraft;
  aliases?: readonly SshConfigAlias[];
  isOwner?: boolean;
  disabled?: boolean;
  onChange: (next: AddressDraft) => void;
  onSettled?: () => void;
}

export function renderAddressFields(container: HTMLElement, opts: AddressFieldsOptions): void {
  const aliases = opts.aliases ?? [];
  const listId = "pmsb-ssh-config-aliases";

  const root = el("div", "pmsb-fields");
  root.setAttribute("data-ssh-address", "");

  const hostField = el("label", "pmsb-field");
  hostField.appendChild(el("span", "pmsb-label", sshMessages.host));
  const hostInput = inputEl("text", "pmsb-input", opts.value.host, {
    disabled: opts.disabled,
    attrs: {
      "data-ssh-host": "",
      autocomplete: "off",
      ...(aliases.length > 0 ? { list: listId } : {}),
    },
  });
  hostField.appendChild(hostInput);
  if (aliases.length > 0) {
    const dl = el("datalist", "");
    dl.id = listId;
    for (const a of aliases) {
      const opt = el("option", "");
      opt.value = a.alias;
      dl.appendChild(opt);
    }
    hostField.appendChild(dl);
  }
  hostField.appendChild(
    el("span", "pmsb-hint", opts.isOwner ? sshMessages.hostHintOwner : sshMessages.hostHint),
  );

  const portField = el("label", "pmsb-field");
  portField.appendChild(el("span", "pmsb-label", sshMessages.port));
  const portInput = inputEl("text", "pmsb-input", opts.value.port, {
    placeholder: "22",
    disabled: opts.disabled,
    attrs: { "data-ssh-port": "", inputmode: "numeric" },
  });
  portField.appendChild(portInput);

  const userField = el("label", "pmsb-field");
  userField.appendChild(el("span", "pmsb-label", sshMessages.user));
  const userInput = inputEl("text", "pmsb-input", opts.value.user, {
    disabled: opts.disabled,
    attrs: { "data-ssh-user": "", autocomplete: "off" },
  });
  userField.appendChild(userInput);

  const pickHost = (raw: string) => {
    const matched = aliases.find((a) => a.alias === raw);
    if (!matched) {
      opts.onChange({ ...opts.value, host: raw });
      return;
    }
    opts.onChange({
      host: matched.hostname || matched.alias,
      port: matched.port === undefined || matched.port === 22 ? "" : String(matched.port),
      user: matched.user ?? opts.value.user,
    });
  };

  hostInput.addEventListener("input", () => pickHost(hostInput.value));
  hostInput.addEventListener("blur", () => opts.onSettled?.());
  portInput.addEventListener("input", () => opts.onChange({ ...opts.value, port: portInput.value }));
  portInput.addEventListener("blur", () => opts.onSettled?.());
  userInput.addEventListener("input", () => opts.onChange({ ...opts.value, user: userInput.value }));

  root.append(hostField, portField, userField);
  replaceAll(container, root);
}
