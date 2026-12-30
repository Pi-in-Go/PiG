// SPDX-License-Identifier: MIT
// A button's menu, as the Files views use it: the arrow keys move in it; Escape, a pick and a press elsewhere close it.

import { el } from "./types.ts";

export interface PopupMenu {
  /** Holds the button and the menu: the menu stands below the button. */
  readonly root: HTMLElement;
  readonly menu: HTMLElement;
  /** `run`, once the menu is closed: what an item of it does. */
  picked(run: () => void): (ev: Event) => void;
}

export function popupMenu(trigger: HTMLButtonElement, align: "start" | "end"): PopupMenu {
  const root = el("div", "pfp-folder-menu");
  const menu = el("div", `pfp-popup-menu pfp-popup-${align}`);
  menu.setAttribute("role", "menu");
  menu.hidden = true;
  trigger.setAttribute("aria-haspopup", "menu");
  trigger.setAttribute("aria-expanded", "false");
  root.append(trigger, menu);

  const items = () => Array.from(menu.querySelectorAll<HTMLElement>("button"));
  // A menu taken off the page with its pane is let go at the next press.
  const elsewhere = (ev: Event) => {
    if (!root.contains(ev.target as Node)) show(false);
  };
  const show = (open: boolean) => {
    if (menu.hidden === !open) return;
    menu.hidden = !open;
    trigger.setAttribute("aria-expanded", String(open));
    if (open) document.addEventListener?.("pointerdown", elsewhere, true);
    else document.removeEventListener?.("pointerdown", elsewhere, true);
    if (open) items()[0]?.focus();
  };

  trigger.addEventListener("click", (ev) => {
    ev.stopPropagation();
    show(menu.hidden);
  });
  menu.addEventListener("keydown", (ev) => {
    const list = items();
    const at = list.indexOf(document.activeElement as HTMLElement);
    const to =
      ev.key === "ArrowDown" ? (at + 1) % list.length
      : ev.key === "ArrowUp" ? (at < 1 ? list.length : at) - 1
      : ev.key === "Home" ? 0
      : ev.key === "End" ? list.length - 1
      : undefined;
    if (to === undefined && ev.key !== "Escape") return;
    ev.stopPropagation();
    ev.preventDefault();
    if (to !== undefined) return list[to]?.focus();
    show(false);
    trigger.focus();
  });
  return {
    root,
    menu,
    picked: (run) => (ev) => {
      ev.stopPropagation();
      show(false);
      run();
    },
  };
}
