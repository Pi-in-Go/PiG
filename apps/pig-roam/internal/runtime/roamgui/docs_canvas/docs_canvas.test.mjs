import { beforeEach, describe, expect, test } from "bun:test";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { createDocsCanvasApi } from "./api_client.ts";
import { useCodeColors } from "./code_colors.ts";
import {
  createSandboxedFrame,
  PRESET_WIDGETS,
  renderCanvasWidgets,
  renderWidgetNode,
  validateWidgetTree,
} from "./canvas_widgets.ts";
import { renderDocsViewer, renderWorkspaceDocs } from "./docs_viewer.ts";
import { extractOutline, parseMarkdown, renderMarkdownInto } from "./markdown.ts";
import {
  ensureStylesheet,
  isAuthRefusal,
  isMarkdownPath,
  normalizeRelativePath,
  safeDocLinkUrl,
  safeExternalUrl,
  safeFrameUrl,
} from "./types.ts";

function flush() {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

function httpErr(status, message) {
  const err = new Error(message);
  err.status = status;
  return err;
}

describe("docs_canvas URL & path guards", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("safeExternalUrl, safeFrameUrl, and safeDocLinkUrl block /\\evil.com, //, control chars, and dangerous schemes", () => {
    expect(safeExternalUrl("https://example.com/docs")).toBe("https://example.com/docs");
    expect(safeExternalUrl("http://127.0.0.1:8080/ok")).toBe("http://127.0.0.1:8080/ok");

    for (const bad of [
      "/\\evil.com",
      "/\\evil.com/path",
      "//evil.com",
      "\\evil.com",
      "javascript:alert(1)",
      "JAVASCRIPT:alert(1)",
      "java\tscript:alert(1)",
      "vbscript:msgbox(1)",
      "data:text/html,<script>alert(1)</script>",
      "file:///etc/passwd",
      "blob:https://example.com/123",
      "https://example.com/\nfoo",
      "/ok\\../evil",
      "",
    ]) {
      expect(safeExternalUrl(bad)).toBeUndefined();
      expect(safeFrameUrl(bad)).toBeUndefined();
      expect(safeDocLinkUrl(bad)).toBeUndefined();
    }

    expect(safeFrameUrl("/widgets/preview")).toBe("/widgets/preview");
    expect(safeFrameUrl("https://example.com/widget")).toBe("https://example.com/widget");
    expect(safeDocLinkUrl("#section-1")).toEqual({ kind: "fragment", href: "#section-1" });
    expect(safeDocLinkUrl("./docs/guide.md")).toEqual({ kind: "doc", href: "docs/guide.md" });
  });

  test("normalizeRelativePath enforces relative paths and blocks traversal", () => {
    expect(normalizeRelativePath("README.md")).toBe("README.md");
    expect(normalizeRelativePath("./docs/sub/guide.md")).toBe("docs/sub/guide.md");
    expect(normalizeRelativePath("docs//intro.md")).toBe("docs/intro.md");

    for (const bad of [
      "",
      ".",
      "./",
      "../secret.md",
      "docs/../../etc/passwd",
      "/etc/passwd",
      "\\windows\\system32",
      "docs\\guide.md",
      "C:/secret.md",
      ".git/config",
      "docs/.git/HEAD",
      "docs/file\0.md",
    ]) {
      expect(normalizeRelativePath(bad)).toBeUndefined();
    }

    expect(isMarkdownPath("README.md")).toBe(true);
    expect(isMarkdownPath("notes.MARKDOWN")).toBe(true);
    expect(isMarkdownPath("page.mdx")).toBe(true);
    expect(isMarkdownPath("main.go")).toBe(false);
  });

  test("ensureStylesheet deduplicates links and rejects unsafe hrefs", () => {
    const shell = createMockShell();
    ensureStylesheet(shell);
    ensureStylesheet(shell);
    expect(document.head.querySelectorAll("link").length).toBe(1);

    createTestDOM();
    for (const badHref of ["/\\evil.com/a.css", "//evil.com/a.css", "javascript:alert(1)", "/a.css\n"]) {
      ensureStylesheet({
        getState: () => ({}),
        pluginAssetUrl: () => badHref,
      });
    }
    expect(document.head.querySelectorAll("link").length).toBe(0);
  });

  test("isAuthRefusal recognizes 401 and 403", () => {
    expect(isAuthRefusal(httpErr(401, "unauthorized"))).toBe(true);
    expect(isAuthRefusal(httpErr(403, "forbidden"))).toBe(true);
    expect(isAuthRefusal(httpErr(404, "not found"))).toBe(false);
  });
});

