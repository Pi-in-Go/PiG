// Pure rail model helpers: grouping, older-session slicing, expansion state, and row menu construction.

import { globalThingKind } from "./global-things.ts";
import {
  type ArchivedItemRow,
  type IconName,
  type LevelThings,
  MSG,
  type RailLevel,
  type RailMenuItem,
  type RailRow,
  type RailThings,
  type ThingGroup,
  type ThingRailRow,
  type WorkspaceId,
  type WorkspaceRailRow,
} from "./types.ts";

export const OLDER_SESSION_LIMIT = 5;

export function rowKeyOf(row: RailRow): string {
  return row.kind === "workspace" ? row.workspace : row.thing;
}

export function iconForKind(kind: string): IconName {
  const settings = globalThingKind(kind);
  if (settings) return settings.icon;
  switch (kind) {
    case "session":
      return "chat";
    case "project":
    case "pi":
    case "workspace":
      return "folder";
    case "instructions":
    case "prompt":
    case "notes":
      return "files";
    case "mcp":
      return "mcp";
    case "skill":
    case "skills":
      return "skills";
    case "terminal":
      return "terminal";
    case "agent":
      return "code";
    default:
      return "thing";
  }
}

export function groupThingsByKind(rows: readonly ThingRailRow[]): LevelThings {
  const hereRows: ThingRailRow[] = [];
  const aboveRows: ThingRailRow[] = [];
  const hiddenRows: ThingRailRow[] = [];

  for (const row of rows) {
    if (row.hidden) {
      hiddenRows.push(row);
    } else if (row.from !== null) {
      aboveRows.push(row);
    } else {
      hereRows.push(row);
    }
  }

  const makeGroups = (list: readonly ThingRailRow[]): ThingGroup[] => {
    const byKind = new Map<string, ThingRailRow[]>();
    for (const item of list) {
      const k = globalThingKind(item.thingKind)?.heading ?? (item.thingKind || "thing");
      if (!byKind.has(k)) byKind.set(k, []);
      byKind.get(k)!.push(item);
    }
    const groups: (ThingGroup & { readonly rank: number })[] = [];
    for (const [k, items] of byKind.entries()) {
      const settings = globalThingKind(items[0].thingKind);
      const title = k === "agent-tools"
        ? MSG.agentTools
        : settings
          ? settings.title ?? items[0].name
          : MSG.kinds[k] ?? k.charAt(0).toUpperCase() + k.slice(1);
      groups.push({
        key: k,
        title,
        icon: k === "agent-tools" ? "robot" : iconForKind(k),
        rows: [...items].sort((a, b) => a.name.localeCompare(b.name)),
        rank: settings?.override ? 0 : 1,
      });
    }
    return groups.sort((a, b) => a.rank - b.rank || a.title.localeCompare(b.title)).map(({ rank: _, ...group }) => group);
  };

  return {
    kind: "ready",
    here: makeGroups(hereRows),
    above: makeGroups(aboveRows),
    aboveCount: aboveRows.length,
    hidden: [...hiddenRows].sort((a, b) => a.name.localeCompare(b.name)),
  };
}

export function splitSessions(sessions: readonly WorkspaceRailRow[], limit = OLDER_SESSION_LIMIT): {
  readonly recent: readonly WorkspaceRailRow[];
  readonly older: readonly WorkspaceRailRow[];
} {
  const sorted = [...sessions].sort((a, b) => {
    const pinDiff = (b.pinned ? 1 : 0) - (a.pinned ? 1 : 0);
    if (pinDiff !== 0) return pinDiff;
    const ta = a.presence.touchedAt ? Date.parse(a.presence.touchedAt) : 0;
    const tb = b.presence.touchedAt ? Date.parse(b.presence.touchedAt) : 0;
    return tb - ta || a.name.localeCompare(b.name);
  });
  return {
    recent: sorted.slice(0, limit),
    older: sorted.slice(limit),
  };
}

export function buildLevel(opts: {
  workspace: WorkspaceId;
  kind: string;
  name: string;
  present: boolean;
  children: readonly WorkspaceRailRow[];
  things: readonly ThingRailRow[];
  showThings: boolean;
  thingsMode?: RailThings;
}): RailLevel {
  const mode: RailThings = opts.thingsMode ?? (opts.showThings ? "all" : "none");
  const sessions = opts.children.filter((r) => r.workspaceKind === "session" && !r.archived);
  const places = opts.children
    .filter((r) => r.workspaceKind !== "session" && !r.archived)
    .sort((a, b) => a.name.localeCompare(b.name));
  const { recent, older } = splitSessions(sessions);
  let levelThings: LevelThings | undefined;
  if (mode === "all" && opts.things.length > 0) {
    levelThings = groupThingsByKind(opts.things);
  } else if (mode === "content") {
    const contentRows = opts.things.filter((r) => !r.hidden && !r.fixed && !r.view && r.from === null);
    if (contentRows.length > 0) {
      const grouped = groupThingsByKind(contentRows);
      if (grouped.kind === "ready" && grouped.here.length > 0) {
        levelThings = {
          kind: "ready",
          here: grouped.here,
          above: [],
          aboveCount: 0,
          hidden: [],
        };
      }
    }
  }
  return {
    workspace: opts.workspace,
    kind: opts.kind,
    name: opts.name,
    present: opts.present,
    sessions: recent,
    older,
    places,
    things: levelThings,
  };
}

