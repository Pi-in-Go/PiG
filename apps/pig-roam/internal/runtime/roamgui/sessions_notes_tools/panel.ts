// Standalone DOM panel for @pig-roam/gui-sessions-notes-tools (zero @pig-roam/app/v1/web import so bun test runs directly).
// Wires upstream-ported FirstLogin, LocationPicker/LocationChoices/LocationWords, SessionLocation,
// NotesScreen, and CodingToolsSettings/CodingToolsMake against verified PiG Roam server routes:
//   - GET/PATCH /api/sessions/defaults
//   - GET /api/workspace/recent
//   - POST /api/workspace/select
//   - GET /api/workspace/files?cwd=
//   - GET /api/models
//   - GET /api/providers
//   - GET /api/providers/detected
//   - GET/POST /api/notes/notebooks
//   - GET/POST/PATCH/DELETE /api/notes
//   - PUT /api/notes/order
//   - GET/PUT /api/tools

import {
  btn,
  clearNode,
  CODING_TOOLS,
  createFocusKeeper,
  type CodingTool,
  el,
  ensureStylesheet,
  type FolderPath,
  type Location,
  type MachineRow,
  makeErrorLine,
  MSG,
  type NotebookRow,
  type NoteId,
  type NoteRow,
  type NotesOrder,
  setErrorLine,
  type ShellLike,
  type ToolsPolicy,
} from "./types.ts";
import { FirstLogin } from "./first-login.ts";
import { LocationPickerView, StartLocationPill } from "./location-picker.ts";
import type { BrowseEntry } from "./location-sheet.ts";
import { SessionLocationView } from "./session-location.ts";
import { type NotesDraft, NotesScreen } from "./notes-view.ts";
import { CodingToolsSettings } from "./tools-switches.ts";

export type PanelTab = "all" | "sessions" | "notes" | "tools";

interface LoadedSessionsState {
  complete: boolean;
  authDenied: boolean;
  providers: Array<{ provider: string; configured: boolean }>;
  workspace: string;
  defaultsThing: string;
  canEdit: boolean;
  chosen: Location | null;
  running: Location | undefined;
  machines: MachineRow[];
  thisDeviceId: string;
  homeByMachine: Record<string, FolderPath | null>;
  recentFolders: FolderPath[];
  error: string;
}

interface LoadedNotesState {
  authDenied: boolean;
  notebooks: NotebookRow[];
  selectedNotebook: string;
  mayMake: boolean;
  rows: NoteRow[] | undefined;
  moreAfter: boolean;
  nextCursor: string;
  order: NotesOrder;
  canWrite: boolean;
  loading: boolean;
  error: string;
}

interface LoadedToolsState {
  authDenied: boolean;
  policy: ToolsPolicy;
  off: CodingTool[];
  pending: boolean;
  error: string;
}

function policyToOff(policy: Partial<ToolsPolicy> | undefined): CodingTool[] {
  if (!policy) return [];
  const off: CodingTool[] = [];
  for (const tool of CODING_TOOLS) {
    if (policy[tool] === false) off.push(tool);
  }
  return off;
}

function normalizeMachines(raw: unknown, thisDeviceId: string): MachineRow[] {
  if (!Array.isArray(raw) || raw.length === 0) {
    return [{ machine: thisDeviceId, name: MSG.thisDevice, usable: true, status: "available" }];
  }
  return raw.map((item: any) => ({
    machine: String(item?.machine ?? item?.id ?? thisDeviceId),
    name: String(item?.name ?? MSG.thisDevice),
    usable: item?.usable !== false,
    status: item?.status ? String(item.status) : "available",
  }));
}

function normalizeNoteRows(raw: unknown): NoteRow[] {
  if (!Array.isArray(raw)) return [];
  return raw.map((n: any) => ({
    note: String(n?.note ?? n?.id ?? ""),
    text: String(n?.text ?? ""),
    writtenAt: Number(n?.writtenAt ?? 0),
    author:
      n?.author && typeof n.author === "object"
        ? n.author
        : { kind: "server" },
  }));
}

