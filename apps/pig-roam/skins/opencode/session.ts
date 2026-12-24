// Session workspace: sticky identity header, grouped timeline (context/read/file-edit accordion/turn diff),
// all tool card variants, composer with docks (permission, question, elicitation), mentions & slash popover,
// model/agent/variant chips, attachments affordances, right side panel & bottom terminal pane.

import { escapeHtml, type ChatMessage, type PiGRoamShell } from "@pig-roam/app/v1/web";
import { highlightCodeBlock, highlightCodeLine, highlightDiffPair } from "./highlight";
import { fileTypeIconSvg, iconSvg } from "./icons";
import type { OpenCodeStore, OpenCodeUIState } from "./state";
type ToolCallItem = NonNullable<ChatMessage["toolCalls"]>[number];

const READ_TOOLS = new Set(["read", "read_file", "cat"]);
const CONTEXT_TOOLS = new Set(["grep", "glob", "list", "ls", "find", "search", "webfetch", "websearch"]);
const FILE_TOOLS = new Set(["edit", "write", "patch", "apply_patch", "write_file", "edit_file"]);

function parseJsonSafe(raw?: string): Record<string, any> | null {
  if (!raw) return null;
  try {
    const v = JSON.parse(raw);
    return v && typeof v === "object" ? v : null;
  } catch {
    return null;
  }
}

function formatToolDuration(startedAt?: string, endedAt?: string): string {
  if (!startedAt || !endedAt) return "";
  const ms = Date.parse(endedAt) - Date.parse(startedAt);
  if (!Number.isFinite(ms) || ms < 0) return "";
  return ms >= 1000 ? `${(ms / 1000).toFixed(1)}s` : `${Math.round(ms)}ms`;
}

function renderMarkdownLite(text: string): string {
  const blocks: string[] = [];
  const withPlaceholders = (text || "").replace(/```([a-zA-Z0-9_-]*)\n([\s\S]*?)```/g, (_m, lang: string, code: string) => {
    const idx = blocks.length;
    const cleanCode = code.replace(/\n$/, "");
    const langBadge = lang ? `<span class="oc-code-lang">${escapeHtml(lang)}</span>` : "";
    blocks.push(
      `<div class="oc-code-block" data-opencode-code-block="1"><div class="oc-code-block-hdr">${langBadge}<button type="button" class="oc-code-copy-btn" data-copy-code="1" aria-label="Copy code">${iconSvg("copy", 13)}</button></div><pre><code>${highlightCodeBlock(cleanCode)}</code></pre></div>`
    );
    return `\x00BLOCK${idx}\x00`;
  });
  const escaped = escapeHtml(withPlaceholders);
  const lines = escaped.split("\n");
  let html = "";
  let inList = false;
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (line.includes("|") && i + 1 < lines.length && /^\s*\|?[\s:-]+\|[\s|:-]*$/.test(lines[i + 1])) {
      if (inList) { html += "</ul>"; inList = false; }
      const splitCells = (row: string) => row.trim().replace(/^\|/, "").replace(/\|$/, "").split("|").map((c) => c.trim());
      const headers = splitCells(line);
      i += 2;
      const bodyRows: string[][] = [];
      while (i < lines.length && lines[i].includes("|") && lines[i].trim() !== "") {
        bodyRows.push(splitCells(lines[i]));
        i++;
      }
      html += `<table class="oc-md-table"><thead><tr>${headers.map((h) => `<th>${inlineMd(h)}</th>`).join("")}</tr></thead><tbody>${bodyRows.map((r) => `<tr>${r.map((c) => `<td>${inlineMd(c)}</td>`).join("")}</tr>`).join("")}</tbody></table>`;
      continue;
    }
    const bullet = line.match(/^\s*[-*]\s+(.*)$/);
    if (bullet) {
      if (!inList) { html += "<ul>"; inList = true; }
      html += `<li>${inlineMd(bullet[1])}</li>`;
    } else {
      if (inList) { html += "</ul>"; inList = false; }
      if (line.trim()) {
        const blockMatch = line.trim().match(/^\x00BLOCK(\d+)\x00$/);
        if (blockMatch) html += blocks[Number(blockMatch[1])];
        else html += `<p>${inlineMd(line)}</p>`;
      }
    }
    i++;
  }
  if (inList) html += "</ul>";
  return html;
}

