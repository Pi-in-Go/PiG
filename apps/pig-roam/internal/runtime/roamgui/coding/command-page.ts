// SPDX-License-Identifier: MIT
// Port of what apps/p4/plugins/commands/command-menu.tsx shows a page in: one field over the rows of the page that fit
// its words, the pages the person came through as chips before it. Opened at a trigger, which gets the focus back.

import { createIcon, el } from "./dom.ts";
import { type IconName, MSG } from "./types.ts";

export interface PageRow {
  readonly icon: IconName;
  readonly title: string;
  readonly hint?: string;
  /** The row stands for what is chosen now. */
  readonly current?: boolean;
  readonly dataset?: Record<string, string>;
  /** What the row does, after which the page closes; a refusal is said in the page. */
  readonly run?: () => void | Promise<void>;
  /** The page the row goes on to instead. */
  readonly page?: () => CommandPage;
  /** The words Tab, or the row's own arrow, goes on with: a folder's path, for what is in it. */
  readonly into?: string;
}

export interface PageGroup {
  readonly title: string;
  readonly rows: readonly PageRow[];
  readonly error?: string;
}

export interface CommandPage {
  readonly title: string;
  /** What the page is about, after its title. */
  readonly chips?: readonly string[];
  /** What is said when there is nothing to choose, whatever is typed. */
  readonly empty?: string;
  readonly dataset?: Record<string, string>;
  readonly inputDataset?: Record<string, string>;
  /** The page's rows for the words typed; a later call makes an earlier one's answer void. */
  groups(query: string): readonly PageGroup[] | Promise<readonly PageGroup[]>;
}

let opened = 0;

