// Port of apps/p4/plugins/home (first-run.tsx, greeting.tsx, app-tile.tsx, models-act.tsx, defaults-act.tsx,
// provider-choice.tsx): the welcome, the two app tiles, and beside them the act: the provider choice while no model
// reaches a new session, else Models with Session defaults behind it. Both draw one page, so nothing they share moves.

import { fetchHome, type HomeData, type HomeDefaults, type HomePerson } from "./api_client.ts";
import { onboardingMessages } from "./messages.ts";
import { providerMark } from "./provider_mark.ts";
import { type OpenWays, type SignInPress, signInPress } from "./sign_in_press.ts";
import { btn, el, type ModelEntry, replaceAll, type ShellLike } from "./types.ts";

interface HomeShell extends Pick<ShellLike, "apiFetch"> {
  setRoute(route: "coding"): void;
  refreshData?(): Promise<void>;
  setThinkingLevel?(level: string): Promise<void>;
}

const providersView = "gui-auth-providers-hub";
const text = onboardingMessages.home;
/** Offered as rows on a new installation, by provider id: upstream's featured card and its common providers. */
const common = [
  ["openrouter", "OpenRouter"],
  ["anthropic", "Anthropic"],
  ["openai", "OpenAI"],
  ["github-copilot", "GitHub Copilot"],
  ["google", "Google"],
] as const;
/** Those whose own sign-in gives a code to type at the provider's, not its page in a tab. */
const byCode = new Set<string>(["github-copilot"]);
const levels = ["off", "minimal", "low", "medium", "high", "xhigh", "max"];

export function openRoamPanel(viewId: string, provider?: string): void {
  const detail = provider ? { viewId, provider } : { viewId };
  window.dispatchEvent(new CustomEvent("pig-roam:panel", { detail }));
}

const ns = "http://www.w3.org/2000/svg";
const icons = {
  key: "M11 12a4 4 0 1 1-8 0 4 4 0 1 1 8 0Zm0 0h10v3.5M17 12v3M7 12h.01",
  settings: "M15.5 12a3.5 3.5 0 1 1-7 0 3.5 3.5 0 1 1 7 0ZM19 12a7 7 0 1 1-14 0 7 7 0 1 1 14 0ZM12 2.5V5m0 14v2.5M2.5 12H5m14 0h2.5M5.3 5.3 7 7m10 10 1.7 1.7M5.3 18.7 7 17M17 7l1.7-1.7",
  chevron: "m9 6 6 6-6 6",
  check: "m5 12 5 5 9-10",
  add: "M5 12h14M12 5v14",
  device: "M5 4h14v13H5zM2 20h20",
  terminal: "M3 5h18v14H3zM7 9l3 3-3 3M13 15h4",
};

function icon(name: keyof typeof icons): SVGSVGElement {
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("class", `rh-icon rh-icon-${name}`);
  const path = document.createElementNS(ns, "path");
  path.setAttribute("d", icons[name]);
  svg.append(path);
  return svg;
}

/** An app's icon on the brand's pixel grid: five rows of cells, each a palette color (1 to 4) or empty. */
const pixels = {
  coding: ["..1..23..", ".1...2.3.", "1...2...3", ".1.2...3.", "..12..3.."],
  tour: ["..1..", ".1.2.", "3.2.2", ".3.4.", "..4.."],
};

function pixelIcon(name: keyof typeof pixels): SVGSVGElement {
  const rows = pixels[name];
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", `0 0 ${rows[0]!.length * 8 - 1} 39`);
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("class", `rh-pixels rh-pixels-${name}`);
  rows.forEach((row, y) => [...row].forEach((color, x) => {
    if (color === ".") return;
    const cell = document.createElementNS(ns, "rect");
    for (const [key, value] of Object.entries({ x: x * 8, y: y * 8, width: 7, height: 7, class: `rh-c${color}` })) {
      cell.setAttribute(key, String(value));
    }
    svg.append(cell);
  }));
  return svg;
}

