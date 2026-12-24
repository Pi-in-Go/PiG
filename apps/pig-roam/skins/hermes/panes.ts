// Left sidebar (SESSIONS/BOTS tabs, nav rows with keycap chips, Scheduled jobs,
// search shown only when sessions exist, blank state with No sessions yet + New project,
// sidebar footer with PiG brand mark and profile/cloud/more/connect icon row)
// and Right workspace panes (Files fixing FileEntry object rendering, Review, Preview) + Terminal.

import { escapeHtml, renderBrandMark, type PiGRoamShell, type SessionInfo, type ShellState } from "@pig-roam/app/v1/web";
import { ICONS } from "./icons";
import type { HermesStore, RightPaneTab } from "./state";

function filePathOf(entry: unknown): string {
  if (typeof entry === "string") return entry;
  if (entry && typeof entry === "object") {
    if ("path" in entry && typeof entry.path === "string" && entry.path) return entry.path;
    if ("name" in entry && typeof entry.name === "string" && entry.name) return entry.name;
  }
  return String(entry ?? "");
}

function isDirEntry(entry: unknown): boolean {
  return Boolean(entry && typeof entry === "object" && "isDir" in entry && entry.isDir);
}
export function renderLeftSidebar(
  el: HTMLElement,
  shell: PiGRoamShell,
  shellState: ShellState,
  store: HermesStore
): void {
  const s = store.get();
  el.innerHTML = "";
  el.className = "hd-sidebar";
  el.setAttribute("data-hermes-sidebar", "1");
  el.setAttribute("data-open", String(s.leftOpen));
  el.style.setProperty("--hd-left-width", `${s.leftWidth}px`);

  // Top SESSIONS tab strip
  const tabRow = document.createElement("div");
  tabRow.className = "hd-sidebar-tabs";
  tabRow.setAttribute("data-hermes-sidebar-tabs", "1");
  const tBtn = document.createElement("button");
  tBtn.type = "button";
  tBtn.className = "hd-pane-tab";
  tBtn.setAttribute("data-active", "true");
  tBtn.textContent = "SESSIONS";
  tBtn.onclick = () => shell.setRoute("coding");
  tabRow.appendChild(tBtn);
  el.appendChild(tabRow);

  // Top nav items: New session (with keycap chips ⌘ N), Capabilities, Messaging, Artifacts, Scheduled jobs
  const nav = document.createElement("nav");
  nav.className = "hd-nav-list";
  nav.setAttribute("aria-label", "Workspace navigation");

  const navItems = [
    {
      id: "new-session",
      label: "New session",
      icon: ICONS.newSession(15),
      kbdChips: ["⌘", "N"],
      active: false,
      onClick: () => {
        shell
          .createDurableConversation({ title: "New session", cwd: shellState.cwd, model: shellState.activeModel })
          .then(() => shell.setRoute("coding"))
          .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
      },
    },
    {
      id: "capabilities",
      label: "Capabilities",
      icon: ICONS.capabilities(15),
      kbdChips: [] as string[],
      active: shellState.activeRoute === "hermes-capabilities",
      onClick: () => shell.setRoute("hermes-capabilities"),
    },
    {
      id: "artifacts",
      label: "Artifacts",
      icon: ICONS.artifacts(15),
      kbdChips: [] as string[],
      active: shellState.activeRoute === "hermes-artifacts",
      onClick: () => shell.setRoute("hermes-artifacts"),
    },
  ];
  for (const item of navItems) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "hd-nav-btn";
    btn.setAttribute("data-active", String(item.active));
    btn.setAttribute("data-nav-id", item.id);
    const chipsHtml =
      item.kbdChips.length > 0
        ? `<span class="hd-kbd-chips">${item.kbdChips
            .map((k) => `<kbd class="hd-kbd-chip">${k}</kbd>`)
            .join("")}</span>`
        : "";
    btn.innerHTML = `${item.icon}<span class="hd-trunc-flex">${escapeHtml(
      item.label
    )}</span>${chipsHtml}`;
    btn.onclick = item.onClick;
    nav.appendChild(btn);
  }
  el.appendChild(nav);

  // Build unified session list from PiG Roam's durableConversations + sessions
  const allRows: Array<{
    id: string;
    kind: "durable" | "session";
    title: string;
    project: string;
    updatedAt: string;
    pinned: boolean;
    rawSession?: SessionInfo;
  }> = [];

  for (const d of shellState.durableConversations || []) {
    allRows.push({
      id: `durable:${d.id}`,
      kind: "durable",
      title: d.title || `Conversation ${d.id.slice(0, 8)}`,
      project: (shellState.cwd || ".").split(/[\\/]/).filter(Boolean).pop() || "workspace",
      updatedAt: d.updatedAt || d.createdAt || "",
      pinned: Boolean((d as { pinned?: boolean }).pinned),
    });
  }
  for (const sess of shellState.sessions || []) {
    allRows.push({
      id: sess.id,
      kind: "session",
      title: sess.title || sess.id.slice(0, 12),
      project: sess.project || (sess.cwd || ".").split(/[\\/]/).filter(Boolean).pop() || "workspace",
      updatedAt: sess.updatedAt || "",
      pinned: Boolean((sess as { pinned?: boolean }).pinned),
      rawSession: sess,
    });
  }
  const showSessionSections = allRows.length > 0 || Boolean(s.sidebarSearch.trim());

  if (!showSessionSections) {
    // Upstream SidebarBlankState: centered root-folder icon, "No sessions yet", "+ New project"
    const blank = document.createElement("div");
    blank.className = "hd-sidebar-blank";
    blank.setAttribute("data-hermes-sidebar-blank", "1");
    blank.innerHTML = `${ICONS.rootFolder(20)}<span>No sessions yet</span>`;
    const newSessBtn = document.createElement("button");
    newSessBtn.type = "button";
    newSessBtn.className = "hd-icon-btn";
    newSessBtn.style.cssText = "height:26px;padding:0 10px;font-size:12px;color:var(--ui-text-secondary);";
    newSessBtn.innerHTML = `${ICONS.plus(12)}<span>New session</span>`;
    newSessBtn.onclick = () => {
      shell
        .createDurableConversation({ title: "New session", cwd: shellState.cwd, model: shellState.activeModel })
        .then(() => shell.setRoute("coding"))
        .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
    };
    blank.appendChild(newSessBtn);
    el.appendChild(blank);
  } else {
    // Search field (shown only when sessions exist, matching upstream `showSessionSections`)
    const searchRow = document.createElement("div");
    searchRow.className = "hd-search-row";
    const searchBox = document.createElement("div");
    searchBox.className = "hd-search-box";
    searchBox.innerHTML = ICONS.search(12);
    const searchInput = document.createElement("input");
    searchInput.type = "search";
    searchInput.className = "hd-search-input";
    searchInput.setAttribute("data-hermes-sidebar-search", "1");
    searchInput.placeholder = "Search sessions…";
    searchInput.value = s.sidebarSearch;
    searchInput.oninput = () => store.set({ sidebarSearch: searchInput.value });
    searchBox.appendChild(searchInput);

    const filterBtn = document.createElement("button");
    filterBtn.type = "button";
    filterBtn.className = "hd-tb-btn";
    filterBtn.title = "Group & sort sessions";
    filterBtn.innerHTML = ICONS.filter(13);
    filterBtn.onclick = (e) => {
      const rect = filterBtn.getBoundingClientRect();
      store.set({
        contextMenu: {
          x: rect.left,
          y: rect.bottom + 4,
          items: [
            {
              id: "grp-flat",
              label: "Group: Flat",
              checked: s.sidebarGrouping === "flat",
              onSelect: () => store.set({ sidebarGrouping: "flat" }),
            },
            {
              id: "grp-project",
              label: "Group: By project",
              checked: s.sidebarGrouping === "project",
              onSelect: () => store.set({ sidebarGrouping: "project" }),
            },
            {
              id: "sort-recent",
              label: "Sort: Recent",
              checked: s.sidebarSort === "recent",
              onSelect: () => store.set({ sidebarSort: "recent" }),
            },
            {
              id: "sort-title",
              label: "Sort: Title",
              checked: s.sidebarSort === "title",
              onSelect: () => store.set({ sidebarSort: "title" }),
            },
          ],
        },
      });
      e.stopPropagation();
    };
    searchRow.append(searchBox, filterBtn);
    el.appendChild(searchRow);

    const q = s.sidebarSearch.trim().toLowerCase();
    const filtered = allRows
      .filter((r) => {
        if (s.activeProjectFilter && r.project !== s.activeProjectFilter) return false;
        if (!q) return true;
        return r.title.toLowerCase().includes(q) || r.project.toLowerCase().includes(q);
      })
      .sort((a, b) => {
        if (s.sidebarSort === "title") return a.title.localeCompare(b.title);
        const toMs = (v: unknown): number => {
          if (typeof v === "number") return v < 1e12 ? v * 1000 : v;
          if (typeof v === "string" && v) {
            const n = Number(v);
            if (Number.isFinite(n)) return n < 1e12 ? n * 1000 : n;
            const p = Date.parse(v);
            if (Number.isFinite(p)) return p;
          }
          return 0;
        };
        return toMs(b.updatedAt) - toMs(a.updatedAt);
      });

    const formatRelTime = (val: unknown): string => {
      if (!val) return "";
      const ts =
        typeof val === "number"
          ? val < 1e12
            ? val * 1000
            : val
          : Number.isFinite(Number(val))
            ? Number(val) < 1e12
              ? Number(val) * 1000
              : Number(val)
            : Date.parse(String(val));
      const ms = Date.now() - ts;
      if (!Number.isFinite(ms) || ms < 0) return "";
      const mins = Math.floor(ms / 60000);
      if (mins < 2) return "now";
      if (mins < 60) return `${mins}m`;
      const hrs = Math.floor(mins / 60);
      if (hrs < 24) return `${hrs}h`;
      return `${Math.floor(hrs / 24)}d`;
    };

    const scroll = document.createElement("div");
    scroll.className = "hd-sidebar-scroll";

    const renderRow = (r: (typeof allRows)[number]) => {
      const isActive =
        (r.kind === "durable" && `durable:${shellState.activeDurableId}` === r.id) ||
        (r.kind === "session" && shellState.activeSessionId === r.id);
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "hd-session-row";
      btn.setAttribute("data-active", String(isActive));
      btn.setAttribute("data-session-id", r.id);
      const dotStatus = isActive && shellState.streaming ? "running" : isActive ? "active" : "idle";
      const rel = formatRelTime(r.updatedAt);
      btn.innerHTML = `
        <span class="hd-session-dot" data-status="${dotStatus}"></span>
        <span class="hd-session-title">${escapeHtml(r.title)}</span>
        ${rel ? `<span class="hd-session-meta">${escapeHtml(rel)}</span>` : ""}
      `;
      btn.onclick = () => {
        shell.setRoute("coding");
        if (r.kind === "durable") {
          shell.selectDurableConversation(r.id.replace(/^durable:/, ""));
        } else if (r.rawSession) {
          shell.selectSession(r.rawSession);
        }
      };
      btn.oncontextmenu = (e) => {
        e.preventDefault();
        const durableId = r.kind === "durable" ? r.id.replace(/^durable:/, "") : null;
        const items = [
          ...(durableId
            ? [
                {
                  id: "pin",
                  label: r.pinned ? "Unpin session" : "Pin session",
                  onSelect: () => {
                    shell
                      .pinSession(durableId, !r.pinned)
                      .then(() => store.notify(r.pinned ? "Unpinned session" : "Pinned session"))
                      .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
                  },
                },
                {
                  id: "rename",
                  label: "Rename session…",
                  onSelect: () => {
                    const nextTitle = window.prompt("Rename session:", r.title);
                    if (nextTitle && nextTitle.trim()) {
                      shell
                        .renameSession(durableId, nextTitle.trim())
                        .then(() => store.notify("Renamed session"))
                        .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
                    }
                  },
                },
                ...(typeof shell.forkSession === "function"
                  ? [
                      {
                        id: "fork",
                        label: "Branch in new chat",
                        onSelect: () => {
                          shell
                            .forkSession(durableId)
                            .then(() => store.notify("Branched session"))
                            .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
                        },
                      },
                    ]
                  : []),
                ...(typeof shell.exportSession === "function"
                  ? [
                      {
                        id: "export-md",
                        label: "Export session (Markdown)",
                        onSelect: () => {
                          shell
                            .exportSession(durableId, "markdown")
                            .then((md) => {
                              const blob = new Blob([md], { type: "text/markdown;charset=utf-8" });
                              const url = URL.createObjectURL(blob);
                              const a = document.createElement("a");
                              a.href = url;
                              a.download = `${(r.title || durableId).replace(/[^a-z0-9._-]+/gi, "-")}.md`;
                              a.click();
                              URL.revokeObjectURL(url);
                              store.notify("Exported session");
                            })
                            .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
                        },
                      },
                    ]
                  : []),
                {
                  id: "compact",
                  label: "Compact session",
                  onSelect: () => {
                    shell
                      .compactSession(durableId)
                      .then(() => store.notify("Compacted session"))
                      .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
                  },
                },
                {
                  id: "archive",
                  label: "Archive session",
                  onSelect: () => {
                    shell
                      .archiveSession(durableId, true)
                      .then(() => store.notify("Archived session"))
                      .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
                  },
                },
                {
                  id: "delete",
                  label: "Delete session",
                  danger: true,
                  onSelect: () => {
                    if (!window.confirm(`Permanently delete "${r.title}"? This cannot be undone.`)) return;
                    shell
                      .deleteSession(durableId)
                      .then(() => store.notify("Deleted session"))
                      .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
                  },
                },
              ]
            : []),
          {
            id: "copy-id",
            label: "Copy session ID",
            onSelect: () => {
              navigator.clipboard?.writeText(r.id).catch(() => {});
              store.notify("Copied session ID");
            },
          },
        ];
        store.set({
          contextMenu: {
            x: e.clientX,
            y: e.clientY,
            items,
          },
        });
      };
      return btn;
    };

    if (s.sidebarGrouping === "project") {
      const projectNames = Array.from(new Set(allRows.map((r) => r.project).filter(Boolean)));
      if (projectNames.length > 0) {
        const projectEls = projectNames.map((proj) => {
          const btn = document.createElement("button");
          btn.type = "button";
          btn.className = "hd-session-row";
          btn.setAttribute("data-active", String(s.activeProjectFilter === proj));
          btn.innerHTML = `${ICONS.folder(13)}<span class="hd-session-title">${escapeHtml(proj)}</span>`;
          btn.onclick = () =>
            store.set({ activeProjectFilter: store.get().activeProjectFilter === proj ? null : proj });
          return btn;
        });
        scroll.appendChild(renderCollapsibleSection("projects", "Projects", projectEls, store));
      }
    }

    if (filtered.length === 0) {
      const empty = document.createElement("div");
      empty.style.cssText = "padding:18px 8px;text-align:center;font-size:0.75rem;color:var(--ui-text-tertiary);";
      empty.textContent = `No sessions matching "${s.sidebarSearch}"`;
      scroll.appendChild(empty);
    } else {
      const pinnedRows = filtered.filter((r) => r.pinned);
      const regularRows = filtered.filter((r) => !r.pinned);
      if (pinnedRows.length > 0) {
        scroll.appendChild(renderCollapsibleSection("pinned", "Pinned", pinnedRows.map(renderRow), store));
      }
      if (regularRows.length > 0 || pinnedRows.length === 0) {
        const shown = regularRows.slice(0, s.sidebarVisibleLimit);
        const rowEls = shown.map(renderRow);
        if (regularRows.length > s.sidebarVisibleLimit) {
          const moreBtn = document.createElement("button");
          moreBtn.type = "button";
          moreBtn.className = "hd-session-row";
          moreBtn.textContent = `Load more (${regularRows.length - s.sidebarVisibleLimit} remaining)…`;
          moreBtn.onclick = () => store.set({ sidebarVisibleLimit: store.get().sidebarVisibleLimit + 30 });
          rowEls.push(moreBtn);
        }
        scroll.appendChild(renderCollapsibleSection("recents", "Sessions", rowEls, store));
      }
    }
    el.appendChild(scroll);
  }

  // Sidebar footer: PiG brand mark (compact, in the profile-rail footer slot) + upstream footer action icons (+, cloud, ..., plug)
  const footer = document.createElement("div");
  footer.className = "hd-sidebar-footer";
  footer.setAttribute("data-hermes-sidebar-footer", "1");

  const brandWrap = document.createElement("div");
  renderBrandMark(brandWrap, {
    compact: true,
    onClick: () => shell.setRoute("coding"),
  });

  const iconsWrap = document.createElement("div");
  iconsWrap.className = "hd-sidebar-footer-icons";
  for (const [title, svgHtml, onClick] of [
    [
      "New session",
      ICONS.plus(14),
      () => {
        shell
          .createDurableConversation({ title: "New session", cwd: shellState.cwd, model: shellState.activeModel })
          .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
      },
    ],
    ["Command Palette", ICONS.dots(14), () => store.set({ overlay: "palette", palettePage: "root", paletteQuery: "" })],
    ["Plugins", ICONS.plug(14), () => store.set({ overlay: "settings", settingsTab: "plugins" })],
  ] as const) {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "hd-tb-btn";
    b.title = title;
    b.innerHTML = svgHtml;
    b.onclick = onClick;
    iconsWrap.appendChild(b);
  }

  footer.append(brandWrap, iconsWrap);
  el.appendChild(footer);
}