function isAuthError(err: unknown): boolean {
  if (typeof err === "object" && err !== null && "status" in err) {
    const status = Number((err as { status?: unknown }).status);
    if (status === 401 || status === 403) return true;
  }
  const msg = err instanceof Error ? err.message : String(err ?? "");
  return /\b(401|403)\b|unauthorized|forbidden|owner only/i.test(msg);
}

async function optionalApi<T>(shell: ShellLike, path: string, opts?: RequestInit): Promise<T | null> {
  try {
    return await shell.apiFetch<T>(path, opts);
  } catch (err) {
    if (isAuthError(err)) throw err;
    return null;
  }
}

export function mountSessionsSection(container: HTMLElement, shell: ShellLike): () => void {
  ensureStylesheet(shell);
  let disposed = false;
  const root = el("div", "snt-section", undefined, { "data-snt-section": "sessions" });
  const errorLine = makeErrorLine();
  const state: LoadedSessionsState = {
    complete: false,
    authDenied: false,
    providers: [],
    workspace: "",
    defaultsThing: "",
    canEdit: true,
    chosen: null,
    running: undefined,
    machines: [{ machine: "local", name: MSG.thisDevice, usable: true, status: "available" }],
    thisDeviceId: "local",
    homeByMachine: { local: null },
    recentFolders: [],
    error: "",
  };

  const browseList = async (_machine: string, folder: FolderPath | null): Promise<readonly BrowseEntry[]> => {
    const target = folder ?? state.chosen?.folder ?? "";
    const qs = target ? `?cwd=${encodeURIComponent(target)}` : "";
    const data = await shell.apiFetch<{ cwd?: string; files?: Array<string | { path?: string; name?: string; isDir?: boolean; kind?: string }> }>(
      `/api/workspace/files${qs}`,
    );
    const cwd = String(data?.cwd ?? target);
    const files = Array.isArray(data?.files) ? data.files : [];
    const seenDirs = new Set<string>();
    const entries: BrowseEntry[] = [];
    for (const f of files) {
      if (typeof f === "string") {
        const slash = f.indexOf("/");
        if (slash > 0) {
          const dir = f.slice(0, slash);
          if (!seenDirs.has(dir)) {
            seenDirs.add(dir);
            entries.push({ path: cwd ? `${cwd.replace(/\/$/, "")}/${dir}` : dir, name: dir, isDir: true });
          }
        }
      } else if (f && typeof f === "object") {
        const isDir = f.isDir === true || f.kind === "directory";
        const p = String(f.path ?? f.name ?? "");
        if (!p) continue;
        entries.push({ path: p, name: String(f.name ?? p), isDir });
      }
    }
    return entries;
  };

  // Locations are set one after another, so the last one picked is the one that stays.
  let moving: Promise<void> = Promise.resolve();
  let moves = 0;
  const applyLocation = (next: Location): Promise<void> => {
    const run = moves === 0 ? moveTo(next) : moving.then(() => moveTo(next));
    moves++;
    moving = run.catch(() => {}).finally(() => {
      moves--;
    });
    return run;
  };
  /** Picks a location; `moveTo` has shown why when it fails. */
  const pickLocation = (next: Location | null): void => {
    if (next) applyLocation(next).catch(() => {});
  };

  const moveTo = async (next: Location): Promise<void> => {
    if (disposed) return;
    setErrorLine(errorLine, "");
    try {
      if (state.defaultsThing) {
        await shell.apiFetch("/api/sessions/defaults", {
          method: "PATCH",
          body: JSON.stringify({
            workspace: state.workspace,
            thing: state.defaultsThing,
            location: next,
          }),
        });
      }
      await shell.apiFetch("/api/workspace/select", {
        method: "POST",
        body: JSON.stringify({ path: next.folder }),
      });
      state.chosen = next;
      state.running = next;
      if (!state.recentFolders.includes(next.folder)) {
        state.recentFolders = [next.folder, ...state.recentFolders].slice(0, 5);
      }
      render();
    } catch (err) {
      setErrorLine(errorLine, err);
      throw err;
    }
  };

  const render = (): void => {
    if (disposed) return;
    clearNode(root);

    if (state.authDenied) {
      setErrorLine(errorLine, state.error || "Access denied.");
      root.appendChild(errorLine);
      return;
    }

    root.appendChild(
      FirstLogin({
        complete: state.complete,
        providers: state.providers,
        canMakeProvider: true,
        onSignIn: () => shell.setRoute?.("settings"),
      }),
    );

    const locCard = el("div", "snt-card", undefined, { "data-snt-location-card": "" });
    locCard.appendChild(el("h3", "snt-subheading", MSG.whereItRuns));
    locCard.appendChild(
      SessionLocationView({
        chosen: state.chosen,
        running: state.running,
        canConfigure: state.canEdit,
        machines: state.machines,
        thisDeviceId: state.thisDeviceId,
        homeByMachine: state.homeByMachine,
        recentFolders: state.recentFolders,
        onBrowseList: browseList,
        onMove: applyLocation,
      }),
    );
    locCard.appendChild(
      el("div", "snt-row-divider"),
    );
    locCard.appendChild(el("span", "snt-row-note", MSG.whereItWorks));
    locCard.appendChild(
      StartLocationPill({
        value: state.chosen,
        machines: state.machines,
        thisDeviceId: state.thisDeviceId,
        homeByMachine: state.homeByMachine,
        recentFolders: state.recentFolders,
        onBrowseList: browseList,
        onChange: pickLocation,
      }),
    );
    root.appendChild(locCard);

    const defaultsRowCard = el("div", "snt-card");
    const row = el("div", "snt-kv-row");
    row.append(
      el("span", "snt-kv-label", MSG.folderRow),
      LocationPickerView({
        look: "row",
        value: state.chosen,
        machines: state.machines,
        thisDeviceId: state.thisDeviceId,
        homeByMachine: state.homeByMachine,
        recentFolders: state.recentFolders,
        onBrowseList: browseList,
        onChange: pickLocation,
      }),
    );
    defaultsRowCard.append(el("span", "snt-row-note", MSG.defaultsNote), row);
    root.appendChild(defaultsRowCard);
    setErrorLine(errorLine, state.error);
    root.appendChild(errorLine);
  };

  const load = async (): Promise<void> => {
    try {
      const [defaultsSnap, recentSnap, detectedSnap, modelsSnap, providersSnap] = await Promise.all([
        optionalApi<any>(shell, "/api/sessions/defaults"),
        optionalApi<any>(shell, "/api/workspace/recent"),
        optionalApi<any>(shell, "/api/providers/detected"),
        optionalApi<any>(shell, "/api/models"),
        optionalApi<any>(shell, "/api/providers"),
      ]);
      if (disposed) return;

      const cwd = String(recentSnap?.cwd ?? shell.getState?.()?.cwd ?? "");
      const recentList = Array.isArray(recentSnap?.recent)
        ? recentSnap.recent.map((r: any) => String(r?.path ?? "")).filter(Boolean).slice(0, 5)
        : [];

      state.authDenied = false;
      state.error = "";
      state.workspace = String(defaultsSnap?.workspace ?? "");
      state.defaultsThing = String(defaultsSnap?.thing ?? "");
      state.canEdit = defaultsSnap?.canEdit !== false;
      state.machines = normalizeMachines(defaultsSnap?.machines, "local");
      state.thisDeviceId = state.machines[0]?.machine ?? "local";
      state.recentFolders = recentList;

      const defLoc = defaultsSnap?.defaults?.location;
      if (defLoc && typeof defLoc.machine === "string" && typeof defLoc.folder === "string") {
        state.chosen = { machine: defLoc.machine, folder: defLoc.folder };
      } else if (cwd) {
        state.chosen = { machine: state.thisDeviceId, folder: cwd };
      } else {
        state.chosen = null;
      }
      state.running = cwd ? { machine: state.thisDeviceId, folder: cwd } : undefined;
      state.homeByMachine = { [state.thisDeviceId]: cwd || null };

      const detectedProviders = Array.isArray(detectedSnap?.providers)
        ? detectedSnap.providers.filter((p: any) => p?.configured)
        : [];
      const modelCount = Number(modelsSnap?.count ?? providersSnap?.availableModelsCount ?? 0);
      const activeProviders =
        detectedProviders.length > 0
          ? detectedProviders
          : modelCount > 0
            ? [{ provider: "models", configured: true }]
            : [];
      state.providers = activeProviders;
      state.complete = true;
      render();
    } catch (err) {
      if (disposed) return;
      state.authDenied = isAuthError(err);
      state.complete = false;
      state.canEdit = false;
      state.providers = [];
      state.recentFolders = [];
      state.chosen = null;
      state.running = undefined;
      state.error = err instanceof Error ? err.message : String(err);
      render();
    }
  };

  render();
  clearNode(container);
  container.appendChild(root);
  void load();

  return () => {
    disposed = true;
    root.remove();
  };
}

