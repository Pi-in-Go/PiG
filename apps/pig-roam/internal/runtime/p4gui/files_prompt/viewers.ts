// Ports of apps/p4/plugins/files/{text-viewer,media-viewer,pdf-viewer,page-viewer}.tsx
// plus viewer registry selection logic (viewer-pick.ts) and image viewer support.

import { createAnswerRunner } from "./answer.ts";
import { colorCode } from "./code_colors.ts";
import { parseMarkdownBlocks } from "./markdown_blocks.ts";
import { copyFormulasAsTex } from "./markdown_math.ts";
import { drawMarkdown } from "./markdown_nodes.ts";
import { filesMessages } from "./messages.ts";
import {
  AUDIO_EXTENSIONS,
  el,
  errorTextOf,
  extensionOf,
  type PagePart,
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
        colorCode(pre, ans.value, { file: file.name });
        const numbered = el("div", "pfp-numbered");
        let count = 1;
        for (let at = ans.value.indexOf("\n"); at !== -1; at = ans.value.indexOf("\n", at + 1)) count++;
        const gutter = el("pre", "pfp-gutter", Array.from({ length: count }, (_, at) => at + 1).join("\n"));
        gutter.setAttribute("aria-hidden", "true");
        numbered.append(gutter, pre);
        replaceAll(container, numbered);
        onStatus({ kind: "shown" });
      },
    );
  },
};

/** A link of a rendered file: only web and mail addresses are one, as upstream's. */
function fileLink(href: string, children: readonly Node[]): Node {
  const web = /^(?:https?:\/\/|mailto:)/i.test(href) && !/[\u0000-\u001f\u007f\\]/.test(href);
  const node = el(web ? "a" : "span");
  node.append(...children);
  if (web) {
    node.setAttribute("href", href);
    node.setAttribute("target", "_blank");
    node.setAttribute("rel", "noopener noreferrer");
  }
  return node;
}

