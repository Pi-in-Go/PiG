import type { ViewContext } from "@pig-roam/app/v1/web";
import { el } from "./types.ts";

// Selection stays with the shell: it restores the harness, working directory
// and messages and emits session-loading for the frame's transcript pane.
export function mountSessions(host: HTMLElement, shell: ViewContext["shell"]): () => void {
  const search = el("input", { attrs: { type: "search", placeholder: "Find a session", "aria-label": "Find a session", "data-roam-session-search": "" } });
  const create = el("button", { className: "roam-button", text: "New session", attrs: { type: "button", "data-roam-action": "new-session" } });
  const notice = el("p", { attrs: { role: "status" } });
  const list = el("div", { className: "roam-session-list" });
  host.append(search, create, notice, list);
  let disposed = false;
  let pending = false;
  let state = shell.getState();
  let missed: typeof state | undefined;

  async function open(select: () => Promise<unknown>) {
    if (pending || disposed) return;
    pending = true;
    create.disabled = list.inert = true;
    notice.textContent = "Opening session…";
    notice.hidden = false;
    try {
      await select();
    } catch (error) {
      if (!disposed) notice.textContent = error instanceof Error ? error.message : "Could not open session.";
    } finally {
      pending = false;
      if (!disposed) {
        create.disabled = list.inert = false;
        const said = notice.textContent;
        if (missed) update(missed);
        // The list is new, the refusal is not over.
        if (said) {
          notice.textContent = said;
          notice.hidden = false;
        }
      }
    }
  }

  function paint() {
    const query = search.value.trim().toLowerCase();
    const rows: HTMLButtonElement[] = [];
    const add = (title: string, subtitle: string, active: boolean, select: () => Promise<void>) => {
      if (query && !title.toLowerCase().includes(query) && !subtitle.toLowerCase().includes(query)) return;
      const row = el("button", { className: "roam-button", attrs: { type: "button", "data-roam-action": "resume-session", "aria-current": active ? "page" : undefined } });
      row.append(el("span", { text: title }), el("small", { text: subtitle }));
      row.addEventListener("click", () => void open(select));
      rows.push(row);
    };
    for (const conversation of state.durableConversations) {
      if (conversation.archived) continue;
      const updated = conversation.updatedAt || conversation.createdAt;
      const activity = updated ? new Date(updated).toLocaleString() : "";
      add(conversation.title?.trim() || `Session ${conversation.id.slice(0, 8)}`,
        [conversation.cwd || "Saved conversation", activity].filter(Boolean).join(" · "), conversation.id === state.activeDurableId,
        () => shell.selectDurableConversation(conversation));
    }
    for (const session of state.sessions) {
      add(session.title || session.id, [session.harness, session.project || session.cwd].filter(Boolean).join(" · "),
        !state.activeDurableId && state.activeSessionId === session.id,
        () => shell.selectSession(session));
    }
    list.replaceChildren(...rows);
    notice.hidden = rows.length > 0;
    notice.textContent = query ? "No matching sessions." : "No sessions yet.";
  }

  create.addEventListener("click", () => void open(async () => {
    if (!await shell.createDurableConversation()) throw new Error("Could not create session.");
  }));
  search.addEventListener("input", paint);
  function update(next: typeof state) {
    missed = pending ? next : undefined;
    if (pending || (state.sessions === next.sessions && state.durableConversations === next.durableConversations)) return;
    state = next;
    paint();
  }
  const unsubscribe = shell.subscribe(update);
  paint();
  search.focus();
  return () => {
    disposed = true;
    unsubscribe();
  };
}
