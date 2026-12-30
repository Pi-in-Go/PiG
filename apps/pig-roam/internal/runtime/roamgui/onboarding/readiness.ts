// "Build your PiG Roam" readiness checklist — pure evaluation + CSP-strict DOM renderer.
// Inspects providers/models, active workspace folder, server/Chord/Durable health, and things count.
// Fail-closed on 401/403: clears stale data, renders role="alert", and never claims "Ready".

import { createOnboardingApi, type OnboardingApi } from "./api_client.ts";
import { onboardingMessages } from "./messages.ts";
import {
  btn,
  el,
  errorTextOf,
  isAuthRefusal,
  replaceAll,
  type OnboardingSnapshot,
  type ShellLike,
} from "./types.ts";

export type ReadinessStatus = "ready" | "partial" | "needs_setup" | "auth_error" | "unavailable";
export type ChecklistItemState = "ready" | "warn" | "pending" | "blocked";

export interface ChecklistItem {
  readonly id: "providers" | "workspace" | "health" | "things";
  readonly title: string;
  readonly state: ChecklistItemState;
  readonly detail: string;
  readonly actionLabel: string;
  readonly actionPatch: Readonly<Record<string, unknown>>;
}

export interface ReadinessSummary {
  readonly status: ReadinessStatus;
  readonly statusLabel: string;
  readonly readyCount: number;
  readonly totalCount: number;
  readonly items: readonly ChecklistItem[];
  readonly authRefused: boolean;
  readonly authMessage?: string;
  readonly partialErrors: readonly string[];
}

function safePathLeaf(raw: string): string {
  const trimmed = raw.trim().replace(/[\\/]+$/, "");
  if (!trimmed) return "";
  const parts = trimmed.split(/[\\/]/).filter(Boolean);
  return parts.length > 0 ? parts[parts.length - 1]! : trimmed;
}

/**
 * Computes the Build your PiG Roam readiness checklist from a fetched snapshot.
 * Strictly fail-closed: if authRefused is true (or any endpoint has authRefused),
 * returns status "auth_error" with zero ready items and no stale provider/workspace details.
 */
