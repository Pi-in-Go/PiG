// Port of apps/p4/plugins/coding/rail-view.tsx.
// Top row ("+ New" + "⋯" rail menu with Show/Hide things switch) and rendered rail sections.

import { el, iconButton } from "./dom.ts";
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
}

export function renderRailView(opts: RailViewOptions): HTMLElement {
  const { model, narrow, onDialog } = opts;

  const nav = el("nav", {
    className: "pgc-rail",
    attrs: { "aria-label": MSG.rail },
    dataset: { codingRail: model.root },
  });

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
  const closeMenu = () => {
    if (menuPopup) {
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
    },
  });
  top.appendChild(menuBtn);
  nav.appendChild(top);

  if (opts.onSearch) {
    nav.appendChild(
      renderRailSearch({
        narrow,
        active: Boolean(opts.searchOpen),
        onPress: opts.onSearch,
      })
    );
  }

  if (opts.searchOpen && opts.onFilterChange) {
    const searchInput = el("input", {
      className: "pgc-input pgc-rail-filter",
      attrs: {
        type: "search",
        placeholder: MSG.searchPlaceholder,
        "aria-label": MSG.searchPlaceholder,
      },
      dataset: { codingRailFilter: "" },
    });
    searchInput.value = opts.filterQuery || "";
    searchInput.addEventListener("input", () => {
      opts.onFilterChange?.(searchInput.value);
    });
    nav.appendChild(searchInput);
  }

  for (const sec of model.sections) {
    const sectionEl = el("section", {
      className: "pgc-rail-section",
      dataset: { codingSection: sec.id },
    });
    if (sec.title) {
      sectionEl.appendChild(el("h3", { className: "pgc-rail-section-title", text: sec.title }));
    }
    if (sec.id === "pig-roam.coding.places") {
      sectionEl.appendChild(
        renderPlacesSection({
          root: model.root,
          model,
          narrow,
          filterQuery: opts.filterQuery,
          onDialog,
        })
      );
    }
    nav.appendChild(sectionEl);
  }

  return nav;
}
