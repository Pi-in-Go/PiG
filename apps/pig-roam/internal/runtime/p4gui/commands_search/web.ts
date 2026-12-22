// @pig-roam/gui-commands-search web facet entrypoint.
// Ports upstream commands/ + search/ into strict-CSP pure-DOM modules.
// Registers ONLY in inspector slot (orders 65-67), inspector tab, palette actions, and shortcut help.

import { defineFacet, type FacetHost } from "@pig-roam/app/v1/web";
import { createCommandsSearchApi } from "./api_client.ts";
import { renderCommandPalette } from "./command_palette.ts";
import { createGlobalPaletteKeyHandler, createKeybindingStore, type KeybindingStore } from "./keybindings.ts";
import { renderKeysEditor } from "./keys_editor.ts";
import { messages } from "./messages.ts";
import { renderSearchPanel } from "./search_panel.ts";
import { btn, el, ensureStylesheet, PLUGIN_ID, replaceAll, type ShellLike } from "./types.ts";

type HubTab = "palette" | "keys" | "search";

function renderHub(
  container: HTMLElement,
  shell: ShellLike,
  store: KeybindingStore,
  initialTab: HubTab = "palette",
): () => void {
  const api = createCommandsSearchApi(shell);
  const wrap = el("div", "gcs-hub");
  const tabs = el("div", "gcs-tabs");
  const body = el("div", "gcs-hub-body");

  let active: HubTab = initialTab;
  let bodyDispose: (() => void) | null = null;

  const switchTab = (next: HubTab) => {
    active = next;
    paint();
  };

  // Built once: a replaced button would drop the keyboard focus.
  const tabButtons = (
    [
      ["palette", messages.tabPalette],
      ["keys", messages.tabKeys],
      ["search", messages.tabSearch],
    ] as const
  ).map(([id, label]) => {
    const b = btn(label, "gcs-tab", () => switchTab(id));
    b.setAttribute("data-gcs-tab", id);
    return { id, b };
  });
  tabs.append(...tabButtons.map(({ b }) => b));

  const paint = () => {
    bodyDispose?.();
    bodyDispose = null;

    for (const { id, b } of tabButtons) b.classList.toggle("gcs-tab-active", active === id);

    if (active === "palette") {
      bodyDispose = renderCommandPalette(body, {
        api,
        shell,
        store,
        mode: "panel",
        onOpenTab: switchTab,
      });
    } else if (active === "keys") {
      bodyDispose = renderKeysEditor(body, { api, shell, store });
    } else {
      bodyDispose = renderSearchPanel(body, { api, shell });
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
  const store = createKeybindingStore();
  const disposers: Array<() => void> = [];

  let overlayBackdrop: HTMLElement | null = null;
  let overlayDispose: (() => void) | null = null;

  const closeOverlay = () => {
    overlayDispose?.();
    overlayDispose = null;
    if (overlayBackdrop) {
      overlayBackdrop.remove();
      overlayBackdrop = null;
    }
  };

  const openOverlay = () => {
    if (typeof document === "undefined" || !document.body) return;
    document.getElementById("pig-roam-cmdk-overlay")?.remove();
    document.getElementById("pig-roam-shortcuts-overlay")?.remove();
    document.getElementById("piggy-cmdk-overlay")?.remove();
    document.getElementById("piggy-shortcuts-overlay")?.remove();
    if (overlayBackdrop) {
      closeOverlay();
      return;
    }
    const backdrop = el("div", "gcs-overlay-backdrop");
    backdrop.setAttribute("data-gcs-overlay", "true");
    backdrop.addEventListener("click", (ev) => {
      if (ev.target === backdrop) closeOverlay();
    });
    document.body.appendChild(backdrop);
    overlayBackdrop = backdrop;
    overlayDispose = renderCommandPalette(backdrop, {
      api: createCommandsSearchApi(shell),
      shell,
      store,
      mode: "overlay",
      onClose: closeOverlay,
      onOpenTab: () => {
        closeOverlay();
        shell.setState?.({ activeInspectorTab: PLUGIN_ID });
      },
    });
  };

  if (typeof document !== "undefined" && typeof document.addEventListener === "function") {
    const onGlobalKey = createGlobalPaletteKeyHandler({
      store,
      isOpen: () => Boolean(overlayBackdrop),
      onOpen: openOverlay,
      onClose: closeOverlay,
    });
    document.addEventListener("keydown", onGlobalKey);
    disposers.push(() => document.removeEventListener("keydown", onGlobalKey));
  }

  disposers.push(
    host.registerCodingInspectorTab({
      id: PLUGIN_ID,
      label: messages.hubTitle,
      order: 65,
      render(container, ctx) {
        return renderHub(container, (ctx?.shell ?? shell) as ShellLike, store, "palette");
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-commands-palette",
      slot: "inspector",
      title: messages.paletteTitle,
      order: 65,
      render(container, ctx) {
        const s = (ctx?.shell ?? shell) as ShellLike;
        return renderCommandPalette(container, {
          api: createCommandsSearchApi(s),
          shell: s,
          store,
          mode: "panel",
        });
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-commands-keys",
      slot: "inspector",
      title: messages.keysTitle,
      order: 66,
      render(container, ctx) {
        const s = (ctx?.shell ?? shell) as ShellLike;
        return renderKeysEditor(container, {
          api: createCommandsSearchApi(s),
          shell: s,
          store,
        });
      },
    }),
  );

  disposers.push(
    host.registerView({
      id: "gui-search-panel",
      slot: "inspector",
      title: messages.searchTitle,
      order: 67,
      render(container, ctx) {
        const s = (ctx?.shell ?? shell) as ShellLike;
        return renderSearchPanel(container, {
          api: createCommandsSearchApi(s),
          shell: s,
        });
      },
    }),
  );

  if (typeof host.registerPaletteAction === "function") {
    disposers.push(
      host.registerPaletteAction({
        id: "commands.open",
        label: messages.paletteTitle,
        category: "Commands",
        keywords: "command menu palette actions mod+k ctrl+k",
        run: () => openOverlay(),
      }),
    );
    disposers.push(
      host.registerPaletteAction({
        id: "commands.keys",
        label: messages.keysTitle,
        category: "Commands",
        keywords: "shortcuts keybindings rebind keys",
        run: () => {
          shell.setState?.({ activeInspectorTab: PLUGIN_ID });
        },
      }),
    );
    disposers.push(
      host.registerPaletteAction({
        id: "search.open",
        label: messages.searchTitle,
        category: "Search",
        keywords: "search workspace files sessions find",
        run: () => {
          shell.setState?.({ activeInspectorTab: PLUGIN_ID });
        },
      }),
    );
  }

  if (typeof host.registerShortcutHelp === "function") {
    disposers.push(host.registerShortcutHelp("Commands", "Mod+K", "Open command menu"));
    disposers.push(host.registerShortcutHelp("Commands", "Mod+Shift+/", "Open keyboard shortcuts"));
    disposers.push(host.registerShortcutHelp("Search", "Mod+Shift+F", "Search workspace & sessions"));
  }

  host.onDispose(() => {
    closeOverlay();
    while (disposers.length) disposers.pop()?.();
  });
});
