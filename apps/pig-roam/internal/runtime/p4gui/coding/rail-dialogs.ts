// Port of apps/p4/plugins/coding/rail-dialogs.tsx.
// Accessible modal/sheet dialogs for New, Rename, Archive, Delete (Remove), Share, and Move.

import { openCommandPage } from "./command-page.ts";
import { basenameOf, createIcon, el } from "./dom.ts";
import { folderPage } from "./folder-page.ts";
import { modelWords, type StartModel } from "./start-composer.ts";
import type { RailStore } from "./rail-data.ts";
import { type CodingShellLike, MSG, type PlaceOption, type ProjectChoices, type RailDialog } from "./types.ts";

export interface RailDialogOptions {
  dialog: RailDialog;
  shell?: CodingShellLike;
  places?: readonly PlaceOption[];
  onClose: () => void;
  onCreate?: (workspace: string, kind: "session" | "project", name: string, folder?: string, project?: ProjectChoices) => Promise<unknown>;
  /** What sharing a place shares, and its id at the server. */
  share?: Pick<RailStore, "shares" | "shareId">;
  onMoveWorkspace?: (workspace: string, targetParent: string) => Promise<void>;
  onMoveThing?: (thing: string, fromWorkspace: string, targetWorkspace: string) => Promise<void>;
}

