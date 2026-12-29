// Port of apps/p4/plugins/coding/session-things.tsx.
// Renders the "Things · N" button counting non-fixed session things and opening a popover/sheet list.

import { createIcon, el } from "./dom.ts";
import { dismissable } from "./popup.ts";
import { iconForKind } from "./rail-model.ts";
import { MSG, type SessionId, type SessionThingItem, type ThingId } from "./types.ts";

export interface SessionThingsOptions {
  session: SessionId;
  rows: readonly SessionThingItem[];
  narrow?: boolean;
  onOpenThing: (thing: ThingId) => void;
}

export function sessionThingRows(rows: readonly SessionThingItem[]): SessionThingItem[] {
  return rows.filter((r) => !r.fixed);
}

export function renderSessionThings(opts: SessionThingsOptions): HTMLElement | null {
  const visible = sessionThingRows(opts.rows);
  if (visible.length === 0) return null;

  const wrap = el("div", { className: "pgc-things-wrap" });
  let popup: HTMLElement | null = null;
  let stopDismiss = () => {};

  const close = () => {
    if (popup) {
      stopDismiss();
      popup.remove();
      popup = null;
      trigger.setAttribute("aria-expanded", "false");
    }
  };

  const trigger = el("button", {
    className: "pgc-btn pgc-btn-ghost pgc-things-btn",
    attrs: {
      type: "button",
      "aria-expanded": "false",
      "aria-haspopup": "dialog",
    },
    dataset: { codingThings: "" },
    text: MSG.sessionThings(visible.length),
  });

  const buildList = (): HTMLElement => {
    const list = el("ul", {
      className: "pgc-things-list",
      dataset: { codingThingsList: "" },
    });
    for (const item of visible) {
      const btn = el("button", {
        className: "pgc-things-row",
        attrs: { type: "button" },
        dataset: { codingThingItem: item.thing },
        children: [
          createIcon(iconForKind(item.thingKind)),
          el("span", { className: "pgc-things-name", text: item.name }),
          el("span", { className: "pgc-badge", text: item.thingKind }),
        ],
      });
      btn.addEventListener("click", () => {
        close();
        opts.onOpenThing(item.thing);
      });
      list.appendChild(el("li", { children: [btn] }));
    }
    return list;
  };

  trigger.addEventListener("click", () => {
    if (popup) {
      close();
      return;
    }
    trigger.setAttribute("aria-expanded", "true");
    if (opts.narrow) {
      const backdrop = el("div", { className: "pgc-dialog-backdrop", dataset: { codingThingsSheet: "" } });
      backdrop.addEventListener("click", (ev) => {
        if (ev.target === backdrop) close();
      });
      const sheet = el("div", {
        className: "pgc-dialog pgc-sheet",
        attrs: { role: "dialog", "aria-modal": "true", "aria-label": MSG.sessionThingsTitle },
      });
      const head = el("div", {
        className: "pgc-dialog-head",
        children: [
          el("h3", { className: "pgc-dialog-title", text: MSG.sessionThingsTitle }),
          el("button", {
            className: "pgc-icon-btn",
            attrs: { type: "button", "aria-label": MSG.close },
            children: [createIcon("close")],
          }),
        ],
      });
      head.querySelector("button")?.addEventListener("click", close);
      sheet.append(head, buildList());
      backdrop.appendChild(sheet);
      document.body.appendChild(backdrop);
      popup = backdrop;
    } else {
      const pop = el("div", {
        className: "pgc-popover pgc-things-popup",
        attrs: { role: "dialog", "aria-label": MSG.sessionThingsTitle },
        dataset: { codingThingsPopup: "" },
        children: [
          el("div", { className: "pgc-popover-title", text: MSG.sessionThingsTitle }),
          buildList(),
        ],
      });
      wrap.appendChild(pop);
      popup = pop;
    }
    stopDismiss = dismissable(popup, trigger, trigger, close);
    popup.querySelector("button")?.focus();
  });

  wrap.appendChild(trigger);
  return wrap;
}
