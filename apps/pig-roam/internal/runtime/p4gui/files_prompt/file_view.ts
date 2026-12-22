// Ports of apps/p4/plugins/files/{file-view,file-preview,file-pane}.tsx

import { renderHeldPart, renderSpot } from "./answer.ts";
import { filesMessages } from "./messages.ts";
import {
  baseNameOf,
  btn,
  el,
  errorTextOf,
  type FileEntry,
  type FilePlace,
  type FilesClient,
  formatSize,
  type HeldFiles,
  isSafeMediaOrLinkUrl,
  replaceAll,
  type ViewedFile,
  type ViewerStatus,
} from "./types.ts";
import { createViewerRegistry, type ViewerRegistry } from "./viewers.ts";

export function viewedFileOf(files: FilesClient, entry: FileEntry): ViewedFile {
  return {
    name: entry.name,
    path: entry.path,
    size: entry.size,
    async text(signal) {
      const res = await files.read(entry.path, signal);
      return res.kind === "text" ? res.text : undefined;
    },
    url(lasts, signal) {
      return files.downloadUrl(entry.path, lasts, signal);
    },
    page(signal) {
      return files.page(entry.path, signal);
    },
    blob: files.blob ? (signal) => files.blob!(entry.path, signal) : undefined,
  };
}

export interface FileViewOptions {
  readonly files: FilesClient;
  readonly entry: FileEntry;
  readonly place: FilePlace;
  readonly registry?: ViewerRegistry;
  readonly initialViewer?: string;
  readonly onDownloadUrl?: (url: string) => void;
}

export function renderFileView(container: HTMLElement, opts: FileViewOptions): () => void {
  const { files, entry, place } = opts;
  const registry = opts.registry ?? createViewerRegistry();
  const viewers = registry.forFile(entry.name);
  const viewed = viewedFileOf(files, entry);

  let chosen = viewers.find((v) => v.viewer === opts.initialViewer)?.viewer ?? viewers[0].viewer;
  let expanded = place === "pane";
  let download: AbortController | null = null;
  let viewerDispose: (() => void) | null = null;

  const root = el("div", "pfp-file");
  root.setAttribute("data-files-file", entry.path);
  root.setAttribute("data-files-place", place);

  const card = el("div", "pfp-file-card");
  const head = el("div", "pfp-file-card-head");
  const icon = el("span", "pfp-file-icon", "📄");
  icon.setAttribute("aria-hidden", "true");

  const meta = el("div", "pfp-file-meta");
  meta.append(el("span", "pfp-file-title", entry.name), el("span", "pfp-file-desc", formatSize(entry.size)));

  const actions = el("div", "pfp-file-actions");
  const media = el("div", expanded ? "pfp-file-media pfp-file-media-expanded" : "pfp-file-media");
  const statusBar = el("div", "pfp-file-status");
  const errLine = el("p", "pfp-error");
  errLine.setAttribute("role", "alert");

  const dl = btn(filesMessages.download, "pfp-btn pfp-btn-secondary", async () => {
    if (download) return;
    download = new AbortController();
    const { signal } = download;
    dl.disabled = true;
    errLine.hidden = true;
    try {
      if (files.blob && !opts.onDownloadUrl) {
        const blob = await files.blob(entry.path, signal);
        if (signal.aborted) return;
        const url = URL.createObjectURL(blob);
        try {
          const link = el("a");
          link.href = url;
          link.download = entry.name;
          document.body.append(link);
          link.click();
          link.remove();
        } finally {
          setTimeout(() => URL.revokeObjectURL(url), 2000);
        }
      } else {
        const url = await files.downloadUrl(entry.path, "once", signal);
        if (signal.aborted) return;
        if (!isSafeMediaOrLinkUrl(url, false)) throw new Error(filesMessages.loadFailed);
        if (opts.onDownloadUrl) opts.onDownloadUrl(url);
        else window.location.assign(url);
      }
    } catch (err) {
      if (signal.aborted) return;
      errLine.textContent = errorTextOf(err);
      errLine.hidden = false;
    } finally {
      download = null;
      dl.disabled = false;
    }
  });
  dl.setAttribute("aria-label", filesMessages.downloadFile(entry.name));
  dl.setAttribute("data-files-download", "");

  const syncHeader = () => {
    const parts: Node[] = [];
    if (viewers.length >= 2) {
      const seg = el("div", "pfp-segmented");
      seg.setAttribute("role", "tablist");
      seg.setAttribute("aria-label", filesMessages.viewers);
      for (const each of viewers) {
        const active = each.viewer === chosen;
        const tab = btn(each.title, active ? "pfp-seg-btn pfp-seg-active" : "pfp-seg-btn", () => {
          if (chosen === each.viewer) return;
          chosen = each.viewer;
          syncHeader();
          mountViewer();
        });
        tab.setAttribute("role", "tab");
        tab.setAttribute("aria-selected", active ? "true" : "false");
        tab.setAttribute("data-files-viewer", each.viewer);
        parts.push(tab);
      }
      seg.append(...parts);
      parts.length = 0;
      parts.push(seg);
    }

    parts.push(dl);

    if (place === "inline") {
      const toggle = btn(expanded ? filesMessages.showLess : filesMessages.showMore, "pfp-btn pfp-btn-ghost", () => {
        expanded = !expanded;
        media.className = expanded ? "pfp-file-media pfp-file-media-expanded" : "pfp-file-media";
        toggle.textContent = expanded ? filesMessages.showLess : filesMessages.showMore;
        toggle.setAttribute("data-files-expand", String(expanded));
      });
      toggle.setAttribute("data-files-expand", expanded ? "true" : "false");
      parts.push(toggle);
    }

    replaceAll(actions, ...parts);
  };

  const applyStatus = (next: ViewerStatus) => {
    card.setAttribute(
      "data-files-status",
      next.kind === "shown" ? "loaded" : next.kind === "failed" ? "error" : "loading",
    );
    if (next.kind === "loading") {
      replaceAll(statusBar, el("span", "pfp-faded", filesMessages.loading));
    } else if (next.kind === "failed") {
      const p = el("p", "pfp-error", next.text);
      p.setAttribute("role", "alert");
      replaceAll(statusBar, p);
      replaceAll(media);
    } else {
      replaceAll(statusBar);
    }
  };

  const mountViewer = () => {
    if (viewerDispose) {
      viewerDispose();
      viewerDispose = null;
    }
    const viewer = viewers.find((v) => v.viewer === chosen) ?? viewers[0];
    media.setAttribute("data-files-shown", viewer.viewer);
    replaceAll(media);
    applyStatus({ kind: "loading" });
    viewerDispose = viewer.render(media, viewed, place, applyStatus);
  };

  errLine.hidden = true;
  head.append(icon, meta, actions);
  card.append(head, statusBar, media);
  root.append(card, errLine);
  replaceAll(container, root);

  syncHeader();
  mountViewer();

  return () => {
    if (viewerDispose) {
      viewerDispose();
      viewerDispose = null;
    }
    download?.abort();
  };
}

