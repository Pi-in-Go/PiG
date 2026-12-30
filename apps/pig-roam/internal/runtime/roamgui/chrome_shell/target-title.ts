// Port of apps/p4/plugins/chrome/target-title.tsx
// Title row for pages no app draws: icon, name, optional inline rename on Settings face, and ⚙ toggle.

import { type PageShown, type Translator, el, makeTranslator } from "./types.ts";

export interface TargetTitleOptions {
  page: Extract<PageShown, { kind: "target" }>;
  t?: Translator;
  onToggleFace?: (nextFace: "none" | "settings") => void;
  onRename?: (nextName: string) => void;
}

export function createTargetTitle(opts: TargetTitleOptions): HTMLElement {
  const t = opts.t ?? makeTranslator("en");
  const { page } = opts;
  const isSettings = page.face === "settings";
  const offered = page.choices.includes("settings");
  const onlySettings = isSettings && page.choices.length === 1;

  const row = el("div", {
    className: "pg-cs-target-title",
    attrs: { "data-target-title": "" },
  });

  const heading = el("h1", { className: "pg-cs-target-heading" });
  if (page.iconText) {
    heading.appendChild(el("span", { text: page.iconText, attrs: { "aria-hidden": "true" } }));
  }

  if (isSettings && page.editableTitle) {
    const input = el("input", {
      className: "pg-cs-target-input",
      attrs: {
        type: "text",
        "aria-label": page.name,
        "data-target-title-input": "",
      },
    });
    input.value = page.name;
    input.addEventListener("change", () => {
      const next = input.value.trim();
      if (next && opts.onRename) opts.onRename(next);
    });
    heading.appendChild(input);
  } else {
    heading.appendChild(el("span", { text: page.name }));
  }

  if (isSettings) {
    heading.appendChild(el("span", { className: "pg-cs-muted", text: ` · ${t("settings")}` }));
  }
  row.appendChild(heading);

  if (offered) {
    const gear = el("button", {
      className: isSettings ? "pg-cs-icon-btn pg-cs-gear-active" : "pg-cs-icon-btn",
      text: "⚙",
      attrs: {
        type: "button",
        "aria-label": `${t("settings")}: ${page.name}`,
        "aria-pressed": isSettings ? "true" : "false",
        disabled: onlySettings ? true : undefined,
        "data-target-settings": isSettings ? "on" : "off",
      },
    });
    gear.addEventListener("click", () => {
      if (onlySettings) return;
      opts.onToggleFace?.(isSettings ? "none" : "settings");
    });
    row.appendChild(gear);
  }

  return row;
}
