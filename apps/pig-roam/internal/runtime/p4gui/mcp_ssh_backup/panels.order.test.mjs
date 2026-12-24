// SPDX-License-Identifier: MIT
import { describe, expect, test } from "bun:test";
import { createTestDOM } from "../dom_test_helper.mjs";
import { mountBackupPanel } from "./backup-panel.ts";
import { mountMcpPanel } from "./mcp-panel.ts";
import { mountSshPanel } from "./ssh-panel.ts";
import { mountVaultPanel } from "./vault_settings.ts";

const settle = async () => { for (let i = 0; i < 12; i++) await Promise.resolve(); };

// A shell whose answers the test gives by hand, in any order.
function manual(mount) {
  createTestDOM();
  const box = document.createElement("div");
  document.body.append(box);
  const calls = [];
  const shell = {
    getState: () => ({ isOwner: true, activeWorkspace: "", cwd: "/w" }),
    apiFetch: (path, opts) => new Promise((resolve, reject) => calls.push({ path, method: opts?.method ?? "GET", body: opts?.body, resolve, reject })),
  };
  const stop = mount(box, shell);
  const find = (part, method = "GET") => calls.filter((c) => !c.done && c.method === method && c.path.includes(part));
  const t = {
    calls, box, stop, find,
    $: (sel) => box.querySelector(sel),
    async answer(part, value, { method = "GET", at = 0 } = {}) {
      const call = find(part, method)[at];
      if (!call) throw new Error(`no ${method} ${part} is waiting`);
      call.done = true;
      if (value instanceof Error) call.reject(value); else call.resolve(value);
      await settle();
    },
    type(sel, value) {
      const input = t.$(sel);
      input.value = value;
      input.dispatchEvent(new Event("input"));
    },
  };
  return t;
}

describe("backup panel", () => {
  const settings = (extra = {}) => ({ enabled: false, canManage: true, target: { settings: { machine: "nas", path: "/old" } }, ...extra });
  const loaded = async (t, value = settings()) => {
    await t.answer("/api/backup/settings", value);
    await t.answer("/api/backup/sessions", { rows: [] });
    await t.answer("/api/p4/backup/commands", {});
  };

  test("the list of an earlier filter never replaces the chosen one", async () => {
    const t = manual(mountBackupPanel);
    await loaded(t);
    for (const state of ["paused", "stopped"]) {
      const select = t.$("[data-backup-state-filter]");
      select.value = state;
      select.dispatchEvent(new Event("change"));
      await settle();
    }
    for (const state of ["stopped", "paused"]) {
      await t.answer(`state=${state}`, { rows: [{ session: state, name: `${state} session`, state }] });
      await t.answer("/api/backup/settings", settings(), { at: state === "stopped" ? 1 : 0 });
      await t.answer("/api/p4/backup/commands", {}, { at: state === "stopped" ? 1 : 0 });
    }
    expect(t.box.textContent).toContain("stopped session");
    expect(t.box.textContent).not.toContain("paused session");
  });

  test("a refresh keeps a pasted bundle, a typed folder and the focus", async () => {
    const t = manual(mountBackupPanel);
    await loaded(t);
    t.type("[data-backup-bundle-input]", "{pasted");
    const pasted = t.$("[data-backup-bundle-input]");
    t.type("[data-backup-folder]", "/new/place");
    t.$("[data-backup-folder]").focus();
    t.$("[data-backup-refresh]").click();
    await settle();
    await loaded(t);
    expect(t.$("[data-backup-bundle-input]")).toBe(pasted);
    expect(pasted.value).toBe("{pasted");
    expect(t.$("[data-backup-folder]").value).toBe("/new/place");
    expect(document.activeElement).toBe(t.$("[data-backup-folder]"));
  });

  test("a failed save keeps the form and says why; a second click does not save twice", async () => {
    const t = manual(mountBackupPanel);
    await loaded(t);
    t.type("[data-backup-folder]", "/new/place");
    t.$("[data-backup-save-target]").click();
    t.$("[data-backup-save-target]").click();
    expect(t.find("/api/backup/settings", "PUT").length).toBe(1);
    await t.answer("/api/backup/settings", new Error("disk full"), { method: "PUT" });
    expect(t.$("[data-backup-error]").getAttribute("role")).toBe("alert");
    expect(t.$("[data-backup-error]").textContent).toContain("disk full");
    expect(t.$("[data-backup-folder]").value).toBe("/new/place");
    t.$("[data-backup-save-target]").click();
    await t.answer("/api/backup/settings", settings({ target: { settings: { machine: "nas", path: "/new/place" } } }), { method: "PUT" });
    expect(t.$("[data-backup-error]")).toBeNull();
    expect(t.$("[data-backup-placed-path]").textContent).toContain("/new/place");
  });

  test("backups cannot be turned on while nothing uploads", async () => {
    const t = manual(mountBackupPanel);
    await loaded(t);
    expect(t.$("[data-backup-enabled-toggle]").disabled).toBe(true);
    expect(t.box.textContent).toContain("Coming soon: backups can't be turned on yet.");
  });

  test("settings read before a change do not undo it", async () => {
    const t = manual(mountBackupPanel);
    await loaded(t, settings({ enabled: true }));
    t.$("[data-backup-refresh]").click();
    await settle();
    const toggle = t.$("[data-backup-enabled-toggle]");
    toggle.checked = false;
    toggle.dispatchEvent(new Event("change"));
    await t.answer("/api/backup/settings", settings({ enabled: false }), { method: "PUT" });
    await loaded(t, settings({ enabled: true }));
    expect(t.$("[data-backup-enabled-toggle]").checked).toBe(false);
    await loaded(t, settings({ enabled: false }));
    expect(t.$("[data-backup-enabled-toggle]").checked).toBe(false);
    expect(t.find("/api/backup").length).toBe(0);
  });
});

