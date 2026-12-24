// Pure DOM port of apps/p4/plugins/things/person-row.tsx, person-manage.tsx, and pi-overviews.tsx.
import {
  type GroupId,
  type PersonId,
  type PersonRoleRow,
  type PersonSignIns,
  type PiGroupRow,
  type PiLinkRow,
  type PiPersonRow,
  type WorkspaceId,
  compareNames,
  el,
  formatShortTime,
  makeAvatar,
  renderLines,
  rungLabel,
} from "./types.ts";
import { openConfirmSheet, openRowSheet, openSheetFrame, type SheetHandle } from "./row-sheet.ts";
import { ActionRow, RowHeading, RowList, RowNote, ValueRow } from "./rows.ts";
import { LinkRowView, openLinkSheet } from "./sheets-and-links.ts";

export interface PersonRowProps {
  readonly person: PersonId;
  readonly name: string;
  readonly value?: string | Node;
  readonly onChoose?: () => void;
  readonly data?: Readonly<Record<string, string | undefined>>;
}

export function PersonRow({ person, name, value, onChoose, data }: PersonRowProps): HTMLLIElement {
  return ValueRow({
    icon: makeAvatar(name, "person"),
    label: name,
    value,
    onChoose,
    data: { "data-things-person": person, ...(data || {}) },
  });
}

export interface PersonManageProps {
  readonly row: PiPersonRow;
  readonly signIns?: PersonSignIns;
  readonly canManage?: boolean;
  readonly onRemoveRole?: (role: PersonRoleRow) => Promise<unknown> | void;
  readonly onOpenGroup?: (workspace: WorkspaceId, group: GroupId) => void;
  readonly onEndSignIns?: (person: PersonId) => Promise<unknown> | void;
  readonly onRemovePerson?: (person: PersonId) => Promise<unknown> | void;
  readonly onHideParty?: (person: PersonId, shown: boolean) => Promise<unknown> | void;
  readonly isHidden?: boolean;
  readonly mount?: HTMLElement;
}

export function PersonRoles({
  row,
  canManage = false,
  onRemoveRole,
  mount,
}: Pick<PersonManageProps, "row" | "canManage" | "onRemoveRole" | "mount">): HTMLElement {
  const sorted = [...row.roles].sort(
    (a, b) => a.place.localeCompare(b.place) || (a.thing?.name ?? "").localeCompare(b.thing?.name ?? "")
  );
  if (sorted.length === 0) return RowNote({ text: "No roles" });

  return RowList({
    data: { "data-things-person-roles": String(sorted.length) },
    children: sorted.map((role) => {
      const place = role.thing ? `${role.thing.name} in ${role.place}` : role.place;
      const key = `${role.workspace}/${role.thing?.thing ?? ""}`;
      const removable = !row.owner && canManage && role.canRemove !== false && Boolean(onRemoveRole);
      return ValueRow({
        label: place,
        value: rungLabel(role.role),
        data: { "data-things-person-role": key },
        onChoose: removable
          ? () => {
              openConfirmSheet({
                title: `Remove ${row.name} from ${place}?`,
                text: `Removes the role there; ${row.name} stays in this PiG Roam with whatever they have elsewhere.`,
                act: "Remove",
                danger: true,
                mount,
                data: { "data-things-remove-role": key },
                onClose: () => {},
                onConfirm: () => onRemoveRole!(role),
              });
            }
          : undefined,
      });
    }),
  });
}

export function PersonGroups({
  row,
  piWorkspace,
  onOpenGroup,
}: {
  readonly row: PiPersonRow;
  readonly piWorkspace?: WorkspaceId;
  readonly onOpenGroup?: (workspace: WorkspaceId, group: GroupId) => void;
}): HTMLElement | null {
  if (row.groups.length === 0) return null;
  const groups = [...row.groups].sort((a, b) => a.name.localeCompare(b.name));
  const wrap = el("div", { className: "pt-sheet-rows" });
  wrap.appendChild(RowHeading("Groups"));
  wrap.appendChild(
    RowList({
      children: groups.map((g) => {
        const at = g.managedBy.kind === "workspace" ? g.managedBy.workspace : piWorkspace;
        return ValueRow({
          label: g.name,
          data: { "data-things-person-group-row": g.group },
          onChoose: at && onOpenGroup ? () => onOpenGroup(at, g.group) : undefined,
        });
      }),
    })
  );
  return wrap;
}

