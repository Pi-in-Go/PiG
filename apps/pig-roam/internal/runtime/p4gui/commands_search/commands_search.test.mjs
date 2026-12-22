import { beforeEach, describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { createCommandsSearchApi } from "./api_client.ts";
import { buildPaletteEntries, renderCommandPalette } from "./command_palette.ts";
import { appendHighlightedText, fuzzyMatch, literalMatchRanges, splitHighlightSegments } from "./fuzzy.ts";
import {
  comboFromKeyboardEvent,
  createGlobalPaletteKeyHandler,
  createKeybindingStore,
  DEFAULT_KEYBINDINGS,
  detectConflicts,
  eventMatchesCombo,
  normalizeKeyCombo,
  resolveKeybindings,
} from "./keybindings.ts";
import { renderKeysEditor } from "./keys_editor.ts";
import { mergeAndFilterSessions, renderSearchPanel } from "./search_panel.ts";
import { ensureStylesheet, isAuthRefusal, safeUrl } from "./types.ts";

function flush() {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

function httpErr(status, message) {
  const err = new Error(message);
  err.status = status;
  return err;
}

describe("URL guards, stylesheet injection, and CSP/slot invariants", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("safeUrl blocks /\\evil.com, //evil.com, javascript:, vbscript:, data:, file:, and control chars", () => {
    expect(safeUrl("https://example.com/ok")).toBe("https://example.com/ok");
    expect(safeUrl("http://localhost:8080/api")).toBe("http://localhost:8080/api");
    expect(safeUrl("/plugins/pkg/styles.css", true)).toBe("/plugins/pkg/styles.css");
    expect(safeUrl("/plugins/pkg/styles.css", false)).toBeUndefined();

    const bad = [
      "/\\evil.com/x.css",
      "//evil.com/x.css",
      "\\\\evil.com\\x.css",
      "javascript:alert(1)",
      "JAVASCRIPT:alert(1)",
      "vbscript:msgbox(1)",
      "data:text/html,<script>alert(1)</script>",
      "file:///etc/passwd",
      "https://example.com/\nfoo",
      "/plugins/\r\nstyles.css",
      "",
    ];
    for (const u of bad) {
      expect(safeUrl(u, true)).toBeUndefined();
      expect(safeUrl(u, false)).toBeUndefined();
    }
  });

  test("ensureStylesheet deduplicates and blocks unsafe hrefs including /\\evil.com", () => {
    const shell = createMockShell();
    ensureStylesheet(shell);
    ensureStylesheet(shell);
    const links = document.head.querySelectorAll("link");
    expect(links.length).toBe(1);
    expect(links[0].getAttribute("data-pig-roam-plugin-css")).toBe("@pig-roam/gui-commands-search");
    expect(links[0].href).toBe("/plugins/@pig-roam/gui-commands-search/assets/styles.css");

    for (const badHref of [
      "/\\evil.com/styles.css",
      "//evil.com/styles.css",
      "javascript:alert(1)",
      "vbscript:alert(1)",
      "data:text/css,body{}",
      "/plugins/\nstyles.css",
    ]) {
      createTestDOM();
      ensureStylesheet(createMockShell({ pluginAssetUrl: () => badHref }));
      expect(document.head.querySelectorAll("link").length).toBe(0);
    }
  });

  test("isAuthRefusal detects 401 and 403", () => {
    expect(isAuthRefusal(httpErr(401, "unauthorized"))).toBe(true);
    expect(isAuthRefusal(httpErr(403, "forbidden"))).toBe(true);
    expect(isAuthRefusal(new Error("Owner only"))).toBe(true);
    expect(isAuthRefusal(httpErr(500, "boom"))).toBe(false);
  });

  test("web.ts registers only inspector views (65-67), inspector tab gui-commands-search, and 3-arg registerShortcutHelp", () => {
    const src = readFileSync(join(import.meta.dir, "web.ts"), "utf8");
    const slotMatches = [...src.matchAll(/slot:\s*"([^"]+)"/g)].map((m) => m[1]);
    expect(slotMatches.length).toBe(3);
    for (const s of slotMatches) {
      expect(s).toBe("inspector");
    }
    for (const bad of ["layout", "chrome", "home", "sidebar", "transcript", "composer", "main", "settings"]) {
      expect(src.includes(`slot: "${bad}"`)).toBe(false);
    }
    const orderMatches = [...src.matchAll(/order:\s*(\d+)/g)].map((m) => Number(m[1]));
    for (const o of orderMatches) {
      expect(o).toBeGreaterThanOrEqual(65);
      expect(o).toBeLessThanOrEqual(67);
    }
    expect(src).toContain(`id: "gui-commands-palette"`);
    expect(src).toContain(`id: "gui-commands-keys"`);
    expect(src).toContain(`id: "gui-search-panel"`);
    expect(src).toContain(`host.registerShortcutHelp("Commands", "Mod+K", "Open command menu")`);
  });

  test("Mod+K global handler prevents default and stops propagation before window fallback handler", () => {
    createTestDOM();
    const store = createKeybindingStore();
    let opened = 0;
    let closed = 0;
    let open = false;
    const handler = createGlobalPaletteKeyHandler({
      store,
      isOpen: () => open,
      onOpen: () => {
        opened += 1;
        open = true;
      },
      onClose: () => {
        closed += 1;
        open = false;
      },
    });

    const kev = new KeyboardEvent("keydown", { key: "k", metaKey: true, bubbles: true, cancelable: true });
    let stoppedImmediate = false;
    kev.stopImmediatePropagation = () => {
      stoppedImmediate = true;
    };
    handler(kev);

    expect(opened).toBe(1);
    expect(kev.defaultPrevented).toBe(true);
    expect(kev.propagationStopped).toBe(true);
    expect(stoppedImmediate).toBe(true);

    const esc = new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true });
    handler(esc);
    expect(closed).toBe(1);
    expect(esc.defaultPrevented).toBe(true);
    expect(esc.propagationStopped).toBe(true);

    const webSrc = readFileSync(join(import.meta.dir, "web.ts"), "utf8");
    expect(webSrc).toContain("pig-roam-cmdk-overlay");
    expect(webSrc).toContain("createGlobalPaletteKeyHandler");
  });

  test("source files contain zero forbidden HTML/eval sinks or inline style attributes", () => {
    const forbidden = ["innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function", "styl" + "e="];
    const files = ["types.ts", "messages.ts", "api_client.ts", "fuzzy.ts", "keybindings.ts", "command_palette.ts", "keys_editor.ts", "search_panel.ts", "web.ts", "styles.css"];
    for (const name of files) {
      const text = readFileSync(join(import.meta.dir, name), "utf8");
      for (const bad of forbidden) {
        expect(text.includes(bad)).toBe(false);
      }
    }
  });
});

