// Port of apps/p4/plugins/coding/coding-app.tsx.
// Full Coding App frame: collapsible left rail + drawer (narrow), RailFoot, MainHeader / FocusHeader,
// StartComposer, SessionArea (with SessionStrip, SessionHere, SessionThings), and SettingsRoute view.

import { renderAddViewButton } from "./add-view.ts";
import { clearEl, createIcon, el, iconButton } from "./dom.ts";
import { renderFocusHeader } from "./focus-header.ts";
import { createInboxStore, renderInboxView } from "./inbox-view.ts";
import { renderMainHeader } from "./main-header.ts";
import { createParts, syncChildren } from "./keep.ts";
import { createRailStore, ROOT_ID } from "./rail-data.ts";
import { renderRailDialog } from "./rail-dialogs.ts";
import { renderRailFoot } from "./rail-foot.ts";
import { renderRailNewIcon } from "./rail-new.ts";
import { renderRailSearchIcon } from "./rail-search.ts";
import { renderRailView } from "./rail-view.ts";
import { renderSessionArea } from "./session-area.ts";
import { renderSessionHere } from "./session-here.ts";
import {
  carryDefaultsForm,
  createSessionSettingsStore,
  renderSessionSettings,
  type SessionSettingsStore,
} from "./session-settings.ts";
import { TRANSCRIPT_PANE_ID } from "./session-strip.ts";
import { createSessionTabsModel } from "./session-tabs.ts";
import { renderSessionThings } from "./session-things.ts";
import { createSettingsRoute, renderSettingsView, syncSettingsChoices } from "./settings-route.ts";
import { renderStartComposer } from "./start-composer.ts";
import {
  type CodingFocusTarget,
  type CodingRoute,
  type CodingShellLike,
  MSG,
  type PresentPerson,
  type RailDialog,
  type RailRow,
  type SessionPane,
} from "./types.ts";

/** The most files the Files side pane lists. */
const SIDE_FILES_SHOWN = 60;

export interface CodingAppOptions {
  narrow?: boolean;
  initialRoute?: CodingRoute;
  presentPeople?: readonly PresentPerson[];
}

export interface CodingAppHandle {
  readonly element: HTMLElement;
  setRoute(route: CodingRoute): void;
  setNarrow(narrow: boolean): void;
  getRoute(): CodingRoute;
  dispose(): void;
}

/** The scrolling bodies of the session area's panes. */
const PANE_SCROLLERS = ".pgc-pane-body, .pgc-strip-body";

/** Whether a header or a tab bar has a popup open: it waits with its changes until that closes. */
const holdsPopup = (node: HTMLElement): boolean => node.querySelector(".pgc-menu, .pgc-popover") !== null;

/** The panes the session area shows of `panes`, as `renderSessionArea` picks them. */
function shownPanes(panes: readonly SessionPane[], focused: string, narrow: boolean): SessionPane[] {
  const chat = panes.find((p) => p.pane === TRANSCRIPT_PANE_ID) || panes[0];
  const others = panes.filter((p) => p !== chat);
  const side = others.find((p) => p.pane === focused) || (narrow ? undefined : others[0]);
  return [chat, side].filter((p): p is SessionPane => p !== undefined);
}

