// Entrypoint for the DSH web look-alike skin plugin (`@pig-roam/skin-dsh`).
// Registers:
//   - Skin `dsh.web` bound to harness `pig-dsh`
//   - Exact `--dsw-*` light and dark tokens + scoped CSS (adoptedStyleSheets for CSP safety)
//   - Three-column frame (`sidebar | center | rightbar`) with 280px sidebar, 56px rail <1024px,
//     overlay drawer <768px, drag resize handles, 76px header aligned with rightbar tab strip,
//     28px panel radius, and 0.5px hairline elevation strokes.
//   - PiG's own brand mark via `renderBrandMark` (zero upstream whale/trademark assets).

import {
  defineFacet,
  registerPaletteAction,
  registerShortcutHelp,
  registerSkin,
  type PiGRoamShell,
  type ViewContext,
} from "@pig-roam/app/v1/web";
import { renderConversation } from "./conversation";
import {
  renderPluginsPage,
  renderRightSidebar,
  renderSettingsModal,
  renderShortcutsModal,
} from "./panels";
import { renderSidebar } from "./sidebar";
import { DshStore, eachFrame } from "./state";
import { DSH_CSS } from "./styles";
import { disposeAllTerminals } from "./terminal";
import { DSH_DARK_TOKENS, DSH_LIGHT_TOKENS, HARNESS_ID, SKIN_ID } from "./tokens";
function buildFontFaceCss(shell: PiGRoamShell): string {
  const url = (file: string) =>
    typeof shell.pluginAssetUrl === "function"
      ? shell.pluginAssetUrl("@pig-roam/skin-dsh", file)
      : `/plugins/@pig-roam/skin-dsh/assets/${file}`;
  return `
@font-face { font-family: 'Montserrat'; font-style: normal; font-weight: 300; font-display: swap; src: url("${url("montserrat-light.woff2")}") format('woff2'); }
@font-face { font-family: 'Montserrat'; font-style: normal; font-weight: 400; font-display: swap; src: url("${url("montserrat-regular.woff2")}") format('woff2'); }
@font-face { font-family: 'Montserrat'; font-style: normal; font-weight: 500; font-display: swap; src: url("${url("montserrat-medium.woff2")}") format('woff2'); }
`;
}
function syncBodyThemeAttr(theme: "dark" | "light"): void {
  if (typeof document === "undefined") return;
  if (theme === "dark") {
    document.body.setAttribute("data-ds-dark-theme", "");
  } else {
    document.body.removeAttribute("data-ds-dark-theme");
  }
}

function attachColumnResize(
  handle: HTMLElement,
  side: "sidebar" | "rightbar",
  store: DshStore
): void {
  handle.onpointerdown = (ev: PointerEvent) => {
    if (ev.button !== 0) return;
    ev.preventDefault();
    handle.setPointerCapture(ev.pointerId);
    const startX = ev.clientX;
    const startSidebar = store.get().sidebarWidth;
    const startRightPct = store.get().rightbarWidthPct;

    const onMove = (m: PointerEvent) => {
      const dx = m.clientX - startX;
      if (side === "sidebar") {
        const next = Math.max(264, Math.min(420, Math.round(startSidebar + dx)));
        store.set({ sidebarWidth: next });
      } else {
        const vw = Math.max(800, window.innerWidth);
        const startPx = (startRightPct / 100) * vw;
        const nextPx = Math.max(300, Math.min(vw * 0.7, startPx - dx));
        store.set({ rightbarWidthPct: Math.round((nextPx / vw) * 100) });
      }
    };
    const onUp = () => {
      handle.removeEventListener("pointermove", onMove);
      handle.removeEventListener("pointerup", onUp);
      handle.removeEventListener("pointercancel", onUp);
    };
    handle.addEventListener("pointermove", onMove);
    handle.addEventListener("pointerup", onUp);
    handle.addEventListener("pointercancel", onUp);
  };
}

