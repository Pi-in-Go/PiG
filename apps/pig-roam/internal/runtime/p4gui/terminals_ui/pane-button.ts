// Port of upstream apps/p4/plugins/terminals/pane-button.tsx.
// Accessible icon button with label tooltip, narrow touch target sizing, and data-* hooks.

import { createIcon, el, type Icon, setBoolAttr } from "./dom-utils.ts";

export type PaneButtonProps = {
  readonly label: string;
  readonly glyph?: string;
  /** Drawn in place of a glyph. */
  readonly icon?: Icon;
  readonly onClick?: (event: MouseEvent) => void;
  readonly onKeyDown?: (event: KeyboardEvent) => void;
  readonly disabled?: boolean;
  readonly narrow?: boolean;
  readonly withTooltip?: boolean;
  readonly data?: Readonly<Record<string, string | undefined>>;
};

export function createPaneButton(props: PaneButtonProps): HTMLButtonElement {
  const btn = el("button", "pgt-btn-icon pgt-touch", {
    type: "button",
    "aria-label": props.label,
    title: props.withTooltip === false ? undefined : props.label,
    disabled: Boolean(props.disabled),
  });
  setBoolAttr(btn, "data-narrow", Boolean(props.narrow));
  if (props.data) {
    for (const [k, v] of Object.entries(props.data)) {
      if (v !== undefined) btn.setAttribute(k, v);
    }
  }
  if (props.icon) btn.append(createIcon(props.icon));
  else btn.textContent = props.glyph ?? "";
  if (props.onClick) {
    btn.addEventListener("click", (ev) => props.onClick?.(ev as MouseEvent));
  }
  if (props.onKeyDown) {
    btn.addEventListener("keydown", (ev) => props.onKeyDown?.(ev as KeyboardEvent));
  }
  return btn;
}

export function createPaneIconButton(
  props: Omit<PaneButtonProps, "withTooltip">,
): HTMLButtonElement {
  return createPaneButton({ ...props, withTooltip: false });
}
