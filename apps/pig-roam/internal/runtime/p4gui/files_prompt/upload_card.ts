// Port of apps/p4/plugins/files/upload-card.tsx & upload lifecycle state manager.

import { filesMessages } from "./messages.ts";
import { btn, el, errorTextOf, type FilesClient, formatSize, replaceAll, type UploadItem, type UploadState } from "./types.ts";

export interface UploadActions {
  readonly onReplace: (id: number) => void;
  readonly onRetry: (id: number) => void;
  readonly onCancel: (id: number) => void;
}

/** The cards of the uploads into `folder` in a list: one card an upload, its meter moved in place as it sends. */
export interface UploadCards {
  of(folder: string): HTMLElement[];
}

export function createUploadCards(uploads: UploadsManager): UploadCards {
  let cards = new Map<number, { readonly card: HTMLElement; readonly state: UploadState; sent: number }>();
  const actions: UploadActions = {
    onCancel: (id) => uploads.cancel(id),
    onReplace: (id) => uploads.replace(id),
    onRetry: (id) => uploads.retry(id),
  };
  return {
    of(folder) {
      const shown = new Map<number, { readonly card: HTMLElement; readonly state: UploadState; sent: number }>();
      for (const upload of uploads.items) {
        if (upload.folder !== folder) continue;
        const { id, size, state } = upload;
        let kept = cards.get(id);
        if (kept && kept.state.kind === "sending" && state.kind === "sending") {
          if (kept.sent !== state.sent) {
            kept.sent = state.sent;
            showSent(kept.card, state.sent, size);
          }
        } else if (kept?.state !== state) {
          kept = { card: renderUploadCard(upload, actions), state, sent: state.kind === "sending" ? state.sent : 0 };
        }
        shown.set(id, kept!);
      }
      cards = shown;
      return [...shown.values()].map((kept) => kept.card);
    },
  };
}

function showSent(card: HTMLElement, sent: number, size: number): void {
  const at = Math.min(sent, size);
  const desc = card.querySelector<HTMLElement>(".pfp-file-desc");
  if (desc) desc.textContent = filesMessages.sentOf(formatSize(at), formatSize(size));
  const meter = card.querySelector<HTMLProgressElement>(".pfp-upload-progress");
  if (!meter) return;
  meter.setAttribute("value", String(at));
  meter.value = at;
}

export function renderUploadCard(upload: UploadItem, actions: UploadActions): HTMLElement {
  const { id, name, size, state } = upload;
  const sent = state.kind === "sending" ? Math.min(state.sent, size) : 0;

  const card = el("div", "pfp-file-card pfp-upload-card");
  card.setAttribute("data-files-upload-row", name);
  card.setAttribute("data-files-upload-state", state.kind);

  const icon = el("span", "pfp-file-icon", "↑");
  icon.setAttribute("aria-hidden", "true");

  const meta = el("div", "pfp-file-meta");
  const title = el("span", "pfp-file-title", name);
  const descText =
    state.kind === "failed"
      ? state.error
      : state.kind === "asking"
        ? filesMessages.replaceShort
        : state.kind === "sending"
          ? filesMessages.sentOf(formatSize(sent), formatSize(size))
          : formatSize(size);
  const desc = el("span", state.kind === "failed" ? "pfp-file-desc pfp-error" : "pfp-file-desc", descText);
  if (state.kind === "failed") desc.setAttribute("role", "alert");
  meta.append(title, desc);

  const btns = el("div", "pfp-file-actions");
  if (state.kind === "asking") {
    const rep = btn(filesMessages.replaceYes, "pfp-btn pfp-btn-secondary", () => actions.onReplace(id));
    rep.setAttribute("data-files-replace", "");
    btns.appendChild(rep);
  }
  if (state.kind === "failed") {
    const ret = btn("↻", "pfp-btn pfp-btn-icon", () => actions.onRetry(id));
    ret.setAttribute("aria-label", filesMessages.retryUpload(name));
    ret.setAttribute("data-files-retry", "");
    btns.appendChild(ret);
  }
  const cancel = btn("×", "pfp-btn pfp-btn-icon", () => actions.onCancel(id));
  cancel.setAttribute("aria-label", state.kind === "failed" ? filesMessages.dismissUpload(name) : filesMessages.cancelUpload(name));
  cancel.setAttribute("data-files-cancel", "");
  btns.appendChild(cancel);

  const head = el("div", "pfp-file-card-head");
  head.append(icon, meta, btns);

  const parts: Node[] = [head];
  if (state.kind === "sending") {
    const meter = el("progress", "pfp-upload-progress");
    meter.setAttribute("aria-label", filesMessages.uploadProgress(name));
    meter.setAttribute("max", String(Math.max(size, 1)));
    meter.setAttribute("value", String(sent));
    meter.max = Math.max(size, 1);
    meter.value = sent;
    parts.push(meter);
  }

  replaceAll(card, ...parts);
  return card;
}

