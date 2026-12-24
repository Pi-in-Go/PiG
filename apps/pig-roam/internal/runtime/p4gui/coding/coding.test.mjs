import assert from "node:assert/strict";
import { afterEach, beforeEach, describe, it } from "node:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { hasAddChoices, hasUnopenedThings, renderAddViewButton } from "./add-view.ts";
import { mountCodingApp } from "./coding-app.ts";
import { ensureStylesheet } from "./dom.ts";
import { renderFocusHeader } from "./focus-header.ts";
import { createInboxStore, renderInboxView } from "./inbox-view.ts";
import { renderMainHeader } from "./main-header.ts";
import { renderPlacePicker } from "./place-picker.ts";
import { createRailStore } from "./rail-data.ts";
import { renderRailDialog } from "./rail-dialogs.ts";
import { renderRailFoot } from "./rail-foot.ts";
import { formatInboxBadge, formatInboxLabel, renderRailInboxButton } from "./rail-inbox.ts";
import { buildLevel, buildRowMenuItems, groupThingsByKind } from "./rail-model.ts";
import { renderRailNew, renderRailNewIcon } from "./rail-new.ts";
import { renderRailSearch, renderRailSearchIcon } from "./rail-search.ts";
import { renderPlacesSection } from "./rail-sections.ts";
import {
  DEFAULT_RAIL_SWITCHES,
  loadRailSwitches,
  nextRailThings,
  normalizeRailSwitches,
  RAIL_SWITCHES_STORAGE_KEY,
  renderThingsSwitchButton,
  saveRailSwitches,
} from "./rail-switches.ts";
import { renderRailView } from "./rail-view.ts";
import { renderSessionArea, SESSION_SPLIT_KEY, clampSplitShare, quantizeSplitPct } from "./session-area.ts";
import { renderSessionHere } from "./session-here.ts";
import { renderSessionMarkIcon, renderSessionTime } from "./session-rows.ts";
import { createSessionSettingsStore, renderSessionSettings } from "./session-settings.ts";
import { renderSessionStrip, TRANSCRIPT_PANE_ID } from "./session-strip.ts";
import { createSessionTabsModel } from "./session-tabs.ts";
import { renderSessionThings } from "./session-things.ts";
import { CODING_MANAGE, createSettingsRoute, renderSettingsView } from "./settings-route.ts";
import { renderStartComposer } from "./start-composer.ts";

function makeBaseState(overrides = {}) {
  const now = new Date().toISOString();
  return {
    theme: "dark",
    activeRoute: "coding",
    cwd: "/workspace/alpha",
    activeDurableId: null,
    activeSessionId: null,
    activeSessionTitle: null,
    streaming: false,
    messages: [],
    models: [
      { id: "claude-sonnet", name: "Claude Sonnet" },
      { id: "gpt-5", name: "GPT-5" },
    ],
    activeModel: "claude-sonnet",
    workspaceFiles: ["README.md", "src/main.ts"],
    gitDiff: "+hello\n-world",
    mcpServers: [{ id: "fs", name: "Filesystem", transport: "stdio", enabled: true }],
    skills: [{ id: "git-flow", name: "Git Flow", description: "Branch helper" }],
    promptSources: {
      cwd: "/workspace/alpha",
      agentsFiles: [{ name: "AGENTS.md", path: "/workspace/alpha/AGENTS.md", source: "project", bytes: 120 }],
      skills: [],
      templates: [],
    },
    durableConversations: [
      { id: "conv-1", title: "Fix parser", cwd: "/workspace/alpha", entryCount: 4, updatedAt: now },
      { id: "conv-2", title: "Old chat", cwd: "/workspace/alpha", entryCount: 2, updatedAt: now, archived: true },
      { id: "conv-3", title: "Global brainstorm", cwd: "", entryCount: 1, updatedAt: now },
    ],
    sessions: [],
    ...overrides,
  };
}

function makeRichShell(initialState, extra = {}) {
  let state = makeBaseState(initialState);
  const subs = new Set();
  const calls = {
    renamed: [],
    archived: [],
    deleted: [],
    selectedDurable: [],
    createdDurable: [],
    prompts: [],
    invites: [],
    models: [],
    projects: [],
  };
  const emit = () => {
    for (const fn of [...subs]) fn(state);
  };
  const shell = createMockShell({
    state,
    getState() {
      return state;
    },
    setState(patch) {
      state = { ...state, ...(typeof patch === "function" ? patch(state) : patch) };
      emit();
    },
    subscribe(fn) {
      subs.add(fn);
      return () => subs.delete(fn);
    },
    async listProjects() {
      return [
        { path: "/workspace/alpha", name: "Alpha" },
        { path: "/workspace/beta", name: "Beta" },
      ];
    },
    async selectProject(path) {
      calls.projects.push(path);
      state = { ...state, cwd: path };
      emit();
      return path;
    },
    async selectDurableConversation(idOrObj) {
      const id = typeof idOrObj === "string" ? idOrObj : idOrObj.id;
      calls.selectedDurable.push(id);
      const found = state.durableConversations.find((c) => c.id === id);
      state = { ...state, activeDurableId: id, activeSessionTitle: found?.title || id };
      emit();
    },
    async createDurableConversation(opts) {
      calls.createdDurable.push(opts);
      const conv = {
        id: `conv-new-${calls.createdDurable.length}`,
        title: opts.title || "Session",
        cwd: opts.cwd || state.cwd,
        entryCount: 0,
        updatedAt: new Date().toISOString(),
      };
      state = {
        ...state,
        durableConversations: [conv, ...state.durableConversations],
        activeDurableId: conv.id,
        activeSessionTitle: conv.title,
      };
      emit();
      return conv;
    },
    async renameSession(id, title) {
      calls.renamed.push({ id, title });
      state = {
        ...state,
        durableConversations: state.durableConversations.map((c) => (c.id === id ? { ...c, title } : c)),
      };
      emit();
      return state.durableConversations.find((c) => c.id === id);
    },
    async archiveSession(id, archived = true) {
      calls.archived.push({ id, archived });
      state = {
        ...state,
        durableConversations: state.durableConversations.map((c) => (c.id === id ? { ...c, archived } : c)),
      };
      emit();
      return state.durableConversations.find((c) => c.id === id);
    },
    async deleteSession(id) {
      calls.deleted.push(id);
      state = {
        ...state,
        durableConversations: state.durableConversations.filter((c) => c.id !== id),
      };
      emit();
    },
    async sendPrompt(prompt, opts) {
      calls.prompts.push({ prompt, opts });
    },
    setModel(modelId) {
      calls.models.push(modelId);
      state = { ...state, activeModel: modelId };
    },
    async createRemoteInvite(opts) {
      calls.invites.push(opts);
      return { url: "https://pig-roam.local/invite/abc" };
    },
    async apiFetch(path) {
      if (path === "/api/p4/coding/layout") {
        return { codingPlugin: "pi.coding", layoutPlugin: "pi.layout", panes: ["transcript", "files"] };
      }
      return {};
    },
    ...extra,
  });
  return { shell, calls };
}

