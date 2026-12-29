// Port of apps/p4/plugins/chrome/chrome-menu.tsx
// Renders connection status (when not connected) and compact Plugins chip for apps with OwnBar.

import { type ChipState, type ConnectionStatus, type OwnBarContext, type Translator, el, formatCount, makeTranslator } from "./types.ts";

export interface ChromeMenuOptions {
  ownBar?: OwnBarContext;
  t?: Translator;
  onOpenPlugins?: () => void;
}

export function chipLabel(chip: ChipState, t: Translator): string {
  switch (chip.kind) {
    case "failed":
      return t("applyFailed");
    case "restart":
      return t("restartNeeded");
    case "changed": {
      const n = chip.count ?? 0;
      return formatCount(n, "1 plugin changed", `${n} plugins changed`);
    }
    default:
      return "";
  }
}

export function createConnectionBadge(conn: ConnectionStatus | undefined, t: Translator): HTMLElement | null {
  if (!conn || conn.kind === "connected") return null;
  const label = conn.kind === "connecting" ? t("connecting") : t("offline");
  return el("span", {
    className: `pg-cs-conn pg-cs-conn-${conn.kind}`,
    text: label,
    attrs: { role: "status", "data-connection-status": conn.kind },
  });
}

export function createPluginsChip(
  chip: ChipState,
  opts: { compact?: boolean; t?: Translator; onClick?: () => void } = {}
): HTMLElement | null {
  if (!chip || chip.kind === "none") return null;
  const t = opts.t ?? makeTranslator("en");
  const fullLabel = chipLabel(chip, t);
  const compactText = chip.kind === "failed" ? "!" : chip.kind === "restart" ? "↻" : String(chip.count ?? 0);
  const btn = el("button", {
    className: `pg-cs-chip pg-cs-chip-${chip.kind}`,
    text: opts.compact ? compactText : fullLabel,
    attrs: {
      type: "button",
      "aria-label": fullLabel,
      title: fullLabel,
      "data-plugins-chip": chip.kind,
    },
  });
  if (opts.onClick) {
    btn.addEventListener("click", opts.onClick);
  }
  return btn;
}

export function createChromeMenu(opts: ChromeMenuOptions): HTMLElement | null {
  if (!opts.ownBar) return null;
  const t = opts.t ?? makeTranslator("en");
  const wrap = el("div", {
    className: "pg-cs-chrome-menu",
    attrs: { "data-chrome-menu": "" },
  });
  const connBadge = createConnectionBadge(opts.ownBar.connection, t);
  if (connBadge) wrap.appendChild(connBadge);
  const chip = createPluginsChip(opts.ownBar.chip, {
    compact: true,
    t,
    onClick: opts.onOpenPlugins,
  });
  if (chip) wrap.appendChild(chip);
  return wrap;
}
