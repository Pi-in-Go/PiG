import { beforeEach, describe, expect, test } from "bun:test";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { createAddressPanel } from "./address_panel.ts";
import { createPortsAddrApi } from "./api_client.ts";
import { createForwardsPanel } from "./forwards_panel.ts";
import {
  CLOSE_TOOL,
  LIST_TOOL,
  matchPortsToolAction,
  OPEN_TOOL,
  registerPortsToolCards,
  renderPortsToolCard,
} from "./tool_cards.ts";
import {
  classifyBindHost,
  ensureStylesheet,
  formatBytes,
  formatUptime,
  isAuthRefusal,
  safeExternalUrl,
  safeUrl,
  validateForwardId,
  validateForwardName,
  validateLocalHost,
  validatePortNumber,
} from "./types.ts";

function flush() {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

function httpErr(status, message) {
  const err = new Error(message);
  err.status = status;
  return err;
}

const SAMPLE_FORWARD_1 = {
  id: "pf_alpha",
  name: "Vite dev",
  localHost: "127.0.0.1",
  localPort: 5173,
  targetPort: 5173,
  url: "http://127.0.0.1:5173/",
  public: false,
  openedBy: "person",
  createdAt: "2026-01-01T00:00:00Z",
  updatedAt: "2026-01-01T00:00:00Z",
  probed: true,
  healthy: true,
  latencyMs: 3,
};

const SAMPLE_FORWARD_2 = {
  id: "pf_beta",
  name: "API preview",
  localHost: "::1",
  localPort: 8081,
  targetPort: 8080,
  url: "http://[::1]:8081/",
  public: true,
  openedBy: "agent",
  createdAt: "2026-01-01T00:00:00Z",
  updatedAt: "2026-01-01T00:00:00Z",
  probed: true,
  healthy: false,
  probeError: "connection refused",
};

const SAMPLE_HEALTH = {
  ok: true,
  service: "piggy",
  version: "0.2.0",
  build: "dev",
  cwd: "/workspace/demo",
  harnessCount: 3,
  activeRuns: 1,
  instance: "default",
  chordActive: true,
  durableActive: true,
};

const SAMPLE_RESOURCES = {
  goos: "darwin",
  goarch: "arm64",
  numCPU: 8,
  goroutines: 42,
  memAllocBytes: 12 * 1024 * 1024,
  memSysBytes: 64 * 1024 * 1024,
  uptimeMs: 3723000,
  activeRuns: 1,
  activeTerminals: 2,
  diskFreeBytes: 50 * 1024 * 1024 * 1024,
  diskTotalBytes: 200 * 1024 * 1024 * 1024,
};

describe("URL guard & stylesheet CSP hygiene", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("safeUrl allows same-origin /... and http(s):// and blocks dangerous schemes, //, /\\, and control chars", () => {
    expect(safeUrl("/plugins/@pig-roam/gui-ports-addr/assets/styles.css")).toBe(
      "/plugins/@pig-roam/gui-ports-addr/assets/styles.css",
    );
    expect(safeUrl("http://127.0.0.1:5173")).toBe("http://127.0.0.1:5173/");
    expect(safeUrl("https://example.ts.net:8443/app")).toBe("https://example.ts.net:8443/app");

    const blocked = [
      "/\\evil.com/x",
      "//evil.com/x",
      "vbscript:msgbox(1)",
      "VBSCRIPT:msgbox(1)",
      "javascript:alert(1)",
      "JAVASCRIPT:alert(1)",
      "data:text/html,<script>alert(1)</script>",
      "file:///etc/passwd",
      "http://127.0.0.1:3000/\nfoo",
      "/plugins/\rstyles.css",
      "/plugins/\u0000styles.css",
      "/plugins/\tstyles.css",
      "relative/path.css",
      "",
      null,
      undefined,
    ];
    for (const raw of blocked) {
      expect(safeUrl(raw)).toBeUndefined();
    }
  });

  test("safeExternalUrl rejects relative same-origin paths while allowing http(s)://", () => {
    expect(safeExternalUrl("http://127.0.0.1:3000/")).toBe("http://127.0.0.1:3000/");
    expect(safeExternalUrl("https://demo.local:8443/")).toBe("https://demo.local:8443/");
    expect(safeExternalUrl("/api/health")).toBeUndefined();
    expect(safeExternalUrl("/\\evil.com")).toBeUndefined();
    expect(safeExternalUrl("vbscript:alert(1)")).toBeUndefined();
    expect(safeExternalUrl("javascript:void(0)")).toBeUndefined();
  });

  test("ensureStylesheet deduplicates valid link and rejects unsafe hrefs", () => {
    const shell = createMockShell();
    ensureStylesheet(shell);
    ensureStylesheet(shell);
    const links = document.head.querySelectorAll("link");
    expect(links.length).toBe(1);
    expect(links[0].getAttribute("data-pig-roam-plugin-css")).toBe("@pig-roam/gui-ports-addr");
    expect(links[0].href).toBe("/plugins/@pig-roam/gui-ports-addr/assets/styles.css");

    for (const badHref of [
      "/\\evil.com/styles.css",
      "//evil.com/styles.css",
      "vbscript:alert(1)",
      "javascript:alert(1)",
      "data:text/css,body{}",
      "/plugins/\nstyles.css",
      "/plugins/\u0000styles.css",
    ]) {
      createTestDOM();
      ensureStylesheet(createMockShell({ pluginAssetUrl: () => badHref }));
      expect(document.head.querySelectorAll("link").length).toBe(0);
    }
  });
});

