// Context Tools panel for @pig-roam/gui-debug-context.
// Inspects loaded AGENTS.md / instruction files, workspace skills, prompt templates,
// estimated context budget/usage summary, and active session permissions.

import type { DebugContextApi } from "./api_client.ts";
import {
  btn,
  el,
  errorTextOf,
  formatBytes,
  isAuthRefusal,
  replaceAll,
  type PanelHandle,
  type PromptAgentsFile,
  type PromptSkillEntry,
  type PromptTemplateEntry,
  type SessionPermissions,
  type ShellLike,
  type WorkspacePromptSources,
} from "./types.ts";

const NUMBER_FORMAT = new Intl.NumberFormat("en");

/** Context handoff card summary matching upstream Wave 19C context/handoff-card.ts. */
export function formatHandoffSummary(count: number, place: "first" | "later" = "first"): string {
  if (count === 1) {
    return `${place === "first" ? "Context" : "context"} handoff`;
  }
  return `${NUMBER_FORMAT.format(count)} context handoffs`;
}

export interface ContextBudgetSummary {
  readonly agentsCount: number;
  readonly skillsCount: number;
  readonly templatesCount: number;
  readonly totalAgentsBytes: number;
  readonly estimatedAgentsTokens: number;
}

/** Pure summary helper computing counts and estimated token usage (~4 bytes/token). */
export function summarizeContextBudget(sources: WorkspacePromptSources | null): ContextBudgetSummary {
  if (!sources) {
    return {
      agentsCount: 0,
      skillsCount: 0,
      templatesCount: 0,
      totalAgentsBytes: 0,
      estimatedAgentsTokens: 0,
    };
  }
  let totalAgentsBytes = 0;
  for (const f of sources.agentsFiles) {
    if (typeof f.bytes === "number" && Number.isFinite(f.bytes) && f.bytes > 0) {
      totalAgentsBytes += f.bytes;
    }
  }
  return {
    agentsCount: sources.agentsFiles.length,
    skillsCount: sources.skills.length,
    templatesCount: sources.templates.length,
    totalAgentsBytes,
    estimatedAgentsTokens: totalAgentsBytes > 0 ? Math.ceil(totalAgentsBytes / 4) : 0,
  };
}

export interface FilteredPromptSources {
  readonly agentsFiles: readonly PromptAgentsFile[];
  readonly skills: readonly PromptSkillEntry[];
  readonly templates: readonly PromptTemplateEntry[];
}

/** Pure filter helper across AGENTS files, workspace skills, and prompt templates. */
export function filterPromptSources(sources: WorkspacePromptSources | null, rawQuery: string): FilteredPromptSources {
  if (!sources) {
    return { agentsFiles: [], skills: [], templates: [] };
  }
  const q = rawQuery.trim().toLowerCase();
  if (!q) {
    return {
      agentsFiles: sources.agentsFiles,
      skills: sources.skills,
      templates: sources.templates,
    };
  }
  return {
    agentsFiles: sources.agentsFiles.filter((f) =>
      `${f.name} ${f.path} ${f.source}`.toLowerCase().includes(q),
    ),
    skills: sources.skills.filter((s) =>
      `${s.name} ${s.description} ${s.path} ${s.source}`.toLowerCase().includes(q),
    ),
    templates: sources.templates.filter((t) =>
      `${t.name} ${t.description || ""} ${t.argumentHint || ""} ${t.path} ${t.source}`.toLowerCase().includes(q),
    ),
  };
}

function metricCard(label: string, value: string, sub?: string, attr?: string): HTMLElement {
  const card = el("div", "gdc-metric", attr ? { [attr]: "" } : undefined);
  card.append(el("span", "gdc-metric-label", undefined, label));
  card.append(el("span", "gdc-metric-value", undefined, value));
  if (sub) card.append(el("span", "gdc-metric-sub", undefined, sub));
  return card;
}

