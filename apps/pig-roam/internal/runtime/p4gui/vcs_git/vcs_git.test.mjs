import { beforeEach, describe, expect, test } from "bun:test";
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { createVcsGitApi } from "./api_client.ts";
import { renderChangesPane } from "./changes_pane.ts";
import { renderDiffViewer } from "./diff_viewer.ts";
import { renderLogPane } from "./log_pane.ts";
import { parseMultiPatch, parsePatch } from "./patch.ts";
import {
  ensureStylesheet,
  groupStatusFiles,
  PLUGIN_ID,
  PLUGIN_PKG,
  validateStylesheetUrl,
} from "./types.ts";
import { wordChanges } from "./word_diff.ts";
import { renderWorktreesPane } from "./worktrees_pane.ts";

const DIR = import.meta.dir;
const flush = () => new Promise((r) => setTimeout(r, 0));

function makeError(status, msg) {
  const err = new Error(msg);
  err.status = status;
  return err;
}

const SAMPLE_DIFF = [
  "diff --git a/src/app.ts b/src/app.ts",
  "index 1111111..2222222 100644",
  "--- a/src/app.ts",
  "+++ b/src/app.ts",
  "@@ -1,3 +1,3 @@ function greet",
  " const greeting = 'hello';",
  "-console.log(greeting, 'world');",
  "+console.log(greeting, 'piggy');",
  " export default greeting;",
].join("\n");

const MULTI_DIFF = [
  SAMPLE_DIFF,
  "diff --git a/assets/logo.png b/assets/logo.png",
  "Binary files a/assets/logo.png and b/assets/logo.png differ",
  "diff --git a/old.txt b/new.txt",
  "similarity index 100%",
  "rename from old.txt",
  "rename to new.txt",
].join("\n");

beforeEach(() => {
  createTestDOM();
});

describe("URL guard and ensureStylesheet", () => {
  test("blocks protocol-relative, backslash, control chars, and unsafe schemes", () => {
    const bad = [
      "/\\evil.com/styles.css",
      "//evil.com/styles.css",
      "\\evil.com/styles.css",
      "javascript:alert(1)",
      "JAVASCRIPT:alert(1)",
      "vbscript:msgbox(1)",
      "data:text/css,body{}",
      "file:///etc/passwd",
      "/plugins/bad\npath/styles.css",
      "/plugins/bad\x00path/styles.css",
      "",
      "   ",
    ];
    for (const url of bad) {
      expect(validateStylesheetUrl(url)).toBeUndefined();
    }
    expect(validateStylesheetUrl(`/plugins/${PLUGIN_PKG}/assets/styles.css`)).toBe(
      `/plugins/${PLUGIN_PKG}/assets/styles.css`,
    );
    expect(validateStylesheetUrl("https://cdn.example.com/app.css")).toBe(
      "https://cdn.example.com/app.css",
    );
  });

  test("ensureStylesheet injects safe link once and blocks /\\evil.com", () => {
    const badShell = createMockShell({
      pluginAssetUrl: () => "/\\evil.com/x.css",
    });
    ensureStylesheet(badShell);
    expect(document.head.querySelectorAll("link").length).toBe(0);

    const goodShell = createMockShell({
      pluginAssetUrl: (pkg, rel) => `/plugins/${pkg}/assets/${rel}`,
    });
    ensureStylesheet(goodShell);
    ensureStylesheet(goodShell);
    const links = document.head.querySelectorAll("link");
    expect(links.length).toBe(1);
    expect(links[0].href).toBe(`/plugins/${PLUGIN_PKG}/assets/styles.css`);
    expect(links[0].getAttribute("data-pig-roam-plugin-css")).toBe(PLUGIN_PKG);
  });
});