function tile(id: keyof typeof pixels, title: string, run: () => void): HTMLButtonElement {
  const control = btn("", "rh-tile", run);
  control.dataset.roamAction = id;
  control.append(pixelIcon(id), el("span", "rh-tile-title", title));
  return control;
}

function mark(content: Node | string): HTMLElement {
  const box = el("span", "rh-mark");
  box.setAttribute("aria-hidden", "true");
  box.append(content);
  return box;
}

function key(title: string, detail?: string): HTMLElement {
  const words = el("span", "rh-key");
  words.append(el("span", "", title));
  if (detail) words.append(el("span", "rh-detail", detail));
  return words;
}

function rowButton(id: string, start: Node | string, words: HTMLElement, run: () => void): HTMLButtonElement {
  const control = btn("", "rh-row", run);
  control.dataset.roamAction = id;
  control.append(mark(start), words);
  control.append(icon("chevron"));
  return control;
}

/** An act's head: the mini square of what it is about, its title, and where it applies. */
function head(glyph: "key" | "settings" | "add", title: string, meta?: string): HTMLElement {
  const line = el("div", "rh-head");
  const mini = el("span", "rh-mini");
  mini.append(icon(glyph));
  line.append(mini, el("h2", "rh-heading", title));
  if (meta) line.append(el("span", "rh-meta", meta));
  return line;
}

const letter = (name: string) => [...name][0]?.toUpperCase() ?? "";

function greeting(me: HomePerson | undefined): HTMLElement[] {
  const name = me?.kind === "person" ? me.name?.trim() : "";
  if (!name) return [el("h1", "rh-welcome", text.welcome)];
  const initial = el("span", "rh-initial", letter(name));
  initial.setAttribute("aria-hidden", "true");
  return [initial, el("h1", "rh-welcome", text.welcomeName(name))];
}

function lockup(): HTMLElement[] {
  const brand = el("h1", "rh-brand");
  const logo = el("img", "rh-pig");
  logo.alt = "";
  logo.src = "/logo.png";
  brand.append(logo, el("span", "rh-wordmark", "PiG Roam"));
  return [brand, el("p", "rh-tagline", text.tagline)];
}

// Animate the actual lockup so the last frame and the resting page are the same elements.
function introduce(home: HTMLElement, page: HTMLElement, person: string): (() => void) | undefined {
  const seen = `pig-roam:home:intro-seen:v1:${person}`;
  try {
    if (!window.localStorage || window.localStorage.getItem(seen)) return;
  } catch {
    // With storage disabled, don't keep replaying an entrance on every visit.
    return;
  }
  page.inert = true;
  page.dataset.homeIntro = "";
  let playing = true;
  function end(remember: boolean) {
    if (!playing) return;
    playing = false;
    home.removeEventListener("click", skip);
    window.removeEventListener("keydown", key);
    delete page.dataset.homeIntro;
    page.inert = false;
    if (remember) {
      try {
        window.localStorage.setItem(seen, "1");
      } catch {
        // A full storage area must not trap the person on the intro.
      }
    }
  }
  function skip(event: Event) {
    event.preventDefault();
    end(true);
  }
  function key(event: KeyboardEvent) {
    if (event.key === "Tab" || event.metaKey || event.ctrlKey || event.altKey) return;
    skip(event);
  }
  // Keep the controls inert through release. A touch can otherwise synthesize a
  // click on the newly revealed tile after the pointerdown that skipped the intro.
  home.addEventListener("click", skip);
  window.addEventListener("keydown", key);
  const animations = page.getAnimations({ subtree: true });
  void Promise.allSettled(animations.map(animation => animation.finished)).then(() => end(true));
  return () => end(false);
}

// The things the floor's sentence names, in its order.
const NAMED_GLYPHS: Partial<Record<string, keyof typeof icons>> = {
  "p4.tools.coding": "terminal",
  "p4.sessions.defaults": "settings",
  "p4.environments.this-device": "device",
};

