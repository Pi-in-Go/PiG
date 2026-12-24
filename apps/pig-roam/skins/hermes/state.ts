// Persistent skin UI state (layout, sidebar, composer draft/history, overlays).
// Rule: no invented metrics, no inert local-only harness controls.

export type LayoutPreset = "default" | "focus" | "code" | "terminal" | "full" | "quad" | "basic";
export type RightPaneTab = "files" | "review" | "preview";
export type SettingsTab =
  | "model"
  | "chat"
  | "appearance"
  | "workspace"
  | "providers"
  | "gateways"
  | "keys"
  | "sessions"
  | "backup"
  | "keybinds"
  | "plugins"
  | "about";
export type OverlayKind =
  | null
  | "settings"
  | "command-center"
  | "palette"
  | "switcher"
  | "session-picker"
  | "model-picker";
export interface ComposerAttachment {
  id: string;
  kind: "file" | "url" | "text" | "uploaded";
  label: string;
  value: string;
  path?: string;
  mime?: string;
  size?: number;
}

export interface ComposerContextSnippet {
  id: string;
  path: string;
  startLine?: number;
  endLine?: number;
  text: string;
}

export interface ComposerQuote {
  messageId?: string;
  text: string;
}
export interface ContextMenuItem {
  id: string;
  label: string;
  shortcut?: string;
  danger?: boolean;
  checked?: boolean;
  separator?: boolean;
  onSelect?: () => void;
}

export interface HermesSkinState {
  // Layout & shell chrome
  leftOpen: boolean;
  rightOpen: boolean;
  rightTab: RightPaneTab;
  terminalOpen: boolean;
  terminalHeight: number;
  terminalSupported: boolean;
  statusbarVisible: boolean;
  panesFlipped: boolean;
  layoutPreset: LayoutPreset;
  simpleMode: boolean;
  leftWidth: number;
  rightWidth: number;
  hiddenStatusbarIds: string[];
  // Sidebar state
  sidebarSearch: string;
  sidebarGrouping: "flat" | "project";
  sidebarSort: "recent" | "title";
  pinnedIds: string[];
  collapsedSections: Record<string, boolean>;
  activeProjectFilter: string | null;
  sidebarVisibleLimit: number;

  // Theme & display preferences (UI-only display toggles)
  presetId: string;
  showReasoning: boolean;
  showToolActivity: boolean;
  hideCodeDiffs: boolean;

  // Chat & composer state
  draft: string;
  composerShellMode: boolean;
  connectProviderKey: string;
  connectApiKey: string;
  draftUndoStack: string[];
  draftRedoStack: string[];
  transcriptRenderLimit: number;
  attachments: ComposerAttachment[];
  contextSnippets: ComposerContextSnippet[];
  quote: ComposerQuote | null;
  promptHistory: string[];
  historyIndex: number;
  statusStackExpanded: boolean;
  findBarOpen: boolean;
  findQuery: string;
  expandedTools: Record<string, boolean>;
  expandedGroups: Record<string, boolean>;
  expandedThinking: Record<string, boolean>;
  previewUrl: string;
  // Overlays & menus
  overlay: OverlayKind;
  settingsTab: SettingsTab;
  settingsSearch: string;
  paletteQuery: string;
  palettePage: "root" | "theme" | "mode";
  paletteIndex: number;
  switcherIndex: number;
  contextMenu: { x: number; y: number; items: ContextMenuItem[] } | null;
  toast: { id: number; message: string; tone: "info" | "warn" | "error" } | null;
}

export interface HermesStore {
  get(): HermesSkinState;
  set(patch: Partial<HermesSkinState> | ((prev: HermesSkinState) => Partial<HermesSkinState>)): void;
  subscribe(fn: () => void): () => void;
  notify(message: string, tone?: "info" | "warn" | "error"): void;
  applyPreset(preset: LayoutPreset): void;
}

const STORAGE_KEY = "pig-roam.skin.hermes.v2";

function loadPersisted(): Partial<HermesSkinState> {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return {};
    return JSON.parse(raw);
  } catch {
    return {};
  }
}

