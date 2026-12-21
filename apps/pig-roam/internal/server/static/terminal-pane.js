import { bindInput } from './terminal-input.js';
import { Screen } from './terminal-screen.js';

export const TerminalsPane = 'pi.terminals.pane';
const route = `#~side/${TerminalsPane}`;
const widthKey = 'pi.terminals.list-width';

// A fragment can select a socket this page already owns. It never authorizes
// a connection, supplies a path, or starts a shell on navigation.
export function terminalRoute(hash) {
  if (hash === route) return '';
  if (!hash.startsWith(route + '/')) return null;
  const id = hash.slice(route.length + 1);
  return /^term-\d+$/.test(id) ? id : null;
}

export function sessionWhere(state, ready) {
  if (!ready) return { kind: 'loading' };
  const cwd = state.activeSession ? state.activeSession.cwd : state.cwd;
  return cwd ? { kind: 'somewhere', cwd } : { kind: 'nowhere' };
}

export function storedWidth(read) {
  try {
    const width = Number(read(widthKey));
    if (Number.isFinite(width) && width > 0) return width;
  } catch { /* Storage is optional in embedded views. */ }
}

// Set numeric lengths on the same-origin external stylesheet, never on a node.
function rule(selector) {
  const sheet = document.querySelector('link[href="/classic.css"]').sheet;
  return Array.from(sheet.cssRules).find(r => r.selectorText === selector).style;
}

function bindListWidth(list, splitter) {
  const style = rule('#terminalList');
  const measure = () => list.getBoundingClientRect().width;
  function resize(width, save) {
    width = Math.max(0, width);
    style.width = `${width}px`;
    if (save) {
      try { localStorage.setItem(widthKey, String(measure())); } catch { /* quota or sandbox */ }
    }
  }
  const kept = storedWidth(key => localStorage.getItem(key));
  if (kept) resize(kept, false);
  new ResizeObserver(() => {
    const width = measure();
    if (width) {
      splitter.setAttribute('aria-valuenow', Math.round(width));
      splitter.setAttribute('aria-valuemax', list.parentElement.clientWidth);
    }
  }).observe(list);
  splitter.addEventListener('keydown', event => {
    if (!['ArrowLeft', 'ArrowRight'].includes(event.key)) return;
    event.preventDefault();
    resize(measure() + (event.key === 'ArrowLeft' ? 16 : -16), true);
  });
  let drag;
  splitter.addEventListener('pointerdown', event => {
    if (event.button !== 0 || drag) return;
    event.preventDefault();
    splitter.setPointerCapture(event.pointerId);
    drag = { id: event.pointerId, start: event.clientX + measure() };
  });
  splitter.addEventListener('pointermove', event => {
    if (drag?.id === event.pointerId) resize(drag.start - event.clientX, false);
  });
  splitter.addEventListener('lostpointercapture', event => {
    if (drag?.id !== event.pointerId) return;
    drag = null;
    resize(measure(), true);
  });
}

async function request(method, path, body) {
  const headers = new Headers({ 'Content-Type': 'application/json' });
  const token = localStorage.getItem('p4.sign-in')?.trim();
  if (token) headers.set('Authorization', `Bearer ${token}`);
  const res = await fetch('/api/terminals' + path, { method, headers, redirect: 'error', body: JSON.stringify(body) });
  if (method === 'DELETE' && res.status === 404) return { kind: 'ended' };
  const data = await res.json();
  if (res.status === 409 && data.kind === 'busy') return data;
  if (!res.ok) throw new Error(data.error || 'Terminal unavailable');
  return data;
}

