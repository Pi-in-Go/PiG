// Port of apps/p4/plugins/chrome/plugins-page.tsx
// Owner Plugins page wired to /api/control/plugins and /api/plugins/apply,
// with state ordering, detail sheet, discovery problems, last apply view,
// and complete apply + restart confirmation/polling/error-recovery state machine.

import { type AddPluginOptions, createAddPluginHelper } from "./add-plugin.ts";
import {
  type ApplyRecordInfo,
  type ChipState,
  type ControlPluginsSnapshot,
  type HostFailureInfo,
  type PageErrorInfo,
  type PluginRowInfo,
  type Translator,
  el,
  formatCount,
  makeTranslator,
} from "./types.ts";

export type ComputedPluginState =
  | { kind: "failed"; changedSince: boolean }
  | { kind: "needs_install" }
  | { kind: "changed" }
  | { kind: "loaded" };

export type PluginsPhase =
  | { readonly kind: "idle" }
  | { readonly kind: "applying" }
  | { readonly kind: "apply_error"; readonly message: string; readonly details?: readonly string[] }
  | { readonly kind: "restart_confirm" }
  | { readonly kind: "restarting"; readonly sinceMarksKey: string; readonly attempts: number }
  | { readonly kind: "restart_error"; readonly message: string }
  | { readonly kind: "refresh_error"; readonly message: string };

const STATE_ORDER: Record<ComputedPluginState["kind"], number> = {
  failed: 0,
  needs_install: 1,
  changed: 2,
  loaded: 3,
};

function pluginIdOf(row: PluginRowInfo): string {
  return row.plugin || row.name || "";
}

/** The page's own parts, whose package names say which sources they hold and not what a person sees. */
const PAGE_PARTS: Record<string, string> = {
  "gui-agent-to-agent": "Agent to agent",
  "gui-auth-providers": "Providers and sign-ins",
  "gui-chrome-shell": "Window and menus",
  "gui-coding": "Coding page",
  "gui-commands-search": "Commands and search",
  "gui-debug-context": "Context and debugging",
  "gui-docs-canvas": "Docs and canvas",
  "gui-files-prompt": "Files and prompt",
  "gui-mcp-ssh-backup": "MCP, SSH and backup",
  "gui-onboarding": "Onboarding",
  "gui-ports-addr": "Ports and public address",
  "gui-sessions-notes-tools": "Sessions, notes and tools",
  "gui-subagents-ops": "Agents and machines",
  "gui-terminals-ui": "Terminals",
  "gui-things": "Things page",
  "gui-transcript": "Chat page",
  "gui-vcs-git": "Git changes",
  "export-md": "Export Markdown",
};

export function inWords(raw: string): string {
  const seg = raw.split("/").filter(Boolean).pop() ?? raw;
  if (Object.hasOwn(PAGE_PARTS, seg)) return PAGE_PARTS[seg]!;
  const words = seg.replaceAll("-", " ");
  return words ? words.charAt(0).toUpperCase() + words.slice(1) : raw;
}

function baseMarksKey(snapshot: ControlPluginsSnapshot): string {
  const base = snapshot.marks?.base ?? [];
  return JSON.stringify([...base].sort());
}

export function computeChipState(snapshot: ControlPluginsSnapshot): ChipState {
  const failures = snapshot.failures ?? [];
  const hasFailure = failures.some((hf) => (hf.failed ?? []).length > 0);
  if (hasFailure) return { kind: "failed" };
  const base = snapshot.marks?.base ?? [];
  if (base.length > 0) return { kind: "restart" };
  const changed = new Set<string>([
    ...(snapshot.marks?.dirty ?? []),
    ...(snapshot.marks?.install ?? []),
  ]);
  if (changed.size > 0) return { kind: "changed", count: changed.size };
  return { kind: "none" };
}

function pluginStateOf(id: string, snapshot: ControlPluginsSnapshot, failingSet: Set<string>): ComputedPluginState {
  const dirty = new Set(snapshot.marks?.dirty ?? []);
  const install = new Set(snapshot.marks?.install ?? []);
  if (failingSet.has(id)) return { kind: "failed", changedSince: dirty.has(id) };
  if (install.has(id)) return { kind: "needs_install" };
  if (dirty.has(id)) return { kind: "changed" };
  return { kind: "loaded" };
}

