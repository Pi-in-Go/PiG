// Port of upstream apps/p4/plugins/terminals/key-row.tsx.
// Two-row mobile/touch shortcut bar: Ctrl (sticky), Alt (sticky), Esc, Tab, Paste,
// and arrow keys (← ↑ ↓ →). Preserves terminal input focus on pointerdown.

import { el } from "./dom-utils.ts";
import { MESSAGES } from "./messages.ts";
import type { KeyInput, StickyModifiers } from "./types.ts";

export const NONE_MODIFIERS: StickyModifiers = { ctrl: false, alt: false };

export type KeyRowProps = {
  readonly modifiers: StickyModifiers;
  readonly onModifiers: (next: StickyModifiers) => void;
  readonly onKey: (input: KeyInput) => void;
  readonly onPaste: () => void;
};

type RowKeySpec = {
  readonly label: "esc" | "tabKey" | "left" | "up" | "down" | "right";
  readonly code: string;
  readonly glyph: string;
};

const NAMED_KEYS: readonly RowKeySpec[] = [
  { label: "esc", code: "Escape", glyph: "" },
  { label: "tabKey", code: "Tab", glyph: "" },
];

const ARROW_KEYS: readonly RowKeySpec[] = [
  { label: "left", code: "ArrowLeft", glyph: "←" },
  { label: "up", code: "ArrowUp", glyph: "↑" },
  { label: "down", code: "ArrowDown", glyph: "↓" },
  { label: "right", code: "ArrowRight", glyph: "→" },
];

export type KeyRowHandle = {
  readonly element: HTMLElement;
  setModifiers: (next: StickyModifiers) => void;
};

function keepFocus(ev: Event): void {
  if (typeof ev.preventDefault === "function") ev.preventDefault();
}

export function createKeyRow(props: KeyRowProps): KeyRowHandle {
  let state: StickyModifiers = { ...props.modifiers };

  const bar = el("div", "pgt-keys", {
    role: "toolbar",
    "aria-label": MESSAGES.keys,
    "data-terminal-keys": "",
  });

  const ctrlBtn = el("button", "pgt-key", {
    type: "button",
    "data-terminal-key": "ctrl",
    "aria-pressed": String(state.ctrl),
  });
  ctrlBtn.textContent = MESSAGES.ctrl;

  const altBtn = el("button", "pgt-key", {
    type: "button",
    "data-terminal-key": "alt",
    "aria-pressed": String(state.alt),
  });
  altBtn.textContent = MESSAGES.alt;

  function syncModButtons(): void {
    ctrlBtn.setAttribute("aria-pressed", String(state.ctrl));
    altBtn.setAttribute("aria-pressed", String(state.alt));
  }

  function setModifiers(next: StickyModifiers): void {
    state = { ctrl: Boolean(next.ctrl), alt: Boolean(next.alt) };
    syncModButtons();
  }

  function updateModifiers(next: StickyModifiers): void {
    setModifiers(next);
    props.onModifiers(state);
  }

  ctrlBtn.addEventListener("pointerdown", keepFocus);
  ctrlBtn.addEventListener("click", () => {
    updateModifiers({ ctrl: !state.ctrl, alt: state.alt });
  });

  altBtn.addEventListener("pointerdown", keepFocus);
  altBtn.addEventListener("click", () => {
    updateModifiers({ ctrl: state.ctrl, alt: !state.alt });
  });

  const makeKeyButton = (spec: RowKeySpec): HTMLButtonElement => {
    const label = MESSAGES[spec.label];
    const btn = el("button", "pgt-key", {
      type: "button",
      "aria-label": label,
      "data-terminal-key": spec.code,
    });
    btn.textContent = spec.glyph || label;
    btn.addEventListener("pointerdown", keepFocus);
    btn.addEventListener("click", () => {
      const held = { ...state };
      props.onKey({ code: spec.code, key: spec.code, ctrl: held.ctrl, alt: held.alt });
      if (held.ctrl || held.alt) updateModifiers(NONE_MODIFIERS);
    });
    return btn;
  };

  bar.append(ctrlBtn, altBtn);
  for (const spec of NAMED_KEYS) bar.append(makeKeyButton(spec));

  const pasteBtn = el("button", "pgt-key", {
    type: "button",
    "data-terminal-paste": "",
  });
  pasteBtn.textContent = MESSAGES.paste;
  pasteBtn.addEventListener("pointerdown", keepFocus);
  pasteBtn.addEventListener("click", () => props.onPaste());
  bar.append(pasteBtn);

  for (const spec of ARROW_KEYS) bar.append(makeKeyButton(spec));

  return { element: bar, setModifiers };
}

export function formatTmuxKeyName(input: KeyInput): string {
  const base =
    input.code === "Escape" ? "Escape" :
    input.code === "Tab" ? "Tab" :
    input.code === "Enter" ? "Enter" :
    input.code === "Backspace" ? "BSpace" :
    input.code === "ArrowUp" ? "Up" :
    input.code === "ArrowDown" ? "Down" :
    input.code === "ArrowLeft" ? "Left" :
    input.code === "ArrowRight" ? "Right" :
    input.key;
  const prefixes: string[] = [];
  if (input.ctrl) prefixes.push("C-");
  if (input.alt) prefixes.push("M-");
  if (input.shift && base.length > 1) prefixes.push("S-");
  return prefixes.join("") + base;
}
