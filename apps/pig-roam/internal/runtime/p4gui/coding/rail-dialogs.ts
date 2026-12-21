// Port of apps/p4/plugins/coding/rail-dialogs.tsx.
// Accessible modal/sheet dialogs for New, Rename, Archive, Delete (Remove), Share, and Move.

import { createIcon, el } from "./dom.ts";
import { type CodingShellLike, MSG, type PlaceOption, type RailDialog } from "./types.ts";

export interface RailDialogOptions {
  dialog: RailDialog;
  shell?: CodingShellLike;
  places?: readonly PlaceOption[];
  onClose: () => void;
  onCreate?: (workspace: string, kind: "session" | "project", name: string) => Promise<void>;
  onMoveWorkspace?: (workspace: string, targetParent: string) => Promise<void>;
}

export function renderRailDialog(opts: RailDialogOptions): HTMLElement {
  const { dialog, onClose } = opts;
  const backdrop = el("div", {
    className: "pgc-dialog-backdrop",
    dataset: { codingDialogKind: dialog.kind },
  });

  const close = () => {
    backdrop.remove();
    onClose();
  };

  backdrop.addEventListener("click", (ev) => {
    if (ev.target === backdrop) close();
  });

  const panel = el("div", {
    className: "pgc-dialog",
    attrs: { role: "dialog", "aria-modal": "true" },
  });

  const errorLine = el("div", {
    className: "pgc-error-line",
    attrs: { role: "alert" },
    dataset: { codingDialogError: "" },
  });
  errorLine.hidden = true;

  const setError = (err: unknown) => {
    errorLine.textContent = String((err as any)?.message || err || "Action failed.");
    errorLine.hidden = false;
  };

  const makeHead = (title: string): HTMLElement => {
    const closeBtn = el("button", {
      className: "pgc-icon-btn",
      attrs: { type: "button", "aria-label": MSG.close },
      children: [createIcon("close")],
    });
    closeBtn.addEventListener("click", close);
    return el("div", {
      className: "pgc-dialog-head",
      children: [el("h3", { className: "pgc-dialog-title", text: title }), closeBtn],
    });
  };

  const makeFooter = (primary: HTMLElement): HTMLElement => {
    const cancelBtn = el("button", {
      className: "pgc-btn pgc-btn-ghost",
      attrs: { type: "button" },
      dataset: { codingDialogCancel: "" },
      text: MSG.cancel,
    });
    cancelBtn.addEventListener("click", close);
    return el("div", { className: "pgc-dialog-actions", children: [cancelBtn, primary] });
  };

  panel.addEventListener("keydown", (ev: Event) => {
    if ((ev as KeyboardEvent).key === "Escape") {
      ev.preventDefault();
      close();
    }
  });

  switch (dialog.kind) {
    case "new": {
      panel.setAttribute("aria-label", MSG.newInPlace(dialog.name));
      panel.dataset.codingNewDialog = dialog.workspace;
      const kindSel = el("select", {
        className: "pgc-select",
        attrs: { "aria-label": "Kind" },
        dataset: { codingNewKind: "" },
        children: [
          el("option", { attrs: { value: "session" }, text: "Session" }),
          el("option", { attrs: { value: "project" }, text: "Project" }),
        ],
      });
      kindSel.value = "session";
      const nameInput = el("input", {
        className: "pgc-input",
        attrs: { type: "text", placeholder: "New session title", "aria-label": MSG.name },
        dataset: { codingNewName: "" },
      });
      const submitBtn = el("button", {
        className: "pgc-btn pgc-btn-primary",
        attrs: { type: "button" },
        dataset: { codingNewSubmit: "" },
        text: "Create",
      });
      submitBtn.addEventListener("click", async () => {
        const name = nameInput.value.trim() || "New session";
        try {
          await opts.onCreate?.(dialog.workspace, kindSel.value === "project" ? "project" : "session", name);
          close();
        } catch (err) {
          setError(err);
        }
      });
      panel.append(
        makeHead(MSG.newInPlace(dialog.name)),
        errorLine,
        el("div", { className: "pgc-dialog-body", children: [kindSel, nameInput] }),
        makeFooter(submitBtn)
      );
      break;
    }

    case "rename": {
      panel.setAttribute("aria-label", MSG.rename);
      panel.dataset.codingRename = "";
      const input = el("input", {
        className: "pgc-input",
        attrs: { type: "text", value: dialog.name, "aria-label": MSG.name },
        dataset: { codingRenameInput: "" },
      });
      input.value = dialog.name;
      const saveBtn = el("button", {
        className: "pgc-btn pgc-btn-primary",
        attrs: { type: "button" },
        dataset: { codingRenameSave: "" },
        text: MSG.save,
      });
      const submit = async () => {
        const next = input.value.trim();
        if (!next) {
          setError(new Error("Name cannot be empty."));
          return;
        }
        try {
          await dialog.rename(next);
          close();
        } catch (err) {
          setError(err);
        }
      };
      saveBtn.addEventListener("click", () => void submit());
      input.addEventListener("keydown", (ev: Event) => {
        if ((ev as KeyboardEvent).key === "Enter") {
          ev.preventDefault();
          void submit();
        }
      });
      panel.append(
        makeHead(MSG.rename),
        errorLine,
        el("div", { className: "pgc-dialog-body", children: [input] }),
        makeFooter(saveBtn)
      );
      break;
    }

    case "archive": {
      panel.setAttribute("aria-label", MSG.archiveTitle(dialog.row.name));
      panel.dataset.codingArchiveDialog = "";
      const confirmBtn = el("button", {
        className: "pgc-btn pgc-btn-primary",
        attrs: { type: "button" },
        dataset: { codingArchiveConfirm: "" },
        text: MSG.archiveAction,
      });
      confirmBtn.addEventListener("click", async () => {
        try {
          await dialog.archive();
          close();
        } catch (err) {
          setError(err);
        }
      });
      panel.append(
        makeHead(MSG.archiveTitle(dialog.row.name)),
        errorLine,
        el("div", { className: "pgc-dialog-body", children: [el("p", { text: MSG.archiveBody })] }),
        makeFooter(confirmBtn)
      );
      break;
    }

    case "remove": {
      const title = MSG.removeTitle(dialog.row.name);
      const body = dialog.row.kind === "workspace" ? MSG.removeWorkspace : MSG.removeThing;
      panel.setAttribute("aria-label", title);
      panel.dataset.codingConfirm = "";
      const delBtn = el("button", {
        className: "pgc-btn pgc-btn-danger",
        attrs: { type: "button" },
        dataset: { codingConfirmDelete: "" },
        text: MSG.removeHere,
      });
      delBtn.addEventListener("click", async () => {
        try {
          await dialog.remove();
          close();
        } catch (err) {
          setError(err);
        }
      });
      panel.append(
        makeHead(title),
        errorLine,
        el("div", { className: "pgc-dialog-body", children: [el("p", { text: body })] }),
        makeFooter(delBtn)
      );
      break;
    }

    case "share": {
      panel.setAttribute("aria-label", MSG.hereShare);
      panel.dataset.codingShareDialog = dialog.workspace;
      const body = el("div", { className: "pgc-dialog-body" });
      const status = el("div", { className: "pgc-muted", text: MSG.noInvites });
      const inviteBtn = el("button", {
        className: "pgc-btn pgc-btn-primary",
        attrs: { type: "button" },
        text: MSG.createInvite,
      });
      inviteBtn.addEventListener("click", async () => {
        if (!opts.shell?.createRemoteInvite) {
          status.textContent = "Remote invites are unavailable in this shell.";
          return;
        }
        try {
          const res = await opts.shell.createRemoteInvite({ workspace: dialog.workspace, role: "member" });
          status.textContent = res?.url ? `Invite created: ${res.url}` : "Invite created.";
        } catch (err) {
          setError(err);
        }
      });
      body.append(el("p", { text: `Share access to “${dialog.name}”.` }), status);
      panel.append(makeHead(MSG.hereShare), errorLine, body, makeFooter(inviteBtn));
      break;
    }

    case "move-workspace":
    case "move-thing": {
      panel.setAttribute("aria-label", MSG.move);
      panel.dataset.codingMoveDialog = "";
      const sel = el("select", {
        className: "pgc-select",
        attrs: { "aria-label": MSG.moveTarget },
        dataset: { codingMoveTarget: "" },
      });
      for (const p of opts.places || []) {
        if (dialog.kind === "move-workspace" && p.workspace === dialog.workspace) continue;
        sel.appendChild(el("option", { attrs: { value: p.workspace }, text: p.name }));
      }
      const moveBtn = el("button", {
        className: "pgc-btn pgc-btn-primary",
        attrs: { type: "button" },
        text: "Move",
      });
      moveBtn.addEventListener("click", async () => {
        try {
          if (dialog.kind === "move-workspace" && sel.value) {
            await opts.onMoveWorkspace?.(dialog.workspace, sel.value);
          }
          close();
        } catch (err) {
          setError(err);
        }
      });
      panel.append(
        makeHead(`${MSG.move} ${dialog.name}`),
        errorLine,
        el("div", { className: "pgc-dialog-body", children: [sel] }),
        makeFooter(moveBtn)
      );
      break;
    }
  }

  backdrop.appendChild(panel);
  return backdrop;
}