function stateLabel(state: ComputedPluginState, t: Translator): string {
  if (state.kind === "failed") return state.changedSince ? t("stateFailedChanged") : t("stateFailed");
  if (state.kind === "needs_install") return t("stateInstall");
  if (state.kind === "changed") return t("stateChanged");
  return t("stateRunning");
}

function failureLinesFor(id: string, failures: HostFailureInfo[]): Array<{ host: string; lines: string[] }> {
  const out: Array<{ host: string; lines: string[] }> = [];
  for (const hf of failures) {
    for (const f of hf.failed ?? []) {
      if (f.plugin === id) {
        const hostName = hf.host.kind === "session" ? `session:${hf.host.session ?? ""}` : hf.host.kind;
        out.push({ host: hostName, lines: f.lines ?? [] });
      }
    }
  }
  return out;
}

function pageErrorsFor(id: string, pageErrors: PageErrorInfo[] | undefined, row: PluginRowInfo): number {
  let count = 0;
  if (typeof row.errorCount === "number" && row.errorCount > 0) count += row.errorCount;
  if (typeof row.pageErrors === "number" && row.pageErrors > 0) count += row.pageErrors;
  for (const pe of pageErrors ?? []) {
    if (pe.plugin === id) count += typeof pe.count === "number" && pe.count > 0 ? pe.count : 1;
  }
  return count;
}

/** Heading label for a host's failure lines (Wave 19C plugin-view.tsx). */
export function failsOnHostLabel(host: string, t: Translator): string {
  if (host === "server") return t("failsOnServer");
  if (host === "web" || host === "page") return t("failsOnPage");
  if (host.startsWith("session")) return t("failsOnSession");
  return `Fails on ${host}`;
}

/** Restart reason summary naming the first changed base file and count of others (Wave 19C plugins-page.tsx). */
export function restartWhyText(files: readonly string[], t: Translator): string {
  const [first] = files;
  if (!first) return t("restartPolicyWhy");
  const short = first.split("/").slice(-2).join("/");
  const more = files.length - 1;
  return more === 0
    ? `Restart needed: ${short} changed`
    : `Restart needed: ${short} and ${more === 1 ? "1 other file" : `${more} other files`} changed`;
}

function originGroupOf(row: PluginRowInfo): "yours" | "builtin" {
  const origin = String(row.origin || "").toLowerCase();
  if (origin === "builtin" || origin === "built-in" || origin === "bundled" || origin === "core") return "builtin";
  if (origin === "yours" || origin === "installed" || origin === "local" || origin === "user") return "yours";
  const id = pluginIdOf(row);
  if (id.startsWith("@pig-roam/")) return "builtin";
  return "yours";
}

export interface PendingChangeItem {
  id: string;
  title: string;
  why: string;
}

export function buildChangePreview(
  snapshot: ControlPluginsSnapshot,
  t: Translator
): PendingChangeItem[] {
  const out: PendingChangeItem[] = [];
  const failing = new Set<string>();
  for (const hf of snapshot.failures ?? []) {
    for (const f of hf.failed ?? []) failing.add(f.plugin);
  }
  const dirty = new Set(snapshot.marks?.dirty ?? []);
  const install = new Set(snapshot.marks?.install ?? []);
  const ids = new Set<string>([...dirty, ...install]);
  for (const id of ids) {
    const reasons: string[] = [];
    if (failing.has(id) && dirty.has(id)) reasons.push(t("whyFailedChanged"));
    else if (dirty.has(id)) reasons.push(t("whyFiles"));
    if (install.has(id)) reasons.push(t("whyInstall"));
    out.push({ id, title: inWords(id), why: reasons.join(" · ") });
  }
  for (const baseFile of snapshot.marks?.base ?? []) {
    out.push({ id: `base:${baseFile}`, title: baseFile, why: t("whyRestart") });
  }
  return out;
}

export interface PluginsApplyResponse {
  ok?: boolean;
  error?: string;
  errors?: string[];
  reloadedPlugins?: string[];
  dirtyPlugins?: string[];
  steps?: string[];
}

export interface PluginsPageShellLike {
  apiFetch?: <T = unknown>(path: string, opts?: RequestInit) => Promise<T>;
  applyPlugins?: () => Promise<unknown>;
  reloadServer?: () => Promise<unknown>;
}

