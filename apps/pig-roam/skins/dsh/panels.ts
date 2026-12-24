// Right sidebar docking panel (Files, Preview, Changes Review, Guide),
// Plugins full-page panel, Settings modal (General, Models, Plugins — only live controls),
// and Keyboard Shortcuts reference modal.

import { escapeHtml, type PiGRoamShell, type ShellState } from "@pig-roam/app/v1/web";
import { svgIcon } from "./icons";
import type { DshStore, SettingsSectionId } from "./state";
import { disposeTerminalTab, mountTerminalTab } from "./terminal";
export function renderRightSidebar(
  el: HTMLElement,
  shell: PiGRoamShell,
  shellState: ShellState,
  store: DshStore,
  isNarrow: boolean
): void {
  const ui = store.get();
  el.className = "dsh-rightbar-col";
  el.dataset.open = ui.rightbarOpen ? "true" : "false";
  el.dataset.fullscreen = ui.rightbarFullscreen || (isNarrow && ui.rightbarOpen) ? "true" : "false";
  el.innerHTML = "";
  if (!ui.rightbarOpen) return;

  // 1. 38px Tab Strip
  const strip = document.createElement("div");
  strip.className = "dsh-right-tabstrip";

  const tabsWrap = document.createElement("div");
  tabsWrap.className = "dsh-right-tabs";
  tabsWrap.setAttribute("role", "tablist");

  for (const tab of ui.rightTabs) {
    const isActive = tab.id === ui.activeRightTabId;
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "dsh-right-tab";
    btn.setAttribute("role", "tab");
    btn.dataset.active = isActive ? "true" : "false";
    btn.innerHTML = `<span>${escapeHtml(tab.title)}</span>`;
    btn.onclick = () => store.set({ activeRightTabId: tab.id });

    const closeBtn = document.createElement("span");
    closeBtn.className = "dsh-tab-close-btn";
    closeBtn.innerHTML = svgIcon("close", 11);
    closeBtn.onclick = (ev) => {
      ev.stopPropagation();
      if (tab.kind === "terminal") {
        disposeTerminalTab(tab.id, shell);
      }
      store.closeRightTab(tab.id);
    };
    btn.appendChild(closeBtn);
    tabsWrap.appendChild(btn);
  }
  strip.appendChild(tabsWrap);

  const stripActions = document.createElement("div");
  stripActions.style.display = "flex";
  stripActions.style.alignItems = "center";
  stripActions.style.gap = "2px";

  const plusBtn = document.createElement("button");
  plusBtn.type = "button";
  plusBtn.className = "dsh-icon-btn";
  plusBtn.setAttribute("aria-label", "New tab");
  plusBtn.innerHTML = svgIcon("plus", 14);
  plusBtn.onclick = () => store.openRightTab("guide", "New Tab");
  stripActions.appendChild(plusBtn);

  const fsBtn = document.createElement("button");
  fsBtn.type = "button";
  fsBtn.className = "dsh-icon-btn";
  fsBtn.setAttribute("aria-label", "Toggle fullscreen");
  fsBtn.innerHTML = svgIcon("fullscreen", 14);
  fsBtn.onclick = () => store.set({ rightbarFullscreen: !ui.rightbarFullscreen });
  stripActions.appendChild(fsBtn);

  const closeRightBtn = document.createElement("button");
  closeRightBtn.type = "button";
  closeRightBtn.className = "dsh-icon-btn";
  closeRightBtn.setAttribute("aria-label", "Close right sidebar");
  closeRightBtn.innerHTML = svgIcon("close", 14);
  closeRightBtn.onclick = () => store.set({ rightbarOpen: false, rightbarFullscreen: false });
  stripActions.appendChild(closeRightBtn);

  strip.appendChild(stripActions);
  el.appendChild(strip);

  // 2. 38px Pane Header
  const activeTab = ui.rightTabs.find((t) => t.id === ui.activeRightTabId) || ui.rightTabs[0];
  const paneHead = document.createElement("div");
  paneHead.className = "dsh-right-pane-header";
  const paneTitle = document.createElement("span");
  paneTitle.textContent = activeTab?.filePath || activeTab?.title || "Workspace";
  paneHead.appendChild(paneTitle);
  if (activeTab?.kind === "preview" && activeTab.filePath && shellState.selectedFileContent) {
    const addSnippetBtn = document.createElement("button");
    addSnippetBtn.type = "button";
    addSnippetBtn.className = "dsh-outline-btn dsh-pane-action-btn";
    addSnippetBtn.textContent = "Add snippet";
    addSnippetBtn.onclick = () => {
      const content = shellState.selectedFileContent || "";
      const lines = content.split("\n");
      const excerpt = lines.slice(0, 60).join("\n");
      store.set((prev) => ({
        contextSnippets: [
          ...prev.contextSnippets,
          { path: activeTab.filePath!, startLine: 1, endLine: Math.min(lines.length, 60), text: excerpt },
        ],
      }));
      store.showToast(`Added snippet from ${activeTab.filePath}`);
    };
    paneHead.appendChild(addSnippetBtn);
  }
  el.appendChild(paneHead);
  // 3. Pane Body
  const body = document.createElement("div");
  body.className = "dsh-right-pane-body";

  if (!activeTab || activeTab.kind === "guide") {
    const grid = document.createElement("div");
    grid.className = "dsh-card-grid";
    const entries: Array<{ kind: "files" | "changes" | "terminal"; title: string; desc: string; icon: "folder-open" | "files-diff" | "terminal" }> = [
      { kind: "files", title: "Files", desc: "Browse workspace files and preview documents", icon: "folder-open" },
      { kind: "changes", title: "Changes Review", desc: "Inspect git diff hunks across modified files", icon: "files-diff" },
    ];
    if (ui.terminalSupported) {
      entries.push({
        kind: "terminal",
        title: "Terminal",
        desc: "Interactive PTY shell in the active workspace",
        icon: "terminal",
      });
    }
    for (const entry of entries) {
      const card = document.createElement("button");
      card.type = "button";
      card.className = "dsh-card dsh-guide-card";
      card.innerHTML = `<div class="dsh-guide-card-title">${svgIcon(entry.icon, 16)}<span>${entry.title}</span></div><div class="dsh-muted-12">${entry.desc}</div>`;
      card.onclick = () => store.openRightTab(entry.kind, entry.title);
      grid.appendChild(card);
    }
    body.appendChild(grid);
  } else if (activeTab.kind === "terminal") {
    mountTerminalTab(body, activeTab.id, shell, shellState.theme, shellState.cwd);
  } else if (activeTab.kind === "files") {
    const files = shellState.workspaceFiles || [];
    const toolbar = document.createElement("div");
    toolbar.className = "dsh-files-toolbar";
    toolbar.setAttribute("data-dsh-files-toolbar", "true");
    const countLabel = document.createElement("span");
    countLabel.className = "dsh-muted-12";
    countLabel.textContent = `${files.length} item${files.length === 1 ? "" : "s"}`;
    toolbar.appendChild(countLabel);
    if (typeof shell.createFile === "function") {
      const newFileBtn = document.createElement("button");
      newFileBtn.type = "button";
      newFileBtn.className = "dsh-outline-btn dsh-pane-action-btn";
      newFileBtn.setAttribute("data-dsh-file-create", "true");
      newFileBtn.setAttribute("aria-label", "New file");
      newFileBtn.textContent = "+ New file";
      newFileBtn.onclick = () => {
        const rel = window.prompt("New file relative path (e.g. notes.md):", "");
        if (!rel || !rel.trim()) return;
        const trimmed = rel.trim();
        void shell
          .createFile(trimmed, "")
          .then((res) => {
            store.showToast(`Created ${res.path}`);
            void shell.selectFile(res.path);
            store.openRightTab("preview", res.path.split("/").pop() || res.path, res.path);
          })
          .catch((err: unknown) => {
            store.showToast(err instanceof Error ? err.message : "Failed to create file");
          });
      };
      toolbar.appendChild(newFileBtn);
    }
    body.appendChild(toolbar);

    if (files.length === 0) {
      const empty = document.createElement("div");
      empty.className = "dsh-muted-13";
      empty.textContent = "No workspace files indexed yet.";
      body.appendChild(empty);
    } else {
      for (const raw of files.slice(0, 120) as unknown[]) {
        const f =
          typeof raw === "string"
            ? raw
            : raw && typeof raw === "object" && "path" in raw && typeof raw.path === "string"
              ? raw.path
              : raw && typeof raw === "object" && "name" in raw && typeof raw.name === "string"
                ? raw.name
                : String(raw);
        const rowWrap = document.createElement("div");
        rowWrap.className = "dsh-file-row-wrap";

        const row = document.createElement("button");
        row.type = "button";
        row.className = "dsh-file-row";
        row.innerHTML = `${svgIcon("file", 14)}<span>${escapeHtml(f)}</span>`;
        row.onclick = () => {
          void shell.selectFile(f);
          store.openRightTab("preview", f.split("/").pop() || f, f);
        };
        rowWrap.appendChild(row);

        if (typeof shell.renameFile === "function" || typeof shell.deleteFile === "function") {
          const rowActs = document.createElement("div");
          rowActs.className = "dsh-file-row-actions";
          if (typeof shell.renameFile === "function") {
            const renBtn = document.createElement("button");
            renBtn.type = "button";
            renBtn.className = "dsh-icon-btn";
            renBtn.setAttribute("data-dsh-file-rename", f);
            renBtn.setAttribute("aria-label", `Rename ${f}`);
            renBtn.title = "Rename file";
            renBtn.innerHTML = svgIcon("edit", 13);
            renBtn.onclick = (ev) => {
              ev.stopPropagation();
              const nextPath = window.prompt("Rename file to:", f);
              if (!nextPath || !nextPath.trim() || nextPath.trim() === f) return;
              void shell
                .renameFile(f, nextPath.trim())
                .then((res) => store.showToast(`Renamed to ${res.path}`))
                .catch((err: unknown) => {
                  store.showToast(err instanceof Error ? err.message : "Failed to rename file");
                });
            };
            rowActs.appendChild(renBtn);
          }
          if (typeof shell.deleteFile === "function") {
            const delBtn = document.createElement("button");
            delBtn.type = "button";
            delBtn.className = "dsh-icon-btn dsh-danger-btn";
            delBtn.setAttribute("data-dsh-file-delete", f);
            delBtn.setAttribute("aria-label", `Delete ${f}`);
            delBtn.title = "Delete file";
            delBtn.innerHTML = svgIcon("trash", 13);
            delBtn.onclick = (ev) => {
              ev.stopPropagation();
              if (!window.confirm(`Permanently delete "${f}"?`)) return;
              void shell
                .deleteFile(f)
                .then(() => store.showToast(`Deleted ${f}`))
                .catch((err: unknown) => {
                  store.showToast(err instanceof Error ? err.message : "Failed to delete file");
                });
            };
            rowActs.appendChild(delBtn);
          }
          rowWrap.appendChild(rowActs);
        }
        body.appendChild(rowWrap);
      }
    }
  } else if (activeTab.kind === "preview") {
    const pre = document.createElement("pre");
    pre.className = "dsh-code-pre";
    pre.style.background = "var(--dsw-alias-markdown-code-block)";
    pre.style.borderRadius = "var(--dsw-radius-md)";
    pre.style.padding = "12px";
    pre.textContent = shellState.selectedFileContent || `// Select a file to preview (${activeTab.filePath || ""})`;
    body.appendChild(pre);
  } else if (activeTab.kind === "changes") {
    const diff = shellState.gitDiff || "";
    if (!diff.trim()) {
      body.innerHTML = `<div class="dsh-muted-13">Working tree clean — no uncommitted diffs.</div>`;
    } else {
      const changedFiles = Array.from(
        new Set(
          diff
            .split("\n")
            .filter((l) => l.startsWith("diff --git "))
            .map((l) => l.split(" b/")[1]?.trim() || "")
            .filter(Boolean)
        )
      );
      if (
        typeof shell.gitStage === "function" ||
        typeof shell.gitUnstage === "function" ||
        typeof shell.gitDiscard === "function" ||
        typeof shell.gitCommit === "function"
      ) {
        const bar = document.createElement("div");
        bar.className = "dsh-changes-bar";
        bar.setAttribute("data-dsh-changes-bar", "true");

        const actRow = document.createElement("div");
        actRow.className = "dsh-changes-actions";
        const mkGitBtn = (label: string, onClick: () => Promise<unknown>, isDanger = false) => {
          const b = document.createElement("button");
          b.type = "button";
          b.className = isDanger ? "dsh-outline-btn dsh-danger-btn" : "dsh-outline-btn";
          b.textContent = label;
          b.onclick = () => {
            void onClick()
              .then(() => store.showToast(`Git: ${label}`))
              .catch((err: unknown) => {
                store.showToast(err instanceof Error ? err.message : "Git operation failed");
              });
          };
          return b;
        };
        if (typeof shell.gitStage === "function") {
          actRow.appendChild(mkGitBtn("Stage all", () => shell.gitStage(changedFiles.length > 0 ? changedFiles : ".")));
        }
        if (typeof shell.gitUnstage === "function") {
          actRow.appendChild(mkGitBtn("Unstage all", () => shell.gitUnstage(changedFiles.length > 0 ? changedFiles : ".")));
        }
        if (typeof shell.gitDiscard === "function") {
          actRow.appendChild(
            mkGitBtn(
              "Discard",
              () => {
                const targets = changedFiles.length > 0 ? changedFiles : ["."];
                if (!window.confirm(`Discard uncommitted changes in ${targets.length} file(s)?`)) {
                  return Promise.resolve();
                }
                return shell.gitDiscard(targets);
              },
              true
            )
          );
        }
        bar.appendChild(actRow);

        if (typeof shell.gitCommit === "function") {
          const commitRow = document.createElement("div");
          commitRow.className = "dsh-changes-commit-row";
          const commitInput = document.createElement("input");
          commitInput.type = "text";
          commitInput.className = "dsh-text-input";
          commitInput.placeholder = "Commit message...";
          commitInput.setAttribute("aria-label", "Commit message");
          commitInput.value = ui.gitCommitMessage;
          commitInput.oninput = () => store.set({ gitCommitMessage: commitInput.value });

          const commitBtn = document.createElement("button");
          commitBtn.type = "button";
          commitBtn.className = "dsh-primary-btn";
          commitBtn.textContent = "Commit";
          commitBtn.onclick = () => {
            const msg = commitInput.value.trim();
            if (!msg) return;
            void shell
              .gitCommit(msg, { stageAll: true })
              .then(() => {
                store.set({ gitCommitMessage: "" });
                store.showToast("Committed changes");
              })
              .catch((err: unknown) => {
                store.showToast(err instanceof Error ? err.message : "Commit failed");
              });
          };
          commitRow.append(commitInput, commitBtn);
          bar.appendChild(commitRow);
        }
        body.appendChild(bar);
      }

      const pre = document.createElement("pre");
      pre.className = "dsh-code-pre";
      pre.innerHTML = diff
        .split("\n")
        .map((line) => {
          if (line.startsWith("+") && !line.startsWith("+++")) return `<span class="dsh-diff-add">${escapeHtml(line)}</span>`;
          if (line.startsWith("-") && !line.startsWith("---")) return `<span class="dsh-diff-del">${escapeHtml(line)}</span>`;
          return `<span>${escapeHtml(line)}</span>`;
        })
        .join("\n");
      body.appendChild(pre);
    }
  }

  el.appendChild(body);
}

