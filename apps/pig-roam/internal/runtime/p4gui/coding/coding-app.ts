// Port of apps/p4/plugins/coding/coding-app.tsx.
// Full Coding App frame: collapsible left rail + drawer (narrow), RailFoot, MainHeader / FocusHeader,
// StartComposer, SessionArea (with SessionStrip, SessionHere, SessionThings), and SettingsRoute view.

import { renderAddViewButton } from "./add-view.ts";
import { clearEl, createIcon, el, iconButton } from "./dom.ts";
import { renderFocusHeader } from "./focus-header.ts";
import { createInboxStore, renderInboxView } from "./inbox-view.ts";
import { renderMainHeader } from "./main-header.ts";
import { createRailStore, ROOT_ID } from "./rail-data.ts";
import { renderRailDialog } from "./rail-dialogs.ts";
import { renderRailFoot } from "./rail-foot.ts";
import { renderRailNewIcon } from "./rail-new.ts";
import { renderRailSearchIcon } from "./rail-search.ts";
import { renderRailView } from "./rail-view.ts";
import { renderSessionArea } from "./session-area.ts";
import { renderSessionHere } from "./session-here.ts";
import { createSessionSettingsStore, renderSessionSettings, type SessionSettingsStore } from "./session-settings.ts";
import { TRANSCRIPT_PANE_ID } from "./session-strip.ts";
import { createSessionTabsModel } from "./session-tabs.ts";
import { renderSessionThings } from "./session-things.ts";
import { createSettingsRoute, renderSettingsView } from "./settings-route.ts";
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

  const buildTranscriptPane = (sessionName: string): HTMLElement => {
    const st = shell.getState?.() || {};
    const messages = Array.isArray(st.messages) ? st.messages : [];
    const wrap = el("div", { className: "pgc-transcript-pane", dataset: { codingTranscript: "" } });

    if (messages.length === 0) {
      wrap.appendChild(
        el("div", {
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
        })
      );
    } else {
      const list = el("div", { className: "pgc-msg-list" });
      for (const msg of messages) {
        list.appendChild(
          el("article", {
            className: `pgc-msg pgc-msg-${msg.role || "assistant"}`,
            children: [
              el("div", { className: "pgc-msg-role", text: msg.role || "assistant" }),
              el("div", { className: "pgc-msg-body", text: String(msg.content || "") }),
            ],
          })
        );
      }
      wrap.appendChild(list);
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

  const buildSidePaneNode = (paneId: string, sessionId = "", sessionCwd = ""): HTMLElement => {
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
              if (Array.isArray(res?.files)) {
                shell.setState?.({ workspaceFiles: res.files, sideFilesError: "" } as any);
                render();
              }
            })
            .catch((err: any) => {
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
        for (const f of files.slice(0, 60)) {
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
              shell.setState?.({ gitDiff: typeof res?.diff === "string" ? res.diff : "", sideDiffError: "" } as any);
              render();
            })
            .catch((err: any) => {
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
        termView.render(wrap, { shell, state: st });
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
    const main = el("main", {
      className: "pgc-main",
      dataset: { codingMain: "", ...(narrow ? { narrow: "" } : {}) },
    });

    const st = shell.getState?.() || {};
    const places = store.placesList();
    const target: CodingFocusTarget | null =
      activeFocus ||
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
      const hdr =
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
              onRenameThing: (next) => store.renameTarget(settingsTarget.id, next),
            });
      main.appendChild(hdr);
      main.appendChild(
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
              onRename: (next) => store.renameTarget(settingsTarget.id, next, settingsTarget.targetKind || settingsTarget.kind),
            }),
          ],
        })
      );
      return main;
    }

    // 1b. Inbox route
    if (route.kind === "inbox") {
      main.appendChild(
        renderMainHeader({
          mark: "inbox",
          name: MSG.inbox,
          gear: "none",
          settings,
          narrow,
          onOpenRail: openRailDrawer,
        })
      );
      main.appendChild(
        el("div", {
          className: "pgc-inset pgc-inset-inbox",
          children: [
            renderInboxView({
              store: inboxStore,
              narrow,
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
            }),
          ],
        })
      );
      return main;
    }

    // 2. Start route or no focus
    if (route.kind === "start" || !target) {
      const startPlace = route.kind === "start" ? route.place : st.cwd || ROOT_ID;
      main.appendChild(
        renderMainHeader({
          mark: "code",
          name: MSG.app,
          gear: "toggle",
          settings,
          narrow,
          onOpenRail: openRailDrawer,
        })
      );
      main.appendChild(
        el("div", {
          className: "pgc-inset",
          children: [
            renderStartComposer({
              root: ROOT_ID,
              place: startPlace,
              places,
              shell,
              narrow,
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
        })
      );
      return main;
    }

    // 3. Session focus
    if (target.kind === "workspace" && target.targetKind === "session") {
      const thingsList = store.sessionThings(target.id);
      const hereNode = opts.presentPeople
        ? renderSessionHere({
            session: target.id,
            people: opts.presentPeople,
            narrow,
            shell,
          })
        : null;
      const thingsBtn = renderSessionThings({
        session: target.id,
        rows: thingsList,
        narrow,
        onOpenThing: (tid) => openPane(tid),
      });

      const actions: HTMLElement[] = [];
      if (hereNode) actions.push(hereNode);
      if (!narrow && thingsBtn) actions.push(thingsBtn);

      main.appendChild(
        renderMainHeader({
          mark: "chat",
          name: target.name,
          line: st.cwd || undefined,
          actions,
          gear: "toggle",
          settings,
          narrow,
          onOpenRail: openRailDrawer,
        })
      );

      tabs.setThings({ kind: "ready", rows: thingsList });

      const panes: SessionPane[] = [
        {
          pane: TRANSCRIPT_PANE_ID,
          title: MSG.chat,
          icon: "chat",
          closable: false,
          render: () => buildTranscriptPane(target.name),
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
            render: () => buildSidePaneNode(paneId, target.id, st.cwd || ""),
          };
        }),
      ];

      const addControl = renderAddViewButton({
        group: target.id,
        entries: tabs.availableEntries(),
        things: tabs.unopenedThings(),
        narrow,
        onAdd: (pick) => {
          tabs.open(pick);
        },
      });

      main.appendChild(
        renderSessionArea({
          panes,
          focused: tabs.focused,
          narrow,
          onFocus: (paneId) => {
            tabs.focus(paneId);
          },
          onClose: (paneId) => closePane(paneId),
          onSeen: (paneId) => tabs.markSeen(paneId),
          stripEnd: narrow ? thingsBtn : null,
          addControl,
        })
      );
      return main;
    }

    // 4. Hosted place or thing/person/group focus
    if (target.kind === "workspace") {
      main.appendChild(
        renderMainHeader({
          mark: "folder",
          name: target.name,
          line: target.workspace,
          gear: "toggle",
          settings,
          narrow,
          onOpenRail: openRailDrawer,
        })
      );
    } else {
      main.appendChild(
        renderFocusHeader({
          target,
          settings,
          narrow,
          onOpenRail: openRailDrawer,
          onRenameThing: (next) => store.renameTarget(target.id, next),
        })
      );
    }

    const startHereBtn = el("button", {
      className: "pgc-btn pgc-btn-primary",
      attrs: { type: "button" },
      text: "New session here",
    });
    startHereBtn.addEventListener("click", () => {
      route = { kind: "start", place: target.workspace || ROOT_ID };
      render();
    });

    main.appendChild(
      el("div", {
        className: "pgc-inset",
        children: [
          el("div", {
            className: "pgc-hosted-card",
            dataset: { codingHosted: target.id },
            children: [
              el("h3", { className: "pgc-hosted-title", text: target.name }),
              el("p", {
                className: "pgc-muted",
                text: `${target.targetKind || target.kind} · ${target.id}`,
              }),
              startHereBtn,
            ],
          }),
        ],
      })
    );
    return main;
  };

  const renderSidebar = (): HTMLElement => {
    const aside = el("aside", {
      className: narrow ? "pgc-drawer" : "pgc-sidebar",
      dataset: { codingSidebar: "", ...(collapsed && !narrow ? { collapsed: "" } : {}) },
    });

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
    aside.appendChild(head);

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

    if (!collapsed || narrow) {
      const scroll = el("div", {
        className: "pgc-rail-scroll",
        children: [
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
          }),
        ],
      });
      aside.appendChild(scroll);
    } else {
      const compactTop = el("div", {
        className: "pgc-compact-top",
        dataset: { codingCompactTop: "" },
      });
      const newIcon = renderRailNewIcon({
        model: store.model,
        onPress: openNewStart,
      });
      if (newIcon) compactTop.appendChild(newIcon);
      compactTop.appendChild(
        renderRailSearchIcon({
          active: searchOpen,
          onPress: toggleSearch,
        })
      );
      aside.appendChild(compactTop);
      aside.appendChild(el("div", { className: "pgc-fill" }));
    }

    const inboxState = inboxStore.getState();
    aside.appendChild(
      renderRailFoot({
        root: ROOT_ID,
        rootName: "Global",
        settingsOpen: route.kind === "settings" && (!activeFocus || activeFocus.id === ROOT_ID),
        compact: collapsed && !narrow,
        inboxCount: inboxState.activeRows.length,
        inboxOpen: route.kind === "inbox",
        inboxDisabled: inboxState.authDenied,
        things: store.model.things,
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
    return aside;
  };

  const render = () => {
    const children: HTMLElement[] = [];
    if (narrow) {
      if (drawerOpen) {
        const backdrop = el("div", {
          className: "pgc-drawer-backdrop",
          children: [renderSidebar()],
        });
        backdrop.addEventListener("click", (ev) => {
          if (ev.target === backdrop) {
            drawerOpen = false;
            render();
          }
        });
        children.push(backdrop);
      }
      children.push(renderMain());
    } else {
      children.push(renderSidebar(), renderMain());
    }

    if (activeDialog) {
      children.push(
        renderRailDialog({
          dialog: activeDialog,
          shell,
          places: store.placesList(),
          onClose: () => setDialog(null),
          onCreate: (ws, kind, name) => store.model.createIn(ws, kind, name),
          onMoveWorkspace: (ws, targetParent) => store.model.moveWorkspace(ws, targetParent),
          onMoveThing: (thing, fromWs, targetWs) =>
            store.model.moveThing
              ? store.model.moveThing(thing, fromWs, targetWs)
              : Promise.reject(new Error("Move thing unavailable in this shell")),
        })
      );
    }

    rootEl.replaceChildren(...children);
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
      inboxStore.dispose();
      sessionSettingsStore?.dispose();
      store.dispose();
      rootEl.remove();
    },
  };
}