export function computeReadiness(snapshot: OnboardingSnapshot): ReadinessSummary {
  const anyAuthRefused =
    snapshot.authRefused ||
    snapshot.providers.authRefused ||
    snapshot.detected.authRefused ||
    snapshot.models.authRefused ||
    snapshot.workspace.authRefused ||
    snapshot.things.authRefused ||
    snapshot.health.authRefused;

  if (anyAuthRefused) {
    const authMessage =
      snapshot.authMessage ||
      (snapshot.authStatus === 403
        ? onboardingMessages.forbiddenFallback
        : onboardingMessages.authFallback);
    return {
      status: "auth_error",
      statusLabel: onboardingMessages.statusAuthError,
      readyCount: 0,
      totalCount: 4,
      items: [],
      authRefused: true,
      authMessage,
      partialErrors: [],
    };
  }

  const partialErrors: string[] = [];

  // 1. Model providers & models
  const provCfg = snapshot.providers.ok ? snapshot.providers.data : undefined;
  const detectedList = snapshot.detected.ok && Array.isArray(snapshot.detected.data?.providers)
    ? snapshot.detected.data!.providers!
    : [];
  const modelsData = snapshot.models.ok ? snapshot.models.data : undefined;
  const modelList = Array.isArray(modelsData?.models) ? modelsData!.models! : [];
  const modelCount = typeof modelsData?.count === "number" ? modelsData.count : modelList.length;
  const detectedCount = detectedList.filter((d) => d.configured).length;
  const slotCount = provCfg?.slots?.filter(slot => slot.provider?.trim() || slot.model?.trim()).length ?? 0;
  const hasDefaultModel = Boolean((provCfg?.defaultModel || modelsData?.defaultModel || "").trim());
  const providerEndpointsOk = snapshot.providers.ok || snapshot.detected.ok || snapshot.models.ok;

  if (!snapshot.providers.ok) partialErrors.push("providers");
  if (!snapshot.detected.ok) partialErrors.push("detected providers");
  if (!snapshot.models.ok) partialErrors.push("models");

  let providersItem: ChecklistItem;
  if (!providerEndpointsOk) {
    providersItem = {
      id: "providers",
      title: onboardingMessages.checkProvidersTitle,
      state: "warn",
      detail: "Unable to read provider configuration right now.",
      actionLabel: onboardingMessages.checkProvidersOpen,
      actionPatch: { activeRoute: "coding", activeInspectorTab: "gui-auth-providers" },
    };
  } else if (modelCount > 0 || slotCount > 0 || (hasDefaultModel && detectedCount > 0)) {
    const parts: string[] = [];
    if (modelCount > 0) parts.push(`${modelCount} ${modelCount === 1 ? "model" : "models"}`);
    if (detectedCount > 0) parts.push(`${detectedCount} env key${detectedCount === 1 ? "" : "s"} detected`);
    if (slotCount > 0) parts.push(`${slotCount} slot${slotCount === 1 ? "" : "s"}`);
    if (parts.length === 0 && hasDefaultModel) {
      parts.push(`Default: ${provCfg?.defaultModel || modelsData?.defaultModel}`);
    }
    providersItem = {
      id: "providers",
      title: onboardingMessages.checkProvidersTitle,
      state: "ready",
      detail: parts.join(" · "),
      actionLabel: onboardingMessages.checkProvidersOpen,
      actionPatch: { activeRoute: "coding", activeInspectorTab: "gui-auth-providers" },
    };
  } else if (detectedCount > 0) {
    providersItem = {
      id: "providers",
      title: onboardingMessages.checkProvidersTitle,
      state: "warn",
      detail: `${detectedCount} API key env var${detectedCount === 1 ? "" : "s"} detected — pick a default model to finish setup.`,
      actionLabel: onboardingMessages.checkProvidersOpen,
      actionPatch: { activeRoute: "coding", activeInspectorTab: "gui-auth-providers" },
    };
  } else {
    providersItem = {
      id: "providers",
      title: onboardingMessages.checkProvidersTitle,
      state: "pending",
      detail: "No model provider configured yet. Add an API key or choose a model.",
      actionLabel: onboardingMessages.checkProvidersOpen,
      actionPatch: { activeRoute: "coding", activeInspectorTab: "gui-auth-providers" },
    };
  }

  // 2. Active workspace folder
  if (!snapshot.workspace.ok) partialErrors.push("workspaces");
  const wsData = snapshot.workspace.ok ? snapshot.workspace.data : undefined;
  const cwd = (wsData?.cwd || (snapshot.health.ok ? snapshot.health.data?.cwd : "") || "").trim();
  const recentCount = Array.isArray(wsData?.recent) ? wsData!.recent!.length : 0;

  let workspaceItem: ChecklistItem;
  if (!snapshot.workspace.ok && !cwd) {
    workspaceItem = {
      id: "workspace",
      title: onboardingMessages.checkWorkspaceTitle,
      state: "warn",
      detail: "Unable to read active workspace folders right now.",
      actionLabel: onboardingMessages.checkWorkspaceOpen,
      actionPatch: { activeRoute: "coding", activeInspectorTab: "workspace-rail" },
    };
  } else if (cwd) {
    const leaf = safePathLeaf(cwd) || cwd;
    const recentNote = recentCount > 0 ? ` · ${recentCount} recent` : "";
    workspaceItem = {
      id: "workspace",
      title: onboardingMessages.checkWorkspaceTitle,
      state: "ready",
      detail: `Active: ${leaf}${recentNote}`,
      actionLabel: onboardingMessages.checkWorkspaceOpen,
      actionPatch: { activeRoute: "coding", activeInspectorTab: "workspace-rail" },
    };
  } else {
    workspaceItem = {
      id: "workspace",
      title: onboardingMessages.checkWorkspaceTitle,
      state: "pending",
      detail: "Select a project folder to begin coding with PiG Roam.",
      actionLabel: onboardingMessages.checkWorkspaceOpen,
      actionPatch: { activeRoute: "coding", activeInspectorTab: "workspace-rail" },
    };
  }

  // 3. PiG Roam server, Chord, and Durable health
  if (!snapshot.health.ok) partialErrors.push("server health");
  const health = snapshot.health.ok ? snapshot.health.data : undefined;
  let healthItem: ChecklistItem;
  if (!snapshot.health.ok || !health) {
    healthItem = {
      id: "health",
      title: onboardingMessages.checkHealthTitle,
      state: "warn",
      detail: "Unable to reach /api/health.",
      actionLabel: onboardingMessages.checkHealthOpen,
      actionPatch: { activeRoute: "settings" },
    };
  } else if (health.ok === true) {
    const chordOk = health.chordActive !== false;
    const durableOk = health.durableActive !== false;
    const details: string[] = ["Server OK"];
    if (health.chordActive === true) details.push("Chord active");
    else if (health.chordActive === false) details.push("Chord inactive");
    if (health.durableActive === true) details.push("Durable active");
    else if (health.durableActive === false) details.push("Durable inactive");
    if (typeof health.harnessCount === "number") {
      details.push(`${health.harnessCount} harness${health.harnessCount === 1 ? "" : "es"}`);
    }
    const allHealthy = chordOk && durableOk;
    healthItem = {
      id: "health",
      title: onboardingMessages.checkHealthTitle,
      state: allHealthy ? "ready" : "warn",
      detail: details.join(" · "),
      actionLabel: onboardingMessages.checkHealthOpen,
      actionPatch: { activeRoute: "settings" },
    };
  } else {
    healthItem = {
      id: "health",
      title: onboardingMessages.checkHealthTitle,
      state: "warn",
      detail: "PiG Roam server reported an unhealthy state.",
      actionLabel: onboardingMessages.checkHealthOpen,
      actionPatch: { activeRoute: "settings" },
    };
  }

  // 4. Things count
  if (!snapshot.things.ok) partialErrors.push("things");
  const thingsList =
    snapshot.things.ok && Array.isArray(snapshot.things.data?.things)
      ? snapshot.things.data!.things!
      : undefined;
  let thingsItem: ChecklistItem;
  if (!snapshot.things.ok || !thingsList) {
    thingsItem = {
      id: "things",
      title: onboardingMessages.checkThingsTitle,
      state: "warn",
      detail: "Unable to read workspace things right now.",
      actionLabel: onboardingMessages.checkThingsOpen,
      actionPatch: { activeRoute: "coding", activeInspectorTab: "gui-things" },
    };
  } else if (thingsList.length > 0) {
    thingsItem = {
      id: "things",
      title: onboardingMessages.checkThingsTitle,
      state: "ready",
      detail: `${thingsList.length} ${thingsList.length === 1 ? "thing" : "things"} configured`,
      actionLabel: onboardingMessages.checkThingsOpen,
      actionPatch: { activeRoute: "coding", activeInspectorTab: "gui-things" },
    };
  } else {
    thingsItem = {
      id: "things",
      title: onboardingMessages.checkThingsTitle,
      state: "pending",
      detail: "No things added yet — link tools, folders, or notes for your sessions.",
      actionLabel: onboardingMessages.checkThingsOpen,
      actionPatch: { activeRoute: "coding", activeInspectorTab: "gui-things" },
    };
  }

  const items: ChecklistItem[] = [providersItem, workspaceItem, healthItem, thingsItem];
  const readyCount = items.filter((item) => item.state === "ready").length;
  const totalCount = items.length;

  let status: ReadinessStatus;
  let statusLabel: string;
  if (partialErrors.length === 6) {
    status = "unavailable";
    statusLabel = onboardingMessages.statusUnavailable;
  } else if (readyCount === totalCount && partialErrors.length === 0) {
    status = "ready";
    statusLabel = onboardingMessages.statusReady;
  } else if (readyCount > 0) {
    status = "partial";
    statusLabel = onboardingMessages.statusPartial;
  } else {
    status = "needs_setup";
    statusLabel = onboardingMessages.statusNeedsSetup;
  }

  return {
    status,
    statusLabel,
    readyCount,
    totalCount,
    items,
    authRefused: false,
    partialErrors,
  };
}

