// Overlays for the Hermes Desktop skin:
// - Command Palette (Cmd+K / Cmd+P) with nested Theme & Mode pages
// - MRU Session Switcher (Ctrl+Tab / Ctrl+Shift+Tab + Ctrl+1..9)
// - Settings overlay (Cmd+,) with split nav, live search, and upstream tabs
// - Command Center overlay (Cmd+.)
// - Model Picker overlay
// - Unified Context Menu & Toast stack
// - Web-honorable keybind dispatcher (`keybinds.jsonl`)

import { escapeHtml, type PiGRoamShell, type ShellState } from "@pig-roam/app/v1/web";
import { ICONS } from "./icons";
import type { HermesStore, LayoutPreset, SettingsTab } from "./state";
import { THEME_PRESETS } from "./tokens";

export interface KeybindRow {
  group: string;
  keys: string;
  label: string;
  action: string;
}

export const WEB_KEYBINDS: KeybindRow[] = [
  { group: "Navigation", keys: "⌘K / ⌘P", label: "Open Command Palette", action: "nav.palette" },
  { group: "Navigation", keys: "⌘,", label: "Open Settings", action: "nav.settings" },
  { group: "Navigation", keys: "⌘.", label: "Open Command Center", action: "nav.commandCenter" },
  { group: "Navigation", keys: "⌘/", label: "Open Keybinds Settings", action: "nav.keybinds" },
  { group: "Sessions", keys: "⌘N / Alt+N", label: "New session", action: "session.new" },
  { group: "Sessions", keys: "⌃Tab", label: "Switch recent session (MRU)", action: "session.cycle" },
  { group: "Sessions", keys: "⌘⇧F", label: "Focus sidebar search", action: "session.search" },
  { group: "Sessions", keys: "⌘⇧B", label: "New git worktree", action: "workspace.newWorktree" },
  { group: "Sessions", keys: "⌘O", label: "Open project folder", action: "workspace.openFolder" },
  { group: "View", keys: "⌘B", label: "Toggle left sidebar", action: "view.toggleLeft" },
  { group: "View", keys: "⌘J", label: "Toggle right sidebar", action: "view.toggleRight" },
  { group: "View", keys: "⌘G", label: "Toggle Review pane", action: "view.toggleReview" },
  { group: "View", keys: "⌘⇧L", label: "Toggle Preview pane", action: "view.togglePreview" },
  { group: "View", keys: "⌘⇧S", label: "Toggle statusbar", action: "view.toggleStatusbar" },
  { group: "View", keys: "⌘\\", label: "Flip sidebar sides", action: "view.flipPanes" },
  { group: "View", keys: "⌘⇧\\", label: "Toggle layout edit mode", action: "view.layoutEdit" },
  { group: "View", keys: "⌃`", label: "Toggle bottom terminal deck", action: "view.toggleTerminal" },
  { group: "View", keys: "⌘F", label: "Find in transcript", action: "view.find" },
  { group: "View", keys: "⇧X", label: "Toggle dark / light mode", action: "view.toggleTheme" },
  { group: "Composer", keys: "⌘⇧M", label: "Open model picker", action: "composer.modelPicker" },
  { group: "Composer", keys: "/", label: "Focus composer", action: "composer.focus" },
];

const SETTINGS_NAV: Array<{ id: SettingsTab; label: string; group: string; icon: () => string }> = [
  { id: "model", label: "Model", group: "General", icon: () => ICONS.layers(14) },
  { id: "chat", label: "Chat", group: "General", icon: () => ICONS.message(14) },
  { id: "appearance", label: "Appearance", group: "General", icon: () => ICONS.sparkles(14) },
  { id: "workspace", label: "Workspace", group: "General", icon: () => ICONS.folder(14) },
  { id: "providers", label: "Providers", group: "Connections", icon: () => ICONS.activity(14) },
  { id: "gateways", label: "Gateways", group: "Connections", icon: () => ICONS.globe(14) },
  { id: "keys", label: "Tools & Keys", group: "System", icon: () => ICONS.shield(14) },
  { id: "sessions", label: "Sessions", group: "System", icon: () => ICONS.clock(14) },
  { id: "backup", label: "Backup & Transfer", group: "System", icon: () => ICONS.cloud(14) },
  { id: "keybinds", label: "Keybinds", group: "System", icon: () => ICONS.command(14) },
  { id: "plugins", label: "Plugins", group: "System", icon: () => ICONS.plug(14) },
  { id: "about", label: "About", group: "System", icon: () => ICONS.compass(14) },
];
export function renderOverlays(
  host: HTMLElement,
  shell: PiGRoamShell,
  shellState: ShellState,
  store: HermesStore,
  applyPresetTheme: (presetId: string) => void
): void {
  const s = store.get();
  host.innerHTML = "";

  // Context Menu
  if (s.contextMenu) {
    const catcher = document.createElement("div");
    catcher.style.cssText = "position:fixed;inset:0;z-index:214;";
    catcher.onmousedown = () => store.set({ contextMenu: null });

    const menu = document.createElement("div");
    menu.className = "hd-ctx-menu";
    menu.setAttribute("data-hermes-context-menu", "1");
    menu.style.left = `${Math.min(window.innerWidth - 200, Math.max(8, s.contextMenu.x))}px`;
    menu.style.top = `${Math.min(window.innerHeight - 220, Math.max(8, s.contextMenu.y))}px`;
    for (const item of s.contextMenu.items) {
      if (item.separator) {
        const sep = document.createElement("div");
        sep.style.cssText = "height:1px;background:var(--ui-stroke-tertiary);margin:3px 4px;";
        menu.appendChild(sep);
        continue;
      }
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "hd-ctx-item";
      btn.setAttribute("data-danger", String(Boolean(item.danger)));
      btn.innerHTML = `<span>${item.checked ? "✓ " : ""}${escapeHtml(item.label)}</span>${
        item.shortcut ? `<span class="hd-kbd">${escapeHtml(item.shortcut)}</span>` : ""
      }`;
      btn.onclick = () => {
        store.set({ contextMenu: null });
        item.onSelect?.();
      };
      menu.appendChild(btn);
    }
    host.append(catcher, menu);
  }

  // Toast stack
  if (s.toast) {
    const toast = document.createElement("div");
    toast.className = "hd-toast";
    toast.setAttribute("data-hermes-toast", "1");
    toast.textContent = s.toast.message;
    host.appendChild(toast);
  }

  if (!s.overlay) return;

  const backdrop = document.createElement("div");
  backdrop.className = "hd-overlay-backdrop";
  backdrop.setAttribute("data-hermes-overlay", s.overlay);
  if (s.overlay === "palette" || s.overlay === "switcher" || s.overlay === "model-picker" || s.overlay === "session-picker") {
    backdrop.setAttribute("data-hud", "true");
  }
  backdrop.onmousedown = (e) => {
    if (e.target === backdrop) store.set({ overlay: null });
  };

  if (s.overlay === "palette") {
    backdrop.appendChild(renderCommandPalette(shell, shellState, store, applyPresetTheme));
  } else if (s.overlay === "switcher" || s.overlay === "session-picker") {
    backdrop.appendChild(renderSessionSwitcher(shell, shellState, store));
  } else if (s.overlay === "settings") {
    backdrop.appendChild(renderSettingsOverlay(shell, shellState, store, applyPresetTheme));
  } else if (s.overlay === "command-center") {
    backdrop.appendChild(renderCommandCenterOverlay(shell, shellState, store));
  } else if (s.overlay === "model-picker") {
    backdrop.appendChild(renderModelPickerOverlay(shell, shellState, store));
  }

  host.appendChild(backdrop);
}

