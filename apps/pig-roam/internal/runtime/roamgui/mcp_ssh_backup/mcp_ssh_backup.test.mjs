import { describe, expect, test } from "bun:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";

const doc = createTestDOM();

import {
  checkedTransport,
  draftOf,
  formatCommandLine,
  nameOf,
  parseCommandLine,
  sameTransport,
  transportToConfigSnippet,
} from "./mcp-transport.ts";
import { renderMcpServerMake } from "./mcp-server-make.ts";
import { renderMcpServerSettings } from "./mcp-server-settings.ts";
import { renderMcpFilesMake, renderMcpFilesSettings } from "./mcp-files-settings.ts";
import { mergeMcpEntries, mountMcpPanel } from "./mcp-panel.ts";
import { addressOf, NO_ADDRESS, renderAddressFields } from "./ssh-address-fields.ts";
import { freshSignIn, renderSignInFields, signInComplete } from "./ssh-sign-in-fields.ts";
import { renderTestPanel, testRunFromTcpProbe } from "./ssh-test-panel.ts";
import { renderSshHostMake } from "./ssh-host-make.ts";
import { renderSshHostSettings } from "./ssh-host-settings.ts";
import { mountSshPanel } from "./ssh-panel.ts";
import { parseBackupBundlePreview, renderRestoreCard } from "./backup-restore-card.ts";
import { mountBackupPanel } from "./backup-panel.ts";
import { ensureStylesheet, safeHref, safeHttpUrl } from "./types.ts";
import { renderSignInRow } from "./sign-in-row.ts";
import { renderMcpSignInDescription, renderMcpSignInForm } from "./sign-in-form.ts";
import {
  matchMcpConfigTool,
  parseMcpToolArgs,
  registerMcpToolCards,
  renderMcpConfigToolCard,
} from "./mcp-tool-cards.ts";
import { renderRecoveryKeyRow } from "./recovery_key.ts";
import { mountVaultPanel } from "./vault_settings.ts";

function flush() {
  return new Promise((resolve) => setTimeout(resolve, 10));
}

function resetDOM() {
  doc.head.replaceChildren();
  doc.body.replaceChildren();
}

describe("URL guards and stylesheet dedup", () => {
  test("safeHttpUrl and safeHref reject unsafe schemes and protocol-relative URLs", () => {
    expect(safeHttpUrl("https://example.com/mcp")).toBe("https://example.com/mcp");
    expect(safeHttpUrl("http://localhost:8080/sse")).toBe("http://localhost:8080/sse");
    expect(safeHttpUrl("javascript:alert(1)")).toBeNull();
    expect(safeHttpUrl("data:text/html,hi")).toBeNull();
    expect(safeHttpUrl("vbscript:msgbox(1)")).toBeNull();
    expect(safeHttpUrl("//evil.example/mcp")).toBeNull();
    expect(safeHref("/plugins/@pig-roam/gui-mcp-ssh-backup/assets/styles.css")).toBe(
      "/plugins/@pig-roam/gui-mcp-ssh-backup/assets/styles.css",
    );
    expect(safeHref("//evil.example/a.css")).toBeNull();
    expect(safeHref("/\\evil.example/a.css")).toBeNull();
    expect(safeHref("/a\nb.css")).toBeNull();
    expect(safeHref("javascript:void(0)")).toBeNull();
  });

  test("ensureStylesheet injects stylesheet once and deduplicates", () => {
    resetDOM();
    const shell = createMockShell();
    ensureStylesheet(shell);
    ensureStylesheet(shell);
    const links = doc.head.querySelectorAll("link");
    expect(links.length).toBe(1);
    expect(links[0].getAttribute("href")).toBe("/plugins/@pig-roam/gui-mcp-ssh-backup/assets/styles.css");
  });
});

