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
import { PrivateChoice, PrivateSwitch } from "./privacy-share.ts";
import { LinkRowView, OffersHold, openCreateInviteSheet, openLinkSheet, openThingRowSheet } from "./sheets-and-links.ts";
import { openConfirmSheet, openRowSheet } from "./row-sheet.ts";
import { AllGroupsRow, AllLinksRow, AllPeopleRow, PersonManageRows, PersonRow } from "./people.ts";
import { HostedViewPart, PageViewPart, SettingsUp } from "./boundaries.ts";

function errorMessage(err: unknown): string {
  if (err instanceof Error && err.message) return err.message;
  if (typeof err === "string" && err.trim()) return err;
  return "Action failed.";
}

function isAuthRefusal(err: unknown): boolean {
  const status = err && typeof err === "object" && "status" in err ? err.status : 0;
  if (status === 401 || status === 403) return true;
  return /\b(401|403)\b|unauthorized|forbidden|authentication required/i.test(errorMessage(err));
}

export interface ThingsShellLike {
  pluginAssetUrl(pluginName: string, assetPath: string): string;
  apiFetch<T = unknown>(path: string, opts?: RequestInit): Promise<T>;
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

interface WorkspaceParty extends Pick<ShareRow, "partyKey" | "party" | "name"> {
  owner?: boolean;
  local?: boolean;
  leavingIfPrivate?: boolean;
}

interface WorkspacePeople {
  workspace: string;
  canManage: boolean;
  showsPeople: boolean;
  people: WorkspaceParty[] | null;
}

interface WorkspacePath {
  workspace: string;
  name: string;
  parent?: string | null;
  parentName?: string | null;
  children: Array<{ workspace: string; kind: string; name: string; present: boolean; link: boolean }>;
  kindTitles: Record<string, string>;
}

interface ThingsWorkspaceSnapshot extends WorkspacePath {
  present: true;
  showsThings: boolean;
  isPrivate: boolean;
  canManagePeople: boolean;
  canManageTicks: boolean;
  canHide: boolean;
  canRename: boolean;
  canRenameThing: boolean;
  canLink: boolean;
  parentLink: boolean;
  here: ManagedRow[];
  above: ManagedRow[];
  whoMayLines: WhoMayMatrixLine[];
  links: LinkRow[];
  people: PiPersonRow[];
  groups: PiGroupRow[];
  piLinks: PiLinkRow[];
  offers: Offer[];
}

type Place = ThingsWorkspaceSnapshot | (WorkspacePath & { present: false });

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

interface ManagedItem {
  id: string;
  name: string;
  kind: string;
  from?: string;
  fixed?: boolean;
  onlyHere: boolean;
  hidden: boolean;
  letIn: boolean;
}

function normalizeManagedRows(raw: ManagedItem[], fromFallback: string | null): ManagedRow[] {
  return (raw ?? []).map((r) => ({
    thing: r.id,
    kind: r.kind,
    name: r.name,
    from: r.from || fromFallback,
    fixed: r.fixed,
    onlyHere: r.onlyHere === true,
    hidden: r.hidden,
    letIn: r.letIn,
  }));
}

async function fetchWorkspaceSnapshot(shell: ThingsShellLike, workspaceId: string, signal: AbortSignal): Promise<Place> {
  const qs = workspaceId ? `?workspace=${encodeURIComponent(workspaceId)}` : "";
  const get = <T>(name: string) => shell.apiFetch<T>(`/api/things/${name}${qs}`, { signal });
  // A person invited directly into a descendant may traverse its ancestors
  // but cannot read any of their managed things or people.
  type KindInfo = { title?: string; Title?: string };
  const wsSnap = await get<{
    info: { workspace: string; name: string; parent: string; present: boolean };
    children: WorkspacePath["children"];
    parentRename: boolean;
    parentLink: boolean;
    link: boolean;
    rename: boolean;
    makes: string[];
    kinds: Record<string, KindInfo>;
    workspaceKinds: Record<string, KindInfo>;
  }>("workspaces");
  const info = wsSnap.info;
  const children = Array.isArray(wsSnap.children) ? wsSnap.children : [];
  if (info?.present === false) {
    return {
      present: false,
      workspace: info.workspace,
      name: info.name,
      parent: info.parent,
      children,
      kindTitles: {},
    };
  }
  const [managed, whoMay, peopleSnap] = await Promise.all([
    get<Pick<WorkspacePath, "workspace" | "name" | "parent" | "parentName"> & {
      here: ManagedItem[]; above: ManagedItem[]; showsThings: boolean; canHide: boolean;
    }>("managed"),
    get<{ canManage: boolean; lines: WhoMayMatrixLine[] }>("who-may").catch((err) => {
      // Presence alone does not grant access to the workspace's tick matrix.
      if (err?.status === 403) return null;
      throw err;
    }),
    get<WorkspacePeople>("people"),
  ]);
  const canManagePeople = peopleSnap.canManage === true;
  const invitesSnap = canManagePeople ? await get<{
    invites: Array<{ invite: string; role: "guest" | "member"; note: string; expiresAt: number; several: boolean }>;
  }>("invites") : null;
  const ws = String(managed.workspace ?? info?.workspace ?? peopleSnap.workspace ?? workspaceId);
  const name = String(managed.name ?? info?.name ?? "This PiG Roam");
  const here = normalizeManagedRows(managed.here, null);
  const above = normalizeManagedRows(managed.above, managed.parent ?? "above");
  const whoMayLines: WhoMayMatrixLine[] = whoMay?.lines ?? [];

  const links: LinkRow[] = (invitesSnap?.invites ?? []).map((inv) => ({
    invite: inv.invite,
    note: inv.note,
    target: { name },
    role: inv.role,
    uses: inv.several ? "unlimited" : 1,
    expiresAt: inv.expiresAt,
    group: null,
    people: [],
  }));

  const people: PiPersonRow[] = [];
  const groups: PiGroupRow[] = [];
  for (const row of peopleSnap.people ?? []) {
    if (row.party.kind === "person") {
      people.push({
        person: row.party.person, name: row.name, owner: Boolean(row.owner),
        local: row.local === true, roles: [], groups: [],
      });
    } else if (row.party.kind === "group") {
      groups.push({
        group: row.party.group, name: row.name, place: name,
        managedBy: { kind: "workspace", workspace: ws },
      });
    }
  }

  const piLinks: PiLinkRow[] = links.map((link) => ({
    invite: link.invite,
    workspace: ws,
    place: name,
    link,
  }));

  let offers: Offer[] = [];

  const kindsMap = wsSnap?.kinds && typeof wsSnap.kinds === "object" ? wsSnap.kinds : {};
  const wsKindsMap = wsSnap?.workspaceKinds && typeof wsSnap.workspaceKinds === "object" ? wsSnap.workspaceKinds : {};
  const kindTitles: Record<string, string> = {};
  for (const map of [kindsMap, wsKindsMap]) {
    for (const [k, meta] of Object.entries(map)) {
      const t = meta?.title ?? meta?.Title;
      if (typeof t === "string" && t.trim()) {
        kindTitles[k] = t.trim();
      }
    }
  }

  if (Array.isArray(wsSnap?.makes)) {
    offers = wsSnap.makes.map((k) => {
      const kind = String(k ?? "");
      const isPlace = Boolean(wsKindsMap[kind]);
      const meta = isPlace ? wsKindsMap[kind] : kindsMap[kind];
      const title = String(meta?.title ?? meta?.Title ?? formatKindLabel(kind));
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
    present: true,
    showsThings: managed.showsThings === true,
    isPrivate: peopleSnap.showsPeople === false,
    canManagePeople,
    canManageTicks: whoMay?.canManage === true,
    canHide: managed.canHide === true,
    canRename: Boolean(parent) && wsSnap.parentRename === true,
    canRenameThing: wsSnap.rename === true,
    canLink: wsSnap.link === true,
    parentLink: wsSnap.parentLink === true,
    here,
    above,
    children,
    whoMayLines,
    links,
    people,
    groups,
    piLinks,
    offers,
    kindTitles,
  };
}

/** Only one person's own page, and what follows when they are taken out there. */
export interface ThingsPanelOptions {
  readonly person?: string;
  readonly onChanged?: () => void;
}

export function mountThingsPanel(elRoot: HTMLElement, shell: ThingsShellLike, opts?: ThingsPanelOptions): () => void {
  ensureStylesheet(shell);
  let disposed = false;
  let workspaceId = "";
  let settingsShown = false;
  let makePrivateDraft = false;
  let loading: AbortController | undefined;
  /** The place shown: over when another one is opened or the panel ends. */
  let place = new AbortController();
  /** What a reload brought while a title was edited or "+ New" was open: drawn when that ends. */
  let held: (() => void) | undefined;
  /** The place whose page is drawn; the one before it, while the place chosen is being read. */
  let drawn: AbortController | undefined;
  const sheets = el("div");
  document.body.appendChild(sheets);

  const root = el("div", { className: "pt-root", data: { "data-pig-roam-gui-things": "" } });
  const errLine = makeErrorLine();
  const body = el("div", { className: "pt-sheet-rows" });
  root.appendChild(errLine);
  root.appendChild(body);
  elRoot.replaceChildren(root);

  const inUse = () => Boolean(body.querySelector("[data-things-rename], [data-things-new-picker]") ||
    sheets.querySelector("[data-things-new-picker]"));
  const release = () => {
    if (!held || inUse()) return;
    const draw = held;
    held = undefined;
    draw();
  };

  /** Puts new nodes in the panel; the control that had the focus has it again, found by its data attribute. */
  const show = (...nodes: Node[]) => {
    const active = document.activeElement;
    const mark = active && Array.from(body.querySelectorAll("button, input")).includes(active)
      ? active.getAttributeNames().find((attr) => attr.startsWith("data-things-"))
      : undefined;
    const value = mark && active!.getAttribute(mark);
    body.replaceChildren(...nodes);
    if (!mark) return;
    for (const node of body.querySelectorAll<HTMLElement>(`[${mark}]`)) {
      if (node.getAttribute(mark) !== value) continue;
      node.focus({ preventScroll: true });
      return;
    }
  };

  const navigate = (next: string) => {
    place.abort();
    place = new AbortController();
    held = undefined;
    workspaceId = next;
    settingsShown = false;
    makePrivateDraft = false;
    sheets.replaceChildren();
    void loadAndRender();
  };

  const loadAndRender = async () => {
    if (disposed) return;
    loading?.abort();
    const request = new AbortController();
    loading = request;
    const scope = place;
    held = undefined;
    setErrorLine(errLine);
    body.setAttribute("aria-busy", "true");
    try {
      const snap = await fetchWorkspaceSnapshot(shell, workspaceId, request.signal);
      if (request.signal.aborted) return;
      workspaceId = snap.workspace;
      if (drawn === scope && inUse()) held = () => renderSnapshot(snap, scope);
      else renderSnapshot(snap, scope);
    } catch (err) {
      if (request.signal.aborted) return;
      const denied = isAuthRefusal(err) || (err && typeof err === "object" && "status" in err && err.status === 404);
      // An open sheet holds what a person typed, or a link shown once: it outlives a read that merely failed.
      if (denied) sheets.replaceChildren();
      const failure = denied ? HostedViewPart({
        target: { kind: "workspace", workspace: workspaceId },
        offeredViews: [],
        status: "denied",
      }) : PageViewPart({ kind: "failed", error: errorMessage(err) });
      const retry = el("button", { type: "button", className: "pt-btn", text: "Try again" });
      retry.addEventListener("click", () => void loadAndRender());
      body.replaceChildren(failure!, retry);
      if (workspaceId) {
        const home = el("button", { type: "button", className: "pt-btn", text: "Back to PiG Roam" });
        home.addEventListener("click", () => navigate(""));
        body.appendChild(home);
      }
    } finally {
      if (!request.signal.aborted) body.removeAttribute("aria-busy");
    }
  };

  const renderSnapshot = (snap: Place, scope: AbortController) => {
    drawn = scope;
    const target = { kind: "workspace", workspace: snap.workspace } as const;
    const left = () => scope.signal.aborted;
    /** Reads the place again after a change made in it, unless another one is shown by now. */
    const reload = () => {
      if (!left()) void loadAndRender();
    };
    const sections: Node[] = [];
    const up = SettingsUp({
      to: snap.parent,
      placeName: snap.parentName || "Parent",
      present: Boolean(snap.parent),
      onOpenSettings: navigate,
    });
    if (up) sections.push(up);

    const appendPlaces = () => {
      if (snap.children.length === 0) return;
      sections.push(RowHeading("Places"), RowList({
        data: { "data-things-children": String(snap.children.length) },
        children: snap.children.map((ch) => ValueRow({
          label: ch.name,
          value: ch.present ? formatKindLabel(ch.kind, snap.kindTitles) : "Browse places",
          data: { "data-things-child": ch.workspace },
          onChoose: () => navigate(ch.workspace),
        })),
      }));
    };
    const draw = () => {
      const content = el("div", { className: "pt-sheet-rows" }, ...sections);
      show(PageViewPart({
        kind: "target",
        target,
        content: snap.present
          ? { kind: "settings", render: () => HostedViewPart({
              target, offeredViews: [], status: "settings", renderSettings: () => content,
            })! }
          : { kind: "view", render: () => content },
      })!);
    };
    if (!snap.present) {
      sections.push(RowHeading(snap.name));
      appendPlaces();
      draw();
      return;
    }

    const openCreateOfferSheet = (snap: ThingsWorkspaceSnapshot, offer: Offer, initialPrivate: boolean) => {
      let itemName = offer.title;
      let isPriv = initialPrivate;
      let pending = false;
      openRowSheet({
        icon: offer.section === "places" ? "📁" : "◆",
        mount: sheets,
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
                  body: JSON.stringify({ parent: snap.workspace, kind: offer.kind, name: trimmed, private: isPriv, without }),
                });
              } else {
                await shell.apiFetch("/api/things/workspaces/make-thing", {
                  method: "POST",
                  body: JSON.stringify({ workspace: snap.workspace, kind: offer.kind, name: trimmed, without }),
                });
              }
              close();
              reload();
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
      mount: sheets,
      triggerLabel: "+ New",
      align: "end",
      title: `New in ${snap.name}`,
      data: { "data-things-new-picker": "" },
      triggerData: { "data-things-new-open": "" },
      onClosed: release,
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
          onEditEnd: release,
          onRename: async (nextName) => {
            await shell.apiFetch("/api/things/workspaces", {
              method: "PATCH",
              body: JSON.stringify({ parent: snap.parent, workspace: snap.workspace, name: nextName }),
            });
            reload();
          },
        }),
        actions: snap.offers.length ? [picker] : [],
        gear: {
          label: `Settings of ${snap.name}`,
          shown: settingsShown,
          onToggle: () => {
            if (scope.signal.aborted) return;
            settingsShown = !settingsShown;
            // A name still being saved keeps its field: a refusal is told there.
            if (body.querySelector("[data-things-rename]")) held ??= () => renderSnapshot(snap, scope);
            else renderSnapshot(snap, scope);
          },
          data: { "data-things-settings-toggle": "" },
        },
      })
    );

    const openMoveThingSheet = (snap: ThingsWorkspaceSnapshot, row: ManagedRow) => {
      const choices: Array<{ key: string; label: string; current: boolean }> = [];
      if (snap.parent && snap.parentLink) {
        choices.push({ key: snap.parent, label: snap.parentName || snap.parent, current: false });
      }
      for (const ch of snap.children) {
        if (ch.present && ch.link) {
          choices.push({ key: ch.workspace, label: ch.name, current: false });
        }
      }
      if (choices.length === 0) {
        openRowSheet({
          icon: "↗",
          mount: sheets,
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
        mount: sheets,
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
              body: JSON.stringify({ workspace: snap.workspace, thing: row.thing, expect: "remove" }),
            });
            reload();
          } catch (err) {
            if (!left()) setErrorLine(errLine, err instanceof Error ? err.message : String(err));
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
                  kindLabel: formatKindLabel(row.kind, snap.kindTitles),
                  mount: sheets,
                  canRename: snap.canRenameThing,
                  canMove: snap.canLink && !row.fixed,
                  onRename: async (target, nextName) => {
                    await shell.apiFetch("/api/things/workspaces/thing", {
                      method: "PATCH",
                      body: JSON.stringify({ workspace: snap.workspace, thing: target.thing, name: nextName }),
                    });
                    reload();
                  },
                  onMove: (target) => openMoveThingSheet(snap, target),
                  onDelete: async (target) => {
                    await shell.apiFetch("/api/things/workspaces/unlink-thing", {
                      method: "POST",
                      body: JSON.stringify({
                        workspace: snap.workspace, thing: target.thing, expect: target.onlyHere ? "delete" : "remove",
                      }),
                    });
                    reload();
                  },
                  onClose: () => {},
                }),
            })
          ),
        })
      );
    }

    appendPlaces();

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
                  kindLabel: formatKindLabel(row.kind, snap.kindTitles),
                  mount: sheets,
                  canHide: snap.canHide,
                  onHide: async (target, shown) => {
                    await shell.apiFetch("/api/things/managed", {
                      method: "PATCH",
                      body: JSON.stringify({ workspace: snap.workspace, thingId: target.thing, shown }),
                    });
                    reload();
                  },
                  onClose: () => {},
                }),
            })
          ),
        })
      );
    }

    sections.push(RowHeading("Share & Privacy"));
    if (snap.canManagePeople && snap.parent) {
      const priv = PrivateSwitch({
        isPrivate: snap.isPrivate,
        mount: sheets,
        loadPreview: async () => {
          const current = await shell.apiFetch<WorkspacePeople>(
            `/api/things/people?workspace=${encodeURIComponent(snap.workspace)}`, { signal: scope.signal }
          );
          scope.signal.throwIfAborted();
          if (current.workspace !== snap.workspace || !current.canManage || current.showsPeople !== true ||
              !Array.isArray(current.people) ||
              current.people.some((p) => typeof p.leavingIfPrivate !== "boolean")) {
            throw new Error("Cannot preview who would leave. Reload this place and try again.");
          }
          return current.people.filter((p) => p.leavingIfPrivate);
        },
        onSetPrivate: async (next) => {
          scope.signal.throwIfAborted();
          await shell.apiFetch("/api/things/people", {
            method: "PATCH",
            body: JSON.stringify({ workspace: snap.workspace, showsPeople: !next }),
          });
          reload();
        },
      });
      if (priv) sections.push(priv);
    }

    const canHideParty = (line: WhoMayMatrixLine) => snap.canManagePeople && Boolean(snap.parent) &&
      (line.party.kind === "person" || line.party.kind === "group" || line.party.kind === "agent") &&
      !snap.people.some((p) => line.party.kind === "person" && p.person === line.party.person && (p.owner || p.local));
    const openShareRowSheet = (sr: WhoMayMatrixLine) => {
      openRowSheet({
        icon: "◈",
        mount: sheets,
        title: sr.name,
        line: `Access in ${snap.name}`,
        data: { "data-things-share-sheet": sr.partyKey },
        onClose: () => {},
        body: ({ close, setError }) => {
          // One change at a time: a second press while one is out sends nothing.
          let sending = false;
          const safeAction = (fn: () => Promise<void>) => {
            if (sending) return;
            sending = true;
            setError();
            void fn().catch((err: unknown) => {
              setError(errorMessage(err));
            }).finally(() => {
              sending = false;
            });
          };
          const rows: HTMLLIElement[] = [];
          if (snap.canManageTicks) {
            for (const cell of sr.cells) {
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
                      reload();
                    }),
                })
              );
            }
          }
          if (canHideParty(sr)) {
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
                    reload();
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
                    reload();
                  }),
              })
            );
          }
          return RowList({ children: rows });
        },
      });
    };

    if (snap.whoMayLines.length > 0) {
      sections.push(RowList({
        children: snap.whoMayLines.map((sr) => {
          const count = sr.cells.reduce((n, cell) => n + Number(cell.effective), 0);
          return ValueRow({
            label: sr.name,
            value: `${count} ${count === 1 ? "permission" : "permissions"}`,
            data: { "data-things-share-row": sr.partyKey },
            onChoose: snap.canManageTicks || canHideParty(sr) ? () => openShareRowSheet(sr) : undefined,
          });
        }),
      }));
    }

    if (snap.canManagePeople) {
      const inviteBtn = el("button", {
        className: "pt-btn",
        type: "button",
        text: "+ New invite link",
        data: { "data-things-invite-new": "", "data-things-invite-open": "" },
      });
      inviteBtn.addEventListener("click", () => {
        openCreateInviteSheet({
          mount: sheets,
          placeName: snap.name,
          onCreate: async ({ role, uses, note }) => {
            const res = await shell.apiFetch<{ url: string; note: string }>("/api/things/invites", {
              method: "POST",
              body: JSON.stringify({
                workspace: snap.workspace,
                role,
                uses,
                note,
              }),
            });
            reload();
            return res;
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
                  mount: sheets,
                  canRevoke: snap.canManagePeople,
                  onRevoke: async ({ invite }) => {
                    await shell.apiFetch(`/api/things/invites/${encodeURIComponent(invite)}`, { method: "DELETE" });
                    reload();
                  },
                  onClose: () => {},
                }),
            })
          ),
        })
      );
    }

    const removeMembership = async (personId: string) => {
      await shell.apiFetch("/api/things/people", {
        method: "POST",
        body: JSON.stringify({
          workspace: snap.workspace,
          action: "takeOut",
          party: { kind: "person", person: personId },
        }),
      });
      if (!scope.signal.aborted) {
        sheets.replaceChildren();
        reload();
      }
    };

    // The group asked last is the one shown.
    let groupAsk = 0;
    const openGroupLocation = (ws: string, groupId: string) => {
      const ask = ++groupAsk;
      void shell.apiFetch<{ group: {
        name: string;
        members: Array<{ name: string; person: string }> | null;
        managedBy: { kind: string; workspace?: string };
      } }>(`/api/things/groups/${encodeURIComponent(groupId)}`, { signal: scope.signal })
        .then(({ group }) => {
          if (left() || ask !== groupAsk) return;
          const members = group.members ?? [];
          const groupName = group.name;
          const manager = group.managedBy;
          const location = manager?.kind === "workspace" ? manager.workspace : null;
          openRowSheet({
            mount: sheets,
            icon: "👥",
            title: groupName,
            line: manager?.kind === "people" ? "Managed by the owners" :
              location === snap.workspace ? `Managed in ${snap.name}` : "Group",
            data: { "data-things-group-sheet": groupId },
            onClose: () => {},
            body: ({ close }) => {
              const listItems = members.map((m) =>
                ValueRow({
                  label: String(m?.name ?? m?.person ?? "Member"),
                  value: "Member",
                })
              );
              if (location && location !== snap.workspace) {
                listItems.push(
                  ActionRow({
                    label: "Open managing place",
                    onChoose: () => {
                      close();
                      navigate(location);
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
          if (left() || ask !== groupAsk) return;
          const msg = errorMessage(err);
          openRowSheet({
            mount: sheets,
            icon: "👥",
            title: "Group",
            data: { "data-things-group-sheet": groupId },
            onClose: () => {},
            body: ({ setError }) => {
              if (isAuthRefusal(err)) {
                return HostedViewPart({
                  target: { kind: "group", workspace: ws, group: groupId },
                  offeredViews: [],
                  status: "denied",
                })!;
              }
              setError(msg);
              return RowNote({ text: "Could not load group details." });
            },
          });
        });
    };

    /** What is known of person `p` and can be done with them, in a sheet or on their page. */
    const personRows = (
      p: PiPersonRow,
      { close, gone = close, setError }: { close: () => void; gone?: () => void; setError: (text?: string) => void },
    ) =>
      PersonManageRows({
        row: p,
        piWorkspace: snap.workspace,
        mount: sheets,
        canManage: snap.canManagePeople,
        onOpenGroup: (ws, gid) => {
          close();
          openGroupLocation(ws, gid);
        },
        onRemovePerson: async (pid) => {
          await removeMembership(pid);
          gone();
        },
        onHideParty: !snap.parent || p.local ? undefined : async (pid, shown) => {
          setError();
          try {
            await shell.apiFetch("/api/things/people", {
              method: "PATCH",
              body: JSON.stringify({
                workspace: snap.workspace,
                hideParty: { kind: "person", person: pid },
                shown,
              }),
            });
            gone();
            reload();
          } catch (err) {
            setError(errorMessage(err));
          }
        },
      });

    if (opts?.person) {
      const row = snap.people.find((p) => p.person === opts.person);
      show(row
        ? personRows(row, { close: () => {}, gone: opts.onChanged, setError: (text) => setErrorLine(errLine, text) })
        : RowNote({ text: "This person has no access here any more." }));
      return;
    }

    sections.push(RowHeading(snap.name));
    sections.push(
      RowList({
        children: [
          AllPeopleRow({
            rows: snap.people,
            piWorkspace: snap.workspace,
            mount: sheets,
            canManage: snap.canManagePeople,
            onOpenGroup: openGroupLocation,
            onRemovePerson: removeMembership,
          }),
          AllGroupsRow({
            mount: sheets,
            rows: snap.groups,
            piWorkspace: snap.workspace,
            onOpenGroup: openGroupLocation,
          }),
          ...(snap.canManagePeople ? [AllLinksRow({
            rows: snap.piLinks,
            mount: sheets,
            canRevoke: true,
            onRevoke: async ({ invite }) => {
              await shell.apiFetch(`/api/things/invites/${encodeURIComponent(invite)}`, { method: "DELETE" });
              if (!left()) sheets.replaceChildren();
              reload();
            },
          })] : []),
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
              value: p.owner ? "Owner" : "Member",
              onChoose: () =>
                openRowSheet({
                  icon: "👤",
                  mount: sheets,
                  title: p.name,
                  line: p.owner ? "Person · Owner" : "Person · Member",
                  data: { "data-things-person-sheet": p.person },
                  onClose: () => {},
                  body: (sheet) => personRows(p, sheet),
                }),
            })
          ),
        })
      );
    }

    if (settingsShown) {
      sections.push(RowHeading("Workspace settings"));
      let toggling = false;
      const settingsRows: HTMLLIElement[] = [
        ActionRow({
          label: snap.showsThings ? "Hide inherited things here" : "Show inherited things here",
          disabled: !snap.canHide,
          data: { "data-things-toggle-inherit": "" },
          onChoose: async () => {
            if (toggling) return;
            toggling = true;
            try {
              await shell.apiFetch("/api/things/managed", {
                method: "PATCH",
                body: JSON.stringify({ workspace: snap.workspace, showsThings: !snap.showsThings }),
              });
              reload();
            } catch (err) {
              if (!left()) setErrorLine(errLine, err instanceof Error ? err.message : String(err));
            } finally {
              toggling = false;
            }
          },
        }),
      ];
      if (snap.parent && snap.parentLink) {
        settingsRows.push(
          ActionRow({
            label: "Archive this place…",
            danger: true,
            data: { "data-things-archive-place": snap.workspace },
            onChoose: () => {
              openConfirmSheet({
                mount: sheets,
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
                  if (!scope.signal.aborted) navigate(snap.parent || "");
                },
              });
            },
          })
        );
      }
      sections.push(RowList({ data: { "data-things-settings-panel": snap.workspace }, children: settingsRows }));
    }

    draw();
  };

  void loadAndRender();
  return () => {
    disposed = true;
    held = undefined;
    place.abort();
    loading?.abort();
    sheets.remove();
    root.remove();
  };
}
