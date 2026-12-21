// Three-state rail things switch (v2): "none" | "content" | "all", defaulting to "content".
// Cleanly upgrades legacy boolean (v1) records and persists per device via localStorage.

import { iconButton } from "./dom.ts";
import { type IconName, MSG, type RailSwitches, type RailThings } from "./types.ts";

export const RAIL_SWITCHES_STORAGE_KEY = "pig-roam.coding.rail-switches";
export const RAIL_SWITCHES_VERSION = 2;

export const DEFAULT_RAIL_SWITCHES: RailSwitches = { things: "content" };

const TURN: Readonly<Record<RailThings, { readonly next: RailThings; readonly label: () => string; readonly icon: IconName }>> = {
  none: { next: "content", label: () => MSG.showContent, icon: "layersNone" },
  content: { next: "all", label: () => MSG.showAllThings, icon: "layersContent" },
  all: { next: "none", label: () => MSG.hideThings, icon: "layersAll" },
};

export function isRailThings(value: unknown): value is RailThings {
  return value === "none" || value === "content" || value === "all";
}

export function nextRailThings(current: RailThings): RailThings {
  return TURN[current].next;
}

export function thingsSwitchLabel(current: RailThings): string {
  return TURN[current].label();
}

export function thingsSwitchIcon(current: RailThings): IconName {
  return TURN[current].icon;
}

/**
 * Normalizes stored rail switch state to v2 `{ things: "none" | "content" | "all" }`.
 * Legacy boolean states (`true` -> `"all"`, `false` -> `"none"`) upgrade cleanly;
 * unknown or corrupt values fall back to the default `"content"`.
 */
export function normalizeRailSwitches(raw: unknown): RailSwitches {
  let candidate: unknown = raw;
  if (typeof candidate === "string") {
    const trimmed = candidate.trim();
    if (isRailThings(trimmed)) return { things: trimmed };
    if (trimmed === "true") return { things: "all" };
    if (trimmed === "false") return { things: "none" };
    try {
      candidate = JSON.parse(trimmed);
    } catch {
      return DEFAULT_RAIL_SWITCHES;
    }
  }

  if (typeof candidate === "boolean") {
    return { things: candidate ? "all" : "none" };
  }

  if (candidate && typeof candidate === "object") {
    const rec = candidate as Record<string, unknown>;
    if (isRailThings(rec.things)) {
      return { things: rec.things };
    }
    if (typeof rec.things === "boolean") {
      return { things: rec.things ? "all" : "none" };
    }
    if (typeof rec.showThings === "boolean") {
      return { things: rec.showThings ? "all" : "none" };
    }
  }

  return DEFAULT_RAIL_SWITCHES;
}

export function loadRailSwitches(storageKey = RAIL_SWITCHES_STORAGE_KEY): RailSwitches {
  try {
    if (typeof localStorage === "undefined") return DEFAULT_RAIL_SWITCHES;
    const raw = localStorage.getItem(storageKey);
    if (!raw) return DEFAULT_RAIL_SWITCHES;
    return normalizeRailSwitches(raw);
  } catch {
    return DEFAULT_RAIL_SWITCHES;
  }
}

export function saveRailSwitches(next: RailSwitches, storageKey = RAIL_SWITCHES_STORAGE_KEY): void {
  try {
    if (typeof localStorage !== "undefined") {
      localStorage.setItem(
        storageKey,
        JSON.stringify({
          version: RAIL_SWITCHES_VERSION,
          things: next.things,
        })
      );
    }
  } catch {
    // Storage unavailable or blocked by browser privacy settings.
  }
}

export interface ThingsSwitchButtonOptions {
  value: RailThings;
  disabled?: boolean;
  onChange: (next: RailThings) => void;
}

export function renderThingsSwitchButton(opts: ThingsSwitchButtonOptions): HTMLButtonElement {
  return iconButton({
    icon: thingsSwitchIcon(opts.value),
    label: thingsSwitchLabel(opts.value),
    className: "pgc-things-switch",
    disabled: opts.disabled,
    attrs: {
      "data-coding-things-switch": opts.value,
      "data-coding-things-version": String(RAIL_SWITCHES_VERSION),
    },
    onClick: () => {
      opts.onChange(nextRailThings(opts.value));
    },
  });
}
