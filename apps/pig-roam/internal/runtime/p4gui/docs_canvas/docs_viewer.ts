// Docs & Markdown Documents viewer component (pure DOM, strict CSP, fail-closed 401/403).
// Discovers workspace .md docs via GET /api/files/index?dir=. and PiG Roam skills via GET /api/skills.
// Loads document contents via GET /api/workspace/file?path=<rel> with path-traversal protection.

import { createDocsCanvasApi, type DocsCanvasApi } from "./api_client.ts";
import { colorCode } from "./code_colors.ts";
import { type DocHeading, renderMarkdownInto } from "./markdown.ts";
import { docsCanvasMessages } from "./messages.ts";
import {
  createFocusKeeper,
  btn,
  el,
  errorTextOf,
  type FileIndexEntry,
  type FilePreviewResponse,
  formatBytes,
  isAuthRefusal,
  isMarkdownPath,
  normalizeRelativePath,
  type RecentWorkspace,
  replaceAll,
  resolveSkillRelPath,
  type ShellLike,
  type SkillInfo,
} from "./types.ts";

export interface DocsViewerOptions {
  readonly api: DocsCanvasApi;
}

/** The index and any reads it starts belong to one chat folder, even while switching chats. */
export function renderWorkspaceDocs(container: HTMLElement, shell: ShellLike): () => void {
  const show = () => renderDocsViewer(container, { api: createDocsCanvasApi(shell) });
  let cwd = shell.getState().cwd;
  let dispose = show();
  const unsubscribe = shell.subscribe?.((state) => {
    if (cwd === state.cwd) return;
    cwd = state.cwd;
    dispose();
    dispose = show();
  });
  return () => {
    unsubscribe?.();
    dispose();
  };
}

/** The viewers on the page, and the document asked for before one was. */
const viewers = new Set<(path: string) => void>();
let wanted = "";

/** Shows the document at `path` of the chat's folder: at once, or in the next viewer drawn. */
export function openDocument(path: string): void {
  if (!viewers.size) wanted = path;
  for (const show of viewers) show(path);
}