describe("validators & bind-host posture classification", () => {
  test("validatePortNumber strictly enforces integer range 1..65535", () => {
    expect(validatePortNumber(1)).toEqual({ ok: true, port: 1 });
    expect(validatePortNumber("3000")).toEqual({ ok: true, port: 3000 });
    expect(validatePortNumber(" 65535 ")).toEqual({ ok: true, port: 65535 });
    for (const bad of ["", "0", 0, "-1", -80, "65536", 65536, "1.5", "3000abc", "abc"]) {
      expect(validatePortNumber(bad).ok).toBe(false);
    }
  });

  test("validateLocalHost, validateForwardName, validateForwardId", () => {
    expect(validateLocalHost("")).toEqual({ ok: true, host: "127.0.0.1" });
    expect(validateLocalHost("127.0.0.1")).toEqual({ ok: true, host: "127.0.0.1" });
    expect(validateLocalHost("[::1]")).toEqual({ ok: true, host: "::1" });
    expect(validateLocalHost("0.0.0.0").ok).toBe(false);
    expect(validateLocalHost("example.com").ok).toBe(false);

    expect(validateForwardName("  Dev Server  ")).toEqual({ ok: true, name: "Dev Server" });
    expect(validateForwardName("x".repeat(41)).ok).toBe(false);
    expect(validateForwardName("bad\nname").ok).toBe(false);

    expect(validateForwardId("pf_abc-123.ok")).toBe(true);
    expect(validateForwardId("../etc")).toBe(false);
    expect(validateForwardId("")).toBe(false);
  });

  test("classifyBindHost honestly distinguishes loopback, Tailscale, LAN, wildcard, and remote", () => {
    expect(classifyBindHost("127.0.0.1").kind).toBe("loopback");
    expect(classifyBindHost("::1").kind).toBe("loopback");
    expect(classifyBindHost("localhost").kind).toBe("loopback");
    expect(classifyBindHost("100.88.12.34").kind).toBe("tailscale");
    expect(classifyBindHost("piggy.my-tailnet.ts.net").kind).toBe("tailscale");
    expect(classifyBindHost("192.168.1.42").kind).toBe("lan");
    expect(classifyBindHost("10.0.0.5").kind).toBe("lan");
    expect(classifyBindHost("172.20.1.9").kind).toBe("lan");
    expect(classifyBindHost("0.0.0.0").kind).toBe("wildcard");
    expect(classifyBindHost("::").kind).toBe("wildcard");
    expect(classifyBindHost("piggy.example.com").kind).toBe("remote");
    expect(classifyBindHost("").kind).toBe("unknown");
  });

  test("formatBytes and formatUptime handle valid and missing values", () => {
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(2048)).toBe("2.00 KiB");
    expect(formatBytes(undefined)).toBe("—");
    expect(formatUptime(5000)).toBe("5s");
    expect(formatUptime(3723000)).toBe("1h 2m");
    expect(formatUptime(undefined)).toBe("—");
  });

  test("isAuthRefusal detects 401 and 403", () => {
    expect(isAuthRefusal(httpErr(401, "unauthorized"))).toBe(true);
    expect(isAuthRefusal(httpErr(403, "forbidden"))).toBe(true);
    expect(isAuthRefusal(httpErr(500, "boom"))).toBe(false);
  });
});

