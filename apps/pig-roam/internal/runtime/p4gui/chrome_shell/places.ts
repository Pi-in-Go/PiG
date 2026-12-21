// Port of apps/p4/src/api/v1/testing/places/web.tsx
// Testing place make form (PrivateChoice) and recommended child kinds.

import { type Translator, el, makeTranslator } from "./types.ts";

export const PLACE_RECOMMENDED_KINDS: readonly string[] = ["notes", "sessions", "place"];

export interface PlaceMakeState {
  kind: "ready";
  input: { private?: boolean };
}

export interface PlaceMakeFormOptions {
  initialPrivate?: boolean;
  t?: Translator;
  onState?: (state: PlaceMakeState) => void;
}

export function createPlaceMakeForm(opts: PlaceMakeFormOptions = {}): {
  element: HTMLElement;
  isPrivate(): boolean;
  getState(): PlaceMakeState;
} {
  const t = opts.t ?? makeTranslator("en");
  let isPrivate = Boolean(opts.initialPrivate);

  const form = el("div", {
    className: "pg-cs-place-form",
    attrs: { "data-testing-place-form": "" },
  });
  form.appendChild(el("div", { className: "pg-cs-sheet-label", text: t("place") }));

  const label = el("label", { className: "pg-cs-place-toggle" });
  const checkbox = el("input", {
    attrs: {
      type: "checkbox",
      "data-place-private": "",
    },
  });
  checkbox.checked = isPrivate;
  label.appendChild(checkbox);
  label.appendChild(el("span", { text: t("private") }));
  form.appendChild(label);
  form.appendChild(el("div", { className: "pg-cs-plugins-status", text: t("privateHint") }));

  const recLabel = el("div", { className: "pg-cs-sheet-label", text: t("recommended") });
  const kindsWrap = el("div", { className: "pg-cs-place-kinds", attrs: { "data-place-recommended": "" } });
  for (const kind of PLACE_RECOMMENDED_KINDS) {
    kindsWrap.appendChild(el("span", { className: "pg-cs-kind-pill", text: kind, attrs: { "data-place-kind": kind } }));
  }
  form.appendChild(recLabel);
  form.appendChild(kindsWrap);

  function getState(): PlaceMakeState {
    return { kind: "ready", input: isPrivate ? { private: true } : {} };
  }

  checkbox.addEventListener("change", () => {
    isPrivate = Boolean(checkbox.checked);
    opts.onState?.(getState());
  });

  opts.onState?.(getState());

  return {
    element: form,
    isPrivate: () => isPrivate,
    getState,
  };
}
