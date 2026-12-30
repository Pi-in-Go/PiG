import { beforeEach, describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { createAuthProvidersApi, groupServerModels } from "./api_client.ts";
import { LOGIN_IMPORT_CONTRACT, renderImportLoginsCard } from "./login_import.ts";
import { renderModelPicker } from "./model_picker.ts";
import { createPreferenceViewsRegistry, renderPreferencesPanel } from "./preferences.ts";
import {
  MODELS_SEARCH_FROM,
  createProviderStatusLine,
  renderModelProviderSettings,
  renderProvidersSuitePanel,
} from "./provider_settings.ts";
import { filtered, groupedModels, listedProviders, modelOffer, rankedModels, searchWords } from "./search.ts";
import { renderMySignInsPanel, renderSignInForm, repeats } from "./sign_in_form.ts";
import { renderSignInMake } from "./sign_in_make.ts";
import { ensureStylesheet, isAuthRefusal, safeExternalUrl } from "./types.ts";

function flush() {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

function httpErr(status, message) {
  const err = new Error(message);
  err.status = status;
  return err;
}

const SAMPLE_MODELS = [
  {
    provider: "prov-anthropic",
    name: "Personal Anthropic",
    providerName: "Anthropic",
    models: [
      { model: "claude-sonnet-4", name: "Claude Sonnet 4", reasoning: true },
      { model: "claude-haiku-4", name: "Claude Haiku 4", reasoning: false },
    ],
  },
  {
    provider: "prov-openai",
    name: "OpenAI",
    providerName: "OpenAI",
    models: [
      { model: "gpt-5", name: "GPT-5", reasoning: true },
      { model: "gpt-4o-mini", name: "GPT-4o mini", reasoning: false },
    ],
  },
];

describe("auth_providers pure helpers & guards", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("safeExternalUrl allows http/https and blocks javascript:, data:, vbscript:, file:, and //", () => {
    expect(safeExternalUrl("https://example.com/auth?code=1")).toBe("https://example.com/auth?code=1");
    expect(safeExternalUrl("http://localhost:8080/cb")).toBe("http://localhost:8080/cb");
    expect(safeExternalUrl("javascript:alert(1)")).toBeUndefined();
    expect(safeExternalUrl("JAVASCRIPT:alert(1)")).toBeUndefined();
    expect(safeExternalUrl("data:text/html,hi")).toBeUndefined();
    expect(safeExternalUrl("vbscript:msgbox(1)")).toBeUndefined();
    expect(safeExternalUrl("file:///etc/passwd")).toBeUndefined();
    expect(safeExternalUrl("//evil.example/path")).toBeUndefined();
    expect(safeExternalUrl("https://example.com/\nfoo")).toBeUndefined();
    expect(safeExternalUrl("")).toBeUndefined();
  });

  test("isAuthRefusal detects 401 and 403 errors", () => {
    expect(isAuthRefusal(httpErr(401, "unauthorized"))).toBe(true);
    expect(isAuthRefusal(httpErr(403, "forbidden"))).toBe(true);
    expect(isAuthRefusal(new Error("Owner only endpoint"))).toBe(true);
    expect(isAuthRefusal(httpErr(500, "internal error"))).toBe(false);
  });

  test("ensureStylesheet deduplicates plugin stylesheet links and blocks unsafe hrefs", () => {
    const shell = createMockShell();
    ensureStylesheet(shell);
    ensureStylesheet(shell);
    const links = document.head.querySelectorAll("link");
    expect(links.length).toBe(1);
    expect(links[0].getAttribute("data-pig-roam-plugin-css")).toBe("@pig-roam/gui-auth-providers");
    expect(links[0].href).toBe("/plugins/@pig-roam/gui-auth-providers/assets/styles.css");

    for (const badHref of ["/\\evil.example/styles.css", "//evil.example/styles.css", "vbscript:alert(1)", "/plugins/\nstyles.css"]) {
      createTestDOM();
      ensureStylesheet(createMockShell({ pluginAssetUrl: () => badHref }));
      expect(document.head.querySelectorAll("link").length).toBe(0);
    }
  });

  test("repeats matches identical opening clauses", () => {
    expect(repeats("Enter the code. More details here", "Enter the code: paste below")).toBe(true);
    expect(repeats("Open browser", "Paste API key")).toBe(false);
  });

  test("web.ts registers only inspector slot views (orders 52-56) and never forbidden slots", () => {
    const src = readFileSync(join(import.meta.dir, "web.ts"), "utf8");
    const slotMatches = [...src.matchAll(/slot:\s*"([^"]+)"/g)].map((m) => m[1]);
    expect(slotMatches.length).toBeGreaterThanOrEqual(4);
    for (const s of slotMatches) {
      expect(s).toBe("inspector");
    }
    for (const bad of ["layout", "chrome", "home", "sidebar", "transcript", "composer", "main", "settings"]) {
      expect(src.includes(`slot: "${bad}"`)).toBe(false);
    }
    const orderMatches = [...src.matchAll(/order:\s*(\d+)/g)].map((m) => Number(m[1]));
    for (const o of orderMatches) {
      expect(o).toBeGreaterThanOrEqual(52);
      expect(o).toBeLessThanOrEqual(56);
    }
    expect(src).toContain('host.registerShortcutHelp(\n        "Auth & Providers",\n        "Esc",');
  });
});

describe("sign-in form & sign-in make", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("renders method choice, numbered auth_url/device_code, secret toggle, and blocks unsafe URLs", () => {
    const host = document.createElement("div");
    let started = null;
    let answered = null;
    let copied = null;
    let cancelled = null;

    const ctrl = renderSignInForm(host, {
      flow: "anthropic",
      name: "Anthropic",
      flows: [
        {
          flow: "anthropic",
          methods: [
            { method: "oauth", label: "Subscription" },
            { method: "api-key", label: "API key" },
          ],
        },
      ],
      attempt: {
        attempt: "att-1",
        flow: "anthropic",
        method: "oauth",
        status: "working",
        notices: [
          { type: "auth_url", url: "https://auth.example.com/login", instructions: "Sign in in browser." },
          { type: "device_code", userCode: "ABCD-1234", verificationUri: "javascript:alert(1)" },
          { type: "info", message: "More info", links: [{ url: "//evil.example/x", label: "Evil" }] },
        ],
        prompt: { prompt: "p-1", type: "secret", message: "Enter API key", placeholder: "sk-..." },
      },
      onStart: (_flow, method) => {
        started = method;
      },
      onAnswer: (prompt, value) => {
        answered = { prompt, value };
      },
      onCopy: (val) => {
        copied = val;
      },
      onCancel: (id) => {
        cancelled = id;
      },
    });

    const openLink = host.querySelector("[data-providers-open]");
    expect(openLink).not.toBeNull();
    expect(openLink.href).toBe("https://auth.example.com/login");

    // Unsafe device verification link must be blocked (not rendered as an anchor href)
    const verify = host.querySelector("[data-providers-verify]");
    expect(verify.getAttribute("data-providers-verify")).toBe("blocked");
    expect(verify.tagName).not.toBe("A");

    // Copy button copies device code
    const copyBtn = host.querySelector("button[aria-label='Copy']");
    copyBtn.click();
    expect(copied).toBe("ABCD-1234");
    expect(copyBtn.textContent).toBe("Copied");

    // Secret field starts masked and disabled submit when blank
    const input = host.querySelector("[data-providers-prompt='secret']");
    const submit = host.querySelector("[data-providers-submit]");
    expect(input.type).toBe("password");
    expect(submit.disabled).toBe(true);

    // Show/Hide toggles input type
    const showBtn = host.querySelector("[data-providers-show]");
    showBtn.click();
    expect(input.type).toBe("text");
    showBtn.click();
    expect(input.type).toBe("password");

    // Typing enables submit and submits value
    input.value = "secret-value";
    input.dispatchEvent(new Event("input"));
    expect(submit.disabled).toBe(false);
    host.querySelector("form").dispatchEvent(new Event("submit", { cancelable: true }));
    expect(answered).toEqual({ prompt: "p-1", value: "secret-value" });

    // Switching method calls onStart
    host.querySelector("[data-providers-method-item='api-key']").click();
    expect(started).toBe("api-key");

    // Disposing while working cancels attempt
    ctrl.dispose();
    expect(cancelled).toBe("att-1");
  });

  test("secret prompt shows validation error if submitted blank", () => {
    const host = document.createElement("div");
    let called = false;
    renderSignInForm(host, {
      flow: "openai",
      name: "OpenAI",
      flows: [{ flow: "openai", methods: [{ method: "key", label: "Key" }] }],
      attempt: {
        attempt: "att-2",
        flow: "openai",
        method: "key",
        status: "working",
        notices: [],
        prompt: { prompt: "p-sec", type: "secret", message: "API key" },
      },
      onAnswer: () => {
        called = true;
      },
    });
    host.querySelector("form").dispatchEvent(new Event("submit", { cancelable: true }));
    expect(called).toBe(false);
    const err = host.querySelector("[data-providers-prompt-error]");
    expect(err.hidden).toBe(false);
    expect(err.textContent).toContain("Enter a value");
  });

  test("renderSignInMake transitions from missing to ready when attempt finishes", () => {
    const host = document.createElement("div");
    const states = [];
    const ctrl = renderSignInMake(host, {
      flow: "anthropic",
      providerName: "Anthropic",
      flows: [{ flow: "anthropic", methods: [{ method: "oauth", label: "OAuth" }] }],
      attempt: null,
      onState: (s) => states.push(s),
    });
    expect(states[0]).toEqual({ kind: "missing", line: "Finish signing in first." });
    ctrl.update({
      attempt: {
        attempt: "att-done",
        flow: "anthropic",
        method: "oauth",
        status: "done",
        notices: [],
        prompt: null,
      },
    });
    expect(states[states.length - 1]).toEqual({ kind: "ready", input: { attempt: "att-done" } });
    ctrl.dispose();
  });

  test("renderMySignInsPanel fails closed on 401 and clears rows", async () => {
    const host = document.createElement("div");
    const shell = createMockShell({
      apiFetch: async () => {
        throw httpErr(401, "authentication required");
      },
    });
    renderMySignInsPanel(host, createAuthProvidersApi(shell));
    await flush();
    expect(host.querySelector("[data-auth-denied]")).not.toBeNull();
    expect(host.querySelectorAll("[data-sign-in-id]").length).toBe(0);
  });

  test("renderMySignInsPanel lists and revokes sign-ins", async () => {
    const host = document.createElement("div");
    const calls = [];
    const shell = createMockShell({
      apiFetch: async (path, opts) => {
        calls.push({ path, method: opts?.method || "GET" });
        if (opts?.method === "DELETE") return { ok: true, revoked: true };
        return {
          ownSignIn: "s-1",
          rows: [
            { id: "s-1", provider: "passkey", label: "MacBook", kind: "browser", created: 1, lastUsed: 2 },
            { id: "s-2", provider: "token", label: "CLI", kind: "device", created: 1, lastUsed: 2 },
          ],
          moreAfter: false,
        };
      },
    });
    renderMySignInsPanel(host, createAuthProvidersApi(shell));
    await flush();
    expect(host.querySelectorAll("[data-sign-in-id]").length).toBe(2);
    expect(host.querySelector("[data-sign-in-revoke='s-1']")).toBeNull();
    host.querySelector("[data-sign-in-revoke='s-2']").click();
    await flush();
    expect(calls.some((c) => c.method === "DELETE")).toBe(false);
    document.querySelector("[data-sign-in-revoke-confirm='s-2']").closest("form").dispatchEvent(new Event("submit"));
    await flush();
    expect(calls.some((c) => c.method === "DELETE" && c.path === "/api/me/sign-ins/s-2")).toBe(true);
    expect(host.querySelectorAll("[data-sign-in-id]").length).toBe(1);
  });
});

