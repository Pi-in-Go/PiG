// Port of apps/p4/plugins/coding/focus-header.tsx.
// Header for a thing, person, or group target in the Coding App main area.

import { el } from "./dom.ts";
import { renderMainHeader } from "./main-header.ts";
import { iconForKind } from "./rail-model.ts";
import type { SettingsRouteController } from "./settings-route.ts";
import { type CodingFocusTarget, type IconName, MSG } from "./types.ts";

export interface FocusHeaderOptions {
  target: Exclude<CodingFocusTarget, { readonly kind: "workspace" }>;
  settings: SettingsRouteController;
  narrow?: boolean;
  onOpenRail?: () => void;
  onRenameThing?: (nextName: string) => Promise<void> | void;
  actions?: HTMLElement[];
}

export function renderFocusHeader(opts: FocusHeaderOptions): HTMLElement {
  const iconName: IconName =
    opts.target.kind === "group"
      ? "people"
      : opts.target.kind === "person"
        ? "person"
        : iconForKind(opts.target.targetKind || "thing");

  const showInlineTitle = (opts.settings.shown || opts.target.gear === "only") && opts.target.kind === "thing";
  let titleNode: HTMLElement | undefined;

  if (showInlineTitle) {
    const input = el("input", {
      className: "pgc-inline-title",
      attrs: {
        type: "text",
        "aria-label": MSG.name,
        value: opts.target.name,
      },
      dataset: { codingThingTitle: opts.target.id },
    });
    input.value = opts.target.name;
    const commit = () => {
      const next = input.value.trim();
      if (next && next !== opts.target.name) {
        void opts.onRenameThing?.(next);
      }
    };
    input.addEventListener("blur", commit);
    input.addEventListener("keydown", (ev: Event) => {
      const ke = ev as KeyboardEvent;
      if (ke.key === "Enter") {
        ke.preventDefault();
        commit();
      } else if (ke.key === "Escape") {
        input.value = opts.target.name;
      }
    });
    titleNode = input;
  }

  return renderMainHeader({
    mark: iconName,
    name: opts.target.name,
    titleNode,
    gear: opts.target.gear,
    settings: opts.settings,
    narrow: opts.narrow,
    onOpenRail: opts.onOpenRail,
    actions: opts.actions,
    dataAttrs: { "data-coding-focus-header": opts.target.kind },
  });
}
