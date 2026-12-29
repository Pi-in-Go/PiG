// Port of apps/p4/plugins/coding/rail-data.tsx.
// Live state store bridging PiGRoamShell workspaces/projects/sessions/conversations/things into RailModel,
// wired to real internal/server endpoints:
// - GET /api/p4/coding/layout
// - GET / PATCH /api/things/workspaces (SetWorkspaceView / RenameWorkspace)
// - PATCH /api/things/managed (SetWorkspaceShowsThings / SetThingHidden)
// - POST /api/things/workspaces/move (MoveWorkspace)
// - POST /api/things/workspaces/archive (ArchiveWorkspace)

import { basenameOf, copyTextSafe, toIsoTime } from "./dom.ts";
import { globalThingRows, type ManagedRow } from "./global-things.ts";
import { buildLevel, buildRowMenuItems } from "./rail-model.ts";
import { loadRailSwitches, saveRailSwitches } from "./rail-switches.ts";
import {
  type ArchivedItemRow,
  type ProjectChoices,
  type CodingLayoutPayload,
  type CodingShellLike,
  type PlaceOption,
  type RailLevel,
  type RailModel,
  type RailRow,
  type RailSectionSpec,
  type RailThings,
  type SessionThingItem,
  type ThingRailRow,
  type WorkspaceId,
  type WorkspaceRailRow,
} from "./types.ts";

export const ROOT_ID = "pi";

export interface RailStoreCallbacks {
  onChange: () => void;
  onSelectTarget: (row: RailRow) => void;
  onOpenSettings: (row: RailRow) => void;
  onError?: (err: unknown) => void;
}

export interface RailStore {
  /** What sharing `workspace` shares: a chat is shared with its project. None for a chat in no project. */
  shares(workspace: WorkspaceId): { readonly place: WorkspaceId; readonly name: string } | null;
  /** The server's id of a place to share. A folder that only has chats is made a project. */
  shareId(place: WorkspaceId): Promise<string>;
  readonly model: RailModel;
  readonly layout: CodingLayoutPayload | null;
  placesList(): PlaceOption[];
  /** The first place of somebody who can start no session, undefined while it is looked up and null for none. */
  firstPlace(): PlaceOption | null | undefined;
  sessionThings(sessionId: string): SessionThingItem[];
  /** The name a place or session has now; none when the shell doesn't list it. */
  nameOf(workspace: WorkspaceId): string | undefined;
  syncFromShell(): void;
  loadAsync(): Promise<void>;
  getOpensWith(workspace: WorkspaceId): string;
  setOpensWith(workspace: WorkspaceId, app: string): Promise<void>;
  getInheritThings(workspace: WorkspaceId): boolean;
  setInheritThings(workspace: WorkspaceId, next: boolean): Promise<void>;
  renameTarget(id: string, nextName: string, targetKind?: string): Promise<void>;
  /** Brings an archived project back; answers its place, once it has a folder. */
  restoreProject(id: string): Promise<WorkspaceId | undefined>;
  dispose(): void;
}

interface WorkspaceInfoPayload {
  info?: {
    workspace?: string;
    parent?: string;
    view?: string;
    showsThings?: boolean;
  };
}

function jsonHeaders(): Record<string, string> {
  return { "Content-Type": "application/json" };
}

