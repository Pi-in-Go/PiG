// Shared types and English UI messages for the @pig-roam/gui-coding web plugin.
// Pure TypeScript, zero framework dependencies, strict CSP compliant.

export type WorkspaceId = string;
export type ThingId = string;
export type SessionId = string;

export type RailThings = "none" | "content" | "all";

export interface RailSwitches {
  readonly things: RailThings;
}

export type CodingRoute =
  | { readonly kind: "main" }
  | { readonly kind: "settings" }
  | { readonly kind: "inbox"; readonly conversationId?: string }
  | { readonly kind: "start"; readonly place: WorkspaceId }
  | { readonly kind: "plugins" }
  | { readonly kind: "side"; readonly part: string }
  | { readonly kind: "thing"; readonly thing: ThingId };

export type SessionMarkKind = "idle" | "working" | "unread" | "failed";

export interface WorkspacePresence {
  readonly kind: "present" | "inert";
  readonly touchedAt?: string;
  readonly mark?: SessionMarkKind;
  readonly unread?: boolean;
  readonly working?: boolean;
  readonly failed?: boolean;
}

export interface WorkspaceRailRow {
  readonly kind: "workspace";
  readonly workspace: WorkspaceId;
  readonly parent: WorkspaceId | null;
  readonly workspaceKind: "pi" | "project" | "session" | "workspace" | string;
  readonly name: string;
  readonly cwd?: string;
  readonly archived?: boolean;
  readonly pinned?: boolean;
  readonly durableId?: string;
  readonly sessionPath?: string;
  readonly harness?: string;
  readonly presence: WorkspacePresence;
  readonly opensIn?: { readonly id: string; readonly title: string };
}

export interface ThingRailRow {
  readonly kind: "thing";
  readonly thing: ThingId;
  readonly workspace: WorkspaceId;
  readonly thingKind: string;
  readonly name: string;
  readonly from: WorkspaceId | null;
  readonly hidden?: boolean;
  readonly fixed?: boolean;
  readonly description?: string;
  /** The view that holds a settings thing of Global; its row opens it, and shows only with all things. */
  readonly view?: string;
}

export type RailRow = WorkspaceRailRow | ThingRailRow;

export interface ThingGroup {
  readonly key: string;
  readonly title: string;
  readonly icon: IconName;
  readonly rows: readonly ThingRailRow[];
}

export type LevelThings =
  | { readonly kind: "loading" }
  | { readonly kind: "failed"; readonly error: string }
  | {
      readonly kind: "ready";
      readonly here: readonly ThingGroup[];
      readonly above: readonly ThingGroup[];
      readonly aboveCount: number;
      readonly hidden: readonly ThingRailRow[];
    };

export interface RailLevel {
  readonly workspace: WorkspaceId;
  readonly kind: string;
  readonly name: string;
  readonly present: boolean;
  readonly sessions: readonly WorkspaceRailRow[];
  readonly older: readonly WorkspaceRailRow[];
  readonly places: readonly WorkspaceRailRow[];
  readonly things?: LevelThings;
}

export interface ArchivedItemRow {
  readonly workspace: WorkspaceId;
  readonly parent: WorkspaceId;
  readonly parentName: string;
  readonly name: string;
  readonly workspaceKind: string;
  readonly archivedAt?: string;
}

export type MenuIconName =
  | "new"
  | "settings"
  | "rename"
  | "link"
  | "share"
  | "move"
  | "archive"
  | "remove"
  | "hide"
  | "show"
  | "open";

export type RailDialog =
  | { readonly kind: "new"; readonly workspace: WorkspaceId; readonly name: string; readonly make?: "session" | "project" }
  | {
      readonly kind: "rename";
      readonly row: RailRow;
      readonly name: string;
      readonly rename: (nextName: string) => Promise<void>;
    }
  | {
      readonly kind: "archive";
      readonly row: WorkspaceRailRow;
      readonly archive: () => Promise<void>;
    }
  | {
      readonly kind: "remove";
      readonly row: RailRow;
      readonly remove: () => Promise<void>;
    }
  | {
      readonly kind: "share";
      readonly workspace: WorkspaceId;
      readonly thing?: ThingId;
      readonly name: string;
    }
  | {
      readonly kind: "move-workspace";
      readonly workspace: WorkspaceId;
      readonly parent: WorkspaceId | null;
      readonly workspaceKind: string;
      readonly name: string;
    }
  | {
      readonly kind: "move-thing";
      readonly thing: ThingId;
      readonly from: WorkspaceId;
      readonly name: string;
    };

