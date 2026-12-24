// Chat transcript & composer rendering for the Hermes Desktop skin.
// Implements:
// - Sticky user bubbles, inter-agent inbound notices, inline stop button
// - Assistant markdown prose, code blocks, GFM tables, response action bar
// - Thinking/Reasoning accordion disclosure
// - Quiet scaffold rows for folded consecutive read/search tool runs (`Explored N files`)
// - Tool card variants: file edit diff (+N/-M), terminal/command, web/browser, memory-legendary, generic
// - System slash output, steer note, background result, content refused, structured ErrorCard
// - PendingApprovalStack (Allow once, Session, Always, Deny + keyboard shortcuts)
// - Composer dock: collapsible status stack, prompt queue, attachment chips, model & reasoning pills,
//   @ / trigger completions, Up/Down prompt history, Esc cancel, send/stop/queue morphing.

import { escapeHtml, type ChatMessage, type PiGRoamShell, type ShellState } from "@pig-roam/app/v1/web";
import { EMOJI_TRIGGER_RE, getCachedEmojiIndex, loadEmojiIndex, searchEmojiIndex } from "./emoji";
import { ICONS } from "./icons";
import type { HermesStore } from "./state";

const READ_SEARCH_TOOLS = new Set([
  "read",
  "read_file",
  "list_files",
  "search_files",
  "glob",
  "grep",
  "web_search",
  "web_extract",
  "session_search_recall",
]);

const EDIT_TOOLS = new Set(["edit", "edit_file", "write", "write_file", "patch", "apply_patch"]);
const TERMINAL_TOOLS = new Set(["bash", "terminal", "execute_code", "shell", "run_command"]);
const MEMORY_TOOLS = new Set(["memory", "memory_write", "save_memory", "skill_write"]);

function toolVariant(name: string): "edit" | "terminal" | "memory" | "web" | "explore" | "generic" {
  const n = name.toLowerCase();
  if (EDIT_TOOLS.has(n)) return "edit";
  if (TERMINAL_TOOLS.has(n)) return "terminal";
  if (MEMORY_TOOLS.has(n) || n.includes("memory")) return "memory";
  if (n.startsWith("browser_") || n.startsWith("web_")) return "web";
  if (READ_SEARCH_TOOLS.has(n)) return "explore";
  return "generic";
}

function toolRawInput(tc: { input?: string; args?: string }): string {
  return tc.input || tc.args || "";
}

function toolRawOutput(tc: { output?: string; result?: string }): string {
  return tc.output || tc.result || "";
}

function summarizeToolCall(tc: { name: string; input?: string; args?: string }): string {
  const n = tc.name.toLowerCase();
  const raw = toolRawInput(tc);
  let target = "";
  if (raw) {
    try {
      const parsed = JSON.parse(raw);
      target = parsed.command || parsed.path || parsed.file_path || parsed.query || parsed.pattern || parsed.url || "";
    } catch {
      target = raw.slice(0, 72);
    }
  }
  const clean = String(target).replace(/\s+/g, " ").trim();
  const short = clean.length > 68 ? clean.slice(0, 65) + "…" : clean;
  if (TERMINAL_TOOLS.has(n)) return short ? `Ran ${short}` : "Ran command";
  if (EDIT_TOOLS.has(n)) return short ? `Edited ${short}` : "Edited file";
  if (READ_SEARCH_TOOLS.has(n)) return short ? `Explored ${short}` : "Explored file";
  return short ? `${tc.name} · ${short}` : tc.name;
}

