// Web facet entrypoint for @pig-roam/gui-sessions-notes-tools.
// Ports:
//   - apps/p4/plugins/sessions/{first-login,location-picker,location-sheet,location-words,session-location}.tsx & web.tsx
//   - apps/p4/plugins/notes/{notes-view}.tsx & web.tsx
//   - apps/p4/plugins/tools/{switches}.tsx & web.tsx
// Strictly CSP-safe pure DOM views mounted in slot: "inspector" (orders 58-62) and inspector tab "gui-sessions-notes".

import { defineFacet, type FacetHost } from "@pig-roam/app/v1/web";
import { ensureStylesheet, MSG } from "./types.ts";
import {
  mountNotesSection,
  mountSessionsNotesToolsPanel,
  mountSessionsSection,
  mountToolsSection,
} from "./panel.ts";

export * from "./types.ts";
export * from "./location-words.ts";
export * from "./location-sheet.ts";
export * from "./location-picker.ts";
export * from "./session-location.ts";
export * from "./first-login.ts";
export * from "./notes-view.ts";
export * from "./tools-switches.ts";
export * from "./panel.ts";

export default defineFacet((host: FacetHost) => {
  ensureStylesheet(host.shell);
  const disposers: Array<() => void> = [
    host.registerView({
      id: "p4-gui-sessions-notes-tools",
      slot: "inspector",
      title: "Sessions, Notes & Tools",
      order: 58,
      render(container, ctx) {
        return mountSessionsNotesToolsPanel(container, ctx.shell, "all");
      },
    }),
    host.registerView({
      id: "p4-gui-sessions-location",
      slot: "inspector",
      title: MSG.whereItRuns,
      order: 59,
      render(container, ctx) {
        return mountSessionsSection(container, ctx.shell);
      },
    }),
    host.registerView({
      id: "p4-gui-notes-view",
      slot: "inspector",
      title: MSG.notesKindTitle,
      order: 60,
      render(container, ctx) {
        return mountNotesSection(container, ctx.shell);
      },
    }),
    host.registerView({
      id: "p4-gui-tools-switches",
      slot: "inspector",
      title: MSG.toolsKindTitle,
      order: 61,
      render(container, ctx) {
        return mountToolsSection(container, ctx.shell);
      },
    }),
    host.registerCodingInspectorTab({
      id: "gui-sessions-notes",
      label: "Sessions & Notes",
      order: 62,
      render(container, ctx) {
        return mountSessionsNotesToolsPanel(container, ctx.shell, "all");
      },
    }),
    host.registerPaletteAction({
      id: "gui-snt.open-location",
      label: "Sessions: Open location picker",
      category: "Sessions",
      keywords: "session folder location machine workspace",
      run() {
        host.shell.setState?.({ activeInspectorTab: "gui-sessions-notes", sntTab: "sessions" });
      },
    }),
    host.registerPaletteAction({
      id: "gui-snt.open-notes",
      label: "Notes: Open notebook",
      category: "Notes",
      keywords: "notes notebook add edit",
      run() {
        host.shell.setState?.({ activeInspectorTab: "gui-sessions-notes", sntTab: "notes" });
      },
    }),
    host.registerPaletteAction({
      id: "gui-snt.open-tools",
      label: "Tools: Configure coding tool switches",
      category: "Tools",
      keywords: "tools read write edit bash switch",
      run() {
        host.shell.setState?.({ activeInspectorTab: "gui-sessions-notes", sntTab: "tools" });
      },
    }),
    host.registerShortcutHelp("Sessions & Notes", "Escape", "Close location picker or sheet"),
    host.registerShortcutHelp("Notes", "Enter", "Submit new note or folder path"),
  ];

  host.onDispose(() => {
    for (const d of disposers) d();
  });
});
