// Workspace & Session Search panel.
// Debounced search across files (GET /api/workspace/search) and durable/active sessions
// (GET /api/durable/conversations + GET /api/coding/active-sessions).
// Pure-DOM <mark> snippet highlighting via textContent (zero HTML injection).
// Fail-closed on 401/403: clears stale results, disables controls, renders role="alert".

import type { CommandsSearchApi } from "./api_client.ts";
import { appendHighlightedText } from "./fuzzy.ts";
import { messages } from "./messages.ts";
import {
  btn,
  el,
  errorTextOf,
  isAuthRefusal,
  replaceAll,
  type ActiveSessionRow,
  type DurableConversationSummary,
  type ShellLike,
  type WorkspaceSearchMatch,
} from "./types.ts";

const MAX_QUERY_LEN = 200;
const DEBOUNCE_MS = 200;

export interface SearchPanelOptions {
  api: CommandsSearchApi;
  shell: ShellLike;
  debounceMs?: number;
}

export interface MergedSessionResult {
  readonly id: string;
  readonly title: string;
  readonly cwd: string;
  readonly status: string;
  readonly updatedAt: number;
}

export function mergeAndFilterSessions(
  query: string,
  durables: readonly DurableConversationSummary[],
  active: readonly ActiveSessionRow[],
): MergedSessionResult[] {
  const byId = new Map<string, MergedSessionResult>();
  for (const d of durables) {
    byId.set(d.id, {
      id: d.id,
      title: d.title || d.id,
      cwd: d.cwd || "",
      status: d.active ? "active" : d.archived ? "archived" : "idle",
      updatedAt: Number(d.updatedAt || d.createdAt || 0),
    });
  }
  for (const a of active) {
    const existing = byId.get(a.id);
    if (existing) {
      byId.set(a.id, {
        ...existing,
        title: a.title || existing.title,
        status: a.status || existing.status,
        updatedAt: Math.max(existing.updatedAt, Number(a.touchedAt || 0)),
      });
    } else {
      byId.set(a.id, {
        id: a.id,
        title: a.title || a.id,
        cwd: "",
        status: a.status || "active",
        updatedAt: Number(a.touchedAt || 0),
      });
    }
  }

  const q = query.trim().toLowerCase();
  const rows = [...byId.values()];
  const matched = q
    ? rows.filter(
        (r) =>
          r.title.toLowerCase().includes(q) ||
          r.cwd.toLowerCase().includes(q) ||
          r.id.toLowerCase().includes(q) ||
          r.status.toLowerCase().includes(q),
      )
    : rows;
  matched.sort((a, b) => b.updatedAt - a.updatedAt || a.title.localeCompare(b.title));
  return matched;
}