describe("login import card", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("exports upstream contract token", () => {
    expect(LOGIN_IMPORT_CONTRACT).toEqual({ plugin: "pi.login-import", component: "import-logins" });
  });

  test("non-owner sees denied notice immediately", () => {
    const host = document.createElement("div");
    const api = createAuthProvidersApi(createMockShell());
    renderImportLoginsCard(host, { api, isOwner: false });
    expect(host.querySelector("[data-login-import-denied]")).not.toBeNull();
  });

  test("scans logins, toggles checkboxes, disables import when none selected, and imports picked rows", async () => {
    const host = document.createElement("div");
    let importedRows = null;
    const shell = createMockShell({
      apiFetch: async (path) => {
        if (path === "/api/login-import/sources") {
          return {
            sources: [
              {
                row: "r-ant",
                providerType: "anthropic",
                configured: true,
                redacted: "***",
                sources: [{ kind: "env", variable: "ANTHROPIC_API_KEY" }],
              },
              {
                row: "r-oai",
                providerType: "openai",
                configured: true,
                redacted: "***",
                sources: [{ kind: "auth_json" }],
              },
            ],
            count: 2,
            agentDirConfigured: true,
            homeSandboxed: false,
          };
        }
        return {
          plugin: "shell-env",
          platform: "darwin",
          shell: "zsh",
          readKind: "login",
          homeSandboxed: false,
          variables: { ANTHROPIC_API_KEY: true },
          readTimeoutMs: 2000,
          settleDurationMs: 500,
        };
      },
    });
    renderImportLoginsCard(host, {
      api: createAuthProvidersApi(shell),
      onImportRows: async (rows) => {
        importedRows = rows;
        return { made: rows.length, gone: false };
      },
    });

    host.querySelector("[data-login-import-look]").click();
    await flush();
    expect(host.querySelectorAll("[data-login-import-row]").length).toBe(2);

    const cbAnt = host.querySelector("[data-login-import-check='r-ant']");
    const cbOai = host.querySelector("[data-login-import-check='r-oai']");
    expect(cbAnt.checked).toBe(true);
    expect(cbOai.checked).toBe(true);

    // Uncheck both -> Import disabled
    cbAnt.checked = false;
    cbAnt.dispatchEvent(new Event("change"));
    host.querySelector("[data-login-import-check='r-oai']").checked = false;
    host.querySelector("[data-login-import-check='r-oai']").dispatchEvent(new Event("change"));
    expect(host.querySelector("[data-login-import-go]").disabled).toBe(true);

    // Re-check anthropic only -> Import sends ["r-ant"]
    const cbAntAgain = host.querySelector("[data-login-import-check='r-ant']");
    cbAntAgain.checked = true;
    cbAntAgain.dispatchEvent(new Event("change"));
    expect(host.querySelector("[data-login-import-go]").disabled).toBe(false);
    host.querySelector("[data-login-import-go]").click();
    await flush();
    expect(importedRows).toEqual(["r-ant"]);
    expect(host.querySelector("[data-login-import-done]").textContent).toBe("1 login imported.");
  });

  test("renders read-only discovery without fabricating import success when onImportRows is omitted", async () => {
    const host = document.createElement("div");
    const shell = createMockShell({
      apiFetch: async (path) => {
        if (path === "/api/login-import/sources") {
          return {
            sources: [{ providerType: "anthropic", row: "r-ant", redacted: "sk-ant-...", sources: [{ kind: "auth_json" }] }],
            count: 1,
          };
        }
        return {};
      },
    });
    renderImportLoginsCard(host, { api: createAuthProvidersApi(shell) });
    host.querySelector("[data-login-import-look]").click();
    await flush();
    expect(host.querySelectorAll("[data-login-import-row]").length).toBe(1);
    expect(host.querySelector("[data-login-import-go]")).toBeNull();
    expect(host.querySelector("[data-login-import-done]")).toBeNull();
    expect(host.querySelector("[data-login-import-readonly]")).not.toBeNull();
  });

  test("fails closed on 403 from /api/login-import/sources", async () => {
    const host = document.createElement("div");
    const shell = createMockShell({
      apiFetch: async () => {
        throw httpErr(403, "owner only");
      },
    });
    renderImportLoginsCard(host, { api: createAuthProvidersApi(shell) });
    host.querySelector("[data-login-import-look]").click();
    await flush();
    expect(host.querySelector("[data-login-import-denied]")).not.toBeNull();
    expect(host.querySelectorAll("[data-login-import-row]").length).toBe(0);
  });
});

