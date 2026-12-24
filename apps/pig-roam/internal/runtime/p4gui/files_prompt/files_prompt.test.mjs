import { describe, expect, mock, test, beforeEach } from "bun:test";
mock.module("@pig-roam/app/v1/web", () => ({
  defineFacet: (setup) => ({ setup }),
}));
import { createTestDOM } from "../dom_test_helper.mjs";
import { createAnswerRunner, renderAnswered, renderHeldPart } from "./answer.ts";
import { AttachSendError, createComposerAttacher, whyAttachFailed } from "./attach.ts";
import { renderCrumbs, shortened, stepsOf } from "./crumbs.ts";
import { renderFilePane, renderFilePreview, renderFileView } from "./file_view.ts";
import { createFoldersManager, renderFilesPane, renderFilesRows, renderFilesTree, renderPicker } from "./files_browser.ts";
import {
  endingInPath,
  extractAtTrigger,
  matchFileMentions,
  matchPartyMentions,
  renderLazyPathPill,
  renderMentionChip,
  renderMentionsPanel,
} from "./mentions.ts";
import {
  completeSkillMentions,
  completeSlashTemplates,
  extractSlashTemplateTrigger,
  renderAgentsFilesMake,
  renderAgentsFilesSettings,
  renderInstructionsSettings,
  renderSkillsSettings,
  renderTemplatesSettings,
} from "./prompt_forms.ts";
import { formatSize, isSafeMediaOrLinkUrl, matchingSkills, matchingTemplates, offered } from "./types.ts";
import {
  createShellFilesClient,
  expandMentionsText,
  fetchMentionCompletions,
  fetchPreferences,
  fetchViewerPick,
  fetchWorkspacePromptSources,
  normalizeServerViewerId,
} from "./api_client.ts";
import { createUploadsManager, renderUploadCard } from "./upload_card.ts";
import { createViewerRegistry, PAGE_VIEWER, PDF_VIEWER, PICTURE_VIEWER, SOUND_VIEWER, TEXT_VIEWER, VIDEO_VIEWER } from "./viewers.ts";

function makeMockFilesClient(overrides = {}) {
  const tree = {
    "/home/user": [
      { name: "src", path: "/home/user/src", kind: "directory", size: 0 },
      { name: "README.md", path: "/home/user/README.md", kind: "file", size: 120 },
      { name: "index.html", path: "/home/user/index.html", kind: "file", size: 512 },
      { name: "song.mp3", path: "/home/user/song.mp3", kind: "file", size: 2048 },
      { name: "clip.mp4", path: "/home/user/clip.mp4", kind: "file", size: 4096 },
      { name: "doc.pdf", path: "/home/user/doc.pdf", kind: "file", size: 8192 },
    ],
    "/home/user/src": [
      { name: "app.ts", path: "/home/user/src/app.ts", kind: "file", size: 300 },
    ],
  };
  return {
    async home() {
      return "/home/user";
    },
    async info(path) {
      if (tree[path]) return { name: path.split("/").pop() || "/", path, kind: "directory", size: 0 };
      const all = Object.values(tree).flat();
      const found = all.find((e) => e.path === path);
      if (!found) throw new Error("Not found");
      return found;
    },
    async entries(path) {
      return { entries: tree[path] || [] };
    },
    async read(path) {
      return { kind: "text", text: `content of ${path}` };
    },
    async downloadUrl(path) {
      return `/api/workspace/file/download?path=${encodeURIComponent(path)}`;
    },
    async page(path) {
      return { children: [{ tag: "h1", children: [{ text: `Page ${path}` }] }] };
    },
    async attach(file, onProgress) {
      onProgress(file.size, file.size);
      return { path: `/home/user/.pi/uploads/${file.name}`, name: file.name };
    },
    ...overrides,
  };
}

const flush = () => new Promise((r) => setTimeout(r, 10));