function renderCommandPalette(
  shell: PiGRoamShell,
  shellState: ShellState,
  store: HermesStore,
  applyPresetTheme: (presetId: string) => void
): HTMLElement {
  const s = store.get();
  const card = document.createElement("div");
  card.className = "hd-palette-card";
  card.setAttribute("data-hermes-palette", "1");

  const inputWrap = document.createElement("div");
  inputWrap.className = "hd-palette-input-wrap";
  inputWrap.innerHTML = ICONS.search(15);
  const inp = document.createElement("input");
  inp.type = "text";
  inp.className = "hd-search-input";
  inp.style.fontSize = "12px";
  inp.placeholder =
    s.palettePage === "theme"
      ? "Choose theme preset…"
      : s.palettePage === "mode"
      ? "Choose color mode…"
      : "Search sessions, views, and actions";
  inp.value = s.paletteQuery;
  inp.oninput = () => store.set({ paletteQuery: inp.value, paletteIndex: 0 });
  inputWrap.appendChild(inp);

  const list = document.createElement("div");
  list.className = "hd-palette-list";
  const groupHdr = document.createElement("div");
  groupHdr.className = "hd-palette-group-hdr";
  groupHdr.textContent = s.palettePage === "theme" ? "THEMES" : s.palettePage === "mode" ? "COLOR MODE" : "GO TO";
  list.appendChild(groupHdr);
  type PaletteRow = { id: string; label: string; meta?: string; run: () => void };
  let rows: PaletteRow[] = [];

  if (s.palettePage === "theme") {
    rows = [
      { id: "back", label: "← Back to commands", run: () => store.set({ palettePage: "root", paletteQuery: "" }) },
      ...THEME_PRESETS.map((p) => ({
        id: `preset:${p.id}`,
        label: p.label,
        meta: s.presetId === p.id ? "Active" : p.description,
        run: () => {
          applyPresetTheme(p.id);
          store.set({ overlay: null, palettePage: "root", paletteQuery: "" });
        },
      })),
    ];
  } else if (s.palettePage === "mode") {
    rows = [
      { id: "back", label: "← Back to commands", run: () => store.set({ palettePage: "root", paletteQuery: "" }) },
      {
        id: "mode-dark",
        label: "Dark mode",
        meta: shellState.theme === "dark" ? "Active" : "",
        run: () => {
          if (shellState.theme !== "dark") shell.toggleTheme();
          store.set({ overlay: null, palettePage: "root" });
        },
      },
      {
        id: "mode-light",
        label: "Light mode",
        meta: shellState.theme === "light" ? "Active" : "",
        run: () => {
          if (shellState.theme !== "light") shell.toggleTheme();
          store.set({ overlay: null, palettePage: "root" });
        },
      },
    ];
  } else {
    const baseActions: PaletteRow[] = [
      {
        id: "new-session",
        label: "New session",
        meta: "⌘N",
        run: () => {
          shell.createDurableConversation({ title: "New session", cwd: shellState.cwd, model: shellState.activeModel });
          store.set({ overlay: null });
        },
      },
      {
        id: "theme-page",
        label: "Theme preset…",
        meta: s.presetId,
        run: () => store.set({ palettePage: "theme", paletteQuery: "", paletteIndex: 0 }),
      },
      {
        id: "mode-page",
        label: "Color mode (Dark / Light)…",
        meta: shellState.theme,
        run: () => store.set({ palettePage: "mode", paletteQuery: "", paletteIndex: 0 }),
      },
      {
        id: "open-settings",
        label: "Open Settings",
        meta: "⌘,",
        run: () => store.set({ overlay: "settings", settingsTab: "model" }),
      },
      {
        id: "open-cc",
        label: "Open Command Center",
        meta: "⌘.",
        run: () => store.set({ overlay: "command-center" }),
      },
      ...(typeof shell.createWorktree === "function"
        ? [
            {
              id: "new-worktree",
              label: "New git worktree…",
              meta: "⌘⇧B",
              run: () => {
                store.set({ overlay: null });
                const name = window.prompt("New sibling worktree name (e.g. feat-branch):");
                if (!name || !name.trim()) return;
                shell
                  .createWorktree({ path: name.trim(), branch: name.trim() })
                  .then((res) => store.notify(`Created worktree ${res.path}`))
                  .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
              },
            },
          ]
        : []),
      ...(typeof shell.selectProject === "function"
        ? [
            {
              id: "open-project",
              label: "Open project folder…",
              meta: "⌘O",
              run: () => store.set({ overlay: "settings", settingsTab: "workspace" }),
            },
          ]
        : []),
      {
        id: "toggle-left",
        label: "Toggle Left Sidebar",
        meta: "⌘B",
        run: () => store.set({ leftOpen: !s.leftOpen, overlay: null }),
      },
      {
        id: "toggle-right",
        label: "Toggle Right Sidebar",
        meta: "⌘J",
        run: () => store.set({ rightOpen: !s.rightOpen, overlay: null }),
      },
      {
        id: "flip-panes",
        label: "Flip Sidebar Sides",
        meta: "⌘\\",
        run: () => store.set({ panesFlipped: !s.panesFlipped, overlay: null }),
      },
      ...(s.terminalSupported
        ? [
            {
              id: "toggle-terminal",
              label: "Toggle Terminal Deck",
              meta: "⌃`",
              run: () => store.set({ terminalOpen: !s.terminalOpen, overlay: null }),
            },
          ]
        : []),
      ...(typeof shell.connectProvider === "function"
        ? [
            {
              id: "connect-provider",
              label: "Connect provider…",
              meta: "API key",
              run: () => store.set({ overlay: "settings", settingsTab: "providers" }),
            },
          ]
        : []),
      ...(typeof shell.reloadServer === "function"
        ? [
            {
              id: "reload-server",
              label: "Reload server configuration",
              meta: "Plugins",
              run: () => {
                store.set({ overlay: null });
                shell
                  .reloadServer()
                  .then(() => store.notify("Server reloaded"))
                  .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
              },
            },
          ]
        : []),
      {
        id: "restore-default-ui",
        label: "Restore Default PiG Roam UI (clear skin)",
        meta: "Skin",
        run: () => {
          store.set({ overlay: null });
          shell.setActiveSkin(null);
        },
      },
    ];
    const presets: LayoutPreset[] = s.terminalSupported
      ? ["default", "focus", "code", "terminal", "full", "quad", "basic"]
      : ["default", "focus", "basic"];
    for (const preset of presets) {
      baseActions.push({
        id: `layout:${preset}`,
        label: `Layout preset: ${preset}`,
        meta: s.layoutPreset === preset ? "Active" : "Layout",
        run: () => {
          store.applyPreset(preset);
          store.set({ overlay: null });
        },
      });
    }
    for (const sess of (shellState.sessions || []).slice(0, 12)) {
      baseActions.push({
        id: `sess:${sess.id}`,
        label: `Session: ${sess.title || sess.id.slice(0, 12)}`,
        meta: sess.harness,
        run: () => {
          shell.selectSession(sess);
          store.set({ overlay: null });
        },
      });
    }
    rows = baseActions;
  }

  const q = s.paletteQuery.trim().toLowerCase();
  const visible = q ? rows.filter((r) => r.label.toLowerCase().includes(q) || (r.meta || "").toLowerCase().includes(q)) : rows;
  const clampedIdx = Math.min(s.paletteIndex, Math.max(0, visible.length - 1));

  inp.onkeydown = (e) => {
    if (e.key === "Escape") {
      store.set({ overlay: null, palettePage: "root", paletteQuery: "" });
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      store.set({ paletteIndex: Math.min(visible.length - 1, clampedIdx + 1) });
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      store.set({ paletteIndex: Math.max(0, clampedIdx - 1) });
    } else if (e.key === "Enter" && visible[clampedIdx]) {
      e.preventDefault();
      if ((e.metaKey || e.ctrlKey) && visible[clampedIdx].id === "new-session") {
        window.open(window.location.href, "_blank", "noopener");
        store.set({ overlay: null });
      } else {
        visible[clampedIdx].run();
      }
    }
  };

  for (let i = 0; i < visible.length; i++) {
    const r = visible[i];
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "hd-ctx-item";
    if (i === clampedIdx) {
      btn.style.background = "var(--dt-accent)";
      btn.style.color = "var(--dt-accent-foreground)";
    }
    btn.innerHTML = `<span class="hd-trunc">${escapeHtml(
      r.label
    )}</span>${r.meta ? `<span class="hd-kbd">${escapeHtml(r.meta)}</span>` : ""}`;
    btn.onclick = (e) => {
      if ((e.metaKey || e.ctrlKey) && r.id === "new-session") {
        window.open(window.location.href, "_blank", "noopener");
        store.set({ overlay: null });
      } else {
        r.run();
      }
    };
    list.appendChild(btn);
  }

  card.append(inputWrap, list);
  setTimeout(() => inp.focus(), 0);
  return card;
}

function renderSessionSwitcher(shell: PiGRoamShell, shellState: ShellState, store: HermesStore): HTMLElement {
  const s = store.get();
  const card = document.createElement("div");
  card.className = "hd-switcher-card";
  card.setAttribute("data-hermes-switcher", "1");

  type SwitchRow = { id: string; title: string; onSelect: () => void };
  const rows: SwitchRow[] = [];
  for (const d of shellState.durableConversations || []) {
    if (d.archived) continue;
    rows.push({
      id: `durable:${d.id}`,
      title: d.title || d.id,
      onSelect: () => {
        void shell.selectDurableConversation(d.id);
        store.set({ overlay: null });
      },
    });
  }
  for (const sess of shellState.sessions || []) {
    rows.push({
      id: sess.id,
      title: sess.title || sess.id.slice(0, 12),
      onSelect: () => {
        shell.selectSession(sess);
        store.set({ overlay: null });
      },
    });
  }

  if (rows.length === 0) {
    card.innerHTML = `<div class="hd-empty-center">No recent sessions</div>`;
    return card;
  }

  const shown = rows.slice(0, 9);
  const activeIdx = s.switcherIndex % shown.length;
  shown.forEach((row, i) => {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "hd-ctx-item";
    if (i === activeIdx) {
      btn.style.background = "var(--dt-accent)";
      btn.style.color = "var(--dt-accent-foreground)";
    }
    btn.innerHTML = `<span class="hd-inline-row hd-trunc-flex"><span class="hd-session-dot"></span><span class="hd-trunc">${escapeHtml(row.title)}</span></span><span class="hd-kbd">⌃${i + 1}</span>`;
    btn.onclick = row.onSelect;
    card.appendChild(btn);
  });
  return card;
}

function renderModelPickerOverlay(shell: PiGRoamShell, shellState: ShellState, store: HermesStore): HTMLElement {
  const card = document.createElement("div");
  card.className = "hd-palette-card";
  card.setAttribute("data-hermes-model-picker", "1");
  card.innerHTML = `<div class="hd-picker-hdr">Select Model</div>`;
  const list = document.createElement("div");
  list.style.cssText = "padding:6px;overflow-y:auto;display:flex;flex-direction:column;gap:2px;";
  const models = shellState.models || [];
  if (models.length === 0) {
    list.innerHTML = `<div class="hd-empty-sm">No models returned by /api/models</div>`;
  } else {
    for (const m of models) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "hd-ctx-item";
      btn.innerHTML = `<span>${m.id === shellState.activeModel ? "✓ " : ""}${escapeHtml(m.model || m.id)}</span><span class="hd-kbd">${escapeHtml(
        m.provider || ""
      )}</span>`;
      btn.onclick = () => {
        shell.setModel(m.id);
        store.set({ overlay: null });
      };
      list.appendChild(btn);
    }
  }
  card.appendChild(list);
  return card;
}