export function renderSearchPanel(container: HTMLElement, opts: SearchPanelOptions): () => void {
  const { api, shell, debounceMs = DEBOUNCE_MS } = opts;
  const root = el("div", "gcs-search");
  root.setAttribute("role", "region");
  root.setAttribute("aria-label", messages.searchTitle);

  const head = el("div", "gcs-head");
  head.appendChild(el("h3", "gcs-title", messages.searchTitle));
  root.appendChild(head);

  const controls = el("div", "gcs-search-bar");
  const input = el("input", "gcs-input");
  input.type = "search";
  input.placeholder = messages.searchPlaceholder;
  input.setAttribute("aria-label", messages.searchPlaceholder);
  input.setAttribute("autocomplete", "off");
  const searchBtn = btn("Search", "gcs-btn gcs-btn-primary", () => {
    cancelTimer();
    void executeSearch();
  });
  controls.append(input, searchBtn);

  const scopeRow = el("div", "gcs-tabs");
  const statusSlot = el("div", "gcs-status-slot");
  const resultsWrap = el("div", "gcs-search-results");

  root.append(controls, scopeRow, statusSlot, resultsWrap);
  replaceAll(container, root);

  let disposed = false;
  let denied = false;
  let loading = false;
  let scope: "all" | "files" | "sessions" = "all";
  let lastQuery = "";
  let fileMatches: WorkspaceSearchMatch[] = [];
  let sessionMatches: MergedSessionResult[] = [];
  let errorText = "";
  let timer: ReturnType<typeof setTimeout> | null = null;
  let seq = 0;
  let inFlight: AbortController | null = null;

  // Ends the search in flight and forgets what the last one found.
  const reset = () => {
    seq++;
    inFlight?.abort();
    inFlight = null;
    lastQuery = "";
    fileMatches = [];
    sessionMatches = [];
    errorText = "";
    loading = false;
  };

  const cancelTimer = () => {
    if (timer !== null) {
      clearTimeout(timer);
      timer = null;
    }
  };

  const setDeniedState = (err: unknown) => {
    denied = true;
    loading = false;
    fileMatches = [];
    sessionMatches = [];
    errorText = errorTextOf(err, messages.searchDeniedBanner);
  };

  // Built once: a replaced button would drop the keyboard focus.
  const scopeButtons = (
    [
      ["all", messages.searchScopeAll],
      ["files", messages.searchScopeFiles],
      ["sessions", messages.searchScopeSessions],
    ] as const
  ).map(([id, label]) => {
    const b = btn(label, "gcs-tab", () => {
      if (denied) return;
      scope = id;
      paint();
    });
    b.setAttribute("data-gcs-scope", id);
    return { id, b };
  });
  replaceAll(scopeRow, ...scopeButtons.map(({ b }) => b));

  const paintScopes = () => {
    for (const { id, b } of scopeButtons) {
      b.classList.toggle("gcs-tab-active", scope === id);
      b.disabled = denied;
    }
  };

  const paintResults = () => {
    if (denied) {
      replaceAll(resultsWrap, el("p", "gcs-muted", messages.searchDeniedBanner));
      return;
    }
    if (loading) {
      replaceAll(resultsWrap, el("p", "gcs-muted", messages.searchLoading));
      return;
    }
    if (!lastQuery) {
      replaceAll(resultsWrap, el("p", "gcs-muted", messages.searchIdle));
      return;
    }

    const showFiles = scope === "all" || scope === "files";
    const showSessions = scope === "all" || scope === "sessions";
    const visibleFiles = showFiles ? fileMatches : [];
    const visibleSessions = showSessions ? sessionMatches : [];

    if (visibleFiles.length === 0 && visibleSessions.length === 0) {
      replaceAll(resultsWrap, el("p", "gcs-muted", messages.searchEmpty));
      return;
    }

    const nodes: HTMLElement[] = [];

    if (visibleSessions.length > 0) {
      nodes.push(el("div", "gcs-group-header", messages.searchSessionsHeading(visibleSessions.length)));
      for (const s of visibleSessions) {
        const row = el("button", "gcs-result-row");
        row.type = "button";
        row.setAttribute("data-gcs-result-kind", "session");
        row.setAttribute("data-gcs-session-id", s.id);

        const main = el("div", "gcs-result-main");
        const titleEl = el("div", "gcs-result-title");
        appendHighlightedText(titleEl, s.title, lastQuery, "literal");
        main.appendChild(titleEl);
        if (s.cwd) {
          const sub = el("div", "gcs-result-snippet");
          appendHighlightedText(sub, s.cwd, lastQuery, "literal");
          main.appendChild(sub);
        }
        const badge = el("span", "gcs-badge", s.status);
        row.append(main, badge);
        row.addEventListener("click", () => {
          if (denied) return;
          if (shell.selectDurableConversation) {
            void shell.selectDurableConversation(s.id);
          } else {
            shell.setState?.({ activeDurableId: s.id });
          }
        });
        nodes.push(row);
      }
    }

    if (visibleFiles.length > 0) {
      nodes.push(el("div", "gcs-group-header", messages.searchFilesHeading(visibleFiles.length)));
      for (const m of visibleFiles) {
        const row = el("button", "gcs-result-row");
        row.type = "button";
        row.setAttribute("data-gcs-result-kind", "file");
        row.setAttribute("data-gcs-file-path", m.path);

        const main = el("div", "gcs-result-main");
        const headerLine = el("div", "gcs-result-title");
        appendHighlightedText(headerLine, m.path, lastQuery, "literal");
        if (m.line > 0) {
          headerLine.appendChild(el("span", "gcs-line-num", `:${m.line}`));
        }
        main.appendChild(headerLine);
        if (m.text) {
          const snippet = el("div", "gcs-result-snippet");
          appendHighlightedText(snippet, m.text, lastQuery, "literal");
          main.appendChild(snippet);
        }
        const openTag = el("span", "gcs-badge", messages.searchOpenFile);
        row.append(main, openTag);
        row.addEventListener("click", () => {
          if (denied) return;
          shell.setState?.({
            selectedFile: m.path,
            selectedFileLine: m.line > 0 ? m.line : undefined,
          });
        });
        nodes.push(row);
      }
    }

    replaceAll(resultsWrap, ...nodes);
  };

  const paint = () => {
    input.disabled = denied;
    searchBtn.disabled = denied;
    paintScopes();
    if (errorText) {
      const alert = el("div", "gcs-alert", errorText);
      alert.setAttribute("role", "alert");
      if (!denied) {
        const retry = btn(messages.searchRetry, "gcs-btn gcs-btn-ghost", () => {
          void executeSearch();
        });
        alert.appendChild(retry);
      }
      replaceAll(statusSlot, alert);
    } else {
      replaceAll(statusSlot);
    }
    paintResults();
  };

  const executeSearch = async () => {
    if (denied) return;
    const query = input.value.trim();
    reset();
    if (!query) {
      paint();
      return;
    }
    if (query.length > MAX_QUERY_LEN) {
      errorText = messages.searchTooLong(MAX_QUERY_LEN);
      paint();
      return;
    }

    const mySeq = seq;
    const { signal } = (inFlight = new AbortController());
    lastQuery = query;
    loading = true;
    paint();

    const cwd = String(shell.getState?.()?.cwd || "").trim() || undefined;
    try {
      const [wsRes, durableRows, activeRows] = await Promise.all([
        api.searchWorkspace(query, { cwd, limit: 50, signal }),
        api.listDurableConversations(signal),
        api.listActiveSessions(40, signal),
      ]);
      if (disposed || mySeq !== seq) return;
      fileMatches = [...wsRes.matches];
      sessionMatches = mergeAndFilterSessions(query, durableRows, activeRows);
      loading = false;
      errorText = "";
      paint();
    } catch (err) {
      if (disposed || mySeq !== seq) return;
      if (isAuthRefusal(err)) {
        setDeniedState(err);
      } else {
        loading = false;
        fileMatches = [];
        sessionMatches = [];
        errorText = errorTextOf(err, "Search unavailable.");
      }
      paint();
    }
  };

  const onInput = () => {
    if (denied) return;
    cancelTimer();
    if (debounceMs <= 0) {
      void executeSearch();
      return;
    }
    timer = setTimeout(() => {
      timer = null;
      void executeSearch();
    }, debounceMs);
  };

  const onKeyDown = (ev: Event) => {
    const kev = ev as KeyboardEvent;
    if (kev.key === "Enter") {
      kev.preventDefault();
      cancelTimer();
      void executeSearch();
    } else if (kev.key === "Escape") {
      kev.preventDefault();
      cancelTimer();
      input.value = "";
      reset();
      paint();
    }
  };

  input.addEventListener("input", onInput);
  input.addEventListener("keydown", onKeyDown);
  paint();

  return () => {
    disposed = true;
    cancelTimer();
    inFlight?.abort();
    input.removeEventListener("input", onInput);
    input.removeEventListener("keydown", onKeyDown);
  };
}