describe("Port Forwards panel", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("lists forwards, shows probe status, blocks unsafe URLs, and copies safe URLs", async () => {
    const copied = [];
    const unsafeForward = {
      ...SAMPLE_FORWARD_1,
      id: "pf_evil",
      name: "Unsafe",
      localPort: 9999,
      url: "javascript:alert(1)",
    };
    const shell = createMockShell({
      async apiFetch(path) {
        if (path.startsWith("/api/ports/forwards")) {
          return { forwards: [SAMPLE_FORWARD_1, SAMPLE_FORWARD_2, unsafeForward], count: 3 };
        }
        return {};
      },
    });
    const container = document.createElement("div");
    createForwardsPanel(container, createPortsAddrApi(shell), {
      copyText: async (text) => {
        copied.push(text);
        return true;
      },
    });
    await flush();

    expect(container.querySelector('[data-gpa-forward-id="pf_alpha"]')).not.toBeNull();
    expect(container.textContent).toContain("Healthy (3ms)");
    expect(container.textContent).toContain("Unreachable");

    const openSafe = container.querySelector('a[data-gpa-open="pf_alpha"]');
    expect(openSafe).not.toBeNull();
    expect(openSafe.href).toBe("http://127.0.0.1:5173/");
    expect(openSafe.getAttribute("rel")).toBe("noopener noreferrer");

    // Unsafe URL MUST NOT render an <a> link.
    expect(container.querySelector('a[data-gpa-open="pf_evil"]')).toBeNull();
    expect(container.querySelector('[data-gpa-unsafe-url="pf_evil"]')).not.toBeNull();

    // Copy URL button calls clipboard adapter with validated URL.
    container.querySelector('[data-gpa-copy="pf_alpha"]').click();
    await flush();
    expect(copied).toEqual(["http://127.0.0.1:5173/"]);
    expect(container.textContent).toContain("Copied");
  });

  test("validates port range, detects duplicates, and creates a new forward", async () => {
    let forwards = [SAMPLE_FORWARD_1];
    const postBodies = [];
    const shell = createMockShell({
      async apiFetch(path, opts) {
        if (path.startsWith("/api/ports/forwards") && (!opts || opts.method === "GET")) {
          return { forwards, count: forwards.length };
        }
        if (path === "/api/ports/forwards" && opts?.method === "POST") {
          const body = JSON.parse(opts.body);
          postBodies.push(body);
          const created = {
            ...SAMPLE_FORWARD_1,
            id: "pf_created",
            localHost: body.localHost,
            localPort: body.localPort,
            targetPort: body.targetPort,
            name: body.name || "",
            url: `http://${body.localHost}:${body.localPort}/`,
            public: Boolean(body.public),
          };
          forwards = [...forwards, created];
          return { forward: created, forwards, count: forwards.length };
        }
        return {};
      },
    });
    const container = document.createElement("div");
    createForwardsPanel(container, createPortsAddrApi(shell));
    await flush();

    // Invalid port rejected client-side without POST.
    const setVal = (field, val) => {
      const inp = container.querySelector(`[data-gpa-input="${field}"]`);
      inp.value = val;
      inp.dispatchEvent(new Event("input"));
    };
    setVal("localPort", "70000");
    container.querySelector('[data-gpa-create-form="true"]').dispatchEvent(new Event("submit"));
    await flush();
    expect(postBodies.length).toBe(0);
    expect(container.querySelector('[role="alert"]').textContent).toContain("1 to 65535");

    // Duplicate (127.0.0.1, 5173) rejected before POST.
    setVal("localPort", "5173");
    container.querySelector('[data-gpa-create-form="true"]').dispatchEvent(new Event("submit"));
    await flush();
    expect(postBodies.length).toBe(0);
    expect(container.querySelector('[role="alert"]').textContent).toContain("already exists");

    // Valid new forward submits POST and updates list.
    setVal("localPort", "4173");
    setVal("targetPort", "4000");
    setVal("name", "Docs preview");
    container.querySelector('[data-gpa-create-form="true"]').dispatchEvent(new Event("submit"));
    await flush();
    expect(postBodies.length).toBe(1);
    expect(postBodies[0]).toEqual({
      localHost: "127.0.0.1",
      localPort: 4173,
      targetPort: 4000,
      name: "Docs preview",
      public: false,
      openedBy: "person",
      probe: false,
    });
    expect(container.querySelector('[data-gpa-forward-id="pf_created"]')).not.toBeNull();
  });

  test("stop/delete requires confirmation; cancel preserves entry, confirm sends DELETE /api/ports/forwards/<id>", async () => {
    const deletedPaths = [];
    let forwards = [SAMPLE_FORWARD_1, SAMPLE_FORWARD_2];
    const shell = createMockShell({
      async apiFetch(path, opts) {
        if (opts?.method === "DELETE") {
          deletedPaths.push(path);
          const id = path.split("/").pop();
          forwards = forwards.filter((f) => f.id !== id);
          return { deleted: id, forwards, count: forwards.length };
        }
        return { forwards, count: forwards.length };
      },
    });
    const container = document.createElement("div");
    createForwardsPanel(container, createPortsAddrApi(shell));
    await flush();

    // First click opens inline confirmation, does NOT delete yet.
    container.querySelector('[data-gpa-stop="pf_alpha"]').click();
    await flush();
    expect(deletedPaths.length).toBe(0);
    expect(container.querySelector('[data-gpa-confirm-stop="pf_alpha"]')).not.toBeNull();

    // Cancel keeps entry intact.
    container.querySelector('[data-gpa-confirm-cancel="pf_alpha"]').click();
    await flush();
    expect(deletedPaths.length).toBe(0);
    expect(container.querySelector('[data-gpa-forward-id="pf_alpha"]')).not.toBeNull();

    // Re-open confirm and press Confirm stop -> sends DELETE /api/ports/forwards/pf_alpha.
    container.querySelector('[data-gpa-stop="pf_alpha"]').click();
    await flush();
    container.querySelector('[data-gpa-confirm-yes="pf_alpha"]').click();
    await flush();
    expect(deletedPaths).toEqual(["/api/ports/forwards/pf_alpha"]);
    expect(container.querySelector('[data-gpa-forward-id="pf_alpha"]')).toBeNull();
    expect(container.querySelector('[data-gpa-forward-id="pf_beta"]')).not.toBeNull();
  });

  test("fails closed on 401 and 403: clears stale forwards, disables create/delete, renders role=alert", async () => {
    for (const status of [401, 403]) {
      createTestDOM();
      let mode = "ok";
      const shell = createMockShell({
        async apiFetch() {
          if (mode === "ok") return { forwards: [SAMPLE_FORWARD_1], count: 1 };
          throw httpErr(status, `HTTP ${status}`);
        },
      });
      const container = document.createElement("div");
      const handle = createForwardsPanel(container, createPortsAddrApi(shell));
      await flush();
      expect(container.querySelector('[data-gpa-forward-id="pf_alpha"]')).not.toBeNull();

      mode = "fail";
      await handle.refresh();
      await flush();

      // Stale forwards cleared.
      expect(container.querySelector('[data-gpa-forward-id="pf_alpha"]')).toBeNull();
      // Create button & inputs disabled.
      expect(container.querySelector('[data-gpa-create-submit="true"]').disabled).toBe(true);
      expect(container.querySelector('[data-gpa-input="localPort"]').disabled).toBe(true);
      expect(container.querySelector('[data-gpa-input="name"]').disabled).toBe(true);
      // No active delete buttons remain.
      expect(container.querySelectorAll('[data-gpa-stop]').length).toBe(0);
      // role=alert rendered with status code.
      const alert = container.querySelector('[role="alert"]');
      expect(alert).not.toBeNull();
      expect(alert.textContent).toContain(String(status));
    }
  });
});

