// Per-session settings panel/drawer wired strictly to verified internal/server routes:
// - GET   /api/sessions/defaults?workspace=<ws>
// - POST  /api/sessions/defaults                 { workspace, name, defaults: { model, location, shared, opensWith } }
// - PATCH /api/sessions/defaults                 { workspace, thing, model?, location?, shared? }
// - GET   /api/mcp/servers?cwd=<cwd>
// - POST  /api/mcp/servers/{encodedId}/toggle    { enabled, scope, cwd }
// Zero invented fields. Strictly fail-closed on 401/403 (clears state, role="alert", disables controls).

import { createIcon, el, iconButton } from "./dom.ts";
import {
  type CodingShellLike,
  type DiscoveredModelOption,
  errorTextOf,
  isAuthRefusal,
  type LocationPayload,
  type MCPServerInfo,
  type ModelChoicePayload,
  MSG,
  type SessionDefaultsResponse,
  type SessionDefaultsValue,
} from "./types.ts";

export interface SessionSettingsState {
  readonly workspace: string;
  readonly cwd: string;
  readonly loading: boolean;
  readonly saving: boolean;
  readonly authDenied: boolean;
  readonly error: string | null;
  readonly statusMessage: string | null;
  readonly defaultsSnap: SessionDefaultsResponse | null;
  readonly models: readonly DiscoveredModelOption[];
  readonly mcpServers: readonly MCPServerInfo[];
  readonly busyServerId: string | null;
}

export interface SessionDefaultsPatchPayload {
  readonly model?: ModelChoicePayload | null;
  readonly location?: LocationPayload | null;
  readonly shared?: boolean;
}

export interface SessionSettingsStore {
  getState(): SessionSettingsState;
  load(): Promise<void>;
  saveDefaults(patch: SessionDefaultsPatchPayload): Promise<void>;
  createDefaults(name: string, defaults: SessionDefaultsValue): Promise<void>;
  toggleMCPServer(server: MCPServerInfo, enabled: boolean): Promise<void>;
  dispose(): void;
}

function jsonHeaders(): Record<string, string> {
  return { "Content-Type": "application/json" };
}

