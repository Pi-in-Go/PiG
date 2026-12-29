// Port of apps/p4/plugins/coding/rail-view.tsx.
// "+ New" and Search, then the rail's sections.

import { el } from "./dom.ts";
import { createParts, type Parts, syncChildren } from "./keep.ts";
import { renderRailNew } from "./rail-new.ts";
import { renderRailSearch } from "./rail-search.ts";
import { renderPlacesSection } from "./rail-sections.ts";
import { MSG, type RailDialog, type RailModel } from "./types.ts";

export interface RailViewOptions {
  model: RailModel;
  narrow?: boolean;
  onSearch?: () => void;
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
  const actions = parts.keep("rail:actions", [Boolean(narrow), model.offersAny(model.root)], () =>
    el("div", {
      className: "pgc-rail-actions",
      children: [
        renderRailNew({ model, narrow, onNewSession: opts.onNewSession, onDialog: opts.onDialog }),
        opts.onSearch ? renderRailSearch({ narrow, onPress: opts.onSearch }) : null,
      ],
    })
  );
  const children: HTMLElement[] = [actions];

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