export function mountCodingApp(
  container: HTMLElement,
  shell: CodingShellLike,
  opts: CodingAppOptions = {}
): CodingAppHandle {
  let narrow = Boolean(opts.narrow);
  let collapsed = false;
  let drawerOpen = false;
  let route: CodingRoute = opts.initialRoute || { kind: "main" };
  let activeFocus: CodingFocusTarget | null = null;
  let focusBeforeSettings: CodingFocusTarget | null | undefined = undefined;
  let focusBeforeInbox: CodingFocusTarget | null | undefined = undefined;
  let activeDialog: RailDialog | null = null;
  let searchOpen = false;
  let filterQuery = "";
  let sessionSettingsStore: SessionSettingsStore | null = null;
  let sessionSettingsKey = "";
  let shownActiveId: string | null = null;
  let disposed = false;
  const parts = createParts();

  const rootEl = el("div", {
    className: "pgc-app",
    dataset: { codingApp: "" },
  });

  const tabs = createSessionTabsModel({
    onChange: () => render(),
  });

  const inboxStore = createInboxStore(shell, () => render());

  const ensureSessionSettingsStore = (workspace: string, cwd: string): SessionSettingsStore => {
    const key = `${workspace}::${cwd}`;
    if (!sessionSettingsStore || sessionSettingsKey !== key) {
      sessionSettingsStore?.dispose();
      sessionSettingsKey = key;
      sessionSettingsStore = createSessionSettingsStore(shell, { workspace, cwd }, () => render());
      void sessionSettingsStore.load();
    }
    return sessionSettingsStore;
  };

  const setDialog = (dlg: RailDialog | null) => {
    activeDialog = dlg;
    render();
  };

  const openPane = (paneId: string) => {
    tabs.open({ kind: "part", part: paneId });
  };

  const closePane = (paneId: string) => {
    tabs.close(paneId);
  };

  const store = createRailStore(shell, {
    onChange: () => render(),
    onSelectTarget: (row: RailRow) => {
      drawerOpen = false;
      if (row.kind === "workspace") {
        activeFocus = {
          kind: "workspace",
          id: row.workspace,
          workspace: row.workspace,
          name: row.name,
          targetKind: row.workspaceKind,
          gear: "toggle",
        };
      } else {
        activeFocus = {
          kind: "thing",
          id: row.thing,
          workspace: row.workspace,
          name: row.name,
          targetKind: row.thingKind,
          gear: "toggle",
        };
      }
      route = { kind: "main" };
      render();
    },
    onOpenSettings: (row: RailRow) => {
      drawerOpen = false;
      if (row.kind === "workspace") {
        activeFocus = {
          kind: "workspace",
          id: row.workspace,
          workspace: row.workspace,
          name: row.name,
          targetKind: row.workspaceKind,
          gear: "toggle",
        };
      } else {
        activeFocus = {
          kind: "thing",
          id: row.thing,
          workspace: row.workspace,
          name: row.name,
          targetKind: row.thingKind,
          gear: "toggle",
        };
      }
      route = { kind: "settings" };
      render();
    },
  });

  const settings = createSettingsRoute({
    getShown: () => route.kind === "settings",
    onOpen: () => {
      if (route.kind !== "settings") {
        focusBeforeSettings = activeFocus;
      }
      route = { kind: "settings" };
      render();
    },
    onClose: () => {
      if (focusBeforeSettings !== undefined) {
        activeFocus = focusBeforeSettings;
        focusBeforeSettings = undefined;
      }
      route = { kind: "main" };
      render();
    },
  });

  /** The conversation: a message is built again only when its own words change. */
  const renderTranscriptPane = (sessionId: string, sessionName: string): HTMLElement => {
    const st = shell.getState?.() || {};
    const messages = Array.isArray(st.messages) ? st.messages : [];
    const wrap = parts.keep("transcript", [sessionId], () =>
      el("div", { className: "pgc-transcript-pane", dataset: { codingTranscript: "" } })
    );

    if (st.loadingSession) {
      // The messages the shell still has are the last session's.
      syncChildren(wrap, [
        parts.keep("transcript:loading", [], () =>
          el("div", { className: "pgc-empty-transcript pgc-muted", attrs: { role: "status" }, text: MSG.loading })
        ),
      ]);
    } else if (messages.length === 0) {
      syncChildren(wrap, [
        parts.keep("transcript:empty", [sessionName], () => el("div", {
          className: "pgc-empty-transcript",
          children: [
            el("p", { className: "pgc-muted", text: `Session “${sessionName}” is ready.` }),
            el("div", {
              className: "pgc-quick-tabs",
              children: [
                makeQuickBtn("Files", "files", () => openPane("side:files")),
                makeQuickBtn("Diff", "diff", () => openPane("side:diff")),
                makeQuickBtn("Terminal", "terminal", () => openPane("side:terminal")),
              ],
            }),
          ],
        })),
      ]);
    } else {
      const list = parts.keep("transcript:list", [sessionId], () => el("div", { className: "pgc-msg-list" }));
      syncChildren(
        list,
        messages.map((msg: any, i: number) => {
          const role = String(msg.role || "assistant");
          const text = String(msg.content || "");
          return parts.keep(`msg:${i}`, [role, text], () =>
            el("article", {
              className: `pgc-msg pgc-msg-${role}`,
              children: [
                el("div", { className: "pgc-msg-role", text: role }),
                el("div", { className: "pgc-msg-body", text }),
              ],
            })
          );
        })
      );
      syncChildren(wrap, [list]);
    }
    return wrap;
  };

  const makeQuickBtn = (label: string, icon: "files" | "diff" | "terminal", onClick: () => void) => {
    const b = el("button", {
      className: "pgc-btn pgc-btn-ghost",
      attrs: { type: "button" },
      children: [createIcon(icon), el("span", { text: label })],
    });
    b.addEventListener("click", onClick);
    return b;
  };

  /** Whether an answer asked for in folder `cwd` is still wanted: the shell's folder is the same one. */
  const stillAt = (cwd: string): boolean => (shell.getState?.()?.cwd || "") === cwd;

  /** What a side pane draws, as the values it is kept by. */
  const sidePaneValues = (paneId: string, sessionId: string, sessionCwd: string): readonly unknown[] => {
    const st = shell.getState?.() || {};
    if (paneId === "side:files") {
      const files: string[] = Array.isArray(st.workspaceFiles) ? st.workspaceFiles : [];
      return [sessionCwd, st.sideFilesError, JSON.stringify(files.slice(0, SIDE_FILES_SHOWN))];
    }
    if (paneId === "side:diff") return [sessionCwd, st.sideDiffError, st.gitDiff];
    if (paneId === "side:settings") {
      return [
        JSON.stringify(ensureSessionSettingsStore(sessionId || ROOT_ID, sessionCwd).getState()),
        JSON.stringify(store.sessionThings(sessionId || ROOT_ID)),
        store.getInheritThings(sessionId || ROOT_ID),
        st.activeSessionTitle,
      ];
    }
    if (paneId.startsWith("mcp:")) {
      const srv = (st.mcpServers || []).find((m: any) => m?.id === paneId.slice(4));
      return [sessionId, sessionCwd, st.sideMcpError, JSON.stringify(srv)];
    }
    return [sessionId, sessionCwd];
  };

  const renderSidePane = (paneId: string, sessionId = "", sessionCwd = ""): HTMLElement =>
    parts.keep(`pane:${paneId}`, sidePaneValues(paneId, sessionId, sessionCwd), (b) => {
      const node = buildSidePaneNode(paneId, sessionId, sessionCwd, b.onDrop);
      if (paneId === "side:settings" && sessionSettingsStore) {
        carryDefaultsForm(b.prev, node, sessionSettingsStore);
      }
      return node;
    });

  const buildSidePaneNode = (
    paneId: string,
    sessionId: string,
    sessionCwd: string,
    onDrop: (dispose: () => void) => void
  ): HTMLElement => {
    const st = shell.getState?.() || {};
    if (paneId === "side:settings") {
      const sStore = ensureSessionSettingsStore(sessionId || ROOT_ID, sessionCwd || st.cwd || "");
      const thingsForSettings = store.sessionThings(sessionId || ROOT_ID).map((item) => ({
        id: item.thing,
        name: item.name,
        kind: item.thingKind,
        disabled: Boolean(item.hidden),
      }));
      return renderSessionSettings({
        store: sStore,
        things: thingsForSettings,
        inheritThings: store.getInheritThings(sessionId || ROOT_ID),
        onChangeInheritThings: (next) => {
          void store.setInheritThings(sessionId || ROOT_ID, next);
        },
        onOpenThing: (item) => openPane(item.id),
        onShare: () =>
          setDialog({
            kind: "share",
            workspace: sessionId || ROOT_ID,
            name: st.activeSessionTitle || sessionId || "Global",
          }),
        onClose: () => closePane("side:settings"),
      });
    }
    const wrap = el("div", { className: "pgc-side-content", dataset: { codingSideContent: paneId } });
    if (paneId === "side:files") {
      const files: string[] = Array.isArray(st.workspaceFiles) ? st.workspaceFiles : [];
      const headRow = el("div", {
        className: "pgc-side-head",
        children: [el("h4", { className: "pgc-side-heading", text: "Workspace Files" })],
      });
      const filesErrBox = el("div", {
        className: "pgc-error",
        attrs: { role: "alert" },
        dataset: { codingSideError: "files" },
        text: typeof (st as any).sideFilesError === "string" ? (st as any).sideFilesError : "",
      });
      if (!filesErrBox.textContent) filesErrBox.hidden = true;
      if (typeof shell.apiFetch === "function") {
        const refreshBtn = el("button", {
          className: "pgc-btn pgc-btn-ghost",
          attrs: { type: "button" },
          dataset: { codingFilesRefresh: "" },
          text: "Refresh",
        });
        refreshBtn.addEventListener("click", () => {
          refreshBtn.disabled = true;
          const qs = sessionCwd || st.cwd ? `?cwd=${encodeURIComponent(sessionCwd || st.cwd)}` : "";
          void shell
            .apiFetch<{ files?: string[] }>(`/api/workspace/files${qs}`)
            .then((res) => {
              if (stillAt(sessionCwd) && Array.isArray(res?.files)) {
                shell.setState?.({ workspaceFiles: res.files, sideFilesError: "" } as any);
                render();
              }
            })
            .catch((err: any) => {
              if (!stillAt(sessionCwd)) return;
              const status = Number(err?.status ?? 0);
              const msg = String(err?.message || err || "Failed to refresh workspace files.");
              if (status === 401 || status === 403 || /\b(401|403)\b/.test(msg)) {
                shell.setState?.({ workspaceFiles: [], sideFilesError: msg } as any);
              } else {
                shell.setState?.({ sideFilesError: msg } as any);
              }
              render();
            })
            .finally(() => {
              refreshBtn.disabled = false;
            });
        });
        headRow.appendChild(refreshBtn);
      }
      wrap.append(headRow, filesErrBox);
      if (files.length === 0) {
        wrap.appendChild(el("div", { className: "pgc-muted", text: "No files indexed." }));
      } else {
        const ul = el("ul", { className: "pgc-side-list" });
        for (const f of files.slice(0, SIDE_FILES_SHOWN)) {
          const li = el("li");
          const fileBtn = el("button", {
            className: "pgc-btn pgc-btn-ghost pgc-side-file-btn",
            attrs: { type: "button" },
            dataset: { codingSideFile: f },
            text: f,
          });
          if (typeof shell.selectFile === "function") {
            fileBtn.addEventListener("click", () => {
              void shell.selectFile?.(f);
            });
          } else {
            fileBtn.disabled = true;
            fileBtn.title = "File preview unavailable";
          }
          li.appendChild(fileBtn);
          ul.appendChild(li);
        }
        wrap.appendChild(ul);
      }
      return wrap;
    }
    if (paneId === "side:diff") {
      const headRow = el("div", {
        className: "pgc-side-head",
        children: [el("h4", { className: "pgc-side-heading", text: "Git Diff" })],
      });
      const diffErrBox = el("div", {
        className: "pgc-error",
        attrs: { role: "alert" },
        dataset: { codingSideError: "diff" },
        text: typeof (st as any).sideDiffError === "string" ? (st as any).sideDiffError : "",
      });
      if (!diffErrBox.textContent) diffErrBox.hidden = true;
      if (typeof shell.apiFetch === "function") {
        const refreshBtn = el("button", {
          className: "pgc-btn pgc-btn-ghost",
          attrs: { type: "button" },
          dataset: { codingDiffRefresh: "" },
          text: "Refresh",
        });
        refreshBtn.addEventListener("click", () => {
          refreshBtn.disabled = true;
          const qs = sessionCwd || st.cwd ? `?cwd=${encodeURIComponent(sessionCwd || st.cwd)}` : "";
          void shell
            .apiFetch<{ diff?: string }>(`/api/workspace/diff${qs}`)
            .then((res) => {
              if (!stillAt(sessionCwd)) return;
              shell.setState?.({ gitDiff: typeof res?.diff === "string" ? res.diff : "", sideDiffError: "" } as any);
              render();
            })
            .catch((err: any) => {
              if (!stillAt(sessionCwd)) return;
              const status = Number(err?.status ?? 0);
              const msg = String(err?.message || err || "Failed to refresh git diff.");
              if (status === 401 || status === 403 || /\b(401|403)\b/.test(msg)) {
                shell.setState?.({ gitDiff: "", sideDiffError: msg } as any);
              } else {
                shell.setState?.({ sideDiffError: msg } as any);
              }
              render();
            })
            .finally(() => {
              refreshBtn.disabled = false;
            });
        });
        headRow.appendChild(refreshBtn);
      }
      wrap.append(headRow, diffErrBox);
      wrap.appendChild(
        el("pre", {
          className: "pgc-side-pre",
          text: st.gitDiff ? String(st.gitDiff) : "Working tree clean.",
        })
      );
      return wrap;
    }
    if (paneId === "side:terminal") {
      const termView = shell.getViews?.("inspector")?.find((v) => v.id === "pi.terminals.pane");
      if (termView) {
        const dispose = termView.render(wrap, { shell, state: st });
        if (typeof dispose === "function") onDrop(dispose);
        return wrap;
      }
      wrap.appendChild(el("h4", { className: "pgc-side-heading", text: "Terminal" }));
      const termStatus = el("div", { className: "pgc-muted" });
      const openTermBtn = el("button", {
        className: "pgc-btn pgc-btn-primary",
        attrs: { type: "button" },
        dataset: { codingOpenTerminal: "" },
        text: "New terminal",
      });
      const canTerm = Boolean(shell.openTerminal || typeof shell.apiFetch === "function");
      if (!canTerm) {
        openTermBtn.disabled = true;
        openTermBtn.title = "Terminals are unavailable in this shell";
        termStatus.textContent = "Terminals are unavailable in this shell.";
      } else {
        openTermBtn.addEventListener("click", async () => {
          openTermBtn.disabled = true;
          termStatus.textContent = "Starting terminal…";
          try {
            if (shell.openTerminal) {
              const res = await shell.openTerminal({ cwd: sessionCwd || st.cwd || undefined });
              termStatus.textContent = `Opened terminal ${res?.id || ""}`.trim();
            } else if (typeof shell.apiFetch === "function") {
              const res = await shell.apiFetch<{ id?: string }>("/api/terminals", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ cwd: sessionCwd || st.cwd || "" }),
              });
              termStatus.textContent = `Opened terminal ${res?.id || ""}`.trim();
            }
          } catch (err: any) {
            termStatus.textContent = String(err?.message || err || "Failed to open terminal.");
          } finally {
            openTermBtn.disabled = false;
          }
        });
      }
      wrap.append(openTermBtn, termStatus);
      return wrap;
    }
    if (paneId.startsWith("mcp:")) {
      const serverId = paneId.slice(4);
      const srv = (st.mcpServers || []).find((m: any) => m?.id === serverId);
      wrap.appendChild(el("h4", { className: "pgc-side-heading", text: srv?.name || serverId }));
      const mcpErrBox = el("div", {
        className: "pgc-error",
        attrs: { role: "alert" },
        dataset: { codingSideError: `mcp:${serverId}` },
        text: typeof (st as any).sideMcpError === "string" ? (st as any).sideMcpError : "",
      });
      if (!mcpErrBox.textContent) mcpErrBox.hidden = true;
      wrap.appendChild(mcpErrBox);
      if (srv) {
        wrap.appendChild(el("div", { className: "pgc-muted", text: `${srv.scope || "project"} · ${srv.transport || "stdio"}` }));
        const toggleBtn = el("button", {
          className: "pgc-btn pgc-btn-primary",
          attrs: { type: "button" },
          dataset: { codingMcpPaneToggle: serverId },
          text: srv.enabled ? "Disable server" : "Enable server",
        });
        if (typeof shell.apiFetch !== "function") {
          toggleBtn.disabled = true;
          toggleBtn.title = "API client unavailable";
        } else {
          toggleBtn.addEventListener("click", async () => {
            toggleBtn.disabled = true;
            try {
              const res = await shell.apiFetch<{ servers?: any[] }>(
                `/api/mcp/servers/${encodeURIComponent(serverId)}/toggle`,
                {
                  method: "POST",
                  headers: { "Content-Type": "application/json" },
                  body: JSON.stringify({ enabled: !srv.enabled, scope: srv.scope, cwd: sessionCwd || st.cwd }),
                }
              );
              if (Array.isArray(res?.servers)) {
                shell.setState?.({ mcpServers: res.servers, sideMcpError: "" } as any);
              } else {
                shell.setState?.({ sideMcpError: "" } as any);
              }
              render();
            } catch (err: any) {
              const status = Number(err?.status ?? 0);
              const msg = String(err?.message || err || "Failed to update MCP server.");
              if (status === 401 || status === 403 || /\b(401|403)\b/.test(msg)) {
                shell.setState?.({ mcpServers: [], sideMcpError: msg } as any);
                render();
              } else {
                mcpErrBox.textContent = msg;
                mcpErrBox.hidden = false;
                toggleBtn.disabled = false;
              }
            }
          });
        }
        wrap.appendChild(toggleBtn);
      } else {
        wrap.appendChild(el("div", { className: "pgc-muted", text: "MCP server metadata unavailable." }));
      }
      return wrap;
    }
    wrap.appendChild(el("h4", { className: "pgc-side-heading", text: paneId.replace(/^[^:]+:/, "") }));
    wrap.appendChild(el("div", { className: "pgc-muted", text: `View: ${paneId}` }));
    return wrap;
  };

  const renderMain = (): HTMLElement => {
    const main = parts.keep("main", [narrow], () =>
      el("main", {
        className: "pgc-main",
        dataset: { codingMain: "", ...(narrow ? { narrow: "" } : {}) },
      })
    );
    syncChildren(main, mainChildren());
    return main;
  };

  const mainChildren = (): HTMLElement[] => {
    const st = shell.getState?.() || {};
    const target: CodingFocusTarget | null =
    (activeFocus?.kind === "workspace" && activeFocus.id !== ROOT_ID
        ? { ...activeFocus, name: store.nameOf(activeFocus.id) ?? activeFocus.name }
        : activeFocus) ||
    (st.activeDurableId
        ? {
        kind: "workspace",
        id: st.activeDurableId,
        workspace: st.activeDurableId,
        name: st.activeSessionTitle || st.activeDurableId,
        targetKind: "session",
        gear: "toggle",
      }
        : st.activeSessionId
        ? {
        kind: "workspace",
        id: st.activeSessionId,
        workspace: st.activeSessionId,
        name: st.activeSessionTitle || st.activeSessionId,
        targetKind: "session",
        gear: "toggle",
      }
        : null);

    const openRailDrawer = narrow ? () => { drawerOpen = true; render(); } : undefined;

    // 1. Settings route
    if (route.kind === "settings") {
      const settingsTarget: CodingFocusTarget = target || {
        kind: "workspace",
        id: ROOT_ID,
        workspace: ROOT_ID,
        name: "Global",
        targetKind: "pi",
        gear: "toggle",
      };
      const hdr = parts.keep("header", ["settings", narrow, JSON.stringify(settingsTarget)], () =>
        settingsTarget.kind === "workspace"
          ? renderMainHeader({
          mark: settingsTarget.targetKind === "session" ? "chat" : "folder",
          name: settingsTarget.name,
          gear: "toggle",
          settings,
          narrow,
          onOpenRail: openRailDrawer,
        })
          : renderFocusHeader({
          target: settingsTarget,
          settings,
          narrow,
          onOpenRail: openRailDrawer,
          onRenameThing: (next) => store.renameTarget(settingsTarget.id, next, "thing"),
        })
      );
      const inset = parts.keep("settings", [JSON.stringify(settingsTarget)], () =>
        el("div", {
          className: "pgc-inset",
          children: [
            renderSettingsView({
              target: settingsTarget,
              shell,
              opensWith: store.getOpensWith(settingsTarget.id),
              inheritThings: store.getInheritThings(settingsTarget.id),
              onBack: () => settings.close(),
              onChangeOpensWith: (next) => store.setOpensWith(settingsTarget.id, next),
              onChangeInheritThings: (next) => store.setInheritThings(settingsTarget.id, next),
              onRename: (next) =>
              store.renameTarget(
                settingsTarget.id,
                next,
                settingsTarget.kind === "thing" ? "thing" : settingsTarget.targetKind || settingsTarget.kind
              ),
            }),
          ],
        })
      );
      syncSettingsChoices(inset, store.getOpensWith(settingsTarget.id), store.getInheritThings(settingsTarget.id));
      return [hdr, inset];
    }

    // 1b. Inbox route
    if (route.kind === "inbox") {
      const header = parts.keep("header", ["inbox", narrow], () =>
        renderMainHeader({
          mark: "inbox",
          name: MSG.inbox,
          gear: "none",
          settings,
          narrow,
          onOpenRail: openRailDrawer,
        })
      );
      const inbox = renderInboxView({
        store: inboxStore,
        narrow,
        parts,
        onBack: () => {
          if (focusBeforeInbox !== undefined) {
            activeFocus = focusBeforeInbox;
            focusBeforeInbox = undefined;
          }
          route = { kind: "main" };
          render();
        },
        onOpenSession: (id, title) => {
          if (shell.selectDurableConversation) {
            void shell.selectDurableConversation(id);
          }
          activeFocus = {
            kind: "workspace",
            id,
            workspace: id,
            name: title || id,
            targetKind: "session",
            gear: "toggle",
          };
          route = { kind: "main" };
          render();
        },
      });
      const inset = parts.keep("inbox:inset", [], () => el("div", { className: "pgc-inset pgc-inset-inbox" }));
      syncChildren(inset, [inbox]);
      return [header, inset];
    }

    // 2. Start route or no focus
    if (route.kind === "start" || !target) {
      const startPlace = route.kind === "start" ? route.place : st.cwd || ROOT_ID;
      const header = parts.keep("header", ["start", narrow, settings.shown], () =>
        renderMainHeader({
          mark: "code",
          name: MSG.app,
          gear: "toggle",
          settings,
          narrow,
          onOpenRail: openRailDrawer,
        })
      );
      const hasModels = Array.isArray(st.models) && st.models.length > 0;
      const inset = parts.keep(
        "start",
        [startPlace, narrow, hasModels, hasModels ? JSON.stringify(st.models.map((m: any) => [m.id, m.name])) : ""],
        (b) => {
          const node = el("div", {
            className: "pgc-inset",
            children: [
              renderStartComposer({
                root: ROOT_ID,
                place: startPlace,
                get places() {
                  return store.placesList();
                },
                shell,
                narrow,
                onStarting: () => {
                  // The shell selects the session as it makes it; the prompt stays until it was sent, or says why not.
                  if (route.kind === "main") route = { kind: "start", place: startPlace };
                },
                onCreated: (sessionId, prompt) => {
                  activeFocus = {
                    kind: "workspace",
                    id: sessionId,
                    workspace: sessionId,
                    name: prompt.slice(0, 60) || MSG.sessionName,
                    targetKind: "session",
                    gear: "toggle",
                  };
                  route = { kind: "main" };
                  render();
                },
              }),
            ],
          });
          const typed = b.prev?.querySelector<HTMLTextAreaElement>("[data-coding-start-input]")?.value;
          const input = node.querySelector<HTMLTextAreaElement>("[data-coding-start-input]");
          if (typed && input) input.value = typed;
          return node;
        }
      );
      return [header, inset];
    }

    // 3. Session focus
    if (target.kind === "workspace" && target.targetKind === "session") {
      const thingsList = store.sessionThings(target.id);
      const thingsKey = JSON.stringify(thingsList);
      const thingsButton = () =>
      renderSessionThings({
        session: target.id,
        rows: thingsList,
        narrow,
        onOpenThing: (tid) => openPane(tid),
      });

      const header = parts.keep(
        "header",
        ["session", narrow, target.id, target.name, st.cwd, thingsKey, opts.presentPeople],
        () => {
          const hereNode = opts.presentPeople
            ? renderSessionHere({
            session: target.id,
            people: opts.presentPeople,
            narrow,
            shell,
          })
            : null;
          const thingsBtn = narrow ? null : thingsButton();
          return renderMainHeader({
            mark: "chat",
            name: target.name,
            line: st.cwd || undefined,
            actions: [hereNode, thingsBtn].filter((n): n is HTMLElement => n !== null),
            gear: "toggle",
            settings,
            narrow,
            onOpenRail: openRailDrawer,
          });
        },
        { hold: holdsPopup }
      );

      tabs.setThings({ kind: "ready", rows: thingsList });

      const panes: SessionPane[] = [
        {
          pane: TRANSCRIPT_PANE_ID,
          title: MSG.chat,
          icon: "chat",
          closable: false,
          render: () => renderTranscriptPane(target.id, target.name),
        },
        ...tabs.openPanes.map((paneId): SessionPane => {
          const item = thingsList.find((t) => t.thing === paneId);
          const entry = tabs.entries.find((e) => e.part === paneId);
          const customTitle = tabs.getCustomTitle(paneId);
          return {
            pane: paneId,
            title: customTitle || item?.name || entry?.title || paneId.replace(/^side:/, ""),
            icon:
            entry?.icon ||
            (paneId === "side:diff"
                ? "diff"
                : paneId === "side:files"
                ? "files"
                : paneId === "side:settings"
                ? "settings"
                : "thing"),
            closable: true,
            unseen: tabs.unseen.has(paneId),
            render: () => renderSidePane(paneId, target.id, st.cwd || ""),
          };
        }),
      ];

      const area = parts.keep(
        "area",
        [
          target.id,
          narrow,
          tabs.focused,
          thingsKey,
          JSON.stringify(panes.map((p) => [p.pane, p.title, p.icon, p.closable, p.unseen])),
        ],
        () =>
        renderSessionArea({
          panes,
          focused: tabs.focused,
          narrow,
          onFocus: (paneId) => {
            tabs.focus(paneId);
          },
          onClose: (paneId) => closePane(paneId),
          onSeen: (paneId) => tabs.markSeen(paneId),
          stripEnd: narrow ? thingsButton() : null,
          addControl: renderAddViewButton({
            group: target.id,
            entries: tabs.availableEntries(),
            things: tabs.unopenedThings(),
            narrow,
            onAdd: (pick) => {
              tabs.open(pick);
            },
          }),
        }),
        { hold: holdsPopup, scrollers: PANE_SCROLLERS }
      );
      // The panes on the page as they stand now, inside the same area.
      for (const pane of shownPanes(panes, tabs.focused, narrow)) pane.render();
      return [header, area];
    }

    // 4. Hosted place or thing/person/group focus
    const header = parts.keep("header", ["hosted", narrow, JSON.stringify(target)], () =>
      target.kind === "workspace"
        ? renderMainHeader({
        mark: "folder",
        name: target.name,
        line: target.workspace === ROOT_ID ? undefined : target.workspace,
        gear: "toggle",
        settings,
        narrow,
        onOpenRail: openRailDrawer,
      })
        : renderFocusHeader({
        target,
        settings,
        narrow,
        onOpenRail: openRailDrawer,
        onRenameThing: (next) => store.renameTarget(target.id, next, "thing"),
      })
    );
    const card = parts.keep("hosted", [JSON.stringify(target)], () => buildHostedCard(target));
    return [header, card];
  };

  const buildHostedCard = (target: CodingFocusTarget): HTMLElement => {
    const startHereBtn = el("button", {
      className: "pgc-btn pgc-btn-primary",
      attrs: { type: "button" },
      text: "New session here",
    });
    startHereBtn.addEventListener("click", () => {
      route = { kind: "start", place: target.workspace || ROOT_ID };
      render();
    });

    return el("div", {
      className: "pgc-inset",
      children: [
        el("div", {
          className: "pgc-hosted-card",
          dataset: { codingHosted: target.id },
          children: [
            el("h3", { className: "pgc-hosted-title", text: target.name }),
            el("p", {
              className: "pgc-muted",
              text:
              target.kind === "workspace" && target.id !== ROOT_ID
                ? `${target.targetKind || target.kind} · ${target.id}`
                : target.targetKind || target.kind,
            }),
            startHereBtn,
          ],
        }),
      ],
    });
  };

  const renderSidebar = (): HTMLElement => {
    const aside = parts.keep("aside", [narrow], () =>
      el("aside", {
        className: narrow ? "pgc-drawer" : "pgc-sidebar",
        dataset: { codingSidebar: "" },
      })
    );
    if (collapsed && !narrow) aside.setAttribute("data-collapsed", "");
    else aside.removeAttribute("data-collapsed");
    const head = parts.keep("rail:head", [narrow, collapsed], buildRailHead);
    const body = !collapsed || narrow ? [renderRailScroll()] : renderCompactTop();
    syncChildren(aside, [head, ...body, renderFoot()]);
    return aside;
  };

  const buildRailHead = (): HTMLElement => {
    const head = el("div", { className: "pgc-rail-head" });
    head.appendChild(el("span", { className: "pgc-app-brand", text: "π Coding" }));
    if (narrow) {
      head.appendChild(
        iconButton({
          icon: "close",
          label: MSG.close,
          onClick: () => {
            drawerOpen = false;
            render();
          },
        })
      );
    } else {
      head.appendChild(
        iconButton({
          icon: "sidebar",
          label: collapsed ? MSG.expandRail : MSG.collapseRail,
          expanded: !collapsed,
          attrs: { "data-coding-collapse": "" },
          onClick: () => {
            collapsed = !collapsed;
            render();
          },
        })
      );
    }
    return head;
  };

  const toggleInbox = () => {
    if (route.kind === "inbox") {
      if (focusBeforeInbox !== undefined) {
        activeFocus = focusBeforeInbox;
        focusBeforeInbox = undefined;
      }
      route = { kind: "main" };
    } else {
      focusBeforeInbox = activeFocus;
      route = { kind: "inbox" };
      void inboxStore.load();
    }
    drawerOpen = false;
    render();
  };

  const openNewStart = () => {
    drawerOpen = false;
    route = { kind: "start", place: shell.getState?.()?.cwd || ROOT_ID };
    render();
  };

  const toggleSearch = () => {
    if (collapsed && !narrow) {
      collapsed = false;
      searchOpen = true;
    } else {
      searchOpen = !searchOpen;
      if (!searchOpen) filterQuery = "";
    }
    render();
  };

  const renderRailScroll = (): HTMLElement => {
    const scroll = parts.keep("rail:scroll", [], () => el("div", { className: "pgc-rail-scroll" }));
    syncChildren(scroll, [
      renderRailView({
        model: store.model,
        narrow,
        filterQuery,
        searchOpen,
        onSearch: toggleSearch,
        onFilterChange: (next) => {
          filterQuery = next;
          render();
        },
        onNewSession: openNewStart,
        onDialog: setDialog,
        parts,
        onRedraw: () => render(),
      }),
    ]);
    return scroll;
  };

  const renderCompactTop = (): HTMLElement[] => {
    const compactTop = parts.keep("rail:compact", [searchOpen], () =>
      el("div", {
        className: "pgc-compact-top",
        dataset: { codingCompactTop: "" },
        children: [
          renderRailNewIcon({ model: store.model, onPress: openNewStart }),
          renderRailSearchIcon({ active: searchOpen, onPress: toggleSearch }),
        ],
      })
    );
    return [compactTop, parts.keep("rail:fill", [], () => el("div", { className: "pgc-fill" }))];
  };

  const renderFoot = (): HTMLElement => {
    const inboxState = inboxStore.getState();
    const settingsOpen = route.kind === "settings" && (!activeFocus || activeFocus.id === ROOT_ID);
    const compact = collapsed && !narrow;
    const things = store.model.things;
    return parts.keep(
      "rail:foot",
      [settingsOpen, compact, inboxState.activeRows.length, route.kind === "inbox", inboxState.authDenied, things],
      () =>
        renderRailFoot({
          root: ROOT_ID,
          rootName: "Global",
          settingsOpen,
          compact,
          inboxCount: inboxState.activeRows.length,
          inboxOpen: route.kind === "inbox",
          inboxDisabled: inboxState.authDenied,
          things,
          onOpenInbox: toggleInbox,
          onChangeThings: (next) => store.model.setThings(next),
          onOpenSettings: () => {
            if (route.kind !== "settings") {
              focusBeforeSettings = activeFocus;
            }
            activeFocus = {
              kind: "workspace",
              id: ROOT_ID,
              workspace: ROOT_ID,
              name: "Global",
              targetKind: "pi",
              gear: "toggle",
            };
            route = { kind: "settings" };
            drawerOpen = false;
            render();
          },
        })
    );
  };

  /** A session chosen elsewhere (another window, a link, a command) takes the place of the one chosen here. */
  const followActiveSession = () => {
    const st = shell.getState?.() || {};
    const active: string | null = st.activeDurableId || st.activeSessionId || null;
    if (active === shownActiveId) return;
    shownActiveId = active;
    if (active && activeFocus?.targetKind === "session" && activeFocus.id !== active) activeFocus = null;
  };

  let drawing = false;
  let drawAgain = false;

  /** Brings the page up to date; a change made while drawing (a view marked seen) is drawn right after. */
  const render = () => {
    if (disposed) return;
    if (drawing) {
      drawAgain = true;
      return;
    }
    drawing = true;
    try {
      do {
        drawAgain = false;
        draw();
      } while (drawAgain);
    } finally {
      drawing = false;
    }
  };

  const draw = () => {
    followActiveSession();
    const children: HTMLElement[] = [];
    if (narrow) {
      if (drawerOpen) {
        const backdrop = parts.keep("drawer", [], () => {
          const node = el("div", { className: "pgc-drawer-backdrop" });
          node.addEventListener("click", (ev) => {
            if (ev.target === node) {
              drawerOpen = false;
              render();
            }
          });
          return node;
        });
        syncChildren(backdrop, [renderSidebar()]);
        children.push(backdrop);
      }
      children.push(renderMain());
    } else {
      children.push(renderSidebar(), renderMain());
    }

    if (activeDialog) {
      const dialog = activeDialog;
      children.push(
        parts.keep("dialog", [dialog], () => renderRailDialog({
          dialog,
          shell,
          places: store.placesList(),
          onClose: () => {
            if (activeDialog === dialog) setDialog(null);
          },
          onCreate: (ws, kind, name) => store.model.createIn(ws, kind, name),
          onMoveWorkspace: (ws, targetParent) => store.model.moveWorkspace(ws, targetParent),
          onMoveThing: (thing, fromWs, targetWs) =>
          store.model.moveThing
            ? store.model.moveThing(thing, fromWs, targetWs)
            : Promise.reject(new Error("Move thing unavailable in this shell")),
        }))
      );
    }

    syncChildren(rootEl, children);
    parts.finish();
  };

  clearEl(container);
  container.appendChild(rootEl);
  render();
  void store.loadAsync();
  if (typeof shell.apiFetch === "function") {
    void inboxStore.load();
  }

  return {
    element: rootEl,
    setRoute(next: CodingRoute) {
      route = next;
      if (next.kind === "inbox") {
        void inboxStore.load();
      }
      render();
    },
    setNarrow(next: boolean) {
      narrow = next;
      if (!next) drawerOpen = false;
      render();
    },
    getRoute() {
      return route;
    },
    dispose() {
      disposed = true;
      parts.dispose();
      inboxStore.dispose();
      sessionSettingsStore?.dispose();
      store.dispose();
      rootEl.remove();
    },
  };
}