export function renderPluginsPage(
  el: HTMLElement,
  shell: PiGRoamShell,
  shellState: ShellState,
  store: DshStore
): void {
  const wrap = document.createElement("div");
  wrap.className = "dsh-page-wrap";
  const inner = document.createElement("div");
  inner.className = "dsh-page-inner";

  const head = document.createElement("div");
  head.className = "dsh-page-head";
  head.innerHTML = `<h1 class="dsh-page-title">Plugins</h1>`;
  const headActions = document.createElement("div");
  headActions.className = "dsh-changes-actions";
  if (typeof shell.reloadServer === "function") {
    const reloadBtn = document.createElement("button");
    reloadBtn.type = "button";
    reloadBtn.className = "dsh-outline-btn";
    reloadBtn.setAttribute("data-dsh-reload-server", "true");
    reloadBtn.textContent = "Reload Server";
    reloadBtn.onclick = () => {
      void shell
        .reloadServer()
        .then(() => store.showToast("Server reloaded"))
        .catch((err: unknown) => {
          store.showToast(err instanceof Error ? err.message : "Failed to reload server");
        });
    };
    headActions.appendChild(reloadBtn);
  }
  const applyBtn = document.createElement("button");
  applyBtn.type = "button";
  applyBtn.className = "dsh-outline-btn";
  applyBtn.textContent = shellState.applying ? "Applying..." : "Reload Plugins";
  applyBtn.onclick = () => {
    void shell.applyPlugins();
    store.showToast("Applying plugins...");
  };
  headActions.appendChild(applyBtn);
  head.appendChild(headActions);
  inner.appendChild(head);

  const grid = document.createElement("div");
  grid.className = "dsh-card-grid";
  const plugins = shellState.loadedPlugins || [];
  if (plugins.length === 0) {
    grid.innerHTML = `<div class="dsh-card"><strong>No plugins loaded</strong><div class="dsh-muted-12">Install plugins in your PiG Roam plugins directory and reload.</div></div>`;
  } else {
    for (const name of plugins) {
      const card = document.createElement("div");
      card.className = "dsh-card";
      card.innerHTML =
        `<div class="dsh-card-row-between">` +
          `<strong>${escapeHtml(name)}</strong>` +
          `<span class="dsh-exit-badge">active</span>` +
        `</div>` +
        `<div class="dsh-muted-12">Loaded via PiG Roam Chord runtime</div>`;
      grid.appendChild(card);
    }
  }
  inner.appendChild(grid);
  wrap.appendChild(inner);
  el.appendChild(wrap);
}