describe("fuzzy matching and XSS-safe <mark> highlighting", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("fuzzyMatch prioritizes prefix/substring matches and rejects non-matching queries", () => {
    const prefix = fuzzyMatch("cmd", "Command Menu");
    const sub = fuzzyMatch("mnu", "Command Menu");
    expect(prefix).not.toBeNull();
    expect(sub).not.toBeNull();
    expect(prefix.score).toBeGreaterThan(sub.score);
    expect(fuzzyMatch("xyz", "Command Menu")).toBeNull();
  });

  test("appendHighlightedText renders XSS payloads safely via textContent and <mark> spans", () => {
    const el = document.createElement("div");
    const payload = '<img src=x onerror=alert(1)> hello <script>evil()</script> world';
    appendHighlightedText(el, payload, "hello", "literal");

    // Zero injected img/script elements.
    expect(el.querySelectorAll("img").length).toBe(0);
    expect(el.querySelectorAll("script").length).toBe(0);
    // Exact highlight mark created for matched term.
    const marks = el.querySelectorAll("mark");
    expect(marks.length).toBe(1);
    expect(marks[0].textContent).toBe("hello");
    // Full original text preserved verbatim as textContent.
    expect(el.textContent).toBe(payload);
  });

  test("splitHighlightSegments merges overlapping literal ranges", () => {
    const ranges = literalMatchRanges("ab bc", "abcde");
    const segs = splitHighlightSegments("abcde", ranges);
    expect(segs).toEqual([
      { text: "abc", match: true },
      { text: "de", match: false },
    ]);
  });
});

