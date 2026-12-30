// Pure-DOM strict-CSP Local & Public Address inspector for @pig-roam/gui-ports-addr.
// Read-only honest view of PiG Roam origin/bind posture, /api/health, and /api/system/resources.
// Never invents or claims cloud relays. Fails closed on 401/403 by clearing stale state.

import type { PortsAddrApi } from "./api_client.ts";
import { portsAddrMessages as msg } from "./messages.ts";
import {
  btn,
  classifyBindHost,
  copyToClipboard,
  el,
  errorTextOf,
  formatBytes,
  formatUptime,
  type HealthResponse,
  isAuthRefusal,
  replaceAll,
  safeExternalUrl,
  type SystemResourcesResponse,
} from "./types.ts";

export interface AddressLocationSnapshot {
  readonly origin?: string;
  readonly hostname?: string;
  readonly host?: string;
  readonly protocol?: string;
}

export interface AddressPanelOptions {
  readonly autoLoad?: boolean;
  readonly location?: AddressLocationSnapshot;
  readonly copyText?: (text: string) => Promise<boolean>;
}

export interface AddressPanelHandle {
  readonly refresh: () => Promise<void>;
  readonly dispose: () => void;
}

function readBrowserLocation(): AddressLocationSnapshot {
  if (typeof window !== "undefined" && window.location) {
    return {
      origin: window.location.origin,
      hostname: window.location.hostname,
      host: window.location.host,
      protocol: window.location.protocol,
    };
  }
  return {};
}

function kvRow(key: string, value: string, mono = false): HTMLDivElement {
  const row = el("div", "gpa-kv-row");
  row.append(
    el("span", "gpa-kv-key", key),
    el("span", mono ? "gpa-kv-val gpa-mono" : "gpa-kv-val", value),
  );
  return row;
}