function renderShell(el: HTMLElement, ctx: ViewContext, store: DshStore): () => void {
  const shell: PiGRoamShell = ctx.shell;
  let lastViewportBucket = "";

  const computeBucket = (vw: number): "drawer" | "rail" | "wide" => {
    if (vw < 768) return "drawer";
    if (vw < 1024) return "rail";
    return "wide";
  };

  const titleBefore = document.title;
  const paint = () => {
    frame.cancel();
    const shellState = shell.getState();
    const ui = store.get();
    syncBodyThemeAttr(shellState.theme);
    if (typeof document !== "undefined") {
      const activeSess = (shellState.sessions || []).find(
        (s) => s.id === shellState.activeSessionId || s.id === shellState.activeDurableId
      );
      const baseTitle = ui.activeMainPanel === "plugins"
        ? "Plugins"
        : !ui.forceBlankHero && activeSess?.title
          ? activeSess.title
          : "New Session";
      document.title = `${baseTitle} — PiG DSH`;
    }
    const vw = typeof window !== "undefined" ? window.innerWidth : 1440;
    const bucket = computeBucket(vw);
    const isDrawer = bucket === "drawer";
    if (bucket !== lastViewportBucket) {
      lastViewportBucket = bucket;
      if (bucket === "rail" && !ui.sidebarCollapsed) {
        store.set({ sidebarCollapsed: true });
        return;
      }
    }

    const sidebarTrack = isDrawer
      ? 0
      : ui.sidebarCollapsed
        ? 56
        : Math.max(264, Math.min(420, ui.sidebarWidth));

    const desiredRightPx = Math.round((ui.rightbarWidthPct / 100) * vw);
    const canFitRightTrack = !isDrawer && vw - sidebarTrack - 400 >= 300;
    const rightTrack = ui.rightbarOpen && canFitRightTrack ? Math.max(300, Math.min(Math.round(vw * 0.7), desiredRightPx)) : 0;

    el.innerHTML = "";
    const root = document.createElement("div");
    root.className = "dsh-shell";
    root.dataset.dshSkinRoot = "true";
    root.dataset.sidebarDrawer = isDrawer ? "true" : "false";
    root.dataset.drawerOpen = ui.sidebarDrawerOpen ? "true" : "false";
    root.style.setProperty("--dsh-col-sidebar", `${sidebarTrack}px`);
    root.style.setProperty("--dsh-col-rightbar", `${rightTrack}px`);
    root.style.setProperty("--dsh-content-font-size", `${ui.contentFontSize}px`);

    // Mobile drawer mask
    if (isDrawer) {
      const mask = document.createElement("div");
      mask.className = "dsh-drawer-mask";
      mask.onclick = () => store.set({ sidebarDrawerOpen: false });
      root.appendChild(mask);
    }

    // Left Sidebar column
    const sidebarEl = document.createElement("aside");
    renderSidebar(sidebarEl, shell, shellState, store, isDrawer);
    root.appendChild(sidebarEl);

    // Left drag handle (desktop expanded only)
    if (!isDrawer && !ui.sidebarCollapsed) {
      const leftHandle = document.createElement("div");
      leftHandle.className = "dsh-col-handle";
      leftHandle.style.left = `${sidebarTrack}px`;
      attachColumnResize(leftHandle, "sidebar", store);
      root.appendChild(leftHandle);
    }

    // Center column (Conversation or global Plugins / Schedules panel)
    const centerEl = document.createElement("main");
    centerEl.className = "dsh-center-col";
    if (ui.activeMainPanel === "plugins") {
      renderPluginsPage(centerEl, shell, shellState, store);
    } else {
      renderConversation(centerEl, shell, shellState, store, isDrawer);
    }
    root.appendChild(centerEl);

    // Right drag handle
    if (rightTrack > 0) {
      const rightHandle = document.createElement("div");
      rightHandle.className = "dsh-col-handle";
      rightHandle.style.left = `${vw - rightTrack}px`;
      attachColumnResize(rightHandle, "rightbar", store);
      root.appendChild(rightHandle);
    }

    // Right Sidebar docking column
    const rightEl = document.createElement("aside");
    renderRightSidebar(rightEl, shell, shellState, store, isDrawer);
    root.appendChild(rightEl);

    // Overlays
    renderSettingsModal(root, shell, shellState, store);
    renderShortcutsModal(root, store);

    if (ui.toastMessage) {
      const toast = document.createElement("div");
      toast.className = "dsh-toast";
      toast.setAttribute("role", "status");
      toast.textContent = ui.toastMessage;
      root.appendChild(toast);
    }

    el.appendChild(root);
  };

  const frame = eachFrame(paint);
  const unsubShell = shell.subscribe(frame.request);
  const unsubStore = store.subscribe(paint);

  if (typeof shell.listTerminals === "function") {
    void shell.listTerminals().then((res) => {
      if (res && typeof res.supported === "boolean") {
        store.set({ terminalSupported: res.supported });
      }
    }).catch(() => {});
  }
  const refreshProjectsAndWorktrees = () => {
    if (typeof shell.listProjects === "function") {
      void shell.listProjects().then((projects) => {
        if (Array.isArray(projects)) store.set({ projects });
      }).catch(() => {});
    }
    if (typeof shell.listWorktrees === "function") {
      const cwd = shell.getState().cwd;
      void shell.listWorktrees(cwd || undefined).then((worktrees) => {
        if (Array.isArray(worktrees)) store.set({ worktrees });
      }).catch(() => {});
    }
  };
  refreshProjectsAndWorktrees();

  const onResize = () => paint();
  window.addEventListener("resize", onResize);
  // Web-honourable keyboard shortcuts matching DSH web defaults
  const onKeyDown = (ev: KeyboardEvent) => {
    const mod = ev.metaKey || ev.ctrlKey;
    const ui = store.get();
    if (ev.key === "Escape") {
      if (ui.settingsOpen) {
        ev.preventDefault();
        store.set({ settingsOpen: false });
      } else if (ui.shortcutsOpen) {
        ev.preventDefault();
        store.set({ shortcutsOpen: false });
      } else if (ui.footerMoreOpen) {
        store.set({ footerMoreOpen: false });
      }
      return;
    }
    if (!mod) return;

    if (ev.altKey && ev.code === "KeyB") {
      ev.preventDefault();
      store.set({ sidebarCollapsed: !ui.sidebarCollapsed });
    } else if (ev.shiftKey && ev.code === "KeyB") {
      ev.preventDefault();
      store.set({ rightbarOpen: !ui.rightbarOpen });
    } else if (ev.altKey && ev.code === "KeyN") {
      ev.preventDefault();
      store.set({ activeMainPanel: "conversation", forceBlankHero: true });
    } else if (ev.altKey && ev.code === "KeyK") {
      ev.preventDefault();
      store.set({ sidebarCollapsed: false, searchOpen: true });
    } else if (ev.altKey && ev.code === "KeyP") {
      ev.preventDefault();
      store.openRightTab("files", "Files");
    } else if (ev.altKey && ev.code === "Comma") {
      ev.preventDefault();
      store.set({ settingsOpen: !ui.settingsOpen });
    } else if (ev.shiftKey && ev.code === "KeyF") {
      ev.preventDefault();
      if (ui.rightbarOpen) store.set({ rightbarFullscreen: !ui.rightbarFullscreen });
    } else if (ev.shiftKey && ev.code === "KeyT") {
      ev.preventDefault();
      if (ui.terminalSupported) store.openRightTab("terminal", "Terminal");
    } else if (ev.key === "/") {
      ev.preventDefault();
      store.set({ shortcutsOpen: !ui.shortcutsOpen });
    }
  };
  window.addEventListener("keydown", onKeyDown);

  paint();

  const onInteractiveEvent = () => paint();
  window.addEventListener("pig-roam:interactive-request", onInteractiveEvent);
  window.addEventListener("pig-roam:interactive-resolved", onInteractiveEvent);

  return () => {
    unsubShell();
    unsubStore();
    frame.cancel();
    disposeAllTerminals(shell);
    window.removeEventListener("resize", onResize);
    window.removeEventListener("keydown", onKeyDown);
    window.removeEventListener("pig-roam:interactive-request", onInteractiveEvent);
    window.removeEventListener("pig-roam:interactive-resolved", onInteractiveEvent);
    document.body.removeAttribute("data-ds-dark-theme");
    document.title = titleBefore;
  };
}

