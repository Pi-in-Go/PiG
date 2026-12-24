// Reactive UI state for the DSH web look-alike skin (`@pig-roam/skin-dsh`).

export type MainPanelId = "conversation" | "plugins";
export type ConversationViewTab = "chat" | "trajectory";
export type RightTabKind = "files" | "preview" | "changes" | "terminal" | "guide";
export type SettingsSectionId = "general" | "models" | "plugins";
export type BusyEnterMode = "queue" | "steer";
export type WorkDetailsMode = "detailed" | "compact";
export type AppearanceMode = "light" | "dark" | "system";
export type CollapseTimingMode = "on-completion" | "manual";

export interface RightTab {
  id: string;
  kind: RightTabKind;
  title: string;
  filePath?: string;
}
export interface PendingAttachment {
  id: string;
  name: string;
  path?: string;
  mime: string;
  size: number;
  status: "uploading" | "ready" | "error";
  progress: number;
  error?: string;
}

export interface ContextSnippet {
  path: string;
  startLine?: number;
  endLine?: number;
  text: string;
}

export interface PendingQuote {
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


export interface DshUIState {
  // Shell layout geometry
  sidebarWidth: number;
  sidebarCollapsed: boolean;
  sidebarDrawerOpen: boolean;
  rightbarOpen: boolean;
  rightbarWidthPct: number;
  rightbarFullscreen: boolean;

  // Navigation
  activeMainPanel: MainPanelId;
  activeViewTab: ConversationViewTab;
  sessionPanelOpen: boolean;
  forceBlankHero: boolean;

  // Sidebar workspace & sessions
  searchOpen: boolean;
  searchQuery: string;
  collapsedWorkspaces: Record<string, boolean>;
  pinnedSessions: Record<string, boolean>;
  archivedSessions: Record<string, boolean>;
  sessionTitleOverrides: Record<string, string>;
  footerMoreOpen: boolean;

  // Composer & conversation controls
  drafts: Record<string, string>;
  composerShellMode: boolean;
  promptHistory: string[];
  historyIndex: number;
  busyEnterMode: BusyEnterMode;
  triggerMode: null | "/" | "@";
  expandedTurns: Record<string, boolean>;
  expandedTools: Record<string, boolean>;
  codeWrapByBlock: Record<string, boolean>;
  pendingAttachments: PendingAttachment[];
  contextSnippets: ContextSnippet[];
  pendingQuote: PendingQuote | null;
  projects: ProjectEntry[];
  worktrees: WorktreeEntry[];
  workspacePickerOpen: boolean;
  gitCommitMessage: string;
  connectProviderKey: string;
  connectApiKey: string;

  // Trajectory view
  trajectorySearch: string;
  trajectoryShowTurns: boolean;
  trajectoryShowCalls: boolean;
  trajectoryShowSubcalls: boolean;
  trajectoryTimelineMode: "sequence" | "duration" | "actual";
  trajectoryExpandedRows: Record<string, boolean>;
  rightTabs: RightTab[];
  activeRightTabId: string;
  terminalSupported: boolean;
  // Overlays & settings (every field here drives real skin behavior)
  settingsOpen: boolean;
  settingsSection: SettingsSectionId;
  shortcutsOpen: boolean;
  developerTools: boolean;
  appearanceMode: AppearanceMode;
  contentFontSize: number;
  workDetails: WorkDetailsMode;
  collapseTiming: CollapseTimingMode;
  toastMessage: string | null;
}

type Listener = (s: DshUIState) => void;

const STORAGE_KEY = "pig-roam.skin.dsh.v2";

function loadPersisted(): Partial<DshUIState> {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return {};
    return JSON.parse(raw);
  } catch {
    return {};
  }
}

export class DshStore {
  private state: DshUIState;
  private listeners = new Set<Listener>();
  private toastTimer: number | null = null;

