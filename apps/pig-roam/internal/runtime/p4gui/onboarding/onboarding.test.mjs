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
      defaultHarness: "pig-roam",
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
      cwd: "/projects/pig-roam-app",
      recent: [{ path: "/projects/pig-roam-app" }, { path: "/projects/other" }],
    },
    "/api/things": {
      things: [{ id: "t1", name: "Repo", kind: "folder" }, { id: "t2", name: "Notes", kind: "note" }],
    },
    "/api/health": {
      ok: true,
      service: "pig-roam",
      cwd: "/projects/pig-roam-app",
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
    "/api/health": { ok: true, service: "pig-roam", cwd: "", harnessCount: 0, chordActive: false, durableActive: false },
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
    expect(safeExternalUrl("https://example.com/docs")).toBe("https://example.com/docs");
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
    expect(host.textContent).not.toContain("pig-roam-app");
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

  test("opening the tour directly as a guest offers Home, not setup actions", async () => {
    const host = document.createElement("div");
    const shell = createMockShell({ apiFetch: async () => ({ me: { kind: "person", person: "guest" } }) });
    const dispose = renderTourStage(host, shell);
    await flush();
    expect(host.querySelector("[data-tour-stage]")).toBeNull();
    expect(host.querySelector("a").href).toBe("/");
    expect(host.textContent).toContain("Only owners");
    dispose();
  });

  test("renderTourStage supports Next, Previous, Skip, Restart, dots aria-current, stage click, and keys", async () => {
    const patches = [];
    const shell = createMockShell({
      apiFetch: async () => ({ me: { kind: "person", person: "ada", owner: true } }),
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

    await flush();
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
  let host, shell, replies, oldWindow, dispose;
  const control = id => host.querySelector(`[data-roam-action="${id}"]`);
  const mode = () => host.querySelector("[data-roam-home]").dataset.roamMode;
  beforeEach(() => {
    const doc = createTestDOM();
    doc.createElementNS = (_, tag) => doc.createElement(tag);
    oldWindow = globalThis.window;
    globalThis.window = new EventTarget();
    replies = {
      "/api/p4/chrome/state": { me: { kind: "person", person: "ada", name: "Ada", owner: true } },
      "/api/providers": { defaultThinking: "medium" },
      "/api/models": { models: [] },
      "/api/sessions/defaults": { workspace: "pi", thing: "d", canEdit: true, defaults: { model: null } },
      "/api/providers/oauth/flows": { providers: [{ id: "acme", name: "Acme AI" }] },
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

  const returning = () => {
    replies["/api/models"] = { models: [
      { id: "acme/a", provider: "acme", model: "a", thinking: true },
      { id: "acme/b", provider: "acme", model: "b", thinking: true },
      { id: "plain/c", provider: "plain", model: "c", thinking: false },
    ] };
  };
  const reload = () => {
    window.dispatchEvent(new CustomEvent("pig-roam:panel-closed", { detail: { viewId: "gui-auth-providers-hub" } }));
    return flush();
  };
  const labels = () => [...host.querySelectorAll(".rh-key")].map(each => each.textContent);

  test("greets the person by name beside two tiles and the model rows, and nothing else", async () => {
    returning();
    dispose = renderHome(host, shell);
    await flush();
    expect(mode()).toBe("returning");
    expect(host.querySelector(".rh-initial").textContent).toBe("A");
    expect(host.querySelector("h1").textContent).toBe("Welcome, Ada");
    expect([...host.querySelectorAll(".rh-tile")].map(each => each.textContent)).toEqual(["Coding", "Show me around"]);
    expect(labels()).toEqual(["Acme AI2 models", "plain1 model", "Session defaultsa · medium", "Add provider"]);
    expect(host.querySelector(".rh-brand")).toBeNull();
  });

  test("a guest on the path to a shared place sees Coding and no setup or owner reads", async () => {
    const paths = [];
    replies["/api/p4/chrome/state"] = { me: { kind: "person", person: "guest", name: "Grace" } };
    replies["/api/things/workspaces"] = { info: { present: false } };
    const fetch = shell.apiFetch;
    shell.apiFetch = path => { paths.push(path); return fetch(path); };
    const routes = [];
    shell.setRoute = route => routes.push(route);
    dispose = renderHome(host, shell);
    await flush();
    expect(paths).toEqual(["/api/p4/chrome/state", "/api/things/workspaces"]);
    expect(host.textContent).toContain("Welcome, Grace");
    expect(host.textContent).toContain("Open what's shared with you in an app");
    expect(control("tour")).toBeNull();
    expect(control("keys")).toBeNull();
    control("coding").click();
    expect(routes).toEqual(["coding"]);
  });

  test("only a signed-in guest refused at Global gets the nothing shared message", async () => {
    returning();
    dispose = renderHome(host, shell);
    await flush();
    replies["/api/p4/chrome/state"] = { me: { kind: "person", person: "guest", name: "Grace" } };
    replies["/api/things/workspaces"] = httpErr(403, "Forbidden");
    await reload();
    expect(host.textContent).toContain("Nothing on this PiG Roam is shared with you yet.");
    expect(control("coding")).toBeNull();
    expect(host.textContent).not.toContain("Acme AI");
    replies["/api/things/workspaces"] = httpErr(401, "Unauthorized");
    await reload();
    expect(host.textContent).toContain("Sign in again");
    expect(host.textContent).not.toContain("Nothing on");
    expect(control("tour")).toBeNull();
    replies["/api/things/workspaces"] = httpErr(503, "Down");
    await reload();
    expect(host.textContent).not.toContain("Nothing on");
    expect(control("retry")).not.toBeNull();
  });

  test("a person without a name is still welcomed", async () => {
    returning();
    replies["/api/p4/chrome/state"] = { me: null };
    dispose = renderHome(host, shell);
    await flush();
    expect(host.querySelector("h1").textContent).toBe("Welcome");
    expect(host.querySelector(".rh-initial")).toBeNull();
  });

  test("with no model it asks for a provider, opens its real sign-in, and turns once a model is there", async () => {
    const requests = [];
    window.addEventListener("pig-roam:panel", event => requests.push(event.detail));
    dispose = renderHome(host, shell);
    await flush();
    expect(mode()).toBe("first");
    expect(host.querySelector(".rh-brand").textContent).toBe("PiG Roam");
    expect(control("keys").textContent).toBe("All model providersOr a compatible endpoint");
    control("anthropic").click();
    control("keys").click();
    control("restore").click();
    expect(requests).toEqual([
      { viewId: "gui-auth-providers-hub", provider: "anthropic" },
      { viewId: "gui-auth-providers-hub" },
      { viewId: "gui-backup-restore" },
    ]);
    expect(mode()).toBe("first");
    returning();
    await reload();
    expect(mode()).toBe("returning");
    expect(host.querySelector('[data-roam-action="restore"]')).toBeNull();
  });

  test("the intro is skippable and remembered per owner, not per installation", async () => {
    const seen = new Map();
    window.localStorage = { getItem: k => seen.get(k), setItem: (k, v) => seen.set(k, v) };
    const open = async () => {
      dispose?.();
      dispose = renderHome(host, shell);
      const page = host.querySelector(".rh-page");
      let land;
      const finished = new Promise(resolve => { land = resolve; });
      page.getAnimations = () => [{ finished }];
      await flush();
      return { page, land };
    };
    const first = await open();
    expect(first.page.inert).toBe(true);
    host.querySelector("[data-roam-home]").dispatchEvent(new Event("pointerdown", { cancelable: true }));
    expect(first.page.inert).toBe(true);
    host.querySelector("[data-roam-home]").click();
    expect(first.page.inert).toBe(false);
    first.land();
    expect((await open()).page.inert).toBe(false);
    replies["/api/p4/chrome/state"].me.person = "second";
    const next = await open();
    expect(next.page.inert).toBe(true);
    next.land();
    await flush();
    expect(next.page.inert).toBe(false);
    expect((await open()).page.inert).toBe(false);
  });

  test("the first run maps only visible Global things and points from a name to its square", async () => {
    const here = (name, kind, flags) => ({ name, kind, letIn: true, hidden: false, ...flags });
    replies["/api/things/managed"] = { here: [
      here("Work laptop", "p4.environments.this-device"),
      here("Hidden", "p4.environments.this-device", { hidden: true }),
      here("Not shared", "p4.sessions.defaults", { letIn: false }),
      here("Model provider", "pi.providers.openai"),
      here("My defaults", "p4.sessions.defaults"),
      ...["Backup", "Notes", "Sessions", "Plugins", "Home"].map(name => here(name, "app")),
    ] };
    dispose = renderHome(host, shell);
    await flush();
    const cells = [...host.querySelectorAll(".rh-square")];
    expect(cells.map(cell => cell.getAttribute("aria-label"))).toEqual([
      "Backup", "Home", "Notes", "Plugins", "Sessions", "A model provider: the thing you're adding", "Work laptop", "My defaults",
    ]);
    expect(host.textContent).toContain("Global already holds others, like My defaults and Work laptop.");
    host.querySelector(".rh-named").click();
    expect(cells[7].hasAttribute("data-hot")).toBe(true);
    returning();
    await reload();
    expect(host.querySelector(".rh-square")).toBeNull();
    expect(host.textContent).not.toContain("Work laptop");
  });

  test("the first run's floor is seven across with Global's own things, the apps left out", async () => {
    const here = (name, kind, flags) => ({ name, kind, letIn: true, hidden: false, ...flags });
    replies["/api/things/managed"] = { here: [
      ...["Home", "Coding", "Sessions", "Notes", "Plugins"].map(name => here(name, `${name}.app`, { app: true })),
      ...["AGENTS.md files", "Backup", "mcp.json", "Port forwards", "Prompt templates", "Public address", "Skills",
        "Subagents", "Vault"].map(name => here(name, name)),
      here("Coding tools", "p4.tools.coding"),
      here("Session defaults", "p4.sessions.defaults"),
      here("This device", "p4.environments.this-device"),
    ] };
    dispose = renderHome(host, shell);
    await flush();
    expect(host.querySelector(".rh-floor").dataset.floor).toBe("7");
    const names = [...host.querySelectorAll(".rh-square")].map(cell => cell.getAttribute("aria-label"));
    expect(names).toHaveLength(13);
    expect(names[6]).toBe("A model provider: the thing you're adding");
    expect(names.at(-1)).toBe("Session defaults");
    expect(host.textContent).toContain("others, like Coding tools, Session defaults, and This device.");
  });

  test("even a sparse floor keeps the provider slot and a refusal clears it", async () => {
    replies["/api/things/managed"] = { here: [{ name: "Defaults", kind: "p4.sessions.defaults", letIn: true }] };
    dispose = renderHome(host, shell);
    await flush();
    expect(host.textContent).toContain("Defaults");
    expect(host.querySelector(".rh-slot")).not.toBeNull();
    replies["/api/things/managed"] = httpErr(403, "Forbidden");
    await reload();
    expect(host.querySelector(".rh-slot")).toBeNull();
    expect(host.textContent).not.toContain("Defaults");
    expect(control("keys")).toBeNull();
  });

  test("Session defaults saves the pick, uses it at once, and shows it back on Models", async () => {
    returning();
    const saved = [];
    const used = [];
    const fetch = shell.apiFetch;
    shell.apiFetch = async (path, init) => {
      if (init?.method !== "PATCH") return fetch(path, init);
      const body = JSON.parse(init.body);
      saved.push(body);
      return { defaults: { model: body.model } };
    };
    shell.setModel = () => { throw new Error("the open chat has a model of its own"); };
    shell.refreshData = async () => { used.push("read again"); };
    shell.setThinkingLevel = async level => { used.push(level); throw new Error("no levels"); };
    dispose = renderHome(host, shell);
    await flush();
    control("defaults").click();
    expect(document.activeElement).toBe(control("back"));
    const pick = (id, value) => {
      control(id).value = value;
      control(id).dispatchEvent(new Event("change"));
    };
    pick("default-model", "acme/b");
    pick("default-thinking", "high");
    await flush();
    // Two picks in one go: only the last is sent.
    expect(saved).toEqual([{ workspace: "pi", thing: "d", model: { provider: "acme", model: "b", thinking: "high" } }]);
    expect(used).toEqual(["read again", "high"]);
    pick("default-model", "plain/c");
    await flush();
    expect(control("default-thinking").disabled).toBe(true);
    control("back").click();
    expect(document.activeElement).toBe(control("defaults"));
    expect(labels()).toContain("Session defaultsc · high");
  });

  test("a default that is not saved says so and changes no model", async () => {
    returning();
    const fetch = shell.apiFetch;
    shell.apiFetch = (path, init) => init?.method === "PATCH" ? Promise.reject(httpErr(500, "Down")) : fetch(path, init);
    shell.refreshData = () => { throw new Error("used"); };
    dispose = renderHome(host, shell);
    await flush();
    control("defaults").click();
    control("default-model").value = "acme/b";
    control("default-model").dispatchEvent(new Event("change"));
    await flush();
    expect(host.querySelector(".rh-notice").textContent).toBe("Not saved. Try again.");
  });

  test("a default that is no longer offered gives way to the first model that is", async () => {
    returning();
    replies["/api/sessions/defaults"].defaults.model = { provider: "gone", model: "x", thinking: "high" };
    dispose = renderHome(host, shell);
    await flush();
    expect(labels()).toContain("Session defaultsa · medium");
  });

  test("closing setup while leaving Home does not start another read", async () => {
    returning();
    const reads = [];
    const fetch = shell.apiFetch;
    shell.apiFetch = path => { reads.push(path); return fetch(path); };
    dispose = renderHome(host, shell);
    await flush();
    expect(mode()).toBe("returning");
    reads.length = 0;
    const closed = reload();
    dispose();
    dispose = undefined;
    await closed;
    expect(reads).toEqual([]);
  });

  test("setup dismissals share a paint, and leaving the page cancels pending owner reads", async () => {
    const frames = new Map();
    let id = 0;
    window.requestAnimationFrame = callback => { frames.set(++id, callback); return id; };
    window.cancelAnimationFrame = handle => frames.delete(handle);
    const paint = async () => {
      for (const [handle, callback] of frames) {
        frames.delete(handle);
        callback();
      }
      await flush();
    };
    const reads = [];
    const fetch = shell.apiFetch;
    shell.apiFetch = path => { reads.push(path); return fetch(path); };
    dispose = renderHome(host, shell);
    await flush();
    reads.length = 0;
    returning();
    await reload();
    await reload();
    expect(reads).toEqual([]);
    await paint();
    expect(mode()).toBe("returning");
    expect(reads.filter(path => path === "/api/models")).toHaveLength(1);

    reads.length = 0;
    await reload();
    window.dispatchEvent(new CustomEvent("pagehide"));
    await paint();
    expect(reads).toEqual([]);
  });

  test("a reload keeps the focus on its row, and leaves an unchanged page alone", async () => {
    returning();
    dispose = renderHome(host, shell);
    await flush();
    const before = control("keys");
    before.focus();
    await reload();
    expect(control("keys")).toBe(before);
    replies["/api/models"].models.pop();
    await reload();
    expect(control("keys")).not.toBe(before);
    expect(document.activeElement).toBe(control("keys"));
  });

  test("one refused endpoint clears previously shown data, even when an older request arrives later", async () => {
    returning();
    dispose = renderHome(host, shell);
    await flush();
    expect(host.textContent).toContain("Acme AI");
    let complete;
    replies["/api/providers"] = new Promise(resolve => { complete = resolve; });
    // Let the first refresh reach the pending read, rather than coalescing both closes.
    await reload();
    replies["/api/providers"] = httpErr(403, "Forbidden");
    await reload();
    complete({ defaultThinking: "high" });
    await flush();
    expect(mode()).toBe("refused");
    expect(host.textContent).not.toContain("Acme AI");
  });

  test("models that cannot be read are not taken for none: it says so and tries again", async () => {
    returning();
    const models = replies["/api/models"];
    replies["/api/models"] = httpErr(503, "Unavailable");
    dispose = renderHome(host, shell);
    await flush();
    expect(mode()).toBe("error");
    expect(host.textContent).toContain("Models unavailable");
    replies["/api/models"] = models;
    control("retry").click();
    await flush();
    expect(mode()).toBe("returning");
  });

  test("the rest of Home stands when names and defaults cannot be read", async () => {
    returning();
    replies["/api/providers/oauth/flows"] = httpErr(500, "Down");
    replies["/api/sessions/defaults"] = httpErr(500, "Down");
    dispose = renderHome(host, shell);
    await flush();
    expect(labels()).toEqual(["acme2 models", "plain1 model", "Session defaultsa · medium", "Add provider"]);
    control("defaults").click();
    expect(control("default-model").disabled).toBe(true);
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
    const forbiddenBrand = ['Build your Pi"', "Pi Roam", "pi-roam", "~/.pi/p4", "Radius", "node-bundle"];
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
