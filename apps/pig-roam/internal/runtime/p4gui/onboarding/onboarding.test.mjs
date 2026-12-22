import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { createOnboardingApi } from "./api_client.ts";
import { renderHome } from "./home.ts";
import { computeReadiness, renderReadinessPanel } from "./readiness.ts";
import { renderShowAroundChip, renderTourStage } from "./tour_stage.ts";
import {
  TOUR_STEPS,
  createTourState,
  goToStep,
  handleTourKey,
  nextStep,
  prevStep,
  restartTour,
  skipTour,
} from "./tour_steps.ts";
import {
  ensureStylesheet,
  errorTextOf,
  isAuthRefusal,
  safeExternalUrl,
  safeStylesheetUrl,
} from "./types.ts";

function flush() {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

function httpErr(status, message) {
  const err = new Error(message);
  err.status = status;
  return err;
}

function ok(data) {
  return { ok: true, data, authRefused: false };
}

function fail(error, status) {
  return {
    ok: false,
    error,
    status,
    authRefused: status === 401 || status === 403 || isAuthRefusal(error),
  };
}

function configuredResponses() {
  return {
    "/api/providers": {
      defaultModel: "claude-sonnet-4-5",
      defaultHarness: "piggy",
      defaultThinking: "high",
      slots: [{ role: "coding", provider: "anthropic", model: "claude-sonnet-4-5", thinking: "high" }],
      availableModelsCount: 3,
    },
    "/api/providers/detected": {
      providers: [
        { provider: "anthropic", envVar: "ANTHROPIC_API_KEY", configured: true },
        { provider: "openai", envVar: "OPENAI_API_KEY", configured: false },
      ],
    },
    "/api/models": {
      models: [
        { id: "claude-sonnet-4-5", provider: "anthropic", model: "claude-sonnet-4-5" },
        { id: "gpt-5", provider: "openai", model: "gpt-5" },
        { id: "gemini-2.5-pro", provider: "gemini", model: "gemini-2.5-pro" },
      ],
      count: 3,
      defaultModel: "claude-sonnet-4-5",
    },
    "/api/workspace/recent": {
      cwd: "/projects/piggy-app",
      recent: [{ path: "/projects/piggy-app" }, { path: "/projects/other" }],
    },
    "/api/things": {
      things: [{ id: "t1", name: "Repo", kind: "folder" }, { id: "t2", name: "Notes", kind: "note" }],
    },
    "/api/health": {
      ok: true,
      service: "piggy",
      cwd: "/projects/piggy-app",
      harnessCount: 2,
      chordActive: true,
      durableActive: true,
    },
  };
}

function emptyResponses() {
  return {
    "/api/providers": { defaultModel: "", defaultHarness: "", defaultThinking: "", slots: [], availableModelsCount: 0 },
    "/api/providers/detected": { providers: [{ provider: "anthropic", envVar: "ANTHROPIC_API_KEY", configured: false }] },
    "/api/models": { models: [], count: 0, defaultModel: "" },
    "/api/workspace/recent": { cwd: "", recent: [] },
    "/api/things": { things: [] },
    "/api/health": { ok: true, service: "piggy", cwd: "", harnessCount: 0, chordActive: false, durableActive: false },
  };
}

function makeMockApiFetch(mapOrFn) {
  return async (path) => {
    if (typeof mapOrFn === "function") return mapOrFn(path);
    if (!(path in mapOrFn)) throw new Error(`unexpected route: ${path}`);
    const val = mapOrFn[path];
    if (val instanceof Error) throw val;
    return val;
  };
}

describe("URL guards, auth helpers & ensureStylesheet", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("safeExternalUrl blocks /\\evil.com, //evil.com, control chars, javascript:, vbscript:, data:, file:", () => {
    expect(safeExternalUrl("https://piggy.dev/docs")).toBe("https://piggy.dev/docs");
    expect(safeExternalUrl("http://127.0.0.1:4242/health")).toBe("http://127.0.0.1:4242/health");
    expect(safeExternalUrl("/\\evil.com")).toBeUndefined();
    expect(safeExternalUrl("/\\evil.com/styles.css")).toBeUndefined();
    expect(safeExternalUrl("//evil.com/path")).toBeUndefined();
    expect(safeExternalUrl("\\evil.com")).toBeUndefined();
    expect(safeExternalUrl("javascript:alert(1)")).toBeUndefined();
    expect(safeExternalUrl("JAVASCRIPT:alert(1)")).toBeUndefined();
    expect(safeExternalUrl("vbscript:msgbox(1)")).toBeUndefined();
    expect(safeExternalUrl("data:text/html,<script>alert(1)</script>")).toBeUndefined();
    expect(safeExternalUrl("file:///etc/passwd")).toBeUndefined();
    expect(safeExternalUrl("https://example.com/\nfoo")).toBeUndefined();
    expect(safeExternalUrl("https://example.com/\u0000foo")).toBeUndefined();
    expect(safeExternalUrl("")).toBeUndefined();
  });

  test("safeStylesheetUrl allows relative same-origin and http(s) and rejects unsafe URLs", () => {
    expect(safeStylesheetUrl("/plugins/@pig-roam/gui-onboarding/assets/styles.css")).toBe(
      "/plugins/@pig-roam/gui-onboarding/assets/styles.css",
    );
    expect(safeStylesheetUrl("https://cdn.example.com/styles.css")).toBe("https://cdn.example.com/styles.css");
    expect(safeStylesheetUrl("/\\evil.com")).toBeUndefined();
    expect(safeStylesheetUrl("/\\evil.com/styles.css")).toBeUndefined();
    expect(safeStylesheetUrl("//evil.com/styles.css")).toBeUndefined();
    expect(safeStylesheetUrl("javascript:alert(1)")).toBeUndefined();
    expect(safeStylesheetUrl("vbscript:msgbox(1)")).toBeUndefined();
    expect(safeStylesheetUrl("data:text/css,body{}")).toBeUndefined();
    expect(safeStylesheetUrl("/plugins/\r\nstyles.css")).toBeUndefined();
  });

  test("ensureStylesheet deduplicates valid link and rejects /\\evil.com & dangerous schemes", () => {
    const shell = createMockShell();
    ensureStylesheet(shell);
    ensureStylesheet(shell);
    const links = document.head.querySelectorAll("link");
    expect(links.length).toBe(1);
    expect(links[0].getAttribute("data-pig-roam-plugin-css")).toBe("@pig-roam/gui-onboarding");
    expect(links[0].href).toBe("/plugins/@pig-roam/gui-onboarding/assets/styles.css");

    for (const bad of [
      "/\\evil.com",
      "/\\evil.com/styles.css",
      "//evil.com/styles.css",
      "javascript:alert(1)",
      "vbscript:msgbox(1)",
      "data:text/css,body{}",
      "/plugins/\nstyles.css",
    ]) {
      createTestDOM();
      ensureStylesheet(createMockShell({ pluginAssetUrl: () => bad }));
      expect(document.head.querySelectorAll("link").length).toBe(0);
    }
  });

  test("isAuthRefusal and errorTextOf handle 401 and 403", () => {
    expect(isAuthRefusal(httpErr(401, "unauthorized"))).toBe(true);
    expect(isAuthRefusal(httpErr(403, "forbidden"))).toBe(true);
    expect(isAuthRefusal(new Error("Owner only"))).toBe(true);
    expect(isAuthRefusal(httpErr(500, "boom"))).toBe(false);
    expect(errorTextOf(httpErr(401, "unauthorized"), "fallback")).toContain("401");
    expect(errorTextOf(httpErr(403, "forbidden"), "fallback")).toContain("403");
  });
});

