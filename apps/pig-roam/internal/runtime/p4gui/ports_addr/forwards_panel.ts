// Pure-DOM strict-CSP Port Forwards panel for @pig-roam/gui-ports-addr.
// Supports listing, health probing, creating (with validation & duplicate detection),
// safe external opening, copying URLs, two-step confirmed stopping, and fail-closed 401/403 handling.

import type { PortsAddrApi } from "./api_client.ts";
import { portsAddrMessages as msg } from "./messages.ts";
import {
  btn,
  copyToClipboard,
  el,
  errorTextOf,
  formatHostPort,
  isAuthRefusal,
  type PortForwardView,
  replaceAll,
  safeExternalUrl,
  validateForwardName,
  validateLocalHost,
  validatePortNumber,
} from "./types.ts";

export interface ForwardsPanelOptions {
  readonly autoLoad?: boolean;
  readonly copyText?: (text: string) => Promise<boolean>;
}

export interface ForwardsPanelHandle {
  readonly refresh: () => Promise<void>;
  readonly dispose: () => void;
}

export function createForwardsPanel(
  container: HTMLElement,
  api: PortsAddrApi,
  opts: ForwardsPanelOptions = {},
): ForwardsPanelHandle {
  const copyFn = opts.copyText ?? copyToClipboard;

  let disposed = false;
  let loading = false;
  let submitting = false;
  // Counts what can change the list. An answer from before the latest change is out of date.
  let revision = 0;
  let latestList = 0;
  let listAgain = false;
  let deletingId: string | null = null;
  let pendingDeleteId: string | null = null;
  let probeEnabled = false;
  let authLocked = false;
  let errorText = "";
  let statusText = "";
  let forwards: PortForwardView[] = [];

  // Form draft state preserved across rerenders (except cleared on successful create).
  let draftHost: "127.0.0.1" | "::1" = "127.0.0.1";
  let draftLocalPort = "";
  let draftTargetPort = "";
  let draftName = "";
  let draftPublic = false;

  const root = el("section", "gpa-panel");
  root.setAttribute("data-gpa-panel", "forwards");
  replaceAll(container, root);
  // The parts stay in the page, so that a list that arrives does not take the focus out of the form.
  const headSlot = el("div", "gpa-head");
  const messageSlot = el("div", "gpa-messages");
  const listSlot = el("div", "gpa-list-slot");

  const lockAuthFailClosed = (err: unknown) => {
    authLocked = true;
    revision++;
    forwards = [];
    pendingDeleteId = null;
    deletingId = null;
    submitting = false;
    statusText = "";
    errorText = `${errorTextOf(err, msg.authLockedForwards)}`;
  };

  const renderForwardItem = (row: PortForwardView): HTMLLIElement => {
    const li = el("li", "gpa-forward-item");
    li.setAttribute("data-gpa-forward-id", row.id);

    const topRow = el("div", "gpa-row");
    const info = el("div", "gpa-forward-info");
    const titleLabel =
      row.name && row.name.trim()
        ? `${row.name.trim()} · ${row.public ? msg.portPublic(row.localPort) : msg.portOf(row.localPort)}`
        : msg.portOf(row.localPort);
    const title = el("span", "gpa-forward-title", titleLabel);
    const routeText =
      row.targetPort && row.targetPort !== row.localPort
        ? `${formatHostPort(row.localHost, row.localPort)} -> :${row.targetPort}`
        : formatHostPort(row.localHost, row.localPort);
    const addr = el("span", "gpa-mono gpa-muted", routeText);
    info.append(title, addr);

    const badges = el("div", "gpa-badges");
    badges.append(el("span", "gpa-badge", row.openedBy === "agent" ? msg.openedByAgent : msg.openedByPerson));
    if (row.public) {
      badges.append(el("span", "gpa-badge gpa-badge-warn", msg.publicBadge));
    }
    if (row.probed) {
      if (row.healthy) {
        badges.append(el("span", "gpa-badge gpa-badge-ok", msg.healthy(row.latencyMs)));
      } else {
        const bad = el("span", "gpa-badge gpa-badge-err", msg.unreachable);
        if (row.probeError) bad.title = row.probeError;
        badges.append(bad);
      }
    } else {
      badges.append(el("span", "gpa-badge", msg.notProbed));
    }

    topRow.append(info, badges);
    li.append(topRow);

    const actions = el("div", "gpa-actions");
    const safeHref = safeExternalUrl(row.url);
    if (safeHref) {
      const openA = el("a", "gpa-link", msg.openLink);
      openA.href = safeHref;
      openA.target = "_blank";
      openA.rel = "noopener noreferrer";
      openA.setAttribute("target", "_blank");
      openA.setAttribute("rel", "noopener noreferrer");
      openA.setAttribute("aria-label", `${msg.openInNewTab}: ${safeHref}`);
      openA.setAttribute("data-gpa-open", row.id);
      actions.append(openA);
    } else {
      const blocked = el("span", "gpa-badge gpa-badge-err", msg.unsafeUrl);
      blocked.setAttribute("data-gpa-unsafe-url", row.id);
      actions.append(blocked);
    }

    const copyBtn = btn(msg.copyUrl, "gpa-btn", () => {
      void (async () => {
        const target = safeHref ?? "";
        if (!target) {
          errorText = msg.unsafeUrl;
          statusText = "";
          paint();
          return;
        }
        const ok = await copyFn(target);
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
    copyBtn.setAttribute("data-gpa-copy", row.id);
    copyBtn.disabled = !safeHref;
    actions.append(copyBtn);

    const stopBtn = btn(msg.stop, "gpa-btn gpa-btn-danger", () => {
      if (authLocked || deletingId) return;
      pendingDeleteId = row.id;
      errorText = "";
      statusText = "";
      paint();
    });
    stopBtn.setAttribute("data-gpa-stop", row.id);
    stopBtn.disabled = authLocked || deletingId !== null || submitting;
    actions.append(stopBtn);

    li.append(actions);

    if (pendingDeleteId === row.id && !authLocked) {
      const confirmBox = el("div", "gpa-confirm-box");
      confirmBox.setAttribute("role", "group");
      confirmBox.setAttribute("data-gpa-confirm-stop", row.id);
      confirmBox.append(
        el("strong", "", msg.confirmStopTitle(titleLabel)),
        el("p", "gpa-muted", msg.confirmStopHint),
      );
      const confirmActions = el("div", "gpa-actions");
      const confirmBtn = btn(msg.confirmStopAction, "gpa-btn gpa-btn-danger", () => {
        void handleDelete(row.id);
      });
      confirmBtn.setAttribute("data-gpa-confirm-yes", row.id);
      confirmBtn.disabled = authLocked || deletingId !== null || submitting;

      const cancelBtn = btn(msg.cancel, "gpa-btn gpa-btn-quiet", () => {
        pendingDeleteId = null;
        paint();
      });
      cancelBtn.setAttribute("data-gpa-confirm-cancel", row.id);
      cancelBtn.disabled = deletingId === row.id;

      confirmActions.append(confirmBtn, cancelBtn);
      confirmBox.append(confirmActions);
      li.append(confirmBox);
    }

    return li;
  };

  const handleDelete = async (id: string) => {
    if (authLocked || deletingId || submitting) return;
    deletingId = id;
    revision++;
    errorText = "";
    statusText = "";
    paint();
    try {
      const res = await api.deleteForward(id);
      if (disposed || authLocked) return;
      pendingDeleteId = null;
      forwards = Array.isArray(res?.forwards) ? [...res.forwards] : forwards.filter((f) => f.id !== id);
      statusText = msg.deletedStatus(id);
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        lockAuthFailClosed(err);
      } else {
        errorText = errorTextOf(err, msg.deleteForwardError);
      }
    } finally {
      deletingId = null;
      settled();
    }
  };

  const handleCreate = async () => {
    if (authLocked || submitting || deletingId) return;
    errorText = "";
    statusText = "";

    const hostRes = validateLocalHost(draftHost);
    if (!hostRes.ok) {
      errorText = hostRes.error;
      paint();
      return;
    }
    const localPortRes = validatePortNumber(draftLocalPort);
    if (!localPortRes.ok) {
      errorText = localPortRes.error;
      paint();
      return;
    }
    let targetPort = localPortRes.port;
    if (draftTargetPort.trim() !== "") {
      const targetRes = validatePortNumber(draftTargetPort);
      if (!targetRes.ok) {
        errorText = targetRes.error;
        paint();
        return;
      }
      targetPort = targetRes.port;
    }
    const nameRes = validateForwardName(draftName);
    if (!nameRes.ok) {
      errorText = nameRes.error;
      paint();
      return;
    }

    // Duplicate check against active list for same (localHost, localPort).
    const dup = forwards.find(
      (f) => f.localHost === hostRes.host && f.localPort === localPortRes.port,
    );
    if (dup) {
      errorText = msg.duplicatePortError(hostRes.host, localPortRes.port);
      paint();
      return;
    }

    submitting = true;
    revision++;
    paint();
    try {
      const res = await api.createForward({
        localHost: hostRes.host,
        localPort: localPortRes.port,
        targetPort,
        name: nameRes.name || undefined,
        public: draftPublic,
        openedBy: "person",
        probe: probeEnabled,
      });
      if (disposed || authLocked) return;
      if (Array.isArray(res?.forwards)) {
        forwards = [...res.forwards];
      } else if (res?.forward) {
        forwards = [...forwards, res.forward];
      }
      draftLocalPort = "";
      draftTargetPort = "";
      draftName = "";
      draftPublic = false;
      showDraft();
      statusText = msg.addedStatus(localPortRes.port);
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        lockAuthFailClosed(err);
      } else {
        errorText = errorTextOf(err, msg.createForwardError);
      }
    } finally {
      submitting = false;
      settled();
    }
  };

  const settled = () => {
    if (disposed) return;
    paint();
    if (listAgain) void load(true);
  };

  const refresh = () => load(false);

  const load = async (keepError: boolean) => {
    if (disposed) return;
    listAgain = false;
    const mine = ++revision;
    latestList = mine;
    loading = true;
    if (!keepError) errorText = "";
    paint();
    let overtaken = false;
    try {
      const res = await api.listForwards(probeEnabled);
      if (disposed) return;
      if (mine !== revision) {
        overtaken = true;
        return;
      }
      authLocked = false;
      forwards = Array.isArray(res?.forwards) ? [...res.forwards] : [];
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err) && mine === latestList) {
        lockAuthFailClosed(err);
      } else if (mine !== revision) {
        overtaken = true;
      } else {
        errorText = errorTextOf(err, msg.loadForwardsError);
      }
    } finally {
      if (!disposed && mine === latestList) {
        loading = false;
        // A change overtook this list. Ask again once no change is on its way.
        if (overtaken && !authLocked) {
          if (submitting || deletingId) listAgain = true;
          else void load(true);
        }
        paint();
      }
    }
  };

  const buildAddForm = () => {
    const form = el("form", "gpa-card gpa-form");
    form.setAttribute("data-gpa-create-form", "true");
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void handleCreate();
    });

    form.append(el("h4", "gpa-subtitle", msg.addHeading));

    const grid = el("div", "gpa-form-grid");

    // Local host select
    const hostField = el("label", "gpa-field");
    hostField.append(el("span", "gpa-field-label", msg.localHostLabel));
    const hostSelect = el("select", "gpa-select");
    hostSelect.setAttribute("data-gpa-input", "localHost");
    for (const val of ["127.0.0.1", "::1"] as const) {
      const opt = el("option", "", val === "::1" ? "::1 (IPv6 loopback)" : "127.0.0.1 (IPv4 loopback)");
      opt.value = val;
      hostSelect.append(opt);
    }
    hostSelect.addEventListener("change", () => {
      draftHost = hostSelect.value === "::1" ? "::1" : "127.0.0.1";
    });
    hostField.append(hostSelect);

    // Local port input
    const portField = el("label", "gpa-field");
    portField.append(el("span", "gpa-field-label", msg.localPortLabel));
    const portInput = el("input", "gpa-input");
    portInput.type = "text";
    portInput.inputMode = "numeric";
    portInput.placeholder = "3000";
    portInput.setAttribute("data-gpa-input", "localPort");
    portInput.setAttribute("aria-label", msg.localPortLabel);
    portInput.addEventListener("input", () => {
      draftLocalPort = portInput.value;
    });
    portField.append(portInput);

    // Target port input
    const targetField = el("label", "gpa-field");
    targetField.append(el("span", "gpa-field-label", msg.targetPortLabel));
    const targetInput = el("input", "gpa-input");
    targetInput.type = "text";
    targetInput.inputMode = "numeric";
    targetInput.placeholder = msg.targetPortPlaceholder;
    targetInput.setAttribute("data-gpa-input", "targetPort");
    targetInput.setAttribute("aria-label", msg.targetPortLabel);
    targetInput.addEventListener("input", () => {
      draftTargetPort = targetInput.value;
    });
    targetField.append(targetInput);

    // Name / label input
    const nameField = el("label", "gpa-field");
    nameField.append(el("span", "gpa-field-label", msg.nameLabel));
    const nameInput = el("input", "gpa-input");
    nameInput.type = "text";
    nameInput.placeholder = msg.namePlaceholder;
    nameInput.setAttribute("data-gpa-input", "name");
    nameInput.setAttribute("aria-label", msg.nameLabel);
    nameInput.addEventListener("input", () => {
      draftName = nameInput.value;
    });
    nameField.append(nameInput);

    grid.append(hostField, portField, targetField, nameField);
    form.append(grid);

    const pubLabel = el("label", "gpa-check-label");
    const pubCheck = el("input", "");
    pubCheck.type = "checkbox";
    pubCheck.setAttribute("data-gpa-input", "public");
    pubCheck.addEventListener("change", () => {
      draftPublic = pubCheck.checked;
    });
    pubLabel.append(pubCheck, el("span", "", msg.publicLabel));
    form.append(pubLabel, el("p", "gpa-muted", msg.publicHint));

    const actions = el("div", "gpa-actions");
    const submitBtn = btn(msg.addAction, "gpa-btn gpa-btn-primary", () => {}, "submit");
    submitBtn.setAttribute("data-gpa-create-submit", "true");
    actions.append(submitBtn);
    form.append(actions);

    return { form, hostSelect, portInput, targetInput, nameInput, pubCheck, submitBtn };
  };
  const add = buildAddForm();
  const showDraft = () => {
    add.hostSelect.value = draftHost;
    add.portInput.value = draftLocalPort;
    add.targetInput.value = draftTargetPort;
    add.nameInput.value = draftName;
    add.pubCheck.checked = draftPublic;
  };
  showDraft();

  // The list is built again on each paint; the control that had the focus gets it back, or its nearest neighbour.
  const ROW_CONTROLS = ["data-gpa-stop", "data-gpa-copy", "data-gpa-open", "data-gpa-confirm-yes", "data-gpa-confirm-cancel"];
  let lostFocus: { readonly attr: string; readonly id: string } | null = null;
  const noteFocus = () => {
    const active = document.activeElement;
    if (!active || active === document.body) return;
    const attr = ROW_CONTROLS.find((name) => active.hasAttribute(name));
    lostFocus = attr ? { attr, id: active.getAttribute(attr) ?? "" } : null;
  };
  const restoreFocus = () => {
    if (!lostFocus) return;
    const { attr, id } = lostFocus;
    const find = (name: string) => root.querySelector<HTMLButtonElement>(`[${name}="${id}"]`);
    const target = attr === "data-gpa-stop" && find("data-gpa-confirm-cancel") || find(attr) ||
      find("data-gpa-stop") || refreshBtn;
    if (target.disabled) return; // It is back when the request ends.
    lostFocus = null;
    target.focus();
  };

  const countBadge = el("span", "gpa-badge");
  const probeCheck = el("input", "");
  probeCheck.type = "checkbox";
  probeCheck.setAttribute("data-gpa-probe", "true");
  probeCheck.addEventListener("change", () => {
    probeEnabled = probeCheck.checked;
    void refresh();
  });
  const refreshBtn = btn(msg.refresh, "gpa-btn", () => {
    void refresh();
  });
  refreshBtn.setAttribute("data-gpa-refresh", "forwards");
  {
    const titleWrap = el("div", "gpa-actions");
    titleWrap.append(el("h3", "gpa-title", msg.forwardsTitle), countBadge);
    const controls = el("div", "gpa-actions");
    const probeLabel = el("label", "gpa-check-label");
    probeLabel.append(probeCheck, el("span", "", msg.probeLabel));
    controls.append(probeLabel, refreshBtn);
    headSlot.append(titleWrap, controls);
  }
  root.append(headSlot, el("p", "gpa-muted", msg.forwardsNote), messageSlot, add.form, listSlot);

  const paint = () => {
    noteFocus();
    countBadge.textContent = String(forwards.length);
    probeCheck.checked = probeEnabled;
    probeCheck.disabled = loading;
    refreshBtn.textContent = loading ? msg.loading : msg.refresh;
    refreshBtn.disabled = loading;

    const messages: Node[] = [];
    if (errorText) {
      const errEl = el("p", "gpa-error", errorText);
      errEl.setAttribute("role", "alert");
      errEl.setAttribute("data-gpa-error", "forwards");
      messages.push(errEl);
    }
    if (statusText) {
      const statusEl = el("p", "gpa-status", statusText);
      statusEl.setAttribute("role", "status");
      statusEl.setAttribute("data-gpa-status", "forwards");
      messages.push(statusEl);
    }
    replaceAll(messageSlot, ...messages);

    for (const input of [add.hostSelect, add.portInput, add.targetInput, add.nameInput, add.pubCheck]) {
      input.disabled = authLocked || submitting;
    }
    add.submitBtn.textContent = submitting ? msg.addingAction : msg.addAction;
    add.submitBtn.disabled = authLocked || submitting || deletingId !== null;

    if (loading && forwards.length === 0) {
      replaceAll(listSlot, el("p", "gpa-muted", msg.loading));
    } else if (forwards.length > 0) {
      const list = el("ul", "gpa-forward-list");
      list.setAttribute("data-gpa-forward-list", "true");
      for (const row of forwards) {
        list.append(renderForwardItem(row));
      }
      replaceAll(listSlot, list);
    } else {
      replaceAll(listSlot, ...(authLocked ? [] : [el("p", "gpa-muted", msg.noForwards)]));
    }
    restoreFocus();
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

export function renderForwardsPanel(
  container: HTMLElement,
  api: PortsAddrApi,
  opts: ForwardsPanelOptions = {},
): () => void {
  const handle = createForwardsPanel(container, api, opts);
  return () => handle.dispose();
}