describe("drafts survive a refresh", () => {
  test("a new MCP server's fields", async () => {
    const t = manual((box, shell) => mountMcpPanel(box, shell, { initialMode: "server" }));
    const load = async () => { await t.answer("/api/mcp/servers", { servers: [] }); await t.answer("/api/mcp/config", { servers: [] }); };
    await load();
    const input = t.$("input");
    input.value = "draft";
    t.$("[data-mcp-refresh]").click();
    await settle();
    await load();
    expect(t.$("input")).toBe(input);
  });

  test("a new SSH host's fields", async () => {
    const t = manual((box, shell) => mountSshPanel(box, shell, { initialMode: "make" }));
    const load = async () => { await t.answer("/api/ssh/hosts", { hosts: [] }); await t.answer("/api/ssh/config-hosts", { hosts: [] }); };
    await load();
    const input = t.$("[data-ssh-alias]");
    input.value = "draft";
    t.$("[data-ssh-refresh]").click();
    await settle();
    await load();
    expect(t.$("[data-ssh-alias]")).toBe(input);
  });
});

describe("vault panel", () => {
  const list = (...keys) => ({ backend: "file", secrets: keys.map((key) => ({ key, maskedValue: "••••" })) });

  test("an inventory read before a save does not hide the saved secret", async () => {
    const t = manual(mountVaultPanel);
    t.type("[data-secrets-key-input]", "TOKEN");
    t.type("[data-secrets-value-input]", "s3cret");
    t.$("[data-secrets-save-btn]").click();
    await t.answer("/api/secrets", { ok: true, key: "TOKEN" }, { method: "POST" });
    await t.answer("/api/secrets", list("TOKEN"), { at: 1 });
    await t.answer("vault-selection", {}, { at: 1 });
    await t.answer("/api/secrets", list());
    await t.answer("vault-selection", {});
    expect(t.$('[data-secrets-row="TOKEN"]')).not.toBeNull();
    expect(t.box.textContent).not.toContain("s3cret");
  });

  test("an inventory that arrives keeps the focus in the field and the recovery row open", async () => {
    const t = manual(mountVaultPanel);
    await t.answer("/api/secrets", list());
    await t.answer("vault-selection", {});
    t.$("[data-secrets-recovery-toggle]").click();
    t.$("[data-secrets-refresh]").click();
    await settle();
    t.type("[data-secrets-value-input]", "typing");
    t.$("[data-secrets-value-input]").focus();
    await t.answer("/api/secrets", list("A"));
    await t.answer("vault-selection", {});
    expect(document.activeElement).toBe(t.$("[data-secrets-value-input]"));
    expect(document.activeElement.value).toBe("typing");
    expect(t.$("[data-secrets-recovery-unavailable]")).not.toBeNull();
  });
});