describe("files_prompt GUI components", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("formatSize and URL safety guards", () => {
    expect(formatSize(21)).toBe("21 B");
    expect(formatSize(1500)).toBe("1.5 KB");
    expect(isSafeMediaOrLinkUrl("/api/workspace/file/download?path=a.png")).toBe(true);
    expect(isSafeMediaOrLinkUrl("blob:https://local/123", true)).toBe(true);
    expect(isSafeMediaOrLinkUrl("javascript:alert(1)", true)).toBe(false);
    expect(isSafeMediaOrLinkUrl("//evil.example/x", true)).toBe(false);
    expect(isSafeMediaOrLinkUrl("data:text/html,<script>", true)).toBe(false);
    expect(isSafeMediaOrLinkUrl("\n/api/workspace/file/download?path=a.png")).toBe(false);
    expect(isSafeMediaOrLinkUrl("\thttps://example.com/x")).toBe(false);
  });

  test("answer runner cancels stale responses and renders loading/failed/done", async () => {
    const runner = createAnswerRunner();
    const seen = [];
    let resolveFirst;
    runner.start(
      () => new Promise((res) => { resolveFirst = res; }),
      (a) => seen.push(a),
    );
    runner.start(async () => "second", (a) => seen.push(a));
    resolveFirst("first");
    await flush();
    expect(seen[seen.length - 1]).toEqual({ kind: "done", value: "second" });

    const host = document.createElement("div");
    renderAnswered(host, { kind: "failed", error: new Error("boom") }, () => {});
    expect(host.querySelector("[role=alert]")?.textContent).toBe("boom");

    renderHeldPart(host, { kind: "refused", error: new Error("denied") }, () => {});
    expect(host.querySelector("[data-files-refused]")?.textContent).toBe("denied");
  });

  test("crumbs shorten home path and navigate on click", () => {
    expect(shortened("/home/user/src", "/home/user")).toBe("~/src");
    expect(stepsOf("/home/user/src/lib", "/home/user").map((s) => s.name)).toEqual(["~", "src", "lib"]);

    const visited = [];
    const nav = renderCrumbs("/home/user/src/lib", "/home/user", (p) => visited.push(p));
    expect(nav.querySelector("[aria-current=location]")?.textContent).toBe("lib");
    const srcBtn = nav.querySelector('[data-files-crumb="/home/user/src"]');
    srcBtn.click();
    expect(visited).toEqual(["/home/user/src"]);
  });

  test("files tree expands folders, navigates crumbs, and opens files", async () => {
    const files = makeMockFilesClient();
    const opened = [];
    const navigated = [];
    const host = document.createElement("div");
    renderFilesPane(host, {
      held: { kind: "ready", files },
      path: "/home/user",
      home: "/home/user",
      onOpenFile: (p) => opened.push(p),
      onNavigate: (f) => navigated.push(f),
    });
    await flush();

    const toggle = host.querySelector('[data-files-toggle="/home/user/src"]');
    expect(toggle).not.toBeNull();
    toggle.click();
    await flush();

    const appFile = host.querySelector('[data-files-entry="app.ts"]');
    expect(appFile).not.toBeNull();
    appFile.click();
    expect(opened).toEqual(["/home/user/src/app.ts"]);

    const filesRowsHost = document.createElement("div");
    const folders = createFoldersManager(files);
    const uploads = createUploadsManager(files);
    renderFilesRows(filesRowsHost, {
      folder: "/home/user",
      folders,
      uploads,
      onOpen: (e) => opened.push(e.path),
      onUpload: () => {},
    });
    await flush();
    expect(filesRowsHost.querySelector('[data-files-upload-here="/home/user"]')).not.toBeNull();
    expect(filesRowsHost.querySelector('[data-files-entry="README.md"]')).not.toBeNull();
  });

  test("files picker filters entries and picks folder or file", async () => {
    const files = makeMockFilesClient();
    let picked = null;
    const host = document.createElement("div");
    renderPicker(host, {
      held: { kind: "ready", files },
      pick: "folder",
      start: "/home/user",
      onPick: (p) => { picked = p; },
    });
    await flush();
    host.querySelector("[data-files-use]").click();
    expect(picked).toBe("/home/user");

    let pickedFile = null;
    const fileHost = document.createElement("div");
    renderPicker(fileHost, {
      held: { kind: "ready", files },
      pick: "file",
      start: "/home/user",
      onPick: (p) => { pickedFile = p; },
    });
    await flush();
    const filter = fileHost.querySelector("[data-files-filter]");
    filter.value = "readme";
    filter.dispatchEvent(new Event("input"));
    const readmeRow = fileHost.querySelector('[data-files-entry="README.md"]');
    expect(readmeRow).not.toBeNull();
    readmeRow.click();
    expect(pickedFile).toBe("/home/user/README.md");
  });

  test("switching a Markdown file keeps keyboard focus and lets the reader arrow back to rendered text", async () => {
    const host = document.createElement("div");
    const files = makeMockFilesClient({ read: async () => ({ kind: "text", text: "# A\n\nB\n" }) });
    const stop = renderFileView(host, { files, entry: await files.info("/home/user/README.md"), place: "pane" });
    const source = host.querySelector('[data-files-viewer="pi.files.text"]');
    source.focus();
    source.click();
    await flush();
    expect(document.activeElement === source).toBe(true);
    expect(host.querySelector("[data-files-text]").textContent).toBe("# A\n\nB\n");
    expect(host.querySelector(".pfp-gutter").textContent).toBe("1\n2\n3\n4");
    source.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft" }));
    await flush();
    expect(document.activeElement?.getAttribute("data-files-viewer")).toBe("pi.files.markdown");
    expect(document.activeElement?.getAttribute("aria-selected")).toBe("true");
    expect(host.querySelector("[data-files-markdown]")?.querySelector("h1")?.textContent).toBe("A");
    stop();
  });

  test("a phone steps into folders, keeps the opened file current, and returns to the workspace via crumbs", async () => {
    const host = document.createElement("div");
    const files = makeMockFilesClient();
    const view = { matches: true, addEventListener(_, fn) { this.change = fn; }, removeEventListener() { this.change = undefined; } };
    const original = globalThis.matchMedia;
    globalThis.matchMedia = () => view;
    let stop;
    try {
      stop = renderFilesPane(host, { held: { kind: "ready", files }, path: "/home/user", home: "/home/user" });
      await flush();
      host.querySelector('[data-files-entry="src"]').click();
      await flush();
      expect(host.querySelector("[data-files-path]").getAttribute("data-files-path")).toBe("/home/user/src");
      host.querySelector('[data-files-entry="app.ts"]').click();
      expect(host.querySelector('[data-files-entry="app.ts"]').getAttribute("aria-current")).toBe("true");
      view.matches = false;
      view.change();
      expect(host.querySelector('[role="tree"]')?.getAttribute("aria-label")).toBe("/home/user/src");
      host.querySelector('[data-files-crumb="/home/user"]').click();
      expect(host.querySelector('[data-files-entry="README.md"]')).not.toBeNull();
    } finally {
      stop?.();
      if (original === undefined) delete globalThis.matchMedia;
      else globalThis.matchMedia = original;
    }
    expect(view.change).toBeUndefined();
  });

  test("file viewer switches between page and text viewers, supports media & pdf", async () => {
    const files = makeMockFilesClient();
    const registry = createViewerRegistry();

    const htmlHost = document.createElement("div");
    renderFileView(htmlHost, {
      files,
      entry: { name: "index.html", path: "/home/user/index.html", kind: "file", size: 512 },
      place: "pane",
      registry,
    });
    await flush();
    expect(htmlHost.querySelector("[data-files-page]")?.textContent).toBe("Page /home/user/index.html");
    const textTab = htmlHost.querySelector('[data-files-viewer="pi.files.text"]');
    expect(textTab).not.toBeNull();
    textTab.click();
    await flush();
    expect(htmlHost.querySelector("[data-files-text]")?.textContent).toContain("content of /home/user/index.html");

    const audioHost = document.createElement("div");
    renderFileView(audioHost, {
      files,
      entry: { name: "song.mp3", path: "/home/user/song.mp3", kind: "file", size: 2048 },
      place: "inline",
      registry,
    });
    await flush();
    expect(audioHost.querySelector("[data-files-audio]")?.getAttribute("src")).toContain("song.mp3");

    const videoHost = document.createElement("div");
    renderFileView(videoHost, {
      files,
      entry: { name: "clip.mp4", path: "/home/user/clip.mp4", kind: "file", size: 4096 },
      place: "pane",
      registry,
    });
    await flush();
    expect(videoHost.querySelector("[data-files-video]")?.getAttribute("src")).toContain("clip.mp4");

    const previewHost = document.createElement("div");
    renderFilePreview(previewHost, { files, path: "/home/user/notes.txt", registry });
    expect(previewHost.children.length).toBe(0);
    // Upstream's Markdown viewer draws a README, and shows its source on request.
    renderFilePreview(previewHost, { files, path: "/home/user/README.md", registry });
    await flush();
    expect(previewHost.querySelector("[data-files-markdown]")?.textContent).toBe("content of /home/user/README.md");
    expect(previewHost.querySelectorAll("[data-files-viewer]").map((tab) => tab.textContent)).toEqual(["Rendered", "Text"]);

    const pdfHost = document.createElement("div");
    const prevNav = globalThis.navigator;
    globalThis.navigator = { pdfViewerEnabled: false };
    let pdfStatus = null;
    PDF_VIEWER.render(
      pdfHost,
      { name: "doc.pdf", path: "/home/user/doc.pdf", size: 8192, text: async () => undefined, url: async () => "/x", page: async () => "/x" },
      "pane",
      (s) => { pdfStatus = s; },
    );
    expect(pdfStatus?.kind).toBe("failed");
    globalThis.navigator = prevNav;

    const folderPaneHost = document.createElement("div");
    let openedFolder = null;
    renderFilePane(folderPaneHost, {
      held: { kind: "ready", files },
      path: "/home/user/src",
      onOpenFolder: (f) => { openedFolder = f; },
    });
    await flush();
    folderPaneHost.querySelector("[data-files-show-folder]")?.click();
    expect(openedFolder).toBe("/home/user/src");
  });

  test("upload card renders sending progress, asking replace, and failed retry states", () => {
    const actions = { replaced: 0, retried: 0, cancelled: 0 };
    const handlers = {
      onReplace: () => actions.replaced++,
      onRetry: () => actions.retried++,
      onCancel: () => actions.cancelled++,
    };

    const sending = renderUploadCard(
      { id: 1, name: "a.bin", folder: "/", size: 1000, state: { kind: "sending", sent: 400 } },
      handlers,
    );
    expect(sending.querySelector("progress")?.getAttribute("value")).toBe("400");

    const asking = renderUploadCard(
      { id: 2, name: "b.txt", folder: "/", size: 100, state: { kind: "asking" } },
      handlers,
    );
    asking.querySelector("[data-files-replace]").click();
    expect(actions.replaced).toBe(1);

    const failed = renderUploadCard(
      { id: 3, name: "c.txt", folder: "/", size: 100, state: { kind: "failed", error: "Network error" } },
      handlers,
    );
    expect(failed.querySelector("[role=alert]")?.textContent).toBe("Network error");
    failed.querySelector("[data-files-retry]").click();
    failed.querySelector("[data-files-cancel]").click();
    expect(actions.retried).toBe(1);
    expect(actions.cancelled).toBe(1);
  });

  test("composer attacher maps upload failures and landed file mention", async () => {
    expect(whyAttachFailed(new AttachSendError(0))).toBe("connection lost");
    expect(whyAttachFailed(new AttachSendError(403))).toBe("you may not upload to this machine");
    expect(whyAttachFailed(new AttachSendError(502))).toBe("the machine answered 502");

    const attacher = createComposerAttacher(makeMockFilesClient(), "local");
    const res = await attacher.upload({ name: "note.md", size: 42 }, () => {});
    expect(res.kind).toBe("landed");
    expect(res.mention.type).toBe("file");
    expect(res.mention.label).toBe("note.md");
  });

  test("mentions trigger, file/party/skill completion, chip rendering, and expand panel", async () => {
    expect(extractAtTrigger("hello @Anna Smith", 17)).toEqual({ query: "Anna Smith", start: 6, end: 17 });
    expect(extractAtTrigger("a @one two three four", 21)).toBeNull();

    const fileItems = matchFileMentions("src/a", ["src/app.ts", ".env", "docs/readme.md"]);
    expect(fileItems[0].label).toBe("src/app.ts");

    const partyItems = matchPartyMentions(
      "p",
      [
        { party: { kind: "agent", session: "s1" }, name: "" },
        { party: { kind: "person", person: "p1" }, name: "Paula" },
      ],
      { workspace: "w1", session: "s1" },
    );
    expect(partyItems[0].label).toBe("pi");
    expect(partyItems[1].label).toBe("Paula");

    const chip = renderMentionChip("party", "pi", { kind: "agent", session: "s1" });
    expect(chip.getAttribute("data-mention-type")).toBe("party");
    expect(chip.getAttribute("title")).toBe("pi · agent");

    const inserted = [];
    const panelHost = document.createElement("div");
    renderMentionsPanel(panelHost, {
      items: fileItems,
      onInsert: (item) => inserted.push(item.label),
      onExpand: async (txt) => ({ text: `expanded:${txt}` }),
    });
    panelHost.querySelector('[data-mention-item="file:local:src/app.ts"]').click();
    expect(inserted).toEqual(["src/app.ts"]);
    expect(panelHost.querySelectorAll("[data-chip-kind=mention]").length).toBe(1);

    const qInput = panelHost.querySelector("[data-mentions-query]");
    qInput.value = "@src/app.ts";
    panelHost.querySelector("[data-mentions-expand-btn]").click();
    await flush();
    expect(panelHost.querySelector("[data-mentions-expanded]")?.textContent).toBe("expanded:@src/app.ts");
  });

  test("a file opens in a tab of its own, beside the tree as it was, and a double click keeps it", async () => {
    const facet = (await import("./web.ts")).default;
    const state = { cwd: "/first" };
    let tab, file;
    const followers = new Set();
    const onState = (next) => { for (const fn of [...followers]) fn(next); };
    const asked = [];
    const custom = globalThis.CustomEvent;
    globalThis.window = document.createElement("window");
    globalThis.CustomEvent = Event;
    window.addEventListener("pig-roam:open-file", (ev) => asked.push(ev.detail));
    const shell = {
      getState: () => state,
      subscribe: (fn) => { followers.add(fn); return () => followers.delete(fn); },
      async apiFetch(url) {
        const { pathname, searchParams } = new URL(url, "https://local");
        if (pathname === "/api/files/entries") {
          if (searchParams.get("cwd") === "/second") return { entries: [] };
          if (searchParams.get("dir") === "src") {
            return { entries: [{ name: "a.html", kind: "file", path: "src/a.html", size: 20 }] };
          }
          return { entries: [{ name: "src", kind: "directory", path: "src", size: 0 }] };
        }
        if (pathname === "/api/files/info" && searchParams.get("path") === "src/a.html") {
          return { name: "a.html", kind: "file", path: "src/a.html", size: 20 };
        }
        if (pathname === "/api/files/page") return { children: [{ text: "First workspace" }] };
        throw new Error("unexpected request");
      },
    };
    facet.setup({
      shell,
      registerView: (spec) => {
        if (spec.id === "files-prompt-file") file = spec;
        return () => {};
      },
      registerCodingInspectorTab: (spec) => {
        if (spec.id === "gui-files-prompt-files") tab = spec;
        return () => {};
      },
      registerComposerExt: () => () => {},
      registerPaletteAction: () => () => {},
      onDispose: () => {},
    });
    const host = document.createElement("div");
    const stop = tab.render(host);
    await flush();
    host.querySelector('[data-files-toggle="src"]').click();
    await flush();
    host.querySelector('[data-files-entry="a.html"]').click();
    await flush();
    expect(asked).toEqual([{ path: "src/a.html", pending: true }]);
    expect(host.querySelector("[data-files-page]")).toBeNull();
    expect(host.querySelector('[data-files-toggle="src"]').getAttribute("aria-expanded")).toBe("true");
    host.querySelector('[data-files-entry="a.html"]').dispatchEvent(new Event("dblclick"));
    expect(asked.at(-1)).toEqual({ path: "src/a.html", pending: false });
    const tabHost = document.createElement("div");
    const close = file.render(tabHost, { piece: ["src/a.html"] });
    await flush();
    expect(tabHost.querySelector("[data-files-page]").textContent).toBe("First workspace");
    expect(tabHost.querySelector(".pfp-file-top")).toBeNull();
    close();
    state.cwd = "/second";
    onState(state);
    await flush();
    expect(host.querySelector('[data-files-entry="a.html"]')).toBeNull();
    stop();
    delete globalThis.window;
    globalThis.CustomEvent = custom;
  });

  test("file suggestions refresh the current query, cancel stale searches, and descend one folder at a time", async () => {
    const facet = (await import("./web.ts")).default;
    let mentions, dispose, firstSignal, finishFirst, firstStarted;
    const started = new Promise((resolve) => { firstStarted = resolve; });
    const state = { cwd: "/repo" };
    const shell = {
      getState: () => state,
      async apiFetch(url, opts) {
        const { pathname, searchParams } = new URL(url, "https://local");
        if (pathname === "/api/p4/prompt/context") return { agentsFiles: [], skills: [], templates: [] };
        if (pathname === "/api/files/index" && searchParams.get("q") === "old") {
          firstSignal = opts.signal;
          firstStarted();
          return new Promise((resolve) => { finishFirst = resolve; });
        }
        if (pathname === "/api/files/index" && searchParams.get("q") === "src") {
          return { files: [{ path: "src", kind: "directory" }] };
        }
        if (pathname === "/api/files/complete" && searchParams.get("dir") === "src" && searchParams.get("prefix") === "ma") {
          return { dir: "src", entries: [{ name: "main.go", kind: "file" }] };
        }
        throw new Error("unexpected request");
      },
    };
    facet.setup({
      shell,
      registerView: () => () => {},
      registerCodingInspectorTab: () => () => {},
      registerComposerExt: (ext) => {
        if (ext.id === "gui-files-prompt-mentions") mentions = ext;
        return () => {};
      },
      registerPaletteAction: () => () => {},
      onDispose: (fn) => { dispose = fn; },
    });
    const ask = (text, refresh) => mentions.getSuggestions(text, text.length, { shell, refresh });
    const next = (text) => new Promise((resolve) => {
      const refresh = () => resolve(ask(text, refresh));
      ask(text, refresh);
    });
    let lateRefreshes = 0;
    try {
      ask("@old", () => { lateRefreshes++; });
      await started;
      const folder = await next("see @src");
      expect(firstSignal.aborted).toBe(true);
      expect(folder.items[0].insertText).toBe("@src/");
      finishFirst({ files: [{ path: "old.log", kind: "file" }] });
      const file = await next("see @src/ma");
      expect(lateRefreshes).toBe(0);
      expect(file.items[0]).toMatchObject({ insertText: "@src/main.go ", replaceStart: 4, replaceEnd: 11 });
      state.cwd = "/other";
      expect(ask("see @src/ma", () => {})).toBeNull();
    } finally {
      dispose();
    }
  });

  test("a stale mention response cannot replace a selection or expand edited-away file chips", async () => {
    const host = document.createElement("div");
    const requests = [];
    const sent = [];
    const opened = [];
    const stop = renderMentionsPanel(host, {
      onLoad: (query, signal) => new Promise((resolve) => { requests.push({ query, signal, resolve }); }),
      onOpenFile: (path, folder) => opened.push({ path, folder }),
      onExpand: async (text, placed) => { sent.push(placed); return { text }; },
    });
    const input = host.querySelector("[data-mentions-query]");
    input.value = "look @a";
    input.dispatchEvent(new Event("input"));
    requests[1].resolve(matchFileMentions("a", ["src/a.ts"]));
    await flush();
    requests[0].resolve(matchFileMentions("", ["stale.md"]));
    await flush();
    host.querySelector('[data-mention-item="file:local:src/a.ts"]').click();
    host.querySelector("[data-chip-kind=mention]").click();
    expect(opened).toEqual([{ path: "src/a.ts", folder: false }]);
    host.querySelector("[data-mentions-expand-btn]").click();
    await flush();
    expect(sent[0]).toEqual([{ type: "file", label: "src/a.ts", subject: { machine: "local", path: "src/a.ts" }, at: 5, end: 14 }]);
    input.value = "look @other";
    input.dispatchEvent(new Event("input"));
    host.querySelector("[data-mentions-expand-btn]").click();
    await flush();
    expect(sent[1]).toEqual([]);
    stop();
    expect(requests[2].signal.aborted).toBe(true);
  });

  test("prompt forms toggle switches, filter offered skills/templates, and autosave instructions", async () => {
    const promptCtx = {
      agentsFiles: [
        { path: "AGENTS.md", source: "workingFolder" },
        { path: "~/.pi/AGENTS.md", source: "machineGlobal" },
      ],
      skills: [
        { name: "review", description: "Code review helper", path: ".pi/skills/review/SKILL.md", source: "project" },
        { name: "review", description: "User review helper", path: "~/.pi/skills/review/SKILL.md", source: "user" },
      ],
      skippedSkills: [{ path: ".pi/skills/nodata/SKILL.md", source: "project" }],
      templates: [
        { name: "fix", description: "Fix bug", argumentHint: "<issue>", path: ".pi/prompts/fix.md", source: "project" },
        { name: "fix", description: "User fix", path: "~/.pi/prompts/fix.md", source: "user" },
      ],
    };

    expect(offered(promptCtx.skills, { user: true, project: true }).offered.length).toBe(1);
    expect(offered(promptCtx.skills, { user: true, project: false }).offered[0].source).toBe("user");
    expect(completeSkillMentions("rev", promptCtx)[0].label).toBe("review");
    expect(extractSlashTemplateTrigger("/fi", 3)).toEqual({ query: "fi", start: 0, end: 3 });
    expect(completeSlashTemplates("fi", promptCtx)[0].insert).toBe("/fix ");
    expect(matchingSkills(promptCtx.skills, { user: true, project: true }, "helper").length).toBe(1);
    expect(matchingTemplates(promptCtx.templates, { user: true, project: true }, "bug").length).toBe(1);

    let agentsSaved = null;
    const agentsHost = document.createElement("div");
    renderAgentsFilesSettings(agentsHost, {
      context: promptCtx,
      onSave: (s) => { agentsSaved = s; },
    });
    expect(agentsHost.querySelector("[data-agents-files-files]")?.textContent).toContain("AGENTS.md");
    const globalRow = agentsHost.querySelector('[data-agents-files-switch="machineGlobal"]');
    const globalCb = globalRow.querySelector("input");
    globalCb.checked = false;
    globalCb.dispatchEvent(new Event("change"));
    expect(agentsSaved.machineGlobal).toBe(false);
    expect(agentsHost.querySelector("[data-agents-files-files]")?.textContent).not.toContain("~/.pi/AGENTS.md");

    let makeVal = null;
    const makeHost = document.createElement("div");
    renderAgentsFilesMake(makeHost, { onChange: (v) => { makeVal = v; } });
    expect(makeVal.workingFolder).toBe(true);

    const skillsHost = document.createElement("div");
    renderSkillsSettings(skillsHost, { context: promptCtx });
    expect(skillsHost.querySelectorAll("[data-skills-skill]").length).toBe(1);
    expect(skillsHost.querySelectorAll("[data-skills-skipped]").length).toBe(2);

    const untrusted = document.createElement("div");
    renderSkillsSettings(untrusted, { context: { agentsFiles: [], skills: [], templates: [], untrusted: { skills: [".pig/skills/a/SKILL.md"], templates: [] } } });
    expect(untrusted.querySelector("[data-skills-skipped]")?.textContent).toBe(
      ".pig/skills/a/SKILL.md\nThis folder is not trusted, so the agent does not load it. To trust it, run pig there and enter /trust.",
    );
    const untrustedTemplates = document.createElement("div");
    renderTemplatesSettings(untrustedTemplates, { context: { agentsFiles: [], skills: [], templates: [], untrusted: { skills: [], templates: [".pig/prompts/a.md"] } } });
    expect(untrustedTemplates.querySelector("[data-templates-skipped]")?.textContent).toContain("This folder is not trusted");

    const tmplHost = document.createElement("div");
    renderTemplatesSettings(tmplHost, {
      context: promptCtx,
      onFillTemplate: async () => ({ text: "Filled template!" }),
    });
    expect(tmplHost.querySelectorAll("[data-templates-template]").length).toBe(1);
    expect(tmplHost.querySelectorAll("[data-templates-skipped]").length).toBe(1);
    tmplHost.querySelector('[data-template-preview="fix"]').click();
    await flush();
    expect(tmplHost.querySelector("[data-template-preview-text]")?.textContent).toBe("Filled template!");

    let savedInstructions = "";
    const instHost = document.createElement("div");
    renderInstructionsSettings(instHost, {
      text: "Initial",
      debounceMs: 15,
      onSave: async (t) => { savedInstructions = t; },
    });
    instHost.querySelector("[data-instructions-text]").click();
    const area = instHost.querySelector("[data-instructions-editor]");
    area.value = "Updated instructions";
    area.dispatchEvent(new Event("input"));
    await new Promise((r) => setTimeout(r, 40));
    expect(savedInstructions).toBe("Updated instructions");
    expect(instHost.querySelector("[data-instructions-saving]")?.textContent).toBe("Saved");
  });

  test("files tree drag and drop dispatches dropped files", async () => {
    const files = makeMockFilesClient();
    const folders = createFoldersManager(files);
    const uploads = createUploadsManager(files);
    let dropped = null;
    const host = document.createElement("div");
    renderFilesTree(host, {
      root: "/home/user",
      folders,
      uploads,
      expanded: new Set(),
      onExpandedChange: () => {},
      onOpen: () => {},
      onUpload: () => {},
      onFilesDropped: (fl, folder) => { dropped = { count: fl.length, folder }; },
    });
    await flush();
    const section = host.querySelector("[data-files-drop]");
    const dropEv = new Event("drop");
    dropEv.dataTransfer = { files: [{ name: "x.txt", size: 5 }] };
    section.dispatchEvent(dropEv);
    expect(dropped).toEqual({ count: 1, folder: "/home/user" });
  });

  test("api_client matches exact server endpoint contracts and surfaces 404/403 errors", async () => {
    const requests = [];
    const shell = {
      getState: () => ({ cwd: "/work/repo" }),
      async apiFetch(url, opts) {
        requests.push({ url, opts });
        if (url.startsWith("/api/files/entries?")) {
          const params = new URL(url, "https://local").searchParams;
          if (params.get("dir") === "../etc") throw Object.assign(new Error("path escapes workspace root"), { status: 403 });
          if (!params.has("dir")) return { entries: [{ name: "src", path: "src", kind: "directory", size: 0 }] };
          if (params.get("dir") === "src") {
            if (params.get("after") === "a b" && params.get("folder") === "false") {
              return { entries: [{ name: "main.go", path: "src/main.go", kind: "file", size: 17 }] };
            }
            return {
              entries: [{ name: "a b", path: "src/a b", kind: "file", size: 4 }],
              next: { name: "a b", folder: false },
            };
          }
        }
        if (url.startsWith("/api/files/info?")) {
          if (url.includes("missing")) throw Object.assign(new Error("file not found"), { status: 404 });
          return { name: "src", path: "src", kind: "directory", size: 0 };
        }
        if (url.startsWith("/api/files/index?")) {
          return { dir: "src", files: [{ path: "main.go", kind: "file", score: 100 }] };
        }
        if (url.startsWith("/api/files/complete?")) {
          return {
            cwd: "/work/repo",
            dir: "src",
            prefix: "m",
            entries: [
              { name: "main.go", kind: "file" },
              { name: "models", kind: "directory" },
            ],
            partial: false,
          };
        }
        if (url.startsWith("/api/files/viewer-pick?")) {
          if (url.includes("..%2F")) {
            const err = new Error("path escapes workspace root");
            err.status = 403;
            throw err;
          }
          return {
            cwd: "/work/repo",
            path: "src/photo.png",
            classification: { kind: "image", mime: "image/png", ext: "png" },
            downloadMime: "image/png",
            isPage: false,
            viewers: [{ viewer: "picture", holds: "bytes" }],
          };
        }
        if (url.startsWith("/api/workspace/file?")) {
          if (url.includes("missing.txt")) {
            const err = new Error("file not found");
            err.status = 404;
            throw err;
          }
          if (url.includes("secret.txt")) {
            const err = new Error("path escapes workspace root");
            err.status = 403;
            throw err;
          }
          if (url.includes("long.txt")) return { path: "long.txt", content: "only its start", size: 9_000_000, truncated: true, binary: false };
          if (url.includes("bin.dat")) {
            return { path: "bin.dat", content: "", size: 128, truncated: false, binary: true };
          }
          return { path: "README.md", content: "# Hello\n", size: 8, truncated: false, binary: false };
        }
        if (url.startsWith("/api/mentions/complete?")) {
          return {
            query: "a",
            trigger: null,
            items: [
              { key: "file:src/app.ts", label: "src/app.ts", hint: "file", typed: "src/app.ts", subject: { machine: "local", path: "src/app.ts" }, score: 90 },
              { key: "file:src/", label: "src/", hint: "file", typed: "src", subject: { machine: "local", path: "src" }, score: 85 },
              { key: "party:agent", label: "pi", hint: "party", subject: { kind: "agent", session: "s1" }, score: 80 },
              { key: "party:person:p1", label: "Alice", hint: "party", subject: { kind: "person", person: "p1" }, score: 75 },
              { key: "skill:review", label: "review", hint: "skill", subject: { name: "review" }, score: 70 },
            ],
            count: 5,
          };
        }
        if (url === "/api/mentions/expand") {
          const body = JSON.parse(opts.body);
          return {
            text: `expanded:${body.text}`,
            mentions: body.mentions.map((m) => ({ mention: { ...m, outcome: "expanded" }, content: [{ type: "text", text: "ok" }] })),
            tokens: [{ raw: "@src/app.ts", label: "src/app.ts", start: 0, end: 11, utf16Start: 0, utf16End: 11 }],
          };
        }
        if (url.startsWith("/api/workspace/files?")) {
          return { cwd: "/work/repo", files: ["README.md"], count: 1 };
        }
        throw new Error(`unexpected URL: ${url}`);
      },
    };

    const client = createShellFilesClient(shell);
    const listed = await client.entries(".");
    expect(listed.entries).toEqual([{ name: "src", path: "src", kind: "directory", size: 0 }]);
    const first = await client.entries("/work/repo/src");
    const more = await client.entries("src", first.next);
    expect(more.entries[0]).toEqual({ name: "main.go", path: "src/main.go", kind: "file", size: 17 });
    expect((await client.search("main", "src"))[0].path).toBe("src/main.go");
    expect((await client.info("src")).kind).toBe("directory");
    await expect(client.info("missing.pdf")).rejects.toThrow("file not found");

    // A forbidden listing must not fall back to another workspace.
    let listErr = null;
    try {
      await client.entries("../etc");
    } catch (err) {
      listErr = err;
    }
    expect(listErr?.status).toBe(403);
    expect(requests.some((r) => r.url.startsWith("/api/workspace/files"))).toBe(false);

    // /api/files/complete joins dir into path
    const completed = await client.complete("m", "src");
    expect(completed).toEqual([
      { name: "main.go", path: "src/main.go", kind: "file", size: 0 },
      { name: "models", path: "src/models", kind: "directory", size: 0 },
    ]);

    // /api/workspace/file text, binary, 404, 403
    expect(await client.read("README.md")).toEqual({ kind: "text", text: "# Hello\n" });
    expect(await client.read("bin.dat")).toEqual({ kind: "binary" });
    // A file longer than the server gives can't be shown: its start alone would pass for all of it.
    expect(await client.read("long.txt")).toEqual({ kind: "binary" });
    await expect(client.read("missing.txt")).rejects.toThrow("file not found");
    await expect(client.read("secret.txt")).rejects.toThrow("path escapes workspace root");

    // /api/workspace/file/download URL encoding & safety
    const dlUrl = await client.downloadUrl("src/my file.png");
    expect(dlUrl).toBe("/api/workspace/file/download?path=src%2Fmy+file.png&cwd=%2Fwork%2Frepo");
    expect(isSafeMediaOrLinkUrl(dlUrl, false)).toBe(true);
    expect(isSafeMediaOrLinkUrl("/\\evil.com/x", true)).toBe(false);

    // /api/files/viewer-pick full payload + normalizeServerViewerId + 403
    const vp = await fetchViewerPick(shell, "src/photo.png");
    expect(vp.classification.kind).toBe("image");
    expect(vp.downloadMime).toBe("image/png");
    expect(vp.isPage).toBe(false);
    expect(normalizeServerViewerId(vp.viewers[0].viewer)).toBe("pi.files.picture");
    await expect(fetchViewerPick(shell, "../etc/passwd")).rejects.toThrow("path escapes workspace root");

    // /api/mentions/complete iconKind mapping
    const mentions = await fetchMentionCompletions(shell, "a");
    expect(mentions.map((m) => m.iconKind)).toEqual(["file", "folder", "agent", "person", "skill"]);

    // /api/mentions/expand forwards mentions and returns { text, mentions, tokens }
    const expanded = await expandMentionsText(shell, "@src/app.ts", undefined, [
      { type: "file", subject: { machine: "local", path: "src/app.ts" }, label: "src/app.ts", at: 0, end: 11 },
    ]);
    expect(expanded.text).toBe("expanded:@src/app.ts");
    expect(expanded.mentions.length).toBe(1);
    expect(expanded.tokens.length).toBe(1);
  });

  test("viewers enforce URL safety, inert page rendering, PDF revocation, and 404/403 failure states", async () => {
    const host = document.createElement("div");

    // Text viewer error (404)
    let textStatus = null;
    TEXT_VIEWER.render(
      host,
      { name: "missing.txt", path: "missing.txt", size: 0, text: async () => { throw new Error("404 not found"); }, url: async () => "", page: async () => "" },
      "pane",
      (s) => { textStatus = s; },
    );
    await flush();
    expect(textStatus).toEqual({ kind: "failed", text: "404 not found" });

    // Picture viewer blocks unsafe URLs
    for (const bad of ["//evil.com/a.png", "javascript:alert(1)", "/\\evil.com/a.png"]) {
      let picStatus = null;
      PICTURE_VIEWER.render(
        host,
        { name: "a.png", path: "a.png", size: 10, text: async () => undefined, url: async () => bad, page: async () => "" },
        "inline",
        (s) => { picStatus = s; },
      );
      await flush();
      expect(picStatus?.kind).toBe("failed");
    }

    // Audio & video block unsafe URLs
    for (const viewer of [SOUND_VIEWER, VIDEO_VIEWER]) {
      let mediaStatus = null;
      viewer.render(
        host,
        { name: "m.mp4", path: "m.mp4", size: 10, text: async () => undefined, url: async () => "javascript:void(0)", page: async () => "" },
        "inline",
        (s) => { mediaStatus = s; },
      );
      await flush();
      expect(mediaStatus?.kind).toBe("failed");
    }

    // Even a malformed preview response cannot supply live tags or attributes.
    const pageClient = createShellFilesClient({
      getState: () => ({ cwd: "/repo" }),
      apiFetch: async (url) => {
        if (url.startsWith("/api/files/page?")) {
          return { children: [
            { tag: "h2", onclick: "skip", children: [{ text: "<img src=x>" }] },
            { tag: "script", children: [{ text: "skip" }] },
            { tag: "iframe", src: "/skip" },
          ] };
        }
        throw new Error("not a page response");
      },
    });
    const stopPage = renderFileView(host, {
      files: pageClient, entry: { name: "p.html", path: "p.html", size: 10, kind: "file" }, place: "pane",
    });
    await flush();
    const article = host.querySelector("[data-files-page]");
    expect(article?.textContent).toBe("<img src=x>");
    expect(article.querySelector("h2").hasAttribute("onclick")).toBe(false);
    for (const tag of ["img", "iframe", "script"]) expect(article.querySelector(tag)).toBeNull();
    stopPage();

    // PDF bytes are retrieved through the shell. No navigation until the user opts in.
    const prevURL = globalThis.URL;
    const prevNav = globalThis.navigator;
    let created = 0;
    let revoked = 0;
    globalThis.navigator = { pdfViewerEnabled: true };
    globalThis.URL = Object.assign(Object.create(prevURL), {
      createObjectURL: () => { created++; return "blob:https://local/pdf-1"; },
      revokeObjectURL: () => { revoked++; },
    });
    let pdfStatus = null;
    const disposePdf = PDF_VIEWER.render(
      host,
      {
        name: "doc.pdf",
        path: "doc.pdf",
        size: 16,
        text: async () => undefined,
        url: async () => "/api/workspace/file/download?path=doc.pdf",
        page: async () => "",
        blob: async () => new Blob(["%PDF-1.7\n"]),
      },
      "pane",
      (s) => { pdfStatus = s; },
    );
    await flush();
    expect(pdfStatus?.kind).toBe("shown");
    expect(created).toBe(1);
    const link = host.querySelector("[data-files-pdf]");
    expect(link?.href).toBe("blob:https://local/pdf-1");
    expect(link?.getAttribute("rel")).toBe("noopener noreferrer");
    disposePdf();
    expect(revoked).toBe(1);
    const malformed = document.createElement("div");
    PDF_VIEWER.render(malformed, { blob: async () => new Blob(["<html>not a PDF"]) }, "pane", (s) => { pdfStatus = s; });
    await flush();
    expect(pdfStatus.kind).toBe("failed");
    expect(malformed.querySelector("[data-files-pdf]")).toBeNull();
    let deliver;
    const stopSlow = PDF_VIEWER.render(malformed, {
      blob: () => new Promise((resolve) => { deliver = resolve; }),
    }, "pane", (s) => { pdfStatus = s; });
    stopSlow();
    deliver(new Blob(["%PDF-1.6\n"]));
    await flush();
    expect(created).toBe(1);
    globalThis.URL = prevURL;
    globalThis.navigator = prevNav;

    // file_view download surfaces 403/unsafe URL errors in alert
    const badDlHost = document.createElement("div");
    renderFileView(badDlHost, {
      files: makeMockFilesClient({
        async downloadUrl() { return "//evil.example/payload"; },
      }),
      entry: { name: "README.md", path: "README.md", kind: "file", size: 12 },
      place: "pane",
    });
    await flush();
    badDlHost.querySelector("[data-files-download]").click();
    await flush();
    expect(badDlHost.querySelector("[role=alert]")?.hidden).toBe(false);
  });

  test("a rejected native media source retries via the shell and releases playback on close", async () => {
    const host = document.createElement("div");
    const requests = [];
    const files = createShellFilesClient({
      getState: () => ({ cwd: "/repo" }),
      fetchResponse: async (url) => {
        requests.push(url);
        return new Response("clip", { headers: { "Content-Type": "video/mp4" } });
      },
    });
    const stop = renderFileView(host, {
      files, entry: { name: "clip.mp4", path: "src/clip.mp4", kind: "file", size: 4 }, place: "pane",
    });
    await flush();
    const video = host.querySelector("[data-files-video]");
    expect(requests).toEqual([]);
    video.dispatchEvent(new Event("error"));
    await flush();
    expect(requests).toEqual(["/api/workspace/file/download?path=src%2Fclip.mp4&cwd=%2Frepo"]);
    expect(video.src.startsWith("blob:")).toBe(true);
    stop();
    expect(video.hasAttribute("src")).toBe(false);
    video.dispatchEvent(new Event("error"));
    expect(host.querySelector("[data-files-status]").getAttribute("data-files-status")).toBe("loaded");
  });

  test("lazy path pills issue zero eager stat calls, fall back to suffix search, and fail closed on 401/403", async () => {
    expect(
      endingInPath(
        [
          { name: "install.md", path: "docs/install.md", kind: "file", size: 10 },
          { name: "uninstall.md", path: "docs/uninstall.md", kind: "file", size: 10 },
        ],
        "install.md",
      ).map((e) => e.path),
    ).toEqual(["docs/install.md"]);

    let infoCalls = 0;
    let searchCalls = 0;
    const opened = [];
    const pillWrap = renderLazyPathPill({
      path: "README.md",
      files: {
        async info(p) {
          infoCalls++;
          return { name: "README.md", path: p, kind: "file", size: 100 };
        },
        async search() {
          searchCalls++;
          return [];
        },
      },
      onOpen: (e) => opened.push(e.path),
    });
    expect(infoCalls).toBe(0);
    expect(searchCalls).toBe(0);
    const pill = pillWrap.querySelector("[data-path-pill]");
    expect(pill.getAttribute("data-path-state")).toBe("idle");

    pill.click();
    await flush();
    expect(infoCalls).toBe(1);
    expect(searchCalls).toBe(0);
    expect(opened).toEqual(["README.md"]);
    expect(pill.getAttribute("data-path-state")).toBe("found");

    // Single suffix match auto-opens after 404
    const singleOpened = [];
    const singleWrap = renderLazyPathPill({
      path: "install.md",
      files: {
        async info() {
          const err = new Error("404 not found");
          err.status = 404;
          throw err;
        },
        async search() {
          return [{ name: "install.md", path: "docs/install.md", kind: "file", size: 20 }];
        },
      },
      onOpen: (e) => singleOpened.push(e.path),
    });
    singleWrap.querySelector("[data-path-pill]").click();
    await flush();
    expect(singleOpened).toEqual(["docs/install.md"]);

    // Multiple suffix matches show popover and open selected entry
    const multiOpened = [];
    const multiWrap = renderLazyPathPill({
      path: "index.ts",
      files: {
        async info() {
          const err = new Error("not found");
          err.status = 404;
          throw err;
        },
        async search() {
          return [
            { name: "index.ts", path: "a/index.ts", kind: "file", size: 10 },
            { name: "index.ts", path: "b/index.ts", kind: "file", size: 12 },
          ];
        },
      },
      onOpen: (e) => multiOpened.push(e.path),
    });
    multiWrap.querySelector("[data-path-pill]").click();
    await flush();
    expect(multiWrap.querySelector("[data-path-popover]")).not.toBeNull();
    multiWrap.querySelector('[data-path-choice="b/index.ts"]').click();
    expect(multiOpened).toEqual(["b/index.ts"]);

    // Zero matches displays inline missing state without disabling retry
    let missAttempts = 0;
    const missWrap = renderLazyPathPill({
      path: "ghost.md",
      files: {
        async info() {
          missAttempts++;
          const err = new Error("not found");
          err.status = 404;
          throw err;
        },
        async search() {
          return [];
        },
      },
      onOpen: () => {},
    });
    const missPill = missWrap.querySelector("[data-path-pill]");
    missPill.click();
    await flush();
    expect(missPill.getAttribute("data-path-state")).toBe("missing");
    expect(missWrap.querySelector("[data-path-missing]")).not.toBeNull();
    expect(missPill.disabled).toBe(false);
    missPill.click();
    await flush();
    expect(missAttempts).toBe(2);

    // 401/403 fails closed without invoking search()
    for (const status of [401, 403]) {
      let searched = false;
      const deniedWrap = renderLazyPathPill({
        path: "secret.env",
        files: {
          async info() {
            const err = new Error(`HTTP ${status} forbidden`);
            err.status = status;
            throw err;
          },
          async search() {
            searched = true;
            return [{ name: "secret.env", path: "secret.env", kind: "file", size: 5 }];
          },
        },
        onOpen: () => {},
      });
      deniedWrap.querySelector("[data-path-pill]").click();
      await flush();
      expect(searched).toBe(false);
      expect(deniedWrap.querySelector("[data-path-pill]").getAttribute("data-path-state")).toBe("denied");
      expect(deniedWrap.querySelector("[role=alert]")).not.toBeNull();
    }
  });

  test("policy lock disclosure indicators disable switches and instructions edits", async () => {
    const promptCtx = {
      agentsFiles: [{ path: "AGENTS.md", source: "workingFolder" }],
      skills: [{ name: "review", description: "Review code", path: ".pi/skills/review/SKILL.md", source: "project" }],
      templates: [{ name: "fix", description: "Fix issue", path: ".pi/prompts/fix.md", source: "project" }],
      lockedSwitches: { workingFolder: true, project: true },
      lockReason: "Locked by config",
    };

    const agentsHost = document.createElement("div");
    renderAgentsFilesSettings(agentsHost, { context: promptCtx, onSave: () => { throw new Error("must not save"); } });
    const lockedAgentRow = agentsHost.querySelector('[data-agents-files-switch="workingFolder"]');
    expect(lockedAgentRow.getAttribute("data-policy-locked")).toBe("true");
    expect(lockedAgentRow.querySelector("[data-lock-indicator]")?.textContent).toBe("Locked by config");
    expect(lockedAgentRow.querySelector("input").disabled).toBe(true);

    const skillsHost = document.createElement("div");
    renderSkillsSettings(skillsHost, { context: promptCtx });
    expect(skillsHost.querySelector('[data-skills-switch="project"]').getAttribute("data-policy-locked")).toBe("true");
    expect(skillsHost.querySelector('[data-skills-switch="user"]').getAttribute("data-policy-locked")).toBeNull();

    const tmplHost = document.createElement("div");
    renderTemplatesSettings(tmplHost, { context: promptCtx, locked: true });
    expect(tmplHost.querySelectorAll("[data-policy-locked='true']").length).toBe(2);

    const instHost = document.createElement("div");
    let instSaves = 0;
    renderInstructionsSettings(instHost, {
      text: "Policy instructions",
      locked: true,
      lockReason: "Managed by policy",
      onSave: () => { instSaves++; },
    });
    expect(instHost.querySelector("[data-instructions-settings]").getAttribute("data-policy-locked")).toBe("true");
    expect(instHost.querySelector("[data-lock-indicator]")?.textContent).toBe("Managed by policy");
    instHost.querySelector("[data-instructions-text]").click();
    expect(instHost.querySelector("[data-instructions-editor]")).toBeNull();
    expect(instSaves).toBe(0);
  });

  test("instructions autosave cancels when undone and retry restores focus on failure", async () => {
    let calls = 0;
    let shouldFail = true;
    const host = document.createElement("div");
    renderInstructionsSettings(host, {
      text: "Initial",
      debounceMs: 15,
      onSave: async () => {
        calls++;
        if (shouldFail) throw new Error("Save refused");
      },
    });
    host.querySelector("[data-instructions-text]").click();
    const area = host.querySelector("[data-instructions-editor]");

    // Type then revert before debounce fires -> cancels save
    area.value = "Temp change";
    area.dispatchEvent(new Event("input"));
    area.value = "Initial";
    area.dispatchEvent(new Event("input"));
    await new Promise((r) => setTimeout(r, 35));
    expect(calls).toBe(0);

    // Real edit fails -> Retry button appears and restores focus on click
    area.value = "New text";
    area.dispatchEvent(new Event("input"));
    await new Promise((r) => setTimeout(r, 35));
    expect(calls).toBe(1);
    const retryBtn = host.querySelector("[data-instructions-retry]");
    expect(retryBtn.hidden).toBe(false);

    let focused = false;
    area.focus = () => { focused = true; };
    shouldFail = false;
    retryBtn.click();
    await flush();
    expect(focused).toBe(true);
    expect(calls).toBe(2);
    expect(retryBtn.hidden).toBe(true);
  });

  test("fetchWorkspacePromptSources and fetchPreferences match server contracts and fail closed on 401/403", async () => {
    const shell = {
      getState: () => ({ cwd: "/work/repo" }),
      async apiFetch(url) {
        if (url.startsWith("/api/workspace/prompt-sources")) {
          return {
            cwd: "/work/repo",
            agentsFiles: [{ name: "AGENTS.md", path: "AGENTS.md", source: "project", bytes: 42 }],
            skills: [{ name: "review", description: "Code review", path: ".pi/skills/review/SKILL.md", source: "project" }],
            templates: [{ name: "fix", description: "Fix bug", argumentHint: "<id>", path: ".pi/prompts/fix.md", source: "project" }],
            counts: { agentsFiles: 1, skills: 1, templates: 1 },
          };
        }
        if (url === "/api/preferences") {
          return {
            version: 1,
            theme: "dark",
            density: "compact",
            locale: "de",
            notifications: { desktop: true, sound: false, onComplete: true, onApproval: false, onError: true },
            updatedAt: "2026-12-20T00:00:00Z",
          };
        }
        throw new Error(`unexpected ${url}`);
      },
    };
    const ps = await fetchWorkspacePromptSources(shell);
    expect(ps.cwd).toBe("/work/repo");
    expect(ps.counts.agentsFiles).toBe(1);
    expect(ps.agentsFiles[0].bytes).toBe(42);
    expect(ps.templates[0].argumentHint).toBe("<id>");

    const prefs = await fetchPreferences(shell);
    expect(prefs.version).toBe(1);
    expect(prefs.theme).toBe("dark");
    expect(prefs.density).toBe("compact");
    expect(prefs.locale).toBe("de");
    expect(prefs.notifications.desktop).toBe(true);
    expect(prefs.notifications.onApproval).toBe(false);

    const authFailShell = {
      getState: () => ({ cwd: "/work/repo" }),
      async apiFetch() {
        const err = new Error("authentication required");
        err.status = 401;
        throw err;
      },
    };
    await expect(fetchWorkspacePromptSources(authFailShell)).rejects.toThrow("authentication required");
    await expect(fetchPreferences(authFailShell)).rejects.toThrow("authentication required");
  });

  test("strict URL validation and CSP inline-style hygiene", async () => {
    for (const bad of [
      "javascript:alert(1)",
      "vbscript:msgbox(1)",
      "data:text/html,<h1>x</h1>",
      "blob:javascript:alert(1)",
      "blob:data:text/html,x",
      "//evil.example/x",
      "/\\evil.example/x",
      "https://example.com/\nfoo",
      "/api/file\x00.txt",
    ]) {
      expect(isSafeMediaOrLinkUrl(bad, true)).toBe(false);
    }
    expect(isSafeMediaOrLinkUrl("https://example.com/a.png", false)).toBe(true);
    expect(isSafeMediaOrLinkUrl("http://127.0.0.1:8080/a", false)).toBe(true);
    expect(isSafeMediaOrLinkUrl("/api/workspace/file/download?path=a.txt", false)).toBe(true);
    expect(isSafeMediaOrLinkUrl("blob:https://local/uuid-1", false)).toBe(false);
    expect(isSafeMediaOrLinkUrl("blob:https://local/uuid-1", true)).toBe(true);

    const { readdirSync, readFileSync } = await import("node:fs");
    const { join } = await import("node:path");
    const dir = import.meta.dir;
    const inlineStyleNeedle = "sty" + "le=";
    for (const name of readdirSync(dir)) {
      if (!name.endsWith(".ts") && !name.endsWith(".css")) continue;
      const content = readFileSync(join(dir, name), "utf8");
      expect(content.includes(inlineStyleNeedle)).toBe(false);
    }
  });

  test("Wave 19C attach whole-sentence failures and embedded backslash URL guard", async () => {
    const { AttachSendError, whyAttachFailed } = await import("./attach.ts");
    const { isSafeMediaOrLinkUrl } = await import("./types.ts");
    const { filesMessages } = await import("./messages.ts");

    expect(filesMessages.more).toBe("Load more");
    expect(whyAttachFailed(new AttachSendError(0), "notes.md")).toBe(
      "notes.md couldn't be uploaded: connection lost."
    );
    expect(whyAttachFailed(new AttachSendError(403), "notes.md")).toBe(
      "notes.md couldn't be uploaded: you don't have permission on this machine."
    );
    expect(whyAttachFailed(new AttachSendError(502), "notes.md")).toBe(
      "notes.md couldn't be uploaded: the machine answered 502."
    );
    expect(isSafeMediaOrLinkUrl("https://example.com\\evil")).toBe(false);
    expect(isSafeMediaOrLinkUrl("/a\\b")).toBe(false);
    expect(isSafeMediaOrLinkUrl("\nhttps://example.com")).toBe(false);
    expect(isSafeMediaOrLinkUrl("https://example.com/ok")).toBe(true);
  });

  test("prompt settings web facet persists instructions & switches to /api/roam/prompt/settings and mentions surfaces errors", async () => {
    const { renderMentionsPanel } = await import("./mentions.ts");
    const { renderFolderMenu } = await import("./files_browser.ts");

    // 1. MentionsPanel disables expand when onExpand missing, and displays 401/500 errors
    const mHost1 = document.createElement("div");
    const d1 = renderMentionsPanel(mHost1, {});
    expect(mHost1.querySelector("[data-mentions-expand-btn]").disabled).toBe(true);
    d1();

    const mHost2 = document.createElement("div");
    const d2 = renderMentionsPanel(mHost2, {
      onLoad: async () => [],
      onExpand: async () => {
        const err = new Error("Server error");
        err.status = 500;
        throw err;
      },
    });
    mHost2.querySelector("[data-mentions-expand-btn]").click();
    await new Promise((r) => setTimeout(r, 15));
    expect(mHost2.querySelector("[data-mentions-error]").hidden).toBe(false);
    expect(mHost2.querySelector("[data-mentions-error]").textContent).toContain("Server error");
    d2();

    // 2. FolderMenu Refresh button triggers onRefresh
    let refreshed = "";
    const menuWrap = renderFolderMenu("src", "src", () => {}, (f) => { refreshed = f; });
    menuWrap.querySelector('[data-files-refresh="src"]').click();
    expect(refreshed).toBe("src");

    // 3. web.ts prompt suite persists switch & instructions mutations to /api/roam/prompt/settings
    const facetMod = await import("./web.ts");
    const facet = facetMod.default;
    const views = new Map();
    const puts = [];
    let failPut = false;
    const shell = {
      pluginAssetUrl: (pkg, asset) => `/plugins/${pkg}/assets/${asset}`,
      getState: () => ({ cwd: "/repo", instructions: "" }),
      setState: () => {},
      subscribe: () => () => {},
      apiFetch: async (path, opts) => {
        const method = opts?.method || "GET";
        if (path.startsWith("/api/p4/prompt/context")) {
          return { agentsFiles: [], skills: [], templates: [] };
        }
        if (path.startsWith("/api/roam/prompt/settings") && method === "GET") {
          return {
            ok: true,
            instructions: "Loaded rules",
            agentsFiles: { serverGlobal: true, machineGlobal: true, workingFolder: true },
            skills: { user: true, project: true },
            templates: { user: true, project: true },
          };
        }
        if (path === "/api/roam/prompt/settings" && method === "PUT") {
          if (failPut) throw new Error("Save refused");
          const body = JSON.parse(opts.body);
          puts.push(body);
          return { ok: true, ...body };
        }
        return {};
      },
    };
    const host = {
      shell,
      registerView: (spec) => { views.set(spec.id, spec); return () => {}; },
      registerCodingInspectorTab: () => () => {},
      registerComposerExt: () => () => {},
      registerPaletteAction: () => () => {},
      onDispose: () => {},
    };
    facet.setup(host);
    const promptHost = document.createElement("div");
    const dPrompt = views.get("prompt-settings").render(promptHost, { shell, state: shell.getState() });
    await new Promise((r) => setTimeout(r, 20));

    // Loaded instruction summary reflects server response
    expect(promptHost.querySelector("[data-instructions-text]").textContent).toBe("Loaded rules");

    // Toggle skills switch -> triggers PUT /api/roam/prompt/settings
    const userSwitch = promptHost.querySelector('[data-skills-switch="user"]').querySelector("input");
    userSwitch.checked = false;
    userSwitch.dispatchEvent(new Event("change"));
    await new Promise((r) => setTimeout(r, 15));
    expect(puts.some((p) => p.skills && p.skills.user === false)).toBe(true);

    // Fail closed on PUT error -> shows alert error in skills form
    failPut = true;
    const projSwitch = promptHost.querySelector('[data-skills-switch="project"]').querySelector("input");
    projSwitch.checked = false;
    projSwitch.dispatchEvent(new Event("change"));
    await new Promise((r) => setTimeout(r, 15));
    expect(promptHost.querySelector("[data-skills-settings]").querySelector('[role="alert"]').textContent).toContain("Save refused");

    dPrompt?.();
  });
});

