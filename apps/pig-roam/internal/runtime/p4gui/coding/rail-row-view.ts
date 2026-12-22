// Port of apps/p4/plugins/coding/rail-row-view.tsx.
// Renders one workspace/place/session/thing row with icon, link, fold toggle, time line, +, and ⋯ actions menu.

import { createIcon, el, iconButton } from "./dom.ts";
import { iconForKind, rowKeyOf } from "./rail-model.ts";
import { renderRowMenu } from "./rail-menu.ts";
import { renderSessionMarkIcon, renderSessionTime } from "./session-rows.ts";
import { MSG, type RailDialog, type RailModel, type RailRow } from "./types.ts";

export interface RowFoldOptions {
  name: string;
  open: boolean;
  narrow?: boolean;
  dataAttrs?: Record<string, string>;
  onToggle: (open: boolean) => void;
}

export function renderRowFold(opts: RowFoldOptions): HTMLButtonElement {
  return iconButton({
    icon: opts.open ? "collapse" : "expand",
    label: opts.open ? MSG.collapse(opts.name) : MSG.expand(opts.name),
    expanded: opts.open,
    className: opts.narrow ? "pgc-fold-btn pgc-touch" : "pgc-fold-btn",
    attrs: opts.dataAttrs,
    onClick: (ev) => {
      ev.stopPropagation();
      opts.onToggle(!opts.open);
    },
  });
}

export interface RailRowViewOptions {
  row: RailRow;
  model: RailModel;
  narrow?: boolean;
  onDialog: (dialog: RailDialog) => void;
}

export function renderRailRow(opts: RailRowViewOptions): HTMLElement {
  const { row, model, narrow, onDialog } = opts;

  if (row.kind === "workspace" && row.presence.kind === "inert") {
    return el("span", {
      className: "pgc-rail-inert",
      text: row.name,
      dataset: { codingInert: row.workspace },
    });
  }

  const key = rowKeyOf(row);
  const selected = model.selected === key;
  const line = el("div", {
    className: selected ? "pgc-rail-line pgc-rail-line-active" : "pgc-rail-line",
  });

  const iconNode =
    row.kind === "workspace" && row.workspaceKind === "session"
      ? renderSessionMarkIcon(row)
      : createIcon(iconForKind(row.kind === "workspace" ? row.workspaceKind : row.thingKind));

  const linkBtn = el("button", {
    className: row.kind === "thing" && row.from !== null ? "pgc-rail-link pgc-from-above" : "pgc-rail-link",
    attrs: {
      type: "button",
      ...(selected ? { "aria-current": "page" } : {}),
      ...(row.kind === "workspace" && row.opensIn ? { "aria-description": MSG.opensIn(row.opensIn.title) } : {}),
    },
    dataset: {
      ...(row.kind === "workspace" ? { codingRow: row.workspace } : { codingThing: row.thing }),
      ...(selected ? { active: "" } : {}),
    },
    children: [
      iconNode,
      el("span", { className: "pgc-rail-name", text: row.name, dataset: { codingRowName: "" } }),
      row.kind === "workspace" && row.opensIn
        ? el("span", {
            className: "pgc-opens-in",
            attrs: { role: "img", "aria-label": MSG.opensIn(row.opensIn.title), title: MSG.opensIn(row.opensIn.title) },
            dataset: { codingOpensIn: "" },
            children: [createIcon("open")],
          })
        : null,
    ],
  });
  linkBtn.addEventListener("click", () => model.openRow(row));
  line.appendChild(linkBtn);

  if (row.kind === "workspace" && model.folds(row)) {
    const isOpen = model.expanded(row.workspace);
    line.appendChild(
      renderRowFold({
        name: row.name,
        open: isOpen,
        narrow,
        dataAttrs: { "data-coding-fold": row.workspace },
        onToggle: (next) => model.toggle(row.workspace, next),
      })
    );
  }

  line.appendChild(el("span", { className: "pgc-fill" }));

  if (row.kind === "workspace" && row.workspaceKind === "session") {
    const timeEl = renderSessionTime(row);
    if (timeEl) line.appendChild(timeEl);
  }

  if (row.kind === "workspace" && row.workspaceKind !== "session" && model.newIn(row)) {
    line.appendChild(
      iconButton({
        icon: "add",
        label: MSG.newInPlace(row.name),
        className: narrow ? "pgc-touch" : "pgc-row-new",
        attrs: { "data-coding-row-new": row.workspace },
        onClick: (ev) => {
          ev.stopPropagation();
          onDialog({ kind: "new", workspace: row.workspace, name: row.name });
        },
      })
    );
  }

  let activeMenu: HTMLElement | null = null;
  const closeMenu = () => {
    if (activeMenu) {
      activeMenu.remove();
      activeMenu = null;
    }
  };

  const openMenu = () => {
    if (activeMenu) {
      closeMenu();
      return;
    }
    const menuEl = renderRowMenu({
      row,
      menu: model.menu(row),
      narrow,
      onDialog,
      onClose: closeMenu,
    });
    line.appendChild(menuEl);
    activeMenu = menuEl;
  };

  const moreBtn = iconButton({
    icon: "more",
    label: MSG.actions(row.name),
    className: narrow ? "pgc-more pgc-touch" : "pgc-more",
    attrs: { "data-coding-more": "" },
    onClick: (ev) => {
      ev.stopPropagation();
      openMenu();
    },
  });
  line.appendChild(moreBtn);

  line.addEventListener("contextmenu", (ev) => {
    if (narrow) return;
    ev.preventDefault();
    openMenu();
  });

  return line;
}
