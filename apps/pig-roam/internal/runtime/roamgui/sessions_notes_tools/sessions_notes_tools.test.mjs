import { beforeEach, describe, expect, test } from "bun:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import {
  editLabel,
  ensureStylesheet,
  guardUrl,
  MSG,
  PLUGIN_PKG,
} from "./types.ts";
import { formatLocationWords, HomeCache, shortened } from "./location-words.ts";
import { LocationChoices, matchesQuery, sortUsableMachines } from "./location-sheet.ts";
import { LocationPickerView, StartLocationPill } from "./location-picker.ts";
import { sameLocation, SessionLocationView } from "./session-location.ts";
import { FirstLogin } from "./first-login.ts";
import { NotesScreen } from "./notes-view.ts";
import { CodingToolsMake, CodingToolsSettings, switched } from "./tools-switches.ts";
import {
  mountNotesSection,
  mountSessionsNotesToolsPanel,
  mountSessionsSection,
  mountToolsSection,
} from "./panel.ts";

const MACHINES = [
  { machine: "dev-local", name: "This device", usable: true, status: "available" },
  { machine: "box-b", name: "Zulu Box", usable: true, status: "available" },
  { machine: "box-a", name: "Alpha Box", usable: true, status: "unavailable" },
  { machine: "box-hidden", name: "Hidden Box", usable: false, status: "available" },
];

const HOME_MAP = {
  "dev-local": "/home/alex",
  "box-b": "/home/zulu",
};

const flush = () => new Promise((r) => setTimeout(r, 0));

