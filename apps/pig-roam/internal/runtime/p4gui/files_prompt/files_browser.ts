// Ports of apps/p4/plugins/files/{files-tree,files-rows,files-pane,picker}.tsx

import { renderAnswered, renderHeldPart, renderSpot } from "./answer.ts";
import { HOME, renderCrumbs, renderPaneCrumbs, shortened } from "./crumbs.ts";
import { entryIcon, icon, type IconName } from "./icons.ts";
import { filesMessages } from "./messages.ts";
import { popupMenu } from "./popup_menu.ts";
import { createRows, type Rows } from "./rows.ts";
import {
  btn,
  el,
  errorTextOf,
  type FileEntry,
  type FilesClient,
  type FilesCursor,
  type FilesTop,
  folderOf,
  type HeldFiles,
  isFullPath,
  matchesWords,
  pathWithin,
  replaceAll,
} from "./types.ts";
import { createUploadCards, createUploadsManager, type UploadCards, type UploadsManager } from "./upload_card.ts";

// ---------------------------------------------------------------------------
// Folders listing manager (shared by FilesTree & FilesRows)
// ---------------------------------------------------------------------------

export type FolderListing =
  | { readonly kind: "loading" }
  | { readonly kind: "failed"; readonly error: unknown }
  | { readonly kind: "listed"; readonly entries: readonly FileEntry[]; readonly next?: FilesCursor; readonly more: boolean; readonly moreError?: unknown };

export interface FoldersManager {
  readonly listings: ReadonlyMap<string, FolderListing>;
  open(folder: string): void;
  reload(folder: string): void;
  more(folder: string): void;
  subscribe(fn: () => void): () => void;
  /** Cancels the reads still out; their answers are dropped. */
  dispose(): void;
}

