// Port of apps/p4/plugins/sessions/location-sheet.tsx.
// Two-state location chooser:
//   - choosing: searchable list of machines (This device first, offline disabled), home, up to 5 recent folders, Browse…
//   - browsing: Back + machine title bar + inline folder browser ("Use this folder"). Back returns to choosing, not close.

import { btn, clearNode, el, type FolderPath, type Location, type MachineId, type MachineRow, MSG } from "./types.ts";
import { shortened } from "./location-words.ts";

export interface BrowseEntry {
  readonly path: FolderPath;
  readonly name: string;
  readonly isDir?: boolean;
}

export interface LocationChoicesOptions {
  readonly value: Location | null;
  readonly nullIsHome: boolean;
  readonly machines: readonly MachineRow[];
  readonly thisDeviceId?: MachineId;
  readonly homeByMachine?: Record<string, FolderPath | null>;
  readonly recentByMachine?: Record<string, readonly FolderPath[]>;
  readonly recentFolders?: readonly FolderPath[];
  readonly onPick: (location: Location) => void;
  readonly onBrowseList?: (machine: MachineId, folder: FolderPath | null) => Promise<readonly BrowseEntry[]>;
}

/** Order usable machines with This device first, then others sorted by name. */
export function sortUsableMachines(
  machines: readonly MachineRow[],
  thisDeviceId?: MachineId,
): MachineRow[] {
  const usable = machines.filter((row) => row.usable);
  const first = usable.filter((row) => thisDeviceId !== undefined && row.machine === thisDeviceId);
  const rest = usable
    .filter((row) => thisDeviceId === undefined || row.machine !== thisDeviceId)
    .sort((a, b) => a.name.localeCompare(b.name));
  return [...first, ...rest];
}

/** Case-insensitive multi-word filter matching all space-separated tokens. */
export function matchesQuery(haystack: string, query: string): boolean {
  const tokens = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (tokens.length === 0) return true;
  const target = haystack.toLowerCase();
  return tokens.every((tok) => target.includes(tok));
}

