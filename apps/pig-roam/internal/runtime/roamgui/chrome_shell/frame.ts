import type { ViewContext } from "@pig-roam/app/v1/web";
import { CHAT, FILE, FRESH_AREA, closeViews, loadArea, moved, openView as openInArea, storeArea, type AreaGrid } from "./area-grid.ts";
import { button, icon, type Glyph } from "./controls.ts";
import { listenForEggs } from "./egg.ts";
import { mountGrid, type PaneTab } from "./pane-grid.ts";
import { groupOf, groupsOf, keepPane } from "./pane-splits.ts";
import { mountSessions } from "./sessions.ts";
import { el } from "./types.ts";
import { mountUpdate, updateButton } from "./update.ts";

const HOME = "roam-home";
const SESSIONS = "pig-roam.sessions.rail";
const PLUGINS = "gui-chrome-shell.plugins";
const PROVIDERS = "gui-auth-providers-hub";
const INSPECTOR = "pig-roam.coding.inspector";
const admin = new Map([
  ["plugins", PLUGINS], ["~plugins", PLUGINS], ["admin", "gui-subagents-ops.control"],
  ["providers", PROVIDERS], ["secrets", "gui-secrets-vault"], ["backup", "gui-backup-restore"],
  ["control", "gui-subagents-ops.control"], ["signin", "gui-auth-sign-ins"], ["sign-in", "gui-auth-sign-ins"],
  ["environments", "gui-subagents-ops.environments"], ["tools", "p4-gui-tools-switches"],
  ["things", "p4-gui-things"], ["what", "p4-gui-things"], ["notes", "p4-gui-notes-view"],
]);
const legacyViews = new Map([
  [INSPECTOR, "files-pane"],
  ["pig-roam.notes.scratchpad", "p4-gui-notes-view"],
  ["pig-roam.hostbridge.inspector", "gui-subagents-ops.host-bridge"],
  ["things.what", "p4-gui-things"],
]);
for (const [id, view] of admin) legacyViews.set(`pig-roam.${id}.inspector`, view);
/** The view that draws a file, whose path its pane names. */
const FILE_VIEW = "files-prompt-file";
type Pane = { readonly id: string; readonly action: string; readonly label: string; readonly path?: string };
const panes: readonly Pane[] = [
  { id: "gui-coding-app", action: "coding", label: "Coding" },
  { id: "gui-transcript-session", action: "transcript", label: "Chat" },
  { id: "files-prompt-main", action: "files", label: "Files" },
  { id: "pi.terminals.pane", action: "terminals", label: "Terminals" },
  { id: "gui-transcript-steps", action: "steps", label: "Steps" },
  { id: "gui-vcs-changes", action: "changes", label: "Changes" },
];
const filePane = (path: string): Pane => ({ id: FILE + path, action: "file", label: path.split(/[\\/]/).filter(Boolean).at(-1) ?? path, path });
const paneOf = (id: string): Pane | undefined => id.length > FILE.length && id.startsWith(FILE) ? filePane(id.slice(FILE.length)) : panes.find((p) => p.id === id);
/** What a press in a pane acts on alone, as upstream's `CONTROLS`: the pane doesn't take the focus of the page by it. */
const CONTROLS = 'a[href], button, select, summary, input[type="button"], input[type="submit"], input[type="reset"], input[type="checkbox"], input[type="radio"], [role="button"], [role="link"], [role="treeitem"], [role="tab"], [role="menuitem"], [role="option"], [role="checkbox"], [role="switch"], [role="radio"]';