export function createRailStore(shell: CodingShellLike, cb: RailStoreCallbacks): RailStore {
  const expandedMap = new Map<WorkspaceId, boolean>([[ROOT_ID, true]]);
  const hiddenThings = new Set<string>();
  const opensWithMap = new Map<string, string>();
  const inheritMap = new Map<string, boolean>();
  const parentMap = new Map<string, string>();
  /** The projects by folder; `id` is that of one made with a name, which the server keeps. */
  const localProjects = new Map<string, { path: string; name: string; id?: string; unopened?: boolean }>();

  let thingsMode: RailThings = loadRailSwitches().things;
  let archiveOpen = false;
  let layout: CodingLayoutPayload | null = null;
  /** Global's settings things, as `/api/things/managed` lists them. */
  let globalThings: readonly ManagedRow[] = [];
  let resolvedRootId = ROOT_ID;
  let disposed = false;

  interface Rows {
    readonly from: readonly unknown[];
    readonly places: PlaceOption[];
    readonly byParent: Map<WorkspaceId, WorkspaceRailRow[]>;
    readonly archived: ArchivedItemRow[];
  }
  /** The rows made of the shell's state as it stands, made again when a value they come from is another one. */
  let rows: Rows | undefined;

  const changed = () => {
    rows = undefined;
    cb.onChange();
  };

  /** The server knows a project by its id, not by its folder. */
  const serverWsId = (id: WorkspaceId): WorkspaceId => (id === ROOT_ID ? resolvedRootId : localProjects.get(id)?.id ?? id);

  const sections: readonly RailSectionSpec[] = [{ id: "pig-roam.coding.places", order: 50 }];

  const getShellState = () => shell.getState?.() || {};
  /** Somebody who is not an owner makes and changes nothing here: they read what is shared with them. */
  const reads = () => getShellState().isOwner === false;

  const parentOf = (workspace: WorkspaceId): WorkspaceId => {
    const known = parentMap.get(workspace);
    if (known) return known;
    const st = getShellState();
    const conv = (st.durableConversations || []).find((c: any) => c?.id === workspace);
    if (conv?.cwd) return conv.cwd;
    const sess = (st.sessions || []).find((s: any) => s?.id === workspace);
    if (sess?.cwd) return sess.cwd;
    return ROOT_ID;
  };

  const getPlaces = (): PlaceOption[] => {
    const st = getShellState();
    const out: PlaceOption[] = [
      {
        workspace: ROOT_ID,
        kind: "pi",
        name: "Global",
        path: "",
        text: "Global",
      },
    ];
    const seen = new Set<string>([ROOT_ID]);
    const scratch = new Set((st.durableConversations || []).filter((c: any) => c?.scratch).map((c: any) => c.cwd));
    const addProject = (path: string, name?: string, unopened?: boolean) => {
      if (!path || seen.has(path)) return;
      seen.add(path);
      const label = name || basenameOf(path);
      out.push({
        workspace: path,
        kind: "project",
        name: label,
        path,
        text: label,
        ...(unopened ? { unopened } : {}),
      });
    };
    for (const p of localProjects.values()) if (!p.unopened) addProject(p.path, p.name);
    for (const s of st.sessions || []) {
      if (s?.cwd && !scratch.has(s.cwd)) addProject(s.cwd, s.project || undefined);
    }
    for (const p of localProjects.values()) if (p.unopened) addProject(p.path, p.name, true);
    return out;
  };

  const getWorkspaceRows = (): Rows => {
    const st = getShellState();
    const from = [
      st.cwd,
      st.sessions,
      st.durableConversations,
      Boolean(st.streaming),
      st.activeDurableId,
      st.activeSessionId,
    ];
    if (rows && rows.from.every((value, i) => value === from[i])) return rows;
    const byParent = new Map<WorkspaceId, WorkspaceRailRow[]>();
    const archived: ArchivedItemRow[] = [];
    const push = (parent: WorkspaceId, row: WorkspaceRailRow) => {
      if (!byParent.has(parent)) byParent.set(parent, []);
      byParent.get(parent)!.push(row);
    };

    const places = getPlaces().filter((p) => !p.unopened);
    const placeNames = new Map(places.map((p) => [p.workspace, p.name]));
    for (const place of places) {
      if (place.workspace === ROOT_ID) continue;
      if (!expandedMap.has(place.workspace)) {
        expandedMap.set(place.workspace, place.workspace === st.cwd || reads());
      }
      parentMap.set(place.workspace, ROOT_ID);
      push(ROOT_ID, {
        kind: "workspace",
        workspace: place.workspace,
        parent: ROOT_ID,
        workspaceKind: "project",
        name: place.name,
        cwd: place.path,
        presence: { kind: "present" },
      });
    }

    const seenSessions = new Set<string>();
    for (const conv of st.durableConversations || []) {
      if (!conv?.id) continue;
      seenSessions.add(conv.id);
      // Its project, also when it works in another folder.
      const parent: WorkspaceId = [conv.project, conv.cwd].find((at) => at && placeNames.has(at)) ?? ROOT_ID;
      parentMap.set(conv.id, parent);
      if (conv.archived) {
        archived.push({
          workspace: conv.id,
          parent,
          parentName: placeNames.get(parent) || "Global",
          name: conv.title || conv.id,
          workspaceKind: "session",
          archivedAt: conv.updatedAt,
        });
        continue;
      }
      push(parent, {
        kind: "workspace",
        workspace: conv.id,
        parent,
        workspaceKind: "session",
        name: conv.title || "Session",
        cwd: conv.cwd,
        pinned: Boolean(conv.pinned),
        durableId: conv.id,
        presence: {
          kind: "present",
          touchedAt: toIsoTime(conv.updatedAt || conv.createdAt),
          working: Boolean(st.streaming && st.activeDurableId === conv.id),
          mark: st.streaming && st.activeDurableId === conv.id ? "working" : "idle",
        },
      });
    }

    for (const sess of st.sessions || []) {
      if (!sess?.id || seenSessions.has(sess.id)) continue;
      const parent: WorkspaceId = sess.cwd && placeNames.has(sess.cwd) ? sess.cwd : ROOT_ID;
      parentMap.set(sess.id, parent);
      push(parent, {
        kind: "workspace",
        workspace: sess.id,
        parent,
        workspaceKind: "session",
        name: sess.title || sess.id,
        cwd: sess.cwd,
        sessionPath: sess.path || sess.filePath,
        harness: sess.harness,
        presence: {
          kind: "present",
          touchedAt: sess.updatedAt,
          working: Boolean(st.streaming && st.activeSessionId === sess.id),
          mark: st.streaming && st.activeSessionId === sess.id ? "working" : "idle",
        },
      });
    }

    rows = { from, places, byParent, archived };
    return rows;
  };

  const getThingsForLevel = (workspace: WorkspaceId): ThingRailRow[] => {
    const st = getShellState();
    const out: ThingRailRow[] = [];
    if (workspace === ROOT_ID) {
      const mcpList = st.mcpServers || [];
      for (const m of mcpList) {
        out.push({
          kind: "thing",
          thing: `mcp:${m.id}`,
          workspace: ROOT_ID,
          thingKind: "mcp",
          name: m.name || m.id,
          from: null,
          hidden: hiddenThings.has(`mcp:${m.id}`) || m.enabled === false,
          description: m.transport,
        });
      }
      const skills = st.skills || [];
      for (const sk of skills) {
        out.push({
          kind: "thing",
          thing: `skill:${sk.id}`,
          workspace: ROOT_ID,
          thingKind: "skill",
          name: sk.name || sk.id,
          from: null,
          hidden: hiddenThings.has(`skill:${sk.id}`),
          description: sk.description,
        });
      }
      out.push(...globalThingRows(globalThings, ROOT_ID));
      return out;
    }

    // Inherit global things on child places when inheritThings / showsThings is enabled.
    if (inheritMap.get(workspace) !== false) {
      for (const g of getThingsForLevel(ROOT_ID)) {
        out.push({ ...g, workspace, from: ROOT_ID });
      }
    }
    if (st.promptSources && (!st.cwd || workspace === st.cwd || workspace === st.activeDurableId)) {
      for (const af of st.promptSources.agentsFiles || []) {
        const tid = `agents:${af.path}`;
        out.push({
          kind: "thing",
          thing: tid,
          workspace,
          thingKind: "instructions",
          name: af.name || basenameOf(af.path),
          from: null,
          hidden: hiddenThings.has(tid),
        });
      }
    }
    return out;
  };

  const sessionThings = (sessionId: string): SessionThingItem[] => {
    const st = getShellState();
    const items: SessionThingItem[] = [];
    if (st.workspaceFiles && st.workspaceFiles.length > 0) {
      items.push({
        thing: `side:files`,
        workspace: sessionId,
        thingKind: "files",
        name: "Files",
      });
    }
    if (st.gitDiff) {
      items.push({
        thing: `side:diff`,
        workspace: sessionId,
        thingKind: "diff",
        name: "Diff",
      });
    }
    for (const af of st.promptSources?.agentsFiles || []) {
      items.push({
        thing: `agents:${af.path}`,
        workspace: sessionId,
        thingKind: "instructions",
        name: af.name || basenameOf(af.path),
      });
    }
    for (const sk of st.skills || []) {
      items.push({
        thing: `skill:${sk.id}`,
        workspace: sessionId,
        thingKind: "skill",
        name: sk.name || sk.id,
        description: sk.description,
      });
    }
    for (const m of st.mcpServers || []) {
      items.push({
        thing: `mcp:${m.id}`,
        workspace: sessionId,
        thingKind: "mcp",
        name: m.name || m.id,
      });
    }
    return items;
  };

  const openTarget = (row: RailRow): void => {
    if (row.kind === "thing" && row.view) {
      globalThis.window?.dispatchEvent?.(new CustomEvent("pig-roam:panel", { detail: { viewId: row.view } }));
      return;
    }
    cb.onSelectTarget(row);
  };

  const renameRow = async (row: RailRow, nextName: string) => {
    if (row.kind === "workspace" && row.workspaceKind === "session") {
      if (shell.renameSession) {
        await shell.renameSession(row.durableId || row.workspace, nextName);
      } else if (typeof shell.apiFetch === "function") {
        await shell.apiFetch(`/api/durable/conversations/${encodeURIComponent(row.durableId || row.workspace)}`, {
          method: "PATCH",
          headers: jsonHeaders(),
          body: JSON.stringify({ title: nextName }),
        });
      }
    } else if (row.kind === "workspace") {
      if (localProjects.has(row.workspace)) {
        const existing = localProjects.get(row.workspace)!;
        localProjects.set(row.workspace, { ...existing, name: nextName });
      }
      const id = localProjects.get(row.workspace)?.id;
      if (id && typeof shell.apiFetch === "function") {
        await shell.apiFetch(`/api/coding/projects/${encodeURIComponent(id)}`, {
          method: "PATCH",
          headers: jsonHeaders(),
          body: JSON.stringify({ name: nextName }),
        });
      } else if (typeof shell.apiFetch === "function") {
        await shell.apiFetch("/api/things/workspaces", {
          method: "PATCH",
          headers: jsonHeaders(),
          body: JSON.stringify({
            parent: serverWsId(row.parent || parentOf(row.workspace)),
            workspace: serverWsId(row.workspace),
            name: nextName,
          }),
        });
      }
    } else if (row.kind === "thing") {
      if (typeof shell.apiFetch !== "function") {
        throw new Error("Renaming this item is unavailable in this shell.");
      }
      await shell.apiFetch("/api/things/workspaces/thing", {
        method: "PATCH",
        headers: jsonHeaders(),
        body: JSON.stringify({
          workspace: serverWsId(row.workspace),
          thing: row.thing,
          name: nextName,
        }),
      });
    }
    changed();
  };

  const dropProject = async (workspace: WorkspaceId, path: string) => {
    const id = localProjects.get(workspace)?.id;
    if (id && typeof shell.apiFetch === "function") {
      await shell.apiFetch(`/api/coding/projects/${encodeURIComponent(id)}`, { method: "DELETE" });
    }
    await shell.removeProject?.(path);
    localProjects.delete(workspace);
  };

  const archiveRow = async (row: WorkspaceRailRow) => {
    if (row.workspaceKind === "session" && shell.archiveSession) {
      await shell.archiveSession(row.durableId || row.workspace, true);
    } else if (row.workspaceKind === "project" && shell.removeProject) {
      await dropProject(row.workspace, row.cwd || row.workspace);
    } else if (typeof shell.apiFetch === "function") {
      await shell.apiFetch("/api/things/workspaces/archive", {
        method: "POST",
        headers: jsonHeaders(),
        body: JSON.stringify({
          parent: serverWsId(row.parent || parentOf(row.workspace)),
          workspace: serverWsId(row.workspace),
          archived: true,
        }),
      });
    }
    changed();
  };

  const removeRow = async (row: RailRow) => {
    if (row.kind === "workspace" && row.workspaceKind === "session" && shell.deleteSession) {
      await shell.deleteSession(row.durableId || row.workspace);
    } else if (row.kind === "workspace" && row.workspaceKind === "project" && shell.removeProject) {
      await dropProject(row.workspace, row.cwd || row.workspace);
    } else if (row.kind === "thing") {
      const prev = hiddenThings.has(row.thing);
      hiddenThings.add(row.thing);
      if (typeof shell.apiFetch === "function") {
        try {
          await shell.apiFetch("/api/things/managed", {
            method: "PATCH",
            headers: jsonHeaders(),
            body: JSON.stringify({
              workspace: serverWsId(row.workspace),
              thingId: row.thing,
              shown: false,
            }),
          });
        } catch (err) {
          if (!prev) hiddenThings.delete(row.thing);
          cb.onError?.(err);
          changed();
          throw err;
        }
      }
    }
    changed();
  };

  const setOpensWith = async (workspace: WorkspaceId, app: string): Promise<void> => {
    const hadPrev = opensWithMap.has(workspace);
    const prev = opensWithMap.get(workspace);
    opensWithMap.set(workspace, app);
    changed();
    if (typeof shell.apiFetch !== "function") return;
    try {
      await shell.apiFetch("/api/things/workspaces", {
        method: "PATCH",
        headers: jsonHeaders(),
        body: JSON.stringify({
          parent: serverWsId(parentOf(workspace)),
          workspace: serverWsId(workspace),
          view: app,
        }),
      });
    } catch (err) {
      // Roll back the optimistic change if the server rejects it, unless a later choice stands by now.
      if (opensWithMap.get(workspace) === app) {
        if (hadPrev && prev !== undefined) opensWithMap.set(workspace, prev);
        else opensWithMap.delete(workspace);
      }
      cb.onError?.(err);
      changed();
      throw err;
    }
  };

  const setInheritThings = async (workspace: WorkspaceId, next: boolean): Promise<void> => {
    const hadPrev = inheritMap.has(workspace);
    const prev = inheritMap.get(workspace);
    inheritMap.set(workspace, next);
    changed();
    if (typeof shell.apiFetch !== "function") return;
    try {
      await shell.apiFetch("/api/things/managed", {
        method: "PATCH",
        headers: jsonHeaders(),
        body: JSON.stringify({
          workspace: serverWsId(workspace),
          showsThings: next,
        }),
      });
    } catch (err) {
      if (inheritMap.get(workspace) === next) {
        if (hadPrev && prev !== undefined) inheritMap.set(workspace, prev);
        else inheritMap.delete(workspace);
      }
      cb.onError?.(err);
      changed();
      throw err;
    }
  };

  let projectsLoaded = false;
  const loadProjects = async () => {
    const [recent, made] = await Promise.all([
      typeof shell.listProjects === "function" && !reads() ? shell.listProjects().catch(() => []) : [],
      typeof shell.apiFetch === "function"
        ? shell.apiFetch<{ projects?: Array<{ id: string; name: string; folder: string }> }>("/api/coding/projects").catch(() => null)
        : null,
    ]);
    for (const r of recent || []) {
      if (r?.path) localProjects.set(r.path, { path: r.path, name: r.name || basenameOf(r.path), unopened: r.unopened });
    }
    for (const p of made?.projects || []) {
      if (p?.folder) localProjects.set(p.folder, { path: p.folder, name: p.name || basenameOf(p.folder), id: p.id });
    }
    projectsLoaded = true;
  };
  /** A folder chosen elsewhere (the command menu) is a project from then on. */
  const onWorkspaceChanged = () => void loadProjects().then(() => { if (!disposed) changed(); });
  globalThis.window?.addEventListener?.("pig-roam:workspace-changed", onWorkspaceChanged);

  const model: RailModel = {
    root: ROOT_ID,
    rootName: "Global",
    get selected() {
      const st = getShellState();
      return st.activeDurableId || st.activeSessionId || null;
    },
    get showThings() {
      return thingsMode !== "none";
    },
    get things() {
      return thingsMode;
    },
    sections,
    get archive() {
      return getWorkspaceRows().archived;
    },
    get archiveOpen() {
      return archiveOpen;
    },
    level(workspace: WorkspaceId): RailLevel | undefined {
      const { byParent, places } = getWorkspaceRows();
      const children = byParent.get(workspace) || [];
      const place = places.find((p) => p.workspace === workspace);
      return buildLevel({
        workspace,
        kind: workspace === ROOT_ID ? "pi" : place?.kind || "project",
        name: place?.name || basenameOf(workspace),
        present: true,
        children,
        things: getThingsForLevel(workspace),
        showThings: thingsMode !== "none",
        thingsMode,
      });
    },
    expanded(workspace: WorkspaceId): boolean {
      return Boolean(expandedMap.get(workspace));
    },
    folds(row: RailRow): boolean {
      if (row.kind !== "workspace" || row.presence.kind !== "present") return false;
      if (row.workspaceKind === "session") return thingsMode === "all" && sessionThings(row.workspace).length > 0;
      return true;
    },
    offersAny(): boolean {
      return !reads();
    },
    newIn(row: WorkspaceRailRow): boolean {
      return row.workspaceKind !== "session" && !reads();
    },
    toggle(workspace: WorkspaceId, open: boolean): void {
      expandedMap.set(workspace, open);
      changed();
    },
    setShowThings(next: boolean): void {
      thingsMode = next ? "all" : "none";
      saveRailSwitches({ things: thingsMode });
      changed();
    },
    setThings(next: RailThings): void {
      thingsMode = next;
      saveRailSwitches({ things: thingsMode });
      changed();
    },
    setArchiveOpen(open: boolean): void {
      archiveOpen = open;
      changed();
    },
    menu(row: RailRow) {
      const items = buildRowMenuItems(row, {
        openRow: openTarget,
        openSettings: (r) => cb.onOpenSettings(r),
        copyLink: async (r) => {
          const loc = (globalThis as any).location;
          const base = loc?.origin || "";
          const id = r.kind === "workspace" ? r.workspace : r.thing;
          await copyTextSafe(`${base}/w/${encodeURIComponent(id)}`);
        },
        renameRow,
        toggleThingHidden: async (tRow, hidden) => {
          if (hidden) hiddenThings.add(tRow.thing);
          else hiddenThings.delete(tRow.thing);
          if (typeof shell.apiFetch === "function") {
            try {
              await shell.apiFetch("/api/things/managed", {
                method: "PATCH",
                headers: jsonHeaders(),
                body: JSON.stringify({
                  workspace: serverWsId(tRow.workspace),
                  thingId: tRow.thing,
                  shown: !hidden,
                }),
              });
            } catch (err) {
              if (hidden) hiddenThings.delete(tRow.thing);
              else hiddenThings.add(tRow.thing);
              cb.onError?.(err);
              changed();
              throw err;
            }
          }
          changed();
        },
        archiveRow,
        removeRow,
      });
      return { kind: "ready", items: reads() ? items.filter(({ id }) => id === "open" || id === "copy-link") : items };
    },
    openRow(row: RailRow): void {
      if (row.kind === "workspace" && row.workspaceKind === "session") {
        if (row.durableId && shell.selectDurableConversation) {
          void shell.selectDurableConversation(row.durableId);
        } else if (shell.selectSession) {
          void shell.selectSession({
            id: row.workspace,
            harness: row.harness || "",
            cwd: row.cwd || "",
            path: row.sessionPath,
            title: row.name,
          });
        }
      } else if (row.kind === "workspace" && row.cwd && shell.selectProject && !reads()) {
        void shell.selectProject(row.cwd);
      }
      openTarget(row);
    },
    async restoreArchived(item: ArchivedItemRow): Promise<void> {
      if (shell.archiveSession) {
        await shell.archiveSession(item.workspace, false);
      } else if (typeof shell.apiFetch === "function") {
        await shell.apiFetch("/api/things/workspaces/archive", {
          method: "POST",
          headers: jsonHeaders(),
          body: JSON.stringify({
            parent: serverWsId(item.parent || parentOf(item.workspace)),
            workspace: serverWsId(item.workspace),
            archived: false,
          }),
        });
      }
      changed();
    },
    async deleteArchived(item: ArchivedItemRow): Promise<void> {
      if (shell.deleteSession) {
        await shell.deleteSession(item.workspace);
      } else if (typeof shell.apiFetch === "function") {
        await shell.apiFetch(`/api/durable/conversations/${encodeURIComponent(item.workspace)}`, {
          method: "DELETE",
        });
      } else {
        throw new Error("Deleting sessions is unavailable in this shell.");
      }
      changed();
    },
    async createIn(workspace: WorkspaceId, kind: "session" | "project", name: string, folder?: string, choices?: ProjectChoices): Promise<WorkspaceId | undefined> {
      if (kind === "project") {
        if (!folder || typeof shell.apiFetch !== "function") throw new Error("Creating projects is unavailable in this shell.");
        const made = await shell.apiFetch<{ project: { id: string; name: string; folder: string } }>("/api/coding/projects", {
          method: "POST",
          headers: jsonHeaders(),
          body: JSON.stringify({ name, folder, ...choices }),
        });
        const project = made.project;
        localProjects.set(project.folder, { path: project.folder, name: project.name, id: project.id });
        if (shell.selectProject) await shell.selectProject(project.folder);
        changed();
        return project.folder;
      } else if (shell.createDurableConversation) {
        const cwd = workspace === ROOT_ID ? undefined : workspace;
        const conv = await shell.createDurableConversation({ title: name, cwd });
        if (conv?.id && shell.selectDurableConversation) {
          await shell.selectDurableConversation(conv.id);
        }
      } else if (typeof shell.apiFetch === "function") {
        const cwd = workspace === ROOT_ID ? undefined : workspace;
        await shell.apiFetch("/api/durable/conversations", {
          method: "POST",
          headers: jsonHeaders(),
          body: JSON.stringify({ title: name, cwd }),
        });
      } else {
        throw new Error("Creating items is unavailable in this shell.");
      }
      changed();
      return undefined;
    },
    async moveThing(thing: string, fromWorkspace: WorkspaceId, targetWorkspace: WorkspaceId): Promise<void> {
      if (typeof shell.apiFetch !== "function") {
        throw new Error("Moving items is unavailable in this shell.");
      }
      await shell.apiFetch("/api/things/workspaces/link-thing", {
        method: "POST",
        headers: jsonHeaders(),
        body: JSON.stringify({
          workspace: serverWsId(targetWorkspace),
          thing,
        }),
      });
      await shell.apiFetch("/api/things/workspaces/unlink-thing", {
        method: "POST",
        headers: jsonHeaders(),
        body: JSON.stringify({
          workspace: serverWsId(fromWorkspace),
          thing,
        }),
      });
      changed();
    },
    async moveWorkspace(workspace: WorkspaceId, targetParent: WorkspaceId): Promise<void> {
      const prevParent = parentOf(workspace);
      if (typeof shell.apiFetch === "function") {
        await shell.apiFetch("/api/things/workspaces/move", {
          method: "POST",
          headers: jsonHeaders(),
          body: JSON.stringify({
            parent: serverWsId(prevParent),
            workspace: serverWsId(workspace),
            to: serverWsId(targetParent),
          }),
        });
      }
      parentMap.set(workspace, targetParent);
      if (targetParent && targetParent !== ROOT_ID && shell.selectProject) {
        await shell.selectProject(targetParent).catch(() => "");
      }
      expandedMap.set(targetParent, true);
      changed();
    },
  };

  const unsub =
    typeof shell.subscribe === "function"
      ? shell.subscribe(() => {
          if (!disposed) changed();
        })
      : () => {};

  return {
    model,
    shares(workspace: WorkspaceId) {
      getWorkspaceRows(); // the rows say which project a chat is in
      const place = [workspace, parentOf(workspace)].map((at) => getPlaces().find((p) => p.workspace === at)).find(Boolean);
      return place && (place.workspace !== ROOT_ID || workspace === ROOT_ID) ? { place: place.workspace, name: place.name } : null;
    },
    async shareId(place: WorkspaceId) {
      if (place === ROOT_ID) return ""; // PiG Roam itself
      if (!localProjects.get(place)?.id) await loadProjects();
      if (!localProjects.get(place)?.id) {
        const name = getPlaces().find((p) => p.workspace === place)?.name ?? basenameOf(place);
        const { project } = await shell.apiFetch!<{ project: { id: string; name: string; folder: string } }>("/api/coding/projects", {
          method: "POST",
          headers: jsonHeaders(),
          body: JSON.stringify({ name, folder: place }),
        });
        localProjects.set(place, { path: place, name: project.name, id: project.id });
        changed();
      }
      return localProjects.get(place)!.id!;
    },
    async restoreProject(id: string) {
      const { project } = await shell.apiFetch!<{ project: { id: string; name: string; folder?: string } }>(
        `/api/coding/projects/${encodeURIComponent(id)}`,
        { method: "PATCH", headers: jsonHeaders(), body: JSON.stringify({ archived: false }) }
      );
      if (!project.folder) return undefined;
      localProjects.set(project.folder, { path: project.folder, name: project.name, id: project.id });
      changed();
      // It is back, also when its folder is gone.
      await shell.selectProject?.(project.folder).catch((err) => cb.onError?.(err));
      return project.folder;
    },
    get layout() {
      return layout;
    },
    placesList: getPlaces,
    firstPlace: () => getPlaces().find((place) => place.workspace !== ROOT_ID) ?? (projectsLoaded ? null : undefined),
    sessionThings,
    nameOf(workspace: WorkspaceId) {
      const { byParent } = getWorkspaceRows();
      for (const list of byParent.values()) {
        const row = list.find((r) => r.workspace === workspace);
        if (row) return row.name;
      }
      return undefined;
    },
    syncFromShell() {
      changed();
    },
    async loadAsync() {
      await loadProjects();
      if (typeof shell.apiFetch === "function" && !reads()) {
        try {
          layout = await shell.apiFetch<CodingLayoutPayload>("/api/p4/coding/layout");
        } catch {
          // Layout endpoint optional in standalone mocks.
        }
        try {
          const ws = await shell.apiFetch<WorkspaceInfoPayload>("/api/things/workspaces");
          if (ws?.info) {
            if (typeof ws.info.workspace === "string" && ws.info.workspace) {
              resolvedRootId = ws.info.workspace;
            }
            if (typeof ws.info.view === "string" && ws.info.view) {
              opensWithMap.set(ROOT_ID, ws.info.view);
            }
            if (typeof ws.info.showsThings === "boolean") {
              inheritMap.set(ROOT_ID, ws.info.showsThings);
            }
          }
        } catch {
          // Workspace info optional in standalone mocks.
        }
        try {
          globalThings = (await shell.apiFetch<{ here?: ManagedRow[] }>("/api/things/managed"))?.here ?? [];
        } catch {
          // A reader without a place to manage has none to show.
        }
      }
      if (!disposed) changed();
    },
    getOpensWith(workspace: WorkspaceId) {
      return opensWithMap.get(workspace) || "coding";
    },
    setOpensWith,
    getInheritThings(workspace: WorkspaceId) {
      return inheritMap.get(workspace) !== false;
    },
    setInheritThings,
    async renameTarget(id: string, nextName: string, targetKind?: string) {
      if (targetKind === "thing") {
        if (typeof shell.apiFetch !== "function") {
          throw new Error("Renaming this item is unavailable in this shell.");
        }
        await shell.apiFetch("/api/things/workspaces/thing", {
          method: "PATCH",
          headers: jsonHeaders(),
          body: JSON.stringify({
            workspace: serverWsId(parentOf(id)),
            thing: id,
            name: nextName,
          }),
        });
      } else if (targetKind === "session" && shell.renameSession && id !== ROOT_ID) {
        await shell.renameSession(id, nextName);
      } else if (!targetKind && shell.renameSession && id !== ROOT_ID && !localProjects.has(id)) {
        await shell.renameSession(id, nextName);
      } else {
        if (localProjects.has(id)) {
          const existing = localProjects.get(id)!;
          localProjects.set(id, { ...existing, name: nextName });
        }
        if (typeof shell.apiFetch === "function") {
          await shell.apiFetch("/api/things/workspaces", {
            method: "PATCH",
            headers: jsonHeaders(),
            body: JSON.stringify({
              parent: serverWsId(parentOf(id)),
              workspace: serverWsId(id),
              name: nextName,
            }),
          });
        }
      }
      changed();
    },
    dispose() {
      disposed = true;
      globalThis.window?.removeEventListener?.("pig-roam:workspace-changed", onWorkspaceChanged);
      unsub();
    },
  };
}
