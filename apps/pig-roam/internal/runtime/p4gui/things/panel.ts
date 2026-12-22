// Pure TypeScript panel wiring for @pig-roam/gui-things (zero @pig-roam/app/v1/web import so tests run standalone).
import {
  type LinkRow,
  type ManagedRow,
  type Offer,
  type PiGroupRow,
  type PiLinkRow,
  type PiPersonRow,
  type ShareRow,
  el,
  makeErrorLine,
  setErrorLine,
} from "./types.ts";
import { RowHeading, RowList, RowNote, ValueRow, ActionRow, InputRow } from "./rows.ts";
import { TitleRow, WorkspaceTitle } from "./title-row.ts";
import { openPickSheet, PickerShell } from "./picker-shell.ts";
import { PrivateChoice, PrivateSwitch, WhyDisclosure } from "./privacy-share.ts";
import { LinkRowView, OffersHold, openCreateInviteSheet, openLinkSheet, openThingRowSheet } from "./sheets-and-links.ts";
import { openConfirmSheet, openRowSheet } from "./row-sheet.ts";
import { AllGroupsRow, AllLinksRow, AllPeopleRow, PersonManageRows, PersonRow } from "./people.ts";
import { HostedViewPart, SettingsUp } from "./boundaries.ts";

function errorMessage(err: unknown): string {
  if (err instanceof Error && err.message) return err.message;
  if (typeof err === "string" && err.trim()) return err;
  return "Action failed.";
}

function isAuthRefusal(err: unknown): boolean {
  const status = typeof (err as any)?.status === "number" ? (err as any).status : 0;
  if (status === 401 || status === 403) return true;
  return /\b(401|403)\b|unauthorized|forbidden|authentication required/i.test(errorMessage(err));
}

export interface ThingsShellLike {
  pluginAssetUrl(pluginName: string, assetPath: string): string;
  apiFetch<T = any>(path: string, opts?: RequestInit): Promise<T>;
}

export function ensureStylesheet(shell: ThingsShellLike): void {
  if (typeof document === "undefined" || !document.head) return;
  const existing = document.querySelector('link[data-pig-roam-gui-things-css="true"]');
  if (existing) return;
  const link = document.createElement("link");
  link.setAttribute("rel", "stylesheet");
  link.setAttribute("data-pig-roam-gui-things-css", "true");
  link.setAttribute("href", shell.pluginAssetUrl("@pig-roam/gui-things", "styles.css"));
  document.head.appendChild(link);
}

interface WhoMayMatrixLine {
  partyKey: string;
  party: ShareRow["party"];
  name: string;
  cells: Array<{ tick: string; local: "none" | "given" | "withheld"; effective: boolean }>;
}

interface WorkspaceChildRow {
  workspace: string;
  kind: string;
  name: string;
  present: boolean;
}

interface ThingsWorkspaceSnapshot {
  workspace: string;
  name: string;
  parent?: string | null;
  parentName?: string | null;
  showsThings: boolean;
  isPrivate: boolean;
  canManage: boolean;
  canHide: boolean;
  canRename: boolean;
  here: ManagedRow[];
  above: ManagedRow[];
  children: WorkspaceChildRow[];
  shareRows: ShareRow[];
  whoMayColumns: string[];
  whoMayLines: WhoMayMatrixLine[];
  links: LinkRow[];
  people: PiPersonRow[];
  groups: PiGroupRow[];
  piLinks: PiLinkRow[];
  offers: Offer[];
  kindTitles: Record<string, string>;
}

export function formatKindLabel(kind: string, kindTitles: Record<string, string> = {}): string {
  const trimmed = String(kind ?? "").trim();
  if (!trimmed) return "Thing";
  const mapped = kindTitles[trimmed];
  if (typeof mapped === "string" && mapped.trim()) return mapped.trim();
  if (trimmed === "p4.coding.coding") return "Coding";
  if (trimmed === "p4.coding.project") return "Project";
  if (trimmed === "p4.things.plain") return "Place";
  const tail = trimmed.split(".").filter(Boolean).pop() ?? trimmed;
  const words = tail.replace(/[-_]+/g, " ").trim();
  if (!words) return "Thing";
  return words[0].toUpperCase() + words.slice(1);
}