describe("readiness calculation & Build your PiG Roam checklist DOM", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("computeReadiness reports ready for fully configured snapshot", () => {
    const r = configuredResponses();
    const summary = computeReadiness({
      providers: ok(r["/api/providers"]),
      detected: ok(r["/api/providers/detected"]),
      models: ok(r["/api/models"]),
      workspace: ok(r["/api/workspace/recent"]),
      things: ok(r["/api/things"]),
      health: ok(r["/api/health"]),
      authRefused: false,
    });
    expect(summary.status).toBe("ready");
    expect(summary.readyCount).toBe(4);
    expect(summary.totalCount).toBe(4);
    expect(summary.items.every((i) => i.state === "ready")).toBe(true);
  });

  test("computeReadiness reports needs_setup for empty/unconfigured snapshot", () => {
    const r = emptyResponses();
    r["/api/providers"].slots = [{ role: "coding", provider: "", model: " " }];
    const summary = computeReadiness({
      providers: ok(r["/api/providers"]),
      detected: ok(r["/api/providers/detected"]),
      models: ok(r["/api/models"]),
      workspace: ok(r["/api/workspace/recent"]),
      things: ok(r["/api/things"]),
      health: ok(r["/api/health"]),
      authRefused: false,
    });
    expect(summary.status).toBe("needs_setup");
    expect(summary.readyCount).toBe(0);
    expect(summary.totalCount).toBe(4);
    expect(summary.items.find((i) => i.id === "providers")?.state).toBe("pending");
    expect(summary.items.find((i) => i.id === "workspace")?.state).toBe("pending");
    expect(summary.items.find((i) => i.id === "health")?.state).toBe("warn");
    expect(summary.items.find((i) => i.id === "things")?.state).toBe("pending");
  });

  test("computeReadiness fails closed on 401 and 403", () => {
    for (const code of [401, 403]) {
      const r = configuredResponses();
      const summary = computeReadiness({
        providers: fail(httpErr(code, `HTTP ${code}`), code),
        detected: ok(r["/api/providers/detected"]),
        models: ok(r["/api/models"]),
        workspace: ok(r["/api/workspace/recent"]),
        things: ok(r["/api/things"]),
        health: ok(r["/api/health"]),
        authRefused: false,
      });
      expect(summary.authRefused).toBe(true);
      expect(summary.status).toBe("auth_error");
      expect(summary.readyCount).toBe(0);
      expect(summary.items.length).toBe(0);
      expect(summary.statusLabel).not.toBe("Ready");
    }
  });

  test("computeReadiness reports partial when some checks are ready and warns on 500", () => {
    const r = configuredResponses();
    const summary = computeReadiness({
      providers: fail(httpErr(500, "boom"), 500),
      detected: ok({ providers: [] }),
      models: ok({ models: [], count: 0 }),
      workspace: ok(r["/api/workspace/recent"]),
      things: ok({ things: [] }),
      health: ok(r["/api/health"]),
      authRefused: false,
    });
    expect(summary.status).toBe("partial");
    expect(summary.readyCount).toBe(2);
    expect(summary.partialErrors).toContain("providers");
  });

  test("renderReadinessPanel renders Build your PiG Roam, links to PiG Roam panels, and omits Radius/node-bundle", async () => {
    const statePatches = [];
    let tourStarted = false;
    const shell = createMockShell({
      apiFetch: makeMockApiFetch(configuredResponses()),
      setState(patch) {
        statePatches.push(patch);
      },
    });
    const host = document.createElement("div");
    const dispose = renderReadinessPanel(host, shell, {
      api: createOnboardingApi(shell),
      onStartTour: () => {
        tourStarted = true;
      },
    });
    await flush();

    const text = host.textContent;
    expect(text).toContain("Build your PiG Roam");
    expect(text).toContain("~/.pig-roam");
    expect(text).toContain("4 / 4 ready");
    expect(text.toLowerCase()).not.toContain("radius");
    expect(text.toLowerCase()).not.toContain("node-bundle");
    expect(text).not.toContain("Build your Pi\"");
    expect(host.querySelector('[data-readiness-status="ready"]')).not.toBeNull();

    // Direct links to Providers, Workspaces, Settings, Things
    host.querySelector('[data-check-action="providers"]').click();
    host.querySelector('[data-check-action="workspace"]').click();
    host.querySelector('[data-check-action="health"]').click();
    host.querySelector('[data-check-action="things"]').click();
    expect(statePatches).toEqual([
      { activeRoute: "coding", activeInspectorTab: "gui-auth-providers" },
      { activeRoute: "coding", activeInspectorTab: "workspace-rail" },
      { activeRoute: "settings" },
      { activeRoute: "coding", activeInspectorTab: "gui-things" },
    ]);

    host.querySelector('[data-show-around-trigger="true"]').click();
    expect(tourStarted).toBe(true);
    dispose();
  });

  test("renderReadinessPanel fails closed on 401/403 after prior Ready load and clears stale rows", async () => {
    let mode = "ok";
    const shell = createMockShell({
      apiFetch: makeMockApiFetch((path) => {
        if (mode === "401" && path === "/api/providers") throw httpErr(401, "unauthorized");
        if (mode === "403" && path === "/api/workspace/recent") throw httpErr(403, "forbidden");
        return configuredResponses()[path];
      }),
    });
    const host = document.createElement("div");
    const dispose = renderReadinessPanel(host, shell);
    await flush();
    expect(host.querySelector('[data-readiness-status="ready"]')).not.toBeNull();
    expect(host.querySelectorAll('[data-check-id]').length).toBe(4);

    // Reload with 401
    mode = "401";
    host.querySelector('[data-readiness-refresh="true"]').click();
    await flush();
    expect(host.querySelector('[role="alert"]')).not.toBeNull();
    expect(host.querySelector('[data-readiness-auth-alert="true"]')).not.toBeNull();
    expect(host.querySelectorAll('[data-check-id]').length).toBe(0);
    expect(host.querySelector('[data-readiness-status="ready"]')).toBeNull();
    expect(host.textContent).toContain("401");
    expect(host.textContent).not.toContain("piggy-app");
    expect(host.textContent).not.toContain("4 / 4 ready");

    // Reload with 403
    mode = "403";
    host.querySelector('[data-readiness-refresh="true"]').click();
    await flush();
    expect(host.querySelector('[role="alert"]')).not.toBeNull();
    expect(host.querySelectorAll('[data-check-id]').length).toBe(0);
    expect(host.querySelector('[data-readiness-status="ready"]')).toBeNull();
    expect(host.textContent).toContain("403");
    dispose();
  });
});