export function bindPane(state) {
  const get = name => document.getElementById('terminal' + name);
  const dialog = get('Dialog'), area = get('Grid'), field = get('Field'), list = get('List');
  const status = get('Status'), create = get('New'), again = get('Again'), kill = get('Kill');
  const screen = new Screen(area, area.querySelector('canvas'), get('Rows'));
  const position = rule('#terminalField');
  function positionField(x, y) {
    position.left = `${Math.max(0, x)}px`;
    position.top = `${Math.max(0, y)}px`;
  }
  bindListWidth(list, get('Splitter'));
  const light = matchMedia('(prefers-color-scheme: light)');
  const scheme = () => document.documentElement.dataset.theme || (light.matches ? 'light' : 'dark');
  const sessions = new Map();
  const owner = () => state.activeSession?.filePath || state.cwd;
  const where = () => sessionWhere(state, ready);
  const visible = () => [...sessions.values()].filter(row => row.owner === owner());
  const newest = () => visible().findLast(row => !row.ended) || visible().at(-1);
  let current, input, pending = false, ready = false;

  function render() {
    const location = where();
    create.disabled = pending || location.kind !== 'somewhere';
    create.title = location.cwd ? `New terminal in ${location.cwd}` : 'No session folder';
    again.hidden = !current?.ended;
    again.disabled = pending;
    kill.disabled = pending || !current;
    kill.textContent = current?.ended ? 'Remove' : 'Kill';
    field.disabled = !current || current.ended || current.ws.readyState !== WebSocket.OPEN;
    get('Location').textContent = current?.cwd || location.cwd || '';
    status.textContent = pending ? 'Working…' : current ? (current.ended ? 'Terminal ended' : field.disabled ? 'Connecting…' : 'Terminal') :
      location.kind === 'loading' ? 'Loading…' : location.cwd ? 'No terminal' : 'No session folder';
    list.replaceChildren(...visible().map(row => {
      const button = document.createElement('button');
      button.className = 'btn';
      button.textContent = row.id + (row.ended ? ' · ended' : '');
      button.title = row.cwd;
      button.disabled = pending;
      button.setAttribute('aria-current', String(current === row));
      button.onclick = () => show(row, 'pushState');
      return button;
    }));
  }

  function send(msg) {
    if (current?.ws.readyState !== WebSocket.OPEN) return;
    const payload = JSON.stringify(msg);
    if (payload.length > 250000 && new Blob([payload]).size > 1024 * 1024) {
      status.textContent = 'Input exceeds 1 MiB';
      return;
    }
    current.ws.send(payload);
  }
  function draw(frame, force) {
    if (!input?.held) screen.draw(frame, (x, y) => {
      if (!input?.menu) positionField(x, y);
    }, force);
  }
  function redraw() {
    if (current?.frame) draw({ ...current.frame, Changed: current.lines.filter(Boolean) }, true);
  }
  function fit() {
    if (!dialog.open || !current) return;
    screen.measure();
    redraw();
    const size = screen.size();
    if (size.cols !== current.cols || size.rows !== current.rows) {
      Object.assign(current, size);
      send({ type: 'resize', ...size });
    }
  }
  new ResizeObserver(fit).observe(area);
  const theme = () => send({ type: 'theme', scheme: scheme() });
  light.addEventListener('change', theme);
  new MutationObserver(theme).observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });

  function show(row, method) {
    input?.stop();
    input = null;
    screen.clear();
    current = row;
    if (method) history[method](null, '', row ? `${route}/${row.id}` : route);
    render();
    if (!row) return;
    input = bindInput({ area, field, screen, send, positionField, redraw, mode: () => row.frame });
    fit();
    theme();
    field.focus({ preventScroll: true });
  }
  function attach(opened, session) {
    const url = new URL(opened.wsUrl, location.href);
    if (url.origin !== location.origin) throw new Error('Invalid terminal address');
    url.protocol = location.protocol === 'https:' ? 'wss:' : 'ws:';
    url.searchParams.set('format', 'cells');
    const ws = new WebSocket(url);
    const row = { ...opened.terminal, owner: session, ws, lines: [] };
    sessions.set(row.id, row);
    ws.onopen = () => {
      ws.send(JSON.stringify({ type: 'theme', scheme: scheme() }));
      if (current !== row) return;
      ws.send(JSON.stringify({ type: 'resize', ...screen.size() }));
      render();
      field.focus({ preventScroll: true });
    };
    ws.onmessage = event => {
      const frame = row.frame = JSON.parse(event.data);
      row.lines.length = frame.Rows;
      for (const line of frame.Changed || []) row.lines[line.Y] = line;
      if (current === row) draw(frame, false);
    };
    ws.onclose = () => {
      row.ended = true;
      if (dialog.open && sessions.has(row.id)) render();
    };
    return row;
  }

  async function action(fn) {
    if (pending) return;
    pending = true;
    render();
    let error;
    try { await fn(); } catch (err) { error = err.message; }
    pending = false;
    render();
    if (error) status.textContent = error;
  }
  function open(replace) {
    const cwd = replace?.cwd || where().cwd;
    if (!cwd) return;
    const session = owner();
    return action(async () => {
      const opened = await request('POST', '', { ...screen.size(), cwd });
      if (!dialog.open || owner() !== session) {
        await request('DELETE', '/' + encodeURIComponent(opened.id));
        return;
      }
      const row = attach(opened, session);
      if (replace) sessions.delete(replace.id);
      show(row, replace ? 'replaceState' : 'pushState');
    });
  }
  kill.onclick = () => action(async () => {
    const row = current;
    if (!row.ended) {
      const path = '/' + encodeURIComponent(row.id);
      const result = await request('DELETE', path + '?ifIdle=1');
      if (result.kind === 'busy') {
        if (current !== row || !confirm(`A job may still be running in ${row.id}. Kill it?`)) return;
        await request('DELETE', path);
      }
      row.ws.close();
    }
    sessions.delete(row.id);
    if (current === row) show(newest(), 'replaceState');
  });
  create.onclick = () => open();
  again.onclick = () => open(current);
  function reveal(row, method) {
    if (!dialog.open) dialog.showModal();
    screen.measure();
    show(row, method);
  }
  get('Btn').onclick = () => {
    const row = newest();
    reveal(row, 'replaceState');
    if (!row) open();
  };
  dialog.addEventListener('close', () => {
    if (dialog.open) return;
    show(null);
    if (terminalRoute(location.hash) !== null) history.replaceState(null, '', location.pathname + location.search);
  });
  function navigate() {
    const id = terminalRoute(location.hash);
    if (id === null) return dialog.close();
    reveal(id ? visible().find(row => row.id === id) : newest());
    if (id && !current) status.textContent = 'Terminal not attached in this session';
  }
  window.addEventListener('hashchange', navigate);
  return { ready() {
    ready = true;
    if (terminalRoute(location.hash) !== null) navigate();
  } };
}
