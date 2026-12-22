// Port of apps/p4/plugins/chrome/compact-tip.tsx
// Keeps the wrapped control mounted across compact/expanded modes so focus stays stable.

import { el } from "./types.ts";

export interface CompactTipOptions {
  label: string;
  shown: boolean;
  control: HTMLElement;
}

export interface CompactTipHandle {
  element: HTMLElement;
  setShown(shown: boolean): void;
  setLabel(label: string): void;
}

export function createCompactTip(opts: CompactTipOptions): CompactTipHandle {
  const wrap = el("span", {
    className: "pg-cs-tip-wrap",
    attrs: { "data-tip-enabled": opts.shown ? "true" : "false" },
  });
  const tip = el("span", {
    className: "pg-cs-tip-popup",
    text: opts.label,
    attrs: { role: "tooltip", "data-compact-tip": "" },
  });
  if (!opts.shown) tip.setAttribute("aria-hidden", "true");
  wrap.appendChild(opts.control);
  wrap.appendChild(tip);

  return {
    element: wrap,
    setShown(shown: boolean) {
      wrap.setAttribute("data-tip-enabled", shown ? "true" : "false");
      if (shown) tip.removeAttribute("aria-hidden");
      else tip.setAttribute("aria-hidden", "true");
    },
    setLabel(label: string) {
      tip.textContent = label;
    },
  };
}
