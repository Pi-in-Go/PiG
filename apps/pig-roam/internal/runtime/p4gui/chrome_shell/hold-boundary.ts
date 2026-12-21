// Port of apps/p4/plugins/chrome/hold-boundary.tsx
// Runs a page hold inside an isolated boundary: if it throws, it stops and reports once,
// leaving the frame and sibling holds running. Passing a new hold function resets the failure.

export interface HoldBoundaryOptions {
  plugin: string;
  onError?: (plugin: string, error: unknown) => void;
}

export interface HoldBoundaryHandle {
  run(holdFn: () => void | (() => void)): boolean;
  isFailed(): boolean;
  getLastError(): unknown;
  dispose(): void;
}

export function createHoldBoundary(opts: HoldBoundaryOptions): HoldBoundaryHandle {
  let currentFn: (() => void | (() => void)) | null = null;
  let failed = false;
  let lastError: unknown = undefined;
  let cleanup: (() => void) | null = null;

  function dispose() {
    if (cleanup) {
      const fn = cleanup;
      cleanup = null;
      try {
        fn();
      } catch (err) {
        if (opts.onError) opts.onError(opts.plugin, err);
      }
    }
  }

  function run(holdFn: () => void | (() => void)): boolean {
    if (holdFn === currentFn && failed) {
      return false;
    }
    dispose();
    currentFn = holdFn;
    failed = false;
    lastError = undefined;
    try {
      const res = holdFn();
      if (typeof res === "function") cleanup = res;
      return true;
    } catch (err) {
      failed = true;
      lastError = err;
      if (opts.onError) opts.onError(opts.plugin, err);
      return false;
    }
  }

  return {
    run,
    isFailed: () => failed,
    getLastError: () => lastError,
    dispose,
  };
}