describe("MCP transport validation and UI", () => {
  test("validates stdio, http, and sse transports and derives names", () => {
    const httpRes = checkedTransport({ kind: "http", url: "https://mcp.acme.dev/v1", command: "", folder: "" });
    expect(httpRes.kind).toBe("ready");
    if (httpRes.kind === "ready") {
      expect(nameOf(httpRes.transport)).toBe("acme");
    }

    const sseRes = checkedTransport({ kind: "sse", url: "https://api.example.org/sse", command: "", folder: "" });
    expect(sseRes.kind).toBe("ready");
    if (sseRes.kind === "ready") {
      expect(sseRes.transport.kind).toBe("sse");
      expect(nameOf(sseRes.transport)).toBe("example");
    }

    expect(checkedTransport({ kind: "http", url: "javascript:alert(1)", command: "", folder: "" })).toEqual({
      kind: "missing",
      key: "missingUrl",
    });
    expect(checkedTransport({ kind: "sse", url: "//evil.example/sse", command: "", folder: "" })).toEqual({
      kind: "missing",
      key: "missingUrl",
    });

    const parsed = parseCommandLine(`npx -y "@acme/files" --flag 'a b'`);
    expect(parsed).toEqual({ command: "npx", args: ["-y", "@acme/files", "--flag", "a b"] });
    expect(parseCommandLine(`npx "unterminated`)).toBeUndefined();

    const stdioBadFolder = checkedTransport({ kind: "stdio", url: "", command: "node srv.js", folder: "relative/dir" });
    expect(stdioBadFolder).toEqual({ kind: "missing", key: "badFolder" });

    const stdioOk = checkedTransport({ kind: "stdio", url: "", command: "npx -y @acme/files", folder: "/tmp/work" });
    expect(stdioOk.kind).toBe("ready");
    if (stdioOk.kind === "ready") {
      expect(nameOf(stdioOk.transport)).toBe("files");
      const formatted = formatCommandLine(stdioOk.transport);
      expect(formatted).toContain("npx");
      expect(sameTransport(stdioOk.transport, checkedTransport(draftOf(stdioOk.transport)).transport)).toBe(true);
      const snippet = JSON.parse(transportToConfigSnippet("files", stdioOk.transport));
      expect(snippet.mcpServers.files.command).toBe("npx");
      expect(snippet.mcpServers.files.cwd).toBe("/tmp/work");
    }
  });

  test("renderMcpServerMake validates transports, switches kinds, and runs onCreate", async () => {
    resetDOM();
    const host = doc.createElement("div");
    doc.body.appendChild(host);
    const created = [];
    const states = [];

    renderMcpServerMake(host, {
      onState: (s) => states.push(s),
      onCreate: async (payload) => {
        created.push(payload);
      },
    });

    const createBtn = host.querySelector("[data-mcp-create]");
    expect(createBtn.disabled).toBe(true);

    const urlInput = host.querySelector("[data-mcp-url]");
    urlInput.value = "https://mcp.demo.io/mcp";
    urlInput.dispatchEvent(new Event("input"));
    expect(createBtn.disabled).toBe(false);
    expect(host.querySelector("[data-mcp-name]").value).toBe("demo");

    // Switch to SSE and validate
    const kindSel = host.querySelector("[data-mcp-kind]");
    kindSel.value = "sse";
    kindSel.dispatchEvent(new Event("change"));
    const sseUrl = host.querySelector("[data-mcp-url]");
    sseUrl.value = "https://stream.demo.io/sse";
    sseUrl.dispatchEvent(new Event("input"));
    expect(createBtn.disabled).toBe(false);
    createBtn.click();
    await flush();
    expect(created.length).toBe(1);
    expect(created[0].transport).toEqual({ kind: "sse", url: "https://stream.demo.io/sse" });

    // Switch to stdio
    const kindSel2 = host.querySelector("[data-mcp-kind]");
    kindSel2.value = "stdio";
    kindSel2.dispatchEvent(new Event("change"));
    expect(createBtn.disabled).toBe(true);
    const cmdIn = host.querySelector("[data-mcp-command]");
    cmdIn.value = "node server.js --stdio";
    cmdIn.dispatchEvent(new Event("input"));
    expect(createBtn.disabled).toBe(false);
    expect(states.at(-1).kind).toBe("ready");
  });

  test("stdio snippets retain both fields across transport changes and never copy stale drafts", () => {
    resetDOM();
    const host = doc.createElement("div");
    renderMcpServerMake(host);
    const field = (name, value) => {
      const input = host.querySelector(`[data-mcp-${name}]`);
      input.value = value;
      input.dispatchEvent(new Event(name === "kind" ? "change" : "input"));
    };
    field("kind", "stdio");
    field("command", "node 'my server.js'");
    field("folder", "/project/demo");
    field("kind", "http");
    field("kind", "stdio");
    field("name", "demo");
    host.querySelector("[data-mcp-create]").click();
    const snippet = host.querySelector("[data-mcp-snippet]");
    expect(JSON.parse(snippet.textContent).mcpServers.demo).toEqual({
      command: "node", args: ["my server.js"], cwd: "/project/demo",
    });
    field("folder", "/project/other");
    expect(snippet.textContent).toBe("");
    expect(host.querySelector("[data-mcp-copy-json]").hidden).toBe(true);
    host.querySelector("[data-mcp-create]").click();
    expect(JSON.parse(snippet.textContent).mcpServers.demo.cwd).toBe("/project/other");
    field("name", "renamed");
    expect(snippet.textContent).toBe("");
  });

  test("same-name project servers retain their own metadata without ambiguous toggles", () => {
    resetDOM();
    const listed = [".pig/mcp.json", ".pi/mcp.json"].map((source) => ({
      id: "project:files", name: "files", source: `/project/${source}`, scope: "project",
      transport: "stdio", command: "node", enabled: true,
    }));
    const servers = mergeMcpEntries(listed, [
      { name: "files", source: "workspace:.pi/mcp.json", transport: "stdio", envKeys: ["PI"], enabled: true },
      { name: "files", source: "workspace:.pig/mcp.json", transport: "stdio", envKeys: ["PIG"], enabled: true },
    ]);
    expect(servers.map((s) => [s.source, s.envKeys])).toEqual([
      ["workspace:.pi/mcp.json", ["PI"]], ["workspace:.pig/mcp.json", ["PIG"]],
    ]);
    const host = doc.createElement("div");
    const show = (projectFile) => renderMcpFilesSettings(host, {
      switches: { machineFile: true, projectFile }, servers, problems: [],
      onToggleServer: () => { throw new Error("ambiguous target"); },
    });
    show(false);
    expect(host.querySelector("[data-mcp-file-server]")).toBeNull();
    show(true);
    expect(host.querySelectorAll("[data-mcp-file-server]").length).toBe(2);
    expect(host.querySelector("[data-mcp-row-toggle]")).toBeNull();
  });

  test("detail toggle failures remain visible and removed entries close on refresh", async () => {
    resetDOM();
    const host = doc.createElement("div");
    let present = true;
    const shell = createMockShell({
      async apiFetch(path, opts) {
        if (opts?.method === "POST") throw new Error("Configuration is locked");
        if (present && path.startsWith("/api/mcp/servers")) return { servers: [{
          id: "global:demo", name: "demo", scope: "global", source: "/agent/mcp.json",
          enabled: true, connected: true, transport: "stdio", command: "node",
        }] };
        return { servers: [] };
      },
    });
    const dispose = mountMcpPanel(host, shell);
    await flush();
    host.querySelector("[data-mcp-row-open]").click();
    expect(host.textContent).toContain("connection not checked");
    host.querySelector("[data-mcp-toggle]").click();
    await flush();
    expect(host.textContent).toContain("Configuration is locked");
    present = false;
    host.querySelector("[data-mcp-refresh]").click();
    await flush();
    expect(host.querySelector("[data-mcp-toggle]")).toBeNull();
    expect(host.querySelector("[data-mcp-files-state]")).toBeTruthy();
    dispose();
  });

  test("the panel shows what a check of the servers found", async () => {
    resetDOM();
    const host = doc.createElement("div");
    const servers = (states) => ["docs", "mail", "bad", "other"].map((name) => ({
      id: `global:${name}`, name, scope: "global", source: "/agent/mcp.json", enabled: true, transport: "stdio", command: name,
      connected: states[name]?.status === "connected", status: "unchecked", tools: [], ...states[name],
    }));
    const found = { docs: { status: "connected", tools: ["search", "read"] }, mail: { status: "signIn" }, bad: { status: "failed", problem: "exited" }, other: { status: "notLoaded", problem: "Not read." } };
    const checks = [];
    let answer;
    const shell = createMockShell({
      async apiFetch(path, opts) {
        if (path === "/api/mcp/servers/check") {
          checks.push(JSON.parse(opts.body));
          return new Promise((resolve, reject) => { answer = { resolve, reject }; });
        }
        return { servers: path.startsWith("/api/mcp/servers") ? servers({ other: found.other }) : [] };
      },
    });
    const dispose = mountMcpPanel(host, shell);
    const dots = () => Object.fromEntries([...host.querySelectorAll("[data-mcp-file-server]")].map((row) => [row.getAttribute("data-mcp-file-server"), row.querySelector("[data-status]").getAttribute("data-status")]));
    const words = (name) => [...host.querySelectorAll("[data-mcp-file-server]")].find((row) => row.getAttribute("data-mcp-file-server") === name).textContent;
    await flush();
    expect(dots()).toEqual({ docs: "connecting", mail: "connecting", bad: "connecting", other: "notLoaded" });
    answer.resolve({ servers: servers(found), error: "" });
    await flush();
    expect(dots()).toEqual({ docs: "connected", mail: "signIn", bad: "failed", other: "notLoaded" });
    expect(words("docs")).toContain("Connected · 2 tools");
    expect(words("mail")).toContain("Needs a sign-in");
    expect(words("bad")).toContain("exited");
    expect(words("other")).toContain("Not read.");
    expect(checks.map((c) => c.force)).toEqual([false]);

    host.querySelector("[data-mcp-row-open]").click();
    expect(host.querySelector('[data-mcp-status="connected"]').textContent).toContain("2 tools");
    host.querySelector("[data-mcp-tools-open]").click();
    expect(host.querySelectorAll("[data-mcp-tool]").length).toBe(2);
    host.querySelector('[data-mcp-tab="files"]').click();

    host.querySelector("[data-mcp-refresh]").click();
    await flush();
    expect(checks.map((c) => c.force)).toEqual([false, true]);
    answer.reject(new Error("No pig"));
    await flush();
    expect(dots().docs).toBe("configured");
    expect(host.textContent).toContain("No pig");
    dispose();
  });

  test("renderMcpServerSettings shows problem details, tools sheet, save dirty check, and toggle", async () => {
    resetDOM();
    const host = doc.createElement("div");
    doc.body.appendChild(host);
    let toggledTo = null;
    let savedTransport = null;

    renderMcpServerSettings(host, {
      name: "docs",
      status: { kind: "failed", message: "Connection refused", details: "ECONNREFUSED 127.0.0.1:9999" },
      tools: [{ name: "search", title: "Search Docs", description: "Search markdown" }],
      transport: { kind: "http", url: "https://docs.example.com/mcp" },
      enabled: true,
      envKeys: ["API_KEY"],
      configuredHeaders: ["Authorization"],
      onToggle: async (next) => {
        toggledTo = next;
      },
      onSaveTransport: async (t) => {
        savedTransport = t;
      },
    });

    expect(host.querySelector("[data-mcp-problem]")).toBeTruthy();
    expect(host.querySelector("[data-mcp-details]").textContent).toContain("ECONNREFUSED");

    const toolsBtn = host.querySelector("[data-mcp-tools-open]");
    toolsBtn.click();
    expect(host.querySelector("[data-mcp-tool]")).toBeTruthy();
    expect(host.textContent).toContain("Search Docs");

    const saveBtn = host.querySelector("[data-mcp-save]");
    expect(saveBtn.disabled).toBe(true);
    const urlInput = host.querySelector("[data-mcp-url]");
    urlInput.value = "https://docs2.example.com/mcp";
    urlInput.dispatchEvent(new Event("input"));
    expect(saveBtn.disabled).toBe(false);
    saveBtn.click();
    await flush();
    expect(savedTransport).toEqual({ kind: "http", url: "https://docs2.example.com/mcp" });

    host.querySelector("[data-mcp-toggle]").click();
    await flush();
    expect(toggledTo).toBe(false);
  });

  test("renderMcpFilesMake, renderMcpFilesSettings, and mountMcpPanel handle API & 403", async () => {
    resetDOM();
    const makeHost = doc.createElement("div");
    let lastSwitches = null;
    renderMcpFilesMake(makeHost, { onState: (s) => (lastSwitches = s) });
    expect(lastSwitches).toEqual({ machineFile: true, projectFile: false });
    const draftSwitch = makeHost.querySelector('[data-mcp-files-switch="projectFile"]').querySelector("input");
    draftSwitch.focus();
    draftSwitch.checked = true;
    draftSwitch.dispatchEvent(new Event("change"));
    expect(lastSwitches.projectFile).toBe(true);
    expect(doc.activeElement === draftSwitch).toBe(true);

    const merged = mergeMcpEntries(
      [{ id: "project:fs", name: "fs", scope: "project", transport: "stdio", command: "node", enabled: true, connected: true, source: ".pi/mcp.json" }],
      [{ name: "fs", source: "workspace:.pi/mcp.json", transport: "stdio", commandOrUrl: "node", envKeys: ["TOKEN"], configuredHeaders: [], enabled: true }],
    );
    expect(merged.length).toBe(1);
    expect(merged[0].id).toBe("project:fs");
    expect(merged[0].envKeys).toEqual(["TOKEN"]);

    const filesHost = doc.createElement("div");
    renderMcpFilesSettings(filesHost, {
      switches: { machineFile: true, projectFile: false },
      servers: merged,
      problems: [{ source: "workspace:.mcp.json", reason: "invalid JSON" }],
    });
    expect(filesHost.querySelector("[data-mcp-file-off]")).toBeTruthy();
    expect(filesHost.querySelector("[data-mcp-file-problem]")).toBeTruthy();

    const calls = [];
    const shell = createMockShell({
      async apiFetch(path, opts) {
        calls.push({ path, method: opts?.method || "GET" });
        if (path.startsWith("/api/mcp/servers/") && opts?.method === "POST") {
          return { ok: true, servers: [] };
        }
        if (path.startsWith("/api/mcp/servers")) {
          return {
            servers: [{ id: "global:gh", name: "gh", scope: "global", transport: "http", url: "https://mcp.gh.local/mcp", enabled: true, connected: true, source: "/home/mcp.json" }],
          };
        }
        if (path.startsWith("/api/mcp/config")) {
          return { servers: [], problems: [] };
        }
        return {};
      },
    });
    const panelHost = doc.createElement("div");
    mountMcpPanel(panelHost, shell);
    await flush();
    expect(panelHost.querySelector("[data-mcp-file-server]")).toBeTruthy();
    const machineSwitch = () => panelHost.querySelector('[data-mcp-files-switch="machineFile"]').querySelector("input");
    machineSwitch().focus();
    machineSwitch().checked = false;
    machineSwitch().dispatchEvent(new Event("change"));
    expect(panelHost.querySelector("[data-mcp-file-server]")).toBeNull();
    expect(doc.activeElement === machineSwitch()).toBe(true);
    machineSwitch().checked = true;
    machineSwitch().dispatchEvent(new Event("change"));
    panelHost.querySelector("[data-mcp-row-toggle]").click();
    await flush();
    expect(calls.some((c) => c.method === "POST" && c.path.includes("toggle"))).toBe(true);

    // Fail-closed 403
    const deniedHost = doc.createElement("div");
    const deniedShell = createMockShell({
      async apiFetch() {
        const e = new Error("Forbidden");
        e.status = 403;
        throw e;
      },
    });
    mountMcpPanel(deniedHost, deniedShell);
    await flush();
    expect(deniedHost.querySelector("[data-mcp-denied]")).toBeTruthy();
  });
});

