import { beforeEach, describe, expect, test } from "bun:test";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { createDebugContextApi } from "./api_client.ts";
import {
  createContextToolsPanel,
  filterPromptSources,
  formatHandoffSummary,
  summarizeContextBudget,
} from "./context_tools.ts";
import {
  createModelToolsPanel,
  filterModels,
  parseContextTokens,
} from "./model_tools.ts";
import { createSessionInfoPanel, filterLogs, formatPromptChange, formatWaitingOn } from "./session_info.ts";
import {
  ensureStylesheet,
  formatBytes,
  formatContextWindow,
  formatDurationMs,
  isAuthRefusal,
  PLUGIN_ID,
  PLUGIN_PKG,
  safeExternalUrl,
  safeUrl,
} from "./types.ts";

function flush() {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

function httpErr(status, message) {
  const err = new Error(message);
  err.status = status;
  return err;
}

const SAMPLE_RUNS = {
  runs: [
    {
      id: "run-1",
      label: "Refactor auth",
      kind: "agent",
      harness: "pig",
      cwd: "/workspace/demo",
      status: "running",
      backgrounded: true,
      startedAt: "2026-12-20T19:00:00Z",
    },
    {
      id: "run-2",
      label: "Run tests",
      kind: "agent",
      harness: "pig",
      status: "done",
      backgrounded: false,
      startedAt: "2026-12-20T18:50:00Z",
      endedAt: "2026-12-20T18:51:00Z",
    },
  ],
  backgroundJobs: [],
  activeCount: 1,
};

const SAMPLE_WORKERS = {
  enabled: true,
  kinds: ["session"],
  activeWorkers: 2,
  idleMs: 300_000,
};

const SAMPLE_RESOURCES = {
  goos: "darwin",
  goarch: "arm64",
  numCPU: 10,
  goroutines: 42,
  memAllocBytes: 64 * 1024 * 1024,
  memSysBytes: 128 * 1024 * 1024,
  uptimeMs: 3_660_000,
  activeRuns: 1,
  activeTerminals: 3,
  diskFreeBytes: 50 * 1024 * 1024 * 1024,
  diskTotalBytes: 200 * 1024 * 1024 * 1024,
};

const SAMPLE_LOGS = {
  logs: [
    { id: 1, timestamp: "19:00:01", level: "info", source: "server", message: "PiG Roam server ready" },
    { id: 2, timestamp: "19:00:02", level: "warn", source: "worker", message: "Slow worker startup" },
    { id: 3, timestamp: "19:00:03", level: "error", source: "runs", message: "Upstream timeout on run-9" },
  ],
  count: 3,
};

const SAMPLE_PROMPT_SOURCES = {
  cwd: "/workspace/demo",
  agentsFiles: [
    { name: "AGENTS.md", path: "/workspace/demo/AGENTS.md", source: "project", bytes: 4000 },
    { name: "CLAUDE.md", path: "/workspace/demo/CLAUDE.md", source: "project", bytes: 1200 },
  ],
  skills: [
    {
      name: "deploy",
      description: "Deploy PiG Roam service",
      path: "/workspace/demo/.pig-roam/skills/deploy/SKILL.md",
      source: "project",
      disableModelInvocation: true,
    },
    {
      name: "review",
      description: "Code review checklist",
      path: "/workspace/demo/.pig-roam/skills/review/SKILL.md",
      source: "global",
    },
  ],
  templates: [
    {
      name: "bugfix",
      description: "Structured bugfix prompt",
      argumentHint: "<issue>",
      path: "/workspace/demo/.pig-roam/prompts/bugfix.md",
      source: "project",
    },
  ],
  counts: { agentsFiles: 2, skills: 2, templates: 1 },
};

const SAMPLE_PERMISSIONS = {
  ok: true,
  canSend: true,
  readOnly: false,
  isOwner: true,
  person: "alice",
};

const SAMPLE_MODELS = {
  models: [
    {
      id: "anthropic/claude-sonnet-4",
      provider: "anthropic",
      model: "claude-sonnet-4",
      context: "200K",
      contextWindow: 200_000,
      maxOut: "16K",
      thinking: true,
      images: true,
    },
    {
      id: "openai/gpt-4o-mini",
      provider: "openai",
      model: "gpt-4o-mini",
      context: "128K",
      contextWindow: 128_000,
      maxOut: "16K",
      thinking: false,
      images: true,
    },
    {
      id: "deepseek/deepseek-reasoner",
      provider: "deepseek",
      model: "deepseek-reasoner",
      context: "64K",
      contextWindow: 64_000,
      maxOut: "8K",
      thinking: true,
      images: false,
    },
    {
      id: "google/gemini-2.5-pro",
      provider: "google",
      model: "gemini-2.5-pro",
      context: "1M",
      maxOut: "64K",
      thinking: true,
      images: true,
    },
  ],
  count: 4,
  defaultModel: "anthropic/claude-sonnet-4",
};

const SAMPLE_TOOLS_POLICY = {
  ticks: {
    read: true,
    write: true,
    edit: true,
    bash: false,
    mcp: true,
  },
};

function makeRoutedShell(routes, overrides = {}) {
  return createMockShell({
    async apiFetch(path) {
      for (const [prefix, handler] of Object.entries(routes)) {
        if (path === prefix || path.startsWith(`${prefix}?`)) {
          return typeof handler === "function" ? handler(path) : handler;
        }
      }
      throw new Error(`Unexpected API route: ${path}`);
    },
    ...overrides,
  });
}

describe("debug_context URL guards, stylesheet hygiene & formatters", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("safeUrl and safeExternalUrl block /\\evil.com, //evil.com, control chars, javascript:, vbscript:, data:, file:", () => {
    const blocked = [
      "/\\evil.com",
      "/\\evil.com/path",
      "//evil.com",
      "//evil.com/styles.css",
      "\\evil.com",
      "javascript:alert(1)",
      "JAVASCRIPT:alert(1)",
      "vbscript:msgbox(1)",
      "data:text/html,<script>alert(1)</script>",
      "file:///etc/passwd",
      "https://example.com/\nfoo",
      "/plugins/\x00styles.css",
      "",
    ];
    for (const u of blocked) {
      expect(safeUrl(u)).toBeNull();
      expect(safeExternalUrl(u)).toBeNull();
    }
    expect(safeUrl("/plugins/@pig-roam/gui-debug-context/assets/styles.css")).toBe(
      "/plugins/@pig-roam/gui-debug-context/assets/styles.css",
    );
    expect(safeExternalUrl("/plugins/@pig-roam/gui-debug-context/assets/styles.css")).toBeNull();
    expect(safeExternalUrl("https://example.com/docs")).toBe("https://example.com/docs");
    expect(safeUrl("http://localhost:8080/status")).toBe("http://localhost:8080/status");
  });

  test("ensureStylesheet deduplicates link injection and rejects unsafe hrefs", () => {
    const shell = createMockShell();
    ensureStylesheet(shell);
    ensureStylesheet(shell);
    const links = document.head.querySelectorAll("link");
    expect(links.length).toBe(1);
    expect(links[0].getAttribute("data-pig-roam-plugin-css")).toBe(PLUGIN_PKG);
    expect(links[0].href).toBe(`/plugins/${PLUGIN_PKG}/assets/styles.css`);

    for (const badHref of [
      "/\\evil.com/styles.css",
      "//evil.com/styles.css",
      "javascript:alert(1)",
      "vbscript:msgbox(1)",
      "data:text/css,body{}",
      "/plugins/\nstyles.css",
    ]) {
      createTestDOM();
      ensureStylesheet(createMockShell({ pluginAssetUrl: () => badHref }));
      expect(document.head.querySelectorAll("link").length).toBe(0);
    }
  });

  test("formatters and isAuthRefusal work cleanly", () => {
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(2048)).toBe("2.0 KB");
    expect(formatBytes(64 * 1024 * 1024)).toBe("64.0 MB");
    expect(formatDurationMs(45_000)).toBe("45s");
    expect(formatDurationMs(300_000)).toBe("5m");
    expect(formatDurationMs(3_660_000)).toBe("1h 1m");
    expect(formatContextWindow(200_000)).toBe("200K");
    expect(formatContextWindow(1_000_000)).toBe("1M");
    expect(formatContextWindow(undefined, "128K")).toBe("128K");
    expect(isAuthRefusal(httpErr(401, "unauthorized"))).toBe(true);
    expect(isAuthRefusal(httpErr(403, "forbidden"))).toBe(true);
    expect(isAuthRefusal(httpErr(500, "boom"))).toBe(false);
  });
});

