// Port of apps/p4/plugins/coding/settings-route.tsx.
// Manages the CODING_MANAGE rows and the Settings route controller for the Coding App main area.

import { el, iconButton } from "./dom.ts";
import { renderGlobalSettings, settingsHeading, settingsPageTitle } from "./global-settings.ts";
import { type CodingFocusTarget, type CodingShellLike, MSG } from "./types.ts";

export type SettingsManage = "opensWith" | "inheritThings";

/** A thing's Settings face opened from a session's Settings tab (share & manage are inline since Wave 19C 992d4b2ea). */
export type SessionSettingsDetail = { readonly kind: "thing"; readonly thing: string };

/** The session Settings overview or a single thing's Settings inside the tab. */
export type SessionSettingsPage = { readonly kind: "things" } | SessionSettingsDetail;

export const SESSION_SETTINGS_OVERVIEW: SessionSettingsPage = { kind: "things" };

/** Route parser/formatter for Session Settings (drops legacy /share and /manage sub-routes). */
export const sessionSettingsRoute = {
  parse(piece: readonly string[]): { readonly value: SessionSettingsPage; readonly inner: readonly string[] } | undefined {
    const [kind, thing] = piece;
    if (piece.length === 0) return { value: SESSION_SETTINGS_OVERVIEW, inner: [] };
    if (piece.length === 2 && kind === "thing" && thing) {
      return { value: { kind: "thing", thing }, inner: [] };
    }
    return undefined;
  },
  format(page: SessionSettingsPage): readonly string[] {
    if (page.kind === "things") return [];
    return ["thing", page.thing];
  },
};

/** Manage rows shown inside the Coding App's Settings faces (Move/Archive/Delete live in the rail menu). */
export const CODING_MANAGE: readonly SettingsManage[] = ["opensWith", "inheritThings"];

export interface SettingsRouteController {
  readonly shown: boolean;
  open(): void;
  close(): void;
  toggle(): void;
}

export function createSettingsRoute(opts: {
  getShown: () => boolean;
  onOpen: () => void;
  onClose: () => void;
}): SettingsRouteController {
  return {
    get shown() {
      return opts.getShown();
    },
    open: opts.onOpen,
    close: opts.onClose,
    toggle() {
      if (opts.getShown()) opts.onClose();
      else opts.onOpen();
    },
  };
}

export interface SettingsViewOptions {
  target: CodingFocusTarget;
  shell: CodingShellLike;
  opensWith?: string;
  inheritThings?: boolean;
  manage?: readonly SettingsManage[];
  onBack?: () => void;
  onChangeOpensWith?: (next: string) => Promise<void> | void;
  onChangeInheritThings?: (next: boolean) => Promise<void> | void;
  onRename?: (nextName: string) => Promise<void> | void;
  /** Where the page leaves what ends it. */
  onDrop?: (dispose: () => void) => void;
}

/** Shows the choices as they stand now in a view already drawn. */
export function syncSettingsChoices(view: HTMLElement, opensWith: string, inheritThings: boolean): void {
  const sel = view.querySelector<HTMLSelectElement>("[data-coding-opens-with]");
  if (sel && sel.value !== opensWith) sel.value = opensWith;
  const chk = view.querySelector<HTMLInputElement>("[data-coding-inherit-things]");
  if (chk) chk.checked = inheritThings;
}