describe("SSH fields, probe panel, and CRUD panel", () => {
  test("addressOf validates port and alias selection fills host/port/user", () => {
    expect(addressOf(NO_ADDRESS)).toBeUndefined();
    expect(addressOf({ host: "box.local", port: "70000", user: "" })).toBeUndefined();
    expect(addressOf({ host: "box.local", port: "2222", user: "ops" })).toEqual({
      host: "box.local",
      port: 2222,
      user: "ops",
    });

    resetDOM();
    const host = doc.createElement("div");
    let picked = null;
    renderAddressFields(host, {
      value: NO_ADDRESS,
      aliases: [{ alias: "prod", hostname: "prod.internal", port: 2200, user: "deploy" }],
      isOwner: true,
      onChange: (next) => (picked = next),
    });
    const hostIn = host.querySelector("[data-ssh-host]");
    hostIn.value = "prod";
    hostIn.dispatchEvent(new Event("input"));
    expect(picked).toEqual({ host: "prod.internal", port: "2200", user: "deploy" });
  });

  test("alias import, edits, probe and save agree even when the first probe finishes last", async () => {
    resetDOM();
    const host = doc.createElement("div");
    const probes = [];
    let saved;
    renderSshHostMake(host, {
      aliases: [{ alias: "lab", hostname: "lab.example", port: 2200, user: "demo" }],
      isOwner: true,
      onProbe: (addr) => new Promise((resolve) => probes.push({ ...addr, resolve })),
      onSave: async (payload) => { saved = payload; },
    });
    const input = (name, value) => {
      const field = host.querySelector(`[data-ssh-${name}]`);
      field.value = value;
      field.dispatchEvent(new Event("input"));
    };
    input("host", "lab");
    expect(host.querySelector("[data-ssh-port]").value).toBe("2200");
    expect(host.querySelector("[data-ssh-user]").value).toBe("demo");
    host.querySelector("[data-ssh-test-run]").click();
    input("port", "2222");
    input("user", "ops");
    expect(host.querySelector("[data-ssh-test-run]").disabled).toBe(false);
    host.querySelector("[data-ssh-test-run]").click();
    expect(probes.map(({ host, port }) => [host, port])).toEqual([["lab.example", 2200], ["lab.example", 2222]]);
    probes[1].resolve(testRunFromTcpProbe("new", { reachable: true, host: "lab.example", port: 2222, latencyMs: 4 }));
    probes[0].resolve(testRunFromTcpProbe("old", { reachable: false, host: "lab.example", port: 2200, latencyMs: 100 }));
    await flush();
    expect(host.querySelector("[data-ssh-save]").disabled).toBe(false);
    host.querySelector("[data-ssh-save]").click();
    await flush();
    expect(saved).toEqual({ alias: "ops@lab.example", hostname: "lab.example", user: "ops", port: 2222 });
  });

  test("testing an unsaved SSH edit never marks the saved address reachable", async () => {
    resetDOM();
    const host = doc.createElement("div");
    const shell = createMockShell({
      async apiFetch(path) {
        if (path === "/api/ssh/hosts") return { hosts: [{ id: "a", hostname: "saved.example", port: 22 }] };
        if (path === "/api/ssh/test") return { reachable: true, host: "edited.example", port: 22, latencyMs: 1 };
        return { hosts: [] };
      },
    });
    const dispose = mountSshPanel(host, shell);
    await flush();
    host.querySelector("[data-ssh-open]").click();
    const field = host.querySelector("[data-ssh-host]");
    field.value = "edited.example";
    field.dispatchEvent(new Event("input"));
    host.querySelector("[data-ssh-test-run]").click();
    await flush();
    expect(host.textContent).toContain("TCP reachable on edited.example:22");
    host.querySelector('[data-ssh-tab="list"]').click();
    host.querySelector("[data-ssh-open]").click();
    expect(host.querySelector("[data-ssh-status]").textContent).toContain("Not tested");
    expect(host.querySelector("[data-ssh-test]")).toBeNull();
    dispose();
  });

  test("sign-in fields gate system method to owners and validate completion", () => {
    const pw = freshSignIn("password");
    expect(signInComplete(pw)).toBe(false);
    expect(signInComplete({ ...pw, password: "secret" })).toBe(true);

    const managed = freshSignIn("managed");
    expect(signInComplete(managed)).toBe(false);
    expect(
      signInComplete({
        ...managed,
        managed: { handle: "h1", publicKey: "ssh-ed25519 AAAA test", type: "ed25519", fingerprint: "SHA256:abc" },
      }),
    ).toBe(true);

    resetDOM();
    const nonOwnerHost = doc.createElement("div");
    renderSignInFields(nonOwnerHost, { value: pw, isOwner: false, onChange: () => {} });
    expect(nonOwnerHost.querySelector('[data-ssh-method="system"]')).toBeNull();

    const ownerHost = doc.createElement("div");
    renderSignInFields(ownerHost, {
      value: {
        ...managed,
        managed: { handle: "h1", publicKey: "ssh-ed25519 AAAA test", type: "ed25519", fingerprint: "SHA256:abc" },
      },
      isOwner: true,
      onChange: () => {},
    });
    expect(ownerHost.querySelector('[data-ssh-method="system"]')).toBeTruthy();
    expect(ownerHost.querySelector("[data-ssh-install-command]").textContent).toContain("authorized_keys");
  });

  test("renderTestPanel renders TCP probe and host-key trust action", () => {
    resetDOM();
    const host = doc.createElement("div");
    const run = testRunFromTcpProbe("r1", { reachable: true, host: "10.0.0.5", port: 22, latencyMs: 12 });
    renderTestPanel(host, { run });
    expect(host.querySelector("[data-ssh-test]").getAttribute("data-ssh-test")).toBe("passed");
    expect(host.textContent).toContain("12 ms");

    let trusted = null;
    renderTestPanel(host, {
      run: {
        run: "r2",
        status: "failed",
        hostKey: {
          match: "changed",
          presented: [{ key: "ssh-ed25519 BBB", type: "ed25519", fingerprint: "SHA256:new" }],
        },
        steps: [
          { step: "hostKey", status: "attention", message: "Host key changed", details: "fingerprint mismatch", facts: [] },
        ],
      },
      onTrust: (keys) => (trusted = keys),
    });
    host.querySelector("[data-ssh-trust]").click();
    expect(trusted).toEqual(["ssh-ed25519 BBB"]);
  });

  test("renderSshHostMake, renderSshHostSettings, and mountSshPanel support create/probe/delete and 403", async () => {
    resetDOM();
    const makeHost = doc.createElement("div");
    let savedPayload = null;
    renderSshHostMake(makeHost, {
      isOwner: true,
      onProbe: async () => testRunFromTcpProbe("p1", { reachable: false, host: "down.local", port: 22, latencyMs: 3000, error: "i/o timeout" }),
      onSave: async (p) => {
        savedPayload = p;
      },
    });
    const hostIn = makeHost.querySelector("[data-ssh-host]");
    hostIn.value = "down.local";
    hostIn.dispatchEvent(new Event("input"));
    makeHost.querySelector("[data-ssh-test-run]").click();
    await flush();
    expect(makeHost.querySelector("[data-ssh-save-anyway]")).toBeTruthy();
    makeHost.querySelector("[data-ssh-save-anyway]").click();
    makeHost.querySelector("[data-ssh-save]").click();
    await flush();
    expect(savedPayload.hostname).toBe("down.local");

    // Settings delete confirmation
    const setHost = doc.createElement("div");
    let deletedId = "";
    renderSshHostSettings(setHost, {
      host: { id: "ssh_1", alias: "dev", hostname: "dev.local", user: "me", port: 22 },
      isOwner: true,
      onProbe: async () => testRunFromTcpProbe("p2", { reachable: true, host: "dev.local", port: 22, latencyMs: 4 }),
      onSaveAddress: async () => {},
      onDelete: async (id) => {
        deletedId = id;
      },
    });
    setHost.querySelector("[data-ssh-delete]").click();
    setHost.querySelector("[data-ssh-delete-confirm]").click();
    await flush();
    expect(deletedId).toBe("ssh_1");

    // Full panel API flow
    const calls = [];
    const shell = createMockShell({
      async apiFetch(path, opts) {
        calls.push({ path, method: opts?.method || "GET" });
        if (path === "/api/ssh/hosts") return { hosts: [{ id: "ssh_2", alias: "box", hostname: "box.local", user: "pi", port: 22 }] };
        if (path === "/api/ssh/config-hosts") return { hosts: [{ alias: "alias1", hostname: "1.2.3.4", user: "root", port: 2222 }] };
        if (path === "/api/ssh/test") return { reachable: true, host: "box.local", port: 22, latencyMs: 9 };
        return {};
      },
    });
    const panelHost = doc.createElement("div");
    mountSshPanel(panelHost, shell, { initialMode: "probe" });
    await flush();
    panelHost.querySelector("[data-ssh-probe-host]").click();
    await flush();
    expect(panelHost.textContent).toContain("9 ms");
    expect(calls.some((c) => c.path === "/api/ssh/test" && c.method === "POST")).toBe(true);

    // Fail-closed 403
    const deniedHost = doc.createElement("div");
    mountSshPanel(
      deniedHost,
      createMockShell({
        async apiFetch() {
          const e = new Error("Forbidden");
          e.status = 403;
          throw e;
        },
      }),
    );
    await flush();
    expect(deniedHost.querySelector("[data-ssh-denied]")).toBeTruthy();
  });
});

