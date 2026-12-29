// Port of upstream apps/p4/plugins/terminals/terminal-footer.tsx.
// Status line with middle-dot separators: location, state, server VT engine badge,
// and "Start again here" button when the terminal has ended.

import { el, setBoolAttr } from "./dom-utils.ts";
import { formatLocationWords, MESSAGES } from "./messages.ts";
import { hereWords } from "./new-terminal.ts";
import type { ConnectionState, PaneControls, TerminalRow } from "./types.ts";

export type TerminalFooterProps = {
  readonly controls: PaneControls;
  readonly row: TerminalRow;
  readonly connection: ConnectionState;
  readonly reachable: boolean;
};

function separator(): HTMLSpanElement {
  const sep = el("span", "pgt-sep", { "aria-hidden": "true" });
  sep.textContent = "·";
  return sep;
}

export function createTerminalFooter(props: TerminalFooterProps): HTMLElement {
  const { controls, row, connection, reachable } = props;
  const footer = el("div", "pgt-footer", {
    "data-terminals-footer": row.terminal,
  });

  const machineName = controls.machines.find((m) => m.machine === row.location.machine)?.name;
  const where = formatLocationWords(machineName, row.location.folder || row.cwd, controls.home);
  if (where) {
    const whereEl = el("span", "pgt-where", {
      "data-terminals-where": "",
      title: where.full,
    });
    whereEl.textContent = where.text;
    footer.append(whereEl, separator());
  }

  const stateText =
    row.run.kind === "ended"
      ? row.run.exitCode === null
        ? MESSAGES.exitedUnknown
        : MESSAGES.exited(row.run.exitCode)
      : !reachable
        ? MESSAGES.unreachable
        : connection === "connected"
          ? MESSAGES.running
          : MESSAGES.connecting;

  const stateEl = el("span", "pgt-state", {
    role: "status",
    "data-terminals-state": "",
    "data-terminals-exit": row.run.kind === "ended" ? "" : undefined,
  });
  stateEl.textContent = stateText;
  footer.append(stateEl);

  if (controls.engine) {
    footer.append(separator());
    const engineEl = el("span", "pgt-engine", { "data-terminals-engine": controls.engine });
    engineEl.textContent = controls.engine;
    footer.append(engineEl);
  }

  if (row.run.kind === "ended") {
    footer.append(separator());
    const again = el("button", "pgt-again", {
      type: "button",
      "data-terminals-again": "",
      disabled: controls.pending,
    });
    setBoolAttr(again, "data-narrow", controls.narrow);
    again.textContent = MESSAGES.startAgain;
    again.addEventListener("click", () => controls.again(row));
    footer.append(again);
  }

  return footer;
}

/** The footer while no terminal shows: where New opens, when it may. */
export function createOpensFooter(controls: PaneControls): HTMLElement | undefined {
  const here = hereWords(controls);
  if (!here) return undefined;
  const footer = el("div", "pgt-footer", { "data-terminals-opens-footer": "" });
  const where = el("span", "pgt-where", { "data-terminals-opens-at": "", title: here.full });
  where.textContent = MESSAGES.opensAt(here.text);
  footer.append(where);
  return footer;
}
