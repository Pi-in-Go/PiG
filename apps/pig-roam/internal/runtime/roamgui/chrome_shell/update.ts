// SPDX-License-Identifier: MIT
// A newer version of the app: the button that says so, and the page that puts it in place.

import type { ViewContext } from "@pig-roam/app/v1/web";
import { button } from "./controls.ts";
import { el } from "./types.ts";

type Shell = ViewContext["shell"];
type Answer = {
  current: string;
  newer?: string;
  page?: string;
  refused?: string;
  running?: boolean;
  installed?: string;
  failed?: string;
  restarts?: boolean;
};

/** How often a window that stays open asks again. The server asks others less often than it is asked. */
const ASK_EVERY = 60 * 60 * 1000;
/** How often the page looks at an update that runs. */
const LOOK_EVERY = 1000;

const words = (error: unknown) => (error instanceof Error ? error.message : String(error));

/** The button in the bar, there only for an owner whose app has a newer version to go to or to start. */
export function updateButton(shell: Shell, open: () => void) {
  const node = button("update", "Update", open);
  node.hidden = true;
  let stopped = false;
  async function ask() {
    if (stopped || shell.getState().isOwner === false) return;
    try {
      const { newer, installed } = await shell.apiFetch<Answer>("/api/update");
      if (!stopped) node.hidden = !newer && !installed;
    } catch {
      // Without an answer there is nothing to offer.
    }
  }
  void ask();
  const timer = setInterval(ask, ASK_EVERY);
  return { node, stop() { stopped = true; clearInterval(timer); } };
}

export function mountUpdate(host: HTMLElement, shell: Shell): () => void {
  const page = el("div", { className: "roam-update", attrs: { role: "status" } });
  host.append(page);
  let timer: ReturnType<typeof setTimeout> | undefined;
  let stopped = false;
  const say = (text: string) => el("p", { text });
  const wrong = (text: string) => el("p", { className: "pg-cs-error-line", text, attrs: { role: "alert" } });
  const act = (action: string, label: string, path: string) => {
    const b = button(action, label, async () => {
      b.disabled = true;
      let error: unknown;
      try {
        await shell.apiFetch(path, { method: "POST" });
      } catch (err) {
        error = err;
      }
      if (stopped) return;
      if (action === "update-restart" && !error) page.replaceChildren(say("Starting again…"));
      else await look(error);
    });
    return b;
  };

  function draw(now: Answer, error?: unknown) {
    const lines: HTMLElement[] = [];
    if (now.running) {
      lines.push(say(`Downloading and checking version ${now.newer}…`), say("You can close this page and keep working."));
    } else if (now.newer) {
      lines.push(say(`Version ${now.newer} is out. You have ${now.installed ?? now.current}.`));
      if (now.page) {
        const notes = el("p");
        notes.append(el("a", { text: "What is new", attrs: { href: now.page, target: "_blank", rel: "noreferrer" } }));
        lines.push(notes);
      }
      if (now.failed) lines.push(wrong(`The update did not finish, and nothing changed: ${now.failed}`));
      if (now.refused) lines.push(say(`It can’t update itself here: ${now.refused}.`));
      else lines.push(act("update-install", now.failed ? "Try again" : "Update now", "/api/update"));
    } else if (now.installed) {
      lines.push(say(`Version ${now.installed} is installed.`));
      if (now.restarts) lines.push(say("Restart to use it. An answer that is being written stops."), act("update-restart", "Restart now", "/api/update/restart"));
      else lines.push(say("Run “pig-roam restart” on the computer it runs on to use it."));
    } else lines.push(say(`Version ${now.current} is the newest.`));
    if (error) lines.push(wrong(words(error)));
    page.replaceChildren(...lines);
  }

  async function look(error?: unknown) {
    clearTimeout(timer);
    try {
      const now = await shell.apiFetch<Answer>("/api/update");
      if (stopped) return;
      draw(now, error);
      if (now.running) timer = setTimeout(look, LOOK_EVERY);
    } catch (err) {
      if (!stopped) page.replaceChildren(wrong(words(err)));
    }
  }
  void look();
  return () => { stopped = true; clearTimeout(timer); };
}
