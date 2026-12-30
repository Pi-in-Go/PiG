// Port of upstream apps/p4/plugins/host-bridge/web.tsx in strict-CSP pure TypeScript DOM.

import { fetchHostBridgeSpec, fetchMySignIns, revokeMySignIn } from "./api.ts";
import { HOST_BRIDGE_MESSAGES } from "./messages.ts";
import {
  btn,
  createFocusKeeper,
  el,
  formatRelativeTime,
  type HostBridgeSpecMeta,
  isAuthDenied,
  type MySignInsPage,
  replaceAll,
  type ShellLike,
} from "./types.ts";

export type HostBridgePanelHandle = {
  element: HTMLElement;
  refresh: (routeKey?: string) => Promise<void>;
  dispose: () => void;
};

export function createHostBridgePanel(shell: ShellLike): HostBridgePanelHandle {
  const root = el("section", "pso-panel pso-host-bridge-panel", { "data-host-bridge-panel": "" });
  const header = el("div", "pso-panel-head");
  const specBox = el("div", "pso-spec-box", { "data-host-bridge-spec": "" });
  const probeRow = el("div", "pso-probe-row");
  const signInsHeader = el("h4", "pso-subheading");
  signInsHeader.textContent = HOST_BRIDGE_MESSAGES.signInsHeading;
  const signInsList = el("ul", "pso-rows", { "data-host-bridge-signins": "" });
  const statusLine = el("div", "pso-status-line", { "data-host-bridge-status": "" });
  const errorLine = el("div", "pso-error-line", { role: "alert" });
  root.append(header, specBox, probeRow, signInsHeader, signInsList, statusLine, errorLine);

  let spec: HostBridgeSpecMeta | null = null;
  let signIns: MySignInsPage | null = null;
  let probeInputVal = "/w/pi/view/things.what";
  let statusMsg = "";
  let errorMsg = "";
  let authDenied = false;
  let disposed = false;
  let refreshVersion = 0;
  const keepFocus = createFocusKeeper(root);

  const revoking = new Set<string>();
  const handleRevoke = async (id: string) => {
    if (revoking.has(id)) return;
    revoking.add(id);
    errorMsg = "";
    statusMsg = "";
    try {
      await revokeMySignIn(shell, id);
      if (disposed) return;
      if (signIns) {
        signIns = {
          ...signIns,
          rows: signIns.rows.filter((r) => r.id !== id),
        };
      }
      statusMsg = HOST_BRIDGE_MESSAGES.revoked;
    } catch (err) {
      if (disposed) return;
      if (isAuthDenied(err)) {
        authDenied = true;
        spec = null;
        signIns = null;
      }
      errorMsg = err instanceof Error ? err.message : String(err);
    } finally {
      revoking.delete(id);
      paint();
    }
  };

  const paint = () => {
    if (!disposed) keepFocus(draw);
  };

  const draw = () => {
    const h = el("h3", "pso-heading");
    h.textContent = HOST_BRIDGE_MESSAGES.plugin;
    const refreshBtn = btn("Refresh", "pso-btn pso-btn-ghost", () => void refresh(probeInputVal), {
      "data-host-bridge-refresh": "",
    });
    replaceAll(header, h, refreshBtn);

    if (authDenied) {
      replaceAll(specBox);
      replaceAll(probeRow);
      replaceAll(signInsList);
      statusLine.textContent = "";
      errorLine.textContent = errorMsg || "Access denied.";
      return;
    }

    if (spec) {
      const stats = el("div", "pso-stats-row");
      const addStat = (label: string, value: string | number) => {
        const box = el("div", "pso-stat");
        const l = el("span", "pso-stat-label");
        l.textContent = label;
        const v = el("strong", "pso-stat-value");
        v.textContent = String(value);
        box.append(l, v);
        stats.appendChild(box);
      };
      addStat("Version", spec.version);
      addStat("Host msgs", spec.hostMessageCount);
      addStat("Page msgs", spec.pageMessageCount);
      addStat("Route keys", spec.routeKeyCount);
      addStat("Traces", spec.traceCount);

      const safeAreas = el("div", "pso-meta-line");
      safeAreas.textContent =
        spec.safeAreaProperties.length > 0
          ? `${HOST_BRIDGE_MESSAGES.safeAreasHeading}: ${spec.safeAreaProperties.join(", ")}`
          : "";
      const probeResult = el("div", spec.routeKeyValid ? "pso-badge pso-status-ok" : "pso-badge pso-status-error", {
        "data-host-bridge-probe-result": String(spec.routeKeyValid),
      });
      probeResult.textContent = spec.routeKeyValid
        ? `${HOST_BRIDGE_MESSAGES.validRoute}: ${spec.routeKeyProbe}`
        : `${HOST_BRIDGE_MESSAGES.invalidRoute}: ${spec.routeKeyProbe}`;
      replaceAll(specBox, stats, safeAreas, probeResult);
    } else {
      replaceAll(specBox);
    }

    const input = el("input", "pso-input", {
      type: "text",
      placeholder: HOST_BRIDGE_MESSAGES.routeProbeLabel,
      "data-host-bridge-probe-input": "",
    });
    input.value = probeInputVal;
    input.addEventListener("input", () => {
      probeInputVal = input.value;
    });
    const probeBtn = btn(HOST_BRIDGE_MESSAGES.probeButton, "pso-btn pso-btn-secondary", () => void refresh(probeInputVal), {
      "data-host-bridge-probe-btn": "",
    });
    replaceAll(probeRow, input, probeBtn);

    const rows = signIns?.rows || [];
    if (rows.length === 0) {
      const empty = el("li", "pso-empty");
      empty.textContent = HOST_BRIDGE_MESSAGES.noSignIns;
      replaceAll(signInsList, empty);
    } else {
      const nodes: HTMLElement[] = [];
      for (const row of rows) {
        const isCurrent = Boolean(signIns?.ownSignIn && signIns.ownSignIn === row.id);
        const li = el("li", "pso-row", { "data-signin-row": row.id });
        const info = el("div", "pso-env-info");
        const title = el("strong", "pso-row-name");
        title.textContent = row.label || row.provider || row.id;
        const meta = el("span", "pso-row-meta");
        const parts = [row.via || row.provider, row.kind, formatRelativeTime(row.lastUsed)].filter(Boolean);
        meta.textContent = parts.join(" · ");
        info.append(title, meta);
        li.appendChild(info);

        if (isCurrent) {
          const cur = el("span", "pso-badge pso-status-ok");
          cur.textContent = HOST_BRIDGE_MESSAGES.currentSession;
          li.appendChild(cur);
        } else {
          li.appendChild(
            btn(HOST_BRIDGE_MESSAGES.revoke, "pso-btn pso-btn-danger", () => void handleRevoke(row.id), {
              "data-signin-revoke": row.id,
              disabled: revoking.has(row.id),
            }),
          );
        }
        nodes.push(li);
      }
      replaceAll(signInsList, ...nodes);
    }

    statusLine.textContent = statusMsg;
    errorLine.textContent = errorMsg;
  };

  const refresh = async (routeKey?: string) => {
    const version = ++refreshVersion;
    const typed = probeInputVal;
    errorMsg = "";
    authDenied = false;
    const [specRes, signInsRes] = await Promise.allSettled([
      fetchHostBridgeSpec(shell, routeKey),
      fetchMySignIns(shell),
    ]);
    if (disposed || version !== refreshVersion) return;
    if (specRes.status === "fulfilled") {
      spec = specRes.value;
      // What was typed while the answer was on its way is the reader's next question.
      if (probeInputVal === typed) probeInputVal = spec.routeKeyProbe || probeInputVal;
    } else {
      spec = null;
      if (isAuthDenied(specRes.reason)) authDenied = true;
      errorMsg = specRes.reason instanceof Error ? specRes.reason.message : String(specRes.reason);
    }
    if (signInsRes.status === "fulfilled") {
      signIns = signInsRes.value;
    } else {
      signIns = null;
      if (isAuthDenied(signInsRes.reason)) authDenied = true;
      if (!errorMsg) {
        errorMsg = signInsRes.reason instanceof Error ? signInsRes.reason.message : String(signInsRes.reason);
      }
    }
    if (authDenied) {
      spec = null;
      signIns = null;
    }
    paint();
  };

  paint();

  return {
    element: root,
    refresh,
    dispose() {
      disposed = true;
    },
  };
}