describe("Session Info panel & log filtering", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("filterLogs filters by level and text query", () => {
    expect(filterLogs(SAMPLE_LOGS.logs, { level: "all" }).length).toBe(3);
    expect(filterLogs(SAMPLE_LOGS.logs, { level: "error" }).map((l) => l.id)).toEqual([3]);
    expect(filterLogs(SAMPLE_LOGS.logs, { query: "worker" }).map((l) => l.id)).toEqual([2]);
    expect(filterLogs(SAMPLE_LOGS.logs, { level: "warn", query: "startup" }).map((l) => l.id)).toEqual([2]);
    expect(filterLogs(SAMPLE_LOGS.logs, { level: "info", query: "timeout" })).toEqual([]);
  });

  test("renders runtime summary, runs, logs, filters level/text, and refreshes manually", async () => {
    let calls = 0;
    const shell = makeRoutedShell({
      "/api/runs": SAMPLE_RUNS,
      "/api/workers": SAMPLE_WORKERS,
      "/api/system/resources": () => {
        calls += 1;
        return { ...SAMPLE_RESOURCES, goroutines: calls === 1 ? 42 : 55 };
      },
      "/api/logs": (path) => {
        if (path.includes("level=error")) {
          return { logs: SAMPLE_LOGS.logs.filter((l) => l.level === "error"), count: 1 };
        }
        return SAMPLE_LOGS;
      },
    });
    const panel = createSessionInfoPanel(createDebugContextApi(shell));
    await flush();

    expect(panel.element.querySelector("[data-gdc-metric-cpu]").textContent).toContain("10 CPU");
    expect(panel.element.querySelector("[data-gdc-metric-cpu]").textContent).toContain("42 goroutines");
    expect(panel.element.querySelector("[data-gdc-metric-mem]").textContent).toContain("64.0 MB");
    expect(panel.element.querySelector("[data-gdc-metric-workers]").textContent).toContain("2 active");
    expect(panel.element.querySelector("[data-gdc-metric-disk]").textContent).toContain("50.0 GB");
    expect(panel.element.querySelectorAll("[data-gdc-run-row]").length).toBe(2);
    expect(panel.element.querySelectorAll("[data-gdc-log-row]").length).toBe(3);

    // Filter by text client-side
    const search = panel.element.querySelector("[data-gdc-log-search]");
    search.value = "worker";
    search.dispatchEvent(new Event("input"));
    expect(panel.element.querySelectorAll("[data-gdc-log-row]").length).toBe(1);
    expect(panel.element.querySelector("[data-gdc-log-row]").textContent).toContain("Slow worker startup");

    // Clear text and filter by level=error (triggers /api/logs?limit=200&level=error)
    search.value = "";
    search.dispatchEvent(new Event("input"));
    const levelSel = panel.element.querySelector("[data-gdc-log-level]");
    levelSel.value = "error";
    levelSel.dispatchEvent(new Event("change"));
    await flush();
    expect(panel.element.querySelectorAll("[data-gdc-log-row]").length).toBe(1);
    expect(panel.element.querySelector("[data-gdc-log-row]").textContent).toContain("Upstream timeout");
    expect(panel.element.querySelector("[data-gdc-metric-cpu]").textContent).toContain("55 goroutines");

    panel.dispose();
  });

  test("fail-closed on 401 and 403 clears stale runs/logs and disables controls", async () => {
    for (const status of [401, 403]) {
      let deny = false;
      const shell = makeRoutedShell({
        "/api/runs": () => (deny ? Promise.reject(httpErr(status, `HTTP ${status}`)) : SAMPLE_RUNS),
        "/api/workers": () => (deny ? Promise.reject(httpErr(status, `HTTP ${status}`)) : SAMPLE_WORKERS),
        "/api/system/resources": () => (deny ? Promise.reject(httpErr(status, `HTTP ${status}`)) : SAMPLE_RESOURCES),
        "/api/logs": () => (deny ? Promise.reject(httpErr(status, `HTTP ${status}`)) : SAMPLE_LOGS),
      });
      const panel = createSessionInfoPanel(createDebugContextApi(shell));
      await flush();
      expect(panel.element.querySelectorAll("[data-gdc-run-row]").length).toBe(2);
      expect(panel.element.querySelectorAll("[data-gdc-log-row]").length).toBe(3);

      deny = true;
      await panel.refresh();
      expect(panel.element.querySelectorAll("[data-gdc-run-row]").length).toBe(0);
      expect(panel.element.querySelectorAll("[data-gdc-log-row]").length).toBe(0);
      expect(panel.element.querySelector('[role="alert"]').textContent).toContain(String(status));
      expect(panel.element.querySelector("[data-gdc-log-level]").disabled).toBe(true);
      expect(panel.element.querySelector("[data-gdc-log-search]").disabled).toBe(true);
      expect(panel.element.querySelector("[data-gdc-log-limit]").disabled).toBe(true);
      expect(panel.element.querySelector("[data-gdc-refresh]").disabled).toBe(true);
      panel.dispose();
    }
  });
});