export function renderRailDialog(opts: RailDialogOptions): HTMLElement {
  const { dialog, onClose } = opts;
  // Modal, so it covers the top bar too, keeps the keyboard inside and returns it on close.
  const backdrop = el("dialog", {
    className: "pgc-dialog-backdrop",
    dataset: { codingDialogKind: dialog.kind },
  });

  const close = () => {
    backdrop.close?.();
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

  const makeFooter = (primary: HTMLElement, note?: HTMLElement): HTMLElement => {
    const cancelBtn = el("button", {
      className: "pgc-btn pgc-btn-ghost",
      attrs: { type: "button" },
      dataset: { codingDialogCancel: "" },
      text: MSG.cancel,
    });
    cancelBtn.addEventListener("click", close);
    return el("div", { className: "pgc-dialog-actions", children: note ? [note, cancelBtn, primary] : [cancelBtn, primary] });
  };

  backdrop.addEventListener("cancel", (ev: Event) => {
    ev.preventDefault();
    close();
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
      kindSel.value = dialog.make ?? "session";
      const nameInput = el("input", {
        className: "pgc-input",
        attrs: { type: "text", placeholder: "New session title", "aria-label": MSG.name },
        dataset: { codingNewName: "" },
      });
      // A project is a folder; its name is the folder's until another is typed.
      const folderInput = el("input", {
        className: "pgc-input",
        attrs: { type: "text", placeholder: MSG.chooseShort, "aria-label": MSG.folder, spellcheck: "false", autocomplete: "off" },
        dataset: { codingNewFolder: "" },
      });
      const submitBtn = el("button", {
        className: "pgc-btn pgc-btn-primary",
        attrs: { type: "button" },
        dataset: { codingNewSubmit: "" },
      });
      const missing = el("span", { className: "pgc-muted pgc-dialog-missing", attrs: { role: "status" } });
      const line = (label: string, control: HTMLElement, more?: HTMLElement) =>
        el("label", { className: "pgc-dialog-line", children: [el("span", { text: label }), control, more] });
      const folderHolder = el("span", { className: "pgc-dialog-choose" });
      let folderOpen = false;
      const chooseFolder = () => {
        if (folderOpen || typeof opts.shell?.apiFetch !== "function") return;
        folderOpen = true;
        openCommandPage(folderHolder, folderPage({
          shell: opts.shell,
          title: MSG.changeLocation,
          value: folderInput.value.trim() || undefined,
          onPick: (folder) => {
            folderInput.value = folder;
            sync();
          },
        }), () => {
          folderOpen = false;
          folderInput.focus();
        });
      };
      if (opts.shell) {
        folderHolder.appendChild(el("button", {
          className: "pgc-icon-btn",
          attrs: { type: "button", "aria-label": MSG.chooseAFolder, title: MSG.chooseAFolder },
          dataset: { codingNewFolderChoose: "" },
          children: [createIcon("chevron")],
        }));
        // The label hands a press on the row to the field, where a path may also be typed.
        folderInput.addEventListener("click", chooseFolder);
        folderHolder.querySelector("button")!.addEventListener("click", chooseFolder);
      }
      // Untouched, the model is the nearest Session defaults' one, and that is what is sent.
      const modelSel = el("select", { className: "pgc-select", attrs: { "aria-label": MSG.model }, dataset: { codingNewModel: "" } });
      modelSel.append(el("option", { attrs: { value: "" }, text: MSG.chooseModel }));
      const privateBox = el("input", { attrs: { type: "checkbox", "aria-label": MSG.private }, dataset: { codingNewPrivate: "" } });
      const projectLines = [
        line(MSG.folder, folderInput, folderHolder),
        line(MSG.model, modelSel),
        el("label", {
          className: "pgc-dialog-line pgc-dialog-private",
          children: [
            el("span", { children: [el("span", { text: MSG.private }), el("small", { className: "pgc-muted", text: MSG.privateHint })] }),
            privateBox,
          ],
        }),
      ];
      // The defaults failed: Make is held with why, never a guess.
      let defaults: "ready" | "loading" | { readonly error: string } = "ready";
      const readModels = async (api: NonNullable<CodingShellLike["apiFetch"]>) => {
        defaults = "loading";
        try {
          const [offered, nearest] = await Promise.all([
            api<{ models?: readonly (StartModel & { readonly model?: string })[] }>("/api/models"),
            api<{ defaults?: { model?: { provider: string; model: string } | null } }>("/api/sessions/defaults"),
          ]);
          const chosen = nearest?.defaults?.model;
          for (const model of offered?.models ?? []) {
            const words = modelWords(model);
            modelSel.append(el("option", { attrs: { value: model.id }, text: words.provider ? `${words.name} (${words.provider})` : words.name }));
            if (chosen && !modelSel.value && model.provider === chosen.provider && model.model === chosen.model) modelSel.value = model.id;
          }
          defaults = "ready";
        } catch (err) {
          defaults = { error: String((err as Error)?.message || err) };
        }
        sync();
      };
      const sync = () => {
        const project = kindSel.value === "project";
        const folder = folderInput.value.trim();
        for (const row of projectLines) row.hidden = !project;
        nameInput.setAttribute("placeholder", project ? (folder ? basenameOf(folder) : MSG.project) : "New session title");
        submitBtn.textContent = project ? MSG.makeProject : "Create";
        const noFolder = !/^(\/|[A-Za-z]:[\\/])/.test(folder);
        submitBtn.disabled = project && (noFolder || defaults !== "ready");
        missing.textContent = typeof defaults === "object" ? defaults.error : noFolder ? MSG.chooseItsFolder : "";
        missing.hidden = !submitBtn.disabled;
      };
      if (typeof opts.shell?.apiFetch === "function") void readModels(opts.shell.apiFetch);
      kindSel.addEventListener("change", sync);
      folderInput.addEventListener("input", sync);
      const submit = async () => {
        if (submitBtn.disabled) return;
        const project = kindSel.value === "project";
        const folder = folderInput.value.trim();
        const name = nameInput.value.trim() || (project ? basenameOf(folder) : "New session");
        const choices: ProjectChoices = { ...(modelSel.value ? { model: modelSel.value } : {}), ...(privateBox.checked ? { private: true } : {}) };
        submitBtn.disabled = true;
        errorLine.hidden = true;
        try {
          if (!opts.onCreate) {
            throw new Error("Creation handler is unavailable.");
          }
          if (!project) await opts.onCreate(dialog.workspace, "session", name);
          else if (Object.keys(choices).length) await opts.onCreate(dialog.workspace, "project", name, folder, choices);
          else await opts.onCreate(dialog.workspace, "project", name, folder);
          close();
        } catch (err) {
          submitBtn.disabled = false;
          setError(err);
        }
      };
      submitBtn.addEventListener("click", submit);
      for (const field of [folderInput, nameInput]) {
        field.addEventListener("keydown", (ev: Event) => {
          if ((ev as KeyboardEvent).key !== "Enter" || (ev as KeyboardEvent).isComposing) return;
          ev.preventDefault();
          void submit();
        });
      }
      const kindLine = line(MSG.kind, kindSel);
      // Asked for a project, it is the project's own form: its name first, as a title.
      kindLine.hidden = dialog.make === "project";
      const nameLine = el("label", {
        className: "pgc-dialog-name",
        children: [createIcon(dialog.make === "project" ? "folder" : "edit"), nameInput],
      });
      sync();
      panel.append(
        makeHead(MSG.newInPlace(dialog.name)),
        errorLine,
        el("div", { className: "pgc-dialog-body", children: [nameLine, kindLine, ...projectLines] }),
        makeFooter(submitBtn, missing)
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
        if (saveBtn.disabled) return;
        const next = input.value.trim();
        if (!next) {
          setError(new Error("Name cannot be empty."));
          return;
        }
        saveBtn.disabled = true;
        errorLine.hidden = true;
        try {
          await dialog.rename(next);
          close();
        } catch (err) {
          saveBtn.disabled = false;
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
        if (confirmBtn.disabled) return;
        confirmBtn.disabled = true;
        errorLine.hidden = true;
        try {
          await dialog.archive();
          close();
        } catch (err) {
          confirmBtn.disabled = false;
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
        if (delBtn.disabled) return;
        delBtn.disabled = true;
        errorLine.hidden = true;
        try {
          await dialog.remove();
          close();
        } catch (err) {
          delBtn.disabled = false;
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
      const shared = opts.share ? opts.share.shares(dialog.workspace) : { place: dialog.workspace, name: dialog.name };
      const body = el("div", { className: "pgc-dialog-body" });
      const status = el("div", { className: "pgc-muted", text: MSG.noInvites });
      const inviteBtn = el("button", {
        className: "pgc-btn pgc-btn-primary",
        attrs: { type: "button" },
        text: MSG.createInvite,
      });
      const role = el("select", { className: "pgc-select", attrs: { "aria-label": MSG.inviteRole } });
      role.append(el("option", { attrs: { value: "member" }, text: MSG.roleMember }), el("option", { attrs: { value: "guest" }, text: MSG.roleGuest }));
      role.value = "member";
      const asGuest = () => role.value === "guest";
      const may = el("p", { className: "pgc-muted", text: MSG.memberMay });
      role.addEventListener("change", () => { may.textContent = asGuest() ? MSG.guestMay : MSG.memberMay; });
      inviteBtn.addEventListener("click", async () => {
        if (inviteBtn.disabled) return;
        inviteBtn.disabled = true;
        errorLine.hidden = true;
        try {
          let url = "";
          const workspace = shared && opts.share ? await opts.share.shareId(shared.place) : dialog.workspace;
          if (opts.shell?.createRemoteInvite) {
            const res = await opts.shell.createRemoteInvite({ workspace, role: asGuest() ? "guest" : "member" });
            url = String(res?.url || "");
          } else if (typeof opts.shell?.apiFetch === "function") {
            const res = await opts.shell.apiFetch<{ url?: string }>("/api/things/invites", {
              method: "POST",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify({ workspace, role: asGuest() ? "guest" : "member", uses: "one" }),
            });
            url = String(res?.url || "");
          } else {
            status.textContent = "Remote invites are unavailable in this shell.";
            return;
          }
          if (url && opts.shell?.inviteLink) status.replaceChildren(...opts.shell.inviteLink(url));
          else status.textContent = url ? `Invite created: ${url}` : "Invite created.";
        } catch (err) {
          setError(err);
        } finally {
          inviteBtn.disabled = false;
        }
      });
      if (!shared) {
        body.append(el("p", { text: MSG.shareNoProject }));
        panel.append(makeHead(MSG.hereShare), body);
        break;
      }
      const within = Boolean(dialog.thing) || shared.place !== dialog.workspace;
      body.append(el("p", { text: within ? MSG.shareWithin(shared.name) : MSG.shareProject(dialog.name) }), role, may, status);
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
      let firstValue = "";
      for (const p of opts.places || []) {
        if (dialog.kind === "move-workspace" && p.workspace === dialog.workspace) continue;
        if (dialog.kind === "move-thing" && p.workspace === dialog.from) continue;
        if (!firstValue) firstValue = p.workspace;
        sel.appendChild(el("option", { attrs: { value: p.workspace }, text: p.name }));
      }
      if (!sel.value && firstValue) sel.value = firstValue;
      const noTargets = sel.children.length === 0;
      const moveBtn = el("button", {
        className: "pgc-btn pgc-btn-primary",
        attrs: { type: "button", ...(noTargets ? { disabled: true, title: "No other place available" } : {}) },
        text: "Move",
      });
      moveBtn.addEventListener("click", async () => {
        if (moveBtn.disabled || !sel.value) return;
        moveBtn.disabled = true;
        errorLine.hidden = true;
        try {
          if (dialog.kind === "move-workspace") {
            if (!opts.onMoveWorkspace) throw new Error("Move workspace is unavailable.");
            await opts.onMoveWorkspace(dialog.workspace, sel.value);
          } else if (dialog.kind === "move-thing") {
            if (!opts.onMoveThing) throw new Error("Move item is unavailable.");
            await opts.onMoveThing(dialog.thing, dialog.from, sel.value);
          }
          close();
        } catch (err) {
          moveBtn.disabled = false;
          setError(err);
        }
      });
      const moveBody = el("div", {
        className: "pgc-dialog-body",
        children: [noTargets ? el("p", { className: "pgc-muted", text: "No other place available." }) : sel],
      });
      panel.append(
        makeHead(`${MSG.move} ${dialog.name}`),
        errorLine,
        moveBody,
        makeFooter(moveBtn)
      );
      break;
    }
  }

  // The caller mounts the dialog; then its first field, or Cancel, takes the keyboard.
  queueMicrotask(() => {
    if (backdrop.isConnected) backdrop.showModal?.();
    const fields = [...panel.querySelectorAll<HTMLElement>("input")].filter((field) => !field.closest("[hidden]"));
    (fields.find((field) => field.dataset.codingNewFolder !== undefined) ?? fields[0] ?? panel.querySelector<HTMLElement>("[data-coding-dialog-cancel]"))?.focus();
  });
  backdrop.appendChild(panel);
  return backdrop;
}