export function renderSettingsModal(
  parent: HTMLElement,
  shell: PiGRoamShell,
  shellState: ShellState,
  store: DshStore
): void {
  const ui = store.get();
  if (!ui.settingsOpen) return;

  const overlay = document.createElement("div");
  overlay.className = "dsh-modal-overlay";
  overlay.setAttribute("role", "dialog");
  overlay.setAttribute("aria-modal", "true");
  overlay.setAttribute("aria-label", "Settings");

  const mask = document.createElement("div");
  mask.className = "dsh-modal-mask";
  mask.onclick = () => store.set({ settingsOpen: false });
  overlay.appendChild(mask);

  const panel = document.createElement("div");
  panel.className = "dsh-settings-panel";
  panel.setAttribute("data-dsh-rounded", "");

  const titleEl = document.createElement("div");
  titleEl.className = "dsh-settings-title";
  titleEl.textContent = "Settings";
  panel.appendChild(titleEl);

  const nav = document.createElement("nav");
  nav.className = "dsh-settings-nav";
  nav.setAttribute("aria-label", "Settings sections");

  // Only sections with real live controls backed by PiG Roam shell / skin state
  const sections: Array<{ id: SettingsSectionId; label: string; icon: "settings" | "database" | "plugins" }> = [
    { id: "general", label: "General", icon: "settings" },
    { id: "models", label: "Models", icon: "database" },
    { id: "plugins", label: "Plugins", icon: "plugins" },
  ];

  for (const sec of sections) {
    const cell = document.createElement("button");
    cell.type = "button";
    cell.className = "dsh-settings-nav-cell";
    cell.setAttribute("aria-selected", String(ui.settingsSection === sec.id));
    cell.innerHTML = `${svgIcon(sec.icon, 16)}<span>${escapeHtml(sec.label)}</span>`;
    cell.onclick = () => store.set({ settingsSection: sec.id });
    nav.appendChild(cell);
  }
  panel.appendChild(nav);

  const header = document.createElement("div");
  header.className = "dsh-settings-header";
  const activeMeta = sections.find((s) => s.id === ui.settingsSection) || sections[0];

  const mobileTitle = document.createElement("span");
  mobileTitle.className = "dsh-settings-mobile-title";
  mobileTitle.textContent = "Settings";
  header.appendChild(mobileTitle);

  const closeBtn = document.createElement("button");
  closeBtn.type = "button";
  closeBtn.className = "dsh-icon-btn";
  closeBtn.setAttribute("aria-label", "Close");
  closeBtn.innerHTML = svgIcon("close", 16);
  closeBtn.onclick = () => store.set({ settingsOpen: false });
  header.appendChild(closeBtn);
  panel.appendChild(header);
  const options = document.createElement("div");
  options.className = "dsh-settings-options";

  const pageHeading = document.createElement("h2");
  pageHeading.className = "dsh-settings-page-title";
  pageHeading.textContent = activeMeta.label;
  options.appendChild(pageHeading);

  const makeDropdownBtn = (label: string, ariaLabel: string, onClick: () => void): HTMLButtonElement => {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "dsh-dropdown-btn";
    b.setAttribute("aria-label", ariaLabel);
    b.setAttribute("aria-haspopup", "menu");
    b.innerHTML = `<span>${escapeHtml(label)}</span>${svgIcon("chevron-down", 12)}`;
    b.onclick = onClick;
    return b;
  };

  if (ui.settingsSection === "general") {
    // Group 1: Preferences (Appearance + Font size — both genuinely change the UI)
    const prefGroup = document.createElement("div");
    prefGroup.innerHTML = `<h3 class="dsh-settings-group-label">Preferences</h3>`;
    const prefCard = document.createElement("div");
    prefCard.className = "dsh-settings-card";
    const appRow = document.createElement("div");
    appRow.className = "dsh-settings-row";
    appRow.style.flexDirection = "column";
    appRow.style.alignItems = "stretch";
    appRow.innerHTML = `<div class="dsh-settings-row-title">Appearance</div>`;
    const appGrid = document.createElement("div");
    appGrid.className = "dsh-appearance-grid";

    const addThemeCard = (mode: "light" | "dark" | "system", label: string, icon: "sun" | "moon" | "monitor") => {
      const c = document.createElement("button");
      c.type = "button";
      c.className = "dsh-appearance-card";
      c.dataset.selected = ui.appearanceMode === mode ? "true" : "false";
      c.innerHTML = `${svgIcon(icon, 18)}<span>${label}</span>`;
      c.onclick = () => {
        store.set({ appearanceMode: mode });
        const target =
          mode === "system"
            ? window.matchMedia("(prefers-color-scheme: dark)").matches
              ? "dark"
              : "light"
            : mode;
        if (shellState.theme !== target) {
          shell.toggleTheme();
        }
      };
      appGrid.appendChild(c);
    };
    addThemeCard("light", "Light", "sun");
    addThemeCard("dark", "Dark", "moon");
    addThemeCard("system", "System", "monitor");
    appRow.appendChild(appGrid);
    prefCard.appendChild(appRow);

    const fontRow = document.createElement("div");
    fontRow.className = "dsh-settings-row";
    fontRow.innerHTML = `<div><div class="dsh-settings-row-title">Font size</div><div class="dsh-settings-row-desc">Only affects conversation content</div></div>`;
    const stepper = document.createElement("div");
    stepper.className = "dsh-font-stepper";
    const numBox = document.createElement("div");
    numBox.className = "dsh-font-num-box";
    const numVal = document.createElement("span");
    numVal.textContent = String(ui.contentFontSize);
    numBox.appendChild(numVal);
    const arrows = document.createElement("div");
    arrows.className = "dsh-step-arrows";
    const incBtn = document.createElement("button");
    incBtn.type = "button";
    incBtn.className = "dsh-step-btn";
    incBtn.setAttribute("aria-label", "Increase font size");
    incBtn.textContent = "▲";
    incBtn.onclick = () => store.set({ contentFontSize: Math.min(22, ui.contentFontSize + 1) });
    const decBtn = document.createElement("button");
    decBtn.type = "button";
    decBtn.className = "dsh-step-btn";
    decBtn.setAttribute("aria-label", "Decrease font size");
    decBtn.textContent = "▼";
    decBtn.onclick = () => store.set({ contentFontSize: Math.max(10, ui.contentFontSize - 1) });
    arrows.append(incBtn, decBtn);
    numBox.appendChild(arrows);
    stepper.appendChild(numBox);
    const unitSpan = document.createElement("span");
    unitSpan.style.fontSize = "13px";
    unitSpan.style.color = "var(--dsw-alias-label-secondary)";
    unitSpan.textContent = "px";
    stepper.appendChild(unitSpan);
    fontRow.appendChild(stepper);
    prefCard.appendChild(fontRow);

    prefGroup.appendChild(prefCard);
    options.appendChild(prefGroup);

    // Group 2: Chat experience (only controls that change live rendering)
    const chatGroup = document.createElement("div");
    chatGroup.innerHTML = `<h3 class="dsh-settings-group-label">Chat experience</h3>`;
    const chatCard = document.createElement("div");
    chatCard.className = "dsh-settings-card";
    const detRow = document.createElement("div");
    detRow.className = "dsh-settings-row";
    detRow.innerHTML = `<div><div class="dsh-settings-row-title">Work details</div><div class="dsh-settings-row-desc">Choose how much detail to show for tool calls</div></div>`;
    detRow.appendChild(
      makeDropdownBtn(ui.workDetails === "detailed" ? "Detailed" : "Compact", "Work details", () => {
        store.set({ workDetails: ui.workDetails === "detailed" ? "compact" : "detailed" });
      })
    );
    chatCard.appendChild(detRow);

    const collRow = document.createElement("div");
    collRow.className = "dsh-settings-row";
    collRow.innerHTML = `<div><div class="dsh-settings-row-title">When to Collapse Work Details</div><div class="dsh-settings-row-desc">Choose when to automatically collapse work details</div></div>`;
    collRow.appendChild(
      makeDropdownBtn(ui.collapseTiming === "on-completion" ? "After completion" : "Never", "When to Collapse Work Details", () => {
        store.set({ collapseTiming: ui.collapseTiming === "on-completion" ? "manual" : "on-completion" });
      })
    );
    chatCard.appendChild(collRow);

    const devRow = document.createElement("div");
    devRow.className = "dsh-settings-row";
    devRow.innerHTML = `<div><div class="dsh-settings-row-title">Show coding view</div><div class="dsh-settings-row-desc">Shows Trajectory tab in conversation header</div></div>`;
    const devSw = document.createElement("button");
    devSw.type = "button";
    devSw.className = "dsh-switch";
    devSw.setAttribute("role", "switch");
    devSw.setAttribute("aria-checked", String(ui.developerTools));
    devSw.onclick = () => store.set({ developerTools: !ui.developerTools });
    devRow.appendChild(devSw);
    chatCard.appendChild(devRow);

    chatGroup.appendChild(chatCard);
    options.appendChild(chatGroup);

    // Group 3: Interaction and shortcuts
    const interGroup = document.createElement("div");
    interGroup.innerHTML = `<h3 class="dsh-settings-group-label">Interaction and shortcuts</h3>`;
    const interCard = document.createElement("div");
    interCard.className = "dsh-settings-card";
    const busyRow = document.createElement("div");
    busyRow.className = "dsh-settings-row";
    busyRow.innerHTML = `<div><div class="dsh-settings-row-title">Send behavior while busy</div><div class="dsh-settings-row-desc">What Enter and the Send button do while the agent is running</div></div>`;
    busyRow.appendChild(
      makeDropdownBtn(ui.busyEnterMode === "queue" ? "Queue" : "Steer", "Send behavior while busy", () => {
        store.set({ busyEnterMode: ui.busyEnterMode === "queue" ? "steer" : "queue" });
      })
    );
    interCard.appendChild(busyRow);

    const scRow = document.createElement("div");
    scRow.className = "dsh-settings-row";
    scRow.innerHTML = `<div><div class="dsh-settings-row-title">Keyboard shortcuts</div><div class="dsh-settings-row-desc">View available shortcuts and input actions</div></div>`;
    const viewScBtn = document.createElement("button");
    viewScBtn.type = "button";
    viewScBtn.className = "dsh-dropdown-btn";
    viewScBtn.textContent = "View shortcuts";
    viewScBtn.onclick = () => store.set({ settingsOpen: false, shortcutsOpen: true });
    scRow.appendChild(viewScBtn);
    interCard.appendChild(scRow);

    interGroup.appendChild(interCard);
    options.appendChild(interGroup);
  } else if (ui.settingsSection === "models") {
    if (typeof shell.connectProvider === "function") {
      const connCard = document.createElement("div");
      connCard.className = "dsh-settings-card";
      connCard.setAttribute("data-dsh-connect-provider", "true");
      const connForm = document.createElement("form");
      connForm.className = "dsh-connect-form";

      const keySel = document.createElement("select");
      keySel.className = "dsh-select";
      keySel.setAttribute("aria-label", "Provider secret key");
      for (const k of ["OPENAI_API_KEY", "ANTHROPIC_API_KEY", "GEMINI_API_KEY", "OPENROUTER_API_KEY", "XAI_API_KEY"]) {
        const opt = document.createElement("option");
        opt.value = k;
        opt.textContent = k;
        opt.selected = ui.connectProviderKey === k;
        keySel.appendChild(opt);
      }
      keySel.onchange = () => store.set({ connectProviderKey: keySel.value });

      const apiInp = document.createElement("input");
      apiInp.type = "password";
      apiInp.className = "dsh-text-input";
      apiInp.placeholder = "Paste provider API key...";
      apiInp.setAttribute("aria-label", "Provider API key");
      apiInp.value = ui.connectApiKey;
      apiInp.oninput = () => store.set({ connectApiKey: apiInp.value });

      const connBtn = document.createElement("button");
      connBtn.type = "submit";
      connBtn.className = "dsh-primary-btn";
      connBtn.textContent = "Connect";

      connForm.onsubmit = (ev) => {
        ev.preventDefault();
        const secretKey = keySel.value.trim();
        const apiKey = apiInp.value.trim();
        if (!secretKey || !apiKey) {
          store.showToast("Secret key and API key are required");
          return;
        }
        void shell
          .connectProvider(secretKey, apiKey)
          .then(() => {
            store.set({ connectApiKey: "" });
            store.showToast(`Connected ${secretKey}`);
          })
          .catch((err: unknown) => {
            store.showToast(err instanceof Error ? err.message : "Failed to connect provider");
          });
      };
      connForm.append(keySel, apiInp, connBtn);
      connCard.appendChild(connForm);
      options.appendChild(connCard);
    }

    const card = document.createElement("div");
    card.className = "dsh-settings-card";
    const models = shellState.models || [];
    if (models.length === 0) {
      card.innerHTML = `<div class="dsh-settings-row"><div class="dsh-settings-row-title">Active model</div><span class="dsh-muted-text">${escapeHtml(shellState.activeModel || "None configured")}</span></div>`;
    } else {
      for (const m of models) {
        const row = document.createElement("div");
        row.className = "dsh-settings-row";
        const ctxNote =
          typeof m.contextWindow === "number" && m.contextWindow > 0
            ? ` · ${m.contextWindow.toLocaleString()} context`
            : m.context
              ? ` · ${m.context} context`
              : "";
        row.innerHTML = `<div><div class="dsh-settings-row-title">${escapeHtml(m.id)}</div><div class="dsh-settings-row-desc">${escapeHtml((m.provider || "PiG") + ctxNote)}</div></div>`;
        const pick = document.createElement("button");
        pick.type = "button";
        pick.className = "dsh-outline-btn";
        pick.textContent = shellState.activeModel === m.id ? "Active" : "Select";
        pick.onclick = () => shell.setModel(m.id);
        row.appendChild(pick);
        card.appendChild(row);
      }
    }
    options.appendChild(card);
  } else if (ui.settingsSection === "plugins") {
    const card = document.createElement("div");
    card.className = "dsh-settings-card";
    const row = document.createElement("div");
    row.className = "dsh-settings-row";
    row.innerHTML = `<div><div class="dsh-settings-row-title">Loaded Plugins (${(shellState.loadedPlugins || []).length})</div><div class="dsh-settings-row-desc">Open the Plugins page to inspect or reload plugins</div></div>`;
    const btnGroup = document.createElement("div");
    btnGroup.className = "dsh-changes-actions";
    if (typeof shell.reloadServer === "function") {
      const reloadBtn = document.createElement("button");
      reloadBtn.type = "button";
      reloadBtn.className = "dsh-outline-btn";
      reloadBtn.textContent = "Reload Server";
      reloadBtn.onclick = () => {
        void shell
          .reloadServer()
          .then(() => store.showToast("Server reloaded"))
          .catch((err: unknown) => {
            store.showToast(err instanceof Error ? err.message : "Failed to reload server");
          });
      };
      btnGroup.appendChild(reloadBtn);
    }
    const openBtn = document.createElement("button");
    openBtn.type = "button";
    openBtn.className = "dsh-outline-btn";
    openBtn.textContent = "Open Plugins";
    openBtn.onclick = () => store.set({ settingsOpen: false, activeMainPanel: "plugins" });
    btnGroup.appendChild(openBtn);
    row.appendChild(btnGroup);
    card.appendChild(row);
    options.appendChild(card);
  }

  panel.appendChild(options);
  overlay.appendChild(panel);
  parent.appendChild(overlay);
}

