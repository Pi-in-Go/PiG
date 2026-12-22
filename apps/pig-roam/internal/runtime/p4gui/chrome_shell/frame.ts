import type { ViewContext } from "@pig-roam/app/v1/web";
import { mountSessions } from "./sessions.ts";
import { el, safeStorageRemove } from "./types.ts";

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
const panes = [
  { id: "gui-coding-app", action: "coding", label: "Coding" },
  { id: "gui-transcript-session", action: "transcript", label: "Transcript" },
  { id: "files-prompt-main", action: "files", label: "Files" },
  { id: "pi.terminals.pane", action: "terminals", label: "Terminals" },
] as const;
type Pane = (typeof panes)[number];
type Cleanup = () => void;
type Action = { label: string; run: () => void; shortcut?: string; keywords?: string };

const paths = {
  apps: "M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z",
  home: "m3 10 9-7 9 7v10H3zM9 20v-7h6v7",
  coding: "m7 7-5 5 5 5m10-10 5 5-5 5M14 4l-4 16",
  transcript: "M4 4h16v13H9l-5 4zM8 9h8m-8 4h5",
  files: "M3 6a2 2 0 0 1 2-2h5l2 3h7a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z",
  terminals: "m4 6 6 6-6 6m9 0h7",
  inspector: "M3 4h18v16H3zM14 4v16",
  drawer: "M3 6h18M3 12h18M3 18h18",
  sessions: "M4 6a9 9 0 1 1-1 9M4 2v5h5m3 0v5l3 2",
  things: "M2 7l10-5 10 5-10 5zM2 12l10 5 10-5M2 17l10 5 10-5",
  notes: "M5 3h14v13l-5 5H5zM14 21v-5h5M8 8h8m-8 4h5",
  keys: "M14 13a6 6 0 1 0-3-3l-8 8v3h4v-3h3v-2zM17 7h.1",
  policy: "M12 2l8 3v6q0 7-8 11-8-4-8-11V5zM8 11l3 3 5-5",
  palette: "M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0Zm-2 5 6 6",
  me: "M16 8a4 4 0 1 1-8 0 4 4 0 1 1 8 0ZM4 21a8 7 0 0 1 16 0",
  dark: "M21 13A9 9 0 0 1 11 3a9 9 0 1 0 10 10Z",
  light: "M16 12a4 4 0 1 1-8 0 4 4 0 1 1 8 0ZM12 2v2m0 16v2M2 12h2m16 0h2M5 5l1 1m12 12 1 1M5 19l1-1M18 6l1-1",
  close: "m6 6 12 12M18 6 6 18",
  plugins: "M4 4h6a3 3 0 1 1 6 0h4v6a3 3 0 1 1 0 6v4h-6a3 3 0 1 0-6 0H4v-6a3 3 0 1 0 0-6z",
  settings: "M4 6h9m4 0h3M4 12h3m4 0h9M4 18h9m4 0h3M13 4v4M7 10v4m6 2v4",
  help: "M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0ZM9 9a3 3 0 1 1 5 2c-1 1-2 1-2 3m0 3h.01",
};

function icon(name: keyof typeof paths) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("aria-hidden", "true");
  const path = document.createElementNS(ns, "path");
  path.setAttribute("d", paths[name]);
  svg.appendChild(path);
  return svg;
}

function button(action: string, label: string, run: () => void, glyph?: keyof typeof paths | "brand", compact = false) {
  const b = el("button", {
    className: compact ? "roam-button roam-icon" : "roam-button",
    attrs: { type: "button", title: label, "aria-label": label, "data-roam-action": action },
  });
  if (glyph === "brand") b.append(el("img", { attrs: { src: "/logo.png", alt: "" } }));
  else if (glyph) b.append(icon(glyph));
  if (!compact) b.append(el("span", { text: label }));
  b.addEventListener("click", () => {
    // Pointer activation does not always focus buttons (notably in Safari).
    if (document.activeElement !== b) b.focus({ preventScroll: true });
    run();
  });
  return b;
}

