// @pig-roam/gui-files-prompt web facet entrypoint.
// Ports upstream v1.10.0 plugins/{files,mentions,prompt}/*.tsx into strict-CSP pure-DOM components.

import { defineFacet } from "@pig-roam/app/v1/web";
import {
  createShellFilesClient,
  expandMentionsText,
  fetchMentionCompletions,
  fetchPromptContext,
  fetchPromptSettings,
  fillPromptTemplate,
  savePromptSettings,
  type PromptSettingsDoc,
} from "./api_client.ts";
import { renderFilePane } from "./file_view.ts";
import { renderFilesPane, renderPicker } from "./files_browser.ts";
import {
  createMentionRegistry,
  extractAtTrigger,
  FILE_MENTION_SPEC,
  matchPartyMentions,
  PARTY_MENTION_SPEC,
  renderMentionsPanel,
} from "./mentions.ts";
import { filesMessages, promptMessages } from "./messages.ts";
import {
  completeSkillMentions,
  completeSlashTemplates,
  extractSlashTemplateTrigger,
  renderAgentsFilesSettings,
  renderInstructionsSettings,
  renderSkillsSettings,
  renderTemplatesSettings,
} from "./prompt_forms.ts";
import { btn, el, errorTextOf, type FileEntry, type PromptContextData, replaceAll, type ShellLike } from "./types.ts";
import { createViewerRegistry } from "./viewers.ts";

const PLUGIN_PKG = "@pig-roam/gui-files-prompt";
const FILES_TAB = "gui-files-prompt-files";

function ensureStylesheet(shell: ShellLike): void {
  if (typeof document === "undefined" || !document.head || !shell.pluginAssetUrl) return;
  const existing = document.querySelector(`link[data-pig-roam-plugin-css="${PLUGIN_PKG}"]`);
  if (existing) return;
  const link = document.createElement("link");
  link.rel = "stylesheet";
  link.href = shell.pluginAssetUrl(PLUGIN_PKG, "styles.css");
  link.setAttribute("data-pig-roam-plugin-css", PLUGIN_PKG);
  document.head.appendChild(link);
}

