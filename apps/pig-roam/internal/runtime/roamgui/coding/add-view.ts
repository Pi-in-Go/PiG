// "+" Add view trigger at the end of a session's tab bar: lists available side entries,
// unopened session things (with a corner dot when any exist), and "New…" opening the add sheet
// to create/open a custom view as a tab via session-tabs.ts.

import { createIcon, el } from "./dom.ts";
import { dismissable } from "./popup.ts";
import { iconForKind } from "./rail-model.ts";
import { type SessionTabEntry, type SessionTabPick, type SessionTabThings } from "./session-tabs.ts";
import { MSG } from "./types.ts";

export function hasUnopenedThings(things: SessionTabThings): boolean {
  return things.kind === "ready" && things.rows.length > 0;
}

export function hasAddChoices(entries: readonly SessionTabEntry[], things: SessionTabThings, allowNew: boolean): boolean {
  return entries.length > 0 || things.kind === "failed" || hasUnopenedThings(things) || allowNew;
}

export interface AddViewButtonOptions {
  group?: string;
  entries: readonly SessionTabEntry[];
  things: SessionTabThings;
  narrow?: boolean;
  allowNew?: boolean;
  onAdd: (pick: SessionTabPick) => void;
  onNewTab?: (name: string) => void;
}

function slugifyViewName(name: string): string {
  const slug = name
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
  return slug || `view-${Date.now()}`;
}