export default defineFacet((host) => {
  const store = new DshStore();
  const fullCss = buildFontFaceCss(host.shell) + DSH_CSS;

  const unregisterSkin = registerSkin({
    id: SKIN_ID,
    label: "DSH Web",
    description: "Unofficial look-alike skin of the DSH web GUI layout, bound to pig-dsh",
    harnessId: HARNESS_ID,
    tokens: {
      light: DSH_LIGHT_TOKENS,
      dark: DSH_DARK_TOKENS,
    },
    css: fullCss,
    slots: {
      chrome(el, ctx) {
        el.setAttribute("data-dsh-chrome-slot", "true");
        el.innerHTML = "";
        const hiddenAnchor = document.createElement("span");
        hiddenAnchor.style.display = "none";
        ctx.shell.renderBrandMark(hiddenAnchor, { compact: true });
        el.appendChild(hiddenAnchor);
      },
      layout(el, ctx) {
        return renderShell(el, ctx, store);
      },
    },
    routes: [
      {
        id: "dsh-plugins",
        label: "DSH Plugins",
        render(el, ctx) {
          renderPluginsPage(el, ctx.shell, ctx.state, store);
        },
      },
    ],
  });
  const disposers = [
    unregisterSkin,
    registerPaletteAction({
      id: "dsh.open-settings",
      label: "DSH: Open Settings",
      category: "DSH Skin",
      shortcut: "⌥⌘,",
      keywords: "dsh settings appearance developer tools",
      run: () => store.set({ settingsOpen: true }),
    }),
    registerPaletteAction({
      id: "dsh.toggle-right-sidebar",
      label: "DSH: Toggle Right Sidebar",
      category: "DSH Skin",
      shortcut: "⇧⌘B",
      keywords: "dsh right sidebar files preview diff terminal",
      run: () => store.set({ rightbarOpen: !store.get().rightbarOpen }),
    }),
    registerPaletteAction({
      id: "dsh.open-terminal",
      label: "DSH: Open Terminal Tab",
      category: "DSH Skin",
      keywords: "dsh terminal shell pty",
      run: () => {
        if (store.get().terminalSupported) {
          store.openRightTab("terminal", "Terminal");
        }
      },
    }),
    registerPaletteAction({
      id: "dsh.toggle-trajectory",
      label: "DSH: Toggle Trajectory View",
      category: "DSH Skin",
      keywords: "dsh trajectory developer ledger",
      run: () =>
        store.set({
          developerTools: true,
          activeViewTab: store.get().activeViewTab === "trajectory" ? "chat" : "trajectory",
        }),
    }),
    registerShortcutHelp("DSH Web Skin", "⌘⌥B", "Toggle left sidebar"),
    registerShortcutHelp("DSH Web Skin", "⌘⇧B", "Toggle right sidebar"),
    registerShortcutHelp("DSH Web Skin", "⌘⌥,", "Open Settings"),
    registerShortcutHelp("DSH Web Skin", "⌘/", "Keyboard shortcuts"),
  ];

  return () => {
    for (const d of disposers) d();
  };
});
