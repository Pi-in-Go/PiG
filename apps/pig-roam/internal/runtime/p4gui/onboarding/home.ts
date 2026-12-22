import { fetchHome, type HomeProject, type HomeThing } from "./api_client.ts";
import { onboardingMessages } from "./messages.ts";
import { btn, el, replaceAll, type ProvidersConfigResponse, type ShellLike } from "./types.ts";

interface HomeShell extends Pick<ShellLike, "apiFetch"> {
  getState(): { activeRoute: string };
  setRoute(route: "coding"): void;
  selectProject(folder: string): Promise<string>;
}

const providersView = "gui-auth-providers-hub";
const thingsView = "p4-gui-things";
const signIns = [
  ["copilot", "GitHub Copilot", "github-copilot"],
  ["claude", "Claude", "anthropic"],
  ["chatgpt", "ChatGPT", "openai-codex"],
] as const;

export function openRoamPanel(viewId: string, provider?: string): void {
  const detail = provider ? { viewId, provider } : { viewId };
  window.dispatchEvent(new CustomEvent("pig-roam:panel", { detail }));
}

const glyphs = {
  coding: "M5 4h14q3 0 3 3v10q0 3-3 3H5q-3 0-3-3V7q0-3 3-3ZM2 8h20M6 11l3 3-3 3m6 0h5",
  things: "M12 2 2 7l10 5 10-5-10-5ZM2 12l10 5 10-5M2 17l10 5 10-5",
  keys: "M13 14a6 6 0 1 0-3-3l-7 7v3h4v-3h3v-2l3-2ZM16 8h.1",
  copilot: "M4 14q0 5 8 7 8-2 8-7V9q0-6-8-6T4 9ZM4 10q-4 2-2 6h2m16-6q4 2 2 6h-2M5 7q3-2 6 0l-1 4q-5 2-5-4Zm14 0q-3-2-6 0l1 4q5 2 5-4ZM10 15v2m4-2v2",
  claude: "M12 12 3 9m9 3L5 5m7 7L10 2m2 10 3-10m-3 10 7-7m-7 7 10-3m-10 3 10 2m-10-2 7 6m-7-6 3 10m-3-10-2 10m2-10-7 7m7-7L2 15",
  chatgpt: "M8 14V7a5 5 0 0 1 9-3M8 9l6-4a5 5 0 0 1 7 7M12 7l6 4a5 5 0 0 1-2 9m0-10v7a5 5 0 0 1-9 3m9-5-6 4a5 5 0 0 1-7-7m9 5-6-4a5 5 0 0 1 2-9",
  tour: "M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0ZM16 8l-2.5 5.5L8 16l2.5-5.5Z",
  checklist: "M3 6l2 2 4-4M3 16l2 2 4-4M13 6h8M13 16h8",
  refresh: "M20 5v6h-6M4 19v-6h6m10-2a8 8 0 0 0-15-3m-1 5a8 8 0 0 0 15 3",
  folder: "M2 7a2 2 0 0 1 2-2h5l3 3h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2Z",
  arrow: "M9 6l6 6-6 6",
  open: "M5 19 19 5M7 5h12v12",
};

function icon(name: keyof typeof glyphs): SVGSVGElement {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("class", `rh-icon rh-${name}`);
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", "1.7");
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("stroke-linejoin", "round");
  const path = document.createElementNS(ns, "path");
  path.setAttribute("d", glyphs[name]);
  svg.append(path);
  return svg;
}

function action(id: string, title: string, cls: string, run: () => void, glyph?: keyof typeof glyphs): HTMLButtonElement {
  const control = btn("", cls, run);
  control.dataset.roamAction = id;
  if (glyph) control.append(icon(glyph));
  control.append(el("span", "rh-label", title));
  return control;
}

function providerRow(id: "keys" | "copilot" | "claude" | "chatgpt", title: string, provider?: string) {
  const control = action(id, title, "rh-provider", () => openRoamPanel(providersView, provider), id);
  control.append(icon("arrow"));
  return control;
}

function showProviders(column: HTMLElement, config: ProvidersConfigResponse, first: boolean, oauth: boolean, toggle: () => void): void {
  const title = el("h2", "rh-heading", first ? "Choose a model provider" : "Models");
  if (first) {
    const choices = el("div", "rh-choices");
    choices.append(providerRow("keys", "Use an API key"));
    const or = el("p", "rh-divider", oauth ? "Or sign in with" : "Sign-in unavailable on this server");
    choices.append(or);
    for (const [id, label, provider] of signIns) choices.append(providerRow(id, label, provider));
    replaceAll(column, title, choices, action("dismiss", "Set up later", "rh-link", toggle));
    return;
  }

  const model = config.defaultModel?.trim() || config.slots?.find(slot => slot.role === "coding")?.model;
  const count = config.availableModelsCount;
  const summary = el("div", "rh-models");
  if (model) summary.append(el("strong", "rh-model", model));
  if (count !== undefined) {
    summary.append(el("p", "rh-note", `${count} ${count === 1 ? "model" : "models"} available`));
  } else if (!model) {
    summary.append(el("p", "rh-note", "No default model selected"));
  }
  replaceAll(column, title, summary, providerRow("keys", "Providers & API keys"),
    action("setup", "Show setup options", "rh-link", toggle));
}