export interface UploadsManager {
  readonly items: readonly UploadItem[];
  start(files: readonly File[], folder: string, existingNames?: ReadonlySet<string>): void;
  replace(id: number): void;
  retry(id: number): void;
  cancel(id: number): void;
  subscribe(fn: () => void): () => void;
}

export function createUploadsManager(
  client: FilesClient,
  onLanded?: (folder: string) => void,
): UploadsManager {
  let nextId = 1;
  const list: UploadItem[] = [];
  const fileMap = new Map<number, File>();
  const controllers = new Map<number, AbortController>();
  const listeners = new Set<() => void>();

  const emit = () => {
    for (const fn of [...listeners]) fn();
  };

  const setState = (id: number, state: UploadState) => {
    const idx = list.findIndex((item) => item.id === id);
    if (idx < 0) return;
    list[idx] = { ...list[idx], state };
    emit();
  };

  const send = (id: number) => {
    const item = list.find((u) => u.id === id);
    const file = fileMap.get(id);
    if (!item || !file) return;
    if (!client.upload) {
      setState(id, { kind: "failed", error: filesMessages.uploadRefused });
      return;
    }
    const controller = new AbortController();
    controllers.set(id, controller);
    setState(id, { kind: "sending", sent: 0 });
    client
      .upload(
        file,
        item.folder,
        (sent) => {
          if (!controller.signal.aborted) setState(id, { kind: "sending", sent });
        },
        controller.signal,
      )
      .then(
        () => {
          controllers.delete(id);
          if (controller.signal.aborted) return;
          const idx = list.findIndex((u) => u.id === id);
          if (idx >= 0) list.splice(idx, 1);
          fileMap.delete(id);
          emit();
          onLanded?.(item.folder);
        },
        (err) => {
          controllers.delete(id);
          if (controller.signal.aborted) return;
          setState(id, { kind: "failed", error: errorTextOf(err) || filesMessages.uploadFailed });
        },
      );
  };

  return {
    get items() {
      return list;
    },
    start(files, folder, existingNames) {
      for (const file of files) {
        const id = nextId++;
        const exists = existingNames?.has(file.name) ?? false;
        list.push({
          id,
          name: file.name,
          folder,
          size: file.size || 0,
          state: exists ? { kind: "asking" } : { kind: "queued" },
        });
        fileMap.set(id, file);
        if (!exists) send(id);
      }
      emit();
    },
    replace(id) {
      send(id);
    },
    retry(id) {
      send(id);
    },
    cancel(id) {
      const controller = controllers.get(id);
      if (controller) {
        controller.abort();
        controllers.delete(id);
      }
      const idx = list.findIndex((u) => u.id === id);
      if (idx >= 0) list.splice(idx, 1);
      fileMap.delete(id);
      emit();
    },
    subscribe(fn) {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
  };
}
