// SPDX-License-Identifier: MIT
// Global's Settings (upstream things/settings-view.tsx on the Pi): who you are, what is here, what an owner manages and
// who has access, as one list. A row opens the view that holds it in a pane beside the list, and shows only while that
// view is there.

import { createIcon, el } from "./dom.ts";
import { dismissable } from "./popup.ts";
import { type CodingShellLike, type IconName, MSG } from "./types.ts";

interface SettingsLink {
  readonly id: string;
  readonly label: string;
  readonly icon: IconName;
  readonly view: string;
  /** The list of that view to open. */
  readonly part?: string;
}

const YOU: readonly SettingsLink[] = [
  { id: "profile", label: MSG.profile, icon: "person", view: "gui-auth-sign-ins" },
  { id: "preferences", label: MSG.preferences, icon: "settings", view: "gui-auth-preferences" },
];

/** By name, as upstream lists them, between which "Agent tools" and the model providers take their places. */
const THINGS: readonly SettingsLink[] = [
  { id: "agents-files", label: "AGENTS.md files", icon: "document", view: "prompt-settings" },
  { id: "backup", label: "Backup", icon: "cloud", view: "gui-backup-restore" },
  { id: "mcp", label: "mcp.json", icon: "braces", view: "gui-mcp-files" },
  { id: "notes", label: "Notes", icon: "document", view: "p4-gui-notes-view" },
  { id: "ports", label: "Port forwards", icon: "plugin", view: "gui-ports-forwards" },
  { id: "templates", label: "Prompt templates", icon: "document", view: "prompt-settings" },
  { id: "address", label: "Public address", icon: "globe", view: "gui-public-address" },
  { id: "defaults", label: "Session defaults", icon: "settings", view: "p4-gui-sessions-location" },
  { id: "skills", label: "Skills", icon: "wrench", view: "prompt-settings" },
  { id: "ssh", label: "SSH hosts", icon: "terminal", view: "gui-ssh-hosts" },
  { id: "subagents", label: "Subagents", icon: "robot", view: "gui-subagents-ops.subagents" },
  { id: "device", label: "This device", icon: "laptop", view: "gui-subagents-ops.environments" },
  { id: "vault", label: "Vault", icon: "key", view: "gui-secrets-vault" },
];

const PROVIDERS = "gui-auth-providers-hub";
const PEOPLE = "p4-gui-things";

/** What "New here" makes, by name. */
const MAKES: readonly SettingsLink[] = [
  { id: "new-mcp", label: "MCP server", icon: "mcp", view: "gui-mcp-files" },
  { id: "new-provider", label: "Model provider", icon: "brain", view: PROVIDERS },
  { id: "new-place", label: "Place or thing", icon: "folder", view: PEOPLE },
  { id: "new-ssh", label: "SSH host", icon: "terminal", view: "gui-ssh-hosts" },
];

/** The agent's own tools, by name. */
const TOOLS: ReadonlyArray<{ readonly id: string; readonly label: string; readonly icon: IconName }> = [
  { id: "bash", label: "Bash", icon: "terminal" },
  { id: "edit", label: "Edit", icon: "edit" },
  { id: "mcp", label: "MCP tools", icon: "mcp" },
  { id: "read", label: "Read", icon: "document" },
  { id: "write", label: "Write", icon: "files" },
];

const OWNER: readonly SettingsLink[] = [
  { id: "plugins", label: "Plugins", icon: "plugin", view: "gui-chrome-shell.plugins" },
  { id: "policy", label: "Policy", icon: "shield", view: "gui-chrome-shell.policy" },
  { id: "control", label: "Control & harness", icon: "wrench", view: "gui-subagents-ops.control" },
  { id: "people", label: "All people", icon: "people", view: "p4-gui-things", part: "all-people" },
  { id: "groups", label: "All groups", icon: "people", view: "p4-gui-things", part: "all-groups" },
  { id: "links", label: "All invite links", icon: "link", view: "p4-gui-things", part: "all-links" },
];

