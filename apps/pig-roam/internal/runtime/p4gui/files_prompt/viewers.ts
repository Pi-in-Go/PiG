// Ports of apps/p4/plugins/files/{text-viewer,media-viewer,pdf-viewer,page-viewer}.tsx
// plus viewer registry selection logic (viewer-pick.ts) and image viewer support.

import { createAnswerRunner } from "./answer.ts";
import { filesMessages } from "./messages.ts";
import {
  AUDIO_EXTENSIONS,
  el,
  errorTextOf,
  extensionOf,
  type FilePlace,
  type FileViewerSpec,
  IMAGE_EXTENSIONS,
  isSafeMediaOrLinkUrl,
  PAGE_EXTENSIONS,
  PDF_EXTENSIONS,
  replaceAll,
  VIDEO_EXTENSIONS,
  type ViewedFile,
  type ViewerStatus,
} from "./types.ts";

export const TEXT_VIEWER: FileViewerSpec = {
  viewer: "pi.files.text",
  title: filesMessages.viewerText,
  extensions: [],
  holds: "text",
  render(container, file, _place, onStatus) {
    const runner = createAnswerRunner<string | undefined>();
    return runner.start(
      (signal) => file.text(signal),
      (ans) => {
        if (ans.kind === "loading") {
          onStatus({ kind: "loading" });
          return;
        }
        if (ans.kind === "failed") {
          onStatus({ kind: "failed", text: errorTextOf(ans.error) || filesMessages.loadFailed });
          return;
        }
        if (ans.value === undefined) {
          onStatus({ kind: "failed", text: filesMessages.tooLarge });
          return;
        }
        const pre = el("pre", "pfp-text-view", ans.value);
        pre.setAttribute("data-files-text", "");
        replaceAll(container, pre);
        onStatus({ kind: "shown" });
      },
    );
  },
};

export const PICTURE_VIEWER: FileViewerSpec = {
  viewer: "pi.files.picture",
  title: filesMessages.viewerPicture,
  extensions: IMAGE_EXTENSIONS,
  holds: "bytes",
  render(container, file, _place, onStatus) {
    const runner = createAnswerRunner<string>();
    return runner.start(
      (signal) => file.url("once", signal),
      (ans) => {
        if (ans.kind === "loading") {
          onStatus({ kind: "loading" });
          return;
        }
        if (ans.kind === "failed" || !isSafeMediaOrLinkUrl(ans.value, true)) {
          onStatus({ kind: "failed", text: filesMessages.imageFailed });
          return;
        }
        const img = el("img", "pfp-picture-view");
        img.setAttribute("alt", file.name);
        img.setAttribute("data-files-picture", "");
        img.setAttribute("src", ans.value);
        img.addEventListener("load", () => onStatus({ kind: "shown" }));
        img.addEventListener("error", () => onStatus({ kind: "failed", text: filesMessages.imageFailed }));
        replaceAll(container, img);
        onStatus({ kind: "shown" });
      },
    );
  },
};

export const SOUND_VIEWER: FileViewerSpec = {
  viewer: "pi.files.sound",
  title: filesMessages.viewerSound,
  extensions: AUDIO_EXTENSIONS,
  holds: "bytes",
  render(container, file, _place, onStatus) {
    return renderMediaElement("audio", container, file, onStatus);
  },
};

export const VIDEO_VIEWER: FileViewerSpec = {
  viewer: "pi.files.video",
  title: filesMessages.viewerVideo,
  extensions: VIDEO_EXTENSIONS,
  holds: "bytes",
  render(container, file, _place, onStatus) {
    return renderMediaElement("video", container, file, onStatus);
  },
};

function renderMediaElement(
  kind: "audio" | "video",
  container: HTMLElement,
  file: ViewedFile,
  onStatus: (status: ViewerStatus) => void,
): () => void {
  const runner = createAnswerRunner<string>();
  return runner.start(
    (signal) => file.url("day", signal),
    (ans) => {
      if (ans.kind === "loading") {
        onStatus({ kind: "loading" });
        return;
      }
      if (ans.kind === "failed" || !isSafeMediaOrLinkUrl(ans.value, true)) {
        onStatus({ kind: "failed", text: filesMessages.mediaFailed });
        return;
      }
      const media = el(kind, kind === "audio" ? "pfp-audio" : "pfp-video");
      media.setAttribute("aria-label", file.name);
      media.setAttribute("controls", "");
      media.setAttribute("preload", "metadata");
      media.setAttribute(kind === "audio" ? "data-files-audio" : "data-files-video", "");
      if (kind === "video") media.setAttribute("playsinline", "");
      media.setAttribute("src", ans.value);
      media.addEventListener("error", () => onStatus({ kind: "failed", text: filesMessages.mediaFailed }));
      replaceAll(container, media);
      onStatus({ kind: "shown" });
    },
  );
}

