// Port of upstream apps/p4/plugins/control/{cards,web}.tsx in strict-CSP pure TypeScript DOM.

import { applyPluginChanges, fetchControlPlugins, fetchControlToolsMeta, requestServerStop } from "./api.ts";
import { CONTROL_MESSAGES } from "./messages.ts";
import {
  btn,
  clearEl,
  type ControlPluginsSnapshot,
  type ControlToolsMeta,
  createFocusKeeper,
  el,
  isAuthDenied,
  replaceAll,
  type ShellLike,
  type ToolCallInput,
} from "./types.ts";

export const CONTROL_APPLY_TOOL = "pi__control__plugins__apply";
export const CONTROL_RESTART_TOOL = "pi__control__plugins__restart";

function isFailedStatus(status: string): boolean {
  const s = status.toLowerCase();
  return s === "error" || s === "err" || s === "interrupted" || s === "cancelled" || s === "failed";
}

function isDoneStatus(status: string): boolean {
  const s = status.toLowerCase();
  return s === "done" || s === "ok" || s === "completed";
}

export function controlApplyWords(status: string): string {
  if (isFailedStatus(status)) return CONTROL_MESSAGES.cardApplyFailed;
  if (isDoneStatus(status)) return CONTROL_MESSAGES.cardApplied;
  return CONTROL_MESSAGES.cardApplying;
}

export function controlRestartWords(status: string): string {
  if (isFailedStatus(status)) return CONTROL_MESSAGES.cardRestartFailed;
  if (isDoneStatus(status)) return CONTROL_MESSAGES.cardRestarted;
  return CONTROL_MESSAGES.cardRestarting;
}

/** Whole-message switch card words matching upstream Wave 19C control/cards.tsx. */
export function controlSwitchWords(plugins: readonly string[], on: boolean, status: string): string {
  if (isFailedStatus(status)) return "Switch failed";
  const done = isDoneStatus(status);
  if (plugins.length === 0) return done ? "Switched plugins" : "Switching plugins";
  if (plugins.length === 1) {
    const only = plugins[0];
    if (on) return done ? CONTROL_MESSAGES.cardTurnedOn(only) : CONTROL_MESSAGES.cardTurningOn(only);
    return done ? CONTROL_MESSAGES.cardTurnedOff(only) : CONTROL_MESSAGES.cardTurningOff(only);
  }
  if (on) {
    return done
      ? CONTROL_MESSAGES.cardTurnedOnMany(plugins.length)
      : CONTROL_MESSAGES.cardTurningOnMany(plugins.length);
  }
  return done
    ? CONTROL_MESSAGES.cardTurnedOffMany(plugins.length)
    : CONTROL_MESSAGES.cardTurningOffMany(plugins.length);
}

export function renderControlToolCard(
  container: HTMLElement,
  call: ToolCallInput,
  kind: "apply" | "restart",
): void {
  clearEl(container);
  const words = kind === "apply" ? controlApplyWords(call.status) : controlRestartWords(call.status);
  const card = el("div", "pso-card pso-control-card", {
    "data-control-call": call.name,
    "data-control-kind": kind,
    "data-tool-status": call.status,
  });

  const head = el("div", "pso-card-head");
  const title = el("span", "pso-card-verb");
  title.textContent = words;
  const badge = el("span", `pso-badge pso-status-${isFailedStatus(call.status) ? "error" : call.status}`);
  badge.textContent = call.status;
  head.append(title, badge);
  card.appendChild(head);

  const rawText = call.output ?? call.result ?? call.error ?? "";
  const lines = rawText.split("\n").filter((l) => l.length > 0);
  for (const line of lines) {
    const p = el("div", "pso-card-line");
    p.textContent = line;
    card.appendChild(p);
  }
  container.appendChild(card);
}

export type ControlPanelHandle = {
  element: HTMLElement;
  refresh: () => Promise<void>;
  apply: () => Promise<void>;
  dispose: () => void;
};