describe("docs_canvas Markdown AST & XSS immunity", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("renders h1..h4, lists, blockquotes, fenced code, tables, inline code, and safe links", () => {
    const md = [
      "# Title",
      "## Section Two",
      "### Subsection",
      "#### Detail",
      "",
      "A paragraph with `inline()` and **bold** and *italic* and ~~old~~.",
      "",
      "> A quoted line",
      "",
      "- first item",
      "- [x] done task",
      "",
      "1. step one",
      "2. step two",
      "",
      "| Name | Role |",
      "| --- | --- |",
      "| PiG Roam | Agent |",
      "",
      "```ts",
      "const x = 1;",
      "```",
      "",
      "Links: [Ext](https://example.com) and [Doc](docs/other.md).",
    ].join("\n");

    const blocks = parseMarkdown(md);
    expect(blocks.some((b) => b.kind === "table")).toBe(true);
    expect(blocks.some((b) => b.kind === "code" && b.lang === "ts")).toBe(true);

    const outline = extractOutline(md);
    expect(outline.length).toBe(4);
    expect(outline[0]).toEqual({ key: "h1", level: 1, title: "Title" });

    const opened = [];
    const host = document.createElement("div");
    renderMarkdownInto(host, md, { onOpenDoc: (p) => opened.push(p) });

    expect(host.querySelector("h1")?.textContent).toBe("Title");
    expect(host.querySelector("h2")?.textContent).toBe("Section Two");
    expect(host.querySelector("h3")?.textContent).toBe("Subsection");
    expect(host.querySelector("h4")?.textContent).toBe("Detail");
    expect(host.querySelector("blockquote")?.textContent).toContain("A quoted line");
    expect(host.querySelector("ul")?.textContent).toContain("first item");
    expect(host.querySelector("ol")?.textContent).toContain("step one");
    const table = host.querySelector("table");
    expect(table?.querySelector("th")?.textContent).toBe("Name");
    expect(table?.querySelector("td")?.textContent).toBe("PiG Roam");
    expect(host.querySelector("code")?.textContent).toBe("inline()");
    const pre = host.querySelector("pre");
    expect(pre?.querySelector("code")?.textContent).toBe("const x = 1;");

    const links = host.querySelectorAll("a");
    expect(links.length).toBe(2);
    expect(links[0].getAttribute("rel")).toBe("noopener noreferrer");
    links[1].click();
    expect(opened).toEqual(["docs/other.md"]);
  });

  test("XSS immunity: raw HTML tags render as plain text and unsafe link schemes are blocked", () => {
    const hostile = [
      "# Security Test",
      "",
      "<img src=x onerror=alert(1)>",
      "<script>alert(2)</script>",
      "",
      "[Click JS](javascript:alert(3))",
      "[Click BS](/\\evil.com/phish)",
      "[Click Data](data:text/html,boom)",
    ].join("\n");

    const host = document.createElement("div");
    renderMarkdownInto(host, hostile);

    expect(host.querySelectorAll("img").length).toBe(0);
    expect(host.querySelectorAll("script").length).toBe(0);
    expect(host.querySelectorAll("a").length).toBe(0);
    expect(host.textContent).toContain("<img src=x onerror=alert(1)>");
    expect(host.textContent).toContain("<script>alert(2)</script>");

    const blocked = host.querySelectorAll("[data-blocked-url=\"true\"]");
    expect(blocked.length).toBe(3);
  });
});