describe("CSP hygiene and slot registrations", () => {
  test("zero forbidden DOM/eval/react/inline patterns across plugin source files", () => {
    const files = readdirSync(DIR).filter(
      (f) => (f.endsWith(".ts") || f.endsWith(".css")) && !f.endsWith(".test.mjs"),
    );
    const forbidden = [
      "innerHTML",
      "outerHTML",
      "insertAdjacentHTML",
      "document.write",
      "eval(",
      "new Function",
      "wasm-unsafe-eval",
      "styl" + "e=",
      `"react"`,
      `'react'`,
    ];
    for (const file of files) {
      const content = readFileSync(join(DIR, file), "utf8");
      for (const pat of forbidden) {
        expect(content.includes(pat)).toBe(false);
      }
    }
  });

  test("web.ts registers only inspector slot (60-62) and gui-vcs-git coding tab", () => {
    const webSrc = readFileSync(join(DIR, "web.ts"), "utf8");
    const slots = [...webSrc.matchAll(/slot:\s*"([^"]+)"/g)].map((m) => m[1]);
    expect(slots.length).toBe(3);
    expect(slots.every((s) => s === "inspector")).toBe(true);
    expect(webSrc).toContain(`id: "gui-vcs-changes"`);
    expect(webSrc).toContain(`id: "gui-vcs-log"`);
    expect(webSrc).toContain(`id: "gui-git-worktrees"`);
    expect(webSrc).toContain("registerCodingInspectorTab");
    expect(webSrc).toContain("PLUGIN_ID");
    expect(PLUGIN_ID).toBe("gui-vcs-git");
  });
});

describe("status grouping, patch parser, and word-level diff", () => {
  test("groupStatusFiles splits staged, unstaged, untracked, and MM dual entries", () => {
    const grouped = groupStatusFiles([
      { path: "staged.ts", status: "M", staged: true },
      { path: "both.ts", status: "MM", staged: true },
      { path: "unstaged.ts", status: "M", staged: false },
      { path: "new.ts", status: "??", staged: false },
    ]);
    expect(grouped.staged.map((f) => f.path)).toEqual(["staged.ts", "both.ts"]);
    expect(grouped.unstaged.map((f) => f.path)).toEqual(["both.ts", "unstaged.ts"]);
    expect(grouped.untracked.map((f) => f.path)).toEqual(["new.ts"]);
  });

  test("parseMultiPatch and wordChanges extract hunk lines, notes, and token marks", () => {
    const patches = parseMultiPatch(MULTI_DIFF);
    expect(patches.length).toBe(3);
    expect(patches[0].path).toBe("src/app.ts");
    expect(patches[1].notes).toEqual([{ kind: "binary" }]);
    expect(patches[2].notes).toEqual([{ kind: "renamed", from: "old.txt" }]);

    const single = parsePatch(SAMPLE_DIFF);
    const marks = wordChanges(single.rows);
    expect(marks.size).toBe(2);
    const delRow = single.rows[2];
    const addRow = single.rows[3];
    const delMarks = marks.get(2);
    const addMarks = marks.get(3);
    expect(delRow.text.slice(delMarks[0][0], delMarks[0][1])).toBe("world");
    expect(addRow.text.slice(addMarks[0][0], addMarks[0][1])).toBe("piggy");
  });
});

