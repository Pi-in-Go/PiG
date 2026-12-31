// Combined web facet port of:
//   - apps/p4/plugins/chrome/web.tsx
//   - apps/p4/plugins/layout/web.tsx
// Registered under @pig-roam/gui-chrome-shell (ID: "gui-chrome-shell").

import { defineFacet, type FacetHost } from "@pig-roam/app/v1/web";
import { createAppSwitcher } from "./app-switcher.ts";
import { createChromeMenu } from "./chrome-menu.ts";
import { createDesktopCorner, createPhoneCorner } from "./corner-button.ts";
import { mountFrame } from "./frame.ts";
import { createHoldBoundary } from "./hold-boundary.ts";
import { createLanguagePicker } from "./language.ts";
import { createMeModalRoute, type MeSectionId } from "./me-modal-route.ts";
import { createWebPageShell } from "./page.ts";
import { createPaneSplits, loadStoredPaneTree, panesOf, type PaneNode } from "./pane-splits.ts";
import { createPhoneBar } from "./phone-bar.ts";
import { createPlaceMakeForm } from "./places.ts";
import { createPluginsPage, type PluginsPageHandle } from "./plugins-page.ts";
import { createPolicyPage } from "./policy-page.ts";
import { createSignedOutView } from "./signed-out.ts";
import { createTargetTitle } from "./target-title.ts";
import { createTextSizeControls, createTextSizeHold } from "./text-size.ts";
import { createAppearanceHold, createThemePicker } from "./theme.ts";
import { createTitleBar } from "./title-bar.ts";
import { createTopBarSlotController } from "./top-bar-slot.ts";
import {
  type ChipState,
  type ChromeStateResponse,
  type ControlPluginsSnapshot,
  type PageShown,
  PANE_SPLITS_KEY,
  PLUGIN_PKG,
  type SwitcherEntry,
  el,
  ensureChromeShellStyles,
  makeTranslator,
  safeStorageRemove,
} from "./types.ts";

function defaultEntries(): SwitcherEntry[] {
  return [
    { id: "home", title: "Home", path: "/?app=home", iconText: "⌂" },
    { id: "coding", title: "Coding", path: "/?app=coding", iconText: "⌘" },
  ];
}

function parseChromeState(res: ChromeStateResponse | null | undefined): {
  entries: SwitcherEntry[];
  chip: ChipState;
} {
  const entries: SwitcherEntry[] = [];
  if (Array.isArray(res?.switcherEntries)) {
    for (const raw of res.switcherEntries) {
      const id = raw.App?.App || raw.app?.app || "";
      const title = raw.App?.Title?.Key || raw.app?.title || id;
      const path = raw.Path || raw.path || (id ? `/?app=${encodeURIComponent(id)}` : "/");
      if (id) entries.push({ id, title: title === "plugin" ? id.charAt(0).toUpperCase() + id.slice(1) : title, path });
    }
  }
  const kindRaw = (res?.chipState?.Kind || res?.chipState?.kind || "none").toLowerCase();
  const kind: ChipState["kind"] =
    kindRaw === "failed" || kindRaw === "restart" || kindRaw === "changed" ? kindRaw : "none";
  const count = res?.chipState?.Count ?? res?.chipState?.count;
  return {
    entries: entries.length > 0 ? entries : defaultEntries(),
    chip: kind === "changed" ? { kind, count: count ?? 0 } : { kind },
  };
}

function defaultPaneTree(): PaneNode {
  return {
    kind: "split",
    direction: "row",
    sizes: [0.5, 0.5],
    children: [
      { kind: "group", paneGroup: "g1", tabs: ["workspace", "notes"], active: "workspace" },
      { kind: "group", paneGroup: "g2", tabs: ["preview"], active: "preview" },
    ],
  };
}

