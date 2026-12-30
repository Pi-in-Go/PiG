// Ported from upstream v1.10.0 plugins/mcp/files-settings.tsx.
// Renders mcp.json switches (make + settings), discovered redacted servers grouped by source, and problems/refused rows.

import { mcpMessages } from "./messages.ts";
import { renderStatusDot, statusOf, statusWords } from "./mcp-server-settings.ts";
import { btn, el, replaceAll } from "./types.ts";

export interface McpFilesSwitches {
  readonly machineFile: boolean;
  readonly projectFile: boolean;
}

export const FIRST_SWITCHES: McpFilesSwitches = { machineFile: true, projectFile: false };

export interface McpConfigServerEntry {
  readonly id?: string;
  readonly name: string;
  readonly source: string;
  readonly scope?: string;
  readonly transport: string;
  readonly commandOrUrl?: string;
  readonly command?: string;
  readonly url?: string;
  readonly envKeys?: readonly string[];
  readonly configuredHeaders?: readonly string[];
  readonly enabled: boolean;
  readonly status?: string;
  readonly problem?: string;
  readonly tools?: readonly string[];
}

export interface McpConfigProblem {
  readonly source: string;
  readonly reason: string;
  readonly server?: string | null;
}

export function renderMcpFilesMake(
  container: HTMLElement,
  opts: { initial?: McpFilesSwitches; onState?: (state: McpFilesSwitches) => void } = {},
): () => void {
  let values: McpFilesSwitches = opts.initial ? { ...opts.initial } : { ...FIRST_SWITCHES };
  const root = el("div", "pmsb-card");
  root.setAttribute("data-mcp-files-make", "");
  root.appendChild(el("p", "pmsb-note", mcpMessages.filesNote));
  const listHost = el("div", "pmsb-list");
  root.appendChild(listHost);
  replaceAll(container, root);

  for (const name of ["machineFile", "projectFile"] as const) {
    listHost.appendChild(makeSwitchRow(name, mcpMessages[name], values[name], false, (on) => {
      values = { ...values, [name]: on };
      opts.onState?.(values);
    }));
  }
  opts.onState?.(values);
  return () => root.remove();
}

function makeSwitchRow(
  name: keyof McpFilesSwitches,
  label: string,
  checked: boolean,
  disabled: boolean,
  onChange?: (next: boolean) => void,
): HTMLElement {
  const row = el("label", "pmsb-list-item");
  row.setAttribute("data-mcp-files-switch", name);
  const text = el("span", "pmsb-label", label);
  text.appendChild(el("span", "pmsb-muted", name === "machineFile" ? "~/.pig-roam/mcp.json" : ".pi/mcp.json"));
  const cb = document.createElement("input");
  cb.type = "checkbox";
  cb.setAttribute("role", "switch");
  cb.checked = checked;
  cb.disabled = disabled || !onChange;
  if (onChange) {
    cb.addEventListener("change", () => onChange(cb.checked));
  }
  row.append(text, cb);
  return row;
}

export interface McpFilesSettingsOptions {
  switches: McpFilesSwitches;
  servers: readonly McpConfigServerEntry[];
  problems: readonly McpConfigProblem[];
  readOnly?: boolean;
  /** The servers are being asked for their state. */
  checking?: boolean;
  pending?: boolean;
  error?: string;
  onTurn?: (name: keyof McpFilesSwitches, on: boolean) => void;
  onSelectServer?: (entry: McpConfigServerEntry) => void;
  onToggleServer?: (entry: McpConfigServerEntry, enabled: boolean) => void;
}

export function renderMcpFilesSettings(container: HTMLElement, opts: McpFilesSettingsOptions): () => void {
  const root = el("div", "pmsb-list");
  root.setAttribute("data-mcp-files-settings", "");

  const note = el("p", "pmsb-note", mcpMessages.filesNote);
  note.setAttribute("data-mcp-files-note", "");
  root.appendChild(note);

  const policyBox = el("div", "pmsb-list");
  policyBox.setAttribute("data-mcp-policy-locks", "");
  const lockMachine = el("p", "pmsb-muted", mcpMessages.policyLockMachine);
  lockMachine.setAttribute("data-mcp-policy-lock", "machine");
  const lockProject = el("p", "pmsb-muted", mcpMessages.policyLockProject);
  lockProject.setAttribute("data-mcp-policy-lock", "project");
  policyBox.append(lockMachine, lockProject);
  root.appendChild(policyBox);

  const switchesBox = el("div", "pmsb-list");
  const results = el("div", "pmsb-list");
  let switches = opts.switches;
  for (const name of ["machineFile", "projectFile"] as const) {
    switchesBox.appendChild(makeSwitchRow(
      name, mcpMessages[name], switches[name], Boolean(opts.pending || opts.readOnly),
      opts.readOnly || !opts.onTurn ? undefined : (on) => {
        switches = { ...switches, [name]: on };
        renderSources(results, opts, switches);
        opts.onTurn!(name, on);
      },
    ));
  }
  root.appendChild(switchesBox);

  if (opts.error) {
    const errEl = el("p", "pmsb-error", opts.error);
    errEl.setAttribute("role", "alert");
    root.appendChild(errEl);
  }

  renderSources(results, opts, switches);
  root.appendChild(results);
  replaceAll(container, root);
  return () => root.remove();
}