export function createSessionSettingsStore(
  shell: CodingShellLike,
  opts: { workspace: string; cwd?: string },
  onChange: () => void
): SessionSettingsStore {
  const workspace = opts.workspace || "";
  const cwd = opts.cwd || "";
  let loading = false;
  let saving = false;
  let authDenied = false;
  let error: string | null = null;
  let statusMessage: string | null = null;
  let defaultsSnap: SessionDefaultsResponse | null = null;
  let models: DiscoveredModelOption[] = [];
  let mcpServers: MCPServerInfo[] = [];
  let busyServerId: string | null = null;
  /** The read under way, and how many changes were saved here: a read asked before one is asked again. */
  let reading = 0;
  let changes = 0;
  let disposed = false;

  const notify = () => {
    if (!disposed) onChange();
  };

  const failClosed = (err: unknown) => {
    authDenied = true;
    error = errorTextOf(err, "Access denied.");
    statusMessage = null;
    defaultsSnap = null;
    models = [];
    mcpServers = [];
    loading = false;
    saving = false;
    busyServerId = null;
    reading += 1;
    notify();
  };

  // The agent connects to the servers when it works, so whether they answer is asked for apart from the list.
  const checkMCPServers = async (): Promise<void> => {
    if (!mcpServers.some((s) => s.enabled && s.status === "unchecked")) return;
    const read = reading;
    const before = changes;
    try {
      const res = await shell.apiFetch!<{ servers?: MCPServerInfo[] }>("/api/mcp/servers/check", {
        method: "POST",
        headers: jsonHeaders(),
        body: JSON.stringify(cwd ? { cwd } : {}),
      });
      if (read !== reading || before !== changes || disposed || !Array.isArray(res?.servers)) return;
      mcpServers = [...res.servers];
      notify();
    } catch {
      // They stay as they are listed: not checked.
    }
  };

  const load = async (): Promise<void> => {
    if (typeof shell.apiFetch !== "function") {
      const st = shell.getState?.() || {};
      mcpServers = Array.isArray(st.mcpServers) ? [...st.mcpServers] : [];
      notify();
      return;
    }

    const read = ++reading;
    const before = changes;
    loading = true;
    error = null;
    statusMessage = null;
    notify();

    try {
      const defaultsPath = workspace
        ? `/api/sessions/defaults?workspace=${encodeURIComponent(workspace)}`
        : "/api/sessions/defaults";
      const mcpPath = cwd
        ? `/api/mcp/servers?cwd=${encodeURIComponent(cwd)}`
        : "/api/mcp/servers";

      const [defRes, mcpRes] = await Promise.all([
        shell.apiFetch<SessionDefaultsResponse>(defaultsPath),
        shell.apiFetch<{ servers?: MCPServerInfo[] }>(mcpPath),
      ]);
      if (read !== reading || disposed) return;
      if (before !== changes) return load();

      authDenied = false;
      defaultsSnap = defRes && typeof defRes === "object" ? defRes : null;
      models = Array.isArray(defRes?.models) ? [...defRes.models] : [];
      mcpServers = Array.isArray(mcpRes?.servers) ? [...mcpRes.servers] : [];
      loading = false;
      notify();
      void checkMCPServers();
    } catch (err) {
      if (read !== reading || disposed) return;
      if (isAuthRefusal(err)) {
        failClosed(err);
        return;
      }
      loading = false;
      error = errorTextOf(err, "Failed to load session settings.");
      notify();
    }
  };

  const saveDefaults = async (patch: SessionDefaultsPatchPayload): Promise<void> => {
    if (authDenied || saving || !defaultsSnap?.thing || typeof shell.apiFetch !== "function") return;
    saving = true;
    error = null;
    statusMessage = null;
    notify();

    const body: Record<string, unknown> = {
      workspace: defaultsSnap.workspace || workspace,
      thing: defaultsSnap.thing,
    };
    if (patch.model !== undefined) body.model = patch.model;
    if (patch.location !== undefined) body.location = patch.location;
    if (patch.shared !== undefined) body.shared = patch.shared;

    try {
      const updated = await shell.apiFetch<SessionDefaultsResponse>("/api/sessions/defaults", {
        method: "PATCH",
        headers: jsonHeaders(),
        body: JSON.stringify(body),
      });
      if (updated && typeof updated === "object") {
        defaultsSnap = { ...updated, models: updated.models ?? models };
      }
      saving = false;
      changes += 1;
      statusMessage = MSG.sessionDefaultsSaved;
      notify();
    } catch (err) {
      if (isAuthRefusal(err)) {
        failClosed(err);
        return;
      }
      saving = false;
      error = errorTextOf(err, "Failed to save session defaults.");
      notify();
    }
  };

  const createDefaults = async (name: string, defaults: SessionDefaultsValue): Promise<void> => {
    if (authDenied || saving || typeof shell.apiFetch !== "function") return;
    saving = true;
    error = null;
    statusMessage = null;
    notify();

    try {
      const created = await shell.apiFetch<SessionDefaultsResponse>("/api/sessions/defaults", {
        method: "POST",
        headers: jsonHeaders(),
        body: JSON.stringify({
          workspace: defaultsSnap?.workspace || workspace,
          name: name.trim(),
          defaults: {
            model: defaults.model,
            location: defaults.location,
            shared: defaults.shared,
            opensWith: defaults.opensWith,
          },
        }),
      });
      if (created && typeof created === "object") {
        defaultsSnap = { ...created, models: created.models ?? models };
      }
      saving = false;
      changes += 1;
      statusMessage = MSG.sessionDefaultsSaved;
      notify();
    } catch (err) {
      if (isAuthRefusal(err)) {
        failClosed(err);
        return;
      }
      saving = false;
      error = errorTextOf(err, "Failed to create session defaults.");
      notify();
    }
  };

  const toggleMCPServer = async (server: MCPServerInfo, enabled: boolean): Promise<void> => {
    if (authDenied || busyServerId !== null || typeof shell.apiFetch !== "function") return;
    busyServerId = server.id;
    error = null;
    statusMessage = null;
    notify();

    try {
      const res = await shell.apiFetch<{ ok?: boolean; servers?: MCPServerInfo[] }>(
        `/api/mcp/servers/${encodeURIComponent(server.id)}/toggle`,
        {
          method: "POST",
          headers: jsonHeaders(),
          body: JSON.stringify({
            enabled,
            scope: server.scope,
            cwd,
          }),
        }
      );
      if (Array.isArray(res?.servers)) {
        mcpServers = [...res.servers];
      } else {
        mcpServers = mcpServers.map((s) => (s.id === server.id ? { ...s, enabled } : s));
      }
      busyServerId = null;
      changes += 1;
      notify();
      void checkMCPServers();
    } catch (err) {
      if (isAuthRefusal(err)) {
        failClosed(err);
        return;
      }
      busyServerId = null;
      error = errorTextOf(err, "Failed to toggle MCP server.");
      notify();
    }
  };

  return {
    getState() {
      return {
        workspace,
        cwd,
        loading,
        saving,
        authDenied,
        error,
        statusMessage,
        defaultsSnap,
        models,
        mcpServers,
        busyServerId,
      };
    },
    load,
    saveDefaults,
    createDefaults,
    toggleMCPServer,
    dispose() {
      disposed = true;
    },
  };
}

