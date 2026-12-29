// Web facet entrypoint for @pig-roam/gui-terminals-ui.
// Port of upstream apps/p4/plugins/terminals/web.tsx onto PiG Roam's CSP-strict
// pure-TypeScript plugin host and server-side libghostty-vt JSON cell stream.

import { defineFacet } from "@pig-roam/app/v1/web";
import { clearEl, ensureStylesheet } from "./dom-utils.ts";
import { createMachineTerminalsPart } from "./machine-terminals-part.ts";
import { MESSAGES } from "./messages.ts";
import { closeIfLive, createTerminalsPane, TERMINALS_PANE_ID, type TerminalsPaneHandle } from "./terminals-pane.ts";
import { registerTerminalToolCards } from "./tool-cards.ts";
import type { MachineTerminalRow } from "./types.ts";

export const PACKAGE_NAME = "@pig-roam/gui-terminals-ui";

export default defineFacet((host) => {
  const disposers: Array<() => void> = [];
  let activePane: TerminalsPaneHandle | null = null;
  // The server owns one PTY per socket. Inspector unmount is navigation,
  // not an instruction to hang up every running shell.
  let retainedPane: TerminalsPaneHandle | null = null;
  let mount = 0;
  let pendingTerminalId: string | undefined;
  let pendingNewOnMount = false;

  // Load plugin stylesheet once, guarded against duplicate <link> elements.
  ensureStylesheet(host.shell.pluginAssetUrl(PACKAGE_NAME, "styles.css"));

  const openTerminalInPane = (terminalId?: string) => {
    if (terminalId) {
      if (activePane) activePane.selectTerminal(terminalId);
      else pendingTerminalId = terminalId;
    }
    host.shell.setState?.({ activeRoute: "coding", inspectorTab: "terminals" });
  };

  const mountPane = (container: HTMLElement): (() => void) => {
    clearEl(container);
    const initialId = pendingTerminalId;
    pendingTerminalId = undefined;
    const shouldOpenNew = pendingNewOnMount;
    pendingNewOnMount = false;
    const generation = ++mount;
    const pane = retainedPane ??= createTerminalsPane({ shell: host.shell });
    if (initialId) pane.selectTerminal(initialId);
    activePane = pane;
    container.append(pane.element);
    void pane.refresh().then(() => {
      if (shouldOpenNew && retainedPane === pane) {
        void pane.openNew({ kind: "session" });
      }
    });
    return () => {
      if (mount !== generation) return;
      activePane = null;
      pane.element.remove();
    };
  };

  // Side pane inspector view (matches upstream SessionParts below-transcript placement).
  disposers.push(
    host.registerView({
      id: TERMINALS_PANE_ID,
      slot: "inspector",
      title: MESSAGES.title,
      order: 30,
      render: (container) => mountPane(container),
    }),
  );

  // Coding inspector tab shortcut for direct access alongside files/diff.
  disposers.push(
    host.registerCodingInspectorTab({
      id: "terminals",
      label: MESSAGES.title,
      order: 30,
      render: (container) => mountPane(container),
    }),
  );

  // Machine Settings kept terminals overview part.
  disposers.push(
    host.registerView({
      id: "pi.terminals.machine-terminals",
      slot: "inspector",
      title: "Machine Terminals",
      order: 95,
      render: (container) => {
        clearEl(container);
        let disposed = false;
        const errBox = document.createElement("div");
        errBox.className = "pgt-error";
        errBox.setAttribute("role", "alert");
        errBox.hidden = true;
        const part = createMachineTerminalsPart({
          machineName: MESSAGES.thisDevice,
          rows: [],
          onOpenSession: () => {
            host.shell.setState?.({ activeRoute: "coding" });
          },
          onKill: async (keptId) => {
            await closeIfLive(host.shell, keptId);
          },
        });
        let request = 0;
        const refreshList = () => {
          const mine = ++request;
          errBox.hidden = true;
          errBox.textContent = "";
          void host.shell.listTerminals().then(
            (listed) => {
              if (disposed || mine !== request) return;
              const rows: MachineTerminalRow[] = listed.terminals.map((t) => {
                const numMatch = t.id.match(/(\d+)$/);
                return {
                  kept: t.id,
                  number: numMatch ? Number(numMatch[1]) : undefined,
                  name: "",
                  folder: t.cwd,
                  startedAt: t.createdAt || new Date().toISOString(),
                  exitCode: null,
                  owner: {
                    kind: "session",
                    name: host.shell.getState().cwd || MESSAGES.thisDevice,
                  },
                };
              });
              part.update(rows);
            },
            (err) => {
              if (disposed || mine !== request) return;
              errBox.textContent = String((err as any)?.message || err || "Failed to load terminals.");
              errBox.hidden = false;
            },
          );
        };
        const bar = document.createElement("div");
        bar.className = "pgt-machine-bar";
        const refreshBtn = document.createElement("button");
        refreshBtn.type = "button";
        refreshBtn.className = "pgt-btn pgt-btn-ghost";
        refreshBtn.dataset.terminalsMachineRefresh = "";
        refreshBtn.textContent = "Refresh";
        refreshBtn.addEventListener("click", refreshList);
        bar.append(refreshBtn);
        container.append(bar, errBox, part.element);
        refreshList();
        return () => {
          disposed = true;
        };
      },
    }),
  );

  // Register all six agent terminal tool cards.
  disposers.push(registerTerminalToolCards(host, openTerminalInPane));

  // Palette actions & shortcut help.
  disposers.push(
    host.registerPaletteAction({
      id: "pi.terminals.open",
      label: "Open Terminals",
      category: "Terminals",
      keywords: "terminal shell console pty",
      run: () => openTerminalInPane(),
    }),
  );
  disposers.push(
    host.registerPaletteAction({
      id: "pi.terminals.new",
      label: "New Terminal",
      category: "Terminals",
      keywords: "new terminal shell spawn",
      run: () => {
        if (activePane) {
          const pane = activePane;
          openTerminalInPane();
          void pane.openNew({ kind: "session" });
        } else {
          pendingNewOnMount = true;
          openTerminalInPane();
        }
      },
    }),
  );
  disposers.push(
    host.registerShortcutHelp("Terminals", "Ctrl+C / Ctrl+D", "Send interrupt or EOF to active terminal"),
  );
  disposers.push(
    host.registerShortcutHelp("Terminals", "Arrows", "Resize terminal list splitter when focused"),
  );

  return () => {
    retainedPane?.dispose();
    retainedPane = activePane = null;
    for (const d of disposers) d();
    disposers.length = 0;
  };
});
