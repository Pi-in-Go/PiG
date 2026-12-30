// Port of apps/p4/plugins/notes/notes-view.tsx.
// Renders a notebook's notes with author attribution, writer add box, inline edit/save/cancel, delete,
// order toggle, and pagination ("More notes").

import {
  btn,
  clearNode,
  el,
  makeErrorLine,
  MSG,
  type NoteAuthor,
  type NoteId,
  type NoteRow,
  type NotesOrder,
  type SessionId,
  setErrorLine,
} from "./types.ts";

/** What the reader has written and not sent yet; the owner of the screen keeps it while the screen is drawn again. */
export interface NotesDraft {
  add: string;
  edit?: { readonly note: NoteId; text: string };
}

export interface NotesScreenOptions {
  readonly draft?: NotesDraft;
  readonly rows: readonly NoteRow[] | undefined;
  readonly loading?: boolean;
  readonly moreAfter?: boolean;
  readonly canWrite: boolean;
  readonly order?: NotesOrder;
  readonly error?: string;
  readonly agentNameResolver?: (session: SessionId) => string;
  readonly onAdd?: (text: string) => Promise<void> | void;
  readonly onEdit?: (note: NoteId, text: string) => Promise<void> | void;
  readonly onRemove?: (note: NoteId) => Promise<void> | void;
  readonly onMore?: () => Promise<void> | void;
  readonly onOrderChange?: (order: NotesOrder) => Promise<void> | void;
}

function authorLabel(author: NoteAuthor, agentNameResolver?: (session: SessionId) => string): string {
  if (author.kind === "person") return ("name" in author && author.name) ? author.name : "Unknown";
  if (author.kind === "agent" && "session" in author && author.session) {
    return agentNameResolver ? agentNameResolver(author.session) : MSG.byAgentFallback;
  }
  return MSG.byPi;
}