export interface PluginsPageOptions {
  shell?: PluginsPageShellLike;
  snapshot?: ControlPluginsSnapshot;
  titled?: "host" | "self";
  sheetHost?: HTMLElement;
  t?: Translator;
  pollIntervalMs?: number;
  maxPollAttempts?: number;
  addPlugin?: AddPluginOptions;
  onApply?: () => Promise<unknown> | unknown;
  onRestart?: () => Promise<void> | void;
  onPhaseChange?: (phase: PluginsPhase) => void;
}

export interface PluginsPageHandle {
  element: HTMLElement;
  update(snapshot: ControlPluginsSnapshot): void;
  refresh(): Promise<void>;
  getPhase(): PluginsPhase;
  dispose(): void;
}

export function createPluginsSettingRow(opts: {
  chip: ChipState;
  t?: Translator;
  onOpen: () => void;
}): HTMLElement {
  const t = opts.t ?? makeTranslator("en");
  const row = el("button", {
    className: "pg-cs-row",
    attrs: { type: "button", "data-chrome-plugins-row": "" },
  });
  row.appendChild(el("span", { text: t("plugins") }));
  if (opts.chip.kind !== "none") {
    const label =
      opts.chip.kind === "failed"
        ? t("applyFailedShort")
        : opts.chip.kind === "restart"
          ? t("restartShort")
          : formatCount(opts.chip.count ?? 0, "1 change", `${opts.chip.count ?? 0} changes`);
    row.appendChild(el("span", { className: `pg-cs-state-badge pg-cs-state-${opts.chip.kind}`, text: label }));
  }
  row.addEventListener("click", opts.onOpen);
  return row;
}

