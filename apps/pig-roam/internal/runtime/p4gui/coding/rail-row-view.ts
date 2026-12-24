// Port of apps/p4/plugins/coding/rail-row-view.tsx.
// Renders one workspace/place/session/thing row with icon, link, fold toggle, time line, +, and ⋯ actions menu.

import { createIcon, el, iconButton, timeAgo } from "./dom.ts";
import { iconForKind, rowKeyOf } from "./rail-model.ts";
import { dismissable } from "./popup.ts";
import { renderRowMenu } from "./rail-menu.ts";
import { onRenameLink, renderRenameField } from "./rail-rename.ts";
import { markOfRow, renderSessionMarkIcon, renderSessionTime } from "./session-rows.ts";
import { type IconName, MSG, type RailDialog, type RailModel, type RailRow } from "./types.ts";

export interface RowFoldOptions {
  name: string;
  /** What stands at the row's start while it is not hovered; none: only an open fold shows there. */
  icon?: IconName;
  open: boolean;
  narrow?: boolean;
  dataAttrs?: Record<string, string>;
  onToggle: (open: boolean) => void;
}

export function renderRowFold(opts: RowFoldOptions): HTMLButtonElement {
  const fold = iconButton({
    icon: "expand",
    label: opts.open ? MSG.collapse(opts.name) : MSG.expand(opts.name),
    expanded: opts.open,
    className: opts.narrow ? "pgc-fold-btn pgc-touch" : "pgc-fold-btn",
    attrs: opts.dataAttrs,
    onClick: (ev) => {
      ev.stopPropagation();
      opts.onToggle(!opts.open);
    },
  });
  const chevron = el("span", { className: "pgc-chevron", children: Array.from(fold.childNodes) });
  fold.replaceChildren(...(opts.icon ? [el("span", { className: "pgc-lead-icon", children: [createIcon(opts.icon)] })] : []), chevron);
  return fold;
}

export interface RailRowViewOptions {
  row: RailRow;
  model: RailModel;
  narrow?: boolean;
  onDialog: (dialog: RailDialog) => void;
  /** Called when the row's menu or its name's field closes: a row in use takes its changes only then. */
  onMenuClosed?: () => void;
}

/** Everything `renderRailRow` draws of `row`: the row is built again when one of them changes. */
export function railRowValues(row: RailRow, model: RailModel, narrow: boolean | undefined): readonly unknown[] {
  const place = row.kind === "workspace" ? row : undefined;
  const folds = place !== undefined && model.folds(row);
  return [
    JSON.stringify(row),
    Boolean(narrow),
    model.selected === rowKeyOf(row),
    folds,
    folds && model.expanded(place!.workspace),
    place?.workspaceKind === "session" && place.presence.kind === "present" ? timeAgo(place.presence.touchedAt) : "",
  ];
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

  // A session's row starts with its name; its mark, or its time, stands at the end.
  const session = row.kind === "workspace" && row.workspaceKind === "session";
  const folds = row.kind === "workspace" && model.folds(row);
  const icon = iconForKind(row.kind === "workspace" ? row.workspaceKind : row.thingKind);
  if (folds) {
    line.classList.add("pgc-rail-line-folds");
    line.appendChild(
      renderRowFold({
        name: row.name,
        icon: session ? undefined : icon,
        open: model.expanded(row.workspace),
        narrow,
        dataAttrs: { "data-coding-fold": row.workspace },
        onToggle: (next) => model.toggle(row.workspace, next),
      })
    );
  }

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
      session || folds ? null : createIcon(icon),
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
  /** Makes the name a field in the link's place; the link stays, to take the focus back. */
  const startRename = (dialog: Extract<RailDialog, { kind: "rename" }>) => {
    if (linkBtn.hidden) return;
    const lead = session || folds ? null : createIcon(icon);
    const field = renderRenameField({
      dialog,
      onEnd(focus) {
        // Its blur, as it goes, is no second end.
        field.element.remove();
        lead?.remove();
        linkBtn.hidden = false;
        if (focus === "row") linkBtn.focus();
        opts.onMenuClosed?.();
      },
    });
    linkBtn.hidden = true;
    if (lead) line.insertBefore(lead, linkBtn);
    line.insertBefore(field.element, linkBtn);
    field.focus();
  };
  const onPhone = () => Boolean(narrow) || Boolean(globalThis.window?.matchMedia?.("(max-width: 767px)")?.matches);
  const askRename = (): boolean => {
    if (onPhone()) return false;
    const menu = model.menu(row);
    const item = menu.kind === "ready" ? menu.items.find((each) => each.kind === "dialog" && each.dialog.kind === "rename") : undefined;
    if (item?.kind !== "dialog" || item.dialog.kind !== "rename") return false;
    startRename(item.dialog);
    return true;
  };
  onRenameLink(linkBtn, key, () => model.openRow(row), askRename);
  line.appendChild(linkBtn);

  const end = el("span", { className: "pgc-row-end" });
  const actions = el("span", { className: "pgc-row-actions" });
  if (session) {
    const state = markOfRow(row) === "idle" ? renderSessionTime(row) : renderSessionMarkIcon(row);
    if (state) end.appendChild(state);
  }
  end.appendChild(actions);
  line.appendChild(end);

  if (row.kind === "workspace" && row.workspaceKind !== "session" && model.newIn(row)) {
    actions.appendChild(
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
  let stopDismiss = () => {};
  const closeMenu = () => {
    if (activeMenu) {
      stopDismiss();
      activeMenu.remove();
      activeMenu = null;
      opts.onMenuClosed?.();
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
      renameInRow: !onPhone(),
      onDialog: (dialog) => (dialog.kind === "rename" && !onPhone() ? startRename(dialog) : onDialog(dialog)),
      onClose: closeMenu,
    });
    line.appendChild(menuEl);
    activeMenu = menuEl;
    stopDismiss = dismissable(menuEl, moreBtn, moreBtn, closeMenu);
    menuEl.querySelector<HTMLElement>("[data-coding-action]")?.focus();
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
  actions.appendChild(moreBtn);

  line.addEventListener("contextmenu", (ev) => {
    if (narrow) return;
    ev.preventDefault();
    openMenu();
  });

  return line;
}