describe("Show me around tour state machine & stage DOM", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("pure tour transitions cover bounds, skip, restart, goToStep, and keyboard nav", () => {
    expect(TOUR_STEPS.length).toBe(6);
    expect(TOUR_STEPS.map((s) => s.id)).toEqual([
      "workspace-rail",
      "transcript-composer",
      "terminals",
      "files-git",
      "extensions-skills",
      "shortcuts",
    ]);

    let s = createTourState();
    expect(s).toEqual({ index: 0, status: "active", total: 6 });
    expect(prevStep(s).index).toBe(0);
    expect(goToStep(s, 99).index).toBe(5);
    expect(goToStep(s, -3).index).toBe(0);

    const kRight = handleTourKey(s, "ArrowRight");
    expect(kRight.handled).toBe(true);
    expect(kRight.state.index).toBe(1);

    const kLeft = handleTourKey(kRight.state, "ArrowLeft");
    expect(kLeft.handled).toBe(true);
    expect(kLeft.state.index).toBe(0);

    const kIgnore = handleTourKey(s, "Enter");
    expect(kIgnore.handled).toBe(false);

    const kEsc = handleTourKey(kRight.state, "Escape");
    expect(kEsc.handled).toBe(true);
    expect(kEsc.state.status).toBe("skipped");
    expect(handleTourKey(kEsc.state, "ArrowRight").handled).toBe(false);

    s = restartTour(kEsc.state);
    expect(s).toEqual({ index: 0, status: "active", total: 6 });

    s = goToStep(s, 5);
    s = nextStep(s);
    expect(s.status).toBe("completed");
    s = skipTour(s);
    expect(s.status).toBe("skipped");
  });

  test("renderTourStage supports Next, Previous, Skip, Restart, dots aria-current, stage click, and keys", () => {
    const patches = [];
    const shell = createMockShell({
      setState(p) {
        patches.push(p);
      },
    });
    const host = document.createElement("div");
    let openedChecklist = false;
    const dispose = renderTourStage(host, shell, {
      onOpenChecklist: () => {
        openedChecklist = true;
      },
    });

    const root = host.querySelector('[data-tour-stage="true"]');
    expect(root).not.toBeNull();
    expect(host.querySelector('[data-tour-step="workspace-rail"]')).not.toBeNull();
    expect(host.querySelector('[data-tour-counter="true"]').textContent).toBe("Step 1 of 6");
    expect(host.querySelector('[data-tour-prev="true"]').disabled).toBe(true);

    // Dot 0 has aria-current="step"
    expect(host.querySelector('[data-tour-dot="0"]').getAttribute("aria-current")).toBe("step");
    expect(host.querySelector('[data-tour-dot="1"]').getAttribute("aria-current")).toBeNull();

    // Next button advances
    host.querySelector('[data-tour-next="true"]').click();
    expect(host.querySelector('[data-tour-step="transcript-composer"]')).not.toBeNull();
    expect(host.querySelector('[data-tour-dot="1"]').getAttribute("aria-current")).toBe("step");
    expect(host.querySelector('[data-tour-prev="true"]').disabled).toBe(false);

    // Click interactive preview region jumps directly to Terminals (step 2)
    host.querySelector('[data-stage-region="bottom"]').click();
    expect(host.querySelector('[data-tour-step="terminals"]')).not.toBeNull();
    expect(host.querySelector('[data-stage-region="bottom"]').getAttribute("aria-current")).toBe("step");

    // Keyboard ArrowRight advances to Files & Git
    root.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", cancelable: true }));
    expect(host.querySelector('[data-tour-step="files-git"]')).not.toBeNull();

    // Keyboard event originating from an input is ignored
    const input = document.createElement("input");
    root.appendChild(input);
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", bubbles: true, cancelable: true }));
    expect(host.querySelector('[data-tour-step="files-git"]')).not.toBeNull();

    // Keyboard ArrowLeft returns to Terminals
    root.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", cancelable: true }));
    expect(host.querySelector('[data-tour-step="terminals"]')).not.toBeNull();

    // Click jump button navigates shell state
    host.querySelector('[data-tour-jump="terminals"]').click();
    expect(patches[0]).toEqual({ activeInspectorTab: "terminals", activeRoute: "coding" });

    // Dot click jumps to Shortcuts (step 5) and Next finishes
    host.querySelector('[data-tour-dot="5"]').click();
    expect(host.querySelector('[data-tour-step="shortcuts"]')).not.toBeNull();
    expect(host.querySelector('[data-tour-next="true"]').textContent).toBe("Finish");
    host.querySelector('[data-tour-next="true"]').click();
    expect(host.querySelector('[data-tour-status="completed"]')).not.toBeNull();

    // Restart returns to step 0
    host.querySelector('[data-tour-restart="true"]').click();
    expect(host.querySelector('[data-tour-step="workspace-rail"]')).not.toBeNull();

    // Escape skips tour and checklist callback works
    root.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }));
    expect(host.querySelector('[data-tour-status="skipped"]')).not.toBeNull();
    const backBtn = [...host.querySelectorAll("button")].find((b) => b.textContent.includes("Build your PiG Roam"));
    backBtn.click();
    expect(openedChecklist).toBe(true);

    // After dispose, keyboard events do nothing
    host.querySelector('[data-tour-restart="true"]').click();
    dispose();
    root.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", cancelable: true }));
    expect(host.querySelector('[data-tour-step="workspace-rail"]')).not.toBeNull();
  });

  test("renderShowAroundChip emits PiG Roam tour trigger button", () => {
    let clicked = false;
    const chip = renderShowAroundChip(() => {
      clicked = true;
    });
    expect(chip.textContent).toBe("Show me around");
    expect(chip.getAttribute("data-onboarding-show-around")).toBe("true");
    chip.click();
    expect(clicked).toBe(true);
  });
});