describe("Backup restore preview, confirm, and panel", () => {
  const validBundle = JSON.stringify({
    format: "pig-roam-backup/v1",
    exportedAt: "2026-12-20T10:00:00Z",
    instanceName: "my-roam",
    chordActive: true,
    durable: { active: true, conversationCount: 4 },
    providers: {},
    chordArchives: [{ kind: "session", key: "s1", archiveBase64: "AA==" }],
  });

  test("parseBackupBundlePreview validates format and rejects bad JSON", () => {
    expect(parseBackupBundlePreview("{bad").ok).toBe(false);
    expect(parseBackupBundlePreview(JSON.stringify({ format: "wrong/v9" })).ok).toBe(false);
    const ok = parseBackupBundlePreview(validBundle);
    expect(ok.ok).toBe(true);
    if (ok.ok) {
      expect(ok.preview.instanceName).toBe("my-roam");
      expect(ok.preview.conversationCount).toBe(4);
      expect(ok.preview.chordArchiveCount).toBe(1);
      expect(ok.preview.hasProviders).toBe(true);
    }
  });

  test("renderRestoreCard enforces preview before confirm and owner-only access", async () => {
    resetDOM();
    const deniedHost = doc.createElement("div");
    renderRestoreCard(deniedHost, { isOwner: false, onImport: async () => ({ ok: true }) });
    expect(deniedHost.querySelector("[data-backup-denied]")).toBeTruthy();

    const host = doc.createElement("div");
    let imported = null;
    renderRestoreCard(host, {
      isOwner: true,
      onExport: async () => validBundle,
      onImport: async (raw) => {
        imported = raw;
        return { ok: true, importedKeys: ["providers", "chord:session/s1"], conversations: 2, kept: 1, missing: 4 };
      },
    });

    const ta = host.querySelector("[data-backup-bundle-input]");
    ta.value = JSON.stringify({ format: "bad" });
    ta.dispatchEvent(new Event("input"));
    host.querySelector("[data-backup-preview-btn]").click();
    expect(host.textContent).toContain("Unsupported backup format");
    expect(imported).toBeNull();

    // Use export then preview then confirm
    host.querySelector("[data-backup-export-btn]").click();
    await flush();
    host.querySelector("[data-backup-preview-btn]").click();
    expect(host.querySelector("[data-backup-preview]")).toBeTruthy();
    expect(host.textContent).toContain("my-roam");
    expect(host.textContent).toContain("No JavaScript plugin store");
    expect(imported).toBeNull();

    host.querySelector("[data-backup-confirm-btn]").click();
    await flush();
    expect(imported).toBe(validBundle);
    expect(host.querySelector("[data-backup-restored]")).toBeTruthy();
    expect(host.textContent).toContain("2 conversations restored. 1 already here. 4 not in this backup");
  });

  test("mountBackupPanel loads settings/sessions/commands and handles 401", async () => {
    resetDOM();
    const calls = [];
    const shell = createMockShell({
      async apiFetch(path, opts) {
        calls.push({ path, method: opts?.method || "GET" });
        if (path.startsWith("/api/backup/settings")) {
          return { ok: true, enabled: false, canManage: true, target: null };
        }
        if (path.startsWith("/api/backup/sessions")) {
          return { ok: true, rows: [{ session: "s-1", name: "Demo", state: "synced", changedAt: 1700000000000 }] };
        }
        if (path === "/api/p4/backup/commands") {
          return { commands: ["backup.start", "backup.pause"] };
        }
        return {};
      },
    });
    const host = doc.createElement("div");
    mountBackupPanel(host, shell);
    await flush();
    expect(host.textContent).toContain("Demo");
    expect(host.textContent).toContain("backup.start");
    expect(host.querySelector("[data-backup-enabled-toggle]").disabled).toBe(true);
    expect(host.textContent).toContain("Coming soon: backups can't be turned on yet.");
    expect(calls.some((c) => c.path.startsWith("/api/backup/settings"))).toBe(true);

    const deniedHost = doc.createElement("div");
    mountBackupPanel(
      deniedHost,
      createMockShell({
        async apiFetch() {
          const e = new Error("Unauthorized");
          e.status = 401;
          throw e;
        },
      }),
    );
    await flush();
    expect(deniedHost.textContent).toContain("owner");
    expect(deniedHost.querySelector('[role="alert"]')).not.toBeNull();

    // 403 from /api/backup/sessions fails closed even if settings succeeded
    const sessDeniedHost = doc.createElement("div");
    mountBackupPanel(
      sessDeniedHost,
      createMockShell({
        async apiFetch(path) {
          if (path.startsWith("/api/backup/sessions")) {
            const e = new Error("Forbidden");
            e.status = 403;
            throw e;
          }
          if (path.startsWith("/api/backup/settings")) {
            return { ok: true, enabled: true, canManage: true, target: null };
          }
          return { commands: ["backup.start"] };
        },
      }),
    );
    await flush();
    expect(sessDeniedHost.querySelector('[data-backup-enabled-toggle]')).toBeNull();
    expect(sessDeniedHost.querySelector('[role="alert"]').textContent).toContain("owner");
  });
});