export function createControlPanel(shell: ShellLike): ControlPanelHandle {
  const root = el("section", "pso-panel pso-control-panel", { "data-control-panel": "" });
  const header = el("div", "pso-panel-head");
  const summary = el("div", "pso-stats-row");
  const details = el("div", "pso-control-details");
  const statusLine = el("div", "pso-status-line", { "data-control-status": "" });
  const errorLine = el("div", "pso-error-line", { role: "alert" });
  root.append(header, summary, details, statusLine, errorLine);

  let snapshot: ControlPluginsSnapshot | null = null;
  let toolsMeta: ControlToolsMeta | null = null;
  let applying = false;
  let restarting = false;
  let statusMsg = "";
  let errorMsg = "";
  let authDenied = false;
  let disposed = false;
  let refreshVersion = 0;
  const keepFocus = createFocusKeeper(root);

  const paint = () => {
    if (!disposed) keepFocus(draw);
  };

  const draw = () => {

    const heading = el("h3", "pso-heading");
    heading.textContent = CONTROL_MESSAGES.plugin;
    const actions = el("div", "pso-btn-group");
    const applyBtn = btn(
      applying ? CONTROL_MESSAGES.applyingButton : CONTROL_MESSAGES.applyButton,
      "pso-btn pso-btn-primary",
      () => void apply(),
      { disabled: applying || authDenied, "data-control-apply": "" },
    );
    const restartBtn = btn(
      CONTROL_MESSAGES.restartButton,
      "pso-btn pso-btn-ghost",
      () => void requestRestart(),
      { disabled: restarting || authDenied, "data-control-restart": "" },
    );
    const refreshBtn = btn(CONTROL_MESSAGES.refresh, "pso-btn pso-btn-ghost", () => void refresh(), {
      "data-control-refresh": "",
    });
    actions.append(applyBtn, restartBtn, refreshBtn);
    replaceAll(header, heading, actions);

    if (authDenied) {
      replaceAll(summary);
      replaceAll(details);
      statusLine.textContent = "";
      errorLine.textContent = errorMsg || "Access denied.";
      return;
    }

    const dirtyCount = snapshot?.marks?.dirty?.length ?? 0;
    const installCount = snapshot?.marks?.install?.length ?? 0;
    const failed = (snapshot?.failures ?? []).flatMap((host) => host.failed ?? []);
    const failCount = failed.length;
    const probCount = snapshot?.problems?.length ?? 0;

    const makeStat = (label: string, val: number, attr: string) => {
      const box = el("div", "pso-stat", { [attr]: String(val) });
      const l = el("span", "pso-stat-label");
      l.textContent = label;
      const v = el("strong", "pso-stat-value");
      v.textContent = String(val);
      box.append(l, v);
      return box;
    };

    replaceAll(
      summary,
      makeStat(CONTROL_MESSAGES.dirtyLabel, dirtyCount, "data-control-dirty"),
      makeStat(CONTROL_MESSAGES.installLabel, installCount, "data-control-install"),
      makeStat(CONTROL_MESSAGES.failuresLabel, failCount, "data-control-failures"),
      makeStat(CONTROL_MESSAGES.problemsLabel, probCount, "data-control-problems"),
    );

    const detailNodes: HTMLElement[] = [];
    if (toolsMeta) {
      const meta = el("div", "pso-meta-line");
      meta.textContent = `${toolsMeta.applyTool} · ${toolsMeta.restartTool} · state: ${toolsMeta.defaultState}`;
      detailNodes.push(meta);
    }

    if (snapshot) {
      if (snapshot.marks?.dirty?.length) {
        const ul = el("ul", "pso-rows");
        for (const id of snapshot.marks.dirty) {
          const li = el("li", "pso-row");
          li.textContent = `dirty: ${id}`;
          ul.appendChild(li);
        }
        detailNodes.push(ul);
      }
      if (failed.length) {
        const ul = el("ul", "pso-rows pso-error-list");
        for (const f of failed) {
          const li = el("li", "pso-row");
          li.textContent = `${f.plugin}: ${f.lines?.[0] || "failed"}`;
          ul.appendChild(li);
        }
        detailNodes.push(ul);
      }
      if (snapshot.problems?.length) {
        const ul = el("ul", "pso-rows");
        for (const p of snapshot.problems) {
          const li = el("li", "pso-row");
          li.textContent = `${p.plugin || p.path || "problem"}: ${p.message || ""}`;
          ul.appendChild(li);
        }
        detailNodes.push(ul);
      }
      if (dirtyCount === 0 && installCount === 0 && failCount === 0 && probCount === 0) {
        const empty = el("p", "pso-empty");
        empty.textContent = CONTROL_MESSAGES.upToDate;
        detailNodes.push(empty);
      }
    }
    replaceAll(details, ...detailNodes);
    statusLine.textContent = statusMsg;
    errorLine.textContent = errorMsg;
  };

  const refresh = async () => {
    const version = ++refreshVersion;
    errorMsg = "";
    authDenied = false;
    const [snapRes, metaRes] = await Promise.allSettled([
      fetchControlPlugins(shell),
      fetchControlToolsMeta(shell),
    ]);
    if (disposed || version !== refreshVersion) return;
    if (snapRes.status === "fulfilled") {
      snapshot = snapRes.value;
    } else {
      snapshot = null;
      if (isAuthDenied(snapRes.reason)) authDenied = true;
      errorMsg = snapRes.reason instanceof Error ? snapRes.reason.message : String(snapRes.reason);
    }
    if (metaRes.status === "fulfilled") {
      toolsMeta = metaRes.value;
    } else {
      toolsMeta = null;
      if (isAuthDenied(metaRes.reason)) {
        authDenied = true;
        if (!errorMsg) errorMsg = metaRes.reason instanceof Error ? metaRes.reason.message : String(metaRes.reason);
      }
    }
    if (authDenied) {
      snapshot = null;
      toolsMeta = null;
      statusMsg = "";
    }
    paint();
  };

  const apply = async () => {
    if (applying || authDenied) return;
    applying = true;
    errorMsg = "";
    statusMsg = CONTROL_MESSAGES.cardApplying;
    paint();
    try {
      const res = await applyPluginChanges(shell);
      if (disposed) return;
      if (res.ok) {
        statusMsg = CONTROL_MESSAGES.applyOk(res.reloadedPlugins?.length ?? 0);
        await refresh();
      } else {
        errorMsg = res.error || (res.errors && res.errors[0]) || CONTROL_MESSAGES.cardApplyFailed;
      }
    } catch (err) {
      if (disposed) return;
      if (isAuthDenied(err)) {
        authDenied = true;
        snapshot = null;
        toolsMeta = null;
        statusMsg = "";
      }
      errorMsg = err instanceof Error ? err.message : String(err);
    } finally {
      applying = false;
      paint();
    }
  };

  const requestRestart = async () => {
    if (restarting || authDenied) return;
    restarting = true;
    errorMsg = "";
    paint();
    try {
      await requestServerStop(shell);
      if (disposed) return;
      statusMsg = CONTROL_MESSAGES.restartRequested;
    } catch (err) {
      if (disposed) return;
      if (isAuthDenied(err)) {
        authDenied = true;
        snapshot = null;
        toolsMeta = null;
        statusMsg = "";
      }
      errorMsg = err instanceof Error ? err.message : String(err);
    } finally {
      restarting = false;
      paint();
    }
  };

  paint();

  return {
    element: root,
    refresh,
    apply,
    dispose() {
      disposed = true;
    },
  };
}