describe("command palette fuzzy filter and keyboard navigation", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("filters actions & sessions, shows group headers and keycaps, supports ArrowDown/ArrowUp/Enter/Escape", async () => {
    const ran = [];
    const selectedSessions = [];
    let closed = false;
    const actions = [
      { id: "commands.keys", label: "Open keyboard shortcuts", category: "Commands", keywords: "keys", run: () => ran.push("keys") },
      { id: "search.open", label: "Search workspace", category: "Search", keywords: "find", run: () => ran.push("search") },
    ];
    const sessions = [
      { id: "conv-1", title: "Alpha build fix", cwd: "/repo/a", entryCount: 4, createdAt: 1, updatedAt: 2, active: true },
    ];
    const shell = createMockShell({
      getPaletteActions: () => actions,
      async selectDurableConversation(id) {
        selectedSessions.push(id);
      },
      async apiFetch(path) {
        if (path === "/api/durable/conversations") return { conversations: sessions, count: 1 };
        return {};
      },
    });
    const store = createKeybindingStore();
    const api = createCommandsSearchApi(shell);
    const host = document.createElement("div");

    const dispose = renderCommandPalette(host, {
      api,
      shell,
      store,
      mode: "overlay",
      onClose: () => {
        closed = true;
      },
    });
    await flush();

    // Group headers present for Commands, Search, and Recent Sessions.
    const groups = host.querySelectorAll(".gcs-group-header").map((g) => g.textContent);
    expect(groups).toContain("Commands");
    expect(groups).toContain("Search");
    expect(groups).toContain("Recent Sessions");

    // Shortcut keycaps rendered for default bindings.
    const kbds = host.querySelectorAll("kbd").map((k) => k.textContent);
    expect(kbds).toContain("Mod");

    const input = host.querySelector("input");
    const itemsBefore = host.querySelectorAll("[data-gcs-item-index]");
    expect(itemsBefore.length).toBe(3);

    // ArrowDown moves selection from 0 -> 1, ArrowUp wraps back to 0.
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", cancelable: true }));
    expect(host.querySelectorAll("[data-gcs-item-index]")[1].getAttribute("aria-selected")).toBe("true");
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowUp", cancelable: true }));
    expect(host.querySelectorAll("[data-gcs-item-index]")[0].getAttribute("aria-selected")).toBe("true");

    // Filter to session and press Enter -> opens durable conversation.
    input.value = "alpha";
    input.dispatchEvent(new Event("input"));
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", cancelable: true }));
    await flush();
    expect(selectedSessions).toEqual(["conv-1"]);

    // Escape closes overlay.
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }));
    expect(closed).toBe(true);

    // Pure buildPaletteEntries test: commands win ties over sessions.
    const tied = buildPaletteEntries(
      "alpha",
      [{ id: "a", label: "alpha", category: "Commands", run: () => {} }],
      [{ id: "s1", title: "alpha", entryCount: 1, createdAt: 1, updatedAt: 1, active: false }],
      store,
      shell,
    );
    expect(tied[0].kind).toBe("command");

    dispose();
  });

  test("command palette fails closed on 401/403 from /api/durable/conversations", async () => {
    const shell = createMockShell({
      getPaletteActions: () => [{ id: "x", label: "Action X", run: () => {} }],
      async apiFetch() {
        throw httpErr(401, "unauthorized");
      },
    });
    const store = createKeybindingStore();
    const host = document.createElement("div");
    const dispose = renderCommandPalette(host, { api: createCommandsSearchApi(shell), shell, store });
    await flush();

    expect(store.isDenied()).toBe(true);
    expect(host.querySelector("input").disabled).toBe(true);
    expect(host.querySelectorAll("[data-gcs-item-index]").length).toBe(0);
    const alert = host.querySelector('[role="alert"]');
    expect(alert).not.toBeNull();
    expect(alert.textContent).toContain("401");
    dispose();
  });
});