export function renderFilePreview(
  container: HTMLElement,
  opts: {
    readonly files: FilesClient;
    readonly path: string;
    readonly registry?: ViewerRegistry;
  },
): () => void {
  const registry = opts.registry ?? createViewerRegistry();
  const name = baseNameOf(opts.path);
  if (registry.listed(name).length === 0) {
    replaceAll(container);
    return () => {};
  }
  return renderSpot(container, opts.files, opts.path, (entry, target) => {
    if (entry.kind === "directory") {
      replaceAll(target);
      return () => {};
    }
    return renderFileView(target, {
      files: opts.files,
      entry,
      place: "inline",
      registry,
    });
  });
}

export interface FilePaneOptions {
  readonly held: HeldFiles;
  readonly path?: string;
  readonly registry?: ViewerRegistry;
  readonly onOpenFolder?: (folderPath: string) => void;
  readonly onDownloadUrl?: (url: string) => void;
}

export function renderFilePane(container: HTMLElement, opts: FilePaneOptions): () => void {
  if (!opts.path) {
    const empty = el("p", "pfp-faded", filesMessages.noFile);
    empty.setAttribute("data-files-no-file", "");
    replaceAll(container, empty);
    return () => {};
  }
  const section = el("section", "pfp-pane");
  section.setAttribute("data-files-pane-file", opts.path);
  replaceAll(container, section);

  return renderHeldPart(section, opts.held, (files, target) =>
    renderSpot(target, files, opts.path!, (entry, spotTarget) => {
      if (entry.kind === "directory") {
        const note = el("div", "pfp-folder-note");
        note.setAttribute("data-files-folder-spot", "");
        note.append(el("p", "pfp-faded", filesMessages.isFolder));
        if (opts.onOpenFolder) {
          const openBtn = btn(filesMessages.openFolder, "pfp-btn pfp-btn-secondary", () =>
            opts.onOpenFolder!(entry.path),
          );
          openBtn.setAttribute("data-files-show-folder", "");
          note.append(openBtn);
        }
        replaceAll(spotTarget, note);
        return () => {};
      }
      return renderFileView(spotTarget, {
        files,
        entry,
        place: "pane",
        registry: opts.registry,
        onDownloadUrl: opts.onDownloadUrl,
      });
    }),
  );
}
