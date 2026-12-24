import { describe, expect, it } from "bun:test";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import {
  CONTROL_APPLY_TOOL,
  CONTROL_RESTART_TOOL,
  controlApplyWords,
  controlRestartWords,
  controlSwitchWords,
  createControlPanel,
  renderControlToolCard,
} from "./control-cards.ts";
import { HARNESS_MESSAGES, SUBAGENTS_MESSAGES } from "./messages.ts";
import { createEnvironmentsPanel } from "./environments-panel.ts";
import { createHarnessPanel, HARNESS_OPEN_TOOL, renderHarnessOpenCard } from "./harness-cards.ts";
import { createHostBridgePanel } from "./host-bridge-panel.ts";
import {
  createSubagentsPanel,
  renderSubagentTitleBreadcrumb,
  renderSubagentToolCard,
  SUBAGENT_TOOL,
  wordsOfSubagentCall,
} from "./subagents-bar.ts";
import { safeUrl } from "./types.ts";

async function flush() {
  await Promise.resolve();
  await Promise.resolve();
  await new Promise((r) => setTimeout(r, 0));
}

describe("gui-subagents-ops", () => {
  it("guards URLs strictly", () => {
    expect(safeUrl("/plugins/@pig-roam/gui-subagents-ops/assets/styles.css")).toBe(
      "/plugins/@pig-roam/gui-subagents-ops/assets/styles.css",
    );
    expect(safeUrl("https://example.com/a.css")).toBe("https://example.com/a.css");
    expect(safeUrl("//evil.example/a.css")).toBeNull();
    expect(safeUrl("/\\evil.example/a.css")).toBeNull();
    expect(safeUrl("/plugins/\na.css")).toBeNull();
    expect(safeUrl("javascript:alert(1)")).toBeNull();
    expect(safeUrl("vbscript:msgbox(1)")).toBeNull();
    expect(safeUrl("data:text/css,body{}")).toBeNull();
  });

  it("subagents bar collapses, filters, focuses, stops, and archives", async () => {
    createTestDOM();
    const calls = [];
    const shell = createMockShell({
      async apiFetch(path, opts) {
        calls.push({ path, method: opts?.method || "GET", body: opts?.body });
        if (path === "/api/runs") {
          return {
            runs: [
              { id: "run-1", conversationId: "conv-1", title: "reviewer", model: "m-1", status: "running" },
              { id: "run-2", conversationId: "conv-2", title: "tests", model: "m-2", status: "idle" },
            ],
          };
        }
        if (path === "/api/workers") {
          return { enabled: true, kinds: ["session"], activeWorkers: 2, idleMs: 60000 };
        }
        if (path === "/api/chat/stop") {
          return { ok: true, stopped: 1 };
        }
        if (path.includes("/archive")) {
          return { ok: true };
        }
        return {};
      },
    });

    const focused = [];
    const panel = createSubagentsPanel({
      shell,
      onFocusAgent: (ag) => focused.push(ag),
    });
    document.body.appendChild(panel.element);
    await panel.refresh();
    await flush();

    // Renders both rows and active chip
    expect(panel.element.querySelectorAll("[data-subagents-row]").length).toBe(2);
    expect(panel.element.querySelector("[data-subagents-chip='reviewer']")).not.toBeNull();

    // Focus opens breadcrumb
    panel.element.querySelector("[data-subagents-focus='run-1']").click();
    expect(focused.length).toBe(1);
    expect(focused[0].conversation).toBe("conv-1");
    expect(panel.element.querySelector("[data-subagent-title='conv-1']")).not.toBeNull();

    // Stop calls POST /api/chat/stop
    panel.element.querySelector("[data-subagents-stop='run-1']").click();
    await flush();
    expect(calls.some((c) => c.path === "/api/chat/stop" && c.method === "POST")).toBe(true);
    expect(panel.element.querySelector("[data-subagents-stop='run-1']")).toBeNull();

    // Collapse hides the list
    panel.element.querySelector("[data-subagents-toggle]").click();
    expect(panel.element.querySelector("[data-subagents-list]").hidden).toBe(true);
    panel.element.querySelector("[data-subagents-toggle]").click();
    expect(panel.element.querySelector("[data-subagents-list]").hidden).toBe(false);

    panel.dispose();
  });

  it("keeps run-only rows distinct from durable conversations and handles a missed stop", async () => {
    createTestDOM();
    let stopCount = 0;
    let focused = false;
    const shell = createMockShell({
      async apiFetch(path) {
        if (path === "/api/runs") return { runs: [
          { id: "run-9", label: "Review changes", harness: "agent", status: "running" },
          { id: " ", label: "Missing ID", status: "running" },
        ] };
        if (path === "/api/chat/stop") {
          stopCount++;
          return { ok: true, stopped: 0 };
        }
        return {};
      },
    });
    const panel = createSubagentsPanel({ shell, onFocusAgent: () => { focused = true; } });
    await panel.refresh();
    const root = panel.element;
    expect(root.textContent).toContain("Review changes");
    root.querySelector("[data-subagents-focus='run-9']").click();
    expect(focused).toBe(false);
    expect(root.querySelector("[data-subagents-archive-row]")).toBeNull();
    root.querySelector("[data-subagents-stop='run-9']").click();
    await flush();
    expect(root.querySelector('[role="alert"]').textContent).toContain("not stopped");
    expect(root.querySelector("[data-subagents-stop='run-9']")).not.toBeNull();
    root.querySelectorAll("[data-subagents-stop]")[1].click();
    await flush();
    expect(stopCount).toBe(1);
    panel.dispose();
  });

  it("renders subagent tool card and breadcrumb", () => {
    createTestDOM();
    expect(wordsOfSubagentCall({ id: "1", name: SUBAGENT_TOOL, status: "done", args: { action: "spawn", name: "alpha" } })).toEqual({
      verb: "Started subagent",
      name: "alpha",
      spawn: true,
    });
    expect(wordsOfSubagentCall({ id: "2", name: SUBAGENT_TOOL, status: "done", args: '{"action":"stop","name":"beta","archive":true}' })).toEqual({
      verb: "Archived",
      name: "beta",
      spawn: false,
    });

    const host = document.createElement("div");
    let opened = "";
    renderSubagentToolCard(
      host,
      {
        id: "t-1",
        name: SUBAGENT_TOOL,
        status: "running",
        args: { action: "spawn", name: "reviewer" },
        details: { conversation: "conv-r1" },
      },
      (c) => {
        opened = c;
      },
    );
    expect(host.textContent).toContain("Starting subagent");
    host.querySelector("[data-subagent-card-open='reviewer']").click();
    expect(opened).toBe("conv-r1");

    const crumbHost = document.createElement("div");
    let backed = false;
    renderSubagentTitleBreadcrumb(crumbHost, {
      sessionName: "Fix deploy",
      conversation: "conv-r1",
      agentName: "reviewer",
      onBack: () => {
        backed = true;
      },
    });
    expect(crumbHost.textContent).toContain("Fix deploy");
    expect(crumbHost.textContent).toContain("reviewer");
    crumbHost.querySelector("[data-subagent-back]").click();
    expect(backed).toBe(true);
  });

  it("control panel shows status and applies plugin changes, plus control cards", async () => {
    createTestDOM();
    const calls = [];
    const shell = createMockShell({
      async apiFetch(path, opts) {
        calls.push({ path, method: opts?.method || "GET" });
        if (path === "/api/control/plugins") {
          return {
            owner: true,
            plugins: [{ id: "p1", name: "demo" }],
            marks: { dirty: ["p1"], install: [], base: [] },
            failures: [],
            problems: [],
            lastApply: null,
          };
        }
        if (path === "/api/p4/control/tools") {
          return {
            plugin: "pi.control",
            contractName: "pi.control.plugins",
            applyTool: CONTROL_APPLY_TOOL,
            restartTool: CONTROL_RESTART_TOOL,
            messageCount: 9,
            defaultState: "running",
            restartedText: "Restarted",
          };
        }
        if (path === "/api/plugins/apply") {
          return { ok: true, reloadedPlugins: ["p1"], dirtyPlugins: [] };
        }
        return {};
      },
    });

    const panel = createControlPanel(shell);
    document.body.appendChild(panel.element);
    await panel.refresh();
    await flush();

    expect(panel.element.querySelector("[data-control-dirty='1']")).not.toBeNull();
    panel.element.querySelector("[data-control-apply]").click();
    await flush();
    expect(calls.some((c) => c.path === "/api/plugins/apply" && c.method === "POST")).toBe(true);
    expect(panel.element.querySelector("[data-control-status]").textContent).toContain("1 reloaded");

    expect(controlApplyWords("done")).toBe("Applied plugin changes");
    expect(controlApplyWords("error")).toBe("Apply failed");
    expect(controlRestartWords("running")).toBe("Restarting the server");

    const cardHost = document.createElement("div");
    renderControlToolCard(
      cardHost,
      { id: "c1", name: CONTROL_APPLY_TOOL, status: "error", error: "bad syntax\nline 2" },
      "apply",
    );
    expect(cardHost.textContent).toContain("Apply failed");
    expect(cardHost.textContent).toContain("bad syntax");
    panel.dispose();
  });

  it("control panel counts and names the failing plugins of every host", async () => {
    createTestDOM();
    const shell = createMockShell({
      async apiFetch(path) {
        if (path !== "/api/control/plugins") return {};
        return {
          owner: true,
          plugins: [],
          marks: { dirty: [], install: [], base: [] },
          failures: [{ host: { kind: "server" }, failed: [
            { plugin: "@t/bad", lines: ["It called process.exit(3)", "    at server.ts:2"] },
            { plugin: "@t/typo", lines: ["worker.ts:1: error"] },
          ] }],
          problems: [],
          lastApply: null,
        };
      },
    });
    const panel = createControlPanel(shell);
    document.body.appendChild(panel.element);
    await panel.refresh();
    await flush();
    expect(panel.element.querySelector("[data-control-failures='2']")).not.toBeNull();
    const lines = [...panel.element.querySelector(".pso-error-list").children].map((li) => li.textContent);
    expect(lines).toEqual(["@t/bad: It called process.exit(3)", "@t/typo: worker.ts:1: error"]);
    panel.dispose();
  });

  it("harness open card shows allowed/denied states and lists things", async () => {
    createTestDOM();
    const cardHost = document.createElement("div");
    let openedTarget = null;
    renderHarnessOpenCard(
      cardHost,
      {
        id: "h1",
        name: HARNESS_OPEN_TOOL,
        status: "done",
        args: { thing: "thing-1" },
        details: { to: { name: "Anna" } },
      },
      {
        name: "Release checklist",
        letIn: true,
        onOpenThing: (t) => {
          openedTarget = t;
        },
      },
    );
    expect(cardHost.textContent).toContain("Release checklist");
    expect(cardHost.textContent).toContain("shown to Anna");
    cardHost.querySelector("[data-things-shown-open]").click();
    expect(openedTarget?.thing).toBe("thing-1");

    const deniedHost = document.createElement("div");
    renderHarnessOpenCard(
      deniedHost,
      { id: "h2", name: HARNESS_OPEN_TOOL, status: "done", args: { thing: "secret-1" } },
      { letIn: false },
    );
    expect(deniedHost.textContent).toContain("Showed something");
    expect(deniedHost.textContent).toContain("Not available");
    expect(deniedHost.querySelector("[data-things-shown-open]")).toBeNull();

    const shell = createMockShell({
      async apiFetch(path) {
        if (path === "/api/p4/harness/tools") {
          return {
            plugin: "p4.harness",
            replyTool: "reply",
            subagentTool: "subagent",
            openTool: HARNESS_OPEN_TOOL,
            removeTool: "p4__things__workspace__remove",
            renameTool: "p4__things__workspace__rename",
            messageCount: 12,
            allowedCleared: false,
            allowedCodemode: true,
            allowedToolNames: ["read", "write"],
            checkedTool: "read",
            replyExtensionActive: true,
          };
        }
        if (path === "/api/things") {
          return { things: [{ id: "t-1", name: "Roadmap", kind: "note", workspace: "ws-1" }] };
        }
        return {};
      },
    });
    const panel = createHarnessPanel(shell, (t) => {
      openedTarget = t;
    });
    await panel.refresh();
    await flush();
    expect(panel.element.querySelector("[data-harness-thing='t-1']")).not.toBeNull();
    panel.element.querySelector("[data-harness-open='t-1']").click();
    expect(openedTarget?.thing).toBe("t-1");
    panel.dispose();
  });

  it("environments panel lists local + SSH hosts and tracks selection", async () => {
    createTestDOM();
    const shell = createMockShell({
      async apiFetch(path) {
        if (path === "/api/p4/environments/local") {
          return {
            plugin: "pi.environments",
            thisDeviceKind: "this-device",
            thisDeviceFilesID: "local-files",
            thisDeviceRoot: "/",
            machineInterface: "machine.v1",
            machineSettingsRegistry: "settings",
            machineHostsRegistry: "hosts",
            machineEnvsRegistry: "envs",
            machineProcessesRegistry: "procs",
            tickRungs: ["read", "use", "work"],
            localModeKind: "local",
            localModeValid: true,
            envVarsDumped: false,
          };
        }
        if (path === "/api/ssh/hosts") {
          return {
            hosts: [{ id: "ssh-1", alias: "builder", hostname: "build.example", user: "dev", port: 2222 }],
            count: 1,
          };
        }
        if (path === "/api/p4/ssh/targets") {
          return { targets: [{ alias: "builder", argv: ["ssh", "builder"] }] };
        }
        return {};
      },
    });

    const selected = [];
    const panel = createEnvironmentsPanel(shell, { onSelect: (m) => selected.push(m) });
    document.body.appendChild(panel.element);
    await panel.refresh();
    await flush();

    expect(panel.element.querySelector("[data-environment-row='this-device']")).not.toBeNull();
    expect(panel.element.querySelector("[data-environment-row='ssh-1']")).not.toBeNull();

    panel.element.querySelector("[data-environment-select='ssh-1']").click();
    expect(panel.getSelectedId()).toBe("ssh-1");
    expect(shell.getState().selectedMachineId).toBe("ssh-1");
    expect(selected[0].label).toBe("builder");
    panel.dispose();
  });

  it("host-bridge panel displays conformance spec and revokes sign-ins", async () => {
    createTestDOM();
    const calls = [];
    const shell = createMockShell({
      async apiFetch(path, opts) {
        calls.push({ path, method: opts?.method || "GET" });
        if (path.startsWith("/api/p4/host-bridge/spec")) {
          return {
            plugin: "pi.host-bridge",
            spec: "host-bridge",
            version: 1,
            hostMessageCount: 6,
            pageMessageCount: 5,
            routeKeyCount: 4,
            traceCount: 3,
            windowTraceCount: 2,
            safeAreaProperties: ["--safe-top", "--safe-bottom"],
            interactiveSelectorCount: 8,
            routeKeyProbe: "/w/pi/view/things.what",
            routeKeyValid: true,
          };
        }
        if (path.startsWith("/api/me/sign-ins?limit=")) {
          return {
            ownSignIn: "s-current",
            rows: [
              { id: "s-current", provider: "passkey", label: "MacBook", kind: "browser", created: 1, lastUsed: Date.now() },
              { id: "s-other", provider: "passkey", label: "Phone", kind: "app", created: 1, lastUsed: Date.now() - 120000 },
            ],
            moreAfter: false,
          };
        }
        if (path === "/api/me/sign-ins/s-other" && opts?.method === "DELETE") {
          return { ok: true, revoked: true };
        }
        return {};
      },
    });

    const panel = createHostBridgePanel(shell);
    document.body.appendChild(panel.element);
    await panel.refresh();
    await flush();

    expect(panel.element.querySelector("[data-host-bridge-probe-result='true']")).not.toBeNull();
    expect(panel.element.querySelector("[data-signin-row='s-current']")).not.toBeNull();
    expect(panel.element.querySelector("[data-signin-revoke='s-current']")).toBeNull();

    panel.element.querySelector("[data-signin-revoke='s-other']").click();
    await flush();
    expect(calls.some((c) => c.path === "/api/me/sign-ins/s-other" && c.method === "DELETE")).toBe(true);
    expect(panel.element.querySelector("[data-signin-row='s-other']")).toBeNull();
    expect(panel.element.querySelector("[data-host-bridge-status]").textContent).toContain("revoked");
    panel.dispose();
  });

  it("all subagents_ops panels fail closed and clear stale state on 401/403", async () => {
    createTestDOM();
    const err403 = Object.assign(new Error("403 forbidden"), { status: 403 });
    const deniedShell = createMockShell({
      async apiFetch() {
        throw err403;
      },
    });

    const sub = createSubagentsPanel({
      shell: deniedShell,
      initialAgents: [{ id: "r1", conversation: "c1", name: "stale", runKind: "idle" }],
    });
    await sub.refresh();
    expect(sub.element.querySelectorAll("[data-subagents-row]").length).toBe(0);
    expect(sub.element.querySelector('[role="alert"]').textContent).toContain("403");
    sub.dispose();

    const ctrl = createControlPanel(deniedShell);
    await ctrl.refresh();
    expect(ctrl.element.querySelector("[data-control-apply]").disabled).toBe(true);
    expect(ctrl.element.querySelector("[data-control-restart]").disabled).toBe(true);
    expect(ctrl.element.querySelector('[role="alert"]').textContent).toContain("403");
    ctrl.dispose();

    const harn = createHarnessPanel(deniedShell);
    await harn.refresh();
    expect(harn.element.querySelectorAll("[data-harness-thing]").length).toBe(0);
    expect(harn.element.querySelector('[role="alert"]').textContent).toContain("403");
    harn.dispose();

    const env = createEnvironmentsPanel(deniedShell);
    await env.refresh();
    expect(env.element.querySelectorAll("[data-environment-row]").length).toBe(0);
    expect(env.element.querySelector('[role="alert"]').textContent).toContain("403");
    env.dispose();

    // Host bridge must also fail closed when only fetchMySignIns returns 403
    const partialDeniedShell = createMockShell({
      async apiFetch(path) {
        if (path.startsWith("/api/p4/host-bridge/spec")) {
          return {
            plugin: "pi.host-bridge",
            spec: "host-bridge",
            version: 1,
            hostMessageCount: 6,
            pageMessageCount: 5,
            routeKeyCount: 4,
            traceCount: 3,
            windowTraceCount: 2,
            safeAreaProperties: [],
            interactiveSelectorCount: 8,
            routeKeyProbe: "/w/pi/view/things.what",
            routeKeyValid: true,
          };
        }
        throw err403;
      },
    });
    const hb = createHostBridgePanel(partialDeniedShell);
    await hb.refresh();
    expect(hb.element.querySelector("[data-host-bridge-probe-btn]")).toBeNull();
    expect(hb.element.querySelector('[role="alert"]').textContent).toContain("403");
    hb.dispose();
  });

  it("Wave 19C whole-message control, subagent, and harness helpers format cleanly", () => {
    expect(controlSwitchWords(["pi.ssh"], false, "running")).toBe("Turning off pi.ssh");
    expect(controlSwitchWords(["pi.ssh"], false, "done")).toBe("Turned off pi.ssh");
    expect(controlSwitchWords(["a", "b", "c"], true, "done")).toBe("Turned on 3 plugins");
    expect(SUBAGENTS_MESSAGES.summaryLabel("Subagents", ["2 running", "1 failed"])).toBe(
      "Subagents: 2 running, 1 failed",
    );
    expect(SUBAGENTS_MESSAGES.calls(1, "later")).toBe("called a subagent");
    expect(SUBAGENTS_MESSAGES.calls(1200, "first")).toBe("Called subagents 1,200 times");
    expect(HARNESS_MESSAGES.cardRemovedPlace).toBe("Deleted a place");
  });
});