function renderSettingsOverlay(
  shell: PiGRoamShell,
  shellState: ShellState,
  store: HermesStore,
  applyPresetTheme: (presetId: string) => void
): HTMLElement {
  const s = store.get();
  const wrap = document.createElement("div");
  wrap.className = "hd-overlay-wrap";

  // Floating top-center search pill straddling the card border (upstream settings/index.tsx:524-542)
  const searchPill = document.createElement("button");
  searchPill.type = "button";
  searchPill.className = "hd-overlay-edge-pill";
  searchPill.title = "Search settings (⌘K)";
  searchPill.innerHTML = `${ICONS.search(12)}<span>Search</span><span class="hd-kbd">⌘K</span>`;
  searchPill.onclick = () => store.set({ overlay: "palette", palettePage: "root", paletteQuery: "" });
  wrap.appendChild(searchPill);

  const card = document.createElement("div");
  card.className = "hd-overlay-card";
  card.setAttribute("data-hermes-settings", "1");
  wrap.appendChild(card);

  const closeBtn = document.createElement("button");
  closeBtn.type = "button";
  closeBtn.className = "hd-icon-btn hd-overlay-close-float";
  closeBtn.title = "Close (Esc)";
  closeBtn.innerHTML = ICONS.close(14);
  closeBtn.onclick = () => store.set({ overlay: null });
  card.appendChild(closeBtn);

  const split = document.createElement("div");
  split.className = "hd-settings-split";

  // Narrow viewport dropdown bar (upstream OverlayNav max-[47.5rem])
  const mobileBar = document.createElement("div");
  mobileBar.className = "hd-settings-mobile-bar";
  const mobileSel = document.createElement("select");
  mobileSel.className = "hd-settings-mobile-select";
  mobileSel.setAttribute("aria-label", "Settings section");
  for (const tab of SETTINGS_NAV) {
    const opt = document.createElement("option");
    opt.value = tab.id;
    opt.textContent = tab.label;
    opt.selected = s.settingsTab === tab.id;
    mobileSel.appendChild(opt);
  }
  mobileSel.onchange = () => store.set({ settingsTab: mobileSel.value as SettingsTab });
  mobileBar.appendChild(mobileSel);
  split.appendChild(mobileBar);

  // Left Settings Nav (desktop) — upstream OverlayNav has no embedded search input; search uses floating edge pill (⌘K)
  const nav = document.createElement("aside");
  nav.className = "hd-settings-nav";
  const q = s.settingsSearch.trim().toLowerCase();
  for (const tab of SETTINGS_NAV) {
    if (q && !tab.label.toLowerCase().includes(q) && !tab.group.toLowerCase().includes(q)) continue;
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "hd-nav-btn";
    btn.setAttribute("data-active", String(s.settingsTab === tab.id));
    btn.setAttribute("data-settings-tab", tab.id);
    btn.innerHTML = `<span class="hd-settings-nav-icon">${tab.icon()}</span><span>${escapeHtml(tab.label)}</span>`;
    btn.onclick = () => store.set({ settingsTab: tab.id });
    nav.appendChild(btn);
  }

  // Right Settings Content
  const main = document.createElement("div");
  main.className = "hd-settings-main";
  const activeNavLabel = SETTINGS_NAV.find((t) => t.id === s.settingsTab)?.label || s.settingsTab;
  const crumb = document.createElement("div");
  crumb.className = "hd-settings-p";
  crumb.textContent = `Settings  ›  ${activeNavLabel}`;
  main.appendChild(crumb);

  if (s.settingsTab === "model") {
    const introP = document.createElement("p");
    introP.className = "hd-settings-p";
    introP.textContent = "Applies to new sessions. Use the model picker in the composer to switch the active chat.";
    main.appendChild(introP);

    const models = shellState.models || [];
    const activeMod = models.find((m) => m.id === shellState.activeModel);
    const formGrid = document.createElement("div");
    formGrid.className = "hd-settings-form-grid";

    // Harness row (read-only display of active harness)
    const hRow = document.createElement("div");
    hRow.className = "hd-settings-field-row";
    hRow.innerHTML = `<span class="hd-settings-field-lbl">Harness</span><span class="hd-settings-field-val">${escapeHtml(
      shellState.activeHarness || "pig-hermes"
    )}</span>`;
    formGrid.appendChild(hRow);

    // Model row (real select wired to shell.setModel)
    const mRow = document.createElement("div");
    mRow.className = "hd-settings-field-row";
    const mLbl = document.createElement("label");
    mLbl.className = "hd-settings-field-lbl";
    mLbl.textContent = "Model";
    const mSel = document.createElement("select");
    mSel.className = "hd-settings-select";
    mSel.setAttribute("aria-label", "Active model");
    if (models.length === 0) {
      const opt = document.createElement("option");
      opt.value = shellState.activeModel || "";
      opt.textContent = shellState.activeModel || "none";
      mSel.appendChild(opt);
    } else {
      for (const m of models) {
        const opt = document.createElement("option");
        opt.value = m.id;
        opt.textContent = m.model || m.id;
        opt.selected = m.id === shellState.activeModel;
        mSel.appendChild(opt);
      }
    }
    mSel.onchange = () => {
      if (mSel.value) shell.setModel(mSel.value);
    };
    mRow.append(mLbl, mSel);
    formGrid.appendChild(mRow);

    if (typeof activeMod?.contextWindow === "number" && activeMod.contextWindow > 0) {
      const cRow = document.createElement("div");
      cRow.className = "hd-settings-field-row";
      cRow.innerHTML = `<span class="hd-settings-field-lbl">Context window</span><span class="hd-settings-field-val">${activeMod.contextWindow.toLocaleString()} tok</span>`;
      formGrid.appendChild(cRow);
    }

    main.appendChild(formGrid);

    const levels = Array.isArray(shellState.thinkingLevels) ? shellState.thinkingLevels : [];
    if (levels.length > 0) {
      const defHdr = document.createElement("div");
      defHdr.className = "hd-settings-sub-hdr";
      defHdr.textContent = "Defaults";
      const rRow = document.createElement("div");
      rRow.className = "hd-settings-field-row";
      const rLbl = document.createElement("label");
      rLbl.className = "hd-settings-field-lbl";
      rLbl.textContent = "Reasoning";
      const rSel = document.createElement("select");
      rSel.className = "hd-settings-select";
      rSel.setAttribute("aria-label", "Thinking level");
      const curLvl = shellState.thinkingLevel || levels[0];
      for (const lvl of levels) {
        const opt = document.createElement("option");
        opt.value = lvl;
        opt.textContent = lvl;
        opt.selected = lvl === curLvl;
        rSel.appendChild(opt);
      }
      rSel.onchange = () => {
        shell
          .setThinkingLevel(rSel.value)
          .then(() => store.notify(`Thinking level: ${rSel.value}`))
          .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
      };
      rRow.append(rLbl, rSel);
      main.append(defHdr, rRow);
    }
  } else if (s.settingsTab === "appearance") {
    const formGrid = document.createElement("div");
    formGrid.className = "hd-settings-form-grid";
    const modeRow = document.createElement("div");
    modeRow.className = "hd-settings-field-row";
    const modeLbl = document.createElement("span");
    modeLbl.className = "hd-settings-field-lbl";
    modeLbl.textContent = "Color mode";
    const toggleBtn = document.createElement("button");
    toggleBtn.type = "button";
    toggleBtn.className = "hd-btn";
    toggleBtn.textContent = `${shellState.theme === "dark" ? "Dark" : "Light"} (⇧X)`;
    toggleBtn.onclick = () => shell.toggleTheme();
    modeRow.append(modeLbl, toggleBtn);

    const presetRow = document.createElement("div");
    presetRow.className = "hd-settings-field-row";
    const presetLbl = document.createElement("label");
    presetLbl.className = "hd-settings-field-lbl";
    presetLbl.textContent = "Theme preset";
    const presetSel = document.createElement("select");
    presetSel.className = "hd-settings-select";
    presetSel.setAttribute("aria-label", "Theme preset");
    for (const p of THEME_PRESETS) {
      const opt = document.createElement("option");
      opt.value = p.id;
      opt.textContent = p.label;
      opt.selected = s.presetId === p.id;
      presetSel.appendChild(opt);
    }
    presetSel.onchange = () => applyPresetTheme(presetSel.value);
    presetRow.append(presetLbl, presetSel);

    const tierRow = document.createElement("div");
    tierRow.className = "hd-settings-field-row";
    const tierLbl = document.createElement("span");
    tierLbl.className = "hd-settings-field-lbl";
    tierLbl.textContent = "Interface tier";
    const simpleBtn = document.createElement("button");
    simpleBtn.type = "button";
    simpleBtn.className = "hd-btn";
    simpleBtn.textContent = s.simpleMode ? "Simple" : "Advanced";
    simpleBtn.onclick = () => store.set({ simpleMode: !s.simpleMode, rightOpen: s.simpleMode });
    tierRow.append(tierLbl, simpleBtn);

    formGrid.append(modeRow, presetRow, tierRow);
    main.appendChild(formGrid);
  } else if (s.settingsTab === "chat") {
    const formGrid = document.createElement("div");
    formGrid.className = "hd-settings-form-grid";
    const mkToggleRow = (label: string, val: boolean, onToggle: () => void) => {
      const row = document.createElement("div");
      row.className = "hd-settings-field-row";
      const lbl = document.createElement("span");
      lbl.className = "hd-settings-field-lbl";
      lbl.textContent = label;
      const b = document.createElement("button");
      b.type = "button";
      b.className = val ? "hd-btn hd-btn-primary" : "hd-btn";
      b.textContent = val ? "On" : "Off";
      b.onclick = onToggle;
      row.append(lbl, b);
      return row;
    };
    formGrid.append(
      mkToggleRow("Show reasoning disclosures", s.showReasoning, () => store.set({ showReasoning: !s.showReasoning })),
      mkToggleRow("Show tool activity rows", s.showToolActivity, () => store.set({ showToolActivity: !s.showToolActivity })),
      mkToggleRow("Hide inline code diffs", s.hideCodeDiffs, () => store.set({ hideCodeDiffs: !s.hideCodeDiffs }))
    );
    main.appendChild(formGrid);
  } else if (s.settingsTab === "workspace") {
    const formGrid = document.createElement("div");
    formGrid.className = "hd-settings-form-grid";
    const dirRow = document.createElement("div");
    dirRow.className = "hd-settings-field-row";
    dirRow.innerHTML = `<span class="hd-settings-field-lbl">Working directory</span><span class="hd-settings-field-val">${escapeHtml(shellState.cwd || ".")}</span>`;
    const idxRow = document.createElement("div");
    idxRow.className = "hd-settings-field-row";
    idxRow.innerHTML = `<span class="hd-settings-field-lbl">Indexed files</span><span class="hd-settings-field-val">${(shellState.workspaceFiles || []).length}</span>`;
    const actRow = document.createElement("div");
    actRow.className = "hd-settings-field-row";
    const actLbl = document.createElement("span");
    actLbl.className = "hd-settings-field-lbl";
    actLbl.textContent = "Workspace index";
    const refreshWs = document.createElement("button");
    refreshWs.type = "button";
    refreshWs.className = "hd-btn";
    refreshWs.textContent = "Refresh";
    refreshWs.onclick = () => shell.refreshData();
    actRow.append(actLbl, refreshWs);
    formGrid.append(dirRow, idxRow, actRow);
    main.appendChild(formGrid);

    // Projects section (shell.listProjects / selectProject / removeProject)
    if (typeof shell.listProjects === "function") {
      const projSection = document.createElement("div");
      projSection.setAttribute("data-hermes-projects-section", "1");
      projSection.innerHTML = `<h3 class="hd-settings-h3">Projects</h3>`;
      const projList = document.createElement("div");
      projList.className = "hd-settings-list";
      projList.innerHTML = `<div class="hd-settings-p">Loading projects…</div>`;

      const openRow = document.createElement("div");
      openRow.className = "hd-inline-row";
      const pathInput = document.createElement("input");
      pathInput.type = "text";
      pathInput.className = "hd-search-input";
      pathInput.setAttribute("data-hermes-project-path-input", "1");
      pathInput.placeholder = "Folder path to open as project…";
      const openBtn = document.createElement("button");
      openBtn.type = "button";
      openBtn.className = "hd-btn";
      openBtn.textContent = "Open Project";
      openBtn.onclick = () => {
        const p = pathInput.value.trim();
        if (!p) return;
        shell
          .selectProject(p)
          .then((sel) => {
            pathInput.value = "";
            store.notify(`Switched workspace to ${sel}`);
          })
          .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
      };
      openRow.append(pathInput, openBtn);
      projSection.append(projList, openRow);
      main.appendChild(projSection);

      const loadProjects = () => {
        shell
          .listProjects()
          .then((projects) => {
            projList.innerHTML = "";
            if (!projects || projects.length === 0) {
              projList.innerHTML = `<div class="hd-settings-p">No recent projects.</div>`;
              return;
            }
            for (const pr of projects) {
              const row = document.createElement("div");
              row.className = "hd-settings-row";
              const isCurrent = pr.path === shellState.cwd;
              row.innerHTML = `<div class="hd-settings-row-main"><span class="hd-settings-row-title">${escapeHtml(pr.name || pr.path)}</span><span class="hd-settings-row-detail">${escapeHtml(pr.path)}</span></div>`;
              const acts = document.createElement("div");
              acts.className = "hd-inline-row";
              if (isCurrent) {
                const pill = document.createElement("span");
                pill.className = "hd-pill";
                pill.setAttribute("data-tone", "ok");
                pill.textContent = "Active";
                acts.appendChild(pill);
              } else {
                const swBtn = document.createElement("button");
                swBtn.type = "button";
                swBtn.className = "hd-btn";
                swBtn.textContent = "Open";
                swBtn.onclick = () => {
                  shell
                    .selectProject(pr.path)
                    .then(() => store.notify(`Switched to ${pr.name || pr.path}`))
                    .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
                };
                acts.appendChild(swBtn);
              }
              if (typeof shell.removeProject === "function" && !isCurrent) {
                const rmBtn = document.createElement("button");
                rmBtn.type = "button";
                rmBtn.className = "hd-btn hd-btn-danger";
                rmBtn.textContent = "Remove";
                rmBtn.onclick = () => {
                  shell
                    .removeProject(pr.path)
                    .then(() => {
                      store.notify(`Removed ${pr.name || pr.path}`);
                      loadProjects();
                    })
                    .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
                };
                acts.appendChild(rmBtn);
              }
              row.appendChild(acts);
              projList.appendChild(row);
            }
          })
          .catch((err) => {
            projList.innerHTML = `<div class="hd-settings-err">${escapeHtml(err instanceof Error ? err.message : String(err))}</div>`;
          });
      };
      loadProjects();
    }

    // Git Worktrees section (shell.listWorktrees / createWorktree / removeWorktree — upstream worktree-dialog.tsx)
    if (typeof shell.listWorktrees === "function") {
      const wtSection = document.createElement("div");
      wtSection.setAttribute("data-hermes-worktrees-section", "1");
      wtSection.innerHTML = `<h3 class="hd-settings-h3">Git Worktrees</h3>`;
      const wtList = document.createElement("div");
      wtList.className = "hd-settings-list";
      wtList.innerHTML = `<div class="hd-settings-p">Loading worktrees…</div>`;

      const addRow = document.createElement("div");
      addRow.className = "hd-inline-row";
      const wtInput = document.createElement("input");
      wtInput.type = "text";
      wtInput.className = "hd-search-input";
      wtInput.setAttribute("data-hermes-worktree-name-input", "1");
      wtInput.placeholder = "Sibling worktree name (e.g. feat-branch)…";
      const wtBtn = document.createElement("button");
      wtBtn.type = "button";
      wtBtn.className = "hd-btn";
      wtBtn.setAttribute("data-hermes-worktree-create", "1");
      wtBtn.textContent = "New worktree";
      wtBtn.onclick = () => {
        const name = wtInput.value.trim();
        if (!name || typeof shell.createWorktree !== "function") return;
        shell
          .createWorktree({ path: name, branch: name })
          .then((res) => {
            wtInput.value = "";
            store.notify(`Created worktree ${res.path}`);
            loadWorktrees();
          })
          .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
      };
      addRow.append(wtInput, wtBtn);
      wtSection.append(wtList, addRow);
      main.appendChild(wtSection);

      const loadWorktrees = () => {
        shell
          .listWorktrees()
          .then((wts) => {
            wtList.innerHTML = "";
            if (!wts || wts.length === 0) {
              wtList.innerHTML = `<div class="hd-settings-p">No git worktrees in this workspace.</div>`;
              return;
            }
            for (const wt of wts) {
              const row = document.createElement("div");
              row.className = "hd-settings-row";
              const isCurrent = wt.path === shellState.cwd;
              row.innerHTML = `<div class="hd-settings-row-main"><span class="hd-settings-row-title">${escapeHtml(wt.branch || wt.path)}</span><span class="hd-settings-row-detail">${escapeHtml(wt.path)}</span></div>`;
              const acts = document.createElement("div");
              acts.className = "hd-inline-row";
              if (isCurrent) {
                const pill = document.createElement("span");
                pill.className = "hd-pill";
                pill.setAttribute("data-tone", "ok");
                pill.textContent = "Current";
                acts.appendChild(pill);
              } else if (typeof shell.selectProject === "function") {
                const swBtn = document.createElement("button");
                swBtn.type = "button";
                swBtn.className = "hd-btn";
                swBtn.textContent = "Switch";
                swBtn.onclick = () => {
                  shell
                    .selectProject(wt.path)
                    .then(() => store.notify(`Switched to worktree ${wt.branch || wt.path}`))
                    .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
                };
                acts.appendChild(swBtn);
              }
              if (typeof shell.removeWorktree === "function" && !isCurrent && !wt.bare) {
                const rmBtn = document.createElement("button");
                rmBtn.type = "button";
                rmBtn.className = "hd-btn hd-btn-danger";
                rmBtn.textContent = "Remove";
                rmBtn.onclick = () => {
                  if (!window.confirm(`Remove worktree "${wt.path}"?`)) return;
                  shell
                    .removeWorktree(wt.path)
                    .then(() => {
                      store.notify(`Removed worktree ${wt.path}`);
                      loadWorktrees();
                    })
                    .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
                };
                acts.appendChild(rmBtn);
              }
              row.appendChild(acts);
              wtList.appendChild(row);
            }
          })
          .catch((err) => {
            wtList.innerHTML = `<div class="hd-settings-err">${escapeHtml(err instanceof Error ? err.message : String(err))}</div>`;
          });
      };
      loadWorktrees();
    }
  } else if (s.settingsTab === "providers") {
    if (typeof shell.connectProvider === "function") {
      const connForm = document.createElement("form");
      connForm.className = "hd-settings-form";
      connForm.setAttribute("data-hermes-connect-provider", "1");

      const keySel = document.createElement("select");
      keySel.className = "hd-settings-select";
      keySel.setAttribute("aria-label", "Provider secret key");
      for (const k of ["OPENAI_API_KEY", "ANTHROPIC_API_KEY", "GEMINI_API_KEY", "OPENROUTER_API_KEY", "XAI_API_KEY"]) {
        const opt = document.createElement("option");
        opt.value = k;
        opt.textContent = k;
        opt.selected = s.connectProviderKey === k;
        keySel.appendChild(opt);
      }
      keySel.onchange = () => store.set({ connectProviderKey: keySel.value });

      const apiInp = document.createElement("input");
      apiInp.type = "password";
      apiInp.className = "hd-settings-input";
      apiInp.placeholder = "Paste provider API key…";
      apiInp.setAttribute("aria-label", "Provider API key");
      apiInp.value = s.connectApiKey;
      apiInp.oninput = () => store.set({ connectApiKey: apiInp.value });

      const connBtn = document.createElement("button");
      connBtn.type = "submit";
      connBtn.className = "hd-btn hd-btn-primary";
      connBtn.textContent = "Connect";

      connForm.onsubmit = (e) => {
        e.preventDefault();
        const secretKey = keySel.value.trim();
        const apiKey = apiInp.value.trim();
        if (!secretKey || !apiKey) {
          store.notify("Secret key and API key are required", "warn");
          return;
        }
        connBtn.disabled = true;
        shell
          .connectProvider(secretKey, apiKey)
          .then(() => {
            store.set({ connectApiKey: "" });
            store.notify(`Connected ${secretKey}`);
          })
          .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"))
          .finally(() => {
            connBtn.disabled = false;
          });
      };
      connForm.append(keySel, apiInp, connBtn);
      main.appendChild(connForm);
    }

    const providers = Array.from(new Set((shellState.models || []).map((m) => m.provider).filter(Boolean)));
    const list = document.createElement("div");
    list.className = "hd-settings-list";
    if (providers.length === 0) {
      const empty = document.createElement("p");
      empty.className = "hd-settings-p";
      empty.textContent = "No model providers discovered.";
      main.appendChild(empty);
    } else {
      for (const p of providers) {
        const count = (shellState.models || []).filter((m) => m.provider === p).length;
        const row = document.createElement("div");
        row.className = "hd-settings-row";
        row.innerHTML = `<div class="hd-settings-row-main"><span class="hd-settings-row-title">${escapeHtml(String(p))}</span><span class="hd-settings-row-detail">${count} model${count === 1 ? "" : "s"}</span></div><span class="hd-pill" data-tone="ok">Available</span>`;
        list.appendChild(row);
      }
      main.appendChild(list);
    }
  } else if (s.settingsTab === "gateways") {
    // Ported from upstream gateway-settings.tsx ListRow/Pill/EmptyState pattern over PiG Roam's harness roster.
    main.innerHTML = `<h3 class="hd-settings-h3">Gateways &amp; Harnesses</h3>
      <p class="hd-settings-p">Discovered local agent harnesses available to this workspace.</p>`;
    const harnesses = shellState.harnesses || [];
    if (harnesses.length === 0) {
      const empty = document.createElement("div");
      empty.className = "hd-settings-p";
      empty.textContent = "No harnesses discovered.";
      main.appendChild(empty);
    } else {
      const list = document.createElement("div");
      list.className = "hd-settings-list";
      list.setAttribute("data-hermes-gateways-list", "1");
      for (const h of harnesses) {
        const row = document.createElement("div");
        row.className = "hd-settings-row";
        const detail = [h.binaryPath, h.version ? `v${h.version}` : ""].filter(Boolean).join(" · ") || h.id;
        row.innerHTML = `
          <div class="hd-settings-row-main">
            <span class="hd-settings-row-title">${escapeHtml(h.name || h.id)}</span>
            <span class="hd-settings-row-detail">${escapeHtml(detail)}</span>
          </div>
          <span class="hd-pill" data-tone="${h.available ? "ok" : "err"}">${h.available ? "Ready" : "Unavailable"}</span>
        `;
        list.appendChild(row);
      }
      main.appendChild(list);
    }
  } else if (s.settingsTab === "keys") {
    // Ported from upstream keys-settings.tsx (vault list with add/replace/remove; masked values only)
    // and toolset-config-panel.tsx (tool toggles backed by PiG Roam's tools policy).
    main.innerHTML = `<h3 class="hd-settings-h3">Tools &amp; Keys</h3>
      <p class="hd-settings-p">Manage encrypted API keys and workspace tool permissions.</p>`;

    const vaultSection = document.createElement("div");
    vaultSection.setAttribute("data-hermes-vault-section", "1");
    const vaultHeading = document.createElement("div");
    vaultHeading.className = "hd-settings-row-title";
    vaultHeading.textContent = "API Keys & Secrets";
    const vaultBody = document.createElement("div");
    vaultBody.className = "hd-settings-p";
    vaultBody.textContent = "Loading keys…";

    const addForm = document.createElement("form");
    addForm.className = "hd-settings-form";
    const keyInput = document.createElement("input");
    keyInput.type = "text";
    keyInput.className = "hd-settings-input";
    keyInput.placeholder = "Key name (e.g. OPENAI_API_KEY)";
    keyInput.setAttribute("data-hermes-secret-key", "1");
    const valInput = document.createElement("input");
    valInput.type = "password";
    valInput.className = "hd-settings-input";
    valInput.placeholder = "Secret value";
    valInput.setAttribute("data-hermes-secret-value", "1");
    const saveBtn = document.createElement("button");
    saveBtn.type = "submit";
    saveBtn.className = "hd-btn hd-btn-primary";
    saveBtn.textContent = "Save Key";
    addForm.append(keyInput, valInput, saveBtn);

    const loadSecrets = () => {
      vaultBody.className = "hd-settings-p";
      vaultBody.textContent = "Loading keys…";
      shell
        .apiFetch<{ secrets?: Array<{ key: string; maskedValue?: string }> }>("/api/secrets")
        .then((res) => {
          const items = Array.isArray(res?.secrets) ? res.secrets : [];
          vaultBody.innerHTML = "";
          if (items.length === 0) {
            vaultBody.className = "hd-settings-p";
            vaultBody.textContent = "No keys stored yet.";
            return;
          }
          vaultBody.className = "hd-settings-list";
          for (const item of items) {
            const row = document.createElement("div");
            row.className = "hd-settings-row";
            row.setAttribute("data-secret-key", item.key);
            const info = document.createElement("div");
            info.className = "hd-settings-row-main";
            info.innerHTML = `<span class="hd-settings-row-title">${escapeHtml(item.key)}</span><span class="hd-settings-row-detail">${escapeHtml(
              item.maskedValue || "Configured"
            )}</span>`;
            const actions = document.createElement("div");
            actions.className = "hd-inline-row";
            const replaceBtn = document.createElement("button");
            replaceBtn.type = "button";
            replaceBtn.className = "hd-btn";
            replaceBtn.textContent = "Replace";
            replaceBtn.onclick = () => {
              keyInput.value = item.key;
              valInput.value = "";
              valInput.focus();
            };
            const delBtn = document.createElement("button");
            delBtn.type = "button";
            delBtn.className = "hd-btn";
            delBtn.textContent = "Remove";
            // Removing a key cannot be undone: the first click arms the button, the second removes.
            let armed = false;
            delBtn.onclick = () => {
              if (!armed) {
                armed = true;
                delBtn.textContent = "Confirm remove";
                setTimeout(() => {
                  armed = false;
                  delBtn.textContent = "Remove";
                }, 4000);
                return;
              }
              delBtn.disabled = true;
              shell
                .apiFetch(`/api/secrets?key=${encodeURIComponent(item.key)}`, { method: "DELETE" })
                .then(() => {
                  store.notify(`Removed ${item.key}`);
                  loadSecrets();
                })
                .catch((err) => {
                  delBtn.disabled = false;
                  store.notify(err instanceof Error ? err.message : "Failed to remove key", "error");
                });
            };
            actions.append(replaceBtn, delBtn);
            row.append(info, actions);
            vaultBody.appendChild(row);
          }
        })
        .catch((err) => {
          vaultBody.className = "hd-settings-err";
          vaultBody.textContent = `Could not load keys: ${err instanceof Error ? err.message : String(err)}`;
        });
    };

    addForm.onsubmit = (e) => {
      e.preventDefault();
      const k = keyInput.value.trim();
      const v = valInput.value;
      if (!k || !v) {
        store.notify("Key name and secret value are required", "warn");
        return;
      }
      saveBtn.disabled = true;
      shell
        .apiFetch("/api/secrets", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ key: k, value: v }),
        })
        .then(() => {
          keyInput.value = "";
          valInput.value = "";
          store.notify(`Saved ${k}`);
          loadSecrets();
        })
        .catch((err) => {
          store.notify(err instanceof Error ? err.message : "Failed to save key", "error");
        })
        .finally(() => {
          saveBtn.disabled = false;
        });
    };
    vaultSection.append(vaultHeading, addForm, vaultBody);

    const toolsSection = document.createElement("div");
    toolsSection.setAttribute("data-hermes-toolsets-section", "1");
    const toolsHeading = document.createElement("div");
    toolsHeading.className = "hd-settings-row-title";
    toolsHeading.textContent = "Workspace Toolsets";
    const toolsBody = document.createElement("div");
    toolsBody.className = "hd-settings-p";
    toolsBody.textContent = "Loading toolsets…";

    const TOOL_META: Array<{ key: "read" | "write" | "edit" | "bash" | "mcp"; label: string; desc: string }> = [
      { key: "read", label: "Read", desc: "Read workspace files and directory listings" },
      { key: "write", label: "Write", desc: "Create or overwrite files in the workspace" },
      { key: "edit", label: "Edit", desc: "Apply targeted edits to existing files" },
      { key: "bash", label: "Shell", desc: "Run terminal commands in the workspace" },
      { key: "mcp", label: "MCP", desc: "Call connected Model Context Protocol tools" },
    ];

    const loadTools = () => {
      toolsBody.className = "hd-settings-p";
      toolsBody.textContent = "Loading toolsets…";
      shell
        .apiFetch<{ ticks?: Record<string, boolean> }>("/api/tools")
        .then((res) => {
          const ticks = res?.ticks;
          if (!ticks || typeof ticks !== "object") {
            toolsBody.className = "hd-settings-err";
            toolsBody.textContent = "Unexpected toolset response from server.";
            return;
          }
          toolsBody.innerHTML = "";
          toolsBody.className = "hd-settings-list";
          for (const tm of TOOL_META) {
            const enabled = Boolean(ticks[tm.key]);
            const row = document.createElement("div");
            row.className = "hd-settings-row";
            row.setAttribute("data-toolset-key", tm.key);
            const info = document.createElement("div");
            info.className = "hd-settings-row-main";
            info.innerHTML = `<span class="hd-settings-row-title">${escapeHtml(tm.label)}</span><span class="hd-settings-row-detail">${escapeHtml(
              tm.desc
            )}</span>`;
            const toggleBtn = document.createElement("button");
            toggleBtn.type = "button";
            toggleBtn.className = enabled ? "hd-btn hd-btn-primary" : "hd-btn";
            toggleBtn.textContent = enabled ? "Enabled" : "Disabled";
            toggleBtn.onclick = () => {
              toggleBtn.disabled = true;
              shell
                .apiFetch<{ ticks?: Record<string, boolean> }>("/api/tools", {
                  method: "PUT",
                  headers: { "Content-Type": "application/json" },
                  body: JSON.stringify({ [tm.key]: !enabled }),
                })
                .then(() => {
                  store.notify(`${tm.label} ${!enabled ? "enabled" : "disabled"}`);
                  loadTools();
                })
                .catch((err) => {
                  toggleBtn.disabled = false;
                  store.notify(err instanceof Error ? err.message : "Failed to update toolset", "error");
                });
            };
            row.append(info, toggleBtn);
            toolsBody.appendChild(row);
          }
        })
        .catch((err) => {
          toolsBody.className = "hd-settings-err";
          toolsBody.textContent = `Could not load toolsets: ${err instanceof Error ? err.message : String(err)}`;
        });
    };

    toolsSection.append(toolsHeading, toolsBody);
    main.append(vaultSection, toolsSection);
    loadSecrets();
    loadTools();
  } else if (s.settingsTab === "backup") {
    // Ported from upstream backup-settings.tsx: Export backup + Import with file picker, confirmation, and result banner.
    main.innerHTML = `<h3 class="hd-settings-h3">Backup &amp; Transfer</h3>
      <p class="hd-settings-p">Save a snapshot of your workspace data or restore from a backup file.</p>`;

    const list = document.createElement("div");
    list.className = "hd-settings-list";
    list.setAttribute("data-hermes-backup-section", "1");

    const statusEl = document.createElement("div");
    statusEl.setAttribute("data-hermes-backup-status", "1");

    // Export row
    const expRow = document.createElement("div");
    expRow.className = "hd-settings-row";
    expRow.innerHTML = `<div class="hd-settings-row-main"><span class="hd-settings-row-title">Export Backup</span><span class="hd-settings-row-detail">Download conversations, settings, and workspace state as JSON.</span></div>`;
    const expBtn = document.createElement("button");
    expBtn.type = "button";
    expBtn.className = "hd-btn";
    expBtn.textContent = "Export Backup";
    expBtn.onclick = () => {
      expBtn.disabled = true;
      statusEl.className = "hd-settings-p";
      statusEl.textContent = "Preparing backup…";
      shell
        .apiFetch<unknown>("/api/backup/export")
        .then((payload) => {
          const jsonStr = typeof payload === "string" ? payload : JSON.stringify(payload, null, 2);
          const blob = new Blob([jsonStr], { type: "application/json;charset=utf-8" });
          const url = URL.createObjectURL(blob);
          const a = document.createElement("a");
          a.href = url;
          a.download = "pig-roam-backup.json";
          a.click();
          URL.revokeObjectURL(url);
          statusEl.className = "hd-settings-ok";
          statusEl.textContent = `Backup downloaded (${blob.size.toLocaleString()} bytes).`;
        })
        .catch((err) => {
          statusEl.className = "hd-settings-err";
          statusEl.textContent = err instanceof Error ? err.message : "Export failed.";
        })
        .finally(() => {
          expBtn.disabled = false;
        });
    };
    expRow.appendChild(expBtn);

    // Import row (file picker + confirm panel + result)
    const impRow = document.createElement("div");
    impRow.className = "hd-settings-row";
    impRow.innerHTML = `<div class="hd-settings-row-main"><span class="hd-settings-row-title">Import Backup</span><span class="hd-settings-row-detail">Restore workspace data from a previously exported JSON backup.</span></div>`;
    const fileInput = document.createElement("input");
    fileInput.type = "file";
    fileInput.accept = "application/json,.json";
    fileInput.style.display = "none";
    fileInput.setAttribute("data-hermes-backup-file", "1");
    const pickBtn = document.createElement("button");
    pickBtn.type = "button";
    pickBtn.className = "hd-btn";
    pickBtn.textContent = "Choose Backup File…";
    pickBtn.onclick = () => fileInput.click();
    impRow.append(fileInput, pickBtn);

    const confirmBox = document.createElement("div");
    confirmBox.style.display = "none";
    confirmBox.className = "hd-settings-row";
    confirmBox.setAttribute("data-hermes-backup-confirm", "1");

    fileInput.onchange = () => {
      const file = fileInput.files?.[0];
      if (!file) return;
      confirmBox.innerHTML = "";
      confirmBox.style.display = "flex";
      const info = document.createElement("div");
      info.className = "hd-settings-row-main";
      info.innerHTML = `<span class="hd-settings-row-title">Restore from ${escapeHtml(file.name)}?</span><span class="hd-settings-row-detail">${file.size.toLocaleString()} bytes — existing workspace data may be overwritten.</span>`;
      const actions = document.createElement("div");
      actions.className = "hd-inline-row";
      const cancelBtn = document.createElement("button");
      cancelBtn.type = "button";
      cancelBtn.className = "hd-btn";
      cancelBtn.textContent = "Cancel";
      cancelBtn.onclick = () => {
        confirmBox.style.display = "none";
        fileInput.value = "";
      };
      const confirmBtn = document.createElement("button");
      confirmBtn.type = "button";
      confirmBtn.className = "hd-btn hd-btn-primary";
      confirmBtn.textContent = "Confirm Import";
      confirmBtn.onclick = () => {
        confirmBtn.disabled = true;
        statusEl.className = "hd-settings-p";
        statusEl.textContent = `Importing ${file.name}…`;
        file
          .text()
          .then((raw) =>
            shell.apiFetch<Record<string, unknown>>("/api/backup/import", {
              method: "POST",
              headers: { "Content-Type": "application/json" },
              body: raw,
            })
          )
          .then(() => {
            confirmBox.style.display = "none";
            fileInput.value = "";
            statusEl.className = "hd-settings-ok";
            statusEl.textContent = `Backup imported from ${file.name}.`;
            shell.refreshData();
          })
          .catch((err) => {
            statusEl.className = "hd-settings-err";
            statusEl.textContent = `Import failed: ${err instanceof Error ? err.message : String(err)}`;
          })
          .finally(() => {
            confirmBtn.disabled = false;
          });
      };
      actions.append(cancelBtn, confirmBtn);
      confirmBox.append(info, actions);
    };

    list.append(expRow, impRow, confirmBox);
    main.append(list, statusEl);
  } else if (s.settingsTab === "sessions") {
    const durable = shellState.durableConversations || [];
    const list = document.createElement("div");
    list.className = "hd-settings-list";
    if (durable.length === 0) {
      const empty = document.createElement("p");
      empty.className = "hd-settings-p";
      empty.textContent = `No durable conversations (${(shellState.sessions || []).length} discovered sessions).`;
      main.appendChild(empty);
    } else {
      for (const d of durable) {
        const row = document.createElement("div");
        row.className = "hd-settings-row";
        row.innerHTML = `<div class="hd-settings-row-main"><span class="hd-settings-row-title">${escapeHtml(d.title || d.id)}</span><span class="hd-settings-row-detail">${d.archived ? "Archived" : d.pinned ? "Pinned" : "Active"}</span></div>`;
        const acts = document.createElement("div");
        acts.className = "hd-inline-row";
        if (typeof shell.forkSession === "function") {
          const forkBtn = document.createElement("button");
          forkBtn.type = "button";
          forkBtn.className = "hd-btn";
          forkBtn.textContent = "Branch";
          forkBtn.onclick = () => {
            shell
              .forkSession(d.id)
              .then(() => store.notify("Branched session"))
              .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
          };
          acts.appendChild(forkBtn);
        }
        if (typeof shell.exportSession === "function") {
          const expBtn = document.createElement("button");
          expBtn.type = "button";
          expBtn.className = "hd-btn";
          expBtn.textContent = "Export";
          expBtn.onclick = () => {
            shell
              .exportSession(d.id, "markdown")
              .then((md) => {
                const blob = new Blob([md], { type: "text/markdown;charset=utf-8" });
                const url = URL.createObjectURL(blob);
                const a = document.createElement("a");
                a.href = url;
                a.download = `${(d.title || d.id).replace(/[^a-z0-9._-]+/gi, "-")}.md`;
                a.click();
                URL.revokeObjectURL(url);
                store.notify("Exported session");
              })
              .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
          };
          acts.appendChild(expBtn);
        }
        const archBtn = document.createElement("button");
        archBtn.type = "button";
        archBtn.className = "hd-btn";
        archBtn.textContent = d.archived ? "Unarchive" : "Archive";
        archBtn.onclick = () => {
          shell.archiveSession(d.id, !d.archived).catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
        };
        const delBtn = document.createElement("button");
        delBtn.type = "button";
        delBtn.className = "hd-btn hd-btn-danger";
        delBtn.textContent = "Delete";
        delBtn.onclick = () => {
          if (!window.confirm(`Permanently delete "${d.title || d.id}"? This cannot be undone.`)) return;
          shell.deleteSession(d.id).catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
        };
        acts.append(archBtn, delBtn);
        row.appendChild(acts);
        list.appendChild(row);
      }
      main.appendChild(list);
    }
    const newBtn = document.createElement("button");
    newBtn.type = "button";
    newBtn.className = "hd-btn";
    newBtn.style.alignSelf = "flex-start";
    newBtn.textContent = "New session";
    newBtn.onclick = () => {
      shell.createDurableConversation({ title: "New session", cwd: shellState.cwd, model: shellState.activeModel });
      store.set({ overlay: null });
    };
    main.appendChild(newBtn);
  } else if (s.settingsTab === "keybinds") {
    const table = document.createElement("table");
    table.style.cssText = "width:100%;border-collapse:collapse;font-size:0.78rem;";
    table.innerHTML = WEB_KEYBINDS.map(
      (kb) =>
        `<tr class="hd-kb-tr"><td class="hd-kb-grp">${escapeHtml(
          kb.group
        )}</td><td class="hd-kb-lbl">${escapeHtml(kb.label)}</td><td class="hd-kb-key">${escapeHtml(
          kb.keys
        )}</td></tr>`
    ).join("");
    main.appendChild(table);
  } else if (s.settingsTab === "plugins") {
    const plugins = shellState.loadedPlugins || [];
    const list = document.createElement("div");
    list.className = "hd-settings-list";
    for (const p of plugins) {
      const row = document.createElement("div");
      row.className = "hd-settings-row";
      row.innerHTML = `<div class="hd-settings-row-main"><span class="hd-settings-row-title">${escapeHtml(p)}</span></div><span class="hd-pill" data-tone="ok">Loaded</span>`;
      list.appendChild(row);
    }
    main.appendChild(list);
    const btnRow = document.createElement("div");
    btnRow.className = "hd-inline-row";
    const applyBtn = document.createElement("button");
    applyBtn.type = "button";
    applyBtn.className = "hd-btn";
    applyBtn.textContent = "Reload & Apply Plugins";
    applyBtn.onclick = () => {
      shell
        .applyPlugins()
        .then(() => store.notify("Plugins applied"))
        .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
    };
    btnRow.appendChild(applyBtn);
    if (typeof shell.reloadServer === "function") {
      const relBtn = document.createElement("button");
      relBtn.type = "button";
      relBtn.className = "hd-btn";
      relBtn.setAttribute("data-hermes-reload-server", "1");
      relBtn.textContent = "Reload Server";
      relBtn.onclick = () => {
        shell
          .reloadServer()
          .then(() => store.notify("Server reloaded"))
          .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
      };
      btnRow.appendChild(relBtn);
    }
    main.appendChild(btnRow);
  } else if (s.settingsTab === "about") {
    const formGrid = document.createElement("div");
    formGrid.className = "hd-settings-form-grid";
    const skinRow = document.createElement("div");
    skinRow.className = "hd-settings-field-row";
    skinRow.innerHTML = `<span class="hd-settings-field-lbl">Skin</span><span class="hd-settings-field-val">hermes.desktop (pig-hermes)</span>`;
    const uiRow = document.createElement("div");
    uiRow.className = "hd-settings-field-row";
    const uiLbl = document.createElement("span");
    uiLbl.className = "hd-settings-field-lbl";
    uiLbl.textContent = "Default PiG Roam UI";
    const resetSkin = document.createElement("button");
    resetSkin.type = "button";
    resetSkin.className = "hd-btn";
    resetSkin.textContent = "Restore Default UI";
    resetSkin.onclick = () => {
      store.set({ overlay: null });
      shell.setActiveSkin(null);
    };
    uiRow.append(uiLbl, resetSkin);
    formGrid.append(skinRow, uiRow);
    main.appendChild(formGrid);
  }

  split.append(nav, main);
  card.append(split);
  return wrap;
}