describe("the path of the Files pane", () => {
  beforeEach(() => {
    createTestDOM();
  });

  const listings = {
    "/home/u/code": [["project", "directory"], ["notes.md", "file"]],
    "/home/u/code/project": [["apps", "directory"]],
    "/home/u/code/project/apps": [["web", "directory"], ["go.mod", "file"]],
    "/home/u/code/project/apps/web": [["src", "directory"], ["index.ts", "file"]],
    "/home/u/code/project/apps/web/src": [["a.ts", "file"]],
  };
  const cwd = "/home/u/code/project/apps/web";

  /** The server as `files_browser.go` answers: a listing's paths are relative to the `cwd` asked about. */
  function openPane(more = {}) {
    const asked = [];
    const opened = [];
    const shell = {
      getState: () => ({ cwd }),
      async apiFetch(url) {
        asked.push(url);
        const { pathname, searchParams: q } = new URL(url, "http://x");
        if (pathname === "/api/files/top") return { folder: cwd, top: "/home/u/code", home: "/home/u", ...more };
        const dir = q.get("dir");
        const at = listings[dir ? `${q.get("cwd")}/${dir}` : q.get("cwd")];
        if (pathname !== "/api/files/entries" || !at) throw new Error(`refused: ${url}`);
        return { entries: at.map(([name, kind]) => ({ name, kind, path: dir ? `${dir}/${name}` : name, size: 1 })) };
      },
    };
    const host = document.createElement("div");
    document.body.appendChild(host);
    const stop = renderFilesPane(host, {
      held: { kind: "ready", files: createShellFilesClient(shell, cwd) },
      path: ".",
      name: "web",
      start: ".",
      narrow: false,
      onOpenFile: (path) => opened.push(path),
    });
    const names = () => [...host.querySelectorAll("[data-files-entry]")].map((row) => row.getAttribute("data-files-entry"));
    const ancestors = () => [...host.querySelectorAll("[data-files-ancestor]")].map((item) => [item.textContent, item.getAttribute("data-files-ancestor")]);
    const here = () => host.querySelector("[data-files-crumbs]").querySelector('[aria-current="location"]').textContent;
    return { host, asked, opened, stop, names, ancestors, here };
  }

  test("is one line, led by the parent, with a menu of the folders above that open", async () => {
    const pane = openPane();
    await flush();
    expect(pane.here()).toBe("web");
    const crumbs = pane.host.querySelector("[data-files-crumbs]");
    expect(crumbs.getAttribute("aria-label")).toBe(cwd);
    expect([...crumbs.querySelectorAll("[data-files-crumb]")].map((b) => b.textContent)).toEqual(["apps"]);
    const trigger = crumbs.querySelector("[data-files-parents]");
    expect(trigger.getAttribute("aria-label")).toBe("Parent folders");
    expect(trigger.getAttribute("aria-expanded")).toBe("false");
    trigger.click();
    expect(trigger.getAttribute("aria-expanded")).toBe("true");
    // Nearest first, to the outermost folder the server opens: neither `~` nor `/`.
    expect(pane.ancestors()).toEqual([
      ["apps", "/home/u/code/project/apps"],
      ["project", "/home/u/code/project"],
      ["code", "/home/u/code"],
    ]);
    expect(crumbs.querySelector("[data-files-full-path]").textContent).toBe(cwd);
    pane.stop();
  });

  test("a folder above lists, its files open by their full path, and the way back is the chat's own folder", async () => {
    const pane = openPane();
    await flush();
    pane.host.querySelector('[data-files-ancestor="/home/u/code"]').click();
    await flush();
    expect(pane.here()).toBe("code");
    expect(pane.names()).toEqual(["project", "notes.md"]);
    expect(pane.host.querySelector("[data-files-crumb]")).toBeNull();
    pane.host.querySelector('[data-files-entry="notes.md"]').click();
    pane.host.querySelector('[data-files-working-folder]').click();
    await flush();
    expect(pane.here()).toBe("web");
    pane.host.querySelector('[data-files-crumb="/home/u/code/project/apps"]').click();
    await flush();
    // Down again through the tree: the same folder and the same files as from the start, named alike.
    pane.host.querySelector('[data-files-toggle="/home/u/code/project/apps/web"]').click();
    await flush();
    pane.host.querySelector('[data-files-entry="index.ts"]').click();
    expect(pane.opened).toEqual(["/home/u/code/notes.md", "index.ts"]);
    pane.stop();
  });

  test("below the home it reads ~, and a server that opens nothing above offers nothing above", async () => {
    const all = openPane({ top: "/" });
    await flush();
    expect(all.ancestors().map(([name]) => name)).toEqual(["apps", "project", "code", "~", "home", "/"]);
    all.stop();
    const none = openPane({ top: cwd });
    await flush();
    expect(none.ancestors()).toEqual([]);
    expect(none.host.querySelector("[data-files-crumb]")).toBeNull();
    expect(none.here()).toBe("web");
    none.host.querySelector('[data-files-toggle="src"]').click();
    none.stop();
  });

  test("a file above the chat's folder is read from its own folder", async () => {
    const asked = [];
    const files = createShellFilesClient({
      getState: () => ({ cwd }),
      apiFetch: async (url) => {
        asked.push(new URL(url, "http://x"));
        return { name: "x", path: "notes.md", kind: "file", content: "hi", children: [] };
      },
    });
    const at = "/home/u/code/notes.md";
    expect((await files.info(at)).path).toBe(at);
    await files.read(at);
    await files.page(at);
    asked.push(new URL(await files.downloadUrl(at), "http://x"));
    for (const { searchParams } of asked) expect([searchParams.get("cwd"), searchParams.get("path")]).toEqual(["/home/u/code", "notes.md"]);
    expect(asked).toHaveLength(4);
    asked.length = 0;
    await files.info(`${cwd}/src/a.ts`);
    expect([asked[0].searchParams.get("cwd"), asked[0].searchParams.get("path")]).toEqual([cwd, "src/a.ts"]);
  });

  test("its menu takes the arrow keys, and Escape and a press elsewhere close it", async () => {
    const heard = new Map();
    document.addEventListener = (type, fn) => heard.set(type, fn);
    document.removeEventListener = (type) => heard.delete(type);
    const pane = openPane();
    await flush();
    const trigger = pane.host.querySelector("[data-files-parents]");
    const items = [...pane.host.querySelectorAll("[data-files-ancestor]")];
    const key = (name) => {
      const ev = new Event("keydown", { bubbles: true });
      ev.key = name;
      document.activeElement.dispatchEvent(ev);
    };
    trigger.click();
    expect(document.activeElement === items[0]).toBe(true);
    key("ArrowDown");
    expect(document.activeElement === items[1]).toBe(true);
    key("ArrowUp");
    key("ArrowUp");
    expect(document.activeElement === items[2]).toBe(true);
    key("Escape");
    expect(trigger.getAttribute("aria-expanded")).toBe("false");
    expect(document.activeElement === trigger).toBe(true);
    trigger.click();
    heard.get("pointerdown")({ target: items[1] });
    expect(trigger.getAttribute("aria-expanded")).toBe("true");
    heard.get("pointerdown")({ target: document.body });
    expect(trigger.getAttribute("aria-expanded")).toBe("false");
    expect(heard.size).toBe(0);
    pane.stop();
  });
});