function normalizeManagedRows(raw: any[], fromFallback: string | null): ManagedRow[] {
  if (!Array.isArray(raw)) return [];
  return raw.map((r) => ({
    thing: String(r.thing ?? r.id ?? ""),
    kind: String(r.kind ?? "thing"),
    name: String(r.name ?? r.title ?? r.id ?? "Untitled"),
    from: r.from !== undefined ? (r.from === null ? null : String(r.from)) : fromFallback,
    fixed: Boolean(r.fixed),
    hidden: Boolean(r.hidden),
    letIn: r.letIn !== undefined ? Boolean(r.letIn) : true,
    override: Boolean(r.override),
  }));
}

async function fetchWorkspaceSnapshot(shell: ThingsShellLike, workspaceId = ""): Promise<ThingsWorkspaceSnapshot> {
  const qs = workspaceId ? `?workspace=${encodeURIComponent(workspaceId)}` : "";
  const rethrowAuthOrMissing = (err: unknown): never => {
    throw err;
  };
  const optionalFetch = async (path: string): Promise<any> => {
    try {
      return await shell.apiFetch<any>(path);
    } catch (err: any) {
      const status = typeof err?.status === "number" ? err.status : 0;
      if (status === 401 || status === 403) return rethrowAuthOrMissing(err);
      return {};
    }
  };
  const [managed, whoMay, peopleSnap, invitesSnap, wsSnap] = await Promise.all([
    shell.apiFetch<any>(`/api/things/managed${qs}`),
    optionalFetch(`/api/things/who-may${qs}`),
    optionalFetch(`/api/things/people${qs}`),
    optionalFetch(`/api/things/invites${qs}`),
    optionalFetch(`/api/things/workspaces${qs}`),
  ]);

  const ws = String(managed?.workspace ?? wsSnap?.info?.workspace ?? peopleSnap?.workspace ?? workspaceId ?? "pi");
  const name = String(managed?.name ?? wsSnap?.info?.name ?? peopleSnap?.name ?? "This PiG Roam");
  const here = normalizeManagedRows(managed?.here, null);
  const above = normalizeManagedRows(managed?.above, managed?.parent ?? "above");

  const whoMayColumns: string[] = Array.isArray(whoMay?.columns)
    ? whoMay.columns.map((c: any) => String(c?.tick ?? c ?? "")).filter(Boolean)
    : [];
  const whoMayLines: WhoMayMatrixLine[] = Array.isArray(whoMay?.lines)
    ? whoMay.lines.map((ln: any) => ({
        partyKey: String(ln.partyKey ?? ln.name ?? ""),
        party: ln.party ?? { kind: "person", person: String(ln.partyKey ?? "") },
        name: String(ln.name ?? ln.partyKey ?? "Unknown"),
        cells: Array.isArray(ln.cells)
          ? ln.cells.map((c: any) => ({
              tick: String(c.tick ?? ""),
              local: (c.local === "given" || c.local === "withheld" ? c.local : "none") as "none" | "given" | "withheld",
              effective: Boolean(c.effective),
            }))
          : [],
      }))
    : [];

  const shareRows: ShareRow[] = Array.isArray(whoMay?.rows)
    ? whoMay.rows.map((r: any) => ({
        partyKey: String(r.partyKey ?? r.key ?? r.name ?? ""),
        party: r.party ?? { kind: "person", person: String(r.partyKey ?? r.name ?? "") },
        name: String(r.name ?? r.partyKey ?? "Unknown"),
        role: (r.role ?? "viewer") as ShareRow["role"],
        set: (r.set ?? r.role ?? "viewer") as ShareRow["set"],
        from: r.from ?? null,
        by: r.by ?? { kind: "system", reason: "owner" },
        inherited: Boolean(r.inherited ?? (r.from !== null && r.from !== undefined)),
        isOwner: Boolean(r.owner ?? r.isOwner),
      }))
    : whoMayLines.map((ln) => {
        const effCount = ln.cells.filter((c) => c.effective).length;
        const derivedRole: ShareRow["role"] =
          effCount === 0 ? "none" : effCount >= whoMayColumns.length && whoMayColumns.length > 0 ? "admin" : "editor";
        return {
          partyKey: ln.partyKey,
          party: ln.party,
          name: ln.name,
          role: derivedRole,
          set: derivedRole,
          from: null,
          by: { kind: "system", reason: "owner" },
          inherited: false,
          isOwner: false,
        };
      });

  const linksRaw = Array.isArray(invitesSnap?.invites)
    ? invitesSnap.invites
    : Array.isArray(invitesSnap)
      ? invitesSnap
      : [];
  const links: LinkRow[] = linksRaw.map((inv: any) => ({
    invite: String(inv.id ?? inv.invite ?? ""),
    note: inv.note ? String(inv.note) : undefined,
    target: inv.target?.name ? { name: String(inv.target.name) } : null,
    role: (inv.role === "member" ? "editor" : inv.role === "guest" ? "viewer" : (inv.role ?? "viewer")) as LinkRow["role"],
    uses: inv.uses === "unlimited" || inv.several === true ? "unlimited" : Number(inv.maxUses ?? inv.uses ?? 1),
    used: Number(inv.used ?? (inv.redeemedBy ? 1 : 0)),
    expiresAt: Number(inv.expiresAt ?? Date.now() + 86400000),
    by: inv.by && typeof inv.by === "object" ? inv.by : { kind: "system", reason: "owner" },
    group: inv.group && typeof inv.group === "object" && inv.group.name ? { group: inv.group.group, name: String(inv.group.name) } : null,
    people: Array.isArray(inv.people) ? inv.people : [],
  }));

  const peopleRaw = Array.isArray(peopleSnap?.people)
    ? peopleSnap.people
    : Array.isArray(peopleSnap?.allPeople)
      ? peopleSnap.allPeople
      : [];
  const people: PiPersonRow[] = peopleRaw.map((p: any) => ({
    person: String(p.person ?? p.id ?? ""),
    name: String(p.name ?? p.person ?? p.id ?? "Unknown"),
    owner: Boolean(p.owner),
    roles: Array.isArray(p.roles) ? p.roles : [],
    groups: Array.isArray(p.groups) ? p.groups : [],
  }));

  const groupsRaw = Array.isArray(peopleSnap?.groups)
    ? peopleSnap.groups
    : Array.isArray(managed?.groups)
      ? managed.groups
      : [];
  const groups: PiGroupRow[] = groupsRaw.map((g: any) => ({
    group: String(g.group ?? g.id ?? ""),
    name: String(g.name ?? g.group ?? "Group"),
    place: String(g.place ?? name),
    managedBy: g.managedBy ?? { kind: "workspace", workspace: ws },
  }));

  const piLinks: PiLinkRow[] = links.map((link) => ({
    invite: link.invite,
    workspace: ws,
    place: name,
    link,
  }));

  const children: WorkspaceChildRow[] = Array.isArray(wsSnap?.children)
    ? wsSnap.children.map((ch: any) => ({
        workspace: String(ch.workspace ?? ""),
        kind: String(ch.kind ?? "workspace"),
        name: String(ch.name ?? ch.workspace ?? "Place"),
        present: ch.present !== false,
      })).filter((ch: WorkspaceChildRow) => Boolean(ch.workspace))
    : [];

  let offers: Offer[] = Array.isArray(managed?.offers)
    ? managed.offers.map((o: any) => ({
        kind: String(o.kind ?? "thing"),
        title: String(o.title ?? o.kind ?? "Thing"),
        overriding: Boolean(o.overriding),
        section: o.section,
      }))
    : [];

  const kindsMap = wsSnap?.kinds && typeof wsSnap.kinds === "object" ? wsSnap.kinds : {};
  const wsKindsMap = wsSnap?.workspaceKinds && typeof wsSnap.workspaceKinds === "object" ? wsSnap.workspaceKinds : {};
  const kindTitles: Record<string, string> = {};
  for (const map of [kindsMap, wsKindsMap]) {
    for (const [k, meta] of Object.entries(map as Record<string, any>)) {
      const t = meta?.title ?? meta?.Title;
      if (typeof t === "string" && t.trim()) {
        kindTitles[k] = t.trim();
      }
    }
  }

  if (offers.length === 0 && Array.isArray(wsSnap?.makes)) {
    offers = wsSnap.makes.map((k: any) => {
      const kind = String(k ?? "");
      const isPlace = Boolean(wsKindsMap[kind]);
      const meta = isPlace ? wsKindsMap[kind] : kindsMap[kind];
      const title = String(meta?.title ?? meta?.Title ?? (kind.split(".").pop() || kind));
      return {
        kind,
        title,
        overriding: false,
        section: isPlace ? "places" : "things",
      } as Offer;
    }).filter((o: Offer) => Boolean(o.kind));
  }

  const parent = managed?.parent ?? wsSnap?.info?.parent ?? null;
  const parentName = managed?.parentName ?? (parent ? "Parent" : null);

  return {
    workspace: ws,
    name,
    parent,
    parentName,
    showsThings: managed?.showsThings !== undefined ? Boolean(managed.showsThings) : true,
    isPrivate: Boolean(peopleSnap?.showsPeople === false),
    canManage: Boolean(managed?.canManage ?? true),
    canHide: Boolean(managed?.canHide ?? true),
    canRename: Boolean((managed?.canManage ?? true) && parent),
    here,
    above,
    children,
    shareRows,
    whoMayColumns,
    whoMayLines,
    links,
    people,
    groups,
    piLinks,
    offers,
    kindTitles,
  };
}

