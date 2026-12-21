// @pig-roam/gui-files-prompt web facet entrypoint.
// Ports upstream v1.10.0 plugins/{files,mentions,prompt}/*.tsx into strict-CSP pure-DOM components.

import { defineFacet } from "@pig-roam/app/v1/web";
import {
  createShellFilesClient,
  expandMentionsText,
  fetchMentionCompletions,
  fetchPromptContext,
  fillPromptTemplate,
} from "./api_client.ts";
import { renderFilePane } from "./file_view.ts";
import { renderFilesPane, renderPicker } from "./files_browser.ts";
import {
  createMentionRegistry,
  extractAtTrigger,
  FILE_MENTION_SPEC,
  matchFileMentions,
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
import { btn, el, type PromptContextData, replaceAll, type ShellLike } from "./types.ts";
import { createViewerRegistry } from "./viewers.ts";

const PLUGIN_PKG = "@pig-roam/gui-files-prompt";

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

  let cachedPromptCtx: PromptContextData | null = null;
  let cachedFiles: string[] = [];
  let selectedFilePath: string | undefined;

  const refreshContext = async () => {
    try {
      cachedPromptCtx = await fetchPromptContext(shell as ShellLike);
    } catch {
      cachedPromptCtx = { agentsFiles: [], skills: [], templates: [] };
    }
    try {
      const client = createShellFilesClient(shell as ShellLike);
      if (client.search) {
        const found = await client.search("");
        cachedFiles = found.map((f) => (f.kind === "directory" ? `${f.path}/` : f.path));
      }
    } catch {
      cachedFiles = [];
    }
  };

  const renderPromptSuite = (target: HTMLElement): (() => void) => {
    const disposes: Array<() => void> = [];
    const wrap = el("div", "pfp-workspace");
    const instHost = el("section", "pfp-pane");
    const agentsHost = el("section", "pfp-pane");
    const skillsHost = el("section", "pfp-pane");
    const tmplHost = el("section", "pfp-pane");
    wrap.append(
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

    const paintAll = (ctx: PromptContextData | undefined) => {
      while (disposes.length) disposes.pop()?.();
      disposes.push(
        renderInstructionsSettings(instHost, {
          text: String(shell.getState()?.instructions ?? ""),
          onSave: (text) => {
            shell.setState?.({ instructions: text });
          },
        }),
      );
      disposes.push(
        renderAgentsFilesSettings(agentsHost, {
          context: ctx,
          heading: "session",
        }),
      );
      disposes.push(
        renderSkillsSettings(skillsHost, {
          context: ctx,
          heading: "session",
        }),
      );
      disposes.push(
        renderTemplatesSettings(tmplHost, {
          context: ctx,
          heading: "session",
          onFillTemplate: (path, args) => fillPromptTemplate(shell as ShellLike, path, args),
        }),
      );
    };

    paintAll(cachedPromptCtx ?? undefined);
    void fetchPromptContext(shell as ShellLike)
      .then((ctx) => {
        cachedPromptCtx = ctx;
        paintAll(ctx);
      })
      .catch(() => paintAll({ agentsFiles: [], skills: [], templates: [] }));

    return () => {
      while (disposes.length) disposes.pop()?.();
    };
  };

  const renderFilesAndViewer = (target: HTMLElement): (() => void) => {
    const client = createShellFilesClient(shell as ShellLike);
    const wrap = el("div", "pfp-workspace");
    const tabs = el("div", "pfp-tabs");
    const body = el("div", "pfp-view-host");
    let activeTab: "files" | "file" | "mentions" | "prompt" = "files";
    let bodyDispose: (() => void) | null = null;

    const showTab = (next: typeof activeTab) => {
      activeTab = next;
      paint();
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

      if (activeTab === "files") {
        bodyDispose = renderFilesPane(body, {
          held: { kind: "ready", files: client },
          path: shell.getState()?.cwd || ".",
          onOpenFile: (p) => {
            selectedFilePath = p;
            void shell.selectFile?.(p);
            showTab("file");
          },
        });
      } else if (activeTab === "file") {
        bodyDispose = renderFilePane(body, {
          held: { kind: "ready", files: client },
          path: selectedFilePath,
          registry: viewers,
          onOpenFolder: () => showTab("files"),
        });
      } else if (activeTab === "mentions") {
        bodyDispose = renderMentionsPanel(body, {
          onLoad: (q) => fetchMentionCompletions(shell as ShellLike, q),
          onExpand: (text) => expandMentionsText(shell as ShellLike, text),
        });
      } else {
        bodyDispose = renderPromptSuite(body);
      }
    };

    wrap.append(tabs, body);
    replaceAll(target, wrap);
    paint();

    return () => {
      bodyDispose?.();
      bodyDispose = null;
    };
  };

  const cleanups: Array<() => void> = [];

  cleanups.push(
    host.registerCodingInspectorTab({
      id: "gui-files-prompt-files",
      label: filesMessages.title,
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
        renderFilesPane(container, {
          held: { kind: "ready", files: createShellFilesClient(shell as ShellLike) },
          path: ".",
          onOpenFile: (p) => {
            selectedFilePath = p;
            void shell.selectFile?.(p);
          },
        }),
    }),
  );

  cleanups.push(
    host.registerView({
      id: "file-pane",
      slot: "inspector",
      title: filesMessages.fileTitle,
      order: 26,
      render: (container) =>
        renderFilePane(container, {
          held: { kind: "ready", files: createShellFilesClient(shell as ShellLike) },
          path: selectedFilePath,
          registry: viewers,
        }),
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
      getSuggestions(val, cursor) {
        const trigger = extractAtTrigger(val, cursor, 2);
        if (!trigger) return null;
        void refreshContext();
        const state = shell.getState?.() || {};
        const party = matchPartyMentions(
          trigger.query,
          [{ party: { kind: "agent", session: state.activeSessionId || "main" }, name: "pi" }],
          { workspace: "default", session: state.activeSessionId || "main" },
          true,
        );
        const files = matchFileMentions(trigger.query, cachedFiles, "local");
        const skills = completeSkillMentions(trigger.query, cachedPromptCtx);
        const merged = [...party, ...skills, ...files].slice(0, 20);
        if (merged.length === 0) return null;
        return {
          header: "Mentions (@)",
          items: merged.map((item) => ({
            kind: item.type,
            label: `@${item.label}`,
            detail: item.hint || "",
            insertText: `@${item.label} `,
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
      getSuggestions(val, cursor) {
        const trigger = extractSlashTemplateTrigger(val, cursor);
        if (!trigger) return null;
        void refreshContext();
        const items = completeSlashTemplates(trigger.query, cachedPromptCtx);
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
        const dispose = renderPicker(overlay, {
          held: { kind: "ready", files: createShellFilesClient(shell as ShellLike) },
          pick: "file",
          onPick: (path) => {
            selectedFilePath = path;
            void shell.selectFile?.(path);
            dispose();
            overlay.remove();
          },
          onClose: () => {
            dispose();
            overlay.remove();
          },
        });
      },
    }),
  );

  host.onDispose(() => {
    while (cleanups.length) cleanups.pop()?.();
  });
});