/** What an address says: the page (a chat with the view beside it, whose words are `side`) and a sheet over it. */
function readAddress(hash: string): { page: string; base: string; side: string[]; sheet: string[] } {
  const words = hash.replace(/^#\/?/, "").split("/");
  const parts = words.map((word) => { try { return decodeURIComponent(word); } catch { return word; } });
  const side = words.indexOf("~side");
  const over = words.findIndex((word, at) => word.startsWith("~") && at !== side && (side < 0 || at > side));
  const end = over < 0 ? words.length : over;
  const upTo = (at: number) => { const text = words.slice(0, at).join("/"); return text && `#/${text}`; };
  return {
    page: upTo(end),
    base: upTo(side < 0 ? end : side),
    side: side < 0 ? [] : parts.slice(side + 1, end),
    sheet: over < 0 ? [] : [parts[over].slice(1), ...parts.slice(over + 1)],
  };
}
/** Only a mark starts with a plain "~": a word's own (a folder can be called `~side`) is written as an escape. */
const written = (mark: string, words: readonly string[]) => words.map((word, i) => `/${i ? "" : mark}${encodeURIComponent(word).replace(/^~/, "%7E")}`).join("");
/** What a link's query may ask the page to open. */
const asked = ["route", "tab", "session", "viewId", "inspector", "app", "view", "workspace", "thing", "person", "group", "screen"];
/** Whether a tab of the chat can be closed. */
const closable = (pane: Pane) => pane !== panes[0] && pane !== panes[1];
/** Steps open from a run of the chat; the rest can be opened by name. */
const named = panes.slice(0, 4);
/** What the "+" of a chat offers. */
const addable = [panes[2], panes[3], panes[5]];
/** The most sessions a search lists. */
const SESSIONS_FOUND = 50;
/** The view a document opens in, and the most a search lists. */
const DOCUMENTS = "gui-docs-viewer";
const DOCUMENTS_FOUND = 10;
type Cleanup = () => void;
type Action = { label: string; run: () => void; shortcut?: string; keywords?: string; glyph?: Glyph };

const mac = () => /Mac|iPhone|iPad/.test(globalThis.navigator?.platform ?? "");

/**
 * `find` gives the rows of sessions, and `documents` those of documents later: both show only once words are typed. The
 * field stands in the dialog's head.
 */
function palette(head: HTMLElement, body: HTMLElement, actions: Action[], find: (matches: (text: string) => boolean) => Action[], documents: (words: string) => Promise<Action[]>, close: Cleanup) {
  const search = el("input", { attrs: { type: "search", placeholder: "Search commands, sessions, and documents…", "aria-label": "Search commands, sessions, and documents" } });
  const results = el("div", { className: "roam-results" });
  const title = head.children[0];
  for (const node of [icon("search"), search]) head.insertBefore(node, title);
  body.append(results);
  let selected = 0;
  let rows: HTMLButtonElement[] = [];
  const select = (index: number) => {
    rows[selected]?.removeAttribute("aria-current");
    selected = index;
    rows[index]?.setAttribute("aria-current", "true");
    rows[index]?.scrollIntoView({ block: "nearest" });
  };
  let found: Action[] = [];
  let foundFor = "";
  let waiting: ReturnType<typeof setTimeout> | undefined;
  const filter = () => {
    const typed = search.value.trim();
    const words = typed.toLowerCase().split(/\s+/);
    if (typed !== foundFor) {
      foundFor = typed;
      found = [];
      clearTimeout(waiting);
      // Asked once the typing pauses; an answer to earlier words is dropped, and one changes no row above it.
      if (typed) waiting = setTimeout(() => void documents(typed).then((rows) => {
        if (foundFor !== typed || !results.isConnected || !rows.length) return;
        found = rows;
        const at = selected;
        filter();
        if (at) select(at);
      }, () => {}), 150);
    }
    rows = [];
    const matches = (text: string) => words.every((word) => text.toLowerCase().includes(word));
    const shown: HTMLElement[] = [];
    const group = (name: string, list: Action[]) => {
      if (!list.length) return;
      shown.push(el("h3", { text: name }));
      for (const action of list) {
        const row = button("command", action.label, () => { close(); action.run(); }, action.glyph ?? "inspector");
        if (action.shortcut) row.append(el("kbd", { text: action.shortcut.replace("Mod+", mac() ? "⌘" : "Ctrl+") }));
        rows.push(row);
        shown.push(row);
      }
    };
    group("Commands", actions.filter((action) => matches(`${action.label} ${action.keywords ?? ""}`)));
    if (words[0]) group("Sessions", find(matches));
    group("Documents", found);
    if (!rows.length) results.replaceChildren(el("p", { text: "Nothing found", attrs: { role: "status" } }));
    else {
      results.replaceChildren(...shown);
      select(0);
      // The first row's heading is part of the top.
      results.scrollTop = 0;
    }
  };
  search.addEventListener("input", filter);
  search.addEventListener("keydown", (ev) => {
    if (ev.isComposing || !rows.length) return;
    if (ev.key === "Enter") rows[selected].click();
    else if (ev.key === "ArrowDown") select((selected + 1) % rows.length);
    else if (ev.key === "ArrowUp") select((selected + rows.length - 1) % rows.length);
    else return;
    ev.preventDefault();
  });
  filter();
  search.focus();
}

// A stylesheet that a script adds does not hold back the first paint. Without this the frame is
// painted with the browser's own controls first and then moves, as its words do when their font arrives later.
// A sheet or font that fails or stalls does not hide it.
function showStyled(frame: HTMLElement): Cleanup {
  const waiting = new Set<unknown>(Array.from(document.querySelectorAll<HTMLLinkElement>('link[rel="stylesheet"]')).filter((link) => !link.sheet && !link.disabled));
  const sheets = [...waiting] as HTMLLinkElement[];
  const font = '1em "Niphra Sans"';
  if (document.fonts && (sheets.length || !document.fonts.check(font))) waiting.add(font);
  if (!waiting.size) return () => {};
  frame.hidden = true;
  const show = () => {
    clearTimeout(timer);
    frame.hidden = false;
  };
  const timer = setTimeout(show, 1000);
  const done = (what: unknown) => { if (waiting.delete(what) && !waiting.size) show(); };
  // The font's own sheet is one of those awaited, so the font is asked for once they are here.
  const loadFont = () => {
    if (waiting.size === 1 && waiting.has(font)) document.fonts.load(font).then(() => done(font), () => done(font));
  };
  loadFont();
  for (const link of sheets) {
    const settled = () => { done(link); loadFont(); };
    link.addEventListener("load", settled, { once: true });
    link.addEventListener("error", settled, { once: true });
  }
  return () => clearTimeout(timer);
}

/** Draws the person's own page in `host`, at `section` where one is asked for. */
export type MyPage = (host: HTMLElement, opts: {
  readonly section?: string;
  readonly mountView: (id: string, host: HTMLElement) => Cleanup | undefined;
  readonly onHelp: () => void;
  readonly onRename: (name: string) => void;
}) => Cleanup;

export function mountFrame(container: HTMLElement, { shell }: ViewContext, preferences: (host: HTMLElement) => Cleanup, myPage: MyPage): Cleanup {
  const views = shell.getViews().filter((view) =>
    (view.slot === "floor" && view.id === HOME) ||
    (view.slot === "inspector" && !legacyViews.has(view.id) && view.id !== "gui-chrome-shell.bar")
  );
  // Inspector tabs can provide a richer composite than any one of their individual views.
  for (const tab of shell.getCodingInspectorTabs()) {
    if (tab.pluginName === "@pig-roam/git-workbench" || tab.pluginName === "@pig-roam/workspace-search") continue;
    if (["terminals", "gui-files-prompt-files", "gui-auth-providers", "gui-things"].includes(tab.id)) continue;
    if (views.some((view) => view.id === tab.id)) continue;
    views.push({
      id: tab.id, title: tab.label, pluginName: tab.pluginName, slot: "inspector",
      render: (host, ctx) => tab.render(host, { shell, cwd: ctx.state.cwd }),
    });
  }
  const find = (id: string) => views.find((v) => v.id === id);
  const tools = views.filter((v) => v.slot === "inspector" && v.id !== FILE_VIEW && !panes.some((p) => p.id === v.id));
  const oauth = tools.find((v) => v.pluginName === "@pig-roam/gui-auth-providers" && /oauth/i.test(v.id));
  const frame = el("div", { className: "roam-frame", attrs: { "data-frame": "", "data-area": "main" } });
  const header = el("header", { className: "roam-header pig-roam-chrome-bar", attrs: { "data-title-bar": "", "data-top-bar": "" } });
  const main = el("main", { className: "roam-main", dataset: { slot: "main" } });
  const workspace = el("div", { className: "roam-workspace" });
  const stage = el("div", { className: "roam-stage" });
  const inspector = el("aside", { className: "roam-inspector", attrs: { "aria-label": "Inspector" } });
  const picker = el("select", { attrs: { "aria-label": "Inspector view", "data-roam-inspector-picker": "" } });
  const inspectorBody = el("div", { className: "roam-inspector-body" });
  // The open chat's columns and their tabs: Chat stays, what the "+" or the chat opens can be closed.
  let area: AreaGrid = FRESH_AREA;
  let drawn: AreaGrid | undefined;
  /** Whether a view waits for the folder of a chat whose name and folder are still being read. */
  let waiting = false;
  let chatOf: string | undefined;
  const title = el("span", { className: "roam-title" });
  let pane: Pane = panes[0];
  // A page opened at a chat shows it, as coming from Home does.
  let leftHome = true;
  let address: string | undefined;
  /** Whether the next address is a step Back returns from, or takes the place of the one before. */
  let step: "push" | "replace" = "push";
  /** The address that said which view of the chat being opened is shown. */
  let arrived: string | undefined;
  /** A sheet the address names, to open once its page shows. */
  let wanted: string[] = readAddress(window.location.hash).sheet;
  let current = "";
  const mounted = new Map<string, { slot: HTMLElement; dispose: Cleanup }>();
  let inspectorCleanup: Cleanup | undefined;
  let panel: { id: string; backdrop: HTMLElement; origin: HTMLElement | null; dispose?: Cleanup; words: readonly string[] } | undefined;
  /** The page whose sheet has an entry of its own, which closing goes back from. */
  let below: string | undefined;
  let theme = "";
  let disposed = false;
  const wide = window.matchMedia?.("(min-width: 48rem)");
  // A chat's columns stand side by side on all but a phone, as upstream's pane grid.
  const beside = () => !!wide?.matches && current !== HOME && pane !== panes[0];
  const known = (id: string) => {
    const each = paneOf(id);
    return !!each && closable(each) && !!find(each.path ? FILE_VIEW : each.id);
  };

  function mount(parent: HTMLElement, id: string, provider?: string, piece?: readonly string[]): Cleanup {
    const view = find(id);
    if (!view) {
      parent.append(el("p", { text: "This view is not available. Check your plugins in Settings.", attrs: { role: "alert" } }));
      return () => parent.replaceChildren();
    }
    const host = el("div", { className: "roam-view", dataset: { roamView: id, roamProvider: provider, viewId: id, plugin: view.pluginName } });
    parent.append(host);
    if (id === HOME && oauth) host.dataset.roamOauth = oauth.id;
    let cleanup: Cleanup | void;
    try {
      const ctx = { shell, state: shell.getState(), slot: view.slot, pluginName: view.pluginName, provider, piece };
      cleanup = view.render(host, ctx);
      if (provider) host.dispatchEvent(new CustomEvent("pig-roam:provider", { detail: { provider } }));
    } catch (err) {
      host.replaceChildren(el("p", { text: err instanceof Error ? err.message : "Unable to open view", attrs: { role: "alert" } }));
    }
    return () => {
      host.remove();
      try { cleanup?.(); } catch (err) { console.error("Could not close view", id, err); }
    };
  }

  /** What plugins add to a slot, in a place of its own beside what stands there; no place without any. */
  function plugged(slot: Parameters<typeof shell.renderPluginViews>[1], place: (host: HTMLElement) => void): Cleanup {
    const host = el("div", { className: "roam-slot", dataset: { roamSlot: slot } });
    const dispose = shell.renderPluginViews?.(host, slot);
    if (host.children.length) place(host);
    return () => { dispose?.(); host.remove(); };
  }

  // Whether the focus is on a control of the frame that is mounted and shown.
  function hasFocus() {
    let node = document.activeElement as HTMLElement | null;
    while (node && node !== frame && !node.hidden) node = node.parentNode as HTMLElement | null;
    return node === frame;
  }

  // What Coding starts is ready to type in, where that brings no keyboard over the screen.
  const startField = () => window.matchMedia?.("(any-pointer: fine)")?.matches
    ? workspace.querySelector<HTMLElement>("[data-coding-start-input]") : null;

  // A closed view takes the focus with it: go to the control of the page that is shown.
  function rescueFocus() {
    if (!hasFocus()) (current === HOME ? home : (tabs.parentNode && grid.tabButton(pane.id)) || startField() || me).focus({ preventScroll: true });
  }

  function closePanel(restore = true) {
    if (!panel) return;
    const previous = panel;
    panel = undefined;
    previous.dispose?.();
    previous.backdrop.remove();
    header.inert = tabs.inert = main.inert = false;
    me.setAttribute("aria-expanded", "false");
    if (restore) {
      previous.origin?.focus({ preventScroll: true });
      rescueFocus();
    }
    if (!disposed && find(previous.id)) {
      window.dispatchEvent(new CustomEvent("pig-roam:panel-closed", { detail: { viewId: previous.id } }));
    }
  }

  /** Closes the sheet and leaves its address, back to the page under it where that is the entry before. */
  function dismiss() {
    if (!panel) return;
    const back = panel.words.length > 0 && below !== undefined && below === pageAddress();
    closePanel();
    if (back) {
      address = below;
      window.history.back();
    } else keepAddress();
  }

  /** `words` name the sheet in the address; one without is none's to return to. */
  function sheet(id: string, label: string, provider?: string, words: readonly string[] = []) {
    closeMenu();
    const origin = panel?.origin ?? (document.activeElement as HTMLElement | null);
    closePanel(false);
    const backdrop = el("div", { className: "roam-backdrop", dataset: { roamBackdrop: id } });
    const dialog = el("section", { className: "roam-panel", attrs: { role: "dialog", "aria-modal": "true", "aria-label": label }, dataset: { roamPanel: id, roamProvider: provider } });
    const head = el("div", { className: "roam-panel-head" });
    const close = button("close", "Close", dismiss, "close", true);
    const body = el("div", { className: "roam-panel-body" });
    head.append(el("h2", { text: label }), close);
    dialog.append(head, body);
    backdrop.append(dialog);
    backdrop.addEventListener("click", (ev) => { if (ev.target === backdrop) dismiss(); });
    frame.append(backdrop);
    header.inert = tabs.inert = main.inert = true;
    if (id === "me") me.setAttribute("aria-expanded", "true");
    panel = { id, backdrop, origin, words };
    keepAddress();
    close.focus({ preventScroll: true });
    return body;
  }

  function openView(requested: string, provider?: string, thing?: string, part?: string) {
    if (requested === "workspace-rail") {
      hideInspector();
      showRail();
      return;
    }
    if (requested === SESSIONS || requested === "sessions") {
      if (panel?.id === "sessions") return;
      const body = sheet("sessions", "Sessions", undefined, ["sessions"]);
      panel!.dispose = mountSessions(body, shell);
      return;
    }
    const id = provider ? (oauth ? oauth.id : PROVIDERS) : legacyViews.get(requested) ?? requested;
    const target = panes.find((p) => p.id === id);
    if (target) return selectPane(target);
    if (id === HOME) return goHome();
    if (panel?.id === id && panel.backdrop.dataset.roamProvider === provider) return;
    if (inspectorCleanup && picker.value === id) hideInspector();
    const label = find(id)?.title || "View unavailable";
    const body = sheet(id, label, provider, thing ? ["thing", thing] : provider ? [id, provider] : [id]);
    if (provider) {
      panel!.backdrop.dataset.roamProvider = provider;
      const names: Record<string, string> = { "github-copilot": "GitHub Copilot", anthropic: "Claude", "openai-codex": "ChatGPT", openai: "OpenAI", openrouter: "OpenRouter", google: "Google" };
      const name = names[provider] || provider;
      body.append(el("p", { className: "roam-provider-note", text: oauth ? `Sign in with ${name}` : `${name} sign-in isn’t available on this server. You can configure an API key instead.` }));
      body.append(button("keys", "Providers & API keys", () => openView(PROVIDERS)));
    }
    const unmount = mount(body, id, provider);
    // The Things view fetches its rows after mount. Reveal the requested row
    // without triggering the row's edit sheet or following a data-supplied URL.
    // A part is one of its lists, which its own row opens.
    if (id === "p4-gui-things" && (thing || part)) {
      const selector = thing ? `[data-things-row="${CSS.escape(thing)}"]` : `[data-things-${CSS.escape(part!)}-open]`;
      const observer = new MutationObserver(reveal);
      function reveal() {
        const row = body.querySelector<HTMLElement>(selector);
        if (!row) return;
        observer.disconnect();
        if (!thing) return row.click();
        row.setAttribute("aria-current", "true");
        row.scrollIntoView({ block: "nearest" });
        row.focus({ preventScroll: true });
      }
      observer.observe(body, { childList: true, subtree: true });
      reveal();
      panel!.dispose = () => { observer.disconnect(); unmount(); };
    } else panel!.dispose = unmount;
  }

  /** Coding starts something new; the open chat has its own tab. */
  function startNew() {
    selectPane(panes[0]);
    window.dispatchEvent(new CustomEvent("pig-roam:new-session"));
  }

  function closeTabs(which: readonly string[]) {
    closeMenu();
    const closed = closeViews(area, which, pane.id);
    keepArea(closed.area);
    if (closed.focus !== pane.id) {
      pane = paneOf(closed.focus) ?? panes[1];
      step = "replace";
    }
    sync();
    rescueFocus();
  }

  function keepArea(next: AreaGrid) {
    area = next;
    if (chatOf) storeArea(chatOf, area);
  }

  function goHome() {
    closePanel();
    pane = panes[0];
    shell.setRoute("home");
  }

  // Somebody who reads what is shared with them is not offered what only an owner may open.
  const owns = () => shell.getState().isOwner !== false;

  /** Shows `next`: `group` is the column whose "+" it was picked from, and `pending` opens a file as a preview. */
  function selectPane(next: Pane, { how = "push", ...opts }: { how?: "push" | "replace"; group?: string; pending?: boolean } = {}) {
    if (next !== panes[0] && next.id !== CHAT && !owns()) return;
    closePanel();
    closeMenu();
    // One view shows at a time on a phone: Back goes to the chat, not through each.
    step = !wide?.matches && closable(pane) && closable(next) ? "replace" : how;
    pane = next;
    leftHome = false;
    arrived = undefined;
    if (next !== panes[0]) keepArea(openInArea(area, next.id, opts));
    if (shell.getState().activeRoute !== "coding") shell.setRoute("coding");
    else sync();
  }

  function hideInspector() {
    const focused = hasFocus();
    inspectorCleanup?.();
    inspectorCleanup = undefined;
    inspector.remove();
    if (focused) focusAdd();
  }

  /** Where the focus goes when what a "+" opened closes; what Coding starts has no "+". */
  let addedFrom: HTMLElement | undefined;
  function focusAdd() {
    ((tabs.parentNode && (addedFrom && tabs.contains(addedFrom) ? addedFrom : grid.addButton(pane.id))) || me).focus({ preventScroll: true });
  }

  function showInspector(id = picker.value) {
    closePanel();
    const target = panes.find((p) => p.id === id);
    if (target) return selectPane(target);
    if (!tools.some((v) => v.id === id)) return openView(id);
    if (shell.getState().activeRoute !== "coding") selectPane(panes[0]);
    if (inspectorCleanup && picker.value === id && inspectorBody.firstElementChild?.getAttribute("data-roam-view") === id) return;
    inspectorCleanup?.();
    picker.value = id;
    if (!inspector.parentNode) workspace.append(inspector);
    inspectorCleanup = mount(inspectorBody, id);
  }

  function toggleInspector() {
    if (!owns()) return;
    if (inspectorCleanup) hideInspector();
    else showInspector();
  }

  /** What a column's "+" adds: a tab of it, or a view beside the chat. */
  function addMenu(trigger: HTMLElement, place: HTMLElement, group?: string) {
    if (menu?.trigger === trigger) return closeMenu(true);
    closePanel();
    openMenu("Add a view", [
      ...addable.filter((p) => !groupOf(area.tree, p.id) && (p !== panes[5] || find(p.id))).map((p) => button(`add-${p.action}`, p.label, () => selectPane(p, { group }), p.action as Glyph)),
      button("inspector", "Side panel", () => { closeMenu(); addedFrom = trigger; toggleInspector(); }, "inspector"),
    ], place, trigger);
  }

  function openMenu(label: string, items: HTMLElement[], place: HTMLElement, trigger: HTMLElement) {
    const again = menu?.trigger === trigger && menu.place === place;
    closeMenu(true);
    if (again) return;
    for (const item of items) item.setAttribute("role", "menuitem");
    const node = el("div", { className: "roam-menu", attrs: { role: "menu", "aria-label": label } });
    node.append(...items);
    place.append(node);
    menu = { node, place, trigger };
    // It hangs from the start of its button, or from its end where it would leave the window.
    if (node.getBoundingClientRect?.().right > window.innerWidth) node.dataset.end = "";
    trigger.setAttribute("aria-expanded", "true");
    items.find((item) => !(item as HTMLButtonElement).disabled)?.focus({ preventScroll: true });
  }

  function closeMenu(restore = false) {
    if (!menu) return;
    const { node, place, trigger } = menu;
    const focused = node.contains(document.activeElement);
    menu = undefined;
    node.remove();
    if (place.classList.contains("roam-menu-spot")) place.remove();
    trigger.setAttribute("aria-expanded", "false");
    if (restore || focused) trigger.focus({ preventScroll: true });
  }

  function account(section?: string) {
    const body = sheet("me", "Me");
    panel!.dispose = myPage(body, {
      section,
      mountView: (id, host) => (find(id) ? mount(host, id) : undefined),
      onHelp: help,
      onRename: showName,
    });
  }

  function settings() {
    if (!owns()) return account();
    const body = sheet("settings", "Settings", undefined, ["settings"]);
    body.append(
      button("keys", "Providers & API keys", () => openView(PROVIDERS), "keys"),
      button("sign-ins", "My sign-ins", () => openView("gui-auth-sign-ins"), "me"),
      button("preferences", "Preferences", () => openView("gui-auth-preferences"), "settings"),
      button("plugins", "Plugins", () => openView(PLUGINS), "plugins"),
      button("policy", "Device policy", () => openView("gui-chrome-shell.policy"), "policy"),
      button("admin", "Control & harness", () => openView("gui-subagents-ops.control"), "terminals"),
    );
    if (oauth) body.append(button("oauth", "Connect a provider", () => openView(oauth.id), "keys"));
    panel!.dispose = preferences(body);
  }

  function showUpdate() {
    const body = sheet("update", "Update", undefined, ["update"]);
    panel!.dispose = mountUpdate(body, shell);
  }

  function help() {
    const body = sheet("help", "Help & shortcuts", undefined, ["help"]);
    body.append(button("tour", "Take a tour", () => openView("gui-onboarding-tour")));
    if (owns()) body.append(button("checklist", "Getting started", () => openView("gui-onboarding-checklist")));
    const list = el("dl", { className: "roam-shortcuts" });
    for (const { keys, description } of [
      { keys: "Cmd/Ctrl + K", description: "Search" },
      { keys: "Cmd/Ctrl + 1–4", description: "New session, Chat, Files, Terminals" },
      { keys: "Cmd/Ctrl + I", description: "Toggle side panel" },
      { keys: "Escape", description: "Close panel" },
      ...shell.getShortcutHelps().filter(({ keys }) => !/^(cmd|ctrl|mod|cmd\/ctrl)\s*\+\s*k$/i.test(keys)),
    ]) list.append(el("dt", { text: keys }), el("dd", { text: description }));
    body.append(list);
  }

  function openPalette() {
    if (panel?.id === "palette") return dismiss();
    const body = sheet("palette", "Search");
    // These actions open a view of the list: one row for both, with the keywords of the action.
    const opens: Record<string, string> = { "commands.keys": "gui-commands-keys", "search.open": "gui-search-panel" };
    // What Coding makes and shows comes first, as upstream's list does.
    const registered = shell.getPaletteActions();
    const coding = registered.filter((action) => action.id.startsWith("gui-coding.") && action.id !== "gui-coding.new-session") as Action[];
    const covered = new Set(registered.map((action) => opens[action.id]));
    const actions: Action[] = !owns() ? [
      { label: "Home", glyph: "home", run: goHome },
      { label: "Help & shortcuts", glyph: "help", run: help },
      { label: "Toggle theme", glyph: shell.getState().theme === "dark" ? "light" : "dark", run: () => shell.toggleTheme() },
    ] : [
      { label: "New session", keywords: "coding", shortcut: "Mod+1", glyph: "add", run: startNew },
      ...coding,
      { label: "Home", glyph: "home", run: goHome },
      ...named.slice(1).map((p, i) => ({ label: p.label, shortcut: `Mod+${i + 2}`, glyph: p.action as Glyph, run: () => selectPane(p) })),
      ...(find(panes[5].id) ? [{ label: panes[5].label, keywords: "git diff", glyph: "changes" as const, run: () => selectPane(panes[5]) }] : []),
      { label: "Sessions", glyph: "transcript", run: () => openView(SESSIONS) },
      { label: "Settings", glyph: "settings", run: settings },
      { label: "Help & shortcuts", glyph: "help", run: help },
      { label: "Toggle side panel", keywords: "inspector", shortcut: "Mod+I", run: toggleInspector },
      { label: "Toggle theme", glyph: shell.getState().theme === "dark" ? "light" : "dark", run: () => shell.toggleTheme() },
      ...tools.filter((v) => !covered.has(v.id)).map((v) => ({ label: v.title, run: () => openView(v.id) })),
    ];
    for (const action of owns() ? registered : []) {
      if (action.id === "commands.open" || action.id === "keyboard-shortcuts") continue;
      if (action.id === "pi.terminals.open" || action.id === "pi.terminals.new") {
        actions.push({ ...action, run: () => { selectPane(panes[3]); action.run(); } });
      } else if (action.id === "open-git-diff") {
        actions.push({ ...action, run: () => selectPane(panes[5]) });
      } else if (opens[action.id]) {
        actions.push({ ...action, run: () => openView(opens[action.id]) });
      } else if (action.id.startsWith("gui-subagents-ops.open-")) {
        actions.push({ ...action, run: () => { action.run(); openView("gui-subagents-ops"); } });
      } else actions.push(action);
    }
    const { durableConversations = [], sessions: recorded = [] } = shell.getState();
    // Two plugins may give one place the same name: the list has it once.
    const names = new Set<string>();
    const once = actions.filter(({ label }) => !names.has(label) && names.add(label));
    palette(panel!.backdrop.querySelector<HTMLElement>(".roam-panel-head")!, body, once, (matches) => [
      ...durableConversations.filter((c) => !c.archived && matches(`${c.title} ${c.cwd ?? ""}`))
        .map((c) => ({ label: c.title?.trim() || "Session", glyph: "transcript" as const, run: () => void shell.selectDurableConversation(c) })),
      ...recorded.filter((s) => matches(`${s.title} ${s.cwd ?? ""}`))
        .map((s) => ({ label: s.title || s.id, glyph: "transcript" as const, run: () => void shell.selectSession(s) })),
    ].slice(0, SESSIONS_FOUND), async (words) => {
      if (!find(DOCUMENTS)) return [];
      const at = new URLSearchParams({ dir: ".", q: words.slice(0, 200), ...(shell.getState().cwd ? { cwd: shell.getState().cwd } : {}) });
      const { files = [] } = await shell.apiFetch<{ files?: { path: string; kind?: string }[] }>(`/api/files/index?${at}`);
      return files.filter(({ path, kind }) => kind !== "directory" && /\.(md|mdx|markdown)$/i.test(path)).slice(0, DOCUMENTS_FOUND)
        .map(({ path }) => ({ label: path, glyph: "document" as const, run: () => window.dispatchEvent(new CustomEvent("pig-roam:panel", { detail: { viewId: DOCUMENTS, part: path } })) }));
    }, closePanel);
  }

  const drawer = button("drawer", "Projects and sessions", () => setProjects(!projectsOpen), "drawer", true);
  drawer.setAttribute("aria-expanded", "false");
  const home = button("home", "Home", goHome, "brand", true);
  home.setAttribute("data-pig-roam-brand", "");
  const stopEggs = listenForEggs(() => shell.getState().activeRoute === "home" && !panel);
  const meName = el("span", { className: "roam-me-name", text: "Me" });
  const meInitial = el("span", { className: "roam-me-initial", text: "M", attrs: { "aria-hidden": "true" } });
  const me = button("me", "Me", () => account(), undefined, true);
  me.setAttribute("data-corner-button", "");
  me.setAttribute("aria-haspopup", "dialog");
  me.setAttribute("aria-expanded", "false");
  me.append(meName, meInitial);
  function showName(name: string) {
    meName.textContent = name;
    meInitial.textContent = [...name][0].toUpperCase();
    me.title = `${name}: settings and account`;
    me.setAttribute("aria-label", me.title);
  }
  void Promise.resolve(shell.apiFetch?.<{ me?: { name?: string } }>("/api/p4/chrome/state")).then((state) => {
    const name = state?.me?.name?.trim();
    if (name && !disposed) showName(name);
  }).catch(() => {}).finally(() => { end.hidden = false; });
  let menu: { node: HTMLElement; place: HTMLElement; trigger: HTMLElement } | undefined;
  let projectsOpen = false;
  // The rail is a drawer on a phone and stands beside the page elsewhere.
  function showRail(toggle = false) {
    if (current === HOME) selectPane(panes[0]);
    if (!wide?.matches) return setProjects(toggle ? !projectsOpen : true);
    if (toggle) stage.querySelector<HTMLButtonElement>("[data-coding-sidebar] [data-coding-collapse]")?.click();
    else expandRail();
  }
  function expandRail() {
    stage.querySelector<HTMLButtonElement>("[data-coding-sidebar][data-collapsed] [data-coding-collapse]")?.click();
  }
  function setProjects(open: boolean) {
    projectsOpen = open;
    if (open && inspectorCleanup) hideInspector();
    drawer.setAttribute("aria-expanded", String(open));
    stage.dataset.projects = open ? "open" : "closed";
  }
  stage.addEventListener("click", (ev) => {
    if (projectsOpen && (ev.target === stage || (ev.target as Element).closest(".pgc-rail-link, [data-coding-new], [data-coding-new-entry], [data-coding-row-new], [data-coding-search], .pgc-rail-foot > :not([data-coding-things-switch])"))) setProjects(false);
  }, true);
  frame.addEventListener("click", (ev) => { if (menu && !menu.place.contains(ev.target as Node) && !menu.trigger.contains(ev.target as Node)) closeMenu(); }, true);
  // A press in a column makes it the one the page is at; one on a control is that control's alone.
  stage.addEventListener("pointerdown", (ev) => {
    const target = ev.target as HTMLElement;
    const next = paneOf(target.closest<HTMLElement>(".roam-pane")?.dataset.roamPane ?? "");
    if (!wide?.matches || !next || next === panes[0] || pane === panes[0] || next.id === pane.id || target.closest(CONTROLS)) return;
    selectPane(next, { how: "replace" });
  }, true);
  const connect = button("connect", "Add provider", () => openView(PROVIDERS), "keys");
  const toolbar = el("div", { className: "roam-toolbar", dataset: { titleBarSlot: "items" } });
  const toolbarDisposers: Cleanup[] = [];
  function refreshToolbar() {
    for (const cleanup of toolbarDisposers.splice(0)) {
      try { cleanup(); } catch (err) { console.error("Could not close toolbar item", err); }
    }
    toolbar.replaceChildren();
    if (disposed) return;
    for (const item of shell.getChromeToolbarItems()) {
      // The frame owns appearance controls; Apps runs the workspace action instead of the legacy popover.
      if (item.id === "gui-chrome-shell.toolbar" || item.id === "workspace-switcher") continue;
      const host = el("div", { dataset: { toolbarItemId: item.id } });
      toolbar.append(host);
      try {
        const cleanup = item.render(host, shell);
        if (cleanup) toolbarDisposers.push(cleanup);
      } catch (err) {
        host.remove();
        console.error("Could not open toolbar item", item.id, err);
      }
    }
  }
  const end = el("div", { className: "roam-end", dataset: { titleBarSlot: "end" } });
  // Shown once the name is known: a bar that grows with it would move under the person's hand.
  end.hidden = true;
  const update = updateButton(shell, showUpdate);
  end.append(update.node, me);
  header.append(drawer, home, title, toolbar, end);
  const tabOf = (id: string): PaneTab => {
    const { label, action, path } = paneOf(id) ?? panes[1];
    return { label, action, hint: path, glyph: id === CHAT ? undefined : action as Glyph, closable: id !== CHAT };
  };
  const grid = mountGrid({
    frame, header, stage,
    area: () => area,
    focused: () => pane.id,
    tab: tabOf,
    show: (id) => selectPane(paneOf(id)!),
    keep: (id) => {
      keepArea({ ...area, tree: keepPane(area.tree, id) });
      sync();
    },
    close: closeTabs,
    arrange: (tree, id) => {
      keepArea(id ? moved(area, tree, id) : { ...area, tree });
      // The tab in use where the page is at may be another now.
      const shown = groupOf(tree, pane.id)?.active;
      if (shown && shown !== pane.id) {
        pane = paneOf(shown) ?? panes[1];
        keepArea(openInArea(area, pane.id));
        step = "replace";
      }
      sync();
    },
    add: addMenu,
    canAdd: owns,
    menu: openMenu,
    sheet: (title, rows) => {
      const body = sheet("tabs", title);
      for (const row of rows) row.addEventListener("click", () => closePanel(false), true);
      body.append(...rows);
    },
  });
  const tabs = grid.nav;
  inspector.dataset.roamInspector = "";
  const inspectorBar = el("div", { className: "roam-inspector-bar" });
  for (const v of tools) picker.append(el("option", { text: v.title, attrs: { value: v.id } }));
  picker.value = find("files-pane") ? "files-pane" : tools[0]?.id ?? "";
  picker.addEventListener("change", () => showInspector());
  inspectorBar.append(picker, button("close-inspector", "Close inspector", () => { hideInspector(); focusAdd(); }, "close", true));
  inspector.append(inspectorBar, inspectorBody);
  workspace.append(stage);
  main.append(workspace);
  frame.append(header, main);
  const stopWaiting = showStyled(frame);
  container.replaceChildren(frame);
  refreshToolbar();
  const strips = [
    plugged("chrome", (host) => header.insertBefore(host, end)),
    plugged("layout", (host) => frame.append(host)),
  ];

  const aliases: Record<string, string> = {
    "gui-things": "p4-gui-things",
    "gui-auth-providers": PROVIDERS,
    "gui-files-prompt-files": panes[2].id,
    terminals: panes[3].id,
    diff: "gui-vcs-changes",
    search: "gui-search-panel",
  };
  function sync() {
    if (disposed) return;
    const state = shell.getState();
    const tab = state.activeInspectorTab;
    if (tab || state.activeRoute === "settings") {
      const activeRoute = state.activeRoute === "settings" ? frame.dataset.route ?? "home" : state.activeRoute;
      shell.setState({ activeRoute, activeInspectorTab: undefined });
      if (tab) openView(aliases[tab] ?? tab);
      else settings();
      return;
    }
    const isHome = state.activeRoute === "home";
    const chat = state.activeDurableId || state.activeSessionId || "";
    // The address names this chat, and the page has not followed it yet: a reload, or Back.
    const said = window.location.hash !== address && isChat(window.location.hash, chat) ? readAddress(window.location.hash) : undefined;
    const here = said && addressPane(said.side);
    if (said) {
      wanted = said.sheet;
      closePanel(false);
    }
    if (chat !== chatOf) {
      // A chat that starts here keeps what stands beside it already.
      area = (chat && loadArea(chat, known)) || (chatOf ? FRESH_AREA : area);
      chatOf = chat;
      if (closable(pane)) pane = panes[1];
      if (said) arrived = window.location.hash;
    }
    // From Home, Coding goes back to the open chat.
    if (!isHome && leftHome && chat) pane = panes[1];
    if (here && !isHome) {
      pane = here;
      keepArea(openInArea(area, here.id));
    }
    leftHome = isHome;
    const next = isHome ? HOME : pane.id;
    if (theme !== state.theme) {
      theme = state.theme;
      document.documentElement.dataset.colorScheme = theme;
    }
    const text = isHome || pane === panes[0] ? "" : state.activeSessionTitle || "";
    if (title.textContent !== text) title.textContent = text;
    connect.hidden = !owns() || !!state.models?.length || !!state.activeModel;
    keepAddress();
    if (next === current) {
      if (area !== drawn || (waiting && !unread())) showPanes(isHome);
      return openWanted();
    }
    current = next;
    const focused = hasFocus();
    setProjects(false);
    closePanel();
    closeMenu();
    frame.dataset.route = isHome ? "home" : "coding";
    if (isHome) {
      hideInspector();
      pane = panes[0];
    }
    frame.dataset.pane = stage.dataset.pane = isHome ? "home" : pane.action;
    showPanes(isHome);
    if (focused) rescueFocus();
    openWanted();
  }

  function openWanted() {
    const [id, more] = wanted;
    wanted = [];
    if (id === "settings") settings();
    else if (id === "help") help();
    else if (id === "update" && owns()) showUpdate();
    else if (id === "thing") openView("p4-gui-things", undefined, more);
    else if (id) openView(id, more);
  }

  const unread = () => !!shell.getState().loadingSession && shell.getState().activeSessionTitle === null;

  function showPanes(isHome: boolean) {
    const next = current;
    drawn = area;
    waiting = false;
    placeTabs();
    const groups = beside() ? groupsOf(area.tree) : [];
    if (groups.length > 1) frame.dataset.beside = "";
    else delete frame.dataset.beside;
    const shown = isHome ? [next] : [panes[0].id, ...(groups.length ? groups.map((group) => group.active!) : [next])];
    // Keep both composers alive across tab changes, including pending attachments, and what the tree, a terminal and Changes hold, as upstream's `keepMounted`.
    const kept = isHome ? [] : [panes[0].id, CHAT, ...[panes[2], panes[3], panes[5]].map((p) => p.id).filter((id) => groupOf(area.tree, id))];
    for (const [id, entry] of mounted) {
      if (shown.includes(id) || kept.includes(id)) entry.slot.hidden = !shown.includes(id);
      else {
        mounted.delete(id);
        entry.dispose();
        entry.slot.remove();
      }
    }
    for (const id of new Set(shown)) {
      if (mounted.has(id)) continue;
      if (id !== CHAT && id !== panes[0].id && !isHome && unread()) {
        waiting = true;
        continue;
      }
      const slot = el("div", { className: "roam-pane", dataset: { roamPane: id } });
      // The chat comes before what stands beside it.
      if (id === CHAT) stage.insertBefore(slot, stage.children[1] ?? null);
      else stage.append(slot);
      if (id === CHAT) slot.append(connect);
      const path = paneOf(id)?.path;
      const around: Cleanup[] = [];
      if (id === CHAT) around.push(plugged("transcript", (host) => slot.append(host)));
      around.push(path ? mount(slot, FILE_VIEW, undefined, [path]) : mount(slot, id));
      if (id === CHAT) around.push(plugged("composer", (host) => slot.append(host)));
      if (id === HOME) around.push(plugged("home", (host) => slot.append(host)));
      mounted.set(id, { slot, dispose: () => { for (const dispose of around) dispose(); } });
    }
    if (tabs.parentNode) grid.paint(!beside());
  }

  const isChat = (hash: string, chat: string) => !!chat && /^#\/(durable|session)\/[^/]+$/.test(readAddress(hash).base) && readAddress(hash).base.endsWith(`/${encodeURIComponent(chat)}`);

  /** The view beside a chat that the address names by `side`. */
  function addressPane([part, ...piece]: readonly string[]): Pane | undefined {
    const named = part === "file" ? filePane(piece.join("/")) : panes.find((p) => p.action === part);
    return named && known(named.id) ? named : undefined;
  }

  /** The address of what shows, without the sheet over it. */
  function pageAddress(): string {
    const state = shell.getState();
    const id = state.activeDurableId || state.activeSessionId;
    if (state.activeRoute === "home") return "";
    if (pane === panes[0] || !id) return "#/coding";
    const side = !closable(pane) ? "" : `/~side${written("", pane.path ? ["file", ...pane.path.split("/")] : [pane.action])}`;
    return `#/${state.activeDurableId ? "durable" : "session"}/${encodeURIComponent(id)}${side}`;
  }

  /** Home, what Coding starts, each chat with the view beside it and each sheet have an address of their own, so a
   * reload and Back return to them. */
  function keepAddress() {
    const how = step;
    step = "push";
    const page = pageAddress();
    const over = written("~", panel?.words.length ? panel.words : wanted);
    const next = page + (over && (page ? over : `#${over}`));
    if (next === address) return;
    const from = address;
    address = next;
    const { pathname, search, hash } = window.location;
    const query = new URLSearchParams(search);
    const link = asked.some((key) => query.has(key));
    const was = from === undefined ? undefined : readAddress(from);
    // Closing a sheet opened from this page goes back to it.
    below = over && was && !was.sheet.length && !link ? page : over && was ? below : undefined;
    if (from === undefined && (link || hash.startsWith("#/session/"))) return;
    // What the address already says was opened from it: a reload, a link or Back.
    if (next === hash && !link) return;
    // A place's page and what a link asked for once are left behind; the rest of the query stays.
    for (const key of asked) query.delete(key);
    const url = (pathname.startsWith("/w/") ? "/" : pathname) + (query.size ? `?${query}` : "") + next;
    // Going back to a deleted chat finds nothing, and to a link asks again.
    const gone = from?.startsWith("#/durable/") && page === "#/coding" && !chatOf;
    // What is opened from a sheet takes its place.
    if (from === undefined || gone || link || how === "replace" || was!.sheet.length) window.history.replaceState(null, "", url);
    else window.history.pushState(null, "", url);
  }

  /** Back and Forward to Home, to what Coding starts, to a view beside the open chat or to a sheet; the shell opens
   * another chat's address. */
  function followAddress() {
    const { pathname, search, hash } = window.location;
    const query = new URLSearchParams(search);
    if (hash === address || pathname.startsWith("/w/") || asked.some((key) => query.has(key))) return;
    const { page, side, sheet: over } = readAddress(hash);
    wanted = over;
    below = undefined;
    if (page === pageAddress()) {
      closePanel();
      sync();
    } else if (!page) goHome();
    else if (page === "#/coding") startNew();
    else if (isChat(hash, chatOf ?? "")) selectPane(addressPane(side) ?? panes[1]);
  }

  // The tabs stand over the columns they are of; a phone keeps them on a line of their own. What Coding starts, its
  // settings and its inbox have none.
  function placeTabs() {
    if (current === HOME || pane === panes[0]) grid.leave();
    else if (tabs.parentNode !== frame) frame.insertBefore(tabs, main);
  }

  /** The columns stand side by side while the window has room for them. */
  function placeChat() {
    if (!disposed && current && current !== HOME) showPanes(false);
  }

  function keydown(ev: KeyboardEvent) {
    if (ev.isComposing || ev.defaultPrevented) return;
    const key = ev.key.toLowerCase();
    const mod = ev.ctrlKey || ev.metaKey;
    const active = document.activeElement as HTMLElement | null;
    // These take the key themselves: a shortcut being recorded, and Escape in the model list, a name being changed or a dialog.
    if (active?.closest(key === "escape" ? "[data-gcs-recording], .gap-picker-popup, [data-me-edited], dialog[open]" : "[data-gcs-recording]")) return;
    let run: Cleanup;
    if (mod && !ev.altKey && key === "k") run = openPalette;
    else if ((mod && key === "/") || (!mod && !ev.altKey && key === "?" && !active?.isContentEditable && !/^(INPUT|SELECT|TEXTAREA)$/.test(active?.tagName ?? ""))) run = help;
    else if (mod && !ev.shiftKey && !ev.altKey && /^[1-4]$/.test(key)) run = () => (key === "1" ? startNew() : selectPane(panes[Number(key) - 1]));
    else if (mod && !ev.shiftKey && !ev.altKey && key === "i") run = toggleInspector;
    else if (key === "escape" && panel && !active?.closest("[data-tour-stage], .pg-cs-sheet-backdrop, .pt-sheet-backdrop")) run = dismiss;
    else if (key === "escape" && menu) run = () => closeMenu(true);
    else if ((key === "arrowdown" || key === "arrowup") && menu?.node.contains(active)) {
      const items = (Array.from(menu.node.children) as HTMLButtonElement[]).filter((item) => !item.disabled);
      run = () => items[(items.indexOf(active as HTMLButtonElement) + (key === "arrowdown" ? 1 : items.length - 1)) % items.length].focus();
    }
    else if (key === "escape" && !panel && projectsOpen) run = () => { setProjects(false); drawer.focus(); };
    else if (key === "escape" && inspectorCleanup && active?.closest("[data-roam-inspector]")) run = () => { hideInspector(); focusAdd(); };
    else if (key === "tab" && panel) {
      const scope = panel.backdrop.querySelector(".pg-cs-sheet-backdrop, .pt-sheet-backdrop") ?? panel.backdrop;
      const focusable = Array.from(scope.querySelectorAll<HTMLElement>("button, input, select, textarea, a[href], [tabindex]"))
        .filter((n) => n.tabIndex >= 0 && !n.matches(":disabled") && n.getClientRects().length);
      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      if (ev.shiftKey && active === first) run = () => last.focus();
      else if (!ev.shiftKey && active === last) run = () => first.focus();
      else return;
    } else return;
    ev.preventDefault();
    ev.stopImmediatePropagation();
    run();
  }

  const handlers: Record<string, (detail: { section?: string; viewId?: string; provider?: string; thing?: string; part?: string; tab?: string; kind?: string; path?: string; pending?: boolean; address?: boolean }) => void> = {
    "registry-changed": ({ kind }) => { if (kind === "chromeToolbar") refreshToolbar(); },
    // The sidebar stands beside every pane; what it opens is drawn in the coding pane.
    coding: () => { if (current === HOME || pane !== panes[0]) selectPane(panes[0]); },
    me: ({ section }) => account(section),
    panel: ({ viewId, provider, thing, part }) => { if (viewId) openView(viewId, provider, thing, part); },
    "open-inspector": ({ viewId, tab }) => {
      if (!viewId || viewId === INSPECTOR) {
        const id = !tab || tab === "files" ? "files-pane" : admin.get(tab) ?? aliases[tab] ?? tab;
        showInspector(id);
      } else showInspector(legacyViews.get(viewId) ?? viewId);
    },
    "open-admin": ({ tab }) => {
      const id = admin.get(tab || "plugins");
      if (id) openView(id);
      else settings();
    },
    "toggle-inspector": toggleInspector,
    "toggle-sidebar": () => showRail(true),
    "open-palette": openPalette,
    "open-shortcuts": help,
    "close-drawer": () => { setProjects(false); if (panel?.id === "sessions") closePanel(); },
    // The address may have said which view of the chat shows.
    "session-loading": () => {
      if (arrived === undefined || arrived !== window.location.hash) selectPane(panes[1]);
      arrived = undefined;
    },
    chat: ({ address: followed }) => (followed ? followAddress() : selectPane(panes[1])),
    // A file opens in a tab of its own: a preview, which the next one takes the place of, until it is kept.
    "open-file": ({ path, pending }) => { if (path && find(FILE_VIEW)) selectPane(filePane(path), { pending: pending !== false }); },
  };
  const listen = (ev: Event) => {
    const key = ev.type.slice("pig-roam:".length);
    if (key.startsWith("open-")) ev.stopImmediatePropagation();
    handlers[key]((ev as CustomEvent).detail ?? {});
  };
  window.addEventListener("keydown", keydown, true);
  window.addEventListener("popstate", followAddress);
  for (const key of Object.keys(handlers)) window.addEventListener(`pig-roam:${key}`, listen, true);
  const unsubscribe = shell.subscribe(sync);
  wide?.addEventListener("change", placeChat);
  sync();
  return () => {
    disposed = true;
    stopWaiting();
    stopEggs();
    update.stop();
    unsubscribe();
    wide?.removeEventListener("change", placeChat);
    window.removeEventListener("keydown", keydown, true);
    window.removeEventListener("popstate", followAddress);
    for (const key of Object.keys(handlers)) window.removeEventListener(`pig-roam:${key}`, listen, true);
    closePanel(false);
    hideInspector();
    refreshToolbar();
    grid.dispose();
    for (const entry of mounted.values()) entry.dispose();
    for (const dispose of strips) dispose();
    frame.remove();
  };
}
