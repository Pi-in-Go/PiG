// Port of apps/p4/plugins/coding/place-picker.tsx.
// Where a new session is made: a trigger opening the page of places, "New project…" and "Choose a folder…".

import { type CommandPage, openCommandPage, type PageRow } from "./command-page.ts";
import { basenameOf, createIcon, el, matchesWords } from "./dom.ts";
import { iconForKind } from "./rail-model.ts";
import { MSG, type PlaceOption, type WorkspaceId } from "./types.ts";

export interface PlacePickerOptions {
  root: WorkspaceId;
  value: WorkspaceId;
  places: readonly PlaceOption[];
  /** The trigger's words in the place's stead. */
  label?: HTMLElement;
  onChange: (place: WorkspaceId) => void;
  /** Opens the form a project is made with. */
  onNewProject?: () => void;
  /** The page a folder is chosen on instead of a project. */
  folder?: () => CommandPage;
  /** Called once the page closed: a holder that drew the trigger again puts the focus on the new one. */
  onClosed?: () => void;
}

export function renderPlacePicker(opts: PlacePickerOptions): HTMLElement {
  const wrap = el("div", { className: "pgc-picker-wrap" });
  const chosen = opts.places.find((p) => p.workspace === opts.value);
  let value = opts.value;
  let close: (() => void) | undefined;

  const trigger = el("button", {
    className: "pgc-where-trigger",
    attrs: { type: "button", "aria-expanded": "false", "aria-haspopup": "dialog" },
    dataset: { codingWhere: opts.value },
    children: [
      opts.label ? null : createIcon(iconForKind(chosen?.kind || "project")),
      el("span", { className: "pgc-where-name", children: [opts.label ?? document.createTextNode(chosen?.name || basenameOf(opts.value))] }),
      createIcon("arrowDown"),
    ],
  });

  const page = (): CommandPage => ({
    title: MSG.changeProject,
    dataset: { codingWherePopup: "" },
    inputDataset: { codingWhereQuery: "" },
    groups(query) {
      const places = [...opts.places].sort(
        (a, b) => Number(b.workspace === opts.root) - Number(a.workspace === opts.root) || a.text.localeCompare(b.text)
      );
      const rows = places
        .filter((p) => matchesWords(p.kind === "pi" ? `${MSG.noProject} ${p.name}` : p.text || p.name, query))
        .map((place): PageRow => ({
          icon: iconForKind(place.kind),
          // Global is where a session with no project is made.
          title: place.kind === "pi" ? MSG.noProject : place.name,
          // Two folders may have one name.
          hint: place.kind === "pi" ? place.name : places.some((p) => p !== place && p.name === place.name) ? place.path : undefined,
          current: place.workspace === value,
          dataset: { codingWherePlace: place.workspace },
          run() {
            value = place.workspace;
            trigger.dataset.codingWhere = value;
            // A holder with words of its own draws the picker again.
            if (!opts.label) trigger.querySelector(".pgc-where-name")!.textContent = place.name;
            opts.onChange(place.workspace);
          },
        }));
      if (opts.onNewProject && matchesWords(MSG.newProjectHere, query))
        rows.push({ icon: "add", title: MSG.newProjectHere, dataset: { codingWhereNewProject: "" }, run: opts.onNewProject });
      if (opts.folder && matchesWords(MSG.chooseAFolder, query))
        rows.push({ icon: "folder", title: MSG.chooseAFolder, dataset: { codingWhereFolder: "" }, page: opts.folder });
      return [{ title: MSG.whereTitle, rows }];
    },
  });

  trigger.addEventListener("click", () => {
    if (close) return;
    trigger.setAttribute("aria-expanded", "true");
    close = openCommandPage(wrap, page(), () => {
      close = undefined;
      trigger.setAttribute("aria-expanded", "false");
      opts.onClosed?.();
    });
  });

  wrap.appendChild(trigger);
  return wrap;
}