export default defineFacet((host) => {
  const { shell } = host;
  ensureStylesheet(shell as ShellLike);

  const viewers = createViewerRegistry();
  const mentionRegistry = createMentionRegistry();
  mentionRegistry.register(PARTY_MENTION_SPEC);
  mentionRegistry.register(FILE_MENTION_SPEC);
  mentionRegistry.register({
    name: "skill",
    title: promptMessages.skillsTitle,
    describe: () => promptMessages.skillMention,
  });

  let selected: { cwd: string; path: string } | undefined;
  const currentSelection = () => selected?.cwd === shell.getState().cwd ? selected?.path : undefined;
  const selectFile = (path: string) => {
    selected = { cwd: shell.getState().cwd, path };
    void shell.selectFile?.(path);
  };
  let prompt: { cwd: string; context: Promise<PromptContextData> } | undefined;
  const contextFor = (cwd: string) => {
    if (prompt?.cwd === cwd) return prompt.context;
    const context = fetchPromptContext(shell as ShellLike, cwd);
    prompt = { cwd, context };
    return context;
  };

  // Composer hooks are synchronous. Publish async matches back through the
  // host refresh hook only for the still-current workspace and trigger.
  let active: {
    cwd: string;
    query: string;
    kind: "mentions" | "templates";
    cancel(): void;
    files: readonly FileEntry[];
    context: PromptContextData | null;
  } | undefined;
  const cancelSuggestions = () => {
    if (!active) return;
    active.cancel();
    active = undefined;
  };

  const suggestions = (kind: "mentions" | "templates", query: string, refresh: () => void) => {
    const cwd = shell.getState().cwd || "";
    if (active?.cwd === cwd && active.query === query && active.kind === kind) return active;
    cancelSuggestions();
    const controller = new AbortController();
    const { signal } = controller;
    const slash = query.lastIndexOf("/");
    const timer = setTimeout(async () => {
      const files = createShellFilesClient(shell as ShellLike, cwd);
      const search = kind === "templates" ? Promise.resolve([])
        : slash < 0 ? files.search!(query, undefined, signal)
        : files.complete!(query.slice(slash + 1), query.slice(query.startsWith("~/") ? 2 : 0, slash), signal);
      const [found, context] = await Promise.allSettled([search, contextFor(cwd)]);
      if (signal.aborted || !active || (shell.getState().cwd || "") !== cwd) return;
      if (found.status === "fulfilled") active.files = found.value;
      if (context.status === "fulfilled") active.context = context.value;
      else if (prompt?.cwd === cwd) prompt = undefined;
      refresh();
    }, 90);
    active = {
      kind, cwd, query, files: [], context: null,
      cancel() {
        clearTimeout(timer);
        controller.abort();
      },
    };
    return active;
  };

  /** Renders for the workspace shown, anew when another one is: requests name the workspace they were made for. */
  const perWorkspace = (render: (cwd: string) => () => void): (() => void) => {
    let cwd = shell.getState().cwd || "";
    let dispose = render(cwd);
    const unsub = shell.subscribe?.((state: { cwd?: string }) => {
      if ((state.cwd || "") === cwd) return;
      cwd = state.cwd || "";
      dispose();
      dispose = render(cwd);
    });
    return () => {
      unsub?.();
      dispose();
    };
  };

  const renderPromptSuite = (target: HTMLElement): (() => void) => perWorkspace((cwd) => renderPromptOf(target, cwd));

  const renderPromptOf = (target: HTMLElement, cwd: string): (() => void) => {
    let disposed = false;
    const disposes: Array<() => void> = [];
    const wrap = el("div", "pfp-workspace");
    const instHost = el("section", "pfp-pane");
    const agentsHost = el("section", "pfp-pane");
    const skillsHost = el("section", "pfp-pane");
    const tmplHost = el("section", "pfp-pane");
    const problem = el("div", "pfp-note");
    problem.hidden = true;
    wrap.append(
      problem,
      el("strong", "", promptMessages.instructionsSection),
      instHost,
      el("strong", "", promptMessages.agentsFilesTitle),
      agentsHost,
      el("strong", "", promptMessages.skillsTitle),
      skillsHost,
      el("strong", "", promptMessages.templatesTitle),
      tmplHost,
    );
    replaceAll(target, wrap);

    const paintAll = (ctx: PromptContextData | undefined, settings?: PromptSettingsDoc) => {
      if (disposed) return;
      while (disposes.length) disposes.pop()?.();
      // Until the stored settings are known nothing can be changed: a save sends a form's whole state.
      const readOnly = settings === undefined;
      const instructionsText = settings?.instructions ?? String(shell.getState()?.instructions ?? "");
      disposes.push(
        renderInstructionsSettings(instHost, {
          text: instructionsText,
          readOnly,
          onSave: async (text) => {
            await savePromptSettings(shell as ShellLike, { instructions: text }, cwd);
            if ((shell.getState().cwd || "") === cwd) shell.setState?.({ instructions: text });
          },
        }),
      );
      disposes.push(
        renderAgentsFilesSettings(agentsHost, {
          switches: settings?.agentsFiles,
          readOnly,
          context: ctx,
          heading: "session",
          onSave: async (next) => {
            await savePromptSettings(shell as ShellLike, { agentsFiles: next }, cwd);
          },
        }),
      );
      disposes.push(
        renderSkillsSettings(skillsHost, {
          switches: settings?.skills,
          readOnly,
          context: ctx,
          heading: "session",
          onSave: async (next) => {
            await savePromptSettings(shell as ShellLike, { skills: next }, cwd);
          },
        }),
      );
      disposes.push(
        renderTemplatesSettings(tmplHost, {
          switches: settings?.templates,
          readOnly,
          context: ctx,
          heading: "session",
          onSave: async (next) => {
            await savePromptSettings(shell as ShellLike, { templates: next }, cwd);
          },
          onFillTemplate: (path, args) => fillPromptTemplate(shell as ShellLike, path, args, cwd),
        }),
      );
    };

    const load = () => {
      let failed: unknown;
      problem.hidden = true;
      void Promise.all([
        fetchPromptContext(shell as ShellLike, cwd).catch(() => ({ agentsFiles: [], skills: [], templates: [] }) as PromptContextData),
        fetchPromptSettings(shell as ShellLike, cwd).catch((err: unknown) => {
          failed = err;
          return undefined;
        }),
      ]).then(([ctx, settings]) => {
        if (disposed) return;
        prompt = { cwd, context: Promise.resolve(ctx) };
        paintAll(ctx, settings);
        if (settings) return;
        const line = el("p", "pfp-error", promptMessages.settingsFailed(errorTextOf(failed)));
        line.setAttribute("role", "alert");
        const retry = btn(promptMessages.retry, "pfp-btn pfp-btn-secondary", load);
        retry.setAttribute("data-prompt-settings-retry", "");
        replaceAll(problem, line, retry);
        problem.hidden = false;
      });
    };
    paintAll(undefined);
    load();

    return () => {
      disposed = true;
      while (disposes.length) disposes.pop()?.();
    };
  };

  const renderFilesAndViewer = (target: HTMLElement): (() => void) => {
    const wrap = el("div", "pfp-workspace");
    const tabs = el("div", "pfp-tabs");
    const tree = el("div", "pfp-view-host");
    const body = el("div", "pfp-view-host");
    let activeTab: "files" | "file" | "mentions" | "prompt" = currentSelection() ? "file" : "files";
    let treeDispose: (() => void) | undefined;
    let bodyDispose: (() => void) | null = null;
    let folder = ".";
    let cwd = shell.getState().cwd;
    let client = createShellFilesClient(shell as ShellLike, cwd);

    const showTab = (next: typeof activeTab) => {
      activeTab = next;
      paint();
    };

    const openFile = (path: string) => {
      selectFile(path);
      showTab("file");
    };
    const openFolder = (path: string) => {
      treeDispose?.();
      treeDispose = undefined;
      folder = path;
      showTab("files");
    };

    const paint = () => {
      bodyDispose?.();
      bodyDispose = null;

      const tFiles = btn(filesMessages.title, activeTab === "files" ? "pfp-seg-btn pfp-seg-active" : "pfp-seg-btn", () =>
        showTab("files"),
      );
      const tFile = btn(filesMessages.fileTitle, activeTab === "file" ? "pfp-seg-btn pfp-seg-active" : "pfp-seg-btn", () =>
        showTab("file"),
      );
      const tMentions = btn("Mentions", activeTab === "mentions" ? "pfp-seg-btn pfp-seg-active" : "pfp-seg-btn", () =>
        showTab("mentions"),
      );
      const tPrompt = btn(promptMessages.plugin, activeTab === "prompt" ? "pfp-seg-btn pfp-seg-active" : "pfp-seg-btn", () =>
        showTab("prompt"),
      );
      replaceAll(tabs, tFiles, tFile, tMentions, tPrompt);

      tree.hidden = activeTab !== "files";
      body.hidden = activeTab === "files";
      if (activeTab === "files") {
        replaceAll(body);
        treeDispose ??= renderFilesPane(tree, {
          held: { kind: "ready", files: client },
          path: folder,
          onOpenFile: openFile,
        });
      } else if (activeTab === "file") {
        bodyDispose = renderFilePane(body, {
          held: { kind: "ready", files: client },
          path: currentSelection() ?? shell.getState()?.selectedFile,
          registry: viewers,
          onOpenFolder: openFolder,
        });
      } else if (activeTab === "mentions") {
        bodyDispose = renderMentionsPanel(body, {
          onLoad: (q, signal) => fetchMentionCompletions(shell as ShellLike, q, cwd, signal),
          onExpand: async (text, placed) => {
            const result = await expandMentionsText(shell as ShellLike, text, cwd, placed);
            const blocks = result.mentions.flatMap((m) => m.content ?? []);
            return { text: [result.text, ...blocks.filter((b) => b.type === "text").map((b) => b.text)].join("\n") };
          },
          onOpenFile: (path, isFolder) => isFolder ? openFolder(path) : openFile(path),
        });
      } else {
        bodyDispose = renderPromptSuite(body);
      }
    };

    wrap.append(tabs, tree, body);
    replaceAll(target, wrap);
    paint();
    const unsub = shell.subscribe?.((state) => {
      if (cwd === state.cwd) return;
      cwd = state.cwd;
      client = createShellFilesClient(shell as ShellLike, cwd);
      selected = undefined;
      openFolder(".");
    });

    return () => {
      unsub?.();
      treeDispose?.();
      bodyDispose?.();
      bodyDispose = null;
    };
  };

  const cleanups: Array<() => void> = [];

  cleanups.push(
    host.registerCodingInspectorTab({
      id: FILES_TAB,
      label: "Files & Prompt",
      order: 25,
      render: (container) => renderFilesAndViewer(container),
    }),
  );

  cleanups.push(
    host.registerCodingInspectorTab({
      id: "gui-files-prompt-prompt",
      label: promptMessages.plugin,
      order: 45,
      render: (container) => renderPromptSuite(container),
    }),
  );

  cleanups.push(
    host.registerView({
      id: "files-pane",
      slot: "inspector",
      title: filesMessages.title,
      order: 25,
      render: (container) =>
        perWorkspace((cwd) =>
          renderFilesPane(container, {
            held: { kind: "ready", files: createShellFilesClient(shell as ShellLike, cwd) },
            path: ".",
            onOpenFile: selectFile,
          }),
        ),
    }),
  );

  cleanups.push(
    host.registerView({
      id: "file-pane",
      slot: "inspector",
      title: filesMessages.fileTitle,
      order: 26,
      render: (container) => {
        let lastPath = shell.getState()?.selectedFile || currentSelection();
        let lastCwd = shell.getState()?.cwd;
        let innerDispose = renderFilePane(container, {
          held: { kind: "ready", files: createShellFilesClient(shell as ShellLike) },
          path: lastPath,
          registry: viewers,
          onOpenFolder: () => {
            shell.setState?.({ inspectorTab: "files" });
          },
        });
        const unsub = shell.subscribe?.((nextState) => {
          const nextPath = nextState?.selectedFile || currentSelection();
          if (nextPath !== lastPath || nextState?.cwd !== lastCwd) {
            lastPath = nextPath;
            lastCwd = nextState?.cwd;
            innerDispose?.();
            innerDispose = renderFilePane(container, {
              held: { kind: "ready", files: createShellFilesClient(shell as ShellLike) },
              path: lastPath,
              registry: viewers,
              onOpenFolder: () => {
                shell.setState?.({ inspectorTab: "files" });
              },
            });
          }
        });
        return () => {
          unsub?.();
          innerDispose?.();
        };
      },
    }),
  );

  cleanups.push(
    host.registerView({
      id: "prompt-settings",
      slot: "inspector",
      title: promptMessages.plugin,
      order: 45,
      render: (container) => renderPromptSuite(container),
    }),
  );

  cleanups.push(
    host.registerView({
      id: "files-prompt-main",
      slot: "inspector",
      title: "Files & Prompt",
      order: 70,
      render: (container) => renderFilesAndViewer(container),
    }),
  );

  cleanups.push(
    host.registerComposerExt({
      id: "gui-files-prompt-mentions",
      order: 20,
      getSuggestions(val, cursor, ctx) {
        const trigger = extractAtTrigger(val, cursor, 2);
        if (!trigger) {
          if (active?.kind === "mentions") cancelSuggestions();
          return null;
        }
        const matches = suggestions("mentions", trigger.query, ctx.refresh);
        const state = shell.getState?.() || {};
        const party = matchPartyMentions(
          trigger.query,
          [{ party: { kind: "agent", session: state.activeSessionId || "main" }, name: "pi" }],
          { workspace: "default", session: state.activeSessionId || "main" },
          true,
        );
        const files = matches.files.map((entry) => ({
          type: "file",
          label: entry.kind === "directory" ? `${entry.path}/` : entry.path,
          hint: entry.kind === "directory" ? filesMessages.mentionFolder : filesMessages.fileMention,
        }));
        const skills = completeSkillMentions(trigger.query, matches.context);
        const merged = [...party, ...skills, ...files].slice(0, 20);
        if (merged.length === 0) return null;
        return {
          header: "Mentions (@)",
          items: merged.map((item) => ({
            kind: item.type,
            label: `@${item.label}`,
            detail: item.hint || "",
            insertText: item.type === "file" && item.label.endsWith("/") && !/[\s,;:!?"]/.test(item.label)
              ? `@${item.label}` : `@${item.label} `,
            replaceStart: trigger.start,
            replaceEnd: trigger.end,
          })),
        };
      },
    }),
  );

  cleanups.push(
    host.registerComposerExt({
      id: "gui-files-prompt-templates",
      order: 25,
      getSuggestions(val, cursor, ctx) {
        const trigger = extractSlashTemplateTrigger(val, cursor);
        if (!trigger) {
          if (active?.kind === "templates") cancelSuggestions();
          return null;
        }
        const matches = suggestions("templates", trigger.query, ctx.refresh);
        const items = completeSlashTemplates(trigger.query, matches.context);
        if (items.length === 0) return null;
        return {
          header: promptMessages.templatesTitle,
          items: items.map((item) => ({
            kind: "template",
            label: `/${item.label}`,
            detail: item.hint,
            insertText: item.insert,
            replaceStart: trigger.start,
            replaceEnd: trigger.end,
          })),
        };
      },
    }),
  );

  cleanups.push(
    host.registerPaletteAction({
      id: "gui-files-prompt-pick-file",
      label: filesMessages.pickFile,
      category: filesMessages.title,
      keywords: "file picker browse open",
      run: () => {
        const hostEl = document.body;
        if (!hostEl) return;
        const overlay = el("div", "pfp-sheet");
        hostEl.appendChild(overlay);
        const closeOverlay = () => {
          dispose();
          overlay.remove();
          document.removeEventListener("keydown", onEsc);
        };
        const onEsc = (ev: KeyboardEvent) => {
          if (ev.key === "Escape") {
            ev.preventDefault();
            closeOverlay();
          }
        };
        document.addEventListener("keydown", onEsc);
        overlay.addEventListener("click", (ev) => {
          if (ev.target === overlay) closeOverlay();
        });
        const dispose = renderPicker(overlay, {
          held: { kind: "ready", files: createShellFilesClient(shell as ShellLike) },
          pick: "file",
          onPick: (path) => {
            closeOverlay();
            selectFile(path);
            shell.setRoute("coding");
            window.dispatchEvent(new CustomEvent("pig-roam:open-inspector", {
              detail: { viewId: "file-pane", tab: FILES_TAB },
            }));
          },
          onClose: closeOverlay,
        });
      },
    }),
  );

  host.onDispose(() => {
    cancelSuggestions();
    while (cleanups.length) cleanups.pop()?.();
  });
});