export function groupMenuItems(items: readonly RailMenuItem[]): RailMenuItem[][] {
  const groups: RailMenuItem[][] = [];
  for (const item of items) {
    const last = groups[groups.length - 1];
    if (last && Boolean(last[0].danger) === Boolean(item.danger)) {
      last.push(item);
    } else {
      groups.push([item]);
    }
  }
  return groups;
}

export interface RowMenuHandlers {
  openRow(row: RailRow): void;
  openSettings(row: RailRow): void;
  copyLink(row: RailRow): Promise<void>;
  renameRow(row: RailRow, nextName: string): Promise<void>;
  toggleThingHidden(row: ThingRailRow, hidden: boolean): Promise<void>;
  archiveRow(row: WorkspaceRailRow): Promise<void>;
  removeRow(row: RailRow): Promise<void>;
}

export function buildRowMenuItems(row: RailRow, handlers: RowMenuHandlers): RailMenuItem[] {
  // Global's settings are the plugins' own: the view that holds one is all a row offers.
  if (row.kind === "thing" && row.view) {
    return [{ id: "settings", kind: "action", title: MSG.openSettings, icon: "settings", run: async () => handlers.openRow(row) }];
  }
  const items: RailMenuItem[] = [
    {
      id: "open",
      kind: "action",
      title: MSG.open,
      icon: "open",
      run: async () => handlers.openRow(row),
    },
  ];

  if (row.kind === "workspace" && row.workspaceKind !== "session") {
    items.push({
      id: "new",
      kind: "dialog",
      title: MSG.newIn(row.name),
      icon: "new",
      dialog: { kind: "new", workspace: row.workspace, name: row.name },
    });
  }

  items.push({
    id: "settings",
    kind: "action",
    title: MSG.openSettings,
    icon: "settings",
    run: async () => handlers.openSettings(row),
  });

  if (row.kind === "workspace" || !row.fixed) {
    items.push({
      id: "rename",
      kind: "dialog",
      title: MSG.rename,
      icon: "rename",
      dialog: {
        kind: "rename",
        row,
        name: row.name,
        rename: (nextName) => handlers.renameRow(row, nextName),
      },
    });
  }

  items.push({
    id: "copy-link",
    kind: "action",
    title: MSG.copyLink,
    icon: "link",
    run: () => handlers.copyLink(row),
  });

  if (row.kind === "thing") {
    if (!row.fixed) {
      items.push({
        id: row.hidden ? "show" : "hide",
        kind: "action",
        title: row.hidden ? MSG.show : MSG.hide,
        icon: row.hidden ? "show" : "hide",
        run: () => handlers.toggleThingHidden(row, !row.hidden),
      });
    }
    if (row.from === null && !row.fixed) {
      items.push({
        id: "share",
        kind: "dialog",
        title: MSG.share,
        icon: "share",
        dialog: { kind: "share", workspace: row.workspace, thing: row.thing, name: row.name },
      });
      items.push({
        id: "move",
        kind: "dialog",
        title: MSG.move,
        icon: "move",
        dialog: { kind: "move-thing", thing: row.thing, from: row.workspace, name: row.name },
      });
      items.push({
        id: "remove",
        kind: "dialog",
        title: MSG.remove,
        icon: "remove",
        danger: true,
        dialog: { kind: "remove", row, remove: () => handlers.removeRow(row) },
      });
    }
    return items;
  }

  items.push({
    id: "share",
    kind: "dialog",
    title: MSG.share,
    icon: "share",
    dialog: { kind: "share", workspace: row.workspace, name: row.name },
  });

  if (row.workspaceKind !== "pi") {
    items.push({
      id: "move",
      kind: "dialog",
      title: MSG.move,
      icon: "move",
      dialog: {
        kind: "move-workspace",
        workspace: row.workspace,
        parent: row.parent,
        workspaceKind: row.workspaceKind,
        name: row.name,
      },
    });
    items.push({
      id: "archive",
      kind: "dialog",
      title: MSG.archiveAction,
      icon: "archive",
      dialog: { kind: "archive", row, archive: () => handlers.archiveRow(row) },
    });
    items.push({
      id: "remove",
      kind: "dialog",
      title: MSG.remove,
      icon: "remove",
      danger: true,
      dialog: { kind: "remove", row, remove: () => handlers.removeRow(row) },
    });
  }

  return items;
}

export function formatArchivedSubtitle(item: ArchivedItemRow, root: WorkspaceId): string | null {
  if (!item.parent || item.parent === root) return null;
  return MSG.archivedIn(item.parentName || item.parent);
}
