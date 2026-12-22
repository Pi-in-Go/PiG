// Port of apps/p4/plugins/coding/main-header.tsx.
// Unified header row for every screen in the Coding App's main area.

import { createIcon, el, iconButton } from "./dom.ts";
import type { SettingsRouteController } from "./settings-route.ts";
import { type IconName, MSG } from "./types.ts";

export interface MainHeaderOptions {
  mark?: HTMLElement | IconName | null;
  name: string;
  titleNode?: HTMLElement;
  line?: string | HTMLElement;
  actions?: HTMLElement[];
  end?: HTMLElement | null;
  gear: "toggle" | "only" | "none";
  settings: SettingsRouteController;
  narrow?: boolean;
  onOpenRail?: () => void;
  dataAttrs?: Record<string, string>;
}

export function renderMainHeader(opts: MainHeaderOptions): HTMLElement {
  const on = opts.gear === "only" || opts.settings.shown;
  const header = el("header", {
    className: "pgc-main-header",
    dataset: { codingMainHeader: "" },
  });
  if (opts.dataAttrs) {
    for (const [k, v] of Object.entries(opts.dataAttrs)) {
      header.setAttribute(k, v);
    }
  }

  if (opts.onOpenRail) {
    const railBtn = iconButton({
      icon: "menu",
      label: MSG.openRail,
      className: opts.narrow ? "pgc-rail-btn" : "pgc-rail-btn pgc-rail-btn-desktop",
      attrs: { "data-coding-rail-toggle": "" },
      onClick: () => opts.onOpenRail?.(),
    });
    header.appendChild(railBtn);
  }

  const identity = el("div", { className: "pgc-header-identity" });
  if (opts.mark) {
    const markEl = el("span", {
      className: "pgc-title-mark",
      children: [typeof opts.mark === "string" ? createIcon(opts.mark) : opts.mark],
    });
    identity.appendChild(markEl);
  }

  const titleWrap = el("div", { className: "pgc-header-title-wrap" });
  if (opts.titleNode) {
    titleWrap.appendChild(opts.titleNode);
  } else {
    const h2 = el("h2", { className: "pgc-header-title", text: opts.name || "" });
    if (opts.settings.shown && opts.gear !== "only") {
      h2.appendChild(el("span", { className: "pgc-header-muted", text: ` · ${MSG.settings}` }));
    }
    titleWrap.appendChild(h2);
  }

  if (opts.line) {
    if (typeof opts.line === "string") {
      titleWrap.appendChild(el("span", { className: "pgc-header-line", text: opts.line }));
    } else {
      opts.line.classList.add("pgc-header-line");
      titleWrap.appendChild(opts.line);
    }
  }
  identity.appendChild(titleWrap);
  header.appendChild(identity);

  const right = el("div", { className: "pgc-header-right" });
  if (opts.actions) {
    for (const act of opts.actions) {
      right.appendChild(act);
    }
  }

  if (opts.gear !== "none") {
    const gearBtn = iconButton({
      icon: "settings",
      label: opts.name ? MSG.settingsOf(opts.name) : MSG.settings,
      className: "pgc-gear",
      pressed: on,
      disabled: opts.gear === "only",
      attrs: { "data-coding-settings-gear": on ? "on" : "off" },
      onClick:
        opts.gear === "only"
          ? undefined
          : () => {
              if (opts.settings.shown) opts.settings.close();
              else opts.settings.open();
            },
    });
    right.appendChild(gearBtn);
  }

  if (opts.end) {
    right.appendChild(opts.end);
  }

  header.appendChild(right);
  return header;
}
