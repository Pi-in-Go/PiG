// SPDX-License-Identifier: MIT
// Global's own things: the settings each plugin keeps for the whole server, by kind, as the sidebar and Settings show
// them (upstream things/kind-groups.ts: `override` kinds first, the agent tools together under one heading).

import type { IconName, ThingRailRow, WorkspaceId } from "./types.ts";

export interface GlobalThingKind {
  readonly icon: IconName;
  /** The view that holds its settings. */
  readonly view: string;
  /** What it sorts by among its rank: its kind's title where that is not its name. */
  readonly title?: string;
  /** A place may override it: listed before the others. */
  readonly override?: true;
  readonly heading?: "agent-tools";
}

const KINDS: Readonly<Record<string, GlobalThingKind>> = {
  "p4.tools.coding": { icon: "terminal", view: "p4-gui-tools-switches", override: true, heading: "agent-tools" },
  "pi.subagents.tools": { icon: "robot", view: "gui-subagents-ops.subagents", override: true, heading: "agent-tools" },
  "pi.ports.forwards": { icon: "plugin", view: "gui-ports-forwards", override: true, heading: "agent-tools" },
  "pi.prompt.agents-files": { icon: "document", view: "prompt-settings", override: true },
  "pi.mcp.files": { icon: "braces", view: "gui-mcp-files", override: true },
  "pi.prompt.templates": { icon: "document", view: "prompt-settings", override: true },
  "p4.sessions.defaults": { icon: "settings", view: "p4-gui-sessions-location", override: true },
  "pi.prompt.skills": { icon: "wrench", view: "prompt-settings", override: true },
  "p4.backup.backup": { icon: "cloud", view: "gui-backup-restore" },
  "p4.environments.this-device": { icon: "laptop", view: "gui-subagents-ops.environments", title: "Machine" },
  "pi.public-address.address": { icon: "globe", view: "gui-public-address" },
  "pi.secrets.settings": { icon: "key", view: "gui-secrets-vault" },
};
const PROVIDER: GlobalThingKind = { icon: "brain", view: "gui-auth-providers-hub", title: "Model provider" };

/** The settings kind `kind` is; none for a thing of a person's own (a notebook, a skill). */
export function globalThingKind(kind: string): GlobalThingKind | undefined {
  return /^(pi|p4)\.providers\./.test(kind) ? PROVIDER : KINDS[kind];
}

/** One of `/api/things/managed`'s rows, as far as the sidebar reads it. */
export interface ManagedRow {
  readonly id: string;
  readonly name: string;
  readonly kind: string;
  readonly letIn?: boolean;
  readonly hidden?: boolean;
  readonly fixed?: boolean;
  /** An app's page: listed with the apps. */
  readonly app?: boolean;
}

/** Global's settings among `managed`, as rows at `workspace`. */
export function globalThingRows(managed: readonly ManagedRow[], workspace: WorkspaceId): ThingRailRow[] {
  return managed.flatMap((row) => {
    const settings = row.app ? undefined : globalThingKind(row.kind);
    if (!settings) return [];
    return [{
      kind: "thing" as const,
      thing: row.id,
      workspace,
      thingKind: row.kind,
      name: row.name,
      from: null,
      hidden: Boolean(row.hidden),
      fixed: true,
      view: settings.view,
    }];
  });
}
