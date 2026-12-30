// Port of apps/p4/plugins/sessions/location-picker.tsx.
// Renders a location trigger (`pill`, `row`, or `line`) that opens `LocationChoices` inside a CSP-strict popover/sheet frame.
// Read-only without `onChange`.

import { btn, clearNode, el, type FolderPath, type Location, type MachineId, type MachineRow, MSG } from "./types.ts";
import { type BrowseEntry, LocationChoices } from "./location-sheet.ts";
import { type LocationLook, LocationWords } from "./location-words.ts";

export interface LocationPickerOptions {
  readonly value: Location | null;
  readonly onChange?: (location: Location | null) => void;
  readonly empty?: string;
  readonly look: LocationLook;
  readonly machines: readonly MachineRow[];
  readonly thisDeviceId?: MachineId;
  readonly home?: FolderPath | null;
  readonly homeByMachine?: Record<string, FolderPath | null>;
  readonly recentFolders?: readonly FolderPath[];
  readonly recentByMachine?: Record<string, readonly FolderPath[]>;
  readonly onBrowseList?: (machine: MachineId, folder: FolderPath | null) => Promise<readonly BrowseEntry[]>;
  readonly popoverMode?: "popover" | "sheet";
}

export function LocationPickerView(opts: LocationPickerOptions): HTMLElement {
  const effectiveHome =
    opts.home !== undefined
      ? opts.home
      : opts.value !== null
        ? (opts.homeByMachine?.[opts.value.machine] ?? null)
        : (opts.thisDeviceId ? (opts.homeByMachine?.[opts.thisDeviceId] ?? null) : null);

  const words = LocationWords({
    value: opts.value,
    empty: opts.empty,
    look: opts.look,
    machines: opts.machines,
    thisDeviceId: opts.thisDeviceId,
    home: effectiveHome,
  });

  if (opts.onChange === undefined) {
    const read = el("span", "snt-loc-read", undefined, { "data-sessions-location-words": "" });
    read.appendChild(words);
    return read;
  }

  const wrap = el("div", "snt-picker-wrap");
  let isOpen = false;
  let popupEl: HTMLElement | null = null;

  const trigger =
    opts.look === "line"
      ? el("button", "snt-loc-line", undefined, {
          type: "button",
          "data-sessions-location": "",
          "aria-expanded": "false",
        })
      : opts.look === "pill"
        ? el("button", "snt-loc-pill", undefined, {
            type: "button",
            "data-sessions-location": "",
            "aria-expanded": "false",
          })
        : el("button", "snt-loc-row", undefined, {
            type: "button",
            "data-sessions-location": "",
            "aria-expanded": "false",
          });

  if (opts.look === "pill") {
    trigger.append(el("span", "snt-loc-icon", "▤"), words, el("span", "snt-loc-caret", "▾"));
  } else if (opts.look === "row") {
    trigger.append(words, el("span", "snt-loc-chevron", "›"));
  } else {
    trigger.appendChild(words);
  }

  const onKeyDown = (ev: Event): void => {
    const ke = ev as KeyboardEvent;
    if (ke.key === "Escape" && isOpen) {
      ev.stopPropagation();
      close();
    }
  };

  const close = (): void => {
    if (!isOpen) return;
    isOpen = false;
    trigger.setAttribute("aria-expanded", "false");
    if (popupEl) {
      popupEl.remove();
      popupEl = null;
    }
    wrap.removeEventListener("keydown", onKeyDown);
    trigger.focus();
  };

  const open = (): void => {
    if (isOpen) {
      close();
      return;
    }
    isOpen = true;
    trigger.setAttribute("aria-expanded", "true");
    const mode = opts.popoverMode ?? "popover";
    const frame = el("div", `snt-picker-frame snt-picker-${mode}`, undefined, {
      role: "dialog",
      "aria-label": MSG.whereItWorks,
      "data-sessions-location-popup": "",
      "data-picker-mode": mode,
    });
    const header = el("div", "snt-picker-header");
    header.append(
      el("span", "snt-picker-title", MSG.whereItWorks),
      btn("×", "snt-icon-btn", () => close(), {
        "aria-label": MSG.close,
        "data-sessions-location-close": "",
      }),
    );

    const choices = LocationChoices({
      value: opts.value,
      nullIsHome: opts.empty === undefined,
      machines: opts.machines,
      thisDeviceId: opts.thisDeviceId,
      homeByMachine: opts.homeByMachine ?? (opts.home && opts.thisDeviceId ? { [opts.thisDeviceId]: opts.home } : undefined),
      recentFolders: opts.recentFolders,
      recentByMachine: opts.recentByMachine,
      onBrowseList: opts.onBrowseList,
      onPick: (location) => {
        close();
        opts.onChange?.(location);
      },
    });

    frame.append(header, choices);
    popupEl = frame;
    wrap.appendChild(frame);
    wrap.addEventListener("keydown", onKeyDown);
  };

  trigger.addEventListener("click", () => {
    if (isOpen) close();
    else open();
  });

  wrap.appendChild(trigger);
  return wrap;
}

/** The start screen's pill (`StartLocationPicker`): the picker as a pill for a new session. */
export function StartLocationPill(
  props: Omit<LocationPickerOptions, "look">,
): HTMLElement {
  return LocationPickerView({ ...props, look: "pill" });
}