describe("pure-DOM diff viewer", () => {
  test("renders hunk headers, line kinds, word-level spans, and escapes XSS literally", () => {
    const xssDiff = [
      "diff --git a/xss.html b/xss.html",
      "@@ -1,1 +1,1 @@",
      "-const banner = 'hello old world value';",
      "+const banner = '<script>alert(1)</script> old world value';",
    ].join("\n");
    const host = document.createElement("div");
    let selected = "";
    let layout = "unified";
    let words = true;
    renderDiffViewer(host, {
      files: ["xss.html", "src/app.ts"],
      selectedFile: "xss.html",
      diffText: xssDiff,
      wordHighlight: words,
      layout,
      onSelectFile: (f) => { selected = f; },
      onToggleWordHighlight: (v) => { words = v; },
      onChangeLayout: (l) => { layout = l; },
    });

    expect(host.querySelectorAll("[data-gvg-hunk]").length).toBe(1);
    expect(host.querySelectorAll('[data-gvg-line-kind="remove"]').length).toBe(1);
    expect(host.querySelectorAll('[data-gvg-line-kind="add"]').length).toBe(1);
    expect(host.querySelectorAll("[data-gvg-word-mark]").length).toBeGreaterThan(0);
    // Script tag is rendered strictly as text, never as an element.
    expect(host.querySelectorAll("script").length).toBe(0);
    expect(host.textContent).toContain("<script>alert(1)</script>");

    const select = host.querySelector("[data-gvg-diff-select]");
    select.value = "src/app.ts";
    select.dispatchEvent(new Event("change"));
    expect(selected).toBe("src/app.ts");

    host.querySelector('[data-gvg-layout-btn="split"]').click();
    expect(layout).toBe("split");

    const toggle = host.querySelector("[data-gvg-word-toggle]");
    toggle.checked = false;
    toggle.dispatchEvent(new Event("change"));
    expect(words).toBe(false);
  });

  test("renders split layout and binary patch note", () => {
    const host = document.createElement("div");
    renderDiffViewer(host, {
      diffText: MULTI_DIFF,
      layout: "split",
      wordHighlight: true,
    });
    expect(host.querySelector('[data-gvg-diff-layout="split"]')).not.toBeNull();
    expect(host.textContent).toContain("Binary file");
    expect(host.textContent).toContain("Renamed from old.txt");
  });
});