function inlineMd(s: string): string {
  return s
    .replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>")
    .replace(/`([^`]+)`/g, "<code>$1</code>");
}

function countDiffLines(diffText: string): { add: number; del: number; rows: Array<{ kind: "ctx" | "add" | "del"; ln: string; text: string }> } {
  const rows: Array<{ kind: "ctx" | "add" | "del"; ln: string; text: string }> = [];
  let add = 0;
  let del = 0;
  let n = 1;
  for (const line of (diffText || "").split("\n")) {
    if (line.startsWith("+++") || line.startsWith("---") || line.startsWith("@@")) continue;
    if (line.startsWith("+")) {
      add++;
      rows.push({ kind: "add", ln: String(n++), text: line.slice(1) });
    } else if (line.startsWith("-")) {
      del++;
      rows.push({ kind: "del", ln: String(n), text: line.slice(1) });
    } else if (line.length > 0) {
      rows.push({ kind: "ctx", ln: String(n++), text: line.startsWith(" ") ? line.slice(1) : line });
    }
  }
  return { add, del, rows };
}

function renderFileEditCard(tc: ToolCallItem): HTMLElement {
  const args = parseJsonSafe(tc.input);
  const filePath = String(args?.filePath || args?.path || args?.file_path || args?.file || "file");
  const oldStr = args?.oldString ?? args?.old_string;
  const newStr = args?.newString ?? args?.new_string;
  const diffSource =
    tc.output && (tc.output.includes("\n+") || tc.output.includes("\n-") || tc.output.startsWith("+") || tc.output.startsWith("-"))
      ? tc.output
      : oldStr !== undefined && newStr !== undefined
        ? `${String(oldStr).split("\n").map((l) => `-${l}`).join("\n")}\n${String(newStr).split("\n").map((l) => `+${l}`).join("\n")}`
        : tc.output || "";
  const parsed = countDiffLines(diffSource);
  const addCount = typeof tc.diffStats?.additions === "number" ? tc.diffStats.additions : parsed.add;
  const delCount = typeof tc.diffStats?.deletions === "number" ? tc.diffStats.deletions : parsed.del;
  const card = document.createElement("div");
  card.className = "oc-tool-card";
  card.setAttribute("data-opencode-tool-card", tc.name.toLowerCase());

  const hdr = document.createElement("h3");
  hdr.className = "oc-tool-card-hdr-wrap";
  const hdrBtn = document.createElement("button");
  hdrBtn.type = "button";
  hdrBtn.className = "oc-tool-card-hdr";
  const parts = filePath.split("/");
  const base = parts.pop() || filePath;
  const dir = parts.length ? parts.join("/") + "/" : "";
  const dur = formatToolDuration(tc.startedAt, tc.endedAt);
  hdrBtn.innerHTML = `
    <span class="oc-tool-card-path">
      ${fileTypeIconSvg(filePath, 16)}
      <span>${escapeHtml(dir)}<strong>${escapeHtml(base)}</strong></span>
    </span>
    <span class="oc-diff-stat">
      ${dur ? `<span class="oc-faint-xs">${escapeHtml(dur)}</span>` : ""}
      <span class="oc-diff-add">+${addCount}</span>
      <span class="oc-diff-del">-${delCount}</span>
      ${iconSvg("chevron-grabber-vertical", 14)}
    </span>
  `;
  hdr.appendChild(hdrBtn);

  const body = document.createElement("div");
  body.className = "oc-diff-body";
  body.setAttribute("data-opencode-diff-body", "1");
  const rows = parsed.rows.slice(0, 40);
  for (let ri = 0; ri < rows.length; ri++) {
    const r = rows[ri];
    const next = rows[ri + 1];
    if (r.kind === "del" && next && next.kind === "add") {
      const { oldHtml, newHtml } = highlightDiffPair(r.text, next.text);
      const delRow = document.createElement("div");
      delRow.className = "oc-diff-row";
      delRow.dataset.kind = "del";
      delRow.innerHTML = `<span class="oc-diff-ln">${escapeHtml(r.ln)}</span><span class="oc-diff-code">${oldHtml}</span>`;
      const addRow = document.createElement("div");
      addRow.className = "oc-diff-row";
      addRow.dataset.kind = "add";
      addRow.innerHTML = `<span class="oc-diff-ln">${escapeHtml(next.ln)}</span><span class="oc-diff-code">${newHtml}</span>`;
      body.append(delRow, addRow);
      ri++;
      continue;
    }
    const row = document.createElement("div");
    row.className = "oc-diff-row";
    row.dataset.kind = r.kind;
    row.innerHTML = `<span class="oc-diff-ln">${escapeHtml(r.ln)}</span><span class="oc-diff-code">${highlightCodeLine(r.text)}</span>`;
    body.appendChild(row);
  }
  hdrBtn.onclick = () => {
    body.style.display = body.style.display === "none" ? "" : "none";
  };
  card.appendChild(hdr);
  if (rows.length > 0) card.appendChild(body);
  return card;
}

function renderShellCard(tc: ToolCallItem, store: OpenCodeStore): HTMLElement {
  const args = parseJsonSafe(tc.input);
  const cmd = String(args?.command || args?.cmd || tc.input || "");
  const outText = tc.output || (tc.status === "running" ? "Running..." : "(no output)");
  const wrap = document.createElement("div");
  wrap.setAttribute("data-opencode-tool-card", "shell");

  const label = document.createElement("button");
  label.type = "button";
  label.className = "oc-group-summary";
  const dur = formatToolDuration(tc.startedAt, tc.endedAt);
  label.innerHTML = `<strong>Shell</strong>${dur ? ` <span class="oc-faint-xs">${escapeHtml(dur)}</span>` : ""} ${iconSvg("fill-triangle-down", 12)}`;
  wrap.appendChild(label);

  const card = document.createElement("div");
  card.className = "oc-shell-card";
  card.style.marginTop = "6px";

  const cmdRow = document.createElement("div");
  cmdRow.className = "oc-shell-cmd";
  const cmdCode = document.createElement("code");
  cmdCode.textContent = cmd;
  const copyCmdBtn = document.createElement("button");
  copyCmdBtn.type = "button";
  copyCmdBtn.className = "oc-shell-copy";
  copyCmdBtn.setAttribute("aria-label", "Copy");
  copyCmdBtn.title = "Copy command";
  copyCmdBtn.innerHTML = iconSvg("copy", 14);
  copyCmdBtn.onclick = () => {
    navigator.clipboard?.writeText(cmd).catch(() => {});
    store.toast("Command copied", "success");
  };
  cmdRow.append(cmdCode, copyCmdBtn);

  const outRow = document.createElement("div");
  outRow.className = "oc-shell-out";
  const outCode = document.createElement("code");
  outCode.textContent = outText;
  const copyOutBtn = document.createElement("button");
  copyOutBtn.type = "button";
  copyOutBtn.className = "oc-shell-copy";
  copyOutBtn.setAttribute("aria-label", "Copy output");
  copyOutBtn.title = "Copy output";
  copyOutBtn.innerHTML = iconSvg("copy", 14);
  copyOutBtn.onclick = () => {
    navigator.clipboard?.writeText(outText).catch(() => {});
    store.toast("Output copied", "success");
  };
  outRow.append(outCode, copyOutBtn);

  card.append(cmdRow, outRow);
  label.onclick = () => {
    card.style.display = card.style.display === "none" ? "" : "none";
  };
  wrap.appendChild(card);
  return wrap;
}

function renderGenericToolCard(tc: ToolCallItem): HTMLElement {
  const card = document.createElement("div");
  card.className = "oc-tool-card";
  card.setAttribute("data-opencode-tool-card", tc.name.toLowerCase());
  const isErr = tc.status === "err" || tc.status === "error";
  card.innerHTML = `
    <div class="oc-tool-card-hdr${isErr ? " oc-text-danger" : ""}">
      <span class="oc-tool-card-path">
        ${iconSvg(isErr ? "circle-exclamation" : "terminal", 14)}
        <strong>${escapeHtml(tc.name)}</strong>
        <span>${escapeHtml((tc.input || "").slice(0, 80))}</span>
      </span>
      <span class="oc-faint-xs">${escapeHtml(formatToolDuration(tc.startedAt, tc.endedAt) || tc.status || "done")}</span>
    </div>
  `;
  return card;
}

function renderGroupedToolCalls(calls: ToolCallItem[], store: OpenCodeStore): HTMLElement[] {
  const nodes: HTMLElement[] = [];
  let i = 0;
  while (i < calls.length) {
    const tc = calls[i];
    const name = (tc.name || "").toLowerCase();

    // Group consecutive context-gathering calls (grep/glob/list/webfetch/websearch)
    if (CONTEXT_TOOLS.has(name)) {
      const grp: ToolCallItem[] = [];
      while (i < calls.length && CONTEXT_TOOLS.has((calls[i].name || "").toLowerCase())) {
        grp.push(calls[i++]);
      }
      const counts = new Map<string, number>();
      for (const g of grp) {
        const label = g.name.charAt(0).toUpperCase() + g.name.slice(1);
        counts.set(label, (counts.get(label) || 0) + 1);
      }
      const summary = Array.from(counts.entries())
        .map(([k, n]) => `${n} ${k}`)
        .join(", ");
      const wrap = document.createElement("div");
      wrap.setAttribute("data-opencode-context-group", "1");
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "oc-group-summary";
      btn.innerHTML = `Used <strong>${escapeHtml(summary)}</strong>`;
      const details = document.createElement("div");
      details.style.display = "none";
      details.style.marginTop = "6px";
      details.style.flexDirection = "column";
      details.style.gap = "6px";
      for (const g of grp) details.appendChild(renderGenericToolCard(g));
      btn.onclick = () => {
        details.style.display = details.style.display === "none" ? "flex" : "none";
      };
      wrap.appendChild(btn);
      wrap.appendChild(details);
      nodes.push(wrap);
      continue;
    }

    // Group consecutive read calls
    if (READ_TOOLS.has(name)) {
      const grp: ToolCallItem[] = [];
      while (i < calls.length && READ_TOOLS.has((calls[i].name || "").toLowerCase())) {
        grp.push(calls[i++]);
      }
      const wrap = document.createElement("div");
      wrap.setAttribute("data-opencode-read-group", "1");
      for (const r of grp) {
        const args = parseJsonSafe(r.input);
        const p = String(args?.filePath || args?.path || args?.file_path || r.input || "file");
        const base = p.split("/").pop() || p;
        const range = args?.offset ? ` offset=${args.offset}${args?.limit ? ` limit=${args.limit}` : ""}` : "";
        const line = document.createElement("div");
        line.className = "oc-read-line";
        line.innerHTML = `<strong>Read</strong> <span>${escapeHtml(base)}${escapeHtml(range)}</span>`;
        wrap.appendChild(line);
        if (p.includes("/")) {
          const loaded = document.createElement("div");
          loaded.className = "oc-read-line";
          loaded.innerHTML = `<strong>Loaded</strong> <span>${escapeHtml(p)}</span>`;
          wrap.appendChild(loaded);
        }
      }
      nodes.push(wrap);
      continue;
    }

    // TodoWrite checklist card
    if (name === "todowrite" || name === "todo_write") {
      const args = parseJsonSafe(tc.input);
      const todos = Array.isArray(args?.todos) ? (args.todos as Array<{ content?: string; status?: string }>) : [];
      const card = document.createElement("div");
      card.className = "oc-tool-card";
      card.setAttribute("data-opencode-tool-card", "todowrite");
      const done = todos.filter((t) => t.status === "completed").length;
      const hdr = document.createElement("div");
      hdr.className = "oc-tool-card-hdr";
      hdr.innerHTML = `
        <span class="oc-tool-card-path">
          ${iconSvg("checklist", 14)}
          <strong>Todos</strong>
          <span>${done}/${todos.length} completed</span>
        </span>
        <span class="oc-faint-xs">${escapeHtml(tc.status || "done")}</span>
      `;
      card.appendChild(hdr);
      if (todos.length > 0) {
        const list = document.createElement("div");
        list.className = "oc-todo-list";
        for (const t of todos) {
          const row = document.createElement("div");
          row.className = "oc-todo-row";
          row.dataset.status = t.status || "pending";
          row.innerHTML = `${iconSvg(t.status === "completed" ? "circle-check" : "circle", 13)}<span>${escapeHtml(String(t.content || ""))}</span>`;
          list.appendChild(row);
        }
        card.appendChild(list);
      }
      nodes.push(card);
      i++;
      continue;
    }

    // File edit/write/patch accordion cards
    if (FILE_TOOLS.has(name)) {
      nodes.push(renderFileEditCard(tc));
      i++;
      continue;
    }

    // Shell / bash tool card
    if (name === "bash" || name === "shell" || name === "execute") {
      nodes.push(renderShellCard(tc, store));
      i++;
      continue;
    }

    // Generic / MCP / subagent fallback
    nodes.push(renderGenericToolCard(tc));
    i++;
  }
  return nodes;
}
export async function uploadFilesToComposer(
  shell: PiGRoamShell,
  store: OpenCodeStore,
  files: FileList | File[]
): Promise<void> {
  if (typeof shell.uploadAttachment !== "function") {
    store.toast("Attachments are not supported by this host", "warning");
    return;
  }
  const list = Array.from(files);
  for (const file of list) {
    const upId = `up_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`;
    store.set((p) => ({
      uploads: [...p.uploads, { id: upId, name: file.name, pct: 0, status: "uploading" }],
    }));
    try {
      const res = await shell.uploadAttachment(file, {
        onProgress: (pct) => {
          store.set((p) => ({
            uploads: p.uploads.map((u) => (u.id === upId ? { ...u, pct } : u)),
          }));
        },
      });
      store.set((p) => ({
        composerAttachments: [
          ...p.composerAttachments,
          {
            id: res.id,
            name: res.name || file.name,
            path: res.path,
            mime: res.mime || file.type || "application/octet-stream",
            size: res.size || file.size || 0,
          },
        ],
        uploads: p.uploads.map((u) => (u.id === upId ? { ...u, pct: 100, status: "done" } : u)),
      }));
      setTimeout(() => {
        store.set((p) => ({ uploads: p.uploads.filter((u) => u.id !== upId) }));
      }, 1800);
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      store.set((p) => ({
        uploads: p.uploads.map((u) => (u.id === upId ? { ...u, status: "error", error: msg } : u)),
      }));
      store.toast(`Upload failed: ${msg}`, "danger");
      setTimeout(() => {
        store.set((p) => ({ uploads: p.uploads.filter((u) => u.id !== upId) }));
      }, 4000);
    }
  }
}

export function addFileSelectionToContext(shell: PiGRoamShell, store: OpenCodeStore): boolean {
  const st = shell.getState();
  const selText = (window.getSelection()?.toString() || "").trim();
  const activeFile = st.selectedFile || "";
  const fileText = selText || (st.selectedFileContent ? st.selectedFileContent.split("\n").slice(0, 20).join("\n") : "");
  if (!activeFile || !fileText) return false;
  const id = `ctx_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`;
  store.set((p) => ({
    composerContextSnippets: [
      ...p.composerContextSnippets,
      { id, path: activeFile, startLine: 1, endLine: Math.max(1, fileText.split("\n").length), text: fileText.slice(0, 4000) },
    ],
  }));
  store.toast(`Added ${activeFile} selection to context`, "info");
  return true;
}

export function renderComposer(
  host: HTMLElement,
  shell: PiGRoamShell,
  store: OpenCodeStore,
  onAfterSend?: () => void
): void {
  const st = shell.getState();
  const ui = store.get();
  host.innerHTML = "";

  // Composer docks replace the composer when an interactive permission/question/elicitation request is active
  const pendingList = typeof shell.getPendingRequests === "function" ? shell.getPendingRequests() : st.pendingRequests || [];
  const liveReq = pendingList[0];
  if (liveReq) {
    const card = document.createElement("div");
    card.className = "oc-dock-card";
    const dockKind = liveReq.kind === "approval" ? "permission" : liveReq.kind === "clarify" || liveReq.kind === "question" ? "question" : "elicitation";
    card.setAttribute("data-opencode-dock", dockKind);
    if (dockKind === "permission") {
      card.innerHTML = `
        <div class="oc-dock-hdr">
          <span>${iconSvg("shield", 15)} Permission requested: ${escapeHtml(liveReq.toolName || liveReq.title || "Tool")}</span>
        </div>
        <div class="oc-muted-sm">${escapeHtml(liveReq.prompt || liveReq.toolArgs || liveReq.title || "")}</div>
      `;
      const actions = document.createElement("div");
      actions.className = "oc-dock-actions";
      const reject = document.createElement("button");
      reject.type = "button";
      reject.className = "oc-btn-danger";
      reject.textContent = "Reject";
      reject.onclick = async () => {
        try {
          await shell.respondApproval(liveReq.id, "reject");
          store.toast("Permission rejected", "warning");
        } catch (err) {
          store.toast(err instanceof Error ? err.message : String(err), "danger");
        }
      };
      const once = document.createElement("button");
      once.type = "button";
      once.className = "oc-btn-neutral";
      once.textContent = "Allow once";
      once.onclick = async () => {
        try {
          await shell.respondApproval(liveReq.id, "once");
          store.toast("Allowed once", "success");
        } catch (err) {
          store.toast(err instanceof Error ? err.message : String(err), "danger");
        }
      };
      const always = document.createElement("button");
      always.type = "button";
      always.className = "oc-btn-accent";
      always.textContent = "Always allow";
      always.onclick = async () => {
        try {
          await shell.respondApproval(liveReq.id, "always");
          store.toast("Always allowed", "success");
        } catch (err) {
          store.toast(err instanceof Error ? err.message : String(err), "danger");
        }
      };
      actions.append(reject, once, always);
      card.appendChild(actions);
    } else if (dockKind === "question") {
      card.innerHTML = `
        <div class="oc-dock-hdr"><span>${escapeHtml(liveReq.title || "Question")}</span></div>
        <div class="oc-dock-prompt">${escapeHtml(liveReq.prompt || "")}</div>
      `;
      const opts = liveReq.options || [];
      const selected = opts[0]?.id || "";
      const customInput = document.createElement("input");
      customInput.type = "text";
      customInput.placeholder = "Type a custom answer...";
      customInput.className = "oc-select";
      customInput.style.width = "100%";
      if (opts.length > 0) {
        const optWrap = document.createElement("div");
        optWrap.style.cssText = "display:flex;flex-wrap:wrap;gap:6px;";
        for (const o of opts) {
          const b = document.createElement("button");
          b.type = "button";
          b.className = "oc-btn-neutral";
          b.textContent = o.label;
          b.onclick = async () => {
            try {
              await shell.respondClarify(liveReq.id, o.id);
              store.toast("Answer submitted", "success");
            } catch (err) {
              store.toast(err instanceof Error ? err.message : String(err), "danger");
            }
          };
          optWrap.appendChild(b);
        }
        card.appendChild(optWrap);
      }
      if (liveReq.allowCustom !== false) card.appendChild(customInput);
      const actions = document.createElement("div");
      actions.className = "oc-dock-actions";
      const dismiss = document.createElement("button");
      dismiss.type = "button";
      dismiss.className = "oc-btn-neutral";
      dismiss.textContent = "Dismiss";
      dismiss.onclick = async () => {
        try {
          await shell.cancelRequest(liveReq.id);
        } catch (err) {
          store.toast(err instanceof Error ? err.message : String(err), "danger");
        }
      };
      const submit = document.createElement("button");
      submit.type = "button";
      submit.className = "oc-btn-accent";
      submit.textContent = "Submit";
      submit.onclick = async () => {
        const ans = customInput.value.trim() || selected;
        try {
          await shell.respondClarify(liveReq.id, ans);
          store.toast("Answer submitted", "success");
        } catch (err) {
          store.toast(err instanceof Error ? err.message : String(err), "danger");
        }
      };
      actions.append(dismiss, submit);
      card.appendChild(actions);
    } else {
      card.innerHTML = `
        <div class="oc-dock-hdr"><span>${escapeHtml(liveReq.title || "Input requested")}</span></div>
        <div class="oc-muted-sm">${escapeHtml(liveReq.prompt || "")}</div>
      `;
      const valInput = document.createElement("input");
      valInput.type = "text";
      valInput.className = "oc-select";
      valInput.style.width = "100%";
      valInput.placeholder = "Enter response...";
      card.appendChild(valInput);
      const actions = document.createElement("div");
      actions.className = "oc-dock-actions";
      const dismiss = document.createElement("button");
      dismiss.type = "button";
      dismiss.className = "oc-btn-neutral";
      dismiss.textContent = "Cancel";
      dismiss.onclick = async () => {
        try {
          await shell.cancelRequest(liveReq.id);
        } catch (err) {
          store.toast(err instanceof Error ? err.message : String(err), "danger");
        }
      };
      const submit = document.createElement("button");
      submit.type = "button";
      submit.className = "oc-btn-accent";
      submit.textContent = "Submit";
      submit.onclick = async () => {
        try {
          await shell.respondForm(liveReq.id, { value: valInput.value.trim() });
          store.toast("Form submitted", "success");
        } catch (err) {
          store.toast(err instanceof Error ? err.message : String(err), "danger");
        }
      };
      actions.append(dismiss, submit);
      card.appendChild(actions);
    }
    host.appendChild(card);
    return;
  }

  const box = document.createElement("div");
  box.className = "oc-composer-box";
  box.setAttribute("data-opencode-composer", "1");
  box.dataset.mode = ui.composerMode;

  // Drag-and-drop attachment upload onto composer (upstream packages/app/src/composer/editor/editor.tsx:271-273)
  box.ondragover = (e) => {
    if (e.dataTransfer?.types?.includes("Files")) {
      e.preventDefault();
      if (!store.get().composerDragActive) store.set({ composerDragActive: true });
    }
  };
  box.ondragleave = (e) => {
    if (!box.contains(e.relatedTarget as Node | null) && store.get().composerDragActive) {
      store.set({ composerDragActive: false });
    }
  };
  box.ondrop = (e) => {
    if (e.dataTransfer?.files && e.dataTransfer.files.length > 0) {
      e.preventDefault();
      store.set({ composerDragActive: false });
      void uploadFilesToComposer(shell, store, e.dataTransfer.files);
    }
  };

  // Attachments, quote card, and file line-selection context chips above editor
  // (upstream packages/app/src/composer/editor/editor.tsx:285-305)
  if (
    ui.composerMode === "normal" &&
    (ui.composerAttachments.length > 0 || ui.composerContextSnippets.length > 0 || ui.composerQuote)
  ) {
    const tray = document.createElement("div");
    tray.className = "oc-composer-tray";
    tray.setAttribute("data-opencode-composer-tray", "1");

    if (ui.composerQuote) {
      const qCard = document.createElement("div");
      qCard.className = "oc-quote-card";
      qCard.setAttribute("data-opencode-quote-card", "1");
      const preview = ui.composerQuote.text.length > 140 ? `${ui.composerQuote.text.slice(0, 140)}…` : ui.composerQuote.text;
      qCard.innerHTML = `<span class="oc-quote-bar"></span><span class="oc-quote-text">${escapeHtml(preview)}</span>`;
      const rmQ = document.createElement("button");
      rmQ.type = "button";
      rmQ.className = "oc-chip-remove";
      rmQ.setAttribute("aria-label", "Remove quote");
      rmQ.innerHTML = iconSvg("close", 12);
      rmQ.onclick = () => store.set({ composerQuote: null });
      qCard.appendChild(rmQ);
      tray.appendChild(qCard);
    }

    for (const snip of ui.composerContextSnippets) {
      const chip = document.createElement("span");
      chip.className = "oc-attach-chip";
      chip.setAttribute("data-opencode-context-chip", snip.path);
      const loc = snip.startLine ? `:${snip.startLine}${snip.endLine && snip.endLine !== snip.startLine ? `-${snip.endLine}` : ""}` : "";
      chip.innerHTML = `${iconSvg("file-document", 12)}<span class="oc-truncate">${escapeHtml(snip.path + loc)}</span>`;
      const rm = document.createElement("button");
      rm.type = "button";
      rm.className = "oc-chip-remove";
      rm.setAttribute("aria-label", "Remove context snippet");
      rm.innerHTML = iconSvg("close", 11);
      rm.onclick = () =>
        store.set((p) => ({ composerContextSnippets: p.composerContextSnippets.filter((c) => c.id !== snip.id) }));
      chip.appendChild(rm);
      tray.appendChild(chip);
    }

    for (const att of ui.composerAttachments) {
      const chip = document.createElement("span");
      chip.className = "oc-attach-chip";
      chip.setAttribute("data-opencode-attachment-chip", att.id);
      chip.innerHTML = `${iconSvg("file-document", 12)}<span class="oc-truncate">${escapeHtml(att.name)}</span>`;
      const rm = document.createElement("button");
      rm.type = "button";
      rm.className = "oc-chip-remove";
      rm.setAttribute("aria-label", "Remove attachment");
      rm.innerHTML = iconSvg("close", 11);
      rm.onclick = () =>
        store.set((p) => ({ composerAttachments: p.composerAttachments.filter((a) => a.id !== att.id) }));
      chip.appendChild(rm);
      tray.appendChild(chip);
    }
    box.appendChild(tray);
  }

  // Floating mentions (@) or slash (/) popover
  if (ui.composerPopover) {
    const pop = document.createElement("div");
    pop.className = "oc-composer-popover";
    pop.setAttribute("data-opencode-composer-popover", ui.composerPopover.kind);
    const q = ui.composerPopover.query.toLowerCase();
    const slashItems: Array<{ label: string; detail: string; run: () => void }> = [
      { label: "/model", detail: "Select model", run: () => store.set({ modelDialogOpen: true, modelDialogQuery: "", composerPopover: null, composerText: "" }) },
      {
        label: "/compact",
        detail: "Compact session context",
        run: async () => {
          const id = st.activeDurableId || st.activeSessionId;
          store.set({ composerPopover: null, composerText: "" });
          if (!id || typeof shell.compactSession !== "function") return;
          try {
            await shell.compactSession(id);
            store.toast("Session compacted", "success");
          } catch (err) {
            store.toast(err instanceof Error ? err.message : String(err), "danger");
          }
        },
      },
      {
        label: "/fork",
        detail: "Fork session from current turn",
        run: async () => {
          const id = st.activeDurableId || st.activeSessionId;
          store.set({ composerPopover: null, composerText: "" });
          if (!id || typeof shell.forkSession !== "function") {
            store.toast("No durable session to fork", "warning");
            return;
          }
          try {
            const forked = await shell.forkSession(id);
            if (forked?.id) {
              const title = forked.title || `${st.activeSessionTitle || "Session"} (fork)`;
              store.set((prev) => ({
                tabs: prev.tabs.some((t) => t.id === forked.id) ? prev.tabs : [...prev.tabs, { id: forked.id, kind: "session" as const, title, sessionId: forked.id }],
                activeTabId: forked.id,
                view: "session",
              }));
            }
            store.toast("Session forked", "success");
          } catch (err) {
            store.toast(err instanceof Error ? err.message : String(err), "danger");
          }
        },
      },
      {
        label: "/export",
        detail: "Export session as Markdown",
        run: async () => {
          const id = st.activeDurableId || st.activeSessionId;
          store.set({ composerPopover: null, composerText: "" });
          try {
            const md = id && typeof shell.exportSession === "function"
              ? await shell.exportSession(id, "markdown")
              : (st.messages || []).map((m) => `## ${m.role === "user" ? "User" : "Assistant"}\n\n${m.content || ""}`).join("\n\n---\n\n");
            const blob = new Blob([md], { type: "text/markdown;charset=utf-8" });
            const url = URL.createObjectURL(blob);
            const a = document.createElement("a");
            a.href = url;
            a.download = `${(st.activeSessionTitle || "session").replace(/[^a-zA-Z0-9._-]+/g, "-")}.md`;
            a.click();
            setTimeout(() => URL.revokeObjectURL(url), 1000);
            store.toast("Session exported as Markdown", "success");
          } catch (err) {
            store.toast(err instanceof Error ? err.message : String(err), "danger");
          }
        },
      },
      {
        label: "/connect",
        detail: "Connect provider API key",
        run: () => store.set({ connectDialogOpen: true, composerPopover: null, composerText: "" }),
      },
      {
        label: "/reload",
        detail: "Reload server configuration & plugins",
        run: async () => {
          store.set({ composerPopover: null, composerText: "" });
          if (typeof shell.reloadServer !== "function") return;
          try {
            await shell.reloadServer();
            store.toast("Server configuration reloaded", "success");
          } catch (err) {
            store.toast(err instanceof Error ? err.message : String(err), "danger");
          }
        },
      },
      { label: "/review", detail: "Toggle review side panel", run: () => store.set((p) => ({ sidePanelOpen: !p.sidePanelOpen, composerPopover: null, composerText: "" })) },
      { label: "/settings", detail: "Open settings", run: () => store.set({ view: "settings", composerPopover: null, composerText: "" }) },
    ];
    const items =
      ui.composerPopover.kind === "slash"
        ? slashItems.filter((it) => it.label.includes(q) || it.detail.toLowerCase().includes(q))
        : (st.workspaceFiles || []).slice(0, 20)
            .filter((f) => f.toLowerCase().includes(q))
            .slice(0, 8)
            .map((f) => ({
              label: `@${f}`,
              detail: "file",
              run: () => {
                const next = ui.composerText.replace(/@[^\s]*$/, `@${f} `);
                store.set({ composerText: next, composerPopover: null });
              },
            }));

    for (const it of items) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "oc-popover-item";
      btn.innerHTML = `<span>${escapeHtml(it.label)}</span><span class="oc-faint-xs">${escapeHtml(it.detail)}</span>`;
      btn.onclick = it.run;
      pop.appendChild(btn);
    }
    if (items.length > 0) box.appendChild(pop);
  }

  const textarea = document.createElement("textarea");
  textarea.className = "oc-composer-input";
  textarea.rows = 1;
  textarea.placeholder =
    ui.composerMode === "shell"
      ? "Run shell command... (Esc to exit shell mode)"
      : "Ask anything, / for commands, @ for context...";
  textarea.value = ui.composerText;
  textarea.setAttribute("aria-label", "Message composer");

  // Clipboard file paste upload
  textarea.onpaste = (e) => {
    const files = e.clipboardData?.files;
    if (files && files.length > 0) {
      e.preventDefault();
      void uploadFilesToComposer(shell, store, files);
    }
  };

  const doSubmit = async () => {
    const text = textarea.value.trim();
    if (!text) return;
    const curUi = store.get();
    if (curUi.composerMode === "shell" && typeof shell.runShellCommand === "function") {
      store.set({ composerText: "", composerPopover: null });
      if (onAfterSend) onAfterSend();
      try {
        const res = await shell.runShellCommand(text, { cwd: st.cwd || undefined });
        if (res && typeof res.exitCode === "number" && res.exitCode !== 0) {
          store.toast(`Shell exited with status ${res.exitCode}`, "warning");
        }
      } catch (err) {
        store.toast(err instanceof Error ? err.message : String(err), "danger");
      }
      return;
    }
    if (st.streaming && st.activeRunId && typeof shell.steerRun === "function") {
      try {
        await shell.steerRun(st.activeRunId, text, curUi.followUpBehavior);
        store.set({ composerText: "", composerPopover: null });
        store.toast(curUi.followUpBehavior === "steer" ? "Steering sent" : "Follow-up queued", "info");
      } catch (err) {
        store.toast(err instanceof Error ? err.message : String(err), "danger");
      }
      return;
    }
    const attachments = curUi.composerAttachments.length > 0
      ? curUi.composerAttachments.map((a) => ({ id: a.id, name: a.name, path: a.path, mime: a.mime }))
      : undefined;
    const contextSnippets = curUi.composerContextSnippets.length > 0
      ? curUi.composerContextSnippets.map((s) => ({ path: s.path, startLine: s.startLine, endLine: s.endLine, text: s.text }))
      : undefined;
    const quote = curUi.composerQuote ? { messageId: curUi.composerQuote.messageId, text: curUi.composerQuote.text } : undefined;
    store.set({
      composerText: "",
      composerPopover: null,
      composerAttachments: [],
      composerContextSnippets: [],
      composerQuote: null,
    });
    if (onAfterSend) onAfterSend();
    try {
      await shell.sendPrompt(text, {
        harness: st.activeHarness,
        cwd: st.cwd,
        model: st.activeModel || undefined,
        sessionPath: st.activeSessionPath || undefined,
        durableConversationId: st.activeDurableId || undefined,
        interactive: true,
        attachments,
        contextSnippets,
        quote,
      });
    } catch (err) {
      store.toast(err instanceof Error ? err.message : String(err), "danger");
    }
  };
  textarea.oninput = () => {
    const val = textarea.value;
    let pop: OpenCodeUIState["composerPopover"] = null;
    const slashMatch = val.match(/^\/([^\s]*)$/);
    const mentionMatch = val.match(/@([^\s]*)$/);
    if (slashMatch) pop = { kind: "slash", query: slashMatch[1] };
    else if (mentionMatch) pop = { kind: "mention", query: mentionMatch[1] };
    store.set({ composerText: val, composerPopover: pop });
  };

  textarea.onkeydown = (e) => {
    if (e.key === "Escape") {
      if (ui.composerPopover) {
        e.preventDefault();
        store.set({ composerPopover: null });
        return;
      }
      if (ui.composerMode === "shell") {
        e.preventDefault();
        store.set({ composerMode: "normal" });
        return;
      }
      if (st.streaming) {
        e.preventDefault();
        void shell.stopRun(st.activeRunId || undefined);
      }
      return;
    }
    if (e.key === "!" && textarea.value === "" && ui.composerMode === "normal") {
      e.preventDefault();
      store.set({ composerMode: "shell" });
      return;
    }
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      void doSubmit();
    }
  };

  box.appendChild(textarea);

  // Composer footer: model chip, thinking variant chip (only when shell lists levels), send/stop button
  const footer = document.createElement("div");
  footer.className = "oc-composer-footer";

  const leftChips = document.createElement("div");
  leftChips.className = "oc-composer-chips";

  const models = st.models || [];
  const activeModelObj = models.find((m) => m.id === st.activeModel);
  const modelLabel = activeModelObj
    ? activeModelObj.provider
      ? `${activeModelObj.provider} / ${activeModelObj.model || activeModelObj.id}`
      : activeModelObj.model || activeModelObj.id
    : st.activeModel || "";

  if (models.length > 0 || modelLabel) {
    const modelBtn = document.createElement("button");
    modelBtn.type = "button";
    modelBtn.className = "oc-chip-btn";
    modelBtn.setAttribute("data-opencode-model-chip", "1");
    modelBtn.title = "Choose model (⌘M)";
    modelBtn.innerHTML = `<span>${escapeHtml(modelLabel || models[0].model || models[0].id)}</span>${iconSvg("chevron-down", 12)}`;
    modelBtn.onclick = () => {
      store.set({ modelDialogOpen: true, modelDialogQuery: "" });
    };
    leftChips.appendChild(modelBtn);
  }

  const thinkingLevels = Array.isArray(st.thinkingLevels) ? st.thinkingLevels : [];
  if (thinkingLevels.length > 0 && typeof shell.setThinkingLevel === "function") {
    const curLevel = st.thinkingLevel || thinkingLevels[0];
    const varBtn = document.createElement("button");
    varBtn.type = "button";
    varBtn.className = "oc-chip-btn";
    varBtn.setAttribute("data-opencode-variant-chip", curLevel);
    varBtn.title = "Cycle thinking level (⌘⇧D)";
    varBtn.innerHTML = `<span>${escapeHtml(curLevel)}</span>${iconSvg("chevron-down", 12)}`;
    varBtn.onclick = () => {
      void cycleThinkingLevel(shell, store);
    };
    leftChips.appendChild(varBtn);
  }

  if (typeof shell.uploadAttachment === "function" && ui.composerMode === "normal") {
    const fileInput = document.createElement("input");
    fileInput.type = "file";
    fileInput.multiple = true;
    fileInput.className = "oc-sr-only";
    fileInput.setAttribute("data-opencode-file-input", "1");
    fileInput.onchange = () => {
      if (fileInput.files && fileInput.files.length > 0) {
        void uploadFilesToComposer(shell, store, fileInput.files);
        fileInput.value = "";
      }
    };
    const attachBtn = document.createElement("button");
    attachBtn.type = "button";
    attachBtn.className = "oc-tb-btn";
    attachBtn.setAttribute("data-opencode-attach-btn", "1");
    attachBtn.setAttribute("aria-label", "Attach file");
    attachBtn.title = "Attach file (⌘U)";
    attachBtn.innerHTML = iconSvg("plus", 14);
    attachBtn.onclick = () => fileInput.click();
    leftChips.append(fileInput, attachBtn);
  }
  if (typeof shell.runShellCommand === "function") {
    const shChip = document.createElement("button");
    shChip.type = "button";
    shChip.className = "oc-chip-btn";
    shChip.dataset.active = String(ui.composerMode === "shell");
    shChip.setAttribute("data-opencode-shell-chip", "1");
    shChip.setAttribute("aria-pressed", String(ui.composerMode === "shell"));
    shChip.title = "Toggle shell command mode (⌘⇧X or !)";
    shChip.innerHTML = `${iconSvg("terminal", 12)}<span>Shell</span>`;
    shChip.onclick = () => store.set((p) => ({ composerMode: p.composerMode === "shell" ? "normal" : "shell" }));
    leftChips.appendChild(shChip);
  }

  footer.appendChild(leftChips);

  const sendBtn = document.createElement("button");
  sendBtn.type = "button";
  sendBtn.className = "oc-send-btn";
  sendBtn.dataset.ready = String(st.streaming || ui.composerText.trim().length > 0);
  sendBtn.title = st.streaming ? "Stop (Esc)" : "Send (Enter)";
  sendBtn.innerHTML = st.streaming ? iconSvg("stop", 13) : iconSvg("arrow-up", 15);
  sendBtn.onclick = () => {
    if (st.streaming) void shell.stopRun(st.activeRunId || undefined);
    else void doSubmit();
  };
  footer.appendChild(sendBtn);

  box.appendChild(footer);
  host.appendChild(box);
}

