import { bindPane } from './terminal-pane.js';

(() => {
  const params = new URLSearchParams(window.location.search);
  if (params.get('embed') === '1') {
    document.body.classList.add('embed');
  }
  const isWindowsDesktop =
    document.documentElement.dataset.hostShell === 'windows' ||
    (/Windows/i.test(navigator.userAgent || '') &&
      (Boolean(window.chrome?.webview) ||
        document.documentElement.hasAttribute('data-host-shell') ||
        params.get('desktop') === '1'));
  if (isWindowsDesktop) {
    document.body.classList.add('is-desktop-windows');
  }

  const state = {
    harnesses: [],
    activeHarnessId: '',
    fleetError: '',
    groups: [],
    activeSession: null,
    cwd: '',
    messages: [],
    running: false,
    runId: '',
    abortCtrl: null,
    activeTab: 'files',
    activeFile: '',
    runtime: null,
    applying: false,
  };

  const $ = (id) => document.getElementById(id);

  // Every request here is to PiG Roam itself, and carries this browser's sign-in.
  const fetch = (path, init = {}) => {
    const token = localStorage.getItem('p4.sign-in')?.trim();
    return window.fetch(path, { ...init, headers: { ...init.headers, ...(token && { Authorization: `Bearer ${token}` }) } });
  };

  const fetchWithTimeout = (path, init = {}, timeoutMs = 8000) => {
    if (typeof AbortController === 'undefined') {
      return fetch(path, init);
    }
    const ctrl = new AbortController();
    const timer = setTimeout(() => ctrl.abort(), timeoutMs);
    return fetch(path, { ...init, signal: ctrl.signal }).finally(() => clearTimeout(timer));
  };

  function triggerLogoSpin(logo) {
    if (!logo) return;
    clearTimeout(Number(logo.dataset.spinTimer || '0'));
    logo.classList.remove('is-spinning');
    logo.style.transform = '';
    void logo.offsetWidth;
    const finish = () => {
      clearTimeout(Number(logo.dataset.spinTimer || '0'));
      delete logo.dataset.spinTimer;
      logo.classList.remove('is-spinning');
      logo.style.transform = '';
    };
    logo.addEventListener('animationend', finish, { once: true });
    logo.dataset.spinTimer = String(setTimeout(finish, 650));
    logo.classList.add('is-spinning');
  }

  // Theme management (respects prefers-color-scheme unless overridden)
  const savedTheme = localStorage.getItem('pig-roam-theme');
  if (savedTheme === 'dark' || savedTheme === 'light') {
    document.documentElement.setAttribute('data-theme', savedTheme);
  }
  $('themeBtn').addEventListener('click', () => {
    const cur = document.documentElement.getAttribute('data-theme');
    const prefersDark = window.matchMedia('(prefers-color-scheme: dark)').matches;
    const next = cur ? (cur === 'dark' ? 'light' : 'dark') : (prefersDark ? 'light' : 'dark');
    document.documentElement.setAttribute('data-theme', next);
    localStorage.setItem('pig-roam-theme', next);
  });

  const terminal = bindPane(state);

  // Mobile drawers & DockKit collapse
  function closeDrawers() {
    $('sidebar').classList.remove('drawer-open');
    $('dockPane').classList.remove('drawer-open');
    $('backdrop').classList.remove('open');
  }
  $('backdrop').addEventListener('click', closeDrawers);
  $('openLeftBtn').addEventListener('click', () => {
    $('sidebar').classList.toggle('drawer-open');
    $('dockPane').classList.remove('drawer-open');
    $('backdrop').classList.toggle('open', $('sidebar').classList.contains('drawer-open'));
  });
  $('toggleDockBtn').addEventListener('click', () => {
    if (window.innerWidth <= 1100) {
      $('dockPane').classList.toggle('drawer-open');
      $('sidebar').classList.remove('drawer-open');
      $('backdrop').classList.toggle('open', $('dockPane').classList.contains('drawer-open'));
    } else {
      $('workbench').classList.toggle('dock-collapsed');
    }
  });

  // DockKit tabs
  function openDockTab(tab) {
    state.activeTab = tab;
    document.querySelectorAll('.dock-tab').forEach((b) => b.classList.toggle('active', b.dataset.tab === tab));
    document.querySelectorAll('.dock-panel').forEach((p) => p.classList.toggle('active', p.id === 'panel-' + tab));
    if (window.innerWidth <= 1100) {
      $('dockPane').classList.add('drawer-open');
      $('sidebar').classList.remove('drawer-open');
      $('backdrop').classList.add('open');
    } else {
      $('workbench').classList.remove('dock-collapsed');
    }
    if (tab === 'diff') loadDiff();
    if (tab === 'files') loadFiles();
    if (tab === 'plugins') loadRuntime();
    if (tab === 'fleet') loadFleet();
  }

  document.querySelectorAll('.dock-tab').forEach((btn) => {
    btn.addEventListener('click', () => openDockTab(btn.dataset.tab));
  });

  $('harnessSelect').addEventListener('change', (e) => {
    state.activeHarnessId = e.target.value;
    renderHeader();
    renderFleetTab();
  });

  $('liveReloadPill').addEventListener('click', () => {
    const dirtyCount = state.runtime && Array.isArray(state.runtime.dirtyPlugins) ? state.runtime.dirtyPlugins.length : 0;
    openDockTab('plugins');
    if (dirtyCount > 0 && !state.applying) {
      applyPlugins();
    }
  });

  $('applyPluginsBtn').addEventListener('click', () => applyPlugins());

  $('refreshBtn').addEventListener('click', () => bootstrap());
  $('refreshDockBtn').addEventListener('click', () => {
    if (state.activeTab === 'diff') loadDiff();
    else if (state.activeTab === 'files') loadFiles();
    else if (state.activeTab === 'plugins') loadRuntime();
    else loadFleet();
  });

  $('newSessionBtn').addEventListener('click', () => {
    state.activeSession = null;
    state.messages = [];
    renderHeader();
    renderSessions();
    renderTimeline();
    closeDrawers();
    $('promptInput').focus();
  });

  $('sessionSearch').addEventListener('input', () => renderSessions());

  function wireEmptyStateActions(root) {
    if (!root) return;
    root.querySelectorAll('.empty-logo').forEach((logo) => {
      logo.addEventListener('click', () => triggerLogoSpin(logo));
    });
    root.querySelectorAll('[data-prompt]').forEach((btn) => {
      btn.addEventListener('click', () => {
        $('promptInput').value = btn.dataset.prompt;
        sendPrompt();
      });
    });
    root.querySelectorAll('[data-action="open-plugins"]').forEach((btn) => {
      btn.addEventListener('click', () => openDockTab('plugins'));
    });
  }
  wireEmptyStateActions($('emptyState'));
  document.querySelectorAll('.brand-logo').forEach((logo) => {
    logo.addEventListener('click', () => triggerLogoSpin(logo));
  });

  // Composer sizing & keybindings
  const promptInput = $('promptInput');
  promptInput.addEventListener('input', () => {
    promptInput.style.height = 'auto';
    promptInput.style.height = Math.min(promptInput.scrollHeight, 180) + 'px';
  });
  promptInput.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      sendPrompt();
    }
  });
  $('sendBtn').addEventListener('click', sendPrompt);
  $('stopBtn').addEventListener('click', stopRun);

  function escapeHTML(s) {
    return String(s || '')
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  function renderMarkdown(text) {
    if (!text) return '';
    const chunks = text.split(/(```[\s\S]*?```)/g);
    return chunks.map((chunk) => {
      if (chunk.startsWith('```') && chunk.endsWith('```')) {
        const inner = chunk.slice(3, -3).replace(/^[a-zA-Z0-9_-]+\n/, '');
        return '<pre><code>' + escapeHTML(inner) + '</code></pre>';
      }
      let safe = escapeHTML(chunk);
      safe = safe.replace(/`([^`\n]+)`/g, '<code>$1</code>');
      safe = safe.replace(/\*\*([^*\n]+)\*\*/g, '<strong>$1</strong>');
      return safe
        .split(/\n{2,}/)
        .map((p) => '<p>' + p.replace(/\n/g, '<br>') + '</p>')
        .join('');
    }).join('');
  }

  function formatBytes(n) {
    if (!n) return '0 B';
    if (n < 1024) return n + ' B';
    if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB';
    return (n / (1024 * 1024)).toFixed(1) + ' MB';
  }

  function formatTime(iso) {
    if (!iso) return '';
    const d = new Date(iso);
    if (isNaN(d.getTime())) return '';
    return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
  }

  function activeHarness() {
    return state.harnesses.find((h) => h.id === state.activeHarnessId) || state.harnesses[0] || null;
  }

  function orderedHarnesses() {
    return [...state.harnesses].sort((a, b) => {
      if (a.id === 'pig') return -1;
      if (b.id === 'pig') return 1;
      return 0;
    });
  }

  function renderHeader() {
    const h = activeHarness();
    const sel = $('harnessSelect');
    if (h && sel.value !== h.id) {
      sel.value = h.id;
    }
    $('activeCwd').textContent = state.cwd || '(default cwd)';
    $('activeSessionBadge').textContent = state.activeSession
      ? `${state.activeSession.harness} · ${state.activeSession.title.slice(0, 26)}`
      : 'New Session';
    $('promptInput').placeholder = h
      ? `Message ${h.id === 'pig' ? 'PiG Roam' : h.name}... (Enter to send, Shift+Enter for newline)`
      : 'Message PiG Roam... (Enter to send, Shift+Enter for newline)';
  }

  function renderHarnesses() {
    const sel = $('harnessSelect');
    const list = orderedHarnesses();
    sel.innerHTML = '';
    if (!list.length) {
      const opt = document.createElement('option');
      opt.value = '';
      opt.textContent = state.fleetError || 'No harnesses';
      sel.appendChild(opt);
    } else {
      for (const h of list) {
        const opt = document.createElement('option');
        opt.value = h.id;
        opt.textContent = h.id === 'pig' ? `${h.name} (pig)` : `${h.name} (${h.id})`;
        sel.appendChild(opt);
      }
      if (state.activeHarnessId) {
        sel.value = state.activeHarnessId;
      }
    }
    renderFleetTab();
  }

  function renderFleetTab() {
    const list = $('fleetList');
    list.innerHTML = '';
    if (!state.harnesses.length) {
      list.innerHTML = '<div class="fleet-empty">No pig* binaries found in ~/.local/bin.</div>';
      return;
    }
    for (const h of orderedHarnesses()) {
      const card = document.createElement('div');
      card.className = 'fleet-card' + (h.id === state.activeHarnessId ? ' active' : '');
      const caps = (h.capabilities || []).map((c) => `<span class="cap-tag">${escapeHTML(c)}</span>`).join('');
      card.innerHTML = `
        <div class="fleet-card-head">
          <span><span class="pill-dot fleet-pill-dot"></span>${escapeHTML(h.name)}</span>
          <span class="badge">${formatBytes(h.size)}</span>
        </div>
        <div class="fleet-desc">${escapeHTML(h.description)}</div>
        <div class="fleet-path">${escapeHTML(h.binaryPath)}</div>
        <div class="fleet-caps">${caps}</div>
      `;
      const dot = card.querySelector('.fleet-pill-dot');
      if (dot && typeof h.accent === 'string' && /^#[0-9a-fA-F]{3,8}$/.test(h.accent)) {
        dot.style.backgroundColor = h.accent;
      }
      card.addEventListener('click', () => {
        state.activeHarnessId = h.id;
        renderHarnesses();
        renderHeader();
      });
      list.appendChild(card);
    }
  }

  function renderSessions() {
    const q = $('sessionSearch').value.trim().toLowerCase();
    const container = $('sessionsList');
    container.innerHTML = '';
    let rendered = 0;

    for (const g of state.groups) {
      const matching = (g.sessions || []).filter((s) => {
        if (!q) return true;
        return (
          (s.title || '').toLowerCase().includes(q) ||
          (s.harness || '').toLowerCase().includes(q) ||
          (s.project || '').toLowerCase().includes(q) ||
          (s.cwd || '').toLowerCase().includes(q)
        );
      });
      if (!matching.length) continue;

      const groupEl = document.createElement('div');
      groupEl.className = 'project-group';
      groupEl.innerHTML = `
        <div class="project-header" title="${escapeHTML(g.cwd || '')}">
          <span class="project-name">${escapeHTML(g.project || 'Workspace')}</span>
          <span>${matching.length}</span>
        </div>
      `;

      for (const s of matching) {
        rendered++;
        const item = document.createElement('button');
        const isActive = state.activeSession && state.activeSession.filePath === s.filePath;
        item.className = 'session-item' + (isActive ? ' active' : '');
        item.innerHTML = `
          <div class="session-title">${escapeHTML(s.title || s.id)}</div>
          <div class="session-meta">
            <span class="h-badge h-${escapeHTML(s.harness)}">${escapeHTML(s.harness)}</span>
            <span>${formatTime(s.updatedAt)}</span>
          </div>
        `;
        item.addEventListener('click', () => {
          state.activeSession = s;
          if (s.cwd) {
            state.cwd = s.cwd;
            loadFiles();
            if (state.activeTab === 'diff') loadDiff();
          }
          renderHeader();
          renderSessions();
          closeDrawers();
        });
        groupEl.appendChild(item);
      }
      container.appendChild(groupEl);
    }

    if (!rendered) {
      container.innerHTML = '<div class="sessions-empty">No matching sessions discovered.</div>';
    }
  }

  function renderTimeline() {
    const el = $('timeline');
    if (!state.messages.length) {
      el.innerHTML = '';
      el.appendChild($('emptyState') || createEmptyState());
      return;
    }
    el.innerHTML = '';
    for (const m of state.messages) {
      const wrap = document.createElement('div');
      wrap.className = 'msg ' + m.role;
      const label = m.role === 'user' ? 'You' : (m.harness || 'Harness');
      let bodyHTML = '';
      if (m.thinking) {
        bodyHTML += `<details class="thinking-box"><summary>Thinking</summary><pre>${escapeHTML(m.thinking)}</pre></details>`;
      }
      if (m.tools && m.tools.length) {
        bodyHTML += '<div class="tool-cards">' + m.tools.map((t) => {
          const stClass = t.done ? (t.isError ? 'tool-status-err' : 'tool-status-ok') : 'tool-status-running';
          const stLabel = t.done ? (t.isError ? 'error' : 'done') : 'running...';
          const args = t.args ? `<pre>${escapeHTML(t.args)}</pre>` : '';
          const res = t.result ? `<pre>${escapeHTML(t.result)}</pre>` : '';
          return `<div class="tool-card"><div class="tool-card-head"><span>&#9881; ${escapeHTML(t.name || 'tool')}</span><span class="${stClass}">${stLabel}</span></div>${args}${res}</div>`;
        }).join('') + '</div>';
      }
      if (m.text) {
        bodyHTML += `<div class="md-body">${renderMarkdown(m.text)}</div>`;
      } else if (m.streaming) {
        bodyHTML += `<div class="streaming-placeholder">Streaming response...</div>`;
      }
      if (m.stderr && m.stderr.length) {
        bodyHTML += m.stderr.map((l) => `<div class="stderr-line">${escapeHTML(l)}</div>`).join('');
      }
      if (m.error) {
        bodyHTML += `<div class="err-banner">${escapeHTML(m.error)}</div>`;
      }
      wrap.innerHTML = `
        <div class="msg-header"><span>${escapeHTML(label)}</span></div>
        <div class="msg-card">${bodyHTML}</div>
      `;
      el.appendChild(wrap);
    }
    el.scrollTop = el.scrollHeight;
  }

  function createEmptyState() {
    const div = document.createElement('div');
    div.className = 'empty-state';
    div.id = 'emptyState';
    div.innerHTML = `
      <img class="empty-logo" src="/logo.png" alt="PiG">
      <h2>PiG Roam</h2>
      <p>PiG desktop &amp; web app &middot; Chord live plugins &middot; Durable sessions</p>
      <div class="quick-prompts">
        <button class="btn" data-prompt="Summarize this repository's structure and key entry points.">Inspect repo</button>
        <button class="btn" data-prompt="Check git status and review the current git diff.">Review git diff</button>
        <button class="btn" data-action="open-plugins">Check live plugins</button>
      </div>
    `;
    wireEmptyStateActions(div);
    return div;
  }

  function setRunning(running) {
    state.running = running;
    $('sendBtn').disabled = running;
    $('stopBtn').style.display = running ? 'inline-flex' : 'none';
    $('streamStatus').textContent = running ? `Streaming (${state.activeHarnessId})...` : 'Idle';
  }

  async function sendPrompt() {
    if (state.running) return;
    const text = promptInput.value.trim();
    if (!text) return;

    const h = activeHarness();
    if (!h) {
      alert('No pig* harness binary discovered.');
      return;
    }

    promptInput.value = '';
    promptInput.style.height = 'auto';

    state.messages.push({ role: 'user', text });
    const assistantMsg = {
      role: 'assistant',
      harness: h.id,
      text: '',
      thinking: '',
      tools: [],
      stderr: [],
      error: '',
      streaming: true,
    };
    state.messages.push(assistantMsg);
    renderTimeline();
    setRunning(true);

    const ctrl = new AbortController();
    state.abortCtrl = ctrl;

    try {
      const res = await fetch('/api/chat/stream', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        signal: ctrl.signal,
        body: JSON.stringify({
          harness: h.id,
          prompt: text,
          cwd: state.cwd,
          sessionPath: state.activeSession && state.activeSession.resumable ? state.activeSession.filePath : '',
        }),
      });

      state.runId = res.headers.get('X-Pig-Roam-Run-ID') || '';
      if (!res.ok) {
        const errDoc = await res.json().catch(() => ({ error: res.statusText }));
        assistantMsg.error = errDoc.error || 'Request failed';
        assistantMsg.streaming = false;
        renderTimeline();
        setRunning(false);
        return;
      }

      const reader = res.body.getReader();
      const decoder = new TextDecoder();
      let buf = '';

      while (true) {
        const { value, done } = await reader.read();
        if (done) break;
        buf += decoder.decode(value, { stream: true });
        const frames = buf.split('\n\n');
        buf = frames.pop() || '';
        for (const frame of frames) {
          handleSSEFrame(frame, assistantMsg);
        }
        renderTimeline();
      }
    } catch (err) {
      if (err.name !== 'AbortError') {
        assistantMsg.error = err.message || String(err);
      }
    } finally {
      assistantMsg.streaming = false;
      state.runId = '';
      state.abortCtrl = null;
      setRunning(false);
      renderTimeline();
      loadDiff();
    }
  }

  function handleSSEFrame(frame, msg) {
    const lines = frame.split('\n');
    let dataStr = '';
    for (const line of lines) {
      if (line.startsWith('data:')) {
        dataStr += line.slice(5).trim();
      }
    }
    if (!dataStr) return;
    let ev;
    try {
      ev = JSON.parse(dataStr);
    } catch {
      return;
    }
    if (ev.runId) state.runId = ev.runId;
    switch (ev.type) {
      case 'text_delta':
        msg.text += ev.text || '';
        break;
      case 'thinking_delta':
        msg.thinking += ev.text || '';
        break;
      case 'tool_start':
        msg.tools.push({
          id: ev.toolId,
          name: ev.toolName,
          args: ev.args,
          result: '',
          done: false,
          isError: false,
        });
        break;
      case 'tool_end': {
        const existing = msg.tools.find((t) => t.id && t.id === ev.toolId) || msg.tools[msg.tools.length - 1];
        if (existing) {
          existing.done = true;
          existing.isError = !!ev.isError;
          existing.result = ev.result || '';
        }
        break;
      }
      case 'stderr':
        if (ev.text) msg.stderr.push(ev.text);
        break;
      case 'error':
        msg.error = ev.error || 'Harness error';
        break;
      case 'done':
        msg.streaming = false;
        if (ev.error && !msg.error) msg.error = ev.error;
        break;
    }
  }

  async function stopRun() {
    if (state.runId) {
      await fetch('/api/chat/stop', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ runId: state.runId }),
      }).catch(() => {});
    }
    if (state.abortCtrl) {
      state.abortCtrl.abort();
    }
  }

  async function loadFleet() {
    try {
      const res = await fetchWithTimeout('/api/fleet', {}, 8000);
      if (!res.ok) {
        state.harnesses = [];
        state.fleetError = res.status === 401 ? 'No models (sign in)' : 'Offline';
        return;
      }
      const data = await res.json().catch(() => ({}));
      state.harnesses = Array.isArray(data?.harnesses) ? data.harnesses : [];
      state.fleetError = state.harnesses.length ? '' : 'No harnesses';
      if (!state.activeHarnessId && state.harnesses.length) {
        const pigCore = state.harnesses.find((h) => h.id === 'pig');
        state.activeHarnessId = pigCore ? pigCore.id : state.harnesses[0].id;
      }
    } catch {
      state.harnesses = [];
      state.fleetError = 'Offline';
    } finally {
      renderHarnesses();
      renderHeader();
    }
  }

  function showPluginToast(kind, html) {
    const toast = $('pluginToast');
    toast.className = 'plugin-toast show ' + kind;
    toast.innerHTML = html;
  }

  function renderRuntime() {
    const rt = state.runtime;
    const badges = $('runtimeBadges');
    const meta = $('runtimeMeta');
    const list = $('pluginsList');
    const pill = $('liveReloadPill');
    const pillLabel = $('liveReloadLabel');
    const tabDot = $('pluginsTabDot');
    const applyBtn = $('applyPluginsBtn');

    if (!rt) {
      pill.style.display = 'none';
      tabDot.classList.remove('show');
      badges.innerHTML = `
        <span class="status-pill">Chord: Standby</span>
        <span class="status-pill">Durable: Standby</span>
        <span class="badge">Applies: 0</span>
      `;
      meta.innerHTML = '<div>Runtime API unavailable</div>';
      $('pluginCountBadge').textContent = '0';
      list.innerHTML = '<div class="plugins-empty-note">No runtime status available.</div>';
      applyBtn.disabled = true;
      return;
    }

    const chordActive = !!rt.chordActive;
    const durableActive = !!rt.durableActive;
    const dirtyPlugins = Array.isArray(rt.dirtyPlugins) ? rt.dirtyPlugins : [];
    const plugins = Array.isArray(rt.plugins) ? rt.plugins : [];
    const applyCount = typeof rt.applyCount === 'number' ? rt.applyCount : 0;

    if (chordActive) {
      pill.style.display = 'inline-flex';
      pill.className = 'live-pill ' + (dirtyPlugins.length ? 'dirty' : 'live');
      pillLabel.textContent = dirtyPlugins.length
        ? `Apply ${dirtyPlugins.length} dirty`
        : 'Live Reload';
      pill.title = dirtyPlugins.length
        ? `${dirtyPlugins.length} dirty plugin(s) — click to apply live`
        : `Chord live reload active (${applyCount} applies) — click to inspect plugins`;
    } else {
      pill.style.display = 'none';
    }
    tabDot.classList.toggle('show', dirtyPlugins.length > 0);

    const chordBadge = `<span class="status-pill ${chordActive ? 'ok' : ''}" title="${escapeHTML(rt.chordError || rt.chordUrl || '')}">Chord: ${chordActive ? 'Live' : 'Standby'}</span>`;
    const durableLabel = durableActive
      ? `Durable SQLite${typeof rt.durableSessions === 'number' ? ' · ' + rt.durableSessions : ''}`
      : 'Durable: Standby';
    const durableBadge = `<span class="status-pill ${durableActive ? 'ok' : ''}" title="${escapeHTML(rt.durableError || rt.durablePath || '')}">${escapeHTML(durableLabel)}</span>`;
    const countBadge = `<span class="badge" id="applyCountBadge">Applies: ${applyCount}</span>`;
    badges.innerHTML = chordBadge + durableBadge + countBadge;

    const metaLines = [];
    if (rt.pluginsDir) {
      metaLines.push(`<div>plugins: ${escapeHTML(rt.pluginsDir)}</div>`);
    }
    if (rt.durablePath) {
      metaLines.push(`<div>sqlite: ${escapeHTML(rt.durablePath)}</div>`);
    }
    if (rt.lastApplyAt) {
      metaLines.push(`<div>last apply: ${escapeHTML(rt.lastApplyAt)}</div>`);
    }
    if (rt.chordError) {
      metaLines.push(`<div class="runtime-err">chord: ${escapeHTML(rt.chordError)}</div>`);
    }
    if (rt.durableError) {
      metaLines.push(`<div class="runtime-err">durable: ${escapeHTML(rt.durableError)}</div>`);
    }
    meta.innerHTML = metaLines.join('');

    applyBtn.disabled = state.applying || !chordActive;
    applyBtn.textContent = state.applying
      ? 'Applying changes...'
      : (dirtyPlugins.length ? `Apply Changes (${dirtyPlugins.length} dirty)` : 'Apply Changes (pig-roam apply)');

    $('pluginCountBadge').textContent = String(plugins.length);
    if (!plugins.length) {
      list.innerHTML = '<div class="plugins-empty-note">No plugins discovered yet. Drop plugins into your user plugins directory and click Apply.</div>';
      return;
    }

    list.innerHTML = '';
    for (const p of plugins) {
      const isDirty = !!p.dirty || p.status === 'dirty';
      const isErr = p.status === 'error';
      const pillClass = isErr ? 'err' : (isDirty ? 'warn' : 'ok');
      const pillText = isErr ? 'Error' : (isDirty ? 'Dirty' : 'Clean');
      const card = document.createElement('div');
      card.className = 'plugin-card';
      card.innerHTML = `
        <div class="plugin-card-head">
          <span class="plugin-name" title="${escapeHTML(p.name || p.dir || '')}">${escapeHTML(p.name || p.dir || 'plugin')}</span>
          <div class="plugin-card-badges">
            ${p.source ? `<span class="badge">${escapeHTML(p.source)}</span>` : ''}
            <span class="status-pill ${pillClass}">${pillText}</span>
          </div>
        </div>
        <div class="plugin-path">${escapeHTML(p.path || p.dir || '')}</div>
      `;
      list.appendChild(card);
    }
  }

  async function loadRuntime() {
    try {
      const res = await fetch('/api/runtime');
      if (!res.ok) {
        state.runtime = null;
      } else {
        state.runtime = await res.json();
      }
    } catch {
      state.runtime = null;
    }
    renderRuntime();
  }

  async function applyPlugins() {
    if (state.applying) return;
    state.applying = true;
    renderRuntime();
    showPluginToast('ok', 'Applying plugin changes via Chord...');
    try {
      const res = await fetch('/api/plugins/apply', { method: 'POST' });
      const data = await res.json().catch(() => ({ ok: false, error: res.statusText || 'Apply failed' }));
      if (res.ok && data.ok) {
        const reloaded = Array.isArray(data.reloadedPlugins) && data.reloadedPlugins.length
          ? data.reloadedPlugins.join(', ')
          : 'all plugins up to date';
        const dur = typeof data.durationMs === 'number' ? ` (${data.durationMs} ms)` : '';
        showPluginToast('ok', `<strong>Applied #${escapeHTML(String(data.applyCount ?? ''))}${escapeHTML(dur)}</strong><br>Reloaded: ${escapeHTML(reloaded)}. Active session unaffected.`);
      } else {
        const errs = Array.isArray(data.errors) && data.errors.length
          ? data.errors.join('\n')
          : (data.error || 'Plugin reload failed');
        const rb = data.rolledBack ? 'Rolled back automatically — previous plugin version remains live.' : 'Apply failed.';
        showPluginToast('err', `<strong>${escapeHTML(rb)}</strong><br><span class="plugin-toast-errs">${escapeHTML(errs)}</span>`);
      }
    } catch (err) {
      showPluginToast('err', `<strong>Apply request failed:</strong> ${escapeHTML(err.message || String(err))}`);
    } finally {
      state.applying = false;
      await loadRuntime();
    }
  }

  async function loadSessions() {
    const res = await fetch('/api/sessions');
    const data = await res.json();
    state.groups = data.groups || [];
    renderSessions();
  }

  async function loadFiles() {
    const q = state.cwd ? '?cwd=' + encodeURIComponent(state.cwd) : '';
    const res = await fetch('/api/workspace/files' + q);
    const data = await res.json();
    const tree = $('fileTree');
    tree.innerHTML = '';
    for (const f of (data.files || [])) {
      const btn = document.createElement('button');
      btn.className = 'file-row' + (f.isDir ? ' dir' : '') + (state.activeFile === f.path ? ' active' : '');
      btn.innerHTML = `<span>${f.isDir ? '&#128193; ' : ''}${escapeHTML(f.path)}</span><span class="file-size">${f.isDir ? '' : formatBytes(f.size)}</span>`;
      if (!f.isDir) {
        btn.addEventListener('click', () => loadFilePreview(f.path));
      }
      tree.appendChild(btn);
    }
  }

  async function loadFilePreview(path) {
    state.activeFile = path;
    const qs = new URLSearchParams({ path });
    if (state.cwd) qs.set('cwd', state.cwd);
    const res = await fetch('/api/workspace/file?' + qs.toString());
    const data = await res.json();
    $('previewPath').textContent = data.path || path;
    if (!res.ok) {
      $('previewMeta').textContent = 'error';
      $('previewCode').textContent = data.error || 'Failed to read file';
      return;
    }
    $('previewMeta').textContent = formatBytes(data.size) + (data.truncated ? ' (truncated)' : '');
    $('previewCode').textContent = data.binary ? '[Binary file preview omitted]' : (data.content || '');
    document.querySelectorAll('.file-row').forEach((row) => {
      row.classList.toggle('active', row.textContent.startsWith(path));
    });
  }

  async function loadDiff() {
    const q = state.cwd ? '?cwd=' + encodeURIComponent(state.cwd) : '';
    const res = await fetch('/api/workspace/diff' + q);
    const data = await res.json();
    const view = $('diffView');
    if (data.error) {
      view.innerHTML = `<div class="diff-empty-note">${escapeHTML(data.error)}</div>`;
      return;
    }
    if (!data.hasChanges) {
      view.innerHTML = '<div class="diff-empty-note">Working tree clean — no uncommitted git diff.</div>';
      return;
    }
    view.innerHTML = (data.diff || '').split('\n').map((line) => {
      let cls = 'diff-line';
      if (line.startsWith('+++') || line.startsWith('---') || line.startsWith('diff --git')) cls += ' diff-meta';
      else if (line.startsWith('@@')) cls += ' diff-hunk';
      else if (line.startsWith('+')) cls += ' diff-add';
      else if (line.startsWith('-')) cls += ' diff-del';
      return `<div class="${cls}">${escapeHTML(line)}</div>`;
    }).join('');
  }

  async function bootstrap() {
    const signedIn = await fetch('/_pig-roam/signed-in').catch(() => undefined);
    if (signedIn?.status === 401) {
      window.location.replace('/_pig-roam/sign-in/owner/');
      return;
    }
    const health = await fetch('/api/health').then((r) => r.json()).catch(() => ({}));
    if (health.cwd && !state.cwd) {
      state.cwd = health.cwd;
    }
    terminal.ready();
    await Promise.allSettled([loadFleet(), loadSessions(), loadFiles(), loadRuntime()]);
    renderHeader();
  }

  bootstrap();
})();