export function LocationChoices(opts: LocationChoicesOptions): HTMLElement {
  const root = el("div", "snt-choices");
  const sorted = sortUsableMachines(opts.machines, opts.thisDeviceId);
  const fallbackMachine = opts.thisDeviceId ?? sorted[0]?.machine ?? "local";
  let selectedMachine: MachineId = opts.value?.machine ?? fallbackMachine;
  // `undefined` = choosing state; `null` = browsing from machine home; string = browsing from that folder.
  let browsingStart: FolderPath | null | undefined = undefined;
  let searchQuery = "";
  let browseEntries: readonly BrowseEntry[] = [];
  let browsePath: FolderPath = "";
  let browseLoading = false;
  let browseError = "";
  let browseToken = 0;

  const homeOf = (machine: MachineId): FolderPath | null => {
    const raw = opts.homeByMachine?.[machine];
    return raw === undefined ? null : raw;
  };

  const recentsOf = (machine: MachineId): readonly FolderPath[] => {
    const specific = opts.recentByMachine?.[machine];
    if (specific) return specific.slice(0, 5);
    if (opts.thisDeviceId === undefined || machine === opts.thisDeviceId) {
      return (opts.recentFolders ?? []).slice(0, 5);
    }
    return [];
  };

  const isCurrent = (machine: MachineId, folder: FolderPath): boolean => {
    const home = homeOf(machine);
    if (opts.value === null) {
      return opts.nullIsHome && (opts.thisDeviceId === undefined || machine === opts.thisDeviceId) && folder === home;
    }
    return opts.value.machine === machine && opts.value.folder === folder;
  };

  const loadBrowse = async (machine: MachineId, start: FolderPath | null): Promise<void> => {
    const token = ++browseToken;
    browseLoading = true;
    browseError = "";
    browsePath = start ?? homeOf(machine) ?? "";
    render();
    if (!opts.onBrowseList) {
      browseLoading = false;
      browseEntries = [];
      render();
      return;
    }
    try {
      const list = await opts.onBrowseList(machine, start);
      if (token !== browseToken) return;
      browseEntries = list;
      browseLoading = false;
      render();
    } catch (err) {
      if (token !== browseToken) return;
      browseLoading = false;
      browseError = err instanceof Error ? err.message : String(err);
      render();
    }
  };

  const renderChoose = (): void => {
    root.setAttribute("data-sessions-location-choose", "");
    root.removeAttribute("data-sessions-location-browsing");

    const searchInput = el("input", "snt-search", undefined, {
      type: "search",
      placeholder: MSG.searchLocations,
      "aria-label": MSG.searchLocations,
      "data-sessions-location-search": "",
    });
    searchInput.value = searchQuery;
    searchInput.addEventListener("input", () => {
      searchQuery = searchInput.value;
      renderLists();
    });

    const listsWrap = el("div", "snt-choice-sections");
    root.append(searchInput, listsWrap);

    const renderLists = (): void => {
      clearNode(listsWrap);

      const machineHeading = el("div", "snt-row-heading", MSG.machineHeading);
      const machineList = el("ul", "snt-choice-list", undefined, { "data-sessions-location-machines": "" });
      const filteredMachines = sorted.filter(
        (row) => matchesQuery(`${row.name} ${row.machine}`, searchQuery),
      );

      for (const row of filteredMachines) {
        const offline = row.status === "unavailable";
        const current = row.machine === selectedMachine;
        const li = el("li", "snt-choice-item");
        const button = el("button", `snt-choice-row${current ? " is-current" : ""}`, undefined, {
          type: "button",
          "data-sessions-location-machine": row.machine,
          disabled: offline ? true : undefined,
          "aria-pressed": current ? "true" : "false",
        });
        if (offline) button.disabled = true;
        const label = el("span", "snt-choice-name", row.name);
        const end = el(
          "span",
          "snt-choice-end",
          offline ? MSG.machineOffline : current ? "✓" : "",
        );
        button.append(label, end);
        if (!offline) {
          button.addEventListener("click", () => {
            selectedMachine = row.machine;
            render();
          });
        }
        li.appendChild(button);
        machineList.appendChild(li);
      }

      const activeMachineRow = sorted.find((r) => r.machine === selectedMachine);
      const activeName = activeMachineRow?.name ?? MSG.thisDevice;
      const home = homeOf(selectedMachine);
      const recents = recentsOf(selectedMachine).filter((folder) => folder !== home);

      const folderHeading = el("div", "snt-row-heading", MSG.folderOnMachine(activeName));
      const folderList = el("ul", "snt-choice-list", undefined, { "data-sessions-location-folders": "" });

      let folderCount = 0;

      // Home row
      if (matchesQuery(`${MSG.home} ${home ?? ""}`, searchQuery)) {
        folderCount++;
        const homeCurrent = home !== null && isCurrent(selectedMachine, home);
        const li = el("li", "snt-choice-item");
        const button = el("button", `snt-choice-row${homeCurrent ? " is-current" : ""}`, undefined, {
          type: "button",
          "data-sessions-location-home": "",
          disabled: home === null ? true : undefined,
        });
        if (home === null) button.disabled = true;
        button.append(
          el("span", "snt-choice-name", MSG.home),
          el("span", "snt-choice-end snt-path", home === null ? MSG.connecting : home),
        );
        if (home !== null) {
          button.addEventListener("click", () => {
            opts.onPick({ machine: selectedMachine, folder: home });
          });
        }
        li.appendChild(button);
        folderList.appendChild(li);
      }

      // Recent folders (up to 5, excluding home)
      for (const folder of recents) {
        const display = shortened(folder, home);
        if (!matchesQuery(`${display} ${folder}`, searchQuery)) continue;
        folderCount++;
        const current = isCurrent(selectedMachine, folder);
        const li = el("li", "snt-choice-item");
        const button = el("button", `snt-choice-row${current ? " is-current" : ""}`, undefined, {
          type: "button",
          "data-sessions-location-recent": folder,
        });
        button.append(
          el("span", "snt-choice-name", display),
          el("span", "snt-choice-end", current ? "✓" : ""),
        );
        button.addEventListener("click", () => {
          opts.onPick({ machine: selectedMachine, folder });
        });
        li.appendChild(button);
        folderList.appendChild(li);
      }

      // Browse… row (only when browse handler is provided)
      if (opts.onBrowseList && matchesQuery(MSG.browse, searchQuery)) {
        folderCount++;
        const shownFolder =
          opts.value !== null && opts.value.machine === selectedMachine ? opts.value.folder : home;
        const li = el("li", "snt-choice-item");
        const button = el("button", "snt-choice-row", undefined, {
          type: "button",
          "data-sessions-location-browse": "",
        });
        button.append(
          el("span", "snt-choice-name", MSG.browse),
          el("span", "snt-choice-end", "›"),
        );
        button.addEventListener("click", () => {
          browsingStart = shownFolder;
          void loadBrowse(selectedMachine, shownFolder);
        });
        li.appendChild(button);
        folderList.appendChild(li);
      }

      listsWrap.append(machineHeading, machineList, folderHeading, folderList);
      if (filteredMachines.length === 0 && folderCount === 0) {
        listsWrap.appendChild(el("p", "snt-muted", MSG.noMatchingLocations));
      }
    };

    renderLists();
  };

  const renderBrowse = (): void => {
    root.removeAttribute("data-sessions-location-choose");
    root.setAttribute("data-sessions-location-browsing", "");

    const machineName = sorted.find((r) => r.machine === selectedMachine)?.name ?? MSG.thisDevice;
    const bar = el("div", "snt-browse-bar");
    const backBtn = btn(`‹ ${MSG.back}`, "snt-btn snt-btn-ghost", () => {
      browseToken++;
      browsingStart = undefined;
      render();
    }, { "data-sessions-location-back": "" });
    const title = el("span", "snt-browse-title", machineName);
    bar.append(backBtn, title);

    const pathForm = el("form", "snt-browse-form");
    const pathInput = el("input", "snt-input", undefined, {
      type: "text",
      placeholder: MSG.folderPlaceholder,
      "aria-label": MSG.folderRow,
      "data-sessions-location-browse-input": "",
    });
    pathInput.value = browsePath;
    pathInput.addEventListener("input", () => {
      browsePath = pathInput.value;
    });
    const useBtn = btn(MSG.useFolder, "snt-btn snt-btn-primary", () => {
      const target = pathInput.value.trim();
      if (!target) return;
      opts.onPick({ machine: selectedMachine, folder: target });
    }, { "data-sessions-location-use": "" });
    pathForm.addEventListener("submit", (ev) => {
      ev.preventDefault();
      const target = pathInput.value.trim();
      if (!target) return;
      opts.onPick({ machine: selectedMachine, folder: target });
    });
    pathForm.append(pathInput, useBtn);

    root.append(bar, pathForm);

    if (browseLoading) {
      root.appendChild(el("p", "snt-muted", MSG.loading));
      return;
    }
    if (browseError) {
      root.appendChild(el("p", "snt-error", browseError, { role: "alert" }));
    }
    const list = el("ul", "snt-choice-list", undefined, { "data-sessions-location-browse-list": "" });
    for (const entry of browseEntries) {
      const li = el("li", "snt-choice-item");
      const button = el("button", "snt-choice-row", undefined, {
        type: "button",
        "data-sessions-location-browse-entry": entry.path,
      });
      button.append(
        el("span", "snt-choice-name", entry.name),
        el("span", "snt-choice-end", entry.isDir === false ? "" : "›"),
      );
      button.addEventListener("click", () => {
        if (entry.isDir === false) return;
        opts.onPick({ machine: selectedMachine, folder: entry.path });
      });
      li.appendChild(button);
      list.appendChild(li);
    }
    root.appendChild(list);
  };

  const render = (): void => {
    clearNode(root);
    if (browsingStart !== undefined) renderBrowse();
    else renderChoose();
  };

  render();
  return root;
}