export function NotesScreen(opts: NotesScreenOptions): HTMLElement {
  const section = el("section", "snt-notes-part", undefined, { "data-notes-screen": "" });
  const errorLine = makeErrorLine(opts.error ?? "");
  const draft: NotesDraft = opts.draft ?? { add: "" };

  const runAction = (fn: () => Promise<void> | void, onFailure?: () => void): void => {
    setErrorLine(errorLine, "");
    const fail = (err: unknown): void => {
      onFailure?.();
      setErrorLine(errorLine, err);
    };
    try {
      const res = fn();
      if (res && typeof (res as Promise<void>).catch === "function") (res as Promise<void>).catch(fail);
    } catch (err) {
      fail(err);
    }
  };

  // Optional order toggle bar
  if (opts.onOrderChange && opts.order) {
    const bar = el("div", "snt-notes-toolbar");
    const label = el("span", "snt-muted", `${MSG.order}:`);
    const nextOrder: NotesOrder = opts.order === "newest" ? "oldest" : "newest";
    const toggle = btn(
      opts.order === "newest" ? MSG.newest : MSG.oldest,
      "snt-btn snt-btn-ghost",
      () => runAction(() => opts.onOrderChange?.(nextOrder)),
      { "data-notes-order-toggle": opts.order },
    );
    bar.append(label, toggle);
    section.appendChild(bar);
  }

  // Add note box (only for writers)
  if (opts.canWrite && opts.onAdd) {
    const form = el("form", "snt-notes-add", undefined, { "data-notes-add-form": "" });
    const textarea = el("textarea", "snt-textarea", undefined, {
      "aria-label": MSG.newNote,
      placeholder: MSG.newNote,
      rows: "2",
      "data-notes-add-input": "",
    });
    const addBtn = el("button", "snt-btn snt-btn-primary", MSG.add, {
      type: "submit",
      disabled: true,
      "data-notes-add-btn": "",
    }) as HTMLButtonElement;
    textarea.value = draft.add;

    const syncAdd = (): void => {
      draft.add = textarea.value;
      addBtn.disabled = textarea.value.trim() === "";
    };
    syncAdd();
    textarea.addEventListener("input", syncAdd);
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      const text = textarea.value;
      if (text.trim() === "") return;
      textarea.value = "";
      syncAdd();
      runAction(() => opts.onAdd?.(text), () => {
        textarea.value = [text, draft.add].filter(Boolean).join("\n");
        syncAdd();
      });
    });

    form.append(textarea, addBtn);
    section.appendChild(form);
  }

  const listWrap = el("div", "snt-notes-list-wrap");
  section.appendChild(listWrap);

  const renderList = (): void => {
    clearNode(listWrap);
    if (opts.loading || opts.rows === undefined) {
      listWrap.appendChild(el("p", "snt-muted", MSG.loading, { "data-notes-loading": "" }));
      return;
    }
    if (opts.rows.length === 0) {
      listWrap.appendChild(el("p", "snt-muted", MSG.emptyNotes, { "data-notes-empty": "" }));
      return;
    }

    const ul = el("ul", "snt-notes-rows", undefined, { "data-notes-rows": "" });
    for (const note of opts.rows) {
      const editing = draft.edit;
      if (editing?.note === note.note && opts.canWrite && opts.onEdit) {
        const li = el("li", "snt-note-row snt-note-editing", undefined, {
          "data-note-id": note.note,
          "data-note-editing": "",
        });
        const area = el("textarea", "snt-textarea", undefined, {
          "aria-label": MSG.edit,
          rows: "2",
          "data-note-edit-input": note.note,
        });
        area.value = editing.text;
        area.addEventListener("input", () => {
          editing.text = area.value;
        });
        const saveBtn = btn(MSG.save, "snt-btn snt-btn-primary", () => {
          draft.edit = undefined;
          renderList();
          runAction(() => opts.onEdit?.(note.note, editing.text), () => {
            draft.edit ??= editing;
            renderList();
          });
        }, { "data-note-save": note.note });
        const cancelBtn = btn(MSG.cancel, "snt-btn snt-btn-ghost", () => {
          draft.edit = undefined;
          renderList();
        }, { "data-note-cancel": note.note });
        li.append(area, saveBtn, cancelBtn);
        ul.appendChild(li);
        continue;
      }

      const li = el("li", "snt-note-row", undefined, { "data-note-id": note.note });
      const body = el("div", "snt-note-body");
      body.append(
        el("p", "snt-note-text", note.text, { "data-note-text": note.note }),
        el(
          "span",
          "snt-note-written",
          MSG.written(authorLabel(note.author, opts.agentNameResolver), note.writtenAt),
          { "data-note-author": note.note },
        ),
      );
      li.appendChild(body);

      if (opts.canWrite && (opts.onEdit || opts.onRemove)) {
        const controls = el("div", "snt-note-controls");
        if (opts.onEdit) {
          controls.appendChild(
            btn(MSG.edit, "snt-btn snt-btn-ghost", () => {
              draft.edit = { note: note.note, text: note.text };
              renderList();
            }, { "aria-label": MSG.edit, "data-note-edit": note.note }),
          );
        }
        if (opts.onRemove) {
          controls.appendChild(
            btn(MSG.remove, "snt-btn snt-btn-ghost snt-btn-danger", () => {
              runAction(() => opts.onRemove?.(note.note));
            }, { "aria-label": MSG.remove, "data-note-remove": note.note }),
          );
        }
        li.appendChild(controls);
      }
      ul.appendChild(li);
    }
    listWrap.appendChild(ul);
  };

  renderList();

  if (opts.moreAfter && opts.onMore) {
    const moreBtn = btn(MSG.moreNotes, "snt-btn snt-btn-ghost snt-notes-more", () => {
      runAction(() => opts.onMore?.());
    }, { "data-notes-more": "" });
    section.appendChild(moreBtn);
  }

  section.appendChild(errorLine);
  return section;
}