export function createContextToolsPanel(api: DebugContextApi, shell: ShellLike): PanelHandle {
  const root = el("div", "gdc-panel", { "data-gdc-panel": "context-tools" });

  let sources: WorkspacePromptSources | null = null;
  let permissions: SessionPermissions | null = null;
  let query = "";
  let denied = false;
  let alertText = "";
  let loading = false;
  let requestSeq = 0;
  let disposed = false;

  // Header
  const head = el("div", "gdc-head");
  head.append(el("h3", "gdc-title", undefined, "Context Tools"));
  const refreshBtn = btn("Refresh", "gdc-btn", () => {
    void refresh();
  }, { "data-gdc-refresh": "context-tools" });
  head.append(refreshBtn);

  const alertBox = el("p", "gdc-alert", { role: "alert", "data-gdc-alert": "context-tools" });
  alertBox.hidden = true;

  // Search control
  const controls = el("div", "gdc-controls");
  const searchInput = el("input", "gdc-input", {
    type: "search",
    placeholder: "Filter instructions, skills, or templates…",
    "aria-label": "Filter context sources",
    "data-gdc-context-search": "",
  });
  controls.append(searchInput);

  // Permissions section
  const permSection = el("section", "gdc-section", { "data-gdc-permissions-section": "" });
  permSection.append(el("h4", "gdc-subtitle", undefined, "Session Permissions"));
  const permBadges = el("div", "gdc-badge-row", { "data-gdc-permissions-badges": "" });
  const permNote = el("p", "gdc-muted", { "data-gdc-permissions-note": "" });
  permSection.append(permBadges, permNote);

  // Budget summary section
  const budgetSection = el("section", "gdc-section", { "data-gdc-budget-section": "" });
  budgetSection.append(el("h4", "gdc-subtitle", undefined, "Context Budget Summary"));
  const budgetGrid = el("div", "gdc-metrics-grid", { "data-gdc-budget-grid": "" });
  const budgetCwd = el("p", "gdc-path", { "data-gdc-context-cwd": "" });
  budgetSection.append(budgetGrid, budgetCwd);

  // Instruction files section
  const agentsSection = el("section", "gdc-section", { "data-gdc-agents-section": "" });
  const agentsTitle = el("h4", "gdc-subtitle", undefined, "Instruction Files (AGENTS.md)");
  const agentsList = el("ul", "gdc-row-list", { "data-gdc-agents-list": "" });
  const agentsEmpty = el("p", "gdc-muted", { "data-gdc-agents-empty": "" }, "No instruction files found.");
  agentsSection.append(agentsTitle, agentsList, agentsEmpty);

  // Skills section
  const skillsSection = el("section", "gdc-section", { "data-gdc-skills-section": "" });
  const skillsTitle = el("h4", "gdc-subtitle", undefined, "Workspace Skills");
  const skillsList = el("ul", "gdc-row-list", { "data-gdc-skills-list": "" });
  const skillsEmpty = el("p", "gdc-muted", { "data-gdc-skills-empty": "" }, "No workspace skills found.");
  skillsSection.append(skillsTitle, skillsList, skillsEmpty);

  // Templates section
  const templatesSection = el("section", "gdc-section", { "data-gdc-templates-section": "" });
  const templatesTitle = el("h4", "gdc-subtitle", undefined, "Prompt Templates");
  const templatesList = el("ul", "gdc-row-list", { "data-gdc-templates-list": "" });
  const templatesEmpty = el("p", "gdc-muted", { "data-gdc-templates-empty": "" }, "No prompt templates found.");
  templatesSection.append(templatesTitle, templatesList, templatesEmpty);

  root.append(head, alertBox, controls, permSection, budgetSection, agentsSection, skillsSection, templatesSection);

  const syncControlsDisabled = () => {
    searchInput.disabled = denied;
    refreshBtn.disabled = denied || loading;
  };

  const paintPermissions = () => {
    if (denied || !permissions) {
      replaceAll(permBadges, el("span", denied ? "gdc-badge gdc-badge-err" : "gdc-badge", undefined, denied ? "Denied" : "Unknown"));
      permNote.textContent = denied
        ? "Session permissions unavailable while access is denied."
        : "Waiting for session permissions.";
      return;
    }
    const badges: HTMLElement[] = [
      el(
        "span",
        permissions.isOwner ? "gdc-badge gdc-badge-ok" : "gdc-badge",
        { "data-gdc-perm-owner": "" },
        permissions.isOwner ? "Owner" : "Member",
      ),
      el(
        "span",
        permissions.canSend ? "gdc-badge gdc-badge-ok" : "gdc-badge gdc-badge-warn",
        { "data-gdc-perm-send": "" },
        permissions.canSend ? "Can send" : "Read-only",
      ),
    ];
    if (permissions.person) {
      badges.push(el("span", "gdc-badge", { "data-gdc-perm-person": "" }, permissions.person));
    }
    replaceAll(permBadges, ...badges);
    permNote.textContent = permissions.readOnly
      ? "This PiG Roam session is currently read-only."
      : "This PiG Roam session allows sending prompts and inspecting workspace context.";
  };

  const paintBudget = () => {
    const budget = summarizeContextBudget(denied ? null : sources);
    const activeModel = typeof shell.getState?.()?.activeModel === "string" ? (shell.getState().activeModel as string) : "";
    if (denied || !sources) {
      replaceAll(
        budgetGrid,
        metricCard("Instructions", "—"),
        metricCard("Est. Tokens", "—"),
        metricCard("Skills", "—"),
        metricCard("Templates", "—"),
      );
      budgetCwd.textContent = "";
      return;
    }
    replaceAll(
      budgetGrid,
      metricCard(
        "Instructions",
        String(budget.agentsCount),
        formatBytes(budget.totalAgentsBytes),
        "data-gdc-budget-agents",
      ),
      metricCard(
        "Est. Tokens",
        `~${NUMBER_FORMAT.format(budget.estimatedAgentsTokens)}`,
        activeModel ? `Model: ${activeModel}` : "Instruction bytes / 4",
        "data-gdc-budget-tokens",
      ),
      metricCard("Skills", String(budget.skillsCount), undefined, "data-gdc-budget-skills"),
      metricCard("Templates", String(budget.templatesCount), undefined, "data-gdc-budget-templates"),
    );
    budgetCwd.textContent = sources.cwd ? `Workspace: ${sources.cwd}` : "";
  };

  const paintLists = () => {
    if (denied || !sources) {
      replaceAll(agentsList);
      replaceAll(skillsList);
      replaceAll(templatesList);
      agentsEmpty.hidden = false;
      skillsEmpty.hidden = false;
      templatesEmpty.hidden = false;
      const msg = denied ? "Unavailable while access is denied." : "No prompt sources loaded.";
      agentsEmpty.textContent = msg;
      skillsEmpty.textContent = msg;
      templatesEmpty.textContent = msg;
      return;
    }

    const filtered = filterPromptSources(sources, query);

    if (filtered.agentsFiles.length === 0) {
      replaceAll(agentsList);
      agentsEmpty.hidden = false;
      agentsEmpty.textContent = query ? "No instruction files match filter." : "No AGENTS.md / CLAUDE.md files found.";
    } else {
      agentsEmpty.hidden = true;
      replaceAll(
        agentsList,
        ...filtered.agentsFiles.map((f) => {
          const li = el("li", "gdc-list-item", { "data-gdc-agent-row": f.name });
          const top = el("div", "gdc-row");
          top.append(
            el("span", "", undefined, f.name),
            el("span", "gdc-badge", undefined, `${f.source} · ${formatBytes(f.bytes)}`),
          );
          li.append(top, el("span", "gdc-path", undefined, f.path));
          return li;
        }),
      );
    }

    if (filtered.skills.length === 0) {
      replaceAll(skillsList);
      skillsEmpty.hidden = false;
      skillsEmpty.textContent = query ? "No workspace skills match filter." : "No workspace skills found.";
    } else {
      skillsEmpty.hidden = true;
      replaceAll(
        skillsList,
        ...filtered.skills.map((s) => {
          const li = el("li", "gdc-list-item", { "data-gdc-skill-row": s.name });
          const top = el("div", "gdc-row");
          const badges = el("div", "gdc-badge-row");
          badges.append(el("span", "gdc-badge", undefined, s.source));
          if (s.disableModelInvocation) {
            badges.append(el("span", "gdc-badge gdc-badge-warn", undefined, "manual only"));
          }
          top.append(el("span", "", undefined, s.name), badges);
          li.append(top);
          if (s.description) li.append(el("span", "gdc-muted", undefined, s.description));
          li.append(el("span", "gdc-path", undefined, s.path));
          return li;
        }),
      );
    }

    if (filtered.templates.length === 0) {
      replaceAll(templatesList);
      templatesEmpty.hidden = false;
      templatesEmpty.textContent = query ? "No prompt templates match filter." : "No prompt templates found.";
    } else {
      templatesEmpty.hidden = true;
      replaceAll(
        templatesList,
        ...filtered.templates.map((t) => {
          const li = el("li", "gdc-list-item", { "data-gdc-template-row": t.name });
          const top = el("div", "gdc-row");
          top.append(
            el("span", "", undefined, t.argumentHint ? `${t.name} ${t.argumentHint}` : t.name),
            el("span", "gdc-badge", undefined, t.source),
          );
          li.append(top);
          if (t.description) li.append(el("span", "gdc-muted", undefined, t.description));
          li.append(el("span", "gdc-path", undefined, t.path));
          return li;
        }),
      );
    }
  };

  const paint = () => {
    alertBox.textContent = alertText;
    alertBox.hidden = !alertText;
    syncControlsDisabled();
    paintPermissions();
    paintBudget();
    paintLists();
  };

  const clearState = () => {
    sources = null;
    permissions = null;
  };

  const onSearchInput = () => {
    query = searchInput.value || "";
    paintLists();
  };
  searchInput.addEventListener("input", onSearchInput);

  const refresh = async (): Promise<void> => {
    if (disposed) return;
    const seq = ++requestSeq;
    loading = true;
    syncControlsDisabled();

    const rawCwd = shell.getState?.()?.cwd;
    const cwd = typeof rawCwd === "string" ? rawCwd.trim() : "";

    try {
      const [sourcesRes, permRes] = await Promise.all([
        api.fetchPromptSources(cwd || undefined),
        api.fetchSessionPermissions(),
      ]);
      if (disposed || seq !== requestSeq) return;
      denied = false;
      alertText = "";
      sources = sourcesRes;
      permissions = permRes;
    } catch (err) {
      if (disposed || seq !== requestSeq) return;
      if (isAuthRefusal(err)) {
        denied = true;
        clearState();
        alertText = errorTextOf(err, "Access denied to PiG Roam workspace context.");
      } else {
        alertText = errorTextOf(err, "Failed to load PiG Roam context sources.");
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
      searchInput.removeEventListener("input", onSearchInput);
    },
  };
}

export function renderContextToolsPanel(container: HTMLElement, api: DebugContextApi, shell: ShellLike): () => void {
  const handle = createContextToolsPanel(api, shell);
  replaceAll(container, handle.element);
  return () => handle.dispose();
}