describe("Context Tools panel", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("summarizeContextBudget and filterPromptSources compute totals and match queries", () => {
    const budget = summarizeContextBudget(SAMPLE_PROMPT_SOURCES);
    expect(budget).toEqual({
      agentsCount: 2,
      skillsCount: 2,
      templatesCount: 1,
      totalAgentsBytes: 5200,
      estimatedAgentsTokens: 1300,
    });
    const filtered = filterPromptSources(SAMPLE_PROMPT_SOURCES, "deploy");
    expect(filtered.agentsFiles.length).toBe(0);
    expect(filtered.skills.map((s) => s.name)).toEqual(["deploy"]);
    expect(filtered.templates.length).toBe(0);
  });

  test("renders prompt sources, budget summary, permissions, and filters text", async () => {
    const shell = makeRoutedShell({
      "/api/workspace/prompt-sources": SAMPLE_PROMPT_SOURCES,
      "/api/session/permissions": SAMPLE_PERMISSIONS,
    });
    const panel = createContextToolsPanel(createDebugContextApi(shell), shell);
    await flush();

    expect(panel.element.querySelector("[data-gdc-perm-owner]").textContent).toBe("Owner");
    expect(panel.element.querySelector("[data-gdc-perm-send]").textContent).toBe("Can send");
    expect(panel.element.querySelector("[data-gdc-perm-person]").textContent).toBe("alice");
    expect(panel.element.querySelector("[data-gdc-budget-agents]").textContent).toContain("2");
    expect(panel.element.querySelector("[data-gdc-budget-tokens]").textContent).toContain("~1,300");
    expect(panel.element.querySelectorAll("[data-gdc-agent-row]").length).toBe(2);
    expect(panel.element.querySelectorAll("[data-gdc-skill-row]").length).toBe(2);
    expect(panel.element.querySelectorAll("[data-gdc-template-row]").length).toBe(1);
    expect(panel.element.querySelector('[data-gdc-skill-row="deploy"]').textContent).toContain("manual only");
    expect(panel.element.querySelector('[data-gdc-template-row="bugfix"]').textContent).toContain("<issue>");

    const search = panel.element.querySelector("[data-gdc-context-search]");
    search.value = "claude";
    search.dispatchEvent(new Event("input"));
    expect(panel.element.querySelectorAll("[data-gdc-agent-row]").length).toBe(1);
    expect(panel.element.querySelectorAll("[data-gdc-skill-row]").length).toBe(0);
    expect(panel.element.querySelectorAll("[data-gdc-template-row]").length).toBe(0);
    panel.dispose();
  });

  test("fail-closed on 401 and 403 clears stale prompt sources/permissions and disables controls", async () => {
    for (const status of [401, 403]) {
      let deny = false;
      const shell = makeRoutedShell({
        "/api/workspace/prompt-sources": () => (deny ? Promise.reject(httpErr(status, `HTTP ${status}`)) : SAMPLE_PROMPT_SOURCES),
        "/api/session/permissions": () => (deny ? Promise.reject(httpErr(status, `HTTP ${status}`)) : SAMPLE_PERMISSIONS),
      });
      const panel = createContextToolsPanel(createDebugContextApi(shell), shell);
      await flush();
      expect(panel.element.querySelectorAll("[data-gdc-agent-row]").length).toBe(2);

      deny = true;
      await panel.refresh();
      expect(panel.element.querySelectorAll("[data-gdc-agent-row]").length).toBe(0);
      expect(panel.element.querySelectorAll("[data-gdc-skill-row]").length).toBe(0);
      expect(panel.element.querySelectorAll("[data-gdc-template-row]").length).toBe(0);
      expect(panel.element.querySelector('[role="alert"]').textContent).toContain(String(status));
      expect(panel.element.querySelector("[data-gdc-context-search]").disabled).toBe(true);
      expect(panel.element.querySelector("[data-gdc-refresh]").disabled).toBe(true);
      panel.dispose();
    }
  });
});