export function renderDocsViewer(container: HTMLElement, opts: DocsViewerOptions): () => void {
  const { api } = opts;
  let disposed = false;
  let authBlocked = false;
  let viewMode: "rendered" | "source" = "rendered";
  let showOutline = false;
  let filterText = "";
  let docs: FileIndexEntry[] = [];
  let skills: SkillInfo[] = [];
  let recents: RecentWorkspace[] = [];
  let workspaceCwd = "";
  let partialIndex = false;
  let selectedPath = "";
  let activeDoc: FilePreviewResponse | null = null;
  let activeOutline: DocHeading[] = [];
  let statusError = "";
  let loadingList = false;
  let loadingDoc = false;
  // The list and the document load on their own, so that neither drops the other's answer.
  let listSeq = 0;
  let docSeq = 0;

  const root = el("div", "gdoc-panel");
  root.setAttribute("data-gdoc-panel", "docs");

  const head = el("div", "gdoc-head");
  head.appendChild(el("h3", "gdoc-title", docsCanvasMessages.docsTitle));
  const refreshBtn = btn(docsCanvasMessages.refresh, "gdoc-btn", () => {
    if (authBlocked) return;
    void loadIndex();
  });
  refreshBtn.setAttribute("data-gdoc-action", "refresh-docs");
  head.appendChild(refreshBtn);

  const note = el("p", "gdoc-muted", docsCanvasMessages.docsNote);

  const toolbar = el("div", "gdoc-toolbar");
  const searchInput = el("input", "gdoc-input");
  searchInput.type = "search";
  searchInput.placeholder = docsCanvasMessages.searchDocsPlaceholder;
  searchInput.setAttribute("aria-label", docsCanvasMessages.searchDocsPlaceholder);
  searchInput.addEventListener("input", () => {
    if (authBlocked) return;
    filterText = searchInput.value;
    paintLists();
  });

  const renderedBtn = btn(docsCanvasMessages.modeRendered, "gdoc-btn gdoc-btn-active", () => {
    if (authBlocked) return;
    viewMode = "rendered";
    paintDoc();
  });
  renderedBtn.setAttribute("data-gdoc-mode", "rendered");

  const sourceBtn = btn(docsCanvasMessages.modeSource, "gdoc-btn", () => {
    if (authBlocked) return;
    viewMode = "source";
    paintDoc();
  });
  sourceBtn.setAttribute("data-gdoc-mode", "source");

  const outlineBtn = btn(docsCanvasMessages.toggleOutline, "gdoc-btn", () => {
    if (authBlocked) return;
    showOutline = !showOutline;
    paintDoc();
  });
  outlineBtn.setAttribute("data-gdoc-action", "toggle-outline");

  toolbar.append(searchInput, renderedBtn, sourceBtn, outlineBtn);

  const alertBox = el("div", "");
  const listsWrap = el("div", "gdoc-list");
  const docWrap = el("div", "gdoc-doc-body");

  root.append(head, note, toolbar, alertBox, listsWrap, docWrap);
  replaceAll(container, root);

  const syncDisabled = () => {
    searchInput.disabled = authBlocked;
    refreshBtn.disabled = authBlocked;
    renderedBtn.disabled = authBlocked;
    sourceBtn.disabled = authBlocked;
    outlineBtn.disabled = authBlocked;
    const buttons = listsWrap.querySelectorAll("button");
    for (const b of buttons) {
      (b as HTMLButtonElement).disabled = authBlocked;
    }
  };

  const failClosed = (err: unknown) => {
    authBlocked = true;
    docs = [];
    skills = [];
    recents = [];
    workspaceCwd = "";
    partialIndex = false;
    selectedPath = "";
    activeDoc = null;
    activeOutline = [];
    loadingList = false;
    loadingDoc = false;
    statusError = errorTextOf(err, docsCanvasMessages.authRequired);
    paintAlert();
    paintLists();
    paintDoc();
    syncDisabled();
  };

  const paintAlert = () => {
    if (!statusError) {
      replaceAll(alertBox);
      return;
    }
    const alert = el("div", "gdoc-alert", statusError);
    alert.setAttribute("role", "alert");
    replaceAll(alertBox, alert);
  };

  const keepFocus = createFocusKeeper(listsWrap);
  const paintLists = () => keepFocus(drawLists);

  const drawLists = () => {
    if (authBlocked) {
      replaceAll(listsWrap);
      return;
    }
    if (loadingList && docs.length === 0 && skills.length === 0) {
      replaceAll(listsWrap, el("p", "gdoc-muted", docsCanvasMessages.loadingDocs));
      return;
    }

    const q = filterText.trim().toLowerCase();
    const filteredDocs = docs.filter((d) => !q || d.path.toLowerCase().includes(q));
    const filteredSkills = skills.filter(
      (s) =>
        !q ||
        s.name.toLowerCase().includes(q) ||
        (s.description ?? "").toLowerCase().includes(q) ||
        s.path.toLowerCase().includes(q) ||
        s.scope.toLowerCase().includes(q),
    );

    const nodes: Node[] = [];

    if (partialIndex) {
      nodes.push(el("p", "gdoc-warn", docsCanvasMessages.partialIndex));
    }

    const docsHeading = el("h4", "gdoc-subtitle", docsCanvasMessages.workspaceDocsHeading);
    nodes.push(docsHeading);
    if (filteredDocs.length === 0) {
      nodes.push(el("p", "gdoc-muted", docsCanvasMessages.noDocs));
    } else {
      const ul = el("ul", "gdoc-row-list");
      for (const entry of filteredDocs) {
        const safeRel = normalizeRelativePath(entry.path);
        if (!safeRel) continue;
        const li = el("li", "");
        const rowBtn = btn(
          "",
          selectedPath === safeRel ? "gdoc-row-btn gdoc-row-btn-active" : "gdoc-row-btn",
          () => {
            if (authBlocked) return;
            void openDoc(safeRel);
          },
        );
        rowBtn.setAttribute("data-gdoc-doc", safeRel);
        const namePart = safeRel.split("/").pop() ?? safeRel;
        rowBtn.appendChild(el("span", "", namePart));
        rowBtn.appendChild(el("span", "gdoc-row-path", safeRel));
        li.appendChild(rowBtn);
        ul.appendChild(li);
      }
      nodes.push(ul);
    }

    nodes.push(el("h4", "gdoc-subtitle", docsCanvasMessages.skillsHeading));
    if (filteredSkills.length === 0) {
      nodes.push(el("p", "gdoc-muted", docsCanvasMessages.noSkills));
    } else {
      const ul = el("ul", "gdoc-row-list");
      for (const skill of filteredSkills) {
        const li = el("li", "gdoc-card");
        const meta = el("div", "gdoc-meta-row");
        meta.appendChild(el("strong", "", skill.name));
        meta.appendChild(el("span", "gdoc-badge", docsCanvasMessages.openSkillPath(skill.scope)));
        li.appendChild(meta);
        if (skill.description) {
          li.appendChild(el("p", "gdoc-muted", skill.description));
        }
        const safeRel = resolveSkillRelPath(skill.path, workspaceCwd);
        if (safeRel) {
          const openBtn = btn(safeRel, "gdoc-row-btn", () => {
            if (authBlocked) return;
            void openDoc(safeRel);
          });
          openBtn.setAttribute("data-gdoc-skill-doc", safeRel);
          li.appendChild(openBtn);
        }
        ul.appendChild(li);
      }
      nodes.push(ul);
    }

    if (recents.length > 0) {
      nodes.push(el("h4", "gdoc-subtitle", docsCanvasMessages.recentHeading));
      const rList = el("ul", "gdoc-row-list");
      for (const rec of recents.slice(0, 5)) {
        const label = rec.name ? `${rec.name} (${rec.path})` : rec.path;
        rList.appendChild(el("li", "gdoc-row-path", label));
      }
      nodes.push(rList);
    }

    replaceAll(listsWrap, ...nodes);
    syncDisabled();
  };

  const paintDoc = () => {
    renderedBtn.className = viewMode === "rendered" ? "gdoc-btn gdoc-btn-active" : "gdoc-btn";
    sourceBtn.className = viewMode === "source" ? "gdoc-btn gdoc-btn-active" : "gdoc-btn";
    outlineBtn.className = showOutline ? "gdoc-btn gdoc-btn-active" : "gdoc-btn";
    renderedBtn.setAttribute("aria-pressed", String(viewMode === "rendered"));
    sourceBtn.setAttribute("aria-pressed", String(viewMode === "source"));
    outlineBtn.setAttribute("aria-pressed", String(showOutline));

    if (authBlocked) {
      replaceAll(docWrap);
      return;
    }
    if (loadingDoc) {
      replaceAll(docWrap, el("p", "gdoc-muted", docsCanvasMessages.loadingDoc));
      return;
    }
    if (!activeDoc) {
      replaceAll(docWrap, el("p", "gdoc-muted", docsCanvasMessages.selectDocHint));
      return;
    }

    const parts: Node[] = [];
    const meta = el("div", "gdoc-meta-row");
    meta.appendChild(el("span", "gdoc-row-path", activeDoc.path));
    meta.appendChild(el("span", "gdoc-badge", formatBytes(activeDoc.size)));
    parts.push(meta);

    if (activeDoc.truncated) {
      parts.push(el("p", "gdoc-warn", docsCanvasMessages.truncatedDoc));
    }

    if (activeDoc.binary) {
      parts.push(el("p", "gdoc-warn", docsCanvasMessages.binaryDoc));
      replaceAll(docWrap, ...parts);
      return;
    }

    if (activeDoc.content.trim() === "") {
      parts.push(el("p", "gdoc-muted", docsCanvasMessages.emptyDoc));
      replaceAll(docWrap, ...parts);
      return;
    }

    const outlineHost = el("div", "");
    const bodyHost = el("div", "gdoc-card");

    if (viewMode === "source") {
      const pre = el("pre", "gdoc-source-pre", activeDoc.content);
      colorCode(pre, activeDoc.content, { language: "markdown" });
      bodyHost.appendChild(pre);
      activeOutline = [];
    } else {
      activeOutline = renderMarkdownInto(bodyHost, activeDoc.content, {
        onOpenDoc: (rel) => {
          if (authBlocked) return;
          void openDoc(rel);
        },
      });
    }

    if (showOutline && activeOutline.length > 0) {
      const outlineBox = el("div", "gdoc-outline");
      outlineBox.appendChild(el("h4", "gdoc-subtitle", docsCanvasMessages.outlineHeading));
      const ol = el("ul", "gdoc-outline-list");
      for (const h of activeOutline) {
        const li = el("li", "");
        const jumpBtn = btn(h.title, `gdoc-outline-btn gdoc-outline-l${h.level}`, () => {
          const target = bodyHost.querySelector(`#gdoc-heading-${h.key}`);
          if (target && typeof (target as HTMLElement).scrollIntoView === "function") {
            target.scrollIntoView({ block: "start" });
          }
        });
        li.appendChild(jumpBtn);
        ol.appendChild(li);
      }
      outlineBox.appendChild(ol);
      outlineHost.appendChild(outlineBox);
    }

    parts.push(outlineHost, bodyHost);
    replaceAll(docWrap, ...parts);
  };

  const openDoc = async (rawPath: string) => {
    const safeRel = normalizeRelativePath(rawPath);
    if (!safeRel) {
      statusError = docsCanvasMessages.invalidPath;
      paintAlert();
      return;
    }
    const seq = ++docSeq;
    loadingDoc = true;
    statusError = "";
    paintAlert();
    paintDoc();
    try {
      const preview = await api.readWorkspaceFile(safeRel);
      if (disposed || seq !== docSeq || authBlocked) return;
      selectedPath = safeRel;
      activeDoc = preview;
      loadingDoc = false;
      paintLists();
      paintDoc();
    } catch (err) {
      if (disposed || seq !== docSeq) return;
      if (isAuthRefusal(err)) {
        failClosed(err);
        return;
      }
      loadingDoc = false;
      statusError = errorTextOf(err, docsCanvasMessages.docLoadFailed);
      paintAlert();
      paintDoc();
    }
  };

  const loadIndex = async () => {
    const seq = ++listSeq;
    loadingList = true;
    statusError = "";
    paintAlert();
    paintLists();
    try {
      const [indexRes, skillsRes, recentRes] = await Promise.all([
        api.indexFiles(""),
        api.listSkills(),
        api.listRecentWorkspaces().catch((err) => {
          if (isAuthRefusal(err)) throw err;
          return { cwd: "", recent: [] as RecentWorkspace[] };
        }),
      ]);
      if (disposed || seq !== listSeq || authBlocked) return;
      docs = (indexRes.files ?? []).filter(
        (entry) => entry.kind !== "directory" && isMarkdownPath(entry.path) && Boolean(normalizeRelativePath(entry.path)),
      );
      partialIndex = Boolean(indexRes.partial);
      workspaceCwd = (indexRes.cwd || recentRes.cwd || "").trim();
      skills = Array.isArray(skillsRes.skills) ? [...skillsRes.skills] : [];
      recents = Array.isArray(recentRes.recent) ? [...recentRes.recent] : [];
      loadingList = false;
      paintLists();
      if (!selectedPath && !loadingDoc && docs.length > 0) {
        const first = normalizeRelativePath(docs[0]!.path);
        if (first) void openDoc(first);
      }
    } catch (err) {
      if (disposed || seq !== listSeq) return;
      if (isAuthRefusal(err)) {
        failClosed(err);
        return;
      }
      loadingList = false;
      statusError = errorTextOf(err, docsCanvasMessages.loadFailed);
      paintAlert();
      paintLists();
    }
  };

  paintLists();
  paintDoc();
  void loadIndex();
  const show = (path: string) => void openDoc(path);
  viewers.add(show);
  if (wanted) show(wanted);
  wanted = "";

  return () => {
    disposed = true;
    viewers.delete(show);
    listSeq++;
    docSeq++;
  };
}