describe("Home floor", () => {
  let host, shell, replies, storage, oldWindow, dispose;
  const control = id => host.querySelector(`[data-roam-action="${id}"]`);
  const mode = () => host.querySelector("[data-roam-home]").dataset.roamMode;
  beforeEach(() => {
    const doc = createTestDOM();
    doc.createElementNS = (_, tag) => doc.createElement(tag);
    oldWindow = globalThis.window;
    storage = new Map();
    globalThis.window = Object.assign(new EventTarget(), {
      localStorage: {
        getItem: key => storage.get(key) ?? null,
        setItem: (key, value) => storage.set(key, value),
        removeItem: key => storage.delete(key),
      },
    });
    replies = {
      "/api/p4/chrome/state": { homeApp: "workspace.home", homePath: "/" },
      "/api/providers": { availableModelsCount: 0, slots: [{ role: "coding", provider: "", model: "" }] },
      "/api/coding/projects": { projects: [{ id: "a", folder: "/work/demo", name: "Demo" }] },
      "/api/things": { things: [{ id: "self", name: "Home", kind: "workspace.home" }, { id: "n", name: "Journal", route: "notes" }] },
    };
    host = doc.body;
    shell = createMockShell({
      getState: () => ({ activeRoute: "home" }),
      apiFetch: makeMockApiFetch(replies),
    });
  });
  afterEach(() => {
    dispose?.();
    dispose = undefined;
    if (oldWindow === undefined) delete globalThis.window;
    else globalThis.window = oldWindow;
  });

  test("unassigned role slots do not skip setup; dismissal survives remount and is reversible", async () => {
    dispose = renderHome(host, shell);
    await flush();
    expect(mode()).toBe("first");
    control("dismiss").click();
    dispose();
    dispose = renderHome(host, shell);
    await flush();
    expect(mode()).toBe("returning");
    control("setup").click();
    expect(document.activeElement).toBe(control("keys"));
    dispose();
    dispose = renderHome(host, shell);
    await flush();
    expect(mode()).toBe("first");
  });

  test("provider choice opens the real hub without claiming success; refresh reads changes on close", async () => {
    const requests = [];
    window.addEventListener("pig-roam:panel", event => requests.push(event.detail));
    dispose = renderHome(host, shell);
    await flush();
    control("chatgpt").click();
    expect(requests).toEqual([{ viewId: "gui-auth-providers-hub", provider: "openai-codex" }]);
    expect(mode()).toBe("first");
    replies["/api/providers"] = { availableModelsCount: 2, defaultModel: "new-model" };
    window.dispatchEvent(new CustomEvent("pig-roam:panel-closed", { detail: requests[0] }));
    await flush();
    expect(mode()).toBe("returning");
    expect(host.textContent).toContain("new-model");
    expect(host.querySelector('[data-roam-thing="self"]')).toBeNull();
    host.querySelector('[data-roam-thing="n"]').click();
    expect(requests[1]).toEqual({ viewId: "p4-gui-notes-view" });
  });

  test("the chrome launcher identity determines which Home to omit", async () => {
    replies["/api/p4/chrome/state"].homeApp = "other.home";
    replies["/api/things"].things.push({ id: "current", name: "Current", kind: "other.home" });
    dispose = renderHome(host, shell);
    await flush();
    expect(host.querySelector('[data-roam-thing="current"]')).toBeNull();
    expect(host.querySelector('[data-roam-thing="self"]')).not.toBeNull();
  });

  test("a project opened on a previous Home cannot navigate a replacement screen", async () => {
    let finish;
    const routes = [];
    shell.setRoute = route => routes.push(route);
    shell.selectProject = () => new Promise(resolve => { finish = resolve; });
    dispose = renderHome(host, shell);
    await flush();
    host.querySelector('[data-roam-project="a"]').click();
    dispose();
    dispose = renderHome(host, shell);
    finish("/work/demo");
    await flush();
    expect(routes).toEqual([]);
  });

  test("a failed project selection keeps Home visible; a retry uses the project's real folder", async () => {
    const routes = [];
    shell.setRoute = route => routes.push(route);
    shell.selectProject = async () => { throw httpErr(404, "Gone"); };
    dispose = renderHome(host, shell);
    await flush();
    const project = host.querySelector('[data-roam-project="a"]');
    project.click();
    await flush();
    expect(routes).toEqual([]);
    expect(host.textContent).toContain("Couldn’t open");
    let folder;
    shell.selectProject = async path => { folder = path; };
    project.click();
    await flush();
    expect(folder).toBe("/work/demo");
    expect(routes).toEqual(["coding"]);
  });

  test("the page reserves the height of its tallest state, so that loading does not move what is below", () => {
    const css = readFileSync(new URL("./styles.css", import.meta.url), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
    const narrow = css.indexOf("@media (width < 48rem)", css.indexOf("@layer roam-home"));
    const rules = (from) => [...from.matchAll(/([^{};]+)\{([^{}]*)\}/g)].map(([, names, body]) => [names.split(",").map((name) => name.trim()), body]);
    const wide = rules(css.slice(css.indexOf("@layer roam-home"), narrow));
    const value = (list, selector, name) => {
      const found = list.filter(([names]) => names.includes(selector)).map(([, body]) => body.match(new RegExp(`(?:^|[\\s;])${name}:\\s*([^;]+);`))?.[1]);
      return found.filter(Boolean).at(-1);
    };
    const rem = (selector, name) => {
      const size = parseFloat(value(wide, selector, name));
      expect(size).toBeGreaterThan(0);
      return size;
    };
    // The first-run column: heading, four providers and a divider, and the link below them.
    const heading = 1.125 * 1.4;
    const provider = rem(".roam-home .rh-provider", "min-block-size");
    const divider = 0.8125 * 1.45 + 2 * rem(".roam-home .rh-divider", "margin-block");
    const link = rem(".roam-home .rh-link", "min-block-size");
    const column = heading + 4 * provider + divider + 4 * rem(".rh-choices", "gap") + link + 2 * rem(".rh-providers", "gap");
    // The other column: the tiles and a full list with its "Show more".
    const list = 0.875 * 1.45 + rem(".roam-home .rh-list-title", "margin-block-end") + 4 * link;
    const lists = rem(".roam-home .rh-tile", "min-block-size") + rem(".rh-stage", "gap") + list;
    const reserved = rem(".rh-stage", "min-block-size");
    expect(reserved).toBeGreaterThanOrEqual(Math.max(column, lists) - 0.01);
    expect(reserved).toBeLessThan(column + 0.5);
    expect(value(rules(css.slice(narrow)), ".rh-stage", "min-block-size")).toBe("calc(100svh - 13rem)");
  });

  test("the reload after a panel closes keeps the focus on its row and the list expanded", async () => {
    replies["/api/things"].things = ["n", "o", "p", "q", "r"].map((id) => ({ id, name: id }));
    dispose = renderHome(host, shell);
    await flush();
    control("more-things").click();
    const row = (id) => host.querySelector(`[data-roam-thing="${id}"]`);
    row("r").focus();
    const reload = () => {
      window.dispatchEvent(new CustomEvent("pig-roam:panel-closed", { detail: { viewId: "p4-gui-things" } }));
      return flush();
    };
    await reload();
    expect(row("r")).not.toBeNull();
    expect(document.activeElement).toBe(row("r"));
    // The row is gone: the focus stays in its list.
    replies["/api/things"].things.pop();
    await reload();
    expect(document.activeElement).toBe(row("n"));
  });

  test("Home shows its latest load and a project opens only the Home it was chosen on, for every order up to the bound", async () => {
    const DEPTH = 6;
    const seen = new Set();
    let frontier = [[]];
    let sequences = 0;
    const run = async (trace) => {
      const loads = [];
      const opens = [];
      const gate = (list, extra) => new Promise((resolve, reject) => list.push({ resolve, reject, open: true, ...extra }));
      let route = "home";
      let visit = 0;
      const live = {
        getState: () => ({ activeRoute: route }),
        setRoute: (next) => { route = next; leave(); },
        selectProject: () => gate(opens, { visit }),
        // The signal is not honored: a response that is already on its way still arrives.
        apiFetch: (path) => path === "/api/coding/projects" ? gate(loads, { visit }) : shell.apiFetch(path),
      };
      const leave = () => { dispose?.(); dispose = undefined; };
      const enter = () => { route = "home"; visit++; dispose = renderHome(host, live); };
      enter();
      const fail = (why) => { throw new Error(`${why}: ${JSON.stringify(trace)}`); };
      for (const [op, i, ok] of trace) {
        const before = route;
        const refused = route === "home" && mode() === "refused";
        if (op === "reload") window.dispatchEvent(new CustomEvent("pig-roam:panel-closed", { detail: { viewId: "p4-gui-things" } }));
        if (op === "leave") live.setRoute("coding");
        if (op === "enter") enter();
        if (op === "project") host.querySelector("[data-roam-project]").click();
        if (op === "load") {
          loads[i].open = false;
          if (ok) loads[i].resolve({ projects: [{ id: `p${i}`, folder: "/w", name: `p${i}` }] });
          else loads[i].reject(httpErr(403, "Forbidden"));
        }
        if (op === "open") {
          opens[i].open = false;
          if (ok) opens[i].resolve("/w");
          else opens[i].reject(httpErr(404, "Gone"));
        }
        for (let n = 0; n < 12; n++) await Promise.resolve();
        if (op === "open" && opens[i].visit !== visit && route !== before) fail("a project of an earlier Home navigated");
        if (op === "open" && ok && opens[i].visit === visit && before === "home" && !refused && route !== "coding") fail("the project did not open");
        if (route !== "home") { if (host.children.length) fail("Home is still mounted"); continue; }
        const last = loads.length - 1;
        const row = host.querySelector("[data-roam-project]")?.dataset.roamProject;
        const answer = trace.find((each) => each[0] === "load" && each[1] === last);
        if (!loads[last].open && !answer[2] && (mode() !== "refused" || row)) fail("a refusal left data on the page");
        if (!loads[last].open && answer[2] && row !== `p${last}`) fail(`shows ${row}, not p${last}`);
        if (loads[last].open && row === `p${last}`) fail("shows an answer that did not arrive");
        if (row && loads[Number(row.slice(1))].visit !== visit) fail("shows a load of an earlier Home");
      }
      const state = JSON.stringify([route, route === "home" && [mode(), host.textContent, host.querySelector("[data-roam-project]")?.disabled],
        loads.map((l) => [l.open, l.visit === visit]), opens.map((o) => [o.open, o.visit === visit])]);
      const next = [];
      if (route === "home") {
        next.push(["leave"]);
        if (loads.length < 4) next.push(["reload"]);
        if (host.querySelector("[data-roam-project]") && opens.length < 2) next.push(["project"]);
      } else next.push(["enter"]);
      loads.forEach((l, i) => l.open && next.push(["load", i, true], ["load", i, false]));
      opens.forEach((o, i) => o.open && next.push(["open", i, true], ["open", i, false]));
      leave();
      return { state, next };
    };
    for (let depth = 0; depth <= DEPTH; depth++) {
      const level = [];
      for (const trace of frontier) {
        sequences++;
        const { state, next } = await run(trace);
        if (seen.has(state)) continue;
        seen.add(state);
        for (const op of next) level.push([...trace, op]);
      }
      frontier = level;
    }
    console.log(`Home: ${seen.size} states, ${sequences} sequences, depth ${DEPTH}`);
    expect(seen.size).toBeGreaterThan(300);
  }, 30000);

  test("one refused endpoint clears previously shown data, even when an older request arrives later", async () => {
    dispose = renderHome(host, shell);
    await flush();
    expect(host.textContent).toContain("Demo");
    let complete;
    replies["/api/providers"] = new Promise(resolve => { complete = resolve; });
    control("refresh").click();
    replies["/api/providers"] = httpErr(403, "Forbidden");
    window.dispatchEvent(new CustomEvent("pig-roam:panel-closed", { detail: { viewId: "p4-gui-things" } }));
    await flush();
    complete({ defaultModel: "private-model" });
    await flush();
    expect(mode()).toBe("refused");
    expect(host.textContent).not.toContain("Demo");
    expect(host.textContent).not.toContain("Journal");
    expect(host.textContent).not.toContain("private-model");
  });

  test("blocked storage and a partial outage do not prevent launch or dismissal", async () => {
    Object.defineProperty(window, "localStorage", { get() { throw new Error("Unavailable"); } });
    replies["/api/coding/projects"] = httpErr(503, "Unavailable");
    replies["/api/p4/chrome/state"].homeApi = "https://example.invalid/api/p4/home";
    const calls = [];
    const fetch = shell.apiFetch;
    shell.apiFetch = path => { calls.push(path); return fetch(path); };
    dispose = renderHome(host, shell);
    await flush();
    expect(calls.every(path => path in replies)).toBe(true);
    expect(host.textContent).toContain("Couldn’t load projects");
    expect(host.textContent).toContain("Journal");
    control("dismiss").click();
    expect(mode()).toBe("returning");
  });
});

describe("CSP, slot & branding invariants", () => {
  test("web.ts registers the Home floor, inspector views (orders 68-69) and gui-onboarding tab", () => {
    const src = readFileSync(join(import.meta.dir, "web.ts"), "utf8");
    const codeOnly = src.replace(/\/\/.*$/gm, "");
    const slotMatches = [...codeOnly.matchAll(/slot:\s*"([^"]+)"/g)].map((m) => m[1]);
    expect(slotMatches).toEqual(["floor", "inspector", "inspector"]);
    expect(src).toContain('id: "roam-home"');
    for (const bad of ["layout", "chrome", "home", "sidebar", "transcript", "composer", "main", "settings"]) {
      expect(codeOnly.includes(`slot: "${bad}"`)).toBe(false);
    }
    const orderMatches = [...codeOnly.matchAll(/order:\s*(\d+)/g)].map((m) => Number(m[1]));
    expect(orderMatches.length).toBeGreaterThanOrEqual(3);
    for (const o of orderMatches) {
      expect(o).toBeGreaterThanOrEqual(68);
      expect(o).toBeLessThanOrEqual(69);
    }
    expect(src).toContain('id: "gui-onboarding-checklist"');
    expect(src).toContain('id: "gui-onboarding-tour"');
    expect(src).toContain("registerCodingInspectorTab");
  });

  test("all non-test source files obey strict CSP and PiG Roam branding", () => {
    const dir = import.meta.dir;
    const files = readdirSync(dir).filter((f) => (f.endsWith(".ts") || f.endsWith(".css")) && !f.includes(".test."));
    expect(files.length).toBeGreaterThanOrEqual(7);
    const forbiddenCSP = [
      "innerHTML",
      "outerHTML",
      "insertAdjacentHTML",
      "document.write",
      "eval(",
      "new Function",
      "styl" + "e=",
      '"react"',
      "'react'",
    ];
    const forbiddenBrand = ['Build your Pi"', "Pi Roam", "pi-roam", "Piggy", "~/.piggy", "~/.pi/p4", "Radius", "node-bundle"];
    for (const file of files) {
      const content = readFileSync(join(dir, file), "utf8");
      for (const bad of forbiddenCSP) {
        expect(content.includes(bad)).toBe(false);
      }
      for (const bad of forbiddenBrand) {
        expect(content.includes(bad)).toBe(false);
      }
    }
  });
});
