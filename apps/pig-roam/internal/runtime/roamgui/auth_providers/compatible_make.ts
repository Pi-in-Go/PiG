// SPDX-License-Identifier: MIT
// "Compatible endpoint" while it is made (upstream providers/compatible-make.tsx): a server's address, the API it
// speaks and the key it takes, named by its host unless a name is typed.

import type { AuthProvidersApi } from "./api_client.ts";
import { authMessages, providerMessages as t } from "./messages.ts";
import { endpointMark } from "./provider_mark.ts";
import { inputRow, pickRow, rowForm, rowList, rowNote } from "./setup_rows.ts";
import { btn, el, replaceAll, type ProviderSetup } from "./types.ts";

/** The host of `address` as upstream names an endpoint by it; "" while it is no address. */
export function hostOf(address: string): string {
  if (!/^https?:\/\//i.test(address.trim())) return "";
  try {
    return new URL(address.trim()).host;
  } catch {
    return "";
  }
}

export function renderCompatibleMake(
  host: HTMLElement,
  opts: {
    readonly api: AuthProvidersApi;
    readonly apis: readonly string[];
    readonly back?: HTMLElement;
    readonly onMade: (made: ProviderSetup) => void;
  },
): { focus(): void } {
  let kind = opts.apis[0] ?? "";
  let named = false;
  const title = el("input", "gap-page-title");
  title.type = "text";
  title.maxLength = 200;
  title.placeholder = t.compatibleName;
  title.setAttribute("aria-label", t.name);
  title.setAttribute("data-providers-make-name", "");
  title.addEventListener("input", () => {
    named = title.value.trim() !== "";
  });
  const names = el("div", "gap-step-words");
  names.append(title, el("p", "gap-muted", t.compatibleName));
  const badge = el("span", "gap-page-mark");
  badge.append(endpointMark());
  const head = el("div", "gap-step-head");
  if (opts.back) head.append(opts.back);
  head.append(badge, names);

  const address = inputRow({
    label: t.address,
    placeholder: "http://localhost:11434/v1",
    attrs: { "data-providers-make-address": "" },
    onInput: (value) => {
      if (!named) title.value = hostOf(value);
      sync();
    },
  });
  address.input.setAttribute("inputmode", "url");
  const show = btn(authMessages.show, "gap-btn gap-btn-quiet", () => {
    const hidden = key.input.type === "password";
    key.input.type = hidden ? "text" : "password";
    show.textContent = hidden ? authMessages.hide : authMessages.show;
  });
  const key = inputRow({
    label: t.compatibleKey,
    secret: true,
    end: show,
    attrs: { "data-providers-make-key": "" },
    onInput: () => sync(),
  });
  const { form, button } = rowForm({
    label: t.compatibleName,
    submitLabel: t.make,
    attrs: { "data-providers-make": "" },
    rows: [
      rowList(
        address.row,
        pickRow({
          label: t.api,
          value: kind,
          options: opts.apis.map((value) => ({ value, label: value })),
          attrs: { "data-providers-make-api": "" },
          onPick: (value) => {
            kind = value;
          },
        }),
        key.row,
      ),
      rowNote(t.anyKeyHint),
    ],
    submit: async () => {
      const made = await opts.api.changeProvider("make", {
        address: address.input.value.trim(),
        api: kind,
        name: title.value.trim(),
        key: key.input.value,
      });
      key.input.value = "";
      if (made) opts.onMade(made);
    },
  });
  const sync = () => {
    button.disabled = !hostOf(address.input.value) || !key.input.value.trim();
  };
  sync();
  const page = el("div", "gap-page");
  page.append(head, form);
  replaceAll(host, page);
  return { focus: () => address.input.focus() };
}
