import { describe, expect, test, beforeEach } from "bun:test";
import { readdirSync } from "node:fs";
import { join } from "node:path";
import { createTestDOM, createMockShell } from "../dom_test_helper.mjs";
import { createAddPluginHelper, validatePluginSource } from "./add-plugin.ts";
import { createAppSwitcher } from "./app-switcher.ts";
import { createChromeMenu } from "./chrome-menu.ts";
import { createDesktopCorner, createPhoneCorner } from "./corner-button.ts";
import { createHoldBoundary } from "./hold-boundary.ts";
import { createLanguagePicker } from "./language.ts";
import { createAnotherDeviceView } from "./me-another-device.ts";
import { createMeModalRoute } from "./me-modal-route.ts";
import { createWebPageShell } from "./page.ts";
import { createAccountSheet, createAppsSheet, createViewSheet } from "./page-sheets.ts";
import {
  createPaneSplits,
  resizeSplit,
  quantizePct,
  movePane,
  splitPane,
  openPane,
  groupsOf,
  parsePaneTree,
} from "./pane-splits.ts";
import { createPersonInitial } from "./person-initial.ts";
import { createPhoneBar } from "./phone-bar.ts";
import { createPlaceMakeForm, PLACE_RECOMMENDED_KINDS } from "./places.ts";
import {
  buildChangePreview,
  computeChipState,
  createPluginsPage,
  createPluginsSettingRow,
  inWords,
} from "./plugins-page.ts";
import { computePolicyStatus, createPolicyPage } from "./policy-page.ts";
import { createSignedOutView } from "./signed-out.ts";
import { createTargetTitle } from "./target-title.ts";
import { createTextSizeControls, createTextSizeHold, TEXT_SIZE_STEPS } from "./text-size.ts";
import { createThemePicker } from "./theme.ts";
import {
  createTitleBar,
  registerTitleBarRenderer,
  resetTitleBarRenderer,
} from "./title-bar.ts";
import { createTopBarSlotController } from "./top-bar-slot.ts";
import {
  ensureChromeShellStyles,
  isSafeHref,
  makeTranslator,
  PLUGIN_PKG,
  TEXT_SIZE_KEY,
  PANE_SPLITS_KEY,
  validateHttpUrl,
  validateSignInUrl,
} from "./types.ts";

function createMemoryStorage() {
  const map = new Map();
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => map.set(k, String(v)),
    removeItem: (k) => map.delete(k),
    clear: () => map.clear(),
  };
}

