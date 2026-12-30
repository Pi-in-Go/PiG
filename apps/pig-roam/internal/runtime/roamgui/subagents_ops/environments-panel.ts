// Port of upstream apps/p4/plugins/environments/web.tsx in strict-CSP pure TypeScript DOM.

import { fetchEnvironmentsLocal, fetchSSHHosts, fetchSSHTargets } from "./api.ts";
import { ENVIRONMENTS_MESSAGES } from "./messages.ts";
import {
  btn,
  createFocusKeeper,
  el,
  type EnvironmentsLocalMeta,
  isAuthDenied,
  replaceAll,
  type ShellLike,
  type SSHHostRecord,
  type SSHTarget,
} from "./types.ts";

export type MachineEntry = {
  id: string;
  label: string;
  detail: string;
  kind: "local" | "ssh";
};

export type EnvironmentsPanelHandle = {
  element: HTMLElement;
  refresh: () => Promise<void>;
  getSelectedId: () => string;
  selectMachine: (id: string) => void;
  dispose: () => void;
};

export function createEnvironmentsPanel(
  shell: ShellLike,
  opts: { onSelect?: (machine: MachineEntry) => void } = {},
): EnvironmentsPanelHandle {
  const root = el("section", "pso-panel pso-env-panel", { "data-environments-panel": "" });
  const header = el("div", "pso-panel-head");
  const subtitle = el("p", "pso-meta-line");
  subtitle.textContent = ENVIRONMENTS_MESSAGES.machinesLine;
  const listWrap = el("ul", "pso-rows", { "data-environments-list": "" });
  const detailLine = el("div", "pso-meta-line", { "data-environments-selected": "" });
  const errorLine = el("div", "pso-error-line", { role: "alert" });
  root.append(header, subtitle, listWrap, detailLine, errorLine);

  let localMeta: EnvironmentsLocalMeta | null = null;
  let hosts: SSHHostRecord[] = [];
  let targets: SSHTarget[] = [];
  let selectedId = shell.getState?.()?.selectedMachineId || "this-device";
  let errorMsg = "";
  let authDenied = false;
  let disposed = false;
  let refreshVersion = 0;
  const keepFocus = createFocusKeeper(root);

  const buildMachines = (): MachineEntry[] => {
    const out: MachineEntry[] = [
      {
        id: "this-device",
        label: ENVIRONMENTS_MESSAGES.thisDevice,
        detail: localMeta
          ? `${localMeta.localModeKind || "local"} · ${localMeta.thisDeviceFilesID || "local"}`
          : "local",
        kind: "local",
      },
    ];
    for (const h of hosts) {
      const hostName = h.hostname || h.host || h.alias || h.id;
      const userPrefix = h.user ? `${h.user}@` : "";
      const portSuffix = h.port && h.port !== 22 ? `:${h.port}` : "";
      out.push({
        id: h.id,
        label: h.alias || hostName,
        detail: `${userPrefix}${hostName}${portSuffix}`,
        kind: "ssh",
      });
    }
    return out;
  };

  const selectMachine = (id: string) => {
    selectedId = id;
    shell.setState?.({ selectedMachineId: id });
    const entry = buildMachines().find((m) => m.id === id);
    if (entry) opts.onSelect?.(entry);
    paint();
  };

  const paint = () => {
    if (!disposed) keepFocus(draw);
  };

  const draw = () => {
    const h = el("h3", "pso-heading");
    h.textContent = ENVIRONMENTS_MESSAGES.machines;
    const refreshBtn = btn("Refresh", "pso-btn pso-btn-ghost", () => void refresh(), {
      "data-environments-refresh": "",
    });
    replaceAll(header, h, refreshBtn);

    if (authDenied) {
      replaceAll(listWrap);
      detailLine.textContent = "";
      errorLine.textContent = errorMsg || "Access denied.";
      return;
    }

    const machines = buildMachines();
    const rowNodes: HTMLElement[] = [];
    for (const m of machines) {
      const isSelected = m.id === selectedId;
      const li = el("li", isSelected ? "pso-row pso-row-selected" : "pso-row", {
        "data-environment-row": m.id,
        "data-environment-selected": isSelected ? "true" : "false",
      });
      const info = el("div", "pso-env-info");
      const label = el("strong", "pso-row-name");
      label.textContent = m.label;
      const detail = el("span", "pso-row-meta");
      detail.textContent = m.detail;
      info.append(label, detail);

      const selBtn = btn(
        isSelected ? ENVIRONMENTS_MESSAGES.selected : ENVIRONMENTS_MESSAGES.select,
        isSelected ? "pso-btn pso-btn-primary" : "pso-btn pso-btn-ghost",
        () => selectMachine(m.id),
        { "data-environment-select": m.id, "aria-pressed": String(isSelected) },
      );
      li.append(info, selBtn);
      rowNodes.push(li);
    }

    if (hosts.length === 0) {
      const note = el("li", "pso-empty");
      note.textContent = ENVIRONMENTS_MESSAGES.noHosts;
      rowNodes.push(note);
    }
    replaceAll(listWrap, ...rowNodes);

    const parts: string[] = [`Selected: ${machines.find((m) => m.id === selectedId)?.label ?? selectedId}`];
    if (localMeta?.tickRungs?.length) {
      parts.push(`permissions: ${localMeta.tickRungs.join("/")}`);
    }
    if (targets.length > 0) {
      parts.push(`ssh targets: ${targets.length}`);
    }
    detailLine.textContent = parts.join(" · ");
    errorLine.textContent = errorMsg;
  };

  const refresh = async () => {
    const version = ++refreshVersion;
    errorMsg = "";
    authDenied = false;
    const [localRes, hostsRes, targetsRes] = await Promise.allSettled([
      fetchEnvironmentsLocal(shell),
      fetchSSHHosts(shell),
      fetchSSHTargets(shell),
    ]);
    if (disposed || version !== refreshVersion) return;
    if (localRes.status === "fulfilled") {
      localMeta = localRes.value;
    } else if (isAuthDenied(localRes.reason)) {
      authDenied = true;
      errorMsg = localRes.reason instanceof Error ? localRes.reason.message : String(localRes.reason);
    }
    if (hostsRes.status === "fulfilled") {
      hosts = hostsRes.value.hosts || [];
    } else {
      hosts = [];
      if (isAuthDenied(hostsRes.reason)) authDenied = true;
      if (!errorMsg) errorMsg = hostsRes.reason instanceof Error ? hostsRes.reason.message : String(hostsRes.reason);
    }
    if (targetsRes.status === "fulfilled") {
      targets = targetsRes.value.targets || [];
    } else if (isAuthDenied(targetsRes.reason)) {
      authDenied = true;
      if (!errorMsg) errorMsg = targetsRes.reason instanceof Error ? targetsRes.reason.message : String(targetsRes.reason);
    }
    if (authDenied) {
      localMeta = null;
      hosts = [];
      targets = [];
    }
    paint();
  };

  paint();

  return {
    element: root,
    refresh,
    getSelectedId: () => selectedId,
    selectMachine,
    dispose() {
      disposed = true;
    },
  };
}
