// Port of apps/p4/plugins/files/attach.tsx
// Uploads a file attached in the composer and returns a file mention descriptor.

import { filesMessages } from "./messages.ts";
import { errorTextOf, type FileSubject, type FilesClient } from "./types.ts";

export class AttachSendError extends Error {
  readonly status: number;
  constructor(status: number, message?: string) {
    super(message ?? `HTTP ${status}`);
    this.status = status;
  }
}

export type AttachResult =
  | {
      readonly kind: "landed";
      readonly mention: {
        readonly kind: "mention";
        readonly type: "file";
        readonly subject: FileSubject;
        readonly label: string;
      };
    }
  | {
      readonly kind: "failed";
      readonly why: string;
    };

export function whyAttachFailed(error: unknown, fileName?: string): string {
  if (error instanceof AttachSendError) {
    if (fileName) {
      if (error.status === 0) return filesMessages.attachLostFile(fileName);
      if (error.status === 403) return filesMessages.attachDeniedFile(fileName);
      return filesMessages.attachAnsweredFile(fileName, error.status);
    }
    if (error.status === 0) return filesMessages.attachLost;
    if (error.status === 403) return filesMessages.attachRefused;
    return filesMessages.attachAnswered(error.status);
  }
  return errorTextOf(error);
}

export interface ComposerAttacher {
  upload(file: File, onProgress: (sent: number, total: number) => void, signal?: AbortSignal): Promise<AttachResult>;
}

export function createComposerAttacher(files: FilesClient, machine = "local"): ComposerAttacher {
  return {
    async upload(file, onProgress, signal) {
      if (!files.attach) {
        return { kind: "failed", why: filesMessages.attachRefused };
      }
      try {
        const res = await files.attach(file, onProgress, signal);
        return {
          kind: "landed",
          mention: {
            kind: "mention",
            type: "file",
            subject: { machine, path: res.path },
            label: file.name || res.name,
          },
        };
      } catch (error) {
        if (signal?.aborted) throw error;
        return { kind: "failed", why: whyAttachFailed(error, file.name) };
      }
    },
  };
}