export function PersonActs({
  row,
  signIns,
  canManage = false,
  onEndSignIns,
  onRemovePerson,
  onHideParty,
  isHidden = false,
  mount,
}: Pick<PersonManageProps, "row" | "signIns" | "canManage" | "onEndSignIns" | "onRemovePerson" | "onHideParty" | "isHidden" | "mount">): HTMLElement {
  const wrap = el("div", { className: "pt-sheet-rows" });
  const manage = !row.owner && canManage;

  const actions: HTMLLIElement[] = [];
  if (row.local !== undefined && !row.owner && canManage) {
    actions.push(ValueRow({ label: "Membership", value: row.local ? "Added here" : "From above" }));
  }
  if (signIns) {
    actions.push(ValueRow({
      label: "Sign-ins",
      value: `${signIns.count === 1 ? "1 sign-in" : `${signIns.count} sign-ins`} · last used ${formatShortTime(signIns.lastUsedAt)}`,
      data: { "data-things-person-sign-ins": String(signIns.count) },
    }));
  }

  if (manage && signIns && onEndSignIns) {
    actions.push(
      ActionRow({
        label: "End sign-ins…",
        data: { "data-things-person-end": row.person },
        onChoose: () => {
          openConfirmSheet({
            title: `End ${row.name}'s sign-ins?`,
            text: `Every device signed in as ${row.name} is signed out at once. They stay in this PiG Roam and can sign in again through an invite link.`,
            act: "End sign-ins",
            danger: true,
            mount,
            data: { "data-things-end-sign-ins": row.person },
            onClose: () => {},
            onConfirm: () => onEndSignIns(row.person),
          });
        },
      })
    );
  }

  if (manage && onHideParty) {
    actions.push(
      ActionRow({
        label: isHidden ? "Show in this place" : "Hide in this place",
        data: { "data-things-person-hide": row.person },
        onChoose: () => void onHideParty(row.person, Boolean(isHidden)),
      })
    );
  }

  if (manage && onRemovePerson && row.local !== false) {
    actions.push(
      ActionRow({
        label: row.local ? "Remove from this place…" : "Remove from this PiG Roam…",
        danger: true,
        data: { "data-things-person-remove": row.person },
        onChoose: () => {
          openConfirmSheet({
            title: `Remove ${row.name} from ${row.local ? "this place" : "this PiG Roam"}?`,
            text: row.local
              ? "Removes their direct membership here. They may still have access through a group or a parent place."
              : `${row.name}'s roles and group memberships go, their open invite links are revoked and their sign-ins end.`,
            act: "Remove",
            danger: true,
            mount,
            data: { "data-things-remove-person": row.person },
            onClose: () => {},
            onConfirm: () => onRemovePerson(row.person),
          });
        },
      })
    );
  }

  wrap.appendChild(RowList({ children: actions }));
  if (row.owner) wrap.appendChild(RowNote({ text: "Owners can't be removed or signed out here." }));
  return wrap;
}

export function PersonManageRows(props: PersonManageProps & { piWorkspace?: WorkspaceId }): HTMLElement {
  const wrap = el("div", { className: "pt-sheet-rows", data: { "data-things-person-manage": props.row.person } });
  if (props.row.local === undefined || props.row.roles.length) {
    wrap.appendChild(RowHeading("Roles"));
    wrap.appendChild(PersonRoles(props));
  }
  const groups = PersonGroups({
    row: props.row,
    piWorkspace: props.piWorkspace,
    onOpenGroup: props.onOpenGroup,
  });
  if (groups) wrap.appendChild(groups);
  wrap.appendChild(PersonActs(props));
  return wrap;
}