export function createAddressPanel(
  container: HTMLElement,
  api: PortsAddrApi,
  opts: AddressPanelOptions = {},
): AddressPanelHandle {
  const copyFn = opts.copyText ?? copyToClipboard;

  let disposed = false;
  let loading = false;
  let request = 0;
  let authLocked = false;
  let errorText = "";
  let statusText = "";
  let health: HealthResponse | null = null;
  let resources: SystemResourcesResponse | null = null;

  const root = el("section", "gpa-panel");
  root.setAttribute("data-gpa-panel", "address");
  replaceAll(container, root);

  const lockAuthFailClosed = (err: unknown) => {
    authLocked = true;
    health = null;
    resources = null;
    statusText = "";
    errorText = errorTextOf(err, msg.authLockedAddress);
  };

  const refresh = async () => {
    if (disposed) return;
    const mine = ++request;
    loading = true;
    errorText = "";
    statusText = "";
    paint();

    try {
      const [h, r] = await Promise.all([api.getHealth(), api.getSystemResources()]);
      if (disposed || mine !== request) return;
      authLocked = false;
      health = h ?? null;
      resources = r ?? null;
    } catch (err) {
      if (disposed || mine !== request) return;
      if (isAuthRefusal(err)) {
        lockAuthFailClosed(err);
      } else {
        errorText = errorTextOf(err, msg.loadAddressError);
      }
    } finally {
      if (!disposed && mine === request) {
        loading = false;
        paint();
      }
    }
  };

  const paint = () => {
    const loc = opts.location ?? readBrowserLocation();
    const posture = classifyBindHost(loc.hostname ?? "");
    const safeOrigin = safeExternalUrl(loc.origin);

    const head = el("div", "gpa-head");
    head.append(el("h3", "gpa-title", msg.addressTitle));
    const refreshBtn = btn(loading ? msg.loading : msg.refresh, "gpa-btn", () => {
      void refresh();
    });
    refreshBtn.disabled = loading;
    refreshBtn.setAttribute("data-gpa-refresh", "address");
    head.append(refreshBtn);

    const nodes: Node[] = [
      head,
      el("p", "gpa-muted", msg.addressNote),
      el("p", "gpa-muted", msg.relayDisclaimer),
    ];

    if (errorText) {
      const errEl = el("p", "gpa-error", errorText);
      errEl.setAttribute("role", "alert");
      errEl.setAttribute("data-gpa-error", "address");
      nodes.push(errEl);
    }
    if (statusText) {
      const stEl = el("p", "gpa-status", statusText);
      stEl.setAttribute("role", "status");
      nodes.push(stEl);
    }

    // Origin & bind posture card (read-only honest inspection)
    const originCard = el("div", "gpa-card");
    originCard.setAttribute("data-gpa-card", "origin");
    const originHead = el("div", "gpa-head");
    originHead.append(el("h4", "gpa-subtitle", msg.originHeading));
    const badgeCls =
      posture.kind === "loopback"
        ? "gpa-badge gpa-badge-ok"
        : posture.kind === "wildcard" || posture.kind === "remote"
          ? "gpa-badge gpa-badge-warn"
          : "gpa-badge";
    const postureBadge = el("span", badgeCls, posture.label);
    postureBadge.setAttribute("data-gpa-posture", posture.kind);
    originHead.append(postureBadge);
    originCard.append(originHead);

    const originKv = el("div", "gpa-kv-list");
    originKv.append(
      kvRow(msg.originLabel, safeOrigin ?? "Unavailable", Boolean(safeOrigin)),
      kvRow(msg.hostLabel, loc.host || loc.hostname || "—", true),
      kvRow(msg.protocolLabel, loc.protocol || "—", true),
      kvRow(msg.postureLabel, posture.label),
    );
    originCard.append(originKv, el("p", "gpa-muted", posture.summary));

    if (safeOrigin) {
      const actions = el("div", "gpa-actions");
      const copyBtn = btn(msg.copyOrigin, "gpa-btn", () => {
        void (async () => {
          const ok = await copyFn(safeOrigin);
          if (disposed) return;
          if (ok) {
            statusText = msg.copied;
            errorText = "";
          } else {
            errorText = msg.copyFailed;
            statusText = "";
          }
          paint();
        })();
      });
      copyBtn.setAttribute("data-gpa-copy-origin", "true");
      actions.append(copyBtn);
      originCard.append(actions);
    }
    nodes.push(originCard);

    // Health card
    if (!authLocked && health) {
      const healthCard = el("div", "gpa-card");
      healthCard.setAttribute("data-gpa-card", "health");
      const hHead = el("div", "gpa-head");
      hHead.append(
        el("h4", "gpa-subtitle", msg.healthHeading),
        el("span", health.ok ? "gpa-badge gpa-badge-ok" : "gpa-badge gpa-badge-err", health.ok ? "OK" : "Degraded"),
      );
      healthCard.append(hHead);

      const hasLoopbackDetails = Boolean(health.service || health.version || health.cwd);
      if (!hasLoopbackDetails) {
        healthCard.append(el("p", "gpa-muted", msg.livenessOnly));
      } else {
        const kv = el("div", "gpa-kv-list");
        if (health.service) kv.append(kvRow(msg.serviceLabel, health.service, true));
        if (health.version) {
          const ver = health.build ? `${health.version} (${health.build})` : health.version;
          kv.append(kvRow(msg.versionLabel, ver, true));
        }
        if (health.instance) kv.append(kvRow(msg.instanceLabel, health.instance, true));
        if (health.cwd) kv.append(kvRow(msg.cwdLabel, health.cwd, true));
        if (typeof health.harnessCount === "number") kv.append(kvRow(msg.harnessesLabel, String(health.harnessCount)));
        if (typeof health.activeRuns === "number") kv.append(kvRow(msg.activeRunsLabel, String(health.activeRuns)));
        if (typeof health.chordActive === "boolean") {
          kv.append(kvRow(msg.chordLabel, health.chordActive ? "Active" : "Inactive"));
        }
        if (typeof health.durableActive === "boolean") {
          kv.append(kvRow(msg.durableLabel, health.durableActive ? "Active" : "Inactive"));
        }
        healthCard.append(kv);
      }
      nodes.push(healthCard);
    }

    // System resources card
    if (!authLocked && resources) {
      const resCard = el("div", "gpa-card");
      resCard.setAttribute("data-gpa-card", "resources");
      resCard.append(el("h4", "gpa-subtitle", msg.resourcesHeading));
      const kv = el("div", "gpa-kv-list");
      kv.append(
        kvRow(msg.platformLabel, `${resources.goos}/${resources.goarch}`, true),
        kvRow(msg.cpuLabel, String(resources.numCPU)),
        kvRow(msg.goroutinesLabel, String(resources.goroutines)),
        kvRow(msg.memoryLabel, `${formatBytes(resources.memAllocBytes)} / ${formatBytes(resources.memSysBytes)}`, true),
        kvRow(msg.uptimeLabel, formatUptime(resources.uptimeMs), true),
        kvRow(msg.activeRunsLabel, String(resources.activeRuns)),
        kvRow(msg.terminalsLabel, String(resources.activeTerminals)),
      );
      if (typeof resources.diskFreeBytes === "number" && typeof resources.diskTotalBytes === "number") {
        kv.append(
          kvRow(
            msg.diskLabel,
            `${formatBytes(resources.diskFreeBytes)} / ${formatBytes(resources.diskTotalBytes)}`,
            true,
          ),
        );
      }
      resCard.append(kv);
      nodes.push(resCard);
    }

    replaceAll(root, ...nodes);
  };

  paint();
  if (opts.autoLoad !== false) {
    void refresh();
  }

  return {
    refresh,
    dispose() {
      disposed = true;
    },
  };
}

export function renderAddressPanel(
  container: HTMLElement,
  api: PortsAddrApi,
  opts: AddressPanelOptions = {},
): () => void {
  const handle = createAddressPanel(container, api, opts);
  return () => handle.dispose();
}