describe("changes pane flows", () => {
  test("groups files, shows branch/ahead/behind, stages/unstages/commits, and confirms discard", async () => {
    const calls = [];
    let status = {
      cwd: "/workspace/demo",
      branch: "feat/vcs",
      ahead: 2,
      behind: 1,
      dirty: true,
      files: [
        { path: "a.ts", status: "M", staged: true },
        { path: "b.ts", status: "M", staged: false },
        { path: "c.ts", status: "??", staged: false },
      ],
    };

    const shell = createMockShell({
      async apiFetch(path, opts = {}) {
        calls.push({ path, method: opts.method || "GET", body: opts.body ? JSON.parse(opts.body) : undefined });
        if (path.startsWith("/api/workspace/status")) return status;
        if (path.startsWith("/api/workspace/diff")) return { cwd: status.cwd, diff: SAMPLE_DIFF, hasChanges: true };
        if (path === "/api/workspace/git/stage") {
          const req = JSON.parse(opts.body);
          status = {
            ...status,
            files: req.path === "" ? status.files.map((f) => ({ ...f, staged: true, status: "M" })) : status.files.map((f) => (f.path === req.path ? { ...f, staged: true } : f)),
          };
          return { ok: true, status };
        }
        if (path === "/api/workspace/git/unstage") {
          const req = JSON.parse(opts.body);
          status = {
            ...status,
            files: req.path === "" ? status.files.map((f) => ({ ...f, staged: false })) : status.files.map((f) => (f.path === req.path ? { ...f, staged: false } : f)),
          };
          return { ok: true, status };
        }
        if (path === "/api/workspace/git/discard") {
          const req = JSON.parse(opts.body);
          status = { ...status, files: status.files.filter((f) => f.path !== req.path) };
          return { ok: true, status };
        }
        if (path === "/api/workspace/git/commit") {
          const req = JSON.parse(opts.body);
          status = { ...status, dirty: false, files: [] };
          return { ok: true, hash: "abc1234", summary: req.message, status };
        }
        if (path.startsWith("/api/workspace/worktrees")) {
          return { cwd: status.cwd, worktrees: [{ path: "/workspace/demo", branch: "feat/vcs", head: "abc1234def" }] };
        }
        return {};
      },
    });

    const host = document.createElement("div");
    const dispose = renderChangesPane(host, createVcsGitApi(shell));
    await flush();

    // Branch + ahead/behind + groups.
    expect(host.textContent).toContain("feat/vcs");
    expect(host.querySelector("[data-gvg-ahead]").textContent).toBe("↑2");
    expect(host.querySelector("[data-gvg-behind]").textContent).toBe("↓1");
    expect(host.querySelector('[data-gvg-group="staged"]')).not.toBeNull();
    expect(host.querySelector('[data-gvg-group="unstaged"]')).not.toBeNull();
    expect(host.querySelector('[data-gvg-group="untracked"]')).not.toBeNull();

    // Empty commit button disabled and form submit blocked.
    const commitBtn = host.querySelector("[data-gvg-commit-btn]");
    expect(commitBtn.disabled).toBe(true);
    host.querySelector("[data-gvg-commit-form]").dispatchEvent(new Event("submit", { cancelable: true }));
    await flush();
    expect(calls.some((c) => c.path === "/api/workspace/git/commit")).toBe(false);

    // Discard requires explicit confirmation: first click opens confirm box, cancel does not call API.
    host.querySelector('[data-gvg-discard="b.ts"]').click();
    expect(host.querySelector('[data-gvg-discard-confirm-box="b.ts"]')).not.toBeNull();
    expect(calls.some((c) => c.path === "/api/workspace/git/discard")).toBe(false);
    host.querySelector('[data-gvg-discard-cancel="b.ts"]').click();
    expect(host.querySelector('[data-gvg-discard-confirm-box="b.ts"]')).toBeNull();

    // Re-open discard and confirm.
    host.querySelector('[data-gvg-discard="b.ts"]').click();
    host.querySelector('[data-gvg-discard-confirm="b.ts"]').click();
    await flush();
    expect(calls.find((c) => c.path === "/api/workspace/git/discard")?.body?.path).toBe("b.ts");

    // Stage all & unstage single file.
    host.querySelector('[data-gvg-stage-all="true"]').click();
    await flush();
    expect(calls.find((c) => c.path === "/api/workspace/git/stage")?.body?.path).toBe("");

    host.querySelector('[data-gvg-unstage="a.ts"]').click();
    await flush();
    expect(calls.find((c) => c.path === "/api/workspace/git/unstage")?.body?.path).toBe("a.ts");

    // Worktrees drawer toggle.
    host.querySelector('[data-gvg-wt-drawer-toggle="true"]').click();
    await flush();
    expect(calls.some((c) => c.path.startsWith("/api/workspace/worktrees"))).toBe(true);

    // Valid commit submits message and clears input.
    const input = host.querySelector("[data-gvg-commit-input]");
    input.value = "feat: port vcs git gui";
    input.dispatchEvent(new Event("input"));
    expect(host.querySelector("[data-gvg-commit-btn]").disabled).toBe(false);
    host.querySelector("[data-gvg-commit-form]").dispatchEvent(new Event("submit", { cancelable: true }));
    await flush();
    const commitCall = calls.find((c) => c.path === "/api/workspace/git/commit");
    expect(commitCall?.body?.message).toBe("feat: port vcs git gui");
    expect(host.textContent).toContain("abc1234");
    dispose();
  });
});

