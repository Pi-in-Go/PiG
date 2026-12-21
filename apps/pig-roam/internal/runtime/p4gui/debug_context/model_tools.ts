// Model Tools capability matrix panel for @pig-roam/gui-debug-context.
// Compares available models (/api/models) and enabled coding tools policy (/api/tools),
// with filtering by reasoning, images, minimum context window, provider, and text search.

import type { DebugContextApi } from "./api_client.ts";
import {
  btn,
  el,
  errorTextOf,
  formatContextWindow,
  isAuthRefusal,
  replaceAll,
  type PanelHandle,
  type ServerModelOption,
  type ToolsPolicy,
} from "./types.ts";

export interface ModelFilterOptions {
  readonly provider?: string;
  readonly query?: string;
  readonly reasoningOnly?: boolean;
  readonly imagesOnly?: boolean;
  readonly minContextWindow?: number;
}

const TOOL_ROWS: ReadonlyArray<{ readonly key: keyof ToolsPolicy; readonly label: string; readonly note?: string }> = [
  { key: "read", label: "Read files" },
  { key: "write", label: "Write files" },
  { key: "edit", label: "Edit files" },
  { key: "bash", label: "Run commands", note: "Can also change files." },
  { key: "mcp", label: "MCP tools" },
];

/** Extracts numeric context window token count, falling back to parsing labels like "200K" or "1M". */
export function parseContextTokens(model: ServerModelOption): number {
  if (typeof model.contextWindow === "number" && Number.isFinite(model.contextWindow) && model.contextWindow > 0) {
    return model.contextWindow;
  }
  const raw = (model.context || "").trim().toUpperCase().replace(/,/g, "");
  const match = raw.match(/^(\d+(?:\.\d+)?)\s*([KMB])?/);
  if (!match) return 0;
  const num = Number(match[1]);
  if (!Number.isFinite(num) || num <= 0) return 0;
  const suffix = match[2];
  if (suffix === "M") return Math.round(num * 1_000_000);
  if (suffix === "K") return Math.round(num * 1000);
  if (suffix === "B") return Math.round(num * 1_000_000_000);
  return Math.round(num);
}

/** Pure filter helper for the model capability matrix. */
export function filterModels(
  models: readonly ServerModelOption[],
  opts: ModelFilterOptions = {},
): ServerModelOption[] {
  const provider = (opts.provider || "").trim().toLowerCase();
  const query = (opts.query || "").trim().toLowerCase();
  const minCtx = typeof opts.minContextWindow === "number" && Number.isFinite(opts.minContextWindow)
    ? opts.minContextWindow
    : 0;

  return models.filter((m) => {
    if (provider && provider !== "all" && (m.provider || "").trim().toLowerCase() !== provider) {
      return false;
    }
    if (opts.reasoningOnly && !m.thinking) return false;
    if (opts.imagesOnly && !m.images) return false;
    if (minCtx > 0 && parseContextTokens(m) < minCtx) return false;
    if (query) {
      const hay = `${m.id || ""} ${m.provider || ""} ${m.model || ""}`.toLowerCase();
      if (!hay.includes(query)) return false;
    }
    return true;
  });
}

