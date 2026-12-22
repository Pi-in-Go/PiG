// Port of apps/p4/plugins/coding/place-picker.tsx.
// Searchable place selector (trigger + popover/sheet) for choosing where a new session is created.

import { createIcon, el, matchesWords } from "./dom.ts";
import { dismissable } from "./popup.ts";
import { iconForKind } from "./rail-model.ts";
import { MSG, type PlaceOption, type WorkspaceId } from "./types.ts";

export interface PlacePickerOptions {
  root: WorkspaceId;
  value: WorkspaceId;
  places: readonly PlaceOption[];
  narrow?: boolean;
  onChange: (place: WorkspaceId) => void;
}

export function renderPlacePicker(opts: PlacePickerOptions): HTMLElement {
  const wrap = el("div", { className: "pgc-picker-wrap" });
  let chosen = opts.places.find((p) => p.workspace === opts.value) || opts.places[0];

  let openPopup: HTMLElement | null = null;
  let stopDismiss = () => {};

  const trigger = el("button", {
    className: "pgc-where-trigger",
    attrs: {
      type: "button",
      "aria-expanded": "false",
      "aria-haspopup": "listbox",
      "aria-label": MSG.whereTitle,
    },
    dataset: { codingWhere: chosen?.workspace || opts.value },
    children: [
      createIcon(iconForKind(chosen?.kind || "project")),
      el("span", { className: "pgc-where-name", text: chosen?.name || opts.value }),
      createIcon("arrowDown"),
    ],
  });

  const close = () => {
    if (openPopup) {
      stopDismiss();
      openPopup.remove();
      openPopup = null;
      trigger.setAttribute("aria-expanded", "false");
    }
  };

  const updateTrigger = (place: PlaceOption) => {
    chosen = place;
    trigger.dataset.codingWhere = place.workspace;
    const nameEl = trigger.querySelector(".pgc-where-name");
    if (nameEl) nameEl.textContent = place.name;
  };

  const buildContent = (): HTMLElement => {
    const box = el("div", {
      className: "pgc-picker-box",
      dataset: { codingWherePopup: "" },
    });
    const search = el("input", {
      className: "pgc-input pgc-picker-search",
      attrs: {
        type: "search",
        placeholder: MSG.findPlace,
        "aria-label": MSG.findPlace,
      },
      dataset: { codingWhereQuery: "" },
    });
    const list = el("div", {
      className: "pgc-choice-list",
      attrs: { role: "listbox", "aria-label": MSG.whereTitle },
    });

    const renderRows = (query: string) => {
      list.replaceChildren();
      const sorted = [...opts.places].sort((a, b) => {
        const ta = a.kind === "pi" ? 0 : 1;
        const tb = b.kind === "pi" ? 0 : 1;
        return ta - tb || a.text.localeCompare(b.text);
      });
      const shown = sorted.filter((p) => matchesWords(p.text || p.name, query));
      if (shown.length === 0) {
        list.appendChild(el("div", { className: "pgc-muted pgc-picker-empty", text: "No matching places." }));
        return;
      }
      for (const place of shown) {
        const isCurrent = place.workspace === (chosen?.workspace || opts.value);
        const row = el("button", {
          className: isCurrent ? "pgc-choice-row pgc-choice-current" : "pgc-choice-row",
          attrs: {
            type: "button",
            role: "option",
            "aria-selected": String(isCurrent),
          },
          dataset: { codingWherePlace: place.workspace },
          children: [
            createIcon(iconForKind(place.kind)),
            el("span", { className: "pgc-choice-name", text: place.name }),
            place.path ? el("span", { className: "pgc-choice-path", text: place.path }) : null,
            isCurrent ? createIcon("check", "pgc-choice-check") : null,
          ],
        });
        row.addEventListener("click", () => {
          updateTrigger(place);
          close();
          opts.onChange(place.workspace);
        });
        list.appendChild(row);
      }
    };

    search.addEventListener("input", () => renderRows(search.value));
    search.addEventListener("keydown", (ev: Event) => {
      if ((ev as KeyboardEvent).key === "Escape") {
        ev.preventDefault();
        close();
        trigger.focus();
      }
    });

    renderRows("");
    box.append(search, list);
    return box;
  };

  trigger.addEventListener("click", () => {
    if (openPopup) {
      close();
      return;
    }
    trigger.setAttribute("aria-expanded", "true");
    const content = buildContent();
    if (opts.narrow) {
      const backdrop = el("div", { className: "pgc-dialog-backdrop" });
      backdrop.addEventListener("click", (ev) => {
        if (ev.target === backdrop) close();
      });
      const sheet = el("div", {
        className: "pgc-dialog pgc-sheet",
        attrs: { role: "dialog", "aria-modal": "true", "aria-label": MSG.whereTitle },
        children: [
          el("div", {
            className: "pgc-dialog-head",
            children: [
              el("h3", { className: "pgc-dialog-title", text: MSG.whereTitle }),
              el("button", {
                className: "pgc-icon-btn",
                attrs: { type: "button", "aria-label": MSG.close },
                children: [createIcon("close")],
              }),
            ],
          }),
          content,
        ],
      });
      sheet.querySelector("button")?.addEventListener("click", close);
      backdrop.appendChild(sheet);
      document.body.appendChild(backdrop);
      openPopup = backdrop;
    } else {
      const pop = el("div", {
        className: "pgc-popover pgc-picker-popover",
        children: [content],
      });
      wrap.appendChild(pop);
      openPopup = pop;
    }
    stopDismiss = dismissable(openPopup, trigger, trigger, close);
    const q = content.querySelector("input");
    if (q) q.focus();
  });

  wrap.appendChild(trigger);
  return wrap;
}
