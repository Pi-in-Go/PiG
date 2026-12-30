// Port of upstream apps/p4/plugins/subagents/{agent-list,card,subagent-title,subagents-bar,web}.tsx
// in strict-CSP pure TypeScript DOM.

import { archiveDurableConversation, fetchRuns, fetchWorkers, stopRun } from "./api.ts";
import { SUBAGENTS_MESSAGES } from "./messages.ts";
import {
  btn,
  clearEl,
  createFocusKeeper,
  el,
  formatRelativeTime,
  isAuthDenied,
  matchesWords,
  replaceAll,
  type RunRecord,
  type ShellLike,
  type SubagentRow,
  type ToolCallInput,
  type WorkersStatus,
} from "./types.ts";

export const SUBAGENT_TOOL = "subagent";
const FILTER_FROM = 8;

export type SubagentCardWords = {
  verb: string;
  name?: string;
  spawn: boolean;
};

function parseToolArgs(args: ToolCallInput["args"]): {
  action?: string;
  name?: string;
  archive: boolean;
} {
  if (args && typeof args === "object") {
    const rec = args as Record<string, unknown>;
    return {
      action: typeof rec.action === "string" ? rec.action : undefined,
      name: typeof rec.name === "string" ? rec.name : typeof rec.to === "string" ? rec.to : undefined,
      archive: rec.archive === true,
    };
  }
  if (typeof args === "string") {
    const field = (key: string) => new RegExp(`"${key}":"([^"\\\\]*)"`).exec(args)?.[1];
    return {
      action: field("action"),
      name: field("name") ?? field("to"),
      archive: args.includes('"archive":true'),
    };
  }
  return { archive: false };
}

export function wordsOfSubagentCall(call: ToolCallInput): SubagentCardWords {
  const { action, name, archive } = parseToolArgs(call.args);
  switch (action) {
    case "spawn":
      return { verb: SUBAGENTS_MESSAGES.spawned, name, spawn: true };
    case "send":
      return { verb: SUBAGENTS_MESSAGES.messaged, name, spawn: false };
    case "answer":
      return { verb: SUBAGENTS_MESSAGES.asked, name, spawn: false };
    case "configure":
      return { verb: SUBAGENTS_MESSAGES.configured, name, spawn: false };
    case "stop":
      return {
        verb: archive ? SUBAGENTS_MESSAGES.archivedAgent : SUBAGENTS_MESSAGES.stoppedAgent,
        name,
        spawn: false,
      };
    case "list":
      return { verb: SUBAGENTS_MESSAGES.listed, name: undefined, spawn: false };
    default:
      return { verb: SUBAGENTS_MESSAGES.called, name: undefined, spawn: false };
  }
}

export function stateWordsForRow(row: SubagentRow, isMain: boolean): string {
  switch (row.runKind) {
    case "busy": {
      if (row.stepKind === "thinking") return SUBAGENTS_MESSAGES.thinking;
      if (row.stepKind === "compacting") return SUBAGENTS_MESSAGES.compacting;
      if (row.stepKind === "tools" && row.toolNames && row.toolNames.length > 0) {
        return SUBAGENTS_MESSAGES.usingTools(row.toolNames.join(", "));
      }
      return SUBAGENTS_MESSAGES.working;
    }
    case "failed":
      return SUBAGENTS_MESSAGES.failedWhy(row.reason || "error");
    case "stopped":
      return SUBAGENTS_MESSAGES.stopped;
    case "idle":
      if (isMain) return SUBAGENTS_MESSAGES.idle;
      return !row.lastActivityAt ? SUBAGENTS_MESSAGES.starting : SUBAGENTS_MESSAGES.answered;
  }
}