describe("docs_canvas API client & Docs viewer", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("api client uses verified relative routes and blocks traversal before fetch", async () => {
    const calls = [];
    const api = createDocsCanvasApi({
      getState: () => ({}),
      apiFetch: async (path) => {
        calls.push(path);
        return { files: [], skills: [], recent: [] };
      },
    });

    await api.indexFiles("guide");
    await api.readWorkspaceFile("./docs/guide.md");
    await api.listSkills();
    await api.listRecentWorkspaces();

    expect(calls).toEqual([
      "/api/files/index?dir=.&q=guide",
      "/api/workspace/file?path=docs%2Fguide.md",
      "/api/skills",
      "/api/workspace/recent",
    ]);

    await expect(api.readWorkspaceFile("../etc/passwd")).rejects.toThrow(/Invalid relative/);
    expect(calls.length).toBe(4);
  });

  test("changing chat folders replaces the document, even if an earlier read finishes last", async () => {
    const container = document.createElement("div");
    const state = { cwd: "/chat/one" };
    let changed, finishFirst;
    const requests = [];
    const stop = renderWorkspaceDocs(container, {
      getState: () => state,
      subscribe(fn) {
        changed = fn;
        return () => { changed = undefined; };
      },
      async apiFetch(url) {
        const { pathname, searchParams } = new URL(url, "https://local");
        if (pathname === "/api/workspace/recent") return { recent: [] };
        const cwd = searchParams.get("cwd");
        requests.push([pathname, cwd]);
        if (pathname === "/api/files/index") return { cwd, files: [{ path: "guide.md", kind: "file" }] };
        if (pathname === "/api/skills") return { skills: [] };
        if (pathname === "/api/workspace/file") {
          const reply = { path: "guide.md", content: `# Guide in ${cwd}`, size: 32 };
          if (cwd === "/chat/one") return new Promise(resolve => { finishFirst = () => resolve(reply); });
          return reply;
        }
        throw new Error(url);
      },
    });
    await flush();
    state.cwd = "/chat/two & three";
    changed(state);
    await flush();
    expect(container.textContent).toContain("Guide in /chat/two & three");
    finishFirst();
    await flush();
    expect(container.textContent).not.toContain("Guide in /chat/one");
    expect(container.textContent).toContain("Guide in /chat/two & three");
    expect(requests).toEqual(["/chat/one", state.cwd].flatMap(cwd =>
      ["/api/files/index", "/api/skills", "/api/workspace/file"].map(path => [path, cwd]),
    ));
    stop();
    expect(changed).toBeUndefined();
  });

  test("Docs source colors the original Markdown without interpreting tags or changing the copied text", async () => {
    const host = document.createElement("div");
    const content = "# Hello\n<script>literal</script>\n";
    useCodeColors({ apiFetch: async () => ({ runs: [7, 2, content.length - 7, 0] }) });
    const stop = renderDocsViewer(host, { api: {
      indexFiles: async () => ({ files: [{ path: "guide.md", kind: "file" }] }),
      readWorkspaceFile: async path => ({ path, content, size: content.length }),
      listSkills: async () => ({ skills: [] }),
      listRecentWorkspaces: async () => ({ recent: [] }),
    } });
    try {
      await flush();
      const source = host.querySelector('[data-gdoc-mode="source"]');
      source.click();
      await flush();
      const pre = host.querySelector(".gdoc-source-pre");
      expect(pre.textContent).toBe(content);
      expect(pre.querySelector("script")).toBeNull();
      expect(pre.querySelector(".code-keyword")?.textContent).toBe("# Hello");
      expect(source.getAttribute("aria-pressed")).toBe("true");
    } finally {
      stop();
      useCodeColors(undefined);
    }
  });

  test("docs viewer loads markdown docs and skills, toggles source/outline, and fails closed on 401/403", async () => {
    const container = document.createElement("div");
    const api = {
      indexFiles: async () => ({
        cwd: "/repo",
        dir: ".",
        partial: false,
        files: [
          { path: "README.md", kind: "file", score: 10 },
          { path: "src/main.go", kind: "file", score: 5 },
          { path: "../escape.md", kind: "file", score: 1 },
        ],
      }),
      readWorkspaceFile: async (p) => ({
        path: p,
        content: "# Welcome\n\n## Details\n\nHello **PiG Roam**!",
        size: 40,
        truncated: false,
        binary: false,
      }),
      listSkills: async () => ({
        count: 2,
        skills: [
          {
            id: "project:helper",
            name: "helper",
            description: "Project skill docs",
            scope: "project",
            path: "/repo/.pig-roam/skills/helper/SKILL.md",
          },
          {
            id: "global:outside",
            name: "outside",
            description: "Global outside workspace",
            scope: "global",
            path: "/home/user/.pig-roam/skills/outside/SKILL.md",
          },
        ],
      }),
      listRecentWorkspaces: async () => ({ cwd: "/repo", recent: [{ path: "/repo", name: "repo" }] }),
    };

    const dispose = renderDocsViewer(container, { api });
    await flush();
    await flush();

    // Only safe Markdown doc listed, and project skill resolved from absolute path under cwd.
    expect(container.querySelectorAll("[data-gdoc-doc]").length).toBe(1);
    expect(container.querySelector("[data-gdoc-skill-doc=\".pig-roam/skills/helper/SKILL.md\"]")).not.toBeNull();
    expect(container.querySelectorAll("[data-gdoc-skill-doc]").length).toBe(1);
    expect(container.querySelector("h1")?.textContent).toBe("Welcome");
    expect(container.textContent).toContain("helper");
    expect(container.textContent).toContain("outside");

    // Toggle outline & source view.
    container.querySelector("[data-gdoc-action=\"toggle-outline\"]").click();
    expect(container.querySelector(".gdoc-outline")?.textContent).toContain("Details");

    container.querySelector("[data-gdoc-mode=\"source\"]").click();
    expect(container.querySelector(".gdoc-source-pre")?.textContent).toContain("# Welcome");
    dispose();

    // Fail-closed 401
    const c401 = document.createElement("div");
    const d401 = renderDocsViewer(c401, {
      api: {
        ...api,
        indexFiles: async () => {
          throw httpErr(401, "unauthorized");
        },
      },
    });
    await flush();
    expect(c401.querySelector("[role=\"alert\"]")?.textContent).toContain("401");
    expect(c401.querySelectorAll("[data-gdoc-doc]").length).toBe(0);
    expect(c401.querySelector("input").disabled).toBe(true);
    expect(c401.querySelector("[data-gdoc-action=\"refresh-docs\"]").disabled).toBe(true);
    d401();

    // Fail-closed 403 on document read clears stale list and doc content.
    const c403 = document.createElement("div");
    const d403 = renderDocsViewer(c403, {
      api: {
        ...api,
        readWorkspaceFile: async () => {
          throw httpErr(403, "forbidden");
        },
      },
    });
    await flush();
    await flush();
    expect(c403.querySelector("[role=\"alert\"]")?.textContent).toContain("403");
    expect(c403.querySelectorAll("[data-gdoc-doc]").length).toBe(0);
    expect(c403.querySelector("h1")).toBeNull();
    expect(c403.querySelector("[data-gdoc-mode=\"source\"]").disabled).toBe(true);
    d403();
  });
});