export function setupChromeShell(host: FacetHost): () => void {
  const shell = host.shell;
  const disposers: Array<() => void> = [];

  // Load strict-CSP external stylesheet once.
  ensureChromeShellStyles(shell.pluginAssetUrl(PLUGIN_PKG, "styles.css"));

  // Shared state across views.
  let locale = typeof shell.getLocale === "function" ? shell.getLocale() : "en";
  let deCatalog: Record<string, string> | undefined;
  let t = makeTranslator(locale, deCatalog);
  const slotController = createTopBarSlotController();

  // Isolated holds (mirroring upstream chrome/web.tsx pageHold + HoldBoundary).
  const holdErrors: Array<{ plugin: string; error: unknown }> = [];
  const onHoldError = (plugin: string, error: unknown) => {
    holdErrors.push({ plugin, error });
  };

  const appearanceBoundary = createHoldBoundary({ plugin: `${PLUGIN_PKG}.appearance`, onError: onHoldError });
  const appearanceHold = createAppearanceHold();
  appearanceBoundary.run(() => () => appearanceHold.dispose());
  disposers.push(() => appearanceBoundary.dispose());

  const textSizeBoundary = createHoldBoundary({ plugin: `${PLUGIN_PKG}.text-size`, onError: onHoldError });
  const textSizeHold = createTextSizeHold();
  textSizeBoundary.run(() => () => textSizeHold.dispose());
  disposers.push(() => textSizeBoundary.dispose());

  const navigateRoute = (path: string, appId?: string) => {
    if (appId === "home" || path.includes("app=home")) shell.setRoute("home");
    else if (appId === "coding" || path.includes("app=coding")) shell.setRoute("coding");
    else shell.setState({ activeRoute: (appId === "me" ? "settings" : "coding") as "coding" | "home" | "settings" });
  };

  const signOutFn = async () => {
    const res = await shell.fetchResponse("/_pig-roam/sign-out", { method: "POST" });
    if (!res.ok && res.status !== 401) {
      throw new Error(res.status === 403 ? t("signOutRefused", "This browser can't be signed out here: another sign-in provider signed it in.") : t("signOutFailed"));
    }
    safeStorageRemove("p4.sign-in");
    window.location.replace("/_pig-roam/sign-in/owner/");
  };

  let activeMeModal: ReturnType<typeof createMeModalRoute> | null = null;
  const openAccountModal = (initialSection: "profile" | "preferences" | "another-device" | "sign-ins" = "profile") => {
    if (typeof document === "undefined" || !document.body) return;
    activeMeModal?.close();
    activeMeModal = createMeModalRoute({
      me: { kind: "person", name: "Owner", owner: true },
      initialSection,
      shell,
      theme: appearanceHold.getTheme(),
      locale,
      textSizeHold,
      t,
      onClose: () => {
        activeMeModal = null;
      },
      onSignOut: signOutFn,
      onLocaleChange: (nextLocale, nextCatalog) => {
        locale = nextLocale;
        deCatalog = nextCatalog;
        t = makeTranslator(locale, deCatalog);
      },
    });
    document.body.appendChild(activeMeModal.element);
  };
  disposers.push(() => activeMeModal?.close());

  disposers.push(
    host.registerView({
      id: "roam-frame",
      slot: "frame",
      title: "PiG Roam",
      render(container, ctx) {
        return mountFrame(container, ctx, (body) => {
          const prefs = el("div", { className: "pg-cs-prefs" });
          const textControls = createTextSizeControls(textSizeHold, t);
          const language = createLanguagePicker({
            shell,
            initial: locale,
            t,
            onChange: (next, catalog) => {
              locale = next;
              deCatalog = catalog;
              t = makeTranslator(locale, deCatalog);
            },
          });
          prefs.append(language.element, textControls.element);
          body.append(prefs);
          return () => textControls.dispose();
        }, (body, { section, ...opts }) => {
          const me = createMeModalRoute({ ...opts, embedded: true, initialSection: section as MeSectionId | undefined, shell, t, onSignOut: signOutFn });
          body.append(me.element);
          me.element.querySelector<HTMLElement>('[aria-current="page"]')?.focus({ preventScroll: true });
          return me.close;
        });
      },
    })
  );

  // The text size, a row of the preferences.
  disposers.push(
    host.registerView({
      id: "gui-chrome-shell.text-size",
      slot: "inspector",
      title: t("textSize"),
      order: 83,
      render(container) {
        const controls = createTextSizeControls(textSizeHold, t);
        container.replaceChildren(controls.element);
        return () => controls.dispose();
      },
    })
  );

  // 1. Chrome toolbar item: compact AppSwitcher + Theme/Language/TextSize quick controls.
  disposers.push(
    host.registerChromeToolbarItem({
      id: "gui-chrome-shell.toolbar",
      order: 15,
      render(container) {
        const wrap = el("div", { className: "pg-cs-prefs", attrs: { "data-chrome-shell-toolbar": "" } });
        const state = shell.getState();
        const page: PageShown =
          state.activeRoute === "home"
            ? { kind: "home" }
            : { kind: "app", app: "coding", title: "Coding" };
        const switcher = createAppSwitcher({
          page,
          entries: defaultEntries(),
          t,
          onNavigate: navigateRoute,
        });
        const textControls = createTextSizeControls(textSizeHold, t);
        const cornerDesktop = createDesktopCorner({
          page,
          entries: defaultEntries(),
          t,
          onNavigate: navigateRoute,
          onSignOut: signOutFn,
        });
        wrap.appendChild(switcher.element);
        wrap.appendChild(textControls.element);
        wrap.appendChild(cornerDesktop);
        container.replaceChildren(wrap);
        return () => textControls.dispose();
      },
    })
  );

  // 2. Chrome shell view: responsive phone bar, chrome menu, target title, preferences.
  disposers.push(
    host.registerView({
      id: "gui-chrome-shell.bar",
      slot: "inspector",
      title: "Chrome Shell Controls",
      order: 82,
      render(container) {
        const root = el("div", { className: "pg-cs-root", attrs: { "data-chrome-shell-bar": "" } });
        let chip: ChipState = { kind: "none" };
        let entries = defaultEntries();
        let phoneBar: ReturnType<typeof createPhoneBar> | null = null;
        let titleBar: ReturnType<typeof createTitleBar> | null = null;

        const renderBar = () => {
          const st = shell.getState();
          const page: PageShown =
            st.activeRoute === "home"
              ? { kind: "home" }
              : { kind: "app", app: "coding", title: "Coding" };
          const barRow = el("div", { className: "pg-cs-only-desktop" });
          const menu = createChromeMenu({
            ownBar: { chip, connection: { kind: "connected" } },
            t,
            onOpenPlugins: () => shell.setState({ activeRoute: "plugins" as "home" }),
          });
          const endItems: HTMLElement[] = [];
          if (menu) endItems.push(menu);
          endItems.push(
            createDesktopCorner({
              page,
              entries,
              t,
              onNavigate: (path, appId) => {
                if (appId === "me") {
                  openAccountModal("profile");
                  return;
                }
                navigateRoute(path, appId);
              },
              onSignOut: signOutFn,
            })
          );
          titleBar?.dispose();
          titleBar = createTitleBar({
            showTitleBar: true,
            homePath: "/?app=home",
            homeLabel: t("home"),
            tabs: [
              { id: "home", title: t("home"), closable: false },
              { id: "coding", title: "Coding", closable: false },
            ],
            activeTabId: st.activeRoute === "home" ? "home" : "coding",
            title: st.activeRoute === "home" ? t("home") : "Workspace",
            endItems,
            t,
            onHome: () => shell.setRoute("home"),
            onSelectTab: (id) => shell.setRoute(id === "home" ? "home" : "coding"),
          });
          barRow.appendChild(titleBar.element);
          const target = createTargetTitle({
            page: {
              kind: "target",
              name: st.activeRoute === "home" ? t("home") : "Workspace",
              path: "/",
              face: "none",
              choices: ["view", "settings"],
            },
            t,
          });
          barRow.appendChild(target);

          const phoneWrap = el("div", { className: "pg-cs-only-phone" });
          phoneBar?.dispose();
          phoneBar = createPhoneBar({
            page,
            entries,
            chip,
            connection: { kind: "connected" },
            me: { kind: "person", name: "Owner", owner: true },
            compact: true,
            slotController,
            t,
            onNavigate: navigateRoute,
            onOpenPlugins: () => shell.setState({ activeRoute: "plugins" as "home" }),
            onOpenAccountModal: () => openAccountModal("profile"),
            onSignOut: signOutFn,
          });
          phoneWrap.appendChild(phoneBar.element);
          phoneWrap.appendChild(
            createPhoneCorner({ page, entries, t, onNavigate: navigateRoute, onSignOut: signOutFn })
          );

          const prefsRow = el("div", { className: "pg-cs-prefs" });
          const themePicker = createThemePicker({ shell, initial: appearanceHold.getTheme(), t });
          const langPicker = createLanguagePicker({
            shell,
            initial: locale,
            t,
            onChange: (nextLocale, nextCatalog) => {
              locale = nextLocale;
              deCatalog = nextCatalog;
              t = makeTranslator(locale, deCatalog);
              renderBar();
            },
          });
          prefsRow.appendChild(themePicker.element);
          prefsRow.appendChild(langPicker.element);

          root.replaceChildren(barRow, phoneWrap, prefsRow);
        };

        renderBar();
        container.replaceChildren(root);

        void shell
          .apiFetch<ChromeStateResponse>("/api/p4/chrome/state")
          .then((res) => {
            const parsed = parseChromeState(res);
            entries = parsed.entries;
            chip = parsed.chip;
            renderBar();
          })
          .catch(() => {});

        return () => {
          phoneBar?.dispose();
          titleBar?.dispose();
        };
      },
    })
  );

  // 3. Plugins page view (owner control plane).
  disposers.push(
    host.registerView({
      id: "gui-chrome-shell.plugins",
      slot: "inspector",
      title: "Plugins",
      order: 83,
      render(container) {
        const wrap = el("div", { className: "pg-cs-root" });
        const status = el("p", { text: "Loading plugins…", attrs: { role: "status" } });
        wrap.append(status);
        container.replaceChildren(wrap);
        let disposed = false;
        let page: PluginsPageHandle | undefined;
        void shell.apiFetch<ControlPluginsSnapshot>("/api/control/plugins").then((snapshot) => {
          if (disposed) return;
          if (snapshot.owner === false) {
            status.textContent = "Only the owner can manage plugins.";
            return;
          }
          page = createPluginsPage({ shell, t, snapshot, sheetHost: wrap, titled: container.closest(".roam-frame") ? "host" : undefined });
          wrap.replaceChildren(page.element);
        }).catch((err) => {
          status.setAttribute("role", "alert");
          status.textContent = err instanceof Error ? err.message : "Could not load plugins.";
        });
        return () => {
          disposed = true;
          page?.dispose();
        };
      },
    })
  );

  // 4. Layout PaneSplits view with persisted split tree.
  disposers.push(
    host.registerView({
      id: "gui-chrome-shell.pane-splits",
      slot: "inspector",
      title: "Pane Splits",
      order: 84,
      render(container) {
        // With every pane closed there is no control to open one again: start over.
        const stored = loadStoredPaneTree(PANE_SPLITS_KEY);
        const initialTree = stored && panesOf(stored).length > 0 ? stored : defaultPaneTree();
        const splits = createPaneSplits({
          tree: initialTree,
          persistKey: PANE_SPLITS_KEY,
          t,
          panes: [
            { pane: "workspace", title: "Workspace", render: () => el("div", { text: "Workspace pane" }) },
            { pane: "notes", title: "Notes", render: () => el("div", { text: "Notes pane" }) },
            { pane: "preview", title: "Preview", render: () => el("div", { text: "Preview pane" }) },
          ],
        });
        container.replaceChildren(splits.element);
        return () => splits.dispose();
      },
    })
  );

  // 5. Testing Places make form in inspector.
  disposers.push(
    host.registerView({
      id: "gui-chrome-shell.places",
      slot: "inspector",
      title: "Places",
      order: 85,
      render(container) {
        const placeForm = createPlaceMakeForm({ t });
        container.replaceChildren(placeForm.element);
      },
    })
  );

  // 6. Web page shell / Signed-out empty state view.
  disposers.push(
    host.registerView({
      id: "gui-chrome-shell.signed-out",
      slot: "inspector",
      title: "Sign-in Status",
      order: 86,
      render(container) {
        const pageShell = createWebPageShell({
          signedOut: false,
          connection: { kind: "connected" },
          t,
          onRenderRoot: () => createSignedOutView({ t }),
        });
        container.replaceChildren(pageShell.element);
      },
    })
  );

  // 7. Read-only device policy summary panel (inspector slot only).
  disposers.push(
    host.registerView({
      id: "gui-chrome-shell.policy",
      slot: "inspector",
      title: "Device Policy",
      order: 87,
      render(container) {
        const policyPage = createPolicyPage({ t });
        container.replaceChildren(policyPage.element);
        return () => policyPage.dispose();
      },
    })
  );

  // Palette actions & shortcut help.
  disposers.push(
    host.registerPaletteAction({
      id: "gui-chrome-shell.zoom-in",
      label: "Zoom In (Text Size)",
      category: "Appearance",
      shortcut: "Cmd/Ctrl + =",
      run: () => {
        textSizeHold.step(1);
      },
    })
  );
  disposers.push(
    host.registerPaletteAction({
      id: "gui-chrome-shell.zoom-out",
      label: "Zoom Out (Text Size)",
      category: "Appearance",
      shortcut: "Cmd/Ctrl + -",
      run: () => {
        textSizeHold.step(-1);
      },
    })
  );
  disposers.push(
    host.registerPaletteAction({
      id: "gui-chrome-shell.zoom-reset",
      label: "Reset Text Size",
      category: "Appearance",
      shortcut: "Cmd/Ctrl + 0",
      run: () => {
        textSizeHold.step(0);
      },
    })
  );
  disposers.push(
    host.registerShortcutHelp("Appearance", "Cmd/Ctrl + + / - / 0", "Increase, decrease, or reset text size")
  );

  return () => {
    for (const d of disposers.splice(0)) {
      try {
        d();
      } catch {
        // Ignore dispose errors on teardown.
      }
    }
  };
}

export default defineFacet(setupChromeShell);