describe("Local & Public Address inspector", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("renders honest origin posture, health, and resources without cloud relay claims", async () => {
    const shell = createMockShell({
      async apiFetch(path) {
        if (path === "/api/health") return SAMPLE_HEALTH;
        if (path === "/api/system/resources") return SAMPLE_RESOURCES;
        return {};
      },
    });
    const container = document.createElement("div");
    createAddressPanel(container, createPortsAddrApi(shell), {
      location: {
        origin: "http://100.88.1.2:4120",
        hostname: "100.88.1.2",
        host: "100.88.1.2:4120",
        protocol: "http:",
      },
    });
    await flush();

    expect(container.querySelector('[data-gpa-posture="tailscale"]')).not.toBeNull();
    expect(container.textContent).toContain("piggy");
    expect(container.textContent).toContain("0.2.0 (dev)");
    expect(container.textContent).toContain("darwin/arm64");
    expect(container.textContent).toContain("No built-in cloud relay");
    expect(container.textContent).not.toContain("Radius");
  });

  test("handles non-loopback liveness-only /api/health honestly", async () => {
    const shell = createMockShell({
      async apiFetch(path) {
        if (path === "/api/health") return { ok: true };
        if (path === "/api/system/resources") return SAMPLE_RESOURCES;
        return {};
      },
    });
    const container = document.createElement("div");
    createAddressPanel(container, createPortsAddrApi(shell), {
      location: {
        origin: "https://piggy.example.com",
        hostname: "piggy.example.com",
        host: "piggy.example.com",
        protocol: "https:",
      },
    });
    await flush();
    expect(container.textContent).toContain("liveness only");
  });

  test("fails closed on 401/403 by clearing stale health and resource cards and rendering role=alert", async () => {
    for (const status of [401, 403]) {
      createTestDOM();
      let mode = "ok";
      const shell = createMockShell({
        async apiFetch(path) {
          if (mode === "fail" && path === "/api/system/resources") {
            throw httpErr(status, `HTTP ${status}`);
          }
          if (path === "/api/health") return SAMPLE_HEALTH;
          if (path === "/api/system/resources") return SAMPLE_RESOURCES;
          return {};
        },
      });
      const container = document.createElement("div");
      const handle = createAddressPanel(container, createPortsAddrApi(shell), {
        location: { origin: "http://127.0.0.1:4120", hostname: "127.0.0.1", host: "127.0.0.1:4120", protocol: "http:" },
      });
      await flush();
      expect(container.querySelector('[data-gpa-card="health"]')).not.toBeNull();
      expect(container.querySelector('[data-gpa-card="resources"]')).not.toBeNull();

      mode = "fail";
      await handle.refresh();
      await flush();
      expect(container.querySelector('[data-gpa-card="health"]')).toBeNull();
      expect(container.querySelector('[data-gpa-card="resources"]')).toBeNull();
      const alert = container.querySelector('[role="alert"]');
      expect(alert).not.toBeNull();
      expect(alert.textContent).toContain(String(status));
    }
  });
});