export function mountNotesSection(container: HTMLElement, shell: ShellLike): () => void {
  ensureStylesheet(shell);
  let disposed = false;
  const root = el("div", "snt-section", undefined, { "data-snt-section": "notes" });
  const state: LoadedNotesState = {
    authDenied: false,
    notebooks: [],
    selectedNotebook: "",
    mayMake: false,
    rows: undefined,
    moreAfter: false,
    nextCursor: "",
    order: "newest",
    canWrite: false,
    loading: true,
    error: "",
  };

  let pageSeq = 0;
  let appending = false;
  let creating = false;
  const drafts = new Map<string, NotesDraft>();
  const draftOf = (notebook: string): NotesDraft => {
    let draft = drafts.get(notebook);
    if (!draft) drafts.set(notebook, (draft = { add: "" }));
    return draft;
  };
  const keepFocus = createFocusKeeper(root);

  const loadPage = async (append = false): Promise<void> => {
    // A page that is already loading ends in the same place as another "More".
    if (append && (appending || state.loading)) return;
    const seq = ++pageSeq;
    appending = append;
    if (!state.selectedNotebook) {
      state.rows = [];
      state.loading = false;
      state.moreAfter = false;
      render();
      return;
    }
    state.loading = !append;
    state.error = "";
    render();
    try {
      const qs = new URLSearchParams({ notebook: state.selectedNotebook });
      if (append && state.nextCursor) qs.set("after", state.nextCursor);
      const page = await shell.apiFetch<any>(`/api/notes?${qs.toString()}`);
      if (disposed || seq !== pageSeq) return;
      appending = false;
      const incoming = normalizeNoteRows(page?.rows);
      state.rows = append && state.rows ? [...state.rows, ...incoming] : incoming;
      state.order = page?.order === "oldest" ? "oldest" : "newest";
      state.nextCursor = String(page?.next ?? "");
      state.moreAfter = Boolean(page?.moreAfter);
      state.canWrite = Boolean(page?.canWrite);
      state.authDenied = false;
      state.loading = false;
      render();
    } catch (err) {
      if (disposed || seq !== pageSeq) return;
      appending = false;
      state.loading = false;
      if (isAuthError(err)) {
        state.authDenied = true;
        state.rows = [];
        state.moreAfter = false;
        state.nextCursor = "";
        state.canWrite = false;
        state.mayMake = false;
      }
      state.error = err instanceof Error ? err.message : String(err);
      render();
    }
  };

  const loadNotebooks = async (): Promise<void> => {
    try {
      const snap = await shell.apiFetch<any>("/api/notes/notebooks");
      if (disposed) return;
      const list = Array.isArray(snap?.notebooks) ? (snap.notebooks as NotebookRow[]) : [];
      state.authDenied = false;
      state.notebooks = list;
      state.mayMake = Boolean(snap?.mayMake);
      if (!state.selectedNotebook && list.length > 0) {
        state.selectedNotebook = String(list[0].thing);
      }
      await loadPage(false);
    } catch (err) {
      if (disposed) return;
      state.loading = false;
      state.rows = [];
      if (isAuthError(err)) {
        state.authDenied = true;
        state.notebooks = [];
        state.selectedNotebook = "";
        state.mayMake = false;
        state.canWrite = false;
        state.moreAfter = false;
      }
      state.error = err instanceof Error ? err.message : String(err);
      render();
    }
  };

  const render = (): void => {
    if (!disposed) keepFocus(draw);
  };

  const draw = (): void => {
    clearNode(root);

    const card = el("div", "snt-card", undefined, { "data-snt-notes-card": "" });
    const header = el("div", "snt-notes-header");
    header.appendChild(el("h3", "snt-subheading", MSG.notesKindTitle));

    if (state.notebooks.length > 0) {
      const select = el("select", "snt-select", undefined, {
        "aria-label": MSG.notesKindTitle,
        "data-notes-notebook-select": "",
      }) as HTMLSelectElement;
      for (const nb of state.notebooks) {
        const opt = el("option", undefined, nb.name, { value: nb.thing }) as HTMLOptionElement;
        opt.selected = nb.thing === state.selectedNotebook;
        select.appendChild(opt);
      }
      select.addEventListener("change", () => {
        state.selectedNotebook = select.value;
        void loadPage(false);
      });
      header.appendChild(select);
    }
    card.appendChild(header);

    if (state.mayMake && state.notebooks.length === 0) {
      const createForm = el("form", "snt-inline-form", undefined, { "data-notes-create-notebook": "" });
      const nameInput = el("input", "snt-input", undefined, {
        type: "text",
        placeholder: MSG.notebookName,
        "aria-label": MSG.notebookName,
      });
      const createBtn = btn(MSG.createNotebook, "snt-btn snt-btn-primary", () => {
        const name = nameInput.value.trim();
        if (!name || creating) return;
        creating = true;
        createBtn.disabled = true;
        void shell
          .apiFetch<any>("/api/notes/notebooks", {
            method: "POST",
            body: JSON.stringify({ name }),
          })
          .then((res) => {
            if (res?.notebook?.thing) state.selectedNotebook = String(res.notebook.thing);
            return loadNotebooks();
          })
          .catch((err) => {
            state.error = err instanceof Error ? err.message : String(err);
            createBtn.disabled = false;
            render();
          })
          .finally(() => {
            creating = false;
          });
      });
      createForm.addEventListener("submit", (ev) => {
        ev.preventDefault();
        createBtn.click();
      });
      createForm.append(nameInput, createBtn);
      card.appendChild(createForm);
    }

    card.appendChild(
      NotesScreen({
        draft: draftOf(state.selectedNotebook),
        rows: state.rows,
        loading: state.loading,
        moreAfter: state.moreAfter,
        canWrite: state.canWrite,
        order: state.order,
        error: state.error,
        onAdd: async (text) => {
          await shell.apiFetch("/api/notes", {
            method: "POST",
            body: JSON.stringify({ notebook: state.selectedNotebook, text }),
          });
          await loadPage(false);
        },
        onEdit: async (note: NoteId, text: string) => {
          await shell.apiFetch("/api/notes", {
            method: "PATCH",
            body: JSON.stringify({ notebook: state.selectedNotebook, note, text }),
          });
          await loadPage(false);
        },
        onRemove: async (note: NoteId) => {
          await shell.apiFetch("/api/notes", {
            method: "DELETE",
            body: JSON.stringify({ notebook: state.selectedNotebook, note }),
          });
          await loadPage(false);
        },
        onMore: () => loadPage(true),
        onOrderChange: async (nextOrder) => {
          await shell.apiFetch("/api/notes/order", {
            method: "PUT",
            body: JSON.stringify({ notebook: state.selectedNotebook, order: nextOrder }),
          });
          await loadPage(false);
        },
      }),
    );

    root.appendChild(card);
  };

  render();
  clearNode(container);
  container.appendChild(root);
  void loadNotebooks();

  return () => {
    disposed = true;
    root.remove();
  };
}