describe("docs_canvas declarative widgets & sandboxed frame", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("validateWidgetTree accepts valid declarative nodes and rejects invalid ones", () => {
    expect(validateWidgetTree(PRESET_WIDGETS.overview)).not.toBeNull();
    expect(validateWidgetTree({ type: "script", body: "alert(1)" })).toBeNull();
    expect(validateWidgetTree({ type: "html", raw: "<img onerror=alert(1)>" })).toBeNull();
    expect(validateWidgetTree({ type: "card", title: "Bad", children: [{ type: "unknown" }] })).toBeNull();

    // Deep nesting guard (> 8)
    let deep = { type: "text", text: "leaf" };
    for (let i = 0; i < 12; i++) deep = { type: "card", title: "c", children: [deep] };
    expect(validateWidgetTree(deep)).toBeNull();
  });

  test("declarative widget renderer keeps hostile text inert and handles form submit", () => {
    const host = renderWidgetNode({
      type: "card",
      title: "<img src=x onerror=alert(1)>",
      children: [{ type: "text", text: "<script>alert(1)</script>" }],
    });
    expect(host.querySelectorAll("img").length).toBe(0);
    expect(host.querySelectorAll("script").length).toBe(0);
    expect(host.textContent).toContain("<img src=x onerror=alert(1)>");

    let submitted = null;
    const formEl = renderWidgetNode(PRESET_WIDGETS.form, {
      onFormSubmit: (title, values) => {
        submitted = { title, values };
      },
    });
    formEl.querySelector("input[type=\"text\"]").value = "looks good";
    formEl.dispatchEvent(new Event("submit", { cancelable: true }));
    expect(submitted?.values?.note).toBe("looks good");
  });

  test("createSandboxedFrame enforces empty sandbox=\"\", no srcdoc, and strict URL validation", () => {
    const frame = createSandboxedFrame("/widgets/demo");
    expect(frame).not.toBeNull();
    expect(frame.getAttribute("sandbox")).toBe("");
    expect(frame.getAttribute("srcdoc")).toBeNull();
    expect(frame.getAttribute("referrerpolicy")).toBe("no-referrer");
    expect(frame.src).toBe("/widgets/demo");

    expect(createSandboxedFrame("/\\evil.com")).toBeNull();
    expect(createSandboxedFrame("javascript:alert(1)")).toBeNull();
    expect(createSandboxedFrame("data:text/html,hi")).toBeNull();
  });

  test("canvas panel switches to frame mode, rejects unsafe URL, and fails closed on 403", async () => {
    const container = document.createElement("div");
    const dispose = renderCanvasWidgets(container);

    container.querySelector("[data-gdoc-canvas-mode=\"frame\"]").click();
    const input = container.querySelector("input");
    input.value = "/\\evil.com/x";
    container.querySelector("[data-gdoc-action=\"load-frame\"]").click();
    expect(container.querySelector("iframe")).toBeNull();
    expect(container.querySelector("[role=\"alert\"]")?.textContent).toContain("Blocked unsafe widget URL");

    container.querySelector("input").value = "https://example.com/widget";
    container.querySelector("[data-gdoc-action=\"load-frame\"]").click();
    const iframe = container.querySelector("iframe");
    expect(iframe).not.toBeNull();
    expect(iframe.getAttribute("sandbox")).toBe("");
    expect(iframe.getAttribute("srcdoc")).toBeNull();
    dispose();

    const c403 = document.createElement("div");
    const d403 = renderCanvasWidgets(c403, {
      api: {
        indexFiles: async () => {
          throw httpErr(403, "forbidden");
        },
        readWorkspaceFile: async () => {
          throw httpErr(403, "forbidden");
        },
        listSkills: async () => {
          throw httpErr(403, "forbidden");
        },
        listRecentWorkspaces: async () => {
          throw httpErr(403, "forbidden");
        },
      },
    });
    await flush();
    expect(c403.querySelector("[role=\"alert\"]")?.textContent).toContain("403");
    expect(c403.querySelector("[data-gdoc-canvas-mode=\"frame\"]").disabled).toBe(true);
    expect(c403.querySelector(".gdoc-widget-card")).toBeNull();
    d403();
  });
});

