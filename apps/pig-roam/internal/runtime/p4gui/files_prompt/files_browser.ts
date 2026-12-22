// Ports of apps/p4/plugins/files/{files-tree,files-rows,files-pane,picker}.tsx

import { renderAnswered, renderHeldPart, renderSpot } from "./answer.ts";
import { renderCrumbs, shortened } from "./crumbs.ts";
import { filesMessages } from "./messages.ts";
import {
  btn,
  el,
  errorTextOf,
  type FileEntry,
  type FilesClient,
  type FilesCursor,
  folderOf,
  type HeldFiles,
  matchesWords,
  replaceAll,
} from "./types.ts";
import { createUploadsManager, renderUploadCard, type UploadsManager } from "./upload_card.ts";

// ---------------------------------------------------------------------------
// Folders listing manager (shared by FilesTree & FilesRows)
// ---------------------------------------------------------------------------

export type FolderListing =
  | { readonly kind: "loading" }
  | { readonly kind: "failed"; readonly error: unknown }
  | { readonly kind: "listed"; readonly entries: readonly FileEntry[]; readonly next?: FilesCursor; readonly more: boolean };

export interface FoldersManager {
  readonly listings: ReadonlyMap<string, FolderListing>;
  open(folder: string): void;
  reload(folder: string): void;
  more(folder: string): void;
  subscribe(fn: () => void): () => void;
}