export async function cycleThinkingLevel(shell: PiGRoamShell, store: OpenCodeStore): Promise<void> {
  const st = shell.getState();
  const levels = Array.isArray(st.thinkingLevels) ? st.thinkingLevels : [];
  if (levels.length === 0 || typeof shell.setThinkingLevel !== "function") return;
  const cur = st.thinkingLevel || levels[0];
  const idx = levels.indexOf(cur);
  const next = levels[(idx + 1) % levels.length];
  try {
    await shell.setThinkingLevel(next);
  } catch (err) {
    store.toast(err instanceof Error ? err.message : String(err), "danger");
  }
}

export function renderSessionScreen(
  host: HTMLElement,
  shell: PiGRoamShell,
  store: OpenCodeStore,
  termCtrl?: { isSupported(): boolean; mount(host: HTMLElement, shell: PiGRoamShell, store: OpenCodeStore): void }
): void {
  const st = shell.getState();
  const ui = store.get();
  const cwdName = (st.cwd || "workspace").split(/[\\/]/).filter(Boolean).pop() || "workspace";

  host.innerHTML = "";
  const split = document.createElement("div");
  split.className = "oc-session-split";
  split.setAttribute("data-opencode-session", "1");
  split.dataset.wrapLines = String(ui.wrapLines);

  const mainCol = document.createElement("div");
  mainCol.className = "oc-session-main";

  // Sticky Session Identity Header
  const hdr = document.createElement("header");
  hdr.className = "oc-session-header";
  hdr.setAttribute("data-opencode-session-header", "1");

  const hdrLeft = document.createElement("div");
  hdrLeft.className = "oc-session-header-left";
  const activeTab = ui.tabs.find((t) => t.id === ui.activeTabId);
  const sessionTitle = st.activeSessionTitle || activeTab?.title || "New Session";
  const loadingBadge = st.loadingSession
    ? `<span class="oc-session-loading-pill" data-opencode-session-loading="1">Loading…</span>`
    : "";
  hdrLeft.innerHTML = `
    <span class="oc-avatar oc-avatar-sm">${escapeHtml(cwdName.slice(0, 1).toUpperCase())}</span>
    <span class="oc-session-crumb-proj">${escapeHtml(cwdName)}</span>
    <span class="oc-session-crumb-sep">/</span>
    <h1 class="oc-session-title">${escapeHtml(sessionTitle)}</h1>
    ${loadingBadge}
  `;
  if (st.parentSessionId) {
    if (typeof shell.selectDurableConversation === "function") {
      const parentBtn = document.createElement("button");
      parentBtn.type = "button";
      parentBtn.className = "oc-session-fork-btn";
      parentBtn.setAttribute("data-opencode-fork-badge", "1");
      parentBtn.title = `Open parent session (${st.parentSessionId})`;
      parentBtn.innerHTML = `${iconSvg("fork", 11)}<span>Forked</span>`;
      parentBtn.onclick = () => {
        void shell.selectDurableConversation(st.parentSessionId!);
      };
      hdrLeft.appendChild(parentBtn);
    } else {
      const parentSpan = document.createElement("span");
      parentSpan.className = "oc-session-fork-pill";
      parentSpan.setAttribute("data-opencode-fork-badge", "1");
      parentSpan.textContent = "Forked";
      hdrLeft.appendChild(parentSpan);
    }
  }
  const hdrRight = document.createElement("div");
  hdrRight.className = "oc-session-header-right";
  const convId = st.activeDurableId || st.activeSessionId;
  if (convId && typeof shell.forkSession === "function") {
    const forkBtn = document.createElement("button");
    forkBtn.type = "button";
    forkBtn.className = "oc-tb-btn";
    forkBtn.setAttribute("data-opencode-header-fork", "1");
    forkBtn.setAttribute("aria-label", "Fork session");
    forkBtn.title = "Fork session";
    forkBtn.innerHTML = iconSvg("fork", 15);
    forkBtn.onclick = async () => {
      try {
        const forked = await shell.forkSession(convId);
        if (forked?.id) {
          const title = forked.title || `${sessionTitle} (fork)`;
          store.set((prev) => ({
            tabs: prev.tabs.some((t) => t.id === forked.id)
              ? prev.tabs
              : [...prev.tabs, { id: forked.id, kind: "session" as const, title, sessionId: forked.id }],
            activeTabId: forked.id,
            view: "session",
          }));
        }
        store.toast("Session forked", "success");
      } catch (err) {
        store.toast(err instanceof Error ? err.message : String(err), "danger");
      }
    };
    hdrRight.appendChild(forkBtn);
  }
  if (convId && typeof shell.exportSession === "function") {
    const expBtn = document.createElement("button");
    expBtn.type = "button";
    expBtn.className = "oc-tb-btn";
    expBtn.setAttribute("data-opencode-header-export", "1");
    expBtn.setAttribute("aria-label", "Export session");
    expBtn.title = "Export session as Markdown";
    expBtn.innerHTML = iconSvg("arrow-up-right", 15);
    expBtn.onclick = async () => {
      try {
        const md = await shell.exportSession(convId, "markdown");
        const blob = new Blob([md], { type: "text/markdown;charset=utf-8" });
        const url = URL.createObjectURL(blob);
        const a = document.createElement("a");
        a.href = url;
        a.download = `${sessionTitle.replace(/[^a-zA-Z0-9._-]+/g, "-")}.md`;
        a.click();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
        store.toast("Session exported as Markdown", "success");
      } catch (err) {
        store.toast(err instanceof Error ? err.message : String(err), "danger");
      }
    };
    hdrRight.appendChild(expBtn);
  }
  const reviewBtn = document.createElement("button");
  reviewBtn.type = "button";
  reviewBtn.className = "oc-tb-btn";
  reviewBtn.dataset.active = String(ui.sidePanelOpen);
  reviewBtn.title = "Toggle review side panel (⌘⇧R)";
  reviewBtn.innerHTML = iconSvg("layout-right", 16);
  reviewBtn.onclick = () => store.set((p) => ({ sidePanelOpen: !p.sidePanelOpen }));
  hdrRight.appendChild(reviewBtn);
  if (ui.terminalSupported && termCtrl?.isSupported()) {
    const termBtn = document.createElement("button");
    termBtn.type = "button";
    termBtn.className = "oc-tb-btn";
    termBtn.dataset.active = String(ui.bottomPanelOpen);
    termBtn.setAttribute("aria-label", "Toggle terminal");
    termBtn.title = "Toggle terminal (⌘J)";
    termBtn.innerHTML = iconSvg("layout-bottom", 16);
    termBtn.onclick = () => store.set((p) => ({ bottomPanelOpen: !p.bottomPanelOpen }));
    hdrRight.appendChild(termBtn);
  }

  hdr.append(hdrLeft, hdrRight);

  // Mobile 3-tab view switcher (upstream packages/app/src/runtime/plugin/mobile.tsx:83-126)
  const mobileNav = document.createElement("div");
  mobileNav.className = "oc-mobile-view-nav";
  mobileNav.setAttribute("role", "tablist");
  mobileNav.setAttribute("aria-label", "Select session view");
  mobileNav.setAttribute("data-slot", "session-mobile-view-navigation");
  const mobileTabs: Array<{ id: "session" | "changes" | "more"; label: string }> = [
    { id: "session", label: "Session" },
    { id: "changes", label: "Changes" },
    { id: "more", label: "More..." },
  ];
  for (const mt of mobileTabs) {
    const tbtn = document.createElement("button");
    tbtn.type = "button";
    tbtn.className = "oc-mobile-view-tab";
    tbtn.setAttribute("role", "tab");
    const active = ui.mobileSessionTab === mt.id;
    tbtn.setAttribute("aria-selected", String(active));
    tbtn.dataset.active = String(active);
    tbtn.textContent = mt.label;
    tbtn.onclick = () => {
      if (mt.id === "session") {
        store.set({ mobileSessionTab: "session", sidePanelOpen: false });
      } else if (mt.id === "changes") {
        store.set({ mobileSessionTab: "changes", sidePanelOpen: true, sidePanelTab: "review" });
      } else {
        store.set({ mobileSessionTab: "more", sidePanelOpen: true, sidePanelTab: "files" });
      }
    };
    mobileNav.appendChild(tbtn);
  }

  mainCol.appendChild(mobileNav);
  mainCol.appendChild(hdr);
  // Optional in-session timeline search bar (⌘F)
  if (ui.timelineSearchOpen) {
    const sBar = document.createElement("div");
    sBar.style.cssText =
      "display:flex;align-items:center;gap:8px;padding:6px 16px;border-bottom:1px solid var(--v2-border-border-muted);background:var(--v2-background-bg-layer-01);";
    sBar.innerHTML = iconSvg("magnifying-glass", 14);
    const inp = document.createElement("input");
    inp.type = "text";
    inp.value = ui.timelineSearchQuery;
    inp.placeholder = "Find in session...";
    inp.style.cssText = "flex:1;border:0;outline:none;background:transparent;color:var(--v2-text-text-base);font:inherit;";
    inp.oninput = () => store.set({ timelineSearchQuery: inp.value });
    const close = document.createElement("button");
    close.type = "button";
    close.className = "oc-tb-btn";
    close.innerHTML = iconSvg("close", 14);
    close.onclick = () => store.set({ timelineSearchOpen: false, timelineSearchQuery: "" });
    sBar.append(inp, close);
    mainCol.appendChild(sBar);
  }

  // Timeline scroll area
  const scroll = document.createElement("div");
  scroll.className = "oc-timeline-scroll";
  scroll.setAttribute("data-opencode-timeline", "1");

  const timeline = document.createElement("div");
  timeline.className = "oc-timeline";

  const messages = st.messages || [];
  const searchFilter = ui.timelineSearchQuery.trim().toLowerCase();

  for (const msg of messages) {
    if (searchFilter && !(msg.content || "").toLowerCase().includes(searchFilter)) continue;

    if (msg.kind === "shell") {
      const shCard = document.createElement("div");
      shCard.className = "oc-shell-card";
      shCard.setAttribute("data-opencode-msg", "shell");
      const lines = (msg.content || "").split("\n");
      const cmdLine = (lines[0] || "").replace(/^\$\s*/, "");
      const outBody = lines.slice(1).join("\n");
      shCard.innerHTML = `<div class="oc-shell-hdr"><span class="oc-shell-prompt">$</span><span class="oc-shell-cmd">${escapeHtml(cmdLine)}</span></div>${outBody ? `<pre class="oc-shell-out">${escapeHtml(outBody)}</pre>` : ""}`;
      const copySh = document.createElement("button");
      copySh.type = "button";
      copySh.className = "oc-tb-btn";
      copySh.setAttribute("aria-label", "Copy shell output");
      copySh.title = "Copy shell output";
      copySh.innerHTML = iconSvg("copy", 13);
      copySh.onclick = () => {
        navigator.clipboard?.writeText(msg.content || "").catch(() => {});
        store.toast("Shell output copied", "success");
      };
      shCard.querySelector(".oc-shell-hdr")?.appendChild(copySh);
      timeline.appendChild(shCard);
      continue;
    }
    if (msg.role === "user") {
      const wrap = document.createElement("div");
      wrap.className = "oc-msg-user-wrap";
      wrap.setAttribute("data-opencode-msg", "user");
      const bubble = document.createElement("div");
      bubble.className = "oc-msg-user-bubble";
      const span = document.createElement("span");
      span.textContent = msg.content || "";
      const more = document.createElement("button");
      more.type = "button";
      more.className = "oc-msg-more";
      more.setAttribute("aria-label", "More actions");
      more.title = "Copy or revert to this turn";
      more.innerHTML = iconSvg("dot-grid", 14);
      more.onclick = async () => {
        const convId = st.activeDurableId || st.activeSessionId;
        if (convId && msg.entryId && typeof shell.revertTurn === "function") {
          try {
            await shell.revertTurn(convId, msg.entryId);
            store.toast("Reverted to turn", "info");
          } catch (err) {
            store.toast(err instanceof Error ? err.message : String(err), "danger");
          }
        } else {
          navigator.clipboard?.writeText(msg.content || "").catch(() => {});
          store.toast("Message copied", "success");
        }
      };
      bubble.append(span, more);
      wrap.appendChild(bubble);

      const activeM = (st.models || []).find((m) => m.id === st.activeModel);
      const mLabel = activeM?.model || activeM?.id || st.activeModel || "";
      const tLevel = Array.isArray(st.thinkingLevels) && st.thinkingLevels.length > 0 && st.thinkingLevel ? st.thinkingLevel : "";
      if (mLabel || tLevel) {
        const meta = document.createElement("div");
        meta.className = "oc-msg-user-meta";
        meta.innerHTML = `${mLabel ? `<span>${escapeHtml(mLabel)}</span>` : ""}${tLevel ? `<span>${escapeHtml(tLevel)}</span>` : ""}`;
        wrap.appendChild(meta);
      }
      timeline.appendChild(wrap);
      continue;
    }
    if (msg.role === "system" || msg.kind === "notice" || msg.kind === "compaction" || msg.kind === "error" || msg.kind === "retry") {
      const notice = document.createElement("div");
      notice.setAttribute("data-opencode-msg", msg.kind || "notice");
      const isErr = msg.kind === "error";
      const isRetry = msg.kind === "retry";
      notice.style.cssText = isErr
        ? "font-size:12.5px;color:var(--v2-state-fg-danger);background:var(--v2-state-bg-danger);border:1px solid var(--v2-state-border-danger);border-radius:8px;padding:8px 12px;"
        : isRetry
          ? "font-size:12.5px;color:var(--v2-state-fg-warning);background:var(--v2-state-bg-warning);border:1px solid var(--v2-state-border-warning);border-radius:8px;padding:8px 12px;"
          : "font-size:12px;color:var(--v2-text-text-faint);padding:4px 0;border-top:1px solid var(--v2-border-border-muted);";
      notice.textContent =
        isRetry && msg.retry
          ? `Retrying (attempt ${msg.retry.attempt})${msg.retry.message ? `: ${msg.retry.message}` : ""}`
          : msg.content || "";
      timeline.appendChild(notice);
      continue;
    }
    // Assistant message: optional thinking block, grouped tool calls, markdown body, copy action
    const asst = document.createElement("div");
    asst.className = "oc-msg-assistant";
    asst.setAttribute("data-opencode-msg", "assistant");

    const hasTools = Boolean(msg.toolCalls && msg.toolCalls.length > 0);
    const isCompletedTurn = !st.streaming && Boolean(msg.content && msg.content.trim());

    if (hasTools && isCompletedTurn) {
      const calls = msg.toolCalls || [];
      const visibleCalls = calls.filter((c) => (c.name || "").toLowerCase() !== "todowrite" && (c.name || "").toLowerCase() !== "todo_write");
      const uniqueLabels: string[] = [];
      for (const c of visibleCalls) {
        const raw = (c.name || "tool").toLowerCase();
        const lbl = raw === "bash" || raw === "shell" ? raw : raw.charAt(0).toUpperCase() + raw.slice(1);
        if (!uniqueLabels.includes(lbl)) uniqueLabels.push(lbl);
      }
      const grpWrap = document.createElement("div");
      grpWrap.setAttribute("data-opencode-turn-steps", "1");
      const summaryBtn = document.createElement("button");
      summaryBtn.type = "button";
      summaryBtn.className = "oc-group-summary";
      summaryBtn.innerHTML = `<span class="oc-group-verb">Used</span> <strong>${visibleCalls.length || calls.length} ${escapeHtml(uniqueLabels.join(", "))}</strong>`;
      const detailsBox = document.createElement("div");
      detailsBox.className = "oc-turn-steps-body";
      detailsBox.hidden = true;
      if (msg.thinking && msg.thinking.trim()) {
        const tBody = document.createElement("div");
        tBody.className = "oc-thought-body";
        tBody.textContent = msg.thinking;
        detailsBox.appendChild(tBody);
      }
      for (const node of renderGroupedToolCalls(calls, store)) {
        detailsBox.appendChild(node);
      }
      summaryBtn.onclick = () => {
        detailsBox.hidden = !detailsBox.hidden;
      };
      grpWrap.append(summaryBtn, detailsBox);
      asst.appendChild(grpWrap);
    } else {
      if (msg.thinking && msg.thinking.trim()) {
        const tWrap = document.createElement("div");
        tWrap.setAttribute("data-opencode-thought", "1");
        const tBtn = document.createElement("button");
        tBtn.type = "button";
        tBtn.className = "oc-group-summary";
        tBtn.innerHTML = `<strong>Thinking</strong> ${iconSvg("chevron-down", 12)}`;
        const tBody = document.createElement("div");
        tBody.className = "oc-thought-body";
        tBody.hidden = true;
        tBody.textContent = msg.thinking;
        tBtn.onclick = () => {
          tBody.hidden = !tBody.hidden;
        };
        tWrap.append(tBtn, tBody);
        asst.appendChild(tWrap);
      }
      if (hasTools) {
        for (const node of renderGroupedToolCalls(msg.toolCalls || [], store)) {
          asst.appendChild(node);
        }
      }
    }
    if (msg.content && msg.content.trim()) {
      const md = document.createElement("div");
      md.innerHTML = renderMarkdownLite(msg.content);
      md.addEventListener("click", (e) => {
        const target = (e.target as HTMLElement | null)?.closest("[data-copy-code]");
        if (!target) return;
        const codeEl = target.closest("[data-opencode-code-block]")?.querySelector("code");
        if (codeEl?.textContent) {
          navigator.clipboard?.writeText(codeEl.textContent).catch(() => {});
          store.toast("Code copied", "success");
        }
      });
      asst.appendChild(md);
      const actions = document.createElement("div");
      actions.className = "oc-msg-actions";
      const copyBtn = document.createElement("button");
      copyBtn.type = "button";
      copyBtn.className = "oc-tb-btn";
      copyBtn.title = "Copy response";
      copyBtn.innerHTML = iconSvg("copy", 14);
      copyBtn.onclick = () => {
        navigator.clipboard?.writeText(msg.content || "").catch(() => {});
        store.toast("Response copied", "success");
      };
      actions.appendChild(copyBtn);
      const quoteBtn = document.createElement("button");
      quoteBtn.type = "button";
      quoteBtn.className = "oc-tb-btn";
      quoteBtn.setAttribute("aria-label", "Quote to composer");
      quoteBtn.title = "Quote selection (or response) into composer";
      quoteBtn.innerHTML = iconSvg("speech-bubble", 14);
      quoteBtn.onclick = () => {
        const sel = (window.getSelection()?.toString() || "").trim();
        const snippet = sel || (msg.content || "").split("\n").slice(0, 4).join("\n").trim();
        if (!snippet) return;
        store.set({ composerQuote: { messageId: msg.id || msg.entryId, text: snippet } });
        store.toast("Quoted into composer", "info");
      };
      actions.appendChild(quoteBtn);
      const usageParts: string[] = [];
      if (msg.tokens && (msg.tokens.input || msg.tokens.output)) {
        usageParts.push(`${msg.tokens.input || 0} in / ${msg.tokens.output || 0} out`);
      }
      if (typeof msg.cost === "number" && msg.cost > 0) {
        usageParts.push(`$${msg.cost.toFixed(4)}`);
      }
      if (typeof msg.durationMs === "number" && msg.durationMs > 0) {
        usageParts.push(msg.durationMs >= 1000 ? `${(msg.durationMs / 1000).toFixed(1)}s` : `${Math.round(msg.durationMs)}ms`);
      }
      if (usageParts.length > 0) {
        const usage = document.createElement("span");
        usage.setAttribute("data-opencode-msg-usage", "1");
        usage.style.cssText = "font-size:11.5px;color:var(--v2-text-text-faint);font-variant-numeric:tabular-nums;";
        usage.textContent = usageParts.join(" · ");
        actions.appendChild(usage);
      }
      asst.appendChild(actions);
    }
    timeline.appendChild(asst);
  }

  // Turn diff summary at end of timeline when gitDiff is non-empty
  if (st.gitDiff && st.gitDiff.trim() && messages.length > 0) {
    const fileHeaders = st.gitDiff
      .split("\n")
      .filter((l) => l.startsWith("diff --git "))
      .map((l) => {
        const segs = l.trim().split(/\s+/);
        const rhs = segs[segs.length - 1] || l;
        return rhs.replace(/^[a-z]\//, "");
      });
    if (fileHeaders.length > 0) {
      const td = document.createElement("div");
      td.className = "oc-turn-diff";
      td.setAttribute("data-opencode-turn-diff", "1");
      td.innerHTML = `<div class="oc-turn-diff-hdr">Changed files (${fileHeaders.length})</div>`;
      for (const f of fileHeaders.slice(0, 5)) {
        const row = document.createElement("div");
        row.className = "oc-turn-diff-row";
        row.innerHTML = `<span>${escapeHtml(f)}</span><span class="oc-accent-sm">Review</span>`;
        row.onclick = () => store.set({ sidePanelOpen: true, sidePanelTab: "review" });
        td.appendChild(row);
      }
      timeline.appendChild(td);
    }
  }

  scroll.appendChild(timeline);
  mainCol.appendChild(scroll);

  // Composer region
  const compRegion = document.createElement("div");
  compRegion.className = "oc-composer-region";
  renderComposer(compRegion, shell, store);
  mainCol.appendChild(compRegion);
  if (ui.bottomPanelOpen && ui.terminalSupported && termCtrl?.isSupported()) {
    const termHost = document.createElement("div");
    termCtrl.mount(termHost, shell, store);
    mainCol.appendChild(termHost);
  }

  split.appendChild(mainCol);

  // Optional right side panel (Review, Files, Context, Details — default closed)
  if (ui.sidePanelOpen) {
    const side = document.createElement("aside");
    side.className = "oc-side-region";
    side.setAttribute("data-opencode-side-panel", ui.sidePanelTab);

    const tabs = document.createElement("div");
    tabs.className = "oc-side-tabs";
    for (const t of ["review", "files", "context", "details"] as const) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "oc-tb-btn";
      btn.dataset.active = String(ui.sidePanelTab === t);
      btn.textContent = t.charAt(0).toUpperCase() + t.slice(1);
      btn.onclick = () => store.set({ sidePanelTab: t });
      tabs.appendChild(btn);
    }
    side.appendChild(tabs);

    const content = document.createElement("div");
    content.style.cssText = "flex:1;min-height:0;overflow-y:auto;padding:12px;";
    if (ui.sidePanelTab === "review") {
      const gitBar = document.createElement("div");
      gitBar.setAttribute("data-opencode-review-git-bar", "1");
      gitBar.style.cssText = "display:flex;gap:6px;flex-wrap:wrap;margin-bottom:10px;";
      const mkGitBtn = (label: string, fn: () => Promise<unknown>) => {
        const b = document.createElement("button");
        b.type = "button";
        b.className = "oc-btn-neutral";
        b.textContent = label;
        b.onclick = async () => {
          try {
            await fn();
            store.toast(`Git: ${label}`, "success");
          } catch (err) {
            store.toast(err instanceof Error ? err.message : String(err), "danger");
          }
        };
        return b;
      };
      if (typeof shell.gitStage === "function") gitBar.appendChild(mkGitBtn("Stage all", () => shell.gitStage(".")));
      if (typeof shell.gitUnstage === "function") gitBar.appendChild(mkGitBtn("Unstage all", () => shell.gitUnstage(".")));
      if (typeof shell.gitDiscard === "function") gitBar.appendChild(mkGitBtn("Discard", () => shell.gitDiscard(".")));
      if (typeof shell.gitCommit === "function") {
        gitBar.appendChild(
          mkGitBtn("Commit", () => {
            const m = window.prompt("Commit message:");
            if (!m) return Promise.resolve();
            return shell.gitCommit(m, { stageAll: true });
          })
        );
      }
      content.appendChild(gitBar);
      const diffWrap = document.createElement("div");
      diffWrap.innerHTML = st.gitDiff
        ? `<pre class="oc-side-diff-pre">${escapeHtml(st.gitDiff)}</pre>`
        : `<div class="oc-faint-sm">No uncommitted changes.</div>`;
      content.appendChild(diffWrap);
    } else if (ui.sidePanelTab === "files") {
      const fileActions = document.createElement("div");
      fileActions.className = "oc-side-file-actions";
      if (typeof shell.createFile === "function") {
        const newBtn = document.createElement("button");
        newBtn.type = "button";
        newBtn.className = "oc-btn-neutral";
        newBtn.textContent = "New file";
        newBtn.onclick = async () => {
          const p = window.prompt("New file relative path:");
          if (!p) return;
          try {
            await shell.createFile(p.trim(), "");
            store.toast(`Created ${p.trim()}`, "success");
          } catch (err) {
            store.toast(err instanceof Error ? err.message : String(err), "danger");
          }
        };
        fileActions.appendChild(newBtn);
      }
      if (st.selectedFile) {
        const addCtxBtn = document.createElement("button");
        addCtxBtn.type = "button";
        addCtxBtn.className = "oc-btn-neutral";
        addCtxBtn.setAttribute("data-opencode-add-context", "1");
        addCtxBtn.textContent = "Add to context (⌘⇧L)";
        addCtxBtn.onclick = () => {
          addFileSelectionToContext(shell, store);
        };
        fileActions.appendChild(addCtxBtn);
      }
      if (fileActions.childNodes.length > 0) content.appendChild(fileActions);
      for (const f of (st.workspaceFiles || []).slice(0, 80)) {
        const rowWrap = document.createElement("div");
        rowWrap.className = "oc-side-file-row";
        const row = document.createElement("button");
        row.type = "button";
        row.className = "oc-sidebar-action";
        row.innerHTML = `${iconSvg("file-document", 14)}<span class="oc-truncate">${escapeHtml(f)}</span>`;
        row.onclick = () => void shell.selectFile(f);
        rowWrap.appendChild(row);
        if (typeof shell.renameFile === "function") {
          const ren = document.createElement("button");
          ren.type = "button";
          ren.className = "oc-tb-btn";
          ren.title = "Rename file";
          ren.textContent = "Ren";
          ren.onclick = async () => {
            const next = window.prompt("Rename file to:", f);
            if (!next || next.trim() === f) return;
            try {
              await shell.renameFile(f, next.trim());
              store.toast(`Renamed to ${next.trim()}`, "success");
            } catch (err) {
              store.toast(err instanceof Error ? err.message : String(err), "danger");
            }
          };
          rowWrap.appendChild(ren);
        }
        if (typeof shell.deleteFile === "function") {
          const del = document.createElement("button");
          del.type = "button";
          del.className = "oc-tb-btn";
          del.title = "Delete file";
          del.innerHTML = iconSvg("close", 12);
          del.onclick = async () => {
            try {
              await shell.deleteFile(f);
              store.toast(`Deleted ${f}`, "info");
            } catch (err) {
              store.toast(err instanceof Error ? err.message : String(err), "danger");
            }
          };
          rowWrap.appendChild(del);
        }
        content.appendChild(rowWrap);
      }
      if (st.selectedFile && st.selectedFileContent !== null && st.selectedFileContent !== undefined) {
        const prev = document.createElement("pre");
        prev.className = "oc-side-diff-pre";
        prev.setAttribute("data-opencode-file-preview", st.selectedFile);
        prev.textContent = st.selectedFileContent.slice(0, 8000);
        content.appendChild(prev);
      }
    } else if (ui.sidePanelTab === "context") {
      const activeM = (st.models || []).find((m) => m.id === st.activeModel);
      const lines = [
        `Messages: ${messages.length}`,
        st.activeModel ? `Model: ${escapeHtml(st.activeModel)}` : "",
        typeof activeM?.contextWindow === "number" && activeM.contextWindow > 0 ? `Context window: ${activeM.contextWindow.toLocaleString()} tokens` : "",
        st.contextUsage ? `Context used: ${st.contextUsage.used.toLocaleString()} / ${st.contextUsage.window.toLocaleString()}` : "",
        `Harness: ${escapeHtml(st.activeHarness)}`,
      ].filter(Boolean);
      content.innerHTML = `<div class="oc-muted-sm">${lines.join("<br/>")}</div>`;
    } else {
      const tok = st.sessionTokens;
      const metaLines: string[] = [
        `Session ID: ${escapeHtml(st.activeSessionId || "draft")}`,
        `Working dir: ${escapeHtml(st.cwd)}`,
      ];
      if (st.sessionStartedAt) {
        metaLines.push(`Started: ${escapeHtml(st.sessionStartedAt)}`);
      }
      if (st.parentSessionId) {
        metaLines.push(`Forked from: ${escapeHtml(st.parentSessionId)}`);
      }
      const tokLines: string[] = [];
      if (tok && (tok.input || tok.output || tok.cacheRead || tok.cacheWrite)) {
        tokLines.push(
          `<div class="oc-details-tokens" data-opencode-session-tokens="1">Session tokens: ${(tok.input || 0).toLocaleString()} in · ${(tok.output || 0).toLocaleString()} out${tok.cacheRead ? ` · ${tok.cacheRead.toLocaleString()} cache read` : ""}</div>`
        );
      }
      content.innerHTML = `<div class="oc-muted-sm">${metaLines.join("<br/>")}</div>${tokLines.join("")}`;
    }
    side.appendChild(content);
    split.appendChild(side);
  }

  host.appendChild(split);
}