export function renderAddViewButton(opts: AddViewButtonOptions): HTMLElement | null {
  const allowNew = opts.allowNew !== false;
  if (!hasAddChoices(opts.entries, opts.things, allowNew)) return null;

  const groupId = opts.group || "main";
  const unopened = hasUnopenedThings(opts.things);

  const wrap = el("div", {
    className: "pgc-add-wrap",
    dataset: { codingAddWrap: groupId },
  });

  let popup: HTMLElement | null = null;
  let stopDismiss = () => {};
  let sheetBackdrop: HTMLElement | null = null;

  const closePopup = () => {
    if (popup) {
      stopDismiss();
      popup.remove();
      popup = null;
      trigger.setAttribute("aria-expanded", "false");
    }
  };

  const closeSheet = () => {
    if (sheetBackdrop) {
      sheetBackdrop.remove();
      sheetBackdrop = null;
    }
  };

  const openNewSheet = () => {
    closePopup();
    closeSheet();

    const backdrop = el("div", {
      className: "pgc-dialog-backdrop",
      dataset: { codingAddSheet: "" },
    });
    const dialog = el("div", {
      className: "pgc-dialog",
      attrs: { role: "dialog", "aria-modal": "true", "aria-label": MSG.addViewNew },
    });
    const head = el("div", {
      className: "pgc-dialog-head",
      children: [
        el("h3", { className: "pgc-dialog-title", text: MSG.addViewTitle }),
        el("button", {
          className: "pgc-icon-btn",
          attrs: { type: "button", "aria-label": MSG.close },
          children: [createIcon("close")],
        }),
      ],
    });
    head.querySelector("button")?.addEventListener("click", closeSheet);

    const form = el("form", {
      className: "pgc-dialog-body",
      dataset: { codingAddSheetForm: "" },
    });
    const label = el("label", { className: "pgc-settings-label", text: MSG.name });
    const input = el("input", {
      className: "pgc-input",
      attrs: {
        type: "text",
        placeholder: MSG.addViewNewPlaceholder,
        "aria-label": MSG.addViewNewPlaceholder,
      },
      dataset: { codingAddSheetInput: "" },
    });
    const actions = el("div", {
      className: "pgc-dialog-actions",
      children: [
        el("button", {
          className: "pgc-btn pgc-btn-ghost",
          attrs: { type: "button" },
          text: MSG.cancel,
        }),
        el("button", {
          className: "pgc-btn pgc-btn-primary",
          attrs: { type: "submit" },
          dataset: { codingAddSheetSubmit: "" },
          text: MSG.addViewOpenTab,
        }),
      ],
    });
    actions.querySelector(".pgc-btn-ghost")?.addEventListener("click", closeSheet);

    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      const rawName = input.value.trim();
      if (!rawName) return;
      closeSheet();
      if (opts.onNewTab) {
        opts.onNewTab(rawName);
      } else {
        opts.onAdd({
          kind: "part",
          part: `side:${slugifyViewName(rawName)}`,
          title: rawName,
          icon: "thing",
        });
      }
    });

    backdrop.addEventListener("click", (ev) => {
      if (ev.target === backdrop) closeSheet();
    });
    dialog.addEventListener("keydown", (ev) => {
      if ((ev as KeyboardEvent).key === "Escape") {
        ev.preventDefault();
        closeSheet();
      }
    });

    form.append(label, input, actions);
    dialog.append(head, form);
    backdrop.appendChild(dialog);
    document.body.appendChild(backdrop);
    sheetBackdrop = backdrop;
    input.focus?.();
  };

  const trigger = el("button", {
    className: opts.narrow ? "pgc-icon-btn pgc-add-btn pgc-touch" : "pgc-icon-btn pgc-add-btn",
    attrs: {
      type: "button",
      "aria-label": unopened ? MSG.addViewUnopened : MSG.addView,
      title: unopened ? MSG.addViewUnopened : MSG.addView,
      "aria-expanded": "false",
      "aria-haspopup": "menu",
    },
    dataset: { codingAdd: groupId },
    children: [
      createIcon("add"),
      unopened
        ? el("span", {
            className: "pgc-add-unopened",
            attrs: { "aria-hidden": "true" },
            dataset: { codingAddUnopened: "" },
          })
        : null,
    ],
  });

  const buildChoices = (): HTMLElement => {
    const menu = el("div", {
      className: "pgc-menu pgc-add-menu",
      attrs: { role: "menu" },
      dataset: { codingAddMenu: "" },
    });

    for (const entry of opts.entries) {
      const item = el("button", {
        className: "pgc-menu-item",
        attrs: { type: "button", role: "menuitem" },
        dataset: { codingAddItem: entry.part },
        children: [createIcon(entry.icon), el("span", { text: entry.title })],
      });
      item.addEventListener("click", () => {
        closePopup();
        opts.onAdd({ kind: "part", part: entry.part, title: entry.title, icon: entry.icon });
      });
      menu.appendChild(item);
    }

    const hasThingsSection = opts.things.kind === "failed" || hasUnopenedThings(opts.things);
    if (opts.entries.length > 0 && hasThingsSection) {
      menu.appendChild(el("div", { className: "pgc-menu-sep", attrs: { role: "separator" } }));
    }

    if (opts.things.kind === "failed") {
      menu.appendChild(
        el("div", {
          className: "pgc-menu-item pgc-muted",
          attrs: { role: "menuitem", "aria-disabled": "true" },
          text: `${MSG.thingsFailed} ${opts.things.error}`,
        })
      );
    } else if (opts.things.kind === "ready") {
      for (const row of opts.things.rows) {
        const item = el("button", {
          className: "pgc-menu-item",
          attrs: { type: "button", role: "menuitem", title: row.name },
          dataset: { codingAddThing: row.thing },
          children: [createIcon(iconForKind(row.thingKind)), el("span", { text: row.name })],
        });
        item.addEventListener("click", () => {
          closePopup();
          opts.onAdd({ kind: "thing", thing: row.thing, title: row.name, icon: iconForKind(row.thingKind) });
        });
        menu.appendChild(item);
      }
    }

    if (allowNew) {
      if (opts.entries.length > 0 || hasThingsSection) {
        menu.appendChild(el("div", { className: "pgc-menu-sep", attrs: { role: "separator" } }));
      }
      const newItem = el("button", {
        className: "pgc-menu-item",
        attrs: { type: "button", role: "menuitem" },
        dataset: { codingAddNew: "" },
        children: [createIcon("add"), el("span", { text: MSG.addViewNew })],
      });
      newItem.addEventListener("click", openNewSheet);
      menu.appendChild(newItem);
    }

    return menu;
  };

  trigger.addEventListener("click", () => {
    if (popup) {
      closePopup();
      return;
    }
    const menu = buildChoices();
    wrap.appendChild(menu);
    popup = menu;
    stopDismiss = dismissable(menu, trigger, trigger, closePopup);
    menu.querySelector("button")?.focus();
    trigger.setAttribute("aria-expanded", "true");
  });

  wrap.appendChild(trigger);
  return wrap;
}
