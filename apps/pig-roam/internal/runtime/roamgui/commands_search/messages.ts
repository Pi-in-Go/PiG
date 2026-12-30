// PiG Roam-branded UI copy for @pig-roam/gui-commands-search.

const LIST_FORMAT = new Intl.ListFormat("en", { type: "conjunction" });

export const messages = {
  hubTitle: "Search & Commands",
  tabPalette: "Command Menu",
  tabKeys: "Shortcuts",
  tabSearch: "Search",

  paletteTitle: "Command Menu",
  palettePlaceholder: "Type a command or session name…",
  paletteEmpty: "No matching commands or sessions.",
  paletteGroupCommands: "Commands",
  paletteGroupSessions: "Recent Sessions",
  paletteOpenOverlay: "Open Overlay (Mod+K)",
  paletteClose: "Close",
  paletteRunHint: "Use Up/Down to navigate, Enter to run, Escape to close.",
  paletteActionFailed: (label: string, reason: string) => `“${label}” did not run: ${reason}`,

  keysTitle: "Keyboard Shortcuts",
  keysFilterPlaceholder: "Filter shortcuts by action or key…",
  keysSave: "Save",
  keysSaving: "Saving…",
  keysSaved: "Shortcuts saved.",
  keysResetAll: "Reset all",
  keysResetOne: "Reset",
  keysRebind: "Rebind",
  keysRecording: "Press keys… (Esc cancels)",
  keysCancel: "Cancel",
  keysSourceDefault: "Default",
  keysSourceCustom: "Custom",
  keysConflictLabel: (others: readonly string[] | string) =>
    `Also on: ${Array.isArray(others) ? LIST_FORMAT.format(others) : others}`,
  keysConflictBanner: (count: number) =>
    count === 1
      ? "1 shortcut conflict detected. Rebind or reset to avoid ambiguous triggers."
      : `${count} shortcut conflicts detected. Rebind or reset to avoid ambiguous triggers.`,
  keysEmpty: "No matching shortcuts.",
  keysInvalidCombo: "Use a modifier (Mod/Ctrl/Alt/Shift) with a key, or a function key (F1–F12).",
  keysConfigHint: "Saved in this browser for your PiG Roam workspace.",
  keysDeniedBanner: "Shortcuts are locked because authorization was refused.",

  searchTitle: "Workspace & Session Search",
  searchPlaceholder: "Search files and sessions…",
  searchScopeAll: "All",
  searchScopeFiles: "Files",
  searchScopeSessions: "Sessions",
  searchIdle: "Enter a query to search workspace files and PiG Roam sessions.",
  searchLoading: "Searching…",
  searchEmpty: "No matching files or sessions.",
  searchFilesHeading: (count: number) => (count === 1 ? "Files (1)" : `Files (${count})`),
  searchSessionsHeading: (count: number) => (count === 1 ? "Sessions (1)" : `Sessions (${count})`),
  searchRetry: "Retry",
  searchOpenSession: "Open",
  searchOpenFile: "Inspect",
  searchDeniedBanner: "Search results were cleared because authorization was refused.",
  searchTooLong: (max: number) => `Enter up to ${max} characters.`,
} as const;