describe("docs_canvas CSP & slot invariants", () => {
  test("source files contain zero unsafe DOM sinks, inline style attributes, or forbidden slots", () => {
    const dir = import.meta.dir;
    const files = readdirSync(dir).filter((f) => f.endsWith(".ts") || f.endsWith(".css"));
    const forbidden = [
      "styl" + "e=",
      "inner" + "HTML",
      "outer" + "HTML",
      "insertAdjacent" + "HTML",
      "document." + "write",
      "ev" + "al(",
      "new " + "Function",
      "allow-scripts",
      "allow-same-origin",
      "srcdoc=",
      "\"re" + "act\"",
      "'re" + "act'",
    ];

    for (const file of files) {
      const src = readFileSync(join(dir, file), "utf8");
      for (const bad of forbidden) {
        expect(src.includes(bad)).toBe(false);
      }
    }

    const webTs = readFileSync(join(dir, "web.ts"), "utf8");
    expect(webTs.includes("slot: \"inspector\"")).toBe(true);
    expect(webTs.includes("registerCodingInspectorTab")).toBe(true);
    expect(webTs.includes("order: 73")).toBe(true);
    expect(webTs.includes("order: 74")).toBe(true);
  });
});

describe("pi.download widget save helper (upstream 36040204)", () => {
  test("downloadName sanitizes bidi/control/path chars and preserves extension within 200 UTF-8 bytes", async () => {
    const { downloadName, parseWidgetDownloadMessage, createWidgetDownloadController } = await import("./download.ts");
    expect(downloadName("report.csv")).toBe("report.csv");
    expect(downloadName("  ..dir/sub\\a:b*c?d\"e<f>g|h.txt.. ")).toBe("dir_sub_a_b_c_d_e_f_g_h.txt");
    expect(downloadName("a\u202Egpj.exe")).toBe("agpj.exe");
    expect(downloadName("   ...   ")).toBe("download");
    const long = `${"a".repeat(250)}.csv`;
    const cut = downloadName(long);
    expect(cut.endsWith(".csv")).toBe(true);
    expect(new TextEncoder().encode(cut).length).toBeLessThanOrEqual(200);

    const blob = new Blob(["a,b\n1,2\n"], { type: "text/csv" });
    const parsed = parseWidgetDownloadMessage({ kind: "download", id: "dl-1", file: blob, name: "../table.csv" });
    expect(parsed?.name).toBe("_table.csv");
    expect(parseWidgetDownloadMessage({ kind: "download", id: "", file: blob, name: "x" })).toBeUndefined();

    let visible = false;
    let asked = null;
    const saved = [];
    const ctrl = createWidgetDownloadController({
      isVisible: () => visible,
      onAsk: (a) => { asked = a; },
      save: (_f, n) => { saved.push(n); },
    });

    const outcomes = [];
    ctrl.request(blob, "table.csv", (o) => outcomes.push(o));
    expect(outcomes[0]).toEqual({ ok: false, error: "pi.download: the widget is behind another pane" });

    visible = true;
    ctrl.request(blob, "table.csv", (o) => outcomes.push(o));
    ctrl.request(blob, "other.csv", (o) => outcomes.push(o));
    expect(outcomes[1]).toEqual({ ok: false, error: "pi.download: another file waits for the person's answer" });

    asked.confirm();
    expect(saved).toEqual(["table.csv"]);
    expect(outcomes[2]).toEqual({ ok: true, saved: true });
  });
});