// Global's floor (home/floor.tsx): fill the last row as fully as possible, with the slot at
// the end of the first row and Session defaults below it, or just before it on a short floor.
function globalFloor(things: NonNullable<HomeData["floor"]>): HTMLElement {
  const map = el("div", "rh-global");
  const floor = el("ol", "rh-floor");
  floor.setAttribute("aria-label", text.global);
  const count = things.length + 1;
  const short = (columns: number) => (columns - count % columns) % columns;
  const columns = short(7) < short(6) ? 7 : 6;
  floor.dataset.floor = String(columns);
  const cells = things.toSorted((a, b) => a.name.localeCompare(b.name));
  const defaults = cells.findIndex(row => row.kind === "p4.sessions.defaults");
  if (defaults >= 0) {
    const [moved] = cells.splice(defaults, 1);
    cells.splice(2 * columns - 2, 0, moved!);
  }
  const order = Object.keys(NAMED_GLYPHS);
  const named: { readonly at: number; readonly label: HTMLButtonElement }[] = [];
  for (const { kind, name } of cells) {
    const cell = el("li", "rh-square");
    cell.setAttribute("aria-label", name);
    cell.title = name;
    floor.append(cell);
    const glyph = NAMED_GLYPHS[kind];
    if (!glyph) continue;
    cell.append(icon(glyph));
    const label = btn(name, "rh-named", () => mark(true));
    label.setAttribute("aria-label", text.showInGlobal(name));
    function mark(on: boolean) {
      for (const target of [cell, label]) {
        if (on) target.setAttribute("data-hot", "");
        else target.removeAttribute("data-hot");
      }
    }
    for (const target of [cell, label] as HTMLElement[]) {
      target.addEventListener("pointerenter", () => mark(true));
      target.addEventListener("pointerleave", event => { if (event.pointerType !== "touch") mark(false); });
    }
    label.addEventListener("focus", () => mark(true));
    label.addEventListener("blur", () => mark(false));
    named.push({ at: order.indexOf(kind), label });
  }
  const slot = el("li", "rh-square rh-slot");
  slot.append(icon("add"));
  slot.setAttribute("aria-label", text.slot);
  floor.insertBefore(slot, floor.children[columns - 1] ?? null);
  const caption = el("div", "rh-caption");
  caption.setAttribute("aria-live", "polite");
  caption.append(el("p", "rh-adding", text.addingProvider));
  if (named.length) {
    named.sort((a, b) => a.at - b.at);
    const line = el("p", "rh-others");
    line.append(text.others);
    const list = new Intl.ListFormat("en");
    for (const part of list.formatToParts(named.map((_, i) => String(i)))) {
      line.append(part.type === "element" ? named[Number(part.value)]!.label : part.value);
    }
    line.append(".");
    caption.append(line);
  }
  map.append(floor, caption);
  return map;
}

/** The model a new session starts with: the chosen one while it is offered, else the first one offered. */
function chosen(data: HomeData): { entry: ModelEntry; thinking: string } | undefined {
  const models = data.models?.models ?? [];
  const model = data.defaults?.defaults.model;
  const picked = model ? models.find(m => m.provider === model.provider && m.model === model.model) : undefined;
  const entry = picked ?? models[0];
  return entry && { entry, thinking: (picked && model?.thinking) || data.config?.defaultThinking || "medium" };
}

