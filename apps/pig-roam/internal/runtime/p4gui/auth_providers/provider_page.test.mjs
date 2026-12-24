// SPDX-License-Identifier: MIT
// One provider's page and the compatible endpoint (upstream providers/model-provider-settings.tsx, compatible-make.tsx).

import { beforeEach, describe, expect, test } from "bun:test";
import { createTestDOM } from "../dom_test_helper.mjs";
import { hostOf } from "./compatible_make.ts";
import { renderProvidersSuitePanel } from "./provider_settings.ts";

const flush = async () => { for (let i = 0; i < 6; i++) await new Promise((resolve) => setTimeout(resolve, 0)); };
const APIS = ["openai-completions", "openai-responses", "anthropic-messages"];
const base = {
  kept: false, signIn: true, disconnect: true, status: "signedIn", method: "apiKey", authHeader: false, headers: [], models: [],
  overrides: {}, offered: [], key: { kind: "stored" }, api: "", baseUrl: "", entry: {}, revision: "r1",
};
const endpoint = (over = {}) => ({
  ...base, id: "local", name: "Local", kind: "Compatible endpoint", compatible: true, baseUrl: "http://127.0.0.1:9999/v1",
  api: APIS[0], entry: { baseUrl: "http://127.0.0.1:9999/v1", api: APIS[0] }, ...over,
});

async function suite({ setups = [endpoint()], initialProvider = "local", answer, flows = [], ...extra } = {}) {
  createTestDOM();
  const host = document.createElement("div");
  document.body.appendChild(host);
  const sent = [];
  let here = setups;
  const api = {
    getProvidersConfig: async () => ({ defaultModel: "", defaultHarness: "", defaultThinking: "medium", slots: [] }),
    fetchDetectedProviders: async () => [],
    fetchModels: async () => ({ models: [], count: 0, defaultModel: "" }),
    listSecrets: async () => ({ secrets: [], backend: "", count: 0 }),
    fetchOAuthFlows: async () => ({ providers: flows }),
    fetchLoginImportSources: async () => ({ sources: [] }),
    fetchShellEnvStatus: async () => ({}),
    fetchProviderSetups: async () => ({ providers: here, apis: APIS }),
    fetchProviderValues: async () => ({ key: "$MY_KEY", headers: { "X-Org": "$ORG" } }),
    changeProvider: async (change, body) => {
      sent.push([change, body]);
      const next = answer ? await answer(change, body) : { ...here[0], revision: "r2" };
      here = next ? [next] : [];
      return next;
    },
    ...extra,
  };
  const dispose = renderProvidersSuitePanel(host, api, { initialProvider });
  await flush();
  const at = (selector) => document.querySelector(selector);
  return {
    host, sent, dispose, at,
    click: async (selector) => { at(selector).click(); await flush(); },
    type: (selector, value) => { at(selector).value = value; at(selector).dispatchEvent(new Event("input")); },
    submit: async (selector) => { at(selector).closest("form").dispatchEvent(Object.assign(new Event("submit"), {})); await flush(); },
  };
}