export function renderSettingsView(opts: SettingsViewOptions): HTMLElement {
  // Nothing stands above Global for it to inherit from.
  const manage = opts.manage || (opts.target.targetKind === "pi" ? CODING_MANAGE.filter((row) => row !== "inheritThings") : CODING_MANAGE);
  const root = el("section", {
    className: "pgc-settings",
    attrs: { "aria-label": MSG.settingsOf(opts.target.name) },
    dataset: { codingSettings: opts.target.id, codingSettingsKind: opts.target.kind },
  });

  const isRoot = opts.target.targetKind === "pi";
  const title = settingsPageTitle(
    opts.target.name,
    opts.target.kind === "thing" ? MSG.thing : opts.target.targetKind === "session" ? MSG.sessionName : MSG.project,
    opts.target.kind === "thing" ? "thing" : opts.target.targetKind === "session" ? "chat" : "folder"
  );
  if (!isRoot) root.appendChild(title);
  if (opts.onBack && !isRoot) {
    const backBtn = iconButton({ icon: "back", label: MSG.back, attrs: { "data-coding-settings-back": "" }, onClick: () => opts.onBack?.() });
    title.appendChild(backBtn);
  }

  if (opts.onRename && !isRoot) {
    const renameRow = el("div", { className: "pgc-settings-row" });
    const label = el("label", { className: "pgc-settings-label", text: MSG.name });
    const input = el("input", {
      className: "pgc-input",
      attrs: { type: "text", value: opts.target.name, "aria-label": MSG.name },
      dataset: { codingSettingsRename: "" },
    });
    input.value = opts.target.name;
    const saveBtn = el("button", {
      className: "pgc-btn pgc-btn-primary",
      attrs: { type: "button" },
      text: MSG.save,
    });
    const status = el("div", { className: "pgc-muted pgc-settings-status" });
    const commit = async () => {
      const next = input.value.trim();
      if (!next || next === opts.target.name || saveBtn.disabled) return;
      saveBtn.disabled = true;
      try {
        await opts.onRename?.(next);
        status.textContent = "Saved.";
      } catch (err: any) {
        status.textContent = String(err?.message || err || "Failed to rename.");
      } finally {
        saveBtn.disabled = false;
      }
    };
    saveBtn.addEventListener("click", () => {
      void commit();
    });
    input.addEventListener("keydown", (ev: Event) => {
      if ((ev as KeyboardEvent).key === "Enter") {
        ev.preventDefault();
        void commit();
      }
    });
    const controls = el("div", { className: "pgc-settings-controls", children: [input, saveBtn] });
    renameRow.append(label, controls, status);
    root.appendChild(renameRow);
  }

  const list = el("div", { className: "pgc-settings-list", dataset: { codingSettingsManage: manage.join(",") } });

  if (manage.includes("opensWith")) {
    const row = el("div", { className: "pgc-settings-row", dataset: { codingManageRow: "opensWith" } });
    const lbl = el("span", { className: "pgc-settings-label", text: MSG.opensWith });
    const sel = el("select", {
      className: "pgc-select",
      attrs: { "aria-label": MSG.opensWith },
      dataset: { codingOpensWith: "" },
    });
    const choices = [
      { value: "coding", label: "Coding" },
      { value: "home", label: "Home" },
      { value: "workspace", label: "Workspace" },
    ];
    for (const c of choices) {
      const opt = el("option", { attrs: { value: c.value }, text: c.label });
      if ((opts.opensWith || "coding") === c.value) opt.selected = true;
      sel.appendChild(opt);
    }
    sel.value = opts.opensWith || "coding";
    const owStatus = el("span", { className: "pgc-muted pgc-settings-status" });
    let stored = sel.value;
    sel.addEventListener("change", () => {
      if (!opts.onChangeOpensWith) return;
      owStatus.textContent = "";
      const before = stored;
      const next = sel.value;
      stored = next;
      Promise.resolve(opts.onChangeOpensWith(next)).catch((err: any) => {
        if (stored === next) {
          stored = before;
          sel.value = before;
        }
        owStatus.textContent = String(err?.message || err || "Failed to update.");
      });
    });
    row.append(lbl, sel, owStatus);
    list.appendChild(row);
  }

  if (manage.includes("inheritThings")) {
    const row = el("label", {
      className: "pgc-settings-row pgc-settings-toggle",
      dataset: { codingManageRow: "inheritThings" },
    });
    const lbl = el("span", { className: "pgc-settings-label", text: MSG.inheritThings });
    const chk = el("input", {
      attrs: { type: "checkbox", "aria-label": MSG.inheritThings },
      dataset: { codingInheritThings: "" },
    });
    const inhStatus = el("span", { className: "pgc-muted pgc-settings-status" });
    chk.checked = opts.inheritThings !== false;
    chk.addEventListener("change", () => {
      if (!opts.onChangeInheritThings) return;
      inhStatus.textContent = "";
      const next = chk.checked;
      Promise.resolve(opts.onChangeInheritThings(next)).catch((err: any) => {
        chk.checked = !next;
        inhStatus.textContent = String(err?.message || err || "Failed to update.");
      });
    });
    row.append(lbl, chk, inhStatus);
    list.appendChild(row);
  }

  if (isRoot) {
    return renderGlobalSettings({
      shell: opts.shell,
      manage: [list, el("p", { className: "pgc-set-note", text: MSG.topFixed })],
      onDrop: opts.onDrop,
    });
  }
  root.append(settingsHeading(MSG.manage), list);
  return root;
}