export function renderHome(container: HTMLElement, shell: HomeShell): () => void {
  const home = el("section", "roam-home");
  home.dataset.roamHome = "";
  home.dataset.roamMode = "loading";
  home.setAttribute("aria-label", text.app);
  const page = el("div", "rh-page");
  page.inert = true;
  const hero = el("div", "rh-hero");
  const stage = el("div", "rh-stage");
  const map = el("div", "rh-map");
  const tiles = el("nav", "rh-tiles");
  tiles.setAttribute("aria-label", text.apps);
  tiles.append(
    tile("coding", text.coding, () => shell.setRoute("coding")),
    tile("tour", onboardingMessages.showAround, () => openRoamPanel("gui-onboarding-tour")),
  );
  const act = el("section", "rh-act");
  // On a phone the act is a drawer that this button opens.
  const drawer = el("dialog", "rh-drawer");
  const opener = btn("", "rh-opener", () => {
    drawer.append(act, close);
    drawer.showModal();
  });
  opener.dataset.roamAction = "act";
  opener.hidden = true;
  const close = btn(text.close, "rh-quiet", () => drawer.close());
  close.dataset.roamAction = "close-act";
  let desktopFocus: HTMLElement | null = null;
  drawer.addEventListener("close", () => {
    stage.insertBefore(act, opener);
    desktopFocus?.focus();
    desktopFocus = null;
  });
  drawer.addEventListener("click", event => {
    if (event.target === drawer) drawer.close();
  });
  const wide = window.matchMedia?.("(min-width: 48rem)");
  const leaveDrawer = () => {
    if (drawer.open) drawer.close();
  };
  const widen = () => {
    if (!wide?.matches || !drawer.open) return;
    // The drawer's opener disappears on desktop. Return to the same row after
    // reparenting the controls, or the first usable one if Close had focus.
    desktopFocus = act.querySelector<HTMLElement>(":focus") ?? act.querySelector<HTMLElement>(":is(button, select):enabled");
    drawer.close();
  };
  wide?.addEventListener("change", widen);
  /** Opens a panel, which the drawer would cover. */
  const open = (viewId: string, provider?: string) => {
    leaveDrawer();
    openRoamPanel(viewId, provider);
  };
  map.append(tiles);
  stage.append(map, act, opener, drawer);
  const foot = el("div", "rh-foot");
  page.append(hero, stage, foot);
  home.append(page);
  replaceAll(container, home);

  let request: AbortController | undefined;
  let shown = "";
  let cancelIntro: (() => void) | undefined;
  let data: HomeData | undefined;
  let inDefaults = false;
  let presses: SignInPress[] = [];

  /** Draws the act again, the focus staying on the control it was on, else on `fallback`. */
  function paint(content: readonly Node[], fallback?: string): void {
    const active = document.activeElement as HTMLElement | null;
    const id = active?.closest(".rh-act") === act ? active.dataset.roamAction : undefined;
    for (const press of presses.filter(each => !content.some(node => node.contains(each.element)))) press.dispose();
    presses = presses.filter(each => content.some(node => node.contains(each.element)));
    replaceAll(act, ...content);
    if (id === undefined && fallback === undefined) return;
    const find = (name?: string) => name && act.querySelector<HTMLElement>(`[data-roam-action="${name}"]`);
    (find(id) || find(fallback) || act.querySelector<HTMLElement>("button"))?.focus({ preventScroll: true });
  }

  function openDefaults(open: boolean): void {
    inDefaults = open;
    if (data) paint(open ? defaultsAct(data) : modelsAct(data), open ? "back" : "defaults");
  }

  function modelsAct(current: HomeData): Node[] {
    const rows = el("div", "rh-rows");
    const counts = new Map<string, number>();
    for (const { provider } of current.models?.models ?? []) {
      if (provider) counts.set(provider, (counts.get(provider) ?? 0) + 1);
    }
    for (const [provider, count] of counts) {
      const name = current.names.find(each => each.id === provider)?.name ?? provider;
      const row = el("div", "rh-row");
      row.dataset.homeProvider = provider;
      row.append(mark(providerMark(provider)), key(name, text.modelsCount(count)));
      rows.append(row);
    }
    const model = chosen(current);
    rows.append(
      rowButton("defaults", icon("settings"), key(text.sessionDefaults, model && `${model.entry.model} · ${model.thinking}`), () => openDefaults(true)),
      rowButton("keys", icon("key"), el("span", "rh-key rh-add", text.addProvider), () => open(providersView)),
    );
    return [head("key", text.models, text.global), rows];
  }

  function defaultsAct(current: HomeData): Node[] {
    const rows = el("div", "rh-rows");
    const status = el("p", "rh-notice");
    status.setAttribute("role", "status");
    const now = chosen(current);
    const models = current.models?.models ?? [];
    const pick = (id: string, label: string, options: readonly (readonly [string, string])[], value: string) => {
      const row = el("label", "rh-row rh-pick");
      const select = el("select", "rh-select");
      select.dataset.roamAction = id;
      for (const [option, words] of options) {
        const item = el("option", "", words);
        item.value = option;
        item.selected = option === value;
        select.append(item);
      }
      select.disabled = !current.defaults?.canEdit || options.length < 2;
      row.append(key(label), select);
      rows.append(row);
      return select;
    };
    const model = pick("default-model", text.model, models.map(m => [m.id ?? "", m.model ?? ""] as const), now?.entry.id ?? "");
    const thinking = pick("default-thinking", text.thinking, levels.map(level => [level, level] as const), now?.thinking ?? "medium");
    if (now?.entry.thinking === false) thinking.disabled = true;
    let picks = 0;
    let saving = Promise.resolve();
    const save = () => {
      const mine = ++picks;
      status.textContent = "";
      thinking.disabled = models.find(m => m.id === model.value)?.thinking === false;
      // One at a time, so that they arrive in order; a pick made meanwhile replaces those still waiting.
      saving = saving.then(async () => {
        const entry = models.find(m => m.id === model.value);
        const from = current.defaults;
        if (mine !== picks || !entry?.provider || !entry.model || !from || !shell.apiFetch) return;
        const value = { provider: entry.provider, model: entry.model, thinking: thinking.value };
        try {
          const saved = await shell.apiFetch<HomeDefaults>("/api/sessions/defaults", {
            method: "PATCH",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ workspace: from.workspace, thing: from.thing, model: value }),
          });
          if (data) data = { ...data, defaults: { ...from, defaults: saved.defaults } };
          // The chats there are keep their models; the page reads what a new one starts with.
          await shell.refreshData?.();
          // Refused for a model without thinking levels: the model is saved all the same.
          await shell.setThinkingLevel?.(value.thinking).catch(() => {});
        } catch {
          if (mine === picks) status.textContent = text.notSaved;
        }
      });
    };
    for (const select of [model, thinking]) select.addEventListener("change", save);
    const back = btn(text.backToModels, "rh-quiet", () => openDefaults(false));
    back.dataset.roamAction = "back";
    return [head("settings", text.sessionDefaults, text.global), rows, status, back];
  }

  function providerChoice(current: HomeData): Node[] {
    const rows = el("div", "rh-rows");
    const ways: OpenWays = {};
    for (const [id, name] of common) {
      const { methods, signedIn } = current.names.find(each => each.id === id) ?? {};
      if (!methods?.length) {
        // The ways to sign in could not be read: its page in the providers' view says why.
        rows.append(rowButton(id, providerMark(id), key(name), () => open(providersView, id)));
        continue;
      }
      const press = signInPress({ id, name, methods, signedIn, opensTab: !byCode.has(id), card: id === "openrouter", shell, ways, icon, onDone: () => void load() });
      presses.push(press);
      rows.append(press.element);
    }
    const all = rowButton("keys", icon("key"), key(text.allProviders), () => open(providersView));
    all.insertBefore(el("span", "rh-how", text.orCompatible), all.lastChild);
    rows.append(all);
    return [head("add", text.pickProvider), rows];
  }

  function note(words: string, retry = false): Node[] {
    const line = el("p", "rh-notice", words);
    line.setAttribute("role", "status");
    if (!retry) return [line];
    const again = btn(text.tryAgain, "rh-quiet", () => void load());
    again.dataset.roamAction = "retry";
    return [line, again];
  }

  async function load(): Promise<void> {
    request?.abort();
    request = new AbortController();
    const { signal } = request;
    act.setAttribute("aria-busy", "true");
    const result = await fetchHome(shell, signal);
    if (signal.aborted) return;
    act.setAttribute("aria-busy", "false");
    // The same answer leaves the page, and what is typed or picked on it, as it is.
    const answer = JSON.stringify(result);
    if (answer === shown) return;
    const initial = !shown;
    shown = answer;
    cancelIntro?.();
    cancelIntro = undefined;
    page.inert = false;
    map.querySelector(".rh-global")?.remove();
    if (result.kind !== "owner") {
      data = undefined;
      inDefaults = false;
      leaveDrawer();
      paint([]);
      replaceAll(foot);
      home.dataset.roamMode = result.kind;
      delete home.dataset.roamAct;
      const guest = el("div", "rh-guest");
      replaceAll(hero, ...greeting(result.kind === "guest" ? result.me : undefined));
      guest.append(hero);
      if (result.kind === "guest") {
        const shared = result.reach === "places";
        guest.append(...note(shared ? text.guestLead : text.guestNothing));
        if (shared) guest.append(tile("coding", text.coding, () => shell.setRoute("coding")));
      } else if (result.kind === "unavailable") {
        guest.append(...note(text.homeUnavailable, true));
      } else {
        guest.append(...note(result.status === 403 ? text.ownerOnly : text.signInAgain));
      }
      replaceAll(home, guest);
      return;
    }
    if (!page.parentNode) {
      page.insertBefore(hero, stage);
      replaceAll(home, page);
    }
    data = result;
    const failed = !result.models;
    const first = !failed && !result.models?.models?.length;
    if (first || failed) inDefaults = false;
    opener.hidden = failed;
    home.dataset.roamAct = opener.hidden ? "page" : "drawer";
    replaceAll(opener, icon("key"), el("span", "", first ? text.pickProvider : text.models));
    home.dataset.roamMode = failed ? "error" : first ? "first" : "returning";
    replaceAll(hero, ...(first ? lockup() : greeting(result.me)));
    replaceAll(foot);
    if (failed) return paint(note(text.modelsUnavailable, true));
    if (!first) return paint(inDefaults ? defaultsAct(result) : modelsAct(result));
    if (result.floor) map.append(globalFloor(result.floor));
    paint(providerChoice(result));
    const restore = btn(text.restore, "rh-quiet", () => openRoamPanel("gui-backup-restore"));
    restore.dataset.roamAction = "restore";
    foot.append(restore);
    if (initial && result.me.person) cancelIntro = introduce(home, page, result.me.person);
  }

  // Closing a panel is also part of leaving Home. Refresh once at the next paint,
  // only if Home is still showing. Without a frame clock, defer to a microtask.
  let refreshFrame: number | null | undefined;
  function refresh() {
    if (refreshFrame === undefined) return;
    refreshFrame = undefined;
    if (document.hidden || home.isConnected === false || home.checkVisibility?.() === false) return;
    void load();
  }
  function scheduleRefresh() {
    if (refreshFrame !== undefined) return;
    if (typeof window.requestAnimationFrame === "function") {
      refreshFrame = window.requestAnimationFrame(refresh);
    } else {
      refreshFrame = null;
      queueMicrotask(refresh);
    }
  }
  function stopReads() {
    if (refreshFrame != null) window.cancelAnimationFrame(refreshFrame);
    refreshFrame = undefined;
    request?.abort();
    request = undefined;
  }
  const panelClosed = (event: Event) => {
    const { viewId } = (event as CustomEvent<{ viewId: string }>).detail;
    if (viewId.startsWith("gui-auth-") || viewId === "gui-backup-restore") scheduleRefresh();
  };
  const pageShown = (event: PageTransitionEvent) => {
    if (event.persisted) scheduleRefresh();
  };
  window.addEventListener("pig-roam:panel-closed", panelClosed);
  window.addEventListener("pagehide", stopReads);
  window.addEventListener("pageshow", pageShown);
  void load();
  return () => {
    window.removeEventListener("pig-roam:panel-closed", panelClosed);
    window.removeEventListener("pagehide", stopReads);
    window.removeEventListener("pageshow", pageShown);
    stopReads();
    for (const press of presses) press.dispose();
    cancelIntro?.();
    wide?.removeEventListener("change", widen);
    home.remove();
  };
}