export function createFoldersManager(files: FilesClient): FoldersManager {
  const listings = new Map<string, FolderListing>();
  const listeners = new Set<() => void>();
  const seqs = new Map<string, number>();

  const emit = () => {
    for (const fn of [...listeners]) fn();
  };

  const fetchFirst = (folder: string) => {
    const mySeq = (seqs.get(folder) ?? 0) + 1;
    seqs.set(folder, mySeq);
    listings.set(folder, { kind: "loading" });
    emit();
    files.entries(folder).then(
      (page) => {
        if (seqs.get(folder) !== mySeq) return;
        listings.set(folder, { kind: "listed", entries: page.entries, next: page.next, more: false });
        emit();
      },
      (error: unknown) => {
        if (seqs.get(folder) !== mySeq) return;
        listings.set(folder, { kind: "failed", error });
        emit();
      },
    );
  };

  return {
    listings,
    open(folder) {
      if (listings.has(folder)) return;
      fetchFirst(folder);
    },
    reload(folder) {
      fetchFirst(folder);
    },
    more(folder) {
      const cur = listings.get(folder);
      if (!cur || cur.kind !== "listed" || !cur.next || cur.more) return;
      const mySeq = seqs.get(folder) ?? 0;
      listings.set(folder, { ...cur, more: true });
      emit();
      files.entries(folder, cur.next).then(
        (page) => {
          if (seqs.get(folder) !== mySeq) return;
          listings.set(folder, {
            kind: "listed",
            entries: [...cur.entries, ...page.entries],
            next: page.next,
            more: false,
          });
          emit();
        },
        (error: unknown) => {
          if (seqs.get(folder) !== mySeq) return;
          listings.set(folder, { kind: "failed", error });
          emit();
        },
      );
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
  onUpload: (folder: string) => void,
  onRefresh?: (folder: string) => void,
): HTMLElement {
  const wrap = el("div", "pfp-folder-menu");
  const trigger = btn("⋯", "pfp-btn pfp-btn-ghost pfp-folder-menu-btn", (ev) => {
    ev.stopPropagation();
    menu.hidden = !menu.hidden;
    trigger.setAttribute("aria-expanded", menu.hidden ? "false" : "true");
  });
  trigger.setAttribute("aria-label", filesMessages.folderMenu(name));
  trigger.setAttribute("aria-expanded", "false");
  trigger.setAttribute("data-files-folder-menu", folder);

  const menu = el("div", "pfp-popup-menu");
  menu.hidden = true;
  menu.addEventListener("keydown", (ev) => {
    if ((ev as KeyboardEvent).key === "Escape") {
      ev.stopPropagation?.();
      menu.hidden = true;
      trigger.setAttribute("aria-expanded", "false");
      trigger.focus?.();
    }
  });
  const uploadItem = btn(filesMessages.uploadHere, "pfp-menu-item", (ev) => {
    ev.stopPropagation();
    menu.hidden = true;
    trigger.setAttribute("aria-expanded", "false");
    onUpload(folder);
  });
  uploadItem.setAttribute("data-files-upload-here", folder);
  menu.append(uploadItem);

  if (onRefresh) {
    const refreshItem = btn("Refresh", "pfp-menu-item", (ev) => {
      ev.stopPropagation();
      menu.hidden = true;
      trigger.setAttribute("aria-expanded", "false");
      onRefresh(folder);
    });
    refreshItem.setAttribute("data-files-refresh", folder);
    menu.append(refreshItem);
  }

  wrap.append(trigger, menu);
  return wrap;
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

export function renderFilesTree(container: HTMLElement, opts: FilesTreeOptions): () => void {
  const { root, folders, uploads, expanded, current, onExpandedChange, onOpen, onUpload, onFilesDropped } = opts;
  folders.open(root);

  let dragOverFolder: string | null = null;

  const section = el("section", "pfp-tree");
  section.setAttribute("aria-label", filesMessages.folder);
  section.setAttribute("data-files-drop", "");
  section.setAttribute("data-files-rows", "");

  const bindDrop = (target: HTMLElement, folder: string) => {
    target.addEventListener("dragover", (ev: any) => {
      ev.preventDefault?.();
      ev.stopPropagation?.();
      dragOverFolder = folder;
      section.setAttribute("data-files-drop-over", folder === root ? "" : folder);
      if (folder !== root) target.setAttribute("data-files-drop-over", "");
    });
    target.addEventListener("drop", (ev: any) => {
      ev.preventDefault?.();
      ev.stopPropagation?.();
      dragOverFolder = null;
      section.removeAttribute("data-files-drop-over");
      target.removeAttribute("data-files-drop-over");
      const dtFiles: File[] = ev.dataTransfer?.files ? Array.from(ev.dataTransfer.files) : [];
      if (dtFiles.length > 0) onFilesDropped(dtFiles, folder);
    });
  };
  bindDrop(section, root);
  section.addEventListener("dragleave", () => {
    dragOverFolder = null;
    section.removeAttribute("data-files-drop-over");
  });

  const renderFolderChildren = (folder: string, depth: number, listEl: HTMLElement) => {
    const sending = uploads.items.filter((u) => u.folder === folder);
    for (const upload of sending) {
      const li = el("li", "pfp-tree-item pfp-tree-upload");
      li.setAttribute("data-depth", String(Math.min(depth, 6)));
      li.append(
        renderUploadCard(upload, {
          onCancel: (id) => uploads.cancel(id),
          onReplace: (id) => uploads.replace(id),
          onRetry: (id) => uploads.retry(id),
        }),
      );
      listEl.append(li);
    }

    const listing = folders.listings.get(folder);
    if (!listing || listing.kind === "loading") {
      const li = el("li", "pfp-tree-item pfp-faded", filesMessages.loading);
      li.setAttribute("aria-busy", "true");
      li.setAttribute("data-files-loading", "");
      listEl.append(li);
      return;
    }
    if (listing.kind === "failed") {
      const li = el("li", "pfp-tree-item");
      li.setAttribute("data-files-failed", "");
      const retry = btn(filesMessages.failedRetry(errorTextOf(listing.error)), "pfp-tree-row pfp-error", () =>
        folders.reload(folder),
      );
      retry.setAttribute("role", "alert");
      li.append(retry);
      listEl.append(li);
      return;
    }
    if (folder === root && listing.entries.length === 0 && sending.length === 0) {
      listEl.append(el("li", "pfp-tree-item pfp-faded", filesMessages.empty));
      return;
    }

    for (const entry of listing.entries) {
      const li = el("li", "pfp-tree-item");
      li.setAttribute("data-depth", String(Math.min(depth, 6)));
      if (entry.kind === "directory") {
        const isOpen = expanded.has(entry.path);
        const row = el("div", isOpen ? "pfp-tree-row pfp-tree-folder open" : "pfp-tree-row pfp-tree-folder");
        row.setAttribute("data-files-entry", entry.name);
        row.setAttribute("data-files-entry-kind", "directory");
        if (dragOverFolder === entry.path) row.setAttribute("data-files-drop-over", "");
        bindDrop(row, entry.path);

        const toggle = btn(`${isOpen ? "▾" : "▸"} ${entry.name}`, "pfp-tree-btn", () => {
          const next = new Set(expanded);
          if (next.has(entry.path)) {
            next.delete(entry.path);
          } else {
            next.add(entry.path);
            folders.open(entry.path);
          }
          onExpandedChange(next);
        });
        toggle.setAttribute("aria-expanded", isOpen ? "true" : "false");
        toggle.setAttribute("data-files-toggle", entry.path);

        row.append(toggle, renderFolderMenu(entry.path, entry.name, onUpload, (f) => folders.reload(f)));
        li.append(row);
        if (isOpen) {
          const sub = el("ul", "pfp-tree-list");
          renderFolderChildren(entry.path, depth + 1, sub);
          li.append(sub);
        }
      } else {
        const isCurrent = current === entry.path;
        const row = btn(
          `${entry.kind === "symlink" ? "↗" : "·"} ${entry.name}`,
          isCurrent ? "pfp-tree-row pfp-tree-file active" : "pfp-tree-row pfp-tree-file",
          () => onOpen(entry),
        );
        row.setAttribute("data-files-entry", entry.name);
        row.setAttribute("data-files-entry-kind", entry.kind);
        if (isCurrent) row.setAttribute("aria-current", "true");
        li.append(row);
      }
      listEl.append(li);
    }

    if (listing.next) {
      const li = el("li", "pfp-tree-item");
      const moreBtn = btn(listing.more ? filesMessages.loading : filesMessages.more, "pfp-tree-row pfp-faded", () =>
        folders.more(folder),
      );
      moreBtn.disabled = listing.more;
      moreBtn.setAttribute("data-files-more", folder);
      li.append(moreBtn);
      listEl.append(li);
    }
  };

  const paint = () => {
    const ul = el("ul", "pfp-tree-list");
    ul.setAttribute("role", "tree");
    ul.setAttribute("aria-label", root);
    renderFolderChildren(root, 0, ul);
    replaceAll(section, ul);
  };

  replaceAll(container, section);
  paint();
  const u1 = folders.subscribe(paint);
  const u2 = uploads.subscribe(paint);
  return () => {
    u1();
    u2();
  };
}

// ---------------------------------------------------------------------------
// FilesRows (Phone single-folder row view)
// ---------------------------------------------------------------------------

export function renderFilesRows(
  container: HTMLElement,
  opts: {
    readonly folder: string;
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

  const paint = () => {
    const nodes: Node[] = [];
    const uploadBtn = btn(`↑ ${filesMessages.uploadHere}`, "pfp-choice-row", () => onUpload(folder));
    uploadBtn.setAttribute("data-files-upload-here", folder);
    nodes.push(uploadBtn);

    const sending = uploads.items.filter((u) => u.folder === folder);
    if (sending.length > 0) {
      const upWrap = el("div", "pfp-uploads");
      upWrap.setAttribute("data-files-uploads", "");
      for (const u of sending) {
        upWrap.append(
          renderUploadCard(u, {
            onCancel: (id) => uploads.cancel(id),
            onReplace: (id) => uploads.replace(id),
            onRetry: (id) => uploads.retry(id),
          }),
        );
      }
      nodes.push(upWrap);
    }

    const listing = folders.listings.get(folder);
    if (!listing || listing.kind === "loading") {
      const p = el("p", "pfp-faded", filesMessages.loading);
      p.setAttribute("data-files-loading", "");
      nodes.push(p);
    } else if (listing.kind === "failed") {
      const box = el("div", "pfp-note");
      box.setAttribute("data-files-failed", "");
      const errP = el("p", "pfp-error", errorTextOf(listing.error));
      errP.setAttribute("role", "alert");
      const retry = btn(filesMessages.retry, "pfp-btn pfp-btn-secondary", () => folders.reload(folder));
      retry.setAttribute("data-files-retry", "");
      box.append(errP, retry);
      nodes.push(box);
    } else if (listing.entries.length === 0) {
      nodes.push(el("p", "pfp-faded", filesMessages.empty));
    } else {
      const list = el("div", "pfp-choice-list");
      for (const entry of listing.entries) {
        const prefix = entry.kind === "directory" ? "▸" : entry.kind === "symlink" ? "↗" : "·";
        const row = btn(`${prefix} ${entry.name}${entry.kind === "directory" ? " ›" : ""}`, "pfp-choice-row", () =>
          onOpen(entry),
        );
        row.setAttribute("data-files-entry", entry.name);
        row.setAttribute("data-files-entry-kind", entry.kind);
        list.append(row);
      }
      if (listing.next) {
        const moreBtn = btn(listing.more ? filesMessages.loading : filesMessages.more, "pfp-choice-row pfp-faded", () =>
          folders.more(folder),
        );
        moreBtn.disabled = listing.more;
        moreBtn.setAttribute("data-files-more", folder);
        list.append(moreBtn);
      }
      nodes.push(list);
    }

    replaceAll(root, ...nodes);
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
    let home = opts.home;
    let openedFile: string | undefined;
    let uploadTarget = currentFolder;
    let innerDispose: (() => void) | null = null;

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
      drawSpot();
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

    const goFolder = (folder: string) => {
      currentFolder = folder;
      opts.onNavigate?.(folder);
      drawSpot();
    };

    const handleOpen = (entry: FileEntry) => {
      if (entry.kind === "directory") {
        goFolder(entry.path);
      } else if (entry.kind === "file") {
        openedFile = entry.path;
        opts.onOpenFile?.(entry.path);
        drawSpot();
      } else {
        files.info(entry.path).then(
          (resolved) => (resolved.kind === "directory" ? goFolder(resolved.path) : opts.onOpenFile?.(resolved.path)),
          () => opts.onOpenFile?.(entry.path),
        );
      }
    };

    const drawSpot = () => {
      if (innerDispose) {
        innerDispose();
        innerDispose = null;
      }
      const pane = el("section", "pfp-pane");
      pane.setAttribute("data-files-path", currentFolder);

      const head = el("div", "pfp-head");
      const crumbs = renderCrumbs(currentFolder, home, goFolder);
      if (crumbs) head.append(crumbs);
      if (!opts.narrow) head.append(renderFolderMenu(currentFolder, currentFolder, pickInto, (f) => folders.reload(f)));

      const viewHost = el("div", "pfp-view-host");
      pane.append(head, viewHost);
      replaceAll(body, pane);

      if (opts.narrow) {
        innerDispose = renderFilesRows(viewHost, {
          folder: currentFolder,
          folders,
          uploads,
          onOpen: handleOpen,
          onUpload: pickInto,
        });
      } else {
        innerDispose = renderFilesTree(viewHost, {
          root: currentFolder,
          folders,
          uploads,
          expanded,
          current: openedFile,
          onExpandedChange: (next) => {
            expanded = next;
            drawSpot();
          },
          onOpen: handleOpen,
          onUpload: pickInto,
          onFilesDropped: startUpload,
        });
      }
    };

    if (!opts.path && !home) {
      files.home().then(
        (h) => {
          home = h;
          currentFolder = h;
          drawSpot();
        },
        () => drawSpot(),
      );
    } else {
      drawSpot();
    }

    return () => {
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
  let seq = 0;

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
      const closeBtn = btn("×", "pfp-btn pfp-btn-icon", onClose);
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
      const input = el("input", "pfp-input");
      input.type = "text";
      input.value = filter;
      input.setAttribute("placeholder", filesMessages.filter);
      input.setAttribute("aria-label", filesMessages.filter);
      input.setAttribute("data-files-filter", "");
      input.addEventListener("input", () => {
        filter = input.value;
        paintRowsOnly();
      });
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
      const useBtn = btn(`✓ ${filesMessages.useFolder(shortened(currentFolder, home))}`, "pfp-choice-row pfp-choice-use", () =>
        onPick(currentFolder),
      );
      useBtn.setAttribute("data-files-use", "");
      items.push(useBtn);
    }

    for (const row of visible) {
      const icon = row.kind === "directory" ? "▸" : row.kind === "symlink" ? "↗" : "·";
      const rowBtn = btn(`${icon} ${row.name}${row.kind === "directory" ? " ›" : ""}`, "pfp-choice-row", () => {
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
      rowBtn.setAttribute("data-files-entry", row.name);
      rowBtn.setAttribute("data-files-entry-kind", row.kind);
      items.push(rowBtn);
    }

    if (nextCursor) {
      const moreBtn = btn(loadingMore ? filesMessages.loading : filesMessages.more, "pfp-choice-row pfp-faded", () => {
        if (loadingMore || !nextCursor) return;
        const mySeq = seq;
        loadingMore = true;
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
            failedError = err;
            paint();
          },
        );
      });
      moreBtn.disabled = loadingMore;
      moreBtn.setAttribute("data-files-more", "");
      items.push(moreBtn);
    }

    if (rows.length === 0) {
      items.push(el("p", "pfp-note pfp-faded", pick === "folder" ? filesMessages.noFolders : filesMessages.empty));
    }

    replaceAll(rowsHost, ...items);
  };

  const loadFolder = (folder: string) => {
    const mySeq = ++seq;
    currentFolder = folder;
    filter = "";
    loading = true;
    failedError = null;
    loadingMore = false;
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
      home = h;
      if (!currentFolder) loadFolder(h);
      else paint();
    },
    () => {
      if (!currentFolder) loadFolder(".");
    },
  );

  if (currentFolder) {
    loadFolder(currentFolder);
  }

  return () => {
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