describe("Model Tools capability matrix panel", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("parseContextTokens and filterModels filter by reasoning, images, context window, provider, and text", () => {
    expect(parseContextTokens(SAMPLE_MODELS.models[3])).toBe(1_000_000);
    expect(filterModels(SAMPLE_MODELS.models, { reasoningOnly: true }).length).toBe(3);
    expect(filterModels(SAMPLE_MODELS.models, { imagesOnly: true }).length).toBe(3);
    expect(filterModels(SAMPLE_MODELS.models, { reasoningOnly: true, imagesOnly: true }).length).toBe(2);
    expect(filterModels(SAMPLE_MODELS.models, { minContextWindow: 200_000 }).length).toBe(2);
    expect(filterModels(SAMPLE_MODELS.models, { provider: "deepseek" }).map((m) => m.model)).toEqual([
      "deepseek-reasoner",
    ]);
    expect(filterModels(SAMPLE_MODELS.models, { query: "4o-mini" }).map((m) => m.model)).toEqual(["gpt-4o-mini"]);
  });

  test("renders tools policy, model matrix, default badge, and interactive filters", async () => {
    const shell = makeRoutedShell({
      "/api/models": SAMPLE_MODELS,
      "/api/tools": SAMPLE_TOOLS_POLICY,
    });
    const panel = createModelToolsPanel(createDebugContextApi(shell));
    await flush();

    expect(panel.element.querySelectorAll("[data-gdc-tool-row]").length).toBe(5);
    expect(panel.element.querySelector('[data-gdc-tool-row="read"]').textContent).toContain("Enabled");
    expect(panel.element.querySelector('[data-gdc-tool-row="bash"]').textContent).toContain("Disabled");
    expect(panel.element.querySelector('[data-gdc-tool-row="bash"]').textContent).toContain("Can also change files.");
    expect(panel.element.querySelectorAll("[data-gdc-model-row]").length).toBe(4);
    expect(panel.element.querySelector('[data-gdc-model-row="anthropic/claude-sonnet-4"]').textContent).toContain("default");

    const reasoningCheck = panel.element.querySelector("[data-gdc-filter-reasoning]");
    reasoningCheck.checked = true;
    reasoningCheck.dispatchEvent(new Event("change"));
    expect(panel.element.querySelectorAll("[data-gdc-model-row]").length).toBe(3);

    const imagesCheck = panel.element.querySelector("[data-gdc-filter-images]");
    imagesCheck.checked = true;
    imagesCheck.dispatchEvent(new Event("change"));
    expect(panel.element.querySelectorAll("[data-gdc-model-row]").length).toBe(2);

    const ctxSel = panel.element.querySelector("[data-gdc-model-context]");
    ctxSel.value = "1000000";
    ctxSel.dispatchEvent(new Event("change"));
    expect(panel.element.querySelectorAll("[data-gdc-model-row]").length).toBe(1);
    expect(panel.element.querySelector("[data-gdc-model-row]").textContent).toContain("gemini-2.5-pro");

    ctxSel.value = "0";
    ctxSel.dispatchEvent(new Event("change"));
    const provSel = panel.element.querySelector("[data-gdc-model-provider]");
    provSel.value = "anthropic";
    provSel.dispatchEvent(new Event("change"));
    expect(panel.element.querySelectorAll("[data-gdc-model-row]").length).toBe(1);
    expect(panel.element.querySelector("[data-gdc-model-row]").textContent).toContain("claude-sonnet-4");
    panel.dispose();
  });

  test("fail-closed on 401 and 403 clears stale models/policy and disables all filter controls", async () => {
    for (const status of [401, 403]) {
      let deny = false;
      const shell = makeRoutedShell({
        "/api/models": () => (deny ? Promise.reject(httpErr(status, `HTTP ${status}`)) : SAMPLE_MODELS),
        "/api/tools": () => (deny ? Promise.reject(httpErr(status, `HTTP ${status}`)) : SAMPLE_TOOLS_POLICY),
      });
      const panel = createModelToolsPanel(createDebugContextApi(shell));
      await flush();
      expect(panel.element.querySelectorAll("[data-gdc-model-row]").length).toBe(4);
      expect(panel.element.querySelectorAll("[data-gdc-tool-row]").length).toBe(5);

      deny = true;
      await panel.refresh();
      expect(panel.element.querySelectorAll("[data-gdc-model-row]").length).toBe(0);
      expect(panel.element.querySelectorAll("[data-gdc-tool-row]").length).toBe(0);
      expect(panel.element.querySelector('[role="alert"]').textContent).toContain(String(status));
      expect(panel.element.querySelector("[data-gdc-model-provider]").disabled).toBe(true);
      expect(panel.element.querySelector("[data-gdc-model-context]").disabled).toBe(true);
      expect(panel.element.querySelector("[data-gdc-model-search]").disabled).toBe(true);
      expect(panel.element.querySelector("[data-gdc-filter-reasoning]").disabled).toBe(true);
      expect(panel.element.querySelector("[data-gdc-filter-images]").disabled).toBe(true);
      expect(panel.element.querySelector("[data-gdc-refresh]").disabled).toBe(true);
      panel.dispose();
    }
  });
});

