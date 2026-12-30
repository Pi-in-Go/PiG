// Port of upstream apps/p4/plugins/terminals/machine-terminals-part.tsx.
// Machine Settings overview grouping kept terminals into:
//   1. "Terminals in sessions" (with optional session link, archived/hidden labels)
//   2. "Terminals not in a session" (orphaned/lost terminals so none runs unseen)
// Supports readOnly mode and a Kill confirmation banner per row.

import { clearEl, el, setBoolAttr } from "./dom-utils.ts";
import { formatLocationWords, formatSinceTime, MESSAGES } from "./messages.ts";
import type { KeptOwnerRow, MachineTerminalRow } from "./types.ts";

export type MachineTerminalsPartProps = {
  readonly machineName?: string;
  readonly rows: readonly MachineTerminalRow[];
  readonly readOnly?: boolean;
  readonly narrow?: boolean;
  readonly onOpenSession?: (sessionId: string) => void;
  readonly onKill: (keptId: string) => Promise<void> | void;
};

export type MachineTerminalsPartHandle = {
  readonly element: HTMLElement;
  update: (rows: readonly MachineTerminalRow[]) => void;
};

function labelOfRow(row: MachineTerminalRow): string {
  if (row.number === undefined) {
    return row.name || MESSAGES.keptUnnamed;
  }
  return row.name ? MESSAGES.numbered(row.name, row.number) : MESSAGES.untitled(row.number);
}

export function createMachineTerminalsPart(
  initial: MachineTerminalsPartProps,
): MachineTerminalsPartHandle {
  const root = el("div", "pgt-machine", { "data-terminals-machine": "" });
  let rows = [...initial.rows];
  let asking: MachineTerminalRow | null = null;
  let pending = false;
  let failure: string | undefined;

  function renderConfirm(): HTMLElement | null {
    if (!asking) return null;
    const target = asking;
    const sheet = el("div", "pgt-confirm", {
      role: "alertdialog",
      "aria-label": MESSAGES.killKeptTitle,
      "data-terminals-kept-confirm": target.kept,
    });
    const title = el("h4", "pgt-confirm-title");
    title.textContent = MESSAGES.killKeptTitle;
    const text = el("p", "pgt-confirm-text");
    text.textContent =
      target.owner.kind === "session" && target.owner.name
        ? MESSAGES.killKeptSession(target.owner.name)
        : MESSAGES.killKeptText;

    const actions = el("div", "pgt-confirm-actions");
    const cancelBtn = el("button", "pgt-btn pgt-btn-ghost", {
      type: "button",
      "data-terminals-kept-cancel": target.kept,
      disabled: pending,
    });
    cancelBtn.textContent = MESSAGES.cancel;
    cancelBtn.addEventListener("click", () => {
      asking = null;
      failure = undefined;
      render();
    });

    const killBtn = el("button", "pgt-btn pgt-btn-danger", {
      type: "button",
      "data-terminals-kept-confirm-kill": target.kept,
      disabled: pending,
    });
    killBtn.textContent = MESSAGES.killAct;
    killBtn.addEventListener("click", async () => {
      if (pending) return;
      pending = true;
      failure = undefined;
      render();
      try {
        await initial.onKill(target.kept);
        rows = rows.filter((r) => r.kept !== target.kept);
        asking = null;
      } catch (err) {
        failure = err instanceof Error ? err.message : String(err);
      } finally {
        pending = false;
        render();
      }
    });

    actions.append(cancelBtn, killBtn);
    sheet.append(title, text);
    if (failure) {
      const why = el("p", "pgt-confirm-text pgt-error", { role: "alert" });
      why.textContent = failure;
      sheet.append(why);
    }
    sheet.append(actions);
    return sheet;
  }

  function renderRow(row: MachineTerminalRow): HTMLElement {
    const rowEl = el("div", "pgt-machine-row", {
      "data-terminals-kept": row.kept,
    });
    const lines = el("div", "pgt-machine-lines");
    const nameEl = el("span", "pgt-machine-name");
    nameEl.textContent = labelOfRow(row);
    lines.append(nameEl);

    const folderWords = row.folder
      ? formatLocationWords(initial.machineName, row.folder)
      : undefined;
    const stateText =
      row.exitCode === null
        ? MESSAGES.keptSince(formatSinceTime(row.startedAt))
        : MESSAGES.exitedShort(row.exitCode);
    const meta = el("span", "pgt-machine-meta", {
      title: folderWords?.full,
    });

    if (row.owner.kind === "session") {
      const owner = row.owner;
      const ownerLabel = owner.hidden
        ? MESSAGES.keptHiddenSession
        : owner.archived
          ? MESSAGES.keptArchived(owner.name || MESSAGES.keptUnnamed)
          : owner.name || MESSAGES.keptUnnamed;

      if (owner.sessionId && !owner.hidden && initial.onOpenSession) {
        const link = el("button", "pgt-again pgt-machine-link", {
          type: "button",
          "data-terminals-kept-session": owner.sessionId,
        });
        link.textContent = ownerLabel;
        link.addEventListener("click", () => initial.onOpenSession?.(owner.sessionId!));
        meta.append(link);
      } else {
        meta.append(ownerLabel);
      }
      meta.append(" · ");
    }

    meta.append(folderWords ? MESSAGES.keptWhere(folderWords.text, stateText) : stateText);
    lines.append(meta);
    rowEl.append(lines);

    if (!initial.readOnly) {
      const killBtn = el("button", "pgt-btn pgt-btn-danger pgt-touch", {
        type: "button",
        "data-terminals-kept-kill": row.kept,
        disabled: pending,
      });
      setBoolAttr(killBtn, "data-narrow", Boolean(initial.narrow));
      killBtn.textContent = MESSAGES.killAct;
      killBtn.addEventListener("click", () => {
        asking = row;
        failure = undefined;
        render();
      });
      rowEl.append(killBtn);
    }

    return rowEl;
  }

  function renderGroup(kind: KeptOwnerRow["kind"], headingText: string): void {
    const groupRows = rows.filter((r) => r.owner.kind === kind);
    if (groupRows.length === 0) return;
    const heading = el("h4", "pgt-machine-heading");
    heading.textContent = headingText;
    const list = el("div", "pgt-machine-list", {
      "data-terminals-kept-group": kind,
    });
    for (const row of groupRows) list.append(renderRow(row));
    root.append(heading, list);
  }

  function render(): void {
    clearEl(root);
    if (rows.length === 0) {
      const heading = el("h4", "pgt-machine-heading");
      heading.textContent = MESSAGES.terminals;
      const note = el("div", "pgt-machine-note", { "data-terminals-kept-none": "" });
      note.textContent = MESSAGES.noKept;
      root.append(heading, note);
      return;
    }

    renderGroup("session", MESSAGES.keptInSessions);
    renderGroup("lost", MESSAGES.keptLost);
    const confirm = renderConfirm();
    if (confirm) root.append(confirm);
  }

  render();
  return {
    element: root,
    update(nextRows) {
      rows = [...nextRows];
      if (asking && !rows.some((r) => r.kept === asking!.kept)) asking = null;
      render();
    },
  };
}
