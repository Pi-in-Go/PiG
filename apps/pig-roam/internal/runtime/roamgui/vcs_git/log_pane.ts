// Commit history log pane for @pig-roam/gui-vcs-git.
// Strict CSP pure DOM with fail-closed 401/403 handling.

import type { VcsGitApi } from "./api_client.ts";
import { vcsMessages } from "./messages.ts";
import {
  btn,
  el,
  errorTextOf,
  type GitLogCommit,
  isAuthRefusal,
  replaceAll,
} from "./types.ts";

export function renderLogPane(container: HTMLElement, api: VcsGitApi): () => void {
  let disposed = false;
  let loading = false;
  let limit = 15;
  let commits: readonly GitLogCommit[] = [];
  let noRepo = false;
  let errorText = "";
  let authFailed = false;

  const root = el("section", "gvg-section");
  root.setAttribute("data-gvg-pane", "log");
  replaceAll(container, root);

  const paint = () => {
    if (disposed) return;

    const head = el("div", "gvg-head");
    const title = el("h3", "gvg-title", vcsMessages.logTitle);
    const controls = el("div", "gvg-actions");

    const limitLabel = el("label", "gvg-inline-label", vcsMessages.logLimitLabel);
    const limitSelect = el("select", "gvg-select");
    limitSelect.setAttribute("data-gvg-log-limit", "true");
    limitSelect.disabled = loading || authFailed;
    for (const n of [10, 15, 25, 50]) {
      const opt = el("option", "", String(n));
      opt.value = String(n);
      limitSelect.appendChild(opt);
    }
    limitSelect.value = String(limit);
    limitSelect.addEventListener("change", () => {
      limit = Number(limitSelect.value) || 15;
      void load();
    });
    limitLabel.appendChild(limitSelect);

    const refreshBtn = btn(vcsMessages.refresh, "gvg-btn", () => {
      void load();
    });
    refreshBtn.disabled = loading;
    refreshBtn.setAttribute("data-gvg-log-refresh", "true");

    controls.append(limitLabel, refreshBtn);
    head.append(title, controls);

    const children: HTMLElement[] = [head];

    if (errorText) {
      const alert = el("div", "gvg-error", errorText);
      alert.setAttribute("role", "alert");
      children.push(alert);
    }

    if (loading && commits.length === 0) {
      children.push(el("p", "gvg-muted", vcsMessages.loading));
    } else if (noRepo && !authFailed) {
      children.push(el("p", "gvg-muted", vcsMessages.noRepository));
    } else if (!authFailed && commits.length === 0 && !errorText) {
      children.push(el("p", "gvg-muted", vcsMessages.logEmpty));
    } else if (commits.length > 0) {
      const list = el("ul", "gvg-list");
      list.setAttribute("data-gvg-log-list", "true");
      for (const c of commits) {
        const item = el("li", "gvg-card gvg-log-item");
        const top = el("div", "gvg-row");
        const hash = el("span", "gvg-hash", c.hash);
        const date = el("span", "gvg-muted", c.date);
        top.append(hash, date);
        const subject = el("div", "gvg-log-subject", c.subject);
        const author = el("div", "gvg-muted", c.author);
        item.append(top, subject, author);
        list.appendChild(item);
      }
      children.push(list);
    }

    replaceAll(root, ...children);
  };

  const load = async () => {
    loading = true;
    errorText = "";
    paint();
    try {
      const st = await api.getStatus();
      if (disposed) return;
      if (st?.error && !st.branch) {
        noRepo = true;
        commits = [];
        authFailed = false;
        errorText = "";
        return;
      }
      noRepo = false;
      const res = await api.getLog(limit);
      if (disposed) return;
      commits = res.commits;
      authFailed = false;
      errorText = "";
    } catch (err) {
      if (disposed) return;
      if (isAuthRefusal(err)) {
        authFailed = true;
        commits = [];
      }
      errorText = errorTextOf(err, vcsMessages.loadFailedLog);
    } finally {
      if (!disposed) {
        loading = false;
        paint();
      }
    }
  };

  void load();

  return () => {
    disposed = true;
  };
}