export function renderSubagentToolCard(
  container: HTMLElement,
  call: ToolCallInput,
  onOpenConversation?: (conversation: string) => void,
): void {
  clearEl(container);
  const words = wordsOfSubagentCall(call);
  const running = call.status === "running" || call.status === "pending";
  const verbText = running && words.spawn ? SUBAGENTS_MESSAGES.spawning : words.verb;

  const card = el("div", "pso-card pso-subagent-card", {
    "data-subagent-card": call.id,
    "data-tool-status": call.status,
  });
  const head = el("div", "pso-card-head");
  const verb = el("span", "pso-card-verb");
  verb.textContent = verbText;
  head.appendChild(verb);

  const conv =
    call.details && typeof call.details.conversation === "string" ? call.details.conversation : undefined;
  if (words.name) {
    if (onOpenConversation && conv) {
      const openBtn = btn(
        words.name,
        "pso-link-btn",
        () => onOpenConversation(conv),
        {
          "aria-label": SUBAGENTS_MESSAGES.openAgent(words.name),
          "data-subagent-card-open": words.name,
        },
      );
      head.appendChild(openBtn);
    } else {
      const nameSpan = el("span", "pso-card-name");
      nameSpan.textContent = words.name;
      head.appendChild(nameSpan);
    }
  }

  const status = el("span", `pso-badge pso-status-${call.status}`);
  status.textContent = call.status;
  head.appendChild(status);
  card.appendChild(head);

  if (call.result) {
    const out = el("pre", "pso-mono-block");
    out.textContent = call.result;
    card.appendChild(out);
  }
  container.appendChild(card);
}

export function renderSubagentTitleBreadcrumb(
  container: HTMLElement,
  opts: {
    sessionName: string;
    conversation: string;
    agentName: string;
    archived?: boolean;
    onBack: () => void;
    onToggleArchive?: () => void;
    error?: string;
  },
): void {
  clearEl(container);
  const crumb = el("div", "pso-crumb", { "data-subagent-title": opts.conversation });
  const backBtn = btn("‹", "pso-icon-btn", opts.onBack, {
    "aria-label": SUBAGENTS_MESSAGES.back,
    "data-subagent-back": "",
  });
  const sessionBtn = btn(opts.sessionName, "pso-link-btn pso-session-name", opts.onBack, {
    "data-subagent-session": "",
  });
  const sep = el("span", "pso-crumb-sep", { "aria-hidden": "true" });
  sep.textContent = "›";
  const agentSpan = el("span", "pso-agent-name", { "data-subagent-name": "" });
  agentSpan.textContent = opts.agentName;

  crumb.append(backBtn, sessionBtn, sep, agentSpan);
  if (opts.onToggleArchive) {
    const label = opts.archived ? SUBAGENTS_MESSAGES.restore : SUBAGENTS_MESSAGES.archive;
    crumb.appendChild(
      btn(label, "pso-btn pso-btn-ghost", opts.onToggleArchive, {
        "data-subagents-archive": opts.archived ? "restore" : "archive",
      }),
    );
  }
  if (opts.error) {
    const alert = el("span", "pso-error-inline", { role: "alert" });
    alert.textContent = opts.error;
    crumb.appendChild(alert);
  }
  container.appendChild(crumb);
}

function mapRunToSubagent(run: RunRecord): SubagentRow {
  const rawStatus = String(run.status || "").toLowerCase();
  const runKind: SubagentRow["runKind"] =
    rawStatus === "running" || rawStatus === "busy" || rawStatus === "streaming" || rawStatus === "pending"
      ? "busy"
      : rawStatus === "failed" || rawStatus === "error"
        ? "failed"
        : rawStatus === "stopped" || rawStatus === "cancelled" || rawStatus === "aborted"
          ? "stopped"
          : "idle";
  const activity = run.endedAt || run.updatedAt || run.startedAt;
  const parsedTime = activity ? Date.parse(activity) : undefined;
  return {
    id: run.id,
    conversation: run.conversationId || "",
    name: run.title || run.label || run.harness || run.id,
    model: run.model,
    folder: run.cwd,
    runKind,
    reason: run.error,
    lastActivityAt: Number.isFinite(parsedTime) ? parsedTime : undefined,
    runId: run.id,
  };
}

export type SubagentsPanelOptions = {
  shell: ShellLike;
  initialAgents?: SubagentRow[];
  initialCollapsed?: boolean;
  onFocusAgent?: (agent: SubagentRow) => void;
};

export type SubagentsPanelHandle = {
  element: HTMLElement;
  refresh: () => Promise<void>;
  setAgents: (rows: SubagentRow[]) => void;
  dispose: () => void;
};