describe("model picker, search, provider settings & preferences", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("search filtering, grouping, and ranking match upstream semantics", () => {
    expect(searchWords("Claude-Opus 4.1")).toEqual(["claude", "opus", "4", "1"]);
    expect(filtered(SAMPLE_MODELS, "sonnet").length).toBe(1);
    const listed = listedProviders(SAMPLE_MODELS);
    const grouped = groupedModels(listed, new Map(), "prov-openai");
    expect(grouped[0].provider).toBe("prov-openai");
    const ranked = rankedModels(grouped, searchWords("gpt"));
    expect(ranked[0].info.model).toBe("gpt-4o-mini");
    expect(modelOffer(SAMPLE_MODELS, { provider: "prov-openai", model: "missing", thinking: "low" })).toBe("gone");
    expect(groupServerModels([{ id: "m1", provider: "anthropic", model: "claude", thinking: true }])[0].name).toBe(
      "Anthropic",
    );
  });

  test("interactive model picker filters, picks model, picks thinking level, and handles No model", () => {
    const host = document.createElement("div");
    let current = { provider: "prov-anthropic", model: "claude-sonnet-4", thinking: "medium" };
    const changes = [];
    const ctrl = renderModelPicker(host, {
      models: SAMPLE_MODELS,
      value: current,
      onChange: (next) => {
        current = next;
        changes.push(next);
        ctrl.update({ value: next });
      },
      onNone: () => {
        current = null;
        changes.push(null);
        ctrl.update({ value: null });
      },
    });

    // Open dropdown & search "gpt-5"
    host.querySelector("[data-providers-model-trigger]").click();
    const search = host.querySelector("[data-providers-search]");
    search.value = "gpt 5";
    search.dispatchEvent(new Event("input"));
    const items = host.querySelectorAll("[data-providers-model]");
    expect(items.length).toBe(1);
    items[0].click();
    expect(current).toEqual({ provider: "prov-openai", model: "gpt-5", thinking: "medium" });

    // Thinking level change keeps model
    const levelSelect = host.querySelector("[data-providers-thinking]");
    levelSelect.value = "high";
    levelSelect.dispatchEvent(new Event("change"));
    expect(current).toEqual({ provider: "prov-openai", model: "gpt-5", thinking: "high" });

    // Choose No model
    host.querySelector("[data-providers-model-trigger]").click();
    host.querySelector("[data-providers-no-model]").click();
    expect(current).toBeNull();
    ctrl.dispose();
  });

  test("provider status line and settings sheet search threshold (>= 12 models)", () => {
    const line = createProviderStatusLine(
      { status: "signedIn", method: "apiKey", providerName: "OpenAI", models: [] },
      { kind: "env", variable: "OPENAI_API_KEY", followed: false },
    );
    expect(line.getAttribute("data-providers-followed")).toBe("false");
    expect(line.textContent).toContain("changes aren't picked up until PiG Roam restarts");

    const host = document.createElement("div");
    const manyModels = Array.from({ length: MODELS_SEARCH_FROM }, (_, i) => ({
      model: `m-${i}`,
      name: `Model ${i}`,
      reasoning: false,
    }));
    renderModelProviderSettings(host, {
      flow: "openai",
      info: { status: "signedIn", method: "oauth", providerName: "OpenAI", models: manyModels },
      source: { kind: "vault" },
      readOnly: true,
    });
    expect(host.querySelector("[data-providers-sign-in-again]")).toBeNull();
    host.querySelector("[data-providers-models-open]").click();
    const s = host.querySelector("[data-providers-settings-search]");
    expect(s).not.toBeNull();
    s.value = "Model 11";
    s.dispatchEvent(new Event("input"));
    expect(host.querySelectorAll("[data-providers-model]").length).toBe(1);
  });

  test("providers suite validates blank secret and fails closed on 403", async () => {
    const host = document.createElement("div");
    const shell = createMockShell({
      apiFetch: async (path) => {
        if (path === "/api/providers") {
          return { defaultModel: "claude", defaultHarness: "pig", defaultThinking: "medium", slots: [], availableModelsCount: 1 };
        }
        if (path === "/api/providers/detected") return { providers: [{ provider: "anthropic", envVar: "ANTHROPIC_API_KEY", configured: true }] };
        if (path === "/api/models") return { models: [{ id: "claude", provider: "anthropic", model: "claude", thinking: true }], count: 1, defaultModel: "claude" };
        if (path === "/api/secrets") return { secrets: [], backend: "aes-256-gcm", count: 0 };
        return {};
      },
    });
    renderProvidersSuitePanel(host, createAuthProvidersApi(shell));
    await flush();
    host.querySelector("form").dispatchEvent(new Event("submit", { cancelable: true }));
    expect(host.querySelector("[data-secret-error]").textContent).toContain("required");

    const deniedHost = document.createElement("div");
    const deniedShell = createMockShell({
      apiFetch: async () => {
        throw httpErr(403, "forbidden");
      },
    });
    renderProvidersSuitePanel(deniedHost, createAuthProvidersApi(deniedShell));
    await flush();
    expect(deniedHost.querySelector("[data-providers-denied]")).not.toBeNull();
  });

  test("preferences registry deduplicates by name and panel saves & handles errors", async () => {
    const reg = createPreferenceViewsRegistry();
    reg.register({ preference: { name: "theme", version: 1 }, viewId: "v1" });
    reg.register({ preference: { name: "theme", version: 1 }, viewId: "v2" });
    expect(reg.compose().length).toBe(1);
    expect(reg.compose()[0].viewId).toBe("v1");

    const host = document.createElement("div");
    let failSave = false;
    const shell = createMockShell({
      apiFetch: async (path, opts) => {
        if (path === "/api/preferences/views") {
          return { plugin: "preferences", version: 1, keyPattern: "^[a-z]+$", defaults: {}, views: [] };
        }
        if (opts?.method === "PUT") {
          if (failSave) throw new Error("disk full");
          const body = JSON.parse(opts.body);
          return {
            version: 1,
            theme: body.theme || "dark",
            density: body.density || "comfortable",
            locale: body.locale || "en",
            notifications: body.notifications || { desktop: false, sound: false, onComplete: true, onApproval: true, onError: true },
          };
        }
        return {
          version: 1,
          theme: "dark",
          density: "comfortable",
          locale: "en",
          notifications: { desktop: false, sound: false, onComplete: true, onApproval: true, onError: true },
        };
      },
    });
    renderPreferencesPanel(host, createAuthProvidersApi(shell), reg);
    await flush();

    const themeSel = host.querySelector("[data-pref-theme]");
    themeSel.value = "light";
    themeSel.dispatchEvent(new Event("change"));
    await flush();
    expect(host.querySelector("[data-preferences-saved]")).not.toBeNull();
    expect([...themeSel.children].map((o) => o.textContent)).toEqual(["System", "Light", "Dark"]);

    // The page's own save also applies the choice, so it is the one used.
    const patches = [];
    const live = document.createElement("div");
    renderPreferencesPanel(live, createAuthProvidersApi({ ...shell, updatePreferences: async (patch) => { patches.push(patch.theme); return { version: 1, theme: patch.theme, density: "compact", locale: "en" }; } }), reg);
    await flush();
    const select = live.querySelector("[data-pref-theme]");
    select.value = "light";
    select.dispatchEvent(new Event("change"));
    await flush();
    expect(patches).toEqual(["light"]);

    failSave = true;
    const densSel = host.querySelector("[data-pref-density]");
    densSel.value = "compact";
    densSel.dispatchEvent(new Event("change"));
    await flush();
    expect(host.querySelector("[data-preferences-error]").textContent).toContain("Couldn't save");
  });
});