export function createModelToolsPanel(api: DebugContextApi): PanelHandle {
  const root = el("div", "gdc-panel", { "data-gdc-panel": "model-tools" });

  let models: readonly ServerModelOption[] = [];
  let defaultModel = "";
  let policy: ToolsPolicy | null = null;
  let providerFilter = "all";
  let query = "";
  let minContext = 0;
  let reasoningOnly = false;
  let imagesOnly = false;
  let denied = false;
  let alertText = "";
  let loading = false;
  let requestSeq = 0;
  let disposed = false;

  // Header
  const head = el("div", "gdc-head");
  const titleWrap = el("div", "gdc-badge-row");
  titleWrap.append(el("h3", "gdc-title", undefined, "Model Tools"));
  const modelCountBadge = el("span", "gdc-badge", { "data-gdc-model-count": "" }, "0 models");
  titleWrap.append(modelCountBadge);
  const refreshBtn = btn("Refresh", "gdc-btn", () => {
    void refresh();
  }, { "data-gdc-refresh": "model-tools" });
  head.append(titleWrap, refreshBtn);

  const alertBox = el("p", "gdc-alert", { role: "alert", "data-gdc-alert": "model-tools" });
  alertBox.hidden = true;

  // Enabled coding tools policy section
  const policySection = el("section", "gdc-section", { "data-gdc-tools-policy": "" });
  policySection.append(el("h4", "gdc-subtitle", undefined, "Enabled Coding Tools Policy"));
  const policyList = el("ul", "gdc-row-list", { "data-gdc-tools-list": "" });
  policySection.append(policyList);

  // Model capability matrix section
  const matrixSection = el("section", "gdc-section", { "data-gdc-models-section": "" });
  matrixSection.append(el("h4", "gdc-subtitle", undefined, "Model Capability Matrix"));

  const controls = el("div", "gdc-controls");
  const providerSelect = el("select", "gdc-select", {
    "aria-label": "Filter models by provider",
    "data-gdc-model-provider": "",
  });

  const minContextSelect = el("select", "gdc-select", {
    "aria-label": "Filter models by minimum context window",
    "data-gdc-model-context": "",
  });
  for (const [val, label] of [
    ["0", "Any context"],
    ["32000", ">= 32K"],
    ["64000", ">= 64K"],
    ["128000", ">= 128K"],
    ["200000", ">= 200K"],
    ["1000000", ">= 1M"],
  ] as const) {
    const opt = el("option", "", undefined, label);
    opt.value = val;
    minContextSelect.appendChild(opt);
  }

  const searchInput = el("input", "gdc-input", {
    type: "search",
    placeholder: "Search model or provider…",
    "aria-label": "Search models",
    "data-gdc-model-search": "",
  });

  const toggles = el("div", "gdc-controls");
  const reasoningLabel = el("label", "gdc-check-label");
  const reasoningCheck = el("input", "", {
    type: "checkbox",
    "data-gdc-filter-reasoning": "",
  });
  reasoningLabel.append(reasoningCheck, "Reasoning only");

  const imagesLabel = el("label", "gdc-check-label");
  const imagesCheck = el("input", "", {
    type: "checkbox",
    "data-gdc-filter-images": "",
  });
  imagesLabel.append(imagesCheck, "Images only");

  toggles.append(reasoningLabel, imagesLabel);
  controls.append(providerSelect, minContextSelect, searchInput);

  const tableWrap = el("div", "gdc-table-wrap");
  const table = el("table", "gdc-table", { "data-gdc-models-table": "" });
  const thead = el("thead");
  const headRow = el("tr");
  for (const col of ["Model", "Provider", "Context", "Max Out", "Reasoning", "Images"]) {
    headRow.appendChild(el("th", "", undefined, col));
  }
  thead.appendChild(headRow);
  const tbody = el("tbody", "", { "data-gdc-models-tbody": "" });
  table.append(thead, tbody);
  tableWrap.appendChild(table);

  const modelsEmpty = el("p", "gdc-muted", { "data-gdc-models-empty": "" }, "No models loaded.");
  matrixSection.append(controls, toggles, tableWrap, modelsEmpty);

  root.append(head, alertBox, policySection, matrixSection);

  const syncControlsDisabled = () => {
    providerSelect.disabled = denied;
    minContextSelect.disabled = denied;
    searchInput.disabled = denied;
    reasoningCheck.disabled = denied;
    imagesCheck.disabled = denied;
    refreshBtn.disabled = denied || loading;
  };

  const paintProviderOptions = () => {
    const providers = Array.from(
      new Set(models.map((m) => (m.provider || "").trim()).filter(Boolean)),
    ).sort((a, b) => a.localeCompare(b));

    const prev = providerFilter;
    const options: HTMLElement[] = [];
    const allOpt = el("option", "", undefined, "All providers");
    allOpt.value = "all";
    options.push(allOpt);

    for (const p of providers) {
      const opt = el("option", "", undefined, p);
      opt.value = p;
      options.push(opt);
    }
    replaceAll(providerSelect, ...options);
    if (prev !== "all" && providers.includes(prev)) {
      providerSelect.value = prev;
    } else {
      providerFilter = "all";
      providerSelect.value = "all";
    }
  };

  const paintPolicy = () => {
    if (denied || !policy) {
      const msg = denied ? "Coding tools policy unavailable while access is denied." : "Policy not loaded.";
      replaceAll(policyList, el("li", "gdc-muted", undefined, msg));
      return;
    }
    const items = TOOL_ROWS.map((row) => {
      const enabled = Boolean(policy![row.key]);
      const li = el("li", "gdc-list-item", { "data-gdc-tool-row": row.key });
      const top = el("div", "gdc-row");
      top.append(
        el("span", "", undefined, row.label),
        el(
          "span",
          enabled ? "gdc-badge gdc-badge-ok" : "gdc-badge",
          { "data-gdc-tool-state": enabled ? "enabled" : "disabled" },
          enabled ? "Enabled" : "Disabled",
        ),
      );
      li.append(top);
      if (row.note) li.append(el("span", "gdc-muted", undefined, row.note));
      return li;
    });
    replaceAll(policyList, ...items);
  };

  const paintModels = () => {
    if (denied) {
      replaceAll(tbody);
      modelCountBadge.textContent = "0 models";
      modelsEmpty.hidden = false;
      modelsEmpty.textContent = "Models unavailable while access is denied.";
      return;
    }
    const visible = filterModels(models, {
      provider: providerFilter,
      query,
      reasoningOnly,
      imagesOnly,
      minContextWindow: minContext,
    });
    modelCountBadge.textContent = `${visible.length} of ${models.length} models`;
    if (visible.length === 0) {
      replaceAll(tbody);
      modelsEmpty.hidden = false;
      modelsEmpty.textContent = models.length === 0 ? "No models discovered." : "No models match the active filters.";
      return;
    }
    modelsEmpty.hidden = true;
    const rows = visible.map((m) => {
      const tr = el("tr", "", { "data-gdc-model-row": m.id });
      const idCell = el("td", "gdc-mono");
      idCell.append(m.model || m.id);
      if (defaultModel && m.id === defaultModel) {
        idCell.append(" ", el("span", "gdc-badge gdc-badge-ok", undefined, "default"));
      }
      const reasoningCell = el("td");
      reasoningCell.appendChild(
        el("span", m.thinking ? "gdc-badge gdc-badge-ok" : "gdc-badge", undefined, m.thinking ? "Yes" : "No"),
      );
      const imagesCell = el("td");
      imagesCell.appendChild(
        el("span", m.images ? "gdc-badge gdc-badge-ok" : "gdc-badge", undefined, m.images ? "Yes" : "No"),
      );
      tr.append(
        idCell,
        el("td", "", undefined, m.provider || "—"),
        el("td", "gdc-mono", undefined, formatContextWindow(m.contextWindow, m.context)),
        el("td", "gdc-mono", undefined, m.maxOut || "—"),
        reasoningCell,
        imagesCell,
      );
      return tr;
    });
    replaceAll(tbody, ...rows);
  };

  const paint = () => {
    alertBox.textContent = alertText;
    alertBox.hidden = !alertText;
    syncControlsDisabled();
    paintProviderOptions();
    paintPolicy();
    paintModels();
  };

  const clearState = () => {
    models = [];
    defaultModel = "";
    policy = null;
  };

  const onProviderChange = () => {
    providerFilter = providerSelect.value || "all";
    paintModels();
  };
  const onContextChange = () => {
    const parsed = Number(minContextSelect.value);
    minContext = Number.isFinite(parsed) && parsed > 0 ? parsed : 0;
    paintModels();
  };
  const onSearchInput = () => {
    query = searchInput.value || "";
    paintModels();
  };
  const onReasoningChange = () => {
    reasoningOnly = Boolean(reasoningCheck.checked);
    paintModels();
  };
  const onImagesChange = () => {
    imagesOnly = Boolean(imagesCheck.checked);
    paintModels();
  };

  providerSelect.addEventListener("change", onProviderChange);
  minContextSelect.addEventListener("change", onContextChange);
  searchInput.addEventListener("input", onSearchInput);
  reasoningCheck.addEventListener("change", onReasoningChange);
  imagesCheck.addEventListener("change", onImagesChange);

  const refresh = async (): Promise<void> => {
    if (disposed) return;
    const seq = ++requestSeq;
    loading = true;
    syncControlsDisabled();

    try {
      const [modelsRes, policyRes] = await Promise.all([
        api.fetchModels(),
        api.fetchToolsPolicy(),
      ]);
      if (disposed || seq !== requestSeq) return;
      denied = false;
      alertText = "";
      models = modelsRes.models;
      defaultModel = modelsRes.defaultModel;
      policy = policyRes;
    } catch (err) {
      if (disposed || seq !== requestSeq) return;
      if (isAuthRefusal(err)) {
        denied = true;
        clearState();
        alertText = errorTextOf(err, "Access denied to PiG Roam model and tool capabilities.");
      } else {
        alertText = errorTextOf(err, "Failed to load PiG Roam model capabilities.");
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
      providerSelect.removeEventListener("change", onProviderChange);
      minContextSelect.removeEventListener("change", onContextChange);
      searchInput.removeEventListener("input", onSearchInput);
      reasoningCheck.removeEventListener("change", onReasoningChange);
      imagesCheck.removeEventListener("change", onImagesChange);
    },
  };
}

export function renderModelToolsPanel(container: HTMLElement, api: DebugContextApi): () => void {
  const handle = createModelToolsPanel(api);
  replaceAll(container, handle.element);
  return () => handle.dispose();
}