describe("a provider's page", () => {
  test("shows its address, API, headers, key and models, and nothing to change when a file sets it", async () => {
    const kept = endpoint({ kept: true, signIn: false, disconnect: false, key: { kind: "config-value", where: "file", variables: ["MY_KEY"] },
      headers: [{ name: "X-Org", kind: "set" }], offered: [{ id: "m1", name: "Model one", thinking: true, images: false }] });
    const page = await suite({ setups: [kept] });
    expect(page.at("[data-providers-key]").textContent).toBe("KeyFrom $MY_KEY (models.json)");
    expect(page.at("[data-providers-address]").textContent).toBe("Addresshttp://127.0.0.1:9999/v1");
    expect(page.at("[data-providers-api]").textContent).toBe("APIopenai-completions");
    expect(page.at("[data-providers-headers-open]").textContent).toBe("Headers1");
    expect(page.at("[data-providers-bearer]").disabled).toBe(true);
    for (const gone of ["[data-providers-address-field]", "[data-providers-json-open]", "[data-providers-delete]", "[data-providers-sign-in-again]"]) {
      expect(page.at(gone)).toBeNull();
    }
    expect(page.host.textContent).toContain("Set in models.json. Edit the file to change or remove it.");
    expect(page.at("[data-providers-rename]")).not.toBeNull();
    await page.click("[data-providers-models-open]");
    expect(page.at("[data-providers-model]").textContent).toBe("Model one");
    expect(page.at("[data-providers-add-model]")).toBeNull();
    await page.click("[data-providers-headers-open]");
    expect(page.at("[data-providers-headers-sheet]").textContent).toContain("X-OrgSet");
    expect(page.at("[data-providers-header-name]")).toBeNull();
  });

  test("saves an address and API as one, and refuses what is no address", async () => {
    const page = await suite();
    const save = () => page.at("[data-providers-address-save]");
    expect(save().disabled).toBe(true);
    page.type("[data-providers-address-field]", "ftp://x");
    expect(save().disabled).toBe(true);
    page.type("[data-providers-address-field]", "https://api.example/v1");
    expect(save().disabled).toBe(false);
    await page.submit("[data-providers-address-save]");
    expect(page.sent).toEqual([["connection", { provider: "local", revision: "r1", patch: { baseUrl: "https://api.example/v1", api: APIS[0] } }]]);
  });

  test("keeps what is typed when the server refuses it, and says why", async () => {
    const page = await suite({ answer: async () => { throw new Error("Changed meanwhile: reload."); } });
    page.type("[data-providers-address-field]", "https://api.example/v1");
    await page.submit("[data-providers-address-save]");
    expect(page.at("[data-providers-address-field]").value).toBe("https://api.example/v1");
    expect(page.host.textContent).toContain("Changed meanwhile: reload.");
  });

  test("adds a model, and says which numbers are wrong", async () => {
    const page = await suite();
    await page.click("[data-providers-models-open]");
    await page.click("[data-providers-add-model]");
    const add = () => page.at("[data-providers-new-model-add]");
    expect(add().disabled).toBe(true);
    page.type("[data-providers-new-model-id]", "m1");
    page.type('[data-providers-new-model-number="contextWindow"]', "0");
    expect(add().disabled).toBe(true);
    page.type('[data-providers-new-model-number="contextWindow"]', "8000");
    page.type('[data-providers-new-model-number="output"]', "2.5");
    await page.submit("[data-providers-new-model-add]");
    expect(page.sent).toEqual([["model", { provider: "local", revision: "r1", model: "m1",
      definition: { id: "m1", contextWindow: 8000, reasoning: false, cost: { input: 0, output: 2.5, cacheRead: 0, cacheWrite: 0 } } }]]);
    expect(page.at("[data-providers-models-sheet]")).toBeNull();
  });

  test("a catalog model's field is overridden and reset; an added one is removed after a question", async () => {
    const offered = [{ id: "a", name: "A", contextWindow: 100, thinking: false, images: false }, { id: "b", name: "B", thinking: false, images: false }];
    const setup = endpoint({ offered, overrides: { a: { contextWindow: 50 } }, models: [{ id: "b", name: "B", reasoning: false, input: ["text"] }] });
    const page = await suite({ setups: [setup], answer: async () => ({ ...setup, overrides: { a: { name: "Mine", contextWindow: 50 } } }) });
    await page.click("[data-providers-models-open]");
    await page.click('[data-providers-model="a"]');
    page.type('[data-providers-model-field="name"]', "Mine");
    await page.click('[data-providers-model-save="name"]');
    expect(page.sent.at(-1)).toEqual(["override", { provider: "local", revision: "r1", model: "a", patch: { name: "Mine" } }]);
    await page.click('[data-providers-model-reset="contextWindow"]');
    expect(page.sent.at(-1)[1].patch).toEqual({ contextWindow: null });
    await page.click("[data-providers-models-back]");
    await page.click('[data-providers-model="b"]');
    await page.click("[data-providers-model-remove]");
    expect(page.sent.length).toBe(2);
    await page.submit("[data-providers-model-remove-confirm]");
    expect(page.sent.at(-1)).toEqual(["model", { provider: "local", revision: "r1", model: "b" }]);
  });

  test("a new key is sent once and kept nowhere on the page", async () => {
    const page = await suite();
    await page.click("[data-providers-sign-in-again]");
    expect(page.at("[data-providers-new-key]").type).toBe("password");
    page.type("[data-providers-new-key]", "sk-secret");
    await page.submit("[data-providers-new-key-save]");
    expect(page.sent).toEqual([["sign-in", { provider: "local", revision: "r1", key: "sk-secret" }]]);
    expect(document.body.textContent).not.toContain("sk-secret");
    expect(document.querySelectorAll("input").some((input) => input.value === "sk-secret")).toBe(false);
  });

  test("renames in place and deletes after a question, which leaves the list", async () => {
    let page = await suite();
    const title = page.at("[data-providers-title]");
    title.value = "Workshop";
    title.dispatchEvent(new Event("change"));
    await flush();
    expect(page.sent.at(-1)).toEqual(["rename", { provider: "local", revision: "r1", name: "Workshop" }]);
    page = await suite({ answer: async () => null });
    await page.click("[data-providers-delete]");
    expect(page.sent).toEqual([]);
    await page.submit("[data-providers-delete-confirm]");
    expect(page.sent.map(([change]) => change)).toEqual(["disconnect"]);
    expect(page.at("[data-providers-settings]")).toBeNull();
    expect(page.at('[data-oauth-choose="local"]')).toBeNull();
  });

  test("a built-in provider shows its ways to sign in under Sign in again", async () => {
    const flows = [{ id: "openai", name: "OpenAI", signedIn: true, source: "vault", methods: [{ method: "apiKey", label: "OpenAI API key" }] }];
    const page = await suite({ initialProvider: "openai", flows, setups: [{ ...base, id: "openai", name: "OpenAI", kind: "OpenAI", compatible: false }] });
    expect(page.at("[data-oauth-start]").parentNode.hidden).toBe(true);
    expect(page.at("[data-providers-address-field]")).toBeNull();
    await page.click("[data-providers-sign-in-again]");
    expect(page.at("[data-oauth-start]").parentNode.hidden).toBe(false);
    await page.click("[data-providers-advanced-toggle]");
    expect(page.at("[data-providers-address-field]").placeholder).toBe("Provider default");
    expect(page.at("[data-providers-api-pick]")).toBeNull();
  });
});