export function mountToolsSection(container: HTMLElement, shell: ShellLike): () => void {
  ensureStylesheet(shell);
  let disposed = false;
  const root = el("div", "snt-section", undefined, { "data-snt-section": "tools" });
  const state: LoadedToolsState = {
    authDenied: false,
    policy: { read: true, write: true, edit: true, bash: true },
    off: [],
    pending: true,
    error: "",
  };

  const keepFocus = createFocusKeeper(root);
  const render = (): void => {
    if (!disposed) keepFocus(draw);
  };

  const draw = (): void => {
    clearNode(root);
    const card = el("div", "snt-card", undefined, { "data-snt-tools-card": "" });
    card.appendChild(el("h3", "snt-subheading", MSG.toolsKindTitle));
    if (state.authDenied) {
      card.appendChild(makeErrorLine(state.error || "Access denied."));
      root.appendChild(card);
      return;
    }
    card.appendChild(
      CodingToolsSettings({
        off: state.off,
        pending: state.pending,
        error: state.error,
        onSwitch: async (tool, on) => {
          state.pending = true;
          state.error = "";
          render();
          try {
            const nextPolicy = { ...state.policy, [tool]: on };
            const res = await shell.apiFetch<{ ticks?: ToolsPolicy }>("/api/tools", {
              method: "PUT",
              body: JSON.stringify({ ticks: nextPolicy }),
            });
            state.policy = res?.ticks ?? nextPolicy;
            state.off = policyToOff(state.policy);
          } catch (err) {
            if (isAuthError(err)) {
              state.authDenied = true;
              state.off = [];
            }
            state.error = err instanceof Error ? err.message : String(err);
          } finally {
            state.pending = false;
            render();
          }
        },
      }),
    );
    root.appendChild(card);
  };

  const load = async (): Promise<void> => {
    try {
      const res = await shell.apiFetch<{ ticks?: ToolsPolicy }>("/api/tools");
      if (disposed) return;
      state.authDenied = false;
      state.policy = res?.ticks ?? { read: true, write: true, edit: true, bash: true };
      state.off = policyToOff(state.policy);
      state.pending = false;
      render();
    } catch (err) {
      if (disposed) return;
      state.pending = false;
      if (isAuthError(err)) {
        state.authDenied = true;
        state.off = [];
      }
      state.error = err instanceof Error ? err.message : String(err);
      render();
    }
  };

  render();
  clearNode(container);
  container.appendChild(root);
  void load();

  return () => {
    disposed = true;
    root.remove();
  };
}