/** Opens `first` inside `anchor`, over the whole page. Answers what closes it. */
export function openCommandPage(anchor: HTMLElement, first: CommandPage, onClose?: () => void): () => void {
  const pages: CommandPage[] = [];
  const back = document.activeElement as HTMLElement | null;
  const dialog = el("dialog", { className: "pgc-page-backdrop" });
  const crumbs = el("span", { className: "pgc-page-crumbs" });
  const listId = `pgc-page-${++opened}`;
  const list = el("div", { className: "pgc-page-list", attrs: { role: "listbox", id: listId } });
  const box = el("div", { className: "pgc-page" });
  dialog.append(box);
  let input = el("input");
  let rows: { row: PageRow; node: HTMLElement }[] = [];
  let selected = 0;
  let asked = 0;
  let shownFor: string | undefined;
  let waiting: Promise<void> = Promise.resolve();
  let running = false;
  let open = true;

  const close = () => {
    if (!open) return;
    open = false;
    dialog.close?.();
    dialog.remove();
    onClose?.();
    if (back?.isConnected) back.focus?.();
  };

  const mark = (at: number) => {
    if (at === selected && rows[at]?.node.classList.contains("pgc-page-active")) return;
    rows[selected]?.node.classList.remove("pgc-page-active");
    selected = at;
    const node = rows[at]?.node;
    node?.classList.add("pgc-page-active");
    if (node) input.setAttribute("aria-activedescendant", node.id);
    else input.removeAttribute("aria-activedescendant");
  };
  const select = (at: number) => {
    mark(at);
    rows[at]?.node.scrollIntoView?.({ block: "nearest" });
  };

  const fail = (err: unknown) => {
    list.querySelector("[data-coding-page-error]")?.remove();
    list.appendChild(errorLine(String((err as Error)?.message || err)));
  };

  const run = async ({ row }: { row: PageRow }) => {
    if (running) return;
    if (row.page) return go(row.page());
    if (!row.run) return row.into === undefined ? undefined : type(row.into);
    running = true;
    try {
      const done = row.run();
      if (done) await done;
      close();
    } catch (err) {
      fail(err);
    } finally {
      running = false;
    }
  };

  const show = (groups: readonly PageGroup[]) => {
    rows = [];
    const shown: HTMLElement[] = [];
    for (const group of groups) {
      if (!group.rows.length && !group.error) continue;
      const items = group.rows.map((row) => {
        const node = el("div", {
          className: "pgc-page-row",
          attrs: { role: "option", id: `${listId}-${rows.length}`, "aria-selected": String(row.current === true) },
          dataset: row.dataset,
          children: [
            createIcon(row.current ? "check" : row.icon),
            el("span", { className: "pgc-page-name", text: row.title }),
            row.hint ? el("span", { className: "pgc-page-hint", text: row.hint }) : null,
          ],
        });
        const entry = { row, node };
        node.addEventListener("click", () => void run(entry));
        // The pointer and the keys move one mark.
        node.addEventListener("pointermove", () => mark(rows.indexOf(entry)));
        if (row.into !== undefined && row.run) {
          const into = el("button", {
            className: "pgc-icon-btn pgc-page-into",
            attrs: { type: "button", tabindex: "-1", "aria-label": MSG.openFolder(row.title), title: MSG.openFolder(row.title) },
            children: [createIcon("chevron")],
          });
          into.addEventListener("click", (ev) => {
            ev.stopPropagation();
            type(row.into!);
          });
          node.appendChild(into);
        }
        rows.push(entry);
        return node;
      });
      shown.push(el("div", {
        attrs: { role: "group", "aria-label": group.title },
        children: [el("h3", { text: group.title }), ...items, group.error ? errorLine(group.error) : null],
      }));
    }
    list.replaceChildren(...(shown.length ? shown : [el("p", { className: "pgc-muted", attrs: { role: "status" }, text: (!input.value.trim() && pages.at(-1)?.empty) || MSG.nothingFound })]));
    select(0);
    list.scrollTop = 0;
  };

  const refresh = () => {
    const page = pages.at(-1)!;
    const turn = ++asked;
    const query = input.value;
    shownFor = query;
    const answer = page.groups(query);
    if (!(answer instanceof Promise)) {
      waiting = Promise.resolve();
      return show(answer);
    }
    waiting = answer.then(
      (groups) => {
        if (open && turn === asked) show(groups);
      },
      (err) => {
        if (!open || turn !== asked) return;
        show([]);
        fail(err);
      }
    );
  };

  function type(words: string) {
    input.value = words;
    refresh();
    input.focus?.();
  }

  /** Enter answers for the words in the field, not for rows an earlier word left. */
  const enter = async () => {
    if (shownFor !== input.value) refresh();
    let seen: Promise<void>;
    do await (seen = waiting);
    while (seen !== waiting);
    if (open && rows[selected]) await run(rows[selected]!);
  };

  const onKey = (ev: KeyboardEvent) => {
    if (ev.isComposing) return;
    const at = rows[selected]?.row;
    if (ev.key === "Enter") void enter();
    else if (ev.key === "ArrowDown" && rows.length) select((selected + 1) % rows.length);
    else if (ev.key === "ArrowUp" && rows.length) select((selected + rows.length - 1) % rows.length);
    else if (ev.key === "Tab" && !ev.shiftKey && at?.into !== undefined) type(at.into);
    else if (ev.key === "Backspace" && !input.value && pages.length > 1) {
      pages.pop();
      enterPage();
    } else if (ev.key === "Escape") {
      ev.stopPropagation();
      close();
    } else return;
    ev.preventDefault();
  };

  function go(page: CommandPage) {
    pages.push(page);
    enterPage();
  }

  function enterPage() {
    const page = pages.at(-1)!;
    dialog.setAttribute("aria-label", page.title);
    list.setAttribute("aria-label", page.title);
    crumbs.replaceChildren(...[page.title, ...(page.chips ?? [])].map((text) =>
      el("span", { className: "pgc-page-crumb", children: [el("span", { text }), createIcon("chevron")] })
    ));
    input = el("input", {
      className: "pgc-page-input",
      attrs: { type: "text", role: "combobox", "aria-expanded": "true", "aria-controls": listId, "aria-autocomplete": "list", placeholder: MSG.searchHere, "aria-label": page.title, spellcheck: "false", autocomplete: "off", autocapitalize: "off" },
      dataset: page.inputDataset,
    });
    input.addEventListener("input", refresh);
    input.addEventListener("keydown", onKey);
    const shut = el("button", { className: "pgc-icon-btn", attrs: { type: "button", "aria-label": MSG.close }, children: [createIcon("close")] });
    shut.addEventListener("click", close);
    for (const key of Object.keys(box.dataset)) delete box.dataset[key];
    Object.assign(box.dataset, page.dataset);
    box.replaceChildren(el("div", { className: "pgc-page-head", children: [createIcon("search"), crumbs, input, shut] }), list);
    refresh();
    input.focus?.();
  }

  dialog.addEventListener("click", (ev) => {
    if (ev.target === dialog) close();
  });
  dialog.addEventListener("cancel", (ev) => {
    ev.preventDefault();
    close();
  });
  anchor.appendChild(dialog);
  dialog.showModal?.();
  go(first);
  return close;
}

function errorLine(text: string): HTMLElement {
  return el("p", { className: "pgc-error-line", attrs: { role: "alert" }, dataset: { codingPageError: "" }, text });
}
