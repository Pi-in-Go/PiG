// Port of apps/p4/plugins/coding/rail-view.tsx.
// Top row ("+ New" + "⋯" rail menu with Show/Hide things switch) and rendered rail sections.

import { el, iconButton } from "./dom.ts";
import { createParts, type Parts, syncChildren } from "./keep.ts";
import { dismissable } from "./popup.ts";
import { renderRailNew } from "./rail-new.ts";
import { renderRailSearch } from "./rail-search.ts";
import { renderPlacesSection } from "./rail-sections.ts";
import { MSG, type RailDialog, type RailModel } from "./types.ts";

export interface RailViewOptions {
  model: RailModel;
  narrow?: boolean;
  filterQuery?: string;
  searchOpen?: boolean;
  onSearch?: () => void;
  onFilterChange?: (next: string) => void;
  onNewSession?: () => void;
  onDialog: (dialog: RailDialog) => void;
  /** What is kept from the last draw; none: a rail of its own. */
  parts?: Parts;
  /** Draws again after a fold or a closed menu. */
  onRedraw?: () => void;
}

export function renderRailView(opts: RailViewOptions): HTMLElement {
  const { model, narrow } = opts;
  const parts = opts.parts ?? createParts();
  const nav = parts.keep("rail", [model.root], () =>
    el("nav", {
      className: "pgc-rail",
      attrs: { "aria-label": MSG.rail },
      dataset: { codingRail: model.root },
    })
  );
  const children: HTMLElement[] = [
    parts.keep("rail:top", [Boolean(narrow), model.offersAny(model.root)], () => renderRailTop(opts)),
  ];

  if (opts.onSearch) {
    const onSearch = opts.onSearch;
    children.push(
      parts.keep("rail:search", [Boolean(narrow), Boolean(opts.searchOpen)], () =>
        renderRailSearch({ narrow, active: Boolean(opts.searchOpen), onPress: onSearch })
      )
    );
  }

  if (opts.searchOpen && opts.onFilterChange) {
    const field = parts.keep("rail:filter", [], () => {
      const searchInput = el("input", {
        className: "pgc-input pgc-rail-filter",
        attrs: {
          type: "search",
          placeholder: MSG.searchPlaceholder,
          "aria-label": MSG.searchPlaceholder,
        },
        dataset: { codingRailFilter: "" },
      });
      searchInput.addEventListener("input", () => {
        opts.onFilterChange?.(searchInput.value);
      });
      return searchInput;
    });
    if (field.value !== (opts.filterQuery || "")) field.value = opts.filterQuery || "";
    children.push(field);
  }

  for (const sec of model.sections) {
    const sectionEl = parts.keep(`section:${sec.id}`, [sec.title], () => {
      const node = el("section", {
        className: "pgc-rail-section",
        dataset: { codingSection: sec.id },
      });
      if (sec.title) node.appendChild(el("h3", { className: "pgc-rail-section-title", text: sec.title }));
      return node;
    });
    if (sec.id === "pig-roam.coding.places") {
      const places = renderPlacesSection({
        root: model.root,
        model,
        narrow,
        filterQuery: opts.filterQuery,
        onDialog: opts.onDialog,
        parts,
        onRedraw: opts.onRedraw,
      });
      if (places.parentNode !== sectionEl) sectionEl.appendChild(places);
    }
    children.push(sectionEl);
  }

  syncChildren(nav, children);
  return nav;
}

/** The rail's first line: "+ New" and the rail's own menu. */
function renderRailTop(opts: RailViewOptions): HTMLElement {
  const { model, narrow, onDialog } = opts;
  const top = el("div", { className: "pgc-rail-top" });
  const newControl = renderRailNew({
    model,
    narrow,
    onNewSession: opts.onNewSession,
    onDialog,
  });
  if (newControl) {
    top.appendChild(newControl);
  } else {
    top.appendChild(el("span", { className: "pgc-fill" }));
  }

  let menuPopup: HTMLElement | null = null;
  let stopDismiss = () => {};
  const closeMenu = () => {
    if (menuPopup) {
      stopDismiss();
      menuPopup.remove();
      menuPopup = null;
    }
  };

  const menuBtn = iconButton({
    icon: "more",
    label: MSG.railMenu,
    className: narrow ? "pgc-touch" : undefined,
    attrs: { "data-coding-rail-menu": "" },
    onClick: () => {
      if (menuPopup) {
        closeMenu();
        return;
      }
      const pop = el("div", {
        className: "pgc-menu pgc-rail-top-menu",
        attrs: { role: "menu" },
        dataset: { codingRailMenuItems: "" },
      });
      const allShown = model.things === "all";
      const toggleThings = el("button", {
        className: "pgc-menu-item",
        attrs: { type: "button", role: "menuitem" },
        dataset: { codingThingsSwitch: allShown ? "on" : "off" },
        text: allShown ? MSG.hideThings : MSG.showAllThings,
      });
      toggleThings.addEventListener("click", () => {
        closeMenu();
        model.setThings(allShown ? "none" : "all");
      });
      pop.appendChild(toggleThings);
      top.appendChild(pop);
      menuPopup = pop;
      stopDismiss = dismissable(pop, menuBtn, menuBtn, closeMenu);
      toggleThings.focus();
    },
  });
  top.appendChild(menuBtn);
  return top;
}