describe("keybindings editor, conflict detection, and persistence", () => {
  beforeEach(() => {
    createTestDOM();
    const mem = new Map();
    globalThis.localStorage = {
      getItem: (k) => (mem.has(k) ? mem.get(k) : null),
      setItem: (k, v) => {
        mem.set(k, String(v));
      },
      removeItem: (k) => {
        mem.delete(k);
      },
      clear: () => {
        mem.clear();
      },
    };
  });

  test("normalizes combos, matches keyboard events, and detects conflicts", () => {
    expect(normalizeKeyCombo("shift+mod+k")).toBe("Mod+Shift+K");
    expect(normalizeKeyCombo("ctrl+alt+p")).toBe("Ctrl+Alt+P");
    expect(normalizeKeyCombo("f5")).toBe("F5");
    expect(normalizeKeyCombo("a")).toBe(""); // plain char rejected
    expect(comboFromKeyboardEvent({ key: "k", metaKey: true, shiftKey: true })).toBe("Mod+Shift+K");
    expect(eventMatchesCombo({ key: "k", ctrlKey: true }, "Mod+K")).toBe(true);

    const resolved = resolveKeybindings(DEFAULT_KEYBINDINGS, {
      "search.open": "Mod+K", // collides with commands.open
    });
    const conflicts = detectConflicts(resolved);
    expect(conflicts.length).toBe(1);
    expect(conflicts[0].normalizedKey).toBe("Mod+K");
    expect(conflicts[0].actionIds).toContain("commands.open");
    expect(conflicts[0].actionIds).toContain("search.open");
  });

  test("rebind capture UI detects conflict, saves to browser storage with auth check, and resets to default", async () => {
    const calls = [];
    const shell = createMockShell({
      async apiFetch(path, opts) {
        calls.push({ path, method: opts?.method || "GET", body: opts?.body ? JSON.parse(opts.body) : undefined });
        if (path === "/api/prefs") return { desktop: false };
        if (path === "/api/preferences") return { version: 1, theme: "dark" };
        return {};
      },
    });
    const store = createKeybindingStore();
    const host = document.createElement("div");
    const dispose = renderKeysEditor(host, { api: createCommandsSearchApi(shell), shell, store });
    await flush();

    // Start recording search.open and bind it to Mod+K (conflicts with commands.open).
    const rebindBtn = host.querySelector('[data-gcs-rebind="search.open"]');
    rebindBtn.click();
    const capture = host.querySelector('[data-gcs-recording="search.open"]');
    expect(capture).not.toBeNull();
    capture.dispatchEvent(new KeyboardEvent("keydown", { key: "k", metaKey: true, cancelable: true }));

    // Conflict banner should appear immediately.
    const banner = host.querySelector("[data-gcs-conflict-count]");
    expect(banner).not.toBeNull();
    expect(banner.getAttribute("data-gcs-conflict-count")).toBe("1");
    expect(host.querySelector('[data-gcs-conflict-for="search.open"]').textContent).toContain("Open command menu");

    // Save persists locally after auth check without sending unsupported PUT /api/prefs keybindings.
    host.querySelector('[data-gcs-action="save-keys"]').click();
    await flush();
    expect(calls.some((c) => c.path === "/api/prefs" && c.method === "PUT")).toBe(false);
    expect(store.getKeyFor("search.open")).toBe("Mod+K");
    // Survives re-initializing store from localStorage.
    const reloaded = createKeybindingStore();
    expect(reloaded.getKeyFor("search.open")).toBe("Mod+K");

    // Reset single action clears override & conflict.
    host.querySelector('[data-gcs-reset="search.open"]').click();
    expect(host.querySelector("[data-gcs-conflict-count]")).toBeNull();

    // Save reset state.
    host.querySelector('[data-gcs-action="save-keys"]').click();
    await flush();
    expect(createKeybindingStore().getOverrides()["search.open"]).toBeUndefined();

    dispose();
  });

  test("keybindings editor fails closed on 403, clears stale bindings, disables controls, and renders role=alert", async () => {
    globalThis.localStorage.setItem("pig-roam.commands.keybindings.v1", JSON.stringify({ "search.open": "Mod+J" }));
    const store = createKeybindingStore();
    let deny = false;
    const shell = createMockShell({
      async apiFetch(path) {
        if (deny) throw httpErr(403, "forbidden");
        if (path === "/api/prefs") return { desktop: false };
        if (path === "/api/preferences") return { version: 1 };
        return {};
      },
    });
    const host = document.createElement("div");
    const dispose = renderKeysEditor(host, { api: createCommandsSearchApi(shell), shell, store });
    await flush();
    expect(store.getKeyFor("search.open")).toBe("Mod+J");

    // Now trigger 403 on save.
    deny = true;
    host.querySelector('[data-gcs-action="save-keys"]').click();
    await flush();

    expect(store.isDenied()).toBe(true);
    expect(store.getOverrides()).toEqual({});
    expect(host.querySelector('[data-gcs-action="save-keys"]').disabled).toBe(true);
    expect(host.querySelector('[data-gcs-action="reset-all-keys"]').disabled).toBe(true);
    expect(host.querySelector("input").disabled).toBe(true);
    const alert = host.querySelector('[role="alert"]');
    expect(alert).not.toBeNull();
    expect(alert.textContent).toContain("403");
    dispose();
  });
});

