// Port of apps/p4/src/web/signed-out.tsx
// EmptyState shown on canvas when signed out (no token or refused token).

import { type Translator, el, makeTranslator } from "./types.ts";

export interface SignedOutOptions {
  t?: Translator;
}

export function createSignedOutView(opts: SignedOutOptions = {}): HTMLElement {
  const t = opts.t ?? makeTranslator("en");
  const root = el("section", {
    className: "pg-cs-signed-out",
    attrs: { "data-signed-out": "", role: "region", "aria-label": t("signedOut") },
  });
  root.appendChild(el("h1", { className: "pg-cs-empty-title", text: t("signedOut") }));
  root.appendChild(el("p", { className: "pg-cs-empty-desc", text: t("signInHere") }));
  root.appendChild(el("p", { className: "pg-cs-empty-desc", text: t("ownerLink") }));
  return root;
}