export function mountThingsPanel(elRoot: HTMLElement, shell: ThingsShellLike): () => void {
  ensureStylesheet(shell);
  let disposed = false;
  let workspaceId = "";
  let settingsShown = false;
  let makePrivateDraft = false;

  const root = el("div", { className: "pt-root", data: { "data-pig-roam-gui-things": "" } });
  const errLine = makeErrorLine();
  const body = el("div", { className: "pt-sheet-rows" });
  root.appendChild(errLine);
  root.appendChild(body);
  elRoot.replaceChildren(root);

  const paintDenied = (msg: string) => {
    setErrorLine(errLine, msg);
    body.replaceChildren(
      HostedViewPart({
        target: { kind: "workspace", workspace: workspaceId || "pi" },
        view: "things-settings",
        offeredViews: [],
        status: "denied",
      })!
    );
  };

  const loadAndRender = async () => {
    setErrorLine(errLine);
    try {
      const snap = await fetchWorkspaceSnapshot(shell, workspaceId);
      if (disposed) return;
      renderSnapshot(snap);
    } catch (err) {
      if (disposed) return;
      paintDenied(errorMessage(err));
    }
  };

  const renderSnapshot = (snap: ThingsWorkspaceSnapshot) => {
    const sections: Node[] = [];

    const up = SettingsUp({
      to: snap.parent,
      placeName: snap.parentName || "Parent",
      present: Boolean(snap.parent),
      onOpenSettings: (nextWs) => {
        workspaceId = nextWs;
        void loadAndRender();
      },
    });
    if (up) sections.push(up);

    const openCreateOfferSheet = (snap: ThingsWorkspaceSnapshot, offer: Offer, initialPrivate: boolean) => {
      let itemName = offer.title;
      let isPriv = initialPrivate;
      let pending = false;
      openRowSheet({
        icon: offer.section === "places" ? "📁" : "◆",
        title: `New ${offer.title}`,
        line: `In ${snap.name}`,
        data: { "data-things-create-sheet": offer.kind },
        onClose: () => {},
        body: ({ close, setError }) => {
          const formWrap = el("div", { className: "pt-sheet-rows" });
          const submitCreate = async () => {
            if (pending) return;
            const trimmed = itemName.trim();
            if (!trimmed) {
              setError("Name is required.");
              return;
            }
            pending = true;
            createBtn.disabled = true;
            setError();
            const without = isPriv ? { everyone: "all", agents: "all" } : undefined;
            try {
              if (offer.section === "places") {
                await shell.apiFetch("/api/things/workspaces", {
                  method: "POST",
                  body: JSON.stringify({ parent: snap.workspace, kind: offer.kind, name: trimmed, without }),
                });
              } else {
                await shell.apiFetch("/api/things/workspaces/make-thing", {
                  method: "POST",
                  body: JSON.stringify({ workspace: snap.workspace, kind: offer.kind, name: trimmed, without }),
                });
              }
              close();
              void loadAndRender();
            } catch (err) {
              createBtn.disabled = false;
              setError(err instanceof Error ? err.message : String(err));
            } finally {
              pending = false;
            }
          };
          const createBtn = el("button", {
            className: "pt-btn pt-btn-primary",
            type: "button",
            text: "Create",
            data: { "data-things-create-submit": offer.kind },
          });
          createBtn.addEventListener("click", () => void submitCreate());
          formWrap.appendChild(
            RowList({
              children: [
                InputRow({
                  label: "Name",
                  value: itemName,
                  placeholder: offer.title,
                  data: { "data-things-create-name": offer.kind },
                  onChange: (next) => {
                    itemName = next;
                  },
                  onSubmit: () => void submitCreate(),
                }),
                PrivateChoice({
                  checked: isPriv,
                  onChange: (next) => {
                    isPriv = next;
                  },
                }),
              ],
            })
          );
          formWrap.appendChild(el("div", { className: "pt-sheet-buttons" }, createBtn));
          return formWrap;
        },
      });
    };

    const picker = PickerShell({
      triggerLabel: "+ New",
      title: `New in ${snap.name}`,
      data: { "data-things-new-picker": "" },
      content: (close) => {
        const wrap = el("div", { className: "pt-sheet-rows" });
        wrap.appendChild(
          RowList({
            children: [
              PrivateChoice({
                checked: makePrivateDraft,
                onChange: (next) => {
                  makePrivateDraft = next;
                },
              }),
            ],
          })
        );
        wrap.appendChild(
          OffersHold({
            offers: snap.offers,
            onPick: (offer) => {
              close();
              openCreateOfferSheet(snap, offer, makePrivateDraft);
            },
          })
        );
        return wrap;
      },
    });

    sections.push(
      TitleRow({
        mark: "◆",
        title: WorkspaceTitle({
          name: snap.name,
          isRoot: !snap.parent,
          canRename: snap.canRename,
          onRename: async (nextName) => {
            await shell.apiFetch("/api/things/workspaces", {
              method: "PATCH",
              body: JSON.stringify({ parent: snap.parent, workspace: snap.workspace, name: nextName }),
            });
            void loadAndRender();
          },
        }),
        actions: [picker],
        gear: {
          label: `Settings of ${snap.name}`,
          shown: settingsShown,
          onToggle: () => {
            settingsShown = !settingsShown;
            renderSnapshot(snap);
          },
          data: { "data-things-settings-toggle": "" },
        },
      })
    );

    const openMoveThingSheet = (snap: ThingsWorkspaceSnapshot, row: ManagedRow) => {
      const choices: Array<{ key: string; label: string; current: boolean }> = [];
      if (snap.parent) {
        choices.push({ key: snap.parent, label: snap.parentName || snap.parent, current: false });
      }
      for (const ch of snap.children) {
        if (ch.workspace !== snap.workspace) {
          choices.push({ key: ch.workspace, label: ch.name, current: false });
        }
      }
      if (choices.length === 0) {
        openRowSheet({
          icon: "↗",
          title: `Move ${row.name}`,
          line: "No destination place available",
          note: "Create another place first to move this item.",
          data: { "data-things-move-empty": row.thing },
          onClose: () => {},
          body: () => RowNote({ text: "No other places are available under this workspace." }),
        });
        return;
      }
      openPickSheet({
        title: `Move “${row.name}” to…`,
        data: `move-thing-${row.thing}`,
        choices,
        onPick: async (targetWs) => {
          try {
            await shell.apiFetch("/api/things/workspaces/link-thing", {
              method: "POST",
              body: JSON.stringify({ workspace: targetWs, thing: row.thing }),
            });
            await shell.apiFetch("/api/things/workspaces/unlink-thing", {
              method: "POST",
              body: JSON.stringify({ workspace: snap.workspace, thing: row.thing }),
            });
            void loadAndRender();
          } catch (err) {
            setErrorLine(errLine, err instanceof Error ? err.message : String(err));
          }
        },
        onClose: () => {},
      });
    };

    sections.push(RowHeading("Here"));
    if (snap.here.length === 0) {
      sections.push(RowNote({ text: "No things here yet." }));
    } else {
      sections.push(
        RowList({
          data: { "data-things-here": String(snap.here.length) },
          children: snap.here.map((row) =>
            ValueRow({
              icon: row.fixed ? "🔒" : "◆",
              label: row.name,
              value: formatKindLabel(row.kind, snap.kindTitles),
              data: { "data-things-row": row.thing },
              onChoose: () =>
                openThingRowSheet({
                  row,
                  from: snap.name,
                  canRename: snap.canManage,
                  canMove: snap.canManage && !row.fixed,
                  onRename: async (target, nextName) => {
                    await shell.apiFetch("/api/things/workspaces/thing", {
                      method: "PATCH",
                      body: JSON.stringify({ workspace: snap.workspace, thing: target.thing, name: nextName }),
                    });
                    void loadAndRender();
                  },
                  onMove: (target) => openMoveThingSheet(snap, target),
                  onDelete: async (target) => {
                    await shell.apiFetch("/api/things/workspaces/unlink-thing", {
                      method: "POST",
                      body: JSON.stringify({ workspace: snap.workspace, thing: target.thing }),
                    });
                    void loadAndRender();
                  },
                  onClose: () => {},
                }),
            })
          ),
        })
      );
    }

    if (snap.children.length > 0) {
      sections.push(RowHeading("Places"));
      sections.push(
        RowList({
          data: { "data-things-children": String(snap.children.length) },
          children: snap.children.map((ch) =>
            ValueRow({
              icon: "📁",
              label: ch.name,
              value: formatKindLabel(ch.kind, snap.kindTitles),
              data: { "data-things-child": ch.workspace },
              onChoose: () => {
                workspaceId = ch.workspace;
                settingsShown = false;
                void loadAndRender();
              },
            })
          ),
        })
      );
    }

    if (snap.above.length > 0) {
      sections.push(RowHeading("Inherited"));
      sections.push(
        RowList({
          data: { "data-things-above": String(snap.above.length) },
          children: snap.above.map((row) =>
            ValueRow({
              icon: "◇",
              label: row.name,
              value: row.hidden ? "Disabled" : formatKindLabel(row.kind, snap.kindTitles),
              data: { "data-things-row-above": row.thing },
              onChoose: () =>
                openThingRowSheet({
                  row,
                  from: snap.parentName || "above",
                  canHide: snap.canHide,
                  onHide: async (target, shown) => {
                    await shell.apiFetch("/api/things/managed", {
                      method: "PATCH",
                      body: JSON.stringify({ workspace: snap.workspace, thingId: target.thing, shown }),
                    });
                    void loadAndRender();
                  },
                  onClose: () => {},
                }),
            })
          ),
        })
      );
    }

    sections.push(RowHeading("Share & Privacy"));
    const priv = PrivateSwitch({
      isRoot: !snap.parent,
      isPrivate: snap.isPrivate,
      rows: snap.shareRows,
      onSetPrivate: async (next) => {
        await shell.apiFetch("/api/things/people", {
          method: "PATCH",
          body: JSON.stringify({ workspace: snap.workspace, showsPeople: !next }),
        });
        void loadAndRender();
      },
    });
    if (priv) sections.push(priv);

    const openShareRowSheet = (sr: ShareRow) => {
      const line = snap.whoMayLines.find((ln) => ln.partyKey === sr.partyKey);
      openRowSheet({
        icon: "◈",
        title: sr.name,
        line: `Access in ${snap.name}`,
        data: { "data-things-share-sheet": sr.partyKey },
        onClose: () => {},
        body: ({ close, setError }) => {
          const safeAction = (fn: () => Promise<void>) => {
            setError(null);
            void fn().catch((err: unknown) => {
              setError(errorMessage(err));
            });
          };
          const rows: HTMLLIElement[] = [];
          if (line && line.cells.length > 0 && snap.canManage) {
            for (const cell of line.cells) {
              const nextValue = cell.local === "given" ? "withheld" : cell.local === "withheld" ? "none" : "given";
              rows.push(
                ValueRow({
                  label: cell.tick,
                  value: cell.effective ? `${cell.local} (on)` : `${cell.local} (off)`,
                  data: { "data-things-tick-row": cell.tick },
                  onChoose: () =>
                    safeAction(async () => {
                      await shell.apiFetch("/api/things/who-may", {
                        method: "PUT",
                        body: JSON.stringify({
                          workspace: snap.workspace,
                          thing: snap.workspace,
                          party: sr.party,
                          tick: cell.tick,
                          value: nextValue,
                        }),
                      });
                      close();
                      void loadAndRender();
                    }),
                })
              );
            }
          }
          if (snap.canManage) {
            rows.push(
              ActionRow({
                label: "Hide in this place",
                data: { "data-things-share-hide": sr.partyKey },
                onChoose: () =>
                  safeAction(async () => {
                    await shell.apiFetch("/api/things/people", {
                      method: "PATCH",
                      body: JSON.stringify({ workspace: snap.workspace, hideParty: sr.party, shown: false }),
                    });
                    close();
                    void loadAndRender();
                  }),
              })
            );
            rows.push(
              ActionRow({
                label: "Show in this place",
                data: { "data-things-share-show": sr.partyKey },
                onChoose: () =>
                  safeAction(async () => {
                    await shell.apiFetch("/api/things/people", {
                      method: "PATCH",
                      body: JSON.stringify({ workspace: snap.workspace, hideParty: sr.party, shown: true }),
                    });
                    close();
                    void loadAndRender();
                  }),
              })
            );
          }
          return RowList({ children: rows });
        },
      });
    };

    if (snap.shareRows.length > 0) {
      sections.push(
        RowList({
          children: snap.shareRows.map((sr) =>
            ValueRow({
              label: sr.name,
              value: sr.role,
              data: { "data-things-share-row": sr.partyKey },
              onChoose: snap.canManage ? () => openShareRowSheet(sr) : undefined,
              control: WhyDisclosure({ row: sr, placeName: snap.parentName || undefined }),
            })
          ),
        })
      );
    }

    if (snap.canManage) {
      const inviteBtn = el("button", {
        className: "pt-btn",
        type: "button",
        text: "+ New invite link",
        data: { "data-things-invite-new": "" },
      });
      inviteBtn.addEventListener("click", () => {
        openCreateInviteSheet({
          placeName: snap.name,
          onCreate: async ({ role, uses, note }) => {
            const res = await shell.apiFetch<any>("/api/things/invites", {
              method: "POST",
              body: JSON.stringify({
                workspace: snap.workspace,
                role,
                uses,
                note,
              }),
            });
            void loadAndRender();
            return { url: String(res?.url ?? ""), note: res?.note ? String(res.note) : undefined };
          },
          onClose: () => {},
        });
      });
      sections.push(el("div", { className: "pt-bar" }, inviteBtn));
    }

    if (snap.links.length > 0) {
      sections.push(RowHeading("Open invite links"));
      sections.push(
        RowList({
          children: snap.links.map((lk) =>
            LinkRowView({
              link: lk,
              onOpen: () =>
                openLinkSheet({
                  link: lk,
                  canRevoke: snap.canManage,
                  onRevoke: async ({ invite }) => {
                    await shell.apiFetch(`/api/things/invites/${encodeURIComponent(invite)}`, { method: "DELETE" });
                    void loadAndRender();
                  },
                  onClose: () => {},
                }),
            })
          ),
        })
      );
    }

    const removeRoleForPerson = async (personId: string, role: { workspace: string; thing: { thing: string } | null }) => {
      if (role.thing?.thing) {
        await shell.apiFetch("/api/things/who-may", {
          method: "PUT",
          body: JSON.stringify({
            workspace: role.workspace,
            thing: role.thing.thing,
            party: { kind: "person", person: personId },
            tick: "read",
            value: "none",
          }),
        });
      } else {
        await shell.apiFetch("/api/things/people", {
          method: "POST",
          body: JSON.stringify({
            workspace: role.workspace,
            action: "takeOut",
            party: { kind: "person", person: personId },
          }),
        });
      }
      void loadAndRender();
    };

    const endPersonSignIns = async (personId: string) => {
      await shell.apiFetch("/api/roam/people/end-sign-ins", {
        method: "POST",
        body: JSON.stringify({ personId }),
      });
      void loadAndRender();
    };

    const removePersonFromPi = async (personId: string) => {
      await shell.apiFetch("/api/things/people", {
        method: "POST",
        body: JSON.stringify({
          workspace: snap.workspace,
          action: "takeOut",
          party: { kind: "person", person: personId },
        }),
      });
      void loadAndRender();
    };

    const openGroupLocation = (ws: string, groupId: string) => {
      void shell.apiFetch<any>(`/api/things/groups/${encodeURIComponent(groupId)}`)
        .then((res) => {
          const members: any[] = Array.isArray(res?.members) ? res.members : [];
          const groupName = String(res?.group?.name ?? groupId);
          openRowSheet({
            icon: "👥",
            title: groupName,
            line: `Managed in ${ws}`,
            data: { "data-things-group-sheet": groupId },
            onClose: () => {},
            body: ({ close }) => {
              const listItems = members.map((m) =>
                ValueRow({
                  label: String(m?.name ?? m?.person ?? "Member"),
                  value: "Member",
                })
              );
              if (ws && ws !== snap.workspace) {
                listItems.push(
                  ActionRow({
                    label: "Open managing place",
                    onChoose: () => {
                      close();
                      workspaceId = ws;
                      void loadAndRender();
                    },
                  })
                );
              }
              return listItems.length > 0
                ? RowList({ children: listItems })
                : RowNote({ text: "No members in this group yet." });
            },
          });
        })
        .catch((err: unknown) => {
          const msg = errorMessage(err);
          if (isAuthRefusal(err)) {
            paintDenied(msg);
            return;
          }
          openRowSheet({
            icon: "👥",
            title: groupId,
            line: `Managed in ${ws || snap.workspace}`,
            data: { "data-things-group-sheet": groupId },
            onClose: () => {},
            body: ({ setError }) => {
              setError(msg);
              return RowNote({ text: "Could not load group details." });
            },
          });
        });
    };

    sections.push(RowHeading("This PiG Roam"));
    sections.push(
      RowList({
        children: [
          AllPeopleRow({
            rows: snap.people,
            piWorkspace: snap.workspace,
            canManage: snap.canManage,
            onRemoveRole: removeRoleForPerson,
            onOpenGroup: openGroupLocation,
            onEndSignIns: endPersonSignIns,
            onRemovePerson: removePersonFromPi,
          }),
          AllGroupsRow({
            rows: snap.groups,
            piWorkspace: snap.workspace,
            onOpenGroup: openGroupLocation,
          }),
          AllLinksRow({
            rows: snap.piLinks,
            canRevoke: snap.canManage,
            onRevoke: async ({ invite }) => {
              await shell.apiFetch(`/api/things/invites/${encodeURIComponent(invite)}`, { method: "DELETE" });
              void loadAndRender();
            },
          }),
        ],
      })
    );

    if (snap.people.length > 0) {
      sections.push(
        RowList({
          children: snap.people.slice(0, 5).map((p) =>
            PersonRow({
              person: p.person,
              name: p.name,
              value: p.owner ? "Owner" : `${p.roles.length} roles`,
              onChoose: () =>
                openRowSheet({
                  icon: "👤",
                  title: p.name,
                  line: p.owner ? "Person · Owner" : "Person · Member",
                  data: { "data-things-person-sheet": p.person },
                  onClose: () => {},
                  body: ({ close, setError }) => {
                    const guarded = <A extends any[]>(fn: (...args: A) => Promise<void>) => async (...args: A) => {
                      setError(null);
                      try {
                        await fn(...args);
                      } catch (err) {
                        setError(errorMessage(err));
                      }
                    };
                    return PersonManageRows({
                      row: p,
                      piWorkspace: snap.workspace,
                      canManage: snap.canManage,
                      onRemoveRole: guarded((role) => removeRoleForPerson(p.person, role)),
                      onOpenGroup: (ws, gid) => {
                        close();
                        openGroupLocation(ws, gid);
                      },
                      onEndSignIns: guarded(endPersonSignIns),
                      onRemovePerson: guarded(async (pid) => {
                        await removePersonFromPi(pid);
                        close();
                      }),
                      onHideParty: guarded(async (pid, shown) => {
                        await shell.apiFetch("/api/things/people", {
                          method: "PATCH",
                          body: JSON.stringify({
                            workspace: snap.workspace,
                            hideParty: { kind: "person", person: pid },
                            shown,
                          }),
                        });
                        close();
                        void loadAndRender();
                      }),
                    });
                  },
                }),
            })
          ),
        })
      );
    }

    if (settingsShown) {
      sections.push(RowHeading("Workspace settings"));
      const settingsRows: HTMLLIElement[] = [
        ActionRow({
          label: snap.showsThings ? "Hide inherited things here" : "Show inherited things here",
          disabled: !snap.canManage,
          data: { "data-things-toggle-inherit": "" },
          onChoose: async () => {
            try {
              await shell.apiFetch("/api/things/managed", {
                method: "PATCH",
                body: JSON.stringify({ workspace: snap.workspace, showsThings: !snap.showsThings }),
              });
              void loadAndRender();
            } catch (err) {
              setErrorLine(errLine, err instanceof Error ? err.message : String(err));
            }
          },
        }),
      ];
      if (snap.parent && snap.canManage) {
        settingsRows.push(
          ActionRow({
            label: "Archive this place…",
            danger: true,
            data: { "data-things-archive-place": snap.workspace },
            onChoose: () => {
              openConfirmSheet({
                title: `Archive “${snap.name}”?`,
                text: "Archived places leave the active workspace list.",
                act: "Archive",
                danger: true,
                data: { "data-things-archive-confirm": snap.workspace },
                onClose: () => {},
                onConfirm: async () => {
                  await shell.apiFetch("/api/things/workspaces/archive", {
                    method: "POST",
                    body: JSON.stringify({
                      parent: snap.parent,
                      workspace: snap.workspace,
                      archived: true,
                    }),
                  });
                  workspaceId = snap.parent || "";
                  settingsShown = false;
                  void loadAndRender();
                },
              });
            },
          })
        );
      }
      sections.push(RowList({ data: { "data-things-settings-panel": snap.workspace }, children: settingsRows }));
    }

    body.replaceChildren(...sections);
  };

  void loadAndRender();
  return () => {
    disposed = true;
  };
}