describe("workspace & session search panel", () => {
  beforeEach(() => {
    createTestDOM();
  });

  test("queries /api/workspace/search, /api/durable/conversations, /api/coding/active-sessions, renders XSS-safe <mark>, and opens session/file", async () => {
    const openedSessions = [];
    const seenUrls = [];
    const xssLine = 'const bad = "<img src=x onerror=alert(1)> needle";';
    const shell = createMockShell({
      async selectDurableConversation(id) {
        openedSessions.push(id);
      },
      async apiFetch(path) {
        seenUrls.push(path);
        if (path.startsWith("/api/workspace/search")) {
          return {
            cwd: "/workspace/demo",
            query: "needle",
            matches: [{ path: "src/app.ts", line: 12, text: xssLine }],
          };
        }
        if (path === "/api/durable/conversations") {
          return {
            conversations: [
              { id: "d-1", title: "Find needle in parser", cwd: "/workspace/demo", entryCount: 3, createdAt: 1, updatedAt: 10, active: true },
            ],
          };
        }
        if (path.startsWith("/api/coding/active-sessions")) {
          return {
            rows: [{ id: "d-1", title: "Find needle in parser", status: "working", touchedAt: 20 }],
          };
        }
        return {};
      },
    });
    const host = document.createElement("div");
    const dispose = renderSearchPanel(host, { api: createCommandsSearchApi(shell), shell, debounceMs: 0 });
    const input = host.querySelector("input");
    input.value = "needle";
    input.dispatchEvent(new Event("input"));
    await flush();

    expect(seenUrls.some((u) => u.startsWith("/api/workspace/search?q=needle"))).toBe(true);
    expect(seenUrls).toContain("/api/durable/conversations");
    expect(seenUrls.some((u) => u.startsWith("/api/coding/active-sessions"))).toBe(true);

    // XSS payload must NOT create an img element, and <mark> highlights only "needle".
    expect(host.querySelectorAll("img").length).toBe(0);
    const marks = host.querySelectorAll("mark").map((m) => m.textContent.toLowerCase());
    expect(marks.length).toBeGreaterThanOrEqual(2);
    expect(marks.every((t) => t === "needle")).toBe(true);

    // Clicking session opens durable conversation.
    host.querySelector('[data-gcs-result-kind="session"]').click();
    expect(openedSessions).toEqual(["d-1"]);

    // Clicking file updates shell state.
    host.querySelector('[data-gcs-result-kind="file"]').click();
    expect(shell.getState().selectedFile).toBe("src/app.ts");
    expect(shell.getState().selectedFileLine).toBe(12);

    // Scope filter isolates files.
    host.querySelector('[data-gcs-scope="files"]').click();
    expect(host.querySelectorAll('[data-gcs-result-kind="session"]').length).toBe(0);
    expect(host.querySelectorAll('[data-gcs-result-kind="file"]').length).toBe(1);

    dispose();
  });

  test("search panel fails closed on 401/403, clears stale results, disables controls, and renders role=alert", async () => {
    let fail = false;
    const shell = createMockShell({
      async apiFetch(path) {
        if (fail) throw httpErr(403, "owner only");
        if (path.startsWith("/api/workspace/search")) {
          return { cwd: "/w", query: "hi", matches: [{ path: "a.ts", line: 1, text: "hi" }] };
        }
        if (path === "/api/durable/conversations") return { conversations: [] };
        if (path.startsWith("/api/coding/active-sessions")) return { rows: [] };
        return {};
      },
    });
    const host = document.createElement("div");
    const dispose = renderSearchPanel(host, { api: createCommandsSearchApi(shell), shell, debounceMs: 0 });
    const input = host.querySelector("input");
    input.value = "hi";
    input.dispatchEvent(new Event("input"));
    await flush();
    expect(host.querySelectorAll('[data-gcs-result-kind="file"]').length).toBe(1);

    fail = true;
    input.value = "secret";
    input.dispatchEvent(new Event("input"));
    await flush();

    expect(host.querySelectorAll('[data-gcs-result-kind="file"]').length).toBe(0);
    expect(input.disabled).toBe(true);
    const alert = host.querySelector('[role="alert"]');
    expect(alert).not.toBeNull();
    expect(alert.textContent).toContain("403");
    dispose();
  });

  test("mergeAndFilterSessions deduplicates durable and active session rows", () => {
    const merged = mergeAndFilterSessions(
      "alpha",
      [{ id: "s1", title: "Alpha task", cwd: "/w", entryCount: 1, createdAt: 1, updatedAt: 5, active: false }],
      [
        { id: "s1", title: "Alpha task", status: "working", touchedAt: 10 },
        { id: "s2", title: "Beta task", status: "unread", touchedAt: 9 },
      ],
    );
    expect(merged.length).toBe(1);
    expect(merged[0].id).toBe("s1");
    expect(merged[0].status).toBe("working");
    expect(merged[0].updatedAt).toBe(10);
  });
});
