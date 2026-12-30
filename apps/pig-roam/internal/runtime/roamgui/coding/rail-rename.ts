// SPDX-License-Identifier: MIT
// Port of apps/p4/plugins/coding/rail-rename.tsx: the desktop sidebar's Rename, in the row's own line. A second plain
// click of the mouse on a row's link asks for it as its menu does; the first click still opens the row.

import { el } from "./dom.ts";
import { MSG, type RailDialog } from "./types.ts";

export const NAME_MAX = 200;

const modified = (ev: MouseEvent | KeyboardEvent): boolean => ev.altKey || ev.ctrlKey || ev.metaKey || ev.shiftKey;

/** The row whose link had the last plain first click: opening a row can draw it anew between its two clicks. */
let clicked: string | undefined;

/** Hears `link`'s clicks: `open` on each but the second plain one of the mouse, which asks for `rename`. */
export function onRenameLink(link: HTMLElement, key: string, open: () => void, rename: () => boolean): void {
  let mouse = false;
  // A touch screen sends mouse clicks too, even a double click. The pointer knows which it was.
  link.addEventListener("pointerdown", (ev: Event) => {
    mouse = (ev as PointerEvent).pointerType === "mouse";
  });
  link.addEventListener("click", (event: Event) => {
    const ev = event as MouseEvent;
    const plain = mouse && ev.button === 0 && !modified(ev);
    const second = plain && ev.detail === 2 && clicked === key;
    clicked = plain && ev.detail === 1 ? key : undefined;
    if (second && rename()) return;
    open();
  });
}

export interface RenameFieldOptions {
  dialog: Extract<RailDialog, { kind: "rename" }>;
  /** The edit ended: `row` gives the row's link the focus back, `leave` lets it be where it went. */
  onEnd: (focus: "row" | "leave") => void;
}

/** The field in the link's place, its name selected. Enter or leaving it saves, Escape doesn't. */
export function renderRenameField({ dialog, onEnd }: RenameFieldOptions): { readonly element: HTMLElement; readonly focus: () => void } {
  const errorLine = el("div", { className: "pgc-error-line", attrs: { role: "alert", id: `pgc-rename-error-${++made}` } });
  errorLine.hidden = true;
  const input = el("input", {
    className: "pgc-rename-field",
    attrs: { type: "text", autocomplete: "off", maxlength: String(NAME_MAX), "aria-label": MSG.rename },
    dataset: { codingRename: "" },
  });
  input.value = dialog.name;
  // Enter and the blur after it run in one turn. Only a refusal opens the edit again.
  let ending = false;
  const refuse = (why: string | undefined) => {
    errorLine.hidden = why === undefined;
    errorLine.textContent = why === undefined ? "" : MSG.renameFailed(why);
    if (why === undefined) {
      input.removeAttribute("aria-invalid");
      input.removeAttribute("aria-describedby");
    } else {
      input.setAttribute("aria-invalid", "true");
      input.setAttribute("aria-describedby", errorLine.id);
    }
  };
  const save = async (by: "enter" | "blur") => {
    if (ending || (by === "blur" && !errorLine.hidden)) return;
    ending = true;
    const next = input.value.trim();
    if (next !== "" && next !== dialog.name.trim()) {
      input.readOnly = true;
      try {
        await dialog.rename(next);
      } catch (err: any) {
        input.readOnly = false;
        ending = false;
        refuse(String(err?.message || err));
        return;
      }
    }
    onEnd(by === "enter" && document.activeElement === input ? "row" : "leave");
  };
  input.addEventListener("input", () => refuse(undefined));
  input.addEventListener("blur", () => void save("blur"));
  input.addEventListener("keydown", (event: Event) => {
    const ev = event as KeyboardEvent;
    // WebKit can end a composition before it sends the key that confirms it (229).
    if (ev.isComposing || ev.keyCode === 229 || modified(ev)) return;
    if (ev.key === "Enter") {
      ev.preventDefault();
      void save("enter");
    } else if (ev.key === "Escape" && !ending) {
      ev.preventDefault();
      ev.stopPropagation();
      ending = true;
      onEnd("row");
    }
  });
  return {
    element: el("div", { className: "pgc-rename", children: [input, errorLine] }),
    focus() {
      input.focus();
      input.select?.();
    },
  };
}
let made = 0;
