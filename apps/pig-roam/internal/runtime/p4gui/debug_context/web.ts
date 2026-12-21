// @pig-roam/gui-debug-context web facet entrypoint.
// Ports session debug info, context prompt-sources/permissions tools, and model/tools capability matrix
// into CSP-strict pure-DOM modules.
// Registers ONLY in inspector slot (orders 70-72), inspector tab, and palette actions.

import { defineFacet, type FacetHost } from "@pig-roam/app/v1/web";
import { createDebugContextApi } from "./api_client.ts";
import { renderContextToolsPanel } from "./context_tools.ts";
import { renderModelToolsPanel } from "./model_tools.ts";
import { renderSessionInfoPanel } from "./session_info.ts";
import { btn, el, ensureStylesheet, PLUGIN_ID, replaceAll, type ShellLike } from "./types.ts";

function renderHub(container: HTMLElement, shell: ShellLike): () => void {
  const api = createDebugContextApi(shell);
  const wrap = el("div", "gdc-hub", { "data-gdc-hub": "" });
  const tabs = el("div", "gdc-tabs");
  const body = el("div", "gdc-hub-body");

  let active: "session" | "context" | "models" = "session";
  let bodyDispose: (() => void) | null = null;

  const paint = () => {
    bodyDispose?.();
    bodyDispose = null;

    const makeTab = (id: typeof active, label: string) =>
      btn(
        label,
        active === id ? "gdc-tab gdc-tab-active" : "gdc-tab",
        () => {
          active = id;
          paint();
        },
        { "data-gdc-tab": id },
      );

    replaceAll(
      tabs,
      makeTab("session", "Session info"),
      makeTab("context", "Context Tools"),
      makeTab("models", "Model Tools"),
    );

    if (active === "session") {
      bodyDispose = renderSessionInfoPanel(body, api);
    } else if (active === "context") {
      bodyDispose = renderContextToolsPanel(body, api, shell);
    } else {
      bodyDispose = renderModelToolsPanel(body, api);
    }
  };

  wrap.append(tabs, body);
  replaceAll(container, wrap);
  paint();

  return () => {
    bodyDispose?.();
    bodyDispose = null;
  };
}

export default defineFacet((host: FacetHost) => {
  const shell = host.shell as ShellLike;
  ensureStylesheet(shell);

  const disposers: Array<() => void> = [];

  disposers.push(
    host.registerCodingInspectorTab({
      id: PLUGIN_ID,
      label: "Debug & Context",
      order: 70,
      render(container, ctx) {
        return renderHub(container, (ctx?.shell ?? shell) as ShellLike);
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-debug-session-info",
      slot: "inspector",
      title: "Session info",
      order: 70,
      render(container, ctx) {
        const activeShell = (ctx?.shell ?? shell) as ShellLike;
        return renderSessionInfoPanel(container, createDebugContextApi(activeShell));
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-context-tools",
      slot: "inspector",
      title: "Context Tools",
      order: 71,
      render(container, ctx) {
        const activeShell = (ctx?.shell ?? shell) as ShellLike;
        return renderContextToolsPanel(container, createDebugContextApi(activeShell), activeShell);
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-model-tools",
      slot: "inspector",
      title: "Model Tools",
      order: 72,
      render(container, ctx) {
        const activeShell = (ctx?.shell ?? shell) as ShellLike;
        return renderModelToolsPanel(container, createDebugContextApi(activeShell));
      },
    }),
  );

  if (typeof host.registerPaletteAction === "function") {
    disposers.push(
      host.registerPaletteAction({
        id: "gui-debug-context-open",
        label: "Open Debug & Context",
        category: "Debug & Context",
        keywords: "debug session info logs workers resources context agents skills permissions models tools",
        run: () => {
          shell.setState?.({ activeInspectorTab: PLUGIN_ID });
        },
      }),
    );
  }

  host.onDispose(() => {
    while (disposers.length) disposers.pop()?.();
  });
});
