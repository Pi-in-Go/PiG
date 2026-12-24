// Port of apps/p4/plugins/coding/rail-menu.tsx.
// Renders a rail row's dropdown menu (desktop) or action sheet (narrow) with destructive items grouped apart.

import { createIcon, el } from "./dom.ts";
import { groupMenuItems } from "./rail-model.ts";
import { type IconName, type MenuIconName, MSG, type RailDialog, type RailMenuItem, type RailRow } from "./types.ts";

const MENU_ICON_MAP: Readonly<Record<MenuIconName, IconName>> = {
  new: "add",
  settings: "settings",
  rename: "edit",
  link: "link",
  share: "share",
  move: "move",
  archive: "archive",
  remove: "delete",
  hide: "hide",
  show: "show",
  open: "open",
};

export interface RowMenuOptions {
  row: RailRow;
  menu: { readonly kind: "ready"; readonly items: readonly RailMenuItem[] } | { readonly kind: "loading" };
  narrow?: boolean;
  /** Rename makes the row's name a field, in place of a dialog. */
  renameInRow?: boolean;
  onDialog: (dialog: RailDialog) => void;
  onClose: () => void;
}

export function renderRowMenu(opts: RowMenuOptions): HTMLElement {
  const popup = el("div", {
    className: opts.narrow ? "pgc-menu pgc-menu-sheet" : "pgc-menu",
    attrs: { role: "menu", "aria-label": MSG.actions(opts.row.name) },
    dataset: opts.narrow ? { codingMenuSheet: "" } : { codingMenu: "" },
  });

  const errorLine = el("div", {
    className: "pgc-error-line",
    attrs: { role: "alert" },
    dataset: { codingMenuError: "" },
  });
  errorLine.hidden = true;
  popup.appendChild(errorLine);

  if (opts.narrow) {
    const head = el("div", {
      className: "pgc-menu-sheet-head",
      children: [
        el("span", { className: "pgc-menu-sheet-title", text: opts.row.name }),
        el("button", {
          className: "pgc-icon-btn",
          attrs: { type: "button", "aria-label": MSG.close },
          children: [createIcon("close")],
        }),
      ],
    });
    head.querySelector("button")?.addEventListener("click", () => opts.onClose());
    popup.appendChild(head);
  }

  if (opts.menu.kind === "loading") {
    popup.appendChild(
      el("div", {
        className: "pgc-muted pgc-menu-loading",
        text: MSG.loadingThings,
        dataset: { codingMenuLoading: "" },
      })
    );
    return popup;
  }

  const groups = groupMenuItems(opts.menu.items);
  groups.forEach((group, gIdx) => {
    if (gIdx > 0) {
      popup.appendChild(el("div", { className: "pgc-menu-sep", attrs: { role: "separator" } }));
    }
    for (const item of group) {
      const btn = el("button", {
        className: item.danger ? "pgc-menu-item pgc-danger" : "pgc-menu-item",
        attrs: { type: "button", role: "menuitem" },
        dataset: { codingAction: item.id },
        children: [
          createIcon(MENU_ICON_MAP[item.icon] || "thing"),
          el("span", { text: item.title }),
        ],
      });
      btn.addEventListener("click", async (ev) => {
        ev.stopPropagation();
        if (item.kind === "dialog" && item.dialog.kind === "rename" && opts.renameInRow) {
          // The row's name becomes a field before the menu goes, which would let the row be drawn anew.
          opts.onDialog(item.dialog);
          opts.onClose();
          return;
        }
        if (item.kind === "dialog") {
          opts.onClose();
          opts.onDialog(item.dialog);
          return;
        }
        if (btn.disabled) return;
        btn.disabled = true;
        errorLine.hidden = true;
        try {
          await item.run();
          opts.onClose();
        } catch (err: any) {
          errorLine.textContent = String(err?.message || err || "Action failed.");
          errorLine.hidden = false;
          btn.disabled = false;
        }
      });
      popup.appendChild(btn);
    }
  });

  popup.addEventListener("keydown", (ev: Event) => {
    if ((ev as KeyboardEvent).key === "Escape") {
      ev.preventDefault();
      opts.onClose();
    }
  });

  return popup;
}