export function createPluginsPage(opts: PluginsPageOptions = {}): PluginsPageHandle {
  const t = opts.t ?? makeTranslator("en");
  const pollIntervalMs = opts.pollIntervalMs ?? 500;
  const maxPollAttempts = opts.maxPollAttempts ?? 20;

  let snapshot: ControlPluginsSnapshot = opts.snapshot ?? { owner: true, plugins: [], marks: {}, failures: [], problems: [] };
  let phase: PluginsPhase = { kind: "idle" };
  let pollTimer: ReturnType<typeof setTimeout> | null = null;
  let disposed = false;

  const root = el("section", {
    className: "pg-cs-plugins-page",
    attrs: { "data-chrome-plugins": "", "data-plugins-phase": phase.kind },
  });
  const addPluginHandle = createAddPluginHelper({
    t,
    ...(opts.addPlugin ?? {}),
    onInstalled: () => {
      opts.addPlugin?.onInstalled?.();
      void refreshInternal();
    },
  });

  function setPhase(next: PluginsPhase) {
    phase = next;
    root.setAttribute("data-plugins-phase", next.kind);
    opts.onPhaseChange?.(next);
  }

  function clearPollTimer() {
    if (pollTimer !== null) {
      clearTimeout(pollTimer);
      pollTimer = null;
    }
  }

  function openSheet(title: string, content: HTMLElement, dataAttr?: Record<string, string>, onDismiss?: () => void) {
    const host = opts.sheetHost ?? (typeof document !== "undefined" ? document.body : null);
    if (!host) return null;
    const backdrop = el("div", {
      className: "pg-cs-sheet-backdrop",
      attrs: { role: "dialog", "aria-modal": "true", "aria-label": title, ...(dataAttr ?? {}) },
    });
    const panel = el("div", { className: "pg-cs-sheet-panel" });
    const head = el("div", { className: "pg-cs-sheet-head" });
    head.appendChild(el("h3", { className: "pg-cs-sheet-title", text: title }));
    const closeBtn = el("button", {
      className: "pg-cs-icon-btn",
      text: "✕",
      attrs: { type: "button", "aria-label": t("close"), "data-sheet-close": "" },
    });
    const origin = document.activeElement as HTMLElement | null;
    const close = () => {
      backdrop.remove();
      origin?.focus({ preventScroll: true });
      onDismiss?.();
    };
    closeBtn.addEventListener("click", close);
    backdrop.addEventListener("click", (ev) => {
      if (ev.target === backdrop) close();
    });
    backdrop.addEventListener("keydown", (ev) => {
      if ((ev as KeyboardEvent).key === "Escape") close();
    });
    head.appendChild(closeBtn);
    panel.appendChild(head);
    panel.appendChild(content);
    backdrop.appendChild(panel);
    host.appendChild(backdrop);
    closeBtn.focus({ preventScroll: true });
    return { close, element: backdrop };
  }

  function showPluginSheet(row: PluginRowInfo, state: ComputedPluginState) {
    const id = pluginIdOf(row);
    const body = el("div", { className: "pg-cs-sheet-group", attrs: { "data-chrome-plugin-sheet": id } });
    const meta = el("div", { className: "pg-cs-row-list" });
    const stRow = el("div", { className: "pg-cs-row" });
    stRow.appendChild(el("span", { text: t("pluginState") }));
    stRow.appendChild(el("span", { className: `pg-cs-state-badge pg-cs-state-${state.kind}`, text: stateLabel(state, t) }));
    meta.appendChild(stRow);

    if (row.facets && row.facets.length > 0) {
      const fRow = el("div", { className: "pg-cs-row" });
      fRow.appendChild(el("span", { text: t("pluginRuns") }));
      fRow.appendChild(el("span", { text: row.facets.join(", ") }));
      meta.appendChild(fRow);
    }
    body.appendChild(meta);

    if (row.root) {
      body.appendChild(el("div", { className: "pg-cs-sheet-label", text: t("pluginFolder") }));
      body.appendChild(el("pre", { className: "pg-cs-lines", text: `${row.root}/${id}` }));
    }
    for (const f of failureLinesFor(id, snapshot.failures ?? [])) {
      body.appendChild(el("div", { className: "pg-cs-sheet-label", text: `Fails on ${f.host}` }));
      body.appendChild(el("pre", { className: "pg-cs-lines", text: f.lines.join("\n") }));
    }
    const peMatches = (snapshot.pageErrors ?? []).filter((e) => e.plugin === id);
    if (peMatches.length > 0) {
      body.appendChild(el("div", { className: "pg-cs-sheet-label", text: "Runtime page errors" }));
      for (const pe of peMatches) {
        const text = pe.lines?.length ? pe.lines.join("\n") : pe.message || "Error";
        body.appendChild(el("pre", { className: "pg-cs-lines", text }));
      }
    }
    openSheet(inWords(id), body);
  }

  function showWhatChangedSheet(preview: PendingChangeItem[]) {
    const body = el("div", {
      className: "pg-cs-sheet-group",
      attrs: { "data-chrome-plugins-changes-sheet": "" },
    });
    const list = el("div", { className: "pg-cs-row-list" });
    for (const item of preview) {
      const row = el("div", {
        className: "pg-cs-row",
        attrs: { "data-chrome-plugins-change": item.id },
      });
      const left = el("div", { className: "pg-cs-sheet-group" });
      left.appendChild(el("span", { text: item.title }));
      if (item.why) left.appendChild(el("span", { className: "pg-cs-plugins-status", text: item.why }));
      row.appendChild(left);
      list.appendChild(row);
    }
    body.appendChild(list);
    openSheet(t("whatChanged"), body);
  }

  function showLastApplySheet(record: ApplyRecordInfo) {
    const body = el("div", {
      className: "pg-cs-sheet-group",
      attrs: { "data-chrome-plugins-last-apply-sheet": String(record.seq) },
    });
    for (const step of record.steps ?? []) {
      body.appendChild(el("div", { className: "pg-cs-sheet-label", text: step.name }));
      for (const h of step.hosts ?? []) {
        body.appendChild(el("div", { text: `${h.host} · ${h.kind}` }));
        if (h.lines && h.lines.length > 0) {
          body.appendChild(el("pre", { className: "pg-cs-lines", text: h.lines.join("\n") }));
        }
      }
    }
    if (record.stopped) {
      body.appendChild(el("div", { className: "pg-cs-sheet-label", text: `Stopped at ${record.stopped.step}` }));
      body.appendChild(el("pre", { className: "pg-cs-lines", text: record.stopped.lines.join("\n") }));
    }
    if (record.comparison?.kind === "not_compared") {
      body.appendChild(el("div", { className: "pg-cs-sheet-label", text: t("notCompared") }));
      const lines = (record.comparison.failed ?? []).map((f) => `${f.base}: ${f.error}`);
      if (lines.length > 0) body.appendChild(el("pre", { className: "pg-cs-lines", text: lines.join("\n") }));
    }
    if (record.restartNeeded && record.restartNeeded.length > 0) {
      body.appendChild(el("div", { className: "pg-cs-sheet-label", text: t("restartNeeded") }));
      body.appendChild(el("pre", { className: "pg-cs-lines", text: record.restartNeeded.join("\n") }));
    }
    openSheet(`Last apply #${record.seq}`, body);
  }

  async function pollUntilRestarted(sinceMarksKey: string, initialAttempt = 1) {
    if (disposed) return;
    if (!opts.shell?.apiFetch) {
      setPhase({ kind: "idle" });
      render();
      return;
    }

    let attempt = initialAttempt;
    const step = async () => {
      if (disposed || phase.kind !== "restarting") return;
      try {
        const next = await opts.shell!.apiFetch!<ControlPluginsSnapshot>("/api/control/plugins");
        if (disposed) return;
        if (next && typeof next === "object") {
          snapshot = next;
          const nextKey = baseMarksKey(next);
          if ((next.marks?.base ?? []).length === 0 || nextKey !== sinceMarksKey || attempt >= 2) {
            clearPollTimer();
            setPhase({ kind: "idle" });
            render();
            return;
          }
        }
      } catch {
        // Server may still be restarting; retry until maxPollAttempts.
      }

      if (attempt >= maxPollAttempts) {
        clearPollTimer();
        setPhase({ kind: "restart_error", message: "Server did not come back in time. Check status and retry." });
        render();
        return;
      }

      attempt += 1;
      setPhase({ kind: "restarting", sinceMarksKey, attempts: attempt });
      render();
      pollTimer = setTimeout(() => {
        void step();
      }, pollIntervalMs);
    };

    pollTimer = setTimeout(() => {
      void step();
    }, pollIntervalMs);
  }

  async function runRestart(sinceMarksKey: string) {
    clearPollTimer();
    setPhase({ kind: "restarting", sinceMarksKey, attempts: 1 });
    render();
    try {
      if (opts.onRestart) await opts.onRestart();
      else if (opts.shell?.reloadServer) await opts.shell.reloadServer();
      else if (opts.shell?.apiFetch) await opts.shell.apiFetch("/api/runtime/stop", { method: "POST" });
      await pollUntilRestarted(sinceMarksKey, 1);
    } catch (err) {
      clearPollTimer();
      setPhase({
        kind: "restart_error",
        message: err instanceof Error ? err.message : "Restart failed.",
      });
      render();
    }
  }

  function showRestartConfirm() {
    if (phase.kind === "restarting") return;
    const sinceMarksKey = baseMarksKey(snapshot);
    setPhase({ kind: "restart_confirm" });
    render();

    const body = el("div", { className: "pg-cs-sheet-group", attrs: { "data-chrome-plugins-restart-confirm": "" } });
    body.appendChild(el("p", { text: t("restartWhat") }));
    const actions = el("div", { className: "pg-cs-prefs" });
    const cancelBtn = el("button", {
      className: "pg-cs-icon-btn",
      text: t("cancel"),
      attrs: { type: "button", "data-restart-confirm-cancel": "" },
    });
    const confirmBtn = el("button", {
      className: "pg-cs-icon-btn pg-cs-btn-primary",
      text: t("restart"),
      attrs: { type: "button", "data-restart-confirm-go": "" },
    });
    let sheetRef: { close: () => void; element: HTMLElement } | null = null;
    let confirmed = false;

    cancelBtn.addEventListener("click", () => {
      sheetRef?.close();
    });
    confirmBtn.addEventListener("click", () => {
      confirmed = true;
      sheetRef?.close();
      void runRestart(sinceMarksKey);
    });
    actions.appendChild(cancelBtn);
    actions.appendChild(confirmBtn);
    body.appendChild(actions);

    sheetRef = openSheet(
      t("restartAsk"),
      body,
      { "data-restart-confirm-sheet": "" },
      () => {
        if (!confirmed && phase.kind === "restart_confirm") {
          setPhase({ kind: "idle" });
          render();
        }
      }
    );
  }

  async function runApply() {
    if (phase.kind === "applying" || phase.kind === "restarting") return;
    setPhase({ kind: "applying" });
    render();
    try {
      let result: unknown;
      if (opts.onApply) result = await opts.onApply();
      else if (opts.shell?.applyPlugins) result = await opts.shell.applyPlugins();
      else if (opts.shell?.apiFetch) result = await opts.shell.apiFetch("/api/plugins/apply", { method: "POST" });

      // Detect structured failure responses from /api/plugins/apply ({ ok: false, error, errors }).
      if (result && typeof result === "object") {
        const res = result as PluginsApplyResponse;
        if (res.ok === false) {
          const details = Array.isArray(res.errors) ? res.errors.filter(Boolean) : undefined;
          const msg = res.error || details?.[0] || t("applyFailed");
          setPhase({ kind: "apply_error", message: msg, details });
          render();
          return;
        }
      }
      const refreshed = await refreshInternal();
      if (refreshed) setPhase({ kind: "idle" });
      render();
    } catch (err) {
      setPhase({
        kind: "apply_error",
        message: err instanceof Error ? err.message : t("applyFailed"),
      });
      render();
    }
  }

  async function refreshInternal(): Promise<boolean> {
    if (!opts.shell?.apiFetch) return true;
    try {
      const next = await opts.shell.apiFetch<ControlPluginsSnapshot>("/api/control/plugins");
      if (disposed) return false;
      if (next && typeof next === "object") {
        snapshot = next;
        if (phase.kind === "refresh_error") setPhase({ kind: "idle" });
        render();
      }
      return true;
    } catch (err) {
      if (disposed) return false;
      setPhase({
        kind: "refresh_error",
        message: err instanceof Error ? err.message : "Could not refresh plugin status.",
      });
      render();
      return false;
    }
  }

  function render() {
    const nodes: HTMLElement[] = [];
    if (snapshot.owner === false) {
      root.replaceChildren();
      return;
    }
    const failures = snapshot.failures ?? [];
    const failingSet = new Set<string>();
    for (const hf of failures) {
      for (const f of hf.failed ?? []) failingSet.add(f.plugin);
    }
    const listed = (snapshot.plugins ?? [])
      .map((row) => {
        const id = pluginIdOf(row);
        const state = pluginStateOf(id, snapshot, failingSet);
        return { row, id, title: inWords(id), state };
      })
      .sort((a, b) => STATE_ORDER[a.state.kind] - STATE_ORDER[b.state.kind] || a.title.localeCompare(b.title));

    const changes = listed.filter(
      (x) => x.state.kind === "changed" || x.state.kind === "needs_install" || (x.state.kind === "failed" && x.state.changedSince)
    ).length;
    const failedCount = listed.filter((x) => x.state.kind === "failed").length;
    const baseFiles = snapshot.marks?.base ?? [];
    const isApplying = phase.kind === "applying";
    const isRestarting = phase.kind === "restarting";
    const isConfirming = phase.kind === "restart_confirm";

    const statusText = isRestarting
      ? t("restarting")
      : failedCount > 0
        ? formatCount(failedCount, "1 plugin failed", `${failedCount} plugins failed`)
        : baseFiles.length > 0
          ? `${t("restartNeeded")}: ${baseFiles[0]}${baseFiles.length > 1 ? ` +${baseFiles.length - 1}` : ""}`
          : changes > 0
            ? formatCount(changes, "1 change to apply", `${changes} changes to apply`)
            : t("allRunning");

    if (opts.titled === "host") {
      nodes.push(el("div", { className: "pg-cs-plugins-status", text: statusText, attrs: { "data-chrome-plugins-status": "" } }));
    } else {
      const head = el("div", { className: "pg-cs-plugins-head" });
      const left = el("div");
      left.appendChild(el("h2", { className: "pg-cs-plugins-title", text: t("plugins") }));
      left.appendChild(el("div", { className: "pg-cs-plugins-status", text: statusText, attrs: { "data-chrome-plugins-status": "" } }));
      head.appendChild(left);
      nodes.push(head);
    }

    if (phase.kind === "refresh_error") {
      const errWrap = el("div", { className: "pg-cs-sheet-group", attrs: { role: "alert", "data-chrome-plugins-refresh-error": "" } });
      errWrap.appendChild(el("p", { className: "pg-cs-error-line", text: phase.message }));
      const retryBtn = el("button", {
        className: "pg-cs-icon-btn",
        text: "Retry",
        attrs: { type: "button", "data-chrome-plugins-retry-refresh": "" },
      });
      retryBtn.addEventListener("click", () => {
        void refreshInternal();
      });
      errWrap.appendChild(retryBtn);
      nodes.push(errWrap);
    }

    if (changes > 0 || baseFiles.length > 0) {
      const preview = buildChangePreview(snapshot, t);
      if (preview.length > 0) {
        const previewList = el("div", {
          className: "pg-cs-row-list",
          attrs: { "data-chrome-plugins-preview": "" },
        });
        const previewBtn = el("button", {
          className: "pg-cs-row",
          attrs: { type: "button", "data-chrome-plugins-changes-row": "" },
        });
        previewBtn.appendChild(el("span", { text: t("whatChanged") }));
        previewBtn.appendChild(
          el("span", {
            className: "pg-cs-plugins-status",
            text: formatCount(preview.length, "1 item", `${preview.length} items`),
          })
        );
        previewBtn.addEventListener("click", () => showWhatChangedSheet(preview));
        previewList.appendChild(previewBtn);
        nodes.push(previewList);
      }
    }

    if (changes > 0) {
      const applyBtn = el("button", {
        className: "pg-cs-icon-btn pg-cs-btn-primary",
        text: isApplying ? t("applying") : formatCount(changes, "Apply 1 change", `Apply ${changes} changes`),
        attrs: {
          type: "button",
          disabled: isApplying || isRestarting ? true : undefined,
          "data-chrome-plugins-apply": "",
        },
      });
      applyBtn.addEventListener("click", () => {
        void runApply();
      });
      nodes.push(applyBtn);
      if (phase.kind === "apply_error") {
        nodes.push(el("p", { className: "pg-cs-error-line", text: phase.message, attrs: { role: "alert", "data-chrome-plugins-apply-error": "" } }));
        if (phase.details && phase.details.length > 1) {
          nodes.push(el("pre", { className: "pg-cs-lines", text: phase.details.join("\n") }));
        }
      }
    }

    if (baseFiles.length > 0) {
      const restartRow = el("button", {
        className: "pg-cs-row",
        attrs: { type: "button", "data-chrome-plugins-restart": "" },
      });
      restartRow.appendChild(el("span", { text: t("restartNeeded") }));
      restartRow.appendChild(el("span", { text: formatCount(baseFiles.length, "1 file", `${baseFiles.length} files`) }));
      restartRow.addEventListener("click", () => {
        const body = el("div", { className: "pg-cs-sheet-group" });
        body.appendChild(el("p", { text: t("restartFiles") }));
        body.appendChild(el("pre", { className: "pg-cs-lines", text: baseFiles.join("\n") }));
        openSheet(t("restartNeeded"), body);
      });
      const rList = el("div", { className: "pg-cs-row-list" });
      rList.appendChild(restartRow);
      nodes.push(rList);

      if (snapshot.supervised) {
        const restartBtn = el("button", {
          className: "pg-cs-icon-btn",
          text: isRestarting ? t("restarting") : t("restart"),
          attrs: {
            type: "button",
            disabled: isConfirming || isRestarting ? true : undefined,
            "data-chrome-plugins-restart-go": "",
          },
        });
        restartBtn.addEventListener("click", showRestartConfirm);
        nodes.push(restartBtn);
      }
    }

    if (phase.kind === "restart_error") {
      const errWrap = el("div", { className: "pg-cs-sheet-group", attrs: { role: "alert", "data-chrome-plugins-restart-error": "" } });
      errWrap.appendChild(el("p", { className: "pg-cs-error-line", text: phase.message }));
      const actions = el("div", { className: "pg-cs-prefs" });
      const retryBtn = el("button", {
        className: "pg-cs-icon-btn",
        text: "Retry",
        attrs: { type: "button", "data-chrome-plugins-retry-restart": "" },
      });
      retryBtn.addEventListener("click", () => {
        void runRestart(baseMarksKey(snapshot));
      });
      const dismissBtn = el("button", {
        className: "pg-cs-icon-btn",
        text: t("close"),
        attrs: { type: "button", "data-chrome-plugins-dismiss-error": "" },
      });
      dismissBtn.addEventListener("click", () => {
        setPhase({ kind: "idle" });
        render();
      });
      actions.appendChild(retryBtn);
      actions.appendChild(dismissBtn);
      errWrap.appendChild(actions);
      nodes.push(errWrap);
    }

    // Inline Add Plugin helper (owners only).
    nodes.push(addPluginHandle.element);

    // Group rows by origin (Yours vs Built-in) while keeping failed-first, alphabetical ordering inside each group.
    const hasExplicitOrigin = listed.some((item) => Boolean(item.row.origin));
    const renderRowButton = (item: (typeof listed)[number]) => {
      const rowBtn = el("button", {
        className: "pg-cs-row",
        attrs: {
          type: "button",
          "data-chrome-plugin": item.id,
          "data-chrome-plugin-state": item.state.kind,
        },
      });
      const titleWrap = el("div", { className: "pg-cs-plugin-row-main" });
      titleWrap.appendChild(el("span", { text: item.title }));
      if (item.row.sourceLabel) {
        titleWrap.appendChild(el("span", { className: "pg-cs-plugins-status", text: item.row.sourceLabel }));
      }
      rowBtn.appendChild(titleWrap);

      const badges = el("div", { className: "pg-cs-plugin-row-badges" });
      const errCount = pageErrorsFor(item.id, snapshot.pageErrors, item.row);
      if (errCount > 0) {
        badges.appendChild(
          el("span", {
            className: "pg-cs-state-badge pg-cs-state-failed",
            text: formatCount(errCount, "1 error", `${errCount} errors`),
            attrs: { "data-chrome-plugin-errors": String(errCount) },
          })
        );
      }
      if (item.state.kind !== "loaded") {
        badges.appendChild(
          el("span", {
            className: `pg-cs-state-badge pg-cs-state-${item.state.kind}`,
            text: stateLabel(item.state, t),
          })
        );
      }
      if (badges.children.length > 0) rowBtn.appendChild(badges);
      rowBtn.addEventListener("click", () => showPluginSheet(item.row, item.state));
      return rowBtn;
    };

    if (hasExplicitOrigin) {
      const yoursRows = listed.filter((item) => originGroupOf(item.row) === "yours");
      const builtinRows = listed.filter((item) => originGroupOf(item.row) === "builtin");
      for (const [groupKey, labelKey, rows] of [
        ["yours", "groupYours", yoursRows],
        ["builtin", "groupBuiltin", builtinRows],
      ] as const) {
        if (rows.length === 0) continue;
        const groupWrap = el("div", {
          className: "pg-cs-plugins-group",
          attrs: { "data-chrome-plugins-group": groupKey },
        });
        groupWrap.appendChild(el("div", { className: "pg-cs-sheet-label", text: t(labelKey) }));
        const listEl = el("div", { className: "pg-cs-row-list", attrs: { "data-chrome-plugins-list": "" } });
        for (const item of rows) listEl.appendChild(renderRowButton(item));
        groupWrap.appendChild(listEl);
        nodes.push(groupWrap);
      }
    } else {
      const listEl = el("div", { className: "pg-cs-row-list", attrs: { "data-chrome-plugins-list": "" } });
      for (const item of listed) listEl.appendChild(renderRowButton(item));
      nodes.push(listEl);
    }

    const problems = snapshot.problems ?? [];
    if (problems.length > 0) {
      nodes.push(el("div", { className: "pg-cs-sheet-label", text: t("problems") }));
      for (const prob of problems) {
        nodes.push(
          el("pre", {
            className: "pg-cs-lines",
            text: `${prob.path}: ${prob.error}`,
            attrs: { "data-chrome-plugins-problem": prob.path },
          })
        );
      }
    }

    if (snapshot.lastApply) {
      const lastWrap = el("div", { className: "pg-cs-row-list" });
      const lastBtn = el("button", {
        className: "pg-cs-row",
        text: `Last apply #${snapshot.lastApply.seq}`,
        attrs: { type: "button", "data-chrome-plugins-last-apply": String(snapshot.lastApply.seq) },
      });
      lastBtn.addEventListener("click", () => showLastApplySheet(snapshot.lastApply!));
      lastWrap.appendChild(lastBtn);
      nodes.push(lastWrap);
    }

    root.replaceChildren(...nodes);
  }

  render();

  return {
    element: root,
    update(next: ControlPluginsSnapshot) {
      const prevKey = baseMarksKey(snapshot);
      snapshot = next;
      if (phase.kind === "restarting" && (baseMarksKey(next) !== prevKey || (next.marks?.base ?? []).length === 0)) {
        clearPollTimer();
        setPhase({ kind: "idle" });
      }
      render();
    },
    async refresh() {
      await refreshInternal();
    },
    getPhase: () => phase,
    dispose() {
      disposed = true;
      clearPollTimer();
      addPluginHandle.dispose();
    },
  };
}