function renderCollapsibleSection(
  key: string,
  title: string,
  children: HTMLElement[],
  store: HermesStore
): HTMLElement {
  const collapsed = Boolean(store.get().collapsedSections[key]);
  const section = document.createElement("div");
  section.style.cssText = "display:flex;flex-direction:column;gap:1px;";
  const head = document.createElement("button");
  head.type = "button";
  head.className = "hd-section-head";
  head.innerHTML = `<span>${escapeHtml(title)}</span><span>${collapsed ? ICONS.chevronRight(11) : ICONS.chevronDown(11)}</span>`;
  head.onclick = () =>
    store.set({ collapsedSections: { ...store.get().collapsedSections, [key]: !collapsed } });
  section.appendChild(head);
  if (!collapsed) {
    for (const c of children) section.appendChild(c);
  }
  return section;
}

export function renderRightRail(
  el: HTMLElement,
  shell: PiGRoamShell,
  shellState: ShellState,
  store: HermesStore
): void {
  const s = store.get();
  el.innerHTML = "";
  el.className = "hd-right-rail";
  el.setAttribute("data-hermes-right-rail", "1");
  el.setAttribute("data-open", String(s.rightOpen));
  el.style.setProperty("--hd-right-width", `${s.rightWidth}px`);

  const strip = document.createElement("div");
  strip.className = "hd-tab-strip";
  const tabs: Array<{ id: RightPaneTab; label: string }> = [
    { id: "files", label: "Files" },
    { id: "review", label: "Review" },
    { id: "preview", label: "Preview" },
  ];
  for (const t of tabs) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "hd-tab-btn";
    btn.setAttribute("data-active", String(s.rightTab === t.id));
    btn.textContent = t.label;
    btn.onclick = () => store.set({ rightTab: t.id });
    strip.appendChild(btn);
  }
  el.appendChild(strip);

  const body = document.createElement("div");
  body.className = "hd-right-body";

  if (s.rightTab === "files") {
    const rawFiles = (shellState.workspaceFiles || []) as unknown[];
    // Files pane action bar: New file (shell.createFile) + Refresh
    const fileBar = document.createElement("div");
    fileBar.setAttribute("data-hermes-files-toolbar", "1");
    fileBar.style.cssText =
      "display:flex;align-items:center;justify-content:space-between;gap:4px;padding-bottom:6px;margin-bottom:6px;border-bottom:1px solid var(--ui-stroke-quaternary);";
    const countLbl = document.createElement("span");
    countLbl.className = "hd-text-muted";
    countLbl.textContent = `${rawFiles.length} item${rawFiles.length === 1 ? "" : "s"}`;
    const barBtns = document.createElement("div");
    barBtns.style.cssText = "display:flex;gap:4px;";
    if (typeof shell.createFile === "function") {
      const newFileBtn = document.createElement("button");
      newFileBtn.type = "button";
      newFileBtn.className = "hd-btn";
      newFileBtn.setAttribute("data-hermes-file-create", "1");
      newFileBtn.style.height = "22px";
      newFileBtn.style.padding = "0 7px";
      newFileBtn.textContent = "+ New file";
      newFileBtn.onclick = () => {
        const rel = window.prompt("New relative file path (e.g. src/notes.txt):");
        if (!rel || !rel.trim()) return;
        shell
          .createFile(rel.trim(), "")
          .then((res) => {
            store.notify(`Created ${res.path}`);
            return shell.selectFile(res.path);
          })
          .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
      };
      barBtns.appendChild(newFileBtn);
    }
    fileBar.append(countLbl, barBtns);
    body.appendChild(fileBar);

    if (rawFiles.length === 0) {
      const emptyEl = document.createElement("div");
      emptyEl.className = "hd-empty-pad";
      emptyEl.textContent = `No workspace files indexed in ${shellState.cwd || "."}`;
      body.appendChild(emptyEl);
    } else {
      for (const entry of rawFiles.slice(0, 250)) {
        const relPath = filePathOf(entry);
        const dir = isDirEntry(entry);
        const row = document.createElement("button");
        row.type = "button";
        row.className = "hd-file-row";
        row.setAttribute("data-active", String(shellState.selectedFile === relPath));
        row.innerHTML = `${dir ? ICONS.folder(12) : ICONS.file(12)}<span class="hd-trunc">${escapeHtml(
          relPath
        )}</span>`;
        row.onclick = () => {
          if (!dir) {
            shell.selectFile(relPath);
            store.set({ rightTab: "preview" });
          }
        };
        row.oncontextmenu = (e) => {
          e.preventDefault();
          store.set({
            contextMenu: {
              x: e.clientX,
              y: e.clientY,
              items: [
                {
                  id: "open-preview",
                  label: "Open in Preview",
                  onSelect: () => {
                    shell.selectFile(relPath);
                    store.set({ rightTab: "preview" });
                  },
                },
                {
                  id: "attach-file",
                  label: "Attach to composer",
                  onSelect: () => {
                    store.set({
                      attachments: [
                        ...store.get().attachments,
                        { id: String(Date.now()), kind: "file", label: `@${relPath}`, value: relPath },
                      ],
                    });
                  },
                },
                {
                  id: "copy-path",
                  label: "Copy relative path",
                  onSelect: () => {
                    navigator.clipboard?.writeText(relPath).catch(() => {});
                    store.notify("Copied path");
                  },
                },
                ...(typeof shell.renameFile === "function"
                  ? [
                      { id: "file-sep", label: "", separator: true },
                      {
                        id: "rename-file",
                        label: "Rename…",
                        onSelect: () => {
                          const nextPath = window.prompt("Rename file to:", relPath);
                          if (!nextPath || !nextPath.trim() || nextPath.trim() === relPath) return;
                          shell
                            .renameFile(relPath, nextPath.trim())
                            .then((res) => store.notify(`Renamed to ${res.path}`))
                            .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
                        },
                      },
                    ]
                  : []),
                ...(typeof shell.deleteFile === "function"
                  ? [
                      {
                        id: "delete-file",
                        label: "Delete file",
                        danger: true,
                        onSelect: () => {
                          if (!window.confirm(`Permanently delete "${relPath}"?`)) return;
                          shell
                            .deleteFile(relPath)
                            .then(() => store.notify(`Deleted ${relPath}`))
                            .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
                        },
                      },
                    ]
                  : []),
              ],
            },
          });
        };
        body.appendChild(row);
      }
    }
  } else if (s.rightTab === "review") {
    const diff = shellState.gitDiff || "";
    if (!diff.trim()) {
      body.innerHTML = `<div class="hd-empty-pad">Working tree is clean.</div>`;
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
      const shipBar = document.createElement("div");
      shipBar.setAttribute("data-hermes-review-ship-bar", "1");
      shipBar.style.cssText =
        "display:flex;flex-direction:column;gap:6px;padding-bottom:8px;margin-bottom:8px;border-bottom:1px solid var(--ui-stroke-tertiary);";
      const btnRow = document.createElement("div");
      btnRow.style.cssText = "display:flex;gap:4px;flex-wrap:wrap;";
      const mkGitBtn = (label: string, onClick: () => void, cls = "hd-btn") => {
        const b = document.createElement("button");
        b.type = "button";
        b.className = cls;
        b.style.height = "22px";
        b.style.padding = "0 7px";
        b.textContent = label;
        b.onclick = onClick;
        return b;
      };
      btnRow.append(
        mkGitBtn("Stage all", () => {
          shell
            .gitStage(changedFiles.length > 0 ? changedFiles : ".")
            .then(() => store.notify("Staged changes"))
            .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
        }),
        mkGitBtn("Unstage all", () => {
          shell
            .gitUnstage(changedFiles.length > 0 ? changedFiles : ".")
            .then(() => store.notify("Unstaged changes"))
            .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
        }),
        mkGitBtn(
          "Discard",
          () => {
            if (changedFiles.length > 0 && window.confirm(`Discard changes in ${changedFiles.length} file(s)?`)) {
              shell
                .gitDiscard(changedFiles)
                .then(() => store.notify("Discarded changes"))
                .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
            }
          },
          "hd-btn hd-btn-danger"
        )
      );
      const commitRow = document.createElement("div");
      commitRow.style.cssText = "display:flex;gap:4px;";
      const commitInput = document.createElement("input");
      commitInput.type = "text";
      commitInput.className = "hd-search-input";
      commitInput.style.cssText =
        "border:1px solid var(--dt-border);border-radius:3px;padding:3px 6px;background:var(--dt-input);flex:1;min-width:0;";
      commitInput.placeholder = "Commit message…";
      const commitBtn = mkGitBtn(
        "Commit",
        () => {
          const msg = commitInput.value.trim();
          if (!msg) return;
          shell
            .gitCommit(msg, { stageAll: true })
            .then(() => {
              commitInput.value = "";
              store.notify("Committed changes");
            })
            .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
        },
        "hd-btn hd-btn-primary"
      );
      commitRow.append(commitInput, commitBtn);
      shipBar.append(btnRow, commitRow);
      body.appendChild(shipBar);

      const pre = document.createElement("div");
      pre.style.cssText = "font-family:var(--dt-font-mono);font-size:0.6875rem;line-height:1.45;white-space:pre-wrap;";
      pre.innerHTML = diff
        .split("\n")
        .slice(0, 300)
        .map((line) => {
          if (line.startsWith("+") && !line.startsWith("+++")) {
            return `<span class="hd-diff-add">${escapeHtml(line)}</span>`;
          }
          if (line.startsWith("-") && !line.startsWith("---")) {
            return `<span class="hd-diff-del">${escapeHtml(line)}</span>`;
          }
          return `<span>${escapeHtml(line)}\n</span>`;
        })
        .join("");
      body.appendChild(pre);
    }
  } else {
    const bar = document.createElement("div");
    bar.style.cssText = "display:flex;gap:4px;margin-bottom:6px;";
    const urlInput = document.createElement("input");
    urlInput.type = "text";
    urlInput.className = "hd-search-input";
    urlInput.style.cssText = "border:1px solid var(--dt-border);border-radius:4px;padding:3px 6px;background:var(--dt-input);";
    urlInput.placeholder = shellState.selectedFile || "https://localhost:3000";
    urlInput.value = s.previewUrl;
    urlInput.onkeydown = (e) => {
      if (e.key === "Enter") store.set({ previewUrl: urlInput.value.trim() });
    };
    bar.appendChild(urlInput);
    body.appendChild(bar);

    if (s.previewUrl && /^https?:\/\//i.test(s.previewUrl)) {
      const frame = document.createElement("iframe");
      frame.src = s.previewUrl;
      frame.style.cssText = "width:100%;height:calc(100% - 34px);border:1px solid var(--dt-border);border-radius:4px;background:#fff;";
      body.appendChild(frame);
    } else if (shellState.selectedFile) {
      const head = document.createElement("div");
      head.style.cssText =
        "display:flex;align-items:center;justify-content:space-between;gap:6px;font-size:0.6875rem;color:var(--ui-text-tertiary);margin-bottom:4px;font-family:var(--dt-font-mono);";
      const nameSpan = document.createElement("span");
      nameSpan.className = "hd-trunc";
      nameSpan.textContent = shellState.selectedFile;
      head.appendChild(nameSpan);
      if (shellState.selectedFileContent) {
        const snipBtn = document.createElement("button");
        snipBtn.type = "button";
        snipBtn.className = "hd-btn";
        snipBtn.setAttribute("data-hermes-preview-attach-snippet", "1");
        snipBtn.style.height = "20px";
        snipBtn.style.padding = "0 6px";
        snipBtn.textContent = "Attach snippet";
        snipBtn.onclick = () => {
          const lines = (shellState.selectedFileContent || "").split("\n");
          const endLine = Math.min(lines.length, 40);
          store.set({
            contextSnippets: [
              ...store.get().contextSnippets,
              {
                id: String(Date.now()),
                path: shellState.selectedFile!,
                startLine: 1,
                endLine,
                text: lines.slice(0, endLine).join("\n"),
              },
            ],
          });
          store.notify(`Attached snippet (${shellState.selectedFile}:1-${endLine})`);
        };
        head.appendChild(snipBtn);
      }
      const code = document.createElement("pre");
      code.style.cssText =
        "margin:0;padding:8px;border:1px solid var(--dt-border);border-radius:4px;background:var(--dt-card);font-family:var(--dt-font-mono);font-size:0.6875rem;overflow:auto;white-space:pre;";
      code.textContent = shellState.selectedFileContent || "(loading file content…)";
      body.append(head, code);
    } else {
      const empty = document.createElement("div");
      empty.textContent = "Select a file from Files or enter a localhost URL to preview.";
      body.appendChild(empty);
    }
  }

  el.appendChild(body);
}

