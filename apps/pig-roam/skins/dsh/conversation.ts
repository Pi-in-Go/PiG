// Conversation center panel:
//   - Every displayed number comes from real PiG Roam shell data (zero invented estimates, speeds, durations, or context caps).
//   - Every rendered control performs a real shell action or persists a real preference affecting rendering.

import {
  escapeHtml,
  type PendingRequest,
  type PiGRoamShell,
  type ShellState,
  type ToolCallItem,
} from "@pig-roam/app/v1/web";
import { svgIcon } from "./icons";
import type { DshStore } from "./state";

function basenameOf(path: string): string {
  const clean = (path || "").replace(/[\\/]+$/, "");
  if (!clean) return "Workspace";
  const parts = clean.split(/[\\/]/);
  return parts[parts.length - 1] || clean;
}

function formatClock(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });
}

function maskSecrets(text: string): string {
  return text.replace(/\b(sk-[a-zA-Z0-9]{10,}|ghp_[a-zA-Z0-9]{16,})\b/g, (m) => `${m.slice(0, 5)}••••••`);
}

function formatTokenShort(n: number): string {
  if (n >= 1000) return `${(n / 1000).toFixed(1)}K`;
  return String(n);
}


function renderMarkdownLite(md: string, msgId: string, store: DshStore): string {
  const ui = store.get();
  const parts: string[] = [];
  const fenceRe = /```([a-zA-Z0-9_-]*)\n([\s\S]*?)```/g;
  let lastIdx = 0;
  let blockIdx = 0;
  let match: RegExpExecArray | null;

  const formatInline = (chunk: string): string => {
    const escaped = escapeHtml(chunk);
    return escaped
      .replace(/`([^`]+)`/g, `<code class="dsh-inline-code">$1</code>`)
      .replace(/\*\*([^*]+)\*\*/g, `<strong>$1</strong>`);
  };

  const renderBlocks = (chunk: string): string => {
    const lines = chunk.split("\n");
    const out: string[] = [];
    let i = 0;
    while (i < lines.length) {
      const line = lines[i];
      if (!line.trim()) {
        i++;
        continue;
      }
      // Markdown table: header | row + separator |---| row
      if (
        line.includes("|") &&
        i + 1 < lines.length &&
        /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)+\|?\s*$/.test(lines[i + 1])
      ) {
        const parseCells = (r: string) =>
          r.trim().replace(/^\|/, "").replace(/\|$/, "").split("|").map((c) => c.trim());
        const headers = parseCells(line);
        i += 2;
        const bodyRows: string[][] = [];
        while (i < lines.length && lines[i].includes("|") && lines[i].trim()) {
          bodyRows.push(parseCells(lines[i]));
          i++;
        }
        out.push(
          `<div class="dsh-md-table-wrap"><table class="dsh-md-table"><thead><tr>` +
            headers.map((h) => `<th>${formatInline(h)}</th>`).join("") +
            `</tr></thead><tbody>` +
            bodyRows
              .map((r) => `<tr>${r.map((c) => `<td>${formatInline(c)}</td>`).join("")}</tr>`)
              .join("") +
            `</tbody></table></div>`
        );
        continue;
      }
      // Unordered list
      if (/^\s*[-*]\s+/.test(line)) {
        const items: string[] = [];
        while (i < lines.length && /^\s*[-*]\s+/.test(lines[i])) {
          items.push(lines[i].replace(/^\s*[-*]\s+/, ""));
          i++;
        }
        out.push(`<ul class="dsh-md-list">${items.map((it) => `<li>${formatInline(it)}</li>`).join("")}</ul>`);
        continue;
      }
      // Ordered list
      if (/^\s*\d+\.\s+/.test(line)) {
        const items: string[] = [];
        while (i < lines.length && /^\s*\d+\.\s+/.test(lines[i])) {
          items.push(lines[i].replace(/^\s*\d+\.\s+/, ""));
          i++;
        }
        out.push(`<ol class="dsh-md-list">${items.map((it) => `<li>${formatInline(it)}</li>`).join("")}</ol>`);
        continue;
      }
      // Heading
      const hMatch = /^(#{1,3})\s+(.+)$/.exec(line);
      if (hMatch) {
        const lvl = hMatch[1].length + 2;
        out.push(`<h${lvl} class="dsh-md-heading">${formatInline(hMatch[2])}</h${lvl}>`);
        i++;
        continue;
      }
      // Paragraph
      const pLines: string[] = [];
      while (
        i < lines.length &&
        lines[i].trim() &&
        !/^\s*[-*]\s+/.test(lines[i]) &&
        !/^\s*\d+\.\s+/.test(lines[i]) &&
        !/^#{1,3}\s+/.test(lines[i]) &&
        !(
          lines[i].includes("|") &&
          i + 1 < lines.length &&
          /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)+\|?\s*$/.test(lines[i + 1])
        )
      ) {
        pLines.push(lines[i]);
        i++;
      }
      out.push(`<p>${pLines.map(formatInline).join("<br>")}</p>`);
    }
    return out.join("");
  };

  while ((match = fenceRe.exec(md)) !== null) {
    const before = md.slice(lastIdx, match.index).trim();
    if (before) parts.push(renderBlocks(before));
    const lang = match[1] || "text";
    const code = match[2].replace(/\n$/, "");
    const blockKey = `${msgId}-cb-${blockIdx++}`;
    const wrapped = ui.codeWrapByBlock[blockKey] !== false;
    parts.push(
      `<div class="dsh-code-block" data-dsh-rounded>` +
        `<div class="dsh-code-header">` +
          `<span>${escapeHtml(lang)}</span>` +
          `<span class="dsh-code-actions">` +
            `<button type="button" class="dsh-tail-btn" data-wrap-key="${escapeHtml(blockKey)}" aria-label="Wrap lines" data-active="${wrapped ? "true" : "false"}">${svgIcon("wrap", 14)}</button>` +
            `<button type="button" class="dsh-tail-btn" data-copy-code="${escapeHtml(code)}" aria-label="Copy">${svgIcon("copy", 14)}</button>` +
          `</span>` +
        `</div>` +
        `<pre class="dsh-code-pre ${wrapped ? "dsh-code-pre-wrap" : "dsh-code-pre-nowrap"}"><code>${escapeHtml(code)}</code></pre>` +
      `</div>`
    );
    lastIdx = match.index + match[0].length;
  }

  const tail = md.slice(lastIdx).trim();
  if (tail) parts.push(renderBlocks(tail));
  return parts.join("") || `<p></p>`;
}

function renderToolCard(tool: ToolCallItem, key: string, store: DshStore): HTMLElement {
  const ui = store.get();
  const expanded = ui.expandedTools[key] ?? (ui.workDetails === "detailed" && false);
  const name = (tool.name || "tool").toLowerCase();
  const isErr = tool.status === "err" || tool.status === "error";

  const card = document.createElement("div");
  card.className = "dsh-tool-card";
  card.dataset.toolName = name;

  let iconName: "terminal" | "file" | "files-diff" | "search" | "globe" | "checklist" | "plugins" = "plugins";
  let label = tool.name || "Tool";
  if (name === "bash" || name === "shell" || name === "exec") {
    iconName = "terminal";
    label = "Bash";
  } else if (name === "read" || name === "read_file") {
    iconName = "file";
    label = "Read";
  } else if (name === "edit" || name === "write" || name === "apply_patch") {
    iconName = "files-diff";
    label = name;
  } else if (name === "grep" || name === "glob" || name === "search") {
    iconName = "search";
    label = name === "grep" ? "Grep" : name === "glob" ? "Glob" : "Search";
  } else if (name === "web_search" || name === "web_fetch") {
    iconName = "globe";
    label = name;
  } else if (name === "todo_write" || name === "todowrite") {
    iconName = "checklist";
    label = "Update to-do list";
  } else if ("childSessionId" in tool && Boolean(tool.childSessionId)) {
    iconName = "plugins";
    label = "Subagent";
  }
  const parseIsoMs = (s?: string): number | null => {
    if (!s) return null;
    const t = Date.parse(s);
    return Number.isFinite(t) ? t : null;
  };
  const formatToolDur = (ms: number): string => {
    if (ms < 1000) return `${Math.round(ms)}ms`;
    const s = ms / 1000;
    if (s < 60) return `${Math.round(s * 10) / 10}s`;
    const whole = Math.round(s);
    return `${Math.floor(whole / 60)}m${whole % 60}s`;
  };
  const tStart = "startedAt" in tool ? parseIsoMs(tool.startedAt) : null;
  const tEnd = "endedAt" in tool ? parseIsoMs(tool.endedAt) : null;
  const toolDurLabel =
    tStart !== null && tEnd !== null && tEnd >= tStart ? formatToolDur(tEnd - tStart) : "";

  const head = document.createElement("div");
  head.className = "dsh-tool-card-head";
  const summary = ui.workDetails === "detailed" ? (tool.input || "").slice(0, 72) : "";
  const diffChip =
    tool.diffStats && (tool.diffStats.additions || tool.diffStats.deletions)
      ? `<span class="dsh-tool-diff-chip"><span class="dsh-tool-diff-add">+${tool.diffStats.additions}</span> <span class="dsh-tool-diff-del">-${tool.diffStats.deletions}</span></span>`
      : "";
  head.innerHTML =
    `<span class="dsh-tool-card-head-left">` +
      `${svgIcon(iconName, 14)}` +
      `<strong class="dsh-tool-name">${escapeHtml(label)}</strong>` +
      (summary ? `<span class="dsh-tool-summary">${escapeHtml(summary)}</span>` : "") +
    `</span>` +
    `<span class="dsh-tool-head-right">` +
      `${diffChip}` +
      (toolDurLabel ? `<span class="dsh-tool-dur">${escapeHtml(toolDurLabel)}</span>` : "") +
      `<span class="dsh-exit-badge" data-err="${isErr ? "true" : "false"}">${isErr ? "err" : tool.status === "running" ? "running" : "ok"}</span>` +
      `${svgIcon(expanded ? "chevron-up" : "chevron-down", 13)}` +
    `</span>`;
  head.onclick = () => {
    store.set({ expandedTools: { ...ui.expandedTools, [key]: !expanded } });
  };
  card.appendChild(head);

  if (expanded) {
    const body = document.createElement("div");
    body.className = "dsh-tool-card-body";
    if (name === "edit" || name === "apply_patch") {
      const diffLines = (tool.output || tool.input || "").split("\n");
      body.innerHTML = diffLines
        .map((line) => {
          if (line.startsWith("+")) return `<span class="dsh-diff-add">${escapeHtml(line)}</span>`;
          if (line.startsWith("-")) return `<span class="dsh-diff-del">${escapeHtml(line)}</span>`;
          return `<span>${escapeHtml(line)}</span>`;
        })
        .join("\n");
    } else if (name === "todo_write" || name === "todowrite") {
      const raw = tool.input || tool.output || "";
      let rendered = false;
      try {
        const parsed = JSON.parse(raw);
        const items = Array.isArray(parsed) ? parsed : Array.isArray(parsed?.todos) ? parsed.todos : null;
        if (items && items.length > 0) {
          body.innerHTML = `<ul class="dsh-todo-list">${items
            .map((it: { status?: string; content?: string; title?: string }) => {
              const st = it.status || "pending";
              const mark = st === "completed" ? "✓" : st === "in_progress" ? "◐" : "○";
              return `<li class="dsh-todo-item" data-status="${escapeHtml(st)}"><span>${mark}</span><span>${escapeHtml(it.content || it.title || "")}</span></li>`;
            })
            .join("")}</ul>`;
          rendered = true;
        }
      } catch {
        // fall back to plain text
      }
      if (!rendered) body.textContent = raw || "(empty checklist)";
    } else {
      const inputPart = tool.input ? `$ ${tool.input}\n` : "";
      const outPart = tool.output || "(no output)";
      body.textContent = `${inputPart}${outPart}`;
    }
    card.appendChild(body);
  }
  return card;
}

function renderTakeoverCard(
  req: PendingRequest,
  shell: PiGRoamShell,
  store: DshStore
): HTMLElement {
  const wrap = document.createElement("div");
  wrap.className = "dsh-composer-wrap";

  const card = document.createElement("div");
  card.className = "dsh-takeover-card";
  card.setAttribute("data-dsh-rounded", "");
  card.setAttribute("data-dsh-takeover", req.kind);

  if (req.kind === "approval") {
    const isPlan = /plan/i.test(req.toolName || "") || /plan/i.test(req.title || "");
    card.innerHTML =
      `<div class="dsh-takeover-header">` +
        `<span>${escapeHtml(req.title || (isPlan ? "Plan review" : `Approval required: ${req.toolName || "tool"}`))}</span>` +
        `<span class="dsh-menu-shortcut">Enter: Allow · Esc: Reject</span>` +
      `</div>`;
    if (req.prompt || req.toolArgs) {
      const code = document.createElement("pre");
      code.className = "dsh-takeover-code";
      code.textContent = req.prompt || req.toolArgs || "";
      card.appendChild(code);
    }
    const actions = document.createElement("div");
    actions.className = "dsh-takeover-actions";

    const rejectBtn = document.createElement("button");
    rejectBtn.type = "button";
    rejectBtn.className = "dsh-outline-btn";
    rejectBtn.textContent = isPlan ? "Discuss" : "Reject";
    rejectBtn.onclick = () => {
      void shell.respondApproval(req.id, "deny");
      store.showToast(isPlan ? "Plan sent back for discussion" : "Tool call rejected");
    };
    actions.appendChild(rejectBtn);

    if (!isPlan) {
      const alwaysBtn = document.createElement("button");
      alwaysBtn.type = "button";
      alwaysBtn.className = "dsh-outline-btn";
      alwaysBtn.textContent = "Allow Always";
      alwaysBtn.onclick = () => {
        void shell.respondApproval(req.id, "always");
        store.showToast("Allowed always");
      };
      actions.appendChild(alwaysBtn);
    }

    const allowBtn = document.createElement("button");
    allowBtn.type = "button";
    allowBtn.className = "dsh-primary-btn";
    allowBtn.textContent = isPlan ? "Approve" : "Allow Once";
    allowBtn.onclick = () => {
      void shell.respondApproval(req.id, "once");
      store.showToast(isPlan ? "Plan approved" : "Allowed once");
    };
    actions.appendChild(allowBtn);
    card.appendChild(actions);
  } else {
    card.innerHTML =
      `<div class="dsh-takeover-header">` +
        `<span>${escapeHtml(req.title || "Question from agent")}</span>` +
        `<span class="dsh-menu-shortcut">${escapeHtml(req.kind)}</span>` +
      `</div>`;
    if (req.prompt) {
      const p = document.createElement("div");
      p.style.fontSize = "13px";
      p.style.color = "var(--dsw-alias-label-secondary)";
      p.textContent = req.prompt;
      card.appendChild(p);
    }

    if (req.options && req.options.length > 0) {
      for (const opt of req.options) {
        const btn = document.createElement("button");
        btn.type = "button";
        btn.className = "dsh-option-btn";
        btn.innerHTML = `<span>${escapeHtml(opt.label)}</span>${opt.description ? `<span class="dsh-option-desc">${escapeHtml(opt.description)}</span>` : ""}`;
        btn.onclick = () => {
          if (req.kind === "form" || req.kind === "elicitation") {
            void shell.respondForm(req.id, { choice: opt.id });
          } else {
            void shell.respondClarify(req.id, opt.id);
          }
          store.showToast("Answer submitted");
        };
        card.appendChild(btn);
      }
    }

    const customWrap = document.createElement("div");
    customWrap.style.display = "flex";
    customWrap.style.gap = "8px";
    const inp = document.createElement("input");
    inp.type = "text";
    inp.className = "dsh-ws-search-input";
    inp.style.height = "32px";
    inp.placeholder = "Type a custom answer...";
    customWrap.appendChild(inp);

    const cancelBtn = document.createElement("button");
    cancelBtn.type = "button";
    cancelBtn.className = "dsh-outline-btn";
    cancelBtn.textContent = "Cancel";
    cancelBtn.onclick = () => void shell.cancelRequest(req.id);
    customWrap.appendChild(cancelBtn);

    const submitBtn = document.createElement("button");
    submitBtn.type = "button";
    submitBtn.className = "dsh-primary-btn";
    submitBtn.textContent = "Submit";
    submitBtn.onclick = () => {
      const val = inp.value.trim();
      if (!val) return;
      if (req.kind === "form" || req.kind === "elicitation") {
        void shell.respondForm(req.id, { answer: val });
      } else {
        void shell.respondClarify(req.id, val);
      }
      store.showToast("Response submitted");
    };
    customWrap.appendChild(submitBtn);
    card.appendChild(customWrap);
  }

  wrap.appendChild(card);
  return wrap;
}

function renderComposer(
  shell: PiGRoamShell,
  shellState: ShellState,
  store: DshStore,
  isHero: boolean
): HTMLElement {
  const pending =
    typeof shell.getPendingRequests === "function"
      ? shell.getPendingRequests()
      : shellState.pendingRequests || [];
  if (!isHero && pending.length > 0) {
    return renderTakeoverCard(pending[0], shell, store);
  }

  const ui = store.get();
  const wrap = document.createElement("div");
  wrap.className = "dsh-composer-wrap";

  const hasWorkspace = Boolean(shellState.cwd);
  const draftKey = shellState.activeSessionId || shellState.activeDurableId || "__blank__";
  const draftVal = ui.drafts[draftKey] || "";

  const card = document.createElement("div");
  card.className = "dsh-composer-card";
  card.setAttribute("data-dsh-rounded", "");
  if (ui.composerShellMode) {
    card.dataset.shellMode = "true";
  }
  if (!hasWorkspace && isHero) {
    card.dataset.noWorkspace = "true";
    card.onclick = () => {
      const cwd = window.prompt("Choose workspace directory:", "");
      if (cwd && cwd.trim()) {
        const trimmed = cwd.trim();
        if (typeof shell.selectProject === "function") {
          void shell.selectProject(trimmed).catch((err: unknown) => {
            store.showToast(err instanceof Error ? err.message : "Failed to switch workspace");
          });
        } else {
          shell.setState({ cwd: trimmed });
        }
      }
    };
  }

  // Trigger menu (/ commands or @ workspace files — only real actions)
  if (ui.triggerMode) {
    const pop = document.createElement("div");
    pop.className = "dsh-trigger-popover";
    pop.setAttribute("role", "listbox");
    const triggerFileUpload = () => {
      const input = document.createElement("input");
      input.type = "file";
      input.multiple = true;
      input.onchange = () => {
        const files = Array.from(input.files || []);
        if (files.length > 0) void handleUploadFiles(files);
      };
      input.click();
    };
    const slashItems: Array<{ label: string; detail: string; run: () => void }> = [
      { label: "/model", detail: "Open model settings", run: () => store.set({ settingsOpen: true, settingsSection: "models", triggerMode: null }) },
      { label: "/clear", detail: "Start a blank session", run: () => store.set({ forceBlankHero: true, triggerMode: null }) },
    ];
    if (typeof shell.uploadAttachment === "function") {
      slashItems.unshift({
        label: "/file",
        detail: "Attach file reference",
        run: () => {
          store.set({ triggerMode: null });
          triggerFileUpload();
        },
      });
    }
    if (shellState.activeDurableId && typeof shell.exportSession === "function") {
      slashItems.push({
        label: "/export",
        detail: "Export session as Markdown",
        run: () => {
          store.set({ triggerMode: null });
          void triggerExportSession("markdown");
        },
      });
    }
    if (shellState.activeDurableId && typeof shell.forkSession === "function") {
      slashItems.push({
        label: "/fork",
        detail: "Fork conversation",
        run: () => {
          store.set({ triggerMode: null });
          void shell.forkSession(shellState.activeDurableId!).then((forked) => {
            if (forked) store.showToast("Forked conversation");
          }).catch((err: unknown) => {
            store.showToast(err instanceof Error ? err.message : "Failed to fork session");
          });
        },
      });
    }
    if (shellState.activeDurableId && typeof shell.compactSession === "function") {
      slashItems.unshift({
        label: "/compact",
        detail: "Compact conversation",
        run: () => {
          void shell.compactSession(shellState.activeDurableId!);
          store.set({ triggerMode: null });
          store.showToast("Compaction requested");
        },
      });
    }
    if (typeof shell.runShellCommand === "function") {
      slashItems.push({
        label: "/shell",
        detail: "Toggle local shell command mode (!)",
        run: () => {
          store.set((prev) => ({ composerShellMode: !prev.composerShellMode, triggerMode: null }));
        },
      });
    }
    if (typeof shell.connectProvider === "function") {
      slashItems.push({
        label: "/connect",
        detail: "Connect provider API key",
        run: () => store.set({ settingsOpen: true, settingsSection: "models", triggerMode: null }),
      });
    }
    if (typeof shell.reloadServer === "function") {
      slashItems.push({
        label: "/reload",
        detail: "Reload server configuration",
        run: () => {
          store.set({ triggerMode: null });
          void shell
            .reloadServer()
            .then(() => store.showToast("Server reloaded"))
            .catch((err: unknown) => {
              store.showToast(err instanceof Error ? err.message : "Failed to reload server");
            });
        },
      });
    }
    const items =
      ui.triggerMode === "/"
        ? slashItems
        : ((shellState.workspaceFiles || []) as unknown[]).slice(0, 8).map((raw) => {
            const f =
              typeof raw === "string"
                ? raw
                : raw && typeof raw === "object" && "path" in raw && typeof raw.path === "string"
                  ? raw.path
                  : raw && typeof raw === "object" && "name" in raw && typeof raw.name === "string"
                    ? raw.name
                    : String(raw);
            return {
              label: `@${f}`,
              detail: "Workspace file",
              run: () => {
                store.set({
                  drafts: { ...ui.drafts, [draftKey]: `${draftVal.replace(/@\S*$/, "")}@${f} ` },
                  triggerMode: null,
                });
              },
            };
          });
    for (const item of items) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "dsh-menu-item";
      btn.setAttribute("role", "option");
      btn.innerHTML = `<span class="dsh-menu-item-left"><strong>${escapeHtml(item.label)}</strong></span><span class="dsh-menu-shortcut">${escapeHtml(item.detail)}</span>`;
      btn.onclick = (ev) => {
        ev.stopPropagation();
        item.run();
      };
      pop.appendChild(btn);
    }
    if (items.length > 0) card.appendChild(pop);
  }

  const handleUploadFiles = async (files: File[]) => {
    if (typeof shell.uploadAttachment !== "function") {
      store.showToast("Attachments are not supported by this shell");
      return;
    }
    for (const file of files) {
      const tempId = `att-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`;
      store.set((prev) => ({
        pendingAttachments: [
          ...prev.pendingAttachments,
          {
            id: tempId,
            name: file.name || "file",
            mime: file.type || "application/octet-stream",
            size: file.size || 0,
            status: "uploading",
            progress: 0,
          },
        ],
      }));
      try {
        const uploaded = await shell.uploadAttachment(file, {
          onProgress: (pct) => {
            store.set((prev) => ({
              pendingAttachments: prev.pendingAttachments.map((a) =>
                a.id === tempId ? { ...a, progress: pct } : a
              ),
            }));
          },
        });
        store.set((prev) => ({
          pendingAttachments: prev.pendingAttachments.map((a) =>
            a.id === tempId
              ? {
                  id: uploaded.id,
                  name: uploaded.name || file.name,
                  path: uploaded.path,
                  mime: uploaded.mime || file.type || "application/octet-stream",
                  size: uploaded.size ?? file.size,
                  status: "ready",
                  progress: 100,
                }
              : a
          ),
        }));
      } catch (err) {
        const msg = err instanceof Error ? err.message : "Upload failed";
        store.set((prev) => ({
          pendingAttachments: prev.pendingAttachments.map((a) =>
            a.id === tempId ? { ...a, status: "error", error: msg } : a
          ),
        }));
        store.showToast(msg);
      }
    }
  };

  const triggerExportSession = async (format: "markdown" | "json") => {
    if (!shellState.activeDurableId || typeof shell.exportSession !== "function") return;
    try {
      const content = await shell.exportSession(shellState.activeDurableId, format);
      const ext = format === "json" ? "json" : "md";
      const mime = format === "json" ? "application/json" : "text/markdown";
      const blob = new Blob([content], { type: mime });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `session-${shellState.activeDurableId}.${ext}`;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      store.showToast(`Exported session (${format})`);
    } catch (err) {
      store.showToast(err instanceof Error ? err.message : "Failed to export session");
    }
  };

  // Drag-and-drop file upload on composer card (upstream ui-attachment/ComposerAttachments.tsx)
  if (typeof shell.uploadAttachment === "function") {
    card.ondragover = (ev) => {
      ev.preventDefault();
      card.dataset.dragOver = "true";
    };
    card.ondragleave = () => {
      delete card.dataset.dragOver;
    };
    card.ondrop = (ev) => {
      ev.preventDefault();
      delete card.dataset.dragOver;
      const files = Array.from(ev.dataTransfer?.files || []);
      if (files.length > 0) void handleUploadFiles(files);
    };
  }

  // Attachment, context snippet, and quote chips rail above draft editor
  if (ui.pendingAttachments.length > 0 || ui.contextSnippets.length > 0 || ui.pendingQuote) {
    const rail = document.createElement("div");
    rail.className = "dsh-attachment-rail";
    rail.dataset.dshAttachmentRail = "true";
    if (ui.pendingQuote) {
      const qChip = document.createElement("span");
      qChip.className = "dsh-attachment-chip";
      qChip.innerHTML = `<span class="dsh-attachment-name">Quote: ${escapeHtml(ui.pendingQuote.text.slice(0, 40))}${ui.pendingQuote.text.length > 40 ? "…" : ""}</span>`;
      const rmBtn = document.createElement("button");
      rmBtn.type = "button";
      rmBtn.className = "dsh-attachment-remove";
      rmBtn.setAttribute("aria-label", "Remove quote");
      rmBtn.innerHTML = svgIcon("close", 11);
      rmBtn.onclick = (ev) => {
        ev.stopPropagation();
        store.set({ pendingQuote: null });
      };
      qChip.appendChild(rmBtn);
      rail.appendChild(qChip);
    }
    for (let i = 0; i < ui.contextSnippets.length; i++) {
      const sn = ui.contextSnippets[i];
      const sChip = document.createElement("span");
      sChip.className = "dsh-attachment-chip";
      const lineInfo = sn.startLine ? `:${sn.startLine}${sn.endLine ? `-${sn.endLine}` : ""}` : "";
      sChip.innerHTML = `${svgIcon("file", 12)}<span class="dsh-attachment-name">${escapeHtml(basenameOf(sn.path) + lineInfo)}</span>`;
      const rmBtn = document.createElement("button");
      rmBtn.type = "button";
      rmBtn.className = "dsh-attachment-remove";
      rmBtn.setAttribute("aria-label", `Remove snippet ${sn.path}`);
      rmBtn.innerHTML = svgIcon("close", 11);
      rmBtn.onclick = (ev) => {
        ev.stopPropagation();
        store.set((prev) => ({
          contextSnippets: prev.contextSnippets.filter((_, idx) => idx !== i),
        }));
      };
      sChip.appendChild(rmBtn);
      rail.appendChild(sChip);
    }
    for (const att of ui.pendingAttachments) {
      const chip = document.createElement("span");
      chip.className = "dsh-attachment-chip";
      chip.dataset.status = att.status;
      const statusText = att.status === "uploading" ? ` (${att.progress}%)` : att.status === "error" ? " (failed)" : "";
      chip.innerHTML = `${svgIcon("file", 12)}<span class="dsh-attachment-name">${escapeHtml(att.name + statusText)}</span>`;
      const rmBtn = document.createElement("button");
      rmBtn.type = "button";
      rmBtn.className = "dsh-attachment-remove";
      rmBtn.setAttribute("aria-label", `Remove ${att.name}`);
      rmBtn.innerHTML = svgIcon("close", 11);
      rmBtn.onclick = (ev) => {
        ev.stopPropagation();
        store.set((prev) => ({
          pendingAttachments: prev.pendingAttachments.filter((a) => a.id !== att.id),
        }));
      };
      chip.appendChild(rmBtn);
      rail.appendChild(chip);
    }
    card.appendChild(rail);
  }

  const ta = document.createElement("textarea");
  ta.className = "dsh-composer-textarea";
  ta.dataset.hero = isHero ? "true" : "false";
  ta.rows = isHero ? 2 : 1;
  ta.value = draftVal;
  ta.placeholder = !hasWorkspace
    ? "Choose a workspace to start"
    : ui.composerShellMode
      ? "Run local shell command... (Esc to exit shell mode)"
      : isHero
        ? "Describe what you want to build, / commands, @ files"
        : "Message or run a task, / commands, @ files";
  ta.setAttribute("aria-label", "Message composer");

  const doSend = (complementary = false) => {
    const raw = ta.value.trim();
    const curUi = store.get();
    if ((curUi.composerShellMode || raw.startsWith("!")) && typeof shell.runShellCommand === "function") {
      const cmd = raw.startsWith("!") ? raw.slice(1).trim() : raw;
      if (!cmd) return;
      store.set({
        forceBlankHero: false,
        drafts: { ...curUi.drafts, [draftKey]: "" },
        promptHistory: raw ? [...curUi.promptHistory, raw] : curUi.promptHistory,
        historyIndex: -1,
        triggerMode: null,
      });
      void shell
        .runShellCommand(cmd, { cwd: shellState.cwd || undefined })
        .then((res) => {
          if (res && typeof res.exitCode === "number" && res.exitCode !== 0) {
            store.showToast(`Shell exited with status ${res.exitCode}`);
          }
        })
        .catch((err: unknown) => {
          store.showToast(err instanceof Error ? err.message : "Shell command failed");
        });
      return;
    }
    const text = raw;
    const readyAttachments = curUi.pendingAttachments
      .filter((a) => a.status === "ready")
      .map((a) => ({ id: a.id, name: a.name, path: a.path, mime: a.mime }));
    const uploading = curUi.pendingAttachments.some((a) => a.status === "uploading");
    if (uploading) {
      store.showToast("Wait for file upload to finish");
      return;
    }
    if (!text && readyAttachments.length === 0 && curUi.contextSnippets.length === 0) return;
    if (shellState.streaming && shellState.activeRunId) {
      const mode = complementary
        ? curUi.busyEnterMode === "queue"
          ? "steer"
          : "queue"
        : curUi.busyEnterMode;
      if (typeof shell.steerRun === "function") {
        void shell.steerRun(shellState.activeRunId, text, mode);
      }
      store.set({ drafts: { ...curUi.drafts, [draftKey]: "" } });
      store.showToast(mode === "steer" ? "Steered active turn" : "Message queued");
      return;
    }
    const snippetsToSend = curUi.contextSnippets.length > 0 ? [...curUi.contextSnippets] : undefined;
    const quoteToSend = curUi.pendingQuote ? { ...curUi.pendingQuote } : undefined;
    store.set({
      forceBlankHero: false,
      drafts: { ...curUi.drafts, [draftKey]: "" },
      promptHistory: text ? [...curUi.promptHistory, text] : curUi.promptHistory,
      historyIndex: -1,
      triggerMode: null,
      pendingAttachments: [],
      contextSnippets: [],
      pendingQuote: null,
    });
    void shell.sendPrompt(text, {
      harness: shellState.activeHarness,
      cwd: shellState.cwd,
      model: shellState.activeModel,
      durableConversationId: shellState.activeDurableId ?? undefined,
      interactive: true,
      ...(readyAttachments.length > 0 ? { attachments: readyAttachments } : {}),
      ...(snippetsToSend ? { contextSnippets: snippetsToSend } : {}),
      ...(quoteToSend ? { quote: quoteToSend } : {}),
    });
  };

  ta.oninput = () => {
    const v = ta.value;
    let triggerMode: null | "/" | "@" = null;
    if (v.startsWith("/") && !v.includes(" ")) triggerMode = "/";
    else if (/(?:^|\s)@[^\s]*$/.test(v) && (shellState.workspaceFiles || []).length > 0) triggerMode = "@";
    store.set({
      drafts: { ...ui.drafts, [draftKey]: v },
      triggerMode,
    });
  };

  ta.onkeydown = (ev) => {
    if (ev.key === "!" && ta.value === "" && !ui.composerShellMode && typeof shell.runShellCommand === "function") {
      ev.preventDefault();
      store.set({ composerShellMode: true });
    } else if (ev.key === "Escape" && ui.composerShellMode && !ui.triggerMode) {
      ev.preventDefault();
      store.set({ composerShellMode: false });
    } else if (ev.key === "Enter" && (ev.metaKey || ev.ctrlKey)) {
      ev.preventDefault();
      doSend(true);
    } else if (ev.key === "Enter" && !ev.shiftKey) {
      ev.preventDefault();
      doSend(false);
    } else if (ev.key === "Escape" && ui.triggerMode) {
      ev.preventDefault();
      store.set({ triggerMode: null });
    } else if (ev.key === "ArrowUp" && ta.value === "" && ui.promptHistory.length > 0) {
      ev.preventDefault();
      const idx = ui.historyIndex < 0 ? ui.promptHistory.length - 1 : Math.max(0, ui.historyIndex - 1);
      const val = ui.promptHistory[idx] || "";
      store.set({ historyIndex: idx, drafts: { ...ui.drafts, [draftKey]: val } });
    }
  };
  card.appendChild(ta);

  // Toolbar row: + commands | ... | Model selector (only real activeModel) | Send/Stop
  const toolbar = document.createElement("div");
  toolbar.className = "dsh-composer-toolbar";

  const leftTools = document.createElement("div");
  leftTools.className = "dsh-composer-tools-left";

  const addBtn = document.createElement("button");
  addBtn.type = "button";
  addBtn.className = "dsh-circle-add";
  addBtn.setAttribute("aria-label", "Run commands");
  addBtn.innerHTML = svgIcon("plus", 16);
  addBtn.onclick = (ev) => {
    ev.stopPropagation();
    store.set({ triggerMode: ui.triggerMode === "/" ? null : "/" });
  };
  leftTools.appendChild(addBtn);
  if (typeof shell.runShellCommand === "function") {
    const shToggle = document.createElement("button");
    shToggle.type = "button";
    shToggle.className = "dsh-mode-badge";
    shToggle.dataset.active = ui.composerShellMode ? "true" : "false";
    shToggle.setAttribute("data-dsh-shell-toggle", "true");
    shToggle.setAttribute("aria-label", "Toggle shell mode");
    shToggle.setAttribute("aria-pressed", String(ui.composerShellMode));
    shToggle.innerHTML = `${svgIcon("terminal", 12)}<span>Shell</span>`;
    shToggle.onclick = (ev) => {
      ev.stopPropagation();
      store.set({ composerShellMode: !ui.composerShellMode });
    };
    leftTools.appendChild(shToggle);
  }
  toolbar.appendChild(leftTools);

  const rightTools = document.createElement("div");
  rightTools.className = "dsh-composer-tools-right";

  const modelLabel = shellState.activeModel || (shellState.models[0]?.id ?? "");
  const thinkingLevels = shellState.thinkingLevels || [];
  const activeThinking = shellState.thinkingLevel || "";
  if (modelLabel) {
    const modelBtn = document.createElement("button");
    modelBtn.type = "button";
    modelBtn.className = "dsh-pill-btn";
    modelBtn.setAttribute("aria-label", `Select model, current ${modelLabel}`);
    modelBtn.innerHTML = `<span>${escapeHtml(modelLabel)}</span>${svgIcon("chevron-down", 12)}`;
    modelBtn.onclick = (ev) => {
      ev.stopPropagation();
      if (shellState.models.length > 1) {
        const idx = shellState.models.findIndex((m) => m.id === shellState.activeModel);
        const next = shellState.models[(idx + 1) % shellState.models.length];
        shell.setModel(next.id);
      } else {
        store.set({ settingsOpen: true, settingsSection: "models" });
      }
    };
    rightTools.appendChild(modelBtn);
  }
  if (thinkingLevels.length > 0 && typeof shell.setThinkingLevel === "function") {
    const level = activeThinking || thinkingLevels[0];
    const thinkBtn = document.createElement("button");
    thinkBtn.type = "button";
    thinkBtn.className = "dsh-pill-btn";
    thinkBtn.dataset.dshThinkingPill = "true";
    thinkBtn.setAttribute("aria-label", `Reasoning effort, current ${level}`);
    thinkBtn.innerHTML = `<span class="dsh-thinking-badge">${escapeHtml(level)}</span>${svgIcon("chevron-down", 12)}`;
    thinkBtn.onclick = (ev) => {
      ev.stopPropagation();
      const idx = thinkingLevels.indexOf(level);
      const next = thinkingLevels[(idx + 1) % thinkingLevels.length];
      void shell.setThinkingLevel(next).catch((err) => {
        store.showToast(err instanceof Error ? err.message : "Failed to set thinking level");
      });
    };
    rightTools.appendChild(thinkBtn);
  }
  const sendBtn = document.createElement("button");
  sendBtn.type = "button";
  sendBtn.className = "dsh-send-btn";
  if (shellState.streaming && !draftVal.trim()) {
    sendBtn.setAttribute("aria-label", "Stop generating");
    sendBtn.innerHTML = svgIcon("stop", 14);
    sendBtn.onclick = (ev) => {
      ev.stopPropagation();
      void shell.stopRun(shellState.activeRunId ?? undefined);
    };
  } else {
    sendBtn.setAttribute("aria-label", "Send message");
    const hasAttachments = ui.pendingAttachments.some((a) => a.status === "ready") || ui.contextSnippets.length > 0;
    sendBtn.disabled = (!draftVal.trim() && !hasAttachments) || !hasWorkspace;
    sendBtn.innerHTML = svgIcon("send", 15);
    sendBtn.onclick = (ev) => {
      ev.stopPropagation();
      doSend(false);
    };
  }
  rightTools.appendChild(sendBtn);
  toolbar.appendChild(rightTools);
  card.appendChild(toolbar);
  wrap.appendChild(card);

  // Dock stats row below composer: ONLY real numbers from ShellState
  if (!isHero) {
    const msgs = shellState.messages || [];
    const userTurns = msgs.filter((m) => m.role === "user").length;
    const steps = msgs.filter((m) => m.role === "assistant").length;

    let hasAnyTokens = false;
    let totalTok = 0;
    const st = "sessionTokens" in shellState ? shellState.sessionTokens : undefined;
    if (st && (typeof st.input === "number" || typeof st.output === "number" || typeof st.cacheRead === "number" || typeof st.cacheWrite === "number")) {
      hasAnyTokens = true;
      totalTok = (st.input || 0) + (st.output || 0) + (st.cacheRead || 0) + (st.cacheWrite || 0);
    } else {
      for (const m of msgs) {
        if (!m.tokens) continue;
        const hasIn = typeof m.tokens.input === "number";
        const hasOut = typeof m.tokens.output === "number";
        const hasCR = typeof m.tokens.cacheRead === "number";
        const hasCW = typeof m.tokens.cacheWrite === "number";
        if (hasIn || hasOut || hasCR || hasCW) {
          hasAnyTokens = true;
          totalTok += (hasIn ? m.tokens.input! : 0) + (hasOut ? m.tokens.output! : 0) + (hasCR ? m.tokens.cacheRead! : 0) + (hasCW ? m.tokens.cacheWrite! : 0);
        }
      }
    }

    const dock = document.createElement("div");
    dock.className = "dsh-composer-dock";
    dock.dataset.dshStatsDock = "true";

    if (userTurns > 0 || steps > 0) {
      const actSpan = document.createElement("span");
      actSpan.className = "dsh-stat-pill";
      actSpan.dataset.dshStat = "activity";
      actSpan.innerHTML = `${svgIcon("gauge", 13)}<span>${userTurns} turns ${steps} steps</span>`;
      dock.appendChild(actSpan);
    }

    if (hasAnyTokens && totalTok > 0) {
      const tokSpan = document.createElement("span");
      tokSpan.className = "dsh-stat-pill";
      tokSpan.dataset.dshStat = "tokens";
      tokSpan.innerHTML = `${svgIcon("database", 13)}<span>${formatTokenShort(totalTok)} tok</span>`;
      dock.appendChild(tokSpan);
    }
    const cu = shellState.contextUsage;
    if (cu && typeof cu.window === "number" && cu.window > 0 && typeof cu.used === "number") {
      const ctxPct = Math.min(100, Math.max(0, Math.round((cu.used / cu.window) * 100)));
      const ctxSpan = document.createElement("span");
      ctxSpan.className = "dsh-stat-pill";
      ctxSpan.dataset.dshStat = "context";
      ctxSpan.setAttribute("aria-label", `${ctxPct}% of context used`);
      ctxSpan.innerHTML = `${svgIcon("context-ring", 14)}<span>${ctxPct}%</span>`;
      dock.appendChild(ctxSpan);
    }

    if (dock.childElementCount > 0) {
      wrap.appendChild(dock);
    }
  }

  return wrap;
}

function renderTrajectoryView(
  container: HTMLElement,
  shellState: ShellState,
  store: DshStore
): void {
  const ui = store.get();
  const wrap = document.createElement("div");
  wrap.className = "dsh-traj-wrap";

  const parseIsoMs = (s?: string): number | null => {
    if (!s) return null;
    const t = Date.parse(s);
    return Number.isFinite(t) ? t : null;
  };
  const formatToolDur = (ms: number): string => {
    if (ms < 1000) return `${Math.round(ms)}ms`;
    const s = ms / 1000;
    if (s < 60) return `${Math.round(s * 10) / 10}s`;
    const whole = Math.round(s);
    return `${Math.floor(whole / 60)}m${whole % 60}s`;
  };

  type TrajRow = {
    id: string;
    turn: string;
    kind: "system" | "user" | "assistant" | "tool" | "subtool";
    label: string;
    preview: string;
    lane: 0 | 1 | 2;
    startedAt: number | null;
    durationMs: number | null;
    isError?: boolean;
    payload: unknown;
  };
  const rows: TrajRow[] = [];

  let turnNum = 0;
  for (const msg of shellState.messages || []) {
    if (msg.role === "system") {
      rows.push({
        id: `s-${msg.id}`,
        turn: "",
        kind: "system",
        label: "SYSTEM",
        preview: msg.content || "System context",
        lane: 0,
        startedAt: null,
        durationMs: null,
        payload: msg,
      });
    } else if (msg.role === "user") {
      turnNum++;
      if (ui.trajectoryShowTurns) {
        rows.push({
          id: `u-${msg.id}`,
          turn: `Turn ${turnNum}`,
          kind: "user",
          label: "USER",
          preview: msg.content || "",
          lane: 0,
          startedAt: null,
          durationMs: null,
          payload: msg,
        });
      }
    } else if (msg.role === "assistant") {
      const msgEndMs = parseIsoMs(msg.timestamp);
      const msgDur = typeof msg.durationMs === "number" && msg.durationMs > 0 ? msg.durationMs : null;
      const msgStartMs = msgEndMs !== null && msgDur !== null ? msgEndMs - msgDur : null;
      if (msg.content && ui.trajectoryShowTurns) {
        rows.push({
          id: `a-${msg.id}`,
          turn: "",
          kind: "assistant",
          label: "ASSISTANT",
          preview: msg.content,
          lane: 1,
          startedAt: msgStartMs,
          durationMs: msgDur,
          payload: msg,
        });
      }
      if (ui.trajectoryShowCalls) {
        for (let i = 0; i < (msg.toolCalls || []).length; i++) {
          const tc = msg.toolCalls![i];
          const isSub = "childSessionId" in tc && Boolean(tc.childSessionId);
          if (isSub && !ui.trajectoryShowSubcalls) continue;
          const sMs = "startedAt" in tc ? parseIsoMs(tc.startedAt) : null;
          const eMs = "endedAt" in tc ? parseIsoMs(tc.endedAt) : null;
          const durMs = sMs !== null && eMs !== null && eMs >= sMs ? eMs - sMs : null;
          rows.push({
            id: `t-${msg.id}-${i}`,
            turn: "",
            kind: isSub ? "subtool" : "tool",
            label: isSub ? "SUBCALL" : "TOOL",
            preview: `${tc.name} ${tc.input || ""}${tc.output ? ` → ${tc.output.slice(0, 60)}` : ""}`,
            lane: 2,
            startedAt: sMs,
            durationMs: durMs,
            isError: tc.status === "err" || tc.status === "error",
            payload: tc,
          });
        }
      }
    }
  }

  // Timed modes (upstream timeline.ts:61-67,120-185) project only spans with real measured
  // startedAt + durationMs (never fabricating widths for unmeasured rows). Fall back to 'sequence' if none.
  const timedCandidates = rows.filter((r) => r.startedAt !== null && r.durationMs !== null);
  const canUseTimedMode = timedCandidates.length > 0;
  const effectiveMode: "sequence" | "duration" | "actual" = canUseTimedMode
    ? ui.trajectoryTimelineMode
    : "sequence";
  const toolbar = document.createElement("div");
  toolbar.className = "dsh-traj-toolbar";
  toolbar.setAttribute("role", "toolbar");
  toolbar.setAttribute("aria-label", "Trajectory controls");

  const toggles = document.createElement("div");
  toggles.className = "dsh-traj-toggles";

  if (canUseTimedMode) {
    const durBtn = document.createElement("button");
    durBtn.type = "button";
    durBtn.className = "dsh-traj-toggle-btn";
    const isTimed = effectiveMode !== "sequence";
    durBtn.setAttribute("aria-label", isTimed ? "Use equal width" : "Use actual duration");
    durBtn.setAttribute("aria-pressed", String(isTimed));
    durBtn.dataset.active = isTimed ? "true" : "false";
    durBtn.innerHTML = `${svgIcon("clock", 12)}<span>${effectiveMode === "actual" ? "Actual time" : "Duration"}</span>`;
    durBtn.onclick = () => {
      const next =
        effectiveMode === "sequence"
          ? "duration"
          : effectiveMode === "duration"
            ? "actual"
            : "sequence";
      store.set({ trajectoryTimelineMode: next });
    };
    toggles.appendChild(durBtn);
  }

  const hasAnySubcall = (shellState.messages || []).some((m) =>
    (m.toolCalls || []).some((tc) => "childSessionId" in tc && Boolean(tc.childSessionId))
  );
  const toggleDefs: Array<{
    key: "trajectoryShowTurns" | "trajectoryShowCalls" | "trajectoryShowSubcalls";
    label: string;
    aria: string;
  }> = [
    { key: "trajectoryShowTurns", label: "Turns", aria: "Collapse turns" },
    { key: "trajectoryShowCalls", label: "Calls", aria: "Collapse calls" },
  ];
  if (hasAnySubcall) {
    toggleDefs.push({ key: "trajectoryShowSubcalls", label: "Subcalls", aria: "Collapse subcalls" });
  }
  for (const def of toggleDefs) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "dsh-traj-toggle-btn";
    btn.setAttribute("aria-label", def.aria);
    btn.dataset.active = ui[def.key] ? "true" : "false";
    btn.innerHTML = `<span>⊟</span><span>${def.label}</span>`;
    btn.onclick = () => store.set({ [def.key]: !ui[def.key] });
    toggles.appendChild(btn);
  }
  toolbar.appendChild(toggles);

  const search = document.createElement("input");
  search.type = "search";
  search.className = "dsh-traj-search";
  search.placeholder = "Search";
  search.value = ui.trajectorySearch;
  search.setAttribute("aria-label", "Search trajectory");
  search.oninput = () => store.set({ trajectorySearch: search.value });
  toolbar.appendChild(search);
  wrap.appendChild(toolbar);

  // Three-lane Trajectory timeline (upstream timeline.ts:75-185: sequence | duration | actual)
  if (rows.length > 0) {
    const timeline = document.createElement("section");
    timeline.className = "dsh-traj-timeline";
    timeline.setAttribute("aria-label", "Trajectory timeline");
    timeline.dataset.mode = effectiveMode;
    const laneNames = ["Input", "Model", "Tools"] as const;

    if (effectiveMode === "sequence") {
      for (let laneIdx = 0; laneIdx < 3; laneIdx++) {
        const lbl = document.createElement("span");
        lbl.className = "dsh-traj-lane-label";
        lbl.textContent = laneNames[laneIdx];
        timeline.appendChild(lbl);

        const track = document.createElement("div");
        track.className = "dsh-traj-track";
        for (const r of rows) {
          const seg = document.createElement("span");
          seg.className = "dsh-traj-seg";
          seg.dataset.lane = String(r.lane);
          seg.dataset.active = r.lane === laneIdx ? "true" : "false";
          seg.dataset.kind = r.kind;
          if (r.isError) seg.dataset.err = "true";
          track.appendChild(seg);
        }
        timeline.appendChild(track);
      }
    } else {
      const timedSpans = timedCandidates
        .map((r) => ({
          row: r,
          start: r.startedAt!,
          end: r.startedAt! + Math.max(1, r.durationMs!),
        }))
        .sort((a, b) => a.start - b.start || a.end - b.end);

      const compressIdle = effectiveMode === "duration";
      let removedIdle = 0;
      let coveredUntil: number | null = null;
      const projected = timedSpans.map((sp) => {
        if (compressIdle && coveredUntil !== null && sp.start > coveredUntil) {
          removedIdle += sp.start - coveredUntil;
        }
        coveredUntil = coveredUntil === null ? sp.end : Math.max(coveredUntil, sp.end);
        return { row: sp.row, start: sp.start - removedIdle, end: sp.end - removedIdle };
      });
      const minT = Math.min(...projected.map((p) => p.start));
      const maxT = Math.max(...projected.map((p) => p.end));
      const spanT = Math.max(1, maxT - minT);

      for (let laneIdx = 0; laneIdx < 3; laneIdx++) {
        const lbl = document.createElement("span");
        lbl.className = "dsh-traj-lane-label";
        lbl.textContent = laneNames[laneIdx];
        timeline.appendChild(lbl);

        const track = document.createElement("div");
        track.className = "dsh-traj-track dsh-traj-track-timed";
        for (const p of projected) {
          if (p.row.lane !== laneIdx) continue;
          const seg = document.createElement("span");
          seg.className = "dsh-traj-seg-timed";
          seg.dataset.kind = p.row.kind;
          if (p.row.isError) seg.dataset.err = "true";
          const leftPct = ((p.start - minT) / spanT) * 100;
          const widthPct = Math.max(1.2, ((p.end - p.start) / spanT) * 100);
          seg.style.left = `${leftPct.toFixed(2)}%`;
          seg.style.width = `${Math.min(100 - leftPct, widthPct).toFixed(2)}%`;
          seg.title = `${p.row.label} (${formatToolDur(p.row.durationMs!)})`;
          track.appendChild(seg);
        }
        timeline.appendChild(track);
      }
    }
    wrap.appendChild(timeline);
  }

  const q = ui.trajectorySearch.trim().toLowerCase();
  const filtered = q
    ? rows.filter((r) => r.label.toLowerCase().includes(q) || r.preview.toLowerCase().includes(q))
    : rows;
  const tableWrap = document.createElement("div");
  tableWrap.className = "dsh-traj-table-wrap";
  const table = document.createElement("table");
  table.className = "dsh-traj-table";
  table.setAttribute("aria-label", "Trajectory event ledger");
  const tbody = document.createElement("tbody");

  for (const r of filtered) {
    const expanded = Boolean(ui.trajectoryExpandedRows[r.id]);
    const tr = document.createElement("tr");
    tr.className = "dsh-traj-tr";
    tr.setAttribute("aria-label", `${r.label}, ${r.preview.slice(0, 60)}`);

    const tdMeta = document.createElement("td");
    tdMeta.className = "dsh-traj-td-meta";
    tdMeta.innerHTML =
      (r.turn ? `<span class="dsh-traj-turn">${escapeHtml(r.turn)}</span>` : `<span class="dsh-traj-turn"></span>`) +
      `<span class="dsh-traj-badge" data-kind="${r.kind}">${escapeHtml(r.label)}</span>`;

    const tdBody = document.createElement("td");
    tdBody.className = "dsh-traj-td-body";
    const durText = r.durationMs !== null ? formatToolDur(r.durationMs) : "";
    tdBody.innerHTML =
      `<div class="dsh-traj-body-row">` +
        `<span class="dsh-traj-preview">${escapeHtml(r.preview)}</span>` +
        (durText ? `<span class="dsh-traj-dur">${escapeHtml(durText)}</span>` : "") +
        `<span class="dsh-traj-chevron">${svgIcon(expanded ? "chevron-up" : "chevron-down", 12)}</span>` +
      `</div>`;
    tr.onclick = () => {
      store.set({
        trajectoryExpandedRows: { ...ui.trajectoryExpandedRows, [r.id]: !expanded },
      });
    };
    tr.append(tdMeta, tdBody);
    tbody.appendChild(tr);

    if (expanded) {
      const detailTr = document.createElement("tr");
      detailTr.className = "dsh-traj-detail-tr";
      const detailTd = document.createElement("td");
      detailTd.colSpan = 2;
      const pre = document.createElement("pre");
      pre.className = "dsh-traj-json";
      pre.textContent = JSON.stringify(r.payload, null, 2);
      detailTd.appendChild(pre);
      detailTr.appendChild(detailTd);
      tbody.appendChild(detailTr);
    }
  }

  table.appendChild(tbody);
  tableWrap.appendChild(table);
  wrap.appendChild(tableWrap);
  container.appendChild(wrap);
}

export function renderConversation(
  el: HTMLElement,
  shell: PiGRoamShell,
  shellState: ShellState,
  store: DshStore,
  isDrawer: boolean
): void {
  const ui = store.get();
  const messages = shellState.messages || [];
  const isLoading = Boolean(shellState.loadingSession);
  const isBlank = !isLoading && (ui.forceBlankHero || messages.length === 0);

  // 1. 76px Header (or 44px blank header)
  const header = document.createElement("header");
  header.className = "dsh-conv-header";
  header.dataset.blank = isBlank ? "true" : "false";

  const titleRow = document.createElement("div");
  titleRow.className = "dsh-header-title-row";

  const left = document.createElement("div");
  left.className = "dsh-header-left";

  if (isDrawer) {
    const openDrawerBtn = document.createElement("button");
    openDrawerBtn.type = "button";
    openDrawerBtn.className = "dsh-icon-btn";
    openDrawerBtn.setAttribute("aria-label", "Open sidebar");
    openDrawerBtn.innerHTML = svgIcon("panel-left", 16);
    openDrawerBtn.onclick = () => store.set({ sidebarDrawerOpen: true });
    left.appendChild(openDrawerBtn);
  }

  if (!isBlank) {
    const titleSpan = document.createElement("span");
    titleSpan.className = "dsh-header-title";
    titleSpan.textContent =
      (shellState.activeSessionId && ui.sessionTitleOverrides[shellState.activeSessionId]) ||
      shellState.activeSessionTitle ||
      "Conversation";
    left.appendChild(titleSpan);
  }
  titleRow.appendChild(left);

  // Right utility icons (Session panel toggle, Right sidebar toggle)
  const utils = document.createElement("div");
  utils.className = "dsh-header-utilities";

  if (!isBlank) {
    if (shellState.activeDurableId && typeof shell.exportSession === "function") {
      const exportBtn = document.createElement("button");
      exportBtn.type = "button";
      exportBtn.className = "dsh-icon-btn";
      exportBtn.dataset.dshExportBtn = "true";
      exportBtn.setAttribute("aria-label", "Export session");
      exportBtn.innerHTML = svgIcon("share", 16);
      exportBtn.onclick = () => {
        void shell.exportSession(shellState.activeDurableId!, "markdown").then((md) => {
          const blob = new Blob([md], { type: "text/markdown" });
          const url = URL.createObjectURL(blob);
          const a = document.createElement("a");
          a.href = url;
          a.download = `session-${shellState.activeDurableId}.md`;
          document.body.appendChild(a);
          a.click();
          a.remove();
          URL.revokeObjectURL(url);
          store.showToast("Exported session as Markdown");
        }).catch((err: unknown) => {
          store.showToast(err instanceof Error ? err.message : "Failed to export session");
        });
      };
      utils.appendChild(exportBtn);
    }

    const spBtn = document.createElement("button");
    spBtn.type = "button";
    spBtn.className = "dsh-icon-btn";
    spBtn.dataset.active = ui.sessionPanelOpen ? "true" : "false";
    spBtn.setAttribute("aria-label", "Session panel");
    spBtn.setAttribute("aria-pressed", String(ui.sessionPanelOpen));
    spBtn.innerHTML = svgIcon("session-panel", 16);
    spBtn.onclick = () => store.set({ sessionPanelOpen: !ui.sessionPanelOpen });
    utils.appendChild(spBtn);
  }
  const rightBtn = document.createElement("button");
  rightBtn.type = "button";
  rightBtn.className = "dsh-icon-btn";
  rightBtn.setAttribute("aria-label", ui.rightbarOpen ? "Close right sidebar" : "Open right sidebar");
  rightBtn.innerHTML = svgIcon("panel-right", 16);
  rightBtn.onclick = () => store.set({ rightbarOpen: !ui.rightbarOpen });
  utils.appendChild(rightBtn);

  titleRow.appendChild(utils);
  header.appendChild(titleRow);

  // Header View Tabs (Chat | Trajectory when Developer Tools enabled)
  if (!isBlank) {
    const tabs = document.createElement("div");
    tabs.className = "dsh-view-tabs";
    tabs.setAttribute("role", "tablist");

    const addTab = (id: "chat" | "trajectory", label: string) => {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "dsh-view-tab";
      btn.setAttribute("role", "tab");
      btn.setAttribute("aria-selected", String(ui.activeViewTab === id));
      btn.textContent = label;
      btn.onclick = () => store.set({ activeViewTab: id });
      tabs.appendChild(btn);
    };

    addTab("chat", "Chat");
    if (ui.developerTools) {
      addTab("trajectory", "Trajectory");
    }
    header.appendChild(tabs);
  }

  el.appendChild(header);

  // 2. EmptyHero State
  if (isBlank) {
    const heroWrap = document.createElement("div");
    heroWrap.className = "dsh-hero-wrap";

    const stack = document.createElement("div");
    stack.className = "dsh-hero-stack";

    const headline = document.createElement("div");
    headline.className = "dsh-hero-headline";
    const heroMark = document.createElement("span");
    heroMark.style.display = "inline-flex";
    heroMark.style.alignItems = "center";
    shell.renderBrandMark(heroMark, { compact: true });
    headline.appendChild(heroMark);

    const hText = document.createElement("span");
    hText.textContent = "Into the Unknown";
    headline.appendChild(hText);

    const previewBadge = document.createElement("span");
    previewBadge.className = "dsh-preview-badge";
    previewBadge.textContent = "Preview";
    headline.appendChild(previewBadge);
    stack.appendChild(headline);

    const controlsRow = document.createElement("div");
    controlsRow.className = "dsh-hero-controls-row";

    const wsPickerWrap = document.createElement("div");
    wsPickerWrap.className = "dsh-ws-picker-wrap";
    const wsChip = document.createElement("button");
    wsChip.type = "button";
    wsChip.className = "dsh-workspace-chip";
    wsChip.setAttribute("aria-label", "Choose workspace");
    wsChip.setAttribute("aria-haspopup", "menu");
    wsChip.setAttribute("aria-expanded", String(ui.workspacePickerOpen));
    const hasWs = Boolean(shellState.cwd);
    wsChip.innerHTML = `${svgIcon(hasWs ? "folder-open" : "folder-close", 15)}<span>${escapeHtml(hasWs ? basenameOf(shellState.cwd) : "Choose workspace")}</span>${svgIcon("chevron-down", 12)}`;
    wsChip.onclick = (ev) => {
      ev.stopPropagation();
      if (typeof shell.listProjects === "function") {
        void shell.listProjects().then((projects) => {
          if (Array.isArray(projects)) store.set({ projects });
        }).catch(() => {});
      }
      store.set({ workspacePickerOpen: !ui.workspacePickerOpen });
    };
    wsPickerWrap.appendChild(wsChip);
    if (ui.workspacePickerOpen) {
      const menu = document.createElement("div");
      menu.className = "dsh-menu dsh-ws-picker-menu";
      menu.setAttribute("role", "menu");
      for (const proj of ui.projects) {
        const rowWrap = document.createElement("div");
        rowWrap.className = "dsh-ws-picker-row";
        const mi = document.createElement("button");
        mi.type = "button";
        mi.className = "dsh-menu-item";
        mi.setAttribute("role", "menuitem");
        mi.innerHTML = `<span class="dsh-menu-item-left">${svgIcon("folder-open", 14)}<span>${escapeHtml(proj.name || basenameOf(proj.path))}</span></span>`;
        mi.onclick = () => {
          store.set({ workspacePickerOpen: false });
          if (typeof shell.selectProject === "function") {
            void shell.selectProject(proj.path).catch((err: unknown) => {
              store.showToast(err instanceof Error ? err.message : "Failed to switch project");
            });
          } else {
            shell.setState({ cwd: proj.path });
          }
        };
        rowWrap.appendChild(mi);
        if (typeof shell.removeProject === "function" && proj.path !== shellState.cwd) {
          const rmBtn = document.createElement("button");
          rmBtn.type = "button";
          rmBtn.className = "dsh-icon-btn dsh-danger-btn";
          rmBtn.setAttribute("data-dsh-remove-project", proj.path);
          rmBtn.setAttribute("aria-label", `Remove ${proj.name || proj.path}`);
          rmBtn.title = "Remove recent project";
          rmBtn.innerHTML = svgIcon("close", 12);
          rmBtn.onclick = (ev) => {
            ev.stopPropagation();
            void shell
              .removeProject(proj.path)
              .then(() =>
                typeof shell.listProjects === "function"
                  ? shell.listProjects().then((projects) => {
                      if (Array.isArray(projects)) store.set({ projects });
                    })
                  : Promise.resolve()
              )
              .then(() => store.showToast(`Removed ${proj.name || basenameOf(proj.path)}`))
              .catch((err: unknown) => {
                store.showToast(err instanceof Error ? err.message : "Failed to remove project");
              });
          };
          rowWrap.appendChild(rmBtn);
        }
        menu.appendChild(rowWrap);
      }
      const customBtn = document.createElement("button");
      customBtn.type = "button";
      customBtn.className = "dsh-menu-item";
      customBtn.setAttribute("role", "menuitem");
      customBtn.innerHTML = `<span class="dsh-menu-item-left">${svgIcon("folder-add", 14)}<span>Open folder path…</span></span>`;
      customBtn.onclick = () => {
        store.set({ workspacePickerOpen: false });
        const next = window.prompt("Workspace directory path:", shellState.cwd || "");
        if (next && next.trim()) {
          const trimmed = next.trim();
          if (typeof shell.selectProject === "function") {
            void shell.selectProject(trimmed).catch((err: unknown) => {
              store.showToast(err instanceof Error ? err.message : "Failed to open project");
            });
          } else {
            shell.setState({ cwd: trimmed });
          }
        }
      };
      menu.appendChild(customBtn);
      wsPickerWrap.appendChild(menu);
    }
    controlsRow.appendChild(wsPickerWrap);

    stack.appendChild(renderComposer(shell, shellState, store, true));
    heroWrap.appendChild(stack);
    el.appendChild(heroWrap);
    return;
  }

  // 3. Populated Body (Trajectory or Chat)
  const body = document.createElement("div");
  body.className = "dsh-conv-body";
  const showAside = ui.sessionPanelOpen && ui.activeViewTab === "chat" && !ui.rightbarOpen && !isDrawer;
  body.dataset.asideOpen = showAside ? "true" : "false";

  if (ui.activeViewTab === "trajectory" && ui.developerTools) {
    renderTrajectoryView(body, shellState, store);
  } else {
    if (showAside) {
      const aside = document.createElement("aside");
      aside.className = "dsh-session-aside";
      aside.setAttribute("data-dsh-rounded", "");
      aside.setAttribute("aria-label", "Session panel");
      const startedText = shellState.sessionStartedAt ? formatClock(shellState.sessionStartedAt) : "";
      let asideHtml =
        `<div class="dsh-aside-title">Environment</div>` +
        `<div class="dsh-aside-row">${svgIcon("folder-close", 14)}<span>${escapeHtml(basenameOf(shellState.cwd))}</span><span class="dsh-aside-path">· ${escapeHtml(shellState.cwd || "")}</span></div>`;
      if (startedText) {
        asideHtml += `<div class="dsh-aside-row" data-dsh-session-started="true">${svgIcon("clock", 14)}<span>Started ${escapeHtml(startedText)}</span></div>`;
      }
      aside.innerHTML = asideHtml;
      if (shellState.parentSessionId) {
        const parentRow = document.createElement("div");
        parentRow.className = "dsh-aside-row";
        parentRow.setAttribute("data-dsh-parent-session", "true");
        if (typeof shell.selectDurableConversation === "function") {
          const parentBtn = document.createElement("button");
          parentBtn.type = "button";
          parentBtn.className = "dsh-aside-link-btn";
          parentBtn.setAttribute("data-dsh-open-parent", "true");
          parentBtn.innerHTML = `${svgIcon("branch", 14)}<span>Forked from ${escapeHtml(shellState.parentSessionId.slice(0, 12))}</span>`;
          parentBtn.onclick = () => {
            void shell.selectDurableConversation(shellState.parentSessionId!);
          };
          parentRow.appendChild(parentBtn);
        } else {
          parentRow.innerHTML = `${svgIcon("branch", 14)}<span>Forked from ${escapeHtml(shellState.parentSessionId.slice(0, 12))}</span>`;
        }
        aside.appendChild(parentRow);
      }
      if (ui.worktrees.length > 0 || typeof shell.createWorktree === "function") {
        const wtHead = document.createElement("div");
        wtHead.className = "dsh-aside-title dsh-aside-subhead";
        wtHead.textContent = "Worktrees";
        aside.appendChild(wtHead);
        for (const wt of ui.worktrees) {
          const wtRow = document.createElement("div");
          wtRow.className = "dsh-aside-row";
          wtRow.innerHTML = `${svgIcon("branch", 13)}<span>${escapeHtml(wt.branch || basenameOf(wt.path))}</span>`;
          if (typeof shell.selectProject === "function" && wt.path !== shellState.cwd) {
            const openWtBtn = document.createElement("button");
            openWtBtn.type = "button";
            openWtBtn.className = "dsh-aside-mini-btn";
            openWtBtn.textContent = "Open";
            openWtBtn.onclick = () => {
              void shell.selectProject(wt.path).catch((err: unknown) => {
                store.showToast(err instanceof Error ? err.message : "Failed to switch worktree");
              });
            };
            wtRow.appendChild(openWtBtn);
          }
          if (typeof shell.removeWorktree === "function" && wt.path !== shellState.cwd && !wt.bare) {
            const rmWtBtn = document.createElement("button");
            rmWtBtn.type = "button";
            rmWtBtn.className = "dsh-aside-mini-btn dsh-danger-btn";
            rmWtBtn.setAttribute("data-dsh-remove-worktree", wt.path);
            rmWtBtn.textContent = "Remove";
            rmWtBtn.onclick = () => {
              if (!window.confirm(`Remove worktree "${wt.path}"?`)) return;
              void shell
                .removeWorktree(wt.path, { cwd: shellState.cwd || undefined })
                .then(() =>
                  typeof shell.listWorktrees === "function"
                    ? shell.listWorktrees(shellState.cwd || undefined).then((worktrees) => {
                        if (Array.isArray(worktrees)) store.set({ worktrees });
                      })
                    : Promise.resolve()
                )
                .then(() => store.showToast(`Removed worktree ${basenameOf(wt.path)}`))
                .catch((err: unknown) => {
                  store.showToast(err instanceof Error ? err.message : "Failed to remove worktree");
                });
            };
            wtRow.appendChild(rmWtBtn);
          }
          aside.appendChild(wtRow);
        }
        if (typeof shell.createWorktree === "function") {
          const addWtBtn = document.createElement("button");
          addWtBtn.type = "button";
          addWtBtn.className = "dsh-outline-btn dsh-aside-wt-btn";
          addWtBtn.textContent = "New worktree";
          addWtBtn.onclick = () => {
            const name = window.prompt("Sibling worktree directory name:", "");
            if (!name || !name.trim()) return;
            void shell.createWorktree({ path: name.trim(), cwd: shellState.cwd || undefined }).then((res) => {
              store.set({ worktrees: res.worktrees || [] });
              store.showToast(`Created worktree ${name.trim()}`);
            }).catch((err: unknown) => {
              store.showToast(err instanceof Error ? err.message : "Failed to create worktree");
            });
          };
          aside.appendChild(addWtBtn);
        }
      }
      body.appendChild(aside);
    }

    const scroll = document.createElement("div");
    scroll.className = "dsh-chat-scroll";
    const col = document.createElement("div");
    col.className = "dsh-chat-column";

    if (isLoading && messages.length === 0) {
      const loadEl = document.createElement("div");
      loadEl.className = "dsh-loading-state";
      loadEl.setAttribute("data-dsh-loading-session", "true");
      loadEl.textContent = "Loading session…";
      col.appendChild(loadEl);
    }

    for (const msg of messages) {
      if (msg.kind === "shell") {
        const shCard = document.createElement("div");
        shCard.className = "dsh-shell-card";
        shCard.setAttribute("data-dsh-shell-card", "true");
        const lines = (msg.content || "").split("\n");
        const cmdLine = (lines[0] || "").replace(/^\$\s*/, "");
        const outBody = lines.slice(1).join("\n");
        const shHead = document.createElement("div");
        shHead.className = "dsh-shell-card-head";
        shHead.innerHTML = `<span class="dsh-shell-card-cmd">${svgIcon("terminal", 14)}<span>$ ${escapeHtml(cmdLine)}</span></span>`;
        const copyShBtn = document.createElement("button");
        copyShBtn.type = "button";
        copyShBtn.className = "dsh-tail-btn";
        copyShBtn.setAttribute("aria-label", "Copy shell output");
        copyShBtn.innerHTML = svgIcon("copy", 13);
        copyShBtn.onclick = () => {
          void navigator.clipboard?.writeText(msg.content || "");
          store.showToast("Shell output copied");
        };
        shHead.appendChild(copyShBtn);
        shCard.appendChild(shHead);
        if (outBody) {
          const outPre = document.createElement("pre");
          outPre.className = "dsh-shell-card-out";
          outPre.textContent = outBody;
          shCard.appendChild(outPre);
        }
        col.appendChild(shCard);
        continue;
      }
      if (msg.kind === "error") {
        const errRow = document.createElement("div");
        errRow.className = "dsh-error-row";
        errRow.innerHTML = `${svgIcon("warning", 15)}<span>${escapeHtml(msg.content || "Turn failed")}</span>`;
        col.appendChild(errRow);
        continue;
      }
      if (msg.kind === "retry" || msg.retry) {
        const retryRow = document.createElement("div");
        retryRow.className = "dsh-retry-row";
        const attempt = msg.retry?.attempt ?? 1;
        retryRow.innerHTML = `${svgIcon("clock", 14)}<span>Retrying (attempt ${attempt})${msg.retry?.message ? ` · ${escapeHtml(msg.retry.message)}` : ""}</span>`;
        col.appendChild(retryRow);
        continue;
      }
      if (msg.kind === "compaction") {
        const compRow = document.createElement("div");
        compRow.className = "dsh-divider-row";
        compRow.innerHTML = `<span class="dsh-divider-line"></span><span>Context compacted${msg.content ? `: ${escapeHtml(msg.content.slice(0, 60))}` : ""}</span><span class="dsh-divider-line"></span>`;
        col.appendChild(compRow);
        continue;
      }
      if (msg.kind === "notice" || msg.role === "system") {
        const divRow = document.createElement("div");
        divRow.className = "dsh-divider-row";
        divRow.innerHTML = `<span class="dsh-divider-line"></span><span>${escapeHtml(msg.content || "System context")}</span><span class="dsh-divider-line"></span>`;
        col.appendChild(divRow);
        continue;
      }

      if (msg.role === "user") {
        const uRow = document.createElement("div");
        uRow.className = "dsh-user-row";

        const bubble = document.createElement("div");
        bubble.className = "dsh-user-bubble";
        bubble.setAttribute("data-dsh-rounded", "");
        bubble.textContent = maskSecrets(msg.content || "");
        uRow.appendChild(bubble);

        const meta = document.createElement("div");
        meta.className = "dsh-user-meta";
        const t = formatClock(msg.timestamp);
        if (t) {
          const ts = document.createElement("span");
          ts.textContent = t;
          meta.appendChild(ts);
        }
        const copyBtn = document.createElement("button");
        copyBtn.type = "button";
        copyBtn.className = "dsh-tail-btn";
        copyBtn.setAttribute("aria-label", "Copy");
        copyBtn.innerHTML = svgIcon("copy", 13);
        copyBtn.onclick = () => {
          void navigator.clipboard?.writeText(msg.content || "");
          store.showToast("Copied to clipboard");
        };
        meta.appendChild(copyBtn);
        if (shellState.activeDurableId && msg.entryId && typeof shell.revertTurn === "function") {
          const revBtn = document.createElement("button");
          revBtn.type = "button";
          revBtn.className = "dsh-tail-btn";
          revBtn.setAttribute("data-dsh-revert-btn", "true");
          revBtn.setAttribute("aria-label", "Revert to this turn");
          revBtn.title = "Revert conversation to this turn";
          revBtn.innerHTML = svgIcon("branch", 13);
          revBtn.onclick = () => {
            void shell
              .revertTurn(shellState.activeDurableId!, msg.entryId!)
              .then(() => store.showToast("Reverted to turn"))
              .catch((err: unknown) => {
                store.showToast(err instanceof Error ? err.message : "Failed to revert turn");
              });
          };
          meta.appendChild(revBtn);
        }
        uRow.appendChild(meta);
        col.appendChild(uRow);
      } else {
        // Assistant turn: TurnProcess disclosure (no invented duration) + reasoning + tool calls + markdown + TurnTail
        const hasProcess = Boolean(msg.thinking) || (msg.toolCalls && msg.toolCalls.length > 0);
        if (hasProcess) {
          const defaultOpen = ui.collapseTiming === "manual" && ui.workDetails === "detailed";
          const turnExpanded = ui.expandedTurns[msg.id] ?? defaultOpen;
          const proc = document.createElement("div");
          proc.className = "dsh-turn-process";

          const disc = document.createElement("button");
          disc.type = "button";
          disc.className = "dsh-disclosure-row";
          const formatTurnDuration = (ms: number): string => {
            if (ms < 1000) return `${Math.round(ms)}ms`;
            // Upstream message-chrome.ts:54-64 (formatRunDuration)
            const total = Math.floor(ms / 1000);
            const hours = Math.floor(total / 3600);
            const minutes = Math.floor(total / 60) % 60;
            const seconds = total % 60;
            const parts: string[] = [];
            if (hours > 0) parts.push(`${hours}h`);
            if (total >= 60) parts.push(`${minutes}m`);
            parts.push(`${seconds}s`);
            return parts.join(" ");
          };
          const durLabel =
            typeof msg.durationMs === "number" && msg.durationMs > 0
              ? `Completed in ${formatTurnDuration(msg.durationMs)}`
              : "Completed";
          disc.innerHTML = `<span>${escapeHtml(durLabel)}</span>${svgIcon(turnExpanded ? "chevron-up" : "chevron-down", 13)}`;
          disc.onclick = () => {
            store.set({ expandedTurns: { ...ui.expandedTurns, [msg.id]: !turnExpanded } });
          };
          proc.appendChild(disc);

          if (turnExpanded) {
            if (msg.thinking) {
              const think = document.createElement("div");
              think.className = "dsh-reasoning-box";
              think.textContent = msg.thinking;
              proc.appendChild(think);
            }
            for (let i = 0; i < (msg.toolCalls || []).length; i++) {
              proc.appendChild(renderToolCard(msg.toolCalls![i], `${msg.id}-tc-${i}`, store));
            }
          }
          col.appendChild(proc);
        }

        const bodyEl = document.createElement("div");
        bodyEl.className = "dsh-assistant-body";
        bodyEl.innerHTML = renderMarkdownLite(msg.content || "", msg.id, store);
        bodyEl.querySelectorAll("[data-copy-code]").forEach((btn) => {
          (btn as HTMLButtonElement).onclick = () => {
            const code = btn.getAttribute("data-copy-code") || "";
            void navigator.clipboard?.writeText(code);
            store.showToast("Code copied");
          };
        });
        bodyEl.querySelectorAll("[data-wrap-key]").forEach((btn) => {
          (btn as HTMLButtonElement).onclick = () => {
            const k = btn.getAttribute("data-wrap-key") || "";
            const cur = ui.codeWrapByBlock[k] !== false;
            store.set({ codeWrapByBlock: { ...ui.codeWrapByBlock, [k]: !cur } });
          };
        });
        col.appendChild(bodyEl);

        // TurnTail: ONLY real actions (Copy, Fork when durableConversation+entryId exists) and real reported usage/cost
        const tail = document.createElement("div");
        tail.className = "dsh-turn-tail";

        const copyBtn = document.createElement("button");
        copyBtn.type = "button";
        copyBtn.className = "dsh-tail-btn";
        copyBtn.setAttribute("aria-label", "Copy");
        copyBtn.innerHTML = svgIcon("copy", 14);
        copyBtn.onclick = () => {
          void navigator.clipboard?.writeText(msg.content || "");
          store.showToast("Response copied");
        };
        tail.appendChild(copyBtn);

        if (msg.content && msg.content.trim()) {
          const quoteBtn = document.createElement("button");
          quoteBtn.type = "button";
          quoteBtn.className = "dsh-tail-btn";
          quoteBtn.setAttribute("data-dsh-quote-btn", "true");
          quoteBtn.setAttribute("aria-label", "Quote in composer");
          quoteBtn.title = "Quote selection or response into composer";
          quoteBtn.innerHTML = svgIcon("share", 14);
          quoteBtn.onclick = () => {
            const sel = (window.getSelection()?.toString() || "").trim();
            const snippet = sel || (msg.content || "").split("\n").slice(0, 4).join("\n").trim();
            if (!snippet) return;
            store.set({ pendingQuote: { messageId: msg.id || msg.entryId, text: snippet } });
            store.showToast("Quoted into composer");
          };
          tail.appendChild(quoteBtn);
        }

        if (shellState.activeDurableId && (msg.entryId || typeof shell.forkSession === "function")) {
          const forkBtn = document.createElement("button");
          forkBtn.type = "button";
          forkBtn.className = "dsh-tail-btn";
          forkBtn.setAttribute("aria-label", "Branch into a new conversation");
          forkBtn.innerHTML = svgIcon("branch", 14);
          forkBtn.onclick = () => {
            const p = typeof shell.forkSession === "function"
              ? shell.forkSession(shellState.activeDurableId!, msg.entryId)
              : shell.forkDurableConversation(shellState.activeDurableId!, msg.entryId!);
            void p.then((forked) => {
              if (forked) store.showToast("Branched conversation");
            }).catch((err: unknown) => {
              store.showToast(err instanceof Error ? err.message : "Failed to branch conversation");
            });
          };
          tail.appendChild(forkBtn);
        }
        if (msg.tokens && (typeof msg.tokens.input === "number" || typeof msg.tokens.output === "number")) {
          const tokCount = (msg.tokens.input || 0) + (msg.tokens.output || 0);
          const costText = typeof msg.cost === "number" && msg.cost > 0 ? ` · $${msg.cost.toFixed(4)}` : "";
          const usageSpan = document.createElement("span");
          usageSpan.dataset.dshUsage = "true";
          usageSpan.style.display = "inline-flex";
          usageSpan.style.alignItems = "center";
          usageSpan.style.gap = "4px";
          usageSpan.style.marginLeft = "6px";
          usageSpan.innerHTML = `${svgIcon("database", 13)}<span>Usage ${formatTokenShort(tokCount)} tok${escapeHtml(costText)}</span>`;
          tail.appendChild(usageSpan);
        }

        const t = formatClock(msg.timestamp);
        if (t) {
          const ts = document.createElement("span");
          ts.textContent = t;
          tail.appendChild(ts);
        }

        col.appendChild(tail);
      }
    }

    if (shellState.streaming) {
      const running = document.createElement("div");
      running.className = "dsh-running-bar";
      running.innerHTML = `<span class="dsh-pulse-dot"></span><span>Working…</span>`;
      col.appendChild(running);
    }

    scroll.appendChild(col);
    body.appendChild(scroll);
  }

  body.appendChild(renderComposer(shell, shellState, store, false));
  el.appendChild(body);
}