export const MARKDOWN_VIEWER: FileViewerSpec = {
  viewer: "pi.files.markdown",
  title: filesMessages.viewerMarkdown,
  extensions: ["md", "markdown", "mdown", "mkd"],
  holds: "text",
  render(container, file, _place, onStatus) {
    return createAnswerRunner<string | undefined>().start(
      (signal) => file.text(signal),
      (ans) => {
        if (ans.kind === "loading") return onStatus({ kind: "loading" });
        if (ans.kind === "failed") return onStatus({ kind: "failed", text: errorTextOf(ans.error) || filesMessages.loadFailed });
        if (ans.value === undefined) return onStatus({ kind: "failed", text: filesMessages.tooLarge });
        const page = el("div", "pfp-markdown roam-prose");
        page.setAttribute("data-files-markdown", "");
        page.addEventListener("copy", copyFormulasAsTex);
        page.append(...drawMarkdown(parseMarkdownBlocks(ans.value), { link: fileLink, copy: { label: filesMessages.copyCode, done: filesMessages.copiedCode } }));
        replaceAll(container, page);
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
  let media: HTMLMediaElement | undefined;
  let objectUrl: string | undefined;
  const fail = () => onStatus({ kind: "failed", text: filesMessages.mediaFailed });
  // Keep native ranged playback when possible. A media element can't send
  // the shell's authorization header, so retry a rejected source via the API.
  const retry = () => {
    if (!file.blob || !media || media.error?.code === 3) {
      fail();
      return;
    }
    media.removeEventListener("error", retry);
    const loader = createAnswerRunner<Blob>();
    stop = loader.start(
      (signal) => file.blob!(signal),
      (ans) => {
        if (ans.kind === "loading") onStatus({ kind: "loading" });
        else if (ans.kind === "failed") fail();
        else if (media) {
          objectUrl = URL.createObjectURL(ans.value);
          media.addEventListener("error", fail);
          media.setAttribute("src", objectUrl);
          onStatus({ kind: "shown" });
        }
      },
    );
  };
  let stop = runner.start(
    (signal) => file.url("day", signal),
    (ans) => {
      if (ans.kind === "loading") {
        onStatus({ kind: "loading" });
        return;
      }
      if (ans.kind === "failed" || !isSafeMediaOrLinkUrl(ans.value, true)) {
        fail();
        return;
      }
      media = el(kind, kind === "audio" ? "pfp-audio" : "pfp-video");
      media.setAttribute("aria-label", file.name);
      media.setAttribute("controls", "");
      media.setAttribute("preload", "metadata");
      media.setAttribute(kind === "audio" ? "data-files-audio" : "data-files-video", "");
      if (kind === "video") media.setAttribute("playsinline", "");
      media.addEventListener("error", retry);
      media.setAttribute("src", ans.value);
      replaceAll(container, media);
      onStatus({ kind: "shown" });
    },
  );
  return () => {
    stop();
    if (media) {
      media.removeEventListener("error", retry);
      media.removeEventListener("error", fail);
      media.pause?.();
      media.removeAttribute("src");
      media.load?.();
      media = undefined;
    }
    if (objectUrl) URL.revokeObjectURL(objectUrl);
  };
}

export const PDF_VIEWER: FileViewerSpec = {
  viewer: "pi.files.pdf",
  title: filesMessages.viewerPdf,
  extensions: PDF_EXTENSIONS,
  holds: "bytes",
  render(container, file, _place, onStatus) {
    if (typeof navigator === "undefined" || !navigator.pdfViewerEnabled) {
      onStatus({ kind: "failed", text: filesMessages.noPdfViewer });
      return () => {};
    }
    let objectUrl: string | undefined;
    const stop = createAnswerRunner<Blob>().start(
      async (signal) => {
        const blob = await file.blob?.(signal);
        if (!blob || await blob.slice(0, 5).text() !== "%PDF-") throw new Error(filesMessages.loadFailed);
        return blob.slice(0, blob.size, "application/pdf");
      },
      (ans) => {
        if (ans.kind === "loading") {
          onStatus({ kind: "loading" });
        } else if (ans.kind === "failed") {
          onStatus({ kind: "failed", text: errorTextOf(ans.error) });
        } else {
          // The shell blocks frames. The browser viewer opens only on a press.
          objectUrl = URL.createObjectURL(ans.value);
          const link = el("a", "pfp-pdf-link", `Open ${file.name} in a new tab`);
          link.setAttribute("data-files-pdf", "");
          link.setAttribute("target", "_blank");
          link.setAttribute("rel", "noopener noreferrer");
          link.href = objectUrl;
          replaceAll(container, link);
          onStatus({ kind: "shown" });
        }
      },
    );
    return () => {
      stop();
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    };
  },
};

const pageTags: Record<string, true> = {
  h1: true, h2: true, h3: true, h4: true, h5: true, h6: true, p: true, div: true, br: true, hr: true,
  blockquote: true, pre: true, code: true, strong: true, em: true, b: true, i: true, s: true,
  sup: true, sub: true, ol: true, ul: true, li: true, dl: true, dt: true, dd: true,
  table: true, caption: true, thead: true, tbody: true, tfoot: true, tr: true, td: true, th: true,
};

function appendPage(parent: HTMLElement, part: PagePart): void {
  for (const child of part.children ?? []) {
    if (typeof child.text === "string") {
      parent.append(child.text);
    } else if (typeof child.tag === "string" && Object.hasOwn(pageTags, child.tag)) {
      const node = document.createElement(child.tag);
      appendPage(node, child);
      parent.append(node);
    }
  }
}

export const PAGE_VIEWER: FileViewerSpec = {
  viewer: "pi.files.page",
  title: filesMessages.viewerPage,
  extensions: PAGE_EXTENSIONS,
  holds: "text",
  render(container, file, _place, onStatus) {
    return createAnswerRunner<HTMLElement>().start(
      async (signal) => {
        const page = await file.page(signal);
        signal.throwIfAborted();
        const article = el("article", "pfp-page");
        article.setAttribute("aria-label", file.name);
        article.setAttribute("data-files-page", "");
        appendPage(article, page);
        if (!article.childNodes.length) throw new Error(filesMessages.loadFailed);
        return article;
      },
      (ans) => {
        if (ans.kind === "loading") onStatus({ kind: "loading" });
        else if (ans.kind === "failed") onStatus({ kind: "failed", text: errorTextOf(ans.error) });
        else {
          replaceAll(container, ans.value);
          onStatus({ kind: "shown" });
        }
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
  MARKDOWN_VIEWER,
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