describe("log pane and worktrees pane", () => {
  test("log pane renders commits and refetches on limit change", async () => {
    const requested = [];
    const shell = createMockShell({
      async apiFetch(path) {
        requested.push(path);
        return {
          commits: [
            { hash: "1a2b3c4", subject: "Initial commit", author: "Piggy", date: "2 hours ago" },
          ],
        };
      },
    });
    const host = document.createElement("div");
    const dispose = renderLogPane(host, createVcsGitApi(shell));
    await flush();

    expect(host.textContent).toContain("1a2b3c4");
    expect(host.textContent).toContain("Initial commit");
    const sel = host.querySelector("[data-gvg-log-limit]");
    sel.value = "25";
    sel.dispatchEvent(new Event("change"));
    await flush();
    expect(requested.some((p) => p.includes("limit=25"))).toBe(true);
    dispose();
  });

  test("worktrees pane validates create and confirms remove", async () => {
    const calls = [];
    let worktrees = [{ path: "/workspace/wt-a", branch: "feat/a", head: "deadbeef1234" }];
    const shell = createMockShell({
      async apiFetch(path, opts = {}) {
        const method = opts.method || "GET";
        const body = opts.body ? JSON.parse(opts.body) : undefined;
        calls.push({ path, method, body });
        if (method === "POST") {
          worktrees = [...worktrees, { path: `/workspace/${body.path}`, branch: body.branch, head: "cafebabe" }];
          return { ok: true, path: `/workspace/${body.path}`, worktrees };
        }
        if (method === "DELETE") {
          worktrees = worktrees.filter((w) => w.path !== body.path);
          return { ok: true, worktrees };
        }
        return { cwd: "/workspace/demo", worktrees };
      },
    });

    const host = document.createElement("div");
    const dispose = renderWorktreesPane(host, createVcsGitApi(shell));
    await flush();

    expect(host.textContent).toContain("/workspace/wt-a");
    expect(host.textContent).toContain("deadbee");

    // Empty path refused without POST.
    host.querySelector("form").dispatchEvent(new Event("submit", { cancelable: true }));
    await flush();
    expect(calls.some((c) => c.method === "POST")).toBe(false);
    expect(host.querySelector('[role="alert"]')).not.toBeNull();

    // Valid create posts JSON.
    const p = host.querySelector("[data-gvg-wt-path]");
    p.value = "wt-b";
    p.dispatchEvent(new Event("input"));
    const b = host.querySelector("[data-gvg-wt-branch]");
    b.value = "feat/b";
    b.dispatchEvent(new Event("input"));
    host.querySelector("form").dispatchEvent(new Event("submit", { cancelable: true }));
    await flush();
    const post = calls.find((c) => c.method === "POST");
    expect(post?.body?.path).toBe("wt-b");
    expect(post?.body?.branch).toBe("feat/b");

    // Remove requires confirmation.
    host.querySelector('[data-gvg-wt-remove="/workspace/wt-a"]').click();
    expect(calls.some((c) => c.method === "DELETE")).toBe(false);
    host.querySelector('[data-gvg-wt-confirm-btn="/workspace/wt-a"]').click();
    await flush();
    expect(calls.find((c) => c.method === "DELETE")?.body?.path).toBe("/workspace/wt-a");
    dispose();
  });
});