export function renderShortcutsModal(parent: HTMLElement, store: DshStore): void {
  const ui = store.get();
  if (!ui.shortcutsOpen) return;

  const overlay = document.createElement("div");
  overlay.className = "dsh-modal-overlay";
  overlay.setAttribute("role", "dialog");
  overlay.setAttribute("aria-modal", "true");
  overlay.setAttribute("aria-label", "Keyboard shortcuts");

  const mask = document.createElement("div");
  mask.className = "dsh-modal-mask";
  mask.onclick = () => store.set({ shortcutsOpen: false });
  overlay.appendChild(mask);

  const panel = document.createElement("div");
  panel.className = "dsh-card";
  panel.setAttribute("data-dsh-rounded", "");
  panel.style.position = "relative";
  panel.style.zIndex = "1";
  panel.style.width = "480px";
  panel.style.maxWidth = "calc(100vw - 32px)";
  panel.style.padding = "20px";
  panel.style.borderRadius = "var(--dsw-radius-panel)";
  panel.style.background = "var(--dsw-alias-bg-layer-2)";
  panel.style.boxShadow = "var(--dsw-elevation-prominent)";

  panel.innerHTML =
    `<div class="dsh-shortcuts-head">` +
      `<strong class="dsh-shortcuts-title">Keyboard shortcuts</strong>` +
      `<button type="button" class="dsh-icon-btn" data-close-shortcuts aria-label="Close">${svgIcon("close", 16)}</button>` +
    `</div>` +
    `<div class="dsh-settings-card">` +
      `<div class="dsh-settings-row"><span>Toggle left sidebar</span><span class="dsh-menu-shortcut">⌘⌥B</span></div>` +
      `<div class="dsh-settings-row"><span>New session</span><span class="dsh-menu-shortcut">⌘⌥N</span></div>` +
      `<div class="dsh-settings-row"><span>Search sessions</span><span class="dsh-menu-shortcut">⌘⌥K</span></div>` +
      `<div class="dsh-settings-row"><span>Open files</span><span class="dsh-menu-shortcut">⌘⌥P</span></div>` +
      `<div class="dsh-settings-row"><span>Settings</span><span class="dsh-menu-shortcut">⌘⌥,</span></div>` +
      `<div class="dsh-settings-row"><span>Shortcuts help</span><span class="dsh-menu-shortcut">⌘/</span></div>` +
    `</div>`;
  const closeBtn = panel.querySelector("[data-close-shortcuts]") as HTMLButtonElement | null;
  if (closeBtn) closeBtn.onclick = () => store.set({ shortcutsOpen: false });
  overlay.appendChild(panel);
  parent.appendChild(overlay);
}