function openThing(thing: HomeThing, shell: HomeShell): void {
  // These are stored view names, not navigation URLs or arbitrary plugin IDs.
  if (thing.kind === "sessions.index") return openRoamPanel("pig-roam.sessions.rail");
  switch (thing.route) {
    case "coding": return shell.setRoute("coding");
    case "notes": return openRoamPanel("p4-gui-notes-view");
    case "plugins": return openRoamPanel("gui-chrome-shell.plugins");
    default:
      window.dispatchEvent(new CustomEvent("pig-roam:panel", { detail: { viewId: thingsView, thing: thing.id } }));
  }
}

// `expanded` holds the titles of the lists shown in full: a reload keeps them so.
function launchList<T>(title: string, items: readonly T[] | undefined, row: (item: T) => HTMLButtonElement, expanded: Set<string>): HTMLElement {
  const list = el("section", "rh-list");
  list.dataset.launchList = title.toLowerCase();
  list.append(el("h2", "rh-list-title", title));
  if (!items) {
    list.append(el("p", "rh-note", `Couldn’t load ${title.toLowerCase()}.`));
  } else if (!items.length) {
    list.append(el("p", "rh-note", title === "Projects" ? "Open Coding to start a project." : "Open Things to add your first item."));
  } else {
    const limit = expanded.has(title) ? items.length : 3;
    for (let i = 0; i < Math.min(items.length, limit); i++) list.append(row(items[i]!));
    if (items.length > limit) {
      const more = btn(`Show ${items.length - limit} more`, "rh-link", () => {
        expanded.add(title);
        more.remove();
        const next = row(items[limit]!);
        list.append(next);
        for (let i = limit + 1; i < items.length; i++) list.append(row(items[i]!));
        next.focus();
      });
      more.dataset.roamAction = `more-${list.dataset.launchList}`;
      list.append(more);
    }
  }
  return list;
}

