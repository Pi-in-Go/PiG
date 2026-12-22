// @pig-roam/gui-onboarding web facet entrypoint.
// The Home floor, readiness checklist and guided tour share the same setup panels.

import { defineFacet, type FacetHost } from "@pig-roam/app/v1/web";
import { createOnboardingApi } from "./api_client.ts";
import { openRoamPanel, renderHome } from "./home.ts";
import { onboardingMessages } from "./messages.ts";
import { renderReadinessPanel } from "./readiness.ts";
import { renderShowAroundChip, renderTourStage } from "./tour_stage.ts";
import { btn, el, ensureStylesheet, PLUGIN_ID, replaceAll, type ShellLike } from "./types.ts";

export { renderShowAroundChip };

function renderHub(container: HTMLElement, shell: ShellLike, initialTab: "checklist" | "tour" = "checklist"): () => void {
  const api = createOnboardingApi(shell);
  const wrap = el("div", "onb-hub");
  const tabs = el("div", "onb-tabs");
  const body = el("div", "onb-hub-body");

  let active: "checklist" | "tour" = initialTab;
  let bodyDispose: (() => void) | null = null;

  const paint = () => {
    bodyDispose?.();
    bodyDispose = null;

    const makeTab = (id: "checklist" | "tour", label: string) => {
      const b = btn(label, active === id ? "onb-tab onb-tab-active" : "onb-tab", () => {
        active = id;
        paint();
      });
      b.setAttribute("data-onb-tab", id);
      if (active === id) b.setAttribute("aria-current", "page");
      return b;
    };

    replaceAll(
      tabs,
      makeTab("checklist", onboardingMessages.checklistTab),
      makeTab("tour", onboardingMessages.tourTab),
    );

    if (active === "checklist") {
      bodyDispose = renderReadinessPanel(body, shell, {
        api,
        onStartTour: () => {
          active = "tour";
          paint();
        },
      });
    } else {
      bodyDispose = renderTourStage(body, shell, {
        onOpenChecklist: () => {
          active = "checklist";
          paint();
        },
      });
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
    host.registerView({
      id: "roam-home",
      slot: "floor",
      title: "Home",
      render(container, ctx) {
        return renderHome(container, ctx?.shell ?? host.shell);
      },
    }),
  );

  const openSetup = (viewId: string) => {
    if (document.querySelector(".roam-frame")) openRoamPanel(viewId);
    else shell.setState?.({ activeInspectorTab: PLUGIN_ID });
  };

  disposers.push(
    host.registerCodingInspectorTab({
      id: PLUGIN_ID,
      label: onboardingMessages.tabLabel,
      order: 68,
      render(container, ctx) {
        return renderHub(container, (ctx?.shell ?? shell) as ShellLike, "checklist");
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-onboarding-checklist",
      slot: "inspector",
      title: onboardingMessages.app,
      order: 68,
      render(container, ctx) {
        const s = (ctx?.shell ?? shell) as ShellLike;
        return renderReadinessPanel(container, s, {
          api: createOnboardingApi(s),
          onStartTour: () => openSetup("gui-onboarding-tour"),
        });
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-onboarding-tour",
      slot: "inspector",
      title: onboardingMessages.showAround,
      order: 69,
      render(container, ctx) {
        const s = (ctx?.shell ?? shell) as ShellLike;
        return renderTourStage(container, s, {
          onOpenChecklist: () => openSetup("gui-onboarding-checklist"),
        });
      },
    }),
  );

  if (typeof host.registerPaletteAction === "function") {
    disposers.push(
      host.registerPaletteAction({
        id: "gui-onboarding-open",
        label: onboardingMessages.paletteOpenChecklist,
        category: onboardingMessages.tabLabel,
        keywords: "onboarding setup build pig roam pig-roam readiness checklist",
        run: () => openSetup("gui-onboarding-checklist"),
      }),
    );
    disposers.push(
      host.registerPaletteAction({
        id: "gui-onboarding-start-tour",
        label: onboardingMessages.paletteStartTour,
        category: onboardingMessages.tabLabel,
        keywords: "tour show me around walkthrough guide shortcuts",
        run: () => openSetup("gui-onboarding-tour"),
      }),
    );
  }

  if (typeof host.registerShortcutHelp === "function") {
    disposers.push(
      host.registerShortcutHelp(
        onboardingMessages.shortcutScope,
        onboardingMessages.shortcutKeys,
        onboardingMessages.shortcutDesc,
      ),
    );
  }

  host.onDispose(() => {
    while (disposers.length) disposers.pop()?.();
  });
});