export function createHermesStore(): HermesStore {
  const saved = loadPersisted();
  const defaultLeftOpen = typeof window !== "undefined" ? window.innerWidth > 640 : true;
  let state: HermesSkinState = {
    leftOpen: saved.leftOpen ?? defaultLeftOpen,
    rightOpen: saved.rightOpen ?? false,
    rightTab: saved.rightTab ?? "files",
    terminalOpen: saved.terminalOpen ?? false,
    terminalHeight: saved.terminalHeight ?? 200,
    terminalSupported: false,
    statusbarVisible: saved.statusbarVisible ?? true,
    panesFlipped: saved.panesFlipped ?? false,
    layoutPreset: saved.layoutPreset ?? "default",
    simpleMode: saved.simpleMode ?? false,
    leftWidth: saved.leftWidth ?? 260,
    rightWidth: saved.rightWidth ?? 237,
    hiddenStatusbarIds: saved.hiddenStatusbarIds ?? [],
    sidebarSearch: "",
    sidebarGrouping: saved.sidebarGrouping ?? "flat",
    sidebarSort: saved.sidebarSort ?? "recent",
    pinnedIds: saved.pinnedIds ?? [],
    collapsedSections: saved.collapsedSections ?? {},
    sidebarVisibleLimit: 30,
    activeProjectFilter: null,

    presetId: saved.presetId ?? "nous",
    showReasoning: saved.showReasoning ?? true,
    showToolActivity: saved.showToolActivity ?? true,
    hideCodeDiffs: saved.hideCodeDiffs ?? false,
    draft: typeof saved.draft === "string" ? saved.draft : "",
    composerShellMode: false,
    connectProviderKey: "OPENAI_API_KEY",
    connectApiKey: "",
    draftUndoStack: [],
    draftRedoStack: [],
    transcriptRenderLimit: 60,
    attachments: [],
    contextSnippets: [],
    quote: null,
    promptHistory: saved.promptHistory ?? [],
    historyIndex: -1,
    statusStackExpanded: false,
    findBarOpen: false,
    findQuery: "",
    expandedTools: {},
    expandedGroups: {},
    expandedThinking: {},
    previewUrl: "",

    overlay: null,
    settingsTab: "model",
    settingsSearch: "",
    paletteQuery: "",
    palettePage: "root",
    paletteIndex: 0,
    switcherIndex: 0,
    contextMenu: null,
    toast: null,
  };

  const listeners = new Set<() => void>();

  function persist() {
    try {
      const toSave = {
        leftOpen: state.leftOpen,
        rightOpen: state.rightOpen,
        rightTab: state.rightTab,
        terminalOpen: state.terminalOpen,
        terminalHeight: state.terminalHeight,
        statusbarVisible: state.statusbarVisible,
        panesFlipped: state.panesFlipped,
        layoutPreset: state.layoutPreset,
        simpleMode: state.simpleMode,
        leftWidth: state.leftWidth,
        rightWidth: state.rightWidth,
        hiddenStatusbarIds: state.hiddenStatusbarIds,
        sidebarGrouping: state.sidebarGrouping,
        sidebarSort: state.sidebarSort,
        pinnedIds: state.pinnedIds,
        collapsedSections: state.collapsedSections,
        presetId: state.presetId,
        showReasoning: state.showReasoning,
        draft: state.draft.slice(0, 4000),
        showToolActivity: state.showToolActivity,
        hideCodeDiffs: state.hideCodeDiffs,
        promptHistory: state.promptHistory.slice(-40),
      };
      localStorage.setItem(STORAGE_KEY, JSON.stringify(toSave));
    } catch {
      // ignore storage quota errors
    }
  }

  function get(): HermesSkinState {
    return state;
  }

  function set(patch: Partial<HermesSkinState> | ((prev: HermesSkinState) => Partial<HermesSkinState>)) {
    const next = typeof patch === "function" ? patch(state) : patch;
    state = { ...state, ...next };
    persist();
    for (const fn of listeners) fn();
  }

  function subscribe(fn: () => void): () => void {
    listeners.add(fn);
    return () => listeners.delete(fn);
  }

  function notify(message: string, tone: "info" | "warn" | "error" = "info") {
    const id = Date.now();
    set({ toast: { id, message, tone } });
    setTimeout(() => {
      if (state.toast?.id === id) {
        set({ toast: null });
      }
    }, 3600);
  }

  function applyPreset(preset: LayoutPreset) {
    if (preset === "default") {
      set({
        layoutPreset: "default",
        leftOpen: true,
        rightOpen: false,
        terminalOpen: false,
        simpleMode: false,
        leftWidth: 260,
        rightWidth: 237,
      });
    } else if (preset === "focus") {
      set({
        layoutPreset: "focus",
        leftOpen: true,
        rightOpen: false,
        terminalOpen: false,
      });
    } else if (preset === "code") {
      set({
        layoutPreset: "code",
        leftOpen: true,
        rightOpen: true,
        rightTab: "files",
        terminalOpen: state.terminalSupported,
        simpleMode: false,
      });
    } else if (preset === "terminal") {
      set({
        layoutPreset: "terminal",
        leftOpen: true,
        rightOpen: false,
        terminalOpen: state.terminalSupported,
        simpleMode: false,
      });
    } else if (preset === "full" || preset === "quad") {
      set({
        layoutPreset: preset,
        leftOpen: true,
        rightOpen: true,
        rightTab: preset === "quad" ? "review" : state.rightTab,
        terminalOpen: state.terminalSupported,
        simpleMode: false,
      });
    } else if (preset === "basic") {
      set({
        layoutPreset: "basic",
        leftOpen: true,
        rightOpen: false,
        terminalOpen: false,
        simpleMode: true,
      });
    }
  }

  return { get, set, subscribe, notify, applyPreset };
}

/** Runs paint at most once per frame, however often the shell's state changes while an answer streams. */
export function eachFrame(paint: () => void): { request(): void; cancel(): void } {
  let frame = 0;
  return {
    request() {
      if (frame) return;
      frame = requestAnimationFrame(() => {
        frame = 0;
        paint();
      });
    },
    cancel() {
      cancelAnimationFrame(frame);
      frame = 0;
    },
  };
}