function palette(body: HTMLElement, actions: Action[], close: Cleanup) {
  const search = el("input", { attrs: { type: "search", placeholder: "Search commands and views", "aria-label": "Search commands and views" } });
  const results = el("div", { className: "roam-results" });
  body.append(search, results);
  let selected = 0;
  let rows: HTMLButtonElement[] = [];
  const select = (index: number) => {
    rows[selected]?.removeAttribute("aria-current");
    selected = index;
    rows[index]?.setAttribute("aria-current", "true");
    rows[index]?.scrollIntoView({ block: "nearest" });
  };
  const filter = () => {
    const words = search.value.trim().toLowerCase().split(/\s+/);
    rows = [];
    for (const action of actions) {
      const match = `${action.label} ${action.keywords ?? ""}`.toLowerCase();
      if (!words.every((word) => match.includes(word))) continue;
      const row = button("command", action.label, () => { close(); action.run(); });
      if (action.shortcut) row.append(el("kbd", { text: action.shortcut }));
      rows.push(row);
    }
    if (!rows.length) results.replaceChildren(el("p", { text: "No matching commands", attrs: { role: "status" } }));
    else {
      results.replaceChildren(...rows);
      select(0);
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
// painted with the browser's own controls first and then moves. A sheet that fails or stalls does not hide it.
function showStyled(frame: HTMLElement): Cleanup {
  const waiting = new Set(Array.from(document.querySelectorAll<HTMLLinkElement>('link[rel="stylesheet"]')).filter((link) => !link.sheet && !link.disabled));
  if (!waiting.size) return () => {};
  frame.hidden = true;
  const show = () => {
    clearTimeout(timer);
    frame.hidden = false;
  };
  const timer = setTimeout(show, 1000);
  for (const link of waiting) {
    const settled = () => { if (waiting.delete(link) && !waiting.size) show(); };
    link.addEventListener("load", settled, { once: true });
    link.addEventListener("error", settled, { once: true });
  }
  return () => clearTimeout(timer);
}

export function mountFrame(container: HTMLElement, { shell }: ViewContext, preferences: (host: HTMLElement) => Cleanup): Cleanup {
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
  const tools = views.filter((v) => v.slot === "inspector" && !panes.some((p) => p.id === v.id));
  const oauth = tools.find((v) => v.pluginName === "@pig-roam/gui-auth-providers" && /oauth/i.test(v.id));
  const frame = el("div", { className: "roam-frame", attrs: { "data-frame": "", "data-area": "main" } });
  const header = el("header", { className: "roam-header pig-roam-chrome-bar", attrs: { "data-title-bar": "", "data-top-bar": "" } });
  const main = el("main", { className: "roam-main", dataset: { slot: "main" } });
  const tabs = el("nav", { className: "roam-tabs", attrs: { "aria-label": "Workspace panes" } });
  const workspace = el("div", { className: "roam-workspace" });
  const stage = el("div", { className: "roam-stage" });
  const inspector = el("aside", { className: "roam-inspector", attrs: { "aria-label": "Inspector" } });
  const picker = el("select", { attrs: { "aria-label": "Inspector view", "data-roam-inspector-picker": "" } });
  const inspectorBody = el("div", { className: "roam-inspector-body" });
  const title = el("span", { className: "roam-title" });
  let pane: Pane = panes[0];
  let current = "";
  const mounted = new Map<string, { slot: HTMLElement; dispose: Cleanup }>();
  let inspectorCleanup: Cleanup | undefined;
  let panel: { id: string; backdrop: HTMLElement; origin: HTMLElement | null; dispose?: Cleanup } | undefined;
  let theme = "";
  let disposed = false;

  function mount(parent: HTMLElement, id: string, provider?: string): Cleanup {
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
      const ctx = { shell, state: shell.getState(), slot: view.slot, pluginName: view.pluginName, provider };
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

  // Whether the focus is on a control of the frame that is mounted and shown.
  function hasFocus() {
    let node = document.activeElement as HTMLElement | null;
    while (node && node !== frame && !node.hidden) node = node.parentNode as HTMLElement | null;
    return node === frame;
  }

  // A closed view takes the focus with it: go to the control of the page that is shown.
  function rescueFocus() {
    if (!hasFocus()) (current === HOME ? home : paneButtons[panes.indexOf(pane)]).focus({ preventScroll: true });
  }

  function closePanel(restore = true) {
    if (!panel) return;
    const previous = panel;
    panel = undefined;
    previous.dispose?.();
    previous.backdrop.remove();
    header.inert = main.inert = false;
    for (const trigger of [apps, me, drawer]) trigger.setAttribute("aria-expanded", "false");
    if (restore) {
      previous.origin?.focus({ preventScroll: true });
      rescueFocus();
    }
    if (!disposed && find(previous.id)) {
      window.dispatchEvent(new CustomEvent("pig-roam:panel-closed", { detail: { viewId: previous.id } }));
    }
  }

  function sheet(id: string, label: string, provider?: string) {
    const origin = panel?.origin ?? (document.activeElement as HTMLElement | null);
    closePanel(false);
    const backdrop = el("div", { className: "roam-backdrop", dataset: { roamBackdrop: id } });
    const dialog = el("section", { className: "roam-panel", attrs: { role: "dialog", "aria-modal": "true", "aria-label": label }, dataset: { roamPanel: id, roamProvider: provider } });
    const head = el("div", { className: "roam-panel-head" });
    const close = button("close", "Close", () => closePanel(), "close", true);
    const body = el("div", { className: "roam-panel-body" });
    head.append(el("h2", { text: label }), close);
    dialog.append(head, body);
    backdrop.append(dialog);
    backdrop.addEventListener("click", (ev) => { if (ev.target === backdrop) closePanel(); });
    frame.append(backdrop);
    header.inert = main.inert = true;
    for (const trigger of [apps, me, drawer]) {
      if (trigger.dataset.roamAction === id) trigger.setAttribute("aria-expanded", "true");
    }
    panel = { id, backdrop, origin };
    close.focus({ preventScroll: true });
    return body;
  }

  function openView(requested: string, provider?: string, thing?: string) {
    if (requested === "workspace-rail") {
      selectPane(panes[0]);
      hideInspector();
      setProjects(projects.getClientRects().length > 0);
      expandRail();
      return;
    }
    if (requested === SESSIONS || requested === "sessions") {
      if (panel?.id === "sessions") return;
      const body = sheet("sessions", "Sessions");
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
    const body = sheet(id, label, provider);
    if (provider) {
      panel!.backdrop.dataset.roamProvider = provider;
      const names: Record<string, string> = { "github-copilot": "GitHub Copilot", anthropic: "Claude", "openai-codex": "ChatGPT" };
      const name = names[provider] || provider;
      body.append(el("p", { className: "roam-provider-note", text: oauth ? `Sign in with ${name}` : `${name} sign-in isn’t available on this server. You can configure an API key instead.` }));
      body.append(button("keys", "Providers & API keys", () => openView(PROVIDERS)));
    }
    const unmount = mount(body, id, provider);
    // The Things view fetches its rows after mount. Reveal the requested row
    // without triggering the row's edit sheet or following a data-supplied URL.
    if (id === "p4-gui-things" && thing) {
      const selector = `[data-things-row="${CSS.escape(thing)}"]`;
      const observer = new MutationObserver(reveal);
      function reveal() {
        const row = body.querySelector<HTMLElement>(selector);
        if (!row) return;
        observer.disconnect();
        row.setAttribute("aria-current", "true");
        row.scrollIntoView({ block: "nearest" });
        row.focus({ preventScroll: true });
      }
      observer.observe(body, { childList: true, subtree: true });
      reveal();
      panel!.dispose = () => { observer.disconnect(); unmount(); };
    } else panel!.dispose = unmount;
  }

  function goHome() {
    closePanel();
    pane = panes[0];
    shell.setRoute("home");
  }

  function selectPane(next: Pane) {
    closePanel();
    pane = next;
    if (shell.getState().activeRoute !== "coding") shell.setRoute("coding");
    else sync();
  }

  function hideInspector() {
    const focused = hasFocus();
    inspectorCleanup?.();
    inspectorCleanup = undefined;
    inspector.remove();
    inspect.setAttribute("aria-expanded", "false");
    if (focused && !hasFocus()) inspect.focus({ preventScroll: true });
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
    inspect.setAttribute("aria-expanded", "true");
  }

  function toggleInspector() {
    if (inspectorCleanup) hideInspector();
    else showInspector();
  }

  function appMenu(phone = false) {
    const body = sheet(phone ? "drawer" : "apps", phone ? "Navigation" : "Apps");
    body.append(button("home", "Home", goHome, "home"));
    for (const p of panes) body.append(button(p.action, p.label, () => selectPane(p), p.action));
    body.append(
      button("sessions", "Sessions", () => openView(SESSIONS), "sessions"),
      button("things", "Things", () => openView("p4-gui-things"), "things"),
      button("notes", "Notes", () => openView("p4-gui-notes-view"), "notes"),
      button("palette", "All commands and views", openPalette, "palette"),
    );
    if (phone) body.append(button("settings", "Settings", settings, "settings"), button("help", "Help", help, "help"));
    const switcher = shell.getPaletteActions().find((action) => action.id === "switch-workspace");
    if (switcher) body.append(button("workspace", "Switch workspace", () => { closePanel(); switcher.run(); }, "files"));
  }

  function account() {
    const body = sheet("me", "Me");
    body.append(
      button("settings", "Settings", settings, "settings"),
      button("plugins", "Plugins", () => openView(PLUGINS), "plugins"),
      button("keys", "Providers & API keys", () => openView(PROVIDERS), "keys"),
      button("sign-ins", "My sign-ins", () => openView("gui-auth-sign-ins"), "policy"),
      button("help", "Help & shortcuts", help, "help"),
      button("preferences", "Preferences", () => openView("gui-auth-preferences"), "me"),
    );
    if (oauth) body.append(button("oauth", "Connect a provider", () => openView(oauth.id), "keys"));
    const hostname = window.location.hostname;
    if (!["localhost", "127.0.0.1", "::1", "[::1]"].includes(hostname)) {
      const status = el("p", { attrs: { role: "alert" } });
      status.hidden = true;
      const signOut = button("sign-out", "Sign out", async () => {
        status.hidden = true;
        signOut.disabled = true;
        try {
          const response = await shell.fetchResponse("/_p4/sign-out", { method: "POST" });
          if (!response.ok && response.status !== 401) {
            throw new Error(response.status === 403 ? "Sign out through the provider that created this sign-in." : "Could not sign out.");
          }
          safeStorageRemove("p4.sign-in");
          window.location.replace("/_p4/sign-in/owner/");
        } catch (err) {
          status.textContent = err instanceof Error ? err.message : "Could not sign out.";
          status.hidden = false;
          signOut.disabled = false;
        }
      });
      body.append(signOut, status);
    }
  }

  function settings() {
    const body = sheet("settings", "Settings");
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

  function help() {
    const body = sheet("help", "Help & shortcuts");
    body.append(button("tour", "Take a tour", () => openView("gui-onboarding-tour")), button("checklist", "Getting started", () => openView("gui-onboarding-checklist")));
    const list = el("dl", { className: "roam-shortcuts" });
    for (const { keys, description } of [
      { keys: "Cmd/Ctrl + K", description: "Command palette" },
      { keys: "Cmd/Ctrl + 1–4", description: "Coding, Transcript, Files, Terminals" },
      { keys: "Cmd/Ctrl + I", description: "Toggle inspector" },
      { keys: "Escape", description: "Close panel" },
      ...shell.getShortcutHelps().filter(({ keys }) => !/^(cmd|ctrl|mod|cmd\/ctrl)\s*\+\s*k$/i.test(keys)),
    ]) list.append(el("dt", { text: keys }), el("dd", { text: description }));
    body.append(list);
  }

  function openPalette() {
    if (panel?.id === "palette") return closePanel();
    const body = sheet("palette", "Command palette");
    // These actions open a view of the list: one row for both, with the keywords of the action.
    const opens: Record<string, string> = { "commands.keys": "gui-commands-keys", "search.open": "gui-search-panel" };
    const registered = shell.getPaletteActions();
    const covered = new Set(registered.map((action) => opens[action.id]));
    const actions: Action[] = [
      { label: "Home", run: goHome },
      ...panes.map((p, i) => ({ label: p.label, shortcut: `Mod+${i + 1}`, run: () => selectPane(p) })),
      { label: "Sessions", run: () => openView(SESSIONS) },
      { label: "Settings", run: settings },
      { label: "Help & shortcuts", run: help },
      { label: "Toggle inspector", run: toggleInspector },
      { label: "Toggle theme", run: () => shell.toggleTheme() },
      ...tools.filter((v) => !covered.has(v.id)).map((v) => ({ label: v.title, run: () => openView(v.id) })),
    ];
    for (const action of registered) {
      if (action.id === "commands.open" || action.id === "keyboard-shortcuts") continue;
      if (action.id === "pi.terminals.open" || action.id === "pi.terminals.new") {
        actions.push({ ...action, run: () => { selectPane(panes[3]); action.run(); } });
      } else if (action.id === "open-git-diff") {
        actions.push({ ...action, run: () => showInspector("gui-vcs-changes") });
      } else if (opens[action.id]) {
        actions.push({ ...action, run: () => openView(opens[action.id]) });
      } else if (action.id.startsWith("gui-subagents-ops.open-")) {
        actions.push({ ...action, run: () => { action.run(); openView("gui-subagents-ops"); } });
      } else actions.push(action);
    }
    palette(body, actions, closePanel);
  }

  const drawer = button("drawer", "Open navigation", () => appMenu(true), "drawer", true);
  const home = button("home", "PiG Roam", goHome, "brand");
  home.setAttribute("data-pig-roam-brand", "");
  const apps = button("apps", "Apps", () => appMenu(), "apps", true);
  const me = button("me", "Me", account, "me", true);
  me.setAttribute("data-corner-button", "");
  const themeButton = button("theme", "Toggle theme", () => shell.toggleTheme(), undefined, true);
  const inspect = button("inspector", "Inspector", toggleInspector, "inspector", true);
  inspect.setAttribute("aria-expanded", "false");
  inspect.dataset.pigRoamInspectorBtn = "";
  const sessions = button("sessions", "Sessions", () => openView(SESSIONS), "sessions", true);
  const projects = button("projects", "Projects", () => {
    setProjects(!projectsOpen);
    if (projectsOpen) expandRail();
  }, "files", true);
  let projectsOpen = false;
  function expandRail() {
    stage.querySelector<HTMLButtonElement>("[data-coding-sidebar][data-collapsed] [data-coding-collapse]")?.click();
  }
  function setProjects(open: boolean) {
    projectsOpen = open;
    if (open && inspectorCleanup) hideInspector();
    projects.setAttribute("aria-expanded", String(open));
    stage.dataset.projects = open ? "open" : "closed";
  }
  stage.addEventListener("click", (ev) => {
    if (projectsOpen && (ev.target as Element).closest(".pgc-rail-link, [data-coding-new], [data-coding-row-new]")) setProjects(false);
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
  for (const trigger of [apps, me, drawer]) {
    trigger.setAttribute("aria-haspopup", "dialog");
    trigger.setAttribute("aria-expanded", "false");
  }
  end.append(button("palette", "Command palette", openPalette, "palette", true), themeButton, me);
  header.append(drawer, home, apps, title, toolbar, end);
  const paneButtons = panes.map((p) => button(p.action, p.label, () => selectPane(p), p.action));
  tabs.append(projects, sessions, ...paneButtons, inspect);
  inspector.dataset.roamInspector = "";
  const inspectorBar = el("div", { className: "roam-inspector-bar" });
  for (const v of tools) picker.append(el("option", { text: v.title, attrs: { value: v.id } }));
  picker.value = find("files-pane") ? "files-pane" : tools[0]?.id ?? "";
  picker.addEventListener("change", () => showInspector());
  inspectorBar.append(picker, button("close-inspector", "Close inspector", () => { hideInspector(); inspect.focus(); }, "close", true));
  inspector.append(inspectorBar, inspectorBody);
  workspace.append(stage);
  main.append(workspace);
  frame.append(header, main);
  const stopWaiting = showStyled(frame);
  container.replaceChildren(frame);
  refreshToolbar();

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
    const next = isHome ? HOME : pane.id;
    if (theme !== state.theme) {
      theme = state.theme;
      const target = theme === "dark" ? "light" : "dark";
      themeButton.title = `Switch to ${target} theme`;
      themeButton.setAttribute("aria-label", themeButton.title);
      themeButton.replaceChildren(icon(target));
      document.documentElement.dataset.colorScheme = theme;
    }
    const text = isHome ? "" : state.activeSessionTitle || state.cwd || "";
    if (title.textContent !== text) title.textContent = text;
    connect.hidden = !!state.models?.length || !!state.activeModel;
    if (next === current) return;
    current = next;
    const focused = hasFocus();
    projects.hidden = next !== panes[0].id;
    setProjects(false);
    closePanel();
    frame.dataset.route = isHome ? "home" : "coding";
    if (isHome) {
      hideInspector();
      tabs.remove();
      pane = panes[0];
    } else if (!tabs.parentNode) main.replaceChildren(tabs, workspace);
    paneButtons.forEach((b, i) => b.setAttribute("aria-current", panes[i].id === next ? "page" : "false"));
    // Keep both composers alive across tab changes, including pending attachments.
    for (const [id, entry] of mounted) {
      if (id === next || (!isHome && (id === panes[0].id || id === panes[1].id))) {
        entry.slot.hidden = id !== next;
      } else {
        mounted.delete(id);
        entry.dispose();
        entry.slot.remove();
      }
    }
    if (!mounted.has(next)) {
      const slot = el("div", { className: "roam-pane" });
      stage.append(slot);
      if (next === panes[1].id) slot.append(connect);
      mounted.set(next, { slot, dispose: mount(slot, next) });
    }
    if (focused) rescueFocus();
  }

  function keydown(ev: KeyboardEvent) {
    if (ev.isComposing || ev.defaultPrevented) return;
    const key = ev.key.toLowerCase();
    const mod = ev.ctrlKey || ev.metaKey;
    const active = document.activeElement as HTMLElement | null;
    // These take the key themselves: a shortcut being recorded, and Escape in the model list.
    if (active?.closest(key === "escape" ? "[data-gcs-recording], .gap-picker-popup" : "[data-gcs-recording]")) return;
    let run: Cleanup;
    if (mod && !ev.altKey && key === "k") run = openPalette;
    else if ((mod && key === "/") || (!mod && !ev.altKey && key === "?" && !active?.isContentEditable && !/^(INPUT|SELECT|TEXTAREA)$/.test(active?.tagName ?? ""))) run = help;
    else if (mod && !ev.shiftKey && !ev.altKey && /^[1-4]$/.test(key)) run = () => selectPane(panes[Number(key) - 1]);
    else if (mod && !ev.shiftKey && !ev.altKey && key === "i") run = toggleInspector;
    else if (key === "escape" && panel && !active?.closest("[data-tour-stage], .pg-cs-sheet-backdrop")) run = closePanel;
    else if (key === "escape" && !panel && projectsOpen) run = () => { setProjects(false); projects.focus(); };
    else if (key === "escape" && inspectorCleanup && active?.closest("[data-roam-inspector]")) run = () => { hideInspector(); inspect.focus(); };
    else if (key === "tab" && panel) {
      const scope = panel.backdrop.querySelector(".pg-cs-sheet-backdrop") ?? panel.backdrop;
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

  const handlers: Record<string, (detail: { viewId?: string; provider?: string; thing?: string; tab?: string; kind?: string }) => void> = {
    "registry-changed": ({ kind }) => { if (kind === "chromeToolbar") refreshToolbar(); },
    panel: ({ viewId, provider, thing }) => { if (viewId) openView(viewId, provider, thing); },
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
    "toggle-sidebar": () => panel?.id === "drawer" ? closePanel() : appMenu(true),
    "open-palette": openPalette,
    "open-shortcuts": help,
    "close-drawer": () => { if (panel?.id === "drawer" || panel?.id === "sessions") closePanel(); },
    "session-loading": () => selectPane(panes[1]),
  };
  const listen = (ev: Event) => {
    const key = ev.type.slice("pig-roam:".length);
    if (key.startsWith("open-")) ev.stopImmediatePropagation();
    handlers[key]((ev as CustomEvent).detail ?? {});
  };
  window.addEventListener("keydown", keydown, true);
  for (const key of Object.keys(handlers)) window.addEventListener(`pig-roam:${key}`, listen, true);
  const unsubscribe = shell.subscribe(sync);
  sync();
  return () => {
    disposed = true;
    stopWaiting();
    unsubscribe();
    window.removeEventListener("keydown", keydown, true);
    for (const key of Object.keys(handlers)) window.removeEventListener(`pig-roam:${key}`, listen, true);
    closePanel(false);
    hideInspector();
    refreshToolbar();
    for (const entry of mounted.values()) entry.dispose();
    frame.remove();
  };
}