interface PersonHere {
  readonly partyKey: string;
  readonly party?: { readonly kind: string; readonly person?: string };
  readonly name: string;
  readonly owner?: boolean;
}

interface PeopleHere {
  readonly canManage?: boolean;
  readonly people?: readonly PersonHere[];
}

interface ProviderHere {
  readonly id: string;
  readonly name: string;
  readonly kept?: boolean;
}

/** What the pane beside the list shows: a view, told which of its things to show. */
interface SettingsPart {
  readonly id: string;
  readonly title: string;
  readonly icon: IconName;
  readonly view: string;
  /** The view says its own name and what it is. */
  readonly titled?: boolean;
  readonly ctx?: Readonly<Record<string, unknown>>;
}

export function settingsHeading(text: string): HTMLElement {
  return el("h3", { className: "pgc-set-heading", text });
}

export function settingsPageTitle(name: string, kind: string, icon: IconName): HTMLElement {
  return el("div", {
    className: "pgc-set-title",
    children: [
      el("span", { className: "pgc-set-title-mark", children: [createIcon(icon)] }),
      el("div", { children: [el("h2", { text: name }), el("p", { className: "pgc-muted", text: kind })] }),
    ],
  });
}

export interface GlobalSettingsOptions {
  readonly shell: CodingShellLike;
  readonly manage: readonly HTMLElement[];
  /** Where the page leaves what ends it. */
  readonly onDrop?: (dispose: () => void) => void;
}