export function createFoldersManager(files: FilesClient): FoldersManager {
  const listings = new Map<string, FolderListing>();
  const listeners = new Set<() => void>();
  // Each folder's read: a newer one (or the end) cancels an older one and drops its answer.
  const reads = new Map<string, AbortController>();

  const emit = () => {
    for (const fn of [...listeners]) fn();
  };

  const read = (folder: string, before?: Extract<FolderListing, { kind: "listed" }>) => {
    reads.get(folder)?.abort();
    const controller = new AbortController();
    reads.set(folder, controller);
    files.entries(folder, before?.next, controller.signal).then(
      (page) => {
        if (controller.signal.aborted) return;
        const entries = before ? [...before.entries, ...page.entries] : page.entries;
        listings.set(folder, { kind: "listed", entries, next: page.next, more: false });
        emit();
      },
      (error: unknown) => {
        if (controller.signal.aborted) return;
        // A further page that fails leaves the pages there are.
        listings.set(folder, before ? { ...before, more: false, moreError: error } : { kind: "failed", error });
        emit();
      },
    );
  };

  const readFirst = (folder: string) => {
    const shown = listings.get(folder);
    // A folder read again shows what it has until the answer; a further page of the old read isn't asked meanwhile.
    listings.set(folder, shown?.kind === "listed" ? { ...shown, more: true, moreError: undefined } : { kind: "loading" });
    read(folder);
    emit();
  };

  return {
    listings,
    open(folder) {
      const shown = listings.get(folder);
      if (shown === undefined || shown.kind === "failed") readFirst(folder);
    },
    reload: readFirst,
    more(folder) {
      const shown = listings.get(folder);
      if (shown?.kind !== "listed" || !shown.next || shown.more) return;
      const listed = { ...shown, moreError: undefined };
      listings.set(folder, { ...listed, more: true });
      read(folder, listed);
      emit();
    },
    dispose() {
      for (const controller of reads.values()) controller.abort();
      reads.clear();
    },
    subscribe(fn) {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
  };
}

// ---------------------------------------------------------------------------
// FolderMenu (Upload here…)
// ---------------------------------------------------------------------------

export function renderFolderMenu(
  folder: string,
  name: string,
  /** None where the folder's list has a row for it. */
  onUpload: ((folder: string) => void) | undefined,
  onRefresh?: (folder: string) => void,
  /** Back to the folder the pane started at: in the menu of the pane's own folder. */
  onStart?: () => void,
): HTMLElement {
  const trigger = btn("", "pfp-btn pfp-btn-ghost pfp-folder-menu-btn", () => {});
  trigger.append(icon("more"));
  trigger.setAttribute("aria-label", filesMessages.folderMenu(name));
  trigger.setAttribute("data-files-folder-menu", folder);
  const popup = popupMenu(trigger, "end");
  const add = (glyph: IconName, text: string, attr: string, value: string, run: () => void) => {
    const item = btn("", "pfp-menu-item", popup.picked(run));
    item.append(icon(glyph), text);
    item.setAttribute("role", "menuitem");
    item.setAttribute(attr, value);
    popup.menu.append(item);
  };
  if (onUpload) add("upload", filesMessages.uploadHere, "data-files-upload-here", folder, () => onUpload(folder));
  if (onRefresh) add("refresh", "Refresh", "data-files-refresh", folder, () => onRefresh(folder));
  if (onStart) add("folder", filesMessages.workingFolder, "data-files-working-folder", "", onStart);
  return popup.root;
}

// ---------------------------------------------------------------------------
// FilesTree (Desktop expandable tree)
// ---------------------------------------------------------------------------

export interface FilesTreeOptions {
  readonly root: string;
  readonly folders: FoldersManager;
  readonly uploads: UploadsManager;
  readonly expanded: ReadonlySet<string>;
  readonly current?: string;
  readonly onExpandedChange: (next: Set<string>) => void;
  readonly onOpen: (entry: FileEntry) => void;
  readonly onUpload: (folder: string) => void;
  readonly onFilesDropped: (files: readonly File[], folder: string) => void;
}

/** The tree on the page: called, it ends; `show` tells it what is expanded and open by now. */
export interface FilesTreeView {
  (): void;
  show(next: { readonly expanded?: ReadonlySet<string>; readonly current?: string }): void;
}

/** What the tree has on the page of one folder: its list, and what that was drawn from. */
interface FolderOnPage {
  readonly list: HTMLElement;
  readonly rows: Rows;
  readonly cards: UploadCards;
  listing?: FolderListing;
  sending: readonly HTMLElement[];
}

export function renderFilesTree(container: HTMLElement, opts: FilesTreeOptions): FilesTreeView {
  const { root, folders, uploads, onExpandedChange, onOpen, onUpload, onFilesDropped } = opts;
  let { expanded, current } = opts;
  folders.open(root);

  const onPage = new Map<string, FolderOnPage>();
  const toggles = new Map<string, { readonly item: HTMLElement; readonly row: HTMLElement; readonly toggle: HTMLElement; open: boolean }>();
  const fileRows = new Map<string, HTMLElement>();

  const section = el("section", "pfp-tree");
  section.setAttribute("aria-label", filesMessages.folder);
  section.setAttribute("data-files-drop", "");
  section.setAttribute("data-files-rows", "");

  // The folder dragged files are over, marked: one at a time, the tree itself for its root.
  let marked: HTMLElement | null = null;
  const mark = (target: HTMLElement | null) => {
    if (marked === target) return;
    marked?.removeAttribute("data-files-drop-over");
    marked = target;
    marked?.setAttribute("data-files-drop-over", "");
  };

  const bindDrop = (target: HTMLElement, folder: string) => {
    target.addEventListener("dragover", (ev: any) => {
      const types = ev.dataTransfer?.types;
      if (types && !Array.from(types).includes("Files")) return;
      ev.preventDefault?.();
      ev.stopPropagation?.();
      mark(target);
    });
    target.addEventListener("drop", (ev: any) => {
      ev.preventDefault?.();
      ev.stopPropagation?.();
      mark(null);
      const dtFiles: File[] = ev.dataTransfer?.files ? Array.from(ev.dataTransfer.files) : [];
      if (dtFiles.length > 0) onFilesDropped(dtFiles, folder);
    });
  };
  bindDrop(section, root);
  section.addEventListener("dragleave", (ev: any) => {
    // Leaving the tree itself, not a row inside it.
    if (!ev.relatedTarget || !section.contains(ev.relatedTarget)) mark(null);
  });

  const item = (depth: number, className = "pfp-tree-item", text?: string) => {
    const li = el("li", className, text);
    li.setAttribute("data-depth", String(Math.min(depth, 6)));
    return li;
  };

  const folderRow = (entry: FileEntry, depth: number): HTMLElement => {
    const li = item(depth);
    const row = el("div", "pfp-tree-row pfp-tree-folder");
    row.setAttribute("data-files-entry", entry.name);
    row.setAttribute("data-files-entry-kind", "directory");
    bindDrop(row, entry.path);
    const toggle = btn("", "pfp-tree-btn", () => {
      const next = new Set(expanded);
      if (!next.delete(entry.path)) {
        next.add(entry.path);
        folders.open(entry.path);
      }
      onExpandedChange(next);
    });
    toggle.append(icon("chevron"), icon("folder"), icon("folder-open"), el("span", "pfp-entry-name", entry.name));
    toggle.setAttribute("aria-expanded", "false");
    toggle.setAttribute("data-files-toggle", entry.path);
    row.append(toggle, renderFolderMenu(entry.path, entry.name, onUpload, (f) => folders.reload(f)));
    li.append(row);
    toggles.set(entry.path, { item: li, row, toggle, open: false });
    return li;
  };

  const markCurrent = (row: HTMLElement | undefined, isCurrent: boolean) => {
    if (!row) return;
    row.className = isCurrent ? "pfp-tree-row pfp-tree-file active" : "pfp-tree-row pfp-tree-file";
    if (isCurrent) row.setAttribute("aria-current", "true");
    else row.removeAttribute("aria-current");
  };

  const fileRow = (entry: FileEntry, depth: number): HTMLElement => {
    const li = item(depth);
    const row = btn("", "", () => onOpen(entry));
    row.append(entryIcon(entry.kind), el("span", "pfp-entry-name", entry.name));
    row.setAttribute("data-files-entry", entry.name);
    row.setAttribute("data-files-entry-kind", entry.kind);
    markCurrent(row, current === entry.path);
    fileRows.set(entry.path, row);
    li.append(row);
    return li;
  };

  /** Lets go of what the page had of `path` and the folders below it. */
  const forget = (path: string) => {
    fileRows.delete(path);
    toggles.delete(path);
    const gone = onPage.get(path);
    if (!gone) return;
    onPage.delete(path);
    gone.rows.end(forgetRow);
  };
  const forgetRow = (key: string) => forget(key.slice(key.indexOf(":") + 1));

  const listRows = (folder: string, depth: number, rows: Rows, listing: FolderListing | undefined, sending: boolean) => {
    if (!listing || listing.kind === "loading") {
      const li = item(depth, "pfp-tree-item pfp-faded", filesMessages.loading);
      li.setAttribute("aria-busy", "true");
      li.setAttribute("data-files-loading", "");
      return [li];
    }
    if (listing.kind === "failed") {
      const li = item(depth);
      li.setAttribute("data-files-failed", "");
      const retry = btn(filesMessages.failedRetry(errorTextOf(listing.error)), "pfp-tree-row pfp-error", () =>
        folders.reload(folder),
      );
      retry.setAttribute("role", "alert");
      li.append(retry);
      return [li];
    }
    if (folder === root && listing.entries.length === 0 && !sending) {
      return [el("li", "pfp-tree-item pfp-faded", filesMessages.empty)];
    }
    const items = listing.entries.map((entry) =>
      entry.kind === "directory"
        ? rows.row(`directory:${entry.path}`, "", () => folderRow(entry, depth))
        : rows.row(`file:${entry.path}`, entry.kind, () => fileRow(entry, depth)),
    );
    if (listing.next) items.push(moreRow(folder, depth, rows, listing));
    return items;
  };

  const moreRow = (folder: string, depth: number, rows: Rows, listing: Extract<FolderListing, { kind: "listed" }>) => {
    const li = rows.row("more:", "", () => {
      const more = item(depth);
      const button = btn("", "", () => folders.more(folder));
      button.setAttribute("data-files-more", folder);
      more.append(button);
      return more;
    });
    const button = li.querySelector<HTMLButtonElement>("[data-files-more]")!;
    const failed = listing.moreError !== undefined;
    button.textContent = failed
      ? filesMessages.failedRetry(errorTextOf(listing.moreError))
      : listing.more
        ? filesMessages.loading
        : filesMessages.more;
    button.className = failed ? "pfp-tree-row pfp-error" : "pfp-tree-row pfp-faded";
    if (failed) button.setAttribute("role", "alert");
    else button.removeAttribute("role");
    button.disabled = listing.more;
    return li;
  };

  /** Brings a folder's list, and those of the expanded folders in it, to what is known by now; the rest is left alone. */
  const drawFolder = (folder: string, depth: number): HTMLElement => {
    let page = onPage.get(folder);
    if (!page) {
      page = { list: el("ul", "pfp-tree-list"), rows: createRows(), cards: createUploadCards(uploads), sending: [] };
      onPage.set(folder, page);
    }
    const { list, rows } = page;
    const listing = folders.listings.get(folder);
    const cards = page.cards.of(folder);
    const sameCards = cards.length === page.sending.length && cards.every((card, i) => card === page.sending[i]);
    if (!listing || listing !== page.listing || !sameCards) {
      page.listing = listing;
      page.sending = cards;
      const sending = cards.map((card) => {
        const li = (card.parentNode as HTMLElement | null) ?? item(depth, "pfp-tree-item pfp-tree-upload");
        if (card.parentNode !== li) li.append(card);
        return li;
      });
      const items = listRows(folder, depth, rows, listing, cards.length > 0);
      rows.end(forgetRow);
      replaceAll(list, ...sending, ...items);
    }
    if (listing?.kind === "listed") {
      for (const entry of listing.entries) if (entry.kind === "directory") drawExpanded(entry, depth + 1);
    }
    return list;
  };

  const drawExpanded = (entry: FileEntry, depth: number) => {
    const shown = toggles.get(entry.path);
    if (!shown) return;
    const open = expanded.has(entry.path);
    if (shown.open !== open) {
      shown.open = open;
      shown.row.className = open ? "pfp-tree-row pfp-tree-folder open" : "pfp-tree-row pfp-tree-folder";
      shown.toggle.setAttribute("aria-expanded", open ? "true" : "false");
      if (!open) onPage.get(entry.path)?.list.remove();
    }
    if (!open) return;
    const list = drawFolder(entry.path, depth);
    if (list.parentNode !== shown.item) shown.item.append(list);
  };

  const paint = () => {
    drawFolder(root, 0);
  };

  replaceAll(container, section);
  const rootList = drawFolder(root, 0);
  rootList.setAttribute("role", "tree");
  rootList.setAttribute("aria-label", root);
  section.append(rootList);
  const u1 = folders.subscribe(paint);
  const u2 = uploads.subscribe(paint);
  const end = () => {
    u1();
    u2();
  };
  return Object.assign(end, {
    show(next: { readonly expanded?: ReadonlySet<string>; readonly current?: string }) {
      if ("current" in next && next.current !== current) {
        markCurrent(current === undefined ? undefined : fileRows.get(current), false);
        current = next.current;
        markCurrent(current === undefined ? undefined : fileRows.get(current), true);
      }
      if (next.expanded) {
        expanded = next.expanded;
        paint();
      }
    },
  });
}

/** An entry's row of a list one folder deep: its icon and name, and a chevron on a folder. */
function nameRow(row: HTMLElement, entry: FileEntry): void {
  row.append(entryIcon(entry.kind), el("span", "pfp-entry-name", entry.name));
  if (entry.kind === "directory") row.append(icon("chevron"));
}

/** "Load more", or why the page asked last didn't come: a press asks it again. */
function morePageButton(
  page: { readonly more: boolean; readonly moreError?: unknown },
  attr: string,
  onMore: () => void,
): HTMLButtonElement {
  const failed = page.moreError !== undefined;
  const text = failed
    ? filesMessages.failedRetry(errorTextOf(page.moreError))
    : page.more
      ? filesMessages.loading
      : filesMessages.more;
  const button = btn(text, failed ? "pfp-choice-row pfp-error" : "pfp-choice-row pfp-faded", onMore);
  if (failed) button.setAttribute("role", "alert");
  button.disabled = page.more;
  button.setAttribute("data-files-more", attr);
  return button;
}

// ---------------------------------------------------------------------------
// FilesRows (Phone single-folder row view)
// ---------------------------------------------------------------------------

export function renderFilesRows(
  container: HTMLElement,
  opts: {
    readonly folder: string;
    readonly current?: string;
    readonly folders: FoldersManager;
    readonly uploads: UploadsManager;
    readonly onOpen: (entry: FileEntry) => void;
    readonly onUpload: (folder: string) => void;
  },
): () => void {
  const { folder, folders, uploads, onOpen, onUpload } = opts;
  folders.open(folder);

  const root = el("div", "pfp-rows");
  root.setAttribute("data-files-rows", "");
  const uploadBtn = btn("", "pfp-choice-row", () => onUpload(folder));
  uploadBtn.append(icon("upload"), el("span", "pfp-entry-name", filesMessages.uploadHere));
  uploadBtn.setAttribute("data-files-upload-here", folder);
  const cards = createUploadCards(uploads);
  const upWrap = el("div", "pfp-uploads");
  upWrap.setAttribute("data-files-uploads", "");
  const rows = createRows();
  let drawn: FolderListing | undefined;
  let listed: HTMLElement | undefined;

  const paint = () => {
    const sending = cards.of(folder);
    replaceAll(upWrap, ...sending);
    const listing = folders.listings.get(folder);
    if (!listed || !listing || listing !== drawn) {
      drawn = listing;
      listed = drawListing(listing);
    }
    replaceAll(root, uploadBtn, sending.length > 0 && upWrap, listed);
  };

  const list = el("div", "pfp-choice-list");
  const drawListing = (listing: FolderListing | undefined): HTMLElement => {
    if (!listing || listing.kind === "loading") {
      const p = el("p", "pfp-faded", filesMessages.loading);
      p.setAttribute("data-files-loading", "");
      return p;
    }
    if (listing.kind === "failed") {
      const box = el("div", "pfp-note");
      box.setAttribute("data-files-failed", "");
      const errP = el("p", "pfp-error", errorTextOf(listing.error));
      errP.setAttribute("role", "alert");
      const retry = btn(filesMessages.retry, "pfp-btn pfp-btn-secondary", () => folders.reload(folder));
      retry.setAttribute("data-files-retry", "");
      box.append(errP, retry);
      return box;
    }
    if (listing.entries.length === 0) return el("p", "pfp-faded", filesMessages.empty);
    const items = listing.entries.map((entry) =>
      rows.row(entry.path, entry.kind, () => {
        const row = btn("", "pfp-choice-row", () => {
          if (entry.kind !== "directory") {
            list.querySelector("[aria-current]")?.removeAttribute("aria-current");
            row.setAttribute("aria-current", "true");
          }
          onOpen(entry);
        });
        if (entry.path === opts.current) row.setAttribute("aria-current", "true");
        nameRow(row, entry);
        row.setAttribute("data-files-entry", entry.name);
        row.setAttribute("data-files-entry-kind", entry.kind);
        return row;
      }),
    );
    rows.end();
    replaceAll(list, ...items, listing.next && morePageButton(listing, folder, () => folders.more(folder)));
    return list;
  };

  replaceAll(container, root);
  paint();
  const u1 = folders.subscribe(paint);
  const u2 = uploads.subscribe(paint);
  return () => {
    u1();
    u2();
  };
}

// ---------------------------------------------------------------------------
// FilesPane (Combines Crumbs, FolderMenu, FilesTree/FilesRows, hidden upload input)
// ---------------------------------------------------------------------------

export interface FilesPaneOptions {
  readonly held: HeldFiles;
  readonly path?: string;
  readonly home?: string;
  /** What the workspace's own folder is called, for paths below it. */
  readonly name?: string;
  /** Where "Working folder" goes back to. */
  readonly start?: string;
  readonly narrow?: boolean;
  readonly onOpenFile?: (path: string) => void;
  readonly onNavigate?: (folder: string) => void;
}

export function renderFilesPane(container: HTMLElement, opts: FilesPaneOptions): () => void {
  const wrapper = el("div", "pfp-browser");
  replaceAll(container, wrapper);

  return renderHeldPart(wrapper, opts.held, (files, target) => {
    const folders = createFoldersManager(files);
    const uploads = createUploadsManager(files, (folder) => folders.reload(folder));
    let expanded = new Set<string>();
    let currentFolder = opts.path ?? opts.home ?? ".";
    const phone = opts.narrow === undefined ? globalThis.matchMedia?.("(width < 48rem)") : undefined;
    let home = opts.home;
    let openedFile: string | undefined;
    let uploadTarget = currentFolder;
    let innerDispose: (() => void) | null = null;
    let tree: FilesTreeView | null = null;
    let disposed = false;
    /** The entry opened last: a link's target that answers after another one was opened is dropped. */
    let opened = 0;

    const input = el("input", "pfp-hidden-input");
    input.type = "file";
    input.setAttribute("multiple", "");
    input.setAttribute("data-files-upload-input", "");

    const body = el("div", "pfp-browser-body");
    replaceAll(target, input, body);

    const startUpload = (picked: readonly File[], folder: string) => {
      const listing = folders.listings.get(folder);
      const existing = listing?.kind === "listed" ? new Set(listing.entries.map((e) => e.name)) : undefined;
      uploads.start(picked, folder, existing);
      folders.open(folder);
      expanded = new Set(expanded).add(folder);
      tree?.show({ expanded });
    };

    input.addEventListener("change", () => {
      const picked = input.files ? Array.from(input.files) : [];
      if (picked.length > 0) startUpload(picked, uploadTarget);
      input.value = "";
    });

    const pickInto = (folder: string) => {
      uploadTarget = folder;
      input.click();
    };

    /** Known once the server said it: until then the path starts at the workspace's folder. */
    let top: FilesTop | undefined;
    const left = new AbortController();
    /** One name for what is in the workspace's folder, reached from above it or not. */
    const named = (path: string) => (top ? pathWithin(top.folder, path) : path);

    const goFolder = (to: string) => {
      const folder = named(to);
      opened += 1;
      currentFolder = folder;
      opts.onNavigate?.(folder);
      drawSpot();
      body.querySelector<HTMLElement>('[aria-current="location"]')?.focus();
    };

    const openFile = (path: string) => {
      openedFile = path;
      tree?.show({ current: path });
      opts.onOpenFile?.(named(path));
    };

    const handleOpen = (entry: FileEntry) => {
      const mine = ++opened;
      if (entry.kind === "directory") goFolder(entry.path);
      else if (entry.kind === "file") openFile(entry.path);
      else {
        const left = () => disposed || mine !== opened;
        files.info(entry.path).then(
          (resolved) => {
            if (left()) return;
            if (resolved.kind === "directory") goFolder(resolved.path);
            else opts.onOpenFile?.(named(resolved.path));
          },
          () => {
            if (!left()) opts.onOpenFile?.(named(entry.path));
          },
        );
      }
    };

    let drawCrumbs = () => {};
    /** Files that name no outermost folder: every folder above a full path is offered. */
    const unlimited = (): FilesTop | undefined =>
      !files.top && home && isFullPath(currentFolder) ? { folder: home, top: currentFolder.slice(0, currentFolder.indexOf("/") + 1), home } : undefined;
    const drawSpot = () => {
      if (innerDispose) {
        innerDispose();
        innerDispose = null;
        tree = null;
      }
      const pane = el("section", "pfp-pane");
      pane.setAttribute("data-files-path", currentFolder);

      const head = el("div", "pfp-head");
      const crumbsAt = el("div", "pfp-path-at");
      head.append(crumbsAt);
      drawCrumbs = () => {
        const next = renderPaneCrumbs(currentFolder, top ?? unlimited(), opts.name || HOME, goFolder);
        const held = crumbsAt.contains(document.activeElement);
        replaceAll(crumbsAt, next);
        if (held) next.querySelector<HTMLElement>("[data-files-parents]")?.focus();
      };
      drawCrumbs();
      const narrow = opts.narrow ?? phone?.matches;
      const name = currentFolder === "." && opts.name ? opts.name : currentFolder;
      const start = opts.start;
      head.append(
        renderFolderMenu(
          currentFolder,
          name,
          narrow ? undefined : pickInto,
          (f) => folders.reload(f),
          start === undefined ? undefined : () => goFolder(start),
        ),
      );

      const viewHost = el("div", "pfp-view-host");
      pane.append(head, viewHost);
      replaceAll(body, pane);

      if (narrow) {
        innerDispose = renderFilesRows(viewHost, {
          folder: currentFolder,
          current: openedFile,
          folders,
          uploads,
          onOpen: handleOpen,
          onUpload: pickInto,
        });
      } else {
        tree = renderFilesTree(viewHost, {
          root: currentFolder,
          folders,
          uploads,
          expanded,
          current: openedFile,
          onExpandedChange: (next) => {
            expanded = next;
            tree?.show({ expanded });
          },
          onOpen: handleOpen,
          onUpload: pickInto,
          onFilesDropped: startUpload,
        });
        innerDispose = tree;
      }
    };

    const start = () => {
      drawSpot();
      files.top?.(left.signal).then(
        (answer) => {
          if (disposed) return;
          top = answer;
          drawCrumbs();
        },
        // The path then starts at the workspace's folder: nothing above it is offered.
        () => {},
      );
      phone?.addEventListener("change", drawSpot);
    };
    if (!opts.path && !home) {
      files.home().then(
        (h) => {
          if (disposed) return;
          home = h;
          currentFolder = h;
          start();
        },
        () => {
          if (!disposed) start();
        },
      );
    } else {
      start();
    }

    return () => {
      disposed = true;
      left.abort();
      phone?.removeEventListener("change", drawSpot);
      folders.dispose();
      if (innerDispose) innerDispose();
    };
  });
}

// ---------------------------------------------------------------------------
// Picker (FolderPickerSheet, FilePickerSheet, FolderBrowseButton)
// ---------------------------------------------------------------------------

export interface PickerOptions {
  readonly held: HeldFiles;
  readonly pick: "folder" | "file";
  readonly start?: string;
  readonly onPick: (path: string) => void;
  readonly onClose?: () => void;
}

export function renderPicker(container: HTMLElement, opts: PickerOptions): () => void {
  const { held, pick, start, onPick, onClose } = opts;
  const wrap = el("div", "pfp-picker");
  wrap.setAttribute("data-files-picker", pick);
  replaceAll(container, wrap);

  if (held.kind === "loading") {
    const p = el("p", "pfp-faded", filesMessages.loading);
    p.setAttribute("data-files-loading", "");
    replaceAll(wrap, p);
    return () => {};
  }
  if (held.kind === "refused") {
    const p = el("p", "pfp-error", errorTextOf(held.error));
    p.setAttribute("data-files-denied", "");
    p.setAttribute("role", "alert");
    replaceAll(wrap, p);
    return () => {};
  }

  const files = held.files;
  let home: string | undefined;
  let currentFolder = start && start.length > 0 ? start : "";
  let filter = "";
  let rows: FileEntry[] = [];
  let nextCursor: FilesCursor | undefined;
  let loading = true;
  let failedError: unknown = null;
  let loadingMore = false;
  let moreError: unknown;
  let seq = 0;
  let disposed = false;
  const rowsOnPage = createRows();
  const input = el("input", "pfp-input");
  input.type = "text";
  input.setAttribute("placeholder", filesMessages.filter);
  input.setAttribute("aria-label", filesMessages.filter);
  input.setAttribute("data-files-filter", "");
  input.addEventListener("input", () => {
    filter = input.value;
    paintRowsOnly();
  });

  const pageOf = (entries: readonly FileEntry[], next?: FilesCursor) => {
    if (pick === "file") return { rows: [...entries], next };
    const dirs = entries.filter((r) => r.kind === "directory");
    return { rows: dirs, next: next && next.folder ? next : undefined };
  };

  const paint = () => {
    wrap.setAttribute("data-files-picker-at", loading || failedError ? "" : currentFolder);
    const nodes: Node[] = [];

    if (onClose) {
      const top = el("div", "pfp-picker-header");
      top.append(el("strong", "pfp-picker-title", pick === "folder" ? filesMessages.pickFolder : filesMessages.pickFile));
      const closeBtn = btn("", "pfp-btn pfp-btn-ghost pfp-btn-icon", onClose);
      closeBtn.append(icon("close"));
      closeBtn.setAttribute("aria-label", "Close");
      top.append(closeBtn);
      nodes.push(top);
    }

    const crumbs = renderCrumbs(currentFolder || undefined, home, (f) => loadFolder(f));
    if (crumbs) nodes.push(crumbs);

    if (loading) {
      const p = el("p", "pfp-note pfp-faded", filesMessages.loading);
      p.setAttribute("data-files-loading", "");
      nodes.push(p);
    } else if (failedError !== null) {
      const box = el("div", "pfp-note");
      box.setAttribute("data-files-failed", "");
      const errP = el("p", "pfp-error", errorTextOf(failedError));
      errP.setAttribute("role", "alert");
      const retry = btn(filesMessages.retry, "pfp-btn pfp-btn-secondary", () => loadFolder(currentFolder));
      retry.setAttribute("data-files-retry", "");
      box.append(errP, retry);
      nodes.push(box);
    } else {
      if (input.value !== filter) input.value = filter;
      nodes.push(input);
      nodes.push(rowsHost);
      paintRowsOnly();
    }

    replaceAll(wrap, ...nodes);
  };

  const rowsHost = el("div", "pfp-choice-list");
  rowsHost.setAttribute("data-files-rows", "");

  const paintRowsOnly = () => {
    const words = filter.trim();
    const visible = words === "" ? rows : rows.filter((r) => matchesWords(r.name, words));
    const items: Node[] = [];

    if (pick === "folder") {
      const useBtn = btn(`${filesMessages.useFolder(shortened(currentFolder, home))}`, "pfp-choice-row pfp-choice-use", () =>
        onPick(currentFolder),
      );
      useBtn.setAttribute("data-files-use", "");
      items.push(useBtn);
    }

    // A row the filter hides is kept: it is there again as the filter changes.
    for (const row of rows) rowsOnPage.row(row.path, row.kind, () => rowButton(row));
    items.push(...visible.map((row) => rowsOnPage.row(row.path, row.kind, () => rowButton(row))));
    rowsOnPage.end();

    if (nextCursor) items.push(morePageButton({ more: loadingMore, moreError }, "", loadMore));

    if (rows.length === 0) {
      items.push(el("p", "pfp-note pfp-faded", pick === "folder" ? filesMessages.noFolders : filesMessages.empty));
    }

    replaceAll(rowsHost, ...items);
  };

  const rowButton = (row: FileEntry): HTMLElement => {
    const rowBtn = btn("", "pfp-choice-row", () => {
      if (row.kind === "directory") loadFolder(row.path);
      else if (pick === "file" && row.kind === "file") onPick(row.path);
      else if (row.kind === "symlink") {
        const mySeq = seq;
        files.info(row.path).then(
          (target) => {
            if (seq !== mySeq) return;
            if (target.kind === "directory") loadFolder(target.path);
            else if (pick === "file") onPick(target.path);
          },
          (err) => {
            if (seq !== mySeq) return;
            failedError = err;
            paint();
          },
        );
      }
    });
    nameRow(rowBtn, row);
    rowBtn.setAttribute("data-files-entry", row.name);
    rowBtn.setAttribute("data-files-entry-kind", row.kind);
    return rowBtn;
  };

  const loadMore = () => {
    if (loadingMore || !nextCursor) return;
    const mySeq = seq;
    loadingMore = true;
    moreError = undefined;
    paintRowsOnly();
    files.entries(currentFolder, nextCursor).then(
      (page) => {
        if (seq !== mySeq) return;
        const added = pageOf(page.entries, page.next);
        rows = [...rows, ...added.rows];
        nextCursor = added.next;
        loadingMore = false;
        paintRowsOnly();
      },
      (err) => {
        if (seq !== mySeq) return;
        loadingMore = false;
        moreError = err;
        paintRowsOnly();
      },
    );
  };

  const loadFolder = (folder: string) => {
    const mySeq = ++seq;
    currentFolder = folder;
    filter = "";
    loading = true;
    failedError = null;
    loadingMore = false;
    moreError = undefined;
    paint();
    files.entries(folder).then(
      (page) => {
        if (seq !== mySeq) return;
        const parsed = pageOf(page.entries, page.next);
        rows = parsed.rows;
        nextCursor = parsed.next;
        loading = false;
        paint();
      },
      (err) => {
        if (seq !== mySeq) return;
        failedError = err;
        loading = false;
        paint();
      },
    );
  };

  files.home().then(
    (h) => {
      if (disposed) return;
      home = h;
      if (!currentFolder) loadFolder(h);
      else paint();
    },
    () => {
      if (!disposed && !currentFolder) loadFolder(".");
    },
  );

  if (currentFolder) {
    loadFolder(currentFolder);
  }

  return () => {
    disposed = true;
    seq++;
  };
}

export function renderFolderBrowseButton(
  container: HTMLElement,
  opts: { readonly held: HeldFiles; readonly start?: string; readonly onPick: (folder: string) => void },
): () => void {
  const wrap = el("div", "pfp-browse");
  const sheet = el("div", "pfp-sheet");
  sheet.hidden = true;
  let pickerDispose: (() => void) | null = null;

  const browseBtn = btn(filesMessages.browse, "pfp-btn pfp-btn-secondary", () => {
    if (!sheet.hidden) {
      sheet.hidden = true;
      pickerDispose?.();
      pickerDispose = null;
      return;
    }
    sheet.hidden = false;
    pickerDispose = renderPicker(sheet, {
      held: opts.held,
      pick: "folder",
      start: opts.start,
      onPick: (folder) => {
        opts.onPick(folder);
        sheet.hidden = true;
        pickerDispose?.();
        pickerDispose = null;
      },
      onClose: () => {
        sheet.hidden = true;
        pickerDispose?.();
        pickerDispose = null;
      },
    });
  });
  browseBtn.setAttribute("data-files-browse", "");

  wrap.append(browseBtn, sheet);
  replaceAll(container, wrap);

  return () => {
    pickerDispose?.();
    pickerDispose = null;
  };
}