export interface ReadinessRenderOptions {
  api?: OnboardingApi;
  onStartTour?: () => void;
}

const STATE_BADGE_LABELS: Readonly<Record<ChecklistItemState, string>> = {
  ready: "Ready",
  warn: "Attention",
  pending: "Pending",
  blocked: "Blocked",
};

export function renderReadinessPanel(
  container: HTMLElement,
  shell: ShellLike,
  opts: ReadinessRenderOptions = {},
): () => void {
  const api = opts.api ?? createOnboardingApi(shell);
  let disposed = false;
  let loadSeq = 0;
  let currentSummary: ReadinessSummary | null = null;

  const root = el("section", "onb-panel onb-readiness");
  root.setAttribute("data-onboarding-checklist", "true");

  const header = el("div", "onb-header");
  const titleWrap = el("div", "onb-title-wrap");
  const title = el("h3", "onb-title", onboardingMessages.app);
  const pill = el("span", "onb-pill onb-pill-muted", onboardingMessages.loading);
  pill.setAttribute("data-readiness-status", "loading");
  titleWrap.append(title, pill);

  const headerActions = el("div", "onb-actions");
  const refreshBtn = btn(onboardingMessages.refresh, "onb-btn", () => {
    void load();
  });
  refreshBtn.setAttribute("data-readiness-refresh", "true");
  headerActions.append(refreshBtn);
  header.append(titleWrap, headerActions);

  const body = el("div", "onb-body");
  root.append(header, body);
  replaceAll(container, root);

  const paintAuthError = (message: string) => {
    currentSummary = null;
    pill.className = "onb-pill onb-pill-danger";
    pill.textContent = onboardingMessages.statusAuthError;
    pill.setAttribute("data-readiness-status", "auth_error");

    const alert = el("div", "onb-alert");
    alert.setAttribute("role", "alert");
    alert.setAttribute("data-readiness-auth-alert", "true");
    alert.textContent = message;

    const note = el("p", "onb-muted", onboardingMessages.configNote);
    replaceAll(body, alert, note);
  };

  const paintSummary = (summary: ReadinessSummary) => {
    if (summary.authRefused) {
      paintAuthError(summary.authMessage || onboardingMessages.authFallback);
      return;
    }

    currentSummary = summary;
    pill.textContent = summary.statusLabel;
    pill.setAttribute("data-readiness-status", summary.status);
    pill.className =
      summary.status === "ready"
        ? "onb-pill onb-pill-ready"
        : summary.status === "partial"
          ? "onb-pill onb-pill-warn"
          : "onb-pill onb-pill-muted";

    const nodes: Node[] = [];

    if (summary.partialErrors.length > 0) {
      const warn = el("div", "onb-alert onb-alert-warn");
      warn.setAttribute("role", "alert");
      warn.textContent = `${onboardingMessages.partialErrorPrefix}${summary.partialErrors.join(", ")}.`;
      nodes.push(warn);
    }

    const progressRow = el("div", "onb-progress-row");
    const progress = el("progress", "onb-progress");
    progress.max = summary.totalCount;
    progress.value = summary.readyCount;
    progress.setAttribute("aria-label", "Build your PiG Roam readiness");
    const progressText = el("span", "onb-progress-text", `${summary.readyCount} / ${summary.totalCount} ready`);
    progressRow.append(progress, progressText);
    nodes.push(progressRow);

    const list = el("ul", "onb-checklist");
    for (const item of summary.items) {
      const row = el("li", `onb-check-item onb-check-${item.state}`);
      row.setAttribute("data-check-id", item.id);
      row.setAttribute("data-check-state", item.state);

      const info = el("div", "onb-check-info");
      const top = el("div", "onb-check-top");
      const itemTitle = el("span", "onb-check-title", item.title);
      const badge = el("span", `onb-item-badge onb-badge-${item.state}`, STATE_BADGE_LABELS[item.state]);
      top.append(itemTitle, badge);
      const detail = el("p", "onb-muted", item.detail);
      info.append(top, detail);

      const actionBtn = btn(item.actionLabel, "onb-btn onb-btn-sm", () => {
        shell.setState?.({ ...item.actionPatch });
      });
      actionBtn.setAttribute("data-check-action", item.id);

      row.append(info, actionBtn);
      list.append(row);
    }
    nodes.push(list);

    const footer = el("div", "onb-footer");
    const note = el("p", "onb-muted", onboardingMessages.configNote);
    footer.append(note);
    if (opts.onStartTour) {
      const tourBtn = btn(onboardingMessages.showAround, "onb-btn onb-btn-primary", () => {
        opts.onStartTour?.();
      });
      tourBtn.setAttribute("data-show-around-trigger", "true");
      footer.append(tourBtn);
    }
    nodes.push(footer);

    replaceAll(body, ...nodes);
  };

  const load = async () => {
    const seq = ++loadSeq;
    // Do not retain stale "Ready" UI while a fresh check is in flight if an auth error is possible.
    pill.textContent = onboardingMessages.loading;
    pill.className = "onb-pill onb-pill-muted";
    pill.setAttribute("data-readiness-status", "loading");
    refreshBtn.disabled = true;

    try {
      const snapshot = await api.fetchSnapshot();
      if (disposed || seq !== loadSeq) return;
      const summary = computeReadiness(snapshot);
      paintSummary(summary);
    } catch (err) {
      if (disposed || seq !== loadSeq) return;
      if (isAuthRefusal(err)) {
        paintAuthError(errorTextOf(err, onboardingMessages.authFallback));
      } else {
        currentSummary = null;
        pill.className = "onb-pill onb-pill-danger";
        pill.textContent = onboardingMessages.statusUnavailable;
        pill.setAttribute("data-readiness-status", "unavailable");
        const alert = el("div", "onb-alert");
        alert.setAttribute("role", "alert");
        alert.textContent = errorTextOf(err, "Unable to inspect PiG Roam readiness.");
        replaceAll(body, alert);
      }
    } finally {
      if (!disposed && seq === loadSeq) {
        refreshBtn.disabled = false;
      }
    }
  };

  // Show loading placeholder on initial mount.
  const loadingMsg = el("p", "onb-muted", onboardingMessages.loading);
  replaceAll(body, loadingMsg);
  void load();

  return () => {
    disposed = true;
    currentSummary = null;
    void currentSummary;
  };
}
