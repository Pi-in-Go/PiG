// Interactive SSH inspector panel wiring GET /api/ssh/hosts, GET /api/ssh/config-hosts,
// POST /api/ssh/hosts, DELETE /api/ssh/hosts?id=, and POST /api/ssh/test.

import { sshMessages } from "./messages.ts";
import type { SshConfigAlias } from "./ssh-address-fields.ts";
import { renderSshHostMake, type SshProbeResponse } from "./ssh-host-make.ts";
import { renderSshHostSettings, type SshHostRecord } from "./ssh-host-settings.ts";
import { renderTestPanel, type TestRun, testRunFromTcpProbe } from "./ssh-test-panel.ts";
import { btn, el, errorMessageOf, isAuthDeniedError, replaceAll, type ShellLike } from "./types.ts";

export function mountSshPanel(
  container: HTMLElement,
  shell: ShellLike,
  opts?: { initialMode?: "list" | "make" | "probe" },
): () => void {
  let mode: "list" | "make" | "detail" | "probe" = opts?.initialMode ?? "list";
  let hosts: SshHostRecord[] = [];
  let aliases: SshConfigAlias[] = [];
  let selected: SshHostRecord | null = null;
  const lastRunByHost = new Map<string, { host: string; port: number; run: TestRun }>();
  const latestProbe = new Map<string, number>();
  let loading = false;
  let error = "";
  let denied = false;
  let disposed = false;
  let probeSeq = 0;
  let bodyDispose: (() => void) | null = null;
  let loaded = false;
  let makeShown = false; // the form of a new host is on the page, with what the person typed

  const isOwner = () => shell.getState?.()?.isOwner !== false;

  const root = el("div", "pmsb-pane");
  root.setAttribute("data-ssh-panel", "");

  const bar = el("div", "pmsb-head");
  const tabs = el("div", "pmsb-row");
  const refreshBtn = btn("Refresh", "pmsb-btn", () => void load(), {
    attrs: { "data-ssh-refresh": "" },
  });
  bar.append(tabs, refreshBtn);

  const body = el("div", "pmsb-list");
  root.append(bar, body);
  replaceAll(container, root);

  const probe = async (addr: { id?: string; host: string; port?: number }): Promise<TestRun> => {
    if (!shell.apiFetch) throw new Error("Shell API unavailable.");
    const seq = ++probeSeq;
    if (addr.id) latestProbe.set(addr.id, seq);
    const res = await shell.apiFetch<SshProbeResponse>("/api/ssh/test", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        ...(addr.id ? { id: addr.id } : {}),
        hostname: addr.host,
        ...(addr.port ? { port: addr.port } : {}),
      }),
    });
    const run = testRunFromTcpProbe(`probe-${seq}`, res);
    if (addr.id && latestProbe.get(addr.id) === seq) {
      lastRunByHost.set(addr.id, { host: res.host, port: res.port, run });
    }
    return run;
  };

  const load = async () => {
    if (!shell.apiFetch) return;
    loading = true;
    error = "";
    denied = false;
    paint();
    try {
      const [hRes, cRes] = await Promise.all([
        shell.apiFetch<{ hosts?: SshHostRecord[] }>("/api/ssh/hosts"),
        shell.apiFetch<{ hosts?: SshConfigAlias[] }>("/api/ssh/config-hosts").catch((err) => {
          if (isAuthDeniedError(err)) throw err;
          return { hosts: [] };
        }),
      ]);
      if (disposed) return;
      hosts = hRes?.hosts ?? [];
      aliases = cRes?.hosts ?? [];
      loaded = true;
      if (selected) {
        selected = hosts.find((h) => h.id === selected!.id) ?? null;
        if (!selected && mode === "detail") mode = "list";
      }
    } catch (err) {
      if (disposed) return;
      denied = isAuthDeniedError(err);
      error = denied ? sshMessages.denied : errorMessageOf(err, "Failed to load SSH hosts.");
      hosts = [];
      aliases = [];
    } finally {
      if (!disposed) {
        loading = false;
        paint();
      }
    }
  };

  const saveHost = async (payload: { id?: string; alias: string; hostname: string; user: string; port: number }) => {
    if (!shell.apiFetch) throw new Error("Shell API unavailable.");
    const res = await shell.apiFetch<{ host?: SshHostRecord; hosts?: SshHostRecord[] }>("/api/ssh/hosts", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
    hosts = res?.hosts ?? hosts;
    if (res?.host) {
      selected = res.host;
      mode = "detail";
    } else {
      mode = "list";
    }
    paint();
  };

  const deleteHost = async (id: string) => {
    if (!shell.apiFetch) throw new Error("Shell API unavailable.");
    const res = await shell.apiFetch<{ hosts?: SshHostRecord[] }>(
      `/api/ssh/hosts?id=${encodeURIComponent(id)}`,
      { method: "DELETE" },
    );
    hosts = res?.hosts ?? hosts.filter((h) => h.id !== id);
    latestProbe.delete(id);
    lastRunByHost.delete(id);
    selected = null;
    mode = "list";
    paint();
  };

  const paint = () => {
    const keepMake = makeShown && mode === "make" && !denied;
    if (!keepMake) {
      bodyDispose?.();
      bodyDispose = null;
      makeShown = false;
    }

    replaceAll(
      tabs,
      btn(
        sshMessages.plugin,
        mode === "list" || mode === "detail" ? "pmsb-btn pmsb-tab-active" : "pmsb-btn",
        () => {
          mode = "list";
          paint();
        },
        { attrs: { "data-ssh-tab": "list" } },
      ),
      btn(
        sshMessages.addHost,
        mode === "make" ? "pmsb-btn pmsb-tab-active" : "pmsb-btn",
        () => {
          mode = "make";
          paint();
        },
        { attrs: { "data-ssh-tab": "make" } },
      ),
      btn(
        sshMessages.test,
        mode === "probe" ? "pmsb-btn pmsb-tab-active" : "pmsb-btn",
        () => {
          mode = "probe";
          paint();
        },
        { attrs: { "data-ssh-tab": "probe" } },
      ),
    );
    refreshBtn.disabled = loading;

    if (denied) {
      const box = el("p", "pmsb-error", sshMessages.denied);
      box.setAttribute("data-ssh-denied", "");
      replaceAll(body, box);
      return;
    }

    if (keepMake) return;

    if (loading) {
      replaceAll(body, el("p", "pmsb-note", "Loading SSH hosts…"));
      return;
    }

    if (mode === "make") {
      makeShown = loaded; // Before that it lacks the aliases.
      bodyDispose = renderSshHostMake(body, {
        aliases,
        isOwner: isOwner(),
        onProbe: (addr) => probe(addr),
        onSave: (payload) => saveHost(payload),
        onCancel: () => {
          mode = "list";
          paint();
        },
      });
      return;
    }

    if (mode === "detail" && selected) {
      const host = selected;
      const last = lastRunByHost.get(host.id);
      bodyDispose = renderSshHostSettings(body, {
        host,
        aliases,
        isOwner: isOwner(),
        lastRun: last?.host === host.hostname && last.port === host.port ? last.run : null,
        onProbe: (addr) => probe(addr),
        onSaveAddress: (payload) => saveHost(payload),
        onDelete: (id) => deleteHost(id),
        onClose: () => {
          mode = "list";
          paint();
        },
      });
      return;
    }

    if (mode === "probe") {
      const probeCard = el("div", "pmsb-card");
      probeCard.appendChild(el("p", "pmsb-note", sshMessages.tcpOnlyNote));
      const hostSel = el("div", "pmsb-list");
      const outHost = el("div", "");
      let ticket = 0;
      if (hosts.length === 0) {
        hostSel.appendChild(el("p", "pmsb-muted", sshMessages.noHosts));
      } else {
        for (const h of hosts) {
          const row = el("div", "pmsb-list-item");
          row.append(
            el("span", "pmsb-list-item-name", `${h.alias || h.hostname} (${h.hostname}:${h.port || 22})`),
            btn(
              sshMessages.test,
              "pmsb-btn",
              () => {
                const current = ++ticket;
                replaceAll(outHost, el("p", "pmsb-note", `${sshMessages.testing} ${h.hostname}:${h.port}`));
                void probe({ id: h.id, host: h.hostname, port: h.port }).then((run) => {
                  if (current === ticket) renderTestPanel(outHost, { run });
                }).catch((err) => {
                  if (current === ticket) replaceAll(outHost, el("p", "pmsb-error", errorMessageOf(err)));
                });
              },
              { attrs: { "data-ssh-probe-host": h.id } },
            ),
          );
          hostSel.appendChild(row);
        }
      }
      probeCard.append(hostSel, outHost);
      replaceAll(body, probeCard);
      return;
    }

    const items: Node[] = [];
    if (error) {
      const errEl = el("p", "pmsb-error", error);
      errEl.setAttribute("role", "alert");
      items.push(errEl);
    }

    if (hosts.length === 0) {
      items.push(el("p", "pmsb-note", sshMessages.noHosts));
    } else {
      for (const h of hosts) {
        const row = el("div", "pmsb-list-item");
        row.setAttribute("data-ssh-host-row", h.id);
        const main = el("div", "pmsb-list-item-main");
        const addr = `${h.user ? `${h.user}@` : ""}${h.hostname}:${h.port || 22}`;
        main.append(el("span", "pmsb-list-item-name", h.alias || h.hostname), el("span", "pmsb-muted", addr));
        row.append(
          main,
          btn(
            "Open",
            "pmsb-btn",
            () => {
              selected = h;
              mode = "detail";
              paint();
            },
            { attrs: { "data-ssh-open": h.id } },
          ),
        );
        items.push(row);
      }
    }

    if (aliases.length > 0) {
      const aliasSec = el("div", "pmsb-section");
      aliasSec.appendChild(el("h4", "pmsb-heading", sshMessages.aliases));
      const policyNote = el("p", "pmsb-muted", sshMessages.policyPathNote);
      policyNote.setAttribute("data-ssh-policy-path", "");
      aliasSec.appendChild(policyNote);
      for (const a of aliases) {
        const row = el("div", "pmsb-list-item");
        row.setAttribute("data-ssh-config-alias", a.alias);
        row.append(
          el("span", "pmsb-list-item-name", a.alias),
          el("span", "pmsb-muted", `${a.user ? `${a.user}@` : ""}${a.hostname || a.alias}${a.port ? `:${a.port}` : ""}`),
        );
        aliasSec.appendChild(row);
      }
      items.push(aliasSec);
    } else {
      const policyNote = el("p", "pmsb-muted", sshMessages.policyPathNote);
      policyNote.setAttribute("data-ssh-policy-path", "");
      items.push(policyNote);
    }

    replaceAll(body, ...items);
  };

  paint();
  void load();

  return () => {
    disposed = true;
    bodyDispose?.();
    root.remove();
  };
}