  constructor() {
    const saved = loadPersisted();
    this.state = {
      sidebarWidth: typeof saved.sidebarWidth === "number" ? saved.sidebarWidth : 280,
      sidebarCollapsed: Boolean(saved.sidebarCollapsed),
      sidebarDrawerOpen: false,
      rightbarOpen: false,
      rightbarWidthPct: typeof saved.rightbarWidthPct === "number" ? saved.rightbarWidthPct : 45,
      rightbarFullscreen: false,

      activeMainPanel: "conversation",
      activeViewTab: "chat",
      sessionPanelOpen: true,
      forceBlankHero: false,

      searchOpen: false,
      searchQuery: "",
      collapsedWorkspaces: {},
      pinnedSessions: saved.pinnedSessions ?? {},
      archivedSessions: saved.archivedSessions ?? {},
      sessionTitleOverrides: saved.sessionTitleOverrides ?? {},
      footerMoreOpen: false,

      drafts: {},
      composerShellMode: false,
      promptHistory: [],
      historyIndex: -1,
      busyEnterMode: (saved.busyEnterMode as BusyEnterMode) ?? "queue",
      triggerMode: null,
      expandedTurns: {},
      expandedTools: {},
      codeWrapByBlock: {},
      pendingAttachments: [],
      contextSnippets: [],
      pendingQuote: null,
      projects: [],
      worktrees: [],
      workspacePickerOpen: false,
      gitCommitMessage: "",
      connectProviderKey: "OPENAI_API_KEY",
      connectApiKey: "",

      trajectorySearch: "",
      trajectoryShowTurns: true,
      trajectoryShowCalls: true,
      trajectoryShowSubcalls: true,
      trajectoryTimelineMode: "sequence",
      trajectoryExpandedRows: {},

      rightTabs: [{ id: "tab-files", kind: "files", title: "Files" }],
      activeRightTabId: "tab-files",
      terminalSupported: false,
      settingsOpen: false,
      settingsSection: "general",
      shortcutsOpen: false,
      developerTools: saved.developerTools !== undefined ? Boolean(saved.developerTools) : true,
      appearanceMode: (saved.appearanceMode as AppearanceMode) ?? "system",
      contentFontSize: typeof saved.contentFontSize === "number" ? saved.contentFontSize : 14,
      workDetails: (saved.workDetails as WorkDetailsMode) ?? "detailed",
      collapseTiming: (saved.collapseTiming as CollapseTimingMode) ?? "on-completion",
      toastMessage: null,
    };
  }

  get(): DshUIState {
    return this.state;
  }

  set(patch: Partial<DshUIState> | ((prev: DshUIState) => Partial<DshUIState>)): void {
    const nextPatch = typeof patch === "function" ? patch(this.state) : patch;
    this.state = { ...this.state, ...nextPatch };
    this.persist();
    for (const fn of this.listeners) fn(this.state);
  }

  subscribe(fn: Listener): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  showToast(message: string): void {
    if (this.toastTimer !== null) {
      window.clearTimeout(this.toastTimer);
    }
    this.set({ toastMessage: message });
    this.toastTimer = window.setTimeout(() => {
      this.toastTimer = null;
      this.set({ toastMessage: null });
    }, 2600);
  }

  openRightTab(kind: RightTabKind, title: string, filePath?: string): void {
    if (kind !== "terminal") {
      const existing = this.state.rightTabs.find(
        (t) => t.kind === kind && (filePath ? t.filePath === filePath : true)
      );
      if (existing) {
        this.set({ rightbarOpen: true, activeRightTabId: existing.id });
        return;
      }
    }
    const id = `tab-${kind}-${Date.now().toString(36)}`;
    this.set({
      rightbarOpen: true,
      rightTabs: [...this.state.rightTabs, { id, kind, title, filePath }],
      activeRightTabId: id,
    });
  }

  closeRightTab(id: string): void {
    const remaining = this.state.rightTabs.filter((t) => t.id !== id);
    if (remaining.length === 0) {
      this.set({ rightTabs: [{ id: "tab-guide", kind: "guide", title: "New Tab" }], activeRightTabId: "tab-guide", rightbarOpen: false });
      return;
    }
    const nextActive = this.state.activeRightTabId === id ? remaining[remaining.length - 1].id : this.state.activeRightTabId;
    this.set({ rightTabs: remaining, activeRightTabId: nextActive });
  }

  private persist(): void {
    try {
      const subset = {
        sidebarWidth: this.state.sidebarWidth,
        sidebarCollapsed: this.state.sidebarCollapsed,
        rightbarWidthPct: this.state.rightbarWidthPct,
        developerTools: this.state.developerTools,
        appearanceMode: this.state.appearanceMode,
        contentFontSize: this.state.contentFontSize,
        busyEnterMode: this.state.busyEnterMode,
        workDetails: this.state.workDetails,
        collapseTiming: this.state.collapseTiming,
        pinnedSessions: this.state.pinnedSessions,
        archivedSessions: this.state.archivedSessions,
        sessionTitleOverrides: this.state.sessionTitleOverrides,
      };
      localStorage.setItem(STORAGE_KEY, JSON.stringify(subset));
    } catch {
      // ignore storage quota errors
    }
  }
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