describe("live provider OAuth bridge", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("executes GitHub Copilot device-code flow, polls, answers prompt, and transitions to signedIn", async () => {
    const host = document.createElement("div");
    let copilotSignedIn = false;
    let pollCount = 0;
    const calls = [];
    let answeredPayload = null;

    const shell = createMockShell({
      apiFetch: async (path, opts) => {
        const method = opts?.method || "GET";
        calls.push({ method, path, body: opts?.body ? JSON.parse(opts.body) : undefined });

        if (path === "/api/providers") {
          return { defaultModel: "", defaultHarness: "pig", defaultThinking: "medium", slots: [], availableModelsCount: 0 };
        }
        if (path === "/api/providers/detected") return { providers: [] };
        if (path === "/api/models") return { models: [], count: 0, defaultModel: "" };
        if (path === "/api/secrets") return { secrets: [], backend: "aes-256-gcm", count: 0 };
        if (path === "/api/providers/oauth/flows") {
          return {
            providers: [
              {
                id: "github-copilot",
                name: "GitHub Copilot",
                methods: [
                  { method: "oauth", label: "GitHub Copilot" },
                  { method: "apiKey", label: "GitHub Copilot token" },
                ],
                signedIn: copilotSignedIn,
                source: copilotSignedIn ? "vault" : "none",
              },
              {
                id: "anthropic",
                name: "Anthropic",
                methods: [
                  { method: "oauth", label: "Anthropic (Claude Pro/Max)" },
                  { method: "apiKey", label: "Anthropic API key" },
                ],
                signedIn: false,
                source: "none",
              },
              {
                id: "openai",
                name: "OpenAI",
                methods: [
                  { method: "oauth", label: "Sign in with ChatGPT" },
                  { method: "apiKey", label: "OpenAI API key" },
                ],
                signedIn: false,
                source: "none",
              },
              {
                id: "openrouter",
                name: "OpenRouter",
                methods: [
                  { method: "oauth", label: "Sign in with OpenRouter" },
                  { method: "apiKey", label: "OpenRouter API key" },
                ],
                signedIn: false,
                source: "none",
              },
            ],
          };
        }
        if (path === "/api/providers/oauth/start" && method === "POST") {
          return {
            attempt: "att-copilot-1",
            flow: "github-copilot",
            method: "oauth",
            status: "working",
            notices: [
              {
                type: "device_code",
                userCode: "WDJB-MJHT",
                verificationUri: "https://github.com/login/device",
              },
            ],
            prompt: null,
          };
        }
        if (path === "/api/providers/oauth/attempts/att-copilot-1" && method === "GET") {
          pollCount += 1;
          if (!answeredPayload) {
            return {
              attempt: "att-copilot-1",
              flow: "github-copilot",
              method: "oauth",
              status: "working",
              notices: [
                {
                  type: "device_code",
                  userCode: "WDJB-MJHT",
                  verificationUri: "https://github.com/login/device",
                },
              ],
              prompt: {
                prompt: "prompt-ghe-1",
                type: "text",
                message: "Your GitHub Enterprise address. Leave it empty for github.com.",
                placeholder: "company.ghe.com",
              },
            };
          }
          copilotSignedIn = true;
          return {
            attempt: "att-copilot-1",
            flow: "github-copilot",
            method: "oauth",
            status: "done",
            notices: [
              {
                type: "device_code",
                userCode: "WDJB-MJHT",
                verificationUri: "https://github.com/login/device",
              },
            ],
            prompt: null,
          };
        }
        if (path === "/api/providers/oauth/attempts/att-copilot-1/answer" && method === "POST") {
          answeredPayload = JSON.parse(opts.body);
          return {
            attempt: "att-copilot-1",
            flow: "github-copilot",
            method: "oauth",
            status: "working",
            notices: [
              {
                type: "device_code",
                userCode: "WDJB-MJHT",
                verificationUri: "https://github.com/login/device",
              },
              { type: "progress", message: "Turning on your models…" },
            ],
            prompt: null,
          };
        }
        return {};
      },
    });

    const dispose = renderProvidersSuitePanel(host, createAuthProvidersApi(shell), { pollIntervalMs: 5 });
    await flush();

    // Renders "Add Provider / Sign In" with GitHub Copilot, Anthropic, OpenAI, OpenRouter.
    expect(host.querySelector("[data-oauth-providers]")).not.toBeNull();
    expect(host.querySelector("[data-oauth-provider='github-copilot']")).not.toBeNull();
    expect(host.querySelector("[data-oauth-provider='anthropic']")).not.toBeNull();
    expect(host.querySelector("[data-oauth-provider='openai']")).not.toBeNull();
    expect(host.querySelector("[data-oauth-provider='openrouter']")).not.toBeNull();
    expect(host.querySelector("[data-oauth-provider='github-copilot']").getAttribute("data-oauth-status")).toBe("none");

    // Click GitHub Copilot OAuth button -> POST /api/providers/oauth/start.
    const copilotRow = host.querySelector("[data-oauth-provider='github-copilot']");
    copilotRow.querySelector("[data-oauth-method='oauth']").click();
    await flush();

    expect(calls.some((c) => c.method === "POST" && c.path === "/api/providers/oauth/start")).toBe(true);
    const sheet = host.querySelector("[data-oauth-active-sheet='github-copilot']");
    expect(sheet).not.toBeNull();
    const codeEl = sheet.querySelector("[data-providers-device-code]");
    expect(codeEl).not.toBeNull();
    expect(codeEl.textContent).toBe("WDJB-MJHT");

    const verifyAnchor = sheet.querySelector("[data-providers-verify]");
    expect(verifyAnchor).not.toBeNull();
    expect(verifyAnchor.tagName).toBe("A");
    expect(verifyAnchor.href).toBe("https://github.com/login/device");

    const copyBtn = sheet.querySelector("button[aria-label='Copy']");
    expect(copyBtn).not.toBeNull();
    copyBtn.click();
    expect(copyBtn.textContent).toBe("Copied");

    // Wait for poll to surface the GHE domain prompt.
    await new Promise((r) => setTimeout(r, 20));
    expect(pollCount).toBeGreaterThanOrEqual(1);
    const promptInput = sheet.querySelector("[data-providers-prompt='text']");
    expect(promptInput).not.toBeNull();
    promptInput.value = "";
    sheet.querySelector("form").dispatchEvent(new Event("submit", { cancelable: true }));
    await flush();

    expect(answeredPayload).toEqual({ prompt: "prompt-ghe-1", value: "" });

    // Wait for poll to transition to status === "done" and refresh flows.
    await new Promise((r) => setTimeout(r, 25));
    expect(sheet.querySelector("[data-providers-done]")).not.toBeNull();
    const row = host.querySelector("[data-oauth-provider='github-copilot']");
    expect(row.getAttribute("data-oauth-status")).toBe("signedIn");
    expect(row.getAttribute("data-oauth-source")).toBe("vault");
    dispose();
  });

  test("cancels active OAuth attempt via DELETE and cleans up sheet", async () => {
    const host = document.createElement("div");
    const calls = [];
    const shell = createMockShell({
      apiFetch: async (path, opts) => {
        const method = opts?.method || "GET";
        calls.push({ method, path });
        if (path === "/api/providers") {
          return { defaultModel: "", defaultHarness: "pig", defaultThinking: "medium", slots: [], availableModelsCount: 0 };
        }
        if (path === "/api/providers/detected") return { providers: [] };
        if (path === "/api/models") return { models: [], count: 0, defaultModel: "" };
        if (path === "/api/secrets") return { secrets: [], backend: "aes-256-gcm", count: 0 };
        if (path === "/api/providers/oauth/flows") {
          return {
            providers: [
              {
                id: "github-copilot",
                name: "GitHub Copilot",
                methods: [{ method: "oauth", label: "GitHub Copilot" }],
                signedIn: false,
                source: "none",
              },
            ],
          };
        }
        if (path === "/api/providers/oauth/start" && method === "POST") {
          return {
            attempt: "att-cancel-1",
            flow: "github-copilot",
            method: "oauth",
            status: "working",
            notices: [{ type: "device_code", userCode: "XXXX-YYYY", verificationUri: "https://github.com/login/device" }],
            prompt: null,
          };
        }
        if (path === "/api/providers/oauth/attempts/att-cancel-1" && method === "DELETE") {
          return { ok: true, cancelled: true, attempt: "att-cancel-1", status: "ended" };
        }
        return {
          attempt: "att-cancel-1",
          flow: "github-copilot",
          method: "oauth",
          status: "working",
          notices: [],
          prompt: null,
        };
      },
    });

    const dispose = renderProvidersSuitePanel(host, createAuthProvidersApi(shell), { pollIntervalMs: 100 });
    await flush();

    host.querySelector("[data-oauth-start='github-copilot']").click();
    await flush();
    expect(host.querySelector("[data-oauth-active-sheet='github-copilot']")).not.toBeNull();

    const cancelBtn = host.querySelector("[data-providers-cancel]");
    expect(cancelBtn).not.toBeNull();
    cancelBtn.click();
    await flush();

    expect(calls.some((c) => c.method === "DELETE" && c.path === "/api/providers/oauth/attempts/att-cancel-1")).toBe(true);
    expect(host.querySelector("[data-oauth-active-sheet='github-copilot']")).toBeNull();
    dispose();
  });

  test("fails closed on 401 during OAuth polling", async () => {
    const host = document.createElement("div");
    const shell = createMockShell({
      apiFetch: async (path, opts) => {
        if (path === "/api/providers") {
          return { defaultModel: "", defaultHarness: "pig", defaultThinking: "medium", slots: [], availableModelsCount: 0 };
        }
        if (path === "/api/providers/detected") return { providers: [] };
        if (path === "/api/models") return { models: [], count: 0, defaultModel: "" };
        if (path === "/api/secrets") return { secrets: [], backend: "aes-256-gcm", count: 0 };
        if (path === "/api/providers/oauth/flows") {
          return {
            providers: [
              {
                id: "github-copilot",
                name: "GitHub Copilot",
                methods: [{ method: "oauth", label: "GitHub Copilot" }],
                signedIn: false,
                source: "none",
              },
            ],
          };
        }
        if (path === "/api/providers/oauth/start" && opts?.method === "POST") {
          return {
            attempt: "att-401",
            flow: "github-copilot",
            method: "oauth",
            status: "working",
            notices: [{ type: "device_code", userCode: "UNAU-TH40", verificationUri: "https://github.com/login/device" }],
            prompt: null,
          };
        }
        if (path === "/api/providers/oauth/attempts/att-401") {
          throw httpErr(401, "authentication required");
        }
        return {};
      },
    });

    const dispose = renderProvidersSuitePanel(host, createAuthProvidersApi(shell), { pollIntervalMs: 5 });
    await flush();

    host.querySelector("[data-oauth-start='github-copilot']").click();
    await flush();
    await new Promise((r) => setTimeout(r, 25));

    expect(host.querySelector("[data-providers-denied]")).not.toBeNull();
    expect(host.querySelector("[data-oauth-providers]")).toBeNull();
    expect(host.querySelector("[data-oauth-active-sheet]")).toBeNull();
    dispose();
  });

  test("initialProvider focuses and orders target row first without auto-starting OAuth mutation", async () => {
    const host = document.createElement("div");
    const calls = [];
    const shell = createMockShell({
      apiFetch: async (path, opts) => {
        const method = opts?.method || "GET";
        calls.push({ method, path, body: opts?.body || null });
        if (path === "/api/providers") {
          return { defaultModel: "", defaultHarness: "pig", defaultThinking: "medium", slots: [], availableModelsCount: 0 };
        }
        if (path === "/api/providers/detected") return { providers: [] };
        if (path === "/api/models") return { models: [], count: 0, defaultModel: "" };
        if (path === "/api/secrets") return { secrets: [], backend: "aes-256-gcm", count: 0 };
        if (path === "/api/providers/oauth/flows") {
          return {
            providers: [
              {
                id: "anthropic",
                name: "Claude",
                methods: [{ method: "oauth", label: "Claude" }],
                signedIn: false,
                source: "none",
              },
              {
                id: "github-copilot",
                name: "GitHub Copilot",
                methods: [{ method: "oauth", label: "GitHub Copilot" }],
                signedIn: false,
                source: "none",
              },
            ],
          };
        }
        if (path === "/api/providers/oauth/start" && method === "POST") {
          return {
            attempt: "att-copilot-focus",
            flow: "github-copilot",
            method: "oauth",
            status: "working",
            notices: [{ type: "device_code", userCode: "FOCU-S123", verificationUri: "https://github.com/login/device" }],
            prompt: null,
          };
        }
        return {};
      },
    });

    const dispose = renderProvidersSuitePanel(host, createAuthProvidersApi(shell), {
      initialProvider: "github-copilot",
    });
    await flush();

    // Must NOT have fired POST /api/providers/oauth/start on mount.
    expect(calls.some((c) => c.method === "POST" && c.path === "/api/providers/oauth/start")).toBe(false);
    expect(host.querySelector("[data-oauth-active-sheet]")).toBeNull();

    const rows = Array.from(host.querySelectorAll("[data-oauth-provider]"));
    expect(rows.length).toBe(2);
    expect(rows[0].getAttribute("data-oauth-provider")).toBe("github-copilot");
    expect(rows[0].getAttribute("data-gap-oauth-focused")).toBe("true");
    expect(rows[1].getAttribute("data-gap-oauth-focused")).toBeNull();

    // Clicking the focused row's sign-in button starts OAuth cleanly.
    const startBtn = rows[0].querySelector("[data-oauth-start]");
    expect(startBtn).not.toBeNull();
    startBtn.click();
    await flush();

    expect(calls.some((c) => c.method === "POST" && c.path === "/api/providers/oauth/start")).toBe(true);
    expect(host.querySelector("[data-oauth-active-sheet='github-copilot']")).not.toBeNull();
    dispose();
  });

  // Upstream's "New in Global" lists the kinds by name, and a provider opens on a step of its own.
  test("lists providers by name under those that give models, one of them from models.json", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const flow = (id, name, signedIn = false) => ({ id, name, methods: [{ method: "apiKey", label: `${name} key` }], signedIn, source: signedIn ? "vault" : "none" });
    const api = {
      getProvidersConfig: async () => ({ defaultModel: "", defaultThinking: "", defaultHarness: "", slots: {} }),
      fetchDetectedProviders: async () => [],
      fetchModels: async () => ({ models: [{ id: "local/one", provider: "local", model: "one" }, { id: "groq/two", provider: "groq", model: "two" }] }),
      listSecrets: async () => ({ secrets: [] }),
      fetchOAuthFlows: async () => ({ providers: [flow("xai", "xAI"), flow("groq", "Groq", true), flow("anthropic", "Anthropic")] }),
    };
    const dispose = renderProvidersSuitePanel(host, api);
    await flush();
    const rows = () => host.querySelectorAll("[data-oauth-provider]");
    expect(rows().map((row) => row.getAttribute("data-oauth-provider"))).toEqual(["groq", "local", "anthropic", "xai"]);
    expect(rows().map((row) => row.hidden)).toEqual([false, false, false, false]);

    host.querySelector("[data-oauth-choose='local']").click();
    expect(rows().map((row) => row.hidden)).toEqual([true, false, true, true]);
    expect(host.querySelector("[data-providers-models-of='local']").textContent).toBe("one");
    expect(document.activeElement).toBe(rows()[1].querySelector("[data-providers-back]"));
    expect(host.querySelector("[data-providers-advanced]").hidden).toBe(true);

    rows()[1].querySelector("[data-providers-back]").click();
    expect(document.activeElement).toBe(host.querySelector("[data-oauth-choose='local']"));
    expect(rows().some((row) => row.hidden)).toBe(false);
    expect(host.querySelector("[data-providers-advanced]").hidden).toBe(false);
    dispose();
  });

  test("searches provider names by folded word prefixes and keeps the filter on Back", async () => {
    const dialog = document.createElement("section");
    dialog.setAttribute("role", "dialog");
    const close = document.createElement("button");
    const host = document.createElement("div");
    dialog.append(close, host);
    document.body.append(dialog);
    close.focus();
    const dispose = renderProvidersSuitePanel(host, {
      getProvidersConfig: async () => ({ defaultModel: "" }),
      fetchDetectedProviders: async () => [],
      fetchModels: async () => ({ models: [{ id: "local/x", provider: "local", model: "x" }] }),
      listSecrets: async () => ({ secrets: [] }),
      fetchOAuthFlows: async () => ({ providers: [
        { id: "openai", name: "OpenAI", methods: [], signedIn: false },
        { id: "openai-codex", name: "OpenAI Codex", methods: [], signedIn: false },
      ] }),
    });
    await flush();
    const search = host.querySelector('input[aria-label="Search"]');
    expect(search).not.toBeNull();
    expect(document.activeElement).toBe(search);
    const filter = text => {
      search.value = text;
      search.dispatchEvent(new Event("input"));
      return host.querySelectorAll("[data-oauth-provider]").filter(row => !row.hidden).map(row => row.getAttribute("data-oauth-provider"));
    };
    expect(filter("dex")).toEqual([]);
    expect(host.querySelector("[role='status']").textContent).toBe("Nothing to add here.");
    expect(filter("CÓD op")).toEqual(["openai-codex"]);
    const row = host.querySelector("[data-oauth-provider='openai-codex']");
    row.querySelector("[data-oauth-choose]").click();
    expect(search.hidden).toBe(true);
    row.querySelector("[data-providers-back]").click();
    expect(search.hidden).toBe(false);
    expect(search.value).toBe("CÓD op");
    expect(host.querySelector("[data-oauth-provider='local']").hidden).toBe(true);
    expect(filter("LOC")).toEqual(["local"]);
    expect(filter("")).toEqual(["local", "openai", "openai-codex"]);
    dispose();
  });

  test("shows available models even when the built-in flow has no sign-in", async () => {
    const host = document.createElement("div");
    const dispose = renderProvidersSuitePanel(host, {
      getProvidersConfig: async () => ({ defaultModel: "" }),
      fetchDetectedProviders: async () => [],
      fetchModels: async () => ({ models: [{ id: "groq/local", provider: "groq", model: "local" }] }),
      listSecrets: async () => ({ secrets: [] }),
      fetchOAuthFlows: async () => ({ providers: ["Anthropic", "Groq"].map((name) => ({
        id: name.toLowerCase(), name, methods: [{ method: "apiKey", label: `${name} key` }], signedIn: false, source: "none",
      })) }),
    });
    await flush();
    const rows = host.querySelectorAll("[data-oauth-provider]");
    expect(rows.map(row => row.getAttribute("data-oauth-provider"))).toEqual(["groq", "anthropic"]);
    const groq = rows[0];
    expect(groq.querySelector("[data-oauth-badge]").textContent).toBe("1 model");
    expect(groq.getAttribute("data-oauth-status")).toBe("none");
    groq.querySelector("[data-oauth-choose]").click();
    expect(groq.querySelector("[data-providers-models-of]").textContent).toBe("local");
    expect(groq.querySelector("[data-oauth-start]").textContent).toBe("Groq key");
    dispose();
  });
});