describe("gui-sessions-notes-tools", () => {
  let doc;

  beforeEach(() => {
    doc = createTestDOM();
  });

  test("guardUrl blocks unsafe schemes and ensureStylesheet deduplicates link tags", () => {
    expect(guardUrl("/plugins/x/styles.css")).toBe("/plugins/x/styles.css");
    expect(guardUrl("https://example.com/a.css")).toBe("https://example.com/a.css");
    expect(guardUrl("http://localhost:8080/a.css")).toBe("http://localhost:8080/a.css");
    expect(guardUrl("javascript:alert(1)")).toBeNull();
    expect(guardUrl("data:text/css,body{}")).toBeNull();
    expect(guardUrl("vbscript:msgbox(1)")).toBeNull();
    expect(guardUrl("//evil.example/a.css")).toBeNull();
    expect(guardUrl("/\\evil.example/a.css")).toBeNull();
    expect(guardUrl("/plugins/\na.css")).toBeNull();

    const shell = createMockShell();
    ensureStylesheet(shell);
    ensureStylesheet(shell);
    const links = doc.head.querySelectorAll('link[data-pig-roam-gui-snt-css="true"]');
    expect(links.length).toBe(1);
    expect(links[0].getAttribute("href")).toBe(`/plugins/${PLUGIN_PKG}/assets/styles.css`);
  });

  test("editLabel ports sessions/web.tsx card descriptions", () => {
    expect(
      editLabel({
        status: "running",
        args: { kind: "object", value: { location: { folder: "/srv/app" } } },
      }),
    ).toEqual({ kind: "file", verb: MSG.cardMoving, object: "/srv/app" });

    expect(
      editLabel({
        status: "done",
        args: { kind: "object", value: { location: { folder: "/srv/app" } } },
      }),
    ).toEqual({ kind: "file", verb: MSG.cardMoved, object: "/srv/app" });

    expect(
      editLabel({
        status: "done",
        args: { kind: "object", value: { name: "Demo", shared: true } },
      }),
    ).toEqual({ kind: "edit", verb: MSG.cardEdited, object: "name, shared" });
  });

  test("location-words formats pill, row, line, shortened home paths, and retries failed HomeCache", async () => {
    expect(shortened("/home/alex", "/home/alex")).toBe("~");
    expect(shortened("/home/alex/code/pi", "/home/alex")).toBe("~/code/pi");
    expect(shortened("/home/alex2/code", "/home/alex")).toBe("/home/alex2/code");
    expect(shortened("/opt/app", null)).toBe("/opt/app");

    expect(
      formatLocationWords({
        value: { machine: "dev-local", folder: "/home/alex/code/pi" },
        look: "line",
        machines: MACHINES,
        thisDeviceId: "dev-local",
        home: "/home/alex",
      }),
    ).toBe("~/code/pi");

    expect(
      formatLocationWords({
        value: { machine: "box-b", folder: "/home/zulu/proj" },
        look: "line",
        machines: MACHINES,
        thisDeviceId: "dev-local",
        home: "/home/zulu",
      }),
    ).toBe("Zulu Box · ~/proj");

    expect(
      formatLocationWords({
        value: { machine: "dev-local", folder: "/home/alex/code/pi" },
        look: "row",
        machines: MACHINES,
        thisDeviceId: "dev-local",
        home: "/home/alex",
      }),
    ).toBe("~/code/pi · This device");

    expect(
      formatLocationWords({
        value: null,
        empty: "Choose folder",
        look: "pill",
        machines: MACHINES,
      }),
    ).toBe("Choose folder");

    expect(
      formatLocationWords({
        value: { machine: "deleted-box", folder: "/var/work" },
        look: "pill",
        machines: MACHINES,
      }),
    ).toBe(`${MSG.machineGone} · /var/work`);

    const cache = new HomeCache();
    let calls = 0;
    await expect(
      cache.get("m1", async () => {
        calls++;
        throw new Error("offline");
      }),
    ).rejects.toThrow("offline");
    const home = await cache.get("m1", async () => {
      calls++;
      return "/home/m1";
    });
    const homeAgain = await cache.get("m1", async () => {
      calls++;
      return "/should-not-run";
    });
    expect(home).toBe("/home/m1");
    expect(homeAgain).toBe("/home/m1");
    expect(calls).toBe(2);
  });

  test("location-sheet sorts machines, disables offline, searches, transitions choose -> browse -> back", async () => {
    expect(sortUsableMachines(MACHINES, "dev-local").map((m) => m.machine)).toEqual([
      "dev-local",
      "box-a",
      "box-b",
    ]);
    expect(matchesQuery("Zulu Box /home/zulu/webshop", "zulu shop")).toBe(true);
    expect(matchesQuery("Zulu Box /home/zulu/webshop", "alpha")).toBe(false);

    const picks = [];
    const browseCalls = [];
    const sheet = LocationChoices({
      value: { machine: "dev-local", folder: "/home/alex/repo1" },
      nullIsHome: true,
      machines: MACHINES,
      thisDeviceId: "dev-local",
      homeByMachine: HOME_MAP,
      recentFolders: ["/home/alex", "/home/alex/repo1", "/home/alex/repo2"],
      onPick: (loc) => picks.push(loc),
      onBrowseList: async (machine, folder) => {
        browseCalls.push({ machine, folder });
        return [{ path: "/home/alex/nested", name: "nested", isDir: true }];
      },
    });
    doc.body.appendChild(sheet);

    // Offline machine is disabled, unusable machine is absent
    const offlineBtn = sheet.querySelector('[data-sessions-location-machine="box-a"]');
    expect(offlineBtn).not.toBeNull();
    expect(offlineBtn.disabled).toBe(true);
    expect(sheet.querySelector('[data-sessions-location-machine="box-hidden"]')).toBeNull();

    // Home is not duplicated in recent list
    expect(sheet.querySelectorAll('[data-sessions-location-recent]').length).toBe(2);

    // Search filters folders and machines
    const search = sheet.querySelector("[data-sessions-location-search]");
    search.value = "repo2";
    search.dispatchEvent(new Event("input"));
    expect(sheet.querySelectorAll("[data-sessions-location-recent]").length).toBe(1);
    expect(sheet.querySelector('[data-sessions-location-recent="/home/alex/repo2"]')).not.toBeNull();
    search.value = "";
    search.dispatchEvent(new Event("input"));

    // Transition to browse state
    const browseBtn = sheet.querySelector("[data-sessions-location-browse]");
    expect(browseBtn).not.toBeNull();
    browseBtn.click();
    await flush();
    expect(sheet.hasAttribute("data-sessions-location-browsing")).toBe(true);
    expect(browseCalls.length).toBe(1);
    expect(browseCalls[0]).toEqual({ machine: "dev-local", folder: "/home/alex/repo1" });

    // Back returns to choosing state without picking
    const backBtn = sheet.querySelector("[data-sessions-location-back]");
    backBtn.click();
    expect(sheet.hasAttribute("data-sessions-location-choose")).toBe(true);
    expect(picks.length).toBe(0);

    // Switch machine to Zulu Box and pick its Home
    sheet.querySelector('[data-sessions-location-machine="box-b"]').click();
    sheet.querySelector("[data-sessions-location-home]").click();
    expect(picks[0]).toEqual({ machine: "box-b", folder: "/home/zulu" });

    // Browse -> Use this folder
    sheet.querySelector("[data-sessions-location-browse]").click();
    await flush();
    const browseInput = sheet.querySelector("[data-sessions-location-browse-input]");
    browseInput.value = "/home/zulu/custom";
    sheet.querySelector("[data-sessions-location-use]").click();
    expect(picks[1]).toEqual({ machine: "box-b", folder: "/home/zulu/custom" });
  });

  test("location-picker opens/closes popover, handles Escape, and supports read-only mode", () => {
    const readOnly = LocationPickerView({
      value: { machine: "dev-local", folder: "/home/alex/docs" },
      look: "row",
      machines: MACHINES,
      thisDeviceId: "dev-local",
      home: "/home/alex",
    });
    expect(readOnly.hasAttribute("data-sessions-location-words")).toBe(true);
    expect(readOnly.querySelector("button")).toBeNull();

    const changed = [];
    const pill = StartLocationPill({
      value: { machine: "dev-local", folder: "/home/alex/docs" },
      machines: MACHINES,
      thisDeviceId: "dev-local",
      homeByMachine: HOME_MAP,
      recentFolders: ["/home/alex/api"],
      popoverMode: "sheet",
      onChange: (loc) => changed.push(loc),
    });
    doc.body.appendChild(pill);

    const trigger = pill.querySelector("[data-sessions-location]");
    trigger.click();
    expect(trigger.getAttribute("aria-expanded")).toBe("true");
    expect(pill.querySelector('[data-picker-mode="sheet"]')).not.toBeNull();

    // Escape closes sheet
    const esc = new KeyboardEvent("keydown", { key: "Escape", bubbles: true });
    pill.dispatchEvent(esc);
    expect(pill.querySelector("[data-sessions-location-popup]")).toBeNull();
    expect(trigger.getAttribute("aria-expanded")).toBe("false");

    // Open again and pick recent folder -> closes and fires onChange
    trigger.click();
    pill.querySelector('[data-sessions-location-recent="/home/alex/api"]').click();
    expect(changed).toEqual([{ machine: "dev-local", folder: "/home/alex/api" }]);
    expect(pill.querySelector("[data-sessions-location-popup]")).toBeNull();
  });

  test("session-location shows read-only popover and configurable 'from the next run' + move error", async () => {
    expect(
      sameLocation({ machine: "a", folder: "/x" }, { machine: "a", folder: "/x" }),
    ).toBe(true);
    expect(
      sameLocation({ machine: "a", folder: "/x" }, { machine: "b", folder: "/x" }),
    ).toBe(false);

    const ro = SessionLocationView({
      chosen: { machine: "box-b", folder: "/home/zulu/app" },
      canConfigure: false,
      machines: MACHINES,
      thisDeviceId: "dev-local",
      home: "/home/zulu",
    });
    doc.body.appendChild(ro);
    ro.querySelector("[data-sessions-where]").click();
    const popup = ro.querySelector("[data-sessions-where-popup]");
    expect(popup).not.toBeNull();
    expect(popup.querySelector("[data-sessions-where-folder]").textContent).toBe("/home/zulu/app");

    const rw = SessionLocationView({
      chosen: { machine: "dev-local", folder: "/home/alex/next" },
      running: { machine: "dev-local", folder: "/home/alex/prev" },
      canConfigure: true,
      machines: MACHINES,
      thisDeviceId: "dev-local",
      homeByMachine: HOME_MAP,
      recentFolders: ["/home/alex/fail"],
      onMove: async () => {
        throw new Error("Permission denied");
      },
    });
    doc.body.appendChild(rw);
    expect(rw.querySelector("[data-sessions-where-later]").textContent).toBe(MSG.fromNextRun);
    rw.querySelector("[data-sessions-location]").click();
    rw.querySelector('[data-sessions-location-recent="/home/alex/fail"]').click();
    await flush();
    expect(rw.querySelector("[data-snt-error]").textContent).toContain("Permission denied");
  });

  test("first-login transitions across loading, providers present, member, and owner sign-in", () => {
    const loading = FirstLogin({ complete: false, providers: [], canMakeProvider: true });
    expect(loading.hidden).toBe(true);

    const importEl = doc.createElement("div");
    importEl.setAttribute("data-test-import", "");
    const readyWithProviders = FirstLogin({
      complete: true,
      providers: [{ provider: "anthropic" }],
      canMakeProvider: true,
      importCard: importEl,
    });
    expect(readyWithProviders.hidden).toBe(false);
    expect(readyWithProviders.querySelector("[data-test-import]")).not.toBeNull();
    expect(readyWithProviders.querySelector("[data-sessions-first-login]")).toBeNull();

    const member = FirstLogin({ complete: true, providers: [], canMakeProvider: false });
    expect(member.querySelector('[data-sessions-first-login="member"]')).not.toBeNull();
    expect(member.textContent).toContain(MSG.noModelMember);

    let signIns = 0;
    const owner = FirstLogin({
      complete: true,
      providers: [],
      canMakeProvider: true,
      onSignIn: () => signIns++,
    });
    expect(owner.querySelector('[data-sessions-first-login="owner"]')).not.toBeNull();
    owner.querySelector("[data-sessions-sign-in]").click();
    expect(signIns).toBe(1);
  });

  test("notes-view handles add, blank guard, inline edit/save/cancel, delete, order, pagination, and agent author", () => {
    const loading = NotesScreen({ rows: undefined, loading: true, canWrite: false });
    expect(loading.querySelector("[data-notes-loading]")).not.toBeNull();

    const empty = NotesScreen({ rows: [], canWrite: false });
    expect(empty.querySelector("[data-notes-empty]")).not.toBeNull();
    expect(empty.querySelector("[data-notes-add-form]")).toBeNull();

    const events = [];
    const view = NotesScreen({
      rows: [
        {
          note: "n1",
          text: "First note",
          writtenAt: Date.UTC(2026, 0, 10, 12, 0),
          author: { kind: "person", name: "Ada" },
        },
        {
          note: "n2",
          text: "Agent note",
          writtenAt: Date.UTC(2026, 0, 10, 13, 0),
          author: { kind: "agent", session: "s-42" },
        },
      ],
      canWrite: true,
      moreAfter: true,
      order: "newest",
      agentNameResolver: (sid) => (sid === "s-42" ? "Builder Agent" : "an agent"),
      onAdd: (text) => events.push({ kind: "add", text }),
      onEdit: (note, text) => events.push({ kind: "edit", note, text }),
      onRemove: (note) => events.push({ kind: "remove", note }),
      onMore: () => events.push({ kind: "more" }),
      onOrderChange: (order) => events.push({ kind: "order", order }),
    });
    doc.body.appendChild(view);

    // Author labels
    expect(view.querySelector('[data-note-author="n1"]').textContent).toContain("Ada");
    expect(view.querySelector('[data-note-author="n2"]').textContent).toContain("Builder Agent");

    // Add button disabled when blank, enabled on text, clears on submit
    const addInput = view.querySelector("[data-notes-add-input]");
    const addBtn = view.querySelector("[data-notes-add-btn]");
    expect(addBtn.disabled).toBe(true);
    addInput.value = "   ";
    addInput.dispatchEvent(new Event("input"));
    expect(addBtn.disabled).toBe(true);
    addInput.value = "Remember tests";
    addInput.dispatchEvent(new Event("input"));
    expect(addBtn.disabled).toBe(false);
    view.querySelector("[data-notes-add-form]").dispatchEvent(new Event("submit", { cancelable: true }));
    expect(events[0]).toEqual({ kind: "add", text: "Remember tests" });
    expect(addInput.value).toBe("");
    expect(addBtn.disabled).toBe(true);

    // Edit -> Cancel keeps view clean
    view.querySelector('[data-note-edit="n1"]').click();
    expect(view.querySelector('[data-note-editing]')).not.toBeNull();
    view.querySelector('[data-note-cancel="n1"]').click();
    expect(view.querySelector('[data-note-editing]')).toBeNull();

    // Edit -> Save emits updated text
    view.querySelector('[data-note-edit="n1"]').click();
    const editInput = view.querySelector('[data-note-edit-input="n1"]');
    editInput.value = "Updated note";
    editInput.dispatchEvent(new Event("input"));
    view.querySelector('[data-note-save="n1"]').click();
    expect(events[1]).toEqual({ kind: "edit", note: "n1", text: "Updated note" });

    // Remove, order toggle, and pagination
    view.querySelector('[data-note-remove="n2"]').click();
    view.querySelector("[data-notes-order-toggle]").click();
    view.querySelector("[data-notes-more]").click();
    expect(events.slice(2)).toEqual([
      { kind: "remove", note: "n2" },
      { kind: "order", order: "oldest" },
      { kind: "more" },
    ]);
  });

  test("tools-switches handles toggled states, bash warning, readOnly, and CodingToolsMake overrides", () => {
    expect(switched([], "bash", false)).toEqual(["bash"]);
    expect(switched(["bash", "edit"], "bash", true)).toEqual(["edit"]);

    const states = [];
    const make = CodingToolsMake({
      start: ["bash"],
      source: "ready",
      onState: (s) => states.push(s),
    });
    doc.body.appendChild(make);
    expect(make.getAttribute("data-tools-override-source")).toBe("ready");
    expect(states[0]).toEqual({ kind: "ready", input: { disabled: ["bash"] } });
    expect(make.textContent).toContain(MSG.toolBashLine);

    const editSwitch = make.querySelector('[data-tools-switch-input="edit"]');
    editSwitch.focus();
    editSwitch.checked = false;
    editSwitch.dispatchEvent(new Event("change"));
    expect(states[1]).toEqual({ kind: "ready", input: { disabled: ["bash", "edit"] } });
    expect(doc.activeElement === editSwitch).toBe(true);
    editSwitch.checked = true;
    editSwitch.dispatchEvent(new Event("change"));
    expect(states[2]).toEqual({ kind: "ready", input: { disabled: ["bash"] } });

    const ro = CodingToolsSettings({ off: ["write"], readOnly: true });
    expect(ro.querySelector('[data-tools-switch-input="read"]').disabled).toBe(true);
    expect(ro.querySelector('[data-tools-switch-input="write"]').checked).toBe(false);

    const flips = [];
    const rw = CodingToolsSettings({
      off: [],
      onSwitch: (tool, on) => flips.push({ tool, on }),
    });
    const bashInput = rw.querySelector('[data-tools-switch-input="bash"]');
    bashInput.checked = false;
    bashInput.dispatchEvent(new Event("change"));
    expect(flips).toEqual([{ tool: "bash", on: false }]);
  });

  test("panel wires verified server routes and switches tabs cleanly", async () => {
    const calls = [];
    const shell = createMockShell({
      apiFetch: async (path, opts) => {
        calls.push({ path, method: opts?.method || "GET", body: opts?.body ? JSON.parse(opts.body) : null });
        if (path.startsWith("/api/sessions/defaults")) {
          return {
            workspace: "pi",
            thing: "def-1",
            canEdit: true,
            defaults: { location: { machine: "local", folder: "/work/demo" } },
            machines: [{ machine: "local", name: "This device", usable: true, status: "available" }],
          };
        }
        if (path === "/api/workspace/recent") {
          return { cwd: "/work/demo", recent: [{ path: "/work/demo" }, { path: "/work/other" }] };
        }
        if (path === "/api/providers/detected") {
          return { providers: [{ provider: "anthropic", configured: false }] };
        }
        if (path === "/api/models") return { count: 0, models: [] };
        if (path === "/api/providers") return { availableModelsCount: 0 };
        if (path === "/api/notes/notebooks") {
          return { notebooks: [{ thing: "nb-1", name: "Main", canRead: true, canWrite: true }], mayMake: true };
        }
        if (path.startsWith("/api/notes?")) {
          return {
            order: "newest",
            canWrite: true,
            moreAfter: false,
            rows: [{ note: "n1", text: "Hello", writtenAt: Date.UTC(2026, 1, 1), author: { kind: "person", name: "Owner" } }],
          };
        }
        if (path === "/api/tools") {
          return { ticks: { read: true, write: true, edit: true, bash: opts?.method === "PUT" ? opts.body && JSON.parse(opts.body).ticks.bash : true } };
        }
        return { ok: true };
      },
    });

    const host = doc.createElement("div");
    doc.body.appendChild(host);
    const dispose = mountSessionsNotesToolsPanel(host, shell, "all");
    await flush();
    await flush();

    // All three sections loaded via verified routes
    expect(calls.some((c) => c.path === "/api/sessions/defaults")).toBe(true);
    expect(calls.some((c) => c.path === "/api/workspace/recent")).toBe(true);
    expect(calls.some((c) => c.path === "/api/providers/detected")).toBe(true);
    expect(calls.some((c) => c.path === "/api/notes/notebooks")).toBe(true);
    expect(calls.some((c) => c.path.startsWith("/api/notes?notebook=nb-1"))).toBe(true);
    expect(calls.some((c) => c.path === "/api/tools" && c.method === "GET")).toBe(true);

    // No providers -> FirstLogin owner prompt appears
    expect(host.querySelector('[data-sessions-first-login="owner"]')).not.toBeNull();

    // Toggle bash switch -> sends PUT /api/tools
    const bashToggle = host.querySelector('[data-tools-switch-input="bash"]');
    bashToggle.checked = false;
    bashToggle.dispatchEvent(new Event("change"));
    await flush();
    const putCall = calls.find((c) => c.path === "/api/tools" && c.method === "PUT");
    expect(putCall).toBeDefined();
    expect(putCall.body.ticks.bash).toBe(false);

    // Tab switching mounts isolated sections
    host.querySelector('[data-snt-tab="notes"]').click();
    await flush();
    expect(host.querySelector('[data-snt-section="notes"]')).not.toBeNull();
    expect(host.querySelector('[data-snt-section="sessions"]')).toBeNull();

    // Individual section mounts also work cleanly
    const sEl = doc.createElement("div");
    const nEl = doc.createElement("div");
    const tEl = doc.createElement("div");
    const d1 = mountSessionsSection(sEl, shell);
    const d2 = mountNotesSection(nEl, shell);
    const d3 = mountToolsSection(tEl, shell);
    await flush();
    expect(sEl.querySelector("[data-snt-location-card]")).not.toBeNull();
    expect(nEl.querySelector("[data-snt-notes-card]")).not.toBeNull();
    expect(tEl.querySelector("[data-snt-tools-card]")).not.toBeNull();

    d1();
    d2();
    d3();
    dispose();
  });

  test("mounts fail closed on 401/403 across sessions, notes, and tools", async () => {
    const err403 = Object.assign(new Error("403 forbidden"), { status: 403 });
    const deniedShell = createMockShell({
      async apiFetch() {
        throw err403;
      },
    });
    const sEl = doc.createElement("div");
    const nEl = doc.createElement("div");
    const tEl = doc.createElement("div");
    const d1 = mountSessionsSection(sEl, deniedShell);
    const d2 = mountNotesSection(nEl, deniedShell);
    const d3 = mountToolsSection(tEl, deniedShell);
    await flush();
    await flush();

    expect(sEl.querySelector("[data-snt-location-card]")).toBeNull();
    expect(sEl.querySelector('[role="alert"]').textContent).toContain("403");
    expect(nEl.querySelector('[data-notes-create-btn]')).toBeNull();
    expect(nEl.textContent).toContain("403");
    expect(tEl.querySelector('[data-tools-switch-input="bash"]')).toBeNull();
    expect(tEl.querySelector('[role="alert"]').textContent).toContain("403");

    d1();
    d2();
    d3();
  });

  test("Wave 19C location phrase placement and request-delivery safe task wake", async () => {
    const { renderLocationPhrase } = await import("./location-words.ts");
    const { parseSafeTaskId, deliverRequestWake } = await import("./request-delivery.ts");

    const phrase = renderLocationPhrase("~/code", "build-box", (f, m) => `${m} の ${f}`);
    expect(phrase.textContent).toBe("build-box の ~/code");
    expect(phrase.querySelector("[data-sessions-location-joiner]").textContent).toBe("の");

    expect(parseSafeTaskId("42")).toBe(42);
    expect(parseSafeTaskId("0")).toBe(0);
    expect(parseSafeTaskId("9007199254740993")).toBeUndefined();
    expect(parseSafeTaskId("12abc")).toBeUndefined();
    expect(parseSafeTaskId("-1")).toBeUndefined();

    const called = [];
    const ok = await deliverRequestWake(
      { kind: "wake", task: "7", request: "req-1", status: "resolved", result: { ok: true } },
      async (taskId, reqId, payload) => {
        called.push({ taskId, reqId, payload });
        return "delivered";
      }
    );
    expect(ok).toEqual({ kind: "delivered", entry: "" });
    expect(called).toEqual([{ taskId: 7, reqId: "req-1", payload: { status: "resolved", result: { ok: true } } }]);

    const bad = await deliverRequestWake(
      { kind: "wake", task: "99999999999999999999", request: "req-2", status: "closed" },
      async () => {
        throw new Error("should not be called");
      }
    );
    expect(bad).toEqual({ kind: "gone" });
  });
});
