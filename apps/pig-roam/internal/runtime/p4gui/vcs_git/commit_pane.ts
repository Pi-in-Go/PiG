// Commit pane for @pig-roam/gui-vcs-git, which upstream has no equivalent of: the Changes pane beside it is upstream's.
// Groups staged, unstaged, and untracked files, displays branch/ahead/behind summary,
// includes a collapsible worktrees drawer, stage/unstage/stage-all/unstage-all actions,
// discard with explicit inline confirmation, commit form with empty-message validation,
// integrated pure-DOM diff viewer, and fail-closed 401/403 handling.

import type { VcsGitApi } from "./api_client.ts";
import { DiffColors } from "./diff_colors.ts";
import { type DiffLayout, renderDiffViewer } from "./diff_viewer.ts";
import type { PaneDraft } from "./follow_workspace.ts";
import { vcsMessages } from "./messages.ts";
import {
  btn,
  el,
  errorTextOf,
  type GitCommitResult,
  type GitMutationResult,
  type GitStatusFile,
  type GitStatusResult,
  groupStatusFiles,
  isAuthRefusal,
  replaceAll,
  type ShellLike,
  statusLabelOf,
} from "./types.ts";
import { renderWorktreesPane } from "./worktrees_pane.ts";

export function renderCommitPane(container: HTMLElement, api: VcsGitApi, draft: PaneDraft = {}, shell?: ShellLike): () => void {
  const colors = shell?.apiFetch ? new DiffColors(shell) : undefined;
  let disposed = false;
  let loading = false;
  let busy = (draft.changing ?? 0) > 0;
  let authFailed = false;
  let status: GitStatusResult | null = null;
  let errorText = "";
  let infoText = "";
  let commitMessage = draft.commitMessage ?? "";
  let stageAllOnCommit = false;
  let confirmingDiscardPath: string | null = null;
  let selectedDiffFile = "";
  let diffText = "";
  let diffError = "";
  /** The file `diffText` is of; none before the first diff came. */
  let diffOf: string | null = null;
  /** The diff asked last: an earlier one's answer is dropped. */
  let diffAsk = 0;
  /** The status asked last, and the changes made since the pane opened: a status asked before one is out of date. */
  let statusAsk = 0;
  let changes = 0;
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
      colors?.reset(false);
      status = null;
      diffText = "";
      diffError = "";
      diffOf = null;
      diffAsk += 1;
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
      list.appendChild(fileRow(f, group));
    }
    card.appendChild(list);
    return card;
  };

  /** The rows on the page by group and path, each with what it was drawn from. */
  let rows = new Map<string, { readonly from: string; readonly item: HTMLElement }>();
  let keptRows = rows;

  /** The row of `file` as it is on the page, or a new one when what it draws changed. */
  const fileRow = (file: GitStatusFile, group: "staged" | "unstaged" | "untracked"): HTMLElement => {
    const key = `${group}\n${file.path}`;
    const confirming = confirmingDiscardPath === file.path && group !== "staged";
    const from = [file.status, busy, authFailed, confirming].join();
    const kept = rows.get(key);
    const row = kept?.from === from ? kept : { from, item: renderFileRow(file, group) };
    keptRows.set(key, row);
    return row.item;
  };

  /** What the diff viewer was last drawn from: the same values draw nothing. */
  let drawnDiff: readonly unknown[] = [];

  const paintDiff = () => {
    const allPaths = (status?.files || []).map((f) => f.path);
    const uniquePaths = Array.from(new Set(allPaths));
    const awaited = !diffError && diffOf !== null && diffOf !== selectedDiffFile;
    const from = [uniquePaths.join("\n"), selectedDiffFile, diffText, diffWordHighlight, diffLayout, diffError, awaited];
    if (from.length === drawnDiff.length && from.every((v, i) => v === drawnDiff[i])) return;
    colors?.reset(drawnDiff[2] === diffText);
    drawnDiff = from;
    renderDiffViewer(diffHost, {
      colors,
      files: uniquePaths,
      selectedFile: selectedDiffFile,
      diffText,
      wordHighlight: diffWordHighlight,
      layout: diffLayout,
      error: diffError || undefined,
      loading: awaited,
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

  // Commit form: one for the pane's life, so a refresh leaves what is typed in it and its focus alone. Always visible;
  // disabled while a change is out or access was refused, its button with an empty message too.
  const commitForm = el("form", "gvg-card gvg-commit-form");
  commitForm.setAttribute("data-gvg-commit-form", "true");
  const msgInput = el("textarea", "gvg-textarea");
  msgInput.value = commitMessage;
  msgInput.placeholder = vcsMessages.commitPlaceholder;
  msgInput.setAttribute("aria-label", vcsMessages.commitPlaceholder);
  msgInput.setAttribute("data-gvg-commit-input", "true");
  const commitBtn = btn(vcsMessages.commitAction, "gvg-btn gvg-btn-primary", () => {}, "submit");
  commitBtn.setAttribute("data-gvg-commit-btn", "true");
  const stageAllCb = el("input", "");
  stageAllCb.type = "checkbox";
  stageAllCb.setAttribute("data-gvg-commit-stage-all", "true");
  const syncCommitForm = () => {
    if (msgInput.value !== commitMessage) msgInput.value = commitMessage;
    msgInput.disabled = busy || authFailed;
    stageAllCb.checked = stageAllOnCommit;
    stageAllCb.disabled = busy || authFailed;
    commitBtn.disabled = busy || authFailed || commitMessage.trim() === "";
  };
  msgInput.addEventListener("input", () => {
    commitMessage = msgInput.value;
    draft.commitMessage = commitMessage;
    syncCommitForm();
  });
  stageAllCb.addEventListener("change", () => {
    stageAllOnCommit = stageAllCb.checked;
  });
  const stageAllLabel = el("label", "gvg-check-label");
  stageAllLabel.append(stageAllCb, el("span", "", vcsMessages.commitStageAll));
  const commitFooter = el("div", "gvg-row");
  commitFooter.append(stageAllLabel, commitBtn);
  commitForm.append(el("div", "gvg-subtitle", vcsMessages.commitTitle), msgInput, commitFooter);
  commitForm.addEventListener("submit", (ev) => {
    ev.preventDefault();
    void handleCommit();
  });

  const paint = () => {
    if (disposed) return;
    keptRows = new Map();

    if (status && !status.branch && !status.files.length && /not a git repository/i.test(status.error ?? "")) {
      const none = el("p", "gvg-no-repository", vcsMessages.inNoRepository(status.cwd));
      none.setAttribute("role", "status");
      rows = keptRows;
      replaceAll(root, none);
      return;
    }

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

    syncCommitForm();
    children.push(commitForm);

    if ((loading || busy) && !status) {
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

    rows = keptRows;
    replaceAll(root, ...children);
  };

  /** Reads the diff of the picked file (all files: none picked). */
  const readDiff = async () => {
    const ask = ++diffAsk;
    const file = selectedDiffFile;
    let text = "";
    let failed = "";
    try {
      const res = await api.getDiff(file);
      text = res.diff || "";
      failed = res.error || "";
    } catch (err) {
      if (disposed || ask !== diffAsk) return;
      if (isAuthRefusal(err)) {
        failClosed(err, vcsMessages.loadFailedDiff);
        return;
      }
      failed = errorTextOf(err, vcsMessages.loadFailedDiff);
    }
    if (disposed || ask !== diffAsk) return;
    diffText = text;
    diffError = failed;
    diffOf = file;
  };

  const loadDiff = async (file: string) => {
    if (authFailed) return;
    selectedDiffFile = file;
    diffError = "";
    paint();
    await readDiff();
    paint();
  };

  /** Takes the repository's status; a picked file no longer among the changes is let go. */
  const takeStatus = (next: GitStatusResult) => {
    status = next;
    if (selectedDiffFile && !next.files.some((f) => f.path === selectedDiffFile)) selectedDiffFile = "";
    if (confirmingDiscardPath && !next.files.some((f) => f.path === confirmingDiscardPath)) confirmingDiscardPath = null;
  };

  const refreshAll = async () => {
    if (loading || busy) return;
    const ask = ++statusAsk;
    const before = changes;
    loading = true;
    errorText = "";
    paint();
    try {
      const st = await api.getStatus();
      if (disposed || ask !== statusAsk) return;
      // A change made since says what the repository is by now, and reads its diff.
      if (before === changes) {
        takeStatus(st);
        authFailed = false;
        if (st.error && !st.branch && st.files.length === 0) {
          diffAsk += 1;
          diffText = "";
          diffError = "";
          diffOf = null;
        } else {
          paint();
          await readDiff();
        }
      }
    } catch (err) {
      if (disposed || ask !== statusAsk) return;
      failClosed(err, vcsMessages.loadFailedStatus);
    } finally {
      if (!disposed && ask === statusAsk) {
        loading = false;
        paint();
      }
    }
  };

  /** Sends one change of the repository at a time, then shows the status it answered and the diff as it is after it. */
  const change = async <T extends GitMutationResult | GitCommitResult>(
    send: () => Promise<T>,
    done: (res: T) => void,
  ) => {
    if (authFailed || busy || disposed) return;
    busy = true;
    errorText = "";
    infoText = "";
    paint();
    let worked = false;
    try {
      const res = await send();
      if (disposed) return;
      changes += 1;
      if (!authFailed) {
        worked = true;
        takeStatus(res.status);
        done(res);
      }
    } catch (err) {
      if (disposed) return;
      failClosed(err, vcsMessages.mutationFailed);
    } finally {
      busy = false;
      paint();
    }
    if (!worked) return;
    await readDiff();
    paint();
  };

  const handleStage = (path: string) =>
    change(
      () => api.stage(path),
      () => {
        infoText = path ? vcsMessages.stagedFile(path) : vcsMessages.stagedAll;
      },
    );

  const handleUnstage = (path: string) =>
    change(
      () => api.unstage(path),
      () => {
        infoText = path ? vcsMessages.unstagedFile(path) : vcsMessages.unstagedAll;
      },
    );

  const handleDiscard = (path: string) =>
    change(
      () => api.discard(path),
      () => {
        confirmingDiscardPath = null;
        infoText = vcsMessages.discardedFile(path);
        if (selectedDiffFile === path) selectedDiffFile = "";
      },
    );

  const handleCommit = async () => {
    if (authFailed) return;
    const msg = commitMessage.trim();
    if (!msg) {
      errorText = vcsMessages.commitEmptyError;
      paint();
      return;
    }
    await change(
      () => api.commit(msg, stageAllOnCommit),
      (res) => {
        commitMessage = "";
        draft.commitMessage = "";
        stageAllOnCommit = false;
        infoText = vcsMessages.commitSucceeded(res.hash, res.summary);
      },
    );
  };

  if (busy) paint();
  else void refreshAll();

  return () => {
    disposed = true;
    colors?.reset(false);
    disposeDrawer();
  };
}