export function renderGlobalSettings(opts: GlobalSettingsOptions): HTMLElement {
  const { shell } = opts;
  const views = new Map((shell.getViews?.() ?? []).map((view) => [view.id, view]));
  const values = new Map<string, HTMLElement>();
  const list = (rows: readonly HTMLElement[]) => el("div", { className: "pgc-set-list", children: [...rows] });

  // The pane beside the list, which takes the list's place where there is no room for both.
  let shown: { id: string; row: HTMLElement | null; dispose?: () => void } | null = null;
  let left = false;
  const paneBody = el("div", { className: "pgc-set-pane-body" });
  const back = el("button", {
    className: "pgc-set-crumb",
    attrs: { type: "button" },
    dataset: { codingSettingsUp: "" },
    children: [createIcon("chevron"), el("span", { text: MSG.globalSettings })],
  });
  const pane = el("section", { className: "pgc-set-pane", dataset: { codingSettingsPane: "" }, children: [back, paneBody] });
  pane.hidden = true;

  const drop = () => {
    const was = shown;
    shown = null;
    was?.row?.removeAttribute("aria-current");
    try {
      was?.dispose?.();
    } catch (err) {
      console.error("Could not close a settings page", was?.id, err);
    }
    paneBody.replaceChildren();
  };
  const close = () => {
    const id = shown?.id;
    drop();
    pane.hidden = true;
    root.classList.remove("pgc-set-open");
    if (id) (root.querySelector(`[data-coding-settings-open="${id.replace(/["\\]/g, "\\$&")}"]`) as HTMLElement | null)?.focus();
  };
  back.addEventListener("click", close);

  const openPart = (part: SettingsPart) => {
    const view = views.get(part.view);
    if (!view) return;
    drop();
    pane.dataset.codingSettingsPane = part.id;
    pane.setAttribute("aria-label", part.title);
    pane.hidden = false;
    root.classList.add("pgc-set-open");
    const row = root.querySelector(`[data-coding-settings-open="${part.id.replace(/["\\]/g, "\\$&")}"]`) as HTMLElement | null;
    row?.setAttribute("aria-current", "true");
    const mounted: NonNullable<typeof shown> = { id: part.id, row };
    shown = mounted;
    const host = el("div", { className: "roam-view", dataset: { viewId: part.view, plugin: view.pluginName } });
    paneBody.replaceChildren(...(part.titled ? [] : [settingsPageTitle(part.title, MSG.inPlace("Global"), part.icon)]), host);
    try {
      const done = view.render?.(host, { shell, state: shell.getState?.(), slot: view.slot, pluginName: view.pluginName, ...part.ctx });
      if (typeof done === "function") mounted.dispose = done;
    } catch (err: any) {
      host.replaceChildren(el("p", { className: "pgc-set-note", attrs: { role: "alert" }, text: String(err?.message || err) }));
    }
    pane.scrollTop = 0;
    back.focus({ preventScroll: true });
  };
  const openLink = (link: SettingsLink) =>
    openPart({ id: link.id, title: link.label, icon: link.icon, view: link.view });
  /** Me and the views that open lists of their own come over the page. */
  const openOver = (link: SettingsLink) => {
    globalThis.window?.dispatchEvent?.(
      YOU.includes(link) && views.has("roam-frame")
        ? new CustomEvent("pig-roam:me", { detail: { section: link.id } })
        : new CustomEvent("pig-roam:panel", { detail: { viewId: link.view, part: link.part } })
    );
  };

  const buildRow = (row: {
    readonly id: string;
    readonly label: string;
    readonly icon: IconName;
    readonly tone?: "action";
    readonly inner?: boolean;
    readonly end?: IconName | null;
    readonly value?: string;
    readonly onOpen: () => void;
  }): HTMLButtonElement => {
    const value = el("span", { className: "pgc-set-value", text: row.value ?? "" });
    values.set(row.id, value);
    const button = el("button", {
      className: ["pgc-set-row", row.tone && "pgc-set-action", row.inner && "pgc-set-inner"].filter(Boolean).join(" "),
      attrs: { type: "button" },
      dataset: { codingSettingsOpen: row.id },
      children: [
        createIcon(row.icon),
        el("span", { className: "pgc-set-label", text: row.label }),
        el("span", { className: "pgc-set-end", children: row.end === null ? [value] : [value, createIcon(row.end ?? "chevron")] }),
      ],
    });
    button.addEventListener("click", row.onOpen);
    return button;
  };
  const openRow = (link: SettingsLink, open: (link: SettingsLink) => void = openLink) =>
    buildRow({ id: link.id, label: link.label, icon: link.icon, onOpen: () => open(link) });

  /** A row with what can be done to its thing behind "…". */
  const withMenu = (row: HTMLButtonElement, name: string, items: readonly RowAct[]): HTMLElement => {
    const wrap = el("div", { className: "pgc-set-line", children: [row] });
    row.querySelector(".pgc-set-end")?.lastChild?.remove?.();
    let stop: (() => void) | undefined;
    let menu: HTMLElement | undefined;
    const more = el("button", {
      className: "pgc-icon-btn pgc-set-more",
      attrs: { type: "button", "aria-label": MSG.actions(name), "aria-haspopup": "menu", "aria-expanded": "false" },
      dataset: { codingSettingsMore: row.dataset.codingSettingsOpen },
      children: [createIcon("more")],
    });
    const shut = () => {
      stop?.();
      stop = undefined;
      menu?.remove();
      menu = undefined;
      more.setAttribute("aria-expanded", "false");
    };
    more.addEventListener("click", () => {
      if (menu) return shut();
      const popup = el("div", { className: "pgc-menu", attrs: { role: "menu", "aria-label": MSG.actions(name) } });
      for (const item of items) {
        const act = el("button", {
          className: item.danger ? "pgc-menu-item pgc-danger" : "pgc-menu-item",
          attrs: { type: "button", role: "menuitem" },
          dataset: { codingSettingsAct: item.id },
          children: [createIcon(item.icon), el("span", { text: item.title })],
        });
        act.addEventListener("click", () => {
          shut();
          item.run();
        });
        popup.append(act);
      }
      popup.addEventListener("keydown", (ev) => {
        const step = ({ ArrowDown: 1, ArrowUp: -1 } as Record<string, number>)[(ev as KeyboardEvent).key];
        if (!step) return;
        ev.preventDefault();
        const acts = Array.from(popup.children) as HTMLElement[];
        const at = acts.indexOf(document.activeElement as HTMLElement);
        acts[(at + step + acts.length) % acts.length]?.focus();
      });
      menu = popup;
      wrap.append(popup);
      more.setAttribute("aria-expanded", "true");
      stop = dismissable(popup, wrap, more, shut);
      (popup.firstElementChild as HTMLElement | null)?.focus();
    });
    wrap.append(more);
    return wrap;
  };

  /** A row that opens its own rows in place, below it. */
  const foldRow = (row: { readonly id: string; readonly label: string; readonly icon: IconName; readonly rows: readonly HTMLElement[]; readonly count: string }) => {
    const inner = el("div", { className: "pgc-set-fold", children: [...row.rows] });
    inner.hidden = !unfolded.has(row.id);
    const button = buildRow({
      id: row.id,
      label: row.label,
      icon: row.icon,
      end: "expand",
      value: row.count,
      onOpen: () => {
        if (!unfolded.delete(row.id)) unfolded.add(row.id);
        sync();
      },
    });
    const sync = () => {
      const open = unfolded.has(row.id);
      inner.hidden = !open;
      button.classList.toggle("pgc-set-unfolded", open);
      button.setAttribute("aria-expanded", String(open));
    };
    sync();
    return [button, inner];
  };
  const unfolded = new Set<string>();

  // The agent's tools, each with its switch.
  const toolRows = el("div", { className: "pgc-set-group" });
  let ticks: Record<string, boolean> | undefined;
  let toolError = "";
  const paintTools = () => {
    if (!ticks) return toolRows.replaceChildren();
    const rows = TOOLS.filter((tool) => ticks![tool.id] !== undefined).map((tool) => {
      const box = el("input", {
        className: "pgc-set-switch",
        attrs: { type: "checkbox", role: "switch", "aria-label": tool.label },
        dataset: { codingSettingsTool: tool.id },
      });
      box.checked = ticks![tool.id];
      box.addEventListener("change", async () => {
        const before = ticks!;
        ticks = { ...before, [tool.id]: box.checked };
        box.disabled = true;
        toolError = "";
        try {
          const res = await shell.apiFetch!<{ ticks?: Record<string, boolean> }>("/api/tools", {
            method: "PUT",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ ticks: { [tool.id]: box.checked } }),
          });
          if (res?.ticks) ticks = res.ticks;
        } catch (err: any) {
          ticks = before;
          toolError = String(err?.message || err);
        }
        if (left) return;
        paintTools();
        (toolRows.querySelector(`[data-coding-settings-tool="${tool.id}"]`) as HTMLElement | null)?.focus();
      });
      return el("label", {
        className: "pgc-set-row pgc-set-inner",
        children: [createIcon(tool.icon), el("span", { className: "pgc-set-label", text: tool.label }), el("span", { className: "pgc-set-end", children: [box] })],
      });
    });
    if (toolError) rows.push(el("p", { className: "pgc-set-note", attrs: { role: "alert" }, text: toolError }) as any);
    const on = Object.values(ticks).filter(Boolean).length;
    toolRows.replaceChildren(...foldRow({ id: "tools", label: MSG.agentTools, icon: "robot", rows, count: String(on) }));
  };

  // The model providers: one by its own name, more under one row.
  const providerRows = el("div", { className: "pgc-set-group" });
  const openProvider = (provider: ProviderHere, act?: "rename" | "delete") => {
    openPart({
      id: `provider/${provider.id}`,
      title: provider.name,
      icon: "brain",
      view: PROVIDERS,
      titled: true,
      ctx: { provider: provider.id, alone: true, act, onChanged: () => void readProviders() },
    });
  };
  const readProviders = async () => {
    const res = await ask<{ providers?: readonly ProviderHere[] }>("/api/providers/setup");
    if (left || !res?.providers) return;
    const here = [...res.providers].sort((a, b) => a.name.localeCompare(b.name));
    const several = here.length > 1;
    const rows = here.map((provider) =>
      withMenu(
        buildRow({ id: `provider/${provider.id}`, label: provider.name, icon: "brain", inner: several, onOpen: () => openProvider(provider) }),
        provider.name,
        [
          { id: "rename", icon: "edit", title: MSG.rename, run: () => openProvider(provider, "rename") },
          ...(provider.kept
            ? []
            : [{ id: "delete", icon: "delete" as const, title: MSG.remove, danger: true, run: () => openProvider(provider, "delete") }]),
        ]
      )
    );
    providerRows.replaceChildren(
      ...(several ? foldRow({ id: "providers", label: MSG.modelProvider, icon: "brain", rows, count: String(here.length) }) : rows)
    );
    // Its row stands by its name among the things.
    const name = several ? MSG.modelProvider : (here[0]?.name ?? "");
    const after = thingRows.find((row) => row.label.localeCompare(name) > 0)?.node ?? newRow;
    if (after) after.parentNode?.insertBefore(providerRows, after);
    const row = shown?.id.startsWith("provider/") && root.querySelector(`[data-coding-settings-open="${shown.id}"]`);
    if (shown?.id.startsWith("provider/")) {
      if (!row) return close();
      row.setAttribute("aria-current", "true");
    }
  };

  const openNew = () => {
    drop();
    pane.dataset.codingSettingsPane = "new-here";
    pane.setAttribute("aria-label", MSG.newHere);
    pane.hidden = false;
    root.classList.add("pgc-set-open");
    shown = { id: "new-here", row: null };
    paneBody.replaceChildren(
      settingsPageTitle(MSG.newHere, MSG.inPlace("Global"), "add"),
      list(
        MAKES.filter((make) => views.has(make.view)).map((make) =>
          openRow(make, () =>
            make.id === "new-place"
              ? openOver(make)
              : openPart({
                  id: make.id,
                  title: make.label,
                  icon: make.icon,
                  view: make.view,
                  ctx: make.id === "new-provider" ? { add: true, onChanged: () => void readProviders(), onMade: openProvider } : undefined,
                })
          )
        )
      )
    );
    back.focus({ preventScroll: true });
  };

  const thingRows = THINGS.filter((link) => views.has(link.view)).map((link) => ({ label: link.label, node: openRow(link) }));
  const newRow = MAKES.some((make) => views.has(make.view))
    ? buildRow({ id: "new-here", label: MSG.newHere, icon: "add", tone: "action", end: null, onOpen: openNew })
    : undefined;
  const things = [toolRows, ...thingRows.map((row) => row.node), providerRows, ...(newRow ? [newRow] : [])];
  const group = (title: string, rows: readonly HTMLElement[]): HTMLElement[] => (rows.length ? [settingsHeading(title), list(rows)] : []);

  // Who has access, as upstream things/share-rows.tsx: headings with their button beside them.
  const people = list([]);
  const bigHead = (title: string, button?: HTMLElement) =>
    el("div", { className: "pgc-set-share", children: [el("h2", { text: title }), button] });
  const addAccess = el("button", {
    className: "pgc-btn pgc-btn-primary",
    attrs: { type: "button" },
    dataset: { codingSettingsAddAccess: "" },
    children: [createIcon("add"), el("span", { text: MSG.addAccess })],
  });
  addAccess.addEventListener("click", () =>
    globalThis.window?.dispatchEvent?.(new CustomEvent("pig-roam:panel", { detail: { viewId: PEOPLE, part: "invite" } }))
  );
  addAccess.hidden = true;
  const access = el("div", { children: [settingsHeading(MSG.shareHeading), bigHead(MSG.peopleWithAccess, addAccess), people] });
  access.hidden = true;

  const linkNote = el("p", { className: "pgc-set-note", text: MSG.shareByLinkNote });
  const made = el("p", { className: "pgc-set-note", attrs: { role: "status" }, dataset: { codingSettingsInvite: "" } });
  made.hidden = true;
  const makeLink = el("button", {
    className: "pgc-btn",
    attrs: { type: "button" },
    dataset: { codingSettingsLink: "" },
    children: [createIcon("link"), el("span", { text: MSG.createLink })],
  });
  makeLink.addEventListener("click", async () => {
    if (makeLink.disabled) return;
    makeLink.disabled = true;
    try {
      const invite = await shell.createRemoteInvite!({ workspace: "", role: "member", uses: "one" });
      made.textContent = String(invite?.url || "Link created.");
    } catch (err: any) {
      made.textContent = String(err?.message || err);
    } finally {
      made.hidden = false;
      makeLink.disabled = false;
    }
  });
  const byLink = el("div", { children: [bigHead(MSG.shareByLink, makeLink), made, linkNote] });
  byLink.hidden = true;

  const page = el("section", {
    className: "pgc-settings",
    attrs: { "aria-label": MSG.settingsOf("Global") },
    dataset: { codingSettings: "pi", codingSettingsKind: "workspace" },
    children: [
      settingsPageTitle("Global", "Global", "folder"),
      ...group(MSG.you, YOU.filter((link) => views.has(link.view)).map((link) => openRow(link, openOver))),
      ...group(MSG.things, things),
      ...group(
        MSG.thisPig,
        OWNER.filter((link) => views.has(link.view)).map((link) =>
          openRow(link, link.view === "gui-chrome-shell.plugins" || link.part ? openOver : openLink)
        )
      ),
      access,
      byLink,
      settingsHeading(MSG.manage),
      ...opts.manage,
    ],
  });
  const root = el("div", { className: "pgc-set-split", children: [page, pane] });

  const ask = <T>(path: string): Promise<T | null> =>
    typeof shell.apiFetch === "function" ? shell.apiFetch<T>(path).catch(() => null) : Promise.resolve(null);
  void ask<{ me?: { name?: string } }>("/api/me/sign-ins").then((res) => {
    const value = values.get("profile");
    if (value) value.textContent = res?.me?.name ?? "";
  });
  void ask<{ ticks?: Record<string, boolean> }>("/api/tools").then((res) => {
    if (left || !res?.ticks) return;
    ticks = res.ticks;
    paintTools();
  });
  if (views.has(PROVIDERS)) void readProviders();
  const readPeople = () =>
    ask<PeopleHere>("/api/things/people").then((res) => {
      if (left || !res?.people?.length) return;
      people.replaceChildren(
        ...res.people.map((person) => {
          const id = person.party?.kind === "person" ? person.party.person : undefined;
          const children = [
            el("span", { className: "pgc-set-initial", attrs: { "aria-hidden": "true" }, text: ([...person.name][0] ?? "?").toUpperCase() }),
            el("span", { className: "pgc-set-label", text: person.name }),
            el("span", {
              className: "pgc-set-end",
              children: [person.owner ? el("span", { text: MSG.owner }) : null, id && views.has(PEOPLE) ? createIcon("chevron") : null],
            }),
          ];
          const dataset = { codingSettingsPerson: person.partyKey };
          if (!id || !views.has(PEOPLE)) return el("div", { className: "pgc-set-row", dataset, children });
          const row = el("button", {
            className: "pgc-set-row",
            attrs: { type: "button" },
            dataset: { ...dataset, codingSettingsOpen: person.partyKey },
            children,
          });
          row.addEventListener("click", () =>
            openPart({
              id: person.partyKey,
              title: person.name,
              icon: "person",
              view: PEOPLE,
              ctx: { person: id, onChanged: () => { close(); void readPeople(); } },
            })
          );
          return row;
        })
      );
      access.hidden = false;
      addAccess.hidden = !res.canManage || !views.has(PEOPLE);
      byLink.hidden = !res.canManage || typeof shell.createRemoteInvite !== "function";
    });
  void readPeople();
  opts.onDrop?.(() => {
    left = true;
    drop();
  });
  return root;
}

interface RowAct {
  readonly id: string;
  readonly icon: IconName;
  readonly title: string;
  readonly danger?: boolean;
  readonly run: () => void;
}
