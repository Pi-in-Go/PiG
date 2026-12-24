// Client-side UI state for the OpenCode look-alike skin (`@pig-roam/skin-opencode`).

export type TabLayout = "horizontal" | "vertical" | "inbox";
export type ActiveView = "home" | "draft" | "session" | "settings";
export type SettingsTab =
  | "general"
  | "appearance"
  | "shortcuts"
  | "providers"
  | "models"
  | "extensions"
  | "projects"
  | "workspaces"
  | "about";

export interface AttachmentItem {
  id: string;
  name: string;
  path: string;
  mime: string;
  size: number;
}

export interface UploadProgressItem {
  id: string;
  name: string;
  pct: number;
  status: "uploading" | "done" | "error";
  error?: string;
}

export interface ContextSnippetItem {
  id: string;
  path: string;
  startLine?: number;
  endLine?: number;
  text: string;
}

export interface ComposerQuoteItem {
  messageId?: string;
  text: string;
}

export interface ProjectEntry {
  path: string;
  name: string;
  lastUsed?: string;
}

export interface WorktreeEntry {
  path: string;
  head?: string;
  branch?: string;
  bare?: boolean;
}

export interface ToastItem {
  id: string;
  title: string;
  detail?: string;
  tone: "info" | "success" | "warning" | "danger";
}

export interface OpenTab {
  id: string;
  kind: "session" | "draft";
  title: string;
  sessionId?: string;
  project?: string;
  pinned?: boolean;
  unread?: boolean;
}

export interface OpenCodeUIState {
  tabLayout: TabLayout;
  sidebarOpen: boolean;
  sidebarWidth: number;
  sidebarPeek: boolean;
  view: ActiveView;
  settingsTab: SettingsTab;
  settingsSearch: string;
  paletteOpen: boolean;
  paletteQuery: string;
  mobileDrawerOpen: boolean;
  selectedProject: string; // "all" or project name
  homeSearch: string;
  homeViewMode: "populated" | "empty"; // auto-derived from sessions unless forced empty
  tabs: OpenTab[];
  activeTabId: string | null;
  closedTabs: OpenTab[];
  modelDialogOpen: boolean;
  modelDialogQuery: string;
  projectPickerOpen: boolean;
  projectPickerQuery: string;
  connectDialogOpen: boolean;
  connectProviderKey: string;
  connectApiKey: string;
  projectsList: ProjectEntry[];
  worktreesList: WorktreeEntry[];
  sidePanelOpen: boolean;
  sidePanelTab: "review" | "files" | "context" | "details";
  mobileSessionTab: "session" | "changes" | "more";
  bottomPanelOpen: boolean;
  terminalSupported: boolean;
  timelineSearchOpen: boolean;
  timelineSearchQuery: string;
  composerMode: "normal" | "shell";
  composerText: string;
  composerAttachments: AttachmentItem[];
  composerContextSnippets: ContextSnippetItem[];
  composerQuote: ComposerQuoteItem | null;
  composerDragActive: boolean;
  uploads: UploadProgressItem[];
  pendingChord: string | null;
  navHistory: Array<{ view: ActiveView; tabId: string | null }>;
  navIndex: number;
  composerPopover: null | { kind: "mention" | "slash"; query: string };
  // Preferences (persisted locally — only ones that actually take effect)
  followUpBehavior: "steer" | "queue";
  wrapLines: boolean;
  // Toasts
  toasts: ToastItem[];
  // Mod-key held for 1-9 tab hints
  modHeld: boolean;
}

const STORAGE_KEY = "pig-roam:skin:opencode:v1";

function loadPersisted(): Partial<OpenCodeUIState> {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw);
    return parsed && typeof parsed === "object" ? parsed : {};
  } catch {
    return {};
  }
}

function savePersisted(s: OpenCodeUIState): void {
  try {
    localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({
        tabLayout: s.tabLayout,
        sidebarOpen: s.sidebarOpen,
        sidebarWidth: s.sidebarWidth,
        followUpBehavior: s.followUpBehavior,
        wrapLines: s.wrapLines,
      })
    );
  } catch {
    // ignore storage errors
  }
}

export interface OpenCodeStore {
  get(): OpenCodeUIState;
  set(patch: Partial<OpenCodeUIState> | ((prev: OpenCodeUIState) => Partial<OpenCodeUIState>)): void;
  subscribe(fn: (s: OpenCodeUIState) => void): () => void;
  toast(title: string, tone?: ToastItem["tone"], detail?: string): void;
  dismissToast(id: string): void;
}

export function createOpenCodeStore(): OpenCodeStore {
  const saved = loadPersisted();
  let state: OpenCodeUIState = {
    tabLayout: saved.tabLayout || "horizontal", // Upstream default (packages/app/src/settings/model.tsx:327)
    sidebarOpen: saved.sidebarOpen ?? true,
    sidebarWidth: typeof saved.sidebarWidth === "number" ? saved.sidebarWidth : 240,
    sidebarPeek: false,
    view: "home",
    settingsTab: "general",
    settingsSearch: "",
    homeViewMode: "populated",
    tabs: [],
    activeTabId: null,
    closedTabs: [],
    mobileDrawerOpen: false,
    selectedProject: "all",
    homeSearch: "",
    paletteOpen: false,
    paletteQuery: "",
    modelDialogOpen: false,
    modelDialogQuery: "",
    projectPickerOpen: false,
    projectPickerQuery: "",
    connectDialogOpen: false,
    connectProviderKey: "OPENAI_API_KEY",
    connectApiKey: "",
    projectsList: [],
    worktreesList: [],
    sidePanelOpen: false,
    sidePanelTab: "review",
    mobileSessionTab: "session",
    bottomPanelOpen: false,
    terminalSupported: false,
    timelineSearchOpen: false,
    timelineSearchQuery: "",
    composerMode: "normal",
    composerPopover: null,
    composerText: "",
    composerAttachments: [],
    composerContextSnippets: [],
    composerQuote: null,
    composerDragActive: false,
    uploads: [],
    followUpBehavior: saved.followUpBehavior || "steer",
    wrapLines: saved.wrapLines ?? true,
    pendingChord: null,
    navHistory: [{ view: "home", tabId: null }],
    navIndex: 0,
    toasts: [],
    modHeld: false,
  };

  const listeners = new Set<(s: OpenCodeUIState) => void>();

  const emit = () => {
    for (const fn of listeners) {
      try {
        fn(state);
      } catch {
        // isolate subscriber errors
      }
    }
  };

  const set: OpenCodeStore["set"] = (patch) => {
    const delta = typeof patch === "function" ? patch(state) : patch;
    state = { ...state, ...delta };
    savePersisted(state);
    emit();
  };

  const toast: OpenCodeStore["toast"] = (title, tone = "info", detail) => {
    const id = `t_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`;
    state = { ...state, toasts: [...state.toasts.slice(-3), { id, title, detail, tone }] };
    emit();
    setTimeout(() => {
      state = { ...state, toasts: state.toasts.filter((t) => t.id !== id) };
      emit();
    }, 3600);
  };

  const dismissToast: OpenCodeStore["dismissToast"] = (id) => {
    state = { ...state, toasts: state.toasts.filter((t) => t.id !== id) };
    emit();
  };

  return {
    get: () => state,
    set,
    subscribe: (fn) => {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
    toast,
    dismissToast,
  };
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
