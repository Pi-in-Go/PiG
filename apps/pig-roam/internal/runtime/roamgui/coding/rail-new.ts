// Expanded "+ New" row with "⋯" creation menu and compact icon-only trigger for collapsed rail.

import { createIcon, el, iconButton } from "./dom.ts";
import { dismissable } from "./popup.ts";
import { MSG, type RailDialog, type RailModel } from "./types.ts";

export interface RecommendedKindEntry {
  readonly kind: string;
  readonly title: string;
  readonly onSelect: () => void;
}

export interface RailNewOptions {
  model: RailModel;
  narrow?: boolean;
  disabled?: boolean;
  recommendedKinds?: readonly RecommendedKindEntry[];
  onNewSession?: () => void;
  onNewProject?: () => void;
  onDialog: (dialog: RailDialog) => void;
}

/** Kinds whose menu entry uses dedicated words rather than `newKind(title)` for grammatical agreement. */
const OWN_WORDS: ReadonlyMap<string, "newSession" | "newProject"> = new Map([
  ["session", "newSession"],
  ["project", "newProject"],
]);

function kindEntryLabel(entry: RecommendedKindEntry): string {
  const key = OWN_WORDS.get(entry.kind);
  return key ? MSG[key] : MSG.newKind(entry.title);
}

export function renderRailNew(opts: RailNewOptions): HTMLElement | null {
  const { model, narrow, disabled, onDialog } = opts;
  if (!model.offersAny(model.root)) return null;

  const wrap = el("div", {
    className: "pgc-rail-new-wrap",
    dataset: { codingRailNew: "" },
  });

  const newBtn = el("button", {
    className: narrow ? "pgc-plain-row pgc-new-action pgc-touch" : "pgc-plain-row pgc-new-action",
    attrs: { type: "button", ...(disabled ? { disabled: true } : {}) },
    dataset: { codingNew: "" },
    children: [
      createIcon("add"),
      el("span", { className: "pgc-rail-name", text: MSG.new, dataset: { codingNewLabel: "" } }),
    ],
  });
  newBtn.addEventListener("click", () => {
    if (disabled) return;
    if (opts.onNewSession) opts.onNewSession();
    else onDialog({ kind: "new", workspace: model.root, name: model.rootName });
  });

  let popup: HTMLElement | null = null;
  let stopDismiss = () => {};
  const closeMenu = () => {
    if (popup) {
      stopDismiss();
      popup.remove();
      popup = null;
      moreBtn.setAttribute("aria-expanded", "false");
    }
  };

  const moreBtn = iconButton({
    icon: "more",
    label: MSG.newMore,
    className: narrow ? "pgc-touch" : undefined,
    expanded: false,
    disabled,
    attrs: { "data-coding-new-more": "" },
    onClick: () => {
      if (disabled) return;
      if (popup) {
        closeMenu();
        return;
      }
      const pop = el("div", {
        className: "pgc-menu pgc-new-menu",
        attrs: { role: "menu" },
        dataset: { codingNewMenu: "" },
      });

      const sessionItem = el("button", {
        className: "pgc-menu-item",
        attrs: { type: "button", role: "menuitem" },
        dataset: { codingNewEntry: "session" },
        children: [createIcon("chat"), el("span", { text: MSG.newSession })],
      });
      sessionItem.addEventListener("click", () => {
        closeMenu();
        if (opts.onNewSession) opts.onNewSession();
        else onDialog({ kind: "new", workspace: model.root, name: model.rootName });
      });

      const projectItem = el("button", {
        className: "pgc-menu-item",
        attrs: { type: "button", role: "menuitem" },
        dataset: { codingNewEntry: "project" },
        children: [createIcon("folder"), el("span", { text: MSG.newProject })],
      });
      projectItem.addEventListener("click", () => {
        closeMenu();
        if (opts.onNewProject) opts.onNewProject();
        else onDialog({ kind: "new", workspace: model.root, name: model.rootName, make: "project" });
      });

      const anyItem = el("button", {
        className: "pgc-menu-item",
        attrs: { type: "button", role: "menuitem" },
        dataset: { codingNewEntry: "any" },
        children: [createIcon("add"), el("span", { text: MSG.newThing })],
      });
      anyItem.addEventListener("click", () => {
        closeMenu();
        onDialog({ kind: "new", workspace: model.root, name: model.rootName });
      });

      pop.append(sessionItem, projectItem);
      for (const extra of opts.recommendedKinds ?? []) {
        if (extra.kind === "session" || extra.kind === "project") continue;
        const extraItem = el("button", {
          className: "pgc-menu-item",
          attrs: { type: "button", role: "menuitem" },
          dataset: { codingNewEntry: extra.kind },
          children: [createIcon("thing"), el("span", { text: kindEntryLabel(extra) })],
        });
        extraItem.addEventListener("click", () => {
          closeMenu();
          extra.onSelect();
        });
        pop.appendChild(extraItem);
      }
      pop.appendChild(anyItem);
      wrap.appendChild(pop);
      popup = pop;
      stopDismiss = dismissable(pop, moreBtn, moreBtn, closeMenu);
      sessionItem.focus();
      moreBtn.setAttribute("aria-expanded", "true");
    },
  });

  wrap.append(newBtn, moreBtn);
  return wrap;
}

export interface RailNewIconOptions {
  model: RailModel;
  disabled?: boolean;
  onPress: () => void;
}

/** Compact rail icon-only "+ New" trigger for collapsed desktop sidebar. */
export function renderRailNewIcon(opts: RailNewIconOptions): HTMLButtonElement | null {
  if (!opts.model.offersAny(opts.model.root)) return null;
  return iconButton({
    icon: "add",
    label: MSG.newSession,
    className: "pgc-compact-action",
    disabled: opts.disabled,
    attrs: { "data-coding-new": "" },
    onClick: () => {
      if (opts.disabled) return;
      opts.onPress();
    },
  });
}