export type RailMenuItem =
  | {
      readonly id: string;
      readonly kind: "action";
      readonly title: string;
      readonly icon: MenuIconName;
      readonly danger?: boolean;
      readonly run: () => Promise<void>;
    }
  | {
      readonly id: string;
      readonly kind: "dialog";
      readonly title: string;
      readonly icon: MenuIconName;
      readonly danger?: boolean;
      readonly dialog: RailDialog;
    };

export interface RailSectionSpec {
  readonly id: string;
  readonly title?: string;
  readonly order: number;
}

export interface PlaceOption {
  readonly workspace: WorkspaceId;
  readonly kind: string;
  readonly name: string;
  readonly path: string;
  readonly text: string;
  /** The folder PiG Roam runs in: a session can work there, but nobody made it a project. */
  readonly unopened?: boolean;
}

export interface PresentPerson {
  readonly person: string;
  readonly name: string;
}

export interface SessionThingItem {
  readonly thing: ThingId;
  readonly workspace: WorkspaceId;
  readonly thingKind: string;
  readonly name: string;
  readonly description?: string;
  readonly fixed?: boolean;
  readonly hidden?: boolean;
}

export interface PaneNode {
  readonly kind: "leaf" | "split";
  readonly pane?: string;
  readonly dir?: "row" | "column";
  readonly children?: readonly PaneNode[];
}

export interface SessionPane {
  readonly pane: string;
  readonly title: string;
  readonly icon?: IconName;
  readonly closable: boolean;
  readonly unseen?: boolean;
  readonly render: () => HTMLElement;
}

export interface CodingFocusTarget {
  readonly kind: "workspace" | "thing" | "person" | "group";
  readonly id: string;
  readonly workspace?: WorkspaceId;
  readonly name: string;
  readonly targetKind?: string;
  readonly gear: "toggle" | "only" | "none";
}

export interface CodingLayoutPayload {
  readonly codingPlugin?: string;
  readonly layoutPlugin?: string;
  readonly codingApp?: string;
  readonly projectKind?: string;
  readonly mainRoute?: string;
  readonly panes?: readonly string[];
  readonly groupCount?: number;
  readonly minShare?: number;
  readonly thinkingLevel?: readonly string[];
}

export type IconName =
  | "add"
  | "more"
  | "expand"
  | "collapse"
  | "folder"
  | "chat"
  | "code"
  | "settings"
  | "archive"
  | "unarchive"
  | "delete"
  | "edit"
  | "link"
  | "share"
  | "move"
  | "hide"
  | "show"
  | "check"
  | "close"
  | "back"
  | "menu"
  | "people"
  | "person"
  | "search"
  | "send"
  | "thing"
  | "files"
  | "diff"
  | "terminal"
  | "mcp"
  | "skills"
  | "open"
  | "arrowDown"
  | "sidebar"
  | "inbox"
  | "layersNone"
  | "layersContent"
  | "layersAll"
  | "person"
  | "robot"
  | "document"
  | "cloud"
  | "braces"
  | "brain"
  | "globe"
  | "wrench"
  | "laptop"
  | "key"
  | "plugin"
  | "shield"
  | "chevron"
  | "fromAbove"
  | "home"
  | "history"
  | "folderOpen";