export function createSubagentsPanel(opts: SubagentsPanelOptions): SubagentsPanelHandle {
  const root = el("section", "pso-panel pso-subagents-panel", { "data-subagents-panel": "" });
  const bar = el("div", "pso-subagents-bar", { "data-subagents-bar": "" });
  const crumbHost = el("div", "pso-crumb-host");
  const listWrap = el("div", "pso-subagents-list", { "data-subagents-list": "" });
  const metaBar = el("div", "pso-meta-line");
  const errorLine = el("div", "pso-error-line", { role: "alert" });
  root.append(bar, crumbHost, metaBar, listWrap, errorLine);

  let agents: SubagentRow[] = opts.initialAgents ? [...opts.initialAgents] : [];
  let workersMeta: WorkersStatus | null = null;
  let collapsed = Boolean(opts.initialCollapsed);
  let archivedOpen = false;
  let query = "";
  let focusedAgent: SubagentRow | null = null;
  let errorText = "";
  let authDenied = false;
  let disposed = false;
  let refreshVersion = 0;
  /** Counts the changes made here, so that a list read before one of them is not shown after it. */
  let changes = 0;
  /** The runs and conversations a request is under way for. */
  const pending = new Set<string>();
  /** The archive marks set here; the run list does not report them. */
  const archivedHere = new Map<string, boolean>();
  const keepFocus = createFocusKeeper(root);

  const sortAgents = (rows: SubagentRow[]): SubagentRow[] =>
    [...rows].sort((a, b) => {
      if (a.runKind === "busy" && b.runKind !== "busy") return -1;
      if (a.runKind !== "busy" && b.runKind === "busy") return 1;
      return (b.lastActivityAt || 0) - (a.lastActivityAt || 0);
    });

  const handleFocus = (agent: SubagentRow) => {
    focusedAgent = agent.conversation ? agent : null;
    if (agent.conversation) {
      if (opts.onFocusAgent) opts.onFocusAgent(agent);
      else opts.shell.setState?.({ activeDurableId: agent.conversation });
      opts.shell.setState?.({ activeRunId: agent.runId || null });
    } else {
      opts.shell.setState?.({ activeRunId: agent.runId || null });
    }
    paint();
  };

  const handleStop = async (agent: SubagentRow) => {
    const targetId = agent.runId || agent.id;
    if (pending.has(targetId)) return;
    pending.add(targetId);
    errorText = "";
    paint();
    try {
      const result = await stopRun(opts.shell, targetId);
      if (disposed) return;
      if (!result.ok || result.stopped !== 1) {
        throw new Error("Run was not stopped. Refresh to see its latest status.");
      }
      changes++;
      agents = agents.map((a) => (a.id === agent.id ? { ...a, runKind: "stopped" } : a));
    } catch (err) {
      if (disposed) return;
      if (isAuthDenied(err)) {
        authDenied = true;
        agents = [];
        focusedAgent = null;
      }
      errorText = err instanceof Error ? err.message : String(err);
    } finally {
      pending.delete(targetId);
      paint();
    }
  };

  const handleArchiveToggle = async (agent: SubagentRow, archived: boolean) => {
    if (pending.has(agent.conversation)) return;
    pending.add(agent.conversation);
    errorText = "";
    paint();
    try {
      await archiveDurableConversation(opts.shell, agent.conversation, archived);
      if (disposed) return;
      changes++;
      archivedHere.set(agent.conversation, archived);
      agents = agents.map((a) => (a.conversation === agent.conversation ? { ...a, archived } : a));
    } catch (err) {
      if (disposed) return;
      if (isAuthDenied(err)) {
        authDenied = true;
        agents = [];
        focusedAgent = null;
      }
      errorText = err instanceof Error ? err.message : String(err);
    } finally {
      pending.delete(agent.conversation);
      paint();
    }
  };

  const paint = () => {
    if (!disposed) keepFocus(draw);
  };

  const draw = () => {
    if (authDenied) {
      clearEl(bar);
      clearEl(crumbHost);
      metaBar.textContent = "";
      clearEl(listWrap);
      listWrap.hidden = true;
      errorLine.textContent = errorText || "Access denied.";
      return;
    }
    const active = sortAgents(agents.filter((a) => !a.archived));
    const archived = sortAgents(agents.filter((a) => Boolean(a.archived)));
    const busyCount = active.filter((a) => a.runKind === "busy").length;

    // Collapsible subagents bar
    const barHeader = el("div", "pso-subagents-bar-head");
    const chips = el("div", "pso-chips", { "data-subagents-chips": "" });
    const toggleBtn = btn(
      collapsed
        ? `${SUBAGENTS_MESSAGES.expand} (${active.length})`
        : `${SUBAGENTS_MESSAGES.collapse} (${active.length})`,
      "pso-btn pso-btn-ghost pso-collapse-btn",
      () => {
        collapsed = !collapsed;
        paint();
      },
      {
        "aria-expanded": String(!collapsed),
        "data-subagents-toggle": "",
      },
    );
    const summaryLabel = active.length > 0
      ? SUBAGENTS_MESSAGES.summaryLabel(
          SUBAGENTS_MESSAGES.listTitle,
          busyCount > 0
            ? [SUBAGENTS_MESSAGES.runningCount(busyCount)]
            : [SUBAGENTS_MESSAGES.allCount(active.length)],
        )
      : SUBAGENTS_MESSAGES.listTitle;
    toggleBtn.setAttribute("aria-label", summaryLabel);
    barHeader.appendChild(toggleBtn);
    if (busyCount > 0) {
      const badge = el("span", "pso-badge pso-status-running", {
        "data-subagents-busy-count": String(busyCount),
        "aria-label": SUBAGENTS_MESSAGES.summaryLabel(SUBAGENTS_MESSAGES.listTitle, [
          SUBAGENTS_MESSAGES.runningCount(busyCount),
        ]),
      });
      badge.textContent = SUBAGENTS_MESSAGES.runningCount(busyCount);
      barHeader.appendChild(badge);
    }
    const refreshBtn = btn("Refresh", "pso-btn pso-btn-ghost", () => void refresh(), {
      "data-subagents-refresh": "",
    });
    barHeader.appendChild(refreshBtn);

    if (!collapsed) {
      for (const ag of active.slice(0, 6)) {
        const chip = btn(ag.name, `pso-chip pso-chip-${ag.runKind}`, () => handleFocus(ag), {
          "data-subagents-chip": ag.name,
          "data-subagents-chip-state": ag.runKind,
        });
        chips.appendChild(chip);
      }
      if (active.length > 6) {
        const more = el("span", "pso-more", { "data-subagents-hidden": String(active.length - 6) });
        more.textContent = `+${active.length - 6}`;
        chips.appendChild(more);
      }
    }
    replaceAll(bar, barHeader, collapsed ? null : chips);

    // Focused subagent breadcrumb
    if (focusedAgent) {
      const current = agents.find((a) => a.id === focusedAgent?.id) || focusedAgent;
      renderSubagentTitleBreadcrumb(crumbHost, {
        sessionName: opts.shell.getState?.()?.activeSessionTitle || SUBAGENTS_MESSAGES.main,
        conversation: current.conversation,
        agentName: current.name,
        archived: current.archived,
        onBack: () => {
          focusedAgent = null;
          paint();
        },
        onToggleArchive: () => void handleArchiveToggle(current, !current.archived),
      });
    } else {
      clearEl(crumbHost);
    }

    const metaParts = [`${agents.length} runs`];
    if (workersMeta) {
      metaParts.push(`workers: ${workersMeta.activeWorkers}`);
    }
    metaBar.textContent = metaParts.join(" · ");

    if (collapsed) {
      listWrap.hidden = true;
      clearEl(listWrap);
      errorLine.textContent = errorText;
      return;
    }
    listWrap.hidden = false;

    const nodes: HTMLElement[] = [];
    if (active.length > FILTER_FROM || query.length > 0) {
      const input = el("input", "pso-input", {
        type: "search",
        placeholder: SUBAGENTS_MESSAGES.filter,
        "data-subagents-filter": "",
      });
      input.value = query;
      input.addEventListener("input", () => {
        query = input.value;
        paint();
      });
      nodes.push(input);
    }

    const filtered = active.filter((a) => matchesWords(a.name, query));
    if (filtered.length === 0) {
      const empty = el("p", "pso-empty");
      empty.textContent = SUBAGENTS_MESSAGES.noActive;
      nodes.push(empty);
    } else {
      const ul = el("ul", "pso-rows", { "data-subagents-rows": "" });
      for (const ag of filtered) {
        const li = el("li", "pso-row", { "data-subagents-row": ag.name });
        const openBtn = el("button", "pso-row-open", {
          type: "button",
          "data-subagents-focus": ag.id,
        });
        const nameSpan = el("span", "pso-row-name");
        nameSpan.textContent = ag.forked ? `${ag.name} ⑂` : ag.name;
        const metaSpan = el("span", "pso-row-meta");
        metaSpan.textContent = ag.model || "";
        const stateSpan = el("span", "pso-row-state", { "data-subagents-state": ag.runKind });
        stateSpan.textContent = stateWordsForRow(ag, false);
        const agoSpan = el("span", "pso-row-ago");
        agoSpan.textContent = formatRelativeTime(ag.lastActivityAt);
        openBtn.append(nameSpan, metaSpan, stateSpan, agoSpan);
        openBtn.addEventListener("click", () => handleFocus(ag));
        li.appendChild(openBtn);

        const actions = el("div", "pso-row-actions");
        if (ag.runKind === "busy") {
          actions.appendChild(
            btn(SUBAGENTS_MESSAGES.stop, "pso-btn pso-btn-danger", () => void handleStop(ag), {
              "data-subagents-stop": ag.id,
              disabled: pending.has(ag.runId || ag.id),
            }),
          );
        }
        if (ag.conversation) {
          actions.appendChild(
            btn(SUBAGENTS_MESSAGES.archive, "pso-btn pso-btn-ghost", () => void handleArchiveToggle(ag, true), {
              "data-subagents-archive-row": ag.id,
              disabled: pending.has(ag.conversation),
            }),
          );
        }
        li.appendChild(actions);
        ul.appendChild(li);
      }
      nodes.push(ul);
    }

    // Archived fold
    const foldBtn = btn(
      `${archivedOpen ? "▾" : "▸"} ${SUBAGENTS_MESSAGES.archived} (${archived.length})`,
      "pso-fold-btn",
      () => {
        archivedOpen = !archivedOpen;
        paint();
      },
      {
        "aria-expanded": String(archivedOpen),
        "data-subagents-archived-fold": "",
      },
    );
    nodes.push(foldBtn);
    if (archivedOpen) {
      if (archived.length === 0) {
        const emptyArch = el("p", "pso-empty");
        emptyArch.textContent = SUBAGENTS_MESSAGES.noArchived;
        nodes.push(emptyArch);
      } else {
        const archList = el("ul", "pso-rows", { "data-subagents-archived": "" });
        for (const ag of archived) {
          const li = el("li", "pso-row", { "data-subagents-row": ag.name });
          const openBtn = btn(ag.name, "pso-row-open", () => handleFocus(ag));
          const restoreBtn = btn(
            SUBAGENTS_MESSAGES.restore,
            "pso-btn pso-btn-ghost",
            () => void handleArchiveToggle(ag, false),
            { "data-subagents-restore": ag.name },
          );
          li.append(openBtn, restoreBtn);
          archList.appendChild(li);
        }
        nodes.push(archList);
      }
    }

    replaceAll(listWrap, ...nodes);
    errorLine.textContent = errorText;
  };

  const refresh = async () => {
    const version = ++refreshVersion;
    const changesBefore = changes;
    const results = await Promise.allSettled([
      fetchRuns(opts.shell),
      fetchWorkers(opts.shell),
    ]);
    if (disposed || version !== refreshVersion) return;
    if (changesBefore !== changes) return refresh();
    errorText = "";
    authDenied = false;

    const runsRes = results[0];
    if (runsRes.status === "fulfilled") {
      agents = (runsRes.value.runs || []).map(mapRunToSubagent).map((a) => {
        const archived = archivedHere.get(a.conversation);
        return archived === undefined ? a : { ...a, archived };
      });
      if (focusedAgent) {
        focusedAgent = agents.find((a) => a.id === focusedAgent?.id && a.conversation === focusedAgent?.conversation) || null;
      }
    } else {
      if (isAuthDenied(runsRes.reason)) authDenied = true;
      errorText = runsRes.reason instanceof Error ? runsRes.reason.message : String(runsRes.reason);
    }

    workersMeta = results[1].status === "fulfilled" ? results[1].value : null;
    if (results[1].status === "rejected" && isAuthDenied(results[1].reason)) {
      authDenied = true;
      if (!errorText) errorText = results[1].reason instanceof Error ? results[1].reason.message : String(results[1].reason);
    }
    if (authDenied) {
      agents = [];
      workersMeta = null;
      focusedAgent = null;
    }
    paint();
  };

  paint();

  return {
    element: root,
    refresh,
    setAgents(rows: SubagentRow[]) {
      agents = [...rows];
      paint();
    },
    dispose() {
      disposed = true;
    },
  };
}