function renderInlineMarkdown(raw: string): string {
  return escapeHtml(raw)
    .replace(/`([^`]+)`/g, "<code>$1</code>")
    .replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>")
    .replace(/\*([^*]+)\*/g, "<em>$1</em>")
    .replace(
      /\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g,
      '<a href="$2" target="_blank" rel="noopener" class="hd-link">$1</a>'
    );
}

function highlightCode(raw: string): string {
  const escaped = escapeHtml(raw);
  return escaped.replace(
    /(\/\/[^\n]*|&quot;(?:[^&]|&(?!quot;))*&quot;|&#39;(?:[^&]|&(?!#39;))*&#39;|\b(package)\s+([a-zA-Z_]\w*)|\b(func)\s+([a-zA-Z_]\w*)|\b(?:import|return|const|let|var|if|else|for|range|type|struct|interface|async|await|export|default|from|true|false|nil|null)\b|\b([a-zA-Z_]\w*)(?=\()|\b\d+(?:\.\d+)?\b)/g,
    (m, _all, pkgKw, pkgName, fnKw, fnName, callName) => {
      if (pkgKw && pkgName) return `<span class="hd-tok-kw">${pkgKw}</span> <span class="hd-tok-pkg">${pkgName}</span>`;
      if (fnKw && fnName) return `<span class="hd-tok-kw">${fnKw}</span> <span class="hd-tok-fn">${fnName}</span>`;
      if (callName) return `<span class="hd-tok-fn">${callName}</span>`;
      if (m.startsWith("//")) return `<span class="hd-tok-cmt">${m}</span>`;
      if (m.startsWith("&quot;") || m.startsWith("&#39;")) return `<span class="hd-tok-str">${m}</span>`;
      if (/^\d/.test(m)) return `<span class="hd-tok-num">${m}</span>`;
      return `<span class="hd-tok-kw">${m}</span>`;
    }
  );
}

function renderSimpleMarkdown(raw: string): string {
  const text = String(raw || "");
  if (!text) return "";
  const blocks: string[] = [];
  const placeholder = (i: number) => `@@CODE_BLOCK_${i}@@`;
  const stripped = text.replace(/```([a-zA-Z0-9_-]*)\n([\s\S]*?)```/g, (_m, lang, code) => {
    const idx = blocks.length;
    blocks.push(
      `<pre data-lang="${escapeHtml(lang || "text")}"><code>${highlightCode(code.replace(/\n$/, ""))}</code></pre>`
    );
    return placeholder(idx);
  });

  const paragraphs = stripped.split(/\n{2,}/).map((para) => {
    const trimmed = para.trim();
    if (!trimmed) return "";
    if (/^@@CODE_BLOCK_\d+@@$/.test(trimmed)) return trimmed;
    if (trimmed.includes("|") && trimmed.split("\n").length >= 2 && /^\|?[\s:-]+\|/.test(trimmed.split("\n")[1])) {
      const rows = trimmed.split("\n").filter((r) => r.trim());
      const headers = rows[0].split("|").map((c) => c.trim()).filter(Boolean);
      const bodyRows = rows.slice(2).map((r) => r.split("|").map((c) => c.trim()).filter(Boolean));
      return `<div class="hd-table-wrap"><table class="hd-md-table"><thead><tr>${headers
        .map((h) => `<th>${renderInlineMarkdown(h)}</th>`)
        .join("")}</tr></thead><tbody>${bodyRows
        .map((cols) => `<tr>${cols.map((c) => `<td>${renderInlineMarkdown(c)}</td>`).join("")}</tr>`)
        .join("")}</tbody></table></div>`;
    }
    return `<p>${renderInlineMarkdown(trimmed).replace(/\n/g, "<br>")}</p>`;
  });

  let joined = paragraphs.filter(Boolean).join("");
  blocks.forEach((b, idx) => {
    joined = joined.replace(placeholder(idx), b);
  });
  return joined;
}

function renderToolOutputBody(
  tc: { name: string; input?: string; args?: string; output?: string; result?: string; status?: string },
  variant: string,
  hideDiffs: boolean
): string {
  const rawIn = toolRawInput(tc);
  const out = toolRawOutput(tc);
  if (variant === "edit" && !hideDiffs && (out.includes("\n+") || out.includes("\n-") || out.startsWith("+") || out.startsWith("-") || (rawIn && rawIn.includes("old")))) {
    const lines = (out || rawIn).split("\n").slice(0, 80);
    const diffHtml = lines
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
    return `<div class="hd-tool-section-lbl">Diff</div>${diffHtml}`;
  }
  const sections: string[] = [];
  if (rawIn) {
    let prettyIn = rawIn;
    try {
      const parsed = JSON.parse(rawIn);
      if (parsed && typeof parsed === "object") prettyIn = JSON.stringify(parsed, null, 2);
    } catch {}
    sections.push(`<div class="hd-tool-section-lbl">Arguments</div><div>${escapeHtml(prettyIn)}</div>`);
  }
  if (out) {
    const lbl = tc.status === "err" || tc.status === "error" ? "Error" : variant === "terminal" ? "Output" : "Result";
    sections.push(`<div class="hd-tool-section-lbl">${lbl}</div><div>${escapeHtml(out)}</div>`);
  }
  return sections.join("<div class=\"hd-mt-8\"></div>") || "<span>(no output)</span>";
}

function sendToCurrentSession(
  shell: PiGRoamShell,
  shellState: ShellState,
  store: HermesStore,
  text: string,
  extra?: {
    attachments?: Array<{ id?: string; name?: string; path?: string; mime?: string }>;
    contextSnippets?: Array<{ path: string; startLine?: number; endLine?: number; text: string }>;
    quote?: { messageId?: string; text: string };
  }
): void {
  shell
    .sendPrompt(text, {
      harness: shellState.activeHarness,
      model: shellState.activeModel,
      cwd: shellState.cwd,
      durableConversationId: shellState.activeDurableId || undefined,
      interactive: true,
      attachments: extra?.attachments?.length ? extra.attachments : undefined,
      contextSnippets: extra?.contextSnippets?.length ? extra.contextSnippets : undefined,
      quote: extra?.quote,
    })
    .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
}
export function renderChatPane(
  container: HTMLElement,
  shell: PiGRoamShell,
  shellState: ShellState,
  store: HermesStore
): void {
  const s = store.get();
  container.innerHTML = "";
  container.className = "hd-chat-pane";
  container.setAttribute("data-hermes-chat", "1");

  // Optional Find-in-page bar (Cmd+F)
  if (s.findBarOpen) {
    const findBar = document.createElement("div");
    findBar.className = "hd-find-bar";
    findBar.setAttribute("data-hermes-find-bar", "1");
    const inp = document.createElement("input");
    inp.type = "text";
    inp.className = "hd-search-input";
    inp.style.width = "180px";
    inp.placeholder = "Find in transcript…";
    inp.value = s.findQuery;
    inp.oninput = () => store.set({ findQuery: inp.value });
    inp.onkeydown = (e) => {
      if (e.key === "Escape") store.set({ findBarOpen: false, findQuery: "" });
    };
    const matchCount = s.findQuery.trim()
      ? shellState.messages.filter((m) =>
          (m.content || "").toLowerCase().includes(s.findQuery.trim().toLowerCase())
        ).length
      : 0;
    const countSpan = document.createElement("span");
    countSpan.style.cssText = "font-size:0.6875rem;color:var(--ui-text-tertiary);";
    countSpan.textContent = s.findQuery.trim() ? `${matchCount} match${matchCount === 1 ? "" : "es"}` : "";
    const closeBtn = document.createElement("button");
    closeBtn.type = "button";
    closeBtn.className = "hd-icon-btn";
    closeBtn.innerHTML = ICONS.close(12);
    closeBtn.onclick = () => store.set({ findBarOpen: false, findQuery: "" });
    findBar.append(inp, countSpan, closeBtn);
    container.appendChild(findBar);
    setTimeout(() => inp.focus(), 0);
  }

  // Transcript scroll viewport
  const scroll = document.createElement("div");
  scroll.className = "hd-transcript-scroll";
  scroll.setAttribute("data-hermes-transcript", "1");

  const threadCol = document.createElement("div");
  threadCol.className = "hd-thread-col";

  // Fork lineage banner when viewing a forked conversation (ShellState.parentSessionId)
  if (shellState.parentSessionId) {
    const parentBanner = document.createElement("div");
    parentBanner.className = "hd-system-note";
    parentBanner.setAttribute("data-hermes-parent-session", shellState.parentSessionId);
    parentBanner.innerHTML = `${ICONS.gitBranch(12)}<span>Branched from session <code>${escapeHtml(shellState.parentSessionId.slice(0, 12))}</code></span>`;
    const jumpBtn = document.createElement("button");
    jumpBtn.type = "button";
    jumpBtn.className = "hd-btn";
    jumpBtn.textContent = "Open parent";
    jumpBtn.onclick = () => {
      void shell.selectDurableConversation(shellState.parentSessionId!);
    };
    parentBanner.appendChild(jumpBtn);
    threadCol.appendChild(parentBanner);
  }

  const messages = shellState.messages || [];
  // Ported from upstream thread/index.tsx:202-204 (`loading === 'session' && <CenteredThreadSpinner />`)
  if (shellState.loadingSession) {
    const loadingEl = document.createElement("div");
    loadingEl.className = "hd-empty-intro";
    loadingEl.setAttribute("data-hermes-loading-session", "1");
    loadingEl.innerHTML = `<span class="hd-spin-dim">⠋</span><p class="hd-empty-sub">Loading session…</p>`;
    threadCol.appendChild(loadingEl);
  } else if (messages.length === 0) {
    // Upstream Intro hero (`components/chat/intro.tsx:161-184`) using PiG's own name & honest copy.
    const empty = document.createElement("div");
    empty.className = "hd-empty-intro";
    empty.setAttribute("data-hermes-empty", "1");
    empty.innerHTML = `<p class="hd-empty-wordmark">PIG AGENT</p><p class="hd-empty-sub">Search the workspace, edit files, and run commands. Send a goal or file path to begin.</p>`;
    threadCol.appendChild(empty);
  } else {
    const queryLower = s.findBarOpen && s.findQuery.trim() ? s.findQuery.trim().toLowerCase() : "";
    const matching = queryLower
      ? messages.filter((m) => (m.content || "").toLowerCase().includes(queryLower))
      : messages;
    const budget = s.transcriptRenderLimit || 60;
    const hiddenCount = Math.max(0, matching.length - budget);
    if (hiddenCount > 0) {
      const olderBtn = document.createElement("button");
      olderBtn.type = "button";
      olderBtn.className = "hd-btn";
      olderBtn.setAttribute("data-hermes-load-older", "1");
      olderBtn.textContent = `Show earlier (${hiddenCount} hidden)`;
      olderBtn.onclick = () => store.set({ transcriptRenderLimit: budget + 60 });
      threadCol.appendChild(olderBtn);
    }
    const visibleMsgs = hiddenCount > 0 ? matching.slice(hiddenCount) : matching;
    for (let i = 0; i < visibleMsgs.length; i++) {
      const msg = visibleMsgs[i];
      threadCol.appendChild(renderMessageItem(msg, hiddenCount + i, shell, shellState, store));
    }
  }

  // Streaming / Loading indicator
  if (shellState.streaming) {
    const loading = document.createElement("div");
    loading.className = "hd-scaffold-row";
    loading.setAttribute("data-hermes-loading", "1");
    loading.innerHTML = `${ICONS.sparkles(13)}<span>Agent is working…</span>`;
    threadCol.appendChild(loading);
  }

  scroll.appendChild(threadCol);
  container.appendChild(scroll);

  // Scroll-to-bottom floating pill when scrolled up
  const scrollBtn = document.createElement("button");
  scrollBtn.type = "button";
  scrollBtn.className = "hd-scroll-bottom-btn";
  scrollBtn.setAttribute("data-hermes-scroll-bottom", "1");
  scrollBtn.style.display = "none";
  scrollBtn.innerHTML = `${ICONS.arrowDown(12)}<span>Scroll to bottom</span>`;
  scrollBtn.onclick = () => {
    scroll.scrollTop = scroll.scrollHeight;
    scrollBtn.style.display = "none";
  };
  scroll.onscroll = () => {
    const dist = scroll.scrollHeight - scroll.scrollTop - scroll.clientHeight;
    scrollBtn.style.display = dist > 80 ? "inline-flex" : "none";
  };
  container.appendChild(scrollBtn);
  // Timeline navigation rail (one dot per user turn when >= 2 user turns)
  const userTurns = Array.from(threadCol.querySelectorAll<HTMLElement>('.hd-user-turn[data-role="user"]'));
  if (userTurns.length >= 2) {
    const rail = document.createElement("nav");
    rail.className = "hd-timeline-rail";
    rail.setAttribute("data-hermes-timeline-rail", "1");
    rail.setAttribute("aria-label", "Conversation timeline");
    userTurns.forEach((turnEl, idx) => {
      const dot = document.createElement("button");
      dot.type = "button";
      dot.className = "hd-timeline-dot";
      dot.title = `Turn ${idx + 1}`;
      dot.onclick = () => turnEl.scrollIntoView({ behavior: "smooth", block: "start" });
      rail.appendChild(dot);
    });
    container.appendChild(rail);
  }

  // Drag-and-drop file/text overlay onto chat pane
  const dropOverlay = document.createElement("div");
  dropOverlay.className = "hd-drop-overlay";
  dropOverlay.setAttribute("data-hermes-drop-overlay", "1");
  dropOverlay.textContent = "Drop file path or text to attach";
  container.appendChild(dropOverlay);
  container.ondragover = (e) => {
    e.preventDefault();
    dropOverlay.setAttribute("data-active", "true");
  };
  container.ondragleave = (e) => {
    if (!container.contains(e.relatedTarget as Node | null)) {
      dropOverlay.setAttribute("data-active", "false");
    }
  };
  container.ondrop = (e) => {
    e.preventDefault();
    dropOverlay.setAttribute("data-active", "false");
    const droppedText = e.dataTransfer?.getData("text/plain")?.trim();
    const files = e.dataTransfer?.files;
    if (files && files.length > 0) {
      const list = Array.from(files);
      if (typeof shell.uploadAttachment === "function") {
        void Promise.all(
          list.map(async (f) => {
            const res = await shell.uploadAttachment(f);
            return {
              id: res.id,
              kind: "uploaded" as const,
              label: res.name || f.name,
              value: res.path,
              path: res.path,
              mime: res.mime,
              size: res.size,
            };
          })
        )
          .then((uploaded) => {
            store.set({ attachments: [...store.get().attachments, ...uploaded] });
            store.notify(`Attached ${uploaded.length} file${uploaded.length === 1 ? "" : "s"}`);
          })
          .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
      } else {
        const added = list.map((f, i) => ({
          id: `${Date.now()}-${i}`,
          kind: "file" as const,
          label: `@${f.name}`,
          value: f.name,
        }));
        store.set({ attachments: [...store.get().attachments, ...added] });
      }
    } else if (droppedText) {
      store.set({ draft: store.get().draft ? `${store.get().draft}\n${droppedText}` : droppedText });
    }
  };

  // Pending Approval / Clarify / Form Stack wired strictly to live PiGRoamShell interactive API
  const shellPending =
    typeof shell.getPendingRequests === "function"
      ? shell.getPendingRequests()
      : shellState.pendingRequests || [];
  if (shellPending.length > 0) {
    const stack = document.createElement("section");
    stack.className = "hd-approval-stack";
    stack.setAttribute("data-hermes-approval-stack", "1");

    for (const req of shellPending) {
      const card = document.createElement("div");
      card.className = req.kind === "approval" ? "hd-approval-card" : "hd-clarify-card";
      card.setAttribute("data-request-id", req.id);
      card.setAttribute("data-request-kind", req.kind);

      const titleText = req.title || (req.kind === "approval" ? `Approve ${req.toolName || "action"}` : "Input requested");
      const detailText = req.prompt || req.toolArgs || "";
      card.innerHTML = `
        <div class="hd-card-hdr">
          ${req.kind === "approval" ? ICONS.shield(14) : ICONS.message(14)}
          <span>${escapeHtml(titleText)}</span>
        </div>
        ${detailText ? `<pre class="hd-card-pre">${escapeHtml(detailText)}</pre>` : ""}
      `;

      if (req.kind === "approval") {
        const reasonInput = document.createElement("input");
        reasonInput.type = "text";
        reasonInput.className = "hd-search-input";
        reasonInput.style.cssText =
          "border:1px solid var(--dt-border);border-radius:4px;padding:4px 8px;background:var(--dt-input);font-size:0.72rem;";
        reasonInput.placeholder = "Optional deny reason (max 500 chars)…";
        reasonInput.maxLength = 500;

        const actions = document.createElement("div");
        actions.className = "hd-approval-actions";
        for (const [label, choice, cls] of [
          ["Allow once", "once", "hd-btn hd-btn-primary"],
          ["Allow session", "session", "hd-btn"],
          ["Always", "always", "hd-btn"],
          ["Deny", "deny", "hd-btn hd-btn-danger"],
        ] as const) {
          const b = document.createElement("button");
          b.type = "button";
          b.className = cls;
          b.textContent = label;
          b.onclick = () => {
            shell
              .respondApproval(req.id, choice, choice === "deny" ? reasonInput.value.trim() || undefined : undefined)
              .then(() => store.notify(`Approval sent: ${choice}`))
              .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
          };
          actions.appendChild(b);
        }
        card.append(reasonInput, actions);
      } else if (req.kind === "clarify" || req.kind === "question") {
        const actions = document.createElement("div");
        actions.className = "hd-approval-actions";
        for (const opt of req.options || []) {
          const b = document.createElement("button");
          b.type = "button";
          b.className = "hd-btn";
          b.textContent = opt.label;
          b.onclick = () => {
            shell
              .respondClarify(req.id, opt.id || opt.label)
              .then(() => store.notify(`Answered: ${opt.label}`))
              .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
          };
          actions.appendChild(b);
        }
        const freeInput = document.createElement("input");
        freeInput.type = "text";
        freeInput.className = "hd-search-input";
        freeInput.style.cssText =
          "border:1px solid var(--dt-border);border-radius:4px;padding:4px 8px;background:var(--dt-input);font-size:0.72rem;flex:1;";
        freeInput.placeholder = "Type your answer…";
        const submitClarify = () => {
          const val = freeInput.value.trim();
          if (!val) return;
          shell
            .respondClarify(req.id, val)
            .then(() => store.notify("Clarification sent"))
            .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
        };
        freeInput.onkeydown = (e) => {
          if (e.key === "Enter") submitClarify();
        };
        const sendAns = document.createElement("button");
        sendAns.type = "button";
        sendAns.className = "hd-btn hd-btn-primary";
        sendAns.textContent = "Submit";
        sendAns.onclick = submitClarify;
        const skipBtn = document.createElement("button");
        skipBtn.type = "button";
        skipBtn.className = "hd-btn";
        skipBtn.textContent = "Skip";
        skipBtn.onclick = () => {
          shell
            .cancelRequest(req.id)
            .then(() => store.notify("Request cancelled"))
            .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
        };
        actions.append(freeInput, sendAns, skipBtn);
        card.appendChild(actions);
      } else {
        const formInput = document.createElement("input");
        formInput.type = "text";
        formInput.className = "hd-search-input";
        formInput.style.cssText =
          "border:1px solid var(--dt-border);border-radius:4px;padding:4px 8px;background:var(--dt-input);font-size:0.72rem;";
        formInput.placeholder = "Enter JSON or value…";
        const actions = document.createElement("div");
        actions.className = "hd-approval-actions";
        const submitForm = document.createElement("button");
        submitForm.type = "button";
        submitForm.className = "hd-btn hd-btn-primary";
        submitForm.textContent = "Submit Form";
        submitForm.onclick = () => {
          let vals: Record<string, unknown> = { value: formInput.value };
          try {
            const parsed = JSON.parse(formInput.value);
            if (parsed && typeof parsed === "object") vals = parsed as Record<string, unknown>;
          } catch {}
          shell
            .respondForm(req.id, vals)
            .then(() => store.notify("Form submitted"))
            .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
        };
        const cancelBtn = document.createElement("button");
        cancelBtn.type = "button";
        cancelBtn.className = "hd-btn";
        cancelBtn.textContent = "Cancel";
        cancelBtn.onclick = () => {
          shell
            .cancelRequest(req.id)
            .then(() => store.notify("Request cancelled"))
            .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
        };
        actions.append(submitForm, cancelBtn);
        card.append(formInput, actions);
      }
      stack.appendChild(card);
    }
    container.appendChild(stack);
  }
  // Composer Dock
  container.appendChild(renderComposerDock(shell, shellState, store));

  // Keep transcript scrolled to bottom on new messages
  requestAnimationFrame(() => {
    scroll.scrollTop = scroll.scrollHeight;
  });
}

function renderMessageItem(
  msg: ChatMessage,
  idx: number,
  shell: PiGRoamShell,
  shellState: ShellState,
  store: HermesStore
): HTMLElement {
  const s = store.get();

  // Direct local shell execution message (kind === "shell")
  if (msg.kind === "shell") {
    const card = document.createElement("div");
    card.className = "hd-shell-card";
    card.setAttribute("data-hermes-shell-card", "1");
    const lines = (msg.content || "").split("\n");
    const cmdLine = (lines[0] || "").replace(/^\$\s*/, "");
    const outBody = lines.slice(1).join("\n");
    const hdr = document.createElement("div");
    hdr.className = "hd-shell-card-hdr";
    hdr.innerHTML = `<span class="hd-shell-card-cmd">${ICONS.terminal(12)}<span>$ ${escapeHtml(cmdLine)}</span></span>`;
    const copySh = document.createElement("button");
    copySh.type = "button";
    copySh.className = "hd-icon-btn";
    copySh.title = "Copy shell output";
    copySh.innerHTML = ICONS.copy(12);
    copySh.onclick = () => {
      navigator.clipboard?.writeText(msg.content || "").catch(() => {});
      store.notify("Copied shell output");
    };
    hdr.appendChild(copySh);
    card.appendChild(hdr);
    if (outBody) {
      const pre = document.createElement("pre");
      pre.className = "hd-shell-card-out";
      pre.textContent = outBody;
      card.appendChild(pre);
    }
    return card;
  }

  // System, error, retry, compaction, notice messages
  if (msg.role === "system" || msg.kind === "error" || msg.kind === "retry" || msg.kind === "compaction" || msg.kind === "notice") {
    const isErr = msg.kind === "error" || /error|failed|exception|rate.?limit/i.test(msg.content);
    if (isErr) {
      const card = document.createElement("div");
      card.className = "hd-error-card";
      card.setAttribute("data-hermes-error-card", "1");
      card.innerHTML = `
        <div class="hd-card-hdr-err">
          ${ICONS.alert(14)}<span>Turn error</span>
        </div>
        <div>${escapeHtml(msg.content)}</div>
      `;
      const row = document.createElement("div");
      row.style.cssText = "display:flex;gap:6px;margin-top:2px;";
      const retryBtn = document.createElement("button");
      retryBtn.type = "button";
      retryBtn.className = "hd-btn";
      retryBtn.textContent = "Retry";
      retryBtn.setAttribute("data-hermes-error-retry", "1");
      retryBtn.onclick = () => {
        const lastUser = [...shellState.messages].reverse().find((m) => m.role === "user");
        if (lastUser) sendToCurrentSession(shell, shellState, store, lastUser.content);
      };
      const switchModelBtn = document.createElement("button");
      switchModelBtn.type = "button";
      switchModelBtn.className = "hd-btn";
      switchModelBtn.textContent = "Switch model";
      switchModelBtn.onclick = () => store.set({ overlay: "model-picker" });
      row.append(retryBtn, switchModelBtn);
      card.appendChild(row);
      return card;
    }
    const note = document.createElement("div");
    note.className = "hd-system-note";
    note.setAttribute("data-role", "system");
    note.innerHTML = `${ICONS.compass(13)}<div>${renderSimpleMarkdown(msg.content)}</div>`;
    return note;
  }

  // Sticky user message bar (matches upstream full-width bar; no timestamp or Edit link at rest)
  if (msg.role === "user") {
    const wrap = document.createElement("div");
    wrap.className = "hd-user-turn";
    wrap.setAttribute("data-role", "user");
    wrap.setAttribute("data-message-id", msg.id || String(idx));

    const bubble = document.createElement("div");
    bubble.className = "hd-user-bubble";

    const body = document.createElement("div");
    body.className = "hd-prose";
    body.innerHTML = renderSimpleMarkdown(msg.content);
    bubble.appendChild(body);

    if (shellState.streaming && idx === shellState.messages.length - 1) {
      const stopBtn = document.createElement("button");
      stopBtn.type = "button";
      stopBtn.className = "hd-icon-btn";
      stopBtn.style.alignSelf = "flex-end";
      stopBtn.title = "Stop turn";
      stopBtn.innerHTML = `${ICONS.stop(11)}<span>Stop</span>`;
      stopBtn.onclick = () => {
        shell.stopRun(shellState.activeRunId || undefined).catch((err) => store.notify(String(err), "error"));
      };
      bubble.appendChild(stopBtn);
    }

    wrap.appendChild(bubble);
    return wrap;
  }

  // Assistant turn: optional thinking disclosure + folded tool scaffold rows + markdown prose + action bar
  const turn = document.createElement("div");
  turn.className = "hd-assistant-turn";
  turn.setAttribute("data-role", "assistant");
  turn.setAttribute("data-message-id", msg.id || String(idx));

  // 1. Thinking/Reasoning disclosure (upstream label: "Thought ›")
  if (msg.thinking && s.showReasoning) {
    const thinkKey = `think:${msg.id || idx}`;
    const isOpen = Boolean(s.expandedThinking[thinkKey]);
    const wrap = document.createElement("div");
    wrap.className = "hd-scaffold-group";
    const row = document.createElement("button");
    row.type = "button";
    row.className = "hd-scaffold-row";
    row.setAttribute("aria-expanded", String(isOpen));
    row.innerHTML = `<span>${msg.streaming ? "Thinking…" : "Thought"}</span>${isOpen ? ICONS.chevronDown(11) : ICONS.chevronRight(11)}`;
    row.onclick = () =>
      store.set({ expandedThinking: { ...store.get().expandedThinking, [thinkKey]: !isOpen } });
    wrap.appendChild(row);
    if (isOpen) {
      const pre = document.createElement("div");
      pre.className = "hd-tool-body";
      pre.style.border = "1px solid var(--ui-stroke-tertiary)";
      pre.style.borderRadius = "5px";
      pre.textContent = msg.thinking;
      wrap.appendChild(pre);
    }
    turn.appendChild(wrap);
  }

  // 2. Tool calls with quiet scaffold folding for consecutive read/search calls
  if (msg.toolCalls && msg.toolCalls.length > 0 && s.showToolActivity) {
    const groupWrap = document.createElement("div");
    groupWrap.className = "hd-scaffold-group";
    let tIdx = 0;
    while (tIdx < msg.toolCalls.length) {
      const tc = msg.toolCalls[tIdx];
      const variant = toolVariant(tc.name);

      // Fold consecutive explore (read/search) tool calls into one quiet summary row
      if (variant === "explore") {
        let end = tIdx;
        while (end < msg.toolCalls.length && toolVariant(msg.toolCalls[end].name) === "explore") {
          end++;
        }
        const count = end - tIdx;
        if (count >= 2) {
          const groupKey = `grp:${msg.id || idx}:${tIdx}`;
          const open = Boolean(s.expandedGroups[groupKey]);
          const summaryRow = document.createElement("button");
          summaryRow.type = "button";
          summaryRow.className = "hd-scaffold-row";
          summaryRow.setAttribute("data-hermes-tool-group", "1");
          summaryRow.innerHTML = `<span>Explored ${count} files</span>`;
          summaryRow.onclick = () =>
            store.set({ expandedGroups: { ...store.get().expandedGroups, [groupKey]: !open } });
          groupWrap.appendChild(summaryRow);
          if (open) {
            for (let k = tIdx; k < end; k++) {
              groupWrap.appendChild(renderSingleToolCard(msg.toolCalls[k], `${msg.id || idx}:${k}`, store));
            }
          }
          tIdx = end;
          continue;
        }
      }

      groupWrap.appendChild(renderSingleToolCard(tc, `${msg.id || idx}:${tIdx}`, store));
      tIdx++;
    }
    turn.appendChild(groupWrap);
  }

  // 3. Markdown prose
  if (msg.content) {
    const prose = document.createElement("div");
    prose.className = "hd-prose";
    prose.innerHTML = renderSimpleMarkdown(msg.content);
    turn.appendChild(prose);
  }

  // 3b. ChangedFilesCard summary at bottom of settled turn when edit tools ran
  const editedFiles = (msg.toolCalls || [])
    .filter((tc) => toolVariant(tc.name) === "edit")
    .map((tc) => {
      let p = tc.name;
      const rawIn = toolRawInput(tc as { input?: string; args?: string });
      if (rawIn) {
        try {
          const parsed = JSON.parse(rawIn);
          p = parsed.path || parsed.file_path || p;
        } catch {}
      }
      const lines = toolRawOutput(tc as { output?: string; result?: string }).split("\n");
      const adds = tc.diffStats?.additions ?? lines.filter((l) => l.startsWith("+") && !l.startsWith("+++")).length;
      const dels = tc.diffStats?.deletions ?? lines.filter((l) => l.startsWith("-") && !l.startsWith("---")).length;
      return { path: String(p), adds, dels };
    });
  if (!msg.streaming && editedFiles.length > 0 && idx === shellState.messages.length - 1 && shellState.gitDiff?.trim()) {
    const cf = document.createElement("div");
    cf.className = "hd-changed-files-card";
    cf.setAttribute("data-hermes-changed-files", "1");
    cf.innerHTML = `<div class="hd-bold-sec">Changed files (${editedFiles.length})</div>`;
    for (const f of editedFiles) {
      const row = document.createElement("button");
      row.type = "button";
      row.className = "hd-file-row";
      row.innerHTML = `${ICONS.file(12)}<span class="hd-trunc-flex">${escapeHtml(f.path)}</span><span class="hd-mono-add">+${f.adds}</span><span class="hd-mono-del">-${f.dels}</span>`;
      row.onclick = () => store.set({ rightOpen: true, rightTab: "review" });
      cf.appendChild(row);
    }
    turn.appendChild(cf);
  }
  // 4. Assistant message action bar (Copy, Regenerate, Fork)
  if (!msg.streaming) {
    const actions = document.createElement("div");
    actions.className = "hd-msg-actions";

    const copyBtn = document.createElement("button");
    copyBtn.type = "button";
    copyBtn.className = "hd-icon-btn";
    copyBtn.title = "Copy response";
    copyBtn.innerHTML = `${ICONS.copy(12)}<span>Copy</span>`;
    copyBtn.onclick = () => {
      navigator.clipboard?.writeText(msg.content || "").catch(() => {});
      store.notify("Copied response to clipboard");
    };
    actions.appendChild(copyBtn);

    if (msg.content && msg.content.trim()) {
      const quoteBtn = document.createElement("button");
      quoteBtn.type = "button";
      quoteBtn.className = "hd-icon-btn";
      quoteBtn.setAttribute("data-hermes-quote-btn", "1");
      quoteBtn.title = "Quote in composer";
      quoteBtn.innerHTML = `${ICONS.message(12)}<span>Quote</span>`;
      quoteBtn.onclick = () => {
        store.set({ quote: { messageId: msg.id, text: msg.content.slice(0, 600) } });
        const ta = document.querySelector<HTMLTextAreaElement>('[data-hermes-composer-input="1"]');
        ta?.focus();
      };
      actions.appendChild(quoteBtn);
    }

    if (shellState.activeDurableId && msg.entryId) {
      const regenBtn = document.createElement("button");
      regenBtn.type = "button";
      regenBtn.className = "hd-icon-btn";
      regenBtn.title = "Regenerate (revert turn and resend)";
      regenBtn.innerHTML = `${ICONS.refresh(12)}<span>Regenerate</span>`;
      regenBtn.onclick = () => {
        const prevUser = shellState.messages.slice(0, idx).reverse().find((m) => m.role === "user");
        if (!prevUser) return;
        shell
          .revertTurn(shellState.activeDurableId!, msg.entryId!)
          .then((forked) =>
            shell.sendPrompt(prevUser.content, {
              harness: shellState.activeHarness,
              model: shellState.activeModel,
              cwd: shellState.cwd,
              durableConversationId: forked?.id || shellState.activeDurableId || undefined,
              interactive: true,
            })
          )
          .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
      };
      actions.appendChild(regenBtn);
    }
    if (shellState.activeDurableId && msg.entryId) {
      const forkBtn = document.createElement("button");
      forkBtn.type = "button";
      forkBtn.className = "hd-icon-btn";
      forkBtn.setAttribute("data-hermes-fork-btn", "1");
      forkBtn.title = "Branch in new chat";
      forkBtn.innerHTML = `${ICONS.gitBranch(12)}<span>Branch</span>`;
      forkBtn.onclick = () => {
        const forkFn = typeof shell.forkSession === "function" ? shell.forkSession : shell.revertTurn;
        forkFn
          .call(shell, shellState.activeDurableId!, msg.entryId!)
          .then(() => store.notify("Branched conversation"))
          .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
      };
      actions.appendChild(forkBtn);
    }
    // Transcript detail metadata (uncached input, cacheRead, output, cost, durationMs from ShellState)
    if (msg.tokens || typeof msg.cost === "number" || typeof msg.durationMs === "number") {
      const metaParts: string[] = [];
      if (msg.tokens) {
        const parts: string[] = [];
        if (typeof msg.tokens.input === "number" && msg.tokens.input > 0) parts.push(`${msg.tokens.input.toLocaleString()} in`);
        if (typeof msg.tokens.cacheRead === "number" && msg.tokens.cacheRead > 0) parts.push(`${msg.tokens.cacheRead.toLocaleString()} cached`);
        if (typeof msg.tokens.output === "number" && msg.tokens.output > 0) parts.push(`${msg.tokens.output.toLocaleString()} out`);
        if (parts.length > 0) metaParts.push(parts.join(" / "));
      }
      if (typeof msg.cost === "number" && msg.cost > 0) {
        metaParts.push(`$${msg.cost.toFixed(4)}`);
      }
      if (typeof msg.durationMs === "number" && msg.durationMs > 0) {
        metaParts.push(msg.durationMs >= 1000 ? `${(msg.durationMs / 1000).toFixed(1)}s` : `${Math.round(msg.durationMs)}ms`);
      }
      if (metaParts.length > 0) {
        const metaSpan = document.createElement("span");
        metaSpan.setAttribute("data-hermes-msg-usage", "1");
        metaSpan.style.cssText = "margin-left:auto;font-size:0.6875rem;color:var(--ui-text-quaternary);font-family:var(--dt-font-mono);";
        metaSpan.textContent = metaParts.join(" · ");
        actions.appendChild(metaSpan);
      }
    }
    turn.appendChild(actions);
  }

  return turn;
}

function renderSingleToolCard(
  tc: { id?: string; name: string; input?: string; output?: string; status?: string },
  key: string,
  store: HermesStore
): HTMLElement {
  const s = store.get();
  const lower = tc.name.toLowerCase();

  // Suppress inline todo tool calls (hoisted to status stack)
  if (lower === "todo" || lower === "todo_write") {
    const span = document.createElement("div");
    span.style.display = "none";
    span.setAttribute("data-hermes-todo-hoisted", "1");
    return span;
  }

  // Interactive ClarifyTool card
  if (lower === "clarify" || lower === "ask_user") {
    const card = document.createElement("div");
    card.className = "hd-clarify-card";
    card.setAttribute("data-hermes-clarify-card", "1");
    let question = tc.input || "Clarification requested";
    let choices: string[] = [];
    try {
      const parsed = JSON.parse(tc.input || "{}");
      if (parsed.question) question = String(parsed.question);
      if (Array.isArray(parsed.choices)) choices = parsed.choices.map(String);
    } catch {}
    card.innerHTML = `<div class="hd-bold">${escapeHtml(question)}</div>`;
    if (choices.length > 0) {
      const row = document.createElement("div");
      row.style.cssText = "display:flex;flex-wrap:wrap;gap:6px;";
      for (const c of choices) {
        const b = document.createElement("button");
        b.type = "button";
        b.className = "hd-btn";
        b.textContent = c;
        b.onclick = () => store.set({ draft: c });
        row.appendChild(b);
      }
      card.appendChild(row);
    }
    return card;
  }

  const variant = toolVariant(tc.name);
  const open = Boolean(s.expandedTools[key]);
  const isErr = tc.status === "err" || tc.status === "error";
  const isRunning = tc.status === "running";

  const card = document.createElement("div");
  card.className = "hd-tool-card";
  card.setAttribute("data-variant", variant);
  card.setAttribute("data-tool-name", tc.name);
  if (isErr) card.setAttribute("data-error", "true");

  const header = document.createElement("button");
  header.type = "button";
  header.className = "hd-scaffold-row";
  header.setAttribute("aria-expanded", String(open));
  if (isErr) header.setAttribute("data-error", "true");

  const icon = isErr
    ? ICONS.alert(12)
    : variant === "terminal"
    ? ICONS.terminal(12)
    : variant === "memory"
    ? ICONS.brain(12)
    : variant === "web"
    ? ICONS.globe(12)
    : variant === "edit"
    ? ICONS.file(12)
    : ICONS.search(12);
  const tcTimed = tc as { startedAt?: string; endedAt?: string; durationMs?: number };
  const toolDurMs =
    typeof tcTimed.durationMs === "number" && tcTimed.durationMs > 0
      ? tcTimed.durationMs
      : tcTimed.startedAt && tcTimed.endedAt
      ? Date.parse(tcTimed.endedAt) - Date.parse(tcTimed.startedAt)
      : NaN;
  const durBadge =
    Number.isFinite(toolDurMs) && toolDurMs > 0
      ? `<span class="hd-text-quat">${toolDurMs >= 1000 ? `${(toolDurMs / 1000).toFixed(1)}s` : `${Math.round(toolDurMs)}ms`}</span>`
      : "";
  const statusBadge = isRunning
    ? `<span class="hd-badge-run">running</span>`
    : isErr
    ? `<span class="hd-badge-err">failed</span>`
    : durBadge;

  header.innerHTML = `${icon} <span class="hd-trunc">${escapeHtml(
    summarizeToolCall(tc as { name: string; input?: string; args?: string })
  )}</span>${statusBadge}`;
  header.onclick = () => store.set({ expandedTools: { ...store.get().expandedTools, [key]: !open } });
  card.appendChild(header);

  if (open) {
    const body = document.createElement("div");
    body.className = "hd-tool-body";
    body.innerHTML = renderToolOutputBody(
      tc as { name: string; input?: string; args?: string; output?: string; result?: string; status?: string },
      variant,
      s.hideCodeDiffs
    );
    card.appendChild(body);
  }
  return card;
}

function renderComposerDock(shell: PiGRoamShell, shellState: ShellState, store: HermesStore): HTMLElement {
  const s = store.get();
  const dock = document.createElement("div");
  dock.className = "hd-composer-dock";
  dock.setAttribute("data-hermes-composer", "1");

  const inner = document.createElement("div");
  inner.className = "hd-composer-inner";

  // 1. Collapsible ComposerStatusStack drawer (uncommitted git diff or active preview URL)
  const diffLines = (shellState.gitDiff || "").split("\n").filter((l) => l.startsWith("diff --git ")).length;
  const hasPreview = Boolean(s.previewUrl && /^https?:\/\//i.test(s.previewUrl));
  if (diffLines > 0 || hasPreview) {
    const stack = document.createElement("div");
    stack.className = "hd-status-stack";
    stack.setAttribute("data-hermes-status-stack", "1");
    const cwdBase = (shellState.cwd || ".").split(/[\\/]/).filter(Boolean).pop() || "workspace";
    if (diffLines > 0) {
      const bar = document.createElement("div");
      bar.className = "hd-status-stack-bar";
      bar.innerHTML = `
        <span class="hd-inline-row">
          ${ICONS.gitBranch(12)}
          <span>${escapeHtml(cwdBase)}</span>
          <span class="hd-text-muted">${diffLines} changed</span>
        </span>
        <span class="hd-inline-muted">
          <span>${escapeHtml(shellState.activeHarness || "pig-hermes")}</span>
          ${s.statusStackExpanded ? ICONS.chevronDown(12) : ICONS.chevronRight(12)}
        </span>
      `;
      bar.onclick = () => store.set({ statusStackExpanded: !store.get().statusStackExpanded });
      stack.appendChild(bar);
      if (s.statusStackExpanded) {
        const detail = document.createElement("div");
        detail.style.cssText =
          "padding:6px 10px;border-top:1px solid var(--ui-stroke-quaternary);display:flex;align-items:center;justify-content:space-between;gap:8px;font-size:0.72rem;";
        detail.innerHTML = `<span class="hd-mono-muted">${escapeHtml(shellState.cwd || ".")}</span>`;
        const revBtn = document.createElement("button");
        revBtn.type = "button";
        revBtn.className = "hd-btn";
        revBtn.textContent = "Open Review";
        revBtn.onclick = () => store.set({ rightOpen: true, rightTab: "review" });
        detail.appendChild(revBtn);
        stack.appendChild(detail);
      }
    }
    if (hasPreview) {
      const pRow = document.createElement("div");
      pRow.className = "hd-status-stack-bar";
      pRow.setAttribute("data-hermes-preview-row", "1");
      pRow.innerHTML = `<span class="hd-inline-row">${ICONS.globe(12)}<span class="hd-trunc">${escapeHtml(s.previewUrl)}</span></span><span class="hd-text-muted">Preview</span>`;
      pRow.onclick = () => store.set({ rightOpen: true, rightTab: "preview" });
      stack.appendChild(pRow);
    }
    inner.appendChild(stack);
  }
  // 3. Composer Input Surface
  const surface = document.createElement("div");
  surface.className = "hd-composer-surface";
  if (s.composerShellMode) {
    surface.setAttribute("data-shell-mode", "true");
  }

  // Attachments, context snippets, and quote bar
  if (s.attachments.length > 0 || s.contextSnippets.length > 0 || s.quote) {
    const attBar = document.createElement("div");
    attBar.className = "hd-composer-attachments";
    attBar.setAttribute("data-hermes-composer-attachments", "1");
    if (s.quote) {
      const qChip = document.createElement("span");
      qChip.className = "hd-chip";
      qChip.setAttribute("data-hermes-quote-chip", "1");
      const preview = s.quote.text.replace(/\s+/g, " ").slice(0, 64);
      qChip.innerHTML = `${ICONS.message(11)}<span>Quote: ${escapeHtml(preview)}${s.quote.text.length > 64 ? "…" : ""}</span>`;
      const rm = document.createElement("button");
      rm.type = "button";
      rm.className = "hd-icon-btn";
      rm.style.height = "16px";
      rm.innerHTML = ICONS.close(10);
      rm.onclick = () => store.set({ quote: null });
      qChip.appendChild(rm);
      attBar.appendChild(qChip);
    }
    for (const snip of s.contextSnippets) {
      const chip = document.createElement("span");
      chip.className = "hd-chip";
      chip.setAttribute("data-hermes-snippet-chip", "1");
      const rangeLbl = snip.startLine ? `:${snip.startLine}${snip.endLine ? `-${snip.endLine}` : ""}` : "";
      chip.innerHTML = `${ICONS.file(11)}<span>${escapeHtml(snip.path + rangeLbl)}</span>`;
      const rm = document.createElement("button");
      rm.type = "button";
      rm.className = "hd-icon-btn";
      rm.style.height = "16px";
      rm.innerHTML = ICONS.close(10);
      rm.onclick = () =>
        store.set({ contextSnippets: store.get().contextSnippets.filter((x) => x.id !== snip.id) });
      chip.appendChild(rm);
      attBar.appendChild(chip);
    }
    for (const att of s.attachments) {
      const chip = document.createElement("span");
      chip.className = "hd-chip";
      chip.setAttribute("data-hermes-attachment-chip", att.kind);
      chip.innerHTML = `${ICONS.paperclip(11)}<span>${escapeHtml(att.label)}</span>`;
      const rm = document.createElement("button");
      rm.type = "button";
      rm.className = "hd-icon-btn";
      rm.style.height = "16px";
      rm.innerHTML = ICONS.close(10);
      rm.onclick = () =>
        store.set({ attachments: store.get().attachments.filter((a) => a.id !== att.id) });
      chip.appendChild(rm);
      attBar.appendChild(chip);
    }
    surface.appendChild(attBar);
  }

  const row = document.createElement("div");
  row.className = "hd-composer-row";

  // Hidden file input for shell.uploadAttachment (file reference upload)
  const uploadInput = document.createElement("input");
  uploadInput.type = "file";
  uploadInput.multiple = true;
  uploadInput.style.display = "none";
  uploadInput.setAttribute("data-hermes-upload-input", "1");
  uploadInput.onchange = () => {
    const files = uploadInput.files ? Array.from(uploadInput.files) : [];
    uploadInput.value = "";
    if (files.length === 0 || typeof shell.uploadAttachment !== "function") return;
    void Promise.all(
      files.map(async (f) => {
        const res = await shell.uploadAttachment(f);
        return {
          id: res.id,
          kind: "uploaded" as const,
          label: res.name || f.name,
          value: res.path,
          path: res.path,
          mime: res.mime,
          size: res.size,
        };
      })
    )
      .then((uploaded) => {
        store.set({ attachments: [...store.get().attachments, ...uploaded] });
        store.notify(`Attached ${uploaded.length} file${uploaded.length === 1 ? "" : "s"}`);
      })
      .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
  };
  surface.appendChild(uploadInput);

  // Left "+" attachment menu button
  const plusBtn = document.createElement("button");
  plusBtn.type = "button";
  plusBtn.className = "hd-tb-btn";
  plusBtn.title = "Attach file, snippet, or URL";
  plusBtn.innerHTML = ICONS.plus(14);
  plusBtn.onclick = (e) => {
    const rect = plusBtn.getBoundingClientRect();
    store.set({
      contextMenu: {
        x: rect.left,
        y: Math.max(12, rect.top - 130),
        items: [
          ...(typeof shell.uploadAttachment === "function"
            ? [
                {
                  id: "upload-file",
                  label: "Upload file reference…",
                  onSelect: () => uploadInput.click(),
                },
              ]
            : []),
          {
            id: "attach-selected-file",
            label: shellState.selectedFile ? `Attach ${shellState.selectedFile}` : "Attach workspace file (@)",
            onSelect: () => {
              const target = shellState.selectedFile || shellState.workspaceFiles[0];
              if (!target) {
                store.notify("No workspace files available to attach", "warn");
                return;
              }
              store.set({
                attachments: [
                  ...store.get().attachments,
                  { id: String(Date.now()), kind: "file", label: `@${target}`, value: target },
                ],
              });
            },
          },
          ...(shellState.selectedFile && shellState.selectedFileContent
            ? [
                {
                  id: "attach-snippet",
                  label: `Attach snippet from ${shellState.selectedFile}`,
                  onSelect: () => {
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
                  },
                },
              ]
            : []),
          {
            id: "attach-url",
            label: "Add URL reference…",
            onSelect: () => {
              const url = window.prompt("Enter URL to attach:");
              if (url && url.trim()) {
                store.set({
                  attachments: [
                    ...store.get().attachments,
                    { id: String(Date.now()), kind: "url", label: url.trim(), value: url.trim() },
                  ],
                });
              }
            },
          },
        ],
      },
    });
    e.stopPropagation();
  };

  // Textarea (upstream wording with PiG's name, never upstream product name)
  const ta = document.createElement("textarea");
  ta.className = "hd-composer-textarea";
  ta.setAttribute("data-hermes-composer-input", "1");
  ta.placeholder = s.composerShellMode
    ? "Run shell command… (Esc to exit shell mode)"
    : shellState.streaming
      ? "Send follow-up"
      : "Ask anything";
  ta.rows = 1;
  ta.value = s.draft;
  const autoResize = () => {
    ta.style.height = "auto";
    ta.style.height = Math.min(150, Math.max(26, ta.scrollHeight)) + "px";
  };
  setTimeout(autoResize, 0);

  const submitCurrent = () => {
    const raw = ta.value.trim();
    const curState = store.get();
    const curAtts = curState.attachments;
    const curSnippets = curState.contextSnippets;
    const curQuote = curState.quote;
    if (!raw && curAtts.length === 0 && curSnippets.length === 0 && !curQuote) return;

    if ((curState.composerShellMode || raw.startsWith("!")) && typeof shell.runShellCommand === "function") {
      const cmd = raw.startsWith("!") ? raw.slice(1).trim() : raw;
      if (!cmd) return;
      const hist = raw ? [...curState.promptHistory, raw].slice(-40) : curState.promptHistory;
      store.set({ draft: "", promptHistory: hist, historyIndex: -1 });
      shell
        .runShellCommand(cmd, { cwd: shellState.cwd || undefined })
        .then((res) => {
          if (res && typeof res.exitCode === "number" && res.exitCode !== 0) {
            store.notify(`Shell exited with status ${res.exitCode}`, "warn");
          }
        })
        .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
      return;
    }

    const uploadedAtts = curAtts
      .filter((a) => a.kind === "uploaded")
      .map((a) => ({ id: a.id, name: a.label, path: a.path || a.value, mime: a.mime }));
    const inlineAtts = curAtts.filter((a) => a.kind !== "uploaded");
    const prefix = inlineAtts.map((a) => (a.kind === "file" ? `\`@${a.value}\`` : a.value)).join(" ");
    const fullText = prefix ? `${prefix}\n${raw}`.trim() : raw;

    if (shellState.streaming) {
      if (shellState.activeRunId && typeof shell.steerRun === "function") {
        shell
          .steerRun(shellState.activeRunId, fullText, "steer")
          .then(() => {
            store.set({ draft: "", attachments: [], contextSnippets: [], quote: null });
            store.notify("Steered active run");
          })
          .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
      }
      return;
    }

    const hist = raw ? [...curState.promptHistory, raw].slice(-40) : curState.promptHistory;
    store.set({ draft: "", attachments: [], contextSnippets: [], quote: null, promptHistory: hist, historyIndex: -1 });
    sendToCurrentSession(shell, shellState, store, fullText, {
      attachments: uploadedAtts,
      contextSnippets: curSnippets.map((sn) => ({
        path: sn.path,
        startLine: sn.startLine,
        endLine: sn.endLine,
        text: sn.text,
      })),
      quote: curQuote || undefined,
    });
  };
  let lastUndoRecordAt = 0;
  ta.oninput = () => {
    const prev = store.get();
    const now = Date.now();
    const shouldCoalesce = now - lastUndoRecordAt < 600 && prev.draftUndoStack.length > 0;
    const undoStack = shouldCoalesce
      ? prev.draftUndoStack
      : [...prev.draftUndoStack.slice(-199), prev.draft];
    lastUndoRecordAt = now;
    store.set({ draft: ta.value, draftUndoStack: undoStack, draftRedoStack: [] });
    autoResize();
  };

  ta.onkeydown = (e) => {
    if (e.isComposing) return;
    const mod = e.metaKey || e.ctrlKey;
    if (mod && !e.altKey && !e.shiftKey && e.key.toLowerCase() === "z") {
      const stack = store.get().draftUndoStack;
      if (stack.length > 0) {
        e.preventDefault();
        const prevDraft = stack[stack.length - 1];
        store.set({
          draft: prevDraft,
          draftUndoStack: stack.slice(0, -1),
          draftRedoStack: [...store.get().draftRedoStack.slice(-199), ta.value],
        });
        return;
      }
    }
    if (mod && !e.altKey && ((e.shiftKey && e.key.toLowerCase() === "z") || (!e.metaKey && e.ctrlKey && e.key.toLowerCase() === "y"))) {
      const rStack = store.get().draftRedoStack;
      if (rStack.length > 0) {
        e.preventDefault();
        const nextDraft = rStack[rStack.length - 1];
        store.set({
          draft: nextDraft,
          draftUndoStack: [...store.get().draftUndoStack.slice(-199), ta.value],
          draftRedoStack: rStack.slice(0, -1),
        });
        return;
      }
    }
    if (e.key === "!" && ta.value === "" && !store.get().composerShellMode && typeof shell.runShellCommand === "function") {
      e.preventDefault();
      store.set({ composerShellMode: true });
      return;
    }
    if (e.key === "Escape" && store.get().composerShellMode) {
      e.preventDefault();
      store.set({ composerShellMode: false });
      return;
    }
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      submitCurrent();
      return;
    }
    if (e.key === "Escape" && shellState.streaming) {
      e.preventDefault();
      shell.stopRun(shellState.activeRunId || undefined);
      return;
    }
    // Up/Down prompt history browsing when cursor is on first/last line
    if (e.key === "ArrowUp" && ta.selectionStart === 0 && !ta.value.includes("\n")) {
      const hist = store.get().promptHistory;
      if (hist.length > 0) {
        e.preventDefault();
        const nextIdx = store.get().historyIndex < 0 ? hist.length - 1 : Math.max(0, store.get().historyIndex - 1);
        store.set({ historyIndex: nextIdx, draft: hist[nextIdx] });
      }
    } else if (e.key === "ArrowDown" && store.get().historyIndex >= 0) {
      const hist = store.get().promptHistory;
      e.preventDefault();
      const nextIdx = store.get().historyIndex + 1;
      if (nextIdx >= hist.length) {
        store.set({ historyIndex: -1, draft: "" });
      } else {
        store.set({ historyIndex: nextIdx, draft: hist[nextIdx] });
      }
    }
  };

  // Unified paste handler: single URL/path -> chip, large paste (> 2400 chars) -> text chip
  ta.onpaste = (e) => {
    const text = e.clipboardData?.getData("text/plain") || "";
    const trimmed = text.trim();
    if (text.length > 2400) {
      e.preventDefault();
      store.set({
        attachments: [
          ...store.get().attachments,
          { id: String(Date.now()), kind: "text", label: `Pasted text (${text.length} chars)`, value: text },
        ],
      });
      store.notify("Large paste attached as text chip");
      return;
    }
    if (!trimmed || trimmed.includes("\n") || trimmed.includes(" ")) return;
    const isUrl = /^https?:\/\/\S+$/i.test(trimmed);
    const isPath = /^(?:\/[\w./-]+|\.\.?\/[\w./-]+|[a-zA-Z0-9_-]+\/[\w./-]+)$/.test(trimmed);
    if (isUrl || isPath) {
      e.preventDefault();
      const kind = isUrl ? "url" : "file";
      store.set({
        attachments: [
          ...store.get().attachments,
          { id: String(Date.now()), kind, label: isUrl ? trimmed : `@${trimmed}`, value: trimmed },
        ],
      });
      store.notify(`Attached ${isUrl ? "URL" : "path"} chip`);
    }
  };

  // Right controls: Upstream-style ghost ModelPill (dim spinner+chevron when unknown, model name when known),
  // ReasoningPill (shown only when model known), Mic, Voice/Send
  const controls = document.createElement("div");
  controls.className = "hd-composer-controls";

  if (typeof shell.runShellCommand === "function") {
    const shPill = document.createElement("button");
    shPill.type = "button";
    shPill.className = s.composerShellMode ? "hd-btn hd-btn-primary" : "hd-pill-btn";
    shPill.setAttribute("data-hermes-shell-toggle", "1");
    shPill.setAttribute("aria-pressed", String(s.composerShellMode));
    shPill.title = "Toggle local shell command mode (!)";
    shPill.innerHTML = `${ICONS.terminal(11)}<span>Shell</span>`;
    shPill.onclick = () => store.set({ composerShellMode: !store.get().composerShellMode });
    controls.appendChild(shPill);
  }

  const models = shellState.models || [];
  const activeModelObj = models.find((m) => m.id === shellState.activeModel);
  const hasModel = Boolean(shellState.activeModel && shellState.activeModel.trim());
  const activeModelLabel = activeModelObj?.model || shellState.activeModel || "";

  const modelPill = document.createElement("button");
  modelPill.type = "button";
  modelPill.className = "hd-pill-btn";
  modelPill.setAttribute("aria-label", hasModel ? `Model: ${activeModelLabel}` : "Select model");
  modelPill.setAttribute("data-hermes-model-pill", "1");
  modelPill.innerHTML = hasModel
    ? `<span class="hd-trunc">${escapeHtml(activeModelLabel)}</span>${ICONS.chevronDown(10)}`
    : `<span class="hd-spin-dim">⠋</span>${ICONS.chevronDown(10)}`;
  modelPill.onclick = (e) => {
    const rect = modelPill.getBoundingClientRect();
    const items =
      models.length > 0
        ? models.map((m) => ({
            id: `mod:${m.id}`,
            label: m.model || m.id,
            shortcut: m.provider || "",
            checked: m.id === shellState.activeModel,
            onSelect: () => shell.setModel(m.id),
          }))
        : [{ id: "mod:none", label: "Open model picker…", onSelect: () => store.set({ overlay: "model-picker" }) }];
    store.set({
      contextMenu: {
        x: Math.max(8, rect.left - 40),
        y: Math.max(12, rect.top - Math.min(240, items.length * 28 + 16)),
        items,
      },
    });
    e.stopPropagation();
  };
  controls.appendChild(modelPill);

  const thinkingLevels = Array.isArray(shellState.thinkingLevels) ? shellState.thinkingLevels : [];
  if (thinkingLevels.length > 0) {
    const activeLevel = shellState.thinkingLevel || thinkingLevels[0];
    const reasonPill = document.createElement("button");
    reasonPill.type = "button";
    reasonPill.className = "hd-pill-btn";
    reasonPill.setAttribute("aria-label", `Thinking: ${activeLevel}`);
    reasonPill.setAttribute("data-hermes-reasoning-pill", "1");
    reasonPill.innerHTML = `<span>${escapeHtml(activeLevel)}</span>${ICONS.chevronDown(10)}`;
    reasonPill.onclick = (e) => {
      const rect = reasonPill.getBoundingClientRect();
      store.set({
        contextMenu: {
          x: Math.max(8, rect.left - 20),
          y: Math.max(12, rect.top - Math.min(220, thinkingLevels.length * 28 + 16)),
          items: thinkingLevels.map((lvl) => ({
            id: `eff:${lvl}`,
            label: lvl,
            checked: activeLevel === lvl,
            onSelect: () => {
              shell
                .setThinkingLevel(lvl)
                .then(() => store.notify(`Thinking level: ${lvl}`))
                .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
            },
          })),
        },
      });
      e.stopPropagation();
    };
    controls.appendChild(reasonPill);
  }

  const sendBtn = document.createElement("button");
  sendBtn.type = "button";
  sendBtn.className = "hd-send-btn";
  const hasPayload = Boolean(s.draft.trim() || s.attachments.length > 0 || s.contextSnippets.length > 0 || s.quote);
  const isStop = shellState.streaming && !hasPayload;
  sendBtn.setAttribute("data-stop", String(isStop));
  sendBtn.disabled = !shellState.streaming && !hasPayload;
  sendBtn.style.opacity = sendBtn.disabled ? "0.45" : "1";
  sendBtn.title = isStop ? "Stop (Esc)" : shellState.streaming ? "Steer active run" : "Send (Enter)";
  sendBtn.innerHTML = isStop ? ICONS.stop(12) : ICONS.send(14);
  sendBtn.onclick = () => {
    if (isStop) {
      shell
        .stopRun(shellState.activeRunId || undefined)
        .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
    } else {
      submitCurrent();
    }
  };
  controls.appendChild(sendBtn);
  surface.style.position = "relative";
  const draftTail = s.draft.split(/\s+/).pop() || "";
  if (draftTail.startsWith("@") && (shellState.workspaceFiles || []).length > 0) {
    const needle = draftTail.slice(1).toLowerCase();
    const filePaths = (shellState.workspaceFiles as unknown[]).map((e) =>
      typeof e === "string"
        ? e
        : e && typeof e === "object" && "path" in e && typeof e.path === "string"
        ? e.path
        : String(e ?? "")
    );
    const matches = filePaths.filter((f) => f.toLowerCase().includes(needle)).slice(0, 8);
    if (matches.length > 0) {
      const pop = document.createElement("div");
      pop.className = "hd-trigger-popover";
      pop.setAttribute("data-hermes-at-popover", "1");
      for (const f of matches) {
        const b = document.createElement("button");
        b.type = "button";
        b.className = "hd-ctx-item";
        b.textContent = `@${f}`;
        b.onclick = () => {
          const trimmed = s.draft.slice(0, s.draft.length - draftTail.length);
          store.set({
            draft: trimmed,
            attachments: [...store.get().attachments, { id: String(Date.now()), kind: "file", label: `@${f}`, value: f }],
          });
        };
        pop.appendChild(b);
      }
      surface.appendChild(pop);
    }
  } else if (EMOJI_TRIGGER_RE.test(s.draft)) {
    const em = EMOJI_TRIGGER_RE.exec(s.draft);
    if (em) {
      const query = em[2];
      const tokenLen = 1 + query.length;
      const cached = getCachedEmojiIndex();
      if (cached) {
        const matches = searchEmojiIndex(cached, query, 8);
        if (matches.length > 0) {
          const pop = document.createElement("div");
          pop.className = "hd-trigger-popover";
          pop.setAttribute("data-hermes-emoji-popover", "1");
          for (const entry of matches) {
            const b = document.createElement("button");
            b.type = "button";
            b.className = "hd-ctx-item";
            b.setAttribute("data-emoji-code", entry.code);
            b.innerHTML = `<span>${escapeHtml(entry.emoji)}  :${escapeHtml(entry.code)}:</span>`;
            b.onclick = () => {
              const trimmed = s.draft.slice(0, s.draft.length - tokenLen);
              store.set({ draft: `${trimmed}${entry.emoji}` });
            };
            pop.appendChild(b);
          }
          surface.appendChild(pop);
        }
      } else if (typeof shell.pluginAssetUrl === "function") {
        const dataUrl = shell.pluginAssetUrl("@pig-roam/skin-hermes", "emojibase/en/data.json");
        const codesUrl = shell.pluginAssetUrl("@pig-roam/skin-hermes", "emojibase/en/shortcodes/emojibase.json");
        void loadEmojiIndex(dataUrl, codesUrl, shell.apiFetch).then(() => store.set({})).catch(() => {});
      }
    }
  } else if (draftTail.startsWith("/") && draftTail.length >= 1) {
    const cmds = [
      { cmd: "/new", desc: "Start a new session" },
      { cmd: "/theme", desc: "Switch theme preset" },
      { cmd: "/settings", desc: "Open settings" },
      { cmd: "/review", desc: "Open git review pane" },
      { cmd: "/compact", desc: "Compact active session" },
      ...(typeof shell.runShellCommand === "function" ? [{ cmd: "/shell", desc: "Toggle local shell command mode (!)" }] : []),
    ].filter((c) => c.cmd.startsWith(draftTail.toLowerCase()));
    if (cmds.length > 0) {
      const pop = document.createElement("div");
      pop.className = "hd-trigger-popover";
      pop.setAttribute("data-hermes-slash-popover", "1");
      for (const c of cmds) {
        const b = document.createElement("button");
        b.type = "button";
        b.className = "hd-ctx-item";
        b.innerHTML = `<span>${escapeHtml(c.cmd)}</span><span class="hd-kbd">${escapeHtml(c.desc)}</span>`;
        b.onclick = () => {
          store.set({ draft: "" });
          if (c.cmd === "/new") {
            void shell.createDurableConversation({ title: "New session", cwd: shellState.cwd, model: shellState.activeModel });
          } else if (c.cmd === "/theme") {
            store.set({ overlay: "palette", palettePage: "theme", paletteQuery: "" });
          } else if (c.cmd === "/settings") {
            store.set({ overlay: "settings" });
          } else if (c.cmd === "/review") {
            store.set({ rightOpen: true, rightTab: "review" });
          } else if (c.cmd === "/compact" && shellState.activeDurableId && typeof shell.compactSession === "function") {
            shell
              .compactSession(shellState.activeDurableId)
              .then(() => store.notify("Session compacted"))
              .catch((err) => store.notify(err instanceof Error ? err.message : String(err), "error"));
          } else if (c.cmd === "/shell") {
            store.set({ composerShellMode: !store.get().composerShellMode });
          }
        };
        pop.appendChild(b);
      }
      surface.appendChild(pop);
    }
  }

  row.append(plusBtn, ta, controls);
  surface.appendChild(row);
  inner.appendChild(surface);
  dock.appendChild(inner);
  return dock;
}
