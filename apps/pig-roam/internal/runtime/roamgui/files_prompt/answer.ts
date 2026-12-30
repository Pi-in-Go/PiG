// Port of apps/p4/plugins/files/answer.tsx
// Manages async call answers with AbortController cancellation so stale results never overwrite newer calls.

import { filesMessages } from "./messages.ts";
import { type Answer, el, errorTextOf, type FileEntry, type FilesClient, type HeldFiles, replaceAll } from "./types.ts";

export const LOADING_ANSWER: Answer<never> = { kind: "loading" };

export interface AnswerRunner<T> {
  start(call: (signal: AbortSignal) => Promise<T>, onUpdate: (answer: Answer<T>) => void): () => void;
  cancel(): void;
}

export function createAnswerRunner<T>(): AnswerRunner<T> {
  let activeController: AbortController | null = null;
  let seq = 0;

  return {
    start(call, onUpdate) {
      if (activeController) activeController.abort();
      const controller = new AbortController();
      activeController = controller;
      const mySeq = ++seq;
      onUpdate({ kind: "loading" });

      let p: Promise<T>;
      try {
        p = Promise.resolve(call(controller.signal));
      } catch (err) {
        p = Promise.reject(err);
      }
      p.then(
        (value) => {
          if (controller.signal.aborted || mySeq !== seq) return;
          onUpdate({ kind: "done", value });
        },
        (error: unknown) => {
          if (controller.signal.aborted || mySeq !== seq) return;
          onUpdate({ kind: "failed", error });
        },
      );

      return () => {
        if (mySeq === seq) {
          controller.abort();
          activeController = null;
        }
      };
    },
    cancel() {
      seq++;
      if (activeController) {
        activeController.abort();
        activeController = null;
      }
    },
  };
}

export function renderAnswered<T>(
  container: HTMLElement,
  answer: Answer<T>,
  renderDone: (value: T, target: HTMLElement) => void | (() => void),
): () => void {
  if (answer.kind === "loading") {
    const node = el("p", "pfp-faded", filesMessages.loading);
    node.setAttribute("data-files-loading", "");
    replaceAll(container, node);
    return () => {};
  }
  if (answer.kind === "failed") {
    const node = el("p", "pfp-error", errorTextOf(answer.error));
    node.setAttribute("data-files-failed", "");
    node.setAttribute("role", "alert");
    replaceAll(container, node);
    return () => {};
  }
  replaceAll(container);
  const cleanup = renderDone(answer.value, container);
  return typeof cleanup === "function" ? cleanup : () => {};
}

export function renderSpot(
  container: HTMLElement,
  files: FilesClient,
  path: string,
  renderEntry: (entry: FileEntry, target: HTMLElement) => void | (() => void),
): () => void {
  const runner = createAnswerRunner<FileEntry>();
  let innerDispose: (() => void) | null = null;

  const stop = runner.start(
    (signal) => files.info(path, signal),
    (answer) => {
      if (innerDispose) {
        innerDispose();
        innerDispose = null;
      }
      innerDispose = renderAnswered(container, answer, renderEntry);
    },
  );

  return () => {
    stop();
    if (innerDispose) {
      innerDispose();
      innerDispose = null;
    }
  };
}

export function renderHeldPart(
  container: HTMLElement,
  held: HeldFiles,
  renderReady: (files: FilesClient, target: HTMLElement) => void | (() => void),
): () => void {
  if (held.kind === "loading") {
    const node = el("p", "pfp-faded", filesMessages.loading);
    node.setAttribute("data-files-loading", "");
    replaceAll(container, node);
    return () => {};
  }
  if (held.kind === "refused") {
    const node = el("p", "pfp-error", errorTextOf(held.error));
    node.setAttribute("data-files-refused", "");
    node.setAttribute("role", "alert");
    replaceAll(container, node);
    return () => {};
  }
  replaceAll(container);
  const cleanup = renderReady(held.files, container);
  return typeof cleanup === "function" ? cleanup : () => {};
}