describe("@pig-roam/gui-coding DOM components", () => {
  // Every test file shares one global object, so a test's window is put back.
  const { window: ownWindow } = globalThis;
  afterEach(() => {
    globalThis.window = ownWindow;
  });

  beforeEach(() => {
    // What another test saved on this device is not this test's choice.
    delete globalThis.localStorage;
    createTestDOM();
  });

  it("loads styles.css once via pluginAssetUrl without duplicates", () => {
    const { shell } = makeRichShell();
    ensureStylesheet(shell, "@pig-roam/gui-coding");
    ensureStylesheet(shell, "@pig-roam/gui-coding");
    const links = document.head.querySelectorAll("link");
    assert.equal(links.length, 1);
    assert.equal(links[0].getAttribute("href"), "/plugins/@pig-roam/gui-coding/assets/styles.css");
  });

  it("shows and sorts saved conversations by the milliseconds the server gives them", () => {
    const now = Date.now();
    const { shell } = makeRichShell({
      durableConversations: [
        { id: "old", title: "A first", cwd: "/workspace/alpha", entryCount: 1, updatedAt: now - 3 * 3600_000 },
        { id: "new", title: "B second", cwd: "/workspace/alpha", entryCount: 1, updatedAt: now - 5 * 60_000 },
      ],
    });
    const store = createRailStore(shell, { onChange() {}, onSelectTarget() {}, onOpenSettings() {} });
    store.model.toggle("/workspace/alpha", true);
    const nav = renderRailView({ model: store.model, onDialog() {} });
    assert.deepEqual(nav.querySelectorAll("[data-coding-session-time]").map((time) => time.textContent), ["5m", "3h"]);
  });

  it("supports rail section expansion, selection, things toggle, and older sessions fold", async () => {
    const now = Date.now();
    const many = Array.from({ length: 7 }, (_, i) => ({
      id: `s-${i}`,
      title: `Session ${i}`,
      cwd: "/workspace/alpha",
      entryCount: 1,
      updatedAt: new Date(now - i * 60000).toISOString(),
    }));
    const { shell, calls } = makeRichShell({ durableConversations: many });
    let rerenders = 0;
    const dialogs = [];
    const store = createRailStore(shell, {
      onChange: () => {
        rerenders++;
      },
      onSelectTarget: () => {},
      onOpenSettings: () => {},
    });

    await store.loadAsync();

    // Collapsed project shows no nested level; expanding shows sessions + "2 older"
    store.model.toggle("/workspace/alpha", true);
    const nav = renderRailView({
      model: store.model,
      onDialog: (d) => dialogs.push(d),
    });
    document.body.appendChild(nav);

    const olderBtn = nav.querySelector("[data-coding-older]");
    assert.ok(olderBtn, "expected older button for >5 sessions");
    assert.equal(olderBtn.textContent, "2 older");
    olderBtn.click();
    assert.ok(nav.querySelector('[data-coding-row="s-6"]'), "clicking older reveals remaining sessions");

    // The foot has the one things switch.
    const foot = renderRailFoot({
      root: "pi",
      rootName: "Global",
      settingsOpen: false,
      things: store.model.things,
      onChangeThings: (next) => store.model.setThings(next),
      onOpenSettings() {},
    });
    const sw = foot.querySelector("[data-coding-things-switch]");
    assert.equal(sw.getAttribute("data-coding-things-switch"), "content");
    sw.click();
    assert.equal(store.model.things, "all");

    // Select a session row
    nav.querySelector('[data-coding-row="s-0"]').click();
    assert.deepEqual(calls.selectedDurable, ["s-0"]);

    // Verify re-render with things on shows inherited and root groups
    const sec = renderPlacesSection({
      root: "pi",
      model: store.model,
      onDialog: (d) => dialogs.push(d),
    });
    const fold = sec.querySelector('[data-coding-things-fold="above"]');
    assert.ok(fold, "expected inherited things fold");
    // The whole line is the button, its count and chevron at its end, as upstream's FoldLine.
    assert.equal(fold.tagName, "BUTTON");
    assert.equal(fold.getAttribute("aria-expanded"), "false");
    assert.equal(fold.querySelector("[data-coding-things-fold-name]").textContent, "Inherited");
    assert.match(fold.querySelector(".pgc-session-time").textContent, /^[1-9]\d*$/);
    assert.ok([...fold.children].at(-1).classList.contains("pgc-chevron"));
    assert.ok(rerenders > 0);
  });

  it("opens rename, archive, and delete dialogs and runs mutations", async () => {
    const { shell, calls } = makeRichShell();
    const store = createRailStore(shell, {
      onChange: () => {},
      onSelectTarget: () => {},
      onOpenSettings: () => {},
    });
    const row = {
      kind: "workspace",
      workspace: "conv-1",
      parent: "/workspace/alpha",
      workspaceKind: "session",
      name: "Fix parser",
      durableId: "conv-1",
      presence: { kind: "present" },
    };

    const items = store.model.menu(row).items;
    const renameItem = items.find((i) => i.id === "rename");
    const archiveItem = items.find((i) => i.id === "archive");
    const removeItem = items.find((i) => i.id === "remove");
    assert.ok(renameItem && archiveItem && removeItem);
    assert.equal(removeItem.danger, true);

    // Rename dialog
    let closed = false;
    const renameDlg = renderRailDialog({
      dialog: renameItem.dialog,
      shell,
      onClose: () => {
        closed = true;
      },
    });
    document.body.appendChild(renameDlg);
    const input = renameDlg.querySelector("[data-coding-rename-input]");
    input.value = "Fix AST parser";
    renameDlg.querySelector("[data-coding-rename-save]").click();
    await Promise.resolve();
    await Promise.resolve();
    assert.deepEqual(calls.renamed, [{ id: "conv-1", title: "Fix AST parser" }]);
    assert.equal(closed, true);

    // Archive dialog
    const archDlg = renderRailDialog({
      dialog: archiveItem.dialog,
      shell,
      onClose: () => {},
    });
    document.body.appendChild(archDlg);
    archDlg.querySelector("[data-coding-archive-confirm]").click();
    await Promise.resolve();
    assert.deepEqual(calls.archived, [{ id: "conv-1", archived: true }]);

    // Delete confirmation dialog
    const delDlg = renderRailDialog({
      dialog: removeItem.dialog,
      shell,
      onClose: () => {},
    });
    document.body.appendChild(delDlg);
    assert.ok(delDlg.textContent.includes("This can't be undone."));
    delDlg.querySelector("[data-coding-confirm-delete]").click();
    await Promise.resolve();
    assert.deepEqual(calls.deleted, ["conv-1"]);
  });

  it("says what somebody may do before it invites them", async () => {
    const asked = [];
    const share = renderRailDialog({
      dialog: { kind: "share", workspace: "ws", name: "Tiles" },
      shell: { createRemoteInvite: async (what) => { asked.push(what.role); return { url: "/link" }; }, inviteLink: (url) => [Object.assign(document.createElement("i"), { textContent: `open ${url}` })] },
      onClose: () => {},
    });
    const role = share.querySelector("select");
    const invite = [...share.querySelectorAll("button")].find((b) => b.textContent === "Create invite link");
    assert.ok(share.textContent.includes("work on this computer as you"));
    invite.click();
    await new Promise((done) => setImmediate(done));
    assert.ok(share.textContent.includes("open /link"), "the link is shown as the page shows every invite");
    role.value = "guest";
    role.dispatchEvent(new Event("change"));
    assert.ok(!share.textContent.includes("work on this computer as you"));
    assert.ok(share.textContent.includes("A guest reads the chats here."));
    invite.click();
    await new Promise((done) => setImmediate(done));
    assert.deepEqual(asked, ["member", "guest"]);
  });

  it("filters and selects a place in PlacePicker", () => {
    let chosen = "pi";
    const picker = renderPlacePicker({
      root: "pi",
      value: chosen,
      places: [
        { workspace: "pi", kind: "pi", name: "Global", path: "", text: "Global" },
        { workspace: "/w/alpha", kind: "project", name: "Alpha", path: "/w/alpha", text: "Alpha" },
        { workspace: "/w/beta", kind: "project", name: "Beta", path: "/w/beta", text: "Beta" },
      ],
      onChange: (next) => {
        chosen = next;
      },
    });
    document.body.appendChild(picker);

    picker.querySelector("[data-coding-where]").click();
    const search = picker.querySelector("[data-coding-where-query]");
    assert.ok(search, "search input should appear when open");
    search.value = "bet";
    search.dispatchEvent(new Event("input"));

    const rows = picker.querySelectorAll("[data-coding-where-place]");
    assert.equal(rows.length, 1);
    rows[0].click();
    assert.equal(chosen, "/w/beta");
    assert.equal(picker.querySelector("[data-coding-where]").getAttribute("data-coding-where"), "/w/beta");
  });

  it("submits StartComposer creating a conversation and sending the first prompt", async () => {
    const { shell, calls } = makeRichShell();
    let created = null;
    const node = renderStartComposer({
      root: "pi",
      place: "/workspace/alpha",
      places: [
        { workspace: "pi", kind: "pi", name: "Global", path: "", text: "Global" },
        { workspace: "/workspace/alpha", kind: "project", name: "Alpha", path: "/workspace/alpha", text: "Alpha" },
      ],
      shell,
      onCreated: (id, prompt, place) => {
        created = { id, prompt, place };
      },
    });
    document.body.appendChild(node);

    const ta = node.querySelector("[data-coding-start-input]");
    ta.value = "Write unit tests for auth";
    node.querySelector("[data-coding-start-form]").dispatchEvent(new Event("submit", { cancelable: true }));
    await new Promise((r) => setTimeout(r, 10));

    assert.equal(calls.createdDurable.length, 1);
    assert.equal(calls.createdDurable[0].cwd, "/workspace/alpha");
    assert.equal(calls.prompts.length, 1);
    assert.equal(calls.prompts[0].prompt, "Write unit tests for auth");
    assert.ok(created);
    assert.equal(created.place, "/workspace/alpha");
  });

  it("switches views and keeps transcript mounted in SessionStrip and handles SessionThings", () => {
    const panes = [
      {
        pane: TRANSCRIPT_PANE_ID,
        title: "Chat",
        closable: false,
        render: () => {
          const d = document.createElement("div");
          d.textContent = "transcript-body";
          return d;
        },
      },
      {
        pane: "side:files",
        title: "Files",
        closable: true,
        unseen: true,
        render: () => {
          const d = document.createElement("div");
          d.textContent = "files-body";
          return d;
        },
      },
    ];

    let focused = "side:files";
    let closed = null;
    let openedThing = null;

    const things = renderSessionThings({
      session: "conv-1",
      rows: [
        { thing: "t-fixed", workspace: "conv-1", thingKind: "agent", name: "Fixed", fixed: true },
        { thing: "t-notes", workspace: "conv-1", thingKind: "notes", name: "Notes" },
        { thing: "t-mcp", workspace: "conv-1", thingKind: "mcp", name: "GitHub MCP" },
      ],
      onOpenThing: (tid) => {
        openedThing = tid;
      },
    });
    assert.ok(things);
    assert.equal(things.querySelector("[data-coding-things]").textContent, "Things · 2");

    const strip = renderSessionStrip({
      panes,
      focused,
      end: things,
      onFocus: (p) => {
        focused = p;
      },
      onClose: (p) => {
        closed = p;
      },
    });
    document.body.appendChild(strip);

    // Chat body stays mounted with hidden=true while side pane is shown
    const chatBody = strip.querySelector(`[data-coding-strip-body="${TRANSCRIPT_PANE_ID}"]`);
    assert.equal(chatBody.hidden, true);
    assert.ok(strip.querySelector('[data-coding-unseen="side:files"]'));

    strip.querySelector('[data-coding-chip-close="side:files"]').click();
    assert.equal(closed, "side:files");

    // Clicking Things · 2 opens popover and selecting item invokes onOpenThing
    things.querySelector("[data-coding-things]").click();
    things.querySelector('[data-coding-thing-item="t-notes"]').click();
    assert.equal(openedThing, "t-notes");

    // Desktop split pane layout
    const area = renderSessionArea({ panes, focused: "side:files", narrow: false, onFocus: () => {}, onClose: () => {} });
    assert.equal(area.querySelector("[data-coding-pane-grid]").getAttribute("data-coding-pane-grid"), "split");
  });

  it("supports MainHeader and FocusHeader gear modes (toggle, only, none) and SettingsRoute", () => {
    let shown = false;
    const settings = createSettingsRoute({
      getShown: () => shown,
      onOpen: () => {
        shown = true;
      },
      onClose: () => {
        shown = false;
      },
    });

    const mainHdr = renderMainHeader({
      name: "Fix parser",
      gear: "toggle",
      settings,
    });
    const gear = mainHdr.querySelector("[data-coding-settings-gear]");
    assert.equal(gear.getAttribute("data-coding-settings-gear"), "off");
    gear.click();
    assert.equal(shown, true);

    let renamed = null;
    const focusHdr = renderFocusHeader({
      target: { kind: "thing", id: "t-1", name: "AGENTS.md", targetKind: "instructions", gear: "only" },
      settings,
      onRenameThing: (n) => {
        renamed = n;
      },
    });
    assert.equal(focusHdr.getAttribute("data-coding-focus-header"), "thing");
    const onlyGear = focusHdr.querySelector("[data-coding-settings-gear]");
    assert.equal(onlyGear.disabled, true);
    const titleInput = focusHdr.querySelector("[data-coding-thing-title]");
    assert.ok(titleInput, "inline rename input appears while settings/only is active");
    titleInput.value = "INSTRUCTIONS.md";
    titleInput.dispatchEvent(new Event("blur"));
    assert.equal(renamed, "INSTRUCTIONS.md");

    const noneHdr = renderFocusHeader({
      target: { kind: "person", id: "p-1", name: "Anna", gear: "none" },
      settings,
    });
    assert.equal(noneHdr.querySelector("[data-coding-settings-gear]"), null);

    // Settings view exposes CODING_MANAGE rows
    assert.deepEqual(CODING_MANAGE, ["opensWith", "inheritThings"]);
    const { shell } = makeRichShell();
    let backed = false;
    const sView = renderSettingsView({
      target: { kind: "workspace", id: "conv-1", name: "Fix parser", targetKind: "session", gear: "toggle" },
      shell,
      onBack: () => {
        backed = true;
      },
    });
    assert.ok(sView.querySelector('[data-coding-manage-row="opensWith"]'));
    assert.ok(sView.querySelector('[data-coding-manage-row="inheritThings"]'));
    sView.querySelector("[data-coding-settings-back]").click();
    assert.equal(backed, true);
  });

  it("renders SessionHere presence initials and SessionRows marks/time", () => {
    const here = renderSessionHere({
      session: "conv-1",
      selfPersonId: "me",
      people: [
        { person: "me", name: "Owner" },
        { person: "p1", name: "Anna" },
        { person: "p2", name: "Leo" },
        { person: "p3", name: "Sam" },
        { person: "p4", name: "Mira" },
      ],
    });
    assert.ok(here);
    assert.equal(here.getAttribute("data-coding-here"), "4");
    assert.ok(here.textContent.includes("+1"));

    const markWorking = renderSessionMarkIcon({
      kind: "workspace",
      workspace: "conv-1",
      parent: "pi",
      workspaceKind: "session",
      name: "Run",
      presence: { kind: "present", working: true },
    });
    assert.equal(markWorking.getAttribute("data-session-mark"), "working");

    const tEl = renderSessionTime({
      kind: "workspace",
      workspace: "conv-1",
      parent: "pi",
      workspaceKind: "session",
      name: "Run",
      presence: { kind: "present", touchedAt: new Date(Date.now() - 120000).toISOString() },
    });
    assert.equal(tEl.textContent, "2m");
  });

  it("mounts full CodingApp, opens Settings via rail foot gear, and navigates back", () => {
    const { shell } = makeRichShell();
    const mount = document.createElement("div");
    document.body.appendChild(mount);

    const handle = mountCodingApp(mount, shell);
    assert.ok(mount.querySelector("[data-coding-app]"));
    assert.ok(mount.querySelector("[data-coding-start-composer]"));

    // New and the RailFoot gear open here. The frame is told, as it may be showing a chat instead of this pane.
    let shown = 0;
    const savedWindow = globalThis.window;
    globalThis.window = { ...savedWindow, dispatchEvent: (ev) => { if (ev.type === "pig-roam:coding") shown++; return true; } };
    mount.querySelector("[data-coding-new]").click();
    assert.equal(handle.getRoute().kind, "start");
    mount.querySelector("[data-coding-pi-settings]").click();
    globalThis.window = savedWindow;
    assert.equal(shown, 2);
    assert.equal(handle.getRoute().kind, "settings");
    assert.ok(mount.querySelector("[data-coding-settings]"));

    // The gear that opened Settings closes it, as upstream's.
    assert.equal(mount.querySelector("[data-coding-settings-back]"), null);
    mount.querySelector("[data-coding-pi-settings]").click();
    assert.equal(handle.getRoute().kind, "main");
    assert.ok(mount.querySelector("[data-coding-start-composer]"));

    // Switch to narrow viewport and open rail drawer
    handle.setNarrow(true);
    mount.querySelector("[data-coding-rail-toggle]").click();
    assert.ok(mount.querySelector(".pgc-drawer"));

    handle.dispose();
  });

  it("exports rail helpers (buildLevel, groupThingsByKind, renderRailFoot, buildRowMenuItems)", () => {
    const lvl = buildLevel({
      workspace: "pi",
      kind: "pi",
      name: "Global",
      present: true,
      showThings: true,
      children: [
        { kind: "workspace", workspace: "c1", parent: "pi", workspaceKind: "session", name: "S1", presence: { kind: "present" } },
      ],
      things: [
        { kind: "thing", thing: "t1", workspace: "pi", thingKind: "mcp", name: "FS", from: null },
        { kind: "thing", thing: "t2", workspace: "pi", thingKind: "mcp", name: "GH", from: "root", hidden: false },
        { kind: "thing", thing: "t3", workspace: "pi", thingKind: "skill", name: "Old", from: null, hidden: true },
      ],
    });
    assert.equal(lvl.sessions.length, 1);
    assert.equal(lvl.things.kind, "ready");
    assert.equal(lvl.things.aboveCount, 1);
    assert.equal(lvl.things.hidden.length, 1);

    const grouped = groupThingsByKind([
      { kind: "thing", thing: "a", workspace: "pi", thingKind: "mcp", name: "A", from: null },
    ]);
    assert.equal(grouped.here.length, 1);

    const foot = renderRailFoot({
      root: "pi",
      rootName: "Global",
      settingsOpen: true,
      onOpenSettings: () => {},
    });
    assert.equal(foot.querySelector("[data-coding-pi-settings]").getAttribute("data-coding-pi-settings"), "on");

    const menuItems = buildRowMenuItems(
      { kind: "workspace", workspace: "c1", parent: "pi", workspaceKind: "session", name: "S1", presence: { kind: "present" } },
      {
        openRow: () => {},
        openSettings: () => {},
        copyLink: async () => {},
        renameRow: async () => {},
        toggleThingHidden: async () => {},
        archiveRow: async () => {},
        removeRow: async () => {},
      }
    );
    assert.ok(menuItems.some((m) => m.id === "rename"));
    assert.ok(menuItems.some((m) => m.id === "archive"));
    assert.ok(menuItems.some((m) => m.id === "remove" && m.danger));
  });

  it("supports @ mention completion popover, Arrow/Enter/Escape selection, and FirstLogin in StartComposer", async () => {
    const mentionCalls = [];
    const prompts = [];
    const { shell } = makeRichShell({}, {
      async apiFetch(path, opts) {
        if (path === "/api/mentions/complete") {
          const body = JSON.parse(opts.body);
          mentionCalls.push(body);
          return {
            query: body.query,
            trigger: { start: 0, end: body.cursor, query: body.query },
            items: [
              { key: "file:README.md", label: "README.md", hint: "file", typed: "README.md" },
              { key: "file:src/app.ts", label: "src/app.ts", hint: "file", typed: "src/app.ts" },
            ],
            count: 2,
          };
        }
        return {};
      },
      async sendPrompt(text) {
        prompts.push(text);
      },
    });

    const el = renderStartComposer({
      root: "pi",
      place: "/workspace/alpha",
      places: [{ workspace: "/workspace/alpha", kind: "project", name: "Alpha", path: "/workspace/alpha", text: "Alpha" }],
      shell,
    });
    const input = el.querySelector("[data-coding-start-input]");
    const popover = el.querySelector("[data-coding-mention-popover]");
    assert.equal(popover.hidden, true);

    input.value = "@re";
    input.dispatchEvent(new Event("input"));
    await new Promise((r) => setTimeout(r, 10));
    assert.equal(mentionCalls.length, 1);
    assert.equal(mentionCalls[0].cwd, "/workspace/alpha");
    assert.equal(mentionCalls[0].query, "re");
    assert.equal(popover.hidden, false);
    assert.equal(popover.querySelectorAll("[data-coding-mention-item]").length, 2);

    // ArrowDown highlights second item; Enter inserts without submitting form.
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", cancelable: true }));
    const items = popover.querySelectorAll("[data-coding-mention-item]");
    assert.equal(items[1].getAttribute("aria-selected"), "true");
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", cancelable: true }));
    assert.equal(input.value, "@src/app.ts ");
    assert.equal(popover.hidden, true);
    assert.equal(prompts.length, 0);

    // Open again and close with Escape.
    input.value = "@sr";
    input.dispatchEvent(new Event("input"));
    await new Promise((r) => setTimeout(r, 10));
    assert.equal(popover.hidden, false);
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }));
    assert.equal(popover.hidden, true);

    // FirstLogin banner appears when no models exist.
    let added = false;
    const emptyEl = renderStartComposer({
      root: "pi",
      place: "pi",
      places: [{ workspace: "pi", kind: "pi", name: "Global", path: "", text: "Global" }],
      models: [],
      shell,
      onAddProvider: () => { added = true; },
    });
    // Typing comes first: a send that finds no model keeps the message and asks.
    const banner = emptyEl.querySelector("[data-coding-first-login]");
    assert.equal(banner.hidden, true);
    emptyEl.querySelector("[data-coding-start-input]").value = "hello";
    emptyEl.querySelector("[data-coding-start-form]").dispatchEvent(new Event("submit", { cancelable: true }));
    assert.equal(banner.hidden, false);
    assert.equal(emptyEl.querySelector("[data-coding-start-input]").value, "hello");
    assert.equal(prompts.length, 0);
    emptyEl.querySelector("[data-coding-first-login-action]").click();
    assert.equal(added, true);
  });

  it("clamps and persists SessionArea split ratio via keyboard and pointer drag", () => {
    const store = new Map();
    globalThis.localStorage = {
      getItem: (k) => (store.has(k) ? store.get(k) : null),
      setItem: (k, v) => store.set(k, String(v)),
      removeItem: (k) => store.delete(k),
    };
    const winListeners = new Map();
    globalThis.window = {
      addEventListener(type, fn) {
        if (!winListeners.has(type)) winListeners.set(type, new Set());
        winListeners.get(type).add(fn);
      },
      removeEventListener(type, fn) {
        winListeners.get(type)?.delete(fn);
      },
    };
    const emitWin = (type, ev) => {
      for (const fn of Array.from(winListeners.get(type) ?? [])) fn(ev);
    };

    const resizes = [];
    const area = renderSessionArea({
      focused: "files",
      persistKey: SESSION_SPLIT_KEY,
      splitShare: 0.5,
      onFocus: () => {},
      onClose: () => {},
      onResize: (s) => resizes.push(s),
      panes: [
        { pane: TRANSCRIPT_PANE_ID, title: "Chat", closable: false, render: () => document.createTextNode("chat") },
        { pane: "files", title: "Files", closable: true, render: () => document.createTextNode("files") },
      ],
    });
    const grid = area.querySelector("[data-coding-pane-grid]");
    const divider = area.querySelector("[data-coding-divider]");
    assert.equal(grid.getAttribute("data-split-pct"), "50");

    divider.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", cancelable: true }));
    assert.equal(grid.getAttribute("data-split-pct"), "55");
    assert.equal(divider.getAttribute("aria-valuenow"), "55");
    assert.equal(store.get(SESSION_SPLIT_KEY), "0.55");

    divider.dispatchEvent(new KeyboardEvent("keydown", { key: "Home", cancelable: true }));
    assert.equal(grid.getAttribute("data-split-pct"), "20");
    divider.dispatchEvent(new KeyboardEvent("keydown", { key: "End", cancelable: true }));
    assert.equal(grid.getAttribute("data-split-pct"), "80");

    // Pointer drag clamps strictly to [0.2, 0.8].
    grid.getBoundingClientRect = () => ({ left: 0, top: 0, width: 1000, height: 600 });
    divider.dispatchEvent(new Event("pointerdown", { button: 0, pointerId: 3, clientX: 800 }));
    emitWin("pointermove", { pointerId: 3, clientX: 100 });
    emitWin("pointerup", { pointerId: 3, clientX: 100 });
    assert.equal(clampSplitShare(0.05), 0.2);
    assert.equal(clampSplitShare(0.95), 0.8);
    assert.equal(quantizeSplitPct(0.2), "20");
    assert.equal(grid.getAttribute("data-split-pct"), "20");
    assert.ok(resizes.length >= 4);
  });

  it("wires rail-data opensWith, inheritThings, moveWorkspace, and loadAsync to server endpoints with rollback", async () => {
    const requests = [];
    let failOpensWith = false;
    let failInherit = false;
    const { shell } = makeRichShell({}, {
      async apiFetch(path, opts) {
        requests.push({ path, method: opts?.method || "GET", body: opts?.body ? JSON.parse(opts.body) : null });
        if (path === "/api/p4/coding/layout") {
          return { codingPlugin: "pi.coding", layoutPlugin: "pi.layout", panes: ["transcript", "files"] };
        }
        if (path.startsWith("/api/things/workspaces") && (!opts?.method || opts.method === "GET")) {
          return { info: { workspace: "pi", parent: "", view: "terminal", showsThings: false } };
        }
        if (path === "/api/things/workspaces" && opts?.method === "PATCH") {
          if (failOpensWith) throw new Error("forbidden");
          return { ok: true };
        }
        if (path === "/api/things/managed" && opts?.method === "PATCH") {
          if (failInherit) throw new Error("forbidden");
          return { ok: true };
        }
        if (path === "/api/things/workspaces/move" && opts?.method === "POST") {
          return { ok: true, uses: {} };
        }
        return {};
      },
    });
    const store = createRailStore(shell, {
      onChange: () => {},
      onSelectTarget: () => {},
      onOpenSettings: () => {},
    });

    await store.loadAsync();
    assert.equal(store.getOpensWith("pi"), "terminal");
    assert.equal(store.getInheritThings("pi"), false);

    await store.setOpensWith("conv-1", "coding");
    assert.equal(store.getOpensWith("conv-1"), "coding");
    assert.ok(requests.some((r) => r.path === "/api/things/workspaces" && r.method === "PATCH" && r.body.view === "coding"));

    // Rollback on failure.
    failOpensWith = true;
    await assert.rejects(() => store.setOpensWith("conv-1", "broken"));
    assert.equal(store.getOpensWith("conv-1"), "coding");

    await store.setInheritThings("conv-1", false);
    assert.equal(store.getInheritThings("conv-1"), false);
    assert.ok(requests.some((r) => r.path === "/api/things/managed" && r.method === "PATCH" && r.body.showsThings === false));

    failInherit = true;
    await assert.rejects(() => store.setInheritThings("conv-1", true));
    assert.equal(store.getInheritThings("conv-1"), false);

    await store.model.moveWorkspace("conv-1", "/workspace/beta");
    assert.ok(requests.some((r) => r.path === "/api/things/workspaces/move" && r.method === "POST" && r.body.to === "/workspace/beta"));

    await store.model.moveWorkspace("conv-1", store.model.root);
    const rootMove = requests.filter((r) => r.path === "/api/things/workspaces/move" && r.method === "POST").pop();
    assert.equal(rootMove.body.to, "pi");
    const apiOnlyStore = createRailStore(
      { ...shell, renameSession: undefined },
      { onChange: () => {}, onSelectTarget: () => {}, onOpenSettings: () => {} },
    );
    await apiOnlyStore.loadAsync();
    failOpensWith = false;
    await apiOnlyStore.renameTarget(apiOnlyStore.model.root, "Workspace Pi");
    const rootRename = requests.filter((r) => r.path === "/api/things/workspaces" && r.method === "PATCH").pop();
    assert.equal(rootRename.body.workspace, "pi");
    apiOnlyStore.dispose();
    store.dispose();
  });

  it("upgrades rail-switches to v2 three-state none/content/all and filters buildLevel properly", () => {
    const storeMap = new Map();
    globalThis.localStorage = {
      getItem: (k) => (storeMap.has(k) ? storeMap.get(k) : null),
      setItem: (k, v) => storeMap.set(k, String(v)),
      removeItem: (k) => storeMap.delete(k),
    };

    assert.deepEqual(DEFAULT_RAIL_SWITCHES, { things: "content" });
    assert.deepEqual(normalizeRailSwitches(null), { things: "content" });
    assert.deepEqual(normalizeRailSwitches("not-json"), { things: "content" });
    assert.deepEqual(normalizeRailSwitches(true), { things: "all" });
    assert.deepEqual(normalizeRailSwitches(false), { things: "none" });
    assert.deepEqual(normalizeRailSwitches('{"version":1,"things":true}'), { things: "all" });
    assert.deepEqual(normalizeRailSwitches('{"showThings":false}'), { things: "none" });
    assert.deepEqual(normalizeRailSwitches('{"version":2,"things":"content"}'), { things: "content" });

    assert.equal(nextRailThings("content"), "all");
    assert.equal(nextRailThings("all"), "none");
    assert.equal(nextRailThings("none"), "content");

    saveRailSwitches({ things: "all" });
    assert.deepEqual(loadRailSwitches(), { things: "all" });
    const persisted = JSON.parse(storeMap.get(RAIL_SWITCHES_STORAGE_KEY));
    assert.equal(persisted.version, 2);
    assert.equal(persisted.things, "all");

    let current = "content";
    const swBtn = renderThingsSwitchButton({
      value: current,
      onChange: (next) => {
        current = next;
      },
    });
    assert.equal(swBtn.getAttribute("data-coding-things-switch"), "content");
    swBtn.click();
    assert.equal(current, "all");

    const sampleThings = [
      { kind: "thing", thing: "t1", workspace: "pi", thingKind: "instructions", name: "AGENTS.md", from: null },
      { kind: "thing", thing: "t2", workspace: "pi", thingKind: "mcp", name: "GH", from: "root", hidden: false },
      { kind: "thing", thing: "t3", workspace: "pi", thingKind: "skill", name: "Old", from: null, hidden: true },
    ];
    const noneLvl = buildLevel({
      workspace: "pi",
      kind: "pi",
      name: "Global",
      present: true,
      children: [],
      things: sampleThings,
      showThings: false,
      thingsMode: "none",
    });
    assert.equal(noneLvl.things, undefined);

    const contentLvl = buildLevel({
      workspace: "pi",
      kind: "pi",
      name: "Global",
      present: true,
      children: [],
      things: sampleThings,
      showThings: true,
      thingsMode: "content",
    });
    assert.equal(contentLvl.things.kind, "ready");
    assert.equal(contentLvl.things.here.length, 1);
    assert.equal(contentLvl.things.aboveCount, 0);
    assert.equal(contentLvl.things.hidden.length, 0);

    const allLvl = buildLevel({
      workspace: "pi",
      kind: "pi",
      name: "Global",
      present: true,
      children: [],
      things: sampleThings,
      showThings: true,
      thingsMode: "all",
    });
    assert.equal(allLvl.things.here.length, 1);
    assert.equal(allLvl.things.aboveCount, 1);
    assert.equal(allLvl.things.hidden.length, 1);
    storeMap.clear();
  });

  it("renders rail-inbox badge and inbox-view split list/detail/actions wired to verified routes", async () => {
    assert.equal(formatInboxBadge(0), undefined);
    assert.equal(formatInboxBadge(5), "5");
    assert.equal(formatInboxBadge(120), "99+");
    assert.equal(formatInboxLabel(1), "Inbox, 1 waiting");

    const inboxBtn = renderRailInboxButton({ count: 120, open: false, onClick: () => {} });
    assert.equal(inboxBtn.querySelector("[data-coding-inbox-badge]").getAttribute("data-coding-inbox-badge"), "120");
    assert.equal(inboxBtn.getAttribute("aria-label"), "Inbox, 120 waiting");

    const requests = [];
    const now = Date.now();
    const { shell } = makeRichShell({}, {
      async apiFetch(path, opts) {
        const method = opts?.method || "GET";
        const body = opts?.body ? JSON.parse(opts.body) : null;
        requests.push({ path, method, body });
        if (path.startsWith("/api/coding/active-sessions")) {
          return {
            rows: [{ id: "c-1", title: "Active Run", status: "unread", touchedAt: now, answeredAt: now }],
            moreAfter: false,
          };
        }
        if (path === "/api/durable/conversations") {
          return {
            conversations: [
              { id: "c-1", title: "Active Run", cwd: "/workspace/alpha", entryCount: 3, createdAt: now, updatedAt: now, active: true, pinned: false, archived: false },
              { id: "c-2", title: "Older Run", cwd: "/workspace/beta", entryCount: 8, createdAt: now, updatedAt: now, active: false, pinned: true, archived: false },
            ],
            count: 2,
          };
        }
        if (path === "/api/coding/read-at" && method === "POST") return { ok: true };
        if (path === "/api/durable/conversations/c-1/pin" && method === "POST") {
          return { conversation: { id: "c-1", title: "Active Run", cwd: "/workspace/alpha", entryCount: 3, createdAt: now, updatedAt: now, active: true, pinned: true, archived: false } };
        }
        if (path === "/api/durable/conversations/c-1/archive" && method === "POST") {
          return { conversation: { id: "c-1", title: "Active Run", cwd: "/workspace/alpha", entryCount: 3, createdAt: now, updatedAt: now, active: false, pinned: true, archived: true } };
        }
        return {};
      },
    });

    const store = createInboxStore(shell, () => {});
    await store.load();
    assert.equal(store.getState().activeRows.length, 1);
    assert.equal(store.getState().conversations.length, 2);

    store.select("c-1");
    let opened = null;
    const view = renderInboxView({
      store,
      onOpenSession: (id, title) => {
        opened = { id, title };
      },
    });
    document.body.appendChild(view);

    view.querySelector('[data-coding-inbox-open="c-1"]').click();
    assert.deepEqual(opened, { id: "c-1", title: "Active Run" });

    view.querySelector('[data-coding-inbox-pin="c-1"]').click();
    await new Promise((r) => setTimeout(r, 10));
    assert.ok(requests.some((r) => r.path === "/api/durable/conversations/c-1/pin" && r.body.pinned === true));

    view.querySelector('[data-coding-inbox-archive="c-1"]').click();
    await new Promise((r) => setTimeout(r, 10));
    assert.ok(requests.some((r) => r.path === "/api/durable/conversations/c-1/archive" && r.body.archived === true));
    assert.equal(store.getState().activeRows.length, 0);

    // Verify markRead payload shape against /api/coding/read-at
    await store.markRead({ id: "c-9", title: "Wait", status: "unread", touchedAt: 1234, answeredAt: 5678 });
    assert.ok(requests.some((r) => r.path === "/api/coding/read-at" && r.body.conversationId === "c-9" && r.body.answeredAt === 5678));

    // Fail-closed on 401/403: clears state, sets role="alert", disables controls
    const deniedShell = makeRichShell({}, {
      async apiFetch() {
        const err = new Error("forbidden");
        err.status = 403;
        throw err;
      },
    }).shell;
    const deniedStore = createInboxStore(deniedShell, () => {});
    await deniedStore.load();
    assert.equal(deniedStore.getState().authDenied, true);
    assert.equal(deniedStore.getState().activeRows.length, 0);
    assert.equal(deniedStore.getState().conversations.length, 0);
    const deniedView = renderInboxView({ store: deniedStore, onOpenSession: () => {} });
    const alert = deniedView.querySelector('[role="alert"]');
    assert.ok(alert, "expected role=alert on 403 refusal");
    assert.equal(deniedView.querySelector('[data-coding-inbox-tab="waiting"]').disabled, true);
    assert.equal(deniedView.querySelector('[data-coding-inbox-tab="all"]').disabled, true);
    store.dispose();
    deniedStore.dispose();
  });

  it("supports rail-new, rail-search compact triggers, session-tabs, and add-view sheet", async () => {
    const tick = () => new Promise((resolve) => setTimeout(resolve, 0));
    const { shell } = makeRichShell();
    const store = createRailStore(shell, {
      onChange: () => {},
      onSelectTarget: () => {},
      onOpenSettings: () => {},
    });
    const dialogs = [];
    let newSessionClicks = 0;
    let searchClicks = 0;

    const newRow = renderRailNew({
      model: store.model,
      onNewSession: () => {
        newSessionClicks++;
      },
      onDialog: (d) => dialogs.push(d),
    });
    document.body.appendChild(newRow);
    newRow.querySelector("[data-coding-new]").click();
    assert.equal(newSessionClicks, 1);
    newRow.querySelector("[data-coding-new-more]").click();
    newRow.querySelector('[data-coding-new-entry="any"]').click();
    assert.equal(dialogs.length, 1);
    newRow.querySelector("[data-coding-new-more]").click();
    newRow.querySelector('[data-coding-new-entry="project"]').click();
    assert.equal(dialogs[1].make, "project");

    // New project asks for a folder, and is named after it until another name is typed.
    const made = [];
    const projectSheet = renderRailDialog({
      dialog: dialogs[1],
      onClose: () => {},
      onCreate: async (...args) => { made.push(args); },
    });
    document.body.appendChild(projectSheet);
    await tick();
    const folder = projectSheet.querySelector("[data-coding-new-folder]");
    const make = projectSheet.querySelector("[data-coding-new-submit]");
    assert.equal(projectSheet.querySelector("[data-coding-new-kind]").value, "project");
    assert.equal(document.activeElement, folder);
    assert.equal(make.textContent, "Make");
    const type = (text) => { folder.value = text; folder.dispatchEvent(new Event("input")); };
    for (const partial of ["", "demo", "~/demo"]) {
      type(partial);
      assert.equal(make.disabled, true, partial);
    }
    type("/work/demo");
    assert.equal(make.disabled, false);
    make.click();
    await tick();
    assert.deepEqual(made, [[dialogs[1].workspace, "project", "demo", "/work/demo"]]);

    const newIcon = renderRailNewIcon({ model: store.model, onPress: () => { newSessionClicks++; } });
    newIcon.click();
    assert.equal(newSessionClicks, 2);

    const searchRow = renderRailSearch({ onPress: () => { searchClicks++; } });
    searchRow.click();
    const searchIcon = renderRailSearchIcon({ onPress: () => { searchClicks++; } });
    searchIcon.click();
    assert.equal(searchClicks, 2);

    // Session tabs + Add view button + New… sheet
    const tabs = createSessionTabsModel({
      things: {
        kind: "ready",
        rows: [
          { thing: "t-notes", workspace: "c-1", thingKind: "notes", name: "Notes" },
          { thing: "t-fixed", workspace: "c-1", thingKind: "agent", name: "Fixed", fixed: true },
        ],
      },
    });
    assert.equal(hasUnopenedThings(tabs.unopenedThings()), true);
    assert.equal(hasAddChoices(tabs.availableEntries(), tabs.unopenedThings(), true), true);

    const addBtnWrap = renderAddViewButton({
      group: "g1",
      entries: tabs.availableEntries(),
      things: tabs.unopenedThings(),
      onAdd: (pick) => tabs.open(pick),
    });
    document.body.appendChild(addBtnWrap);
    assert.ok(addBtnWrap.querySelector("[data-coding-add-unopened]"), "expected unopened dot");
    addBtnWrap.querySelector("[data-coding-add]").click();
    addBtnWrap.querySelector('[data-coding-add-thing="t-notes"]').click();
    assert.equal(tabs.openPanes.includes("t-notes"), true);
    assert.equal(tabs.focused, "t-notes");

    // Open New… sheet and add a custom tab
    addBtnWrap.querySelector("[data-coding-add]").click();
    addBtnWrap.querySelector("[data-coding-add-new]").click();
    const sheet = document.body.querySelector("[data-coding-add-sheet]");
    assert.ok(sheet);
    const input = sheet.querySelector("[data-coding-add-sheet-input]");
    input.value = "Metrics";
    sheet.querySelector("[data-coding-add-sheet-form]").dispatchEvent(new Event("submit", { cancelable: true }));
    assert.ok(tabs.openPanes.includes("side:metrics"));
    assert.equal(tabs.getCustomTitle("side:metrics"), "Metrics");
    store.dispose();
  });

  it("shows the state each MCP server is in, once they were asked", async () => {
    const list = (states) => [["docs", true], ["mail", true], ["off", false], ["local", true]].map(([name, enabled]) => ({ id: `global:${name}`, name, scope: "global", transport: "stdio", enabled, source: "", connected: false, status: enabled ? "unchecked" : "disabled", ...states[name] }));
    const checks = [];
    const store = createSessionSettingsStore({
      getState: () => ({}),
      apiFetch: async (path, init) => {
        if (path === "/api/mcp/servers/check") {
          checks.push(JSON.parse(init.body));
          return { servers: list({ docs: { connected: true, status: "connected" }, mail: { status: "signIn" }, local: { status: "notLoaded", problem: "Not trusted." } }) };
        }
        if (path.endsWith("/toggle")) return { servers: list({ off: { enabled: true, status: "unchecked" } }) };
        return path.startsWith("/api/mcp/servers") ? { servers: list({}) } : null;
      },
    }, { workspace: "/w", cwd: "/w" }, () => {});
    await store.load();
    const words = () => {
      const node = renderSessionSettings({ store });
      return Object.fromEntries([...node.querySelectorAll("[data-coding-mcp-row]")].map((row) => [row.dataset.codingMcpRow.slice(7), row.querySelector("[data-coding-mcp-status]")?.textContent ?? ""]));
    };
    await new Promise((resolve) => setTimeout(resolve));
    assert.deepEqual(checks, [{ cwd: "/w" }]);
    assert.deepEqual(words(), { docs: "Connected", mail: "Needs a sign-in", off: "", local: "Not loaded" });
    await store.toggleMCPServer(store.getState().mcpServers[2], true);
    await new Promise((resolve) => setTimeout(resolve));
    assert.equal(checks.length, 2, "what was found is about the servers as they were");
  });

  it("wires session-settings strictly to /api/sessions/defaults and /api/mcp/servers with fail-closed 401/403", async () => {
    const requests = [];
    const { shell } = makeRichShell({}, {
      async apiFetch(path, opts) {
        const method = opts?.method || "GET";
        const body = opts?.body ? JSON.parse(opts.body) : null;
        requests.push({ path, method, body });
        if (path.startsWith("/api/sessions/defaults") && method === "GET") {
          return {
            ok: true,
            workspace: "/workspace/alpha",
            thing: "def-1",
            name: "Defaults",
            depth: 0,
            here: true,
            first: false,
            defaults: {
              model: { provider: "anthropic", model: "claude-sonnet", thinking: "medium" },
              location: { machine: "m-1", folder: "/workspace/alpha" },
              shared: true,
              opensWith: "coding",
            },
            canEdit: true,
            mayMake: false,
            machines: [{ thing: "m-1", name: "Local" }],
            models: [{ id: "anthropic/claude-sonnet", provider: "anthropic", model: "claude-sonnet", context: "200k", maxOut: "8k", thinking: true, images: true }],
          };
        }
        if (path === "/api/sessions/defaults" && method === "PATCH") {
          return {
            ok: true,
            workspace: body.workspace,
            thing: body.thing,
            name: "Defaults",
            depth: 0,
            here: true,
            first: false,
            defaults: { model: body.model, location: body.location, shared: body.shared, opensWith: "coding" },
            canEdit: true,
            mayMake: false,
            machines: [{ thing: "m-1", name: "Local" }],
          };
        }
        if (path.startsWith("/api/mcp/servers") && method === "GET") {
          return {
            servers: [{ id: "project:fs", name: "fs", scope: "project", transport: "stdio", enabled: true, connected: true, source: ".mcp.json" }],
            count: 1,
          };
        }
        if (path === "/api/mcp/servers/project%3Afs/toggle" && method === "POST") {
          return {
            ok: true,
            servers: [{ id: "project:fs", name: "fs", scope: "project", transport: "stdio", enabled: body.enabled, connected: body.enabled, source: ".mcp.json" }],
          };
        }
        return {};
      },
    });

    const store = createSessionSettingsStore(shell, { workspace: "/workspace/alpha", cwd: "/workspace/alpha" }, () => {});
    await store.load();
    const view = renderSessionSettings({ store });
    document.body.appendChild(view);

    const modelInput = view.querySelector("[data-coding-defaults-model]");
    modelInput.value = "claude-opus";
    view.querySelector("[data-coding-defaults-form]").dispatchEvent(new Event("submit", { cancelable: true }));
    await new Promise((r) => setTimeout(r, 10));

    const patchReq = requests.find((r) => r.path === "/api/sessions/defaults" && r.method === "PATCH");
    assert.ok(patchReq);
    assert.deepEqual(Object.keys(patchReq.body).sort(), ["location", "model", "shared", "thing", "workspace"]);
    assert.equal(patchReq.body.model.model, "claude-opus");

    const toggle = view.querySelector('[data-coding-mcp-toggle="project:fs"]');
    toggle.checked = false;
    toggle.dispatchEvent(new Event("change"));
    await new Promise((r) => setTimeout(r, 10));
    const mcpReq = requests.find((r) => r.path === "/api/mcp/servers/project%3Afs/toggle" && r.method === "POST");
    assert.ok(mcpReq);
    assert.deepEqual(mcpReq.body, { enabled: false, scope: "project", cwd: "/workspace/alpha" });

    // Verify 401 fail-closed clears state, shows role="alert", and disables controls
    const unauthShell = makeRichShell({}, {
      async apiFetch() {
        const err = new Error("unauthorized");
        err.status = 401;
        throw err;
      },
    }).shell;
    const unauthStore = createSessionSettingsStore(unauthShell, { workspace: "/workspace/alpha", cwd: "/workspace/alpha" }, () => {});
    await unauthStore.load();
    assert.equal(unauthStore.getState().authDenied, true);
    assert.equal(unauthStore.getState().defaultsSnap, null);
    assert.equal(unauthStore.getState().mcpServers.length, 0);
    const unauthView = renderSessionSettings({ store: unauthStore });
    assert.ok(unauthView.querySelector('[role="alert"]'));
    store.dispose();
    unauthStore.dispose();
  });

  it("supports archived row click-to-restore in rail and full CodingApp inbox/compact-rail integration", async () => {
    const { shell, calls } = makeRichShell({}, {
      async apiFetch(path) {
        if (path === "/api/p4/coding/layout") {
          return { codingPlugin: "pi.coding", layoutPlugin: "pi.layout", panes: ["transcript", "files"] };
        }
        if (path.startsWith("/api/coding/active-sessions")) {
          return { rows: [{ id: "conv-1", title: "Fix parser", status: "unread", touchedAt: Date.now() }], moreAfter: false };
        }
        if (path === "/api/durable/conversations") {
          return { conversations: [], count: 0 };
        }
        return {};
      },
    });

    const mount = document.createElement("div");
    document.body.appendChild(mount);
    const handle = mountCodingApp(mount, shell);
    await new Promise((r) => setTimeout(r, 10));

    // Archive fold + click-to-restore on row text
    mount.querySelector("[data-coding-archive-fold]").click();
    const clickRestore = mount.querySelector('[data-coding-archived-click="conv-2"]');
    assert.ok(clickRestore, "expected clickable archived row name for restore");
    clickRestore.click();
    await new Promise((r) => setTimeout(r, 10));
    assert.deepEqual(calls.archived, [{ id: "conv-2", archived: false }]);

    // Collapsed desktop sidebar shows compact New + Search + Inbox triggers
    mount.querySelector("[data-coding-collapse]").click();
    const compactTop = mount.querySelector("[data-coding-compact-top]");
    assert.ok(compactTop);
    assert.ok(compactTop.querySelector("[data-coding-new]"));
    assert.ok(compactTop.querySelector("[data-coding-search]"));
    assert.ok(mount.querySelector("[data-coding-inbox-entry]"));

    // Click Inbox trigger -> opens Inbox view -> Back returns to main
    mount.querySelector("[data-coding-inbox-entry]").click();
    assert.equal(handle.getRoute().kind, "inbox");
    assert.ok(mount.querySelector("[data-coding-inbox]"));
    mount.querySelector("[data-coding-inbox-back]").click();
    assert.equal(handle.getRoute().kind, "main");

    handle.dispose();
  });

  it("Wave 19C session-elevated, start-where, session-settings project face, route, and rail-new", async () => {
    const { givenLine, renderSessionElevated, NO_TIME } = await import("./session-elevated.ts");
    const { renderStartWhere, renderWithoutProject, slot } = await import("./start-where.ts");
    const { sessionSettingsRoute } = await import("./settings-route.ts");
    const { createSessionSettingsStore, renderSessionSettings } = await import("./session-settings.ts");
    const { renderRailNew } = await import("./rail-new.ts");
    const { el } = await import("./dom.ts");

    // session-elevated 4 shapes + empty dock hold
    assert.equal(givenLine({ at: "a", place: "Root", by: "", until: NO_TIME }), "Active now");
    assert.equal(givenLine({ at: "a", place: "Root", by: "Ada", until: NO_TIME }), "Given by Ada");
    assert.match(givenLine({ at: "a", place: "Root", by: "", until: Date.now() + 60000 }), /^Until /);
    assert.match(givenLine({ at: "a", place: "Root", by: "Ada", until: Date.now() + 60000 }), /^Given by Ada until /);
    const emptyEl = renderSessionElevated({ session: "s1", elevations: [] });
    assert.equal(emptyEl.hidden, true);
    const activeEl = renderSessionElevated({
      session: "s1",
      elevations: [{ at: "root", place: "Root", by: "Ada", until: NO_TIME }],
    });
    assert.equal(activeEl.querySelector('[data-coding-elevated-desc="root"]').textContent, "Given by Ada");

    // start-where slotted sentence + withoutProject
    const placeBtn = el("button", { text: "PiG Roam", dataset: { slotPlace: "" } });
    const locBtn = el("button", { text: "~/code", dataset: { slotLoc: "" } });
    const startEl = renderStartWhere({
      placeNode: placeBtn,
      locationNode: locBtn,
      templateText: `In ${slot(1)} work on ${slot(0)}`,
      onChangeFolder: () => {},
    });
    const text = startEl.textContent;
    assert.ok(text.indexOf("~/code") < text.indexOf("PiG Roam"));
    assert.ok(startEl.querySelector("[data-coding-start-change-folder]"));
    const scratch = renderWithoutProject("build-box");
    assert.equal(scratch.textContent, "without a project at build-box");
    assert.equal(scratch.querySelector(".pgc-start-joiner").textContent.trim(), "at");

    // sessionSettingsRoute drops legacy /share and /manage
    assert.deepEqual(sessionSettingsRoute.parse([]), { value: { kind: "things" }, inner: [] });
    assert.deepEqual(sessionSettingsRoute.parse(["thing", "t1"]), { value: { kind: "thing", thing: "t1" }, inner: [] });
    assert.equal(sessionSettingsRoute.parse(["share"]), undefined);
    assert.equal(sessionSettingsRoute.parse(["manage"]), undefined);

    // session-settings project face kind groups + disabled here + inheritThings + inline share
    const store = createSessionSettingsStore({ getState: () => ({ mcpServers: [] }) }, { workspace: "s1" }, () => {});
    const face = renderSessionSettings({
      store,
      inheritThings: true,
      onChangeInheritThings: () => {},
      onShare: () => {},
      things: [
        { id: "t1", name: "Notes A", kind: "note", kindTitle: "Notes" },
        { id: "t2", name: "Notes B", kind: "note", kindTitle: "Notes" },
        { id: "t3", name: "Old", kind: "note", kindTitle: "Notes", disabled: true },
      ],
    });
    assert.ok(face.querySelector('[data-things-group="note"]'));
    assert.ok(face.querySelector('[data-things-group-head="note"]'));
    assert.equal(face.querySelector("[data-things-hidden-here]").getAttribute("data-things-hidden-here"), "1");
    assert.ok(face.querySelector("[data-coding-inherit-things]"));
    assert.ok(face.querySelector("[data-coding-session-settings-share]"));

    // rail-new recommendedKinds uses OWN_WORDS for session/project and newKind for others
    const model = { root: "pi", rootName: "Root", offersAny: () => true };
    const railNew = renderRailNew({
      model,
      recommendedKinds: [{ kind: "note", title: "Note", onSelect: () => {} }],
      onDialog: () => {},
    });
    railNew.querySelector("[data-coding-new-more]").click();
    assert.ok(railNew.querySelector('[data-coding-new-entry="note"]').textContent.includes("New Note"));
  });

  it("wires live move-thing dialog, thing rename, side panes (files/diff/terminal/mcp), and fail-closed errors", async () => {
    document.body.replaceChildren();
    const requests = [];
    let selectedFile = "";
    let failTerminal = false;
    const { shell } = makeRichShell(
      {
        cwd: "/repo/a",
        activeDurableId: "conv-1",
        activeSessionTitle: "Demo Session",
        durableConversations: [{ id: "conv-1", title: "Demo Session", cwd: "/repo/a" }],
        workspaceFiles: ["README.md"],
        mcpServers: [{ id: "srv-1", name: "Local MCP", scope: "project", transport: "stdio", enabled: false }],
        models: [{ id: "m-1", name: "Model 1" }],
      },
      {
        selectFile: async (p) => {
          selectedFile = p;
        },
        apiFetch: async (path, init) => {
          const method = init?.method || "GET";
          const body = init?.body ? JSON.parse(init.body) : undefined;
          requests.push({ path, method, body });
          if (path === "/api/p4/coding/layout") {
            return { codingPlugin: "pi.coding", layoutPlugin: "pi.layout", panes: ["transcript", "files"] };
          }
          if (path === "/api/terminals" && method === "POST") {
            if (failTerminal) {
              const e = new Error("Terminal denied");
              e.status = 403;
              throw e;
            }
            return { id: "term-9" };
          }
          if (path.startsWith("/api/workspace/files")) return { files: ["README.md", "src/main.ts"] };
          if (path.startsWith("/api/workspace/diff")) return { diff: "diff --git a/README.md" };
          if (path.includes("/api/mcp/servers/") && path.endsWith("/toggle")) {
            return { servers: [{ id: "srv-1", name: "Local MCP", scope: "project", transport: "stdio", enabled: true }] };
          }
          if (path.startsWith("/api/coding/active-sessions")) return { rows: [], moreAfter: false };
          if (path.startsWith("/api/durable/conversations")) return { conversations: [] };
          if (path.startsWith("/api/things/workspaces")) return { info: { workspace: "pi" } };
          return { ok: true };
        },
      },
    );

    // 1. rail-data renameRow on thing + moveThing
    const store = createRailStore(shell, { onChange: () => {}, onSelectTarget: () => {}, onOpenSettings: () => {} });
    const thingRow = { kind: "thing", thing: "th-1", workspace: "/repo/a", thingKind: "note", name: "Old Note", from: null };
    const renameItem = store.model.menu(thingRow).items.find((it) => it.id === "rename");
    assert.ok(renameItem && renameItem.kind === "dialog");
    await renameItem.dialog.rename("New Note");
    assert.ok(requests.some((r) => r.path === "/api/things/workspaces/thing" && r.method === "PATCH" && r.body.name === "New Note"));

    // 2. move-thing dialog calls onMoveThing and renders inline error on failure
    let moveFailure = true;
    const dlg = renderRailDialog({
      dialog: { kind: "move-thing", thing: "th-1", from: "/repo/a", name: "New Note" },
      places: [
        { workspace: "/repo/a", kind: "project", name: "Repo A", path: "/repo/a", text: "Repo A" },
        { workspace: "/repo/b", kind: "project", name: "Repo B", path: "/repo/b", text: "Repo B" },
      ],
      onClose: () => {},
      onMoveThing: async (thing, fromWs, toWs) => {
        if (moveFailure) throw new Error("Move refused");
        await store.model.moveThing(thing, fromWs, toWs);
      },
    });
    document.body.appendChild(dlg);
    const moveSubmit = dlg.querySelector(".pgc-btn-primary");
    moveSubmit.click();
    await new Promise((r) => setTimeout(r, 10));
    assert.match(dlg.querySelector("[data-coding-dialog-error]").textContent, /Move refused/);
    moveFailure = false;
    moveSubmit.click();
    await new Promise((r) => setTimeout(r, 10));
    assert.ok(requests.some((r) => r.path === "/api/things/workspaces/link-thing" && r.body.workspace === "/repo/b"));
    assert.ok(requests.some((r) => r.path === "/api/things/workspaces/unlink-thing" && r.body.workspace === "/repo/a"));

    // 3. CodingApp side panes: files click + refresh, diff refresh, terminal open + error, MCP toggle
    const appMount = document.createElement("div");
    document.body.appendChild(appMount);
    const app = mountCodingApp(appMount, shell);
    await new Promise((r) => setTimeout(r, 15));

    // Open side:files via add-view menu, test file click, refresh, and 401/403 fail-closed clear
    appMount.querySelector("[data-coding-add]").click();
    appMount.querySelector('[data-coding-add-item="side:files"]').click();
    appMount.querySelector('[data-coding-side-file="README.md"]').click();
    assert.equal(selectedFile, "README.md");
    appMount.querySelector("[data-coding-files-refresh]").click();
    await new Promise((r) => setTimeout(r, 10));
    assert.ok(appMount.querySelector('[data-coding-side-file="src/main.ts"]'));

    // Open side:diff and click Refresh
    appMount.querySelector("[data-coding-add]").click();
    appMount.querySelector('[data-coding-add-item="side:diff"]').click();
    appMount.querySelector("[data-coding-diff-refresh]").click();
    await new Promise((r) => setTimeout(r, 10));
    assert.match(appMount.querySelector(".pgc-side-pre").textContent, /diff --git/);

    // Open side:terminal and test both 403 feedback and 200 success
    appMount.querySelector("[data-coding-add]").click();
    appMount.querySelector('[data-coding-add-item="side:terminal"]').click();
    failTerminal = true;
    appMount.querySelector("[data-coding-open-terminal]").click();
    await new Promise((r) => setTimeout(r, 10));
    assert.match(appMount.querySelector('[data-coding-side-content="side:terminal"]').textContent, /Terminal denied/);
    failTerminal = false;
    appMount.querySelector("[data-coding-open-terminal]").click();
    await new Promise((r) => setTimeout(r, 10));
    assert.match(appMount.querySelector('[data-coding-side-content="side:terminal"]').textContent, /term-9/);

    // Open mcp:srv-1 thing and toggle MCP server
    appMount.querySelector("[data-coding-add]").click();
    appMount.querySelector('[data-coding-add-thing="mcp:srv-1"]').click();
    appMount.querySelector('[data-coding-mcp-pane-toggle="srv-1"]').click();
    await new Promise((r) => setTimeout(r, 10));
    assert.ok(requests.some((r) => r.path === "/api/mcp/servers/srv-1/toggle" && r.body.enabled === true));

    // Verify 401/403 fail-closed handling on side:files Refresh, side:diff Refresh, and mcp:* toggle
    const denyErr = (code, msg) => {
      const e = new Error(msg);
      e.status = code;
      return e;
    };
    const origApiFetch = shell.apiFetch;
    shell.apiFetch = async (path, init) => {
      if (path.startsWith("/api/workspace/files")) throw denyErr(403, "403 Files forbidden");
      if (path.startsWith("/api/workspace/diff")) throw denyErr(401, "401 Diff unauthorized");
      if (path.includes("/api/mcp/servers/") && path.endsWith("/toggle")) throw denyErr(403, "403 MCP denied");
      return origApiFetch(path, init);
    };
    const focusSidePane = (paneId, isThing = false) => {
      const tab = appMount.querySelector(`[data-coding-pane-tab="${paneId}"]`);
      if (tab) {
        tab.click();
        return;
      }
      appMount.querySelector("[data-coding-add]").click();
      appMount.querySelector(isThing ? `[data-coding-add-thing="${paneId}"]` : `[data-coding-add-item="${paneId}"]`).click();
    };
    focusSidePane("side:files");
    appMount.querySelector("[data-coding-files-refresh]").click();
    await new Promise((r) => setTimeout(r, 10));
    assert.equal(appMount.querySelector('[data-coding-side-error="files"]').textContent, "403 Files forbidden");
    assert.equal(shell.getState().workspaceFiles.length, 0);

    focusSidePane("side:diff");
    appMount.querySelector("[data-coding-diff-refresh]").click();
    await new Promise((r) => setTimeout(r, 10));
    assert.equal(appMount.querySelector('[data-coding-side-error="diff"]').textContent, "401 Diff unauthorized");
    assert.equal(shell.getState().gitDiff, "");

    focusSidePane("mcp:srv-1", true);
    appMount.querySelector('[data-coding-mcp-pane-toggle="srv-1"]').click();
    await new Promise((r) => setTimeout(r, 10));
    assert.equal(appMount.querySelector('[data-coding-side-error="mcp:srv-1"]').textContent, "403 MCP denied");
    assert.equal(shell.getState().mcpServers.length, 0);

    app.dispose();
    store.dispose();
  });
});
