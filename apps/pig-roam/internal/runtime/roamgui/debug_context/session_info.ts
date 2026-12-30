// Session Info / Debug Inspector panel for @pig-roam/gui-debug-context.
// Displays live runtime summary (active runs, Chord workers, CPU/memory/disk/system resources),
// active/recent runs list, and filterable server logs tail with manual refresh.

import type { DebugContextApi } from "./api_client.ts";
import {
  btn,
  el,
  errorTextOf,
  formatBytes,
  formatDurationMs,
  isAuthRefusal,
  replaceAll,
  type PanelHandle,
  type RunInfo,
  type ServerLogEntry,
  type SystemResources,
  type WorkerStatus,
} from "./types.ts";

const LIST_FORMAT = new Intl.ListFormat("en", { type: "conjunction" });
const NUMBER_FORMAT = new Intl.NumberFormat("en");

/** Whole-message trace prompt-change summary matching upstream Wave 19C debug/trace-section.tsx. */
export function formatPromptChange(
  set: readonly string[],
  removed: readonly string[],
  toolsAdded: number,
  toolsRemoved: number,
): string {
  const parts = [
    set.length > 0 ? `set ${LIST_FORMAT.format(set)}` : undefined,
    removed.length > 0 ? `removed ${LIST_FORMAT.format(removed)}` : undefined,
    toolsAdded > 0 ? `${NUMBER_FORMAT.format(toolsAdded)} ${toolsAdded === 1 ? "tool" : "tools"} added` : undefined,
    toolsRemoved > 0
      ? `${NUMBER_FORMAT.format(toolsRemoved)} ${toolsRemoved === 1 ? "tool" : "tools"} removed`
      : undefined,
  ].filter((part): part is string => part !== undefined);
  return parts.length === 0 ? "Prompt changed" : `Prompt changed: ${parts.join("; ")}`;
}

/** Whole-message task wait summary matching upstream Wave 19C debug/tasks-section.tsx. */
export function formatWaitingOn(tasks: readonly string[]): string {
  return `Waiting on ${LIST_FORMAT.format(tasks)}`;
}

export interface LogFilterOptions {
  readonly level?: string;
  readonly query?: string;
}

/** Pure filter helper for server log entries by level and case-insensitive substring query. */
export function filterLogs(logs: readonly ServerLogEntry[], opts: LogFilterOptions = {}): ServerLogEntry[] {
  const level = (opts.level || "").trim().toLowerCase();
  const query = (opts.query || "").trim().toLowerCase();
  return logs.filter((entry) => {
    if (level && level !== "all" && (entry.level || "").trim().toLowerCase() !== level) {
      return false;
    }
    if (query) {
      const hay = `${entry.level || ""} ${entry.source || ""} ${entry.message || ""}`.toLowerCase();
      if (!hay.includes(query)) return false;
    }
    return true;
  });
}

function metricCard(label: string, value: string, sub?: string, attr?: string): HTMLElement {
  const card = el("div", "gdc-metric", attr ? { [attr]: "" } : undefined);
  card.append(el("span", "gdc-metric-label", undefined, label));
  card.append(el("span", "gdc-metric-value", undefined, value));
  if (sub) card.append(el("span", "gdc-metric-sub", undefined, sub));
  return card;
}

function levelBadgeClass(level: string): string {
  const lower = (level || "").toLowerCase();
  if (lower === "error") return "gdc-badge gdc-badge-err";
  if (lower === "warn" || lower === "warning") return "gdc-badge gdc-badge-warn";
  return "gdc-badge";
}

function runStatusBadgeClass(status: string): string {
  const lower = (status || "").toLowerCase();
  if (lower === "running") return "gdc-badge gdc-badge-ok";
  if (lower === "failed") return "gdc-badge gdc-badge-err";
  if (lower === "cancelled") return "gdc-badge gdc-badge-warn";
  return "gdc-badge";
}