describe("CSP, slot, and branding invariants", () => {
  test("web.ts registers only inspector slot views (orders 70-72) and coding inspector tab", () => {
    const src = readFileSync(join(import.meta.dir, "web.ts"), "utf8");
    const slotMatches = [...src.matchAll(/slot:\s*"([^"]+)"/g)].map((m) => m[1]);
    expect(slotMatches).toEqual(["inspector", "inspector", "inspector"]);
    for (const bad of ["layout", "chrome", "home", "sidebar", "transcript", "composer", "main", "settings"]) {
      expect(src.includes(`slot: "${bad}"`)).toBe(false);
    }
    const orderMatches = [...src.matchAll(/order:\s*(\d+)/g)].map((m) => Number(m[1]));
    expect(orderMatches.length).toBe(4); // tab + 3 views
    for (const o of orderMatches) {
      expect(o).toBeGreaterThanOrEqual(70);
      expect(o).toBeLessThanOrEqual(72);
    }
    expect(src).toContain(`id: PLUGIN_ID`);
    expect(PLUGIN_ID).toBe("gui-debug-context");
    expect(src).toContain('label: "Debug & Context"');
    expect(src).toContain('id: "gui-debug-session-info"');
    expect(src).toContain('id: "gui-context-tools"');
    expect(src).toContain('id: "gui-model-tools"');
  });

  test("source files contain zero forbidden CSP patterns or inline styles", () => {
    const dir = import.meta.dir;
    const files = readdirSync(dir).filter((f) => f.endsWith(".ts") || f.endsWith(".css"));
    expect(files.length).toBeGreaterThanOrEqual(6);
    const forbidden = [
      "styl" + "e=",
      "inner" + "HTML",
      "outer" + "HTML",
      "insertAdjacent" + "HTML",
      "document." + "write",
      "ev" + "al(",
      "new " + "Function",
      "from \"react\"",
      "from 'react'",
    ];
    for (const f of files) {
      const content = readFileSync(join(dir, f), "utf8");
      for (const bad of forbidden) {
        expect(content.includes(bad)).toBe(false);
      }
    }
  });

  test("Wave 19C whole-message helpers format prompt changes, task waits, and handoffs", () => {
    expect(formatPromptChange(["machine"], ["gone"], 0, 0)).toBe("Prompt changed: set machine; removed gone");
    expect(formatPromptChange([], [], 1, 2)).toBe("Prompt changed: 1 tool added; 2 tools removed");
    expect(formatWaitingOn(["#12", "#14", "#19"])).toBe("Waiting on #12, #14, and #19");
    expect(formatHandoffSummary(1, "first")).toBe("Context handoff");
    expect(formatHandoffSummary(1, "later")).toBe("context handoff");
    expect(formatHandoffSummary(1200, "later")).toBe("1,200 context handoffs");
  });
});
