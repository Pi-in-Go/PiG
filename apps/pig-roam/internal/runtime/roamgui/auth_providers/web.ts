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
import { el, ensureStylesheet, PLUGIN_ID, replaceAll, type ShellLike } from "./types.ts";

export { LOGIN_IMPORT_CONTRACT };

/** What a page that shows the providers asks for: one of them alone, what can be done to it, or what can be added. */
interface HubContext {
  readonly provider?: string;
  readonly alone?: boolean;
  readonly add?: boolean;
  readonly act?: "rename" | "delete";
  readonly onChanged?: () => void;
  readonly onMade?: (made: { readonly id: string; readonly name: string }) => void;
}

function renderHub(container: HTMLElement, shell: ShellLike, ctx: HubContext = {}): () => void {
  const wrap = el("div", "gap-hub");
  replaceAll(container, wrap);
  return renderProvidersSuitePanel(wrap, createAuthProvidersApi(shell), {
    initialProvider: ctx.provider,
    alone: ctx.alone,
    add: ctx.add,
    act: ctx.act,
    onChanged: ctx.onChanged,
    onMade: ctx.onMade,
  });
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
        return renderHub(container, (ctx?.shell ?? shell) as ShellLike);
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-auth-providers-hub",
      slot: "inspector",
      title: providerMessages.plugin,
      order: 52,
      render(container, ctx) {
        return renderHub(container, (ctx?.shell ?? shell) as ShellLike, ctx as HubContext | undefined);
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
        return renderPreferencesPanel(container, createAuthProvidersApi((ctx?.shell ?? shell) as ShellLike), preferenceViews, (id, el) => {
          const view = host.shell.getViews().find((each) => each.id === id);
          if (!view) return undefined;
          const dispose = view.render(el, { shell: host.shell, state: host.shell.getState(), slot: view.slot, pluginName: view.pluginName });
          return () => dispose?.();
        });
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