describe("fail-closed 401/403 handling", () => {
  test("changes pane clears stale state, disables mutations, and shows role=alert on 401 then 403", async () => {
    for (const statusCode of [401, 403]) {
      let fail = false;
      const shell = createMockShell({
        async apiFetch(path) {
          if (fail) throw makeError(statusCode, statusCode === 401 ? "unauthorized" : "forbidden");
          if (path.startsWith("/api/workspace/status")) {
            return {
              cwd: "/workspace/demo",
              branch: "secret-branch",
              dirty: true,
              files: [{ path: "secret.txt", status: "M", staged: false }],
            };
          }
          return { cwd: "/workspace/demo", diff: SAMPLE_DIFF, hasChanges: true };
        },
      });

      const host = document.createElement("div");
      const dispose = renderChangesPane(host, createVcsGitApi(shell));
      await flush();
      expect(host.textContent).toContain("secret-branch");
      expect(host.textContent).toContain("secret.txt");

      fail = true;
      host.querySelector('[data-gvg-refresh="true"]').click();
      await flush();

      const alert = host.querySelector('[role="alert"]');
      expect(alert).not.toBeNull();
      expect(alert.textContent).toContain(String(statusCode));
      expect(host.textContent).not.toContain("secret-branch");
      expect(host.textContent).not.toContain("secret.txt");
      expect(host.querySelector("[data-gvg-commit-input]").disabled).toBe(true);
      expect(host.querySelector("[data-gvg-commit-btn]").disabled).toBe(true);
      expect(host.querySelector("[data-gvg-wt-drawer-toggle]").disabled).toBe(true);
      dispose();
    }
  });

  test("log pane clears stale commits and renders role=alert on 401", async () => {
    let fail = false;
    const shell = createMockShell({
      async apiFetch() {
        if (fail) throw makeError(401, "unauthorized");
        return { commits: [{ hash: "aaaa111", subject: "Private commit", author: "A", date: "1m ago" }] };
      },
    });
    const host = document.createElement("div");
    const dispose = renderLogPane(host, createVcsGitApi(shell));
    await flush();
    expect(host.textContent).toContain("Private commit");

    fail = true;
    host.querySelector("[data-gvg-log-refresh]").click();
    await flush();
    expect(host.querySelector('[role="alert"]')).not.toBeNull();
    expect(host.textContent).not.toContain("Private commit");
    expect(host.querySelector("[data-gvg-log-limit]").disabled).toBe(true);
    dispose();
  });

  test("worktrees pane clears stale worktrees and disables mutations on 403", async () => {
    let fail = false;
    const shell = createMockShell({
      async apiFetch() {
        if (fail) throw makeError(403, "forbidden");
        return { cwd: "/workspace/demo", worktrees: [{ path: "/workspace/secret-wt", branch: "priv" }] };
      },
    });
    const host = document.createElement("div");
    const dispose = renderWorktreesPane(host, createVcsGitApi(shell));
    await flush();
    expect(host.textContent).toContain("secret-wt");

    fail = true;
    host.querySelector("[data-gvg-wt-refresh]").click();
    await flush();
    expect(host.querySelector('[role="alert"]')).not.toBeNull();
    expect(host.textContent).not.toContain("secret-wt");
    expect(host.querySelector("[data-gvg-wt-create]").disabled).toBe(true);
    expect(host.querySelector("[data-gvg-wt-path]").disabled).toBe(true);
    dispose();
  });

  test("log and worktrees panes avoid 400 calls when workspace is not a git repo", async () => {
    const requested = [];
    const shell = createMockShell({
      async apiFetch(path) {
        requested.push(path);
        if (path.startsWith("/api/workspace/status")) {
          return { cwd: "/tmp/plain", branch: "", dirty: false, files: [], error: "not a git repository" };
        }
        throw new Error(`unexpected call to ${path}`);
      },
    });
    const logHost = document.createElement("div");
    const wtHost = document.createElement("div");
    const d1 = renderLogPane(logHost, createVcsGitApi(shell));
    const d2 = renderWorktreesPane(wtHost, createVcsGitApi(shell));
    await flush();
    expect(logHost.textContent).toContain("No Git repository");
    expect(wtHost.textContent).toContain("No Git repository");
    expect(requested.some((p) => p.includes("/git/log") || p.includes("/worktrees"))).toBe(false);
    d1();
    d2();
  });

  test("worktrees pane validates sibling folder name client-side without locking out", async () => {
    const posts = [];
    const shell = createMockShell({
      async apiFetch(path, opts) {
        if (opts?.method === "POST") posts.push(path);
        if (path.startsWith("/api/workspace/status")) {
          return { cwd: "/workspace/demo", branch: "main", dirty: false, files: [] };
        }
        return { cwd: "/workspace/demo", worktrees: [] };
      },
    });
    const host = document.createElement("div");
    const dispose = renderWorktreesPane(host, createVcsGitApi(shell));
    await flush();

    for (const bad of ["a/b", "-flag", ".hidden"]) {
      const input = host.querySelector("[data-gvg-wt-path]");
      input.value = bad;
      input.dispatchEvent(new Event("input"));
      host.querySelector("form").dispatchEvent(new Event("submit", { cancelable: true }));
      await flush();
      expect(posts.length).toBe(0);
      expect(host.querySelector('[role="alert"]').textContent).toContain("sibling folder");
      expect(host.querySelector("[data-gvg-wt-create]").disabled).toBe(false);
    }
    dispose();
  });
});
