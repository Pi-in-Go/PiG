// @pig-roam/gui-docs-canvas web facet entrypoint.
// Ports upstream docs/, markdown-documents/, canvas/, and html-widgets/ concepts
// into CSP-strict pure-DOM modules.
// Registers ONLY in slot: "inspector" (orders 73-74) plus the coding inspector tab.

import { defineFacet, type FacetHost } from "@pig-roam/app/v1/web";
import { createDocsCanvasApi } from "./api_client.ts";
import { renderCanvasWidgets } from "./canvas_widgets.ts";
import { openDocument, renderWorkspaceDocs } from "./docs_viewer.ts";
import { useCodeColors } from "./code_colors.ts";
import { docsCanvasMessages } from "./messages.ts";
import {
  btn,
  CANVAS_VIEW_ID,
  DOCS_VIEW_ID,
  el,
  ensureStylesheet,
  PLUGIN_ID,
  replaceAll,
  type ShellLike,
} from "./types.ts";

function renderHub(container: HTMLElement, shell: ShellLike): () => void {
  const wrap = el("div", "gdoc-hub");
  const tabs = el("div", "gdoc-tabs");
  const body = el("div", "gdoc-hub-body");

  let active: "docs" | "canvas" = "docs";
  let bodyDispose: (() => void) | null = null;

  const paint = () => {
    bodyDispose?.();
    bodyDispose = null;

    const docsBtn = btn(
      docsCanvasMessages.docsTab,
      active === "docs" ? "gdoc-tab gdoc-tab-active" : "gdoc-tab",
      () => {
        active = "docs";
        paint();
      },
    );
    docsBtn.setAttribute("data-gdoc-tab", "docs");

    const canvasBtn = btn(
      docsCanvasMessages.canvasTab,
      active === "canvas" ? "gdoc-tab gdoc-tab-active" : "gdoc-tab",
      () => {
        active = "canvas";
        paint();
      },
    );
    canvasBtn.setAttribute("data-gdoc-tab", "canvas");

    replaceAll(tabs, docsBtn, canvasBtn);

    if (active === "docs") {
      bodyDispose = renderWorkspaceDocs(body, shell);
    } else {
      bodyDispose = renderCanvasWidgets(body, { api: createDocsCanvasApi(shell) });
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
  useCodeColors(shell);

  const disposers: Array<() => void> = [];

  disposers.push(
    host.registerCodingInspectorTab({
      id: PLUGIN_ID,
      label: docsCanvasMessages.hubTitle,
      order: 73,
      render(container, ctx) {
        return renderHub(container, (ctx?.shell ?? shell) as ShellLike);
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: DOCS_VIEW_ID,
      slot: "inspector",
      title: docsCanvasMessages.docsTitle,
      order: 73,
      render(container, ctx) {
        return renderWorkspaceDocs(container, (ctx?.shell ?? shell) as ShellLike);
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: CANVAS_VIEW_ID,
      slot: "inspector",
      title: docsCanvasMessages.canvasTitle,
      order: 74,
      render(container, ctx) {
        return renderCanvasWidgets(container, { api: createDocsCanvasApi((ctx?.shell ?? shell) as ShellLike) });
      },
    }),
  );

  // A document chosen elsewhere (the search of the page's frame) is the view's part.
  const onPanel = (ev: Event) => {
    const { viewId, part } = (ev as CustomEvent<{ viewId?: string; part?: string } | undefined>).detail ?? {};
    if (viewId === DOCS_VIEW_ID && part) openDocument(part);
  };
  globalThis.window?.addEventListener?.("pig-roam:panel", onPanel);
  disposers.push(() => globalThis.window?.removeEventListener?.("pig-roam:panel", onPanel));

  if (typeof host.registerPaletteAction === "function") {
    disposers.push(
      host.registerPaletteAction({
        id: "gui-docs-canvas-open",
        label: "Open Docs & Canvas",
        category: docsCanvasMessages.hubTitle,
        keywords: "docs markdown skills canvas widgets html frame sandbox",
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
