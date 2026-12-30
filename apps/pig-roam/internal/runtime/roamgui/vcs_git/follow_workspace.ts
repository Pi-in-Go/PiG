// SPDX-License-Identifier: MIT
// A git pane of the workspace the shell shows: made anew when that changes, so what a pane shows and what its controls
// change are of one workspace. A pane's requests name the workspace it was made for, never the one shown by then.

import { createVcsGitApi, type VcsGitApi } from "./api_client.ts";
import { activeCwdOf, type ShellLike } from "./types.ts";
import { repositoryChanged } from "./watch_repository.ts";

/** What a workspace's pane leaves for the next one of that workspace. */
export interface PaneDraft {
  commitMessage?: string;
  /** Changes asked by an earlier pane still running: no other is taken, and the pane is made anew when they end. */
  changing?: number;
}

export type RenderPane = (container: HTMLElement, api: VcsGitApi, draft: PaneDraft) => () => void;

export function followWorkspace(container: HTMLElement, shell: ShellLike, render: RenderPane): () => void {
  const drafts = new Map<string, PaneDraft>();
  let cwd = "";
  let shown = 0;
  let disposePane: (() => void) | undefined;
  let disposed = false;

  const show = () => {
    disposePane?.();
    cwd = activeCwdOf(shell);
    shown += 1;
    let draft = drafts.get(cwd);
    if (!draft) {
      draft = {};
      drafts.set(cwd, draft);
    }
    disposePane = render(container, watched(createVcsGitApi(shell, cwd), cwd, shown, draft), draft);
  };

  /**
   * The pane's API. A change that ends after its pane was left, its workspace shown again by then, has that pane read
   * the repository again: the one it read may be from before the change.
   */
  const watched = (api: VcsGitApi, at: string, pane: number, draft: PaneDraft): VcsGitApi => {
    const after = async <T>(change: Promise<T>): Promise<T> => {
      draft.changing = (draft.changing ?? 0) + 1;
      try {
        return await change;
      } finally {
        draft.changing -= 1;
        repositoryChanged();
        if (!disposed && pane !== shown && at === cwd) show();
      }
    };
    return {
      ...api,
      stage: (path, to) => after(api.stage(path, to)),
      unstage: (path, to) => after(api.unstage(path, to)),
      discard: (path, to) => after(api.discard(path, to)),
      commit: (message, stageAll, to) => after(api.commit(message, stageAll, to)),
      createWorktree: (req) => after(api.createWorktree(req)),
      removeWorktree: (req) => after(api.removeWorktree(req)),
    };
  };

  show();
  const unsubscribe = shell.subscribe?.(() => {
    if (!disposed && activeCwdOf(shell) !== cwd) show();
  });

  return () => {
    disposed = true;
    unsubscribe?.();
    disposePane?.();
    disposePane = undefined;
  };
}
