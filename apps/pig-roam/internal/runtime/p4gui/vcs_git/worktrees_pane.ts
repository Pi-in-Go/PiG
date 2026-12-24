// Worktrees list and management pane for @pig-roam/gui-vcs-git.
// Strict CSP pure DOM with explicit remove confirmation and fail-closed 401/403 handling.

import type { VcsGitApi } from "./api_client.ts";
import type { PaneDraft } from "./follow_workspace.ts";
import { vcsMessages } from "./messages.ts";
import {
  btn,
  el,
  errorTextOf,
  isAuthRefusal,
  replaceAll,
  type WorktreeInfo,
} from "./types.ts";

export function renderWorktreesPane(container: HTMLElement, api: VcsGitApi, draft: PaneDraft = {}): () => void {
  let disposed = false;
  let loading = false;
  let busy = (draft.changing ?? 0) > 0;
  let noRepo = false;
  let authFailed = false;
  let worktrees: readonly WorktreeInfo[] = [];
  let errorText = "";
  let statusText = "";
  let draftPath = "";
  let draftBranch = "";
  let draftBase = "";
  let confirmingPath: string | null = null;
  let forceRemove = false;
  /** How many changes were made here: a list asked before one is out of date. */
  let changes = 0;

  const root = el("section", "gvg-section");
  root.setAttribute("data-gvg-pane", "worktrees");
  replaceAll(container, root);

  // One form for the pane's life: a refresh leaves what is typed in it and its focus alone.
  const form = el("form", "gvg-card gvg-wt-form");
  const field = (attr: string, placeholder: string, store: (text: string) => void): HTMLInputElement => {
    const input = el("input", "gvg-input");
    input.type = "text";
    input.placeholder = placeholder;
    input.setAttribute("aria-label", placeholder);
    input.setAttribute(attr, "true");
    input.addEventListener("input", () => store(input.value));
    return input;
  };
  const pathInput = field("data-gvg-wt-path", vcsMessages.worktreePathPlaceholder, (text) => {
    draftPath = text;
  });
  const branchInput = field("data-gvg-wt-branch", vcsMessages.worktreeBranchPlaceholder, (text) => {
    draftBranch = text;
  });
  const baseInput = field("data-gvg-wt-base", vcsMessages.worktreeBasePlaceholder, (text) => {
    draftBase = text;
  });
  const createBtn = btn(vcsMessages.worktreeCreate, "gvg-btn gvg-btn-primary", () => {}, "submit");
  createBtn.setAttribute("data-gvg-wt-create", "true");
  form.append(
    el("div", "gvg-subtitle", vcsMessages.worktreeAddTitle),
    pathInput,
    branchInput,
    baseInput,
    createBtn,
  );
  form.addEventListener("submit", (ev) => {
    ev.preventDefault();
    void handleCreate();
  });
  const syncForm = () => {
    const values = [draftPath, draftBranch, draftBase];
    [pathInput, branchInput, baseInput].forEach((input, i) => {
      if (input.value !== values[i]) input.value = values[i]!;
      input.disabled = busy || authFailed;
    });
    createBtn.disabled = busy || authFailed;
  };

  const paint = () => {
    if (disposed) return;

    const head = el("div", "gvg-head");
    head.appendChild(el("h3", "gvg-title", vcsMessages.worktreesTitle));
    const refreshBtn = btn(vcsMessages.refresh, "gvg-btn", () => {
      void load();
    });
    refreshBtn.disabled = loading || busy;
    refreshBtn.setAttribute("data-gvg-wt-refresh", "true");
    head.appendChild(refreshBtn);

    const children: HTMLElement[] = [head];

    if (errorText) {
      const alert = el("div", "gvg-error", errorText);
      alert.setAttribute("role", "alert");
      children.push(alert);
    }
    if (statusText) {
      children.push(el("p", "gvg-ok", statusText));
    }

    // Create worktree form.
    if (noRepo && !authFailed) {
      children.push(el("p", "gvg-muted", vcsMessages.noRepository));
      replaceAll(root, ...children);
      return;
    }

    syncForm();
    children.push(form);

    // Worktrees list.
    if ((loading || busy) && worktrees.length === 0) {
      children.push(el("p", "gvg-muted", vcsMessages.loading));
    } else if (!authFailed && worktrees.length === 0 && !errorText) {
      children.push(el("p", "gvg-muted", vcsMessages.worktreesEmpty));
    } else if (worktrees.length > 0) {
      const list = el("ul", "gvg-list");
      list.setAttribute("data-gvg-wt-list", "true");
      for (const wt of worktrees) {
        const item = el("li", "gvg-card gvg-wt-item");
        const top = el("div", "gvg-row");
        const info = el("div", "gvg-col");
        info.appendChild(el("span", "gvg-file-path", wt.path));
        const meta = el("div", "gvg-actions");
        if (wt.branch) {
          meta.appendChild(el("span", "gvg-badge", wt.branch));
        } else if (wt.bare) {
          meta.appendChild(el("span", "gvg-badge", vcsMessages.worktreeBare));
        } else {
          meta.appendChild(el("span", "gvg-badge", vcsMessages.worktreeDetached));
        }
        if (wt.head) {
          meta.appendChild(el("span", "gvg-hash", wt.head.slice(0, 7)));
        }
        info.appendChild(meta);

        const removeBtn = btn(vcsMessages.worktreeRemove, "gvg-btn gvg-btn-danger", () => {
          confirmingPath = wt.path;
          forceRemove = false;
          statusText = "";
          paint();
        });
        removeBtn.disabled = busy || authFailed;
        removeBtn.setAttribute("data-gvg-wt-remove", wt.path);

        top.append(info, removeBtn);
        item.appendChild(top);

        if (confirmingPath === wt.path && !authFailed) {
          const confirmBox = el("div", "gvg-confirm-box");
          confirmBox.setAttribute("data-gvg-wt-confirm-box", wt.path);
          confirmBox.appendChild(el("span", "gvg-muted", vcsMessages.worktreeConfirmRemove(wt.path)));

          const forceLabel = el("label", "gvg-check-label");
          const forceCb = el("input", "");
          forceCb.type = "checkbox";
          forceCb.checked = forceRemove;
          forceCb.disabled = busy;
          forceCb.addEventListener("change", () => {
            forceRemove = forceCb.checked;
          });
          forceLabel.append(forceCb, el("span", "", vcsMessages.worktreeForce));

          const confirmActions = el("div", "gvg-actions");
          const confirmBtn = btn(vcsMessages.worktreeConfirmBtn, "gvg-btn gvg-btn-danger", () => {
            void handleRemove(wt.path, forceRemove);
          });
          confirmBtn.disabled = busy;
          confirmBtn.setAttribute("data-gvg-wt-confirm-btn", wt.path);

          const cancelBtn = btn(vcsMessages.cancel, "gvg-btn", () => {
            confirmingPath = null;
            forceRemove = false;
            paint();
          });
          cancelBtn.disabled = busy;

          confirmActions.append(confirmBtn, cancelBtn);
          confirmBox.append(forceLabel, confirmActions);
          item.appendChild(confirmBox);
        }

        list.appendChild(item);
      }
      children.push(list);
    }

    replaceAll(root, ...children);
  };

  const failClosed = (err: unknown, fallback: string) => {
    if (isAuthRefusal(err)) {
      authFailed = true;
      worktrees = [];
      confirmingPath = null;
      statusText = "";
    }
    errorText = errorTextOf(err, fallback);
  };

  const load = async () => {
    if (loading) return;
    const before = changes;
    loading = true;
    errorText = "";
    paint();
    try {
      const st = await api.getStatus();
      if (disposed) return;
      if (st?.error && !st.branch) {
        noRepo = true;
        worktrees = [];
        authFailed = false;
        return;
      }
      noRepo = false;
      const res = await api.listWorktrees();
      if (disposed) return;
      // A change made since answered the list as it is after it.
      if (before === changes) worktrees = res.worktrees;
      authFailed = false;
    } catch (err) {
      if (disposed) return;
      failClosed(err, vcsMessages.loadFailedWorktrees);
    } finally {
      if (!disposed) {
        loading = false;
        paint();
      }
    }
  };

  const handleCreate = async () => {
    if (authFailed || busy || disposed) return;
    const cleanPath = draftPath.trim();
    if (!cleanPath) {
      errorText = vcsMessages.worktreePathRequired;
      paint();
      return;
    }
    if (
      /[\u0000-\u001f\u007f]/.test(cleanPath) ||
      cleanPath.includes("/") ||
      cleanPath.includes("\\") ||
      cleanPath === "." ||
      cleanPath === ".." ||
      cleanPath.startsWith("-") ||
      cleanPath.startsWith(".")
    ) {
      errorText = vcsMessages.worktreePathInvalid;
      paint();
      return;
    }
    busy = true;
    errorText = "";
    statusText = "";
    paint();
    try {
      const res = await api.createWorktree({
        path: cleanPath,
        branch: draftBranch.trim() || undefined,
        base: draftBase.trim() || undefined,
      });
      if (disposed) return;
      changes += 1;
      worktrees = res.worktrees;
      statusText = vcsMessages.worktreeCreated(res.path || cleanPath);
      draftPath = "";
      draftBranch = "";
      draftBase = "";
    } catch (err) {
      if (disposed) return;
      failClosed(err, vcsMessages.mutationFailed);
    } finally {
      if (!disposed) {
        busy = false;
        paint();
      }
    }
  };

  const handleRemove = async (path: string, force: boolean) => {
    if (authFailed || busy || disposed) return;
    busy = true;
    errorText = "";
    statusText = "";
    paint();
    try {
      const res = await api.removeWorktree({ path, force });
      if (disposed) return;
      changes += 1;
      worktrees = res.worktrees;
      confirmingPath = null;
      forceRemove = false;
      statusText = vcsMessages.worktreeRemoved(path);
    } catch (err) {
      if (disposed) return;
      failClosed(err, vcsMessages.mutationFailed);
    } finally {
      if (!disposed) {
        busy = false;
        paint();
      }
    }
  };

  if (busy) paint();
  else void load();

  return () => {
    disposed = true;
  };
}