describe("MCP sign-in row/form, policy locks, and tool cards", () => {
  test("renderSignInRow handles ask, again, finish, signOut, and errors", async () => {
    resetDOM();
    const events = [];
    const host = doc.createElement("div");
    renderSignInRow(host, {
      name: "Acme MCP",
      signIn: "ask",
      target: "srv-1",
      onStart: async (method) => {
        events.push(`start:${method}`);
        return "attempt-42";
      },
      onFinish: async (attempt) => {
        events.push(`finish:${attempt}`);
      },
    });
    expect(host.querySelector('[data-mcp-sign-in="ask"]')).toBeTruthy();
    host.querySelector('[data-mcp-sign-in-btn="ask"]').click();
    await flush();
    expect(events).toEqual(["start:oauth", "finish:attempt-42"]);

    let signedOut = false;
    renderSignInRow(host, {
      name: "Acme MCP",
      signIn: "again",
      onStart: async () => {
        throw new Error("Auth popup blocked");
      },
      onSignOut: async () => {
        signedOut = true;
      },
    });
    host.querySelector('[data-mcp-sign-in-btn="again"]').click();
    await flush();
    expect(host.querySelector('[role="alert"]').textContent).toContain("Auth popup blocked");
    host.querySelector("[data-mcp-sign-out]").click();
    await flush();
    expect(signedOut).toBe(true);
  });

  test("renderMcpSignInForm covers connected, signIn, unavailable, decline, and failed states", async () => {
    resetDOM();
    expect(renderMcpSignInDescription("Docs")).toBe("Sign in to Docs");
    const host = doc.createElement("div");
    let answered = false;
    let declined = false;

    renderMcpSignInForm(host, {
      serverName: "Docs",
      serverId: "srv-docs",
      status: { kind: "connected" },
      canAnswer: true,
      canEdit: true,
      hasHttpUrl: true,
      onAnswer: async () => { answered = true; },
      onDecline: async () => { declined = true; },
    });
    expect(host.querySelector("[data-mcp-sign-in-done]")).toBeTruthy();
    host.querySelector("[data-mcp-sign-in-finish]").click();
    expect(answered).toBe(true);
    host.querySelector("[data-mcp-sign-in-decline]").click();
    expect(declined).toBe(true);

    renderMcpSignInForm(host, {
      serverName: "StdioSrv",
      serverId: "srv-stdio",
      status: { kind: "signIn" },
      canAnswer: true,
      canEdit: true,
      hasHttpUrl: false,
      failed: true,
    });
    expect(host.querySelector("[data-mcp-sign-in-unavailable]")).toBeTruthy();
    expect(host.querySelector('[role="alert"]')).toBeTruthy();
  });

  test("renderMcpFilesSettings renders policy lock lines for ~/.pig-roam/mcp.json and .pi/mcp.json", () => {
    resetDOM();
    const host = doc.createElement("div");
    renderMcpFilesSettings(host, {
      switches: { machineFile: true, projectFile: false },
      servers: [],
      problems: [],
    });
    expect(host.querySelector("[data-mcp-policy-locks]")).toBeTruthy();
    expect(host.querySelector('[data-mcp-policy-lock="machine"]').textContent).toContain("~/.pig-roam/mcp.json");
    expect(host.querySelector('[data-mcp-policy-lock="project"]').textContent).toContain(".pi/mcp.json");
  });

  test("MCP config/configure tool cards handle object and JSON-stringified tool.args", () => {
    resetDOM();
    expect(matchMcpConfigTool("pig_roam__mcp__config")).toBe("config");
    expect(matchMcpConfigTool("mcp_files.configure")).toBe("configure");
    expect(matchMcpConfigTool("unrelated_tool")).toBeNull();
    expect(parseMcpToolArgs('{"files":"f-1","switches":{"machineFile":true}}')).toEqual({
      files: "f-1",
      switches: { machineFile: true },
    });
    expect(parseMcpToolArgs("{bad json")).toBeUndefined();

    const registered = [];
    const dispose = registerMcpToolCards({
      registerToolCard: (spec) => {
        registered.push(spec);
        return () => {};
      },
    });
    expect(registered.length).toBe(2);

    const host = doc.createElement("div");
    renderMcpConfigToolCard(
      host,
      {
        id: "call-1",
        name: "mcp_files__configure",
        status: "ok",
        args: JSON.stringify({ files: "f-1", switches: { machineFile: true, projectFile: false } }),
        result: JSON.stringify({ status: "connected", name: "docs" }),
      },
      "configure",
    );
    expect(host.querySelector('[data-mcp-tool-card="configure"]')).toBeTruthy();
    expect(host.querySelector("[data-mcp-tool-target]").textContent).toBe("f-1");
    expect(host.querySelector("[data-mcp-tool-switches]").textContent).toContain("~/.pig-roam/mcp.json: on");
    expect(host.querySelector("[data-mcp-tool-switches]").textContent).toContain(".pi/mcp.json: off");
    expect(host.querySelector("[data-mcp-tool-server-status]").textContent).toContain("connected");
    dispose();
  });
});