export interface SessionSettingsThingItem {
  readonly id: string;
  readonly name: string;
  readonly kind: string;
  readonly kindTitle?: string;
  readonly disabled?: boolean;
}

export interface SessionSettingsViewOptions {
  store: SessionSettingsStore;
  /** Optional session things rendered with project-face kind groups (Wave 19C 992d4b2ea / 8c9aa787a). */
  things?: readonly SessionSettingsThingItem[];
  inheritThings?: boolean;
  onChangeInheritThings?: (next: boolean) => void;
  onOpenThing?: (thing: SessionSettingsThingItem) => void;
  onShare?: () => void;
  onClose?: () => void;
}

const DEFAULTS_FIELDS = [
  "provider",
  "model",
  "thinking",
  "machine",
  "folder",
  "name",
] as const;

/** The defaults each drawn form was filled from. */
const filledFrom = new WeakMap<HTMLElement, SessionDefaultsResponse | null>();

/**
 * Copies what was typed in form `prev` into `next`, both drawn from the same stored defaults: a save that failed, or a
 * server switched below, leaves the typed values. New defaults from the server show as they are.
 */
export function carryDefaultsForm(prev: HTMLElement | undefined, next: HTMLElement, store: SessionSettingsStore): void {
  const snap = store.getState().defaultsSnap;
  filledFrom.set(next, snap);
  if (!prev || !snap || filledFrom.get(prev) !== snap) return;
  for (const field of DEFAULTS_FIELDS) {
    const selector = `[data-coding-defaults-${field}]`;
    const from = prev.querySelector<HTMLInputElement>(selector);
    const to = next.querySelector<HTMLInputElement>(selector);
    if (from && to) to.value = from.value;
  }
  const shared = prev.querySelector<HTMLInputElement>("[data-coding-defaults-shared]");
  const sharedNow = next.querySelector<HTMLInputElement>("[data-coding-defaults-shared]");
  if (shared && sharedNow) sharedNow.checked = shared.checked;
}