describe("port forward tool cards & web.ts invariants", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("matchPortsToolAction and registerPortsToolCards handle list, open/forward, and close/stop", () => {
    expect(matchPortsToolAction(LIST_TOOL)).toBe("list");
    expect(matchPortsToolAction(OPEN_TOOL)).toBe("open");
    expect(matchPortsToolAction(CLOSE_TOOL)).toBe("close");
    expect(matchPortsToolAction("ports_forward")).toBe("open");
    expect(matchPortsToolAction("ports_stop")).toBe("close");
    expect(matchPortsToolAction("bash")).toBeNull();

    const cards = [];
    const host = {
      registerToolCard(spec) {
        cards.push(spec);
        return () => {};
      },
    };
    const dispose = registerPortsToolCards(host);
    expect(cards.length).toBe(3);
    expect(cards.some((c) => c.match(OPEN_TOOL))).toBe(true);
    expect(cards.some((c) => c.match(LIST_TOOL))).toBe(true);
    expect(cards.some((c) => c.match(CLOSE_TOOL))).toBe(true);
    dispose();
  });

  test("renderPortsToolCard renders safe link for open, blocks unsafe url, and renders close/list", async () => {
    const container = document.createElement("div");
    const copied = [];
    renderPortsToolCard(
      container,
      {
        id: "t1",
        name: OPEN_TOOL,
        status: "ok",
        args: { localPort: 3000, name: "Web" },
        result: "Forwarded at http://127.0.0.1:3000/",
      },
      "open",
      { copyText: async (txt) => { copied.push(txt); return true; } },
    );
    expect(container.textContent).toContain("Forwarded port");
    expect(container.textContent).toContain("Web · 127.0.0.1:3000");
    expect(container.querySelector('a[data-gpa-tool-open="t1"]').href).toBe("http://127.0.0.1:3000/");
    container.querySelector('[data-gpa-tool-copy="t1"]').click();
    await flush();
    expect(copied).toEqual(["http://127.0.0.1:3000/"]);

    // Unsafe URL in tool card is blocked.
    renderPortsToolCard(
      container,
      {
        id: "t2",
        name: OPEN_TOOL,
        status: "ok",
        args: { localPort: 3000, url: "javascript:alert(1)" },
      },
      "open",
    );
    expect(container.querySelector('a[data-gpa-tool-open="t2"]')).toBeNull();
    expect(container.querySelector('[data-gpa-tool-unsafe-url="t2"]')).not.toBeNull();

    // Close / stop card.
    renderPortsToolCard(
      container,
      {
        id: "t3",
        name: CLOSE_TOOL,
        status: "ok",
        args: { id: "pf_alpha" },
        result: "Stopped",
      },
      "close",
    );
    // JSON-stringified tool.args as emitted by runtime web_entry.go ToolCardSpec.
    renderPortsToolCard(
      container,
      {
        id: "t4",
        name: OPEN_TOOL,
        status: "ok",
        args: JSON.stringify({ localPort: 8080, name: "Vite", url: "http://127.0.0.1:8080/" }),
      },
      "open",
    );
    expect(container.textContent).toContain("Vite · 127.0.0.1:8080");
    expect(container.querySelector('a[data-gpa-tool-open="t4"]').href).toBe("http://127.0.0.1:8080/");

    // Malformed or non-object JSON-string args do not throw.
    renderPortsToolCard(
      container,
      {
        id: "t5",
        name: CLOSE_TOOL,
        status: "ok",
        args: "{bad-json",
      },
      "close",
    );
    expect(container.textContent).toContain("Closed a forward");
    renderPortsToolCard(
      container,
      {
        id: "t6",
        name: CLOSE_TOOL,
        status: "ok",
        args: "[1,2,3]",
      },
      "close",
    );
    expect(container.textContent).toContain("Closed a forward");
  });

  test("web.ts registers only inspector slot (orders 63-64), coding inspector tab, and tool cards", () => {
    const src = readFileSync(join(import.meta.dir, "web.ts"), "utf8");
    const slotMatches = [...src.matchAll(/slot:\s*"([^"]+)"/g)].map((m) => m[1]);
    expect(slotMatches).toEqual(["inspector", "inspector"]);
    for (const bad of ["layout", "chrome", "home", "sidebar", "transcript", "composer", "main", "settings"]) {
      expect(src.includes(`slot: "${bad}"`)).toBe(false);
    }
    const orderMatches = [...src.matchAll(/order:\s*(\d+)/g)].map((m) => Number(m[1]));
    for (const o of orderMatches) {
      expect(o).toBeGreaterThanOrEqual(63);
      expect(o).toBeLessThanOrEqual(64);
    }
    expect(src).toContain("registerCodingInspectorTab");
    expect(src).toContain("label: msg.hubLabel");
    expect(src).toContain("gui-ports-forwards");
    expect(src).toContain("gui-public-address");
    expect(src).toContain("registerPortsToolCards");
  });

  test("all plugin source files keep strict CSP hygiene and PiG Roam branding", () => {
    const dir = import.meta.dir;
    const forbiddenInline = "styl" + "e=";
    const forbidden = [
      forbiddenInline,
      "innerHTML",
      "outerHTML",
      "insertAdjacentHTML",
      "eval(",
      "new Function",
      "pi-roam",
      "Pi Roam",
      "Piggy",
      "~/.piggy",
      "~/.pi/p4",
      "Radius",
    ];
    for (const name of readdirSync(dir)) {
      if (name.endsWith(".test.mjs")) continue;
      if (!name.endsWith(".ts") && !name.endsWith(".css")) continue;
      const body = readFileSync(join(dir, name), "utf8");
      for (const bad of forbidden) {
        expect(body.includes(bad)).toBe(false);
      }
    }
  });
});