export function mountSessionsNotesToolsPanel(
  container: HTMLElement,
  shell: ShellLike,
  initialTab: PanelTab = "all",
): () => void {
  ensureStylesheet(shell);
  let activeTab: PanelTab = initialTab;
  let sectionDisposers: Array<() => void> = [];

  const root = el("div", "snt-root", undefined, { "data-pig-roam-gui-snt": "" });
  const tabs = el("div", "snt-tabs", undefined, { role: "tablist" });
  const body = el("div", "snt-body");

  const disposeSections = (): void => {
    while (sectionDisposers.length > 0) {
      sectionDisposers.pop()?.();
    }
  };

  const renderBody = (): void => {
    disposeSections();
    clearNode(body);

    if (activeTab === "all") {
      const sHost = el("div", "snt-pane-host");
      const nHost = el("div", "snt-pane-host");
      const tHost = el("div", "snt-pane-host");
      body.append(sHost, nHost, tHost);
      sectionDisposers.push(
        mountSessionsSection(sHost, shell),
        mountNotesSection(nHost, shell),
        mountToolsSection(tHost, shell),
      );
      return;
    }

    const host = el("div", "snt-pane-host");
    body.appendChild(host);
    if (activeTab === "sessions") sectionDisposers.push(mountSessionsSection(host, shell));
    else if (activeTab === "notes") sectionDisposers.push(mountNotesSection(host, shell));
    else sectionDisposers.push(mountToolsSection(host, shell));
  };

  const tabSpecs: Array<{ id: PanelTab; label: string }> = [
    { id: "all", label: "All" },
    { id: "sessions", label: MSG.sessionsPlugin },
    { id: "notes", label: MSG.notesPlugin },
    { id: "tools", label: MSG.toolsPlugin },
  ];

  const renderTabs = (): void => {
    clearNode(tabs);
    for (const spec of tabSpecs) {
      const selected = activeTab === spec.id;
      tabs.appendChild(
        btn(
          spec.label,
          `snt-tab${selected ? " is-active" : ""}`,
          () => {
            if (activeTab === spec.id) return;
            activeTab = spec.id;
            renderTabs();
            renderBody();
          },
          {
            role: "tab",
            "aria-selected": selected ? "true" : "false",
            "data-snt-tab": spec.id,
          },
        ),
      );
    }
  };

  renderTabs();
  renderBody();
  root.append(tabs, body);
  clearNode(container);
  container.appendChild(root);

  return () => {
    disposeSections();
    root.remove();
  };
}