// Filtering changes only the results, not the focused switch or the surrounding tabs.
function renderSources(root: HTMLElement, opts: McpFilesSettingsOptions, switches: McpFilesSwitches): void {
  root.replaceChildren();
  const bySource = new Map<string, McpConfigServerEntry[]>();
  for (const s of opts.servers) {
    const list = bySource.get(s.source) ?? [];
    list.push(s);
    bySource.set(s.source, list);
  }

  let anyVisible = false;

  if (opts.servers.length === 0 && opts.problems.length === 0) {
    const none = el("p", "pmsb-note", mcpMessages.filesNone);
    none.setAttribute("data-mcp-files-state", "filesNone");
    root.appendChild(none);
  } else {
    for (const [source, list] of bySource.entries()) {
      const place = el("div", "pmsb-section");
      place.setAttribute("data-mcp-files-place", source);
      const heading = el("h4", "pmsb-heading", source);
      heading.setAttribute("data-mcp-files-folder", "");
      place.appendChild(heading);

      const isProject = source.startsWith("workspace:") || list.some((s) => s.scope === "project");
      if (isProject && !switches.projectFile) {
        const off = el("p", "pmsb-note", mcpMessages.projectFileOff(source));
        off.setAttribute("data-mcp-file-off", "project");
        place.appendChild(off);
      } else if (!isProject && !switches.machineFile) {
        const off = el("p", "pmsb-note", mcpMessages.fileOff(source));
        off.setAttribute("data-mcp-file-off", "machine");
        place.appendChild(off);
      }

      if (isProject ? !switches.projectFile : !switches.machineFile) {
        root.appendChild(place);
        continue;
      }
      anyVisible = true;
      for (const srv of list) {
        const row = el("div", "pmsb-list-item");
        row.setAttribute("data-mcp-file-server", srv.name);
        const main = el("div", "pmsb-list-item-main");
        const status = statusOf(srv, Boolean(opts.checking));
        const nameRow = el("div", "pmsb-row");
        nameRow.append(
          renderStatusDot(status.kind),
          el("span", "pmsb-list-item-name", srv.name),
          el("span", "pmsb-badge", srv.transport || "stdio"),
        );
        const target = srv.commandOrUrl || srv.url || srv.command || "";
        if (target) main.append(nameRow, el("span", "pmsb-muted", target));
        else main.append(nameRow);
        main.append(el("span", "pmsb-muted", statusWords(status, srv.tools?.length ?? 0)));
        if (status.kind !== "disabled" && srv.problem) main.append(el("span", "pmsb-muted", srv.problem));

        const controls = el("div", "pmsb-actions");
        if (opts.onToggleServer && srv.id && !opts.readOnly) {
          controls.appendChild(
            btn(
              srv.enabled ? mcpMessages.disable : mcpMessages.enable,
              "pmsb-btn",
              () => opts.onToggleServer!(srv, !srv.enabled),
              { disabled: opts.pending, attrs: { "data-mcp-row-toggle": srv.id } },
            ),
          );
        }
        if (opts.onSelectServer) {
          controls.appendChild(
            btn(mcpMessages.details, "pmsb-btn", () => opts.onSelectServer!(srv), {
              attrs: { "data-mcp-row-open": srv.name },
            }),
          );
        }
        row.append(main, controls);
        place.appendChild(row);
      }
      root.appendChild(place);
    }

    if (opts.servers.length > 0 && !anyVisible) {
      root.appendChild(el("p", "pmsb-note", "All discovered servers are hidden by the switches above."));
    }
  }

  for (const p of opts.problems) {
    if (p.server) {
      const refRow = el("div", "pmsb-list-item");
      refRow.setAttribute("data-mcp-file-refused", p.server);
      const main = el("div", "pmsb-list-item-main");
      const line = el("div", "pmsb-row");
      line.append(renderStatusDot("notLoaded"), el("span", "pmsb-list-item-name", `${p.server} · ${mcpMessages.notLoaded}`));
      main.append(line, el("span", "pmsb-muted", `${p.source}: ${p.reason}`));
      refRow.appendChild(main);
      root.appendChild(refRow);
    } else {
      const noteRow = el("p", "pmsb-error", `${p.source}: ${p.reason}`);
      noteRow.setAttribute("data-mcp-file-problem", p.source);
      root.appendChild(noteRow);
    }
  }
}