describe("@pig-roam/gui-chrome-shell", () => {
  beforeEach(() => {
    createTestDOM();
    globalThis.localStorage = createMemoryStorage();
    globalThis.window = {
      addEventListener() {},
      removeEventListener() {},
      matchMedia: () => ({ matches: false }),
    };
  });

  test("ensureChromeShellStyles injects stylesheet once without duplicates", () => {
    const first = ensureChromeShellStyles(`/plugins/${PLUGIN_PKG}/assets/styles.css`);
    const second = ensureChromeShellStyles(`/plugins/${PLUGIN_PKG}/assets/styles.css`);
    expect(first).not.toBeNull();
    expect(second).toBe(first);
    expect(document.head.querySelectorAll("link").length).toBe(1);
    expect(first.getAttribute("rel")).toBe("stylesheet");
  });

  test("AppSwitcher navigates between apps, shows current check mark, and toggles compact tooltip", () => {
    const navigated = [];
    const entries = [
      { id: "home", title: "Home", path: "/?app=home" },
      { id: "coding", title: "Coding", path: "/?app=coding", iconText: "⌘" },
    ];
    const switcher = createAppSwitcher({
      page: { kind: "app", app: "coding", title: "Coding", iconText: "⌘" },
      entries,
      onNavigate: (path, id) => navigated.push({ path, id }),
    });
    document.body.appendChild(switcher.element);

    const trigger = switcher.element.querySelector("[data-switcher]");
    const popup = switcher.element.querySelector("[data-switcher-popup]");
    expect(popup.classList.contains("pg-cs-hidden")).toBe(true);

    trigger.click();
    expect(switcher.isOpen()).toBe(true);
    expect(popup.classList.contains("pg-cs-hidden")).toBe(false);

    const codingItem = switcher.element.querySelector('[data-switcher-app="coding"]');
    expect(codingItem.getAttribute("aria-current")).toBe("page");
    expect(codingItem.querySelector("[data-switcher-check]")).not.toBeNull();

    const homeItem = switcher.element.querySelector('[data-switcher-app="home"]');
    homeItem.click();
    expect(navigated).toEqual([{ path: "/?app=home", id: "home" }]);
    expect(switcher.isOpen()).toBe(false);

    switcher.setVariant("compact");
    const tipWrap = switcher.element.querySelector('[data-tip-enabled="true"]');
    expect(tipWrap).not.toBeNull();
  });

  test("every Home link shows PiG's pig and never the letter π", () => {
    const entries = [{ id: "coding", title: "Coding", path: "/?app=coding" }];
    const page = { kind: "home" };
    const switcher = createAppSwitcher({ page, entries }).element.querySelector("[data-switcher-home-link]");
    const corner = createDesktopCorner({ page, entries });
    corner.querySelector('[data-corner-button="desktop"]').click();
    const sheet = createAppsSheet({ page, entries, onClose: () => {} }).element;
    for (const home of [switcher, corner.querySelector("[data-switcher-home]"), sheet.querySelector("[data-switcher-home]")]) {
      expect(home.querySelector("img").getAttribute("src")).toBe("/logo.png");
      expect(home.textContent).not.toContain("π");
    }
    expect(switcher.getAttribute("aria-label")).toBe("Home");
    expect(corner.querySelector("[data-switcher-home]").textContent).toBe("Home");
  });

  test("ChromeMenu renders only when OwnBar is present and shows compact chip", () => {
    expect(createChromeMenu({})).toBeNull();
    let opened = false;
    const menu = createChromeMenu({
      ownBar: { chip: { kind: "changed", count: 2 }, connection: { kind: "offline" } },
      onOpenPlugins: () => { opened = true; },
    });
    expect(menu).not.toBeNull();
    const conn = menu.querySelector("[data-connection-status]");
    expect(conn.getAttribute("data-connection-status")).toBe("offline");
    const chip = menu.querySelector('[data-plugins-chip="changed"]');
    expect(chip.textContent).toBe("2");
    chip.click();
    expect(opened).toBe(true);
  });

  test("PersonInitial upper-cases first Unicode glyph and hides from AT", () => {
    const badge = createPersonInitial("alice");
    expect(badge.textContent).toBe("A");
    expect(badge.getAttribute("aria-hidden")).toBe("true");
  });

  test("TargetTitle toggles settings face and disables when Settings is only choice", () => {
    const toggles = [];
    const row = createTargetTitle({
      page: {
        kind: "target",
        name: "Inbox",
        path: "/inbox",
        face: "none",
        choices: ["view", "settings"],
      },
      onToggleFace: (f) => toggles.push(f),
    });
    const gear = row.querySelector('[data-target-settings="off"]');
    gear.click();
    expect(toggles).toEqual(["settings"]);

    const inertRow = createTargetTitle({
      page: {
        kind: "target",
        name: "System",
        path: "/sys",
        face: "settings",
        choices: ["settings"],
      },
    });
    expect(inertRow.querySelector("[data-target-settings]").disabled).toBe(true);
  });

  test("CornerButton and PageSheets open/close and handle sign-out errors", async () => {
    const sheetHost = document.createElement("div");
    document.body.appendChild(sheetHost);
    const entries = [{ id: "coding", title: "Coding", path: "/?app=coding" }];

    const desktopCorner = createDesktopCorner({
      page: { kind: "home" },
      entries,
      onSignOut: async () => { throw new Error("Network down"); },
    });
    desktopCorner.querySelector('[data-corner-button="desktop"]').click();
    const popup = desktopCorner.querySelector("[data-corner-popup]");
    expect(popup.classList.contains("pg-cs-hidden")).toBe(false);

    const phoneCorner = createPhoneCorner({
      page: { kind: "home" },
      entries,
      sheetHost,
    });
    phoneCorner.querySelector('[data-corner-button="phone"]').click();
    expect(sheetHost.querySelector("[data-apps-sheet]")).not.toBeNull();
    sheetHost.querySelector("[data-sheet-close]").click();
    expect(sheetHost.querySelector("[data-apps-sheet]")).toBeNull();

    const acct = createAccountSheet({
      me: { kind: "person", name: "Owner" },
      chip: { kind: "failed" },
      onClose: () => {},
      onSignOut: async () => { throw new Error("Denied"); },
    });
    sheetHost.appendChild(acct.element);
    acct.element.querySelector("[data-account-sign-out]").click();
    await Promise.resolve();
    await Promise.resolve();
    expect(acct.element.querySelector("[data-sheet-error]").textContent).toBe("Denied");
    acct.close();
  });

  test("PhoneBar shows View button only when TopBarSlot is filled and auto-closes sheet on view change", () => {
    const slot = createTopBarSlotController();
    const sheetHost = document.createElement("div");
    document.body.appendChild(sheetHost);
    const bar = createPhoneBar({
      page: { kind: "home" },
      entries: [{ id: "coding", title: "Coding", path: "/?app=coding" }],
      chip: { kind: "none" },
      shownKey: "home",
      slotController: slot,
      sheetHost,
    });
    const viewBtn = bar.element.querySelector("[data-view-button]");
    expect(viewBtn.classList.contains("pg-cs-hidden")).toBe(true);

    const unmount = slot.mount(document.createElement("div"));
    expect(viewBtn.classList.contains("pg-cs-hidden")).toBe(false);
    viewBtn.click();
    expect(sheetHost.querySelector("[data-view-sheet]")).not.toBeNull();

    bar.setShownKey("coding");
    expect(sheetHost.querySelector("[data-view-sheet]")).toBeNull();

    viewBtn.click();
    expect(sheetHost.querySelector("[data-view-sheet]")).not.toBeNull();
    unmount();
    expect(sheetHost.querySelector("[data-view-sheet]")).toBeNull();
    expect(viewBtn.classList.contains("pg-cs-hidden")).toBe(true);
    bar.dispose();
  });

  test("HoldBoundary isolates throwing hold and resets on replacement function", () => {
    const reported = [];
    const boundary = createHoldBoundary({
      plugin: "test-hold",
      onError: (p, err) => reported.push({ p, msg: err.message }),
    });
    const bad = () => { throw new Error("boom"); };
    expect(boundary.run(bad)).toBe(false);
    expect(boundary.isFailed()).toBe(true);
    expect(boundary.run(bad)).toBe(false);
    expect(reported.length).toBe(1);

    let disposed = false;
    const good = () => () => { disposed = true; };
    expect(boundary.run(good)).toBe(true);
    expect(boundary.isFailed()).toBe(false);
    boundary.dispose();
    expect(disposed).toBe(true);
  });

  test("ThemePicker, LanguagePicker (en/de), and TextSize controls update state cleanly", async () => {
    const calls = { prefs: [], locales: [], fetches: [] };
    const shell = createMockShell({
      updatePreferences: async (p) => { calls.prefs.push(p); },
      getLocale: () => "en",
      setLocale: async (l) => { calls.locales.push(l); },
      apiFetch: async (path) => {
        calls.fetches.push(path);
        return { messages: { home: "Start" } };
      },
    });

    const themePicker = createThemePicker({ shell, initial: "system" });
    const themeSel = themePicker.element.querySelector('[data-preference-choice="theme"]');
    themeSel.value = "light";
    themeSel.dispatchEvent(new Event("change"));
    await Promise.resolve();
    expect(document.documentElement.dataset.colorScheme).toBe("light");
    expect(calls.prefs).toEqual([{ theme: "light" }]);

    const langPicker = createLanguagePicker({ shell, initial: "en" });
    const langSel = langPicker.element.querySelector('[data-preference-choice="language"]');
    langSel.value = "de";
    langSel.dispatchEvent(new Event("change"));
    await Promise.resolve();
    await Promise.resolve();
    expect(calls.fetches).toContain("/api/i18n/de?namespace=p4.chrome");
    expect(calls.locales).toEqual(["de"]);
    expect(document.documentElement.getAttribute("lang")).toBe("de");

    const tsHold = createTextSizeHold();
    const tsUi = createTextSizeControls(tsHold);
    tsUi.element.querySelector("[data-text-size-inc]").click();
    expect(tsHold.getScale()).toBe(1.1);
    expect(document.documentElement.classList.contains("pg-cs-scale-110")).toBe(true);
    expect(localStorage.getItem(TEXT_SIZE_KEY)).toBe("1.1");
    tsUi.element.querySelector("[data-text-size-reset]").click();
    expect(tsHold.getScale()).toBe(1);
    expect(localStorage.getItem(TEXT_SIZE_KEY)).toBeNull();
    expect(TEXT_SIZE_STEPS[0]).toBe(0.75);
    tsUi.dispose();
    tsHold.dispose();
  });

  test("PluginsPage sorts failed first, applies changes, and opens restart confirmation sheet", async () => {
    const sheetHost = document.createElement("div");
    document.body.appendChild(sheetHost);
    let applied = 0;
    let restarted = 0;
    const snap = {
      owner: true,
      supervised: true,
      plugins: [
        { plugin: "alpha", root: "/p", facets: ["web"] },
        { plugin: "beta", root: "/p", facets: ["server"] },
      ],
      marks: { dirty: ["alpha"], install: [], base: ["internal/server/server.go"] },
      failures: [{ host: { kind: "server" }, failed: [{ plugin: "beta", lines: ["boom:1:1"] }] }],
      problems: [{ path: "broken-plugin", error: "bad manifest" }],
      lastApply: { seq: 7, steps: [{ name: "build", hosts: [{ host: "web", kind: "reloaded" }] }] },
    };
    expect(computeChipState(snap)).toEqual({ kind: "failed" });

    const page = createPluginsPage({
      snapshot: snap,
      sheetHost,
      onApply: async () => { applied += 1; },
      onRestart: async () => { restarted += 1; },
    });
    const rows = page.element.querySelectorAll("[data-chrome-plugin]");
    expect(rows[0].getAttribute("data-chrome-plugin")).toBe("beta");
    expect(rows[1].getAttribute("data-chrome-plugin")).toBe("alpha");
    expect(page.element.querySelector("[data-chrome-plugins-problem]")).not.toBeNull();

    page.element.querySelector("[data-chrome-plugins-apply]").click();
    await Promise.resolve();
    expect(applied).toBe(1);

    page.element.querySelector("[data-chrome-plugins-restart-go]").click();
    const goBtn = sheetHost.querySelector("[data-restart-confirm-go]");
    expect(goBtn).not.toBeNull();
    goBtn.click();
    await Promise.resolve();
    expect(restarted).toBe(1);

    const settingRow = createPluginsSettingRow({ chip: { kind: "restart" }, onOpen: () => {} });
    expect(settingRow.textContent).toContain("Restart");
  });

  test("PaneSplits resizes with keyboard arrows, clamps 10..90%, switches tabs, and persists", () => {
    const initialTree = {
      kind: "split",
      direction: "row",
      sizes: [0.5, 0.5],
      children: [
        { kind: "group", paneGroup: "g1", tabs: ["a", "b"], active: "a" },
        { kind: "group", paneGroup: "g2", tabs: ["c"], active: "c" },
      ],
    };
    const splits = createPaneSplits({
      tree: initialTree,
      persistKey: PANE_SPLITS_KEY,
      panes: [
        { pane: "a", title: "Alpha", render: () => document.createTextNode("Alpha body") },
        { pane: "b", title: "Beta", render: () => document.createTextNode("Beta body") },
        { pane: "c", title: "Gamma", render: () => document.createTextNode("Gamma body") },
      ],
    });
    const divider = splits.element.querySelector("[data-pane-divider]");
    divider.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", cancelable: true }));
    expect(splits.getTree().sizes[0]).toBeCloseTo(0.55, 2);
    expect(localStorage.getItem(PANE_SPLITS_KEY)).not.toBeNull();

    const clamped = resizeSplit(initialTree, [], 0, 10);
    expect(clamped.sizes[0]).toBe(0.9);
    expect(clamped.sizes[1]).toBe(0.1);
    expect(quantizePct(0.92)).toBe("90");
    expect(quantizePct(0.05)).toBe("10");

    splits.element.querySelector('[data-pane-tab="b"]').click();
    expect(splits.getTree().children[0].active).toBe("b");
  });

  test("Places make form toggles Private and lists recommended kinds", () => {
    const states = [];
    const form = createPlaceMakeForm({ onState: (s) => states.push(s) });
    const checkbox = form.element.querySelector("[data-place-private]");
    checkbox.checked = true;
    checkbox.dispatchEvent(new Event("change"));
    expect(form.isPrivate()).toBe(true);
    expect(states[states.length - 1]).toEqual({ kind: "ready", input: { private: true } });
    const kinds = form.element.querySelectorAll("[data-place-kind]").map((n) => n.getAttribute("data-place-kind"));
    expect(kinds).toEqual(Array.from(PLACE_RECOMMENDED_KINDS));
  });

  test("SignedOut view and WebPageShell modes render cleanly", () => {
    const so = createSignedOutView();
    expect(so.getAttribute("data-signed-out")).toBe("");
    expect(so.textContent).toContain("Signed out");

    const shell = createWebPageShell({ signedOut: true });
    expect(shell.getMode()).toBe("signed-out");
    expect(shell.element.querySelector("[data-signed-out]")).not.toBeNull();

    shell.setSignedOut(false);
    expect(shell.getMode()).toBe("signed-in");

    const old = createWebPageShell({ browserSupported: false });
    expect(old.getMode()).toBe("too-old");
    expect(old.element.querySelector("[data-too-old]")).not.toBeNull();
  });

  test("PaneSplits supports keyboard reorder/split across groups and preserves DOM nodes", () => {
    const counts = { a: 0, b: 0, c: 0 };
    const inputs = {};
    const makePane = (id, title) => ({
      pane: id,
      title,
      render: () => {
        counts[id] += 1;
        const wrap = document.createElement("div");
        const input = document.createElement("input");
        input.value = `state-${id}`;
        inputs[id] = input;
        wrap.appendChild(input);
        return wrap;
      },
    });
    const initialTree = {
      kind: "split",
      direction: "row",
      sizes: [0.5, 0.5],
      children: [
        { kind: "group", paneGroup: "g1", tabs: ["a", "b"], active: "a" },
        { kind: "group", paneGroup: "g2", tabs: ["c"], active: "c" },
      ],
    };
    const splits = createPaneSplits({
      tree: initialTree,
      panes: [makePane("a", "Alpha"), makePane("b", "Beta"), makePane("c", "Gamma")],
    });
    const origA = splits.getMountedPaneElement("a");
    const origC = splits.getMountedPaneElement("c");
    expect(counts).toEqual({ a: 1, b: 0, c: 1 });
    inputs.a.value = "typed-user-value";

    // Shift+ArrowRight reorders "a" after "b" within g1 (preserving DOM).
    const tabA = splits.element.querySelector('[data-pane-tab="a"]');
    tabA.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", shiftKey: true, cancelable: true }));
    expect(splits.getTree().children[0].tabs).toEqual(["b", "a"]);
    expect(splits.getMountedPaneElement("a")).toBe(origA);
    expect(counts.a).toBe(1);
    expect(inputs.a.value).toBe("typed-user-value");

    // Shift+ArrowRight again moves "a" across split group into g2[0].
    splits.element.querySelector('[data-pane-tab="a"]').dispatchEvent(
      new KeyboardEvent("keydown", { key: "ArrowRight", shiftKey: true, cancelable: true })
    );
    expect(splits.getTree().children[0].tabs).toEqual(["b"]);
    expect(splits.getTree().children[1].tabs).toEqual(["a", "c"]);
    expect(splits.getMountedPaneElement("a")).toBe(origA);
    expect(counts.a).toBe(1);
    expect(inputs.a.value).toBe("typed-user-value");

    // Alt+ArrowDown splits "a" out into a new bottom group inside g2; "a" stays mounted with its exact DOM node.
    // "c" re-mounts because it was inactive while "a" covered g2 (matching upstream usePaneBodies semantics).
    splits.element.querySelector('[data-pane-tab="a"]').dispatchEvent(
      new KeyboardEvent("keydown", { key: "ArrowDown", altKey: true, cancelable: true })
    );
    expect(groupsOf(splits.getTree()).length).toBe(3);
    expect(splits.getMountedPaneElement("a")).toBe(origA);
    expect(counts.a).toBe(1);
    expect(counts.c).toBe(2);
    expect(inputs.a.value).toBe("typed-user-value");

    // Moving/closing another group preserves every pane that stays active ("a", "b", "c" are all active now).
    const activeA = splits.getMountedPaneElement("a");
    const activeB = splits.getMountedPaneElement("b");
    const activeC = splits.getMountedPaneElement("c");
    splits.resize([], 0, 0.1);
    expect(splits.getMountedPaneElement("a")).toBe(activeA);
    expect(splits.getMountedPaneElement("b")).toBe(activeB);
    expect(splits.getMountedPaneElement("c")).toBe(activeC);

    // Pure helpers: openPane, movePane, splitPane, parsePaneTree validation/tidying.
    const opened = openPane({ kind: "group", paneGroup: "g1", tabs: ["a"], active: "a" }, "b", "a");
    expect(opened.kind).toBe("split");
    const moved = movePane(opened, "b", "g1", 0);
    expect(moved.kind).toBe("group");
    expect(moved.tabs).toEqual(["b", "a"]);
    const badParsed = parsePaneTree({ kind: "group", paneGroup: "g1", tabs: ["a", "a"], active: "a" });
    expect(badParsed).toBeNull();
    const tidied = parsePaneTree({
      kind: "split",
      direction: "row",
      sizes: [0.5, 0.5],
      children: [
        { kind: "group", paneGroup: "g1", tabs: ["a"], active: "a" },
        {
          kind: "split",
          direction: "row",
          sizes: [0.5, 0.5],
          children: [
            { kind: "group", paneGroup: "g2", tabs: ["b"], active: "b" },
            { kind: "group", paneGroup: "g3", tabs: ["c"], active: "c" },
          ],
        },
      ],
    });
    expect(tidied.children.length).toBe(3);
    expect(tidied.sizes.reduce((x, y) => x + y, 0)).toBeCloseTo(1, 3);
    expect(splitPane(tidied, "a", "g1", "right")).toBe(tidied);
  });

  test("PaneSplits supports pointer tab drag across groups and Escape cancel", () => {
    const winListeners = new Map();
    globalThis.window = {
      addEventListener(type, fn) {
        if (!winListeners.has(type)) winListeners.set(type, new Set());
        winListeners.get(type).add(fn);
      },
      removeEventListener(type, fn) {
        winListeners.get(type)?.delete(fn);
      },
      matchMedia: () => ({ matches: false }),
    };
    const emitWin = (type, ev) => {
      for (const fn of Array.from(winListeners.get(type) ?? [])) fn(ev);
    };

    const splits = createPaneSplits({
      tree: {
        kind: "split",
        direction: "row",
        sizes: [0.5, 0.5],
        children: [
          { kind: "group", paneGroup: "g1", tabs: ["a", "b"], active: "a" },
          { kind: "group", paneGroup: "g2", tabs: ["c"], active: "c" },
        ],
      },
      panes: [
        { pane: "a", title: "Alpha", render: () => document.createTextNode("A") },
        { pane: "b", title: "Beta", render: () => document.createTextNode("B") },
        { pane: "c", title: "Gamma", render: () => document.createTextNode("C") },
      ],
    });
    document.body.appendChild(splits.element);

    const g2Body = splits.element.querySelector('[data-pane-group="g2"]').querySelector("[data-pane-body]");
    g2Body.getBoundingClientRect = () => ({ left: 200, top: 0, width: 200, height: 200 });
    document.elementFromPoint = () => g2Body;

    // Start drag and cancel with Escape -> tree unchanged, ghost cleared.
    const tabA = splits.element.querySelector('[data-pane-tab="a"]');
    tabA.dispatchEvent(new Event("pointerdown", { button: 0, pointerId: 1, clientX: 10, clientY: 10 }));
    emitWin("pointermove", { pointerId: 1, clientX: 300, clientY: 100 });
    expect(splits.element.querySelector("[data-pane-ghost]")).not.toBeNull();
    expect(splits.element.querySelector('[data-pane-group="g2"]').getAttribute("data-drop-preview")).toBe("center");
    emitWin("keydown", { key: "Escape", preventDefault() {} });
    expect(splits.element.querySelector("[data-pane-ghost]")).toBeNull();
    expect(splits.getTree().children[0].tabs).toEqual(["a", "b"]);

    // Drag again and drop onto center of g2 -> moves "a" into g2.
    tabA.dispatchEvent(new Event("pointerdown", { button: 0, pointerId: 2, clientX: 10, clientY: 10 }));
    emitWin("pointermove", { pointerId: 2, clientX: 300, clientY: 100 });
    emitWin("pointerup", { pointerId: 2, clientX: 300, clientY: 100 });
    expect(splits.getTree().children[0].tabs).toEqual(["b"]);
    expect(splits.getTree().children[1].tabs).toEqual(["c", "a"]);
  });

  test("PluginsPage handles apply errors, restart cancel, polling recovery, and timeout", async () => {
    const sheetHost = document.createElement("div");
    document.body.appendChild(sheetHost);
    const phases = [];
    // The page polls on timers of its own, which a busy computer delays.
    const settles = async (done) => { for (let i = 0; i < 400 && !done(); i++) await new Promise((r) => setTimeout(r, 5)); };
    let controlCalls = 0;
    let applyMode = "structured-fail";

    const shell = {
      async apiFetch(path, opts) {
        if (path === "/api/plugins/apply" && opts?.method === "POST") {
          if (applyMode === "structured-fail") {
            return { ok: false, error: "Syntax error in plugin", errors: ["Syntax error in plugin", "Line 12"] };
          }
          if (applyMode === "throw") throw new Error("Network reset");
          return { ok: true };
        }
        if (path === "/api/control/plugins") {
          controlCalls += 1;
          if (controlCalls === 1) throw new Error("Server restarting");
          return {
            owner: true,
            supervised: true,
            plugins: [{ plugin: "alpha" }],
            marks: { dirty: [], install: [], base: [] },
            failures: [],
            problems: [],
          };
        }
        if (path === "/api/runtime/stop" && opts?.method === "POST") {
          return { ok: true, stopping: true };
        }
        throw new Error(`Unexpected path: ${path}`);
      },
    };

    const page = createPluginsPage({
      shell,
      sheetHost,
      pollIntervalMs: 5,
      maxPollAttempts: 4,
      onPhaseChange: (p) => phases.push(p.kind),
      snapshot: {
        owner: true,
        supervised: true,
        plugins: [{ plugin: "alpha" }],
        marks: { dirty: ["alpha"], install: [], base: ["server.ts"] },
        failures: [],
        problems: [],
        lastApply: {
          seq: 7,
          steps: [],
          comparison: { kind: "not_compared", failed: [{ base: "server.ts", error: "unreadable" }] },
        },
      },
    });

    // Structured { ok: false } apply error.
    page.element.querySelector("[data-chrome-plugins-apply]").click();
    await new Promise((r) => setTimeout(r, 10));
    expect(page.getPhase().kind).toBe("apply_error");
    expect(page.element.querySelector("[data-chrome-plugins-apply-error]").textContent).toContain("Syntax error");

    // Thrown apply error.
    applyMode = "throw";
    page.element.querySelector("[data-chrome-plugins-apply]").click();
    await new Promise((r) => setTimeout(r, 10));
    expect(page.getPhase().kind).toBe("apply_error");
    expect(page.element.querySelector("[data-chrome-plugins-apply-error]").textContent).toContain("Network reset");

    // Cancel restart confirmation returns to idle.
    page.element.querySelector("[data-chrome-plugins-restart-go]").click();
    expect(page.getPhase().kind).toBe("restart_confirm");
    sheetHost.querySelector("[data-restart-confirm-cancel]").click();
    expect(page.getPhase().kind).toBe("idle");

    // Confirm restart polls through transient error until base marks clear.
    page.element.querySelector("[data-chrome-plugins-restart-go]").click();
    sheetHost.querySelector("[data-restart-confirm-go]").click();
    expect(page.getPhase().kind).toBe("restarting");
    await settles(() => page.getPhase().kind !== "restarting");
    expect(page.getPhase().kind).toBe("idle");
    expect(controlCalls).toBeGreaterThanOrEqual(2);
    expect(page.element.querySelector("[data-chrome-plugins-status]").textContent).toContain("All plugins running");

    // Polling timeout enters restart_error and dismisses cleanly.
    const failPage = createPluginsPage({
      sheetHost,
      pollIntervalMs: 5,
      maxPollAttempts: 2,
      snapshot: { owner: true, supervised: true, plugins: [], marks: { base: ["core.ts"] }, failures: [], problems: [] },
      shell: {
        async apiFetch(path) {
          if (path === "/api/runtime/stop") return { ok: true };
          throw new Error("still down");
        },
      },
    });
    failPage.element.querySelector("[data-chrome-plugins-restart-go]").click();
    sheetHost.querySelector("[data-restart-confirm-go]").click();
    await settles(() => failPage.getPhase().kind !== "restarting");
    expect(failPage.getPhase().kind).toBe("restart_error");
    failPage.element.querySelector("[data-chrome-plugins-dismiss-error]").click();
    expect(failPage.getPhase().kind).toBe("idle");
    failPage.dispose();
    page.dispose();
  });

  test("LanguagePicker persists locale via PUT /api/preferences, fetches de catalog, and rolls back on error", async () => {
    const requests = [];
    let shouldFailPut = false;
    const shell = {
      getLocale: () => "en",
      async setLocale() {},
      async apiFetch(path, opts) {
        requests.push({ path, method: opts?.method || "GET", body: opts?.body ? JSON.parse(opts.body) : null });
        if (path === "/api/preferences" && !opts?.method) {
          return { version: 1, locale: "de" };
        }
        if (path === "/api/preferences" && opts?.method === "PUT") {
          if (shouldFailPut) throw new Error("Write failed");
          return { version: 1, ...JSON.parse(opts.body) };
        }
        if (path.startsWith("/api/i18n/de")) {
          return { locale: "de", namespace: "p4.chrome", messages: { settings: "Einstellungen" } };
        }
        return {};
      },
    };
    const changes = [];
    const picker = createLanguagePicker({
      shell,
      onChange: (loc, cat) => changes.push({ loc, cat }),
    });
    const loaded = await picker.loadPreference();
    expect(loaded).toBe("de");
    expect(picker.getValue()).toBe("de");
    expect(changes[0]).toEqual({ loc: "de", cat: { settings: "Einstellungen" } });

    const sel = picker.element.querySelector("select");
    sel.value = "en";
    sel.dispatchEvent(new Event("change"));
    await new Promise((r) => setTimeout(r, 10));
    expect(picker.getValue()).toBe("en");
    expect(requests.some((r) => r.path === "/api/preferences" && r.method === "PUT" && r.body.locale === "en")).toBe(true);

    // Failed PUT rolls back selection and shows alert.
    shouldFailPut = true;
    sel.value = "de";
    sel.dispatchEvent(new Event("change"));
    await new Promise((r) => setTimeout(r, 10));
    expect(picker.getValue()).toBe("en");
    expect(sel.value).toBe("en");
    expect(picker.element.querySelector('[role="alert"]').textContent).toContain("Write failed");
  });

  test("PhoneBar enforces mutually exclusive sheets, aria-expanded, and badge updates", () => {
    const slot = createTopBarSlotController();
    const sheetHost = document.createElement("div");
    document.body.appendChild(sheetHost);
    const bar = createPhoneBar({
      page: { kind: "home" },
      entries: [{ id: "coding", title: "Coding", path: "/?app=coding" }],
      chip: { kind: "none" },
      me: { kind: "person", name: "Alice" },
      shownKey: "home",
      slotController: slot,
      sheetHost,
    });
    const unmount = slot.mount(document.createElement("div"));
    const viewBtn = bar.element.querySelector("[data-view-button]");
    const acctBtn = bar.element.querySelector("[data-account-menu]");

    viewBtn.click();
    expect(viewBtn.getAttribute("aria-expanded")).toBe("true");
    expect(sheetHost.querySelector("[data-view-sheet]")).not.toBeNull();

    acctBtn.click();
    expect(sheetHost.querySelector("[data-view-sheet]")).toBeNull();
    expect(viewBtn.getAttribute("aria-expanded")).toBe("false");
    expect(acctBtn.getAttribute("aria-expanded")).toBe("true");
    expect(sheetHost.querySelector("[data-account-sheet]")).not.toBeNull();

    bar.update({ chip: { kind: "changed", count: 3 }, connection: { kind: "offline" } });
    expect(bar.element.querySelector('[data-plugins-chip="changed"]')).not.toBeNull();
    expect(bar.element.querySelector('[data-connection-status="offline"]')).not.toBeNull();

    unmount();
    bar.dispose();
    expect(sheetHost.querySelector("[data-account-sheet]")).toBeNull();
  });

  test("strict URL validation rejects control chars, backslashes, protocol-relative, and unsafe schemes", () => {
    expect(validateHttpUrl("https://pig-roam.example/path")).toBe("https://pig-roam.example/path");
    expect(validateHttpUrl("http://127.0.0.1:8080/ok")).toBe("http://127.0.0.1:8080/ok");
    expect(validateHttpUrl("https://user:pass@pig-roam.example/")).toBeNull();
    expect(validateHttpUrl("javascript:alert(1)")).toBeNull();
    expect(validateHttpUrl("data:text/html,hi")).toBeNull();
    expect(validateHttpUrl("//evil.example/a")).toBeNull();
    expect(validateHttpUrl("https://pig-roam.example/\\evil")).toBeNull();
    expect(validateHttpUrl("https://pig-roam.example/\nfoo")).toBeNull();
    expect(validateHttpUrl("https://pig-roam.example/\x00foo")).toBeNull();

    expect(validateSignInUrl("/_p4/sign-in/invite/#inv1.secret")).toBe("/_p4/sign-in/invite/#inv1.secret");
    expect(validateSignInUrl("/\\evil")).toBeNull();
    expect(validateSignInUrl("//evil.example/signin")).toBeNull();
    expect(validateSignInUrl("/_p4/sign-in/\tbad")).toBeNull();
    expect(isSafeHref("/\\evil")).toBe(false);
    expect(isSafeHref("/ok?tab=1")).toBe(true);
    expect(isSafeHref("https://pig-roam.example/\r\n")).toBe(false);
  });

  test("TitleBar renders PiG Roam Home mark, session tabs, showTitleBar toggle, and replaceable renderer", () => {
    const selected = [];
    const closed = [];
    let added = 0;
    let wentHome = false;

    const tb = createTitleBar({
      showTitleBar: true,
      homePath: "/?app=home",
      tabs: [
        { id: "s1", title: "Session 1", dirty: true },
        { id: "s2", title: "Session 2" },
      ],
      activeTabId: "s1",
      onHome: () => { wentHome = true; },
      onSelectTab: (id) => selected.push(id),
      onCloseTab: (id) => closed.push(id),
      onNewTab: () => { added += 1; },
    });
    document.body.appendChild(tb.element);

    expect(tb.element.querySelector("[data-title-bar-home]")).not.toBeNull();
    expect(tb.element.querySelector("[data-title-bar-tab-dirty]")).not.toBeNull();
    tb.element.querySelector("[data-title-bar-home]").click();
    expect(wentHome).toBe(true);

    tb.element.querySelector('[data-title-bar-tab-select="s2"]').click();
    expect(selected).toEqual(["s2"]);

    tb.element.querySelector('[data-title-bar-tab-close="s1"]').click();
    expect(closed).toEqual(["s1"]);

    tb.element.querySelector("[data-title-bar-new-tab]").click();
    expect(added).toBe(1);

    // Keyboard ArrowRight switches tab.
    tb.element.querySelector('[data-title-bar-tab-select="s1"]').dispatchEvent(
      new KeyboardEvent("keydown", { key: "ArrowRight", cancelable: true })
    );
    expect(selected[selected.length - 1]).toBe("s2");

    // ownWay omits PiG Roam Home mark.
    tb.update({ ownWay: true });
    expect(tb.element.querySelector("[data-title-bar-home]")).toBeNull();

    // showTitleBar: false hides title bar.
    tb.update({ showTitleBar: false });
    expect(tb.element.querySelector("[data-title-bar-hidden]")).not.toBeNull();

    // Replaceable renderer helper.
    const restore = registerTitleBarRenderer(() => {
      const custom = document.createElement("header");
      custom.setAttribute("data-custom-title-bar", "");
      return custom;
    });
    tb.update({ showTitleBar: true });
    expect(tb.element.querySelector("[data-custom-title-bar]")).not.toBeNull();
    restore();
    resetTitleBarRenderer();
    tb.dispose();
  });

  test("AnotherDevice creates/revokes one-time invite, validates URLs, and fails closed on 401/403", async () => {
    let inviteStatus = 201;
    let inviteUrl = "/_p4/sign-in/invite/#inv42.secret99";
    let revokedPath = "";
    const shell = {
      async fetchResponse(path, opts) {
        if (path === "/api/signin") {
          return {
            ok: true,
            status: 200,
            json: async () => ({ signedIn: true, hasOwnerLink: true }),
          };
        }
        if (path === "/api/signin?reveal=1") {
          return {
            ok: true,
            status: 200,
            json: async () => ({ ownerLink: "https://pig-roam.local/_p4/sign-in/owner/#tok" }),
          };
        }
        if (path === "/api/things/invites" && opts?.method === "POST") {
          if (inviteStatus !== 201) return { ok: false, status: inviteStatus };
          return { ok: true, status: 201, json: async () => ({ ok: true, url: inviteUrl }) };
        }
        if (path.startsWith("/api/things/invites/") && opts?.method === "DELETE") {
          revokedPath = path;
          return { ok: true, status: 200, json: async () => ({ ok: true }) };
        }
        return { ok: false, status: 404 };
      },
    };

    const view = createAnotherDeviceView({ shell, autoLoad: false });
    await view.loadStatus();
    expect(view.element.querySelector("[data-another-device-reveal-owner]")).not.toBeNull();

    await view.createInvite("Phone");
    expect(view.getState().kind).toBe("ready");
    expect(view.element.querySelector("[data-another-device-url]").getAttribute("href")).toBe(inviteUrl);

    await view.revoke();
    expect(revokedPath).toBe("/api/things/invites/inv42");
    expect(view.getState().kind).toBe("idle");

    // Reject unsafe URL from server.
    inviteUrl = "javascript:alert(1)";
    await view.createInvite("Bad");
    expect(view.getState().kind).toBe("error");
    expect(view.element.querySelector("[data-another-device-url]")).toBeNull();

    // Fail-closed 401 and 403.
    inviteStatus = 401;
    await view.createInvite("Unauth");
    expect(view.getState()).toMatchObject({ kind: "unauthorized", status: 401 });
    expect(view.element.querySelector('[data-another-device-auth-error="401"]')).not.toBeNull();

    inviteStatus = 403;
    await view.createInvite("Forbidden");
    expect(view.getState()).toMatchObject({ kind: "unauthorized", status: 403 });
    expect(view.element.querySelector('[data-another-device-auth-error="403"]')).not.toBeNull();
    view.dispose();
  });

  test("AnotherDevice revokes a link once, and the answer does not remove a newer link", async () => {
    const deletes = [];
    let created = 0;
    const shell = {
      fetchResponse(path, opts) {
        if (opts?.method === "DELETE") return new Promise((resolve) => deletes.push(resolve));
        return Promise.resolve({ ok: true, status: 201, json: async () => ({ ok: true, url: `/_p4/sign-in/invite/#inv${++created}.secret` }) });
      },
    };
    const view = createAnotherDeviceView({ shell, autoLoad: false });
    await view.createInvite();
    const first = view.revoke();
    void view.revoke();
    expect(deletes).toHaveLength(1);
    await view.createInvite();
    deletes[0]({ ok: true, status: 200, json: async () => ({ ok: true }) });
    await first;
    expect(view.getState()).toMatchObject({ kind: "ready", inviteId: "inv2" });
    view.dispose();
  });

  test("MeModalRoute navigates sections, lists/revokes sign-ins, fails closed on 403, and handles sign-out error", async () => {
    let signInsStatus = 200;
    let deletedId = "";
    const shell = {
      async fetchResponse(path, opts) {
        if (path === "/api/me/sign-ins" && !opts?.method) {
          if (signInsStatus !== 200) return { ok: false, status: signInsStatus };
          return {
            ok: true,
            status: 200,
            json: async () => ({
              rows: [
                { id: "cur", label: "MacBook", current: true },
                { id: "old", label: "Old Phone", current: false },
              ],
            }),
          };
        }
        if (path.startsWith("/api/me/sign-ins/") && opts?.method === "DELETE") {
          deletedId = path.split("/").pop();
          return { ok: true, status: 200, json: async () => ({ ok: true }) };
        }
        if (path === "/api/signin") {
          return { ok: true, status: 200, json: async () => ({ signedIn: true }) };
        }
        return { ok: false, status: 404 };
      },
    };

    let closed = false;
    const modal = createMeModalRoute({
      me: { kind: "person", name: "Owner", owner: true },
      shell,
      onClose: () => { closed = true; },
      onSignOut: async () => { throw new Error("Sign-out refused"); },
    });
    document.body.appendChild(modal.element);

    expect(modal.getSection()).toBe("profile");
    modal.element.querySelector('[data-me-nav="sign-ins"]').click();
    await new Promise((r) => setTimeout(r, 15));
    expect(modal.element.querySelector('[data-me-sign-in-row="cur"]')).not.toBeNull();
    expect(modal.element.querySelector('[data-me-sign-in-revoke="old"]')).not.toBeNull();
    modal.element.querySelector('[data-me-sign-in-revoke="old"]').click();
    await new Promise((r) => setTimeout(r, 15));
    expect(deletedId).toBe("old");

    // Fail closed 403 on sign-ins.
    signInsStatus = 403;
    modal.setSection("profile");
    modal.setSection("sign-ins");
    await new Promise((r) => setTimeout(r, 15));
    expect(modal.element.querySelector('[data-me-sign-ins-auth-error="403"]')).not.toBeNull();

    // Failed sign out stays open with alert.
    modal.element.querySelector("[data-me-sign-out]").click();
    await new Promise((r) => setTimeout(r, 15));
    expect(closed).toBe(false);
    expect(modal.element.querySelector("[data-me-sign-out-error]").textContent).toContain("Sign-out refused");

    // Escape closes.
    modal.element.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }));
    expect(closed).toBe(true);
  });

  test("the person's page in the frame: their name is changed in place, views are its sections, and a phone goes back to the list", async () => {
    const calls = [];
    let refuse = true;
    const renamed = [];
    const mounted = [];
    const page = createMeModalRoute({
      embedded: true,
      shell: createMockShell({
        async apiFetch(path, init) {
          calls.push([init?.method ?? "GET", path, init?.body]);
          if (init?.method === "PATCH") {
            if (refuse) throw new Error("That name is taken.");
            return {};
          }
          if (path.startsWith("/api/me/sign-ins")) return { me: { kind: "person", person: "p1", name: "Ada", owner: true } };
          return { groups: [{ name: "Crew" }, { name: "Crew" }], canRename: true };
        },
      }),
      mountView: (id, host) => {
        mounted.push(["open", id]);
        host.textContent = id;
        return () => mounted.push(["close", id]);
      },
      onHelp: () => mounted.push(["help"]),
      onRename: (name) => renamed.push(name),
    });
    const at = (selector) => page.element.querySelector(selector);
    document.body.append(page.element);
    at('[data-me-nav="profile"]').focus();
    const help = at('[data-roam-action="help"]');
    await new Promise((r) => setTimeout(r));
    // A row under a press as the name comes in is still the row that was pressed.
    expect(at('[data-roam-action="help"]')).toBe(help);
    // Their name came in, and the focus stayed.
    expect(document.activeElement).toBe(at('[data-me-nav="profile"]'));
    expect(at("[data-me-modal-close]")).toBeNull();
    expect(at("[data-me-sign-out]")).toBeNull();
    expect(at(".pg-cs-me-name").textContent).toBe("Ada");
    expect(at("[data-me-role]").textContent).toContain("Owner");
    expect(at("[data-me-groups]").textContent).toBe("GroupsCrew");

    const leaveWith = async (text) => {
      const field = at("[data-me-name-field]");
      field.value = text;
      field.dispatchEvent(new Event("input"));
      field.dispatchEvent(new Event("blur"));
      await new Promise((r) => setTimeout(r));
    };
    await leaveWith("  ");
    expect(at("[data-me-name-field]").value).toBe("Ada");
    await leaveWith("Grace");
    expect(at("[data-me-name-error]").textContent).toBe("That name is taken.");
    expect(at("[data-me-name-field]").value).toBe("Grace");
    // The same name isn't sent again as it stands.
    at("[data-me-name-field]").dispatchEvent(new Event("blur"));
    await new Promise((r) => setTimeout(r));
    refuse = false;
    await leaveWith("Grace H");
    expect(calls.filter(([method]) => method === "PATCH").map(([, path, body]) => [path, JSON.parse(body).name])).toEqual([
      ["/api/things/persons/p1", "Grace"], ["/api/things/persons/p1", "Grace H"],
    ]);
    expect(renamed).toEqual(["Grace H"]);
    expect(at(".pg-cs-me-name").textContent).toBe("Grace H");

    expect(page.element.hasAttribute("data-me-open")).toBe(false);
    at('[data-me-nav="shortcuts"]').click();
    expect(page.element.hasAttribute("data-me-open")).toBe(true);
    at("[data-me-back]").click();
    expect(page.element.hasAttribute("data-me-open")).toBe(false);
    at('[data-me-nav="sign-ins"]').click();
    page.close();
    expect(mounted).toEqual([["open", "gui-commands-keys"], ["close", "gui-commands-keys"], ["open", "gui-auth-sign-ins"], ["close", "gui-auth-sign-ins"]]);
  });

  test("the page's own parts are listed by a name a person reads", () => {
    expect(["@pig-roam/gui-auth-providers", "@pig-roam/gui-coding", "@you/word-count"].map(inWords)).toEqual(["Providers and sign-ins", "Coding page", "Word count"]);
    const parts = readdirSync(join(import.meta.dir, ".."), { withFileTypes: true }).filter((entry) => entry.isDirectory()).map((entry) => entry.name);
    expect(parts.filter((part) => inWords(`gui-${part.replaceAll("_", "-")}`).startsWith("Gui "))).toEqual([]);
  });

  test("MeModalRoute respects ownSignIn fallback and fails closed when DELETE sign-in returns 403", async () => {
    const shell = {
      async fetchResponse(path, opts) {
        if (path === "/api/me/sign-ins" && !opts?.method) {
          return {
            ok: true,
            status: 200,
            json: async () => ({
              ownSignIn: "mine",
              rows: [
                { id: "mine", label: "Current Session" },
                { id: "other", label: "Other Session" },
              ],
            }),
          };
        }
        if (path === "/api/me/sign-ins/other" && opts?.method === "DELETE") {
          return { ok: false, status: 403, json: async () => ({ error: "Forbidden" }) };
        }
        return { ok: false, status: 404 };
      },
    };

    const modal = createMeModalRoute({
      me: { kind: "person", name: "Owner", owner: true },
      shell,
    });
    document.body.appendChild(modal.element);
    modal.element.querySelector('[data-me-nav="sign-ins"]').click();
    await new Promise((r) => setTimeout(r, 15));
    expect(modal.element.querySelector('[data-me-sign-in-row="mine"]')).not.toBeNull();
    expect(modal.element.querySelector('[data-me-sign-in-revoke="mine"]')).toBeNull();

    modal.element.querySelector('[data-me-sign-in-revoke="other"]').click();
    await new Promise((r) => setTimeout(r, 15));
    expect(modal.element.querySelector('[data-me-sign-ins-auth-error="403"]')).not.toBeNull();
    expect(modal.element.querySelectorAll("[data-me-sign-in-row]").length).toBe(0);
  });

  test("PluginsPage shows What changed preview, runtime error badges, origin groups, and AddPlugin helper", async () => {
    const sheetHost = document.createElement("div");
    document.body.appendChild(sheetHost);
    const t = makeTranslator("en");
    const snap = {
      owner: true,
      supervised: true,
      plugins: [
        { plugin: "my-tool", origin: "yours", sourceLabel: "~/plugins/my-tool", errorCount: 2 },
        { plugin: "@pig-roam/gui-chrome-shell", origin: "builtin" },
      ],
      marks: { dirty: ["my-tool"], install: ["new-pkg"], base: ["base.go"] },
      failures: [],
      pageErrors: [{ plugin: "@pig-roam/gui-chrome-shell", count: 1, message: "boom" }],
      problems: [],
    };
    const preview = buildChangePreview(snap, t);
    expect(preview.length).toBe(3);

    const installed = [];
    const cancelled = [];
    const page = createPluginsPage({
      sheetHost,
      snapshot: snap,
      addPlugin: {
        onLookup: async () => ({
          kind: "ready",
          ticket: "tk-1",
          name: "cool-plugin",
          version: "1.2.3",
          requires: ["dep-a"],
        }),
        onInstall: async (ticket, reqs) => {
          installed.push({ ticket, reqs });
          return { ok: true };
        },
        onCancel: (ticket) => { cancelled.push(ticket); },
      },
    });

    // Origin groups present.
    expect(page.element.querySelector('[data-chrome-plugins-group="yours"]')).not.toBeNull();
    expect(page.element.querySelector('[data-chrome-plugins-group="builtin"]')).not.toBeNull();

    // Runtime error badges present.
    expect(
      page.element.querySelector('[data-chrome-plugin="my-tool"]').querySelector('[data-chrome-plugin-errors="2"]')
    ).not.toBeNull();
    expect(
      page.element
        .querySelector('[data-chrome-plugin="@pig-roam/gui-chrome-shell"]')
        .querySelector('[data-chrome-plugin-errors="1"]')
    ).not.toBeNull();

    // What changed preview sheet opens.
    page.element.querySelector("[data-chrome-plugins-changes-row]").click();
    const sheet = sheetHost.querySelector("[data-chrome-plugins-changes-sheet]");
    expect(sheet).not.toBeNull();
    expect(sheet.querySelector('[data-chrome-plugins-change="my-tool"]')).not.toBeNull();
    expect(sheet.querySelector('[data-chrome-plugins-change="new-pkg"]')).not.toBeNull();
    expect(sheet.querySelector('[data-chrome-plugins-change="base:base.go"]')).not.toBeNull();

    // Inline Add Plugin helper validates, looks up, cancels stale preview on edit, and installs.
    expect(validatePluginSource("javascript:bad").ok).toBe(false);
    expect(validatePluginSource("bad\x00source").ok).toBe(false);
    page.element.querySelector("[data-chrome-add-plugin]").click();
    const input = page.element.querySelector("[data-chrome-add-plugin-input]");
    input.value = "npm:cool-plugin";
    input.dispatchEvent(new Event("input"));
    page.element.querySelector("[data-chrome-add-plugin-lookup]").click();
    await new Promise((r) => setTimeout(r, 10));
    expect(page.element.querySelector("[data-chrome-add-plugin-preview]")).not.toBeNull();

    // Editing input clears preview and cancels previous ticket.
    input.value = "npm:other";
    input.dispatchEvent(new Event("input"));
    expect(cancelled).toEqual(["tk-1"]);

    // Manual helper mode (no onLookup) shows guidance.
    const manual = createAddPluginHelper();
    manual.open();
    expect(manual.element.querySelector("[data-chrome-add-plugin-manual]")).not.toBeNull();

    // Re-lookup and install on page.
    page.element.querySelector("[data-chrome-add-plugin-lookup]").click();
    await new Promise((r) => setTimeout(r, 10));
    page.element.querySelector("[data-chrome-add-plugin-install]").click();
    await new Promise((r) => setTimeout(r, 10));
    expect(installed).toEqual([{ ticket: "tk-1", reqs: ["dep-a"] }]);
    page.dispose();
  });

  test("PolicyPage renders layer states read-only and hides for non-owners", () => {
    const t = makeTranslator("en");
    const empty = {
      owner: true,
      layers: [
        { layer: "admin", read: "absent", sources: [] },
        { layer: "organization", read: "absent", sources: [] },
        { layer: "pi", read: "absent", sources: [] },
      ],
      entries: [],
    };
    expect(computePolicyStatus(empty, t).kind).toBe("empty");

    const loaded = {
      owner: true,
      layers: [
        { layer: "admin", read: "read", sources: ["/etc/pig-roam/policy.json"] },
        { layer: "organization", read: "absent", sources: [] },
        { layer: "pi", read: "held", sources: ["~/.pig-roam/pig-roam.json"] },
      ],
      entries: [
        {
          key: "tools",
          layer: "admin",
          fields: [{ field: "bash", effective: false, state: "applied" }],
          lock: { state: "enforced" },
        },
      ],
      restrictions: [{ name: "workspace", by: "admin", make: "deny", allowCount: 1, denyCount: 2 }],
      problems: [],
    };
    expect(computePolicyStatus(loaded, t).kind).toBe("held");

    const policyPage = createPolicyPage({ snapshot: loaded });
    expect(policyPage.element.querySelector('[data-chrome-policy-file="admin"]')).not.toBeNull();
    expect(policyPage.element.querySelector('[data-chrome-policy-field="tools/bash"]')).not.toBeNull();
    expect(policyPage.element.querySelector('[data-chrome-policy-lock="tools"]')).not.toBeNull();
    expect(policyPage.element.querySelector('[data-chrome-policy-restriction="workspace"]')).not.toBeNull();

    // Non-owner hides completely.
    policyPage.update({ ...loaded, owner: false });
    expect(policyPage.element.classList.contains("pg-cs-hidden")).toBe(true);
    expect(policyPage.element.children.length).toBe(0);
    policyPage.dispose();
  });

  test("PhoneBar compact mode updates accessible account label and opens account modal hook", () => {
    const slot = createTopBarSlotController();
    const sheetHost = document.createElement("div");
    document.body.appendChild(sheetHost);
    let modalOpened = false;
    const bar = createPhoneBar({
      page: { kind: "home" },
      entries: [{ id: "coding", title: "Coding", path: "/?app=coding" }],
      chip: { kind: "changed", count: 2 },
      connection: { kind: "offline" },
      me: { kind: "person", name: "Bob" },
      compact: true,
      slotController: slot,
      sheetHost,
      onOpenAccountModal: () => { modalOpened = true; },
    });

    expect(bar.element.getAttribute("data-phone-compact")).toBe("true");
    const acctBtn = bar.element.querySelector("[data-account-menu]");
    expect(acctBtn.getAttribute("aria-label")).toContain("2 changes");
    expect(acctBtn.getAttribute("aria-label")).toContain("Offline");

    acctBtn.click();
    sheetHost.querySelector("[data-account-me]").click();
    expect(modalOpened).toBe(true);
    bar.dispose();
  });

  test("Wave 19C LanguagePicker exposes all 7 locales and plugins-page helpers format host/restart text", async () => {
    const { createLanguagePicker } = await import("./language.ts");
    const { failsOnHostLabel, restartWhyText } = await import("./plugins-page.ts");
    const { makeTranslator } = await import("./types.ts");
    const t = makeTranslator("en");
    const fetched = [];
    const shell = {
      apiFetch: async (path) => {
        fetched.push(path);
        return path.startsWith("/api/i18n/") ? { messages: { language: "日本語" } } : {};
      },
      setLocale: async () => {},
    };
    const picker = createLanguagePicker({ shell, t });
    const opts = Array.from(picker.element.querySelectorAll("option")).map((o) => o.getAttribute("value"));
    for (const code of ["system", "en", "de", "ja", "zh-Hans", "zh-Hant", "ko", "es", "fr"]) {
      expect(opts.includes(code)).toBe(true);
    }
    const sel = picker.element.querySelector("select");
    sel.value = "zh-Hans";
    sel.dispatchEvent(new Event("change"));
    await new Promise((r) => setTimeout(r, 15));
    expect(fetched.some((u) => u.startsWith("/api/i18n/zh-Hans?"))).toBe(true);
    // Legacy "zh" preference normalizes cleanly to "zh-Hans".
    picker.setValue("system");
    const pickerLegacy = createLanguagePicker({
      shell: {
        apiFetch: async (path) => (path === "/api/preferences" ? { locale: "zh" } : { messages: { language: "言語" } }),
        setLocale: async () => {},
      },
      t,
    });
    expect(await pickerLegacy.loadPreference()).toBe("zh-Hans");

    expect(failsOnHostLabel("server", t)).toBe("Fails on server");
    expect(failsOnHostLabel("web", t)).toBe("Fails on page");
    expect(failsOnHostLabel("session:abc", t)).toBe("Fails on session");
    expect(restartWhyText([], t)).toBe("Restart needed: device policy changed");
    expect(restartWhyText(["/srv/a/base.ts"], t)).toBe("Restart needed: a/base.ts changed");
    expect(restartWhyText(["/srv/a/base.ts", "/srv/b/c.ts", "/srv/d/e.ts"], t)).toBe(
      "Restart needed: a/base.ts and 2 other files changed"
    );
  });
});