export function AllPeopleRow({
  rows,
  signIns = new Map(),
  piWorkspace,
  canManage = false,
  onRemoveRole,
  onOpenGroup,
  onEndSignIns,
  onRemovePerson,
  mount,
}: {
  readonly rows: readonly PiPersonRow[];
  readonly signIns?: ReadonlyMap<PersonId, PersonSignIns>;
  readonly piWorkspace?: WorkspaceId;
  readonly canManage?: boolean;
  readonly onRemoveRole?: (person: PersonId, role: PersonRoleRow) => Promise<unknown> | void;
  readonly onOpenGroup?: (workspace: WorkspaceId, group: GroupId) => void;
  readonly onEndSignIns?: (person: PersonId) => Promise<unknown> | void;
  readonly onRemovePerson?: (person: PersonId) => Promise<unknown> | void;
  readonly onHideParty?: (person: PersonId, shown: boolean) => Promise<unknown> | void;
  readonly isHidden?: boolean;
  readonly mount?: HTMLElement;
}): HTMLLIElement {
  return ValueRow({
    icon: "👤",
    label: "All people",
    value: String(rows.length),
    data: { "data-things-all-people-open": "" },
    onChoose: () => {
      openAllPeopleSheet({
        rows,
        signIns,
        piWorkspace,
        canManage,
        onRemoveRole,
        onOpenGroup,
        onEndSignIns,
        onRemovePerson,
        mount,
        onClose: () => {},
      });
    },
  });
}

export function openAllPeopleSheet({
  rows,
  signIns = new Map(),
  piWorkspace,
  canManage = false,
  onRemoveRole,
  onOpenGroup,
  onEndSignIns,
  onRemovePerson,
  mount,
  onClose,
}: {
  readonly rows: readonly PiPersonRow[];
  readonly signIns?: ReadonlyMap<PersonId, PersonSignIns>;
  readonly piWorkspace?: WorkspaceId;
  readonly canManage?: boolean;
  readonly onRemoveRole?: (person: PersonId, role: PersonRoleRow) => Promise<unknown> | void;
  readonly onOpenGroup?: (workspace: WorkspaceId, group: GroupId) => void;
  readonly onEndSignIns?: (person: PersonId) => Promise<unknown> | void;
  readonly onRemovePerson?: (person: PersonId) => Promise<unknown> | void;
  readonly mount?: HTMLElement;
  readonly onClose: () => void;
}): SheetHandle {
  const sorted = [...rows].sort(compareNames);
  const children: Node[] = [RowNote({ text: "People visible in this place" })];
  if (sorted.length === 0) {
    children.push(RowNote({ text: "No people to show here." }));
  } else {
    children.push(
      RowList({
        data: { "data-things-all-people": "" },
        children: sorted.map((each) => {
          const si = signIns.get(each.person);
          const first = each.roles[0];
          const rolesSummary = each.owner
            ? "Owner"
            : !first
              ? "Member"
              : each.roles.length === 1
                ? `${rungLabel(first.role)} in ${first.place}`
                : `${rungLabel(first.role)} in ${first.place} · +${each.roles.length - 1}`;
          const signSummary = si ? (si.count === 1 ? "1 sign-in" : `${si.count} sign-ins`) : "";
          return ValueRow({
            icon: makeAvatar(each.name, "person"),
            label: renderLines(each.name, signSummary ? `${rolesSummary} · ${signSummary}` : rolesSummary),
            data: { "data-things-all-person": each.person },
            onChoose: () => {
              openRowSheet({
                icon: makeAvatar(each.name, "person"),
                title: each.name,
                line: each.owner ? "Person · Owner" : "Person · Member",
                mount,
                onClose: () => {},
                body: () =>
                  PersonManageRows({
                    row: each,
                    signIns: si,
                    piWorkspace,
                    canManage,
                    onRemoveRole: onRemoveRole ? (role) => onRemoveRole(each.person, role) : undefined,
                    onOpenGroup,
                    onEndSignIns,
                    onRemovePerson,
                    mount,
                  }),
              });
            },
          });
        }),
      })
    );
  }
  return openSheetFrame({ title: "All people", onClose, mount, children });
}