export function renderHome(container: HTMLElement, shell: HomeShell): () => void {
  const home = el("section", "roam-home");
  home.dataset.roamHome = "";
  home.dataset.roamMode = "loading";
  home.setAttribute("aria-label", "Home");
  const page = el("div", "rh-page");
  const hero = el("div", "rh-hero");
  const brand = el("h1", "rh-brand");
  const logo = el("img", "rh-pig");
  logo.alt = "";
  logo.src = "/logo.png";
  brand.append(logo, el("span", "rh-wordmark", "PiG Roam"));
  const greeting = el("p", "rh-greeting", "Welcome. Where would you like to start?");
  hero.append(brand, greeting);

  const stage = el("div", "rh-stage");
  const tiles = el("nav", "rh-tiles");
  tiles.setAttribute("aria-label", "Quick start");
  const coding = action("coding", "Coding", "rh-tile", () => shell.setRoute("coding"), "coding");
  coding.append(el("span", "rh-note", "Projects and sessions"), icon("open"));
  const things = action("things", "Things", "rh-tile", () => openRoamPanel(thingsView), "things");
  things.append(el("span", "rh-note", "Workspaces and people"), icon("open"));
  tiles.append(coding, things);
  const providers = el("section", "rh-providers");
  providers.append(el("p", "rh-note", onboardingMessages.loading));
  const launchers = el("div", "rh-launchers");
  const status = el("p", "rh-notice");
  status.setAttribute("role", "status");
  stage.append(tiles, providers, launchers);

  let request: AbortController | undefined;
  let opening = false;
  let showSetup = false;
  let dismissed: boolean | undefined;
  let configured = false;
  const expanded = new Set<string>();
  const projectRow = (project: HomeProject) => {
    const button = btn("", "rh-row", async () => {
      if (opening) return;
      opening = true;
      button.disabled = true;
      status.textContent = "Opening project…";
      try {
        await shell.selectProject(project.folder);
        status.textContent = "";
        if (request && home.dataset.roamMode !== "refused" && shell.getState().activeRoute === "home") {
          shell.setRoute("coding");
        }
      } catch {
        status.textContent = "Couldn’t open this project. Check that the folder is available.";
      } finally {
        opening = false;
        button.disabled = false;
      }
    });
    button.dataset.roamProject = project.id;
    button.disabled = !project.folder;
    button.append(icon("folder"), el("span", "rh-label", project.name),
      project.folder ? icon("arrow") : el("span", "rh-note", "No folder"));
    return button;
  };
  const thingRow = (thing: HomeThing) => {
    const button = btn("", "rh-row", () => openThing(thing, shell));
    button.dataset.roamThing = thing.id;
    button.append(icon("things"), el("span", "rh-label", thing.name), icon("arrow"));
    return button;
  };

  const refresh = action("refresh", onboardingMessages.refresh, "rh-link", () => void load(), "refresh");
  const checklist = action("checklist", "Setup checklist", "rh-link", () => openRoamPanel("gui-onboarding-checklist"), "checklist");
  const tools = el("nav", "rh-tools");
  tools.setAttribute("aria-label", "Help and setup");
  tools.append(action("tour", onboardingMessages.showAround, "rh-link", () => openRoamPanel("gui-onboarding-tour"), "tour"), checklist, refresh);
  page.append(hero, stage, status, tools);
  home.append(page);
  replaceAll(container, home);

  async function load(): Promise<void> {
    request?.abort();
    request = new AbortController();
    const { signal } = request;
    stage.setAttribute("aria-busy", "true");
    refresh.disabled = true;
    const data = await fetchHome(shell, signal);
    if (signal.aborted) return;
    stage.setAttribute("aria-busy", "false");
    refresh.disabled = false;
    status.textContent = "";
    checklist.disabled = things.disabled = data.refused;
    if (data.refused) {
      home.dataset.roamMode = "refused";
      greeting.textContent = "Welcome to PiG Roam.";
      replaceAll(launchers);
      replaceAll(providers, el("p", "rh-note", data.status === 403
        ? "Only an owner can view this setup."
        : "Sign in again to view your workspace."));
      return;
    }

    const { chrome, projects, config } = data;
    const items = data.things?.filter(item => item.kind !== "home.app" && item.kind !== "coding.workspace" &&
      (!chrome?.homeApp || item.kind !== chrome.homeApp));
    const was = document.activeElement as HTMLElement | null;
    const list = was?.closest(".rh-list") as HTMLElement | null;
    const lost = list?.parentNode === launchers ? list.dataset.launchList : undefined;
    replaceAll(launchers, launchList("Projects", projects, projectRow, expanded), launchList("Things", items, thingRow, expanded));
    if (lost) {
      const buttons = [...launchers.querySelectorAll<HTMLButtonElement>("button")]
        .filter(b => (b.closest(".rh-list") as HTMLElement).dataset.launchList === lost);
      const { roamProject, roamThing, roamAction } = was!.dataset;
      const same = buttons.find(b => b.dataset.roamProject === roamProject && b.dataset.roamThing === roamThing && b.dataset.roamAction === roamAction);
      (same ?? buttons[0] ?? refresh).focus({ preventScroll: true });
    }
    if (!config) {
      home.dataset.roamMode = "error";
      replaceAll(providers, el("p", "rh-note", "Couldn’t load provider settings. Refresh to try again."));
      return;
    }

    const key = `pig-roam:home:setup-dismissed:${chrome?.homePath || "/"}`;
    if (dismissed === undefined) {
      try {
        dismissed = window.localStorage.getItem(key) === "1";
      } catch {
        dismissed = false; // Storage may be blocked; keep the preference for this mount.
      }
    }
    // Fresh installations seed four role slots with no provider or model assigned.
    const previouslyConfigured = configured;
    configured = Boolean(config.defaultModel?.trim() || config.availableModelsCount ||
      config.slots?.some(slot => slot.provider?.trim() || slot.model?.trim()));
    if (configured && !previouslyConfigured) showSetup = false;
    const paint = () => {
      const first = showSetup || (!dismissed && !configured);
      home.dataset.roamMode = first ? "first" : "returning";
      greeting.textContent = first ? "Welcome. Where would you like to start?" : "Welcome back. What would you like to work on?";
      showProviders(providers, config, first, !!container.dataset.roamOauth, () => {
        dismissed = first;
        showSetup = !first;
        try {
          if (dismissed) window.localStorage.setItem(key, "1");
          else window.localStorage.removeItem(key);
        } catch {
          // The in-memory choice is still effective in private browsing.
        }
        paint();
        providers.querySelector<HTMLButtonElement>(`[data-roam-action="${first ? "setup" : "keys"}"]`)?.focus();
      });
    };
    const focused = document.activeElement?.closest(".rh-providers") === providers
      ? (document.activeElement as HTMLElement).dataset.roamAction : undefined;
    paint();
    if (focused) {
      const same = providers.querySelector<HTMLButtonElement>(`[data-roam-action="${focused}"]`);
      (same ?? providers.querySelector<HTMLButtonElement>("button"))?.focus({ preventScroll: true });
    }
  }

  const panelClosed = (event: Event) => {
    const { viewId } = (event as CustomEvent<{ viewId: string }>).detail;
    if (viewId === thingsView || viewId === providersView || viewId === "gui-auth-sign-ins" || viewId === container.dataset.roamOauth) void load();
  };
  window.addEventListener("pig-roam:panel-closed", panelClosed);
  void load();
  return () => {
    window.removeEventListener("pig-roam:panel-closed", panelClosed);
    request?.abort();
    request = undefined;
    home.remove();
  };
}