export interface CodingShellLike {
  getState(): any;
  setState?(patch: any): void;
  subscribe?(fn: (state: any) => void): () => void;
  apiFetch?<T = any>(path: string, opts?: RequestInit): Promise<T>;
  t?(key: string, ...args: any[]): string;
  pluginAssetUrl?(pluginName: string, assetPath: string): string;
  listProjects?(): Promise<Array<{ path: string; name: string; lastUsed?: string; unopened?: boolean }>>;
  selectProject?(path: string): Promise<string>;
  removeProject?(path: string): Promise<void>;
  selectSession?(session: any): Promise<void>;
  selectDurableConversation?(conv: any): Promise<void>;
  createDurableConversation?(opts?: { title?: string; model?: string; cwd?: string; scratch?: boolean; project?: string }): Promise<any>;
  uploadAttachment?(file: File): Promise<{ id: string; name: string; path: string; mime: string; size: number }>;
  renameSession?(id: string, title: string): Promise<any>;
  archiveSession?(id: string, archived?: boolean): Promise<any>;
  pinSession?(id: string, pinned?: boolean): Promise<any>;
  deleteSession?(id: string): Promise<void>;
  sendPrompt?(
    prompt: string,
    opts?: {
      harness?: string;
      cwd?: string;
      sessionPath?: string;
      model?: string;
      thinkingLevel?: string;
      durableConversationId?: string;
      attachments?: Array<{ id?: string; name?: string; path?: string; mime?: string }>;
    }
  ): Promise<void>;
  stopRun?(runId?: string): Promise<void>;
  selectFile?(relPath: string): Promise<void>;
  openTerminal?(opts?: { cwd?: string; cols?: number; rows?: number }): Promise<any>;
  closeTerminal?(id: string): Promise<void>;
  listTerminals?(): Promise<{ supported: boolean; reason?: string; terminals: Array<{ id: string; cwd: string }>; max: number }>;
  getViews?(slot?: string): Array<{ id: string; pluginName: string; slot?: string; render: (el: HTMLElement, ctx: any) => void | (() => void) }>;
  renderPluginViews?(container: HTMLElement, slot: string): () => void;
  setRoute?(route: string): void;
  setModel?(modelId: string): void;
  setThinkingLevel?(level: string): Promise<void>;
  listRemoteInvites?(workspace?: string): Promise<any[]>;
  /** A new invite's link as the page shows it, with what copies it. */
  inviteLink?(url: string): HTMLElement[];
  createRemoteInvite?(opts?: { workspace?: string; role?: "member" | "guest"; uses?: "one" | "several" }): Promise<any>;
  cancelRemoteInvite?(id: string): Promise<void>;
}

/** What a project is made with besides its name and folder. */
export interface ProjectChoices {
  readonly model?: string;
  readonly private?: boolean;
}

export interface RailModel {
  readonly root: WorkspaceId;
  readonly rootName: string;
  readonly selected: string | null;
  readonly showThings: boolean;
  readonly things: RailThings;
  readonly sections: readonly RailSectionSpec[];
  readonly archive: readonly ArchivedItemRow[];
  readonly archiveOpen: boolean;
  level(workspace: WorkspaceId): RailLevel | undefined;
  expanded(workspace: WorkspaceId): boolean;
  folds(row: RailRow): boolean;
  offersAny(workspace: WorkspaceId): boolean;
  newIn(row: WorkspaceRailRow): boolean;
  toggle(workspace: WorkspaceId, open: boolean): void;
  setShowThings(next: boolean): void;
  setThings(next: RailThings): void;
  setArchiveOpen(open: boolean): void;
  menu(row: RailRow): { readonly kind: "ready"; readonly items: readonly RailMenuItem[] } | { readonly kind: "loading" };
  openRow(row: RailRow): void;
  restoreArchived(item: ArchivedItemRow): Promise<void>;
  deleteArchived(item: ArchivedItemRow): Promise<void>;
  /** Answers the project made. */
  createIn(workspace: WorkspaceId, kind: "session" | "project", name: string, folder?: string, project?: ProjectChoices): Promise<WorkspaceId | undefined>;
  moveWorkspace(workspace: WorkspaceId, targetParent: WorkspaceId): Promise<void>;
  moveThing?(thing: ThingId, fromWorkspace: WorkspaceId, targetWorkspace: WorkspaceId): Promise<void>;
}