export function renderSessionSettings(opts: SessionSettingsViewOptions): HTMLElement {
  const { store } = opts;
  const st = store.getState();

  const root = el("section", {
    className: "pgc-session-settings",
    attrs: { "aria-label": MSG.sessionSettingsTitle },
    dataset: { codingSessionSettings: st.workspace || "global" },
  });

  const head = el("div", {
    className: "pgc-settings-head pgc-session-settings-head",
    children: [
      createIcon("settings"),
      el("h3", { className: "pgc-settings-title", text: MSG.sessionSettingsTitle }),
      opts.onClose
        ? iconButton({
            icon: "close",
            label: MSG.close,
            attrs: { "data-coding-session-settings-close": "" },
            onClick: () => opts.onClose?.(),
          })
        : null,
    ],
  });
  root.appendChild(head);

  if (st.error) {
    root.appendChild(
      el("div", {
        className: "pgc-error-line",
        attrs: { role: "alert" },
        dataset: { codingSessionSettingsAlert: st.authDenied ? "auth" : "error" },
        text: st.error,
      })
    );
  }

  if (st.statusMessage) {
    root.appendChild(
      el("div", {
        className: "pgc-muted pgc-settings-status",
        dataset: { codingSessionSettingsStatus: "" },
        text: st.statusMessage,
      })
    );
  }

  // --- Section 1: Workspace Session Defaults (/api/sessions/defaults) ---
  const defSection = el("div", {
    className: "pgc-settings-list",
    dataset: { codingSessionDefaults: "" },
  });
  const defHeader = el("div", {
    className: "pgc-session-settings-subhead",
    children: [el("h4", { className: "pgc-side-heading", text: MSG.sessionDefaults })],
  });
  if (st.defaultsSnap) {
    const scopeLabel = st.defaultsSnap.here
      ? MSG.sessionDefaultsScopeHere
      : st.defaultsSnap.first
        ? MSG.sessionDefaultsScopeFirst
        : MSG.sessionDefaultsScopeInherited;
    defHeader.appendChild(el("span", { className: "pgc-badge", text: scopeLabel }));
  }
  defSection.appendChild(defHeader);

  if (st.loading && !st.defaultsSnap) {
    defSection.appendChild(el("div", { className: "pgc-muted", text: MSG.loading }));
  } else if (st.authDenied) {
    defSection.appendChild(el("div", { className: "pgc-muted", text: MSG.sessionDefaultsNoEdit }));
  } else if (!st.defaultsSnap) {
    defSection.appendChild(el("div", { className: "pgc-muted", text: MSG.sessionDefaultsNone }));
  } else {
    const snap = st.defaultsSnap;
    const canModify = Boolean(snap.canEdit && snap.thing) && !st.authDenied && !st.saving;
    const canCreate = Boolean(snap.mayMake && !snap.here) && !st.authDenied && !st.saving;
    const controlsDisabled = !canModify && !canCreate;

    const form = el("form", {
      className: "pgc-settings-row",
      dataset: { codingDefaultsForm: "" },
    });

    const providerInput = el("input", {
      className: "pgc-input",
      attrs: {
        type: "text",
        "aria-label": MSG.sessionDefaultsProvider,
        placeholder: "provider",
        ...(controlsDisabled ? { disabled: true } : {}),
      },
      dataset: { codingDefaultsProvider: "" },
    });
    providerInput.value = snap.defaults.model?.provider || "";

    const modelInput = el("input", {
      className: "pgc-input",
      attrs: {
        type: "text",
        "aria-label": MSG.sessionDefaultsModel,
        placeholder: "model",
        ...(controlsDisabled ? { disabled: true } : {}),
      },
      dataset: { codingDefaultsModel: "" },
    });
    modelInput.value = snap.defaults.model?.model || "";

    const thinkingInput = el("input", {
      className: "pgc-input",
      attrs: {
        type: "text",
        "aria-label": MSG.sessionDefaultsThinking,
        placeholder: "thinking",
        ...(controlsDisabled ? { disabled: true } : {}),
      },
      dataset: { codingDefaultsThinking: "" },
    });
    thinkingInput.value = snap.defaults.model?.thinking || "";

    const machineSelect = el("select", {
      className: "pgc-select",
      attrs: {
        "aria-label": MSG.sessionDefaultsMachine,
        ...(controlsDisabled ? { disabled: true } : {}),
      },
      dataset: { codingDefaultsMachine: "" },
    });
    const emptyOpt = el("option", { attrs: { value: "" }, text: "Default" });
    machineSelect.appendChild(emptyOpt);
    for (const m of snap.machines || []) {
      const opt = el("option", { attrs: { value: m.thing }, text: m.name || m.thing });
      if (snap.defaults.location?.machine === m.thing) opt.selected = true;
      machineSelect.appendChild(opt);
    }
    machineSelect.value = snap.defaults.location?.machine || "";

    const folderInput = el("input", {
      className: "pgc-input",
      attrs: {
        type: "text",
        "aria-label": MSG.sessionDefaultsFolder,
        placeholder: "/path/to/folder",
        ...(controlsDisabled ? { disabled: true } : {}),
      },
      dataset: { codingDefaultsFolder: "" },
    });
    folderInput.value = snap.defaults.location?.folder || "";

    const sharedChk = el("input", {
      attrs: {
        type: "checkbox",
        "aria-label": MSG.sessionDefaultsShared,
        ...(controlsDisabled ? { disabled: true } : {}),
      },
      dataset: { codingDefaultsShared: "" },
    });
    sharedChk.checked = Boolean(snap.defaults.shared);

    if (st.models.length > 0) {
      const quickModelSel = el("select", {
        className: "pgc-select",
        attrs: {
          "aria-label": "Discovered models",
          ...(controlsDisabled ? { disabled: true } : {}),
        },
        dataset: { codingDefaultsModelPick: "" },
      });
      quickModelSel.appendChild(el("option", { attrs: { value: "" }, text: "Select discovered model…" }));
      for (const optModel of st.models) {
        const opt = el("option", {
          attrs: { value: `${optModel.provider}\t${optModel.model}` },
          text: `${optModel.provider} / ${optModel.model}`,
        });
        quickModelSel.appendChild(opt);
      }
      quickModelSel.addEventListener("change", () => {
        const [prov, mod] = quickModelSel.value.split("\t");
        if (prov) providerInput.value = prov;
        if (mod) modelInput.value = mod;
      });
      form.appendChild(quickModelSel);
    }

    form.append(
      el("label", { className: "pgc-settings-label", text: MSG.sessionDefaultsProvider }),
      providerInput,
      el("label", { className: "pgc-settings-label", text: MSG.sessionDefaultsModel }),
      modelInput,
      el("label", { className: "pgc-settings-label", text: MSG.sessionDefaultsThinking }),
      thinkingInput,
      el("label", { className: "pgc-settings-label", text: MSG.sessionDefaultsMachine }),
      machineSelect,
      el("label", { className: "pgc-settings-label", text: MSG.sessionDefaultsFolder }),
      folderInput,
      el("label", {
        className: "pgc-settings-toggle",
        children: [el("span", { className: "pgc-settings-label", text: MSG.sessionDefaultsShared }), sharedChk],
      })
    );

    const readModel = (): ModelChoicePayload | null => {
      const provider = providerInput.value.trim();
      const model = modelInput.value.trim();
      const thinking = thinkingInput.value.trim();
      if (!provider && !model) return null;
      return { provider, model, thinking };
    };

    const readLocation = (): LocationPayload | null => {
      const machine = machineSelect.value.trim();
      const folder = folderInput.value.trim();
      if (!machine && !folder) return null;
      return { machine, folder };
    };

    if (snap.canEdit && snap.thing) {
      const saveBtn = el("button", {
        className: "pgc-btn pgc-btn-primary",
        attrs: { type: "submit", ...(canModify ? {} : { disabled: true }) },
        dataset: { codingDefaultsSave: "" },
        text: MSG.sessionDefaultsSave,
      });
      form.addEventListener("submit", (ev) => {
        ev.preventDefault();
        void store.saveDefaults({
          model: readModel(),
          location: readLocation(),
          shared: sharedChk.checked,
        });
      });
      form.appendChild(saveBtn);
    } else if (snap.mayMake && !snap.here) {
      const nameInput = el("input", {
        className: "pgc-input",
        attrs: {
          type: "text",
          placeholder: MSG.sessionDefaultsName,
          "aria-label": MSG.sessionDefaultsName,
          ...(canCreate ? {} : { disabled: true }),
        },
        dataset: { codingDefaultsName: "" },
      });
      nameInput.value = snap.name || "Defaults";
      const createBtn = el("button", {
        className: "pgc-btn pgc-btn-primary",
        attrs: { type: "submit", ...(canCreate ? {} : { disabled: true }) },
        dataset: { codingDefaultsCreate: "" },
        text: MSG.sessionDefaultsCreate,
      });
      form.addEventListener("submit", (ev) => {
        ev.preventDefault();
        void store.createDefaults(nameInput.value, {
          model: readModel(),
          location: readLocation(),
          shared: sharedChk.checked,
          opensWith: snap.defaults.opensWith,
        });
      });
      form.append(el("label", { className: "pgc-settings-label", text: MSG.sessionDefaultsName }), nameInput, createBtn);
    } else {
      form.appendChild(el("div", { className: "pgc-muted", text: MSG.sessionDefaultsNoEdit }));
    }

    defSection.appendChild(form);
  }
  root.appendChild(defSection);

  // --- Section 2: MCP Servers (/api/mcp/servers) ---
  const mcpSection = el("div", {
    className: "pgc-settings-list",
    dataset: { codingSessionMcp: "" },
  });
  mcpSection.appendChild(el("h4", { className: "pgc-side-heading", text: MSG.sessionMCP }));

  if (st.loading && st.mcpServers.length === 0) {
    mcpSection.appendChild(el("div", { className: "pgc-muted", text: MSG.loading }));
  } else if (st.authDenied || st.mcpServers.length === 0) {
    mcpSection.appendChild(el("div", { className: "pgc-muted", text: MSG.sessionMCPNone }));
  } else {
    for (const srv of st.mcpServers) {
      const known = srv.enabled && srv.status ? MSG.sessionMCPStatus[srv.status] : undefined;
      const row = el("div", {
        className: "pgc-settings-row pgc-settings-toggle",
        dataset: { codingMcpRow: srv.id },
      });
      const info = el("div", {
        className: "pgc-mcp-info",
        children: [
          el("div", {
            className: "pgc-mcp-title",
            children: [
              el("span", { className: "pgc-settings-label", text: srv.name || srv.id }),
              el("span", { className: "pgc-badge", text: srv.scope }),
              el("span", { className: "pgc-badge", text: srv.transport }),
              known ? el("span", { className: "pgc-badge", text: known, dataset: { codingMcpStatus: srv.status! } }) : null,
            ],
          }),
          srv.source ? el("div", { className: "pgc-muted", text: srv.source }) : null,
          known && srv.problem ? el("div", { className: "pgc-muted", text: srv.problem }) : null,
        ],
      });
      const toggle = el("input", {
        attrs: {
          type: "checkbox",
          "aria-label": `${srv.name || srv.id} ${srv.enabled ? MSG.sessionMCPEnabled : MSG.sessionMCPDisabled}`,
          ...(st.authDenied || st.busyServerId !== null ? { disabled: true } : {}),
        },
        dataset: { codingMcpToggle: srv.id },
      });
      toggle.checked = Boolean(srv.enabled);
      toggle.addEventListener("change", () => {
        void store.toggleMCPServer(srv, toggle.checked);
      });
      row.append(info, toggle);
      mcpSection.appendChild(row);
    }
  }
  root.appendChild(mcpSection);

  // --- Wave 19C Project-Face Parity: Things grouped by kind, Inherit things, Disabled here, inline Share & Manage ---
  if (opts.things || opts.onChangeInheritThings || opts.onShare) {
    const faceSection = el("div", {
      className: "pgc-settings-list",
      dataset: { codingSessionSettingsFace: "project" },
    });

    if (opts.things) {
      const activeThings = opts.things.filter((t) => !t.disabled);
      const disabledThings = opts.things.filter((t) => Boolean(t.disabled));
      const groups = new Map<string, { title: string; rows: SessionSettingsThingItem[] }>();
      for (const item of activeThings) {
        const g = groups.get(item.kind);
        if (g) g.rows.push(item);
        else groups.set(item.kind, { title: item.kindTitle || item.kind, rows: [item] });
      }

      if (groups.size > 0) {
        const kindWrap = el("div", {
          className: "pgc-settings-kind-groups",
          dataset: { codingSessionSettingsKindGroups: "" },
        });
        kindWrap.appendChild(el("h4", { className: "pgc-side-heading", text: MSG.sessionSettingsThings }));
        for (const [kind, group] of groups.entries()) {
          const groupBox = el("div", {
            className: "pgc-settings-kind-group",
            dataset: { thingsGroup: kind },
          });
          if (group.rows.length > 1) {
            groupBox.appendChild(
              el("div", {
                className: "pgc-settings-kind-head",
                dataset: { thingsGroupHead: kind },
                children: [
                  el("span", { className: "pgc-settings-label", text: group.title }),
                  el("span", { className: "pgc-badge", text: String(group.rows.length) }),
                ],
              })
            );
          }
          for (const rowItem of group.rows) {
            const btn = el("button", {
              className: "pgc-settings-row pgc-settings-thing-row",
              attrs: { type: "button", ...(st.authDenied ? { disabled: true } : {}) },
              dataset: { thingsRow: rowItem.id, thingsKind: rowItem.kind },
              children: [
                createIcon("thing"),
                el("span", { className: "pgc-settings-label", text: rowItem.name }),
                el("span", { className: "pgc-badge", text: group.title }),
              ],
            });
            btn.addEventListener("click", () => opts.onOpenThing?.(rowItem));
            groupBox.appendChild(btn);
          }
          kindWrap.appendChild(groupBox);
        }
        faceSection.appendChild(kindWrap);
      }

      if (disabledThings.length > 0) {
        const hiddenWrap = el("div", {
          className: "pgc-settings-row",
          dataset: { thingsHiddenHere: String(disabledThings.length) },
          children: [
            createIcon("hide"),
            el("span", { className: "pgc-settings-label", text: MSG.sessionSettingsDisabledHere }),
            el("span", { className: "pgc-badge", text: String(disabledThings.length) }),
          ],
        });
        faceSection.appendChild(hiddenWrap);
      }
    }

    if (opts.onChangeInheritThings) {
      const inheritRow = el("label", {
        className: "pgc-settings-row pgc-settings-toggle",
        dataset: { codingManageRow: "inheritThings" },
      });
      const inheritChk = el("input", {
        attrs: {
          type: "checkbox",
          "aria-label": MSG.inheritThings,
          ...(st.authDenied ? { disabled: true } : {}),
        },
        dataset: { codingInheritThings: "" },
      });
      inheritChk.checked = opts.inheritThings !== false;
      inheritChk.addEventListener("change", () => opts.onChangeInheritThings?.(inheritChk.checked));
      inheritRow.append(el("span", { className: "pgc-settings-label", text: MSG.inheritThings }), inheritChk);
      faceSection.appendChild(inheritRow);
    }

    if (opts.onShare) {
      const shareRow = el("button", {
        className: "pgc-settings-row pgc-settings-inline-share",
        attrs: { type: "button", ...(st.authDenied ? { disabled: true } : {}) },
        dataset: { codingSessionSettingsShare: "" },
        children: [createIcon("share"), el("span", { className: "pgc-settings-label", text: MSG.sessionSettingsShare })],
      });
      shareRow.addEventListener("click", () => opts.onShare?.());
      faceSection.appendChild(shareRow);
    }

    root.appendChild(faceSection);
  }

  return root;
}
