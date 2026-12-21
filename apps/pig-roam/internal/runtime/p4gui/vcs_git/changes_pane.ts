// Changes pane for @pig-roam/gui-vcs-git.
// Groups staged, unstaged, and untracked files, displays branch/ahead/behind summary,
// includes a collapsible worktrees drawer, stage/unstage/stage-all/unstage-all actions,
// discard with explicit inline confirmation, commit form with empty-message validation,
// integrated pure-DOM diff viewer, and fail-closed 401/403 handling.

import type { VcsGitApi } from "./api_client.ts";
import { type DiffLayout, renderDiffViewer } from "./diff_viewer.ts";
import { vcsMessages } from "./messages.ts";
import {
  btn,
  el,
  errorTextOf,
  type GitStatusFile,
  type GitStatusResult,
  groupStatusFiles,
  isAuthRefusal,
  replaceAll,
  statusLabelOf,
} from "./types.ts";
import { renderWorktreesPane } from "./worktrees_pane.ts";

export function renderChangesPane(container: HTMLElement, api: VcsGitApi): () => void {
  let disposed = false;
  let loading = false;
  let busy = false;
  let authFailed = false;
  let status: GitStatusResult | null = null;
  let errorText = "";
  let infoText = "";
  let commitMessage = "";
  let stageAllOnCommit = false;
  let confirmingDiscardPath: string | null = null;
  let selectedDiffFile = "";
  let diffText = "";
  let diffError = "";
  let diffWordHighlight = true;
  let diffLayout: DiffLayout = "unified";
  let worktreesOpen = false;
  let worktreesDispose: (() => void) | null = null;

  const root = el("section", "gvg-section");
  root.setAttribute("data-gvg-pane", "changes");
  const diffHost = el("div", "gvg-diff-host");
  const drawerHost = el("div", "gvg-drawer");
  replaceAll(container, root);

  const disposeDrawer = () => {
    worktreesDispose?.();
    worktreesDispose = null;
  };

  const failClosed = (err: unknown, fallback: string) => {
    if (isAuthRefusal(err)) {
      authFailed = true;
      status = null;
      diffText = "";
      diffError = "";
      selectedDiffFile = "";
      confirmingDiscardPath = null;
      infoText = "";
      worktreesOpen = false;
      disposeDrawer();
    }
    errorText = errorTextOf(err, fallback);
  };

  const renderFileRow = (file: GitStatusFile, group: "staged" | "unstaged" | "untracked"): HTMLElement => {
    const item = el("li", "gvg-file-item");
    item.setAttribute("data-gvg-file-group", group);
    item.setAttribute("data-gvg-file-path", file.path);

    const row = el("div", "gvg-row");
    const left = el("div", "gvg-file-left");
    const badge = el("span", "gvg-status-badge", statusLabelOf(file.status));
    badge.setAttribute("data-gvg-status", file.status.trim());
    const pathBtn = btn(file.path, "gvg-file-btn", () => {
      void loadDiff(file.path);
    });
    pathBtn.disabled = authFailed;
    pathBtn.setAttribute("data-gvg-open-diff", file.path);
    left.append(badge, pathBtn);

    const actions = el("div", "gvg-actions");
    if (group === "staged") {
      const unstageBtn = btn(vcsMessages.unstage, "gvg-btn", () => {
        void handleUnstage(file.path);
      });
      unstageBtn.disabled = busy || authFailed;
      unstageBtn.setAttribute("data-gvg-unstage", file.path);
      actions.appendChild(unstageBtn);
    } else {
      const stageBtn = btn(vcsMessages.stage, "gvg-btn", () => {
        void handleStage(file.path);
      });
      stageBtn.disabled = busy || authFailed;
      stageBtn.setAttribute("data-gvg-stage", file.path);
      actions.appendChild(stageBtn);

      const discardBtn = btn(vcsMessages.discard, "gvg-btn gvg-btn-danger", () => {
        confirmingDiscardPath = file.path;
        infoText = "";
        paint();
      });
      discardBtn.disabled = busy || authFailed;
      discardBtn.setAttribute("data-gvg-discard", file.path);
      actions.appendChild(discardBtn);
    }

    row.append(left, actions);
    item.appendChild(row);

    if (confirmingDiscardPath === file.path && group !== "staged" && !authFailed) {
      const confirmBox = el("div", "gvg-confirm-box");
      confirmBox.setAttribute("data-gvg-discard-confirm-box", file.path);
      confirmBox.appendChild(el("span", "gvg-muted", vcsMessages.discardConfirmLabel(file.path)));
      const confirmActions = el("div", "gvg-actions");
      const yesBtn = btn(vcsMessages.confirmDiscard, "gvg-btn gvg-btn-danger", () => {
        void handleDiscard(file.path);
      });
      yesBtn.disabled = busy;
      yesBtn.setAttribute("data-gvg-discard-confirm", file.path);
      const cancelBtn = btn(vcsMessages.cancel, "gvg-btn", () => {
        confirmingDiscardPath = null;
        paint();
      });
      cancelBtn.disabled = busy;
      cancelBtn.setAttribute("data-gvg-discard-cancel", file.path);
      confirmActions.append(yesBtn, cancelBtn);
      confirmBox.appendChild(confirmActions);
      item.appendChild(confirmBox);
    }

    return item;
  };

  const renderGroupSection = (
    title: string,
    group: "staged" | "unstaged" | "untracked",
    files: readonly GitStatusFile[],
    headerAction?: HTMLElement,
  ): HTMLElement => {
    const card = el("div", "gvg-card gvg-group");
    card.setAttribute("data-gvg-group", group);
    const head = el("div", "gvg-head");
    const label = el("span", "gvg-subtitle", `${title} (${files.length})`);
    head.appendChild(label);
    if (headerAction) head.appendChild(headerAction);
    card.appendChild(head);

    const list = el("ul", "gvg-list");
    for (const f of files) {
      list.appendChild(renderFileRow(f, group));
    }
    card.appendChild(list);
    return card;
  };

  const paintDiff = () => {
    const allPaths = (status?.files || []).map((f) => f.path);
    const uniquePaths = Array.from(new Set(allPaths));
    renderDiffViewer(diffHost, {
      files: uniquePaths,
      selectedFile: selectedDiffFile,
      diffText,
      wordHighlight: diffWordHighlight,
      layout: diffLayout,
      error: diffError || undefined,
      onSelectFile: (file) => {
        void loadDiff(file);
      },
      onToggleWordHighlight: (enabled) => {
        diffWordHighlight = enabled;
        paintDiff();
      },
      onChangeLayout: (next) => {
        diffLayout = next;
        paintDiff();
      },
    });
  };

  const paint = () => {
    if (disposed) return;

    // Header & branch summary.
    const head = el("div", "gvg-head");
    const branchSummary = el("div", "gvg-branch-summary");
    branchSummary.setAttribute("data-gvg-branch-summary", "true");
    const branchName = status?.branch || (status ? vcsMessages.detached : vcsMessages.unknownBranch);
    branchSummary.appendChild(el("span", "gvg-branch-name", branchName));
    if (typeof status?.ahead === "number" && status.ahead > 0) {
      const aheadBadge = el("span", "gvg-badge", vcsMessages.ahead(status.ahead));
      aheadBadge.setAttribute("data-gvg-ahead", String(status.ahead));
      branchSummary.appendChild(aheadBadge);
    }
    if (typeof status?.behind === "number" && status.behind > 0) {
      const behindBadge = el("span", "gvg-badge", vcsMessages.behind(status.behind));
      behindBadge.setAttribute("data-gvg-behind", String(status.behind));
      branchSummary.appendChild(behindBadge);
    }
    if (status) {
      const stateBadge = el(
        "span",
        status.dirty ? "gvg-badge gvg-badge-warn" : "gvg-badge gvg-badge-ok",
        status.dirty ? vcsMessages.dirty : vcsMessages.clean,
      );
      branchSummary.appendChild(stateBadge);
    }

    const headActions = el("div", "gvg-actions");
    const drawerBtn = btn(
      worktreesOpen ? vcsMessages.worktreesDrawerClose : vcsMessages.worktreesDrawerOpen,
      "gvg-btn",
      () => {
        worktreesOpen = !worktreesOpen;
        if (worktreesOpen && !authFailed) {
          worktreesDispose = renderWorktreesPane(drawerHost, api);
        } else {
          disposeDrawer();
        }
        paint();
      },
    );
    drawerBtn.disabled = authFailed;
    drawerBtn.setAttribute("data-gvg-wt-drawer-toggle", "true");

    const refreshBtn = btn(vcsMessages.refresh, "gvg-btn", () => {
      void refreshAll();
    });
    refreshBtn.disabled = loading || busy;
    refreshBtn.setAttribute("data-gvg-refresh", "true");

    headActions.append(drawerBtn, refreshBtn);
    head.append(branchSummary, headActions);

    const children: HTMLElement[] = [head];

    if (errorText) {
      const alert = el("div", "gvg-error", errorText);
      alert.setAttribute("role", "alert");
      children.push(alert);
    }
    if (infoText) {
      children.push(el("p", "gvg-ok", infoText));
    }

    if (worktreesOpen && !authFailed) {
      children.push(drawerHost);
    }

    if (status?.error && !authFailed) {
      const repoErr = el("div", "gvg-error", status.error || vcsMessages.noRepository);
      repoErr.setAttribute("role", "alert");
      children.push(repoErr);
    }

    const grouped = groupStatusFiles(status?.files || []);

    // Commit form (always visible, disabled when authFailed or busy or empty message on submit).
    const commitForm = el("form", "gvg-card gvg-commit-form");
    commitForm.setAttribute("data-gvg-commit-form", "true");
    commitForm.appendChild(el("div", "gvg-subtitle", vcsMessages.commitTitle));

    const msgInput = el("textarea", "gvg-textarea");
    msgInput.value = commitMessage;
    msgInput.placeholder = vcsMessages.commitPlaceholder;
    msgInput.disabled = busy || authFailed;
    msgInput.setAttribute("data-gvg-commit-input", "true");

    const commitBtn = btn(
      vcsMessages.commitAction,
      "gvg-btn gvg-btn-primary",
      () => {},
      "submit",
    );
    commitBtn.setAttribute("data-gvg-commit-btn", "true");
    const syncCommitDisabled = () => {
      commitBtn.disabled = busy || authFailed || commitMessage.trim() === "";
    };
    syncCommitDisabled();
    msgInput.addEventListener("input", () => {
      commitMessage = msgInput.value;
      syncCommitDisabled();
    });

    const commitFooter = el("div", "gvg-row");
    const stageAllLabel = el("label", "gvg-check-label");
    const stageAllCb = el("input", "");
    stageAllCb.type = "checkbox";
    stageAllCb.checked = stageAllOnCommit;
    stageAllCb.disabled = busy || authFailed;
    stageAllCb.setAttribute("data-gvg-commit-stage-all", "true");
    stageAllCb.addEventListener("change", () => {
      stageAllOnCommit = stageAllCb.checked;
    });
    stageAllLabel.append(stageAllCb, el("span", "", vcsMessages.commitStageAll));

    commitFooter.append(stageAllLabel, commitBtn);
    commitForm.append(msgInput, commitFooter);
    commitForm.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void handleCommit();
    });
    children.push(commitForm);

    if (loading && !status) {
      children.push(el("p", "gvg-muted", vcsMessages.loading));
    } else if (status) {
      const total = status.files.length;
      if (total === 0) {
        children.push(el("p", "gvg-muted", vcsMessages.noChanges));
      } else {
        const bar = el("div", "gvg-row");
        bar.appendChild(el("span", "gvg-muted", vcsMessages.filesChanged(total)));
        const bulk = el("div", "gvg-actions");
        if (grouped.unstaged.length > 0 || grouped.untracked.length > 0) {
          const saBtn = btn(vcsMessages.stageAll, "gvg-btn", () => {
            void handleStage("");
          });
          saBtn.disabled = busy || authFailed;
          saBtn.setAttribute("data-gvg-stage-all", "true");
          bulk.appendChild(saBtn);
        }
        if (grouped.staged.length > 0) {
          const uaBtn = btn(vcsMessages.unstageAll, "gvg-btn", () => {
            void handleUnstage("");
          });
          uaBtn.disabled = busy || authFailed;
          uaBtn.setAttribute("data-gvg-unstage-all", "true");
          bulk.appendChild(uaBtn);
        }
        bar.appendChild(bulk);
        children.push(bar);
      }

      if (grouped.staged.length > 0) {
        const ua = btn(vcsMessages.unstageAll, "gvg-btn", () => {
          void handleUnstage("");
        });
        ua.disabled = busy || authFailed;
        children.push(renderGroupSection(vcsMessages.sectionStaged, "staged", grouped.staged, ua));
      }
      if (grouped.unstaged.length > 0) {
        const sa = btn(vcsMessages.stageAll, "gvg-btn", () => {
          void handleStage("");
        });
        sa.disabled = busy || authFailed;
        children.push(renderGroupSection(vcsMessages.sectionUnstaged, "unstaged", grouped.unstaged, sa));
      }
      if (grouped.untracked.length > 0) {
        const sa = btn(vcsMessages.stageAll, "gvg-btn", () => {
          void handleStage("");
        });
        sa.disabled = busy || authFailed;
        children.push(renderGroupSection(vcsMessages.sectionUntracked, "untracked", grouped.untracked, sa));
      }
    }

    if (!authFailed) {
      paintDiff();
      children.push(diffHost);
    }

    replaceAll(root, ...children);
  };

  const loadDiff = async (file: string) => {
    if (authFailed) return;
    selectedDiffFile = file;
    diffError = "";
    try {
      const res = await api.getDiff(file);
      if (disposed) return;
      diffText = res.diff || "";
      diffError = res.error || "";
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        failClosed(err, vcsMessages.loadFailedDiff);
        paint();
        return;
      }
      diffText = "";
      diffError = errorTextOf(err, vcsMessages.loadFailedDiff);
    }
    paint();
  };

  const refreshAll = async () => {
    loading = true;
    errorText = "";
    paint();
    try {
      const st = await api.getStatus();
      if (disposed) return;
      status = st;
      authFailed = false;
      if (st.error && !st.branch && st.files.length === 0) {
        diffText = "";
        diffError = "";
      } else {
        const diffRes = await api.getDiff(selectedDiffFile);
        if (disposed) return;
        diffText = diffRes.diff || "";
        diffError = diffRes.error || "";
      }
    } catch (err) {
      if (disposed) return;
      failClosed(err, vcsMessages.loadFailedStatus);
    } finally {
      if (!disposed) {
        loading = false;
        paint();
      }
    }
  };

  const handleStage = async (path: string) => {
    if (authFailed) return;
    busy = true;
    errorText = "";
    infoText = "";
    paint();
    try {
      const res = await api.stage(path);
      if (disposed) return;
      status = res.status;
      infoText = path ? vcsMessages.stagedFile(path) : vcsMessages.stagedAll;
      const diffRes = await api.getDiff(selectedDiffFile);
      if (!disposed) {
        diffText = diffRes.diff || "";
        diffError = diffRes.error || "";
      }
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

  const handleUnstage = async (path: string) => {
    if (authFailed) return;
    busy = true;
    errorText = "";
    infoText = "";
    paint();
    try {
      const res = await api.unstage(path);
      if (disposed) return;
      status = res.status;
      infoText = path ? vcsMessages.unstagedFile(path) : vcsMessages.unstagedAll;
      const diffRes = await api.getDiff(selectedDiffFile);
      if (!disposed) {
        diffText = diffRes.diff || "";
        diffError = diffRes.error || "";
      }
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

  const handleDiscard = async (path: string) => {
    if (authFailed) return;
    busy = true;
    errorText = "";
    infoText = "";
    paint();
    try {
      const res = await api.discard(path);
      if (disposed) return;
      status = res.status;
      confirmingDiscardPath = null;
      infoText = vcsMessages.discardedFile(path);
      if (selectedDiffFile === path) selectedDiffFile = "";
      const diffRes = await api.getDiff(selectedDiffFile);
      if (!disposed) {
        diffText = diffRes.diff || "";
        diffError = diffRes.error || "";
      }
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

  const handleCommit = async () => {
    if (authFailed) return;
    const msg = commitMessage.trim();
    if (!msg) {
      errorText = vcsMessages.commitEmptyError;
      paint();
      return;
    }
    busy = true;
    errorText = "";
    infoText = "";
    paint();
    try {
      const res = await api.commit(msg, stageAllOnCommit);
      if (disposed) return;
      status = res.status;
      commitMessage = "";
      stageAllOnCommit = false;
      infoText = vcsMessages.commitSucceeded(res.hash, res.summary);
      const diffRes = await api.getDiff(selectedDiffFile);
      if (!disposed) {
        diffText = diffRes.diff || "";
        diffError = diffRes.error || "";
      }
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

  void refreshAll();

  return () => {
    disposed = true;
    disposeDrawer();
  };
}