export const PDF_VIEWER: FileViewerSpec = {
  viewer: "pi.files.pdf",
  title: filesMessages.viewerPdf,
  extensions: PDF_EXTENSIONS,
  holds: "bytes",
  render(container, file, place: FilePlace, onStatus) {
    const viewable = typeof navigator === "undefined" ? true : navigator.pdfViewerEnabled !== false;
    if (!viewable) {
      onStatus({ kind: "failed", text: filesMessages.noPdfViewer });
      return () => {};
    }

    let objectUrl: string | null = null;
    const runner = createAnswerRunner<string | null>();
    const stop = runner.start(
      async (signal) => {
        if (file.bytes) {
          const buf = await file.bytes(signal);
          if (!buf) return null;
          if (typeof URL !== "undefined" && typeof URL.createObjectURL === "function") {
            const url = URL.createObjectURL(new Blob([buf], { type: "application/pdf" }));
            objectUrl = url;
            return url;
          }
          return null;
        }
        const rawUrl = await file.url("once", signal);
        if (!isSafeMediaOrLinkUrl(rawUrl, true)) return null;
        if (typeof fetch === "function" && typeof URL !== "undefined" && typeof URL.createObjectURL === "function") {
          try {
            const resp = await fetch(rawUrl, { signal });
            if (!resp.ok) return null;
            const buf = await resp.arrayBuffer();
            const url = URL.createObjectURL(new Blob([buf], { type: "application/pdf" }));
            objectUrl = url;
            return url;
          } catch (err) {
            if (signal.aborted) throw err;
            return rawUrl;
          }
        }
        return rawUrl;
      },
      (ans) => {
        if (ans.kind === "loading") {
          onStatus({ kind: "loading" });
          return;
        }
        if (ans.kind === "failed" || ans.value === null || !isSafeMediaOrLinkUrl(ans.value, true)) {
          onStatus({ kind: "failed", text: filesMessages.loadFailed });
          return;
        }
        const frame = el("iframe", place === "pane" ? "pfp-frame pfp-frame-tall" : "pfp-frame");
        frame.setAttribute("data-files-pdf", "");
        frame.setAttribute("title", file.name);
        frame.setAttribute("src", ans.value);
        frame.addEventListener("load", () => onStatus({ kind: "shown" }));
        replaceAll(container, frame);
        onStatus({ kind: "shown" });
      },
    );

    return () => {
      stop();
      if (objectUrl && typeof URL !== "undefined" && typeof URL.revokeObjectURL === "function") {
        URL.revokeObjectURL(objectUrl);
        objectUrl = null;
      }
    };
  },
};

export const PAGE_VIEWER: FileViewerSpec = {
  viewer: "pi.files.page",
  title: filesMessages.viewerPage,
  extensions: PAGE_EXTENSIONS,
  holds: "text",
  render(container, file, place: FilePlace, onStatus) {
    const runner = createAnswerRunner<string>();
    return runner.start(
      (signal) => file.page(signal),
      (ans) => {
        if (ans.kind === "loading") {
          onStatus({ kind: "loading" });
          return;
        }
        if (ans.kind === "failed" || !isSafeMediaOrLinkUrl(ans.value, false)) {
          onStatus({ kind: "failed", text: filesMessages.loadFailed });
          return;
        }
        const frame = el("iframe", place === "pane" ? "pfp-frame pfp-frame-tall" : "pfp-frame");
        frame.setAttribute("data-files-page", "");
        frame.setAttribute("referrerpolicy", "no-referrer");
        frame.setAttribute("sandbox", "");
        frame.setAttribute("title", file.name);
        frame.setAttribute("src", ans.value);
        frame.addEventListener("load", () => onStatus({ kind: "shown" }));
        replaceAll(container, frame);
        onStatus({ kind: "shown" });
      },
    );
  },
};

export const BUILTIN_VIEWERS: readonly FileViewerSpec[] = [
  PICTURE_VIEWER,
  SOUND_VIEWER,
  VIDEO_VIEWER,
  PDF_VIEWER,
  PAGE_VIEWER,
];

export interface ViewerRegistry {
  register(spec: FileViewerSpec): () => void;
  all(): readonly FileViewerSpec[];
  listed(name: string): readonly FileViewerSpec[];
  forFile(name: string): readonly FileViewerSpec[];
}

export function createViewerRegistry(initial: readonly FileViewerSpec[] = BUILTIN_VIEWERS): ViewerRegistry {
  const byId = new Map<string, FileViewerSpec>();
  for (const spec of initial) {
    if (!byId.has(spec.viewer)) byId.set(spec.viewer, spec);
  }
  return {
    register(spec) {
      if (!byId.has(spec.viewer)) byId.set(spec.viewer, spec);
      return () => {
        if (byId.get(spec.viewer) === spec) byId.delete(spec.viewer);
      };
    },
    all() {
      return [...byId.values()];
    },
    listed(name) {
      const ext = extensionOf(name);
      if (!ext) return [];
      const out: FileViewerSpec[] = [];
      for (const spec of byId.values()) {
        if (spec.extensions.includes(ext)) out.push(spec);
      }
      return out;
    },
    forFile(name) {
      const listed = this.listed(name);
      return listed.some((v) => v.holds === "bytes") ? listed : [...listed, TEXT_VIEWER];
    },
  };
}