export const MSG = {
  plugin: "Coding",
  app: "Coding",
  project: "Project",
  whatToDo: "What do you want to do?",
  whereTitle: "Where the session is made",
  changeProject: "Change project",
  searchHere: "Search…",
  nothingFound: "Nothing found",
  newProjectHere: "New project…",
  restoreProject: "Restore project…",
  restoreProjectTitle: "Restore project",
  openSettings: "Open settings",
  changeLocation: "Change location",
  thisDevice: "This device",
  folderOnDevice: "Folder on This device",
  projectFolder: (name: string) => `${name}'s folder`,
  current: "Current",
  scratchFolder: "Scratch folder",
  aScratchFolder: "a scratch folder",
  scratchHint: "New per session",
  browse: "Browse…",
  openFolder: (folder: string) => `Folders in ${folder}`,
  usePath: (path: string) => `Use ${path}`,
  createPath: (path: string) => `Create ${path}`,
  newFolders: (count: number) => `${count} new folders`,
  model: "Model",
  chooseModel: "Choose a model",
  private: "Private",
  privateHint: "Only you and people you add see it.",
  chooseShort: "Choose",
  sessionName: "Session",
  cantStartHere: "A session can't be started here.",
  cantStartTitle: "You can't start a session here",
  cantStartWhy:
    "Your role here doesn't let you start sessions. Open what's shared with you from the sidebar, or ask someone with access here to give you a role.",
  chooseModelFirst: "Choose a model first.",
  notAvailable: "Not available",
  new: "New",
  rail: "Projects and sessions",
  openRail: "Projects and sessions",
  collapseRail: "Collapse sidebar",
  expandRail: "Expand sidebar",
  home: "Home",
  showThings: "Show things",
  showContent: "Show content",
  showAllThings: "Show all things",
  hideThings: "Hide things",
  search: "Search",
  newSession: "New session",
  newProject: "New project",
  newKind: (kindTitle: string) => `New ${kindTitle}`,
  newThing: "New thing…",
  newMore: "More creation options",
  withoutProject: "without a project",
  withoutProjectAt: (scratch: string, machine: string) => `${scratch} at ${machine}`,
  workOn: (place: string) => `Work on ${place}`,
  workOnIn: (place: string, location: string) => `Work on ${place} in ${location}`,
  changeFolder: "Change folder",
  elevatedHeading: "Elevated",
  elevatedAt: (place: string) => `Admin at ${place}`,
  elevatedOpen: "Active now",
  elevatedByOpen: (by: string) => `Given by ${by}`,
  elevatedUntil: (until: string) => `Until ${until}`,
  elevatedByUntil: (by: string, until: string) => `Given by ${by} until ${until}`,
  elevatedEnd: (place: string) => `End elevation at ${place}`,
  elevatedEndFailed: "Couldn't end elevation.",
  sessionSettingsThings: "Things",
  sessionSettingsDisabledHere: "Disabled here",
  sessionSettingsShare: "Share",
  sessionSettingsManage: "Manage",
  inbox: "Inbox",
  inboxSubtitle: "Active, unread, and recent sessions.",
  inboxWaiting: "Waiting",
  inboxAll: "All sessions",
  inboxEmpty: "Nothing waiting right now.",
  inboxAllEmpty: "No sessions yet.",
  inboxUnavailable: "Inbox is unavailable.",
  inboxLoadFailed: "Couldn't load inbox.",
  inboxRetry: "Retry",
  inboxCount: (count: string, singular: boolean) => (singular ? `Inbox, ${count} waiting` : `Inbox, ${count} waiting`),
  inboxBadgeOverflow: "99+",
  inboxMarkRead: "Mark read",
  inboxOpenSession: "Open session",
  inboxArchiveSession: "Archive",
  inboxRestoreSession: "Restore",
  inboxPinSession: "Pin",
  inboxUnpinSession: "Unpin",
  inboxDetailTitle: "Session details",
  inboxNoSelection: "Select a session to inspect details and quick actions.",
  inboxLoadMore: "Load more",
  inboxStatusWorking: "Working",
  inboxStatusUnread: "Unread",
  inboxStatusFailed: "Failed",
  inboxStatusIdle: "Idle",
  inboxStatusArchived: "Archived",
  addView: "Add view",
  addViewUnopened: "Add view (unopened items available)",
  addViewTitle: "Open a view",
  addViewNew: "New…",
  addViewNewPlaceholder: "View name",
  addViewOpenTab: "Open as tab",
  sessionSettings: "Session settings",
  sessionSettingsTitle: "Session settings",
  sessionDefaults: "Workspace defaults",
  sessionDefaultsScopeHere: "This workspace",
  sessionDefaultsScopeInherited: "Inherited",
  sessionDefaultsScopeFirst: "Built-in default",
  sessionDefaultsModel: "Model",
  sessionDefaultsProvider: "Provider",
  sessionDefaultsThinking: "Thinking level",
  sessionDefaultsLocation: "Location",
  sessionDefaultsMachine: "Machine",
  sessionDefaultsFolder: "Folder",
  sessionDefaultsShared: "Shared with collaborators",
  sessionDefaultsSave: "Save defaults",
  sessionDefaultsCreate: "Create defaults here",
  sessionDefaultsName: "Defaults name",
  sessionDefaultsSaved: "Defaults saved.",
  sessionDefaultsNoEdit: "Read-only defaults.",
  sessionDefaultsNone: "No workspace defaults configured.",
  sessionMCP: "MCP servers",
  sessionMCPNone: "No MCP servers configured.",
  sessionMCPEnabled: "Enabled",
  sessionMCPDisabled: "Disabled",
  /** By MCPServerInfo.status; what is not listed here is not known, or said by the switch. */
  sessionMCPStatus: { connected: "Connected", signIn: "Needs a sign-in", failed: "Can't connect", notLoaded: "Not loaded" } as Readonly<Record<string, string>>,
  archive: "Archive",
  nothingArchived: "Nothing archived.",
  moreArchived: "More",
  settings: "Settings",
  settingsOf: (name: string) => `Settings of ${name}`,
  older: (count: number) => `${count} older`,
  restore: (name: string) => `Restore ${name}`,
  archivedIn: (place: string) => `in ${place}`,
  deleteArchived: (name: string) => `Delete ${name}`,
  disabled: "Disabled",
  fromAbove: "Inherited",
  agentTools: "Agent tools",
  kinds: { skill: "Skills", mcp: "MCP server", diff: "Changes" } as Readonly<Record<string, string>>,
  loadingThings: "Loading…",
  thingsFailed: "The things here couldn't be loaded.",
  opensIn: (app: string) => `Opens in ${app}`,
  expand: (name: string) => `Show what is in ${name}`,
  collapse: (name: string) => `Hide what is in ${name}`,
  actions: (name: string) => `Actions for ${name}`,
  newInPlace: (name: string) => `New in ${name}`,
  open: "Open",
  newIn: (name: string) => `New in ${name}…`,
  rename: "Rename",
  renameFailed: (why: string) => `That didn't work: ${why}`,
  copyLink: "Copy link",
  openSettings: "Open settings",
  hide: "Disable here",
  show: "Enable here",
  share: "Share…",
  move: "Move…",
  archiveAction: "Archive",
  remove: "Delete…",
  removeHere: "Delete",
  cancel: "Cancel",
  close: "Close",
  back: "Back",
  save: "Save",
  removeTitle: (name: string) => `Delete “${name}”?`,
  removeWorkspace:
    "It goes with everything in it: the places and sessions below, and every thing living there, including ones you can't see. This can't be undone.",
  removeThing: "It goes for everyone, everywhere it shows. This can't be undone.",
  archiveTitle: (name: string) => `Archive “${name}”?`,
  archiveBody: "It moves to Archive below the root and can be restored later.",
  chat: "Chat",
  loading: "Loading…",
  views: "Views",
  closeView: (view: string) => `Close ${view}`,
  unseen: "New",
  sessionThings: (count: number) => `Things · ${count}`,
  sessionThingsTitle: "This session's things",
  hereNamed: (names: string, count: number) => (count === 1 ? `${names} is here` : `${names} are here`),
  hereMore: (count: number) => `${count} more`,
  hereShare: "Share",
  opensWith: "Opens with",
  inheritThings: "Inherit things",
  startPromptPlaceholder: "Message PiG…",
  work: (where: string) => `Work ${where}`,
  resetWhere: "Start over with no project",
  noProject: "No project",
  chooseAFolder: "Choose a folder…",
  chooseItsFolder: "Choose its folder.",
  kind: "Kind",
  makeProject: "Make",
  attach: "Attach files",
  removeFile: (name: string) => `Remove ${name}`,
  showAround: "Show me around",
  thing: "Thing",
  profile: "Profile",
  preferences: "Preferences",
  newHere: "New here",
  agentTools: "Agent tools",
  modelProvider: "Model provider",
  globalSettings: "Global Settings",
  inPlace: (place: string) => `in ${place}`,
  shareHeading: "Share",
  thisPig: "This PiG · owners only",
  peopleWithAccess: "People with access",
  shareByLink: "Share by link",
  shareByLinkNote: "For people not in this PiG yet: anyone with the link joins with its role.",
  createLink: "Create link",
  manage: "Manage",
  owner: "Owner",
  addAccess: "Add access",
  things: "Things",
  topFixed: "The top of this PiG: it can't be moved or archived.",
  send: "Start",
  plugins: "Plugins",
  name: "Name",
  folder: "Folder",
  moveTarget: "Move to",
  createInvite: "Create invite link",
  noInvites: "No active invites.",
  shareProject: (name: string) => `Share access to “${name}”.`,
  shareWithin: (place: string) => `This is shared with everything in “${place}”.`,
  shareNoProject: "This chat is in no project. Only a project can be shared, with all of its chats.",
  inviteRole: "Role",
  roleMember: "Member",
  roleGuest: "Guest",
  memberMay: "A member reads the chats here and sends to their agents, which work on this computer as you.",
  guestMay: "A guest reads the chats here.",
  you: "You",
  attachTooLarge: (names: readonly string[], limitMb: number) =>
    `${names.length === 1 ? "1 file wasn't" : `${names.length} files weren't`} attached: ${names
      .map((name) => `${name} is larger than ${limitMb} MB`)
      .join(", and ")}.`,
};

export const ATTACH_MAX = 25 * 1024 * 1024;

export interface ActiveSessionRow {
  readonly id: string;
  readonly title: string;
  readonly status: "working" | "failed" | "unread";
  readonly touchedAt: number;
  readonly answeredAt?: number;
}

export interface DurableConversationRow {
  readonly id: string;
  readonly parentId?: string;
  readonly forkEntryId?: string;
  readonly cwd?: string;
  readonly title: string;
  readonly entryCount: number;
  readonly createdAt: number;
  readonly updatedAt: number;
  readonly active: boolean;
  readonly archived?: boolean;
  readonly pinned?: boolean;
}

export interface MCPServerInfo {
  readonly id: string;
  readonly name: string;
  readonly scope: string;
  readonly transport: string;
  readonly command?: string;
  readonly url?: string;
  readonly enabled: boolean;
  readonly connected: boolean;
  readonly source: string;
  /** disabled, notLoaded, unchecked, connected, signIn or failed. */
  readonly status?: string;
  /** Why it is not connected. */
  readonly problem?: string;
}

export interface ModelChoicePayload {
  readonly provider: string;
  readonly model: string;
  readonly thinking: string;
}

export interface LocationPayload {
  readonly machine: string;
  readonly folder: string;
}

export interface SessionDefaultsValue {
  readonly model: ModelChoicePayload | null;
  readonly location: LocationPayload | null;
  readonly shared: boolean;
  readonly opensWith: string | null;
}

export interface SessionDefaultsMachine {
  readonly thing: string;
  readonly name: string;
}

export interface DiscoveredModelOption {
  readonly id: string;
  readonly provider: string;
  readonly model: string;
  readonly context: string;
  readonly contextWindow?: number;
  readonly maxOut: string;
  readonly thinking: boolean;
  readonly images: boolean;
}

export interface SessionDefaultsResponse {
  readonly ok: boolean;
  readonly workspace: string;
  readonly thing: string;
  readonly name: string;
  readonly depth: number;
  readonly here: boolean;
  readonly first: boolean;
  readonly defaults: SessionDefaultsValue;
  readonly canEdit: boolean;
  readonly mayMake: boolean;
  readonly machines: readonly SessionDefaultsMachine[];
  readonly models?: readonly DiscoveredModelOption[];
}

export function httpStatusOf(err: unknown): number | undefined {
  if (err && typeof err === "object") {
    const rec = err as { status?: unknown; statusCode?: unknown; response?: { status?: unknown } };
    if (typeof rec.status === "number") return rec.status;
    if (typeof rec.statusCode === "number") return rec.statusCode;
    if (typeof rec.response?.status === "number") return rec.response.status;
  }
  if (err instanceof Error) {
    const m = /\b(401|403|404|500|503)\b/.exec(err.message);
    if (m) return Number(m[1]);
  }
  return undefined;
}

/** True when an error represents an authentication (401) or authorization (403) refusal. */
export function isAuthRefusal(err: unknown): boolean {
  const status = httpStatusOf(err);
  if (status === 401 || status === 403) return true;
  if (err instanceof Error) {
    return /unauthorized|forbidden|authentication required|owner only|access denied/i.test(err.message);
  }
  return false;
}

export function errorTextOf(err: unknown, fallback: string): string {
  if (isAuthRefusal(err)) {
    const status = httpStatusOf(err);
    return status === 403
      ? "Access denied (403): owner permission is required."
      : "Authentication required (401): please sign in again.";
  }
  if (err instanceof Error && err.message.trim() !== "") return err.message;
  if (typeof err === "string" && err.trim() !== "") return err;
  return fallback;
}
