// Port of apps/p4/plugins/sessions/session-location.tsx.
// Shows where a session runs: editable `LocationPickerView` (look: "line") when `canConfigure`,
// with muted "from the next run" when a running location differs from the chosen location,
// or read-only button opening a summary popover/sheet with Machine, Folder, and full path.

import {
  btn,
  el,
  type FolderPath,
  type Location,
  type MachineId,
  type MachineRow,
  makeErrorLine,
  MSG,
  setErrorLine,
} from "./types.ts";
import { LocationPickerView } from "./location-picker.ts";
import type { BrowseEntry } from "./location-sheet.ts";
import { HOME, shortened } from "./location-words.ts";

/** Whether two locations are the same folder on the same machine. */
export function sameLocation(a: Location, b: Location): boolean {
  return a.machine === b.machine && a.folder === b.folder;
}

export interface SessionLocationOptions {
  readonly chosen: Location | null;
  readonly running?: Location;
  readonly canConfigure: boolean;
  readonly machines: readonly MachineRow[];
  readonly thisDeviceId?: MachineId;
  readonly home?: FolderPath | null;
  readonly homeByMachine?: Record<string, FolderPath | null>;
  readonly recentFolders?: readonly FolderPath[];
  readonly onMove?: (location: Location) => Promise<void> | void;
  readonly onBrowseList?: (machine: MachineId, folder: FolderPath | null) => Promise<readonly BrowseEntry[]>;
}

export function SessionLocationView(opts: SessionLocationOptions): HTMLElement {
  const host = el("div", "snt-session-location");
  if (opts.chosen === null) {
    host.hidden = true;
    return host;
  }

  const chosen = opts.chosen;
  const home = opts.home ?? opts.homeByMachine?.[chosen.machine] ?? null;

  if (opts.canConfigure && opts.onMove) {
    const errorLine = makeErrorLine();
    const row = el("span", "snt-session-where");
    const picker = LocationPickerView({
      look: "line",
      value: chosen,
      machines: opts.machines,
      thisDeviceId: opts.thisDeviceId,
      home,
      homeByMachine: opts.homeByMachine,
      recentFolders: opts.recentFolders,
      onBrowseList: opts.onBrowseList,
      onChange: (next) => {
        if (!next) return;
        setErrorLine(errorLine, "");
        try {
          const result = opts.onMove?.(next);
          if (result && typeof (result as Promise<void>).catch === "function") {
            (result as Promise<void>).catch((err) => setErrorLine(errorLine, err));
          }
        } catch (err) {
          setErrorLine(errorLine, err);
        }
      },
    });
    row.appendChild(picker);
    if (opts.running !== undefined && !sameLocation(opts.running, chosen)) {
      row.appendChild(
        el("span", "snt-session-later", MSG.fromNextRun, { "data-sessions-where-later": "" }),
      );
    }
    host.classList.add("snt-picked");
    host.append(row, errorLine);
    return host;
  }

  // Read-only mode: button opening full details popover
  const machineName =
    opts.machines.find((r) => r.machine === chosen.machine)?.name ?? chosen.machine;
  const here = opts.thisDeviceId !== undefined && chosen.machine === opts.thisDeviceId;
  const words = shortened(chosen.folder, home);

  const trigger = el(
    "button",
    "snt-loc-line",
    here ? words : MSG.machineFolder(machineName, words),
    { type: "button", "data-sessions-where": "", "aria-expanded": "false" },
  );

  let popup: HTMLElement | null = null;
  const close = (): void => {
    if (!popup) return;
    popup.remove();
    popup = null;
    trigger.setAttribute("aria-expanded", "false");
  };

  trigger.addEventListener("click", () => {
    if (popup) {
      close();
      return;
    }
    trigger.setAttribute("aria-expanded", "true");
    const frame = el("div", "snt-picker-frame snt-picker-popover", undefined, {
      role: "dialog",
      "aria-label": MSG.whereItRuns,
      "data-sessions-where-popup": "",
    });
    const header = el("div", "snt-picker-header");
    header.append(
      el("span", "snt-picker-title", MSG.whereItRuns),
      btn("×", "snt-icon-btn", close, { "aria-label": MSG.close }),
    );
    const rows = el("div", "snt-kv-list");
    const machineRow = el("div", "snt-kv-row");
    machineRow.append(el("span", "snt-kv-label", MSG.machineHeading), el("span", "snt-kv-value", machineName));
    const folderRow = el("div", "snt-kv-row");
    folderRow.append(
      el("span", "snt-kv-label", words === HOME ? MSG.home : MSG.folderRow),
      el("span", "snt-kv-value", words),
    );
    rows.append(machineRow, folderRow);
    const note = el("p", "snt-row-note snt-full-folder", chosen.folder, {
      "data-sessions-where-folder": "",
    });
    frame.append(header, rows, note);
    frame.addEventListener("keydown", (ev) => {
      if ((ev as KeyboardEvent).key === "Escape") {
        ev.stopPropagation();
        close();
      }
    });
    popup = frame;
    host.appendChild(frame);
  });

  host.appendChild(trigger);
  return host;
}
