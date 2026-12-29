// SPDX-License-Identifier: MIT
// When the Changes pane looks at its repository again on its own: at the end of the agent's turn, as upstream's
// (plugins/vcs/turns.ts), after a change made in one of the plugin's panes, when it comes back on screen, and every
// few seconds while it is. A look asks one stamp; the pane reads the rest only when that is another one.

import type { ShellLike } from "./types.ts";

const LOOK_MS = 5_000;
/** A look takes at most this share of the time: a repository that is slow to read is asked less often. */
const REST = 20;

const watches = new Set<() => void>();

/** A pane changed a repository: those that show one look now. */
export function repositoryChanged(): void {
  for (const now of [...watches]) now();
}

export function watchRepository(host: HTMLElement, shell: ShellLike | undefined, look: () => Promise<void>): () => void {
  let disposed = false;
  let looking = false;
  let again = false;
  let onScreen = typeof IntersectionObserver === "undefined";
  let timer: ReturnType<typeof setTimeout> | undefined;
  const shown = () => !disposed && onScreen && document.visibilityState !== "hidden";

  const now = () => {
    clearTimeout(timer);
    if (!shown()) return;
    if (looking) {
      again = true;
      return;
    }
    looking = true;
    const from = performance.now();
    void look().finally(() => {
      looking = false;
      if (!shown()) return;
      if (again) {
        again = false;
        now();
      } else {
        clearTimeout(timer);
        timer = setTimeout(now, Math.max(LOOK_MS, (performance.now() - from) * REST));
      }
    });
  };

  const observer = onScreen ? undefined : new IntersectionObserver((entries) => {
    const next = entries.at(-1)!.isIntersecting;
    if (next === onScreen) return;
    onScreen = next;
    now();
  });
  observer?.observe(host);
  let running = !!shell?.getState().streaming;
  const unsubscribe = shell?.subscribe?.((state) => {
    const was = running;
    running = !!state.streaming;
    if (was && !running) now();
  });
  watches.add(now);
  document.addEventListener?.("visibilitychange", now);
  globalThis.window?.addEventListener?.("focus", now);
  if (onScreen) now();

  return () => {
    disposed = true;
    clearTimeout(timer);
    observer?.disconnect();
    unsubscribe?.();
    watches.delete(now);
    document.removeEventListener?.("visibilitychange", now);
    globalThis.window?.removeEventListener?.("focus", now);
  };
}
