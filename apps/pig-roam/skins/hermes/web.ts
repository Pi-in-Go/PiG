// Entrypoint for the Hermes Desktop look-alike skin plugin (`@pig-roam/skin-hermes`).
// Registers:
//   - Skin `hermes.desktop` bound to harness `pig-hermes`
//   - Default `nous` theme tokens (dark & light) + full layout CSS
//   - `chrome` slot (34px titlebar with PiG brand mark, sidebar toggles, session header, layout & settings controls)
//   - `layout` slot (3-column split workspace: left sessions sidebar | chat + bottom terminal | right files/review/preview rail + 20px statusbar + overlays)
//   - Workspace routes: `hermes-capabilities`, `hermes-messaging`, `hermes-artifacts`
//   - Palette actions and shortcut help entries

import {
  defineFacet,
  escapeHtml,
  registerPaletteAction,
  registerShortcutHelp,
  registerSkin,
  renderBrandMark,
  type PiGRoamShell,
  type ViewContext,
} from "@pig-roam/app/v1/web";
import { renderChatPane } from "./chat";
import { ICONS } from "./icons";
import { attachKeybinds, renderOverlays, WEB_KEYBINDS } from "./overlays";
import { renderLeftSidebar, renderRightRail } from "./panes";
import { createHermesStore, eachFrame, type HermesStore } from "./state";
import { createTerminalDeckController } from "./terminal";
import { HERMES_SKIN_CSS } from "./styles";
import { HARNESS_ID, NOUS_DARK_TOKENS, NOUS_LIGHT_TOKENS, SKIN_ID, THEME_PRESETS } from "./tokens";
function buildFontFaceCss(shell: PiGRoamShell): string {
  if (typeof shell.pluginAssetUrl !== "function") return "";
  const reg = shell.pluginAssetUrl("@pig-roam/skin-hermes", "JetBrainsMono-Regular.woff2");
  const bold = shell.pluginAssetUrl("@pig-roam/skin-hermes", "JetBrainsMono-Bold.woff2");
  const ital = shell.pluginAssetUrl("@pig-roam/skin-hermes", "JetBrainsMono-Italic.woff2");
  return `
@font-face {
  font-family: 'JetBrains Mono';
  src: url('${reg}') format('woff2');
  font-weight: 400;
  font-style: normal;
  font-display: swap;
}
@font-face {
  font-family: 'JetBrains Mono';
  src: url('${bold}') format('woff2');
  font-weight: 700;
  font-style: normal;
  font-display: swap;
}
@font-face {
  font-family: 'JetBrains Mono';
  src: url('${ital}') format('woff2');
  font-weight: 400;
  font-style: italic;
  font-display: swap;
}
`;
}

function applyPresetTokens(presetId: string, theme: "dark" | "light") {
  const preset = THEME_PRESETS.find((p) => p.id === presetId) || THEME_PRESETS[0];
  const map = theme === "light" ? preset.light : preset.dark;
  const rootStyle = document.documentElement.style;
  for (const [k, v] of Object.entries(map)) {
    rootStyle.setProperty(k, v);
  }
}

// Declarations on the root outrank every stylesheet, so they must not outlive the skin.
function clearPresetTokens() {
  const rootStyle = document.documentElement.style;
  for (const preset of THEME_PRESETS) {
    for (const k of [...Object.keys(preset.light), ...Object.keys(preset.dark)]) rootStyle.removeProperty(k);
  }
}

function formatElapsedDuration(elapsedMs: number): string {
  const totalSeconds = Math.max(0, Math.floor(elapsedMs / 1000));
  const seconds = totalSeconds % 60;
  const minutes = Math.floor(totalSeconds / 60) % 60;
  const hours = Math.floor(totalSeconds / 3600);
  const ss = String(seconds).padStart(2, "0");
  const mm = String(minutes).padStart(2, "0");
  return hours > 0 ? `${hours}:${mm}:${ss}` : `${minutes}:${ss}`;
}