export function AllGroupsRow({
  rows,
  piWorkspace,
  onOpenGroup,
  mount,
}: {
  readonly rows: readonly PiGroupRow[];
  readonly piWorkspace: WorkspaceId;
  readonly onOpenGroup?: (workspace: WorkspaceId, group: GroupId) => void;
  readonly mount?: HTMLElement;
}): HTMLLIElement {
  return ValueRow({
    icon: "👥",
    label: "All groups",
    value: String(rows.length),
    data: { "data-things-all-groups-open": "" },
    onChoose: () => {
      const sorted = [...rows].sort((a, b) => a.name.localeCompare(b.name));
      const children: Node[] = [RowNote({ text: "Groups visible in this place" })];
      if (sorted.length === 0) {
        children.push(RowNote({ text: "No groups yet. A place's Share makes one." }));
      } else {
        children.push(
          RowList({
            data: { "data-things-all-groups": "" },
            children: sorted.map((g) => {
              const at = g.managedBy.kind === "workspace" ? g.managedBy.workspace : piWorkspace;
              const manager = g.managedBy.kind === "workspace" ? g.place : "the owners";
              return ValueRow({
                icon: "👥",
                label: g.name,
                value: manager,
                data: { "data-things-all-group": g.group },
                onChoose: onOpenGroup ? () => onOpenGroup(at, g.group) : undefined,
              });
            }),
          })
        );
      }
      openSheetFrame({ title: "All groups", onClose: () => {}, mount, children: [el("div", { className: "pt-sheet-rows", data: { "data-things-groups-sheet": "" } }, ...children)] });
    },
  });
}

export function AllLinksRow({
  rows,
  canRevoke = false,
  onRevoke,
  mount,
}: {
  readonly rows: readonly PiLinkRow[];
  readonly canRevoke?: boolean;
  readonly onRevoke?: (opts: { invite: string; removePeople: boolean }) => Promise<unknown> | void;
  readonly mount?: HTMLElement;
}): HTMLLIElement {
  return ValueRow({
    icon: "🔗",
    label: "All invite links",
    value: String(rows.length),
    data: { "data-things-all-links-open": "" },
    onChoose: () => {
      const grouped = new Map<WorkspaceId, { place: string; links: PiLinkRow[] }>();
      for (const r of rows) {
        const entry = grouped.get(r.workspace) || { place: r.place, links: [] };
        entry.links.push(r);
        grouped.set(r.workspace, entry);
      }
      const places = Array.from(grouped.entries())
        .map(([workspace, val]) => ({
          workspace,
          place: val.place,
          links: val.links.sort((a, b) => a.link.expiresAt - b.link.expiresAt || a.invite.localeCompare(b.invite)),
        }))
        .sort((a, b) => a.place.localeCompare(b.place));

      const children: Node[] = [RowNote({ text: "Open invite links by place" })];
      if (places.length === 0) {
        children.push(RowNote({ text: "No open invite links." }));
      } else {
        for (const p of places) {
          const sec = el("div", { className: "pt-sheet-rows", data: { "data-things-all-links-place": p.workspace } });
          sec.appendChild(RowHeading(p.place));
          sec.appendChild(
            RowList({
              children: p.links.map((each) =>
                LinkRowView({
                  link: each.link,
                  onOpen: () =>
                    openLinkSheet({
                      link: each.link,
                      canRevoke,
                      onRevoke,
                      mount,
                      onClose: () => {},
                    }),
                })
              ),
            })
          );
          children.push(sec);
        }
      }
      openSheetFrame({ title: "All invite links", onClose: () => {}, mount, children });
    },
  });
}