function renderCommandCenterOverlay(shell: PiGRoamShell, shellState: ShellState, store: HermesStore): HTMLElement {
  const card = document.createElement("div");
  card.className = "hd-overlay-card";
  card.setAttribute("data-hermes-command-center", "1");

  const header = document.createElement("div");
  header.style.cssText =
    "display:flex;align-items:center;justify-content:space-between;padding:10px 16px;border-bottom:1px solid var(--dt-border);";
  header.innerHTML = `<div class="hd-card-hdr-lg">Command Center</div>`;
  const closeBtn = document.createElement("button");
  closeBtn.type = "button";
  closeBtn.className = "hd-icon-btn";
  closeBtn.innerHTML = ICONS.close(14);
  closeBtn.onclick = () => store.set({ overlay: null });
  header.appendChild(closeBtn);

  const body = document.createElement("div");
  body.style.cssText = "flex:1;overflow-y:auto;padding:16px 24px;display:flex;flex-direction:column;gap:14px;font-size:0.8rem;";
  const stTok = shellState.sessionTokens;
  const tokParts: string[] = [];
  if (stTok) {
    if (typeof stTok.input === "number" && stTok.input > 0) tokParts.push(`${stTok.input.toLocaleString()} in`);
    if (typeof stTok.cacheRead === "number" && stTok.cacheRead > 0) tokParts.push(`${stTok.cacheRead.toLocaleString()} cache read`);
    if (typeof stTok.cacheWrite === "number" && stTok.cacheWrite > 0) tokParts.push(`${stTok.cacheWrite.toLocaleString()} cache write`);
    if (typeof stTok.output === "number" && stTok.output > 0) tokParts.push(`${stTok.output.toLocaleString()} out`);
  }
  body.innerHTML = `
    <div><strong>Active Harness:</strong> <code>${escapeHtml(shellState.activeHarness || "pig-hermes")}</code></div>
    <div><strong>Workspace:</strong> <code>${escapeHtml(shellState.cwd || ".")}</code></div>
    <div><strong>Sessions:</strong> ${(shellState.sessions || []).length} · <strong>Durable Conversations:</strong> ${
    (shellState.durableConversations || []).length
  } · <strong>Loaded Plugins:</strong> ${(shellState.loadedPlugins || []).length}</div>
    ${tokParts.length > 0 ? `<div data-hermes-session-tokens="1"><strong>Session tokens:</strong> <code>${escapeHtml(tokParts.join(" · "))}</code></div>` : ""}
  `;
  const btnRow = document.createElement("div");
  btnRow.style.cssText = "display:flex;gap:8px;flex-wrap:wrap;";
  const refreshBtn = document.createElement("button");
  refreshBtn.type = "button";
  refreshBtn.className = "hd-btn";
  refreshBtn.textContent = "Refresh Workspace & Fleet";
  refreshBtn.onclick = () => shell.refreshData();
  btnRow.appendChild(refreshBtn);
  if (typeof shell.reloadServer === "function") {
    const reloadBtn = document.createElement("button");
    reloadBtn.type = "button";
    reloadBtn.className = "hd-btn";
    reloadBtn.setAttribute("data-hermes-reload-server", "1");
    reloadBtn.textContent = "Reload Server";
    reloadBtn.onclick = () => {
      shell
        .reloadServer()
        .then(() => store.notify("Server reloaded"))
        .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
    };
    btnRow.appendChild(reloadBtn);
  }
  if (shellState.activeDurableId && typeof shell.compactSession === "function") {
    const compactBtn = document.createElement("button");
    compactBtn.type = "button";
    compactBtn.className = "hd-btn";
    compactBtn.textContent = "Compact Active Session";
    compactBtn.onclick = () => {
      shell
        .compactSession(shellState.activeDurableId!)
        .then(() => store.notify("Session compacted"))
        .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
    };
    btnRow.appendChild(compactBtn);
  }
  body.appendChild(btnRow);

  // Sessions management list with open / pin / export / delete (upstream command-center/index.tsx:425-478)
  const ccSessions = shellState.durableConversations || [];
  if (ccSessions.length > 0) {
    const secTitle = document.createElement("div");
    secTitle.innerHTML = `<strong>Sessions (${ccSessions.length})</strong>`;
    const sList = document.createElement("div");
    sList.className = "hd-settings-list";
    sList.setAttribute("data-hermes-cc-sessions", "1");
    for (const d of ccSessions.slice(0, 20)) {
      const row = document.createElement("div");
      row.className = "hd-settings-row";
      const openBtn = document.createElement("button");
      openBtn.type = "button";
      openBtn.className = "hd-settings-row-main";
      openBtn.style.cssText = "background:transparent;border:0;text-align:left;cursor:pointer;padding:0;color:inherit;";
      openBtn.innerHTML = `<span class="hd-settings-row-title">${escapeHtml(d.title || d.id)}</span><span class="hd-settings-row-detail">${d.pinned ? "Pinned · " : ""}${escapeHtml(d.updatedAt || d.createdAt || "")}</span>`;
      openBtn.onclick = () => {
        void shell.selectDurableConversation(d.id);
        store.set({ overlay: null });
      };
      const acts = document.createElement("div");
      acts.className = "hd-inline-row";
      if (typeof shell.pinSession === "function") {
        const pBtn = document.createElement("button");
        pBtn.type = "button";
        pBtn.className = "hd-btn";
        pBtn.textContent = d.pinned ? "Unpin" : "Pin";
        pBtn.onclick = () => {
          shell.pinSession(d.id, !d.pinned).catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
        };
        acts.appendChild(pBtn);
      }
      if (typeof shell.exportSession === "function") {
        const eBtn = document.createElement("button");
        eBtn.type = "button";
        eBtn.className = "hd-btn";
        eBtn.textContent = "Export";
        eBtn.onclick = () => {
          shell
            .exportSession(d.id, "markdown")
            .then((md) => {
              const blob = new Blob([md], { type: "text/markdown;charset=utf-8" });
              const url = URL.createObjectURL(blob);
              const a = document.createElement("a");
              a.href = url;
              a.download = `${(d.title || d.id).replace(/[^a-z0-9._-]+/gi, "-")}.md`;
              a.click();
              URL.revokeObjectURL(url);
              store.notify("Exported session");
            })
            .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
        };
        acts.appendChild(eBtn);
      }
      const delBtn = document.createElement("button");
      delBtn.type = "button";
      delBtn.className = "hd-btn hd-btn-danger";
      delBtn.textContent = "Delete";
      delBtn.onclick = () => {
        if (!window.confirm(`Permanently delete "${d.title || d.id}"?`)) return;
        shell.deleteSession(d.id).catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
      };
      acts.appendChild(delBtn);
      row.append(openBtn, acts);
      sList.appendChild(row);
    }
    body.append(secTitle, sList);
  }

  card.append(header, body);
  return card;
}