describe("Vault & Secrets sub-panel, recovery key, and SSH/Backup policy polish", () => {
  test("renderRecoveryKeyRow hides for non-owner and supports on-demand reveal or honest unavailable", async () => {
    resetDOM();
    const nonOwner = doc.createElement("div");
    renderRecoveryKeyRow(nonOwner, { isOwner: false });
    expect(nonOwner.querySelector("[data-secrets-recovery-key-row]")).toBeNull();

    const host = doc.createElement("div");
    renderRecoveryKeyRow(host, { isOwner: true, backend: "aes-256-gcm" });
    host.querySelector("[data-secrets-recovery-toggle]").click();
    await flush();
    expect(host.querySelector("[data-secrets-recovery-unavailable]")).toBeTruthy();

    const hostWithKey = doc.createElement("div");
    renderRecoveryKeyRow(hostWithKey, {
      isOwner: true,
      onLoadRecoveryKey: async () => "AAAA-BBBB-CCCC",
    });
    hostWithKey.querySelector("[data-secrets-recovery-toggle]").click();
    await flush();
    expect(hostWithKey.querySelector("[data-secrets-recovery-key]").textContent).toBe("AAAA-BBBB-CCCC");
  });

  test("mountVaultPanel uses /api/secrets strictly, clears input, and fails closed on 401/403", async () => {
    resetDOM();
    const calls = [];
    const store = [{ key: "OPENAI_KEY", maskedValue: "sk-••••1234", source: "vault" }];
    const shell = createMockShell({
      async apiFetch(path, opts) {
        calls.push({ path, method: opts?.method || "GET", body: opts?.body ? JSON.parse(opts.body) : undefined });
        if (path === "/api/secrets" && (!opts?.method || opts.method === "GET")) {
          return { secrets: [...store], backend: "aes-256-gcm", count: store.length };
        }
        if (path === "/api/secrets" && opts?.method === "POST") {
          const parsed = JSON.parse(opts.body);
          store.push({ key: parsed.key, maskedValue: "••••••••", source: "vault" });
          return { ok: true, key: parsed.key, maskedValue: "••••••••" };
        }
        if (path.startsWith("/api/secrets?key=") && opts?.method === "DELETE") {
          const k = decodeURIComponent(path.split("key=")[1]);
          const idx = store.findIndex((s) => s.key === k);
          if (idx >= 0) store.splice(idx, 1);
          return { ok: true, key: k };
        }
        if (path === "/api/p4/secrets/vault-selection") {
          return {
            selectionAvailable: true,
            keyPresent: true,
            primaryVaultName: "file",
            fileVaultKind: "pi.secrets.file-vault",
            secretValuesExposed: false,
          };
        }
        return {};
      },
    });

    const host = doc.createElement("div");
    mountVaultPanel(host, shell);
    await flush();
    expect(calls.slice(0, 2).map((c) => c.path)).toEqual(["/api/secrets", "/api/p4/secrets/vault-selection"]);
    expect(host.querySelector("[data-secrets-backend]").textContent).toBe("aes-256-gcm");
    expect(host.querySelector("[data-secrets-primary-vault]").textContent).toBe("file");
    expect(host.querySelector("[data-secrets-vault-status]").textContent).toBe("Open · key present");
    expect(host.textContent).not.toContain("default-file-vault");
    expect(host.querySelector('[data-secrets-row="OPENAI_KEY"]')).toBeTruthy();

    // Save a secret and confirm input cleared + no plaintext retained
    const kIn = host.querySelector("[data-secrets-key-input]");
    const vIn = host.querySelector("[data-secrets-value-input]");
    kIn.value = "NEW_TOKEN";
    kIn.dispatchEvent(new Event("input"));
    vIn.value = "super-secret-value-xyz";
    vIn.dispatchEvent(new Event("input"));
    host.querySelector("[data-secrets-save-btn]").click();
    await flush();
    expect(host.textContent).not.toContain("super-secret-value-xyz");
    expect(host.querySelector("[data-secrets-value-input]").value).toBe("");
    expect(host.querySelector('[data-secrets-row="NEW_TOKEN"]')).toBeTruthy();
    expect(calls.some((c) => c.path === "/api/secrets" && c.method === "POST")).toBe(true);

    // Delete with confirm
    host.querySelector('[data-secrets-delete="NEW_TOKEN"]').click();
    host.querySelector('[data-secrets-delete-confirm="NEW_TOKEN"]').click();
    await flush();
    expect(host.querySelector('[data-secrets-row="NEW_TOKEN"]')).toBeNull();
    expect(calls.some((c) => c.path === "/api/secrets?key=NEW_TOKEN" && c.method === "DELETE")).toBe(true);

    // Fail closed on 401
    const denied401 = doc.createElement("div");
    mountVaultPanel(
      denied401,
      createMockShell({
        async apiFetch() {
          const e = new Error("Unauthorized");
          e.status = 401;
          throw e;
        },
      }),
    );
    await flush();
    expect(denied401.querySelector("[data-secrets-denied]")).toBeTruthy();
    expect(denied401.querySelector("[data-secrets-key-input]")).toBeNull();

    // Fail closed on 403 from vault-selection even if /api/secrets succeeded
    const denied403 = doc.createElement("div");
    mountVaultPanel(
      denied403,
      createMockShell({
        async apiFetch(path) {
          if (path === "/api/p4/secrets/vault-selection") {
            const e = new Error("Forbidden");
            e.status = 403;
            throw e;
          }
          return { secrets: store, backend: "aes-256-gcm", count: store.length };
        },
      }),
    );
    await flush();
    expect(denied403.querySelector("[data-secrets-denied]")).toBeTruthy();
    expect(denied403.querySelector('[data-secrets-row="OPENAI_KEY"]')).toBeNull();
  });

  test("mountVaultPanel renders absent, closed, open, and missing-key metadata honestly and replaces stale primary on refresh", async () => {
    resetDOM();
    let runtimeVaultOpen = false;
    let nextMeta = null;
    const shell = createMockShell({
      async apiFetch(path) {
        if (path === "/api/secrets") {
          runtimeVaultOpen = true;
          return {
            secrets: [{ key: "OPENAI_KEY", maskedValue: "sk-••••1234", source: "vault" }],
            backend: "file",
            count: 1,
          };
        }
        if (path === "/api/p4/secrets/vault-selection") {
          if (nextMeta instanceof Error) throw nextMeta;
          if (nextMeta !== null) return nextMeta;
          return runtimeVaultOpen
            ? {
                selectionAvailable: true,
                keyPresent: true,
                primaryVaultName: "file",
                fileVaultKind: "pi.secrets.file-vault",
                secretValuesExposed: false,
              }
            : {
                selectionAvailable: false,
                keyPresent: false,
                primaryVaultName: "",
                fileVaultKind: "pi.secrets.file-vault",
                secretValuesExposed: false,
              };
        }
        return {};
      },
    });

    const host = doc.createElement("div");
    const dispose = mountVaultPanel(host, shell);
    await flush();
    // Initial /api/secrets opened the runtime vault before vault-selection ran.
    expect(host.querySelector("[data-secrets-primary-vault]").textContent).toBe("file");
    expect(host.querySelector("[data-secrets-vault-status]").textContent).toBe("Open · key present");
    expect(host.textContent).not.toContain("valid");

    // Open with missing key
    nextMeta = {
      selectionAvailable: true,
      keyPresent: false,
      primaryVaultName: "file",
      fileVaultKind: "pi.secrets.file-vault",
      secretValuesExposed: false,
    };
    host.querySelector("[data-secrets-refresh]").click();
    await flush();
    expect(host.querySelector("[data-secrets-primary-vault]").textContent).toBe("file");
    expect(host.querySelector("[data-secrets-vault-status]").textContent).toBe("Open · key missing");

    // Open with blank primaryVaultName never fabricates a vault name
    nextMeta = {
      selectionAvailable: true,
      keyPresent: true,
      primaryVaultName: "",
      fileVaultKind: "pi.secrets.file-vault",
      secretValuesExposed: false,
    };
    host.querySelector("[data-secrets-refresh]").click();
    await flush();
    expect(host.querySelector("[data-secrets-primary-vault]")).toBeNull();
    expect(host.querySelector("[data-secrets-vault-status]").textContent).toBe("Open · key present");

    // Closed vault hides primary name even if a stray value is present
    nextMeta = {
      selectionAvailable: false,
      keyPresent: false,
      primaryVaultName: "should-not-display",
      fileVaultKind: "pi.secrets.file-vault",
      secretValuesExposed: false,
    };
    host.querySelector("[data-secrets-refresh]").click();
    await flush();
    expect(host.querySelector("[data-secrets-primary-vault]")).toBeNull();
    expect(host.querySelector("[data-secrets-vault-status]").textContent).toBe("Not open");
    expect(host.textContent).not.toContain("should-not-display");

    // Open again, then refresh when metadata endpoint errors: stale primary is replaced, list stays usable
    nextMeta = {
      selectionAvailable: true,
      keyPresent: true,
      primaryVaultName: "file",
      fileVaultKind: "pi.secrets.file-vault",
      secretValuesExposed: false,
    };
    host.querySelector("[data-secrets-refresh]").click();
    await flush();
    expect(host.querySelector("[data-secrets-primary-vault]").textContent).toBe("file");

    nextMeta = new Error("metadata service down");
    host.querySelector("[data-secrets-refresh]").click();
    await flush();
    expect(host.querySelector("[data-secrets-primary-vault]")).toBeNull();
    expect(host.querySelector("[data-secrets-vault-status]").textContent).toBe("Metadata unavailable");
    expect(host.querySelector('[data-secrets-row="OPENAI_KEY"]')).toBeTruthy();

    // Absent selectionAvailable field also reports unavailable without inventing a name
    nextMeta = {};
    host.querySelector("[data-secrets-refresh]").click();
    await flush();
    expect(host.querySelector("[data-secrets-primary-vault]")).toBeNull();
    expect(host.querySelector("[data-secrets-vault-status]").textContent).toBe("Metadata unavailable");
    dispose();
  });

  test("SSH and Backup panels display policy and placed-path notes", async () => {
    resetDOM();
    const sshHost = doc.createElement("div");
    mountSshPanel(
      sshHost,
      createMockShell({
        async apiFetch(path) {
          if (path === "/api/ssh/hosts") return { hosts: [] };
          if (path === "/api/ssh/config-hosts") return { hosts: [{ alias: "prod", hostname: "10.0.0.1", user: "ops", port: 22 }] };
          return {};
        },
      }),
    );
    await flush();
    expect(sshHost.querySelector("[data-ssh-policy-path]").textContent).toContain("~/.ssh/config");

    const backupHost = doc.createElement("div");
    mountBackupPanel(
      backupHost,
      createMockShell({
        async apiFetch(path) {
          if (path.startsWith("/api/backup/settings")) {
            return { ok: true, enabled: true, canManage: true, target: { type: "folder", settings: { machine: "box", path: "/backups/pig-roam" } } };
          }
          if (path.startsWith("/api/backup/sessions")) return { rows: [] };
          return { commands: [] };
        },
      }),
    );
    await flush();
    expect(backupHost.querySelector("[data-backup-placed-path]").textContent).toContain("/backups/pig-roam");
    expect(backupHost.querySelector("[data-backup-policy-note]")).toBeTruthy();
  });
});
