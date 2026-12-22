// @pig-roam/gui-vcs-git web facet entrypoint.
// Ports upstream v1.10.0 plugins/{vcs,git} into CSP-strict pure-DOM modules.
// Registers ONLY in inspector slot (orders 60-62), coding inspector tab "gui-vcs-git",
// palette actions, and shortcut help.

import { defineFacet, type FacetHost } from "@pig-roam/app/v1/web";
import { renderChangesPane } from "./changes_pane.ts";
import { followWorkspace } from "./follow_workspace.ts";
import { renderLogPane } from "./log_pane.ts";
import { vcsMessages } from "./messages.ts";
import { btn, el, ensureStylesheet, PLUGIN_ID, replaceAll, type ShellLike } from "./types.ts";
import { renderWorktreesPane } from "./worktrees_pane.ts";

function renderHub(container: HTMLElement, shell: ShellLike): () => void {
  const wrap = el("div", "gvg-hub");
  const tabs = el("div", "gvg-tabs");
  const body = el("div", "gvg-hub-body");

  let active: "changes" | "log" | "worktrees" = "changes";
  let bodyDispose: (() => void) | null = null;

  const paint = () => {
    bodyDispose?.();
    bodyDispose = null;

    const makeTab = (id: typeof active, label: string) => {
      const b = btn(label, active === id ? "gvg-tab gvg-tab-active" : "gvg-tab", () => {
        active = id;
        paint();
      });
      b.setAttribute("data-gvg-tab", id);
      return b;
    };

    replaceAll(
      tabs,
      makeTab("changes", vcsMessages.tabChanges),
      makeTab("log", vcsMessages.tabLog),
      makeTab("worktrees", vcsMessages.tabWorktrees),
    );

    if (active === "changes") {
      bodyDispose = followWorkspace(body, shell, renderChangesPane);
    } else if (active === "log") {
      bodyDispose = followWorkspace(body, shell, renderLogPane);
    } else {
      bodyDispose = followWorkspace(body, shell, renderWorktreesPane);
    }
  };

  wrap.append(tabs, body);
  replaceAll(container, wrap);
  paint();

  return () => {
    bodyDispose?.();
    bodyDispose = null;
  };
}

export default defineFacet((host: FacetHost) => {
  const shell = host.shell as ShellLike;
  ensureStylesheet(shell);

  const disposers: Array<() => void> = [];

  disposers.push(
    host.registerCodingInspectorTab({
      id: PLUGIN_ID,
      label: vcsMessages.pluginTitle,
      order: 60,
      render(container, ctx) {
        return renderHub(container, (ctx?.shell ?? shell) as ShellLike);
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-vcs-changes",
      slot: "inspector",
      title: vcsMessages.tabChanges,
      order: 60,
      render(container, ctx) {
        return followWorkspace(container, (ctx?.shell ?? shell) as ShellLike, renderChangesPane);
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-vcs-log",
      slot: "inspector",
      title: vcsMessages.logTitle,
      order: 61,
      render(container, ctx) {
        return followWorkspace(container, (ctx?.shell ?? shell) as ShellLike, renderLogPane);
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-git-worktrees",
      slot: "inspector",
      title: vcsMessages.worktreesTitle,
      order: 62,
      render(container, ctx) {
        return followWorkspace(container, (ctx?.shell ?? shell) as ShellLike, renderWorktreesPane);
      },
    }),
  );

  if (typeof host.registerPaletteAction === "function") {
    disposers.push(
      host.registerPaletteAction({
        id: "gui-vcs-git-open",
        label: "Open Git & VCS",
        category: vcsMessages.pluginTitle,
        keywords: "git vcs changes diff stage commit log worktree",
        run: () => {
          shell.setState?.({ activeInspectorTab: PLUGIN_ID });
        },
      }),
    );
  }

  if (typeof host.registerShortcutHelp === "function") {
    disposers.push(
      host.registerShortcutHelp(
        vcsMessages.pluginTitle,
        "Tab",
        "Switch between Changes, History, and Worktrees views",
      ),
    );
  }

  host.onDispose(() => {
    while (disposers.length) disposers.pop()?.();
  });
});