describe("a compatible endpoint", () => {
  beforeEach(() => createTestDOM());

  test("is among what can be added, by name", async () => {
    const flows = [{ id: "anthropic", name: "Anthropic" }, { id: "xai", name: "xAI" }].map((f) => ({ ...f, signedIn: false, source: "none", methods: [] }));
    const page = await suite({ setups: [], initialProvider: "", flows });
    expect(page.host.querySelectorAll("[data-oauth-choose]").map((row) => row.dataset.oauthChoose)).toEqual(["anthropic", "compatible", "xai"]);
  });

  test("is made from an address, an API and a key, named by its host, and opens on its page", async () => {
    const page = await suite({ setups: [], initialProvider: "compatible", answer: async (_change, body) => endpoint({ name: body.name }) });
    page.type("[data-providers-make-address]", "http://127.0.0.1:9999/v1");
    expect(page.at("[data-providers-make-name]").value).toBe("127.0.0.1:9999");
    expect(page.at("[data-providers-make]").disabled).toBe(true);
    page.type("[data-providers-make-key]", "any");
    await page.submit("[data-providers-make]");
    expect(page.sent).toEqual([["make", { address: "http://127.0.0.1:9999/v1", api: APIS[0], name: "127.0.0.1:9999", key: "any" }]]);
    expect(page.at("[data-providers-settings]").getAttribute("data-providers-settings")).toBe("local");
  });

  test("hostOf takes only an http address", () => {
    expect(hostOf("https://api.example:8443/v1")).toBe("api.example:8443");
    expect(hostOf("api.example")).toBe("");
    expect(hostOf("ftp://x")).toBe("");
  });
});
