import * as React from "react";
import * as ReactJSXRuntime from "react/jsx-runtime";
import * as ReactDOM from "react-dom";
import * as ReactDOMClient from "react-dom/client";
import { App } from "./app";
import {
  createLegacyWebApi,
  LegacyPluginStore,
  RemountAtApplies,
} from "./plugin-host/legacy-adapter";
import {
  CANONICAL_HOST_PREFIX,
  canonicalizeHostSpecifier,
  createHostModuleRegistry,
  HOST_NAMESPACES,
  isHostPackage,
  LEGACY_HOST_PREFIX,
  type HostModuleRegistry,
} from "./plugin-host/resolve";

export interface PigRoamWindowHost {
  readonly namespaces: readonly string[];
  readonly registry: HostModuleRegistry;
  readonly store: LegacyPluginStore;
  resolveHostModule(specifier: string): unknown;
  isHostPackage(specifier: string): boolean;
  canonicalizeHostSpecifier: typeof canonicalizeHostSpecifier;
}

declare global {
  interface Window {
    __pigRoamHost?: PigRoamWindowHost;
  }
}

export function createPigRoamHost(): PigRoamWindowHost {
  const store = new LegacyPluginStore();
  const legacyWebApi = createLegacyWebApi(store);
  const canonicalV1 = {
    version: "1",
    namespaces: HOST_NAMESPACES,
  };
  const canonicalV1Web = {
    RemountAtApplies,
    store,
    createPortal: ReactDOM.createPortal,
  };
  const canonicalV1WebKit = {
    RemountAtApplies,
  };

  const registry = createHostModuleRegistry({
    react: React,
    "react/jsx-runtime": ReactJSXRuntime,
    "react-dom": ReactDOM,
    "react-dom/client": ReactDOMClient,
    [CANONICAL_HOST_PREFIX]: canonicalV1,
    [`${CANONICAL_HOST_PREFIX}/web`]: canonicalV1Web,
    [`${CANONICAL_HOST_PREFIX}/web/kit`]: canonicalV1WebKit,
    [LEGACY_HOST_PREFIX]: legacyWebApi,
    [`${LEGACY_HOST_PREFIX}/web`]: legacyWebApi,
  });

  return {
    namespaces: HOST_NAMESPACES,
    registry,
    store,
    resolveHostModule: (specifier: string) => registry.resolve(specifier),
    isHostPackage,
    canonicalizeHostSpecifier,
  };
}

function reportError(kind: string, error: unknown): void {
  if (typeof console !== "undefined" && typeof console.error === "function") {
    console.error(`[pig-roam] ${kind}:`, error);
  }
}

function boot(): void {
  if (typeof document === "undefined") {
    return;
  }
  const host = createPigRoamHost();
  window.__pigRoamHost = host;

  const rootEl = document.getElementById("root");
  if (!rootEl) {
    return;
  }

  const root = ReactDOMClient.createRoot(rootEl, {
    onCaughtError: (error) => reportError("caught", error),
    onUncaughtError: (error) => reportError("uncaught", error),
    onRecoverableError: (error) => reportError("recoverable", error),
  });
  root.render(<App store={host.store} />);
}

boot();