export function createSessionInfoPanel(api: DebugContextApi): PanelHandle {
  const root = el("div", "gdc-panel", { "data-gdc-panel": "session-info" });

  // State
  let runs: readonly RunInfo[] = [];
  let activeRunsCount = 0;
  let workers: WorkerStatus | null = null;
  let resources: SystemResources | null = null;
  let logs: readonly ServerLogEntry[] = [];
  let levelFilter = "all";
  let textFilter = "";
  let logLimit = 200;
  let denied = false;
  let alertText = "";
  let loading = false;
  let requestSeq = 0;
  let disposed = false;

  // Header
  const head = el("div", "gdc-head");
  const titleWrap = el("div", "gdc-badge-row");
  titleWrap.append(el("h3", "gdc-title", undefined, "Session info"));
  const statusBadge = el("span", "gdc-badge", { "data-gdc-session-status": "" }, "Idle");
  titleWrap.append(statusBadge);
  const refreshBtn = btn("Refresh", "gdc-btn", () => {
    void refresh();
  }, { "data-gdc-refresh": "session-info" });
  head.append(titleWrap, refreshBtn);

  const alertBox = el("p", "gdc-alert", { role: "alert", "data-gdc-alert": "session-info" });
  alertBox.hidden = true;

  // Summary metrics section
  const summarySection = el("section", "gdc-section", { "data-gdc-summary": "" });
  const summaryTitle = el("h4", "gdc-subtitle", undefined, "Runtime Summary");
  const metricsGrid = el("div", "gdc-metrics-grid", { "data-gdc-metrics": "" });
  summarySection.append(summaryTitle, metricsGrid);

  // Active & Recent Runs section
  const runsSection = el("section", "gdc-section", { "data-gdc-runs-section": "" });
  const runsTitle = el("h4", "gdc-subtitle", undefined, "Runs");
  const runsList = el("ul", "gdc-row-list", { "data-gdc-runs-list": "" });
  const runsEmpty = el("p", "gdc-muted", { "data-gdc-runs-empty": "" }, "No active or recent runs.");
  runsSection.append(runsTitle, runsList, runsEmpty);

  // Logs tail section
  const logsSection = el("section", "gdc-section", { "data-gdc-logs-section": "" });
  const logsHead = el("div", "gdc-head");
  logsHead.append(el("h4", "gdc-subtitle", undefined, "Server Logs"));
  const logCountLabel = el("span", "gdc-muted", { "data-gdc-log-count": "" }, "0 shown");
  logsHead.append(logCountLabel);

  const controls = el("div", "gdc-controls");
  const levelSelect = el("select", "gdc-select", {
    "aria-label": "Filter logs by level",
    "data-gdc-log-level": "",
  });
  for (const [val, label] of [
    ["all", "All levels"],
    ["info", "Info"],
    ["warn", "Warn"],
    ["error", "Error"],
  ] as const) {
    const opt = el("option", "", undefined, label);
    opt.value = val;
    levelSelect.appendChild(opt);
  }
  levelSelect.value = levelFilter;

  const searchInput = el("input", "gdc-input", {
    type: "search",
    placeholder: "Filter logs by source or message…",
    "aria-label": "Filter logs by text",
    "data-gdc-log-search": "",
  });

  const limitSelect = el("select", "gdc-select", {
    "aria-label": "Log tail limit",
    "data-gdc-log-limit": "",
  });
  for (const n of [50, 100, 200, 500]) {
    const opt = el("option", "", undefined, `${n} lines`);
    opt.value = String(n);
    limitSelect.appendChild(opt);
  }
  limitSelect.value = String(logLimit);

  controls.append(levelSelect, searchInput, limitSelect);

  const logsList = el("ul", "gdc-log-list", { "data-gdc-logs-list": "" });
  const logsEmpty = el("p", "gdc-muted", { "data-gdc-logs-empty": "" }, "No log entries match the current filter.");
  logsSection.append(logsHead, controls, logsList, logsEmpty);

  root.append(head, alertBox, summarySection, runsSection, logsSection);

  const syncControlsDisabled = () => {
    const locked = denied;
    levelSelect.disabled = locked;
    searchInput.disabled = locked;
    limitSelect.disabled = locked;
    refreshBtn.disabled = locked || loading;
  };

  const paintSummary = () => {
    if (denied || (!resources && !workers && runs.length === 0)) {
      replaceAll(
        metricsGrid,
        metricCard("Active Runs", "—"),
        metricCard("Workers", "—"),
        metricCard("CPU / Arch", "—"),
        metricCard("Memory", "—"),
      );
      return;
    }

    const cards: HTMLElement[] = [
      metricCard(
        "Active Runs",
        String(resources ? resources.activeRuns : activeRunsCount),
        `${runs.length} total tracked`,
        "data-gdc-metric-runs",
      ),
      metricCard(
        "Workers",
        workers ? (workers.enabled ? `${workers.activeWorkers} active` : "Disabled") : "—",
        workers
          ? `Idle ${formatDurationMs(workers.idleMs)}${workers.kinds.length ? ` · ${workers.kinds.join(", ")}` : ""}`
          : undefined,
        "data-gdc-metric-workers",
      ),
    ];

    if (resources) {
      cards.push(
        metricCard(
          "CPU / Runtime",
          `${resources.numCPU} CPU`,
          `${resources.goos}/${resources.goarch} · ${resources.goroutines} goroutines`,
          "data-gdc-metric-cpu",
        ),
        metricCard(
          "Memory",
          formatBytes(resources.memAllocBytes),
          `Sys ${formatBytes(resources.memSysBytes)}`,
          "data-gdc-metric-mem",
        ),
        metricCard(
          "Terminals",
          String(resources.activeTerminals),
          `Uptime ${formatDurationMs(resources.uptimeMs)}`,
          "data-gdc-metric-terminals",
        ),
      );
      if (typeof resources.diskFreeBytes === "number" && typeof resources.diskTotalBytes === "number") {
        cards.push(
          metricCard(
            "Disk Free",
            formatBytes(resources.diskFreeBytes),
            `of ${formatBytes(resources.diskTotalBytes)}`,
            "data-gdc-metric-disk",
          ),
        );
      }
    }
    replaceAll(metricsGrid, ...cards);
  };

  const paintRuns = () => {
    if (denied || runs.length === 0) {
      replaceAll(runsList);
      runsEmpty.hidden = false;
      runsEmpty.textContent = denied ? "Runs unavailable while access is denied." : "No active or recent runs.";
      return;
    }
    runsEmpty.hidden = true;
    const nodes = runs.map((run) => {
      const li = el("li", "gdc-list-item", { "data-gdc-run-row": run.id });
      const top = el("div", "gdc-row");
      top.append(
        el("span", "", undefined, run.label || run.id),
        el("span", runStatusBadgeClass(run.status), undefined, run.backgrounded ? `${run.status} (bg)` : run.status),
      );
      const metaParts = [run.harness, run.id];
      if (run.cwd) metaParts.push(run.cwd);
      const meta = el("span", "gdc-muted gdc-mono", undefined, metaParts.filter(Boolean).join(" · "));
      li.append(top, meta);
      return li;
    });
    replaceAll(runsList, ...nodes);
  };

  const paintLogs = () => {
    if (denied) {
      replaceAll(logsList);
      logCountLabel.textContent = "0 shown";
      logsEmpty.hidden = false;
      logsEmpty.textContent = "Logs unavailable while access is denied.";
      return;
    }
    const visible = filterLogs(logs, { level: levelFilter, query: textFilter });
    logCountLabel.textContent = `${visible.length} of ${logs.length} shown`;
    if (visible.length === 0) {
      replaceAll(logsList);
      logsEmpty.hidden = false;
      logsEmpty.textContent = logs.length === 0 ? "No server log entries yet." : "No log entries match the current filter.";
      return;
    }
    logsEmpty.hidden = true;
    const nodes = visible.map((entry) => {
      const li = el("li", "gdc-log-row", { "data-gdc-log-row": String(entry.id) });
      const top = el("div", "gdc-row");
      const left = el("div", "gdc-badge-row");
      left.append(
        el("span", levelBadgeClass(entry.level), undefined, (entry.level || "info").toUpperCase()),
        el("span", "gdc-muted gdc-mono", undefined, entry.source || "server"),
      );
      top.append(left, el("span", "gdc-muted gdc-mono", undefined, entry.timestamp || ""));
      li.append(top, el("span", "gdc-log-msg", undefined, entry.message || ""));
      return li;
    });
    replaceAll(logsList, ...nodes);
  };

  const paint = () => {
    alertBox.textContent = alertText;
    alertBox.hidden = !alertText;
    statusBadge.textContent = denied ? "Denied" : loading ? "Loading…" : `${activeRunsCount} running`;
    statusBadge.className = denied
      ? "gdc-badge gdc-badge-err"
      : activeRunsCount > 0
        ? "gdc-badge gdc-badge-ok"
        : "gdc-badge";
    syncControlsDisabled();
    paintSummary();
    paintRuns();
    paintLogs();
  };

  const clearState = () => {
    runs = [];
    activeRunsCount = 0;
    workers = null;
    resources = null;
    logs = [];
  };

  const onLevelChange = () => {
    levelFilter = levelSelect.value || "all";
    paintLogs();
    if (!denied) void refresh();
  };

  const onSearchInput = () => {
    textFilter = searchInput.value || "";
    paintLogs();
  };

  const onLimitChange = () => {
    const parsed = Number(limitSelect.value);
    logLimit = Number.isFinite(parsed) && parsed > 0 ? parsed : 200;
    if (!denied) void refresh();
  };

  levelSelect.addEventListener("change", onLevelChange);
  searchInput.addEventListener("input", onSearchInput);
  limitSelect.addEventListener("change", onLimitChange);

  const refresh = async (): Promise<void> => {
    if (disposed) return;
    const seq = ++requestSeq;
    loading = true;
    syncControlsDisabled();

    try {
      const [runsRes, workersRes, sysRes, logsRes] = await Promise.all([
        api.fetchRuns(),
        api.fetchWorkers(),
        api.fetchSystemResources(),
        api.fetchLogs({ limit: logLimit, level: levelFilter }),
      ]);
      if (disposed || seq !== requestSeq) return;
      denied = false;
      alertText = "";
      runs = runsRes.runs;
      activeRunsCount = runsRes.activeCount;
      workers = workersRes;
      resources = sysRes;
      logs = logsRes.logs;
    } catch (err) {
      if (disposed || seq !== requestSeq) return;
      if (isAuthRefusal(err)) {
        denied = true;
        clearState();
        alertText = errorTextOf(err, "Access denied to PiG Roam session diagnostics.");
      } else {
        alertText = errorTextOf(err, "Failed to load PiG Roam session diagnostics.");
      }
    } finally {
      if (!disposed && seq === requestSeq) {
        loading = false;
        paint();
      }
    }
  };

  paint();
  void refresh();

  return {
    element: root,
    refresh,
    dispose() {
      disposed = true;
      requestSeq += 1;
      levelSelect.removeEventListener("change", onLevelChange);
      searchInput.removeEventListener("input", onSearchInput);
      limitSelect.removeEventListener("change", onLimitChange);
    },
  };
}

export function renderSessionInfoPanel(container: HTMLElement, api: DebugContextApi): () => void {
  const handle = createSessionInfoPanel(api);
  replaceAll(container, handle.element);
  return () => handle.dispose();
}
