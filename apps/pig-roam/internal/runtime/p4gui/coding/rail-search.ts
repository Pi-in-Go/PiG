// Expanded "Search" row and compact icon-only trigger for collapsed desktop rail.

import { createIcon, el, iconButton } from "./dom.ts";
import { MSG } from "./types.ts";

export interface RailSearchOptions {
  narrow?: boolean;
  active?: boolean;
  disabled?: boolean;
  onPress: () => void;
}

export function renderRailSearch(opts: RailSearchOptions): HTMLButtonElement {
  const btn = el("button", {
    className: opts.narrow ? "pgc-plain-row pgc-search-row pgc-touch" : "pgc-plain-row pgc-search-row",
    attrs: {
      type: "button",
      "aria-label": MSG.search,
      "aria-pressed": opts.active !== undefined ? String(opts.active) : undefined,
      ...(opts.disabled ? { disabled: true } : {}),
    },
    dataset: { codingSearch: "" },
    children: [
      createIcon("search"),
      el("span", { className: "pgc-rail-name", text: MSG.search }),
    ],
  });
  btn.addEventListener("click", () => {
    if (opts.disabled) return;
    opts.onPress();
  });
  return btn;
}

/** Compact rail icon-only Search trigger for collapsed desktop sidebar. */
export function renderRailSearchIcon(opts: Omit<RailSearchOptions, "narrow">): HTMLButtonElement {
  return iconButton({
    icon: "search",
    label: MSG.search,
    className: "pgc-compact-action",
    pressed: opts.active,
    disabled: opts.disabled,
    attrs: { "data-coding-search": "" },
    onClick: () => {
      if (opts.disabled) return;
      opts.onPress();
    },
  });
}
