// @pig-roam/gui-auth-providers web facet entrypoint.
// Ports upstream v1.10.0 plugins/{auth,login-import,providers,preferences} into CSP-strict pure-DOM modules.
// Registers ONLY in inspector slot (orders 52-56), inspector tab, palette actions, and shortcut help.

import { defineFacet, type FacetHost } from "@pig-roam/app/v1/web";
import { createAuthProvidersApi } from "./api_client.ts";
import { LOGIN_IMPORT_CONTRACT, renderImportLoginsCard } from "./login_import.ts";
import { authMessages, loginImportMessages, preferencesMessages, providerMessages } from "./messages.ts";
import { createPreferenceViewsRegistry, renderPreferencesPanel } from "./preferences.ts";
import { renderProvidersSuitePanel } from "./provider_settings.ts";
import { renderMySignInsPanel } from "./sign_in_form.ts";
import { btn, el, ensureStylesheet, PLUGIN_ID, replaceAll, type ShellLike } from "./types.ts";

export { LOGIN_IMPORT_CONTRACT };

function renderHub(container: HTMLElement, shell: ShellLike, registry: ReturnType<typeof createPreferenceViewsRegistry>): () => void {
  const api = createAuthProvidersApi(shell);
  const wrap = el("div", "gap-hub");
  const tabs = el("div", "gap-tabs");
  const body = el("div", "gap-hub-body");

  let active: "providers" | "auth" | "import" | "preferences" = "providers";
  let bodyDispose: (() => void) | null = null;

  // Built once: a replaced button would drop the keyboard focus.
  const tabButtons = (
    [
      ["providers", providerMessages.plugin],
      ["auth", authMessages.signInsTitle],
      ["import", loginImportMessages.plugin],
      ["preferences", preferencesMessages.plugin],
    ] as const
  ).map(([id, label]) => {
    const b = btn(label, "gap-tab", () => {
      active = id;
      paint();
    });
    b.setAttribute("data-gap-tab", id);
    return { id, b };
  });
  tabs.append(...tabButtons.map(({ b }) => b));

  const paint = () => {
    bodyDispose?.();
    bodyDispose = null;

    for (const { id, b } of tabButtons) b.classList.toggle("gap-tab-active", active === id);

    if (active === "providers") {
      bodyDispose = renderProvidersSuitePanel(body, api);
    } else if (active === "auth") {
      bodyDispose = renderMySignInsPanel(body, api);
    } else if (active === "import") {
      bodyDispose = renderImportLoginsCard(body, { api });
    } else {
      bodyDispose = renderPreferencesPanel(body, api, registry);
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
  const preferenceViews = createPreferenceViewsRegistry();

  const disposers: Array<() => void> = [];

  disposers.push(
    host.registerCodingInspectorTab({
      id: PLUGIN_ID,
      label: "Auth & Providers",
      order: 52,
      render(container, ctx) {
        return renderHub(container, (ctx?.shell ?? shell) as ShellLike, preferenceViews);
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-auth-providers-hub",
      slot: "inspector",
      title: "Auth & Providers",
      order: 52,
      render(container, ctx) {
        return renderHub(container, (ctx?.shell ?? shell) as ShellLike, preferenceViews);
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-auth-sign-ins",
      slot: "inspector",
      title: authMessages.signInsTitle,
      order: 53,
      render(container, ctx) {
        return renderMySignInsPanel(container, createAuthProvidersApi((ctx?.shell ?? shell) as ShellLike));
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-auth-login-import",
      slot: "inspector",
      title: loginImportMessages.plugin,
      order: 54,
      render(container, ctx) {
        return renderImportLoginsCard(container, { api: createAuthProvidersApi((ctx?.shell ?? shell) as ShellLike) });
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-auth-provider-settings",
      slot: "inspector",
      title: providerMessages.plugin,
      order: 55,
      render(container, ctx) {
        return renderProvidersSuitePanel(container, createAuthProvidersApi((ctx?.shell ?? shell) as ShellLike));
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-auth-providers-oauth",
      slot: "inspector",
      title: providerMessages.plugin,
      order: 56,
      render(container, ctx) {
        const ctxObj = ctx as { shell?: ShellLike; provider?: string } | undefined;
        const initialProvider = String(
          ctxObj?.provider ||
            container.getAttribute("data-roam-provider") ||
            container.closest?.("[data-roam-provider]")?.getAttribute?.("data-roam-provider") ||
            "",
        ).trim();
        return renderProvidersSuitePanel(
          container,
          createAuthProvidersApi((ctxObj?.shell ?? shell) as ShellLike),
          initialProvider ? { initialProvider } : undefined,
        );
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-auth-preferences",
      slot: "inspector",
      title: preferencesMessages.plugin,
      order: 56,
      render(container, ctx) {
        return renderPreferencesPanel(container, createAuthProvidersApi((ctx?.shell ?? shell) as ShellLike), preferenceViews);
      },
    }),
  );

  if (typeof host.registerPaletteAction === "function") {
    disposers.push(
      host.registerPaletteAction({
        id: "gui-auth-providers-open",
        label: "Open Auth & Providers",
        category: "Auth & Providers",
        keywords: "auth sign in providers models api key login import preferences",
        run: () => {
          shell.setState?.({ activeInspectorTab: PLUGIN_ID });
        },
      }),
    );
    disposers.push(
      host.registerPaletteAction({
        id: "gui-auth-providers-import",
        label: loginImportMessages.look,
        category: "Auth & Providers",
        keywords: "import login env api key auth.json",
        run: () => {
          shell.setState?.({ activeInspectorTab: PLUGIN_ID });
        },
      }),
    );
    disposers.push(
      host.registerPaletteAction({
        id: "gui-auth-providers-sign-in",
        label: providerMessages.addProviderSignIn,
        category: "Auth & Providers",
        keywords: "oauth sign in github copilot anthropic openai openrouter provider",
        run: () => {
          shell.setState?.({ activeInspectorTab: PLUGIN_ID });
        },
      }),
    );
  }

  if (typeof host.registerShortcutHelp === "function") {
    disposers.push(
      host.registerShortcutHelp(
        "Auth & Providers",
        "Esc",
        "Close model picker dropdown or provider sheet",
      ),
    );
  }

  host.onDispose(() => {
    while (disposers.length) disposers.pop()?.();
  });
});
