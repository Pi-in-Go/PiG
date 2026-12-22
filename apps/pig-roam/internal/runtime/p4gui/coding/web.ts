// Entrypoint for @pig-roam/gui-coding (ID: "gui-coding").
// Ports the 19 upstream apps/p4/plugins/coding TSX views into CSP-strict pure-TS DOM components.

import { defineFacet } from "@pig-roam/app/v1/web";
import { mountCodingApp } from "./coding-app.ts";
import { ensureStylesheet } from "./dom.ts";
import { MSG } from "./types.ts";

export const PLUGIN_ID = "gui-coding";
export const PACKAGE_NAME = "@pig-roam/gui-coding";

export { renderAddViewButton, hasAddChoices, hasUnopenedThings } from "./add-view.ts";
export { mountCodingApp } from "./coding-app.ts";
export { renderFocusHeader } from "./focus-header.ts";
export { createInboxStore, renderInboxView } from "./inbox-view.ts";
export { renderMainHeader } from "./main-header.ts";
export { renderPlacePicker } from "./place-picker.ts";
export { createRailStore, ROOT_ID } from "./rail-data.ts";
export { renderRailDialog } from "./rail-dialogs.ts";
export { renderRailFoot } from "./rail-foot.ts";
export { fetchActiveSessions, fetchInboxCount, formatInboxBadge, formatInboxLabel, renderRailInboxButton } from "./rail-inbox.ts";
export { renderRowMenu } from "./rail-menu.ts";
export { buildLevel, buildRowMenuItems, groupMenuItems, groupThingsByKind, splitSessions } from "./rail-model.ts";
export { renderRailNew, renderRailNewIcon } from "./rail-new.ts";
export { renderRailRow, renderRowFold } from "./rail-row-view.ts";
export { renderRailSearch, renderRailSearchIcon } from "./rail-search.ts";
export { renderPlacesSection } from "./rail-sections.ts";
export {
  DEFAULT_RAIL_SWITCHES,
  loadRailSwitches,
  nextRailThings,
  normalizeRailSwitches,
  RAIL_SWITCHES_STORAGE_KEY,
  RAIL_SWITCHES_VERSION,
  renderThingsSwitchButton,
  saveRailSwitches,
} from "./rail-switches.ts";
export { renderRailView } from "./rail-view.ts";
export { renderSessionArea } from "./session-area.ts";
export { renderSessionHere } from "./session-here.ts";
export { markOfRow, renderSessionMarkIcon, renderSessionTime } from "./session-rows.ts";
export { createSessionSettingsStore, renderSessionSettings } from "./session-settings.ts";
export { renderSessionStrip, TRANSCRIPT_PANE_ID } from "./session-strip.ts";
export { createSessionTabsModel, DEFAULT_SIDE_ENTRIES } from "./session-tabs.ts";
export { renderSessionThings, sessionThingRows } from "./session-things.ts";
export { CODING_MANAGE, createSettingsRoute, renderSettingsView } from "./settings-route.ts";
export { renderStartComposer } from "./start-composer.ts";

export default defineFacet((host) => {
  ensureStylesheet(host.shell, PACKAGE_NAME);

  const disposers: Array<() => void> = [];

  disposers.push(
    host.registerView({
      id: "gui-coding-app",
      slot: "inspector",
      title: MSG.app,
      order: 72,
      render(el, ctx) {
        const handle = mountCodingApp(el, ctx.shell);
        return () => handle.dispose();
      },
    })
  );

  disposers.push(
    host.registerPaletteAction({
      id: "gui-coding.new-session",
      label: "Coding: New session",
      category: "Coding",
      shortcut: "Cmd+Shift+N",
      keywords: "new start session coding",
      run() {
        host.shell.setRoute?.("coding");
      },
    })
  );

  disposers.push(
    host.registerPaletteAction({
      id: "gui-coding.settings",
      label: "Coding: Open settings",
      category: "Coding",
      keywords: "coding settings manage",
      run() {
        host.shell.setRoute?.("settings");
      },
    })
  );

  disposers.push(
    host.registerShortcutHelp("Coding", "Enter", "Send prompt on Start screen"),
    host.registerShortcutHelp("Coding", "Escape", "Close open dialog, menu, or picker")
  );

  return () => {
    for (const d of disposers) d();
  };
});