export function attachKeybinds(shell: PiGRoamShell, store: HermesStore): () => void {
  const onKeyDown = (e: KeyboardEvent) => {
    const mod = e.metaKey || e.ctrlKey;
    const target = e.target as HTMLElement | null;
    const isEditable =
      Boolean(target) &&
      (target!.tagName === "INPUT" || target!.tagName === "TEXTAREA" || target!.tagName === "SELECT" || target!.isContentEditable);

    // Esc closes overlays/menus
    if (e.key === "Escape") {
      const cur = store.get();
      if (cur.contextMenu) {
        store.set({ contextMenu: null });
        return;
      }
      if (cur.overlay) {
        store.set({ overlay: null, palettePage: "root", paletteQuery: "" });
        return;
      }
    }

    // Cmd+K / Cmd+P -> Command Palette (intercept before PiG Roam's default palette)
    if (mod && !e.shiftKey && (e.key.toLowerCase() === "k" || e.key.toLowerCase() === "p")) {
      e.preventDefault();
      e.stopImmediatePropagation();
      store.set({
        overlay: store.get().overlay === "palette" ? null : "palette",
        palettePage: "root",
        paletteQuery: "",
        paletteIndex: 0,
      });
      return;
    }

    // Cmd+, -> Settings
    if (mod && e.key === ",") {
      e.preventDefault();
      store.set({ overlay: store.get().overlay === "settings" ? null : "settings" });
      return;
    }

    // Cmd+. -> Command Center
    if (mod && e.key === ".") {
      e.preventDefault();
      store.set({ overlay: store.get().overlay === "command-center" ? null : "command-center" });
      return;
    }

    // Cmd+/ -> Keybinds panel
    if (mod && e.key === "/") {
      e.preventDefault();
      store.set({ overlay: "settings", settingsTab: "keybinds" });
      return;
    }

    // Cmd+Shift+B -> New git worktree (upstream actions.ts:194)
    if (mod && e.shiftKey && e.key.toLowerCase() === "b") {
      e.preventDefault();
      if (typeof shell.createWorktree === "function") {
        const name = window.prompt("New sibling worktree name (e.g. feat-branch):");
        if (name && name.trim()) {
          shell
            .createWorktree({ path: name.trim(), branch: name.trim() })
            .then((res) => store.notify(`Created worktree ${res.path}`))
            .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
        }
      }
      return;
    }

    // Cmd+O -> Open project folder (upstream actions.ts:199)
    if (mod && !e.shiftKey && e.key.toLowerCase() === "o") {
      e.preventDefault();
      store.set({ overlay: "settings", settingsTab: "workspace" });
      return;
    }

    // Cmd+B -> Toggle left sidebar
    if (mod && !e.shiftKey && e.key.toLowerCase() === "b") {
      e.preventDefault();
      store.set({ leftOpen: !store.get().leftOpen });
      return;
    }
    // Cmd+J -> Toggle right sidebar
    if (mod && !e.shiftKey && e.key.toLowerCase() === "j") {
      e.preventDefault();
      store.set({ rightOpen: !store.get().rightOpen });
      return;
    }

    // Cmd+G -> Toggle Review pane
    if (mod && !e.shiftKey && e.key.toLowerCase() === "g") {
      e.preventDefault();
      const cur = store.get();
      if (cur.rightOpen && cur.rightTab === "review") store.set({ rightOpen: false });
      else store.set({ rightOpen: true, rightTab: "review" });
      return;
    }

    // Cmd+Shift+L -> Toggle Preview pane
    if (mod && e.shiftKey && e.key.toLowerCase() === "l") {
      e.preventDefault();
      const cur = store.get();
      if (cur.rightOpen && cur.rightTab === "preview") store.set({ rightOpen: false });
      else store.set({ rightOpen: true, rightTab: "preview" });
      return;
    }

    // Cmd+Shift+S -> Toggle Statusbar
    if (mod && e.shiftKey && e.key.toLowerCase() === "s") {
      e.preventDefault();
      store.set({ statusbarVisible: !store.get().statusbarVisible });
      return;
    }

    // Cmd+\ -> Flip sidebar sides
    if (mod && !e.shiftKey && e.key === "\\") {
      e.preventDefault();
      store.set({ panesFlipped: !store.get().panesFlipped });
      return;
    }
    // Ctrl+` -> Toggle Terminal Deck (only when supported by server)
    if (e.ctrlKey && !e.metaKey && !e.altKey && (e.key === "`" || e.code === "Backquote")) {
      if (store.get().terminalSupported) {
        e.preventDefault();
        store.set({ terminalOpen: !store.get().terminalOpen });
      }
      return;
    }
    // Cmd+Shift+M -> Model picker
    if (mod && e.shiftKey && e.key.toLowerCase() === "m") {
      e.preventDefault();
      store.set({ overlay: "model-picker" });
      return;
    }

    // Cmd+Shift+F -> Focus sidebar search
    if (mod && e.shiftKey && e.key.toLowerCase() === "f") {
      e.preventDefault();
      store.set({ leftOpen: true });
      setTimeout(() => {
        const inp = document.querySelector<HTMLInputElement>('[data-hermes-sidebar-search="1"]');
        inp?.focus();
      }, 20);
      return;
    }

    // Cmd+F -> In-transcript find bar
    if (mod && !e.shiftKey && e.key.toLowerCase() === "f") {
      e.preventDefault();
      store.set({ findBarOpen: !store.get().findBarOpen });
      return;
    }

    // Alt+N or Meta+Ctrl+N -> New session; Meta+Ctrl+Shift+N -> New window; Meta+Ctrl+T -> New tab (upstream actions.ts:176-178)
    if ((e.metaKey && e.ctrlKey && e.shiftKey && e.key.toLowerCase() === "n")) {
      e.preventDefault();
      window.open(window.location.href, "_blank", "noopener");
      return;
    }
    if ((e.altKey && !mod && e.key.toLowerCase() === "n") || (e.metaKey && e.ctrlKey && !e.shiftKey && e.key.toLowerCase() === "n")) {
      e.preventDefault();
      const st = shell.getState();
      shell.createDurableConversation({ title: "New session", cwd: st.cwd, model: st.activeModel });
      return;
    }
    if ((e.metaKey && e.ctrlKey && e.key.toLowerCase() === "t")) {
      e.preventDefault();
      const st = shell.getState();
      shell.createDurableConversation({ title: "New session", cwd: st.cwd, model: st.activeModel });
      shell.setRoute("coding");
      return;
    }
    // Ctrl+1..9 or Alt+1..9 -> Jump to session slot N (durable first, then sessions)
    if (((e.ctrlKey && !e.metaKey && !e.altKey) || (e.altKey && !mod)) && /^[1-9]$/.test(e.key)) {
      const idx = Number(e.key) - 1;
      const st = shell.getState();
      const combined: Array<{ kind: "durable"; id: string } | { kind: "session"; sess: NonNullable<ShellState["sessions"]>[number] }> = [];
      for (const d of st.durableConversations || []) {
        if (!d.archived) combined.push({ kind: "durable", id: d.id });
      }
      for (const sItem of st.sessions || []) {
        combined.push({ kind: "session", sess: sItem });
      }
      const pick = combined[idx];
      if (pick) {
        e.preventDefault();
        if (pick.kind === "durable") void shell.selectDurableConversation(pick.id);
        else shell.selectSession(pick.sess);
        store.set({ overlay: null });
        shell.setRoute("coding");
      }
      return;
    }
    // Alt+T -> Cycle reasoning / thinking level when supported by active harness
    if (e.altKey && !mod && e.key.toLowerCase() === "t") {
      const st = shell.getState();
      const levels = Array.isArray(st.thinkingLevels) ? st.thinkingLevels : [];
      if (levels.length > 0 && typeof shell.setThinkingLevel === "function") {
        e.preventDefault();
        const curIdx = levels.indexOf(st.thinkingLevel || "");
        const next = levels[(curIdx + 1) % levels.length];
        shell.setThinkingLevel(next).then(() => store.notify(`Thinking: ${next}`)).catch(() => {});
      }
      return;
    }

    // PageUp / PageDown outside inputs -> scroll transcript page
    if (!isEditable && !mod && (e.key === "PageUp" || e.key === "PageDown")) {
      const scroller = document.querySelector<HTMLElement>('[data-hermes-transcript="1"]');
      if (scroller) {
        e.preventDefault();
        const delta = Math.max(160, scroller.clientHeight * 0.8);
        scroller.scrollBy({ top: e.key === "PageDown" ? delta : -delta, behavior: "smooth" });
      }
      return;
    }

    // Inline approval keyboard shortcuts (y = Allow once, n = Deny) when approval pending and not typing
    if (!isEditable && !mod && !e.altKey && (e.key === "y" || e.key === "n")) {
      const pending = typeof shell.getPendingRequests === "function" ? shell.getPendingRequests() : shell.getState().pendingRequests || [];
      const appr = pending.find((r) => r.kind === "approval");
      if (appr && typeof shell.respondApproval === "function") {
        e.preventDefault();
        shell.respondApproval(appr.id, e.key === "y" ? "once" : "deny").catch(() => {});
        return;
      }
    }

    // Type-to-focus composer when typing a printable character outside inputs & overlays
    if (!isEditable && !mod && !e.altKey && !store.get().overlay && e.key.length === 1 && e.key !== " ") {
      const ta = document.querySelector<HTMLTextAreaElement>('[data-hermes-composer-input="1"]');
      if (ta) {
        ta.focus();
      }
    }
    // Ctrl+Tab, Meta+Ctrl+]/[ , Alt+]/[ -> MRU session switcher (matches upstream actions.ts:181-182 browser defaults)
    const isNextSw = (e.ctrlKey && e.key === "Tab" && !e.shiftKey) || (e.metaKey && e.ctrlKey && e.key === "]") || (e.altKey && !mod && e.key === "]");
    const isPrevSw = (e.ctrlKey && e.key === "Tab" && e.shiftKey) || (e.metaKey && e.ctrlKey && e.key === "[") || (e.altKey && !mod && e.key === "[");
    if (isNextSw || isPrevSw) {
      e.preventDefault();
      const cur = store.get();
      const step = isPrevSw ? -1 : 1;
      store.set({
        overlay: "switcher",
        switcherIndex: cur.overlay === "switcher" ? Math.max(0, cur.switcherIndex + step) : 0,
      });
      return;
    }
    if (store.get().overlay === "switcher" && (e.key === "ArrowDown" || e.key === "ArrowUp" || e.key === "Enter")) {
      e.preventDefault();
      const cur = store.get();
      const st = shell.getState();
      const combined: Array<{ kind: "durable"; id: string } | { kind: "session"; sess: NonNullable<ShellState["sessions"]>[number] }> = [];
      for (const d of st.durableConversations || []) {
        if (!d.archived) combined.push({ kind: "durable", id: d.id });
      }
      for (const sItem of st.sessions || []) {
        combined.push({ kind: "session", sess: sItem });
      }
      if (combined.length === 0) return;
      if (e.key === "ArrowDown") {
        store.set({ switcherIndex: (cur.switcherIndex + 1) % combined.length });
      } else if (e.key === "ArrowUp") {
        store.set({ switcherIndex: (cur.switcherIndex - 1 + combined.length) % combined.length });
      } else if (e.key === "Enter") {
        const pick = combined[cur.switcherIndex % combined.length];
        if (pick.kind === "durable") void shell.selectDurableConversation(pick.id);
        else shell.selectSession(pick.sess);
        store.set({ overlay: null });
      }
      return;
    }
    // Shift+X -> Toggle dark/light theme (when not typing in an input)
    if (!isEditable && !mod && e.shiftKey && e.key === "X") {
      e.preventDefault();
      shell.toggleTheme();
      return;
    }

    // / outside inputs -> focus composer
    if (!isEditable && !mod && e.key === "/") {
      const ta = document.querySelector<HTMLTextAreaElement>('[data-hermes-composer-input="1"]');
      if (ta) {
        e.preventDefault();
        ta.focus();
      }
    }
  };
  window.addEventListener("keydown", onKeyDown, true);
  return () => window.removeEventListener("keydown", onKeyDown, true);
}