function compactCount(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}k`;
  return String(Math.round(n));
}

let statusbarTimerHandle: number | null = null;

function renderStatusbar(
  el: HTMLElement,
  shell: PiGRoamShell,
  store: HermesStore
): void {
  const s = store.get();
  const st = shell.getState();
  el.innerHTML = "";
  el.className = "hd-statusbar";
  el.setAttribute("data-hermes-statusbar", "1");
  el.setAttribute("data-visible", String(s.statusbarVisible));

  const hidden = new Set(s.hiddenStatusbarIds);
  const left = document.createElement("div");
  left.className = "hd-sb-side";

  const right = document.createElement("div");
  right.className = "hd-sb-side";

  // Left statusbar items matching upstream: Command Center icon (⌘) + Backend status (ready / offline)
  const ccBtn = document.createElement("button");
  ccBtn.type = "button";
  ccBtn.className = "hd-sb-item";
  ccBtn.title = "Command Center (⌘.)";
  ccBtn.innerHTML = ICONS.command(12);
  ccBtn.onclick = () => store.set({ overlay: "command-center" });
  left.appendChild(ccBtn);

  if (!hidden.has("gateway")) {
    const gwBtn = document.createElement("button");
    gwBtn.type = "button";
    gwBtn.className = "hd-sb-item";
    const hObj = (st.harnesses || []).find((h) => h.id === st.activeHarness);
    const ready = !st.missingHarness && Boolean(hObj && (hObj.available ?? Boolean(hObj.binaryPath)));
    gwBtn.style.color = ready ? "var(--ui-text-tertiary)" : "var(--dt-destructive)";
    gwBtn.innerHTML = `${ready ? ICONS.activity(12) : ICONS.alert(12)}<span>Backend</span><span class="hd-text-quat">${
      ready ? "ready" : "offline"
    }</span>`;
    gwBtn.title = ready ? `Backend ready (${st.activeHarness})` : "Backend offline";
    gwBtn.onclick = () => store.set({ overlay: "command-center" });
    left.appendChild(gwBtn);
  }

  if (st.cwd) {
    const cwdBtn = document.createElement("button");
    cwdBtn.type = "button";
    cwdBtn.className = "hd-sb-item";
    const base = st.cwd.split(/[\\/]/).filter(Boolean).pop() || st.cwd;
    cwdBtn.innerHTML = `${ICONS.folder(11)}<span>${escapeHtml(base)}</span>`;
    cwdBtn.title = st.cwd;
    cwdBtn.onclick = () => {
      navigator.clipboard?.writeText(st.cwd).catch(() => {});
      store.notify(`Copied workspace path: ${st.cwd}`);
    };
    left.appendChild(cwdBtn);
  }

  // Right statusbar items: streaming indicator + real contextUsage + real sessionTokens + sessionTimer + harness version
  if (st.streaming) {
    const runItem = document.createElement("span");
    runItem.className = "hd-sb-item";
    runItem.style.color = "var(--dt-primary)";
    runItem.innerHTML = `${ICONS.clock(11)}<span>Streaming…</span>`;
    right.appendChild(runItem);
  }

  // Ported from upstream use-statusbar-items.tsx:718-740 & context-usage-panel.tsx:27-98
  // Rendered strictly when the active harness reports real numeric contextUsage (used >= 0 && window > 0).
  if (
    st.contextUsage &&
    typeof st.contextUsage.used === "number" &&
    st.contextUsage.used >= 0 &&
    typeof st.contextUsage.window === "number" &&
    st.contextUsage.window > 0 &&
    !hidden.has("context-usage")
  ) {
    const pct = Math.max(0, Math.min(100, Math.round((st.contextUsage.used / st.contextUsage.window) * 100)));
    const filled = Math.round((pct / 100) * 10);
    const bar = `${"█".repeat(filled)}${"░".repeat(10 - filled)}`;
    const ctxBtn = document.createElement("button");
    ctxBtn.type = "button";
    ctxBtn.className = "hd-sb-item";
    ctxBtn.setAttribute("data-hermes-sb-context-usage", "1");
    ctxBtn.title = `Context usage: ${st.contextUsage.used.toLocaleString()} / ${st.contextUsage.window.toLocaleString()} (${pct}%)`;
    ctxBtn.innerHTML = `<span>${escapeHtml(compactCount(st.contextUsage.used))}/${escapeHtml(compactCount(st.contextUsage.window))}</span><span class="hd-text-quat">[${bar}] ${pct}%</span>`;
    ctxBtn.onclick = (e) => {
      const rect = ctxBtn.getBoundingClientRect();
      const items = [
        {
          id: "ctx-summary",
          label: `${st.contextUsage!.used.toLocaleString()} / ${st.contextUsage!.window.toLocaleString()} (${pct}%)`,
          onSelect: () => {},
        },
        ...(st.activeDurableId && typeof shell.compactSession === "function"
          ? [
              { id: "ctx-sep", label: "", separator: true },
              {
                id: "ctx-compact",
                label: "Compact conversation",
                onSelect: () => {
                  shell
                    .compactSession(st.activeDurableId!)
                    .then(() => store.notify("Session compacted"))
                    .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
                },
              },
            ]
          : []),
      ];
      store.set({
        contextMenu: {
          x: Math.max(8, rect.left - 80),
          y: Math.max(12, rect.top - 72),
          items,
        },
      });
      e.stopPropagation();
    };
    right.appendChild(ctxBtn);
  }

  if (st.sessionTokens && !hidden.has("tokens")) {
    const tin = (st.sessionTokens.input || 0) + (st.sessionTokens.cacheRead || 0);
    const tout = st.sessionTokens.output || 0;
    if (tin > 0 || tout > 0) {
      const tokSpan = document.createElement("span");
      tokSpan.className = "hd-sb-item";
      tokSpan.setAttribute("data-hermes-sb-tokens", "1");
      tokSpan.title = "Cumulative session tokens reported by harness";
      tokSpan.textContent = `${(tin + tout).toLocaleString()} tok`;
      right.appendChild(tokSpan);
    }
  }

  // Ported from upstream use-statusbar-items.tsx:760-767 & lib/statusbar.tsx:78-88 (`LiveDuration`)
  // Driven strictly by ShellState.sessionStartedAt; omitted when absent.
  if (statusbarTimerHandle !== null) {
    window.clearInterval(statusbarTimerHandle);
    statusbarTimerHandle = null;
  }
  const startedMs = st.sessionStartedAt ? Date.parse(st.sessionStartedAt) : NaN;
  if (Number.isFinite(startedMs) && !hidden.has("session-timer")) {
    const timerSpan = document.createElement("span");
    timerSpan.className = "hd-sb-item";
    timerSpan.setAttribute("data-hermes-sb-session-timer", "1");
    timerSpan.title = `Session started ${new Date(startedMs).toLocaleString()}`;
    const durEl = document.createElement("span");
    durEl.className = "hd-text-quat";
    durEl.textContent = formatElapsedDuration(Date.now() - startedMs);
    timerSpan.innerHTML = `${ICONS.clock(11)}<span>Session</span>`;
    timerSpan.appendChild(durEl);
    right.appendChild(timerSpan);
    statusbarTimerHandle = window.setInterval(() => {
      if (!durEl.isConnected) {
        if (statusbarTimerHandle !== null) {
          window.clearInterval(statusbarTimerHandle);
          statusbarTimerHandle = null;
        }
        return;
      }
      durEl.textContent = formatElapsedDuration(Date.now() - startedMs);
    }, 1000);
  }

  const activeH = (st.harnesses || []).find((h) => h.id === st.activeHarness);
  if (activeH?.version) {
    const verSpan = document.createElement("span");
    verSpan.className = "hd-sb-item";
    verSpan.style.cursor = "default";
    verSpan.textContent = `${activeH.id} ${activeH.version}`;
    right.appendChild(verSpan);
  }
  el.oncontextmenu = (e) => {
    e.preventDefault();
    const toggleItem = (id: string) => {
      const cur = store.get().hiddenStatusbarIds;
      store.set({
        hiddenStatusbarIds: cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id],
      });
    };
    store.set({
      contextMenu: {
        x: e.clientX,
        y: Math.max(12, e.clientY - 140),
        items: [
          { id: "sb-gw", label: "Show Backend Status", checked: !hidden.has("gateway"), onSelect: () => toggleItem("gateway") },
          { id: "sb-ctx", label: "Show Context Usage", checked: !hidden.has("context-usage"), onSelect: () => toggleItem("context-usage") },
          { id: "sb-timer", label: "Show Session Timer", checked: !hidden.has("session-timer"), onSelect: () => toggleItem("session-timer") },
          { id: "sb-sep", label: "", separator: true },
          { id: "sb-hide", label: "Hide Statusbar (⌘⇧S)", onSelect: () => store.set({ statusbarVisible: false }) },
        ],
      },
    });
  };

  el.append(left, right);
}
function attachHorizontalSash(
  sash: HTMLElement,
  side: "left" | "right",
  store: HermesStore
): void {
  sash.onmousedown = (e) => {
    e.preventDefault();
    const startX = e.clientX;
    const startW = side === "left" ? store.get().leftWidth : store.get().rightWidth;
    const flipped = store.get().panesFlipped;
    const onMove = (ev: MouseEvent) => {
      const dx = ev.clientX - startX;
      const delta = (side === "left" ? dx : -dx) * (flipped ? -1 : 1);
      if (side === "left") {
        store.set({ leftWidth: Math.max(237, Math.min(360, startW + delta)) });
      } else {
        store.set({ rightWidth: Math.max(160, Math.min(420, startW + delta)) });
      }
    };
    const onUp = () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  };
}

function renderWorkspaceSubpage(
  el: HTMLElement,
  title: string,
  subtitle: string,
  bodyHtml: string,
  shell: PiGRoamShell
): void {
  el.innerHTML = "";
  const wrap = document.createElement("div");
  wrap.style.cssText =
    "max-width:75rem;margin:0 auto;width:100%;padding:24px clamp(1.25rem,4vw,4rem);box-sizing:border-box;display:flex;flex-direction:column;gap:14px;";
  const top = document.createElement("div");
  top.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:12px;";
  top.innerHTML = `<div><h2 class="hd-subpage-h2">${escapeHtml(title)}</h2><p class="hd-subpage-p">${escapeHtml(
    subtitle
  )}</p></div>`;
  const backBtn = document.createElement("button");
  backBtn.type = "button";
  backBtn.className = "hd-btn";
  backBtn.textContent = "Back to Chat";
  backBtn.onclick = () => shell.setRoute("coding");
  top.appendChild(backBtn);

  const card = document.createElement("div");
  card.style.cssText =
    "padding:14px 16px;border:1px solid var(--dt-border);border-radius:6px;background:var(--dt-card);font-size:0.8rem;";
  card.innerHTML = bodyHtml;

  wrap.append(top, card);
  el.appendChild(wrap);
}

export default defineFacet((host) => {
  const store = createHermesStore();
  const disposers: Array<() => void> = [];
  const fullCss = buildFontFaceCss(host.shell) + HERMES_SKIN_CSS;
  for (const kb of WEB_KEYBINDS) {
    disposers.push(registerShortcutHelp(kb.group, kb.keys, kb.label));
  }

  disposers.push(
    registerPaletteAction({
      id: "hermes.openPalette",
      label: "PiG Skin: Command Palette",
      category: "Skin",
      shortcut: "⌘K",
      run: () => store.set({ overlay: "palette", palettePage: "root", paletteQuery: "" }),
    }),
    registerPaletteAction({
      id: "hermes.openSettings",
      label: "PiG Skin: Open Settings",
      category: "Skin",
      shortcut: "⌘,",
      run: () => store.set({ overlay: "settings" }),
    }),
    registerPaletteAction({
      id: "hermes.resetLayout",
      label: "PiG Skin: Reset Layout to Default",
      category: "Skin",
      run: () => store.applyPreset("default"),
    })
  );

  const disposeSkin = registerSkin({
    id: SKIN_ID,
    label: "Hermes Desktop",
    description: "Unofficial Hermes Desktop look-alike skin bound to pig-hermes (default nous theme, dark & light)",
    harnessId: HARNESS_ID,
    tokens: {
      dark: NOUS_DARK_TOKENS,
      light: NOUS_LIGHT_TOKENS,
    },
    css: fullCss,
    slots: {
      chrome(el: HTMLElement, ctx: ViewContext) {
        const { shell } = ctx;
        const render = () => {
          frame.cancel();
          const s = store.get();
          const st = shell.getState();
          applyPresetTokens(s.presetId, st.theme);

          el.innerHTML = "";
          const bar = document.createElement("header");
          bar.className = "hd-titlebar";
          bar.setAttribute("data-hermes-titlebar", "1");

          // Left zone aligned above sidebar (260px): left sidebar toggle button
          const leftZone = document.createElement("div");
          leftZone.className = "hd-tb-left-zone";
          leftZone.setAttribute("data-collapsed", String(!s.leftOpen));
          leftZone.style.setProperty("--hd-left-width", `${s.leftWidth}px`);

          const leftBtn = document.createElement("button");
          leftBtn.type = "button";
          leftBtn.className = "hd-tb-btn";
          leftBtn.setAttribute("data-active", String(s.leftOpen));
          leftBtn.setAttribute("data-hermes-toggle-left", "1");
          leftBtn.title = "Toggle Left Sidebar (⌘B)";
          leftBtn.innerHTML = ICONS.sidebarLeft(14);
          leftBtn.onclick = () => store.set({ leftOpen: !store.get().leftOpen });
          leftZone.appendChild(leftBtn);

          // Session tab strip starting at sidebar's right edge (NEW SESSION tab + underline + `+`)
          const tabStrip = document.createElement("div");
          tabStrip.className = "hd-tb-tabs";
          tabStrip.setAttribute("data-hermes-tab-strip", "1");

          const activeTitle =
            st.activeSessionTitle ||
            (st.durableConversations || []).find((d) => d.id === st.activeDurableId)?.title ||
            "New session";
          const sessionTab = document.createElement("button");
          sessionTab.type = "button";
          sessionTab.className = "hd-pane-tab";
          sessionTab.setAttribute("data-active", "true");
          sessionTab.setAttribute("data-hermes-session-header", "1");
          sessionTab.textContent = activeTitle;
          sessionTab.onclick = () => shell.setRoute("coding");
          tabStrip.appendChild(sessionTab);

          const addTabBtn = document.createElement("button");
          addTabBtn.type = "button";
          addTabBtn.className = "hd-tb-btn";
          addTabBtn.style.alignSelf = "center";
          addTabBtn.title = "New session tab";
          addTabBtn.innerHTML = ICONS.plus(13);
          addTabBtn.onclick = () => {
            shell.createDurableConversation({ title: "New session", cwd: st.cwd, model: st.activeModel });
            shell.setRoute("coding");
          };
          tabStrip.appendChild(addTabBtn);

          // Right cluster: exact 4 upstream icon buttons (Settings, Layout, Swap Sides, Right Sidebar)
          const rightCluster = document.createElement("div");
          rightCluster.className = "hd-tb-cluster";

          const settingsBtn = document.createElement("button");
          settingsBtn.type = "button";
          settingsBtn.className = "hd-tb-btn";
          settingsBtn.setAttribute("data-hermes-settings-btn", "1");
          settingsBtn.title = "Open Settings (⌘,)";
          settingsBtn.innerHTML = ICONS.settings(14);
          settingsBtn.onclick = () => store.set({ overlay: "settings" });

          const layoutBtn = document.createElement("button");
          layoutBtn.type = "button";
          layoutBtn.className = "hd-tb-btn";
          layoutBtn.setAttribute("data-active", "false");
          layoutBtn.title = "Layout presets (⌘-Click to reset)";
          layoutBtn.innerHTML = ICONS.layout(14);
          layoutBtn.onclick = (e) => {
            if (e.metaKey || e.ctrlKey) {
              store.applyPreset("default");
              store.notify("Layout reset to default");
              return;
            }
            const rect = layoutBtn.getBoundingClientRect();
            store.set({
              contextMenu: {
                x: Math.max(8, rect.right - 180),
                y: rect.bottom + 4,
                items: [
                  { id: "lay-def", label: "Preset: Default", checked: s.layoutPreset === "default", onSelect: () => store.applyPreset("default") },
                  { id: "lay-foc", label: "Preset: Focus", checked: s.layoutPreset === "focus", onSelect: () => store.applyPreset("focus") },
                  ...(s.terminalSupported
                    ? [
                        { id: "lay-cod", label: "Preset: Code", checked: s.layoutPreset === "code", onSelect: () => store.applyPreset("code") },
                        { id: "lay-ful", label: "Preset: Full", checked: s.layoutPreset === "full", onSelect: () => store.applyPreset("full") },
                      ]
                    : []),
                  { id: "lay-bas", label: "Preset: Basic", checked: s.layoutPreset === "basic", onSelect: () => store.applyPreset("basic") },
                ],
              },
            });
            e.stopPropagation();
          };

          const flipBtn = document.createElement("button");
          flipBtn.type = "button";
          flipBtn.className = "hd-tb-btn";
          flipBtn.title = "Swap Sidebar Sides (⌘\\)";
          flipBtn.innerHTML = ICONS.swapSides(14);
          flipBtn.onclick = () => store.set({ panesFlipped: !store.get().panesFlipped });

          const rightBtn = document.createElement("button");
          rightBtn.type = "button";
          rightBtn.className = "hd-tb-btn";
          rightBtn.setAttribute("data-active", String(s.rightOpen));
          rightBtn.setAttribute("data-hermes-toggle-right", "1");
          rightBtn.title = "Toggle Right Sidebar (⌘J)";
          rightBtn.innerHTML = ICONS.sidebarRight(14);
          rightBtn.onclick = () => store.set({ rightOpen: !store.get().rightOpen });

          rightCluster.append(settingsBtn, layoutBtn, flipBtn, rightBtn);
          bar.append(leftZone, tabStrip, rightCluster);
          el.appendChild(bar);
        };

        const frame = eachFrame(render);
        render();
        const unsubShell = shell.subscribe(frame.request);
        const unsubStore = store.subscribe(render);
        return () => {
          frame.cancel();
          clearPresetTokens();
          unsubShell();
          unsubStore();
        };
      },

      layout(el: HTMLElement, ctx: ViewContext) {
        const { shell } = ctx;
        el.innerHTML = "";
        const shellEl = document.createElement("div");
        shellEl.className = "hd-shell";
        shellEl.setAttribute("data-hermes-shell", "1");

        const row = document.createElement("div");
        row.className = "hd-workspace-row";

        const leftAside = document.createElement("aside");
        const leftSash = document.createElement("div");
        leftSash.className = "hd-sash-v";
        attachHorizontalSash(leftSash, "left", store);

        const mainCol = document.createElement("main");
        mainCol.className = "hd-main-col";
        const mainContent = document.createElement("div");
        mainContent.style.cssText = "flex:1;min-height:0;display:flex;flex-direction:column;overflow:hidden;";

        const termSash = document.createElement("div");
        termSash.className = "hd-sash-h";
        termSash.onmousedown = (ev) => {
          ev.preventDefault();
          const startY = ev.clientY;
          const startH = store.get().terminalHeight;
          const onMove = (m: MouseEvent) => {
            const nextH = Math.max(100, Math.min(window.innerHeight * 0.6, startH - (m.clientY - startY)));
            store.set({ terminalHeight: Math.round(nextH) });
          };
          const onUp = () => {
            window.removeEventListener("mousemove", onMove);
            window.removeEventListener("mouseup", onUp);
          };
          window.addEventListener("mousemove", onMove);
          window.addEventListener("mouseup", onUp);
        };

        const termDeck = document.createElement("section");
        const termCtrl = createTerminalDeckController(shell, store);
        termCtrl.mount(termDeck);

        mainCol.append(mainContent, termSash, termDeck);
        const rightSash = document.createElement("div");
        rightSash.className = "hd-sash-v";
        attachHorizontalSash(rightSash, "right", store);
        const rightAside = document.createElement("aside");

        row.append(leftAside, leftSash, mainCol, rightSash, rightAside);

        const statusbar = document.createElement("footer");
        const overlayHost = document.createElement("div");
        overlayHost.setAttribute("data-hermes-overlay-host", "1");

        shellEl.append(row, statusbar, overlayHost);
        el.appendChild(shellEl);

        const applyPresetTheme = (presetId: string) => {
          store.set({ presetId });
          applyPresetTokens(presetId, shell.getState().theme);
        };

        const render = () => {
          frame.cancel();
          const s = store.get();
          const st = shell.getState();
          row.setAttribute("data-flipped", String(s.panesFlipped));
          leftSash.style.display = s.leftOpen ? "" : "none";
          rightSash.style.display = s.rightOpen ? "" : "none";
          const showTerm = s.terminalSupported && s.terminalOpen;
          termSash.style.display = showTerm ? "" : "none";
          termCtrl.sync(showTerm, s.terminalHeight, st.theme);

          renderLeftSidebar(leftAside, shell, st, store);
          renderRightRail(rightAside, shell, st, store);
          renderStatusbar(statusbar, shell, store);
          if (st.activeRoute === "hermes-capabilities") {
            renderWorkspaceSubpage(
              mainContent,
              "Capabilities",
              "Loaded PiG Roam plugins, harnesses, and tools",
              `<div><strong>Loaded plugins (${(st.loadedPlugins || []).length}):</strong> ${(st.loadedPlugins || [])
                .map((p) => `<code>${escapeHtml(p)}</code>`)
                .join(", ") || "none"}</div>
               <div class="hd-mt-8"><strong>Available harnesses (${(st.harnesses || []).length}):</strong> ${(st.harnesses || [])
                 .map((h) => `<code>${escapeHtml(h.id)}</code>`)
                 .join(", ") || "none"}</div>`,
              shell
            );
          } else if (st.activeRoute === "hermes-artifacts") {
            renderWorkspaceSubpage(
              mainContent,
              "Artifacts",
              "Workspace files and generated outputs",
              `<div>Workspace contains <strong>${(st.workspaceFiles || []).length}</strong> indexed files in <code>${escapeHtml(
                st.cwd || "."
              )}</code>.</div>`,
              shell
            );
          } else {
            renderChatPane(mainContent, shell, st, store);
          }

          renderOverlays(overlayHost, shell, st, store, applyPresetTheme);
        };

        const frame = eachFrame(render);
        render();
        if (typeof shell.listTerminals === "function") {
          shell
            .listTerminals()
            .then((info) => {
              if (info && typeof info.supported === "boolean") {
                store.set({ terminalSupported: info.supported });
              }
            })
            .catch(() => {
              store.set({ terminalSupported: false });
            });
        }
        const unsubShell = shell.subscribe(frame.request);
        const unsubStore = store.subscribe(render);
        const unsubKeys = attachKeybinds(shell, store);
        const onInteractive = () => render();
        window.addEventListener("pig-roam:interactive-request", onInteractive);
        window.addEventListener("pig-roam:interactive-resolved", onInteractive);
        return () => {
          frame.cancel();
          if (statusbarTimerHandle !== null) window.clearInterval(statusbarTimerHandle);
          statusbarTimerHandle = null;
          termCtrl.dispose();
          unsubShell();
          unsubStore();
          unsubKeys();
          window.removeEventListener("pig-roam:interactive-request", onInteractive);
          window.removeEventListener("pig-roam:interactive-resolved", onInteractive);
        };
      },
    },
    routes: [
      {
        id: "hermes-capabilities",
        label: "Capabilities",
        render(el, ctx) {
          renderWorkspaceSubpage(el, "Capabilities", "Plugins and harnesses", "", ctx.shell);
        },
      },
      {
        id: "hermes-artifacts",
        label: "Artifacts",
        render(el, ctx) {
          renderWorkspaceSubpage(el, "Artifacts", "Workspace artifacts", "", ctx.shell);
        },
      },
    ],
  });

  disposers.push(disposeSkin);
  return () => {
    for (const d of disposers) {
      try {
        d();
      } catch {
        // ignore cleanup errors
      }
    }
  };
});
